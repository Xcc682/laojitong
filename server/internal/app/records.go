package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type completionInput struct {
	IDs  []string `json:"ids"`
	Done *bool    `json:"done"`
	Note string   `json:"note"`
}

// completion：POST /activities/:id/completion {ids,done,note}
func (a *App) completion(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可确认任务完成情况")
	}
	id := w.c.Param("id")
	var in completionInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if in.Done == nil {
		return nil, errValidation("done", "缺少 done 字段（true 已完成 / false 未完成）")
	}
	ids := uniqueSorted(in.IDs)
	if len(ids) == 0 {
		return nil, errValidation("ids", "请至少选择一条记录")
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 300 {
		return nil, errValidation("note", "说明不能超过 300 个字")
	}
	if !*in.Done && note == "" {
		return nil, errValidation("note", "未完成须逐项注明原因")
	}
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	if _, err := w.tx.Exec(ctx, `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(ctx, w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || !w.user.manages(act.OwnerID, act.CollegeID) {
		return nil, errNotFound("活动不存在或无权操作")
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if act.TermID != term.ID {
		return nil, archivedTerm()
	}
	if act.Status != "in" && act.Status != "out" && act.Status != "closed" {
		return nil, errConflict("INVALID_STATE", "仅已开场或已结束的活动可确认任务完成情况", map[string]any{"status": act.Status})
	}
	// 按 ID 升序锁定记录
	lrows, err := w.tx.Query(ctx, `SELECT id FROM records WHERE activity_id=$1 AND id = ANY($2) ORDER BY id FOR UPDATE`, id, ids)
	if err != nil {
		return nil, err
	}
	var found []string
	for lrows.Next() {
		var rid string
		if err := lrows.Scan(&rid); err != nil {
			lrows.Close()
			return nil, err
		}
		found = append(found, rid)
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	if len(found) != len(ids) {
		missing := []string{}
		set := map[string]bool{}
		for _, f := range found {
			set[f] = true
		}
		for _, x := range ids {
			if !set[x] {
				missing = append(missing, x)
			}
		}
		return nil, errValidation("ids", "以下记录不存在或不属于该活动：%s", strings.Join(missing, "、"))
	}
	recs, err := loadRecords(ctx, w.tx, `r.activity_id=$1 AND r.id = ANY($2)`, id, ids)
	if err != nil {
		return nil, err
	}
	// 先整体校验，任一条不可改则整批不写
	var conflicts []string
	for _, r := range recs {
		switch r.Status {
		case "active", "exception", "ready", "verified":
			// verified（已提交学院审核、尚未决定）仍允许带队人更正完成情况
		default:
			conflicts = append(conflicts, r.ID)
		}
	}
	if len(conflicts) > 0 {
		return nil, errConflict("INVALID_STATE", "以下记录已认定、结案或等待学生补充，不能修改完成情况："+strings.Join(conflicts, "、"), map[string]any{"conflicts": conflicts})
	}
	comp := "done"
	action := "带队确认完成"
	if !*in.Done {
		comp = "fail"
		action = "带队标记未完成"
	}
	out := make([]map[string]any, 0, len(recs))
	for _, r := range recs {
		newNote := r.CompletionNote
		if *in.Done {
			if note != "" || newNote == "" {
				newNote = note
			}
		} else {
			newNote = note
		}
		if _, err := w.tx.Exec(ctx, `UPDATE records SET completion=$2, completion_note=$3, updated_at=$4, version=version+1 WHERE id=$1`, r.ID, comp, newNote, w.now); err != nil {
			return nil, err
		}
		hnote := note
		if hnote == "" && *in.Done {
			hnote = "任务验收完成"
		}
		if err := addHistory(ctx, w.tx, r.ID, w.now, w.user.Name, action, hnote); err != nil {
			return nil, err
		}
		// 活动已结场时，完成情况变化需要重新判定记录状态
		if act.Status == "closed" && (r.Status == "exception" || r.Status == "ready") {
			r.Completion, r.CompletionNote = comp, newNote
			if err := a.reevaluateClosedRecord(ctx, w.tx, act, r, w.user.ID, w.user.Name, w.now, w.requestID); err != nil {
				return nil, err
			}
		}
		out = append(out, map[string]any{"id": r.ID, "completion": comp, "version": r.Version + 1})
	}
	w.audit("completion_mark", "activity", id, map[string]any{"ids": ids, "done": *in.Done})
	// 回读记录状态
	updated, err := loadRecords(ctx, w.tx, `r.activity_id=$1 AND r.id = ANY($2)`, id, ids)
	if err != nil {
		return nil, err
	}
	res := make([]map[string]any, 0, len(updated))
	for _, r := range updated {
		res = append(res, map[string]any{"id": r.ID, "completion": r.Completion, "status": r.Status, "anomaly": r.Anomaly, "suggested": suggestedMinutes(r), "minutes": r.Minutes, "version": r.Version})
	}
	return map[string]any{"ok": true, "updated": len(updated), "done": *in.Done, "records": res}, nil
}

// reevaluateClosedRecord 在活动已结场后，因任务完成情况变化重新判定：考勤齐全且完成直接自动计入有效时长。
func (a *App) reevaluateClosedRecord(ctx context.Context, tx pgx.Tx, act *ActivityRow, r *RecordRow, actorID, actorName string, now time.Time, requestID string) error {
	status, anomaly := "approved", ""
	var effS, effE time.Time
	effM := 0
	if act.StartAt == nil || act.EndAt == nil {
		status, anomaly = "exception", "活动时间缺失"
	} else {
		switch {
		case r.InAt == nil && r.OutAt == nil:
			anomaly = "缺签到和签退"
		case r.OutAt == nil:
			anomaly = "缺签退"
		case r.InAt == nil:
			anomaly = "缺签到"
		case r.Completion == "fail":
			anomaly = "未完成任务"
		default:
			s, e, ok := EffectiveInterval(*r.InAt, *r.OutAt, *act.StartAt, *act.EndAt, act.ClosedAt)
			if ok {
				effM = EffectiveMinutes(s, e)
				effS, effE = s, e
			}
			if effM <= 0 {
				anomaly = "有效时长为零"
			} else {
				// 与本人已生效或待认定的其他记录重叠
				effs, err := loadApprovedAndReadyIntervals(ctx, tx, act, r)
				if err != nil {
					return err
				}
				for _, o := range effs {
					if IntervalsOverlap(s, e, o.start, o.end) {
						anomaly = "与本人已有有效记录时段重叠"
						break
					}
				}
			}
		}
		if anomaly != "" {
			status = "exception"
		}
	}
	if status == "approved" {
		term, err := a.loadTerm(ctx, tx, act.TermID)
		if err != nil {
			return err
		}
		locked, err := lockStudentTerms(ctx, tx, term.ID, []string{r.StudentID})
		if err != nil {
			return err
		}
		var curRev int
		if err := tx.QueryRow(ctx, `SELECT revision FROM records WHERE id=$1`, r.ID).Scan(&curRev); err != nil {
			return err
		}
		if _, err := a.approveRecordImmediate(ctx, tx, term, act, r.ID, r.StudentID, curRev, effS, effE, "scan", effM, "任务完成，自动计入有效时长", actorID, actorName, nil, now, requestID); err != nil {
			return err
		}
		return recomputeStudents(ctx, tx, term, locked, now)
	}
	note := "任务完成情况更新，重新标记异常：" + anomaly
	if anomaly == "未完成任务" && r.CompletionNote != "" {
		note = "任务完成情况更新，标记未完成任务（" + r.CompletionNote + "）"
	}
	if _, err := tx.Exec(ctx, `UPDATE records SET status='exception', anomaly=$2, reason=$3, updated_at=$4, version=version+1 WHERE id=$1`, r.ID, anomaly, anomaly, now); err != nil {
		return err
	}
	return addHistory(ctx, tx, r.ID, now, actorName, "重新判定", note)
}

// loadApprovedAndReadyIntervals 返回同学期本人其他记录的生效区间（已通过决定、待认定原始扫码、已核实区间）。
func loadApprovedAndReadyIntervals(ctx context.Context, q DBTX, act *ActivityRow, r *RecordRow) ([]effectiveInterval, error) {
	out, err := loadEffectiveIntervals(ctx, q, act.TermID, r.StudentID, r.ID)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT r2.id,r2.status,r2.completion,r2.verified_start,r2.verified_end,tin.server_at,tout.server_at
		FROM records r2
		LEFT JOIN attendance_events tin ON tin.record_id=r2.id AND tin.kind='in'
		LEFT JOIN attendance_events tout ON tout.record_id=r2.id AND tout.kind='out'
		WHERE r2.student_id=$1 AND r2.term_id=$2 AND r2.id<>$3 AND r2.status IN ('ready','verified','submitted','returned')`, r.StudentID, act.TermID, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, st, comp string
		var vs, ve, tin, tout pgtype.Timestamptz
		if err := rows.Scan(&id, &st, &comp, &vs, &ve, &tin, &tout); err != nil {
			return nil, err
		}
		var ivStart, ivEnd *time.Time
		if comp != "done" {
			continue
		}
		if vs.Valid && ve.Valid {
			s, e := vs.Time, ve.Time
			ivStart, ivEnd = &s, &e
		} else if tin.Valid && tout.Valid {
			s, e := tin.Time, tout.Time
			ivStart, ivEnd = &s, &e
		}
		if ivStart == nil || ivEnd == nil || act.StartAt == nil || act.EndAt == nil {
			continue
		}
		s, e, ok := EffectiveInterval(*ivStart, *ivEnd, *act.StartAt, *act.EndAt, act.ClosedAt)
		if ok && EffectiveMinutes(s, e) > 0 {
			out = append(out, effectiveInterval{recordID: id, start: s, end: e})
		}
	}
	return out, rows.Err()
}

