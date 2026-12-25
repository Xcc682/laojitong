package app

import (
	"net/http"
	"testing"
	"time"
)

// TestAttendanceDirectSubmit 验证无需预选活动的统一签到/签退入口 /attendance/submit：
// - 6 位现场码直接匹配本人已报名且正在进行中的活动（含签到与签退阶段）
// - 动态二维码载荷直接识别活动与阶段
// - 未报名学生或错误码会被拒绝
func TestAttendanceDirectSubmit(t *testing.T) {
	e := newTestEnv(t)
	host := e.login("host")
	leader := e.login(testDefaultLeader)
	stu1 := e.login("stu1")
	stu2 := e.login("stu2")

	const cLat, cLng, radius = 25.5118, 119.04833, 150
	now := e.now().Truncate(time.Second)

	// 活动 1：6 位现场码
	b1 := e.activityBody("直达输码测试", 10)
	b1["geo_lat"], b1["geo_lng"], b1["geo_radius_m"] = cLat, cLng, radius
	b1["attendance_mode"] = "code"
	id1, v1 := e.createActivity(host, b1)
	e.enrollApproved(id1, stu1, leader)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id1, now.Add(-5*time.Minute), now.Add(30*time.Minute))
	v1 = num(e.ok(http.MethodPost, "/activities/"+id1+"/actions", host, map[string]any{"action": "open", "version": v1})["version"])
	r1 := e.ok(http.MethodPost, "/activities/"+id1+"/rounds", host, map[string]any{})
	codeIn := str(r1["code"])
	if len(codeIn) != 6 {
		t.Fatalf("应生成 6 位签到码: %v", r1)
	}

	// 错误码拒绝（种子库可能已有其他进行中场次，可能返回 CODE_INVALID 或 VALIDATION_ERROR）
	bad := e.req(http.MethodPost, "/attendance/submit", stu1, map[string]any{"code": "000000", "method": "manual", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu1-bad"))
	if bad.Status != 422 || (str(bad.Body["code"]) != "CODE_INVALID" && str(bad.Body["code"]) != "VALIDATION_ERROR") {
		t.Fatalf("错码应返回 422: %d %v", bad.Status, bad.Body)
	}

	// 未报名学生无法通过直达入口签到
	un := e.req(http.MethodPost, "/attendance/submit", stu2, map[string]any{"code": codeIn, "method": "manual", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu2-un"))
	if un.Status != 422 {
		t.Fatalf("未报名学生应被拒绝: %d %v", un.Status, un.Body)
	}

	// stu1 正确输码签到成功，并返回 activity_id 与 kind
	okIn := e.req(http.MethodPost, "/attendance/submit", stu1, map[string]any{"code": codeIn, "method": "manual", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu1-ok"))
	if okIn.Status != 200 || str(okIn.Body["activity_id"]) != id1 || str(okIn.Body["kind"]) != "in" {
		t.Fatalf("直达输码签到应成功并回传活动信息: %d %v", okIn.Status, okIn.Body)
	}

	// 切换为签退阶段，输签退码成功
	_ = num(e.ok(http.MethodPost, "/activities/"+id1+"/actions", host, map[string]any{"action": "switch_out", "version": v1})["version"])
	rOut := e.ok(http.MethodPost, "/activities/"+id1+"/rounds", host, map[string]any{})
	codeOut := str(rOut["code"])
	okOut := e.req(http.MethodPost, "/attendance/submit", stu1, map[string]any{"code": codeOut, "method": "manual", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu1-ok"))
	if okOut.Status != 200 || str(okOut.Body["activity_id"]) != id1 || str(okOut.Body["kind"]) != "out" {
		t.Fatalf("直达输码签退应成功并回传签退阶段: %d %v", okOut.Status, okOut.Body)
	}

	// 活动 2：动态二维码直达扫码
	b2 := e.activityBody("直达扫码测试", 10)
	b2["geo_lat"], b2["geo_lng"], b2["geo_radius_m"] = cLat, cLng, radius
	b2["attendance_mode"] = "qr"
	id2, v2 := e.createActivity(host, b2)
	e.enrollApproved(id2, stu2, leader)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id2, now.Add(-5*time.Minute), now.Add(30*time.Minute))
	_ = num(e.ok(http.MethodPost, "/activities/"+id2+"/actions", host, map[string]any{"action": "open", "version": v2})["version"])
	r2 := e.ok(http.MethodPost, "/activities/"+id2+"/rounds", host, map[string]any{})
	qrPayload := str(r2["qr_payload"])

	badQR := e.req(http.MethodPost, "/attendance/submit", stu2, map[string]any{"code": "not-a-qr", "method": "scan", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu2-qr"))
	if badQR.Status != 422 {
		t.Fatalf("无效二维码载荷应返回 422: %d %v", badQR.Status, badQR.Body)
	}
	okQR := e.req(http.MethodPost, "/attendance/submit", stu2, map[string]any{"code": qrPayload, "method": "scan", "lat": cLat, "lng": cLng, "accuracy": 10}, withDevice("dev-stu2-qr"))
	if okQR.Status != 200 || str(okQR.Body["activity_id"]) != id2 || str(okQR.Body["kind"]) != "in" {
		t.Fatalf("直达扫码签到应成功并回传活动信息: %d %v", okQR.Status, okQR.Body)
	}
}
