//go:build chainui

package app

import (
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestChainBrowser(t *testing.T) {
	raw, err := url.Parse(os.Getenv("LJT_TEST_DATABASE_URL"))
	if err != nil || (raw.Hostname() != "localhost" && raw.Hostname() != "127.0.0.1") || !strings.HasPrefix(raw.Path, "/ljt_fix_") {
		t.Fatal("请设置独立本地测试库 LJT_TEST_DATABASE_URL，数据库名称以 ljt_fix_ 开头")
	}
	e := newTestEnv(t)
	a := e.login("admin")
	l := e.login("s05")
	s := e.login("stu1")
	b := e.activityBody("检查草稿名单", 5)
	b["publish"] = false
	b["pre_enroll_accounts"] = []string{"stu1", "stu2"}
	e.createActivity(a, b)
	c := e.fenceBody("检查两处场地", "测试地点", []string{"s01"}, []map[string]any{fencePt("北门", 25.5217, 119.0481, 100), fencePt("南门", 25.5117, 119.0481, 100)})
	c["publish"] = true
	id, _ := e.createActivity(a, c)
	future := e.activityBody("检查尚未开放", 2)
	future["leader_accounts"] = []string{"s03"}
	future["pre_enroll_accounts"] = []string{"stu1"}
	future["signup_start"] = e.iso(e.dayAt(1, 8, 0))
	fid, _ := e.createActivity(a, future)
	photo := bFlowToEligible(e)
	st := e.state(e.login("stu2"))["students"].([]any)[0].(map[string]any)
	g := e.ok("POST", "/credits", a, map[string]any{"student_id": "U-STU2", "version": st["version"], "action": "grant"})
	e.ok("POST", "/credits", a, map[string]any{"student_id": "U-STU2", "version": g["version"], "action": "revoke", "reason": "测试撤销"})
	expired := e.activityBody("检查已过期", 5)
	expired["leader_accounts"] = []string{"s06"}
	eid, ev := e.createActivity(a, expired)
	e.exec("update activities set start_at=$2,end_at=$3,deadline=$2,signup_start=$4 where id=$1", eid, e.dayAt(-3, 6, 0), e.dayAt(-3, 8, 0), e.dayAt(-4, 8, 0))
	rec := recordOfStudent(t, e.state(s), "A-H04", "U-STU1")
	test := e.activityBody("检查重复名单", 2)
	test["leader_accounts"] = []string{"s04"}
	test["pre_enroll_accounts"] = []string{"stu2"}
	tid, _ := e.createActivity(a, test)

	cmd := exec.Command("node", "../../../qa/chain.mjs")
	cmd.Env = append(os.Environ(), "QA_HOST="+e.login("host"), "QA_EXTRA="+e.login("s06"), "QA_FID="+fid, "QA_FREE="+e.login("c08"), "QA_STU2="+e.login("stu2"), "QA_PHOTO="+photo, "QA_RID="+str(rec["id"]), "QA_TID="+tid, "QA_URL="+e.srv.URL, "QA_ADMIN="+a, "QA_STUDENT="+s, "QA_LEAD="+l, "QA_AID="+id)
	cmd.Env = append(cmd.Env, "QA_MISSING_OUT="+e.login("c28"))
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"open", "cancel"} {
		e.fail("POST", "/activities/"+eid+"/actions", a, chainData{"action": op, "version": ev, "reason": "未开展"}, 409, "PHASE_CHANGED")
	}
	e.ok("POST", "/activities/"+eid+"/actions", a, chainData{"action": "close", "version": ev, "reason": "未开展"})
	e.fail("PUT", "/activities/"+fid+"/enrollment", s, chainData{"active": false}, 409, "ENROLLMENT_CONFIRMED")
	for _, tok := range []string{e.login("host"), e.login("s06")} {
		if e.req("GET", "/state", tok, nil).Status != 401 {
			t.Fatal("退出后的会话仍有效")
		}
	}
}
