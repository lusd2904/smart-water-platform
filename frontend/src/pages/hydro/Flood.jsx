import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 防汛调度（T23 C4：C 范式）：5 KPI + 主画布（抢险队伍物资一张图 / 面雨量实况+预报 / 各单位预报雨量与风险对象 / 过程记录）
// 右侧 AI 防汛指挥卡：当前应急响应级别与研判建议、启动 / 升降级 / 解除应急响应（真实写库，按角色能力与上下级关系控制，调整/解除二次确认）
// 下方风险对象只读 + 深链业务系统（/biz/safety/hazards、/biz/safety/plans）
// T24-F:地图由 Leaflet 迁移到 MapLibre 三维底座(Map3D,嵌入面板);站点为圆点图层(按类型着色),选中不适用,tip 先 escapeHtml
import React, { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Chart, Drawer, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { useStormSim } from '../../components/twin3d/stormSim'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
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
const FC_C = 'rgba(167,139,250,.7)'
const lvName = l => HYD_LV[l]?.[0] || '--'
const lvColor = l => HYD_LV[l]?.[1] || SUP_C.ok
// 涉及Ⅱ级及以上（level ≤ 2）须集团级（floodHigh），与后端 hydFloodLaunch / hydFloodUpdate 规则一致
const high = (...lvs) => lvs.some(l => l <= 2)
const SluiceGate3D = lazy(() => import('./gate3d/SluiceGate3D'))

const STORM_TIERS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0, preset: 'clear' },
  { key: 'light', label: '小雨', rainMmH: 8, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5, preset: 'moderate' },
  { key: 'large', label: '大雨', rainMmH: 32, durationH: 2.5 },
  { key: 'heavy', label: '大暴雨', rainMmH: 50, durationH: 3.0, preset: 'heavy' },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5, preset: 'extreme' },
]

function stormTierKey(rainMmH) {
  if (rainMmH <= 0) return 'clear'
  if (rainMmH < 13) return 'light'
  if (rainMmH < 25) return 'moderate'
  if (rainMmH < 42) return 'large'
  if (rainMmH < 70) return 'heavy'
  return 'extreme'
}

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

