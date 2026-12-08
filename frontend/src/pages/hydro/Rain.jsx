// 水雨情：测站 24h 雨量排名、雨量分布一张图（1h/24h/72h/预报 24h）、面雨量实况+预报、单站逐时过程、降雨等级与下级单位对比、暴雨预警
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  useSupMap, SupMap, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, usePerm, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supPie,
} from '../supply/common'
import { HYD_RAIN, HYD_RAIN_C, hydRainColor, hydMarks, hydNowMark, hydNow, HydAlarms, hydLoading } from './common'

const METRICS = [['h1', '1h'], ['h24', '24h'], ['h72', '72h'], ['f24', '预报24h']]

export default function Rain() {
  const ov = useApi(() => hydApi.rain(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const sts = d?.stations || []
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('h24')
  const cur = sts.find(s => s.id === sel) || sts[0]
  const ser = useApi(() => cur ? hydApi.stationSeries(cur.id) : Promise.resolve(null), [cur?.id])

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    sts.forEach(s => {
      const v = s[metric] || 0
      const c = hydRainColor(metric === 'h1' ? v * 8 : metric === 'h72' ? v / 2 : v)
      const on = s.id === cur?.id
      const m = L.circleMarker([s.lat, s.lng], { radius: 5 + Math.min(14, Math.sqrt(v) * 1.6), color: on ? '#fff' : c, weight: on ? 2 : 1, fillColor: c, fillOpacity: 0.55 })
      supTip(m, `<b>${s.name}</b>（${s.unit}）<br/>1h ${fmt(s.h1, 1)} mm · 24h ${fmt(s.h24, 1)} mm · ${s.class}<br/>72h ${fmt(s.h72, 1)} mm · 预报 24h ${fmt(s.f24, 1)} mm`)
      m.on('click', () => setSel(s.id)).addTo(g)
    })
  }, [d, metric, cur?.id])
  useSupFit(map, sts.map(s => [s.lat, s.lng]), d && 'ok')

  const areaO = useMemo(() => d && {
    grid: { left: 46, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('mm/h', { scale: false }), supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false })],
    series: [
      supBar('面雨量', d.trend.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? 'rgba(179,127,235,.7)' : '#2fb4ff' } })), '#2fb4ff',
        { barMaxWidth: 8, markLine: hydMarks([hydNowMark(hydNow(d.trend))]) }),
      supLine('累计面雨量', d.trend.map(r => [r.ts, r.cum]), '#ffc53d', { yAxisIndex: 1 }),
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
        supBar('逐时雨量', s.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? 'rgba(179,127,235,.7)' : hydRainColor(r.rain * 8) } })), '#2fb4ff',
          { barMaxWidth: 6, markLine: hydMarks([hydNowMark(hydNow(s))]) }),
        supLine('累计', s.map(r => [r.ts, r.cum]), '#3ff2ff', { yAxisIndex: 1 }),
      ],
    }
  }, [ser.data])

  const clsO = useMemo(() => d && supPie(d.classes.filter(x => x.n).map(x => ({ name: x.k, value: x.n, itemStyle: { color: HYD_RAIN_C[x.k] } })),
    { center: ['30%', '52%'], radius: ['42%', '68%'] }), [d])

  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 8, top: 26, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(d.byUnit.map(x => x.name), { interval: 0, rotate: d.byUnit.length > 5 ? 30 : 0 }),
    yAxis: supValAxis('mm', { scale: false }),
    series: [supBar('24h 实况', d.byUnit.map(x => x.h24), '#2fb4ff', { barMaxWidth: 12 }), supBar('预报 24h', d.byUnit.map(x => x.f24), '#b37feb', { barMaxWidth: 12 })],
  }, [d])

  return <div className="sup-grid" style={{ gridTemplateColumns: '400px 1fr 540px' }}>
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="雨量/水文站" v={k.stations} unit="个" sub={`正在降雨 ${k.raining ?? '--'} 站`} />
        <SupKpi k="24h 平均雨量" v={fmt(k.avg24, 1)} unit="mm" c={hydRainColor(k.avg24)} />
        <SupKpi k="24h 最大雨量" v={fmt(k.max24, 1)} unit="mm" c={hydRainColor(k.max24)} sub={k.maxName} />
        <SupKpi k="预报 24h 平均" v={fmt(k.avgF24, 1)} unit="mm" c="#b37feb" />
        <SupKpi k="预报 24h 最大" v={fmt(k.maxF24, 1)} unit="mm" c={hydRainColor(k.maxF24)} />
        <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
      </div>
      <Panel title="测站 24h 雨量排名" ext={<span className="sup-ext">24h · 预报 mm</span>} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {sts.map((s, i) => <div key={s.id} className={'sup-li' + (cur?.id === s.id ? ' on' : '')} style={{ gridTemplateColumns: '22px 1fr 54px 46px' }} onClick={() => setSel(s.id)}>
          <span className={'sup-no' + (i < 3 && s.h24 > 0 ? ' top' : '')}>{i + 1}</span>
          <div className="m"><b title={s.code}>{s.name}</b><span>{s.unit} · {s.kind} · {s.class}</span></div>
          <span className="v" style={{ color: hydRainColor(s.h24), fontSize: 15 }}>{fmt(s.h24, 1)}</span>
          <span className="v" style={{ color: '#b9a6ff' }}>{fmt(s.f24, 1)}</span>
        </div>)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="雨量分布一张图" style={{ flex: 1.45 }} bodyStyle={{ padding: 0 }}
        ext={<><SupRole perm={perm} /><SupSeg value={metric} onChange={setMetric} options={METRICS} /></>}>
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">{HYD_RAIN.map(([n, c]) => <span key={n} className="sup-lg"><i style={{ background: c }} />{n}</span>)}</div>
            <div className="row" style={{ color: 'var(--muted)' }}>圆点大小 = 所选时段雨量 · 颜色按 24h 等级折算</div></div>
        </SupMap>
      </Panel>
      <Panel title="面雨量 · 过去 48h 实况与未来 24h 预报" ext={<span className="sup-ext">蓝色实况 · 紫色数值预报</span>} style={{ flex: 0.8 }} bodyStyle={{ padding: '6px 8px' }}>
        {areaO ? <Chart option={areaO} /> : hydLoading(ov)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title={cur ? `${cur.name} · 逐时雨量（72h + 预报 24h）` : '逐时雨量'} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}
        ext={cur && <span className="sup-ext">72h {fmt(cur.h72, 1)} mm</span>}>
        {serO ? <Chart option={serO} /> : hydLoading(ser)}
      </Panel>
      <div className="sup-row" style={{ gridTemplateColumns: '1fr 1fr', flex: 0.85 }}>
        <Panel title="24h 降雨等级（站）" bodyStyle={{ padding: 4 }}>{clsO ? <Chart option={clsO} /> : hydLoading(ov)}</Panel>
        <Panel title={`各${d?.groupBy || '单位'}面雨量`} bodyStyle={{ padding: 4 }}>{unitO ? <Chart option={unitO} /> : hydLoading(ov)}</Panel>
      </div>
      <Panel title="暴雨预警" ext={<span className="sup-ext">24h ≥25mm 或预报 ≥25mm</span>} style={{ flex: 0.75 }}>
        <HydAlarms list={d?.alarms} empty="当前无暴雨预警" />
      </Panel>
    </div>
  </div>
}
