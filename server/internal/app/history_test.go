package app

import (
	"net/http"
	"testing"
)

// TestStudentRankingsAndMyHistory 验证真实班级/学院/全校排名以及跨学期参加历史接口。
func TestStudentRankingsAndMyHistory(t *testing.T) {
	e := newTestEnv(t)
	stu2 := e.login("stu2")
	s05 := e.login("s05")

	// stu2 当前学期有 375 分钟，检查 rankings 三级口径均有效且满足 class <= college <= school 约束
	st := e.ok(http.MethodGet, "/state", stu2, nil)
	rk, ok := st["rankings"].(map[string]any)
	if !ok {
		t.Fatalf("学生 /state 应返回 rankings: %v", st)
	}
	cr, ct := num(rk["class_rank"]), num(rk["class_total"])
	colr, colt := num(rk["college_rank"]), num(rk["college_total"])
	sr, stot := num(rk["school_rank"]), num(rk["school_total"])
	if cr < 1 || cr > ct || colr < 1 || colr > colt || sr < 1 || sr > stot {
		t.Fatalf("排名越界: %v", rk)
	}
	if ct > colt || colt > stot {
		t.Fatalf("班级人数 <= 学院人数 <= 全校人数 不成立: %v", rk)
	}

	// s05 跨学期历史应包含上学期 A-OLD1（480 分钟）
	hist := e.ok(http.MethodGet, "/my-history", s05, nil)
	items := hist["items"].([]any)
	foundOld := false
	for _, it := range items {
		m := it.(map[string]any)
		if str(m["activity_id"]) == "A-OLD1" && str(m["record_status"]) == "approved" && num(m["minutes"]) == 480 {
			foundOld = true
		}
	}
	if !foundOld {
		t.Fatalf("s05 /my-history 应包含往期已认定活动 A-OLD1: %v", items)
	}
	if num(hist["total_approved_minutes"]) < 480 {
		t.Fatalf("s05 累计已认定时长应 >= 480: %v", hist["total_approved_minutes"])
	}

	// 管理员无权调用学生专属 /my-history
	admin := e.login("admin")
	e.fail(http.MethodGet, "/my-history", admin, nil, 403, "FORBIDDEN")
}
