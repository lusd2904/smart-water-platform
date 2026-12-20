// T45-01：排污许可全生命周期合规、在线异常凭证标记与执行报告自动生成闭环
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs,
  Loading, Table, Pager, Drawer, Modal, Field, Input, Area, Select,
  PlantSelect, Search, FilterBar, BizChart, toast, askText, fmtN, fmtT,
  today, thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const PERMIT_STATUS_COLOR = { active: 'green', expiring: 'orange', expired: 'red' }
const PERMIT_STATUS_OPTS = [
  { v: 'active', n: '有效运行' },
  { v: 'expiring', n: '临期预警' },
  { v: 'expired', n: '已过期' },
]

const MARK_TYPE_COLOR = { maintenance: 'blue', fault: 'red', calibration: 'purple', shutdown: 'gray' }
const MARK_TYPE_OPTS = [
  { v: 'maintenance', n: '停运检修' },
  { v: 'fault', n: '故障排查' },
  { v: 'calibration', n: '校准比对' },
  { v: 'shutdown', n: '工况停机' },
]
const MARK_STATUS_COLOR = { pending: 'orange', approved: 'green', rejected: 'red' }
const MARK_STATUS_OPTS = [
  { v: 'pending', n: '待审核' },
  { v: 'approved', n: '已核准' },
  { v: 'rejected', n: '已驳回' },
]
const METRIC_OPTS = [
  { v: 'cod_out', n: '出水 COD (cod_out)' },
  { v: 'nh3_out', n: '出水氨氮 (nh3_out)' },
  { v: 'tn_out', n: '出水总氮 (tn_out)' },
  { v: 'tp_out', n: '出水总磷 (tp_out)' },
  { v: 'ph_out', n: '出水 pH (ph_out)' },
  { v: 'flow_out', n: '排放流量 (flow_out)' },
]

const REPORT_STATUS_COLOR = { draft: 'gray', submitted: 'orange', archived: 'green', rejected: 'red' }
const REPORT_STATUS_OPTS = [
  { v: 'draft', n: '草稿' },
  { v: 'submitted', n: '待归档审核' },
  { v: 'archived', n: '已归档锁账' },
  { v: 'rejected', n: '已退回' },
]
const PERIOD_TYPE_OPTS = [
  { v: 'monthly', n: '月度报告' },
  { v: 'quarterly', n: '季度报告' },
  { v: 'annual', n: '年度报告' },
]

const INSPECT_STATUS_COLOR = { open: 'red', rectifying: 'orange', verified: 'blue', closed: 'green' }
const INSPECT_STATUS_OPTS = [
  { v: 'open', n: '待派单整改' },
  { v: 'rectifying', n: '整改中' },
  { v: 'verified', n: '已复核待销号' },
  { v: 'closed', n: '已销号闭环' },
]
const SEVERITY_OPTS = [
  { v: 'major', n: '重大问题' },
  { v: 'normal', n: '一般问题' },
]

function showN(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 1) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

