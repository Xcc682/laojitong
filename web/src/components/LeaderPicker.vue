<script setup>
// 带队人选择（新建/编辑活动与活动名单调整共用）：
// 管理员候选来自 data.students 授权管理名册（state 含 account），按姓名/账号/班级检索，
// 选项与标签同时展示姓名、账号、班级以区分同名；提交值为账号数组（leader_accounts）。
// 旧 host 名册仅含本人活动参与者且无 account，保持原行为：可输入账号回车添加。
import { computed, ref } from 'vue'
import { admin, data } from '../store'

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  leaders: { type: Array, default: () => [] },
  placeholder: { type: String, default: '' },
  ariaLabel: { type: String, default: '选择带队人' },
})
const emit = defineEmits(['update:modelValue', 'change'])
const selectRef = ref(null)

const options = computed(() => {
  const map = new Map()
  for (const s of data.students || []) {
    const account = String(s?.account || '').trim()
    if (!account) continue
    map.set(account, {
      value: account,
      studentNo: s.student_no || '',
      name: String(s.name || '').trim(),
      account,
      class_name: String(s.class_name || '').trim(),
    })
  }
  for (const l of props.leaders || []) {
    const account = String(l?.account || '').trim()
    if (!account || map.has(account)) continue
    map.set(account, {
      value: account,
      name: String(l.name || '').trim(),
      account,
      class_name: String(l.class_name || '').trim(),
    })
  }
  for (const raw of props.modelValue || []) {
    const account = String(raw || '').trim()
    if (!account || map.has(account)) continue
    map.set(account, { value: account, name: '', account, class_name: '' })
  }
  return [...map.values()]
})

function labelOf(o) {
  if (!o) return ''
  return o.name ? `${o.name} · ${o.studentNo && o.studentNo !== o.account ? o.studentNo + ' · ' : ''}${o.account}${o.class_name ? ' · ' + o.class_name : ''}` : o.account
}
const optionLabel = (o) => labelOf(o)

function onChange(values) {
  const next = []
  for (const raw of Array.isArray(values) ? values : []) {
    const v = String(raw ?? '').trim()
    if (v && !next.includes(v)) next.push(v)
  }
  emit('update:modelValue', next)
  emit('change', next)
}
function focus() {
  selectRef.value?.focus?.()
}
defineExpose({ focus, options })
</script>

<template>
  <el-select
    ref="selectRef"
    class="leaderPicker"
    :model-value="modelValue"
    @update:model-value="onChange"
    multiple
    filterable
    :reserve-keyword="false"
    :allow-create="!admin"
    :default-first-option="!admin"
    :placeholder="placeholder || (admin ? '搜索姓名、学号、账号或班级' : '输入学生账号后回车，可多选')"
    no-match-text="未找到学生"
    :aria-label="ariaLabel"
  >
    <el-option v-for="o in options" :key="o.value" :value="o.value" :label="optionLabel(o)">
      <span class="leaderOpt">
        <b>{{ o.name || o.account }}</b>
        <span v-if="o.name" class="leaderOptAcc">{{ o.studentNo || o.account }}</span>
        <span v-if="o.class_name" class="leaderOptCls">{{ o.class_name }}</span>
      </span>
    </el-option>
  </el-select>
</template>

<style scoped>
.leaderOpt {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  max-width: 100%;
}
.leaderOpt b {
  font-weight: 650;
  color: var(--ink);
}
.leaderOptAcc {
  font-size: 12px;
  color: var(--grey);
  font-variant-numeric: tabular-nums;
}
.leaderOptCls {
  font-size: 12px;
  color: var(--blue);
  white-space: nowrap;
}
.leaderPicker {
  width: 100%;
}
</style>
