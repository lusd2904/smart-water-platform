import React, { useEffect, useState } from 'react'
import { http } from '../../../api'
import { useApp } from '../../../ctx'
import { fmt } from '../../../components/ui'
import { HudDeepLink } from '../../../components/hud'
import { balanceFallback } from './models'
import { loadBalance } from './loadBalance'
import './pro.css'

export default function WaterBalance({ regionId, summary, plants }) {
  const { ver } = useApp()
  const key = String(ver) + '/' + String(regionId)
  const [result, setResult] = useState({})
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (regionId == null) return
    let alive = true
    const controller = new AbortController()
    loadBalance((path, config) => http.get(path, config), regionId, controller.signal)
      .then(data => { if (alive) setResult({ key, ...data }) })
      .catch(error => { if (alive) setResult({ key, state: 'error', error: error.message }) })
    return () => { alive = false; controller.abort() }
  }, [key, retry, regionId])
  const current = result.key === key ? result : {}
  const b = current.state === 'fallback' ? balanceFallback(summary, plants, current.supply) : current.balance || {}
  const unitFor = field => b.units?.[field] || b.unit || '—'
  const residual = fields => fields.every(field => b[field] != null)
    && fields.every(field => unitFor(field) === unitFor(fields[0]))
    ? fields.slice(1).reduce((value, field) => value - b[field], b[fields[0]]) : null
  const supplyResidual = residual(['supply', 'legal', 'gap'])
  const dischargeResidual = residual(['treatment', 'reuse', 'discharge', 'selfUse'])
  const amount = value => value == null || !Number.isFinite(value) ? '—' : fmt(value, 2)
  const sourceLabel = source => ({ estimated: '估算口径', demo: '演示数据', real: '实测来源' })[source] || source || '来源待确认'
  const status = current.state === 'fallback' ? '聚合推算'
    : current.state === 'error' ? '读取失败'
      : current.state === 'ready' ? sourceLabel(b.source)
        : regionId == null ? '暂无区域' : '读取中…'
  const nodes = [
    { title: '总供水量', path: '/supply/overview', rows: [['供水', 'supply']] },
    { title: '产销差 / 合法用水', path: '/supply/leak', rows: [['产销差', 'gap'], ['合法用水', 'legal']] },
    { title: '污水收集与处理', path: '/drainage/network', rows: [['收集', 'collection'], ['处理', 'treatment']] },
    { title: '再生回用 / 尾水排放', path: '/wwtp/production', rows: [['回用', 'reuse'], ['排放', 'discharge']] },
  ]
  const periodRange = b.periodRange?.from && b.periodRange?.to ? b.periodRange.from + ' 至 ' + b.periodRange.to : b.period
  const note = b.note || '供水侧：总供水 = 合法用水 + 产销差；处理侧：处理 = 回用 + 排放 + 厂内用水等。缺项不强制配平。'
  return <section className="pro-water-balance" aria-label="区域水量平衡闭环" style={{ maxWidth: '100%', boxSizing: 'border-box', overflow: 'hidden' }}>
    <div className="pro-balance-head" style={{ flexWrap: 'nowrap' }}>
      <b style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={periodRange}>区域水量平衡闭环 <small>{summary?.name} · {b.period || '待取数'}</small></b>
      <span className={current.state === 'fallback' || ['estimated', 'demo'].includes(b.source) ? 'estimated' : ''} title={b.source ? '来源：' + b.source : status} style={{ flexShrink: 0 }}>{status}</span>
    </div>
    {current.state === 'error' ? <div className="pro-note" role="alert">{current.error}<button className="hud-btn sm" onClick={() => setRetry(v => v + 1)}>重试</button></div> : <>
      <div className="pro-balance-flow" style={{ alignItems: 'stretch' }}>{nodes.map((x, i) => <React.Fragment key={x.title}>
        <div className="pro-balance-node">
          <div className="pro-balance-node-head" style={{ overflow: 'hidden' }}><small>0{i + 1}</small><HudDeepLink inline to={x.path} params={{ regionId }}>{x.title}</HudDeepLink></div>
          {x.rows.map(([label, field]) => <div className="pro-balance-reading" key={field} style={{ flexWrap: 'wrap' }}>
            <span title={sourceLabel(b.sources?.[field])}>{label}</span>
            <strong title={[sourceLabel(b.sources?.[field]), b.basis?.[field]].filter(Boolean).join(' · ')} style={{ minWidth: 0, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{amount(b[field])}<em>{unitFor(field)}</em></strong>
          </div>)}
        </div>
        {i < nodes.length - 1 && <i className="pro-balance-arrow" style={{ alignSelf: 'center' }}>→</i>}
      </React.Fragment>)}</div>
      <div className="pro-balance-return" style={{ display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 4 }}>↶ 再生回用返回城市用水端
        <span style={{ float: 'none' }}>供水侧差额 {amount(supplyResidual)} {unitFor('supply')} · 处理侧差额 {amount(dischargeResidual)} {unitFor('treatment')}</span>
      </div>
      <div className="pro-note" title={note} style={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' }}>{note}</div>
    </>}
  </section>
}
