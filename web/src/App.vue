<!-- ljt-theme: pine & parchment -->
<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import {
  CalendarDays,
  ClipboardList,
  ChartNoAxesColumn,
  PanelLeft,
  Plus,
  QrCode,
  LogOut,
  LayoutDashboard,
  School,
  ArrowUpRight,
  UserRoundCheck,
  ChevronRight,
} from 'lucide-vue-next'
import {
  data,
  login, api,
  logout,
  token,
  busy,
  refresh,
  error,
  admin, canManage, canAudit, verifying,
  now,
  page,
  tick,
  activity,
  ready,
} from './store'
import Activities from './components/Activities.vue'
import Editor from './components/Editor.vue'
import Roster from './components/Roster.vue'
import Reviews from './components/Reviews.vue'
import Statistics from './components/Statistics.vue'
import Review from './components/Review.vue'
const compact = ref(false),
  edit = ref(null),
  selected = ref(''),
  rid = ref(''),
  pw = ref(''),
  name = ref(''),
  demo = ref(false)
const menus = computed(() => [
  ...(canManage.value ? [
    ['home', '总览', LayoutDashboard],
    ['activities', '活动管理', CalendarDays],
    ['roster', '现场签到', QrCode],
    ['reviews', '补签核实', ClipboardList],
  ] : []),
  ...(canAudit.value ? [
    [admin.value ? 'audit' : 'home', '时长确认', UserRoundCheck],
    ['reports', '学期统计', ChartNoAxesColumn],
  ] : []),
])
const counts = computed(() => ({
  reviews: data.records.filter(r => ['submitted', 'exception'].includes(r.status)).length,
  [admin.value ? 'audit' : 'home']: canAudit.value ? data.records.filter(r => ['verified', 'ready'].includes(r.status)).length : 0,
}))
const title = computed(() => menus.value.find((i) => i[0] === page.value)?.[1])
const mini = import.meta.env.VITE_STUDENT_URL || 'http://' + location.hostname + ':5187/'
function openActivity(id) {
  selected.value = id
}
function go(key) {
  page.value = key
  selected.value = ''
  edit.value = null
  rid.value = ''
  window.scrollTo(0, 0)
}
function submit() {
  login(name.value.trim(), pw.value)
}
const activeRecord = computed(() => data.records.find((r) => r.id === rid.value))
watch(
  () => data.user?.id,
  () => {
    if (!data.user) {
      go('home')
      pw.value = ''
    }
  },
)
let poll, clock
function syncVisible() {
  if (!document.hidden && !busy.value) refresh()
}
onMounted(() => {
  api('/auth/meta').then(m => { demo.value = m.is_demo }).catch(() => {})
  if (token.value) refresh()
  else if (import.meta.env.DEV && !sessionStorage.signedOut) {
    ready.value = false
    login('admin', 'demo123').finally(() => { ready.value = true })
  }
  document.addEventListener('visibilitychange', syncVisible)
  poll = setInterval(syncVisible, 4500)
  clock = setInterval(tick, 1000)
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', syncVisible)
  clearInterval(poll)
  clearInterval(clock)
})
function editSelected() {
  edit.value = activity(selected.value)
  selected.value = ''
}
</script>
<template>
  <main v-if="!ready" class="boot" aria-busy="true">
    <div class="bootBox">
      <div class="sproutMotion" role="status" aria-label="加载中"><i class="budSun"></i><i class="budLeft"></i><i class="budRight"></i></div>
      <strong>劳纪通</strong>
    </div>
  </main>
  <main v-else-if="!data.user" class="login">
    <div class="loginPanel">
      <div class="loginPic">
        <div class="loginPicShade"></div>
        <div class="loginEyebrow">
          <span>PTU · 劳动教育管理平台</span>
          <b v-if="demo">DEMO-1</b>
        </div>
        <div class="loginPillars">
          <div class="loginPillar">
            <em>01</em>
            <div>
              <strong>报名与带队审核闭环</strong>
              <small>活动发布即指派多名学生带队，申请经本场审核后生效</small>
            </div>
          </div>
          <div class="loginPillar">
            <em>02</em>
            <div>
              <strong>多围栏定位与动态核验</strong>
              <small>支持多地点独立半径、现场码与 15 秒轮换二维码</small>
            </div>
          </div>
          <div class="loginPillar">
            <em>03</em>
            <div>
              <strong>异常核实与学时认定留痕</strong>
              <small>考勤快照、审批审计与学期统计口径全链路一致</small>
            </div>
          </div>
        </div>
        <div class="loginBrand">
          <div class="loginLock"><img src="/mark.png" alt="劳纪通" /></div>
          <div>
            <strong>劳纪通</strong>
            <span>校园公益劳动数智协同平台</span>
          </div>
        </div>
      </div>
      <form @submit.prevent="submit" class="loginForm">
        <div class="loginHead">
          <span v-if="demo" class="demo">模拟数据</span>
          <h2>管理员登录</h2>

        </div>
          <label class="loginField">
            <span>账号</span>
            <el-input v-model="name" placeholder="输入账号" autocomplete="username" />
          </label>
          <label class="loginField">
            <span>密码</span>
            <el-input v-model="pw" placeholder="输入密码" type="password" show-password autocomplete="current-password" />
          </label>
        <p v-if="error" role="alert" class="warn loginWarn">{{ error }}</p>
        <el-button class="loginSubmit" native-type="submit" type="primary" size="large" :loading="busy"
          >进入工作台 <ChevronRight
        /></el-button>
        <div class="loginLinks">
          <a :href="mini" target="_blank">学生端 <ArrowUpRight /></a>
        </div>

      </form>
    </div>
  </main>
  <div class="shell" v-else :class="{ compact }">
    <aside>
      <button aria-label="劳纪通首页" class="brand" @click="go('home')"><img src="/mark-pine.svg" alt="" /><strong>劳纪通</strong></button>
      <nav>
        <button
          v-for="[key, label, icon] in menus"
          :key="key"
          :aria-label="label" :aria-current="page === key ? 'page' : undefined"
          :class="{ active: page === key }"
          @click="go(key)"
        >
          <component :is="icon" /><span>{{ label }}</span
          ><small v-if="counts[key]">{{ counts[key] }}</small>
        </button>
      </nav>
      <div class="sideBottom">
        <a class="sideLink" :href="mini" target="_blank" aria-label="学生端"
          ><ArrowUpRight /><span>学生端</span></a
        >
        <div class="identity">
          <b>{{ data.user.name[0] }}</b>
          <div>
            {{ data.user.name }}<small>{{ admin ? '总管理员' : canManage ? '活动管理' : '时长确认' }}</small>
          </div>
          <button aria-label="切换账号" title="退出并切换账号" @click="logout"><LogOut /></button>
        </div>
      </div>
    </aside>
    <main class="workspace">
      <header>
        <button class="toggle" @click="compact = !compact" :aria-expanded="!compact" :aria-label="compact ? '展开菜单' : '折叠菜单'"><PanelLeft /></button>
        <div class="school"><School />PTU<template v-if="data.user.college_name"><span>/</span>{{ data.user.college_name }}</template></div>
        <div class="spacer"></div>
        <span v-if="data.term?.is_demo" class="demo">模拟数据</span><span class="today">{{ now.format('YYYY年M月D日  dddd') }}</span>
        <button class="mobileLogout" aria-label="切换账号" @click="logout"><LogOut /></button>
      </header>
      <section class="inner">
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
        <div class="pageTitle">
          <h1>{{ title }}</h1>
          <el-button v-if="verifying && ['home', 'activities'].includes(page)" type="primary" @click="edit = {}"
            ><Plus />新建活动</el-button
          >
          <span v-if="!verifying" class="muted">本学期 · {{ data.term?.rule_version }}</span>
        </div>
        <Activities
          v-if="verifying && page !== 'reviews'"
          :key="page"
          @open="openActivity"
          @edit="edit = $event"
          @go="go"
          @review="rid = $event"
        />
        <Statistics v-else-if="page === 'reports'" @review="rid = $event" />
        <Reviews v-else :key="page" @review="rid = $event" />
      </section>
    </main>
    <Editor v-if="edit" :initial="edit" @close="edit = null" />
    <Roster
      v-if="selected && activity(selected).id"
      :a="activity(selected)"
      @close="selected = ''"
      @review="rid = $event"
      @edit="editSelected"
    />
    <Review v-if="activeRecord" :r="activeRecord" @close="rid = ''" />
  </div>
</template>
