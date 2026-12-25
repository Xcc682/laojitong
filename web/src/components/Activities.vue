<script setup>
import { computed, ref, watch } from 'vue'
import { Clock3, MapPin, ArrowRight, ChevronLeft, ChevronRight, Search, Check, BookOpen, Leaf, Sparkles, FolderArchive, Bike, Utensils, Users, Compass, CalendarDays } from 'lucide-vue-next'
import { data, now, page, status, time, fmt, signupText, pending, activity, title, canAudit } from '../store'
const catRules = [
  [/图书|借阅|书架|阅览/, BookOpen, 'cat-amber'],
  [/花圃|养护|绿化|植树|园艺/, Leaf, 'cat-pine'],
  [/档案|整理|资料|室/, FolderArchive, 'cat-slate'],
  [/单车|停车|车棚|自行车/, Bike, 'cat-sky'],
  [/食堂|餐|厨|膳食/, Utensils, 'cat-rose'],
  [/社区|清扫|清洁|环境|卫生|楼/, Sparkles, 'cat-sage'],
  [/引导|秩序|文明|迎新|接待|志愿/, Users, 'cat-indigo'],
  [/操场|跑道|运动|体育/, Compass, 'cat-pine'],
]
function catOf(a) {
  const t = title(a) + ' ' + (a?.place || '')
  for (const [re, icon, tone] of catRules) if (re.test(t)) return { icon, tone }
  return { icon: CalendarDays, tone: 'cat-pine' }
}
const kpis = computed(() => {
  const liveCount = all.value.filter(live).length
  const openCount = all.value.filter((a) => status(a) === '报名中').length
  const verifyCount = data.records.filter((r) => ['submitted', 'exception'].includes(r.status)).length
  const auditCount = data.records.filter((r) => ['verified', 'ready'].includes(r.status)).length
  return [
    { label: '进行中', value: liveCount, sub: '现场签到/签退', tone: 'pine', click: () => { tab.value = '进行中' } },
    { label: '报名中', value: openCount, sub: '可开放申请', tone: 'sage', click: () => { tab.value = '报名中' } },
    { label: '待核实', value: verifyCount, sub: '异常与申请', tone: verifyCount ? 'amber' : 'neutral', click: () => emit('go', 'reviews') },
    { label: '待认定', value: auditCount, sub: canAudit.value ? '待学院审核' : '已核实', tone: auditCount ? 'gold' : 'neutral', click: () => emit('go', canAudit.value ? 'audit' : 'reviews') },
  ]
})
const emit = defineEmits(['open', 'go', 'edit', 'review'])
const home = computed(() => page.value === 'home'),
  month = ref(now.value.startOf('month')),
  date = ref(now.value.format('YYYY-MM-DD')),
  search = ref(''),
  tab = ref('全部'),
  pg = ref(1)
const all = computed(() =>
  [...data.activities].sort((a, b) => String(a.start_at).localeCompare(String(b.start_at))),
)
const live = (a) => ['in', 'out'].includes(a.status)
const current = computed(
  () =>
    all.value.find(live) || all.value.find((a) => a.status === 'published' && now.value.isBefore(a.end_at)),
)
const order = { in: 0, out: 0, published: 1, draft: 2, closed: 3, cancelled: 4 }
const list = computed(() =>
  all.value
    .filter((a) => page.value !== 'roster' || live(a) || a.status === 'published')
    .filter((a) => [a.place, a.title, a.campus].join(' ').includes(search.value.trim()))
    .filter(
      (a) =>
        tab.value === '全部' ||
        (tab.value === '进行中'
          ? live(a)
          : tab.value === '已结束'
            ? a.status === 'closed'
            : status(a) === tab.value),
    )
    .sort(
      (a, b) =>
        order[a.status] - order[b.status] ||
        (a.status === 'closed' ? String(b.start_at).localeCompare(String(a.start_at)) : 0),
    ),
)
const size = computed(() => (home.value ? 6 : 10))
const days = computed(() => {
  const first = month.value.subtract((month.value.day() + 6) % 7, 'day')
  return Array.from(
    { length: Math.ceil((month.value.daysInMonth() + ((month.value.day() + 6) % 7)) / 7) * 7 },
    (_, i) => first.add(i, 'day'),
  )
})
const at = (d) =>
  all.value.filter((a) => !['draft', 'cancelled'].includes(a.status) && fmt(a.start_at, 'YYYY-MM-DD') === d)
