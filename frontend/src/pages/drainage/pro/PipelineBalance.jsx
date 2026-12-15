import React from 'react'
import { useNavigate } from 'react-router-dom'
import { HudDeepLink, deepLink } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { number, rows, clamp } from './useDomainModel'
import './pro.css'

export default function PipelineBalance({ balance, loading, error, zoneCount, pumps, trunkLoad }) {
  const go = useNavigate()
  const profile = rows(balance?.profile)
  const volume = key => number(profile.find(p => p.stage === key)?.volume)
  const pumpRows = rows(pumps).filter(p => p.kind !== 'storage')
  const count = pumps == null ? null : pumpRows.reduce((a, p) => a + (number(p.pumpCount) ?? 0), 0)
  const running = pumps == null ? null : pumpRows.reduce((a, p) => a + (number(p.runningPumps) ?? 0), 0)
  const branch = key => balance == null ? null : rows(balance.plants).reduce((a, p) => a + (number(p[key]) ?? 0), 0)
  const stages = [
    { title: '排水分区', value: volume('zone'), detail: fmt(zoneCount, 0) + ' 个分区 · 入流估算', path: '/drainage/network', stage: 'zone' },
    { title: '提升泵站', value: volume('lift'), detail: fmt(running, 0) + '/' + fmt(count, 0) + ' 台 · 提升估算', path: '/drainage/pump', stage: 'lift' },
    { title: '截流干管', value: volume('plant_in'), detail: '入厂输送 · 充满 ' + fmt(trunkLoad, 0) + '%', path: '/drainage/network', stage: 'trunk' },
    { title: '污水厂', value: volume('plant_out'), detail: '出厂估算 · 生产态势', path: '/wwtp/production', stage: 'plant_out' },
    { title: '入河排口', value: volume('river'), detail: '厂出 + 溢流 · 估算', path: '/drainage/outfall', stage: 'river' },
  ]
  const max = Math.max(1, ...stages.map(s => s.value ?? 0))
  return <section className="dr-pro-balance drh-float" aria-label="厂站网全链负荷平衡">
    <div className="dr-pro-head"><strong>厂站网全链负荷平衡</strong><span>{loading ? '加载中…' : error ? '平衡数据暂不可用' : '近 ' + (balance?.window?.hours ?? '--') + 'h · ' + (balance?.window?.unit || '万m³')}</span></div>
    <div className="dr-pro-chain">{stages.map((s, i) => <React.Fragment key={s.stage}>
      <button type="button" className="dr-pro-node" onClick={() => go(deepLink(s.path, { stage: s.stage, direction: i < 2 ? 'upstream' : 'downstream' }, '/drainage/twin'))} aria-label={s.title + '，打开对应页面'}>
        <span className="dr-pro-node-title">{s.title} ↗</span>
        <strong>{fmt(s.value, 2)}<small>万m³</small></strong>
        <div className="dr-pro-track"><i style={{ width: clamp((s.value ?? 0) / max * 100, 0, 100) + '%' }} /></div>
        <small>{s.detail}</small>
      </button>
      {i < stages.length - 1 && <span className="dr-pro-arrow" aria-hidden="true">→</span>}
    </React.Fragment>)}</div>
    <div className="dr-pro-balance-note" title={balance?.note}>
      <span>调蓄 {fmt(branch('storage'), 2)} · 溢流 {fmt(branch('cso'), 2)} 万m³</span>
      <span className={Math.abs(balance?.closure?.diffRate || 0) > 10 ? 't-warn' : 't-ok'}>闭合差 {fmt(balance?.closure?.diff, 2)} 万m³（{fmt(balance?.closure?.diffRate, 1)}%）</span>
      <HudDeepLink inline to="/drainage/dispatch">平衡明细</HudDeepLink>
    </div>
    <div className="dr-pro-footnote">入流 = 进厂 + 调蓄 + 溢流 + 闭合差；提升以外含重力直入。干管以入厂水量代理，全网充满度含模型推算。</div>
  </section>
}
