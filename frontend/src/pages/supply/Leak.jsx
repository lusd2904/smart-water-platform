// 管网漏损（T23 C4：A 范式·瘦身）：全屏 DMA 分区图（颜色=产销差、半径=昨日供水，点击看气泡）+ 顶部 5 KPI
// 左栏：入口流量与压力 48h / 近 30 日产销差与 MNF / 漏损工单（只读）；右栏：DMA 产销差排行 / AI 夜间流量研判（采纳 → 发起听漏工单）
// T22-3：工单确认/驳回/抢修/修复/核销在业务系统「工单任务 › 漏损工单」(/biz/order/leak)，此处只读 + 深链
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；DMA 接口只有分区中心点、无边界，故以中心点生成示意柱体（非分区边界），柱高 = 产销差率
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudRankBar, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupFloat, SupPop, SUP_C,
  SupKpi, SupSeg, SupAi, SupRole, usePerm, useSupToast, supStatusTag, supNrwColor, SUP_LEGEND, supGrad,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supTs,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

export const SUP_LEAK_ST = { pending: ['yellow', '待确认'], confirmed: ['blue', '已确认'], repairing: ['orange', '抢修中'], done: ['green', '已修复·待核销'], closed: ['gray', '已核销'], rejected: ['red', '已驳回'] }
const nrwCls = v => v > 18 ? 'danger' : v > 12 ? 'warn' : 'ok'
const KIND_LV = { 爆管: 1, 明漏: 2 }
const KIND_C = { 爆管: 'red', 明漏: 'orange' }
// DMA 示意柱体：半径 = 昨日供水量，柱高 = 产销差率（%）× 系数
const dmaRadius = supply => 450 + Math.min(1300, Math.sqrt(supply || 0) * 6)
const DMA_H_PER_PCT = 90

