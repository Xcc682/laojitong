<script setup>
import { ref, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { onLoad, onShow } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import { request, locate, toast } from '../service'
import { wgs84ToGcj02 } from '../mapPoint'
// #ifdef H5
import { loadMap } from '../attendanceMap'
// #endif

const id = ref('')
const fences = ref([])
const loading = ref(true)
const err = ref('')
const position = ref(null)
const locating = ref(false)
const locProblem = ref('')
const activeIdx = ref(0)
const focusMode = ref('both') // 'both' | 'fence' | 'me'
const mapFailed = ref(false)

function toRad(d) { return d * Math.PI / 180 }
function distMeters(lat1, lng1, lat2, lng2) {
  const R = 6371000
  const dLat = toRad(lat2 - lat1)
  const dLng = toRad(lng2 - lng1)
  const a = Math.sin(dLat / 2) ** 2 + Math.cos(toRad(lat1)) * Math.cos(toRad(lat2)) * Math.sin(dLng / 2) ** 2
  return 2 * R * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a))
}
const isCoord = (lat, lng) =>
  Number.isFinite(lat) && Number.isFinite(lng) &&
  Math.abs(lat) > 0.01 && Math.abs(lat) <= 90 &&
  Math.abs(lng) > 0.01 && Math.abs(lng) <= 180

const gcjFences = computed(() =>
  fences.value
    .map(f => {
      const lat = Number(f.lat), lng = Number(f.lng), radius_m = Math.max(20, Math.round(Number(f.radius_m) || 150))
      if (!isCoord(lat, lng)) return null
      const g = wgs84ToGcj02(lat, lng)
      return { ...f, lat, lng, radius_m, glat: Number(g.lat.toFixed(6)), glng: Number(g.lng.toFixed(6)) }
    })
    .filter(Boolean),
)
const activeFence = computed(() => gcjFences.value[activeIdx.value] || gcjFences.value[0] || null)
const gcjPos = computed(() => {
  if (!position.value) return null
  const lat = Number(position.value.lat), lng = Number(position.value.lng)
  if (!isCoord(lat, lng)) return null
  const g = wgs84ToGcj02(lat, lng)
  return { lat: Number(g.lat.toFixed(6)), lng: Number(g.lng.toFixed(6)) }
})
const precision = computed(() => Math.max(1, Math.round(position.value?.accuracy || 0)))
const userNearCampus = computed(() => {
  if (!position.value || !gcjFences.value.length) return false
  return gcjFences.value.some(f => distMeters(position.value.lat, position.value.lng, f.lat, f.lng) <= 5000)
})

const statusInfo = computed(() => {
  if (!gcjFences.value.length) return { ok: false, tone: 'neutral', text: '暂未设置签到范围' }
  if (locating.value) return { ok: false, tone: 'neutral', text: '正在更新位置…' }
  if (!position.value) {
    return { ok: false, tone: 'warn', text: locProblem.value || '暂未获取位置' }
  }
  const acc = Math.max(0, Number(position.value.accuracy) || 0)
  let hit = null, best = null
  for (const f of gcjFences.value) {
    const d = distMeters(position.value.lat, position.value.lng, f.lat, f.lng)
    const tol = Math.min(acc / 2, 20, f.radius_m / 2)
    const allowed = f.radius_m + tol
    if (d <= allowed) {
      if (!hit || d < hit.d) hit = { f, d }
    } else {
      const over = d - allowed
      if (!best || over < best.over) best = { f, d, over }
    }
  }
  if (hit) return { ok: true, tone: 'ok', text: `在范围内 · 距中心 ${Math.round(hit.d)} 米` }
  const dist = Math.max(1, Math.round(best.over))
  return { ok: false, tone: 'warn', text: dist >= 1000 ? `距边界 ${(dist / 1000).toFixed(1)} 公里` : `距边界 ${dist} 米` }
})

async function fetchFences() {
  if (!id.value) return
  loading.value = true
  err.value = ''
  mapFailed.value = false
  try {
    const res = await request('/activities/' + encodeURIComponent(id.value) + '/fences')
    fences.value = Array.isArray(res.fences) ? res.fences : []
    activeIdx.value = 0
  } catch (e) {
    err.value = e?.message || '无法加载位置'
  } finally {
    loading.value = false
  }
}

