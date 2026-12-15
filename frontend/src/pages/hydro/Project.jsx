// 水利工程运行管理（T23 C4：A 范式）：全屏工程一张图（按安全类别着色，点击工程看档案气泡）+ 顶部 5 KPI
// 左栏：工程风险排名（按类型筛选）/ 各单位巡检与资金执行 / 建成年代；右栏：安全类别与工程类型构成 / 安全鉴定到期
// 工程台账、巡检记录深链业务系统（/biz/equip/ledger、/biz/equip/inspect），驾驶舱只读
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；工程为圆点图层（按安全类别 HYD_SAFE 着色，类别越高越靠上），选中另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import P5BPanel from '../drainage/P5BPanel'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink, HudStage, HudCols } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { F1SafetyChart, F1Exceed, F1DamPie, F1DamList } from './f1'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supCatAxis, supValAxis, supLine, supBar,
} from '../supply/common'
import { useSupMap3D, useSupFit3D } from '../supply/stage3d'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { HYD_SAFE, hydLoading } from './common'
import { Y11Kpis, Y11Left, Y11Right } from './Y11Dashboard'
import { useStormSim } from '../../components/twin3d/stormSim'

const STORM_BANDS = [[8, '小雨'], [18, '中雨'], [35, '大雨'], [50, '暴雨'], [70, '大暴雨'], [Infinity, '特大暴雨']]
function stormGrade(rainMmH) {
  const rain = Number(rainMmH) || 0
  if (rain <= 0) return { level: 0, name: '晴天基准' }
  const index = STORM_BANDS.findIndex(([max]) => rain < max)
  const i = index < 0 ? STORM_BANDS.length - 1 : index
  return { level: i + 1, name: STORM_BANDS[i][1] }
}
function StormGateCard({ storm }) {
  const rain = Number(storm.state?.rainMmH) || 0
  const grade = stormGrade(rain)
  const inflow = Number(storm.hydraulics?.hydro?.reservoirInflowMult) || 1
  const gate = Number(storm.hydraulics?.hydro?.gateOpenSuggest) || 0
  return <div role="status" aria-label="本地暴雨工况推演" style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center', color: '#fde68a', fontSize: 12, lineHeight: 1.45 }}>
    <b style={{ color: '#fbbf24' }}>本地暴雨推演</b>
    <span>{rain > 0 ? `${grade.level}/6 档 · ${grade.name}` : '晴天基准'} · {Math.round(rain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
    <span>来水洪峰 {inflow.toFixed(2)}×</span>
    <span>水闸泄流建议开度 {Math.round(gate * 100)}%</span>
    <span>不替代实测水情，不远控现场闸门</span>
  </div>
}

const KINDS = [['', '全部'], ['水库', '水库'], ['水闸', '水闸'], ['泵站', '泵站'], ['堤防', '堤防']]
const safeTag = s => <HudTag c={HYD_SAFE[s]?.[2] || 'gray'}>{HYD_SAFE[s]?.[0] || '--'}</HudTag>
const SAFE_LV = { 3: 1, 2: 2, 1: 4 }
const rateC = v => v >= 90 ? SUP_C.ok : v >= 70 ? SUP_C.warn : SUP_C.danger
const rateGlow = v => v == null || v >= 90 ? undefined : v >= 70 ? 'warn' : 'danger'
// 圆点半径（对应 Leaflet 版 11 / 16 的图标直径）：普通 5.5，三类工程略大
const safeR = c => c >= 3 ? 6.5 : 5.5
const DamSafety3D = lazy(() => import('./safety3d/DamSafety3D'))

export default function Project() {
  const ov = useApi(() => hydApi.project(), [])
  const y11 = useApi(() => hydApi.y11(), [])
  const sf = useApi(() => hydF1Api.safety(), [])
  const perm = usePerm(hydApi.perm)
  const [pid, setPid] = useState(null)
  const [scenePointId, setScenePointId] = useState(undefined)
  const [skind, setSkind] = useState('')
  const [view, setView] = useState('map')
  const [mode, setMode] = useState('project')
  const storm = useStormSim()
  const d = ov.data
  const k = d?.kpi || {}
  const [kind, setKind] = useState('')
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const ps = useMemo(() => (d?.projects || []).filter(p => !kind || p.kind === kind), [d, kind])
  const cur = ps.find(p => p.id === sel) || ps[0]
  const dues = ps.filter(p => p.due)
  const capped = (d?.projects?.length || 0) < (k.projects || 0) // 后端风险列表只返回前 40 项
  const curIr = cur ? (cur.inspectPlan ? cur.inspectDone / cur.inspectPlan * 100 : 100) : 0
  const spts = useMemo(() => (sf.data?.points || []).filter(p => !skind || p.kind === skind), [sf.data, skind])
  const curP = spts.find(p => p.id === pid) || spts.find(p => p.exceeded) || spts[0]
  const pser = useApi(() => curP ? hydF1Api.safetySeries(curP.id) : Promise.resolve(null), [curP?.id])
  const pickPoint = id => { setPid(id); setScenePointId(id) }
  const pick = id => { setSel(id); setPop(true) }
  const psRef = useRef([]); psRef.current = ps
  const pickRef = useRef(pick); pickRef.current = pick

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = ps.filter(p => p.lat && p.lng).map(p => ({
      id: p.id, name: p.name, lng: p.lng, lat: p.lat,
      kind: p.kind === '水库' ? 'dam' : p.kind === '水闸' ? 'gate' : p.kind === '泵站' ? 'pump' : 'gate',
      state: p.due || p.safetyClass === 3 ? 'danger' : '',
    }))
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-project-landmarks-3d', { items })
    return () => layer.remove()
  }, [ready, map, ml, ps])

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 档案气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    // 选中高亮：圆点图层无选中态，另起一层只放选中工程的白色描边环（填充透明），置于圆点之下
    addPointLayer(map, 'prj-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'prj-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.2, opacity: 1 })
    const off = bindInteraction(map, ml, ['prj-pt'], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.kind)} · ${escapeHtml(p.grade)}）· ${escapeHtml(p.safeText)}<br/>${escapeHtml(p.unit)} · 建成 ${escapeHtml(p.builtYear)} 年（${escapeHtml(p.age)} 年）<br/>`
          + `安全鉴定 ${escapeHtml(p.appraisalYear)} 年${p.due === true || p.due === 'true' ? '（已到期）' : ''} · 缺陷 ${escapeHtml(p.defects)} 处<br/>巡检 ${escapeHtml(p.inspectDone)}/${escapeHtml(p.inspectPlan)} · 资金执行 ${escapeHtml(fmt(+p.useRate, 1))}% · 风险分 ${escapeHtml(fmt(+p.score, 1))}`
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const p = psRef.current.find(x => String(x.id) === String(id))
        if (p) pickRef.current(p.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 类型筛选变化 → 只 setData；安全类别高的排在最后绘制（置顶）
  useEffect(() => {
    if (!ready || !map) return
    const ok = ps.filter(p => p.lat && p.lng)
    setData(map, 'prj-pt', fc([...ok].sort((a, b) => (a.safetyClass || 1) - (b.safetyClass || 1)).map(p => pointFeature(p.lng, p.lat, {
      id: p.id, name: p.name, kind: p.kind, grade: p.grade, unit: p.unit, safeText: HYD_SAFE[p.safetyClass]?.[0] || '--',
      builtYear: p.builtYear, age: p.age, appraisalYear: p.appraisalYear, due: !!p.due, defects: p.defects,
      inspectDone: p.inspectDone, inspectPlan: p.inspectPlan, useRate: p.useRate, score: p.score,
      color: HYD_SAFE[p.safetyClass]?.[1] || SUP_C.primary, r: safeR(p.safetyClass),
    }))))
  }, [ready, map, ps])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'prj-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: safeR(c.safetyClass) + 4.5 })] : []))
  }, [ready, map, ps, cur?.id])

  // 首次数据到达及切换类型时按当前点位适配视野
  useSupFit3D(m, ps.map(p => [p.lng, p.lat]), d && ps.length && 'ok' + kind, { pad: [260, 820, 90, 470] })

  const units = d?.byUnit || []
  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 40, top: 30, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 30 : 0 }),
    yAxis: [supValAxis('次', { scale: false }), supValAxis('%', { position: 'right', splitLine: { show: false }, scale: false, max: 100 })],
    series: [
      supBar('计划巡检', units.map(x => x.plan || 0), 'rgba(56,189,248,.40)', { barMaxWidth: 12 }),
      supBar('完成巡检', units.map(x => x.done || 0), SUP_C.primary, { barMaxWidth: 12 }),
      supLine('巡检完成率', units.map(x => x.inspectRate || 0), SUP_C.ok, { yAxisIndex: 1, showSymbol: true, symbolSize: 5 }),
      supLine('资金执行率', units.map(x => x.useRate || 0), SUP_C.warn, { yAxisIndex: 1, showSymbol: true, symbolSize: 5, lineStyle: { color: SUP_C.warn, width: 1.5, type: 'dashed' } }),
    ],
  }, [d])
  const riskItems = d && ps.map(p => ({
    id: p.id, lv: SAFE_LV[p.safetyClass] || (p.due ? 3 : 4), tag: safeTag(p.safetyClass),
    title: `${p.name} · ${p.kind} · ${p.unit}${p.due ? ' · 鉴定到期' : ''}${p.defects ? ` · 缺陷 ${p.defects}` : ''}`, time: `风险 ${fmt(p.score, 1)}`,
  }))
  const appr = sf.data?.appraisal
  const ic = k.inspectRate != null ? rateC(k.inspectRate) : undefined
  const uc = k.useRate != null ? rateC(k.useRate) : undefined

  const kpis = <HudKpis>
    <SupKpi k="水利工程" icon="building" v={k.projects} unit="处" sub={`未消缺陷 ${k.defects ?? '--'} 处`} />
    <HudKpi kind="dual" k="安全类别" icon="shield" n={0} glow={k.class3 ? 'danger' : undefined} sv={[
      { k: '三类工程', v: k.class3, unit: '处', color: k.class3 ? SUP_C.danger : SUP_C.ok },
      { k: '二类工程', v: k.class2, unit: '处', color: k.class2 ? SUP_C.warn : undefined },
    ]} />
    <SupKpi k="大坝鉴定超期" icon="calendar" v={appr ? appr.overdue : k.due} unit={appr ? '座' : '处'}
      c={(appr ? appr.overdue : k.due) ? SUP_C.warn : SUP_C.ok}
      sub={appr ? `《水库大坝安全鉴定办法》下限 ${appr.cycleYears} 年 · 期满 ${appr.due} 座` : '水库/水闸 6 年 · 泵站/堤防 10 年'}
      glow={(appr ? appr.overdue : k.due) ? 'warn' : undefined} />
    <HudKpi kind="gauge" k="巡检完成率" icon="checkSq" v={k.inspectRate} unit="%" n={1} pct={k.inspectRate} ringColor={ic} color={ic}
      sub={`${k.inspectDone ?? '--'}/${k.inspectPlan ?? '--'} 次`} glow={rateGlow(k.inspectRate)} />
    <HudKpi kind="gauge" k="维养资金执行" icon="money" v={k.useRate} unit="%" n={1} pct={k.useRate} ringColor={uc} color={uc}
      sub={`${k.used != null ? fmt(k.used, 1) : '--'}/${k.budget != null ? fmt(k.budget, 1) : '--'} 万元`} glow={rateGlow(k.useRate)} />
  </HudKpis>

  const rightHud = mode === 'project' ? 760 : 410
  const stageGap = {
    left: `calc(410px + (100% - 410px - ${rightHud}px) / 2)`,
    transform: 'translateX(-50%)',
    maxWidth: `calc(100% - 410px - ${rightHud}px - 28px)`,
    top: 118,
    boxSizing: 'border-box',
  }
  const left = <>
    {mode === 'project' && <HudPanel title="暴雨工况推演摘要" icon="cloudRain" flex="none" style={{ background: 'rgba(11,26,49,.56)' }} ext={<HudTag c="yellow">本地推演</HudTag>}>
      <StormGateCard storm={storm} />
    </HudPanel>}
    <HudPanel title="工程风险排名" icon="list" flex={1.25} ext={<SupSeg value={kind} onChange={v => { setKind(v); setSel(null); setPop(false) }} options={KINDS} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={riskItems} empty="暂无工程" onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title={`各${d?.groupBy || '单位'}巡检与资金执行`} icon="chart" flex={1} bodyStyle={{ padding: 4 }} ext={<SupRole perm={perm} />}>
      {unitO ? (units.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <F1SafetyChart point={curP} q={pser} kind={skind} onKind={v => { setSkind(v); setPid(null); setScenePointId(undefined) }} />
  </>

  const right = <div className="hyd-prj-wide">
    <div className="sup-row hyd-prj-split" style={{ gridTemplateColumns: 'minmax(0,0.92fr) minmax(0,1.2fr)', flex: 0.9 }}>
      <F1DamPie appraisal={appr} loading={sf.loading} error={sf.error} />
      <F1Exceed items={sf.data ? (sf.data.exceeded || []) : null} onPick={id => { pickPoint(id); setSkind('') }} />
    </div>
    <F1DamList appraisal={appr} loading={sf.loading} error={sf.error} legacyDue={k.due} />
  </div>

  if (mode === 'project' && view === '3d') return <div className="hyd-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="loading">大坝安全监测沙盘加载中…</div>}><DamSafety3D project={cur} safetyPoints={spts} selectedPointId={scenePointId === undefined ? curP?.id : scenePointId} onPickPoint={pickPoint} /></Suspense>
    <div data-blockers="" style={{ position: 'absolute', zIndex: 40, left: 16, top: 168, display: 'flex', flexDirection: 'column', alignItems: 'flex-start', gap: 8, maxWidth: 360 }}>
      <button type="button" className="hyd-3d-pill" style={{ boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setView('map')}>🗺️ 返回 GIS 地图</button>
      <div style={{ padding: '7px 10px', borderRadius: 8, border: '1px solid rgba(251,191,36,.4)', background: 'rgba(69,36,8,.72)', pointerEvents: 'none' }}>
        <StormGateCard storm={storm} />
      </div>
    </div>
  </div>
  return <HudStage bg={<Map3D m={m} />}>
    <div className="sup-a-top">{mode === 'project' ? kpis : <Y11Kpis state={y11} />}</div>
    <div className="hyd-y11-toolbar" role="group" aria-label="工程与河湖态势切换" style={stageGap}>
      {[[ 'project', '工程运行' ], [ 'y11', '河湖四乱与河长问题' ]].map(([value, title]) => <button type="button" key={value} className={'hud-btn sm' + (mode === value ? ' primary' : '')} aria-pressed={mode === value} onClick={() => { setMode(value); setView('map'); setPop(false) }}>{title}</button>)}
      {mode === 'y11' && <span className="sup-mute">只读态势 · 派单、整改与销号在业务系统办理</span>}
    </div>
    <HudCols key={mode} left={mode === 'project' ? left : <Y11Left state={y11} />} right={mode === 'project' ? right : <Y11Right state={y11} />} top={156} />
    {mode === 'project' && <P5BPanel domain="hydro" topic="project" title="河湖四乱 · 视觉闭环 · 会商文书" />}
    {mode === 'project' && <SupFloat pos="tl" style={{ top: 176, left: 424, maxWidth: 280, background: 'rgba(11,26,49,.5)' }}>
      <div className="row"><button type="button" className="hud-btn sm" onClick={() => setView(v => v === 'map' ? '3d' : 'map')}>{view === 'map' ? '🔬 大坝安全 3D 监测' : '🗺️ 工程分布'}</button></div>
      <div className="row">{[1, 2, 3].map(s => <span key={s} className="sup-lg"><i style={{ background: HYD_SAFE[s][1] }} />{HYD_SAFE[s][0]}工程</span>)}</div>
      <div className="row sup-mute">{kind || '全部'}{capped && d ? `（风险前 ${d.projects.length} 项内）` : ''} <b className="num" style={{ color: SUP_C.aqua }}>{ps.length}</b> 处 · 鉴定到期 <b className="num" style={{ color: SUP_C.warn }}>{dues.length}</b> 处</div>
      <div className="row sup-mute">风险分 = 安全类别 + 鉴定到期 + 缺陷 + 巡检/资金执行 · 大坝类别与超期年数按《水库大坝安全鉴定办法》</div>
    </SupFloat>}
    {pop && cur && <SupPop icon="building" title={cur.name} sub={`${cur.code || ''} · ${cur.kind} · ${cur.grade || ''} · ${cur.unit || ''}`} color={HYD_SAFE[cur.safetyClass]?.[1] || SUP_C.primary}
      style={{ right: 776, top: 176 }}
      onClose={() => setPop(false)} rows={[
        ['安全类别 · 风险分', `${HYD_SAFE[cur.safetyClass]?.[0] || '--'} · ${fmt(cur.score, 1)}`, HYD_SAFE[cur.safetyClass]?.[1]],
        ['建成年份', `${cur.builtYear} 年（${cur.age} 年）`],
        ['最近鉴定', `${cur.appraisalYear} 年${cur.due ? ' · 已到期' : ''}`, cur.due ? SUP_C.warn : undefined],
        ['未消缺陷', `${cur.defects ?? 0} 处`, cur.defects ? SUP_C.orange : undefined],
        ['巡检完成', `${cur.inspectDone}/${cur.inspectPlan} 次 · ${fmt(curIr, 0)}%`, rateC(curIr)],
        ['维养经费执行', `${fmt(cur.used, 1)} / ${fmt(cur.budget, 1)} 万元 · ${fmt(cur.useRate, 1)}%`, rateC(cur.useRate)],
      ]}
      foot={<HudDeepLink to="/biz/equip/inspect" params={{ id: cur.id }}>去业务系统查看巡检与缺陷</HudDeepLink>} />}
  </HudStage>
}
