import { ProjectDelivery } from './P5Insights'
import InfrastructureBoard from './subpro/InfrastructureBoard'
import React, { useCallback, useMemo, useState } from 'react'
import * as echarts from 'echarts/core' // 仅用 graphic 工具；图表注册见 components/ui.jsx
import { http, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, Drawer } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudChart, HudDropdown, HudSeg, HudTag, HudAiCard } from '../../components/hud'
import { ck } from './api'
import { Load, CtxBar, dstr } from './widgets'
import { PROJ_TYPES, PROJ_STATUS, PROJ_STATUS_C, todayStr } from './common'
import { lifecycleNodes } from './subpro/projectModel'
import './cockpit.css'

// 项目建设（E 范式）：在建/拟建项目进度看板（详细设计 2.5）
// 数据：/cockpit/projects（表 projects，空表时后端自动生成演示数据）；驾驶舱只读，不调用 POST /cockpit/projects/init
const TYPE_C = { 提标改造: '#2fb4ff', 管网修复: '#ffb547', 泵站: '#2ee6a6', 农污: '#9be15d', 信息化: '#b37feb' }
const riskC = r => r >= 40 ? '#ff4d4f' : r >= 20 ? '#ffc53d' : '#2ee6a6'
const isRiskyProject = p => Boolean(p?.delayed || p?.delayRisk > 0)