async function fetchLoc(manual = false) {
  if (locating.value) return
  locating.value = true
  locProblem.value = ''
  const started = Date.now()
  try {
    position.value = await locate()
    if (manual) {
      // 确保旋转动画至少可见一小会儿，让用户一眼确认刷新已完成
      const wait = Math.max(0, 420 - (Date.now() - started))
      if (wait) await new Promise(r => setTimeout(r, wait))
      toast('位置已更新')
    }
  } catch (e) {
    const msg = e?.code === 'PERMISSION' ? '未开启定位权限' : e?.code === 'INSECURE' ? '定位需要 HTTPS' : '暂时无法定位'
    locProblem.value = msg
    if (manual) toast(msg)
  } finally {
    locating.value = false
  }
}

function focusFence(i) {
  activeIdx.value = i
  focusMode.value = 'fence'
  // #ifdef H5
  const f = gcjFences.value[i]
  if (map && f) map.setCenter([f.glng, f.glat], true)
  // #endif
}
function toggleMyPos() {
  if (!gcjPos.value) return fetchLoc()
  focusMode.value = focusMode.value === 'me' ? 'both' : 'me'
  // #ifdef H5
  if (map) {
    if (focusMode.value === 'me') map.setCenter([gcjPos.value.lng, gcjPos.value.lat], true)
    else if (overlays.length) map.setFitView(overlays, false, [60, 40, 60, 40], 17)
  }
  // #endif
}

// #ifdef MP-WEIXIN
const mpReady = computed(() => gcjFences.value.length > 0 && !mapFailed.value)

function pickScale(spanMeters) {
  if (spanMeters <= 240) return 17
  if (spanMeters <= 520) return 16
  if (spanMeters <= 1050) return 15
  if (spanMeters <= 2100) return 14
  if (spanMeters <= 4200) return 13
  return 12
}

// 同时把「场地圆圈」与「我的位置」框进视口（纯 JS 算中心+scale，绝不用 include-points）
const mpCamera = computed(() => {
  const f = activeFence.value
  if (!f) return { lat: 25.5091, lng: 119.0528, scale: 16 }
  if (focusMode.value === 'me' && gcjPos.value) {
    return { lat: gcjPos.value.lat, lng: gcjPos.value.lng, scale: 16 }
  }
  if (focusMode.value === 'fence' || !gcjPos.value || !userNearCampus.value) {
    return { lat: f.glat, lng: f.glng, scale: pickScale(f.radius_m * 2.4) }
  }
  const minLat = Math.min(f.glat, gcjPos.value.lat)
  const maxLat = Math.max(f.glat, gcjPos.value.lat)
  const minLng = Math.min(f.glng, gcjPos.value.lng)
  const maxLng = Math.max(f.glng, gcjPos.value.lng)
  const spanLatM = (maxLat - minLat) * 111000 + f.radius_m
  const spanLngM = (maxLng - minLng) * 111000 * Math.cos(toRad(f.glat)) + f.radius_m
  const spanM = Math.max(spanLatM, spanLngM, f.radius_m * 2.4) * 1.25
  return {
    lat: Number(((minLat + maxLat) / 2).toFixed(6)),
    lng: Number(((minLng + maxLng) / 2).toFixed(6)),
    scale: pickScale(spanM),
  }
})

const mpCircles = computed(() => {
  const list = gcjFences.value.map((f, i) => ({
    latitude: f.glat,
    longitude: f.glng,
    radius: f.radius_m,
    color: i === activeIdx.value ? '#0f5d46DD' : '#0f5d4688',
    fillColor: i === activeIdx.value ? '#0f5d4628' : '#0f5d4616',
    strokeWidth: i === activeIdx.value ? 2 : 1.5,
  }))
  if (gcjPos.value && userNearCampus.value && precision.value <= 200) {
    list.push({
      latitude: gcjPos.value.lat,
      longitude: gcjPos.value.lng,
      radius: Math.min(precision.value, 90),
      color: '#2563eb44',
      fillColor: '#3b82f614',
      strokeWidth: 1,
    })
  }
  return list
})

const mpMarkers = computed(() => {
  const list = gcjFences.value.map((f, i) => ({
    id: i + 1,
    latitude: f.glat,
    longitude: f.glng,
    iconPath: '/static/pin-fence.png',
    width: 30,
    height: 30,
    anchor: { x: 0.5, y: 0.92 },
  }))
  if (gcjPos.value) {
    list.push({
      id: 999,
      latitude: gcjPos.value.lat,
      longitude: gcjPos.value.lng,
      iconPath: '/static/pin-me.png',
      width: 26,
      height: 26,
      anchor: { x: 0.5, y: 0.5 },
    })
  }
  return list
})
// #endif

