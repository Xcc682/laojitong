package app

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type activityInput struct {
	Title             *string           `json:"title"`
	Campus            *string           `json:"campus"`
	Place             *string           `json:"place"`
	Task              *string           `json:"task"`
	Standard          *string           `json:"standard"`
	Notes             *string           `json:"notes"`
	Capacity          *int              `json:"capacity"`
	StartAt           *string           `json:"start_at"`
	EndAt             *string           `json:"end_at"`
	SignupStart       *string           `json:"signup_start"`
	LeaderAccounts    *[]string         `json:"leader_accounts"`
	Deadline          *string           `json:"deadline"`
	Publish           *bool             `json:"publish"`
	Version           *int              `json:"version"`
	GeoLat            *float64          `json:"geo_lat"`
	GeoLng            *float64          `json:"geo_lng"`
	GeoRadiusM        *int              `json:"geo_radius_m"`
	Fences            *[]fenceInput     `json:"fences"`
	AttendanceMode    *string           `json:"attendance_mode"`
	CoverURL          *string           `json:"cover_url"`
	AudienceScope     *string           `json:"audience_scope"`
	AudienceTargets   *[]AudienceTarget `json:"audience_targets"`
	PreEnrollAccounts *[]string         `json:"pre_enroll_accounts"`

	// nulls 记录请求体中显式传 null 的键，
	// 用于区分“未传（保持原值）”与“传 null/空串（清空）”，主要服务于草稿编辑。
	nulls map[string]bool `json:"-"`
}

// UnmarshalJSON 保留原字段解析，同时记录显式 null 键，避免 pointer 字段把 null 当成未传。
func (in *activityInput) UnmarshalJSON(b []byte) error {
	type plain activityInput
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*in = activityInput(p)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	in.nulls = map[string]bool{}
	for k, v := range raw {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			in.nulls[k] = true
		}
	}
	return nil
}

func (in *activityInput) fieldNull(key string) bool { return in.nulls != nil && in.nulls[key] }

// leaderAccounts 返回本次请求是否显式提供了带队名单：数组为空或 null 视为清空，未传视为保持原值。
func (in *activityInput) leaderAccounts() (accounts []string, provided bool) {
	if in.LeaderAccounts != nil {
		return *in.LeaderAccounts, true
	}
	if in.fieldNull("leader_accounts") {
		return []string{}, true
	}
	return nil, false
}

// timeField 解析时间字段：未传返回 present=false；null、空串返回 present=true 且值为 nil（清空）。
func (in *activityInput) timeField(field string, p *string, loc *time.Location) (*time.Time, bool, *APIError) {
	if p != nil {
		t, e := parseTimeField(field, p, loc)
		return t, true, e
	}
	if in.fieldNull(field) {
		return nil, true, nil
	}
	return nil, false, nil
}

type actFields struct {
	Title, Campus, Place, Task, Standard, Notes string
	Capacity                                    int
	SignupStart, StartAt, EndAt, Deadline       *time.Time
	GeoLat, GeoLng                              *float64
	GeoRadiusM                                  int
	AttendanceMode                              string
	CoverURL                                    string
	AudienceScope                               string
	AudienceTargets                             []AudienceTarget
	Fences                                      []Fence
	FenceErr                                    *APIError
	FencesStrict                                bool // 本次请求显式提交了 fences 数组：名称长度等按 1–30 严格校验
}

func fieldsOf(a *ActivityRow) actFields {
	return actFields{Title: a.Title, Campus: a.Campus, Place: a.Place, Task: a.Task, Standard: a.Standard, Notes: a.Notes,
		Capacity: a.Capacity, SignupStart: a.SignupStart, StartAt: a.StartAt, EndAt: a.EndAt, Deadline: a.Deadline,
		GeoLat: a.GeoLat, GeoLng: a.GeoLng, GeoRadiusM: a.GeoRadiusM, AttendanceMode: attendanceModeOf(a.AttendanceMode),
		CoverURL: a.CoverURL, AudienceScope: a.AudienceScope, AudienceTargets: a.AudienceTargets, Fences: a.Fences}
}

func parseTimeField(field string, p *string, loc *time.Location) (*time.Time, *APIError) {
	if p == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*p)
	if s == "" {
		return nil, nil
	}
	t, ok := ParseTimeIn(s, loc)
	if !ok {
		return nil, errValidation(field, "时间格式不正确，应为 ISO8601（例如 2026-12-23T14:00:00+08:00）")
	}
	return &t, nil
}

func applyActInput(f *actFields, in *activityInput, loc *time.Location) *APIError {
	if in.Title != nil {
		f.Title = strings.TrimSpace(*in.Title)
	} else if in.fieldNull("title") {
		f.Title = ""
	}
	if in.Campus != nil {
		f.Campus = strings.TrimSpace(*in.Campus)
	} else if in.fieldNull("campus") {
		f.Campus = ""
	}
	if in.Place != nil {
		f.Place = strings.TrimSpace(*in.Place)
	} else if in.fieldNull("place") {
		f.Place = ""
	}
	if in.Task != nil {
		f.Task = strings.TrimSpace(*in.Task)
	} else if in.fieldNull("task") {
		f.Task = ""
	}
	if in.Standard != nil {
		f.Standard = strings.TrimSpace(*in.Standard)
	} else if in.fieldNull("standard") {
		f.Standard = ""
	}
	if in.Notes != nil {
		f.Notes = strings.TrimSpace(*in.Notes)
	} else if in.fieldNull("notes") {
		f.Notes = ""
	}
	if in.CoverURL != nil {
		u := strings.TrimSpace(*in.CoverURL)
		if u != "" && !validCoverURL(u) {
			return errValidation("cover_url", "活动照片地址格式不正确")
		}
		f.CoverURL = u
	} else if in.fieldNull("cover_url") {
		f.CoverURL = ""
	}
	if in.AudienceScope != nil || in.AudienceTargets != nil {
		sc := f.AudienceScope
		if in.AudienceScope != nil {
			sc = *in.AudienceScope
		}
		tgts := f.AudienceTargets
		if in.AudienceTargets != nil {
			tgts = *in.AudienceTargets
		}
		nsc, ntgts, aerr := normalizeAudience(sc, tgts)
		if aerr != nil {
			return aerr
		}
		f.AudienceScope = nsc
		f.AudienceTargets = ntgts
	}
	if in.Capacity != nil {
		f.Capacity = *in.Capacity
	} else if in.fieldNull("capacity") {
		f.Capacity = 0
	}
	if t, present, e := in.timeField("start_at", in.StartAt, loc); e != nil {
		return e
	} else if present {
		f.StartAt = t
	}
	if t, present, e := in.timeField("end_at", in.EndAt, loc); e != nil {
		return e
	} else if present {
		f.EndAt = t
	}
	if t, present, e := in.timeField("signup_start", in.SignupStart, loc); e != nil {
		return e
	} else if present {
		f.SignupStart = t
	}
	if t, present, e := in.timeField("deadline", in.Deadline, loc); e != nil {
		return e
	} else if present {
		f.Deadline = t
	}
	if in.GeoLat != nil {
		v := *in.GeoLat
		f.GeoLat = &v
	} else if in.fieldNull("geo_lat") {
		f.GeoLat = nil
	}
	if in.GeoLng != nil {
		v := *in.GeoLng
		f.GeoLng = &v
	} else if in.fieldNull("geo_lng") {
		f.GeoLng = nil
	}
	if in.GeoRadiusM != nil {
		f.GeoRadiusM = *in.GeoRadiusM
	}
	if in.AttendanceMode != nil {
		v := strings.TrimSpace(*in.AttendanceMode)
		if v == "" {
			v = "code"
		}
		f.AttendanceMode = v
	}
	return nil
}

