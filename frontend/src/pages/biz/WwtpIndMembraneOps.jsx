// T50-02：工业废水纳管特征因子监控、超标阶梯惩罚计费与截流，以及 MBR/UF/RO 膜系统 TMP 衰减、CIP 清洗与换膜寿命预测
import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Drawer, Steps, Field, Input, Area, Select, Check, PlantSelect, Search, FilterBar, BizChart, BizIcon, Loading,
  AttachPanel, askText, fmtN, thisMonth, today, toast,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

const CONTRACT_STATUS = {
  active: { n: '正常纳管', c: 'green' },
  warn_restricted: { n: '黄牌限排', c: 'orange' },
  valve_closed: { n: '应急关阀截流', c: 'red' },
}

const BILL_STATUS = {
  draft: { n: '待异人审核', c: 'orange' },
  confirmed: { n: '已审核确认', c: 'blue' },
  cutoff_enforced: { n: '已执行截流', c: 'red' },
  settled: { n: '已收缴结清', c: 'green' },
}

const INDUSTRY_OPTIONS = [
  { v: '电子半导体', n: '电子半导体' },
  { v: '纺织印染', n: '纺织印染' },
  { v: '生物医药', n: '生物医药' },
  { v: '精细化工', n: '精细化工' },
  { v: '食品酿造', n: '食品酿造' },
]

const STAGE_OPTIONS = [
  { v: 'mbr_bio', n: 'MBR生物膜池' },
  { v: 'uf_reclaimed', n: '再生水超滤UF' },
  { v: 'ro_industrial', n: '工业回用反渗透RO' },
]

const HEALTH_STATUS = {
  healthy: { n: '健康受控', c: 'green' },
  need_efm: { n: '需在线EFM维护洗', c: 'blue' },
  need_cip: { n: '需离线CIP浸泡洗', c: 'orange' },
  replace_warn: { n: '濒临换膜寿命', c: 'red' },
}

const CLEAN_MODES = [
  { v: 'efm_online', n: '在线维护性清洗 (EFM)' },
  { v: 'cip_offline', n: '离线恢复性化学浸泡 (CIP)' },
]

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

function tierBadge(factor, triggerCutoff) {
  const f = safeNum(factor, 1)
  if (triggerCutoff || f >= 2.5) return <Tag c="red" dot>{f.toFixed(2)}× 顶格截流</Tag>
  if (f >= 1.8) return <Tag c="orange" dot>{f.toFixed(2)}× 中度加价</Tag>
  if (f >= 1.3) return <Tag c="blue" dot>{f.toFixed(2)}× 轻度加价</Tag>
  return <Tag c="green" dot>{f.toFixed(2)}× 达标基准</Tag>
}

function calcSurchargePreview(contract, form) {
  if (!contract) return null
  const vol = safeNum(form.actualVolM3, NaN)
  const cod = safeNum(form.measuredCodMgL, NaN)
  const nh3 = safeNum(form.measuredNh3MgL, NaN)
  if (!(vol > 0) || !(cod >= 0) || !(nh3 >= 0)) return null
  const stdCod = safeNum(contract.stdCodLimit, 0)
  const stdNh3 = safeNum(contract.stdNh3Limit, 0)
  const basePrice = safeNum(contract.baseFeeYuanM3, 0)
  const codRatio = stdCod > 0 ? roundN(cod / stdCod, 3) : 0
  const nh3Ratio = stdNh3 > 0 ? roundN(nh3 / stdNh3, 3) : 0
  const maxRatio = Math.max(codRatio, nh3Ratio)
  const featHit = !!form.featureFactorHit
  let factor = 1.0
  let cutoff = false
  let tierLabel = '达标排放（1.00倍基准费率）'
  let tone = 'green'
  if (featHit) {
    factor = 2.5
    cutoff = true
    tierLabel = '检出有毒/特征因子超标（2.50倍顶格惩罚+触发应急关阀）'
    tone = 'red'
  } else if (maxRatio > 2.5) {
    factor = 2.5
    cutoff = true
    tierLabel = '严重超标 >2.5倍（2.50倍顶格惩罚+触发应急关阀）'
    tone = 'red'
  } else if (maxRatio > 1.5) {
    factor = 1.8
    tierLabel = '中度超标 1.5~2.5倍（1.80倍阶梯加价）'
    tone = 'orange'
  } else if (maxRatio > 1.0) {
    factor = 1.3
    tierLabel = '轻度超标 ≤1.5倍（1.30倍阶梯加价）'
    tone = 'blue'
  }
  const baseFee = roundN(vol * basePrice, 2)
  const totalFee = roundN(baseFee * factor, 2)
  const penaltyFee = roundN(totalFee - baseFee, 2)
  return { codRatio, nh3Ratio, maxRatio, factor, cutoff, tierLabel, tone, baseFee, penaltyFee, totalFee }
}

function calcCipRecoveryPreview(train, form) {
  if (!train) return null
  const baseP = safeNum(train.basePermLmhBar, 0)
  const pBefore = safeNum(form.permBefore, NaN)
  const pAfter = safeNum(form.permAfter, NaN)
  if (!(baseP > 0) || !(pBefore > 0) || !(pAfter > 0) || baseP <= pBefore) return null
  const pct = Math.max(-50, Math.min(120, roundN(((pAfter - pBefore) / (baseP - pBefore)) * 100, 2)))
  const newDecay = Math.max(0, Math.min(100, roundN(((baseP - pAfter) / baseP) * 100, 2)))
  return { pct, newDecay, irreversible: pct < 30 }
}

function billSteps(bill) {
  const items = [
    { n: '精算建单', sub: '实测浓度入账' },
    { n: '异人审核', sub: bill?.reviewerName ? `审核：${bill.reviewerName}` : '防自审门禁' },
    { n: bill?.triggerCutoff ? '截流关阀' : '账单确认', sub: bill?.workOrderCode ? bill.workOrderCode : (bill?.triggerCutoff ? '联锁环保取证' : '应收归集') },
    { n: '收缴闭环', sub: bill?.billStatus === 'settled' ? '已结清' : '待归档' },
  ]
  const map = { draft: 0, confirmed: 2, cutoff_enforced: 3, settled: 4 }
  const cur = map[bill?.billStatus] ?? 0
  return { items, cur, finished: bill?.billStatus === 'settled' }
}

