// T48-02 / T49-02：反窃水与混价稽查工单（追补算式拆解抽屉）
//   + JJG 162-2019 贸易结算水表全生命周期与三流量点（Q1/Q2/Q3）示值误差检定明细台账
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Drawer, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check, Steps, Loading, Empty,
  BizChart, AttachPanel, fmtN, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 20

const CASE_TYPES = [
  { v: 'bypass_pipe', n: '私接绕表旁通' },
  { v: 'magnet_tamper', n: '磁铁干扰停表' },
  { v: 'meter_reverse', n: '倒装水表反走' },
  { v: 'category_misuse', n: '居民改商用混价' },
  { v: 'fire_hydrant_theft', n: '盗用消防栓用水' },
]
const CASE_TYPE_NAME = Object.fromEntries(CASE_TYPES.map(x => [x.v, x.n]))

const AUDIT_STATUS = {
  reported: ['gray', '线索登记'],
  investigating: ['blue', '现场调查'],
  confirmed: ['orange', '已确认待追缴'],
  recovered: ['purple', '已足额追缴'],
  closed: ['green', '已结案归档'],
}

const AUDIT_STEPS = [
  { k: 'reported', n: '线索登记' },
  { k: 'investigating', n: '现场调查' },
  { k: 'confirmed', n: '复核确认' },
  { k: 'recovered', n: '追补追缴' },
  { k: 'closed', n: '结案归档' },
]

const DISCOVER_CHANNELS = ['DMA 夜间最小流量异常', 'AI 抄表突降', '群众举报', '日常巡检']

const METER_TYPES = [
  { v: 'mechanical_wet', n: '湿式机械表' },
  { v: 'mechanical_dry', n: '干式机械表' },
  { v: 'nb_ultrasonic', n: 'NB-IoT 超声波表' },
  { v: 'electromagnetic', n: '电磁流量水表' },
]
const METER_TYPE_NAME = Object.fromEntries(METER_TYPES.map(x => [x.v, x.n]))

const METER_CALIBERS = [15, 20, 25, 40, 50, 80, 100, 150, 200]
const METER_STATUS = {
  in_stock: ['blue', '合格备表'],
  installed: ['green', '在用结算'],
  due_rotate: ['red', '超期应轮换'],
  rotating: ['orange', '轮换办理中'],
  scrapped: ['gray', '已轮换报废'],
}

const VERIFY_ORGS = ['苏州市计量测试院', '江苏省计量科学研究院', '苏州水务集团计量检定中心']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function fmtMoney(v) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `¥${fmtN(v, 2)}`
}

function fmtErrPct(v) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  const n = Number(v)
  return `${n > 0 ? '+' : ''}${n.toFixed(2)}%`
}

function isErrBad(v, limit) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return false
  return Math.abs(Number(v)) > limit
}

function jjgCycleYears(dn) {
  const n = Number(dn)
  if (!Number.isFinite(n) || n <= 0) return null
  if (n <= 25) return 6
  if (n <= 50) return 4
  return 2
}

function meterDueBadge(row) {
  if (row.status === 'scrapped') return <Tag c="gray">已报废</Tag>
  if (!row.nextDueDate) return <Tag c="red">缺检定日期</Tag>
  const now = today()
  if (row.status === 'due_rotate' || row.nextDueDate < now) {
    return <Tag c="red" dot>已超期强检</Tag>
  }
  const diffDays = Math.ceil((new Date(row.nextDueDate + 'T00:00:00').getTime() - new Date(now + 'T00:00:00').getTime()) / 86400000)
  if (diffDays <= 90) {
    return <Tag c="orange" dot>临期 {diffDays} 天</Tag>
  }
  return <Tag c="green">有效期内</Tag>
}

function auditStepIdx(status) {
  const i = AUDIT_STEPS.findIndex(x => x.k === status)
  return i >= 0 ? i : 0
}

function resolveTab(raw) {
  if (raw === 'meters' || raw === 'verifies') return raw
  return 'audit'
}