func validAttendanceMode(mode string) bool {
	return mode == "code" || mode == "qr"
}

// validateFencePlan 与 validateAttendanceMode 的调用顺序保持原 geo_* 字段 → attendance_mode 的顺序。

func timeWithinTerm(t time.Time, term *Term, loc *time.Location) bool {
	if term == nil {
		return true
	}
	d := localDate(t, loc)
	return d >= term.StartDate && d <= term.EndDate
}

// validateDraftTimes 校验草稿中已填时间字段：缺项允许，但已填值须满足先后、同日与学期范围。
func validateDraftTimes(f *actFields, term *Term, loc *time.Location) *APIError {
	if f.SignupStart != nil && f.Deadline != nil && !f.SignupStart.Before(*f.Deadline) {
		return errValidation("signup_start", "报名开始时间须早于报名结束时间")
	}
	if f.Deadline != nil && f.StartAt != nil && f.Deadline.After(*f.StartAt) {
		return errValidation("deadline", "报名截止时间不得晚于计划开始时间")
	}
	if f.StartAt != nil && f.EndAt != nil {
		if !f.StartAt.Before(*f.EndAt) {
			return errValidation("end_at", "计划结束时间必须晚于计划开始时间")
		}
		if localDate(*f.StartAt, loc) != localDate(*f.EndAt, loc) {
			return errValidation("end_at", "场次须在同一天内完成（开始与结束为同一自然日）")
		}
	}
	if f.StartAt != nil && !timeWithinTerm(*f.StartAt, term, loc) {
		return errValidation("start_at", "场次日期须在本学期 %s 至 %s 之内", term.StartDate, term.EndDate)
	}
	if f.StartAt == nil && f.EndAt != nil && !timeWithinTerm(*f.EndAt, term, loc) {
		return errValidation("end_at", "场次日期须在本学期 %s 至 %s 之内", term.StartDate, term.EndDate)
	}
	return nil
}

// validateDraft 草稿允许缺项，校验已填内容的长度、容量、时间关系与围栏范围。
func validateDraft(f *actFields, term *Term, loc *time.Location) *APIError {
	if n := utf8.RuneCountInString(f.Title); n > 40 || (f.Title != "" && n < 2) {
		return errValidation("title", "活动名称须为 2–40 个字")
	}
	if utf8.RuneCountInString(f.Campus) > 40 {
		return errValidation("campus", "校区不能超过 40 个字")
	}
	if utf8.RuneCountInString(f.Place) > 100 {
		return errValidation("place", "集合点不能超过 100 个字")
	}
	if utf8.RuneCountInString(f.Task) > 1000 {
		return errValidation("task", "活动介绍不能超过 1000 个字")
	}
	if utf8.RuneCountInString(f.Standard) > 500 {
		return errValidation("standard", "完成标准不能超过 500 个字")
	}
	if utf8.RuneCountInString(f.Notes) > 500 {
		return errValidation("notes", "补充说明不能超过 500 个字")
	}
	if f.Capacity < 0 || f.Capacity > 500 {
		return errValidation("capacity", "名额须为 1–500 的整数")
	}
	if aerr := validateDraftTimes(f, term, loc); aerr != nil {
		return aerr
	}
	if aerr := validateFencePlan(f, false); aerr != nil {
		return aerr
	}
	if aerr := validateAttendanceMode(f); aerr != nil {
		return aerr
	}
	if f.AudienceScope != "" && f.AudienceScope != "all" && len(f.AudienceTargets) == 0 {
		return errValidation("audience_targets", "请选择至少一个发布对象")
	}
	return nil
}

