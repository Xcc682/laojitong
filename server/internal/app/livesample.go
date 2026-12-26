package app

import (
	"context"
	"strings"
	"time"
)

// EnsureLiveSample 保证演示环境里始终有一场“正在签到”的现场场次：
// 若当前学期已存在 in/out 且尚未结束的场次则不做任何事；
// 否则新建一场从现在前 5 分钟开始、持续 60 分钟的现场场次（仅供演示数据环境，启动时调用）。
func (a *App) EnsureLiveSample(ctx context.Context) (bool, error) {
	now := a.now().Truncate(time.Second)
	term, termErr := a.currentTerm(ctx, a.DB)
	if termErr != nil {
		return false, termErr
	}
	if !term.IsDemo {
		return false, nil
	}
	termID := term.ID
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM activities WHERE term_id=$1 AND status IN ('in','out') AND end_at > $2`, termID, now).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	var hostID, hostName, collegeID string
	err := a.DB.QueryRow(ctx, `SELECT id,name,college_id FROM users WHERE account='host' AND role='host'`).Scan(&hostID, &hostName, &collegeID)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	start := now.Add(-5 * time.Minute)
	end := start.Add(60 * time.Minute)
	opened := now.Add(-3 * time.Minute)
	id := newID("A")
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(724002)`); err != nil {
		return false, err
	}
	g := seedGeoFor("A-LIVE1", "学园校区")
	if _, err := tx.Exec(ctx, `INSERT INTO activities(id,term_id,college_id,owner_id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status,opened_at,created_at,updated_at,version,geo_lat,geo_lng,geo_radius_m,attendance_mode)
		VALUES($1,$2,$3,$4,'图书馆志愿引导','学园校区','图书馆一楼大厅','引导同学有序入馆并整理还书车','入馆秩序良好，还书车按序整理','现场场次：已开场，正在进行签到。',20,$5,$6,$5,'in',$7,$8,$7,1,$9,$10,$11,'code')`,
		id, termID, collegeID, hostID, start, end, opened, now.Add(-24*time.Hour), g.Lat, g.Lng, g.RadiusM); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO activity_fences(id,activity_id,name,lat,lng,radius_m,sort_order,created_at) VALUES($1,$2,$3,$4,$5,$6,0,$7)`,
		legacyFenceID(id), id, "图书馆一楼大厅", g.Lat, g.Lng, g.RadiusM, now.Add(-24*time.Hour)); err != nil {
		return false, err
	}
	candidates := []struct {
		studentID string
		inAt      *time.Time
		method    string
	}{
		{"U-STU1", nil, ""},
		{"U-S02", tp(now.Add(-130 * time.Second)), "scan"},
		{"U-S04", tp(now.Add(-100 * time.Second)), "manual"},
		{"U-C02", tp(now.Add(-70 * time.Second)), "scan"},
	}
	for _, c := range candidates {
		var exists int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id=$1 AND college_id=$2 AND role='student'`, c.studentID, collegeID).Scan(&exists); err != nil || exists == 0 {
			continue
		}
		// 该学生若已在其他未结束活动中重叠，则跳过，避免制造冲突报名
		var conflict int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM enrollments e JOIN activities a ON a.id=e.activity_id
			WHERE e.student_id=$1 AND e.state='active' AND a.status IN ('published','in','out') AND a.start_at < $3 AND $2 < a.end_at`,
			c.studentID, start, end).Scan(&conflict); err != nil {
			return false, err
		}
		if conflict > 0 {
			continue
		}
		enrollID, recID := newID("E"), newID("R")
		if _, err := tx.Exec(ctx, `INSERT INTO enrollments(id,activity_id,student_id,state,enrolled_at,version) VALUES($1,$2,$3,'active',$4,1)`, enrollID, id, c.studentID, now.Add(-20*time.Hour)); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO records(id,enrollment_id,activity_id,student_id,term_id,status,completion,created_at,updated_at,version) VALUES($1,$2,$3,$4,$5,'active','pending',$6,$6,1)`,
			recID, enrollID, id, c.studentID, termID, now.Add(-20*time.Hour)); err != nil {
			return false, err
		}
		var sname string
		_ = tx.QueryRow(ctx, `SELECT name FROM users WHERE id=$1`, c.studentID).Scan(&sname)
		title := "图书馆志愿引导"
		if err := addHistory(ctx, tx, recID, now.Add(-20*time.Hour), sname, "报名", "报名参加「"+title+"」"); err != nil {
			return false, err
		}
		if c.inAt != nil {
			evID := newID("EV")
			lat, lng, acc, dist := seedGeoEvidence(g.Lat, g.Lng, c.studentID, "in")
			if _, err := tx.Exec(ctx, `INSERT INTO attendance_events(id,enrollment_id,record_id,activity_id,student_id,kind,server_at,input_method,round_id,request_id,lat,lng,accuracy_m,distance_m,geo_status,device_id) VALUES($1,$2,$3,$4,$5,'in',$6,$7,'RD-SEED-LIVE','seed',$8,$9,$10,$11,'ok',$12)`,
				evID, enrollID, recID, id, c.studentID, *c.inAt, c.method, lat, lng, acc, dist, "seed-"+strings.ToLower(c.studentID)); err != nil {
				return false, err
			}
			ml := "现场扫码（服务端时间）"
			if c.method == "manual" {
				ml = "现场手动输入短码（服务端时间）"
			}
			if err := addHistory(ctx, tx, recID, *c.inAt, sname, "签到", ml); err != nil {
				return false, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	_ = hostName
	return true, nil
}
