import P5BPanel from '../drainage/P5BPanel'
// 防汛调度（T23 C4：C 范式）：5 KPI + 主画布（抢险队伍物资一张图 / 面雨量实况+预报 / 各单位预报雨量与风险对象 / 过程记录）
// 右侧 AI 防汛指挥卡：当前应急响应级别与研判建议、启动 / 升降级 / 解除应急响应（真实写库，按角色能力与上下级关系控制，调整/解除二次确认）
// 下方风险对象只读 + 深链业务系统（/biz/safety/hazards、/biz/safety/plans）
// T24-F:地图由 Leaflet 迁移到 MapLibre 三维底座(Map3D,嵌入面板);站点为圆点图层(按类型着色),选中不适用,tip 先 escapeHtml
import React, { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Chart, Drawer, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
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

function FloodMapStage({ sites, d, on, setOn }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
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

export default function Flood() {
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

  return <div className="sup-ce">
    {toast}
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

    <div className="f2-tabs" role="tablist">
      {[['dispatch', '调度'], ['loop', '四预'], ['profile', '演进剖面'], ['eco', '生态流量'], ['model', '模型说明'], ['p5b', '灌区与调拨']].map(([k, name]) =>
        <button key={k} type="button" role="tab" aria-selected={tab === k} className={'hud-btn sm' + (tab === k ? ' on' : '')} onClick={() => setTab(k)}>{name}</button>)}
    </div>
    <div className="sup-grid" style={{ gridTemplateColumns: 'minmax(0,1.15fr) minmax(0,1fr) 480px', display: tab === 'dispatch' ? undefined : 'none' }}>
      <HudPanel title="抢险队伍物资一张图" icon="map" noPad bodyStyle={{ overflow: 'hidden' }}>
        <div className="hyd-dispatch-stage-tabs" role="tablist" aria-label="防汛主画布视图">
          <button type="button" role="tab" aria-selected={dispatchStage === 'map'} className={dispatchStage === 'map' ? 'active' : ''} onClick={() => setDispatchStage('map')}>防汛态势地图</button>
          <button type="button" role="tab" aria-selected={dispatchStage === 'gate3d'} className={dispatchStage === 'gate3d' ? 'active' : ''} onClick={() => setDispatchStage('gate3d')}>水闸生态泄流 3D</button>
        </div>
        {dispatchStage === 'map' ? <FloodMapStage sites={sites} d={d} on={on} setOn={setOn} /> : <Suspense fallback={<div className="hud-empty">水闸三维场景加载中…</div>}><SluiceGate3D gate={selectedGate} gates={[]} onSelectGate={setSelectedGate} onClose={() => setDispatchStage('map')} /></Suspense>}
      </HudPanel>

      <div className="sup-col">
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
      </div>

      <div className="sup-col">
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
      </div>
    </div>
    {tab === 'p5b' && <P5BPanel domain="hydro" topic="flood" title="灌区与调拨 · 泥沙与航运" inline />}
    {tab !== 'dispatch' && tab !== 'p5b' && <F2FloodBoard tab={tab} curLv={k.curLv || 0} canLaunch={!!v.canLaunch} canHigh={!!v.canHigh} launchHint={launchHint} say={say} onLaunched={done} />}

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
