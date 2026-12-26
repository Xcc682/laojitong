package app

import (
	"net/http"
	"testing"
)

func TestParsePutianStudentID(t *testing.T) {
	// 官方推文示例：202610803217
	p, err := ParsePutianStudentID("202610803217")
	if err != nil {
		t.Fatalf("official sample failed: %v", err)
	}
	if p.Grade != "2026级" || p.StudyType != "普通全日制本科" || p.DeptCode != "08" || p.MajorCode != "03" || p.ClassNo != 2 || p.SeqNo != "17" {
		t.Fatalf("unexpected parsed result: %+v", p)
	}

	// 专升本示例：202640803201
	p2, err := ParsePutianStudentID("202640803201")
	if err != nil {
		t.Fatalf("zsb sample failed: %v", err)
	}
	if p2.StudyType != "专升本" || p2.ClassNo != 2 || p2.SeqNo != "01" {
		t.Fatalf("unexpected zsb result: %+v", p2)
	}

	for _, bad := range []string{"12345", "20261080321A", "200010803217", "202690803217", "202610803017", "202610803200"} {
		if _, err := ParsePutianStudentID(bad); err == nil {
			t.Errorf("expected error for invalid student ID %q", bad)
		}
	}
}

func TestRegistrationCatalogAndClassLabels(t *testing.T) {
	e := newTestEnv(t)
	for raw, want := range map[string]string{"25软件工程3班": "软工253", "2025级数据科学与大数据技术1班": "数据251", "24会计1班": "会计241", "25电商1班": "电商251", "核验班级": "核验班级", "软工253": "软工253"} {
		if classLabel(raw) != want {
			t.Fatalf("%s => %s, want %s", raw, classLabel(raw), want)
		}
	}
	meta := e.ok("GET", "/auth/meta", "", nil)
	if len(meta["registration_colleges"].([]any)) != len(registrationColleges) {
		t.Fatal("missing college catalog")
	}
	for _, bad := range []string{"随意填写", "会计学"} {
		e.fail("POST", "/auth/register", "", chainData{"student_no": "202510803301", "name": "测试学生", "password": "ptu2026", "college_name": "计算机与大数据学院", "major": bad}, 422, "VALIDATION_ERROR")
	}
	for no, pair := range map[string][2]string{"202510803301": {"软件工程", "软工253"}, "202510804101": {"数据科学与大数据技术", "数据251"}} {
		s := e.state(chainRegister(e, no, pair[0]))
		if s["user"].(chainData)["class_name"] != pair[1] {
			t.Fatalf("wrong class: %v", s["user"])
		}
	}
}

func TestStudentRegisterAndLogin(t *testing.T) {
	e := newTestEnv(t)

	// 1. 解析接口
	pr := e.ok(http.MethodGet, "/auth/parse-student-id?student_no=202610803217", "", nil)
	parsed := pr["parsed"].(map[string]any)
	if parsed["grade"] != "2026级" || parsed["class_label"] != "2班" {
		t.Fatalf("parse endpoint mismatch: %v", parsed)
	}

	// 2. 注册（自动创建学院/班级）
	reg := e.ok(http.MethodPost, "/auth/register", "", map[string]any{
		"student_no":   "202610803217",
		"name":         "陈书宁",
		"password":     "ptu2026",
		"college_name": "计算机与大数据学院",
		"major":        "软件工程",
	})
	tok := str(reg["token"])
	u := reg["user"].(map[string]any)
	if tok == "" || str(u["class_name"]) != "软工262" || str(u["college_name"]) != "计算机与大数据学院" {
		t.Fatalf("register response unexpected: %v", reg)
	}

	// 3. 重复学号注册应返回 409
	e.fail(http.MethodPost, "/auth/register", "", map[string]any{
		"student_no":   "202610803217",
		"name":         "陈书宁",
		"password":     "ptu2026",
		"college_name": "计算机与大数据学院",
		"major":        "软件工程",
	}, 409, "ACCOUNT_EXISTS")

	// 4. 用学号直接登录
	sess := e.ok(http.MethodPost, "/sessions", "", map[string]any{
		"account":  "202610803217",
		"password": "ptu2026",
	})
	if str(sess["token"]) == "" {
		t.Fatalf("login with student_no failed: %v", sess)
	}

	// 5. 新注册学生可正常读取全校公开活动、围栏、rankings / my-history 并提交报名
	st := e.ok(http.MethodGet, "/state", str(sess["token"]), nil)
	if st["rankings"] == nil {
		t.Fatalf("expected rankings for new student")
	}
	acts, _ := st["activities"].([]any)
	if len(acts) == 0 {
		t.Fatalf("new student from another college must see published campus activities")
	}
	firstActID := str(acts[0].(map[string]any)["id"])
	e.ok(http.MethodGet, "/activities/"+firstActID+"/fences", str(sess["token"]), nil)
	e.ok(http.MethodGet, "/my-history", str(sess["token"]), nil)
}
