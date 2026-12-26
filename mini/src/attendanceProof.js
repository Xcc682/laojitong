import nacl from 'tweetnacl'

const hex = bytes => Array.from(bytes, n => n.toString(16).padStart(2, '0')).join('')
function decode(value, length) {
  if (typeof value !== 'string' || value.length !== length * 2 || !/^[0-9a-f]+$/.test(value))
    throw Error('验证失败，请重试')
  return new Uint8Array(value.match(/../g).map(v => parseInt(v, 16)))
}

async function randomKey() {
  // #ifdef MP-WEIXIN
  return new Promise((resolve, reject) => {
    const fail = () => reject(Error('请更新微信后重试'))
    if (!wx.getRandomValues) return fail()
    wx.getRandomValues({ length: 32, success: res => resolve(new Uint8Array(res.randomValues)), fail })
  })
  // #endif
  // #ifdef H5
  return window.crypto.getRandomValues(new Uint8Array(32))
  // #endif
}

// 每次使用独立密钥。只在当前页面内存中保留，失败不回退到明文。
export async function prepareProof(request) {
  const pair = nacl.box.keyPair.fromSecretKey(await randomKey())
  const { challenge, public_key } = await request('/attendance/challenge', { public_key: hex(pair.publicKey) })
  const nonce = decode(challenge, 24)
  const server = decode(public_key, 32)
  let used = false
  return payload => {
    if (used) throw Error('请重新验证')
    used = true
    try {
      // 微信基础库不一定提供 TextEncoder。JSON 中的非 ASCII 字符用标准转义表示。
      const json = JSON.stringify(payload).replace(/[^\x00-\x7f]/g, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))
      const message = new Uint8Array(json.split('').map(c => c.charCodeAt(0)))
      return { challenge, sealed: hex(nacl.box(message, nonce, server, pair.secretKey)) }
    } finally {
      pair.secretKey.fill(0)
    }
  }
}
