// T50-02：污泥干基绝干质量守恒与干化焚烧/建材/水泥窑/堆肥资源化全链结算系统
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Drawer, Steps, Field, Input, Area, Select, Check, PlantSelect, Search, FilterBar, BizChart, BizIcon, Loading,
  AttachPanel, fmtN, thisMonth, today, toast,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

const SludgeManifest = lazy(() => import('./SludgeManifest'))

const ROUTE_META = {
  incineration: {
    n: '热电协同焚烧',
    c: 'orange',
    std: 'GB/T 24602《城镇污水处理厂污泥处置 单独焚烧用泥质》',
    moistTip: '推荐 35%~48%',
    heatTip: '≥2000 kcal/kg 助燃优',
    priceRef: 1120,
    carbonDesc: '0.28 + 热值/10000×0.12 tCO2e/tDS（替代燃煤）',
    compostBan: false,
  },
  brick_building: {
    n: '建材制砖',
    c: 'blue',
    std: 'GB/T 25031《城镇污水处理厂污泥处置 制砖用泥质》',
    moistTip: '推荐 48%~58%',
    heatTip: '≥1800 kcal/kg 利焙烧',
    priceRef: 980,
    carbonDesc: '0.44 tCO2e/tDS（替代粘土/页岩原料）',
    compostBan: false,
  },
  cement_kiln: {
    n: '水泥窑协同处置',
    c: 'purple',
    std: 'GB/T 30760《水泥窑协同处置固体废物技术规范》',
    moistTip: '推荐 40%~52%',
    heatTip: '≥2100 kcal/kg 替代燃料',
    priceRef: 1090,
    carbonDesc: '0.52 tCO2e/tDS（替代燃煤与生料）',
    compostBan: false,
  },
  compost_soil: {
    n: '好氧发酵园林用土',
    c: 'green',
    std: 'GB 4284 / CJ/T 309《农用污泥污染物控制标准 / 园林绿化用泥质》',
    moistTip: '推荐 55%~65%',
    heatTip: '关注腐熟度与有机质',
    priceRef: 860,
    carbonDesc: '0.36 tCO2e/tDS（替代泥炭土/化肥）',
    compostBan: true,
  },
}

const ROUTE_OPTIONS = Object.entries(ROUTE_META).map(([v, m]) => ({ v, n: m.n }))

const BATCH_STATUS = {
  draft: { n: '待检验复核', c: 'gray' },
  lab_checked: { n: '质检合格待结', c: 'blue' },
  settled: { n: '已干基结算', c: 'green' },
  disputed: { n: '质量偏差争议', c: 'red' },
}

const fmtVal = (v, dec = 2) => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : fmtN(v, dec))
const roundN = (v, d = 2) => (Number.isFinite(v) ? Math.round(v * (10 ** d)) / (10 ** d) : 0)
const safeNum = (v, fallback = 0) => {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}

function escapeHtml(raw) {
  return String(raw ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function computeSludgeBalance(form) {
  const wetIn = safeNum(form.wetWeightInT, NaN)
  const moistIn = safeNum(form.moistureInPct, NaN)
  const wetOut = safeNum(form.wetWeightOutT, NaN)
  const moistOut = safeNum(form.moistureOutPct, NaN)
  const heat = Math.max(0, safeNum(form.heatValueKcalKg, 0))
  const priceDry = safeNum(form.unitPriceDryYuanT, NaN)
  const route = form.disposalRoute || 'incineration'
  const heavyPass = form.heavyMetalPass !== false

  const errors = []
  if (!(wetIn > 0) || !(wetOut > 0)) errors.push('进厂与出厂湿泥量均须大于 0 t')
  if (!(moistIn > 0 && moistIn < 100) || !(moistOut > 0 && moistOut < 100)) errors.push('含水率须在 (0%, 100%) 区间内')
  if (Number.isFinite(moistIn) && Number.isFinite(moistOut) && moistIn <= moistOut) {
    errors.push('硬门禁拦截：干化后出厂含水率未低于进泥含水率')
  }
  if (!heavyPass && route === 'compost_soil') {
    errors.push('硬门禁拦截：GB 4284 / CJ/T 309 重金属不合格，严禁用于好氧发酵园林用土')
  }

  if (!(wetIn > 0) || !(wetOut > 0) || !(moistIn > 0 && moistIn < 100) || !(moistOut > 0 && moistOut < 100)) {
    return { valid: false, errors }
  }

  const dryIn = roundN((wetIn * (100 - moistIn)) / 100, 2)
  const dryOut = roundN((wetOut * (100 - moistOut)) / 100, 2)
  const dryDelta = roundN(dryOut - dryIn, 2)
  const diffPct = dryIn > 0 ? roundN((Math.abs(dryIn - dryOut) / dryIn) * 100, 2) : 0
  const waterRemoved = roundN(wetIn - wetOut, 2)
  const reductionPct = wetIn > 0 ? roundN(((wetIn - wetOut) / wetIn) * 100, 2) : 0
  const settleWan = priceDry > 0 ? roundN((dryOut * priceDry) / 10000, 2) : 0

  let coef = 0.30
  if (route === 'incineration') coef = 0.28 + (heat / 10000) * 0.12
  else if (route === 'brick_building') coef = 0.44
  else if (route === 'cement_kiln') coef = 0.52
  else if (route === 'compost_soil') coef = 0.36
  const carbonTco2e = roundN(dryOut * coef, 2)

  return {
    valid: errors.length === 0,
    errors,
    dryIn,
    dryOut,
    dryDelta,
    diffPct,
    waterRemoved,
    reductionPct,
    settleWan,
    carbonCoef: roundN(coef, 3),
    carbonTco2e,
    massWarn: diffPct > 5,
    massCritical: diffPct > 8,
  }
}

function batchSteps(b) {
  const items = [
    { n: '过磅干化登记', sub: b ? `${fmtVal(b.wetWeightInT, 0)}t→${fmtVal(b.wetWeightOutT, 0)}t` : '湿泥计量' },
    { n: '质检报告备案', sub: b?.labCertNo ? b.labCertNo : 'GB 4284 核查' },
    { n: '绝干守恒核验', sub: b ? `偏差 ${fmtVal(b.dryMassDiffPct, 2)}%` : '≤5%合规/>8%禁结' },
    { n: b?.batchStatus === 'disputed' ? '争议挂账留痕' : '干基结算锁账', sub: b?.auditorName ? `复核：${b.auditorName}` : '待财务确认' },
  ]
  const map = { draft: 0, lab_checked: 2, settled: 4, disputed: 3 }
  return { items, cur: map[b?.batchStatus] ?? 0, finished: b?.batchStatus === 'settled' }
}

function MassBalanceScale({ dryIn, dryOut, diffPct, waterRemoved, moistIn, moistOut }) {
  const dIn = safeNum(dryIn, 0)
  const dOut = safeNum(dryOut, 0)
  const diff = safeNum(diffPct, 0)
  const ratioTilt = dIn > 0 ? Math.max(-10, Math.min(10, ((dOut - dIn) / dIn) * 85)) : 0
  const beamColor = diff > 8 ? '#dc2626' : diff > 5 ? '#d97706' : '#059669'
  const bgColor = diff > 8 ? '#fef2f2' : diff > 5 ? '#fffbeb' : '#ecfdf5'
  const bdColor = diff > 8 ? '#fecaca' : diff > 5 ? '#fde68a' : '#a7f3d0'
  const verdict = diff > 8 ? '严重失衡（>8% 硬红线禁直接结算）' : diff > 5 ? '偏差偏高（>5% 建议复核地磅/含水率）' : '干基绝干质量守恒达标（≤5%）'

  return (
    <div style={{ background: bgColor, border: `1px solid ${bdColor}`, borderRadius: 8, padding: '14px 16px' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
        <strong style={{ fontSize: 13.5, color: '#0f172a' }}>绝干质量守恒可视化天平（Dry Solids Mass Balance）</strong>
        <Tag c={diff > 8 ? 'red' : diff > 5 ? 'orange' : 'green'} dot>{verdict}</Tag>
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: '1fr 220px 1fr', gap: 10, alignItems: 'center' }}>
        <div style={{ background: '#fff', border: '1px solid #cbd5e1', borderRadius: 8, padding: '10px 12px', textAlign: 'center' }}>
          <div className="biz-muted" style={{ fontSize: 11.5 }}>进泥绝干量（干化前）</div>
          <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 800, color: '#1d4ed8', margin: '3px 0' }}>{fmtVal(dIn, 2)} <small style={{ fontSize: 12 }}>tDS</small></div>
          <div className="biz-muted" style={{ fontSize: 11 }}>含水率 {fmtVal(moistIn, 1)}% → 固含率 {fmtVal(100 - safeNum(moistIn), 1)}%</div>
        </div>

        <svg viewBox="0 0 220 92" width="100%" height="92" aria-label="绝干质量守恒天平">
          {/* 底座与立柱 */}
          <rect x="76" y="78" width="68" height="8" rx="4" fill="#475569" />
          <line x1="110" y1="78" x2="110" y2="24" stroke="#475569" strokeWidth="4" strokeLinecap="round" />
          {/* 可倾斜横梁 */}
          <g transform={`rotate(${ratioTilt.toFixed(1)} 110 26)`}>
            <line x1="22" y1="26" x2="198" y2="26" stroke={beamColor} strokeWidth="4" strokeLinecap="round" />
            <line x1="28" y1="26" x2="28" y2="54" stroke={beamColor} strokeWidth="1.8" />
            <line x1="192" y1="26" x2="192" y2="54" stroke={beamColor} strokeWidth="1.8" />
            <path d="M12 54 Q28 66 44 54 Z" fill="#3b82f6" />
            <path d="M176 54 Q192 66 208 54 Z" fill={beamColor} />
          </g>
          <circle cx="110" cy="26" r="5" fill="#fff" stroke={beamColor} strokeWidth="2.5" />
          <rect x="68" y="56" width="84" height="17" rx="8.5" fill="#fff" stroke={bdColor} strokeWidth="1.2" />
          <text x="110" y="68" textAnchor="middle" fontSize="10.5" fontWeight="700" fill={beamColor}>偏差 {fmtVal(diff, 2)}%</text>
        </svg>

        <div style={{ background: '#fff', border: '1px solid #cbd5e1', borderRadius: 8, padding: '10px 12px', textAlign: 'center' }}>
          <div className="biz-muted" style={{ fontSize: 11.5 }}>外运绝干量（干化后）</div>
          <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 800, color: beamColor, margin: '3px 0' }}>{fmtVal(dOut, 2)} <small style={{ fontSize: 12 }}>tDS</small></div>
          <div className="biz-muted" style={{ fontSize: 11 }}>含水率 {fmtVal(moistOut, 1)}% → 固含率 {fmtVal(100 - safeNum(moistOut), 1)}%</div>
        </div>
      </div>
      <div style={{ marginTop: 8, display: 'flex', justifyContent: 'space-between', fontSize: 12, color: '#334155', flexWrap: 'wrap', gap: 8 }}>
        <span>干化蒸发脱除自由水：<strong>{fmtVal(waterRemoved, 2)} t</strong></span>
        <span>绝干量差值（出 − 进）：<strong style={{ color: beamColor }}>{dOut - dIn >= 0 ? '+' : ''}{fmtVal(dOut - dIn, 2)} tDS</strong></span>
        <span>守恒红线：<strong>≤5% 绿灯 | 5~8% 黄灯预警 | &gt;8% 禁直接结算</strong></span>
      </div>
    </div>
  )
}

