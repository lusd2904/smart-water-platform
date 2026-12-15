// 厂站网调度（T25 2a）：真实地理 Map3D，左栏约束，右栏草稿与指令，底栏水量平衡。
import React, { forwardRef, lazy, Suspense, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudSeg } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { NET_COLOR } from './common'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { useDispatchData } from './dispatch/useDispatchData'
import { useDispatchMap } from './dispatch/useDispatchMap'
import PumpLabels from './dispatch/PumpLabels'
import { sid, traceChain } from './dispatch/normalize'
import LeftColumn from './dispatch/LeftColumn'
import RightColumn from './dispatch/RightColumn'
import BottomBar from './dispatch/BottomBar'
import './drainage.css'
import './drainage-hud.css'
import './dispatch3d/dispatch3d.css'

const DispatchSandtable3D = lazy(() => import('./dispatch3d/DispatchSandtable3D'))

const DispatchGISStage = forwardRef(function DispatchGISStage({ view, net, show, rainMode, sel, chain, onSelect }, ref) {
  const m = useMap3D({ zoom: 11, onViewport: net.load })
  const landmarkRef = useRef(null)
  useImperativeHandle(ref, () => ({ flyTo: (...args) => m.flyTo(...args) }), [m.flyTo])
  useDispatchMap(m, { view, lines: net.geo?.lines, show, rainMode, sel, chain, onSelect })
  useEffect(() => {
    if (!m.ready || !m.map || !m.ml) return
    applyCity3DStyle(m.map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(m.map, m.ml, 'drainage-dispatch-landmarks', { items: [], lowEnd: m.lowEnd })
    return () => { landmarkRef.current?.remove(); landmarkRef.current = null }
  }, [m.ready, m.map, m.ml])
  useEffect(() => {
    if (!landmarkRef.current) return
    const plants = (view.plants || []).filter(p => p.lng != null && p.lat != null).map(p => ({ ...p, kind: 'wwtp', state: p.status || 'normal', name: p.short || p.name }))
    const pumps = [...(view.pumps || []), ...(view.storages || [])].filter(p => p.lng != null && p.lat != null).map(p => ({ ...p, kind: 'pump', state: p.status || 'normal' }))
    landmarkRef.current.update([...plants, ...pumps])
  }, [m.ready, view.plants, view.pumps, view.storages])
  return <Map3D m={m} right={468} bottom={210}><PumpLabels map={m.map} ready={m.ready} pumps={view.pumps} visible={show.pump} /></Map3D>
})

const SHOW0 = { net: true, WS: true, YS: true, zone: true, plant: true, pump: true, storage: true, cso: true, link: true, arrow: true, rain: true }
const TOGGLES = [
  ['net', '干管'], ['WS', '污水'], ['YS', '雨水'], ['zone', '片区'], ['plant', '厂负荷'],
  ['pump', '泵站'], ['storage', '调蓄'], ['cso', '溢流口'], ['link', '拓扑连通'], ['arrow', '调水'], ['rain', '雨量'],
]

export default function Dispatch() {
  const data = useDispatchData()
  const { net, topo, view } = data
  const gisRef = useRef(null)
  const [show, setShow] = useState(SHOW0)
  const [rainMode, setRainMode] = useState('f6')
  const [sel, setSel] = useState(null)
  const [stageMode, setStageMode] = useState('gis')
  const chain = useMemo(() => traceChain(view.nodes, view.edges, sel), [view.nodes, view.edges, sel])
  const onSelect = (next, fly) => {
    if (!next) { setSel(null); return }
    const off = sel && sel.kind === next.kind && sid(sel.id) === sid(next.id)
    setSel(off ? null : next)
    if (!off && fly && next.lng != null && next.lat != null) gisRef.current?.flyTo([next.lng, next.lat], 13)
  }

  const info = net.info
  const rainN = (view.rainPoints || []).filter(p => (rainMode === 'p1' ? p.w1 : p.w6) != null).length
  if (stageMode === '3d') return <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="drh-3d-loading">厂站网河 3D 沙盘加载中…</div>}><DispatchSandtable3D plants={view.plants} pumps={view.pumps} storages={view.storages} csos={view.csos} selected={sel} onSelect={next => onSelect(next, false)} /></Suspense>
    <button type="button" className="hud-btn" style={{ position: 'fixed', top: 76, left: 24, zIndex: 40, pointerEvents: 'auto' }} onClick={() => setStageMode('gis')}>🗺️ 返回 GIS 调度图</button>
  </div>

  return <HudStage bg={<DispatchGISStage ref={gisRef} view={view} net={net} show={show} rainMode={rainMode} sel={sel} chain={chain} onSelect={onSelect} />}>
    <HudCols width={410}
      left={<LeftColumn ov={data.ov} plants={view.plants} pumps={view.pumps} sel={sel} onPick={onSelect} />}
      right={<RightColumn ov={data.ov} chain={chain} sel={sel} onPick={onSelect} />} />
    <div className="drh-topbar">
      <div className="drh-float">
        <div className="row drh-stage-switch" role="group" aria-label="调度舞台">
          <button type="button" aria-pressed={stageMode === 'gis'} onClick={() => setStageMode('gis')}>GIS 调度图</button>
          <button type="button" onClick={() => setStageMode('3d')}>厂站网河 3D 沙盘</button>
        </div>
        <div className="row">
          {TOGGLES.map(([k, n]) => <label key={k} className="drh-chk"><input type="checkbox" checked={!!show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}
        </div>
        <div className="row">
          <span className="t-muted">雨量热力</span>
          <HudSeg items={[{ k: 'f6', t: '未来 6 h' }, { k: 'p1', t: '过去 1 h' }]} value={rainMode} onChange={setRainMode} />
          <span>{rainN ? <>有权重站点 <b className="num t-cyan">{rainN}</b></> : '当前口径暂无雨量站点'}</span>
          <span className="t-muted">z <b className="num">{fmt(info.z, 1)}</b> · 管径≥DN{info.minD} · 干管 <b className="num">{fmt(info.n, 0)}</b>{info.trunc ? '（已截断）' : ''}{info.loading ? ' · 加载中' : ''}</span>
        </div>
        <div className="row">
          <span className="drh-lg"><i style={{ background: NET_COLOR.WS }} />污水</span>
          <span className="drh-lg"><i style={{ background: NET_COLOR.YS }} />雨水</span>
          <span className="drh-lg"><i style={{ background: NET_COLOR.HL }} />合流</span>
          <span className="drh-lg"><i style={{ background: '#2ee6a6' }} />负荷余量足</span>
          <span className="drh-lg"><i style={{ background: '#ff4d4f' }} />余量不足 / 到警戒 / 溢流中</span>
          <span className="drh-lg"><i style={{ background: '#ffd666' }} />拓扑连通</span>
          <span className="drh-lg"><i style={{ background: '#3ff2ff' }} />调水</span>
          <span className="t-muted">柱高：厂=负荷率，调蓄=可用容积率 · 泵旁数字=运行泵数</span>
        </div>
        {(topo.data?.note || topo.error) && <div className="drh-note">{topo.error ? `拓扑 ${topo.error}` : topo.data.note}</div>}
        {topo.data?.interplant?.note && <div className="drh-note">厂间互联：{topo.data.interplant.note}</div>}
        {!!view.unlinked?.length && <div className="t-muted">未关联 {view.unlinked.length}：{view.unlinked.slice(0, 8).map(u => u.name).join('、')}{view.unlinked.length > 8 ? '…' : ''}。没有台账的边不画。</div>}
      </div>
    </div>
    <BottomBar bal={data.bal} inflowFallback={data.ov.data?.inflow72} />
  </HudStage>
}
