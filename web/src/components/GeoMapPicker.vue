<script setup>
// 多围栏地图选点（与 FenceEditor 配合）：
// - 底图 / POI / 逆地理编码为 GCJ-02，props.points 与 emit('pick') 均为 WGS84；
// - 只在“高德 GCJ-02 → WGS84”的选点边界转换一次（点击、搜索、拖动），浏览器定位与手动输入直接是 WGS84；
// - 所有围栏同时绘制并标注地点名；当前项高亮，点击/拖动图钉可切换或移动对应围栏；
// - 地图 SDK 失败时保留已选点与坐标来源，继续支持手动输入核对。
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { Search, X, MapPin, MapPinOff, Crosshair, Check } from 'lucide-vue-next'
import { loadAMapSDK, searchPlaces, regeocode } from '../amap'
import { wgs84ToGcj02, gcj02ToWgs84, round6 } from '../amapGeo'
import { geoPresets } from '../store'

const props = defineProps({
  // [{ key, index, name, lat, lng, radius_m, source, accuracy }]；WGS84；无效坐标的点自动忽略绘制
  points: { type: Array, default: () => [] },
  activeKey: { type: [String, Number], default: null },
  // 仅作为无已选点时的地图初始视野，绝不写入实际围栏
  campus: { type: String, default: '' },
})
const emit = defineEmits(['pick', 'select'])

const TEMP_KEY = '__pending__'
const keyStr = (k) => (k == null ? '' : String(k))
const validCoords = (lat, lng) =>
  typeof lat === 'number' &&
  typeof lng === 'number' &&
  Number.isFinite(lat) &&
  Number.isFinite(lng) &&
  Math.abs(lat) <= 90 &&
  Math.abs(lng) <= 180 &&
  !(lat === 0 && lng === 0)
const clampRadius = (r) => Math.min(500, Math.max(30, Number(r) || 150))
const approxWgs = (a, b) => Math.abs(a - b) <= 1.5e-6
const esc = (s) =>
  String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])
const sourceLabel = (s) => {
  const v = String(s || '')
  if (!v) return '已选择位置'
  if (v.startsWith('preset:')) return '校区预设（' + v.slice(7) + '）'
  return { amap: '高德选点', locate: '当前定位', manual: '手动输入', saved: '已保存位置' }[v] || v
}

const validPoints = computed(() => {
  const out = []
  for (const p of props.points || []) {
    if (!p) continue
    const lat = typeof p.lat === 'number' ? p.lat : p.lat === null || p.lat === '' || p.lat === undefined ? NaN : Number(p.lat)
    const lng = typeof p.lng === 'number' ? p.lng : p.lng === null || p.lng === '' || p.lng === undefined ? NaN : Number(p.lng)
    if (!validCoords(lat, lng)) continue
    const r = typeof p.radius_m === 'number' ? p.radius_m : Number(p.radius_m)
    out.push({ ...p, lat, lng, radius_m: Number.isFinite(r) ? r : 150 })
  }
  return out
})
const activeK = computed(() => keyStr(props.activeKey))
const activePoint = computed(() => validPoints.value.find((p) => keyStr(p.key) === activeK.value) || null)

const wrapEl = ref(null)
const mapEl = ref(null)
const searchInput = ref(null)
const state = ref('loading')
const failMsg = ref('')
const query = ref('')
const results = ref([])
const searching = ref(false)
const searchMsg = ref('')
const showResults = ref(false)
const addresses = reactive({})
const addrLoading = reactive({})
const addrFailed = reactive({})

let sdk = null
let map = null
let draggingKey = ''
const markers = new Map()
const circles = new Map()
const localPoints = new Map() // key -> { wgsLat, wgsLng, gcjLat, gcjLng }；记录最近一次落图坐标，避免二次转换与回写漂移
const lastAddr = new Map() // key -> { lat, lng, source }
const addrSeq = new Map()
const regeoTimers = new Map()
let searchSeq = 0
let searchTimer
let resizeTimers = []
let markerClickAt = 0

const hasActiveCoords = computed(() => !!activePoint.value)
const canSearch = computed(() => state.value === 'ready' && query.value.trim().length > 0 && !searching.value)

