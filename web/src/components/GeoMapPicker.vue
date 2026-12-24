<script setup>
// 高德地图选点：搜索地点、点击地图、拖动图钉；底图 GCJ-02 展示，v-model 双向绑定 WGS84 坐标。
// 地图不可用时（未配置 Key / 断网）自动降级为提示，表单仍可继续用校区预设或手动经纬度。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Search, X, MapPin, MapPinOff, Crosshair, Check } from 'lucide-vue-next'
import { loadAMapSDK, searchPlaces, regeocode } from '../amap'
import { wgs84ToGcj02, gcj02ToWgs84, round6 } from '../amapGeo'

const props = defineProps({
  lat: { type: Number, default: null },
  lng: { type: Number, default: null },
  radius: { type: Number, default: 150 },
})
const emit = defineEmits(['update:lat', 'update:lng'])

const PIN_HTML =
  '<div class="geoMapPin"><svg width="34" height="42" viewBox="0 0 34 42" xmlns="http://www.w3.org/2000/svg"><ellipse cx="17" cy="39.2" rx="7" ry="2.2" fill="rgba(40, 34, 24, .26)"/><path d="M17 1.8C9.2 1.8 3 8 3 15.8c0 9.8 11.4 20.2 13.2 21.8a1.15 1.15 0 0 0 1.6 0C19.6 36 31 25.6 31 15.8 31 8 24.8 1.8 17 1.8z" fill="#1E4B3B" stroke="#fff" stroke-width="2.4"/><circle cx="17" cy="15.8" r="5.3" fill="#fff"/><circle cx="17" cy="15.8" r="2.1" fill="#1E4B3B"/></svg></div>'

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
const address = ref('')
const addressLoading = ref(false)

let sdk = null
let map = null
let marker = null
let circle = null
let lastPicked = null
let geoSeq = 0
let searchSeq = 0
let searchTimer
let resizeTimers = []

const validCoords = (lat, lng) =>
  typeof lat === 'number' &&
  typeof lng === 'number' &&
  Number.isFinite(lat) &&
  Number.isFinite(lng) &&
  Math.abs(lat) <= 90 &&
  Math.abs(lng) <= 180 &&
  !(lat === 0 && lng === 0)

const hasCoords = computed(() => validCoords(props.lat, props.lng))
const canSearch = computed(() => state.value === 'ready' && query.value.trim().length > 0 && !searching.value)
const radius = computed(() => Math.min(500, Math.max(30, Number(props.radius) || 150)))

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

function initialCenter() {
  if (hasCoords.value) {
    const g = wgs84ToGcj02(props.lat, props.lng)
    return [g.lng, g.lat]
  }
  const g = wgs84ToGcj02(25.5118, 119.04833)
  return [g.lng, g.lat]
}

function placeOverlay(point, opts = {}) {
  if (!sdk || !map) return
  if (!marker) {
    marker = new sdk.Marker({
      position: point,
      draggable: true,
      anchor: 'bottom-center',
      content: PIN_HTML,
      zIndex: 120,
    })
    marker.on('dragend', () => {
      const p = pointOf(marker && marker.getPosition())
      if (p) applyPoint(p[0], p[1], { center: false })
    })
  }
  marker.setPosition(point)
  marker.setMap(map)
  if (!circle) {
    try {
      circle = new sdk.Circle({
        center: point,
        radius: radius.value,
        strokeColor: '#1E4B3B',
        strokeWeight: 2,
        strokeOpacity: 0.85,
        fillColor: '#1E4B3B',
        fillOpacity: 0.12,
        zIndex: 50,
        clickable: false,
        bubble: true,
      })
    } catch {
      circle = null
    }
  }
  if (circle) {
    circle.setCenter(point)
    circle.setRadius(radius.value)
    circle.setMap(map)
  }
  if (opts.center !== false) map.setZoomAndCenter(opts.zoom || 16, point, true)
}

function clearOverlay() {
  try {
    if (marker) marker.setMap(null)
    if (circle) circle.setMap(null)
  } catch {}
  lastPicked = null
  geoSeq++
  address.value = ''
  addressLoading.value = false
}

async function resolveAddress(point, description = '') {
  const seq = ++geoSeq
  if (description) {
    address.value = description
    addressLoading.value = false
    return
  }
  address.value = ''
  addressLoading.value = true
  try {
    const d = await regeocode(point[0], point[1])
    if (seq !== geoSeq) return
    address.value = String(d?.address || '').trim() || '已选择地图位置（未解析到详细地址）'
  } catch {
    if (seq !== geoSeq) return
    address.value = '已选择地图位置（地址暂不可用）'
  } finally {
    if (seq === geoSeq) addressLoading.value = false
  }
}

