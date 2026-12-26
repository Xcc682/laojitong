<script setup>
import { computed, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ClipboardPaste, FileSpreadsheet, UserPlus, Upload, CheckCircle2, AlertTriangle, X } from 'lucide-vue-next'
import { api, data } from '../store'

const props = defineProps({
  // 草稿/新建模式使用 v-model（账号数组）；传 activityId 时进入活动后置导入模式（自带提交按钮与结果明细）。
  modelValue: { type: Array, default: () => [] },
  activityId: { type: String, default: '' },
  capacity: { type: Number, default: 0 },
  currentCount: { type: Number, default: 0 },
})
const emit = defineEmits(['update:modelValue', 'raise-capacity', 'imported'])

const standalone = computed(() => !!props.activityId)
const tab = ref('paste')
const pasteText = ref('')
const fileInput = ref(null)
const fileInfo = ref('')
const localAccounts = ref([])
const submitting = ref(false)
const report = ref(null)

const accounts = computed({
  get: () => (standalone.value ? localAccounts.value : props.modelValue || []),
  set: (val) => {
    const clean = dedupe(val)
    if (standalone.value) localAccounts.value = clean
    else emit('update:modelValue', clean)
  },
})

function dedupe(list) {
  const seen = new Set()
  const out = []
  for (const raw of list || []) {
    const s = String(raw ?? '').trim()
    if (!s || seen.has(s)) continue
    seen.add(s)
    out.push(s)
  }
  return out
}

const studentMap = computed(() => {
  const map = new Map()
  for (const s of data.students || []) {
    if (s?.account) map.set(String(s.account).trim(), s)
    if (s?.student_no) map.set(String(s.student_no).trim(), s)
  }
  return map
})

const studentOpts = computed(() =>
  (data.students || [])
    .filter((s) => s?.account)
    .map((s) => ({
      value: String(s.student_no || s.account).trim(),
      name: String(s.name || '').trim(),
      account: String(s.account || '').trim(),
      student_no: String(s.student_no || '').trim(),
      class_name: String(s.class_name || '').trim(),
    })),
)

const remainingSeats = computed(() => {
  if (!props.capacity) return null
  return Math.max(0, Number(props.capacity) - Number(props.currentCount || 0))
})

const overCapacity = computed(() => {
  if (!props.capacity) return false
  if (standalone.value) return false
  return accounts.value.length > props.capacity
})

const displayLabel = (acc) => {
  const s = studentMap.value.get(acc)
  return s?.name ? `${s.name} · ${acc}` : acc
}

