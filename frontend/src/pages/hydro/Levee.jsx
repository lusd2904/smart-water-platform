// 堤防河湖（T23 C4：A 范式·瘦身）：全屏堤防河湖一张图（颜色=水位状态，点击堤段看气泡）+ 顶部 5 KPI
// 左栏：堤段水位清单（距警戒）/ 单段水位过程（72h + 预报 24h）；右栏：险情台账（只读）/ 近 30 日险情发现
// T22-2：险情上报 → 处置 → 销号在业务系统 › 安全应急 › 堤防险情办理（/biz/safety/levee），此处只读 + 深链
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  SupStage, SupFloat, SupPop, useSupMap, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, usePerm, supStatusTag, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supTs,
} from '../supply/common'
import { HYD_STATE_C, hydStateTag, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

export const HYD_HAZ_ST = { reported: ['yellow', '已上报'], handling: ['orange', '处置中'], closed: ['gray', '已销号'] }
const GRADE_LV = { 重大: 1, 较大: 2, 一般: 3 }
const STATE_LV = { 超保证: 1, 超设计: 1, 超警戒: 2, 接近警戒: 3 }
const SEVERE = ['管涌', '滑坡', '漫溢']

export default function Levee() {
  const ov = useApi(() => hydApi.levee(), [])
  const perm = usePerm(hydApi.perm)
  const caps = perm.caps || {}
  const canBiz = caps.hazReport || caps.hazHandle || caps.hazClose
  const d = ov.data
  const k = d?.kpi || {}
  const ls = d?.levees || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const cur = ls.find(x => x.id === sel) || ls[0]
  const ser = useApi(() => cur ? hydApi.leveeSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const [st, setSt] = useState('open')
  const hz = useApi(() => hydApi.hazards({ page: 1, size: 8, status: st }), [st])
  const pick = id => { setSel(id); setPop(true) }

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    ls.forEach(l => {
      if (!l.lat || !l.lng || !l.lat2 || !l.lng2) return
      const c = HYD_STATE_C[l.state] || SUP_C.ok
      const on = l.id === cur?.id
      if (on) L.polyline([[l.lat, l.lng], [l.lat2, l.lng2]], { color: '#fff', weight: 10, opacity: 0.35 }).addTo(g)
      const p = L.polyline([[l.lat, l.lng], [l.lat2, l.lng2]], { color: c, weight: on ? 6 : 4, opacity: 0.95 })
      supTip(p, `<b>${l.name}</b>（${l.grade} 级 · ${fmt(l.lengthKm, 1)} km）· ${l.state}<br/>水位 ${fmt(l.level, 2)} m · 警戒 ${fmt(l.warn, 2)} · 保证 ${fmt(l.guard, 2)}<br/>险工险段 ${l.riskPoints} 处 · 未销号险情 ${l.open} 起 · 最近巡查 ${l.lastPatrol}`)
      p.on('click', () => pick(l.id)).addTo(g)
      if (l.open > 0) L.circleMarker([(l.lat + l.lat2) / 2, (l.lng + l.lng2) / 2], { radius: 5, color: SUP_C.danger, weight: 2, fillColor: SUP_C.danger, fillOpacity: 0.8, interactive: false }).addTo(g)
    })
  }, [d, cur?.id])
  useSupFit(map, ls.flatMap(l => [[l.lat, l.lng], [l.lat2, l.lng2]]), d && 'ok', true)

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const l = s.levee
    return {
      grid: { left: 48, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: v => Math.floor((Math.min(v.min, l.baseLv) - 0.2) * 10) / 10, max: v => Math.ceil((Math.max(v.max, l.guard) + 0.15) * 10) / 10 }),
        supValAxis('雨量 mm', { position: 'right', splitLine: { show: false }, scale: false, inverse: true, max: v => Math.max(10, Math.ceil(v.max * 2.5)) })],
      series: [
        supLine('河湖水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          markLine: hydMarks([['yAxis', l.warn, '警戒 ' + fmt(l.warn, 2), SUP_C.warn], ['yAxis', l.guard, '保证 ' + fmt(l.guard, 2), SUP_C.danger], hydNowMark(hydNow(s.series))]),
        }),
        supBar('雨量', s.series.map(x => [x.ts, x.rain]), 'rgba(56,189,248,.55)', { yAxisIndex: 1, barMaxWidth: 5 }),
      ],
    }
  }, [ser.data])

  const daily = d?.daily || []
  const dailyO = useMemo(() => d && {
    grid: { left: 30, right: 8, top: 16, bottom: 22 }, tooltip: { trigger: 'axis' }, legend: { show: false },
    xAxis: supCatAxis(daily.map(x => x.date)), yAxis: supValAxis('', { scale: false, minInterval: 1 }),
    series: [supBar('发现险情', daily.map(x => x.n), SUP_C.orange, { barMaxWidth: 8 })],
  }, [d])

  const leveeItems = d && ls.map(l => ({
    id: l.id, lv: STATE_LV[l.state] || 4, tag: hydStateTag(l.state),
    title: `${l.name} · 水位 ${fmt(l.level, 2)} m · 距警戒 ${l.gap > 0 ? '+' : ''}${fmt(l.gap, 2)}${l.open ? ` · 险情 ${l.open}` : ''}`,
    time: `巡查 ${l.patrolDays ?? '--'} 天前`,
  }))
  const hzItems = hz.data && (hz.data.list || []).map(r => ({
    id: r.id, lv: GRADE_LV[r.grade] || 3, status: r.status, leveeId: r.leveeId,
    tag: <HudTag c={SEVERE.includes(r.kind) ? 'red' : 'orange'}>{r.kind}</HudTag>,
    title: `${r.leveeName} ${r.location || ''} · ${r.grade || ''} · ${r.code}`, time: supTs(r.createdAt),
  }))

  const kpis = <HudKpis>
    <SupKpi k="堤防" icon="shield" v={k.levees} unit="段" sub={`堤线 ${k.length != null ? fmt(k.length, 1) : '--'} km`} />
    <SupKpi k="超警戒" icon="alert" v={k.overWarn} unit="段" c={k.overWarn ? SUP_C.orange : SUP_C.ok} glow={k.overWarn ? 'warn' : undefined} />
    <SupKpi k="超保证" icon="flag" v={k.overGuard} unit="段" c={k.overGuard ? SUP_C.danger : SUP_C.ok} glow={k.overGuard ? 'danger' : undefined} />
    <SupKpi k="未销号险情" icon="clipboard" v={k.open} unit="起" c={k.open ? SUP_C.warn : SUP_C.ok} sub={`险工险段 ${k.risk ?? '--'} 处`} glow={k.open ? 'warn' : undefined} />
    <SupKpi k="巡查超期" icon="clock" v={k.overdue} unit="段" c={k.overdue ? SUP_C.warn : SUP_C.ok} sub="超过 7 天未巡查" />
  </HudKpis>

  const left = <>
    <HudPanel title="堤段水位（距警戒）" icon="list" flex={1.1} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={leveeItems} empty="暂无堤段" onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 水位过程` : '水位过程'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={ser.data && <span className="sup-ext">{ser.data.levee?.river} · 堤顶 {fmt(ser.data.levee?.crest, 2)} m</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无堤段</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="险情台账（只读）" icon="clipboard" flex={1.3}
      ext={<SupSeg value={st} onChange={setSt} options={[['open', '未销号'], ['reported', '已上报'], ['handling', '处置中'], ['closed', '已销号'], ['', '全部']]} />}>
      {hz.error ? <div className="hud-empty">{hz.error}</div>
        : <HudAlertList items={hzItems} empty="暂无险情" act={a => supStatusTag(HYD_HAZ_ST, a.status)} onItem={a => a.leveeId && pick(a.leveeId)}
          deep={{ to: '/biz/safety/levee', params: { status: st }, text: canBiz ? '去业务系统上报 / 处置险情' : '去业务系统查看堤防险情' }} />}
    </HudPanel>
    <HudPanel title="近 30 日险情发现" icon="chart" flex={0.7} bodyStyle={{ padding: 4 }}>
      {dailyO ? (daily.length ? <Chart option={dailyO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
  </>

  return <SupStage mref={ref} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row">
        <span className="sup-lg"><i className="ln" style={{ background: SUP_C.ok }} />正常</span>
        <span className="sup-lg"><i className="ln" style={{ background: SUP_C.warn }} />接近警戒</span>
        <span className="sup-lg"><i className="ln" style={{ background: SUP_C.orange }} />超警戒</span>
        <span className="sup-lg"><i className="ln" style={{ background: SUP_C.danger }} />超保证</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />有未销号险情</span>
      </div>
      <div className="row sup-mute">点击堤段查看详情</div>
    </SupFloat>
    {pop && cur && <SupPop icon="shield" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''} · ${cur.grade} 级 · ${fmt(cur.lengthKm, 1)} km`} color={HYD_STATE_C[cur.state] || SUP_C.ok}
      onClose={() => setPop(false)} rows={[
        ['状态', cur.state, HYD_STATE_C[cur.state]],
        ['水位 / 警戒 / 保证', `${fmt(cur.level, 2)} / ${fmt(cur.warn, 2)} / ${fmt(cur.guard, 2)} m`],
        ['距警戒', `${cur.gap > 0 ? '+' : ''}${fmt(cur.gap, 2)} m`, cur.gap > 0 ? SUP_C.orange : undefined],
        ['险工险段 · 未销号险情', `${cur.riskPoints ?? '--'} 处 · ${cur.open ?? 0} 起`, cur.open ? SUP_C.danger : undefined],
        ['最近巡查', `${cur.lastPatrol || '--'}（${cur.patrolDays ?? '--'} 天前）`, cur.patrolDays > 7 ? SUP_C.warn : undefined],
      ]}
      foot={<HudDeepLink to="/biz/safety/levee" params={{ id: cur.id, leveeId: cur.id }}>{canBiz ? '去业务系统上报 / 处置险情' : '去业务系统查看堤防险情'}</HudDeepLink>} />}
  </SupStage>
}
