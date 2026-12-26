package app

import (
	"net/http"
	"testing"
	"time"
)

func TestStrictCheckinWindowEarlySwitchOutLedAndDashboard(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	stu1 := e.login("stu1")
	leader := e.login("s05")

	// 1. 创建明天 10:00-12:00 的活动，报名通过 stu1
	body := e.activityBody("严格时间窗校验活动", 5)
	body["leader_accounts"] = []string{"s05"}
	body["start_at"] = e.iso(e.dayAt(1, 10, 0))
	body["end_at"] = e.iso(e.dayAt(1, 12, 0))
	body["signup_start"] = e.iso(e.dayAt(0, 8, 0))
	body["deadline"] = e.iso(e.dayAt(1, 10, 0))
	id, v := e.createActivity(admin, body)
	e.enrollApproved(id, stu1, leader)

	now := e.now().Truncate(time.Second)

	// 2. 活动开始前 5 分钟：禁止提前开启签到（OpenBeforeStart=0）
	e.app.Cfg.OpenBeforeStart = 0
	e.exec(`UPDATE activities SET start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(5*time.Minute), now.Add(65*time.Minute))
	e.fail(http.MethodPost, "/activities/"+id+"/actions", admin, map[string]any{"action": "open", "version": v}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{}, 409, "PHASE_CHANGED")

	// 3. 到达活动时间内（已开始 5 分钟，距结束 55 分钟）：可以开启签到、下发签到码并签到
	e.exec(`UPDATE activities SET start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(-5*time.Minute), now.Add(55*time.Minute))
	openRes := e.ok(http.MethodPost, "/activities/"+id+"/actions", leader, map[string]any{"action": "open", "version": v})
	v = num(openRes["version"])
	rIn := e.ok(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{})
	if str(rIn["kind"]) != "in" {
		t.Fatalf("签到阶段 round kind 应为 in，实际 %v", rIn["kind"])
	}
	codeIn := str(rIn["code"])
	e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.5116, "lng": 119.0485, "accuracy": 10,
	})

	// 4. 活动进行中提前切换签退（距结束仍有 55 分钟）：允许提前切签退，切后绝不再发签到码、旧签到码失效
	swRes := e.ok(http.MethodPost, "/activities/"+id+"/actions", leader, map[string]any{"action": "switch_out", "version": v})
	if str(swRes["status"]) != "out" {
		t.Fatalf("应允许提前切换签退，实际 status=%v", swRes["status"])
	}
	rOut := e.ok(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{})
	if str(rOut["kind"]) != "out" {
		t.Fatalf("切到签退后绝不能展示签到码，实际 kind=%v", rOut["kind"])
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.5116, "lng": 119.0485, "accuracy": 10,
	}, 409, "PHASE_CHANGED")
	e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "out", "code": str(rOut["code"]), "method": "manual",
		"lat": 25.5116, "lng": 119.0485, "accuracy": 10,
	})

	// 5. 超过结束时间（end_at 已过 5 分钟）即使停留在 in 状态，也不允许生成签到码或签到
	e.exec(`UPDATE activities SET status='in', start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(-65*time.Minute), now.Add(-5*time.Minute))
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.5116, "lng": 119.0485, "accuracy": 10,
	}, 409, "PHASE_CHANGED")

	// 6. GET /api/v1/my-led-activities 返回该带队学生全部带队活动（含跨学期）
	led := e.ok(http.MethodGet, "/my-led-activities", leader, nil)
	ledItems, _ := led["items"].([]any)
	if len(ledItems) == 0 {
		t.Fatalf("s05 应能查到带队活动列表，实际为空: %v", led)
	}
	e.fail(http.MethodGet, "/my-led-activities", admin, nil, 403, "FORBIDDEN")

	// 7. GET /api/v1/reports/dashboard 返回全校与各学院统计看板
	dash := e.ok(http.MethodGet, "/reports/dashboard", admin, nil)
	ov, _ := dash["overview"].(map[string]any)
	cols, _ := dash["colleges"].([]any)
	if ov == nil || num(ov["total_students"]) <= 0 || len(cols) == 0 {
		t.Fatalf("数据看板 overview 或 colleges 异常: %v", dash)
	}
	e.fail(http.MethodGet, "/reports/dashboard", stu1, nil, 403, "FORBIDDEN")
}
