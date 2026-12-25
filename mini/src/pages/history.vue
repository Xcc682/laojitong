<script setup>
import { computed, ref } from 'vue'
import { onLoad, onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {
  request,
  refresh,
  cover,
  fmt,
  go,
  termLabel,
  finishPullRefresh,
  status as recStatusLabel,
} from '../service'

const tabs = [
  { key: 'all', label: '全部' },
  { key: 'todo', label: '待处理' },
  { key: 'pending', label: '待审核' },
  { key: 'enrolled', label: '已报名' },
  { key: 'done', label: '已结束' },
]

const tab = ref(0)
const termId = ref('')
const termSheet = ref(false)
const loading = ref(true)
const err = ref('')
const items = ref([])
const terms = ref([])
const totalApproved = ref(0)
const approvedCount = ref(0)

const termOptions = computed(() => [
  { value: '', label: '全部学期', hint: '汇总历年所有参与记录' },
  ...terms.value.map((t) => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
])

const activeTermLabel = computed(() => {
  if (!termId.value) return '全部学期'
  const hit = terms.value.find((t) => t.id === termId.value)
  return hit ? termLabel(hit) : '全部学期'
})

function classify(it) {
  const rs = it.record_status
  const es = it.enrollment_state
  const as = it.activity_status
  if (rs === 'approved') {
    return {
      cat: 'done',
      pill: '+' + (it.minutes || 0) + ' 分钟',
      sub: '已认定',
      tone: 'pine',
      stage: '已认定',
    }
  }
  if (rs === 'returned' || rs === 'exception') {
    const miss = !it.in_at ? '缺签到' : !it.out_at ? '缺签退' : rs === 'returned' ? '待补充' : '异常'
    return {
      cat: 'todo',
      pill: miss,
      sub: '去核对 ›',
      tone: !it.in_at ? 'red' : 'amber',
      stage: '待处理',
    }
  }
  if (rs === 'submitted' || rs === 'verified' || rs === 'ready') {
    return {
      cat: 'pending',
      pill: recStatusLabel[rs] || '审核中',
      sub: '查看进度 ›',
      tone: 'amber',
      stage: '审核中',
    }
  }
  if (rs === 'rejected') {
    return {
      cat: 'done',
      pill: '未认定',
      sub: '查看详情 ›',
      tone: 'gray',
      stage: '已结束',
    }
  }
  if (rs === 'active' || es === 'active') {
    if (as === 'in') {
      return {
        cat: 'enrolled',
        pill: it.in_at ? '已签到' : '去签到',
        sub: it.in_at ? '进行中' : '现场打卡 ›',
        tone: 'pine',
        stage: '签到中',
      }
    }
    if (as === 'out') {
      return {
        cat: 'enrolled',
        pill: it.out_at ? '已签退' : '去签退',
        sub: it.out_at ? '待核实' : '现场打卡 ›',
        tone: 'pine',
        stage: '签退中',
      }
    }
    return {
      cat: 'enrolled',
      pill: '已报名',
      sub: as === 'published' ? '待开始' : '查看详情 ›',
      tone: 'pine',
      stage: as === 'closed' ? '已结束' : '待开展',
    }
  }
  if (es === 'pending') {
    return {
      cat: 'pending',
      pill: '审核中',
      sub: '待带队审核',
      tone: 'amber',
      stage: '申请中',
    }
  }
  if (es === 'rejected') {
    return {
      cat: 'done',
      pill: '未通过',
      sub: '报名申请',
      tone: 'red',
      stage: '已结束',
    }
  }
  if (es === 'expired') {
    return {
      cat: 'done',
      pill: '已失效',
      sub: '开场未通过',
      tone: 'gray',
      stage: '已结束',
    }
  }
  if (es === 'cancelled' || as === 'cancelled') {
    return {
      cat: 'done',
      pill: '已撤销',
      sub: '活动取消',
      tone: 'gray',
      stage: '已撤销',
    }
  }
  return {
    cat: 'done',
    pill: it.enrollment_action === 'cancel' ? '已取消' : '已撤回',
    sub: '查看活动',
    tone: 'gray',
    stage: '已结束',
  }
}

const enriched = computed(() =>
  items.value.map((it) => {
    const meta = classify(it)
    return { ...it, _meta: meta }
  }),
)

const filtered = computed(() => {
  const key = tabs[tab.value]?.key || 'all'
  if (key === 'all') return enriched.value
  if (key === 'approved') return enriched.value.filter((x) => x.record_status === 'approved')
  return enriched.value.filter((x) => x._meta.cat === key)
})

const shortTermTag = (name) =>
  termLabel({ name })
    .replace(/(\d{4})-(\d{4})\s*学年/, (_, a, b) => a.slice(2) + '-' + b.slice(2) + ' ')
    .trim()

const tabCount = (key) => {
  if (key === 'all') return enriched.value.length
  return enriched.value.filter((x) => x._meta.cat === key).length
}

const checkinLine = (it) => {
  if (it.in_at && it.out_at) return `签到 ${fmt(it.in_at, 'MM-DD HH:mm')} · 已签退`
  if (it.in_at) return `签到 ${fmt(it.in_at, 'MM-DD HH:mm')} · 未签退`
  if (it.record_status === 'exception' || it.record_status === 'returned') return '签到：未采集记录'
  if (it.enrollment_state === 'pending') return '报名：等待带队人审核'
  if (it.enrollment_state === 'active') return '签到：待现场打卡'
  return `地点：${it.campus || '紫霄中区'}`
}

async function load() {
  loading.value = !items.value.length
  err.value = ''
  try {
    const q = termId.value ? '?term_id=' + encodeURIComponent(termId.value) : ''
    const res = await request('/my-history' + q)
    items.value = Array.isArray(res.items) ? res.items : []
    terms.value = Array.isArray(res.terms) ? res.terms : []
    totalApproved.value = Number(res.total_approved_minutes || 0)
    approvedCount.value = Number(res.approved_count || 0)
  } catch (e) {
    err.value = e.message || '加载失败，请重试'
  } finally {
    loading.value = false
  }
}

function selectTermFilter(val) {
  termId.value = String(val || '')
  load()
}

function openItem(it) {
  if (it.record_id && it.record_status !== 'active') {
    go('record', it.record_id)
  } else {
    go('detail', it.activity_id)
  }
}

onLoad((p) => {
  const mode = String(p?.id || '')
  if (mode === 'todo') tab.value = 1
  else if (mode === 'pending') tab.value = 2
  else if (mode === 'enrolled') tab.value = 3
  else if (mode === 'approved' || mode === 'done') tab.value = 4
  else tab.value = 0
})

onShow(async () => {
  await load()
  refresh()
})

onPullDownRefresh(() => finishPullRefresh(load))
</script>
<template>
  <view class="wrap histPage">
    <view class="histTop">
      <view class="histSummary">
        <text class="histTitle">参加历史</text>
        <text class="histCount num">{{ items.length }} 项 · 已认 {{ approvedCount }} 场</text>
      </view>
      <view class="termPill" role="button" tabindex="0" @tap="termSheet = true">
        <UniIcons type="calendar" size="13" color="#0f5d46" />
        <text>{{ activeTermLabel }}</text>
        <UniIcons type="down" size="11" color="#6b7280" />
      </view>
    </view>

    <view class="histTabs" role="tablist">
      <view class="histTrack" aria-hidden="true">
        <view class="histLens" :style="{ transform: 'translateX(' + tab * 100 + '%)' }"></view>
      </view>
      <view
        v-for="(t, i) in tabs"
        :key="t.key"
        class="histTab"
        :class="{ on: tab === i }"
        role="tab"
        :aria-selected="tab === i"
        tabindex="0"
        @tap="tab = i"
      >
        <text>{{ t.label }}</text>
        <text v-if="i > 0 && tabCount(t.key) > 0" class="histTabNum num">{{ tabCount(t.key) }}</text>
      </view>
    </view>

    <view v-if="err" class="alert" role="button" tabindex="0" @tap="load">{{ err }} · 重试</view>
    <view v-if="loading" class="histLoader"><Sprout /></view>

    <view v-else-if="filtered.length" class="histList fade-up">
      <view
        v-for="(it, idx) in filtered"
        :key="it.enrollment_id"
        class="card histCard"
        :class="{ todo: it._meta.cat === 'todo' }"
        :style="idx < 6 ? { animationDelay: idx * 28 + 'ms' } : null"
        role="button"
        tabindex="0"
        hover-class="tapHighlight"
        :hover-start-time="0"
        @tap="openItem(it)"
      >
        <view class="histCardHead">
          <text class="histWhen num">{{ fmt(it.start_at, 'YYYY-MM-DD HH:mm') }}</text>
          <view class="histHeadRight">
            <text v-if="!termId" class="histTermTag">{{ shortTermTag(it.term_name) }}</text>
            <text class="histStage">{{ it._meta.stage }}</text>
          </view>
        </view>
        <view class="histCardBody">
          <image class="histCover" :src="cover(it)" mode="aspectFill" />
          <view class="histInfo">
            <text class="histName">{{ it.title }}</text>
            <text class="histLine">发起：{{ it.owner_name || '学院组织' }}</text>
            <text class="histLine">片区：{{ it.campus || '紫霄中区' }} · {{ it.place }}</text>
            <text class="histLine num">{{ checkinLine(it) }}</text>
          </view>
          <view class="histActionCol">
            <view class="histBadge" :class="'ht-' + it._meta.tone">
              <text class="num">{{ it._meta.pill }}</text>
            </view>
            <text class="histSub">{{ it._meta.sub }}</text>
          </view>
        </view>
      </view>
    </view>

    <view v-else class="empty histEmpty">
      <view class="em-icon"><SvgIcon name="calendar" size="24" color="#6b7280" /></view>
      <text class="em-title">暂无相关记录</text>
      <text class="histEmptySub">换个分类或学期看看</text>
    </view>

    <OptionSheet
      :open="termSheet"
      title="筛选学期"
      subtitle="查看当前或往期归档的活动记录"
      :options="termOptions"
      :value="termId"
      @select="selectTermFilter"
      @close="termSheet = false"
    />
  </view>
</template>
<style>
.histPage {
  padding-top: 10px;
  padding-bottom: calc(28px + env(safe-area-inset-bottom));
}
.histTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}
.histSummary {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.histTitle {
  font-size: 20px;
  font-weight: 760;
  color: #102921;
  letter-spacing: -0.3px;
}
.histCount {
  font-size: 12px;
  color: var(--muted);
}
.termPill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 34px;
  padding: 0 11px;
  border-radius: 999px;
  background: #ffffff;
  border: 1px solid #e2e2da;
  font-size: 12.5px;
  font-weight: 620;
  color: #1f2937;
  box-shadow: 0 1px 4px rgba(16, 41, 33, 0.04);
}
.termPill:active {
  opacity: 0.76;
}
.histTabs {
  position: relative;
  display: flex;
  padding: 3px;
  border-radius: 12px;
  background: #ebeae4;
  margin-bottom: 12px;
}
.histTrack {
  position: absolute;
  left: 3px;
  right: 3px;
  top: 3px;
  bottom: 3px;
  pointer-events: none;
}
.histLens {
  width: 20%;
  height: 100%;
  border-radius: 9px;
  background: #ffffff;
  box-shadow: 0 1px 4px rgba(16, 41, 33, 0.09);
  transition: transform 260ms cubic-bezier(0.28, 1.12, 0.36, 1);
}
.histTab {
  position: relative;
  flex: 1;
  min-width: 0;
  height: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 2px;
  font-size: 12.5px;
  color: #4b5563;
  font-weight: 520;
}
.histTab.on {
  color: #102921;
  font-weight: 680;
}
.histTabNum {
  font-size: 10.5px;
  color: #b86650;
  font-weight: 700;
}
.histLoader {
  padding: 64px 0;
  display: flex;
  justify-content: center;
}
.histCard {
  padding: 12px 14px 14px;
  margin-bottom: 10px;
  border-radius: 16px;
}
.card.histCard + .card.histCard {
  margin-top: 0;
}
.histCard.todo {
  background: #fffdf7;
  border-color: #f0dfbf;
}
.histCardHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-bottom: 10px;
  margin-bottom: 10px;
  border-bottom: 1px solid #f0efe9;
}
.histWhen {
  font-size: 12px;
  color: #6b7280;
  font-weight: 540;
}
.histHeadRight {
  display: flex;
  align-items: center;
  gap: 6px;
}
.histTermTag {
  font-size: 10px;
  color: #5b6962;
  background: #f1f0ea;
  padding: 2px 7px;
  border-radius: 99px;
  white-space: nowrap;
  flex-shrink: 0;
}
.histStage {
  font-size: 11.5px;
  color: #6b7280;
  font-weight: 600;
}
.histCardBody {
  display: flex;
  align-items: center;
  gap: 12px;
}
.histCover {
  width: 66px;
  height: 66px;
  border-radius: 12px;
  flex-shrink: 0;
  background: #eff0ec;
  border: 1px solid #ecebe5;
}
.histInfo {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.histName {
  font-size: 15px;
  font-weight: 700;
  color: #102921;
  line-height: 1.32;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
.histLine {
  font-size: 11.5px;
  color: #6b7280;
  line-height: 1.35;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.histActionCol {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 5px;
  flex-shrink: 0;
}
.histBadge {
  padding: 5px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 700;
  line-height: 1.1;
  white-space: nowrap;
}
.ht-pine {
  background: #edf5f1;
  color: #0f5d46;
  border: 1px solid rgba(15, 93, 70, 0.14);
}
.ht-amber {
  background: #fef5e7;
  color: #92400e;
  border: 1px solid #f2dec0;
}
.ht-red {
  background: #fdeeee;
  color: #991b1b;
  border: 1px solid #f3d0d0;
}
.ht-gray {
  background: #f2f2ee;
  color: #6b7280;
}
.histSub {
  font-size: 11px;
  color: #6b7280;
  white-space: nowrap;
}
.histEmpty {
  padding: 56px 16px;
}
.histEmptySub {
  font-size: 12.5px;
  color: var(--muted);
}
@media (prefers-reduced-motion: reduce) {
  .histLens { transition: none; }
}
</style>
