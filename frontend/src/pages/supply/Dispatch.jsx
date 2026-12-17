import { t29supfScalar, t29supfReadingText, t29supfNumber, t29supfSum, t29supfMax, t29supfValue } from './t29supf'
import { T29supfMeta, T29supfVerdict, T29supfChart as Chart, T29supfKpi as HudKpi, T29supfBar as HudBar, T29supfKv as HudKv } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 供水调度（T25）：X49 原水四类调度(指挥/日常/模拟/紧急) + S09 历史需水预测误差与多方案对比 +
// S10 应急与备用水源 Map3D 联动；全页仅做只读方案模拟与调度态势展示（不写 PLC/不建单）
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, Pager, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudTag, HudAlertList } from '../../components/hud'
import { addExtrusionLayer, addLineLayer, addPointLayer, bindInteraction, circlePolygon, setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import DemandDispatch, { DispatchNavigator } from './pro/DemandDispatch'
import { number as engNumber, planReservoir } from './pro/engineering'
import {
  SupKpi, SupSeg, SupAi, SupRole, usePerm, useSupToast, supStatusTag, supLoadColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supValAxis, supLine, supLimit, supTs,
} from './common'
import { SupPanelMap3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD_PANEL } from './stage3d'

export const SUP_DISP_ST = { draft: ['gray', '草稿·待审核'], issued: ['blue', '已下发'], executing: ['orange', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const DISP_LV = { draft: 3, issued: 2, executing: 2, rejected: 1 }
const loadCls = v => v == null ? 'muted' : v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const PRESS_MIN = 0.28
const DISP_PLAN_CFG = { depth: 6, low: 1.8, high: 5.4, strength: 0.6 }
const asPlanNum = value => engNumber(value) ?? engNumber(value?.value)
const asPlanTs = value => {
  const numeric = asPlanNum(value)
  if (numeric != null) return numeric
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : null
}
const touPeriod = hour => {
  if (hour >= 0 && hour < 8) return '谷电'
  if ((hour >= 8 && hour < 12) || (hour >= 17 && hour < 21)) return '峰电'
  return '平电'
}

function EmergencyMapPanel({ em, rawPipes }) {
  const emMap = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = emMap
  const landmarkRef = useRef(null)
  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    const landmarks = addThreeLandmarkLayer(map, ml, 'sup-disp-3d', { items: [], lowEnd: emMap.lowEnd })
    landmarkRef.current = landmarks
    addLineLayer(map, 'em-pipe', { data: EMPTY_FC, colors: { normal: '#38bdf8', backup: '#fb923c' }, widthStops: [[800, 2.5], [1400, 4]], opacity: 0.9, flow: true })
    addExtrusionLayer(map, 'em-plant', { data: EMPTY_FC, heightProp: 'h', color: SUP_C.aqua, opacity: 0.88 })
    addPointLayer(map, 'em-src', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const sFlow = startFlow(map, 'em-pipe-flow')
    const off = bindInteraction(map, ml, ['em-src', 'em-plant'], {
      tip: f => `<b>${escapeHtml(f.properties?.name)}</b><br/>${escapeHtml(f.properties?.info || '')}`,
    })
    return () => { sFlow(); off(); landmarks.remove?.(); cityStyle.remove?.(); landmarkRef.current = null }
  }, [ready, map, ml, emMap.lowEnd])

  useEffect(() => {
    if (!ready || !map) return
    const rPipes = rawPipes || []
    setData(map, 'em-pipe', fc(rPipes.filter(p => p.path?.length > 1).map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: { id: p.id, kind: p.status === 'backup' ? 'backup' : 'normal', d: p.diameter },
    }))))
    setData(map, 'em-plant', fc((em?.plants || []).filter(p => p.lng && p.lat).map(p => circlePolygon(p.lng, p.lat, 380, {
      name: p.name, info: `供水规模 ${fmt(p.capacity, 0)} 万m³/d`, h: 360,
    }))))
    setData(map, 'em-src', fc([
      ...(em?.sources || []).filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
        name: s.name, info: `${s.kind} · ${s.switchStatus} · 余量 ${fmt(s.remainWanM3, 0)} 万m³`,
        c: s.kind === '应急备用' ? SUP_C.orange : SUP_C.primary, r: s.kind === '应急备用' ? 9 : 7,
      })),
      ...(em?.plans || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        name: p.name, info: `应急可用 ${fmt(p.availWanM3, 0)} 万m³ (${fmt(p.supplyDays, 1)}天) · 切换 ${p.switchMin}min`,
        c: SUP_C.muted, r: 6,
      })),
    ]))
    landmarkRef.current?.update([
      ...(em?.plants || []).filter(p => p.lng && p.lat).map(p => ({
        lng: p.lng, lat: p.lat, kind: 'waterplant', name: p.name, state: 'normal',
        info: `供水规模 ${fmt(p.capacity, 0)} 万m³/d`,
      })),
      ...(em?.sources || []).filter(s => s.lng && s.lat).map(s => ({
        lng: s.lng, lat: s.lat, kind: s.kind === '应急备用' ? 'waterplant' : 'pump', name: s.name,
        state: s.switchStatus, info: `${s.kind} · ${s.switchStatus} · 余量 ${fmt(s.remainWanM3, 0)} 万m³`,
      })),
      ...(em?.plans || []).filter(p => p.lng && p.lat).map(p => ({
        lng: p.lng, lat: p.lat, kind: 'beacon', state: 'missing', name: p.name,
        info: `应急可用 ${fmt(p.availWanM3, 0)} 万m³ · 切换 ${p.switchMin}min`,
      })),
    ])
  }, [ready, map, em, rawPipes])

  const emFitPts = useMemo(() => (em?.sources || []).map(s => [s.lng, s.lat]), [em])
  useSupFit3D(emMap, emFitPts, em ? 'ok' : '', { pad: SUP_FIT_PAD_PANEL })

  return <HudPanel title="应急与备用水源一张图" icon="map" noPad style={{ gridColumn: 'span 2' }}>
    <SupPanelMap3D m={emMap}>
      <div className="sup-ovl bl"><div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.primary }} />主水源</span>
        <span className="sup-lg"><i style={{ background: SUP_C.orange }} />应急备用水源</span>
        <span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />水厂</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />应急加压预案点</span>
      </div></div>
    </SupPanelMap3D>
  </HudPanel>
}

