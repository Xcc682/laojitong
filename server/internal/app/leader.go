package app

import (
	"context"
	"sort"
	"strings"
	"time"
)

const schoolOrg = "ORG-PTU"

func (u *User) schoolAdmin() bool {
	return u.Role == RoleAdmin && u.CollegeID == schoolOrg
}
func (u *User) managesCollege(id string) bool {
	return u.schoolAdmin() || u.CollegeID == id
}
func (u *User) canPublish() bool { return u.Role == RoleAdmin || u.Role == RoleHost }
func (u *User) canAudit() bool   { return u.Role == RoleAdmin || u.Role == RoleAudit }
func (u *User) manages(ownerID, collegeID string) bool {
	return u.managesCollege(collegeID) && (u.Role == RoleAdmin || (u.Role == RoleHost && u.ID == ownerID))
}

type ActivityLeader struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Account string `json:"account"`
}

func (act *ActivityRow) isLeader(id string) bool {
	for _, leader := range act.Leaders {
		if leader.ID == id {
			return true
		}
	}
	return false
}

// 学生只获得本场现场权限，不改变身份，不开放他人记录。
func (act *ActivityRow) canRunField(u *User) bool {
	return act != nil && (u.manages(act.OwnerID, act.CollegeID) ||
		(u.Role == RoleStudent && act.isLeader(u.ID)))
}

// canReviewCases 判断是否可作为本场带队学生核实补签与更正申请（跨院学生参与场次同样允许）。
func (act *ActivityRow) canReviewCases(u *User) bool {
	return act != nil && u != nil && u.Role == RoleStudent && act.isLeader(u.ID)
}

func leaderAccountsOf(act *ActivityRow) []string {
	out := make([]string, 0, len(act.Leaders))
	for _, l := range act.Leaders {
		out = append(out, l.Account)
	}
	return out
}

func leaderIDsOf(act *ActivityRow) []string {
	out := make([]string, 0, len(act.Leaders))
	for _, l := range act.Leaders {
		out = append(out, l.ID)
	}
	return uniqueSorted(out)
}

// teamMember 是已通过身份校验的带队学生。
type teamMember struct {
	ID      string
	Name    string
	Account string
}

func memberIDs(members []teamMember) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, m.ID)
	}
	return uniqueSorted(out)
}

func memberLabel(m teamMember) string {
	if m.Name == "" {
		return m.Account
	}
	return m.Name + "（" + m.Account + "）"
}

// teamDiff 返回新增、移除的学生 ID（均按升序）及是否发生变化。
func teamDiff(before, after []string) (added, removed []string, changed bool) {
	added, removed = []string{}, []string{}
	beforeSet := make(map[string]bool, len(before))
	for _, id := range before {
		beforeSet[id] = true
	}
	afterSet := make(map[string]bool, len(after))
	for _, id := range after {
		afterSet[id] = true
	}
	for _, id := range uniqueSorted(after) {
		if !beforeSet[id] {
			added = append(added, id)
		}
	}
	for _, id := range uniqueSorted(before) {
		if !afterSet[id] {
			removed = append(removed, id)
		}
	}
	return added, removed, len(added) > 0 || len(removed) > 0
}

