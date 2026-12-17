// 厂站网调度（T25 2a + T28-54）：真实地理 Map3D / 全流程 3D 沙盘，悬浮 HUD 视野优化与 6 档暴雨情景隔离推演。
import React, { forwardRef, lazy, Suspense, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudSeg, HudTag, CaliberPopover } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { useStormSim } from '../../components/twin3d/stormSim'
import { NET_COLOR } from './common'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { useDispatchData } from './dispatch/useDispatchData'
import { useDispatchMap } from './dispatch/useDispatchMap'
import PumpLabels from './dispatch/PumpLabels'
import { sid, traceChain } from './dispatch/normalize'
import LeftColumn from './dispatch/LeftColumn'
import RightColumn from './dispatch/RightColumn'
import BottomBar from './dispatch/BottomBar'
import DispatchMetaPanel from './dispatch/DispatchMetaPanel'
import './drainage.css'
import './drainage-hud.css'
import './dispatch3d/dispatch3d.css'

const DispatchSandtable3D = lazy(() => import('./dispatch3d/DispatchSandtable3D'))

const STORM_TIERS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0, preset: 'clear' },
  { key: 'light', label: '小雨', rainMmH: 8, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5, preset: 'moderate' },
  { key: 'heavyRain', label: '大雨', rainMmH: 35, durationH: 2.5 },
  { key: 'heavy', label: '大暴雨', rainMmH: 50, durationH: 3.0, preset: 'heavy' },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5, preset: 'extreme' },
]

const RISK_LABEL = { normal: '正常', warn: '警戒', high: '高满管', critical: '满管溢流' }
const RISK_COLOR = { normal: 'green', warn: 'yellow', high: 'orange', critical: 'red' }

function activeStormTier(state) {
  const rain = Number(state?.rainMmH) || 0
  if (rain <= 0 && !state?.playing && (!state?.durationH || state.durationH <= 0)) return STORM_TIERS[0]
  if (rain >= 70) return STORM_TIERS[5]
  if (rain >= 45) return STORM_TIERS[4]
  if (rain >= 25) return STORM_TIERS[3]
  if (rain >= 14) return STORM_TIERS[2]
  if (rain > 0) return STORM_TIERS[1]
  return STORM_TIERS[0]
}

