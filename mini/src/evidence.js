import { ref, watch } from 'vue'
import { resolveAssetUrl, toast } from './service'

async function download(path) {
  if (!/^\/api\/v1\/uploads\/evidence\/[\w-]+\.(jpg|png|webp)$/.test(path)) throw Error()
  const header = { Authorization: 'Bearer ' + uni.getStorageSync('ljt-token') }
  const url = resolveAssetUrl(path)
  // #ifdef H5
  const resp = await fetch(url, { headers: header, cache: 'no-store' })
  if (!resp.ok) throw Error()
  return URL.createObjectURL(await resp.blob())
  // #endif
  // #ifdef MP-WEIXIN
  return new Promise((resolve, reject) => uni.downloadFile({
    url, header, fail: reject,
    success: r => r.statusCode === 200 ? resolve(r.tempFilePath) : reject(Error()),
  }))
  // #endif
}
function release(path) {
  // #ifdef H5
  if (path) URL.revokeObjectURL(path)
  // #endif
}
export function useEvidence(source) {
  const previews = ref([])
  watch(() => JSON.stringify(source() || []), (raw, _, cleanup) => {
    let stale = false
    const local = []
    cleanup(() => { stale = true; local.forEach(release) })
    previews.value = []
    JSON.parse(raw).forEach(async (path, i) => {
      try {
        const file = await download(path)
        if (stale) return release(file)
        local[i] = file
        previews.value = local.slice()
      } catch {
        if (!stale) toast('证明照片加载失败')
      }
    })
  }, { immediate: true })
  return previews
}