// resolveTeam 仅做带队人身份校验并去重（不查时段冲突、不获取事务锁）。
// 与管理员名册保持一致，全校管理员可选全校学生，院级管理员按名册范围选人；任一账号无效则整批失败。
func resolveTeam(w *writeCtx, accounts []string, field string) ([]teamMember, error) {
	cleaned := make([]string, 0, len(accounts))
	for _, raw := range accounts {
		acct := strings.TrimSpace(raw)
		if acct == "" {
			return nil, errValidation(field, "学生账号不能为空")
		}
		cleaned = append(cleaned, acct)
	}
	cleaned = uniqueSorted(cleaned)
	if len(cleaned) == 0 {
		return []teamMember{}, nil
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	extra, err := delegatedColleges(w.ctx(), w.tx, w.user, term)
	if err != nil {
		return nil, err
	}
	rows, err := w.tx.Query(w.ctx(), `SELECT id,COALESCE(NULLIF(name,''),account),account FROM enabled_users
 WHERE account=ANY($1) AND role='student' AND ($4 OR college_id=$2 OR (NOT is_demo AND college_id=ANY($3)))`, cleaned, w.user.CollegeID, extra, w.user.schoolAdmin())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make(map[string]teamMember, len(cleaned))
	for rows.Next() {
		var m teamMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Account); err != nil {
			return nil, err
		}
		found[m.Account] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	missing := []string{}
	for _, acct := range cleaned {
		if _, ok := found[acct]; !ok {
			missing = append(missing, acct)
		}
	}
	if len(missing) > 0 {
		// 补充无效账号的具体原因（不存在 / 非学生 / 非本院），整批拒绝且不落任何名单。
		type badUser struct{ Name, Role string }
		bad := map[string]badUser{}
		brows, berr := w.tx.Query(w.ctx(), `SELECT account,name,role FROM enabled_users WHERE account=ANY($1)`, missing)
		if berr != nil {
			return nil, berr
		}
		for brows.Next() {
			var acct string
			var u badUser
			if err := brows.Scan(&acct, &u.Name, &u.Role); err != nil {
				brows.Close()
				return nil, err
			}
			bad[acct] = u
		}
		brows.Close()
		if berr = brows.Err(); berr != nil {
			return nil, berr
		}
		details := make([]string, 0, len(missing))
		for _, acct := range missing {
			u, ok := bad[acct]
			switch {
			case !ok:
				details = append(details, acct+"（账号不存在）")
			case u.Role != RoleStudent:
				details = append(details, acct+"（"+u.Name+"，非学生）")
			default:
				details = append(details, acct+"（"+u.Name+"，不在管理范围内）")
			}
		}
		return nil, errValidation(field, "以下账号不能指派为带队人：%s", strings.Join(details, "、"))
	}
	out := make([]teamMember, 0, len(cleaned))
	for _, acct := range cleaned {
		out = append(out, found[acct])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// lockTeamStudents 按 student_id 升序锁 students_term 行，固定先于活动行加锁。
func lockTeamStudents(w *writeCtx, termID string, studentIDs []string) error {
	if len(studentIDs) == 0 {
		return nil
	}
	_, err := lockStudentTerms(w.ctx(), w.tx, termID, studentIDs)
	return err
}

func teamConflictExtra(m teamMember, activityID, activityTitle, kind, field string) map[string]any {
	return map[string]any{
		"field": field,
		"conflict": map[string]any{
			"student_id":     m.ID,
			"student_name":   m.Name,
			"account":        m.Account,
			"activity_id":    activityID,
			"activity_title": activityTitle,
			"type":           kind,
		},
	}
}

// checkTeamConflicts 校验最终带队名单的时段与身份冲突：
//  1. 本人本场待审或已通过报名（同一学生不能既是参与者又是带队人）；
//  2. 同期已带队其他已发布/进行中活动；
//  3. 同期已通过报名其他已发布/进行中活动。
//
// actTitle 为当前活动的名称，用于同一活动内报名冲突时填充 conflict.activity_title。
// 相邻时段（首尾相接）不冲突；其他活动的待审申请不预占名额、不构成冲突。
func checkTeamConflicts(w *writeCtx, actID, actTitle string, startAt, endAt time.Time, members []teamMember, field string) error {
	for _, m := range members {
		var state string
		err := w.tx.QueryRow(w.ctx(), `SELECT state FROM enrollments WHERE activity_id=$1 AND student_id=$2`, actID, m.ID).Scan(&state)
		if err != nil && !isNoRows(err) {
			return err
		}
		if state == "pending" || state == "active" {
			kind, label := "enrollment_pending", "已提交本场报名申请，正在等待审核"
			if state == "active" {
				kind, label = "enrollment_active", "已通过本场报名"
			}
			return errConflict("TIME_CONFLICT", "时间冲突：学生「"+memberLabel(m)+"」"+label+"，不能同时担任本场带队人", teamConflictExtra(m, actID, actTitle, kind, field))
		}
		var aid, title string
		err = w.tx.QueryRow(w.ctx(), `SELECT a.id,a.title FROM activity_leaders al JOIN activities a ON a.id=al.activity_id
			WHERE al.student_id=$1 AND a.id<>$2 AND a.status IN ('published','in','out') AND a.start_at < $4 AND $3 < a.end_at
			ORDER BY a.start_at, a.id LIMIT 1`, m.ID, actID, startAt, endAt).Scan(&aid, &title)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			return errConflict("TIME_CONFLICT", "时间冲突：学生「"+memberLabel(m)+"」同期已带队活动「"+title+"」，不能重复指派", teamConflictExtra(m, aid, title, "leader", field))
		}
		err = w.tx.QueryRow(w.ctx(), `SELECT a.id,a.title FROM enrollments e JOIN activities a ON a.id=e.activity_id
			WHERE e.student_id=$1 AND e.state='active' AND a.id<>$2 AND a.status IN ('published','in','out') AND a.start_at < $4 AND $3 < a.end_at
			ORDER BY a.start_at, a.id LIMIT 1`, m.ID, actID, startAt, endAt).Scan(&aid, &title)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			return errConflict("TIME_CONFLICT", "时间冲突：学生「"+memberLabel(m)+"」同期已报名活动「"+title+"」，不能指派为带队人", teamConflictExtra(m, aid, title, "enrollment", field))
		}
	}
	return nil
}

// pendingEnrollmentCount 返回活动当前待审核的报名申请数量。
func pendingEnrollmentCount(ctx context.Context, q DBTX, activityID string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, activityID).Scan(&n)
	return n, err
}

// ensureTeamNotEmptyWithPending 阻止在仍有待审申请时把带队人清空为 0；
// 替换为其他至少 1 名带队人不受此限制，且替换在单事务内原子生效。
func ensureTeamNotEmptyWithPending(w *writeCtx, activityID string) error {
	pending, err := pendingEnrollmentCount(w.ctx(), w.tx, activityID)
	if err != nil {
		return err
	}
	if pending > 0 {
		return errConflict("LEADER_REQUIRED", "本场仍有 "+itoa(pending)+" 份待审报名申请，不能移除全部带队人；请改派给其他带队人或待审核完成后再撤回", map[string]any{"pending_count": pending, "field": "accounts"})
	}
	return nil
}

