package app

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// loadStudentRankings 计算指定学生在某学期的真实班级、专业、学院与全校排名（按已认定时长倒序，并列同名次）。
// 仅返回名次与人数，不泄露其他任何学生的姓名或明细。
func loadStudentRankings(ctx context.Context, tx pgx.Tx, termID, studentID, collegeID, classID string) (map[string]any, error) {
	var myMinutes int
	err := tx.QueryRow(ctx, `SELECT COALESCE(minutes_total,0) FROM students_term WHERE term_id=$1 AND student_id=$2`, termID, studentID).Scan(&myMinutes)
	if isNoRows(err) {
		myMinutes = 0
	} else if err != nil {
		return nil, err
	}
	var myMajor string
	err = tx.QueryRow(ctx, `
		SELECT `+canonicalMajorSQL("u", "c")+`
 FROM enabled_users u
		LEFT JOIN classes c ON c.id = u.class_id
		WHERE u.id = $1`, studentID).Scan(&myMajor)
	if isNoRows(err) {
		myMajor = ""
	} else if err != nil {
		return nil, err
	}
	var classRank, classTotal int
	var majorRank, majorTotal int
	var collegeRank, collegeTotal int
	var schoolRank, schoolTotal int
	err = tx.QueryRow(ctx, `
		WITH all_stu AS (
			SELECT
				u.id,
				u.college_id,
				COALESCE(u.class_id,'') AS class_id,
				`+canonicalMajorSQL("u", "c")+` AS major_key,
				COALESCE(st.minutes_total,0) AS mins
			FROM enabled_users u
			LEFT JOIN classes c ON c.id = u.class_id
			LEFT JOIN students_term st ON st.student_id=u.id AND st.term_id=$1
			WHERE u.role='student' AND u.is_demo=(SELECT is_demo FROM users WHERE id=$6)
		)
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE $3<>'' AND class_id=$3), 0),
			COALESCE(1 + COUNT(*) FILTER (WHERE $3<>'' AND class_id=$3 AND mins > $4), 1),
			COALESCE(COUNT(*) FILTER (WHERE $5<>'' AND college_id=$2 AND major_key=$5), 0),
			COALESCE(1 + COUNT(*) FILTER (WHERE $5<>'' AND college_id=$2 AND major_key=$5 AND mins > $4), 1),
			COALESCE(COUNT(*) FILTER (WHERE college_id=$2), 0),
			COALESCE(1 + COUNT(*) FILTER (WHERE college_id=$2 AND mins > $4), 1),
			COALESCE(COUNT(*), 0),
			COALESCE(1 + COUNT(*) FILTER (WHERE mins > $4), 1)
		FROM all_stu`, termID, collegeID, classID, myMinutes, myMajor, studentID).
		Scan(&classTotal, &classRank, &majorTotal, &majorRank, &collegeTotal, &collegeRank, &schoolTotal, &schoolRank)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"term_id":       termID,
		"minutes":       myMinutes,
		"class_rank":    classRank,
		"class_total":   classTotal,
		"major_rank":    majorRank,
		"major_total":   majorTotal,
		"college_rank":  collegeRank,
		"college_total": collegeTotal,
		"school_rank":   schoolRank,
		"school_total":  schoolTotal,
	}, nil
}

