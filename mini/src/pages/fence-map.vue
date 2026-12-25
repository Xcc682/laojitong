<script setup>
import { ref, computed, watch, nextTick, onBeforeUnmount, getCurrentInstance } from 'vue'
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

const gcjFences = computed(() => fences.value.map(f => {
  const g = wgs84ToGcj02(f.lat, f.lng)
  return { ...f, glat: g.lat, glng: g.lng }
}))
const gcjPos = computed(() => position.value && wgs84ToGcj02(position.value.lat, position.value.lng))
const precision = computed(() => Math.max(1, Math.round(position.value?.accuracy || 0)))

const statusInfo = computed(() => {
  if (!fences.value.length) return { ok: false, tone: 'neutral', text: '暂未配置签到范围' }
  if (!position.value) {
    if (locating.value) return { ok: false, tone: 'neutral', text: '正在获取你的位置…' }
    return { ok: false, tone: 'warn', text: locProblem.value || '定位后可查看是否处于范围内' }
  }
  const acc = Math.max(0, Number(position.value.accuracy) || 0)
  let hit = null
  let best = null
  for (const f of fences.value) {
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
  if (hit) {
    return { ok: true, tone: 'ok', text: `已在「${hit.f.name}」范围内（距中心约 ${Math.round(hit.d)} 米）` }
  }
  return { ok: false, tone: 'warn', text: `距「${best.f.name}」边界约 ${Math.max(1, Math.round(best.over))} 米` }
})

async function fetchFences() {
  if (!id.value) return
  loading.value = true
  err.value = ''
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

// 判断用户当前位置是否距离任一围栏 ≤3km（避免人在外地/模拟器时地图拉远到全国一片蓝）
const userNearCampus = computed(() => {
  if (!position.value || !fences.value.length) return false
  return fences.value.some(f => distMeters(position.value.lat, position.value.lng, f.lat, f.lng) <= 3000)
})
const visualAccuracy = computed(() => Math.min(precision.value, 120))

// #ifdef MP-WEIXIN
const mpCenter = computed(() => {
  const f = gcjFences.value[activeIdx.value] || gcjFences.value[0]
  if (f) return { lat: f.glat, lng: f.glng }
  if (gcjPos.value) return { lat: gcjPos.value.lat, lng: gcjPos.value.lng }
  return { lat: 25.5116, lng: 119.0485 }
})
const mpCircles = computed(() => {
  const list = gcjFences.value.map((f, i) => ({
    latitude: f.glat,
    longitude: f.glng,
    radius: f.radius_m,
    color: i === activeIdx.value ? '#0f5d46dd' : '#0f5d4688',
    fillColor: i === activeIdx.value ? '#0f5d462e' : '#0f5d4618',
    strokeWidth: i === activeIdx.value ? 2.5 : 1.5,
  }))
  // 仅当用户在校区附近且精度合理时绘制极淡精度圈，防止大半径蓝圈铺满全屏
  if (gcjPos.value && userNearCampus.value && precision.value <= 200) {
    list.push({
      latitude: gcjPos.value.lat,
      longitude: gcjPos.value.lng,
      radius: visualAccuracy.value,
      color: '#2563eb44',
      fillColor: '#3b82f614',
      strokeWidth: 1,
    })
  }
  return list
})
const mpMarkers = computed(() => gcjFences.value.map((f, i) => ({
  id: i + 1,
  latitude: f.glat,
  longitude: f.glng,
  iconPath: '/static/pin-fence.png',
  width: 28,
  height: 28,
  anchor: { x: 0.5, y: 0.92 },
  callout: {
    content: `${f.name} · ${f.radius_m}m`,
    display: 'ALWAYS',
    borderRadius: 12,
    padding: 6,
    fontSize: 11,
    color: '#ffffff',
    bgColor: i === activeIdx.value ? '#0f5d46' : '#334155',
  },
})))
const mpIncludePoints = computed(() => {
  const pts = []
  for (const f of gcjFences.value) {
    // 为圆圈四周留出真实边界点，避免单点时微信缩放失常
    const dLat = Math.max(f.radius_m, 120) / 111000
    const dLng = Math.max(f.radius_m, 120) / (111000 * Math.cos(toRad(f.glat)))
    pts.push({ latitude: f.glat + dLat, longitude: f.glng + dLng })
    pts.push({ latitude: f.glat - dLat, longitude: f.glng - dLng })
  }
  if (gcjPos.value && userNearCampus.value) {
    pts.push({ latitude: gcjPos.value.lat, longitude: gcjPos.value.lng })
  }
  return pts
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
      const circle = new AMap.Circle({
        center: c,
        radius: f.radius_m,
        strokeColor: '#0f5d46',
        strokeWeight: active ? 2.5 : 1.5,
        strokeOpacity: active ? 0.9 : 0.6,
        fillColor: '#0f5d46',
        fillOpacity: active ? 0.18 : 0.1,
      })
      const label = new AMap.Marker({
        position: c,
        anchor: 'bottom-center',
        content: `<div style="padding:3px 9px;border-radius:999px;background:${active ? '#0f5d46' : '#334155'};color:#fff;font-size:11.5px;font-weight:600;white-space:nowrap;box-shadow:0 2px 8px rgba(0,0,0,.18)">${f.name} · ${f.radius_m}m</div>`,
      })
      overlays.push(circle, label)
    })
    if (gcjPos.value) {
      const p = [gcjPos.value.lng, gcjPos.value.lat]
      overlays.push(
        new AMap.Circle({ center: p, radius: precision.value, strokeColor: '#2563eb', strokeWeight: 1, strokeOpacity: 0.4, fillColor: '#3b82f6', fillOpacity: 0.14 }),
        new AMap.Marker({ position: p, anchor: 'center', content: '<div style="width:16px;height:16px;border-radius:50%;border:3px solid #fff;background:#2563eb;box-shadow:0 0 0 6px rgba(59,130,246,.22),0 2px 6px rgba(0,0,0,.25)"></div>' }),
      )
    }
    if (overlays.length) {
      map.add(overlays)
      map.setFitView(overlays, false, [70, 50, 190, 50], 17)
    }
  } catch (e) {
    if (turn === epoch) mapFailed.value = true
  }
}
watch([gcjFences, gcjPos, activeIdx], () => { if (!loading.value) renderH5Map() }, { deep: true })
// #endif

