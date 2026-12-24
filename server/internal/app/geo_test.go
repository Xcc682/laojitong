package app

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGeoMathAndFence(t *testing.T) {
	// Haversine 基础性质
	if d := HaversineMeters(25.4493, 119.0043, 25.4493, 119.0043); d != 0 {
		t.Fatalf("同一点距离应为 0，实际 %v", d)
	}
	if d := HaversineMeters(0, 0, 0.001, 0); math.Abs(d-111.195) > 0.5 {
		t.Errorf("纬度 0.001 度应约 111.195 米，实际 %.3f", d)
	}
	lat100, lng100 := geoOffset(25.4493, 119.0043, 100, 0)
	if d := HaversineMeters(25.4493, 119.0043, lat100, lng100); math.Abs(d-100) > 0.3 {
		t.Errorf("北移 100 米后距离应约 100 米，实际 %.3f", d)
	}
	latE, lngE := geoOffset(25.4493, 119.0043, 0, 100)
	if d := HaversineMeters(25.4493, 119.0043, latE, lngE); math.Abs(d-100) > 0.3 {
		t.Errorf("东移 100 米后距离应约 100 米，实际 %.3f", d)
	}

	const cLat, cLng = 25.5118, 119.04833
	cases := []struct {
		name      string
		north     float64
		accuracy  float64
		radius    int
		ok        bool
		reason    string
		tol       float64
		wantRange [2]float64
	}{
		{"中心", 0, 12, 150, true, "", 6, [2]float64{0, 0.1}},
		{"围栏内 100 米", 100, 12, 150, true, "", 6, [2]float64{99.5, 100.5}},
		{"精度容差内 154 米", 154, 12, 150, true, "", 6, [2]float64{153.5, 154.5}},
		{"超过容差 160 米", 160, 12, 150, false, "out_of_range", 6, [2]float64{159.5, 160.5}},
		{"容差封顶 169 米通过", 169, 80, 150, true, "", 20, [2]float64{168.5, 169.5}},
		{"容差封顶 171 米拒绝", 171, 80, 150, false, "out_of_range", 20, [2]float64{170.5, 171.5}},
		{"精度不足 81 米", 0, 81, 150, false, "low_accuracy", 0, [2]float64{}},
		{"精度过小 0.5 米疑似伪造", 0, 0.5, 150, false, "low_accuracy", 0, [2]float64{}},
		{"精度为 0", 0, 0, 150, false, "low_accuracy", 0, [2]float64{}},
		{"精度下限 1 米", 0, 1, 150, true, "", 0.5, [2]float64{}},
		{"精度上限 80 米", 0, 80, 150, true, "", 20, [2]float64{}},
		{"NaN 精度", 0, math.NaN(), 150, false, "low_accuracy", 0, [2]float64{}},
		{"小半径 30 米容差封顶半径一半", 44, 80, 30, true, "", 15, [2]float64{43.5, 44.5}},
		{"小半径 30 米 46 米拒绝", 46, 80, 30, false, "out_of_range", 15, [2]float64{45.5, 46.5}},
	}
	for _, c := range cases {
		lat, lng := geoOffset(cLat, cLng, c.north, 0)
		v := checkGeofence(lat, lng, c.accuracy, cLat, cLng, c.radius)
		if v.OK != c.ok || v.Reason != c.reason {
			t.Errorf("%s: 期望 ok=%v reason=%q，实际 ok=%v reason=%q (dist=%.2f tol=%.2f allowed=%.2f)",
				c.name, c.ok, c.reason, v.OK, v.Reason, v.DistanceM, v.ToleranceM, v.AllowedM)
			continue
		}
		if math.Abs(v.ToleranceM-c.tol) > 1e-9 {
			t.Errorf("%s: 容差应为 %.2f，实际 %.2f", c.name, c.tol, v.ToleranceM)
		}
		if c.wantRange[1] > 0 && (v.DistanceM < c.wantRange[0] || v.DistanceM > c.wantRange[1]) {
			t.Errorf("%s: 距离 %.2f 不在预期范围 %v", c.name, v.DistanceM, c.wantRange)
		}
	}
	// 非法坐标
	if v := checkGeofence(91, 119, 10, cLat, cLng, 150); v.OK || v.Reason != "invalid" {
		t.Errorf("纬度 91 应判 invalid: %+v", v)
	}
	if v := checkGeofence(cLat, 181, 10, cLat, cLng, 150); v.OK || v.Reason != "invalid" {
		t.Errorf("经度 181 应判 invalid: %+v", v)
	}
	if v := checkGeofence(math.NaN(), cLng, 10, cLat, cLng, 150); v.OK || v.Reason != "invalid" {
		t.Errorf("NaN 纬度应判 invalid: %+v", v)
	}

	// 提示文案（多围栏越界反馈：距所选围栏中心、超出有效边界）与设备标识
	msg := geoOutOfRangeMessage("in", geoEvaluation{
		Fence: Fence{ID: "F-A", Name: "食堂北门", RadiusM: 150}, RadiusM: 150,
		DistanceM: 428.4, ToleranceM: 4, AllowedM: 154, ExceededM: 274.4,
	})
	for _, want := range []string{"距食堂北门中心 428 米", "超出范围约 274 米", "围栏 150 米", "容差 4 米"} {
		if !strings.Contains(msg, want) {
			t.Errorf("围栏外提示缺少 %q: %s", want, msg)
		}
	}
	if !strings.Contains(geoLowAccuracyMessage(120), "精度不足") || !strings.Contains(geoLowAccuracyMessage(0.4), "数据异常") {
		t.Error("低精度提示文案不符合预期")
	}
	for _, ok := range []string{"dev-12345678", "ABCDEFGH", "a-b_c-d12345"} {
		if !validDeviceID(ok) {
			t.Errorf("设备标识 %q 应合法", ok)
		}
	}
	for _, bad := range []string{"", "short", "has space 123", "中文设备标识12345", strings.Repeat("a", 65)} {
		if validDeviceID(bad) {
			t.Errorf("设备标识 %q 应非法", bad)
		}
	}

	// 瞬移判定
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	a, b := geoOffset(25.5118, 119.04833, 0, 0)
	c, d := geoOffset(25.44873, 119.00392, 0, 0)
	if bad, dist, sec, speed := geoJump(now.Add(-60*time.Second), now, a, b, c, d); !bad || sec != 60 || speed < 400 {
		t.Errorf("60 秒跨校区约 8 公里应判瞬移: bad=%v dist=%.1f sec=%.0f speed=%.1f", bad, dist, sec, speed)
	}
	if bad, _, _, _ := geoJump(now.Add(-10*time.Minute), now, a, b, c, d); bad {
		t.Error("10 分钟跨校区（约 50 km/h）不应判瞬移")
	}
	latNear, lngNear := geoOffset(25.5118, 119.04833, 500, 0)
	if bad, _, _, _ := geoJump(now.Add(-2*time.Second), now, a, b, latNear, lngNear); bad {
		t.Error("移动不足 1 公里不应判瞬移")
	}
	if bad, _, _, _ := geoJump(now.Add(-2*time.Second), now, a, b, c, d); !bad {
		t.Error("2 秒跨校区应判瞬移")
	}

	// 种子证据：确定、位于围栏内、彼此有区分
	lat1, lng1, acc1, dist1 := seedGeoEvidence(25.510, 119.04713, "U-STU2", "in")
	lat2, lng2, acc2, dist2 := seedGeoEvidence(25.510, 119.04713, "U-STU2", "in")
	if lat1 != lat2 || lng1 != lng2 || acc1 != acc2 || dist1 != dist2 {
		t.Error("同输入种子证据应确定")
	}
	if dist1 >= 45 || acc1 < 6 || acc1 > 15 {
		t.Errorf("种子证据距离/精度超出预期: dist=%.1f acc=%.1f", dist1, acc1)
	}
	if HaversineMeters(lat1, lng1, 25.510, 119.04713) > 150 {
		t.Error("种子证据应位于围栏内")
	}
}