export default function CisAuditMeterOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('public.appeal.handle') || can('public.appeal.visit') || can('finance.edit')
  const canApprove = can('finance.approve') || can('public.appeal.visit') || can('public.appeal.handle')
  const [qs, setQs] = useQS()
  const tab = resolveTab(qs('tab'))
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-cis/overview', { plantId }), [plantId])
  const d = ov.data
  const audit = d?.audit
  const meter = d?.meter
  const passRate = d?.jjgPassRatePct ?? meter?.jjgPassRatePct

  const auditChartOpt = useMemo(() => {
    const byType = audit?.byType
    if (!byType) return null
    const keys = CASE_TYPES.map(x => x.v)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center' },
      grid: { left: 60, right: 24, top: 44, bottom: 48 },
      xAxis: { type: 'category', data: CASE_TYPES.map(x => x.n), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '元' },
      series: [
        { name: '追补水费', type: 'bar', barMaxWidth: 24, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byType[k]?.recoveryYuan ?? null) },
        { name: '已实缴追补', type: 'bar', barMaxWidth: 24, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byType[k]?.paidYuan ?? null) },
      ],
    }
  }, [audit])

  const meterChartOpt = useMemo(() => {
    const byCal = meter?.byCaliber
    if (!byCal) return null
    const entries = Object.entries(byCal)
      .sort((a, b) => Number(a[0].slice(2)) - Number(b[0].slice(2)))
      .map(([name, value]) => ({ name, value }))
    if (!entries.length) return null
    return {
      tooltip: { trigger: 'item', formatter: '{b}：{c} 只（{d}%）' },
      legend: { top: 0, left: 'center', icon: 'roundRect', itemWidth: 10, itemHeight: 10 },
      series: [{
        type: 'pie',
        radius: ['40%', '66%'],
        center: ['50%', '58%'],
        label: { formatter: '{b}: {c} 只', fontSize: 12 },
        data: entries,
      }],
    }
  }, [meter])

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">反窃水稽查追补与 JJG 162-2019 三流量点检定表务</h2>
        <div className="biz-page-s">取证与复核不相容分离 · 追补算式拆解与执法移交闭环 · Q1(±5%)/Q2(±2%)/Q3(±2%) 三流量点示值误差检定及表务全生命周期追溯</div>
      </div>
      <PlantSelect bizType="water_supply" plants={plants} value={plantId} onChange={setPlantId} />
    </div>

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <div className="biz-stats" style={{ marginBottom: 14 }}>
      <Stat
        k="累计追补水量"
        v={audit?.recoveryM3 == null ? '--' : fmtN(audit.recoveryM3, 1)}
        unit={audit?.recoveryM3 == null ? '' : 'm³'}
        icon="drop"
        tone="blue"
        sub={audit ? `在办稽查工单 ${audit.open ?? '--'} / 总数 ${audit.total ?? '--'}` : '加载中'}
        onClick={() => setQs({ tab: 'audit' })}
      />
      <Stat
        k="追补水费 / 实缴"
        v={audit?.recoveryYuan == null ? '--' : fmtN(audit.recoveryYuan, 2)}
        unit={audit?.recoveryYuan == null ? '' : '元'}
        icon="money"
        tone="green"
        sub={audit ? `已实缴 ${fmtMoney(audit.paidRecoveryYuan)} · 违约金 ${fmtMoney(audit.penaltyYuan)}` : '加载中'}
        onClick={() => setQs({ tab: 'audit' })}
      />
      <Stat
        k="在用强检结算表"
        v={meter?.installed ?? '--'}
        unit="只"
        icon="gauge"
        tone="aqua"
        sub={meter ? `台账 ${meter.total ?? '--'} 只 · JJG 162 检定合格率 ${passRate == null ? '--' : `${fmtN(passRate, 1)}%`}` : '加载中'}
        onClick={() => setQs({ tab: 'verifies' })}
      />
      <Stat
        k="超期 / 90天临期表"
        v={meter ? (meter.overdue ?? '--') : '--'}
        unit="只"
        icon="alert"
        tone="red"
        sub={meter ? `90 天内临期 ${meter.dueSoon90 ?? '--'} 只 · 检定不合格 ${meter.verifyFailed ?? '--'} 条` : '加载中'}
        onClick={() => setQs({ tab: 'meters' })}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="反窃水稽查类型与追补金额" icon="chart" sub="元">
        <BizChart option={auditChartOpt} height={250} />
      </Card>
      <Card title="贸易结算水表口径分布" icon="layers" sub="JJG 162-2019 口径台账">
        <BizChart option={meterChartOpt} height={250} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'audit', n: '反窃水与混价稽查工单', icon: 'shield', c: audit?.open || null },
        { k: 'meters', n: 'JJG 162 水表全生命周期台账', icon: 'gauge', c: meter?.overdue || null },
        { k: 'verifies', n: 'JJG 162 三流量点检定明细', icon: 'checkCircle', c: meter?.verifyFailed || null },
      ]}
    />

    {tab === 'audit' && <AuditTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />}
    {tab === 'meters' && <MetersTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />}
    {tab === 'verifies' && <VerifyLogsTab plantId={plantId} canEdit={canEdit} onChanged={ov.reload} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：反窃水与混价稽查工单

function AuditTab({ plants, plantId, canEdit, canApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [caseType, setCaseType] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [confirmRow, setConfirmRow] = useState(null)
  const [recoverRow, setRecoverRow] = useState(null)
  const [closeRow, setCloseRow] = useState(null)
  const [detailId, setDetailId] = useState(null)

  const st = useLoad(() => biz.get('/t48-cis/audit-cases', { plantId, status, caseType, q, page, size: PAGE_SIZE }), [plantId, status, caseType, q, page])
  const rows = useMemo(() => sortFocusTop(st.data?.list, focusId), [st.data?.list, focusId])

  const doExport = () => {
    exportCsv(
      `反窃水与混价稽查台账_${today()}.csv`,
      ['案件编号', '片区', '户号', '涉案对象', '违章类型', '发现渠道', '取证编号', '测算依据', '追补水量(m³)', '追补水费(元)', '违约金(元)', '实缴追补(元)', '调查人', '复核人', '执法移交', '状态'],
      rows.map(r => [
        r.caseCode, r.plantName, r.accountNo, r.customerName, CASE_TYPE_NAME[r.caseType] || r.caseType,
        r.discoverChannel, r.evidenceNo, r.calcBasis, r.recoveryM3, r.recoveryYuan, r.penaltyYuan,
        r.paidRecoveryYuan, r.investigatorName, r.reviewerName, r.handoverLaw ? '是' : '否',
        (AUDIT_STATUS[r.status] || ['', r.status])[1],
      ])
    )
  }

  const columns = [
    {
      k: 'caseCode', t: '案件编号 / 发现渠道', w: 185,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <span style={{ ...NUM_STYLE, fontWeight: 600, color: '#1677ff' }}>{r.caseCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.discoverChannel || '--'}</div>
      </div>,
    },
    {
      k: 'customerName', t: '涉案对象 / 类型', w: 225,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.customerName}</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2, flexWrap: 'wrap' }}>
          <Tag c="orange">{CASE_TYPE_NAME[r.caseType] || r.caseType}</Tag>
          <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.accountNo || '--'}</span>
        </div>
      </div>,
    },
    {
      k: 'evidenceNo', t: '取证编号 / 测算依据', w: 225,
      r: r => <div style={{ fontSize: 12 }}>
        <div style={NUM_STYLE}>{r.evidenceNo || '待补取证编号'}</div>
        <div className="biz-muted">{r.calcBasis || '待填追补测算依据'}</div>
      </div>,
    },
    {
      k: 'recovery', t: '追补水量 / 水费 / 实缴', num: true, w: 165,
      r: r => <div style={NUM_STYLE}>
        <div><b>{fmtN(r.recoveryM3, 1)}</b> m³ · {fmtMoney(r.recoveryYuan)}</div>
        <div style={{ fontSize: 12, color: r.paidRecoveryYuan >= r.recoveryYuan && r.recoveryYuan > 0 ? '#059669' : '#d97706' }}>
          实缴 {fmtMoney(r.paidRecoveryYuan)}
        </div>
      </div>,
    },
    {
      k: 'status', t: '状态 / 人员', w: 145,
      r: r => {
        const s = AUDIT_STATUS[r.status] || ['gray', r.status]
        return <div>
          <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
            <Tag c={s[0]} dot>{s[1]}</Tag>
            {r.handoverLaw && <Tag c="red">已移交执法</Tag>}
          </div>
          <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>查：{r.investigatorName || '--'} / 核：{r.reviewerName || '--'}</div>
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 215, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
        <Btn sm kind="soft" icon="eye" onClick={() => setDetailId(r.id)}>算式详情</Btn>
        {(r.status === 'reported' || r.status === 'investigating') && canApprove && <Btn sm kind="pri" onClick={() => setConfirmRow(r)}>复核</Btn>}
        {(r.status === 'confirmed' || r.status === 'recovered') && canEdit && <Btn sm kind="soft" onClick={() => setRecoverRow(r)}>追缴</Btn>}
        {(r.status === 'confirmed' || r.status === 'recovered') && canApprove && <Btn sm kind="ok" onClick={() => setCloseRow(r)}>结案</Btn>}
      </div>,
    },
  ]

  return <>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>登记稽查工单</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(AUDIT_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Select value={caseType} onChange={v => { setCaseType(v); setPage(1) }} all="全部违章类型" options={CASE_TYPES} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="案件号 / 户名 / 取证号" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} onRow={r => setDetailId(r.id)} empty="暂无反窃水稽查工单" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <AuditAddModal plants={plants} defaultPlantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {confirmRow && <AuditConfirmModal row={confirmRow} onClose={() => setConfirmRow(null)} onDone={() => { setConfirmRow(null); st.reload(); onChanged() }} />}
    {recoverRow && <AuditRecoverModal row={recoverRow} onClose={() => setRecoverRow(null)} onDone={() => { setRecoverRow(null); st.reload(); onChanged() }} />}
    {closeRow && <AuditCloseModal row={closeRow} onClose={() => setCloseRow(null)} onDone={() => { setCloseRow(null); st.reload(); onChanged() }} />}
    {detailId != null && <AuditDetailDrawer caseId={detailId} onClose={() => setDetailId(null)} />}
  </>
}

