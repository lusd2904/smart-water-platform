// 水雨情驾驶舱：三道防线雨水情监测 → 重点水库/河道实时水位态势 → 流域防洪响应
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { CaliberPopover, CompactEmpty, HudPanel, HudKpis, HudKpi, HudRankBar, HudStage, HudTag, Icon } from '../../components/hud'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { F1Defense } from './f1'
import { HydroDataQuality } from './hydro_quality'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supPie,
} from '../supply/common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { HYD_RAIN, HYD_RAIN_C, hydRainColor, hydStateTag, hydMarks, hydNowMark, hydNow, HydAlarms, hydLoading } from './common'

const METRICS = [['h1', '1h'], ['h24', '24h'], ['h72', '72h'], ['f24', '预报24h']]
const RAIN_TABS = [['area', '面雨量'], ['station', '单站逐时'], ['classes', '雨量等级']]
const WATER_TABS = [['all', '全部'], ['reservoir', '水库'], ['river', '河道']]
const FC_C = 'rgba(167,139,250,.82)'
const rainCls = v => v >= 50 ? 'danger' : v >= 25 ? 'warn' : 'ok'
const RAIN_H = { h1: 700, h24: 90, h72: 35, f24: 90 }
const RAIN_R = 500
const metricColor = (metric, v) => hydRainColor(metric === 'h1' ? v * 8 : metric === 'h72' ? v / 2 : v)
const RainField3D = lazy(() => import('./safety3d/RainField3D'))
const HUD_COL_W = 404

const STATE_PRIORITY = { 超保证: 0, 超设计: 0, 超汛限: 1, 超警戒: 1, 临近汛限: 2, 接近警戒: 2, 正常: 3 }
const RAIN_GRADE_BANDS = {
  h1: [2.5, 8, 16, 30],
  h3: [5, 15, 30, 60],
  h24: [10, 25, 50, 100],
}
const RAIN_GRADE_NAMES = ['小雨', '中雨', '大雨', '暴雨', '大暴雨']
const rainGrade = (metric, value) => {
  if (value == null || value === '' || !Number.isFinite(Number(value))) return '--'
  const bands = RAIN_GRADE_BANDS[metric]
  return RAIN_GRADE_NAMES[bands.findIndex(limit => Number(value) < limit) < 0 ? bands.length : bands.findIndex(limit => Number(value) < limit)]
}
const metricThreshold = (station, metric) => {
  const candidates = [station?.thresholds?.[metric], station?.warningThresholds?.[metric], station?.[`warn${metric.slice(1)}`], station?.[`${metric}Warn`], station?.warnThreshold]
  const value = candidates.find(candidate => candidate != null && candidate !== '' && Number.isFinite(Number(candidate)))
  return value == null ? null : Number(value)
}
const measuredThreeHourRain = series => {
  const measured = (series || []).filter(row => !row.fc && row.rain != null && Number.isFinite(Number(row.rain)) && row.ts != null)
    .map(row => ({ time: new Date(row.ts).getTime(), rain: Number(row.rain) }))
    .filter(row => Number.isFinite(row.time)).sort((a, b) => a.time - b.time)
  if (measured.length < 3) return null
  const latest = measured.at(-1).time
  const window = measured.filter(row => row.time > latest - 3 * 60 * 60 * 1000 && row.time <= latest)
  if (window.length < 3 || window.at(-1).time - window[0].time < 2 * 60 * 60 * 1000) return null
  return window.reduce((sum, row) => sum + row.rain, 0)
}
const rainReading = (metric, value, threshold) => ({
  value: value == null || value === '' || !Number.isFinite(Number(value)) ? null : Number(value),
  grade: rainGrade(metric, value),
  threshold,
  ratio: threshold == null || value == null || Number(threshold) <= 0 ? null : Number(value) / Number(threshold),
})

