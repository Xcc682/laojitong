package app

import (
	"net/http"
	"testing"
)

func TestAudienceScopingAndDirectImport(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	stu1 := e.login("stu1") // 24会计1班 (管理学院, 会计)
	s05 := e.login("s05")   // 24会计2班 (管理学院, 会计) — testDefaultLeader
	s06 := e.login("s06")   // 24会计2班 (管理学院, 会计) — 非带队人
	c01 := e.login("c01")   // 25电商1班 (管理学院, 电商)

	// 1) audience/options 树形接口返回学院 -> 专业 -> 班级人数
	opt := e.ok(http.MethodGet, "/audience/options", admin, nil)
	cols, _ := opt["colleges"].([]any)
	if len(cols) < 2 {
		t.Fatalf("expected >=2 colleges in audience options, got %v", opt)
	}

	// 2) 创建仅面向「24会计1班」的活动，并直接导入 stu2 + 1 个未知账号
	body := e.activityBody("会计1班定向值日", 5)
	body["audience_scope"] = "class"
	body["audience_targets"] = []map[string]any{
		{"class_id": "CLS-ACC1", "college_id": "COL-MGMT", "label": "24会计1班"},
	}
	body["pre_enroll_accounts"] = []string{"stu2", "nonexistent-999"}
	actID, _ := e.createActivity(admin, body)

	// stu1 (同班) 可见；s05 (本场带队人，虽在 CLS-ACC2) 仍可见；s06 (CLS-ACC2 普通学生) 不可见且强行报名被拒 403
	st1Acts := e.state(stu1)["activities"].([]any)
	if !hasActID(st1Acts, actID) {
		t.Fatalf("stu1 in CLS-ACC1 must see class-scoped activity")
	}
	if !hasActID(e.state(s05)["activities"].([]any), actID) {
		t.Fatalf("leader s05 must still see activity even outside target class")
	}
	s06Acts := e.state(s06)["activities"].([]any)
	if hasActID(s06Acts, actID) {
		t.Fatalf("s06 in CLS-ACC2 must NOT see CLS-ACC1 activity")
	}
	e.fail(http.MethodPut, "/activities/"+actID+"/enrollment", s06, map[string]any{"active": true}, 403, "FORBIDDEN")

	// stu2 被直接导入：直接为 active + 已占 1 个名额（剩余 4 个）
	stu2 := e.login("stu2")
	actOfStu2 := findAct(t, e.state(stu2), actID)
	if str(actOfStu2["enrollment_state"]) != "active" || num(actOfStu2["count"]) != 1 {
		t.Fatalf("imported stu2 must be active immediately with count=1: %v", actOfStu2)
	}
	if rec := recordOfStudent(t, e.state(stu2), actID, "U-STU2"); rec == nil {
		t.Fatalf("imported stu2 must have an active record row immediately")
	}

	// 3) 跨班补录导入 c01（即便不在发布对象内，导入后也立即可见并直接 active！）
	imp := e.ok(http.MethodPost, "/activities/"+actID+"/import-participants", admin, map[string]any{
		"accounts": []string{"c01", "stu2", "ghost-id"},
	})
	res := imp["result"].(map[string]any)
	if num(res["count"]) != 2 || num(res["remaining"]) != 3 {
		t.Fatalf("expected count=2 remaining=3 after import, got %v", res)
	}
	if len(res["already_active"].([]any)) != 1 || len(res["not_found"].([]any)) != 1 {
		t.Fatalf("expected 1 already_active and 1 not_found, got %v", res)
	}
	c01Acts := e.state(c01)["activities"].([]any)
	if !hasActID(c01Acts, actID) {
		t.Fatalf("imported c01 must see activity even outside target class")
	}

	// 4) 剩余名额不足时导入 4 人应被拒绝 422
	e.fail(http.MethodPost, "/activities/"+actID+"/import-participants", admin, map[string]any{
		"accounts": []string{"stu1", "s01", "s02", "s03"},
	}, 422, "VALIDATION_ERROR")

	// 5) 专业定向：仅面向管理学院「会计」专业 → stu1/s06 可见，c02 (电商) 不可见
	c02 := e.login("c02")
	mBody := e.activityBody("会计专业专场", 10)
	mBody["start_at"] = e.iso(e.dayAt(2, 10, 0))
	mBody["end_at"] = e.iso(e.dayAt(2, 12, 0))
	mBody["deadline"] = e.iso(e.dayAt(2, 10, 0))
	mBody["audience_scope"] = "major"
	mBody["audience_targets"] = []map[string]any{
		{"college_id": "COL-MGMT", "major": "会计", "label": "管理学院 · 会计"},
	}
	mID, _ := e.createActivity(admin, mBody)
	if !hasActID(e.state(stu1)["activities"].([]any), mID) || !hasActID(e.state(s06)["activities"].([]any), mID) {
		t.Fatalf("accounting students must see major-scoped activity")
	}
	if hasActID(e.state(c02)["activities"].([]any), mID) {
		t.Fatalf("ecommerce student must NOT see accounting major-scoped activity")
	}

	// 6) 发布时 scope != all 且无目标应返回 422
	bad := e.activityBody("空目标定向活动", 10)
	bad["audience_scope"] = "class"
	bad["audience_targets"] = []map[string]any{}
	e.fail(http.MethodPost, "/activities", admin, bad, 422, "VALIDATION_ERROR")
}

func hasActID(acts []any, id string) bool {
	for _, a := range acts {
		if str(a.(map[string]any)["id"]) == id {
			return true
		}
	}
	return false
}
func findAct(t *testing.T, st map[string]any, id string) map[string]any {
	t.Helper()
	for _, a := range st["activities"].([]any) {
		m := a.(map[string]any)
		if str(m["id"]) == id {
			return m
		}
	}
	t.Fatalf("activity %s not found in state", id)
	return nil
}
