package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type decisionItem struct {
	ID              string `json:"id"`
	RecordID        string `json:"record_id"`
	Version         *int   `json:"version"`
	ExpectedVersion *int   `json:"expected_version"`
}

func (it decisionItem) rid() string {
	if strings.TrimSpace(it.ID) != "" {
		return strings.TrimSpace(it.ID)
	}
	return strings.TrimSpace(it.RecordID)
}

func (it decisionItem) ver() *int {
	if it.Version != nil {
		return it.Version
	}
	return it.ExpectedVersion
}

type decisionInput struct {
	Items  []decisionItem `json:"items"`
	Action string         `json:"action"`
	Reason string         `json:"reason"`
}

func parseDecisionInput(in *decisionInput, preview bool) ([]string, []int, *APIError) {
	in.Action = strings.TrimSpace(in.Action)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Action != "approve" && in.Action != "reject" {
		return nil, nil, errValidation("action", "action 须为 approve（通过）或 reject（不予认定）")
	}
	if len(in.Items) == 0 {
		return nil, nil, errValidation("items", "请至少选择一条记录")
	}
	ids := make([]string, 0, len(in.Items))
	vers := make([]int, 0, len(in.Items))
	seen := map[string]bool{}
	for i, it := range in.Items {
		id := it.rid()
		if id == "" {
			return nil, nil, errValidation("items", "第 %d 项缺少记录编号 id", i+1)
		}
		if seen[id] {
			return nil, nil, errValidation("items", "记录 %s 重复提交", id)
		}
		seen[id] = true
		v := it.ver()
		if v == nil {
			return nil, nil, errValidation("items", "记录 %s 缺少版本号 version", id)
		}
		ids = append(ids, id)
		vers = append(vers, *v)
	}
	if in.Action == "reject" && in.Reason == "" && !preview {
		return nil, nil, errValidation("reason", "不予认定须填写理由")
	}
	if utf8.RuneCountInString(in.Reason) > 300 {
		return nil, nil, errValidation("reason", "理由不能超过 300 个字")
	}
	return ids, vers, nil
}

// loadDecisionRecords 读取记录及其活动；任一记录不存在或不属于审核人本院则返回 404。
func loadDecisionRecords(ctx context.Context, q DBTX, user *User, ids []string, lock bool) ([]*RecordRow, map[string]*ActivityRow, *APIError) {
	order := append([]string(nil), ids...)
	sort.Strings(order)
	rows, err := loadRecords(ctx, q, `r.id = ANY($1)`, order)
	if err != nil {
		return nil, nil, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "读取记录失败"}
	}
	byID := map[string]*RecordRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for _, id := range ids {
		r, ok := byID[id]
		if !ok || !user.managesCollege(r.CollegeID) {
			return nil, nil, errNotFound("记录不存在或无权查看")
		}
	}
	if lock {
		for _, id := range order {
			if _, err := q.Exec(ctx, `SELECT id FROM records WHERE id=$1 FOR UPDATE`, id); err != nil {
				return nil, nil, errInternal("锁定记录失败")
			}
		}
		rows2, err := loadRecords(ctx, q, `r.id = ANY($1)`, order)
		if err != nil {
			return nil, nil, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "读取记录失败"}
		}
		for _, r := range rows2 {
			byID[r.ID] = r
		}
	}
	acts := map[string]*ActivityRow{}
	out := make([]*RecordRow, 0, len(ids))
	for _, id := range order {
		r := byID[id]
		if _, ok := acts[r.ActivityID]; !ok {
			act, err := loadActivity(ctx, q, r.ActivityID)
			if err != nil || act == nil {
				return nil, nil, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "读取活动失败"}
			}
			acts[r.ActivityID] = act
		}
		out = append(out, r)
	}
	return out, acts, nil
}