func TestActivityGeoValidationAndSeed(t *testing.T) {
	e := newTestEnv(t)
	host := e.login("host")

	// 发布必填：缺失经纬度
	body := e.activityBody("定位必填校验", 10)
	delete(body, "geo_lat")
	delete(body, "geo_lng")
	r := e.fail(http.MethodPost, "/activities", host, body, 422, "VALIDATION_ERROR")
	if str(r["field"]) != "geo_lat" {
		t.Errorf("缺失定位应定位到 geo_lat，实际 %v", r["field"])
	}
	// 字段范围
	badCases := []struct {
		key string
		val any
	}{
		{"geo_lat", 91}, {"geo_lat", -90.1}, {"geo_lng", 181}, {"geo_lng", -180.5},
		{"geo_radius_m", 20}, {"geo_radius_m", 501},
	}
	for _, c := range badCases {
		b := e.activityBody("定位范围校验", 10)
		b[c.key] = c.val
		er := e.fail(http.MethodPost, "/activities", host, b, 422, "VALIDATION_ERROR")
		if str(er["field"]) != c.key {
			t.Errorf("%s=%v 应报字段 %s，实际 %v", c.key, c.val, c.key, er["field"])
		}
	}
	b := e.activityBody("坐标零点校验", 10)
	b["geo_lat"], b["geo_lng"] = 0, 0
	er := e.fail(http.MethodPost, "/activities", host, b, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "geo_lat" {
		t.Errorf("0,0 坐标应报 geo_lat，实际 %v", er["field"])
	}

	// 草稿允许暂不填坐标；发布后坐标与半径可回读且被锁定
	dr := e.ok(http.MethodPost, "/activities", host, map[string]any{"title": "定位草稿", "campus": "紫霄校区", "publish": false})
	did, dv := str(dr["id"]), num(dr["version"])
	draft := findActivity(t, e.state(host), did)
	if str(draft["status"]) != "draft" || draft["geo_lat"] != nil || num(draft["geo_radius_m"]) != DefaultGeoRadiusM {
		t.Errorf("草稿定位字段不符合预期: %v", draft)
	}
	pub := e.activityBody("带围栏发布", 12)
	pub["geo_lat"], pub["geo_lng"], pub["geo_radius_m"] = 25.4493, 119.0043, 120
	pub["publish"], pub["version"] = true, dv
	pr := e.ok(http.MethodPatch, "/activities/"+did, host, pub)
	pv := num(pr["version"])
	act := findActivity(t, e.state(host), did)
	if math.Abs(numF(act["geo_lat"])-25.4493) > 1e-9 || math.Abs(numF(act["geo_lng"])-119.0043) > 1e-9 || num(act["geo_radius_m"]) != 120 {
		t.Errorf("发布后定位字段回读不正确: %v", act)
	}
	// 发布后发布者仍可管理签到范围（中心坐标与围栏半径），改动即时生效并递增版本
	up := e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"geo_lat": 25.45, "geo_lng": 119.01, "geo_radius_m": 300, "version": pv})
	pv = num(up["version"])
	act = findActivity(t, e.state(host), did)
	if math.Abs(numF(act["geo_lat"])-25.45) > 1e-9 || math.Abs(numF(act["geo_lng"])-119.01) > 1e-9 || num(act["geo_radius_m"]) != 300 {
		t.Errorf("发布后管理签到范围未生效: %v", act)
	}
	// 范围越界仍校验
	e.fail(http.MethodPatch, "/activities/"+did, host, map[string]any{"geo_radius_m": 501, "version": pv}, 422, "VALIDATION_ERROR")
	// 履约字段（名称等）发布后仍锁定
	if er := e.fail(http.MethodPatch, "/activities/"+did, host, map[string]any{"title": "改名活动", "version": pv}, 409, "FIELD_LOCKED"); str(er["field"]) != "title" {
		t.Errorf("发布后修改 title 应锁定到该字段，实际 %v", er["field"])
	}

	// 种子数据完整性：除草稿外全部配置了合法围栏；考勤事件与拦截演示数据就位
	var bad int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM activities WHERE status <> 'draft' AND (geo_lat IS NULL OR geo_lng IS NULL OR geo_radius_m < $1 OR geo_radius_m > $2)`, MinGeoRadiusM, MaxGeoRadiusM).Scan(&bad); err != nil {
		t.Fatalf("查询种子坐标失败: %v", err)
	}
	if bad != 0 {
		t.Errorf("有 %d 场非草稿种子活动缺少合法定位围栏", bad)
	}
	var eventsNoGeo int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM attendance_events WHERE geo_status <> 'ok' OR distance_m IS NULL OR accuracy_m IS NULL OR device_id = ''`).Scan(&eventsNoGeo); err != nil {
		t.Fatalf("查询种子考勤定位失败: %v", err)
	}
	if eventsNoGeo != 0 {
		t.Errorf("有 %d 条种子考勤事件缺少定位证据", eventsNoGeo)
	}
	hs := e.state(host)
	rec := recordOfStudent(t, hs, "A-C01", "U-C29")
	if num(rec["geo_rejection_count"]) != 1 {
		t.Errorf("组 C 第 29 人应带 1 次围栏外拦截，实际 %v", rec["geo_rejection_count"])
	}
	rejs, _ := rec["geo_rejections"].([]any)
	if len(rejs) != 1 {
		t.Fatalf("拦截详情数量不对: %v", rec["geo_rejections"])
	}
	rj := rejs[0].(map[string]any)
	if str(rj["result"]) != "out_of_range" || math.Abs(numF(rj["distance_m"])-642.5) > 0.01 || str(rj["kind"]) != "in" {
		t.Errorf("种子拦截记录内容不正确: %v", rj)
	}
	// 学生乙 A-B01 只有签到：geo_in 有证据，geo_out 为 null
	stu2 := e.login("stu2")
	srec := recordOfStudent(t, e.state(stu2), "A-B01", "U-STU2")
	gin, _ := srec["geo_in"].(map[string]any)
	if gin == nil || str(gin["status"]) != "ok" || numF(gin["distance_m"]) <= 0 || numF(gin["accuracy_m"]) <= 0 {
		t.Errorf("种子签到定位证据缺失: %v", srec["geo_in"])
	}
	if srec["geo_out"] != nil {
		t.Errorf("缺签退记录的 geo_out 应为 null: %v", srec["geo_out"])
	}
	if _, leaked := gin["lat"]; leaked {
		t.Error("state 不应暴露原始纬度")
	}
}