function AuditDetailDrawer({ caseId, onClose }) {
  const st = useLoad(() => biz.get(`/t48-cis/audit-cases/${caseId}/detail`), [caseId])
  const d = st.data
  const item = d?.auditCase
  const fb = d?.formulaBreakdown
  const bills = d?.relatedBills || []
  const pct = fb?.recoverPct == null ? 0 : Math.max(0, Math.min(100, Number(fb.recoverPct)))

  return (
    <Drawer
      title={item ? `反窃水稽查全景 · ${item.caseCode}` : '反窃水稽查全景'}
      sub={item ? `${item.customerName} · ${CASE_TYPE_NAME[item.caseType] || item.caseType}` : ''}
      width={760}
      onClose={onClose}
    >
      {st.loading && !d ? <Loading st={st} /> : !item ? <Empty text="未找到稽查案件" /> : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Card title="五步稽查闭环进度" icon="shield">
            <Steps items={AUDIT_STEPS.map(x => x.n)} cur={auditStepIdx(item.status)} finished={item.status === 'closed'} />
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10, fontSize: 13, marginTop: 14 }}>
              <div><span className="biz-muted">涉案户号：</span><b style={NUM_STYLE}>{item.accountNo || '--'}</b></div>
              <div><span className="biz-muted">发现渠道：</span><b>{item.discoverChannel || '--'}</b></div>
              <div><span className="biz-muted">所属片区：</span><b>{item.plantName || '--'}</b></div>
              <div><span className="biz-muted">调查人：</span><b>{item.investigatorName || '--'}</b></div>
              <div><span className="biz-muted">复核人：</span><b>{item.reviewerName || '待复核'}</b></div>
              <div><span className="biz-muted">取证编号：</span><b style={NUM_STYLE}>{item.evidenceNo || '待补录'}</b></div>
            </div>
          </Card>

          <Card title="追补算式拆解与核定明细" icon="sliders" sub={fb?.method || ''}>
            <div style={{ padding: '10px 12px', borderRadius: 8, background: '#f0f9ff', border: '1px solid #bae6fd', color: '#0c4a6e', fontSize: 13, marginBottom: 12 }}>
              <b>测算公式：</b>{fb?.formula || '--'}
            </div>
            <table className="biz-table" style={{ fontSize: 13 }}>
              <thead><tr><th>测算要素</th><th>核定取值 / 说明</th></tr></thead>
              <tbody>
                {(fb?.params || []).map((p, idx) => (
                  <tr key={idx}><td style={{ width: 170, fontWeight: 500 }}>{p.label}</td><td style={NUM_STYLE}>{p.value}</td></tr>
                ))}
              </tbody>
            </table>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginTop: 12, ...NUM_STYLE }}>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>追补水量</div>
                <div style={{ fontSize: 17, fontWeight: 700, color: '#1677ff' }}>{fmtN(fb?.recoveryM3, 1)} m³</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>追补水费</div>
                <div style={{ fontSize: 17, fontWeight: 700 }}>{fmtMoney(fb?.recoveryYuan)}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>违约金</div>
                <div style={{ fontSize: 17, fontWeight: 700, color: '#d97706' }}>{fmtMoney(fb?.penaltyYuan)}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>应追合计</div>
                <div style={{ fontSize: 17, fontWeight: 700, color: '#dc2626' }}>{fmtMoney(fb?.totalDueYuan)}</div>
              </div>
            </div>
          </Card>

          <Card title="实缴进度与执法移交记录" icon="money">
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, marginBottom: 6, ...NUM_STYLE }}>
              <span>实缴追补水费：<b style={{ color: '#059669' }}>{fmtMoney(fb?.paidRecoveryYuan)}</b> / {fmtMoney(fb?.recoveryYuan)}</span>
              <span>待追余额：<b style={{ color: '#dc2626' }}>{fmtMoney(fb?.remainYuan)}</b>（{fb?.recoverPct == null ? '--' : `${fmtN(fb.recoverPct, 1)}%`}）</span>
            </div>
            <div style={{ height: 12, borderRadius: 6, background: '#e2e8f0', overflow: 'hidden', marginBottom: 12 }}>
              <div style={{ width: `${pct}%`, height: '100%', background: pct >= 100 ? '#10b981' : '#1677ff', transition: 'width .3s' }} />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', fontSize: 13 }}>
              <Tag c={item.handoverLaw ? 'red' : 'gray'}>{item.handoverLaw ? '已移交公安 / 综合执法' : '未移交外部执法'}</Tag>
              <span className="biz-muted">{item.closeNote || '暂无结案或移交回执说明'}</span>
            </div>
          </Card>

          <Card title="涉案户历史水费账单" icon="file" sub={`共 ${bills.length} 笔`}>
            {!bills.length ? <div className="biz-muted" style={{ fontSize: 13 }}>未检索到该户号关联的历史水费账单。</div> : (
              <table className="biz-table" style={{ fontSize: 12.5 }}>
                <thead><tr><th>账单号</th><th>账期</th><th style={{ textAlign: 'right' }}>水量(m³)</th><th style={{ textAlign: 'right' }}>应收</th><th style={{ textAlign: 'right' }}>未收</th><th>状态</th></tr></thead>
                <tbody style={NUM_STYLE}>
                  {bills.map(b => (
                    <tr key={b.id}>
                      <td><b>{b.billCode}</b></td>
                      <td>{b.period}</td>
                      <td style={{ textAlign: 'right' }}>{fmtN(b.usageM3, 1)}</td>
                      <td style={{ textAlign: 'right' }}>{fmtMoney(b.totalAmount)}</td>
                      <td style={{ textAlign: 'right', color: b.unpaidAmount > 0.01 ? '#dc2626' : '#059669' }}>{fmtMoney(b.unpaidAmount)}</td>
                      <td><Tag c={b.status === 'paid' ? 'green' : b.status === 'overdue' ? 'red' : 'orange'}>{b.status === 'paid' ? '已结清' : b.status === 'overdue' ? '逾期' : b.status === 'partial' ? '部分缴' : '待收'}</Tag></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </Card>
        </div>
      )}
    </Drawer>
  )
}

function AuditAddModal({ plants, defaultPlantId, onClose, onDone }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    accountNo: '', customerName: '', caseType: 'bypass_pipe',
    discoverChannel: DISCOVER_CHANNELS[0], investigatorName: '',
    evidenceNo: '', calcBasis: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post('/t48-cis/audit-cases', { ...f, plantId: Number(f.plantId) }), '稽查工单已登记')
      .then(res => { if (res) onDone() })
  }

  return <Modal title="登记反窃水与混价稽查工单" onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存登记</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="营业片区 / 厂站" req><PlantSelect bizType="water_supply" plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="违章类型" req><Select value={f.caseType} onChange={v => set('caseType', v)} options={CASE_TYPES} /></Field>
      <Field label="涉案户号"><Input value={f.accountNo} onChange={v => set('accountNo', v)} placeholder="如 KH-WX-601182" /></Field>
      <Field label="涉案对象名称" req><Input value={f.customerName} onChange={v => set('customerName', v)} /></Field>
      <Field label="发现渠道"><Select value={f.discoverChannel} onChange={v => set('discoverChannel', v)} options={DISCOVER_CHANNELS} /></Field>
      <Field label="调查人/班组"><Input value={f.investigatorName} onChange={v => set('investigatorName', v)} placeholder="如 营销稽查一组" /></Field>
      <Field label="现场笔录/取证编号" full><Input value={f.evidenceNo} onChange={v => set('evidenceNo', v)} placeholder="如 EV-JC-202612-0155" /></Field>
      <Field label="追补测算依据" full><Area value={f.calcBasis} onChange={v => set('calcBasis', v)} rows={2} placeholder="如 旁通管流速法/历史同期日均法" /></Field>
    </div>
  </Modal>
}

