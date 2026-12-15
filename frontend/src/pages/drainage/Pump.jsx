import P5BPanel from './P5BPanel'
// 泵站调蓄（T23 A 范式 + T24 Map3D + T25 第 2b 批 B01-B06、X40）：
// 单站组态 + 调蓄池库容曲线与冲洗放空 + 截流溢流记录 + 扬程单耗 + 雨前预降联动 + 峰谷启停建议 + 环境安防
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudRankBar, HudChart, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, PUMP_KIND, PUMP_STATUS, pumpTag, pieOpt, PointSeries, grad, tsLabel, useToast, CaliberNote, VideoPreviewModal } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, addExtrusionLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useNetLines } from './geo3d'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import ScadaDiagram from './pump/ScadaDiagram'
import PumpQHPanel from './pro/PumpQHPanel'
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
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [toast, say] = useToast()
  const [videoModal, setVideoModal] = useState(null)
  const [draftBusy, setDraftBusy] = useState(false)
  const [stageMode, setStageMode] = useState('map')
  const [panelsFolded, setPanelsFolded] = useState(false)
  const { state: stormState, hydraulics: stormHydraulics, setPreset: setStormPreset, togglePlay: toggleStormPlay } = useStormSim()

  const stats = useApi(() => dapi.pumpStats(), [])
  const ext = useApi(() => dapi.pumpOverviewExt(), [])
  const list = useApi(() => api.pumpStations({ ...f, page, size: SIZE }), [f.kind, f.status, f.keyword, page])
  const all = useApi(() => api.pumpStations({ size: 500 }), [])
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list[0]) }, [list.data])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  const devs = useApi(() => sel ? api.devices({ station_type: 'pump', station_id: sel.id, size: 50 }) : Promise.resolve(null), [sel?.id])
  const pts = useApi(() => sel ? dapi.pointsByTarget('pump', sel.id) : Promise.resolve([]), [sel?.id])
  const scada = useApi(() => sel ? dapi.pumpScada(sel.id) : Promise.resolve(null), [sel?.id])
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
        tip: f => { const o = f.properties; return `<b>${escapeHtml(o.well)}</b>（${escapeHtml(o.river)}）<br/>${o.active === true || o.active === 'true' ? '<b style="color:#ff4d4f">溢流中</b>' : '历史溢流点'} · ${escapeHtml(o.vol)} m³ / ${escapeHtml(o.dur)} min` },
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
          well: ev.wellName, river: ev.river, active: ev.active, vol: ev.volumeM3, dur: ev.durationMin,
          c: ev.active ? '#ff4d4f' : '#ff8a3d', r: ev.active ? 7 : 4.5,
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

  const s = stats.data, ed = ext.data, sc = scada.data
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const total = (s?.status || []).reduce((a, b) => a + b.n, 0)

  const kindO = useMemo(() => s && pieOpt(s.kind.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'] }), [s])
  const devO = useMemo(() => s && pieOpt(s.devices.map(x => ({ name: ({ running: '运行', stopped: '备用', fault: '故障', maintain: '检修' })[x.k] || x.k, value: x.n })),
    { center: ['30%', '52%'], colors: s.devices.map(x => ({ running: '#34d399', stopped: '#60a5fa', fault: '#f87171', maintain: '#fbbf24' })[x.k] || '#8aa') }), [s])

  const scadaSeriesO = useMemo(() => {
    const ser = sc?.energy?.series; if (!ser?.length) return null
    return {
      grid: { left: 42, right: 44, top: 28, bottom: 22 }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 10 } },
      xAxis: { type: 'category', data: ser.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10, interval: 11 } },
      yAxis: [{ type: 'value', name: 'kWh' }, { type: 'value', name: 'm', splitLine: { show: false } }],
      series: [
        { name: '分时电耗', type: 'bar', barMaxWidth: 5, data: ser.map(x => ({ value: x.kwh, itemStyle: { color: x.tariff === '峰' ? '#fb923c' : x.tariff === '谷' ? '#34d399' : '#38bdf8' } })) },
        { name: '前池液位', type: 'line', yAxisIndex: 1, smooth: true, showSymbol: false, data: ser.map(x => x.level), lineStyle: { color: '#2dd4bf', width: 1.5 } },
      ],
    }
  }, [sc])

  const listItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.status === 'fault' ? 1 : r.level >= 3.5 ? 2 : 4,
    tag: pumpTag(r.status),
    title: `${r.code} · ${r.name} · ${PUMP_KIND[r.kind] || r.kind} · ${fmt(r.capacity, 0)}${r.kind === 'storage' ? 'm³' : 'm³/h'}`,
    time: `前池 ${r.level}m`,
  })) : null

  const left = <>
    <HudPanel title="站池构成 · 调蓄 · 峰谷" icon="pump"
      ext={<HudSeg items={[{ k: 'kind', t: '类型' }, { k: 'dev', t: '泵组' }, { k: 'storage', t: '调蓄池' }, { k: 'tariff', t: '峰谷' }]} value={leftTopTab} onChange={setLeftTopTab} />}
      style={{ flex: 'none', height: 245 }}>
      {(leftTopTab === 'kind' || leftTopTab === 'dev') && ((leftTopTab === 'kind' ? kindO : devO) ? <HudChart option={leftTopTab === 'kind' ? kindO : devO} /> : <div className="hud-skel" style={{ height: 170 }} />)}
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
        <div className="drh-bar">
          <HudDropdown value={f.kind} onChange={v => set('kind', v)} items={[{ k: '', t: '全部类型' }, ...Object.entries(PUMP_KIND).map(([k, t]) => ({ k, t }))]} />
          <HudDropdown value={f.status} onChange={v => set('status', v)} items={[{ k: '', t: '全部状态' }, ...['running', 'standby', 'fault'].map(k => ({ k, t: PUMP_STATUS[k] }))]} />
          <input className="drh-ipt" style={{ width: 92, minWidth: 72, flex: '1 1 80px' }} placeholder="编号筛选" onKeyDown={e => e.key === 'Enter' && set('keyword', e.target.value.trim())} />
        </div>
        <div className="drh-scroll"><HudAlertList items={listItems} onItem={a => setSel(a.r)} empty="无符合条件的泵站" /></div>
        {list.data && <MiniPager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </>}
      {leftBotTab === 'overflow' && (!ed?.overflows ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        <HudKv cols={3} items={[
          { k: '近30日溢流', v: ed.overflows.totalCount, unit: '次', n: 0 },
          { k: '溢流历时', v: ed.overflows.totalDurMin, unit: 'min', n: 0 },
          { k: '估算溢流量', v: ed.overflows.totalVolM3, unit: 'm³', n: 0, color: 'var(--hud-danger)' },
        ]} />
        <div className="drh-scroll" style={{ marginTop: 6 }}>
          <HudAlertList items={(ed.overflows.items || []).map(ev => ({
            id: ev.id, ev, lv: ev.active ? 1 : 3,
            tag: <HudTag c={ev.active ? 'red' : 'amber'}>{ev.active ? '溢流中' : '历史'}</HudTag>,
            title: `${ev.wellName}（${ev.river}）· 闸开度 ${fmt(ev.gateOpenPct, 0)}% · 溢流 ${fmt(ev.volumeM3, 0)}m³ · ${ev.reason}`,
            time: `${ev.durationMin}m`,
          }))} empty="暂无截流溢流记录" />
        </div>
      </>)}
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
    <HudPanel title={sel ? `${sel.name} · 单站组态与安防（B01·X40）` : '单站组态'} icon="cpu" ext={sel && <><span className="num">{sel.code}</span><button className="hud-btn sm" style={{ marginLeft: 6 }} onClick={() => setStageMode('3d')}>🏗️ 站内 3D 剖面孪生</button></>} style={{ flex: 'none' }}>
      {sc && <div className="drh-bar"><HudTag c={sc.forebay?.isDemo ? 'orange' : 'green'}>{sc.forebay?.isDemo ? '演示/估算' : 'IoT 液位'}</HudTag><span className="drh-hint">source: {sc.forebay?.source || 'unknown'} · 非现场 SCADA 实测</span></div>}
      <ScadaDiagram sel={sel} scada={sc} onOpenVideo={setVideoModal} draftBusy={draftBusy}
        onCreateDraft={(st, fb) => createDraft(st, st.kind === 'storage' ? '雨前放空预排至 0.9m（保留低位蓄容空间）' : `前池液位按 ${Math.max(1.2, (fb.alertM || 3.5) - 1.5).toFixed(1)}m 经济恒液位调度`)} />
      <HudDeepLink to="/biz/equip/ledger" params={{ id: sel?.id }}>设备台账与检修 · 去业务系统办理</HudDeepLink>
    </HudPanel>
    <HudPanel title={{ ops: '扬程单耗与峰谷分析（B04·B06）', level: '前池液位（近72h）', rank: '扬程单耗排行（B04）', gas: 'H₂S 气体监测', dev: '泵组设备明细', qh: '启停控制与 Q-H 效率工况' }[rightBotTab]}
      icon={rightBotTab === 'gas' ? 'flask' : rightBotTab === 'rank' ? 'chart' : rightBotTab === 'dev' ? 'wrench' : 'zap'}
      flex={1}>
      <div className="dr-pro-tabs">{[{ k: 'qh', t: 'Q-H启停' }, { k: 'ops', t: '单耗峰谷' }, { k: 'rank', t: '排行' }, { k: 'level', t: '液位' }, { k: 'gas', t: 'H₂S' }, { k: 'dev', t: '泵组' }].map(tab => <button key={tab.k} type="button" className={'hud-btn ghost sm' + (rightBotTab === tab.k ? ' dr-pro-tab-active' : '')} aria-pressed={rightBotTab === tab.k} onClick={() => setRightBotTab(tab.k)}>{tab.t}</button>)}</div>
      {rightBotTab === 'ops' && (!sc ? <div className="hud-skel" style={{ height: 150 }} /> : <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <CaliberNote text={sc.energy?.advice} />
        <HudKv cols={4} items={[
          { k: '扬程单耗', v: sc.energy?.headUnitKwh, unit: 'kWh/(m³·m)', n: 4, color: 'var(--hud-primary)' },
          { k: '扬程 / 水位差', v: `${fmt(sc.energy?.headM, 1)}/${fmt(sc.energy?.waterDiffM, 1)}m` },
          { k: '泵效', v: sc.energy?.etaPct, unit: '%', n: 0 },
          { k: '峰谷占', v: `${fmt(sc.energy?.peakSharePct, 0)}/${fmt(sc.energy?.valleySharePct, 0)}%` },
        ]} />
        {scadaSeriesO ? <HudChart option={scadaSeriesO} height={145} /> : <div className="hud-empty">无分时电耗曲线</div>}
        <CaliberNote text={sc.caliber} />
      </div>)}
      {rightBotTab === 'rank' && <>
        <HudRankBar items={ed?.energyRank ? ed.energyRank.map(x => ({ id: x.id, name: `${x.name}(${fmt(x.headUnitKwh, 4)})`, v: +(x.headUnitKwh * 1000).toFixed(2), c: x.overPct > 15 ? 'warn' : 'ok' })) : null}
          unit="Wh/(m³·m)" n={2} avg limit={12} onItem={x => setSel(allRef.current.find(p => p.id === x.id) || sel)} empty="暂无扬程单耗排行" />
        <div className="drh-hint" style={{ marginTop: 6 }}>扬程单耗 = 单位体积提升 1 米高程耗电（展示为 Wh/(m³·m) = 1000×kWh/(m³·m)）</div>
      </>}
      {rightBotTab === 'level' && <PointSeries points={levelPts} empty="该泵站未接入液位监测" />}
      {rightBotTab === 'gas' && <>
        {gasPts[0] && <div className="drh-hint" style={{ flex: 'none' }}>限值 <span className="num">{gasPts[0].limit}</span> ppm · 当前 <b className={'num ' + (gasPts[0].last > gasPts[0].limit ? 't-danger' : 't-ok')}>{gasPts[0].last}</b> ppm</div>}
        <div style={{ flex: 1, minHeight: 0 }}><PointSeries points={gasPts} empty="该泵站未接入气体监测" /></div>
      </>}
      {rightBotTab === 'dev' && <div className="drh-scroll"><HudAlertList items={devs.data ? devs.data.list.map(d => ({
        id: d.id, lv: d.status === 'fault' ? 1 : d.health < 75 ? 2 : 4, tag: devTag(d.status),
        title: `${d.name} · ${d.category} · ${d.powerKw}kW · 累计 ${fmt(d.runHours, 0)}h`, time: `健康 ${fmt(d.health, 1)}`,
      })) : sel ? null : []} empty="暂无泵组设备" /></div>}
      {rightBotTab === 'qh' && <div className="drh-scroll"><PumpQHPanel key={sel?.id} station={sel} scada={sc?.station?.id === sel?.id ? sc : null} /></div>}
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
      <div className="drh-mid drh-layout-responsive" style={midStyle}>
        <div className="drh-float" style={{ padding: '6px 10px' }}><div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <HudSeg items={[{ k: 'map', t: '🗺️ 泵站调蓄图' }, { k: '3d', t: '🏗️ 站内 3D 剖面孪生' }]} value={stageMode} onChange={setStageMode} />
          <span className="drh-hint" style={{ color: 'var(--hud-warn)', flex: '1 1 220px', minWidth: 0 }}>演示/估算口径，非现场 SCADA 实测 · 单站数据来源见各项 source 标记</span>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flex: 'none' }}>
            <P5BPanel domain="drainage" topic="pump" title="无人值守 · 预制泵站" mapState={m} compact />
            <button type="button" className={panelsFolded ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setPanelsFolded(v => !v)} title={panelsFolded ? '展开两侧悬浮面板' : '轻量化折叠侧栏以欣赏实景 3D'}>
              <Icon n="panelToggle" s={13} />{panelsFolded ? '展开侧栏' : '收起侧栏'}
            </button>
          </div>
        </div></div>
        <HudKpis>
          <HudKpi k="泵站 / 调蓄(3D)" icon="pump" v={s ? total : null} n={0} unit="座" sub={`运行 ${n('running')} · 故障 ${n('fault')} · 无人 ${s?.unmanned ?? 0}`} glow={n('fault') ? 'danger' : undefined} />
          <HudKpi k="调蓄可用容积" icon="db" v={ed?.storages ? ed.storages.availVolM3 / 10000 : null} n={2} unit="万m³" color="var(--hud-primary)" sub={`可用率 ${fmt(ed?.storages?.availRatePct, 1)}%（${ed?.storages?.count ?? 0}座）`} />
          <HudKpi k="截流溢流(30日)" icon="alert" v={ed?.overflows?.totalCount} n={0} unit="次" color="var(--hud-orange)" glow={ed?.overflows?.activeCount ? 'danger' : undefined} sub={`溢流中 ${ed?.overflows?.activeCount ?? 0} · 总量 ${fmt(ed?.overflows?.totalVolM3, 0)}m³`} />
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
    {stageMode === '3d' && stageStation && <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
      <Suspense fallback={<div className="hud-empty">站内 3D 孪生加载中…</div>}>
        <PumpStation3D key={`${stageStation.id}:${stageStation.kind}`} station={stageStation} scada={sc} devices={devs.data?.list} levelPts={levelPts} gasPts={gasPts} onClose={() => setStageMode('map')} />
      </Suspense>
    </div>}
  </>
}
