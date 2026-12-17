// 外江顶托联排（Y10）：同时超阈点位、顶托余量、预计顶托时刻、联排建议草稿。点击点位沿用页面定位。
import React, { useState } from 'react'
import { fmt } from '../../../components/ui'
import { HudTag } from '../../../components/hud'
import { FLOOD_DEPTH_CM } from './waterlog'
import { CaliberNote, tsLabel } from '../common'
import './joint.css'

const JOINT_FILTERS = [
  { k: 'all', t: '全部' },
  { k: 'depthOver', t: '仅积水超警' },
  { k: 'backwater', t: '顶托风险' },
]

const isJointDepthOver = p => Boolean(p && (p.depthOver || (p.depthCm != null && Number(p.depthCm) > FLOOD_DEPTH_CM.yellow)))
const isJointBackwater = p => Boolean(p && (
  p.simultaneous || p.backed || p.startStatus === 'already' || p.startStatus === 'forecast'
  || (p.linked && p.marginM != null && Number(p.marginM) <= 0.3)
))

const TABULAR_STYLE = { fontVariantNumeric: 'tabular-nums' }

const startText = p => {
  if (!p) return '--'
  if (p.startStatus === 'already') return '已顶托'
  if (p.startStatus === 'forecast' && p.startAt) return tsLabel(p.startAt)
  if (p.startStatus === 'unlinked') return '未关联'
  if (p.startStatus === 'no_stop') return '无停排'
  return '未达'
}

const startTitle = p => {
  const txt = startText(p)
  return txt === '未达' ? '6h内未达顶托' : txt
}

const rainText = p => {
  if (!p?.rainAvailable) return '无雨量'
  const a = p.rain1hMm == null ? '--' : fmt(p.rain1hMm, 1)
  const b = p.rain6hMm == null ? '--' : fmt(p.rain6hMm, 1)
  return `${a}/${b}`
}

function Row({ p, onFocus, active }) {
  const bad = p.backed || p.simultaneous
  const name = p.name || p.code || p.id
  const outerStop = p.linked ? `${fmt(p.outerLevelM, 2)}/${fmt(p.stopDrainLevelM, 2)}` : (p.linkNote || '未关联外江测站')
  return <tr className={'click' + (active ? ' on' : '')} title="定位到该易涝点" onClick={() => onFocus?.(p)}>
    <td className="drj-name" title={name}>{name}</td>
    <td className="num" style={TABULAR_STYLE} title={outerStop}>{outerStop}</td>
    <td className={'num' + (p.depthOver ? ' drj-bad' : '')} style={TABULAR_STYLE}>{p.depthCm == null ? '--' : fmt(p.depthCm, 1)}</td>
    <td className={'num' + (p.rainOver ? ' drj-bad' : '')} style={TABULAR_STYLE}>{rainText(p)}</td>
    <td className={'num' + (p.marginM < 0 ? ' drj-negative' : bad ? ' drj-warn' : '')} style={TABULAR_STYLE}>{p.marginM == null ? '--' : fmt(p.marginM, 2)}</td>
    <td className={'num' + (p.startStatus === 'already' ? ' drj-bad' : '')} style={TABULAR_STYLE} title={startTitle(p)}>{startText(p)}</td>
  </tr>
}

const COL_WIDTHS = ['28%', '22%', '11%', '13%', '13%', '13%']

function JointTable({ rows, onFocus, activeId }) {
  return <div className="drj-table-wrap">
    <table className="drj-table" style={TABULAR_STYLE}>
      <colgroup>{COL_WIDTHS.map((w, i) => <col key={i} style={{ width: w }} />)}</colgroup>
      <thead>
        <tr>
          <th>点位</th>
          <th title="外江水位 / 停排水位 (m)">外江/停排</th>
          <th title="积水深度 (cm)">积水</th>
          <th title="1h / 6h 降雨 (mm)">雨1/6h</th>
          <th title="停排水位 − 外江水位 (m)">余量</th>
          <th title="预计顶托时刻">顶托</th>
        </tr>
      </thead>
      <tbody>{rows.map(p => <Row key={p.id} p={p} onFocus={onFocus} active={activeId === p.id} />)}</tbody>
    </table>
  </div>
}

