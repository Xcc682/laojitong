package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// ActivityRow 是 activities 表的一行及其展示所需的关联信息。
type ActivityRow struct {
	ID, TermID, CollegeID, OwnerID, OwnerName, CollegeName                   string
	Leaders                                                                  []ActivityLeader
	Fences                                                                   []Fence
	Title, Campus, Place, Task, Standard, Notes                              string
	Capacity                                                                 int
	SignupStart, StartAt, EndAt, Deadline, ClosedAt, OpenedAt, SwitchedOutAt *time.Time
	Status, Reason                                                           string
	CreatedAt, UpdatedAt                                                     time.Time
	Version                                                                  int
	GeoLat, GeoLng                                                           *float64
	GeoRadiusM                                                               int
	AttendanceMode                                                           string
	CoverURL                                                                 string
	CompletionPhotoURL                                                       string
	CompletionPhotoAt                                                        *time.Time
	CompletionPhotoPlace                                                     string
	CompletionPhotoLat, CompletionPhotoLng                                   *float64
	CompletionPhotoBy                                                        string
	CompletionTraceCode                                                      string
	CompletionPhotoSHA256                                                    string
	AudienceScope                                                            string
	AudienceTargets                                                          []AudienceTarget
	DraftAccounts                                                            []string
}

const activityCols = `a.id,a.term_id,a.college_id,a.owner_id,COALESCE(ou.name,''),COALESCE(col.name,''),a.title,a.campus,a.place,a.task,a.standard,a.notes,a.capacity,
	a.signup_start,a.start_at,a.end_at,a.deadline,a.closed_at,a.opened_at,a.switched_out_at,a.status,a.reason,a.created_at,a.updated_at,a.version,a.geo_lat,a.geo_lng,a.geo_radius_m,COALESCE(a.attendance_mode,'code'),COALESCE(a.cover_url,''),COALESCE(a.completion_photo_url,''),a.completion_photo_at,COALESCE(a.completion_photo_place,''),a.completion_photo_lat,a.completion_photo_lng,COALESCE(a.completion_photo_by,''),COALESCE(a.completion_trace_code,''),COALESCE(a.completion_photo_sha256,''),COALESCE(a.audience_scope,'all'),COALESCE(a.audience_targets,'[]'::jsonb),a.draft_accounts,COALESCE((
    SELECT jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'lat',f.lat,'lng',f.lng,'radius_m',f.radius_m,'sort_order',f.sort_order) ORDER BY f.sort_order, f.id)
    FROM activity_fences f WHERE f.activity_id=a.id
  ),'[]'::jsonb),COALESCE((
    SELECT jsonb_agg(jsonb_build_object('id',u.id,'name',u.name,'account',u.account) ORDER BY u.id)
    FROM activity_leaders al JOIN users u ON u.id=al.student_id WHERE al.activity_id=a.id
  ),'[]'::jsonb)`

func scanActivity(row interface{ Scan(...any) error }) (*ActivityRow, error) {
	var a ActivityRow
	var signupStart, startAt, endAt, deadline, closedAt, openedAt, sw, cmpAt pgtype.Timestamptz
	var lat, lng, cmpLat, cmpLng pgtype.Float8
	err := row.Scan(&a.ID, &a.TermID, &a.CollegeID, &a.OwnerID, &a.OwnerName, &a.CollegeName, &a.Title, &a.Campus, &a.Place, &a.Task, &a.Standard, &a.Notes, &a.Capacity,
		&signupStart, &startAt, &endAt, &deadline, &closedAt, &openedAt, &sw, &a.Status, &a.Reason, &a.CreatedAt, &a.UpdatedAt, &a.Version, &lat, &lng, &a.GeoRadiusM, &a.AttendanceMode, &a.CoverURL, &a.CompletionPhotoURL, &cmpAt, &a.CompletionPhotoPlace, &cmpLat, &cmpLng, &a.CompletionPhotoBy, &a.CompletionTraceCode, &a.CompletionPhotoSHA256, &a.AudienceScope, &a.AudienceTargets, &a.DraftAccounts, &a.Fences, &a.Leaders)
	if err != nil {
		return nil, err
	}
	if a.AudienceScope == "" {
		a.AudienceScope = "all"
	}
	if a.AudienceTargets == nil {
		a.AudienceTargets = []AudienceTarget{}
	}
	if a.AudienceScope == "class" {
		for i := range a.AudienceTargets {
			a.AudienceTargets[i].Label = classLabel(a.AudienceTargets[i].Label)
		}
	}
	a.SignupStart, a.StartAt, a.EndAt, a.Deadline, a.ClosedAt, a.OpenedAt, a.SwitchedOutAt = tsPtr(signupStart), tsPtr(startAt), tsPtr(endAt), tsPtr(deadline), tsPtr(closedAt), tsPtr(openedAt), tsPtr(sw)
	a.GeoLat, a.GeoLng = f8Ptr(lat), f8Ptr(lng)
	a.CompletionPhotoAt = tsPtr(cmpAt)
	a.CompletionPhotoLat, a.CompletionPhotoLng = f8Ptr(cmpLat), f8Ptr(cmpLng)
	a.AttendanceMode = attendanceModeOf(a.AttendanceMode)
	a.normalizeFences()
	return &a, nil
}

