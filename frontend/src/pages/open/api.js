// 公众服务免登录接口（/api/open/*，T19）：原生 fetch，不携带 token / 组织头 / Cookie
import { useEffect, useState } from 'react'

const BASE = '/api/open'

async function req(path, { method = 'GET', params, body } = {}) {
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
  sessions: () => req('/sessions'),
  book: body => req('/bookings', { method: 'POST', body }),
  bookQuery: (code, phone4) => req('/bookings/query', { params: { code, phone4 } }),
  complain: body => req('/complaints', { method: 'POST', body }),
  complainQuery: (code, phone4) => req('/complaints/query', { params: { code, phone4 } }),
  science: category => req('/science', { params: { category } }),
  scienceOne: id => req(`/science/${encodeURIComponent(id)}`),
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