func writeTeam(w *writeCtx, id string, students []string) error {
	if _, err := w.tx.Exec(w.ctx(), `DELETE FROM activity_leaders WHERE activity_id=$1 AND NOT(student_id=ANY($2))`, id, students); err != nil {
		return err
	}
	if len(students) > 0 {
		if _, err := w.tx.Exec(w.ctx(), `INSERT INTO activity_leaders(activity_id,student_id) SELECT $1,unnest($2::text[]) ON CONFLICT DO NOTHING`, id, students); err != nil {
			return err
		}
	}
	return nil
}

// assignLeader：PUT /activities/:id/leader，accounts 为完整带队集合，旧版单 account 请求仍兼容。
func (a *App) assignLeader(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可指派带队人")
	}
	var in struct {
		Account  *string   `json:"account"` // 兼容旧版单人指派
		Accounts *[]string `json:"accounts"`
		Version  *int      `json:"version"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if (in.Account == nil) == (in.Accounts == nil) {
		return nil, errValidation("accounts", "请选择带队人")
	}
	if in.Version == nil {
		return nil, errValidation("version", "缺少版本号 version")
	}
	legacySingle := in.Account != nil
	accounts := []string{}
	if legacySingle {
		if acct := strings.TrimSpace(*in.Account); acct != "" {
			accounts = append(accounts, acct)
		}
	} else {
		for _, v := range *in.Accounts {
			acct := strings.TrimSpace(v)
			if acct == "" {
				return nil, errValidation("accounts", "学生账号不能为空")
			}
			accounts = append(accounts, acct)
		}
	}
	accounts = uniqueSorted(accounts)
	id := w.c.Param("id")
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	// 只读预读：版本/权限先失败时无需占用学生学期锁。
	pre, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if pre == nil || !w.user.manages(pre.OwnerID, pre.CollegeID) || pre.TermID != term.ID {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if *in.Version != pre.Version {
		return nil, errConflict("STALE_VERSION", "活动已变更，请刷新后重试", map[string]any{"current_version": pre.Version})
	}
	if pre.Status != "published" && pre.Status != "in" && pre.Status != "out" {
		return nil, errConflict("INVALID_STATE", "仅可为已发布、未结束的活动安排带队", nil)
	}
	if legacySingle && len(pre.Leaders) > 1 {
		return nil, errConflict("MULTIPLE_LEADERS", "请用新版管理端调整多人名单", nil)
	}
	// 固定锁顺序：按 student_id 升序锁 students_term → 锁 activities 行 → 写名单。
	members, err := resolveTeam(w, accounts, "accounts")
	if err != nil {
		return nil, err
	}
	students := memberIDs(members)
	if err = lockTeamStudents(w, term.ID, students); err != nil {
		return nil, err
	}
	if _, err = w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || !w.user.manages(act.OwnerID, act.CollegeID) || act.TermID != term.ID {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if *in.Version != act.Version {
		return nil, errConflict("STALE_VERSION", "活动已变更，请刷新后重试", map[string]any{"current_version": act.Version})
	}
	if act.Status != "published" && act.Status != "in" && act.Status != "out" {
		return nil, errConflict("INVALID_STATE", "仅可为已发布、未结束的活动安排带队", nil)
	}
	if legacySingle && len(act.Leaders) > 1 {
		return nil, errConflict("MULTIPLE_LEADERS", "请用新版管理端调整多人名单", nil)
	}
	before := leaderIDsOf(act)
	if strings.Join(before, ",") == strings.Join(students, ",") {
		return map[string]any{"ok": true, "id": id, "version": act.Version}, nil
	}
	if len(students) == 0 && len(before) > 0 {
		if err := ensureTeamNotEmptyWithPending(w, id); err != nil {
			return nil, err
		}
	}
	if len(members) > 0 && act.StartAt != nil && act.EndAt != nil {
		if err := checkTeamConflicts(w, id, act.Title, *act.StartAt, *act.EndAt, members, "accounts"); err != nil {
			return nil, err
		}
	}
	if err = writeTeam(w, id, students); err != nil {
		return nil, err
	}
	if _, err = w.tx.Exec(w.ctx(), `UPDATE activities SET updated_at=$2,version=version+1 WHERE id=$1`, id, w.now); err != nil {
		return nil, err
	}
	added, removedIDs, _ := teamDiff(before, students)
	if len(removedIDs) > 0 {
		// 撤权立即生效：作废旧现场码/旧二维码轮次，并清理 Redis 当前轮次。
		if err = a.stopCodes(w.ctx(), w.tx, id, w.now); err != nil {
			return nil, err
		}
	}
	w.audit("activity_leader", "activity", id, map[string]any{
		"from": before, "to": students, "added": added, "removed": removedIDs, "legacy_account": legacySingle,
	})
	return map[string]any{"ok": true, "id": id, "version": act.Version + 1}, nil
}