type decisionPlan struct {
	rec         *RecordRow
	act         *ActivityRow
	version     int
	applyKind   string // "approve" | "reject" | "reject_keep"（驳回更正，保留原决定）
	newDecision string
	newRevision int
	newMinutes  int
	newStatus   string
	start, end  *time.Time
	source      string
	oldDecID    string // 当前有效通过决定（若有）
	oldMinutes  int
	oldKept     bool
	effStart    *time.Time
	effEnd      *time.Time
}

// planDecisions 校验全部条目并计算决定方案；任一条不满足则整体拒绝。
func planDecisions(ctx context.Context, q DBTX, term *Term, loc *time.Location, recs []*RecordRow, acts map[string]*ActivityRow, ids []string, vers []int, action, reason string, now time.Time) ([]*decisionPlan, map[string]any, *APIError) {
	// 版本冲突：一次性列出全部冲突行
	var conflicts []map[string]any
	verByID := map[string]int{}
	for i, id := range ids {
		verByID[id] = vers[i]
	}
	for _, r := range recs {
		if verByID[r.ID] != r.Version {
			conflicts = append(conflicts, map[string]any{"id": r.ID, "version": verByID[r.ID], "current_version": r.Version})
		}
	}
	if len(conflicts) > 0 {
		return nil, nil, errConflict("STALE_VERSION", "记录版本已变化，请刷新后重试", map[string]any{"conflicts": conflicts})
	}
	var batchConflict []map[string]any
	if action == "approve" && len(recs) > 1 {
		for _, r := range recs {
			if r.Status != "ready" {
				batchConflict = append(batchConflict, map[string]any{"id": r.ID, "status": r.Status})
			}
		}
		if len(batchConflict) > 0 {
			return nil, nil, errConflict("BATCH_EXCEPTION", "批量认定仅限正常待认定记录；异常、已核实或有异议的记录请单独处理", map[string]any{"conflicts": batchConflict})
		}
	}
	plans := make([]*decisionPlan, 0, len(recs))
	for _, r := range recs {
		act := acts[r.ActivityID]
		p := &decisionPlan{rec: r, act: act, version: r.Version, newRevision: r.Revision + 1, oldDecID: r.CurrentDecisionID}
		if r.CurrentDecisionID != "" && r.DecAction == "approve" {
			p.oldMinutes = r.DecMinutes
		}
		switch action {
		case "approve":
			if r.Status != "ready" && r.Status != "verified" {
				return nil, nil, errConflict("INVALID_STATE", approveBlockMessage(r.Status, r.ID), map[string]any{"id": r.ID, "status": r.Status})
			}
			if len(recs) > 1 && r.Status != "ready" {
				return nil, nil, errConflict("BATCH_EXCEPTION", "批量认定仅限正常待认定记录", map[string]any{"conflicts": []map[string]any{{"id": r.ID, "status": r.Status}}})
			}
			if r.Completion != "done" {
				return nil, nil, errConflict("EXCEPTION_NOT_READY", "记录 "+r.ID+" 任务未确认完成，不能认定", map[string]any{"id": r.ID})
			}
			if act.StartAt == nil || act.EndAt == nil {
				return nil, nil, errConflict("INVALID_STATE", "活动时间不完整，无法认定", nil)
			}
			var inStart, inEnd *time.Time
			source := "scan"
			if r.Status == "verified" {
				source = "verified"
				inStart, inEnd = r.VerifiedStart, r.VerifiedEnd
				if inStart == nil || inEnd == nil {
					return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 缺少核实时段", nil)
				}
			} else {
				inStart, inEnd = r.InAt, r.OutAt
				if inStart == nil || inEnd == nil {
					return nil, nil, errConflict("EXCEPTION_NOT_READY", "记录 "+r.ID+" 考勤不完整，不能认定", nil)
				}
			}
			s, e, ok := EffectiveInterval(*inStart, *inEnd, *act.StartAt, *act.EndAt, act.ClosedAt)
			m := 0
			if ok {
				m = EffectiveMinutes(s, e)
			}
			if m <= 0 {
				return nil, nil, errConflict("EXCEPTION_NOT_READY", "记录 "+r.ID+" 有效时长为零（缺端、逆序或超出计划时段），不能认定", map[string]any{"id": r.ID})
			}
			p.applyKind = "approve"
			p.newMinutes = m
			p.newStatus = "approved"
			ss, ee := s, e
			p.start, p.end = &ss, &ee
			p.source = source
			p.newDecision = newID("D")
		case "reject":
			switch r.Status {
			case "ready", "exception", "verified", "returned":
			case "submitted":
				return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 的核对申请尚未经带队人核实，不能直接不予认定；可退回或等待核实", map[string]any{"id": r.ID, "status": r.Status})
			case "active":
				return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 所属活动尚未结束，不能审核", map[string]any{"id": r.ID, "status": r.Status})
			case "approved":
				return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 已认定生效；如需更正请先由带队人填写核实意见", map[string]any{"id": r.ID, "status": r.Status})
			case "rejected":
				return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 已结案为不予认定", map[string]any{"id": r.ID, "status": r.Status})
			default:
				return nil, nil, errConflict("INVALID_STATE", "记录 "+r.ID+" 当前状态不可审核", map[string]any{"id": r.ID, "status": r.Status})
			}
			p.newDecision = newID("D")
			if p.oldDecID != "" && r.DecAction == "approve" {
				// 驳回的是针对已生效决定的更正/异议：保留原有效值
				p.applyKind = "reject_keep"
				p.newMinutes = p.oldMinutes
				p.newStatus = "approved"
				p.oldKept = true
				// 保留原生效决定的起止（用于学分依据核对）
				p.start, p.end = r.DecStart, r.DecEnd
				p.source = r.DecSource
			} else {
				p.applyKind = "reject"
				p.newMinutes = 0
				p.newStatus = "rejected"
			}
		}
		plans = append(plans, p)
	}
	// 通过时的重叠校验：与本人其他有效决定、以及本批其他通过项两两比较
	if action == "approve" {
		batchIDs := map[string]bool{}
		for _, p := range plans {
			batchIDs[p.rec.ID] = true
		}
		effCache := map[string][]effectiveInterval{}
		for _, p := range plans {
			effs, ok := effCache[p.rec.StudentID]
			if !ok {
				var err error
				effs, err = loadEffectiveIntervals(ctx, q, term.ID, p.rec.StudentID, "")
				if err != nil {
					return nil, nil, errInternal("读取有效时段失败")
				}
				// 去掉本批将被替换的记录旧区间
				kept := effs[:0]
				for _, e := range effs {
					if !batchIDs[e.recordID] {
						kept = append(kept, e)
					}
				}
				effs = kept
				effCache[p.rec.StudentID] = effs
			}
			for _, e := range effs {
				if IntervalsOverlap(*p.start, *p.end, e.start, e.end) {
					return nil, nil, errConflict("OVERLAP_CONFLICT", fmt.Sprintf("记录 %s 的有效时段与记录 %s 已有有效时段重叠，请修正为互不重叠的有据区间后再认定", p.rec.ID, e.recordID),
						map[string]any{"conflicts": []map[string]any{{"id": p.rec.ID, "other_record_id": e.recordID}}})
				}
			}
			for _, other := range plans {
				if other.rec.ID == p.rec.ID || other.rec.StudentID != p.rec.StudentID || other.applyKind != "approve" {
					continue
				}
				if IntervalsOverlap(*p.start, *p.end, *other.start, *other.end) {
					return nil, nil, errConflict("OVERLAP_CONFLICT", fmt.Sprintf("记录 %s 与记录 %s 的有效时段互相重叠，请修正为互不重叠的有据区间后再认定", p.rec.ID, other.rec.ID),
						map[string]any{"conflicts": []map[string]any{{"id": p.rec.ID, "other_record_id": other.rec.ID}}})
				}
			}
		}
	}
	_ = reason
	// 计算预览（每人学期分钟与学分状态变化）
	summary, aerr := simulateDecision(ctx, q, term, loc, plans)
	if aerr != nil {
		return nil, nil, aerr
	}
	return plans, summary, nil
}

