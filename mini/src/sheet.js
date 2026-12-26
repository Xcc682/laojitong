import { reactive } from 'vue'

// 全局底部弹层状态：替代各端样式不一的原生 showModal，统一为 Apple 风格底部工作单。
export const sheet = reactive({
  open: false,
  title: '',
  desc: '',
  card: null,
  points: [],
  confirmText: '确定',
  cancelText: '取消',
  showCancel: true,
  tone: 'pine',
  icon: '',
  confirmKind: 'primary',
  center: true,
  _resolve: null,
})

export function askSheet(opts = {}) {
  if (sheet._resolve) sheet._resolve(false)
  return new Promise((resolve) => {
    Object.assign(sheet, {
      open: true,
      title: opts.title || '',
      desc: opts.desc || '',
      card: opts.card || null,
      points: Array.isArray(opts.points) ? opts.points : [],
      confirmText: opts.confirmText || '确定',
      cancelText: opts.cancelText || '取消',
      showCancel: opts.showCancel !== false,
      tone: opts.tone || 'pine',
      icon: opts.icon || '',
      confirmKind: opts.confirmKind || 'primary',
      center: opts.center !== false,
      _resolve: resolve,
    })
  })
}

export function closeSheet(ok = false) {
  const resolve = sheet._resolve
  sheet._resolve = null
  sheet.open = false
  if (resolve) resolve(!!ok)
}
