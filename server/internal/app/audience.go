package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// AudienceTarget 描述活动发布对象中的单个目标（学院 / 专业 / 班级）。
type AudienceTarget struct {
	CollegeID string `json:"college_id,omitempty"`
	Major     string `json:"major,omitempty"`
	ClassID   string `json:"class_id,omitempty"`
	Label     string `json:"label,omitempty"`
}

var validAudienceScopes = map[string]bool{
	"all":     true,
	"college": true,
	"major":   true,
	"class":   true,
}

func normalizeAudience(scope string, targets []AudienceTarget) (string, []AudienceTarget, *APIError) {
	sc := strings.TrimSpace(scope)
	if sc == "" {
		sc = "all"
	}
	if !validAudienceScopes[sc] {
		return "", nil, errValidation("audience_scope", "发布对象范围无效（all/college/major/class）")
	}
	if sc == "all" {
		return "all", []AudienceTarget{}, nil
	}
	out := make([]AudienceTarget, 0, len(targets))
	seen := map[string]bool{}
	for _, t := range targets {
		t.CollegeID = strings.TrimSpace(t.CollegeID)
		t.Major = normalizeMajor(t.Major)
		t.ClassID = strings.TrimSpace(t.ClassID)
		t.Label = strings.TrimSpace(t.Label)
		var key string
		switch sc {
		case "college":
			if t.CollegeID == "" {
				continue
			}
			key = "col:" + t.CollegeID
		case "major":
			if t.Major == "" {
				continue
			}
			key = "maj:" + t.CollegeID + ":" + t.Major
		case "class":
			if t.ClassID == "" {
				continue
			}
			key = "cls:" + t.ClassID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return sc, out, nil
}

func formatAudienceSummary(scope string, targets []AudienceTarget) string {
	if scope == "" || scope == "all" || len(targets) == 0 {
		return "全校"
	}
	first := targets[0].Label
	if scope == "class" {
		first = classLabel(first)
	}
	if first == "" {
		switch scope {
		case "college":
			first = targets[0].CollegeID
		case "major":
			first = targets[0].Major
		case "class":
			first = targets[0].ClassID
		}
	}
	if len(targets) == 1 {
		return first
	}
	unit := map[string]string{"college": "个学院", "major": "个专业", "class": "个班级"}[scope]
	return fmt.Sprintf("%s 等 %d %s", first, len(targets), unit)
}

func canonicalMajorSQL(userAlias, classAlias string) string {
	return fmt.Sprintf(`CASE WHEN COALESCE(%s.major,'') <> '' THEN regexp_replace(regexp_replace(%s.major, '[[:space:]　]+', '', 'g'), '专业$', '') ELSE regexp_replace(regexp_replace(COALESCE(%s.name,''), '^\d{2,4}级?', ''), '\d+班$', '') END`, userAlias, userAlias, classAlias)
}

type studentAudienceInfo struct {
	CollegeID string
	ClassID   string
	MajorKey  string
}

func loadStudentAudienceInfo(ctx context.Context, q DBTX, studentID string) (studentAudienceInfo, error) {
	var info studentAudienceInfo
	err := q.QueryRow(ctx, `
		SELECT COALESCE(u.college_id,''), COALESCE(u.class_id,''), `+canonicalMajorSQL("u", "c")+`
		FROM users u
		LEFT JOIN classes c ON c.id = u.class_id
		WHERE u.id = $1`, studentID).Scan(&info.CollegeID, &info.ClassID, &info.MajorKey)
	if isNoRows(err) {
		return info, nil
	}
	return info, err
}

func matchesAudience(info studentAudienceInfo, act *ActivityRow) bool {
	if act == nil || act.AudienceScope == "" || act.AudienceScope == "all" {
		return true
	}
	if len(act.AudienceTargets) == 0 {
		return false
	}
	for _, t := range act.AudienceTargets {
		switch act.AudienceScope {
		case "college":
			if t.CollegeID != "" && info.CollegeID == t.CollegeID {
				return true
			}
		case "major":
			if t.Major != "" && info.MajorKey == normalizeMajor(t.Major) && (t.CollegeID == "" || info.CollegeID == t.CollegeID) {
				return true
			}
		case "class":
			if t.ClassID != "" && info.ClassID == t.ClassID {
				return true
			}
		}
	}
	return false
}

// audienceOptions：GET /api/v1/audience/options
// 返回按学院 → 专业 → 班级组织的树形结构及每节点学生人数，供发布活动定向选择。
func (r *readCtx) audienceOptions() (any, error) {
	if !r.user.canPublish() {
		return nil, errForbidden("仅管理员可查看发布对象选项")
	}
	ctx := r.ctx()
	rows, err := r.tx.Query(ctx, `
		SELECT
			col.id, col.name,
			COALESCE(c.id, ''), COALESCE(c.name, ''),
			`+canonicalMajorSQL("u", "c")+` AS major_key,
			COUNT(u.id) AS stu_cnt
		FROM colleges col
		LEFT JOIN enabled_users u ON u.college_id = col.id AND u.role = 'student'
		LEFT JOIN classes c ON c.id = u.class_id
		WHERE col.id<>'ORG-PTU'
  GROUP BY col.id, col.name, c.id, c.name, major_key
		ORDER BY col.id, major_key, c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type clsNode struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		CollegeID    string `json:"college_id"`
		Major        string `json:"major"`
		StudentCount int    `json:"student_count"`
	}
	type majNode struct {
		Major        string     `json:"major"`
		CollegeID    string     `json:"college_id"`
		CollegeName  string     `json:"college_name"`
		StudentCount int        `json:"student_count"`
		Classes      []*clsNode `json:"classes"`
		clsMap       map[string]*clsNode
	}
	type colNode struct {
		ID           string     `json:"id"`
		Name         string     `json:"name"`
		StudentCount int        `json:"student_count"`
		Majors       []*majNode `json:"majors"`
		majMap       map[string]*majNode
	}

	colOrder := make([]*colNode, 0, 12)
	colMap := map[string]*colNode{}
	for rows.Next() {
		var colID, colName, clsID, clsName, majKey string
		var cnt int
		if err := rows.Scan(&colID, &colName, &clsID, &clsName, &majKey, &cnt); err != nil {
			return nil, err
		}
		cn := colMap[colID]
		if cn == nil {
			cn = &colNode{ID: colID, Name: colName, Majors: []*majNode{}, majMap: map[string]*majNode{}}
			colMap[colID] = cn
			colOrder = append(colOrder, cn)
		}
		cn.StudentCount += cnt
		if cnt == 0 || majKey == "" {
			continue
		}
		mn := cn.majMap[majKey]
		if mn == nil {
			mn = &majNode{Major: majKey, CollegeID: colID, CollegeName: colName, Classes: []*clsNode{}, clsMap: map[string]*clsNode{}}
			cn.majMap[majKey] = mn
			cn.Majors = append(cn.Majors, mn)
		}
		mn.StudentCount += cnt
		if clsID != "" {
			cln := mn.clsMap[clsID]
			if cln == nil {
				cln = &clsNode{ID: clsID, Name: classLabel(clsName), CollegeID: colID, Major: majKey}
				mn.clsMap[clsID] = cln
				mn.Classes = append(mn.Classes, cln)
			}
			cln.StudentCount += cnt
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":       true,
		"colleges": colOrder,
	}, nil
}

// cleanAccountList 去重并清洗输入的学号/账号数组。
func cleanAccountList(raw []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		s := strings.TrimSpace(x)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

type importResult struct {
	Added               []string            `json:"added"`
	UpgradedFromPending []string            `json:"upgraded_from_pending"`
	AlreadyActive       []string            `json:"already_active"`
	IsLeader            []string            `json:"is_leader"`
	NotFound            []string            `json:"not_found"`
	TimeConflict        []map[string]string `json:"time_conflict"`
	Count               int                 `json:"count"`
	Capacity            int                 `json:"capacity"`
	Remaining           int                 `json:"remaining"`
}

func (act *ActivityRow) canImport(now time.Time) bool {
	// 签退阶段新加入的学生已无法补做签到。
	return (act.Status == "published" || act.Status == "in") && act.EndAt != nil && now.Before(*act.EndAt)
}

type stuHit struct {
	id, account, studentNo, name string
	demo                         bool
	college                      string
}
type importPlan struct {
	preview  bool
	accounts []string
	byKey    map[string]stuHit
}

// 在获取活动行锁之前，一次锁住带队和参与学生。写入只使用已解析并锁定的名单。
func prepareImport(w *writeCtx, termID string, leaders, raw []string) (*importPlan, error) {
	ctx := w.ctx()
	accounts := cleanAccountList(raw)
	ids := append([]string{}, leaders...)
	if len(accounts) == 0 {
		return nil, lockTeamStudents(w, termID, ids)
	}
	rows, err := w.tx.Query(ctx, `
		SELECT id, account, COALESCE(student_no,''), name, is_demo, college_id
		FROM enabled_users
		WHERE role='student' AND (account = ANY($1) OR (student_no <> '' AND student_no = ANY($1)))`, accounts)
	if err != nil {
		return nil, err
	}

	byKey := map[string]stuHit{}

	for rows.Next() {
		var h stuHit
		if err := rows.Scan(&h.id, &h.account, &h.studentNo, &h.name, &h.demo, &h.college); err != nil {
			rows.Close()
			return nil, err
		}
		byKey[h.account] = h
		if h.studentNo != "" {
			byKey[h.studentNo] = h
		}
		ids = append(ids, h.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := lockTeamStudents(w, termID, ids); err != nil {
		return nil, err
	}
	return &importPlan{accounts: accounts, byKey: byKey}, nil
}
func saveDraftAccounts(w *writeCtx, id string, raw []string) error {
	_, err := w.tx.Exec(w.ctx(), `UPDATE activities SET draft_accounts=$2 WHERE id=$1`, id, cleanAccountList(raw))
	return err
}
func (a *App) importParticipantsTx(w *writeCtx, act *ActivityRow, plan *importPlan) (*importResult, error) {
	ctx := w.ctx()
	accounts, byKey := plan.accounts, plan.byKey
	res := &importResult{
		Added:               []string{},
		UpgradedFromPending: []string{},
		AlreadyActive:       []string{},
		IsLeader:            []string{},
		NotFound:            []string{},
		TimeConflict:        []map[string]string{},
		Capacity:            act.Capacity,
	}
	// 统计当前已占用名额（active）
	curCount, err := activeEnrollmentCount(ctx, w.tx, act.ID)
	if err != nil {
		return nil, err
	}

	type candidate struct {
		h            stuHit
		label        string
		existingID   string
		existingStat string
	}
	toAdd := make([]candidate, 0, len(accounts))
	seenUID := map[string]bool{}
	for _, raw := range accounts {
		h, ok := byKey[raw]
		if !ok || (h.demo && act.CollegeID != schoolOrg && h.college != act.CollegeID) {
			res.NotFound = append(res.NotFound, raw)
			continue
		}
		if seenUID[h.id] {
			continue
		}
		seenUID[h.id] = true
		label := fmt.Sprintf("%s(%s)", h.name, raw)
		if act.isLeader(h.id) {
			res.IsLeader = append(res.IsLeader, label)
			continue
		}
		// 查已有报名状态
		var eid, estat string
		qerr := w.tx.QueryRow(ctx, `SELECT id, state FROM enrollments WHERE activity_id=$1 AND student_id=$2 FOR UPDATE`, act.ID, h.id).Scan(&eid, &estat)
		if qerr != nil && !isNoRows(qerr) {
			return nil, qerr
		}
		if qerr == nil && estat == "active" {
			res.AlreadyActive = append(res.AlreadyActive, label)
			continue
		}
		// 活动已有起止时间时检查是否与其他活动时间冲突
		if act.StartAt != nil && act.EndAt != nil {
			var conflictTitle string
			cerr := w.tx.QueryRow(ctx, `
				SELECT a2.title FROM activities a2
 WHERE a2.id<>$2 AND a2.status IN ('published','in','out')
 AND a2.start_at < $4 AND $3 < a2.end_at
 AND (EXISTS(SELECT 1 FROM enrollments e WHERE e.activity_id=a2.id AND e.student_id=$1 AND e.state='active')
 OR EXISTS(SELECT 1 FROM activity_leaders al WHERE al.activity_id=a2.id AND al.student_id=$1))
 ORDER BY a2.start_at,a2.id LIMIT 1`, h.id, act.ID, *act.StartAt, *act.EndAt).Scan(&conflictTitle)
			if cerr == nil {
				res.TimeConflict = append(res.TimeConflict, map[string]string{"account": raw, "name": h.name, "activity": conflictTitle})
				continue
			} else if !isNoRows(cerr) {
				return nil, cerr
			}
		}
		toAdd = append(toAdd, candidate{h: h, label: label, existingID: eid, existingStat: estat})
	}

	if act.Capacity > 0 && curCount+len(toAdd) > act.Capacity {
		rem := act.Capacity - curCount
		if rem < 0 {
			rem = 0
		}
		return nil, errValidation("pre_enroll_accounts", "剩余名额仅 %d 个，无法新增 %d 人，请减少名单", rem, len(toAdd))
	}

	if plan.preview {
		for _, c := range toAdd {
			if c.existingStat == "pending" {
				res.UpgradedFromPending = append(res.UpgradedFromPending, c.label)
			} else {
				res.Added = append(res.Added, c.label)
			}
		}
		res.Count = curCount + len(toAdd)
		res.Remaining = act.Capacity - res.Count
		return res, nil
	}
	now := w.now
	for _, c := range toAdd {
		var eid string
		if c.existingID != "" {
			eid = c.existingID
			if _, err := w.tx.Exec(ctx, `UPDATE enrollments SET state='active', last_action='import', ended_at=NULL, version=version+1 WHERE id=$1`, eid); err != nil {
				return nil, err
			}
			if c.existingStat == "pending" {
				res.UpgradedFromPending = append(res.UpgradedFromPending, c.label)
			} else {
				res.Added = append(res.Added, c.label)
			}
		} else {
			eid = newID("E")
			if _, err := w.tx.Exec(ctx, `INSERT INTO enrollments(id,activity_id,student_id,state,enrolled_at,version,last_action) VALUES($1,$2,$3,'active',$4,1,'import')`,
				eid, act.ID, c.h.id, now); err != nil {
				return nil, err
			}
			res.Added = append(res.Added, c.label)
		}
		// 确保劳动记录行存在（开场即可直接打卡）
		var recID string
		rerr := w.tx.QueryRow(ctx, `SELECT id FROM records WHERE enrollment_id=$1`, eid).Scan(&recID)
		if isNoRows(rerr) {
			recID = newID("R")
			if _, err := w.tx.Exec(ctx, `INSERT INTO records(id,term_id,activity_id,enrollment_id,student_id,status,completion,created_at,updated_at,version) VALUES($1,$2,$3,$4,$5,'active','pending',$6,$6,1)`,
				recID, act.TermID, act.ID, eid, c.h.id, now); err != nil {
				return nil, err
			}
			if err := addHistory(ctx, w.tx, recID, now, w.user.Name, "导入名单", "管理员直接导入，默认报名成功"); err != nil {
				return nil, err
			}
		} else if rerr != nil {
			return nil, rerr
		}
	}
	res.Count = curCount + len(toAdd)
	if act.Capacity > res.Count {
		res.Remaining = act.Capacity - res.Count
	}
	w.audit("activity_import_participants", "activity", act.ID, map[string]any{
		"added":                 len(res.Added),
		"upgraded_from_pending": len(res.UpgradedFromPending),
		"already_active":        len(res.AlreadyActive),
		"is_leader":             len(res.IsLeader),
		"not_found":             res.NotFound,
		"time_conflict":         len(res.TimeConflict),
	})
	return res, nil
}

// handleImportParticipants：POST /api/v1/activities/:id/import-participants
func (a *App) handleImportParticipants(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可导入参加名单")
	}
	id := w.c.Param("id")
	var in struct {
		Accounts []string `json:"accounts"`
		Preview  bool     `json:"preview"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if len(in.Accounts) == 0 {
		return nil, errValidation("accounts", "请提供至少一个学号或账号")
	}
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	pre, err := loadActivity(ctx, w.tx, id)
	if err != nil {
		return nil, err
	}
	if pre == nil || pre.TermID != term.ID || !w.user.manages(pre.OwnerID, pre.CollegeID) {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if !pre.canImport(w.now) {
		return nil, errConflict("INVALID_STATE", "当前阶段不能导入名单", nil)
	}
	plan, err := prepareImport(w, term.ID, nil, in.Accounts)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, errValidation("accounts", "请提供有效名单")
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
	if act.TermID != term.ID || !act.canImport(a.now()) {
		return nil, errConflict("INVALID_STATE", "当前阶段不能导入名单", nil)
	}
	plan.preview = in.Preview
	res, err := a.importParticipantsTx(w, act, plan)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":     true,
		"result": res,
	}, nil
}

func marshalAudienceTargets(targets []AudienceTarget) string {
	if len(targets) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(targets)
	return string(b)
}
