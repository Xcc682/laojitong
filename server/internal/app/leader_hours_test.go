package app

import (
	"testing"
	"time"
)

func TestLeaderMinutesAtClose(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	first, second := e.login("s05"), e.login("s06")
	total := func(tok string) int { return num(e.ok("GET", "/my-history", tok, nil)["total_approved_minutes"]) }
	before1, before2 := total(first), total(second)
	body := e.activityBody("带队时长结算", 5)
	body["leader_accounts"] = []string{"s05", "s06"}
	id, v := e.createActivity(admin, body)
	now := e.now().Truncate(time.Second)
	// 延后10分钟开场，提前结场，现场并无报名学生。
	e.exec("UPDATE activities SET status='in',start_at=$2,opened_at=$3,end_at=$4 WHERE id=$1", id, now.Add(-35*time.Minute), now.Add(-25*time.Minute-4*time.Second), now.Add(time.Hour))
	e.ok("POST", "/activities/"+id+"/actions", admin, chainData{"action": "close", "reason": "提前完成", "version": v})
	for _, tok := range []string{first, second} {
		state := e.state(tok)
		if num(findAct(t, state, id)["count"]) != 0 {
			t.Fatal("带队人占用了报名名额")
		}
		n := 0
		for _, raw := range e.ok("GET", "/my-history", tok, nil)["items"].([]any) {
			m := raw.(map[string]any)
			if str(m["activity_id"]) != id {
				continue
			}
			n++
			if num(m["minutes"]) != 25 || str(m["time_source"]) != "leader" || m["in_at"] != nil || m["out_at"] != nil || m["effective_start"] == nil || m["effective_end"] == nil {
				t.Fatalf("带队明细不正确 %v", m)
			}
			e.fail("POST", "/records/"+str(m["record_id"])+"/case", tok, chainData{"action": "submit", "version": 2}, 409, "INVALID_STATE")
		}
		if n != 1 {
			t.Fatalf("带队明细数量 %d", n)
		}
	}
	if total(first) != before1+25 || total(second) != before2+25 {
		t.Fatal("两位带队人的累计时长应各增加25分钟")
	}
	if num(e.ok("GET", "/reports/activities?format=json&activity_id="+id, e.login("audit"), nil)["total"]) != 0 {
		t.Fatal("学院审核员不应导出校级活动")
	}
	report := e.ok("GET", "/reports/activities?format=json&activity_id="+id, admin, nil)
	rows := report["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("导出带队行数 %d", len(rows))
	}
	for _, raw := range rows {
		row := raw.(map[string]any)
		if row["time_source"] != "带队时长" || num(row["minutes"]) != 25 {
			t.Fatalf("报表来源错误 %v", row)
		}
	}
	// 超窗自动结束，按真实开场至计划结束结算；重复读取不重复发放。
	auto, _ := e.createActivity(admin, e.activityBody("延后自动结场", 5))
	e.exec("UPDATE activities SET status='out',start_at=$2,opened_at=$3,end_at=$4 WHERE id=$1", auto, now.Add(-155*time.Minute), now.Add(-137*time.Minute), now.Add(-90*time.Minute))
	if total(first) != before1+72 || total(first) != before1+72 {
		t.Fatal("自动结算应仅新增47分钟")
	}
	// 同一时段不能重复计时。未开场关闭、历史已关闭场次不补计。
	overlap, _ := e.createActivity(admin, e.activityBody("重复时段", 5))
	e.exec("UPDATE activities SET status='in',start_at=$2,opened_at=$2,end_at=$3 WHERE id=$1", overlap, now.Add(-120*time.Minute), now.Add(-91*time.Minute))
	_ = e.state(first)
	unopened, ver := e.createActivity(admin, e.activityBody("未开场", 5))
	e.exec("UPDATE activities SET start_at=$2,end_at=$3 WHERE id=$1", unopened, now.Add(-350*time.Minute), now.Add(-310*time.Minute))
	e.ok("POST", "/activities/"+unopened+"/actions", admin, chainData{"action": "close", "reason": "未开展", "version": ver})
	historic, _ := e.createActivity(admin, e.activityBody("既往活动", 5))
	e.exec("UPDATE activities SET status='closed',start_at=$2,opened_at=$2,end_at=$3,closed_at=$3 WHERE id=$1", historic, now.Add(-230*time.Minute), now.Add(-200*time.Minute))
	if total(first) != before1+72 {
		t.Fatal("不应重复计时或回填旧场次")
	}
}
