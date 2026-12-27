package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (r *readCtx) buildState() (any, error) {
	return r.App.buildStateForTerm(r.ctx(), r.tx, r.user, r.now, strings.TrimSpace(r.c.Query("term_id")))
}

type publicationInfo struct {
	name   string
	opened *time.Time
}

// 草稿创建者和实际发布人可能不同。批量读取首次发布事件，兼容无日志的历史场次。
func activityPublications(ctx context.Context, tx pgx.Tx, acts []*ActivityRow, demo bool) (map[string]publicationInfo, error) {
	var ids []string
	for _, act := range acts {
		if act.Status != "draft" {
			ids = append(ids, act.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		WITH publication AS (
			SELECT DISTINCT ON (object_id) object_id,actor_name,at,
				(action='activity_publish' OR COALESCE(detail->>'status','')='published') published
			FROM audit_logs WHERE object_type='activity' AND object_id=ANY($1)
				AND action IN ('activity_create','activity_update','activity_publish')
			ORDER BY object_id, published DESC, at, id
		)
		SELECT a.id, CASE WHEN p.published THEN p.actor_name ELSE '' END,
			CASE WHEN a.signup_start IS NULL AND (p.published OR ($2 AND p.object_id IS NULL))
				AND COALESCE(p.at,a.created_at) < a.deadline
				AND NOT EXISTS (SELECT 1 FROM enrollments e WHERE e.activity_id=a.id
					AND e.enrolled_at < COALESCE(p.at,a.created_at))
			THEN COALESCE(p.at,a.created_at) END
		FROM activities a LEFT JOIN publication p ON p.object_id=a.id WHERE a.id=ANY($1)`, ids, demo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]publicationInfo)
	for rows.Next() {
		var id string
		var info publicationInfo
		if err := rows.Scan(&id, &info.name, &info.opened); err != nil {
			return nil, err
		}
		out[id] = info
	}
	return out, rows.Err()
}

// buildState 组装 GET /state：按角色返回当前学期（默认）可见的全部活动、记录与学生。
func (a *App) buildState(ctx context.Context, tx pgx.Tx, u *User, now time.Time) (map[string]any, error) {
	return a.buildStateForTerm(ctx, tx, u, now, "")
}

func (a *App) buildStateForTerm(ctx context.Context, tx pgx.Tx, u *User, now time.Time, requestedTermID string) (map[string]any, error) {
	if err := a.finalizeDue(ctx, tx, now); err != nil {
		return nil, err
	}
	curTerm, err := a.currentTerm(ctx, tx)
	if err != nil {
		return nil, err
	}
	term := curTerm
	if requestedTermID != "" && requestedTermID != curTerm.ID {
		term, err = a.loadTerm(ctx, tx, requestedTermID)
		if isNoRows(err) {
			return nil, errNotFound("未找到指定学期")
		}
		if err != nil {
			return nil, err
		}
	}
	terms, err := a.listTerms(ctx, tx, curTerm.ID)
	if err != nil {
		return nil, err
	}

	// ---- 活动 ----
	var acts []*ActivityRow
	switch u.Role {
	case RoleHost:
		acts, err = listActivities(ctx, tx, `a.owner_id=$1 AND a.term_id=$2`, u.ID, term.ID)
	case RoleAdmin:
		acts, err = listActivities(ctx, tx, `(a.college_id=$1 OR $3) AND a.term_id=$2`, u.CollegeID, term.ID, u.schoolAdmin())
	case RoleAudit:
		acts, err = listActivities(ctx, tx, `a.college_id=$1 AND a.term_id=$2 AND a.status <> 'draft'`, u.CollegeID, term.ID)
	default:
		// 自主注册的真实学生（is_demo=false）可浏览全校公开活动；演示账号保留原学院隔离口径
		if !u.IsDemo {
			acts, err = listActivities(ctx, tx, `a.term_id=$1 AND a.status <> 'draft'`, term.ID)
		} else {
			acts, err = listActivities(ctx, tx, `(a.college_id=$1 OR a.college_id=$3 OR EXISTS (
 SELECT 1 FROM activity_leaders al WHERE al.activity_id=a.id AND al.student_id=$4))
 AND a.term_id=$2 AND a.status <> 'draft'`, u.CollegeID, term.ID, schoolOrg, u.ID)
		}
	}
	if err != nil {
		return nil, err
	}
	sortActivities(acts, u)

	publications, err := activityPublications(ctx, tx, acts, term.IsDemo)
	if err != nil {
		return nil, err
	}

	counts := map[string]int{}
	pendingCounts := map[string]int{}
	crows, err := tx.Query(ctx, `SELECT activity_id,count(*) FILTER (WHERE state='active'),count(*) FILTER (WHERE state='pending') FROM enrollments WHERE state IN ('active','pending') GROUP BY activity_id`)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var id string
		var n, pending int
		if err := crows.Scan(&id, &n, &pending); err != nil {
			crows.Close()
			return nil, err
		}
		counts[id] = n
		pendingCounts[id] = pending
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}
	myEnroll := map[string]enrollmentView{}
	if u.Role == RoleStudent {
		erows, err := tx.Query(ctx, `SELECT activity_id,state,COALESCE(last_action,''),version FROM enrollments WHERE student_id=$1`, u.ID)
		if err != nil {
			return nil, err
		}
		for erows.Next() {
			var aid string
			var v enrollmentView
			if err := erows.Scan(&aid, &v.State, &v.Action, &v.Version); err != nil {
				erows.Close()
				return nil, err
			}
			v.Exists = true
			myEnroll[aid] = v
		}
		erows.Close()
		if err := erows.Err(); err != nil {
			return nil, err
		}
	}
	var stuAudInfo studentAudienceInfo
	if u.Role == RoleStudent {
		stuAudInfo, err = loadStudentAudienceInfo(ctx, tx, u.ID)
		if err != nil {
			return nil, err
		}
	}
	actJSON := make([]map[string]any, 0, len(acts))
	for _, act := range acts {
		enroll := myEnroll[act.ID]
		// 定向发布过滤：仅当学生匹配发布对象、或报名有效（含导入）、或为本场带队人时可见
		if u.Role == RoleStudent && act.AudienceScope != "" && act.AudienceScope != "all" && enroll.State != "active" && enroll.State != "pending" && !act.isLeader(u.ID) && !matchesAudience(stuAudInfo, act) {
			continue
		}
		entry := buildActivityJSON(act, u, counts[act.ID], pendingCounts[act.ID], enroll, now, a.Loc)
		if pub, ok := publications[act.ID]; ok {
			if pub.name == "" {
				pub.name = act.OwnerName
			}
			entry["publisher_name"] = pub.name
			if pub.opened != nil {
				entry["signup_open_at"] = FormatTime(*pub.opened, a.Loc)
			}
		}

		if u.Role == RoleStudent && act.isLeader(u.ID) && (act.Status == "in" || act.Status == "out") {
			var arrived, left int
			if err := tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE kind='in'),count(*) FILTER(WHERE kind='out') FROM attendance_events WHERE activity_id=$1`, act.ID).Scan(&arrived, &left); err != nil {
				return nil, err
			}
			entry["arrived"], entry["departed"] = arrived, left
		}
		if u.Role == RoleStudent && act.isLeader(u.ID) {
			var pc int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM records WHERE activity_id=$1 AND status='submitted'`, act.ID).Scan(&pc); err != nil {
				return nil, err
			}
			entry["pending_cases"] = pc
		}
		actJSON = append(actJSON, entry)
	}

	// ---- 记录 ----
	var recs []*RecordRow
	switch u.Role {
	case RoleStudent:
		recs, err = loadRecords(ctx, tx, `r.student_id=$1 AND r.term_id=$2 AND a.status<>'draft'`, u.ID, term.ID)
	case RoleHost:
		recs, err = loadRecords(ctx, tx, `r.term_id=$1 AND a.owner_id=$2`, term.ID, u.ID)
	case RoleAudit, RoleAdmin:
		recs, err = loadRecords(ctx, tx, `r.term_id=$1 AND (a.college_id=$2 OR $3)`, term.ID, u.CollegeID, u.schoolAdmin())
	}
	if err != nil {
		return nil, err
	}
	recJSON := make([]map[string]any, 0, len(recs))
	for _, rec := range recs {
		recJSON = append(recJSON, buildRecordJSON(rec, a.Loc))
	}

	// ---- 学生 ----
	var students []*StudentRow
	switch u.Role {
	case RoleAudit, RoleAdmin:
		students, err = loadRosterStudents(ctx, tx, term, u)
	case RoleHost:
		students, err = loadStudentsByEnrollment(ctx, tx, term.ID, u.ID)
	default:
		var one *StudentRow
		one, err = loadStudentRow(ctx, tx, term.ID, u.ID)
		if one != nil {
			students = []*StudentRow{one}
		}
	}
	if err != nil {
		return nil, err
	}
	stuJSON := make([]map[string]any, 0, len(students))
	for _, s := range students {
		entry := buildStudentJSON(s)
		if u.Role == RoleAdmin || u.ID == s.ID {
			entry["student_no"] = s.StudentNo
		}
		if u.Role == RoleAdmin {
			entry["account"] = s.Account
		}
		stuJSON = append(stuJSON, entry)
	}

	var rankings map[string]any
	if u.Role == RoleStudent {
		clsID := ""
		if len(students) > 0 {
			clsID = students[0].ClassID
		}
		rankings, err = loadStudentRankings(ctx, tx, term.ID, u.ID, u.CollegeID, clsID)
		if err != nil {
			return nil, err
		}
	}

	out := map[string]any{
		"user":        userJSON(u, term),
		"server_time": FormatTime(now, a.Loc),
		"activities":  actJSON,
		"records":     recJSON,
		"students":    stuJSON,
		"term":        termJSON(term),
		"terms":       terms,
		"rule":        ruleJSON(term),
	}
	if rankings != nil {
		out["rankings"] = rankings
	}
	return out, nil
}

// sortActivities 让“进行中 / 可报名”排前，草稿其次，历史与已撤销排后。
func sortActivities(acts []*ActivityRow, u *User) {
	rank := func(s string) int {
		switch s {
		case "in", "out":
			return 0
		case "published":
			return 1
		case "draft":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(acts, func(i, j int) bool {
		a, b := acts[i], acts[j]
		ra, rb := rank(a.Status), rank(b.Status)
		if ra != rb {
			return ra < rb
		}
		switch ra {
		case 0, 1:
			if a.StartAt != nil && b.StartAt != nil && !a.StartAt.Equal(*b.StartAt) {
				return a.StartAt.Before(*b.StartAt)
			}
			return a.ID < b.ID
		case 2:
			return a.CreatedAt.After(b.CreatedAt)
		default:
			var ta, tb time.Time
			if a.ClosedAt != nil {
				ta = *a.ClosedAt
			}
			if b.ClosedAt != nil {
				tb = *b.ClosedAt
			}
			if !ta.Equal(tb) {
				return ta.After(tb)
			}
			if a.StartAt != nil && b.StartAt != nil && !a.StartAt.Equal(*b.StartAt) {
				return a.StartAt.After(*b.StartAt)
			}
			return a.ID < b.ID
		}
	})
}