export default function Rain() {
  const ov = useApi(() => hydApi.rain(), [])
  const defense = useApi(() => hydF1Api.defense(), [])
  const resOv = useApi(() => hydApi.reservoir(), [])
  const leveeOv = useApi(() => hydApi.levee(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const sts = d?.stations || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [sceneStationId, setSceneStationId] = useState(undefined)
  const [metric, setMetric] = useState('h24')
  const [rainTab, setRainTab] = useState('area')
  const [waterTab, setWaterTab] = useState('all')
  const [view, setView] = useState('map')
  const [leftOpen, setLeftOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const bothOpen = leftOpen && rightOpen
  const toggleBothPanels = () => {
    const next = !(leftOpen && rightOpen)
    setLeftOpen(next)
    setRightOpen(next)
  }

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  const cur = sts.find(s => s.id === sel) || sts[0]
  const ser = useApi(() => cur ? hydApi.stationSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const stsRef = useRef([]); stsRef.current = sts
  const pick = id => {
    setSel(id)
    setPop(id != null)
    setSceneStationId(id)
    if (id != null && ready && map) {
      const s = stsRef.current.find(x => String(x.id) === String(id))
      if (s?.lng && s?.lat) m.flyTo([s.lng, s.lat], 12)
    }
  }
  const pickRef = useRef(pick); pickRef.current = pick

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-rain-stations-3d', {
      items: sts.filter(s => s.lat && s.lng).map(s => ({ id: s.id, name: s.name, lng: s.lng, lat: s.lat, kind: 'beacon', state: s.class || '' })),
    })
    return () => layer.remove()
  }, [ready, map, ml, sts])

  // 图层只建一次（数据为空），之后只 setData
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'rain-sel', { data: EMPTY_FC, color: '#ffffff', radius: 16, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addExtrusionLayer(map, 'rain-st', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.8 })
    const off = bindInteraction(map, ml, ['rain-st'], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.unit)}）<br/>1h ${escapeHtml(fmt(p.h1, 1))} mm · 24h ${escapeHtml(fmt(p.h24, 1))} mm · ${escapeHtml(p.cls)}<br/>72h ${escapeHtml(fmt(p.h72, 1))} mm · 预报 24h ${escapeHtml(fmt(p.f24, 1))} mm`
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const s = stsRef.current.find(x => String(x.id) === String(id))
        if (s) pickRef.current(s.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map) return
    const ok = sts.filter(s => s.lat && s.lng && s[metric] != null && (metric === 'f24' ? s.forecastQuality !== 'missing' : s.quality !== 'missing'))
    setData(map, 'rain-st', fc(ok.map(s => {
      const v = s[metric]
      return circlePolygon(s.lng, s.lat, RAIN_R, {
        id: s.id, name: s.name, unit: s.unit, cls: s.class, h1: s.h1, h24: s.h24, h72: s.h72, f24: s.f24,
        color: metricColor(metric, v), h: v * RAIN_H[metric],
      })
    })))
  }, [ready, map, d, metric])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'rain-sel', fc(c ? [pointFeature(c.lng, c.lat, {})] : []))
  }, [ready, map, d, cur?.id])

  useSupFit3D(m, sts.map(s => [s.lng, s.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const trend = d?.trend || []
  const hasAreaSeries = Boolean(trend.some(r => r.rain != null || r.cum != null))
  const hasAreaCum = Boolean(trend.some(r => r.cum != null))
  const areaO = useMemo(() => {
    if (!d || !hasAreaSeries) return null
    const obsData = trend.filter(r => !r.fc && r.rain != null).map(r => [r.ts, r.rain])
    const fcData = trend.filter(r => r.fc && r.rain != null).map(r => [r.ts, r.rain])
    const nowTs = hydNow(trend)
    const minTs = trend[0]?.ts
    const maxTs = trend[trend.length - 1]?.ts
    const series = []
    if (obsData.length) {
      series.push(supBar('实况面雨量', obsData, SUP_C.primary, {
        barMaxWidth: 7,
        barGap: '-100%',
        markLine: hydMarks([hydNowMark(nowTs)]),
      }))
    }
    if (fcData.length) {
      series.push(supBar('预报面雨量', fcData, FC_C, {
        barMaxWidth: 7,
        barGap: '-100%',
        ...(obsData.length ? {} : { markLine: hydMarks([hydNowMark(nowTs)]) }),
      }))
    }
    if (hasAreaCum) {
      series.push(supLine('累计面雨量', trend.map(r => [r.ts, r.cum]), SUP_C.warn, { yAxisIndex: 1 }))
    }
    return {
      animation: false,
      grid: { left: 10, right: 10, top: 30, bottom: 6, containLabel: true },
      legend: SUP_LEGEND,
      tooltip: { trigger: 'axis' },
      xAxis: { ...supTimeAxis('{dd}日{HH}时'), ...(minTs != null && maxTs != null ? { min: minTs, max: maxTs } : {}) },
      yAxis: hasAreaCum
        ? [
          supValAxis('mm/h', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
          supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
        ]
        : supValAxis('mm/h', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
      series,
    }
  }, [d, hasAreaSeries, hasAreaCum, trend])

  const stationSeries = ser.data?.series || []
  const stationH3 = measuredThreeHourRain(stationSeries)
  const rainPeriods = useMemo(() => ({
    h1: rainReading('h1', cur?.h1, metricThreshold(cur, 'h1')),
    h3: rainReading('h3', stationH3, metricThreshold(cur, 'h3')),
    h24: rainReading('h24', cur?.h24, metricThreshold(cur, 'h24')),
  }), [cur, stationH3])
  const hasStationSeries = Boolean(stationSeries.some(r => r.rain != null || r.cum != null))
  const hasStationCum = Boolean(stationSeries.some(r => r.cum != null))
  const serO = useMemo(() => {
    if (!stationSeries.length || !hasStationSeries) return null
    const obsData = stationSeries.filter(r => !r.fc && r.rain != null).map(r => ({
      value: [r.ts, r.rain],
      itemStyle: { color: hydRainColor((r.rain || 0) * 8), borderRadius: [3, 3, 0, 0] },
    }))
    const fcData = stationSeries.filter(r => r.fc && r.rain != null).map(r => [r.ts, r.rain])
    const nowTs = hydNow(stationSeries)
    const minTs = stationSeries[0]?.ts
    const maxTs = stationSeries[stationSeries.length - 1]?.ts
    const series = []
    if (obsData.length) {
      series.push(supBar('逐时实况', obsData, SUP_C.primary, {
        barMaxWidth: 6,
        barGap: '-100%',
        markLine: hydMarks([hydNowMark(nowTs)]),
      }))
    }
    if (fcData.length) {
      series.push(supBar('逐时预报', fcData, FC_C, {
        barMaxWidth: 6,
        barGap: '-100%',
        ...(obsData.length ? {} : { markLine: hydMarks([hydNowMark(nowTs)]) }),
      }))
    }
    if (hasStationCum) {
      series.push(supLine('累计', stationSeries.map(r => [r.ts, r.cum]), SUP_C.aqua, { yAxisIndex: 1 }))
    }
    return {
      animation: false,
      grid: { left: 10, right: 10, top: 30, bottom: 6, containLabel: true },
      legend: SUP_LEGEND,
      tooltip: { trigger: 'axis' },
      xAxis: { ...supTimeAxis('{dd}日{HH}时'), ...(minTs != null && maxTs != null ? { min: minTs, max: maxTs } : {}) },
      yAxis: hasStationCum
        ? [
          supValAxis('mm', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
          supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
        ]
        : supValAxis('mm', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
      series,
    }
  }, [stationSeries, hasStationSeries, hasStationCum])

  const cls = useMemo(() => (d?.classes || []).filter(x => x.n > 0), [d?.classes])
  const clsO = useMemo(() => {
    if (!d || !cls.length) return null
    const opt = supPie(
      cls.map(x => ({ name: x.k, value: x.n, itemStyle: { color: HYD_RAIN_C[x.k] || '#64748b' } })),
      { center: ['31%', '52%'], radius: ['42%', '68%'] },
    )
    return {
      ...opt,
      animation: false,
      legend: {
        ...opt.legend,
        right: 6,
        itemGap: 7,
        textStyle: { color: '#94b2d0', fontSize: 11.5 },
        formatter: name => {
          const hit = cls.find(x => x.k === name)
          return hit ? `${name}  ${hit.n}站` : name
        },
      },
    }
  }, [d, cls])

  const units = d?.byUnit || []
  const hasUnitRain = units.some(x => x.h24 != null || x.f24 != null)
  const unitO = useMemo(() => (d && hasUnitRain) ? {
    animation: false,
    grid: { left: 10, right: 10, top: 30, bottom: 6, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 24 : 0, width: 72, overflow: 'truncate' }),
    yAxis: supValAxis('mm', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
    series: [
      supBar('24h 实况', units.map(x => x.h24), SUP_C.primary, { barMaxWidth: 12 }),
      supBar('预报 24h', units.map(x => x.f24), SUP_C.ai, { barMaxWidth: 12 }),
    ],
  } : null, [d, hasUnitRain, units])

  // 重点水库与河道实时水位态势（合并排序，超汛限/超警戒置顶）
  const allWaterRows = useMemo(() => {
    const resRows = (resOv.data?.reservoirs || []).map(r => ({
      key: 'res-' + r.id,
      code: r.code,
      kind: 'reservoir',
      typeLabel: '水库',
      name: r.name,
      unit: r.unit,
      scaleOrRiver: r.scale || '水库',
      sub: `${r.scale || '水库'} · 蓄水率 ${r.rate != null ? fmt(r.rate, 1) + '%' : '--'} · 汛限 ${fmt(r.floodLimit, 2)} m`,
      level: r.level,
      limit: r.floodLimit,
      guard: r.design,
      rate: r.rate,
      gap: r.gap,
      limitLabel: '汛限',
      state: r.state || '正常',
      source: r.source,
      quality: r.quality,
      collectedAt: r.collectedAt,
      lng: r.lng,
      lat: r.lat,
    }))
    const riverRows = (leveeOv.data?.levees || []).map(l => ({
      key: 'riv-' + l.id,
      code: l.code,
      kind: 'river',
      typeLabel: '河道',
      name: l.name,
      unit: l.unit,
      scaleOrRiver: l.river || '河道',
      sub: `${l.river || '河道'} · 警戒 ${fmt(l.warn, 2)} · 保证 ${fmt(l.guard, 2)} m`,
      level: l.level,
      limit: l.warn,
      guard: l.guard,
      rate: null,
      gap: l.gap,
      limitLabel: '警戒',
      state: l.state || '正常',
      source: l.source,
      quality: l.quality,
      collectedAt: l.collectedAt,
      lng: l.lng,
      lat: l.lat,
    }))
    return [...resRows, ...riverRows]
      .filter(row => waterTab === 'all' || row.kind === waterTab)
      .sort((a, b) => {
        const pa = STATE_PRIORITY[a.state] ?? 9
        const pb = STATE_PRIORITY[b.state] ?? 9
        if (pa !== pb) return pa - pb
        return (b.gap ?? -999) - (a.gap ?? -999)
      })
  }, [resOv.data, leveeOv.data, waterTab])

  const waterRows = allWaterRows

  const measured24Count = useMemo(() => sts.filter(s => s.h24 != null && s.quality !== 'missing').length, [sts])
  const hasMeasuredRain = measured24Count > 0 || sts.some(s => s.h24 != null)
  const rank = useMemo(() => (
    d && hasMeasuredRain
      ? sts.filter(s => s.h24 != null).map(s => ({ id: s.id, name: s.name, v: s.h24, c: rainCls(s.h24) }))
      : null
  ), [d, hasMeasuredRain, sts])
  const alarms = d?.alarms

  const rainTabHasChart = (rainTab === 'area' && hasAreaSeries) || (rainTab === 'station' && hasStationSeries) || (rainTab === 'classes' && cls.length > 0)

  const kpis = <HudKpis>
    <SupKpi k="雨量 / 水文站" icon="pin" v={k.stations} unit="个" sub={measured24Count > 0 ? `实测 ${measured24Count}/${k.stations ?? sts.length} 站 · 降雨 ${k.raining ?? 0} 站` : `正在降雨 ${k.raining ?? '--'} 站`} />
    <SupKpi k="24h 平均雨量" icon="cloudRain" v={k.avg24} unit="mm" c={k.avg24 != null ? hydRainColor(k.avg24) : undefined} sub={measured24Count > 0 ? `有效实测 ${measured24Count} 站均值` : undefined} />
    <SupKpi k="24h 最大雨量" icon="drop" v={k.max24} unit="mm" c={k.max24 != null ? hydRainColor(k.max24) : undefined} sub={k.maxName || '全域晴天基准'}
      glow={k.max24 >= 50 ? 'danger' : k.max24 >= 25 ? 'warn' : undefined} />
    <HudKpi kind="dual" k="预报 24h 雨量" icon="wave" sv={[
      { k: '全域平均', v: k.avgF24, unit: 'mm', n: 1, color: SUP_C.ai },
      { k: '单站最大', v: k.maxF24, unit: 'mm', n: 1, color: k.maxF24 != null ? hydRainColor(k.maxF24) : undefined },
    ]} />
    <SupKpi k="暴雨预警" icon="alert" v={alarms ? alarms.length : null} unit="条" c={alarms?.length ? SUP_C.danger : SUP_C.ok} sub="24h ≥25mm 或预报 ≥25mm"
      glow={alarms?.length ? 'danger' : undefined} />
  </HudKpis>

  const left = <>
    <F1Defense q={defense} />
    <HudPanel title="重点水库 / 河道实时水位态势" icon="drop" flex={1.1} bodyStyle={{ padding: '6px 8px', display: 'flex', flexDirection: 'column', minHeight: 0 }}
      ext={<>
        <SupSeg value={waterTab} onChange={setWaterTab} options={WATER_TABS} />
        <CaliberPopover label="口径" title="重点水库与河道水位监控口径" align="left">
          <div>水库水位对照汛限水位，河道断面水位对照警戒/保证水位。</div>
          <div>仅展示实时监测或台账在管对象，按超限风险优先排序。</div>
        </CaliberPopover>
      </>}>
      {(resOv.error && leveeOv.error) ? <div className="hud-empty">{resOv.error}</div>
        : (!resOv.data && !leveeOv.data) ? hydLoading(resOv)
          : allWaterRows.length === 0 ? <CompactEmpty title="暂无重点水库或河道监测数据" hint="接入水库水位或堤防断面测站后展示" />
            : <div className="hyd-monitor-list" style={{ flex: 1, minHeight: 0 }}>
              {waterRows.map(item => {
                const over = item.gap != null && item.gap > 0
                const gapText = item.gap == null ? '--' : `${item.gap > 0 ? '+' : ''}${fmt(item.gap, 2)} m`
                return <div key={item.key} className="hyd-monitor-row"
                  onClick={() => { if (item.lng && item.lat) m.flyTo([item.lng, item.lat], 12) }}>
                  {hydStateTag(item.state)}
                  <div className="hyd-monitor-main">
                    <div className="hyd-monitor-name">
                      <b title={item.name}>{item.name}</b>
                      <small>{item.typeLabel}</small>
                    </div>
                    <div className="hyd-monitor-sub num" title={item.sub}>{item.sub}</div>
                  </div>
                    <div className="hyd-monitor-val">
                    <b className="num">{item.level != null ? `${fmt(item.level, 2)} m` : '--'}</b>
                    <small className="num" style={{ color: over ? SUP_C.orange : SUP_C.ok }}>距{item.limitLabel} {gapText}</small>
                  </div>
                </div>
              })}
            </div>}
    </HudPanel>
    <HudPanel title="雨情过程分析" icon="cloudRain" flex={rainTabHasChart ? 1.05 : 'none'} bodyStyle={{ padding: '6px 8px' }}
      ext={<>
        <SupSeg value={rainTab} onChange={setRainTab} options={RAIN_TABS} />
        <CaliberPopover label="口径" title="雨情过程与等级统计口径" align="left">
          <div>面雨量融合近 48h 实况与未来 24h 气象预报；无实测降雨历史时展示紧凑状态提示，避免空坐标轴占位。</div>
          <div>降雨等级按 24h 累计雨量（mm）划分：小雨 &lt;10、中雨 10–25、大雨 25–50、暴雨 50–100、大暴雨 100–250、特大暴雨 ≥250。</div>
        </CaliberPopover>
      </>}>
      {rainTab === 'area' && (
        !d ? hydLoading(ov) : areaO ? <Chart option={areaO} />
          : <CompactEmpty title="当前晴天 / 暂无实时面雨量历史" hint="测站上报降雨或预报报文接入后自动绘制 48h 过程线" />
      )}
      {rainTab === 'station' && (
        !cur ? (d ? <CompactEmpty title="当前范围暂无雨量测站" /> : hydLoading(ov)) : (
          <div className="hyd-rain-chart-wrap">
            <div className="hyd-rain-snap num">
              <span><b>{cur.name}</b>（{cur.unit || cur.kind}）</span>
              <span>1h {cur.h1 != null ? `${fmt(cur.h1, 1)} mm` : '无降雨/缺测'} · 24h {cur.h24 != null ? `${fmt(cur.h24, 1)} mm` : '--'}</span>
            </div>
            {serO ? <div style={{ flex: 1, minHeight: 118 }}><Chart option={serO} /></div>
              : ser.loading ? hydLoading(ser)
                : <CompactEmpty title={`${cur.name} 暂无逐时雨量历史`} hint="测站上报降雨脉冲后自动绘制逐时过程线" />}
          </div>
        )
      )}
      {rainTab === 'classes' && (
        !d ? hydLoading(ov) : clsO ? <Chart option={clsO} />
          : <CompactEmpty title="当前暂无 24h 降雨等级占比" hint="测站上报实测 24h 雨量后自动统计等级分布" />
      )}
    </HudPanel>
  </>

  const right = <>
    <HudPanel className="hyd-rain-rank" title={hasMeasuredRain ? '测站 24h 雨量排名' : '重点测站实时监测'} icon="list" flex={1.2}
      bodyStyle={{ padding: '6px 8px', display: 'flex', flexDirection: 'column', minHeight: 0 }}
      ext={<><SupRole perm={perm} /><span className="sup-ext num">{sts.length} 站</span></>}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : !d ? hydLoading(ov)
          : sts.length === 0 ? <CompactEmpty title="当前范围暂无雨量/水文测站" />
            : hasMeasuredRain
              ? <div style={{ flex: 1, minHeight: 0, overflowY: 'auto' }}>
                <HudRankBar items={rank} unit="mm" n={1} avg={k.avg24 ?? true} onItem={x => pick(x.id)} empty="暂无测站数据" />
              </div>
              : <div className="hyd-monitor-list" style={{ flex: 1, minHeight: 0 }}>
                {sts.map(s => {
                  const active = cur?.id === s.id
                  const qGood = s.quality === 'good' && s.source === 'measured'
                  return <div key={s.id} className={'hyd-monitor-row' + (active ? ' is-active' : '')}
                    onClick={() => pick(s.id)}>
                    <HudTag c={qGood ? 'green' : 'gray'}>{qGood ? '在线' : '晴天/待报'}</HudTag>
                    <div className="hyd-monitor-main">
                      <div className="hyd-monitor-name">
                        <b title={s.name}>{s.name}</b>
                        <small>{s.kind}</small>
                      </div>
                      <div className="hyd-monitor-sub num">{s.unit || '--'} · {s.kind || '雨量站'}</div>
                    </div>
                    <div className="hyd-monitor-val">
                      <b className="num">{s.h24 != null ? `${fmt(s.h24, 1)} mm` : '--'}</b>
                      <small className="num" style={{ color: SUP_C.t3 }}>1h {s.h1 != null ? `${fmt(s.h1, 1)} mm` : '--'}</small>
                    </div>
                  </div>
                })}
              </div>}
    </HudPanel>
    <HudPanel title={`各${d?.groupBy || '单位'}面雨量`} icon="chart" flex={hasUnitRain ? 0.95 : 'none'} bodyStyle={{ padding: hasUnitRain ? '6px 8px' : '8px 10px' }}>
      {!d ? hydLoading(ov) : unitO ? <Chart option={unitO} />
        : <CompactEmpty title="当前晴天 · 各单位暂无面雨量对比" hint="测站实测或预报雨量接入后自动对比" />}
    </HudPanel>
    <HudPanel title="水文预警与调度响应" icon="bell" flex={0.9}>
      <HydAlarms list={alarms} empty="当前无暴雨预警 · 各流域水势平稳" />
    </HudPanel>
  </>

  if (view === '3d') return <div className="hyd-3d-stage">
    <div data-blockers="" style={{ position: 'absolute', zIndex: 40, top: 112, left: 12, display: 'flex', alignItems: 'center', gap: 10, padding: '4px 10px', borderRadius: 999, background: 'rgba(5,19,32,.84)', border: '1px solid rgba(102,174,202,.32)', backdropFilter: 'blur(10px)' }}>
      <HydroDataQuality value={d} />
      <button type="button" className="hyd-3d-pill" style={{ minHeight: 26, padding: '3px 10px', fontSize: 11.5 }} onClick={() => setView('map')}>🗺️ 返回 GIS 地图</button>
    </div>
    <Suspense fallback={<div className="loading">IDW 三维等雨量场加载中…</div>}><RainField3D stations={sts} metric={metric} selectedStationId={sceneStationId === undefined ? cur?.id : sceneStationId} onPickStation={pick} /></Suspense>
    {pop && cur && <SupPop icon="cloudRain" title={cur.name} sub={`${cur.unit || cur.kind || '雨量站'} · 实测`} color={hydRainColor(cur.h24)} className="hyd-safe-popup" style={{ width: 372 }} onClose={() => setPop(false)} rows={[
      ['1h 雨量 · 等级', `${rainPeriods.h1.value == null ? '--' : `${fmt(rainPeriods.h1.value, 1)} mm`} · ${rainPeriods.h1.grade}`, rainPeriods.h1.ratio != null && rainPeriods.h1.ratio >= 1 ? SUP_C.danger : undefined],
      ['3h 雨量 · 等级', `${rainPeriods.h3.value == null ? '--' : `${fmt(rainPeriods.h3.value, 1)} mm`} · ${rainPeriods.h3.grade}`, rainPeriods.h3.ratio != null && rainPeriods.h3.ratio >= 1 ? SUP_C.danger : undefined],
      ['24h 雨量 · 等级', `${rainPeriods.h24.value == null ? '--' : `${fmt(rainPeriods.h24.value, 1)} mm`} · ${rainPeriods.h24.grade}`, rainPeriods.h24.ratio != null && rainPeriods.h24.ratio >= 1 ? SUP_C.danger : undefined],
      ...[['1h', rainPeriods.h1], ['3h', rainPeriods.h3], ['24h', rainPeriods.h24]].map(([label, reading]) => [
        `${label} 超警比`, reading.ratio == null ? '阈值未接入' : `${fmt(reading.ratio * 100, 0)}%（阈值 ${fmt(reading.threshold, 1)} mm）`,
        reading.ratio != null && reading.ratio >= 1 ? SUP_C.danger : undefined,
      ]),
      ['站点 / 流域', `${cur.unit || '--'} · ${cur.basin || cur.watershed || '--'}`],
    ]} />}
  </div>
  return <HudStage bg={<Map3D m={m} />}>
    <div className="hyd-hud-layer">
      <div className="sup-a-top">{kpis}</div>
      <div className="hud-cols" style={{ top: 106, bottom: 12 }}>
        {leftOpen && <div className="hud-col l" style={{ width: HUD_COL_W }}>{left}</div>}
        {rightOpen && <div className="hud-col r" style={{ width: HUD_COL_W }}>{right}</div>}
        <span className="hud-col-toggle l" style={{ left: leftOpen ? HUD_COL_W : 0 }} onClick={() => setLeftOpen(v => !v)} title={leftOpen ? '收起左侧面板' : '展开左侧面板'}>
          <Icon n={leftOpen ? 'chevLeft' : 'chevRight'} s={14} /></span>
        <span className="hud-col-toggle r" style={{ right: rightOpen ? HUD_COL_W : 0 }} onClick={() => setRightOpen(v => !v)} title={rightOpen ? '收起右侧面板' : '展开右侧面板'}>
          <Icon n={rightOpen ? 'chevRight' : 'chevLeft'} s={14} /></span>
      </div>
      <SupFloat pos="tl" style={{ top: 116, left: leftOpen ? HUD_COL_W + 20 : 24 }}>
        <div className="row" style={{ gap: 8 }}>
          <HydroDataQuality value={d} />
          <CaliberPopover label="图例口径" title="雨量柱图例与交互说明" align="left">
            <div>三维柱高反映所选时段雨量，颜色按 24h 降雨等级折算口径统一着色。</div>
            <div>点击地图测站柱体或右侧测站列表可查看详情并联动三维雨量场。</div>
          </CaliberPopover>
        </div>
        <div className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
          <button type="button" className="hud-btn sm" onClick={() => setView(v => v === 'map' ? '3d' : 'map')}>{view === 'map' ? '🌧️ IDW 三维等雨量场' : '🗺️ 雨情地图'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!bothOpen ? ' on' : '')} onClick={toggleBothPanels}>{bothOpen ? '收起两侧 · 全屏三维' : '展开两侧面板'}</button>
        </div>
        <div className="row"><span className="sup-mute">时段</span><SupSeg value={metric} onChange={setMetric} options={METRICS} /></div>
        <div className="row">{HYD_RAIN.map(([n, c]) => <span key={n} className="sup-lg"><i style={{ background: c }} />{n}</span>)}</div>
      </SupFloat>
      {pop && cur && <SupPop icon="cloudRain" title={cur.name} sub={`${cur.unit || ''} · ${cur.kind || ''}`} color={hydRainColor(cur.h24)}
        className="hyd-safe-popup" style={{ width: 372 }}
        onClose={() => setPop(false)} rows={[
          ['数据来源 / 质量', <HydroDataQuality value={cur} compact />],
          ['1h 雨量 · 等级', <span className="num">{rainPeriods.h1.value == null ? '--' : `${fmt(rainPeriods.h1.value, 1)} mm`} · {rainPeriods.h1.grade}</span>, hydRainColor(rainPeriods.h1.value)],
          ['3h 雨量 · 等级', <span className="num">{rainPeriods.h3.value == null ? '--' : `${fmt(rainPeriods.h3.value, 1)} mm`} · {rainPeriods.h3.grade}</span>, hydRainColor(rainPeriods.h3.value)],
          ['24h 雨量 · 等级', <span className="num">{rainPeriods.h24.value == null ? '--' : `${fmt(rainPeriods.h24.value, 1)} mm`} · {rainPeriods.h24.grade}</span>, hydRainColor(rainPeriods.h24.value)],
          ...[['1h', rainPeriods.h1], ['3h', rainPeriods.h3], ['24h', rainPeriods.h24]].map(([label, reading]) => [
            `${label} 超警比`, reading.ratio == null ? '阈值未接入' : `${fmt(reading.ratio * 100, 0)}%（阈值 ${fmt(reading.threshold, 1)} mm）`,
            reading.ratio != null && reading.ratio >= 1 ? SUP_C.danger : undefined,
          ]),
          ['72h 累计', cur.h72 == null ? '--' : `${fmt(cur.h72, 1)} mm`],
          ['预报 24h', cur.f24 == null ? '--' : `${fmt(cur.f24, 1)} mm`, cur.f24 >= 25 ? SUP_C.warn : undefined],
        ]} />}
    </div>
  </HudStage>
}
