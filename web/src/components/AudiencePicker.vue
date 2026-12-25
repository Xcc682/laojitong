<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { api } from '../store'
import { Users, Building2, GraduationCap, School } from 'lucide-vue-next'

const props = defineProps({
  scope: { type: String, default: 'all' },
  targets: { type: Array, default: () => [] },
  error: { type: String, default: '' },
})
const emit = defineEmits(['update:scope', 'update:targets', 'change'])

const SCOPES = [
  { key: 'all', label: '全校', icon: School },
  { key: 'college', label: '按学院', icon: Building2 },
  { key: 'major', label: '按专业', icon: GraduationCap },
  { key: 'class', label: '按班级', icon: Users },
]

const loading = ref(false)
const loadErr = ref('')
const colleges = ref([])

const keyOfTarget = (sc, t) => {
  if (!t) return ''
  if (sc === 'college') return String(t.college_id || '').trim()
  if (sc === 'major') return `${String(t.college_id || '').trim()}::${String(t.major || '').trim()}`
  if (sc === 'class') return String(t.class_id || '').trim()
  return ''
}

const pickedByScope = reactive({
  college: [],
  major: [],
  class: [],
})

function syncFromProps() {
  const sc = props.scope || 'all'
  if (sc === 'all') return
  const keys = (props.targets || []).map((t) => keyOfTarget(sc, t)).filter(Boolean)
  pickedByScope[sc] = [...new Set(keys)]
}
syncFromProps()

watch(
  () => [props.scope, JSON.stringify(props.targets || [])],
  () => syncFromProps(),
)

async function loadOptions() {
  loading.value = true
  loadErr.value = ''
  try {
    const res = await api('/audience/options')
    colleges.value = Array.isArray(res?.colleges) ? res.colleges : []
  } catch (e) {
    loadErr.value = e?.message || '加载院系选项失败'
  } finally {
    loading.value = false
  }
}
onMounted(loadOptions)

const collegeOpts = computed(() =>
  colleges.value.map((c) => ({
    key: c.id,
    label: c.name,
    count: Number(c.student_count) || 0,
    target: { college_id: c.id, label: c.name },
  })),
)

const majorOpts = computed(() => {
  const out = []
  for (const c of colleges.value) {
    for (const m of c.majors || []) {
      out.push({
        key: `${c.id}::${m.major}`,
        label: m.major,
        group: c.name,
        count: Number(m.student_count) || 0,
        target: { college_id: c.id, major: m.major, label: m.major },
      })
    }
  }
  return out
})

const classOpts = computed(() => {
  const out = []
  for (const c of colleges.value) {
    for (const m of c.majors || []) {
      for (const cls of m.classes || []) {
        out.push({
          key: cls.id,
          label: cls.name,
          group: `${c.name} · ${m.major}`,
          count: Number(cls.student_count) || 0,
          target: { college_id: c.id, major: m.major, class_id: cls.id, label: cls.name },
        })
      }
    }
  }
  return out
})

const currentOptsMap = computed(() => {
  const sc = props.scope || 'all'
  const list = sc === 'college' ? collegeOpts.value : sc === 'major' ? majorOpts.value : classOpts.value
  const map = new Map()
  for (const item of list) map.set(item.key, item)
  return map
})

const groupedMajors = computed(() => {
  const groups = new Map()
  for (const item of majorOpts.value) {
    if (!groups.has(item.group)) groups.set(item.group, [])
    groups.get(item.group).push(item)
  }
  return [...groups.entries()].map(([label, options]) => ({ label, options }))
})

const groupedClasses = computed(() => {
  const groups = new Map()
  for (const item of classOpts.value) {
    if (!groups.has(item.group)) groups.set(item.group, [])
    groups.get(item.group).push(item)
  }
  return [...groups.entries()].map(([label, options]) => ({ label, options }))
})

const totalStudents = computed(() =>
  colleges.value.reduce((s, c) => s + (Number(c.student_count) || 0), 0),
)

const matchedCount = computed(() => {
  const sc = props.scope || 'all'
  if (sc === 'all') return totalStudents.value
  const keys = pickedByScope[sc] || []
  const map = currentOptsMap.value
  return keys.reduce((sum, k) => sum + (Number(map.get(k)?.count) || 0), 0)
})

function buildTargets(sc, keys) {
  if (sc === 'all') return []
  const map = currentOptsMap.value
  const existing = new Map((props.targets || []).map((t) => [keyOfTarget(sc, t), t]))
  return keys
    .map((k) => map.get(k)?.target || existing.get(k))
    .filter(Boolean)
}

function selectScope(sc) {
  if (sc === props.scope) return
  emit('update:scope', sc)
  const nextTargets = buildTargets(sc, pickedByScope[sc] || [])
  emit('update:targets', nextTargets)
  emit('change', { scope: sc, targets: nextTargets })
}

function onPick(keys) {
  const sc = props.scope || 'all'
  const clean = [...new Set((Array.isArray(keys) ? keys : []).map((x) => String(x || '').trim()).filter(Boolean))]
  pickedByScope[sc] = clean
  const nextTargets = buildTargets(sc, clean)
  emit('update:targets', nextTargets)
  emit('change', { scope: sc, targets: nextTargets })
}

