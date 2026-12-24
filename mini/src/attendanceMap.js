// H5 只使用地图展示所需的 JS Key。地图加载失败不影响核验。
// JS API 2.0 需要安全密钥：设置同源 serviceHost 代理，由 Go 服务端注入 jscode，密钥不下发浏览器。
import { request } from './service'
let sdk
export function loadMap(){
  if(window.AMap?.Map)return Promise.resolve(window.AMap)
  if(!sdk)sdk=request('/maps/config').then(({enabled,key,service_host})=>{
    if(!enabled || !key) throw Error('地图未配置')
    if(service_host)window._AMapSecurityConfig={serviceHost:new URL(service_host,location.origin).href}
    return new Promise((resolve,reject)=>{
      const script=document.createElement('script')
      const timer=setTimeout(fail,10000)
      function fail(){
        clearTimeout(timer)
        script.remove()
        reject(Error('地图加载失败'))
      }
      script.onload=()=>{
        clearTimeout(timer)
        if(window.AMap?.Map)resolve(window.AMap)
        else fail()
      }
      script.onerror=fail
      script.src='https://webapi.amap.com/maps?v=2.0&key='+encodeURIComponent(key)
      document.head.appendChild(script)
    })
  }).catch(e=>{sdk=null;throw e})
  return sdk
}
