import { t29supfScalar, t29supfReadingText } from './t29supf'
import { T29supfMeta } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi, T29supfKv as HudKv } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 管网漏损与压力控制（T25）：
// S04 CJJ 92(RWL/RBL/四项修正/一级10%二级12%) + S05 MNF扣除合法用水 + S11/X03 水平衡瀑布图 +
// X45 五级分区(二级宜<200m³/h) + S06 压力分区与爆管关阀只读分析 + X48 大口径流量压力监测
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudRankBar, HudAlertList, HudTag, HudDeepLink, HudStage } from '../../components/hud'
import {
  addExtrusionLayer, addLineLayer, addPointLayer, bindInteraction,
  circlePolygon, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupAi, SupRole, usePerm, useSupToast, supStatusTag, supNrwColor, SUP_LEGEND, supGrad,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supTs, SUP_C, SUP_KPI_H,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

const STORM_TIERS = [
  { tier: 1, key: 'clear', label: '1档·晴天基准', rainMmH: 0, durationH: 0, tag: 'green', turb: '1.0× 常规', flush: '24h 常规', peak: '常规稳压', rural: '常规巡检' },
  { tier: 2, key: 'light', label: '2档·小雨关注', rainMmH: 10, durationH: 1.0, tag: 'cyan', turb: '1.35× 预升投药', flush: '20h 预加速', peak: '末梢稳压 +0.01MPa', rural: '取水口拦截巡检' },
  { tier: 3, key: 'moderate', label: '3档·中雨警戒', rainMmH: 18, durationH: 1.5, tag: 'blue', turb: '1.85× 强化混凝', flush: '16h 反冲加密', peak: '清水池预蓄削峰 12%', rural: '村镇加氯 +15%' },
  { tier: 4, key: 'heavy', label: '4档·大雨响应', rainMmH: 38, durationH: 2.5, tag: 'yellow', turb: '2.60× 高浊拦截', flush: '12h 双倍反冲', peak: '高需水削峰调压 22%', rural: '山溪浅井防浊溢流' },
  { tier: 5, key: 'storm', label: '5档·暴雨应急', rainMmH: 50, durationH: 3.0, tag: 'orange', turb: '3.40× 应急投加', flush: '9h 轮冲加速', peak: '削峰 32%·备源待命', rural: '联村转供+强消毒' },
  { tier: 6, key: 'extreme', label: '6档·特大暴雨', rainMmH: 90, durationH: 4.5, tag: 'red', turb: '4.50× 极限降浊', flush: '6h 极速反冲', peak: '全链削峰 42%·切备源', rural: '村镇封源防汛保供' },
]
const resolveStormTier = (rainMmH = 0) => {
  const r = Number(rainMmH) || 0
  if (r <= 0) return STORM_TIERS[0]
  if (r < 15) return STORM_TIERS[1]
  if (r < 30) return STORM_TIERS[2]
  if (r < 45) return STORM_TIERS[3]
  if (r < 70) return STORM_TIERS[4]
  return STORM_TIERS[5]
}

const DmaLeak3D = lazy(() => import('./dma3d/DmaLeak3D'))
const HglProfileCard = lazy(() => import('./HglProfileCard'))
const EMPTY_PIPE_LIST = Object.freeze([])

export const SUP_LEAK_ST = { pending: ['yellow', '待确认'], confirmed: ['blue', '已确认'], repairing: ['orange', '抢修中'], done: ['green', '已修复·待核销'], closed: ['gray', '已核销'], rejected: ['red', '已驳回'] }
const rblCls = v => v == null ? 'muted' : v > 12 ? 'danger' : v > 10 ? 'warn' : 'ok'
const rblColor = v => v == null ? SUP_C.muted : v > 12 ? SUP_C.danger : v > 10 ? SUP_C.warn : SUP_C.ok
const t29supfDailyText = (value, digits, unit = '') => value == null ? '缺测（未接入同日计量）' : fmt(value, digits) + unit
const DMA_FILTERS = [
  ['all', '全部'],
  ['mnf', 'MNF超限'],
  ['ili', 'ILI>3重点'],
  ['cjj', 'CJJ超标'],
]
const csvCell = value => {
  const text = value == null ? '' : String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}
const csvNum = (value, digits) => {
  if (value == null || typeof value === 'boolean' || value === '') return ''
  const num = Number(value)
  return Number.isFinite(num) ? num.toFixed(digits) : ''
}
const dmaStatusText = (dma, leg) => {
  const ili = dma.ili ?? leg?.ili
  const flags = []
  if (dma.mnfOver) flags.push('MNF超限')
  if (dma.rbl != null && Number(dma.rbl) > 12) flags.push('CJJ二级超标')
  else if (dma.rbl != null && Number(dma.rbl) > 10) flags.push('CJJ一级超标')
  if (ili != null && Number(ili) > 3) flags.push('ILI>3重点')
  if (flags.length) return flags.join(' / ')
  if (dma.rbl == null && dma.mnf == null && ili == null) return '缺测'
  return dma.cjjGrade && dma.cjjGrade !== '--' ? `正常(${dma.cjjGrade}级)` : '正常'
}
const downloadCsv = (filename, headers, rows) => {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const KIND_LV = { 爆管: 1, 明漏: 2 }
const KIND_C = { 爆管: 'red', 明漏: 'orange' }
const dmaRadius = supply => 420 + Math.min(1100, Math.sqrt(supply || 0) * 5.2)
const pathMidpoint = path => {
  if (!Array.isArray(path) || path.length < 2) return null
  const points = path.filter(p => Array.isArray(p) && Number.isFinite(Number(p[0])) && Number.isFinite(Number(p[1])))
  if (points.length < 2) return null
  const lengths = points.slice(1).map((p, i) => Math.hypot(Number(p[0]) - Number(points[i][0]), Number(p[1]) - Number(points[i][1])))
  const total = lengths.reduce((sum, length) => sum + length, 0)
  if (!total) return [Number(points[0][0]), Number(points[0][1])]
  let remaining = total / 2
  for (let i = 0; i < lengths.length; i++) {
    if (remaining <= lengths[i]) {
      const ratio = remaining / lengths[i]
      return [Number(points[i][0]) + (Number(points[i + 1][0]) - Number(points[i][0])) * ratio, Number(points[i][1]) + (Number(points[i + 1][1]) - Number(points[i][1])) * ratio]
    }
    remaining -= lengths[i]
  }
  return [Number(points[points.length - 1][0]), Number(points[points.length - 1][1])]
}

export default function Leak() {
  const location = useLocation()
  const { search } = location
  const navigate = useNavigate()
  const initView = new URLSearchParams(search).get('view') === 'network' ? 'network' : 'cjj92'
  const [ver, setVer] = useState(0)
  const [view, setView] = useState(initView) // cjj92 | network
  const [scene, setScene] = useState('gis') // gis | dma3d
  useEffect(() => {
    const q = new URLSearchParams(search).get('view')
    if (q === 'network' || q === 'cjj92') setView(q)
  }, [search])

  const ov = useApi(() => supApi.leak(), [ver])
  const cjj = useApi(() => supApi.leakCjj92(), [ver])
  const net = useApi(() => supApi.network(), [ver])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}

  const d = ov.data
  const cd = cjj.data
  const nd = net.data
  const summary = cd?.summary || {}
  const cjjDmas = cd?.dmas || []
  const legDmas = d?.dmas || []

  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [pipeSel, setPipeSel] = useState(null)
  const [profileTarget, setProfileTarget] = useState(null)
  const [lchart, setLchart] = useState('waterfall') // waterfall | flow | day
  const [rtab, setRtab] = useState('rank') // rank | tree
  const [dmaFilter, setDmaFilter] = useState('all') // all | mnf | ili | cjj
  const [dmaQuery, setDmaQuery] = useState('')
  const [st, setSt] = useState('open')
  const [showDma, setShowDma] = useState(true)
  const [showPipe, setShowPipe] = useState(true)
  const [showValve, setShowValve] = useState(true)
  const [busy, setBusy] = useState(false)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })
  const [toast, say] = useSupToast()

  const cur = cjjDmas.find(x => x.id === sel) || cjjDmas.find(x => x.mnfOver || (x.rbl != null && x.rbl > 12)) || cjjDmas[0] || legDmas[0]
  const [deepLink, setDeepLink] = useState(null)
  useEffect(() => {
    const params = new URLSearchParams(search)
    const dmaId = params.get('dmaId'), pipeId = params.get('pipeId'), id = dmaId || pipeId
    if (!id) { setDeepLink(null); return }
    const entity = dmaId ? cjjDmas.find(x => String(x.id) === dmaId) : (nd?.pipes || []).find(x => String(x.id) === pipeId)
    if (!entity) return
    setDeepLink({ key: dmaId ? 'dmaId' : 'pipeId', name: entity.name || entity.code || id })
    if (dmaId) { setSel(entity.id); setPop(true); setProfileTarget({ dmaId: entity.id, name: entity.name }) }
    else { setPipeSel(entity.id); setProfileTarget({ pipeId: entity.id, name: entity.name }); setView('network') }
  }, [search, cjjDmas, nd?.pipes])
  const clearDeepLink = () => { navigate(location.pathname, { replace: true }); setDeepLink(null); setSel(null); setPipeSel(null); setProfileTarget(null); setPop(false) }
  const dmaPipes = useMemo(() => {
    const pipes = nd?.pipes || EMPTY_PIPE_LIST
    const local = pipes.filter(p => String(p.dmaId) === String(cur?.id))
    return local.length ? local : pipes
  }, [nd?.pipes, cur?.id])
  const det = useApi(() => cur ? supApi.dma(cur.id) : Promise.resolve(null), [cur?.id, ver])
  const orders = useApi(() => supApi.leakOrders({ page: 1, size: 6, status: st }), [st, ver])
  const burstQuery = useApi(() => supApi.burstAnalysis(pipeSel), [pipeSel])
  const burst = { ...burstQuery, data: pipeSel != null && String(burstQuery.data?.pipe?.id) !== String(pipeSel) ? null : burstQuery.data }

  const dt = det.data
  const open = (d?.orderStatus || []).filter(x => ['pending', 'confirmed', 'repairing'].includes(x.k)).reduce((a, b) => a + b.n, 0)
  const pick = id => { setSel(id); setPop(true); const dma = cjjDmas.find(x => String(x.id) === String(id)); if (dma) setProfileTarget({ dmaId: id, name: dma.name }) }
  const pickRef = useRef(pick); pickRef.current = pick
  const pickPipe = id => {
    setPipeSel(id)
    setProfileTarget({ pipeId: id, name: (nd?.pipes || []).find(p => String(p.id) === String(id))?.name })
    setView('network')
  }
  const pickPipeRef = useRef(pickPipe); pickPipeRef.current = pickPipe

  const create = () => {
    const s = dt?.ai?.suggest
    if (!s || busy) return
    setBusy(true)
    supApi.leakCreate({ dmaId: dt.dma.id, kind: s.kind, loss: s.loss, source: s.source, remark: 'AI 夜间流量研判生成' })
      .then(o => { say(`已发起漏损工单 ${o.code}，待确认`); setSt('open'); setVer(v => v + 1) })
      .catch(e => say('发起失败：' + e.message, true)).finally(() => setBusy(false))
  }

  // S11/X03 水平衡瀑布图
  const waterfallO = useMemo(() => {
    const wf = cd?.waterfall
    if (!wf?.length) return null
    const axisWan = value => value == null ? '' : fmt(Number(value), 1)
    return {
      animation: false,
      grid: { left: 56, right: 14, top: 26, bottom: 38 },
      tooltip: {
        trigger: 'axis', axisPointer: { type: 'shadow' },
        formatter: ps => {
          const item = ps.find(x => x.seriesName === '水量')
          return item ? `${item.name}：${fmt(item.data?.rawValue ?? Number(item.value) * 10000, 0)} m³/d` : ''
        },
      },
      xAxis: supCatAxis(wf.map(x => x.name), { rotate: 16, interval: 0 }),
      yAxis: supValAxis('万m³/d', { axisLabel: { color: '#7f9bb8', fontSize: 11, formatter: axisWan }, nameTextStyle: { color: '#7f9bb8', fontSize: 11 } }),
      series: [
        { name: '基座', type: 'bar', stack: 'wf', itemStyle: { color: 'transparent', borderColor: 'transparent' }, emphasis: { itemStyle: { color: 'transparent' } }, data: wf.map(x => x.base == null ? null : Number(x.base) / 10000) },
        { name: '水量', type: 'bar', stack: 'wf', barMaxWidth: 22, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 10, formatter: p => axisWan(p.value) },
          data: wf.map(x => ({
            value: x.value == null ? null : Number(x.value) / 10000,
            rawValue: x.value,
            itemStyle: {
              borderRadius: [3, 3, 0, 0],
              color: x.kind === 'real' || x.kind === 'remain' ? SUP_C.danger : x.kind === 'apparent' ? SUP_C.warn : x.kind === 'sales' ? SUP_C.ok : x.kind === 'free' ? SUP_C.aqua : SUP_C.primary,
            },
          })) },
      ],
      __hasData: wf.some(x => x.value != null),
    }
  }, [cd])

  const flowO = useMemo(() => dt && {
    grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/h', { scale: false }), supValAxis('MPa', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('入口流量', dt.flow.map(r => [r.ts, t29supfScalar(r, 'flow')]), SUP_C.aqua, {
        areaStyle: { color: supGrad('45,212,191', 0.3) },
        markLine: supLimit(cur?.nightLegitM3h ?? dt.nightLegit, '扣除合法夜间 ' + fmt(cur?.nightLegitM3h ?? dt.nightLegit, 1), SUP_C.ok),
      }),
      supLine('平均压力', dt.flow.map(r => [r.ts, t29supfScalar(r, 'press')]), SUP_C.ai, { yAxisIndex: 1, lineStyle: { color: SUP_C.ai, width: 1.5 } }),
    ],
  }, [dt, cur?.nightLegitM3h])

  const dayO = useMemo(() => dt && {
    grid: { left: 40, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(dt.days.map(x => x.date)),
    yAxis: [supValAxis('%'), supValAxis('MNF m³/h', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('产销差率', dt.days.map(x => ({ value: x.nrw, itemStyle: { color: supNrwColor(x.nrw), borderRadius: [3, 3, 0, 0] } })), SUP_C.primary, { barMaxWidth: 8 }),
      supLine('夜间最小流量', dt.days.map(x => x.mnf), SUP_C.orange, { yAxisIndex: 1 }),
    ],
  }, [dt])

  const loading = (q, t = q.loading ? '加载中…' : '暂无带来源的历史') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const legDmaMap = useMemo(() => new Map(legDmas.map(x => [String(x.id), x])), [legDmas])
  const dmaList = cjjDmas.length ? cjjDmas : legDmas
  const dmaCounts = useMemo(() => {
    let mnf = 0, ili = 0, cjjOver = 0
    for (const x of dmaList) {
      const leg = legDmaMap.get(String(x.id))
      const iliVal = x.ili ?? leg?.ili
      if (x.mnfOver) mnf++
      if (iliVal != null && Number(iliVal) > 3) ili++
      if (x.rbl != null && Number(x.rbl) > 10) cjjOver++
    }
    return { all: dmaList.length, mnf, ili, cjj: cjjOver }
  }, [dmaList, legDmaMap])
  const filteredDmas = useMemo(() => {
    const kw = dmaQuery.trim().toLowerCase()
    return dmaList.filter(x => {
      const leg = legDmaMap.get(String(x.id))
      const iliVal = x.ili ?? leg?.ili
      if (dmaFilter === 'mnf' && !x.mnfOver) return false
      if (dmaFilter === 'ili' && !(iliVal != null && Number(iliVal) > 3)) return false
      if (dmaFilter === 'cjj' && !(x.rbl != null && Number(x.rbl) > 10)) return false
      if (kw) {
        const name = String(x.name || leg?.name || '').toLowerCase()
        const code = String(x.code || leg?.code || '').toLowerCase()
        if (!name.includes(kw) && !code.includes(kw)) return false
      }
      return true
    })
  }, [dmaList, legDmaMap, dmaFilter, dmaQuery])
  const filteredZoneTree = useMemo(() => {
    const rows = cd?.zoneTree || []
    const kw = dmaQuery.trim().toLowerCase()
    const matched = kw ? rows.filter(n => String(n.name || '').toLowerCase().includes(kw) || String(n.code || '').toLowerCase().includes(kw)) : rows
    return matched.slice(0, 40)
  }, [cd?.zoneTree, dmaQuery])
  const exportDmaCsv = () => {
    if (!filteredDmas.length) { say('当前筛选条件下暂无可导出的 DMA 数据', true); return }
    const headers = ['分区编码', '分区名称', '供水量(m³/d)', '产销差率(%)', 'CJJ 92修正漏损率(%)', 'MNF(m³/h)', '合法夜间用水(m³/h)', '净暗漏量(m³/h)', 'ILI指数', '压力均值(MPa)', '状态']
    const rows = filteredDmas.map(x => {
      const leg = legDmaMap.get(String(x.id))
      const supply = x.supply ?? leg?.supply ?? x.registered
      const nrw = x.nrw ?? leg?.nrw
      const mnf = x.mnf ?? leg?.mnf
      const ili = x.ili ?? leg?.ili
      const press = t29supfScalar(x, 'press') ?? x.press ?? leg?.press
      return [
        x.code ?? leg?.code ?? '',
        x.name ?? leg?.name ?? '',
        csvNum(supply, 1),
        csvNum(nrw, 2),
        csvNum(x.rbl, 2),
        csvNum(mnf, 1),
        csvNum(x.nightLegitM3h, 1),
        csvNum(x.netLeakM3h, 1),
        csvNum(ili, 2),
        csvNum(press, 3),
        dmaStatusText(x, leg),
      ]
    })
    const day = new Date().toISOString().slice(0, 10)
    downloadCsv(`dma_water_balance_${day}.csv`, headers, rows)
    const filteredTag = dmaFilter !== 'all' || dmaQuery.trim() ? '（当前筛选）' : ''
    say(`已导出 ${rows.length} 条 DMA 水平衡 CSV${filteredTag}`)
  }
  const rank = filteredDmas.filter(x => x.rbl != null).sort((a, b) => Number(b.rbl) - Number(a.rbl)).map(x => ({ id: x.id, name: `${x.name}${x.mnfOver ? '(!)' : ''}`, v: x.rbl, c: rblCls(x.rbl) }))
  const rankRisk = useMemo(() => {
    const withIli = cjjDmas.filter(x => x.ili != null)
    const ili = withIli.length ? withIli.reduce((sum, x) => sum + Number(x.ili), 0) / withIli.length : null
    return { over: cjjDmas.filter(x => x.mnfOver).length, noise: cjjDmas.reduce((sum, x) => sum + (Number(x.noiseSuspects) || 0), 0), ili }
  }, [cjjDmas])
  const orderItems = orders.data && (orders.data.list || []).map(r => ({
    id: r.id, lv: KIND_LV[r.kind] || 3, tag: <HudTag c={KIND_C[r.kind] || 'cyan'}>{r.kind}</HudTag>,
    title: `${r.dmaName} · ${fmt(r.loss, 1)} m³/h · ${r.code}`, time: supTs(r.createdAt), status: r.status,
  }))

  const pzCols = [
    { k: 'zone', t: '压力分区' },
    { k: 'pipes', t: '管段', r: r => <span className="num">{r.pipes}</span> },
    { k: 'valves', t: '阀门', r: r => <span className="num">{r.valves}</span> },
    { k: 'avgPress', t: '均压', r: r => <span className="num">{fmt(r.avgPress, 3)}</span> },
    { k: 'pressRate', t: '合格率', r: r => <span className="num" style={{ color: r.pressRate == null ? SUP_C.muted : r.pressRate < 95 ? SUP_C.warn : SUP_C.ok }}>{fmt(r.pressRate, 1)}%</span> },
  ]
  const bmCols = [
    { k: 'name', t: '大口径监测(X48)', r: r => <span className="sup-ell" style={{ maxWidth: 130 }}>{r.name}</span> },
    { k: 'diameter', t: '管径', r: r => <span className="num">DN{r.diameter}</span> },
    { k: 'flowM3h', t: '流量', r: r => <span className="num">{fmt(r.flowM3h, 0)}</span> },
    { k: 'pressMPa', t: '压力', r: r => <span className="num" style={{ color: r.pressMPa == null ? SUP_C.muted : r.pressMPa < r.pressMinMPa ? SUP_C.danger : SUP_C.ok }}>{fmt(r.pressMPa, 3)}</span> },
  ]

  const kpis = <HudKpis>
    <SupKpi k={`CJJ 92 修正漏损率(${cd?.statYear || ''})`} icon="trendUp" v={summary.rblPct != null ? fmt(summary.rblPct, 2) : null} unit="%"
      c={summary.rblPct != null ? rblColor(summary.rblPct) : undefined}
      sub={`RWL ${fmt(summary.rwlPct, 1)}% − 修正 ${fmt(summary.corrTotalPct, 1)}% · ${summary.grade || '--'}级`} />
    <SupKpi k="综合产销差(口径对照)" icon="drop" v={summary.nrwPct != null ? fmt(summary.nrwPct, 2) : null} unit="%"
      sub={`真实漏失 ${fmt(summary.realLossM3d, 0)} m³/d · 产销差≠漏损`} />
    <SupKpi k="MNF 超阈分区(S05)" icon="activity" v={cd?.mnfSummary?.overCount} n={0} unit="个" c={cd?.mnfSummary?.overCount ? SUP_C.danger : SUP_C.ok}
      sub={`噪声预警 ${cd?.mnfSummary?.noiseSuspects ?? '--'} 处 · 扣合法夜间后`} glow={cd?.mnfSummary?.overCount ? 'danger' : undefined} />
    <HudGaugeKpi k="服务压力合格率(S06)" v={nd?.kpi?.pressRate} />
    <SupKpi k="在办漏损工单" icon="wrench" v={d ? open : null} unit="单" c={open ? SUP_C.warn : SUP_C.ok} sub="待确认 / 抢修中" glow={open ? 'warn' : undefined} />
  </HudKpis>

  const bd = burst.data
  const burstDmaIds = new Set([
    ...(bd?.affectedDmaIds || []), ...(bd?.affectedDMAIds || []), ...(bd?.affectedDmas || []).map(x => x?.id ?? x?.dmaId ?? x),
    ...(nd?.pipes || []).filter(p => (bd?.affectedPipeIds || []).some(id => String(id) === String(p.id)) || String(p.id) === String(bd?.pipe?.id)).map(p => p.dmaId),
  ].filter(x => x != null).map(String))
  const left = view === 'cjj92' ? <>
    <HudPanel title={lchart === 'waterfall' ? 'CJJ 92 水平衡瀑布图(S11/X03)' : lchart === 'flow' ? `${cur?.name || ''} · 48h流量与合法扣减` : '近 30 日产销差 / MNF'}
      icon="chart" flex={1.15} bodyStyle={{ padding: '6px 8px' }}
      ext={<SupSeg value={lchart} onChange={setLchart} options={[['waterfall', '水平衡瀑布'], ['flow', '48h/MNF'], ['day', '30日趋势']]} />}>
      {lchart === 'waterfall' && <>
        {cd?.correction && <div className="sup-mute" style={{ marginBottom: 4 }}>
          修正分项：抄表到户 {fmt(cd.correction.meter, 1)}% + 管长 {fmt(cd.correction.len, 1)}% + 压力 {fmt(cd.correction.press, 1)}% + 冻土 {fmt(cd.correction.frost, 1)}% = <b className="t-cyan">{fmt(cd.correction.total, 1)}%</b>
        </div>}
        <div style={{ flex: 1, minHeight: 0 }}>{waterfallO ? <Chart option={waterfallO} hasData={waterfallO.__hasData} /> : loading(cjj)}</div>
      </>}
      {lchart === 'flow' && (flowO ? <Chart option={flowO} /> : loading(det))}
      {lchart === 'day' && (dayO ? <Chart option={dayO} /> : loading(det))}
    </HudPanel>
    <HudPanel title="漏损工单（只读）" icon="clipboard" flex={0.95}
      ext={<SupSeg value={st} onChange={setSt} options={[['open', '在办'], ['pending', '待确认'], ['repairing', '抢修中'], ['', '全部']]} />}>
      {orders.error ? <div className="hud-empty">{orders.error}</div>
        : <HudAlertList items={orderItems} empty="暂无工单" act={a => supStatusTag(SUP_LEAK_ST, a.status)}
          deep={{ to: '/biz/order/leak', params: { status: st }, text: '去业务系统办理漏损工单' }} />}
    </HudPanel>
  </> : <>
    <HudPanel title="压力分区合格率(S06)" icon="gauge" flex={0.85} ext={<span className="sup-ext">下限 0.28 MPa</span>}>
      <div className="sup-tb"><DataTable columns={pzCols} rows={nd?.pressZones} rowKey="zone" /></div>
      <div className="sup-tb" style={{ marginTop: 8 }}><DataTable columns={bmCols} rows={(nd?.bigMeters || []).slice(0, 6)} rowKey="id" /></div>
    </HudPanel>
    <HudPanel title="爆管关阀只读分析(S06)" icon="alert" flex={1.15}>
      {!bd ? loading(burst) : <div className="sup-burst">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
          <b>{bd.pipe?.name || '请选择管段'} (DN{bd.pipe?.diameter})</b>
          <HudTag c={bd.needExpand ? 'red' : 'orange'}>{bd.needExpand ? '需扩大关阀' : '一级关阀可控'}</HudTag>
        </div>
        <HudKv cols={4} items={[
          { k: '影响户数', v: bd.impactHouseholds, unit: '户', n: 0, color: SUP_C.danger },
          { k: '波及 DMA', v: burstDmaIds.size, unit: '个', n: 0, color: SUP_C.warn },
          { k: '受影响管段', v: (bd.affectedPipeIds || []).length, unit: '段', n: 0 },
          { k: '预计抢修', v: bd.estRepairHours, unit: 'h', n: 1 },
        ]} />
        <div className="sup-mute">必关一级阀：{(bd.primaryValves || []).map(v => `${v.code}(${v.status})`).join('、') || '--'}</div>
        {bd.secondaryValves?.length > 0 && <div className="sup-mute">扩大关阀备选：{bd.secondaryValves.map(v => v.code).join('、')}</div>}
        {bd.impactKeyUsers && <div className="sup-mute">重点单位：{bd.impactKeyUsers}</div>}
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <span className="sup-hint">{bd.note}</span>
          <div className="sup-ops"><button className="hud-btn sm" disabled={!bd.pipe?.id} onClick={() => setProfileTarget({ pipeId: bd.pipe?.id, name: bd.pipe?.name })}>查看 HGL 剖面</button><HudDeepLink to="/biz/order/leak" params={{ kind: '爆管', pipeId: bd.pipe?.id }} inline>去业务系统开票</HudDeepLink></div>
        </div>
      </div>}
    </HudPanel>
  </>

  const aiExtra = dt?.ai?.suggest ? <div className="sup-ops">
    {caps.leakCreate
      ? <button className="hud-btn ai sm" disabled={busy} onClick={create}>{busy ? '提交中…' : `采纳 · 发起听漏工单（${fmt(dt.ai.suggest.loss, 1)} m³/h）`}</button>
      : <span className="sup-hint">当前角色（{perm.levelName || '--'}）无发起工单权限</span>}
    <span className="sup-mute">写入后需人工确认</span>
  </div> : null

  const right = <>
    <HudPanel title={rtab === 'rank' ? 'DMA CJJ 92 漏损排行(一级≤10% · 二级≤12%)' : '五级分区层级树(X45 · 二级宜<200m³/h)'} icon="list"
      ext={<><SupSeg value={rtab} onChange={setRtab} options={[['rank', '漏损排行'], ['tree', '五级分区']]} /><SupRole perm={perm} /></>} flex={1.1}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <input className="sup-in" type="search" aria-label="搜索DMA分区名称" value={dmaQuery}
            onChange={e => setDmaQuery(e.target.value)} placeholder="搜索分区名称/编码…"
            style={{ flex: '1 1 130px', height: 26, fontSize: 11.5 }} />
          <button type="button" className="hud-btn sm" disabled={!filteredDmas.length} onClick={exportDmaCsv}
            style={{ whiteSpace: 'nowrap', flex: 'none' }}>导出 DMA 水平衡 CSV</button>
        </div>
        {rtab === 'rank' && <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }} role="group" aria-label="DMA漏损快筛">
          {DMA_FILTERS.map(([key, label]) => <button key={key} type="button"
            className={'sup-8pill' + (dmaFilter === key ? ' on' : '')}
            style={{ fontSize: 11, padding: '2px 7px' }}
            onClick={() => setDmaFilter(key)}>{label}({dmaCounts[key]})</button>)}
          {(dmaFilter !== 'all' || dmaQuery.trim()) && <button type="button" className="sup-8pill"
            style={{ fontSize: 11, padding: '2px 6px' }}
            onClick={() => { setDmaFilter('all'); setDmaQuery('') }}>重置</button>}
        </div>}
      </div>
      {rtab === 'rank'
        ? <><div className="sup-mnf-strip" style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 6, marginBottom: 8, padding: '6px 8px', border: '1px solid rgba(56,189,248,.18)', borderRadius: 7, background: 'rgba(8,27,50,.6)' }}>
          <span><b style={{ color: SUP_C.danger }}>{rankRisk.over}</b><small> 超阈分区</small></span>
          <span><b style={{ color: SUP_C.warn }}>{rankRisk.noise}</b><small> 声学预警点</small></span>
          <span><b style={{ color: SUP_C.aqua }}>{fmt(rankRisk.ili, 2)}</b><small> 平均 ILI</small></span>
        </div><HudRankBar items={rank} unit="%" n={1} avg limit={10} onItem={x => pick(x.id)} empty={dmaFilter !== 'all' || dmaQuery.trim() ? (filteredDmas.length ? `匹配 ${filteredDmas.length} 个分区（CJJ 92 漏损率缺测）` : '当前筛选条件下暂无匹配 DMA 分区') : '暂无分区数据'} /></>
        : <div className="sup-tree">
          {filteredZoneTree.length ? filteredZoneTree.map(n => <div key={n.id} className={`sup-tree-row lv${n.level} ${n.over200Flag ? 'over200' : ''}`}
            style={{ marginLeft: (n.level - 1) * 12 }}>
            <span className="sup-ell" title={n.name}>{n.name}</span>
            <span className="num" style={{ color: n.over200Flag ? SUP_C.orange : undefined }}>{fmt(n.avgFlowM3h, 0)} m³/h</span>
            <span className="num">RBL {fmt(n.rblPct, 1)}%</span>
            {n.over200Flag ? <HudTag c="orange">&gt;200</HudTag> : <HudTag c="cyan">L{n.level}</HudTag>}
          </div>) : <div className="hud-empty">{dmaQuery.trim() ? '无匹配五级分区' : '暂无分区树数据'}</div>}
        </div>}
    </HudPanel>
    <HudPanel title="夜间流量研判(S05 扣除合法用水)" ai className="sup-panel-cap" flex="none" bodyStyle={{ padding: '10px 12px' }}>
      {!dt ? loading(det, '研判中…') : <div className="sup-mnf-detail"><div className="sup-mnf-strip" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 5, marginBottom: 8 }}>
        {[
          ['MNF 夜间最小流量', dt.dma?.mnf ?? cur?.mnf, 'm³/h', SUP_C.orange],
          ['合法夜间用水', dt.nightLegit ?? dt.dma?.nightLegitM3h ?? cur?.nightLegitM3h, 'm³/h', SUP_C.ok],
          ['净暗漏量', dt.dma?.netLeakM3h ?? cur?.netLeakM3h, 'm³/h', SUP_C.danger],
          ['单位管长漏失', dt.dma?.leakPerKm ?? cur?.leakPerKm, 'm³/(km·d)', SUP_C.warn],
        ].map(([label, value, unit, color]) => <div key={label} style={{ minWidth: 0, padding: '5px 6px', border: '1px solid rgba(127,155,184,.18)', borderRadius: 6, background: 'rgba(5,17,35,.55)' }}><small style={{ display: 'block', color: '#7f9bb8', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }} title={label}>{label}</small><b className="num" style={{ color }}>{t29supfDailyText(value, 1)}<em style={{ marginLeft: 2, fontStyle: 'normal', fontSize: 10 }}>{value == null ? '' : unit}</em></b></div>)}
      </div><SupAi ai={dt.ai} title="苏水智脑" extra={aiExtra} /></div>}
    </HudPanel>
  </>

  const stageChildren = <>
    {toast}
    <div className="sup-stage-mid sup-l02-stage">
      <EightMapsBar active={view === 'network' ? 'network' : 'leak'} stage />
      {(stormActive || stormOpen) && <div className="sup-a-float" style={{ borderColor: 'rgba(56,189,248,.45)' }}>
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
            <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
            <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak} · 村镇{stormTier.rural}（不覆盖 CJJ 92 RBL/MNF/NRW 审计口径）</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
            {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
          </div>
        </div>
      </div>}
      <div className="sup-stage-mid-row">
        {scene === 'gis' && <SupFloat pos="tl" style={{ flex: '1 1 360px', maxWidth: panelsOpen ? (pop && cur ? 620 : 940) : 1120 }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <SupSeg value={scene} onChange={setScene} options={[['gis', 'GIS 地图'], ['dma3d', 'DMA 水力 3D']]} />
              <SupSeg value={view} onChange={setView} options={[['cjj92', '漏损与水平衡'], ['network', '管网压力与关阀']]} />
              <T29supfMeta data={cd} label="数据口径" />
              {deepLink && <HudTag c="cyan">筛选：{deepLink.name} · {deepLink.key}<button type="button" onClick={clearDeepLink} aria-label="清除筛选" style={{ marginLeft: 4, background: 'none', border: 0, color: 'inherit', cursor: 'pointer' }}>×</button></HudTag>}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <P5BPanel domain="supply" topic="leak" title="管龄材质 · 水泵健康" compact />
              <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
              <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起两侧栏' : '展开两侧栏'}</button>
            </div>
          </div>
          <div className="row">
            <label><input type="checkbox" checked={showPipe} onChange={e => setShowPipe(e.target.checked)} />供水管网</label>
            <label><input type="checkbox" checked={showDma} onChange={e => setShowDma(e.target.checked)} />DMA分区柱</label>
            <label><input type="checkbox" checked={showValve} onChange={e => setShowValve(e.target.checked)} />阀门/大口径</label>
            <span className="sup-lg"><i style={{ background: SUP_C.ok }} />RBL ≤10%(一级)</span>
            <span className="sup-lg"><i style={{ background: SUP_C.warn }} />10–12%(二级)</span>
            <span className="sup-lg"><i style={{ background: SUP_C.danger }} />&gt;12% / MNF超阈</span>
            <span className="sup-mute">点击管段执行爆管关阀模拟</span>
          </div>
          {view === 'network' && bd && <div className="row sup-burst-legend"><span>爆管 <b>{bd.pipe?.name || '--'}</b></span><span>受影响管段 {bd.affectedPipeIds?.length || 0} 段</span><span>必关阀 {(bd.primaryValves || []).length} 座</span><span>波及 DMA {burstDmaIds.size} 个 / {fmt(bd.impactHouseholds, 0)} 户</span></div>}
        </SupFloat>}
        {scene === 'gis' && pop && cur && <SupPop icon="grid" title={cur.name} sub={`${cur.cjjGrade || '--'}级 · RBL ${fmt(cur.rbl, 2)}%`} color={rblColor(cur.rbl)}
          style={{ flex: 'none' }}
          onClose={() => setPop(false)} rows={[
            ['CJJ 92 RWL / RBL', t29supfDailyText(cur.rwl, 2, '%') + ' / ' + t29supfDailyText(cur.rbl, 2, '%'), rblColor(cur.rbl)],
            ['产销差 NRW(对照)', t29supfDailyText(cur.nrw, 2, '%')],
            ['MNF / 合法夜间', t29supfDailyText(cur.mnf, 1) + ' / ' + t29supfDailyText(cur.nightLegitM3h, 1, ' m³/h')],
            ['净漏失(扣合法后)', t29supfDailyText(cur.netLeakM3h, 1, ' m³/h'), cur.mnfOver ? SUP_C.danger : SUP_C.muted],
            ['单位管长漏失', t29supfDailyText(cur.leakPerKm, 2, ' m³/(km·d)')],
            ['ILI 指数', t29supfDailyText(cur.ili, 2)],
            ['噪声预警数', t29supfDailyText(cur.noiseSuspects, 0, ' 处'), cur.noiseSuspects ? SUP_C.warn : SUP_C.muted],
            ['真实/表观漏失(日)', t29supfDailyText(cur.realLossM3d, 0) + ' / ' + t29supfDailyText(cur.apparentLossM3d, 0)],
          ]}
          foot={<HudDeepLink to="/biz/order/leak" params={{ id: cur.id, dmaId: cur.id }}>去业务系统派发漏损工单</HudDeepLink>} />}
      </div>
    </div>
    {profileTarget && scene === 'gis' && <Suspense fallback={null}><HglProfileCard target={profileTarget} network={nd} onClose={() => setProfileTarget(null)} /></Suspense>}
  </>
  if (scene === 'dma3d') {
    const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 8px)', zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
    return <><HudStage /><div className="sup-l02-stage" role="dialog" aria-label="DMA 三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="dma3d-loading">DMA 三维场景加载中…</div>}>
      <DmaLeak3D key={cur?.id || 'default'} dma={cur} pipes={dmaPipes} burst={bd || null} dataMeta={cd?.dataMeta}
        onPickPipe={id => { if (id != null) { setPipeSel(Number(id) || id); setProfileTarget({ pipeId: Number(id) || id }); setView('network') } }} onClose={() => setScene('gis')} />
    </Suspense></div></>
  }
  return <LeakGisStage cjjDmas={cjjDmas} cur={cur} cd={cd} nd={nd} burst={burst} view={view} showDma={showDma} showPipe={showPipe} showValve={showValve} pickRef={pickRef} pickPipeRef={pickPipeRef} kpis={kpis} left={panelsOpen ? left : null} right={panelsOpen ? right : null} panelsOpen={panelsOpen}>{stageChildren}</LeakGisStage>
}

