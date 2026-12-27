package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// csvSafe 防止表格软件把文本解释为公式。
func csvSafe(s string) string {
	if s == "" {
		return s
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == '=' || r == '+' || r == '-' || r == '@' || r == '\t' || r == '\r' {
		return "'" + s
	}
	return s
}

type exportMeta struct {
	Batch     string
	At        time.Time
	Term      *Term
	CollegeID string
	College   string
	UserName  string
	UserID    string
}

func (a *App) writeCSV(c *gin.Context, filename string, meta exportMeta, header []string, rows [][]string) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(header); err != nil {
		writeError(c, requestIDOf(c), err)
		return
	}
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			writeError(c, requestIDOf(c), err)
			return
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		writeError(c, requestIDOf(c), err)
		return
	}
	c.Header("X-Export-Batch", meta.Batch)
	c.Header("X-Export-Rows", fmt.Sprintf("%d", len(rows)))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func (a *App) logExport(ctx context.Context, meta exportMeta, action string, detail map[string]any) {
	detail["export_batch"] = meta.Batch
	detail["rows"] = detail["rows"]
	_ = writeAudit(ctx, a.DB, meta.At, meta.UserID, meta.UserName, action, "report", meta.Batch, detail, "")
}

// handleReportTerms：GET /reports/terms?class_name=&format=csv|json
// 学期汇总：以演示名册为底，含从未报名者与空班。
func (a *App) handleReportTerms(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if !u.canAudit() {
		writeError(c, rid, errForbidden("仅管理员可导出统计报表"))
		return
	}
	ctx := c.Request.Context()
	classFilter := strings.TrimSpace(c.Query("class_name"))
	classID := strings.TrimSpace(c.Query("class_id"))
	source := strings.TrimSpace(c.Query("source"))
	if source != "" && source != "demo" && source != "registered" {
		writeError(c, rid, errValidation("source", "请选择账号类型"))
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	now := a.now()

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
	var collegeName string
	if err := tx.QueryRow(ctx, `SELECT name FROM colleges WHERE id=$1`, u.CollegeID).Scan(&collegeName); err != nil {
		writeError(c, rid, err)
		return
	}
	extra, err := delegatedColleges(ctx, tx, u, term)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	type clsRow struct{ id, name, college string }
	var classes []clsRow
	{
		rows, err := tx.Query(ctx, `SELECT c.id,c.name,col.name FROM classes c JOIN colleges col ON col.id=c.college_id
 WHERE ($4 OR c.college_id=$1 OR (c.college_id=ANY($2) AND EXISTS(SELECT 1 FROM users s WHERE s.class_id=c.id AND NOT s.is_demo AND s.role='student')))
 AND ($3='' OR c.id=$3) ORDER BY c.sort,c.id`, u.CollegeID, extra, classID, u.schoolAdmin())
		if err != nil {
			writeError(c, rid, err)
			return
		}
		for rows.Next() {
			var cr clsRow
			if err := rows.Scan(&cr.id, &cr.name, &cr.college); err != nil {
				rows.Close()
				writeError(c, rid, err)
				return
			}
			label := classLabel(cr.name)
			if classFilter != "" && classFilter != cr.name && classFilter != label {
				continue
			}
			cr.name = label
			classes = append(classes, cr)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			writeError(c, rid, err)
			return
		}
	}
	type agg struct {
		roster, reached, granted, pending, minutes int
	}
	aggs := map[string]*agg{}
	{
		rows, err := tx.Query(ctx, `SELECT COALESCE(u.class_id,''), count(*), COALESCE(SUM(COALESCE(st.minutes_total,0)),0),
			count(*) FILTER (WHERE COALESCE(st.minutes_total,0) >= $2),
			count(*) FILTER (WHERE st.credit_state='granted'),
			count(*) FILTER (WHERE st.credit_state='pending')
			FROM enabled_users u LEFT JOIN students_term st ON st.student_id=u.id AND st.term_id=$1
			WHERE u.role='student' AND ($7 OR u.college_id=$3 OR (NOT u.is_demo AND u.college_id=ANY($4))) AND ($5 OR NOT u.is_demo) AND ($6='' OR u.is_demo=($6='demo'))
			GROUP BY u.class_id`, term.ID, term.TargetMinutes, u.CollegeID, extra, term.IsDemo, source, u.schoolAdmin())
		if err != nil {
			writeError(c, rid, err)
			return
		}
		for rows.Next() {
			var cid string
			var x agg
			if err := rows.Scan(&cid, &x.roster, &x.minutes, &x.reached, &x.granted, &x.pending); err != nil {
				rows.Close()
				writeError(c, rid, err)
				return
			}
			cp := x
			aggs[cid] = &cp
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			writeError(c, rid, err)
			return
		}
	}
	_ = tx.Commit(ctx)

	meta := exportMeta{Batch: "EXP-" + now.Format("20060102-150405") + "-" + newID("")[1:], At: now, Term: term, CollegeID: u.CollegeID, College: collegeName, UserName: u.Name, UserID: u.ID}
	exportedAt := FormatTime(now, a.Loc)
	header := []string{"导出批次", "导出时间", "演示标志", "学期", "规则版本", "学院", "班级", "应统计人数", "已达标人数", "已授分人数", "待复核人数", "有效分钟合计", "达标率"}
	csvRows := make([][]string, 0, len(classes))
	jsonRows := make([]map[string]any, 0, len(classes))
	for _, cl := range classes {
		x := agg{}
		if p, ok := aggs[cl.id]; ok {
			x = *p
		}
		if source != "" && x.roster == 0 {
			continue
		}
		rate := "—"
		if x.roster > 0 {
			rate = fmt.Sprintf("%.1f%%", float64(x.reached)/float64(x.roster)*100)
		}
		csvRows = append(csvRows, []string{
			meta.Batch, exportedAt, term.dataLabel(), term.ID, term.RuleVersion, csvSafe(cl.college), csvSafe(cl.name),
			fmt.Sprintf("%d", x.roster), fmt.Sprintf("%d", x.reached), fmt.Sprintf("%d", x.granted), fmt.Sprintf("%d", x.pending),
			fmt.Sprintf("%d", x.minutes), rate,
		})
		jsonRows = append(jsonRows, map[string]any{
			"class_id": cl.id, "class_name": cl.name, "college_name": cl.college, "roster": x.roster, "reached": x.reached, "granted": x.granted, "pending": x.pending,
			"minutes_total": x.minutes, "rate": rate,
		})
	}
	a.logExport(ctx, meta, "export_terms", map[string]any{"format": format, "class_name": classFilter, "class_id": classID, "source": source, "rows": len(csvRows)})
	if format == "json" {
		writeJSON(c, http.StatusOK, map[string]any{
			"ok": true, "export_batch": meta.Batch, "exported_at": exportedAt, "demo": term.IsDemo, "term": term.ID, "rule_version": term.RuleVersion,
			"filters": map[string]any{"class_name": classFilter, "class_id": classID, "source": source}, "rows": jsonRows, "total": len(jsonRows),
		})
		return
	}
	if format != "" && format != "csv" {
		writeError(c, rid, errValidation("format", "format 仅支持 csv 或 json"))
		return
	}
	a.writeCSV(c, "laojitong_terms_"+now.Format("20060102-150405")+".csv", meta, header, csvRows)
}

func recordStatusLabel(s string) string {
	switch s {
	case "active":
		return "进行中"
	case "exception":
		return "异常待核对"
	case "ready":
		return "待认定"
	case "submitted":
		return "待带队核实"
	case "returned":
		return "退回待补充"
	case "verified":
		return "待学院审核"
	case "approved":
		return "已认定"
	case "rejected":
		return "不予认定"
	}
	return s
}

func activityStatusLabel(s string) string {
	switch s {
	case "draft":
		return "草稿"
	case "published":
		return "已发布待开场"
	case "in":
		return "签到中"
	case "out":
		return "签退中"
	case "closed":
		return "已结束"
	case "cancelled":
		return "已撤销"
	}
	return s
}

func completionLabel(s string) string {
	switch s {
	case "done":
		return "已完成"
	case "fail":
		return "未完成"
	}
	return "未确认"
}

// handleReportActivities：GET /reports/activities?activity_id=&class_name=&format=csv|json
// 活动明细：每份记录当前版本一行，有效分钟为当前生效决定的分钟（未认定/不予认定为 0）。
func (a *App) handleReportActivities(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if !u.canAudit() {
		writeError(c, rid, errForbidden("仅管理员可导出统计报表"))
		return
	}
	ctx := c.Request.Context()
	activityFilter := strings.TrimSpace(c.Query("activity_id"))
	classFilter := strings.TrimSpace(c.Query("class_name"))
	classID := strings.TrimSpace(c.Query("class_id"))
	source := strings.TrimSpace(c.Query("source"))
	if source != "" && source != "demo" && source != "registered" {
		writeError(c, rid, errValidation("source", "请选择账号类型"))
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	now := a.now()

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
	var collegeName string
	if err := tx.QueryRow(ctx, `SELECT name FROM colleges WHERE id=$1`, u.CollegeID).Scan(&collegeName); err != nil {
		writeError(c, rid, err)
		return
	}
	rows, err := tx.Query(ctx, `SELECT a.id,a.title,a.status,COALESCE(c.name,''),COALESCE(c.id,''),r.student_id,r.id,r.version,r.revision,r.completion,r.status,r.minutes,
			COALESCE(d.action,''),COALESCE(d.source,''),d.start_at,d.end_at,COALESCE(d.id,''),r.anomaly,
			COALESCE(ein.input_method,''),COALESCE(eout.input_method,'')
		FROM records r JOIN activities a ON a.id=r.activity_id JOIN enabled_users su ON su.id=r.student_id LEFT JOIN classes c ON c.id=su.class_id
		LEFT JOIN decisions d ON d.id=r.current_decision_id
		LEFT JOIN attendance_events ein ON ein.enrollment_id=r.enrollment_id AND ein.record_id=r.id AND ein.kind='in'
		LEFT JOIN attendance_events eout ON eout.enrollment_id=r.enrollment_id AND eout.record_id=r.id AND eout.kind='out'
		WHERE a.status<>'draft' AND (a.college_id=$1 OR $6) AND a.term_id=$2 AND ($3='' OR a.id=$3) AND ($4='' OR c.id=$4) AND ($5='' OR su.is_demo=($5='demo'))
		ORDER BY a.start_at NULLS LAST, a.id, c.sort NULLS LAST, r.student_id, r.id`, u.CollegeID, term.ID, activityFilter, classID, source, u.schoolAdmin())
	if err != nil {
		writeError(c, rid, err)
		return
	}
	type row struct {
		actID, actTitle, actStatus, className, classID, studentID, recID string
		version, revision, minutes                                       int
		completion, status, decAction, decSource, decID, anomaly         string
		inMethod, outMethod                                              string
		decStart, decEnd                                                 *time.Time
	}
	var list []row
	for rows.Next() {
		var x row
		var ds, de pgtype.Timestamptz
		if err := rows.Scan(&x.actID, &x.actTitle, &x.actStatus, &x.className, &x.classID, &x.studentID, &x.recID, &x.version, &x.revision, &x.completion, &x.status, &x.minutes,
			&x.decAction, &x.decSource, &ds, &de, &x.decID, &x.anomaly, &x.inMethod, &x.outMethod); err != nil {
			rows.Close()
			writeError(c, rid, err)
			return
		}
		label := classLabel(x.className)
		if classFilter != "" && classFilter != x.className && classFilter != label {
			continue
		}
		x.className = label
		x.decStart, x.decEnd = tsPtr(ds), tsPtr(de)
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeError(c, rid, err)
		return
	}
	_ = tx.Commit(ctx)

	meta := exportMeta{Batch: "EXP-" + now.Format("20060102-150405") + "-" + newID("")[1:], At: now, Term: term, CollegeID: u.CollegeID, College: collegeName, UserName: u.Name, UserID: u.ID}
	exportedAt := FormatTime(now, a.Loc)
	header := []string{"导出批次", "导出时间", "演示标志", "学期", "规则版本", "学院", "活动编号", "活动名称", "活动状态", "班级", "学生模拟编号", "记录编号",
		"当前版本", "修订号", "完成情况", "时间来源", "生效起点", "生效终点", "有效分钟", "记录状态", "状态码", "审核决定", "决定编号"}
	csvRows := make([][]string, 0, len(list))
	jsonRows := make([]map[string]any, 0, len(list))
	if !term.IsDemo {
		header[10] = "学生编号"
	}
	for _, x := range list {
		effective := 0
		source := "无"
		decLabel := "未审核"
		decID := ""
		var es, ee string
		if x.decAction == "approve" {
			effective = x.minutes
			if x.decSource == "leader" {
				source = "带队时长"
			} else if x.decSource == "verified" {
				source = "人工核实"
			} else {
				source = attendanceSource(x.inMethod, x.outMethod)
			}
			decLabel = "通过"
			decID = x.decID
			if x.decStart != nil {
				es = FormatTime(*x.decStart, a.Loc)
			}
			if x.decEnd != nil {
				ee = FormatTime(*x.decEnd, a.Loc)
			}
		} else if x.decAction == "reject" {
			decLabel = "不予认定"
			decID = x.decID
		}
		csvRows = append(csvRows, []string{
			meta.Batch, exportedAt, term.dataLabel(), term.ID, term.RuleVersion, csvSafe(collegeName),
			csvSafe(x.actID), csvSafe(x.actTitle), activityStatusLabel(x.actStatus), csvSafe(x.className), csvSafe(x.studentID), csvSafe(x.recID),
			fmt.Sprintf("%d", x.version), fmt.Sprintf("%d", x.revision), completionLabel(x.completion), source, es, ee,
			fmt.Sprintf("%d", effective), recordStatusLabel(x.status), x.status, decLabel, csvSafe(decID),
		})
		jsonRows = append(jsonRows, map[string]any{
			"activity_id": x.actID, "activity_title": x.actTitle, "activity_status": x.actStatus,
			"class_id": x.classID, "class_name": x.className, "student_id": x.studentID, "record_id": x.recID,
			"version": x.version, "revision": x.revision, "completion": x.completion,
			"has_effective": x.decAction == "approve", "time_source": source, "effective_start": es, "effective_end": ee, "minutes": effective,
			"status": x.status, "decision": decLabel, "decision_id": decID,
		})
	}
	a.logExport(ctx, meta, "export_activities", map[string]any{"format": format, "activity_id": activityFilter, "class_name": classFilter, "class_id": classID, "source": source, "rows": len(csvRows)})
	if format == "json" {
		writeJSON(c, http.StatusOK, map[string]any{
			"ok": true, "export_batch": meta.Batch, "exported_at": exportedAt, "demo": term.IsDemo, "term": term.ID, "rule_version": term.RuleVersion,
			"filters": map[string]any{"activity_id": activityFilter, "class_name": classFilter, "class_id": classID, "source": source}, "rows": jsonRows, "total": len(jsonRows),
		})
		return
	}
	if format != "" && format != "csv" {
		writeError(c, rid, errValidation("format", "format 仅支持 csv 或 json"))
		return
	}
	a.writeCSV(c, "laojitong_activities_"+now.Format("20060102-150405")+".csv", meta, header, csvRows)
}

// 认定来源 scan 表示按现场打卡计时，具体凭证由两个阶段的事件决定。
func attendanceSource(in, out string) string {
	switch in + "/" + out {
	case "manual/manual":
		return "现场码"
	case "scan/scan":
		return "现场扫码"
	case "manual/scan":
		return "现场码签到、扫码签退"
	case "scan/manual":
		return "扫码签到、现场码签退"
	default:
		return "现场打卡"
	}
}

func (t *Term) dataLabel() string {
	if t.IsDemo {
		return "模拟数据（DEMO）"
	}
	return "正式数据"
}
