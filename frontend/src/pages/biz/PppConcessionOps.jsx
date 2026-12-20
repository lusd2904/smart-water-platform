// T50-04：PPP/BOT/TOT/ROT 特许经营项目全生命周期中枢
// 覆盖：特许经营台账与移交倒计时 / 法定 CPI·电价·药价·人工水价联动调价公式引擎 / 保底水量 Take-or-Pay 按效结算
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, toast,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, AttachPanel, fmtN, today, prevMonth,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const MODE_OPTS = [
  { v: 'PPP', n: 'PPP' },
  { v: 'BOT', n: 'BOT' },
  { v: 'TOT', n: 'TOT' },
  { v: 'ROT', n: 'ROT' },
]

const MODE_META = {
  PPP: ['blue', 'PPP'],
  BOT: ['aqua', 'BOT'],
  TOT: ['purple', 'TOT'],
  ROT: ['orange', 'ROT'],
}

const PROJ_STATUS_OPTS = [
  { v: 'operating', n: '正常运营中' },
  { v: 'price_adjusting', n: '调价听证中' },
  { v: 'handback_prep', n: '移交准备期' },
  { v: 'transferred', n: '已无偿移交' },
]

const PROJ_STATUS_META = {
  operating: ['green', '正常运营中'],
  price_adjusting: ['orange', '调价听证中'],
  handback_prep: ['red', '移交准备期'],
  transferred: ['gray', '已无偿移交'],
}

const ADJ_STAGE_OPTS = [
  { v: 'draft', n: '测算草稿' },
  { v: 'submitted', n: '已报审' },
  { v: 'hearing', n: '价格听证中' },
  { v: 'approved', n: '已批复生效' },
  { v: 'rejected', n: '已驳回' },
]

const ADJ_STAGE_META = {
  draft: ['gray', '测算草稿'],
  submitted: ['blue', '已报审'],
  hearing: ['orange', '价格听证中'],
  approved: ['green', '已批复生效'],
  rejected: ['red', '已驳回'],
}

const SETTLE_STATUS_OPTS = [
  { v: 'draft', n: '待对账草稿' },
  { v: 'confirmed', n: '政府已确认' },
  { v: 'paid', n: '已拨付结清' },
]

const SETTLE_STATUS_META = {
  draft: ['gray', '待对账草稿'],
  confirmed: ['blue', '政府已确认'],
  paid: ['green', '已拨付结清'],
}

const DEFAULT_WEIGHTS = {
  weightPower: '0.28',
  weightChem: '0.16',
  weightLabor: '0.22',
  weightCpi: '0.19',
  weightFixed: '0.15',
}

function safeNum(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function fmtVal(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
}

function parseStrict(raw) {
  const s = String(raw ?? '').trim()
  if (s === '') return null
  const n = Number(s)
  return Number.isFinite(n) ? n : NaN
}

function escHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, ch => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[ch]))
}

function tagOf(dict, key) {
  const item = dict[key] || ['gray', key || '--']
  return <Tag c={item[0]} dot>{item[1]}</Tag>
}

function ReserveBar({ ratio, warn }) {
  const pct = Math.max(0, Math.min(100, safeNum(ratio)))
  const color = pct >= 85 ? '#10b981' : warn ? '#ef4444' : pct >= 55 ? '#1677ff' : '#f59e0b'
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 120 }}>
      <div style={{ flex: 1, height: 8, background: '#e2e8f0', borderRadius: 4, overflow: 'hidden' }}>
        <div style={{ width: `${pct}%`, height: '100%', background: color, borderRadius: 4, transition: 'width .25s ease' }} />
      </div>
      <span style={{ ...NUM_STYLE, fontSize: 12, fontWeight: 600, color, width: 48, textAlign: 'right' }}>
        {fmtVal(ratio, 1)}%
      </span>
    </div>
  )
}

function FactorSlider({ label, value, onChange, min = -20, max = 30, step = 0.2, unit = '%' }) {
  const n = safeNum(value)
  const color = n > 0 ? '#dc2626' : n < 0 ? '#059669' : '#1677ff'
  return (
    <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: '8px 10px' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
        <span style={{ fontSize: 12, fontWeight: 600, color: '#334155' }}>{label}</span>
        <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
          <input
            type="number"
            className="biz-in"
            min={min}
            max={max}
            step={step}
            value={value}
            onChange={e => onChange(e.target.value)}
            style={{ width: 68, padding: '2px 6px', textAlign: 'right', ...NUM_STYLE }}
          />
          <span style={{ fontSize: 12, fontWeight: 700, color }}>{unit}</span>
        </div>
      </div>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={n}
        onChange={e => onChange(e.target.value)}
        style={{ width: '100%', accentColor: color }}
      />
    </div>
  )
}

