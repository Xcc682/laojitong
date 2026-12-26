package app

import (
	"testing"
)

func TestAutoApproveOnCloseAndLeaderCaseReview(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	leader := e.login("s05")
	s1 := e.login("stu1")
	s2 := e.login("stu2")

	// 创建并发布活动（先设未来时间通过发布校验），s05 为带队人，预导入 stu1、stu2
	body := e.activityBody("自动计入与带队补签核实", 5)
	body["start_at"] = e.iso(e.dayAt(1, 8, 0))
	body["end_at"] = e.iso(e.dayAt(1, 10, 0))
	body["signup_start"] = e.iso(e.dayAt(0, 8, 0))
	body["deadline"] = e.iso(e.dayAt(1, 7, 50))
	body["pre_enroll_accounts"] = []string{"stu1", "stu2"}
	id, _ := e.createActivity(admin, body)

	// 置为当日进行中签退阶段，直接查记录 ID（避免提前触发 finalizeDue 自动结场），写入真实考勤事件：stu1 签到+签退齐全（90 分钟），stu2 仅签到缺签退
	e.exec(`UPDATE activities SET status='out', start_at=$2, end_at=$3, opened_at=$2, switched_out_at=$4 WHERE id=$1`, id, e.dayAt(-1, 8, 0), e.dayAt(-1, 10, 0), e.dayAt(-1, 9, 30))
	var rec1ID, rec2ID, enr1ID, enr2ID string
	if err := e.app.DB.QueryRow(e.t.Context(), `SELECT id, enrollment_id FROM records WHERE activity_id=$1 AND student_id='U-STU1'`, id).Scan(&rec1ID, &enr1ID); err != nil {
		t.Fatal(err)
	}
	if err := e.app.DB.QueryRow(e.t.Context(), `SELECT id, enrollment_id FROM records WHERE activity_id=$1 AND student_id='U-STU2'`, id).Scan(&rec2ID, &enr2ID); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO attendance_events(id,enrollment_id,record_id,activity_id,student_id,kind,server_at,input_method,round_id) VALUES
		('EV-T1-IN',$1,$2,$3,'U-STU1','in',$4,'manual','R1'),
		('EV-T1-OUT',$1,$2,$3,'U-STU1','out',$5,'manual','R2'),
		('EV-T2-IN',$6,$7,$3,'U-STU2','in',$4,'manual','R1')`,
		enr1ID, rec1ID, id, e.dayAt(-1, 8, 0), e.dayAt(-1, 9, 30), enr2ID, rec2ID)

	// 触发自动结场（finalizeDue 调用 finalizeRecordsAtClose，正常考勤直接自动计入时长）
	_ = e.state(admin)

	// 1. 正常签到签退完整的 stu1 自动计入时长（status=approved，90 分钟），无需管理端重复认定！
	rec1 := recordOfStudent(t, e.state(s1), id, "U-STU1")
	if str(rec1["status"]) != "approved" || num(rec1["minutes"]) != 90 {
		t.Fatalf("stu1 应自动计入 90 分钟且 status=approved，实际 %v", rec1)
	}
	stu1Row := findStudent(t, e.state(s1), "U-STU1")
	if num(stu1Row["minutes"]) < 90 {
		t.Fatalf("stu1 学期总分钟应已即时累加，实际 %v", stu1Row)
	}

	// 2. 缺签退的 stu2 为 exception，提交补签与照片凭证
	rec2 := recordOfStudent(t, e.state(s2), id, "U-STU2")
	if str(rec2["status"]) != "exception" {
		t.Fatalf("stu2 缺签退应为 exception，实际 %v", rec2)
	}
	photo := e.uploadPhoto(s2)
	sub := e.ok("POST", "/records/"+rec2ID+"/case", s2, chainData{
		"action":          "submit",
		"start_at":        e.iso(e.dayAt(-1, 8, 0)),
		"end_at":          e.iso(e.dayAt(-1, 9, 45)),
		"note":            "现场手机没电漏签退，已附合影照片",
		"evidence_images": []string{photo},
		"version":         rec2["version"],
	})

	// 3. 带队学生 s05 看到待核实补签角标与队列，且有权查看证明照片
	leadAct := findAct(t, e.state(leader), id)
	if num(leadAct["pending_cases"]) != 1 {
		t.Fatalf("带队人 pending_cases 应为 1，实际 %v", leadAct["pending_cases"])
	}
	queue := e.ok("GET", "/activities/"+id+"/cases", leader, nil)
	if num(queue["pending_count"]) != 1 {
		t.Fatalf("带队补签队列 pending_count 应为 1，实际 %v", queue)
	}
	// 无关学生无权访问补签队列
	e.fail("GET", "/activities/"+id+"/cases", s1, nil, 403, "FORBIDDEN")

	// 4. 管理员与无关学生均不可越权调用带队 approve
	e.fail("POST", "/records/"+rec2ID+"/case", admin, chainData{
		"action": "approve", "start_at": e.iso(e.dayAt(-1, 8, 0)), "end_at": e.iso(e.dayAt(-1, 9, 45)), "version": sub["version"],
	}, 403, "FORBIDDEN")
	e.fail("POST", "/records/"+rec2ID+"/case", s1, chainData{
		"action": "approve", "start_at": e.iso(e.dayAt(-1, 8, 0)), "end_at": e.iso(e.dayAt(-1, 9, 45)), "version": sub["version"],
	}, 403, "FORBIDDEN")

	// 5. 带队学生 s05 核实通过补签 -> 直接计入 105 分钟并更新学期汇总，不需要管理端再次认定！
	ap := e.ok("POST", "/records/"+rec2ID+"/case", leader, chainData{
		"action":   "approve",
		"start_at": e.iso(e.dayAt(-1, 8, 0)),
		"end_at":   e.iso(e.dayAt(-1, 9, 45)),
		"note":     "已核对现场合影与签退名单",
		"version":  sub["version"],
	})
	if str(ap["status"]) != "approved" || num(ap["minutes"]) != 105 {
		t.Fatalf("带队核实通过后应直接计入 105 分钟且 approved，实际 %v", ap)
	}
	rec2After := recordOfStudent(t, e.state(s2), id, "U-STU2")
	if str(rec2After["status"]) != "approved" || num(rec2After["minutes"]) != 105 {
		t.Fatalf("回读 stu2 记录应为 approved/105，实际 %v", rec2After)
	}
	if num(findAct(t, e.state(leader), id)["pending_cases"]) != 0 {
		t.Fatalf("处理完后 pending_cases 应归零")
	}
}