func approveBlockMessage(status, id string) string {
	switch status {
	case "exception":
		return "记录 " + id + " 为异常记录，需先由带队人核实或作出不予认定，不能直接通过"
	case "submitted":
		return "记录 " + id + " 待带队人核实，暂不能认定"
	case "returned":
		return "记录 " + id + " 已退回待补充，暂不能认定"
	case "rejected":
		return "记录 " + id + " 已结案为不予认定；如需重新认定请先由带队人核实"
	case "approved":
		return "记录 " + id + " 已认定生效；如需更正请先由带队人填写核实意见"
	case "active":
		return "记录 " + id + " 所属活动尚未结束，不能认定"
	default:
		return "记录 " + id + " 当前状态不可认定"
	}
}

// simulateDecision 在不写库的前提下计算每个受影响学生的学期分钟与学分状态变化。
func simulateDecision(ctx context.Context, q DBTX, term *Term, loc *time.Location, plans []*decisionPlan) (map[string]any, *APIError) {
	type stuState struct {
		beforeMin, afterMin   int
		beforeCredit          string
		afterCredit           string
		beforeHund, afterHund int
		beforeVersion         int
		effAfter              map[string]bool
		oldEffective          []string
		actualPlanMinDelta    int
	}
	byStu := map[string]*stuState{}
	var order []string
	for _, p := range plans {
		if _, ok := byStu[p.rec.StudentID]; !ok {
			var minutes int
			var state string
			var hund int
			var base []byte
			var version int
			err := q.QueryRow(ctx, `SELECT minutes_total, credit_state, credit_hundredths, basis_decision_ids, version FROM students_term WHERE term_id=$1 AND student_id=$2`, term.ID, p.rec.StudentID).
				Scan(&minutes, &state, &hund, &base, &version)
			if isNoRows(err) {
				minutes, state, hund, version = 0, "below", 0, 1
				base = []byte("[]")
			} else if err != nil {
				return nil, errInternal("读取学期汇总失败")
			}
			byStu[p.rec.StudentID] = &stuState{beforeMin: minutes, afterMin: minutes, beforeCredit: state, afterCredit: state,
				beforeHund: hund, afterHund: hund, beforeVersion: version, effAfter: map[string]bool{}}
			order = append(order, p.rec.StudentID)
		}
	}
	// 装载每人当前有效决定集合
	for _, sid := range order {
		st := byStu[sid]
		rows, err := q.Query(ctx, `SELECT r.id, COALESCE(r.current_decision_id,'') FROM records r JOIN decisions d ON d.id=r.current_decision_id
			WHERE r.student_id=$1 AND r.term_id=$2 AND d.action='approve'`, sid, term.ID)
		if err != nil {
			return nil, errInternal("读取有效决定失败")
		}
		for rows.Next() {
			var rid, did string
			if err := rows.Scan(&rid, &did); err != nil {
				rows.Close()
				return nil, errInternal("读取有效决定失败")
			}
			st.effAfter[did] = true
			st.oldEffective = append(st.oldEffective, did)
		}
		rows.Close()
	}
	for _, p := range plans {
		st := byStu[p.rec.StudentID]
		switch p.applyKind {
		case "approve":
			if p.oldDecID != "" {
				delete(st.effAfter, p.oldDecID)
			}
			st.effAfter[p.newDecision] = true
			st.afterMin += p.newMinutes - p.oldMinutes
		case "reject_keep":
			// 原有效决定保留，分钟与生效集合不变
		case "reject":
			if p.oldDecID != "" {
				delete(st.effAfter, p.oldDecID)
			}
			st.afterMin += -p.oldMinutes
		}
	}
	// 虚拟计算学分状态
	students := make([]map[string]any, 0, len(order))
	sort.Strings(order)
	totalBefore, totalAfter := 0, 0
	for _, sid := range order {
		st := byStu[sid]
		state, hund := st.beforeCredit, st.beforeHund
		switch st.beforeCredit {
		case "granted":
			var oldBasis []byte
			_ = q.QueryRow(ctx, `SELECT basis_decision_ids FROM students_term WHERE term_id=$1 AND student_id=$2`, term.ID, sid).Scan(&oldBasis)
			basis := jsonStringArray(oldBasis)
			ok := true
			for _, b := range basis {
				if !st.effAfter[b] {
					ok = false
					break
				}
			}
			if len(basis) > 0 && !ok {
				state, hund = "pending", 0
			}
		case "below":
			if st.afterMin >= term.TargetMinutes {
				state = "eligible"
			}
		case "eligible":
			if st.afterMin < term.TargetMinutes {
				state = "below"
			}
		}
		st.afterCredit, st.afterHund = state, hund
		totalBefore += st.beforeMin
		totalAfter += st.afterMin
		students = append(students, map[string]any{
			"student_id":               sid,
			"before_minutes":           st.beforeMin,
			"after_minutes":            st.afterMin,
			"before_credit":            st.beforeCredit,
			"after_credit":             st.afterCredit,
			"before_credit_hundredths": st.beforeHund,
			"after_credit_hundredths":  st.afterHund,
			"remaining_before":         maxInt(0, term.TargetMinutes-st.beforeMin),
			"remaining_after":          maxInt(0, term.TargetMinutes-st.afterMin),
			"version":                  st.beforeVersion,
		})
	}
	items := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		st := byStu[p.rec.StudentID]
		items = append(items, map[string]any{
			"id":                     p.rec.ID,
			"activity_id":            p.rec.ActivityID,
			"student_id":             p.rec.StudentID,
			"student_name":           p.rec.StudentName,
			"apply":                  p.applyKind,
			"before_minutes":         p.oldMinutes,
			"after_minutes":          p.newMinutes,
			"before_status":          p.rec.Status,
			"after_status":           p.newStatus,
			"start_at":               FormatTimePtr(p.start, loc),
			"end_at":                 FormatTimePtr(p.end, loc),
			"source":                 p.source,
			"student_before_minutes": st.beforeMin,
			"student_after_minutes":  st.afterMin,
			"student_before_credit":  st.beforeCredit,
			"student_after_credit":   st.afterCredit,
			"remaining_minutes":      maxInt(0, term.TargetMinutes-st.afterMin),
		})
	}
	return map[string]any{
		"before":       totalBefore,
		"after":        totalAfter,
		"rule_version": term.RuleVersion,
		"students":     students,
		"items":        items,
	}, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func plansToItems(plans []*decisionPlan, loc *time.Location) []map[string]any {
	out := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		out = append(out, map[string]any{"id": p.rec.ID, "new_minutes": p.newMinutes, "new_status": p.newStatus, "apply": p.applyKind})
	}
	return out
}