export default function Dispatch() {
  const [rawMode, setRawMode] = useState('command') // command | daily | simulate | emergency
  const ov = useApi(() => supApi.dispatch(), [])
  const enh = useApi(() => supApi.dispatchEnhanced(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const perm = usePerm(supApi.perm)

  const d = ov.data
  const ed = enh.data
  const plants = d?.plants || []
  const sugs = d?.suggestions || []
  const [sel, setSel] = useState(null)
  const cur = plants.find(p => p.id === sel) || plants.at(0)
  const [st, setSt] = useState('')
  const [page, setPage] = useState(1)
  const orders = useApi(() => supApi.dispOrders({ page, size: 6, status: st }), [page, st])

  // S09/X49 只读模拟参数
  const [simCfg, setSimCfg] = useState({ pressDeltaMpa: 0.02, valleyCutPump: true, useBackupSource: false, backupRatioPct: 20 })
  const [simRes, setSimRes] = useState(null)
  const [simBusy, setSimBusy] = useState(false)

  const [hideSide, setHideSide] = useState(false)
  const [toast, say] = useSupToast()

  const runSim = cfg => {
    setSimBusy(true)
    supApi.dispatchSimulate({ mode: rawMode, ...cfg }).then(setSimRes).catch(e => say('模拟失败：' + e.message, true)).finally(() => setSimBusy(false))
  }
  useEffect(() => {
    if (rawMode === 'simulate' && !simRes) runSim(simCfg)
    // eslint-disable-next-line
  }, [rawMode])

  const total = d?.total || []
  const tsA = total.filter(x => x.actual != null).map(x => x.ts)
  const tsF = total.filter(x => x.forecast != null).slice(0, 24).map(x => x.ts)
  const sum = (arr, f) => t29supfSum(arr.map(f))
  const capH = sum(plants, p => t29supfNumber(p.capacity) == null ? null : p.capacity * 1e4 / 24)
  const fVals = total.map(x => x.forecast).filter(v => v != null)
  const fPeak = fVals.length ? t29supfMax(fVals) : null
  const peakRate = capH > 0 && fPeak != null ? fPeak / capH * 100 : null
  const minP = plants.filter(p => p.minPress != null).reduce((a, p) => (!a || p.minPress < a.minPress ? p : a), null)
  const netBalance = useMemo(() => {
    const surplusM3h = capH != null && fPeak != null ? capH - fPeak : null
    const tankEntries = plants.map(p => ({ p, pct: t29supfValue(p.readings?.tankPct) })).filter(x => x.pct != null)
    const lowTanks = tankEntries.filter(x => x.pct < 30)
    const watchTanks = tankEntries.filter(x => x.pct >= 30 && x.pct < 40)
    const highTanks = tankEntries.filter(x => x.pct > 85)
    return { surplusM3h, measuredCount: tankEntries.length, lowTanks, watchTanks, highTanks }
  }, [capH, fPeak, plants])

  const plantO = useMemo(() => cur && {
    animation: false, grid: { left: 52, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际', (cur.actual || []).map((v, i) => [tsA[i], v]), SUP_C.primary, { areaStyle: { color: supGrad('56,189,248', 0.25) } }),
      supLine('预测', (cur.forecast || []).map((v, i) => [tsF[i], v]), SUP_C.warn, { lineStyle: { color: SUP_C.warn, type: 'dashed', width: 2 },
        markLine: supLimit(cur.capH, '设计能力 ' + fmt(cur.capH, 0), SUP_C.orange) }),
    ],
  }, [cur?.id, d])

  const simO = useMemo(() => {
    const rows = simRes?.series
    if (!rows?.length) return null
    return {
      animation: false, grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('MPa'), supValAxis('电耗 kWh', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('基准压力', rows.map(r => [r.ts, t29supfScalar(r, 'basePress')]), SUP_C.muted, { lineStyle: { color: SUP_C.muted, type: 'dashed', width: 1.5 } }),
        supLine('模拟压力', rows.map(r => [r.ts, t29supfScalar(r, 'simPress')]), SUP_C.aqua, { markLine: supLimit(PRESS_MIN, '下限 0.28') }),
        supLine('模拟电耗', rows.map(r => [r.ts, t29supfScalar(r, 'simKwh')]), SUP_C.warn, { yAxisIndex: 1 }),
      ],
    }
  }, [simRes])

  const loading = (q, t = q.loading ? '加载中…' : '暂无带来源的历史') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const orderItems = orders.data && (orders.data.list || []).map(r => ({
    id: r.id, lv: DISP_LV[r.status] || 4, status: r.status,
    tag: r.fromAi ? <HudTag c="ai">AI</HudTag> : <HudTag c="cyan">人工</HudTag>,
    title: `${r.code} · ${r.targetName} · ${r.command || ''}`, time: supTs(r.createdAt),
  }))
  const pc = peakRate != null ? supLoadColor(peakRate) : undefined
  const lowP = minP?.minPress != null && minP.minPress < PRESS_MIN
  const fcEval = ed?.forecastEval || {}
  const em = ed?.emergency || {}

  const dispatchPlanInfo = useMemo(() => {
    const hours = tsF.map(asPlanTs)
    const validHours = hours.length === 24 && hours.every((ts, i) => ts != null && (i === 0 || ts - hours[i - 1] === 3600000))
    if (!validHours || !cur) return null
    const demand = (cur.forecast || []).map(asPlanNum)
    const capacity = asPlanNum(cur.capH)
    const volume = asPlanNum(cur.tankM3)
    const initialPct = asPlanNum(cur.tank)
    const plan = planReservoir({ demand, capacity, volume, initialPct, ...DISP_PLAN_CFG })
    if (!plan) return null
    const peakDemand = Math.max(...plan.rows.map(r => r.demand))
    const peakSupply = Math.max(...plan.rows.map(r => r.supply))
    const peakReductionPct = peakDemand > 0 ? (plan.peakReduction / peakDemand) * 100 : 0
    let valleyStoreM3 = 0
    let peakShaveM3 = 0
    const rows = plan.rows.map((r, i) => {
      const ts = hours[i]
      const clockHour = ts != null ? new Date(ts).getHours() : r.hour
      const period = touPeriod(clockHour)
      const levelBefore = plan.levels[i]
      const levelAfter = plan.levels[i + 1]
      const levelDelta = levelAfter - levelBefore
      if (period === '谷电') valleyStoreM3 += r.delta
      if (period === '峰电') peakShaveM3 -= r.delta
      return { ...r, ts, clockHour, period, levelBefore, levelAfter, levelDelta }
    })
    const ecoPlan = (ed?.plans || []).find(p => p.key === 'valley_eco')
    const basePlan = (ed?.plans || []).find(p => p.key === 'baseline')
    const ecoSavePct = engNumber(ecoPlan?.savePct)
    const ecoSaveKwh = engNumber(basePlan?.totalKwh) != null && engNumber(ecoPlan?.totalKwh) != null
      ? Math.max(0, Number(basePlan.totalKwh) - Number(ecoPlan.totalKwh))
      : null
    return {
      plan,
      rows,
      peakDemand,
      peakSupply,
      peakReduction: plan.peakReduction,
      peakReductionPct,
      valleyStoreM3: Math.max(0, valleyStoreM3),
      peakShaveM3: Math.max(0, peakShaveM3),
      ecoSavePct,
      ecoSaveKwh,
    }
  }, [cur, tsF, ed?.plans])

  const evalCols = [
    { k: 'statDate', t: '日期' },
    { k: 'forecastM3d', t: '预测 m³', r: r => <span className="num">{fmt(r.forecastM3d, 0)}</span> },
    { k: 'actualM3d', t: '实际 m³', r: r => <span className="num">{fmt(r.actualM3d, 0)}</span> },
    { k: 'mapePct', t: 'MAPE%', r: r => <span className="num" style={{ color: r.mapePct == null ? SUP_C.muted : r.mapePct > 4 ? SUP_C.warn : SUP_C.ok }}>{fmt(r.mapePct, 2)}%</span> },
    { k: 'maeM3h', t: 'MAE(m³/h)', r: r => <span className="num">{fmt(r.maeM3h, 1)}</span> },
  ]

  const emCols = [
    { k: 'name', t: '应急预案', r: r => <span className="sup-ell" style={{ maxWidth: 130 }}>{r.name}<T29supfMeta meta={r} /></span> },
    { k: 'backupSourceName', t: '备用水源' },
    { k: 'availWanM3', t: '可用万m³', r: r => <span className="num t-aqua">{fmt(r.availWanM3, 0)}</span> },
    { k: 'supplyDays', t: '支撑天数', r: r => <span className="num">{fmt(r.supplyDays, 1)}天</span> },
    { k: 'switchMin', t: '切换', r: r => <span className="num">{r.switchMin}min</span> },
  ]

  return <div className="sup-ce sup-l02-stage sup-dispatch-page">
    {toast}
    <div className="sup-fbar sup-src-toolbar">
      <div className="sup-src-toolbar-l">
        <span className="sup-mute">调度模式</span>
        <SupSeg value={rawMode} onChange={setRawMode} options={[['command', '调度指挥'], ['daily', '日常调度'], ['simulate', '模拟调度'], ['emergency', '紧急调度']]} />
        <DispatchNavigator />
      </div>
      <div className="sup-src-toolbar-r">
        <P5BPanel domain="supply" topic="dispatch" title="用水大户 · 经营效益 · 热线" compact />
        <T29supfMeta data={d} label="数据口径" />
        <button type="button" className={'sup-8pill' + (hideSide ? ' on' : '')} onClick={() => setHideSide(v => !v)}>{hideSide ? '展开右侧栏' : '收起右侧栏'}</button>
      </div>
    </div>

    <HudKpis>
      <SupKpi k="总设计能力" icon="factory" v={d ? fmt(capH, 0) : null} unit="m³/h" sub={`${plants.length} 座水厂`} />
      <HudKpi kind="gauge" k="高峰预测负荷率" icon="gauge" v={peakRate} unit="%" n={1} pct={peakRate} ringColor={pc} color={pc}
        sub={`未来24h高峰 ${d ? fmt(fPeak, 0) : '--'} m³/h`} />
      <SupKpi k="7日需水预测误差" icon="activity" v={fcEval.avgMapePct != null ? fmt(fcEval.avgMapePct, 2) : null} unit="%" c={SUP_C.aqua}
        sub={`平均偏差 MAE ${fmt(fcEval.avgMaeM3h, 1)} m³/h`} />
      <SupKpi k="最不利点预测压力" icon="gauge" v={minP ? fmt(minP.minPress, 3) : null} unit="MPa" c={minP ? (lowP ? SUP_C.danger : SUP_C.ok) : undefined}
        sub={minP ? `${minP.minPressDma || ''} ${minP.minPressAt || ''}` : ''} glow={lowP ? 'danger' : undefined} />
      <SupKpi k="应急备用水源可用" icon="shield" v={em.totalAvailWanM3 != null ? fmt(em.totalAvailWanM3, 0) : null} unit="万m³" c={SUP_C.ok}
        sub={`预案 ${em.planCount ?? '--'} 项 · 可联动应急加压`} />
    </HudKpis>

    <div className={'sup-grid sup-disp-grid' + (hideSide ? ' hide-side' : '')}>
      {rawMode === 'emergency' ? <>
        <EmergencyMapPanel em={ed?.emergency} rawPipes={raw.data?.rawPipes} />
        <HudPanel title="备用水源与应急加压预案台账" icon="shield" style={{ gridColumn: 'span 2' }}>
          <T29supfMeta meta={em} /><div className="sup-tb"><DataTable columns={emCols} rows={em.plans} rowKey="id" /></div>
        </HudPanel>
      </> : rawMode === 'simulate' ? <>
        <HudPanel title="只读调度沙盘模拟（不写PLC）" icon="sliders" style={{ gridColumn: 'span 2' }}
          ext={<button className="hud-btn ai sm" disabled={simBusy} onClick={() => runSim(simCfg)}>{simBusy ? '推演中…' : '重新推演'}</button>}>
          <div className="sup-sim-form" style={{ marginBottom: 8 }}>
            <label>出厂压力调节 ({simCfg.pressDeltaMpa >= 0 ? '+' : ''}{simCfg.pressDeltaMpa.toFixed(2)} MPa)
              <input type="range" min="-0.04" max="0.06" step="0.01" value={simCfg.pressDeltaMpa}
                onChange={e => { const c = { ...simCfg, pressDeltaMpa: Number(e.target.value) }; setSimCfg(c); runSim(c) }} />
            </label>
            <label>备用水源配比 ({simCfg.useBackupSource ? simCfg.backupRatioPct + '%' : '未启用'})
              <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
                <input type="checkbox" checked={simCfg.valleyCutPump} onChange={e => { const c = { ...simCfg, valleyCutPump: e.target.checked }; setSimCfg(c); runSim(c) }} /> 0–5时低谷减泵
                <input type="checkbox" checked={simCfg.useBackupSource} onChange={e => { const c = { ...simCfg, useBackupSource: e.target.checked }; setSimCfg(c); runSim(c) }} /> 备用切换
              </div>
            </label>
          </div>
          {simRes && <HudKv cols={4} items={[
            { k: '基准 / 模拟电耗', v: `${fmt(simRes.baseKwh, 0)} / ${fmt(simRes.simKwh, 0)}`, unit: 'kWh' },
            { k: '预计节电率', v: simRes.savePct, unit: '%', n: 2, color: simRes.savePct == null ? SUP_C.muted : simRes.savePct >= 0 ? SUP_C.ok : SUP_C.warn },
            { k: '模拟最不利压力', v: simRes.simMinPress, unit: 'MPa', n: 3, color: simRes.simMinPress == null ? SUP_C.muted : simRes.simMinPress >= PRESS_MIN ? SUP_C.ok : SUP_C.danger },
            { k: '安全校核', v: simRes.safeCheck == null ? '缺测 · 暂无评估' : simRes.safeCheck ? '通过' : '越限', color: simRes.safeCheck == null ? SUP_C.muted : simRes.safeCheck ? SUP_C.ok : SUP_C.danger },
          ]} />}
          <div style={{ flex: 1, minHeight: 140, marginTop: 6 }}>{simO ? <Chart option={simO} /> : <div className="hud-empty">暂无带来源的历史 · 未建立可信模型，暂无评估</div>}</div>
        </HudPanel>
        <HudPanel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} icon="chart" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px' }}>
          {plantO ? <Chart option={plantO} /> : loading(ov)}
        </HudPanel>
      </> : <>
        <HudPanel title={rawMode === 'daily' ? '需水预测误差评估 · 全域 24h 负荷' : '需水预测削峰填谷 · 清水池安全蓄水窗'}
          icon="activity" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px', display: 'flex', flexDirection: 'column', gap: 6 }}>
          <div style={{ flex: 1, minHeight: 0 }}>
            {rawMode === 'daily'
              ? <div className="sup-tb"><DataTable columns={evalCols} rows={(fcEval.records || []).slice(0, 12)} rowKey="id" /></div>
              : (d ? <DemandDispatch plant={cur} timestamps={tsF} /> : loading(ov))}
          </div>
          {dispatchPlanInfo && <div style={{
            flex: 'none', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: '4px 12px',
            padding: '6px 10px', borderRadius: 7, fontSize: 11.5, lineHeight: 1.45,
            border: dispatchPlanInfo.plan.violations ? '1px solid rgba(251,191,36,.48)' : '1px solid rgba(45,212,191,.42)',
            background: dispatchPlanInfo.plan.violations ? 'linear-gradient(90deg, rgba(113,80,15,.22), rgba(8,27,50,.72))' : 'linear-gradient(90deg, rgba(13,75,77,.32), rgba(8,27,50,.72))',
          }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <HudTag c={dispatchPlanInfo.plan.violations ? 'yellow' : 'green'}>
                {dispatchPlanInfo.plan.violations ? `安全窗越限 ${dispatchPlanInfo.plan.violations} 时点` : '安全液位窗全满足(1.8–5.4m)'}
              </HudTag>
              <span>本轮削峰量 <b className="num" style={{ color: SUP_C.aqua, fontSize: 13 }}>{fmt(dispatchPlanInfo.peakReduction, 1)} m³/h</b>
                <small style={{ color: '#94b2d0', marginLeft: 4 }}>（降幅 {fmt(dispatchPlanInfo.peakReductionPct, 1)}% · 峰需 {fmt(dispatchPlanInfo.peakDemand, 0)} → 优化 {fmt(dispatchPlanInfo.peakSupply, 0)}）</small>
              </span>
            </div>
            <div style={{ color: '#cbd5e1' }}>
              <b style={{ color: SUP_C.warn }}>峰谷平套利/节能提示：</b>
              <span>谷电(00–07时)预蓄 <b className="num" style={{ color: SUP_C.primary }}>{fmt(dispatchPlanInfo.valleyStoreM3, 0)} m³</b>，峰电(08–11/17–20时)放水削峰 <b className="num" style={{ color: SUP_C.ok }}>{fmt(dispatchPlanInfo.peakShaveM3, 0)} m³</b></span>
              {dispatchPlanInfo.ecoSavePct != null
                ? <span> · 峰谷错峰预计节电 <b className="num" style={{ color: SUP_C.ok }}>{fmt(dispatchPlanInfo.ecoSavePct, 1)}%</b>{dispatchPlanInfo.ecoSaveKwh != null ? `（约 ${fmt(dispatchPlanInfo.ecoSaveKwh, 0)} kWh/d）` : ''}</span>
                : <span> · 建议谷段满蓄、峰段降频错峰套利</span>}
            </div>
          </div>}
        </HudPanel>

        <HudPanel title="多厂联网调配与方案对比" icon="layers" ext={<SupRole perm={perm} />}>
          <div className="sup-warn-grid" style={{ marginBottom: 6 }}>
            <div className={'sup-warn-pill ' + (netBalance.surplusM3h == null ? 'muted' : netBalance.surplusM3h < 0 ? 'danger' : netBalance.surplusM3h < 500 ? 'warn' : 'ok')}>
              <span>多水厂联网供需余缺</span>
              <b>{netBalance.surplusM3h == null ? '--' : `${netBalance.surplusM3h >= 0 ? '余量 +' : '缺口 '}${fmt(netBalance.surplusM3h, 0)} m³/h`}</b>
            </div>
            <div className={'sup-warn-pill ' + (netBalance.lowTanks.length ? 'danger' : (netBalance.watchTanks.length || netBalance.highTanks.length) ? 'warn' : netBalance.measuredCount ? 'ok' : 'muted')}>
              <span>清水池安全库容预警</span>
              <b>{netBalance.lowTanks.length ? `低液位 ${netBalance.lowTanks.length} 座 (<30%)` : netBalance.watchTanks.length ? `偏低关注 ${netBalance.watchTanks.length} 座` : netBalance.highTanks.length ? `高液位 ${netBalance.highTanks.length} 座 (>85%)` : netBalance.measuredCount ? '全网 30%–85% 安全区间' : '待接入清水池液位'}</b>
            </div>
          </div>
          <div className="sup-plan-grid">
            {(ed?.plans || []).map((pl, idx) => {
              const saveColor = pl.savePct == null ? SUP_C.muted : pl.savePct <= 0 ? SUP_C.ok : SUP_C.warn
              return <div key={pl.key} className={'sup-plan' + (idx === 1 ? ' hi' : '')}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <b>{pl.name}</b><span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}><b className="num" style={{ color: saveColor }}>{fmt(pl.savePct, 1)}%</b><HudTag c={saveColor === SUP_C.ok ? 'green' : idx === 1 ? 'cyan' : 'gray'}>{pl.tag}</HudTag></span>
              </div>
              <div>高峰最不利压力：<b className="num" style={{ color: pl.peakMinPress == null ? SUP_C.muted : pl.peakMinPress < PRESS_MIN ? SUP_C.danger : SUP_C.ok }}>{fmt(pl.peakMinPress, 3)} MPa</b></div>
              <div>24h 总电耗：<b className="num">{fmt(pl.totalKwh, 0)} kWh</b>（{fmt(pl.kwhPerM3, 3)}/m³）</div>
              <div>较基准节电：<b className="num" style={{ color: saveColor }}>{fmt(pl.savePct, 1)}%</b></div>
              <div className="sup-mute">{pl.summary}</div>
            </div>
            })}
          </div>
          <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(4,minmax(0,1fr))', marginTop: 8 }}>
            {plants.slice(0, 4).map(p => {
              const tankPct = t29supfValue(p.readings?.tankPct)
              const tankWarn = tankPct == null ? null : tankPct < 30 ? ['red', '低液位'] : tankPct < 40 ? ['yellow', '偏低'] : tankPct > 85 ? ['orange', '高液位'] : null
              return <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
                <div className="t"><b title={p.name}>{p.name}</b>{tankWarn && <HudTag c={tankWarn[0]}>{tankWarn[1]}</HudTag>}</div>
                <HudBar v={p.peakRate} max={100} unit="%" n={0} c={loadCls(p.peakRate)} />
                <div className="d">泵 {t29supfReadingText(p.readings?.pumpsOn, 0, '台')} · 清水池 {t29supfReadingText(p.readings?.tankPct, 0, '%')}</div>
              </div>
            })}
          </div>
        </HudPanel>

        <HudPanel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} icon="chart" bodyStyle={{ padding: '6px 8px' }}
          ext={cur && <span className="sup-ext">预测高峰 {cur.peakAt} · {fmt(cur.peak, 0)} m³/h</span>}>
          {plantO ? <Chart option={plantO} /> : loading(ov)}
        </HudPanel>
      </>}

      {!hideSide && <div className="sup-col" style={{ gridRow: '1 / span 2', gridColumn: 3 }}>
        <HudPanel title="AI 调度研判(只读)" ai flex={1.2} ext={<span className="sup-ext">{d ? `${sugs.length} 条建议` : ''}</span>}>
          {simRes && rawMode === 'simulate' && <div className="sup-card on" style={{ marginBottom: 8 }}>
            <div className="t"><b>当前模拟推演结果</b><T29supfVerdict value={simRes.safeCheck} good="安全通过" bad="压力越限" /></div>
            <div className="d">{simRes.suggestedCmd}</div>
            <div className="d">节电 {fmt(simRes.savePct, 1)}% · {simRes.safeDetail}</div>
          </div>}
          {!d ? loading(ov, '研判中…') : !sugs.length ? <div className="hud-empty">缺少可信历史与预测模型，暂无调度建议</div>
            : sugs.map((s, i) => <SupAi key={i} ai={s} style={{ marginBottom: 8 }}
              extra={s.targets?.length ? <span className="sup-mute sup-ell" style={{ maxWidth: 220 }}>{s.targets.map(t => t.name).join('、')}</span> : null} />)}
        </HudPanel>
        <HudPanel title="调度指令（只读）" icon="dispatch" flex={1}
          ext={<SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['', '全部'], ['draft', '待审核'], ['issued', '已下发'], ['executing', '执行中'], ['done', '已完成']]} />}>
          {orders.error ? <div className="hud-empty">{orders.error}</div> : <>
            <HudAlertList items={orderItems} empty="暂无调度指令" act={a => supStatusTag(SUP_DISP_ST, a.status)} />
            {orders.data?.total > 6 && <Pager page={page} size={6} total={orders.data.total} onChange={setPage} />}
          </>}
        </HudPanel>
      </div>}
    </div>
  </div>
}
