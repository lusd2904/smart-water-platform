import React, { useMemo } from 'react'
import { Chart } from '../../components/ui'
import { HudDeepLink, HudKpi, HudKpis, HudPanel, HudTag } from '../../components/hud'
import { SUP_C } from '../supply/common'
import './hydro.css'

const demo = data => data?.source === 'demo' || data?.quality === 'demo'
const badge = data => demo(data) ? <HudTag c="yellow">演示数据</HudTag> : null
const stateMessage = state => state.error ? state.error : state.loading ? '正在读取河湖问题态势…' : '当前范围暂无记录'

export function Y11Kpis({ state }) {
  const data = state.data
  const k = data?.kpi || {}
  return <HudKpis>
    <HudKpi k="四乱存量" icon="list" v={k.fourDisorderStock} unit="件" sub={demo(data) ? '按类型汇总 · 演示数据' : '按类型汇总'} />
    <HudKpi k="河长巡查问题" icon="map" v={k.chiefStock} unit="件" />
    <HudKpi k="逾期未销号" icon="alert" v={k.overdue} unit="件" color={k.overdue ? SUP_C.danger : SUP_C.ok} glow={k.overdue ? 'danger' : undefined} />
    <HudKpi k="高风险问题" icon="shield" v={k.highRisk} unit="件" color={k.highRisk ? SUP_C.warn : SUP_C.ok} glow={k.highRisk ? 'warn' : undefined} />
  </HudKpis>
}

export function Y11Left({ state }) {
  const data = state.data
  const types = data?.typeDistribution || []
  const overdue = data?.overdueList || []
  const stock = Math.max(1, data?.kpi?.stock || 0)
  return <>
    <HudPanel title="四乱存量 · 按类型分布" icon="chart" flex={0.8} ext={badge(data)} bodyStyle={{ padding: '8px 10px' }}>
      {data ? <div className="hyd-y11-types">{types.map(item => {
        const percent = Math.round(item.count / stock * 100)
        return <div className="hyd-y11-type" key={item.type}>
          <span>{item.type}</span><div className="hyd-y11-track"><i style={{ width: percent + '%' }} /></div>
          <b>{item.count}<small>件</small></b>
        </div>
      })}</div> : <div className="hyd-y11-state">{stateMessage(state)}</div>}
      {data?.note && <div className="hyd-y11-note">{data.note}</div>}
    </HudPanel>
    <HudPanel title="逾期未销号清单" icon="alert" flex={1.2} ext={<>{badge(data)}{data && <HudDeepLink inline to={data.businessLink || '/biz/safety/hazards'} params={{ src: 'group', status: 'overdue' }}>一键跳转 · 隐患治理</HudDeepLink>}</>} bodyStyle={{ padding: '6px 8px' }}>
      {data ? overdue.length ? <div className="hyd-y11-overdue">{overdue.map(item => <div className="hyd-y11-overdue-row" key={item.id}>
        <div className="hyd-y11-overdue-head"><b>{item.section} · {item.type}</b><HudTag c="red">逾期 {item.overdueDays} 天</HudTag></div>
        <div className="hyd-y11-overdue-meta">{item.ownerTitle} {item.owner} · 限期 {String(item.deadline).slice(0, 10)} · {item.status}</div>
      </div>)}</div> : <div className="hyd-y11-state">暂无逾期未销号问题</div> : <div className="hyd-y11-state">{stateMessage(state)}</div>}
    </HudPanel>
  </>
}

export function Y11Right({ state }) {
  const data = state.data
  const sections = data?.riskBySection || []
  const owners = data?.riskByOwner || []
  const trend = data?.trend || []
  const trendOption = useMemo(() => trend.length ? {
    grid: { left: 34, right: 18, top: 34, bottom: 28, containLabel: true },
    legend: { top: 2, textStyle: { color: '#b9d6e8', fontSize: 11 } },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: trend.map(row => row.month.slice(5)), axisLabel: { color: '#94b2d0' }, axisLine: { lineStyle: { color: '#35536b' } } },
    yAxis: { type: 'value', minInterval: 1, axisLabel: { color: '#94b2d0' }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } },
    series: [
      { name: '新增问题', type: 'line', smooth: true, showSymbol: true, symbolSize: 5, data: trend.map(row => row.newIssues), lineStyle: { color: SUP_C.primary, width: 2 }, itemStyle: { color: SUP_C.primary } },
      { name: '办结销号', type: 'line', smooth: true, showSymbol: true, symbolSize: 5, data: trend.map(row => row.closedIssues), lineStyle: { color: SUP_C.ok, width: 2 }, itemStyle: { color: SUP_C.ok } },
    ],
  } : null, [trend])
  const riskRows = (items, key) => items.slice(0, 4).map(item => <div className="hyd-y11-risk-row" key={key + '-' + item.name}>
    <span title={item.name}>{item.name}</span><small>高 {item.highRisk} · 逾 {item.overdue}</small><b>{item.count}</b>
  </div>)
  return <>
    <HudPanel title="风险分布 · 河段 / 责任河长" icon="map" flex={1.05} ext={badge(data)} bodyStyle={{ padding: '8px 10px' }}>
      {data ? <div className="hyd-y11-risk-grid">
        <section><b className="hyd-y11-subhead">河段风险</b>{riskRows(sections, 'section')}</section>
        <section><b className="hyd-y11-subhead">责任河长</b>{riskRows(owners, 'owner')}</section>
      </div> : <div className="hyd-y11-state">{stateMessage(state)}</div>}
    </HudPanel>
    <HudPanel title="近期趋势 · 新增与办结" icon="activity" flex={1} ext={<>{badge(data)}<span className="sup-ext">近 6 个月</span></>} bodyStyle={{ padding: '4px 6px' }}>
      {trendOption ? <div className="hyd-y11-chart"><Chart option={trendOption} /></div> : <div className="hyd-y11-state">{stateMessage(state)}</div>}
    </HudPanel>
  </>
}