function pointOf(p) {
  if (!p) return null
  let lng, lat
  if (typeof p.getLng === 'function') {
    lng = p.getLng()
    lat = p.getLat()
  } else if (Array.isArray(p)) {
    lng = p[0]
    lat = p[1]
  } else {
    lng = p.lng
    lat = p.lat
  }
  lng = Number(lng)
  lat = Number(lat)
  if (!Number.isFinite(lng) || !Number.isFinite(lat) || Math.abs(lng) > 180 || Math.abs(lat) > 90) return null
  return [lng, lat]
}

function campusPreset() {
  return geoPresets[props.campus] || geoPresets['紫霄中区']
}
function initialCenter() {
  const p = activePoint.value || validPoints.value[0]
  const wgs = p || campusPreset()
  const g = wgs84ToGcj02(wgs.lat, wgs.lng)
  return [g.lng, g.lat]
}

// 取某点用于落图的 GCJ-02 坐标：若与最近一次落图/选点 WGS84 一致，沿用当时的 GCJ-02（避免往返抖动）。
function gcjFor(p, updateLocal = true) {
  const ks = keyStr(p.key)
  const local = localPoints.get(ks)
  if (local && approxWgs(local.wgsLat, p.lat) && approxWgs(local.wgsLng, p.lng)) {
    return { lng: local.gcjLng, lat: local.gcjLat, changed: false }
  }
  const g = wgs84ToGcj02(p.lat, p.lng)
  if (updateLocal) localPoints.set(ks, { wgsLat: p.lat, wgsLng: p.lng, gcjLat: g.lat, gcjLng: g.lng })
  return { lng: g.lng, lat: g.lat, changed: true }
}

const PIN_SVG = (active) =>
  `<svg width="${active ? 38 : 32}" height="${active ? 46 : 40}" viewBox="0 0 34 42" xmlns="http://www.w3.org/2000/svg"><ellipse cx="17" cy="39.2" rx="7" ry="2.2" fill="rgba(40, 34, 24, .26)"/><path d="M17 1.8C9.2 1.8 3 8 3 15.8c0 9.8 11.4 20.2 13.2 21.8a1.15 1.15 0 0 0 1.6 0C19.6 36 31 25.6 31 15.8 31 8 24.8 1.8 17 1.8z" fill="${active ? '#1E4B3B' : '#4E7568'}" stroke="#fff" stroke-width="2.4"/><circle cx="17" cy="15.8" r="5.3" fill="#fff"/><circle cx="17" cy="15.8" r="2.1" fill="${active ? '#1E4B3B' : '#4E7568'}"/></svg>`
function pinHtml(p, active) {
  const label = String(p.name || '').trim() || `第 ${Number(p.index ?? 0) + 1} 处`
  return `<div class="geoMapPin geoFencePin${active ? ' is-active' : ''}"><span class="geoFenceLbl">${esc(label)}</span>${PIN_SVG(active)}</div>`
}
function circleOptions(active) {
  return {
    strokeColor: active ? '#1E4B3B' : '#5E8577',
    strokeWeight: active ? 2.5 : 1.6,
    strokeOpacity: active ? 0.95 : 0.68,
    fillColor: active ? '#1E4B3B' : '#5E8577',
    fillOpacity: active ? 0.17 : 0.07,
    zIndex: active ? 60 : 50,
    clickable: false,
    bubble: true,
  }
}

function upsertMarker(p, gcj, active) {
  if (!sdk || !map) return
  const ks = keyStr(p.key)
  let m = markers.get(ks)
  if (!m) {
    m = new sdk.Marker({
      position: [gcj.lng, gcj.lat],
      draggable: true,
      anchor: 'bottom-center',
      content: pinHtml(p, active),
      zIndex: active ? 130 : 110,
    })
    m.on('click', () => {
      markerClickAt = Date.now()
      emit('select', p.key)
    })
    m.on('dragstart', () => {
      markerClickAt = Date.now()
      draggingKey = ks
      emit('select', p.key)
    })
    m.on('dragend', () => {
      draggingKey = ''
      const pos = pointOf(m.getPosition())
      if (pos) applyGcjPoint(p.key, pos[0], pos[1], { source: 'amap', zoom: false })
    })
    m.setMap(map)
    markers.set(ks, m)
  }
  if (draggingKey !== ks) {
    m.setPosition([gcj.lng, gcj.lat])
    m.setContent(pinHtml(p, active))
    try {
      m.setzIndex?.(active ? 130 : 110)
    } catch {}
    m.setMap(map)
  }
}