// runDecision 是预览与确认共享的校验/预览核心。
func runDecision(ctx context.Context, q DBTX, user *User, loc *time.Location, term *Term, in decisionInput, now time.Time, preview bool) ([]*decisionPlan, map[string]any, *APIError) {
	ids, vers, aerr := parseDecisionInput(&in, preview)
	if aerr != nil {
		return nil, nil, aerr
	}
	recs, acts, aerr := loadDecisionRecords(ctx, q, user, ids, !preview)
	if aerr != nil {
		return nil, nil, aerr
	}
	for _, rec := range recs {
		if rec.TermID != term.ID || acts[rec.ActivityID].TermID != term.ID {
			return nil, nil, archivedTerm()
		}
	}
	plans, summary, aerr := planDecisions(ctx, q, term, loc, recs, acts, ids, vers, in.Action, in.Reason, now)
	if aerr != nil {
		return nil, nil, aerr
	}
	return plans, summary, nil
}

// decisionPreview：POST /decisions/preview（不写库）
func (a *App) decisionPreview(r *readCtx) (any, error) {
	if !r.user.canAudit() {
		return nil, errForbidden("仅管理员可预览认定结果")
	}
	var in decisionInput
	if err := r.bind(&in); err != nil {
		return nil, err
	}
	term, err := a.currentTerm(r.ctx(), r.tx)
	if err != nil {
		return nil, err
	}
	_, summary, aerr := runDecision(r.ctx(), r.tx, r.user, a.Loc, term, in, r.now, true)
	if aerr != nil {
		return nil, aerr
	}
	summary["ok"] = true
	summary["preview"] = true
	summary["action"] = strings.TrimSpace(in.Action)
	return summary, nil
}

