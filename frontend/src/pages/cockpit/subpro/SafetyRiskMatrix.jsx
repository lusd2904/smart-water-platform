import React, { useMemo, useState } from 'react'
import { HudPanel, HudTag } from '../../../components/hud'
import { Load, dstr } from '../widgets'
import { GAS_OK } from '../common'
import { RISK_LEVELS, buildRiskMatrix, scenarioPermits } from './safetyModel'
import './subpro.css'

const LEVEL_COLOR = { 重大: 'red', 一级: 'red', 红色: 'red', 较大: 'orange', 二级: 'orange', 橙色: 'orange', 一般: 'yellow', 三级: 'yellow', 黄色: 'yellow', 低风险: 'blue', 低: 'blue', 四级: 'blue', 蓝色: 'blue' }
const riskColor = value => LEVEL_COLOR[value] || 'gray'
const riskWeight = value => ({ red: 4, orange: 3, yellow: 2, blue: 1 })[riskColor(value)] || 0
const daysToDeadline = (deadline, overdue) => {
  const due = Date.parse(deadline)
  if (!Number.isFinite(due)) return '期限待补'
  const days = Math.ceil(Math.abs(due - Date.now()) / 86400000)
  return overdue || due < Date.now() ? '逾期 ' + Math.max(1, days) + ' 天' : '剩余 ' + days + ' 天'
}