// 用户在地图上选点 / 搜索结果 / 拖动图钉：GCJ-02 → WGS84 后回写表单。
function applyPoint(gcjLng, gcjLat, opts = {}) {
  if (!Number.isFinite(gcjLng) || !Number.isFinite(gcjLat) || Math.abs(gcjLng) > 180 || Math.abs(gcjLat) > 90) return
  const point = [gcjLng, gcjLat]
  const w = gcj02ToWgs84(gcjLat, gcjLng)
  const lat = round6(w.lat)
  const lng = round6(w.lng)
  if (!validCoords(lat, lng)) return
  lastPicked = { lat, lng }
  placeOverlay(point, opts)
  resolveAddress(point, opts.description || '')
  emit('update:lat', lat)
  emit('update:lng', lng)
}

// 外部（校区预设 / 使用当前定位 / 手动输入）修改坐标：WGS84 → GCJ-02 后移动地图与图钉。
function syncFromProps(lat, lng, initial = false) {
  if (state.value !== 'ready' || !map) return
  if (!validCoords(lat, lng)) {
    clearOverlay()
    return
  }
  if (lastPicked && Math.abs(lastPicked.lat - lat) < 2e-7 && Math.abs(lastPicked.lng - lng) < 2e-7) return
  lastPicked = null
  const g = wgs84ToGcj02(lat, lng)
  const point = [g.lng, g.lat]
  placeOverlay(point, { center: true, zoom: initial ? 16 : 17 })
  resolveAddress(point)
}

watch(
  () => [props.lat, props.lng],
  ([lat, lng]) => syncFromProps(lat, lng),
)
watch(radius, (r) => {
  if (circle) {
    try {
      circle.setRadius(r)
    } catch {}
  }
})

function destroyMap() {
  clearTimeout(searchTimer)
  resizeTimers.forEach((t) => clearTimeout(t))
  resizeTimers = []
  try {
    if (marker) marker.setMap(null)
    if (circle) circle.setMap(null)
    if (map) map.destroy()
  } catch {}
  map = null
  marker = null
  circle = null
  sdk = null
  lastPicked = null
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
      const p = pointOf(e && e.lnglat)
      if (p) applyPoint(p[0], p[1], { zoom: Math.max(16, map?.getZoom?.() || 16) })
    })
    state.value = 'ready'
    await nextTick()
    syncFromProps(props.lat, props.lng, true)
    ;[140, 420, 720].forEach((ms) => resizeTimers.push(setTimeout(() => { try { map?.resize?.() } catch {} }, ms)))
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
  const desc = [p.district, p.address].filter(Boolean).join(' · ')
  applyPoint(Number(p.lng), Number(p.lat), { zoom: 17, description: desc })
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
function focusMarker() {
  if (!map || !hasCoords.value) return
  const g = wgs84ToGcj02(props.lat, props.lng)
  map.setZoomAndCenter(17, [g.lng, g.lat], true)
}
function onDocPointerDown(e) {
  if (wrapEl.value && !wrapEl.value.contains(e.target)) showResults.value = false
}

onMounted(() => {
  document.addEventListener('pointerdown', onDocPointerDown, true)
  initMap()
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocPointerDown, true)
  destroyMap()
})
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
          placeholder="搜索地点，如 莆田学院紫霄校区 / 食堂 / 图书馆"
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
      <div ref="mapEl" class="geoMapCanvas" role="application" aria-label="高德地图选点"></div>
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
          <span>可继续用校区坐标或手动填写</span>
        </div>
      </div>
      <template v-else-if="state === 'ready'">
        <div class="geoMapTip"><MapPin :size="11" aria-hidden="true" />点击地图或拖动图钉选点</div>
        <div class="geoMapTools">
          <button type="button" title="放大" aria-label="放大地图" @click="zoomBy(1)">+</button>
          <button type="button" title="缩小" aria-label="缩小地图" @click="zoomBy(-1)">−</button>
          <button v-if="hasCoords" type="button" title="回到围栏中心" aria-label="回到围栏中心" @click="focusMarker">
            <Crosshair :size="14" aria-hidden="true" />
          </button>
        </div>
      </template>
    </div>

    <div class="geoPicked" :class="{ empty: !hasCoords }">
      <div class="geoPickedIc"><MapPin :size="16" aria-hidden="true" /></div>
      <div class="geoPickedBody">
        <strong v-if="!hasCoords">尚未选择场地中心</strong>
        <strong v-else-if="addressLoading">正在获取地址…</strong>
        <strong v-else>{{ address || '已选择地图位置' }}</strong>
        <span v-if="hasCoords">WGS84 {{ Number(lat).toFixed(6) }}, {{ Number(lng).toFixed(6) }} · 围栏 {{ Math.round(radius) }} 米</span>
        <span v-else>搜索地点或点击地图选点</span>
      </div>
      <span v-if="hasCoords" class="geoPickedOk"><Check :size="12" aria-hidden="true" />已定位</span>
    </div>
  </div>
</template>
