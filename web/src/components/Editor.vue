<script setup>
import { computed, nextTick, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ShieldCheck, QrCode, KeyRound, Clock3, UserRoundCheck, ImagePlus, Target, UserPlus } from 'lucide-vue-next'
import { now, api, refresh, busy, admin, fencesOf, error, data, token, coverOf, campusOptions } from '../store'
import LeaderPicker from './LeaderPicker.vue'
import FenceEditor from './FenceEditor.vue'
import AudiencePicker from './AudiencePicker.vue'
import ParticipantImporter from './ParticipantImporter.vue'

const props = defineProps({ initial: Object }),
  emit = defineEmits(['close'])
const editing = !!props.initial?.id

// 北京时间（UTC+08:00）与原生日期/时间输入之间的显式换算：不依赖浏览器本地时区。
const BJ_OFFSET = 8 * 3600 * 1000
function toBeijing(value) {
  if (!value) return { date: '', time: '' }
  const ms = value instanceof Date ? value.getTime() : Date.parse(String(value))
  if (!Number.isFinite(ms)) return { date: '', time: '' }
  const iso = new Date(ms + BJ_OFFSET).toISOString()
  return { date: iso.slice(0, 10), time: iso.slice(11, 16) }
}
const toISO = (date, time) => (date && time ? `${date}T${time}:00+08:00` : null)
const msOf = (iso) => (iso ? Date.parse(iso) : NaN)
const charLen = (s) => [...String(s || '')].length

const form = reactive({
  title: props.initial?.title || '',
  campus: props.initial?.campus || '紫霄中区',
  place: props.initial?.place || '',
  capacity: props.initial?.capacity != null && props.initial?.capacity !== '' ? Number(props.initial.capacity) : 30,
  task: props.initial?.task || '',
  standard: props.initial?.standard || '',
  notes: props.initial?.notes || '',
  attendance_mode: props.initial?.attendance_mode === 'qr' ? 'qr' : 'code',
  cover_url: props.initial?.cover_url || '',
  audience_scope: props.initial?.audience_scope || 'all',
  audience_targets: Array.isArray(props.initial?.audience_targets) ? [...props.initial.audience_targets] : [],
  pre_enroll_accounts: [...(props.initial?.pre_enroll_accounts || [])],
  leader_accounts: (props.initial?.leaders || []).map((s) => String(s?.account || '').trim()).filter(Boolean),
})
const campusChoices = computed(() => {
  const cur = String(form.campus || '').trim()
  return cur && !campusOptions.includes(cur) ? [cur, ...campusOptions] : campusOptions
})
const uploadingCover = ref(false)
const fileInputRef = ref(null)
const presetCovers = [
  { label: '校园广场', url: '/covers/volunteers.jpg' },
  { label: '图书馆', url: '/covers/library-hall.jpg' },
  { label: '书架整理', url: '/covers/library-shelf.jpg' },
  { label: '教学走廊', url: '/covers/hallway.jpg' },
  { label: '社区清扫', url: '/covers/cleanup.jpg' },
  { label: '花圃养护', url: '/covers/garden.jpg' },
  { label: '食堂秩序', url: '/covers/cafeteria.jpg' },
  { label: '单车摆放', url: '/covers/bikes.jpg' },
  { label: '档案整理', url: '/covers/archive.jpg' },
  { label: '操场跑道', url: '/covers/track.jpg' },
]
const coverPreview = () => form.cover_url || coverOf({ title: form.title })
function pickCoverFile() {
  if (uploadingCover.value) return
  fileInputRef.value?.click()
}
async function onCoverFileChange(ev) {
  const file = ev.target?.files?.[0]
  ev.target.value = ''
  if (!file) return
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) {
    ElMessage.warning('仅支持 JPG、PNG 或 WebP 格式的图片')
    return
  }
  if (file.size > 5 * 1024 * 1024) {
    ElMessage.warning('活动照片不能超过 5 MB')
    return
  }
  uploadingCover.value = true
  try {
    const fd = new FormData()
    fd.append('file', file)
    const res = await fetch('/api/v1/uploads/cover', {
      method: 'POST',
      headers: token.value ? { Authorization: 'Bearer ' + token.value } : {},
      body: fd,
    })
    const json = await res.json().catch(() => ({}))
    if (!res.ok || !json.url) throw new Error(json.message || '上传失败，请重试')
    form.cover_url = json.url
    ElMessage.success('活动照片已上传')
  } catch (e) {
    ElMessage.error(e?.message || '上传失败，请重试')
  } finally {
    uploadingCover.value = false
  }
}
// 草稿/旧活动按服务端返回无损回显；新建不写入任何默认场地坐标（校区预设只作地图初始视野）
const initFences = editing ? fencesOf(props.initial) : []

