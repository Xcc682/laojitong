package app

import (
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ============================================================================
// P0C 集成测试（三）：多围栏判定 API（命中最近/越界解释/边界/精度/设备/未配置）
// ============================================================================

func fenceExpectedMiss(t *testing.T, fences []Fence, lat, lng, acc float64) geoVerdict {
	t.Helper()
	var best geoVerdict
	bestIdx := -1
	bestEx := 0.0
	for i, f := range fences {
		v := checkGeofence(lat, lng, acc, f.Lat, f.Lng, f.RadiusM)
		if v.OK || v.Reason != "out_of_range" {
			t.Fatalf("构造的越界反例不成立: fence=%+v verdict=%+v", f, v)
		}
		ex := v.DistanceM - v.AllowedM
		if bestIdx == -1 || ex < bestEx || (ex == bestEx && f.ID < fences[bestIdx].ID) {
			bestIdx, bestEx = i, ex
			best = v
		}
	}
	if bestIdx == -1 {
		t.Fatal("没有可用围栏")
	}
	return best
}

func TestFenceEvaluationAPIHitAndReject(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	const baseLat, baseLng = 25.5118, 119.04833
	aLat, aLng := fenceNorthAt(baseLat, baseLng, -90) // 距用户 90 米、半径 30
	bLat, bLng := fenceNorthAt(baseLat, baseLng, 180) // 距用户 180 米、半径 200
	body := e.fenceBody("围栏反例命中B", "反例集合点", []string{"s01"}, []map[string]any{
		fencePt("A点", aLat, aLng, 30), fencePt("B点", bLat, bLng, 200),
	})
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id := str(cr["id"])
	fs := fenceItems(t, cr["activity"].(map[string]any))
	idA, idB := str(fs[0]["id"]), str(fs[1]["id"])

	e.fenceApplyApprove(id, "s04", "s01")
	e.fenceApplyApprove(id, "s05", "s01")
	v := e.fenceOpenNow(id)
	code := e.fenceRoundCode(id, admin)

	// 1) A 距 90 半径 30，B 距 180 半径 200，精度 10 → 命中 B，回执/数据库/记录/历史/审计均用 B 快照。
	r := e.fenceAttend(e.login("s04"), id, "in", code, "manual", baseLat, baseLng, 10, "dev-fence-s04")
	if r.Status != 200 {
		t.Fatalf("A/B 反例应命中 B: %d %s", r.Status, string(r.Raw))
	}
	geo := r.Body["geo"].(map[string]any)
	if str(geo["status"]) != "ok" || str(geo["fence_id"]) != idB || str(geo["fence_name"]) != "B点" || num(geo["radius_m"]) != 200 {
		t.Fatalf("命中回执应使用 B 围栏快照: %v", geo)
	}
	if !fenceApprox(numF(geo["distance_m"]), 180, 0.6) || numF(geo["tolerance_m"]) != 5 || numF(geo["allowed_m"]) != 205 || numF(geo["accuracy_m"]) != 10 {
		t.Fatalf("命中回执距离/容差/允许值不正确: %v", geo)
	}
	ev := e.fenceEvent(id, "U-S04", "in")
	if ev.FenceID != idB || ev.FenceName != "B点" || ev.RadiusM == nil || *ev.RadiusM != 200 || ev.ToleranceM == nil || math.Abs(*ev.ToleranceM-5) > 1e-6 || ev.DistanceM == nil || math.Abs(*ev.DistanceM-180) > 0.6 {
		t.Fatalf("考勤事件未保存 B 围栏快照: %+v", ev)
	}
	rec := recordOfStudent(t, e.state(admin), id, "U-S04")
	gin := rec["geo_in"].(map[string]any)
	if str(gin["fence_id"]) != idB || str(gin["fence_name"]) != "B点" || num(gin["radius_m"]) != 200 || !fenceApprox(numF(gin["distance_m"]), 180, 0.6) || numF(gin["accuracy_m"]) != 10 {
		t.Fatalf("记录 geo_in 未使用命中点快照: %v", gin)
	}
	for _, k := range []string{"lat", "lng"} {
		if _, leaked := gin[k]; leaked {
			t.Fatalf("记录 geo_in 不应暴露原始坐标 %s", k)
		}
	}
	histOK := false
	for _, h := range rec["history"].([]any) {
		m := h.(map[string]any)
		if str(m["action"]) == "签到" {
			note := str(m["note"])
			if !strings.Contains(note, "B点") || !strings.Contains(note, "围栏 200 米") || !strings.Contains(note, "180 米") {
				t.Fatalf("签到历史备注应使用命中围栏名与半径快照: %q", note)
			}
			histOK = true
		}
	}
	if !histOK {
		t.Fatalf("缺少签到历史: %v", rec["history"])
	}
	audits := e.p0bAudits(id, "attendance_in")
	if len(audits) != 1 || str(audits[0].Detail["fence_id"]) != idB || str(audits[0].Detail["fence_name"]) != "B点" || num(audits[0].Detail["radius_m"]) != 200 {
		t.Fatalf("签到审计应使用命中围栏快照: %+v", audits)
	}

	// 2) 把 B 距离改为 260 米，其余不变：两点均超出 → 拒绝，不套最大半径，反馈距中心与超出有效边界。
	v = e.fenceVersion(admin, id)
	b260Lat, b260Lng := fenceNorthAt(baseLat, baseLng, 260)
	up := e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": []map[string]any{
		{"id": idA, "name": "A点", "lat": aLat, "lng": aLng, "radius_m": 30},
		{"id": idB, "name": "B点", "lat": b260Lat, "lng": b260Lng, "radius_m": 200},
	}, "version": v})
	v = num(up["version"])
	fencesNow := []Fence{
		{ID: idA, Name: "A点", Lat: aLat, Lng: aLng, RadiusM: 30},
		{ID: idB, Name: "B点", Lat: b260Lat, Lng: b260Lng, RadiusM: 200},
	}
	verdict := fenceExpectedMiss(t, fencesNow, baseLat, baseLng, 10)
	selected := fencesNow[0]
	if verdict.DistanceM != checkGeofence(baseLat, baseLng, 10, fencesNow[0].Lat, fencesNow[0].Lng, fencesNow[0].RadiusM).DistanceM {
		selected = fencesNow[1]
	}
	_ = v
	r2 := e.fenceAttend(e.login("s05"), id, "in", code, "manual", baseLat, baseLng, 10, "dev-fence-s05")
	if r2.Status != 422 || str(r2.Body["code"]) != "GEO_OUT_OF_RANGE" || str(r2.Body["field"]) != "lat" {
		t.Fatalf("B 260 米应被 GEO_OUT_OF_RANGE 拒绝: %d %s", r2.Status, string(r2.Raw))
	}
	if str(r2.Body["fence_id"]) != selected.ID || str(r2.Body["fence_name"]) != selected.Name || num(r2.Body["radius_m"]) != selected.RadiusM {
		t.Fatalf("越界响应的所选围栏异常: %v want %+v", r2.Body, selected)
	}
	if num(r2.Body["tolerance_m"]) != 5 || num(r2.Body["accuracy_m"]) != 10 {
		t.Fatalf("越界响应容差/精度异常: %v", r2.Body)
	}
	if !fenceApprox(numF(r2.Body["allowed_m"]), verdict.AllowedM, 0.06) || !fenceApprox(numF(r2.Body["distance_m"]), verdict.DistanceM, 0.06) || !fenceApprox(numF(r2.Body["exceeded_m"]), verdict.DistanceM-verdict.AllowedM, 0.11) {
		t.Fatalf("越界响应 distance/exceeded/allowed 与所选围栏不一致: body=%v verdict=%+v", r2.Body, verdict)
	}
	if !fenceApprox(numF(r2.Body["exceeded_m"]), 55, 0.7) {
		t.Fatalf("260 米反例的超出有效边界应约 55 米，实际 %v", r2.Body["exceeded_m"])
	}
	msg := str(r2.Body["message"])
	wantMsg1 := "距" + selected.Name + "中心 " + itoa(int(math.Round(verdict.DistanceM))) + " 米"
	wantMsg2 := "超出范围约 " + itoa(int(math.Round(verdict.DistanceM-verdict.AllowedM))) + " 米"
	if !strings.Contains(msg, wantMsg1) || !strings.Contains(msg, wantMsg2) {
		t.Fatalf("越界文案应含 %q 与 %q，实际 %q", wantMsg1, wantMsg2, msg)
	}
	if e.fenceEventCount(id, "U-S05") != 0 {
		t.Fatal("越界拒绝不应写入考勤事件")
	}
	rejs := e.fenceRejectionsDB(id, "U-S05")
	if len(rejs) != 1 || rejs[0].Result != "out_of_range" || rejs[0].FenceID != selected.ID || rejs[0].FenceName != selected.Name || rejs[0].RadiusM != selected.RadiusM {
		t.Fatalf("拦截日志应记录所选围栏半径/名称: %+v", rejs)
	}
	rec5 := recordOfStudent(t, e.state(admin), id, "U-S05")
	rj5 := rec5["geo_rejections"].([]any)
	if len(rj5) != 1 || str(rj5[0].(map[string]any)["fence_name"]) != selected.Name || num(rj5[0].(map[string]any)["radius_m"]) != selected.RadiusM {
		t.Fatalf("记录 geo_rejections 应带所选围栏名称/半径: %v", rj5)
	}
	// 失败记录表不含原始经纬度列（不采集失败者位置）。
	if n := p0bCount(e, `SELECT count(*) FROM information_schema.columns WHERE table_name='geo_rejections' AND column_name IN ('lat','lng')`); n != 0 {
		t.Fatalf("geo_rejections 不应保存原始经纬度列，实际 %d", n)
	}
}

