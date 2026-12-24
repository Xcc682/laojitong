<script setup>
import { computed, nextTick, reactive, ref } from 'vue'
import dayjs from 'dayjs'
import { ElMessage } from 'element-plus'
import { MapPin, LocateFixed, ShieldCheck, QrCode, KeyRound } from 'lucide-vue-next'
import { now, save, busy, geoPresets, data, admin } from '../store'
import GeoMapPicker from './GeoMapPicker.vue'
const props = defineProps({ initial: Object }),
  emit = defineEmits(['close'])
const form = reactive({
  title: '',
  campus: '紫霄校区',
  place: '',
  capacity: 30,
  start_at: null,
  end_at: null,
  signup_start: null,
  deadline: null,
  leader_accounts: (props.initial.leaders || []).map(s => s.account),
  task: '',
  standard: '',
  notes: '',
  geo_lat: geoPresets['紫霄校区'].lat,
  geo_lng: geoPresets['紫霄校区'].lng,
  geo_radius_m: 150,
  attendance_mode: 'code',
})
for (const k of Object.keys(form)) if (props.initial[k] != null && props.initial[k] !== '') form[k] = props.initial[k]
const ranges = [
  { name: '活动时间', fields: [['start_at', '活动开始'], ['end_at', '活动结束']] },
  { name: '报名时间', fields: [['signup_start', '报名开始'], ['deadline', '报名结束']] },
]
const times = reactive({})
function setTime(key, value) {
  const d = value && dayjs(value)
  times[key] = { date: d ? d.format('YYYY-MM-DD') : '', time: d ? d.format('HH:mm') : '' }
}
for (const range of ranges) for (const [key] of range.fields) setTime(key, form[key])
function syncTime(key) {
  const {date, time} = times[key]
  form[key] = date && time ? new Date(date + 'T' + time + ':00+08:00') : null
  errors[key] = ''
}
function copyDate(key) {
  const end = { start_at:'end_at', signup_start:'deadline' }[key]
  if (end && !times[end].date) {
    times[end].date = times[key].date
    syncTime(end)
  }
  syncTime(key)
}
const errors = reactive({
  title: '',
  campus: '',
  place: '',
  geo_lat: '',
  geo_lng: '',
  geo_radius_m: '',
  attendance_mode: '',
  capacity: '',
  start_at: '',
  end_at: '',
  signup_start: '',
  deadline: '',
  leader_accounts: '',
  task: '',
  standard: '',
})
const order = ['title','campus','place','capacity','leader_accounts','start_at','end_at','signup_start','deadline','task','standard','attendance_mode','geo_lat','geo_lng','geo_radius_m']
const locating = ref(false)
const radiusOptions = [50, 80, 100, 120, 150, 200, 300, 500]
const radiusM = computed(() => Number(form.geo_radius_m) || 150)
const tolMax = computed(() => Math.min(20, radiusM.value / 2))
const allowedMax = computed(() => radiusM.value + tolMax.value)
function setGeo(name) {
  const p = geoPresets[name]
  form.geo_lat = p.lat
  form.geo_lng = p.lng
  errors.geo_lat = errors.geo_lng = ''
  ElMessage.success(`已填入${name}坐标`)
}
function locateMe() {
  if (!navigator.geolocation) return ElMessage.warning('浏览器不支持定位，请手动填写坐标')
  locating.value = true
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      form.geo_lat = Number(pos.coords.latitude.toFixed(6))
      form.geo_lng = Number(pos.coords.longitude.toFixed(6))
      errors.geo_lat = errors.geo_lng = ''
      locating.value = false
      ElMessage.success(`已填入当前位置（精度约 ±${Math.round(pos.coords.accuracy)} 米）`)
    },
    (err) => {
      locating.value = false
      ElMessage.warning(
        err.code === 1
          ? '未获得定位权限，请允许定位或手动填写坐标'
          : err.code === 3
            ? '定位超时，请到开阔处重试或手动填写坐标'
            : '无法获取当前位置，请手动填写坐标',
      )
    },
    { enableHighAccuracy: true, timeout: 8000, maximumAge: 0 },
  )
}
function preset() {
  const start = now.value.add(2, 'minute').startOf('minute')
  for (const [key,value] of Object.entries({
    start_at:start, end_at:start.add(2,'minute'), signup_start:now.value.startOf('minute'), deadline:start,
  })) {
    setTime(key,value)
    syncTime(key)
  }
}
function validate(publish) {
  for (const k of order) errors[k] = ''
  const fail = (k, m) => {
    if (!errors[k]) errors[k] = m
  }
  const title = String(form.title || '').trim()
  if (!title) fail('title', '请填写活动名称')
  else if (title.length < 2) fail('title', '活动名称至少 2 个字')
  const cap = Number(form.capacity)
  if (!Number.isInteger(cap) || cap < 1 || cap > 500) fail('capacity', '名额需为 1–500 的整数')
  const lat = form.geo_lat,
    lng = form.geo_lng,
    rad = Number(form.geo_radius_m)
  if (lat != null && (typeof lat !== 'number' || !Number.isFinite(lat) || lat < -90 || lat > 90))
    fail('geo_lat', '纬度须为 -90 至 90 之间的数字')
  if (lng != null && (typeof lng !== 'number' || !Number.isFinite(lng) || lng < -180 || lng > 180))
    fail('geo_lng', '经度须为 -180 至 180 之间的数字')
  if (!Number.isInteger(rad) || rad < 30 || rad > 500) fail('geo_radius_m', '请选择 30–500 米之间的围栏半径')
  if (!['code', 'qr'].includes(form.attendance_mode)) fail('attendance_mode', '请选择现场核验方式')
  if (publish) {
    if (lat == null) fail('geo_lat', '请填写场地纬度或使用“使用当前定位”')
    if (lng == null) fail('geo_lng', '请填写场地经度或使用“使用当前定位”')
    if (lat === 0 && lng === 0) fail('geo_lat', '场地坐标不能为 0,0，请填写有效位置')
  }
  if (publish) {
    if (!String(form.campus || '').trim()) fail('campus', '请填写校区')
    if (!String(form.place || '').trim()) fail('place', '请填写集合点')
    if (!String(form.task || '').trim()) fail('task', '请填写劳动任务')
    if (!String(form.standard || '').trim()) fail('standard', '请填写完成标准')
    if (!form.start_at) fail('start_at', '请选择开始时间')
    if (!form.end_at) fail('end_at', '请选择结束时间')
    if (!form.leader_accounts.length) fail('leader_accounts','请选择至少一名带队人')
    if (!form.signup_start) fail('signup_start','请选择报名开始时间')
    if (!form.deadline) fail('deadline', '请选择报名结束时间')
    if (form.signup_start && form.deadline && form.signup_start >= form.deadline)
      fail('deadline','报名结束须晚于报名开始')
    if (form.start_at && form.end_at) {
      if (new Date(form.start_at) >= new Date(form.end_at)) fail('end_at', '结束时间须晚于开始时间')
      else if (!dayjs(form.start_at).isSame(form.end_at, 'day')) fail('end_at', '开始与结束须在同一天')
    }
    if (form.deadline && new Date(form.deadline) <= now.value.valueOf())
      fail('deadline', '报名结束须晚于当前时间')
    else if (form.deadline && form.start_at && new Date(form.deadline) > new Date(form.start_at))
      fail('deadline', '报名结束不能晚于活动开始')
  }
  for (const [key, pair] of Object.entries(times)) {
    if (!!pair.date !== !!pair.time) fail(key, '请选择完整的日期和时间')
  }
  const first = order.find((k) => errors[k])
  if (first) {
    nextTick(() => {
      const el = document.querySelector('#ed-' + first + ' input, #ed-' + first + ' textarea')
      if (el) {
        el.focus({ preventScroll: true })
        el.scrollIntoView({ block: 'center', behavior: 'smooth' })
      }
    })
    return false
  }
  return true
}
async function send(publish) {
  if (!validate(publish)) return
  const id = props.initial.id
  const ok = await save(
    '/activities' + (id ? '/' + id : ''),
    { ...form, ...Object.fromEntries(Object.keys(times).map(k => [k, form[k] || ''])), version: props.initial.version, publish },
    id ? 'PATCH' : 'POST',
    publish ? '活动已发布，学生端可见' : '草稿已保存',
  )
  if (ok) emit('close')
}
</script>
<template>
  <el-drawer
    :model-value="true"
    :title="initial.id ? '编辑活动草稿' : '新建活动'"
    size="620px"
    @close="emit('close')"
    :close-on-click-modal="false"
  >
    <el-form label-position="top" class="editorForm" @submit.prevent>
      <section class="edSec">
        <div class="edSecHead">
          <h4>基本信息</h4>
        </div>
        <el-form-item label="活动名称" :error="errors.title" id="ed-title">
          <el-input
            v-model="form.title"
            maxlength="40"
            show-word-limit
            placeholder="如：渭庄社区清扫"
            @input="errors.title = ''"
          />
        </el-form-item>
        <div class="edGrid">
          <el-form-item label="校区" :error="errors.campus" id="ed-campus">
            <el-input v-model="form.campus" placeholder="如：紫霄校区" @input="errors.campus = ''" />
          </el-form-item>
          <el-form-item label="集合点" :error="errors.place" id="ed-place">
            <el-input
              v-model="form.place"
              maxlength="60"
              placeholder="如：渭庄3-4号学生社区楼下集合"
              @input="errors.place = ''"
            />
          </el-form-item>
          <el-form-item label="报名名额" :error="errors.capacity" id="ed-capacity">
            <el-input-number
              v-model="form.capacity"
              :min="1"
              :max="500"
              :precision="0"
              controls-position="right"
              style="width: 100%"
              @change="errors.capacity = ''"
            />
          </el-form-item>
        </div>
      </section>

      <section class="edSec">
        <div class="edSecHead"><h4>带队与报名</h4></div>
        <el-form-item label="指派带队人" id="ed-leader_accounts" :error="errors.leader_accounts">
          <el-select v-model="form.leader_accounts" multiple filterable :reserve-keyword="false" :allow-create="!admin"
            placeholder="搜索姓名、账号或班级，可多选" no-match-text="未找到学生" @change="errors.leader_accounts=''">
            <el-option v-for="s in data.students.filter(s => s.account)" :key="s.id" :value="s.account"
              :label="s.name + ' · ' + s.account + ' · ' + s.class_name">
              <b>{{ s.name }}</b>　{{ s.account }}　{{ s.class_name }}
            </el-option>
          </el-select>
        </el-form-item>
        <div v-for="(range,index) in ranges" :key="range.name" class="timeRange">
          <div class="edSecHead">
            <h4>{{ range.name }}</h4>
            <button v-if="!index" type="button" class="link edPreset" @click="preset">填入演示时段</button>
          </div>
          <div v-for="[key,label] in range.fields" :key="key" :id="'ed-'+key" class="timeRow">
            <span>{{ label.slice(-2) }}</span>
            <input type="date" v-model="times[key].date" :aria-label="label+'日期'" @input="copyDate(key)" />
            <input type="time" v-model="times[key].time" :aria-label="label+'时间'" @input="syncTime(key)" />
            <small v-if="errors[key]" role="alert">{{ errors[key] }}</small>
          </div>
        </div>
      </section>

      <section class="edSec">
        <div class="edSecHead">
          <h4>劳动内容</h4>
        </div>
        <el-form-item label="劳动任务" :error="errors.task" id="ed-task">
          <el-input
            v-model="form.task"
            type="textarea"
            :rows="3"
            maxlength="300"
            show-word-limit
            placeholder="如：清理社区公共区域垃圾与楼道杂物，按分区完成并交还清扫工具"
            @input="errors.task = ''"
          />
        </el-form-item>
        <el-form-item label="完成标准" :error="errors.standard" id="ed-standard">
          <el-input
            v-model="form.standard"
            type="textarea"
            :rows="2"
            maxlength="200"
            show-word-limit
            placeholder="如：分区验收合格，工具全部归还"
            @input="errors.standard = ''"
          />
        </el-form-item>
        <el-form-item label="补充安排（选填）">
          <el-input
            v-model="form.notes"
            maxlength="200"
            placeholder="如：提供扫帚、垃圾夹和手套；雨天改为楼道清洁"
          />
        </el-form-item>
      </section>
      <section class="edSec edGeoSection">
        <div class="edSecHead">
          <h4><ShieldCheck :size="15" class="edSecIc" aria-hidden="true" />现场核验与范围</h4>
        </div>
        <div class="edModeWrap" id="ed-attendance_mode">
          <span class="edModeLabel">现场核验方式</span>
          <div class="edModes" role="radiogroup" aria-label="现场核验方式">
            <button
              type="button"
              class="edMode"
              :class="{ on: form.attendance_mode === 'qr' }"
              role="radio"
              :aria-checked="form.attendance_mode === 'qr'"
              @click="form.attendance_mode = 'qr'; errors.attendance_mode = ''"
            >
              <span class="edModeIc"><QrCode :size="19" aria-hidden="true" /></span>
              <span class="edModeCopy"><strong>动态二维码</strong><small>每 15 秒更新</small></span>
              <span class="edModeRadio"><i /></span>
            </button>
            <button
              type="button"
              class="edMode"
              :class="{ on: form.attendance_mode === 'code' }"
              role="radio"
              :aria-checked="form.attendance_mode === 'code'"
              @click="form.attendance_mode = 'code'; errors.attendance_mode = ''"
            >
              <span class="edModeIc"><KeyRound :size="19" aria-hidden="true" /></span>
              <span class="edModeCopy"><strong>6 位现场码</strong><small>学生手动输入</small></span>
              <span class="edModeRadio"><i /></span>
            </button>
          </div>
          <p v-if="errors.attendance_mode" class="edModeErr">{{ errors.attendance_mode }}</p>
        </div>
        <GeoMapPicker v-model:lat="form.geo_lat" v-model:lng="form.geo_lng" :radius="radiusM" />
        <div class="edGeoOps">
          <span class="edGeoOpsLabel">快速定位</span>
          <div class="edGeoChips">
            <button type="button" class="geoChip" @click="setGeo('紫霄校区')"
              ><MapPin :size="13" aria-hidden="true" />紫霄校区坐标</button
            >
            <button type="button" class="geoChip" @click="setGeo('学园校区')"
              ><MapPin :size="13" aria-hidden="true" />学园校区坐标</button
            >
            <button type="button" class="geoChip geoLocate" :disabled="locating" @click="locateMe"
              ><LocateFixed :size="13" aria-hidden="true" />{{ locating ? '定位中…' : '使用当前定位' }}</button
            >
          </div>
        </div>
        <div class="edGeoFine">
          <div class="edGeoFineGrid">
            <el-form-item label="场地纬度" :error="errors.geo_lat" id="ed-geo_lat">
              <el-input-number
                v-model="form.geo_lat"
                :precision="6"
                :step="0.0001"
                :min="-90"
                :max="90"
                :controls="false"
                placeholder="如 25.511800"
                style="width: 100%"
                @change="errors.geo_lat = ''"
              />
            </el-form-item>
            <el-form-item label="场地经度" :error="errors.geo_lng" id="ed-geo_lng">
              <el-input-number
                v-model="form.geo_lng"
                :precision="6"
                :step="0.0001"
                :min="-180"
                :max="180"
                :controls="false"
                placeholder="如 119.048330"
                style="width: 100%"
                @change="errors.geo_lng = ''"
              />
            </el-form-item>
            <el-form-item label="围栏半径" :error="errors.geo_radius_m" id="ed-geo_radius_m">
              <el-select
                v-model="form.geo_radius_m"
                placeholder="选择围栏半径"
                style="width: 100%"
                @change="errors.geo_radius_m = ''"
              >
                <el-option
                  v-for="r in radiusOptions"
                  :key="r"
                  :label="r + ' 米' + (r === 150 ? '（推荐）' : '')"
                  :value="r"
                />
              </el-select>
            </el-form-item>
          </div>
          <div class="geoKpiRow">
            <span><b>{{ radiusM }}<small>米</small></b>围栏半径</span>
            <span><b>+{{ tolMax }}<small>米</small></b>精度容差上限</span>
            <span><b>≈{{ allowedMax }}<small>米</small></b>最远允许</span>
          </div>
        </div>
      </section>

    </el-form>
    <template #footer>
      <div class="edFooter">
        <span class="edFootHint" aria-hidden="true"></span>
        <div class="commands">
          <el-button :disabled="busy" @click="send(false)">保存草稿</el-button>
          <el-button type="primary" :loading="busy" @click="send(true)">发布活动</el-button>
        </div>
      </div>
    </template>
  </el-drawer>
