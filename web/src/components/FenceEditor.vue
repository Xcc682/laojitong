<script setup>
// 多签到围栏编辑（新建/草稿编辑与已发布活动「现场设置」共用）：
// - 每处可命名、独立选中心与半径（30–500 米整数），支持新增/修改/删除/切换当前项；
// - 列表与地图同步高亮，地图同时画出全部围栏并标注地点名；
// - 地图搜索/点击/拖动（高德 GCJ-02 → WGS84 一次转换）、浏览器当前定位、手动输入与显式校区预设
//   都会记录并展示坐标来源与半径；校区预设只作为地图初始视野，绝不静默成为实际场地；
// - 保存发送 fences 数组；校验可精确到 fences[i].name / .lat / .lng / .radius_m。
import { computed, nextTick, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus, Trash2, MapPin, LocateFixed } from 'lucide-vue-next'
import { geoPresets } from '../store'
import { round6 } from '../amapGeo'
import GeoMapPicker from './GeoMapPicker.vue'

const props = defineProps({
  initial: { type: Array, default: () => [] },
  campus: { type: String, default: '' },
})

const RADIUS_PRESETS = [30, 50, 80, 100, 150, 200, 300, 500]
const NAME_MAX = 30
const RADIUS_MIN = 30
const RADIUS_MAX = 500

let keySeq = 0
const fmtCoord = (v) => Number(v).toFixed(6)
const charLen = (s) => [...String(s || '')].length
const isCoord = (lat, lng) =>
  Number.isFinite(lat) && Number.isFinite(lng) && Math.abs(lat) <= 90 && Math.abs(lng) <= 180 && !(lat === 0 && lng === 0)

function blankRow() {
  return {
    key: 'r' + ++keySeq,
    id: '',
    name: '',
    latText: '',
    lngText: '',
    radiusText: '150',
    source: '',
    accuracy: null,
  }
}
function rowFromFence(f, i) {
  const row = blankRow()
  if (!f || typeof f !== 'object') return row
  row.id = f.id ? String(f.id) : ''
  row.name = f.name != null ? String(f.name) : ''
  const latN = f.lat != null ? Number(f.lat) : NaN
  const lngN = f.lng != null ? Number(f.lng) : NaN
  const hasLat = Number.isFinite(latN)
  const hasLng = Number.isFinite(lngN)
  row.latText = hasLat ? (isCoord(latN, lngN) ? fmtCoord(latN) : String(latN)) : ''
  row.lngText = hasLng ? (isCoord(latN, lngN) ? fmtCoord(lngN) : String(lngN)) : ''
  row.radiusText = f.radius_m != null && f.radius_m !== '' ? String(f.radius_m) : '150'
  row.source = isCoord(latN, lngN) ? 'saved' : ''
  return row
}

const initialRows = Array.isArray(props.initial) && props.initial.length ? props.initial.map(rowFromFence) : [blankRow()]
const rows = reactive(initialRows)
const active = ref(0)
const errors = reactive({ list: '', items: rows.map(() => ({ name: '', lat: '', lng: '', radius_m: '' })) })
const locatingKey = ref('')
const geoRef = ref(null)

function ensureErrors() {
  while (errors.items.length > rows.length) errors.items.pop()
  while (errors.items.length < rows.length) errors.items.push({ name: '', lat: '', lng: '', radius_m: '' })
}
ensureErrors()

const activeRow = computed(() => rows[active.value] || null)
const activeKey = computed(() => activeRow.value?.key ?? null)
const points = computed(() => {
  const out = []
  rows.forEach((row, index) => {
    const lat = parseNumber(row.latText)
    const lng = parseNumber(row.lngText)
    if (!isCoord(lat, lng)) return
    const rad = parseNumber(row.radiusText)
    out.push({
      key: row.key,
      index,
      name: String(row.name || '').trim(),
      lat,
      lng,
      radius_m: rad != null && rad > 0 ? rad : 150,
      source: row.source || '',
      accuracy: row.accuracy,
    })
  })
  return out
})

