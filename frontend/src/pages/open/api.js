// 公众服务免登录接口（/api/open/*，T19）：原生 fetch，不携带 token / 组织头 / Cookie
import { useEffect, useState } from 'react'

const BASE = '/api/open'

async function req(path, { method = 'GET', params, body, allow404 = false } = {}) {
  const qs = params ? new URLSearchParams(Object.entries(params).filter(([, v]) => v !== '' && v != null)).toString() : ''
  let r
  try {
    r = await fetch(BASE + path + (qs ? '?' + qs : ''), {
      method, credentials: 'omit', cache: 'no-store',
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new Error('网络异常，请检查网络后重试')
  }
  if (r.status === 404 && allow404) return null
  let j = null
  try { j = await r.json() } catch { /* 非 JSON 响应 */ }
  if (r.status === 429) {
    const sec = Number(r.headers.get('Retry-After'))
    const base = (j?.msg || '操作过于频繁，请稍后再试').replace(/，?请稍后再试$/, '')
    throw new Error(sec > 0 ? `${base}，请 ${sec} 秒后再试` : `${base}，请稍后再试`)
  }
  if (!r.ok || !j || j.code !== 0) throw new Error(j?.msg || (r.status >= 500 ? '服务暂时不可用，请稍后再试' : `请求失败（${r.status}）`))
  return j.data
}

export const oapi = {
  meta: () => req('/meta'),
  overview: () => req('/overview'),
  quality: () => req('/quality'),
  trend: (plantId, code) => req(`/quality/${encodeURIComponent(plantId)}/trend`, { params: { code } }),
  drinkingWater: () => req('/drinking-water', { allow404: true }).then(d => d || { period: '', standard: 'GB 5749-2022', list: [], updatedAt: null }),
  notices: () => req('/notices', { allow404: true }).then(d => d || { list: [], counts: {} }),
  sessions: () => req('/sessions'),
  book: body => req('/bookings', { method: 'POST', body }),
  bookQuery: (code, phone4) => req('/bookings/query', { params: { code, phone4 } }),
  complain: body => req('/complaints', { method: 'POST', body }),
  uploadComplaintPhotos: (code, phoneLast4, photos) => req(`/complaints/${encodeURIComponent(code)}/photos`, {
    method: 'POST',
    body: { phoneLast4, photos: (photos || []).slice(0, 3).map(p => (typeof p === 'string' ? { dataUrl: p } : { dataUrl: p.dataUrl })) },
  }),
  complainQuery: (code, phone4) => req('/complaints/query', { params: { code, phone4 } }),
  science: category => req('/science', { params: { category } }),
  scienceOne: id => req(`/science/${encodeURIComponent(id)}`),
  t61Outages: () => req('/t61/outage-map'),
  t61Subscribe: body => req('/t61/subscriptions', { method: 'POST', body }),
  t61Unsubscribe: body => req('/t61/subscriptions/cancel', { method: 'POST', body }),
  t61Hearing: body => req('/t61/hearing-opinions', { method: 'POST', body }),
  t61HearingList: () => req('/t61/hearing-opinions'),
  t61Bill: (accountNo, phone4) => req('/t61/bill-query', { params: { accountNo, phone4 } }),
}

// 估算 DataURL 字节数
function dataUrlBytes(dataUrl) {
  const idx = dataUrl.indexOf(',')
  const b64 = idx >= 0 ? dataUrl.slice(idx + 1) : dataUrl
  const pad = b64.endsWith('==') ? 2 : b64.endsWith('=') ? 1 : 0
  return Math.max(0, Math.floor(b64.length * 3 / 4) - pad)
}

function loadImageFile(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => { URL.revokeObjectURL(url); resolve(img) }
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('图片解码失败，请更换有效图片')) }
    img.src = url
  })
}

function renderJpeg(img, w, h, quality) {
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('浏览器不支持图片压缩处理')
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, w, h)
  ctx.drawImage(img, 0, 0, w, h)
  return canvas.toDataURL('image/jpeg', quality)
}

// 将图片 File 压缩至长边 <= 960px、JPEG quality=0.76（必要时降档至 <= 180KB），输出 dataUrl
export async function compressPhoto(file, { maxSide = 960, quality = 0.76, maxBytes = 180 * 1024 } = {}) {
  if (!file || typeof file.type !== 'string' || !file.type.startsWith('image/')) {
    throw new Error('仅支持压缩图片文件')
  }
  const img = await loadImageFile(file)
  const srcW = img.naturalWidth || img.width || 1
  const srcH = img.naturalHeight || img.height || 1
  const initScale = Math.min(1, maxSide / Math.max(srcW, srcH))
  let w = Math.max(1, Math.round(srcW * initScale))
  let h = Math.max(1, Math.round(srcH * initScale))

  let dataUrl = renderJpeg(img, w, h, quality)
  if (dataUrlBytes(dataUrl) <= maxBytes) return dataUrl

  const qualities = [0.66, 0.56, 0.46, 0.36].filter(q => q < quality)
  for (const q of qualities) {
    dataUrl = renderJpeg(img, w, h, q)
    if (dataUrlBytes(dataUrl) <= maxBytes) return dataUrl
  }

  for (let step = 0; step < 4 && Math.max(w, h) > 320; step++) {
    w = Math.max(1, Math.round(w * 0.8))
    h = Math.max(1, Math.round(h * 0.8))
    for (const q of [0.56, 0.42]) {
      dataUrl = renderJpeg(img, w, h, q)
      if (dataUrlBytes(dataUrl) <= maxBytes) return dataUrl
    }
  }
  return dataUrl
}

export function useOpen(fn, deps = []) {
  const [st, set] = useState({ data: null, loading: true, error: null })
  useEffect(() => {
    let alive = true
    set(s => ({ ...s, loading: true }))
    fn().then(d => alive && set({ data: d, loading: false, error: null }))
      .catch(e => alive && set({ data: null, loading: false, error: e.message }))
    return () => { alive = false }
    // eslint-disable-next-line
  }, deps)
  return st
}

// 校验规则与后端 ext_public.go 保持一致
export const PHONE_RE = /^1[3-9]\d{9}$/
export const NAME_RE = /^[\p{Script=Han}A-Za-z·]{1,20}$/u
export const PHONE4_RE = /^\d{4}$/
export const codeRe = prefix => new RegExp(`^${prefix}\\d{12}$`)
export const len = s => [...(s || '')].length

const p2 = n => String(n).padStart(2, '0')
export function tsFmt(t, mode = 'full') {
  if (!t) return '--'
  const d = new Date(t)
  if (isNaN(d) || d.getFullYear() < 1971) return '--'
  const date = `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}`, hm = `${p2(d.getHours())}:${p2(d.getMinutes())}`
  if (mode === 'date') return date
  if (mode === 'hm') return hm
  return `${date} ${hm}`
}
const WEEK = '日一二三四五六'
export const weekday = t => { const d = new Date(t); return isNaN(d) ? '' : '周' + WEEK[d.getDay()] }