function StormSimLinkageCard({ storm }) {
  const { state, hydraulics, setPreset, setParams, togglePlay } = storm
  const tier = activeStormTier(state)
  const active = Boolean(state.playing || state.rainMmH > 0 || state.durationH > 0 || (state.preset && state.preset !== 'clear'))
  const pipePct = Math.round((hydraulics?.pipe?.fillRatio || 0) * 100)
  const pumpPct = Math.round((hydraulics?.pump?.activePumpRatio || 0) * 100)
  const boostPct = Math.round(hydraulics?.dispatch?.plantLoadBoostPct || 0)
  const transferOn = Boolean(hydraulics?.dispatch?.transferActive)
  const risk = hydraulics?.pipe?.surchargeRisk || 'normal'
  const pickTier = item => (item.preset ? setPreset(item.preset) : setParams({ rainMmH: item.rainMmH, durationH: item.durationH }))

  return <section aria-label="暴雨情景推演" className={`drh-storm-card${active ? ' is-active' : ''}`}>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
      <span style={{ fontSize: 12, fontWeight: 600, color: active ? '#fde68a' : '#e0f2fe', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
        暴雨情景推演
      </span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flex: 'none' }}>
        <HudTag c={active ? 'amber' : 'gray'}>{active ? `${tier.label} · ${Math.round(state.rainMmH)}mm/h` : '晴天待命'}</HudTag>
        <CaliberPopover label="口径" title="本地暴雨情景推演说明" tone={active ? 'warn' : 'muted'} width={310}>
          <div className="drh-caliber-pop-block">
            <b>情景隔离声明</b>
            <p>本地暴雨情景推演（非实测/非远控），用于雨前负荷与泵站余量预演，与真实库监测、调度指令及预案口径严格隔离。</p>
          </div>
        </CaliberPopover>
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={togglePlay} aria-pressed={state.playing}>
          {state.playing ? '暂停' : '演进'}
        </button>
      </div>
    </div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(6, minmax(0, 1fr))', gap: 4 }} role="group" aria-label="6 档暴雨情景切换">
      {STORM_TIERS.map(item => {
        const on = tier.key === item.key && (item.key !== 'clear' || !active)
        return <button key={item.key} type="button" onClick={() => pickTier(item)} aria-pressed={on} style={{
          height: 23, padding: '0 2px', borderRadius: 5, fontSize: 11, cursor: 'pointer', whiteSpace: 'nowrap',
          border: on ? '1px solid rgba(251, 191, 36, 0.7)' : '1px solid rgba(148, 195, 240, 0.18)',
          background: on ? 'rgba(217, 119, 6, 0.34)' : 'rgba(15, 34, 62, 0.68)',
          color: on ? '#fef3c7' : '#b7cde3',
        }}>{item.label}</button>
      })}
    </div>
    {active && <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: '5px 10px', padding: '6px 8px', borderRadius: 7, background: 'rgba(4, 14, 28, 0.68)', border: '1px solid rgba(251, 191, 36, 0.2)' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>厂进水增幅</span>
          <b className="num" style={{ color: boostPct >= 25 ? '#fb923c' : '#7dd3fc' }}>+{boostPct}%</b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>管网充盈度</span>
          <b className="num" style={{ color: risk === 'critical' || risk === 'high' ? '#f87171' : '#34d399' }}>
            {pipePct}% <small style={{ fontWeight: 400, fontSize: 10 }}>({RISK_LABEL[risk]})</small>
          </b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>建议开泵</span>
          <b className="num" style={{ color: '#5eead4' }}>{pumpPct}% <small style={{ fontWeight: 400, fontSize: 10, color: '#9ab4cf' }}>+{hydraulics.pump.wetwellRiseM.toFixed(1)}m</small></b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>跨厂调水态势</span>
          <HudTag c={transferOn ? 'orange' : RISK_COLOR[risk] === 'green' ? 'cyan' : 'yellow'}>{transferOn ? '已激活·跨厂分流' : '待命'}</HudTag>
        </div>
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 10.5, color: '#d6be8a', gap: 6 }}>
        <span>模拟历时 {state.durationH.toFixed(1)}h · 非真实监测与预案状态</span>
        <button type="button" className="hud-btn ghost sm" style={{ height: 20, padding: '0 6px', fontSize: 10.5 }} onClick={() => setPreset('clear')}>复位</button>
      </div>
    </>}
  </section>
}

const DispatchGISStage = forwardRef(function DispatchGISStage({ view, net, show, rainMode, sel, chain, onSelect, ctlRight = 404, ctlBottom = 210 }, ref) {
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
  return <Map3D m={m} right={ctlRight} bottom={ctlBottom} className="drh-safe-map"><PumpLabels map={m.map} ready={m.ready} pumps={view.pumps} visible={show.pump} /></Map3D>
})

const SHOW0 = { net: true, WS: true, YS: true, zone: true, plant: true, pump: true, storage: true, cso: true, link: true, arrow: true, rain: true }
const TOGGLES = [
  ['net', '干管'], ['WS', '污水'], ['YS', '雨水'], ['zone', '片区'], ['plant', '厂负荷'],
  ['pump', '泵站'], ['storage', '调蓄'], ['cso', '溢流口'], ['link', '拓扑连通'], ['arrow', '调水'], ['rain', '雨量'],
]
const COL_WIDTH = 376