function parseNumber(v) {
  if (v == null) return null
  const s = String(v).trim()
  if (!s) return null
  const n = Number(s)
  return Number.isFinite(n) ? n : null
}
function rowHasError(i) {
  const e = errors.items[i]
  return !!(e && (e.name || e.lat || e.lng || e.radius_m))
}
const firstItemError = computed(() => {
  for (let i = 0; i < rows.length; i++) {
    const e = errors.items[i]
    if (!e) continue
    for (const f of ['name', 'lat', 'lng', 'radius_m']) {
      if (e[f]) return e[f]
    }
  }
  return ''
})
const errorSummary = computed(() => errors.list || firstItemError.value)

function rowTitle(row, i) {
  return String(row.name || '').trim() || `第 ${i + 1} 处签到范围`
}
function rowSummary(row, i) {
  const lat = parseNumber(row.latText)
  const lng = parseNumber(row.lngText)
  const rad = String(row.radiusText ?? '').trim()
  const radOk = /^\d+$/.test(rad) && Number(rad) >= RADIUS_MIN && Number(rad) <= RADIUS_MAX
  const radText = rad === '' ? '半径待填' : `${rad} 米${radOk ? '' : '（待修正）'}`
  if (isCoord(lat, lng)) return `${radText} · ${sourceText(row, true)}`
  return `${radText} · 未选点`
}
function sourceText(row, short = false) {
  const s = String(row.source || '')
  if (!s) return short ? '未选点' : '待选点'
  if (s.startsWith('preset:')) return short ? '校区预设' : `校区预设（${s.slice(7)}）`
  const label = { amap: '高德选点', locate: '当前定位', manual: '手动输入', saved: '已保存位置' }[s] || s
  return short ? label : label
}
function allowedMeters(row) {
  const rad = String(row?.radiusText ?? '').trim()
  if (!/^\d+$/.test(rad)) return '—'
  const n = Number(rad)
  if (n < RADIUS_MIN || n > RADIUS_MAX) return '—'
  return Math.round(n + Math.min(20, n / 2))
}

function clearErr(i, field) {
  const e = errors.items[i]
  if (e && field) e[field] = ''
  if (field) errors.list = ''
}
function clearAllErrors() {
  errors.list = ''
  for (const e of errors.items) {
    e.name = ''
    e.lat = ''
    e.lng = ''
    e.radius_m = ''
  }
}

function selectRow(i) {
  if (i < 0 || i >= rows.length) return
  active.value = i
  nextTick(() => geoRef.value?.focusKey?.(rows[i]?.key))
}
function addRow() {
  rows.push(blankRow())
  ensureErrors()
  active.value = rows.length - 1
  errors.list = ''
}
function removeRow(i) {
  if (i < 0 || i >= rows.length) return
  rows.splice(i, 1)
  // 错误数组与 rows 按位置一一对应：同步移除该项，避免删除后剩余行错挂上一行的校验错误。
  errors.items.splice(i, 1)
  ensureErrors()
  errors.list = ''
  if (!rows.length) {
    active.value = 0
    return
  }
  if (active.value > i) active.value--
  else if (active.value >= rows.length) active.value = rows.length - 1
}
function ensureActiveRow() {
  if (rows[active.value]) return rows[active.value]
  rows.push(blankRow())
  ensureErrors()
  active.value = rows.length - 1
  errors.list = ''
  return rows[active.value]
}

function onNameInput(i) {
  clearErr(i, 'name')
  errors.list = ''
}
function onRadiusInput(i) {
  clearErr(i, 'radius_m')
  errors.list = ''
}
function onLatInput(i) {
  const row = rows[i]
  if (!row) return
  row.source = 'manual'
  row.accuracy = null
  clearErr(i, 'lat')
  errors.list = ''
}
function onLngInput(i) {
  const row = rows[i]
  if (!row) return
  row.source = 'manual'
  row.accuracy = null
  clearErr(i, 'lng')
  errors.list = ''
}
function setRadius(i, r) {
  const row = rows[i]
  if (!row) return
  row.radiusText = String(r)
  clearErr(i, 'radius_m')
  errors.list = ''
}

