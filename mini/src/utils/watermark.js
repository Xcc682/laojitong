// 防伪水印相机渲染器：在原始照片像素上绘制服务端授时、定位、围栏核验与可扫码验真的防伪溯源二维码（兼容 H5 与微信小程序 2D Canvas）。
import QRCode from 'qrcode-generator'

function roundRectPath(ctx, x, y, w, h, r) {
  const rad = Math.min(r, w / 2, h / 2)
  ctx.beginPath()
  ctx.moveTo(x + rad, y)
  ctx.arcTo(x + w, y, x + w, y + h, rad)
  ctx.arcTo(x + w, y + h, x, y + h, rad)
  ctx.arcTo(x, y + h, x, y, rad)
  ctx.arcTo(x, y, x + w, y, rad)
  ctx.closePath()
}

function wrapLines(ctx, text, maxWidth, maxLines = 2) {
  const s = String(text || '').trim()
  if (!s) return []
  const lines = []
  let cur = ''
  for (const ch of s) {
    const test = cur + ch
    if (ctx.measureText(test).width > maxWidth && cur) {
      lines.push(cur)
      cur = ch
      if (lines.length >= maxLines - 1) break
    } else {
      cur = test
    }
  }
  const restStart = lines.join('').length
  let tail = s.slice(restStart)
  if (tail) {
    while (tail.length > 1 && ctx.measureText(tail).width > maxWidth) {
      tail = tail.slice(0, -1)
    }
    if (restStart + tail.length < s.length && tail.length > 1) {
      tail = tail.slice(0, -1) + '…'
    }
    lines.push(tail)
  }
  return lines
}

function drawTraceQR(ctx, x, y, boxSize, url, s, fontStack) {
  if (!url) return
  try {
    const qr = QRCode(0, 'M')
    qr.addData(url)
    qr.make()
    const count = qr.getModuleCount()
    const cardPad = Math.round(10 * s)
    const labelH = Math.round(28 * s)
    const cardW = boxSize + cardPad * 2
    const cardH = boxSize + cardPad * 2 + labelH

    ctx.save()
    roundRectPath(ctx, x, y, cardW, cardH, Math.round(14 * s))
    ctx.fillStyle = 'rgba(255, 255, 255, 0.96)'
    ctx.shadowColor = 'rgba(0, 0, 0, 0.35)'
    ctx.shadowBlur = Math.round(14 * s)
    ctx.shadowOffsetY = Math.round(4 * s)
    ctx.fill()
    ctx.restore()

    const quiet = Math.round(4 * s)
    const inner = boxSize - quiet * 2
    const cell = inner / count
    const ox = x + cardPad + quiet
    const oy = y + cardPad + quiet
    ctx.fillStyle = '#111827'
    for (let r = 0; r < count; r++) {
      for (let c = 0; c < count; c++) {
        if (qr.isDark(r, c)) {
          ctx.fillRect(ox + c * cell, oy + r * cell, Math.ceil(cell), Math.ceil(cell))
        }
      }
    }

    ctx.fillStyle = '#0f5d46'
    ctx.font = `700 ${Math.round(19 * s)}px ${fontStack}`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('扫码验真', x + cardW / 2, y + boxSize + cardPad * 1.5 + labelH / 2 - Math.round(2 * s))
    ctx.textAlign = 'left'
  } catch {}
}

