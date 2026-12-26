package app

import (
	"testing"
	"time"
)

func TestStudentFieldLeader(t *testing.T) {
	e := newTestEnv(t)
	h, s, other := e.login("host"), e.login("stu2"), e.login("stu1")
	id, v := e.createActivity(h, e.activityBody("学生带队", 10))
	base := "/activities/" + id
	assign := func(acc string, v int) map[string]any { return map[string]any{"account": acc, "version": v} }
	e.fail("PUT", base+"/leader", s, assign("stu2", v), 403, "FORBIDDEN")
	e.fail("PUT", base+"/leader", h, assign("host2", v), 422, "VALIDATION_ERROR")
	e.ok("PUT", base+"/enrollment", other, map[string]any{"active": true})
	e.fail("PUT", base+"/leader", h, assign("stu1", v), 409, "TIME_CONFLICT")
	e.ok("PUT", base+"/leader", h, assign("stu2", v))
	e.fail("PUT", base+"/leader", h, assign("", v), 409, "STALE_VERSION")
	// 旧用例顶替的申请在开场前撤回，避免触发“有待审申请开场须确认”（待审拦截另由新用例覆盖）。
	wd := e.ok("PUT", base+"/enrollment", other, map[string]any{"active": false, "expected_state": "pending", "version": 1})
	if str(wd["enrollment_state"]) != "left" || str(wd["enrollment_action"]) != "withdraw" {
		t.Fatalf("撤回待审申请失败: %v", wd)
	}
	state := e.state(s)
	if len(recordsOf(state, id)) != 0 || findActivity(t, state, id)["leading"] != true || findActivity(t, state, id)["geo_lat"] != nil || findActivity(t, e.state(other), id)["leading"] != false {
		t.Fatal("学生带队不应共享其他学生记录或场地坐标")
	}
	e.fail("PUT", base+"/enrollment", s, map[string]any{"active": true}, 409, "LEADER_CONFLICT")
	overlap, _ := e.createActivity(h, e.activityBody("同期", 10))
	e.fail("PUT", "/activities/"+overlap+"/enrollment", s, map[string]any{"active": true}, 409, "TIME_CONFLICT")
	e.fail("POST", "/activities/"+overlap+"/rounds", s, map[string]any{}, 403, "FORBIDDEN")
	e.fail("POST", base+"/actions", s, map[string]any{"action": "cancel", "version": v + 1}, 404, "NOT_FOUND")
	e.fail("POST", base+"/completion", s, map[string]any{}, 403, "FORBIDDEN")
	e.fail("POST", "/credits", s, map[string]any{}, 403, "FORBIDDEN")
	// 学生带队人仍可报名其他活动（真实链路：指派带队 → 申请 → 审核通过）。
	e.assignLeaders(h, "A-101", testDefaultLeader)
	ap101 := e.enrollApproved("A-101", s, e.login(testDefaultLeader))
	if st101 := findActivity(t, e.state(s), "A-101"); st101["joined"] != true || st101["leading"] != false || str(st101["enrollment_state"]) != "active" || str(st101["enrollment_action"]) != "approve" {
		t.Fatalf("学生带队人报名其他活动后展示异常: %v", st101)
	}
	if recs := recordsOf(e.state(s), "A-101"); len(recs) != 1 || str(recs[0]["id"]) != str(ap101["record_id"]) {
		t.Fatalf("学生带队人报名其他活动应生成唯一记录: %v", recs)
	}
	now := e.now()
	e.exec("UPDATE activities SET start_at=$2,deadline=$2,end_at=$3 WHERE id=$1", id, now.Add(-time.Minute), now.Add(time.Hour))
	open := e.ok("POST", base+"/actions", s, map[string]any{"action": "open", "version": v + 1})
	rnd := e.ok("POST", base+"/rounds", s, map[string]any{})
	if rnd["kind"] != "in" {
		t.Fatal(rnd)
	}
	e.fail("POST", base+"/actions", s, map[string]any{"action": "switch_out", "version": open["version"]}, 409, "COMPLETION_PHOTO_REQUIRED")
	up := uploadTestCompletionPhoto(t, e, id, s)
	sw := e.ok("POST", base+"/actions", s, map[string]any{"action": "switch_out", "version": up["version"]})
	out := e.ok("POST", base+"/rounds", s, map[string]any{})
	if out["kind"] != "out" {
		t.Fatal(out)
	}
	e.ok("PUT", base+"/leader", h, assign("", num(sw["version"])))
	e.fail("POST", base+"/rounds", s, map[string]any{}, 403, "FORBIDDEN")
	fresh := e.ok("POST", base+"/rounds", h, map[string]any{})
	if out["round_id"] == fresh["round_id"] || findActivity(t, e.state(s), id)["leading"] == true {
		t.Fatal("撤回后旧码或权限未失效")
	}
}

