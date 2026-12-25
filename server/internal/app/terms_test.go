package app

import (
	"net/http"
	"testing"
)

// TestStateTermSwitching 验证 GET /state 返回全部学期并支持 ?term_id= 切换查看往期记录。
func TestStateTermSwitching(t *testing.T) {
	e := newTestEnv(t)
	s05 := e.login("s05")

	cur := e.ok(http.MethodGet, "/state", s05, nil)
	termsRaw, ok := cur["terms"].([]any)
	if !ok || len(termsRaw) < 2 {
		t.Fatalf("应返回至少 2 个学期供切换: %v", cur["terms"])
	}
	var curID, prevID string
	for _, it := range termsRaw {
		m := it.(map[string]any)
		if m["is_current"] == true {
			curID = str(m["id"])
		} else {
			prevID = str(m["id"])
		}
	}
	if curID == "" || prevID == "" {
		t.Fatalf("应明确区分当前学期与往期学期: %v", termsRaw)
	}
	if str(cur["term"].(map[string]any)["id"]) != curID {
		t.Fatalf("默认应返回当前学期 %s: %v", curID, cur["term"])
	}

	// 切换到上一学期，应能看到 s05 的历史活动 A-OLD1、DEMO-0 规则与 480 分钟/0.50 学分
	prev := e.ok(http.MethodGet, "/state?term_id="+prevID, s05, nil)
	if str(prev["term"].(map[string]any)["id"]) != prevID {
		t.Fatalf("应返回指定往期学期 %s: %v", prevID, prev["term"])
	}
	if str(prev["rule"].(map[string]any)["rule_version"]) != "DEMO-0" {
		t.Fatalf("往期规则应为 DEMO-0: %v", prev["rule"])
	}
	acts := prev["activities"].([]any)
	if len(acts) != 1 || str(acts[0].(map[string]any)["id"]) != "A-OLD1" {
		t.Fatalf("往期活动应包含 A-OLD1: %v", acts)
	}
	stus := prev["students"].([]any)
	if len(stus) != 1 || num(stus[0].(map[string]any)["minutes"]) != 480 || str(stus[0].(map[string]any)["credit"]) != "granted" {
		t.Fatalf("s05 上学期应为 480 分钟已认定学分: %v", stus)
	}

	// 未知学期返回 404
	e.fail(http.MethodGet, "/state?term_id=NO-SUCH-TERM", s05, nil, 404, "NOT_FOUND")
}