function printPriceAdjustSheet(con, adjust) {
  if (!con) return
  const w = window.open('', '_blank', 'width=920,height=760')
  if (!w) {
    toast.err('浏览器拦截了打印窗口，请允许弹窗后重试')
    return
  }
  const adj = adjust || {}
  const wSum = safeNum(adj.weightPower) + safeNum(adj.weightChem) + safeNum(adj.weightLabor) + safeNum(adj.weightCpi) + safeNum(adj.weightFixed)
  const stageLabel = (ADJ_STAGE_META[adj.adjustStage] || [null, '预演测算单'])[1]
  const modeLabel = (MODE_META[con.modeType] || [null, con.modeType])[1]
  const annualVol = safeNum(con.designCapWanM3D) * 365 * safeNum(con.guaranteedRatioPct) / 100
  const impactWan = adj.proposedPriceYuan
    ? (safeNum(adj.proposedPriceYuan) - safeNum(adj.oldPriceYuan)) * annualVol
    : 0

  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
  <title>特许经营水价调整测算申请书 - ${escHtml(con.projectCode)}</title>
  <style>
    body{font-family:"PingFang SC","Microsoft YaHei",sans-serif;color:#0f172a;padding:30px 36px;line-height:1.6}
    h1{font-size:21px;text-align:center;margin:0 0 6px;letter-spacing:1px}
    .sub{text-align:center;color:#475569;font-size:13px;margin-bottom:20px}
    h2{font-size:14px;color:#0f172a;border-left:3px solid #1677ff;padding-left:8px;margin:18px 0 8px}
    table{width:100%;border-collapse:collapse;font-size:13px;margin-bottom:12px}
    th,td{border:1px solid #cbd5e1;padding:8px 10px;text-align:left}
    th{background:#f1f5f9;color:#334155;font-weight:600}
    .num{text-align:right;font-variant-numeric:tabular-nums}
    .box{background:#f8fafc;border:1px solid #cbd5e1;padding:12px 14px;border-radius:6px;font-size:13px;margin-top:8px}
    .ok{color:#047857;font-weight:700}
    .warn{color:#b91c1c;font-weight:700}
    .signs{display:flex;justify-content:space-between;margin-top:42px;font-size:13px}
    @media print{.noprint{display:none}}
  </style></head><body>
  <h1>特许经营水价调整测算申请书</h1>
  <div class="sub">项目编号：${escHtml(con.projectCode)}　｜　申请单号：${escHtml(adj.adjustCode || '待编号')}　｜　当前阶段：${escHtml(stageLabel)}　｜　打印日期：${escHtml(today())}</div>
  <h2>一、特许经营项目基本参数</h2>
  <table>
    <tr><th style="width:18%">项目名称</th><td style="width:32%">${escHtml(con.projectName)}</td><th style="width:18%">特许模式</th><td>${escHtml(modeLabel)}</td></tr>
    <tr><th>政府实施机构</th><td>${escHtml(con.grantorGov)}</td><th>所属厂站</th><td>${escHtml(con.plantName || '--')}</td></tr>
    <tr><th>特许经营期</th><td>${escHtml(con.startDate)} 至 ${escHtml(con.handbackDate)}（${escHtml(con.concessionYears)} 年）</td><th>剩余年限</th><td class="num">${escHtml(fmtVal(con.remainingYears, 2))} 年</td></tr>
    <tr><th>设计规模</th><td class="num">${escHtml(fmtVal(con.designCapWanM3D, 2))} 万m³/d</td><th>保底水量比例</th><td class="num">${escHtml(fmtVal(con.guaranteedRatioPct, 1))}%</td></tr>
    <tr><th>上次调价日期</th><td>${escHtml(con.lastAdjustDate || '--')}</td><th>法定触发阈值</th><td class="num">${escHtml(fmtVal(con.triggerThresholdPct, 2))}%</td></tr>
    <tr><th>现行基本单价</th><td class="num">${escHtml(fmtVal(con.baseUnitPrice, 4))} 元/m³</td><th>重置准备金进度</th><td class="num">${escHtml(fmtVal(con.handbackReserveWan, 1))} / ${escHtml(fmtVal(con.targetReserveWan, 1))} 万元</td></tr>
  </table>
  <h2>二、法定五因子权重与综合成本变动精算表</h2>
  <table>
    <thead><tr><th>联动成本因子</th><th class="num">合同约定权重</th><th class="num">较基期涨跌幅</th><th class="num">加权贡献指数</th><th>说明</th></tr></thead>
    <tbody>
      <tr><td>电力价格 (Power)</td><td class="num">${escHtml(fmtVal(adj.weightPower ?? 0.28, 2))}</td><td class="num">${escHtml(fmtVal(adj.deltaPowerPct ?? 0, 2))}%</td><td class="num">${escHtml(fmtVal(safeNum(adj.weightPower ?? 0.28) * safeNum(adj.deltaPowerPct), 4))}%</td><td>按工业目录电价与峰谷结算均值核定</td></tr>
      <tr><td>水处理药剂 (Chem)</td><td class="num">${escHtml(fmtVal(adj.weightChem ?? 0.16, 2))}</td><td class="num">${escHtml(fmtVal(adj.deltaChemPct ?? 0, 2))}%</td><td class="num">${escHtml(fmtVal(safeNum(adj.weightChem ?? 0.16) * safeNum(adj.deltaChemPct), 4))}%</td><td>含 PAC、乙酸钠及次氯酸钠招标均价</td></tr>
      <tr><td>人工成本 (Labor)</td><td class="num">${escHtml(fmtVal(adj.weightLabor ?? 0.22, 2))}</td><td class="num">${escHtml(fmtVal(adj.deltaLaborPct ?? 0, 2))}%</td><td class="num">${escHtml(fmtVal(safeNum(adj.weightLabor ?? 0.22) * safeNum(adj.deltaLaborPct), 4))}%</td><td>参照当地在岗职工年平均工资指数</td></tr>
      <tr><td>居民消费价格 (CPI)</td><td class="num">${escHtml(fmtVal(adj.weightCpi ?? 0.19, 2))}</td><td class="num">${escHtml(fmtVal(adj.deltaCpiPct ?? 0, 2))}%</td><td class="num">${escHtml(fmtVal(safeNum(adj.weightCpi ?? 0.19) * safeNum(adj.deltaCpiPct), 4))}%</td><td>国家统计局苏州市年度 CPI 公告值</td></tr>
      <tr><td>折旧与固定 (Fixed)</td><td class="num">${escHtml(fmtVal(adj.weightFixed ?? 0.15, 2))}</td><td class="num">0.00%</td><td class="num">0.0000%</td><td>固定不动权重，不随物价指数浮动</td></tr>
      <tr><th>合计校验</th><th class="num">${escHtml(fmtVal(wSum > 0 ? wSum : 1, 4))}</th><th class="num">--</th><th class="num">${escHtml(fmtVal(adj.compositeIndexPct ?? 0, 4))}%</th><th>${adj.triggerMet ? '<span class="ok">达到触发阈值</span>' : '<span class="warn">未达常规触发阈值</span>'}</th></tr>
    </tbody>
  </table>
  <div class="box">
    <b>核定公式与测算结论：</b><br/>
    建议新基本单价 = ${escHtml(fmtVal(adj.oldPriceYuan ?? con.baseUnitPrice, 4))} × (1 + ${escHtml(fmtVal(adj.compositeIndexPct ?? 0, 4))}%) = <b>${escHtml(fmtVal(adj.proposedPriceYuan ?? con.baseUnitPrice, 4))} 元/m³</b>；<br/>
    批复执行单价：<b>${escHtml(adj.approvedPriceYuan > 0 ? fmtVal(adj.approvedPriceYuan, 4) + ' 元/m³' : '待价格听证批复')}</b>　｜　听证/批复文号：${escHtml(adj.hearingRefNo || '--')}　｜　生效日期：${escHtml(adj.effectiveDate || '--')}<br/>
    按年化保底水量 ${escHtml(fmtVal(annualVol, 1))} 万m³ 折算，预计年增收影响：<b>${impactWan >= 0 ? '+' : ''}${escHtml(fmtVal(impactWan, 2))} 万元/年</b>。
  </div>
  <h2>三、申报与审批意见</h2>
  <table>
    <tr><th style="width:18%">经办申报人</th><td style="width:32%">${escHtml(adj.applicantName || '--')}</td><th style="width:18%">审批复核人</th><td>${escHtml(adj.approverName || '--')}</td></tr>
    <tr><th>备注与政策依据</th><td colspan="3">${escHtml(adj.note || '无')}</td></tr>
  </table>
  <div class="signs"><span>申报单位负责人：______________</span><span>财务总监审核：______________</span><span>政府实施机构签章：______________</span></div>
  <div class="noprint" style="text-align:center;margin-top:24px"><button onclick="window.print()" style="padding:8px 22px;font-size:14px;cursor:pointer">立即打印申请书</button></div>
  </body></html>`
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function PppConcessionOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('finance.edit') || can('finance.approve') || can('project.edit')
  const canApprove = can('finance.approve')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'price-adjusts' ? 'price-adjusts' : rawTab === 'take-or-pay' ? 'take-or-pay' : 'concessions'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const focusedRef = useRef('')

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t50-ppp-contract/overview', { plantId }), [plantId])
  const d = ov.data
  const ppp = d?.ppp

  const [detailId, setDetailId] = useState(null)

  useEffect(() => {
    if (focusId > 0 && tab === 'concessions' && focusedRef.current !== `concessions:${focusId}`) {
      focusedRef.current = `concessions:${focusId}`
      setDetailId(focusId)
    }
  }, [tab, focusId])
  const [showNewCon, setShowNewCon] = useState(false)
  const [showCalcTop, setShowCalcTop] = useState(false)
  const [approveRow, setApproveRow] = useState(null)
  const [approveAction, setApproveAction] = useState('approve')

  const reloadAll = () => {
    ov.reload()
    setRefreshTick(t => t + 1)
  }
  const [refreshTick, setRefreshTick] = useState(0)

  const volChartOpt = useMemo(() => {
    const items = d?.charts?.volCompare || []
    if (!items.length) return null
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          const idx = params?.[0]?.dataIndex ?? 0
          const it = items[idx]
          if (!it) return ''
          return `<b>${it.projectName}</b> (${it.periodMonth || '--'})<br/>保底水量：${fmtVal(it.guaranteedVolWan)} 万m³<br/>实际水量：${fmtVal(it.actualVolWan)} 万m³<br/>保底补差：${fmtVal(it.shortfallVolWan)} 万m³ · 超额：${fmtVal(it.excessVolWan)} 万m³`
        },
      },
      legend: { top: 0, left: 'center' },
      grid: { left: 58, right: 24, top: 46, bottom: 48 },
      xAxis: {
        type: 'category',
        data: items.map(x => x.projectCode),
        axisLabel: { fontSize: 11, rotate: 14 },
      },
      yAxis: { type: 'value', name: '万m³' },
      series: [
        { name: '保底水量(万m³)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.guaranteedVolWan) },
        { name: '实际水量(万m³)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.actualVolWan) },
        { name: '补差水量(万m³)', type: 'line', symbolSize: 7, itemStyle: { color: '#ef4444' }, lineStyle: { width: 2, type: 'dashed' }, data: items.map(x => x.shortfallVolWan) },
      ],
    }
  }, [d])

  const reserveChartOpt = useMemo(() => {
    const items = d?.charts?.reserveProgress || []
    if (!items.length) return null
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          const idx = params?.[0]?.dataIndex ?? 0
          const it = items[idx]
          if (!it) return ''
          return `<b>${it.projectName}</b><br/>已计提准备金：${fmtVal(it.handbackReserveWan)} 万元<br/>目标准备金：${fmtVal(it.targetReserveWan)} 万元<br/>充足率：<b>${fmtVal(it.reserveRatioPct, 1)}%</b> · 剩余 ${fmtVal(it.remainingYears, 2)} 年`
        },
      },
      legend: { top: 0, left: 'center' },
      grid: { left: 58, right: 50, top: 46, bottom: 48 },
      xAxis: {
        type: 'category',
        data: items.map(x => x.projectCode),
        axisLabel: { fontSize: 11, rotate: 14 },
      },
      yAxis: [
        { type: 'value', name: '万元' },
        { type: 'value', name: '%', max: 120 },
      ],
      series: [
        { name: '已计提(万元)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#0ea5e9', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.handbackReserveWan) },
        { name: '目标(万元)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#cbd5e1', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.targetReserveWan) },
        { name: '充足率(%)', type: 'line', yAxisIndex: 1, symbolSize: 7, itemStyle: { color: '#f59e0b' }, lineStyle: { width: 2 }, data: items.map(x => x.reserveRatioPct) },
      ],
    }
  }, [d])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <FilterBar
        right={<>
          <Btn icon="refresh" onClick={reloadAll}>刷新数据</Btn>
          {canEdit && <Btn kind="soft" icon="sliders" onClick={() => setShowCalcTop(true)}>保底水量结算测算</Btn>}
          {canEdit && <Btn kind="pri" icon="plus" onClick={() => setShowNewCon(true)}>新建特许经营项目</Btn>}
        </>}
      >
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
        <Tag c="blue" icon="shield">PPP / BOT / TOT / ROT 全生命周期</Tag>
        {ppp?.adjustDueCount > 0 && <Tag c="orange" icon="clock">调价窗口到期 {ppp.adjustDueCount} 个</Tag>}
        {ppp?.handbackPrepCount > 0 && <Tag c="red" icon="alert">移交准备期 {ppp.handbackPrepCount} 个</Tag>}
      </FilterBar>

      <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
        <Stat k="特许经营总投资" v={fmtVal(ppp?.totalInvestWan, 0)} unit="万元" icon="building" tone="blue" sub={`在管项目 ${ppp?.projectCount ?? '--'} 个`} />
        <Stat k="平均剩余特许期" v={fmtVal(ppp?.avgRemainingYears, 1)} unit="年" icon="clock" tone="aqua" sub={`移交倒计时 ${ppp?.handbackPrepCount ?? 0} 个`} />
        <Stat k="重置准备金充足率" v={fmtVal(ppp?.reserveRatioPct, 1)} unit="%" icon="shield" tone={safeNum(ppp?.reserveRatioPct) >= 60 ? 'green' : 'orange'} sub={`${fmtVal(ppp?.handbackReserveWan, 0)} / ${fmtVal(ppp?.targetReserveWan, 0)} 万`} />
        <Stat k="累计保底补差水量" v={fmtVal(ppp?.shortfallVolWan, 1)} unit="万m³" icon="drop" tone="purple" sub={`估补差 ${fmtVal(ppp?.shortfallFeeEstWan, 1)} 万元`} />
        <Stat k="待审调价申请单" v={ppp?.pendingAdjusts ?? '--'} unit="单" icon="trendUp" tone={safeNum(ppp?.pendingAdjusts) > 0 ? 'orange' : 'green'} sub={`调价中项目 ${ppp?.adjustingCount ?? 0} 个`} />
        <Stat k="累计政府应付服务费" v={fmtVal(ppp?.totalPayableWan, 1)} unit="万元" icon="money" tone="green" sub={`已建结算单 ${ppp?.settleCount ?? 0} 笔`} />
      </div>

      <div className="biz-grid2" style={{ gap: 14 }}>
        <Card icon="chart" title="各项目最新保底水量 vs 实际水量对比" sub="Take-or-Pay 保底线与补差水量监测">
          <BizChart option={volChartOpt} height={260} />
        </Card>
        <Card icon="shield" title="期满移交大修重置准备金计提进度" sub="确保期满无偿移交时设施完好达标">
          <BizChart option={reserveChartOpt} height={260} />
        </Card>
      </div>

      <Tabs
        value={tab}
        onChange={t => setQs({ tab: t })}
        items={[
          { k: 'concessions', n: '特许经营项目台账与移交倒计时', icon: 'building', c: ppp?.projectCount },
          { k: 'price-adjusts', n: '法定水价联动调价公式引擎与审批', icon: 'sliders', c: ppp?.pendingAdjusts },
          { k: 'take-or-pay', n: '保底水量 Take-or-Pay 与按效付费结算', icon: 'drop', c: ppp?.settleCount },
        ]}
      />

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'concessions' && (
        <ConcessionTab
          plantId={plantId}
          focusId={focusId}
          refreshTick={refreshTick}
          onOpenDetail={id => setDetailId(id)}
        />
      )}

      {tab === 'price-adjusts' && (
        <PriceAdjustTab
          plantId={plantId}
          canEdit={canEdit}
          canApprove={canApprove}
          focusId={focusId}
          focusedRef={focusedRef}
          refreshTick={refreshTick}
          onChanged={reloadAll}
          onOpenDetail={id => setDetailId(id)}
          onOpenApprove={(row, act) => { setApproveRow(row); setApproveAction(act) }}
        />
      )}

      {tab === 'take-or-pay' && (
        <TakeOrPayTab
          plantId={plantId}
          canEdit={canEdit}
          canApprove={canApprove}
          focusId={focusId}
          focusedRef={focusedRef}
          refreshTick={refreshTick}
          onChanged={reloadAll}
          onOpenCalc={() => setShowCalcTop(true)}
          onOpenDetail={id => setDetailId(id)}
        />
      )}

      {detailId != null && (
        <ConcessionDetailDrawer
          id={detailId}
          canEdit={canEdit}
          canApprove={canApprove}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
          onOpenApprove={(row, act) => { setApproveRow(row); setApproveAction(act) }}
        />
      )}

      {showNewCon && (
        <NewConcessionModal
          plants={plants}
          onClose={() => setShowNewCon(false)}
          onDone={() => { setShowNewCon(false); reloadAll() }}
        />
      )}

      {showCalcTop && (
        <CalcTakeOrPayModal
          plantId={plantId}
          onClose={() => setShowCalcTop(false)}
          onDone={() => { setShowCalcTop(false); reloadAll() }}
        />
      )}

      {approveRow && (
        <ApprovePriceAdjustModal
          row={approveRow}
          defaultAction={approveAction}
          onClose={() => setApproveRow(null)}
          onDone={() => { setApproveRow(null); reloadAll() }}
        />
      )}
    </div>
  )
}

function ConcessionTab({ plantId, focusId, refreshTick, onOpenDetail }) {
  const [modeType, setModeType] = useState('')
  const [projStatus, setProjStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)

  const st = useLoad(
    () => biz.get('/t50-ppp-contract/concessions', { plantId, modeType, projStatus, q: kw, page, size: PAGE_SIZE }),
    [plantId, modeType, projStatus, kw, page, refreshTick],
  )
  const rows = st.data?.list || []

  const doExport = () => {
    if (!rows.length) { toast.err('暂无可导出的项目数据'); return }
    exportCsv(
      `特许经营项目台账_${today()}.csv`,
      ['项目编码', '项目名称', '模式', '政府实施机构', '总投资(万)', '剩余年限', '设计规模(万m³/d)', '保底比例(%)', '现行单价(元/m³)', '已提准备金(万)', '目标准备金(万)', '充足率(%)', '状态'],
      rows.map(r => [
        r.projectCode, r.projectName, r.modeType, r.grantorGov, r.totalInvestWan, r.remainingYears,
        r.designCapWanM3D, r.guaranteedRatioPct, r.baseUnitPrice, r.handbackReserveWan, r.targetReserveWan,
        r.reserveRatioPct, (PROJ_STATUS_META[r.projStatus] || [null, r.projStatus])[1],
      ]),
    )
  }

  const columns = [
    {
      k: 'projectCode', t: '项目编码 / 名称', w: 230,
      r: r => (
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <b style={NUM_STYLE}>{r.projectCode}</b>
            {tagOf(MODE_META, r.modeType)}
          </div>
          <div className="biz-muted" style={{ fontSize: 12 }}>{r.projectName}</div>
        </div>
      ),
    },
    { k: 'grantorGov', t: '政府实施机构', w: 150, r: r => <span>{r.grantorGov}<div className="biz-muted" style={{ fontSize: 11 }}>{r.plantName || '--'}</div></span> },
    { k: 'totalInvestWan', t: '总投资(万)', num: true, w: 100, r: r => <span style={NUM_STYLE}>{fmtVal(r.totalInvestWan, 0)}</span> },
    {
      k: 'remainingYears', t: '剩余特许期 / 移交日', w: 150,
      r: r => (
        <div>
          <b style={{ ...NUM_STYLE, color: r.remainingYears <= 2 ? '#dc2626' : r.remainingYears <= 5 ? '#d97706' : '#0f172a' }}>
            {fmtVal(r.remainingYears, 2)} 年
          </b>
          <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{r.handbackDate} 移交</div>
        </div>
      ),
    },
    {
      k: 'baseUnitPrice', t: '基本单价 / 保底比例', num: true, w: 135,
      r: r => (
        <div>
          <b style={NUM_STYLE}>{fmtVal(r.baseUnitPrice, 4)}</b> <small className="biz-muted">元/m³</small>
          <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>保底 {fmtVal(r.guaranteedRatioPct, 0)}% · {fmtVal(r.designCapWanM3D, 1)} 万m³/d</div>
        </div>
      ),
    },
    {
      k: 'reserveRatioPct', t: '移交重置准备金进度', w: 170,
      r: r => (
        <div>
          <ReserveBar ratio={r.reserveRatioPct} warn={r.remainingYears <= 2 && r.reserveRatioPct < 90} />
          <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{fmtVal(r.handbackReserveWan, 0)} / {fmtVal(r.targetReserveWan, 0)} 万</div>
        </div>
      ),
    },
    {
      k: 'projStatus', t: '状态 / 调价窗口', w: 130,
      r: r => (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          {tagOf(PROJ_STATUS_META, r.projStatus)}
          {r.adjustDueFlag && <Tag c="orange" icon="clock">已达调价窗口</Tag>}
        </div>
      ),
    },
    {
      k: 'op', t: '操作', w: 96, fixed: 'right',
      r: r => <Btn sm kind="link" icon="eye" onClick={e => { e.stopPropagation(); onOpenDetail(r.id) }}>全景档案</Btn>,
    },
  ]

  return (
    <Card
      flush
      title="特许经营项目台账"
      icon="building"
      sub="按剩余特许期升序排列，临近期满移交项目自动置顶警示"
      ext={<Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>}
    >
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar>
          <Select value={modeType} onChange={v => { setModeType(v); setPage(1) }} options={MODE_OPTS} all="全部模式" style={{ minWidth: 120 }} />
          <Select value={projStatus} onChange={v => { setProjStatus(v); setPage(1) }} options={PROJ_STATUS_OPTS} all="全部状态" style={{ minWidth: 140 }} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/名称/政府机构" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={rows} selected={focusId > 0 ? focusId : null} loading={st.loading} onRow={r => onOpenDetail(r.id)} empty="暂无特许经营项目记录" />
      <div style={{ padding: '0 14px 12px' }}>
        <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>
  )
}

function PriceAdjustTab({ plantId, canEdit, canApprove, focusId, focusedRef, refreshTick, onChanged, onOpenDetail, onOpenApprove }) {
  const [run, busy] = useAct()
  const [stage, setStage] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)

  const conLoad = useLoad(() => biz.get('/t50-ppp-contract/concessions', { plantId, page: 1, size: 50 }), [plantId, refreshTick])
  const concessions = conLoad.data?.list || []

  const listLoad = useLoad(
    () => biz.get('/t50-ppp-contract/price-adjusts', { plantId, adjustStage: stage, q: kw, page, size: PAGE_SIZE }),
    [plantId, stage, kw, page, refreshTick],
  )
  const rows = listLoad.data?.list || []

  useEffect(() => {
    if (focusId > 0 && rows.length > 0 && focusedRef.current !== `price-adjusts:${focusId}`) {
      const hit = rows.find(r => Number(r.id) === focusId)
      if (hit && hit.concessionId) {
        focusedRef.current = `price-adjusts:${focusId}`
        onOpenDetail(hit.concessionId)
      }
    }
  }, [focusId, rows, focusedRef, onOpenDetail])

  // 沙盘状态
  const [selectedConId, setSelectedConId] = useState('')
  const activeCon = useMemo(() => {
    const targetId = Number(selectedConId)
    if (targetId > 0) return concessions.find(x => x.id === targetId) || concessions[0]
    return concessions[0]
  }, [concessions, selectedConId])

  const [weights, setWeights] = useState(DEFAULT_WEIGHTS)
  const [deltas, setDeltas] = useState({
    deltaPowerPct: '9.5',
    deltaChemPct: '11.2',
    deltaLaborPct: '8.4',
    deltaCpiPct: '3.6',
  })
  const [specialBasis, setSpecialBasis] = useState('')
  const [simNote, setSimNote] = useState('')
  const [serverSim, setServerSim] = useState(null)

  const liveCalc = useMemo(() => {
    const wp = safeNum(weights.weightPower)
    const wc = safeNum(weights.weightChem)
    const wl = safeNum(weights.weightLabor)
    const wi = safeNum(weights.weightCpi)
    const wf = safeNum(weights.weightFixed)
    const wSum = wp + wc + wl + wi + wf
    const wOk = Math.abs(wSum - 1.0) <= 0.005

    const dp = safeNum(deltas.deltaPowerPct)
    const dc = safeNum(deltas.deltaChemPct)
    const dl = safeNum(deltas.deltaLaborPct)
    const di = safeNum(deltas.deltaCpiPct)

    const composite = wp * dp + wc * dc + wl * dl + wi * di
    const oldP = activeCon ? safeNum(activeCon.baseUnitPrice) : 0
    const threshold = activeCon ? safeNum(activeCon.triggerThresholdPct) : 5.0
    const newP = oldP * (1 + composite / 100)
    const triggerMet = composite >= threshold - 1e-9
    const annualVol = activeCon ? safeNum(activeCon.designCapWanM3D) * 365 * safeNum(activeCon.guaranteedRatioPct) / 100 : 0
    const annualImpact = (newP - oldP) * annualVol
    return { wSum, wOk, composite, oldP, newP, threshold, triggerMet, annualVol, annualImpact }
  }, [weights, deltas, activeCon])

  const buildPayload = (dryRun, adjustStage) => ({
    concessionId: activeCon?.id,
    dryRun,
    adjustStage,
    weightPower: parseStrict(weights.weightPower),
    weightChem: parseStrict(weights.weightChem),
    weightLabor: parseStrict(weights.weightLabor),
    weightCpi: parseStrict(weights.weightCpi),
    weightFixed: parseStrict(weights.weightFixed),
    deltaPowerPct: safeNum(deltas.deltaPowerPct),
    deltaChemPct: safeNum(deltas.deltaChemPct),
    deltaLaborPct: safeNum(deltas.deltaLaborPct),
    deltaCpiPct: safeNum(deltas.deltaCpiPct),
    specialPolicyBasis: specialBasis.trim(),
    note: simNote.trim(),
  })

  const doDryRun = async () => {
    if (!activeCon) { toast.err('请先选择特许经营项目'); return }
    const res = await run(() => biz.post('/t50-ppp-contract/price-adjusts/simulate', buildPayload(true, 'draft')), '服务端精算校验通过')
    if (res) setServerSim(res)
  }

  const doSubmitAdjust = async targetStage => {
    if (!activeCon) { toast.err('请先选择特许经营项目'); return }
    const msg = targetStage === 'draft' ? '已保存调价测算草稿' : '已提交正式调价申请并更新项目状态'
    const res = await run(() => biz.post('/t50-ppp-contract/price-adjusts/simulate', buildPayload(false, targetStage)), msg)
    if (res) {
      setServerSim(null)
      setSpecialBasis('')
      setSimNote('')
      onChanged()
    }
  }

  const applyPreset = type => {
    if (type === 'stress') {
      setDeltas({ deltaPowerPct: '14.5', deltaChemPct: '18.0', deltaLaborPct: '10.0', deltaCpiPct: '4.5' })
    } else if (type === 'normal') {
      setDeltas({ deltaPowerPct: '9.5', deltaChemPct: '11.2', deltaLaborPct: '8.4', deltaCpiPct: '3.6' })
    } else if (type === 'mild') {
      setDeltas({ deltaPowerPct: '3.0', deltaChemPct: '4.0', deltaLaborPct: '3.5', deltaCpiPct: '1.8' })
    } else {
      setWeights(DEFAULT_WEIGHTS)
    }
    setServerSim(null)
  }

  const columns = [
    {
      k: 'adjustCode', t: '申请单号 / 项目', w: 220,
      r: r => (
        <div>
          <b style={NUM_STYLE}>{r.adjustCode}</b>
          <div className="biz-muted" style={{ fontSize: 12 }}>{r.projectCode} · {r.projectName}</div>
        </div>
      ),
    },
    {
      k: 'compositeIndexPct', t: '综合指数 / 触发', num: true, w: 145,
      r: r => (
        <div>
          <b style={{ ...NUM_STYLE, color: r.triggerMet ? '#dc2626' : '#64748b' }}>
            {r.compositeIndexPct > 0 ? '+' : ''}{fmtVal(r.compositeIndexPct, 2)}%
          </b>
          <div style={{ marginTop: 2 }}>
            {r.triggerMet ? <Tag c="red">达标(≥{fmtVal(r.triggerThresholdPct ?? 5, 1)}%)</Tag> : <Tag c="gray">未达阈值</Tag>}
          </div>
        </div>
      ),
    },
    {
      k: 'proposedPriceYuan', t: '原单价 → 建议/批复价', num: true, w: 185,
      r: r => (
        <div style={NUM_STYLE}>
          <span className="biz-muted">{fmtVal(r.oldPriceYuan, 4)}</span> → <b style={{ color: '#1677ff' }}>{fmtVal(r.proposedPriceYuan, 4)}</b>
          {r.approvedPriceYuan > 0 && (
            <div style={{ fontSize: 11, color: '#059669', fontWeight: 600 }}>批复：{fmtVal(r.approvedPriceYuan, 4)} 元/m³</div>
          )}
        </div>
      ),
    },
    {
      k: 'annualImpactWan', t: '预计年增收(万)', num: true, w: 120,
      r: r => <b style={{ ...NUM_STYLE, color: safeNum(r.annualImpactWan) >= 0 ? '#059669' : '#dc2626' }}>{safeNum(r.annualImpactWan) >= 0 ? '+' : ''}{fmtVal(r.annualImpactWan, 1)}</b>,
    },
    {
      k: 'hearingRefNo', t: '听证文号 / 审批链', w: 170,
      r: r => (
        <div>
          <div style={{ fontSize: 12 }}>{r.hearingRefNo || '--'}</div>
          <div className="biz-muted" style={{ fontSize: 11 }}>申报：{r.applicantName || '--'} / 批复：{r.approverName || '--'}</div>
        </div>
      ),
    },
    { k: 'adjustStage', t: '阶段', w: 105, r: r => tagOf(ADJ_STAGE_META, r.adjustStage) },
    {
      k: 'op', t: '操作', w: 195, fixed: 'right',
      r: r => (
        <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
          <Btn sm kind="link" onClick={() => onOpenDetail(r.concessionId)}>档案</Btn>
          {canEdit && r.adjustStage === 'draft' && (
            <Btn sm kind="soft" onClick={() => onOpenApprove(r, 'submit')}>报审</Btn>
          )}
          {canApprove && r.adjustStage === 'submitted' && (
            <Btn sm kind="soft" onClick={() => onOpenApprove(r, 'hearing')}>听证</Btn>
          )}
          {canApprove && (r.adjustStage === 'submitted' || r.adjustStage === 'hearing') && (
            <Btn sm kind="pri" onClick={() => onOpenApprove(r, 'approve')}>批复</Btn>
          )}
        </div>
      ),
    },
  ]

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <Card
        icon="sliders"
        title="交互式“CPI / 电价 / 药价 / 人工”法定水价联动调价公式测算沙盘"
        sub="五项权重合计严格校验 == 1.0000（容差 ±0.005），综合指数达到项目阈值后允许一键正式报审"
        ext={<div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <Btn sm onClick={() => applyPreset('stress')}>电药双涨压力测试</Btn>
          <Btn sm onClick={() => applyPreset('normal')}>常规周期联动</Btn>
          <Btn sm onClick={() => applyPreset('mild')}>温和未达红线</Btn>
          <Btn sm kind="soft" onClick={() => applyPreset('weights')}>恢复标准权重</Btn>
        </div>}
      >
        <div className="biz-grid2" style={{ gap: 16, alignItems: 'start' }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <Field label="测算目标特许经营项目" req>
              <Select
                value={activeCon ? String(activeCon.id) : ''}
                onChange={v => { setSelectedConId(v); setServerSim(null) }}
                options={concessions.map(c => ({ v: String(c.id), n: `${c.projectCode} · ${c.projectName}（现价 ${fmtVal(c.baseUnitPrice, 4)} 元/m³ · 阈值 ${fmtVal(c.triggerThresholdPct, 1)}%）` }))}
              />
            </Field>
            <div className="biz-grid2" style={{ gap: 8 }}>
              <FactorSlider label="电价涨幅 ΔPower" value={deltas.deltaPowerPct} onChange={v => setDeltas(x => ({ ...x, deltaPowerPct: v }))} />
              <FactorSlider label="药剂涨幅 ΔChem" value={deltas.deltaChemPct} onChange={v => setDeltas(x => ({ ...x, deltaChemPct: v }))} />
              <FactorSlider label="人工涨幅 ΔLabor" value={deltas.deltaLaborPct} onChange={v => setDeltas(x => ({ ...x, deltaLaborPct: v }))} />
              <FactorSlider label="CPI 涨幅 ΔCPI" value={deltas.deltaCpiPct} onChange={v => setDeltas(x => ({ ...x, deltaCpiPct: v }))} min={-10} max={20} />
            </div>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
                <span style={{ fontSize: 12, fontWeight: 600 }}>五项联动权重配置（折旧固定项涨幅恒为 0%）</span>
                <Tag c={liveCalc.wOk ? 'green' : 'red'} icon={liveCalc.wOk ? 'checkCircle' : 'alert'}>
                  合计 {liveCalc.wSum.toFixed(4)} {liveCalc.wOk ? '合法' : '须等于 1.00'}
                </Tag>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 6 }}>
                {[
                  ['weightPower', '电价'],
                  ['weightChem', '药剂'],
                  ['weightLabor', '人工'],
                  ['weightCpi', 'CPI'],
                  ['weightFixed', '折旧固定'],
                ].map(([k, lbl]) => (
                  <div key={k}>
                    <div className="biz-muted" style={{ fontSize: 11, marginBottom: 2 }}>{lbl}</div>
                    <Input
                      type="number"
                      step="0.01"
                      value={weights[k]}
                      bad={!liveCalc.wOk}
                      onChange={v => setWeights(x => ({ ...x, [k]: v }))}
                      style={{ textAlign: 'right', padding: '4px 6px', ...NUM_STYLE }}
                    />
                  </div>
                ))}
              </div>
            </div>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{
              background: liveCalc.triggerMet ? '#fef2f2' : '#eff6ff',
              border: `1px solid ${liveCalc.triggerMet ? '#fecaca' : '#bfdbfe'}`,
              borderRadius: 10, padding: 14,
            }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
                <span style={{ fontWeight: 700, fontSize: 14, color: '#0f172a' }}>实时联动公式精算结果</span>
                {liveCalc.triggerMet
                  ? <Tag c="red" icon="alert">已达触发红线 (≥ {fmtVal(liveCalc.threshold, 1)}%)</Tag>
                  : <Tag c="blue" icon="info">未达触发红线 ({fmtVal(liveCalc.threshold, 1)}%)</Tag>}
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 10, marginBottom: 10 }}>
                <div style={{ background: '#fff', borderRadius: 8, padding: '8px 10px', border: '1px solid #e2e8f0' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>综合成本变动指数</div>
                  <div style={{ ...NUM_STYLE, fontSize: 22, fontWeight: 700, color: liveCalc.triggerMet ? '#dc2626' : '#1677ff' }}>
                    {liveCalc.composite >= 0 ? '+' : ''}{liveCalc.composite.toFixed(4)}%
                  </div>
                </div>
                <div style={{ background: '#fff', borderRadius: 8, padding: '8px 10px', border: '1px solid #e2e8f0' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>建议新核定基本水价</div>
                  <div style={{ ...NUM_STYLE, fontSize: 22, fontWeight: 700, color: '#0f172a' }}>
                    {liveCalc.newP.toFixed(4)} <small style={{ fontSize: 12, fontWeight: 400 }}>元/m³</small>
                  </div>
                </div>
                <div style={{ background: '#fff', borderRadius: 8, padding: '8px 10px', border: '1px solid #e2e8f0' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>现行基准单价 → 单价变动</div>
                  <div style={{ ...NUM_STYLE, fontSize: 13, fontWeight: 600 }}>
                    {liveCalc.oldP.toFixed(4)} → {liveCalc.newP - liveCalc.oldP >= 0 ? '+' : ''}{(liveCalc.newP - liveCalc.oldP).toFixed(4)} 元/m³
                  </div>
                </div>
                <div style={{ background: '#fff', borderRadius: 8, padding: '8px 10px', border: '1px solid #e2e8f0' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>按年化保底量预计增收</div>
                  <div style={{ ...NUM_STYLE, fontSize: 15, fontWeight: 700, color: liveCalc.annualImpact >= 0 ? '#059669' : '#dc2626' }}>
                    {liveCalc.annualImpact >= 0 ? '+' : ''}{fmtVal(liveCalc.annualImpact, 2)} 万元/年
                  </div>
                </div>
              </div>
              <div style={{ fontSize: 11, color: '#475569', background: '#fff', borderRadius: 6, padding: '6px 8px', border: '1px dashed #cbd5e1', ...NUM_STYLE }}>
                公式：综合指数 = {safeNum(weights.weightPower).toFixed(2)}×({safeNum(deltas.deltaPowerPct).toFixed(1)}%) + {safeNum(weights.weightChem).toFixed(2)}×({safeNum(deltas.deltaChemPct).toFixed(1)}%) + {safeNum(weights.weightLabor).toFixed(2)}×({safeNum(deltas.deltaLaborPct).toFixed(1)}%) + {safeNum(weights.weightCpi).toFixed(2)}×({safeNum(deltas.deltaCpiPct).toFixed(1)}%) = {liveCalc.composite.toFixed(4)}%
              </div>
              {serverSim && (
                <div className="biz-alert" style={{ marginTop: 8, padding: '6px 10px', fontSize: 12 }}>
                  <b>服务端 dryRun 核验：</b>{serverSim.formulaText}
                </div>
              )}
            </div>

            {!liveCalc.triggerMet && (
              <Field label="特殊政策调价依据（未达常规阈值时必填方可正式报审）">
                <Input value={specialBasis} onChange={setSpecialBasis} placeholder="如：政府下达排放提标改造指令/环保税调整文件号" />
              </Field>
            )}
            <Field label="申报说明与测算口径备注">
              <Input value={simNote} onChange={setSimNote} placeholder="简述本期电价、药剂招标价及 CPI 统计来源" />
            </Field>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <Btn icon="checkSq" loading={busy} onClick={doDryRun}>服务端试算核验</Btn>
              {canEdit && <Btn kind="soft" icon="file" loading={busy} onClick={() => doSubmitAdjust('draft')}>保存测算草稿</Btn>}
              {canEdit && <Btn kind="pri" icon="send" loading={busy} disabled={!liveCalc.wOk} onClick={() => doSubmitAdjust('submitted')}>一键提交调价申请</Btn>}
            </div>
          </div>
        </div>
      </Card>

      <Card flush title="水价调整申请与听证批复台账" icon="list" sub="批复通过后事务内自动回写特许经营主表新单价与调价日期">
        <div style={{ padding: '12px 14px 0' }}>
          <FilterBar>
            <Select value={stage} onChange={v => { setStage(v); setPage(1) }} options={ADJ_STAGE_OPTS} all="全部阶段" style={{ minWidth: 140 }} />
            <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="申请单号/项目/听证文号" />
          </FilterBar>
        </div>
        <Table columns={columns} rows={rows} selected={focusId > 0 ? focusId : null} loading={listLoad.loading} empty="暂无水价调整申请记录" />
        <div style={{ padding: '0 14px 12px' }}>
          <Pager page={page} size={PAGE_SIZE} total={listLoad.data?.total} onChange={setPage} />
        </div>
      </Card>
    </div>
  )
}

function TakeOrPayTab({ plantId, canEdit, canApprove, focusId, focusedRef, refreshTick, onChanged, onOpenCalc, onOpenDetail }) {
  const [run, busy] = useAct()
  const [periodMonth, setPeriodMonth] = useState('')
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(1)

  const st = useLoad(
    () => biz.get('/t50-ppp-contract/take-or-pay', { plantId, periodMonth, settleStatus: status, page, size: PAGE_SIZE }),
    [plantId, periodMonth, status, page, refreshTick],
  )
  const rows = st.data?.list || []

  useEffect(() => {
    if (focusId > 0 && rows.length > 0 && focusedRef.current !== `take-or-pay:${focusId}`) {
      const hit = rows.find(r => Number(r.id) === focusId)
      if (hit && hit.concessionId) {
        focusedRef.current = `take-or-pay:${focusId}`
        onOpenDetail(hit.concessionId)
      }
    }
  }, [focusId, rows, focusedRef, onOpenDetail])

  const doAction = async (row, action) => {
    const label = action === 'confirm' ? '确认政府对账' : '标记财政拨付结清'
    const res = await run(() => biz.post(`/t50-ppp-contract/take-or-pay/${row.id}/confirm`, { action }), `${label}成功`)
    if (res) onChanged()
  }

  const columns = [
    {
      k: 'settleCode', t: '结算单号 / 项目', w: 220,
      r: r => (
        <div>
          <b style={NUM_STYLE}>{r.settleCode}</b>
          <div className="biz-muted" style={{ fontSize: 12 }}>{r.projectCode} · {r.projectName}</div>
        </div>
      ),
    },
    { k: 'periodMonth', t: '账期/天数', w: 96, r: r => <div style={NUM_STYLE}><b>{r.periodMonth}</b><div className="biz-muted" style={{ fontSize: 11 }}>{r.daysInMonth} 天</div></div> },
    {
      k: 'guaranteedVolWan', t: '保底 / 实际(万m³)', num: true, w: 145,
      r: r => (
        <div style={NUM_STYLE}>
          <span>{fmtVal(r.guaranteedVolWan)}</span> / <b>{fmtVal(r.actualVolWan)}</b>
          <div style={{ fontSize: 11, color: r.shortfallVolWan > 0 ? '#dc2626' : '#059669' }}>
            {r.shortfallVolWan > 0 ? `补差 ${fmtVal(r.shortfallVolWan)}` : `超额 ${fmtVal(r.excessVolWan)}`}
          </div>
        </div>
      ),
    },
    {
      k: 'guaranteedFeeWan', t: '保底费 / 超额费(万)', num: true, w: 150,
      r: r => (
        <div style={NUM_STYLE}>
          <span>{fmtVal(r.guaranteedFeeWan)}</span> / <span>{fmtVal(r.excessFeeWan)}</span>
          <div className="biz-muted" style={{ fontSize: 11 }}>基价 {fmtVal(r.basePriceYuan, 3)} / 超 {fmtVal(r.excessPriceYuan, 3)}</div>
        </div>
      ),
    },
    {
      k: 'kpiScore', t: '绩效得分 / 折算系数', w: 150,
      r: r => (
        <div>
          <b style={{ ...NUM_STYLE, color: r.kpiScore >= 90 ? '#059669' : r.kpiScore >= 80 ? '#1677ff' : r.kpiScore >= 70 ? '#d97706' : '#dc2626' }}>
            {fmtVal(r.kpiScore, 1)} 分
          </b> × <b style={NUM_STYLE}>{(safeNum(r.perfFactor) * 100).toFixed(0)}%</b>
          <div className="biz-muted" style={{ fontSize: 11 }}>{r.perfTierLabel}</div>
        </div>
      ),
    },
    {
      k: 'payableFeeWan', t: '最终应付(万元)', num: true, w: 120,
      r: r => <b style={{ ...NUM_STYLE, color: '#0f172a', fontSize: 14 }}>{fmtVal(r.payableFeeWan)}</b>,
    },
    { k: 'settleStatus', t: '状态 / 应收台账', w: 145, r: r => (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
        {tagOf(SETTLE_STATUS_META, r.settleStatus)}
        {r.arLedgerCode && <Tag c="green">{r.arLedgerCode}</Tag>}
      </div>
    ) },
    {
      k: 'op', t: '操作', w: 165, fixed: 'right',
      r: r => (
        <div style={{ display: 'flex', gap: 4 }}>
          <Btn sm kind="link" onClick={() => onOpenDetail(r.concessionId)}>档案</Btn>
          {canApprove && r.settleStatus === 'draft' && (
            <Btn sm kind="pri" loading={busy} onClick={() => doAction(r, 'confirm')}>确认对账</Btn>
          )}
          {canApprove && r.settleStatus === 'confirmed' && (
            <Btn sm kind="ok" loading={busy} onClick={() => doAction(r, 'pay')}>拨付结清</Btn>
          )}
        </div>
      ),
    },
  ]

  return (
    <Card
      flush
      icon="drop"
      title="月度保底水量 Take-or-Pay 与按效付费结算台账"
      sub="依据财办金〔2020〕13 号：≥90分付100%、80~89.9分付95%、70~79.9分付85%、<70分付70%"
      ext={canEdit && <Btn sm kind="pri" icon="plus" onClick={onOpenCalc}>新建/精算月度结算</Btn>}
    >
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar>
          <Input type="month" value={periodMonth} onChange={v => { setPeriodMonth(v); setPage(1) }} style={{ width: 150 }} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} options={SETTLE_STATUS_OPTS} all="全部状态" style={{ minWidth: 140 }} />
          {(periodMonth || status) && <Btn sm onClick={() => { setPeriodMonth(''); setStatus(''); setPage(1) }}>清除筛选</Btn>}
        </FilterBar>
      </div>
      <Table columns={columns} rows={rows} selected={focusId > 0 ? focusId : null} loading={st.loading} empty="暂无保底水量结算记录" />
      <div style={{ padding: '0 14px 12px' }}>
        <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>
  )
}

function ConcessionDetailDrawer({ id, canEdit, canApprove, onClose, onChanged, onOpenApprove }) {
  const [run, busy] = useAct()
  const det = useLoad(() => biz.get(`/t50-ppp-contract/concessions/${id}/detail`), [id])
  const con = det.data?.concession
  const adjusts = det.data?.adjusts || []
  const settles = det.data?.settles || []
  const stats = det.data?.stats

  const latestAdj = adjusts[0]

  const confirmTop = async (row, action) => {
    const res = await run(() => biz.post(`/t50-ppp-contract/take-or-pay/${row.id}/confirm`, { action }), action === 'confirm' ? '已确认对账' : '已标记结清')
    if (res) { det.reload(); onChanged() }
  }

  return (
    <Drawer
      width={820}
      title={con ? `特许经营项目全景档案 · ${con.projectCode}` : '特许经营档案加载中…'}
      sub={con ? `${con.projectName} · 实施机构：${con.grantorGov} · 所属厂站：${con.plantName || '--'}` : ''}
      ext={con && (
        <Btn sm kind="pri" icon="file" onClick={() => printPriceAdjustSheet(con, latestAdj)}>
          打印《特许经营水价调整测算申请书》
        </Btn>
      )}
      onClose={onClose}
    >
      {det.loading && !con ? (
        <div className="biz-loading">正在加载特许经营全生命周期数据…</div>
      ) : con ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          {con.remainingYears <= 2 && (
            <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <BizIcon n="alert" s={16} />
              <span><b>期满无偿移交倒计时预警：</b>本项目将于 {con.handbackDate} 到期（剩余 {fmtVal(con.remainingYears, 2)} 年），请确保重置准备金充足率达标并启动移交大修。</span>
            </div>
          )}

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
            <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>剩余特许经营期</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#1d4ed8' }}>{fmtVal(con.remainingYears, 2)} 年</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>到期 {con.handbackDate}</div>
            </div>
            <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>移交重置准备金</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#047857' }}>{fmtVal(con.reserveRatioPct, 1)}%</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>{fmtVal(con.handbackReserveWan, 0)} / {fmtVal(con.targetReserveWan, 0)} 万</div>
            </div>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>现行基本服务费单价</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#0f172a' }}>{fmtVal(con.baseUnitPrice, 4)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>元/m³ · 超额折价 {con.excessDiscountRatio}</div>
            </div>
            <div style={{ background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>累计结算应付总额</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#b45309' }}>{fmtVal(stats?.totalPayableWan, 1)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>万元 · 补差 {fmtVal(stats?.totalShortfallWan, 1)} 万m³</div>
            </div>
          </div>

          <Card icon="info" title="核心特许条款摘要" bodyStyle={{ padding: '10px 14px' }}>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, fontSize: 13 }}>
              <div><span className="biz-muted">模式类型：</span>{tagOf(MODE_META, con.modeType)}</div>
              <div><span className="biz-muted">项目状态：</span>{tagOf(PROJ_STATUS_META, con.projStatus)}</div>
              <div><span className="biz-muted">总投资：</span><b style={NUM_STYLE}>{fmtVal(con.totalInvestWan, 0)} 万元</b></div>
              <div><span className="biz-muted">设计规模：</span><b style={NUM_STYLE}>{fmtVal(con.designCapWanM3D, 2)} 万m³/d</b></div>
              <div><span className="biz-muted">保底水量比例：</span><b style={NUM_STYLE}>{fmtVal(con.guaranteedRatioPct, 1)}%</b></div>
              <div><span className="biz-muted">调价周期/阈值：</span><b style={NUM_STYLE}>{con.adjustCycleYears} 年 / {fmtVal(con.triggerThresholdPct, 1)}%</b></div>
              <div><span className="biz-muted">上次调价日：</span>{con.lastAdjustDate || '--'}</div>
              <div><span className="biz-muted">下轮窗口日：</span>{con.nextAdjustDate || '--'}</div>
              <div><span className="biz-muted">特许年限：</span>{con.concessionYears} 年</div>
            </div>
            <div style={{ marginTop: 10 }}>
              <ReserveBar ratio={con.reserveRatioPct} warn={con.remainingYears <= 2 && con.reserveRatioPct < 90} />
            </div>
            {con.note && <div className="biz-muted" style={{ fontSize: 12, marginTop: 8 }}>备注：{con.note}</div>}
          </Card>

          <Card flush icon="sliders" title="历次水价联动调价批复史" sub={`共 ${adjusts.length} 条调价测算与批复记录`}>
            <Table
              rows={adjusts}
              empty="暂无调价历史"
              columns={[
                { k: 'adjustCode', t: '单号', w: 120 },
                { k: 'compositeIndexPct', t: '综合指数', num: true, w: 92, r: r => <b style={{ ...NUM_STYLE, color: r.triggerMet ? '#dc2626' : '#64748b' }}>{fmtVal(r.compositeIndexPct, 2)}%</b> },
                { k: 'proposedPriceYuan', t: '原→拟定/批复', num: true, w: 150, r: r => <span style={NUM_STYLE}>{fmtVal(r.oldPriceYuan, 3)}→{fmtVal(r.approvedPriceYuan > 0 ? r.approvedPriceYuan : r.proposedPriceYuan, 4)}</span> },
                { k: 'hearingRefNo', t: '听证/批复文号', w: 150, r: r => r.hearingRefNo || '--' },
                { k: 'adjustStage', t: '阶段', w: 96, r: r => tagOf(ADJ_STAGE_META, r.adjustStage) },
                {
                  k: 'op', t: '操作', w: 130,
                  r: r => (
                    <div style={{ display: 'flex', gap: 4 }}>
                      <Btn sm kind="link" onClick={() => printPriceAdjustSheet(con, r)}>打印</Btn>
                      {canApprove && (r.adjustStage === 'submitted' || r.adjustStage === 'hearing') && (
                        <Btn sm kind="pri" onClick={() => onOpenApprove(r, 'approve')}>批复</Btn>
                      )}
                    </div>
                  ),
                },
              ]}
            />
          </Card>

          <Card flush icon="drop" title="保底水量 Take-or-Pay 月度结算明细" sub={`共 ${settles.length} 笔结算记录`}>
            <Table
              rows={settles}
              empty="暂无月度结算记录"
              columns={[
                { k: 'periodMonth', t: '账期', w: 80 },
                { k: 'guaranteedVolWan', t: '保底/实际', num: true, w: 125, r: r => <span style={NUM_STYLE}>{fmtVal(r.guaranteedVolWan)}/{fmtVal(r.actualVolWan)}</span> },
                { k: 'shortfallVolWan', t: '补差/超额', num: true, w: 100, r: r => <span style={{ ...NUM_STYLE, color: r.shortfallVolWan > 0 ? '#dc2626' : '#059669' }}>{r.shortfallVolWan > 0 ? `-${fmtVal(r.shortfallVolWan)}` : `+${fmtVal(r.excessVolWan)}`}</span> },
                { k: 'kpiScore', t: '考核分/系数', w: 105, r: r => <span style={NUM_STYLE}>{fmtVal(r.kpiScore, 1)}×{(safeNum(r.perfFactor) * 100).toFixed(0)}%</span> },
                { k: 'payableFeeWan', t: '应付(万)', num: true, w: 92, r: r => <b style={NUM_STYLE}>{fmtVal(r.payableFeeWan)}</b> },
                { k: 'settleStatus', t: '状态 / 应收编号', w: 132, r: r => (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                    {tagOf(SETTLE_STATUS_META, r.settleStatus)}
                    {r.arLedgerCode && <Tag c="green">{r.arLedgerCode}</Tag>}
                  </div>
                ) },
                {
                  k: 'op', t: '操作', w: 86,
                  r: r => canApprove && r.settleStatus === 'draft'
                    ? <Btn sm kind="soft" loading={busy} onClick={() => confirmTop(r, 'confirm')}>确认</Btn>
                    : canApprove && r.settleStatus === 'confirmed'
                      ? <Btn sm kind="ok" loading={busy} onClick={() => confirmTop(r, 'pay')}>结清</Btn>
                      : <span className="biz-muted">--</span>,
                },
              ]}
            />
          </Card>

          <AttachPanel bizType="ppp_concession" bizId={con.id} plantId={con.plantId} canEdit={canEdit || canApprove} title="佐证附件与影像留档" />
        </div>
      ) : <div className="biz-alert biz-err">{det.error || '未能加载项目档案'}</div>}
    </Drawer>
  )
}

function NewConcessionModal({ plants, onClose, onDone }) {
  const [run, busy] = useAct()
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    projectCode: '',
    projectName: '',
    modeType: 'PPP',
    grantorGov: '',
    totalInvestWan: '32000',
    concessionYears: '25',
    startDate: '2026-01-01',
    handbackDate: '2050-12-31',
    designCapWanM3D: '12',
    guaranteedRatioPct: '82',
    baseUnitPrice: '1.85',
    excessDiscountRatio: '0.45',
    adjustCycleYears: '3',
    triggerThresholdPct: '5.0',
    handbackReserveWan: '0',
    targetReserveWan: '3600',
    note: '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))

  const submit = async () => {
    const res = await run(() => biz.post('/t50-ppp-contract/concessions', {
      ...f,
      plantId: Number(f.plantId),
      totalInvestWan: safeNum(f.totalInvestWan),
      concessionYears: Number(f.concessionYears),
      designCapWanM3D: safeNum(f.designCapWanM3D),
      guaranteedRatioPct: safeNum(f.guaranteedRatioPct),
      baseUnitPrice: safeNum(f.baseUnitPrice),
      excessDiscountRatio: safeNum(f.excessDiscountRatio),
      adjustCycleYears: Number(f.adjustCycleYears),
      triggerThresholdPct: safeNum(f.triggerThresholdPct),
      handbackReserveWan: safeNum(f.handbackReserveWan),
      targetReserveWan: safeNum(f.targetReserveWan),
    }), '新建特许经营项目成功')
    if (res) onDone()
  }

  return (
    <Modal
      width={680}
      title="新建特许经营项目主档（BOT / TOT / PPP / ROT）"
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>保存建档</Btn>
      </>}
    >
      <div className="biz-grid2" style={{ gap: 10 }}>
        <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={set('plantId')} all={false} plants={plants} /></Field>
        <Field label="项目编码（留空自动生成）"><Input value={f.projectCode} onChange={set('projectCode')} placeholder="如 PPP-SZ-2026-07" /></Field>
        <Field label="项目名称" req full><Input value={f.projectName} onChange={set('projectName')} placeholder="请输入特许经营项目全称" /></Field>
        <Field label="模式类型" req><Select value={f.modeType} onChange={set('modeType')} options={MODE_OPTS} /></Field>
        <Field label="政府实施机构" req><Input value={f.grantorGov} onChange={set('grantorGov')} placeholder="如 苏州市水务局" /></Field>
        <Field label="总投资(万元)" req><Input type="number" value={f.totalInvestWan} onChange={set('totalInvestWan')} /></Field>
        <Field label="特许经营年限(年)" req><Input type="number" value={f.concessionYears} onChange={set('concessionYears')} /></Field>
        <Field label="起算日期" req><Input type="date" value={f.startDate} onChange={set('startDate')} /></Field>
        <Field label="期满移交日期" req><Input type="date" value={f.handbackDate} onChange={set('handbackDate')} /></Field>
        <Field label="设计规模(万m³/d)" req><Input type="number" value={f.designCapWanM3D} onChange={set('designCapWanM3D')} /></Field>
        <Field label="保底水量比例(%)" req><Input type="number" value={f.guaranteedRatioPct} onChange={set('guaranteedRatioPct')} /></Field>
        <Field label="核定基本单价(元/m³)" req><Input type="number" step="0.01" value={f.baseUnitPrice} onChange={set('baseUnitPrice')} /></Field>
        <Field label="超保底折价系数" req><Input type="number" step="0.01" value={f.excessDiscountRatio} onChange={set('excessDiscountRatio')} /></Field>
        <Field label="调价周期(年)"><Input type="number" value={f.adjustCycleYears} onChange={set('adjustCycleYears')} /></Field>
        <Field label="触发调价阈值(%)"><Input type="number" step="0.1" value={f.triggerThresholdPct} onChange={set('triggerThresholdPct')} /></Field>
        <Field label="已计提重置准备金(万)"><Input type="number" value={f.handbackReserveWan} onChange={set('handbackReserveWan')} /></Field>
        <Field label="移交目标准备金(万)"><Input type="number" value={f.targetReserveWan} onChange={set('targetReserveWan')} /></Field>
        <Field label="项目备注" full><Area value={f.note} onChange={set('note')} rows={2} placeholder="工艺标准、调价机制与移交约定说明" /></Field>
      </div>
    </Modal>
  )
}

function ApprovePriceAdjustModal({ row, defaultAction, onClose, onDone }) {
  const [run, busy] = useAct()
  const [action, setAction] = useState(defaultAction || 'approve')
  const [approvedPriceYuan, setApprovedPriceYuan] = useState(String(row.approvedPriceYuan > 0 ? row.approvedPriceYuan : row.proposedPriceYuan))
  const [hearingRefNo, setHearingRefNo] = useState(row.hearingRefNo || '')
  const [approverName, setApproverName] = useState('')
  const [effectiveDate, setEffectiveDate] = useState(today())
  const [specialPolicyBasis, setSpecialPolicyBasis] = useState('')
  const [note, setNote] = useState('')

  const submit = async () => {
    const res = await run(() => biz.post(`/t50-ppp-contract/price-adjusts/${row.id}/approve`, {
      action,
      approvedPriceYuan: safeNum(approvedPriceYuan),
      hearingRefNo: hearingRefNo.trim(),
      approverName: approverName.trim(),
      effectiveDate,
      specialPolicyBasis: specialPolicyBasis.trim(),
      note: note.trim(),
    }), '调价审批操作已完成')
    if (res) onDone()
  }

  const actions = [
    { v: 'submit', n: '提交正式报审（草稿→报审）' },
    { v: 'hearing', n: '推进价格听证（报审→听证）' },
    { v: 'approve', n: '批复通过并回写主表新水价' },
    { v: 'reject', n: '驳回调价申请' },
  ]

  return (
    <Modal
      width={560}
      title={`水价调整审批处理 · ${row.adjustCode}`}
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind={action === 'reject' ? 'danger' : 'pri'} loading={busy} onClick={submit}>确认执行</Btn>
      </>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className="biz-alert" style={{ fontSize: 12 }}>
          <b>{row.projectCode} · {row.projectName}</b><br />
          综合指数：{fmtVal(row.compositeIndexPct, 2)}% ｜ 原单价：{fmtVal(row.oldPriceYuan, 4)} 元/m³ ｜ 建议单价：<b>{fmtVal(row.proposedPriceYuan, 4)} 元/m³</b><br />
          原申报人：{row.applicantName || '--'}（铁律：批复/驳回必须异人审批）
        </div>
        <Field label="审批动作" req><Select value={action} onChange={setAction} options={actions} /></Field>
        {action === 'submit' && !row.triggerMet && (
          <Field label="特殊政策调价依据" req><Input value={specialPolicyBasis} onChange={setSpecialPolicyBasis} placeholder="未达阈值必须提供特殊政策依据" /></Field>
        )}
        {(action === 'hearing' || action === 'approve') && (
          <Field label="价格听证 / 政府批复文号" req={action === 'approve'}>
            <Input value={hearingRefNo} onChange={setHearingRefNo} placeholder="如 苏发改价〔2026〕35号" />
          </Field>
        )}
        {action === 'approve' && (
          <div className="biz-grid2" style={{ gap: 10 }}>
            <Field label="最终核定执行单价(元/m³)" req><Input type="number" step="0.0001" value={approvedPriceYuan} onChange={setApprovedPriceYuan} /></Field>
            <Field label="生效日期" req><Input type="date" value={effectiveDate} onChange={setEffectiveDate} /></Field>
          </div>
        )}
        {(action === 'approve' || action === 'reject') && (
          <Field label="审批人姓名（留空取当前登录人）"><Input value={approverName} onChange={setApproverName} placeholder="须与申报人不同" /></Field>
        )}
        <Field label="审查意见 / 备注"><Area value={note} onChange={setNote} rows={2} placeholder="填写听证纪要、核减理由或执行要求" /></Field>
      </div>
    </Modal>
  )
}

function CalcTakeOrPayModal({ plantId, onClose, onDone }) {
  const [run, busy] = useAct()
  const conLoad = useLoad(() => biz.get('/t50-ppp-contract/concessions', { plantId, page: 1, size: 50 }), [plantId])
  const cons = conLoad.data?.list || []
  const [conId, setConId] = useState('')
  const [periodMonth, setPeriodMonth] = useState(prevMonth())
  const [actualVolWan, setActualVolWan] = useState('420')
  const [kpiScore, setKpiScore] = useState('91.5')
  const [note, setNote] = useState('')
  const [preview, setPreview] = useState(null)

  const targetId = Number(conId) > 0 ? Number(conId) : (cons[0]?.id ?? 0)

  const doPreview = async () => {
    if (!targetId) { toast.err('请选择项目'); return }
    const res = await run(() => biz.post('/t50-ppp-contract/take-or-pay/calculate', {
      concessionId: targetId,
      periodMonth,
      actualVolWan: safeNum(actualVolWan),
      kpiScore: safeNum(kpiScore),
      dryRun: true,
    }))
    if (res?.settle) setPreview(res.settle)
  }

  const submit = async () => {
    if (!targetId) { toast.err('请选择项目'); return }
    const res = await run(() => biz.post('/t50-ppp-contract/take-or-pay/calculate', {
      concessionId: targetId,
      periodMonth,
      actualVolWan: safeNum(actualVolWan),
      kpiScore: safeNum(kpiScore),
      dryRun: false,
      note: note.trim(),
    }), '保底水量结算单已精算入账')
    if (res) onDone()
  }

  return (
    <Modal
      width={600}
      title="月度保底水量 Take-or-Pay 与按效付费精算"
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn icon="sliders" loading={busy} onClick={doPreview}>试算预览</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>保存结算草稿</Btn>
      </>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <Field label="特许经营项目" req>
          <Select
            value={String(targetId || '')}
            onChange={v => { setConId(v); setPreview(null) }}
            options={cons.map(c => ({ v: String(c.id), n: `${c.projectCode} · ${c.projectName}（保底 ${c.guaranteedRatioPct}% · 单价 ${fmtVal(c.baseUnitPrice, 3)}）` }))}
          />
        </Field>
        <div className="biz-grid2" style={{ gap: 10 }}>
          <Field label="结算月份" req><Input type="month" value={periodMonth} onChange={v => { setPeriodMonth(v); setPreview(null) }} /></Field>
          <Field label="实际计量水量(万m³)" req><Input type="number" step="0.1" value={actualVolWan} onChange={v => { setActualVolWan(v); setPreview(null) }} /></Field>
          <Field label="政府绩效考核得分(0-100)" req><Input type="number" step="0.1" value={kpiScore} onChange={v => { setKpiScore(v); setPreview(null) }} /></Field>
          <Field label="考核备注"><Input value={note} onChange={setNote} placeholder="可选填化验与考核说明" /></Field>
        </div>
        {preview && (
          <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: 12, fontSize: 13 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
              <span>月度保底水量（{preview.daysInMonth} 天）</span>
              <b style={NUM_STYLE}>{fmtVal(preview.guaranteedVolWan)} 万m³</b>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
              <span>补差水量 / 超额水量</span>
              <b style={NUM_STYLE}>{fmtVal(preview.shortfallVolWan)} / {fmtVal(preview.excessVolWan)} 万m³</b>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
              <span>保底费 / 超额阶梯费（{fmtVal(preview.excessPriceYuan, 4)} 元/m³）</span>
              <b style={NUM_STYLE}>{fmtVal(preview.guaranteedFeeWan)} / {fmtVal(preview.excessFeeWan)} 万元</b>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
              <span>绩效考核档位（{preview.perfTierLabel}）</span>
              <b style={NUM_STYLE}>× {(safeNum(preview.perfFactor) * 100).toFixed(0)}%</b>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', paddingTop: 6, borderTop: '1px dashed #93c5fd' }}>
              <b>最终政府应付服务费</b>
              <b style={{ ...NUM_STYLE, fontSize: 17, color: '#1d4ed8' }}>{fmtVal(preview.payableFeeWan)} 万元</b>
            </div>
          </div>
        )}
      </div>
    </Modal>
  )
}
