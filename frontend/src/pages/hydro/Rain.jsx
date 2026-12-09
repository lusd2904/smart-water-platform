// 水雨情（T23 C4：A 范式）：全屏雨量分布一张图（1h/24h/72h/预报 24h，点击测站看气泡）+ 顶部 5 KPI
// 左栏：面雨量实况+预报 / 单站逐时过程 / 24h 降雨等级；右栏：测站 24h 雨量排名 / 下级单位面雨量对比 / 暴雨预警（只读 + 深链）
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudRankBar } from '../../components/hud'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  SupStage, SupFloat, SupPop, useSupMap, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supPie,
} from '../supply/common'
import { HYD_RAIN, HYD_RAIN_C, hydRainColor, hydMarks, hydNowMark, hydNow, HydAlarms, hydLoading } from './common'

const METRICS = [['h1', '1h'], ['h24', '24h'], ['h72', '72h'], ['f24', '预报24h']]
const FC_C = 'rgba(167,139,250,.7)'
const rainCls = v => v >= 50 ? 'danger' : v >= 25 ? 'warn' : 'ok'

export default function Rain() {
  const ov = useApi(() => hydApi.rain(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const sts = d?.stations || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [metric, setMetric] = useState('h24')
  const cur = sts.find(s => s.id === sel) || sts[0]
  const ser = useApi(() => cur ? hydApi.stationSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const pick = id => { setSel(id); setPop(true) }

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    sts.forEach(s => {
      if (!s.lat || !s.lng) return
      const v = s[metric] || 0
      const c = hydRainColor(metric === 'h1' ? v * 8 : metric === 'h72' ? v / 2 : v)
      const on = s.id === cur?.id
      const m = L.circleMarker([s.lat, s.lng], { radius: 5 + Math.min(14, Math.sqrt(v) * 1.6), color: on ? '#fff' : c, weight: on ? 2 : 1, fillColor: c, fillOpacity: 0.55 })
      supTip(m, `<b>${s.name}</b>（${s.unit}）<br/>1h ${fmt(s.h1, 1)} mm · 24h ${fmt(s.h24, 1)} mm · ${s.class}<br/>72h ${fmt(s.h72, 1)} mm · 预报 24h ${fmt(s.f24, 1)} mm`)
      m.on('click', () => pick(s.id)).addTo(g)
    })
  }, [d, metric, cur?.id])
  useSupFit(map, sts.map(s => [s.lat, s.lng]), d && 'ok', true)

  const areaO = useMemo(() => d && {
    grid: { left: 46, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('mm/h', { scale: false }), supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false })],
    series: [
      supBar('面雨量', (d.trend || []).map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? FC_C : SUP_C.primary } })), SUP_C.primary,
        { barMaxWidth: 8, markLine: hydMarks([hydNowMark(hydNow(d.trend))]) }),
      supLine('累计面雨量', (d.trend || []).map(r => [r.ts, r.cum]), SUP_C.warn, { yAxisIndex: 1 }),
    ],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data?.series
    if (!s) return null
    return {
      grid: { left: 44, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('mm', { scale: false }), supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supBar('逐时雨量', s.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? FC_C : hydRainColor(r.rain * 8) } })), SUP_C.primary,
          { barMaxWidth: 6, markLine: hydMarks([hydNowMark(hydNow(s))]) }),
        supLine('累计', s.map(r => [r.ts, r.cum]), SUP_C.aqua, { yAxisIndex: 1 }),
      ],
    }
  }, [ser.data])

  const cls = (d?.classes || []).filter(x => x.n)
  const clsO = useMemo(() => d && supPie(cls.map(x => ({ name: x.k, value: x.n, itemStyle: { color: HYD_RAIN_C[x.k] } })),
    { center: ['30%', '52%'], radius: ['42%', '68%'] }), [d])

  const units = d?.byUnit || []
  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 8, top: 26, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 30 : 0 }),
    yAxis: supValAxis('mm', { scale: false }),
    series: [supBar('24h 实况', units.map(x => x.h24), SUP_C.primary, { barMaxWidth: 12 }), supBar('预报 24h', units.map(x => x.f24), SUP_C.ai, { barMaxWidth: 12 })],
  }, [d])

  const rank = d && sts.map(s => ({ id: s.id, name: s.name, v: s.h24, c: rainCls(s.h24 || 0) }))
  const alarms = d?.alarms

  const kpis = <HudKpis>
    <SupKpi k="雨量 / 水文站" icon="pin" v={k.stations} unit="个" sub={`正在降雨 ${k.raining ?? '--'} 站`} />
    <SupKpi k="24h 平均雨量" icon="cloudRain" v={k.avg24 != null ? fmt(k.avg24, 1) : null} unit="mm" c={k.avg24 != null ? hydRainColor(k.avg24) : undefined} />
    <SupKpi k="24h 最大雨量" icon="drop" v={k.max24 != null ? fmt(k.max24, 1) : null} unit="mm" c={k.max24 != null ? hydRainColor(k.max24) : undefined} sub={k.maxName}
      glow={k.max24 >= 50 ? 'danger' : k.max24 >= 25 ? 'warn' : undefined} />
    <HudKpi kind="dual" k="预报 24h 雨量" icon="wave" sv={[
      { k: '全域平均', v: k.avgF24, unit: 'mm', n: 1, color: SUP_C.ai },
      { k: '单站最大', v: k.maxF24, unit: 'mm', n: 1, color: k.maxF24 != null ? hydRainColor(k.maxF24) : undefined },
    ]} />
    <SupKpi k="暴雨预警" icon="alert" v={alarms ? alarms.length : null} unit="条" c={alarms?.length ? SUP_C.danger : SUP_C.ok} sub="24h ≥25mm 或预报 ≥25mm"
      glow={alarms?.length ? 'danger' : undefined} />
  </HudKpis>

  const left = <>
    <HudPanel title="面雨量 · 48h 实况与 24h 预报" icon="cloudRain" flex={1} bodyStyle={{ padding: '6px 8px' }} ext={<span className="sup-ext">蓝实况 · 紫预报</span>}>
      {areaO ? (d.trend?.length ? <Chart option={areaO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 逐时雨量` : '逐时雨量'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={cur && <span className="sup-ext">72h {fmt(cur.h72, 1)} mm</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无测站</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
    <HudPanel title="24h 降雨等级（站）" icon="layers" flex={0.8} bodyStyle={{ padding: 4 }}>
      {clsO ? (cls.length ? <Chart option={clsO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="测站 24h 雨量排名" icon="list" flex={1.2} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudRankBar items={rank} unit="mm" n={1} avg onItem={x => pick(x.id)} empty="暂无测站数据" />}
    </HudPanel>
    <HudPanel title={`各${d?.groupBy || '单位'}面雨量`} icon="chart" flex={0.85} bodyStyle={{ padding: 4 }}>
      {unitO ? (units.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <HudPanel title="暴雨预警" icon="bell" flex={0.85}>
      <HydAlarms list={alarms} empty="当前无暴雨预警" deep={{ to: '/biz/work/alarms', params: { kind: 'rain' }, text: '去业务系统处置暴雨预警' }} />
    </HudPanel>
  </>

  return <SupStage mref={ref} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row"><span className="sup-mute">时段</span><SupSeg value={metric} onChange={setMetric} options={METRICS} /></div>
      <div className="row">{HYD_RAIN.map(([n, c]) => <span key={n} className="sup-lg"><i style={{ background: c }} />{n}</span>)}</div>
      <div className="row sup-mute">圆点大小 = 所选时段雨量 · 颜色按 24h 等级折算 · 点击测站查看详情</div>
    </SupFloat>
    {pop && cur && <SupPop icon="cloudRain" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''} · ${cur.kind || ''}`} color={hydRainColor(cur.h24)}
      onClose={() => setPop(false)} rows={[
        ['1h 雨量', fmt(cur.h1, 1) + ' mm'],
        ['24h 雨量 · 等级', `${fmt(cur.h24, 1)} mm · ${cur.class || '--'}`, hydRainColor(cur.h24)],
        ['72h 雨量', fmt(cur.h72, 1) + ' mm'],
        ['预报 24h', fmt(cur.f24, 1) + ' mm', cur.f24 >= 25 ? SUP_C.warn : undefined],
      ]} />}
  </SupStage>
}