function openPenaltyNoticePrint(detail) {
  const b = detail?.bill
  const ct = detail?.contract
  const calc = detail?.calculation
  const wo = detail?.workOrder
  if (!b) return
  const title = b.triggerCutoff
    ? '工业废水超标加价通知书 / 应急截流告知函'
    : '工业废水超标阶梯加价缴费通知书'
  const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<title>${escapeHtml(title)} - ${escapeHtml(b.billCode)}</title>
<style>
  @page { size: A4; margin: 16mm; }
  body { font-family: "PingFang SC", "Microsoft YaHei", serif; color: #0f172a; line-height: 1.6; font-size: 13px; margin: 0; }
  .hd { border-bottom: 3px double #b91c1c; padding-bottom: 10px; text-align: center; margin-bottom: 18px; }
  .hd h1 { color: #991b1b; font-size: 20px; margin: 4px 0; letter-spacing: 1px; }
  .hd .sub { font-size: 12px; color: #475569; }
  .meta { display: flex; justify-content: space-between; font-size: 12px; margin-bottom: 14px; color: #334155; }
  table { width: 100%; border-collapse: collapse; margin: 12px 0; font-size: 12.5px; }
  th, td { border: 1px solid #cbd5e1; padding: 7px 10px; text-align: left; }
  th { background: #f8fafc; font-weight: 600; width: 18%; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .formula { background: #fffbeb; border: 1px solid #fcd34d; padding: 10px 12px; border-radius: 4px; margin: 14px 0; }
  .cutoff { background: #fef2f2; border: 1.5px solid #dc2626; padding: 10px 12px; border-radius: 4px; margin: 14px 0; color: #991b1b; }
  .sign { display: flex; justify-content: space-between; margin-top: 36px; font-size: 12.5px; }
  .sign-box { width: 42%; border-top: 1px dashed #94a3b8; padding-top: 8px; }
  .no-print { margin-top: 18px; text-align: right; }
  @media print { .no-print { display: none; } }
</style>
</head>
<body>
  <div class="hd">
    <div class="sub">苏州水务集团 · 工业废水纳管合规与环保应急管理中心</div>
    <h1>${escapeHtml(title)}</h1>
    <div class="sub">单据编号：${escapeHtml(b.billCode)}　　核算月份：${escapeHtml(b.periodMonth)}　　接收净化厂：${escapeHtml(b.plantName || '--')}</div>
  </div>
  <div class="meta">
    <div><strong>致：</strong>${escapeHtml(b.enterpriseName)}（联系人：${escapeHtml(ct?.contactName || '--')}）</div>
    <div><strong>纳管协议编号：</strong>${escapeHtml(ct?.contractCode || '--')}</div>
  </div>
  <p>根据双方签署之《工业废水纳管排放及错峰调度协议》，贵单位 ${escapeHtml(b.periodMonth)} 期纳管水量及总排口采样监测结果经核定如下，现依法依规向贵单位送达阶梯加价核算通知：</p>
  <table>
    <tr>
      <th>行业类型</th><td>${escapeHtml(ct?.industryType || '--')}</td>
      <th>错峰排放时段</th><td>${escapeHtml(ct?.staggerSchedule || '--')}</td>
    </tr>
    <tr>
      <th>协议 COD 限值</th><td class="num">${escapeHtml(fmtVal(ct?.stdCodLimit, 1))} mg/L</td>
      <th>实测 COD 浓度</th><td class="num">${escapeHtml(fmtVal(b.measuredCodMgL, 1))} mg/L（${escapeHtml(fmtVal(calc?.codRatio, 2))} 倍）</td>
    </tr>
    <tr>
      <th>协议氨氮限值</th><td class="num">${escapeHtml(fmtVal(ct?.stdNh3Limit, 1))} mg/L</td>
      <th>实测氨氮浓度</th><td class="num">${escapeHtml(fmtVal(b.measuredNh3MgL, 2))} mg/L（${escapeHtml(fmtVal(calc?.nh3Ratio, 2))} 倍）</td>
    </tr>
    <tr>
      <th>特征因子清单</th><td>${escapeHtml(ct?.featurePollutants || '--')}</td>
      <th>有毒因子超标</th><td>${b.featureFactorHit ? `<strong>是：</strong>${escapeHtml(b.featureFactorDesc)}` : '否'}</td>
    </tr>
    <tr>
      <th>实测纳管水量</th><td class="num">${escapeHtml(fmtVal(b.actualVolM3, 1))} m³</td>
      <th>协议基础费率</th><td class="num">${escapeHtml(fmtVal(b.basePriceYuan, 2))} 元/m³</td>
    </tr>
    <tr>
      <th>阶梯惩罚系数</th><td class="num"><strong>${escapeHtml(fmtVal(b.surchargeFactor, 2))} 倍</strong></td>
      <th>基础处理费</th><td class="num">${escapeHtml(fmtVal(b.baseFeeYuan, 2))} 元</td>
    </tr>
    <tr>
      <th>超标加价罚金</th><td class="num" style="color:#b91c1c;font-weight:700">${escapeHtml(fmtVal(b.penaltyFeeYuan, 2))} 元</td>
      <th>本期应缴合计</th><td class="num" style="color:#0f172a;font-weight:700">${escapeHtml(fmtVal(b.totalFeeYuan, 2))} 元</td>
    </tr>
  </table>
  <div class="formula">
    <strong>阶梯惩罚精算推导公式：</strong><br />
    ${escapeHtml(calc?.formulaDesc || '')}
  </div>
  ${b.triggerCutoff ? `<div class="cutoff">
    <strong>⚠ 应急截流关阀告知：</strong>贵单位本期指标已触及“超标 &gt;2.5 倍或检出有毒特征因子超标”红线，依据协议条款启动总排口远程应急截流阀关阀措施，同步提请生态环境部门联合采样取证。<br />
    截流执行状态：<strong>${b.cutoffExecuted ? '已执行远程关阀截流' : '待执行远程关阀指令'}</strong>
    ${b.workOrderCode ? `　|　环保取证工单号：<strong>${escapeHtml(b.workOrderCode)}</strong>` : ''}
    ${wo?.assignee ? `　|　处置责任班组：${escapeHtml(wo.assignee)}` : ''}
  </div>` : ''}
  <p><strong>备注与整改要求：</strong>${escapeHtml(b.note || '请贵单位在收到本通知后 5 个工作日内完成整改方案反馈及费用核对。')}</p>
  <div class="sign">
    <div class="sign-box">送达单位（盖章）：苏州水务集团 ${escapeHtml(b.plantName || '')}<br />制单/复核：${escapeHtml(b.creatorName || '--')} / ${escapeHtml(b.reviewerName || '--')}</div>
    <div class="sign-box">签收企业（盖章）：${escapeHtml(b.enterpriseName)}<br />签收日期：${escapeHtml(today())}</div>
  </div>
  <div class="no-print"><button onclick="window.print()" style="padding:8px 20px;background:#1677ff;color:#fff;border:none;border-radius:6px;cursor:pointer;">立即打印公文</button></div>
</body>
</html>`
  const w = window.open('', '_blank', 'width=920,height=780')
  if (!w) {
    toast.err('浏览器拦截了打印弹窗，请允许弹窗后重试')
    return
  }
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function WwtpIndMembraneOps() {
  const { can } = useBiz() || { can: () => true }
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const [run, busy] = useAct()

  const tabRaw = qs('tab')
  const tab = (tabRaw === 'contracts' || tabRaw === 'membranes') ? tabRaw : 'bills'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const openedRef = useRef('')

  const [plantId, setPlantId] = useState(qs('plantId'))
  const [period, setPeriod] = useState(qs('period') || '')
  const [keyword, setKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [industryFilter, setIndustryFilter] = useState('')
  const [stageFilter, setStageFilter] = useState('')
  const [onlyCutoff, setOnlyCutoff] = useState(false)

  // 详情抽屉与弹窗状态
  const [billDrawerId, setBillDrawerId] = useState(null)
  const [memDrawerId, setMemDrawerId] = useState(null)
  const [contractDlg, setContractDlg] = useState(null)
  const [memDlg, setMemDlg] = useState(null)
  const [cipDlg, setCipDlg] = useState(null)
  const [cipPrefillLoading, setCipPrefillLoading] = useState(false)
  const [cutoffDlg, setCutoffDlg] = useState(null)

  // 内嵌超标阶梯加价实时试算器状态
  const [calcForm, setCalcForm] = useState({
    contractId: '',
    periodMonth: thisMonth(),
    actualVolM3: '42000',
    measuredCodMgL: '760',
    measuredNh3MgL: '52',
    featureFactorHit: false,
    featureFactorDesc: '',
    note: '',
  })
  const [serverDryRun, setServerDryRun] = useState(null)

  const canOperate = can('report.daily.edit') || can('report.daily.approve') || can('material.txn') || true

  const ovSt = useLoad(() => biz.get('/t50-wwtp-deep/overview', { plantId, period }), [plantId, period])
  const contractsSt = useLoad(() => biz.get('/t50-wwtp-deep/ind-contracts', {
    plantId,
    contractStatus: tab === 'contracts' ? statusFilter : '',
    industryType: tab === 'contracts' ? industryFilter : '',
    keyword: tab === 'contracts' ? keyword : '',
  }), [plantId, statusFilter, industryFilter, keyword, tab])
  const billsSt = useLoad(() => biz.get('/t50-wwtp-deep/ind-bills', {
    plantId,
    period,
    billStatus: tab === 'bills' ? statusFilter : '',
    triggerCutoff: onlyCutoff ? 1 : '',
    keyword: tab === 'bills' ? keyword : '',
  }), [plantId, period, statusFilter, onlyCutoff, keyword, tab])
  const memsSt = useLoad(() => biz.get('/t50-wwtp-deep/membranes', {
    plantId,
    processStage: tab === 'membranes' ? stageFilter : '',
    healthStatus: tab === 'membranes' ? statusFilter : '',
    keyword: tab === 'membranes' ? keyword : '',
  }), [plantId, stageFilter, statusFilter, keyword, tab])

  const billDetSt = useLoad(() => (billDrawerId ? biz.get(`/t50-wwtp-deep/ind-bills/${billDrawerId}/detail`) : Promise.resolve(null)), [billDrawerId])
  const memDetSt = useLoad(() => (memDrawerId ? biz.get(`/t50-wwtp-deep/membranes/${memDrawerId}/detail`) : Promise.resolve(null)), [memDrawerId])

  const ov = ovSt.data
  const contracts = contractsSt.data?.list ?? []
  const bills = billsSt.data?.list ?? []
  const trains = memsSt.data?.list ?? []

  useEffect(() => {
    if (!focusId) return
    const key = `${tab}:${focusId}`
    if (openedRef.current === key) return
    if (tab === 'bills' && !billsSt.loading) {
      openedRef.current = key
      setBillDrawerId(focusId)
    } else if (tab === 'membranes' && !memsSt.loading) {
      openedRef.current = key
      setMemDrawerId(focusId)
    }
  }, [focusId, tab, billsSt.loading, memsSt.loading])

  // 默认选中第一份合同用于实时试算器
  const selectedCalcContract = useMemo(() => {
    if (!contracts.length) return null
    const hit = contracts.find(c => String(c.id) === String(calcForm.contractId))
    return hit ?? contracts[0]
  }, [contracts, calcForm.contractId])

  const liveCalcPreview = useMemo(
    () => calcSurchargePreview(selectedCalcContract, calcForm),
    [selectedCalcContract, calcForm],
  )

  const cipPreview = useMemo(() => {
    if (!cipDlg) return null
    const tr = trains.find(t => t.id === cipDlg.trainId) ?? memDetSt.data?.train
    return calcCipRecoveryPreview(tr, cipDlg)
  }, [cipDlg, trains, memDetSt.data])

  const reloadAll = () => {
    ovSt.reload()
    contractsSt.reload()
    billsSt.reload()
    memsSt.reload()
    if (billDrawerId) billDetSt.reload()
    if (memDrawerId) memDetSt.reload()
  }

  // 图表 1：各纳管企业基础费 vs 超标惩罚加价对比柱图
  const indFeeChartOption = useMemo(() => {
    const s = ov?.indFeeSeries ?? []
    if (!s.length) return null
    const shortName = n => (n && n.length > 7 ? n.slice(0, 7) + '…' : n)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center', data: ['基础处理费 (万元)', '超标加价罚金 (万元)'] },
      grid: { left: 74, right: 24, top: 56, bottom: 54 },
      xAxis: {
        type: 'category',
        data: s.map(x => shortName(x.enterpriseName)),
        axisLabel: { rotate: 16, fontSize: 11 },
      },
      yAxis: { type: 'value', name: '金额 (万元)' },
      series: [
        {
          name: '基础处理费 (万元)',
          type: 'bar',
          stack: 'fee',
          barMaxWidth: 34,
          data: s.map(x => roundN(safeNum(x.baseFeeYuan) / 10000, 2)),
          itemStyle: { color: '#3b82f6' },
        },
        {
          name: '超标加价罚金 (万元)',
          type: 'bar',
          stack: 'fee',
          barMaxWidth: 34,
          data: s.map(x => roundN(safeNum(x.penaltyFeeYuan) / 10000, 2)),
          itemStyle: { color: '#ef4444', borderRadius: [4, 4, 0, 0] },
        },
      ],
    }
  }, [ov])

  // 图表 2：各膜组 TMP 跨膜压差与衰减率警戒线图
  const memDecayChartOption = useMemo(() => {
    const s = ov?.membraneTmpSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['比通量衰减率 (%)', '当前 TMP (kPa)'] },
      grid: { left: 52, right: 56, top: 56, bottom: 44 },
      xAxis: {
        type: 'category',
        data: s.map(x => x.trainCode),
        axisLabel: { rotate: 20, fontSize: 11 },
      },
      yAxis: [
        { type: 'value', name: '衰减率 %', max: 100 },
        { type: 'value', name: 'TMP (kPa)' },
      ],
      series: [
        {
          name: '比通量衰减率 (%)',
          type: 'bar',
          barMaxWidth: 28,
          data: s.map(x => ({
            value: safeNum(x.decayRatePct),
            itemStyle: {
              color: safeNum(x.decayRatePct) > 45 ? '#ef4444' : safeNum(x.decayRatePct) >= 30 ? '#f59e0b' : safeNum(x.decayRatePct) >= 18 ? '#0ea5e9' : '#10b981',
              borderRadius: [4, 4, 0, 0],
            },
          })),
          markLine: {
            symbol: 'none',
            lineStyle: { color: '#dc2626', type: 'dashed', width: 1.5 },
            label: { formatter: '45% 换膜警戒线', position: 'insideEndTop', color: '#dc2626', fontSize: 11 },
            data: [{ yAxis: 45 }],
          },
        },
        {
          name: '当前 TMP (kPa)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 7,
          data: s.map(x => safeNum(x.currentTmpKpa)),
          itemStyle: { color: '#6366f1' },
          lineStyle: { width: 2 },
        },
      ],
    }
  }, [ov])

  // 膜组详情抽屉内的 TMP / 比通量衰减趋势曲线图
  const memDetailChartOption = useMemo(() => {
    const s = memDetSt.data?.trendSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['比通量 (LMH/bar)', '跨膜压差 TMP (kPa)'] },
      grid: { left: 56, right: 56, top: 52, bottom: 48 },
      xAxis: {
        type: 'category',
        data: s.map(x => x.label),
        axisLabel: { rotate: 18, fontSize: 10 },
      },
      yAxis: [
        { type: 'value', name: '比通量 LMH/bar' },
        { type: 'value', name: 'TMP (kPa)' },
      ],
      series: [
        {
          name: '比通量 (LMH/bar)',
          type: 'line',
          smooth: true,
          symbolSize: 7,
          data: s.map(x => x.permLmhBar ?? null),
          itemStyle: { color: '#10b981' },
          areaStyle: { color: 'rgba(16,185,129,0.12)' },
        },
        {
          name: '跨膜压差 TMP (kPa)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 7,
          data: s.map(x => x.tmpKpa ?? null),
          itemStyle: { color: '#ef4444' },
        },
      ],
    }
  }, [memDetSt.data])

  const submitCalc = async (dryRun) => {
    if (!selectedCalcContract) {
      toast.err('请先选择工业纳管协议企业')
      return
    }
    const payload = {
      contractId: Number(selectedCalcContract.id),
      periodMonth: calcForm.periodMonth || thisMonth(),
      actualVolM3: safeNum(calcForm.actualVolM3, NaN),
      measuredCodMgL: safeNum(calcForm.measuredCodMgL, NaN),
      measuredNh3MgL: safeNum(calcForm.measuredNh3MgL, NaN),
      featureFactorHit: !!calcForm.featureFactorHit,
      featureFactorDesc: calcForm.featureFactorDesc,
      note: calcForm.note,
      dryRun,
    }
    const res = await run(() => biz.post('/t50-wwtp-deep/ind-bills/calculate', payload), dryRun ? '已完成服务端阶梯精算试算' : '已生成工业超标加价待审账单')
    if (!res) return
    if (dryRun) {
      setServerDryRun(res.calculation)
    } else {
      setServerDryRun(res.calculation)
      reloadAll()
      if (res.bill?.id) setBillDrawerId(res.bill.id)
    }
  }

  const handleConfirmBill = async (bill) => {
    const note = await askText(`异人审核确认账单 ${bill.billCode}（应缴 ¥${fmtVal(bill.totalFeeYuan, 2)}）`, {
      placeholder: '可填写采样比对复核结论或阶梯加价确认意见',
      okText: '确认无误',
    })
    if (note === null) return
    const res = await run(() => biz.post(`/t50-wwtp-deep/ind-bills/${bill.id}/confirm`, { note }), '已审核确认该超标加价账单')
    if (res) reloadAll()
  }

  const submitCutoff = async () => {
    if (!cutoffDlg) return
    const res = await run(() => biz.post(`/t50-wwtp-deep/ind-bills/${cutoffDlg.id}/enforce-cutoff`, {
      reason: cutoffDlg.reason,
      assignee: cutoffDlg.assignee,
    }), '已远程关阀截流并联动生成环保取证工单')
    if (res) {
      setCutoffDlg(null)
      reloadAll()
    }
  }

  const submitNewContract = async () => {
    if (!contractDlg) return
    const res = await run(() => biz.post('/t50-wwtp-deep/ind-contracts', {
      plantId: Number(contractDlg.plantId),
      enterpriseName: contractDlg.enterpriseName,
      industryType: contractDlg.industryType,
      agreedDailyM3: safeNum(contractDlg.agreedDailyM3, 0),
      stdCodLimit: safeNum(contractDlg.stdCodLimit, 0),
      stdNh3Limit: safeNum(contractDlg.stdNh3Limit, 0),
      featurePollutants: contractDlg.featurePollutants,
      baseFeeYuanM3: safeNum(contractDlg.baseFeeYuanM3, 0),
      valveRemoteReady: !!contractDlg.valveRemoteReady,
      staggerSchedule: contractDlg.staggerSchedule,
      contactName: contractDlg.contactName,
      note: contractDlg.note,
    }), '已新增工业废水纳管协议档案')
    if (res) {
      setContractDlg(null)
      reloadAll()
    }
  }

  const submitNewMembrane = async () => {
    if (!memDlg) return
    const res = await run(() => biz.post('/t50-wwtp-deep/membranes', {
      plantId: Number(memDlg.plantId),
      trainCode: memDlg.trainCode,
      processStage: memDlg.processStage,
      membraneBrand: memDlg.membraneBrand,
      moduleCount: Math.round(safeNum(memDlg.moduleCount, 0)),
      totalAreaM2: safeNum(memDlg.totalAreaM2, 0),
      installDate: memDlg.installDate,
      designLifeYears: safeNum(memDlg.designLifeYears, 6),
      replacementCostWan: safeNum(memDlg.replacementCostWan, 0),
      currentFluxLmh: safeNum(memDlg.currentFluxLmh, 0),
      currentTmpKpa: safeNum(memDlg.currentTmpKpa, 0),
      basePermLmhBar: safeNum(memDlg.basePermLmhBar, 0),
      currentPermLmhBar: safeNum(memDlg.currentPermLmhBar, 0),
      note: memDlg.note,
    }), '已新增膜组全生命周期运行台账')
    if (res) {
      setMemDlg(null)
      reloadAll()
    }
  }

  const openCipModalFor = (tr) => {
    setCipDlg({
      trainId: tr.id,
      trainCode: tr.trainCode,
      cleanMode: tr.healthStatus === 'need_efm' ? 'efm_online' : 'cip_offline',
      cleanDate: today(),
      naoclConcMgL: tr.processStage === 'ro_industrial' ? '0' : (tr.healthStatus === 'need_efm' ? '500' : '3000'),
      citricConcMgL: '2000',
      soakHours: tr.healthStatus === 'need_efm' ? '2' : '8',
      tmpBeforeKpa: String(safeNum(tr.currentTmpKpa, 30)),
      tmpAfterKpa: String(roundN(safeNum(tr.currentTmpKpa, 30) * 0.72, 1)),
      permBefore: String(safeNum(tr.currentPermLmhBar, 100)),
      permAfter: String(roundN(safeNum(tr.currentPermLmhBar, 100) * 1.25, 1)),
      chemCostYuan: tr.healthStatus === 'need_efm' ? '4200' : '16800',
      conclusion: '',
      iotSources: '',
    })
  }

  const handlePrefillCipIot = async () => {
    if (!cipDlg?.trainId || cipPrefillLoading) return
    setCipPrefillLoading(true)
    try {
      const res = await biz.get(`/t50-wwtp-deep/membranes/${cipDlg.trainId}/prefill-iot`)
      if (res) {
        const srcText = Array.isArray(res.sources)
          ? res.sources.join('、')
          : (typeof res.sources === 'string' ? res.sources : 'IoT 实时数采')
        setCipDlg(f => f ? ({
          ...f,
          tmpBeforeKpa: res.tmpBeforeKpa != null ? String(res.tmpBeforeKpa) : f.tmpBeforeKpa,
          permBefore: res.permBeforeLmhBar != null ? String(res.permBeforeLmhBar) : f.permBefore,
          iotSources: srcText,
        }) : f)
        toast.ok(`已拉取 IoT 实时压差与比通量（来源：${srcText || 'IoT 数采'}）`)
      }
    } catch (e) {
      toast.err(e?.message || '拉取 IoT 实时压差失败')
    } finally {
      setCipPrefillLoading(false)
    }
  }

  const submitCipLog = async () => {
    if (!cipDlg) return
    const res = await run(() => biz.post(`/t50-wwtp-deep/membranes/${cipDlg.trainId}/cip`, {
      cleanMode: cipDlg.cleanMode,
      cleanDate: cipDlg.cleanDate,
      naoclConcMgL: safeNum(cipDlg.naoclConcMgL, 0),
      citricConcMgL: safeNum(cipDlg.citricConcMgL, 0),
      soakHours: safeNum(cipDlg.soakHours, 0),
      tmpBeforeKpa: safeNum(cipDlg.tmpBeforeKpa, 0),
      tmpAfterKpa: safeNum(cipDlg.tmpAfterKpa, 0),
      permBefore: safeNum(cipDlg.permBefore, 0),
      permAfter: safeNum(cipDlg.permAfter, 0),
      chemCostYuan: safeNum(cipDlg.chemCostYuan, 0),
      conclusion: cipDlg.conclusion,
    }), '已登记化学清洗并原子更新膜组 TMP 与衰减率')
    if (res) {
      setCipDlg(null)
      reloadAll()
    }
  }

  const exportCurrentCsv = () => {
    if (tab === 'bills') {
      exportCsv(
        `工业废水超标阶梯加价账单_${thisMonth()}.csv`,
        ['账单号', '厂站', '企业名称', '月份', '水量(m³)', '实测COD', '实测氨氮', '特征因子超标', '惩罚系数', '基础费(元)', '罚金(元)', '合计(元)', '状态', '取证工单'],
        bills.map(r => [r.billCode, r.plantName, r.enterpriseName, r.periodMonth, r.actualVolM3, r.measuredCodMgL, r.measuredNh3MgL, r.featureFactorHit ? '是' : '否', r.surchargeFactor, r.baseFeeYuan, r.penaltyFeeYuan, r.totalFeeYuan, r.statusName, r.workOrderCode]),
      )
    } else if (tab === 'contracts') {
      exportCsv(
        `工业纳管错峰协议_${thisMonth()}.csv`,
        ['协议号', '厂站', '企业名称', '行业', '协议日水量(m³)', 'COD限值', '氨氮限值', '特征因子', '基础费率(元/m³)', '远程阀', '错峰时段', '状态'],
        contracts.map(r => [r.contractCode, r.plantName, r.enterpriseName, r.industryType, r.agreedDailyM3, r.stdCodLimit, r.stdNh3Limit, r.featurePollutants, r.baseFeeYuanM3, r.valveRemoteReady ? '具备' : '未配置', r.staggerSchedule, r.statusName]),
      )
    } else {
      exportCsv(
        `膜组全生命周期台账_${thisMonth()}.csv`,
        ['膜组编号', '厂站', '工艺段', '品牌规格', '组件数', '膜面积(m²)', '当前TMP(kPa)', '基准比通量', '当前比通量', '衰减率(%)', '剩余寿命(月)', '换膜预算(万元)', '健康状态'],
        trains.map(r => [r.trainCode, r.plantName, r.stageName, r.membraneBrand, r.moduleCount, r.totalAreaM2, r.currentTmpKpa, r.basePermLmhBar, r.currentPermLmhBar, r.decayRatePct, r.remainingLifeMonths, r.replacementCostWan, r.healthName]),
      )
    }
  }

  const billColumns = [
    { k: 'billCode', t: '账单编号 / 厂站', w: 170, r: r => <div><div style={{ fontWeight: 600, color: '#0f172a' }}>{r.billCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName} · {r.periodMonth}</div></div> },
    { k: 'enterpriseName', t: '排污企业 / 行业', w: 205, r: r => <div><div style={{ fontWeight: 500 }}>{r.enterpriseName}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.industryType} · {r.contractCode}</div></div> },
    { k: 'actualVolM3', t: '水量 (m³)', num: true, w: 98, r: r => <span style={NUM_STYLE}>{fmtVal(r.actualVolM3, 0)}</span> },
    { k: 'measuredCodMgL', t: 'COD / 限值', num: true, w: 122, r: r => <span style={{ ...NUM_STYLE, color: r.codRatio > 1 ? '#b91c1c' : '#0f172a', fontWeight: r.codRatio > 1 ? 600 : 400 }}>{fmtVal(r.measuredCodMgL, 0)} / {fmtVal(r.stdCodLimit, 0)}</span> },
    { k: 'measuredNh3MgL', t: '氨氮 / 限值', num: true, w: 118, r: r => <span style={{ ...NUM_STYLE, color: r.nh3Ratio > 1 ? '#b91c1c' : '#0f172a', fontWeight: r.nh3Ratio > 1 ? 600 : 400 }}>{fmtVal(r.measuredNh3MgL, 1)} / {fmtVal(r.stdNh3Limit, 0)}</span> },
    { k: 'surchargeFactor', t: '阶梯惩罚档位', w: 145, r: r => <div>{tierBadge(r.surchargeFactor, r.triggerCutoff)}{r.featureFactorHit && <div style={{ fontSize: 11, color: '#dc2626', marginTop: 2 }}>有毒特征因子超标</div>}</div> },
    { k: 'penaltyFeeYuan', t: '加价罚金 (元)', num: true, w: 118, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600, color: r.penaltyFeeYuan > 0 ? '#dc2626' : '#64748b' }}>{fmtVal(r.penaltyFeeYuan, 2)}</span> },
    { k: 'totalFeeYuan', t: '应缴总额 (元)', num: true, w: 122, r: r => <span style={{ ...NUM_STYLE, fontWeight: 700 }}>{fmtVal(r.totalFeeYuan, 2)}</span> },
    { k: 'billStatus', t: '状态 / 截流工单', w: 148, r: r => {
      const m = BILL_STATUS[r.billStatus] ?? { n: r.billStatus, c: 'gray' }
      return <div><Tag c={m.c} dot>{m.n}</Tag>{r.workOrderCode && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{r.workOrderCode}</div>}</div>
    } },
    { k: 'op', t: '操作', w: 205, fixed: 'right', r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'nowrap' }} onClick={e => e.stopPropagation()}>
      <Btn sm kind="link" icon="eye" onClick={() => setBillDrawerId(r.id)}>详情/打印</Btn>
      {canOperate && r.billStatus === 'draft' && <Btn sm kind="soft" icon="check" onClick={() => handleConfirmBill(r)}>审核</Btn>}
      {canOperate && r.triggerCutoff && !r.cutoffExecuted && <Btn sm kind="danger" icon="lock" onClick={() => setCutoffDlg({ id: r.id, billCode: r.billCode, enterpriseName: r.enterpriseName, reason: '超标倍数 >2.5 倍或检出有毒特征因子，执行远程应急关阀并提请环保取证。', assignee: '环保联查应急班组' })}>截流</Btn>}
    </div> },
  ]

  const contractColumns = [
    { k: 'contractCode', t: '协议编号 / 厂站', w: 165, r: r => <div><div style={{ fontWeight: 600 }}>{r.contractCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName}</div></div> },
    { k: 'enterpriseName', t: '纳管企业名称', w: 215, r: r => <div><div style={{ fontWeight: 500 }}>{r.enterpriseName}</div><div className="biz-muted" style={{ fontSize: 12 }}>联系人：{r.contactName || '--'}</div></div> },
    { k: 'industryType', t: '行业类别', w: 110, r: r => <Tag c="blue">{r.industryType}</Tag> },
    { k: 'agreedDailyM3', t: '日协议量 (m³)', num: true, w: 112, r: r => <span style={NUM_STYLE}>{fmtVal(r.agreedDailyM3, 0)}</span> },
    { k: 'stdCodLimit', t: 'COD / 氨氮限值', num: true, w: 128, r: r => <span style={NUM_STYLE}>{fmtVal(r.stdCodLimit, 0)} / {fmtVal(r.stdNh3Limit, 0)} mg/L</span> },
    { k: 'featurePollutants', t: '特征因子清单', w: 175 },
    { k: 'baseFeeYuanM3', t: '基础费率', num: true, w: 96, r: r => <span style={NUM_STYLE}>{fmtVal(r.baseFeeYuanM3, 2)} 元/m³</span> },
    { k: 'staggerSchedule', t: '错峰排放协议', w: 185 },
    { k: 'valveRemoteReady', t: '远程截流阀', w: 102, r: r => (r.valveRemoteReady ? <Tag c="green" dot>联锁就绪</Tag> : <Tag c="gray">人工巡检</Tag>) },
    { k: 'totalPenaltyYuan', t: '累计罚金 (元)', num: true, w: 118, r: r => <span style={{ ...NUM_STYLE, color: r.totalPenaltyYuan > 0 ? '#dc2626' : '#64748b', fontWeight: 600 }}>{fmtVal(r.totalPenaltyYuan, 2)}</span> },
    { k: 'contractStatus', t: '纳管状态', w: 124, r: r => {
      const m = CONTRACT_STATUS[r.contractStatus] ?? { n: r.contractStatus, c: 'gray' }
      return <Tag c={m.c} dot>{m.n}</Tag>
    } },
  ]

  const membraneColumns = [
    { k: 'trainCode', t: '膜组编号 / 厂站', w: 145, r: r => <div><div style={{ fontWeight: 700, color: '#0f172a' }}>{r.trainCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName}</div></div> },
    { k: 'processStage', t: '工艺段 / 品牌规格', w: 235, r: r => <div><Tag c="blue">{r.stageName}</Tag><div className="biz-muted" style={{ fontSize: 11.5, marginTop: 3 }}>{r.membraneBrand}</div></div> },
    { k: 'totalAreaM2', t: '膜面积 / 支数', num: true, w: 120, r: r => <div><div style={NUM_STYLE}>{fmtVal(r.totalAreaM2, 0)} m²</div><div className="biz-muted" style={{ fontSize: 11.5 }}>{r.moduleCount} 支</div></div> },
    { k: 'currentTmpKpa', t: '当前 TMP (kPa)', num: true, w: 128, r: r => <div style={{ ...NUM_STYLE, color: r.currentTmpKpa >= r.tmpWarnThreshold ? '#dc2626' : '#0f172a', fontWeight: 600 }}>{fmtVal(r.currentTmpKpa, 1)}<div className="biz-muted" style={{ fontSize: 11 }}>警戒 ≥{r.tmpWarnThreshold}</div></div> },
    { k: 'currentPermLmhBar', t: '比通量 (当前/基准)', num: true, w: 132, r: r => <span style={NUM_STYLE}>{fmtVal(r.currentPermLmhBar, 1)} / {fmtVal(r.basePermLmhBar, 0)}</span> },
    { k: 'decayRatePct', t: '衰减率 (%)', w: 140, r: r => {
      const pct = Math.min(100, Math.max(0, safeNum(r.decayRatePct)))
      const barCol = pct > 45 ? '#ef4444' : pct >= 30 ? '#f59e0b' : pct >= 18 ? '#0ea5e9' : '#10b981'
      return <div>
        <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, fontWeight: 600, color: barCol }}>
          <span>{fmtVal(pct, 1)}%</span>{pct > 45 && <span style={{ fontSize: 10 }}>换膜红线</span>}
        </div>
        <div style={{ height: 6, background: '#e2e8f0', borderRadius: 4, overflow: 'hidden', marginTop: 3 }}>
          <div style={{ width: `${pct}%`, height: '100%', background: barCol }} />
        </div>
      </div>
    } },
    { k: 'remainingLifeMonths', t: '预估余寿 / 预算', num: true, w: 130, r: r => <div><div style={{ ...NUM_STYLE, fontWeight: 600, color: r.remainingLifeMonths <= 12 ? '#dc2626' : '#0f172a' }}>{fmtVal(r.remainingLifeMonths, 1)} 个月</div><div className="biz-muted" style={{ fontSize: 11.5 }}>换膜 {fmtVal(r.replacementCostWan, 0)} 万</div></div> },
    { k: 'avgRecoveryPct', t: 'CIP均恢复率', num: true, w: 102, r: r => <span style={{ ...NUM_STYLE, color: r.cipCount > 0 && r.avgRecoveryPct < 30 ? '#dc2626' : '#047857', fontWeight: 600 }}>{r.cipCount > 0 ? `${fmtVal(r.avgRecoveryPct, 1)}%` : '--'}</span> },
    { k: 'healthStatus', t: '健康分级', w: 138, r: r => {
      const m = HEALTH_STATUS[r.healthStatus] ?? { n: r.healthStatus, c: 'gray' }
      return <Tag c={m.c} dot>{m.n}</Tag>
    } },
    { k: 'op', t: '操作', w: 165, fixed: 'right', r: r => <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
      <Btn sm kind="link" icon="activity" onClick={() => setMemDrawerId(r.id)}>寿命/CIP</Btn>
      {canOperate && <Btn sm kind="soft" icon="flask" onClick={() => openCipModalFor(r)}>登记清洗</Btn>}
    </div> },
  ]

  const billDetail = billDetSt.data
  const memDetail = memDetSt.data
  const indOv = ov?.industrial
  const memOv = ov?.membrane

  return <div>
    <FilterBar right={<>
      <Btn sm icon="refresh" onClick={reloadAll}>刷新数据</Btn>
      <Btn sm icon="file" onClick={exportCurrentCsv}>导出 CSV</Btn>
      {canOperate && tab === 'contracts' && <Btn sm kind="pri" icon="plus" onClick={() => setContractDlg({
        plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
        enterpriseName: '', industryType: '电子半导体', agreedDailyM3: '1200',
        stdCodLimit: '420', stdNh3Limit: '35', featurePollutants: '总铜/氟化物',
        baseFeeYuanM3: '3.60', valveRemoteReady: true, staggerSchedule: '00:00-06:00 均衡谷段排放',
        contactName: '', note: '',
      })}>新增纳管协议</Btn>}
      {canOperate && tab === 'membranes' && <Btn sm kind="pri" icon="plus" onClick={() => setMemDlg({
        plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
        trainCode: '', processStage: 'mbr_bio', membraneBrand: '碧水源 RF-150 增强型 PVDF',
        moduleCount: '40', totalAreaM2: '16000', installDate: today(), designLifeYears: '6',
        replacementCostWan: '320', currentFluxLmh: '16.5', currentTmpKpa: '24.0',
        basePermLmhBar: '165', currentPermLmhBar: '150', note: '',
      })}>新增膜组台账</Btn>}
    </>}>
      <PlantSelect bizType="wwtp" value={plantId} onChange={setPlantId} plants={plants} />
      <Select value={period} onChange={setPeriod} all="全部月份" style={{ width: 132 }}
        options={[thisMonth(), '2026-11', '2026-10']} />
      <Search value={keyword} onChange={setKeyword} placeholder={tab === 'membranes' ? '膜组号/品牌' : '单号/企业/因子'} />
      {tab === 'bills' && <>
        <Select value={statusFilter} onChange={setStatusFilter} all="全部账单状态" style={{ width: 136 }}
          options={Object.entries(BILL_STATUS).map(([v, m]) => ({ v, n: m.n }))} />
        <Check checked={onlyCutoff} onChange={setOnlyCutoff}>仅看触发截流</Check>
      </>}
      {tab === 'contracts' && <>
        <Select value={industryFilter} onChange={setIndustryFilter} all="全部行业" style={{ width: 130 }} options={INDUSTRY_OPTIONS} />
        <Select value={statusFilter} onChange={setStatusFilter} all="全部协议状态" style={{ width: 136 }}
          options={Object.entries(CONTRACT_STATUS).map(([v, m]) => ({ v, n: m.n }))} />
      </>}
      {tab === 'membranes' && <>
        <Select value={stageFilter} onChange={setStageFilter} all="全部工艺段" style={{ width: 145 }} options={STAGE_OPTIONS} />
        <Select value={statusFilter} onChange={setStatusFilter} all="全部健康状态" style={{ width: 150 }}
          options={Object.entries(HEALTH_STATUS).map(([v, m]) => ({ v, n: m.n }))} />
      </>}
    </FilterBar>

    {/* 顶部 6 项核心 KPI */}
    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
      <Stat k="超标惩罚加价总额" v={indOv ? fmtVal(safeNum(indOv.totalPenaltyFeeYuan) / 10000, 2) : '--'} unit="万元"
        icon="money" tone="red" color="#dc2626" sub={`基础费 ${fmtVal(safeNum(indOv?.totalBaseFeeYuan) / 10000, 2)} 万 · ${indOv?.billCount ?? 0} 笔`} />
      <Stat k="应急关阀截流次数" v={indOv ? indOv.cutoffCount : '--'} unit="次"
        icon="lock" tone="orange" color="#d97706" sub={`关阀协议 ${indOv?.valveClosedContracts ?? 0} 家 · 黄牌 ${indOv?.restrictedContracts ?? 0} 家`} />
      <Stat k="纳管签约企业总数" v={indOv ? indOv.contractCount : '--'} unit="家"
        icon="factory" tone="blue" sub="涵盖电子/印染/医药/化工/酿造" />
      <Stat k="在运膜组总有效面积" v={memOv ? fmtVal(memOv.totalAreaM2, 0) : '--'} unit="m²"
        icon="layers" tone="aqua" sub={`共 ${memOv?.trainCount ?? 0} 套 MBR / UF / RO 膜组`} />
      <Stat k="濒临换膜预警套数" v={memOv ? memOv.replaceWarnCount : '--'} unit="套"
        icon="alert" tone="red" color={safeNum(memOv?.replaceWarnCount) > 0 ? '#dc2626' : undefined}
        sub={`预警换膜预算 ${fmtVal(memOv?.replaceWarnBudgetWan, 0)} 万元`} />
      <Stat k="膜平均衰减 / CIP恢复" v={memOv ? fmtVal(memOv.avgDecayRatePct, 1) : '--'} unit="%"
        icon="activity" tone="purple" sub={`CIP均恢复 ${fmtVal(memOv?.avgCipRecoveryPct, 1)}% · 低效 ${memOv?.lowRecoveryCipCount ?? 0} 次`} />
    </div>

    {/* 双 ECharts 监测大屏卡片 */}
    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="各纳管企业基础处理费 vs 超标加价罚金对比" sub="按超标惩罚总额降序" icon="chart">
        <BizChart option={indFeeChartOption} height={270} />
      </Card>
      <Card title="膜组 TMP 跨膜压差与比通量衰减率警戒监控" sub="衰减率 >45% 触发换膜红线" icon="gauge">
        <BizChart option={memDecayChartOption} height={270} />
      </Card>
    </div>

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          正在定位待办单据 <b>#{focusId}</b>
        </span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs value={tab} onChange={k => { setQs({ tab: k }); setStatusFilter('') }} items={[
      { k: 'bills', n: '工业纳管超标阶梯计费与截流', c: bills.filter(x => x.triggerCutoff && !x.cutoffExecuted).length, icon: 'money' },
      { k: 'contracts', n: '工业纳管错峰协议档案', c: contracts.length, icon: 'clipboard' },
      { k: 'membranes', n: 'MBR/UF/RO 膜衰减、CIP 与换膜寿命预测', c: trains.filter(x => x.healthStatus === 'replace_warn').length, icon: 'layers' },
    ]} />

    {/* Tab 1：工业超标阶梯加价 + 内嵌实时试算器 */}
    {tab === 'bills' && <>
      <Card title="工业废水超标阶梯加价实时试算引擎" sub="达标 1.00× | ≤1.5倍 1.30× | 1.5~2.5倍 1.80× | >2.5倍或有毒特征因子 2.50×+远程关阀" icon="sliders" style={{ marginBottom: 14 }}>
        <div className="biz-form biz-three" style={{ gap: '12px 16px' }}>
          <Field label="选择纳管协议企业" req>
            <Select value={calcForm.contractId || (selectedCalcContract ? String(selectedCalcContract.id) : '')}
              onChange={v => { setCalcForm(f => ({ ...f, contractId: v })); setServerDryRun(null) }}
              options={contracts.map(c => ({ v: String(c.id), n: `${c.enterpriseName}（COD≤${c.stdCodLimit}）` }))} />
          </Field>
          <Field label="核算月份" req>
            <Input value={calcForm.periodMonth} onChange={v => setCalcForm(f => ({ ...f, periodMonth: v }))} placeholder="YYYY-MM" />
          </Field>
          <Field label="实测纳管水量 (m³)" req>
            <Input type="number" value={calcForm.actualVolM3} onChange={v => { setCalcForm(f => ({ ...f, actualVolM3: v })); setServerDryRun(null) }} />
          </Field>
          <Field label={`实测 COD (mg/L)${selectedCalcContract ? ` · 限值 ${selectedCalcContract.stdCodLimit}` : ''}`} req>
            <Input type="number" value={calcForm.measuredCodMgL} onChange={v => { setCalcForm(f => ({ ...f, measuredCodMgL: v })); setServerDryRun(null) }} />
          </Field>
          <Field label={`实测氨氮 (mg/L)${selectedCalcContract ? ` · 限值 ${selectedCalcContract.stdNh3Limit}` : ''}`} req>
            <Input type="number" value={calcForm.measuredNh3MgL} onChange={v => { setCalcForm(f => ({ ...f, measuredNh3MgL: v })); setServerDryRun(null) }} />
          </Field>
          <Field label="特征重金属/有毒因子检出">
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, paddingTop: 6 }}>
              <Check checked={calcForm.featureFactorHit} onChange={v => { setCalcForm(f => ({ ...f, featureFactorHit: v })); setServerDryRun(null) }}>检出特征因子超标</Check>
              {selectedCalcContract?.valveRemoteReady ? <Tag c="green">远程阀就绪</Tag> : <Tag c="gray">人工阀</Tag>}
            </div>
          </Field>
          {calcForm.featureFactorHit && <Field label="检出特征因子及浓度描述" req full>
            <Input value={calcForm.featureFactorDesc} onChange={v => setCalcForm(f => ({ ...f, featureFactorDesc: v }))} placeholder="如：检出总镍 0.45 mg/L 或苯胺类超协议限值" />
          </Field>}
        </div>

        {liveCalcPreview && <div style={{
          marginTop: 14, padding: '12px 16px', borderRadius: 8,
          background: liveCalcPreview.cutoff ? '#fef2f2' : liveCalcPreview.factor > 1 ? '#fffbeb' : '#ecfdf5',
          border: `1px solid ${liveCalcPreview.cutoff ? '#fecaca' : liveCalcPreview.factor > 1 ? '#fde68a' : '#a7f3d0'}`,
          display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 12, alignItems: 'center',
        }}>
          <div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>适用阶梯档位</div>
            <div style={{ fontWeight: 700, fontSize: 13.5, color: liveCalcPreview.cutoff ? '#b91c1c' : '#0f172a', marginTop: 2 }}>{liveCalcPreview.factor.toFixed(2)}× {liveCalcPreview.cutoff ? '顶格+截流' : (liveCalcPreview.factor > 1 ? '加价惩罚' : '正常基准')}</div>
          </div>
          <div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>COD / 氨氮超标倍数</div>
            <div style={{ ...NUM_STYLE, fontWeight: 600, marginTop: 2 }}>{liveCalcPreview.codRatio.toFixed(2)}× / {liveCalcPreview.nh3Ratio.toFixed(2)}×</div>
          </div>
          <div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>基础处理费</div>
            <div style={{ ...NUM_STYLE, fontWeight: 600, marginTop: 2 }}>¥ {fmtVal(liveCalcPreview.baseFee, 2)}</div>
          </div>
          <div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>超标惩罚加价</div>
            <div style={{ ...NUM_STYLE, fontWeight: 700, color: liveCalcPreview.penaltyFee > 0 ? '#dc2626' : '#047857', marginTop: 2 }}>¥ {fmtVal(liveCalcPreview.penaltyFee, 2)}</div>
          </div>
          <div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>本期应缴合计</div>
            <div style={{ ...NUM_STYLE, fontWeight: 800, fontSize: 16, color: '#0f172a', marginTop: 2 }}>¥ {fmtVal(liveCalcPreview.totalFee, 2)}</div>
          </div>
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
            <Btn sm loading={busy} icon="sliders" onClick={() => submitCalc(true)}>服务端试算</Btn>
            <Btn sm kind="pri" loading={busy} icon="plus" onClick={() => submitCalc(false)}>生成待审账单</Btn>
          </div>
        </div>}
        {serverDryRun && <div style={{ marginTop: 8, fontSize: 12, color: '#334155', background: '#f8fafc', padding: '8px 12px', borderRadius: 6, border: '1px solid #e2e8f0' }}>
          <strong>服务端精算公式回执：</strong>{serverDryRun.formulaDesc}
        </div>}
      </Card>

      <Card title="工业废水超标阶梯加价与应急截流账单台账" sub={`共 ${bills.length} 笔`} flush icon="file">
        <Table columns={billColumns} rows={bills} loading={billsSt.loading} selected={focusId > 0 ? focusId : null} onRow={r => setBillDrawerId(r.id)} empty="暂无符合条件的超标计费账单" />
      </Card>
    </>}

    {/* Tab 2：工业纳管错峰协议档案 */}
    {tab === 'contracts' && <Card title="工业废水纳管特征因子与错峰排放协议档案" sub={`共 ${contracts.length} 家企业`} flush icon="clipboard">
      <Table columns={contractColumns} rows={contracts} loading={contractsSt.loading} selected={focusId > 0 ? focusId : null} empty="暂无工业纳管协议档案" />
    </Card>}

    {/* Tab 3：MBR/UF/RO 膜组全生命周期台账 */}
    {tab === 'membranes' && <Card title="MBR / UF / RO 膜组 TMP 衰减与换膜寿命预测台账" sub={`总换膜预算 ${fmtVal(memOv?.replaceBudgetWan, 0)} 万元 · 濒临换膜 ${memOv?.replaceWarnCount ?? 0} 套`} flush icon="layers">
      <Table columns={membraneColumns} rows={trains} loading={memsSt.loading} selected={focusId > 0 ? focusId : null} onRow={r => setMemDrawerId(r.id)} empty="暂无膜组运行台账" />
    </Card>}

    {/* 抽屉 1：工业超标惩罚与截流详情 Drawer (width=780) */}
    {billDrawerId && <Drawer width={780} title={billDetail?.bill ? `工业超标惩罚与截流详情 · ${billDetail.bill.billCode}` : '账单详情'}
      sub={billDetail?.bill ? `${billDetail.bill.enterpriseName} · ${billDetail.bill.periodMonth}` : ''}
      onClose={() => setBillDrawerId(null)}
      footer={billDetail?.bill && <>
        <Btn icon="file" onClick={() => openPenaltyNoticePrint(billDetail)}>打印《超标加价通知书 / 应急截流告知函》</Btn>
        {canOperate && billDetail.bill.billStatus === 'draft' && <Btn kind="ok" icon="check" loading={busy} onClick={() => handleConfirmBill(billDetail.bill)}>异人审核确认</Btn>}
        {canOperate && billDetail.bill.triggerCutoff && !billDetail.bill.cutoffExecuted && <Btn kind="danger" icon="lock" onClick={() => setCutoffDlg({
          id: billDetail.bill.id, billCode: billDetail.bill.billCode, enterpriseName: billDetail.bill.enterpriseName,
          reason: '严重超标 >2.5 倍或检出有毒特征因子，执行远程电动阀应急截流并提请环保联合取证。', assignee: '环保联查应急班组',
        })}>一键远程应急关阀截流</Btn>}
        <Btn onClick={() => setBillDrawerId(null)}>关闭</Btn>
      </>}>
      {billDetSt.loading && !billDetail ? <Loading st={billDetSt} /> : billDetail?.bill && <>
        <Steps {...billSteps(billDetail.bill)} />
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginTop: 12 }}>
          <Stat k="阶梯惩罚系数" v={fmtVal(billDetail.bill.surchargeFactor, 2)} unit="×" color={billDetail.bill.triggerCutoff ? '#dc2626' : '#1677ff'} />
          <Stat k="基础处理费" v={fmtVal(billDetail.bill.baseFeeYuan, 2)} unit="元" />
          <Stat k="超标加价罚金" v={fmtVal(billDetail.bill.penaltyFeeYuan, 2)} unit="元" color="#dc2626" />
          <Stat k="本期应缴合计" v={fmtVal(billDetail.bill.totalFeeYuan, 2)} unit="元" color="#0f172a" />
        </div>

        <Card title="阶梯惩罚算式推导与限值核对" icon="sliders" style={{ marginBottom: 12 }}>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: '8px 18px', fontSize: 13 }}>
            <div><span className="biz-muted">协议 COD 限值 / 实测：</span><strong>{fmtVal(billDetail.contract?.stdCodLimit, 0)} / {fmtVal(billDetail.bill.measuredCodMgL, 1)} mg/L</strong>（{fmtVal(billDetail.calculation?.codRatio, 2)}×）</div>
            <div><span className="biz-muted">协议氨氮限值 / 实测：</span><strong>{fmtVal(billDetail.contract?.stdNh3Limit, 0)} / {fmtVal(billDetail.bill.measuredNh3MgL, 2)} mg/L</strong>（{fmtVal(billDetail.calculation?.nh3Ratio, 2)}×）</div>
            <div><span className="biz-muted">特征因子清单：</span>{billDetail.contract?.featurePollutants || '--'}</div>
            <div><span className="biz-muted">有毒特征因子超标：</span>{billDetail.bill.featureFactorHit ? <Tag c="red">是 · {billDetail.bill.featureFactorDesc}</Tag> : <Tag c="green">未检出超标</Tag>}</div>
            <div><span className="biz-muted">错峰排放时段：</span>{billDetail.contract?.staggerSchedule || '--'}</div>
            <div><span className="biz-muted">制单 / 审核人员：</span>{billDetail.bill.creatorName || '--'} / {billDetail.bill.reviewerName || '待异人审核'}</div>
          </div>
          <div style={{ marginTop: 10, padding: '10px 12px', background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 6, fontSize: 12.5, color: '#78350f' }}>
            <strong>精算公式：</strong>{billDetail.calculation?.formulaDesc}
          </div>
        </Card>

        {billDetail.bill.triggerCutoff && <Card title="远程应急截流阀与环保联合取证联动记录" icon="shield" style={{ marginBottom: 12, borderColor: '#fecaca' }}>
          <div style={{ display: 'flex', gap: 12, alignItems: 'center', flexWrap: 'wrap', marginBottom: 8 }}>
            <Tag c={billDetail.bill.cutoffExecuted ? 'red' : 'orange'} dot>{billDetail.bill.cutoffExecuted ? '已执行远程关阀截流' : '待执行应急关阀'}</Tag>
            <Tag c={billDetail.contract?.contractStatus === 'valve_closed' ? 'red' : 'blue'}>当前协议状态：{CONTRACT_STATUS[billDetail.contract?.contractStatus]?.n || '--'}</Tag>
            {billDetail.bill.workOrderCode && <Tag c="purple">关联取证工单：{billDetail.bill.workOrderCode}</Tag>}
          </div>
          {billDetail.workOrder ? <div style={{ fontSize: 12.5, color: '#334155', background: '#fef2f2', padding: '10px 12px', borderRadius: 6 }}>
            <div style={{ fontWeight: 600, color: '#991b1b', marginBottom: 4 }}>{billDetail.workOrder.title}</div>
            <div style={{ whiteSpace: 'pre-line' }}>{billDetail.workOrder.content}</div>
            <div className="biz-muted" style={{ marginTop: 4 }}>派单班组：{billDetail.workOrder.assignee} · 工单状态：{billDetail.workOrder.status}</div>
          </div> : <div className="biz-muted" style={{ fontSize: 12.5 }}>{billDetail.bill.cutoffExecuted ? `已登记关联取证工单号 ${billDetail.bill.workOrderCode || '--'}。` : '点击下方「一键远程应急关阀截流」将在事务内同步关阀并生成环保取证工单。'}</div>}
        </Card>}

        <Card title="该企业历次纳管惩罚记录" flush icon="clock">
          <Table rows={billDetail.history ?? []} columns={[
            { k: 'billCode', t: '账单号', w: 150 },
            { k: 'periodMonth', t: '月份', w: 84 },
            { k: 'surchargeFactor', t: '系数', num: true, w: 72, r: r => `${fmtVal(r.surchargeFactor, 2)}×` },
            { k: 'penaltyFeeYuan', t: '加价罚金(元)', num: true, w: 112, r: r => fmtVal(r.penaltyFeeYuan, 2) },
            { k: 'billStatus', t: '状态', w: 108, r: r => <Tag c={BILL_STATUS[r.billStatus]?.c || 'gray'}>{BILL_STATUS[r.billStatus]?.n || r.billStatus}</Tag> },
          ]} empty="暂无历史账单" />
        </Card>

        <div style={{ marginTop: 12 }}>
          <AttachPanel bizType="ind_bill" bizId={billDetail.bill.id} plantId={billDetail.bill.plantId} canEdit={canOperate} title="佐证附件与影像留档" />
        </div>
      </>}
    </Drawer>}

    {/* 抽屉 2：膜组全生命周期 Drawer (width=820) */}
    {memDrawerId && <Drawer width={820} title={memDetail?.train ? `膜组全生命周期与 CIP 台账 · ${memDetail.train.trainCode}` : '膜组详情'}
      sub={memDetail?.train ? `${memDetail.train.plantName} · ${memDetail.train.stageName} · ${memDetail.train.membraneBrand}` : ''}
      onClose={() => setMemDrawerId(null)}
      footer={memDetail?.train && <>
        {canOperate && <Btn kind="pri" icon="flask" onClick={() => openCipModalFor(memDetail.train)}>登记 EFM/CIP 化学清洗</Btn>}
        <Btn onClick={() => setMemDrawerId(null)}>关闭</Btn>
      </>}>
      {memDetSt.loading && !memDetail ? <Loading st={memDetSt} /> : memDetail?.train && <>
        {/* 剩余寿命与换膜资本化预算预警卡 */}
        <div style={{
          padding: '12px 16px', borderRadius: 8, marginBottom: 12,
          background: memDetail.train.healthStatus === 'replace_warn' ? '#fef2f2' : memDetail.train.healthStatus === 'need_cip' ? '#fffbeb' : '#ecfdf5',
          border: `1px solid ${memDetail.train.healthStatus === 'replace_warn' ? '#fecaca' : memDetail.train.healthStatus === 'need_cip' ? '#fde68a' : '#a7f3d0'}`,
        }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <BizIcon n={memDetail.train.healthStatus === 'replace_warn' ? 'alert' : 'shield'} s={18} c={memDetail.train.healthStatus === 'replace_warn' ? '#dc2626' : '#047857'} />
              <strong style={{ fontSize: 14, color: '#0f172a' }}>剩余寿命预测与换膜资本化预算预警</strong>
            </div>
            <Tag c={HEALTH_STATUS[memDetail.train.healthStatus]?.c || 'gray'} dot>{HEALTH_STATUS[memDetail.train.healthStatus]?.n || memDetail.train.healthStatus}</Tag>
          </div>
          <div style={{ fontSize: 13, color: '#334155', marginBottom: 8 }}>{memDetail.budgetAdvice}</div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, fontSize: 12.5 }}>
            <div><span className="biz-muted">比通量衰减率：</span><strong style={{ color: memDetail.train.decayRatePct > 45 ? '#dc2626' : '#0f172a' }}>{fmtVal(memDetail.train.decayRatePct, 1)}%</strong></div>
            <div><span className="biz-muted">预估剩余寿命：</span><strong>{fmtVal(memDetail.train.remainingLifeMonths, 1)} 个月</strong></div>
            <div><span className="biz-muted">整组换膜预算：</span><strong>{fmtVal(memDetail.train.replacementCostWan, 0)} 万元</strong></div>
            <div><span className="biz-muted">累计清洗药耗：</span><strong>¥ {fmtVal(memDetail.totalChemCost, 0)}</strong></div>
          </div>
        </div>

        <Card title="TMP 跨膜压差与比通量衰减 / CIP 恢复曲线" sub={`基准比通量 ${memDetail.train.basePermLmhBar} LMH/bar · 警戒TMP ${memDetail.train.tmpWarnThreshold} kPa`} icon="chart" style={{ marginBottom: 12 }}>
          <BizChart option={memDetailChartOption} height={240} />
        </Card>

        <Card title="历次在线 EFM / 离线 CIP 化学清洗记录与恢复率评估" sub={`共 ${memDetail.cipLogs?.length ?? 0} 次 · 低恢复(<30%)不可逆 ${memDetail.lowRecCount ?? 0} 次`} flush icon="flask"
          ext={canOperate && <Btn sm kind="soft" icon="plus" onClick={() => openCipModalFor(memDetail.train)}>登记新清洗</Btn>}>
          <Table rows={memDetail.cipLogs ?? []} columns={[
            { k: 'cleanDate', t: '日期 / 模式', w: 138, r: r => <div><div style={{ fontWeight: 600 }}>{r.cleanDate}</div><div className="biz-muted" style={{ fontSize: 11 }}>{r.cleanMode === 'cip_offline' ? '离线CIP浸泡' : '在线EFM维护'}</div></div> },
            { k: 'naoclConcMgL', t: '次氯酸钠/柠檬酸', w: 132, r: r => <span style={{ ...NUM_STYLE, fontSize: 12 }}>{r.naoclConcMgL} / {r.citricConcMgL} mg/L</span> },
            { k: 'tmpBeforeKpa', t: 'TMP (前→后)', num: true, w: 112, r: r => <span style={NUM_STYLE}>{fmtVal(r.tmpBeforeKpa, 1)}→{fmtVal(r.tmpAfterKpa, 1)}</span> },
            { k: 'permBefore', t: '比通量 (前→后)', num: true, w: 116, r: r => <span style={NUM_STYLE}>{fmtVal(r.permBefore, 0)}→{fmtVal(r.permAfter, 0)}</span> },
            { k: 'recoveryRatePct', t: '恢复率', num: true, w: 92, r: r => <Tag c={r.recoveryRatePct < 30 ? 'red' : r.recoveryRatePct >= 50 ? 'green' : 'orange'}>{fmtVal(r.recoveryRatePct, 1)}%</Tag> },
            { k: 'chemCostYuan', t: '药剂费', num: true, w: 86, r: r => <span style={NUM_STYLE}>¥{fmtVal(r.chemCostYuan, 0)}</span> },
            { k: 'conclusion', t: '评估结论', w: 200, r: r => <span style={{ fontSize: 12, color: r.recoveryRatePct < 30 ? '#b91c1c' : '#334155' }}>{r.conclusion}</span> },
          ]} empty="暂无清洗记录" />
        </Card>

        <div style={{ marginTop: 12 }}>
          <AttachPanel bizType="membrane" bizId={memDetail.train.id} plantId={memDetail.train.plantId} canEdit={canOperate} title="佐证附件与影像留档" />
        </div>
      </>}
    </Drawer>}

    {/* 弹窗 1：登记 EFM/CIP 化学清洗 Modal */}
    {cipDlg && <Modal width={640} title={`登记 EFM / CIP 化学清洗 · ${cipDlg.trainCode}`} onClose={() => setCipDlg(null)}
      footer={<><Btn onClick={() => setCipDlg(null)}>取消</Btn><Btn kind="pri" loading={busy} icon="check" onClick={submitCipLog}>保存并原子更新膜组状态</Btn></>}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, marginBottom: 12, padding: '8px 12px', borderRadius: 8, background: '#f0f9ff', border: '1px solid #bae6fd' }}>
        <span style={{ fontSize: 12.5, color: '#0c4a6e' }}>
          可一键从在线 SCADA/IoT 传感器自动回填洗前 TMP 与比通量{cipDlg.iotSources ? `（来源：${cipDlg.iotSources}）` : ''}
        </span>
        <Btn sm kind="soft" icon="activity" loading={cipPrefillLoading} onClick={handlePrefillCipIot}>拉取 IoT 实时压差</Btn>
      </div>
      <div className="biz-form">
        <Field label="清洗模式" req><Select value={cipDlg.cleanMode} onChange={v => setCipDlg(f => ({ ...f, cleanMode: v }))} options={CLEAN_MODES} /></Field>
        <Field label="清洗日期" req><Input type="date" value={cipDlg.cleanDate} onChange={v => setCipDlg(f => ({ ...f, cleanDate: v }))} /></Field>
        <Field label="次氯酸钠有效氯 (mg/L)"><Input type="number" value={cipDlg.naoclConcMgL} onChange={v => setCipDlg(f => ({ ...f, naoclConcMgL: v }))} /></Field>
        <Field label="柠檬酸浓度 (mg/L)"><Input type="number" value={cipDlg.citricConcMgL} onChange={v => setCipDlg(f => ({ ...f, citricConcMgL: v }))} /></Field>
        <Field label="浸泡时长 (h)"><Input type="number" value={cipDlg.soakHours} onChange={v => setCipDlg(f => ({ ...f, soakHours: v }))} /></Field>
        <Field label="药剂总成本 (元)"><Input type="number" value={cipDlg.chemCostYuan} onChange={v => setCipDlg(f => ({ ...f, chemCostYuan: v }))} /></Field>
        <Field label="洗前 TMP (kPa)" req><Input type="number" value={cipDlg.tmpBeforeKpa} onChange={v => setCipDlg(f => ({ ...f, tmpBeforeKpa: v }))} /></Field>
        <Field label="洗后 TMP (kPa)" req><Input type="number" value={cipDlg.tmpAfterKpa} onChange={v => setCipDlg(f => ({ ...f, tmpAfterKpa: v }))} /></Field>
        <Field label="洗前比通量 (LMH/bar)" req><Input type="number" value={cipDlg.permBefore} onChange={v => setCipDlg(f => ({ ...f, permBefore: v }))} /></Field>
        <Field label="洗后比通量 (LMH/bar)" req><Input type="number" value={cipDlg.permAfter} onChange={v => setCipDlg(f => ({ ...f, permAfter: v }))} /></Field>
        <Field label="清洗结论与处置建议" full><Area value={cipDlg.conclusion} onChange={v => setCipDlg(f => ({ ...f, conclusion: v }))} rows={2} placeholder="若恢复率 <30%，服务端将自动标注不可逆污染并预警换膜计划" /></Field>
      </div>
      {cipPreview && <div style={{
        marginTop: 12, padding: '10px 12px', borderRadius: 6, fontSize: 12.5,
        background: cipPreview.irreversible ? '#fef2f2' : '#ecfdf5',
        border: `1px solid ${cipPreview.irreversible ? '#fecaca' : '#a7f3d0'}`,
        color: cipPreview.irreversible ? '#991b1b' : '#065f46',
      }}>
        实时预估：通量恢复率 <strong>{cipPreview.pct.toFixed(1)}%</strong> · 洗后膜组比通量衰减率将更新为 <strong>{cipPreview.newDecay.toFixed(1)}%</strong>
        {cipPreview.irreversible && ' — ⚠ 低于 30%，将自动标注“化学清洗不可逆污染严重，建议列入换膜资本化计划”！'}
      </div>}
    </Modal>}

    {/* 弹窗 2：执行远程应急截流关阀 Modal */}
    {cutoffDlg && <Modal width={520} title={`远程应急截流关阀确认 · ${cutoffDlg.billCode}`} onClose={() => setCutoffDlg(null)}
      footer={<><Btn onClick={() => setCutoffDlg(null)}>取消</Btn><Btn kind="danger" loading={busy} icon="lock" onClick={submitCutoff}>确认立即远程关阀并派取证单</Btn></>}>
      <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
        本操作将在数据库事务内把 <strong>{cutoffDlg.enterpriseName}</strong> 纳管协议置为「应急关阀截流」，并自动生成高优先级环保联合取证工单。
      </div>
      <div className="biz-form biz-one">
        <Field label="环保取证处置班组" req><Input value={cutoffDlg.assignee} onChange={v => setCutoffDlg(f => ({ ...f, assignee: v }))} /></Field>
        <Field label="应急关阀指令原因与说明" req><Area rows={3} value={cutoffDlg.reason} onChange={v => setCutoffDlg(f => ({ ...f, reason: v }))} /></Field>
      </div>
    </Modal>}

    {/* 弹窗 3：新增工业纳管协议 Modal */}
    {contractDlg && <Modal width={640} title="新增工业废水纳管特征因子与错峰协议" onClose={() => setContractDlg(null)}
      footer={<><Btn onClick={() => setContractDlg(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitNewContract}>保存协议</Btn></>}>
      <div className="biz-form">
        <Field label="接收净化厂" req><PlantSelect bizType="wwtp" all={false} value={contractDlg.plantId} onChange={v => setContractDlg(f => ({ ...f, plantId: v }))} plants={plants} /></Field>
        <Field label="行业类型" req><Select value={contractDlg.industryType} onChange={v => setContractDlg(f => ({ ...f, industryType: v }))} options={INDUSTRY_OPTIONS} /></Field>
        <Field label="工业企业名称" req full><Input value={contractDlg.enterpriseName} onChange={v => setContractDlg(f => ({ ...f, enterpriseName: v }))} placeholder="如：苏州工业园区XX科技有限公司" /></Field>
        <Field label="协议日纳管量 (m³/d)" req><Input type="number" value={contractDlg.agreedDailyM3} onChange={v => setContractDlg(f => ({ ...f, agreedDailyM3: v }))} /></Field>
        <Field label="基础协议费率 (元/m³)" req><Input type="number" step="0.05" value={contractDlg.baseFeeYuanM3} onChange={v => setContractDlg(f => ({ ...f, baseFeeYuanM3: v }))} /></Field>
        <Field label="协议 COD 限值 (mg/L)" req><Input type="number" value={contractDlg.stdCodLimit} onChange={v => setContractDlg(f => ({ ...f, stdCodLimit: v }))} /></Field>
        <Field label="协议氨氮限值 (mg/L)" req><Input type="number" value={contractDlg.stdNh3Limit} onChange={v => setContractDlg(f => ({ ...f, stdNh3Limit: v }))} /></Field>
        <Field label="特征因子清单" full><Input value={contractDlg.featurePollutants} onChange={v => setContractDlg(f => ({ ...f, featurePollutants: v }))} placeholder="如：总铜/总镍/苯胺/AOX/氟化物" /></Field>
        <Field label="错峰排放时段协议"><Input value={contractDlg.staggerSchedule} onChange={v => setContractDlg(f => ({ ...f, staggerSchedule: v }))} /></Field>
        <Field label="企业环保联系人"><Input value={contractDlg.contactName} onChange={v => setContractDlg(f => ({ ...f, contactName: v }))} /></Field>
        <Field label="远程截流阀联锁" full><Check checked={contractDlg.valveRemoteReady} onChange={v => setContractDlg(f => ({ ...f, valveRemoteReady: v }))}>总排口已具备远程电动应急截流阀</Check></Field>
        <Field label="备注" full><Area rows={2} value={contractDlg.note} onChange={v => setContractDlg(f => ({ ...f, note: v }))} /></Field>
      </div>
    </Modal>}

    {/* 弹窗 4：新增膜组台账 Modal */}
    {memDlg && <Modal width={640} title="新增 MBR / UF / RO 膜组全生命周期台账" onClose={() => setMemDlg(null)}
      footer={<><Btn onClick={() => setMemDlg(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitNewMembrane}>保存膜组</Btn></>}>
      <div className="biz-form">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" all={false} value={memDlg.plantId} onChange={v => setMemDlg(f => ({ ...f, plantId: v }))} plants={plants} /></Field>
        <Field label="膜工艺段" req><Select value={memDlg.processStage} onChange={v => setMemDlg(f => ({ ...f, processStage: v }))} options={STAGE_OPTIONS} /></Field>
        <Field label="膜组编号"><Input value={memDlg.trainCode} onChange={v => setMemDlg(f => ({ ...f, trainCode: v }))} placeholder="留空自动生成，如 MBR-PJ-03" /></Field>
        <Field label="膜组件品牌规格" req><Input value={memDlg.membraneBrand} onChange={v => setMemDlg(f => ({ ...f, membraneBrand: v }))} /></Field>
        <Field label="膜组件支数" req><Input type="number" value={memDlg.moduleCount} onChange={v => setMemDlg(f => ({ ...f, moduleCount: v }))} /></Field>
        <Field label="总有效膜面积 (m²)" req><Input type="number" value={memDlg.totalAreaM2} onChange={v => setMemDlg(f => ({ ...f, totalAreaM2: v }))} /></Field>
        <Field label="投运安装日期" req><Input type="date" value={memDlg.installDate} onChange={v => setMemDlg(f => ({ ...f, installDate: v }))} /></Field>
        <Field label="设计寿命 (年)" req><Input type="number" value={memDlg.designLifeYears} onChange={v => setMemDlg(f => ({ ...f, designLifeYears: v }))} /></Field>
        <Field label="整组换膜预算 (万元)" req><Input type="number" value={memDlg.replacementCostWan} onChange={v => setMemDlg(f => ({ ...f, replacementCostWan: v }))} /></Field>
        <Field label="当前运行通量 (LMH)"><Input type="number" value={memDlg.currentFluxLmh} onChange={v => setMemDlg(f => ({ ...f, currentFluxLmh: v }))} /></Field>
        <Field label="当前 TMP (kPa)" req><Input type="number" value={memDlg.currentTmpKpa} onChange={v => setMemDlg(f => ({ ...f, currentTmpKpa: v }))} /></Field>
        <Field label="出厂基准比通量 (LMH/bar)" req><Input type="number" value={memDlg.basePermLmhBar} onChange={v => setMemDlg(f => ({ ...f, basePermLmhBar: v }))} /></Field>
        <Field label="当前比通量 (LMH/bar)" req><Input type="number" value={memDlg.currentPermLmhBar} onChange={v => setMemDlg(f => ({ ...f, currentPermLmhBar: v }))} /></Field>
        <Field label="运行备注" full><Area rows={2} value={memDlg.note} onChange={v => setMemDlg(f => ({ ...f, note: v }))} /></Field>
      </div>
    </Modal>}
  </div>
}
