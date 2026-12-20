// T50-04：集团全生命周期合同法务与防超付付款里程碑矩阵
// 覆盖：收入/支出合同主档与变更超 10% 法务总师双审预警 / 付款收款里程碑节点与防超付硬控制事务控制台
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, toast,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, AttachPanel, fmtN, today,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const DIRECTION_OPTS = [
  { v: 'income', n: '收入合同' },
  { v: 'expense', n: '支出合同' },
]

const DIRECTION_META = {
  income: ['green', '收入'],
  expense: ['blue', '支出'],
}

const CATEGORY_OPTS = [
  { v: 'concession', n: '特许经营' },
  { v: 'engineering', n: '工程建设' },
  { v: 'chemical', n: '药剂采购' },
  { v: 'sludge', n: '污泥处置' },
  { v: 'om_outsource', n: '委托运维' },
  { v: 'reclaimed', n: '再生水' },
]

const CATEGORY_META = {
  concession: ['blue', '特许经营'],
  engineering: ['orange', '工程建设'],
  chemical: ['aqua', '药剂采购'],
  sludge: ['purple', '污泥处置'],
  om_outsource: ['gray', '委托运维'],
  reclaimed: ['green', '再生水'],
}

const CONTRACT_STATUS_OPTS = [
  { v: 'draft', n: '拟稿中' },
  { v: 'legal_review', n: '法务审查' },
  { v: 'executing', n: '履约执行中' },
  { v: 'completed', n: '已结清归档' },
  { v: 'terminated', n: '已终止' },
]

const CONTRACT_STATUS_META = {
  draft: ['gray', '拟稿中'],
  legal_review: ['purple', '法务审查'],
  executing: ['blue', '履约执行中'],
  completed: ['green', '已结清归档'],
  terminated: ['red', '已终止'],
}

const NODE_STATUS_OPTS = [
  { v: 'pending', n: '待请款' },
  { v: 'submitted', n: '已交票待审' },
  { v: 'paid', n: '已核销付款' },
  { v: 'rejected', n: '已驳回补正' },
]

const NODE_STATUS_META = {
  pending: ['gray', '待请款'],
  submitted: ['orange', '已交票待审'],
  paid: ['green', '已核销付款'],
  rejected: ['red', '已驳回补正'],
}

function safeNum(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function fmtVal(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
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

function ExecMeter({ pct, warn }) {
  const clamped = Math.max(0, Math.min(100, safeNum(pct)))
  const color = warn ? '#ef4444' : clamped >= 99.9 ? '#10b981' : clamped >= 60 ? '#1677ff' : '#0ea5e9'
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 118 }}>
      <div style={{ flex: 1, height: 8, background: '#e2e8f0', borderRadius: 4, overflow: 'hidden' }}>
        <div style={{ width: `${clamped}%`, height: '100%', background: color, borderRadius: 4, transition: 'width .25s ease' }} />
      </div>
      <span style={{ ...NUM_STYLE, fontSize: 12, fontWeight: 600, color, width: 46, textAlign: 'right' }}>
        {fmtVal(pct, 1)}%
      </span>
    </div>
  )
}