function upsertCircle(p, gcj, active) {
  if (!sdk || !map) return
  const ks = keyStr(p.key)
  const rad = clampRadius(p.radius_m)
  let entry = circles.get(ks)
  if (entry && (entry.active !== active || entry.radius !== rad)) {
    try {
      entry.circle.setMap(null)
    } catch {}
    circles.delete(ks)
    entry = null
  }
  if (!entry) {
    try {
      const circle = new sdk.Circle({ center: [gcj.lng, gcj.lat], radius: rad, ...circleOptions(active) })
      circle.setMap(map)
      entry = { circle, active, radius: rad }
      circles.set(ks, entry)
    } catch {
      return
    }
  }
  if (draggingKey !== ks) {
    try {
      entry.circle.setCenter([gcj.lng, gcj.lat])
      entry.circle.setRadius(rad)
      entry.circle.setMap(map)
    } catch {}
  }
}

function removeOverlay(ks) {
  try {
    if (markers.has(ks)) markers.get(ks).setMap(null)
    if (circles.has(ks)) circles.get(ks).circle.setMap(null)
  } catch {}
  markers.delete(ks)
  circles.delete(ks)
  localPoints.delete(ks)
}

function syncAll(opts = {}) {
  if (state.value !== 'ready' || !map || !sdk) return
  const pts = validPoints.value
  const seen = new Set()
  for (const p of pts) {
    const ks = keyStr(p.key)
    seen.add(ks)
    const gcj = gcjFor(p, true)
    const active = ks === activeK.value
    upsertMarker(p, gcj, active)
    upsertCircle(p, gcj, active)
  }
  for (const ks of [...markers.keys()]) if (!seen.has(ks)) removeOverlay(ks)
  for (const ks of [...circles.keys()]) {
    if (!seen.has(ks)) {
      try {
        circles.get(ks).circle.setMap(null)
      } catch {}
      circles.delete(ks)
    }
  }
  if (opts.center) {
    const p = activePoint.value || pts[0]
    if (p) {
      const gcj = gcjFor(p, false)
      map.setZoomAndCenter(opts.zoom || 16, [gcj.lng, gcj.lat], false)
    }
  }
}

// ---- 地址解析（输入 GCJ-02） ----
function setAddress(key, desc) {
  const ks = keyStr(key)
  const seq = (addrSeq.get(ks) || 0) + 1
  addrSeq.set(ks, seq)
  addrLoading[ks] = false
  delete addrFailed[ks]
  if (desc) addresses[ks] = desc
  else delete addresses[ks]
}
function geocode(key, gcjLng, gcjLat) {
  const ks = keyStr(key)
  const seq = (addrSeq.get(ks) || 0) + 1
  addrSeq.set(ks, seq)
  addrLoading[ks] = true
  delete addrFailed[ks]
  regeocode(gcjLng, gcjLat)
    .then((d) => {
      if (addrSeq.get(ks) !== seq) return
      const addr = String(d?.address || '').trim()
      if (addr) addresses[ks] = addr
      else delete addresses[ks]
    })
    .catch(() => {
      if (addrSeq.get(ks) !== seq) return
      delete addresses[ks]
      addrFailed[ks] = true
    })
    .finally(() => {
      if (addrSeq.get(ks) === seq) addrLoading[ks] = false
    })
}
function scheduleRegeo(key, gcj, delay = 0) {
  const ks = keyStr(key)
  const exist = regeoTimers.get(ks)
  if (exist) {
    clearTimeout(exist)
    regeoTimers.delete(ks)
  }
  if (delay <= 0) {
    geocode(key, gcj.lng, gcj.lat)
    return
  }
  regeoTimers.set(
    ks,
    setTimeout(() => {
      regeoTimers.delete(ks)
      geocode(key, gcj.lng, gcj.lat)
    }, delay),
  )
}
// 外部（手动输入/当前定位/校区预设/已保存）坐标变化时，更新来源与地址。
function ensureAddresses() {
  for (const p of validPoints.value) {
    const ks = keyStr(p.key)
    const prev = lastAddr.get(ks)
    if (prev && prev.lat === p.lat && prev.lng === p.lng && prev.source === (p.source || '')) continue
    lastAddr.set(ks, { lat: p.lat, lng: p.lng, source: p.source || '' })
    const gcj = gcjFor(p, false)
    const timer = regeoTimers.get(ks)
    if (timer) {
      clearTimeout(timer)
      regeoTimers.delete(ks)
    }
    delete addresses[ks]
    delete addrFailed[ks]
    scheduleRegeo(p.key, gcj, p.source === 'manual' ? 450 : 0)
  }
}

