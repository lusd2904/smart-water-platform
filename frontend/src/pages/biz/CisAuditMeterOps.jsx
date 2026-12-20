// T48-02：反窃水与混价稽查工单 + JJG 162-2019 贸易结算水表全生命周期台账
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check,
  BizChart, fmtN, today,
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

export default function CisAuditMeterOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('public.appeal.handle') || can('public.appeal.visit') || can('finance.edit')
  const canApprove = can('finance.approve') || can('public.appeal.visit') || can('public.appeal.handle')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'meters' ? 'meters' : 'audit'
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-cis/overview', { plantId }), [plantId])
  const d = ov.data
  const audit = d?.audit
  const meter = d?.meter

  const auditChartOpt = useMemo(() => {
    const byType = audit?.byType
    if (!byType) return null
    const keys = CASE_TYPES.map(x => x.v)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 8 },
      grid: { left: 56, right: 20, top: 36, bottom: 42 },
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
      legend: { bottom: 0, icon: 'roundRect', itemWidth: 10, itemHeight: 10 },
      series: [{
        type: 'pie',
        radius: ['42%', '68%'],
        center: ['50%', '44%'],
        label: { formatter: '{b}\n{c} 只', fontSize: 12 },
        data: entries,
      }],
    }
  }, [meter])

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">反窃水稽查与 JJG 162-2019 贸易结算表务</h2>
        <div className="biz-page-s">取证依据与复核不相容分离 · 追缴或执法移交闭环结案 · 口径自动判强检周期（DN≤25 六年 / DN26~50 四年 / DN&gt;50 两年）</div>
      </div>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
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
        sub={audit ? `已实缴 ${fmtMoney(audit.paidRecoveryYuan)}` : '加载中'}
        onClick={() => setQs({ tab: 'audit' })}
      />
      <Stat
        k="在用强检结算表"
        v={meter?.installed ?? '--'}
        unit="只"
        icon="gauge"
        tone="aqua"
        sub={meter ? `台账总数 ${meter.total ?? '--'} / 合格备表 ${meter.inStock ?? '--'}` : '加载中'}
        onClick={() => setQs({ tab: 'meters' })}
      />
      <Stat
        k="超期 / 90天临期表"
        v={meter ? (meter.overdue ?? '--') : '--'}
        unit="只"
        icon="alert"
        tone="red"
        sub={meter ? `90 天内临期 ${meter.dueSoon90 ?? '--'} 只` : '加载中'}
        onClick={() => setQs({ tab: 'meters' })}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="反窃水稽查类型与追补金额" icon="chart" sub="元">
        <BizChart option={auditChartOpt} height={240} />
      </Card>
      <Card title="贸易结算水表口径分布" icon="layers" sub="JJG 162-2019 口径台账">
        <BizChart option={meterChartOpt} height={240} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'audit', n: '反窃水与混价稽查工单', icon: 'shield', c: audit?.open || null },
        { k: 'meters', n: 'JJG 162 表务全生命周期', icon: 'gauge', c: meter?.overdue || null },
      ]}
    />

    {tab === 'audit' && <AuditTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />}
    {tab === 'meters' && <MetersTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />}
  </>
}

function AuditTab({ plants, plantId, canEdit, canApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [caseType, setCaseType] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [confirmRow, setConfirmRow] = useState(null)
  const [recoverRow, setRecoverRow] = useState(null)
  const [closeRow, setCloseRow] = useState(null)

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
          <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{r.caseCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.discoverChannel || '--'}</div>
      </div>,
    },
    {
      k: 'customerName', t: '涉案对象 / 类型', w: 225,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.customerName}</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2 }}>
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
      k: 'op', t: '操作', w: 165, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {(r.status === 'reported' || r.status === 'investigating') && canApprove && <Btn sm kind="pri" onClick={() => setConfirmRow(r)}>复核确认</Btn>}
        {(r.status === 'confirmed' || r.status === 'recovered') && canEdit && <Btn sm kind="soft" onClick={() => setRecoverRow(r)}>登记追缴</Btn>}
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
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无反窃水稽查工单" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <AuditAddModal plants={plants} defaultPlantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {confirmRow && <AuditConfirmModal row={confirmRow} onClose={() => setConfirmRow(null)} onDone={() => { setConfirmRow(null); st.reload(); onChanged() }} />}
    {recoverRow && <AuditRecoverModal row={recoverRow} onClose={() => setRecoverRow(null)} onDone={() => { setRecoverRow(null); st.reload(); onChanged() }} />}
    {closeRow && <AuditCloseModal row={closeRow} onClose={() => setCloseRow(null)} onDone={() => { setCloseRow(null); st.reload(); onChanged() }} />}
  </>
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
      <Field label="营业片区 / 厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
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
          <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{r.meterCode}</span>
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
      k: 'op', t: '操作', w: 175, fixed: 'right',
      r: r => r.status === 'scrapped'
        ? <span className="biz-muted" style={{ fontSize: 12 }}>已轮换存档</span>
        : canEdit ? <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status === 'in_stock' && <Btn sm kind="pri" onClick={() => setInstallRow(r)}>装表</Btn>}
          <Btn sm kind="soft" onClick={() => setVerifyRow(r)}>强检换证</Btn>
          {(r.status === 'installed' || r.status === 'due_rotate' || r.status === 'rotating') && (
            <Btn sm kind="danger" onClick={() => setRotateRow(r)}>到期轮换</Btn>
          )}
        </div> : null,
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
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无水表台账记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <MeterAddModal plants={plants} defaultPlantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {installRow && <MeterInstallModal row={installRow} onClose={() => setInstallRow(null)} onDone={() => { setInstallRow(null); st.reload(); onChanged() }} />}
    {verifyRow && <MeterVerifyModal row={verifyRow} onClose={() => setVerifyRow(null)} onDone={() => { setVerifyRow(null); st.reload(); onChanged() }} />}
    {rotateRow && <MeterRotateModal row={rotateRow} onClose={() => setRotateRow(null)} onDone={() => { setRotateRow(null); st.reload(); onChanged() }} />}
  </>
}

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
      <Field label="营业片区 / 厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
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
  const [f, setF] = useState({ accountNo: row.accountNo || '', customerName: row.customerName || '', installAddr: row.installAddr || '', lastReading: String(row.lastReading ?? 0) })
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
  const [f, setF] = useState({ oldEndReading: String(row.lastReading ?? ''), newMeterCode: '', note: '' })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post(`/t48-cis/meters/${row.id}/rotate`, {
      oldEndReading: Number(f.oldEndReading),
      newMeterCode: f.newMeterCode.trim(),
      note: f.note.trim(),
    }), '已完成到期轮换，旧表报废归档').then(res => { if (res) onDone() })
  }

  return <Modal title={`到期水表轮换 · ${row.meterCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="danger" loading={busy} onClick={submit}>确认轮换并报废旧表</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13 }}>
      户名：<b>{row.customerName || '--'}</b> · 上次抄见底度：<b style={NUM_STYLE}>{fmtN(row.lastReading, 2)}</b>
    </div>
    <Field label="旧表拆表止度 (m³)" req><Input type="number" value={f.oldEndReading} onChange={v => set('oldEndReading', v)} /></Field>
    <Field label="替换新表号" req><Input value={f.newMeterCode} onChange={v => set('newMeterCode', v)} placeholder="如 WM-DN20-20261115" /></Field>
    <Field label="轮换备注"><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
  </Modal>
}
