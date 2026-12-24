package app

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ============================================================================
// P0C 集成测试（四）：A 点签到 / B 点签退快照、重放、改围栏不改旧记录、报表不重复
// ============================================================================

func TestFenceSignInOutSnapshotAndReports(t *testing.T) {
	e := newTestEnv(t)
	admin, s05 := e.login("admin"), e.login("s05")
	const baseLat, baseLng = 25.5118, 119.04833
	const awayM = 1200.0 // 超过 1 公里，用于验证合理间隔后跨点签退仍按原跳变规则放行
	aCenterLat, aCenterLng := baseLat, baseLng
	bCenterLat, bCenterLng := fenceNorthAt(baseLat, baseLng, awayM)

	body := e.fenceBody("签到签退跨围栏", "双围栏集合点", []string{"s01"}, []map[string]any{
		fencePt("食堂北门", aCenterLat, aCenterLng, 100),
		fencePt("食堂南门", bCenterLat, bCenterLng, 100),
	})
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id := str(cr["id"])
	fs := fenceItems(t, cr["activity"].(map[string]any))
	idA, idB := str(fs[0]["id"]), str(fs[1]["id"])
	e.fenceApplyApprove(id, "s05", "s01")
	v := e.fenceOpenNow(id)
	codeIn := e.fenceRoundCode(id, admin)
	dev := "dev-snap-s05"

	// 1) A 点签到：命中食堂北门，快照 radius=100、tolerance=5、allowed=105、distance≈0。
	rin := e.fenceAttend(s05, id, "in", codeIn, "manual", aCenterLat, aCenterLng, 10, dev)
	if rin.Status != 200 || rin.Body["already"] != false {
		t.Fatalf("A 点签到应成功: %d %v", rin.Status, rin.Body)
	}
	ginRecv := rin.Body["geo"].(map[string]any)
	if str(ginRecv["fence_id"]) != idA || str(ginRecv["fence_name"]) != "食堂北门" || num(ginRecv["radius_m"]) != 100 || numF(ginRecv["tolerance_m"]) != 5 || numF(ginRecv["allowed_m"]) != 105 || !fenceApprox(numF(ginRecv["distance_m"]), 0, 0.05) || numF(ginRecv["accuracy_m"]) != 10 {
		t.Fatalf("A 点签到回执快照异常: %v", ginRecv)
	}
	evInID := str(rin.Body["event_id"])
	// 同阶段重放（签到阶段内）返回原事件与 A 快照。
	rin2 := e.fenceAttend(s05, id, "in", codeIn, "manual", aCenterLat, aCenterLng, 10, dev)
	if rin2.Status != 200 || rin2.Body["already"] != true || str(rin2.Body["event_id"]) != evInID {
		t.Fatalf("签到重放应返回原事件: %d %v", rin2.Status, rin2.Body)
	}
	if g := rin2.Body["geo"].(map[string]any); str(g["fence_name"]) != "食堂北门" || str(g["fence_id"]) != idA || num(g["radius_m"]) != 100 || numF(g["tolerance_m"]) != 5 || numF(g["allowed_m"]) != 105 {
		t.Fatalf("签到重放快照异常: %v", g)
	}

	// 2) 模拟合理间隔（把签到事件时间提前 10 分钟），切签退后在 B 点签退：合法命中另一处围栏。
	e.exec(`UPDATE attendance_events SET server_at = server_at - interval '10 minutes' WHERE activity_id=$1 AND student_id='U-S05' AND kind='in'`, id)
	sw := e.ok(http.MethodPost, "/activities/"+id+"/actions", admin, map[string]any{"action": "switch_out", "version": v})
	v = num(sw["version"])
	codeOut := e.fenceRoundCode(id, admin)
	rout := e.fenceAttend(s05, id, "out", codeOut, "manual", bCenterLat, bCenterLng, 10, dev)
	if rout.Status != 200 || rout.Body["already"] != false {
		t.Fatalf("A 点签到后 B 点签退应成功: %d %s", rout.Status, string(rout.Raw))
	}
	goutRecv := rout.Body["geo"].(map[string]any)
	if str(goutRecv["fence_id"]) != idB || str(goutRecv["fence_name"]) != "食堂南门" || num(goutRecv["radius_m"]) != 100 || numF(goutRecv["tolerance_m"]) != 5 || numF(goutRecv["allowed_m"]) != 105 || !fenceApprox(numF(goutRecv["distance_m"]), 0, 0.05) {
		t.Fatalf("B 点签退回执快照异常: %v", goutRecv)
	}
	evOutID := str(rout.Body["event_id"])
	// 签退重放返回 B 快照。
	rout2 := e.fenceAttend(s05, id, "out", codeOut, "manual", bCenterLat, bCenterLng, 10, dev)
	if rout2.Status != 200 || rout2.Body["already"] != true || str(rout2.Body["event_id"]) != evOutID {
		t.Fatalf("签退重放应返回原事件: %d %v", rout2.Status, rout2.Body)
	}
	if g := rout2.Body["geo"].(map[string]any); str(g["fence_name"]) != "食堂南门" || num(g["radius_m"]) != 100 || !fenceApprox(numF(g["allowed_m"]), 105, 1e-6) {
		t.Fatalf("签退重放快照异常: %v", g)
	}

	// 3) 数据库事件快照、记录、历史均为各自命中围栏快照。
	evIn := e.fenceEvent(id, "U-S05", "in")
	evOut := e.fenceEvent(id, "U-S05", "out")
	if evIn.FenceID != idA || evIn.FenceName != "食堂北门" || evIn.RadiusM == nil || *evIn.RadiusM != 100 || evIn.ToleranceM == nil || *evIn.ToleranceM != 5 {
		t.Fatalf("签到事件快照异常: %+v", evIn)
	}
	if evOut.FenceID != idB || evOut.FenceName != "食堂南门" || evOut.RadiusM == nil || *evOut.RadiusM != 100 || evOut.ToleranceM == nil || *evOut.ToleranceM != 5 {
		t.Fatalf("签退事件快照异常: %+v", evOut)
	}
	recBefore := recordOfStudent(t, e.state(admin), id, "U-S05")
	recID := str(recBefore["id"])
	geoInBefore := recBefore["geo_in"].(map[string]any)
	geoOutBefore := recBefore["geo_out"].(map[string]any)
	if str(geoInBefore["fence_id"]) != idA || str(geoInBefore["fence_name"]) != "食堂北门" || num(geoInBefore["radius_m"]) != 100 {
		t.Fatalf("记录 geo_in 快照异常: %v", geoInBefore)
	}
	if str(geoOutBefore["fence_id"]) != idB || str(geoOutBefore["fence_name"]) != "食堂南门" || num(geoOutBefore["radius_m"]) != 100 {
		t.Fatalf("记录 geo_out 快照异常: %v", geoOutBefore)
	}
	if num(recBefore["geo_radius_m"]) != 100 {
		t.Fatalf("改围栏前记录 geo_radius_m 兼容字段应为 100: %v", recBefore["geo_radius_m"])
	}
	histBefore, _ := recBefore["history"].([]any)
	var inNote, outNote string
	for _, h := range histBefore {
		m := h.(map[string]any)
		switch str(m["action"]) {
		case "签到":
			inNote = str(m["note"])
		case "签退":
			outNote = str(m["note"])
		}
	}
	if !strings.Contains(inNote, "食堂北门") || !strings.Contains(inNote, "围栏 100 米") {
		t.Fatalf("签到历史应使用 A 点围栏快照: %q", inNote)
	}
	if !strings.Contains(outNote, "食堂南门") || !strings.Contains(outNote, "围栏 100 米") {
		t.Fatalf("签退历史应使用 B 点围栏快照: %q", outNote)
	}

	// 4) 修改活动围栏（只剩一处半径 80 的新围栏）：旧记录 radius 快照、回执重放、历史、数据库均不变。
	newLat, newLng := geoOffset(baseLat, baseLng, 10, 0)
	up := e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": []map[string]any{
		fencePt("新围栏", newLat, newLng, 80),
	}, "version": v})
	v = num(up["version"])
	actAfter := findActivity(t, e.state(admin), id)
	if fsAfter := fenceItems(t, actAfter); len(fsAfter) != 1 || str(fsAfter[0]["name"]) != "新围栏" || num(fsAfter[0]["radius_m"]) != 80 || num(actAfter["geo_radius_m"]) != 80 {
		t.Fatalf("修改围栏后活动当前围栏异常: %v", fsAfter)
	}
	// 签退重放仍返回 B 点旧快照（radius=100），而非活动当前 80。
	rout3 := e.fenceAttend(s05, id, "out", codeOut, "manual", bCenterLat, bCenterLng, 10, dev)
	if rout3.Status != 200 || rout3.Body["already"] != true || str(rout3.Body["event_id"]) != evOutID {
		t.Fatalf("改围栏后签退重放应返回原事件: %d %v", rout3.Status, rout3.Body)
	}
	if g := rout3.Body["geo"].(map[string]any); str(g["fence_id"]) != idB || str(g["fence_name"]) != "食堂南门" || num(g["radius_m"]) != 100 || numF(g["tolerance_m"]) != 5 || !fenceApprox(numF(g["allowed_m"]), 105, 1e-6) {
		t.Fatalf("改围栏后重放不应使用活动当前半径: %v", g)
	}
	recAfter := recordOfStudent(t, e.state(admin), id, "U-S05")
	geoInAfter := recAfter["geo_in"].(map[string]any)
	geoOutAfter := recAfter["geo_out"].(map[string]any)
	if str(geoInAfter["fence_id"]) != idA || str(geoInAfter["fence_name"]) != "食堂北门" || num(geoInAfter["radius_m"]) != 100 {
		t.Fatalf("改围栏不应改写旧记录 geo_in 快照: %v", geoInAfter)
	}
	if str(geoOutAfter["fence_id"]) != idB || str(geoOutAfter["fence_name"]) != "食堂南门" || num(geoOutAfter["radius_m"]) != 100 {
		t.Fatalf("改围栏不应改写旧记录 geo_out 快照: %v", geoOutAfter)
	}
	// top-level geo_radius_m 为活动当前半径兼容字段（保留兼容），与事件快照分离。
	if num(recAfter["geo_radius_m"]) != 80 {
		t.Fatalf("记录 geo_radius_m 兼容字段应随活动当前首围栏半径=80，实际 %v", recAfter["geo_radius_m"])
	}
	histAfter, _ := recAfter["history"].([]any)
	if len(histAfter) != len(histBefore) {
		t.Fatalf("改围栏不应新增/改写历史，改前 %d 条改后 %d 条", len(histBefore), len(histAfter))
	}
	evIn2 := e.fenceEvent(id, "U-S05", "in")
	evOut2 := e.fenceEvent(id, "U-S05", "out")
	if evIn2.FenceID != idA || *evIn2.RadiusM != 100 || evOut2.FenceID != idB || *evOut2.RadiusM != 100 {
		t.Fatalf("改围栏不应改写旧考勤事件快照: in=%+v out=%+v", evIn2, evOut2)
	}

	// 5) 报表与 state 不因多围栏重复人次/活动。
	rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+id+"&format=json", admin, nil)
	rows, _ := rep["rows"].([]any)
	if len(rows) != 1 || num(rep["total"]) != 1 || str(rows[0].(map[string]any)["record_id"]) != recID {
		t.Fatalf("活动报表应恰有 1 行记录，实际 total=%v rows=%v", rep["total"], rep["rows"])
	}
	hs := e.state(admin)
	actSeen, recSeen := 0, 0
	for _, a := range hs["activities"].([]any) {
		if str(a.(map[string]any)["id"]) == id {
			actSeen++
		}
	}
	for _, r := range hs["records"].([]any) {
		if str(r.(map[string]any)["id"]) == recID {
			recSeen++
		}
	}
	if actSeen != 1 || recSeen != 1 {
		t.Fatalf("state 中该活动/记录应各出现一次，实际 activity=%d record=%d", actSeen, recSeen)
	}
}

