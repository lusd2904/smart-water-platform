import { t29supfNumber, t29supfReadingText, t29supfScalar, t29supfSources, t29supfTime, t29supfUsable, t29supfValue } from './t29supf'
import { T29supfMeta, T29supfReading, T29supfVerdict } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi, T29supfKv as HudKv } from './t29supf-ui'
// X46 农村供水视图（单村/联村水站）：A 范式全屏 Map3D + 供水主干叠加 + 单站水压/流量/余氯/浊度 24h 曲线
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudTag, HudAlertList, HudDeepLink } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import { SupFloat, SupPop, SupKpi, SupSeg, SUP_C, SUP_LEGEND, supTimeAxis, supValAxis, supLine, supLimit, supGrad } from './common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'

const RuralSupply3D = lazy(() => import('./rural3d/RuralSupply3D'))

const STORM_TIERS = [
  { tier: 1, key: 'clear', label: '1档·晴天基准', rainMmH: 0, durationH: 0, tag: 'green', turb: '1.0× 常规', flush: '24h 常规', peak: '常规稳压', rural: '常规巡检' },
  { tier: 2, key: 'light', label: '2档·小雨关注', rainMmH: 10, durationH: 1.0, tag: 'cyan', turb: '1.35× 预升投药', flush: '20h 预加速', peak: '末梢稳压 +0.01MPa', rural: '取水口拦截巡检' },
  { tier: 3, key: 'moderate', label: '3档·中雨警戒', rainMmH: 18, durationH: 1.5, tag: 'blue', turb: '1.85× 强化混凝', flush: '16h 反冲加密', peak: '清水池预蓄削峰 12%', rural: '村镇加氯 +15%' },
  { tier: 4, key: 'heavy', label: '4档·大雨响应', rainMmH: 38, durationH: 2.5, tag: 'yellow', turb: '2.60× 高浊拦截', flush: '12h 双倍反冲', peak: '高需水削峰调压 22%', rural: '山溪浅井防浊溢流' },
  { tier: 5, key: 'storm', label: '5档·暴雨应急', rainMmH: 50, durationH: 3.0, tag: 'orange', turb: '3.40× 应急投加', flush: '9h 轮冲加速', peak: '削峰 32%·备源待命', rural: '联村转供+强消毒' },
  { tier: 6, key: 'extreme', label: '6档·特大暴雨', rainMmH: 90, durationH: 4.5, tag: 'red', turb: '4.50× 极限降浊', flush: '6h 极速反冲', peak: '全链削峰 42%·切备源', rural: '村镇封源防汛保供' },
]
const resolveStormTier = (rainMmH = 0) => {
  const r = Number(rainMmH) || 0
  if (r <= 0) return STORM_TIERS[0]
  if (r < 15) return STORM_TIERS[1]
  if (r < 30) return STORM_TIERS[2]
  if (r < 45) return STORM_TIERS[3]
  if (r < 70) return STORM_TIERS[4]
  return STORM_TIERS[5]
}

const ST_COLOR = { running: SUP_C.ok, warn: SUP_C.warn, offline: SUP_C.muted, maintain: SUP_C.muted, fault: SUP_C.danger }
const ST_TAG = { running: ['green', '在线'], warn: ['yellow', '预警'], offline: ['gray', '离线'], maintain: ['gray', '维护'], fault: ['red', '故障'] }
const stationStatus = station => {
  const raw = String(station?.status || '').toLowerCase()
  if (raw === 'offline' || raw === 'disconnected' || station?.online === false) return 'offline'
  if (raw === 'maintain' || raw === 'maintenance') return 'maintain'
  if (raw === 'fault' || raw === 'error') return 'fault'
  if (raw === 'warn' || raw === 'warning' || station?.qualityOk === false || station?.leakZone?.abnormal === true) return 'warn'
  if (!raw && (station?.source === 'missing' || station?.online == null)) return 'offline'
  return 'running'
}
const isStationOffline = station => {
  const st = stationStatus(station)
  return st === 'offline' || st === 'maintain' || (station?.offline?.alertLevel != null && station.offline.alertLevel !== 'none')
}
const isStationAbnormal = station => {
  const st = stationStatus(station)
  if (st === 'warn' || st === 'fault') return true
  if (station?.qualityOk === false || station?.leakZone?.abnormal === true) return true
  const pr = t29supfValue(station?.readings?.pressMPa)
  const cl = t29supfValue(station?.readings?.cl)
  const tb = t29supfValue(station?.readings?.turb)
  return (pr != null && pr < 0.18) || (cl != null && cl < 0.05) || (tb != null && tb > 1.0)
}
const csvCell = value => {
  const text = value == null || value === '' ? '--' : String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}
