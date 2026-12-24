function geoLabel(kind) {
  return kind === 'out' ? '签退' : '签到'
}
const finiteNum = (v) => (v != null && Number.isFinite(Number(v)) ? Number(v) : null)
const intNum = (v) => {
  const n = finiteNum(v)
  return n == null ? null : Math.round(n)
}
export function locateNotice(err) {
  const code = err?.code || 'LOCATE'
  return {
    tone: code === 'INSECURE' ? 'lock' : 'warn',
    title: '无法获取现场位置',
    badge: '',
    msg: err?.message || '无法获取当前位置，请重试',
    detail: '',
    tip: code === 'INSECURE' ? '请联系带队人核对。' : '可联系带队人，结场后申请核对。',
    retry: code !== 'INSECURE',
    modeRetry: false,
    settings: code === 'PERMISSION',
    code,
  }
}
// 服务端业务错误的结构化展示。LOCATE 失败不在这里；本函数只处理 request() 返回的 err（err.data 为响应体）。
export function serverNotice(e, kind) {
  const k = geoLabel(kind),
    d = e?.data || {},
    code = e?.code || ''
  const dist = intNum(d.distance_m),
    accRaw = finiteNum(d.accuracy_m),
    accText = accRaw == null ? null : accRaw < 1 ? Math.round(accRaw * 10) / 10 : Math.round(accRaw),
    rad = intNum(d.radius_m),
    tol = intNum(d.tolerance_m),
    allowed = intNum(d.allowed_m)
  let exceeded = intNum(d.exceeded_m)
  // 兼容缺少 exceeded_m 的旧响应：仅用已返回的 distance_m 与 allowed_m 推导，不改变服务端判定阈值。
  if (exceeded == null && dist != null && allowed != null) exceeded = Math.round(dist - allowed)
  const fenceName = String(d.fence_name || '').trim()
  const base = { tone: 'warn', retry: true, settings: false, modeRetry: true, code, badge: '', detail: '', tip: '' }
  if (e?.status === 429 || code === 'TOO_MANY_REQUESTS')
    return {
      ...base,
      tone: 'lock',
      retry: false,
      modeRetry: false,
      title: '校验未通过次数过多',
      msg: e.message || '请稍后再试。',
      tip: '如为定位漂移，可联系带队人，结场后申请核对。',
    }
  if (code === 'GEO_OUT_OF_RANGE') {
    // 全部围栏未命中：服务端已按离有效边界最近的一处解释原因。
    // 这里直接展示该处围栏名、到中心距离与超出有效边界的距离，以及该处半径/精度容差/最远允许值。
    if (dist == null && exceeded == null && !fenceName && rad == null && allowed == null)
      return { ...base, title: `超出${k}围栏`, msg: e.message || '请到达活动现场后重试。' }
    const center = fenceName ? `距${fenceName}中心` : '距场地中心'
    const msg = dist != null ? `${center} ${dist} 米` : e.message || '请到达活动现场后重试。'
    const scope = []
    if (rad != null) scope.push(`围栏 ${rad} 米`)
    if (tol != null) scope.push(`精度容差 ${tol} 米`)
    if (allowed != null) scope.push(`最远允许 ${allowed} 米`)
    const detail = scope.length ? `该处${scope.join('，')}。` : ''
    return {
      ...base,
      title: `超出${k}范围`,
      badge: exceeded != null ? `超出范围约 ${exceeded} 米` : '',
      msg,
      detail,
      tip: '本次未记录考勤。请到达现场后重新定位；如确在现场，可联系带队人走人工核对。',
    }
  }
  if (code === 'GEO_ACCURACY_LOW') {
    // 低于 1 米与高于 80 米的判定必须用原始精度值（不能先四舍五入，否则 0.5–0.99 会被当成 ≥1 米）。
    if (accRaw != null && accRaw < 1)
      return {
        ...base,
        title: '定位精度异常',
        badge: `±${accText} 米`,
        msg: '请关闭虚拟定位后重试。',
        detail: '定位精度低于 1 米时无法通过核验。',
      }
    return {
      ...base,
      title: '定位精度不足',
      badge: accText != null ? `±${accText} 米` : '',
      msg: accText != null ? '请到开阔处重新定位。' : e.message,
      detail: accText != null ? '定位精度需在 1–80 米之间。' : '',
    }
  }
  if (code === 'GEO_REQUIRED')
    return { ...base, title: `未获取到${k}定位`, msg: '请允许获取位置后重试。' }
  if (code === 'GEO_INVALID')
    return { ...base, title: '定位坐标无效', msg: '请重新定位后重试。' }
  if (code === 'DEVICE_SHARED')
    return {
      ...base,
      retry: false,
      modeRetry: false,
      title: '该设备已用于其他同学',
      badge: '同一设备',
      msg: '请使用本人手机登录后签到。',
      detail: '如确为借用设备，请联系带队人走人工核对。',
    }
  if (code === 'DEVICE_REQUIRED')
    return { ...base, title: '设备标识缺失', msg: '请刷新页面或重新进入小程序后重试。' }
  if (code === 'GEO_TELEPORT')
    return {
      ...base,
      retry: false,
      modeRetry: false,
      title: '位置异常跳变',
      badge: d.jump_distance_m != null ? `相距约 ${(Number(d.jump_distance_m) / 1000).toFixed(1)} 公里` : '',
      msg: '两次定位相距过远，本次未记录考勤。',
      detail: '如为定位漂移，请联系带队人核对。',
    }
  if (code === 'GEO_NOT_CONFIGURED')
    return { ...base, retry: false, modeRetry: false, title: '活动尚未配置定位围栏', msg: '请联系带队人处理。' }
  return { ...base, title: `${k}未完成`, msg: e.message || '请重试。' }
}
