import React, { useCallback, useMemo, useState } from 'react'
import * as echarts from 'echarts/core' // 仅用 graphic 工具；图表注册见 components/ui.jsx
import { useApi } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Chart, fmt, Tag, Drawer } from '../../components/ui'
import { ck } from './api'
import { Kpi, Seg, Load, AiCard, dstr } from './widgets'
import { PROJ_TYPES, PROJ_STATUS, PROJ_STATUS_C } from './common'
import './cockpit.css'

// 项目建设：在建/拟建项目进度看板（详细设计 2.5）
// 数据：/cockpit/projects（表 projects，空表时后端自动生成演示数据；也可 POST /cockpit/projects/init）
const TYPE_C = { 提标改造: '#2fb4ff', 管网修复: '#ffb547', 泵站: '#2ee6a6', 农污: '#9be15d', 信息化: '#b37feb' }
const riskC = r => r >= 40 ? '#ff4d4f' : r >= 20 ? '#ffc53d' : '#2ee6a6'

export default function Project() {
  const { ver } = useApp()
  const st = useApi(() => ck.projects(), [ver]), d = st.data
  const [tp, setTp] = useState('')
  const [ps, setPs] = useState('')
  const [cur, setCur] = useState(null)
  const all = d?.list || []
  const list = useMemo(() => all.filter(p => (!tp || p.type === tp) && (!ps || p.status === ps)), [d, tp, ps])
  const s = d?.stats || {}
  const risky = useMemo(() => [...all].filter(p => p.delayRisk > 0).sort((a, b) => b.delayRisk - a.delayRisk), [d])
  const riskN = all.filter(p => p.delayRisk >= 40).length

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
      dataZoom: rows.length > 26 ? [{ type: 'inside', yAxisIndex: 0, startValue: 0, endValue: 25, zoomOnMouseWheel: false, moveOnMouseWheel: true }, { type: 'slider', yAxisIndex: 0, width: 8, right: 4, startValue: 0, endValue: 25, showDetail: false, borderColor: 'transparent', fillerColor: 'rgba(47,180,255,.4)', handleSize: 0, backgroundColor: 'rgba(0,170,255,.08)' }] : [],
      series: [{ type: 'custom', renderItem: render, encode: { x: [1, 2], y: 0 }, data,
        markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ffc53d', type: 'dashed', width: 1.5 }, label: { formatter: '今天', color: '#ffc53d', position: 'end' }, data: [{ xAxis: now }] } }],
    }
  }, [list])
  const onGantt = useCallback(x => x?.data?.p && setCur(x.data.p), [])

  const top = risky[0]
  return <div className="grid" style={{ gridTemplateRows: '96px 1fr' }}>
    <div className="ck-kpis" style={{ gridTemplateColumns: 'repeat(6,1fr)' }}>
      <Kpi ic="layout" k="项目总数" v={d ? s.count : null} unit="个" d={d ? `在建 ${s.byStatus?.['在建'] || 0} · 规划/招标 ${(s.byStatus?.['规划'] || 0) + (s.byStatus?.['招标'] || 0)}` : ''} />
      <Kpi ic="report" k="总投资" v={fmt(s.budget / 1e4, 2)} unit="亿元" d="概算合计" />
      <Kpi ic="trend" k="已完成投资" v={fmt(s.spent / 1e4, 2)} unit="亿元" d={s.budget ? `投资完成率 ${fmt(s.spent / s.budget * 100, 1)}%` : ''} />
      <Kpi ic="shield" k="按期率" v={fmt(s.onTimeRate, 1)} unit="%" cls={s.onTimeRate < 80 ? 'warn' : ''} d={d ? `跟踪 ${s.tracked} 个 · 滞后 ${s.delayed} 个` : ''} />
      <Kpi ic="eye" k="延期风险项目" v={d ? riskN : null} unit="个" cls={riskN ? 'bad' : ''} d="风险评分 ≥ 40" />
      <Kpi ic="pipe" k="管网修复类" v={d ? s.byType?.['管网修复'] || 0 : null} unit="个" d={d ? `投资 ${fmt((s.typeBudget?.['管网修复'] || 0) / 1e4, 2)} 亿元` : ''} />
    </div>
    <div className="grid" style={{ gridTemplateColumns: '400px 1fr 440px', minHeight: 0 }}>
      <div className="grid" style={{ gridTemplateRows: '1fr 0.9fr 1fr', minHeight: 0 }}>
        <Panel title="项目类型分布" bodyStyle={{ overflow: 'hidden', padding: 6 }}><Load st={st} data={d && all} empty="暂无项目"><Chart option={typeOpt} /></Load></Panel>
        <Panel title="项目状态分布" bodyStyle={{ overflow: 'hidden', padding: 6 }}><Load st={st} data={d && all} empty="暂无项目"><Chart option={statusOpt} /></Load></Panel>
        <Panel title="分类投资完成（万元）" bodyStyle={{ overflow: 'hidden', padding: 6 }}><Load st={st} data={d && all} empty="暂无项目"><Chart option={investOpt} /></Load></Panel>
      </div>
      <Panel title="项目进度甘特图" bodyStyle={{ overflow: 'hidden', padding: '4px 8px', display: 'flex', flexDirection: 'column' }}
        ext={<><Seg value={tp} onChange={setTp} options={[['', '全部类型'], ...PROJ_TYPES.map(t => [t, t])]} /><Seg value={ps} onChange={setPs} options={[['', '全部状态'], ...PROJ_STATUS.map(t => [t, t])]} /></>}>
        <div style={{ flex: 1, minHeight: 0 }}><Load st={st} data={d && list} empty="当前筛选下无项目"><Chart option={gantt} onClick={onGantt} /></Load></div>
        <div className="ck-gl">{PROJ_STATUS.map(x => <span key={x}><i style={{ background: PROJ_STATUS_C[x] }} />{x}</span>)}<span><i style={{ background: 'transparent', border: '1.5px solid #ff4d4f' }} />延期风险</span><span className="ck-note">亮条=实际进度 · 底条=计划工期</span></div>
      </Panel>
      <Panel title="延期风险 Top" ext={<span>计划完工临近且进度偏低</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <Load st={st} data={d && risky} empty="暂无延期风险项目">
          <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
            {risky.slice(0, 10).map((p, i) => <div key={p.id} className="ck-risk" onClick={() => setCur(p)}>
              <div className="r1"><span className="ix" style={{ background: riskC(p.delayRisk) }}>{i + 1}</span><span className="nm" title={p.name}>{p.name}</span><b className="num" style={{ color: riskC(p.delayRisk) }}>{fmt(p.delayRisk, 0)}</b></div>
              <div className="r2"><span>{p.plantName} · {p.status}</span><span>{p.daysLeft < 0 ? <em style={{ color: '#ff4d4f' }}>已超期 {-p.daysLeft} 天</em> : `剩 ${p.daysLeft} 天`}</span></div>
              <div className="r3"><div className="ck-bar"><i style={{ width: Math.min(100, p.planProgress) + '%', background: 'rgba(255,197,61,.35)' }} /><i style={{ width: p.progress + '%', background: riskC(p.delayRisk) }} /></div>
                <span className="num">{fmt(p.progress, 0)}% / 计划 {fmt(p.planProgress, 0)}%</span></div>
            </div>)}
          </div>
          {top && <AiCard title="延期风险研判" confidence={0.82}
            conclusion={`${riskN} 个项目存在较高延期风险，${top.name} 最为突出（评分 ${fmt(top.delayRisk, 0)}）。`}
            basis={[top.riskReason, d.formula]}
            advice={['对 Top3 项目召开专题推进会，倒排工期', '核查滞后原因（征拆/管线迁改/资金拨付），形成督办单草稿待确认']} />}
        </Load>
      </Panel>
    </div>
    {cur && <Drawer title={cur.name} onClose={() => setCur(null)} width={480}>
      <div className="ck-f"><span>项目编号</span><b>{cur.code}</b></div>
      <div className="ck-f"><span>所属厂站</span><b>{cur.plantName}</b></div>
      <div className="ck-f"><span>类型 / 状态</span><b><Tag c="blue">{cur.type}</Tag> <Tag c={{ 完工: 'green', 验收: 'yellow', 在建: 'blue', 招标: 'gray', 规划: 'gray' }[cur.status]}>{cur.status}</Tag></b></div>
      <div className="ck-f"><span>负责人</span><b>{cur.owner}</b></div>
      <div className="ck-f"><span>开工 / 计划完工</span><b className="num">{dstr(cur.start)} → {dstr(cur.planEnd)}</b></div>
      {cur.actEnd && <div className="ck-f"><span>实际完工</span><b className="num">{dstr(cur.actEnd)}</b></div>}
      <div className="ck-f"><span>实际 / 计划进度</span><b className="num">{fmt(cur.progress, 1)}% / {fmt(cur.planProgress, 1)}%</b></div>
      <div className="ck-f"><span>投资（万元）</span><b className="num">{fmt(cur.spent, 0)} / {fmt(cur.budget, 0)}（{fmt(cur.spendRate, 1)}%）</b></div>
      <div className="ck-f"><span>距计划完工</span><b className="num">{cur.daysLeft < 0 ? `已超期 ${-cur.daysLeft} 天` : `${cur.daysLeft} 天`}</b></div>
      {cur.delayRisk > 0 && <AiCard title="延期风险" confidence={0.8}
        conclusion={`延期风险评分 ${fmt(cur.delayRisk, 0)}，${cur.delayRisk >= 40 ? '较高，建议重点督办' : cur.delayRisk >= 20 ? '中等，需持续关注' : '较低'}。`}
        basis={[cur.riskReason, `投资完成率 ${fmt(cur.spendRate, 1)}%，实际进度 ${fmt(cur.progress, 1)}%`]}
        advice={cur.delayRisk >= 20 ? ['调整施工组织、增加作业面', '每周跟踪进度偏差，偏差 >10 个百分点自动预警'] : ['按计划推进']} />}
    </Drawer>}
  </div>
}

const sumBy = (arr, k) => arr.reduce((s, x) => s + (x[k] || 0), 0)
