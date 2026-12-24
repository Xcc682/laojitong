package app

import "time"

// 申请不占名额。申请和通过都在学生学期锁、活动锁内复查名额与冲突。
func (a *App) checkSeat(w *writeCtx, act *ActivityRow, student string) (int, error) {
	id := act.ID
	count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
	if err != nil {
		return 0, err
	}
	if count >= act.Capacity {
		return 0, errConflict("FULL", "名额已满（共 "+itoa(act.Capacity)+" 个名额）", map[string]any{"capacity": act.Capacity, "count": count})
	}
	// 冲突检测：与本人已报名的其他未撤销活动时间重叠（半开区间）。
	var cid, ctitle string
	var cs, ce time.Time
	err = w.tx.QueryRow(w.ctx(), `SELECT a.id,a.title,a.start_at,a.end_at FROM activities a
            WHERE (EXISTS (SELECT 1 FROM activity_leaders al WHERE al.activity_id=a.id AND al.student_id=$1) OR EXISTS (SELECT 1 FROM enrollments e WHERE e.activity_id=a.id AND e.student_id=$1 AND e.state='active')) AND a.id<>$2 AND a.status IN ('published','in','out')
			  AND a.start_at < $4 AND $3 < a.end_at ORDER BY a.start_at LIMIT 1`, student, id, *act.StartAt, *act.EndAt).Scan(&cid, &ctitle, &cs, &ce)
	if err != nil && !isNoRows(err) {
		return 0, err
	}
	if err == nil {
		os := maxTime(cs, *act.StartAt)
		oe := minTime(ce, *act.EndAt)
		return 0, errConflict("TIME_CONFLICT", "与已报或带队活动「"+ctitle+"」时间冲突（重叠时段 "+shortRange(os, oe, a.Loc)+"），请先处理冲突或改报其他场次",
			map[string]any{"conflict": map[string]any{
				"activity_id": cid, "title": ctitle,
				"start_at": FormatTime(cs, a.Loc), "end_at": FormatTime(ce, a.Loc),
				"overlap_start": FormatTime(os, a.Loc), "overlap_end": FormatTime(oe, a.Loc),
			}})
	}

	return count, nil
}

func (r *readCtx) applications() (any, error) {
	id := r.c.Param("id")
	act, err := loadActivity(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	if r.user.Role != RoleStudent || !act.canRunField(r.user) || act.Status != "published" {
		return nil, errForbidden("仅本场带队人可查看报名申请")
	}
	rows, err := r.tx.Query(r.ctx(), `SELECT e.id,e.version,u.name,COALESCE(c.name,''),e.enrolled_at,u.account
 FROM enrollments e JOIN users u ON u.id=e.student_id LEFT JOIN classes c ON c.id=u.class_id
 WHERE e.activity_id=$1 AND e.state='pending' ORDER BY e.enrolled_at,e.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var eid, name, class, account string
		var version int
		var applied time.Time
		if err = rows.Scan(&eid, &version, &name, &class, &applied, &account); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": eid, "version": version, "name": name, "class_name": class, "account": account, "applied_at": FormatTime(applied, r.Loc)})
	}
	return map[string]any{"items": items}, rows.Err()
}

func (a *App) reviewEnrollment(w *writeCtx) (any, error) {
	if w.user.Role != RoleStudent {
		return nil, errForbidden("仅本场带队人可审核报名")
	}
	var in struct {
		Approve *bool `json:"approve"`
		Version int   `json:"version"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if in.Approve == nil || in.Version < 1 {
		return nil, errValidation("approve", "请选择审核结果并提供申请版本")
	}
	id, eid := w.c.Param("id"), w.c.Param("eid")
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if !act.canRunField(w.user) || act.TermID != term.ID {
		return nil, errForbidden("仅本场带队人可审核报名")
	}
	var student string
	err = w.tx.QueryRow(w.ctx(), `SELECT student_id FROM enrollments WHERE id=$1 AND activity_id=$2`, eid, id).Scan(&student)
	if isNoRows(err) {
		return nil, errNotFound("报名申请不存在")
	}
	if err != nil {
		return nil, err
	}
	if student == w.user.ID {
		return nil, errForbidden("不能审核本人申请")
	}
	if _, err = lockStudentTerms(w.ctx(), w.tx, term.ID, []string{student}); err != nil {
		return nil, err
	}
	if _, err = w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err = loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if !act.canRunField(w.user) {
		return nil, errForbidden("带队权限已撤回")
	}
	if act.Status != "published" || act.EndAt == nil || !w.now.Before(*act.EndAt) {
		return nil, errConflict("PHASE_CHANGED", "活动已开场或结束", nil)
	}
	var state string
	var version int
	err = w.tx.QueryRow(w.ctx(), `SELECT state,version FROM enrollments WHERE id=$1 AND activity_id=$2 FOR UPDATE`, eid, id).Scan(&state, &version)
	if err != nil {
		return nil, err
	}
	if state != "pending" || version != in.Version {
		return nil, errConflict("STALE_VERSION", "申请已撤回或已处理", nil)
	}
	result := "rejected"
	if *in.Approve {
		if act.isLeader(student) {
			return nil, errConflict("LEADER_CONFLICT", "本场带队人不能参加报名", nil)
		}
		if _, err = a.checkSeat(w, act, student); err != nil {
			return nil, err
		}
		result = "active"
		recID := newID("R")
		_, err = w.tx.Exec(w.ctx(), `INSERT INTO records(id,enrollment_id,activity_id,student_id,term_id,status,completion,created_at,updated_at,version)
   VALUES($1,$2,$3,$4,$5,'active','pending',$6,$6,1)`, recID, eid, id, student, term.ID, w.now)
		if err != nil {
			return nil, err
		}
		if err = addHistory(w.ctx(), w.tx, recID, w.now, w.user.Name, "报名审核", "报名已通过"); err != nil {
			return nil, err
		}
	}
	if _, err = w.tx.Exec(w.ctx(), `UPDATE enrollments SET state=$2,ended_at=CASE WHEN $2='rejected' THEN $3::timestamptz ELSE NULL END,version=version+1 WHERE id=$1`, eid, result, w.now); err != nil {
		return nil, err
	}
	w.audit("enrollment_review", "activity", id, map[string]any{"enrollment_id": eid, "result": result})
	return map[string]any{"ok": true, "enrollment_state": result}, nil
}