function AuditConfirmModal({ row, onClose, onDone }) {
  const [f, setF] = useState({
    evidenceNo: row.evidenceNo || '',
    calcBasis: row.calcBasis || '',
    recoveryM3: row.recoveryM3 ? String(row.recoveryM3) : '',
    recoveryYuan: row.recoveryYuan ? String(row.recoveryYuan) : '',
    penaltyYuan: row.penaltyYuan ? String(row.penaltyYuan) : '',
    reviewerName: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post(`/t48-cis/audit-cases/${row.id}/confirm`, {
      evidenceNo: f.evidenceNo.trim(),
      calcBasis: f.calcBasis.trim(),
      recoveryM3: Number(f.recoveryM3),
      recoveryYuan: Number(f.recoveryYuan),
      penaltyYuan: f.penaltyYuan === '' ? 0 : Number(f.penaltyYuan),
      reviewerName: f.reviewerName.trim(),
    }), '已复核确认违章事实').then(res => { if (res) onDone() })
  }

  return <Modal title={`复核确认窃水/混价 · ${row.caseCode}`} onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>确认违章并核定追补</Btn>
  </>}>
    <div style={{ marginBottom: 10, fontSize: 13 }}>
      调查人：<b>{row.investigatorName || '--'}</b>（复核人严禁与调查人相同）
    </div>
    <div className="biz-grid2">
      <Field label="取证笔录与照片编号" req full><Input value={f.evidenceNo} onChange={v => set('evidenceNo', v)} /></Field>
      <Field label="追补水量测算依据" req full><Area value={f.calcBasis} onChange={v => set('calcBasis', v)} rows={2} /></Field>
      <Field label="核定追补水量 (m³)" req><Input type="number" value={f.recoveryM3} onChange={v => set('recoveryM3', v)} /></Field>
      <Field label="核定追补水费 (元)" req><Input type="number" value={f.recoveryYuan} onChange={v => set('recoveryYuan', v)} /></Field>
      <Field label="违约金 (元)"><Input type="number" value={f.penaltyYuan} onChange={v => set('penaltyYuan', v)} /></Field>
      <Field label="复核人姓名（留空取当前用户）"><Input value={f.reviewerName} onChange={v => set('reviewerName', v)} /></Field>
    </div>
  </Modal>
}

function AuditRecoverModal({ row, onClose, onDone }) {
  const hasNums = row.recoveryYuan != null && row.paidRecoveryYuan != null && !Number.isNaN(Number(row.recoveryYuan)) && !Number.isNaN(Number(row.paidRecoveryYuan))
  const remain = hasNums ? Math.max(0, Number(row.recoveryYuan) - Number(row.paidRecoveryYuan)) : null
  const [amount, setAmount] = useState(remain != null && remain > 0 ? String(remain.toFixed(2)) : '')
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post(`/t48-cis/audit-cases/${row.id}/recover`, { amount: Number(amount) }), '已登记追补实缴金额')
      .then(res => { if (res) onDone() })
  }

  return <Modal title={`登记追补水费实缴 · ${row.caseCode}`} onClose={onClose} width={440} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>确认登记</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, ...NUM_STYLE }}>
      核定追补：{fmtMoney(row.recoveryYuan)} · 已实缴：{fmtMoney(row.paidRecoveryYuan)}
    </div>
    <Field label="本次实缴金额 (元)" req><Input type="number" value={amount} onChange={setAmount} /></Field>
  </Modal>
}

