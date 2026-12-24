package app

import (
	"slices"
	"strings"
)

func (u *User) canPublish() bool { return u.Role == RoleAdmin || u.Role == RoleHost }
func (u *User) canAudit() bool   { return u.Role == RoleAdmin || u.Role == RoleAudit }
func (u *User) manages(ownerID, collegeID string) bool {
	return u.CollegeID == collegeID && (u.Role == RoleAdmin || (u.Role == RoleHost && u.ID == ownerID))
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
		(u.Role == RoleStudent && act.isLeader(u.ID) && u.CollegeID == act.CollegeID))
}

func (a *App) assignLeader(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可指派带队人")
	}
	var in struct {
		Account  *string   `json:"account"` // 兼容旧版单人指派
		Accounts *[]string `json:"accounts"`
		Version  int       `json:"version"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if (in.Account == nil) == (in.Accounts == nil) {
		return nil, errValidation("accounts", "请选择带队人")
	}
	accounts := []string{}
	if in.Account != nil {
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
	students, err := resolveTeam(w, term.ID, accounts)
	if err != nil {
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
	if act.Version != in.Version {
		return nil, errConflict("STALE_VERSION", "活动已变更，请刷新后重试", nil)
	}
	if act.Status != "published" && act.Status != "in" && act.Status != "out" {
		return nil, errConflict("INVALID_STATE", "仅可为已发布、未结束的活动安排带队", nil)
	}
	if in.Account != nil && len(act.Leaders) > 1 {
		return nil, errConflict("MULTIPLE_LEADERS", "请用新版管理端调整多人名单", nil)
	}
	before := []string{}
	removed := false
	for _, leader := range act.Leaders {
		before = append(before, leader.ID)
		if _, found := slices.BinarySearch(students, leader.ID); !found {
			removed = true
		}
	}
	if slices.Equal(uniqueSorted(before), students) {
		return map[string]any{"ok": true}, nil
	}
	if err = replaceTeam(w, act, students); err != nil {
		return nil, err
	}
	if _, err = w.tx.Exec(w.ctx(), `UPDATE activities SET updated_at=$2,version=version+1 WHERE id=$1`, id, w.now); err != nil {
		return nil, err
	}
	if removed {
		if err = a.stopCodes(w.ctx(), w.tx, id, w.now); err != nil {
			return nil, err
		}
	}
	w.audit("activity_leader", "activity", id, map[string]any{"from": before, "to": students})
	return map[string]any{"ok": true}, nil
}

func resolveTeam(w *writeCtx, termID string, accounts []string) ([]string, error) {
	var err error
	accounts = uniqueSorted(accounts)
	students := []string{}
	if len(accounts) > 0 {
		err = w.tx.QueryRow(w.ctx(), `SELECT ARRAY(SELECT id FROM users WHERE account=ANY($1) AND role='student' AND college_id=$2)`, accounts, w.user.CollegeID).Scan(&students)
		if err != nil {
			return nil, err
		}
		if len(students) != len(accounts) {
			return nil, errValidation("accounts", "请选择本院学生")
		}
		students = uniqueSorted(students)
		// 与报名共用学生学期锁，按学号排序后再锁活动。
		if _, err = lockStudentTerms(w.ctx(), w.tx, termID, students); err != nil {
			return nil, err
		}
	}

	return students, nil
}

func replaceTeam(w *writeCtx, act *ActivityRow, students []string) error {
	var err error
	id := act.ID
	if len(students) > 0 && act.Status != "draft" {
		var conflict string
		err = w.tx.QueryRow(w.ctx(), `SELECT COALESCE((SELECT COALESCE(NULLIF(u.name,''),u.account) FROM users u WHERE u.id=ANY($1) AND EXISTS(
    SELECT 1 FROM activities a WHERE a.status IN ('published','in','out') AND a.start_at < $3 AND $2 < a.end_at
    AND ((a.id<>$4 AND EXISTS (SELECT 1 FROM activity_leaders al WHERE al.activity_id=a.id AND al.student_id=u.id))
      OR EXISTS (SELECT 1 FROM enrollments e WHERE e.activity_id=a.id AND e.student_id=u.id AND (e.state='active' OR (e.state='pending' AND a.id=$4))))
    ) ORDER BY u.id LIMIT 1),'')`, students, act.StartAt, act.EndAt, id).Scan(&conflict)
		if err != nil {
			return err
		}
		if conflict != "" {
			return errConflict("TIME_CONFLICT", conflict+"已申请本场或同期有其他安排", nil)
		}
	}
	if _, err = w.tx.Exec(w.ctx(), `DELETE FROM activity_leaders WHERE activity_id=$1 AND NOT(student_id=ANY($2))`, id, students); err != nil {
		return err
	}
	if _, err = w.tx.Exec(w.ctx(), `INSERT INTO activity_leaders(activity_id,student_id) SELECT $1,unnest($2::text[]) ON CONFLICT DO NOTHING`, id, students); err != nil {
		return err
	}

	return nil
}

// 草稿不占用带队时段。直接发布和从草稿发布都重新校验整份名单。
func saveActivityTeam(w *writeCtx, id string, accounts *[]string) error {
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return err
	}
	var list []string
	if accounts != nil {
		list = *accounts
	} else {
		for _, leader := range act.Leaders {
			list = append(list, leader.Account)
		}
	}
	for _, v := range list {
		if strings.TrimSpace(v) == "" {
			return errValidation("leader_accounts", "请选择本院学生")
		}
	}
	students, err := resolveTeam(w, act.TermID, list)
	if err != nil {
		return err
	}
	return replaceTeam(w, act, students)
}