func TestFenceQRAndRevocationPreserved(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	const baseLat, baseLng = 25.5118, 119.04833
	bLat, bLng := geoOffset(baseLat, baseLng, 40, 20)

	// ---- A) 动态二维码 + 多围栏：扫码命中第二处，重放过期与方式不匹配仍按原逻辑拒绝 ----
	qrBody := e.fenceBody("二维码多围栏", "二维码集合点", []string{"s01"}, []map[string]any{
		fencePt("东门", baseLat, baseLng, 100), fencePt("西门", bLat, bLng, 120),
	})
	qrBody["attendance_mode"] = "qr"
	cr := e.ok(http.MethodPost, "/activities", admin, qrBody)
	id := str(cr["id"])
	fs := fenceItems(t, cr["activity"].(map[string]any))
	idB := str(fs[1]["id"])
	e.fenceApplyApprove(id, "s04", "s01")
	e.fenceOpenNow(id)
	s04 := e.login("s04")
	rnd := e.ok(http.MethodPost, "/activities/"+id+"/rounds", e.login("s01"), map[string]any{})
	payload := str(rnd["qr_payload"])
	if str(rnd["method"]) != "qr" || str(rnd["code"]) != "" || !strings.HasPrefix(payload, "ljt|qr|2|"+id+"|in|") {
		t.Fatalf("二维码轮次响应异常: %v", rnd)
	}
	scan := e.req(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": payload, "method": "scan"}, withGeo(bLat, bLng, 10), withDevice("dev-qr-s04"))
	if scan.Status != 200 || scan.Body["already"] != false {
		t.Fatalf("二维码多围栏扫码应成功: %d %s", scan.Status, string(scan.Raw))
	}
	g := scan.Body["geo"].(map[string]any)
	if str(g["fence_id"]) != idB || str(g["fence_name"]) != "西门" || num(g["radius_m"]) != 120 || numF(g["tolerance_m"]) != 5 || numF(g["allowed_m"]) != 125 {
		t.Fatalf("二维码扫码命中快照异常: %v", g)
	}
	ev := e.fenceEvent(id, "U-S04", "in")
	if ev.FenceID != idB || ev.FenceName != "西门" || ev.RadiusM == nil || *ev.RadiusM != 120 {
		t.Fatalf("二维码事件快照异常: %+v", ev)
	}
	// 方式不匹配：qr 模式手动输入 → METHOD_MISMATCH。
	if mm := e.req(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": "123456", "method": "manual"}, withGeo(bLat, bLng, 10), withDevice("dev-qr-s04")); mm.Status != 409 || str(mm.Body["code"]) != "METHOD_MISMATCH" {
		t.Fatalf("qr 模式手动输入应 METHOD_MISMATCH: %d %v", mm.Status, mm.Body)
	}
	// 旧轮次过期：数据库失效后旧载荷被拒（EXPIRED_CODE），不再写事件。
	e.exec(`UPDATE code_rounds SET expires_at = $2 WHERE id=$1`, str(rnd["round_id"]), e.now().Add(-time.Minute))
	exp := e.req(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": payload, "method": "scan"}, withGeo(bLat, bLng, 10), withDevice("dev-qr-s04"))
	if exp.Status != 409 || str(exp.Body["code"]) != "EXPIRED_CODE" {
		t.Fatalf("过期二维码应 EXPIRED_CODE: %d %v", exp.Status, exp.Body)
	}
	if e.fenceEventCount(id, "U-S04") != 1 {
		t.Fatal("过期二维码重试不应新增考勤事件")
	}

	// ---- B) 现场码 + 多围栏 + 撤权：撤权立即作废旧码，旧带队人不能发码，新码可正常签到 ----
	codeBody := e.fenceBody("撤权停码多围栏", "撤权集合点", []string{"s02"}, []map[string]any{
		fencePt("C门", baseLat, baseLng, 100), fencePt("D门", bLat, bLng, 100),
	})
	cr2 := e.ok(http.MethodPost, "/activities", admin, codeBody)
	id2 := str(cr2["id"])
	fs2 := fenceItems(t, cr2["activity"].(map[string]any))
	idD := str(fs2[1]["id"])
	e.fenceApplyApprove(id2, "s06", "s02")
	v2 := e.fenceOpenNow(id2)
	s02, s06 := e.login("s02"), e.login("s06")
	codeOld := e.fenceRoundCode(id2, s02)
	// 撤权：移除全部带队人（本场无待审，允许），旧轮次立即失效。
	rm := e.ok(http.MethodPut, "/activities/"+id2+"/leader", admin, map[string]any{"accounts": []string{}, "version": v2})
	v2 = num(rm["version"])
	if n := p0bCount(e, `SELECT count(*) FROM code_rounds WHERE activity_id=$1 AND code=$2 AND invalidated_at IS NOT NULL`, id2, codeOld); n != 1 {
		t.Fatalf("撤权后旧现场码轮次应失效，实际 %d", n)
	}
	e.fail(http.MethodPost, "/activities/"+id2+"/rounds", s02, map[string]any{}, 403, "FORBIDDEN")
	oldTry := e.fenceAttend(s06, id2, "in", codeOld, "manual", baseLat, baseLng, 10, "dev-revoke-s06")
	if oldTry.Status != 409 || str(oldTry.Body["code"]) != "EXPIRED_CODE" {
		t.Fatalf("撤权后旧现场码应失效 EXPIRED_CODE: %d %v", oldTry.Status, oldTry.Body)
	}
	if e.fenceEventCount(id2, "U-S06") != 0 {
		t.Fatal("旧码不应写入考勤事件")
	}
	// 管理员生成新码；若新旧码恰巧相同（1e-6）跳过旧码差异断言，否则旧码应 CODE_INVALID。
	newRnd := e.ok(http.MethodPost, "/activities/"+id2+"/rounds", admin, map[string]any{})
	codeNew := str(newRnd["code"])
	if codeNew == codeOld {
		t.Fatalf("新现场码不应复用已失效旧码（极小概率随机冲突）")
	}
	if wrong := e.fenceAttend(s06, id2, "in", codeOld, "manual", baseLat, baseLng, 10, "dev-revoke-s06"); wrong.Status != 422 || str(wrong.Body["code"]) != "CODE_INVALID" {
		t.Fatalf("旧码相对新轮次应 CODE_INVALID: %d %v", wrong.Status, wrong.Body)
	}
	okNew := e.fenceAttend(s06, id2, "in", codeNew, "manual", bLat, bLng, 10, "dev-revoke-s06")
	if okNew.Status != 200 {
		t.Fatalf("新码在 D 门签到应成功: %d %v", okNew.Status, okNew.Body)
	}
	if gg := okNew.Body["geo"].(map[string]any); str(gg["fence_id"]) != idD || str(gg["fence_name"]) != "D门" || num(gg["radius_m"]) != 100 {
		t.Fatalf("撤权后新码签到命中快照异常: %v", gg)
	}
	_ = time.Second
	_ = math.Abs(0)
	_ = context.Background()
}