function locate(i) {
  let idx = i
  if (idx == null || idx < 0 || idx >= rows.length) {
    ensureActiveRow()
    idx = active.value
  }
  const row = rows[idx]
  if (!row) return
  const key = row.key
  if (!navigator.geolocation) {
    ElMessage.warning('浏览器不支持定位，请在地图选点或手动填写坐标')
    return
  }
  locatingKey.value = key
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      if (locatingKey.value === key) locatingKey.value = ''
      const target = rows.find((r) => r.key === key)
      if (!target) return
      const lat = round6(pos.coords.latitude)
      const lng = round6(pos.coords.longitude)
      if (!isCoord(lat, lng)) {
        ElMessage.warning('定位结果无效，请在地图选点或手动填写坐标')
        return
      }
      target.latText = lat.toFixed(6)
      target.lngText = lng.toFixed(6)
      target.source = 'locate'
      target.accuracy = Number.isFinite(pos.coords.accuracy) ? pos.coords.accuracy : null
      const ti = rows.indexOf(target)
      clearErr(ti, 'lat')
      clearErr(ti, 'lng')
      const acc = Math.round(pos.coords.accuracy || 0)
      if (acc > 100) {
        ElMessage.warning(`定位误差较大（约 ±${acc} 米），电脑浏览器通常依赖 IP/Wi-Fi；请直接在下方地图搜索并点击准确建筑位置`)
      } else {
        ElMessage.success(`已填入当前定位（精度约 ±${acc} 米），可在地图上拖动图钉微调`)
      }
      nextTick(() => geoRef.value?.focusKey?.(key))
    },
    (err) => {
      if (locatingKey.value === key) locatingKey.value = ''
      ElMessage.warning(
        err.code === 1
          ? '未获得定位权限，请允许定位、地图选点或手动填写坐标'
          : err.code === 3
            ? '定位超时，请到开阔处重试或手动填写坐标'
            : '无法获取当前位置，请地图选点或手动填写坐标',
      )
    },
    { enableHighAccuracy: true, timeout: 8000, maximumAge: 0 },
  )
}

function applyPreset(i, campusName) {
  const p = geoPresets[campusName]
  if (!p) return
  let idx = i
  if (idx == null || idx < 0 || idx >= rows.length) {
    ensureActiveRow()
    idx = active.value
  }
  const row = rows[idx]
  if (!row) return
  row.latText = fmtCoord(p.lat)
  row.lngText = fmtCoord(p.lng)
  row.source = 'preset:' + campusName
  row.accuracy = null
  clearErr(idx, 'lat')
  clearErr(idx, 'lng')
  ElMessage.success(`已按${campusName}预设中心填入，可继续微调`)
  nextTick(() => geoRef.value?.focusKey?.(row.key))
}

function onSelect(key) {
  const idx = rows.findIndex((r) => r.key === key)
  if (idx >= 0) active.value = idx
}
function onPick(payload) {
  if (!payload) return
  let idx = -1
  if (payload.key != null) idx = rows.findIndex((r) => r.key === payload.key)
  if (idx < 0) {
    if (rows.length === 0 || payload.key == null) {
      rows.push(blankRow())
      ensureErrors()
      idx = rows.length - 1
    } else {
      idx = Math.max(0, Math.min(active.value, rows.length - 1))
    }
  }
  const row = rows[idx]
  if (!row) return
  const lat = Number(payload.lat)
  const lng = Number(payload.lng)
  if (!isCoord(lat, lng)) return
  row.latText = lat.toFixed(6)
  row.lngText = lng.toFixed(6)
  row.source = payload.source || 'amap'
  row.accuracy = payload.accuracy ?? null
  clearErr(idx, 'lat')
  clearErr(idx, 'lng')
  active.value = idx
}

