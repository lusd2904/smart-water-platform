// 外江顶托联排（Y10）：同时超阈点位、顶托余量、预计顶托时刻、联排建议草稿。点击点位沿用页面定位。
import React from 'react'
import { fmt } from '../../../components/ui'
import { HudTag } from '../../../components/hud'
import { CaliberNote, tsLabel } from '../common'
import './joint.css'

const startText = p => {
  if (!p) return '--'
  if (p.startStatus === 'already') return '已顶托'
  if (p.startStatus === 'forecast' && p.startAt) return tsLabel(p.startAt)
  if (p.startStatus === 'unlinked') return '未关联'
  if (p.startStatus === 'no_stop') return '无停排'
  return '6h内未达'
}

const rainText = p => {
  if (!p?.rainAvailable) return '无雨量'
  const a = p.rain1hMm == null ? '--' : fmt(p.rain1hMm, 1)
  const b = p.rain6hMm == null ? '--' : fmt(p.rain6hMm, 1)
  return `${a}/${b}`
}

function Row({ p, onFocus, active }) {
  const bad = p.backed || p.simultaneous
  return <tr className={'click' + (active ? ' on' : '')} title="定位到该易涝点" onClick={() => onFocus?.(p)}>
    <td>{p.name || p.code || p.id}</td>
    <td>{p.linked ? `${fmt(p.outerLevelM, 2)} / ${fmt(p.stopDrainLevelM, 2)}` : (p.linkNote || '未关联外江测站')}</td>
    <td className={p.depthOver ? 'drj-bad' : ''}>{fmt(p.depthCm, 1)}</td>
    <td className={p.rainOver ? 'drj-bad' : ''}>{rainText(p)}</td>
    <td className={bad ? 'drj-bad' : ''}>{p.marginM == null ? '--' : fmt(p.marginM, 2)}</td>
    <td>{startText(p)}</td>
  </tr>
}

export function JointPanel({ data, loading, error, onFocus, activeId }) {
  if (loading && !data) return <div className="hud-skel" style={{ flex: 1 }} />
  if (error) return <div className="hud-empty">{error}</div>
  if (!data) return <div className="hud-empty">暂无联排数据</div>
  const sim = data.simultaneous || []
  const margins = (data.points || []).filter(p => p.linked && p.marginM != null).slice(0, 8)
  const drafts = data.drafts || []
  const sum = data.summary || {}
  const head = <tr>
    <th>点位</th><th>外江/停排 m</th><th>积水 cm</th><th>雨 1h/6h</th><th>余量 m</th><th>预计顶托</th>
  </tr>
  return <div className="drh-scroll drj">
    <div className="drj-sum">
      同时超阈 {sum.simultaneous ?? 0} 处 · 已顶托 {sum.backed ?? 0} · 未关联 {sum.unlinked ?? 0}
      {sum.unlinked ? '（未关联外江测站，不编水位）' : ''}
    </div>
    <div className="drj-h">同时超阈（外江顶托 + 积水 &gt; {fmt(data.thresholds?.depthCm, 0)}cm + 降雨超阈）</div>
    {sim.length === 0 ? <div className="hud-empty">当前没有三条件同时超阈的点，城市侧尚未被外江顶死</div> : <table className="drj-table">
      <thead>{head}</thead>
      <tbody>{sim.map(p => <Row key={p.id} p={p} onFocus={onFocus} active={activeId === p.id} />)}</tbody>
    </table>}
    <div className="drj-h">顶托余量（停排水位 − 外江水位，负值表示已经排不出）</div>
    {margins.length === 0 ? <div className="hud-empty">没有关联上外江测站的易涝点</div> : <table className="drj-table">
      <thead>{head}</thead>
      <tbody>{margins.map(p => <Row key={p.id} p={p} onFocus={onFocus} active={activeId === p.id} />)}</tbody>
    </table>}
    <div className="drj-h">联排建议草稿（只展示，不写库）</div>
    {drafts.length === 0 ? <div className="hud-empty">当前不用生成联排草稿</div> : drafts.map(d => <div key={d.id} className="drj-draft">
      <HudTag c={d.kind === 'joint' ? 'red' : d.kind === 'prelower' ? 'orange' : 'cyan'}>{d.title || '草稿'}</HudTag>
      <div>{d.text}</div>
    </div>)}
    <CaliberNote text={data.caliber ? `${data.caliber}。${data.note || ''}` : data.note} />
  </div>
}
