// 坐标链路独立核对（纯 Node，不连数据库/服务）：mini/src/mapPoint.js 与 web/src/amapGeo.js 公式一致，
// WGS84→GCJ-02 仅用于地图展示；往返误差、边界行为与 600 米案例的中心偏移量在此量化。
// 用法：node qa/coord-check.mjs
import { readFileSync } from 'node:fs'
import assert from 'node:assert/strict'

const load = async (rel) => {
  const src = readFileSync(new URL(rel, import.meta.url), 'utf8')
  return import('data:text/javascript;base64,' + Buffer.from(src).toString('base64'))
}
const mini = await load('../mini/src/mapPoint.js')
const web = await load('../web/src/amapGeo.js')

const RAD = Math.PI / 180
const EarthR = 6371000 // 与服务端 geo.go 的 Haversine 半径一致（仅用于核对展示偏移量）
function haversine(lat1, lng1, lat2, lng2) {
  const dLat = (lat2 - lat1) * RAD,
    dLng = (lng2 - lng1) * RAD
  const a =
    Math.sin(dLat / 2) ** 2 + Math.cos(lat1 * RAD) * Math.cos(lat2 * RAD) * Math.sin(dLng / 2) ** 2
  return 2 * EarthR * Math.asin(Math.sqrt(Math.min(1, Math.max(0, a))))
}
const east = (lat, lng, meters) => [lat, lng + meters / (111194.93 * Math.cos(lat * RAD))]
const north = (lat, lng, meters) => [lat + meters / 111194.93, lng]
const round1 = (v) => Math.round(v * 10) / 10

// 1) mini 与 web 的同名正向转换逐位一致（同一公式、同一副本；避免日后一方改动漂移）。
for (const [lat, lng] of [
  [25.4493, 119.0043],
  [25.511975, 119.045038],
  [39.9042, 116.4074],
  [31.2304, 121.4737],
  [23.1291, 113.2644],
]) {
  const a = mini.wgs84ToGcj02(lat, lng),
    b = web.wgs84ToGcj02(lat, lng)
  assert.ok(Math.abs(a.lat - b.lat) < 1e-12 && Math.abs(a.lng - b.lng) < 1e-12, `mini/web 正向转换不一致 ${lat},${lng}`)
}
console.log('OK 1 mini/src/mapPoint.js 与 web/src/amapGeo.js 正向公式一致（5 个代表点）')

// 2) 边界/异常输入：非法值、外海/境外或 (0,0) 原样返回；境内点正常偏移。
assert.deepEqual(mini.wgs84ToGcj02(NaN, 119), { lat: NaN, lng: 119 })
assert.deepEqual(mini.wgs84ToGcj02(25, Infinity), { lat: 25, lng: Infinity })
assert.deepEqual(mini.wgs84ToGcj02(91, 119), { lat: 91, lng: 119 })
assert.deepEqual(mini.wgs84ToGcj02(25, 181), { lat: 25, lng: 181 })
assert.deepEqual(mini.wgs84ToGcj02(0, 0), { lat: 0, lng: 0 })
assert.deepEqual(mini.wgs84ToGcj02(35.6762, 139.6503), { lat: 35.6762, lng: 139.6503 }) // 东京：境外
assert.equal(mini.outOfChina(25.4493, 119.0043), false)
assert.equal(mini.outOfChina(0, 0), true)
const campus = mini.wgs84ToGcj02(25.4493, 119.0043)
assert.ok(campus.lat !== 25.4493 && campus.lng !== 119.0043)
console.log('OK 2 边界：非法/越界/境外/(0,0) 原样返回，境内点正常转换')

// 3) 往返误差：mini 正向 + web 迭代反解，WGS→GCJ→WGS 及反向 GCJ→WGS→GCJ。
let maxWgsErr = 0,
  maxGcjErr = 0