func TestAdminActivityTeam(t *testing.T) {
	e := newTestEnv(t)
	admin, first, second, other := e.login("admin"), e.login("stu2"), e.login("s01"), e.login("stu1")
	id, v := e.createActivity(admin, e.activityBody("小组带队", 12))
	path := "/activities/" + id
	team := func(version int, accounts ...string) map[string]any {
		return map[string]any{"accounts": append([]string{}, accounts...), "version": version}
	}
	e.enrollApproved(id, other, e.login(testDefaultLeader))
	e.ok("PUT", path+"/leader", admin, team(v, "stu2", "s01", "s01"))
	v++
	e.ok("PUT", path+"/leader", admin, team(v, "s01", "stu2"))
	e.fail("PUT", path+"/leader", admin, team(v-1, "s01"), 409, "STALE_VERSION")
	e.fail("PUT", path+"/leader", admin, team(v, "stu2", "d01"), 422, "VALIDATION_ERROR")
	e.fail("PUT", path+"/leader", admin, team(v, "admin"), 422, "VALIDATION_ERROR")
	e.fail("PUT", path+"/leader", admin, team(v, "s01", "stu1"), 409, "TIME_CONFLICT")
	e.fail("PUT", path+"/leader", first, team(v, "s01"), 403, "FORBIDDEN")
	e.fail("PUT", path+"/leader", admin, map[string]any{"version": v, "account": ""}, 409, "MULTIPLE_LEADERS")
	a := findActivity(t, e.state(admin), id)
	if len(a["leaders"].([]any)) != 2 || num(a["version"]) != v || num(a["count"]) != 1 {
		t.Fatal("失败或重复提交改变了带队名单、版本或报名人数", a)
	}
	for _, who := range []string{first, second} {
		st := e.state(who)
		act := findActivity(t, st, id)
		if act["leading"] != true || act["joined"] == true || act["leaders"] != nil || act["leader_name"] != nil || len(recordsOf(st, id)) != 0 || st["user"].(map[string]any)["role"] != "student" {
			t.Fatal("带队身份与报名、隐私未隔离", act)
		}
		e.fail("PUT", path+"/enrollment", who, map[string]any{"active": true}, 409, "LEADER_CONFLICT")
	}
	same, sv := e.createActivity(admin, e.activityBody("同期", 12))
	e.fail("PUT", "/activities/"+same+"/leader", admin, team(sv, "s01"), 409, "TIME_CONFLICT")
	e.fail("PUT", "/activities/"+same+"/enrollment", second, map[string]any{"active": true}, 409, "TIME_CONFLICT")
	otherCollegeBody := e.activityBody("外院", 12)
	otherCollegeBody["leader_accounts"] = []string{"d01"} // host2 属机电学院，只能指派本院学生
	otherCollege, ov := e.createActivity(e.login("host2"), otherCollegeBody)
	e.fail("PUT", "/activities/"+otherCollege+"/leader", admin, team(ov, "s01"), 404, "NOT_FOUND")
	later := e.activityBody("另一场", 12)
	later["start_at"], later["deadline"], later["end_at"] = e.iso(e.dayAt(3, 8, 0)), e.iso(e.dayAt(3, 8, 0)), e.iso(e.dayAt(3, 10, 0))
	extra, ev := e.createActivity(admin, later)
	e.ok("PUT", "/activities/"+extra+"/leader", admin, team(ev, "s01"))
	e.ok("PUT", path+"/leader", admin, team(v, "s01"))
	if findActivity(t, e.state(first), id)["leading"] != false || findActivity(t, e.state(second), id)["leading"] != true {
		t.Fatal("撤回一人的授权影响了其他带队人")
	}
	e.ok("PUT", path+"/leader", admin, team(v+1))
	st := e.state(second)
	if findActivity(t, st, id)["leading"] != false || findActivity(t, st, extra)["leading"] != true {
		t.Fatal("清空本场名单影响了另一场")
	}
	if a := findActivity(t, e.state(admin), id); len(a["leaders"].([]any)) != 0 || num(a["count"]) != 1 {
		t.Fatalf("清空无待审场次名单后应无带队人且正式报名不变: %v", a)
	}
	// 清空后重新指派带队人，已撤权的 s01 可以参与者身份重新报名并通过审核。
	e.assignLeaders(admin, id, "s02")
	ap := e.enrollApproved(id, second, e.login("s02"))
	st = e.state(second)
	if act := findActivity(t, st, id); act["leading"] != false || act["joined"] != true || str(act["enrollment_state"]) != "active" || str(act["enrollment_action"]) != "approve" || num(act["count"]) != 2 {
		t.Fatalf("撤权后重新报名展示异常: %v", act)
	}
	if recs := recordsOf(e.state(admin), id); len(recs) != 2 || str(recordOfStudent(t, e.state(admin), id, "U-S01")["id"]) != str(ap["record_id"]) {
		t.Fatalf("撤权后重新报名应生成唯一记录且保留原正式记录: %v", recs)
	}
}

func TestLeaderMigration(t *testing.T) {
	e := newTestEnv(t)
	e.exec("ALTER TABLE activities ADD COLUMN leader_id text REFERENCES users(id)")
	e.exec("UPDATE activities SET leader_id='U-STU2' WHERE id='A-LIVE1'")
	e.exec("DELETE FROM users WHERE id='U-ADMIN'")
	e.exec("ALTER TABLE users DROP CONSTRAINT users_role_check, ADD CONSTRAINT users_role_check CHECK(role IN ('host','audit','student'))")
	e.exec(schemaSQL)
	a := findActivity(t, e.state(e.login("admin")), "A-LIVE1")
	if a["leader_name"] != "苏明远" {
		t.Fatal("未保留原带队人", a)
	}
	e.ok("PUT", "/activities/A-LIVE1/leader", e.login("admin"), map[string]any{"version": a["version"], "accounts": []string{}})
	e.exec(schemaSQL)
	if findActivity(t, e.state(e.login("stu2")), "A-LIVE1")["leading"] != false {
		t.Fatal("重复启动恢复了已撤回的授权")
	}
}