// ---- 核对单 ----

type caseRow struct {
	ID, RecordID, State, CreatedBy string
	Version                        int
	CreatedAt, UpdatedAt           time.Time
	ProposedStart, ProposedEnd     *time.Time
	StudentNote                    string
	VerifiedStart, VerifiedEnd     *time.Time
	VerifiedBy                     string
	VerifiedAt                     *time.Time
	Evidence                       string
	ReturnNote, ReturnedBy         string
	ReturnedAt, ResolvedAt         *time.Time
	Resolution, ResolutionNote     string
}

func scanCase(row interface{ Scan(...any) error }) (*caseRow, error) {
	var c caseRow
	var ps, pe, vs, ve, va, ra, rea pgtype.Timestamptz
	err := row.Scan(&c.ID, &c.RecordID, &c.State, &c.Version, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &ps, &pe, &c.StudentNote,
		&vs, &ve, &c.VerifiedBy, &va, &c.Evidence, &c.ReturnNote, &c.ReturnedBy, &ra, &rea, &c.Resolution, &c.ResolutionNote)
	if err != nil {
		return nil, err
	}
	c.ProposedStart, c.ProposedEnd = tsPtr(ps), tsPtr(pe)
	c.VerifiedStart, c.VerifiedEnd = tsPtr(vs), tsPtr(ve)
	c.VerifiedAt, c.ReturnedAt, c.ResolvedAt = tsPtr(va), tsPtr(ra), tsPtr(rea)
	return &c, nil
}

