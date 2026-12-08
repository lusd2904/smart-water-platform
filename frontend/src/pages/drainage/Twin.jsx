// 排水孪生总览：全部指标汇总 + 片区风险地图缩略 + 监测点在线率 + 降雨过程 + 超限告警
import React, { useEffect, useMemo, useState } from 'react'
import L from 'leaflet'
import { useNavigate } from 'react-router-dom'
import { Panel, Chart, Pager, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { useMap, MapBox, fitTo, riskColor, PT_KIND, PUMP_KIND, PUMP_STATUS, RURAL_STATUS, STATUS_COLOR, pieOpt, grad, Kpi, tsLabel } from './common'
import './drainage.css'

export default function Twin() {
  const go = useNavigate()
  const ov = useApi(() => dapi.overview(), [])
  const zones = useApi(() => dapi.zonesAgg(), [])
  const rain = useApi(() => dapi.rainSeries(72), [])
  const [op, setOp] = useState(1)
  const over = useApi(() => dapi.pointsOver({ page: op, size: 7 }), [op])
  const geo = useApi(() => api.netGeo({ minDiameter: 1200 }), [])
  const [mref, map] = useMap({ zoom: 10 })

  // 地图缩略：主干管 + 片区风险气泡 + 泵站/混接排口
  useEffect(() => {
    if (!map || !zones.data || !geo.data) return
    const r = L.canvas({ padding: 0.2 }), g = L.layerGroup().addTo(map)
    geo.data.lines.forEach(([, k, d, , c]) => L.polyline([[c[1], c[0]], [c[3], c[2]]], { renderer: r, color: k === 'WS' ? '#ffb547' : '#2fb4ff', weight: d / 600, opacity: 0.55, interactive: false }).addTo(g))
    const maxL = Math.max(...zones.data.map(z => z.lengthKm), 1)
    zones.data.forEach(z => L.circleMarker([z.lat, z.lng], { renderer: r, radius: 8 + 18 * Math.sqrt(z.lengthKm / maxL), color: riskColor(z.avgRisk + 15), weight: 1.5, fillColor: riskColor(z.avgRisk + 15), fillOpacity: 0.25 })
      .bindTooltip(`<b>${z.name}</b>（${z.district}）<br/>管网 ${fmt(z.lengthKm, 1)} km · 高风险 ${z.highRisk} 段<br/>排水户 ${z.households} · 泵站 ${z.pumps} · 排口 ${z.outfalls}`, { className: 'dr-tt' }).addTo(g))
    geo.data.pumps.forEach(p => L.circleMarker([p.lat, p.lng], { renderer: r, radius: 2.5, color: STATUS_COLOR[p.status] || '#2ee6a6', fillOpacity: 1, weight: 1, interactive: false }).addTo(g))
    geo.data.outfalls.filter(o => o.dryFlow).forEach(o => L.marker([o.lat, o.lng], { icon: L.divIcon({ className: '', html: '<div class="dr-ico out dry"></div>', iconSize: [12, 12], iconAnchor: [6, 6] }), interactive: false }).addTo(g))
    fitTo(map, zones.data.map(z => [z.lat, z.lng]), 0.12)
    return () => g.remove()
  }, [map, zones.data, geo.data])

  const o = ov.data
  const sumN = a => (a || []).reduce((x, y) => x + y.n, 0)
  const segLen = (o?.segments || []).reduce((x, y) => x + y.v, 0)
  const ptTotal = sumN(o?.points), ptOnline = (o?.points || []).reduce((x, y) => x + y.v, 0)
  const pumpN = k => o?.pumpStatus?.find(x => x.k === k)?.n || 0
  const ruralN = k => o?.rural?.find(x => x.k === k)?.n || 0

  const rainO = useMemo(() => {
    const s = rain.data?.series; if (!s) return null
    return {
      grid: { left: 40, right: 44, top: 30, bottom: 26 }, tooltip: { trigger: 'axis' },
      legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
      xAxis: { type: 'category', data: s.map(x => tsLabel(x.ts)), axisLabel: { color: '#7fb0dd', fontSize: 10 } },
      yAxis: [{ type: 'value', name: 'mm/h', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: '累计mm', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
      series: [
        { name: '面均雨强', type: 'bar', data: s.map(x => x.avg), barMaxWidth: 6, itemStyle: { color: grad('#3ff2ff', 'rgba(47,180,255,.2)') } },
        { name: '最大站雨强', type: 'line', data: s.map(x => x.max), showSymbol: false, lineStyle: { width: 1, color: '#ffc53d' } },
        { name: '面均累计', type: 'line', yAxisIndex: 1, data: s.map(x => x.cum), showSymbol: false, smooth: true, lineStyle: { color: '#2ee6a6' }, areaStyle: { color: grad('rgba(46,230,166,.25)', 'rgba(46,230,166,0)') } },
      ],
    }
  }, [rain.data])
  const pumpO = useMemo(() => o && pieOpt(o.pumps.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'], radius: ['42%', '66%'] }), [o])
  const topZones = useMemo(() => zones.data && [...zones.data].sort((a, b) => b.highRisk - a.highRisk).slice(0, 7), [zones.data])
  const maxHR = topZones?.[0]?.highRisk || 1

  return <div style={{ display: 'flex', flexDirection: 'column', gap: 14, height: '100%' }}>
    <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(10,1fr)', flex: 'none' }}>
      <Kpi k="排水管网" v={fmt(segLen, 0)} unit="km" sub={`${fmt(sumN(o?.segments), 0)} 段 · ${o?.zones ?? '--'} 片区`} />
      <Kpi k="检查井" v={fmt(o?.manholes, 0)} unit="座" sub={`异常 ${fmt(o?.manholeAbnormal, 0)} 座`} />
      <Kpi k="泵站调蓄" v={sumN(o?.pumps)} unit="座" sub={<>运行 {pumpN('running')} · <span style={{ color: '#ff4d4f' }}>故障 {pumpN('fault')}</span></>} />
      <Kpi k="排口" v={sumN(o?.outfalls)} unit="个" sub={<span style={{ color: '#ff6b6b' }}>疑似混接 {o?.outfallDry ?? '--'}</span>} />
      <Kpi k="排水户" v={fmt(o?.households, 0)} unit="户" sub={`重点 ${fmt(o?.householdKey, 0)} · 高风险 ${fmt(o?.householdHigh, 0)}`} />
      <Kpi k="许可异常" v={fmt(o?.permitBad, 0)} unit="户" c="#ffc53d" sub="临期 / 过期 / 未办" />
      <Kpi k="农污站点" v={fmt(o?.ruralTotal, 0)} unit="座" sub={`达标率 ${o ? fmt(o.ruralCompliant / o.ruralTotal * 100, 1) : '--'}%`} />
      <Kpi k="高风险管段" v={fmt(o?.highRisk, 0)} unit="段" c="#ff8a3d" sub={`平均风险 ${fmt(o?.avgRisk, 1)}`} />
      <Kpi k="监测点在线率" v={ptTotal ? fmt(ptOnline / ptTotal * 100, 1) : '--'} unit="%" c="#2ee6a6" sub={`${fmt(ptOnline, 0)} / ${fmt(ptTotal, 0)} 点`} />
      <Kpi k="监测超限" v={o?.pointsOver ?? '--'} unit="点" c="#ff4d4f" sub={`泵组故障 ${fmt(o?.pumpDevFault, 0)} 台`} />
    </div>
    <div className="dr-grid" style={{ gridTemplateColumns: '430px 1fr 470px', flex: 1 }}>
      <div className="dr-col">
        <Panel title="监测点在线率" ext={<span>{fmt(ptTotal, 0)} 个监测点</span>} style={{ flex: 'none' }}>
          {(o?.points || []).map(p => { const r = p.v / p.n * 100; return <div key={p.k} className="dr-rate"><span className="n">{PT_KIND[p.k] || p.k}</span>
            <div className="dr-bar"><i style={{ width: r + '%', background: r < 93 ? 'linear-gradient(90deg,#ff8a3d,#ffc53d)' : undefined }} /></div><span className="p">{fmt(r, 1)}% <span className="muted">{p.v}/{p.n}</span></span></div> })}
        </Panel>
        <Panel title="泵站构成" ext={<span>泵组 {fmt(o?.pumpDevices, 0)} 台</span>} style={{ flex: 0.8 }}><Chart option={pumpO} /></Panel>
        <Panel title="片区高风险管段排行" ext={<a onClick={() => go('/drainage/network')} style={{ cursor: 'pointer' }}>管网一张图 ›</a>} style={{ flex: 1.2 }}>
          <div className="dr-list">{(topZones || []).map((z, i) => <div key={z.id} className="dr-li" style={{ cursor: 'default' }}>
            <span className={'no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
            <div className="m"><b>{z.name} <span className="muted" style={{ fontSize: 11 }}>{z.district}</span></b><div className="dr-bar" style={{ marginTop: 4 }}><i style={{ width: z.highRisk / maxHR * 100 + '%', background: 'linear-gradient(90deg,#ff8a3d,#ff4d4f)' }} /></div></div>
            <span className="num" style={{ color: '#ff8a3d', width: 54, textAlign: 'right' }}>{z.highRisk}<span className="muted" style={{ fontSize: 11 }}>段</span></span></div>)}</div>
        </Panel>
      </div>
      <Panel title="排水孪生 · 片区态势" ext={<span>气泡=片区管网规模，颜色=平均风险；红点=疑似混接排口</span>} bodyStyle={{ padding: 0 }}>
        <MapBox mref={mref}>
          <div className="dr-ovl tr" style={{ minWidth: 200 }}>
            <div className="row"><span className="muted">农污站</span>{['running', 'offline', 'fault'].map(k => <span key={k} className="dr-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{RURAL_STATUS[k]} <b className="num">{ruralN(k)}</b></span>)}</div>
            <div className="row"><span className="muted">泵站　</span>{['running', 'standby', 'fault'].map(k => <span key={k} className="dr-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{PUMP_STATUS[k]} <b className="num">{pumpN(k)}</b></span>)}</div>
          </div>
          <div className="dr-ovl bl"><div className="row">{[[0, '低风险'], [40, '中'], [70, '高'], [85, '极高']].map(([v, n]) => <span key={v} className="dr-lg"><i className="dot" style={{ background: riskColor(v) }} />{n}</span>)}
            <span className="dr-lg"><i style={{ background: '#ffb547' }} />污水主干</span><span className="dr-lg"><i style={{ background: '#2fb4ff' }} />雨水主干</span></div></div>
        </MapBox>
      </Panel>
      <div className="dr-col">
        <Panel title="降雨过程（近72小时）" ext={<span>{rain.data?.stations ?? '--'} 个雨量站 · 面均累计 <b className="num" style={{ color: '#2ee6a6' }}>{fmt(rain.data?.series?.at(-1)?.cum, 1)}</b> mm</span>} style={{ flex: 1 }}>
          {rainO ? <Chart option={rainO} /> : <div className="loading">加载中…</div>}
        </Panel>
        <Panel title="监测超限告警" ext={<Tag c="red">{over.data?.total ?? '--'} 点超限</Tag>} style={{ flex: 1.15 }}>
          <div className="dr-list">{(over.data?.list || []).map(p => <div key={p.id} className="dr-li" style={{ cursor: 'default' }}>
            <Tag c={p.kind === 'gas' ? 'red' : p.kind === 'quality' ? 'orange' : 'yellow'}>{PT_KIND[p.kind]}</Tag>
            <div className="m"><b>{p.name}</b><span>{p.code} · 限值 {p.limit} {p.unit}</span></div>
            <span className="num" style={{ color: '#ff4d4f', fontSize: 16 }}>{p.last}<span className="muted" style={{ fontSize: 11 }}> {p.unit}</span></span>
            <span className="num" style={{ color: '#ff8a3d', width: 52, textAlign: 'right', fontSize: 12 }}>×{fmt(p.last / p.limit, 2)}</span></div>)}</div>
          {over.data && <Pager page={op} size={7} total={over.data.total} onChange={setOp} />}
        </Panel>
      </div>
    </div>
  </div>
}
