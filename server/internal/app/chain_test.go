package app

import (
	"bytes"
	"context"
	"encoding/json"
	"golang.org/x/crypto/bcrypt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

type chainData = map[string]any

func chainRegister(e *testEnv, no, major string) string {
	r := e.ok("POST", "/auth/register", "", chainData{"student_no": no, "name": "测试学生", "password": "testing123", "college_name": "计算机与大数据学院", "major": major})
	return str(r["token"])
}
func TestChainCross(t *testing.T) {
	e := newTestEnv(t)
	a, l := e.login("admin"), e.login("s05")
	s := chainRegister(e, "202610803217", "软件工程")
	other := chainRegister(e, "202610803218", "软件工程专业")
	id, _ := e.createActivity(a, e.activityBody("跨院审批", 2))
	p := e.applyEnroll(id, s)
	path := "/activities/" + id + "/applications"
	if num(e.ok("GET", path, l, nil)["pending_count"]) != 1 {
		t.Fatal("missing queue")
	}
	e.ok("POST", path+"/"+str(p["id"]), l, chainData{"approve": false, "version": p["version"]})
	e.approveEnroll(id, e.applyEnroll(id, s), l)
	if findAct(t, e.state(s), id)["joined"] != true {
		t.Fatal("not active")
	}
	if num(e.state(other)["rankings"].(chainData)["class_total"]) != 2 {
		t.Fatal("split class")
	}
	if num(e.state(other)["rankings"].(chainData)["school_total"]) != 2 {
		t.Fatal("demo ranking mixed")
	}
	e.fail("POST", "/credits", a, chainData{"student_id": "U-202610803217", "version": 1, "action": "grant"}, 409, "NOT_ELIGIBLE")
}
func TestChainDraft(t *testing.T) {
	e := newTestEnv(t)
	a, s := e.login("admin"), e.login("stu1")
	b := e.activityBody("草稿名单", 5)
	b["publish"] = false
	b["pre_enroll_accounts"] = []string{"stu1", "stu2"}
	id, v := e.createActivity(a, b)
	if n := p0aCount(e, "select count(*) from enrollments where activity_id=$1", id); n != 0 {
		t.Errorf("draft occupied %d seats", n)
	}
	if n := num(e.ok("GET", "/reports/activities?format=json&activity_id="+id, a, nil)["total"]); n != 0 {
		t.Errorf("draft in reports: %d", n)
	}
	e.fail("PATCH", "/activities/"+id, a, chainData{"version": v, "publish": true, "capacity": 1}, 422, "VALIDATION_ERROR")
	f := findAct(t, e.state(a), id)
	if len(f["pre_enroll_accounts"].([]any)) != 2 {
		t.Fatal("draft missing")
	}
	e.ok("POST", "/activities/"+id+"/actions", a, chainData{"action": "publish", "version": v})
	if num(findAct(t, e.state(s), id)["count"]) != 2 {
		t.Fatal("wrong seats")
	}
}
func TestChainConflict(t *testing.T) {
	e := newTestEnv(t)
	a := e.login("admin")
	s := e.login("s05")
	e.createActivity(a, e.activityBody("带队场次", 5))
	b := e.activityBody("同时间第二场", 2)
	b["leader_accounts"] = []string{"s06"}
	id, v := e.createActivity(a, b)
	e.fail("PUT", "/activities/"+id+"/enrollment", s, chainData{"active": true}, 409, "TIME_CONFLICT")
	x := e.ok("POST", "/activities/"+id+"/import-participants", a, chainData{"accounts": []string{"s05", "s01"}})["result"].(chainData)
	if num(x["count"]) != 1 || len(x["time_conflict"].([]any)) != 1 {
		t.Fatal(x)
	}
	e.ok("PUT", "/activities/"+id+"/leader", a, chainData{"accounts": []string{}, "version": v})
	e.fail("PUT", "/activities/"+id+"/enrollment", e.login("stu1"), chainData{"active": true}, 409, "LEADER_REQUIRED")
}
func TestChainArchive(t *testing.T) {
	e := newTestEnv(t)
	a, s := e.login("admin"), e.login("s05")
	prev := prevTermIDFor(e.now(), e.loc)
	rec := recordOfStudent(t, e.ok("GET", "/state?term_id="+prev, s, nil), "A-OLD1", "U-S05")
	rid := str(rec["id"])
	e.fail("POST", "/records/"+rid+"/case", a, chainData{"action": "verify", "start_at": e.iso(e.dayAt(-150, 8, 0)), "end_at": e.iso(e.dayAt(-150, 12, 0)), "note": "测试历史更正", "version": rec["version"]}, 409, "TERM_ARCHIVED")
	for _, p := range []string{"/decisions", "/decisions/preview"} {
		e.fail("POST", p, a, chainData{"action": "approve", "items": []chainData{{"id": rid, "version": rec["version"]}}}, 409, "TERM_ARCHIVED")
	}
}
func TestChainEffective(t *testing.T) {
	e := newTestEnv(t)
	a, s := e.login("admin"), e.login("stu1")
	rec := recordOfStudent(t, e.state(s), "A-H04", "U-STU1")
	path := "/my-history"
	old := e.ok("GET", path, s, nil)
	e.ok("POST", "/records/"+str(rec["id"])+"/case", a, chainData{"action": "verify", "start_at": e.iso(e.dayAt(-6, 14, 0)), "end_at": e.iso(e.dayAt(-6, 15, 0)), "note": "待更正", "version": rec["version"]})
	if old["total_approved_minutes"] != e.ok("GET", path, s, nil)["total_approved_minutes"] {
		t.Fatal("lost effective minutes")
	}
}
func TestChainExpired(t *testing.T) {
	e := newTestEnv(t)
	a := e.login("admin")
	id, v := e.createActivity(a, e.activityBody("未开场过期", 2))
	e.exec("update activities set start_at=$2,end_at=$3,deadline=$2,signup_start=$4 where id=$1", id, e.dayAt(-3, 6, 0), e.dayAt(-3, 8, 0), e.dayAt(-4, 8, 0))
	e.fail("POST", "/activities/"+id+"/import-participants", a, chainData{"accounts": []string{"s01"}}, 409, "INVALID_STATE")
	e.ok("POST", "/activities/"+id+"/actions", a, chainData{"action": "close", "version": v, "reason": "未开展"})
}
func TestChainTime(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	now := e.now()
	current, err := e.app.currentTerm(ctx, e.app.DB)
	if err != nil {
		t.Fatal(err)
	}
	during, err := e.app.termAt(ctx, e.app.DB, now.AddDate(0, 0, 50))
	if err != nil || during.ID != current.ID {
		t.Fatal(during, err)
	}
	nextDate := time.Date(now.Year()+1, 1, 1, 0, 0, 1, 0, e.loc)
	if now.Month() < 8 {
		nextDate = time.Date(now.Year(), 8, 1, 0, 0, 1, 0, e.loc)
	}
	if nextDate.Before(now.AddDate(0, 0, 61)) {
		nextDate = now.AddDate(0, 0, 61)
	}
	next, err := e.app.termAt(ctx, e.app.DB, nextDate)
	if err != nil || next.ID == current.ID || next.StartDate > localDate(nextDate, e.loc) {
		t.Fatal(next, err)
	}
}

func (e *testEnv) uploadPhoto(tok string) string {
	e.t.Helper()
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	f, err := writer.CreateFormFile("file", "photo.png")
	if err != nil {
		e.t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		e.t.Fatal(err)
	}
	writer.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/uploads/evidence", &b)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var v chainData
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil || res.StatusCode != 200 {
		e.t.Fatal(v, err)
	}
	return str(v["url"])
}
func TestChainPhotos(t *testing.T) {
	e := newTestEnv(t)
	s, other, a := e.login("stu1"), e.login("stu2"), e.login("admin")
	url := e.uploadPhoto(s)
	check := func(token string, code int) {
		t.Helper()
		req, _ := http.NewRequest("GET", e.srv.URL+url, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != code || code == 200 && !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			t.Fatal(resp.StatusCode, resp.Header)
		}
	}
	check("", 401)
	check(other, 404)
	check(a, 404)
	check(s, 200)
	r := recordOfStudent(t, e.state(s), "A-H04", "U-STU1")
	body := chainData{"action": "submit", "start_at": e.iso(e.dayAt(-6, 14, 0)), "end_at": e.iso(e.dayAt(-6, 15, 0)), "note": "更正有效时长", "version": r["version"], "evidence_images": []string{e.uploadPhoto(other)}}
	path := "/records/" + str(r["id"]) + "/case"
	e.fail("POST", path, s, body, 422, "VALIDATION_ERROR")
	body["evidence_images"] = []string{url}
	e.ok("POST", path, s, body)
	check(a, 200)
	check(other, 404)
	e.ok("DELETE", "/sessions/current", s, nil)
	check(s, 401)
}

func TestChainImportAndLock(t *testing.T) {
	e := newTestEnv(t)
	a, s := e.login("admin"), e.login("stu1")
	b := e.activityBody("指定班级导入", 2)
	b["audience_scope"] = "class"
	b["audience_targets"] = []chainData{{"class_id": "CLS-ACC2"}}
	b["pre_enroll_accounts"] = []string{"stu1"}
	b["signup_start"] = e.iso(e.dayAt(1, 8, 0))
	id, _ := e.createActivity(a, b)
	path := "/activities/" + id
	for _, body := range []chainData{{"active": false}, {"active": false, "version": 1, "expected_state": "active"}} {
		e.fail("PUT", path+"/enrollment", s, body, 409, "ENROLLMENT_CONFIRMED")
	}
	if len(recordsOf(e.state(s), id)) != 1 {
		t.Fatal("imported record missing")
	}
	for _, preview := range []bool{true, false} {
		res := e.ok("POST", path+"/import-participants", a, chainData{"accounts": []string{"stu1", "stu2", "stu2", "not-a-user"}, "preview": preview})["result"].(chainData)
		if num(res["count"]) != 2 || len(res["added"].([]any)) != 1 || len(res["already_active"].([]any)) != 1 || len(res["not_found"].([]any)) != 1 {
			t.Fatal(res)
		}
		want := 2
		if preview {
			want = 1
		}
		if num(findAct(t, e.state(a), id)["count"]) != want {
			t.Fatal("preview or commit mismatch")
		}
	}
}
func TestChainMigration(t *testing.T) {
	e := newTestEnv(t)
	a := e.login("admin")
	b := e.activityBody("旧草稿", 3)
	b["pre_enroll_accounts"] = []string{"stu1", "stu2"}
	id, _ := e.createActivity(a, b)
	e.exec("update activities set status='draft' where id=$1", id)
	for i := 0; i < 2; i++ {
		if err := Migrate(context.Background(), e.app.DB); err != nil {
			t.Fatal(err)
		}
	}
	f := findAct(t, e.state(a), id)
	if num(f["count"]) != 0 || len(f["pre_enroll_accounts"].([]any)) != 2 || p0aCount(e, "select count(*) from draft_import_archive") != 2 || len(recordsOf(e.state(a), id)) != 0 {
		t.Fatalf("draft conversion failed %v", f)
	}
	e.ok("PATCH", "/activities/"+id, a, chainData{"version": f["version"], "pre_enroll_accounts": []string{}, "publish": true})
	if num(findAct(t, e.state(a), id)["count"]) != 0 {
		t.Fatal("cleared list came back")
	}
}
func TestChainFormal(t *testing.T) {
	e := newTestEnv(t)
	old := e.login("admin")
	e.exec("update terms set is_demo=false where id=$1", termIDFor(e.now(), e.loc))
	if e.req("GET", "/state", old, nil).Status != 401 {
		t.Fatal("demo session still available")
	}
	if e.req("POST", "/sessions", "", chainData{"account": "admin", "password": "demo123"}).Status != 401 {
		t.Fatal("demo login still available")
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("test-pass"), bcrypt.MinCost)
	no := "202610803217"
	e.exec("insert into student_registry select $1,'测试学生',college_id,'软件工程','核验班级',$2 from users where id='U-STU1'", no, string(hash))
	body := chainData{"student_no": no, "name": "测试学生", "major": "用户随意填", "class_name": "错误班级", "password": "pwdtest"}
	e.fail("POST", "/auth/register", "", body, 422, "VALIDATION_ERROR")
	body["activation_code"] = "test-pass"
	signed := e.ok("POST", "/auth/register", "", body)
	if str(e.state(str(signed["token"]))["user"].(chainData)["class_name"]) != "核验班级" {
		t.Fatal("wrong registry details")
	}
	if _, err := e.app.termAt(context.Background(), e.app.DB, e.now().AddDate(3, 0, 0)); err == nil {
		t.Fatal("demo auto seed on formal calendar")
	}
}
func TestChainRace(t *testing.T) {
	e := newTestEnv(t)
	a := e.login("admin")
	s := e.login("stu1")
	l := e.login("s05")
	id, v := e.createActivity(a, e.activityBody("混合并发", 5))
	path := "/activities/" + id
	pending := e.applyEnroll(id, s)
	start := make(chan struct{})
	end := make(chan p0bRes, 8)
	call := func(m, suffix, tok string, data chainData) {
		go func() { <-start; end <- e.p0bSend(m, path+suffix, tok, data) }()
	}
	call("POST", "/import-participants", a, chainData{"accounts": []string{"stu1", "stu2"}})
	call("POST", "/applications/"+str(pending["id"]), l, chainData{"version": pending["version"], "approve": true})
	call("PUT", "/leader", a, chainData{"accounts": []string{"s05", "s06"}, "version": v})
	call("PUT", "/enrollment", s, chainData{"active": false, "expected_state": "pending", "version": pending["version"]})
	call("PUT", "/enrollment", e.login("stu2"), chainData{"active": true})
	close(start)
	for i := 0; i < 5; i++ {
		r := <-end
		if r.Err != nil || r.Status != 200 && r.Status != 409 {
			t.Fatal(r.Err, r.Status, r.Body)
		}
	}
	if e.count("select count(*) from records where activity_id=$1", id) != 2 || num(findAct(t, e.state(a), id)["count"]) != 2 {
		t.Fatal("wrong number after mixed race")
	}
}

func TestChainDelegatedCredit(t *testing.T) {
	e := newTestEnv(t)
	t.Setenv("LJT_CREDIT_FALLBACK_ACCOUNT", "college-admin")
	a, review := e.collegeAdmin(), e.login("audit")
	e.exec("update users set is_demo=false where account='college-admin'")
	e.exec("update terms set credit_hundredths=75 where id=$1", termIDFor(e.now(), e.loc))
	bFlowToEligible(e)
	e.exec("insert into colleges(id,name) values ('COL-UNASSIGNED','托管学院')")
	e.exec("insert into classes(id,name,college_id) values('CLS-NEW','25测试班','COL-UNASSIGNED')")
	e.exec("update users set college_id='COL-UNASSIGNED',class_id='CLS-NEW',is_demo=false where id='U-STU2'")
	stu := findStudent(t, e.state(a), "U-STU2")
	grant := chainData{"student_id": "U-STU2", "version": stu["version"], "action": "grant"}
	e.fail("POST", "/credits", review, grant, 404, "NOT_FOUND")
	if num(e.ok("POST", "/credits", a, grant)["credit_hundredths"]) != 75 {
		t.Fatal("term rule mismatch")
	}
	rep := e.ok("GET", "/reports/terms?format=json&class_id=CLS-NEW&source=registered", a, nil)
	if num(rep["total"]) != 1 || num(rep["rows"].([]any)[0].(chainData)["granted"]) != 1 {
		t.Fatal(rep)
	}
	e.exec("update users set college_id='COL-UNASSIGNED' where id='U-AUDIT'")
	e.fail("POST", "/credits", a, grant, 404, "NOT_FOUND")
}

func TestSchoolLeaderAndDemoNumbers(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	no := "202610803217"
	leader := chainRegister(e, no, "软件工程")
	if p0bCount(e, "SELECT COUNT(DISTINCT student_no) FROM users WHERE role='student' AND is_demo AND student_no ~ '^[0-9]{12}$'") != 43 {
		t.Fatal("演示学号缺失或重复")
	}
	e.exec("UPDATE users SET student_no='' WHERE id='U-STU1'")
	e.exec(demoNumbersSQL)
	e.exec(demoNumbersSQL)
	if p0bCount(e, "SELECT count(*) FROM users WHERE account='stu1' AND student_no='202419901101'") != 1 {
		t.Fatal("存量演示学生未补齐")
	}
	var found bool
	for _, item := range e.state(admin)["students"].([]any) {
		s := item.(chainData)
		if s["account"] == no && s["student_no"] == no {
			found = true
		}
	}
	if !found {
		t.Fatal("跨院学生未进入可选名册")
	}
	b := e.activityBody("跨院带队", 5)
	b["leader_accounts"] = []string{no}
	id, _ := e.createActivity(admin, b)
	if findAct(t, e.state(leader), id)["leading"] != true {
		t.Fatal("带队人不可见")
	}
	path := "/activities/" + id
	e.ok("GET", path+"/roster", leader, nil)
	e.approveEnroll(id, e.applyEnroll(id, e.login("stu1")), leader)
	e.fail("GET", path+"/roster", e.login("s04"), nil, 403, "FORBIDDEN")
	b["leader_accounts"] = []string{"d01"}
	e.fail("POST", "/activities", e.collegeAdmin(), b, 422, "VALIDATION_ERROR")
	b["title"] = "校级活动"
	other, _ := e.createActivity(admin, b)
	if findAct(t, e.state(e.login("d01")), other)["leading"] != true || findAct(t, e.state(admin), other)["college_id"] != schoolOrg {
		t.Fatal("校级发布或跨院带队失败")
	}
	e.approveEnroll(other, e.applyEnroll(other, e.login("d02")), e.login("d01"))
	e.ok("GET", "/activities/"+other+"/roster", admin, nil)
	e.fail("GET", "/activities/"+other+"/roster", e.collegeAdmin(), nil, 403, "FORBIDDEN")
}
