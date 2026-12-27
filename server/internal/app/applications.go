package app

import (
	"context"
	"strings"
	"time"
)

// actionOrNil 把空的动作值输出为 null（兼容历史行的 last_action=”）。
func actionOrNil(action string) any {
	if action == "" {
		return nil
	}
	return action
}

// checkSeat 在活动行已锁定的前提下复查名额、本人身份与时间冲突（半开区间，相邻时段允许）。
// 名额仅统计 state=active 的正式报名；pending 不占名额、也不构成其他活动的冲突。
func (a *App) checkSeat(w *writeCtx, act *ActivityRow, student string) (int, error) {
	id := act.ID
	if act.isLeader(student) {
		return 0, errConflict("LEADER_CONFLICT", "本场带队人不能参加报名，同一学生不能既是带队人又是参与者", nil)
	}
	count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
	if err != nil {
		return 0, err
	}
	if count >= act.Capacity {
		return 0, errConflict("FULL", "名额已满（共 "+itoa(act.Capacity)+" 个名额）", map[string]any{"capacity": act.Capacity, "count": count})
	}
	if act.StartAt == nil || act.EndAt == nil {
		return 0, errConflict("INVALID_STATE", "活动时间不完整，无法校验名额与冲突", nil)
	}
	// 冲突检测：与本人已通过的其他活动报名或带队安排时间重叠（半开区间；相邻时段允许）。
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

// applications：GET /activities/:id/applications
// 仅本场在任带队人（同院管理员/原发布者可只读办理进度）可读取当前学期、published 且 now < EndAt 的活动；
// 只返回待审项所需身份字段，不返回其他活动、学分、定位轨迹、证据或个人劳动记录。
func (r *readCtx) applications() (any, error) {
	if err := r.App.finalizeDue(r.ctx(), r.tx, r.now); err != nil {
		return nil, err
	}
	id := r.c.Param("id")
	act, err := loadActivity(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil {
		return nil, errNotFound("活动不存在或无权查看")
	}
	if !act.canRunField(r.user) {
		return nil, errForbidden("仅本场带队人或本院管理员可查看报名申请")
	}
	term, err := r.App.currentTerm(r.ctx(), r.tx)
	if err != nil {
		return nil, err
	}
	if act.TermID != term.ID {
		return nil, errConflict("PHASE_CHANGED", "仅当前学期活动可查看报名申请", map[string]any{"status": act.Status})
	}
	if err := reviewStageError(act, r.now, "查看报名申请"); err != nil {
		return nil, err
	}
	rows, err := r.tx.Query(r.ctx(), `SELECT e.id,e.version,u.name,COALESCE(c.name,''),e.enrolled_at,u.account,u.id,u.student_no
 FROM enrollments e JOIN users u ON u.id=e.student_id LEFT JOIN classes c ON c.id=u.class_id
 WHERE e.activity_id=$1 AND e.state='pending' AND u.role='student' AND (u.college_id=$2 OR $2='ORG-PTU' OR NOT u.is_demo)
 ORDER BY e.enrolled_at,e.id`, id, act.CollegeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	var studentIDs []string
	for rows.Next() {
		var eid, name, class, account, sid, studentNo string
		var version int
		var applied time.Time
		if err = rows.Scan(&eid, &version, &name, &class, &applied, &account, &sid, &studentNo); err != nil {
			return nil, err
		}
		studentIDs = append(studentIDs, sid)
		items = append(items, map[string]any{"id": eid, "version": version, "name": name, "class_name": classLabel(class), "account": account, "student_no": studentNo, "applied_at": FormatTime(applied, r.Loc)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.attachReviewAvatars(items, studentIDs); err != nil {
		return nil, err
	}
	pending, err := pendingEnrollmentCount(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	count, err := activeEnrollmentCount(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	actInfo := map[string]any{
		"id":       act.ID,
		"title":    act.Title,
		"start_at": FormatTimePtr(act.StartAt, r.Loc),
		"end_at":   FormatTimePtr(act.EndAt, r.Loc),
		"status":   act.Status,
		"version":  act.Version,
	}
	return map[string]any{
		"items":         items,
		"pending_count": pending,
		"count":         count,
		"capacity":      act.Capacity,
		"activity":      actInfo,
	}, nil
}

// reviewStageError 统一审核/查看报名申请的活动阶段判定：
// 仅 published 且 now < EndAt 可以办理；开场、结场、撤销或到达计划结束时间均停止。
func reviewStageError(act *ActivityRow, now time.Time, verb string) *APIError {
	if act == nil {
		return errNotFound("活动不存在或无权查看")
	}
	switch act.Status {
	case "published":
		if act.EndAt == nil {
			return errConflict("PHASE_CHANGED", "活动时间不完整，不能"+verb, map[string]any{"status": act.Status})
		}
		if !now.Before(*act.EndAt) {
			return errConflict("PHASE_CHANGED", "活动已到计划结束时间，不能"+verb, map[string]any{"status": act.Status})
		}
		return nil
	case "in", "out":
		return errConflict("PHASE_CHANGED", "活动已开场，报名审核已停止，不能"+verb, map[string]any{"status": act.Status})
	case "cancelled":
		return errConflict("PHASE_CHANGED", "活动已撤销，不能"+verb, map[string]any{"status": act.Status})
	case "closed":
		return errConflict("PHASE_CHANGED", "活动已结束，不能"+verb, map[string]any{"status": act.Status})
	default:
		return errConflict("PHASE_CHANGED", "活动当前状态不可"+verb, map[string]any{"status": act.Status})
	}
}

// reviewEnrollment：POST /activities/:id/applications/:eid {approve, version}
// 仅本场在任学生带队人可审批（管理员不可审批、不能审核本人）；锁内重读角色/带队关系/申请状态/版本，
// 通过时再查名额、冲突、本人身份与场次阶段，整笔事务原子提交或回滚。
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
	if in.Approve == nil {
		return nil, errValidation("approve", "请提供审核结果 approve（true 通过 / false 不通过）")
	}
	if in.Version < 1 {
		return nil, errValidation("version", "缺少有效的申请版本号 version")
	}
	id, eid := w.c.Param("id"), w.c.Param("eid")
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	// 审核失败时写事务会回滚，会丢掉本次 finalizeDue 的到期待审收尾；
	// 注册回滚后兜底：即使本次审核被拒，也能把到期未开场活动的待审申请落库为 expired。
	if a.DB != nil {
		w.afterError = func(ctx context.Context) {
			hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_ = a.expireDuePending(hctx, a.DB, w.now)
		}
	}
	// 只读预读：先确认带队权限、当前学期与申请人，再确定需要按序锁定的学生学期行。
	pre, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if pre == nil {
		return nil, errNotFound("活动不存在或无权查看")
	}
	if !pre.canRunField(w.user) {
		return nil, errForbidden("仅本场带队人可审核报名")
	}
	if pre.TermID != term.ID {
		return nil, errConflict("PHASE_CHANGED", "仅当前学期活动可审核报名", map[string]any{"status": pre.Status})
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
	// 固定锁顺序：按 student_id 升序锁申请人学期行 → 活动行 → 申请行；锁内重读全部判定条件。
	if _, err := lockStudentTerms(w.ctx(), w.tx, term.ID, []string{student}); err != nil {
		return nil, err
	}
	if _, err := w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil {
		return nil, errNotFound("活动不存在或无权查看")
	}
	// 锁内重读角色与带队关系：撤权/改派立即生效。
	if w.user.Role != RoleStudent || !act.canRunField(w.user) || act.TermID != term.ID {
		return nil, errForbidden("带队权限已撤回或已改派，请刷新后重试")
	}
	var curStudent, state, lastAction string
	var version int
	err = w.tx.QueryRow(w.ctx(), `SELECT student_id,state,COALESCE(last_action,''),version FROM enrollments WHERE id=$1 AND activity_id=$2 FOR UPDATE`, eid, id).Scan(&curStudent, &state, &lastAction, &version)
	if isNoRows(err) {
		return nil, errNotFound("报名申请不存在")
	}
	if err != nil {
		return nil, err
	}
	if curStudent != student {
		return nil, errConflict("STATE_CHANGED", "报名申请已变更，请刷新后重试", nil)
	}
	if student == w.user.ID {
		return nil, errForbidden("不能审核本人申请")
	}
	// 申请人与待审队列使用相同的学院规则。
	var role, college string
	var demo bool
	err = w.tx.QueryRow(w.ctx(), `SELECT COALESCE(role,''),COALESCE(college_id,''),is_demo FROM users WHERE id=$1`, student).Scan(&role, &college, &demo)
	if isNoRows(err) || (err == nil && (role != RoleStudent || (demo && act.CollegeID != schoolOrg && college != act.CollegeID))) {
		return nil, errConflict("INVALID_APPLICANT", "申请人身份已变化，不能审核", map[string]any{"student_id": student})
	}
	if err != nil {
		return nil, err
	}
	// 申请必须仍为待审且版本一致；撤回/已处理/过期/旧版本请求均返回 STALE_VERSION。
	if state != "pending" || version != in.Version {
		return nil, errConflict("STALE_VERSION", "申请已撤回或已处理，请刷新队列后重试", map[string]any{"current_state": state, "current_version": version, "current_action": actionOrNil(lastAction)})
	}
	now := w.now
	if err := reviewStageError(act, now, "审核报名"); err != nil {
		return nil, err
	}
	approve := *in.Approve
	result, decision := "rejected", "reject"
	if approve {
		if act.StartAt == nil {
			return nil, errConflict("PHASE_CHANGED", "活动时间不完整，不能审核通过", map[string]any{"status": act.Status})
		}
		// checkSeat 复查：名额（仅 active）、同期冲突（active 报名/带队）、本人是否本场带队、场次时间完整性。
		if _, err := a.checkSeat(w, act, student); err != nil {
			return nil, err
		}
		result, decision = "active", "approve"
	}
	var recID string
	if approve {
		recID = newID("R")
		if _, err := w.tx.Exec(w.ctx(), `INSERT INTO records(id,enrollment_id,activity_id,student_id,term_id,status,completion,created_at,updated_at,version)
            VALUES($1,$2,$3,$4,$5,'active','pending',$6,$6,1)`, recID, eid, id, student, term.ID, now); err != nil {
			return nil, err
		}
		if err := addHistory(w.ctx(), w.tx, recID, now, w.user.Name, "报名审核", "报名已通过（审批人："+w.user.Name+"，申请版本 "+itoa(in.Version)+"）"); err != nil {
			return nil, err
		}
	}
	var newVersion int
	err = w.tx.QueryRow(w.ctx(), `UPDATE enrollments SET state=$2,last_action=$3,ended_at=CASE WHEN $2='active' THEN NULL ELSE $4::timestamptz END,version=version+1
        WHERE id=$1 AND state='pending' AND version=$5 RETURNING version`, eid, result, decision, now, in.Version).Scan(&newVersion)
	if isNoRows(err) {
		return nil, errConflict("STALE_VERSION", "申请已撤回或已处理，请刷新队列后重试", nil)
	}
	if err != nil {
		return nil, err
	}
	detail := map[string]any{
		"enrollment_id":       eid,
		"result":              result,
		"decision":            decision,
		"approver_id":         w.user.ID,
		"approver_name":       w.user.Name,
		"application_version": in.Version,
		"version":             newVersion,
		"student_id":          student,
		"processed_at":        FormatTime(now, a.Loc),
	}
	if recID != "" {
		detail["record_id"] = recID
	}
	if err := writeAudit(w.ctx(), w.tx, now, w.user.ID, w.user.Name, "enrollment_review", "activity", id, detail, w.requestID); err != nil {
		return nil, err
	}
	pending, err := pendingEnrollmentCount(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	resp := map[string]any{
		"ok":                true,
		"id":                eid,
		"activity_id":       id,
		"enrollment_state":  result,
		"enrollment_action": decision,
		"pending_count":     pending,
		"count":             count,
		"version":           newVersion,
	}
	if recID != "" {
		resp["record_id"] = recID
	}
	return resp, nil
}

// enrollmentResp 构造 PUT /activities/:id/enrollment 的统一回执（待审/通过/撤回/取消/幂等）。
func enrollmentResp(id, activityID, state, action string, version, count int, joined, already bool) map[string]any {
	var idVal, stateVal, actionVal any
	if id != "" {
		idVal = id
	}
	if state != "" {
		stateVal = state
	}
	if action != "" {
		actionVal = action
	}
	return map[string]any{
		"ok":                true,
		"id":                idVal,
		"activity_id":       activityID,
		"version":           version,
		"count":             count,
		"joined":            joined,
		"already":           already,
		"enrollment_state":  stateVal,
		"enrollment_action": actionVal,
	}
}

// trimExpectedState 归一化可选 expected_state；未传或空串视为未提供。
func trimExpectedState(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}
