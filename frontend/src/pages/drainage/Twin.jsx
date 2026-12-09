// 排水孪生总览（T23 A 范式）：全屏片区态势地图 + 左右 HUD 浮层（资产概况 / 在线率 / 片区排行 · 降雨 / 泵站构成 / 超限告警）
// T24：地图由 Leaflet 迁移到 MapLibre 三维底座（components/map3d）；管网改用 /api/netgeo/lines（按拓扑串链，干管不再断开）
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudBar, HudRankBar, HudAlertList, HudChart, HudTag, HudDeepLink, Icon } from '../../components/hud'
import { useApi, http } from '../../api'
import { dapi } from './api'
import { MiniPager, riskColor, PT_KIND, PUMP_KIND, PUMP_STATUS, RURAL_STATUS, STATUS_COLOR, pieOpt, grad, tsLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, startFlow, bindInteraction, linesToFC, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import './drainage.css'
import './drainage-hud.css'

const OVER_SIZE = 7
// 主干管显示等级：缩放越小只显示越大的管径（链等级取链上最大管径，干管不会因局部变细而断开）
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0

export default function Twin() {
  const go = useNavigate()
  const ov = useApi(() => dapi.overview(), [])
  const zones = useApi(() => dapi.zonesAgg(), [])
  const rain = useApi(() => dapi.rainSeries(72), [])
  const [op, setOp] = useState(1)
  const over = useApi(() => dapi.pointsOver({ page: op, size: OVER_SIZE }), [op])
  const [geo, setGeo] = useState(null)
  const [zone, setZone] = useState(null)

  // 视窗变化 → 请求 /api/netgeo/lines（useMap3D 已防抖；这里取消过期请求）
  const geoCtl = useRef(null)
  const loadGeo = useCallback(v => {
    geoCtl.current?.abort()
    const c = new AbortController(); geoCtl.current = c
    const padX = (v.e - v.w) * 0.1, padY = (v.n - v.s) * 0.1
    http.get('/netgeo/lines', { params: { w: v.w - padX, s: v.s - padY, e: v.e + padX, n: v.n + padY, minDiameter: minDiaOf(v.z) }, signal: c.signal })
      .then(d => { if (geoCtl.current === c) setGeo(d) }).catch(() => {})
  }, [])
  useEffect(() => () => geoCtl.current?.abort(), [])

  const m = useMap3D({ zoom: 10, onViewport: loadGeo })
  const { map, ml, ready } = m
  const zonesRef = useRef([]); zonesRef.current = zones.data || []
  const lowRef = useRef(false); lowRef.current = m.lowEnd

  // 图层只建一次（数据为空），之后只 setData；点击 / hover 交互统一绑定
  useEffect(() => {
    if (!ready || !map || !ml) return
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    addPointLayer(map, 'zones', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.28, strokeColor: ['get', 'color'], strokeWidth: 1.5 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: 2.5, strokeColor: ['get', 'c'], strokeWidth: 1, opacity: 1 })
    addPointLayer(map, 'outs-dry', { data: EMPTY_FC, color: '#ff4d4f', radius: 4.5, strokeColor: '#ffffff', strokeWidth: 1, opacity: 1 })
    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const off = bindInteraction(map, ml, ['zones'], {
      tip: f => {
        const z = zonesRef.current.find(x => x.id === f.properties.id)
        return z ? `<b>${escapeHtml(z.name)}</b>（${escapeHtml(z.district)}）<br/>管网 ${fmt(z.lengthKm, 1)} km · 高风险 ${z.highRisk} 段<br/>排水户 ${z.households} · 泵站 ${z.pumps} · 排口 ${z.outfalls}` : null
      },
      onClick: f => { const z = zonesRef.current.find(x => x.id === f.properties.id); if (z) setZone(z) },
    })
    return () => { stopFlow(); off() }
  }, [ready, map, ml])

  // 管网 + 泵站 + 疑似混接排口（数据同原页面）
  useEffect(() => {
    if (!ready || !map || !geo) return
    setData(map, 'net', linesToFC(geo.lines))
    setData(map, 'pumps', fc((geo.pumps || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, { c: STATUS_COLOR[p.status] || '#2ee6a6' }))))
    setData(map, 'outs-dry', fc((geo.outfalls || []).filter(o => o.dryFlow && o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, {}))))
  }, [ready, map, geo])

  // 片区风险气泡（大小 = 管网规模，颜色 = 平均风险）
  useEffect(() => {
    if (!ready || !map || !zones.data) return
    const maxL = Math.max(...zones.data.map(z => z.lengthKm), 1)
    setData(map, 'zones', fc(zones.data.map(z => pointFeature(z.lng, z.lat, { id: z.id, color: riskColor(z.avgRisk + 15), r: 8 + 18 * Math.sqrt(z.lengthKm / maxL) }))))
    m.fitPoints(zones.data.map(z => [z.lng, z.lat]))
    // eslint-disable-next-line
  }, [ready, map, zones.data])

  const o = ov.data
  const sumN = a => (a || []).reduce((x, y) => x + y.n, 0)
  const segLen = (o?.segments || []).reduce((x, y) => x + y.v, 0)
  const ptTotal = sumN(o?.points), ptOnline = (o?.points || []).reduce((x, y) => x + y.v, 0)
  const ptRate = ptTotal ? ptOnline / ptTotal * 100 : null
  const pumpN = k => o?.pumpStatus?.find(x => x.k === k)?.n || 0
  const ruralN = k => o?.rural?.find(x => x.k === k)?.n || 0

  const rainO = useMemo(() => {
    const s = rain.data?.series; if (!s) return null
    return {
      grid: { left: 40, right: 44, top: 30, bottom: 26 }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: s.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10 } },
      yAxis: [{ type: 'value', name: 'mm/h' }, { type: 'value', name: '累计mm', splitLine: { show: false } }],
      series: [
        { name: '面均雨强', type: 'bar', data: s.map(x => x.avg), barMaxWidth: 6, itemStyle: { color: grad('#38bdf8', 'rgba(56,189,248,.2)') } },
        { name: '最大站雨强', type: 'line', data: s.map(x => x.max), showSymbol: false, lineStyle: { width: 1, color: '#fbbf24' } },
        { name: '面均累计', type: 'line', yAxisIndex: 1, data: s.map(x => x.cum), showSymbol: false, smooth: true, lineStyle: { color: '#34d399' }, areaStyle: { color: grad('rgba(52,211,153,.25)', 'rgba(52,211,153,0)') } },
      ],
    }
  }, [rain.data])
  const pumpO = useMemo(() => o && pieOpt(o.pumps.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'], radius: ['42%', '66%'] }), [o])
  const topZones = useMemo(() => zones.data && [...zones.data].sort((a, b) => b.highRisk - a.highRisk).slice(0, 7), [zones.data])
  const focusZone = z => { setZone(z); m.flyTo([z.lng, z.lat], Math.max(map ? map.getZoom() : 12, 12)) }

  const overItems = over.data ? over.data.list.map(p => ({
    id: p.id, lv: p.kind === 'gas' ? 1 : p.kind === 'quality' ? 2 : 3,
    tag: <HudTag c={p.kind === 'gas' ? 'red' : p.kind === 'quality' ? 'orange' : 'yellow'}>{PT_KIND[p.kind] || p.kind}</HudTag>,
    title: `${p.name} · ${p.last} ${p.unit}（限值 ${p.limit}）`,
    time: `×${fmt(p.last / p.limit, 2)}`,
  })) : null

  const left = <>
    <HudPanel title="资产与风险概况" icon="db" ext={<span className="num">{o?.zones ?? '--'} 个片区</span>} style={{ flex: 'none' }}>
      <HudKv cols={3} items={[
        { k: '检查井', v: o?.manholes, unit: '座', n: 0 },
        { k: '异常检查井', v: o?.manholeAbnormal, unit: '座', n: 0, color: 'var(--hud-warn)' },
        { k: '高风险管段', v: o?.highRisk, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '平均风险', v: o?.avgRisk, n: 1 },
        { k: '许可异常', v: o?.permitBad, unit: '户', n: 0, color: 'var(--hud-warn)' },
        { k: '农污达标率', v: o && o.ruralTotal ? o.ruralCompliant / o.ruralTotal * 100 : null, unit: '%', n: 1, color: 'var(--hud-ok)' },
      ]} />
    </HudPanel>
    <HudPanel title="监测点在线率" icon="activity" ext={<span className="num">{fmt(ptTotal, 0)} 个监测点</span>} style={{ flex: 'none' }}>
      {!o ? <div className="hud-skel" style={{ height: 110 }} /> : !o.points?.length ? <div className="hud-empty">暂无监测点</div>
        : <div className="hud-bars">{o.points.map(p => { const r = p.n ? p.v / p.n * 100 : 0
          return <HudBar key={p.k} name={`${PT_KIND[p.k] || p.k} ${p.v}/${p.n}`} v={r} max={100} unit="%" c={r < 93 ? 'warn' : 'ok'} /> })}</div>}
    </HudPanel>
    <HudPanel title="片区高风险管段排行" icon="chart" ext={<span className="hud-chip" onClick={() => go('/drainage/network')}>管网一张图 <Icon n="arrowRight" s={12} /></span>} flex={1}>
      <HudRankBar items={topZones ? topZones.map(z => ({ id: z.id, name: z.name, v: z.highRisk, z })) : null} unit="段" n={0} c="danger" limit={7}
        onItem={x => focusZone(x.z)} empty="暂无片区数据" />
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="降雨过程（近72小时）" icon="cloudRain" ext={<span>{rain.data?.stations ?? '--'} 站 · 累计 <b className="num t-ok">{fmt(rain.data?.series?.at(-1)?.cum, 1)}</b> mm</span>} flex={1}>
      {rainO ? <HudChart option={rainO} /> : rain.data ? <div className="hud-empty">暂无降雨数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="泵站构成" icon="pump" ext={<span className="num">泵组 {fmt(o?.pumpDevices, 0)} 台</span>} style={{ flex: 'none', height: 200 }}>
      {pumpO ? <HudChart option={pumpO} /> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="监测超限告警" icon="alert" ext={<HudTag c="red">{over.data?.total ?? '--'} 点超限</HudTag>} flex={1.3}>
      <div className="drh-scroll"><HudAlertList items={overItems} empty="当前无超限监测点" /></div>
      {over.data && over.data.total > OVER_SIZE && <MiniPager page={op} size={OVER_SIZE} total={over.data.total} onChange={setOp} />}
      <HudDeepLink to="/biz/work/alarms">预警处置 · 去业务系统办理</HudDeepLink>
    </HudPanel>
  </>

  return <HudStage bg={<Map3D m={m} />}>
    <HudCols left={left} right={right} />
    <div className="drh-mid">
      <HudKpis>
        <HudKpi k="排水管网" icon="pipe" v={segLen || null} n={0} unit="km" sub={`${fmt(sumN(o?.segments), 0)} 段 · ${o?.zones ?? '--'} 片区`} />
        <HudKpi k="泵站调蓄" icon="pump" v={o ? sumN(o.pumps) : null} n={0} unit="座" sub={`运行 ${pumpN('running')} · 故障 ${pumpN('fault')}`} glow={pumpN('fault') ? 'danger' : undefined} />
        <HudKpi k="排口" icon="drop" v={o ? sumN(o.outfalls) : null} n={0} unit="个" sub={`疑似混接 ${o?.outfallDry ?? '--'}`} glow={o?.outfallDry ? 'warn' : undefined} />
        <HudKpi k="排水户" icon="building" v={o?.households} n={0} unit="户" sub={`重点 ${fmt(o?.householdKey, 0)} · 高风险 ${fmt(o?.householdHigh, 0)}`} />
        <HudKpi k="监测点在线率" kind="gauge" v={ptRate} pct={ptRate} unit="%" ringColor="var(--hud-ok)" sub={`超限 ${o?.pointsOver ?? '--'} 点 · 泵组故障 ${fmt(o?.pumpDevFault, 0)}`} />
      </HudKpis>
      <div className="drh-row">
        <span />
        <div className="drh-float">
          <div className="row"><span className="t-muted">农污站</span>{['running', 'offline', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{RURAL_STATUS[k]} <b className="num">{ruralN(k)}</b></span>)}</div>
          <div className="row"><span className="t-muted">泵站　</span>{['running', 'standby', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{PUMP_STATUS[k]} <b className="num">{pumpN(k)}</b></span>)}</div>
        </div>
      </div>
    </div>
    <div className="drh-bl drh-float">
      <div className="row"><span className="t-muted">片区风险</span>{[[0, '低'], [40, '中'], [70, '高'], [85, '极高']].map(([v, n]) => <span key={v} className="drh-lg"><i className="dot" style={{ background: riskColor(v) }} />{n}</span>)}</div>
      <div className="row"><span className="drh-lg"><i style={{ background: '#ffb547' }} />污水主干</span><span className="drh-lg"><i style={{ background: '#2fb4ff' }} />雨水主干</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />疑似混接排口</span><span className="t-muted">气泡大小=管网规模</span></div>
    </div>
    {zone && <div className="hud-map-popup drh-pop">
      <div className="drh-pop-h"><span>{zone.name} <span className="t-muted" style={{ fontSize: 12, fontWeight: 400 }}>{zone.district}</span></span>
        <span className="drh-x" onClick={() => setZone(null)} title="关闭"><Icon n="x" s={14} /></span></div>
      <HudKv cols={3} items={[
        { k: '管网', v: zone.lengthKm, unit: 'km', n: 1 },
        { k: '高风险', v: zone.highRisk, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '平均风险', v: zone.avgRisk, n: 1, color: riskColor(zone.avgRisk + 15) },
        { k: '排水户', v: zone.households, unit: '户', n: 0 },
        { k: '泵站', v: zone.pumps, unit: '座', n: 0 },
        { k: '排口', v: zone.outfalls, unit: '个', n: 0 },
      ]} />
      <HudDeepLink to="/biz/archive/household" params={{ zoneId: zone.id }}>排水户档案 · 去业务系统办理</HudDeepLink>
    </div>}
  </HudStage>
}
