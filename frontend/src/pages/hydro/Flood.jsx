import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 防汛调度驾驶舱：抢险队伍物资一张图 / 面雨量实况+预报 / 各单位预报雨量与风险对象 / 应急响应与联合预演
import React, { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Chart, Drawer, fmt } from '../../components/ui'
import { CaliberPopover, CompactEmpty, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink, Icon } from '../../components/hud'
import { useStormSim } from '../../components/twin3d/stormSim'
import StormSimBar from '../../components/twin3d/StormSimBar'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { hydF2 } from './api_f2'
import F2FloodBoard from './F2Flood'
import './f2.css'
import {
  SupKpi, SupRole, usePerm, useSupToast, SUP_C, SUP_LEGEND,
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
// 涉及Ⅱ级及以上（level ≤ 2）须集团级（floodHigh），与后端 hydFloodLaunch / hydFloodUpdate 规则一致
const high = (...lvs) => lvs.some(l => l <= 2)
const SluiceGate3D = lazy(() => import('./gate3d/SluiceGate3D'))

const csvVal = (v, digits) => {
  if (v == null || v === '') return '--'
  if (digits != null) {
    const num = Number(v)
    return Number.isFinite(num) ? num.toFixed(digits) : '--'
  }
  return String(v)
}
const csvTime = v => {
  if (v == null || v === '') return '--'
  const dt = new Date(v)
  return Number.isNaN(dt.getTime()) ? String(v) : dt.toLocaleString('zh-CN', { hour12: false })
}
function downloadFloodCsv(filename, headers, rows) {
  const esc = v => {
    const s = v == null || v === '' ? '--' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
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

function stormDispatchReadout(hydraulics) {
  const rainIntensity = hydraulics?.rainIntensity ?? 0
  const inflowMult = hydraulics?.hydro?.reservoirInflowMult ?? 1
  const gateOpenPct = rainIntensity > 0 ? Math.round((hydraulics?.hydro?.gateOpenSuggest ?? 0.05) * 100) : 0
  const riverBackwaterM = hydraulics?.flood?.riverBackwaterM ?? 0
  const seepageLiftM = Number((rainIntensity * 1.4 + riverBackwaterM * 0.45).toFixed(2))
  const channelRisk = rainIntensity >= 0.72 || riverBackwaterM >= 1.5
    ? { label: '漫溢高危', tone: 'red' }
    : rainIntensity >= 0.45 || riverBackwaterM >= 0.75
      ? { label: '超警演进', tone: 'orange' }
      : rainIntensity >= 0.15 || riverBackwaterM >= 0.2
        ? { label: '水位抬升', tone: 'amber' }
        : { label: '平稳可控', tone: 'green' }
  return { inflowMult, gateOpenPct, riverBackwaterM, seepageLiftM, channelRisk }
}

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
  const [preview, setPreview] = useState(null)
  const [previewError, setPreviewError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let active = true
    hydApi.jointFlood().then(value => { if (active) setData(value) })
      .catch(e => { if (active) setError(e.message || '联排态势加载失败') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [])

  const runPreview = () => {
    setBusy(true)
    setPreviewError('')
    hydApi.jointFloodRehearsal().then(setPreview)
      .catch(e => setPreviewError(e.message || '联合预演失败'))
      .finally(() => setBusy(false))
  }
  const summary = data?.summary || {}
  const number = value => value == null ? '--' : Number(value).toFixed(2)

  return <div className="f2-board y10-board">
    <HudPanel title="外江、排涝泵站与易涝点" icon="alert" flex={1} bodyStyle={{ overflow: 'auto', padding: '8px 10px' }}
      ext={<span className="sup-ext">已顶托或余量≤{number(data?.nearMarginM)}m 高亮</span>}>
      {loading ? <div className="hud-empty">联排态势加载中…</div> : error ? <div className="hud-empty">{error}</div> : !data?.points?.length ? <div className="hud-empty">当前权限范围内暂无易涝点联排数据</div> : <>
        <div className="y10-meta-line num">
          <span>计算时刻 {y10Time(data.asOf)}</span>
          <span>已关联 {summary.linked || 0} · 未关联 {summary.unlinked || 0}</span>
          <span>已顶托 {summary.backed || 0} · 临近 {summary.near || 0} · 中/重度积水 {summary.flooded || 0}</span>
        </div>
        <div className="y10-list">
          {data.points.map(point => {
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

    <HudPanel title="水利—城市联排预演" ai icon="chart" flex={1} bodyStyle={{ overflow: 'auto', padding: '10px' }}>
      <div className="y10-preview-intro">按未来 6 小时外江水位、警戒与停排阈值，结合当前积水分级和泵站状态生成只读预演结果。</div>
      <button type="button" className="hud-btn danger sm" disabled={busy || loading || !!error} onClick={runPreview}>{busy ? '预演计算中…' : '一键发起联合预演'}</button>
      {previewError && <div className="y10-error">{previewError}</div>}
      {preview && <div className="y10-preview">
        <div className="y10-preview-head"><b>预演结果</b><Y10Provenance meta={{ source: preview.source, quality: preview.quality }} asOf={preview.asOf} /></div>
        <div className="y10-summary num">
          <span>预演点位 <b>{preview.summary?.points || 0}</b></span>
          <span>预计顶托 <b className="danger-text">{preview.summary?.backed || 0}</b></span>
          <span>临近/超警戒 <b className="warn-text">{(preview.summary?.near || 0) + (preview.summary?.riverWarning || 0)}</b></span>
        </div>
        {!preview.points?.length ? <div className="hud-empty">暂无具备外江预报与停排阈值的点位</div> : preview.points.map(row => {
          const risk = Y10_RISK[row.risk] || Y10_RISK.unknown
          return <div className="y10-preview-row" key={row.id}>
            <div><b>{row.name}</b><span>{row.river || '未关联外江'} · {risk[0]}</span></div>
            <span className="num">最高 {number(row.maxForecastLevelM)} m · 余量 {row.marginM == null ? '--' : number(row.marginM) + ' m'}</span>
            <small className="num">{row.firstRiskAt ? '首次风险 ' + y10Time(row.firstRiskAt) : '未来 6 小时未触发顶托/警戒阈值'}</small>
          </div>
        })}
        <div className="y10-preview-note">{preview.note}</div>
      </div>}
    </HudPanel>
  </div>
}

export default function Flood() {
  const focus = useChainFocus()
  const [ver, setVer] = useState(0)
  const [tab, setTab] = useState('dispatch')
  const ov = useApi(() => hydApi.flood(), [ver])
  const resOv = useApi(() => hydApi.reservoir(), [ver])
  const gatesQ = useApi(() => hydF1Api.gates(), [ver])
  const rehQ = useApi(() => hydF2.rehearsal(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const v = d?.view || {}
  const sg = d?.suggest
  const sites = d?.sites || []
  const [toast, say] = useSupToast()
  const [busy, setBusy] = useState(false)
  const [lvSel, setLvSel] = useState(null)
  const [reason, setReason] = useState('')
  const [op, setOp] = useState(null) // { row, action, level, reason }
  const [on, setOn] = useState({ 抢险队伍: true, 物资仓库: true, 移动泵车: true })
  const [dispatchStage, setDispatchStage] = useState('map')
  const [selectedGate, setSelectedGate] = useState(null)
  const [riskFilter, setRiskFilter] = useState('all')
  const [midOpen, setMidOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const storm = useStormSim()
  const stormActive = Number(storm.state?.rainMmH) > 0 || Boolean(storm.state?.playing)
  const stormInfo = useMemo(() => stormDispatchReadout(storm.hydraulics), [storm.hydraulics])
  const sideFull = !midOpen && !rightOpen
  const toggleSideFull = () => {
    const next = !(midOpen && rightOpen)
    setMidOpen(next)
    setRightOpen(next)
  }

  const defLv = sg?.level > 0 ? (high(sg.level) && !v.canHigh ? 3 : sg.level) : 4
  const launchLv = lvSel ?? defLv

  const done = (msg) => { say(msg); setVer(x => x + 1) }
  const doLaunch = () => {
    setBusy(true)
    hydApi.floodLaunch({ level: Number(launchLv), reason: reason.trim() })
      .then(o => { setReason(''); setLvSel(null); done(`已启动 ${o.orgName} ${lvName(o.level)}应急响应（${o.code}）`) })
      .catch(e => say('启动失败：' + e.message, true)).finally(() => setBusy(false))
  }
  const doOp = () => {
    const { row, action, level } = op
    setBusy(true)
    hydApi.floodUpdate(row.id, { action, level: Number(level), reason: op.reason.trim() })
      .then(o => { setOp(null); done(action === 'lift' ? `已解除 ${o.orgName} ${lvName(o.level)}应急响应` : `${o.orgName} 应急响应由 ${lvName(row.level)} 调整为 ${lvName(o.level)}`) })
      .catch(e => say('操作失败：' + e.message, true)).finally(() => setBusy(false))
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

  const launchHint = v.selfActive ? '本级已有生效的应急响应，可在下方调整级别或解除'
    : v.type === 'plant' ? '应急响应须在区域或集团视角启动'
      : (v.launchBlockReason || '当前角色只读：启动应急响应须区域级及以上')

  const respOps = r => {
    if (r.status !== 'active') return null
    if (!r.canAdjust) return <div className="ops"><span className="sup-mute">{r.rel === 'upper' ? '上级启动，本级执行' : '无调整权限（启动人级别更高或角色只读）'}</span></div>
    if (high(r.level) && !r.canHigh) return <div className="ops"><span className="sup-hint">Ⅱ级及以上须集团级调整</span></div>
    return <div className="ops">
      <button className="hud-btn sm" disabled={busy} onClick={() => setOp({ row: r, action: 'adjust', level: r.level < 4 ? r.level + 1 : 3, reason: '' })}>调整级别</button>
      <button className="hud-btn ghost sm" disabled={busy} onClick={() => setOp({ row: r, action: 'lift', level: r.level, reason: '' })}>解除响应</button>
    </div>
  }

  const hotItems = useMemo(() => d && (d.hot || []).map((x, i) => ({
    id: 'hot-' + i, lv: x.text === '超保证' ? 1 : 2,
    tag: <HudTag c={x.kind === '水库' ? 'blue' : 'orange'}>{x.kind}</HudTag>,
    title: `${x.name} · 水位 ${fmt(x.v, 2)}/${fmt(x.ref, 2)}m`,
    time: `+${fmt(x.gap, 2)} m`, text: x.text,
  })), [d])
  const reservoirs = resOv.data?.reservoirs || []
  const gates = gatesQ.data?.gates || []
  const schemes = rehQ.data?.schemes || []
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

  const exportJointSchemesCsv = () => {
    const keyName = rehQ.data?.keySection?.name || '--'
    const warnName = rehQ.data?.warningName || (k.curLv ? lvName(k.curLv) : '--')
    const schemeRows = schemes.map(s => [
      '预演联调方案',
      csvVal(s.code),
      csvVal(s.name),
      csvVal(warnName),
      csvVal(keyName),
      csvVal(s.maxLevel, 2),
      csvVal(s.overWarnHours, 1),
      s.code === 'keep' ? '0.00' : csvVal(s.belowKeep, 2),
      csvVal((s.works || []).join('；')),
      csvVal((s.clauses || []).map(c => `${c.no}${c.title}`).join('；')),
      csvVal(rehQ.data?.caliber || '公式演示口径'),
    ])
    const respRows = responses.map(r => [
      '应急响应联调',
      csvVal(r.code),
      csvVal(r.orgName),
      csvVal(r.levelName),
      csvVal(REL[r.rel] || r.rel),
      '--',
      '--',
      '--',
      csvVal(r.reason),
      csvVal(r.status === 'active' ? '生效中' : '已解除'),
      `启动 ${csvVal(r.launcher)} (${csvTime(r.createdAt)})`,
    ])
    const day = new Date().toISOString().slice(0, 10)
    downloadFloodCsv(
      `防汛联调方案_${day}.csv`,
      ['类别', '方案/响应编号', '方案名称/机构', '研判/响应级别', '控制断面/层级', '最高水位(m)', '超警时长(h)', '较维持现状降幅(m)', '启用工程/响应事由', '匹配条款/状态', '口径/启动信息'],
      [...schemeRows, ...respRows],
    )
  }

  const exportDispatchRecordsCsv = () => {
    const resRows = reservoirs.map(r => [
      '水库调度',
      csvVal(r.code),
      csvVal(r.name),
      csvVal(r.unit),
      csvVal(r.state),
      r.quality === 'missing' ? '--' : csvVal(r.level, 2),
      csvVal(r.floodLimit, 2),
      r.quality === 'missing' ? '--' : csvVal(r.gap, 2),
      csvVal(r.inflow, 1),
      csvVal(r.outflow, 1),
      `库容 ${csvVal(r.storage, 1)}/${csvVal(r.capacity, 1)} 万m³`,
      csvTime(r.collectedAt),
    ])
    const gateRows = gates.flatMap(g => {
      const ops = g.ops?.length ? g.ops : [null]
      return ops.map(o => [
        '闸站调度',
        csvVal(g.code),
        csvVal(g.name),
        csvVal(g.unit),
        o ? csvVal(o.action) : csvVal(g.state),
        csvVal(o ? o.actualPct : g.actualPct, 1),
        csvVal(o ? o.cmdPct : g.cmdPct, 1),
        csvVal(o ? o.diffPct : g.diffPct, 1),
        csvVal(g.upLevel, 2),
        csvVal(g.flow, 1),
        o ? `${csvVal(o.by)} · ${csvVal(o.result)}` : `开孔/机组 ${csvVal(g.on)}/${csvVal(g.units)}`,
        o ? csvTime(o.ts) : csvTime(g.collectedAt),
      ])
    })
    const logRows = logs.map(l => [
      '应急响应日志',
      csvVal(l.id),
      csvVal(l.org),
      csvVal(v.org),
      csvVal(ACT[l.action]?.[0] || l.action),
      csvVal(l.fromLv ? lvName(l.fromLv) : '--'),
      csvVal(l.toLv ? lvName(l.toLv) : '--'),
      '--',
      '--',
      '--',
      `${csvVal(l.by)} · ${csvVal(l.reason)}`,
      csvTime(l.at),
    ])
    const day = new Date().toISOString().slice(0, 10)
    downloadFloodCsv(
      `水库闸站调度记录_${day}.csv`,
      ['记录类型', '编码/编号', '工程/单位名称', '所属单位', '状态/调度动作', '实时水位(m)/实际开度(%)', '汛限(m)/指令开度(%)', '超限(m)/偏差(%)', '入库(m³/s)/上游水位(m)', '出库/泄量(m³/s)', '调度详情/责任人', '时间'],
      [...resRows, ...gateRows, ...logRows],
    )
  }
  const upCnt = (k.overLimit || 0) + (k.overWarn || 0) + (k.overGuard || 0)
  const upLv = upUp => upUp ? 'danger' : upCnt ? 'warn' : undefined
  const upg = op && op.action === 'adjust' && op.level < op.row.level

  const gridCols = midOpen && rightOpen
    ? 'minmax(0,1.15fr) minmax(0,1fr) 404px'
    : midOpen
      ? 'minmax(0,1.25fr) minmax(0,1fr)'
      : rightOpen
        ? 'minmax(0,1.4fr) 404px'
        : 'minmax(0,1fr)'

  return <div className="sup-ce hyd-flood-scope">
    {toast}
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
        <button type="button" className="hyd-hud-collapse-btn" onClick={exportJointSchemesCsv} disabled={!schemes.length && !responses.length}
          title="导出防汛联调方案与应急响应 CSV（UTF-8 BOM，缺测输出 --）">
          <Icon n="file" s={12} />导出联调方案 CSV
        </button>
        <button type="button" className="hyd-hud-collapse-btn" onClick={exportDispatchRecordsCsv} disabled={!reservoirs.length && !gates.length && !logs.length}
          title="导出水库与闸站调度记录 CSV（UTF-8 BOM，缺测输出 --）">
          <Icon n="file" s={12} />导出水库/闸站调度 CSV
        </button>
        <HudDeepLink inline to="/biz/safety/flood-launch" params={{ from: '/hydro/flood', level: launchLv, reason: reason.trim() || sg?.action }}>防汛会签启动</HudDeepLink>
        {tab === 'dispatch' && <>
          <button type="button" className={'hyd-hud-collapse-btn' + (!midOpen ? ' on' : '')} onClick={() => setMidOpen(v => !v)}>{midOpen ? '收起中栏' : '展开中栏'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!rightOpen ? ' on' : '')} onClick={() => setRightOpen(v => !v)}>{rightOpen ? '收起指挥栏' : '展开指挥栏'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (sideFull ? ' on' : '')} onClick={toggleSideFull}>{sideFull ? '恢复三栏面板' : '收起两侧 · 全屏三维'}</button>
        </>}
      </div>
    </div>

    {(tab === 'dispatch' || tab === 'profile') && <div className="hyd-flood-storm-dock">
      <StormSimBar scope="flood" compact defaultCollapsed />
      {stormActive && (
        <div className="hyd-storm-readout-bar" role="status" aria-label="流域暴雨防御联动推演">
          <span className="hyd-storm-readout-item"><span>入库洪峰</span><b style={{ color: SUP_C.aqua }}>{stormInfo.inflowMult.toFixed(2)}×</b></span>
          <span className="hyd-storm-readout-item"><span>建议闸门</span><b style={{ color: SUP_C.primary }}>{stormInfo.gateOpenPct}%</b></span>
          <span className="hyd-storm-readout-item"><span>渗压抬升</span><b style={{ color: stormInfo.seepageLiftM >= 1 ? SUP_C.orange : SUP_C.t2 }}>+{stormInfo.seepageLiftM.toFixed(2)} m</b></span>
          <span className="hyd-storm-readout-item"><span>河道演进</span><HudTag c={stormInfo.channelRisk.tone}>{stormInfo.channelRisk.label}</HudTag></span>
          <CaliberPopover label="推演口径" title="流域暴雨防洪推演口径" align="right" tone="warn">
            <div>本地暴雨防洪推演不污染实测水文口径，不替代实际水文测站报警或真实应急响应启动依据。</div>
          </CaliberPopover>
        </div>
      )}
    </div>}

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
        <HudPanel title="过程记录" icon="clock" flex={0.85}
          ext={<button type="button" className="hyd-hud-collapse-btn" onClick={exportDispatchRecordsCsv} disabled={!reservoirs.length && !gates.length && !logs.length} style={{ height: 24, padding: '0 8px', fontSize: 11 }}>
            <Icon n="file" s={12} />导出调度 CSV
          </button>}>
          {!d ? hydLoading(ov) : !logs.length ? <div className="hud-empty">暂无记录</div>
            : logs.map(l => <div key={l.id} className="hyd-log"><em>{supTs(l.at)}</em>
              <div className="num" title={`${l.org} ${l.reason}`}><b style={{ color: ACT[l.action]?.[1] }}>{ACT[l.action]?.[0] || l.action}</b>
                {l.org} {l.action === 'launch' ? lvName(l.toLv) : l.action === 'lift' ? lvName(l.fromLv) : `由 ${lvName(l.fromLv)} 调整为 ${lvName(l.toLv)}`} · {l.by} · {l.reason}</div></div>)}
        </HudPanel>
      </div>}

      {rightOpen && <div className="sup-col">
        <HudPanel title="防汛指挥 · 应急响应" ai flex={1.55} ext={<SupRole perm={perm} />}>
          {!d ? hydLoading(ov, '研判中…') : <>
            <div className="hyd-cur">
              <div className="lv" style={{ color: lvColor(k.curLv) }}><span>{k.curLv ? lvName(k.curLv) : '无'}</span></div>
              <div className="tx"><b>{k.curName}</b>
                <span>{v.org} · 本级及上级生效响应取最高级 · 下级生效 {k.lower} 个</span>
                <span className="hyd-rel">研判建议{sg?.level ? lvName(sg.level) : '不启动'}（{k.curLv ? `当前响应${lvName(k.curLv)}` : '未启动响应'}）</span></div>
            </div>
            <div className="hyd-sug">{(sg?.reasons || []).map((x, i) => <div key={i} title={x}>{x}</div>)}
              {sg?.action && <div className="a" title={sg.action}>{sg.action}</div>}</div>
            {v.canLaunch ? <div className="hyd-launch">
              <div className="row"><span>启动级别</span>
                <select className="hyd-in" value={launchLv} onChange={e => setLvSel(Number(e.target.value))}>
                  {[4, 3, 2, 1].map(l => <option key={l} value={l} disabled={high(l) && !v.canHigh}>{lvName(l)}{high(l) && !v.canHigh ? '（须集团级）' : ''}</option>)}</select>
                <input className="hyd-in" maxLength={200} placeholder="启动原因（可空，默认按研判）" value={reason} onChange={e => setReason(e.target.value)} />
                <button className="hud-btn danger sm" disabled={busy} onClick={doLaunch}>{busy ? '提交中…' : '启动响应'}</button></div>
            </div> : <div className="sup-mute" style={{ margin: '8px 0' }}>{launchHint}</div>}

            <div className="sup-mute" style={{ margin: '10px 0 6px' }}>应急响应 · 本级 / 上级 / 下级</div>
            {!responses.length && <div className="hud-empty">暂无应急响应记录</div>}
            {responses.map(r => {
              const act = r.status === 'active'
              return <div key={r.id} className={'hyd-resp' + (act ? ' active' : '')}>
                <div className="t"><HudTag c={HYD_LV[r.level]?.[2] || 'blue'}>{r.levelName}</HudTag><b title={r.orgName}>{r.orgName}</b><HudTag c="gray">{REL[r.rel]}</HudTag>
                  <span className={'st' + (act ? ' active' : '')}>{act ? '生效中' : '已解除'}</span></div>
                <div className="d" title={r.code}>{r.code} · {r.launcher} {supTs(r.createdAt)} 启动{r.liftedAt ? ` · ${r.liftedBy} ${supTs(r.liftedAt)} 解除` : ''}</div>
                {r.reason && <div className="d" title={r.reason}>{r.reason}</div>}
                {respOps(r)}
              </div>
            })}
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center' }}>
              <HudDeepLink to="/biz/safety/plans" params={{ kind: 'flood' }}>去业务系统查看防汛应急预案</HudDeepLink>
              <HudDeepLink to="/biz/safety/flood-launch" params={{ from: '/hydro/flood', level: launchLv, reason: reason.trim() || sg?.action }}>防汛会签启动（启动单）</HudDeepLink>
            </div>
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
            : <HudAlertList items={filteredRiskItems} empty={riskFilter === 'gate' ? '当前无故障或超标预警闸站' : riskFilter === 'reservoir' ? '当前无超汛限/临近汛限水库' : '当前无超汛限、超警戒对象'} act={a => <HudTag c={a.text === '超保证' || a.text === '故障' ? 'red' : 'orange'}>{a.text}</HudTag>}
              deep={{ to: '/biz/safety/hazards', params: { kind: 'flood' }, text: '去业务系统处置风险隐患' }} />}
        </HudPanel>
      </div>}
    </div>
    {tab === 'p5b' && <P5BPanel domain="hydro" topic="flood" title="灌区与调拨 · 泥沙与航运" inline />}
    {tab === 'joint' && <HydroJointBoard />}
    {tab !== 'dispatch' && tab !== 'p5b' && tab !== 'joint' && <F2FloodBoard tab={tab} curLv={k.curLv || 0} canLaunch={!!v.canLaunch} canHigh={!!v.canHigh} launchHint={launchHint} say={say} onLaunched={done} />}

    {op && <Drawer title={op.action === 'lift' ? '解除应急响应' : '调整应急响应级别'} width={440} onClose={() => !busy && setOp(null)}>
      <div className="hyd-form">
        <label>响应<input className="hyd-in" disabled value={`${op.row.orgName} · ${op.row.levelName} · ${op.row.code}`} /></label>
        {op.action === 'adjust' && <label>调整为<select className="hyd-in" value={op.level} onChange={e => setOp(o => ({ ...o, level: Number(e.target.value) }))}>
          {[4, 3, 2, 1].filter(l => l !== op.row.level).map(l => <option key={l} value={l} disabled={high(l) && !op.row.canHigh}>
            {lvName(l)}（{l < op.row.level ? '升级' : '降级'}）{high(l) && !op.row.canHigh ? ' 须集团级' : ''}</option>)}</select></label>}
        <label>原因<input className="hyd-in" maxLength={200} placeholder={op.action === 'lift' ? '汛情解除' : '汛情变化'} value={op.reason} onChange={e => setOp(o => ({ ...o, reason: e.target.value }))} /></label>
        <div className="sup-mute">提交后写入应急响应台账并记一条过程记录；上级启动的响应下级不可调整，Ⅱ级及以上须集团级。</div>
        <div className="ft"><button className="hud-btn ghost" disabled={busy} onClick={() => setOp(null)}>取消</button>
          <button className={'hud-btn' + (upg ? ' danger' : '')} disabled={busy || (op.action === 'adjust' && op.level === op.row.level)} onClick={doOp}>{busy ? '提交中…' : '确认'}</button></div>
      </div>
    </Drawer>}
  </div>
}
