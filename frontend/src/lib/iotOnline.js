// 驾驶舱监测点在线率的统一入口。页面自己切到这个函数之前，仍用各自的算法。
import { useEffect, useState } from 'react'
import { http } from '../api'

export function fetchIotOnline(params = {}) {
  return http.get('/iot/overview', { params }).then(data => ({
    onlineRate: data?.onlineRate ?? null,
    arrivalRate: data?.arrivalRate ?? null,
    validRate: data?.validRate ?? null,
    online: data?.online ?? 0,
    devices: data?.devices ?? 0,
    basis: data?.basis || null,
    byCategory: data?.byCategory || [],
    raw: data,
  }))
}

export function useIotOnline(params = {}) {
  const key = JSON.stringify(params || {})
  const [st, setSt] = useState({ data: null, loading: true, error: null })
  useEffect(() => {
    let alive = true
    setSt(s => ({ ...s, loading: true, error: null }))
    fetchIotOnline(params)
      .then(data => { if (alive) setSt({ data, loading: false, error: null }) })
      .catch(e => { if (alive) setSt({ data: null, loading: false, error: e.message || '读取在线率失败' }) })
    return () => { alive = false }
    // params 用稳定的 key 比较，避免调用方每次传入新对象就重复请求
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return st
}

// 按板块取在线率。cat 为空取全量；cat 指定但该板块没有设备时返回 null，由页面回退原口径。
export function iotPick(d, cat) {
  if (!d) return null
  const g = cat ? (d.byCategory || []).find(x => x.k === cat && x.devices > 0) : null
  if (cat && !g) return null
  const devices = g ? g.devices : d.devices
  if (!devices) return null
  return { online: g ? g.online : d.online, devices, rate: g ? g.onlineRate : d.onlineRate, cat: g ? g.k : '' }
}