const caseCols = `id,record_id,state,version,created_by,created_at,updated_at,proposed_start,proposed_end,student_note,
	verified_start,verified_end,COALESCE(verified_by,''),verified_at,evidence,return_note,COALESCE(returned_by,''),returned_at,resolved_at,resolution,resolution_note`

func findInflightCase(ctx context.Context, tx pgx.Tx, recordID string) (*caseRow, error) {
	row := tx.QueryRow(ctx, `SELECT `+caseCols+` FROM cases WHERE record_id=$1 AND state IN ('SUBMITTED','NEEDS_INFO','VERIFIED') FOR UPDATE`, recordID)
	c, err := scanCase(row)
	if isNoRows(err) {
		return nil, nil
	}
	return c, err
}

func addCaseEvent(ctx context.Context, q DBTX, caseID, recordID string, at time.Time, actor *User, action, note string) error {
	_, err := q.Exec(ctx, `INSERT INTO case_events(case_id,record_id,at,actor_id,actor_name,actor_role,action,note) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		caseID, recordID, at, actor.ID, actor.Name, actor.Role, action, note)
	return err
}

type caseInput struct {
	Action         string   `json:"action"`
	StartAt        *string  `json:"start_at"`
	EndAt          *string  `json:"end_at"`
	Note           string   `json:"note"`
	EvidenceImages []string `json:"evidence_images"`
	Version        *int     `json:"version"`
}

// activityRoster：GET /activities/:id/roster — 本场带队学生或管理员查看签到/签退实时名单。
func (r *readCtx) activityRoster() (any, error) {
	id := r.c.Param("id")
	act, err := loadActivity(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil {
		return nil, errNotFound("活动不存在")
	}
	if !act.canRunField(r.user) && !(r.user.canAudit() && r.user.CollegeID == act.CollegeID) {
		return nil, errForbidden("仅本场负责人或管理员可查看签到名单")
	}
	rows, err := r.tx.Query(r.ctx(), `SELECT
		e.student_id,
		COALESCE(u.name,''),
		COALESCE(NULLIF(u.student_no,''), u.account, ''),
		COALESCE(c.name, ''),
		COALESCE(rec.status, 'active'),
		COALESCE(rec.minutes, 0),
		(SELECT server_at FROM attendance_events ae WHERE ae.enrollment_id=e.id AND ae.kind='in' LIMIT 1),
		(SELECT server_at FROM attendance_events ae WHERE ae.enrollment_id=e.id AND ae.kind='out' LIMIT 1)
	FROM enrollments e
	JOIN users u ON u.id=e.student_id
	LEFT JOIN classes c ON c.id=u.class_id
	LEFT JOIN records rec ON rec.enrollment_id=e.id
	WHERE e.activity_id=$1 AND e.state='active'
	ORDER BY u.name, u.account`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	var studentIDs []string
	checkedIn, checkedOut := 0, 0
	for rows.Next() {
		var sid, name, acc, cls, rStatus string
		var mins int
		var inAt, outAt NTime
		if err := rows.Scan(&sid, &name, &acc, &cls, &rStatus, &mins, &inAt, &outAt); err != nil {
			return nil, err
		}
		if inAt.Valid {
			checkedIn++
		}
		if outAt.Valid {
			checkedOut++
		}
		studentIDs = append(studentIDs, sid)
		items = append(items, map[string]any{
			"student_id": sid,
			"name":       name,
			"account":    acc,
			"class_name": classLabel(cls),
			"status":     rStatus,
			"minutes":    mins,
			"in_at":      inAt.Str(r.App.Loc),
			"out_at":     outAt.Str(r.App.Loc),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if act.canRunField(r.user) {
		if err := r.attachReviewAvatars(items, studentIDs); err != nil {
			return nil, err
		}
	}
	total := len(items)
	return map[string]any{
		"activity": map[string]any{
			"id":       act.ID,
			"title":    act.Title,
			"status":   act.Status,
			"start_at": FormatTimePtr(act.StartAt, r.App.Loc),
			"end_at":   FormatTimePtr(act.EndAt, r.App.Loc),
			"capacity": act.Capacity,
		},
		"summary": map[string]any{
			"total":           total,
			"checked_in":      checkedIn,
			"not_checked_in":  total - checkedIn,
			"checked_out":     checkedOut,
			"not_checked_out": max(0, checkedIn-checkedOut),
		},
		"items": items,
	}, nil
}

// activityCases：GET /activities/:id/cases — 仅返回学生实际提交过补签/更正申请的记录，未申请的异常记录不出现。
func (r *readCtx) activityCases() (any, error) {
	id := r.c.Param("id")
	act, err := loadActivity(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil {
		return nil, errNotFound("活动不存在")
	}
	if !act.canReviewCases(r.user) && !r.user.manages(act.OwnerID, act.CollegeID) {
		return nil, errForbidden("仅本场带队学生或管理员可查看补签核实")
	}
	recs, err := loadRecords(r.ctx(), r.tx, `r.activity_id=$1 AND r.status IN ('submitted','returned','approved','rejected') AND EXISTS(SELECT 1 FROM cases c WHERE c.record_id=r.id)`, id)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(recs))
	var studentIDs []string
	pending := 0
	for _, rec := range recs {
		if rec.Status == "submitted" {
			pending++
		}
		j := buildRecordJSON(rec, r.App.Loc)
		j["self"] = rec.StudentID == r.user.ID
		studentIDs = append(studentIDs, rec.StudentID)
		items = append(items, j)
	}
	if err := r.attachReviewAvatars(items, studentIDs); err != nil {
		return nil, err
	}
	return map[string]any{
		"items":         items,
		"pending_count": pending,
		"activity": map[string]any{
			"id":       act.ID,
			"title":    act.Title,
			"start_at": FormatTimePtr(act.StartAt, r.App.Loc),
			"end_at":   FormatTimePtr(act.EndAt, r.App.Loc),
			"status":   act.Status,
			"version":  act.Version,
		},
	}, nil
}

// caseAction：POST /records/:id/case {action: submit|return|approve|reject|verify, start_at, end_at, note, version}
func (a *App) caseAction(w *writeCtx) (any, error) {
	id := w.c.Param("id")
	var in caseInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	in.Action = strings.TrimSpace(in.Action)
	in.Note = strings.TrimSpace(in.Note)
	switch in.Action {
	case "submit", "return", "approve", "reject", "verify":
	default:
		return nil, errValidation("action", "action 须为 submit、return、approve、reject 或 verify")
	}
	if in.Version == nil {
		return nil, errValidation("version", "缺少版本号 version")
	}
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	var activityID, studentID, recTermID string
	err := w.tx.QueryRow(ctx, `SELECT activity_id, student_id, term_id FROM records WHERE id=$1`, id).Scan(&activityID, &studentID, &recTermID)
	if isNoRows(err) {
		return nil, errNotFound("记录不存在或无权查看")
	}
	if err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if recTermID != term.ID {
		return nil, archivedTerm()
	}
	// 统一加锁顺序：先锁 students_term，再锁 records（避免并发死锁）。
	var locked map[string]*creditRow
	if in.Action == "approve" || in.Action == "reject" {
		locked, err = lockStudentTerms(ctx, w.tx, term.ID, []string{studentID})
		if err != nil {
			return nil, err
		}
	}
	if _, err := w.tx.Exec(ctx, `SELECT id FROM records WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	r, err := loadRecord(ctx, w.tx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errNotFound("记录不存在或无权查看")
	}
	act, err := loadActivity(ctx, w.tx, activityID)
	if err != nil {
		return nil, err
	}
	now := w.now
	switch in.Action {
	case "submit":
		if w.user.Role != RoleStudent {
			return nil, errForbidden("仅学生本人可提交或补充核对申请")
		}
		if r.StudentID != w.user.ID {
			return nil, errNotFound("记录不存在或无权查看")
		}
		if *in.Version != r.Version {
			return nil, errConflict("STALE_VERSION", "记录已被更新，请刷新后重试", map[string]any{"current_version": r.Version})
		}
		if r.DecSource == "leader" {
			return nil, errConflict("INVALID_STATE", "带队时长无需补签", nil)
		}
		if r.Status == "active" {
			return nil, errConflict("INVALID_STATE", "活动尚未结束，暂不能提交核对申请", map[string]any{"status": r.Status})
		}
		ps, aerr := parseTimeField("start_at", in.StartAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		pe, aerr := parseTimeField("end_at", in.EndAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		if ps == nil {
			return nil, errValidation("start_at", "请填写预计开始时间")
		}
		if pe == nil {
			return nil, errValidation("end_at", "请填写预计结束时间")
		}
		if !ps.Before(*pe) {
			return nil, errValidation("end_at", "预计结束时间必须晚于预计开始时间")
		}
		if n := utf8.RuneCountInString(in.Note); n < 5 || n > 300 {
			return nil, errValidation("note", "情况说明须为 5–300 个字")
		}
		imgs := make([]string, 0, 3)
		for _, u := range in.EvidenceImages {
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			var owned bool
			if err := w.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM evidence_uploads WHERE url=$1 AND student_id=$2)`, u, w.user.ID).Scan(&owned); err != nil {
				return nil, err
			}
			if !owned || !evidenceExists(u) {
				return nil, errValidation("evidence_images", "现场照片地址无效，请重新上传")
			}
			imgs = append(imgs, u)
			if len(imgs) >= 3 {
				break
			}
		}
		if len(imgs) == 0 {
			return nil, errValidation("evidence_images", "请上传至少 1 张现场照片作为核对依据")
		}
		imgsJSON, _ := json.Marshal(imgs)
		cur, err := findInflightCase(ctx, w.tx, r.ID)
		if err != nil {
			return nil, err
		}
		if cur != nil && (cur.State == "SUBMITTED" || cur.State == "VERIFIED") {
			return nil, errConflict("CASE_PENDING", "该记录已有在途核对申请，请等待处理结果", map[string]any{"case_id": cur.ID, "case_state": cur.State})
		}
		var caseID string
		if cur != nil && cur.State == "NEEDS_INFO" {
			// 补充：复用单号与上一版留存的事件
			caseID = cur.ID
			if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='SUBMITTED', proposed_start=$2, proposed_end=$3, student_note=$4, evidence_images=$5::jsonb, updated_at=$6, version=version+1 WHERE id=$1`,
				caseID, ps, pe, in.Note, string(imgsJSON), now); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, caseID, r.ID, now, w.user, "supplement", in.Note); err != nil {
				return nil, err
			}
		} else {
			caseID = newID("C")
			if _, err := w.tx.Exec(ctx, `INSERT INTO cases(id,record_id,state,version,created_by,created_at,updated_at,proposed_start,proposed_end,student_note,evidence_images) VALUES($1,$2,'SUBMITTED',1,$3,$4,$4,$5,$6,$7,$8::jsonb)`,
				caseID, r.ID, w.user.ID, now, ps, pe, in.Note, string(imgsJSON)); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, caseID, r.ID, now, w.user, "submit", in.Note); err != nil {
				return nil, err
			}
		}
		if _, err := w.tx.Exec(ctx, `UPDATE records SET status='submitted', active_case_id=$2, case_note=$3, evidence_images=$4::jsonb, proposed_start=$5, proposed_end=$6, reason='', updated_at=$7, version=version+1 WHERE id=$1`,
			r.ID, caseID, in.Note, string(imgsJSON), ps, pe, now); err != nil {
			return nil, err
		}
		hact := "提交核对申请"
		if cur != nil {
			hact = "补充核对申请"
		}
		if err := addHistory(ctx, w.tx, r.ID, now, w.user.Name, hact, fmt.Sprintf("单号 %s：预计 %s；说明：%s", caseID, shortRange(*ps, *pe, a.Loc), in.Note)); err != nil {
			return nil, err
		}
		w.audit("case_"+map[bool]string{true: "supplement", false: "submit"}[cur != nil], "record", r.ID, map[string]any{"case_id": caseID})
		return map[string]any{"ok": true, "id": caseID, "case_id": caseID, "record_id": r.ID, "case_state": "SUBMITTED", "status": "submitted", "version": r.Version + 1}, nil

	case "return":
		isLeader := act.canReviewCases(w.user)
		if !isLeader && !w.user.canPublish() && !w.user.canAudit() {
			return nil, errForbidden("仅本场带队学生或管理员可退回核对申请")
		}
		if isLeader && r.StudentID == w.user.ID {
			return nil, errForbidden("不能审核本人的补签申请")
		}
		if !isLeader && w.user.Role == RoleHost && r.ActivityOwnerID != w.user.ID {
			return nil, errNotFound("记录不存在或无权操作")
		}
		if !isLeader && w.user.canAudit() && !w.user.managesCollege(r.CollegeID) {
			return nil, errNotFound("记录不存在或无权操作")
		}
		if *in.Version != r.Version {
			return nil, errConflict("STALE_VERSION", "记录已被更新，请刷新后重试", map[string]any{"current_version": r.Version})
		}
		if in.Note == "" {
			return nil, errValidation("note", "请填写退回原因")
		}
		if utf8.RuneCountInString(in.Note) > 300 {
			return nil, errValidation("note", "退回原因不能超过 300 个字")
		}
		cur, err := findInflightCase(ctx, w.tx, r.ID)
		if err != nil {
			return nil, err
		}
		if cur == nil {
			return nil, errConflict("INVALID_STATE", "当前没有可退回的在途核对申请", nil)
		}
		if (isLeader || w.user.Role == RoleHost) && cur.State != "SUBMITTED" {
			return nil, errConflict("INVALID_STATE", "仅待带队核实的申请可退回补充", map[string]any{"case_state": cur.State})
		}
		if !isLeader && w.user.canAudit() && cur.State == "NEEDS_INFO" {
			return nil, errConflict("INVALID_STATE", "该申请已退回待学生补充，无需重复退回", map[string]any{"case_state": cur.State})
		}
		if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='NEEDS_INFO', return_note=$2, returned_by=$3, returned_at=$4, updated_at=$4, version=version+1 WHERE id=$1`,
			cur.ID, in.Note, w.user.Name, now); err != nil {
			return nil, err
		}
		if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, now, w.user, "return", in.Note); err != nil {
			return nil, err
		}
		if _, err := w.tx.Exec(ctx, `UPDATE records SET status='returned', reason=$2, updated_at=$3, version=version+1 WHERE id=$1`, r.ID, in.Note, now); err != nil {
			return nil, err
		}
		if err := addHistory(ctx, w.tx, r.ID, now, w.user.Name, "退回补充", in.Note); err != nil {
			return nil, err
		}
		w.audit("case_return", "record", r.ID, map[string]any{"case_id": cur.ID, "note": in.Note})
		return map[string]any{"ok": true, "id": cur.ID, "case_id": cur.ID, "record_id": r.ID, "case_state": "NEEDS_INFO", "status": "returned", "version": r.Version + 1}, nil

	case "approve":
		if !act.canReviewCases(w.user) {
			return nil, errForbidden("仅本场带队学生可核实通过补签")
		}
		if r.StudentID == w.user.ID {
			return nil, errForbidden("不能审核本人的补签申请")
		}
		if *in.Version != r.Version {
			return nil, errConflict("STALE_VERSION", "记录已被更新，请刷新后重试", map[string]any{"current_version": r.Version})
		}
		if r.Status != "submitted" {
			return nil, errConflict("INVALID_STATE", "学生尚未提交补签申请，无法核实计入", map[string]any{"status": r.Status})
		}
		cur, err := findInflightCase(ctx, w.tx, r.ID)
		if err != nil {
			return nil, err
		}
		if cur == nil || cur.State != "SUBMITTED" {
			return nil, errConflict("INVALID_STATE", "学生尚未提交补签申请，无法核实计入", nil)
		}
		vs, aerr := parseTimeField("start_at", in.StartAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		ve, aerr := parseTimeField("end_at", in.EndAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		if vs == nil && r.ProposedStart != nil {
			vs = r.ProposedStart
		}
		if ve == nil && r.ProposedEnd != nil {
			ve = r.ProposedEnd
		}
		if vs == nil || ve == nil {
			return nil, errValidation("start_at", "请确认有效的起止时间")
		}
		if !vs.Before(*ve) {
			return nil, errValidation("end_at", "结束时间必须晚于开始时间")
		}
		if act.StartAt == nil || act.EndAt == nil {
			return nil, errConflict("INVALID_STATE", "活动时间不完整", nil)
		}
		if localDate(*vs, a.Loc) != localDate(*act.StartAt, a.Loc) || localDate(*ve, a.Loc) != localDate(*act.EndAt, a.Loc) {
			return nil, errValidation("start_at", "补签时段须在活动当日（%s）内", localDate(*act.StartAt, a.Loc))
		}
		s, e, ok := EffectiveInterval(*vs, *ve, *act.StartAt, *act.EndAt, nil)
		mins := 0
		if ok {
			mins = EffectiveMinutes(s, e)
		}
		if mins <= 0 {
			return nil, errValidation("end_at", "裁剪至活动时段后有效时长为零，请重新核对时间")
		}
		effs, err := loadEffectiveIntervals(ctx, w.tx, act.TermID, r.StudentID, r.ID)
		if err != nil {
			return nil, err
		}
		for _, o := range effs {
			if IntervalsOverlap(s, e, o.start, o.end) {
				return nil, errConflict("TIME_CONFLICT", "与该学生本人其他已计入记录时段重叠", nil)
			}
		}
		reason := in.Note
		if reason == "" {
			reason = "带队核实通过，直接计入时长"
		}
		if utf8.RuneCountInString(reason) > 300 {
			return nil, errValidation("note", "说明不能超过 300 个字")
		}
		var caseID *string
		if cur != nil {
			cid := cur.ID
			caseID = &cid
			if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='RESOLVED', verified_start=$2, verified_end=$3, verified_by=$4, verified_at=$5, evidence=$6, resolved_at=$5, resolution='approved', resolution_note=$6, updated_at=$5, version=version+1 WHERE id=$1`,
				cur.ID, s, e, w.user.Name, now, reason); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, now, w.user, "resolve_approve", reason); err != nil {
				return nil, err
			}
		}
		if _, err := w.tx.Exec(ctx, `UPDATE records SET completion='done', verified_start=$2, verified_end=$3, evidence=$4 WHERE id=$1`, r.ID, s, e, reason); err != nil {
			return nil, err
		}
		decID, err := a.approveRecordImmediate(ctx, w.tx, term, act, r.ID, r.StudentID, r.Revision, s, e, "verified", mins, reason, w.user.ID, w.user.Name, caseID, now, w.requestID)
		if err != nil {
			return nil, err
		}
		if err := recomputeStudents(ctx, w.tx, term, locked, now); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "id": r.ID, "record_id": r.ID, "decision_id": decID, "status": "approved", "minutes": mins, "version": r.Version + 1}, nil

	case "reject":
		if !act.canReviewCases(w.user) {
			return nil, errForbidden("仅本场带队学生可驳回补签申请")
		}
		if r.StudentID == w.user.ID {
			return nil, errForbidden("不能审核本人的补签申请")
		}
		if *in.Version != r.Version {
			return nil, errConflict("STALE_VERSION", "记录已被更新，请刷新后重试", map[string]any{"current_version": r.Version})
		}
		if in.Note == "" {
			return nil, errValidation("note", "请填写不予通过的原因")
		}
		if utf8.RuneCountInString(in.Note) > 300 {
			return nil, errValidation("note", "原因不能超过 300 个字")
		}
		if r.Status != "submitted" {
			return nil, errConflict("INVALID_STATE", "学生尚未提交补签申请，无法驳回", map[string]any{"status": r.Status})
		}
		cur, err := findInflightCase(ctx, w.tx, r.ID)
		if err != nil {
			return nil, err
		}
		if cur == nil || cur.State != "SUBMITTED" {
			return nil, errConflict("INVALID_STATE", "学生尚未提交补签申请，无法驳回", nil)
		}
		var caseID *string
		if cur != nil {
			cid := cur.ID
			caseID = &cid
			if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='REJECTED', resolved_at=$2, resolution='rejected', resolution_note=$3, updated_at=$2, version=version+1 WHERE id=$1`,
				cur.ID, now, in.Note); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, cur.ID, r.ID, now, w.user, "resolve_reject", in.Note); err != nil {
				return nil, err
			}
		}
		// 若已有生效决定（如更正申请被驳回），保留原生效决定与分钟。
		var oldDecAction string
		if r.CurrentDecisionID != "" {
			_ = w.tx.QueryRow(ctx, `SELECT action FROM decisions WHERE id=$1`, r.CurrentDecisionID).Scan(&oldDecAction)
		}
		newRev := r.Revision + 1
		decID := newID("D")
		if _, err := w.tx.Exec(ctx, `INSERT INTO decisions(id,record_id,activity_id,student_id,term_id,revision,action,start_at,end_at,source,minutes,rule_version,reason,case_id,actor_id,actor_name,created_at)
			VALUES($1,$2,$3,$4,$5,$6,'reject',NULL,NULL,'none',0,$7,$8,$9,$10,$11,$12)`,
			decID, r.ID, r.ActivityID, r.StudentID, term.ID, newRev, term.RuleVersion, in.Note, caseID, w.user.ID, w.user.Name, now); err != nil {
			return nil, err
		}
		finalStatus := "rejected"
		if oldDecAction == "approve" {
			finalStatus = "approved"
			if _, err := w.tx.Exec(ctx, `UPDATE records SET status='approved', revision=$2, reason=$3, active_case_id=NULL, updated_at=$4, version=version+1 WHERE id=$1`,
				r.ID, newRev, in.Note, now); err != nil {
				return nil, err
			}
			if err := addHistory(ctx, w.tx, r.ID, now, w.user.Name, "带队驳回更正", "保留原有效时长；理由："+in.Note); err != nil {
				return nil, err
			}
		} else {
			if _, err := w.tx.Exec(ctx, `UPDATE records SET status='rejected', current_decision_id=$2, minutes=0, revision=$3, reason=$4, active_case_id=NULL, updated_at=$5, version=version+1 WHERE id=$1`,
				r.ID, decID, newRev, in.Note, now); err != nil {
				return nil, err
			}
			if err := addHistory(ctx, w.tx, r.ID, now, w.user.Name, "带队不予通过", in.Note); err != nil {
				return nil, err
			}
		}
		_ = writeAudit(ctx, w.tx, now, w.user.ID, w.user.Name, "decision_reject", "record", r.ID, map[string]any{"decision_id": decID, "case_id": caseID}, w.requestID)
		if err := recomputeStudents(ctx, w.tx, term, locked, now); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "id": r.ID, "record_id": r.ID, "decision_id": decID, "status": finalStatus, "version": r.Version + 1}, nil

	case "verify":
		if !w.user.canPublish() {
			return nil, errForbidden("仅管理员可填写核实意见")
		}
		if !w.user.manages(r.ActivityOwnerID, r.CollegeID) {
			return nil, errNotFound("记录不存在或无权操作")
		}
		if *in.Version != r.Version {
			return nil, errConflict("STALE_VERSION", "记录已被更新，请刷新后重试", map[string]any{"current_version": r.Version})
		}
		if r.Status == "active" {
			return nil, errConflict("INVALID_STATE", "活动尚未结束，无需填写核实意见", map[string]any{"status": r.Status})
		}
		if r.Status == "verified" {
			return nil, errConflict("INVALID_STATE", "该记录已提交学院审核，请等待审核结果", map[string]any{"status": r.Status})
		}
		vs, aerr := parseTimeField("start_at", in.StartAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		ve, aerr := parseTimeField("end_at", in.EndAt, a.Loc)
		if aerr != nil {
			return nil, aerr
		}
		if vs == nil {
			return nil, errValidation("start_at", "请填写核实的实际开始时间")
		}
		if ve == nil {
			return nil, errValidation("end_at", "请填写核实的实际结束时间")
		}
		if !vs.Before(*ve) {
			return nil, errValidation("end_at", "核实结束时间必须晚于核实开始时间")
		}
		if r.ActStart != nil && localDate(*vs, a.Loc) != localDate(*r.ActStart, a.Loc) {
			return nil, errValidation("start_at", "核实时段须在活动当日（%s）内", localDate(*r.ActStart, a.Loc))
		}
		if r.ActEnd != nil && localDate(*ve, a.Loc) != localDate(*r.ActEnd, a.Loc) {
			return nil, errValidation("end_at", "核实时段须在活动当日（%s）内", localDate(*r.ActEnd, a.Loc))
		}
		if in.Note == "" {
			return nil, errValidation("note", "请填写核实依据（如分组表、工具归还单、现场见证）")
		}
		if utf8.RuneCountInString(in.Note) > 300 {
			return nil, errValidation("note", "核实依据不能超过 300 个字")
		}
		cur, err := findInflightCase(ctx, w.tx, r.ID)
		if err != nil {
			return nil, err
		}
		var caseID string
		if cur != nil {
			caseID = cur.ID
			if _, err := w.tx.Exec(ctx, `UPDATE cases SET state='VERIFIED', verified_start=$2, verified_end=$3, verified_by=$4, verified_at=$5, evidence=$6, updated_at=$5, version=version+1 WHERE id=$1`,
				caseID, vs, ve, w.user.Name, now, in.Note); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, caseID, r.ID, now, w.user, "verify", in.Note); err != nil {
				return nil, err
			}
		} else {
			caseID = newID("C")
			if _, err := w.tx.Exec(ctx, `INSERT INTO cases(id,record_id,state,version,created_by,created_at,updated_at,verified_start,verified_end,verified_by,verified_at,evidence) VALUES($1,$2,'VERIFIED',1,$3,$4,$4,$5,$6,$7,$4,$8)`,
				caseID, r.ID, w.user.ID, now, vs, ve, w.user.Name, in.Note); err != nil {
				return nil, err
			}
			if err := addCaseEvent(ctx, w.tx, caseID, r.ID, now, w.user, "verify", in.Note); err != nil {
				return nil, err
			}
		}
		if _, err := w.tx.Exec(ctx, `UPDATE records SET status='verified', active_case_id=$2, verified_start=$3, verified_end=$4, evidence=$5, reason='', updated_at=$6, version=version+1 WHERE id=$1`,
			r.ID, caseID, vs, ve, in.Note, now); err != nil {
			return nil, err
		}
		if err := addHistory(ctx, w.tx, r.ID, now, w.user.Name, "填写核实意见", fmt.Sprintf("核实实际时段 %s；依据：%s", shortRange(*vs, *ve, a.Loc), in.Note)); err != nil {
			return nil, err
		}
		w.audit("case_verify", "record", r.ID, map[string]any{"case_id": caseID})
		return map[string]any{"ok": true, "id": caseID, "case_id": caseID, "record_id": r.ID, "case_state": "VERIFIED", "status": "verified", "version": r.Version + 1}, nil
	}
	return nil, errValidation("action", "不支持的操作")
}