// decisions：POST /decisions（确认认定/不予认定，整批事务）
func (a *App) decisions(w *writeCtx) (any, error) {
	if !w.user.canAudit() {
		return nil, errForbidden("仅管理员可作出认定")
	}
	var in decisionInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	in.Action = strings.TrimSpace(in.Action)
	in.Reason = strings.TrimSpace(in.Reason)
	ids, _, aerr := parseDecisionInput(&in, false)
	if aerr != nil {
		return nil, aerr
	}
	// 先锁定涉及学生的学期行（按 student_id 升序）
	var studentIDs []string
	{
		rows, err := w.tx.Query(ctx, `SELECT DISTINCT student_id FROM records WHERE id = ANY($1) ORDER BY student_id`, ids)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sid string
			if err := rows.Scan(&sid); err != nil {
				rows.Close()
				return nil, err
			}
			studentIDs = append(studentIDs, sid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	locked, err := lockStudentTerms(ctx, w.tx, term.ID, studentIDs)
	if err != nil {
		return nil, err
	}
	plans, summary, aerr := runDecision(ctx, w.tx, w.user, a.Loc, term, in, w.now, false)
	if aerr != nil {
		return nil, aerr
	}
	itemResults := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		r := p.rec
		// 找到在途核对单（如有）
		var caseID *string
		var cur *caseRow
		if p.applyKind == "approve" || p.applyKind == "reject" || p.applyKind == "reject_keep" {
			cur, err = findInflightCase(ctx, w.tx, r.ID)
			if err != nil {
				return nil, err
			}
			if cur != nil {
				idc := cur.ID
				caseID = &idc
			}
		}
		var startAt, endAt *time.Time
		if p.applyKind == "approve" {
			startAt, endAt = p.start, p.end
		}
		_, err = w.tx.Exec(ctx, `INSERT INTO decisions(id,record_id,activity_id,student_id,term_id,revision,action,start_at,end_at,source,minutes,rule_version,reason,case_id,actor_id,actor_name,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
			p.newDecision, r.ID, r.ActivityID, r.StudentID, term.ID, p.newRevision, map[string]string{"approve": "approve", "reject": "reject", "reject_keep": "reject"}[p.applyKind],
			startAt, endAt, p.source, p.newMinutes, term.RuleVersion, in.Reason, caseID, w.user.ID, w.user.Name, w.now)
		if err != nil {
			return nil, err
		}
		var histAction, histNote string
		switch p.applyKind {
		case "approve":
			_, err = w.tx.Exec(ctx, `UPDATE records SET status='approved', current_decision_id=$2, minutes=$3, revision=$4, reason=$5, active_case_id=NULL, updated_at=$6, version=version+1 WHERE id=$1`,
				r.ID, p.newDecision, p.newMinutes, p.newRevision, in.Reason, w.now)
			if err != nil {
				return nil, err
			}
			if cur != nil {
				if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='RESOLVED', resolved_at=$2, resolution='approved', resolution_note=$3, updated_at=$2, version=version+1 WHERE id=$1`, cur.ID, w.now, in.Reason); err != nil {
					return nil, err
				}
				if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, w.now, w.user, "resolve_approve", in.Reason); err != nil {
					return nil, err
				}
			}
			histAction = "审核通过"
			histNote = fmt.Sprintf("计入 %d 分钟（规则 %s，决定 %s）", p.newMinutes, term.RuleVersion, p.newDecision)
			if in.Reason != "" {
				histNote += "；" + in.Reason
			}
			_ = writeAudit(ctx, w.tx, w.now, w.user.ID, w.user.Name, "decision_approve", "record", r.ID, map[string]any{"decision_id": p.newDecision, "minutes": p.newMinutes, "before_minutes": p.oldMinutes, "case_id": caseID}, w.requestID)
		case "reject_keep":
			// 驳回更正：保留原有效决定
			_, err = w.tx.Exec(ctx, `UPDATE records SET status='approved', revision=$2, reason=$3, active_case_id=NULL, updated_at=$4, version=version+1 WHERE id=$1`,
				r.ID, p.newRevision, in.Reason, w.now)
			if err != nil {
				return nil, err
			}
			if cur != nil {
				if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='REJECTED', resolved_at=$2, resolution='rejected', resolution_note=$3, updated_at=$2, version=version+1 WHERE id=$1`, cur.ID, w.now, in.Reason); err != nil {
					return nil, err
				}
				if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, w.now, w.user, "resolve_reject", in.Reason); err != nil {
					return nil, err
				}
			}
			histAction = "审核驳回更正"
			histNote = fmt.Sprintf("异议/更正不予采纳，保留原决定 %s（%d 分钟）；理由：%s", p.oldDecID, p.oldMinutes, in.Reason)
			_ = writeAudit(ctx, w.tx, w.now, w.user.ID, w.user.Name, "decision_reject_keep", "record", r.ID, map[string]any{"decision_id": p.newDecision, "kept_decision_id": p.oldDecID, "case_id": caseID}, w.requestID)
		default: // reject
			_, err = w.tx.Exec(ctx, `UPDATE records SET status='rejected', current_decision_id=$2, minutes=0, revision=$3, reason=$4, active_case_id=NULL, updated_at=$5, version=version+1 WHERE id=$1`,
				r.ID, p.newDecision, p.newRevision, in.Reason, w.now)
			if err != nil {
				return nil, err
			}
			if cur != nil {
				if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='REJECTED', resolved_at=$2, resolution='rejected', resolution_note=$3, updated_at=$2, version=version+1 WHERE id=$1`, cur.ID, w.now, in.Reason); err != nil {
					return nil, err
				}
				if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, w.now, w.user, "resolve_reject", in.Reason); err != nil {
					return nil, err
				}
			}
			histAction = "审核不予认定"
			histNote = fmt.Sprintf("决定 %s；理由：%s", p.newDecision, in.Reason)
			_ = writeAudit(ctx, w.tx, w.now, w.user.ID, w.user.Name, "decision_reject", "record", r.ID, map[string]any{"decision_id": p.newDecision, "case_id": caseID}, w.requestID)
		}
		if err := addHistory(ctx, w.tx, r.ID, w.now, w.user.Name, histAction, histNote); err != nil {
			return nil, err
		}
		itemResults = append(itemResults, map[string]any{
			"id":          r.ID,
			"status":      p.newStatus,
			"minutes":     p.newMinutes,
			"version":     r.Version + 1,
			"decision_id": p.newDecision,
			"revision":    p.newRevision,
			"apply":       p.applyKind,
		})
	}
	// 重算受影响学生的有效分钟与学分状态
	if err := recomputeStudents(ctx, w.tx, term, locked, w.now); err != nil {
		return nil, err
	}
	rows, err := w.tx.Query(ctx, `SELECT `+creditCols+` FROM students_term WHERE term_id=$1 AND student_id = ANY($2) ORDER BY student_id`, term.ID, studentIDs)
	if err != nil {
		return nil, err
	}
	studCredits := make([]map[string]any, 0, len(studentIDs))
	for rows.Next() {
		c, err := scanCreditRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		studCredits = append(studCredits, creditJSON(c))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":           true,
		"action":       in.Action,
		"before":       summary["before"],
		"after":        summary["after"],
		"rule_version": term.RuleVersion,
		"items":        itemResults,
		"students":     studCredits,
		"decision_ids": func() []string {
			out := make([]string, 0, len(plans))
			for _, p := range plans {
				out = append(out, p.newDecision)
			}
			return out
		}(),
	}, nil
}