</template>

<style scoped>
.timeRange {margin-top:20px}
.timeRange .edSecHead {margin-bottom:9px}
.timeRange .edSecHead h4 {font-size:14px}
.timeRow {display:grid;grid-template-columns:36px minmax(0,1.5fr) minmax(0,1fr);gap:6px 10px;align-items:center;margin-top:9px;color:#50625d;font-size:14px}
.timeRow input {width:100%;min-width:0;height:42px;box-sizing:border-box;padding:0 10px;border-radius:12px;border:1px solid #9fbab0;background:#fff;font:inherit;color:#162e28;color-scheme:light}
.timeRow input:focus {outline:3px solid #0a956521;border-color:#087457}
.timeRow small {grid-column:2/-1;color:#b0312d;font-size:12px}
@media(max-width:440px){.timeRow {grid-template-columns:1fr;gap:5px}.timeRow span {font-size:13px}.timeRow small {grid-column:auto}.timeRow input {height:44px}}

.edModeWrap { margin-bottom: 14px; }
.edModeLabel { display: block; margin-bottom: 7px; font-size: 13px; font-weight: 600; color: var(--el-text-color-regular, #4b5551); }
.edModes { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.edMode {
  display: flex; align-items: flex-start; gap: 10px; width: 100%; padding: 12px 12px 11px;
  border: 1.5px solid #cddfd8; border-radius: 14px; background: #fff; text-align: left;
  color: #1d2522; cursor: pointer; transition: border-color 0.16s ease, background 0.16s ease, box-shadow 0.16s ease;
}
.edMode:hover { border-color: #9ebcb2; background: #f8fbfa; }
.edMode.on { border-color: #0b8a68; background: #eef8f4; box-shadow: 0 0 0 3px rgba(11, 138, 104, 0.12); }
.edModeIc {
  display: grid; place-items: center; width: 34px; height: 34px; flex: none; border-radius: 11px;
  background: #e2f4ee; color: #087a5e;
}
.edMode.on .edModeIc { background: #0b8a68; color: #fff; }
.edModeCopy { display: flex; flex-direction: column; gap: 3px; flex: 1; min-width: 0; }
.edModeCopy strong { font-size: 14px; font-weight: 700; line-height: 1.35; }
.edModeCopy small { font-size: 12px; line-height: 1.5; color: #5b6764; }
.edModeRadio {
  width: 18px; height: 18px; flex: none; margin-top: 2px; border-radius: 50%;
  border: 1.5px solid #a9bdb6; background: #fff; display: grid; place-items: center;
}
.edMode.on .edModeRadio { border-color: #0b8a68; }
.edMode.on .edModeRadio i { width: 9px; height: 9px; border-radius: 50%; background: #0b8a68; }
.edModeHint { margin: 8px 0 0; font-size: 12px; line-height: 1.55; color: #63706c; }
.edModeErr { margin: 6px 0 0; font-size: 12px; color: #c45656; }
@media (max-width: 560px) { .edModes { grid-template-columns: 1fr; } }
</style>