function AuditCloseModal({ row, onClose, onDone }) {
  const [handoverLaw, setHandoverLaw] = useState(!!row.handoverLaw)
  const [closeNote, setCloseNote] = useState(row.closeNote || '')
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post(`/t48-cis/audit-cases/${row.id}/close`, {
      handoverLaw,
      closeNote: closeNote.trim(),
    }), '稽查工单已结案归档').then(res => { if (res) onDone() })
  }

  return <Modal title={`稽查工单结案 · ${row.caseCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="ok" loading={busy} onClick={submit}>确认结案</Btn>
  </>}>
    <div style={{ marginBottom: 10, fontSize: 13, ...NUM_STYLE }}>
      追补水费：{fmtMoney(row.recoveryYuan)} · 已实缴：{fmtMoney(row.paidRecoveryYuan)}
    </div>
    <Field><Check checked={handoverLaw} onChange={setHandoverLaw}>未足额追回，已移交公安/综合执法部门立案</Check></Field>
    <Field label={handoverLaw ? '执法移交回执及说明' : '结案说明'} req={handoverLaw}>
      <Area value={closeNote} onChange={setCloseNote} rows={3} placeholder="如 已移交综合执法局，回执编号 ZFJ-2026-102" />
    </Field>
  </Modal>
}

// ---------------------------------------------------------------- Tab 2：JJG 162 水表全生命周期台账

function MetersTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [caliberDn, setCaliberDn] = useState('')
  const [warnOnly, setWarnOnly] = useState(false)
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [installRow, setInstallRow] = useState(null)
  const [verifyRow, setVerifyRow] = useState(null)
  const [rotateRow, setRotateRow] = useState(null)
  const [detailId, setDetailId] = useState(null)

  const st = useLoad(() => biz.get('/t48-cis/meters', { plantId, status, caliberDn, warnOnly, q, page, size: PAGE_SIZE }), [plantId, status, caliberDn, warnOnly, q, page])
  const rows = useMemo(() => sortFocusTop(st.data?.list, focusId), [st.data?.list, focusId])

  const doExport = () => {
    exportCsv(
      `JJG162贸易结算水表台账_${today()}.csv`,
      ['表号', '片区', '户号', '客户名称', '口径(mm)', '强检周期(年)', '水表类型', '厂家', '检定证书号', '最近检定日', '强检到期日', '上次底度', '状态', '替换新表号'],
      rows.map(r => [
        r.meterCode, r.plantName, r.accountNo, r.customerName, r.caliberDn, r.cycleYears,
        METER_TYPE_NAME[r.meterType] || r.meterType, r.manufacturer, r.verifyCertNo,
        r.lastVerifyDate, r.nextDueDate, r.lastReading, (METER_STATUS[r.status] || ['', r.status])[1], r.replacedByCode,
      ])
    )
  }

  const columns = [
    {
      k: 'meterCode', t: '表号 / 厂家 / 类型', w: 205,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <span style={{ ...NUM_STYLE, fontWeight: 600, color: '#1677ff' }}>{r.meterCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{METER_TYPE_NAME[r.meterType] || r.meterType} · {r.manufacturer || '--'}</div>
      </div>,
    },
    {
      k: 'caliberDn', t: '口径 / JJG 周期', w: 140,
      r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
        <Tag c="aqua">DN{r.caliberDn}</Tag>
        <Tag c={r.cycleYears === 2 ? 'orange' : r.cycleYears === 4 ? 'purple' : 'blue'}>{r.cycleYears} 年轮换</Tag>
      </div>,
    },
    {
      k: 'customerName', t: '绑定客户 / 装表位置', w: 220,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.customerName || '在库未装表'}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.accountNo ? `${r.accountNo} · ` : ''}{r.installAddr || '--'}</div>
      </div>,
    },
    {
      k: 'verify', t: '强检证书 / 到期日', w: 185,
      r: r => <div style={{ fontSize: 12 }}>
        <div style={NUM_STYLE}>{r.verifyCertNo || '缺证书号'}</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2 }}>
          <span className="biz-muted" style={NUM_STYLE}>{r.nextDueDate || '--'}</span>
          {meterDueBadge(r)}
        </div>
      </div>,
    },
    {
      k: 'lastReading', t: '底度 / 累计水量', num: true, w: 135,
      r: r => <div style={NUM_STYLE}>
        <div><b>{fmtN(r.lastReading, 1)}</b></div>
        <div className="biz-muted" style={{ fontSize: 11 }}>累 {fmtN(r.totalVolumeM3, 1)} m³</div>
      </div>,
    },
    {
      k: 'status', t: '状态', w: 115,
      r: r => {
        const s = METER_STATUS[r.status] || ['gray', r.status]
        return <div>
          <Tag c={s[0]} dot>{s[1]}</Tag>
          {r.replacedByCode && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2, ...NUM_STYLE }}>新:{r.replacedByCode}</div>}
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 215, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
        <Btn sm kind="soft" icon="eye" onClick={() => setDetailId(r.id)}>履历</Btn>
        {r.status !== 'scrapped' && canEdit && r.status === 'in_stock' && <Btn sm kind="pri" onClick={() => setInstallRow(r)}>装表</Btn>}
        {r.status !== 'scrapped' && canEdit && <Btn sm kind="soft" onClick={() => setVerifyRow(r)}>换证</Btn>}
        {r.status !== 'scrapped' && canEdit && (r.status === 'installed' || r.status === 'due_rotate' || r.status === 'rotating') && (
          <Btn sm kind="danger" onClick={() => setRotateRow(r)}>轮换</Btn>
        )}
      </div>,
    },
  ]

  return <>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>新表入库</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(METER_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Select value={caliberDn} onChange={v => { setCaliberDn(v); setPage(1) }} all="全部口径"
          options={METER_CALIBERS.map(dn => ({ v: String(dn), n: `DN${dn}` }))} />
        <Check checked={warnOnly} onChange={v => { setWarnOnly(v); setPage(1) }}>仅看超期/90天临期</Check>
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="表号 / 证书号 / 户名" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} onRow={r => setDetailId(r.id)} empty="暂无水表台账记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <MeterAddModal plants={plants} defaultPlantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {installRow && <MeterInstallModal row={installRow} onClose={() => setInstallRow(null)} onDone={() => { setInstallRow(null); st.reload(); onChanged() }} />}
    {verifyRow && <MeterVerifyModal row={verifyRow} onClose={() => setVerifyRow(null)} onDone={() => { setVerifyRow(null); st.reload(); onChanged() }} />}
    {rotateRow && <MeterRotateModal row={rotateRow} onClose={() => setRotateRow(null)} onDone={() => { setRotateRow(null); st.reload(); onChanged() }} />}
    {detailId != null && <MeterDetailDrawer meterId={detailId} canEdit={canEdit} onClose={() => setDetailId(null)} onChanged={() => { st.reload(); onChanged() }} />}
  </>
}

function MeterDetailDrawer({ meterId, canEdit, onClose, onChanged }) {
  const st = useLoad(() => biz.get(`/t48-cis/meters/${meterId}/detail`), [meterId])
  const [showAddLog, setShowAddLog] = useState(false)
  const d = st.data
  const m = d?.meter
  const logs = d?.verifyLogs || []
  const replacedBy = d?.replacedByMeter
  const replaces = d?.replacesMeters || []
  const days = d?.daysRemaining

  return (
    <Drawer
      title={m ? `水表全生命周期 · ${m.meterCode}` : '水表全生命周期'}
      sub={m ? `DN${m.caliberDn} · ${METER_TYPE_NAME[m.meterType] || m.meterType} · ${m.manufacturer || '--'}` : ''}
      width={800}
      onClose={onClose}
      ext={m && canEdit && m.status !== 'scrapped' && (
        <Btn sm kind="pri" icon="plus" onClick={() => setShowAddLog(true)}>录入三流量点检定</Btn>
      )}
    >
      {st.loading && !d ? <Loading st={st} /> : !m ? <Empty text="未找到水表档案" /> : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Card title="口径强检法定周期与到期倒计时" icon="gauge">
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginBottom: 12 }}>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>公称口径</div>
                <div style={{ fontSize: 18, fontWeight: 700, color: '#0891b2' }}>DN{m.caliberDn}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>法定强检周期</div>
                <div style={{ fontSize: 18, fontWeight: 700 }}>{m.cycleYears} 年</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>强检到期日</div>
                <div style={{ fontSize: 15, fontWeight: 700, ...NUM_STYLE }}>{m.nextDueDate || '--'}</div>
              </div>
              <div style={{
                padding: 10, borderRadius: 8,
                background: d.isOverdue ? '#fef2f2' : days != null && days <= 90 ? '#fffbeb' : '#ecfdf5',
                border: `1px solid ${d.isOverdue ? '#fecaca' : days != null && days <= 90 ? '#fde68a' : '#a7f3d0'}`,
              }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>到期倒计时</div>
                <div style={{ fontSize: 17, fontWeight: 700, color: d.isOverdue ? '#dc2626' : days != null && days <= 90 ? '#d97706' : '#059669', ...NUM_STYLE }}>
                  {m.status === 'scrapped' ? '已报废存档' : days == null ? '--' : days < 0 ? `超期 ${Math.abs(days)} 天` : `剩余 ${days} 天`}
                </div>
              </div>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, fontSize: 13 }}>
              <div><span className="biz-muted">绑定户号：</span><b style={NUM_STYLE}>{m.accountNo || '未绑定'}</b></div>
              <div><span className="biz-muted">客户名称：</span><b>{m.customerName || '在库备表'}</b></div>
              <div><span className="biz-muted">现行证书：</span><b style={NUM_STYLE}>{m.verifyCertNo || '缺证书号'}</b></div>
              <div><span className="biz-muted">最近检定：</span><span style={NUM_STYLE}>{m.lastVerifyDate || '--'}</span></div>
              <div><span className="biz-muted">上次底度：</span><b style={NUM_STYLE}>{fmtN(m.lastReading, 2)} m³</b></div>
              <div><span className="biz-muted">累计水量：</span><b style={NUM_STYLE}>{fmtN(m.totalVolumeM3, 2)} m³</b></div>
            </div>
            <div className="biz-muted" style={{ fontSize: 12, marginTop: 8 }}>{d?.jjgLimits?.ruleText}</div>
          </Card>

          <Card title="JJG 162-2019 三流量点示值误差检定履历" icon="checkCircle" sub="Q1≤±5.0% · Q2≤±2.0% · Q3≤±2.0%">
            {!logs.length ? <div className="biz-muted" style={{ fontSize: 13 }}>暂无三流量点示值误差检定记录，点击右上角即可录入。</div> : (
              <div style={{ overflowX: 'auto' }}>
                <table className="biz-table" style={{ fontSize: 12.5 }}>
                  <thead>
                    <tr>
                      <th>检定日期 / 机构</th>
                      <th>证书 / 铅封</th>
                      <th style={{ textAlign: 'right' }}>Q1 (±5%)</th>
                      <th style={{ textAlign: 'right' }}>Q2 (±2%)</th>
                      <th style={{ textAlign: 'right' }}>Q3 (±2%)</th>
                      <th>耐压 1.6MPa</th>
                      <th>判定</th>
                    </tr>
                  </thead>
                  <tbody style={NUM_STYLE}>
                    {logs.map(lg => {
                      const q1Bad = isErrBad(lg.q1ErrPct, 5.0)
                      const q2Bad = isErrBad(lg.q2ErrPct, 2.0)
                      const q3Bad = isErrBad(lg.q3ErrPct, 2.0)
                      return (
                        <tr key={lg.id} style={!lg.qualified ? { background: '#fef2f2' } : undefined}>
                          <td>
                            <div><b>{lg.verifyDate}</b></div>
                            <div className="biz-muted" style={{ fontSize: 11 }}>{lg.verifyOrg}</div>
                          </td>
                          <td>
                            <div>{lg.certNo}</div>
                            <div className="biz-muted" style={{ fontSize: 11 }}>铅封：{lg.sealNo || '--'}</div>
                          </td>
                          <td style={{ textAlign: 'right', fontWeight: q1Bad ? 700 : 500, color: q1Bad ? '#dc2626' : '#059669' }}>{fmtErrPct(lg.q1ErrPct)}</td>
                          <td style={{ textAlign: 'right', fontWeight: q2Bad ? 700 : 500, color: q2Bad ? '#dc2626' : '#059669' }}>{fmtErrPct(lg.q2ErrPct)}</td>
                          <td style={{ textAlign: 'right', fontWeight: q3Bad ? 700 : 500, color: q3Bad ? '#dc2626' : '#059669' }}>{fmtErrPct(lg.q3ErrPct)}</td>
                          <td><Tag c={lg.pressureTestOk ? 'green' : 'red'}>{lg.pressureTestOk ? '合格' : '不合格'}</Tag></td>
                          <td>
                            <Tag c={lg.qualified ? 'green' : 'red'} dot>{lg.qualified ? '合格' : '超差不合格'}</Tag>
                            <div className="biz-muted" style={{ fontSize: 11, maxWidth: 160 }}>{lg.inspectorName}</div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </Card>

          <Card title="关联历史替换表链" icon="layers">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
              <div>
                <span className="biz-muted">前任旧表（被本表替换）：</span>
                {replaces.length ? replaces.map(oldM => (
                  <Tag key={oldM.id} c="gray">{oldM.meterCode}（止度 {fmtN(oldM.lastReading, 1)} m³）</Tag>
                )) : <span>无记录（首装或未关联旧表）</span>}
              </div>
              <div>
                <span className="biz-muted">当前水表：</span>
                <Tag c="blue">{m.meterCode} · {(METER_STATUS[m.status] || ['', m.status])[1]}</Tag>
              </div>
              <div>
                <span className="biz-muted">后续新表（替换本表）：</span>
                {m.replacedByCode ? (
                  <Tag c="green">{m.replacedByCode}{replacedBy ? `（${replacedBy.verifyCertNo || '待核证'}）` : ''}</Tag>
                ) : <span>无（本表尚未被替换）</span>}
              </div>
            </div>
          </Card>

          <AttachPanel bizType="cis_meter" bizId={m.id} plantId={m.plantId} canEdit={canEdit} title="佐证附件与影像留档" />
        </div>
      )}

      {showAddLog && m && (
        <VerifyLogCreateModal
          defaultMeter={m}
          onClose={() => setShowAddLog(false)}
          onDone={() => {
            setShowAddLog(false)
            st.reload()
            onChanged()
          }}
        />
      )}
    </Drawer>
  )
}

// ---------------------------------------------------------------- Tab 3：JJG 162 三流量点检定明细台账

function VerifyLogsTab({ plantId, canEdit, onChanged }) {
  const [page, setPage] = useState(1)
  const [qualified, setQualified] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)

  const st = useLoad(() => biz.get('/t48-cis/meter-verifies', { plantId, qualified, q, page, size: PAGE_SIZE }), [plantId, qualified, q, page])
  const rows = st.data?.list || []

  const columns = [
    {
      k: 'verifyCode', t: '检定编号 / 日期', w: 185,
      r: r => <div><div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.verifyCode}</div><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.verifyDate} · {r.plantName || '--'}</div></div>,
    },
    {
      k: 'meterCode', t: '表号 / 口径 / 机构', w: 225,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <b style={NUM_STYLE}>{r.meterCode}</b>
          <Tag c="aqua">DN{r.caliberDn}</Tag>
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.verifyOrg}</div>
      </div>,
    },
    {
      k: 'certNo', t: '证书号 / 铅封号', w: 165,
      r: r => <div style={{ fontSize: 12, ...NUM_STYLE }}><div><b>{r.certNo}</b></div><div className="biz-muted">铅封：{r.sealNo || '--'}</div></div>,
    },
    {
      k: 'q1', t: 'Q1 (±5%)', num: true, w: 95,
      r: r => {
        const bad = isErrBad(r.q1ErrPct, 5.0)
        return <b style={{ color: bad ? '#dc2626' : '#059669', ...NUM_STYLE }}>{fmtErrPct(r.q1ErrPct)}</b>
      },
    },
    {
      k: 'q2', t: 'Q2 (±2%)', num: true, w: 95,
      r: r => {
        const bad = isErrBad(r.q2ErrPct, 2.0)
        return <b style={{ color: bad ? '#dc2626' : '#059669', ...NUM_STYLE }}>{fmtErrPct(r.q2ErrPct)}</b>
      },
    },
    {
      k: 'q3', t: 'Q3 (±2%)', num: true, w: 95,
      r: r => {
        const bad = isErrBad(r.q3ErrPct, 2.0)
        return <b style={{ color: bad ? '#dc2626' : '#059669', ...NUM_STYLE }}>{fmtErrPct(r.q3ErrPct)}</b>
      },
    },
    {
      k: 'qualified', t: '耐压 / 判定结论', w: 220,
      r: r => <div>
        <div style={{ display: 'flex', gap: 6, alignItems: 'center', marginBottom: 2 }}>
          <Tag c={r.pressureTestOk ? 'green' : 'red'}>{r.pressureTestOk ? '耐压合格' : '耐压不合格'}</Tag>
          <Tag c={r.qualified ? 'green' : 'red'} dot>{r.qualified ? '检定合格' : '超差禁装表'}</Tag>
        </div>
        <div className="biz-muted" style={{ fontSize: 11 }}>{r.conclusion}</div>
      </div>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12, background: '#f0f9ff', borderColor: '#bae6fd', color: '#0c4a6e', fontSize: 13 }}>
      <BizIcon n="info" s={14} c="#0284c7" style={{ verticalAlign: -2, marginRight: 6 }} />
      <b>JJG 162-2019 检定判定准则：</b>最小流量 <b>Q1 ≤ ±5.0%</b>、分界流量 <b>Q2 ≤ ±2.0%</b>、常用流量 <b>Q3 ≤ ±2.0%</b> 且 <b>1.6MPa 15min 密封耐压合格</b>。任一项超差服务端自动判定不合格并禁止刷新证书或装表！
    </div>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>录入三流量点检定</Btn>}
      </>}>
        <Select value={qualified} onChange={v => { setQualified(v); setPage(1) }} all="全部判定"
          options={[{ v: '1', n: '合格' }, { v: '0', n: '超差不合格' }]} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="检定号 / 表号 / 证书 / 铅封" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无 JJG 162 三流量点检定记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>
    {showAdd && <VerifyLogCreateModal plantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
  </>
}

function VerifyLogCreateModal({ defaultMeter, plantId, onClose, onDone }) {
  const mSt = useLoad(() => defaultMeter ? Promise.resolve({ list: [defaultMeter] }) : biz.get('/t48-cis/meters', { plantId, size: 100 }), [defaultMeter, plantId])
  const meters = (mSt.data?.list || []).filter(x => x.status !== 'scrapped')
  const [f, setF] = useState({
    meterId: defaultMeter ? String(defaultMeter.id) : '',
    verifyDate: today(),
    verifyOrg: VERIFY_ORGS[0],
    certNo: '',
    sealNo: '',
    q1ErrPct: '-1.2',
    q2ErrPct: '-0.4',
    q3ErrPct: '0.2',
    pressureTestOk: true,
    inspectorName: '',
    conclusion: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const q1Bad = isErrBad(f.q1ErrPct, 5.0)
  const q2Bad = isErrBad(f.q2ErrPct, 2.0)
  const q3Bad = isErrBad(f.q3ErrPct, 2.0)
  const previewPass = !q1Bad && !q2Bad && !q3Bad && f.pressureTestOk

  const submit = () => {
    if (!f.meterId) return window.alert('请选择待检定水表')
    run(() => biz.post('/t48-cis/meter-verifies', {
      meterId: Number(f.meterId),
      verifyDate: f.verifyDate,
      verifyOrg: f.verifyOrg.trim(),
      certNo: f.certNo.trim(),
      sealNo: f.sealNo.trim(),
      q1ErrPct: Number(f.q1ErrPct),
      q2ErrPct: Number(f.q2ErrPct),
      q3ErrPct: Number(f.q3ErrPct),
      pressureTestOk: f.pressureTestOk,
      inspectorName: f.inspectorName.trim(),
      conclusion: f.conclusion.trim(),
    }), previewPass ? '三流量点检定合格，已自动刷新水表证书与强检到期日' : '检定记录已保存：判定不合格，禁止装表使用').then(res => { if (res) onDone() })
  }

  return <Modal title={defaultMeter ? `录入三流量点检定 · ${defaultMeter.meterCode}` : '录入 JJG 162 三流量点检定'} onClose={onClose} width={600} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind={previewPass ? 'pri' : 'danger'} loading={busy} onClick={submit}>{previewPass ? '提交合格检定并换证' : '登记超差不合格报告'}</Btn>
  </>}>
    <div className="biz-grid2">
      {!defaultMeter && (
        <Field label="关联水表" req full>
          <Select value={f.meterId} onChange={v => set('meterId', v)} all="请选择水表"
            options={meters.map(m => ({ v: String(m.id), n: `${m.meterCode} · DN${m.caliberDn} · ${m.customerName || '备表'}` }))} />
        </Field>
      )}
      <Field label="检定日期" req><Input type="date" value={f.verifyDate} onChange={v => set('verifyDate', v)} /></Field>
      <Field label="检定机构" req><Select value={f.verifyOrg} onChange={v => set('verifyOrg', v)} options={VERIFY_ORGS} /></Field>
      <Field label="证书 / 检测报告号" req><Input value={f.certNo} onChange={v => set('certNo', v)} placeholder="如 JJG-SZ-2026-9981" /></Field>
      <Field label="铅封编号"><Input value={f.sealNo} onChange={v => set('sealNo', v)} placeholder="如 QF-2026-9981" /></Field>
      <Field label="Q1 最小流量误差 (%，限 ±5.0)" req hint={q1Bad ? '超差！超过 ±5.0%' : '合格范围内'}>
        <Input type="number" step="0.1" value={f.q1ErrPct} bad={q1Bad} onChange={v => set('q1ErrPct', v)} />
      </Field>
      <Field label="Q2 分界流量误差 (%，限 ±2.0)" req hint={q2Bad ? '超差！超过 ±2.0%' : '合格范围内'}>
        <Input type="number" step="0.1" value={f.q2ErrPct} bad={q2Bad} onChange={v => set('q2ErrPct', v)} />
      </Field>
      <Field label="Q3 常用流量误差 (%，限 ±2.0)" req hint={q3Bad ? '超差！超过 ±2.0%' : '合格范围内'}>
        <Input type="number" step="0.1" value={f.q3ErrPct} bad={q3Bad} onChange={v => set('q3ErrPct', v)} />
      </Field>
      <Field label="检定员姓名（留空取当前用户）"><Input value={f.inspectorName} onChange={v => set('inspectorName', v)} /></Field>
      <Field full><Check checked={f.pressureTestOk} onChange={v => set('pressureTestOk', v)}>1.6MPa 15min 密封耐压试验合格</Check></Field>
      <Field label="检定结论补充（留空按规则自动生成）" full><Area value={f.conclusion} onChange={v => set('conclusion', v)} rows={2} /></Field>
    </div>
    <div className="biz-alert" style={{
      marginTop: 10, fontSize: 13,
      background: previewPass ? '#ecfdf5' : '#fef2f2',
      borderColor: previewPass ? '#a7f3d0' : '#fecaca',
      color: previewPass ? '#065f46' : '#991b1b',
    }}>
      <b style={NUM_STYLE}>实时预判：{previewPass ? '合格（准予刷新主表证书及下次强检到期日）' : '不合格（存在流量点超差或耐压不通过，严禁装表使用！）'}</b>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 原有水表弹窗

function MeterAddModal({ plants, defaultPlantId, onClose, onDone }) {
  const [f, setF] = useState({
    meterCode: '', plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    caliberDn: '20', meterType: 'nb_ultrasonic', manufacturer: '宁波水表（集团）',
    verifyCertNo: '', lastVerifyDate: today(), installAddr: '', note: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const cycle = jjgCycleYears(f.caliberDn)

  const submit = () => {
    run(() => biz.post('/t48-cis/meters', {
      ...f,
      plantId: Number(f.plantId),
      caliberDn: Number(f.caliberDn),
    }), '新表已登记入库').then(res => { if (res) onDone() })
  }

  return <Modal title="登记水表入库台账（JJG 162-2019）" onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>登记入库</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="营业片区 / 厂站" req><PlantSelect bizType="water_supply" plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="表号"><Input value={f.meterCode} onChange={v => set('meterCode', v)} placeholder="留空自动生成 WM-DN..." /></Field>
      <Field label="公称口径 (mm)" req hint={cycle ? `JJG 162 自动判定：${cycle} 年强检轮换` : ''}>
        <Select value={f.caliberDn} onChange={v => set('caliberDn', v)} options={METER_CALIBERS.map(dn => ({ v: String(dn), n: `DN${dn}` }))} />
      </Field>
      <Field label="水表类型" req><Select value={f.meterType} onChange={v => set('meterType', v)} options={METER_TYPES} /></Field>
      <Field label="制造厂家"><Input value={f.manufacturer} onChange={v => set('manufacturer', v)} /></Field>
      <Field label="首检/周检证书号"><Input value={f.verifyCertNo} onChange={v => set('verifyCertNo', v)} placeholder="如 JJG-SZ-2026-9120" /></Field>
      <Field label="最近检定日期"><Input type="date" value={f.lastVerifyDate} onChange={v => set('lastVerifyDate', v)} /></Field>
      <Field label="库房/拟装位置"><Input value={f.installAddr} onChange={v => set('installAddr', v)} /></Field>
      <Field label="备注" full><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
    </div>
  </Modal>
}

function MeterInstallModal({ row, onClose, onDone }) {
  const [f, setF] = useState({ accountNo: row.accountNo || '', customerName: row.customerName || '', installAddr: row.installAddr || '', lastReading: String(row.lastReading ?? '') })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post(`/t48-cis/meters/${row.id}/install`, {
      ...f,
      lastReading: Number(f.lastReading),
    }), '强检校验通过，已完成装表').then(res => { if (res) onDone() })
  }

  return <Modal title={`强检校验装表 · ${row.meterCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>校验并装表</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13 }}>
      口径：<b>DN{row.caliberDn}</b>（{row.cycleYears} 年）· 证书：{row.verifyCertNo || '缺失'} · 到期日：<b>{row.nextDueDate || '--'}</b>
    </div>
    <Field label="绑定供水户号" req><Input value={f.accountNo} onChange={v => set('accountNo', v)} /></Field>
    <Field label="客户名称" req><Input value={f.customerName} onChange={v => set('customerName', v)} /></Field>
    <Field label="装表位置"><Input value={f.installAddr} onChange={v => set('installAddr', v)} /></Field>
    <Field label="装表起度 (m³)" req><Input type="number" value={f.lastReading} onChange={v => set('lastReading', v)} /></Field>
  </Modal>
}