function downloadCsv(filename, headers, bodyRows) {
  const esc = v => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...bodyRows.map(r => r.map(esc).join(','))]
  const url = URL.createObjectURL(new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export default function Project() {
  const { ver } = useApp()
  const st = useApi(() => ck.projects(), [ver]), d = st.data
  const delivery = useApi(() => http.get('/p5/cockpit/projects'), [ver])
  const details = useMemo(() => new Map((delivery.data?.rows || []).map(p => [p.id, p])), [delivery.data])
  const [view, setView] = useState('priority')
  const [tp, setTp] = useState('')
  const [ps, setPs] = useState('')
  const [onlyRisky, setOnlyRisky] = useState(false)
  const [cur, setCur] = useState(null)
  const all = d?.list || []
  const list = useMemo(() => all.filter(p => (!tp || p.type === tp) && (!ps || p.status === ps) && (!onlyRisky || isRiskyProject(p))), [d, tp, ps, onlyRisky])
  const s = d?.stats || {}
  const risky = useMemo(() => [...all].filter(p => p.delayRisk > 0).sort((a, b) => b.delayRisk - a.delayRisk), [d])
  const riskN = all.filter(p => p.delayRisk >= 40).length
  const riskyFilterCount = useMemo(() => all.filter(isRiskyProject).length, [d])

  // 类型分布（数量 + 投资）
  const typeOpt = useMemo(() => d && {
    tooltip: { trigger: 'item', formatter: p => `${p.name}<br/>${p.value} 个 · 投资 ${fmt((s.typeBudget?.[p.name] || 0) / 1e4, 2)} 亿元` },
    legend: { orient: 'vertical', right: 4, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8,
      formatter: n => `${n}  ${s.byType?.[n] || 0}个  ${fmt((s.typeBudget?.[n] || 0) / 1e4, 2)}亿` },
    series: [{ type: 'pie', radius: ['45%', '72%'], center: ['26%', '50%'], label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 },
      data: PROJ_TYPES.filter(t => s.byType?.[t]).map(t => ({ name: t, value: s.byType[t], itemStyle: { color: TYPE_C[t] } })) }],
  }, [d])
  const statusOpt = useMemo(() => d && {
    grid: { left: 44, right: 30, top: 8, bottom: 8 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', data: PROJ_STATUS, inverse: true, axisTick: { show: false }, axisLabel: { color: '#cfe8ff' } },
    series: [{ type: 'bar', barWidth: 14, label: { show: true, position: 'right', color: '#fff' },
      data: PROJ_STATUS.map(x => ({ value: s.byStatus?.[x] || 0, itemStyle: { color: PROJ_STATUS_C[x], borderRadius: [0, 4, 4, 0] } })) }],
  }, [d])
  const investOpt = useMemo(() => d && {
    grid: { left: 70, right: 16, top: 26, bottom: 8 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => v + ' 万元' },
    legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', data: PROJ_TYPES, inverse: true, axisTick: { show: false }, axisLabel: { color: '#cfe8ff' } },
    series: [
      { name: '总投资', type: 'bar', barWidth: 8, barGap: '-100%', itemStyle: { color: 'rgba(47,180,255,.22)' }, data: PROJ_TYPES.map(t => +sumBy(all.filter(p => p.type === t), 'budget').toFixed(0)) },
      { name: '已完成', type: 'bar', barWidth: 8, itemStyle: { color: '#3ff2ff' }, data: PROJ_TYPES.map(t => +sumBy(all.filter(p => p.type === t), 'spent').toFixed(0)) },
    ],
  }, [d])

  // 甘特图（ECharts custom）：底条=计划工期，亮条=实际进度，竖线=今天
  const gantt = useMemo(() => {
    if (!list.length) return null
    const rows = [...list].sort((a, b) => new Date(a.start) - new Date(b.start))
    const now = Date.now()
    const min = Math.min(...rows.map(r => +new Date(r.start))), max = Math.max(...rows.map(r => +new Date(r.planEnd)))
    const data = rows.map((r, i) => ({ value: [i, +new Date(r.start), +new Date(r.planEnd), r.progress, r.planProgress], p: r }))
    const render = (params, api) => {
      const y = api.value(0), a = api.coord([api.value(1), y]), b = api.coord([api.value(2), y]), h = Math.min(14, api.size([0, 1])[1] * 0.55)
      const p = data[params.dataIndex].p, c = PROJ_STATUS_C[p.status] || '#2fb4ff', w = Math.max(2, b[0] - a[0])
      const pw = w * Math.min(100, api.value(3)) / 100, late = p.delayRisk >= 40
      const shape = (x, wd) => echarts.graphic.clipRectByRect({ x, y: a[1] - h / 2, width: wd, height: h }, { x: params.coordSys.x, y: params.coordSys.y, width: params.coordSys.width, height: params.coordSys.height })
      const bg = shape(a[0], w), fg = shape(a[0], pw)
      return { type: 'group', children: [
        bg && { type: 'rect', shape: bg, style: { fill: c + '30', stroke: late ? '#ff4d4f' : c + 'aa', lineWidth: late ? 1.5 : 1 } },
        fg && pw > 0 && { type: 'rect', shape: fg, style: { fill: new echarts.graphic.LinearGradient(0, 0, 1, 0, [{ offset: 0, color: c + '88' }, { offset: 1, color: c }]) } },
        bg && { type: 'text', style: { text: `${fmt(p.progress, 0)}%`, x: Math.min(b[0], params.coordSys.x + params.coordSys.width) + 4, y: a[1], verticalAlign: 'middle', fill: late ? '#ff6b6b' : '#cfe8ff', font: '11px DIN, monospace' } },
      ].filter(Boolean) }
    }
    return {
      grid: { left: 210, right: 46, top: 24, bottom: 26 },
      tooltip: { trigger: 'item', formatter: x => { const p = x.data.p; return `<b>${p.name}</b><br/>${p.plantName} · ${p.type} · ${p.status}<br/>${dstr(p.start)} → ${dstr(p.planEnd)}<br/>实际 ${fmt(p.progress, 1)}% · 计划 ${fmt(p.planProgress, 1)}%<br/>投资 ${fmt(p.spent, 0)} / ${fmt(p.budget, 0)} 万元` } },
      xAxis: { type: 'time', position: 'top', min: min - 15 * 864e5, max: max + 15 * 864e5, axisLabel: { color: '#7fb0dd', fontSize: 11, formatter: '{yyyy}-{MM}' }, splitLine: { show: true, lineStyle: { color: 'rgba(0,170,255,.08)' } } },
      yAxis: { type: 'category', inverse: true, data: rows.map(r => r.name), axisTick: { show: false },
        axisLabel: { color: '#cfe8ff', fontSize: 12, width: 196, overflow: 'truncate', formatter: (v, i) => `{${rows[i].delayRisk >= 40 ? 'r' : 'n'}|${v}}`, rich: { r: { color: '#ff8a8a' }, n: { color: '#cfe8ff' } } } },
      dataZoom: rows.length > 16 ? [{ type: 'inside', yAxisIndex: 0, startValue: 0, endValue: 15, zoomOnMouseWheel: false, moveOnMouseWheel: true }, { type: 'slider', yAxisIndex: 0, width: 8, right: 4, startValue: 0, endValue: 15, showDetail: false, borderColor: 'transparent', fillerColor: 'rgba(47,180,255,.4)', handleSize: 0, backgroundColor: 'rgba(0,170,255,.08)' }] : [],
      series: [{ type: 'custom', renderItem: render, encode: { x: [1, 2], y: 0 }, data,
        markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ffc53d', type: 'dashed', width: 1.5 }, label: { formatter: '今天', color: '#ffc53d', position: 'end' }, data: [{ xAxis: now }] } }],
    }
  }, [list])
  const onGantt = useCallback(x => x?.data?.p && setCur(x.data.p), [])

  const top = risky[0]
  const chartBody = { display: 'flex', flexDirection: 'column', overflow: 'hidden', padding: '6px 10px' }
  const ST_TAG = { 完工: 'green', 验收: 'yellow', 在建: 'blue', 招标: 'gray', 规划: 'gray' }
  const exportProjectCsv = () => {
    if (!list.length) return
    downloadCsv(
      `项目建设台账_${todayStr()}.csv`,
      ['项目编号', '项目名称', '所属厂站', '类别', '项目状态', '计划进度(%)', '实际进度(%)', '延期风险分值', '节点状态', '进度判定', '计划完工', '总投资(万元)', '已完成投资(万元)'],
      list.map(p => [
        p.code || '',
        p.name || '',
        p.plantName || '',
        p.type || '',
        p.status || '',
        p.planProgress != null ? Number(p.planProgress).toFixed(1) : '',
        p.progress != null ? Number(p.progress).toFixed(1) : '',
        p.delayRisk != null ? Number(p.delayRisk).toFixed(0) : '',
        lifecycleNodes(p, details.get(p.id)).map(n => `${n.label}:${n.status}`).join(' / '),
        p.delayed ? '滞后/超期' : p.delayRisk >= 40 ? '高延期风险' : p.delayRisk > 0 ? '关注风险' : '正常推进',
        dstr(p.planEnd),
        p.budget != null ? Number(p.budget).toFixed(1) : '',
        p.spent != null ? Number(p.spent).toFixed(1) : '',
      ])
    )
  }

  return <div className="ck-e ck-project">
    <CtxBar icon={<Icon n="building" s={15} />} title="项目建设" note="重点基建里程碑与移交推演 · 台账可查看项目详情">
      <HudSeg value={view} onChange={setView} items={[{ k: 'priority', t: '水务重点基建' }, { k: 'ledger', t: '项目台账' }]} />
      <HudDropdown value={tp} onChange={setTp} icon="grid" width={150} items={[{ k: '', t: '全部类型' }, ...PROJ_TYPES.map(t => ({ k: t, t }))]} />
      <HudDropdown value={ps} onChange={setPs} icon="flag" width={150} items={[{ k: '', t: '全部状态' }, ...PROJ_STATUS.map(t => ({ k: t, t }))]} />
      <button
        type="button"
        className={'hud-pill' + (onlyRisky ? ' active' : '')}
        aria-pressed={onlyRisky}
        onClick={() => setOnlyRisky(v => !v)}
        style={{
          height: 28,
          padding: '0 12px',
          borderRadius: 999,
          fontSize: 12,
          ...(onlyRisky ? { borderColor: 'rgba(248, 113, 113, 0.72)', background: 'rgba(248, 113, 113, 0.2)', color: '#fecaca' } : null),
        }}
      >
        <Icon n="alert" s={13} />仅看滞后/延期风险项目 ({riskyFilterCount})
      </button>
      <ProjectDelivery list={list} />
      <button type="button" className="hud-btn sm ghost" onClick={exportProjectCsv} disabled={!list.length}>
        <Icon n="file" s={13} />导出项目台账 CSV
      </button>
    </CtxBar>
    <HudKpis>
      <HudKpi k="项目总数" icon="folder" v={d ? s.count : null} n={0} unit="个" sub={d ? `在建 ${s.byStatus?.['在建'] || 0} · 规划/招标 ${(s.byStatus?.['规划'] || 0) + (s.byStatus?.['招标'] || 0)}` : ''} />
      <HudKpi k="总投资" icon="money" v={s.budget != null ? s.budget / 1e4 : null} n={2} unit="亿元" sub="概算合计" />
      <HudKpi kind="gauge" k="已完成投资" icon="trendUp" v={s.spent != null ? s.spent / 1e4 : null} n={2} unit="亿元"
        pct={s.budget ? s.spent / s.budget * 100 : 0} sub={s.budget ? `投资完成率 ${fmt(s.spent / s.budget * 100, 1)}%` : ''} />
      <HudKpi k="按期率" icon="clock" v={s.onTimeRate} n={1} unit="%" glow={s.onTimeRate < 80 ? 'warn' : null} sub={d ? `跟踪 ${s.tracked} 个 · 滞后 ${s.delayed} 个` : ''} />
      <HudKpi k="延期风险项目" icon="alert" v={d ? riskN : null} n={0} unit="个" glow={riskN ? 'danger' : null} color={riskN ? 'var(--hud-danger)' : undefined} sub="风险评分 ≥ 40" />
    </HudKpis>
    {view === 'priority' && <InfrastructureBoard list={list} st={st} data={d} ver={ver} onProject={setCur} />}
    {view === 'ledger' && <><div className="ck-row" style={{ flex: 1.35, gridTemplateColumns: 'minmax(0,1fr) 440px' }}>
      <HudPanel title="项目进度甘特图" icon="calendar" ext={<span>{onlyRisky ? '仅滞后/延期风险 · ' : ''}{tp || '全部类型'} · {ps || '全部状态'} · {list.length} 个</span>}
        bodyStyle={{ overflow: 'hidden', padding: '4px 10px 8px', display: 'flex', flexDirection: 'column' }}>
        <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}><Load st={st} data={d && list} empty="当前筛选下无项目"><HudChart option={gantt} onClick={onGantt} /></Load></div>
        <div className="ck-gl">{PROJ_STATUS.map(x => <span key={x}><i style={{ background: PROJ_STATUS_C[x] }} />{x}</span>)}<span><i style={{ background: 'transparent', border: '1.5px solid var(--hud-danger)' }} />延期风险</span><span className="ck-note">亮条=实际进度 · 底条=计划工期</span></div>
      </HudPanel>
      <HudPanel title="延期风险 Top" icon="alert" ext={<span>计划完工临近且进度偏低</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <Load st={st} data={d && risky} empty="暂无延期风险项目">
          <div className="ck-scroll">
            {risky.slice(0, 10).map((p, i) => <div key={p.id} className="ck-risk" onClick={() => setCur(p)}>
              <div className="r1"><span className={'ix' + (i < 3 ? ' top' : '')}>{i + 1}</span><span className="nm" title={p.name}>{p.name}</span><b style={{ color: riskC(p.delayRisk) }}>{fmt(p.delayRisk, 0)}</b></div>
              <div className="r2"><span>{p.plantName} · {p.status}</span><span>{p.daysLeft < 0 ? <em>已超期 {-p.daysLeft} 天</em> : `剩 ${p.daysLeft} 天`}</span></div>
              <div className="r3"><div className="ck-pbar"><i style={{ width: Math.min(100, p.planProgress) + '%', background: 'rgba(251,191,36,.35)' }} /><i style={{ width: p.progress + '%', background: riskC(p.delayRisk) }} /></div>
                <span>{fmt(p.progress, 0)}% / 计划 {fmt(p.planProgress, 0)}%</span></div>
            </div>)}
          </div>
          {top && <HudAiCard title="延期风险研判" conf={0.82} style={{ flex: 'none' }}
            conclusion={`${riskN} 个项目存在较高延期风险，${top.name} 最为突出（评分 ${fmt(top.delayRisk, 0)}）。`}
            basis={[top.riskReason, d.formula].filter(Boolean).join('；')}
            tips={['对 Top3 项目召开专题推进会，倒排工期', '核查滞后原因（征拆/管线迁改/资金拨付），形成督办单草稿待确认']} />}
        </Load>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'repeat(3,minmax(0,1fr))' }}>
      <HudPanel title="项目类型分布" icon="grid" bodyStyle={chartBody}><Load st={st} data={d && all} empty="暂无项目"><HudChart option={typeOpt} /></Load></HudPanel>
      <HudPanel title="项目状态分布" icon="flag" bodyStyle={chartBody}><Load st={st} data={d && all} empty="暂无项目"><HudChart option={statusOpt} /></Load></HudPanel>
      <HudPanel title="分类投资完成（万元）" icon="money" bodyStyle={chartBody}><Load st={st} data={d && all} empty="暂无项目"><HudChart option={investOpt} /></Load></HudPanel>
    </div>
    </>}
    {cur && <Drawer title={cur.name} onClose={() => setCur(null)} width={480}>
      <div className="ck-f"><span>项目编号</span><b>{cur.code}</b></div>
      <div className="ck-f"><span>所属厂站</span><b>{cur.plantName}</b></div>
      <div className="ck-f"><span>类型 / 状态</span><b><HudTag c="blue">{cur.type}</HudTag> <HudTag c={ST_TAG[cur.status] || 'gray'}>{cur.status}</HudTag></b></div>
      <div className="ck-f"><span>负责人</span><b>{cur.owner}</b></div>
      <div className="ck-f"><span>开工 / 计划完工</span><b>{dstr(cur.start)} → {dstr(cur.planEnd)}</b></div>
      {cur.actEnd && <div className="ck-f"><span>实际完工</span><b>{dstr(cur.actEnd)}</b></div>}
      <div className="ck-f"><span>实际 / 计划进度</span><b>{fmt(cur.progress, 1)}% / {fmt(cur.planProgress, 1)}%</b></div>
      <div className="ck-f"><span>投资（万元）</span><b>{fmt(cur.spent, 0)} / {fmt(cur.budget, 0)}（{fmt(cur.spendRate, 1)}%）</b></div>
      <div className="ck-f"><span>距计划完工</span><b>{cur.daysLeft < 0 ? `已超期 ${-cur.daysLeft} 天` : `${cur.daysLeft} 天`}</b></div>
      {cur.delayRisk > 0 && <HudAiCard title="延期风险" conf={0.8} style={{ marginTop: 12 }}
        conclusion={`延期风险评分 ${fmt(cur.delayRisk, 0)}，${cur.delayRisk >= 40 ? '较高，建议重点督办' : cur.delayRisk >= 20 ? '中等，需持续关注' : '较低'}。`}
        basis={[cur.riskReason, `投资完成率 ${fmt(cur.spendRate, 1)}%，实际进度 ${fmt(cur.progress, 1)}%`].filter(Boolean).join('；')}
        tips={cur.delayRisk >= 20 ? ['调整施工组织、增加作业面', '每周跟踪进度偏差，偏差 >10 个百分点自动预警'] : ['按计划推进']} />}
    </Drawer>}
  </div>
}

const sumBy = (arr, k) => arr.reduce((s, x) => s + (x[k] || 0), 0)
