// 底栏：水量平衡桑基、COD / 氨氮通量沿程、72 h 进厂水量。桑基在本页登记，不改公共 Chart 注册表文件。
import React, { useMemo } from 'react'
import * as echarts from 'echarts/core'
import { SankeyChart } from 'echarts/charts'
import { fmt } from '../../../components/ui'
import { HudPanel, HudChart, HudTag } from '../../../components/hud'
import { isDemoNote } from './normalize'
import { NoteLine } from './bits'

echarts.use([SankeyChart])

function sankeyOption(sk) {
  const links = (sk?.links || []).filter(l => l.value > 0)
  if (!sk?.nodes?.length || !links.length) return null
  // 节点名已在 normalize 里去重，link 也已换成名称
  const nodes = sk.nodes.map(n => ({ name: n.name }))
  return {
    tooltip: { trigger: 'item' },
    legend: { show: false },
    series: [{
      type: 'sankey', data: nodes, links, nodeWidth: 10, nodeGap: 8,
      left: 6, right: 6, top: 6, bottom: 6,
      lineStyle: { color: 'gradient', opacity: 0.4 },
      itemStyle: { borderWidth: 0 },
      label: { color: '#cfe8ff', fontSize: 10 },
      emphasis: { focus: 'adjacency' },
    }],
  }
}

function profileOption(cod, nh3) {
  const names = []
  const add = n => { if (n && !names.includes(n)) names.push(n) }
  ;(cod || []).forEach(x => add(x.name))
  ;(nh3 || []).forEach(x => add(x.name))
  if (!names.length) return null
  const val = (arr, n) => arr.find(x => x.name === n)?.flux ?? null
  return {
    grid: { left: 36, right: 36, top: 26, bottom: names.length > 5 ? 36 : 22 },
    tooltip: { trigger: 'axis' },
    legend: { top: 0, right: 0, itemWidth: 10, itemHeight: 6 },
    xAxis: { type: 'category', data: names, axisLabel: { fontSize: 10, interval: 0, rotate: names.length > 5 ? 28 : 0 } },
    yAxis: [
      { type: 'value', name: 'COD', nameTextStyle: { fontSize: 10 } },
      { type: 'value', name: '氨氮', splitLine: { show: false }, nameTextStyle: { fontSize: 10 } },
    ],
    series: [
      { name: 'COD', type: 'line', smooth: true, showSymbol: true, symbolSize: 5, data: names.map(n => val(cod || [], n)) },
      { name: '氨氮', type: 'line', yAxisIndex: 1, smooth: true, showSymbol: true, symbolSize: 5, data: names.map(n => val(nh3 || [], n)) },
    ],
  }
}

function inflowOption(rows) {
  if (!rows?.length) return null
  const plants = [...new Set(rows.map(r => r.plant).filter(Boolean))]
  const groups = plants.length ? plants : ['']
  const series = []
  groups.forEach(p => {
    const list = rows.filter(r => (r.plant || '') === p)
    const name = p || '进厂'
    const pred = list.filter(r => r.forecast != null).map(r => [r.ts, r.forecast])
    const act = list.filter(r => r.actual != null).map(r => [r.ts, r.actual])
    if (pred.length) series.push({ name: `${name} 预测`, type: 'line', showSymbol: false, smooth: true, data: pred })
    if (act.length) series.push({ name: `${name} 实际`, type: 'line', showSymbol: false, smooth: true, data: act })
  })
  if (!series.length) return null
  return {
    grid: { left: 40, right: 10, top: 26, bottom: 22 },
    tooltip: { trigger: 'axis' },
    legend: { type: 'scroll', top: 0, right: 0, itemWidth: 10, itemHeight: 6, textStyle: { fontSize: 10 } },
    xAxis: { type: 'time', axisLabel: { fontSize: 10, hideOverlap: true } },
    yAxis: { type: 'value', name: 'm³/h', nameTextStyle: { fontSize: 10 } },
    series,
  }
}

export default function BottomBar({ bal, inflowFallback }) {
  const d = bal.data
  const note = d?.note || ''
  const demo = isDemoNote(note)
  const sankey = useMemo(() => sankeyOption(d?.sankey), [d])
  const profile = useMemo(() => profileOption(d?.cod, d?.nh3), [d])
  const rows = d?.inflow72?.length ? d.inflow72 : (inflowFallback || [])
  const inflow = useMemo(() => inflowOption(rows), [rows])
  const inflowNote = d?.inflowNote || ''
  const inflowAsOf = inflowNote ? inflowNote.split('。')[0] : ''
  const closure = d?.closure
  const cobj = d?.closureObj
  return <div className="drh-bot">
    <HudPanel title="水量平衡" icon="wave" ext={<span title={cobj?.note || ''}>闭合差 <b className="num">{closure == null ? '暂无' : `${fmt(closure, 2)} 万m³`}</b>{cobj?.diffRate != null && <>（{fmt(cobj.diffRate, 1)}%）</>}{demo && <> <HudTag c="yellow">演示口径，非考核</HudTag></>}</span>}>
      {bal.loading ? <div className="hud-skel" style={{ flex: 1 }} />
        : bal.error ? <div className="hud-empty">{bal.error}</div>
          : sankey ? <HudChart option={sankey} /> : <div className="hud-empty">暂无水量平衡</div>}
      <NoteLine note={note} />
    </HudPanel>
    <HudPanel title="COD / 氨氮通量" icon="flask" ext={demo ? <HudTag c="yellow">演示口径，非考核</HudTag> : null}>
      {bal.loading ? <div className="hud-skel" style={{ flex: 1 }} />
        : profile ? <HudChart option={profile} /> : <div className="hud-empty">暂无沿程通量</div>}
    </HudPanel>
    <HudPanel title="72 h 进厂水量" icon="trendUp" ext={<>{demo ? <HudTag c="yellow">演示口径，非考核</HudTag> : null}{inflowAsOf ? <span>{inflowAsOf}</span> : <span>预测 / 实际</span>}</>}>
      {bal.loading && !rows.length ? <div className="hud-skel" style={{ flex: 1 }} />
        : inflow ? <HudChart option={inflow} /> : <div className="hud-empty">暂无进厂水量</div>}
      <NoteLine note={inflowNote} />
    </HudPanel>
  </div>
}
