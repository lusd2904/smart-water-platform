// 供水总览（T23 C4：A 范式）：全屏供水一张图（水源—水厂—二供—DMA）+ 顶部 5 张核心 KPI
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水厂 / DMA 为三维柱，水源 / 二供为圆点
// 左栏：30 日供售水与产销差趋势 / 设施矩阵 / 今日昨日逐时流量；右栏：下级单位产销差排行 / 运行告警流（深链业务系统）
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudKv, HudRankBar } from '../../components/hud'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupFloat, SupKpi, SupRole, usePerm, SupAlarms, SUP_C,
  supNrwColor, supRateColor, SUP_LEGEND, supGrad, supCatAxis, supValAxis, supLine, supBar,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

const LAYERS = [['source', '水源地', SUP_C.primary], ['plant', '水厂', SUP_C.aqua], ['pumphouse', '二供泵房', SUP_C.ok], ['dma', 'DMA 分区', SUP_C.warn]]
const nrwCls = v => v > 18 ? 'danger' : v > 12 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
// 二供泵房状态着色（图例：故障红 / 离线黄；运行绿；备用灰蓝）
const PH_COLOR = { running: SUP_C.ok, standby: SUP_C.blue, fault: SUP_C.danger, offline: SUP_C.warn }
// 水厂：接口 points 仅有 info 文本、无逐厂数值字段，故用固定柱高（不编造规模）
const PLANT_R = 380, PLANT_H = 420
// DMA：接口只有分区中心点、无边界；以中心点为圆心生成示意柱体——半径 = 昨日供水量，柱高 = 产销差率
const dmaRadius = supply => 450 + Math.min(1300, Math.sqrt(supply || 0) * 6)
const DMA_H_PER_PCT = 90

export default function Overview() {
  const ov = useApi(() => supApi.overview(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const [on, setOn] = useState({ source: true, plant: true, pumphouse: true, dma: true })

  // 图层只建一次（数据为空），之后只 setData；hover 气泡 tip 的 HTML 先 escapeHtml
  useEffect(() => {
    if (!ready || !map || !ml) return
    addExtrusionLayer(map, 'sup-dma', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.55 })
    addExtrusionLayer(map, 'sup-plant', { data: EMPTY_FC, heightProp: 'h', color: SUP_C.aqua, opacity: 0.9 })
    addPointLayer(map, 'sup-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const off = bindInteraction(map, ml, ['sup-dma', 'sup-plant', 'sup-pt'], {
      tip: f => {
        const p = f.properties || {}
        if (p.kind === 'dma') return `<b>${escapeHtml(p.name)}</b><br/>昨日供水 ${escapeHtml(fmt(+p.supply, 0))} m³ · 产销差 ${escapeHtml(fmt(+p.nrw, 1))}%<br/>用户 ${escapeHtml(fmt(+p.users, 0))} 户<br/><span style="opacity:.7">柱体位于分区中心，为示意，非分区边界</span>`
        return `<b>${escapeHtml(p.name)}</b><br/>${escapeHtml(p.info)}`
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 图层开关变化 → 只 setData（关闭的类型不放入数据）
  useEffect(() => {
    if (!ready || !map) return
    const pts = (d?.points || []).filter(p => p.lng && p.lat && on[p.type])
    const dmas = on.dma ? (d?.dmaPoints || []).filter(p => p.lng && p.lat) : []
    setData(map, 'sup-dma', fc(dmas.map(p => circlePolygon(p.lng, p.lat, dmaRadius(p.supply),
      { kind: 'dma', name: p.name, supply: p.supply, nrw: p.nrw, users: p.users, color: supNrwColor(p.nrw), h: (p.nrw || 0) * DMA_H_PER_PCT }))))
    setData(map, 'sup-plant', fc(pts.filter(p => p.type === 'plant').map(p => circlePolygon(p.lng, p.lat, PLANT_R, { kind: 'plant', name: p.name, info: p.info, h: PLANT_H }))))
    setData(map, 'sup-pt', fc(pts.filter(p => p.type !== 'plant').map(p => pointFeature(p.lng, p.lat, {
      kind: p.type, name: p.name, info: p.info,
      color: p.type === 'source' ? SUP_C.primary : (PH_COLOR[p.status || 'running'] || SUP_C.ok),
      r: p.type === 'source' ? 8 : 6,
    }))))
  }, [ready, map, d, on])

  // 首次数据到达按全部点位适配视野（左右浮层 / 顶部 KPI 留边）
  const fitPts = useMemo(() => d ? [...(d.points || []), ...(d.dmaPoints || [])].map(p => [p.lng, p.lat]) : [], [d])
  useSupFit3D(m, fitPts, d && 'ok', { pad: SUP_FIT_PAD })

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

  return <SupStage3D m={m} kpis={kpis} left={left} right={right}>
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
      <div className="row sup-mute">DMA 柱体（分区中心示意）：半径 = 昨日供水 · 柱高 / 颜色 = 产销差 · 水厂柱高为固定值</div>
    </SupFloat>
  </SupStage3D>
}

// 合格率类 KPI：环形仪表（≥99% 达标）
function HudGaugeKpi({ k, v }) {
  const c = v != null ? supRateColor(v) : undefined
  return <HudKpi kind="gauge" k={k} v={v} unit="%" n={1} pct={v} ringColor={c} color={c} sub="≥99% 达标" glow={rateGlow(v)} />
}
