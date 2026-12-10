// 调度页取数：总览 / 拓扑 / 水量平衡 / 片区 / 干管视窗。单接口失败不影响其他块。
import { useEffect, useMemo, useState } from 'react'
import { dapi } from '../api'
import { useNetLines } from '../geo3d'
import { emptyBalance, emptyOverview, emptyTopology, joinView, normalizeBalance, normalizeOverview, normalizeTopology } from './normalize'

function useGet(load, normalize, empty) {
  const [st, setSt] = useState({ data: null, error: null, loading: true })
  useEffect(() => {
    let alive = true
    load().then(d => { if (alive) setSt({ data: normalize(d), error: null, loading: false }) })
      .catch(e => { if (alive) setSt({ data: empty(), error: e.message || '请求失败', loading: false }) })
    return () => { alive = false }
  }, [load, normalize, empty])
  return st
}

export function useDispatchData() {
  const net = useNetLines()
  const ov = useGet(dapi.dispatchOverview, normalizeOverview, emptyOverview)
  const topo = useGet(dapi.dispatchTopology, normalizeTopology, emptyTopology)
  const bal = useGet(dapi.dispatchBalance, normalizeBalance, emptyBalance)
  const [zones, setZones] = useState({ list: [], error: null, loading: true })
  useEffect(() => {
    let alive = true
    dapi.zonesAgg().then(d => { if (alive) setZones({ list: Array.isArray(d) ? d : [], error: null, loading: false }) })
      .catch(e => { if (alive) setZones({ list: [], error: e.message || '请求失败', loading: false }) })
    return () => { alive = false }
  }, [])
  const view = useMemo(() => joinView(ov.data, topo.data, zones.list, net.geo), [ov.data, topo.data, zones.list, net.geo])
  return { net, ov, topo, bal, zones, view }
}
