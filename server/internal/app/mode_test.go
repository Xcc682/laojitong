package app

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAttendanceModesSeparateAndQRCodeAntiReplay 覆盖：现场码与二维码严格分离、
// 二维码轮次失效/过期不可重放、发布者在进行中仍可切换方式与签到范围。
func TestAttendanceModesSeparateAndQRCodeAntiReplay(t *testing.T) {
	e := newTestEnv(t)
	host, stu1, s01, stu2 := e.login("host"), e.login("stu1"), e.login("s01"), e.login("stu2")
	const cLat, cLng, radius = 25.5118, 119.04833, 120
	body := e.activityBody("核验方式集成测试", 10)
	body["geo_lat"], body["geo_lng"], body["geo_radius_m"] = cLat, cLng, radius
	body["attendance_mode"] = "qr"
	id, v := e.createActivity(host, body)
	for _, tok := range []string{stu1, s01, stu2} {
		e.ok(http.MethodPut, "/activities/"+id+"/enrollment", tok, map[string]any{"active": true})
	}
	stAct := findActivity(t, e.state(host), id)
	if str(stAct["attendance_mode"]) != "qr" {
		t.Fatalf("活动应记录二维码核验方式: %v", stAct)
	}
	now := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, now.Add(-10*time.Minute), now.Add(25*time.Minute))
	v = num(e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v})["version"])

	// 1) 二维码模式：只返回待编码载荷，不下发 6 位现场码
	r1 := e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	if str(r1["method"]) != "qr" || str(r1["code"]) != "" {
		t.Fatalf("二维码模式不应下发 6 位码: %v", r1)
	}
	payload1, rid1 := str(r1["qr_payload"]), str(r1["round_id"])
	if !strings.HasPrefix(payload1, "ljt|qr|2|"+id+"|in|"+rid1+"|") || len(payload1) < 50 {
		t.Fatalf("二维码载荷格式不符合契约: %q", payload1)
	}
	r1b := e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	if str(r1b["qr_payload"]) != payload1 || r1b["reused"] != true {
		t.Fatalf("同轮次应复用同一二维码载荷: %v", r1b)
	}
	// 未到场的合法定位与设备请求头
	geoOK := withGeo(cLat, cLng, 10)
	att := func(tok, kind, code, method string, opts ...reqOpt) hresp {
		all := []reqOpt{geoOK, withDevice("dev-" + tok[:6])}
		if len(opts) > 0 {
			all = opts
		}
		return e.req(http.MethodPost, "/activities/"+id+"/attendance", tok, map[string]any{"kind": kind, "code": code, "method": method}, all...)
	}

	// 2) 方式严格匹配：二维码模式拒绝手动短码；伪造/错场载荷判为 QR_INVALID
	if er := att(stu1, "in", "123456", "manual"); er.Status != 409 || str(er.Body["code"]) != "METHOD_MISMATCH" {
		t.Fatalf("二维码模式应拒绝手动输入: %d %v", er.Status, er.Body)
	}
	bad := "ljt|qr|2|" + id + "|in|" + rid1 + "|AAAAAAAAAAAAAAAAAAAAAAAA"
	if er := att(stu1, "in", bad, "scan"); er.Status != 422 || str(er.Body["code"]) != "QR_INVALID" {
		t.Fatalf("伪造二维码令牌应返回 QR_INVALID: %d %v", er.Status, er.Body)
	}
	if er := att(stu1, "in", strings.Replace(payload1, id, "ANOTHER", 1), "scan"); er.Status != 422 || str(er.Body["code"]) != "QR_INVALID" {
		t.Fatalf("异场二维码应被拒绝: %d %v", er.Status, er.Body)
	}
	// 3) 合法二维码 + 现场定位 → 成功；重复提交返回原回执
	ok := att(stu1, "in", payload1, "scan")
	if ok.Status != 200 || str(ok.Body["method"]) != "scan" || ok.Body["already"] != false {
		t.Fatalf("二维码签到应成功: %d %v", ok.Status, ok.Body)
	}
	again := att(stu1, "in", payload1, "scan")
	if again.Status != 200 || again.Body["already"] != true || str(again.Body["event_id"]) != str(ok.Body["event_id"]) {
		t.Fatalf("同阶段重复扫码应返回原回执: %d %v", again.Status, again.Body)
	}
	var evMethod, evRound string
	if err := e.app.DB.QueryRow(t.Context(), `SELECT input_method, round_id FROM attendance_events WHERE id=$1`, str(ok.Body["event_id"])).Scan(&evMethod, &evRound); err != nil {
		t.Fatal(err)
	}
	if evMethod != "scan" || evRound != rid1 {
		t.Fatalf("考勤事件应记录扫码方式与当前轮次: %s %s", evMethod, evRound)
	}

	// 4) 二维码令牌与轮次绑定：数据库过期后旧载荷立即失效，重新取轮次换新载荷
	e.exec(`UPDATE code_rounds SET expires_at=$2 WHERE id=$1`, rid1, now.Add(-time.Minute))
	r2 := e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	payload2, rid2 := str(r2["qr_payload"]), str(r2["round_id"])
	if rid2 == rid1 || payload2 == payload1 || r2["reused"] != false {
		t.Fatalf("过期后应生成新二维码轮次: %v", r2)
	}
	if er := att(s01, "in", payload1, "scan"); er.Status != 409 || str(er.Body["code"]) != "EXPIRED_CODE" {
		t.Fatalf("旧轮次二维码不得重放: %d %v", er.Status, er.Body)
	}

	// 5) 发布者在进行中切换核验方式：旧二维码立即停用；现场码模式不再返回二维码载荷，且拒绝扫码
	up := e.ok(http.MethodPatch, "/activities/"+id, host, map[string]any{"attendance_mode": "code", "version": v})
	v = num(up["version"])
	if str(findActivity(t, e.state(host), id)["attendance_mode"]) != "code" {
		t.Fatal("切换核验方式未保存")
	}
	if er := att(s01, "in", payload2, "scan"); er.Status != 409 || (str(er.Body["code"]) != "EXPIRED_CODE" && str(er.Body["code"]) != "METHOD_MISMATCH") {
		t.Fatalf("切换后旧二维码应立即失效: %d %v", er.Status, er.Body)
	}
	c1 := e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	if str(c1["method"]) != "code" || len(str(c1["code"])) != 6 || str(c1["qr_payload"]) != "" {
		t.Fatalf("现场码模式应只返回 6 位现场码: %v", c1)
	}
	if er := att(s01, "in", payload2, "scan"); er.Status != 409 || str(er.Body["code"]) != "METHOD_MISMATCH" {
		t.Fatalf("现场码模式应拒绝扫码方式: %d %v", er.Status, er.Body)
	}
	if er := att(s01, "in", str(c1["code"]), "manual"); er.Status != 200 || er.Body["already"] != false {
		t.Fatalf("现场码签到应成功: %d %v", er.Status, er.Body)
	}

	// 6) 进行中调整签到范围：扩大半径即时生效；履约字段仍锁定
	up = e.ok(http.MethodPatch, "/activities/"+id, host, map[string]any{"geo_radius_m": 260, "version": v})
	v = num(up["version"])
	if num(findActivity(t, e.state(host), id)["geo_radius_m"]) != 260 {
		t.Fatal("扩大围栏半径未生效")
	}
	// 距中心约 200 米：新半径 260 内、原半径 120 外；再用 300 米验证半径实时生效
	offLat, offLng := geoOffset(cLat, cLng, 200, 0)
	up2 := e.ok(http.MethodPatch, "/activities/"+id, host, map[string]any{"geo_radius_m": 300, "version": v})
	v = num(up2["version"])
	ok2 := e.req(http.MethodPost, "/activities/"+id+"/attendance", stu2, map[string]any{"kind": "in", "code": str(c1["code"]), "method": "manual"}, withGeo(offLat, offLng, 10), withDevice("dev-"+stu2[:6]))
	if ok2.Status != 200 {
		t.Fatalf("扩大半径后 200 米处应可签到: %d %v", ok2.Status, ok2.Body)
	}
	if num(ok2.Body["geo"].(map[string]any)["radius_m"]) != 300 {
		t.Fatalf("签到回执应记录最新围栏半径: %v", ok2.Body)
	}
	if er := e.fail(http.MethodPatch, "/activities/"+id, host, map[string]any{"title": "改名", "version": v}, 409, "FIELD_LOCKED"); str(er["field"]) != "title" {
		t.Fatalf("履约字段仍应锁定: %v", er)
	}
	var audits int
	if err := e.app.DB.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action='activity_field_settings' AND object_id=$1`, id).Scan(&audits); err != nil || audits < 2 {
		t.Fatalf("现场设置变更应写入审计日志: n=%d err=%v", audits, err)
	}
	// 7) 已结束活动不可再改现场设置
	cl := e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "close", "reason": "测试结束", "version": v})
	e.fail(http.MethodPatch, "/activities/"+id, host, map[string]any{"attendance_mode": "qr", "version": num(cl["version"])}, 409, "INVALID_STATE")
}