function LeakGisStage({ cjjDmas, cur, cd, nd, burst, view, showDma, showPipe, showValve, pickRef, pickPipeRef, kpis, left, right, panelsOpen, children }) {
  // ===== Map3D：DMA 柱 + 连贯供水管网 + 爆管影响高亮 + 阀门 + X48大口径 =====
  const m = useSupMap3D({ zoom: 11 })
  const { map, ml, ready } = m
  const landmarkRef = useRef(null)

  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    const landmarks = addThreeLandmarkLayer(map, ml, 'sup-leak-3d', { items: [], lowEnd: m.lowEnd })
    landmarkRef.current = landmarks
    addExtrusionLayer(map, 'leak-dma', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.45 })
    addLineLayer(map, 'leak-pipe', {
      data: EMPTY_FC,
      colors: { 高压区: '#60a5fa', 中压区: '#2dd4bf', 低压区: '#fbbf24', burst: '#ef4444', affected: '#fb923c' },
      widthStops: [[200, 1.5], [500, 2.8], [900, 4.2]], opacity: 0.88, flow: true,
    })
    addPointLayer(map, 'leak-sel', { data: EMPTY_FC, color: '#ffffff', radius: 16, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'leak-valve', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.4, opacity: 0.96 })
    addPointLayer(map, 'leak-meter', { data: EMPTY_FC, color: ['get', 'c'], radius: 5.5, strokeColor: '#fff', strokeWidth: 1.2, opacity: 0.96 })

    const sFlow = startFlow(map, 'leak-pipe-flow')
    const off = bindInteraction(map, ml, ['leak-meter', 'leak-valve', 'leak-pipe-base', 'leak-dma'], {
      tip: f => {
        const p = f.properties || {}
        if (p.ftype === 'meter') return `<b>[大口径] ${escapeHtml(p.name)}</b><br/>DN${p.diameter} · 流量 ${escapeHtml(p.flowText)} · 压力 ${escapeHtml(p.pressText)}`
        if (p.ftype === 'valve') return `<b>[阀门] ${escapeHtml(p.name)}</b><br/>${escapeHtml(p.kind)} DN${p.diameter} · 状态 ${escapeHtml(p.status)}<br/>影响约 ${fmt(p.hh, 0)} 户`
        if (p.ftype === 'pipe') return `<b>${escapeHtml(p.name)}</b><br/>DN${p.diameter} · ${escapeHtml(p.pressZone)} · 流量 ${escapeHtml(p.flowText)} · 压力 ${escapeHtml(p.pressText)}<br/><span style="opacity:.75">点击执行只读爆管关阀分析</span>`
        return `<b>${escapeHtml(p.name)}</b><br/>RBL ${escapeHtml(t29supfDailyText(p.rbl, 1, '%'))}（${escapeHtml(p.cjjGrade || '--')}） · 产销差 ${escapeHtml(t29supfDailyText(p.nrw, 1, '%'))}<br/>MNF ${escapeHtml(t29supfDailyText(p.mnf, 1))} / 合法夜间 ${escapeHtml(t29supfDailyText(p.nightLegitM3h, 1, ' m³/h'))}<br/>单位管长漏失 ${escapeHtml(t29supfDailyText(p.leakPerKm, 2, ' m³/(km·d)'))} · ILI ${escapeHtml(t29supfDailyText(p.ili, 2))} · 噪声预警 ${escapeHtml(t29supfDailyText(p.noiseSuspects, 0, ' 处'))}`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.ftype === 'pipe' && p.id) { pickPipeRef.current(Number(p.id)); return }
        if (p.ftype === 'dma' && p.id) { pickRef.current(Number(p.id)) }
      },
    })
    return () => { sFlow(); off(); landmarks.remove?.(); cityStyle.remove?.(); landmarkRef.current = null }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    if (!ready || !map) return
    const ok = cjjDmas.filter(p => p.lat && p.lng)
    const bd = burst.data
    const impactedDmaSet = new Set((view === 'network' ? [...(bd?.affectedDmaIds || []), ...(bd?.affectedDMAIds || []), ...(bd?.affectedDmas || []).map(d => d?.id ?? d?.dmaId ?? d),
      ...(nd?.pipes || []).filter(p => (bd?.affectedPipeIds || []).some(id => String(id) === String(p.id)) || String(p.id) === String(bd?.pipe?.id)).map(p => p.dmaId),
    ] : []).filter(id => id != null).map(String))
    setData(map, 'leak-dma', fc(ok.map(p => circlePolygon(p.lng, p.lat, dmaRadius(p.supply), {
      ftype: 'dma', id: p.id, name: p.name, nrw: p.nrw, rbl: p.rbl, cjjGrade: p.cjjGrade,
      mnf: p.mnf, nightLegitM3h: p.nightLegitM3h, leakPerKm: p.leakPerKm, ili: p.ili, noiseSuspects: p.noiseSuspects,
      color: impactedDmaSet.has(String(p.id)) ? '#ef4444' : (p.mnfOver ? SUP_C.danger : rblColor(p.rbl)),
      h: p.rbl == null ? 2 : impactedDmaSet.has(String(p.id)) ? Math.max(420, p.rbl * 95) : p.rbl * 95,
    }))))
    setVisible(map, 'leak-dma', showDma)

    const burstPipeId = bd?.pipe?.id
    const affSet = new Set((bd?.affectedPipeIds || []).map(String))
    const pipes = (nd?.pipes || []).filter(p => p.path?.length > 1)
    setData(map, 'leak-pipe', fc(pipes.map(p => {
      let kind = p.pressZone || '中压区'
      if (view === 'network') {
        if (String(p.id) === String(burstPipeId)) kind = 'burst'
        else if (affSet.has(String(p.id))) kind = 'affected'
      }
      return {
        type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
        properties: { ftype: 'pipe', id: p.id, kind, d: view === 'network' && String(p.id) === String(burstPipeId) ? 1000 : view === 'network' && affSet.has(String(p.id)) ? Math.max(700, p.diameter) : p.diameter, name: p.name, diameter: p.diameter, pressZone: p.pressZone, flowM3h: p.flowM3h, pressMPa: p.pressMPa, flowText: t29supfReadingText(p.readings?.flowM3h, 1, 'm³/h'), pressText: t29supfReadingText(p.readings?.pressMPa, 3, 'MPa') },
      }
    })))
    setVisible(map, ['leak-pipe-base', 'leak-pipe-flow'], showPipe)

    const priSet = new Set((bd?.primaryValves || []).map(v => String(v.id)))
    const secSet = new Set((bd?.secondaryValves || []).map(v => String(v.id)))
    setData(map, 'leak-valve', fc((nd?.valves || []).filter(v => v.lng && v.lat).map(v => pointFeature(v.lng, v.lat, {
      ftype: 'valve', id: v.id, name: v.name, kind: v.kind, diameter: v.diameter, status: v.status, hh: v.impactHouseholds,
      c: (view === 'network' && priSet.has(String(v.id))) ? '#ef4444' : (view === 'network' && secSet.has(String(v.id))) ? '#fb923c' : (v.status === 'fault' ? SUP_C.danger : '#a78bfa'),
      r: (view === 'network' && (priSet.has(String(v.id)) || secSet.has(String(v.id)))) ? 7 : 3.8,
    }))))
    setVisible(map, 'leak-valve', showValve)

    setData(map, 'leak-meter', fc((nd?.bigMeters || []).filter(b => b.lng && b.lat).map(b => pointFeature(b.lng, b.lat, {
      ftype: 'meter', id: b.id, name: b.name, diameter: b.diameter, flowM3h: b.flowM3h, pressMPa: b.pressMPa, flowText: t29supfReadingText(b.readings?.flowM3h, 0, 'm³/h'), pressText: t29supfReadingText(b.readings?.pressMPa, 3, 'MPa'),
      c: b.pressMPa == null ? SUP_C.muted : b.pressMPa < b.pressMinMPa ? SUP_C.danger : '#fbbf24',
    }))))
    setVisible(map, 'leak-meter', showValve)

    const landmarks = [
      ...(showValve ? (nd?.valves || []).filter(v => v.lng && v.lat && (priSet.has(String(v.id)) || secSet.has(String(v.id)) || v.status === 'fault')).map(v => ({
        lng: v.lng, lat: v.lat, kind: 'gate', name: v.name, state: priSet.has(String(v.id)) || v.status === 'fault' ? 'alert' : 'normal',
        info: `${v.kind} DN${v.diameter} · ${v.status}`,
      })) : []),
      ...(showDma ? cjjDmas.filter(p => p.lng && p.lat && (p.mnfOver || p.rbl > 10)).map(p => ({
        lng: p.lng, lat: p.lat, kind: 'beacon', name: p.name, state: 'alert',
        info: `高漏损 DMA · RBL ${fmt(p.rbl, 1)}% · MNF ${fmt(p.mnf, 1)} m³/h`,
      })) : []),
    ]
    const burstPath = view === 'network' ? burst.data?.pipe?.path || (nd?.pipes || []).find(p => String(p.id) === String(burst.data?.pipe?.id))?.path : null
    const burstCenter = pathMidpoint(burstPath)
    if (burstCenter) landmarks.push({
      lng: burstCenter[0], lat: burstCenter[1], kind: 'beacon', state: 'alert',
      name: `${burst.data.pipe.name || '爆管管段'} · 爆管位置`, info: '爆管管段中点',
    })
    landmarkRef.current?.update(landmarks)
  }, [ready, map, cjjDmas, nd, burst.data, view, showDma, showPipe, showValve])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'leak-sel', fc(cur?.lat && cur?.lng ? [pointFeature(cur.lng, cur.lat, {})] : []))
  }, [ready, map, cur?.id, cd])

  useSupFit3D(m, cjjDmas.map(p => [p.lng, p.lat]), cd && 'ok', { pad: SUP_FIT_PAD })

  return <SupStage3D m={m} kpis={kpis} left={left} right={right} mapRight={panelsOpen ? 452 : 24} mapBottom={16} mapClassName={panelsOpen ? 'sup-safe-map sup-panels-open' : 'sup-safe-map'}>{children}</SupStage3D>
}

function HudGaugeKpi({ k, v }) {
  const c = v != null ? (v >= 99 ? SUP_C.ok : v >= 95 ? SUP_C.warn : SUP_C.danger) : undefined
  return <HudKpi kind="gauge" k={k} v={v} unit="%" n={1} pct={v} ringColor={c} color={c} sub="≥99% 达标" />
}