// normalizeFences 统一读模型：
//   - 有围栏行时按 sort_order 顺序对外，并保持 activities.geo_* 与首围栏兼容口径一致；
//   - 无围栏行但 geo_lat/geo_lng 非空（旧单点/迁移前活动）时合成一处兼容围栏（稳定 ID、名称取 place，空则“活动场地”）；
//   - 两者皆无（未配置的草稿）则为空数组。
func (a *ActivityRow) normalizeFences() {
	if a.Fences == nil {
		a.Fences = []Fence{}
	}
	if len(a.Fences) == 0 {
		if a.GeoLat != nil && a.GeoLng != nil {
			a.Fences = []Fence{{
				ID: legacyFenceID(a.ID), Name: placeOrFallback(a.Place),
				Lat: *a.GeoLat, Lng: *a.GeoLng, RadiusM: a.GeoRadiusM, SortOrder: 0,
			}}
		}
		return
	}
	first := a.Fences[0]
	lat, lng := first.Lat, first.Lng
	a.GeoLat, a.GeoLng, a.GeoRadiusM = &lat, &lng, first.RadiusM
}

// attendanceModeOf 归一化现场核验方式：qr=动态二维码，code=6 位现场码；缺省为 code。
func attendanceModeOf(mode string) string {
	if strings.TrimSpace(mode) == "qr" {
		return "qr"
	}
	return "code"
}

func f8Ptr(f pgtype.Float8) *float64 {
	if !f.Valid {
		return nil
	}
	v := f.Float64
	return &v
}

