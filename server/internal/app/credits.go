package app

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
)

// 同一份托管范围用于学期名册、授分和导出。禁止托管外院演示账号。
func delegatedColleges(ctx context.Context, q DBTX, u *User, t *Term) ([]string, error) {
	ids := []string{}
	fallback := strings.TrimSpace(os.Getenv("LJT_CREDIT_FALLBACK_ACCOUNT"))
	if u.schoolAdmin() || u.Role != RoleAdmin || u.IsDemo || fallback == "" || u.Account != fallback {
		return ids, nil
	}
	err := q.QueryRow(ctx, `SELECT ARRAY(SELECT id FROM colleges c WHERE c.id<>$1 AND NOT EXISTS
 (SELECT 1 FROM users x WHERE x.college_id=c.id AND x.role IN ('audit','admin') AND ($2 OR NOT x.is_demo)))`, u.CollegeID, t.IsDemo).Scan(&ids)
	return ids, err
}

type creditInput struct {
	StudentID string `json:"student_id"`
	Version   *int   `json:"version"`
	Action    string `json:"action"`
	Reason    string `json:"reason"`
}

// credits：POST /credits {student_id, version, action: grant|revoke, reason}
func (a *App) credits(w *writeCtx) (any, error) {
	if !w.user.canAudit() {
		return nil, errForbidden("仅管理员可授予或撤销学分认定")
	}
	var in creditInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	in.StudentID = strings.TrimSpace(in.StudentID)
	in.Action = strings.TrimSpace(in.Action)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.StudentID == "" {
		return nil, errValidation("student_id", "缺少学生编号 student_id")
	}
	if in.Version == nil {
		return nil, errValidation("version", "缺少版本号 version")
	}
	if in.Action != "grant" && in.Action != "revoke" {
		return nil, errValidation("action", "action 须为 grant（认定学分）或 revoke（撤销学分）")
	}
	if in.Action == "revoke" && in.Reason == "" {
		return nil, errValidation("reason", "撤销学分须填写理由")
	}
	ctx := w.ctx()
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	extra, err := delegatedColleges(ctx, w.tx, w.user, term)
	if err != nil {
		return nil, err
	}
	var sname string
	err = w.tx.QueryRow(ctx, `SELECT name FROM enabled_users WHERE id=$1 AND role='student'
 AND ($5 OR college_id=$2 OR (NOT is_demo AND college_id=ANY($3))) AND ($4 OR NOT is_demo)`, in.StudentID, w.user.CollegeID, extra, term.IsDemo, w.user.schoolAdmin()).Scan(&sname)
	if isNoRows(err) {
		return nil, errNotFound("学生不存在或无权操作")
	}
	if err != nil {
		return nil, err
	}
	locked, err := lockStudentTerms(ctx, w.tx, term.ID, []string{in.StudentID})
	if err != nil {
		return nil, err
	}
	c := locked[in.StudentID]
	if *in.Version != c.Version {
		return nil, errConflict("STALE_VERSION", "学生学分状态已变化，请刷新后重试", map[string]any{"current_version": c.Version})
	}
	// 先与最新记录对齐（例如未决更正已处理）
	if err := recomputeCreditLocked(ctx, w.tx, term, c, w.now); err != nil {
		return nil, err
	}
	now := w.now
	resp := map[string]any{
		"ok":         true,
		"action":     in.Action,
		"student_id": in.StudentID,
		"minutes":    c.Minutes,
		"version":    c.Version,
	}
	switch in.Action {
	case "grant":
		switch c.State {
		case "granted":
			// 重复点击返回同一结果
			resp["already"] = true
			resp["credit"] = "granted"
			resp["credit_hundredths"] = c.Hundredths
			resp["basis_decision_ids"] = c.Basis
			resp["revision"] = c.Revision
			return resp, nil
		case "below":
			return nil, errConflict("NOT_ELIGIBLE", fmt.Sprintf("当前有效分钟 %d，未达到 %d 分钟门槛，不能授分", c.Minutes, term.TargetMinutes),
				map[string]any{"minutes": c.Minutes, "target_minutes": term.TargetMinutes, "remaining_minutes": maxInt(0, term.TargetMinutes-c.Minutes)})
		}
		if c.Minutes < term.TargetMinutes {
			msg := fmt.Sprintf("当前有效分钟 %d，未达到 %d 分钟门槛，不能重新确认；请填写理由撤销学分", c.Minutes, term.TargetMinutes)
			if c.State == "revoked" {
				msg = fmt.Sprintf("当前有效分钟 %d，未达到 %d 分钟门槛，不能重新授分", c.Minutes, term.TargetMinutes)
			}
			return nil, errConflict("NOT_ELIGIBLE", msg,
				map[string]any{"minutes": c.Minutes, "target_minutes": term.TargetMinutes, "remaining_minutes": maxInt(0, term.TargetMinutes-c.Minutes)})
		}
		// 未决异常或核对记录会阻止授分
		brows, err := w.tx.Query(ctx, `SELECT id,status FROM records WHERE student_id=$1 AND term_id=$2 AND status IN ('exception','submitted','returned','verified') ORDER BY id`, in.StudentID, term.ID)
		if err != nil {
			return nil, err
		}
		blockers := []map[string]any{}
		for brows.Next() {
			var rid, st string
			if err := brows.Scan(&rid, &st); err != nil {
				brows.Close()
				return nil, err
			}
			blockers = append(blockers, map[string]any{"id": rid, "status": st})
		}
		brows.Close()
		if err := brows.Err(); err != nil {
			return nil, err
		}
		if len(blockers) > 0 {
			return nil, errConflict("CREDIT_BLOCKED", fmt.Sprintf("该学生存在 %d 条未处理的异常或核对记录，暂停授分；请先逐条处理", len(blockers)),
				map[string]any{"blocking_records": blockers})
		}
		// 依据：当前全部有效通过决定
		eff, err := loadEffectiveDecisionIDs(ctx, w.tx, term.ID, in.StudentID)
		if err != nil {
			return nil, err
		}
		stateBefore := c.State
		cdID := newID("CD")
		rev := c.Revision + 1
		if _, err := w.tx.Exec(ctx, `INSERT INTO credit_decisions(id,term_id,student_id,revision,action,credit_hundredths,state_before,state_after,basis_decision_ids,rule_version,reason,actor_id,actor_name,created_at)
			VALUES($1,$2,$3,$4,'grant',$5,$6,'granted',$7::jsonb,$8,$9,$10,$11,$12)`,
			cdID, term.ID, in.StudentID, rev, term.CreditHundredths, stateBefore, mustJSON(eff), term.RuleVersion, in.Reason, w.user.ID, w.user.Name, now); err != nil {
			return nil, err
		}
		c.State, c.Hundredths, c.Basis, c.Reason, c.Actor, c.Revision, c.Version = "granted", term.CreditHundredths, eff, in.Reason, w.user.Name, rev, c.Version+1
		if _, err := w.tx.Exec(ctx, `UPDATE students_term SET credit_state=$3, credit_hundredths=$4, basis_decision_ids=$5::jsonb, credit_reason=$6, credit_actor=$7, revision=$8, version=$9, updated_at=$10 WHERE term_id=$1 AND student_id=$2`,
			term.ID, in.StudentID, c.State, c.Hundredths, mustJSON(c.Basis), c.Reason, c.Actor, c.Revision, c.Version, now); err != nil {
			return nil, err
		}
		w.audit("credit_grant", "student", in.StudentID, map[string]any{"credit_decision_id": cdID, "state_before": stateBefore, "basis_decision_ids": eff, "minutes": c.Minutes})
		resp["already"] = false
		resp["credit"] = "granted"
		resp["credit_hundredths"] = c.Hundredths
		resp["basis_decision_ids"] = c.Basis
		resp["revision"] = c.Revision
		resp["version"] = c.Version
		resp["credit_decision_id"] = cdID
		resp["state_before"] = stateBefore
		resp["student_name"] = sname
		return resp, nil
	case "revoke":
		if c.State != "granted" && c.State != "pending" {
			return nil, errConflict("INVALID_STATE", "当前没有有效或待复核的学分可撤销（当前状态："+c.State+"）", map[string]any{"credit": c.State})
		}
		stateBefore := c.State
		cdID := newID("CD")
		rev := c.Revision + 1
		if _, err := w.tx.Exec(ctx, `INSERT INTO credit_decisions(id,term_id,student_id,revision,action,credit_hundredths,state_before,state_after,basis_decision_ids,rule_version,reason,actor_id,actor_name,created_at)
			VALUES($1,$2,$3,$4,'revoke',0,$5,'revoked',$6::jsonb,$7,$8,$9,$10,$11)`,
			cdID, term.ID, in.StudentID, rev, stateBefore, mustJSON(c.Basis), term.RuleVersion, in.Reason, w.user.ID, w.user.Name, now); err != nil {
			return nil, err
		}
		c.State, c.Hundredths, c.Reason, c.Actor, c.Revision, c.Version = "revoked", 0, in.Reason, w.user.Name, rev, c.Version+1
		if _, err := w.tx.Exec(ctx, `UPDATE students_term SET credit_state=$3, credit_hundredths=$4, credit_reason=$5, credit_actor=$6, revision=$7, version=$8, updated_at=$9 WHERE term_id=$1 AND student_id=$2`,
			term.ID, in.StudentID, c.State, c.Hundredths, c.Reason, c.Actor, c.Revision, c.Version, now); err != nil {
			return nil, err
		}
		w.audit("credit_revoke", "student", in.StudentID, map[string]any{"credit_decision_id": cdID, "state_before": stateBefore, "minutes": c.Minutes})
		resp["credit"] = "revoked"
		resp["credit_hundredths"] = 0
		resp["basis_decision_ids"] = c.Basis
		resp["revision"] = c.Revision
		resp["version"] = c.Version
		resp["credit_decision_id"] = cdID
		resp["state_before"] = stateBefore
		resp["student_name"] = sname
		return resp, nil
	}
	return nil, errValidation("action", "不支持的操作")
}

// loadEffectiveDecisionIDs 返回学生本学期当前全部有效通过决定 ID（升序）。
func loadEffectiveDecisionIDs(ctx context.Context, q DBTX, termID, studentID string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT d.id FROM records r JOIN decisions d ON d.id=r.current_decision_id
		WHERE r.student_id=$1 AND r.term_id=$2 AND d.action='approve'`, studentID, termID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}