const TIME_ROWS = [
  {
    group: '活动时间',
    fields: [
      { key: 'start_at', short: '开始', aria: '活动开始', missing: '请选择活动开始时间' },
      { key: 'end_at', short: '结束', aria: '活动结束', missing: '请选择活动结束时间' },
    ],
  },
  {
    group: '报名时间',
    fields: [
      { key: 'signup_start', short: '开始', aria: '报名开始', missing: '请选择报名开始时间' },
      { key: 'deadline', short: '结束', aria: '报名结束', missing: '请选择报名结束时间' },
    ],
  },
]
const ALL_TIMES = TIME_ROWS.flatMap((r) => r.fields)
const times = reactive({
  start_at: { date: '', time: '' },
  end_at: { date: '', time: '' },
  signup_start: { date: '', time: '' },
  deadline: { date: '', time: '' },
})
for (const f of ALL_TIMES) Object.assign(times[f.key], toBeijing(props.initial?.[f.key]))
// 新建活动默认「立即开放」：报名开始预填为当前北京时间（可随时改成未来时间预约开放）
if (!editing) Object.assign(times.signup_start, toBeijing(new Date(now.value.valueOf())))
const iso = reactive({ start_at: '', end_at: '', signup_start: '', deadline: '' })
for (const f of ALL_TIMES) iso[f.key] = toISO(times[f.key].date, times[f.key].time)

function syncTime(key) {
  iso[key] = toISO(times[key].date, times[key].time)
  errors[key] = ''
}
function validDate(s) {
  return /^\d{4}-\d{2}-\d{2}$/.test(String(s || ''))
}
function autoCopyDates(key) {
  if (key === 'start_at' && validDate(times.start_at.date)) {
    if (!times.end_at.date) {
      times.end_at.date = times.start_at.date
      syncTime('end_at')
      errors.end_at = ''
    }
    if (!times.deadline.date) {
      times.deadline.date = times.start_at.date
      syncTime('deadline')
      errors.deadline = ''
    }
  }
  if (key === 'signup_start' && validDate(times.signup_start.date)) {
    if (!times.deadline.date) {
      times.deadline.date = times.signup_start.date
      syncTime('deadline')
      errors.deadline = ''
    }
  }
}
function onDateInput(key) {
  syncTime(key)
  autoCopyDates(key)
}
function onTimeInput(key) {
  syncTime(key)
}
function fillTime(key, value) {
  const p = toBeijing(value)
  times[key].date = p.date
  times[key].time = p.time
  syncTime(key)
}
const snapMinute = (ms) => Math.floor(ms / 60000) * 60000
function presetAll() {
  const base = snapMinute(now.value.valueOf())
  const start = base + 3 * 60000
  fillTime('signup_start', new Date(base))
  fillTime('start_at', new Date(start))
  fillTime('deadline', new Date(start))
  fillTime('end_at', new Date(start + 30 * 60000))
}
function openNow() {
  fillTime('signup_start', new Date(snapMinute(now.value.valueOf())))
  errors.signup_start = ''
}

const ERR_KEYS = ['title', 'campus', 'place', 'capacity', 'audience_targets', 'pre_enroll_accounts', 'leader_accounts', 'start_at', 'end_at', 'signup_start', 'deadline', 'task', 'standard', 'notes', 'attendance_mode']
const errors = reactive({
  title: '',
  campus: '',
  place: '',
  capacity: '',
  audience_targets: '',
  pre_enroll_accounts: '',
  leader_accounts: '',
  start_at: '',
  end_at: '',
  signup_start: '',
  deadline: '',
  task: '',
  standard: '',
  notes: '',
  attendance_mode: '',
})
const fenceRef = ref(null)

function checkTimeField(key, publish, field) {
  const pair = times[key]
  const hasDate = validDate(pair.date)
  const hasTime = /^\d{2}:\d{2}$/.test(String(pair.time || ''))
  if (!pair.date && !pair.time) {
    if (publish) errors[key] = field.missing
    return false
  }
  if (!hasDate || !hasTime) {
    errors[key] = '请选择完整的日期和时间'
    return false
  }
  return true
}