// 用户在地图上选点 / 搜索结果 / 拖动图钉：GCJ-02 → WGS84（仅此一次），回传父组件。
function applyGcjPoint(key, gcjLng, gcjLat, opts = {}) {
  if (!Number.isFinite(gcjLng) || !Number.isFinite(gcjLat) || Math.abs(gcjLng) > 180 || Math.abs(gcjLat) > 90) return
  const w = gcj02ToWgs84(gcjLat, gcjLng)
  const lat = round6(w.lat)
  const lng = round6(w.lng)
  if (!validCoords(lat, lng)) return
  const ks = keyStr(key ?? TEMP_KEY)
  localPoints.set(ks, { wgsLat: lat, wgsLng: lng, gcjLat, gcjLng })
  const source = opts.source || 'amap'
  lastAddr.set(ks, { lat, lng, source })
  if (opts.description) setAddress(ks, opts.description)
  else scheduleRegeo(ks, { lng: gcjLng, lat: gcjLat }, 0)
  const p = validPoints.value.find((x) => keyStr(x.key) === ks)
  if (sdk && map) {
    // 立即落图，父组件异步回写后 syncAll 会识别同一坐标并沿用此次 GCJ-02，不再二次转换或漂移
    const temp = p || {
      key: key ?? TEMP_KEY,
      index: 0,
      name: '',
      lat,
      lng,
      radius_m: clampRadius(150),
      source,
      accuracy: opts.accuracy ?? null,
    }
    const active = keyStr(props.activeKey) === ks
    upsertMarker(temp, { lng: gcjLng, lat: gcjLat }, active || !p)
    upsertCircle(temp, { lng: gcjLng, lat: gcjLat }, active || !p)
    if (opts.zoom === 17 || opts.zoom === 16) map.setZoomAndCenter(opts.zoom, [gcjLng, gcjLat], true)
  }
  emit('pick', {
    key: key ?? null,
    lat,
    lng,
    source,
    description: opts.description || '',
    accuracy: opts.accuracy ?? null,
  })
}

function destroyMap() {
  clearTimeout(searchTimer)
  resizeTimers.forEach((t) => clearTimeout(t))
  resizeTimers = []
  try {
    for (const m of markers.values()) m.setMap(null)
    for (const c of circles.values()) c.circle.setMap(null)
    if (map) map.destroy()
  } catch {}
  markers.clear()
  circles.clear()
  localPoints.clear()
  draggingKey = ''
  map = null
  sdk = null
}

async function initMap() {
  destroyMap()
  state.value = 'loading'
  failMsg.value = ''
  try {
    const AMap = await loadAMapSDK()
    if (!mapEl.value) return
    sdk = AMap
    map = new AMap.Map(mapEl.value, {
      viewMode: '2D',
      zoom: 16,
      center: initialCenter(),
      resizeEnable: true,
      scrollWheel: false,
      doubleClickZoom: true,
    })
    map.on('click', (e) => {
      if (Date.now() - markerClickAt < 350) return
      const p = pointOf(e && e.lnglat)
      if (!p) return
      applyGcjPoint(props.activeKey, p[0], p[1], { source: 'amap', zoom: Math.max(16, map?.getZoom?.() || 16) })
    })
    state.value = 'ready'
    await nextTick()
    syncAll({ center: true, zoom: 16 })
    ;[140, 420, 720].forEach((ms) =>
      resizeTimers.push(
        setTimeout(() => {
          try {
            map?.resize?.()
          } catch {}
        }, ms),
      ),
    )
  } catch (e) {
    state.value = 'failed'
    failMsg.value = (e && e.message) || '高德地图加载失败，请稍后重试'
  }
}

