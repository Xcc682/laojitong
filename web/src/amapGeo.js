// WGS84 ↔ GCJ-02（高德地图展示坐标系）互转。
// 服务端围栏与数据库统一使用 WGS84（与 uni.getLocation / 浏览器 GPS 一致）；
// 高德 JS 地图、POI 搜索与逆地理编码返回 GCJ-02，只在“展示/选点”边界换算，避免数百米偏差。
const PI = Math.PI
const A = 6378245.0
const EE = 0.00669342162296594323

const valid = (lat, lng) => Number.isFinite(lat) && Number.isFinite(lng) && Math.abs(lat) <= 90 && Math.abs(lng) <= 180

export function outOfChina(lat, lng) {
  return lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271
}

function transformLat(x, y) {
  let ret = -100.0 + 2.0 * x + 3.0 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(y * PI) + 40.0 * Math.sin((y / 3.0) * PI)) * 2.0) / 3.0
  ret += ((160.0 * Math.sin((y / 12.0) * PI) + 320 * Math.sin((y * PI) / 30.0)) * 2.0) / 3.0
  return ret
}

function transformLng(x, y) {
  let ret = 300.0 + x + 2.0 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(x * PI) + 40.0 * Math.sin((x / 3.0) * PI)) * 2.0) / 3.0
  ret += ((150.0 * Math.sin((x / 12.0) * PI) + 300.0 * Math.sin((x / 30.0) * PI)) * 2.0) / 3.0
  return ret
}

function delta(lat, lng) {
  let dLat = transformLat(lng - 105.0, lat - 35.0)
  let dLng = transformLng(lng - 105.0, lat - 35.0)
  const radLat = (lat / 180.0) * PI
  let magic = Math.sin(radLat)
  magic = 1 - EE * magic * magic
  const sqrtMagic = Math.sqrt(magic)
  dLat = (dLat * 180.0) / (((A * (1 - EE)) / (magic * sqrtMagic)) * PI)
  dLng = (dLng * 180.0) / ((A / sqrtMagic) * Math.cos(radLat) * PI)
  return { dLat, dLng }
}

/** WGS84 → GCJ-02（用于把服务端坐标画到高德地图上）。 */
export function wgs84ToGcj02(lat, lng) {
  if (!valid(lat, lng) || outOfChina(lat, lng)) return { lat, lng }
  const { dLat, dLng } = delta(lat, lng)
  return { lat: lat + dLat, lng: lng + dLng }
}

/** GCJ-02 → WGS84（迭代反解，亚米级精度；用于地图选点/搜索结果写入表单）。 */
export function gcj02ToWgs84(lat, lng) {
  if (!valid(lat, lng) || outOfChina(lat, lng)) return { lat, lng }
  let wLat = lat
  let wLng = lng
  for (let i = 0; i < 8; i++) {
    const g = wgs84ToGcj02(wLat, wLng)
    const eLat = lat - g.lat
    const eLng = lng - g.lng
    wLat += eLat
    wLng += eLng
    if (Math.abs(eLat) < 1e-9 && Math.abs(eLng) < 1e-9) break
  }
  return { lat: wLat, lng: wLng }
}

export const round6 = (v) => Math.round(Number(v) * 1e6) / 1e6
