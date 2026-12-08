// 供水总览：规模 KPI、水源—水厂—二供—DMA 一张图、30 日供售水与产销差、今日/昨日逐时流量、下级单位产销差、运行告警
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupRing, SupRole, usePerm, SupAlarms,
  supNrwColor, supRateColor, SUP_LEGEND, supGrad, supCatAxis, supValAxis, supLine, supBar,
} from './common'

const LAYERS = [['source', '水源地', '#2fb4ff'], ['plant', '水厂', '#3ff2ff'], ['pumphouse', '二供泵房', '#2ee6a6'], ['dma', 'DMA 分区', '#ffc53d']]

export default function Overview() {
  const ov = useApi(() => supApi.overview(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const [ref, map] = useSupMap({ zoom: 10 })
  const [on, setOn] = useState({ source: true, plant: true, pumphouse: true, dma: true })

  useSupLayer(map, g => {
    if (!d) return
    if (on.dma) d.dmaPoints.forEach(p => {
      const c = supNrwColor(p.nrw)
      supTip(L.circleMarker([p.lat, p.lng], { radius: 7 + Math.min(16, Math.sqrt(p.supply) / 12), color: c, weight: 1, fillColor: c, fillOpacity: 0.22 }),
        `<b>${p.name}</b><br/>昨日供水 ${fmt(p.supply, 0)} m³ · 产销差 ${fmt(p.nrw, 1)}%<br/>用户 ${fmt(p.users, 0)} 户`).addTo(g)
    })
    d.points.forEach(p => {
      if (!on[p.type]) return
      const size = p.type === 'plant' ? 16 : p.type === 'source' ? 16 : 9
      supTip(L.marker([p.lat, p.lng], { icon: supIcon(p.type === 'pumphouse' ? (p.status || 'running') : p.type, size), zIndexOffset: p.type === 'plant' ? 500 : 0 }),
        `<b>${p.name}</b><br/>${p.info}`).addTo(g)
    })
  }, [d, on])
  useSupFit(map, d ? [...d.points, ...d.dmaPoints].map(p => [p.lat, p.lng]) : [], d && 'ok')

  const trendO = useMemo(() => d && {
    grid: { left: 44, right: 44, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(d.trend.map(x => x.date)),
    yAxis: [supValAxis('万m³'), supValAxis('%', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('供水量', d.trend.map(x => x.supply), '#2fb4ff', { barMaxWidth: 8 }),
      supBar('售水量', d.trend.map(x => x.sales), '#2ee6a6', { barMaxWidth: 8 }),
      supLine('产销差率', d.trend.map(x => x.nrw), '#ffc53d', { yAxisIndex: 1 }),
    ],
  }, [d])

  const hourlyO = useMemo(() => d && {
    grid: { left: 52, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 0) + ' m³/h' },
    xAxis: supCatAxis(d.hourly.map(x => String(x.hour).padStart(2, '0') + ':00')),
    yAxis: supValAxis('m³/h'),
    series: [
      supLine('昨日', d.hourly.map(x => x.yesterday), '#7a9ab8', { lineStyle: { color: '#7a9ab8', type: 'dashed', width: 1.5 } }),
      supLine('今日', d.hourly.map(x => x.today ?? null), '#3ff2ff', { areaStyle: { color: supGrad('63,242,255') } }),
    ],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 70, right: 46, top: 8, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false, name: undefined }),
    yAxis: { ...supCatAxis(d.byUnit.map(x => x.name)), inverse: true },
    series: [supBar('昨日产销差率', d.byUnit.map(x => ({ value: x.nrw, itemStyle: { color: supNrwColor(x.nrw) } })), '#2fb4ff',
      { barMaxWidth: 12, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11, formatter: p => fmt(p.value, 1) + '%' } })],
  }, [d])

  const grp = d?.scope?.groupBy || '下级单位'
  return <div className="sup-grid" style={{ gridTemplateColumns: '440px 1fr 460px' }}>
    <div className="sup-col">
      <Panel title="供水规模" ext={<SupRole perm={perm} />} style={{ flex: 'none' }}>
        <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
          <SupKpi k="水厂" v={k.plants} unit="座" sub={`设计 ${fmt(k.capacity, 0)} 万m³/d`} />
          <SupKpi k="水源地" v={k.sources} unit="处" />
          <SupKpi k="昨日供水" v={fmt(k.supplyY, 2)} unit="万m³" c="#3ff2ff" sub={`负荷率 ${fmt(k.loadRate, 1)}%`} />
          <SupKpi k="昨日售水" v={fmt(k.salesY, 2)} unit="万m³" />
          <SupKpi k="当前总流量" v={fmt(k.flowNow, 0)} unit="m³/h" c="#2ee6a6" />
          <SupKpi k="二供泵房" v={k.pumphouses} unit="座" sub={`运行 ${k.phRunning ?? '--'} 座`} />
          <SupKpi k="DMA 分区" v={k.dmas} unit="个" />
          <SupKpi k="管网长度" v={fmt(k.pipeKm, 0)} unit="km" />
          <SupKpi k="服务用户" v={fmt((k.users || 0) / 1e4, 1)} unit="万户" />
        </div>
      </Panel>
      <Panel title="近 30 日供水 / 售水 / 产销差" style={{ flex: 1.25 }} bodyStyle={{ padding: '6px 8px' }}>
        {trendO ? <Chart option={trendO} /> : <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>}
      </Panel>
      <Panel title={`按${grp}昨日产销差`} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}>
        {unitO ? <Chart option={unitO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="核心指标" ext={<span className="sup-ext">{d?.scope?.org}</span>} style={{ flex: 'none', height: 150 }} bodyStyle={{ padding: '4px 10px' }}>
        <div className="sup-rings">
          <SupRing v={k.nrw} label="综合产销差" c={supNrwColor(k.nrw)} />
          <SupRing v={k.pressRate} label="服务压力合格率" c={supRateColor(k.pressRate)} />
          <SupRing v={k.qualityRate} label="水质合格率" c={supRateColor(k.qualityRate)} />
          <SupRing v={k.loadRate} label="水厂负荷率" c="#2fb4ff" />
          <SupKpi k="在办漏损工单" v={k.leakOpen} unit="单" c={k.leakOpen ? '#ffc53d' : '#2ee6a6'} sub="待确认 / 已确认 / 抢修中" />
        </div>
      </Panel>
      <Panel title="供水一张图" ext={<span className="sup-ext">DMA 圆圈大小=昨日供水 · 颜色=产销差</span>} style={{ flex: 1 }} bodyStyle={{ padding: 0 }}>
        <SupMap mref={ref}>
          <div className="sup-ovl tl"><div className="row">{LAYERS.map(([key, n, c]) => <label key={key}>
            <input type="checkbox" checked={on[key]} onChange={e => setOn(x => ({ ...x, [key]: e.target.checked }))} />
            <span className="sup-lg"><i className={key === 'plant' ? 'sq' : ''} style={{ background: c }} />{n}</span></label>)}</div></div>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i style={{ background: '#2ee6a6' }} />产销差 ≤12%</span>
            <span className="sup-lg"><i style={{ background: '#ffc53d' }} />12–18%</span>
            <span className="sup-lg"><i style={{ background: '#ff4d4f' }} />&gt;18%</span>
            <span className="sup-lg"><i style={{ background: '#ff4d4f' }} />泵房故障</span>
            <span className="sup-lg"><i style={{ background: '#ffc53d' }} />泵房离线</span></div></div>
        </SupMap>
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="今日 / 昨日逐时总流量" style={{ flex: 'none', height: 300 }} bodyStyle={{ padding: '6px 8px' }}>
        {hourlyO ? <Chart option={hourlyO} /> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="运行告警" ext={<span className="sup-ext">{d ? `${d.alarms.length} 条 · 按等级排序` : ''}</span>} style={{ flex: 1 }}>
        <SupAlarms list={d?.alarms} empty="运行平稳，暂无告警" />
      </Panel>
    </div>
  </div>
}