func int4Ptr(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func tsPtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

const activityFrom = `FROM activities a LEFT JOIN users ou ON ou.id=a.owner_id LEFT JOIN colleges col ON col.id=a.college_id`

func loadActivity(ctx context.Context, q DBTX, id string) (*ActivityRow, error) {
	row := q.QueryRow(ctx, `SELECT `+activityCols+` `+activityFrom+` WHERE a.id=$1`, id)
	a, err := scanActivity(row)
	if isNoRows(err) {
		return nil, nil
	}
	return a, err
}

func listActivities(ctx context.Context, q DBTX, where string, args ...any) ([]*ActivityRow, error) {
	rows, err := q.Query(ctx, `SELECT `+activityCols+` `+activityFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ActivityRow
	for rows.Next() {
		a, err := scanActivity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// activeEnrollmentCount 返回活动当前有效报名人数。
func activeEnrollmentCount(ctx context.Context, q DBTX, activityID string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='active'`, activityID).Scan(&n)
	return n, err
}

// enrollmentView 是某学生在某活动中的报名行摘要（用于活动 JSON 与状态回读）。
// Action 取最近一次动作：apply/withdraw/cancel/approve/reject/expire/release；
// 历史行 last_action 为空串时按空兼容读取。
type enrollmentView struct {
	State   string
	Action  string
	Version int
	Exists  bool
}

func enrollmentViewOf(ctx context.Context, q DBTX, activityID, studentID string) (enrollmentView, error) {
	var v enrollmentView
	err := q.QueryRow(ctx, `SELECT state,COALESCE(last_action,''),version FROM enrollments WHERE activity_id=$1 AND student_id=$2`, activityID, studentID).Scan(&v.State, &v.Action, &v.Version)
	if isNoRows(err) {
		return enrollmentView{}, nil
	}
	if err != nil {
		return enrollmentView{}, err
	}
	v.Exists = true
	return v, nil
}

// viewerEnrollmentView 仅对学生查看者读取本人报名行；其他角色无需也不应读取个人报名明细。
func viewerEnrollmentView(ctx context.Context, q DBTX, activityID string, viewer *User) (enrollmentView, error) {
	if viewer == nil || viewer.Role != RoleStudent {
		return enrollmentView{}, nil
	}
	return enrollmentViewOf(ctx, q, activityID, viewer.ID)
}

func activityVisibleTo(a *ActivityRow, u *User) bool {
	switch u.Role {
	case RoleHost:
		return a.OwnerID == u.ID
	case RoleAdmin:
		return u.managesCollege(a.CollegeID)
	case RoleAudit:
		return a.CollegeID == u.CollegeID && a.Status != "draft"
	case RoleStudent:
		return (!u.IsDemo || a.CollegeID == schoolOrg || a.CollegeID == u.CollegeID || a.isLeader(u.ID)) && a.Status != "draft"
	}
	return false
}

// buildActivityJSON 输出契约中的 Activity 结构，并附带少量只读派生字段。
// count 仅统计 state=active 的正式报名；pending 不计入名额，单独通过 pending_count 提供给带队人/管理员。
func buildActivityJSON(a *ActivityRow, viewer *User, count, pending int, enroll enrollmentView, now time.Time, loc *time.Location) map[string]any {
	joined := viewer != nil && viewer.Role == RoleStudent && enroll.State == "active"
	var es any
	if enroll.State != "" {
		es = enroll.State
	}
	pendingClose := a.Status == "published" && a.StartAt != nil && !now.Before(*a.StartAt)
	isStudent := viewer != nil && viewer.Role == RoleStudent
	fenceAdmin := make([]map[string]any, 0, len(a.Fences))
	fencePublic := make([]map[string]any, 0, len(a.Fences))
	for _, fc := range a.Fences {
		fenceAdmin = append(fenceAdmin, map[string]any{
			"id": fc.ID, "name": fc.Name, "lat": fc.Lat, "lng": fc.Lng, "radius_m": fc.RadiusM,
		})
		fencePublic = append(fencePublic, map[string]any{
			"id": fc.ID, "name": fc.Name, "radius_m": fc.RadiusM,
		})
	}
	out := map[string]any{
		"id":                      a.ID,
		"title":                   a.Title,
		"campus":                  a.Campus,
		"place":                   a.Place,
		"task":                    a.Task,
		"standard":                a.Standard,
		"notes":                   a.Notes,
		"capacity":                a.Capacity,
		"start_at":                FormatTimePtr(a.StartAt, loc),
		"end_at":                  FormatTimePtr(a.EndAt, loc),
		"signup_start":            FormatTimePtr(a.SignupStart, loc),
		"deadline":                FormatTimePtr(a.Deadline, loc),
		"status":                  a.Status,
		"count":                   count,
		"joined":                  joined,
		"version":                 a.Version,
		"reason":                  a.Reason,
		"closed_at":               FormatTimePtr(a.ClosedAt, loc),
		"owner_id":                a.OwnerID,
		"owner_name":              a.OwnerName,
		"college_id":              a.CollegeID,
		"college_name":            a.CollegeName,
		"term_id":                 a.TermID,
		"pending_close":           pendingClose,
		"has_leader":              len(a.Leaders) > 0,
		"can_import":              a.canImport(now),
		"can_open":                a.Status == "published" && a.StartAt != nil && a.EndAt != nil && !now.Before(*a.StartAt) && now.Before(*a.EndAt),
		"enrollment_state":        es,
		"geo_radius_m":            a.GeoRadiusM,
		"attendance_mode":         attendanceModeOf(a.AttendanceMode),
		"cover_url":               a.CoverURL,
		"completion_photo_url":    a.CompletionPhotoURL,
		"completion_photo_at":     FormatTimePtr(a.CompletionPhotoAt, loc),
		"completion_photo_place":  a.CompletionPhotoPlace,
		"completion_photo_by":     a.CompletionPhotoBy,
		"completion_trace_code":   a.CompletionTraceCode,
		"completion_photo_sha256": a.CompletionPhotoSHA256,
		"audience_scope":          a.AudienceScope,
		"audience_targets":        a.AudienceTargets,
		"audience_summary":        formatAudienceSummary(a.AudienceScope, a.AudienceTargets),
	}
	if isStudent {
		// 学生端仅获得可签到地点名称与半径，绝不下发精确坐标。
		out["fences"] = fencePublic
	} else {
		out["fences"] = fenceAdmin
	}
	if viewer != nil && a.canRunField(viewer) {
		// 带队人与管理员可读取待审数量（仅计 pending）；其他学生不可见。
		out["pending_count"] = pending
	}
	if viewer != nil && viewer.Role == RoleStudent {
		out["leading"] = a.isLeader(viewer.ID)
		var action any
		if enroll.Exists && enroll.Action != "" {
			action = enroll.Action
		}
		out["enrollment_action"] = action
		var version any
		if enroll.Exists {
			version = enroll.Version
		}
		out["enrollment_version"] = version
	}
	if viewer == nil || viewer.Role != RoleStudent {
		// 非学生视角没有本人报名行：按契约仍返回这两个字段并置 null。
		out["enrollment_action"] = nil
		out["enrollment_version"] = nil
		names := make([]string, 0, len(a.Leaders))
		for _, leader := range a.Leaders {
			names = append(names, leader.Name)
		}
		out["leader_name"] = strings.Join(names, "、")
		if viewer != nil && viewer.canPublish() {
			out["leaders"] = a.Leaders
			if a.Status == "draft" {
				out["pre_enroll_accounts"] = a.DraftAccounts
			}
		}
		// 精确场地坐标只对带队人与学院审核人可见；学生端只需知道围栏半径。
		out["geo_lat"] = a.GeoLat
		out["geo_lng"] = a.GeoLng
	}
	return out
}

// RecordRow 是 records 表的一行及展示所需的关联信息。
type RecordRow struct {
	ID, ActivityID, StudentID, TermID                         string
	Status, Completion, CompletionNote                        string
	Anomaly, CaseNote                                         string
	ProposedStart, ProposedEnd                                *time.Time
	VerifiedStart, VerifiedEnd                                *time.Time
	Evidence, Reason                                          string
	EvidenceImages                                            []string
	ActiveCaseID, CurrentDecisionID                           string
	Minutes, Revision, Version                                int
	CreatedAt, UpdatedAt                                      time.Time
	StudentName, ClassName, ClassID                           string
	ActivityTitle, ActivityStatus, ActivityOwnerID, CollegeID string
	ActStart, ActEnd, ClosedAt                                *time.Time
	InAt, OutAt                                               *time.Time
	DecAction, DecSource                                      string
	DecStart, DecEnd                                          *time.Time
	DecMinutes                                                int
	LastCaseID, LastCaseState                                 string
	History                                                   []HistoryEntry
	InGeo, OutGeo                                             *EventGeo
	ActGeoRadiusM                                             int
	GeoRejections                                             []GeoRejection
}

// EventGeo 是一次成功考勤事件上留存的定位校验结果（原始经纬度仅存库，不随 state 返回）。
// RadiusM/FenceID/FenceName/ToleranceM 为事件发生时的围栏快照；旧事件缺失时为 nil/空，不伪造。
type EventGeo struct {
	Status     string
	Lat, Lng   *float64
	AccuracyM  *float64
	DistanceM  *float64
	ToleranceM *float64
	RadiusM    *int
	FenceID    string
	FenceName  string
}

// GeoRejection 是一次被服务端拦截的定位/设备校验尝试。
type GeoRejection struct {
	At        time.Time
	Kind      string
	Result    string
	DistanceM *float64
	AccuracyM *float64
	RadiusM   int
	FenceID   string
	FenceName string
}

type HistoryEntry struct {
	At     time.Time
	Actor  string
	Action string
	Note   string
}

const recordCols = `r.id,r.activity_id,r.student_id,r.term_id,r.status,r.completion,r.completion_note,r.anomaly,r.case_note,
	r.proposed_start,r.proposed_end,r.verified_start,r.verified_end,r.evidence,r.reason,
	COALESCE(r.active_case_id,''),COALESCE(r.current_decision_id,''),r.minutes,r.revision,r.created_at,r.updated_at,r.version,
	u.name,COALESCE(c.name,''),COALESCE(u.class_id,''),
	a.title,a.status,a.owner_id,a.college_id,a.start_at,a.end_at,a.closed_at,
	tin.server_at,tout.server_at,
	COALESCE(d.action,''),COALESCE(d.source,''),d.start_at,d.end_at,COALESCE(d.minutes,0),
	COALESCE(lc.id,''),COALESCE(lc.state,''),
	tin.lat,tin.lng,tin.accuracy_m,tin.distance_m,COALESCE(tin.geo_status,''),COALESCE(tin.fence_id,''),COALESCE(tin.fence_name,''),tin.radius_m,tin.tolerance_m,
	tout.lat,tout.lng,tout.accuracy_m,tout.distance_m,COALESCE(tout.geo_status,''),COALESCE(tout.fence_id,''),COALESCE(tout.fence_name,''),tout.radius_m,tout.tolerance_m,
	a.geo_radius_m,COALESCE(r.evidence_images,'[]'::jsonb)`

const recordFrom = `FROM records r
	JOIN users u ON u.id=r.student_id
	LEFT JOIN classes c ON c.id=u.class_id
	JOIN activities a ON a.id=r.activity_id
	LEFT JOIN attendance_events tin ON tin.record_id=r.id AND tin.kind='in'
	LEFT JOIN attendance_events tout ON tout.record_id=r.id AND tout.kind='out'
	LEFT JOIN decisions d ON d.id=r.current_decision_id
	LEFT JOIN LATERAL (SELECT cs.id, cs.state FROM cases cs WHERE cs.record_id=r.id ORDER BY cs.created_at DESC, cs.id DESC LIMIT 1) lc ON true`

func scanRecord(row interface{ Scan(...any) error }) (*RecordRow, error) {
	var r RecordRow
	var ps, pe, vs, ve, as, ae, ca, tin, tout, ds, de pgtype.Timestamptz
	var inLat, inLng, inAcc, inDist, inTol, outLat, outLng, outAcc, outDist, outTol pgtype.Float8
	var inGeo, outGeo, inFenceID, inFenceName, outFenceID, outFenceName string
	var inRadius, outRadius pgtype.Int4
	var evImgsRaw []byte
	err := row.Scan(&r.ID, &r.ActivityID, &r.StudentID, &r.TermID, &r.Status, &r.Completion, &r.CompletionNote, &r.Anomaly, &r.CaseNote,
		&ps, &pe, &vs, &ve, &r.Evidence, &r.Reason,
		&r.ActiveCaseID, &r.CurrentDecisionID, &r.Minutes, &r.Revision, &r.CreatedAt, &r.UpdatedAt, &r.Version,
		&r.StudentName, &r.ClassName, &r.ClassID,
		&r.ActivityTitle, &r.ActivityStatus, &r.ActivityOwnerID, &r.CollegeID, &as, &ae, &ca,
		&tin, &tout,
		&r.DecAction, &r.DecSource, &ds, &de, &r.DecMinutes,
		&r.LastCaseID, &r.LastCaseState,
		&inLat, &inLng, &inAcc, &inDist, &inGeo, &inFenceID, &inFenceName, &inRadius, &inTol,
		&outLat, &outLng, &outAcc, &outDist, &outGeo, &outFenceID, &outFenceName, &outRadius, &outTol,
		&r.ActGeoRadiusM, &evImgsRaw)
	if len(evImgsRaw) > 0 {
		_ = json.Unmarshal(evImgsRaw, &r.EvidenceImages)
	}
	if r.EvidenceImages == nil {
		r.EvidenceImages = []string{}
	}
	if err != nil {
		return nil, err
	}
	r.ProposedStart, r.ProposedEnd, r.VerifiedStart, r.VerifiedEnd = tsPtr(ps), tsPtr(pe), tsPtr(vs), tsPtr(ve)
	r.ActStart, r.ActEnd, r.ClosedAt = tsPtr(as), tsPtr(ae), tsPtr(ca)
	r.InAt, r.OutAt = tsPtr(tin), tsPtr(tout)
	r.DecStart, r.DecEnd = tsPtr(ds), tsPtr(de)
	r.InGeo = &EventGeo{Status: eventGeoStatus(inGeo), Lat: f8Ptr(inLat), Lng: f8Ptr(inLng), AccuracyM: f8Ptr(inAcc), DistanceM: f8Ptr(inDist),
		ToleranceM: f8Ptr(inTol), RadiusM: int4Ptr(inRadius), FenceID: inFenceID, FenceName: inFenceName}
	r.OutGeo = &EventGeo{Status: eventGeoStatus(outGeo), Lat: f8Ptr(outLat), Lng: f8Ptr(outLng), AccuracyM: f8Ptr(outAcc), DistanceM: f8Ptr(outDist),
		ToleranceM: f8Ptr(outTol), RadiusM: int4Ptr(outRadius), FenceID: outFenceID, FenceName: outFenceName}
	r.History = []HistoryEntry{}
	r.GeoRejections = []GeoRejection{}
	return &r, nil
}

func loadRecord(ctx context.Context, q DBTX, id string) (*RecordRow, error) {
	row := q.QueryRow(ctx, `SELECT `+recordCols+` `+recordFrom+` WHERE r.id=$1`, id)
	r, err := scanRecord(row)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.History, err = loadHistory(ctx, q, []string{r.ID})
	if err != nil {
		return nil, err
	}
	rej, err := loadGeoRejectionsMap(ctx, q, []string{r.ID})
	if err != nil {
		return nil, err
	}
	if r.GeoRejections = rej[r.ID]; r.GeoRejections == nil {
		r.GeoRejections = []GeoRejection{}
	}
	return r, nil
}

func loadRecords(ctx context.Context, q DBTX, where string, args ...any) ([]*RecordRow, error) {
	rows, err := q.Query(ctx, `SELECT `+recordCols+` `+recordFrom+` WHERE `+where+` ORDER BY r.created_at, r.id`, args...)
	if err != nil {
		return nil, err
	}
	var list []*RecordRow
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}
	ids := make([]string, len(list))
	for i, r := range list {
		ids[i] = r.ID
	}
	hm, err := loadHistoryMap(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	rejMap, err := loadGeoRejectionsMap(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if h, ok := hm[r.ID]; ok {
			r.History = h
		}
		if rj, ok := rejMap[r.ID]; ok {
			r.GeoRejections = rj
		} else {
			r.GeoRejections = []GeoRejection{}
		}
	}
	return list, nil
}

func eventGeoStatus(s string) string {
	if s == "" {
		return "unrecorded"
	}
	return s
}

// loadGeoRejectionsMap 按记录加载定位/设备校验被拦截的尝试（新到旧）。
func loadGeoRejectionsMap(ctx context.Context, q DBTX, ids []string) (map[string][]GeoRejection, error) {
	out := map[string][]GeoRejection{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT record_id,at,kind,result,distance_m,accuracy_m,radius_m,COALESCE(fence_id,''),COALESCE(fence_name,'') FROM geo_rejections WHERE record_id = ANY($1) ORDER BY at DESC, id DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var g GeoRejection
		var dist, acc pgtype.Float8
		if err := rows.Scan(&rid, &g.At, &g.Kind, &g.Result, &dist, &acc, &g.RadiusM, &g.FenceID, &g.FenceName); err != nil {
			return nil, err
		}
		g.DistanceM, g.AccuracyM = f8Ptr(dist), f8Ptr(acc)
		out[rid] = append(out[rid], g)
	}
	return out, rows.Err()
}

// eventGeoJSON 输出记录的定位快照：radius_m 优先用事件快照，旧事件缺失快照时回退活动当前半径口径（兼容）；
// fence_id 恒输出（旧事件为空串），fence_name 仅在事件确实留存名称时输出，绝不伪造名称。
func eventGeoJSON(g *EventGeo, fallbackRadius int) any {
	if g == nil {
		return nil
	}
	radius := fallbackRadius
	if g.RadiusM != nil {
		radius = *g.RadiusM
	}
	m := map[string]any{"status": g.Status, "radius_m": radius, "fence_id": g.FenceID}
	if g.DistanceM != nil {
		m["distance_m"] = round1(*g.DistanceM)
	}
	if g.AccuracyM != nil {
		m["accuracy_m"] = round1(*g.AccuracyM)
	}
	if g.FenceName != "" {
		m["fence_name"] = g.FenceName
	}
	return m
}

func loadHistory(ctx context.Context, q DBTX, ids []string) ([]HistoryEntry, error) {
	m, err := loadHistoryMap(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []HistoryEntry{}, nil
	}
	if h, ok := m[ids[0]]; ok {
		return h, nil
	}
	return []HistoryEntry{}, nil
}

func loadHistoryMap(ctx context.Context, q DBTX, ids []string) (map[string][]HistoryEntry, error) {
	out := map[string][]HistoryEntry{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT record_id,at,actor,action,note FROM record_history WHERE record_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var h HistoryEntry
		if err := rows.Scan(&rid, &h.At, &h.Actor, &h.Action, &h.Note); err != nil {
			return nil, err
		}
		out[rid] = append(out[rid], h)
	}
	return out, rows.Err()
}

// suggestedMinutes 计算记录当前的“建议分钟”（按核实区间优先、原始扫码其次，需已完成）。
func suggestedMinutes(r *RecordRow) int {
	if r.Status == "active" || r.Status == "rejected" {
		return 0
	}
	if r.Completion != "done" || r.ActStart == nil || r.ActEnd == nil {
		return 0
	}
	if r.VerifiedStart != nil && r.VerifiedEnd != nil {
		s, e, ok := EffectiveInterval(*r.VerifiedStart, *r.VerifiedEnd, *r.ActStart, *r.ActEnd, r.ClosedAt)
		if !ok {
			return 0
		}
		return EffectiveMinutes(s, e)
	}
	if r.InAt != nil && r.OutAt != nil {
		s, e, ok := EffectiveInterval(*r.InAt, *r.OutAt, *r.ActStart, *r.ActEnd, r.ClosedAt)
		if !ok {
			return 0
		}
		return EffectiveMinutes(s, e)
	}
	return 0
}

func buildRecordJSON(r *RecordRow, loc *time.Location) map[string]any {
	hist := make([]map[string]any, 0, len(r.History))
	for _, h := range r.History {
		hist = append(hist, map[string]any{
			"at":     FormatTime(h.At, loc),
			"actor":  h.Actor,
			"action": h.Action,
			"note":   h.Note,
		})
	}
	caseID := r.ActiveCaseID
	if caseID == "" {
		caseID = r.LastCaseID
	}
	var caseIDVal any
	if caseID != "" {
		caseIDVal = caseID
	}
	var decIDVal any
	if r.CurrentDecisionID != "" {
		decIDVal = r.CurrentDecisionID
	}
	timeSource := ""
	if r.DecAction == "approve" {
		timeSource = r.DecSource
	}
	rejs := make([]map[string]any, 0, minInt(len(r.GeoRejections), 5))
	for i, g := range r.GeoRejections {
		if i >= 5 {
			break
		}
		item := map[string]any{"at": FormatTime(g.At, loc), "kind": g.Kind, "result": g.Result}
		if g.DistanceM != nil {
			item["distance_m"] = round1(*g.DistanceM)
		}
		if g.AccuracyM != nil {
			item["accuracy_m"] = round1(*g.AccuracyM)
		}
		if g.RadiusM > 0 {
			item["radius_m"] = g.RadiusM
		}
		if g.FenceID != "" {
			item["fence_id"] = g.FenceID
		}
		if g.FenceName != "" {
			item["fence_name"] = g.FenceName
		}
		rejs = append(rejs, item)
	}
	var geoIn, geoOut any
	if r.InAt != nil {
		geoIn = eventGeoJSON(r.InGeo, r.ActGeoRadiusM)
	}
	if r.OutAt != nil {
		geoOut = eventGeoJSON(r.OutGeo, r.ActGeoRadiusM)
	}
	return map[string]any{
		"id":                  r.ID,
		"activity_id":         r.ActivityID,
		"geo_in":              geoIn,
		"geo_out":             geoOut,
		"geo_radius_m":        r.ActGeoRadiusM,
		"geo_rejections":      rejs,
		"geo_rejection_count": len(r.GeoRejections),
		"student_id":          r.StudentID,
		"name":                r.StudentName,
		"class_name":          classLabel(r.ClassName),
		"in_at":               FormatTimePtr(r.InAt, loc),
		"out_at":              FormatTimePtr(r.OutAt, loc),
		"completion":          r.Completion,
		"completion_note":     r.CompletionNote,
		"status":              r.Status,
		"suggested":           suggestedMinutes(r),
		"has_effective":       r.DecAction == "approve",
		"minutes":             r.Minutes,
		"version":             r.Version,
		"case_note":           r.CaseNote,
		"proposed_start":      FormatTimePtr(r.ProposedStart, loc),
		"proposed_end":        FormatTimePtr(r.ProposedEnd, loc),
		"verified_start":      FormatTimePtr(r.VerifiedStart, loc),
		"verified_end":        FormatTimePtr(r.VerifiedEnd, loc),
		"evidence":            r.Evidence,
		"evidence_images":     r.EvidenceImages,
		"reason":              r.Reason,
		"history":             hist,
		"anomaly":             r.Anomaly,
		"activity_title":      r.ActivityTitle,
		"activity_status":     r.ActivityStatus,
		"case_id":             caseIDVal,
		"case_state":          r.LastCaseState,
		"decision_id":         decIDVal,
		"revision":            r.Revision,
		"effective_start":     FormatTimePtr(r.DecStart, loc),
		"effective_end":       FormatTimePtr(r.DecEnd, loc),
		"time_source":         timeSource,
		"activity_start_at":   FormatTimePtr(r.ActStart, loc),
		"activity_end_at":     FormatTimePtr(r.ActEnd, loc),
	}
}

// StudentRow 是名册中的一名学生及其本学期学分状态。
type StudentRow struct {
	ID, Name, ClassName, ClassID, Account, CollegeID, StudentNo string
	IsDemo                                                      bool
	Minutes                                                     int
	Credit                                                      string
	Version                                                     int
	CreditHundredths                                            int
	TermID                                                      string
}

func buildStudentJSON(s *StudentRow) map[string]any {
	return map[string]any{
		"id":         s.ID,
		"name":       s.Name,
		"class_name": classLabel(s.ClassName), "class_id": s.ClassID, "college_id": s.CollegeID, "is_demo": s.IsDemo,
		"minutes": s.Minutes,
		"credit":  s.Credit,
		"version": s.Version,
	}
}

func loadRosterStudents(ctx context.Context, q DBTX, term *Term, operator *User) ([]*StudentRow, error) {
	extra, err := delegatedColleges(ctx, q, operator, term)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT u.id,u.name,COALESCE(c.name,''),COALESCE(u.class_id,''),COALESCE(st.minutes_total,0),COALESCE(st.credit_state,'below'),COALESCE(st.version,1),COALESCE(st.credit_hundredths,0),$1,u.account,u.college_id,u.is_demo,u.student_no
		FROM enabled_users u
		LEFT JOIN classes c ON c.id=u.class_id
		LEFT JOIN students_term st ON st.student_id=u.id AND st.term_id=$1
		WHERE u.role='student' AND ($5 OR u.college_id=$2 OR (NOT u.is_demo AND u.college_id=ANY($3))) AND ($4 OR NOT u.is_demo)
 ORDER BY c.sort NULLS LAST, u.class_id, u.id`, term.ID, operator.CollegeID, extra, term.IsDemo, operator.schoolAdmin())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*StudentRow
	for rows.Next() {
		var s StudentRow
		if err := rows.Scan(&s.ID, &s.Name, &s.ClassName, &s.ClassID, &s.Minutes, &s.Credit, &s.Version, &s.CreditHundredths, &s.TermID, &s.Account, &s.CollegeID, &s.IsDemo, &s.StudentNo); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

func loadStudentsByEnrollment(ctx context.Context, q DBTX, termID, hostID string) ([]*StudentRow, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT u.id,u.name,COALESCE(c.name,''),COALESCE(u.class_id,''),
		COALESCE(st.minutes_total,0),COALESCE(st.credit_state,'below'),COALESCE(st.version,1),COALESCE(st.credit_hundredths,0),$1
		FROM users u
		JOIN enrollments e ON e.student_id=u.id AND e.state='active'
		JOIN activities a ON a.id=e.activity_id
		LEFT JOIN classes c ON c.id=u.class_id
		LEFT JOIN students_term st ON st.student_id=u.id AND st.term_id=$1
		WHERE a.owner_id=$2 AND a.term_id=$1 AND u.role='student'
		ORDER BY 4, 1`, termID, hostID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*StudentRow
	for rows.Next() {
		var s StudentRow
		if err := rows.Scan(&s.ID, &s.Name, &s.ClassName, &s.ClassID, &s.Minutes, &s.Credit, &s.Version, &s.CreditHundredths, &s.TermID); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

func loadStudentRow(ctx context.Context, q DBTX, termID, studentID string) (*StudentRow, error) {
	var s StudentRow
	err := q.QueryRow(ctx, `SELECT u.id,u.name,COALESCE(c.name,''),COALESCE(u.class_id,''),
		COALESCE(st.minutes_total,0),COALESCE(st.credit_state,'below'),COALESCE(st.version,1),COALESCE(st.credit_hundredths,0),$1,u.student_no
		FROM users u LEFT JOIN classes c ON c.id=u.class_id
		LEFT JOIN students_term st ON st.student_id=u.id AND st.term_id=$1
		WHERE u.id=$2 AND u.role='student'`, termID, studentID).
		Scan(&s.ID, &s.Name, &s.ClassName, &s.ClassID, &s.Minutes, &s.Credit, &s.Version, &s.CreditHundredths, &s.TermID, &s.StudentNo)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// recordVisibleTo 根据角色判断记录可见性。
func recordVisibleTo(r *RecordRow, u *User) bool {
	switch u.Role {
	case RoleStudent:
		return r.StudentID == u.ID
	case RoleHost:
		return r.ActivityOwnerID == u.ID
	case RoleAudit, RoleAdmin:
		return u.managesCollege(r.CollegeID)
	}
	return false
}

func placeholders(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(parts, ",")
}