const FLOOD_HUD_CSS = `
.hyd-flood-scope { gap: 10px; --hud-glass: rgba(8, 22, 44, .56); --hud-border: rgba(125, 211, 252, .22); }
.hyd-flood-scope .hud-panel, .hyd-flood-scope .hud-kpi {
  background: linear-gradient(155deg, rgba(10, 27, 54, .58), rgba(6, 17, 36, .48));
  border-color: rgba(125, 211, 252, .22);
  backdrop-filter: blur(16px) saturate(1.16);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .08), 0 8px 26px rgba(2, 8, 20, .28);
}
.hyd-flood-scope .hud-panel.ai-glow {
  background: linear-gradient(155deg, rgba(16, 36, 70, .64), rgba(30, 25, 68, .56));
}
.hyd-flood-scope .hud-panel-h { height: 38px; padding: 0 14px; }
.hyd-flood-scope .hud-panel-b { padding: 10px 14px; }
.hyd-flood-scope .hud-kpis { gap: 14px; }
.hyd-flood-scope .hud-kpi { padding: 10px 16px; min-height: 88px; }
.hyd-flood-scope .sup-grid, .hyd-flood-scope .sup-col { gap: 12px; }
.hyd-flood-scope .hud-alert-row, .hyd-flood-scope .hyd-resp { background: rgba(12, 32, 62, .44); }
.hyd-flood-tabs-bar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.hyd-flood-tabs-ops { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; }
.hyd-hud-collapse-btn {
  display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 10px; border-radius: 999px;
  border: 1px solid rgba(125, 211, 252, .34); background: rgba(10, 32, 60, .66); color: #cbeafe;
  font: 500 12px/1 var(--font-sans); cursor: pointer; white-space: nowrap; transition: border-color .15s, background .15s;
}
.hyd-hud-collapse-btn:hover, .hyd-hud-collapse-btn.on { border-color: #38bdf8; background: rgba(14, 78, 120, .62); color: #fff; }
.hyd-flood-storm {
  flex: none; display: grid; grid-template-columns: minmax(0, auto) minmax(0, 1fr) auto; align-items: center; gap: 8px 14px;
  padding: 8px 14px; border-radius: 12px; border: 1px solid rgba(125, 211, 252, .24);
  background: linear-gradient(145deg, rgba(8, 22, 44, .64), rgba(6, 17, 36, .54));
  backdrop-filter: blur(16px) saturate(1.18);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .08), 0 8px 24px rgba(2, 8, 20, .28);
}
.hyd-flood-storm-meta { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.hyd-flood-storm-head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.hyd-storm-title { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 650; color: #e2f2ff; white-space: nowrap; }
.hyd-storm-dot { width: 7px; height: 7px; border-radius: 50%; background: #38bdf8; box-shadow: 0 0 8px rgba(56, 189, 248, .85); }
.hyd-storm-notice { font-size: 11px; color: #fde68a; background: rgba(251, 191, 36, .12); border: 1px solid rgba(251, 191, 36, .28); border-radius: 999px; padding: 1px 8px; white-space: nowrap; }
.hyd-storm-tiers { display: flex; align-items: center; gap: 5px; flex-wrap: wrap; }
.hyd-storm-tier {
  height: 25px; padding: 0 9px; border-radius: 6px; border: 1px solid rgba(148, 195, 240, .2);
  background: rgba(14, 34, 62, .52); color: #a9c4df; font: 500 11.5px/1 var(--font-sans); cursor: pointer; white-space: nowrap; transition: .15s;
}
.hyd-storm-tier:hover, .hyd-storm-tier.on { border-color: rgba(56, 189, 248, .65); background: rgba(14, 108, 142, .45); color: #f0f9ff; }
.hyd-storm-tier.warn.on { border-color: rgba(251, 146, 60, .7); background: rgba(154, 52, 18, .48); }
.hyd-storm-tier.danger.on { border-color: rgba(248, 113, 113, .75); background: rgba(127, 29, 29, .54); }
.hyd-flood-storm-metrics { display: grid; grid-template-columns: repeat(4, minmax(120px, 1fr)); gap: 8px; min-width: 0; }
.hyd-storm-cell {
  display: flex; flex-direction: column; gap: 1px; padding: 5px 9px; border-radius: 8px;
  background: rgba(10, 26, 52, .46); border: 1px solid rgba(148, 195, 240, .12); min-width: 0;
}
.hyd-storm-cell.hi { border-color: rgba(56, 189, 248, .36); background: rgba(14, 48, 86, .48); }
.hyd-storm-cell span { font-size: 11px; color: #8aa7c4; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.hyd-storm-cell b { font: 700 14.5px/1.2 var(--font-num); font-variant-numeric: tabular-nums; color: #f8fafc; white-space: nowrap; }
.hyd-storm-cell small { font-size: 10px; color: #7f9bb8; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.hyd-flood-storm-ops { display: flex; flex-direction: column; align-items: flex-end; gap: 5px; }
`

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
        <div className="y10-meta-line">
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
        <div className="y10-summary">
          <span>预演点位 <b>{preview.summary?.points || 0}</b></span>
          <span>预计顶托 <b className="danger-text">{preview.summary?.backed || 0}</b></span>
          <span>临近/超警戒 <b className="warn-text">{(preview.summary?.near || 0) + (preview.summary?.riverWarning || 0)}</b></span>
        </div>
        {!preview.points?.length ? <div className="hud-empty">暂无具备外江预报与停排阈值的点位</div> : preview.points.map(row => {
          const risk = Y10_RISK[row.risk] || Y10_RISK.unknown
          return <div className="y10-preview-row" key={row.id}>
            <div><b>{row.name}</b><span>{row.river || '未关联外江'} · {risk[0]}</span></div>
            <span>最高 {number(row.maxForecastLevelM)} m · 余量 {row.marginM == null ? '--' : number(row.marginM) + ' m'}</span>
            <small>{row.firstRiskAt ? '首次风险 ' + y10Time(row.firstRiskAt) : '未来 6 小时未触发顶托/警戒阈值'}</small>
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
  const [midOpen, setMidOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(true)
  const storm = useStormSim()
  const stormInfo = useMemo(() => stormDispatchReadout(storm.hydraulics), [storm.hydraulics])
  const activeTier = stormTierKey(storm.state.rainMmH)
  const sideFull = !midOpen && !rightOpen
  const toggleSideFull = () => {
    const next = !(midOpen && rightOpen)
    setMidOpen(next)
    setRightOpen(next)
  }
  const applyStormTier = tier => {
    if (tier.preset) storm.setPreset(tier.preset)
    else storm.setParams({ rainMmH: tier.rainMmH, durationH: tier.durationH })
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
  const trendO = useMemo(() => d && {
    grid: { left: 44, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('mm/h', { scale: false }),
    series: [supBar('面雨量', trend.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? FC_C : SUP_C.primary } })), SUP_C.primary,
      { barMaxWidth: 9, markLine: hydMarks([hydNowMark(hydNow(trend))]) })],
  }, [d])

  const units = d?.byUnit || []
  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 36, top: 28, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 5 ? 30 : 0 }),
    yAxis: [supValAxis('mm', { scale: false }), supValAxis('处', { position: 'right', splitLine: { show: false }, scale: false, minInterval: 1 })],
    series: [supBar('预报 24h 均值', units.map(x => x.f24 || 0), SUP_C.ai, { barMaxWidth: 12 }),
      supBar('风险对象', units.map(x => x.risk || 0), SUP_C.orange, { barMaxWidth: 12, yAxisIndex: 1 })],
  }, [d])

  const launchHint = v.selfActive ? '本级已有生效的应急响应，可在下方调整级别或解除'
    : v.type === 'plant' ? '应急响应须在区域或集团视角启动' : '当前角色只读：启动应急响应须区域级及以上'

  const respOps = r => {
    if (r.status !== 'active') return null
    if (!r.canAdjust) return <div className="ops"><span className="sup-mute">{r.rel === 'upper' ? '上级启动，本级执行' : '无调整权限（启动人级别更高或角色只读）'}</span></div>
    if (high(r.level) && !r.canHigh) return <div className="ops"><span className="sup-hint">Ⅱ级及以上须集团级调整</span></div>
    return <div className="ops">
      <button className="hud-btn sm" disabled={busy} onClick={() => setOp({ row: r, action: 'adjust', level: r.level < 4 ? r.level + 1 : 3, reason: '' })}>调整级别</button>
      <button className="hud-btn ghost sm" disabled={busy} onClick={() => setOp({ row: r, action: 'lift', level: r.level, reason: '' })}>解除响应</button>
    </div>
  }

  const hotItems = d && (d.hot || []).map((x, i) => ({
    id: i, lv: x.text === '超保证' ? 1 : 2,
    tag: <HudTag c={x.kind === '水库' ? 'blue' : 'orange'}>{x.kind}</HudTag>,
    title: `${x.name} · 水位 ${fmt(x.v, 2)} m · ${x.kind === '水库' ? '汛限' : '警戒'} ${fmt(x.ref, 2)} m`,
    time: `+${fmt(x.gap, 2)} m`, text: x.text,
  }))
  const responses = d?.responses || []
  const logs = d?.logs || []
  const upCnt = (k.overLimit || 0) + (k.overWarn || 0) + (k.overGuard || 0)
  const upLv = upUp => upUp ? 'danger' : upCnt ? 'warn' : undefined
  const upg = op && op.action === 'adjust' && op.level < op.row.level

  const gridCols = midOpen && rightOpen
    ? 'minmax(0,1.15fr) minmax(0,1fr) 460px'
    : midOpen
      ? 'minmax(0,1.25fr) minmax(0,1fr)'
      : rightOpen
        ? 'minmax(0,1.4fr) 460px'
        : 'minmax(0,1fr)'

  return <div className="sup-ce hyd-flood-scope">
    <style>{FLOOD_HUD_CSS}</style>
    {toast}
    <ChainBreadcrumb upstreamTo="/hydro/reservoir" downstreamTo="/drainage/network" upstreamLabel="水库水源" downstreamLabel="排水管网" style={{ margin: '2px 18px 4px' }} />
    <HudKpis>
      <SupKpi k="当前应急响应" icon="shield" v={d ? (k.curLv ? lvName(k.curLv) : '无') : null} c={d ? lvColor(k.curLv) : undefined}
        sub={d ? `下级生效 ${k.lower ?? 0} 个` : ''} glow={k.curLv ? (k.curLv <= 2 ? 'danger' : 'warn') : undefined} />
      <SupKpi k="预报 24h 最大" icon="cloudRain" v={k.f24Max != null ? fmt(k.f24Max, 1) : null} unit="mm" c={k.f24Max != null ? hydRainColor(k.f24Max) : undefined}
        sub={`均值 ${k.f24Avg != null ? fmt(k.f24Avg, 1) : '--'} mm`} />
      <SupKpi k="实况 24h 最大" icon="drop" v={k.h24Max != null ? fmt(k.h24Max, 1) : null} unit="mm" c={k.h24Max != null ? hydRainColor(k.h24Max) : undefined} />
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
        {(tab === 'dispatch' || tab === 'profile') && <button type="button" className={'hyd-hud-collapse-btn' + (stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>{stormOpen ? '收起暴雨推演' : '展开暴雨推演'}</button>}
      </div>
    </div>

    {(tab === 'dispatch' || tab === 'profile') && stormOpen && <section className="hyd-flood-storm" aria-label="流域暴雨防洪调度推演">
      <div className="hyd-flood-storm-meta">
        <div className="hyd-flood-storm-head">
          <span className="hyd-storm-title"><i className="hyd-storm-dot" />流域暴雨防御推演</span>
          <span className="hyd-storm-notice">本地暴雨防洪推演，非实际水文测站报警</span>
        </div>
        <div className="hyd-storm-tiers" role="group" aria-label="6 档暴雨情景">
          {STORM_TIERS.map(tier => {
            const tone = tier.rainMmH >= 70 ? ' danger' : tier.rainMmH >= 32 ? ' warn' : ''
            return <button key={tier.key} type="button" className={'hyd-storm-tier' + tone + (activeTier === tier.key ? ' on' : '')} onClick={() => applyStormTier(tier)}>{tier.label}</button>
          })}
        </div>
      </div>
      <div className="hyd-flood-storm-metrics">
        <div className="hyd-storm-cell"><span>入库洪峰倍率</span><b style={{ color: SUP_C.aqua }}>{stormInfo.inflowMult.toFixed(2)}×</b><small>流域产流响应</small></div>
        <div className="hyd-storm-cell hi"><span>推荐水闸开度</span><b style={{ color: SUP_C.primary }}>{stormInfo.gateOpenPct}%</b><small>防洪调度建议·只读</small></div>
        <div className="hyd-storm-cell"><span>堤防浸润线渗压抬升</span><b style={{ color: stormInfo.seepageLiftM >= 1 ? SUP_C.orange : SUP_C.t2 }}>+{stormInfo.seepageLiftM.toFixed(2)} m</b><small>外江顶托 +{stormInfo.riverBackwaterM.toFixed(2)} m</small></div>
        <div className="hyd-storm-cell hi"><span>河道断面演进风险</span><div><HudTag c={stormInfo.channelRisk.tone}>{stormInfo.channelRisk.label}</HudTag></div><small>不污染实测水文口径</small></div>
      </div>
      <div className="hyd-flood-storm-ops">
        <span className="sup-mute num">{Math.round(storm.state.rainMmH)} mm/h · {storm.state.durationH.toFixed(1)}h</span>
        <button type="button" className="hyd-hud-collapse-btn" onClick={storm.togglePlay}>{storm.state.playing ? 'Ⅱ 暂停' : '▶ 自动演进'}</button>
      </div>
    </section>}

    <div className="sup-grid" style={{ gridTemplateColumns: gridCols, display: tab === 'dispatch' ? undefined : 'none' }}>
      <HudPanel title="抢险队伍物资一张图" icon="map" noPad bodyStyle={{ overflow: 'hidden' }}
        ext={<button type="button" className={'hyd-hud-collapse-btn' + (sideFull ? ' on' : '')} onClick={toggleSideFull}>{sideFull ? '恢复三栏' : '全屏实景'}</button>}>
        <div className="hyd-dispatch-stage-tabs" role="tablist" aria-label="防汛主画布视图">
          <button type="button" role="tab" aria-selected={dispatchStage === 'map'} className={dispatchStage === 'map' ? 'active' : ''} onClick={() => setDispatchStage('map')}>防汛态势地图</button>
          <button type="button" role="tab" aria-selected={dispatchStage === 'gate3d'} className={dispatchStage === 'gate3d' ? 'active' : ''} onClick={() => setDispatchStage('gate3d')}>水闸生态泄流 3D</button>
        </div>
        {dispatchStage === 'map' ? <FloodMapStage sites={sites} d={d} on={on} setOn={setOn} focusId={focus.stationId || focus.entityId} focusLng={focus.lng} focusLat={focus.lat} /> : <Suspense fallback={<div className="hud-empty">水闸三维场景加载中…</div>}><SluiceGate3D gate={selectedGate} gates={[]} onSelectGate={setSelectedGate} onClose={() => setDispatchStage('map')} /></Suspense>}
      </HudPanel>

      {midOpen && <div className="sup-col">
        <HudPanel title="面雨量 · 24h 实况与 24h 预报" icon="cloudRain" flex={1} bodyStyle={{ padding: '6px 8px' }} ext={<span className="sup-ext">蓝实况 · 紫预报</span>}>
          {trendO ? (trend.length ? <Chart option={trendO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
        </HudPanel>
        <HudPanel title={`各${d?.groupBy || '单位'}预报雨量与风险对象`} icon="chart" flex={1} bodyStyle={{ padding: 4 }}>
          {unitO ? (units.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
        </HudPanel>
        <HudPanel title="过程记录" icon="clock" flex={0.9}>
          {!d ? hydLoading(ov) : !logs.length ? <div className="hud-empty">暂无记录</div>
            : logs.map(l => <div key={l.id} className="hyd-log"><em>{supTs(l.at)}</em>
              <div title={`${l.org} ${l.reason}`}><b style={{ color: ACT[l.action]?.[1] }}>{ACT[l.action]?.[0] || l.action}</b>
                {l.org} {l.action === 'launch' ? lvName(l.toLv) : l.action === 'lift' ? lvName(l.fromLv) : `由 ${lvName(l.fromLv)} 调整为 ${lvName(l.toLv)}`} · {l.by} · {l.reason}</div></div>)}
        </HudPanel>
      </div>}

      {rightOpen && <div className="sup-col">
        <HudPanel title="防汛指挥 · 应急响应" ai flex={1.7} ext={<SupRole perm={perm} />}>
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
            <HudDeepLink to="/biz/safety/plans" params={{ kind: 'flood' }}>去业务系统查看防汛应急预案</HudDeepLink>
          </>}
        </HudPanel>
        <HudPanel title="风险对象（只读）" icon="alert" flex={0.9} ext={<span className="sup-ext">超汛限 / 超警戒 · 超出 m</span>}>
          {ov.error ? <div className="hud-empty">{ov.error}</div>
            : <HudAlertList items={hotItems} empty="当前无超汛限、超警戒对象" act={a => <HudTag c={a.text === '超保证' ? 'red' : 'orange'}>{a.text}</HudTag>}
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
