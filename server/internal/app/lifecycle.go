package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// finalizeDue 将超过“计划结束 + 签退窗口”仍处于 in/out 的场次自动结场（幂等）；
// 并把已到计划结束时间仍未开场（仍 published）场次的待审申请统一收尾为 expired（不生成缺勤或记录）。
// 任何读取或写入都可以调用它作为兜底，因此无需外部定时任务也能进入核对。
func (a *App) finalizeDue(ctx context.Context, tx pgx.Tx, now time.Time) error {
	cutoff := now.Add(-a.Cfg.CodeWindow)
	rows, err := tx.Query(ctx, `SELECT id FROM activities WHERE status IN ('in','out') AND end_at IS NOT NULL AND end_at < $1 ORDER BY id FOR UPDATE SKIP LOCKED`, cutoff)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		act, err := loadActivity(ctx, tx, id)
		if err != nil {
			return err
		}
		if act == nil || (act.Status != "in" && act.Status != "out") {
			continue
		}
		if err := a.closeActivityTx(ctx, tx, act, now, "超过签退窗口，系统自动结场并停码", "system", "系统自动结场", "normal", ""); err != nil {
			return err
		}
	}
	// 到达计划结束时间（now >= end_at）且仍 published 未开场：待审申请收尾为 expired。
	// 活动状态不自动改变，仍由管理员按“未开展场次关闭”收尾；待审学生不产生缺勤或劳动记录。
	return a.expireDuePending(ctx, tx, now)
}

// expireDuePending 把已到计划结束时间仍未开场的 published 活动中的待审申请收尾为 expired/expire（幂等）。
func (a *App) expireDuePending(ctx context.Context, q DBTX, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE enrollments SET state='expired', last_action='expire', ended_at=$2, version=version+1
		WHERE state='pending' AND activity_id IN (
			SELECT id FROM activities WHERE status='published' AND end_at IS NOT NULL AND end_at <= $1
		)`, now, now)
	return err
}

// closeActivityTx 结场（正常结束或未开展关闭），并处理名单与记录。
// mode: "normal"（in/out 正常或提前结束） | "unstarted"（published 已过开始时间未开场）。
func (a *App) closeActivityTx(ctx context.Context, tx pgx.Tx, act *ActivityRow, closedAt time.Time, reason, actorID, actorName, mode, requestID string) error {
	switch mode {
	case "normal":
		tag, err := tx.Exec(ctx, `UPDATE activities SET status='closed', closed_at=$2, reason=$3, updated_at=$4, version=version+1 WHERE id=$1 AND status IN ('in','out')`,
			act.ID, closedAt, reason, closedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errConflict("PHASE_CHANGED", "活动状态已变化，请刷新后重试", nil)
		}
		if err := a.stopCodes(ctx, tx, act.ID, closedAt); err != nil {
			return err
		}
		if err := a.finalizeRecordsAtClose(ctx, tx, act, closedAt, actorID, actorName, requestID); err != nil {
			return err
		}
		// 提前结束/正常结场：若仍有待审申请（异常或旧数据），同步结束为 cancelled/release，不建记录、不记缺勤。
		if err := releasePendingEnrollments(ctx, tx, act.ID, closedAt); err != nil {
			return err
		}
		_ = writeAudit(ctx, tx, closedAt, actorID, actorName, "activity_close", "activity", act.ID, map[string]any{"reason": reason}, requestID)
	case "unstarted":
		tag, err := tx.Exec(ctx, `UPDATE activities SET status='closed', closed_at=$2, reason=$3, updated_at=$4, version=version+1 WHERE id=$1 AND status='published'`,
			act.ID, closedAt, reason, closedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errConflict("PHASE_CHANGED", "活动状态已变化，请刷新后重试", nil)
		}
		if err := a.stopCodes(ctx, tx, act.ID, closedAt); err != nil {
			return err
		}
		if err := releaseEnrollments(ctx, tx, act.ID, closedAt); err != nil {
			return err
		}
		_ = writeAudit(ctx, tx, closedAt, actorID, actorName, "activity_close_unstarted", "activity", act.ID, map[string]any{"reason": reason}, requestID)
	}
	return nil
}

// releaseEnrollments 撤销/未开展关闭时：正式报名与待审申请均标记 cancelled（last_action=release），
// 删除对应 labor 记录（未发生的劳动不产生记录）；待审学生不产生缺勤或记录。
func releaseEnrollments(ctx context.Context, tx pgx.Tx, activityID string, at time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM records WHERE activity_id=$1`, activityID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE enrollments SET state='cancelled', last_action='release', ended_at=$2, version=version+1 WHERE activity_id=$1 AND state IN ('active','pending')`, activityID, at)
	return err
}

// releasePendingEnrollments 仅结束待审申请（提前结场时使用）：cancelled/release，不删除正式记录。
func releasePendingEnrollments(ctx context.Context, tx pgx.Tx, activityID string, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE enrollments SET state='cancelled', last_action='release', ended_at=$2, version=version+1 WHERE activity_id=$1 AND state='pending'`, activityID, at)
	return err
}