function validate(requireAtLeastOne = true, opts = {}) {
  ensureErrors()
  clearAllErrors()
  if (!rows.length) {
    if (requireAtLeastOne) {
      errors.list = '请至少设置一处有效签到围栏（30–500 米）'
      const res = { ok: false, first: 'fences', payload: null }
      if (opts.reveal !== false) focusFirstError('fences')
      return res
    }
    return { ok: true, first: '', payload: [] }
  }
  const prev = []
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i]
    const e = errors.items[i]
    const name = String(row.name || '').trim()
    if (name && charLen(name) > NAME_MAX) e.name = '围栏名称最多 30 个字'

    const latT = String(row.latText ?? '').trim()
    const lngT = String(row.lngText ?? '').trim()
    const latN = latT ? Number(latT) : NaN
    const lngN = lngT ? Number(lngT) : NaN
    let latOk = Number.isFinite(latN) && latN >= -90 && latN <= 90
    let lngOk = Number.isFinite(lngN) && lngN >= -180 && lngN <= 180
    if (!latT) e.lat = `请为第 ${i + 1} 处选择围栏中心（地图选点或填写纬度）`
    else if (!latOk) e.lat = '围栏纬度须为 -90 至 90 之间的数字'
    if (!lngT) e.lng = `请为第 ${i + 1} 处选择围栏中心（地图选点或填写经度）`
    else if (!lngOk) e.lng = '围栏经度须为 -180 至 180 之间的数字'
    let coordsValid = latOk && lngOk && !(latN === 0 && lngN === 0)
    if (latOk && lngOk && latN === 0 && lngN === 0) {
      e.lat = '围栏坐标不能为 0,0，请选择有效位置'
      coordsValid = false
    }

    const rt = String(row.radiusText ?? '').trim()
    let radOk = false
    let radN = NaN
    if (rt === '') e.radius_m = `请填写围栏半径（${RADIUS_MIN}–${RADIUS_MAX} 米）`
    else if (!/^\d+$/.test(rt)) e.radius_m = `围栏半径须为 ${RADIUS_MIN}–${RADIUS_MAX} 的整数米`
    else {
      radN = Number(rt)
      if (radN < RADIUS_MIN || radN > RADIUS_MAX) e.radius_m = `围栏半径须为 ${RADIUS_MIN}–${RADIUS_MAX} 的整数米`
      else radOk = true
    }

    for (let j = 0; j < prev.length; j++) {
      const p = prev[j]
      if (!e.name && name && p.name && name.toLowerCase() === p.name.toLowerCase())
        e.name = `围栏名称不能与第 ${j + 1} 处「${p.rawName}」重复`
      if (
        !e.lat &&
        coordsValid &&
        p.coordsValid &&
        Math.abs(latN - p.lat) <= 1e-9 &&
        Math.abs(lngN - p.lng) <= 1e-9
      )
        e.lat = `围栏中心点不能与第 ${j + 1} 处「${p.rawName || '第' + (j + 1) + '处'}」重复，请重新选点`
    }
    prev.push({
      rawName: name || '',
      name: name,
      lat: latN,
      lng: lngN,
      coordsValid,
      radOk,
      radN,
    })
  }
  let first = ''
  outer: for (let i = 0; i < rows.length; i++) {
    for (const f of ['name', 'lat', 'lng', 'radius_m']) {
      if (errors.items[i][f]) {
        first = `fences[${i}].${f}`
        break outer
      }
    }
  }
  if (!first) return { ok: true, first: '', payload: buildPayload() }
  if (opts.reveal !== false) focusFirstError(first)
  return { ok: false, first, payload: null }
}

function buildPayload() {
  return rows.map((row) => {
    const out = {
      name: String(row.name || '').trim(),
      lat: Number(String(row.latText).trim()),
      lng: Number(String(row.lngText).trim()),
      radius_m: Math.trunc(Number(String(row.radiusText).trim())),
    }
    if (row.id && String(row.id).trim()) out.id = String(row.id).trim()
    return out
  })
}

function focusFirstError(first) {
  if (!first) return
  if (first === 'fences') {
    nextTick(() => {
      document.querySelector('.fenceEditor')?.scrollIntoView({ block: 'center', behavior: 'smooth' })
      document.querySelector('.fenceAddBtn')?.focus?.({ preventScroll: true })
    })
    return
  }
  const m = /^fences\[(\d+)\]\.(name|lat|lng|radius_m)$/.exec(first)
  if (!m) return
  const idx = Number(m[1])
  const field = m[2]
  if (idx >= 0 && idx < rows.length) active.value = idx
  nextTick(() => {
    const wrap = document.querySelector(`#fence-${idx}-${field}`)
    const input = wrap?.querySelector('input, textarea')
    if (input) {
      input.focus({ preventScroll: true })
      input.scrollIntoView({ block: 'center', behavior: 'smooth' })
    } else {
      document.querySelector('.fenceEditor')?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    }
  })
}