function toInputDateTime(d) {
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function defaultPeriodLabel(periodType) {
  const ym = thisMonth()
  const [y, m] = ym.split('-').map(Number)
  if (periodType === 'annual') return String(y)
  if (periodType === 'quarterly') return `${y}-Q${Math.floor((m - 1) / 3) + 1}`
  return ym
}

function quotaColor(pct) {
  if (pct == null || Number.isNaN(Number(pct))) return undefined
  const n = Number(pct)
  if (n >= 90) return '#dc2626'
  if (n >= 75) return '#d97706'
  return '#047857'
}

export default function EnvPermitOps() {
  const [qs, setQs] = useQS()
  const tab = ['permits', 'marks', 'reports', 'inspections'].includes(qs('tab')) ? qs('tab') : 'permits'
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const { me, can } = useBiz() || { can: () => true }
  const canEdit = can('report.daily.edit') || can('report.env.approve')
  const canApprove = can('report.daily.approve') || can('report.env.approve')
  const topPlantId = qs('plantId')
  const ov = useLoad(() => biz.get('/t45-env/overview', { plantId: topPlantId }), [topPlantId])
  const envReportsSt = useLoad(
    () => biz.get('/t41-ops/env-reports', { plantId: topPlantId, page: 1, size: 10 }).catch(() => null),
    [topPlantId],
  )
  const d = ov.data

  const quotaOption = useMemo(() => {
    const list = d?.quotaSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['COD配额占比', 'NH3-N配额占比', 'TN配额占比', 'TP配额占比'], top: 0, right: 8, textStyle: { fontSize: 11 } },
      grid: { left: 48, right: 20, top: 52, bottom: 42 },
      xAxis: { type: 'category', data: list.map(x => x.label), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '占比 (%)', nameGap: 14, min: 0 },
      tooltip: { trigger: 'axis', valueFormatter: v => (v == null ? '--' : `${fmtN(v, 1)}%`) },
      series: [
        { name: 'COD配额占比', type: 'bar', barMaxWidth: 20, data: list.map(x => x.codPct ?? null) },
        { name: 'NH3-N配额占比', type: 'bar', barMaxWidth: 20, data: list.map(x => x.nh3Pct ?? null) },
        { name: 'TN配额占比', type: 'bar', barMaxWidth: 20, data: list.map(x => x.tnPct ?? null) },
        {
          name: 'TP配额占比',
          type: 'bar',
          barMaxWidth: 20,
          data: list.map(x => x.tpPct ?? null),
          markLine: {
            symbol: 'none',
            lineStyle: { color: '#ef4444', type: 'dashed' },
            label: { formatter: '100% 限值', color: '#ef4444' },
            data: [{ yAxis: 100 }],
          },
        },
      ],
    }
  }, [d?.quotaSeries])

  const markOption = useMemo(() => {
    const list = d?.markTypeSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['累计时长 (h)', '标记次数'], top: 0 },
      grid: { left: 48, right: 48, top: 48, bottom: 28 },
      xAxis: { type: 'category', data: list.map(x => x.name) },
      yAxis: [
        { type: 'value', name: '时长 (h)', min: 0 },
        { type: 'value', name: '次数', min: 0, minInterval: 1 },
      ],
      series: [
        { name: '累计时长 (h)', type: 'bar', barMaxWidth: 28, data: list.map(x => x.hours ?? null) },
        { name: '标记次数', type: 'line', yAxisIndex: 1, smooth: true, data: list.map(x => x.count ?? null) },
      ],
    }
  }, [d?.markTypeSeries])

  const reloadAll = () => { ov.reload(); envReportsSt.reload() }

  return <>
    <style>{`
      .t45-print-head { display: none; }
      @media print {
        @page { size: A4 landscape; margin: 12mm; }
        .biz-top, .biz-side, .biz-tabs, .biz-bar, .biz-pager, .biz-btn, .biz-toast-box, .t45-no-print { display: none !important; }
        .biz-main { padding: 0 !important; }
        .t45-print-head { display: block !important; margin-bottom: 12px; border-bottom: 2px solid #0f172a; padding-bottom: 8px; }
        .biz-card { box-shadow: none !important; border-color: #cbd5e1 !important; break-inside: avoid; }
      }
    `}</style>
    <div className="t45-print-head">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>排污许可合规管理与执行报告台账</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>打印时间：{fmtT(new Date())}　操作人：{me?.user?.name || me?.user?.username || '--'}</div>
    </div>

    <FilterBar
      className="t45-no-print"
      right={<>
        <Btn sm icon="refresh" onClick={reloadAll}>刷新总览</Btn>
        <Btn sm onClick={() => window.print()}>打印当前页</Btn>
      </>}
    >
      <PlantSelect plants={plants} value={topPlantId} onChange={v => setQs({ plantId: v })} />
      <span className="biz-muted" style={{ fontSize: 12 }}>
        排污许可全生命周期合规闭环 · 在线异常法定凭证审签 · 执行报告聚合锁账与环保督察销号
      </span>
    </FilterBar>

    <div className="biz-stats">
      <Stat
        k="排污许可证台账"
        v={d ? fmtN(d.permitCount, 0) : '--'}
        unit="张"
        icon="shield"
        tone="blue"
        sub={d ? `有效 ${d.activePermitCount} · 临期 ${d.expiringCount} · 过期 ${d.expiredCount}` : '统计加载中'}
        onClick={() => setQs({ tab: 'permits' })}
      />
      <Stat
        k="临期 / 过期预警"
        v={d ? fmtN((d.expiringCount ?? 0) + (d.expiredCount ?? 0), 0) : '--'}
        unit="张"
        icon="alert"
        tone={d && ((d.expiredCount ?? 0) > 0 || (d.expiringCount ?? 0) > 0) ? 'orange' : 'green'}
        color={d && (d.expiredCount ?? 0) > 0 ? '#dc2626' : d && (d.expiringCount ?? 0) > 0 ? '#d97706' : '#047857'}
        sub="到期前 90 天自动触发临期预警"
        onClick={() => setQs({ tab: 'permits' })}
      />
      <Stat
        k="待审在线异常标记"
        v={d ? fmtN(d.pendingMarkCount, 0) : '--'}
        unit="条"
        icon="activity"
        tone={d && (d.pendingMarkCount ?? 0) > 0 ? 'orange' : 'green'}
        sub={d ? `其中需双人复核 ${d.dualReviewMarkCount} 条` : '待审结单据将阻塞报告归档'}
        onClick={() => setQs({ tab: 'marks' })}
      />
      <Stat
        k="已归档执行报告"
        v={d ? fmtN(d.archivedReportCount, 0) : '--'}
        unit="份"
        icon="file"
        tone="aqua"
        sub={d ? `待归档审核 ${d.submittedReportCount} · 草稿 ${d.draftReportCount}` : '执行报告锁定防篡改'}
        onClick={() => setQs({ tab: 'reports' })}
      />
      <Stat
        k="未销号督察问题"
        v={d ? fmtN(d.openInspectCount, 0) : '--'}
        unit="项"
        icon="checkCircle"
        tone={d && (d.majorOpenInspectCount ?? 0) > 0 ? 'red' : d && (d.openInspectCount ?? 0) > 0 ? 'orange' : 'green'}
        color={d && (d.majorOpenInspectCount ?? 0) > 0 ? '#dc2626' : undefined}
        sub={d ? `重大未闭环 ${d.majorOpenInspectCount} 项（阻塞归档）` : '督察整改需佐证销号'}
        onClick={() => setQs({ tab: 'inspections' })}
      />
    </div>

    <div className="biz-grid2 t45-no-print" style={{ marginBottom: 14 }}>
      <Card title="最新周期污染物排放配额占用占比" sub="按许可年总量折算至周期对比（虚线为 100% 限值）" icon="chart">
        {ov.loading && !d ? <Loading st={ov} /> : <BizChart option={quotaOption} height={240} />}
      </Card>
      <Card title="在线监测异常法定标记分布" sub="按停运检修 / 故障排查 / 校准比对 / 工况停机统计（不含驳回）" icon="clock">
        {ov.loading && !d ? <Loading st={ov} /> : <BizChart option={markOption} height={240} />}
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t, id: '' })}
      items={[
        { k: 'permits', n: '排污许可证与总量台账', icon: 'shield', c: d?.expiringCount ? d.expiringCount + (d.expiredCount ?? 0) : undefined },
        { k: 'marks', n: '在线监测异常法定标记', icon: 'activity', c: d?.pendingMarkCount || undefined },
        { k: 'reports', n: '排污许可执行报告', icon: 'file', c: d?.submittedReportCount || undefined },
        { k: 'inspections', n: '环保督察检查整改销号', icon: 'alert', c: d?.openInspectCount || undefined },
      ]}
    />

    {focusId && (
      <div className="biz-alert t45-no-print" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <span>已通过深链定位到记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    {tab === 'permits' && <PermitsTab plants={plants} plantId={topPlantId} onChanged={reloadAll} canEdit={canEdit} focusId={focusId} />}
    {tab === 'marks' && <MarksTab plants={plants} plantId={topPlantId} actorName={me?.user?.name || me?.user?.username || ''} onChanged={reloadAll} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'reports' && <ReportsTab plants={plants} plantId={topPlantId} actorName={me?.user?.name || me?.user?.username || ''} onChanged={reloadAll} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'inspections' && <InspectionsTab plants={plants} plantId={topPlantId} onChanged={reloadAll} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}

    <EnvReportsLinkPanel st={envReportsSt} focusId={focusId} />
  </>
}

const ENV_RPT_STATUS = { draft: ['gray', '草稿'], reported: ['orange', '已上报'], closed: ['green', '已闭环'] }

function EnvReportsLinkPanel({ st, focusId }) {
  const list = st.data?.list || []
  const total = st.data?.total ?? null
  return (
    <Card
      flush
      style={{ marginTop: 14 }}
      className="t45-no-print"
      title="环保快报与台账联动（只读对照）"
      sub={`数据来源：GET /api/biz/t41-ops/env-reports（t41_ops_env_reports${total != null ? ` · 共 ${total} 条` : ''}），与排污许可执行报告同屏对照`}
      icon="clipboard"
      ext={<Btn sm icon="refresh" onClick={st.reload}>刷新联动</Btn>}
    >
      <Table
        rows={list}
        selected={focusId}
        loading={st.loading}
        empty={st.data === null ? '暂未获取到环保异常专报联动数据（已优雅降级，不影响主业务）' : '暂无既有环保异常专报记录'}
        columns={[
          { k: 'reportCode', t: '专报编号', w: 155, r: r => <b style={NUM_STYLE}>{r.reportCode || '--'}</b> },
          { k: 'eventType', t: '事件类型', w: 115, r: r => r.eventType || '--' },
          { k: 'metricName', t: '涉事因子', w: 100, r: r => r.metricName || '--' },
          { k: 'measuredVal', t: '实测值 / 限值', w: 135, num: true, r: r => <span style={NUM_STYLE}>{showN(r.measuredVal, 2)} / {showN(r.standardLimit, 2)}</span> },
          { k: 'reportTarget', t: '报送对象', w: 130, r: r => r.reportTarget || '--' },
          { k: 'measureTaken', t: '处置措施', w: 220, r: r => r.measureTaken || '--' },
          { k: 'reporter', t: '填报人', w: 88, r: r => r.reporter || '--' },
          { k: 'occurredAt', t: '发生时间', w: 145, r: r => <span style={NUM_STYLE}>{fmtT(r.occurredAt)}</span> },
          { k: 'status', t: '状态', w: 88, r: r => { const m = ENV_RPT_STATUS[r.status] || ['gray', r.status || '--']; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
        ]}
      />
    </Card>
  )
}

// ---------------------------------------------------------------- Tab 1: 排污许可证与总量台账
function PermitsTab({ plants, plantId, onChanged, canEdit, focusId }) {
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null) // null | {} | row
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t45-env/permits', { plantId, status, kw, page, size: 15 }), [plantId, status, kw, page])
  const d = st.data

  const savePermit = async (form) => {
    const payload = {
      ...form,
      plantId: Number(form.plantId),
      annualCodLimitT: Number(form.annualCodLimitT),
      annualNh3LimitT: Number(form.annualNh3LimitT),
      annualTnLimitT: Number(form.annualTnLimitT),
      annualTpLimitT: Number(form.annualTpLimitT),
      codDailyLimit: Number(form.codDailyLimit),
      codInstantLimit: Number(form.codInstantLimit),
      nh3DailyLimit: Number(form.nh3DailyLimit),
      nh3InstantLimit: Number(form.nh3InstantLimit),
      tnDailyLimit: Number(form.tnDailyLimit),
      tpDailyLimit: Number(form.tpDailyLimit),
    }
    const ok = form.id
      ? await run(() => biz.put(`/t45-env/permits/${form.id}`, payload), '排污许可证已更新')
      : await run(() => biz.post('/t45-env/permits', payload), '排污许可证已新增')
    if (ok) { setEditing(null); st.reload(); onChanged() }
  }

  return <>
    <Card
      flush
      title="排污许可证与总量限值台账"
      ext={<>
        <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={PERMIT_STATUS_OPTS} />
        <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="证号/发证机关/标准" />
        {canEdit && <Btn kind="pri" sm icon="plus" onClick={() => setEditing({ plantId: plantId || (plants[0] ? String(plants[0].id) : '') })}>新增许可证</Btn>}
      </>}
    >
      {!d ? <Loading st={st} /> : <>
        <Table
          rows={d.list}
          selected={focusId}
          loading={st.loading}
          empty="暂无排污许可证台账记录"
          onRow={setDetail}
          columns={[
            { k: 'permitNo', t: '许可证编号', w: 185, r: r => <b style={NUM_STYLE}>{r.permitNo}</b> },
            { k: 'plantName', t: '厂站', w: 120 },
            { k: 'standardName', t: '执行排放标准', w: 220 },
            { k: 'valid', t: '有效期', w: 180, r: r => <span style={NUM_STYLE}>{r.validFrom || '--'} ~ {r.validTo || '--'}</span> },
            { k: 'annualCodLimitT', t: 'COD年限值(t)', w: 112, num: true, r: r => showN(r.annualCodLimitT, 1) },
            { k: 'annualNh3LimitT', t: 'NH3-N年限值(t)', w: 116, num: true, r: r => showN(r.annualNh3LimitT, 1) },
            { k: 'annualTnLimitT', t: 'TN年限值(t)', w: 105, num: true, r: r => showN(r.annualTnLimitT, 1) },
            { k: 'annualTpLimitT', t: 'TP年限值(t)', w: 105, num: true, r: r => showN(r.annualTpLimitT, 2) },
            { k: 'status', t: '状态', w: 92, r: r => <Tag c={PERMIT_STATUS_COLOR[r.status] || 'gray'} dot>{r.statusName || r.status}</Tag> },
            {
              k: 'op', t: '操作', w: 126, fixed: 'right', r: r => <div className="biz-ops" onClick={e => e.stopPropagation()}>
                <Btn sm kind="link" onClick={() => setDetail(r)}>详情</Btn>
                {canEdit && <Btn sm kind="link" onClick={() => setEditing({ ...r, plantId: String(r.plantId) })}>编辑</Btn>}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={15} total={d.total} onChange={setPage} />
      </>}
    </Card>

    {detail && <Drawer
      title={`排污许可证详情 · ${detail.permitNo}`}
      sub={`${detail.plantName || '--'} · ${detail.issuerOrg || '--'}`}
      onClose={() => setDetail(null)}
      footer={<><Btn onClick={() => setDetail(null)}>关闭</Btn>{canEdit && <Btn kind="pri" onClick={() => { setEditing({ ...detail, plantId: String(detail.plantId) }); setDetail(null) }}>编辑许可证</Btn>}</>}
    >
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><Tag c={PERMIT_STATUS_COLOR[detail.status] || 'gray'}>{detail.statusName || detail.status}</Tag></dd></div>
        <div><dt>发证机关</dt><dd>{detail.issuerOrg || '--'}</dd></div>
        <div><dt>执行标准</dt><dd>{detail.standardName || '--'}</dd></div>
        <div><dt>有效期</dt><dd style={NUM_STYLE}>{detail.validFrom || '--'} 至 {detail.validTo || '--'}</dd></div>
        <div><dt>年排放总量 · COD</dt><dd style={NUM_STYLE}>{showN(detail.annualCodLimitT, 2)} t</dd></div>
        <div><dt>年排放总量 · NH3-N</dt><dd style={NUM_STYLE}>{showN(detail.annualNh3LimitT, 2)} t</dd></div>
        <div><dt>年排放总量 · TN</dt><dd style={NUM_STYLE}>{showN(detail.annualTnLimitT, 2)} t</dd></div>
        <div><dt>年排放总量 · TP</dt><dd style={NUM_STYLE}>{showN(detail.annualTpLimitT, 2)} t</dd></div>
        <div><dt>COD 日均/瞬时限值</dt><dd style={NUM_STYLE}>{showN(detail.codDailyLimit, 1)} / {showN(detail.codInstantLimit, 1)} mg/L</dd></div>
        <div><dt>NH3-N 日均/瞬时限值</dt><dd style={NUM_STYLE}>{showN(detail.nh3DailyLimit, 2)} / {showN(detail.nh3InstantLimit, 2)} mg/L</dd></div>
        <div><dt>TN 日均限值</dt><dd style={NUM_STYLE}>{showN(detail.tnDailyLimit, 2)} mg/L</dd></div>
        <div><dt>TP 日均限值</dt><dd style={NUM_STYLE}>{showN(detail.tpDailyLimit, 2)} mg/L</dd></div>
      </dl>
      <Card title="自行监测方案要求" style={{ marginTop: 12 }}>
        <div style={{ whiteSpace: 'pre-wrap', lineHeight: 1.7 }}>{detail.selfMonitorPlan || '暂未录入自行监测方案说明'}</div>
      </Card>
    </Drawer>}

    {editing && <PermitModal
      initial={editing}
      plants={plants}
      busy={busy}
      onClose={() => setEditing(null)}
      onSubmit={savePermit}
    />}
  </>
}

function PermitModal({ initial, plants, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    id: initial.id ?? null,
    permitNo: initial.permitNo || '',
    plantId: initial.plantId || (plants[0] ? String(plants[0].id) : ''),
    issuerOrg: initial.issuerOrg || '苏州市生态环境局',
    standardName: initial.standardName || 'GB 18918-2002 一级A + 2025第24号修改单',
    validFrom: initial.validFrom || today(),
    validTo: initial.validTo || '',
    annualCodLimitT: initial.annualCodLimitT ?? '',
    annualNh3LimitT: initial.annualNh3LimitT ?? '',
    annualTnLimitT: initial.annualTnLimitT ?? '',
    annualTpLimitT: initial.annualTpLimitT ?? '',
    codDailyLimit: initial.codDailyLimit ?? 30,
    codInstantLimit: initial.codInstantLimit ?? 40,
    nh3DailyLimit: initial.nh3DailyLimit ?? 1.5,
    nh3InstantLimit: initial.nh3InstantLimit ?? 3.0,
    tnDailyLimit: initial.tnDailyLimit ?? 10,
    tpDailyLimit: initial.tpDailyLimit ?? 0.3,
    selfMonitorPlan: initial.selfMonitorPlan || '',
    status: initial.status || '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.permitNo.trim()) return toast.err('请填写排污许可证编号')
    if (!f.plantId) return toast.err('请选择所属厂站')
    if (!f.validFrom || !f.validTo) return toast.err('请填写有效期起止日期')
    onSubmit(f)
  }
  return <Modal
    title={f.id ? '编辑排污许可证台账' : '新增排污许可证台账'}
    width={720}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}
  >
    <div className="biz-form biz-three">
      <Field label="许可证编号" req><Input value={f.permitNo} onChange={set('permitNo')} placeholder="如 91320500MA..." /></Field>
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={set('plantId')} /></Field>
      <Field label="发证机关"><Input value={f.issuerOrg} onChange={set('issuerOrg')} /></Field>
      <Field label="执行排放标准" req full><Input value={f.standardName} onChange={set('standardName')} /></Field>
      <Field label="有效期起" req><Input type="date" value={f.validFrom} onChange={set('validFrom')} /></Field>
      <Field label="有效期止" req><Input type="date" value={f.validTo} onChange={set('validTo')} /></Field>
      <Field label="状态（留空自动判别）"><Select value={f.status} onChange={set('status')} all="按到期日自动计算" options={PERMIT_STATUS_OPTS} /></Field>
      <Field label="COD 年限值 (t)"><Input type="number" min="0" step="any" value={f.annualCodLimitT} onChange={set('annualCodLimitT')} /></Field>
      <Field label="NH3-N 年限值 (t)"><Input type="number" min="0" step="any" value={f.annualNh3LimitT} onChange={set('annualNh3LimitT')} /></Field>
      <Field label="TN 年限值 (t)"><Input type="number" min="0" step="any" value={f.annualTnLimitT} onChange={set('annualTnLimitT')} /></Field>
      <Field label="TP 年限值 (t)"><Input type="number" min="0" step="any" value={f.annualTpLimitT} onChange={set('annualTpLimitT')} /></Field>
      <Field label="COD 日均 / 瞬时 (mg/L)">
        <div style={{ display: 'flex', gap: 6 }}>
          <Input type="number" min="0" step="any" value={f.codDailyLimit} onChange={set('codDailyLimit')} />
          <Input type="number" min="0" step="any" value={f.codInstantLimit} onChange={set('codInstantLimit')} />
        </div>
      </Field>
      <Field label="NH3-N 日均 / 瞬时 (mg/L)">
        <div style={{ display: 'flex', gap: 6 }}>
          <Input type="number" min="0" step="any" value={f.nh3DailyLimit} onChange={set('nh3DailyLimit')} />
          <Input type="number" min="0" step="any" value={f.nh3InstantLimit} onChange={set('nh3InstantLimit')} />
        </div>
      </Field>
      <Field label="TN 日均限值 (mg/L)"><Input type="number" min="0" step="any" value={f.tnDailyLimit} onChange={set('tnDailyLimit')} /></Field>
      <Field label="TP 日均限值 (mg/L)"><Input type="number" min="0" step="any" value={f.tpDailyLimit} onChange={set('tpDailyLimit')} /></Field>
      <Field label="自行监测方案" full><Area value={f.selfMonitorPlan} onChange={set('selfMonitorPlan')} placeholder="说明在线监测因子、手工比对频次及第三方检测计划" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- Tab 2: 在线监测异常法定标记
function MarksTab({ plants, plantId, actorName, onChanged, canEdit, canApprove, focusId }) {
  const [status, setStatus] = useState('')
  const [markType, setMarkType] = useState('')
  const [month, setMonth] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t45-env/online-marks', { plantId, status, markType, month, kw, page, size: 15 }), [plantId, status, markType, month, kw, page])
  const d = st.data

  const reviewMark = async (row, pass) => {
    const note = await askText(pass ? `核准法定标记 · ${row.markCode}` : `驳回法定标记 · ${row.markCode}`, {
      required: !pass,
      danger: !pass,
      okText: pass ? '确认核准' : '确认驳回',
      placeholder: pass ? '审核意见（选填）' : '请填写驳回原因（必填）',
    })
    if (note == null) return
    const ok = await run(() => biz.post(`/t45-env/online-marks/${row.id}/review`, { pass, reviewNote: note }), pass ? '法定异常标记已核准' : '法定异常标记已驳回')
    if (ok) { setDetail(null); st.reload(); onChanged() }
  }

  return <>
    <Card
      flush
      title="CEMS / 在线监测异常法定标记与凭证审签"
      sub={d?.summary ? `待审 ${d.summary.pendingCount ?? 0} 条 · 双人复核 ${d.summary.dualReviewCount ?? 0} 条 · 累计时长 ${showN(d.summary.totalHours, 2)} h` : undefined}
      ext={<>
        <Input type="month" value={month} onChange={v => { setPage(1); setMonth(v) }} style={{ width: 140 }} />
        <Select value={markType} onChange={v => { setPage(1); setMarkType(v) }} all="全部类型" options={MARK_TYPE_OPTS} />
        <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={MARK_STATUS_OPTS} />
        <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="单号/点位/凭证号" />
        {canEdit && <Btn kind="pri" sm icon="plus" onClick={() => setCreating(true)}>申报异常标记</Btn>}
      </>}
    >
      {!d ? <Loading st={st} /> : <>
        <Table
          rows={d.list}
          selected={focusId}
          loading={st.loading}
          empty="暂无在线监测异常标记记录"
          onRow={setDetail}
          columns={[
            { k: 'markCode', t: '标记单号', w: 165, r: r => <b style={NUM_STYLE}>{r.markCode}</b> },
            { k: 'plantName', t: '厂站', w: 112 },
            { k: 'pointName', t: '监测点位 / 因子', w: 160, r: r => <><div>{r.pointName}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.metricCode}</div></> },
            { k: 'markType', t: '标记类型', w: 96, r: r => <Tag c={MARK_TYPE_COLOR[r.markType] || 'gray'}>{r.markTypeName || r.markType}</Tag> },
            { k: 'window', t: '起止时间', w: 210, r: r => <span style={{ ...NUM_STYLE, fontSize: 12 }}>{fmtT(r.startAt)} ~<br />{fmtT(r.endAt)}</span> },
            { k: 'durationHours', t: '时长(h)', w: 80, num: true, r: r => showN(r.durationHours, 2) },
            { k: 'voucherNo', t: '凭证号', w: 145, r: r => <span style={NUM_STYLE}>{r.voucherNo || '--'}</span> },
            {
              k: 'risk', t: '补标延迟 / 复核', w: 125, r: r => <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                <span style={{ ...NUM_STYLE, fontSize: 12 }}>延迟 {showN(r.delayHours, 1)} h</span>
                {r.needsDualReview && <Tag c="red">需双人复核</Tag>}
              </div>,
            },
            { k: 'status', t: '状态', w: 86, r: r => <Tag c={MARK_STATUS_COLOR[r.status] || 'gray'} dot>{r.statusName || r.status}</Tag> },
            { k: 'submittedBy', t: '申报人', w: 86 },
            {
              k: 'op', t: '操作', w: 150, fixed: 'right', r: r => <div className="biz-ops" onClick={e => e.stopPropagation()}>
                <Btn sm kind="link" onClick={() => setDetail(r)}>详情</Btn>
                {canApprove && r.status === 'pending' && <>
                  <Btn sm kind="ok" disabled={busy || (actorName && r.submittedBy === actorName)} title={actorName && r.submittedBy === actorName ? '严禁同人自申自批' : undefined} onClick={() => reviewMark(r, true)}>核准</Btn>
                  <Btn sm kind="danger" disabled={busy || (actorName && r.submittedBy === actorName)} onClick={() => reviewMark(r, false)}>驳回</Btn>
                </>}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={15} total={d.total} onChange={setPage} />
      </>}
    </Card>

    {detail && <Drawer
      title={`异常标记详情 · ${detail.markCode}`}
      sub={`${detail.plantName || '--'} · ${detail.pointName || '--'} (${detail.metricCode || '--'})`}
      onClose={() => setDetail(null)}
      footer={canApprove && detail.status === 'pending' ? <>
        <Btn onClick={() => setDetail(null)}>关闭</Btn>
        <Btn kind="danger" disabled={busy || (actorName && detail.submittedBy === actorName)} onClick={() => reviewMark(detail, false)}>驳回</Btn>
        <Btn kind="ok" disabled={busy || (actorName && detail.submittedBy === actorName)} onClick={() => reviewMark(detail, true)}>核准通过</Btn>
      </> : <Btn onClick={() => setDetail(null)}>关闭</Btn>}
    >
      {detail.needsDualReview && <div className="biz-alert biz-warn">该单据因补标延迟超过 24h 或当月累计标记时长超过 72h，系统已自动标记为「需双人复核」。</div>}
      <dl className="biz-desc">
        <div><dt>标记类型</dt><dd><Tag c={MARK_TYPE_COLOR[detail.markType] || 'gray'}>{detail.markTypeName || detail.markType}</Tag></dd></div>
        <div><dt>审核状态</dt><dd><Tag c={MARK_STATUS_COLOR[detail.status] || 'gray'}>{detail.statusName || detail.status}</Tag></dd></div>
        <div><dt>开始时间</dt><dd style={NUM_STYLE}>{fmtT(detail.startAt)}</dd></div>
        <div><dt>结束时间</dt><dd style={NUM_STYLE}>{fmtT(detail.endAt)}</dd></div>
        <div><dt>持续时长</dt><dd style={NUM_STYLE}>{showN(detail.durationHours, 2)} h</dd></div>
        <div><dt>补标延迟</dt><dd style={NUM_STYLE}>{showN(detail.delayHours, 2)} h</dd></div>
        <div><dt>佐证凭证号</dt><dd style={NUM_STYLE}>{detail.voucherNo || '--'}</dd></div>
        <div><dt>申报人</dt><dd>{detail.submittedBy || '--'}</dd></div>
        <div><dt>审核人</dt><dd>{detail.reviewedBy || '--'}</dd></div>
        <div><dt>审核时间</dt><dd style={NUM_STYLE}>{fmtT(detail.reviewedAt)}</dd></div>
      </dl>
      <Card title="异常标记原因说明" style={{ marginTop: 12 }}><div style={{ whiteSpace: 'pre-wrap' }}>{detail.reason || '--'}</div></Card>
      {detail.reviewNote && <Card title="审核意见" style={{ marginTop: 12 }}><div style={{ whiteSpace: 'pre-wrap' }}>{detail.reviewNote}</div></Card>}
    </Drawer>}

    {creating && <MarkCreateModal
      plants={plants}
      defaultPlantId={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSubmit={async (payload) => {
        const res = await run(() => biz.post('/t45-env/online-marks', payload), '在线异常标记已申报，等待异人复核')
        if (res) { setCreating(false); st.reload(); onChanged() }
      }}
    />}
  </>
}

function MarkCreateModal({ plants, defaultPlantId, busy, onClose, onSubmit }) {
  const now = new Date()
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    pointName: '总排口 DW001',
    metricCode: 'cod_out',
    markType: 'maintenance',
    startAt: toInputDateTime(new Date(now.getTime() - 2 * 3600000)),
    endAt: toInputDateTime(now),
    voucherNo: '',
    reason: '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))
  const endTs = f.endAt ? new Date(f.endAt).getTime() : NaN
  const delayH = !Number.isNaN(endTs) && Date.now() > endTs ? (Date.now() - endTs) / 3600000 : 0
  const submit = () => {
    if (!f.plantId) return toast.err('请选择所属厂站')
    if (!f.voucherNo.trim()) return toast.err('硬门禁：请填写佐证凭证号')
    if (!f.reason.trim()) return toast.err('硬门禁：请填写异常标记原因说明')
    if (!f.startAt || !f.endAt || new Date(f.endAt) <= new Date(f.startAt)) return toast.err('硬门禁：结束时间必须晚于开始时间')
    onSubmit({ ...f, plantId: Number(f.plantId) })
  }
  return <Modal
    title="申报在线监测异常法定标记"
    width={620}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交申报</Btn></>}
  >
    {delayH > 24 && <div className="biz-alert biz-warn">提示：当前补标延迟约 {delayH.toFixed(1)} 小时（超过 24h），提交后系统将自动置为「需双人复核」。</div>}
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={set('plantId')} /></Field>
      <Field label="标记类型" req><Select value={f.markType} onChange={set('markType')} options={MARK_TYPE_OPTS} /></Field>
      <Field label="监测点位" req><Input value={f.pointName} onChange={set('pointName')} placeholder="如 总排口 DW001" /></Field>
      <Field label="监测因子" req><Select value={f.metricCode} onChange={set('metricCode')} options={METRIC_OPTS} /></Field>
      <Field label="开始时间" req><Input type="datetime-local" value={f.startAt} onChange={set('startAt')} /></Field>
      <Field label="结束时间" req><Input type="datetime-local" value={f.endAt} onChange={set('endAt')} /></Field>
      <Field label="佐证凭证号（必填）" req full><Input value={f.voucherNo} onChange={set('voucherNo')} placeholder="维修工单号 / 校准证书号 / 停电通知编号" /></Field>
      <Field label="异常原因说明（必填）" req full><Area value={f.reason} onChange={set('reason')} placeholder="说明异常起止过程、处置措施及复核依据" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- Tab 3: 排污许可执行报告
function ReportsTab({ plants, plantId, actorName, onChanged, canEdit, canApprove, focusId }) {
  const [periodType, setPeriodType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [generating, setGenerating] = useState(false)
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t45-env/exec-reports', { plantId, periodType, status, kw, page, size: 15 }), [plantId, periodType, status, kw, page])
  const d = st.data

  const exportListCsv = () => {
    if (!d?.list?.length) return
    exportCsv(
      `排污许可执行报告_第${page}页.csv`,
      ['报告编号', '厂站', '许可证编号', '报告类型', '周期', '处理水量(万m³)', 'COD(t)', 'NH3-N(t)', 'TN(t)', 'TP(t)', '配额占用(%)', '异常标记次数', '异常标记时长(h)', '状态', '提交人', '审核人', '归档时间', '合规说明'],
      d.list.map(r => [
        r.reportCode, r.plantName || '', r.permitNo || '', r.periodTypeName || r.periodType, r.periodLabel,
        r.inflowWanM3 ?? '', r.actualCodT ?? '', r.actualNh3T ?? '', r.actualTnT ?? '', r.actualTpT ?? '',
        r.quotaUsePct ?? '', r.markCount ?? '', r.markHours ?? '', r.statusName || r.status,
        r.submitter || '', r.reviewer || '', fmtT(r.archivedAt), r.complianceSummary || '',
      ])
    )
  }

  const exportOneCsv = r => {
    exportCsv(
      `排污许可执行报告_${r.reportCode}_${r.periodLabel}.csv`,
      ['字段', '值'],
      [
        ['报告编号', r.reportCode],
        ['厂站', r.plantName || ''],
        ['许可证编号', r.permitNo || ''],
        ['报告周期', `${r.periodTypeName || r.periodType} (${r.periodLabel})`],
        ['处理水量(万m³)', r.inflowWanM3 ?? ''],
        ['COD排放总量(t)', r.actualCodT ?? ''],
        ['NH3-N排放总量(t)', r.actualNh3T ?? ''],
        ['TN排放总量(t)', r.actualTnT ?? ''],
        ['TP排放总量(t)', r.actualTpT ?? ''],
        ['最高配额占比(%)', r.quotaUsePct ?? ''],
        ['异常标记次数', r.markCount ?? ''],
        ['异常标记时长(h)', r.markHours ?? ''],
        ['状态', r.statusName || r.status],
        ['提交人', r.submitter || ''],
        ['审核归档人', r.reviewer || ''],
        ['归档时间', fmtT(r.archivedAt)],
        ['合规说明', r.complianceSummary || ''],
      ]
    )
  }

  const submitReport = async r => {
    const ok = await run(() => biz.post(`/t45-env/exec-reports/${r.id}/submit`, {}), `报告 ${r.reportCode} 已提交审核`)
    if (ok) { setDetail(null); st.reload(); onChanged() }
  }

  const archiveReport = async r => {
    const note = await askText(`确认归档锁账 · ${r.reportCode}`, {
      okText: '确认归档',
      placeholder: '归档前系统将校验异人复核、无待审异常标记及无重大未闭环督察问题（备注选填）',
    })
    if (note == null) return
    const ok = await run(() => biz.post(`/t45-env/exec-reports/${r.id}/archive`, {}), `报告 ${r.reportCode} 已归档锁账`)
    if (ok) { setDetail(null); st.reload(); onChanged() }
  }

  return <>
    <Card
      flush
      title="排污许可月 / 季 / 年执行报告"
      ext={<>
        <Select value={periodType} onChange={v => { setPage(1); setPeriodType(v) }} all="全部周期" options={PERIOD_TYPE_OPTS} />
        <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={REPORT_STATUS_OPTS} />
        <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="报告编号/周期/说明" />
        {d?.list?.length > 0 && <Btn sm icon="file" onClick={exportListCsv}>导出 CSV</Btn>}
        {canEdit && <Btn kind="pri" sm icon="plus" onClick={() => setGenerating(true)}>聚合生成报告</Btn>}
      </>}
    >
      {!d ? <Loading st={st} /> : <>
        <Table
          rows={d.list}
          selected={focusId}
          loading={st.loading}
          empty="暂无排污许可执行报告"
          onRow={setDetail}
          columns={[
            { k: 'reportCode', t: '报告编号', w: 165, r: r => <b style={NUM_STYLE}>{r.reportCode}</b> },
            { k: 'plantName', t: '厂站', w: 112 },
            { k: 'period', t: '周期', w: 118, r: r => <><div>{r.periodLabel}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.periodTypeName || r.periodType}</div></> },
            { k: 'inflowWanM3', t: '水量(万m³)', w: 102, num: true, r: r => showN(r.inflowWanM3, 2) },
            { k: 'actualCodT', t: 'COD(t)', w: 86, num: true, r: r => showN(r.actualCodT, 2) },
            { k: 'actualNh3T', t: 'NH3-N(t)', w: 88, num: true, r: r => showN(r.actualNh3T, 2) },
            { k: 'actualTnT', t: 'TN(t)', w: 82, num: true, r: r => showN(r.actualTnT, 2) },
            { k: 'actualTpT', t: 'TP(t)', w: 80, num: true, r: r => showN(r.actualTpT, 2) },
            { k: 'quotaUsePct', t: '配额占比', w: 90, num: true, r: r => <b style={{ ...NUM_STYLE, color: quotaColor(r.quotaUsePct) }}>{showPct(r.quotaUsePct, 1)}</b> },
            { k: 'marks', t: '异常标记', w: 98, num: true, r: r => r.markCount == null ? '--' : `${r.markCount}次/${showN(r.markHours, 1)}h` },
            { k: 'status', t: '状态', w: 100, r: r => <Tag c={REPORT_STATUS_COLOR[r.status] || 'gray'} dot>{r.statusName || r.status}</Tag> },
            {
              k: 'op', t: '操作', w: 205, fixed: 'right', r: r => <div className="biz-ops" onClick={e => e.stopPropagation()}>
                <Btn sm kind="link" onClick={() => setDetail(r)}>详情</Btn>
                <Btn sm kind="link" onClick={() => exportOneCsv(r)}>CSV</Btn>
                {canEdit && (r.status === 'draft' || r.status === 'rejected') && <Btn sm kind="pri" disabled={busy} onClick={() => submitReport(r)}>提交</Btn>}
                {canApprove && r.status === 'submitted' && <Btn sm kind="ok" disabled={busy || (actorName && r.submitter === actorName)} title={actorName && r.submitter === actorName ? '严禁同人自提自归' : undefined} onClick={() => archiveReport(r)}>归档</Btn>}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={15} total={d.total} onChange={setPage} />
      </>}
    </Card>

    {detail && <Drawer
      title={`排污许可执行报告 · ${detail.reportCode}`}
      sub={`${detail.plantName || '--'} · ${detail.periodTypeName || detail.periodType} (${detail.periodLabel})`}
      onClose={() => setDetail(null)}
      footer={<>
        <Btn onClick={() => exportOneCsv(detail)}>导出 CSV</Btn>
        <Btn onClick={() => window.print()}>打印</Btn>
        {canEdit && (detail.status === 'draft' || detail.status === 'rejected') && <Btn kind="pri" disabled={busy} onClick={() => submitReport(detail)}>提交审核</Btn>}
        {canApprove && detail.status === 'submitted' && <Btn kind="ok" disabled={busy || (actorName && detail.submitter === actorName)} onClick={() => archiveReport(detail)}>审核归档</Btn>}
        <Btn onClick={() => setDetail(null)}>关闭</Btn>
      </>}
    >
      {detail.status === 'archived' && <div className="biz-alert">该报告已由 {detail.reviewer || '--'} 于 {fmtT(detail.archivedAt)} 归档锁账，禁止修改或重复提交。</div>}
      <dl className="biz-desc">
        <div><dt>关联许可证</dt><dd style={NUM_STYLE}>{detail.permitNo || '--'}</dd></div>
        <div><dt>报告状态</dt><dd><Tag c={REPORT_STATUS_COLOR[detail.status] || 'gray'}>{detail.statusName || detail.status}</Tag></dd></div>
        <div><dt>处理水量</dt><dd style={NUM_STYLE}>{showN(detail.inflowWanM3, 4)} 万m³</dd></div>
        <div><dt>最高配额占比</dt><dd style={{ ...NUM_STYLE, fontWeight: 700, color: quotaColor(detail.quotaUsePct) }}>{showPct(detail.quotaUsePct, 2)}</dd></div>
        <div><dt>COD 排放总量</dt><dd style={NUM_STYLE}>{showN(detail.actualCodT, 4)} t</dd></div>
        <div><dt>NH3-N 排放总量</dt><dd style={NUM_STYLE}>{showN(detail.actualNh3T, 4)} t</dd></div>
        <div><dt>TN 排放总量</dt><dd style={NUM_STYLE}>{showN(detail.actualTnT, 4)} t</dd></div>
        <div><dt>TP 排放总量</dt><dd style={NUM_STYLE}>{showN(detail.actualTpT, 4)} t</dd></div>
        <div><dt>异常标记汇总</dt><dd style={NUM_STYLE}>{detail.markCount == null ? '--' : `${detail.markCount} 次 / ${showN(detail.markHours, 2)} h`}</dd></div>
        <div><dt>提交人 / 审核人</dt><dd>{detail.submitter || '--'} / {detail.reviewer || '--'}</dd></div>
      </dl>
      <Card title="合规执行摘要与数据溯源" style={{ marginTop: 12 }}>
        <div style={{ whiteSpace: 'pre-wrap', lineHeight: 1.7 }}>{detail.complianceSummary || '--'}</div>
      </Card>
    </Drawer>}

    {generating && <ReportGenerateModal
      plants={plants}
      defaultPlantId={plantId}
      busy={busy}
      onClose={() => setGenerating(false)}
      onSubmit={async (payload) => {
        const res = await run(() => biz.post('/t45-env/exec-reports/generate', payload), '排污许可执行报告已自动聚合生成')
        if (res) { setGenerating(false); st.reload(); onChanged() }
      }}
    />}
  </>
}

function ReportGenerateModal({ plants, defaultPlantId, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    periodType: 'monthly',
    periodLabel: defaultPeriodLabel('monthly'),
    complianceSummary: '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))
  const changeType = pt => setF(x => ({ ...x, periodType: pt, periodLabel: defaultPeriodLabel(pt) }))
  const submit = () => {
    if (!f.plantId) return toast.err('请选择所属厂站')
    if (!f.periodLabel.trim()) return toast.err('请填写报告周期标识')
    onSubmit({
      plantId: Number(f.plantId),
      periodType: f.periodType,
      periodLabel: f.periodLabel.trim(),
      complianceSummary: f.complianceSummary.trim(),
    })
  }
  return <Modal
    title="自动聚合生成排污许可执行报告"
    width={560}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>立即聚合生成</Btn></>}
  >
    <div className="biz-alert" style={{ marginBottom: 12 }}>系统将自动从月报/日报水量、化验记录/LIMS检测单与在线异常标记台账汇总核算污染物排放量及配额占用比。</div>
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={set('plantId')} /></Field>
      <Field label="报告类型" req><Select value={f.periodType} onChange={changeType} options={PERIOD_TYPE_OPTS} /></Field>
      <Field label="周期标识" req full hint="月度如 2026-12，季度如 2026-Q4，年度如 2026">
        <Input value={f.periodLabel} onChange={set('periodLabel')} />
      </Field>
      <Field label="补充合规说明（留空自动生成）" full>
        <Area value={f.complianceSummary} onChange={set('complianceSummary')} placeholder="留空将由系统根据实际聚合口径与缺测情况自动生成合规摘要" />
      </Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- Tab 4: 环保督察检查整改销号
function InspectionsTab({ plants, plantId, onChanged, canEdit, canApprove, focusId }) {
  const [status, setStatus] = useState('')
  const [severity, setSeverity] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [dispatching, setDispatching] = useState(null)
  const [closing, setClosing] = useState(null)
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t45-env/inspections', { plantId, status, severity, kw, page, size: 15 }), [plantId, status, severity, kw, page])
  const d = st.data

  return <>
    <Card
      flush
      title="环保督察检查与整改销号台账"
      sub={d?.summary ? `待派单 ${d.summary.openCount ?? 0} · 整改中/复核 ${d.summary.rectifyingCount ?? 0} · 重大未闭环 ${d.summary.majorOpenCount ?? 0}` : undefined}
      ext={<>
        <Select value={severity} onChange={v => { setPage(1); setSeverity(v) }} all="全部级别" options={SEVERITY_OPTS} />
        <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={INSPECT_STATUS_OPTS} />
        <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="督察单号/来源/问题/工单" />
        {canEdit && <Btn kind="pri" sm icon="plus" onClick={() => setCreating(true)}>登记督察问题</Btn>}
      </>}
    >
      {!d ? <Loading st={st} /> : <>
        <Table
          rows={d.list}
          selected={focusId}
          loading={st.loading}
          empty="暂无环保督察检查问题"
          onRow={setDetail}
          columns={[
            { k: 'inspectCode', t: '督察单号', w: 160, r: r => <b style={NUM_STYLE}>{r.inspectCode}</b> },
            { k: 'plantName', t: '厂站', w: 112 },
            { k: 'sourceOrg', t: '检查来源', w: 165 },
            { k: 'severity', t: '级别', w: 90, r: r => <Tag c={r.severity === 'major' ? 'red' : 'blue'}>{r.severityName || r.severity}</Tag> },
            { k: 'issueDesc', t: '问题描述', w: 260 },
            { k: 'deadline', t: '整改期限', w: 108, r: r => <span style={NUM_STYLE}>{r.deadline || '--'}</span> },
            { k: 'workOrderCode', t: '关联工单', w: 165, r: r => r.workOrderCode ? <Tag c="blue">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
            { k: 'status', t: '状态', w: 105, r: r => <Tag c={INSPECT_STATUS_COLOR[r.status] || 'gray'} dot>{r.statusName || r.status}</Tag> },
            {
              k: 'op', t: '操作', w: 185, fixed: 'right', r: r => <div className="biz-ops" onClick={e => e.stopPropagation()}>
                <Btn sm kind="link" onClick={() => setDetail(r)}>详情</Btn>
                {canEdit && r.status !== 'closed' && !r.workOrderCode && <Btn sm kind="pri" disabled={busy} onClick={() => setDispatching(r)}>一键派单</Btn>}
                {canApprove && (r.status === 'rectifying' || r.status === 'verified') && <Btn sm kind="ok" disabled={busy} onClick={() => setClosing(r)}>佐证销号</Btn>}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={15} total={d.total} onChange={setPage} />
      </>}
    </Card>

    {detail && <Drawer
      title={`督察问题详情 · ${detail.inspectCode}`}
      sub={`${detail.plantName || '--'} · ${detail.sourceOrg || '--'}`}
      onClose={() => setDetail(null)}
      footer={<>
        {canEdit && detail.status !== 'closed' && !detail.workOrderCode && <Btn kind="pri" disabled={busy} onClick={() => { setDispatching(detail); setDetail(null) }}>一键派工单</Btn>}
        {canApprove && (detail.status === 'rectifying' || detail.status === 'verified') && <Btn kind="ok" disabled={busy} onClick={() => { setClosing(detail); setDetail(null) }}>佐证销号</Btn>}
        <Btn onClick={() => setDetail(null)}>关闭</Btn>
      </>}
    >
      <dl className="biz-desc">
        <div><dt>问题级别</dt><dd><Tag c={detail.severity === 'major' ? 'red' : 'blue'}>{detail.severityName || detail.severity}</Tag></dd></div>
        <div><dt>整改状态</dt><dd><Tag c={INSPECT_STATUS_COLOR[detail.status] || 'gray'}>{detail.statusName || detail.status}</Tag></dd></div>
        <div><dt>整改期限</dt><dd style={NUM_STYLE}>{detail.deadline || '--'}</dd></div>
        <div><dt>关联整改工单</dt><dd style={NUM_STYLE}>{detail.workOrderCode || '--'}</dd></div>
        <div><dt>销号人</dt><dd>{detail.closedBy || '--'}</dd></div>
        <div><dt>销号时间</dt><dd style={NUM_STYLE}>{fmtT(detail.closedAt)}</dd></div>
      </dl>
      <Card title="督察问题描述" style={{ marginTop: 12 }}><div style={{ whiteSpace: 'pre-wrap' }}>{detail.issueDesc || '--'}</div></Card>
      <Card title="整改方案" style={{ marginTop: 12 }}><div style={{ whiteSpace: 'pre-wrap' }}>{detail.rectifyPlan || '--'}</div></Card>
      <Card title="整改佐证材料说明" style={{ marginTop: 12 }}><div style={{ whiteSpace: 'pre-wrap' }}>{detail.evidenceNote || '暂未录入佐证材料'}</div></Card>
    </Drawer>}

    {creating && <InspectCreateModal
      plants={plants}
      defaultPlantId={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSubmit={async payload => {
        const res = await run(() => biz.post('/t45-env/inspections', payload), '环保督察问题已登记')
        if (res) { setCreating(false); st.reload(); onChanged() }
      }}
    />}

    {dispatching && <DispatchModal
      row={dispatching}
      busy={busy}
      onClose={() => setDispatching(null)}
      onSubmit={async payload => {
        const res = await run(() => biz.post(`/t45-env/inspections/${dispatching.id}/dispatch`, payload), '已事务生成整改工单并进入整改中')
        if (res) { setDispatching(null); st.reload(); onChanged() }
      }}
    />}

    {closing && <CloseInspectModal
      row={closing}
      busy={busy}
      onClose={() => setClosing(null)}
      onSubmit={async payload => {
        const res = await run(() => biz.post(`/t45-env/inspections/${closing.id}/close`, payload), '环保督察问题已完成佐证销号')
        if (res) { setClosing(null); st.reload(); onChanged() }
      }}
    />}
  </>
}

function InspectCreateModal({ plants, defaultPlantId, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    sourceOrg: '苏州市生态环境局',
    severity: 'normal',
    deadline: today(),
    issueDesc: '',
    rectifyPlan: '',
  })
  const set = k => v => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.plantId) return toast.err('请选择所属厂站')
    if (!f.sourceOrg.trim() || !f.issueDesc.trim() || !f.deadline) return toast.err('请完善来源单位、问题描述与整改期限')
    onSubmit({ ...f, plantId: Number(f.plantId) })
  }
  return <Modal
    title="登记环保督察检查问题"
    width={600}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存登记</Btn></>}
  >
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={set('plantId')} /></Field>
      <Field label="问题级别" req><Select value={f.severity} onChange={set('severity')} options={SEVERITY_OPTS} /></Field>
      <Field label="督察来源单位" req><Input value={f.sourceOrg} onChange={set('sourceOrg')} placeholder="如 生态环境部督察组 / 省生态环境厅" /></Field>
      <Field label="整改期限" req><Input type="date" value={f.deadline} onChange={set('deadline')} /></Field>
      <Field label="问题描述" req full><Area value={f.issueDesc} onChange={set('issueDesc')} placeholder="请准确描述现场督察发现的问题" /></Field>
      <Field label="初步整改方案" full><Area value={f.rectifyPlan} onChange={set('rectifyPlan')} placeholder="拟采取的工程或管理整改措施" /></Field>
    </div>
  </Modal>
}

function DispatchModal({ row, busy, onClose, onSubmit }) {
  const [assignee, setAssignee] = useState('环保专工')
  const [rectifyPlan, setRectifyPlan] = useState(row.rectifyPlan || '')
  return <Modal
    title={`一键派发整改工单 · ${row.inspectCode}`}
    width={520}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => onSubmit({ assignee, rectifyPlan })}>确认派单</Btn></>}
  >
    <div className="biz-alert" style={{ marginBottom: 12 }}>将在事务内自动创建运维整改工单并关联至本督察记录，状态流转为「整改中」。</div>
    <div className="biz-form">
      <Field label="责任接收人"><Input value={assignee} onChange={setAssignee} /></Field>
      <Field label="整改方案说明"><Area value={rectifyPlan} onChange={setRectifyPlan} /></Field>
    </div>
  </Modal>
}

function CloseInspectModal({ row, busy, onClose, onSubmit }) {
  const [evidenceNote, setEvidenceNote] = useState(row.evidenceNote || '')
  const submit = () => {
    if (!evidenceNote.trim()) return toast.err('硬门禁：必须填写整改佐证材料说明')
    onSubmit({ evidenceNote: evidenceNote.trim() })
  }
  return <Modal
    title={`环保督察佐证销号 · ${row.inspectCode}`}
    width={520}
    onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="ok" loading={busy} onClick={submit}>确认销号</Btn></>}
  >
    <div className="biz-form">
      <Field label="整改佐证材料说明（必填）" req hint="请填写现场照片归档号、CMA 检测报告编号或复核验收单号">
        <Area value={evidenceNote} onChange={setEvidenceNote} placeholder="例如：已附整改前后照片与 CMA-2026-xxxx 复核报告" />
      </Field>
    </div>
  </Modal>
}