// stopCodes 作废该活动全部动态码（数据库失效 + 清理 Redis 当前轮次）。
func (a *App) stopCodes(ctx context.Context, tx pgx.Tx, activityID string, at time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE code_rounds SET invalidated_at=$2 WHERE activity_id=$1 AND invalidated_at IS NULL`, activityID, at); err != nil {
		return err
	}
	if a.RDB != nil {
		if err := a.RDB.Del(ctx, a.roundKey(activityID, "in"), a.roundKey(activityID, "out")).Err(); err != nil {
			log.Printf("redis del round keys failed (activity %s): %v", activityID, err)
		}
	}
	return nil
}

type closeRecRow struct {
	id, studentID, completion, completionNote string
	inAt, outAt                               *time.Time
}

type candInterval struct {
	start, end time.Time
	minutes    int
	ok         bool
}

// approveRecordImmediate 将正常考勤完整或带队补签核实通过的记录直接写入生效决定并更新为 approved（不需重复人工认定）。
func (a *App) approveRecordImmediate(ctx context.Context, tx pgx.Tx, term *Term, act *ActivityRow, rID, studentID string, curRevision int, startAt, endAt time.Time, source string, minutes int, reason, actorID, actorName string, caseID *string, now time.Time, requestID string) (string, error) {
	decID := newID("D")
	newRev := curRevision + 1
	if _, err := tx.Exec(ctx, `INSERT INTO decisions(id,record_id,activity_id,student_id,term_id,revision,action,start_at,end_at,source,minutes,rule_version,reason,case_id,actor_id,actor_name,created_at)
		VALUES($1,$2,$3,$4,$5,$6,'approve',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		decID, rID, act.ID, studentID, term.ID, newRev, startAt, endAt, source, minutes, term.RuleVersion, reason, caseID, actorID, actorName, now); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE records SET status='approved', current_decision_id=$2, minutes=$3, revision=$4, anomaly='', reason=$5, active_case_id=NULL, updated_at=$6, version=version+1 WHERE id=$1`,
		rID, decID, minutes, newRev, reason, now); err != nil {
		return "", err
	}
	histAction := "自动计入时长"
	if caseID != nil {
		histAction = "带队核实通过"
	}
	note := fmt.Sprintf("直接计入 %d 分钟（规则 %s，决定 %s）", minutes, term.RuleVersion, decID)
	if reason != "" {
		note += "；" + reason
	}
	if err := addHistory(ctx, tx, rID, now, actorName, histAction, note); err != nil {
		return "", err
	}
	_ = writeAudit(ctx, tx, now, actorID, actorName, "decision_approve", "record", rID, map[string]any{"decision_id": decID, "minutes": minutes, "case_id": caseID, "auto": caseID == nil}, requestID)
	return decID, nil
}

// finalizeRecordsAtClose 对活动内所有仍在 active 状态的记录执行结场判定：
// 正常签到签退完整且无重叠的记录直接自动计入有效时长（approved）；缺卡/未完成/重叠标记为 exception 交由带队学生核实。
func (a *App) finalizeRecordsAtClose(ctx context.Context, tx pgx.Tx, act *ActivityRow, closedAt time.Time, actorID, actorName, requestID string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM records WHERE activity_id=$1 AND status='active' ORDER BY id FOR UPDATE`, act.ID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	leaders := leaderIDsOf(act)
	if len(ids) == 0 && len(leaders) == 0 {
		return nil
	}
	list, err := loadCloseRows(ctx, tx, ids)
	if err != nil {
		return err
	}
	if act.StartAt == nil || act.EndAt == nil {
		return fmt.Errorf("activity %s missing schedule", act.ID)
	}
	term, err := a.loadTerm(ctx, tx, act.TermID)
	if err != nil {
		return err
	}
	// 先按统一顺序锁定学期汇总行，再核查时段，避免并发结场重复计时。
	students := append([]string(nil), leaders...)
	for _, r := range list {
		students = append(students, r.studentID)
	}
	locked, err := lockStudentTerms(ctx, tx, term.ID, students)
	if err != nil {
		return err
	}
	// 第一遍：计算每个记录的候选区间（签到签退齐全且未标记未完成时自动计算时长）。
	cands := make(map[string]candInterval, len(list))
	for _, r := range list {
		ci := candInterval{}
		if r.completion != "fail" && r.inAt != nil && r.outAt != nil {
			s, e, ok := EffectiveInterval(*r.inAt, *r.outAt, *act.StartAt, *act.EndAt, &closedAt)
			if ok {
				m := EffectiveMinutes(s, e)
				if m > 0 {
					ci = candInterval{start: s, end: e, minutes: m, ok: true}
				}
			}
		}
		cands[r.id] = ci
	}
	// 第二遍：逐条判定并记录需要重算学分的学生。
	approvedCache := map[string][]effectiveInterval{}
	dirtyStudents := make([]string, 0)
	for _, r := range list {
		ci := cands[r.id]
		anomaly, status := "", "approved"
		switch {
		case r.inAt == nil && r.outAt == nil:
			anomaly = "缺签到和签退"
		case r.outAt == nil:
			anomaly = "缺签退"
		case r.inAt == nil:
			anomaly = "缺签到"
		case r.completion == "fail":
			anomaly = "未完成任务"
		case !ci.ok:
			anomaly = "有效时长为零"
		default:
			// 与本人已有有效记录重叠？
			effs, ok := approvedCache[r.studentID]
			if !ok {
				effs, err = loadEffectiveIntervals(ctx, tx, act.TermID, r.studentID, r.id)
				if err != nil {
					return err
				}
				approvedCache[r.studentID] = effs
			}
			overlap := false
			for _, e := range effs {
				if IntervalsOverlap(ci.start, ci.end, e.start, e.end) {
					overlap = true
					break
				}
			}
			if !overlap {
				for _, other := range list {
					if other.id == r.id || other.studentID != r.studentID {
						continue
					}
					oc := cands[other.id]
					if oc.ok && IntervalsOverlap(ci.start, ci.end, oc.start, oc.end) {
						overlap = true
						break
					}
				}
			}
			if overlap {
				anomaly = "与本人已有有效记录时段重叠"
			}
		}
		if anomaly != "" {
			status = "exception"
		}
		if status == "approved" {
			if r.completion != "done" {
				if _, err := tx.Exec(ctx, `UPDATE records SET completion='done', completion_note=CASE WHEN completion_note='' THEN '考勤完整自动完成' ELSE completion_note END WHERE id=$1`, r.id); err != nil {
					return err
				}
			}
			var curRev int
			if err := tx.QueryRow(ctx, `SELECT revision FROM records WHERE id=$1`, r.id).Scan(&curRev); err != nil {
				return err
			}
			if _, err := a.approveRecordImmediate(ctx, tx, term, act, r.id, r.studentID, curRev, ci.start, ci.end, "scan", ci.minutes, "考勤完整，自动计入有效时长", actorID, actorName, nil, closedAt, requestID); err != nil {
				return err
			}
			approvedCache[r.studentID] = append(approvedCache[r.studentID], effectiveInterval{recordID: r.id, start: ci.start, end: ci.end})
			dirtyStudents = append(dirtyStudents, r.studentID)
			continue
		}
		note := "标记异常：" + anomaly + "，可提交补签由带队学生核实"
		if anomaly == "未完成任务" && r.completionNote != "" {
			note = "标记异常：未完成任务（" + r.completionNote + "）"
		}
		if _, err := tx.Exec(ctx, `UPDATE records SET status='exception', anomaly=$2, reason=$3, updated_at=$4, version=version+1 WHERE id=$1`,
			r.id, anomaly, anomaly, closedAt); err != nil {
			return err
		}
		if err := addHistory(ctx, tx, r.id, closedAt, actorName, "结场核对", note); err != nil {
			return err
		}
	}
	// 只在正常结场事务内结算。不回填历史，不占名额，不产生扫码事件。
	if len(leaders) > 0 && act.OpenedAt != nil {
		start, end := *act.OpenedAt, closedAt
		if act.EndAt.Before(end) {
			end = *act.EndAt
		}
		if minutes := EffectiveMinutes(start, end); minutes > 0 {
			for _, studentID := range leaders {
				var overlaps bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (
					SELECT 1 FROM records r JOIN decisions d ON d.id=r.current_decision_id
					WHERE r.student_id=$1 AND r.term_id=$2 AND d.action='approve'
					AND (r.activity_id=$3 OR (d.start_at < $5 AND d.end_at > $4))
				)`, studentID, term.ID, act.ID, start, end).Scan(&overlaps); err != nil {
					return err
				}
				if overlaps {
					if err := writeAudit(ctx, tx, closedAt, actorID, actorName, "leader_time_overlap", "activity", act.ID, map[string]any{"student_id": studentID}, requestID); err != nil {
						return err
					}
					continue
				}
				rID := newID("R")
				if _, err := tx.Exec(ctx, `INSERT INTO records(id,activity_id,student_id,term_id,completion,created_at,updated_at)
					VALUES($1,$2,$3,$4,'done',$5,$5)`, rID, act.ID, studentID, term.ID, closedAt); err != nil {
					return err
				}
				if _, err := a.approveRecordImmediate(ctx, tx, term, act, rID, studentID, 0, start, end, "leader", minutes, "带队时长", actorID, actorName, nil, closedAt, requestID); err != nil {
					return err
				}
				dirtyStudents = append(dirtyStudents, studentID)
			}
		}
	}
	dirty := make(map[string]*creditRow, len(dirtyStudents))
	for _, id := range dirtyStudents {
		dirty[id] = locked[id]
	}
	return recomputeStudents(ctx, tx, term, dirty, closedAt)
}

func loadCloseRows(ctx context.Context, tx pgx.Tx, ids []string) ([]*closeRecRow, error) {
	rows, err := tx.Query(ctx, `SELECT r.id,r.student_id,r.completion,r.completion_note,tin.server_at,tout.server_at
		FROM records r
		LEFT JOIN attendance_events tin ON tin.record_id=r.id AND tin.kind='in'
		LEFT JOIN attendance_events tout ON tout.record_id=r.id AND tout.kind='out'
		WHERE r.id = ANY($1) ORDER BY r.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*closeRecRow
	for rows.Next() {
		r := &closeRecRow{}
		var tin, tout pgtype.Timestamptz
		if err := rows.Scan(&r.id, &r.studentID, &r.completion, &r.completionNote, &tin, &tout); err != nil {
			return nil, err
		}
		r.inAt, r.outAt = tsPtr(tin), tsPtr(tout)
		out = append(out, r)
	}
	return out, rows.Err()
}

type effectiveInterval struct {
	recordID   string
	start, end time.Time
}

// loadEffectiveIntervals 返回学生在学期内其他记录的当前有效（已通过）区间。
func loadEffectiveIntervals(ctx context.Context, q DBTX, termID, studentID, excludeRecordID string) ([]effectiveInterval, error) {
	rows, err := q.Query(ctx, `SELECT r.id,d.start_at,d.end_at FROM records r JOIN decisions d ON d.id=r.current_decision_id
		WHERE r.student_id=$1 AND r.term_id=$2 AND r.id <> $3 AND d.action='approve' AND d.start_at IS NOT NULL AND d.end_at IS NOT NULL`, studentID, termID, excludeRecordID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []effectiveInterval
	for rows.Next() {
		var e effectiveInterval
		var s, en pgtype.Timestamptz
		if err := rows.Scan(&e.recordID, &s, &en); err != nil {
			return nil, err
		}
		if s.Valid && en.Valid {
			e.start, e.end = s.Time, en.Time
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// creditRow 是 students_term 的一行（用于乐观锁与学分状态机）。
type creditRow struct {
	TermID     string
	StudentID  string
	Minutes    int
	State      string
	Hundredths int
	Basis      []string
	Reason     string
	Actor      string
	Revision   int
	Version    int
}

const creditCols = `term_id,student_id,minutes_total,credit_state,credit_hundredths,basis_decision_ids,credit_reason,credit_actor,revision,version`

func scanCreditRow(row interface{ Scan(...any) error }) (*creditRow, error) {
	var c creditRow
	var basis []byte
	err := row.Scan(&c.TermID, &c.StudentID, &c.Minutes, &c.State, &c.Hundredths, &basis, &c.Reason, &c.Actor, &c.Revision, &c.Version)
	if err != nil {
		return nil, err
	}
	c.Basis = jsonStringArray(basis)
	return &c, nil
}

// lockStudentTerms 按 student_id 升序锁定学期行（固定加锁顺序，避免并发死锁）。
func lockStudentTerms(ctx context.Context, tx pgx.Tx, termID string, studentIDs []string) (map[string]*creditRow, error) {
	uniq := uniqueSorted(studentIDs)
	if len(uniq) == 0 {
		return map[string]*creditRow{}, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO students_term(term_id,student_id) SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING`, termID, uniq); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+creditCols+` FROM students_term WHERE term_id=$1 AND student_id = ANY($2) ORDER BY student_id FOR UPDATE`, termID, uniq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*creditRow{}
	for rows.Next() {
		c, err := scanCreditRow(rows)
		if err != nil {
			return nil, err
		}
		out[c.StudentID] = c
	}
	return out, rows.Err()
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func isSubset(sub, super []string) bool {
	set := make(map[string]bool, len(super))
	for _, s := range super {
		set[s] = true
	}
	for _, s := range sub {
		if !set[s] {
			return false
		}
	}
	return true
}

// recomputeCreditLocked 在已锁定学期行的前提下重算有效分钟与学分状态机（不自动授分）。
func recomputeCreditLocked(ctx context.Context, tx pgx.Tx, term *Term, c *creditRow, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT r.id, COALESCE(r.current_decision_id,''), COALESCE(d.action,''), COALESCE(d.minutes,0)
		FROM records r LEFT JOIN decisions d ON d.id=r.current_decision_id
		WHERE r.student_id=$1 AND r.term_id=$2`, c.StudentID, term.ID)
	if err != nil {
		return err
	}
	minutes := 0
	var eff []string
	for rows.Next() {
		var rid, did, action string
		var m int
		if err := rows.Scan(&rid, &did, &action, &m); err != nil {
			rows.Close()
			return err
		}
		if did != "" && action == "approve" {
			minutes += m
			eff = append(eff, did)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	state, hundredths, basis, reason, actor := c.State, c.Hundredths, c.Basis, c.Reason, c.Actor
	switch c.State {
	case "granted":
		if len(c.Basis) > 0 && !isSubset(c.Basis, eff) {
			state = "pending"
			hundredths = 0
			reason = "所依据的记录已发生更正或变更，学分待复核"
			actor = "system"
		}
	case "below":
		if minutes >= term.TargetMinutes {
			state = "eligible"
		}
	case "eligible":
		if minutes < term.TargetMinutes {
			state = "below"
		}
	}
	changed := minutes != c.Minutes || state != c.State || hundredths != c.Hundredths || !sameStrings(basis, c.Basis)
	c.Minutes, c.State, c.Hundredths, c.Basis, c.Reason, c.Actor = minutes, state, hundredths, basis, reason, actor
	if !changed {
		return nil
	}
	c.Version++
	_, err = tx.Exec(ctx, `UPDATE students_term SET minutes_total=$3, credit_state=$4, credit_hundredths=$5, basis_decision_ids=$6::jsonb, credit_reason=$7, credit_actor=$8, version=$9, updated_at=$10
		WHERE term_id=$1 AND student_id=$2`, c.TermID, c.StudentID, c.Minutes, c.State, c.Hundredths, mustJSON(c.Basis), c.Reason, c.Actor, c.Version, now)
	return err
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// recomputeStudents 依次重算若干学生的学分行（调用前须已按固定顺序锁定）。
func recomputeStudents(ctx context.Context, tx pgx.Tx, term *Term, locked map[string]*creditRow, now time.Time) error {
	ids := make([]string, 0, len(locked))
	for id := range locked {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := recomputeCreditLocked(ctx, tx, term, locked[id], now); err != nil {
			return err
		}
	}
	return nil
}

// creditJSON 输出学分行摘要。
func creditJSON(c *creditRow) map[string]any {
	basis := c.Basis
	if basis == nil {
		basis = []string{}
	}
	return map[string]any{
		"student_id":         c.StudentID,
		"minutes":            c.Minutes,
		"credit":             c.State,
		"credit_hundredths":  c.Hundredths,
		"basis_decision_ids": basis,
		"reason":             c.Reason,
		"revision":           c.Revision,
		"version":            c.Version,
	}
}

func decodeBasis(raw []byte) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = []string{}
	}
	return out
}