const fmtCsvNum = (value, digits = 2) => {
  const n = t29supfNumber(value)
  return n == null ? '--' : n.toFixed(digits)
}
const downloadCsv = (filename, headers, rows) => {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const displayReading = t29supfReadingText
const T29supfReadingCell = T29supfReading

function RuralSupplyGisBg({ list, netData, showPipe, cur, pickRef, mapRef, panelsOpen }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkRef = useRef(null)
  useEffect(() => { mapRef.current = m; return () => { mapRef.current = null } }, [m, mapRef])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    addLineLayer(map, 'rs-pipe', { data: EMPTY_FC, colors: { trunk: '#38bdf8', branch: '#2dd4bf' }, widthStops: [[200, 1.2], [500, 2.4], [900, 3.6]], opacity: 0.45, flow: true })
    addPointLayer(map, 'rs-sel', { data: EMPTY_FC, color: '#ffffff', radius: 13, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'rs-pt', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 0.96 })
    const stopFlow = startFlow(map, 'rs-pipe-flow')
    const off = bindInteraction(map, ml, ['rs-pt'], {
      tip: f => { const p = f.properties || {}; return '<b>' + escapeHtml(p.name) + '</b>（' + escapeHtml(p.kind) + '）<br/>' + escapeHtml(p.town) + ' · ' + escapeHtml(p.sourceType) + '<br/>压力 ' + escapeHtml(p.pressText) + ' · 余氯 ' + escapeHtml(p.clText) + ' · 浊度 ' + escapeHtml(p.turbText) },
      onClick: f => { const id = f.properties?.id; if (id != null) pickRef.current(Number(id)) },
    })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'sup-rural-3d', { items: [] })
    return () => { city.remove(); landmarkRef.current?.remove(); landmarkRef.current = null; stopFlow(); off() }
  }, [ready, map, ml, pickRef])
  useEffect(() => {
    if (!ready || !map) return
    const pipes = (netData?.pipes || []).filter(p => p.path?.length > 1)
    setData(map, 'rs-pipe', fc(pipes.map(p => ({ type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path }, properties: { id: p.id, kind: p.isTrunk ? 'trunk' : 'branch', d: p.diameter } }))))
    setVisible(map, ['rs-pipe-base', 'rs-pipe-flow'], showPipe)
  }, [ready, map, netData, showPipe])
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'rs-pt', fc(list.filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
      id: s.id, name: s.name, kind: s.kind, town: s.town, sourceType: s.sourceType,
      pressText: displayReading(s.readings?.pressMPa, 3, 'MPa'), clText: displayReading(s.readings?.cl, 2, 'mg/L'), turbText: displayReading(s.readings?.turb, 2, 'NTU'),
      c: ST_COLOR[stationStatus(s)] || SUP_C.muted, r: s.kind === '联村水站' ? 7 : 5,
    }))))
  }, [ready, map, list])
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'rs-sel', fc(cur?.lng && cur?.lat ? [pointFeature(cur.lng, cur.lat, {})] : []))
  }, [ready, map, cur])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = list.filter(s => s.lng && s.lat).map(s => ({ lng: s.lng, lat: s.lat, kind: s.kind === '联村水站' ? 'pump' : 'rural', state: stationStatus(s), name: s.name }))
    landmarkRef.current?.update(items)
  }, [ready, map, ml, list])
  useSupFit3D(m, list.map(s => [s.lng, s.lat]), list.length ? 'ok' : '', { pad: SUP_FIT_PAD })
  return <Map3D m={m} right={panelsOpen ? 452 : 24} bottom={16} className={panelsOpen ? 'sup-safe-map sup-panels-open' : 'sup-safe-map'} />
}