function choose(d) {
  date.value = d.format('YYYY-MM-DD')
  month.value = d.startOf('month')
}
watch([tab, search], () => (pg.value = 1))
watch(list, (v) => (pg.value = Math.min(pg.value, Math.max(1, Math.ceil(v.length / size.value)))))
</script>
<template>
  <div :class="{ dashboard: home }">
    <div class="maincol">
      <section v-if="home" class="cover">
        <div class="coverBody" v-if="current">
          <div class="live"><i />{{ live(current) ? '正在进行 · ' + status(current) : '即将开始' }}</div>
          <h2>{{ title(current) }}</h2>
          <div class="coverMeta">
            <span><Clock3 />{{ time(current) }}</span
            ><span><MapPin />{{ current.place }}</span>
          </div>
          <button class="action" @click="emit('open', current.id)">
            {{ live(current) ? '进入现场' : '查看活动' }}<ArrowRight />
          </button>
        </div>
        <div class="coverBody" v-else>
          <h2>暂无进行中的活动</h2>
          <button class="action" @click="emit('edit', {})">新建活动 <ArrowRight /></button>
        </div>
      </section>
      <section v-if="home" class="kpiStrip" aria-label="关键运行概览">
        <button v-for="k in kpis" :key="k.label" class="kpiCard" :class="k.tone" @click="k.click">
          <span class="kpiLabel">{{ k.label }}</span>
          <strong class="kpiVal">{{ k.value }}</strong>
          <small class="kpiSub">{{ k.sub }}</small>
        </button>
      </section>
      <section class="paper activityList">
        <div class="blockHeading">
          <h2>
            {{ home ? '活动一览' : page === 'roster' ? '可开场与进行中' : '全部活动'
            }}<small>{{ list.length }}</small>
          </h2>
          <el-input
            v-model="search"
            placeholder="搜索活动或地点"
            :prefix-icon="Search"
            clearable
            style="width: 190px"
            aria-label="搜索活动或地点"
          />
        </div>
        <div class="tabs" v-if="page !== 'roster'">
          <button
            v-for="t in home
              ? ['全部', '报名中', '进行中', '已结束']
              : ['全部', '未开放', '报名中', '已满员', '已截止', '进行中', '已结束', '草稿', '已撤销']"
            :class="{ on: tab === t }" :aria-pressed="tab === t"
            @click="tab = t"
            :key="t"
          >
            {{ t }}
          </button>
        </div>
        <div class="scroll">
          <table class="activityTable">
            <thead>
              <tr>
                <th>活动名称</th>
                <th>活动时间</th>
                <th>报名人数</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="a in list.slice((pg - 1) * size, pg * size)"
                :key="a.id"
                @click="emit('open', a.id)"
              >
                <td>
                  <div class="rowName">
                    <b class="pic catTile" :class="catOf(a).tone"><component :is="catOf(a).icon" /></b>
                    <div>
                      <strong>{{ title(a) || '未命名活动' }}</strong
                      ><small
                        >{{ a.place || '—' }}
                        <template v-if="a.leader_name">· 带队 {{ a.leader_name }}</template>
                        <template v-else>· 待指派</template></small
                      >
                    </div>
                  </div>
                </td>
                <td>
                  {{ fmt(a.start_at, 'M月D日')
                  }}<small>{{ fmt(a.start_at, 'HH:mm') }} – {{ fmt(a.end_at, 'HH:mm') }}</small>
                  <em class="signupMini">报名 {{ signupText(a, 'M月D日 HH:mm') }}</em>
                </td>
                <td>
                  <strong>{{ a.count }}</strong
                  ><span class="muted"> / {{ a.capacity }}</span>
                  <div class="bar">
                    <i :style="{ width: Math.min(100, (100 * a.count) / a.capacity) + '%' }"></i>
                  </div>
                  <em v-if="a.pending_count" class="pendingMini">待审核 {{ a.pending_count }} 人</em>
                </td>
                <td>
                  <span class="pill" :class="a.status">{{ status(a) }}</span>
                </td>
                <td>
                  <button class="link" @click.stop="emit('open', a.id)">
                    {{ live(a) ? '现场' : '查看' }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <el-empty v-if="!list.length" description="暂无匹配活动" :image-size="70" />
        <div class="paging" v-if="list.length > size">
          <el-pagination
            size="small"
            layout="prev,pager,next"
            :page-size="size"
            v-model:current-page="pg"
            :total="list.length"
          />
        </div>
      </section>
    </div>
    <div class="rightcol" v-if="home">
      <section class="paper calendar">
        <div class="line">
          <h2>活动日历</h2>
          <button class="quiet" @click="choose(now)">今天</button>
        </div>
        <div class="line month">
          <strong>{{ month.format('YYYY年M月') }}</strong>
          <div>
            <button aria-label="上月" @click="choose(month.subtract(1, 'month'))"><ChevronLeft /></button
            ><button aria-label="下月" @click="choose(month.add(1, 'month'))"><ChevronRight /></button>
          </div>
        </div>
        <div class="dates">
          <span v-for="c in '一二三四五六日'" :key="c">{{ c }}</span>
          <button
            v-for="d in days"
            :key="d.toString()"
            :aria-label="d.format('M月D日')"
            :class="{
              dim: d.month() !== month.month(),
              marked: at(d.format('YYYY-MM-DD')).length,
              todayNum: d.isSame(now, 'day'),
              picked: d.format('YYYY-MM-DD') === date,
            }"
            @click="choose(d)"
          >
            {{ d.date() }}
          </button>
        </div>
        <div class="rule"></div>
        <div class="line">
          <h3>{{ fmt(date, 'M月D日') }}<span class="muted"> · </span>日程</h3>
          <span class="muted">{{ at(date).length }} 场</span>
        </div>
        <div class="events">
          <button v-for="a in at(date)" :key="a.id" @click="emit('open', a.id)">
            <i />
            <div>
              <strong>{{ title(a) }}</strong
              ><small>{{ fmt(a.start_at, 'HH:mm') }} – {{ fmt(a.end_at, 'HH:mm') }}　{{ a.place }}</small>
            </div>
          </button>
          <p class="none" v-if="!at(date).length">当天暂无安排</p>
        </div>
      </section>
      <section class="paper todo">
        <div class="line">
          <h2>
            待核实<small>{{ pending.length }}</small>
          </h2>
          <button class="link" @click="emit('go', 'reviews')">全部 <ChevronRight /></button>
        </div>
        <button v-for="r in pending.slice(0, 4)" :key="r.id" class="todoLine" @click="emit('review', r.id)">
          <b>{{ r.name[0] }}</b>
          <div>
            {{ r.name }} ·
            {{
              r.status === 'submitted'
                ? '核对申请'
                : !r.in_at
                  ? '缺签到'
                  : !r.out_at
                    ? '缺签退'
                    : '任务核实'
            }}<small>{{ title(activity(r.activity_id)) }}</small>
          </div>
          <ChevronRight />
        </button>
        <p v-if="!pending.length" class="none"><Check /> 暂无待核实记录</p>
      </section>
    </div>
  </div>
</template>