function drawWatermarkOverlay(ctx, w, h, info) {
  const s = Math.max(0.65, Math.min(1.6, w / 1080))
  const pad = Math.round(34 * s)
  const fontStack = '"PingFang SC","SF Pro Display","Microsoft YaHei",sans-serif'
  const monoStack = 'ui-monospace,"SF Mono",Menlo,Consolas,monospace'

  // 底部柔暗渐变遮罩，保证亮暗背景均清晰可读
  const scrimH = Math.round(Math.max(h * 0.4, 360 * s))
  const grad = ctx.createLinearGradient(0, h - scrimH, 0, h)
  grad.addColorStop(0, 'rgba(8, 16, 13, 0)')
  grad.addColorStop(0.35, 'rgba(8, 16, 13, 0.42)')
  grad.addColorStop(1, 'rgba(8, 16, 13, 0.82)')
  ctx.fillStyle = grad
  ctx.fillRect(0, h - scrimH, w, scrimH)

  // 右上角防伪存证角标
  ctx.save()
  const stampText = info.geoVerified ? 'PTU 劳纪通 · 围栏内核验' : 'PTU 劳纪通 · 官方存证'
  ctx.font = `600 ${Math.round(21 * s)}px ${fontStack}`
  const stW = ctx.measureText(stampText).width + Math.round(30 * s)
  const stH = Math.round(40 * s)
  const stX = w - pad - stW
  const stY = pad
  roundRectPath(ctx, stX, stY, stW, stH, Math.round(20 * s))
  ctx.fillStyle = 'rgba(15, 32, 26, 0.62)'
  ctx.fill()
  ctx.strokeStyle = 'rgba(110, 231, 183, 0.45)'
  ctx.lineWidth = Math.max(1, 1.5 * s)
  ctx.stroke()
  ctx.fillStyle = 'rgba(255, 255, 255, 0.94)'
  ctx.textBaseline = 'middle'
  ctx.fillText(stampText, stX + Math.round(15 * s), stY + stH / 2)
  ctx.restore()

  // 为右下角溯源二维码预留安全宽度
  const hasQR = !!info.verifyUrl
  const qrInner = Math.round(146 * s)
  const qrPad = Math.round(10 * s)
  const qrCardW = hasQR ? qrInner + qrPad * 2 : 0
  const qrCardH = hasQR ? qrInner + qrPad * 2 + Math.round(28 * s) : 0
  const qrGap = hasQR ? Math.round(22 * s) : 0

  const barW = Math.round(8 * s)
  const barGap = Math.round(18 * s)
  const contentX = pad + barW + barGap
  const maxTextW = Math.max(200, w - contentX - pad - qrCardW - qrGap)

  ctx.font = `500 ${Math.round(24 * s)}px ${fontStack}`
  const placeLines = wrapLines(ctx, info.place || '活动现场', maxTextW - Math.round(68 * s), 2)
  const detailLines = []
  if (info.title) detailLines.push({ label: '活动', text: info.title })
  if (placeLines.length) {
    detailLines.push({ label: '地点', text: placeLines[0] })
    for (let i = 1; i < placeLines.length; i++) detailLines.push({ label: '', text: placeLines[i] })
  }
  if (info.coordsText) detailLines.push({ label: '坐标', text: info.coordsText, mono: true })
  if (info.leader) detailLines.push({ label: '带队', text: info.leader })
  if (info.traceCode) detailLines.push({ label: '溯源', text: info.traceCode, mono: true, accent: true })

  const pillH = Math.round(36 * s)
  const timeH = Math.round(82 * s)
  const rowH = Math.round(34 * s)
  const blockH = pillH + Math.round(12 * s) + timeH + Math.round(12 * s) + detailLines.length * rowH
  const topY = Math.max(pad + Math.round(54 * s), h - pad - blockH)

  // 左侧双色松绿竖条
  const barGrad = ctx.createLinearGradient(pad, topY, pad, topY + blockH)
  barGrad.addColorStop(0, '#34d399')
  barGrad.addColorStop(1, '#0f5d46')
  roundRectPath(ctx, pad, topY, barW, blockH, Math.round(4 * s))
  ctx.fillStyle = barGrad
  ctx.fill()

  // 顶部防伪打卡绿标胶囊
  const badgeText = '防伪水印 · 真实时间不可篡改'
  ctx.font = `600 ${Math.round(20 * s)}px ${fontStack}`
  const dotR = Math.round(5 * s)
  const badgeW = Math.min(maxTextW, ctx.measureText(badgeText).width + Math.round(40 * s))
  roundRectPath(ctx, contentX, topY, badgeW, pillH, Math.round(9 * s))
  ctx.fillStyle = 'rgba(15, 93, 70, 0.92)'
  ctx.fill()
  ctx.beginPath()
  ctx.arc(contentX + Math.round(15 * s), topY + pillH / 2, dotR, 0, Math.PI * 2)
  ctx.fillStyle = '#6ee7b7'
  ctx.fill()
  ctx.fillStyle = '#ffffff'
  ctx.textBaseline = 'middle'
  ctx.fillText(badgeText, contentX + Math.round(26 * s), topY + pillH / 2)

  // 大号权威授时 + 日期星期
  const timeY = topY + pillH + Math.round(12 * s)
  ctx.save()
  ctx.shadowColor = 'rgba(0, 0, 0, 0.45)'
  ctx.shadowBlur = Math.round(10 * s)
  ctx.shadowOffsetY = Math.round(2 * s)
  ctx.fillStyle = '#ffffff'
  ctx.textBaseline = 'top'
  ctx.font = `700 ${Math.round(74 * s)}px ${fontStack}`
  const timeStr = info.timeText || '00:00'
  ctx.fillText(timeStr, contentX, timeY)
  const timeW = ctx.measureText(timeStr).width

  const dateX = contentX + timeW + Math.round(18 * s)
  ctx.font = `600 ${Math.round(25 * s)}px ${fontStack}`
  ctx.fillStyle = 'rgba(255, 255, 255, 0.96)'
  ctx.fillText(info.dateText || '', dateX, timeY + Math.round(10 * s))
  ctx.font = `500 ${Math.round(21 * s)}px ${fontStack}`
  ctx.fillStyle = 'rgba(255, 255, 255, 0.82)'
  ctx.fillText(info.weekdayText || '', dateX, timeY + Math.round(44 * s))

  // 明细行（活动 / 地点 / 坐标 / 带队 / 防伪溯源码）
  let rowY = timeY + timeH + Math.round(12 * s)
  const labelW = Math.round(62 * s)
  for (const row of detailLines) {
    if (row.label) {
      ctx.font = `500 ${Math.round(22 * s)}px ${fontStack}`
      ctx.fillStyle = 'rgba(229, 231, 235, 0.78)'
      ctx.fillText(row.label, contentX, rowY)
    }
    ctx.font = row.mono ? `600 ${Math.round(22 * s)}px ${monoStack}` : `500 ${Math.round(23 * s)}px ${fontStack}`
    ctx.fillStyle = row.accent ? '#6ee7b7' : '#ffffff'
    ctx.fillText(row.text, contentX + labelW, rowY)
    rowY += rowH
  }
  ctx.restore()

  // 右下角真二维码（扫码打开官方防伪核验页）
  if (hasQR) {
    drawTraceQR(ctx, w - pad - qrCardW, h - pad - qrCardH, qrInner, info.verifyUrl, s, fontStack)
  }
}