function printContractAuditSheet(ct, milestones, summary) {
  if (!ct) return
  const w = window.open('', '_blank', 'width=940,height=780')
  if (!w) {
    toast.err('浏览器拦截了打印窗口，请允许弹窗后重试')
    return
  }
  const dirText = ct.direction === 'income' ? '收入合同' : '支出合同'
  const catText = (CATEGORY_META[ct.category] || [null, ct.category])[1]
  const stText = (CONTRACT_STATUS_META[ct.contractStatus] || [null, ct.contractStatus])[1]
  const msRows = (milestones || []).map(m => {
    const msSt = (NODE_STATUS_META[m.nodeStatus] || [null, m.nodeStatus])[1]
    return `<tr>
      <td class="num">${escHtml(m.seqNo)}</td>
      <td>${escHtml(m.nodeName)}</td>
      <td class="num">${escHtml(fmtVal(m.ratioPct, 1))}%</td>
      <td class="num">${escHtml(fmtVal(m.planAmtWan))}</td>
      <td class="num">${escHtml(m.actualAmtWan > 0 ? fmtVal(m.actualAmtWan) : '--')}</td>
      <td>${escHtml(m.invoiceNo || '--')}</td>
      <td>${escHtml(m.paymentVoucher || '--')}</td>
      <td>${escHtml(m.applicantName || '--')} / ${escHtml(m.approverName || '--')}</td>
      <td>${escHtml(msSt)}</td>
    </tr>`
  }).join('')

  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
  <title>合同履约与防超付核验审批单 - ${escHtml(ct.contractNo)}</title>
  <style>
    body{font-family:"PingFang SC","Microsoft YaHei",sans-serif;color:#0f172a;padding:28px 34px;line-height:1.55}
    h1{font-size:21px;text-align:center;margin:0 0 6px;letter-spacing:1px}
    .sub{text-align:center;color:#475569;font-size:13px;margin-bottom:18px}
    h2{font-size:14px;color:#0f172a;border-left:3px solid #1677ff;padding-left:8px;margin:16px 0 8px}
    table{width:100%;border-collapse:collapse;font-size:12px;margin-bottom:12px}
    th,td{border:1px solid #cbd5e1;padding:7px 9px;text-align:left}
    th{background:#f1f5f9;color:#334155;font-weight:600}
    .num{text-align:right;font-variant-numeric:tabular-nums}
    .grid4{display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin:10px 0 14px}
    .kpi{border:1px solid #cbd5e1;border-radius:6px;padding:10px;background:#f8fafc}
    .kpi small{color:#64748b;display:block;font-size:11px}
    .kpi b{font-size:17px;font-variant-numeric:tabular-nums}
    .alert{background:#fef2f2;border:1px solid #fecaca;color:#991b1b;padding:9px 12px;border-radius:6px;margin-bottom:12px;font-size:12px}
    .okbox{background:#ecfdf5;border:1px solid #a7f3d0;color:#065f46;padding:9px 12px;border-radius:6px;margin-top:8px;font-size:12px}
    .signs{display:flex;justify-content:space-between;margin-top:38px;font-size:13px}
    @media print{.noprint{display:none}}
  </style></head><body>
  <h1>合同履约与防超付核验审批单</h1>
  <div class="sub">合同编号：${escHtml(ct.contractNo)}　｜　方向/品类：${escHtml(dirText)} · ${escHtml(catText)}　｜　状态：${escHtml(stText)}　｜　打印日期：${escHtml(today())}</div>
  ${ct.changeWarn ? `<div class="alert"><b>⚠ 变更超 10% 双审预警：</b>本合同累计变更签证 ${escHtml(fmtVal(ct.changeAmtWan))} 万元（占原始签约额 <b>${escHtml(fmtVal(ct.changeRatioPct))}%</b>），已超过 10% 法务红线，必须留存法务总监与总工程师双审意见。</div>` : ''}
  <h2>一、合同主档与四格资金平衡核验</h2>
  <table>
    <tr><th style="width:17%">合同名称</th><td colspan="3">${escHtml(ct.contractName)}</td></tr>
    <tr><th>合同相对方</th><td style="width:33%">${escHtml(ct.counterpartyName)}</td><th style="width:17%">所属厂站</th><td>${escHtml(ct.plantName || '--')}</td></tr>
    <tr><th>签订日期</th><td>${escHtml(ct.signDate)}</td><th>到期日期</th><td>${escHtml(ct.expireDate)}</td></tr>
    <tr><th>原始签约额</th><td class="num">${escHtml(fmtVal(ct.originalAmtWan))} 万元</td><th>累计变更签证</th><td class="num">${escHtml(fmtVal(ct.changeAmtWan))} 万元（${escHtml(fmtVal(ct.changeRatioPct))}%）</td></tr>
    <tr><th>法务审查人</th><td>${escHtml(ct.legalReviewer || '--')}</td><th>质保金比例</th><td class="num">${escHtml(fmtVal(ct.retentionRatePct))}%</td></tr>
  </table>
  <div class="grid4">
    <div class="kpi"><small>现行合同总额 (万元)</small><b>${escHtml(fmtVal(ct.currentAmtWan))}</b></div>
    <div class="kpi"><small>累计已付/已收 (万元)</small><b>${escHtml(fmtVal(ct.paidOrRecWan))}</b></div>
    <div class="kpi"><small>尚余未付/未收 (万元)</small><b>${escHtml(fmtVal(ct.unpaidWan))}</b></div>
    <div class="kpi"><small>质保金留存额 (万元)</small><b>${escHtml(fmtVal(ct.retentionWan))}</b></div>
  </div>
  <h2>二、付款 / 收款里程碑节点防超付明细表</h2>
  <table>
    <thead><tr><th class="num">#</th><th>节点名称</th><th class="num">比例</th><th class="num">计划(万)</th><th class="num">实付(万)</th><th>发票号</th><th>银行回单</th><th>申报 / 审批</th><th>状态</th></tr></thead>
    <tbody>${msRows || '<tr><td colspan="9" style="text-align:center;color:#64748b">暂无里程碑节点</td></tr>'}</tbody>
  </table>
  <div class="okbox">
    <b>防超付硬控制校验结论：</b>合同现行总额 ${escHtml(fmtVal(ct.currentAmtWan))} 万元，累计已核销 ${escHtml(fmtVal(ct.paidOrRecWan))} 万元（执行率 ${escHtml(fmtVal(ct.execPct))}%），
    可支配剩余付款额度 ${escHtml(fmtVal(summary?.remainingCapWan ?? ct.unpaidWan))} 万元。
    ${safeNum(ct.paidOrRecWan) <= safeNum(ct.currentAmtWan) + 0.0001 ? '✅ 满足“累计实付 ≤ 现行合同总额”铁律，无超付风险。' : '⚠ 检测到金额异常，请立即核查。'}
  </div>
  <h2>三、变更签证及风控留痕摘要</h2>
  <table><tr><td>${escHtml(ct.riskNote || '无特殊风控备注')}</td></tr></table>
  <div class="signs"><span>经办部门负责人：______________</span><span>法务审查签字：______________</span><span>财务总监核准：______________</span><span>分管领导签批：______________</span></div>
  <div class="noprint" style="text-align:center;margin-top:22px"><button onclick="window.print()" style="padding:8px 22px;font-size:14px;cursor:pointer">立即打印审批单</button></div>
  </body></html>`
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function ContractLegalOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('finance.edit') || can('finance.approve') || can('project.edit')
  const canApprove = can('finance.approve')
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'milestones' ? 'milestones' : 'contracts'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const focusedRef = useRef('')

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [refreshTick, setRefreshTick] = useState(0)
  const ov = useLoad(() => biz.get('/t50-ppp-contract/overview', { plantId }), [plantId, refreshTick])
  const d = ov.data
  const cs = d?.contracts

  const [detailId, setDetailId] = useState(null)

  useEffect(() => {
    if (focusId > 0 && tab === 'contracts' && focusedRef.current !== `contracts:${focusId}`) {
      focusedRef.current = `contracts:${focusId}`
      setDetailId(focusId)
    }
  }, [tab, focusId])
  const [showNewContract, setShowNewContract] = useState(false)
  const [changeTarget, setChangeTarget] = useState(null)
  const [msAddTarget, setMsAddTarget] = useState(null)
  const [payTarget, setPayTarget] = useState(null)
  const [payAction, setPayAction] = useState('pay')

  const reloadAll = () => {
    setRefreshTick(t => t + 1)
  }

  const catChartOpt = useMemo(() => {
    const items = d?.charts?.contractByCategory || []
    if (!items.length) return null
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          const idx = params?.[0]?.dataIndex ?? 0
          const it = items[idx]
          if (!it) return ''
          return `<b>${it.label}</b><br/>收入合同：${fmtVal(it.incomeAmtWan)} 万（执行率 ${fmtVal(it.incomeExecPct, 1)}%）<br/>支出合同：${fmtVal(it.expenseAmtWan)} 万（执行率 ${fmtVal(it.expensePct, 1)}%）`
        },
      },
      legend: { top: 0, left: 'center' },
      grid: { left: 58, right: 48, top: 46, bottom: 32 },
      xAxis: { type: 'category', data: items.map(x => x.label) },
      yAxis: [
        { type: 'value', name: '万元' },
        { type: 'value', name: '%', max: 110 },
      ],
      series: [
        { name: '收入合同(万)', type: 'bar', barMaxWidth: 20, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.incomeAmtWan) },
        { name: '支出合同(万)', type: 'bar', barMaxWidth: 20, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.expenseAmtWan) },
        { name: '支出执行率(%)', type: 'line', yAxisIndex: 1, symbolSize: 7, itemStyle: { color: '#f59e0b' }, lineStyle: { width: 2 }, data: items.map(x => x.expensePct) },
      ],
    }
  }, [d])

  const msChartOpt = useMemo(() => {
    const items = (d?.charts?.milestoneByContract || []).slice(0, 10)
    if (!items.length) return null
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          const idx = params?.[0]?.dataIndex ?? 0
          const it = items[idx]
          if (!it) return ''
          return `<b>${it.contractNo}</b><br/>${it.contractName}<br/>现行总额：${fmtVal(it.currentAmt)} 万<br/>计划里程碑：${fmtVal(it.planAmtWan)} 万<br/>已核销实付：${fmtVal(it.actualAmtWan)} 万`
        },
      },
      legend: { top: 0, left: 'center' },
      grid: { left: 58, right: 24, top: 46, bottom: 48 },
      xAxis: { type: 'category', data: items.map(x => x.contractNo), axisLabel: { fontSize: 10, rotate: 18 } },
      yAxis: { type: 'value', name: '万元' },
      series: [
        { name: '计划里程碑(万)', type: 'bar', barMaxWidth: 18, itemStyle: { color: '#94a3b8', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.planAmtWan) },
        { name: '已核销实付(万)', type: 'bar', barMaxWidth: 18, itemStyle: { color: '#0ea5e9', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.actualAmtWan) },
      ],
    }
  }, [d])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <FilterBar
        right={<>
          <Btn icon="refresh" onClick={reloadAll}>刷新数据</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={() => setShowNewContract(true)}>新建法务合同</Btn>}
        </>}
      >
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
        <Tag c="blue" icon="lock">防超付事务硬控制已启用（超 0.01 万拦 400）</Tag>
        {cs?.changeWarnCount > 0 && <Tag c="red" icon="alert">变更超 10% 双审预警 {cs.changeWarnCount} 份</Tag>}
        {cs?.expiringSoonCount > 0 && <Tag c="orange" icon="clock">90天内临期 {cs.expiringSoonCount} 份</Tag>}
      </FilterBar>

      <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
        <Stat k="收入合同现行总额" v={fmtVal(cs?.incomeTotalWan, 0)} unit="万元" icon="trendUp" tone="green" sub={`已收 ${fmtVal(cs?.incomeRecWan, 0)} 万`} />
        <Stat k="支出合同现行总额" v={fmtVal(cs?.expenseTotalWan, 0)} unit="万元" icon="money" tone="blue" sub={`已付 ${fmtVal(cs?.expensePaidWan, 0)} 万`} />
        <Stat k="变更超 10% 预警" v={cs?.changeWarnCount ?? '--'} unit="份" icon="alert" tone={safeNum(cs?.changeWarnCount) > 0 ? 'red' : 'green'} sub="强制法务+总师双审" />
        <Stat k="90天内临期合同" v={cs?.expiringSoonCount ?? '--'} unit="份" icon="clock" tone={safeNum(cs?.expiringSoonCount) > 0 ? 'orange' : 'green'} sub="需提前启动续签招标" />
        <Stat k="待付 / 待审里程碑" v={(cs?.pendingMilestoneCount ?? 0) + (cs?.submittedMilestoneCount ?? 0)} unit="个" icon="clipboard" tone="purple" sub={`涉及 ${fmtVal(cs?.pendingMilestoneAmtWan, 0)} 万元`} />
        <Stat k="累计质保金留存" v={fmtVal(cs?.retentionTotalWan, 1)} unit="万元" icon="shield" tone="aqua" sub={`已核销节点 ${cs?.paidMilestoneCount ?? 0} 个`} />
      </div>

      <div className="biz-grid2" style={{ gap: 14 }}>
        <Card icon="chart" title="收入 vs 支出合同分类汇总与执行率" sub="覆盖特许经营/工程/药剂/污泥/运维/再生水六大品类">
          <BizChart option={catChartOpt} height={260} />
        </Card>
        <Card icon="shield" title="各合同里程碑计划应付 vs 实付进度" sub="严格校验累计实付不超过现行合同总额">
          <BizChart option={msChartOpt} height={260} />
        </Card>
      </div>

      <Tabs
        value={tab}
        onChange={t => setQs({ tab: t })}
        items={[
          { k: 'contracts', n: '全集团收入/支出合同主档与变更预警', icon: 'book', c: cs?.contractCount },
          { k: 'milestones', n: '付款收款里程碑节点与防超付控制台', icon: 'lock', c: cs?.submittedMilestoneCount },
        ]}
      />

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'contracts' ? (
        <ContractsTab
          plantId={plantId}
          canEdit={canEdit}
          focusId={focusId}
          refreshTick={refreshTick}
          onOpenDetail={id => setDetailId(id)}
          onOpenChange={ct => setChangeTarget(ct)}
        />
      ) : (
        <MilestonesConsoleTab
          plantId={plantId}
          canEdit={canEdit}
          canApprove={canApprove}
          focusId={focusId}
          focusedRef={focusedRef}
          refreshTick={refreshTick}
          onOpenDetail={id => setDetailId(id)}
          onOpenPay={(ms, act) => { setPayTarget(ms); setPayAction(act) }}
        />
      )}

      {detailId != null && (
        <ContractDetailDrawer
          id={detailId}
          canEdit={canEdit}
          canApprove={canApprove}
          refreshTick={refreshTick}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
          onOpenChange={ct => setChangeTarget(ct)}
          onOpenAddMs={ct => setMsAddTarget(ct)}
          onOpenPay={(ms, act) => { setPayTarget(ms); setPayAction(act) }}
        />
      )}

      {showNewContract && (
        <NewContractModal
          plants={plants}
          onClose={() => setShowNewContract(false)}
          onDone={() => { setShowNewContract(false); reloadAll() }}
        />
      )}

      {changeTarget && (
        <ChangeContractModal
          contract={changeTarget}
          onClose={() => setChangeTarget(null)}
          onDone={() => { setChangeTarget(null); reloadAll() }}
        />
      )}

      {msAddTarget && (
        <NewMilestoneModal
          contract={msAddTarget}
          onClose={() => setMsAddTarget(null)}
          onDone={() => { setMsAddTarget(null); reloadAll() }}
        />
      )}

      {payTarget && (
        <MilestonePayModal
          milestone={payTarget}
          defaultAction={payAction}
          canApprove={canApprove}
          onClose={() => setPayTarget(null)}
          onDone={() => { setPayTarget(null); reloadAll() }}
        />
      )}
    </div>
  )
}

function ContractsTab({ plantId, canEdit, focusId, refreshTick, onOpenDetail, onOpenChange }) {
  const [direction, setDirection] = useState('')
  const [category, setCategory] = useState('')
  const [contractStatus, setContractStatus] = useState('')
  const [changeWarnOnly, setChangeWarnOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)

  const st = useLoad(
    () => biz.get('/t50-ppp-contract/contracts', {
      plantId, direction, category, contractStatus,
      changeWarnOnly: changeWarnOnly ? '1' : '',
      q: kw, page, size: PAGE_SIZE,
    }),
    [plantId, direction, category, contractStatus, changeWarnOnly, kw, page, refreshTick],
  )
  const rows = st.data?.list || []

  const doExport = () => {
    if (!rows.length) { toast.err('暂无可导出的合同数据'); return }
    exportCsv(
      `集团合同法务台账_${today()}.csv`,
      ['合同编号', '合同名称', '方向', '品类', '相对方', '原始额(万)', '变更额(万)', '现行总额(万)', '变更占比(%)', '已付/已收(万)', '执行率(%)', '质保金(万)', '到期日', '法务审查人', '状态'],
      rows.map(r => [
        r.contractNo, r.contractName, r.direction === 'income' ? '收入' : '支出',
        (CATEGORY_META[r.category] || [null, r.category])[1], r.counterpartyName,
        r.originalAmtWan, r.changeAmtWan, r.currentAmtWan, r.changeRatioPct,
        r.paidOrRecWan, r.execPct, r.retentionWan, r.expireDate, r.legalReviewer,
        (CONTRACT_STATUS_META[r.contractStatus] || [null, r.contractStatus])[1],
      ]),
    )
  }

  const columns = [
    {
      k: 'contractNo', t: '合同编号 / 名称 / 相对方', w: 260,
      r: r => (
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
            <b style={NUM_STYLE}>{r.contractNo}</b>
            {tagOf(DIRECTION_META, r.direction)}
            {tagOf(CATEGORY_META, r.category)}
          </div>
          <div style={{ fontSize: 12, color: '#0f172a', marginTop: 2 }}>{r.contractName}</div>
          <div className="biz-muted" style={{ fontSize: 11 }}>{r.counterpartyName} · {r.plantName || '--'}</div>
        </div>
      ),
    },
    {
      k: 'currentAmtWan', t: '现行总额 / 变更占比', num: true, w: 165,
      r: r => (
        <div style={NUM_STYLE}>
          <b>{fmtVal(r.currentAmtWan)}</b> <small className="biz-muted">万</small>
          <div style={{ marginTop: 2 }}>
            {r.changeWarn
              ? <Tag c="red" icon="alert">变更 {fmtVal(r.changeRatioPct, 1)}% 双审</Tag>
              : <span className="biz-muted" style={{ fontSize: 11 }}>原 {fmtVal(r.originalAmtWan, 0)} · 变 {fmtVal(r.changeRatioPct, 1)}%</span>}
          </div>
        </div>
      ),
    },
    {
      k: 'execPct', t: '已付/收进度', w: 155,
      r: r => (
        <div>
          <ExecMeter pct={r.execPct} warn={safeNum(r.paidOrRecWan) > safeNum(r.currentAmtWan) + 0.001} />
          <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>已 {fmtVal(r.paidOrRecWan, 0)} / 尚余 {fmtVal(r.unpaidWan, 0)} 万</div>
        </div>
      ),
    },
    {
      k: 'retentionWan', t: '质保金(万)', num: true, w: 100,
      r: r => <div style={NUM_STYLE}><span>{fmtVal(r.retentionWan)}</span><div className="biz-muted" style={{ fontSize: 11 }}>{fmtVal(r.retentionRatePct, 0)}%</div></div>,
    },
    {
      k: 'expireDate', t: '到期日 / 审查', w: 130,
      r: r => (
        <div>
          <div style={{ ...NUM_STYLE, color: r.expiringSoon ? '#d97706' : '#0f172a', fontWeight: r.expiringSoon ? 700 : 400 }}>{r.expireDate}</div>
          <div className="biz-muted" style={{ fontSize: 11 }}>{r.expiringSoon ? `剩 ${r.daysToExpire} 天临期` : (r.legalReviewer || '--')}</div>
        </div>
      ),
    },
    {
      k: 'contractStatus', t: '状态 / 节点', w: 112,
      r: r => (
        <div>
          {tagOf(CONTRACT_STATUS_META, r.contractStatus)}
          <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{r.milestoneCount} 个里程碑</div>
        </div>
      ),
    },
    {
      k: 'op', t: '操作', w: 152, fixed: 'right',
      r: r => (
        <div style={{ display: 'flex', gap: 4 }}>
          <Btn sm kind="link" icon="eye" onClick={e => { e.stopPropagation(); onOpenDetail(r.id) }}>全景档案</Btn>
          {canEdit && r.contractStatus !== 'terminated' && (
            <Btn sm kind="soft" onClick={e => { e.stopPropagation(); onOpenChange(r) }}>变更</Btn>
          )}
        </div>
      ),
    },
  ]

  return (
    <Card
      flush
      icon="book"
      title="全集团收入 / 支出合同主档"
      sub="变更签证累计占比 > 10% 自动置顶并触发法务与总师双审警示"
      ext={<Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>}
    >
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar>
          <Select value={direction} onChange={v => { setDirection(v); setPage(1) }} options={DIRECTION_OPTS} all="全部方向" style={{ minWidth: 112 }} />
          <Select value={category} onChange={v => { setCategory(v); setPage(1) }} options={CATEGORY_OPTS} all="全部品类" style={{ minWidth: 120 }} />
          <Select value={contractStatus} onChange={v => { setContractStatus(v); setPage(1) }} options={CONTRACT_STATUS_OPTS} all="全部状态" style={{ minWidth: 128 }} />
          <Btn sm kind={changeWarnOnly ? 'danger' : 'soft'} icon="alert" onClick={() => { setChangeWarnOnly(x => !x); setPage(1) }}>
            {changeWarnOnly ? '仅看变更>10%（已开）' : '筛选变更>10%'}
          </Btn>
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="合同编号/名称/相对方" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={rows} selected={focusId > 0 ? focusId : null} loading={st.loading} onRow={r => onOpenDetail(r.id)} empty="暂无符合条件的合同记录" />
      <div style={{ padding: '0 14px 12px' }}>
        <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>
  )
}

function MilestonesConsoleTab({ plantId, canEdit, canApprove, focusId, focusedRef, refreshTick, onOpenDetail, onOpenPay }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [selectedCtId, setSelectedCtId] = useState('')

  const ctLoad = useLoad(() => biz.get('/t50-ppp-contract/contracts', { plantId, page: 1, size: 50 }), [plantId, refreshTick])
  const contracts = ctLoad.data?.list || []
  const targetId = Number(selectedCtId) > 0 ? Number(selectedCtId) : (contracts[0]?.id ?? 0)

  const detLoad = useLoad(
    () => targetId ? biz.get(`/t50-ppp-contract/contracts/${targetId}/detail`) : Promise.resolve(null),
    [targetId, refreshTick],
  )
  const activeCt = detLoad.data?.contract
  const summary = detLoad.data?.summary
  const allMs = detLoad.data?.milestones || []
  const shownMs = statusFilter ? allMs.filter(x => x.nodeStatus === statusFilter) : allMs

  useEffect(() => {
    if (focusId > 0 && allMs.length > 0 && focusedRef.current !== `milestones:${focusId}`) {
      const hit = allMs.find(r => Number(r.id) === focusId)
      if (hit && hit.contractId) {
        focusedRef.current = `milestones:${focusId}`
        onOpenDetail(hit.contractId)
      }
    }
  }, [focusId, allMs, focusedRef, onOpenDetail])

  return (
    <Card
      flush
      icon="lock"
      title="付款 / 收款里程碑防超付控制台"
      sub="切换任意合同即可检视其全部里程碑、剩余防超付额度并直接提交发票或核准付款"
      ext={activeCt && <Btn sm kind="pri" icon="eye" onClick={() => onOpenDetail(activeCt.id)}>打开全景抽屉</Btn>}
    >
      <div style={{ padding: '12px 14px 10px' }}>
        <FilterBar>
          <Select
            value={String(targetId || '')}
            onChange={setSelectedCtId}
            style={{ minWidth: 320 }}
            options={contracts.map(c => ({
              v: String(c.id),
              n: `${c.contractNo} · ${c.contractName}（已 ${fmtVal(c.execPct, 0)}%）`,
            }))}
          />
          <Select value={statusFilter} onChange={setStatusFilter} options={NODE_STATUS_OPTS} all="全部节点状态" style={{ minWidth: 140 }} />
        </FilterBar>

        {activeCt && (
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginTop: 10 }}>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: '8px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>现行合同总额</div>
              <b style={{ ...NUM_STYLE, fontSize: 17 }}>{fmtVal(activeCt.currentAmtWan)} 万元</b>
            </div>
            <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 8, padding: '8px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>累计已核销金额</div>
              <b style={{ ...NUM_STYLE, fontSize: 17, color: '#047857' }}>{fmtVal(activeCt.paidOrRecWan)} 万元</b>
            </div>
            <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: '8px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>防超付可用余额</div>
              <b style={{ ...NUM_STYLE, fontSize: 17, color: '#1d4ed8' }}>{fmtVal(summary?.remainingCapWan ?? activeCt.unpaidWan)} 万元</b>
            </div>
            <div style={{ background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 8, padding: '8px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>计划节点总额 / 质保金</div>
              <b style={{ ...NUM_STYLE, fontSize: 14, color: summary?.planOverrunWarn ? '#dc2626' : '#b45309' }}>
                {fmtVal(summary?.totalPlanWan)} / {fmtVal(activeCt.retentionWan)} 万
              </b>
            </div>
          </div>
        )}
      </div>

      <Table
        rows={shownMs}
        selected={focusId > 0 ? focusId : null}
        loading={detLoad.loading}
        empty="该合同暂无里程碑节点"
        columns={[
          { k: 'seqNo', t: '序号', num: true, w: 60 },
          { k: 'nodeName', t: '节点名称', w: 230, r: r => <div><b>{r.nodeName}</b><div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{r.milestoneCode}</div></div> },
          { k: 'ratioPct', t: '比例/计划(万)', num: true, w: 130, r: r => <div style={NUM_STYLE}><b>{fmtVal(r.planAmtWan)}</b><div className="biz-muted" style={{ fontSize: 11 }}>{fmtVal(r.ratioPct, 1)}%</div></div> },
          { k: 'actualAmtWan', t: '实付(万)', num: true, w: 100, r: r => <b style={{ ...NUM_STYLE, color: r.nodeStatus === 'paid' ? '#047857' : '#64748b' }}>{r.actualAmtWan > 0 ? fmtVal(r.actualAmtWan) : '--'}</b> },
          { k: 'invoiceNo', t: '发票号 / 银行回单', w: 165, r: r => <div><div style={{ fontSize: 12, ...NUM_STYLE }}>{r.invoiceNo || '--'}</div><div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{r.paymentVoucher || '--'}</div></div> },
          { k: 'dueDate', t: '计划/实付日', w: 110, r: r => <div style={NUM_STYLE}>{r.dueDate}<div className="biz-muted" style={{ fontSize: 11 }}>{r.paidDate || '--'}</div></div> },
          { k: 'nodeStatus', t: '状态 / 预算扣减', w: 155, r: r => (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
              {tagOf(NODE_STATUS_META, r.nodeStatus)}
              {r.nodeStatus === 'paid' && (r.budgetCode || r.budgetTxnCode) && (
                <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                  {r.budgetCode && <Tag c="blue">{r.budgetCode}</Tag>}
                  {r.budgetTxnCode && <Tag c="purple">{r.budgetTxnCode}</Tag>}
                </div>
              )}
            </div>
          ) },
          {
            k: 'op', t: '防超付操作', w: 195, fixed: 'right',
            r: r => (
              <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                {canEdit && (r.nodeStatus === 'pending' || r.nodeStatus === 'rejected') && (
                  <Btn sm kind="soft" onClick={() => onOpenPay(r, 'submit')}>交票请款</Btn>
                )}
                {canApprove && r.nodeStatus !== 'paid' && (
                  <Btn sm kind="pri" onClick={() => onOpenPay(r, 'pay')}>核准付款</Btn>
                )}
                {canApprove && r.nodeStatus === 'submitted' && (
                  <Btn sm kind="danger" onClick={() => onOpenPay(r, 'reject')}>驳回</Btn>
                )}
              </div>
            ),
          },
        ]}
      />
    </Card>
  )
}

function ContractDetailDrawer({ id, canEdit, canApprove, refreshTick, onClose, onChanged, onOpenChange, onOpenAddMs, onOpenPay }) {
  const det = useLoad(() => biz.get(`/t50-ppp-contract/contracts/${id}/detail`), [id, refreshTick])
  const ct = det.data?.contract
  const milestones = det.data?.milestones || []
  const summary = det.data?.summary

  return (
    <Drawer
      width={840}
      title={ct ? `合同法务全景档案 · ${ct.contractNo}` : '合同档案加载中…'}
      sub={ct ? `${ct.contractName} · 相对方：${ct.counterpartyName} · 所属厂站：${ct.plantName || '--'}` : ''}
      ext={ct && (
        <Btn sm kind="pri" icon="file" onClick={() => printContractAuditSheet(ct, milestones, summary)}>
          打印《合同履约与防超付核验审批单》
        </Btn>
      )}
      onClose={onClose}
    >
      {det.loading && !ct ? (
        <div className="biz-loading">正在加载合同主档与防超付里程碑矩阵…</div>
      ) : ct ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          {ct.changeWarn && (
            <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <BizIcon n="alert" s={18} />
              <div>
                <b>变更超 10% 法务与总师双审红色预警！</b>
                累计变更签证 {fmtVal(ct.changeAmtWan)} 万元，占原始签约额 <b>{fmtVal(ct.changeRatioPct, 2)}%</b>。后续追加变更必须同步提交法务意见与总师意见。
              </div>
            </div>
          )}

          {ct.expiringSoon && (
            <div className="biz-alert biz-warn" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <BizIcon n="clock" s={16} />
              <span><b>合同临期提醒：</b>将于 {ct.expireDate} 到期（剩余 {ct.daysToExpire} 天），请提前启动续签或招标程序。</span>
            </div>
          )}

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
            <div style={{ background: '#f8fafc', border: '1px solid #cbd5e1', borderRadius: 8, padding: 12 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>现行合同总额</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#0f172a' }}>{fmtVal(ct.currentAmtWan)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>万元（原 {fmtVal(ct.originalAmtWan, 0)} + 变 {fmtVal(ct.changeAmtWan, 0)}）</div>
            </div>
            <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 8, padding: 12 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>{ct.direction === 'income' ? '累计已收金额' : '累计已付金额'}</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#047857' }}>{fmtVal(ct.paidOrRecWan)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>万元 · 执行率 {fmtVal(ct.execPct, 1)}%</div>
            </div>
            <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: 12 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>{ct.direction === 'income' ? '尚余未收金额' : '尚余未付额度'}</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#1d4ed8' }}>{fmtVal(ct.unpaidWan)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>万元 · 防超付红线上限</div>
            </div>
            <div style={{ background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 8, padding: 12 }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>质保金留存额</div>
              <div style={{ ...NUM_STYLE, fontSize: 20, fontWeight: 700, color: '#b45309' }}>{fmtVal(ct.retentionWan)}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>万元 · 留存比例 {fmtVal(ct.retentionRatePct, 1)}%</div>
            </div>
          </div>

          <Card
            icon="info"
            title="合同要素与风控留痕"
            ext={canEdit && ct.contractStatus !== 'terminated' && (
              <Btn sm kind="soft" icon="sliders" onClick={() => onOpenChange(ct)}>登记变更签证</Btn>
            )}
          >
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, fontSize: 13 }}>
              <div><span className="biz-muted">收支方向：</span>{tagOf(DIRECTION_META, ct.direction)}</div>
              <div><span className="biz-muted">合同品类：</span>{tagOf(CATEGORY_META, ct.category)}</div>
              <div><span className="biz-muted">合同状态：</span>{tagOf(CONTRACT_STATUS_META, ct.contractStatus)}</div>
              <div><span className="biz-muted">签订日期：</span><span style={NUM_STYLE}>{ct.signDate}</span></div>
              <div><span className="biz-muted">到期日期：</span><span style={NUM_STYLE}>{ct.expireDate}</span></div>
              <div><span className="biz-muted">法务审查人：</span>{ct.legalReviewer || '--'}</div>
            </div>
            <div style={{ marginTop: 10 }}>
              <ExecMeter pct={ct.execPct} warn={safeNum(ct.paidOrRecWan) > safeNum(ct.currentAmtWan) + 0.001} />
            </div>
            <div style={{ marginTop: 8, padding: '8px 10px', background: '#f8fafc', borderRadius: 6, fontSize: 12, color: '#334155', border: '1px solid #e2e8f0' }}>
              <b>变更与风控备注：</b>{ct.riskNote || '暂无备注'}
            </div>
          </Card>

          <Card
            flush
            icon="lock"
            title="付款 / 收款里程碑节点与防超付核销子表"
            sub={summary?.planOverrunWarn ? '提示：计划节点合计超过现行总额，实际付款阶段将触发硬拦截' : `共 ${milestones.length} 个里程碑节点 · 计划合计 ${fmtVal(summary?.totalPlanWan)} 万`}
            ext={canEdit && (
              <Btn sm kind="pri" icon="plus" onClick={() => onOpenAddMs(ct)}>新增里程碑节点</Btn>
            )}
          >
            <Table
              rows={milestones}
              empty="暂无里程碑节点，请点击右上角新增"
              columns={[
                { k: 'seqNo', t: '#', num: true, w: 42 },
                { k: 'nodeName', t: '节点名称', w: 195, r: r => <div><b>{r.nodeName}</b><div className="biz-muted" style={{ fontSize: 11 }}>{r.dueDate} 到期</div></div> },
                { k: 'planAmtWan', t: '计划(万)', num: true, w: 86, r: r => <span style={NUM_STYLE}>{fmtVal(r.planAmtWan)}</span> },
                { k: 'actualAmtWan', t: '实付(万)', num: true, w: 86, r: r => <b style={{ ...NUM_STYLE, color: r.nodeStatus === 'paid' ? '#047857' : '#64748b' }}>{r.actualAmtWan > 0 ? fmtVal(r.actualAmtWan) : '--'}</b> },
                { k: 'invoiceNo', t: '发票 / 申报人', w: 125, r: r => <div><div style={{ fontSize: 11, ...NUM_STYLE }}>{r.invoiceNo || '--'}</div><div className="biz-muted" style={{ fontSize: 11 }}>{r.applicantName || '--'}</div></div> },
                { k: 'nodeStatus', t: '状态 / 预算科目', w: 140, r: r => (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                    {tagOf(NODE_STATUS_META, r.nodeStatus)}
                    {r.nodeStatus === 'paid' && (r.budgetCode || r.budgetTxnCode) && (
                      <div style={{ display: 'flex', gap: 3, flexWrap: 'wrap' }}>
                        {r.budgetCode && <Tag c="blue">{r.budgetCode}</Tag>}
                        {r.budgetTxnCode && <Tag c="purple">{r.budgetTxnCode}</Tag>}
                      </div>
                    )}
                  </div>
                ) },
                {
                  k: 'op', t: '操作', w: 148, fixed: 'right',
                  r: r => (
                    <div style={{ display: 'flex', gap: 4 }}>
                      {canEdit && (r.nodeStatus === 'pending' || r.nodeStatus === 'rejected') && (
                        <Btn sm kind="soft" onClick={() => onOpenPay(r, 'submit')}>交票</Btn>
                      )}
                      {canApprove && r.nodeStatus !== 'paid' && (
                        <Btn sm kind="pri" onClick={() => onOpenPay(r, 'pay')}>付款</Btn>
                      )}
                      {r.nodeStatus === 'paid' && <span className="biz-muted" style={{ fontSize: 11 }}>{r.paidDate}</span>}
                    </div>
                  ),
                },
              ]}
            />
          </Card>

          <AttachPanel bizType="contract" bizId={ct.id} plantId={ct.plantId} canEdit={canEdit || canApprove} title="佐证附件与影像留档" />
        </div>
      ) : <div className="biz-alert biz-err">{det.error || '未能加载合同档案'}</div>}
    </Drawer>
  )
}

function NewContractModal({ plants, onClose, onDone }) {
  const [run, busy] = useAct()
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    contractNo: '',
    contractName: '',
    direction: 'expense',
    category: 'engineering',
    counterpartyName: '',
    originalAmtWan: '1200',
    retentionRatePct: '5',
    signDate: today(),
    expireDate: '2027-12-31',
    legalReviewer: '顾文静',
    contractStatus: 'executing',
    riskNote: '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))

  const submit = async () => {
    const res = await run(() => biz.post('/t50-ppp-contract/contracts', {
      ...f,
      plantId: Number(f.plantId),
      originalAmtWan: safeNum(f.originalAmtWan),
      retentionRatePct: safeNum(f.retentionRatePct),
    }), '新建集团法务合同成功')
    if (res) onDone()
  }

  return (
    <Modal
      width={660}
      title="新建集团全生命周期法务合同"
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>保存合同</Btn>
      </>}
    >
      <div className="biz-grid2" style={{ gap: 10 }}>
        <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={set('plantId')} all={false} plants={plants} /></Field>
        <Field label="合同编号（留空自动生成）"><Input value={f.contractNo} onChange={set('contractNo')} placeholder="如 HT-SZ-2026-011" /></Field>
        <Field label="合同名称" req full><Input value={f.contractName} onChange={set('contractName')} placeholder="请输入正式合同名称" /></Field>
        <Field label="收支方向" req><Select value={f.direction} onChange={set('direction')} options={DIRECTION_OPTS} /></Field>
        <Field label="合同品类" req><Select value={f.category} onChange={set('category')} options={CATEGORY_OPTS} /></Field>
        <Field label="合同相对方" req full><Input value={f.counterpartyName} onChange={set('counterpartyName')} placeholder="供应商/建设方/政府实施机构全称" /></Field>
        <Field label="原始签约额(万元)" req><Input type="number" step="0.01" value={f.originalAmtWan} onChange={set('originalAmtWan')} /></Field>
        <Field label="质保金比例(%)"><Input type="number" step="0.1" value={f.retentionRatePct} onChange={set('retentionRatePct')} /></Field>
        <Field label="签订日期" req><Input type="date" value={f.signDate} onChange={set('signDate')} /></Field>
        <Field label="到期日期" req><Input type="date" value={f.expireDate} onChange={set('expireDate')} /></Field>
        <Field label="法务审查人"><Input value={f.legalReviewer} onChange={set('legalReviewer')} /></Field>
        <Field label="合同状态"><Select value={f.contractStatus} onChange={set('contractStatus')} options={CONTRACT_STATUS_OPTS} /></Field>
        <Field label="风控与特别条款备注" full><Area value={f.riskNote} onChange={set('riskNote')} rows={2} placeholder="违约责任、保函要求、调价或结算依据" /></Field>
      </div>
    </Modal>
  )
}

function ChangeContractModal({ contract, onClose, onDone }) {
  const [run, busy] = useAct()
  const [deltaAmtWan, setDeltaAmtWan] = useState('')
  const [changeRefNo, setChangeRefNo] = useState('')
  const [reason, setReason] = useState('')
  const [legalOpinion, setLegalOpinion] = useState('')
  const [chiefEngOpinion, setChiefEngOpinion] = useState('')
  const [legalReviewer, setLegalReviewer] = useState(contract.legalReviewer || '')

  const projected = useMemo(() => {
    const d = safeNum(deltaAmtWan)
    const newChange = safeNum(contract.changeAmtWan) + d
    const newCurrent = safeNum(contract.originalAmtWan) + newChange
    const newRatio = safeNum(contract.originalAmtWan) > 0 ? newChange / safeNum(contract.originalAmtWan) * 100 : 0
    return { newChange, newCurrent, newRatio, needDual: newRatio > 10.0 }
  }, [contract, deltaAmtWan])

  const submit = async () => {
    const res = await run(() => biz.post(`/t50-ppp-contract/contracts/${contract.id}/change`, {
      deltaAmtWan: safeNum(deltaAmtWan),
      changeRefNo: changeRefNo.trim(),
      reason: reason.trim(),
      legalOpinion: legalOpinion.trim(),
      chiefEngOpinion: chiefEngOpinion.trim(),
      legalReviewer: legalReviewer.trim(),
    }), '合同变更签证已登记留痕')
    if (res) onDone()
  }

  return (
    <Modal
      width={600}
      title={`登记合同变更签证 · ${contract.contractNo}`}
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind={projected.needDual ? 'danger' : 'pri'} loading={busy} onClick={submit}>确认登记变更</Btn>
      </>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className={projected.needDual ? 'biz-alert biz-err' : 'biz-alert'} style={{ fontSize: 12 }}>
          原始签约额：{fmtVal(contract.originalAmtWan)} 万 ｜ 已累计变更：{fmtVal(contract.changeAmtWan)} 万 ｜ 已付/已收：{fmtVal(contract.paidOrRecWan)} 万<br />
          变更后预计总额：<b>{fmtVal(projected.newCurrent)} 万</b> ｜ 累计变更占比：<b>{fmtVal(projected.newRatio, 2)}%</b>
          {projected.needDual && '（⚠ 超过 10% 红线，必须同时填写法务与总师双审意见！）'}
        </div>
        <div className="biz-grid2" style={{ gap: 10 }}>
          <Field label="本次变更金额(万元，可负)" req><Input type="number" step="0.01" value={deltaAmtWan} onChange={setDeltaAmtWan} placeholder="增补填正数，核减填负数" /></Field>
          <Field label="变更签证单号"><Input value={changeRefNo} onChange={setChangeRefNo} placeholder="如 QZ-2026-08" /></Field>
        </div>
        <Field label="变更签证事由" req><Area value={reason} onChange={setReason} rows={2} placeholder="详细说明设计变更/工程量增减原因" /></Field>
        <Field label="法务审查意见" req={projected.needDual}>
          <Input value={legalOpinion} onChange={setLegalOpinion} placeholder={projected.needDual ? '变更>10%必填法务意见' : '选填'} />
        </Field>
        <Field label="总工程师技术审查意见" req={projected.needDual}>
          <Input value={chiefEngOpinion} onChange={setChiefEngOpinion} placeholder={projected.needDual ? '变更>10%必填总师意见' : '选填'} />
        </Field>
        <Field label="责任法务审核人"><Input value={legalReviewer} onChange={setLegalReviewer} /></Field>
      </div>
    </Modal>
  )
}

function NewMilestoneModal({ contract, onClose, onDone }) {
  const [run, busy] = useAct()
  const [nodeName, setNodeName] = useState('')
  const [ratioPct, setRatioPct] = useState('20')
  const [planAmtWan, setPlanAmtWan] = useState(String((safeNum(contract.currentAmtWan) * 0.2).toFixed(2)))
  const [dueDate, setDueDate] = useState(today())
  const [note, setNote] = useState('')

  const onRatioChange = v => {
    setRatioPct(v)
    const r = safeNum(v)
    if (r > 0) setPlanAmtWan((safeNum(contract.currentAmtWan) * r / 100).toFixed(2))
  }

  const submit = async () => {
    const res = await run(() => biz.post(`/t50-ppp-contract/contracts/${contract.id}/milestones`, {
      nodeName: nodeName.trim(),
      ratioPct: safeNum(ratioPct),
      planAmtWan: safeNum(planAmtWan),
      dueDate,
      note: note.trim(),
    }), '新增付款里程碑节点成功')
    if (res) onDone()
  }

  return (
    <Modal
      width={540}
      title={`新增合同里程碑节点 · ${contract.contractNo}`}
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>添加节点</Btn>
      </>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className="biz-alert" style={{ fontSize: 12 }}>
          合同现行总额：<b>{fmtVal(contract.currentAmtWan)} 万</b> ｜ 已核销：{fmtVal(contract.paidOrRecWan)} 万 ｜ 尚余额度：{fmtVal(contract.unpaidWan)} 万
        </div>
        <Field label="里程碑节点名称" req><Input value={nodeName} onChange={setNodeName} placeholder="如 3.竣工验收结算款 35%" /></Field>
        <div className="biz-grid2" style={{ gap: 10 }}>
          <Field label="占合同比例(%)"><Input type="number" step="0.1" value={ratioPct} onChange={onRatioChange} /></Field>
          <Field label="计划金额(万元)" req><Input type="number" step="0.01" value={planAmtWan} onChange={setPlanAmtWan} /></Field>
        </div>
        <Field label="计划应付/应收日期" req><Input type="date" value={dueDate} onChange={setDueDate} /></Field>
        <Field label="触发条件与验收备注"><Area value={note} onChange={setNote} rows={2} placeholder="如 需提供竣工验收单、专票及监理签认" /></Field>
      </div>
    </Modal>
  )
}

function MilestonePayModal({ milestone, defaultAction, canApprove, onClose, onDone }) {
  const [run, busy] = useAct()
  const [action, setAction] = useState(canApprove ? (defaultAction || 'pay') : 'submit')
  const [actualAmtWan, setActualAmtWan] = useState(String(milestone.actualAmtWan > 0 ? milestone.actualAmtWan : milestone.planAmtWan))
  const [invoiceNo, setInvoiceNo] = useState(milestone.invoiceNo || '')
  const [paymentVoucher, setPaymentVoucher] = useState(milestone.paymentVoucher || '')
  const [applicantName, setApplicantName] = useState(milestone.applicantName || '')
  const [approverName, setApproverName] = useState('')
  const [paidDate, setPaidDate] = useState(today())
  const [note, setNote] = useState('')

  const guard = useMemo(() => {
    const cap = safeNum(milestone.currentAmtWan)
    const paid = safeNum(milestone.paidOrRecWan)
    const reqAmt = safeNum(actualAmtWan)
    const after = paid + reqAmt
    const overrun = cap > 0 && after > cap + 0.0001
    return { cap, paid, reqAmt, after, overrun, diff: after - cap }
  }, [milestone, actualAmtWan])

  const submit = async () => {
    const res = await run(() => biz.post(`/t50-ppp-contract/milestones/${milestone.id}/pay`, {
      action,
      actualAmtWan: safeNum(actualAmtWan),
      invoiceNo: invoiceNo.trim(),
      paymentVoucher: paymentVoucher.trim(),
      applicantName: applicantName.trim(),
      approverName: approverName.trim(),
      paidDate,
      note: note.trim(),
    }), action === 'submit' ? '已提交发票请款' : action === 'reject' ? '已驳回请款节点' : '防超付校验通过并完成付款核销')
    if (res) onDone()
  }

  const actions = [
    { v: 'submit', n: '提交增值税发票请款（经办）' },
    ...(canApprove ? [
      { v: 'pay', n: '核准付款并原子累加合同已付' },
      { v: 'reject', n: '驳回请款补正' },
    ] : []),
  ]

  return (
    <Modal
      width={560}
      title={`防超付里程碑核销 · ${milestone.nodeName}`}
      onClose={onClose}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind={action === 'reject' ? 'danger' : 'pri'} loading={busy} onClick={submit}>
          {action === 'submit' ? '提交请款' : action === 'reject' ? '确认驳回' : '核准付款'}
        </Btn>
      </>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className={guard.overrun && action !== 'reject' ? 'biz-alert biz-err' : 'biz-alert'} style={{ fontSize: 12 }}>
          <b>防超付红线实时校验：</b>{milestone.contractNo}<br />
          累计已付 {fmtVal(guard.paid)} 万 + 本笔 {fmtVal(guard.reqAmt)} 万 = <b>{fmtVal(guard.after)} 万</b> ／ 合同现行总额 <b>{fmtVal(guard.cap)} 万</b>
          {guard.overrun && action !== 'reject'
            ? <span style={{ color: '#b91c1c', fontWeight: 700 }}>　⚠ 将超付 {fmtVal(guard.diff)} 万，服务端将强制拦截 400！</span>
            : <span style={{ color: '#047857', fontWeight: 600 }}>　✅ 额度受控</span>}
        </div>
        <Field label="操作类型" req><Select value={action} onChange={setAction} options={actions} /></Field>
        {action !== 'reject' && (
          <div className="biz-grid2" style={{ gap: 10 }}>
            <Field label="本笔请款/实付金额(万元)" req><Input type="number" step="0.01" value={actualAmtWan} onChange={setActualAmtWan} bad={guard.overrun} /></Field>
            <Field label="增值税发票号" req><Input value={invoiceNo} onChange={setInvoiceNo} placeholder="如 FP-202612-888" /></Field>
          </div>
        )}
        {action === 'pay' && (
          <div className="biz-grid2" style={{ gap: 10 }}>
            <Field label="银行回单号（留空自动生成）"><Input value={paymentVoucher} onChange={setPaymentVoucher} placeholder="如 BK-202612-102" /></Field>
            <Field label="实付日期"><Input type="date" value={paidDate} onChange={setPaidDate} /></Field>
          </div>
        )}
        {action !== 'reject' && (
          <div className="biz-grid2" style={{ gap: 10 }}>
            <Field label="请款申报人"><Input value={applicantName} onChange={setApplicantName} placeholder="留空取原申报人或当前账号" /></Field>
            {action === 'pay' && (
              <Field label="核准审批人（禁与申报人同人）"><Input value={approverName} onChange={setApproverName} placeholder="留空取当前登录审批人" /></Field>
            )}
          </div>
        )}
        <Field label="备注 / 驳回说明"><Area value={note} onChange={setNote} rows={2} placeholder="填写核验依据或补正要求" /></Field>
      </div>
    </Modal>
  )
}