// #ifdef H5
let map = null, overlays = [], epoch = 0
function clearMap() {
  epoch++
  if (map) { map.destroy(); map = null }
  overlays = []
}
onBeforeUnmount(clearMap)
async function renderH5Map() {
  if (!gcjFences.value.length && !gcjPos.value) return
  const turn = ++epoch
  mapFailed.value = false
  try {
    await nextTick()
    const AMap = await loadMap()
    if (turn !== epoch) return
    const host = document.querySelector('.fmCanvas')
    if (!host) return
    if (!map) {
      host.innerHTML = ''
      const el = document.createElement('div')
      el.style.cssText = 'width:100%;height:100%'
      host.appendChild(el)
      const first = gcjFences.value[0] || gcjPos.value
      map = new AMap.Map(el, {
        center: [first.glng ?? first.lng, first.glat ?? first.lat],
        zoom: 16,
        viewMode: '2D',
        resizeEnable: true,
        features: ['bg', 'road', 'building'],
      })
    }
    if (overlays.length) { map.remove(overlays); overlays = [] }
    gcjFences.value.forEach((f, i) => {
      const c = [f.glng, f.glat]
      const active = i === activeIdx.value
      overlays.push(
        new AMap.Circle({
          center: c,
          radius: f.radius_m,
          strokeColor: '#0f5d46',
          strokeWeight: active ? 2.5 : 1.5,
          strokeOpacity: active ? 0.9 : 0.6,
          fillColor: '#0f5d46',
          fillOpacity: active ? 0.18 : 0.1,
        }),
        new AMap.Marker({
          position: c,
          anchor: 'bottom-center',
          content: `<div style="width:16px;height:16px;border-radius:50%;border:3px solid #fff;background:#0f5d46;box-shadow:0 2px 8px rgba(0,0,0,.22)"></div>`,
        }),
      )
    })
    if (gcjPos.value) {
      const p = [gcjPos.value.lng, gcjPos.value.lat]
      overlays.push(
        new AMap.Marker({ position: p, anchor: 'center', content: '<div style="width:15px;height:15px;border-radius:50%;border:3px solid #fff;background:#2563eb;box-shadow:0 0 0 6px rgba(59,130,246,.22)"></div>' }),
      )
    }
    if (overlays.length) {
      map.add(overlays)
      map.setFitView(overlays, false, [60, 40, 60, 40], 17)
    }
  } catch {
    if (turn === epoch) mapFailed.value = true
  }
}
watch([gcjFences, gcjPos, activeIdx], () => { if (!loading.value) renderH5Map() }, { deep: true })
// #endif

onLoad(opt => {
  id.value = decodeURIComponent(opt?.id || '')
})
onShow(() => {
  fetchFences()
  fetchLoc()
})
</script>

<template>
  <view class="fmPage">
    <view v-if="loading" class="fmCenter"><Sprout /></view>
    <view v-else-if="err" class="fmCenter fmErr">
      <text class="fmErrText">{{ err }}</text>
      <button class="btn btn-primary fmRetry" @tap="fetchFences">重试</button>
    </view>
    <template v-else>
      <view class="fmMapWrap">
        <!-- #ifdef MP-WEIXIN -->
        <map
          v-if="mpReady"
          id="fenceOverviewMap"
          class="fmMap"
          :latitude="mpCamera.lat"
          :longitude="mpCamera.lng"
          :scale="mpCamera.scale"
          :circles="mpCircles"
          :markers="mpMarkers"
          :show-location="true"
          @error="mapFailed = true"
        />
        <view v-else class="fmMap fmFallback">
          <text class="fmFallbackText">{{ gcjFences.length ? '地图暂时无法加载' : '暂未设置签到范围' }}</text>
        </view>
        <!-- #endif -->
        <!-- #ifdef H5 -->
        <view v-if="!mapFailed" class="fmCanvas fmMap" aria-label="签到范围地图" />
        <view v-else class="fmMap fmFallback">
          <text class="fmFallbackText">地图暂时无法加载</text>
        </view>
        <!-- #endif -->
      </view>

      <!-- 极简底部信息面板：仅显示位置与当前距离，无冗余标题/重复提示 -->
      <view class="fmSheet">
        <view class="fmTopRow">
          <view class="fmLocCopy">
            <view class="fmNameRow">
              <text class="fmName">{{ activeFence?.name || '签到范围' }}</text>
              <text v-if="activeFence" class="fmRad num">{{ activeFence.radius_m }}m</text>
            </view>
            <view class="fmDistRow" :class="statusInfo.tone">
              <view class="fmDot"></view>
              <text class="fmDistText num">{{ statusInfo.text }}</text>
            </view>
          </view>
          <view class="fmBtns">
            <button class="fmIconBtn" @tap="toggleMyPos" :aria-label="focusMode === 'me' ? '看全景' : '看我的位置'">
              <UniIcons :type="focusMode === 'me' ? 'location-filled' : 'location'" size="18" :color="focusMode === 'me' ? '#2563eb' : '#374151'" />
            </button>
            <button class="fmIconBtn" :class="{ spinning: locating }" :disabled="locating" @tap="fetchLoc(true)" aria-label="刷新定位">
              <view class="fmSpinWrap" :class="{ on: locating }">
                <UniIcons type="refreshempty" size="18" color="#0f5d46" />
              </view>
            </button>
          </view>
        </view>
        <scroll-view v-if="gcjFences.length > 1" scroll-x class="fmChips">
          <view class="fmChipRow">
            <view
              v-for="(f, i) in gcjFences"
              :key="f.id"
              class="fmChip"
              :class="{ on: i === activeIdx }"
              @tap="focusFence(i)"
            >
              {{ f.name }} · {{ f.radius_m }}m
            </view>
          </view>
        </scroll-view>
      </view>
    </template>
  </view>