function splitTokens(raw) {
  return dedupe(
    String(raw || '')
      .split(/[\s,，;；\t\r\n、]+/)
      .map((s) => s.replace(/^["']|["']$/g, '').trim())
      .filter(Boolean),
  )
}

function applyPaste() {
  const tokens = splitTokens(pasteText.value)
  if (!tokens.length) {
    ElMessage.warning('请先粘贴学号或账号')
    return
  }
  const before = accounts.value.length
  const next = dedupe([...accounts.value, ...tokens])
  const added = next.length - before
  accounts.value = next
  pasteText.value = ''
  ElMessage.success(added ? `已识别加入 ${added} 人` : '所填学号已在名单中')
}

function parseCSVLine(line) {
  const cols = []
  let cur = ''
  let inQ = false
  for (let i = 0; i < line.length; i++) {
    const ch = line[i]
    if (ch === '"') {
      if (inQ && line[i + 1] === '"') {
        cur += '"'
        i++
      } else inQ = !inQ
    } else if ((ch === ',' || ch === '\t' || ch === ';') && !inQ) {
      cols.push(cur.trim())
      cur = ''
    } else cur += ch
  }
  cols.push(cur.trim())
  return cols
}

async function decodeFileText(file) {
  const buf = await file.arrayBuffer()
  const utf8 = new TextDecoder('utf-8').decode(buf)
  if (!utf8.includes('\ufffd')) return utf8
  try {
    return new TextDecoder('gbk').decode(buf)
  } catch {
    return utf8
  }
}

async function onFileChange(ev) {
  const file = ev.target?.files?.[0]
  ev.target.value = ''
  if (!file) return
  if (file.size > 2 * 1024 * 1024) {
    ElMessage.warning('文件不能超过 2 MB')
    return
  }
  const text = await decodeFileText(file)
  const lines = text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
  if (!lines.length) {
    ElMessage.warning('文件内容为空')
    return
  }
  const firstCols = parseCSVLine(lines[0]).map((c) => c.toLowerCase())
  const headerNames = ['学号', '账号', '学生学号', 'student_no', 'studentno', 'account', 'id']
  let colIdx = firstCols.findIndex((c) => headerNames.some((h) => c === h || c.includes(h)))
  let startRow = 0
  if (colIdx >= 0) {
    startRow = 1
  } else {
    colIdx = 0
    if (/^[a-z\u4e00-\u9fa5]{2,}$/.test(firstCols[0]) && !/^[a-z]{0,4}\d{2,}$/i.test(firstCols[0])) {
      startRow = 1
    }
  }
  const found = []
  for (let i = startRow; i < lines.length; i++) {
    const cols = parseCSVLine(lines[i])
    const val = String(cols[colIdx] || '').trim()
    if (val) found.push(val)
  }
  const clean = dedupe(found)
  if (!clean.length) {
    ElMessage.warning('未识别到学号或账号，请检查列格式')
    return
  }
  const before = accounts.value.length
  const next = dedupe([...accounts.value, ...clean])
  const added = next.length - before
  accounts.value = next
  fileInfo.value = `${file.name}（识别 ${clean.length} 人，新增 ${added} 人）`
  ElMessage.success(`已从文件读取 ${clean.length} 个学号/账号`)
}

function removeOne(acc) {
  accounts.value = accounts.value.filter((x) => x !== acc)
}
function clearAll() {
  accounts.value = []
  fileInfo.value = ''
  pasteText.value = ''
}

async function submitImport() {
  if (submitting.value || !standalone.value) return
  if (!accounts.value.length) {
    ElMessage.warning('请先添加要导入的学号或账号')
    return
  }
  submitting.value = true
  report.value = null
  try {
    const path = '/activities/' + props.activityId + '/import-participants'
    const list = [...accounts.value]
    const { result } = await api(path, { accounts: list, preview: true })
    const added = [...result.added, ...result.upgraded_from_pending]
    const skipped = list.length - added.length
    const ok = await ElMessageBox.confirm(
      '新增 ' + added.length + ' 人，跳过 ' + skipped + ' 人，剩余 ' + result.remaining + ' 席',
      '确认导入名单', { confirmButtonText: '确认导入', cancelButtonText: '返回' }
    ).then(() => true, () => false)
    if (!ok) return
    const res = await api(path, { accounts: list })
    report.value = res.result || null
    const okCnt = (report.value?.added?.length || 0) + (report.value?.upgraded_from_pending?.length || 0)
    ElMessage.success(`导入完成：成功 ${okCnt} 人`)
    accounts.value = []
    fileInfo.value = ''
    emit('imported', report.value)
  } catch (e) {
    ElMessage.error(e?.message || '导入失败，请检查名单')
  } finally {
    submitting.value = false
  }
}

defineExpose({ clearAll, applyPaste })
</script>

<template>
  <div class="impBox">
    <div class="impTabs" role="tablist" aria-label="导入方式">
      <button type="button" class="impTab" :class="{ on: tab === 'paste' }" role="tab" :aria-selected="tab === 'paste'" @click="tab = 'paste'">
        <ClipboardPaste :size="14" aria-hidden="true" /><span>粘贴学号</span>
      </button>
      <button type="button" class="impTab" :class="{ on: tab === 'file' }" role="tab" :aria-selected="tab === 'file'" @click="tab = 'file'">
        <FileSpreadsheet :size="14" aria-hidden="true" /><span>上传 CSV/TXT</span>
      </button>
      <button type="button" class="impTab" :class="{ on: tab === 'pick' }" role="tab" :aria-selected="tab === 'pick'" @click="tab = 'pick'">
        <UserPlus :size="14" aria-hidden="true" /><span>名册勾选</span>
      </button>
    </div>

    <div v-if="tab === 'paste'" class="impPane">
      <el-input
        v-model="pasteText"
        type="textarea"
        :rows="3"
        placeholder="粘贴学号或账号，支持换行、空格、逗号或 Excel 列直接粘贴"
      />
      <div class="impPaneBar">
        <small class="impHint">自动去重，导入后直接默认报名成功</small>
        <el-button size="small" type="primary" plain :disabled="!pasteText.trim()" @click="applyPaste">识别加入</el-button>
      </div>
    </div>

    <div v-else-if="tab === 'file'" class="impPane">
      <input ref="fileInput" type="file" accept=".csv,.txt,text/csv,text/plain" hidden @change="onFileChange" />
      <button type="button" class="impDrop" @click="fileInput?.click()">
        <Upload :size="18" aria-hidden="true" />
        <span>选择 CSV 或 TXT 文件</span>
        <small>自动识别「学号」「账号」表头，兼容 UTF-8 / GBK 编码</small>
      </button>
      <p v-if="fileInfo" class="impFileOk">{{ fileInfo }}</p>
    </div>

    <div v-else class="impPane">
      <el-select
        :model-value="accounts"
        @update:model-value="(v) => (accounts = v)"
        multiple
        filterable
        collapse-tags
        collapse-tags-tooltip
        :max-collapse-tags="3"
        placeholder="搜索姓名、学号或班级勾选"
        no-match-text="未找到学生"
        style="width: 100%"
      >
        <el-option
          v-for="s in studentOpts"
          :key="s.account"
          :value="s.value"
          :label="`${s.name} · ${s.value}${s.class_name ? ' · ' + s.class_name : ''}`"
        >
          <div class="impOpt">
            <b>{{ s.name }}</b>
            <span>{{ s.value }}</span>
            <em v-if="s.class_name">{{ s.class_name }}</em>
          </div>
        </el-option>
      </el-select>
    </div>

    <div v-if="accounts.length" class="impQueue">
      <div class="impQueueHead">
        <span>待导入 <b>{{ accounts.length }}</b> 人<template v-if="standalone && remainingSeats != null">（当前剩余 {{ remainingSeats }} 席）</template><template v-else-if="capacity">（名额 {{ capacity }}）</template></span>
        <button type="button" class="link" @click="clearAll">清空</button>
      </div>
      <div class="impChips">
        <span v-for="acc in accounts" :key="acc" class="impChip">
          {{ displayLabel(acc) }}
          <button type="button" class="impChipX" :aria-label="'移除 ' + acc" @click="removeOne(acc)"><X :size="11" /></button>
        </span>

      </div>
      <div v-if="overCapacity" class="impWarn" role="alert">
        <AlertTriangle :size="14" aria-hidden="true" />
        <span>名单人数超过名额，发布时按有效新增人数核算</span>
        <button v-if="!standalone" type="button" class="link impRaise" @click="emit('raise-capacity', accounts.length)">
          调至 {{ accounts.length }} 人
        </button>
      </div>
    </div>

    <div v-if="standalone" class="impSubmitBar">
      <el-button type="primary" :loading="submitting" :disabled="!accounts.length" @click="submitImport">
        {{ accounts.length ? `确认导入 ${accounts.length} 人` : '确认导入' }}
      </el-button>
    </div>

    <div v-if="report" class="impReport" role="status">
      <div class="impRepHead">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span>导入结果 · 当前已报名 {{ report.count }} / {{ report.capacity }}（余 {{ report.remaining }} 席）</span>
      </div>
      <div class="impRepStats">
        <span class="repTag ok">新增成功 {{ report.added?.length || 0 }}</span>
        <span v-if="report.upgraded_from_pending?.length" class="repTag ok">待审转正 {{ report.upgraded_from_pending.length }}</span>
        <span v-if="report.already_active?.length" class="repTag mute">已在名单 {{ report.already_active.length }}</span>
        <span v-if="report.is_leader?.length" class="repTag mute">已是带队 {{ report.is_leader.length }}</span>
        <span v-if="report.time_conflict?.length" class="repTag warn">时间冲突 {{ report.time_conflict.length }}</span>
        <span v-if="report.not_found?.length" class="repTag bad">未找到 {{ report.not_found.length }}</span>
      </div>
      <ul class="impRepNotes">
        <li v-if="report.already_active?.length">已报名　{{ report.already_active.join("、") }}</li>
        <li v-if="report.not_found?.length">未找到账号/学号：{{ report.not_found.join('、') }}</li>
        <li v-if="report.time_conflict?.length">时间冲突未导入：{{ report.time_conflict.map((x) => `${x.name}(${x.account}) 冲突「${x.activity}」`).join('；') }}</li>
        <li v-if="report.is_leader?.length">已是本场带队人：{{ report.is_leader.join('、') }}</li>
      </ul>
    </div>
  </div>
</template>

<style scoped>
.impBox {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}
.impTabs {
  display: inline-flex;
  gap: 4px;
  padding: 4px;
  border-radius: 11px;
  background: #f0f3f1;
  border: 1px solid #d9e2de;
  align-self: flex-start;
  flex-wrap: wrap;
}
.impTab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: #4f5f5a;
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.impTab.on {
  background: #fff;
  color: #0f5d46;
  box-shadow: 0 1px 2px rgba(16, 41, 33, 0.08);
}
.impPane {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.impPaneBar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.impHint {
  font-size: 12px;
  color: var(--grey);
}
.impDrop {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  padding: 18px 14px;
  border: 1.5px dashed #b9cec6;
  border-radius: 12px;
  background: #f8fbf9;
  color: #0f5d46;
  font: inherit;
  font-size: 13.5px;
  font-weight: 620;
  cursor: pointer;
  transition: border-color 0.16s ease, background 0.16s ease;
}
.impDrop:hover {
  border-color: #0f5d46;
  background: #f0f6f3;
}
.impDrop small {
  font-size: 11.5px;
  font-weight: 400;
  color: var(--grey);
}
.impFileOk {
  margin: 0;
  font-size: 12px;
  color: #0f5d46;
}
.impOpt {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
}
.impOpt b {
  font-weight: 650;
  color: var(--ink);
}
.impOpt span {
  font-size: 12px;
  color: var(--grey);
  font-variant-numeric: tabular-nums;
}
.impOpt em {
  font-style: normal;
  font-size: 12px;
  color: var(--blue);
}
.impQueue {
  padding: 10px 12px;
  border-radius: 12px;
  background: #f6f8f7;
  border: 1px solid #d7e2dd;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.impQueueHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: #3a5049;
}
.impQueueHead b {
  color: #0f5d46;
  font-variant-numeric: tabular-nums;
}
.impChips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.impChip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border-radius: 99px;
  background: #ffffff;
  border: 1px solid #c9dad4;
  font-size: 12px;
  color: #1f332d;
  font-variant-numeric: tabular-nums;
}
.impChip.more {
  color: var(--grey);
  background: transparent;
  border-style: dashed;
}
.impChipX {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 14px;
  height: 14px;
  padding: 0;
  border: 0;
  background: transparent;
  color: #71817b;
  cursor: pointer;
}
.impChipX:hover {
  color: #b0312d;
}
.impWarn {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  padding: 7px 10px;
  border-radius: 9px;
  background: #fff6e8;
  border: 1px solid #edd0a0;
  font-size: 12px;
  color: #8f4807;
}
.impRaise {
  margin-left: auto;
  font-weight: 650;
}
.impSubmitBar {
  display: flex;
  justify-content: flex-end;
}
.impReport {
  padding: 11px 13px;
  border-radius: 12px;
  background: #f4f7f5;
  border: 1px solid #c8ddd5;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.impRepHead {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 650;
  color: #0f5d46;
}
.impRepStats {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.repTag {
  padding: 2px 8px;
  border-radius: 99px;
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.repTag.ok { background: #e3f3ed; color: #0f5d46; }
.repTag.mute { background: #ebeeec; color: #4e5d58; }
.repTag.warn { background: #fff1dc; color: #92400e; }
.repTag.bad { background: #fdeaea; color: #b0312d; }
.impRepNotes {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.55;
  color: #4f5e59;
}
</style>
