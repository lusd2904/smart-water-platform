// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演 / 水库规模构成；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// 水库、闸站台账深链业务系统（/biz/equip/ledger）
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  SupStage, SupFloat, SupPop, useSupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupRole, usePerm, SUP_C, SUP_LEGEND, supGrad,
  supTimeAxis, supValAxis, supLine, supPie,
} from '../supply/common'
import { HYD_STATE_C, hydStateTag, hydStateCls, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

const CLS_LV = { bad: 1, fault: 1, warn: 2, offline: 3 }
const lvOf = s => CLS_LV[hydStateCls(s)] || 4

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

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    if (on.res) res.forEach(r => {
      if (!r.lat || !r.lng) return
      const m = L.marker([r.lat, r.lng], { icon: supIcon('hyd-res ' + hydStateCls(r.state) + (r.id === cur?.id ? ' sel' : ''), 15), zIndexOffset: 300 })
      supTip(m, `<b>${r.name}</b>（${r.scale}）· ${r.state}<br/>水位 ${fmt(r.level, 2)} m · 汛限 ${fmt(r.floodLimit, 2)} m<br/>蓄水 ${fmt(r.storage, 0)} / ${fmt(r.capacity, 0)} 万m³<br/>入库 ${fmt(r.inflow, 1)} · 出库 ${fmt(r.outflow, 1)} m³/s`)
      m.on('click', () => pick(r.id)).addTo(g)
    })
    if (on.gate) gates.forEach(x => {
      if (!x.lat || !x.lng) return
      supTip(L.marker([x.lat, x.lng], { icon: supIcon('hyd-gate ' + hydStateCls(x.state), 11) }),
        `<b>${x.name}</b> · ${x.state}<br/>${x.river} · 开${x.kind === '节制闸' ? '孔' : '机'} ${x.on}/${x.units}<br/>内河 ${fmt(x.inner, 2)} m（控制 ${fmt(x.target, 2)}）· 外河 ${fmt(x.outer, 2)} m<br/>流量 ${fmt(x.flow, 1)} m³/s`).addTo(g)
    })
  }, [d, on, cur?.id])
  useSupFit(map, [...res, ...gates].map(p => [p.lat, p.lng]), d && 'ok', true)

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
        : <HudAlertList items={gateItems} empty="暂无闸站泵站" onItem={a => a.lat && a.lng && map?.panTo?.([a.lat, a.lng])}
          deep={{ to: '/biz/equip/ledger', params: { kind: 'gate' }, text: '去业务系统查看闸站泵站台账' }} />}
    </HudPanel>
  </>

  return <SupStage mref={ref} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row">
        <label><input type="checkbox" checked={on.res} onChange={e => setOn(x => ({ ...x, res: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />水库</span></label>
        <label><input type="checkbox" checked={on.gate} onChange={e => setOn(x => ({ ...x, gate: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: SUP_C.primary }} />闸站泵站</span></label>
      </div>
      <div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常/运行</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />临近汛限/检修/超汛限</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超设计/故障</span>
        <span className="sup-lg"><i style={{ background: SUP_C.muted }} />备用</span>
      </div>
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
  </SupStage>
}