function onFocus() {
  if (state.value === 'ready' && query.value.trim() && (results.value.length || searchMsg.value)) showResults.value = true
}
function onInput() {
  showResults.value = true
  clearTimeout(searchTimer)
  searchSeq++
  if (!query.value.trim()) {
    results.value = []
    searchMsg.value = ''
    searching.value = false
    return
  }
  searching.value = true
  results.value = []
  searchMsg.value = ''
  searchTimer = setTimeout(runSearch, 450)
}
async function runSearch() {
  clearTimeout(searchTimer)
  const kw = query.value.trim()
  if (state.value !== 'ready' || !kw) {
    searching.value = false
    return
  }
  const seq = ++searchSeq
  searching.value = true
  searchMsg.value = ''
  showResults.value = true
  try {
    const d = await searchPlaces(kw, '莆田')
    if (seq !== searchSeq) return
    results.value = Array.isArray(d?.items) ? d.items : []
    if (!results.value.length) searchMsg.value = '没有找到相关地点，换个关键词或直接点击地图选点'
  } catch (e) {
    if (seq !== searchSeq) return
    results.value = []
    searchMsg.value = (e && e.message) || '搜索失败，请稍后重试；也可直接点击地图选点'
  } finally {
    if (seq === searchSeq) searching.value = false
  }
}
function pickResult(p) {
  if (!p) return
  clearTimeout(searchTimer)
  searchSeq++
  searching.value = false
  showResults.value = false
  results.value = []
  searchMsg.value = ''
  query.value = p.name || ''
  searchInput.value?.blur?.()
  const lng = Number(p.lng)
  const lat = Number(p.lat)
  if (!Number.isFinite(lng) || !Number.isFinite(lat)) return
  const desc = [p.district, p.address].filter(Boolean).join(' · ')
  applyGcjPoint(props.activeKey, lng, lat, { source: 'amap', zoom: 17, description: desc })
}
function clearSearch() {
  clearTimeout(searchTimer)
  searchSeq++
  query.value = ''
  results.value = []
  searchMsg.value = ''
  searching.value = false
  showResults.value = false
  nextTick(() => searchInput.value?.focus())
}
function zoomBy(delta) {
  if (!map) return
  try {
    const z = Math.min(19, Math.max(4, (map.getZoom?.() || 16) + delta))
    const c = pointOf(map.getCenter?.())
    if (c) map.setZoomAndCenter(z, c, false)
    else map.setZoom?.(z)
  } catch {}
}
function focusKey(key) {
  const ks = keyStr(key ?? props.activeKey)
  if (!map || !ks) return
  const p = validPoints.value.find((x) => keyStr(x.key) === ks)
  if (!p) return
  try {
    const gcj = gcjFor(p, false)
    map.setZoomAndCenter(Math.max(16, map.getZoom?.() || 16), [gcj.lng, gcj.lat], true)
  } catch {}
}
function onDocPointerDown(e) {
  if (wrapEl.value && !wrapEl.value.contains(e.target)) showResults.value = false
}

watch(
  () => [props.points, props.activeKey],
  () => {
    if (state.value === 'ready') syncAll()
    ensureAddresses()
  },
  { deep: true, immediate: true },
)

onMounted(() => {
  document.addEventListener('pointerdown', onDocPointerDown, true)
  initMap()
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocPointerDown, true)
  regeoTimers.forEach((t) => clearTimeout(t))
  regeoTimers.clear()
  destroyMap()
})
defineExpose({ focusKey })
</script>

