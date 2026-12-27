package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// Fence 是活动的一处圆形签到围栏（WGS84）。活动可配置多处，按 SortOrder 升序展示。
type Fence struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	RadiusM   int     `json:"radius_m"`
	SortOrder int     `json:"sort_order"`
}

const (
	MinFenceNameRunes = 1
	MaxFenceNameRunes = 30
	DefaultFenceName  = "活动场地"
)

// legacyFenceID 为存量单点活动回填/合成围栏时使用的稳定唯一 ID（与 db.go 迁移 SQL 一致）。
func legacyFenceID(activityID string) string {
	return "F-" + activityID + "-01"
}

func placeOrFallback(place string) string {
	if s := strings.TrimSpace(place); s != "" {
		return s
	}
	return DefaultFenceName
}

// fenceInput 是新建/编辑活动时提交的一处围栏。各字段为指针以区分缺失与零值；
// RadiusM 用 float64 接收，便于对小数半径精确定位到 fences[i].radius_m。
type fenceInput struct {
	ID      *string  `json:"id"`
	Name    *string  `json:"name"`
	Lat     *float64 `json:"lat"`
	Lng     *float64 `json:"lng"`
	RadiusM *float64 `json:"radius_m"`
}

// fencePlan 是一次请求解析/校验后的围栏处理方案。
type fencePlan struct {
	Fences  []Fence
	Applied bool // 是否需要原子替换 activity_fences 行（含清空）
	Changed bool // 相对当前围栏是否变化
	Err     *APIError
}

func sameFence(a, b Fence) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Lat == b.Lat && a.Lng == b.Lng && a.RadiusM == b.RadiusM && a.SortOrder == b.SortOrder
}

func sameFences(a, b []Fence) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameFence(a[i], b[i]) {
			return false
		}
	}
	return true
}

func fenceFirst(fences []Fence) (Fence, bool) {
	if len(fences) == 0 {
		return Fence{}, false
	}
	return fences[0], true
}

func validIntegerRadius(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
		return false
	}
	r := int(v)
	return r >= MinGeoRadiusM && r <= MaxGeoRadiusM
}

// buildFencesFromInput 按提交顺序校验并构造围栏列表：
//   - 名称可选：留空时自动命名为「签到点 N」；若填写则 trim 后须 1–30 字；
//   - lat∈[-90,90]、lng∈[-180,180]，不可 (0,0)；radius_m∈[30,500] 整数；
//   - 显式填写的名称（忽略大小写）或中心坐标重复时，精确定位到 fences[i].name / fences[i].lat；
//   - id 可选：仅当回传本活动已有围栏的 id 且未在本批重复使用时沿用，否则生成新 id。
func buildFencesFromInput(items []fenceInput, existing []Fence) ([]Fence, *APIError) {
	existingIDs := make(map[string]bool, len(existing))
	for _, f := range existing {
		existingIDs[f.ID] = true
	}
	usedIDs := make(map[string]bool, len(items))
	out := make([]Fence, 0, len(items))
	for i, item := range items {
		prefix := fmt.Sprintf("fences[%d]", i)
		name := ""
		if item.Name != nil {
			name = strings.TrimSpace(*item.Name)
		}
		autoNamed := name == ""
		if autoNamed {
			seq := i + 1
			for {
				cand := fmt.Sprintf("签到点 %d", seq)
				taken := false
				for j := 0; j < i; j++ {
					if strings.EqualFold(cand, out[j].Name) {
						taken = true
						break
					}
				}
				if !taken {
					name = cand
					break
				}
				seq++
			}
		} else if n := utf8.RuneCountInString(name); n > MaxFenceNameRunes {
			return nil, errValidation(prefix+".name", "围栏名称最多 %d 个字", MaxFenceNameRunes)
		}
		if item.Lat == nil {
			return nil, errValidation(prefix+".lat", "请填写围栏纬度（-90 至 90）")
		}
		lat := *item.Lat
		if !validLat(lat) {
			return nil, errValidation(prefix+".lat", "围栏纬度须为 -90 至 90 之间的数字")
		}
		if item.Lng == nil {
			return nil, errValidation(prefix+".lng", "请填写围栏经度（-180 至 180）")
		}
		lng := *item.Lng
		if !validLng(lng) {
			return nil, errValidation(prefix+".lng", "围栏经度须为 -180 至 180 之间的数字")
		}
		if lat == 0 && lng == 0 {
			return nil, errValidation(prefix+".lat", "围栏坐标不能为 0,0，请填写有效位置")
		}
		if item.RadiusM == nil {
			return nil, errValidation(prefix+".radius_m", "请填写围栏半径（30–500 米）")
		}
		if !validIntegerRadius(*item.RadiusM) {
			return nil, errValidation(prefix+".radius_m", "围栏半径须为 %d–%d 的整数米", MinGeoRadiusM, MaxGeoRadiusM)
		}
		radius := int(*item.RadiusM)
		for j := 0; j < i; j++ {
			prev := out[j]
			if strings.EqualFold(name, prev.Name) {
				return nil, errValidation(prefix+".name", "围栏名称不能与第 %d 处「%s」重复", j+1, prev.Name)
			}
			if math.Abs(lat-prev.Lat) <= 1e-9 && math.Abs(lng-prev.Lng) <= 1e-9 {
				return nil, errValidation(prefix+".lat", "围栏中心点不能与第 %d 处「%s」重复，请重新选点", j+1, prev.Name)
			}
		}
		id := ""
		if item.ID != nil {
			candidate := strings.TrimSpace(*item.ID)
			if candidate != "" && existingIDs[candidate] && !usedIDs[candidate] {
				id = candidate
			}
		}
		if id == "" {
			for {
				candidate := newID("F")
				if !existingIDs[candidate] && !usedIDs[candidate] {
					id = candidate
					break
				}
			}
		}
		usedIDs[id] = true
		out = append(out, Fence{ID: id, Name: name, Lat: lat, Lng: lng, RadiusM: radius, SortOrder: i})
	}
	return out, nil
}