</template>

<style>
.fmPage {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: calc(100vh - var(--window-top, 0px));
  overflow: hidden;
  background: #f6f6f3;
}
.fmMapWrap {
  position: relative;
  flex: 1;
  min-height: 0;
  width: 100%;
}
.fmMap {
  width: 100%;
  height: 100%;
  display: block;
}
.fmCenter {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  padding: 24px;
  gap: 14px;
}
.fmErrText { color: var(--muted); font-size: 14px; }
.fmRetry { width: 140px; }
.fmFallback {
  display: flex;
  align-items: center;
  justify-content: center;
  background: #ecece7;
}
.fmFallbackText { color: var(--muted); font-size: 13.5px; }
.fmSheet {
  position: relative;
  z-index: 2;
  flex: none;
  width: 100%;
  margin-top: -16px;
  padding: 18px 18px calc(18px + env(safe-area-inset-bottom));
  background: #ffffff;
  border-radius: 20px 20px 0 0;
  box-shadow: 0 -6px 20px rgba(16, 41, 33, 0.08);
}
.fmTopRow {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.fmLocCopy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.fmNameRow {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.fmName {
  font-size: 16.5px;
  font-weight: 700;
  color: #102921;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fmRad {
  flex-shrink: 0;
  padding: 2px 7px;
  border-radius: 999px;
  background: #edf5f1;
  color: #0f5d46;
  font-size: 11px;
  font-weight: 660;
}
.fmDistRow {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 560;
  color: #6b7280;
}
.fmDistRow.ok { color: #0f5d46; }
.fmDistRow.warn { color: #b45309; }
.fmDot {
  width: 6.5px;
  height: 6.5px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #9ca3af;
}
.fmDistRow.ok .fmDot { background: #0f5d46; }
.fmDistRow.warn .fmDot { background: #d97706; }
.fmDistText {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.fmBtns {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
.fmIconBtn {
  width: 38px;
  height: 38px;
  border-radius: 50%;
  background: #f4f5f2;
  border: 0.5px solid rgba(16, 41, 33, 0.08);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  margin: 0;
}
.fmIconBtn::after { border: 0; }
.fmIconBtn:active { background: #e8ebe6; transform: scale(0.92); }
.fmIconBtn.spinning { background: #edf5f1; border-color: rgba(15, 93, 70, 0.2); }
.fmSpinWrap { display: flex; align-items: center; justify-content: center; }
.fmSpinWrap.on { animation: fmSpin 0.72s linear infinite; }
@keyframes fmSpin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .fmSpinWrap.on { animation: none; } }
.fmChips {
  margin-top: 12px;
  white-space: nowrap;
}
.fmChipRow {
  display: inline-flex;
  gap: 7px;
}
.fmChip {
  display: inline-flex;
  align-items: center;
  height: 30px;
  padding: 0 11px;
  border-radius: 999px;
  border: 0.5px solid #e0e0d8;
  background: #fafaf7;
  color: #374151;
  font-size: 12px;
  font-weight: 550;
  line-height: 1;
}
.fmChip.on {
  background: #0f5d46;
  border-color: #0f5d46;
  color: #ffffff;
}
</style>
