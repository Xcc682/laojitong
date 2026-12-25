<script setup>
import { ref, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { onLoad, onShow } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import { request, locate } from '../service'
import { wgs84ToGcj02 } from '../mapPoint'
// #ifdef H5
import { loadMap } from '../attendanceMap'
// #endif

const id = ref('')
const titleText = ref('')
const fences = ref([])
const loading = ref(true)
const err = ref('')
const position = ref(null)
const locating = ref(false)
const locProblem = ref('')
const activeIdx = ref(0)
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
  return gcjFences.value.some(f => distMeters(position.value.lat, position.value.lng, f.lat, f.lng) <= 3000)
})

const statusInfo = computed(() => {
  if (!gcjFences.value.length) return { ok: false, tone: 'neutral', text: '暂未设置签到范围' }
  if (!position.value) {
    if (locating.value) return { ok: false, tone: 'neutral', text: '正在获取位置…' }
    return { ok: false, tone: 'warn', text: locProblem.value || '开启定位可查看是否在范围内' }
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
  if (hit) return { ok: true, tone: 'ok', text: `已在「${hit.f.name}」范围内（距中心 ${Math.round(hit.d)} 米）` }
  return { ok: false, tone: 'warn', text: `距「${best.f.name}」边界约 ${Math.max(1, Math.round(best.over))} 米` }
})

async function fetchFences() {
  if (!id.value) return
  loading.value = true
  err.value = ''
  mapFailed.value = false
  try {
    const res = await request('/activities/' + encodeURIComponent(id.value) + '/fences')
    titleText.value = res.title || ''
    fences.value = Array.isArray(res.fences) ? res.fences : []
    activeIdx.value = 0
  } catch (e) {
    err.value = e?.message || '无法加载签到范围'
  } finally {
    loading.value = false
  }
}

async function fetchLoc() {
  locating.value = true
  locProblem.value = ''
  try {
    position.value = await locate()
  } catch (e) {
    locProblem.value = e?.code === 'PERMISSION' ? '定位权限未开启' : e?.code === 'INSECURE' ? '定位需要 HTTPS' : '暂时无法获取定位'
  } finally {
    locating.value = false
  }
}

function focusFence(i) {
  activeIdx.value = i
  // #ifdef H5
  const f = gcjFences.value[i]
  if (map && f) map.setCenter([f.glng, f.glat], true)
  // #endif
}

// #ifdef MP-WEIXIN
const mpReady = computed(() => gcjFences.value.length > 0 && !mapFailed.value)
const mpCenter = computed(() => {
  const f = gcjFences.value[activeIdx.value] || gcjFences.value[0]
  return f ? { lat: f.glat, lng: f.glng } : { lat: 25.5091, lng: 119.0528 }
})
// 用确定性公式直接算 scale，彻底避免 include-points 在 iOS 微信里缩放到海洋(0,0)
const mpScale = computed(() => {
  const f = gcjFences.value[activeIdx.value] || gcjFences.value[0]
  if (!f) return 16
  if (f.radius_m <= 100) return 17
  if (f.radius_m <= 250) return 16
  if (f.radius_m <= 600) return 15
  return 14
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
      radius: Math.min(precision.value, 100),
      color: '#2563eb44',
      fillColor: '#3b82f614',
      strokeWidth: 1,
    })
  }
  return list
})
const mpMarkers = computed(() =>
  gcjFences.value.map((f, i) => ({
    id: i + 1,
    latitude: f.glat,
    longitude: f.glng,
    iconPath: '/static/pin-fence.png',
    width: 28,
    height: 28,
    anchor: { x: 0.5, y: 0.92 },
    callout: {
      content: `${f.name} · ${f.radius_m}m`,
      display: 'BYCLICK',
      borderRadius: 10,
      padding: 6,
      fontSize: 12,
      color: '#ffffff',
      bgColor: '#0f5d46',
    },
  })),
)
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
          content: `<div style="padding:3px 9px;border-radius:999px;background:${active ? '#0f5d46' : '#334155'};color:#fff;font-size:11.5px;font-weight:600;white-space:nowrap;box-shadow:0 2px 8px rgba(0,0,0,.18)">${f.name} · ${f.radius_m}m</div>`,
        }),
      )
    })
    if (gcjPos.value && userNearCampus.value) {
      const p = [gcjPos.value.lng, gcjPos.value.lat]
      overlays.push(
        new AMap.Circle({ center: p, radius: Math.min(precision.value, 100), strokeColor: '#2563eb', strokeWeight: 1, strokeOpacity: 0.4, fillColor: '#3b82f6', fillOpacity: 0.12 }),
        new AMap.Marker({ position: p, anchor: 'center', content: '<div style="width:15px;height:15px;border-radius:50%;border:3px solid #fff;background:#2563eb;box-shadow:0 0 0 5px rgba(59,130,246,.2)"></div>' }),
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
          :latitude="mpCenter.lat"
          :longitude="mpCenter.lng"
          :scale="mpScale"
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

      <!-- 普通流式底部卡片，绝不被原生地图遮挡 -->
      <view class="fmSheet">
        <view class="fmHead">
          <view class="grow">
            <text class="fmTitle">{{ titleText || '签到范围' }}</text>
            <text class="fmSub">共 {{ gcjFences.length }} 处范围 · 绿圈内可打卡</text>
          </view>
          <button class="fmLocBtn" :disabled="locating" @tap="fetchLoc" aria-label="刷新定位">
            <UniIcons type="refreshempty" size="18" color="#0f5d46" />
          </button>
        </view>
        <view class="fmStatus" :class="statusInfo.tone">
          <view class="fmDot"></view>
          <text class="fmStatusText">{{ statusInfo.text }}</text>
        </view>
        <scroll-view v-if="gcjFences.length" scroll-x class="fmChips">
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
  flex: none;
  width: 100%;
  padding: 15px 16px calc(16px + env(safe-area-inset-bottom));
  background: #ffffff;
  border-top: 0.5px solid rgba(16, 41, 33, 0.08);
  box-shadow: 0 -4px 16px rgba(16, 41, 33, 0.06);
}
.fmHead {
  display: flex;
  align-items: center;
  gap: 10px;
}
.fmTitle {
  display: block;
  font-size: 16px;
  font-weight: 700;
  color: var(--ink);
  line-height: 1.35;
}
.fmSub {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.4;
}
.fmLocBtn {
  width: 38px;
  height: 38px;
  flex-shrink: 0;
  border-radius: 50%;
  background: #edf5f2;
  border: 1px solid #d5e4de;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  margin: 0;
}
.fmLocBtn::after { border: 0; }
.fmLocBtn:active { background: #dcebe5; }
.fmStatus {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 11px;
  padding: 9px 12px;
  border-radius: 10px;
  background: #f4f5f6;
  color: #4b5563;
  font-size: 13px;
  font-weight: 550;
  line-height: 1.4;
}
.fmStatus.ok { background: #edf5f2; color: #0f5d46; }
.fmStatus.warn { background: #fef5e7; color: #92400e; }
.fmDot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #9ca3af;
}
.fmStatus.ok .fmDot { background: #0f5d46; }
.fmStatus.warn .fmDot { background: #d97706; }
.fmStatusText { flex: 1; min-width: 0; }
.fmChips {
  margin-top: 10px;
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