func numF(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func TestGeoFenceAndAntiCheat(t *testing.T) {
	e := newTestEnv(t)
	host, stu1, stu2, s01, s02 := e.login("host"), e.login("stu1"), e.login("stu2"), e.login("s01"), e.login("s02")
	const cLat, cLng, radius = 25.5118, 119.04833, 150

	b := e.activityBody("定位防作弊集成测试", 10)
	b["geo_lat"], b["geo_lng"], b["geo_radius_m"] = cLat, cLng, radius
	id, v := e.createActivity(host, b)
	leader := e.login(testDefaultLeader)
	for _, tok := range []string{stu1, stu2, s01, s02} {
		e.enrollApproved(id, tok, leader)
	}
	now := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, now.Add(-10*time.Minute), now.Add(25*time.Minute))
	r := e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v})
	v = num(r["version"])
	codeIn := str(e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})["code"])

	att := func(tok string, kind, code string, opts ...reqOpt) hresp {
		body := map[string]any{"kind": kind, "code": code, "method": "manual"}
		return e.req(http.MethodPost, "/activities/"+id+"/attendance", tok, body, opts...)
	}
	evCount := func(studentID string) int {
		var n int
		if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM attendance_events WHERE activity_id=$1 AND student_id=$2`, id, studentID).Scan(&n); err != nil {
			t.Fatalf("count events: %v", err)
		}
		return n
	}
	rejCount := func(studentID string) int {
		var n int
		if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM geo_rejections WHERE activity_id=$1 AND student_id=$2`, id, studentID).Scan(&n); err != nil {
			t.Fatalf("count rejections: %v", err)
		}
		return n
	}
	near := func(north float64) (float64, float64) { return geoOffset(cLat, cLng, north, 0) }
	inLat, inLng := near(30)

	// 1) 缺少定位 / 精度异常 / 精度不足 / 围栏外 / 缺设备标识 / 设备标识格式：全部拒绝且不写考勤
	if er := att(stu1, "in", codeIn, noGeo()).Body; str(er["code"]) != "GEO_REQUIRED" {
		t.Fatalf("缺少定位应返回 GEO_REQUIRED: %v", er)
	}
	for _, acc := range []float64{0, 0.5, 81} {
		out := att(stu1, "in", codeIn, withGeo(cLat, cLng, acc))
		if out.Status != 422 || str(out.Body["code"]) != "GEO_ACCURACY_LOW" || str(out.Body["field"]) != "accuracy" {
			t.Errorf("精度 %.1f 应被 GEO_ACCURACY_LOW 拒绝: %d %v", acc, out.Status, out.Body)
		}
	}
	farLat, farLng := near(300)
	out := att(stu1, "in", codeIn, withGeo(farLat, farLng, 10))
	if out.Status != 422 || str(out.Body["code"]) != "GEO_OUT_OF_RANGE" || str(out.Body["field"]) != "lat" {
		t.Fatalf("围栏外应被 GEO_OUT_OF_RANGE 拒绝: %d %v", out.Status, out.Body)
	}
	if d := numF(out.Body["distance_m"]); d < 295 || d > 305 {
		t.Errorf("围栏外 distance_m 应约 300，实际 %v", out.Body["distance_m"])
	}
	if num(out.Body["radius_m"]) != radius || out.Body["tolerance_m"] == nil || out.Body["allowed_m"] == nil {
		t.Errorf("围栏外响应缺少阈值明细: %v", out.Body)
	}
	if msg := str(out.Body["message"]); !strings.Contains(msg, "距测试集合点中心") || !strings.Contains(msg, "超出范围约") || !strings.Contains(msg, "签到需在围栏") {
		t.Errorf("围栏外提示应说明距所选围栏中心、超出范围与签到围栏要求: %v", out.Body["message"])
	}
	if er := att(stu1, "in", codeIn, withGeo(cLat, cLng, 10), noDevice()).Body; str(er["code"]) != "DEVICE_REQUIRED" {
		t.Errorf("缺设备标识应返回 DEVICE_REQUIRED: %v", er)
	}
	if er := att(stu1, "in", codeIn, withGeo(cLat, cLng, 10), withDevice("bad id!")).Body; str(er["code"]) != "DEVICE_REQUIRED" {
		t.Errorf("非法设备标识应返回 DEVICE_REQUIRED: %v", er)
	}
	if evCount("U-STU1") != 0 {
		t.Fatalf("被拒绝的尝试不应写入考勤事件")
	}
	// 1 missing + 3 accuracy + 1 out_of_range + 2 device = 7
	if got := rejCount("U-STU1"); got != 7 {
		t.Errorf("学生甲应留下 7 条拦截记录，实际 %d", got)
	}
	// 错误短码仍优先按原逻辑返回 CODE_INVALID，不写拦截日志
	wrong := "000000"
	if codeIn == wrong {
		wrong = "111111"
	}
	if er := att(s02, "in", wrong, withGeo(cLat, cLng, 10), withDevice("device-s02-0001")).Body; str(er["code"]) != "CODE_INVALID" {
		t.Errorf("错码应返回 CODE_INVALID: %v", er)
	}
	if rejCount("U-S02") != 0 {
		t.Error("错码不应记入围栏拦截日志")
	}

	// 2) 边界与容差：154 米 + 精度 12（容差 6，允许 156）通过；160 米拒绝
	okLat, okLng := near(154)
	rin := att(stu1, "in", codeIn, withGeo(okLat, okLng, 12), withDevice("device-stu1-0001"))
	if rin.Status != 200 || rin.Body["already"] != false {
		t.Fatalf("容差边界内签到应成功: %d %v", rin.Status, rin.Body)
	}
	geoResp, _ := rin.Body["geo"].(map[string]any)
	if geoResp == nil || str(geoResp["status"]) != "ok" || numF(geoResp["distance_m"]) < 153 || numF(geoResp["distance_m"]) > 155 || numF(geoResp["accuracy_m"]) != 12 || num(geoResp["radius_m"]) != radius {
		t.Errorf("签到成功响应 geo 不正确: %v", rin.Body["geo"])
	}
	var dbLat, dbLng, dbAcc, dbDist float64
	var dbGeo, dbDev string
	if err := e.app.DB.QueryRow(context.Background(), `SELECT lat,lng,accuracy_m,distance_m,geo_status,device_id FROM attendance_events WHERE activity_id=$1 AND student_id='U-STU1' AND kind='in'`, id).Scan(&dbLat, &dbLng, &dbAcc, &dbDist, &dbGeo, &dbDev); err != nil {
		t.Fatalf("读取签到事件定位失败: %v", err)
	}
	wantDev := deviceKeyOf("device-stu1-0001")
	if math.Abs(dbLat-okLat) > 1e-9 || math.Abs(dbLng-okLng) > 1e-9 || dbAcc != 12 || dbGeo != "ok" || dbDev != wantDev || dbDist < 153 || dbDist > 155 {
		t.Errorf("签到事件落库定位不正确: lat=%v lng=%v acc=%v dist=%v geo=%v dev=%v", dbLat, dbLng, dbAcc, dbDist, dbGeo, dbDev)
	}
	if strings.Contains(dbDev, "device-stu1") || len(dbDev) != 64 {
		t.Errorf("设备标识应以摘要形式落库，实际 %q", dbDev)
	}
	far2Lat, far2Lng := near(160)
	o2 := att(stu2, "in", codeIn, withGeo(far2Lat, far2Lng, 12), withDevice("device-stu2-0001"))
	if o2.Status != 422 || str(o2.Body["code"]) != "GEO_OUT_OF_RANGE" {
		t.Errorf("160 米超过 156 米容许上限应拒绝: %d %v", o2.Status, o2.Body)
	}
	if evCount("U-STU2") != 0 {
		t.Error("围栏外尝试不应写入学生乙考勤")
	}

	// 3) 同设备多账号代签：s01 使用 stu1 已用设备 → DEVICE_SHARED
	sh := att(s01, "in", codeIn, withGeo(cLat, cLng, 10), withDevice("device-stu1-0001"))
	if sh.Status != 409 || str(sh.Body["code"]) != "DEVICE_SHARED" {
		t.Fatalf("同设备为其他同学签到应返回 409 DEVICE_SHARED: %d %v", sh.Status, sh.Body)
	}
	if evCount("U-S01") != 0 {
		t.Error("设备冲突不应写入考勤")
	}
	// 更换本人设备后成功
	ok := att(s01, "in", codeIn, withGeo(inLat, inLng, 15), withDevice("device-s01-0001"))
	if ok.Status != 200 {
		t.Fatalf("s01 使用本人设备应签到成功: %d %v", ok.Status, ok.Body)
	}

	// 4) 记录 JSON：定位证据不含原始坐标，拦截次数可查
	rec := recordOfStudent(t, e.state(host), id, "U-STU1")
	geoIn, _ := rec["geo_in"].(map[string]any)
	_, leakedLat := geoIn["lat"]
	if geoIn == nil || str(geoIn["status"]) != "ok" || leakedLat {
		t.Errorf("记录 geo_in 不符合预期: %v", rec["geo_in"])
	}
	if num(rec["geo_rejection_count"]) != 7 {
		t.Errorf("记录 geo_rejection_count 应为 7，实际 %v", rec["geo_rejection_count"])
	}
	// 学生只看到自己的拦截记录；其他学生看不到 U-STU1 的定位
	if srec := recordOfStudent(t, e.state(stu2), id, "U-STU2"); num(srec["geo_rejection_count"]) != 1 {
		t.Errorf("学生乙应只看到自己的 1 次拦截，实际 %v", srec["geo_rejection_count"])
	}

	// 4.1) 连续 8 次定位拦截后暂时锁定 60 秒，避免暴力试探围栏边界
	for i := 0; i < GeoMaxFailures; i++ {
		er := att(s02, "in", codeIn, withGeo(farLat, farLng, 10), withDevice("device-s02-limit1"))
		if er.Status != 422 || str(er.Body["code"]) != "GEO_OUT_OF_RANGE" {
			t.Fatalf("第 %d 次围栏外尝试应返回 422 GEO_OUT_OF_RANGE: %d %v", i+1, er.Status, er.Body)
		}
	}
	if lock := att(s02, "in", codeIn, withGeo(cLat, cLng, 10), withDevice("device-s02-limit1")); lock.Status != 429 || str(lock.Body["code"]) != "TOO_MANY_REQUESTS" || num(lock.Body["retry_after"]) < 1 {
		t.Fatalf("连续 %d 次拦截后应暂停 60 秒并返回 429: %d %v", GeoMaxFailures, lock.Status, lock.Body)
	}
	if evCount("U-S02") != 0 {
		t.Error("锁定期间的定位尝试不应写入考勤")
	}

	// 5) 切换签退后同样校验：低精度、围栏外均拒绝；现场定位通过
	r = e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "switch_out", "version": v})
	v = num(r["version"])
	codeOut := str(e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})["code"])
	if out := att(stu1, "out", codeOut, withGeo(cLat, cLng, 0.6), withDevice("device-stu1-0001")); out.Status != 422 || str(out.Body["code"]) != "GEO_ACCURACY_LOW" {
		t.Errorf("签退低精度应拒绝: %d %v", out.Status, out.Body)
	}
	if out := att(stu1, "out", codeOut, withGeo(farLat, farLng, 10), withDevice("device-stu1-0001")); out.Status != 422 || str(out.Body["code"]) != "GEO_OUT_OF_RANGE" || !strings.Contains(str(out.Body["message"]), "签退需在围栏") || !strings.Contains(str(out.Body["message"]), "超出范围约") {
		t.Errorf("签退围栏外应拒绝并说明签退围栏要求与超出距离: %d %v", out.Status, out.Body)
	}
	outOK := att(stu1, "out", codeOut, withGeo(inLat, inLng, 15), withDevice("device-stu1-0001"))
	if outOK.Status != 200 || str(outOK.Body["kind"]) != "out" {
		t.Fatalf("签退现场定位应成功: %d %v", outOK.Status, outOK.Body)
	}
	rec = recordOfStudent(t, e.state(host), id, "U-STU1")
	geoOut, _ := rec["geo_out"].(map[string]any)
	if geoOut == nil || str(geoOut["status"]) != "ok" || numF(geoOut["distance_m"]) < 29 || numF(geoOut["distance_m"]) > 31 {
		t.Errorf("签退定位证据不正确: %v", rec["geo_out"])
	}
	if num(rec["geo_rejection_count"]) != 9 {
		t.Errorf("签退两次失败后拦截总数应为 9，实际 %v", rec["geo_rejection_count"])
	}
}

