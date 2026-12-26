import { ref, computed } from 'vue'
import { onLoad, onUnload } from '@dcloudio/uni-app'
import { db, request, refresh, error, loaded, finishPullRefresh } from './service'

// 历史详情只读自己的快照，返回时列表筛选、首页学期和轮询互不覆盖。
export function useTermState() {
  const termId = ref('')
  const snapshot = ref(null)
  const failure = ref('')
  const separate = computed(() => !!termId.value && termId.value !== db.term?.id)
  const state = computed(() => separate.value ? snapshot.value : db)
  const archived = computed(() => !state.value?.terms?.some(t => t.id === state.value.term?.id && t.is_current))
  let revision = 0
  onLoad(p => { termId.value = p?.term_id || '' })
  onUnload(() => { revision++ })
  async function reload(force) {
    if (!separate.value) return refresh(force)
    const rev = ++revision
    const auth = uni.getStorageSync('ljt-token')
    if (!db.user) await refresh()
    if (!separate.value) return
    try {
      const result = await request('/state?term_id=' + encodeURIComponent(termId.value))
      if (rev !== revision || auth !== uni.getStorageSync('ljt-token') || result.user?.id !== db.user?.id) return
      snapshot.value = result
      failure.value = ''
      return true
    } catch (e) {
      if (rev === revision) failure.value = e.message
    }
  }
  return {
    state, archived, refresh: reload, pullRefresh: () => finishPullRefresh(reload),
    error: computed(() => separate.value ? failure.value : error.value),
    loaded: computed(() => separate.value ? !!snapshot.value : loaded.value),
  }
}
