// 坐标转换往返检查（node 直接运行）：高德底图 GCJ-02 ↔ 服务端存储 WGS84。
// 用法：node web/scripts/geo-roundtrip.mjs
// 结论口径：同一点往返误差 < 1 米；选点只允许 GCJ-02 → WGS84 一次转换（二次转换会产生数百米偏差）。
import assert from 'node:assert/strict'
import { wgs84ToGcj02, gcj02ToWgs84, round6 } from '../src/amapGeo.js'

const R = 6371008.8
const rad = (d) => (d * Math.PI) / 180
function haversine(lat1, lng1, lat2, lng2) {
  const dLat = rad(lat2 - lat1)
  const dLng = rad(lng2 - lng1)
  const a = Math.sin(dLat / 2) ** 2 + Math.cos(rad(lat1)) * Math.cos(rad(lat2)) * Math.sin(dLng / 2) ** 2
  return 2 * R * Math.asin(Math.sqrt(a))
}

// 莆田学院紫霄/学园校区、莆田市区、以及国内其他城市样本
const samples = [
  ['紫霄校区预设', 25.5118, 119.04833],
  ['学园校区预设', 25.44873, 119.00392],
  ['莆田市区', 25.4539, 119.0078],
  ['北京天安门', 39.9087, 116.3975],
  ['上海人民广场', 31.2304, 121.4737],
  ['广州塔', 23.1066, 113.3245],
]

let maxWgsErr = 0
let maxGcjErr = 0
const lines = []
for (const [name, lat, lng] of samples) {
  const g = wgs84ToGcj02(lat, lng)
  const w = gcj02ToWgs84(g.lat, g.lng)
  const wgsErr = haversine(lat, lng, w.lat, w.lng)
  // 选点写入：GCJ → WGS 一次转换并保留 6 位小数，再回显到高德底图
  const stored = { lat: round6(w.lat), lng: round6(w.lng) }
  const display = wgs84ToGcj02(stored.lat, stored.lng)
  const gcjErr = haversine(g.lat, g.lng, display.lat, display.lng)
  maxWgsErr = Math.max(maxWgsErr, wgsErr)
  maxGcjErr = Math.max(maxGcjErr, gcjErr)
  lines.push(
    `${name.padEnd(8, '　')} WGS→GCJ→WGS 误差 ${wgsErr.toFixed(4)} m；GCJ 选点→WGS 存储→GCJ 回显 误差 ${gcjErr.toFixed(4)} m；一次选点存储 (${stored.lat}, ${stored.lng})`,
  )
}

// 反例：若把已存储的 WGS84 误当 GCJ-02 再转一次，会漂移数百米
const wgs = { lat: 25.5118, lng: 119.04833 }
const gcj = wgs84ToGcj02(wgs.lat, wgs.lng)
const wrongTwice = gcj02ToWgs84(gcj.lat, gcj.lng)
const wrongTwiceAgain = gcj02ToWgs84(wrongTwice.lat, wrongTwice.lng)
const doubleShift = haversine(wgs.lat, wgs.lng, wrongTwiceAgain.lat, wrongTwiceAgain.lng)

console.log(lines.join('\n'))
console.log(`最大 WGS→GCJ→WGS 往返误差：${maxWgsErr.toFixed(4)} m`)
console.log(`最大选点 WGS 存储→高德回显往返误差：${maxGcjErr.toFixed(4)} m`)
console.log(`（对照）GCJ→WGS 重复执行两次的漂移：${doubleShift.toFixed(1)} m —— 因此只在选点边界转换一次`)

assert.ok(maxWgsErr < 1, `WGS→GCJ→WGS 往返误差应 < 1m，实际 ${maxWgsErr} m`)
assert.ok(maxGcjErr < 1, `选点存储往返误差应 < 1m，实际 ${maxGcjErr} m`)
assert.ok(doubleShift > 300, `二次转换应产生数百米偏差，实际 ${doubleShift} m`)
console.log('OK: 坐标转换往返误差 < 1 米，选点仅执行一次 GCJ-02 → WGS84。')
