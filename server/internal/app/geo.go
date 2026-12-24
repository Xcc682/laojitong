package app

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// 定位校验与防作弊相关的服务端阈值（集中定义，便于文档与测试对齐）。
const (
	DefaultGeoRadiusM   = 150    // 新建活动默认围栏半径（米）
	MinGeoRadiusM       = 30     // 最小围栏半径（米）
	MaxGeoRadiusM       = 500    // 最大围栏半径（米）
	GeoMinAccuracyM     = 1.0    // 低于 1 米视为精度数据异常（常见于模拟定位）
	GeoMaxAccuracyM     = 80.0   // 高于 80 米视为定位精度不足
	GeoAccuracyTolCapM  = 20.0   // 围栏边界的精度容差上限：min(accuracy/2, 20 米)
	GeoMaxSpeedKmh      = 300.0  // 同一学生相邻两次成功定位的隐含速度上限（km/h）
	GeoMinJumpDistanceM = 1000.0 // 小于 1 公里的移动不参与瞬移判定
	GeoMaxFailures      = 8      // 同一学生同活动连续被拦截次数上限
	GeoFailWindow       = 10 * time.Minute
	GeoFailLockSeconds  = 60
)

// geoPoint 是活动场地的演示坐标（WGS84）与围栏半径。
type geoPoint struct {
	Lat     float64
	Lng     float64
	RadiusM int
}

func validLat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= -90 && v <= 90
}
func validLng(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= -180 && v <= 180
}

// HaversineMeters 返回两个 WGS84 经纬度点之间的球面距离（米）。
func HaversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const earthR = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	if a > 1 {
		a = 1
	}
	if a < 0 {
		a = 0
	}
	return 2 * earthR * math.Asin(math.Sqrt(a))
}

