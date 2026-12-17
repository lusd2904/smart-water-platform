import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 防汛调度驾驶舱：抢险队伍物资一张图 / 面雨量实况+预报 / 各单位预报雨量与风险对象 / 应急响应只读态势
import React, { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { CompactEmpty, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import F2FloodBoard from './F2Flood'
import './f2.css'
import {
  SupKpi, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supBar, supTs,
} from '../supply/common'
import { SupPanelMap3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD_PANEL } from '../supply/stage3d'
import { HYD_LV, hydRainColor, hydMarks, hydNowMark, hydNow, hydLoading } from './common'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'

const ACT = { launch: ['启动', SUP_C.orange], upgrade: ['升级', SUP_C.danger], downgrade: ['降级', SUP_C.ok], lift: ['解除', SUP_C.muted] }
const SITE = { 抢险队伍: ['hyd-team', SUP_C.primary], 物资仓库: ['hyd-store', SUP_C.warn], 移动泵车: ['hyd-pump', SUP_C.ai] }
const REL = { self: '本级', upper: '上级', lower: '下级' }
const FC_C = 'rgba(167,139,250,.82)'
const lvName = l => HYD_LV[l]?.[0] || '--'
const lvColor = l => HYD_LV[l]?.[1] || SUP_C.ok
const SluiceGate3D = lazy(() => import('./gate3d/SluiceGate3D'))

const isOverReservoir = r => Boolean(
  r && (r.state === '超设计' || r.state === '超汛限' || r.state === '临近汛限' || (r.gap != null && Number(r.gap) > 0))
)
const isWarnGate = g => Boolean(
  g && (
    g.status === 'fault' || g.state === '故障' || g.state === '检修'
    || (g.target != null && g.upLevel != null && Number(g.upLevel) > Number(g.target))
    || Math.abs(Number(g.diffPct) || 0) >= 2
  )
)

function FloodMapStage({ sites, d, on, setOn, focusId, focusLng, focusLat }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const appliedFocus = React.useRef('')
  useEffect(() => {
    if (!ready || !map || (!focusId && (focusLng == null || focusLat == null))) return
    const key = [focusId, focusLng, focusLat].join(':')
    if (appliedFocus.current === key) return
    const target = focusId && sites.find(site => String(site.id) === focusId || String(site.stationId) === focusId)
    const point = target ? [target.lng, target.lat] : focusLng != null && focusLat != null ? [focusLng, focusLat] : null
    if (point?.[0] != null && point?.[1] != null) { m.flyTo(point, 13); appliedFocus.current = key }
  }, [ready, map, sites, focusId, focusLng, focusLat, m])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map, ml])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = sites.filter(s => s.lat && s.lng).map(s => ({ id: s.id || s.name, name: s.name, lng: s.lng, lat: s.lat, kind: s.kind === '移动泵车' ? 'pump' : s.kind === '抢险队伍' ? 'beacon' : 'pump', state: s.state || '' }))
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-fl-3d', { items })
    return () => layer.remove()
  }, [ready, map, ml, sites])
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'fl-site', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.2, opacity: 1 })
    const off = bindInteraction(map, ml, ['fl-site'], { tip: f => { const p = f.properties || {}; return '<b>' + escapeHtml(p.name) + '</b>(' + escapeHtml(p.kind) + ')<br/>' + escapeHtml(p.qtyLabel) + ' ' + escapeHtml(fmt(+p.qty, 0)) + ' ' + escapeHtml(p.unit) } })
    return () => off()
  }, [ready, map, ml])
  useEffect(() => {
    if (!ready || !map) return
    const ok = sites.filter(s => on[s.kind] && s.lat && s.lng)
    setData(map, 'fl-site', fc(ok.map(s => pointFeature(s.lng, s.lat, { name: s.name, kind: s.kind, qty: s.qty, unit: s.unit, qtyLabel: s.kind === '抢险队伍' ? '人数' : s.kind === '移动泵车' ? '排水能力' : '储备', color: SITE[s.kind]?.[1] || SUP_C.primary, r: s.kind === '物资仓库' ? 6 : 5.5 }))))
  }, [ready, map, d, on, sites])
  useSupFit3D(m, sites.map(s => [s.lng, s.lat]), d && sites.length && 'ok', { pad: SUP_FIT_PAD_PANEL })
  return <SupPanelMap3D m={m}><div className="sup-ovl tl"><div className="row">{Object.entries(SITE).map(([n, [, c]]) => <label key={n}><input type="checkbox" checked={on[n]} onChange={e => setOn(x => ({ ...x, [n]: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: c }} />{n}</span></label>)}</div></div>
    {d?.resources?.length > 0 && <div className="sup-ovl bl"><div className="row">{d.resources.map(x => <span key={x.kind + x.unit} className="sup-lg"><i style={{ background: SITE[x.kind]?.[1] || SUP_C.primary }} />{x.kind} {x.sites} 处 · <b className="num" style={{ color: SUP_C.aqua }}>{fmt(x.qty, 0)}</b> {x.unit}</span>)}</div></div>}
  </SupPanelMap3D>
}

function y10Time(value) {
  if (!value) return '--'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? String(value) : date.toLocaleString('zh-CN', { hour12: false })
}

function Y10Provenance({ meta, asOf }) {
  const source = meta?.source || 'none'
  const label = source === 'iot' ? '物联实测' : source === 'mixed' ? '含演示数据' : source === 'demo' ? '演示数据' : '暂无来源'
  const time = meta?.collectedAt ? '采集 ' + y10Time(meta.collectedAt) : source === 'demo' || source === 'mixed' ? '演算 ' + y10Time(asOf) : '暂无采集时间'
  return <span className={'y10-source ' + (source === 'iot' ? 'real' : source === 'none' ? 'missing' : 'demo')} title={time}>{label} · {time}</span>
}

const Y10_RISK = {
  backed: ['已顶托', 'danger'], near: ['临近顶托', 'warn'], river_warning: ['河道超警戒', 'warn'],
  normal: ['余量充足', 'ok'], unknown: ['未关联/无阈值', 'muted'],
}

function HydroJointBoard() {
  const [data, setData] = useState(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    hydApi.jointFlood().then(value => { if (active) setData(value) })
      .catch(e => { if (active) setError(e.message || '联排态势加载失败') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [])

  const summary = data?.summary || {}
  const number = value => value == null ? '--' : Number(value).toFixed(2)
  const points = data?.points || []
  const riskCounts = useMemo(() => {
    const counts = { backed: 0, near: 0, river_warning: 0, normal: 0, unknown: 0 }
    for (const pt of points) {
      const key = counts[pt.backpressure] != null ? pt.backpressure : 'unknown'
      counts[key] += 1
    }
    return counts
  }, [points])

  return <div className="f2-board y10-board">
    <HudPanel title="外江、排涝泵站与易涝点" icon="alert" flex={1} bodyStyle={{ overflow: 'auto', padding: '8px 10px' }}
      ext={<span className="sup-ext">已顶托或余量≤{number(data?.nearMarginM)}m 高亮</span>}>
      {loading ? <div className="hud-empty">联排态势加载中…</div> : error ? <div className="hud-empty">{error}</div> : !points.length ? <div className="hud-empty">当前权限范围内暂无易涝点联排数据</div> : <>
        <div className="y10-meta-line num">
          <span>计算时刻 {y10Time(data.asOf)}</span>
          <span>已关联 {summary.linked || 0} · 未关联 {summary.unlinked || 0}</span>
          <span>已顶托 {summary.backed || 0} · 临近 {summary.near || 0} · 中/重度积水 {summary.flooded || 0}</span>
        </div>
        <div className="y10-list">
          {points.map(point => {
            const risk = Y10_RISK[point.backpressure] || Y10_RISK.unknown
            const warning = point.warningLevelM == null ? '--' : number(point.warningLevelM) + ' m'
            const stop = point.stopDrainLevelM == null ? '--' : number(point.stopDrainLevelM) + ' m'
            const depth = point.depthCm == null ? '--' : number(point.depthCm) + ' cm'
            return <article key={point.id} className={'y10-point ' + (point.backpressure === 'backed' ? 'backed' : point.backpressure === 'near' ? 'near' : '')}>
              <div className="y10-point-head">
                <div><b>{point.name}</b><span>{point.plant || '厂站未登记'} · {point.river || '未关联外江'}</span></div>
                <span className={'y10-risk ' + risk[1]}>{risk[0]}</span>
                <Y10Provenance meta={point.sources?.backpressure} asOf={data.asOf} />
              </div>
              <div className="y10-values">
                <div><span>外江水位 / 警戒</span><b>{number(point.outerLevelM)} / {warning}</b><Y10Provenance meta={point.sources?.outerLevelM} asOf={data.asOf} />{point.warningLevelM != null && <Y10Provenance meta={point.sources?.warningLevelM} asOf={data.asOf} />}</div>
                <div><span>易涝积水 · {point.depthRiskLabel || '未分级'}</span><b>{depth}</b><Y10Provenance meta={point.sources?.depthCm} asOf={data.asOf} /></div>
                <div><span>泵站停排水位 / 余量</span><b>{stop} / {point.marginM == null ? '--' : number(point.marginM) + ' m'}</b><Y10Provenance meta={point.sources?.stopDrainLevelM} asOf={data.asOf} /></div>
              </div>
              <div className="y10-pump-line">
                <span>关联泵站：{point.pump?.name || point.stationName || '未关联'}</span>
                <b>{point.pump?.state || '状态未登记'}</b>
                <Y10Provenance meta={point.sources?.pumpStatus} asOf={data.asOf} />
              </div>
            </article>
          })}
        </div>
      </>}
    </HudPanel>

    <HudPanel title="水利—城市联排态势汇总（只读）" ai icon="chart" flex={1} bodyStyle={{ overflow: 'auto', padding: '10px' }}>
      <div className="y10-preview-intro">基于外江水位、警戒水位、停排水位与泵站状态实时只读汇总联排顶托风险，不触发调度写操作。</div>
      {loading ? <div className="hud-empty">联排汇总加载中…</div> : error ? <div className="hud-empty">{error}</div> : <div className="y10-preview">
        <div className="y10-preview-head"><b>联排风险分级统计</b><Y10Provenance meta={{ source: data?.source, quality: data?.quality, collectedAt: data?.asOf }} asOf={data?.asOf} /></div>
        <div className="y10-summary num">
          <span>监测点位 <b>{points.length}</b></span>
          <span>已顶托 <b className="danger-text">{riskCounts.backed}</b></span>
          <span>临近/超警戒 <b className="warn-text">{riskCounts.near + riskCounts.river_warning}</b></span>
        </div>
        {!points.length ? <div className="hud-empty">暂无联排点位数据</div> : points.map(row => {
          const risk = Y10_RISK[row.backpressure] || Y10_RISK.unknown
          return <div className="y10-preview-row" key={row.id}>
            <div><b>{row.name}</b><span>{row.river || '未关联外江'} · {risk[0]}</span></div>
            <span className="num">外江 {number(row.outerLevelM)} m · 余量 {row.marginM == null ? '--' : number(row.marginM) + ' m'}</span>
            <small className="num">泵站：{row.pump?.name || row.stationName || '未关联'}（{row.pump?.state || '状态未登记'}）</small>
          </div>
        })}
        {data?.note && <div className="y10-preview-note">{data.note}</div>}
      </div>}
    </HudPanel>
  </div>
}

export default function Flood() {
  const focus = useChainFocus()
  const [tab, setTab] = useState('dispatch')
  const ov = useApi(() => hydApi.flood(), [])
  const resOv = useApi(() => hydApi.reservoir(), [])
  const gatesQ = useApi(() => hydF1Api.gates(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const v = d?.view || {}
  const sg = d?.suggest
  const sites = d?.sites || []
  const [on, setOn] = useState({ 抢险队伍: true, 物资仓库: true, 移动泵车: true })
  const [dispatchStage, setDispatchStage] = useState('map')
  const [selectedGate, setSelectedGate] = useState(null)
  const [riskFilter, setRiskFilter] = useState('all')
  const [midOpen, setMidOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const sideFull = !midOpen && !rightOpen
  const toggleSideFull = () => {
    const next = !(midOpen && rightOpen)
    setMidOpen(next)
    setRightOpen(next)
  }

  const trend = d?.trend || []
  const hasTrendData = trend.some(r => r.rain != null)
  const trendO = useMemo(() => {
    if (!d || !hasTrendData) return null
    const obsData = trend.filter(r => !r.fc && r.rain != null).map(r => [r.ts, r.rain])
    const fcData = trend.filter(r => r.fc && r.rain != null).map(r => [r.ts, r.rain])
    const nowTs = hydNow(trend)
    const minTs = trend[0]?.ts
    const maxTs = trend[trend.length - 1]?.ts
    const series = []
    if (obsData.length) {
      series.push(supBar('24h 实况', obsData, SUP_C.primary, {
        barMaxWidth: 9,
        barGap: '-100%',
        markLine: hydMarks([hydNowMark(nowTs)]),
      }))
    }
    if (fcData.length) {
      series.push(supBar('24h 预报', fcData, FC_C, {
        barMaxWidth: 9,
        barGap: '-100%',
        ...(obsData.length ? {} : { markLine: hydMarks([hydNowMark(nowTs)]) }),
      }))
    }
    return {
      animation: false,
      grid: { left: 10, right: 14, top: 30, bottom: 6, containLabel: true },
      legend: SUP_LEGEND,
      tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : `${fmt(v, 1)} mm/h` },
      xAxis: { ...supTimeAxis('{dd}日{HH}时'), ...(minTs != null && maxTs != null ? { min: minTs, max: maxTs } : {}) },
      yAxis: supValAxis('mm/h', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
      series,
    }
  }, [d, hasTrendData, trend])

  const units = d?.byUnit || []
  const hasUnitData = units.some(x => x.f24 != null || (x.risk != null && x.risk > 0))
  const unitO = useMemo(() => (d && hasUnitData) ? {
    animation: false,
    grid: { left: 10, right: 10, top: 30, bottom: 6, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 22 : 0, width: 72, overflow: 'truncate' }),
    yAxis: [
      supValAxis('mm', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
      supValAxis('处', { position: 'right', splitLine: { show: false }, scale: false, min: 0, minInterval: 1, splitNumber: 3, nameGap: 8 }),
    ],
    series: [
      supBar('预报 24h 均值', units.map(x => x.f24 ?? null), SUP_C.ai, { barMaxWidth: 12 }),
      supBar('风险对象', units.map(x => x.risk || 0), SUP_C.orange, { barMaxWidth: 12, yAxisIndex: 1 }),
    ],
  } : null, [d, hasUnitData, units])

  const hotItems = useMemo(() => d && (d.hot || []).map((x, i) => ({
    id: 'hot-' + i, lv: x.text === '超保证' ? 1 : 2,
    tag: <HudTag c={x.kind === '水库' ? 'blue' : 'orange'}>{x.kind}</HudTag>,
    title: `${x.name} · 水位 ${fmt(x.v, 2)}/${fmt(x.ref, 2)}m`,
    time: `+${fmt(x.gap, 2)} m`, text: x.text,
  })), [d])
  const reservoirs = resOv.data?.reservoirs || []
  const gates = gatesQ.data?.gates || []
  const overResItems = useMemo(() => {
    const matched = reservoirs.filter(isOverReservoir).map(r => ({
      id: 'res-' + r.id,
      lv: r.state === '超设计' ? 1 : r.state === '超汛限' ? 2 : 3,
      tag: <HudTag c="blue">超限水库</HudTag>,
      title: `${r.name} · 水位 ${r.level != null ? fmt(r.level, 2) : '--'}/${r.floodLimit != null ? fmt(r.floodLimit, 2) : '--'}m`,
      time: r.gap != null ? `${r.gap > 0 ? '+' : ''}${fmt(r.gap, 2)} m` : '--',
      text: r.state || '超汛限',
    }))
    if (matched.length) return matched
    return (hotItems || []).filter(x => x.text === '超汛限')
  }, [reservoirs, hotItems])
  const warnGateItems = useMemo(() => gates.filter(isWarnGate).map(g => {
    const overTarget = g.target != null && g.upLevel != null && Number(g.upLevel) > Number(g.target)
    const statusText = g.state === '故障' ? '故障' : g.state === '检修' ? '检修' : overTarget ? '超目标水位' : '开度偏差'
    return {
      id: 'gate-' + g.id,
      gateObj: g,
      lv: g.state === '故障' ? 1 : 2,
      tag: <HudTag c={g.state === '故障' ? 'red' : 'orange'}>预警闸站</HudTag>,
      title: `${g.name} · 开度 ${g.actualPct != null ? fmt(g.actualPct, 1) : '--'}% / 指令 ${g.cmdPct != null ? fmt(g.cmdPct, 1) : '--'}%`,
      time: g.flow != null ? `${fmt(g.flow, 1)} m³/s` : '--',
      text: statusText,
      onClick: () => { setSelectedGate(g); setDispatchStage('gate3d') },
    }
  }), [gates])
  const filteredRiskItems = useMemo(() => {
    if (!d && !resOv.data && !gatesQ.data) return null
    if (riskFilter === 'reservoir') return overResItems
    if (riskFilter === 'gate') return warnGateItems
    if (riskFilter === 'alert') return [...overResItems, ...warnGateItems]
    return hotItems || []
  }, [d, resOv.data, gatesQ.data, riskFilter, overResItems, warnGateItems, hotItems])
  const responses = d?.responses || []
  const logs = d?.logs || []
  const upCnt = (k.overLimit || 0) + (k.overWarn || 0) + (k.overGuard || 0)
  const upLv = upUp => upUp ? 'danger' : upCnt ? 'warn' : undefined

  const gridCols = midOpen && rightOpen
    ? 'minmax(0,1.15fr) minmax(0,1fr) 404px'
    : midOpen
      ? 'minmax(0,1.25fr) minmax(0,1fr)'
      : rightOpen
        ? 'minmax(0,1.4fr) 404px'
        : 'minmax(0,1fr)'

  return <div className="sup-ce hyd-flood-scope">
    <ChainBreadcrumb upstreamTo="/hydro/reservoir" downstreamTo="/drainage/network" upstreamLabel="水库水源" downstreamLabel="排水管网" style={{ margin: '2px 18px 4px' }} />
    <HudKpis>
      <SupKpi k="当前应急响应" icon="shield" v={d ? (k.curLv ? lvName(k.curLv) : '无') : null} c={d ? lvColor(k.curLv) : undefined}
        sub={d ? `下级生效 ${k.lower ?? 0} 个` : ''} glow={k.curLv ? (k.curLv <= 2 ? 'danger' : 'warn') : undefined} />
      <SupKpi k="预报 24h 最大" icon="cloudRain" v={k.f24Max != null ? fmt(k.f24Max, 1) : null} unit="mm" c={k.f24Max != null ? hydRainColor(k.f24Max) : undefined}
        sub={`均值 ${k.f24Avg != null ? fmt(k.f24Avg, 1) : '--'} mm`} />
      <SupKpi k="实况 24h 最大" icon="drop" v={k.h24Max != null ? fmt(k.h24Max, 1) : null} unit="mm" c={k.h24Max != null ? hydRainColor(k.h24Max) : undefined}
        sub={k.h12Max != null ? `12h 最大 ${fmt(k.h12Max, 1)} mm` : undefined} />
      <HudKpi kind="dual" k="超限对象" icon="alert" n={0} glow={upLv(k.overGuard)} sv={[
        { k: '水库超汛限', v: k.overLimit, unit: '座', color: k.overLimit ? SUP_C.orange : SUP_C.ok },
        { k: '堤防超警戒', v: k.overWarn, unit: '段', color: k.overWarn ? SUP_C.orange : SUP_C.ok },
        { k: '堤防超保证', v: k.overGuard, unit: '段', color: k.overGuard ? SUP_C.danger : SUP_C.ok },
      ]} />
      <SupKpi k="闸站泵站运行" icon="pump" v={k.pumpOn} unit={`/${k.gates ?? '--'} 座`} c={SUP_C.aqua} sub={`抽排 ${k.pumpFlow != null ? fmt(k.pumpFlow, 1) : '--'} m³/s`} />
    </HudKpis>

    <div className="f2-tabs hyd-flood-tabs-bar" role="tablist">
      {[['dispatch', '调度'], ['loop', '四预'], ['profile', '演进剖面'], ['eco', '生态流量'], ['model', '模型说明'], ['joint', '外江顶托与城市联排'], ['p5b', '灌区与调拨']].map(([k, name]) =>
        <button key={k} type="button" role="tab" aria-selected={tab === k} className={'hud-btn sm' + (tab === k ? ' on' : '')} onClick={() => setTab(k)}>{name}</button>)}
      <div className="hyd-flood-tabs-ops">
        {tab === 'dispatch' && <>
          <button type="button" className={'hyd-hud-collapse-btn' + (!midOpen ? ' on' : '')} onClick={() => setMidOpen(v => !v)}>{midOpen ? '收起中栏' : '展开中栏'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!rightOpen ? ' on' : '')} onClick={() => setRightOpen(v => !v)}>{rightOpen ? '收起指挥栏' : '展开指挥栏'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (sideFull ? ' on' : '')} onClick={toggleSideFull}>{sideFull ? '恢复三栏面板' : '收起两侧 · 全屏三维'}</button>
        </>}
      </div>
    </div>

    <div className="sup-grid" style={{ gridTemplateColumns: gridCols, display: tab === 'dispatch' ? undefined : 'none' }}>
      <HudPanel title="抢险队伍物资一张图" icon="map" noPad bodyStyle={{ overflow: 'hidden' }}
        ext={<button type="button" className={'hyd-hud-collapse-btn' + (sideFull ? ' on' : '')} onClick={toggleSideFull}>{sideFull ? '恢复三栏' : '全屏实景'}</button>}>
        <div className="hyd-dispatch-stage-tabs" role="tablist" aria-label="防汛主画布视图">
          <button type="button" role="tab" aria-selected={dispatchStage === 'map'} className={dispatchStage === 'map' ? 'active' : ''} onClick={() => setDispatchStage('map')}>防汛态势地图</button>
          <button type="button" role="tab" aria-selected={dispatchStage === 'gate3d'} className={dispatchStage === 'gate3d' ? 'active' : ''} onClick={() => setDispatchStage('gate3d')}>水闸生态泄流 3D</button>
        </div>
        {dispatchStage === 'map' ? <FloodMapStage sites={sites} d={d} on={on} setOn={setOn} focusId={focus.stationId || focus.entityId} focusLng={focus.lng} focusLat={focus.lat} /> : <Suspense fallback={<div className="hud-empty">水闸三维场景加载中…</div>}><SluiceGate3D gate={selectedGate} gates={gates} onSelectGate={setSelectedGate} onClose={() => setDispatchStage('map')} /></Suspense>}
      </HudPanel>

      {midOpen && <div className="sup-col">
        <HudPanel title="面雨量 · 24h 实况与 24h 预报" icon="cloudRain" flex={hasTrendData ? 1.05 : 'none'} bodyStyle={{ padding: hasTrendData ? '6px 8px' : '8px 10px' }} ext={<span className="sup-ext">蓝实况 · 紫预报</span>}>
          {!d ? hydLoading(ov) : trendO ? <Chart option={trendO} /> : <CompactEmpty title="当前晴天 / 暂无实时面雨量过程" hint="测站实测或气象预报报文接入后自动绘制过程线" />}
        </HudPanel>
        <HudPanel title={`各${d?.groupBy || '单位'}预报雨量与风险对象`} icon="chart" flex={hasUnitData ? 1.05 : 'none'} bodyStyle={{ padding: hasUnitData ? '6px 8px' : '8px 10px' }}>
          {!d ? hydLoading(ov) : unitO ? <Chart option={unitO} /> : <CompactEmpty title="当前暂无预报雨量与超限风险对象" hint="出现强降雨预报或超汛限/超警戒对象时自动对比" />}
        </HudPanel>
        <HudPanel title="过程记录" icon="clock" flex={0.85}>
          {!d ? hydLoading(ov) : !logs.length ? <div className="hud-empty">暂无记录</div>
            : logs.map(l => <div key={l.id} className="hyd-log"><em>{supTs(l.at)}</em>
              <div className="num" title={`${l.org} ${l.reason}`}><b style={{ color: ACT[l.action]?.[1] }}>{ACT[l.action]?.[0] || l.action}</b>
                {l.org} {l.action === 'launch' ? lvName(l.toLv) : l.action === 'lift' ? lvName(l.fromLv) : `由 ${lvName(l.fromLv)} 调整为 ${lvName(l.toLv)}`} · {l.by} · {l.reason}</div></div>)}
        </HudPanel>
      </div>}

      {rightOpen && <div className="sup-col">
        <HudPanel title="防汛指挥 · 应急响应（只读）" ai flex={1.55} ext={<SupRole perm={perm} />}>
          {!d ? hydLoading(ov, '研判中…') : <>
            <div className="hyd-cur">
              <div className="lv" style={{ color: lvColor(k.curLv) }}><span>{k.curLv ? lvName(k.curLv) : '无'}</span></div>
              <div className="tx"><b>{k.curName}</b>
                <span>{v.org} · 本级及上级生效响应取最高级 · 下级生效 {k.lower} 个</span>
                <span className="hyd-rel">研判建议{sg?.level ? lvName(sg.level) : '不启动'}（{k.curLv ? `当前响应${lvName(k.curLv)}` : '未启动响应'}）</span></div>
            </div>
            <div className="hyd-sug">{(sg?.reasons || []).map((x, i) => <div key={i} title={x}>{x}</div>)}
              {sg?.action && <div className="a" title={sg.action}>{sg.action}</div>}</div>

            <div className="sup-mute" style={{ margin: '10px 0 6px' }}>应急响应 · 本级 / 上级 / 下级</div>
            {!responses.length && <div className="hud-empty">暂无应急响应记录</div>}
            {responses.map(r => {
              const act = r.status === 'active'
              return <div key={r.id} className={'hyd-resp' + (act ? ' active' : '')}>
                <div className="t"><HudTag c={HYD_LV[r.level]?.[2] || 'blue'}>{r.levelName}</HudTag><b title={r.orgName}>{r.orgName}</b><HudTag c="gray">{REL[r.rel]}</HudTag>
                  <span className={'st' + (act ? ' active' : '')}>{act ? '生效中' : '已解除'}</span></div>
                <div className="d" title={r.code}>{r.code} · {r.launcher} {supTs(r.createdAt)} 启动{r.liftedAt ? ` · ${r.liftedBy} ${supTs(r.liftedAt)} 解除` : ''}</div>
                {r.reason && <div className="d" title={r.reason}>{r.reason}</div>}
              </div>
            })}
          </>}
        </HudPanel>
        <HudPanel title="风险对象（只读）" icon="alert" flex={1} ext={<span className="sup-ext">超汛限 / 超警戒 · 闸站预警</span>}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 5, marginBottom: 6, flexWrap: 'wrap' }}>
            {[
              ['all', `全部 (${hotItems?.length ?? 0})`],
              ['alert', `超限水库/预警闸站 (${overResItems.length + warnGateItems.length})`],
              ['reservoir', `超限水库 (${overResItems.length})`],
              ['gate', `预警闸站 (${warnGateItems.length})`],
            ].map(([kFilter, label]) => (
              <button key={kFilter} type="button"
                className={'hyd-hud-collapse-btn num' + (riskFilter === kFilter ? ' on' : '')}
                aria-pressed={riskFilter === kFilter}
                onClick={() => setRiskFilter(kFilter)}
                style={{ height: 24, padding: '0 8px', fontSize: 11 }}>
                {label}
              </button>
            ))}
          </div>
          {ov.error ? <div className="hud-empty">{ov.error}</div>
            : <HudAlertList items={filteredRiskItems} empty={riskFilter === 'gate' ? '当前无故障或超标预警闸站' : riskFilter === 'reservoir' ? '当前无超汛限/临近汛限水库' : '当前无超汛限、超警戒对象'} act={a => <HudTag c={a.text === '超保证' || a.text === '故障' ? 'red' : 'orange'}>{a.text}</HudTag>} />}
        </HudPanel>
      </div>}
    </div>
    {tab === 'p5b' && <P5BPanel domain="hydro" topic="flood" title="灌区与调拨 · 泥沙与航运" inline />}
    {tab === 'joint' && <HydroJointBoard />}
    {tab !== 'dispatch' && tab !== 'p5b' && tab !== 'joint' && <F2FloodBoard tab={tab} curLv={k.curLv || 0} />}
  </div>
}