export default function Leak() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => supApi.leak(), [ver])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}
  const d = ov.data
  const k = d?.kpi || {}
  const dmas = d?.dmas || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const cur = dmas.find(x => x.id === sel) || dmas[0]
  const det = useApi(() => cur ? supApi.dma(cur.id) : Promise.resolve(null), [cur?.id, ver])
  const [st, setSt] = useState('open')
  const orders = useApi(() => supApi.leakOrders({ page: 1, size: 8, status: st }), [st, ver])
  const [busy, setBusy] = useState(false)
  const [toast, say] = useSupToast()
  const dt = det.data
  const open = (d?.orderStatus || []).filter(x => ['pending', 'confirmed', 'repairing'].includes(x.k)).reduce((a, b) => a + b.n, 0)
  const pick = id => { setSel(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  // 采纳 AI 建议：按夜间流量研判结果发起听漏工单（写入后需人工确认）
  const create = () => {
    const s = dt?.ai?.suggest
    if (!s || busy) return
    setBusy(true)
    supApi.leakCreate({ dmaId: dt.dma.id, kind: s.kind, loss: s.loss, source: s.source, remark: 'AI 夜间流量研判生成' })
      .then(o => { say(`已发起漏损工单 ${o.code}，待确认`); setSt('open'); setVer(v => v + 1) })
      .catch(e => say('发起失败：' + e.message, true)).finally(() => setBusy(false))
  }

  // ===== 地图：DMA 示意柱（颜色=产销差，半径=昨日供水，柱高=产销差率），点击选中 =====
  const m = useSupMap3D({ zoom: 11 })
  const { map, ml, ready } = m

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml
  useEffect(() => {
    if (!ready || !map || !ml) return
    addExtrusionLayer(map, 'leak-dma', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.6 })
    // 选中高亮：圆点图层无选中态，另起一层只放选中分区的白色描边环（填充透明）
    addPointLayer(map, 'leak-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    const off = bindInteraction(map, ml, ['leak-dma'], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b><br/>产销差 ${escapeHtml(fmt(+p.nrw, 1))}% · MNF ${escapeHtml(fmt(+p.mnf, 0))} m³/h<br/>昨日供水 ${escapeHtml(fmt(+p.supply, 0))} m³<br/><span style="opacity:.7">柱体位于分区中心，为示意，非分区边界</span>`
      },
      onClick: f => { const id = f.properties?.id; if (id != null) pickRef.current(typeof id === 'string' && /^\d+$/.test(id) ? Number(id) : id) },
    })
    return () => off()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map) return
    const ok = dmas.filter(p => p.lat && p.lng)
    setData(map, 'leak-dma', fc(ok.map(p => circlePolygon(p.lng, p.lat, dmaRadius(p.supply),
      { id: p.id, name: p.name, nrw: p.nrw, mnf: p.mnf, supply: p.supply, color: supNrwColor(p.nrw), h: (p.nrw || 0) * DMA_H_PER_PCT }))))
  }, [ready, map, d])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'leak-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: 16 })] : []))
  }, [ready, map, d, cur?.id])

  useSupFit3D(m, dmas.map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const flowO = useMemo(() => dt && {
    grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/h', { scale: false }), supValAxis('MPa', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('入口流量', dt.flow.map(r => [r.ts, r.flow]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191', 0.3) },
        markLine: supLimit(dt.nightLegit, '合法夜间用水 ' + fmt(dt.nightLegit, 1), SUP_C.ok) }),
      supLine('平均压力', dt.flow.map(r => [r.ts, r.press]), SUP_C.ai, { yAxisIndex: 1, lineStyle: { color: SUP_C.ai, width: 1.5 } }),
    ],
  }, [dt])

  const dayO = useMemo(() => dt && {
    grid: { left: 40, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(dt.days.map(x => x.date)),
    yAxis: [supValAxis('%'), supValAxis('MNF m³/h', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('产销差率', dt.days.map(x => ({ value: x.nrw, itemStyle: { color: supNrwColor(x.nrw), borderRadius: [3, 3, 0, 0] } })), SUP_C.primary, { barMaxWidth: 8 }),
      supLine('夜间最小流量', dt.days.map(x => x.mnf), SUP_C.orange, { yAxisIndex: 1 }),
    ],
  }, [dt])

  const loading = (q, t = '加载中…') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const rank = d && dmas.map(x => ({ id: x.id, name: x.name, v: x.nrw, c: nrwCls(x.nrw) }))
  const orderItems = orders.data && (orders.data.list || []).map(r => ({
    id: r.id, lv: KIND_LV[r.kind] || 3, tag: <HudTag c={KIND_C[r.kind] || 'cyan'}>{r.kind}</HudTag>,
    title: `${r.dmaName} · ${fmt(r.loss, 1)} m³/h · ${r.code}`, time: supTs(r.createdAt), status: r.status,
  }))

  const kpis = <HudKpis>
    <SupKpi k="综合产销差" icon="trendUp" v={k.nrw != null ? fmt(k.nrw, 2) : null} unit="%" c={k.nrw != null ? supNrwColor(k.nrw) : undefined}
      sub="昨日 · ≤12% 达标" glow={k.nrw > 18 ? 'danger' : k.nrw > 12 ? 'warn' : undefined} />
    <SupKpi k="DMA 分区" icon="grid" v={k.dmas} unit="个" sub={`高漏损(>15%) ${k.high ?? '--'} 个`} />
    <SupKpi k="日漏失水量" icon="pipe" v={k.leakDay != null ? fmt(k.leakDay, 0) : null} unit="m³" c={SUP_C.orange} />
    <SupKpi k="昨日供水" icon="drop" v={k.supplyY != null ? fmt(k.supplyY, 2) : null} unit="万m³" />
    <SupKpi k="在办漏损工单" icon="wrench" v={d ? open : null} unit="单" c={open ? SUP_C.warn : SUP_C.ok} sub="待确认 / 已确认 / 抢修中" glow={open ? 'warn' : undefined} />
  </HudKpis>

  const left = <>
    <HudPanel title={cur ? `${cur.name} · 入口流量与压力（48h）` : '入口流量与压力（48h）'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {flowO ? <Chart option={flowO} /> : loading(det)}
    </HudPanel>
    <HudPanel title="近 30 日产销差 / 夜间最小流量" icon="chart" flex={0.9} bodyStyle={{ padding: '6px 8px' }}>
      {dayO ? <Chart option={dayO} /> : loading(det)}
    </HudPanel>
    <HudPanel title="漏损工单（只读）" icon="clipboard" flex={1.05}
      ext={<SupSeg value={st} onChange={setSt} options={[['open', '在办'], ['pending', '待确认'], ['repairing', '抢修中'], ['', '全部']]} />}>
      {orders.error ? <div className="hud-empty">{orders.error}</div>
        : <HudAlertList items={orderItems} empty="暂无工单" act={a => supStatusTag(SUP_LEAK_ST, a.status)}
          deep={{ to: '/biz/order/leak', params: { status: st }, text: '去业务系统办理漏损工单' }} />}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="DMA 产销差排行" icon="list" ext={<SupRole perm={perm} />} flex={1}>
      <HudRankBar items={rank} unit="%" n={1} avg limit={12} onItem={x => pick(x.id)} empty="暂无分区数据" />
    </HudPanel>
    <HudPanel title="夜间流量研判" ai flex="none" bodyStyle={{ padding: '10px 12px' }}>
      {!dt ? loading(det, '研判中…') : <SupAi ai={dt.ai} title="苏水智脑"
        extra={dt.ai?.suggest && <>
          {caps.leakCreate
            ? <button className="hud-btn ai sm" disabled={busy} onClick={create}>{busy ? '提交中…' : `采纳 · 发起听漏工单（${fmt(dt.ai.suggest.loss, 1)} m³/h）`}</button>
            : <span className="sup-hint">当前角色（{perm.levelName || '--'}）无发起工单权限</span>}
          <span className="sup-mute">写入后需人工确认</span></>} />}
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={left} right={right}>
    {toast}
    <SupFloat pos="tl">
      <div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />产销差 ≤12%</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />12–18%</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />&gt;18%</span>
      </div>
      <div className="row sup-mute">DMA 柱体（分区中心示意）：半径 = 昨日供水 · 柱高 / 颜色 = 产销差 · 点击分区查看详情</div>
    </SupFloat>
    {pop && cur && <SupPop icon="grid" title={cur.name} sub={`${cur.unit || cur.code || ''} · 产销差 ${fmt(cur.nrw, 1)}%`} color={supNrwColor(cur.nrw)}
      onClose={() => setPop(false)} rows={[
        ['产销差率', fmt(cur.nrw, 2) + '%', supNrwColor(cur.nrw)],
        ['夜间最小流量', fmt(cur.mnf, 1) + ' m³/h'],
        ['MNF / 平均时流量', cur.mnfRatio != null ? fmt(cur.mnfRatio, 1) + '%' : '--'],
        ['昨日供水 / 售水', `${fmt(cur.supply, 0)} / ${fmt(cur.sales, 0)} m³`],
        ['用户 · 管长', `${fmt(cur.users, 0)} 户 · ${fmt(cur.pipeKm, 1)} km`],
      ]}
      foot={<HudDeepLink to="/biz/order/leak" params={{ id: cur.id, dmaId: cur.id }}>去业务系统派发漏损工单</HudDeepLink>} />}
  </SupStage3D>
}
