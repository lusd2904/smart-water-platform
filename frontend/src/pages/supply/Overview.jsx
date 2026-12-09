// 供水总览（T23 C4：A 范式）：全屏供水一张图（水源—水厂—二供—DMA）+ 顶部 5 张核心 KPI
// 左栏：30 日供售水与产销差趋势 / 设施矩阵 / 今日昨日逐时流量；右栏：下级单位产销差排行 / 运行告警流（深链业务系统）
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudKv, HudRankBar } from '../../components/hud'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupStage, SupFloat, supIcon, supTip, useSupMap, useSupLayer, useSupFit, SupKpi, SupRole, usePerm, SupAlarms, SUP_C,
  supNrwColor, supRateColor, SUP_LEGEND, supGrad, supCatAxis, supValAxis, supLine, supBar,
} from './common'

const LAYERS = [['source', '水源地', SUP_C.primary], ['plant', '水厂', SUP_C.aqua], ['pumphouse', '二供泵房', SUP_C.ok], ['dma', 'DMA 分区', SUP_C.warn]]
const nrwCls = v => v > 18 ? 'danger' : v > 12 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'

export default function Overview() {
  const ov = useApi(() => supApi.overview(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const [ref, map] = useSupMap({ zoom: 10 })
  const [on, setOn] = useState({ source: true, plant: true, pumphouse: true, dma: true })

  useSupLayer(map, g => {
    if (!d) return
    if (on.dma) (d.dmaPoints || []).forEach(p => {
      const c = supNrwColor(p.nrw)
      supTip(L.circleMarker([p.lat, p.lng], { radius: 7 + Math.min(16, Math.sqrt(p.supply) / 12), color: c, weight: 1, fillColor: c, fillOpacity: 0.22 }),
        `<b>${p.name}</b><br/>昨日供水 ${fmt(p.supply, 0)} m³ · 产销差 ${fmt(p.nrw, 1)}%<br/>用户 ${fmt(p.users, 0)} 户`).addTo(g)
    })
    ;(d.points || []).forEach(p => {
      if (!on[p.type]) return
      const size = p.type === 'plant' ? 16 : p.type === 'source' ? 16 : 9
      supTip(L.marker([p.lat, p.lng], { icon: supIcon(p.type === 'pumphouse' ? (p.status || 'running') : p.type, size), zIndexOffset: p.type === 'plant' ? 500 : 0 }),
        `<b>${p.name}</b><br/>${p.info}`).addTo(g)
    })
  }, [d, on])
  useSupFit(map, d ? [...(d.points || []), ...(d.dmaPoints || [])].map(p => [p.lat, p.lng]) : [], d && 'ok', true)

  const trendO = useMemo(() => d && {
    grid: { left: 44, right: 44, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(d.trend.map(x => x.date)),
    yAxis: [supValAxis('万m³'), supValAxis('%', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('供水量', d.trend.map(x => x.supply), SUP_C.primary, { barMaxWidth: 8 }),
      supBar('售水量', d.trend.map(x => x.sales), SUP_C.ok, { barMaxWidth: 8 }),
      supLine('产销差率', d.trend.map(x => x.nrw), SUP_C.warn, { yAxisIndex: 1 }),
    ],
  }, [d])

  const hourlyO = useMemo(() => d && {
    grid: { left: 52, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 0) + ' m³/h' },
    xAxis: supCatAxis(d.hourly.map(x => String(x.hour).padStart(2, '0') + ':00')),
    yAxis: supValAxis('m³/h'),
    series: [
      supLine('昨日', d.hourly.map(x => x.yesterday), SUP_C.muted, { lineStyle: { color: SUP_C.muted, type: 'dashed', width: 1.5 } }),
      supLine('今日', d.hourly.map(x => x.today ?? null), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191') } }),
    ],
  }, [d])

  const loading = <div className={ov.error ? 'hud-empty' : 'loading'}>{ov.error || '加载中…'}</div>
  const grp = d?.scope?.groupBy || '下级单位'
  const units = d && (d.byUnit || []).map(x => ({ name: x.name, v: x.nrw, c: nrwCls(x.nrw) }))

  const kpis = <HudKpis>
    <SupKpi k="昨日供水" icon="drop" v={k.supplyY != null ? fmt(k.supplyY, 2) : null} unit="万m³" c={SUP_C.aqua}
      sub={`售水 ${k.salesY != null ? fmt(k.salesY, 2) : '--'} 万m³ · 负荷率 ${k.loadRate != null ? fmt(k.loadRate, 1) : '--'}%`} />
    <SupKpi k="综合产销差" icon="trendUp" v={k.nrw != null ? fmt(k.nrw, 1) : null} unit="%" c={k.nrw != null ? supNrwColor(k.nrw) : undefined}
      sub="≤12% 达标" glow={k.nrw > 18 ? 'danger' : k.nrw > 12 ? 'warn' : undefined} />
    <HudGaugeKpi k="服务压力合格率" v={k.pressRate} />
    <HudGaugeKpi k="水质合格率" v={k.qualityRate} />
    <SupKpi k="在办漏损工单" icon="wrench" v={k.leakOpen} unit="单" c={k.leakOpen ? SUP_C.warn : SUP_C.ok}
      sub="待确认 / 已确认 / 抢修中" glow={k.leakOpen ? 'warn' : undefined} />
  </HudKpis>

  const left = <>
    <HudPanel title="近 30 日供水 / 售水 / 产销差" icon="chart" flex={1.15} bodyStyle={{ padding: '6px 8px' }}>
      {trendO ? <Chart option={trendO} /> : loading}
    </HudPanel>
    <HudPanel title="供水设施" icon="grid" ext={<span className="sup-ext">{d?.scope?.org}</span>} flex="none">
      <HudKv cols={3} items={[
        { k: '水厂', v: k.plants, unit: '座', n: 0 }, { k: '水源地', v: k.sources, unit: '处', n: 0 },
        { k: '二供泵房', v: k.pumphouses != null ? `${k.phRunning ?? '--'}/${k.pumphouses}` : null, unit: '运行/座' },
        { k: 'DMA 分区', v: k.dmas, unit: '个', n: 0 }, { k: '管网长度', v: k.pipeKm, unit: 'km', n: 0 },
        { k: '服务用户', v: k.users != null ? k.users / 1e4 : null, unit: '万户', n: 1 },
        { k: '设计规模', v: k.capacity, unit: '万m³/d', n: 0 }, { k: '当前总流量', v: k.flowNow, unit: 'm³/h', n: 0, color: SUP_C.ok },
        { k: '水厂负荷率', v: k.loadRate, unit: '%', n: 1 },
      ]} />
    </HudPanel>
    <HudPanel title="今日 / 昨日逐时总流量" icon="wave" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {hourlyO ? <Chart option={hourlyO} /> : loading}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={`按${grp}昨日产销差`} icon="list" ext={<SupRole perm={perm} />} flex={1}>
      <HudRankBar items={units} unit="%" n={1} avg limit={10} empty="暂无下级单位数据" />
    </HudPanel>
    <HudPanel title="运行告警" icon="bell" ext={<span className="sup-ext">{d ? `${(d.alarms || []).length} 条 · 按等级排序` : ''}</span>} flex={1.2}>
      <SupAlarms list={d?.alarms} empty="运行平稳，暂无告警" deep={{ to: '/biz/work/alarms', text: '去业务系统处置预警' }} />
    </HudPanel>
  </>

  return <SupStage mref={ref} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row">{LAYERS.map(([key, n, c]) => <label key={key}>
        <input type="checkbox" checked={on[key]} onChange={e => setOn(x => ({ ...x, [key]: e.target.checked }))} />
        <span className="sup-lg"><i className={key === 'plant' ? 'sq' : ''} style={{ background: c }} />{n}</span></label>)}</div>
      <div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />产销差 ≤12%</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />12–18%</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />&gt;18%</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />泵房故障</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />泵房离线</span>
      </div>
      <div className="row sup-mute">DMA 圆圈大小 = 昨日供水 · 颜色 = 产销差</div>
    </SupFloat>
  </SupStage>
}

// 合格率类 KPI：环形仪表（≥99% 达标）
function HudGaugeKpi({ k, v }) {
  const c = v != null ? supRateColor(v) : undefined
  return <HudKpi kind="gauge" k={k} v={v} unit="%" n={1} pct={v} ringColor={c} color={c} sub="≥99% 达标" glow={rateGlow(v)} />
}
