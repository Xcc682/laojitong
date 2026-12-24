function geoLabel(kind) {
  return kind === 'out' ? '签退' : '签到'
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
    settings: code === 'PERMISSION',
    code,
  }
}
export function serverNotice(e, kind) {
  const k = geoLabel(kind),
    d = e?.data || {},
    code = e?.code || ''
  const num = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v) : null)
  const dist = num(d.distance_m),
    acc = num(d.accuracy_m),
    rad = d.radius_m != null && Number.isFinite(Number(d.radius_m)) ? Math.round(Number(d.radius_m)) : null,
    tol = d.tolerance_m != null && Number.isFinite(Number(d.tolerance_m)) ? Math.round(Number(d.tolerance_m)) : null,
    allowed = d.allowed_m != null && Number.isFinite(Number(d.allowed_m)) ? Math.round(Number(d.allowed_m)) : null
  const base = { tone: 'warn', retry: true, settings: false, code, badge: '', detail: '', tip: '' }
  if (e?.status === 429 || code === 'TOO_MANY_REQUESTS')
    return {
      ...base,
      tone: 'lock',
      retry: false,
      title: '校验未通过次数过多',
      msg: e.message || '请稍后再试。',
      tip: '如为定位漂移，可联系带队人，结场后申请核对。',
    }
  if (code === 'GEO_OUT_OF_RANGE')
    return {
      ...base,
      title: `超出${k}围栏`,
      badge: dist != null ? `约 ${dist} 米` : '',
      msg: dist != null ? '请到达活动现场后重试。' : e.message,
      detail:
        allowed != null
          ? `允许范围约 ${allowed} 米${rad != null ? `（围栏 ${rad} 米` + (tol != null ? `，精度容差 ${tol} 米` : '') + '）' : ''}。`
          : '',
    }
  if (code === 'GEO_ACCURACY_LOW') {
    if (acc != null && acc < 1)
      return {
        ...base,
        title: '定位精度异常',
        badge: `±${acc} 米`,
        msg: '请关闭虚拟定位后重试。',
        detail: '定位精度低于 1 米时无法通过核验。',
      }
    return {
      ...base,
      title: '定位精度不足',
      badge: acc != null ? `±${acc} 米` : '',
      msg: acc != null ? '请到开阔处重新定位。' : e.message,
      detail: acc != null ? '定位精度需在 1–80 米之间。' : '',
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
      title: '位置异常跳变',
      badge: d.jump_distance_m != null ? `相距约 ${(d.jump_distance_m / 1000).toFixed(1)} 公里` : '',
      msg: '两次定位相距过远，本次未记录考勤。',
      detail: '如为定位漂移，请联系带队人核对。',
    }
  if (code === 'GEO_NOT_CONFIGURED')
    return { ...base, retry: false, title: '活动尚未配置定位围栏', msg: '请联系带队人处理。' }
  return { ...base, title: `${k}未完成`, msg: e.message || '请重试。' }
}