func TestFenceBoundaryAccuracyDeviceAndNoFence(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	const baseLat, baseLng = 25.5118, 119.04833

	// ---- A) 单围栏边界、容差封顶、精度、缺/非法坐标、设备校验 ----
	body := e.fenceBody("边界与容差", "边界集合点", []string{"s02"}, []map[string]any{
		fencePt("边界点", baseLat, baseLng, 150),
	})
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id := str(cr["id"])
	fid := str(fenceItems(t, cr["activity"].(map[string]any))[0]["id"])
	e.fenceApplyApprove(id, "s06", "s02")
	e.fenceApplyApprove(id, "c03", "s02")
	e.fenceOpenNow(id)
	code := e.fenceRoundCode(id, admin)
	s06, c03 := e.login("s06"), e.login("c03")

	// 1) 精度 12：容差 6、允许 156；等于边界（微内）通过。
	bdLat, bdLng := fencePointAtDistance(baseLat, baseLng, 156-1e-6)
	rin := e.fenceAttend(s06, id, "in", code, "manual", bdLat, bdLng, 12, "dev-bound-s06")
	if rin.Status != 200 {
		t.Fatalf("等于 allowed 应通过: %d %s", rin.Status, string(rin.Raw))
	}
	geo := rin.Body["geo"].(map[string]any)
	if str(geo["fence_id"]) != fid || str(geo["fence_name"]) != "边界点" || num(geo["radius_m"]) != 150 || numF(geo["tolerance_m"]) != 6 || numF(geo["allowed_m"]) != 156 || !fenceApprox(numF(geo["distance_m"]), 156, 0.02) {
		t.Fatalf("边界通过回执异常: %v", geo)
	}
	// 同阶段重放返回原事件快照。
	rin2 := e.fenceAttend(s06, id, "in", code, "manual", bdLat, bdLng, 12, "dev-bound-s06")
	if rin2.Status != 200 || rin2.Body["already"] != true || str(rin2.Body["event_id"]) != str(rin.Body["event_id"]) {
		t.Fatalf("同阶段重放应 already:true 返回原事件: %d %v", rin2.Status, rin2.Body)
	}
	if g2 := rin2.Body["geo"].(map[string]any); str(g2["fence_name"]) != "边界点" || num(g2["radius_m"]) != 150 || numF(g2["tolerance_m"]) != 6 || numF(g2["allowed_m"]) != 156 {
		t.Fatalf("重放回执快照异常: %v", g2)
	}

	// 2) c03 的各类拒绝：精度 0.9 / 80.1、非法坐标、缺位置、缺设备、稍超边界、同设备多账号。
	dev := "dev-bound-c03"
	if r := e.fenceAttend(c03, id, "in", code, "manual", baseLat, baseLng, 0.9, dev); r.Status != 422 || str(r.Body["code"]) != "GEO_ACCURACY_LOW" || str(r.Body["field"]) != "accuracy" {
		t.Fatalf("精度 0.9 应 GEO_ACCURACY_LOW: %d %v", r.Status, r.Body)
	}
	if r := e.fenceAttend(c03, id, "in", code, "manual", baseLat, baseLng, 80.1, dev); r.Status != 422 || str(r.Body["code"]) != "GEO_ACCURACY_LOW" {
		t.Fatalf("精度 80.1 应 GEO_ACCURACY_LOW: %d %v", r.Status, r.Body)
	}
	if r := e.fenceAttend(c03, id, "in", code, "manual", 91, baseLng, 10, dev); r.Status != 422 || str(r.Body["code"]) != "GEO_INVALID" || str(r.Body["field"]) != "lat" {
		t.Fatalf("非法纬度应 GEO_INVALID: %d %v", r.Status, r.Body)
	}
	if r := e.req(http.MethodPost, "/activities/"+id+"/attendance", c03, map[string]any{"kind": "in", "code": code, "method": "manual"}, noGeo(), withDevice(dev)); r.Status != 422 || str(r.Body["code"]) != "GEO_REQUIRED" || str(r.Body["field"]) != "lat" {
		t.Fatalf("缺少定位应 GEO_REQUIRED: %d %v", r.Status, r.Body)
	}
	if r := e.fenceAttend(c03, id, "in", code, "manual", baseLat, baseLng, 10, "", noDevice()); r.Status != 422 || str(r.Body["code"]) != "DEVICE_REQUIRED" {
		t.Fatalf("缺少设备标识应 DEVICE_REQUIRED: %d %v", r.Status, r.Body)
	}
	// 精度 80：容差封顶 20、允许 170；171 米拒绝（不得按 20 以上放大容差），169 米命中但换他人设备 → DEVICE_SHARED。
	overLat, overLng := fencePointAtDistance(baseLat, baseLng, 171)
	rover := e.fenceAttend(c03, id, "in", code, "manual", overLat, overLng, 80, dev)
	if rover.Status != 422 || str(rover.Body["code"]) != "GEO_OUT_OF_RANGE" {
		t.Fatalf("171 米精度 80 应越界拒绝: %d %v", rover.Status, rover.Body)
	}
	if num(rover.Body["tolerance_m"]) != 20 || numF(rover.Body["allowed_m"]) != 170 || !fenceApprox(numF(rover.Body["exceeded_m"]), 1, 0.06) || str(rover.Body["fence_name"]) != "边界点" {
		t.Fatalf("容差封顶拒绝明细异常: %v", rover.Body)
	}
	okLat, okLng := fencePointAtDistance(baseLat, baseLng, 169)
	sh := e.fenceAttend(c03, id, "in", code, "manual", okLat, okLng, 80, "dev-bound-s06")
	if sh.Status != 409 || str(sh.Body["code"]) != "DEVICE_SHARED" {
		t.Fatalf("同设备为其他同学签到应 DEVICE_SHARED: %d %v", sh.Status, sh.Body)
	}
	if e.fenceEventCount(id, "U-C03") != 0 {
		t.Fatal("被拒绝的尝试不应写入考勤事件")
	}
	// 换本人设备、169 米、精度 80 → 成功（允许 170）。
	rok := e.fenceAttend(c03, id, "in", code, "manual", okLat, okLng, 80, dev)
	if rok.Status != 200 {
		t.Fatalf("169 米精度 80 应通过容差封顶: %d %v", rok.Status, rok.Body)
	}
	gok := rok.Body["geo"].(map[string]any)
	if num(gok["radius_m"]) != 150 || numF(gok["tolerance_m"]) != 20 || numF(gok["allowed_m"]) != 170 || str(gok["fence_name"]) != "边界点" {
		t.Fatalf("容差封顶成功回执异常: %v", gok)
	}
	if ev := e.fenceEvent(id, "U-C03", "in"); ev.RadiusM == nil || *ev.RadiusM != 150 || ev.ToleranceM == nil || *ev.ToleranceM != 20 || ev.FenceName != "边界点" {
		t.Fatalf("考勤事件容差/围栏快照异常: %+v", ev)
	}
	// 7 次拦截：2 low_accuracy + invalid_geo + missing_geo + device_missing + out_of_range + device_shared，均记录所选围栏名/半径。
	rejs := e.fenceRejectionsDB(id, "U-C03")
	if len(rejs) != 7 {
		t.Fatalf("c03 应留下 7 条定位/设备拦截，实际 %d: %+v", len(rejs), rejs)
	}
	gotResults := map[string]int{}
	for _, rj := range rejs {
		gotResults[rj.Result]++
		if rj.FenceName != "边界点" || rj.RadiusM != 150 {
			t.Errorf("拦截 %s 应记录所选围栏 边界点/150，实际 %s/%d", rj.Result, rj.FenceName, rj.RadiusM)
		}
	}
	wantResults := map[string]int{"low_accuracy": 2, "invalid_geo": 1, "missing_geo": 1, "device_missing": 1, "out_of_range": 1, "device_shared": 1}
	for k, v := range wantResults {
		if gotResults[k] != v {
			t.Errorf("拦截结果 %s 应 %d 条，实际 %d（全部: %v）", k, v, gotResults[k], gotResults)
		}
	}
	rec3 := recordOfStudent(t, e.state(admin), id, "U-C03")
	if num(rec3["geo_rejection_count"]) != 7 {
		t.Fatalf("记录 geo_rejection_count 应为 7，实际 %v", rec3["geo_rejection_count"])
	}
	gin3 := rec3["geo_in"].(map[string]any)
	if str(gin3["fence_name"]) != "边界点" || num(gin3["radius_m"]) != 150 || str(gin3["fence_id"]) != fid {
		t.Fatalf("记录 geo_in 快照异常: %v", gin3)
	}
	rjItems := rec3["geo_rejections"].([]any)
	if len(rjItems) != 5 {
		t.Fatalf("geo_rejections 最多返回 5 条，实际 %d", len(rjItems))
	}
	if item := rjItems[0].(map[string]any); str(item["fence_name"]) != "边界点" || num(item["radius_m"]) != 150 {
		t.Fatalf("记录 geo_rejections 项应带围栏快照: %v", item)
	}

	// ---- B) 有效围栏数为 0 → GEO_NOT_CONFIGURED；补回围栏即时生效 ----
	body3 := e.fenceBody("无围栏配置", "无围栏集合点", []string{"s03"}, []map[string]any{
		fencePt("临时围栏", baseLat, baseLng, 100),
	})
	cr3 := e.ok(http.MethodPost, "/activities", admin, body3)
	id3 := str(cr3["id"])
	e.fenceApplyApprove(id3, "c04", "s03")
	v3 := e.fenceOpenNow(id3)
	code3 := e.fenceRoundCode(id3, admin)
	e.exec(`DELETE FROM activity_fences WHERE activity_id=$1`, id3)
	e.exec(`UPDATE activities SET geo_lat=NULL,geo_lng=NULL WHERE id=$1`, id3)
	rnc := e.fenceAttend(e.login("c04"), id3, "in", code3, "manual", baseLat, baseLng, 10, "dev-nofence-c04")
	if rnc.Status != 409 || str(rnc.Body["code"]) != "GEO_NOT_CONFIGURED" {
		t.Fatalf("有效围栏数为 0 应 GEO_NOT_CONFIGURED: %d %v", rnc.Status, rnc.Body)
	}
	if e.fenceEventCount(id3, "U-C04") != 0 {
		t.Fatal("GEO_NOT_CONFIGURED 不应写考勤")
	}
	up3 := e.ok(http.MethodPatch, "/activities/"+id3, admin, map[string]any{"fences": []map[string]any{
		fencePt("恢复围栏", baseLat, baseLng, 100),
	}, "version": v3})
	recovered := e.fenceAttend(e.login("c04"), id3, "in", code3, "manual", baseLat, baseLng, 10, "dev-nofence-c04")
	if recovered.Status != 200 {
		t.Fatalf("补回围栏后应可签到: %d %v (patch version=%v)", recovered.Status, recovered.Body, up3["version"])
	}
	if g := recovered.Body["geo"].(map[string]any); str(g["fence_name"]) != "恢复围栏" || num(g["radius_m"]) != 100 || str(g["fence_id"]) == "" {
		t.Fatalf("恢复围栏后的回执异常: %v", g)
	}
	_ = time.Second
}