// activityFences 返回本场活动有效签到范围的坐标与半径，供客户端“签到范围”地图页按需可视化展示。
// /state 仍保持对普通学生隐藏原始坐标；本接口仅向同院且可见该活动的登录用户开放。
func (r *readCtx) activityFences() (any, error) {
	id := strings.TrimSpace(r.c.Param("id"))
	act, err := loadActivity(r.ctx(), r.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || (!r.user.managesCollege(act.CollegeID) && (r.user.Role != RoleStudent || (r.user.IsDemo && act.CollegeID != schoolOrg && !act.isLeader(r.user.ID)))) {
		return nil, errNotFound("活动不存在")
	}
	if r.user.Role == "student" && act.Status == "draft" {
		return nil, errNotFound("活动不存在")
	}
	if r.user.Role == "student" && act.AudienceScope != "" && act.AudienceScope != "all" && !act.isLeader(r.user.ID) {
		var hasEnroll int
		if err := r.tx.QueryRow(r.ctx(), `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id=$2 AND state IN ('active','pending')`, act.ID, r.user.ID).Scan(&hasEnroll); err != nil {
			return nil, err
		}
		if hasEnroll == 0 {
			info, err := loadStudentAudienceInfo(r.ctx(), r.tx, r.user.ID)
			if err != nil {
				return nil, err
			}
			if !matchesAudience(info, act) {
				return nil, errNotFound("活动不存在")
			}
		}
	}
	list := make([]map[string]any, 0, len(act.Fences))
	for _, f := range activeFences(act) {
		list = append(list, map[string]any{
			"id":       f.ID,
			"name":     f.Name,
			"lat":      f.Lat,
			"lng":      f.Lng,
			"radius_m": f.RadiusM,
		})
	}
	return map[string]any{
		"activity_id": act.ID,
		"title":       act.Title,
		"place":       act.Place,
		"fences":      list,
	}, nil
}

// validateLegacyGeoForFence 校验旧版单点入参（geo_lat/geo_lng/geo_radius_m），保持既有字段名与中文提示。
func validateLegacyGeoForFence(f *actFields, publish bool) *APIError {
	if f.GeoLat != nil && !validLat(*f.GeoLat) {
		return errValidation("geo_lat", "场地纬度须为 -90 至 90 之间的数字")
	}
	if f.GeoLng != nil && !validLng(*f.GeoLng) {
		return errValidation("geo_lng", "场地经度须为 -180 至 180 之间的数字")
	}
	if publish {
		if f.GeoLat == nil || f.GeoLng == nil {
			return errValidation("geo_lat", "请填写或获取场地纬度与经度（现场定位围栏）")
		}
		if *f.GeoLat == 0 && *f.GeoLng == 0 {
			return errValidation("geo_lat", "场地坐标不能为 0,0，请填写有效位置")
		}
	} else if (f.GeoLat == nil) != (f.GeoLng == nil) {
		// 草稿允许暂不填围栏，但已填项须完整：经纬度成对出现。
		if f.GeoLat == nil {
			return errValidation("geo_lat", "场地纬度与经度须同时填写（现场定位围栏）")
		}
		return errValidation("geo_lng", "场地纬度与经度须同时填写（现场定位围栏）")
	}
	if f.GeoRadiusM < MinGeoRadiusM || f.GeoRadiusM > MaxGeoRadiusM {
		return errValidation("geo_radius_m", "定位围栏半径须为 %d–%d 米", MinGeoRadiusM, MaxGeoRadiusM)
	}
	return nil
}

// resolveFences 统一处理 fences 数组与旧版 geo_* 单点入参：
//   - 传了 fences（数组或显式 null）：按数组原子替换；发布至少 1 处；旧 geo_* 不再决定围栏。
//   - 未传 fences 且显式改动了 geo_*：按单围栏处理（保留已有首围栏 id/名称，或取 place/“活动场地”）。
//   - 未传 fences 且未改动 geo_*：保持已有围栏不动——只改备注/核验方式绝不把多点压成单点。
func resolveFences(in *activityInput, existing *ActivityRow, actID string, f *actFields, publish bool) fencePlan {
	cur := []Fence{}
	if existing != nil {
		cur = existing.Fences
		if cur == nil {
			cur = []Fence{}
		}
	}
	plan := fencePlan{Fences: cur}

	if in.Fences != nil || in.fieldNull("fences") {
		f.FencesStrict = true
		items := []fenceInput{}
		if in.Fences != nil {
			items = *in.Fences
		}
		fences, aerr := buildFencesFromInput(items, cur)
		plan.Applied = true
		if aerr != nil {
			plan.Err = aerr
			return plan
		}
		if publish && len(fences) == 0 {
			plan.Err = errValidation("fences", "请至少设置一处有效签到围栏（%d–%d 米）", MinGeoRadiusM, MaxGeoRadiusM)
			return plan
		}
		plan.Fences = fences
		plan.Changed = !sameFences(cur, fences)
		f.Fences = fences
		if len(fences) > 0 {
			first := fences[0]
			lat, lng := first.Lat, first.Lng
			f.GeoLat, f.GeoLng, f.GeoRadiusM = &lat, &lng, first.RadiusM
		} else {
			f.GeoLat, f.GeoLng = nil, nil
			if f.GeoRadiusM < MinGeoRadiusM || f.GeoRadiusM > MaxGeoRadiusM {
				if in.GeoRadiusM != nil {
					plan.Err = errValidation("geo_radius_m", "定位围栏半径须为 %d–%d 米", MinGeoRadiusM, MaxGeoRadiusM)
					return plan
				}
				f.GeoRadiusM = DefaultGeoRadiusM
			}
		}
		return plan
	}

	legacyTouched := in.GeoLat != nil || in.GeoLng != nil || in.GeoRadiusM != nil || in.fieldNull("geo_lat") || in.fieldNull("geo_lng")
	legacyChanged := false
	if existing == nil {
		legacyChanged = legacyTouched
	} else if legacyTouched {
		legacyChanged = !floatPtrEqual(f.GeoLat, existing.GeoLat) || !floatPtrEqual(f.GeoLng, existing.GeoLng) || f.GeoRadiusM != existing.GeoRadiusM
	}

	if legacyTouched && legacyChanged {
		plan.Applied = true
		if aerr := validateLegacyGeoForFence(f, publish); aerr != nil {
			plan.Err = aerr
			return plan
		}
		if f.GeoLat != nil && f.GeoLng != nil {
			id := legacyFenceID(actID)
			name := placeOrFallback(f.Place)
			if existing != nil && len(cur) > 0 {
				id = cur[0].ID
				name = cur[0].Name
			}
			lat, lng, radius := *f.GeoLat, *f.GeoLng, f.GeoRadiusM
			fences := []Fence{{ID: id, Name: name, Lat: lat, Lng: lng, RadiusM: radius, SortOrder: 0}}
			plan.Fences = fences
			plan.Changed = !sameFences(cur, fences)
			f.Fences = fences
			return plan
		}
		// 显式清空经纬度：草稿允许清为 0 处（发布已在上面报 geo_lat）。
		plan.Fences = []Fence{}
		plan.Changed = len(cur) > 0
		f.Fences = plan.Fences
		f.GeoLat, f.GeoLng = nil, nil
		return plan
	}

	plan.Fences = cur
	f.Fences = cur
	if existing == nil {
		if publish {
			plan.Err = errValidation("geo_lat", "请填写或获取场地纬度与经度（现场定位围栏）")
		}
		return plan
	}
	return plan
}

func validateAttendanceMode(f *actFields) *APIError {
	if f.AttendanceMode == "" {
		f.AttendanceMode = "code"
	}
	if !validAttendanceMode(f.AttendanceMode) {
		return errValidation("attendance_mode", "现场核验方式须为动态二维码或 6 位现场码")
	}
	return nil
}

// validateFencePlan 在草稿/发布校验的围栏槽位执行：先返回解析阶段的精确错误（fences[i].xxx 或旧 geo_* 字段），
// 再对最终围栏列表做完整性与发布最低数量兜底。
func validateFencePlan(f *actFields, publish bool) *APIError {
	if f.FenceErr != nil {
		return f.FenceErr
	}
	if publish && len(f.Fences) == 0 {
		return errValidation("fences", "请至少设置一处有效签到围栏（%d–%d 米）", MinGeoRadiusM, MaxGeoRadiusM)
	}
	for i, fc := range f.Fences {
		prefix := fmt.Sprintf("fences[%d]", i)
		name := strings.TrimSpace(fc.Name)
		if f.FencesStrict {
			if n := utf8.RuneCountInString(name); n < MinFenceNameRunes || n > MaxFenceNameRunes {
				return errValidation(prefix+".name", "围栏名称须为 1–30 个字")
			}
		} else if name == "" {
			// 旧单点回填/迁移的围栏名称取 place，空则“活动场地”；读模型已兜底，不因历史名称阻断现场设置。
			name = DefaultFenceName
		}
		if !validLat(fc.Lat) {
			return errValidation(prefix+".lat", "围栏纬度须为 -90 至 90 之间的数字")
		}
		if !validLng(fc.Lng) {
			return errValidation(prefix+".lng", "围栏经度须为 -180 至 180 之间的数字")
		}
		if fc.Lat == 0 && fc.Lng == 0 {
			return errValidation(prefix+".lat", "围栏坐标不能为 0,0，请填写有效位置")
		}
		if !validIntegerRadius(float64(fc.RadiusM)) {
			return errValidation(prefix+".radius_m", "围栏半径须为 %d–%d 的整数米", MinGeoRadiusM, MaxGeoRadiusM)
		}
		for j := 0; j < i; j++ {
			prev := f.Fences[j]
			if strings.EqualFold(name, strings.TrimSpace(prev.Name)) {
				return errValidation(prefix+".name", "围栏名称不能与第 %d 处「%s」重复", j+1, prev.Name)
			}
			if math.Abs(fc.Lat-prev.Lat) <= 1e-9 && math.Abs(fc.Lng-prev.Lng) <= 1e-9 {
				return errValidation(prefix+".lat", "围栏中心点不能与第 %d 处「%s」重复，请重新选点", j+1, prev.Name)
			}
		}
	}
	return nil
}

// activeFences 返回活动当前可用围栏：过滤脏数据（非法坐标、半径越界、(0,0)），名称空时回退“活动场地”。
// GEO_NOT_CONFIGURED 以有效围栏数为 0 为准。
func activeFences(act *ActivityRow) []Fence {
	if act == nil {
		return []Fence{}
	}
	out := make([]Fence, 0, len(act.Fences))
	for _, f := range act.Fences {
		if !validLat(f.Lat) || !validLng(f.Lng) || f.Lat == 0 && f.Lng == 0 {
			continue
		}
		if f.RadiusM < MinGeoRadiusM || f.RadiusM > MaxGeoRadiusM {
			continue
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = DefaultFenceName
		}
		f.Name = name
		out = append(out, f)
	}
	return out
}

func firstFenceMeta(fences []Fence) Fence {
	if len(fences) == 0 {
		return Fence{}
	}
	return fences[0]
}

// writeFences 在事务内原子替换某活动的全部围栏（按传入顺序写 sort_order）。
func writeFences(ctx context.Context, q DBTX, activityID string, fences []Fence, now time.Time) error {
	if _, err := q.Exec(ctx, `DELETE FROM activity_fences WHERE activity_id=$1`, activityID); err != nil {
		return err
	}
	for i, f := range fences {
		if _, err := q.Exec(ctx, `INSERT INTO activity_fences(id,activity_id,name,lat,lng,radius_m,sort_order,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			f.ID, activityID, f.Name, f.Lat, f.Lng, f.RadiusM, i, now); err != nil {
			return err
		}
	}
	return nil
}