func TestGeoTeleport(t *testing.T) {
	e := newTestEnv(t)
	host, s01 := e.login("host"), e.login("s01")
	zLat, zLng := seedVenueGeo["A-101"].Lat, seedVenueGeo["A-101"].Lng
	xLat, xLng := seedVenueGeo["A-103"].Lat, seedVenueGeo["A-103"].Lng

	// 两场相邻时段（明天 10–12、12–14）分别位于相距约 8 公里的两个校区，同一学生均可报名
	bA := e.activityBody("瞬移测试场 A", 5)
	bA["geo_lat"], bA["geo_lng"], bA["geo_radius_m"] = zLat, zLng, 150
	idA, vA := e.createActivity(host, bA)
	bB := e.activityBody("瞬移测试场 B", 5)
	bB["start_at"], bB["deadline"], bB["end_at"] = e.iso(e.dayAt(1, 12, 0)), e.iso(e.dayAt(1, 12, 0)), e.iso(e.dayAt(1, 14, 0))
	bB["geo_lat"], bB["geo_lng"], bB["geo_radius_m"] = xLat, xLng, 150
	idB, vB := e.createActivity(host, bB)
	leader := e.login(testDefaultLeader)
	for _, id := range []string{idA, idB} {
		e.enrollApproved(id, s01, leader)
	}
	// 平移到此刻：A 正在签到，B 紧随其后也已开场（允许 15 分钟内提前开场）
	now := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, idA, now.Add(-10*time.Minute), now.Add(25*time.Second))
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, idB, now.Add(25*time.Second), now.Add(25*time.Minute))
	e.ok(http.MethodPost, "/activities/"+idA+"/actions", host, map[string]any{"action": "open", "version": vA})
	e.ok(http.MethodPost, "/activities/"+idB+"/actions", host, map[string]any{"action": "open", "version": vB})
	codeA := str(e.ok(http.MethodPost, "/activities/"+idA+"/rounds", host, map[string]any{})["code"])
	codeB := str(e.ok(http.MethodPost, "/activities/"+idB+"/rounds", host, map[string]any{})["code"])

	att := func(id, code string, lat, lng, acc float64) hresp {
		return e.req(http.MethodPost, "/activities/"+id+"/attendance", s01,
			map[string]any{"kind": "in", "code": code, "method": "manual"},
			withGeo(lat, lng, acc), withDevice("device-s01-teleport"))
	}
	if r := att(idA, codeA, zLat, zLng, 10); r.Status != 200 {
		t.Fatalf("A 场现场签到应成功: %d %v", r.Status, r.Body)
	}
	// 几乎同时出现在 8 公里外的 B 场 → 判为定位跳变
	rb := att(idB, codeB, xLat, xLng, 10)
	if rb.Status != 422 || str(rb.Body["code"]) != "GEO_TELEPORT" {
		t.Fatalf("跨校区瞬移应返回 422 GEO_TELEPORT: %d %v", rb.Status, rb.Body)
	}
	if msg := str(rb.Body["message"]); !strings.Contains(msg, "疑似位置跳变") || !strings.Contains(msg, "公里") {
		t.Errorf("瞬移提示不清晰: %s", msg)
	}
	if numF(rb.Body["jump_distance_m"]) < 7000 || rb.Body["elapsed_seconds"] == nil {
		t.Errorf("瞬移响应缺少距离/间隔明细: %v", rb.Body)
	}
	var cnt int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM attendance_events WHERE activity_id=$1 AND student_id='U-S01'`, idB).Scan(&cnt); err != nil {
		t.Fatalf("查询 B 场考勤失败: %v", err)
	}
	if cnt != 0 {
		t.Errorf("瞬移拦截不应写入 B 场考勤，实际 %d", cnt)
	}
	var rej int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM geo_rejections WHERE activity_id=$1 AND student_id='U-S01' AND result='geo_jump'`, idB).Scan(&rej); err != nil {
		t.Fatalf("查询瞬移拦截失败: %v", err)
	}
	if rej != 1 {
		t.Errorf("应记录 1 条 geo_jump 拦截，实际 %d", rej)
	}
}