// 服务端 422 字段精确映射回围栏项（保持用户输入不丢失）
function applyServerError(field, message) {
  if (!field) return false
  ensureErrors()
  if (field === 'fences') {
    errors.list = message || '请检查签到范围'
    focusFirstError('fences')
    return true
  }
  let m = /^fences\[(\d+)\]\.(name|lat|lng|radius_m)$/.exec(field)
  if (m) {
    const i = Number(m[1])
    if (i < 0 || i >= rows.length) return false
    errors.items[i][m[2]] = message || '请检查该项'
    focusFirstError(field)
    return true
  }
  m = /^geo_(lat|lng|radius_m)$/.exec(field)
  if (m && rows.length) {
    errors.items[0][m[1]] = message || '请检查该项'
    focusFirstError('fences[0].' + m[1])
    return true
  }
  return false
}

defineExpose({ validate, payload: buildPayload, applyServerError, focusFirstError, rows })
</script>

<template>
  <div class="fenceEditor">
    <div class="feHead">
      <div class="feHeadCopy">
        <strong>签到范围</strong>
        <span>共 {{ rows.length }} 处 · 签到、签退命中任意一处即可</span>
      </div>
      <el-button class="fenceAddBtn" plain @click="addRow()">
        <Plus :size="15" aria-hidden="true" />添加签到范围
      </el-button>
    </div>
    <p v-if="errorSummary" class="feErrSum" role="alert">{{ errorSummary }}</p>

    <div v-if="rows.length" class="feList" role="tablist" aria-label="签到范围列表">
      <div
        v-for="(row, i) in rows"
        :key="row.key"
        class="feItem"
        :class="{ on: i === active, bad: rowHasError(i) }"
        role="tab"
        :aria-selected="i === active"
        :aria-label="`第 ${i + 1} 处：${rowTitle(row, i)}`"
        tabindex="0"
        @click="selectRow(i)"
        @keydown.enter.prevent="selectRow(i)"
        @keydown.space.prevent="selectRow(i)"
      >
        <span class="feNum">{{ i + 1 }}</span>
        <span class="feItemBody">
          <strong>{{ rowTitle(row, i) }}</strong>
          <small>{{ rowSummary(row, i) }}
            <em v-if="rowHasError(i)" class="feBadge">待修正</em>
          </small>
        </span>
        <button
          type="button"
          class="feDel"
          :aria-label="`删除第 ${i + 1} 处签到范围`"
          :title="`删除第 ${i + 1} 处签到范围`"
          @click.stop="removeRow(i)"
        >
          <Trash2 :size="14" aria-hidden="true" />
        </button>
      </div>
    </div>
    <p v-else class="feEmpty">尚未设置签到范围。点击「添加签到范围」，或直接在地图上选点。</p>

    <GeoMapPicker ref="geoRef" :points="points" :active-key="activeKey" :campus="campus" @select="onSelect" @pick="onPick" />

    <div class="feQuick">
      <span class="feQuickLabel">当前范围快捷选点</span>
      <button
        type="button"
        class="feQuickBtn locate"
        :disabled="!!locatingKey && locatingKey === activeKey"
        @click="locate(active)"
      >
        <LocateFixed :size="13" aria-hidden="true" />{{ locatingKey && locatingKey === activeKey ? '定位中…' : '使用当前定位' }}
      </button>
      <button type="button" class="feQuickBtn" @click="applyPreset(active, '紫霄中区')">
        <MapPin :size="13" aria-hidden="true" />紫霄中区
      </button>
      <button type="button" class="feQuickBtn" @click="applyPreset(active, '紫霄西区')">
        <MapPin :size="13" aria-hidden="true" />紫霄西区
      </button>
      <button type="button" class="feQuickBtn" @click="applyPreset(active, '紫霄东区')">
        <MapPin :size="13" aria-hidden="true" />紫霄东区
      </button>
    </div>

    <div v-if="activeRow" class="feCard" :key="activeRow.key">
      <div class="feCardHead">
        <h5>第 {{ active + 1 }} 处签到范围</h5>
        <span class="feSrc" :class="['src-' + String(activeRow.source || 'none').split(':')[0], { poor: activeRow.source === 'locate' && activeRow.accuracy > 100 }]">
          {{ sourceText(activeRow) }}<template v-if="activeRow.source === 'locate' && activeRow.accuracy"> ±{{ Math.round(activeRow.accuracy) }} 米<template v-if="activeRow.accuracy > 100"> · 误差较大，请点地图微调</template></template>
        </span>
      </div>
      <el-form-item label="地点名称（选填）" :error="errors.items[active]?.name" :id="`fence-${active}-name`" class="feField">
        <el-input
          v-model="activeRow.name"
          maxlength="30"
          show-word-limit
          placeholder="留空自动命名为「签到点」"
          aria-label="地点名称"
          @input="onNameInput(active)"
        />
      </el-form-item>

      <div class="feGrid">
        <el-form-item label="围栏半径" :error="errors.items[active]?.radius_m" :id="`fence-${active}-radius_m`" class="feField">
          <div class="feRadiusWrap">
            <el-input
              v-model="activeRow.radiusText"
              type="number"
              min="30"
              max="500"
              step="10"
              inputmode="numeric"
              placeholder="30–500"
              aria-label="围栏半径（米）"
              @input="onRadiusInput(active)"
            >
              <template #suffix>米</template>
            </el-input>
            <div class="feRadiusChips" role="group" aria-label="常用半径">
              <button
                v-for="r in RADIUS_PRESETS"
                :key="r"
                type="button"
                class="feRadiusChip"
                :class="{ on: String(activeRow.radiusText ?? '').trim() === String(r) }"
                @click="setRadius(active, r)"
              >
                {{ r }}
              </button>
            </div>
            <small class="feAllowed">最远允许约 <b>{{ allowedMeters(activeRow) }}</b> 米（含精度容差 min(精度÷2, 20, 半径÷2)）</small>
          </div>
        </el-form-item>
        <div class="feCoordGrid">
          <el-form-item label="纬度（WGS84）" :error="errors.items[active]?.lat" :id="`fence-${active}-lat`" class="feField">
            <el-input
              v-model="activeRow.latText"
              inputmode="decimal"
              placeholder="如 25.511800"
              aria-label="围栏纬度（WGS84）"
              @input="onLatInput(active)"
            />
          </el-form-item>
          <el-form-item label="经度（WGS84）" :error="errors.items[active]?.lng" :id="`fence-${active}-lng`" class="feField">
            <el-input
              v-model="activeRow.lngText"
              inputmode="decimal"
              placeholder="如 119.048330"
              aria-label="围栏经度（WGS84）"
              @input="onLngInput(active)"
            />
          </el-form-item>
        </div>
      </div>
    </div>
    <p v-else class="feEmpty feEmptyCard">还没有可编辑的签到范围。点击「添加签到范围」，或直接在地图上选点/使用当前定位。</p>
  </div>
