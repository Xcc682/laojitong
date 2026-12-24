// 仅 H5 引入。相机帧只在本机解码，不保存、不上传。
export async function readCamera(mount, signal, accept) {
  if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia)
    throw Error('请用 HTTPS 打开页面，或在微信小程序内扫码')
  const stream = await navigator.mediaDevices.getUserMedia({
    video: { facingMode: {ideal:'environment'}, width:{ideal:960} }, audio:false
  })
  const video=document.createElement('video')
  let timer
  function stop(){
    clearTimeout(timer)
    stream.getTracks().forEach(track=>track.stop())
    video.srcObject=null
    video.remove()
  }
  if(signal.aborted) return stop()
  signal.addEventListener('abort',stop,{once:true})
  try {
    video.setAttribute('playsinline','')
    video.muted=true
    video.style.cssText='display:block;width:100%;height:100%;object-fit:cover'
    mount.appendChild(video)
    video.srcObject=stream
    await video.play()
    const {default:jsQR}=await import('jsqr')
    const canvas=document.createElement('canvas')
    const ctx=canvas.getContext('2d',{willReadFrequently:true})
    function tick(){
      if(signal.aborted)return
      const size=Math.min(video.videoHeight,video.videoWidth)
      if(video.readyState>=2 && size){
        const px=Math.min(640,size)
        if(canvas.width!==px || canvas.height!==px)canvas.width=canvas.height=px
        ctx.drawImage(video,(video.videoWidth-size)/2,(video.videoHeight-size)/2,size,size,0,0,px,px)
        const result=jsQR(ctx.getImageData(0,0,px,px).data,px,px,{inversionAttempts:'dontInvert'})
        if(result) return accept(result.data)
      }
      timer=setTimeout(tick,145)
    }
    tick()
  } catch(e){stop();throw e}
}