// validatePublish 发布时的完整校验：四条发布路径共用同一口径。
// 四时间点须齐全且 signup_start < deadline <= start_at < end_at；活动同日、学期内；报名截止晚于服务器当前时间；至少一名带队人。
func validatePublish(f *actFields, leaderCount int, now time.Time, term *Term, loc *time.Location) *APIError {
	if n := utf8.RuneCountInString(f.Title); n < 2 || n > 40 {
		return errValidation("title", "活动名称须为 2–40 个字")
	}
	if f.Campus == "" || utf8.RuneCountInString(f.Campus) > 40 {
		return errValidation("campus", "请选择校区")
	}
	if f.Place == "" || utf8.RuneCountInString(f.Place) > 100 {
		return errValidation("place", "请填写集合点（不超过 100 个字）")
	}
	if f.Capacity < 1 || f.Capacity > 500 {
		return errValidation("capacity", "名额须为 1–500 的整数")
	}
	if leaderCount < 1 {
		return errValidation("leader_accounts", "请至少选择一名带队人")
	}
	if f.StartAt == nil {
		return errValidation("start_at", "请填写计划开始时间")
	}
	if f.EndAt == nil {
		return errValidation("end_at", "请填写计划结束时间")
	}
	if f.SignupStart == nil {
		return errValidation("signup_start", "请填写报名开始时间")
	}
	if f.Deadline == nil {
		return errValidation("deadline", "请填写报名截止时间")
	}
	if !f.StartAt.Before(*f.EndAt) {
		return errValidation("end_at", "计划结束时间必须晚于计划开始时间")
	}
	if localDate(*f.StartAt, loc) != localDate(*f.EndAt, loc) {
		return errValidation("end_at", "场次须在同一天内完成（开始与结束为同一自然日）")
	}
	if !timeWithinTerm(*f.StartAt, term, loc) {
		return errValidation("start_at", "场次日期须在本学期 %s 至 %s 之内", term.StartDate, term.EndDate)
	}
	if !f.SignupStart.Before(*f.Deadline) {
		return errValidation("signup_start", "报名开始时间须早于报名结束时间")
	}
	if f.Deadline.After(*f.StartAt) {
		return errValidation("deadline", "报名截止时间不得晚于计划开始时间")
	}
	if !now.Before(*f.Deadline) {
		return errValidation("deadline", "报名截止时间必须晚于当前时间")
	}
	if f.Task == "" || utf8.RuneCountInString(f.Task) > 1000 {
		return errValidation("task", "请填写活动介绍（不超过 1000 个字）")
	}
	if utf8.RuneCountInString(f.Standard) > 500 {
		return errValidation("standard", "完成标准不能超过 500 个字")
	}
	if utf8.RuneCountInString(f.Notes) > 500 {
		return errValidation("notes", "补充说明不能超过 500 个字")
	}
	if aerr := validateFencePlan(f, true); aerr != nil {
		return aerr
	}
	if aerr := validateAttendanceMode(f); aerr != nil {
		return aerr
	}
	if f.AudienceScope != "" && f.AudienceScope != "all" && len(f.AudienceTargets) == 0 {
		return errValidation("audience_targets", "请选择至少一个发布对象")
	}
	return nil
}