export default function RuralSupply() {
  const [kind, setKind] = useState('')
  const [town, setTown] = useState('')
  const [statusFilter, setStatusFilter] = useState('all') // all | abnormal | offline
  const [kw, setKw] = useState('')
  const [showPipe, setShowPipe] = useState(true)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [viewMode, setViewMode] = useState('map')
  const [adviceKind, setAdviceKind] = useState('')
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })

  const res = useApi(() => supApi.ruralSupply({ kind, town }), [kind, town])
  const net = useApi(() => supApi.network(), [])
  const d = res.data
  const k = d?.kpi || {}
  const rawList = d?.stations || []
  const abnormalCount = useMemo(() => rawList.filter(isStationAbnormal).length, [rawList])
  const offlineCount = useMemo(() => rawList.filter(isStationOffline).length, [rawList])
  const list = useMemo(() => {
    const q = kw.trim().toLowerCase()
    return rawList.filter(s => {
      if (statusFilter === 'abnormal' && !isStationAbnormal(s)) return false
      if (statusFilter === 'offline' && !isStationOffline(s)) return false
      if (!q) return true
      return [s.name, s.code, s.town, s.kind, s.sourceType].some(v => String(v || '').toLowerCase().includes(q))
    })
  }, [rawList, statusFilter, kw])
  const cur = list.find(x => x.id === sel) || list[0]
  const ser = useApi(() => cur ? supApi.ruralSupplySeries(cur.id) : Promise.resolve(null), [cur?.id])
  const advice = cur && adviceKind ? {
    type: adviceKind === 'repair' ? '维修' : '巡检',
    title: cur.name + (adviceKind === 'leak' ? ' · 农村分区漏损核查' : adviceKind === 'repair' ? ' · 设备维修研判' : ' · 消毒与离线核查'),
    content: adviceKind === 'leak'
      ? '核实分区边界与进出水表计，复核夜间最小流量；现场确认漏点后在业务系统建维修工单。'
      : '先核查通讯、电源、消毒设备与投加记录，再现场复测余氯；由业务系统审核安排巡检或维修。',
  } : null
  const workParams = { plantId: cur?.plantId, kw: cur?.name, status: 'pending' }
  const ruralWorkParams = { kind: 'rural-supply', plantId: cur?.plantId, kw: cur?.name }
  useEffect(() => { setAdviceKind('') }, [cur?.id])

  const exportRuralCsv = () => {
    const rowsToExport = list.length ? list : rawList
    if (!rowsToExport.length) return
    const headers = [
      '站点名称', '站点编码', '水站类型', '所属镇街', '水源方式',
      '覆盖村落(个)', '受益户数(户)', '日供水能力(m³/d)', '实测供水量(m³/d)',
      '实时流量(m³/h)', '实时水压(MPa)', '余氯(mg/L)', '余氯达标',
      '浊度(NTU)', '浊度达标', '水质综合达标', '在线/预警状态',
      '连续离线时长(h)', '消毒设备状态', '表差漏损率(%)',
      '三率参考(在线率/达标率)', '巡检建议', '数据来源', '采集时间',
    ]
    const threeRatesRef = `${k.onlineRate != null ? fmtCsvNum(k.onlineRate, 1) + '%' : '--'} / ${k.qualityRate != null ? fmtCsvNum(k.qualityRate, 1) + '%' : '--'}`
    const csvRows = rowsToExport.map(s => {
      const st = stationStatus(s)
      const stBase = ST_TAG[st]?.[1] || '--'
      const alertLv = s.offline?.alertLevel != null && s.offline.alertLevel !== 'none' ? ` · 离线${s.offline.alertLevel}` : ''
      const statusText = `${stBase}${alertLv}`
      const pr = t29supfValue(s.readings?.pressMPa)
      const fl = t29supfValue(s.readings?.flowM3h)
      const cl = t29supfValue(s.readings?.cl) ?? t29supfValue(s.disinfection?.residualMgL)
      const tb = t29supfValue(s.readings?.turb)
      const outM3d = t29supfValue(s.leakZone?.outputM3d) ?? t29supfValue(s.leakZone?.inputM3d)
      const lossRate = t29supfValue(s.leakZone?.lossRatePct)
      const offlineH = t29supfValue(s.offline?.duration)
      const equipStatus = t29supfUsable(s.disinfection?.equipmentStatus) ? String(s.disinfection.equipmentStatus.value) : '--'
      const clOk = cl == null ? '--' : cl >= 0.05 ? '达标' : '超标'
      const tbOk = tb == null ? '--' : tb <= 1.0 ? '达标' : '超标'
      const qualityVerdict = s.qualityEvaluable ? (isStationAbnormal(s) ? '异常' : '达标') : '--'
      const inspectHint = isStationAbnormal(s)
        ? '建议开展水质/水压或表差复核'
        : isStationOffline(s)
          ? '建议核查通讯与供电状态'
          : '常规巡检'
      return [
        s.name || '--',
        s.code || '--',
        s.kind || '--',
        s.town || '--',
        s.sourceType || '--',
        s.villages ?? '--',
        s.households ?? '--',
        fmtCsvNum(s.designM3d, 0),
        fmtCsvNum(outM3d, 1),
        fmtCsvNum(fl, 1),
        fmtCsvNum(pr, 3),
        fmtCsvNum(cl, 2),
        clOk,
        fmtCsvNum(tb, 2),
        tbOk,
        qualityVerdict,
        statusText,
        fmtCsvNum(offlineH, 1),
        equipStatus,
        fmtCsvNum(lossRate, 1),
        threeRatesRef,
        inspectHint,
        t29supfSources[s.source] || '缺测',
        t29supfTime(s.readings?.pressMPa || s),
      ]
    })
    const scopeTag = statusFilter === 'all' ? '全部' : statusFilter === 'abnormal' ? '告警异常' : '离线'
    downloadCsv(`农村供水台账_${scopeTag}_${new Date().toISOString().slice(0, 10)}.csv`, headers, csvRows)
  }

  const mapRef = useRef(null)
  const pick = id => { setSel(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  const serO = useMemo(() => {
    const rows = ser.data?.series
    if (!rows?.length) return null
    return {
      animation: false, grid: { left: 46, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis(),
      yAxis: [supValAxis('MPa'), supValAxis('余氯 mg/L', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('水压', rows.map(r => [r.ts, t29supfScalar(r, 'pressMPa')]), SUP_C.aqua, { connectNulls: false, areaStyle: { color: supGrad('45,212,191', 0.22) }, markLine: supLimit(0.18, '农饮下限 0.18', SUP_C.orange) }),
        supLine('余氯', rows.map(r => [r.ts, t29supfScalar(r, 'cl')]), SUP_C.ok, { connectNulls: false, yAxisIndex: 1, markLine: supLimit(0.05, '末梢 ≥0.05') }),
      ],
    }
  }, [ser.data])

  const kpis = <HudKpis>
    <SupKpi k="农村供水站" icon="drop" v={k.total} n={0} unit="座" sub={`单村 ${k.singleCount ?? '--'} · 联村 ${k.multiCount ?? '--'}`} />
    <SupKpi k="供水规模 / 户数" icon="users" v={k.capacityM3d != null ? fmt(k.capacityM3d, 0) : null} unit="m³/d" sub={`受益 ${fmt(k.households, 0)} 户`} />
    <HudKpi kind="gauge" k="在线率" icon="activity" v={k.onlineRate} pct={k.onlineRate} n={1} unit="%" ringColor={k.onlineRate == null ? SUP_C.muted : SUP_C.ok} sub="农村终端在线" />
    <HudKpi kind="gauge" k="水质达标率" icon="shield" v={k.qualityRate} pct={k.qualityRate} n={1} unit="%" ringColor={k.qualityRate == null ? SUP_C.muted : 'var(--hud-primary)'} color={k.qualityRate == null ? SUP_C.muted : undefined} sub={'可评估 ' + (k.qualityKnown ?? '--') + ' 座 · 缺测/过期不参与'} />
    <SupKpi k="异常水站" icon="alert" v={k.qualityKnown > 0 ? k.issueCount : null} n={0} unit="座" c={k.issueCount ? SUP_C.warn : SUP_C.ok} glow={k.issueCount ? 'warn' : undefined} sub={'已评估 ' + (k.qualityKnown ?? '--') + ' 座 · 仅可信实测越限告警'} />
  </HudKpis>

  const items = list.map(s => ({
    id: s.id, lv: stationStatus(s) === 'fault' ? 1 : stationStatus(s) === 'warn' ? 2 : 4,
    tag: <HudTag c={ST_TAG[stationStatus(s)]?.[0] || 'gray'}>{ST_TAG[stationStatus(s)]?.[1] || '在线'}</HudTag>,
    title: `${s.name} · ${s.kind} · ${s.town}`,
    time: <span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>{displayReading(s.readings?.pressMPa, 2, 'MPa') + ' · Cl ' + displayReading(s.readings?.cl, 2) + (s.offline?.alertLevel != null && s.offline.alertLevel !== 'none' ? ' · 离线' + s.offline?.alertLevel : '')}</span>,
  }))

  const left = <>
    <HudPanel title="类型与镇街筛选" icon="grid" className="sup-panel-cap-sm" flex="none">
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['单村水站', '单村水站'], ['联村水站', '联村水站']]} />
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <button className={'sup-8pill' + (!town ? ' on' : '')} onClick={() => setTown('')}>全部镇街</button>
          {(d?.towns || []).map(t => <button key={t} className={'sup-8pill' + (town === t ? ' on' : '')} onClick={() => setTown(t)}>{t}</button>)}
        </div>
      </div>
    </HudPanel>
    <HudPanel title="农村水站清单" icon="list" flex={1} ext={<span className="sup-ext num" style={{ fontVariantNumeric: 'tabular-nums' }}>{list.length} / {rawList.length} 座</span>}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 8, flex: 'none' }}>
        <SupSeg value={statusFilter} onChange={setStatusFilter} options={[
          ['all', `全部 ${rawList.length}`],
          ['abnormal', `告警异常 ${abnormalCount}`],
          ['offline', `离线 ${offlineCount}`],
        ]} />
        <input
          type="search"
          className="sup-in"
          value={kw}
          onChange={e => setKw(e.target.value)}
          placeholder="搜索站点名称 / 编码 / 镇街…"
          aria-label="搜索农村水站"
        />
      </div>
      <HudAlertList items={items} onItem={a => { pick(a.id); const s = list.find(x => x.id === a.id); if (s?.lng && s?.lat) mapRef.current?.flyTo([s.lng, s.lat], 13) }} empty="暂无符合条件的农村供水站" />
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={cur ? `${cur.name} · 档案与指标` : '站点详情'} icon="drop" className="sup-rural-kv" flex={1.35}>
      {cur ? <HudKv cols={2} items={[
        { k: '水站类型', v: cur.kind }, { k: '水源方式', v: cur.sourceType },
        { k: '覆盖村落 / 户', v: <span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>{cur.villages} 村 / {cur.households} 户</span> }, { k: '设计规模', v: cur.designM3d, unit: 'm³/d', n: 0 },
        { k: '当前水压', v: <T29supfReadingCell reading={cur.readings?.pressMPa} digits={3} unit="MPa" /> },
        { k: '供水流量', v: <T29supfReadingCell reading={cur.readings?.flowM3h} digits={1} unit="m³/h" /> },
        { k: '余氯反馈', v: <T29supfReadingCell reading={cur.disinfection?.residualMgL} unit="mg/L" /> },
        { k: '浊度', v: <T29supfReadingCell reading={cur.readings?.turb} unit="NTU" /> },
        { k: '消毒设备状态', v: <T29supfReadingCell reading={cur.disinfection?.equipmentStatus} /> },
        { k: '消毒投加量', v: <T29supfReadingCell reading={cur.disinfection?.doseMgL} unit="mg/L" /> },
        { k: '连续离线', v: <T29supfReadingCell reading={cur.offline?.duration} unit="h" /> },
        { k: '离线预警', v: cur.offline?.alertLevel === 'none' ? '在线' : cur.offline?.alertLevel || '--' },
      ]} /> : <div className="hud-empty">请选择农村供水站</div>}
      <div className="sup-mute">连续离线时长未接入，不分级告警；读数保留来源、质量及采集时间。</div>
      {cur && <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, marginTop: 8 }}>
        <button className="sup-8pill" onClick={() => setAdviceKind('inspect')}>一键巡检建议</button>
        <button className="sup-8pill" onClick={() => setAdviceKind('repair')}>一键维修建议</button>
        <HudDeepLink inline to="/biz/work" params={ruralWorkParams}>直达工作台处理</HudDeepLink>
      </div>}
      {advice && <div role="status" style={{ marginTop: 8, padding: 8, border: '1px solid #8e703f', borderRadius: 6 }}>
        <b>{advice.title}</b><p>{advice.content}</p>
        <div className="sup-mute">仅生成处置建议；工单中心预填本站厂站与关键字筛选，由业务人员审核后建单。</div>
        <HudDeepLink to="/biz/order/workorders" params={workParams}>去业务系统查看巡检 / 维修工单</HudDeepLink>
      </div>}
    </HudPanel>
    <HudPanel title="农村站绑定进出水表差" icon="drop" className="sup-rural-kv" flex={0.95}>
      {cur?.leakZone ? <>
        <div className="sup-mute">{cur.leakZone.name} · {cur.leakZone.code}</div>
        {(() => { const lossRate = t29supfValue(cur.leakZone.lossRatePct); return <HudTag c={lossRate == null ? 'gray' : lossRate >= 10 ? 'orange' : 'green'}>{lossRate == null ? '表差待接入' : lossRate >= 10 ? `表差异常 ${fmt(lossRate, 1)}%` : `表差正常 ${fmt(lossRate, 1)}%`}</HudTag> })()}
        <HudKv cols={2} items={[
          { k: '分区进水量', v: <T29supfReadingCell reading={cur.leakZone.inputM3d} digits={1} unit="m³/d" /> },
          { k: '分区出水量', v: <T29supfReadingCell reading={cur.leakZone.outputM3d} digits={1} unit="m³/d" /> },
          { k: '漏损率（水量差）', v: <T29supfReadingCell reading={cur.leakZone.lossRatePct} digits={1} unit="%" /> },
          { k: '夜间最小流量', v: <T29supfReadingCell reading={cur.leakZone.nightMinFlowM3h} unit="m³/h" /> },
        ]} />
        <div className="sup-mute">漏损率=(进水−出水)/进水；≥10% 异常。农村站绑定进出水表差；{cur.leakZone.caliber}</div>
        <T29supfVerdict value={cur.leakZone.abnormal == null ? null : !cur.leakZone.abnormal} good="水量差正常" bad="水量差异常 · 建议核查" />
        <button className="sup-8pill" onClick={() => setAdviceKind('leak')} style={{ marginTop: 6 }}>一键漏损巡检建议</button>
      </> : <div className="hud-empty">暂无农村分区</div>}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 近 24h 水压与余氯` : '监测曲线'} icon="activity" className="sup-rural-chart-panel" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {serO ? <Chart option={serO} /> : <div className="hud-empty">{ser.error || (ser.loading ? '加载中…' : '暂无带来源的历史')}</div>}
      <div className="sup-mute" style={{ paddingTop: 4 }}>{d?.caliber}<T29supfMeta data={ser.data} /></div>
    </HudPanel>
  </>

  const switchBtn = <button className={'sup-8pill' + (viewMode === '3d' ? ' on' : '')} onClick={() => setViewMode(viewMode === 'map' ? '3d' : 'map')}>{viewMode === 'map' ? '🏗️ 水站 3D 透视' : '返回城市地图'}</button>
  const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 8px)', zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
  return <><HudStage bg={viewMode === 'map' ? <RuralSupplyGisBg list={list} netData={net.data} showPipe={showPipe} cur={cur} pickRef={pickRef} mapRef={mapRef} panelsOpen={panelsOpen} /> : null}>
    {viewMode === 'map' && <>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={panelsOpen ? left : null} right={panelsOpen ? right : null} top={112} />
    <div className="sup-stage-mid sup-l02-stage">
      <EightMapsBar stage />
      {(stormActive || stormOpen) && <div className="sup-a-float" style={{ borderColor: 'rgba(56,189,248,.45)' }}>
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
            <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
            <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 村镇{stormTier.rural} · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak}（绝不覆盖缺测/过期读数与进出水表差口径）</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
            {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
          </div>
        </div>
      </div>}
      <div className="sup-stage-mid-row">
        <SupFloat pos="tl" style={{ flex: '1 1 360px', maxWidth: panelsOpen ? (pop && cur ? 620 : 940) : 1120 }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              {switchBtn}
              <button type="button" className="sup-8pill" onClick={exportRuralCsv} disabled={!rawList.length}>导出台账 CSV</button>
              <HudDeepLink inline to="/biz/work" params={ruralWorkParams}>巡检派单/工作台</HudDeepLink>
              <T29supfMeta data={d} />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
              <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起两侧栏' : '展开两侧栏'}</button>
            </div>
          </div>
          <div className="row">
            <label><input type="checkbox" checked={showPipe} onChange={e => setShowPipe(e.target.checked)} />叠加延伸管网</label>
            <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常</span>
            <span className="sup-lg"><i style={{ background: SUP_C.warn }} />预警</span>
            <span className="sup-lg"><i style={{ background: SUP_C.danger }} />故障</span>
            <span className="sup-mute">大点=联村水站 · 小点=单村水站</span>
          </div>
        </SupFloat>
        {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.kind} · ${cur.town}`} color={ST_COLOR[stationStatus(cur)] || SUP_C.muted}
          style={{ flex: 'none' }}
          onClose={() => setPop(false)} rows={[
            ['供水方式', cur.sourceType],
            ['覆盖规模', `${cur.villages} 村 · ${cur.households} 户 · ${fmt(cur.designM3d, 0)} m³/d`],
            ['实时水压 / 流量', displayReading(cur.readings?.pressMPa, 3, 'MPa') + ' · ' + displayReading(cur.readings?.flowM3h, 1, 'm³/h')],
            ['余氯 / 浊度', displayReading(cur.readings?.cl, 2, 'mg/L') + ' · ' + displayReading(cur.readings?.turb, 2, 'NTU')],
          ]} foot={<><button className="sup-8pill on" onClick={() => setViewMode('3d')}>🏗️ 水站 3D 透视</button><HudDeepLink to="/biz/work/alarms" params={{ plantId: cur.plantId, kw: cur.name, status: 'all' }}>去业务系统处置异常</HudDeepLink></>} />}
      </div>
    </div>
    </>}
  </HudStage>
    {viewMode === '3d' && <div className="sup-l02-stage" role="dialog" aria-label="供水三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="loading">农村水站三维场景加载中…</div>}><RuralSupply3D station={cur} series={ser.data} dataMeta={d?.dataMeta} onClose={() => setViewMode('map')} /></Suspense></div>}
  </>
}