export default function SafetyRiskMatrix({ st, data, onFocusHazard, onFocusPermit }) {
  const [selection, select] = useState({ scenario: 'confined', level: 'all' })
  const [showAll, setShowAll] = useState(false)
  const matrix = useMemo(() => buildRiskMatrix(data?.hazards || []), [data])
  const group = matrix.groups.find(s => s.id === selection.scenario)
  const level = RISK_LEVELS.find(l => l.id === selection.level)
  const rows = showAll ? (data?.hazards || []).filter(h => !['已闭环', '已验收', '已关闭', 'closed'].includes(String(h.status || '').toLowerCase()))
    .sort((a, b) => Number(Boolean(b.overdue)) - Number(Boolean(a.overdue)) || riskWeight(b.level) - riskWeight(a.level))
    : selection.level === 'all' ? group.rows : selection.level === 'unknown' ? group.ungraded : group.cells.find(c => c.id === selection.level)?.rows || []
  const permits = scenarioPermits(data?.permits || [], group.id)
  const ready = !st.loading && !st.error && data

  return <div className="t2713-safety">
    <div className="t2713-note">全集团安全专题 · 当前组织授权范围 · 按排查台账未闭环隐患分级计数，不代表实时事故数量。类别优先，其次按标题 / 位置关键词归类，一项只计一次；未匹配的其他类别 {ready ? matrix.unmatched : '—'} 项可在「台账」查看。</div>
    <div className="t2713-risk-layout">
      <HudPanel title="全集团 · 红橙黄蓝四色安全风险矩阵" icon="shield" ext={<span>演示口径 · 只读态势</span>}
        bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="t2713-legend">{RISK_LEVELS.map(l => <span key={l.id} style={{ color: l.color }}>{l.name} · {l.label}</span>)}</div>
        <Load st={st} data={ready ? data : null}>
          <div className="t2713-table-scroll"><table className="t2713-matrix">
            <caption>未闭环隐患数量（项） · 点击色块查看对应风险清单</caption>
            <thead><tr><th>集团风险专题</th>{RISK_LEVELS.map(l => <th key={l.id} style={{ color: l.color }}>{l.name}<small>{l.label}</small></th>)}<th>待分级</th></tr></thead>
            <tbody>{matrix.groups.map(s => <tr key={s.id}>
              <th><button type="button" className="t2713-project-name" aria-pressed={selection.scenario === s.id && selection.level === 'all'} onClick={() => { setShowAll(false); select({ scenario: s.id, level: 'all' }) }}>{s.name}</button>
                <small>{s.records.length ? '未闭环 ' + s.rows.length + ' · 已闭环 ' + s.closed : '暂无匹配记录 · 待接入排查数据'}</small></th>
              {s.cells.map(cell => <td key={cell.id}><button type="button" className={'t2713-risk-cell' + (!showAll && selection.scenario === s.id && selection.level === cell.id ? ' active' : '')}
                style={{ '--risk-color': cell.color }} aria-pressed={!showAll && selection.scenario === s.id && selection.level === cell.id}
                aria-label={s.name + ' ' + cell.name + cell.label + ' ' + (s.records.length ? cell.rows.length + '项' : '暂无数据') + '，查看清单'}
                onClick={() => { setShowAll(false); select({ scenario: s.id, level: cell.id }) }}><strong>{s.records.length ? cell.rows.length : '—'}</strong><small>{s.records.length ? '项' : '待接入'}</small></button></td>)}
              <td><button type="button" className={'t2713-action' + (!showAll && selection.scenario === s.id && selection.level === 'unknown' ? ' active' : '')} aria-pressed={!showAll && selection.scenario === s.id && selection.level === 'unknown'}
                onClick={() => { setShowAll(false); select({ scenario: s.id, level: 'unknown' }) }}>{s.ungraded.length || '—'}</button></td>
            </tr>)}</tbody>
          </table></div>
          <div className="t2713-note">红 = 重大、橙 = 较大、黄 = 一般、蓝 = 低风险；未提供低风险等级时不将已闭环隐患转为蓝色。无匹配记录显示「待接入」，不能据此判定无风险；未知等级保留在「待分级」。演示口径，非考核。</div>
        </Load>
      </HudPanel>
      <HudPanel title={(showAll ? '全部专题' : group.name) + ' · ' + (showAll ? '未闭环隐患' : level?.label || (selection.level === 'unknown' ? '待分级' : '全部等级')) + '清单'} icon="clipboard" ext={<button type="button" className="t2713-action" aria-pressed={showAll} onClick={() => setShowAll(v => !v)}>{showAll ? '返回专题筛选' : '清除筛选 · 查看全部未闭环'}</button>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 10, overflow: 'hidden' }}>
        <Load st={st} data={ready ? data : null}>
          <div className="t2713-current">{showAll ? '跨专题查看全部未闭环隐患，按逾期与风险等级优先展示。' : group.response}</div>
          <div className="t2713-risk-list">{rows.length ? rows.map(h => <article key={h.id} className="t2713-record"
            onClick={onFocusHazard ? () => onFocusHazard(h) : undefined}
            style={onFocusHazard ? { cursor: 'pointer' } : undefined}>
            <div><b>{h.title || h.description || '隐患记录'}</b><HudTag c={h.overdue ? 'red' : 'yellow'}>{h.overdue ? '已逾期' : h.status}</HudTag></div>
            <small>{h.plantName || '厂站待补'} · 点位 {h.location || '待补'} · <HudTag c={riskColor(h.level)}>{h.level || '待分级'}</HudTag></small>
            <small>责任人：{h.owner || h.rectifier || '待明确'} · 整改期限：{dstr(h.deadline)} · {daysToDeadline(h.deadline, h.overdue)}</small>
            <small>整改措施：{h.measure || h.rectificationPlan || h.plan || '按隐患治理要求制定措施'}</small>
            {onFocusHazard && <button type="button" className="t2713-action" onClick={e => { e.stopPropagation(); onFocusHazard(h) }}>聚焦重大危险源点位</button>}
          </article>) : <div className="hud-empty">{showAll ? '暂无未闭环隐患' : group.records.length ? '当前等级暂无未闭环隐患' : '尚无该专题排查记录，待接入数据'}</div>}</div>
          <div className="t2713-note">闭环：待整改 → 整改中 → 待验收 → 已闭环。点击隐患可在当前驾驶舱聚焦对应重大危险源地图点位与详情卡。</div>
        </Load>
      </HudPanel>
    </div>
    <HudPanel title={group.name + ' · 关联危险作业票态势'} icon="file"
      ext={<span>匹配票据 {ready ? permits.length : '—'} 张</span>}>
      <div className="t2713-note">{group.permit} 下方按作业类型 / 位置关键词匹配待审批、作业中的票据，不计入隐患风险数量。</div>
      <Load st={st} data={ready ? permits : null} empty="当前风险专题暂无匹配的待审批 / 作业中票据。">
        <div className="t2713-permits">{permits.map(p => {
          const gas = [p.gasO2, p.gasH2S, p.gasCH4].map(Number)
          const measured = gas.every(Number.isFinite)
          const compliant = measured && gas[0] >= GAS_OK.o2[0] && gas[0] <= GAS_OK.o2[1] && gas[1] < GAS_OK.h2s && gas[2] < GAS_OK.ch4
          return <article className="t2713-record" key={p.id}
            onClick={onFocusPermit ? () => onFocusPermit(p) : undefined}
            style={onFocusPermit ? { cursor: 'pointer' } : undefined}>
          <div><b>{p.code} · {p.kind}</b><HudTag c={p.status === '待审批' ? 'yellow' : 'blue'}>{p.status}</HudTag></div>
          <small>{p.plantName} · {p.location} · 负责人 {p.leader || '待明确'} / 监护 {p.guardian || '待明确'}</small>
          {p.kind === '有限空间' && <small className="t2713-gas">气体检测 O₂ {measured ? gas[0] + '%' : '—'} · H₂S {measured ? gas[1] + ' ppm' : '—'} · CH₄ {measured ? gas[2] + '%' : '—'} <HudTag c={!measured ? 'gray' : compliant ? 'green' : 'red'}>{!measured ? '待检测' : compliant ? '气体合规' : '气体超限'}</HudTag></small>}
          {onFocusPermit && <button type="button" className="t2713-action" onClick={e => { e.stopPropagation(); onFocusPermit(p) }}>聚焦重大危险源点位</button>}
        </article>})}</div>
      </Load>
    </HudPanel>
  </div>
}