for (const [lat, lng] of [
  [25.4493, 119.0043],
  [25.511975, 119.045038],
  [25.5126, 119.0462],
  [39.9042, 116.4074],
  [31.2304, 121.4737],
  [23.1291, 113.2644],
  [45.75, 126.63],
]) {
  const g = mini.wgs84ToGcj02(lat, lng)
  const w = web.gcj02ToWgs84(g.lat, g.lng)
  maxWgsErr = Math.max(maxWgsErr, haversine(lat, lng, w.lat, w.lng))
  const gw = web.gcj02ToWgs84(lat, lng)
  const gg = mini.wgs84ToGcj02(gw.lat, gw.lng)
  maxGcjErr = Math.max(maxGcjErr, haversine(lat, lng, gg.lat, gg.lng))
}
assert.ok(maxWgsErr < 1e-6 && maxGcjErr < 1e-6, `往返误差过大 ${maxWgsErr} ${maxGcjErr}`)
console.log(
  'OK 3 往返误差：WGS→GCJ→WGS 最大',
  maxWgsErr.toExponential(2),
  '米；GCJ→WGS→GCJ 最大',
  maxGcjErr.toExponential(2),
  '米（亚微米级）',
)

// 4) 600 米案例（只读核对，不连库）：中心 (25.511975,119.045038) 的 WGS84/GCJ-02 混用偏移量。
const caseCenter = [25.511975, 119.045038]
const caseGcj = mini.wgs84ToGcj02(...caseCenter)
const caseOffset = haversine(...caseCenter, caseGcj.lat, caseGcj.lng)
assert.ok(caseOffset > 571 && caseOffset < 573, '案例中心坐标偏移应约 572 米：' + caseOffset)
console.log('案例中心 WGS84→GCJ02 偏移：', caseOffset.toFixed(1), '米', '（dLat', ((caseGcj.lat - caseCenter[0]) * 111194.93).toFixed(1), '米, dLng', ((caseGcj.lng - caseCenter[1]) * 111194.93 * Math.cos(caseCenter[0] * RAD)).toFixed(1), '米）')

// 独立复算案例中的两个关键样本（服务端公式：tolerance=min(acc/2,20,radius/2)，allowed=radius+tolerance）。
for (const [label, dist, acc, radius, wantExceeded] of [
  ['00:48:29 半径 200', 676.4, 10.0, 200, 471],
  ['00:48:55 半径 500', 676.4, 11.5, 500, 171],
  ['00:46:07 半径 200', 788.3, 13.6, 200, 582],
]) {
  const tol = Math.min(acc / 2, 20, radius / 2)
  const allowed = radius + tol
  const exceeded = round1(dist - allowed)
  assert.equal(Math.round(exceeded), wantExceeded, label)
  console.log(label + '：tol=' + round1(tol) + 'm allowed=' + round1(allowed) + 'm exceeded=' + exceeded + 'm → 展示取整 ' + Math.round(exceeded) + 'm')
}

// 5) T29/T30 反例的几何口径（独立计算，供端到端断言引用）：A 半径 30m，B 中心在 A 东 180m、半径 200m。
const A = [25.4493, 119.0043]
const B = east(...A, 180)
const mid = east(...A, 90) // 距 A 约 90m（超出 30+容差），距 B 约 90m（在 200+容差内）
const far1 = north(...A, 400)
const far2 = north(...A, 600)
const acc = 12
const allowedOf = (r) => r + Math.min(acc / 2, 20, r / 2)
console.log('夹具坐标：A', A, 'B', B.map((v) => +v.toFixed(7)), '中点', mid.map((v) => +v.toFixed(7)))
for (const [name, p] of [
  ['中点(90m 东)', mid],
  ['北 400m', far1],
  ['北 600m', far2],
]) {
  const dA = haversine(...p, ...A),
    dB = haversine(...p, ...B)
  const eA = dA - allowedOf(30),
    eB = dB - allowedOf(200)
  console.log(
    `${name}: dA=${round1(dA)}m(${dA <= allowedOf(30) ? '命中' : '超出 ' + round1(eA)}) dB=${round1(dB)}m(${dB <= allowedOf(200) ? '命中' : '超出 ' + round1(eB)})`,
  )
}
const midDA = haversine(...mid, ...A),
  midDB = haversine(...mid, ...B)
assert.ok(midDA > allowedOf(30) && midDB <= allowedOf(200), '中点应只命中 B（A 超出半径 30+容差，B 在 200+容差内）')
console.log('\n全部坐标核对通过')