</template>

<style scoped>
.fenceEditor { display: flex; flex-direction: column; gap: 10px; }
.feHead { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.feHeadCopy { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.feHeadCopy strong { font-size: 14px; font-weight: 700; color: var(--ink); }
.feHeadCopy span { font-size: 12px; color: var(--grey); }
.feErrSum { margin: 0; padding: 8px 10px; border-radius: 10px; background: #fff2f0; border: 1px solid #f0c8c4; color: #a52d27; font-size: 12.5px; line-height: 1.5; }
.feList { display: flex; flex-wrap: wrap; gap: 8px; }
.feItem {
  display: flex; align-items: center; gap: 8px; min-width: 0; flex: 1 1 210px; max-width: 100%;
  padding: 8px 8px 8px 10px; border: 1.5px solid #d7e3de; border-radius: 12px; background: #fff;
  cursor: pointer; text-align: left; transition: border-color 0.16s, background 0.16s, box-shadow 0.16s;
}
.feItem:hover { border-color: #9ca3af; background: #f8fbfa; }
.feItem.on { border-color: #0f5d46; background: #f4f7f5; box-shadow: 0 0 0 2px rgba(15, 93, 70, 0.08); }
.feItem.bad { border-color: #d98b86; }
.feItem:focus-visible { outline: 2px solid var(--blue); outline-offset: 2px; }
.feNum {
  flex: none; width: 24px; height: 24px; display: flex; align-items: center; justify-content: center; line-height: 1; border-radius: 50%;
  background: #eef3f0; color: #41544d; font-size: 12px; font-weight: 700; font-variant-numeric: tabular-nums;
}
.feItem.on .feNum { background: #0f5d46; color: #fff; }
.feItemBody { display: flex; flex-direction: column; gap: 1px; min-width: 0; flex: 1; }
.feItemBody strong { font-size: 13px; font-weight: 650; color: var(--ink); line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.feItemBody small { font-size: 11.5px; color: var(--grey); line-height: 1.45; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.feBadge { display: inline-flex; align-items: center; justify-content: center; line-height: 1.4; margin-left: 4px; padding: 0 5px; border-radius: 5px; background: #fdeceb; color: #a52d27; font-style: normal; font-size: 10.5px; font-weight: 700; }
.feDel { flex: none; width: 30px; height: 30px; display: flex; align-items: center; justify-content: center; line-height: 1; border-radius: 8px; color: #6a7974; background: transparent; border: 1px solid transparent; }
.feDel:hover { background: #fdeceb; color: #b0312d; border-color: #f0c8c4; }
.feEmpty { margin: 0; padding: 12px; border: 1px dashed #cfdcd6; border-radius: 12px; background: #fafcfb; color: var(--grey); font-size: 12.5px; line-height: 1.55; text-align: center; }
.feQuick { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.feQuickLabel { font-size: 11.5px; color: var(--grey); margin-right: 2px; }
.feQuickBtn {
  display: inline-flex; align-items: center; justify-content: center; line-height: 1; gap: 4px; height: 30px; padding: 0 11px; border-radius: 999px;
  border: 1px solid #d4e0da; background: #fff; color: var(--ink-2); font-size: 12px; font-weight: 600; white-space: nowrap;
}
.feQuickBtn:hover:not(:disabled) { background: #f4f7f5; border-color: #9ca3af; color: #0f5d46; }
.feQuickBtn.locate { border-color: #d1d5db; color: #0f5d46; }
.feQuickBtn:disabled { opacity: 0.65; cursor: default; }
.feCard { padding: 12px 12px 2px; border-radius: 14px; border: 1px solid #d5e2dc; background: #f8fbfa; }
.feCardHead { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; margin-bottom: 8px; }
.feCardHead h5 { margin: 0; font-size: 13.5px; font-weight: 700; color: var(--ink); }
.feSrc { display: inline-flex; align-items: center; gap: 4px; padding: 2px 8px; border-radius: 999px; background: #e7f1ed; color: #28564a; font-size: 11px; font-weight: 650; line-height: 1.55; }
.feSrc.src-locate { background: #e8f4fb; color: #1d6188; }
.feSrc.src-locate.poor { background: #fef5e7; color: #92400e; }
.feSrc.src-manual { background: #fff4e2; color: #8a4e08; }
.feSrc.src-preset { background: #eef1fb; color: #3d4c8a; }
.feSrc.src-none { background: #f1f3f2; color: #66736e; }
.feGrid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.1fr); gap: 0 12px; }
.feCoordGrid { display: grid; grid-template-columns: 1fr 1fr; gap: 0 10px; }
.fenceEditor :deep(.el-form-item) { margin-bottom: 14px; }
.fenceEditor :deep(.el-form-item.is-error) { margin-bottom: 30px; }
.fenceEditor :deep(.el-form-item__label) { padding-bottom: 4px !important; font-size: 12px; font-weight: 600; color: var(--ink-2); line-height: 1.4; }
.fenceEditor :deep(.el-form-item__error) { font-size: 11.5px; line-height: 1.4; }
.feRadiusWrap { display: flex; flex-direction: column; gap: 6px; width: 100%; }
.feRadiusWrap :deep(.el-input) { width: 144px; max-width: 100%; }
.feRadiusChips { display: flex; flex-wrap: wrap; gap: 5px; }
.feRadiusChip {
  display: inline-flex; align-items: center; justify-content: center; line-height: 1;
  height: 28px; min-width: 38px; padding: 0 9px; border-radius: 8px; border: 1px solid #d6e1dc; background: #fff;
  color: #40534c; font-size: 12px; font-weight: 650; font-variant-numeric: tabular-nums;
}
.feRadiusChip:hover { border-color: #9ca3af; color: #0f5d46; }
.feRadiusChip.on { background: #0f5d46; border-color: #0f5d46; color: #fff; }
.feAllowed { font-size: 11px; color: var(--grey); line-height: 1.5; }
.feAllowed b { color: var(--ink); font-weight: 700; }
@media (max-width: 440px) {
  .feItem { flex-basis: 100%; }
  .feGrid { grid-template-columns: 1fr; }
  .feCoordGrid { gap: 0 8px; }
  .feCard { padding: 12px 10px 2px; }
  .feQuickBtn { min-height: 36px; }
  .feDel { width: 36px; height: 36px; }
}
</style>