onLoad(opt => {
  id.value = opt?.id || ''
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
      <!-- #ifdef MP-WEIXIN -->
      <map
        id="fenceOverviewMap"
        class="fmMap"
        :latitude="mpCenter.lat"
        :longitude="mpCenter.lng"
        :scale="16"
        :circles="mpCircles"
        :markers="mpMarkers"
        :include-points="mpIncludePoints"
        :show-location="true"
      />
      <!-- #endif -->
      <!-- #ifdef H5 -->
      <view v-if="!mapFailed" class="fmCanvas fmMap" aria-label="签到范围地图" />
      <view v-else class="fmMap fmFallback">
        <text class="fmFallbackText">地图暂时无法加载，请稍后重试</text>
      </view>
      <!-- #endif -->

      <view class="fmSheet">
        <view class="fmHead">
          <view class="grow">
            <text class="fmTitle">{{ titleText || '签到范围' }}</text>
            <text class="fmSub">共 {{ fences.length }} 处范围 · 绿圈内可打卡</text>
          </view>
          <button class="fmLocBtn" :disabled="locating" @tap="fetchLoc" aria-label="刷新定位">
            <UniIcons type="refreshempty" size="18" color="#0f5d46" />
          </button>
        </view>
        <view class="fmStatus" :class="statusInfo.tone">
          <view class="fmDot"></view>
          <text class="fmStatusText">{{ statusInfo.text }}</text>
        </view>
        <scroll-view v-if="fences.length > 1" scroll-x class="fmChips">
          <view class="fmChipRow">
            <view
              v-for="(f, i) in fences"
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
  position: relative;
  width: 100%;
  height: calc(100vh - var(--window-top, 0px));
  overflow: hidden;
  background: #f6f6f3;
}
.fmMap {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  left: 0;
  width: 100%;
  height: 100%;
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
  position: fixed;
  left: 14px;
  right: 14px;
  bottom: calc(14px + env(safe-area-inset-bottom));
  z-index: 10;
  max-width: 520px;
  margin: 0 auto;
  padding: 15px 16px 14px;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.96);
  border: 1px solid #e6e6e0;
  box-shadow: 0 10px 30px rgba(16, 41, 33, 0.14);
  -webkit-backdrop-filter: blur(18px);
  backdrop-filter: blur(18px);
}
.fmHead {
  display: flex;
  align-items: center;
  gap: 10px;
}
.fmTitle {
  display: block;
  font-size: 16.5px;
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
  width: 40px;
  height: 40px;
  flex-shrink: 0;
  border-radius: 50%;
  background: #edf5f2;
  border: 1px solid #d5e4de;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0;
  line-height: 0;
  padding: 0;
}
.fmLocBtn:active { background: #dcebe5; }
.fmStatus {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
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
  border: 1px solid #e6e6e0;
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