function MeterVerifyModal({ row, onClose, onDone }) {
  const [f, setF] = useState({ verifyCertNo: '', lastVerifyDate: today(), note: '' })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post(`/t48-cis/meters/${row.id}/verify`, {
      verifyCertNo: f.verifyCertNo.trim(),
      lastVerifyDate: f.lastVerifyDate,
      note: f.note.trim(),
    }), '强检换证成功，已重算下次到期日').then(res => { if (res) onDone() })
  }

  return <Modal title={`强检复检换证 · ${row.meterCode}`} onClose={onClose} width={460} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>登记新证书</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13 }}>
      口径：<b>DN{row.caliberDn}</b>，服务端将按 <b>{row.cycleYears} 年</b>自动重算下次强检到期日。
    </div>
    <Field label="新检定合格证书号" req><Input value={f.verifyCertNo} onChange={v => set('verifyCertNo', v)} placeholder="如 JJG-SZ-2026-9901" /></Field>
    <Field label="检定日期" req><Input type="date" value={f.lastVerifyDate} onChange={v => set('lastVerifyDate', v)} /></Field>
    <Field label="检定备注"><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
  </Modal>
}

function MeterRotateModal({ row, onClose, onDone }) {
  const [f, setF] = useState({ oldEndReading: String(row.lastReading ?? ''), newInitReading: '0', newMeterCode: '', note: '' })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    const body = {
      newMeterCode: f.newMeterCode.trim(),
      note: f.note.trim(),
    }
    if (f.oldEndReading !== '') body.oldEndReading = Number(f.oldEndReading)
    if (f.newInitReading !== '') body.newInitReading = Number(f.newInitReading)
    run(() => biz.post(`/t48-cis/meters/${row.id}/rotate`, body), '已完成到期轮换，旧表报废归档并联动更新营业户档').then(res => { if (res) onDone() })
  }

  return <Modal title={`到期水表轮换 · ${row.meterCode}`} onClose={onClose} width={500} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="danger" loading={busy} onClick={submit}>确认轮换并报废旧表</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13 }}>
      户名：<b>{row.customerName || '--'}</b> · 上次抄见底度：<b style={NUM_STYLE}>{fmtN(row.lastReading, 2)}</b>
    </div>
    <div className="biz-grid2">
      <Field label="旧表止度 (m³)" hint="可选，提交后联动归档"><Input type="number" value={f.oldEndReading} onChange={v => set('oldEndReading', v)} /></Field>
      <Field label="新表起度 (m³)" hint="可选，同步更新营业户档底度"><Input type="number" value={f.newInitReading} onChange={v => set('newInitReading', v)} /></Field>
    </div>
    <Field label="替换新表号" req><Input value={f.newMeterCode} onChange={v => set('newMeterCode', v)} placeholder="如 WM-DN20-20261115" /></Field>
    <Field label="轮换备注"><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
  </Modal>
}