// createActivity：POST /activities
func (a *App) createActivity(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可创建活动")
	}
	var in activityInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	id := newID("A")
	f := &actFields{GeoRadiusM: DefaultGeoRadiusM, AttendanceMode: "code", AudienceScope: "all", AudienceTargets: []AudienceTarget{}}
	if aerr := applyActInput(f, &in, a.Loc); aerr != nil {
		return nil, aerr
	}
	publish := in.Publish != nil && *in.Publish
	rawAccounts, _ := in.leaderAccounts()
	// 先解析并校验带队人身份（草稿也只做身份校验；冲突在发布时统一检查）。
	members, err := resolveTeam(w, rawAccounts, "leader_accounts")
	if err != nil {
		return nil, err
	}
	students := memberIDs(members)
	// 解析围栏（fences 优先；旧 geo_* 仅在显式改动时按单围栏兼容；都未改则保持）。
	plan := resolveFences(&in, nil, id, f, publish)
	f.FenceErr = plan.Err
	if publish {
		if aerr := validatePublish(f, len(members), w.now, term, a.Loc); aerr != nil {
			return nil, aerr
		}
	} else {
		if aerr := validateDraft(f, term, a.Loc); aerr != nil {
			return nil, aerr
		}
	}
	// 锁顺序：按 student_id 升序锁 students_term → 写入/锁定活动行 → 检查冲突 → 写名单。
	var accounts []string
	if in.PreEnrollAccounts != nil {
		accounts = *in.PreEnrollAccounts
	}
	var participants *importPlan
	if publish {
		participants, err = prepareImport(w, term.ID, students, accounts)
	} else {
		err = lockTeamStudents(w, term.ID, students)
	}
	if err != nil {
		return nil, err
	}
	status := "draft"
	if publish {
		status = "published"
	}
	now := w.now
	_, err = w.tx.Exec(w.ctx(), `INSERT INTO activities(id,term_id,college_id,owner_id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status,created_at,updated_at,version,geo_lat,geo_lng,geo_radius_m,attendance_mode,signup_start,cover_url,audience_scope,audience_targets)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16,1,$17,$18,$19,$20,$21,$22,$23,$24::jsonb)`,
		id, term.ID, w.user.CollegeID, w.user.ID, f.Title, f.Campus, f.Place, f.Task, f.Standard, f.Notes, f.Capacity, f.StartAt, f.EndAt, f.Deadline, status, now, f.GeoLat, f.GeoLng, f.GeoRadiusM, f.AttendanceMode, f.SignupStart, f.CoverURL, f.AudienceScope, marshalAudienceTargets(f.AudienceTargets))
	if err != nil {
		return nil, err
	}
	if err := writeFences(w.ctx(), w.tx, id, plan.Fences, now); err != nil {
		return nil, err
	}
	if publish && len(members) > 0 {
		if err := checkTeamConflicts(w, id, f.Title, *f.StartAt, *f.EndAt, members, "leader_accounts"); err != nil {
			return nil, err
		}
	}
	if err := writeTeam(w, id, students); err != nil {
		return nil, err
	}
	var imported *importResult
	activeCnt := 0
	if !publish {
		if err = saveDraftAccounts(w, id, accounts); err != nil {
			return nil, err
		}
	}
	if participants != nil {
		createdAct, err := loadActivity(w.ctx(), w.tx, id)
		if err != nil {
			return nil, err
		}
		imported, err = a.importParticipantsTx(w, createdAct, participants)
		if err != nil {
			return nil, err
		}
		activeCnt = imported.Count
	}
	w.audit("activity_create", "activity", id, map[string]any{"status": status, "title": f.Title, "leaders": students, "fence_count": len(plan.Fences), "audience_scope": f.AudienceScope})
	if len(students) > 0 {
		w.audit("activity_leader", "activity", id, map[string]any{"from": []string{}, "to": students, "added": students, "removed": []string{}})
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	resp := map[string]any{"ok": true, "id": id, "version": act.Version, "activity": buildActivityJSON(act, w.user, activeCnt, 0, enrollmentView{}, now, a.Loc)}
	if imported != nil {
		resp["import_result"] = imported
	}
	return resp, nil
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// tripStr 返回字段最终值及是否相对当前值发生变化（支持显式 null 清空）。
func tripStr(p *string, isNull bool, cur string) (string, bool) {
	if p != nil {
		v := strings.TrimSpace(*p)
		return v, v != cur
	}
	if isNull {
		return "", cur != ""
	}
	return cur, false
}

func tripInt(p *int, isNull bool, cur int) (int, bool) {
	if p != nil {
		return *p, *p != cur
	}
	if isNull {
		return 0, cur != 0
	}
	return cur, false
}

// patchActivity：PATCH /activities/:id（乐观锁 version；发布后仅备注与现场设置可改）
func (a *App) patchActivity(w *writeCtx) (any, error) {
	if !w.user.canPublish() {
		return nil, errForbidden("仅管理员可修改活动")
	}
	id := w.c.Param("id")
	var in activityInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if in.Version == nil {
		return nil, errValidation("version", "缺少版本号 version")
	}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	// 只读预读：先确定活动状态与草稿最终带队名单，才能按“锁学生学期行 → 锁活动行”的固定顺序加锁。
	pre, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if pre == nil || !w.user.manages(pre.OwnerID, pre.CollegeID) {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if *in.Version != pre.Version {
		return nil, errConflict("STALE_VERSION", "活动已被修改，请刷新后重试", map[string]any{"current_version": pre.Version})
	}
	if pre.TermID != term.ID {
		return nil, archivedTerm()
	}
	var draftMembers []teamMember
	var participants *importPlan
	accounts := pre.DraftAccounts
	if in.PreEnrollAccounts != nil {
		accounts = *in.PreEnrollAccounts
	}
	if pre.Status != "draft" && in.PreEnrollAccounts != nil {
		return nil, errValidation("pre_enroll_accounts", "请使用活动名单导入")
	}
	if pre.Status == "draft" {
		raw, provided := in.leaderAccounts()
		if !provided {
			raw = leaderAccountsOf(pre)
		}
		draftMembers, err = resolveTeam(w, raw, "leader_accounts")
		if err != nil {
			return nil, err
		}
		if in.Publish != nil && *in.Publish {
			participants, err = prepareImport(w, term.ID, memberIDs(draftMembers), accounts)
		} else {
			err = lockTeamStudents(w, term.ID, memberIDs(draftMembers))
		}
		if err != nil {
			return nil, err
		}
	}
	if _, err := w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || !w.user.manages(act.OwnerID, act.CollegeID) {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if *in.Version != act.Version {
		return nil, errConflict("STALE_VERSION", "活动已被修改，请刷新后重试", map[string]any{"current_version": act.Version})
	}
	f := fieldsOf(act)
	var draftImport *importResult
	switch act.Status {
	case "draft":
		if aerr := applyActInput(&f, &in, a.Loc); aerr != nil {
			return nil, aerr
		}
		publish := in.Publish != nil && *in.Publish
		plan := resolveFences(&in, act, id, &f, publish)
		f.FenceErr = plan.Err
		students := memberIDs(draftMembers)
		before := leaderIDsOf(act)
		newStatus := act.Status
		if publish {
			newStatus = "published"
			if aerr := validatePublish(&f, len(students), w.now, term, a.Loc); aerr != nil {
				return nil, aerr
			}
			// 发布时按最终名单重新校验时段冲突；此前草稿保存不查冲突。
			if len(students) > 0 {
				if err := checkTeamConflicts(w, id, f.Title, *f.StartAt, *f.EndAt, draftMembers, "leader_accounts"); err != nil {
					return nil, err
				}
			}
		} else {
			if aerr := validateDraft(&f, term, a.Loc); aerr != nil {
				return nil, aerr
			}
		}
		if len(students) == 0 && len(before) > 0 {
			if aerr := ensureTeamNotEmptyWithPending(w, id); aerr != nil {
				return nil, aerr
			}
		}
		_, err = w.tx.Exec(w.ctx(), `UPDATE activities SET title=$2,campus=$3,place=$4,task=$5,standard=$6,notes=$7,capacity=$8,start_at=$9,end_at=$10,deadline=$11,status=$12,updated_at=$13,version=version+1,geo_lat=$14,geo_lng=$15,geo_radius_m=$16,attendance_mode=$17,signup_start=$18,cover_url=$19,audience_scope=$20,audience_targets=$21::jsonb WHERE id=$1`,
			id, f.Title, f.Campus, f.Place, f.Task, f.Standard, f.Notes, f.Capacity, f.StartAt, f.EndAt, f.Deadline, newStatus, w.now, f.GeoLat, f.GeoLng, f.GeoRadiusM, f.AttendanceMode, f.SignupStart, f.CoverURL, f.AudienceScope, marshalAudienceTargets(f.AudienceTargets))
		if err != nil {
			return nil, err
		}
		if plan.Applied {
			if err = writeFences(w.ctx(), w.tx, id, plan.Fences, w.now); err != nil {
				return nil, err
			}
		}
		if err = writeTeam(w, id, students); err != nil {
			return nil, err
		}
		if publish {
			accounts = nil
		}
		if err = saveDraftAccounts(w, id, accounts); err != nil {
			return nil, err
		}
		if participants != nil {
			updAct, err := loadActivity(w.ctx(), w.tx, id)
			if err != nil {
				return nil, err
			}
			draftImport, err = a.importParticipantsTx(w, updAct, participants)
			if err != nil {
				return nil, err
			}
		}
		w.audit("activity_update", "activity", id, map[string]any{"status": newStatus, "leaders": students, "fence_count": len(plan.Fences), "fences_changed": plan.Changed})
		if added, removed, changed := teamDiff(before, students); changed {
			w.audit("activity_leader", "activity", id, map[string]any{"from": before, "to": students, "added": added, "removed": removed})
		}
	case "published", "in", "out":
		// 发布后履约字段（名称、地点、时间、名额、任务与标准）锁定；
		// 发布者仍可管理现场核验方式与签到范围（中心坐标、围栏半径），改动即时生效。
		locked := map[string]string{}
		if _, provided := in.leaderAccounts(); provided {
			return nil, errValidation("leader_accounts", "请在活动详情调整带队人")
		}
		if t, present, ae := in.timeField("signup_start", in.SignupStart, a.Loc); ae != nil {
			return nil, ae
		} else if present && !sameTimePtr(t, act.SignupStart) {
			locked["signup_start"] = "报名开始时间"
		}
		if _, changed := tripStr(in.Title, in.fieldNull("title"), act.Title); changed {
			locked["title"] = "活动名称"
		}
		if _, changed := tripStr(in.Campus, in.fieldNull("campus"), act.Campus); changed {
			locked["campus"] = "校区"
		}
		if _, changed := tripStr(in.Place, in.fieldNull("place"), act.Place); changed {
			locked["place"] = "集合点"
		}
		if _, changed := tripStr(in.Task, in.fieldNull("task"), act.Task); changed {
			locked["task"] = "活动介绍"
		}
		if _, changed := tripStr(in.Standard, in.fieldNull("standard"), act.Standard); changed {
			locked["standard"] = "完成标准"
		}
		if _, changed := tripInt(in.Capacity, in.fieldNull("capacity"), act.Capacity); changed {
			locked["capacity"] = "名额"
		}
		if t, present, ae := in.timeField("start_at", in.StartAt, a.Loc); ae != nil {
			return nil, ae
		} else if present && !sameTimePtr(t, act.StartAt) {
			locked["start_at"] = "计划开始时间"
		}
		if t, present, ae := in.timeField("end_at", in.EndAt, a.Loc); ae != nil {
			return nil, ae
		} else if present && !sameTimePtr(t, act.EndAt) {
			locked["end_at"] = "计划结束时间"
		}
		if t, present, ae := in.timeField("deadline", in.Deadline, a.Loc); ae != nil {
			return nil, ae
		} else if present && !sameTimePtr(t, act.Deadline) {
			locked["deadline"] = "报名截止时间"
		}
		if len(locked) > 0 {
			keys := make([]string, 0, len(locked))
			for k := range locked {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			fields := make([]string, 0, len(keys))
			for _, k := range keys {
				fields = append(fields, locked[k])
			}
			return nil, errConflict("FIELD_LOCKED", "活动已发布，影响履约的字段已锁定（"+strings.Join(fields, "、")+"）；如需改期请新建活动，备注与现场设置仍可修改", map[string]any{"field": keys[0], "locked_fields": keys})
		}
		if aerr := applyActInput(&f, &in, a.Loc); aerr != nil {
			return nil, aerr
		}
		plan := resolveFences(&in, act, id, &f, true)
		f.FenceErr = plan.Err
		if aerr := validateFencePlan(&f, true); aerr != nil {
			return nil, aerr
		}
		if aerr := validateAttendanceMode(&f); aerr != nil {
			return nil, aerr
		}
		notes := f.Notes
		if utf8.RuneCountInString(notes) > 500 {
			return nil, errValidation("notes", "补充说明不能超过 500 个字")
		}
		modeChanged := f.AttendanceMode != attendanceModeOf(act.AttendanceMode)
		fencesChanged := plan.Changed
		oldFirst, oldOK := fenceFirst(act.Fences)
		newFirst, newOK := fenceFirst(plan.Fences)
		geoChanged := oldOK != newOK || (oldOK && (oldFirst.Lat != newFirst.Lat || oldFirst.Lng != newFirst.Lng || oldFirst.RadiusM != newFirst.RadiusM))
		_, err = w.tx.Exec(w.ctx(), `UPDATE activities SET notes=$2,geo_lat=$3,geo_lng=$4,geo_radius_m=$5,attendance_mode=$6,updated_at=$7,version=version+1 WHERE id=$1`,
			id, notes, f.GeoLat, f.GeoLng, f.GeoRadiusM, f.AttendanceMode, w.now)
		if err != nil {
			return nil, err
		}
		if plan.Applied {
			if err := writeFences(w.ctx(), w.tx, id, plan.Fences, w.now); err != nil {
				return nil, err
			}
		}
		if modeChanged {
			// 核验方式切换后立即停用旧轮次：已发出的二维码或 6 位码全部作废。
			if err := a.stopCodes(w.ctx(), w.tx, id, w.now); err != nil {
				return nil, err
			}
		}
		if modeChanged || geoChanged || fencesChanged {
			w.audit("activity_field_settings", "activity", id, map[string]any{
				"attendance_mode": f.AttendanceMode, "mode_changed": modeChanged,
				"geo_radius_m": f.GeoRadiusM, "geo_changed": geoChanged,
				"fences_changed": fencesChanged, "fence_count": len(plan.Fences), "fences": plan.Fences,
			})
		} else {
			w.audit("activity_update_notes", "activity", id, nil)
		}
	default:
		return nil, errConflict("INVALID_STATE", "当前状态的活动不可编辑", map[string]any{"status": act.Status})
	}
	updated, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	count, _ := activeEnrollmentCount(w.ctx(), w.tx, id)
	pending, _ := pendingEnrollmentCount(w.ctx(), w.tx, id)
	ev, _ := viewerEnrollmentView(w.ctx(), w.tx, id, w.user)
	resp := map[string]any{"ok": true, "id": id, "version": updated.Version, "activity": buildActivityJSON(updated, w.user, count, pending, ev, w.now, a.Loc)}
	if draftImport != nil {
		resp["import_result"] = draftImport
	}
	return resp, nil
}

type actionInput struct {
	Action         string `json:"action"`
	Reason         string `json:"reason"`
	Version        *int   `json:"version"`
	ConfirmPending bool   `json:"confirm_pending"`
}

// activityAction：POST /activities/:id/actions（publish/cancel/open/switch_out/close）
func (a *App) activityAction(w *writeCtx) (any, error) {
	if !w.user.canPublish() && w.user.Role != RoleStudent {
		return nil, errForbidden("无权执行本场活动操作")
	}
	id := w.c.Param("id")
	var in actionInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	in.Action = strings.TrimSpace(in.Action)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Version == nil {
		return nil, errValidation("version", "缺少版本号 version")
	}
	switch in.Action {
	case "publish", "cancel", "open", "switch_out", "close":
	default:
		return nil, errValidation("action", "不支持的操作，应为 publish/cancel/open/switch_out/close")
	}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	var publishMembers []teamMember
	var participants *importPlan
	if in.Action == "publish" {
		// 草稿发布需先按最终名单锁学生学期行，再锁活动行，避免与改派/报名并发死锁。
		pre, err := loadActivity(w.ctx(), w.tx, id)
		if err != nil {
			return nil, err
		}
		if pre == nil {
			if w.user.Role == RoleStudent {
				return nil, errForbidden("你未获本场带队授权")
			}
			return nil, errNotFound("活动不存在或无权操作")
		}
		if w.user.Role == RoleStudent && !pre.canRunField(w.user) {
			return nil, errForbidden("你未获本场带队授权")
		}
		if !pre.canRunField(w.user) || w.user.Role == RoleStudent {
			return nil, errNotFound("活动不存在或无权操作")
		}
		if *in.Version != pre.Version {
			return nil, errConflict("STALE_VERSION", "活动已被修改，请刷新后重试", map[string]any{"current_version": pre.Version})
		}
		if pre.Status == "draft" {
			publishMembers, err = resolveTeam(w, leaderAccountsOf(pre), "leader_accounts")
			if err != nil {
				return nil, err
			}
			participants, err = prepareImport(w, term.ID, memberIDs(publishMembers), pre.DraftAccounts)
			if err != nil {
				return nil, err
			}
		}
	}
	if _, err := w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if w.user.Role == RoleStudent && !act.canRunField(w.user) {
		return nil, errForbidden("你未获本场带队授权")
	}
	if !act.canRunField(w.user) || (w.user.Role == RoleStudent && in.Action != "open" && in.Action != "switch_out") {
		return nil, errNotFound("活动不存在或无权操作")
	}
	if *in.Version != act.Version {
		return nil, errConflict("STALE_VERSION", "活动已被修改，请刷新后重试", map[string]any{"current_version": act.Version})
	}
	if act.TermID != term.ID {
		return nil, archivedTerm()
	}
	now := w.now
	extra := map[string]any{}
	switch in.Action {
	case "publish":
		if act.Status != "draft" {
			return nil, errConflict("INVALID_STATE", "仅草稿可以发布", map[string]any{"status": act.Status})
		}
		f := fieldsOf(act)
		if aerr := validatePublish(&f, len(publishMembers), now, term, a.Loc); aerr != nil {
			return nil, aerr
		}
		students := memberIDs(publishMembers)
		if len(publishMembers) > 0 {
			if err := checkTeamConflicts(w, id, act.Title, *act.StartAt, *act.EndAt, publishMembers, "leader_accounts"); err != nil {
				return nil, err
			}
		}
		if _, err := w.tx.Exec(w.ctx(), `UPDATE activities SET status='published',draft_accounts='{}', updated_at=$2, version=version+1 WHERE id=$1`, id, now); err != nil {
			return nil, err
		}
		if err = writeTeam(w, id, students); err != nil {
			return nil, err
		}
		if participants != nil {
			published, err := loadActivity(w.ctx(), w.tx, id)
			if err != nil {
				return nil, err
			}
			res, err := a.importParticipantsTx(w, published, participants)
			if err != nil {
				return nil, err
			}
			extra["import_result"] = res
		}
		w.audit("activity_publish", "activity", id, map[string]any{"leaders": students})
	case "cancel":
		if act.Status != "published" {
			return nil, errConflict("INVALID_STATE", "仅未开场且已发布的活动可以撤销", map[string]any{"status": act.Status})
		}
		if act.StartAt != nil && !now.Before(*act.StartAt) {
			return nil, errConflict("PHASE_CHANGED", "活动已到开始时间，不能撤销；未开场的逾期场次请填写原因关闭", nil)
		}
		if in.Reason == "" {
			return nil, errValidation("reason", "请填写撤销原因")
		}
		if _, err := w.tx.Exec(w.ctx(), `UPDATE activities SET status='cancelled', reason=$2, closed_at=$3, updated_at=$3, version=version+1 WHERE id=$1`, id, in.Reason, now); err != nil {
			return nil, err
		}
		if err := a.stopCodes(w.ctx(), w.tx, id, now); err != nil {
			return nil, err
		}
		if err := releaseEnrollments(w.ctx(), w.tx, id, now); err != nil {
			return nil, err
		}
		w.audit("activity_cancel", "activity", id, map[string]any{"reason": in.Reason})
	case "open":
		if act.Status != "published" {
			return nil, errConflict("INVALID_STATE", "仅已发布且未开场、未逾期的活动可以开场", map[string]any{"status": act.Status})
		}
		if act.StartAt == nil || act.EndAt == nil {
			return nil, errConflict("INVALID_STATE", "活动时间不完整，无法开场", nil)
		}
		if now.Before(act.StartAt.Add(-a.Cfg.OpenBeforeStart)) {
			return nil, errConflict("PHASE_CHANGED", "活动尚未开始，请在活动开始后再开启签到", nil)
		}
		if !now.Before(*act.EndAt) {
			return nil, errConflict("PHASE_CHANGED", "已超过活动结束时间，无法开启签到；请填写原因关闭活动", nil)
		}
		// 开场前若仍有待审申请：必须显式确认（confirm_pending:true），否则拦截，防止无意令申请全部失效。
		pending, err := pendingEnrollmentCount(w.ctx(), w.tx, id)
		if err != nil {
			return nil, err
		}
		if pending > 0 && !in.ConfirmPending {
			return nil, errConflict("PENDING_APPLICATIONS", "本场仍有 "+itoa(pending)+" 份待审报名申请，开场后剩余申请将失效且不能再审核；请先处理申请，或确认继续开场（confirm_pending:true）",
				map[string]any{"pending_count": pending, "confirm_pending_required": true})
		}
		if _, err := w.tx.Exec(w.ctx(), `UPDATE activities SET status='in', opened_at=$2, updated_at=$2, version=version+1 WHERE id=$1`, id, now); err != nil {
			return nil, err
		}
		if err := a.stopCodes(w.ctx(), w.tx, id, now); err != nil {
			return nil, err
		}
		// 开场后停止受理：剩余待审申请统一失效（expired/expire），不建记录、不记缺勤。
		tag, err := w.tx.Exec(w.ctx(), `UPDATE enrollments SET state='expired', last_action='expire', ended_at=$2, version=version+1 WHERE activity_id=$1 AND state='pending'`, id, now)
		if err != nil {
			return nil, err
		}
		expiredPending := int(tag.RowsAffected())
		extra["pending_expired"] = expiredPending
		w.audit("activity_open", "activity", id, map[string]any{"pending_expired": expiredPending, "confirmed_pending": in.ConfirmPending && pending > 0})
	case "switch_out":
		if act.Status != "in" {
			return nil, errConflict("INVALID_STATE", "当前不在签到阶段，不能切换签退", map[string]any{"status": act.Status})
		}
		if act.StartAt == nil || act.EndAt == nil {
			return nil, errConflict("INVALID_STATE", "活动时间不完整", nil)
		}
		if now.Before(*act.StartAt) {
			return nil, errConflict("PHASE_CHANGED", "计划开始时间之后才能切换为签退", nil)
		}
		if now.After(act.EndAt.Add(a.Cfg.CodeWindow)) {
			return nil, errConflict("PHASE_CHANGED", "已超过签退窗口，请直接结束并核对", nil)
		}
		if w.user.Role == RoleStudent && strings.TrimSpace(act.CompletionPhotoURL) == "" {
			return nil, errConflict("COMPLETION_PHOTO_REQUIRED", "请先拍摄现场完成照片，再开启签退", nil)
		}
		if _, err := w.tx.Exec(w.ctx(), `UPDATE activities SET status='out', switched_out_at=$2, updated_at=$2, version=version+1 WHERE id=$1`, id, now); err != nil {
			return nil, err
		}
		if _, err := w.tx.Exec(w.ctx(), `UPDATE code_rounds SET invalidated_at=$2 WHERE activity_id=$1 AND kind='in' AND invalidated_at IS NULL`, id, now); err != nil {
			return nil, err
		}
		if a.RDB != nil {
			_ = a.RDB.Del(w.ctx(), a.roundKey(id, "in")).Err()
		}
		w.audit("activity_switch_out", "activity", id, nil)
	case "close":
		switch act.Status {
		case "published":
			if act.StartAt != nil && now.Before(*act.StartAt) {
				return nil, errConflict("PHASE_CHANGED", "活动尚未到开始时间，如需取消请使用撤销", nil)
			}
			if in.Reason == "" {
				return nil, errValidation("reason", "未开展场次关闭须填写原因")
			}
			reason := in.Reason
			if in.Reason == "normal" { // 防止误传
				reason = "未开展场次关闭"
			}
			if err := a.closeActivityTx(w.ctx(), w.tx, act, now, reason, w.user.ID, w.user.Name, "unstarted", w.requestID); err != nil {
				return nil, err
			}
		case "in", "out":
			reason := in.Reason
			if act.EndAt != nil && now.Before(*act.EndAt) {
				if reason == "" {
					return nil, errValidation("reason", "提前结束须填写原因")
				}
			} else if reason == "" {
				reason = "正常结束并核对"
			}
			if err := a.closeActivityTx(w.ctx(), w.tx, act, now, reason, w.user.ID, w.user.Name, "normal", w.requestID); err != nil {
				return nil, err
			}
		default:
			return nil, errConflict("INVALID_STATE", "当前状态不可结束", map[string]any{"status": act.Status})
		}
	default:
		return nil, errValidation("action", "不支持的操作")
	}
	updated, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	count, _ := activeEnrollmentCount(w.ctx(), w.tx, id)
	pending, _ := pendingEnrollmentCount(w.ctx(), w.tx, id)
	ev, _ := viewerEnrollmentView(w.ctx(), w.tx, id, w.user)
	extra["ok"] = true
	extra["id"] = id
	extra["status"] = updated.Status
	extra["version"] = updated.Version
	extra["activity"] = buildActivityJSON(updated, w.user, count, pending, ev, now, a.Loc)
	return extra, nil
}

type enrollInput struct {
	Active        *bool   `json:"active"`
	ExpectedState *string `json:"expected_state"`
	Version       *int    `json:"version"`
}

// enrollment：PUT /activities/:id/enrollment {active, expected_state?, version?}
// active=true 只提交待审申请（pending，不占名额、不建记录）；active=false 区分待审撤回（withdraw）与已通过取消（cancel）。
func (a *App) enrollment(w *writeCtx) (any, error) {
	if w.user.Role != RoleStudent {
		return nil, errForbidden("仅学生可报名或退出活动")
	}
	id := w.c.Param("id")
	var in enrollInput
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	if in.Active == nil {
		return nil, errValidation("active", "缺少 active 字段（true 报名 / false 撤回待审申请）")
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	// 固定加锁顺序：先锁学生学期行，再锁活动行，最后锁定/读取本人 enrollment。
	if _, err := lockStudentTerms(w.ctx(), w.tx, term.ID, []string{w.user.ID}); err != nil {
		return nil, err
	}
	if _, err := w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || act.TermID != term.ID || (w.user.IsDemo && act.CollegeID != schoolOrg && act.CollegeID != w.user.CollegeID) || act.Status == "draft" {
		return nil, errNotFound("活动不存在或无权查看")
	}
	now := w.now
	var existingID, state, lastAction string
	var version int
	err = w.tx.QueryRow(w.ctx(), `SELECT id,state,COALESCE(last_action,''),version FROM enrollments WHERE activity_id=$1 AND student_id=$2 FOR UPDATE`, id, w.user.ID).Scan(&existingID, &state, &lastAction, &version)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	noRow := isNoRows(err)
	if noRow {
		existingID, state, lastAction, version = "", "", "", 0
	}
	if *in.Active {
		if act.isLeader(w.user.ID) {
			return nil, errConflict("LEADER_CONFLICT", "本场由你带队，不能同时报名", nil)
		}
		// 发布对象校验：当前有效报名保留权限；新申请须匹配发布对象。
		if state != "active" && state != "pending" && act.AudienceScope != "" && act.AudienceScope != "all" {
			info, err := loadStudentAudienceInfo(w.ctx(), w.tx, w.user.ID)
			if err != nil {
				return nil, err
			}
			if !matchesAudience(info, act) {
				return nil, errForbidden("本场活动仅面向 " + formatAudienceSummary(act.AudienceScope, act.AudienceTargets) + " 开放")
			}
		}
		// 幂等：已有待审或已通过，不新增行、不递增版本、不提示新成功；joined 仅 active 为真。
		if state == "pending" || state == "active" {
			count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
			if err != nil {
				return nil, err
			}
			resp := enrollmentResp(existingID, id, state, lastAction, version, count, state == "active", true)
			if state == "active" {
				var recID string
				if err := w.tx.QueryRow(w.ctx(), `SELECT id FROM records WHERE enrollment_id=$1`, existingID).Scan(&recID); err == nil {
					resp["record_id"] = recID
				} else if !isNoRows(err) {
					return nil, err
				}
			}
			return resp, nil
		}
		switch act.Status {
		case "published":
		case "in", "out":
			return nil, errConflict("PHASE_CHANGED", "活动已开场，报名已停止", nil)
		case "cancelled":
			return nil, errConflict("INVALID_STATE", "活动已撤销，无法报名", nil)
		default:
			return nil, errConflict("INVALID_STATE", "活动已结束，无法报名", nil)
		}
		// 报名区间按服务器时钟：存量活动 signup_start=null 按“发布即开放”兼容；绝不把 deadline 当开始。
		if act.SignupStart != nil && now.Before(*act.SignupStart) {
			return nil, errConflict("SIGNUP_NOT_OPEN", "报名尚未开始", nil)
		}
		if act.Deadline == nil || !now.Before(*act.Deadline) {
			return nil, errConflict("DEADLINE_PASSED", "报名已截止", nil)
		}
		if act.EndAt != nil && !now.Before(*act.EndAt) {
			return nil, errConflict("PHASE_CHANGED", "活动已结束，报名已停止", nil)
		}
		if act.StartAt == nil || act.EndAt == nil {
			return nil, errConflict("INVALID_STATE", "活动时间不完整，无法报名", nil)
		}
		count, err := a.checkSeat(w, act, w.user.ID)
		if err != nil {
			return nil, err
		}
		if len(act.Leaders) == 0 {
			return nil, errConflict("LEADER_REQUIRED", "暂未安排带队人，报名暂停", nil)
		}
		enrollID := existingID
		var newVersion int
		reapply := !noRow
		if noRow {
			enrollID = newID("E")
			err = w.tx.QueryRow(w.ctx(), `INSERT INTO enrollments(id,activity_id,student_id,state,last_action,enrolled_at,ended_at,version) VALUES($1,$2,$3,'pending','apply',$4,NULL,1) RETURNING version`, enrollID, id, w.user.ID, now).Scan(&newVersion)
		} else {
			// 复用同一行（唯一约束 activity_id+student_id）：拒绝/撤回/失效/取消后重新申请，版本递增。
			err = w.tx.QueryRow(w.ctx(), `UPDATE enrollments SET state='pending',last_action='apply',enrolled_at=$2,ended_at=NULL,version=version+1 WHERE id=$1 RETURNING version`, enrollID, now).Scan(&newVersion)
		}
		if err != nil {
			return nil, err
		}
		w.audit("enrollment_apply", "activity", id, map[string]any{"enrollment_id": enrollID, "version": newVersion, "reapply": reapply})
		return enrollmentResp(enrollID, id, "pending", "apply", newVersion, count, false, false), nil
	}
	// ---- active=false：撤回申请（pending），报名成功后不能退出----
	expectedState := trimExpectedState(in.ExpectedState)
	switch state {
	case "pending":
		// 新版前端携带 expected_state/version：过期的撤回请求不得取消已通过报名或新申请。
		if expectedState != "" && expectedState != "pending" {
			return nil, errConflict("STATE_CHANGED", "报名状态已变更（当前为待审），请刷新后重试", map[string]any{"current_state": state, "current_version": version, "current_action": actionOrNil(lastAction)})
		}
		if in.Version != nil && *in.Version != version {
			return nil, errConflict("STALE_VERSION", "报名申请版本已变化，请刷新后重试", map[string]any{"current_state": state, "current_version": version, "current_action": actionOrNil(lastAction)})
		}
		if act.Status != "published" || act.Deadline == nil || !now.Before(*act.Deadline) {
			return nil, errConflict("DEADLINE_PASSED", "申请期已结束，不能撤回", nil)
		}
		var newVersion int
		if err := w.tx.QueryRow(w.ctx(), `UPDATE enrollments SET state='left',last_action='withdraw',ended_at=$2,version=version+1 WHERE id=$1 RETURNING version`, existingID, now).Scan(&newVersion); err != nil {
			return nil, err
		}
		count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
		if err != nil {
			return nil, err
		}
		w.audit("enrollment_withdraw", "activity", id, map[string]any{"enrollment_id": existingID, "version": newVersion, "application_version": version})
		return enrollmentResp(existingID, id, "left", "withdraw", newVersion, count, false, false), nil
	case "active":
		// 保留迟到的撤回请求的版本冲突语义。
		if expectedState != "" && expectedState != "active" {
			return nil, errConflict("STATE_CHANGED", "报名已通过，不能撤回申请", map[string]any{"current_state": state, "current_version": version, "current_action": actionOrNil(lastAction)})
		}
		if in.Version != nil && *in.Version != version {
			return nil, errConflict("STALE_VERSION", "报名状态版本已变化，请刷新后重试", map[string]any{"current_state": state, "current_version": version, "current_action": actionOrNil(lastAction)})
		}
		return nil, errConflict("ENROLLMENT_CONFIRMED", "报名已成功，不能取消", map[string]any{"current_state": state, "current_version": version})
	default:
		// 无报名行，或已撤回/已取消/未通过/已失效/活动已撤销：无需再操作，幂等返回当前状态。
		count, err := activeEnrollmentCount(w.ctx(), w.tx, id)
		if err != nil {
			return nil, err
		}
		return enrollmentResp(existingID, id, state, lastAction, version, count, false, true), nil
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// shortRange 输出 "HH:MM–HH:MM"（用于冲突提示）。
func shortRange(s, e time.Time, loc *time.Location) string {
	return s.In(loc).Format("15:04") + "–" + e.In(loc).Format("15:04")
}