// geoOffset 以小范围平面近似从 origin 向北/向东偏移 northM/eastM 米，用于种子数据与测试造点。
func geoOffset(lat, lng, northM, eastM float64) (float64, float64) {
	const mPerDegLat = 111194.93
	cos := math.Cos(lat * math.Pi / 180)
	if math.Abs(cos) < 0.01 {
		cos = 0.01
	}
	return lat + northM/mPerDegLat, lng + eastM/(mPerDegLat*cos)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// geoVerdict 是一次服务端围栏判定的完整结果（用于响应、审计与拦截日志）。
type geoVerdict struct {
	OK         bool
	Reason     string // invalid | low_accuracy | out_of_range
	DistanceM  float64
	ToleranceM float64
	AllowedM   float64
	AccuracyM  float64
	RadiusM    int
}

// checkGeofence 判定上报坐标是否在围栏内：
//   - 精度须在 [1, 80] 米之间（过小疑似模拟定位伪造，过大视为精度不足）；
//   - 距离须不大于 围栏半径 + min(accuracy/2, 20 米)，容差用于吸收定位抖动且设上限。
func checkGeofence(lat, lng, accuracy, venueLat, venueLng float64, radiusM int) geoVerdict {
	v := geoVerdict{AccuracyM: accuracy, RadiusM: radiusM}
	if !validLat(lat) || !validLng(lng) || !validLat(venueLat) || !validLng(venueLng) {
		v.Reason = "invalid"
		return v
	}
	v.DistanceM = HaversineMeters(lat, lng, venueLat, venueLng)
	if math.IsNaN(accuracy) || math.IsInf(accuracy, 0) || accuracy < GeoMinAccuracyM || accuracy > GeoMaxAccuracyM {
		v.Reason = "low_accuracy"
		return v
	}
	v.ToleranceM = math.Min(accuracy*0.5, math.Min(GeoAccuracyTolCapM, float64(radiusM)*0.5))
	v.AllowedM = float64(radiusM) + v.ToleranceM
	if v.DistanceM > v.AllowedM {
		v.Reason = "out_of_range"
		return v
	}
	v.OK = true
	return v
}

// geoEvaluation 是多围栏判定的完整结果（用于响应、审计与拦截日志）。
// 判定口径：
//   - 对每处有效围栏独立调用 checkGeofence（精度 [1,80]、容差 min(accuracy/2,20,radius/2)、严格阈值不取整）；
//   - 任一命中即位置通过；多处命中选距中心最近的一处（distance_m 最小），平局按围栏 ID 字典序；
//   - 全部未命中且精度合格时，按 distance_m − allowed_m 最小（离有效边界最近）的一处解释，平局按 ID；
//   - 不套用最大半径或其他点容差，不尝试多种坐标解释后择优。
type geoEvaluation struct {
	OK         bool
	Reason     string // invalid | low_accuracy | out_of_range
	Fence      Fence
	RadiusM    int
	AccuracyM  float64
	DistanceM  float64
	ToleranceM float64
	AllowedM   float64
	ExceededM  float64
}

func evaluateGeofences(lat, lng, accuracy float64, fences []Fence) geoEvaluation {
	e := geoEvaluation{AccuracyM: accuracy}
	if !validLat(lat) || !validLng(lng) || len(fences) == 0 {
		e.Reason = "invalid"
		return e
	}
	accOK := !math.IsNaN(accuracy) && !math.IsInf(accuracy, 0) && accuracy >= GeoMinAccuracyM && accuracy <= GeoMaxAccuracyM

	nearestIdx, nearestDist := -1, 0.0
	bestHitIdx, bestHitDist := -1, 0.0
	bestMissIdx, bestMissExceeded := -1, 0.0
	for i := range fences {
		f := fences[i]
		if !validLat(f.Lat) || !validLng(f.Lng) {
			continue
		}
		v := checkGeofence(lat, lng, accuracy, f.Lat, f.Lng, f.RadiusM)
		if v.Reason == "invalid" {
			continue
		}
		d := v.DistanceM
		if !accOK {
			if nearestIdx == -1 || d < nearestDist || (d == nearestDist && f.ID < fences[nearestIdx].ID) {
				nearestIdx, nearestDist = i, d
			}
			continue
		}
		if v.OK {
			if bestHitIdx == -1 || d < bestHitDist || (d == bestHitDist && f.ID < fences[bestHitIdx].ID) {
				bestHitIdx, bestHitDist = i, d
			}
			continue
		}
		if v.Reason == "out_of_range" {
			exceeded := d - v.AllowedM
			if bestMissIdx == -1 || exceeded < bestMissExceeded || (exceeded == bestMissExceeded && f.ID < fences[bestMissIdx].ID) {
				bestMissIdx, bestMissExceeded = i, exceeded
			}
		}
	}
	if !accOK {
		if nearestIdx >= 0 {
			f := fences[nearestIdx]
			e.Reason, e.Fence, e.RadiusM, e.DistanceM = "low_accuracy", f, f.RadiusM, nearestDist
			return e
		}
		e.Reason = "invalid"
		return e
	}
	if bestHitIdx >= 0 {
		f := fences[bestHitIdx]
		v := checkGeofence(lat, lng, accuracy, f.Lat, f.Lng, f.RadiusM)
		e.OK = true
		e.Fence, e.RadiusM = f, f.RadiusM
		e.DistanceM, e.ToleranceM, e.AllowedM = v.DistanceM, v.ToleranceM, v.AllowedM
		return e
	}
	if bestMissIdx >= 0 {
		f := fences[bestMissIdx]
		v := checkGeofence(lat, lng, accuracy, f.Lat, f.Lng, f.RadiusM)
		e.Reason, e.Fence, e.RadiusM = "out_of_range", f, f.RadiusM
		e.DistanceM, e.ToleranceM, e.AllowedM = v.DistanceM, v.ToleranceM, v.AllowedM
		e.ExceededM = v.DistanceM - v.AllowedM
		return e
	}
	e.Reason = "invalid"
	return e
}

func geoOutOfRangeMessage(kind string, e geoEvaluation) string {
	name := strings.TrimSpace(e.Fence.Name)
	if name == "" {
		name = DefaultFenceName
	}
	return fmt.Sprintf("当前位置距%s中心 %d 米，超出范围约 %d 米（%s需在围栏 %d 米及定位精度容差 %.0f 米内，最远允许 %d 米）。请到达现场后重试",
		name, int(math.Round(e.DistanceM)), int(math.Round(e.ExceededM)), kindLabel(kind), e.RadiusM, e.ToleranceM, int(math.Round(e.AllowedM)))
}

func geoLowAccuracyMessage(accuracy float64) string {
	if accuracy < GeoMinAccuracyM {
		return "定位精度数据异常（低于 1 米，疑似模拟定位）。请关闭虚拟定位后重新获取位置"
	}
	return fmt.Sprintf("当前定位精度不足（约 ±%.0f 米，要求不超过 %.0f 米）。请到开阔处重新定位后重试", accuracy, GeoMaxAccuracyM)
}

// validDeviceID 校验客户端持久化生成的设备标识（8–64 位字母/数字/下划线/连字符）。
func validDeviceID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// geoJump 判定相邻两次成功定位是否构成“瞬移”（距离超过 1 公里且隐含速度超过 300 km/h）。
// 返回 (是否异常, 距离米, 间隔秒, 速度 km/h)。
func geoJump(prevAt, nowAt time.Time, prevLat, prevLng, lat, lng float64) (bool, float64, float64, float64) {
	dist := HaversineMeters(prevLat, prevLng, lat, lng)
	sec := nowAt.Sub(prevAt).Seconds()
	if dist <= GeoMinJumpDistanceM {
		return false, dist, sec, 0
	}
	if sec <= 0 {
		return true, dist, 0, 0
	}
	speed := (dist / 1000) / (sec / 3600)
	return speed > GeoMaxSpeedKmh, dist, sec, speed
}

// seedGeoEvidence 为种子考勤事件生成确定性的围栏内定位证据（WGS84）。
func seedGeoEvidence(actLat, actLng float64, studentID, kind string) (lat, lng, accuracy, distance float64) {
	h := uint32(2166136261)
	for i := 0; i < len(studentID); i++ {
		h ^= uint32(studentID[i])
		h *= 16777619
	}
	if kind == "out" {
		h ^= 0x9e3779b9
		h *= 16777619
	}
	// 在场地中心 6–34 米范围内偏移，避免所有种子点完全重合。
	north := float64(int(h%29)) - 14
	east := float64(int((h/29)%29)) - 14
	lat, lng = geoOffset(actLat, actLng, north, east)
	distance = round1(HaversineMeters(lat, lng, actLat, actLng))
	accuracy = round1(6 + float64(h%9))
	return
}

// deviceKeyOf 把客户端持久化的设备标识转成不可逆摘要后再落库/写审计，避免原文进入数据库与日志。
func deviceKeyOf(raw string) string {
	return sha256hex("ljt-device-v1|" + raw)
}
