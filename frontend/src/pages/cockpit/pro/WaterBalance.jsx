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
  const supplyResidual = [b.supply, b.legal, b.gap].every(v => v != null) ? b.supply - b.legal - b.gap : null
  const dischargeResidual = [b.treatment, b.reuse, b.discharge, b.selfUse].every(v => v != null) ? b.treatment - b.reuse - b.discharge - b.selfUse : null
  const amount = value => value == null ? '—' : fmt(value, 2)
  const nodes = [
    { title: '总供水量', path: '/supply/overview', rows: [['供水', b.supply]] },
    { title: '产销差 / 合法用水', path: '/supply/leak', rows: [['产销差', b.gap], ['合法用水', b.legal]] },
    { title: '污水收集与处理', path: '/drainage/network', rows: [['收集', b.collection], ['处理', b.treatment]] },
    { title: '再生回用 / 尾水排放', path: '/wwtp/production', rows: [['回用', b.reuse], ['排放', b.discharge]] },
  ]
  return <section className="pro-water-balance" aria-label="区域水量平衡闭环">
    <div className="pro-balance-head"><b>区域水量平衡闭环 <small>{summary?.name} · {b.period || '待取数'}</small></b><span className={current.state === 'fallback' ? 'estimated' : ''}>{current.state === 'fallback' ? '聚合推算' : current.state === 'error' ? '读取失败' : current.state === 'ready' ? '领域数据' : regionId == null ? '暂无区域' : '读取中…'}</span></div>
    {current.state === 'error' ? <div className="pro-note" role="alert">{current.error}<button className="hud-btn sm" onClick={() => setRetry(v => v + 1)}>重试</button></div> : <>
      <div className="pro-balance-flow">{nodes.map((x, i) => <React.Fragment key={x.title}><div className="pro-balance-node"><div className="pro-balance-node-head"><small>0{i + 1}</small><HudDeepLink inline to={x.path} params={{ regionId }}>{x.title}</HudDeepLink></div>{x.rows.map(([label, value]) => <div className="pro-balance-reading" key={label}><span>{label}</span><strong>{amount(value)}<em>{b.unit || '—'}</em></strong></div>)}</div>{i < nodes.length - 1 && <i className="pro-balance-arrow">→</i>}</React.Fragment>)}</div>
      <div className="pro-balance-return">↶ 再生回用返回城市用水端 <span>供水侧差额 {amount(supplyResidual)} · 处理侧差额 {amount(dischargeResidual)} {b.unit}</span></div>
      <div className="pro-note">{b.note || '供水侧：总供水 = 合法用水 + 产销差；处理侧：处理 = 回用 + 排放 + 厂内用水等。缺项不强制配平。'}</div>
    </>}
  </section>
}
