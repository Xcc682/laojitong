package app

import (
	"context"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// handleReportDashboard：GET /api/v1/reports/dashboard?source=all|registered|demo
// 返回全校及各学院维度的劳动教育数据看板（人数、总时长、人均时长、达标率、分布梯队、趋势与排行榜）。
func (a *App) handleReportDashboard(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if !u.canAudit() && !u.canPublish() {
		writeError(c, rid, errForbidden("仅管理员可查看数据看板"))
		return
	}
	source := strings.TrimSpace(c.Query("source"))
	if source != "" && source != "all" && source != "demo" && source != "registered" {
		writeError(c, rid, errValidation("source", "请选择有效的统计口径"))
		return
	}
	if source == "all" {
		source = ""
	}
	ctx := c.Request.Context()
	tx, err := a.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(c, rid, err)
		return
	}
	defer tx.Rollback(ctx)

	term, err := a.currentTerm(ctx, tx)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	data, err := a.buildDashboard(ctx, tx, term, source)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	c.JSON(http.StatusOK, data)
}

func dashRound1(v float64) float64 {
	return math.Round(v*10) / 10
}

func dashRound2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (a *App) buildDashboard(ctx context.Context, tx pgx.Tx, term *Term, source string) (map[string]any, error) {
	targetMin := term.TargetMinutes
	if targetMin <= 0 {
		targetMin = 480
	}
	now := a.now()

	// 1. 学院基础名录与活动数
	type collegeStat struct {
		ID            string  `json:"college_id"`
		Name          string  `json:"college_name"`
		StudentCount  int     `json:"student_count"`
		Participated  int     `json:"participated_count"`
		TotalMinutes  int     `json:"total_minutes"`
		TotalHours    float64 `json:"total_hours"`
		AvgMinutes    float64 `json:"avg_minutes"`
		AvgHours      float64 `json:"avg_hours"`
		ReachedCount  int     `json:"reached_count"`
		ReachRate     float64 `json:"reach_rate"`
		GrantedCount  int     `json:"granted_count"`
		ClassCount    int     `json:"class_count"`
		ActivityCount int     `json:"activity_count"`
		PartRate      float64 `json:"participation_rate"`
	}
	colMap := map[string]*collegeStat{}
	colRows, err := tx.Query(ctx, `
		SELECT col.id, col.name,
			(SELECT count(*) FROM classes cl WHERE cl.college_id = col.id) AS cls_cnt,
			(SELECT count(*) FROM activities act WHERE act.college_id = col.id AND act.term_id = $1 AND act.status NOT IN ('draft','cancelled')) AS act_cnt
		FROM colleges col WHERE col.id<>'ORG-PTU'
  ORDER BY col.name, col.id`, term.ID)
	if err != nil {
		return nil, err
	}
	for colRows.Next() {
		cs := &collegeStat{}
		if err := colRows.Scan(&cs.ID, &cs.Name, &cs.ClassCount, &cs.ActivityCount); err != nil {
			colRows.Close()
			return nil, err
		}
		colMap[cs.ID] = cs
	}
	colRows.Close()
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	// 2. 全校学生 + 本学期有效时长与学分状态
	type classStat struct {
		ID           string  `json:"class_id"`
		Name         string  `json:"class_name"`
		CollegeName  string  `json:"college_name"`
		StudentCount int     `json:"student_count"`
		TotalMinutes int     `json:"total_minutes"`
		TotalHours   float64 `json:"total_hours"`
		AvgMinutes   float64 `json:"avg_minutes"`
		AvgHours     float64 `json:"avg_hours"`
		ReachedCount int     `json:"reached_count"`
		ReachRate    float64 `json:"reach_rate"`
	}
	type stuRank struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		CollegeName string  `json:"college_name"`
		ClassName   string  `json:"class_name"`
		Minutes     int     `json:"minutes"`
		Hours       float64 `json:"hours"`
		Credit      string  `json:"credit"`
	}
	clsMap := map[string]*classStat{}
	var allStudents []stuRank

	stuRows, err := tx.Query(ctx, `
		SELECT
			u.id, u.name, u.college_id, COALESCE(col.name,''), COALESCE(u.class_id,''), COALESCE(cl.name,''),
			COALESCE(st.minutes_total, 0), COALESCE(st.credit_state, 'below'),
			EXISTS(SELECT 1 FROM records r WHERE r.student_id=u.id AND r.term_id=$1) AS has_rec
		FROM users u
		LEFT JOIN colleges col ON col.id = u.college_id
		LEFT JOIN classes cl ON cl.id = u.class_id
		LEFT JOIN students_term st ON st.student_id = u.id AND st.term_id = $1
		WHERE u.role = 'student'
		  AND ($2 = '' OR ($2 = 'demo' AND u.is_demo) OR ($2 = 'registered' AND NOT u.is_demo))`,
		term.ID, source)
	if err != nil {
		return nil, err
	}

	totalStudents := 0
	totalParticipated := 0
	totalMinutes := 0
	totalReached := 0
	totalGranted := 0
	buckets := []int{0, 0, 0, 0, 0} // 0, 1-120, 121-240, 241-479, >=target

	for stuRows.Next() {
		var id, name, colID, colName, clsID, clsName, credit string
		var mins int
		var hasRec bool
		if err := stuRows.Scan(&id, &name, &colID, &colName, &clsID, &clsName, &mins, &credit, &hasRec); err != nil {
			stuRows.Close()
			return nil, err
		}
		totalStudents++
		totalMinutes += mins
		participated := mins > 0 || hasRec
		if participated {
			totalParticipated++
		}
		reached := mins >= targetMin
		if reached {
			totalReached++
		}
		if credit == "granted" {
			totalGranted++
		}
		switch {
		case mins <= 0:
			buckets[0]++
		case mins < 120:
			buckets[1]++
		case mins < 240:
			buckets[2]++
		case mins < targetMin:
			buckets[3]++
		default:
			buckets[4]++
		}

		cs := colMap[colID]
		if cs == nil {
			cs = &collegeStat{ID: colID, Name: colName}
			if cs.Name == "" {
				cs.Name = "其他学院"
			}
			colMap[colID] = cs
		}
		cs.StudentCount++
		if participated {
			cs.Participated++
		}
		cs.TotalMinutes += mins
		if reached {
			cs.ReachedCount++
		}
		if credit == "granted" {
			cs.GrantedCount++
		}

		if clsID != "" {
			cls := clsMap[clsID]
			if cls == nil {
				cls = &classStat{ID: clsID, Name: classLabel(clsName), CollegeName: cs.Name}
				if cls.Name == "" {
					cls.Name = clsID
				}
				clsMap[clsID] = cls
			}
			cls.StudentCount++
			cls.TotalMinutes += mins
			if reached {
				cls.ReachedCount++
			}
		}

		if mins > 0 {
			allStudents = append(allStudents, stuRank{
				ID:          id,
				Name:        name,
				CollegeName: cs.Name,
				ClassName:   classLabel(clsName),
				Minutes:     mins,
				Hours:       dashRound2(float64(mins) / 60.0),
				Credit:      credit,
			})
		}
	}
	stuRows.Close()
	if err := stuRows.Err(); err != nil {
		return nil, err
	}

	colleges := make([]*collegeStat, 0, len(colMap))
	for _, cs := range colMap {
		if cs.StudentCount == 0 && cs.ActivityCount == 0 {
			continue
		}
		cs.TotalHours = dashRound1(float64(cs.TotalMinutes) / 60.0)
		if cs.StudentCount > 0 {
			cs.AvgMinutes = dashRound1(float64(cs.TotalMinutes) / float64(cs.StudentCount))
			cs.AvgHours = dashRound2(cs.AvgMinutes / 60.0)
			cs.ReachRate = dashRound1(float64(cs.ReachedCount) * 100.0 / float64(cs.StudentCount))
			cs.PartRate = dashRound1(float64(cs.Participated) * 100.0 / float64(cs.StudentCount))
		}
		colleges = append(colleges, cs)
	}
	sort.Slice(colleges, func(i, j int) bool {
		if colleges[i].TotalMinutes != colleges[j].TotalMinutes {
			return colleges[i].TotalMinutes > colleges[j].TotalMinutes
		}
		if colleges[i].StudentCount != colleges[j].StudentCount {
			return colleges[i].StudentCount > colleges[j].StudentCount
		}
		return colleges[i].Name < colleges[j].Name
	})

	classes := make([]*classStat, 0, len(clsMap))
	for _, cls := range clsMap {
		if cls.StudentCount == 0 {
			continue
		}
		cls.TotalHours = dashRound1(float64(cls.TotalMinutes) / 60.0)
		cls.AvgMinutes = dashRound1(float64(cls.TotalMinutes) / float64(cls.StudentCount))
		cls.AvgHours = dashRound2(cls.AvgMinutes / 60.0)
		cls.ReachRate = dashRound1(float64(cls.ReachedCount) * 100.0 / float64(cls.StudentCount))
		classes = append(classes, cls)
	}
	sort.Slice(classes, func(i, j int) bool {
		if classes[i].AvgMinutes != classes[j].AvgMinutes {
			return classes[i].AvgMinutes > classes[j].AvgMinutes
		}
		if classes[i].TotalMinutes != classes[j].TotalMinutes {
			return classes[i].TotalMinutes > classes[j].TotalMinutes
		}
		return classes[i].Name < classes[j].Name
	})
	if len(classes) > 8 {
		classes = classes[:8]
	}

	sort.Slice(allStudents, func(i, j int) bool {
		if allStudents[i].Minutes != allStudents[j].Minutes {
			return allStudents[i].Minutes > allStudents[j].Minutes
		}
		return allStudents[i].Name < allStudents[j].Name
	})
	if len(allStudents) > 8 {
		allStudents = allStudents[:8]
	}

	// 3. 活动总览与片区分布
	var actTotal, actLive, actOpen, actClosed int
	if err := tx.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status NOT IN ('draft','cancelled')),
			count(*) FILTER (WHERE status IN ('in','out')),
			count(*) FILTER (WHERE status = 'published'),
			count(*) FILTER (WHERE status = 'closed')
		FROM activities WHERE term_id = $1`, term.ID).Scan(&actTotal, &actLive, &actOpen, &actClosed); err != nil {
		return nil, err
	}

	type campusStat struct {
		Campus        string `json:"campus"`
		ActivityCount int    `json:"activity_count"`
		EnrollCount   int    `json:"enroll_count"`
	}
	campuses := make([]campusStat, 0, 6)
	campRows, err := tx.Query(ctx, `
		SELECT a.campus,
			count(DISTINCT a.id) AS act_cnt,
			count(e.id) FILTER (WHERE e.state = 'active') AS enr_cnt
		FROM activities a
		LEFT JOIN enrollments e ON e.activity_id = a.id
		WHERE a.term_id = $1 AND a.status NOT IN ('draft','cancelled')
		GROUP BY a.campus
		ORDER BY act_cnt DESC, enr_cnt DESC`, term.ID)
	if err != nil {
		return nil, err
	}
	for campRows.Next() {
		var cs campusStat
		if err := campRows.Scan(&cs.Campus, &cs.ActivityCount, &cs.EnrollCount); err != nil {
			campRows.Close()
			return nil, err
		}
		campuses = append(campuses, cs)
	}
	campRows.Close()

	// 4. 近 14 天每日有效时长趋势
	type dayPoint struct {
		Date    string  `json:"date"`
		Label   string  `json:"label"`
		Minutes int     `json:"minutes"`
		Hours   float64 `json:"hours"`
		Count   int     `json:"count"`
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, a.Loc)
	startDay := today.AddDate(0, 0, -13)
	dayMap := map[string]*dayPoint{}
	trend := make([]*dayPoint, 0, 14)
	for i := 0; i < 14; i++ {
		d := startDay.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		dp := &dayPoint{Date: key, Label: d.Format("1/2")}
		dayMap[key] = dp
		trend = append(trend, dp)
	}
	tRows, err := tx.Query(ctx, `
		SELECT to_char(COALESCE(a.start_at, r.updated_at) AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS day_key,
			COALESCE(SUM(COALESCE(d.minutes, r.minutes)), 0) AS mins,
			count(*) AS cnt
		FROM records r
		JOIN activities a ON a.id = r.activity_id
		JOIN users u ON u.id = r.student_id
		LEFT JOIN decisions d ON d.id = r.current_decision_id
		WHERE r.term_id = $1
		  AND (r.status = 'approved' OR d.action = 'approve')
		  AND COALESCE(a.start_at, r.updated_at) >= $2
		  AND ($3 = '' OR ($3 = 'demo' AND u.is_demo) OR ($3 = 'registered' AND NOT u.is_demo))
		GROUP BY day_key`, term.ID, startDay, source)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var key string
		var mins, cnt int
		if err := tRows.Scan(&key, &mins, &cnt); err != nil {
			tRows.Close()
			return nil, err
		}
		if dp := dayMap[key]; dp != nil {
			dp.Minutes = mins
			dp.Hours = dashRound1(float64(mins) / 60.0)
			dp.Count = cnt
		}
	}
	tRows.Close()

	avgMinutes := 0.0
	avgHours := 0.0
	reachRate := 0.0
	partRate := 0.0
	if totalStudents > 0 {
		avgMinutes = dashRound1(float64(totalMinutes) / float64(totalStudents))
		avgHours = dashRound2(avgMinutes / 60.0)
		reachRate = dashRound1(float64(totalReached) * 100.0 / float64(totalStudents))
		partRate = dashRound1(float64(totalParticipated) * 100.0 / float64(totalStudents))
	}

	distribution := []map[string]any{
		{"key": "reached", "label": "已达标 (≥8h)", "count": buckets[4], "tone": "pine"},
		{"key": "near", "label": "冲刺中 (4–8h)", "count": buckets[3], "tone": "sage"},
		{"key": "mid", "label": "进行中 (2–4h)", "count": buckets[2], "tone": "gold"},
		{"key": "start", "label": "刚起步 (<2h)", "count": buckets[1], "tone": "terra"},
		{"key": "zero", "label": "暂未参与 (0h)", "count": buckets[0], "tone": "muted"},
	}

	return map[string]any{
		"term_id":     term.ID,
		"term_name":   term.Name,
		"source":      source,
		"server_time": FormatTime(now, a.Loc),
		"overview": map[string]any{
			"total_students":     totalStudents,
			"participated_count": totalParticipated,
			"participation_rate": partRate,
			"total_minutes":      totalMinutes,
			"total_hours":        dashRound1(float64(totalMinutes) / 60.0),
			"avg_minutes":        avgMinutes,
			"avg_hours":          avgHours,
			"reached_count":      totalReached,
			"reach_rate":         reachRate,
			"granted_count":      totalGranted,
			"target_minutes":     targetMin,
			"target_hours":       dashRound1(float64(targetMin) / 60.0),
			"total_activities":   actTotal,
			"live_activities":    actLive,
			"open_activities":    actOpen,
			"closed_activities":  actClosed,
		},
		"colleges":     colleges,
		"top_classes":  classes,
		"top_students": allStudents,
		"campuses":     campuses,
		"distribution": distribution,
		"daily_trend":  trend,
	}, nil
}
