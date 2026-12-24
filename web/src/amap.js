// 高德地图 JS SDK 加载（仅渲染地图、图钉与围栏圆）与后端代理的搜索/逆地理编码请求。
// 密钥与权限边界：JS Key 用于浏览器加载 SDK；Web 服务 Key 只在 Go 服务端使用，绝不下发前端。
import { api } from './store'

let sdkPromise
let settingsPromise

export async function mapSettings() {
  if (!settingsPromise) {
    settingsPromise = api('/maps/config').catch((e) => {
      settingsPromise = undefined
      throw e
    })
  }
  return settingsPromise
}

export function resetMapLoader() {
  sdkPromise = undefined
  settingsPromise = undefined
}

/** 加载高德 JS API 2.0；失败时清空缓存以便重试。
 *  JS API 2.0 需要安全密钥：设置同源 serviceHost 代理，由 Go 服务端注入 jscode，密钥不下发浏览器。 */
export async function loadAMapSDK() {
  const settings = await mapSettings()
  if (!settings.enabled || !settings.key) throw Error(settings.message || '高德地图尚未配置，可继续使用校区演示坐标或手动填写经纬度')
  if (window.AMap && window.AMap.Map) return window.AMap
  if (sdkPromise) return sdkPromise
  if (settings.service_host) {
    window._AMapSecurityConfig = { serviceHost: new URL(settings.service_host, window.location.origin).href }
  }
  sdkPromise = new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      sdkPromise = undefined
      reject(Error('高德地图加载超时，请检查网络后重试'))
    }, 14000)
    const script = document.createElement('script')
    script.id = 'ljt-amap-js'
    script.async = true
    script.src = 'https://webapi.amap.com/maps?v=2.0&key=' + encodeURIComponent(settings.key)
    script.onload = () => {
      clearTimeout(timer)
      if (window.AMap && window.AMap.Map) resolve(window.AMap)
      else {
        sdkPromise = undefined
        reject(Error('高德地图脚本加载异常，请稍后重试'))
      }
    }
    script.onerror = () => {
      clearTimeout(timer)
      script.remove()
      sdkPromise = undefined
      reject(Error('高德地图加载失败，请检查网络后重试；也可继续使用校区坐标或手动经纬度'))
    }
    document.head.appendChild(script)
  })
  return sdkPromise
}

/** POI 关键字搜索（服务端用 Web 服务 Key 代理，返回 GCJ-02 坐标）。 */
export const searchPlaces = (keywords, city = '莆田') =>
  api('/maps/search?keywords=' + encodeURIComponent(keywords) + '&city=' + encodeURIComponent(city))

/** 逆地理编码（输入 GCJ-02 坐标，返回格式化地址）。 */
export const regeocode = (lng, lat) =>
  api('/maps/regeo?lng=' + encodeURIComponent(lng) + '&lat=' + encodeURIComponent(lat))
