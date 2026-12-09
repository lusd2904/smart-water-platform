// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演 / 水库规模构成；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// 水库、闸站台账深链业务系统（/biz/equip/ledger）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水库为 extrusion 三维柱（柱高 = 蓄水率 rate，颜色按 HYD_STATE_C 状态），闸站泵站为圆点图层；选中水库另起描边环图层
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  SupFloat, SupPop, SupKpi, SupRole, usePerm, SUP_C, SUP_LEGEND, supGrad,
  supTimeAxis, supValAxis, supLine, supPie,
} from '../supply/common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import { HYD_STATE_C, hydStateTag, hydStateCls, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

const CLS_LV = { bad: 1, fault: 1, warn: 2, offline: 3 }
const lvOf = s => CLS_LV[hydStateCls(s)] || 4
// 水库柱：半径固定 700 m，柱高 = 蓄水率(%) × 15 m（接口 rate 字段；缺失则为 0 高度，不编造）
const RES_R = 700
const RES_H_PER_PCT = 15
const stColor = s => HYD_STATE_C[s] || SUP_C.primary

export default function Reservoir() {
  const ov = useApi(() => hydApi.reservoir(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const res = d?.reservoirs || []
  const gates = d?.gates || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [on, setOn] = useState({ res: true, gate: true })
  const cur = res.find(r => r.id === sel) || res[0]
  const ser = useApi(() => cur ? hydApi.resSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const pick = id => { setSel(id); setPop(true) }
  const resRef = useRef([]); resRef.current = res
  const pickRef = useRef(pick); pickRef.current = pick

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'res-sel', { data: EMPTY_FC, color: '#ffffff', radius: 20, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addExtrusionLayer(map, 'res-col', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.85 })
    addPointLayer(map, 'gate-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: 5.5, strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const off = bindInteraction(map, ml, ['res-col', 'gate-pt'], {
      tip: f => {
        const p = f.properties || {}
        if (p.kind === 'res') return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.scale)}）· ${escapeHtml(p.state)}<br/>水位 ${escapeHtml(fmt(+p.level, 2))} m · 汛限 ${escapeHtml(fmt(+p.floodLimit, 2))} m<br/>蓄水 ${escapeHtml(fmt(+p.storage, 0))} / ${escapeHtml(fmt(+p.capacity, 0))} 万m³<br/>入库 ${escapeHtml(fmt(+p.inflow, 1))} · 出库 ${escapeHtml(fmt(+p.outflow, 1))} m³/s`
        return `<b>${escapeHtml(p.name)}</b> · ${escapeHtml(p.state)}<br/>${escapeHtml(p.river)} · 开${escapeHtml(p.unitWord)} ${escapeHtml(p.on)}/${escapeHtml(p.units)}<br/>内河 ${escapeHtml(fmt(+p.inner, 2))} m（控制 ${escapeHtml(fmt(+p.target, 2))}）· 外河 ${escapeHtml(fmt(+p.outer, 2))} m<br/>流量 ${escapeHtml(fmt(+p.flow, 1))} m³/s`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.kind !== 'res' || p.id == null) return
        const r = resRef.current.find(x => String(x.id) === String(p.id))
        if (r) pickRef.current(r.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 图层开关变化 → 只 setData（关闭的类型不放入数据）
  useEffect(() => {
    if (!ready || !map) return
    const rs = on.res ? res.filter(r => r.lat && r.lng) : []
    setData(map, 'res-col', fc(rs.map(r => circlePolygon(r.lng, r.lat, RES_R, {
      kind: 'res', id: r.id, name: r.name, scale: r.scale, state: r.state, level: r.level, floodLimit: r.floodLimit,
      storage: r.storage, capacity: r.capacity, inflow: r.inflow, outflow: r.outflow,
      color: stColor(r.state), h: (r.rate || 0) * RES_H_PER_PCT,
    }))))
    const gs = on.gate ? gates.filter(x => x.lat && x.lng) : []
    setData(map, 'gate-pt', fc(gs.map(x => pointFeature(x.lng, x.lat, {
      kind: 'gate', name: x.name, state: x.state, river: x.river || '', unitWord: x.kind === '节制闸' ? '孔' : '机',
      on: x.on, units: x.units, inner: x.inner, target: x.target, outer: x.outer, flow: x.flow,
      color: stColor(x.state),
    }))))
  }, [ready, map, d, on])

  useEffect(() => {
    if (!ready || !map) return
    const c = on.res && cur && cur.lat && cur.lng ? cur : null
    setData(map, 'res-sel', fc(c ? [pointFeature(c.lng, c.lat, {})] : []))
  }, [ready, map, d, cur?.id, on.res])

  useSupFit3D(m, [...res, ...gates].map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const r = s.reservoir
    return {
      grid: { left: 48, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: v => Math.floor(Math.min(v.min, r.floodLimit) - 0.3), max: v => Math.ceil(Math.max(v.max, r.design) + 0.2) }),
        supValAxis('m³/s', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supLine('库水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          areaStyle: { color: supGrad('45,212,191', 0.2), origin: 'start' },
          markLine: hydMarks([['yAxis', r.floodLimit, '汛限 ' + fmt(r.floodLimit, 2), SUP_C.warn], ['yAxis', r.design, '设计 ' + fmt(r.design, 2), SUP_C.danger], hydNowMark(hydNow(s.series))]),
        }),
        supLine('入库流量', s.series.map(x => [x.ts, x.inflow]), SUP_C.ok, { yAxisIndex: 1, lineStyle: { color: SUP_C.ok, width: 1.5 } }),
        supLine('出库流量', s.series.map(x => [x.ts, x.outflow]), SUP_C.orange, { yAxisIndex: 1, lineStyle: { color: SUP_C.orange, width: 1.5, type: 'dashed' } }),
      ],
    }
  }, [ser.data])

  const trend = d?.trend || []
  const trendO = useMemo(() => d && {
    grid: { left: 48, right: 56, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/s', { scale: false }), supValAxis('蓄水 亿m³', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('合计入库', trend.map(x => [x.ts, x.inflow]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.22) }, markLine: hydMarks([hydNowMark(hydNow(trend))]) }),
      supLine('合计出库', trend.map(x => [x.ts, x.outflow]), SUP_C.orange),
      supLine('总蓄水', trend.map(x => [x.ts, x.storage]), SUP_C.ai, { yAxisIndex: 1, lineStyle: { color: SUP_C.ai, width: 1.5, type: 'dashed' } }),
    ],
  }, [d])

  const scales = (d?.scales || []).filter(x => x.n)
  const scaleO = useMemo(() => d && supPie(scales.map(x => ({ name: x.k, value: x.n })),
    { center: ['30%', '52%'], radius: ['44%', '70%'], colors: [SUP_C.aqua, SUP_C.primary, SUP_C.blue] }), [d])

  const resItems = d && res.map(r => ({
    id: r.id, lv: lvOf(r.state), tag: hydStateTag(r.state),
    title: `${r.name} · 水位 ${fmt(r.level, 2)} m · 距汛限 ${r.gap > 0 ? '+' : ''}${fmt(r.gap, 2)}`, time: `${r.scale || ''} · ${fmt(r.rate, 1)}%`,
  }))
  const gateItems = d && gates.map(x => ({
    id: x.id, lv: lvOf(x.state), tag: hydStateTag(x.state), lat: x.lat, lng: x.lng,
    title: `${x.name} · ${x.river || ''} · 开${x.kind === '节制闸' ? '孔' : '机'} ${x.on}/${x.units} · ${fmt(x.flow, 1)} m³/s`,
    time: `内河 ${fmt(x.inner, 2)}/${fmt(x.target, 2)}`,
  }))
  const rc = k.rate != null ? (k.rate > 100 ? SUP_C.orange : SUP_C.aqua) : undefined

  const kpis = <HudKpis>
    <SupKpi k="水库" icon="drop" v={k.reservoirs} unit="座" sub={`超汛限 ${k.overLimit ?? '--'} 座`} c={k.overLimit ? SUP_C.warn : undefined} glow={k.overLimit ? 'warn' : undefined} />
    <HudKpi kind="dual" k="当前蓄水 / 总库容" icon="db" n={0} sv={[
      { k: '当前蓄水', v: k.storage, unit: '万m³', color: SUP_C.aqua },
      { k: '总库容', v: k.capacity, unit: '万m³' },
    ]} />
    <HudKpi kind="gauge" k="蓄水率" icon="gauge" v={k.rate} unit="%" n={1} pct={k.rate} ringColor={rc} color={rc} sub="当前蓄水 / 总库容" glow={k.rate > 100 ? 'warn' : undefined} />
    <HudKpi kind="dual" k="合计入库 / 出库" icon="wave" n={1} sv={[
      { k: '入库', v: k.inflow, unit: 'm³/s', color: SUP_C.ok },
      { k: '出库', v: k.outflow, unit: 'm³/s', color: SUP_C.orange },
    ]} />
    <HudKpi kind="dual" k="闸站泵站" icon="pump" n={1} glow={k.fault ? 'danger' : undefined} sv={[
      { k: `运行 / 共 ${k.gates ?? '--'} 座`, v: k.running, unit: '座', n: 0, color: SUP_C.aqua },
      { k: k.fault ? `抽排 · 故障 ${k.fault}` : '抽排流量', v: k.pump, unit: 'm³/s', color: k.fault ? SUP_C.danger : undefined },
    ]} />
  </HudKpis>

  const left = <>
    <HudPanel title="水库水位与汛限" icon="list" flex={1.15} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={resItems} empty="暂无水库" onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title="合计入 / 出库（48h + 推演 24h）" icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {trendO ? (trend.length ? <Chart option={trendO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <HudPanel title="水库规模构成" icon="layers" flex={0.6} bodyStyle={{ padding: 4 }}>
      {scaleO ? (scales.length ? <Chart option={scaleO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={cur ? `${cur.name} · 水位与出入库过程` : '水位与出入库过程'} icon="chart" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={ser.data && <span className="sup-ext">正常蓄水位 {fmt(ser.data.reservoir?.normal, 2)} m</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无水库</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
    <HudPanel title="闸站泵站运行" icon="pump" flex={1.15} ext={<span className="sup-ext">内河/控制水位 m</span>}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudAlertList items={gateItems} empty="暂无闸站泵站" onItem={a => a.lat && a.lng && m.flyTo([a.lng, a.lat])}
          deep={{ to: '/biz/equip/ledger', params: { kind: 'gate' }, text: '去业务系统查看闸站泵站台账' }} />}
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row">
        <label><input type="checkbox" checked={on.res} onChange={e => setOn(x => ({ ...x, res: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />水库</span></label>
        <label><input type="checkbox" checked={on.gate} onChange={e => setOn(x => ({ ...x, gate: e.target.checked }))} /><span className="sup-lg"><i style={{ background: SUP_C.primary }} />闸站泵站</span></label>
      </div>
      <div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常/运行</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />临近汛限/检修/超汛限</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超设计/故障</span>
        <span className="sup-lg"><i style={{ background: SUP_C.muted }} />备用</span>
      </div>
      <div className="row sup-mute">水库三维柱：柱高 = 蓄水率 · 颜色 = 状态 · 点击水库查看详情</div>
      <div className="row sup-mute">闸泵 <b className="num" style={{ color: SUP_C.aqua }}>{k.running ?? '--'}</b>/{k.gates ?? '--'} 运行 · 机组 {k.unitsOn ?? '--'}/{k.units ?? '--'} · 抽排 {fmt(k.pump, 1)} m³/s
        {k.fault ? <HudTag c="red">故障 {k.fault}</HudTag> : null}</div>
    </SupFloat>
    {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.code || ''} · ${cur.scale || ''} · ${cur.unit || ''}`} color={HYD_STATE_C[cur.state] || SUP_C.primary}
      onClose={() => setPop(false)} rows={[
        ['状态', cur.state, HYD_STATE_C[cur.state]],
        ['库水位 / 汛限', `${fmt(cur.level, 2)} / ${fmt(cur.floodLimit, 2)} m`],
        ['距汛限', `${cur.gap > 0 ? '+' : ''}${fmt(cur.gap, 2)} m`, cur.gap > 0 ? SUP_C.orange : undefined],
        ['蓄水 / 库容', `${fmt(cur.storage, 0)} / ${fmt(cur.capacity, 0)} 万m³`],
        ['蓄水率', fmt(cur.rate, 1) + '%'],
        ['入库 / 出库', `${fmt(cur.inflow, 1)} / ${fmt(cur.outflow, 1)} m³/s`],
      ]}
      foot={<HudDeepLink to="/biz/equip/ledger" params={{ id: cur.id }}>去业务系统查看水库台账</HudDeepLink>} />}
  </SupStage3D>
}
