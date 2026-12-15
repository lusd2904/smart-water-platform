import P5BPanel from '../drainage/P5BPanel'
// 水源水厂（T25 双视图）：
// 1. 原水一张图（?view=raw，X42+S01+X43）：A 范式全屏 Map3D「水源→连贯原水管→原水泵站→水厂」+ 取水许可余量与切换 + 水源在线四项
// 2. 制水生产（?view=plant，S02+S03+X44）：6 阶段实时工艺剖面 + 过程曲线 + GB 5749-2022 出厂水 14 项全检合格灯
import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Chart, DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudBar, HudKv, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import {
  addLineLayer, addPointLayer, bindInteraction,
  setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { useApi } from '../../api'
import { supApi } from './api'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupField, SupRole, usePerm, supLoadColor, supRateColor, SUP_LEGEND, supGrad, SUP_C,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import './source.css'
import PlantScada from './pro/PlantScada'

const WaterPlant3D = React.lazy(() => import('./twin3d/WaterPlant3D'))

const CLS = ['', 'Ⅰ', 'Ⅱ', 'Ⅲ', 'Ⅳ', 'Ⅴ']
const loadCls = v => v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
const PLANT_STAGE_STYLE = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 0, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
const HUD_GLASS = { background: 'rgba(11,26,49,.56)' }
const STORM_BANDS = [[8, '小雨'], [18, '中雨'], [35, '大雨'], [50, '暴雨'], [70, '大暴雨'], [Infinity, '特大暴雨']]
function stormGrade(rainMmH) {
  const rain = Number(rainMmH) || 0
  if (rain <= 0) return { level: 0, name: '晴天基准' }
  const index = STORM_BANDS.findIndex(([max]) => rain < max)
  const i = index < 0 ? STORM_BANDS.length - 1 : index
  return { level: i + 1, name: STORM_BANDS[i][1] }
}
function supplyStormAdvice(rainMmH, durationH, measuredTurb) {
  const rain = Math.max(0, Number(rainMmH) || 0)
  const hours = Math.max(0, Number(durationH) || 0)
  const intensity = Math.min(1, rain / 100)
  const lag = 1 - Math.exp(-(hours || 0.2) / 1.35)
  const turbUp = rain <= 0 ? 0 : Math.round((8 + 92 * Math.pow(intensity, 1.05)) * (0.35 + 0.65 * Math.max(lag, 0.12)))
  const measured = Number(measuredTurb)
  const expect = Number.isFinite(measured) ? Math.round((measured + turbUp) * 10) / 10 : null
  const dose = rain <= 0 ? 0 : Math.round((0.3 + turbUp / 16) * 10) / 10
  const backwash = turbUp >= 48 || rain >= 50 ? '立即准备反冲洗，缩短滤程' : turbUp >= 16 || rain >= 18 ? '水损上升时启动反冲洗' : '维持常规反冲洗周期'
  return { turbUp, expect, dose, backwash }
}
function RawStormStrip({ storm, measuredTurb }) {
  const rain = Number(storm.state?.rainMmH) || 0
  if (rain <= 0) return null
  const grade = stormGrade(rain)
  const advice = supplyStormAdvice(rain, storm.state?.durationH, measuredTurb)
  return <div role="status" aria-label="本地暴雨原水推演（非实测）" style={{ flex: 'none', display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center', marginTop: 8, padding: '6px 10px', borderRadius: 8, border: '1px solid rgba(251,191,36,.45)', background: 'rgba(69,36,8,.42)', color: '#fde68a', fontSize: 12, lineHeight: 1.45 }}>
    <b style={{ color: '#fbbf24' }}>本地暴雨原水推演（非实测）</b>
    <span>{grade.level}/6 档 · {grade.name} · {Math.round(rain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
    <span>原水浊度预计 +{advice.turbUp} NTU{advice.expect != null ? `（约 ${fmt(advice.expect, 1)} NTU）` : ''}</span>
    <span>混凝剂投加增量 +{fmt(advice.dose, 1)} mg/L</span>
    <span>反冲洗：{advice.backwash}</span>
    <span>与水厂三维读取同一本地暴雨状态，不替代在线四项实测</span>
  </div>
}

export default function Source() {
  const { pathname, search } = useLocation()
  const go = useNavigate()
  const qView = new URLSearchParams(search).get('view')
  const mode = (qView === 'raw' || (pathname === '/supply/raw' && qView !== 'plant')) ? 'raw' : 'plant'
  const setMode = v => go(`/supply/source?view=${v}`, { replace: true })

  return mode === 'raw' ? <RawWaterView onSwitch={setMode} /> : <PlantProcessView onSwitch={setMode} />
}

// ---------------- 视图一：原水一张图（X42 + S01 + X43） ----------------
function RawWaterView({ onSwitch }) {
  const raw = useApi(() => supApi.rawWater(), [])
  const storm = useStormSim()
  const perm = usePerm(supApi.perm)
  const d = raw.data
  const k = d?.kpi || {}
  const sources = d?.sources || []
  const [selSrc, setSelSrc] = useState(null)
  const [pop, setPop] = useState(false)
  const curSrc = sources.find(s => s.id === selSrc) || sources[0]
  const ser = useApi(() => curSrc ? supApi.sourceSeries(curSrc.id) : Promise.resolve(null), [curSrc?.id])

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkLayer = useRef(null)
  const pick = id => { setSelSrc(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map)
    landmarkLayer.current = addThreeLandmarkLayer(map, ml, 'sup-raw-3d', { items: [], lowEnd: m.lowEnd })
    addLineLayer(map, 'raw-pipe', {
      data: EMPTY_FC, colors: { normal: '#38bdf8', backup: '#fb923c', warn: '#f87171' },
      widthStops: [[800, 2.6], [1200, 4], [1800, 5.2]], opacity: 0.9, flow: true,
    })
    addPointLayer(map, 'raw-sel', { data: EMPTY_FC, color: '#ffffff', radius: 15, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'raw-pt', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const stopFlow = startFlow(map, 'raw-pipe-flow')
    const off = bindInteraction(map, ml, ['raw-pt', 'raw-pipe-base'], {
      tip: f => {
        const p = f.properties || {}
        if (p.ftype === 'pipe') return `<b>${escapeHtml(p.name)}</b><br/>管径 DN${p.diameter} · ${fmt(+p.lengthKm, 2)} km · 流量 ${fmt(+p.flowM3h, 0)} m³/h`
        if (p.kind === 'plant') return `<b>${escapeHtml(p.name)}</b><br/>规模 ${fmt(+p.capacity, 0)} 万m³/d · 供水 ${fmt(+p.output, 0)} m³/h`
        if (p.kind === 'pump') return `<b>${escapeHtml(p.name)}</b><br/>运行 ${p.pumpsOn}/${p.pumpsTotal} 台 · 扬程 ${fmt(+p.headM, 1)} m · ${fmt(+p.flowM3h, 0)} m³/h`
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.srcKind)}）<br/>许可余量 ${fmt(+p.remainWanM3, 0)} 万m³ (${fmt(+p.quotaPct, 1)}%)<br/>浊度 ${fmt(+p.turb, 1)} NTU · pH ${fmt(+p.ph, 2)} · 水温 ${fmt(+p.temp, 1)}℃`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.kind === 'source' && p.id) pickRef.current(Number(p.id))
      },
    })
    return () => { stopFlow(); off(); landmarkLayer.current?.remove?.(); landmarkLayer.current = null; cityStyle?.remove?.() }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    if (!ready || !map || !d) return
    setData(map, 'raw-pipe', fc((d.rawPipes || []).filter(p => p.path?.length > 1).map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: { ftype: 'pipe', id: p.id, kind: p.status || 'normal', d: p.diameter, name: p.name, diameter: p.diameter, lengthKm: p.lengthKm, flowM3h: p.flowM3h },
    }))))
    setData(map, 'raw-pt', fc([
      ...sources.filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
        kind: 'source', id: s.id, name: s.name, srcKind: s.kind, remainWanM3: s.remainWanM3, quotaPct: s.quotaPct,
        turb: s.turb, ph: s.ph, temp: s.temp,
        c: s.issues?.length ? SUP_C.warn : (s.kind === '应急备用' ? SUP_C.orange : SUP_C.primary),
        r: s.kind === '应急备用' ? 7.5 : 9,
      })),
      ...(d.rawPumps || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        kind: 'pump', name: p.name, pumpsOn: p.pumpsOn, pumpsTotal: p.pumpsTotal, headM: p.headM, flowM3h: p.flowM3h,
        c: p.status === 'running' ? SUP_C.ok : SUP_C.muted, r: 6,
      })),
      ...(d.plants || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        kind: 'plant', name: p.name, capacity: p.capacity, output: p.output, c: SUP_C.aqua, r: 7,
      })),
    ]))
    landmarkLayer.current?.update?.([
      ...sources.filter(s => s.lng && s.lat).map(s => ({
        kind: 'source', id: s.id, name: s.name, lng: s.lng, lat: s.lat,
        state: s.issues?.length ? 'alert' : s.switchStatus,
      })),
      ...(d.rawPumps || []).filter(p => p.lng && p.lat).map(p => ({
        kind: 'pump', id: p.id, name: p.name, lng: p.lng, lat: p.lat, state: p.status,
      })),
      ...(d.plants || []).filter(p => p.lng && p.lat).map(p => ({
        kind: 'waterplant', id: p.id, name: p.name, lng: p.lng, lat: p.lat, state: p.status,
      })),
    ])
  }, [ready, map, d])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'raw-sel', fc(curSrc?.lng && curSrc?.lat ? [pointFeature(curSrc.lng, curSrc.lat, {})] : []))
  }, [ready, map, curSrc?.id, d])

  const fitPts = useMemo(() => d ? [...sources, ...(d.plants || [])].map(x => [x.lng, x.lat]) : [], [d])
  useSupFit3D(m, fitPts, d && 'ok', { pad: SUP_FIT_PAD })

  const serO = useMemo(() => {
    const rows = ser.data?.series
    if (!rows?.length) return null
    return {
      grid: { left: 46, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis(),
      yAxis: [supValAxis('浊度 NTU'), supValAxis('pH / 水温', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('原水浊度', rows.map(r => [r.ts, r.turb]), SUP_C.warn, { areaStyle: { color: supGrad('251,191,36', 0.2) } }),
        supLine('pH', rows.map(r => [r.ts, r.ph]), SUP_C.ai, { yAxisIndex: 1 }),
        supLine('水温 ℃', rows.map(r => [r.ts, r.temp]), SUP_C.aqua, { yAxisIndex: 1 }),
      ],
    }
  }, [ser.data])

  const srcCols = [
    { k: 'name', t: '水源地', r: r => <span className="sup-ell" style={{ maxWidth: 110 }} title={r.permitNo}>{r.name}</span> },
    { k: 'switchStatus', t: '切换', w: 62, r: r => <HudTag c={r.switchStatus === '主供' ? 'green' : r.switchStatus === '待命' ? 'gray' : 'cyan'}>{r.switchStatus}</HudTag> },
    { k: 'quotaPct', t: '许可进度', w: 96, r: r => <span className="num">{fmt(r.ytdIntakeWanM3, 0)}/{fmt(r.annualQuotaWanM3, 0)}</span> },
    { k: 'remainWanM3', t: '余量', w: 58, r: r => <span className="num t-aqua">{fmt(r.remainWanM3, 0)}</span> },
  ]

  const kpis = <HudKpis>
    <SupKpi k="水源与原水泵站" icon="drop" v={k.sources != null ? `${k.sources} / ${k.rawPumps}` : null} unit="处/座" sub={`原水干管 ${k.rawPipes ?? '--'} 条`} />
    <SupKpi k="年取水许可总量" icon="clipboard" v={k.annualQuotaWanM3 != null ? fmt(k.annualQuotaWanM3, 0) : null} unit="万m³" sub={`已用 ${fmt(k.ytdIntakeWanM3, 0)} 万m³`} />
    <HudKpi kind="gauge" k="许可额度消耗率" icon="gauge" v={k.quotaPct} pct={k.quotaPct} n={1} unit="%" ringColor={k.quotaPct > 85 ? SUP_C.warn : SUP_C.primary}
      sub={`剩余额度 ${fmt(k.remainWanM3, 0)} 万m³`} />
    <SupKpi k="主备切换 / 联供" icon="route" v={k.switchingCount} n={0} unit="处" c={SUP_C.aqua} sub="原水管线联通保障" />
    <SupKpi k="水源风险预警" icon="alert" v={k.warnCount} n={0} unit="处" c={k.warnCount ? SUP_C.warn : SUP_C.ok} sub="藻密度 / 水位 / 许可" glow={k.warnCount ? 'warn' : undefined} />
  </HudKpis>

  const left = <>
    <HudPanel title="取水许可台账与切换状态(S01)" icon="clipboard" flex={1.1} ext={<SupRole perm={perm} />} style={HUD_GLASS}>
      <div className="sup-tb"><DataTable columns={srcCols} rows={sources} selected={curSrc?.id} onRow={r => pick(r.id)} /></div>
      <div className="sup-mute" style={{ marginTop: 6 }}>{d?.caliber}</div>
    </HudPanel>
    <HudPanel title="原水泵站运行(X42)" icon="pump" flex={0.9} style={HUD_GLASS}>
      <div className="sup-cards" style={{ gridTemplateColumns: '1fr' }}>
        {(d?.rawPumps || []).map(p => <div key={p.id} className="sup-card">
          <div className="t"><b>{p.name}</b><HudTag c={p.status === 'running' ? 'green' : 'gray'}>{p.status === 'running' ? '运行' : '待命'}</HudTag></div>
          <div className="d">运行 {p.pumpsOn}/{p.pumpsTotal} 台 · 流量 {fmt(p.flowM3h, 0)} m³/h · 压力 {fmt(p.outPressMPa, 3)} MPa · 功率 {fmt(p.powerKw, 0)} kW</div>
        </div>)}
      </div>
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={curSrc ? `${curSrc.name} · 在线四项(X43)` : '水源监测'} icon="flask" flex="none" style={HUD_GLASS}>
      <div style={{ marginBottom: 6 }}><HudTag c="yellow">ext_seed 在线四项演示口径 · 非考核</HudTag></div>
      {curSrc ? <HudKv cols={3} items={[
        { k: '原水浊度', v: curSrc.turb, unit: 'NTU', n: 2 },
        { k: '前加氯/余氯', v: curSrc.cl, unit: 'mg/L', n: 2 },
        { k: 'pH / 水温', v: `${fmt(curSrc.ph, 2)} / ${fmt(curSrc.temp, 1)}℃` },
        { k: '氨氮 / CODMn', v: `${fmt(curSrc.nh3, 2)} / ${fmt(curSrc.codMn, 1)}` },
        { k: '藻密度 / 嗅味', v: `${fmt(curSrc.algae, 0)} / ${curSrc.odorLevel}级` },
        { k: '许可余量', v: curSrc.remainWanM3, unit: '万m³', n: 0, color: SUP_C.aqua },
      ]} /> : <div className="hud-empty">暂无水源</div>}
      <RawStormStrip storm={storm} measuredTurb={curSrc?.turb} />
    </HudPanel>
    <HudPanel title={curSrc ? `${curSrc.name} · 近 24h 水质趋势` : '24h 趋势'} icon="activity" flex={1} style={HUD_GLASS} bodyStyle={{ padding: '6px 8px' }}>
      {serO ? <Chart option={serO} /> : <div className="hud-empty">{ser.error || '加载中…'}</div>}
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={left} right={right}>
    <P5BPanel domain="supply" topic="source" title="加药 · 反冲洗 · 排泥 · 矾花" />
    <EightMapsBar active="raw" stage extra={<SupSeg value="raw" onChange={onSwitch} options={[['raw', '原水一张图'], ['plant', '制水生产']]} />} />
    <SupFloat pos="tl" style={{ top: 168, left: 424, maxWidth: 320, background: 'rgba(11,26,49,.5)' }}>
      <div className="row">
        <span className="sup-lg"><i className="ln" style={{ background: '#38bdf8' }} />主供原水管</span>
        <span className="sup-lg"><i className="ln" style={{ background: '#fb923c' }} />备用水源连线</span>
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />原水泵站</span>
        <span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />自来水厂</span>
      </div>
    </SupFloat>
    {pop && curSrc && <SupPop icon="drop" title={curSrc.name} sub={`${curSrc.permitNo || ''} · ${curSrc.switchStatus}`} color={SUP_C.primary}
      onClose={() => setPop(false)} rows={[
        ['取水许可进度', `${fmt(curSrc.ytdIntakeWanM3, 0)} / ${fmt(curSrc.annualQuotaWanM3, 0)} 万m³ (${fmt(curSrc.quotaPct, 1)}%)`],
        ['水位 / 警戒下限', `${fmt(curSrc.level, 2)} / ${fmt(curSrc.lowLevel, 1)} m`],
        ['在线四项(X43)', `浊度 ${fmt(curSrc.turb, 1)} · 余氯 ${fmt(curSrc.cl, 2)} · pH ${fmt(curSrc.ph, 2)} · ${fmt(curSrc.temp, 1)}℃`],
        ['类别 · 藻密度', `${CLS[curSrc.waterClass] || curSrc.waterClass}类 · ${fmt(curSrc.algae, 0)} 万个/L`],
      ]} foot={<HudDeepLink to="/biz/work/alarms" params={{ kind: 'source', id: curSrc.id }}>去业务系统查看水源档案</HudDeepLink>} />}
  </SupStage3D>
}

// ---------------- 视图二：制水生产与出厂全项（S02 + S03 + X44） ----------------
function PlantProcessView({ onSwitch }) {
  const sv = useApi(() => supApi.source(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const storm = useStormSim()
  const perm = usePerm(supApi.perm)
  const d = sv.data
  const k = d?.kpi || {}
  const plants = d?.plants || []
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('proc') // proc | output | quality
  const [rtab, setRtab] = useState('gb5749') // gb5749 | src
  const [plantView, setPlantView] = useState('2d')
  const [processTab, setProcessTab] = useState('scada')
  const [immersive, setImmersive] = useState(false)
  useEffect(() => {
    if (!immersive) return
    const close = event => { if (event.key === 'Escape') setImmersive(false) }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [immersive])
  const cur = plants.find(p => p.id === sel) || plants[0]
  const ser = useApi(() => cur ? supApi.plantSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const proc = useApi(() => cur ? supApi.plantProcess(cur.id) : Promise.resolve(null), [cur?.id])
  const loading = <div className={sv.error ? 'hud-empty' : 'loading'}>{sv.error || '加载中…'}</div>

  const pd = proc.data && Number(proc.data.plant?.id) === Number(cur?.id) ? proc.data : null
  const gb = pd?.gb5749 || {}

  const serO = useMemo(() => {
    if (metric === 'proc' && pd?.series?.length) {
      const x = pd.series
      return {
        grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis(),
        yAxis: [supValAxis('浊度 / 水损'), supValAxis('接触(min) / 液位(%)', { position: 'right', splitLine: { show: false } })],
        series: [
          supLine('沉淀浊度 NTU', x.map(r => [r.ts, r.coagTurb]), SUP_C.warn),
          supLine('滤池水损 m', x.map(r => [r.ts, r.headLoss]), SUP_C.primary),
          supLine('接触时间 min', x.map(r => [r.ts, r.contactMin]), SUP_C.ok, { yAxisIndex: 1, markLine: supLimit(30, '接触≥30min', SUP_C.ok) }),
          supLine('清水池 %', x.map(r => [r.ts, r.tankPct]), SUP_C.ai, { yAxisIndex: 1 }),
        ],
      }
    }
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 52, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'output') return { ...base,
      yAxis: supValAxis('m³/h', { scale: false }),
      series: [supLine('出水量', x.map(r => [r.ts, r.output]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191') }, markLine: supLimit(s.capH, '设计能力 ' + fmt(s.capH, 0), SUP_C.orange) })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [supLine('余氯', x.map(r => [r.ts, r.cl]), SUP_C.ok, { markLine: supLimit(0.3, '余氯≥0.3') }), supLine('浊度', x.map(r => [r.ts, r.turb]), SUP_C.warn, { yAxisIndex: 1 })] }
  }, [pd, ser.data, metric])

  const gbCols = [
    { k: 'itemName', t: '检测项目(GB 5749)', r: r => <span>{r.itemName}</span> },
    { k: 'sourceType', t: '来源', w: 54, r: r => <HudTag c={r.sourceType === 'online' ? 'cyan' : 'gray'}>{r.sourceType === 'online' ? 'SCADA' : '化验'}</HudTag> },
    { k: 'value', t: '实测值', w: 74, r: r => <span className="num" style={{ color: r.pass ? undefined : SUP_C.danger }}>{fmt(r.value, 2)} {r.unit}</span> },
    { k: 'limitText', t: '国标限值', w: 92, r: r => <span className="num sup-mute">{r.limitText}</span> },
    { k: 'pass', t: '判定', w: 54, r: r => r.pass ? <HudTag c="green">合格</HudTag> : <HudTag c="red">超标</HudTag> },
  ]

  const lc = k.load != null ? supLoadColor(k.load) : undefined
  const qc = k.qualityRate != null ? supRateColor(k.qualityRate) : undefined

  const measuredRawTurb = raw.data?.sources?.[0]?.turb
  return <div className="sup-ce sup-source-page">
    <div style={{ display: 'flex', justifyContent: 'flex-end' }}><HudTag c="yellow">ext_seed / 估算过程值 · 演示口径 · 非考核</HudTag></div>
    <EightMapsBar active="plant" extra={<>
      <span className="sup-mute" style={{ marginLeft: 8 }}>切换视图</span>
      <SupSeg value="plant" onChange={onSwitch} options={[['raw', '原水一张图(X42)'], ['plant', '制水与GB 5749']]} />
      <span className="sup-mute" style={{ marginLeft: 8 }}>水厂</span>
      <HudDropdown value={cur?.id} icon="factory" menuWidth={260} onChange={setSel} label={plants.length ? undefined : '暂无水厂'}
        items={plants.map(p => ({ k: p.id, t: p.name, r: fmt(p.load, 0) + '%' }))} />
      <P5BPanel domain="supply" topic="source" title="加药 · 反冲洗 · 排泥 · 矾花" compact />
    </>} />

    <HudKpis>
      <SupKpi k="水源与设计规模" icon="drop" v={k.sources} unit="处" sub={`水厂 ${k.plants ?? '--'} 座 · ${fmt(k.capacity, 0)} 万m³/d`} />
      <HudKpi kind="dual" k="水厂当前出水" icon="factory" sv={[
        { k: '折日出水', v: k.output, unit: '万m³/d', n: 2, color: SUP_C.aqua },
        { k: '接触时间(≥30)', v: gb.contactMin, unit: 'min', n: 1, color: (gb.contactMin || 0) >= 30 ? SUP_C.ok : SUP_C.danger },
      ]} />
      <HudKpi kind="gauge" k="综合负荷率" icon="gauge" v={k.load} unit="%" n={1} pct={k.load} ringColor={lc} color={lc} sub="出水 / 设计规模" />
      <HudKpi kind="gauge" k="出厂在线达标" icon="shield" v={k.qualityRate} unit="%" n={1} pct={k.qualityRate} ringColor={qc} color={qc} sub="GB 5749-2022 表4" glow={rateGlow(k.qualityRate)} />
      <SupKpi k="GB 5749 全项检核(S03)" icon="flask" v={gb.total ? `${gb.pass}/${gb.total}` : '--'} unit="项"
        c={gb.fail ? SUP_C.danger : gb.hasLabData || gb.testedCount > 0 ? SUP_C.ok : SUP_C.warn} glow={gb.fail ? 'danger' : undefined}
        sub={gb.fail ? `超标：${(gb.failedItems || []).join('、')}` : gb.hasLabData || gb.testedCount > 0 ? '全项达标 · 含微生物/毒理' : '待化验 · 无检测数据'} />
    </HudKpis>

    <div className="sup-grid sup-source-grid">
      <HudPanel title={cur ? cur.name + ' · ' + (plantView === '3d' ? '水厂三维孪生' : processTab === 'scada' ? '高程工艺 SCADA' : '工艺过程趋势') + '(S02)' : '水厂工艺剖面'} icon="activity"
        className={'sup-plant-panel' + (plantView === '3d' ? ' is-3d' : '') + (immersive ? ' sup-source-stage' : '')}
        style={{ gridColumn: 'span 2', ...(immersive ? PLANT_STAGE_STYLE : {}) }}
        ext={<div className="sup-3d-switch" role="group" aria-label="水厂视图">
          <button type="button" className={plantView === '3d' ? 'on' : ''} aria-pressed={plantView === '3d'} onClick={() => { setPlantView('3d'); setImmersive(true) }}>🏗️ 三维水厂孪生</button>
          <button type="button" className={plantView === '2d' && processTab === 'scada' ? 'on' : ''} aria-pressed={plantView === '2d' && processTab === 'scada'} onClick={() => { setPlantView('2d'); setProcessTab('scada'); setImmersive(false) }}>2D SCADA</button>
          <button type="button" className={plantView === '2d' && processTab === 'trend' ? 'on' : ''} aria-pressed={plantView === '2d' && processTab === 'trend'} onClick={() => { setPlantView('2d'); setProcessTab('trend'); setImmersive(false) }}>过程趋势</button>
          <button type="button" className={'sup-3d-full-toggle' + (immersive ? ' sup-source-return' : '')} aria-pressed={immersive} onClick={() => setImmersive(v => !v)}>{immersive ? '← 返回制水生产' : plantView === '3d' ? '全屏沉浸' : '展开工艺'}</button>
        </div>}>
        {plantView !== '3d' && <RawStormStrip storm={storm} measuredTurb={measuredRawTurb ?? cur?.turb} />}
        {plantView === '3d' ? <div className="sup-3d-wrap">
          <Suspense fallback={<div className="loading">自来水厂三维孪生加载中…</div>}>
            <WaterPlant3D plant={cur} processData={pd} loading={proc.loading} immersive={immersive} />
          </Suspense>
        </div> : !pd ? loading : processTab === 'scada' ? <PlantScada key={cur?.id} plant={cur} process={pd} rawData={raw.data} /> : <>
          <div className="sup-proc">
            {(pd.stages || []).map(st => <div key={st.step} className={'sup-proc-step' + (st.ok ? '' : ' bad')}>
              <div className="hd"><span>{st.step}.{st.name}</span><HudTag c={st.ok ? 'green' : 'red'}>{st.ok ? '正常' : '超限'}</HudTag></div>
              <div className="val">{fmt(st.value, 2)} <small style={{ fontSize: 11, color: '#94b2d0', fontWeight: 400 }}>{st.unit}</small></div>
              <div className="sub">{st.metric} · {st.limit}</div>
              <div className="sub">{st.detail}</div>
            </div>)}
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <SupSeg value={metric} onChange={setMetric} options={[['proc', 'S02 工艺过程(浊度/水损/接触/液位)'], ['output', '出水量'], ['quality', '余氯/浊度']]} />
            <span className="sup-mute" style={{ marginLeft: 'auto' }}>{pd.dataMeta?.note}</span>
          </div>
          <div style={{ flex: 1, minHeight: 0, marginTop: 6 }}>{serO ? <Chart option={serO} /> : loading}</div>
        </>}
      </HudPanel>

      <HudPanel title="水厂运行列表（点击切换）" icon="factory" ext={<SupRole perm={perm} />} style={HUD_GLASS}>
        {!d ? loading : <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(2,minmax(0,1fr))' }}>
          {plants.map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
            <div className="t"><b title={p.name}>{p.name}</b>{p.ok ? <HudTag c="green">达标</HudTag> : <HudTag c="red">超标</HudTag>}</div>
            <HudBar v={p.load} max={100} unit="%" n={0} c={loadCls(p.load)} />
            <div className="d">浊度 {fmt(p.turb, 2)} · 余氯 {fmt(p.cl, 2)} · 压力 {fmt(p.press, 3)} MPa</div>
          </div>)}
        </div>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 出厂水 GB 5749-2022 全项(S03/X44)` : 'GB 5749 全项'} icon="flask" style={HUD_GLASS}
        ext={<HudTag c={gb.allPass ? 'green' : !gb.hasLabData && !gb.testedCount ? 'yellow' : 'red'}>{gb.allPass ? '全部合格' : !gb.hasLabData && !gb.testedCount ? '待化验 · 无检测数据' : `超标 ${gb.fail || 0} 项`}</HudTag>}>
        <div className="sup-tb"><DataTable columns={gbCols} rows={gb.items} rowKey="id" /></div>
        <div className="sup-mute" style={{ marginTop: 4 }}>{gb.standard}</div>
      </HudPanel>
    </div>
  </div>
}