const activePlaceholder = computed(() => {
  const sc = props.scope || 'all'
  if (sc === 'college') return '搜索并勾选学院（可多选）'
  if (sc === 'major') return '搜索并勾选专业（可多选）'
  return '搜索并勾选班级（可多选）'
})
</script>

<template>
  <div class="audPicker">
    <div class="audSeg" role="radiogroup" aria-label="发布对象范围">
      <button
        v-for="s in SCOPES"
        :key="s.key"
        type="button"
        class="audSegBtn"
        :class="{ on: scope === s.key }"
        role="radio"
        :aria-checked="scope === s.key"
        @click="selectScope(s.key)"
      >
        <component :is="s.icon" :size="14" aria-hidden="true" />
        <span>{{ s.label }}</span>
      </button>
    </div>

    <div v-if="scope === 'all'" class="audSummary">
      <span class="audDot ok" />
      <span>全校学生均可看到并申请报名</span>
      <span v-if="totalStudents" class="audCnt">共 {{ totalStudents }} 人</span>
    </div>

    <div v-else class="audSelectWrap">
      <el-select
        :model-value="pickedByScope[scope]"
        @update:model-value="onPick"
        multiple
        filterable
        collapse-tags
        collapse-tags-tooltip
        :max-collapse-tags="3"
        :loading="loading"
        :placeholder="activePlaceholder"
        no-match-text="未找到匹配选项"
        style="width: 100%"
      >
        <template v-if="scope === 'college'">
          <el-option
            v-for="o in collegeOpts"
            :key="o.key"
            :value="o.key"
            :label="o.label"
          >
            <div class="audOpt">
              <span class="audOptName">{{ o.label }}</span>
              <span class="audOptCnt">{{ o.count }} 人</span>
            </div>
          </el-option>
        </template>
        <template v-else-if="scope === 'major'">
          <el-option-group v-for="g in groupedMajors" :key="g.label" :label="g.label">
            <el-option
              v-for="o in g.options"
              :key="o.key"
              :value="o.key"
              :label="o.label"
            >
              <div class="audOpt">
                <span class="audOptName">{{ o.label }}</span>
                <span class="audOptCnt">{{ o.count }} 人</span>
              </div>
            </el-option>
          </el-option-group>
        </template>
        <template v-else>
          <el-option-group v-for="g in groupedClasses" :key="g.label" :label="g.label">
            <el-option
              v-for="o in g.options"
              :key="o.key"
              :value="o.key"
              :label="o.label"
            >
              <div class="audOpt">
                <span class="audOptName">{{ o.label }}</span>
                <span class="audOptCnt">{{ o.count }} 人</span>
              </div>
            </el-option>
          </el-option-group>
        </template>
      </el-select>

      <div class="audFoot">
        <span v-if="loadErr" class="audErr">
          {{ loadErr }}
          <button type="button" class="link" @click="loadOptions">重试</button>
        </span>
        <span v-else-if="error" class="audErr" role="alert">{{ error }}</span>
        <span v-else-if="(pickedByScope[scope] || []).length" class="audHit">
          已选 {{ pickedByScope[scope].length }} 项 · 约覆盖 <b>{{ matchedCount }}</b> 名学生
        </span>
        <span v-else class="audHint">最小粒度为班级；未选中的学生不会看到本场活动</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.audPicker {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}
.audSeg {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 4px;
  padding: 4px;
  border-radius: 12px;
  background: #f0f3f1;
  border: 1px solid #d9e2de;
}
.audSegBtn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 34px;
  padding: 0 8px;
  border: 0;
  border-radius: 9px;
  background: transparent;
  color: #4f5f5a;
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: background 0.16s ease, color 0.16s ease, box-shadow 0.16s ease;
}
.audSegBtn:hover {
  color: #162e28;
}
.audSegBtn.on {
  background: #ffffff;
  color: #0f5d46;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.1), 0 0 0 1px rgba(15, 93, 70, 0.08);
}
.audSummary {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: 10px;
  background: #f4f7f5;
  border: 1px solid #d5e2dd;
  font-size: 12.5px;
  color: #355047;
}
.audDot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: #0f5d46;
}
.audCnt {
  margin-left: auto;
  font-weight: 650;
  color: #0f5d46;
  font-variant-numeric: tabular-nums;
}
.audSelectWrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.audOpt {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}
.audOptName {
  font-weight: 550;
  color: var(--ink);
  overflow: hidden;
  text-overflow: ellipsis;
}
.audOptCnt {
  flex: none;
  font-size: 12px;
  color: var(--grey);
  font-variant-numeric: tabular-nums;
}
.audFoot {
  display: flex;
  align-items: center;
  min-height: 18px;
  font-size: 12px;
  line-height: 1.45;
}
.audHint {
  color: var(--grey);
}
.audHit {
  color: #2f5b4d;
}
.audHit b {
  color: #0f5d46;
  font-variant-numeric: tabular-nums;
}
.audErr {
  color: #b0312d;
}
@media (max-width: 440px) {
  .audSeg {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