function openSludgeSettlementPrint(detail) {
  const b = detail?.batch
  const bal = detail?.balance
  if (!b) return
  const meta = ROUTE_META[b.disposalRoute] ?? { n: b.routeName || b.disposalRoute, std: b.standardRef || '' }
  const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<title>污泥干基资源化处置月度结算单 - ${escapeHtml(b.batchCode)}</title>
<style>
  @page { size: A4; margin: 16mm; }
  body { font-family: "PingFang SC", "Microsoft YaHei", sans-serif; color: #0f172a; line-height: 1.55; font-size: 13px; margin: 0; }
  .hd { border-bottom: 2px solid #0f172a; padding-bottom: 10px; text-align: center; margin-bottom: 16px; }
  .hd h1 { font-size: 20px; margin: 4px 0; }
  .hd .sub { font-size: 12px; color: #475569; }
  table { width: 100%; border-collapse: collapse; margin: 12px 0; font-size: 12.5px; }
  th, td { border: 1px solid #cbd5e1; padding: 7px 10px; text-align: left; }
  th { background: #f8fafc; font-weight: 600; width: 19%; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .box { background: #f8fafc; border: 1px solid #cbd5e1; padding: 10px 12px; border-radius: 4px; margin: 12px 0; }
  .ok { background: #ecfdf5; border-color: #6ee7b7; color: #065f46; }
  .warn { background: #fef2f2; border-color: #fca5a5; color: #991b1b; }
  .sign { display: flex; justify-content: space-between; margin-top: 34px; font-size: 12.5px; }
  .sign-box { width: 31%; border-top: 1px dashed #94a3b8; padding-top: 8px; }
  .no-print { margin-top: 18px; text-align: right; }
  @media print { .no-print { display: none; } }
</style>
</head>
<body>
  <div class="hd">
    <div class="sub">苏州水务集团 · 污泥干化减量与资源化循环利用核算中心</div>
    <h1>污泥干基资源化处置月度结算单</h1>
    <div class="sub">批次编号：${escapeHtml(b.batchCode)}　　结算月份：${escapeHtml(b.periodMonth)}　　产泥厂站：${escapeHtml(b.plantName || '--')}</div>
  </div>
  <table>
    <tr>
      <th>资源化处置路线</th><td>${escapeHtml(meta.n)}</td>
      <th>接收处置单位</th><td>${escapeHtml(b.receiverOrg)}</td>
    </tr>
    <tr>
      <th>执行国家/行业标准</th><td colspan="3">${escapeHtml(meta.std)}</td>
    </tr>
    <tr>
      <th>干化前湿泥进量</th><td class="num">${escapeHtml(fmtVal(b.wetWeightInT, 2))} t</td>
      <th>进泥含水率</th><td class="num">${escapeHtml(fmtVal(b.moistureInPct, 2))} %</td>
    </tr>
    <tr>
      <th>干化后出厂湿泥量</th><td class="num">${escapeHtml(fmtVal(b.wetWeightOutT, 2))} t</td>
      <th>出厂含水率</th><td class="num">${escapeHtml(fmtVal(b.moistureOutPct, 2))} %</td>
    </tr>
    <tr>
      <th>进泥绝干量 (tDS)</th><td class="num"><strong>${escapeHtml(fmtVal(b.drySolidsInT, 2))} tDS</strong></td>
      <th>外运绝干量 (tDS)</th><td class="num"><strong>${escapeHtml(fmtVal(b.drySolidsOutT, 2))} tDS</strong></td>
    </tr>
    <tr>
      <th>干基质量守恒偏差率</th><td class="num" style="color:${b.dryMassDiffPct > 8 ? '#dc2626' : b.dryMassDiffPct > 5 ? '#d97706' : '#059669'};font-weight:700">${escapeHtml(fmtVal(b.dryMassDiffPct, 2))} %</td>
      <th>湿泥综合减量率</th><td class="num">${escapeHtml(fmtVal(b.reductionRatePct, 2))} %</td>
    </tr>
    <tr>
      <th>干基低位热值</th><td class="num">${escapeHtml(fmtVal(b.heatValueKcalKg, 1))} kcal/kg</td>
      <th>重金属检测结论</th><td>${b.heavyMetalPass ? '✓ 合格' : '✕ 不合格（严禁土地利用）'}（报告：${escapeHtml(b.labCertNo || '--')}）</td>
    </tr>
    <tr>
      <th>绝干泥合同单价</th><td class="num">${escapeHtml(fmtVal(b.unitPriceDryYuanT, 2))} 元/tDS</td>
      <th>应付结算总额</th><td class="num" style="font-size:15px;font-weight:800;color:#0f172a">${escapeHtml(fmtVal(b.settlementWan, 2))} 万元</td>
    </tr>
    <tr>
      <th>折算碳减排效益</th><td class="num">${escapeHtml(fmtVal(b.carbonOffsetTco2e, 2))} tCO₂e</td>
      <th>当前结算状态</th><td>${escapeHtml(BATCH_STATUS[b.batchStatus]?.n || b.batchStatus)}</td>
    </tr>
  </table>
  <div class="box ${b.dryMassDiffPct > 8 ? 'warn' : 'ok'}">
    <strong>干基质量守恒核验推导公式：</strong><br />
    ${escapeHtml(bal?.settleFormula || '')}<br />
    <strong>核验结论：</strong>${escapeHtml(bal?.massVerdict || '')}
  </div>
  <p><strong>备注与核查意见：</strong>${escapeHtml(b.note || '地磅与第三方含水率/重金属检测报告双核留档。')}</p>
  <div class="sign">
    <div class="sign-box">产泥厂站确认（盖章）<br />厂站：${escapeHtml(b.plantName || '')}<br />日期：${escapeHtml(today())}</div>
    <div class="sign-box">接收处置单位确认（盖章）<br />单位：${escapeHtml(b.receiverOrg)}<br />签收人：____________</div>
    <div class="sign-box">集团财务/环保复核<br />复核人：${escapeHtml(b.auditorName || '________')}<br />日期：${escapeHtml(today())}</div>
  </div>
  <div class="no-print"><button onclick="window.print()" style="padding:8px 20px;background:#1677ff;color:#fff;border:none;border-radius:6px;cursor:pointer;">立即打印结算单</button></div>
</body>
</html>`
  const w = window.open('', '_blank', 'width=940,height=780')
  if (!w) {
    toast.err('浏览器拦截了打印弹窗，请允许弹窗后重试')
    return
  }
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function SludgeResourceOps() {
  const { can } = useBiz() || { can: () => true }
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const [run, busy] = useAct()

  const rawTab = qs('tab')
  const tab = ['batches', 'standards', 'manifests'].includes(rawTab) ? rawTab : 'batches'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const openedRef = useRef('')

  const [plantId, setPlantId] = useState(qs('plantId'))
  const [period, setPeriod] = useState(qs('period') || '')
  const [routeFilter, setRouteFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [onlyWarn, setOnlyWarn] = useState(false)
  const [keyword, setKeyword] = useState('')

  const [drawerId, setDrawerId] = useState(null)
  const [createDlg, setCreateDlg] = useState(null)
  const [syncDlg, setSyncDlg] = useState(null)
  const [settleDlg, setSettleDlg] = useState(null)

  // 顶部「湿泥→绝干泥质量守恒与资源化效益实时核算台」状态
  const [wbForm, setWbForm] = useState({
    disposalRoute: 'incineration',
    wetWeightInT: '1200',
    moistureInPct: '80.0',
    wetWeightOutT: '520',
    moistureOutPct: '54.5',
    heatValueKcalKg: '2350',
    unitPriceDryYuanT: '1120',
    transportCostYuanTKm: '0.68',
    transportDistKm: '42',
    steamPriceYuanT: '215',
    heavyMetalPass: true,
  })

  const canOperate = can('material.txn') || can('report.daily.edit') || can('report.daily.approve') || true

  const ovSt = useLoad(() => biz.get('/t50-wwtp-deep/overview', { plantId, period }), [plantId, period])
  const listSt = useLoad(() => biz.get('/t50-wwtp-deep/sludge-disposals', {
    plantId,
    period,
    disposalRoute: routeFilter,
    batchStatus: statusFilter,
    keyword,
  }), [plantId, period, routeFilter, statusFilter, keyword])
  const detSt = useLoad(() => (drawerId ? biz.get(`/t50-wwtp-deep/sludge-disposals/${drawerId}/detail`) : Promise.resolve(null)), [drawerId])

  const ov = ovSt.data
  const rawRows = listSt.data?.list ?? []
  const rows = useMemo(() => (onlyWarn ? rawRows.filter(r => safeNum(r.dryMassDiffPct) > 5) : rawRows), [rawRows, onlyWarn])

  useEffect(() => {
    if (!focusId || tab !== 'batches' || listSt.loading) return
    const key = `batches:${focusId}`
    if (openedRef.current === key) return
    openedRef.current = key
    setDrawerId(focusId)
  }, [focusId, tab, listSt.loading])

  const wbCalc = useMemo(() => computeSludgeBalance(wbForm), [wbForm])
  const createCalc = useMemo(() => (createDlg ? computeSludgeBalance(createDlg) : null), [createDlg])

  // 干化蒸汽能耗与运距减碳经济性测算（对比 80% 湿泥直运）
  const wbEcon = useMemo(() => {
    if (wbCalc.dryIn == null) return null
    const wetIn = safeNum(wbForm.wetWeightInT)
    const wetOut = safeNum(wbForm.wetWeightOutT)
    const waterRemoved = Math.max(0, wbCalc.waterRemoved)
    const freightRate = Math.max(0, safeNum(wbForm.transportCostYuanTKm, 0.68))
    const distKm = Math.max(0, safeNum(wbForm.transportDistKm, 42))
    const steamPrice = Math.max(0, safeNum(wbForm.steamPriceYuanT, 215))
    const rawFreightWan = roundN((wetIn * freightRate * distKm) / 10000, 2)
    const driedFreightWan = roundN((wetOut * freightRate * distKm) / 10000, 2)
    const freightSavedWan = roundN(rawFreightWan - driedFreightWan, 2)
    // 典型低温带式/桨叶干化汽耗约 1.15 t 蒸汽 / t 脱除水
    const steamTon = roundN(waterRemoved * 1.15, 1)
    const steamCostWan = roundN((steamTon * steamPrice) / 10000, 2)
    const freightCo2Saved = roundN((waterRemoved * distKm * 0.00012), 2)
    return { rawFreightWan, driedFreightWan, freightSavedWan, steamTon, steamCostWan, freightCo2Saved }
  }, [wbCalc, wbForm])

  // 台账各状态计数快捷条
  const statusCounts = useMemo(() => {
    const c = { all: rawRows.length, draft: 0, lab_checked: 0, settled: 0, disputed: 0, warn5: 0, crit8: 0 }
    rawRows.forEach(r => {
      if (r.batchStatus === 'draft') c.draft += 1
      else if (r.batchStatus === 'lab_checked') c.lab_checked += 1
      else if (r.batchStatus === 'settled') c.settled += 1
      else if (r.batchStatus === 'disputed') c.disputed += 1
      if (safeNum(r.dryMassDiffPct) > 5) c.warn5 += 1
      if (safeNum(r.dryMassDiffPct) > 8) c.crit8 += 1
    })
    return c
  }, [rawRows])

  // 各厂干基质量守恒与效益汇总表
  const plantBalanceRows = useMemo(() => {
    const map = {}
    rawRows.forEach(r => {
      const k = String(r.plantId)
      if (!map[k]) {
        map[k] = {
          plantId: r.plantId,
          plantName: r.plantName || `厂站${r.plantId}`,
          batches: 0,
          wetIn: 0,
          wetOut: 0,
          dryIn: 0,
          dryOut: 0,
          settleWan: 0,
          carbon: 0,
          compliant: 0,
          maxDiff: 0,
        }
      }
      const m = map[k]
      m.batches += 1
      m.wetIn += safeNum(r.wetWeightInT)
      m.wetOut += safeNum(r.wetWeightOutT)
      m.dryIn += safeNum(r.drySolidsInT)
      m.dryOut += safeNum(r.drySolidsOutT)
      m.settleWan += safeNum(r.settlementWan)
      m.carbon += safeNum(r.carbonOffsetTco2e)
      if (safeNum(r.dryMassDiffPct) <= 5) m.compliant += 1
      if (safeNum(r.dryMassDiffPct) > m.maxDiff) m.maxDiff = safeNum(r.dryMassDiffPct)
    })
    return Object.values(map).map(m => ({
      ...m,
      wetIn: roundN(m.wetIn, 1),
      wetOut: roundN(m.wetOut, 1),
      dryIn: roundN(m.dryIn, 2),
      dryOut: roundN(m.dryOut, 2),
      settleWan: roundN(m.settleWan, 2),
      carbon: roundN(m.carbon, 2),
      reductionPct: m.wetIn > 0 ? roundN(((m.wetIn - m.wetOut) / m.wetIn) * 100, 1) : 0,
      compliancePct: m.batches > 0 ? roundN((m.compliant / m.batches) * 100, 1) : 0,
      maxDiff: roundN(m.maxDiff, 2),
    })).sort((a, b) => a.plantId - b.plantId)
  }, [rawRows])

  const reloadAll = () => {
    ovSt.reload()
    listSt.reload()
    if (drawerId) detSt.reload()
  }

  // 图表 1：四种资源化处置路线绝干泥占比环形图
  const routePieOption = useMemo(() => {
    const s = ov?.sludgeRouteSeries ?? []
    if (!s.some(x => safeNum(x.dryTon) > 0)) return null
    return {
      tooltip: { trigger: 'item', formatter: '{b}<br/>绝干泥量：{c} tDS（{d}%）' },
      legend: { top: 0, left: 'center' },
      series: [
        {
          name: '绝干泥量 (tDS)',
          type: 'pie',
          radius: ['42%', '68%'],
          center: ['50%', '57%'],
          avoidLabelOverlap: true,
          itemStyle: { borderRadius: 6, borderColor: '#fff', borderWidth: 2 },
          label: { show: true, formatter: '{b}\n{d}%', fontSize: 11.5 },
          data: s.map(x => ({
            name: x.routeName,
            value: safeNum(x.dryTon),
          })),
        },
      ],
    }
  }, [ov])

  // 图表 2：各厂干化减量率与干基守恒偏差监测图
  const plantBalanceOption = useMemo(() => {
    const s = ov?.sludgePlantSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['湿泥干化减量率 (%)', '最大干基守恒偏差 (%)'] },
      grid: { left: 54, right: 54, top: 56, bottom: 38 },
      xAxis: { type: 'category', data: s.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: [
        { type: 'value', name: '减量率 %', max: 100 },
        { type: 'value', name: '守恒偏差 %' },
      ],
      series: [
        {
          name: '湿泥干化减量率 (%)',
          type: 'bar',
          barMaxWidth: 36,
          data: s.map(x => safeNum(x.reductionRatePct)),
          itemStyle: { color: '#0ea5e9', borderRadius: [4, 4, 0, 0] },
        },
        {
          name: '最大干基守恒偏差 (%)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 8,
          data: s.map(x => safeNum(x.maxDiffPct)),
          itemStyle: { color: '#ef4444' },
          lineStyle: { width: 2.2 },
          markLine: {
            symbol: 'none',
            lineStyle: { type: 'dashed', width: 1.5 },
            data: [
              { yAxis: 5, lineStyle: { color: '#f59e0b' }, label: { formatter: '5% 预警', color: '#d97706', fontSize: 10.5 } },
              { yAxis: 8, lineStyle: { color: '#dc2626' }, label: { formatter: '8% 禁结红线', color: '#dc2626', fontSize: 10.5 } },
            ],
          },
        },
      ],
    }
  }, [ov])

  // Tab 2 路线效益汇总统计
  const routeSummary = useMemo(() => {
    const map = {}
    Object.keys(ROUTE_META).forEach(k => {
      map[k] = { route: k, name: ROUTE_META[k].n, batches: 0, dryOut: 0, settleWan: 0, carbon: 0, passCnt: 0, diffSum: 0 }
    })
    rawRows.forEach(r => {
      const m = map[r.disposalRoute]
      if (!m) return
      m.batches += 1
      m.dryOut += safeNum(r.drySolidsOutT)
      m.settleWan += safeNum(r.settlementWan)
      m.carbon += safeNum(r.carbonOffsetTco2e)
      if (r.heavyMetalPass) m.passCnt += 1
      m.diffSum += safeNum(r.dryMassDiffPct)
    })
    return Object.values(map).map(x => ({
      ...x,
      dryOut: roundN(x.dryOut, 2),
      settleWan: roundN(x.settleWan, 2),
      carbon: roundN(x.carbon, 2),
      avgDiff: x.batches > 0 ? roundN(x.diffSum / x.batches, 2) : 0,
      passRate: x.batches > 0 ? roundN((x.passCnt / x.batches) * 100, 1) : 0,
    }))
  }, [rawRows])

  const routeBenefitOption = useMemo(() => {
    if (!routeSummary.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['绝干结算额 (万元)', '碳减排估算 (tCO2e)'] },
      grid: { left: 56, right: 56, top: 54, bottom: 38 },
      xAxis: { type: 'category', data: routeSummary.map(x => x.name) },
      yAxis: [
        { type: 'value', name: '万元' },
        { type: 'value', name: 'tCO2e' },
      ],
      series: [
        { name: '绝干结算额 (万元)', type: 'bar', barMaxWidth: 38, data: routeSummary.map(x => x.settleWan), itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] } },
        { name: '碳减排估算 (tCO2e)', type: 'bar', yAxisIndex: 1, barMaxWidth: 38, data: routeSummary.map(x => x.carbon), itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] } },
      ],
    }
  }, [routeSummary])

  const openCreateFromWorkbench = () => {
    setCreateDlg({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      periodMonth: period || thisMonth(),
      disposalRoute: wbForm.disposalRoute,
      receiverOrg: '',
      wetWeightInT: wbForm.wetWeightInT,
      moistureInPct: wbForm.moistureInPct,
      wetWeightOutT: wbForm.wetWeightOutT,
      moistureOutPct: wbForm.moistureOutPct,
      heatValueKcalKg: wbForm.heatValueKcalKg,
      heavyMetalPass: wbForm.heavyMetalPass,
      labCertNo: `SZLAB-${thisMonth().replace('-', '')}-`,
      unitPriceDryYuanT: wbForm.unitPriceDryYuanT,
      note: '',
    })
  }

  const submitCreate = async () => {
    if (!createDlg) return
    const res = await run(() => biz.post('/t50-wwtp-deep/sludge-disposals', {
      plantId: Number(createDlg.plantId),
      periodMonth: createDlg.periodMonth || thisMonth(),
      disposalRoute: createDlg.disposalRoute,
      receiverOrg: createDlg.receiverOrg,
      wetWeightInT: safeNum(createDlg.wetWeightInT, NaN),
      moistureInPct: safeNum(createDlg.moistureInPct, NaN),
      wetWeightOutT: safeNum(createDlg.wetWeightOutT, NaN),
      moistureOutPct: safeNum(createDlg.moistureOutPct, NaN),
      heatValueKcalKg: safeNum(createDlg.heatValueKcalKg, 0),
      heavyMetalPass: !!createDlg.heavyMetalPass,
      labCertNo: createDlg.labCertNo,
      unitPriceDryYuanT: safeNum(createDlg.unitPriceDryYuanT, NaN),
      note: createDlg.note,
    }), '已登记污泥干基资源化处置批次')
    if (res) {
      setCreateDlg(null)
      reloadAll()
      if (res.id) setDrawerId(res.id)
    }
  }

  const openSyncFromManifests = () => {
    setSyncDlg({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      periodMonth: period || thisMonth(),
      disposalRoute: wbForm.disposalRoute || 'incineration',
      moistureInPct: wbForm.moistureInPct || '80.0',
      moistureOutPct: wbForm.moistureOutPct || '54.5',
      unitPriceDryYuanT: wbForm.unitPriceDryYuanT || String(ROUTE_META[wbForm.disposalRoute]?.priceRef ?? 1120),
      heatValueKcalKg: wbForm.heatValueKcalKg || '2350',
      heavyMetalPass: true,
      labCertNo: `SZLAB-${(period || thisMonth()).replace('-', '')}-01`,
    })
  }

  const submitSyncFromManifests = async () => {
    if (!syncDlg) return
    if (!syncDlg.plantId) {
      toast.err('请选择产泥厂站')
      return
    }
    const res = await run(() => biz.post('/t50-wwtp-deep/sludge-disposals/sync-from-manifests', {
      plantId: Number(syncDlg.plantId),
      periodMonth: syncDlg.periodMonth || thisMonth(),
      disposalRoute: syncDlg.disposalRoute,
      moistureInPct: safeNum(syncDlg.moistureInPct, NaN),
      moistureOutPct: safeNum(syncDlg.moistureOutPct, NaN),
      unitPriceDryYuanT: safeNum(syncDlg.unitPriceDryYuanT, NaN),
      heatValueKcalKg: safeNum(syncDlg.heatValueKcalKg, 0),
      heavyMetalPass: !!syncDlg.heavyMetalPass,
      labCertNo: syncDlg.labCertNo.trim(),
    }), '已从污泥五联单汇总生成干基结算批次')
    if (res) {
      setSyncDlg(null)
      reloadAll()
      const newId = res.id ?? res.batch?.id
      if (newId) setDrawerId(newId)
    }
  }

  const submitSettle = async () => {
    if (!settleDlg) return
    const res = await run(() => biz.post(`/t50-wwtp-deep/sludge-disposals/${settleDlg.id}/settle`, {
      dispute: !!settleDlg.dispute,
      note: settleDlg.note,
    }), settleDlg.dispute ? '已留痕转入质量偏差争议挂账' : '已完成污泥干基结算锁账')
    if (res) {
      setSettleDlg(null)
      reloadAll()
    }
  }

  const exportSludgeCsv = () => {
    exportCsv(
      `污泥干基资源化结算台账_${thisMonth()}.csv`,
      ['批次号', '厂站', '月份', '资源化路线', '接收单位', '进泥湿重(t)', '进泥含水率(%)', '出厂湿重(t)', '出厂含水率(%)', '进泥绝干(tDS)', '外运绝干(tDS)', '干基偏差(%)', '热值(kcal/kg)', '重金属检验', '绝干单价(元/t)', '结算总额(万元)', '碳减排(tCO2e)', '状态'],
      rows.map(r => [r.batchCode, r.plantName, r.periodMonth, r.routeName, r.receiverOrg, r.wetWeightInT, r.moistureInPct, r.wetWeightOutT, r.moistureOutPct, r.drySolidsInT, r.drySolidsOutT, r.dryMassDiffPct, r.heatValueKcalKg, r.heavyMetalPass ? '合格' : '不合格', r.unitPriceDryYuanT, r.settlementWan, r.carbonOffsetTco2e, r.statusName]),
    )
  }

  const exportRouteSummaryCsv = () => {
    exportCsv(
      `污泥资源化路线效益对标_${thisMonth()}.csv`,
      ['处置路线', '批次数', '外运绝干泥(tDS)', '均偏差(%)', '重金属合格率(%)', '干基结算总额(万元)', '碳减排估算(tCO2e)'],
      routeSummary.map(r => [r.name, r.batches, r.dryOut, r.avgDiff, r.passRate, r.settleWan, r.carbon]),
    )
  }

  const columns = [
    { k: 'batchCode', t: '批次编号 / 厂站', w: 162, r: r => <div><div style={{ fontWeight: 700, color: '#0f172a' }}>{r.batchCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName} · {r.periodMonth}</div></div> },
    { k: 'disposalRoute', t: '资源化路线 / 接收单位', w: 235, r: r => <div><Tag c={ROUTE_META[r.disposalRoute]?.c || 'blue'}>{r.routeName}</Tag><div className="biz-muted" style={{ fontSize: 11.5, marginTop: 3 }}>{r.receiverOrg}</div></div> },
    { k: 'wetWeightInT', t: '湿泥 (进→出 t)', num: true, w: 128, r: r => <div><div style={NUM_STYLE}>{fmtVal(r.wetWeightInT, 0)} → {fmtVal(r.wetWeightOutT, 0)}</div><div className="biz-muted" style={{ fontSize: 11 }}>减量 {fmtVal(r.reductionRatePct, 1)}%</div></div> },
    { k: 'moistureInPct', t: '含水率 (进→出)', num: true, w: 126, r: r => <span style={NUM_STYLE}>{fmtVal(r.moistureInPct, 1)}% → {fmtVal(r.moistureOutPct, 1)}%</span> },
    { k: 'drySolidsInT', t: '绝干泥 (进→出 tDS)', num: true, w: 146, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{fmtVal(r.drySolidsInT, 1)} → {fmtVal(r.drySolidsOutT, 1)}</span> },
    { k: 'dryMassDiffPct', t: '守恒偏差 (%)', w: 138, r: r => {
      const d = safeNum(r.dryMassDiffPct)
      if (d > 8) return <Tag c="red" dot>{fmtVal(d, 2)}% · 禁结红线</Tag>
      if (d > 5) return <Tag c="orange" dot>{fmtVal(d, 2)}% · 预警复核</Tag>
      return <Tag c="green" dot>{fmtVal(d, 2)}% · 守恒合规</Tag>
    } },
    { k: 'heavyMetalPass', t: '重金属质检', w: 120, r: r => (r.heavyMetalPass ? <Tag c="green">合格 · {r.labCertNo || '已检'}</Tag> : <Tag c="red">不合格(禁农用)</Tag>) },
    { k: 'settlementWan', t: '干基结算 (万元)', num: true, w: 118, r: r => <span style={{ ...NUM_STYLE, fontWeight: 700, color: '#0f172a' }}>{fmtVal(r.settlementWan, 2)}</span> },
    { k: 'carbonOffsetTco2e', t: '碳减排 (tCO₂e)', num: true, w: 110, r: r => <span style={{ ...NUM_STYLE, color: '#059669', fontWeight: 600 }}>{fmtVal(r.carbonOffsetTco2e, 1)}</span> },
    { k: 'batchStatus', t: '状态', w: 118, r: r => {
      const m = BATCH_STATUS[r.batchStatus] ?? { n: r.batchStatus, c: 'gray' }
      return <Tag c={m.c} dot>{m.n}</Tag>
    } },
    { k: 'op', t: '操作', w: 185, fixed: 'right', r: r => <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
      <Btn sm kind="link" icon="eye" onClick={() => setDrawerId(r.id)}>天平/结算单</Btn>
      {canOperate && r.batchStatus !== 'settled' && <Btn sm kind={r.dryMassDiffPct > 8 ? 'danger' : 'soft'} icon={r.dryMassDiffPct > 8 ? 'alert' : 'check'}
        onClick={() => setSettleDlg({ id: r.id, batchCode: r.batchCode, diffPct: r.dryMassDiffPct, settleWan: r.settlementWan, dispute: r.dryMassDiffPct > 8, note: '' })}>
        {r.dryMassDiffPct > 8 ? '转争议' : '结算'}
      </Btn>}
    </div> },
  ]

  const slOv = ov?.sludge
  const detail = detSt.data

  return <div>
    <FilterBar right={<>
      <Btn sm icon="refresh" onClick={reloadAll}>刷新数据</Btn>
      <Btn sm icon="file" onClick={exportSludgeCsv}>导出 CSV</Btn>
      {canOperate && <Btn sm kind="soft" icon="layers" onClick={openSyncFromManifests}>从五联单汇总生成批次</Btn>}
      {canOperate && <Btn sm kind="pri" icon="plus" onClick={openCreateFromWorkbench}>登记资源化批次</Btn>}
    </>}>
      <PlantSelect bizType="wwtp" value={plantId} onChange={setPlantId} plants={plants} />
      <Select value={period} onChange={setPeriod} all="全部月份" style={{ width: 132 }} options={[thisMonth(), '2026-11', '2026-10']} />
      <Select value={routeFilter} onChange={setRouteFilter} all="全部处置路线" style={{ width: 152 }} options={ROUTE_OPTIONS} />
      <Select value={statusFilter} onChange={setStatusFilter} all="全部状态" style={{ width: 132 }}
        options={Object.entries(BATCH_STATUS).map(([v, m]) => ({ v, n: m.n }))} />
      <Check checked={onlyWarn} onChange={setOnlyWarn}>仅看偏差 &gt;5%</Check>
      <Search value={keyword} onChange={setKeyword} placeholder="批次号/处置单位/证号" />
    </FilterBar>

    {/* 顶部「湿泥→绝干泥质量守恒与资源化效益实时核算台」 */}
    <Card title="湿泥 → 绝干泥质量守恒与资源化效益实时核算台" sub="基于绝干质量守恒公式 Dry = Wet × (1 − 含水率)，实时核验减量率、碳减排与硬门禁" icon="sliders" style={{ marginBottom: 14 }}
      ext={<Btn sm kind="pri" icon="arrowRight" onClick={openCreateFromWorkbench}>带入新建批次登记</Btn>}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: '10px 14px', marginBottom: 12 }}>
        <Field label="资源化处置路线">
          <Select value={wbForm.disposalRoute} onChange={v => setWbForm(f => ({ ...f, disposalRoute: v, unitPriceDryYuanT: String(ROUTE_META[v]?.priceRef ?? 1000) }))} options={ROUTE_OPTIONS} />
        </Field>
        <Field label="进泥湿重 (t)" hint="干化前脱水污泥"><Input type="number" value={wbForm.wetWeightInT} onChange={v => setWbForm(f => ({ ...f, wetWeightInT: v }))} /></Field>
        <Field label="进泥含水率 (%)" hint="典型 78%~82%"><Input type="number" step="0.1" value={wbForm.moistureInPct} onChange={v => setWbForm(f => ({ ...f, moistureInPct: v }))} /></Field>
        <Field label="出厂湿重 (t)" hint="干化后外运泥量"><Input type="number" value={wbForm.wetWeightOutT} onChange={v => setWbForm(f => ({ ...f, wetWeightOutT: v }))} /></Field>
        <Field label="出厂含水率 (%)" hint={ROUTE_META[wbForm.disposalRoute]?.moistTip}><Input type="number" step="0.1" value={wbForm.moistureOutPct} onChange={v => setWbForm(f => ({ ...f, moistureOutPct: v }))} /></Field>
        <Field label="干基低位热值 (kcal/kg)" hint={ROUTE_META[wbForm.disposalRoute]?.heatTip}><Input type="number" value={wbForm.heatValueKcalKg} onChange={v => setWbForm(f => ({ ...f, heatValueKcalKg: v }))} /></Field>
        <Field label="绝干泥单价 (元/tDS)"><Input type="number" value={wbForm.unitPriceDryYuanT} onChange={v => setWbForm(f => ({ ...f, unitPriceDryYuanT: v }))} /></Field>
        <Field label="GB 4284 / CJ/T 309 重金属检验">
          <div style={{ paddingTop: 6 }}>
            <Check checked={wbForm.heavyMetalPass} onChange={v => setWbForm(f => ({ ...f, heavyMetalPass: v }))}>重金属及浸出指标合格</Check>
          </div>
        </Field>
      </div>

      {wbCalc.errors.length > 0 && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>
        {wbCalc.errors.join('；')}
      </div>}

      {wbCalc.dryIn != null && <div style={{
        display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(135px, 1fr))', gap: 10,
        padding: '10px 14px', borderRadius: 8,
        background: wbCalc.massCritical ? '#fef2f2' : wbCalc.massWarn ? '#fffbeb' : '#f0fdf4',
        border: `1px solid ${wbCalc.massCritical ? '#fecaca' : wbCalc.massWarn ? '#fde68a' : '#bbf7d0'}`,
      }}>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>进泥绝干量</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 15, color: '#1d4ed8' }}>{fmtVal(wbCalc.dryIn, 2)} tDS</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>外运绝干量</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 15, color: '#0f172a' }}>{fmtVal(wbCalc.dryOut, 2)} tDS</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>蒸发脱除水分</div><div style={{ ...NUM_STYLE, fontWeight: 600, fontSize: 15 }}>{fmtVal(wbCalc.waterRemoved, 1)} t</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>湿泥减量率</div><div style={{ ...NUM_STYLE, fontWeight: 600, fontSize: 15 }}>{fmtVal(wbCalc.reductionPct, 1)}%</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>干基守恒偏差率</div><div style={{ ...NUM_STYLE, fontWeight: 800, fontSize: 15, color: wbCalc.massCritical ? '#dc2626' : wbCalc.massWarn ? '#d97706' : '#059669' }}>{fmtVal(wbCalc.diffPct, 2)}%</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>预计干基结算额</div><div style={{ ...NUM_STYLE, fontWeight: 800, fontSize: 15, color: '#0f172a' }}>{fmtVal(wbCalc.settleWan, 2)} 万元</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>碳减排效益</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 15, color: '#059669' }}>{fmtVal(wbCalc.carbonTco2e, 1)} tCO₂e</div></div>
      </div>}

      {wbEcon && <div style={{
        marginTop: 10, display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 10,
        padding: '10px 14px', borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0', fontSize: 12.5, alignItems: 'center',
      }}>
        <div>
          <span className="biz-muted">运距 (km) / 蒸汽价 (元/t)：</span>
          <div style={{ display: 'flex', gap: 6, marginTop: 4 }}>
            <Input type="number" value={wbForm.transportDistKm} onChange={v => setWbForm(f => ({ ...f, transportDistKm: v }))} style={{ width: 70, padding: '3px 6px' }} />
            <Input type="number" value={wbForm.steamPriceYuanT} onChange={v => setWbForm(f => ({ ...f, steamPriceYuanT: v }))} style={{ width: 76, padding: '3px 6px' }} />
          </div>
        </div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>湿泥直运 → 干化后运费</div><div style={NUM_STYLE}>{fmtVal(wbEcon.rawFreightWan, 2)} → <strong>{fmtVal(wbEcon.driedFreightWan, 2)} 万</strong></div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>干化节省外运成本</div><div style={{ ...NUM_STYLE, color: '#059669', fontWeight: 700 }}>¥ {fmtVal(wbEcon.freightSavedWan, 2)} 万元</div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>预估干化耗汽 (1.15t/t水)</div><div style={NUM_STYLE}>{fmtVal(wbEcon.steamTon, 0)} t / <strong>{fmtVal(wbEcon.steamCostWan, 2)} 万</strong></div></div>
        <div><div className="biz-muted" style={{ fontSize: 11 }}>运输环节减排估算</div><div style={{ ...NUM_STYLE, color: '#0284c7', fontWeight: 700 }}>{fmtVal(wbEcon.freightCo2Saved, 2)} tCO₂e</div></div>
      </div>}
    </Card>

    {/* 顶部 6 项核心 KPI */}
    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(185px, 1fr))' }}>
      <Stat k="外运绝干泥总量" v={slOv ? fmtVal(slOv.totalDryOutT, 1) : '--'} unit="tDS"
        icon="box" tone="blue" sub={`进泥绝干 ${fmtVal(slOv?.totalDryInT, 1)} tDS · ${slOv?.batchCount ?? 0} 批`} />
      <Stat k="污泥综合资源化率" v={slOv ? fmtVal(slOv.resourceRatePct, 1) : '--'} unit="%"
        icon="leaf" tone="green" color="#059669" sub="无害化焚烧/制砖/水泥窑/堆肥" />
      <Stat k="干基守恒达标率 (≤5%)" v={slOv ? fmtVal(slOv.massComplianceRate, 1) : '--'} unit="%"
        icon="shield" tone={safeNum(slOv?.massCriticalCount) > 0 ? 'red' : 'green'}
        color={safeNum(slOv?.massCriticalCount) > 0 ? '#dc2626' : '#059669'}
        sub={`预警 ${slOv?.massWarnCount ?? 0} 批 · >8%红线 ${slOv?.massCriticalCount ?? 0} 批`} />
      <Stat k="平均干化减量率" v={slOv ? fmtVal(slOv.avgReductionRate, 1) : '--'} unit="%"
        icon="trendDown" tone="aqua" sub={`湿泥 ${fmtVal(slOv?.totalWetInT, 0)}t → ${fmtVal(slOv?.totalWetOutT, 0)}t`} />
      <Stat k="绝干基结算总额" v={slOv ? fmtVal(slOv.totalSettlementWan, 2) : '--'} unit="万元"
        icon="money" tone="orange" sub={`重金属质检合格率 ${fmtVal(slOv?.heavyMetalRate, 1)}%`} />
      <Stat k="替代碳减排总量" v={slOv ? fmtVal(slOv.totalCarbonTco2e, 1) : '--'} unit="tCO₂e"
        icon="spark" tone="purple" color="#059669" sub="替代燃煤/粘土原料折算" />
    </div>

    {/* 双 ECharts 图表 */}
    {tab !== 'manifests' && (
      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="四种资源化处置路线绝干泥量占比" sub="按绝干吨 tDS 口径统计" icon="chart">
          <BizChart option={routePieOption} height={270} />
        </Card>
        <Card title="各厂干化减量率与干基守恒偏差监测" sub="虚线：5%预警 / 8%禁结红线" icon="activity">
          <BizChart option={plantBalanceOption} height={270} />
        </Card>
      </div>
    )}

    {focusId > 0 && tab === 'batches' && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          正在定位待办单据 <b>#{focusId}</b>
        </span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs value={tab} onChange={k => setQs({ tab: k })} items={[
      { k: 'batches', n: '污泥干基质量守恒与资源化结算台账', c: rawRows.filter(x => x.dryMassDiffPct > 8).length, icon: 'clipboard' },
      { k: 'standards', n: '处置路线国标泥质红线与效益对标', c: 4, icon: 'book' },
      { k: 'manifests', n: '污泥五联单溯源', icon: 'route' },
    ]} />

    {tab === 'batches' && <Card title="污泥干化减量与干基结算批次台账" sub={`共 ${rows.length} 批 · 偏差 >8% 严禁直接结算`} flush icon="file"
      ext={<div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
        <Btn sm kind={!statusFilter && !onlyWarn ? 'soft' : undefined} onClick={() => { setStatusFilter(''); setOnlyWarn(false) }}>全部 {statusCounts.all}</Btn>
        <Btn sm kind={statusFilter === 'draft' ? 'soft' : undefined} onClick={() => setStatusFilter('draft')}>待复核 {statusCounts.draft}</Btn>
        <Btn sm kind={statusFilter === 'lab_checked' ? 'soft' : undefined} onClick={() => setStatusFilter('lab_checked')}>待结算 {statusCounts.lab_checked}</Btn>
        <Btn sm kind={statusFilter === 'settled' ? 'soft' : undefined} onClick={() => setStatusFilter('settled')}>已结算 {statusCounts.settled}</Btn>
        <Btn sm kind={statusFilter === 'disputed' ? 'danger' : undefined} onClick={() => setStatusFilter('disputed')}>争议 {statusCounts.disputed}</Btn>
        {statusCounts.crit8 > 0 && <Tag c="red" dot>红线超8%: {statusCounts.crit8}</Tag>}
      </div>}>
      <Table columns={columns} rows={rows} loading={listSt.loading} selected={focusId > 0 ? focusId : null} onRow={r => setDrawerId(r.id)} empty="暂无符合条件的污泥资源化批次" />
    </Card>}

    {tab === 'manifests' && (
      <Suspense fallback={<Loading />}><SludgeManifest /></Suspense>
    )}

    {tab === 'standards' && <>
      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        {Object.entries(ROUTE_META).map(([k, m]) => (
          <Card key={k} title={m.n} icon="shield" ext={<Tag c={m.c}>{m.compostBan ? '重金属一票否决' : '高温矿化/固化'}</Tag>}>
            <div style={{ fontSize: 13, lineHeight: 1.75 }}>
              <div><span className="biz-muted">执行标准：</span><strong>{m.std}</strong></div>
              <div><span className="biz-muted">推荐出厂含水率：</span>{m.moistTip}　|　<span className="biz-muted">热值/指标：</span>{m.heatTip}</div>
              <div><span className="biz-muted">参考绝干单价：</span><strong>¥ {fmtVal(m.priceRef, 0)} / tDS</strong></div>
              <div><span className="biz-muted">碳减排折算系数：</span><span style={{ color: '#059669' }}>{m.carbonDesc}</span></div>
            </div>
          </Card>
        ))}
      </div>
      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="各路线绝干结算额与碳减排效益对比" icon="chart">
          <BizChart option={routeBenefitOption} height={260} />
        </Card>
        <Card title="处置路线运行实绩汇总" flush icon="list" ext={<Btn sm icon="file" onClick={exportRouteSummaryCsv}>导出对标</Btn>}>
          <Table rows={routeSummary} rowKey="route" columns={[
            { k: 'name', t: '资源化路线', w: 140 },
            { k: 'batches', t: '批次', num: true, w: 62 },
            { k: 'dryOut', t: '绝干量(tDS)', num: true, w: 102, r: r => fmtVal(r.dryOut, 1) },
            { k: 'avgDiff', t: '均偏差(%)', num: true, w: 86, r: r => `${fmtVal(r.avgDiff, 2)}%` },
            { k: 'passRate', t: '重金属合格', num: true, w: 92, r: r => `${fmtVal(r.passRate, 1)}%` },
            { k: 'settleWan', t: '结算(万)', num: true, w: 86, r: r => fmtVal(r.settleWan, 2) },
          ]} />
        </Card>
      </div>
      <Card title="各净化厂污泥干基质量守恒与减量率对标台账" sub="按厂站汇总湿泥减量率、绝干质量守恒达标率及碳减排总量" flush icon="factory">
        <Table rows={plantBalanceRows} rowKey="plantId" columns={[
          { k: 'plantName', t: '厂站名称', w: 160 },
          { k: 'batches', t: '批次数', num: true, w: 72 },
          { k: 'wetIn', t: '湿泥进量(t)', num: true, w: 106, r: r => fmtVal(r.wetIn, 1) },
          { k: 'wetOut', t: '湿泥出量(t)', num: true, w: 106, r: r => fmtVal(r.wetOut, 1) },
          { k: 'reductionPct', t: '综合减量率', num: true, w: 100, r: r => <Tag c="blue">{fmtVal(r.reductionPct, 1)}%</Tag> },
          { k: 'dryIn', t: '进泥绝干(tDS)', num: true, w: 112, r: r => fmtVal(r.dryIn, 1) },
          { k: 'dryOut', t: '外运绝干(tDS)', num: true, w: 112, r: r => fmtVal(r.dryOut, 1) },
          { k: 'compliancePct', t: '守恒达标率', num: true, w: 102, r: r => <Tag c={r.compliancePct >= 80 ? 'green' : 'orange'}>{fmtVal(r.compliancePct, 1)}%</Tag> },
          { k: 'maxDiff', t: '最大偏差(%)', num: true, w: 102, r: r => <span style={{ ...NUM_STYLE, color: r.maxDiff > 8 ? '#dc2626' : r.maxDiff > 5 ? '#d97706' : '#059669', fontWeight: 600 }}>{fmtVal(r.maxDiff, 2)}%</span> },
          { k: 'carbon', t: '碳减排(tCO₂e)', num: true, w: 112, r: r => fmtVal(r.carbon, 1) },
          { k: 'settleWan', t: '结算总额(万)', num: true, w: 112, r: r => <strong>{fmtVal(r.settleWan, 2)}</strong> },
        ]} empty="暂无各厂汇总数据" />
      </Card>
    </>}

    {/* 污泥干基结算详情 Drawer (width=820) */}
    {drawerId && <Drawer width={820} title={detail?.batch ? `污泥干基结算与质量守恒核验 · ${detail.batch.batchCode}` : '批次详情'}
      sub={detail?.batch ? `${detail.batch.plantName} · ${detail.batch.routeName} · ${detail.batch.receiverOrg}` : ''}
      onClose={() => setDrawerId(null)}
      footer={detail?.batch && <>
        <Btn icon="file" onClick={() => openSludgeSettlementPrint(detail)}>打印《污泥干基资源化处置月度结算单》</Btn>
        {canOperate && detail.batch.batchStatus !== 'settled' && <>
          <Btn kind="danger" icon="alert" onClick={() => setSettleDlg({ id: detail.batch.id, batchCode: detail.batch.batchCode, diffPct: detail.batch.dryMassDiffPct, settleWan: detail.batch.settlementWan, dispute: true, note: '' })}>转偏差争议挂账</Btn>
          <Btn kind="ok" icon="check" disabled={detail.batch.dryMassDiffPct > 8} onClick={() => setSettleDlg({ id: detail.batch.id, batchCode: detail.batch.batchCode, diffPct: detail.batch.dryMassDiffPct, settleWan: detail.batch.settlementWan, dispute: false, note: '地磅与实验室含水率/重金属报告双核通过，同意按绝干基结算。' })}>执行干基结算锁账</Btn>
        </>}
        <Btn onClick={() => setDrawerId(null)}>关闭</Btn>
      </>}>
      {detSt.loading && !detail ? <Loading st={detSt} /> : detail?.batch && <>
        <Steps {...batchSteps(detail.batch)} />
        <div style={{ marginTop: 12, marginBottom: 12 }}>
          <MassBalanceScale
            dryIn={detail.batch.drySolidsInT}
            dryOut={detail.batch.drySolidsOutT}
            diffPct={detail.batch.dryMassDiffPct}
            waterRemoved={detail.balance?.waterRemovedT}
            moistIn={detail.batch.moistureInPct}
            moistOut={detail.batch.moistureOutPct}
          />
        </div>

        <div className="biz-grid2" style={{ marginBottom: 12 }}>
          {/* 重金属检测 GB 4284 / CJ/T 309 核验卡 */}
          <Card title="重金属检测 GB 4284 / CJ/T 309 核验卡" icon="flask">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
              <span className="biz-muted">第三方检测报告编号</span>
              <strong>{detail.batch.labCertNo || '待备案'}</strong>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
              <span className="biz-muted">重金属及浸出指标判定</span>
              {detail.batch.heavyMetalPass ? <Tag c="green" dot>检验合格</Tag> : <Tag c="red" dot>不合格（严禁土地利用）</Tag>}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
              <span className="biz-muted">好氧堆肥土地利用准入</span>
              {detail.balance?.compostEligible ? <Tag c="green">允许用于园林基质</Tag> : <Tag c="red">禁止农用/堆肥，强制焚烧</Tag>}
            </div>
            <div className="biz-muted" style={{ fontSize: 12, borderTop: '1px dashed #e2e8f0', paddingTop: 6 }}>
              执行标准：{detail.balance?.standardRef}
            </div>
          </Card>

          {/* 碳减排效益与结算核定卡 */}
          <Card title="碳减排效益与绝干基结算核定" icon="leaf">
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginBottom: 8 }}>
              <div><div className="biz-muted" style={{ fontSize: 11.5 }}>干基低位热值</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16 }}>{fmtVal(detail.batch.heatValueKcalKg, 0)} <small>kcal/kg</small></div></div>
              <div><div className="biz-muted" style={{ fontSize: 11.5 }}>替代碳减排估算</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16, color: '#059669' }}>{fmtVal(detail.batch.carbonOffsetTco2e, 2)} <small>tCO₂e</small></div></div>
              <div><div className="biz-muted" style={{ fontSize: 11.5 }}>绝干合同单价</div><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16 }}>¥ {fmtVal(detail.batch.unitPriceDryYuanT, 0)} <small>/tDS</small></div></div>
              <div><div className="biz-muted" style={{ fontSize: 11.5 }}>应结干基总额</div><div style={{ ...NUM_STYLE, fontWeight: 800, fontSize: 18, color: '#1d4ed8' }}>{fmtVal(detail.batch.settlementWan, 2)} <small>万元</small></div></div>
            </div>
            <div className="biz-muted" style={{ fontSize: 12, borderTop: '1px dashed #e2e8f0', paddingTop: 6 }}>
              {ROUTE_META[detail.batch.disposalRoute]?.carbonDesc}
            </div>
          </Card>
        </div>

        <Card title="干基质量守恒与结算精算推导公式" icon="file" style={{ marginBottom: 12 }}>
          <div style={{ fontSize: 12.5, lineHeight: 1.7, background: '#f8fafc', padding: '10px 12px', borderRadius: 6, border: '1px solid #e2e8f0' }}>
            {detail.balance?.settleFormula}
          </div>
          {detail.batch.note && <div style={{ marginTop: 10, fontSize: 12.5, color: '#334155' }}>
            <strong>备注与核查记录：</strong>{detail.batch.note}
          </div>}
        </Card>

        <Card title={`溯源污泥五联单清单（${(detail.linkedManifests || []).length} 单）`} icon="route" flush style={{ marginBottom: 12 }}>
          <Table
            rows={detail.linkedManifests || []}
            empty="本批次暂无关联五联单，可通过顶部「从五联单汇总生成批次」自动溯源归集"
            columns={[
              { k: 'manifestNo', t: '联单编号', w: 150, r: m => <b style={NUM_STYLE}>{m.manifestNo || m.code || `#${m.id}`}</b> },
              { k: 'shipDate', t: '转运日期', w: 104, r: m => <span style={NUM_STYLE}>{m.shipDate || m.transportDate || '--'}</span> },
              { k: 'truckPlate', t: '运输车辆', w: 102, r: m => m.truckPlate || m.vehicleNo || '--' },
              { k: 'receiverName', t: '接收处置单位', r: m => m.receiverName || m.receiverOrg || m.destination || '--' },
              { k: 'wetTon', t: '过磅湿重(t)', num: true, w: 104, r: m => <span style={NUM_STYLE}>{fmtVal(m.wetTon ?? m.weightTon ?? m.netWeightT, 2)}</span> },
              { k: 'moisturePct', t: '含水率', num: true, w: 80, r: m => <span style={NUM_STYLE}>{m.moisturePct != null ? `${fmtVal(m.moisturePct, 1)}%` : '--'}</span> },
              { k: 'status', t: '联单状态', w: 92, r: m => <Tag c="blue">{m.statusName || m.status || '已签收'}</Tag> },
            ]}
          />
        </Card>

        <AttachPanel bizType="sludge" bizId={detail.batch.id} plantId={detail.batch.plantId} canEdit={canOperate} title="佐证附件与影像留档" />
      </>}
    </Drawer>}

    {/* 从五联单汇总生成批次 Modal */}
    {syncDlg && <Modal width={640} title="从污泥五联单汇总生成干基结算批次" onClose={() => setSyncDlg(null)}
      footer={<><Btn onClick={() => setSyncDlg(null)}>取消</Btn><Btn kind="pri" loading={busy} icon="layers" onClick={submitSyncFromManifests}>汇总五联单并生成批次</Btn></>}>
      <div className="biz-alert biz-ok" style={{ marginBottom: 12 }}>
        系统将按选定产泥厂站与核算月份自动汇总已签收的 <b>污泥五联单</b> 过磅湿重，结合含水率与热值参数生成干基结算批次并建立溯源关联。
      </div>
      <div className="biz-form">
        <Field label="产泥厂站" req><PlantSelect bizType="wwtp" all={false} value={syncDlg.plantId} onChange={v => setSyncDlg(f => ({ ...f, plantId: v }))} plants={plants} /></Field>
        <Field label="核算月份" req><Input type="month" value={syncDlg.periodMonth} onChange={v => setSyncDlg(f => ({ ...f, periodMonth: v }))} /></Field>
        <Field label="资源化处置路线" req><Select value={syncDlg.disposalRoute} onChange={v => setSyncDlg(f => ({ ...f, disposalRoute: v, unitPriceDryYuanT: String(ROUTE_META[v]?.priceRef ?? f.unitPriceDryYuanT) }))} options={ROUTE_OPTIONS} /></Field>
        <Field label="绝干泥吨单价 (元/tDS)" req><Input type="number" value={syncDlg.unitPriceDryYuanT} onChange={v => setSyncDlg(f => ({ ...f, unitPriceDryYuanT: v }))} /></Field>
        <Field label="进泥含水率 (%)" req><Input type="number" step="0.1" value={syncDlg.moistureInPct} onChange={v => setSyncDlg(f => ({ ...f, moistureInPct: v }))} /></Field>
        <Field label="出厂含水率 (%)" req><Input type="number" step="0.1" value={syncDlg.moistureOutPct} onChange={v => setSyncDlg(f => ({ ...f, moistureOutPct: v }))} /></Field>
        <Field label="干基低位热值 (kcal/kg)"><Input type="number" value={syncDlg.heatValueKcalKg} onChange={v => setSyncDlg(f => ({ ...f, heatValueKcalKg: v }))} /></Field>
        <Field label="第三方质检报告编号"><Input value={syncDlg.labCertNo} onChange={v => setSyncDlg(f => ({ ...f, labCertNo: v }))} /></Field>
        <Field label="重金属检验结论" full>
          <Check checked={syncDlg.heavyMetalPass} onChange={v => setSyncDlg(f => ({ ...f, heavyMetalPass: v }))}>GB 4284 / CJ/T 309 重金属及浸出指标合格</Check>
        </Field>
      </div>
    </Modal>}

    {/* 新增污泥资源化批次 Modal */}
    {createDlg && <Modal width={680} title="登记污泥干化减量与资源化处置批次" onClose={() => setCreateDlg(null)}
      footer={<><Btn onClick={() => setCreateDlg(null)}>取消</Btn><Btn kind="pri" loading={busy} disabled={createCalc && !createCalc.valid} onClick={submitCreate}>保存批次台账</Btn></>}>
      <div className="biz-form">
        <Field label="产泥厂站" req><PlantSelect bizType="wwtp" all={false} value={createDlg.plantId} onChange={v => setCreateDlg(f => ({ ...f, plantId: v }))} plants={plants} /></Field>
        <Field label="核算月份" req><Input value={createDlg.periodMonth} onChange={v => setCreateDlg(f => ({ ...f, periodMonth: v }))} placeholder="YYYY-MM" /></Field>
        <Field label="资源化处置路线" req><Select value={createDlg.disposalRoute} onChange={v => setCreateDlg(f => ({ ...f, disposalRoute: v }))} options={ROUTE_OPTIONS} /></Field>
        <Field label="接收处置单位" req><Input value={createDlg.receiverOrg} onChange={v => setCreateDlg(f => ({ ...f, receiverOrg: v }))} placeholder="如：苏州工业园区蓝天热电有限公司" /></Field>
        <Field label="进泥湿重 (t)" req><Input type="number" value={createDlg.wetWeightInT} onChange={v => setCreateDlg(f => ({ ...f, wetWeightInT: v }))} /></Field>
        <Field label="进泥含水率 (%)" req><Input type="number" step="0.1" value={createDlg.moistureInPct} onChange={v => setCreateDlg(f => ({ ...f, moistureInPct: v }))} /></Field>
        <Field label="出厂湿重 (t)" req><Input type="number" value={createDlg.wetWeightOutT} onChange={v => setCreateDlg(f => ({ ...f, wetWeightOutT: v }))} /></Field>
        <Field label="出厂含水率 (%)" req><Input type="number" step="0.1" value={createDlg.moistureOutPct} onChange={v => setCreateDlg(f => ({ ...f, moistureOutPct: v }))} /></Field>
        <Field label="干基低位热值 (kcal/kg)"><Input type="number" value={createDlg.heatValueKcalKg} onChange={v => setCreateDlg(f => ({ ...f, heatValueKcalKg: v }))} /></Field>
        <Field label="绝干泥吨单价 (元/tDS)" req><Input type="number" value={createDlg.unitPriceDryYuanT} onChange={v => setCreateDlg(f => ({ ...f, unitPriceDryYuanT: v }))} /></Field>
        <Field label="第三方质检报告编号"><Input value={createDlg.labCertNo} onChange={v => setCreateDlg(f => ({ ...f, labCertNo: v }))} /></Field>
        <Field label="重金属检验结论">
          <div style={{ paddingTop: 6 }}><Check checked={createDlg.heavyMetalPass} onChange={v => setCreateDlg(f => ({ ...f, heavyMetalPass: v }))}>GB 4284 / CJ/T 309 合格</Check></div>
        </Field>
        <Field label="备注与核查说明" full><Area rows={2} value={createDlg.note} onChange={v => setCreateDlg(f => ({ ...f, note: v }))} /></Field>
      </div>
      {createCalc?.errors?.length > 0 && <div className="biz-alert biz-err" style={{ marginTop: 10 }}>{createCalc.errors.join('；')}</div>}
      {createCalc?.dryIn != null && <div style={{
        marginTop: 10, padding: '8px 12px', borderRadius: 6, fontSize: 12.5,
        background: createCalc.massCritical ? '#fef2f2' : '#f8fafc',
        border: `1px solid ${createCalc.massCritical ? '#fecaca' : '#cbd5e1'}`,
      }}>
        实时核算：进泥绝干 <strong>{fmtVal(createCalc.dryIn, 2)} tDS</strong> vs 外运绝干 <strong>{fmtVal(createCalc.dryOut, 2)} tDS</strong> · 偏差 <strong>{fmtVal(createCalc.diffPct, 2)}%</strong> · 结算 <strong>{fmtVal(createCalc.settleWan, 2)} 万元</strong> · 碳减排 <strong>{fmtVal(createCalc.carbonTco2e, 1)} tCO₂e</strong>
      </div>}
    </Modal>}

    {/* 结算 / 转争议挂账 Modal */}
    {settleDlg && <Modal width={520} title={`${settleDlg.dispute ? '转质量偏差争议挂账' : '确认干基结算锁账'} · ${settleDlg.batchCode}`} onClose={() => setSettleDlg(null)}
      footer={<><Btn onClick={() => setSettleDlg(null)}>取消</Btn><Btn kind={settleDlg.dispute ? 'danger' : 'ok'} loading={busy} disabled={settleDlg.dispute && !settleDlg.note.trim()} onClick={submitSettle}>{settleDlg.dispute ? '确认挂账留痕' : '确认结算锁账'}</Btn></>}>
      {settleDlg.diffPct > 8 ? <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
        当前批次干基质量守恒偏差率达 <strong>{fmtVal(settleDlg.diffPct, 2)}%</strong>（超过 8.0% 硬门禁红线），禁止直接结算！请填写地磅/含水率异常核查结论并转争议处理。
      </div> : <div className="biz-alert biz-ok" style={{ marginBottom: 12 }}>
        当前批次干基偏差率 <strong>{fmtVal(settleDlg.diffPct, 2)}%</strong>，结算金额 <strong>{fmtVal(settleDlg.settleWan, 2)} 万元</strong>。
      </div>}
      <div className="biz-form biz-one">
        <Field label="处理方式">
          <div style={{ display: 'flex', gap: 16 }}>
            <Check checked={!settleDlg.dispute} disabled={settleDlg.diffPct > 8} onChange={() => setSettleDlg(f => ({ ...f, dispute: false }))}>正常干基结算锁账</Check>
            <Check checked={settleDlg.dispute} onChange={() => setSettleDlg(f => ({ ...f, dispute: true }))}>转质量偏差争议挂账</Check>
          </div>
        </Field>
        <Field label={settleDlg.dispute ? '核查结论说明（必填）' : '结算复核备注'} req={settleDlg.dispute}>
          <Area rows={3} value={settleDlg.note} onChange={v => setSettleDlg(f => ({ ...f, note: v }))} placeholder={settleDlg.dispute ? '例如：出厂磅单复核发现地磅零漂或含水率取样偏差，待第三方复秤' : '选填'} />
        </Field>
      </div>
    </Modal>}
  </div>
}