export function formatWatermarkClock(ms) {
  const bj = new Date(ms + 8 * 3600 * 1000)
  const pad2 = (n) => String(n).padStart(2, '0')
  const y = bj.getUTCFullYear()
  const m = pad2(bj.getUTCMonth() + 1)
  const d = pad2(bj.getUTCDate())
  const hh = pad2(bj.getUTCHours())
  const mm = pad2(bj.getUTCMinutes())
  const ss = pad2(bj.getUTCSeconds())
  const week = '星期' + '日一二三四五六'[bj.getUTCDay()]
  return {
    timeText: `${hh}:${mm}`,
    dateText: `${y}.${m}.${d}`,
    weekdayText: `${week} · ${hh}:${mm}:${ss}`,
  }
}

export async function renderWatermarkPhoto({ src, component, info }) {
  // #ifdef H5
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => {
      try {
        const maxW = 1440
        const scale = img.naturalWidth > maxW ? maxW / img.naturalWidth : 1
        const w = Math.max(480, Math.round(img.naturalWidth * scale))
        const h = Math.max(360, Math.round(img.naturalHeight * scale))
        const canvas = document.createElement('canvas')
        canvas.width = w
        canvas.height = h
        const ctx = canvas.getContext('2d')
        ctx.drawImage(img, 0, 0, w, h)
        drawWatermarkOverlay(ctx, w, h, info)
        canvas.toBlob(
          (blob) => {
            if (!blob) return reject(new Error('生成水印照片失败'))
            const previewUrl = URL.createObjectURL(blob)
            resolve({ previewUrl, file: blob })
          },
          'image/jpeg',
          0.9,
        )
      } catch (e) {
        reject(e)
      }
    }
    img.onerror = () => reject(new Error('读取照片失败，请重拍'))
    img.src = src
  })
  // #endif
  // #ifndef H5
  return new Promise((resolve, reject) => {
    uni.getImageInfo({
      src,
      success: (imgInfo) => {
        const maxW = 1280
        const scale = imgInfo.width > maxW ? maxW / imgInfo.width : 1
        const w = Math.max(480, Math.round(imgInfo.width * scale))
        const h = Math.max(360, Math.round(imgInfo.height * scale))
        const query = component ? uni.createSelectorQuery().in(component) : uni.createSelectorQuery()
        query
          .select('#wmCanvas')
          .fields({ node: true, size: true })
          .exec((res) => {
            const canvas = res?.[0]?.node
            if (!canvas) return reject(new Error('水印画布未就绪，请重试'))
            canvas.width = w
            canvas.height = h
            const ctx = canvas.getContext('2d')
            const img = canvas.createImage()
            img.onload = () => {
              try {
                ctx.drawImage(img, 0, 0, w, h)
                drawWatermarkOverlay(ctx, w, h, info)
                uni.canvasToTempFilePath({
                  canvas,
                  fileType: 'jpg',
                  quality: 0.9,
                  width: w,
                  height: h,
                  destWidth: w,
                  destHeight: h,
                  success: (out) => resolve({ previewUrl: out.tempFilePath, file: out.tempFilePath }),
                  fail: () => reject(new Error('导出水印照片失败，请重拍')),
                })
              } catch (e) {
                reject(e)
              }
            }
            img.onerror = () => reject(new Error('加载拍摄照片失败，请重拍'))
            img.src = src
          })
      },
      fail: () => reject(new Error('读取照片信息失败，请重拍')),
    })
  })
  // #endif
}