// myHistory 返回当前学生跨全部学期的参加历史（报名申请 + 正式活动 + 劳动记录）与累计已认定时长。
// 路由：GET /api/v1/my-history（可选 ?term_id=）
func (r *readCtx) myHistory() (any, error) {
	if r.user.Role != RoleStudent {
		return nil, errForbidden("仅学生本人可查看个人参加历史")
	}
	ctx := r.ctx()
	if err := r.App.finalizeDue(ctx, r.tx, r.now); err != nil {
		return nil, err
	}
	curTerm, err := r.App.currentTerm(ctx, r.tx)
	if err != nil {
		return nil, err
	}
	terms, err := r.App.listTerms(ctx, r.tx, curTerm.ID)
	if err != nil {
		return nil, err
	}
	info, err := loadStudentAudienceInfo(ctx, r.tx, r.user.ID)
	if err != nil {
		return nil, err
	}
	filterTerm := r.c.Query("term_id")
	args := []any{r.user.ID}
	where := `e.student_id=$1`
	if filterTerm != "" {
		args = append(args, filterTerm)
		where += ` AND a.term_id=$2`
	}
	rows, err := r.tx.Query(ctx, `
		WITH participation AS (
			SELECT e.id,e.student_id,e.activity_id,e.state,e.last_action,e.enrolled_at,r.id AS record_id
			FROM enrollments e LEFT JOIN records r ON r.enrollment_id=e.id WHERE e.student_id=$1
			UNION ALL
			SELECT '',student_id,activity_id,'leader','leader',created_at,id
			FROM records WHERE student_id=$1 AND enrollment_id IS NULL
		)
		SELECT
			e.id, e.state, COALESCE(e.last_action,''),a.audience_scope,a.audience_targets,
			a.id, a.term_id, t.name, a.title, a.campus, a.place, a.status,
			COALESCE(ow.name,''), COALESCE(a.cover_url,''),
			a.start_at, a.end_at,
			r.id, COALESCE(r.status,''), COALESCE(r.minutes,0), COALESCE(r.completion,''),
			ev_in.server_at, ev_out.server_at,COALESCE(d.action='approve',false),COALESCE(d.source,''),d.start_at,d.end_at,
 COALESCE((SELECT string_agg(l.name,'、' ORDER BY l.id) FROM activity_leaders al JOIN users l ON al.student_id=l.id WHERE al.activity_id=a.id),'')
		FROM participation e
		JOIN activities a ON a.id=e.activity_id
		JOIN terms t ON t.id=a.term_id
		LEFT JOIN users ow ON ow.id=a.owner_id
		LEFT JOIN records r ON r.id=e.record_id
		LEFT JOIN decisions d ON d.id=r.current_decision_id
 LEFT JOIN attendance_events ev_in ON ev_in.enrollment_id=e.id AND ev_in.kind='in'
		LEFT JOIN attendance_events ev_out ON ev_out.enrollment_id=e.id AND ev_out.kind='out'
		WHERE `+where+` AND a.status <> 'draft'
		ORDER BY COALESCE(a.start_at, e.enrolled_at) DESC, e.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]map[string]any, 0, 16)
	totalApprovedMinutes := 0
	approvedCount := 0
	for rows.Next() {
		var eid, eState, eAction string
		var scope ActivityRow
		var aid, termID, termName, aTitle, campus, place, aStatus, ownerName, coverURL string
		var recID pgtype.Text
		var recStatus, completion string
		var recMinutes int
		var effective bool
		var leaderName, source string
		var effectiveStart, effectiveEnd pgtype.Timestamptz
		var startAt, endAt, inAt, outAt pgtype.Timestamptz
		if err := rows.Scan(
			&eid, &eState, &eAction, &scope.AudienceScope, &scope.AudienceTargets,
			&aid, &termID, &termName, &aTitle, &campus, &place, &aStatus,
			&ownerName, &coverURL,
			&startAt, &endAt,
			&recID, &recStatus, &recMinutes, &completion,
			&inAt, &outAt, &effective, &source, &effectiveStart, &effectiveEnd, &leaderName,
		); err != nil {
			return nil, err
		}
		if effective {
			totalApprovedMinutes += recMinutes
			approvedCount++
		}
		m := map[string]any{
			"time_source":   source,
			"enrollment_id": eid, "can_view_activity": eState == "leader" || eState == "pending" || eState == "active" || matchesAudience(info, &scope),
			"enrollment_state":  eState,
			"enrollment_action": eAction,
			"activity_id":       aid,
			"term_id":           termID,
			"term_name":         termName,
			"title":             aTitle,
			"campus":            campus,
			"place":             place,
			"activity_status":   aStatus,
			"owner_name":        ownerName, "leader_name": leaderName, "has_effective": effective,
			"cover_url":     coverURL,
			"record_id":     "",
			"record_status": recStatus,
			"minutes":       recMinutes,
			"completion":    completion,
		}
		if effective && effectiveStart.Valid && effectiveEnd.Valid {
			m["effective_start"] = FormatTime(effectiveStart.Time, r.App.Loc)
			m["effective_end"] = FormatTime(effectiveEnd.Time, r.App.Loc)
		}
		if recID.Valid {
			m["record_id"] = recID.String
		}
		if startAt.Valid {
			m["start_at"] = FormatTime(startAt.Time, r.App.Loc)
		}
		if endAt.Valid {
			m["end_at"] = FormatTime(endAt.Time, r.App.Loc)
		}
		if inAt.Valid {
			m["in_at"] = FormatTime(inAt.Time, r.App.Loc)
		}
		if outAt.Valid {
			m["out_at"] = FormatTime(outAt.Time, r.App.Loc)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"items":                  items,
		"terms":                  terms,
		"total_approved_minutes": totalApprovedMinutes,
		"approved_count":         approvedCount,
		"total_count":            len(items),
	}, nil
}

// myLedActivities 返回当前学生跨全部学期带队过的全部非草稿活动，供「我的活动」常驻展示。
// 路由：GET /api/v1/my-led-activities
func (r *readCtx) myLedActivities() (any, error) {
	if r.user.Role != RoleStudent {
		return nil, errForbidden("仅学生本人可查看带队活动")
	}
	ctx := r.ctx()
	if err := r.App.finalizeDue(ctx, r.tx, r.now); err != nil {
		return nil, err
	}
	rows, err := r.tx.Query(ctx, `
		SELECT
			a.id, a.term_id, t.name, a.title, a.campus, a.place, a.status,
			a.capacity, COALESCE(a.cover_url,''), a.start_at, a.end_at,
			(SELECT count(*) FROM enrollments e WHERE e.activity_id=a.id AND e.state='active') AS active_cnt,
			(SELECT count(*) FROM enrollments e WHERE e.activity_id=a.id AND e.state='pending') AS pending_cnt,
			(SELECT count(*) FROM records rec WHERE rec.activity_id=a.id AND rec.status='submitted') AS pending_cases,
			(SELECT count(*) FROM attendance_events ev WHERE ev.activity_id=a.id AND ev.kind='in') AS arrived_cnt,
			(SELECT count(*) FROM attendance_events ev WHERE ev.activity_id=a.id AND ev.kind='out') AS departed_cnt
		FROM activity_leaders al
		JOIN activities a ON a.id=al.activity_id
		JOIN terms t ON t.id=a.term_id
		WHERE al.student_id=$1 AND a.status <> 'draft'
		ORDER BY COALESCE(a.start_at, a.created_at) DESC, a.id DESC`, r.user.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]map[string]any, 0, 8)
	for rows.Next() {
		var id, termID, termName, title, campus, place, status, coverURL string
		var capacity, activeCnt, pendingCnt, pendingCases, arrived, departed int
		var startAt, endAt pgtype.Timestamptz
		if err := rows.Scan(
			&id, &termID, &termName, &title, &campus, &place, &status,
			&capacity, &coverURL, &startAt, &endAt,
			&activeCnt, &pendingCnt, &pendingCases, &arrived, &departed,
		); err != nil {
			return nil, err
		}
		m := map[string]any{
			"id":            id,
			"term_id":       termID,
			"term_name":     termName,
			"title":         title,
			"campus":        campus,
			"place":         place,
			"status":        status,
			"capacity":      capacity,
			"cover_url":     coverURL,
			"count":         activeCnt,
			"pending_count": pendingCnt,
			"pending_cases": pendingCases,
			"arrived":       arrived,
			"departed":      departed,
			"leading":       true,
		}
		if startAt.Valid {
			m["start_at"] = FormatTime(startAt.Time, r.App.Loc)
		}
		if endAt.Valid {
			m["end_at"] = FormatTime(endAt.Time, r.App.Loc)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"items": items,
		"total": len(items),
	}, nil
}