export function JointPanel({ data, loading, error, onFocus, activeId, filter, onFilterChange, filterCounts }) {
  const [innerFilter, setInnerFilter] = useState('all')
  const activeFilter = filter ?? innerFilter
  const setFilter = onFilterChange ?? setInnerFilter

  if (loading && !data) return <div className="hud-skel" style={{ flex: 1 }} />
  if (error) return <div className="hud-empty">{error}</div>
  if (!data) return <div className="hud-empty">暂无联排数据</div>

  const allPoints = data.points || []
  const matchFilter = p => activeFilter === 'depthOver' ? isJointDepthOver(p) : activeFilter === 'backwater' ? isJointBackwater(p) : true
  const counts = filterCounts || {
    all: allPoints.length,
    depthOver: allPoints.filter(isJointDepthOver).length,
    backwater: allPoints.filter(isJointBackwater).length,
  }
  const sim = (data.simultaneous || []).filter(matchFilter)
  const margins = allPoints.filter(p => p.linked && p.marginM != null && matchFilter(p)).slice(0, 8)
  const unlinkedMatched = activeFilter === 'all' ? [] : allPoints.filter(p => (!p.linked || p.marginM == null) && matchFilter(p)).slice(0, 8)
  const drafts = data.drafts || []
  const sum = data.summary || {}

  return <div className="drh-scroll drj">
    <div className="drj-sum num" style={TABULAR_STYLE}>
      同时超阈 {sum.simultaneous ?? 0} 处 · 已顶托 {sum.backed ?? 0} · 未关联 {sum.unlinked ?? 0}
      {sum.unlinked ? '（未关联外江测站，不编水位）' : ''}
    </div>
    <div className="dr2-tabs" role="group" aria-label="顶托与积水风险快捷过滤" style={{ marginBottom: 2 }}>
      {JOINT_FILTERS.map(item => (
        <button
          key={item.k}
          type="button"
          className={'dr2-tab num' + (activeFilter === item.k ? ' on' : '')}
          style={TABULAR_STYLE}
          aria-pressed={activeFilter === item.k}
          onClick={() => setFilter(item.k)}
        >
          {item.t} ({counts[item.k] ?? 0})
        </button>
      ))}
    </div>
    <div className="drj-h">同时超阈（外江顶托 + 积水 &gt; {fmt(data.thresholds?.depthCm, 0)}cm + 降雨超阈）</div>
    {sim.length === 0 ? <div className="hud-empty">{activeFilter === 'all' ? '当前没有三条件同时超阈的点，城市侧尚未被外江顶死' : '当前筛选条件下无同时超阈点位'}</div> : <JointTable rows={sim} onFocus={onFocus} activeId={activeId} />}
    <div className="drj-h">顶托余量（停排水位 − 外江水位，负值表示已经排不出）</div>
    {margins.length === 0 ? <div className="hud-empty">{activeFilter === 'all' ? '没有关联上外江测站的易涝点' : '当前筛选条件下无已关联外江点位'}</div> : <JointTable rows={margins} onFocus={onFocus} activeId={activeId} />}
    {unlinkedMatched.length > 0 && <>
      <div className="drj-h">筛选命中（未关联外江或无停排水位）</div>
      <JointTable rows={unlinkedMatched} onFocus={onFocus} activeId={activeId} />
    </>}
    <div className="drj-h">联排建议草稿（只展示，不写库）</div>
    {drafts.length === 0 ? <div className="hud-empty">当前不用生成联排草稿</div> : drafts.map(d => <div key={d.id} className="drj-draft">
      <HudTag c={d.kind === 'joint' ? 'red' : d.kind === 'prelower' ? 'orange' : 'cyan'}>{d.title || '草稿'}</HudTag>
      <div>{d.text}</div>
    </div>)}
    <CaliberNote text={data.caliber ? `${data.caliber}。${data.note || ''}` : data.note} />
  </div>
}
