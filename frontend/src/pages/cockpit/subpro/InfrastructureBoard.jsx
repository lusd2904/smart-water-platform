import React, { useMemo, useState } from 'react'
import { http, useApi } from '../../../api'
import { HudPanel, HudTag } from '../../../components/hud'
import { Load, dstr } from '../widgets'
import { DELIVERY_ITEMS, PRIORITIES, deliverySummary, priorityOf, timelinePosition, timelineRange } from './projectModel'
import './subpro.css'

const milestoneColor = status => status === '完成' ? '#2ee6a6' : status === '滞后' ? '#ff6b6b' : '#ffcf66'
const percentage = value => Number.isFinite(value) ? Math.max(0, Math.min(100, value)) : null

export default function InfrastructureBoard({ list, st, data, ver, onProject }) {
  const [kind, setKind] = useState('all')
  const [selected, select] = useState(null)
  const delivery = useApi(() => http.get('/p5/cockpit/projects'), [ver])
  const details = useMemo(() => new Map((delivery.data?.rows || []).map(p => [p.id, p])), [delivery.data])
  const priorities = list.filter(p => priorityOf(p))
  const rows = priorities.filter(p => kind === 'all' || priorityOf(p) === kind).sort((a, b) => Date.parse(a.start) - Date.parse(b.start))
  const current = rows.find(p => p.id === selected) || rows[0]
  const nodes = details.get(current?.id)?.milestones || []
  const range = timelineRange(rows)
  const today = range ? (Date.now() - range.min) / (range.max - range.min) * 100 : -1
  const ready = !st.loading && !st.error && data
  const detailReady = !delivery.loading && !delivery.error

  return <div className="t2713-project">
    <div className="t2713-note">当前组织授权范围 · 项目来自建设台账；节点日期及移交状态按计划工期与工程进度推演，演示口径，非考核，非正式验收。类型、状态筛选同时生效。</div>
    <div className="t2713-categories" aria-label="重点基建类型筛选">
      {PRIORITIES.map(type => <button key={type.id} type="button" className={'t2713-category' + (kind === type.id ? ' active' : '')}
        style={{ '--scenario-color': type.color }} aria-pressed={kind === type.id} onClick={() => { setKind(kind === type.id ? 'all' : type.id); select(null) }}>
        <span>{type.name}</span><b>{ready ? priorities.filter(p => priorityOf(p) === type.id).length : '—'}<small> 个项目</small></b>
        <small>{type.scope}</small>
      </button>)}
    </div>
    <HudPanel title="水务重点基建 · 甘特图里程碑" icon="calendar" style={{ minHeight: 280, flex: '1 0 280px' }}
      ext={<button type="button" className="t2713-action" aria-pressed={kind === 'all'} onClick={() => setKind('all')}>全部重点项目 · {ready ? priorities.length : '—'} 个</button>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
      <Load st={st} data={ready ? rows : null} empty="当前筛选下暂无匹配的重点基建项目；请切换类型 / 状态或查看项目台账。">
        <div className="t2713-table-scroll">
          <table className="t2713-gantt">
            <thead><tr><th>项目 / 实际进度</th><th><div className="t2713-axis">{range && [0, 25, 50, 75, 100].map(t => <span key={t} style={{ left: t + '%' }}>{dstr(range.min + (range.max - range.min) * t / 100)}</span>)}</div></th></tr></thead>
            <tbody>{rows.map(project => {
              const left = timelinePosition(project.start, range), right = timelinePosition(project.planEnd, range)
              const valid = left != null && right != null && Date.parse(project.planEnd) >= Date.parse(project.start)
              const progress = percentage(project.progress), color = PRIORITIES.find(t => t.id === priorityOf(project)).color
              return <tr key={project.id} className={current?.id === project.id ? 'selected' : ''}>
                <th><button type="button" className="t2713-project-name" aria-pressed={current?.id === project.id} onClick={() => select(project.id)} title={project.name}>{project.name}</button>
                  <small>{project.plantName} · {project.status} · {progress == null ? '待接入' : progress.toFixed(0) + '%'}</small></th>
                <td><div className="t2713-track">
                  {valid ? <><div className="t2713-plan" style={{ left: left + '%', width: right - left + '%', background: color + '30' }}>
                    <div className="t2713-actual" style={{ width: (progress ?? 0) + '%', background: color }} />
                  </div>{detailReady && (details.get(project.id)?.milestones || []).map(node => {
                    const position = timelinePosition(node.due, range)
                    return position == null ? null : <button key={node.label} type="button" className="t2713-milestone"
                      style={{ left: position + '%', background: milestoneColor(node.status) }} onClick={() => select(project.id)}
                      title={node.label + ' · ' + node.due + ' · 推演' + node.status} aria-label={project.name + ' ' + node.label + ' ' + node.due + ' 推演' + node.status} />
                  })}</> : <span className="t2713-note">工期日期待补齐</span>}
                  {today >= 0 && today <= 100 && <i className="t2713-today" style={{ left: today + '%' }} title="今天" />}
                </div></td>
              </tr>
            })}</tbody>
          </table>
        </div>
        <div className="t2713-legend"><span>底条：计划工期 · 亮条：实际进度</span><span style={{ color: '#2ee6a6' }}>◆ 推演完成</span><span style={{ color: '#ff6b6b' }}>◆ 推演滞后</span><span style={{ color: '#ffcf66' }}>◆ 待完成</span><span>虚线：今天</span></div>
      </Load>
    </HudPanel>
    <div className="t2713-project-bottom">
      <HudPanel title="选中项目 · 节点计划" icon="flag" ext={current && <button type="button" className="t2713-action" onClick={() => onProject(current)}>项目详情</button>}>
        <Load st={st} data={ready ? rows : null} empty="暂无可查看的项目节点">
          <div className="t2713-current">{current?.name}</div>
          <Load st={delivery} data={delivery.loading ? null : delivery.data && nodes} empty="该项目尚无里程碑推演记录">
            <ol className="t2713-nodes">{nodes.map(node => <li key={node.label}>
              <i style={{ background: milestoneColor(node.status) }} /><b>{node.label}</b><time>{node.due}</time>
              <HudTag c={node.status === '完成' ? 'green' : node.status === '滞后' ? 'red' : 'yellow'}>{node.status}</HudTag>
            </li>)}</ol>
          </Load>
        </Load>
      </HudPanel>
      <HudPanel title="管网 / 设备 / BIM / 文档 · 数字化移交进度卡" icon="folder" ext={<span>当前重点项目筛选范围 · 推演</span>}>
        <Load st={st} data={ready ? rows : null} empty="当前筛选下暂无适用项目">
          <Load st={delivery} data={delivery.loading ? null : delivery.data}>
            <div className="t2713-delivery">{DELIVERY_ITEMS.map(item => {
              const summary = deliverySummary(rows, details, item)
              return <div key={item.id} className="t2713-delivery-card">
                <div><b>{item.name}</b><strong>{summary.percent == null ? '—' : summary.percent}<small>{summary.percent != null ? '%' : ''}</small></strong></div>
                <div className="t2713-progress" role="progressbar" aria-label={item.name + '移交推演'} aria-valuemin={0} aria-valuemax={100}
                  aria-valuenow={summary.percent ?? undefined} aria-valuetext={summary.percent == null ? (summary.total ? '数据待补齐' : '暂无适用项目') : summary.percent + '% 已入库项目占比'}>
                  <i style={{ width: (summary.percent ?? 0) + '%' }} />
                </div>
                <small>{summary.total ? '已入库 ' + summary.received + '/' + summary.total + ' · 待验收 ' + summary.review + ' · 未移交 ' + summary.pending + (summary.unknown ? ' · 缺项 ' + summary.unknown : '') : '暂无适用项目'}</small>
                <small>来源：{item.source}</small>
              </div>
            })}</div>
            <div className="t2713-note">进度 = 推演已入库项目数 / 适用项目数，缺项不折算；管网仅统计更新与分流项目，采用点表代理。设备、模型、图纸按移交推演记录展示，尚未接入正式移交清单。</div>
          </Load>
        </Load>
      </HudPanel>
    </div>
  </div>
}
