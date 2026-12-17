import P5BPanel from './P5BPanel'
// 泵站调蓄（T23 A 范式 + T24 Map3D + T25 第 2b 批 B01-B06、X40）：
// 单站组态 + 调蓄池库容曲线与冲洗放空 + 截流溢流记录 + 扬程单耗 + 雨前预降联动 + 峰谷启停建议 + 环境安防
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudChart, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, PUMP_KIND, PUMP_STATUS, pieOpt, PointSeries, grad, tsLabel, useToast, CaliberNote, VideoPreviewModal } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, addExtrusionLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useNetLines } from './geo3d'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import ScadaDiagram from './pump/ScadaDiagram'
import { EnergyMetrics, EnergyRank, OverflowEvents, OverflowSummary, PumpLedgerTable, downloadPumpLedgerCsv, resolvePumpLedgerRow } from './pump/DR4Panels'
import { measuredValid, metaText, metricNumber, metricText, overflowCounts, overflowState } from './pump/dr4'
import PumpQHPanel from './pump/PumpQHPanel'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim'
import './drainage.css'
import './drainage-hud.css'

const PumpStation3D = lazy(() => import('./pump3d/PumpStation3D'))

const SIZE = 12
const DEV_TAG = { running: ['green', '运行'], stopped: ['gray', '备用'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['yellow', '检修'], offline: ['gray', '离线'] }
const devTag = s => { const [c, t] = DEV_TAG[s] || ['gray', s]; return <HudTag c={c}>{t}</HudTag> }
const pumpColor = p => p.kind === 'storage' ? '#b37feb' : p.status === 'fault' ? '#ff4d4f' : p.status === 'standby' ? '#7a9ab8' : '#2ee6a6'

export default function Pump() {
  const [f, setF] = useState({ kind: '', status: '', keyword: '' })
  const [quickFilter, setQuickFilter] = useState('all') // all | running | abnormal
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [toast, say] = useToast()
  const [videoModal, setVideoModal] = useState(null)
  const [draftBusy, setDraftBusy] = useState(false)
  const [exportBusy, setExportBusy] = useState(false)
  const [stageMode, setStageMode] = useState('map')
  const [panelsFolded, setPanelsFolded] = useState(false)
  const [scadaCacheVer, setScadaCacheVer] = useState(0)
  const scadaCacheRef = useRef(new Map())
  const { state: stormState, hydraulics: stormHydraulics, setPreset: setStormPreset, togglePlay: toggleStormPlay } = useStormSim()

  const stats = useApi(() => dapi.pumpStats(), [])
  const ext = useApi(() => dapi.pumpOverviewExt(), [])
  const list = useApi(() => api.pumpStations({ kind: f.kind, status: f.status, page, size: SIZE }), [f.kind, f.status, page])
  const all = useApi(() => api.pumpStations({ size: 500 }), [])
  const pumpLevelPts = useApi(() => api.monitorPoints({ kind: 'level', target: 'pump', size: 500 }), [])
  const pumpUnitDevs = useApi(() => api.devices({ station_type: 'pump', category: '水泵', size: 500 }), [])
  useEffect(() => { if (!sel) { const first = list.data?.list?.[0] || all.data?.list?.[0]; if (first) setSel(first) } }, [list.data, all.data, sel])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const setQuick = next => { setQuickFilter(next); setPage(1) }

  const devs = useApi(() => sel ? api.devices({ station_type: 'pump', station_id: sel.id, size: 50 }) : Promise.resolve(null), [sel?.id])
  const pts = useApi(() => sel ? dapi.pointsByTarget('pump', sel.id) : Promise.resolve([]), [sel?.id])
  const scada = useApi(() => sel ? dapi.pumpScada(sel.id) : Promise.resolve(null), [sel?.id])
  useEffect(() => {
    const stationId = scada.data?.station?.id
    if (!stationId) return
    scadaCacheRef.current.set(String(stationId), scada.data)
    setScadaCacheVer(v => v + 1)
  }, [scada.data])
  const levelPts = useMemo(() => (pts.data || []).filter(p => p.kind === 'level'), [pts.data])
  const gasPts = useMemo(() => (pts.data || []).filter(p => p.kind === 'gas'), [pts.data])

  const [leftTopTab, setLeftTopTab] = useState('kind') // kind | dev | storage | tariff
  const [leftBotTab, setLeftBotTab] = useState('list') // list | overflow | prelower
  const [rightBotTab, setRightBotTab] = useState('qh') // qh | ops | level | rank | gas | dev
  const [showLayers, setShowLayers] = useState({ net: true, pump3d: true, cso: true })

  // 管网底图加载
  const { geo, load: loadNet } = useNetLines()
  const onView = useCallback(v => loadNet(v), [loadNet])
  const m = useMap3D({ zoom: 11, onViewport: onView })
  const { map, ml, ready } = m
  const allRef = useRef([]); allRef.current = all.data?.list || []
  const lowRef = useRef(false); lowRef.current = m.lowEnd
  const landmarkRef = useRef(null)

  useEffect(() => {
    if (!ready || !map || !ml) return
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true, opacity: 0.45 })
    addExtrusionLayer(map, 'pumps-3d', { data: EMPTY_FC, heightProp: 'h', scale: 12, color: ['get', 'c'], opacity: 0.4 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 1 })
    addPointLayer(map, 'cso-wells', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 16, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })

    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['pumps'], {
        tip: f => { const p = f.properties; return `<b>${escapeHtml(p.code)} · ${escapeHtml(p.name)}</b><br/>${escapeHtml(PUMP_KIND[p.kind] || p.kind)} · ${escapeHtml(PUMP_STATUS[p.status] || p.status)} · 前池 ${escapeHtml(p.level)} m` },
        onClick: f => { const p = allRef.current.find(x => x.id === f.properties.id); if (p) setSel(p) },
      }),
      bindInteraction(map, ml, ['cso-wells'], {
        tip: f => { const o = f.properties; return '<b>' + escapeHtml(o.well) + '</b>（' + escapeHtml(o.river) + '）<br/>' + escapeHtml(o.stateLabel) + ' · 体积 ' + escapeHtml(o.vol) + ' · 历时 ' + escapeHtml(o.dur) + '<br/>' + escapeHtml(o.meta) },
      }),
    ]
    return () => { stopFlow(); offs.forEach(x => x()) }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'pump-landmarks', { items: [], lowEnd: m.lowEnd })
    return () => { landmarkRef.current?.remove(); landmarkRef.current = null; city.remove() }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    landmarkRef.current?.update((all.data?.list || []).filter(p => p.lng && p.lat).map(p => ({
      lng: p.lng, lat: p.lat, kind: 'pump', state: p.status, label: p.name,
    })))
  }, [all.data])

  useEffect(() => {
    if (!ready || !map || !geo) return
    setData(map, 'net', linesToFC(geo.lines))
  }, [ready, map, geo])

  useEffect(() => {
    if (!ready || !map || !all.data) return
    const ps = all.data.list.filter(p => p.lng && p.lat)
    setData(map, 'pumps', fc(ps.map(p => pointFeature(p.lng, p.lat, {
      id: p.id, code: p.code, name: p.name, kind: p.kind, status: p.status, level: p.level,
      c: pumpColor(p), sc: p.status === 'fault' ? '#ffffff' : '#021028', r: p.status === 'fault' ? 8.5 : 6,
    }))))
    setData(map, 'pumps-3d', fc(ps.map(p => circlePolygon(p.lng, p.lat, p.kind === 'storage' ? 95 : 65, {
      h: p.kind === 'storage' ? 35 + Math.min(100, (p.level / 4.5) * 100) : 20 + p.level * 24,
      c: pumpColor(p),
    }))))
    if (ps.length) m.fitPoints(ps.map(p => [p.lng, p.lat]))
    // eslint-disable-next-line
  }, [ready, map, all.data])

  useEffect(() => {
    if (!ready || !map || !ext.data?.overflows?.items) return
    const items = ext.data.overflows.items
    // 关联所有有坐标的排口位置：用 all 中的或用中心偏移（若无坐标则过滤）
    const outMap = {}
    ;(geo?.outfalls || []).forEach(o => { outMap[o.id] = o })
    const feats = []
    items.forEach(ev => {
      const o = outMap[ev.outfallId]
      if (o && o.lng && o.lat) {
        feats.push(pointFeature(o.lng, o.lat, {
          well: ev.wellName, river: ev.river, stateLabel: overflowState(ev).label, vol: metricText(ev, 'volumeM3', 'm³', 2), dur: metricText(ev, 'durationMin', 'min', 0), meta: metaText(ev),
          c: overflowState(ev).alarm ? '#ff4d4f' : ev.source === 'missing' ? '#8aa' : ev.valid === false ? '#fbbf24' : '#8aa', r: overflowState(ev).alarm ? 7 : 4.5,
        }))
      }
    })
    setData(map, 'cso-wells', fc(feats))
  }, [ready, map, ext.data, geo])

  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, ['net-base', 'net-flow'], showLayers.net)
    setVisible(map, 'pumps-3d', showLayers.pump3d)
    setVisible(map, 'cso-wells', showLayers.cso)
  }, [ready, map, showLayers])

  useEffect(() => {
    if (!ready || !map) return
    if (!sel || !sel.lat || !sel.lng) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(sel.lng, sel.lat, {})]))
    m.flyTo([sel.lng, sel.lat], Math.max(map.getZoom(), 13))
    // eslint-disable-next-line
  }, [sel, ready, map])

  // 一键生成调度指令草稿（B01/B05，不直接控制 PLC）
  const createDraft = (st, cmd, reason) => {
    setDraftBusy(true)
    dapi.dispatchCreate({
      reason: reason || `泵站组态与雨前预降建议（${st.name}）`,
      fromAi: true,
      targets: [{ type: st.kind === 'storage' ? 'storage' : 'pump', id: st.id, command: cmd }],
    }).then(ws => say(`已生成调度指令草稿 ${ws.map(w => w.code).join('、')}，请至调度中心或业务系统确认`))
      .catch(e => say('生成失败：' + e.message, true))
      .finally(() => setDraftBusy(false))
  }

  const s = stats.data, ed = ext.data, sc = scada.data?.station?.id === sel?.id ? scada.data : null
  const overflowSummary = ed?.overflows
  const overflowCount = overflowCounts(overflowSummary)
  const overflowStatus = overflowState(overflowSummary)
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const total = (s?.status || []).reduce((a, b) => a + b.n, 0)

  const kindO = useMemo(() => {
    const kindCounts = s?.kind?.length ? s.kind : Object.entries((all.data?.list || []).reduce((counts, station) => {
      counts[station.kind] = (counts[station.kind] || 0) + 1
      return counts
    }, {})).map(([k, n]) => ({ k, n }))
    if (!kindCounts.length) return null
    const count = kindCounts.reduce((sum, item) => sum + (Number(item.n) || 0), 0)
    return {
      ...pieOpt(kindCounts.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'] }),
      animation: false,
      graphic: [{ type: 'text', left: '30%', top: '46%', style: { text: `${count}\n座`, textAlign: 'center', fill: '#e7f6ff', fontSize: 16, fontWeight: 600, lineHeight: 22 } }],
    }
  }, [s, all.data])
  const devO = useMemo(() => s && pieOpt(s.devices.map(x => ({ name: ({ running: '运行', stopped: '备用', fault: '故障', maintain: '检修' })[x.k] || x.k, value: x.n })),
    { center: ['30%', '52%'], colors: s.devices.map(x => ({ running: '#34d399', stopped: '#60a5fa', fault: '#f87171', maintain: '#fbbf24' })[x.k] || '#8aa') }), [s])

  const scadaSeriesO = useMemo(() => {
    const energy = sc?.energy
    const series = (energy?.series || []).filter(item => metricNumber(item, 'kwh') != null)
    if (!series.length || energy?.source === 'missing') return null
    return {
      grid: { left: 44, right: 12, top: 28, bottom: 30 }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: series.map(item => tsLabel(item.ts)) },
      yAxis: { type: 'value', name: 'kWh' },
      series: [{ name: '同期区间电量', type: 'bar', barMaxWidth: 24, data: series.map(item => metricNumber(item, 'kwh')), itemStyle: { color: '#38bdf8' } }],
    }
  }, [sc])

  const levelPtMap = useMemo(() => {
    const map = new Map()
    ;(pumpLevelPts.data?.list || []).forEach(pt => {
      if (pt?.targetId != null && !map.has(String(pt.targetId))) map.set(String(pt.targetId), pt)
    })
    return map
  }, [pumpLevelPts.data])

  const unitDevsMap = useMemo(() => {
    const map = new Map()
    ;(pumpUnitDevs.data?.list || []).forEach(d => {
      const k = String(d?.stationId ?? '')
      if (!k) return
      const arr = map.get(k) || []
      arr.push(d)
      map.set(k, arr)
    })
    return map
  }, [pumpUnitDevs.data])

  const storageMap = useMemo(() => new Map((ed?.storages?.items || []).map(x => [String(x.id), x])), [ed])
  const energyRankMap = useMemo(() => new Map((ed?.energyRank || []).map(x => [String(x.id), x])), [ed])

  const stationSourceList = useMemo(() => (all.data?.list?.length ? all.data.list : list.data?.list) || [], [all.data, list.data])

  const ledgerRows = useMemo(() => stationSourceList.map(station => {
    const key = String(station.id)
    const stationScada = sc?.station?.id === station.id ? sc : scadaCacheRef.current.get(key)
    return resolvePumpLedgerRow(station, {
      scada: stationScada,
      levelPoint: levelPtMap.get(key),
      units: unitDevsMap.get(key),
      storageItem: storageMap.get(key),
      energyRecord: energyRankMap.get(key),
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }), [stationSourceList, sc, scadaCacheVer, levelPtMap, unitDevsMap, storageMap, energyRankMap])

  const baseFilteredRows = useMemo(() => {
    const kw = f.keyword.trim().toLowerCase()
    return ledgerRows.filter(row => {
      if (f.kind && row.kind !== f.kind) return false
      if (kw) {
        const hay = [row.name, row.code, row.kindLabel, row.statusLabel].filter(Boolean).join(' ').toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
  }, [ledgerRows, f.kind, f.keyword])

  const quickCounts = useMemo(() => ({
    all: baseFilteredRows.length,
    running: baseFilteredRows.filter(r => r.status === 'running').length,
    abnormal: baseFilteredRows.filter(r => r.abnormal).length,
  }), [baseFilteredRows])

  const filteredRows = useMemo(() => {
    if (quickFilter === 'running') return baseFilteredRows.filter(r => r.status === 'running')
    if (quickFilter === 'abnormal') return baseFilteredRows.filter(r => r.abnormal)
    return baseFilteredRows
  }, [baseFilteredRows, quickFilter])

  const totalPages = Math.max(1, Math.ceil(filteredRows.length / SIZE))
  const safePage = Math.min(page, totalPages)
  const pagedRows = useMemo(() => filteredRows.slice((safePage - 1) * SIZE, safePage * SIZE), [filteredRows, safePage])

  const exportLedgerCsv = useCallback(async () => {
    if (!filteredRows.length || exportBusy) return
    setExportBusy(true)
    try {
      let targetStations = filteredRows.map(r => r.station)
      if (all.data?.total > stationSourceList.length && quickFilter === 'all' && !f.kind && !f.keyword.trim()) {
        const extraPages = Math.ceil(all.data.total / 500)
        const extraResults = await Promise.all(
          Array.from({ length: extraPages - 1 }, (_, i) => api.pumpStations({ page: i + 2, size: 500 }).catch(() => null)),
        )
        const merged = [...stationSourceList, ...extraResults.flatMap(res => res?.list || [])]
        if (merged.length) targetStations = merged
      }

      const missingIds = targetStations
        .map(st => st.id)
        .filter(id => id != null && !scadaCacheRef.current.has(String(id)))

      if (missingIds.length) {
        for (let i = 0; i < missingIds.length; i += 6) {
          const batch = missingIds.slice(i, i + 6)
          const resList = await Promise.all(batch.map(id => dapi.pumpScada(id).catch(() => null)))
          resList.forEach((data, idx) => {
            if (data?.station?.id) scadaCacheRef.current.set(String(data.station.id), data)
            else if (data) scadaCacheRef.current.set(String(batch[idx]), data)
          })
        }
        setScadaCacheVer(v => v + 1)
      }

      const exportRows = targetStations.map(station => {
        const key = String(station.id)
        const stationScada = sc?.station?.id === station.id ? sc : scadaCacheRef.current.get(key)
        return resolvePumpLedgerRow(station, {
          scada: stationScada,
          levelPoint: levelPtMap.get(key),
          units: unitDevsMap.get(key),
          storageItem: storageMap.get(key),
          energyRecord: energyRankMap.get(key),
        })
      })
      const scopeTag = quickFilter === 'running' ? '在运_' : quickFilter === 'abnormal' ? '异常告警_' : ''
      const day = new Date().toISOString().slice(0, 10)
      downloadPumpLedgerCsv(`排水泵站运行台账_${scopeTag}${day}.csv`, exportRows)
      say(`已导出 ${exportRows.length} 座泵站运行台账 CSV`)
    } catch (err) {
      say('导出失败：' + (err?.message || '未知错误'), true)
    } finally {
      setExportBusy(false)
    }
  }, [filteredRows, exportBusy, all.data, stationSourceList, quickFilter, f.kind, f.keyword, sc, levelPtMap, unitDevsMap, storageMap, energyRankMap, say])

  const quickChipStyle = active => ({
    display: 'inline-flex', alignItems: 'center', gap: 4, height: 24, padding: '0 8px',
    borderRadius: 99, fontSize: 11, fontFamily: 'inherit', cursor: 'pointer', whiteSpace: 'nowrap',
    fontVariantNumeric: 'tabular-nums',
    border: active ? '1px solid rgba(56, 189, 248, .72)' : '1px solid rgba(148, 195, 240, .24)',
    background: active ? 'rgba(14, 116, 175, .42)' : 'rgba(6, 16, 32, .58)',
    color: active ? '#f0f9ff' : 'var(--hud-t2)', fontWeight: active ? 600 : 400,
  })

  const left = <>
    <HudPanel title="站池构成 · 调蓄 · 峰谷" icon="pump"
      ext={<HudSeg items={[{ k: 'kind', t: '类型' }, { k: 'dev', t: '泵组' }, { k: 'storage', t: '调蓄池' }, { k: 'tariff', t: '峰谷' }]} value={leftTopTab} onChange={setLeftTopTab} />}
      className="dr-pump-kind-panel" style={{ flex: 'none', height: 245 }}>
      {(leftTopTab === 'kind' || leftTopTab === 'dev') && ((leftTopTab === 'kind' ? kindO : devO) ? <HudChart option={leftTopTab === 'kind' ? kindO : devO} style={{ minHeight: 170, width: '100%' }} /> : <div className="hud-skel" style={{ height: 170 }} />)}
      {leftTopTab === 'storage' && (!ed?.storages ? <div className="hud-skel" style={{ height: 170 }} /> : <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <HudKv cols={3} items={[
          { k: '调蓄池', v: ed.storages.count, unit: '座', n: 0 },
          { k: '可用容积', v: ed.storages.availVolM3 / 10000, unit: '万m³', n: 2, color: 'var(--hud-ok)' },
          { k: '可用率', v: ed.storages.availRatePct, unit: '%', n: 1, color: 'var(--hud-primary)' },
        ]} />
        <HudAlertList items={(ed.storages.items || []).map(x => ({
          id: x.id, x, lv: x.fillRatePct > 75 ? 1 : x.fillRatePct > 45 ? 2 : 4,
          tag: <HudTag c={x.fillRatePct > 75 ? 'red' : 'cyan'}>蓄 {fmt(x.fillRatePct, 0)}%</HudTag>,
          title: `${x.name} · 可用 ${fmt(x.availVolM3, 0)}m³ · ${x.state === 'flushing' ? '冲洗中' : x.state === 'emptying' ? '放空中' : x.state === 'filling' ? '进水中' : '待命'}`,
          time: `${x.levelM}m`,
        }))} onItem={a => { const found = allRef.current.find(p => p.id === a.x.id); if (found) setSel(found) }} />
      </div>)}
      {leftTopTab === 'tariff' && (!ed?.tariffSummary ? <div className="hud-skel" style={{ height: 170 }} /> : <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <HudKv cols={3} items={[
          { k: '峰段占比', v: ed.tariffSummary.peakSharePct, unit: '%', n: 1, color: 'var(--hud-orange)' },
          { k: '平段占比', v: ed.tariffSummary.flatSharePct, unit: '%', n: 1 },
          { k: '谷段占比', v: ed.tariffSummary.valleySharePct, unit: '%', n: 1, color: 'var(--hud-ok)' },
        ]} />
        <CaliberNote text={ed.tariffSummary.note} />
        <HudAlertList items={(ed.tariffSummary.highPeakList || []).map(x => ({
          id: x.id, x, lv: x.peakSharePct > 42 ? 1 : 2,
          tag: <HudTag c="orange">峰 {fmt(x.peakSharePct, 0)}%</HudTag>,
          title: `${x.name} · ${x.suggest}`,
        }))} onItem={a => { const found = allRef.current.find(p => p.id === a.x.id); if (found) setSel(found) }} />
      </div>)}
    </HudPanel>
    <HudPanel title={{ list: '泵站列表', overflow: '截流与溢流记录（B03）', prelower: '雨前预降建议（B05）' }[leftBotTab]} icon="list"
      ext={<HudSeg items={[{ k: 'list', t: '列表' }, { k: 'overflow', t: '溢流' }, { k: 'prelower', t: '预降' }]} value={leftBotTab} onChange={setLeftBotTab} />} flex={1}>
      {leftBotTab === 'list' && <>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 5, flexWrap: 'wrap', flex: 'none', marginBottom: 6 }}>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {[
              { k: 'all', t: '全部', c: quickCounts.all },
              { k: 'running', t: '在运', c: quickCounts.running },
              { k: 'abnormal', t: '异常/告警', c: quickCounts.abnormal },
            ].map(item => (
              <button key={item.k} type="button" style={quickChipStyle(quickFilter === item.k)} aria-pressed={quickFilter === item.k} onClick={() => setQuick(item.k)}>
                <span>{item.t}</span>
                <span style={{ opacity: 0.85 }}>{item.c}</span>
              </button>
            ))}
          </div>
          <button type="button" className="hud-btn ghost sm" style={{ height: 24, padding: '0 8px', fontSize: 11 }}
            disabled={exportBusy || !filteredRows.length} onClick={exportLedgerCsv} title="导出当前筛选范围内的泵站运行台账（UTF-8 BOM CSV）">
            <Icon n="file" s={12} />{exportBusy ? '导出中…' : '导出 CSV'}
          </button>
        </div>
        <div className="drh-bar" style={{ marginBottom: 6, gap: 6 }}>
          <HudDropdown value={f.kind} onChange={v => set('kind', v)} items={[{ k: '', t: '全部类型' }, ...Object.entries(PUMP_KIND).map(([k, t]) => ({ k, t }))]} />
          <div style={{ position: 'relative', display: 'flex', alignItems: 'center', flex: '1 1 120px', minWidth: 96 }}>
            <input className="drh-ipt" style={{ width: '100%', paddingRight: f.keyword ? 24 : 8 }} value={f.keyword}
              placeholder="检索泵站名称/编号" onChange={e => set('keyword', e.target.value)} />
            {f.keyword && (
              <button type="button" aria-label="清空检索" onClick={() => set('keyword', '')}
                style={{ position: 'absolute', right: 5, background: 'none', border: 0, color: 'var(--hud-t3)', cursor: 'pointer', display: 'inline-flex', padding: 2 }}>
                <Icon n="x" s={12} />
              </button>
            )}
          </div>
        </div>
        <div className="drh-scroll"><PumpLedgerTable rows={all.loading && !stationSourceList.length ? null : pagedRows} selectedId={sel?.id} onSelect={row => setSel(row.station)} /></div>
        <MiniPager page={safePage} size={SIZE} total={filteredRows.length} onChange={setPage} />
      </>}
      {leftBotTab === 'overflow' && <div className="dr4-local-scroll">
        <OverflowSummary overview={ed} />
        <OverflowEvents summary={overflowSummary} />
      </div>}
      {leftBotTab === 'prelower' && (!ed?.prelower ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        <CaliberNote text={`未来 6h 预报雨量 ${fmt(ed.prelower.forecast6hMm, 1)} mm · ${ed.prelower.note}`} style={{ marginBottom: 6 }} />
        <div className="drh-scroll">
          <HudAlertList items={(ed.prelower.items || []).map(x => ({
            id: `${x.targetType}-${x.targetId}`, x, lv: 2,
            tag: <HudTag c={x.targetType === 'storage' ? 'cyan' : 'amber'}>{x.targetType === 'storage' ? '调蓄池' : '泵站'}</HudTag>,
            title: `${x.name} · 现 ${x.levelM}m → 目标 ${x.targetLevelM}m · 可腾 ${fmt(x.releaseM3, 0)}m³`,
          }))} act={a => <button className="hud-btn sm" disabled={draftBusy} onClick={() => createDraft({ id: a.x.targetId, name: a.x.name, kind: a.x.kind }, a.x.command, a.x.reason)}>生成草稿</button>} empty="当前无需雨前预降的站点" />
        </div>
      </>)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={sel ? `${sel.name} · 单站组态与安防（B01·X40）` : '单站组态'} icon="cpu" ext={sel && <><span className="num">{sel.code}</span><button className="hud-btn sm" style={{ marginLeft: 4 }} onClick={() => setStageMode('3d')}>🏗️ 站内 3D 剖面孪生</button></>} className="dr-pump-station-panel" style={{ flex: 'none' }}>
      {sc && <div className="drh-bar"><HudTag c={sc.forebay?.isDemo ? 'orange' : 'green'}>{sc.forebay?.isDemo ? '演示/估算' : 'IoT 液位'}</HudTag><span className="drh-hint">source: {sc.forebay?.source || 'unknown'} · 非现场 SCADA 实测</span></div>}
      <ScadaDiagram sel={sel} scada={sc} gasPoint={gasPts[0]} onOpenVideo={setVideoModal} draftBusy={draftBusy}
        onCreateDraft={(st, fb) => createDraft(st, st.kind === 'storage' ? '雨前放空预排至 0.9m（保留低位蓄容空间）' : `前池液位按 ${Math.max(1.2, (fb.alertM || 3.5) - 1.5).toFixed(1)}m 经济恒液位调度`)} />
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap', paddingTop: 6, marginTop: 2, borderTop: '1px solid rgba(148,195,240,.14)' }}>
        <HudDeepLink inline to="/biz/equip/ledger" params={{ stationId: sel?.id, stationType: 'pump', facility: 'drainage', plantId: sel?.plantId }}>
          泵组设备档案
        </HudDeepLink>
        <HudDeepLink inline to="/biz/work/board" params={{ plantId: sel?.plantId, kw: sel?.name }}>
          维保工单看板
        </HudDeepLink>
        <HudDeepLink inline to="/biz/work/alarms" params={{ status: 'all', sector: 'drainage', plantId: sel?.plantId, stationId: sel?.id, kw: sel?.name }}>
          告警处置
        </HudDeepLink>
      </div>
    </HudPanel>
    <HudPanel title={{ ops: '扬程单耗与峰谷分析（B04·B06）', level: '前池液位（近72h）', rank: '扬程单耗排行（B04）', gas: 'H₂S 气体监测', dev: '泵组设备明细', qh: '启停控制与 Q-H 效率工况' }[rightBotTab]}
      icon={rightBotTab === 'gas' ? 'flask' : rightBotTab === 'rank' ? 'chart' : rightBotTab === 'dev' ? 'wrench' : 'zap'}
      flex={1}>
      <div className="dr-pro-tabs">{[{ k: 'qh', t: 'Q-H启停' }, { k: 'ops', t: '单耗峰谷' }, { k: 'rank', t: '排行' }, { k: 'level', t: '液位' }, { k: 'gas', t: 'H₂S' }, { k: 'dev', t: '泵组' }].map(tab => <button key={tab.k} type="button" className={'hud-btn ghost sm' + (rightBotTab === tab.k ? ' dr-pro-tab-active' : '')} aria-pressed={rightBotTab === tab.k} onClick={() => setRightBotTab(tab.k)}>{tab.t}</button>)}</div>
      {rightBotTab === 'ops' && <div className="dr4-local-scroll">
        <EnergyMetrics energy={sc?.energy} />
        {scadaSeriesO ? <HudChart option={scadaSeriesO} height={145} /> : <div className="hud-empty">区间电耗缺测</div>}
        <CaliberNote text={sc?.caliber} />
      </div>}
      {rightBotTab === 'rank' && <EnergyRank entries={ed?.energyRank} coverage={ed?.energyCoverage} stations={all.data} scada={sc}
        onSelect={record => { const station = allRef.current.find(p => p.id === record.id); if (station) setSel(station) }} />}
      {rightBotTab === 'level' && <PointSeries points={levelPts} empty="该泵站未接入液位监测" />}
      {rightBotTab === 'gas' && <>
        {gasPts[0] && <div className="drh-hint" style={{ flex: 'none' }}>限值 <span className="num">{gasPts[0].limit}</span> ppm · 当前 <b className={'num ' + (gasPts[0].last > gasPts[0].limit ? 't-danger' : 't-ok')}>{gasPts[0].last}</b> ppm</div>}
        <div style={{ flex: 1, minHeight: 0 }}><PointSeries points={gasPts} empty="该泵站未接入气体监测" /></div>
      </>}
      {rightBotTab === 'dev' && <div style={{ display: 'flex', flexDirection: 'column', gap: 6, flex: 1, minHeight: 0 }}>
        <div className="drh-scroll"><HudAlertList items={devs.data ? devs.data.list.map(d => ({
          id: d.id, lv: d.status === 'fault' ? 1 : d.health < 75 ? 2 : 4, tag: devTag(d.status),
          title: `${d.name} · ${d.category} · ${d.powerKw}kW · 累计 ${fmt(d.runHours, 0)}h`, time: `健康 ${fmt(d.health, 1)}`,
        })) : sel ? null : []} empty="暂无泵组设备" /></div>
        {sel && <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap', flex: 'none', paddingTop: 4, borderTop: '1px solid rgba(148,195,240,.12)' }}>
          <HudDeepLink inline to="/biz/equip/ledger" params={{ stationId: sel.id, stationType: 'pump', facility: 'drainage', plantId: sel.plantId }}>查看泵组设备档案</HudDeepLink>
          <HudDeepLink inline to="/biz/work/board" params={{ plantId: sel.plantId, kw: sel.name }}>查看维保工单</HudDeepLink>
        </div>}
      </div>}
      {rightBotTab === 'qh' && <div className="drh-scroll dr-pump-qh-scroll"><PumpQHPanel key={sel?.id} station={sel} scada={sc?.station?.id === sel?.id ? sc : null} /></div>}
    </HudPanel>
  </>

  const stageStation = sel || list.data?.list?.[0] || all.data?.list?.[0]
  const pumpSuggestPct = Math.round((stormHydraulics?.pump?.activePumpRatio ?? 0.25) * 100)
  const wetwellRiseM = stormHydraulics?.pump?.wetwellRiseM ?? 0
  const storageFillPct = Math.round(stormHydraulics?.pump?.storageFillPct ?? 10)
  const storageOverflowRisk = !!stormHydraulics?.pump?.overflowRisk
  const midStyle = panelsFolded ? { left: 20, right: 20, maxWidth: 1180, margin: '0 auto' } : { left: 428, right: 428 }
  const blStyle = panelsFolded ? { left: 20, maxWidth: 'calc(100% - 40px)' } : { left: 428, maxWidth: 'calc(100% - 856px)' }

  return <>
    {toast}
    <VideoPreviewModal video={videoModal} onClose={() => setVideoModal(null)} />
    <HudStage bg={stageMode === 'map' ? <Map3D m={m} className="drh-safe-map" /> : null}>
      <HudCols width={392} left={panelsFolded ? null : left} right={panelsFolded ? null : right} />
      <div className="drh-mid drh-layout-responsive dr-pump-mid" style={midStyle}>
        <div className="drh-float" style={{ padding: '5px 8px' }}><div className="row" style={{ justifyContent: 'space-between', gap: 6 }}>
          <HudSeg items={[{ k: 'map', t: '🗺️ 泵站调蓄图' }, { k: '3d', t: '🏗️ 站内 3D 剖面孪生' }]} value={stageMode} onChange={setStageMode} />
          <span className="drh-hint" style={{ color: 'var(--hud-warn)', flex: '1 1 220px', minWidth: 0 }}>实测 / 估算 / 演示按各项来源标识；缺测不补零，演示与估算不形成告警事实</span>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4, flex: 'none' }}>
            <P5BPanel domain="drainage" topic="pump" title="无人值守 · 预制泵站" mapState={m} compact />
            <button type="button" className={panelsFolded ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setPanelsFolded(v => !v)} title={panelsFolded ? '展开两侧悬浮面板' : '轻量化折叠侧栏以欣赏实景 3D'}>
              <Icon n="panelToggle" s={13} />{panelsFolded ? '展开侧栏' : '收起侧栏'}
            </button>
          </div>
        </div></div>
        <HudKpis>
          <HudKpi k="泵站 / 调蓄(3D)" icon="pump" v={s ? total : null} n={0} unit="座" sub={`运行 ${n('running')} · 故障 ${n('fault')} · 无人 ${s?.unmanned ?? 0}`} glow={n('fault') ? 'danger' : undefined} />
          <HudKpi k="调蓄可用容积" icon="db" v={ed?.storages ? ed.storages.availVolM3 / 10000 : null} n={2} unit="万m³" color="var(--hud-primary)" sub={`可用率 ${fmt(ed?.storages?.availRatePct, 1)}%（${ed?.storages?.count ?? 0}座）`} />
          <HudKpi k="观测溢流事件" icon="alert" v={metricText(overflowSummary, 'totalCount')} n={0} unit={overflowCount.total == null ? undefined : '次'} glow={overflowStatus.alarm ? 'danger' : undefined} sub={metaText(overflowSummary) + ' · 待核实 ' + (overflowCount.pending == null ? '缺测' : overflowCount.pending + ' 次') + ' · 有效体积 ' + (measuredValid(overflowSummary) ? metricText(overflowSummary, 'totalVolM3', 'm³', 2) : '缺测')} />
          <HudKpi k="雨前预降建议" icon="cloudRain" v={ed?.prelower?.items?.length} n={0} unit="站" color="var(--hud-warn)" sub={`未来6h降雨 ${fmt(ed?.prelower?.forecast6hMm, 1)}mm`} />
          <HudKpi k="环境安防告警" icon="shield" v={ed?.envAlarms} n={0} unit="站" color={ed?.envAlarms ? 'var(--hud-danger)' : 'var(--hud-ok)'} sub="水淹 / 烟感 / 门禁异常" />
        </HudKpis>
        <div className="drh-row" style={{ flexWrap: 'wrap' }}>
          <div className="drh-float"><div className="row">
            {[['net', '连贯管网'], ['pump3d', '泵站/调蓄3D柱'], ['cso', '截流溢流点']].map(([k, lbl]) =>
              <label key={k} className="drh-chk"><input type="checkbox" checked={showLayers[k]} onChange={e => setShowLayers(x => ({ ...x, [k]: e.target.checked }))} />{lbl}</label>)}
          </div></div>
          <div className="drh-float" role="region" aria-label="本地暴雨工况推演同步卡" style={{ flex: '1 1 460px', maxWidth: 660, padding: '6px 10px', gap: 5 }}>
            <div className="row" style={{ justifyContent: 'space-between', gap: 6 }}>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontWeight: 600, color: 'var(--hud-t1)', fontSize: 11.5 }}>
                <Icon n="cloudRain" s={13} c="var(--hud-primary)" />
                本地暴雨工况推演（不修改实测报警口径）
              </span>
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                <HudSeg items={STORM_PRESETS.map(p => ({ k: p.key, t: p.label }))} value={stormState.preset} onChange={setStormPreset} />
                <button type="button" className={stormState.playing ? 'hud-btn ai sm' : 'hud-btn ghost sm'} style={{ height: 24, padding: '0 8px', fontSize: 11 }} onClick={toggleStormPlay}>
                  {stormState.playing ? '暂停' : '演进'}
                </button>
              </div>
            </div>
            <div className="row" style={{ justifyContent: 'space-between', fontSize: 11.5, color: 'var(--hud-t2)' }}>
              <span>降雨 <b className="num t-cyan">{Math.round(stormState.rainMmH)}</b> mm/h · 历时 <b className="num">{stormState.durationH.toFixed(1)}</b>h</span>
              <span>建议启泵比例 <b className="num t-ok">{pumpSuggestPct}%</b></span>
              <span>前池抬升 <b className="num" style={{ color: wetwellRiseM >= 2 ? 'var(--hud-orange)' : 'var(--hud-primary)' }}>+{wetwellRiseM.toFixed(2)} m</b></span>
              <span>调蓄预估填充 <b className="num" style={{ color: storageOverflowRisk ? 'var(--hud-danger)' : 'var(--hud-aqua)' }}>{storageFillPct}%</b></span>
            </div>
          </div>
        </div>
      </div>
      <div className="drh-bl drh-float" style={blStyle} aria-label="地图图例"><div className="row">
        <span className="drh-lg"><i className="dot" style={{ background: '#2ee6a6' }} />运行泵站</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#b37feb' }} />调蓄池3D</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#7a9ab8' }} />待机</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />故障/溢流中</span>
      </div></div>
    </HudStage>
    {stageMode === '3d' && stageStation && <div className="dr4-safe-overlay">
      <Suspense fallback={<div className="hud-empty">站内 3D 孪生加载中…</div>}>
        <PumpStation3D key={`${stageStation.id}:${stageStation.kind}`} station={stageStation} scada={sc} devices={devs.data?.list} levelPts={levelPts} gasPts={gasPts} onClose={() => setStageMode('map')} />
      </Suspense>
    </div>}
  </>
}
