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
