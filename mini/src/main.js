import { createSSRApp } from 'vue'
import App from './App.vue'
// #ifdef H5
// uni-app 在 H5 渲染自定义元素，浏览器不会为其生成键盘点击。
function activate(event) {
  if (event.defaultPrevented || event.repeat || event.altKey || event.metaKey || event.ctrlKey) return
  if (event.key !== 'Enter' && event.key !== ' ') return
  const el = event.target
  if (!el.matches('uni-button,uni-view[role="button"],uni-text[role="button"]')) return
  event.preventDefault()
  if (!el.matches('[disabled],[aria-disabled="true"]')) el.click()
}
document.addEventListener('keydown', activate)
if (import.meta.hot) import.meta.hot.dispose(() => document.removeEventListener('keydown', activate))
// #endif
export function createApp() {
  return { app: createSSRApp(App) }
}
