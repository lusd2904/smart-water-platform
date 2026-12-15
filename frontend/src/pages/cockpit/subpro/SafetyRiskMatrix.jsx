import React, { useMemo, useState } from 'react'
import { HudDeepLink, HudPanel, HudTag } from '../../../components/hud'
import { Load, dstr } from '../widgets'
import { RISK_LEVELS, buildRiskMatrix, scenarioPermits } from './safetyModel'
import './subpro.css'

export default function SafetyRiskMatrix({ st, data }) {
  const [selection, select] = useState({ scenario: 'confined', level: 'all' })
  const matrix = useMemo(() => buildRiskMatrix(data?.hazards || []), [data])
  const group = matrix.groups.find(s => s.id === selection.scenario)
  const level = RISK_LEVELS.find(l => l.id === selection.level)
  const rows = selection.level === 'all' ? group.rows : selection.level === 'unknown' ? group.ungraded : group.cells.find(c => c.id === selection.level)?.rows || []
  const permits = scenarioPermits(data?.permits || [], group.id)
  const ready = !st.loading && !st.error && data

  return <div className="t2713-safety">
    <div className="t2713-note">全集团安全专题 · 当前组织授权范围 · 按排查台账未闭环隐患分级计数，不代表实时事故数量。类别优先，其次按标题 / 位置关键词归类，一项只计一次；未匹配的其他类别 {ready ? matrix.unmatched : '—'} 项可在「台账」查看。</div>
    <div className="t2713-risk-layout">
      <HudPanel title="全集团 · 红橙黄蓝四色安全风险矩阵" icon="shield" ext={<HudDeepLink inline to="/biz/safety/hazards" params={{ src: 'group' }}>隐患闭环入口</HudDeepLink>}
        bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="t2713-legend">{RISK_LEVELS.map(l => <span key={l.id} style={{ color: l.color }}>{l.name} · {l.label}</span>)}</div>
        <Load st={st} data={ready ? data : null}>
          <div className="t2713-table-scroll"><table className="t2713-matrix">
            <caption>未闭环隐患数量（项） · 点击色块查看对应风险清单</caption>
            <thead><tr><th>集团风险专题</th>{RISK_LEVELS.map(l => <th key={l.id} style={{ color: l.color }}>{l.name}<small>{l.label}</small></th>)}<th>待分级</th></tr></thead>
            <tbody>{matrix.groups.map(s => <tr key={s.id}>
              <th><button type="button" className="t2713-project-name" aria-pressed={selection.scenario === s.id && selection.level === 'all'} onClick={() => select({ scenario: s.id, level: 'all' })}>{s.name}</button>
                <small>{s.records.length ? '未闭环 ' + s.rows.length + ' · 已闭环 ' + s.closed : '暂无匹配记录 · 待接入排查数据'}</small></th>
              {s.cells.map(cell => <td key={cell.id}><button type="button" className={'t2713-risk-cell' + (selection.scenario === s.id && selection.level === cell.id ? ' active' : '')}
                style={{ '--risk-color': cell.color }} aria-pressed={selection.scenario === s.id && selection.level === cell.id}
                aria-label={s.name + ' ' + cell.name + cell.label + ' ' + (s.records.length ? cell.rows.length + '项' : '暂无数据') + '，查看清单'}
                onClick={() => select({ scenario: s.id, level: cell.id })}><strong>{s.records.length ? cell.rows.length : '—'}</strong><small>{s.records.length ? '项' : '待接入'}</small></button></td>)}
              <td><button type="button" className="t2713-action" aria-pressed={selection.scenario === s.id && selection.level === 'unknown'}
                onClick={() => select({ scenario: s.id, level: 'unknown' })}>{s.ungraded.length || '—'}</button></td>
            </tr>)}</tbody>
          </table></div>
          <div className="t2713-note">红 = 重大、橙 = 较大、黄 = 一般、蓝 = 低风险；未提供低风险等级时不将已闭环隐患转为蓝色。无匹配记录显示「待接入」，不能据此判定无风险；未知等级保留在「待分级」。演示口径，非考核。</div>
        </Load>
      </HudPanel>
      <HudPanel title={group.name + ' · ' + (level?.label || (selection.level === 'unknown' ? '待分级' : '全部等级')) + '清单'} icon="clipboard" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 10, overflow: 'hidden' }}>
        <Load st={st} data={ready ? data : null}>
          <div className="t2713-current">{group.response}</div>
          <div className="t2713-risk-list">{rows.length ? rows.map(h => <article key={h.id} className="t2713-record">
            <div><b>{h.title}</b><HudTag c={h.overdue ? 'red' : 'yellow'}>{h.overdue ? '已逾期' : h.status}</HudTag></div>
            <small>{h.plantName} · {h.location} · {h.level || '待分级'}</small>
            <small>责任人：{h.owner || '待明确'} · 整改期限：{dstr(h.deadline)}</small>
            <HudDeepLink inline to="/biz/safety/hazards" params={{ src: 'group', id: h.id, plantId: h.plantId }}>整改 / 验收办理</HudDeepLink>
          </article>) : <div className="hud-empty">{group.records.length ? '当前等级暂无未闭环隐患' : '尚无该专题排查记录，待接入数据'}</div>}</div>
          <div className="t2713-note">闭环：待整改 → 整改中 → 待验收 → 已闭环。驾驶舱只读，责任分派、整改、退回与验收在业务系统办理。</div>
        </Load>
      </HudPanel>
    </div>
    <HudPanel title={group.name + ' · 关联危险作业票与闭环入口'} icon="file"
      ext={<><HudDeepLink inline to="/biz/safety/hazards" params={{ src: 'group' }}>隐患排查治理</HudDeepLink><HudDeepLink inline to="/biz/safety/permits" params={{ src: 'group', kind: group.id === 'confined' ? '有限空间' : undefined }}>作业票审批 / 完工关闭</HudDeepLink></>}>
      <div className="t2713-note">{group.permit} 下方按作业类型 / 位置关键词匹配待审批、作业中的票据，不计入隐患风险数量。</div>
      <Load st={st} data={ready ? permits : null} empty="暂无匹配的待审批 / 作业中票据，可通过作业票入口查看完整台账。">
        <div className="t2713-permits">{permits.map(p => <article className="t2713-record" key={p.id}>
          <div><b>{p.code} · {p.kind}</b><HudTag c={p.status === '待审批' ? 'yellow' : 'blue'}>{p.status}</HudTag></div>
          <small>{p.plantName} · {p.location} · 负责人 {p.leader || '待明确'} / 监护 {p.guardian || '待明确'}</small>
          <HudDeepLink inline to="/biz/safety/permits" params={{ src: 'group', id: p.id, plantId: p.plantId, kind: p.kind, kw: p.code }}>查看作业票</HudDeepLink>
        </article>)}</div>
      </Load>
    </HudPanel>
  </div>
}