function focusField(key) {
  nextTick(() => {
    const wrap = document.querySelector('#ed-' + key)
    const el = wrap?.querySelector('input, textarea')
    if (el) {
      el.focus({ preventScroll: true })
      el.scrollIntoView({ block: 'center', behavior: 'smooth' })
    } else {
      wrap?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    }
  })
}

// 与 contracts/api.md 及服务端校验同口径；发布校验全部必填项并按分区顺序定位首个错误字段。
function validate(publish) {
  for (const k of ERR_KEYS) errors[k] = ''
  const fail = (k, m) => {
    if (!errors[k]) errors[k] = m
  }

  // 1. 基本信息
  const title = String(form.title || '').trim()
  if (!title) {
    if (publish) fail('title', '请填写活动名称')
  } else if (charLen(title) < 2) fail('title', '活动名称至少 2 个字')
  else if (charLen(title) > 40) fail('title', '活动名称不能超过 40 个字')

  const campus = String(form.campus || '').trim()
  if (!campus) {
    if (publish) fail('campus', '请选择片区')
  } else if (charLen(campus) > 40) fail('campus', '片区名称过长')

  const place = String(form.place || '').trim()
  if (!place) {
    if (publish) fail('place', '请填写集合点')
  } else if (charLen(place) > 100) fail('place', '集合点不能超过 100 个字')

  const capRaw = form.capacity
  const capEmpty = capRaw === null || capRaw === undefined || capRaw === ''
  const cap = Number(capRaw)
  if (capEmpty) {
    if (publish) fail('capacity', '名额需为 1–500 的整数')
  } else if (!Number.isInteger(cap) || cap < 0 || cap > 500 || (publish && cap < 1)) {
    fail('capacity', '名额需为 1–500 的整数')
  }

  // 1b. 发布对象与预设参加名单
  if (form.audience_scope && form.audience_scope !== 'all' && !(form.audience_targets || []).length) {
    if (publish) fail('audience_targets', '请至少选择一个发布对象')
  }

  // 2. 带队人
  const leaders = []
  for (const raw of form.leader_accounts || []) {
    const acc = String(raw || '').trim()
    if (acc && !leaders.includes(acc)) leaders.push(acc)
  }
  if (publish && !leaders.length) fail('leader_accounts', '请选择至少一名带队人')

  // 3/4. 活动时间与报名时间
  const ok = {}
  for (const f of ALL_TIMES) ok[f.key] = checkTimeField(f.key, publish, f)
  const startOK = ok.start_at,
    endOK = ok.end_at,
    signupOK = ok.signup_start,
    deadlineOK = ok.deadline
  const stMs = msOf(iso.start_at),
    etMs = msOf(iso.end_at),
    ssMs = msOf(iso.signup_start),
    dlMs = msOf(iso.deadline)
  const termInfo = data.term && data.term.start_date ? data.term : null
  if (startOK && endOK) {
    if (stMs >= etMs) fail('end_at', '结束时间须晚于开始时间')
    else if (times.start_at.date !== times.end_at.date) fail('end_at', '活动开始与结束须在同一天')
  }
  if (signupOK && deadlineOK && ssMs >= dlMs) fail('deadline', '报名结束须晚于报名开始')
  if (deadlineOK && startOK && dlMs > stMs) fail('deadline', '报名结束不能晚于活动开始')
  if (publish && deadlineOK && !(dlMs > now.value.valueOf())) fail('deadline', '报名结束须晚于当前时间')
  // 学期范围（服务端兜底；有 term 信息时前端同步提示）
  if (termInfo && termInfo.start_date && termInfo.end_date) {
    for (const [key, dateVal] of [
      ['start_at', startOK ? times.start_at.date : ''],
      ['end_at', endOK ? times.end_at.date : ''],
    ]) {
      if (dateVal && !errors[key] && (dateVal < termInfo.start_date || dateVal > termInfo.end_date))
        fail(key, `场次日期须在本学期 ${termInfo.start_date} 至 ${termInfo.end_date} 之内`)
    }
  }

  // 5. 劳动内容
  const task = String(form.task || '').trim()
  if (!task) {
    if (publish) fail('task', '请填写劳动任务')
  } else if (charLen(task) > 500) fail('task', '劳动任务不能超过 500 个字')
  const standard = String(form.standard || '').trim()
  if (!standard) {
    if (publish) fail('standard', '请填写完成标准')
  } else if (charLen(standard) > 500) fail('standard', '完成标准不能超过 500 个字')
  if (charLen(String(form.notes || '').trim()) > 500) fail('notes', '补充说明不能超过 500 个字')

  // 6. 现场核验
  if (!['code', 'qr'].includes(form.attendance_mode)) fail('attendance_mode', '请选择现场核验方式')
  const fv = fenceRef.value ? fenceRef.value.validate(true, { reveal: false }) : { ok: true, first: '', payload: [] }

  const firstField = ERR_KEYS.find((k) => errors[k])
  if (firstField) {
    focusField(firstField)
    return null
  }
  if (!fv.ok) {
    fenceRef.value?.focusFirstError(fv.first)
    return null
  }
  return { payload: fv.payload || [] }
}

