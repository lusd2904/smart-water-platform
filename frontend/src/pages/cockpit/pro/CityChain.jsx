import React from 'react'
import { fmt } from '../../../components/ui'
import { number, sumKnown } from './models'
import PlantDrill from './PlantDrill'
import './pro.css'

const LAYERS = [
  ['source', '水源'], ['plant', '水厂'],
  ['ring', '供水环网'], ['drain', '排水分区'],
  ['wwtp', '污水厂'], ['water', '受纳水体'],
]
const show = (value, digits = 1) => number(value) == null ? '—' : fmt(value, digits)
export default function CityChain({ counts, supply, raw, network, regions, summary, rivers, active, onSelect, onFocusHub, error, sandtable }) {
  const capacity = sumKnown((regions || []).map(r => r.capacity))
  const treated = sumKnown((regions || []).map(r => r.inflowYesterday))
  const rawKpi = raw?.kpi || {}
  const supplyKpi = supply?.kpi || {}
  const metrics = {
    source: [['取水许可使用', rawKpi.quotaPct, '%'], ['年内剩余额度', rawKpi.remainWanM3, '万m³']],
    plant: [['制水负荷', supplyKpi.loadRate, '%'], ['设计规模', supplyKpi.capacity, '万m³/d']],
    ring: [['产销差', supplyKpi.nrw, '%'], ['压力合格', network?.kpi?.pressRate, '%']],
    drain: [['高风险分区', summary ? (summary.zones || []).filter(z => z.grade === '高').length : null, '个'], ['泵站 / 调蓄', counts?.pump, '座泵站']],
    wwtp: [['昨日处理负荷', capacity > 0 && treated != null ? treated / capacity * 100 : null, '%'], ['昨日处理', treated, '万m³']],
    water: [['河道断面', counts?.river, '个'], ['排放接口', counts?.outfall, '处排口']],
  }
  const hubs = {
    source: raw?.sources || [], plant: raw?.plants || [], ring: supply?.dmaPoints || [],
    drain: summary?.zones || [], wwtp: summary?.plants || [], water: rivers || [],
  }
  const selected = LAYERS.find(layer => layer[0] === active) || LAYERS[3]
  const load = metrics[active]?.[0]?.[1]
  return <section className="pro-city-chain" aria-label="城市水循环六层主题">
    <div className="pro-chain-head"><b>城市水循环 · 六层主题</b><small>01—06</small></div>
    <div className="pro-city-tabs" role="tablist" aria-label="水循环主题">{LAYERS.map(([key, label], i) => <button role="tab" aria-selected={key === active} key={key} onClick={() => onSelect(key)}><small>0{i + 1}</small>{label}</button>)}</div>
    <div className="pro-city-load"><div className="pro-toolbar"><b>{selected[1]} · 全链负载透视</b></div>
      <div className="pro-city-metrics">{(metrics[active] || []).map(([name, value, unit]) => <div key={name}><span>{name}</span><strong>{show(value)}<small>{unit}</small></strong></div>)}</div>
      {['source', 'plant', 'ring', 'wwtp'].includes(active) && <div className="pro-load-track"><i style={{ width: Math.max(0, Math.min(100, number(load) || 0)) + '%' }} /></div>}
    </div>
    <div className="pro-city-hubs">
      <span>重点枢纽</span>
      {(hubs[active] || []).slice(0, 3).map(p => (
        active === 'wwtp'
          ? <PlantDrill key={p.id} plantId={p.id} onSelect={onFocusHub ? () => onFocusHub(active, p) : undefined}>{p.shortName || p.name}</PlantDrill>
          : typeof onFocusHub === 'function'
            ? <button key={p.id} type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 10 }} onClick={() => onFocusHub(active, p)}>{p.shortName || p.name}</button>
            : <span key={p.id} style={{ display: 'inline-flex', alignItems: 'center', padding: '1px 7px', borderRadius: 4, border: '1px solid rgba(87,157,205,.25)', background: 'rgba(19,60,91,.32)', color: '#c8e4fa', fontSize: 10, lineHeight: 1.5 }}>{p.shortName || p.name}</span>
      ))}
      {!hubs[active]?.length && <small>当前范围暂无枢纽数据</small>}
    </div>
    <div className="pro-note">{error || (sandtable ? '六层经营透视；沙盘保留厂站与风险片区空间示意。' : '主题切换联动地图要素；运行量与演示资产沿用各板块接口口径。')}</div>
  </section>
}