<template>
  <div ref="wrapEl" class="geoPicker">
    <div class="geoSearchWrap">
      <div class="geoSearchBar" :class="{ disabled: state !== 'ready' }">
        <Search :size="15" class="geoSearchIc" aria-hidden="true" />
        <input
          ref="searchInput"
          v-model="query"
          type="text"
          class="geoSearchInput"
          :disabled="state !== 'ready'"
          placeholder="搜索地点，如 李文正图书馆 / 渭庄餐厅 / 紫霄中区"
          aria-label="搜索地点"
          autocomplete="off"
          @focus="onFocus"
          @input="onInput"
          @keydown.enter.prevent="runSearch"
          @keydown.esc="showResults = false"
        />
        <button v-if="query" type="button" class="geoSearchClear" aria-label="清空搜索" @click="clearSearch">
          <X :size="13" aria-hidden="true" />
        </button>
        <button type="button" class="geoSearchGo" :disabled="!canSearch" @click="runSearch">
          {{ searching ? '搜索中' : '搜索' }}
        </button>
      </div>
      <div
        v-if="showResults && query.trim() && (searching || results.length || searchMsg)"
        class="geoResults"
        role="listbox"
        aria-label="地点搜索结果"
      >
        <div v-if="searching && !results.length" class="geoResultsState">
          <span class="geoSpinSm"></span>正在搜索“{{ query.trim() }}”…
        </div>
        <template v-else-if="results.length">
          <button
            v-for="p in results"
            :key="(p.id || '') + p.name + p.lng"
            type="button"
            class="geoResult"
            role="option"
            @click="pickResult(p)"
          >
            <span class="geoResultIc"><MapPin :size="15" aria-hidden="true" /></span>
            <span class="geoResultBody">
              <strong>{{ p.name }}</strong>
              <small>{{ [p.district, p.address].filter(Boolean).join(' · ') || [p.city, p.province].filter(Boolean).join(' · ') }}</small>
            </span>
          </button>
        </template>
        <div v-else-if="searchMsg" class="geoResultsState">{{ searchMsg }}</div>
      </div>
    </div>

    <div class="geoMapBox" :class="'is-' + state">
      <div ref="mapEl" class="geoMapCanvas" role="application" aria-label="高德地图多围栏选点"></div>
      <div v-if="state === 'loading'" class="geoMapCover">
        <span class="geoSpin"></span>
        <strong>正在加载高德地图…</strong>
      </div>
      <div v-else-if="state === 'failed'" class="geoMapCover geoMapFallback">
        <div class="geoFallbackIc"><MapPinOff :size="20" aria-hidden="true" /></div>
        <strong>高德地图暂不可用</strong>
        <span>{{ failMsg }}</span>
        <div class="geoFallbackActs">
          <button type="button" class="geoRetryBtn" @click="initMap">重新加载地图</button>
          <span>已选点位与坐标会保留，可在下方手动填写或核对经纬度</span>
        </div>
      </div>
      <template v-else-if="state === 'ready'">
        <div class="geoMapTip"><MapPin :size="11" aria-hidden="true" />点击地图选点 · 点图钉切换 · 拖图钉微调</div>
        <div class="geoMapDatum">底图 GCJ-02 · 存储 WGS84</div>
        <div class="geoMapTools">
          <button type="button" title="放大" aria-label="放大地图" @click="zoomBy(1)">+</button>
          <button type="button" title="缩小" aria-label="缩小地图" @click="zoomBy(-1)">−</button>
          <button v-if="hasActiveCoords" type="button" title="回到当前围栏中心" aria-label="回到当前围栏中心" @click="focusKey(activeKey)">
            <Crosshair :size="14" aria-hidden="true" />
          </button>
        </div>
      </template>
    </div>

    <div class="geoPicked" :class="{ empty: !activePoint }">
      <div class="geoPickedIc"><MapPin :size="16" aria-hidden="true" /></div>
      <div class="geoPickedBody">
        <template v-if="!activePoint">
          <strong>尚未选择场地中心</strong>
          <span>搜索地点、点击地图、拖动图钉，或在下方手动填写经纬度</span>
        </template>
        <template v-else>
          <strong v-if="addrLoading[activeK]">正在获取地址…</strong>
          <strong v-else>{{ addresses[activeK] || (activePoint.source === 'manual' ? '手动输入坐标' : '已选择地图位置') }}</strong>
          <span class="geoPickedMeta">
            <em class="geoSource">{{ sourceLabel(activePoint.source) }}</em>
            <template v-if="activePoint.accuracy"> ±{{ Math.round(activePoint.accuracy) }} 米</template>
            · WGS84 {{ Number(activePoint.lat).toFixed(6) }}, {{ Number(activePoint.lng).toFixed(6) }} · 围栏 {{ Math.round(activePoint.radius_m) }} 米
          </span>
        </template>
      </div>
      <span v-if="activePoint" class="geoPickedOk"><Check :size="12" aria-hidden="true" />已定位</span>
    </div>
  </div>
</template>