async function applyServerError(e) {
  let toast = true
  const field = e.field || e.data?.field || ''
  if (e.code === 'STALE_VERSION') {
    toast = false
    ElMessage.warning('活动已被其他人修改，本次未保存；请关闭后重新打开编辑以载入最新内容')
    return
  }
  if (e.code === 'VALIDATION_ERROR' && field) {
    if (field.startsWith('fences') || field.startsWith('geo_')) {
      fenceRef.value?.applyServerError(field, e.message)
    } else if (ERR_KEYS.includes(field)) {
      errors[field] = e.message
      focusField(field)
    }
  } else if (field === 'leader_accounts' || e.code === 'TIME_CONFLICT' || e.code === 'LEADER_REQUIRED') {
    errors.leader_accounts = e.message
    focusField('leader_accounts')
  }
  if (toast) ElMessage.error(e.message || '保存失败，请稍后重试')
}

async function send(publish) {
  if (busy.value) return
  const checked = validate(publish)
  if (!checked) return
  const body = {
    title: String(form.title || '').trim(),
    campus: String(form.campus || '').trim(),
    place: String(form.place || '').trim(),
    capacity: form.capacity === null || form.capacity === undefined || form.capacity === '' ? null : Number(form.capacity),
    task: String(form.task || '').trim(),
    standard: String(form.standard || '').trim(),
    notes: String(form.notes || '').trim(),
    start_at: iso.start_at || '',
    end_at: iso.end_at || '',
    signup_start: iso.signup_start || '',
    deadline: iso.deadline || '',
    leader_accounts: [...new Set((form.leader_accounts || []).map((s) => String(s || '').trim()).filter(Boolean))],
    attendance_mode: form.attendance_mode,
    cover_url: String(form.cover_url || '').trim(),
    audience_scope: form.audience_scope || 'all',
    audience_targets: form.audience_scope === 'all' ? [] : form.audience_targets,
    pre_enroll_accounts: [...form.pre_enroll_accounts],
    fences: checked.payload,
    publish: !!publish,
  }
  if (editing) body.version = props.initial.version
  busy.value = true
  try {
    const res = await api('/activities' + (editing ? '/' + props.initial.id : ''), body, editing ? 'PATCH' : 'POST')
    await refresh()
    if (!error.value) {
      const imp = res?.import_result
      if (imp) {
        const okCnt = (imp.added?.length || 0) + (imp.upgraded_from_pending?.length || 0)
        const skipped = [
          ['未找到', imp.not_found], ['时间冲突', imp.time_conflict?.map(x => x.account + '（' + x.activity + '）')],
          ['本场带队人', imp.is_leader], ['已报名', imp.already_active],
        ].filter(([, list]) => list?.length)
        if (skipped.length) ElMessageBox.alert(skipped.map(([label, list]) => label + '　' + list.join('、')).join('\n'), '未新增名单', { confirmButtonText: '知道了' }).catch(() => {})
        const skipCnt = (imp.already_active?.length || 0) + (imp.not_found?.length || 0) + (imp.time_conflict?.length || 0) + (imp.is_leader?.length || 0)
        ElMessage.success(
          `${publish ? '活动已发布' : '草稿已保存'} · 导入名单成功 ${okCnt} 人` +
            (skipCnt ? `（跳过 ${skipCnt} 人）` : '') +
            ` · 剩余 ${imp.remaining} 席`,
        )
      } else {
        ElMessage.success(publish ? '活动已发布，学生端可见' : '草稿已保存')
      }
    }
    emit('close')
  } catch (e) {
    await applyServerError(e)
    await refresh()
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <el-drawer
    :model-value="true"
    :title="editing ? '编辑活动草稿' : '新建活动'"
    size="620px"
    class="editorDrawer"
    :close-on-click-modal="false"
    @close="emit('close')"
  >
    <el-form label-position="top" class="editorForm" @submit.prevent>
      <!-- 1. 基本信息 -->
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
        <el-form-item label="活动照片（选填）" id="ed-cover_url">
          <div class="edCoverBox">
            <div class="edCoverPreview">
              <img :src="coverPreview()" alt="活动封面预览" />
            </div>
            <div class="edCoverOps">
              <input ref="fileInputRef" type="file" accept="image/jpeg,image/png,image/webp" hidden @change="onCoverFileChange" />
              <div class="edCoverBtns">
                <el-button plain size="small" :loading="uploadingCover" @click="pickCoverFile">
                  <ImagePlus :size="14" aria-hidden="true" />{{ uploadingCover ? '上传中…' : '上传照片' }}
                </el-button>
                <el-button v-if="form.cover_url" link size="small" @click="form.cover_url = ''">恢复自动匹配</el-button>
              </div>
              <small class="edCoverHint">支持 JPG/PNG/WebP（≤5MB），也可点选下方默认封面</small>
              <div class="edCoverPresets">
                <button
                  v-for="p in presetCovers"
                  :key="p.url"
                  type="button"
                  class="edCoverThumb"
                  :class="{ on: form.cover_url === p.url }"
                  :title="p.label"
                  @click="form.cover_url = p.url"
                >
                  <img :src="p.url" :alt="p.label" />
                </button>
              </div>
            </div>
          </div>
        </el-form-item>
        <div class="edGrid">
          <el-form-item label="片区" :error="errors.campus" id="ed-campus">
            <el-select v-model="form.campus" placeholder="选择片区" style="width: 100%" @change="errors.campus = ''">
              <el-option v-for="z in campusChoices" :key="z" :label="z" :value="z" />
            </el-select>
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

      <!-- 2. 发布对象与预设名单 -->
      <section v-if="admin" class="edSec">
        <div class="edSecHead">
          <h4><Target :size="15" class="edSecIc" aria-hidden="true" />发布对象</h4>
          <span class="edCount">{{ form.audience_scope === 'all' ? '全校可见' : `定向 · 已选 ${form.audience_targets.length} 项` }}</span>
        </div>
        <div id="ed-audience_targets">
          <AudiencePicker
            v-model:scope="form.audience_scope"
            v-model:targets="form.audience_targets"
            :error="errors.audience_targets"
            @change="errors.audience_targets = ''"
          />
        </div>
      </section>

      <section v-if="admin" class="edSec">
        <div class="edSecHead">
          <h4><UserPlus :size="15" class="edSecIc" aria-hidden="true" />直接添加名单（选填）</h4>
          <span class="edCount">{{ form.pre_enroll_accounts.length ? `已选 ${form.pre_enroll_accounts.length} 人` : '可跳过' }}</span>
        </div>
        <div id="ed-pre_enroll_accounts">
          <ParticipantImporter
            v-model="form.pre_enroll_accounts"
            :capacity="Number(form.capacity) || 0"
            @update:model-value="errors.pre_enroll_accounts = ''"
            @raise-capacity="(n) => { form.capacity = n; errors.capacity = ''; errors.pre_enroll_accounts = '' }"
          />
          <p v-if="errors.pre_enroll_accounts" class="edModeErr" role="alert">{{ errors.pre_enroll_accounts }}</p>
        </div>
      </section>

      <!-- 3. 带队人 -->
      <section class="edSec">
        <div class="edSecHead">
          <h4><UserRoundCheck :size="15" class="edSecIc" aria-hidden="true" />带队人</h4>
          <span class="edCount">已选 {{ form.leader_accounts.length }} 人</span>
        </div>
        <el-form-item label="指派带队人" id="ed-leader_accounts" :error="errors.leader_accounts">
          <LeaderPicker
            v-model="form.leader_accounts"
            :leaders="initial.leaders || []"
            aria-label="选择带队人"
            @change="errors.leader_accounts = ''"
          />
        </el-form-item>
        <p class="edHint">
          {{ admin ? '可按姓名、学号或班级搜索多选。' : '输入学生账号后回车添加。' }}
        </p>
      </section>

      <!-- 3. 活动时间 -->
      <section class="edSec">
        <div class="edSecHead">
          <h4><Clock3 :size="15" class="edSecIc" aria-hidden="true" />活动时间</h4>
          <button type="button" class="link edPreset" @click="presetAll">快速填时间</button>
        </div>
        <div v-for="f in TIME_ROWS[0].fields" :key="f.key" class="timeRow" :id="'ed-' + f.key">
          <span class="trLabel">{{ f.short }}</span>
          <input
            type="date"
            :id="'ed-' + f.key + '-date'"
            v-model="times[f.key].date"
            :aria-label="f.aria + '日期'"
            @input="onDateInput(f.key)"
            @change="onDateInput(f.key)"
          />
          <input
            type="time"
            step="60"
            :id="'ed-' + f.key + '-time'"
            v-model="times[f.key].time"
            :aria-label="f.aria + '时间'"
            @input="onTimeInput(f.key)"
            @change="onTimeInput(f.key)"
          />
          <small v-if="errors[f.key]" class="trErr" role="alert">{{ errors[f.key] }}</small>
        </div>
        <p class="edHint">活动起止须在同一天。</p>
      </section>

      <!-- 4. 报名时间 -->
      <section class="edSec">
        <div class="edSecHead">
          <h4>报名时间</h4>
          <button type="button" class="link edPreset" @click="openNow">立即开放</button>
        </div>
        <div v-for="f in TIME_ROWS[1].fields" :key="f.key" class="timeRow" :id="'ed-' + f.key">
          <span class="trLabel">{{ f.short }}</span>
          <input
            type="date"
            :id="'ed-' + f.key + '-date'"
            v-model="times[f.key].date"
            :aria-label="f.aria + '日期'"
            @input="onDateInput(f.key)"
            @change="onDateInput(f.key)"
          />
          <input
            type="time"
            step="60"
            :id="'ed-' + f.key + '-time'"
            v-model="times[f.key].time"
            :aria-label="f.aria + '时间'"
            @input="onTimeInput(f.key)"
            @change="onTimeInput(f.key)"
          />
          <small v-if="errors[f.key]" class="trErr" role="alert">{{ errors[f.key] }}</small>
        </div>
        <p class="edHint">默认立即开放报名，截止时间不晚于活动开始。</p>
      </section>

      <!-- 5. 劳动内容 -->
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
        <el-form-item label="补充安排（选填）" :error="errors.notes" id="ed-notes">
          <el-input
            v-model="form.notes"
            maxlength="200"
            placeholder="如：提供扫帚、垃圾夹和手套；雨天改为楼道清洁"
            @input="errors.notes = ''"
          />
        </el-form-item>
      </section>

      <!-- 6. 签到设置 -->
      <section class="edSec edGeoSection">
        <div class="edSecHead">
          <h4><ShieldCheck :size="15" class="edSecIc" aria-hidden="true" />签到设置</h4>
        </div>
        <div class="edModeWrap" id="ed-attendance_mode">
          <span class="edModeLabel">签到方式</span>
          <div class="edModes" role="radiogroup" aria-label="签到方式">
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
        <FenceEditor ref="fenceRef" :initial="initFences" :campus="form.campus" />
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
.edSecHead { flex-wrap: wrap; row-gap: 3px; align-items: flex-start; }
.edSecHead h4 { display: flex; align-items: center; gap: 6px; white-space: nowrap; flex: none; }
.edCoverBox { display: flex; gap: 14px; align-items: flex-start; width: 100%; }
.edCoverPreview { flex: none; width: 112px; height: 74px; border-radius: 10px; overflow: hidden; border: 1px solid #e6e6e0; background: #f4f5f6; }
.edCoverPreview img { display: block; width: 100%; height: 100%; object-fit: cover; }
.edCoverOps { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
.edCoverBtns { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.edCoverHint { font-size: 11.5px; color: var(--grey); line-height: 1.4; }
.edCoverPresets { display: flex; flex-wrap: wrap; gap: 5px; }
.edCoverThumb { width: 38px; height: 26px; border-radius: 5px; overflow: hidden; border: 1.5px solid transparent; padding: 0; background: #f4f5f6; }
.edCoverThumb img { display: block; width: 100%; height: 100%; object-fit: cover; }
.edCoverThumb.on { border-color: #0f5d46; box-shadow: 0 0 0 1px #0f5d46; }
@media (max-width: 480px) { .edCoverBox { flex-direction: column; } .edCoverPreview { width: 100%; height: 128px; } }
.edSecHead > span { text-align: right; line-height: 1.45; }
.edCount { font-size: 12px; color: var(--grey); white-space: nowrap; }
.edHint { margin: 0 0 10px; font-size: 12px; line-height: 1.6; color: var(--grey); }
.edSecHead + .edHint { margin-top: -4px; }
.timeRow {
  display: grid;
  grid-template-columns: 40px minmax(0, 1.35fr) minmax(0, 1fr);
  gap: 6px 10px;
  align-items: center;
  margin-top: 10px;
  color: #50625d;
  font-size: 14px;
}
.timeRow .trLabel {
  font-size: 13px;
  font-weight: 650;
  color: var(--ink-2);
}
.timeRow input {
  width: 100%;
  min-width: 0;
  height: 42px;
  box-sizing: border-box;
  padding: 0 10px;
  border-radius: 12px;
  border: 1px solid #9fbab0;
  background: #fff;
  font: inherit;
  font-size: 14px;
  color: #162e28;
  color-scheme: light;
  scroll-margin-bottom: 110px;
}
.timeRow input:focus {
  outline: 3px solid rgba(10, 149, 101, 0.16);
  border-color: #087457;
}
.timeRow .trErr {
  grid-column: 2 / -1;
  margin-top: -2px;
  color: #b0312d;
  font-size: 12px;
  line-height: 1.45;
}
.timeRow:has(.trErr) input[type='date'],
.timeRow:has(.trErr) input[type='time'] {
  border-color: #d98b86;
}
@media (max-width: 440px) {
  .timeRow {
    grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
    gap: 6px 8px;
    margin-top: 12px;
  }
  .timeRow .trLabel {
    grid-column: 1 / -1;
    font-size: 12.5px;
    line-height: 1.3;
  }
  .timeRow input {
    height: 44px;
    font-size: 15px;
    padding: 0 8px;
  }
  .timeRow .trErr {
    grid-column: 1 / -1;
  }
}
.edModeWrap { margin-bottom: 14px; }
.edModeLabel { display: block; margin-bottom: 7px; font-size: 13px; font-weight: 600; color: var(--el-text-color-regular, #4b5551); }
.edModes { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.edMode {
  display: flex; align-items: flex-start; gap: 10px; width: 100%; padding: 12px 12px 11px;
  border: 1.5px solid #cddfd8; border-radius: 14px; background: #fff; text-align: left;
  color: #1d2522; cursor: pointer; transition: border-color 0.16s ease, background 0.16s ease, box-shadow 0.16s ease;
}
.edMode:hover { border-color: #9ca3af; background: #f8fbfa; }
.edMode.on { border-color: #0f5d46; background: #f4f7f5; box-shadow: 0 0 0 3px rgba(15, 93, 70, 0.08); }
.edModeIc { display: grid; place-items: center; width: 34px; height: 34px; flex: none; border-radius: 11px; background: #f0f3f2; color: #0f5d46; }
.edMode.on .edModeIc { background: #0f5d46; color: #fff; }
.edModeCopy { display: flex; flex-direction: column; gap: 3px; flex: 1; min-width: 0; }
.edModeCopy strong { font-size: 14px; font-weight: 700; line-height: 1.35; }
.edModeCopy small { font-size: 12px; line-height: 1.5; color: #5b6764; }
.edModeRadio { width: 18px; height: 18px; flex: none; margin-top: 2px; border-radius: 50%; border: 1.5px solid #a9bdb6; background: #fff; display: grid; place-items: center; }
.edMode.on .edModeRadio { border-color: #0f5d46; }
.edMode.on .edModeRadio i { width: 9px; height: 9px; border-radius: 50%; background: #0f5d46; }
.edModeErr { margin: 6px 0 0; font-size: 12px; color: #c45656; }
@media (max-width: 560px) { .edModes { grid-template-columns: 1fr; } }
</style>