export default function Dispatch() {
  const data = useDispatchData()
  const { net, topo, view } = data
  const storm = useStormSim()
  const gisRef = useRef(null)
  const [show, setShow] = useState(SHOW0)
  const [rainMode, setRainMode] = useState('f6')
  const [sel, setSel] = useState(null)
  const [stageMode, setStageMode] = useState('gis')
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [layersOpen, setLayersOpen] = useState(false)
  const [bottomOpen, setBottomOpen] = useState(true)

  const chain = useMemo(() => traceChain(view.nodes, view.edges, sel), [view.nodes, view.edges, sel])
  const onSelect = (next, fly) => {
    if (!next) { setSel(null); return }
    const off = sel && sel.kind === next.kind && sid(sel.id) === sid(next.id)
    setSel(off ? null : next)
    if (!off && fly && next.lng != null && next.lat != null) gisRef.current?.flyTo([next.lng, next.lat], 13)
  }

  const info = net.info
  const rainN = (view.rainPoints || []).filter(p => (rainMode === 'p1' ? p.w1 : p.w6) != null).length
  const leftCols = <LeftColumn ov={data.ov} plants={view.plants} pumps={view.pumps} sel={sel} onPick={next => onSelect(next, stageMode === 'gis')} />
  const rightCols = <>
    <DispatchMetaPanel plants={view.plants} constraints={data.ov.data?.constraintCheck} overview={data.ov.data} />
    <StormSimLinkageCard storm={storm} />
    <RightColumn ov={data.ov} chain={chain} sel={sel} onPick={next => onSelect(next, stageMode === 'gis')} />
  </>

  const topoPopover = (topo.data?.note || topo.error || topo.data?.interplant?.note || view.unlinked?.length) ? (
    <CaliberPopover
      label="拓扑口径"
      title="厂站网河连通关系与数据说明"
      badge={topo.error ? '异常' : topo.data?.interplant?.available ? `${topo.data.interplant.count ?? 0}条互联` : '无跨厂边'}
      tone={topo.error ? 'warn' : 'info'}
      width={420}
    >
      {(topo.data?.note || topo.error) && (
        <div className="drh-caliber-pop-block">
          <b>连通关系口径</b>
          <p>{topo.error ? `拓扑加载异常：${topo.error}` : topo.data.note}</p>
        </div>
      )}
      {topo.data?.interplant?.note && (
        <div className="drh-caliber-pop-block">
          <b>厂间互联状态</b>
          <p>{topo.data.interplant.note}</p>
        </div>
      )}
      {!!view.unlinked?.length && (
        <div className="drh-caliber-pop-block">
          <b>未关联设施（{view.unlinked.length}）</b>
          <p>{view.unlinked.slice(0, 8).map(u => u.name).join('、')}{view.unlinked.length > 8 ? '…' : ''}。缺少管段台账时不绘制虚构连线。</p>
        </div>
      )}
    </CaliberPopover>
  ) : null

  if (stageMode === '3d') {
    return <div className="drh-dispatch-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, display: 'flex', gap: 12, minHeight: 0, minWidth: 0, pointerEvents: 'none' }}>
      {panelsOpen && <aside aria-label="调度左侧约束与导览面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>
        <HudPanel title="全流程 3D 沙盘导览" icon="layers" style={{ flex: 'none' }} ext={topoPopover}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 5, fontSize: 11.5, color: 'var(--hud-t2)', lineHeight: 1.45 }}>
            <div><b className="t-cyan">写实污水厂群</b>：粗格栅/AAO生化池/双二沉池刮泥桥，色阶反映负荷率</div>
            <div><b className="t-aqua">泵站与调蓄池</b>：半剖湿井液位与 4 台潜污泵、四格调蓄实时蓄水量</div>
            <div><b style={{ color: '#ffd666' }}>街道与地下干管</b>：城市路面雨污水双干管流向及「厂间转输」调水飞线</div>
            <div><b className="t-danger">排口拍门与河道</b>：可开合箱涵拍门与 CSO 溢流羽流；支持 6 档暴雨联动</div>
          </div>
        </HudPanel>
        {leftCols}
      </aside>}
      <div style={{ flex: 1, minWidth: 0, minHeight: 0, position: 'relative', borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)', pointerEvents: 'auto' }}>
        <Suspense fallback={<div className="drh-3d-loading">厂站网河 3D 沙盘加载中…</div>}>
          <DispatchSandtable3D plants={view.plants} pumps={view.pumps} storages={view.storages} csos={view.csos} selected={sel} onSelect={next => onSelect(next, false)} />
        </Suspense>
        <div style={{ position: 'absolute', top: 52, left: 12, zIndex: 10, display: 'flex', gap: 8, alignItems: 'center', pointerEvents: 'auto' }}>
          <button type="button" className="hud-btn sm" onClick={() => setStageMode('gis')}>🗺️ 返回 GIS 调度图</button>
          <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}>
            {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
          </button>
        </div>
      </div>
      {panelsOpen && <aside aria-label="调度右侧推演与指令面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>
        {rightCols}
      </aside>}
    </div>
  }

  return <HudStage bg={<DispatchGISStage ref={gisRef} view={view} net={net} show={show} rainMode={rainMode} sel={sel} chain={chain} onSelect={onSelect} ctlRight={panelsOpen ? COL_WIDTH + 18 : 24} ctlBottom={bottomOpen ? 210 : 72} />}>
    <HudCols key={panelsOpen ? 'open' : 'closed'} width={COL_WIDTH}
      left={panelsOpen ? leftCols : null}
      right={panelsOpen ? rightCols : null} />
    <div className="drh-topbar drh-dispatch-responsive" style={{ left: panelsOpen ? COL_WIDTH + 14 : 14, right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
      <div className="drh-float" style={{ padding: '6px 10px', gap: 5 }}>
        <div className="row" style={{ gap: 8, justifyContent: 'space-between' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <div className="row drh-stage-switch" role="group" aria-label="调度舞台">
              <button type="button" aria-pressed={stageMode === 'gis'} onClick={() => setStageMode('gis')}>GIS 调度图</button>
              <button type="button" onClick={() => setStageMode('3d')}>厂站网河 3D 沙盘</button>
            </div>
            <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}>
              {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
            </button>
            <button type="button" className="hud-btn ghost sm" onClick={() => setBottomOpen(v => !v)} aria-pressed={bottomOpen}>
              {bottomOpen ? '收起底栏' : '展开底栏'}
            </button>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span className="t-muted">雨量</span>
            <HudSeg items={[{ k: 'f6', t: '未来6h' }, { k: 'p1', t: '过去1h' }]} value={rainMode} onChange={setRainMode} />
            <span style={{ fontVariantNumeric: 'tabular-nums' }}>{rainN ? <>站点 <b className="num t-cyan">{rainN}</b></> : '暂无雨量站'}</span>
            <span className="t-muted" style={{ fontVariantNumeric: 'tabular-nums' }}>≥DN{info.minD} · <b className="num">{fmt(info.n, 0)}</b>段{info.trunc ? '(截断)' : ''}{info.loading ? ' · 加载中' : ''}</span>
            {topoPopover}
            <button type="button" className="hud-btn ghost sm" data-testid="map-legend" onClick={() => setLayersOpen(v => !v)} aria-expanded={layersOpen}>
              {layersOpen ? '收起图层图例 ▴' : '图层与图例 ▾'}
            </button>
          </div>
        </div>
        {layersOpen && <>
          <div className="row" style={{ paddingTop: 4, borderTop: '1px solid rgba(148,195,240,.12)' }}>
            {TOGGLES.map(([k, n]) => <label key={k} className="drh-chk"><input type="checkbox" checked={!!show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}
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
        </>}
      </div>
    </div>
    {bottomOpen && <BottomBar bal={data.bal} inflowFallback={data.ov.data?.inflow72} />}
  </HudStage>
}
