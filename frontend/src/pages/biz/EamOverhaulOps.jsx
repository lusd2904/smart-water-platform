// T42-02：EAM 大中小修预算决算 + 备件 ABC 盘点 + 特种设备超期锁票联动工作台
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager,
  Modal, Drawer, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Steps, Check,
  BizChart, fmtN, fmtT, toast,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const TABS = [
  { k: 'overhaul', n: '大中小修预算决算管理', icon: 'wrench' },
  { k: 'abc', n: '备件 ABC 分类盘点调库', icon: 'box' },
  { k: 'locks', n: '特种设备超期锁票联动台账', icon: 'lock' },
]

const REPAIR_LEVEL_OPTIONS = [
  { v: '大修', n: '大修' },
  { v: '中修', n: '中修' },
  { v: '小修', n: '小修' },
]

const OVERHAUL_STATUS_OPTIONS = [
  { v: 'draft', n: '草稿' },
  { v: 'budgeted', n: '已编预算' },
  { v: 'approved', n: '已审批' },
  { v: 'executing', n: '施工中' },
  { v: 'accepted', n: '已验收' },
  { v: 'settled', n: '已决算' },
]

const OVERHAUL_STATUS_META = {
  draft: ['gray', '草稿'],
  budgeted: ['blue', '已编预算'],
  approved: ['purple', '已审批'],
  executing: ['orange', '施工中'],
  accepted: ['blue', '已验收'],
  settled: ['green', '已决算'],
}

const OVERHAUL_STEPS = [
  { n: '立项草稿', sub: 'draft' },
  { n: '预算编制', sub: 'budgeted' },
  { n: '预算审批', sub: 'approved' },
  { n: '开工施工', sub: 'executing · 特检门禁' },
  { n: '竣工验收', sub: 'accepted' },
  { n: '决算归档', sub: 'settled · 超10%门禁' },
]

const ABC_CLASS_OPTIONS = [
  { v: 'A类(核心关键)', n: 'A类(核心关键)' },
  { v: 'B类(常规消耗)', n: 'B类(常规消耗)' },
  { v: 'C类(低值易耗)', n: 'C类(低值易耗)' },
]

const ABC_CLASS_COLOR = {
  'A类(核心关键)': 'red',
  'B类(常规消耗)': 'orange',
  'C类(低值易耗)': 'blue',
}

const ABC_STATUS_OPTIONS = [
  { v: 'draft', n: '待盘点' },
  { v: 'counted', n: '已实盘待调账' },
  { v: 'applied', n: '已过账调库' },
]

const ABC_STATUS_META = {
  draft: ['gray', '待盘点'],
  counted: ['orange', '已实盘待调账'],
  applied: ['green', '已过账调库'],
}

const LOCK_STATUS_OPTIONS = [
  { v: 'locked', n: '超期锁票中' },
  { v: 'unlocked', n: '复检已解锁' },
]

const SPEC_STATUS_META = {
  valid: ['green', '在检有效'],
  expiring: ['orange', '临期预警'],
  expired: ['red', '定检超期'],
}

function toNumOrNull(val) {
  if (val == null || String(val).trim() === '') return null
  const n = Number(val)
  return Number.isFinite(n) ? n : null
}

function fmtMoney(val) {
  const n = toNumOrNull(val)
  return n == null ? '--' : `¥${fmtN(n, 2)}`
}

function fmtSignedPct(val) {
  const n = toNumOrNull(val)
  if (n == null) return '--'
  return `${n > 0 ? '+' : ''}${fmtN(n, 2)}%`
}

function overhaulStepCur(status) {
  const idx = { draft: 0, budgeted: 1, approved: 2, executing: 3, accepted: 4, settled: 6 }
  return idx[status] ?? 0
}

function VarianceTag({ row }) {
  const pct = toNumOrNull(row.variancePct)
  if (pct == null) return <span className="biz-muted">待决算核算</span>
  if (pct > 10) {
    if (row.overBudgetApproved) {
      return <Tag c="orange" dot title={row.overApproveRef ? `已超概放行：${row.overApproveRef}` : '已超概放行'}>
        {fmtSignedPct(pct)} · 已超概放行
      </Tag>
    }
    return <Tag c="red" dot title="超预算 10% 红线，需先超概审批放行才可决算">
      {fmtSignedPct(pct)} · 超10%门禁
    </Tag>
  }
  return <Tag c="green" dot>{fmtSignedPct(pct)} · 预算内</Tag>
}

export default function EamOverhaulOps({ sub }) {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('equip.spare.txn') || can('equip.inspect.edit')
  const canApprove = can('equip.inspect.edit') || can('finance.approve')
  const [qs, setQs] = useQS()
  const plants = usePlants()
  const rawTab = qs('tab') || (sub === 'abc' || sub === 'locks' ? sub : 'overhaul')
  const tab = ['overhaul', 'abc', 'locks'].includes(rawTab) ? rawTab : 'overhaul'
  const focusId = Number(qs('id')) || null

  return <>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k === 'overhaul' ? '' : k })}
      items={TABS}
    />
    {tab === 'overhaul' && <OverhaulTab plants={plants} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'abc' && <AbcInventoryTab plants={plants} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'locks' && <SpecialLockTab plants={plants} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
  </>
}

// ============================================================================
// 页签 1：大中小修预算决算管理
// ============================================================================
function OverhaulTab({ plants, canEdit, canApprove, focusId }) {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const repairLevel = qs('repairLevel')
  const status = qs('status')
  const kw = qs('kw')

  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [detailRow, setDetailRow] = useState(null)
  const [budgetRow, setBudgetRow] = useState(null)
  const [overApproveRow, setOverApproveRow] = useState(null)
  const [settleModal, setSettleModal] = useState(null)
  const [gateErr, setGateErr] = useState('')

  const st = useLoad(
    () => biz.get('/t42-eam/overhauls', { plantId, repairLevel, status, kw, page, size: 20 }),
    [plantId, repairLevel, status, kw, page]
  )
  const [run, busy] = useAct()
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? {}

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  const refreshWith = updated => {
    st.reload()
    if (updated && detailRow && detailRow.id === updated.id) {
      setDetailRow(updated)
    }
  }

  const callAction = async (row, suffix, body, okMsg) => {
    setGateErr('')
    try {
      const res = await biz.post(`/t42-eam/overhauls/${row.id}${suffix}`, body ?? {})
      toast.ok(okMsg)
      refreshWith(res)
      return res
    } catch (e) {
      setGateErr(e.message)
      toast.err(e.message)
      return null
    }
  }

  const chartOption = useMemo(() => {
    if (!rows.length) return null
    const sliced = rows.slice(0, 8).reverse()
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['预算金额(元)', '决算金额(元)'] },
      grid: { left: 64, right: 20, top: 36, bottom: 32 },
      xAxis: { type: 'category', data: sliced.map(r => r.orderCode) },
      yAxis: { type: 'value', name: '金额(元)' },
      series: [
        { name: '预算金额(元)', type: 'bar', barMaxWidth: 26, data: sliced.map(r => r.budgetYuan ?? 0) },
        { name: '决算金额(元)', type: 'bar', barMaxWidth: 26, data: sliced.map(r => r.finalAccountYuan ?? 0) },
      ],
    }
  }, [rows])

  return <>
    <div className="biz-alert">
      大中小修严格遵循 <b>草稿 → 已编预算 → 已审批 → 施工中 → 已验收 → 已决算</b> 顺序流转，禁止跳步。
      开工推进至 <b>施工中</b> 时自动校验厂站关联特种设备定检状态，超期直接返 400 锁票拦截；决算超预算 <b>10%</b> 且未取得超概审批放行时，服务端返 400 拦截结算。
    </div>

    {gateErr && <div className="biz-alert biz-err" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12 }}>
      <span>服务端硬门禁拦截：{gateErr}</span>
      <Btn sm onClick={() => setGateErr('')}>关闭</Btn>
    </div>}

    <div className="biz-stats">
      <Stat k="大中小修工程" v={stats.total} unit="项" icon="wrench" tone="blue" />
      <Stat k="施工 / 待决算" v={stats.executing} unit="项" icon="activity" tone="orange" />
      <Stat k="已决算闭环" v={stats.settled} unit="项" icon="checkCircle" tone="green" color="#047857" />
      <Stat k="批复总预算" v={fmtN(stats.totalBudgetYuan, 2)} unit="元" icon="chart" tone="aqua" />
      <Stat k="累计决算额" v={fmtN(stats.totalFinalYuan, 2)} unit="元" icon="clipboard" tone="purple" />
      <Stat k="超10%预警工程" v={stats.overBudgetCount} unit="项" icon="alert"
        tone={Number(stats.overBudgetCount) > 0 ? 'red' : 'green'}
        color={Number(stats.overBudgetCount) > 0 ? '#dc2626' : '#047857'} />
    </div>

    <Card title="大中小修预算 vs 决算对比" sub="近期工程金额偏差监控" icon="chart" style={{ marginBottom: 16 }}>
      <BizChart option={chartOption} height={220} />
    </Card>

    <Card flush title="大中小修预算决算台账" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建维修工程</Btn> : null}>
      <FilterBar right={<Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
        <Select value={repairLevel} onChange={v => pickFilter({ repairLevel: v })} all="全部修别" options={REPAIR_LEVEL_OPTIONS} />
        <Select value={status} onChange={v => pickFilter({ status: v })} all="全部状态" options={OVERHAUL_STATUS_OPTIONS} />
        <Search value={kw} onChange={v => pickFilter({ kw: v })} placeholder="单号/名称/设备/承包商" />
      </FilterBar>
      {!d && st.loading ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无大中小修工程记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建维修工程</Btn> : undefined}
          onRow={row => setDetailRow(row)}
          columns={[
            {
              k: 'orderCode', t: '工程单号 / 厂站', w: 190,
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <a onClick={e => { e.stopPropagation(); setDetailRow(r) }} style={{ fontWeight: 600 }}>{r.orderCode}</a>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'repairLevel', t: '修别', w: 80,
              r: r => <Tag c={r.repairLevel === '大修' ? 'red' : r.repairLevel === '中修' ? 'orange' : 'blue'}>{r.repairLevel}</Tag>,
            },
            {
              k: 'title', t: '工程名称 / 关联设备', w: 220,
              r: r => <div>
                <div style={{ fontWeight: 500 }}>{r.title}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.equipName || '--'} · {r.vendorName || '待定承包商'}</div>
              </div>,
            },
            { k: 'budgetYuan', t: '预算(元)', w: 120, num: true, r: r => fmtMoney(r.budgetYuan) },
            { k: 'finalAccountYuan', t: '决算(元)', w: 120, num: true, r: r => r.finalAccountYuan > 0 || r.status === 'settled' ? fmtMoney(r.finalAccountYuan) : <span className="biz-muted">--</span> },
            { k: 'variancePct', t: '预算偏差%', w: 150, r: r => <VarianceTag row={r} /> },
            {
              k: 'status', t: '状态', w: 100,
              r: r => {
                const meta = OVERHAUL_STATUS_META[r.status] || ['gray', r.status]
                return <Tag c={meta[0]} dot>{meta[1]}</Tag>
              },
            },
            {
              k: 'op', t: '流转操作', fixed: 'right', w: 260,
              r: r => <div style={{ display: 'inline-flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
                <Btn sm onClick={() => setDetailRow(r)}>进度/步骤</Btn>
                {canEdit && r.status === 'draft' && <Btn sm kind="pri" disabled={busy} onClick={() => setBudgetRow(r)}>提交预算</Btn>}
                {canApprove && r.status === 'budgeted' && <Btn sm kind="pri" disabled={busy} onClick={() => callAction(r, '/approve', {}, '预算审批已通过')}>审批</Btn>}
                {canEdit && r.status === 'approved' && <Btn sm kind="pri" disabled={busy} onClick={() => callAction(r, '/start', {}, '已通过特检门禁并开工')}>开工</Btn>}
                {canEdit && r.status === 'executing' && <Btn sm kind="pri" disabled={busy} onClick={() => setSettleModal({ mode: 'accept', row: r })}>竣工验收</Btn>}
                {canApprove && r.status !== 'settled' && !r.overBudgetApproved && (
                  <Btn sm kind="soft" disabled={busy} onClick={() => setOverApproveRow(r)}>超概放行</Btn>
                )}
                {canApprove && r.status === 'accepted' && <Btn sm kind="ok" disabled={busy} onClick={() => setSettleModal({ mode: 'settle', row: r })}>决算结算</Btn>}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {createOpen && (
      <OverhaulCreateModal
        plants={plants}
        defaultPlantId={plantId}
        onClose={() => setCreateOpen(false)}
        onSaved={() => { setCreateOpen(false); st.reload() }}
      />
    )}

    {detailRow && (
      <OverhaulDetailDrawer
        row={detailRow}
        busy={busy}
        canEdit={canEdit}
        canApprove={canApprove}
        onClose={() => setDetailRow(null)}
        onAction={(suffix, body, msg) => callAction(detailRow, suffix, body, msg)}
        onOpenBudget={() => setBudgetRow(detailRow)}
        onOpenOverApprove={() => setOverApproveRow(detailRow)}
        onOpenSettle={mode => setSettleModal({ mode, row: detailRow })}
      />
    )}

    {budgetRow && (
      <OverhaulBudgetModal
        row={budgetRow}
        onClose={() => setBudgetRow(null)}
        onSaved={res => { setBudgetRow(null); refreshWith(res) }}
      />
    )}

    {overApproveRow && (
      <OverhaulOverApproveModal
        row={overApproveRow}
        onClose={() => setOverApproveRow(null)}
        onSaved={res => { setOverApproveRow(null); refreshWith(res) }}
      />
    )}

    {settleModal && (
      <OverhaulSettleModal
        mode={settleModal.mode}
        row={settleModal.row}
        onClose={() => setSettleModal(null)}
        onSaved={res => { setSettleModal(null); refreshWith(res) }}
        onGateError={msg => setGateErr(msg)}
      />
    )}
  </>
}

function OverhaulDetailDrawer({ row, busy, canEdit, canApprove, onClose, onAction, onOpenBudget, onOpenOverApprove, onOpenSettle }) {
  return <Drawer
    title={`${row.orderCode} · ${row.title}`}
    sub={`${row.repairLevel} · ${row.plantName || `厂站#${row.plantId}`}`}
    onClose={onClose}
    width={760}
    footer={<>
      <Btn onClick={onClose}>关闭</Btn>
      {canEdit && row.status === 'draft' && <Btn kind="pri" disabled={busy} onClick={onOpenBudget}>提交预算</Btn>}
      {canApprove && row.status === 'budgeted' && <Btn kind="pri" disabled={busy} onClick={() => onAction('/approve', {}, '预算审批通过')}>审批通过</Btn>}
      {canEdit && row.status === 'approved' && <Btn kind="pri" disabled={busy} onClick={() => onAction('/start', {}, '已通过特种设备检验并开工')}>推进开工</Btn>}
      {canEdit && row.status === 'executing' && <Btn kind="pri" disabled={busy} onClick={() => onOpenSettle('accept')}>竣工验收</Btn>}
      {canApprove && row.status !== 'settled' && !row.overBudgetApproved && <Btn kind="soft" disabled={busy} onClick={onOpenOverApprove}>超概审批放行</Btn>}
      {canApprove && row.status === 'accepted' && <Btn kind="ok" disabled={busy} onClick={() => onOpenSettle('settle')}>决算结算</Btn>}
    </>}
  >
    <Card title="全周期流转状态机" icon="activity" style={{ marginBottom: 14 }}>
      <Steps items={OVERHAUL_STEPS} cur={overhaulStepCur(row.status)} finished={row.status === 'settled'} />
    </Card>
    <div className="biz-stats">
      <Stat k="批复预算" v={fmtN(row.budgetYuan, 2)} unit="元" tone="blue" />
      <Stat k="决算金额" v={row.finalAccountYuan > 0 || row.status === 'settled' ? fmtN(row.finalAccountYuan, 2) : '--'} unit="元" tone="purple" />
      <Stat k="预算偏差" v={row.variancePct == null ? '--' : fmtSignedPct(row.variancePct)}
        tone={row.variancePct != null && row.variancePct > 10 && !row.overBudgetApproved ? 'red' : 'green'} />
    </div>
    <div className="biz-form">
      <Field label="修别"><div>{row.repairLevel}</div></Field>
      <Field label="当前状态"><div>{(OVERHAUL_STATUS_META[row.status]?.[1]) || row.status}</div></Field>
      <Field label="检修设备"><div>{row.equipName || '--'}</div></Field>
      <Field label="委外施工方"><div>{row.vendorName || '--'}</div></Field>
      <Field label="发起人"><div>{row.creator || '--'}</div></Field>
      <Field label="预算审批人"><div>{row.approver || '--'}</div></Field>
      <Field label="超概审批放行"><div>{row.overBudgetApproved ? `已放行（文号：${row.overApproveRef || '--'}）` : '未放行'}</div></Field>
      <Field label="决算时间"><div>{row.settledAt ? fmtT(row.settledAt) : '--'}</div></Field>
    </div>
  </Drawer>
}

function OverhaulCreateModal({ plants, defaultPlantId, onClose, onSaved }) {
  const initialPlant = defaultPlantId || (plants[0] ? String(plants[0].id) : '')
  const [f, setF] = useState({
    plantId: initialPlant,
    repairLevel: '中修',
    title: '',
    equipName: '',
    vendorName: '',
    budgetYuan: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))

  const submit = () => run(async () => {
    const budget = f.budgetYuan === '' ? 0 : toNumOrNull(f.budgetYuan)
    if (!f.plantId || !f.title.trim()) throw new Error('请选择厂站并填写工程名称')
    if (budget == null || budget < 0) throw new Error('预算金额必须为非负数字')
    return biz.post('/t42-eam/overhauls', {
      plantId: Number(f.plantId),
      repairLevel: f.repairLevel,
      title: f.title.trim(),
      equipName: f.equipName.trim(),
      vendorName: f.vendorName.trim(),
      budgetYuan: budget,
    })
  }, '大中小修工程草稿已创建').then(res => { if (res) onSaved(res) })

  return <Modal title="新建大中小修委外工程" onClose={onClose} width={640} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存草稿</Btn></>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => set('plantId', v)} plants={plants} /></Field>
      <Field label="修别" req><Select value={f.repairLevel} onChange={v => set('repairLevel', v)} options={REPAIR_LEVEL_OPTIONS} /></Field>
      <Field label="工程名称" req full><Input value={f.title} onChange={v => set('title', v)} placeholder="例如：二期离心鼓风机大修" /></Field>
      <Field label="关联设备名称" hint="开工时会校验同名或同区域特种设备定检"><Input value={f.equipName} onChange={v => set('equipName', v)} placeholder="例如：臭氧接触氧化压力储罐 #1" /></Field>
      <Field label="委外承包商"><Input value={f.vendorName} onChange={v => set('vendorName', v)} placeholder="例如：华东机电维保公司" /></Field>
      <Field label="预计预算(元)"><Input type="number" value={f.budgetYuan} onChange={v => set('budgetYuan', v)} placeholder="0" /></Field>
    </div>
  </Modal>
}

function OverhaulBudgetModal({ row, onClose, onSaved }) {
  const [budgetYuan, setBudgetYuan] = useState(row.budgetYuan > 0 ? String(row.budgetYuan) : '')
  const [vendorName, setVendorName] = useState(row.vendorName || '')
  const [run, busy] = useAct()

  const submit = () => run(async () => {
    const val = toNumOrNull(budgetYuan)
    if (val == null || val <= 0) throw new Error('预算金额必须大于 0')
    return biz.post(`/t42-eam/overhauls/${row.id}/budget`, {
      budgetYuan: val,
      vendorName: vendorName.trim(),
    })
  }, '工程预算已提交').then(res => { if (res) onSaved(res) })

  return <Modal title="提交工程预算" onClose={onClose} width={480} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交预算</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="工程名称"><div>{row.orderCode} · {row.title}</div></Field>
      <Field label="核定预算金额（元）" req><Input type="number" value={budgetYuan} onChange={setBudgetYuan} /></Field>
      <Field label="委外承包商"><Input value={vendorName} onChange={setVendorName} /></Field>
    </div>
  </Modal>
}

function OverhaulOverApproveModal({ row, onClose, onSaved }) {
  const [refNo, setRefNo] = useState(row.overApproveRef || '')
  const [run, busy] = useAct()

  const submit = () => run(async () => {
    if (!refNo.trim()) throw new Error('请填写超概审批放行文号')
    return biz.post(`/t42-eam/overhauls/${row.id}/overbudget-approve`, { overApproveRef: refNo.trim() })
  }, '超概审批已放行').then(res => { if (res) onSaved(res) })

  return <Modal title="超预算 10% 审批放行" onClose={onClose} width={480} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>确认放行</Btn></>}>
    <div className="biz-form biz-one">
      <div className="biz-alert biz-warn">
        工程 <b>{row.orderCode}</b> 预算为 <b>{fmtMoney(row.budgetYuan)}</b>，超 10% 上限为 <b>{fmtMoney((row.budgetYuan ?? 0) * 1.1)}</b>。
      </div>
      <Field label="超概批复文号" req><Input value={refNo} onChange={setRefNo} placeholder="例如：集团工批〔2026〕12号" /></Field>
    </div>
  </Modal>
}

function OverhaulSettleModal({ mode, row, onClose, onSaved, onGateError }) {
  const isSettle = mode === 'settle'
  const [finalYuan, setFinalYuan] = useState(row.finalAccountYuan > 0 ? String(row.finalAccountYuan) : String(row.budgetYuan ?? ''))
  const [overApproved, setOverApproved] = useState(!!row.overBudgetApproved)
  const [overRef, setOverRef] = useState(row.overApproveRef || '')
  const [busy, setBusy] = useState(false)

  const parsedFinal = toNumOrNull(finalYuan)
  const budget = Number(row.budgetYuan ?? 0)
  const previewPct = parsedFinal != null && budget > 0 ? (parsedFinal - budget) / budget * 100 : null
  const overLimit = parsedFinal != null && budget > 0 && parsedFinal > budget * 1.1 + 1e-6

  const submit = async () => {
    if (parsedFinal == null || parsedFinal < 0) {
      toast.err('请输入合法的决算金额')
      return
    }
    setBusy(true)
    try {
      const url = isSettle ? `/t42-eam/overhauls/${row.id}/settle` : `/t42-eam/overhauls/${row.id}/accept`
      const body = isSettle
        ? { finalAccountYuan: parsedFinal, overBudgetApproved: overApproved, overApproveRef: overRef.trim() }
        : { finalAccountYuan: parsedFinal }
      const res = await biz.post(url, body)
      toast.ok(isSettle ? '决算已完成闭环' : '工程已竣工验收')
      onSaved(res)
    } catch (e) {
      if (onGateError) onGateError(e.message)
      toast.err(e.message)
    } finally {
      setBusy(false)
    }
  }

  return <Modal title={isSettle ? '大中小修决算结算' : '大中小修竣工验收'} onClose={onClose} width={540} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>{isSettle ? '确认决算' : '确认验收'}</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="工程名称"><div>{row.orderCode} · {row.title}（预算 {fmtMoney(budget)}）</div></Field>
      <Field label="决算金额（元）" req><Input type="number" value={finalYuan} onChange={setFinalYuan} /></Field>
      <div className={'biz-alert ' + (overLimit && !overApproved ? 'biz-err' : 'biz-warn')}>
        预览偏差：{previewPct == null ? '--' : fmtSignedPct(previewPct)}。
        {overLimit && !overApproved ? '已超过预算 10% 红线，未勾选超概放行时服务端将返回 400 拦截决算！' : '符合决算预算控制要求。'}
      </div>
      {isSettle && <>
        <Field label="超概放行"><Check checked={overApproved} onChange={setOverApproved}>已取得超概审批放行</Check></Field>
        {overApproved && <Field label="超概批复文号" req><Input value={overRef} onChange={setOverRef} placeholder="例如：集团工批〔2026〕12号" /></Field>}
      </>}
    </div>
  </Modal>
}

// ============================================================================
// 页签 2：备件 ABC 分类盘点调库
// ============================================================================
function AbcInventoryTab({ plants, canEdit, canApprove, focusId }) {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const abcClass = qs('abcClass')
  const status = qs('status')
  const kw = qs('kw')

  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [countRow, setCountRow] = useState(null)

  const st = useLoad(
    () => biz.get('/t42-eam/abc-counts', { plantId, abcClass, status, kw, page, size: 20 }),
    [plantId, abcClass, status, kw, page]
  )
  const [run, busy] = useAct()
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? {}
  const byClass = d?.byClass ?? []

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  const abcChartOption = useMemo(() => {
    if (!byClass.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['账面货值(元)', '实盘货值(元)', '盘盈亏金额(元)'] },
      grid: { left: 68, right: 20, top: 36, bottom: 30 },
      xAxis: { type: 'category', data: byClass.map(x => x.abcClass) },
      yAxis: { type: 'value', name: '金额(元)' },
      series: [
        { name: '账面货值(元)', type: 'bar', barMaxWidth: 28, data: byClass.map(x => x.bookValueYuan ?? 0) },
        { name: '实盘货值(元)', type: 'bar', barMaxWidth: 28, data: byClass.map(x => x.actualValueYuan ?? 0) },
        { name: '盘盈亏金额(元)', type: 'bar', barMaxWidth: 28, data: byClass.map(x => x.diffValueYuan ?? 0) },
      ],
    }
  }, [byClass])

  const applyCount = row => {
    run(() => biz.post(`/t42-eam/abc-counts/${row.id}/apply`, {}), `盘点单 ${row.countCode} 已过账调库`)
      .then(res => { if (res) st.reload() })
  }

  return <>
    <div className="biz-alert">
      备件按价值与关键度实行 <b>A类(核心关键) / B类(常规消耗) / C类(低值易耗)</b> 分级盘点。
      「过账调库」在单个数据库事务内锁定物资台账并原子更新 <b>BizMaterial.Stock</b>，同时写入真实 <b>BizMaterialTxn</b> 流水且禁止重复过账与负实盘调库。
    </div>

    <div className="biz-stats">
      <Stat k="ABC 盘点单总数" v={stats.total} unit="单" icon="clipboard" tone="blue" />
      <Stat k="A类(核心关键)" v={stats.classA} unit="单" icon="alert" tone="red" />
      <Stat k="B类(常规消耗)" v={stats.classB} unit="单" icon="layers" tone="orange" />
      <Stat k="C类(低值易耗)" v={stats.classC} unit="单" icon="box" tone="aqua" />
      <Stat k="已过账调库" v={stats.applied} unit="单" icon="checkCircle" tone="green" color="#047857" />
      <Stat k="累计盘盈亏金额" v={fmtN(stats.totalDiffYuan, 2)} unit="元" icon="chart" tone="purple" />
    </div>

    <Card title="ABC 分类分层盘点货值汇总" sub="按 A/B/C 分层对比账面、实盘与盈亏额" icon="chart" style={{ marginBottom: 16 }}>
      <BizChart option={abcChartOption} height={220} />
    </Card>

    <Card flush title="备件 ABC 盘点调账台账" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建 ABC 盘点单</Btn> : null}>
      <FilterBar right={<Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
        <Select value={abcClass} onChange={v => pickFilter({ abcClass: v })} all="全部 ABC 分类" options={ABC_CLASS_OPTIONS} />
        <Select value={status} onChange={v => pickFilter({ status: v })} all="全部状态" options={ABC_STATUS_OPTIONS} />
        <Search value={kw} onChange={v => pickFilter({ kw: v })} placeholder="盘点单号/备件名称/编码" />
      </FilterBar>
      {!d && st.loading ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无备件 ABC 盘点记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建 ABC 盘点单</Btn> : undefined}
          columns={[
            {
              k: 'countCode', t: '盘点单号 / 厂站', w: 190,
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <b>{r.countCode}</b>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'abcClass', t: 'ABC 分类', w: 135,
              r: r => <Tag c={ABC_CLASS_COLOR[r.abcClass] || 'gray'} dot>{r.abcClass}</Tag>,
            },
            {
              k: 'materialName', t: '备件名称 / 编码', w: 180,
              r: r => <div>
                <div style={{ fontWeight: 500 }}>{r.materialName}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.materialCode || '--'}</div>
              </div>,
            },
            { k: 'bookQty', t: '账面库存', w: 95, num: true, r: r => fmtN(r.bookQty, 2) },
            { k: 'actualQty', t: '实盘数量', w: 95, num: true, r: r => fmtN(r.actualQty, 2) },
            {
              k: 'diffQty', t: '盘盈亏数量', w: 105, num: true,
              r: r => {
                const diff = Number(r.diffQty ?? 0)
                const color = diff > 0 ? '#047857' : diff < 0 ? '#dc2626' : '#64748b'
                return <b style={{ color }}>{diff > 0 ? `+${fmtN(diff, 2)}` : fmtN(diff, 2)}</b>
              },
            },
            { k: 'diffValueYuan', t: '盈亏金额', w: 110, num: true, r: r => fmtMoney(r.diffValueYuan) },
            {
              k: 'status', t: '状态', w: 115,
              r: r => {
                const meta = ABC_STATUS_META[r.status] || ['gray', r.status]
                return <Tag c={meta[0]}>{meta[1]}</Tag>
              },
            },
            {
              k: 'txnId', t: '关联流水', w: 95,
              r: r => r.txnId > 0 ? <Tag c="blue">TXN#{r.txnId}</Tag> : <span className="biz-muted">未过账</span>,
            },
            {
              k: 'op', t: '操作', fixed: 'right', w: 180,
              r: r => r.status === 'applied'
                ? <span className="biz-muted">{r.appliedBy || '已调库'} · {fmtT(r.appliedAt)}</span>
                : (!canEdit && !canApprove)
                  ? <span className="biz-muted">只读</span>
                  : <div style={{ display: 'inline-flex', gap: 6 }}>
                    {canEdit && <Btn sm onClick={() => setCountRow(r)}>录入实盘</Btn>}
                    {canApprove && <Btn sm kind="pri" disabled={busy} onClick={() => applyCount(r)}>过账调库</Btn>}
                  </div>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {createOpen && (
      <AbcCreateModal
        plants={plants}
        defaultPlantId={plantId}
        onClose={() => setCreateOpen(false)}
        onSaved={() => { setCreateOpen(false); st.reload() }}
      />
    )}

    {countRow && (
      <AbcCountModal
        row={countRow}
        onClose={() => setCountRow(null)}
        onSaved={() => { setCountRow(null); st.reload() }}
      />
    )}
  </>
}

function AbcCreateModal({ plants, defaultPlantId, onClose, onSaved }) {
  const initialPlant = defaultPlantId || (plants[0] ? String(plants[0].id) : '')
  const [f, setF] = useState({
    plantId: initialPlant,
    materialId: '',
    abcClass: 'A类(核心关键)',
    actualQty: '',
    reason: '',
  })
  const matLoad = useLoad(() => f.plantId ? biz.get('/t42-eam/materials', { plantId: f.plantId }) : Promise.resolve({ list: [] }), [f.plantId])
  const mats = matLoad.data?.list ?? []
  const selectedMat = mats.find(m => String(m.id) === String(f.materialId))
  const [run, busy] = useAct()
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))

  const submit = () => run(async () => {
    if (!f.plantId || !f.materialId) throw new Error('请选择厂站和备件物资')
    const body = {
      plantId: Number(f.plantId),
      materialId: Number(f.materialId),
      abcClass: f.abcClass,
      reason: f.reason.trim(),
    }
    if (f.actualQty !== '') {
      const q = toNumOrNull(f.actualQty)
      if (q == null || q < 0) throw new Error('实盘数量必须为非负数字')
      body.actualQty = q
    }
    return biz.post('/t42-eam/abc-counts', body)
  }, 'ABC 盘点单已创建').then(res => { if (res) onSaved(res) })

  return <Modal title="新建备件 ABC 盘点单" onClose={onClose} width={580} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>创建盘点单</Btn></>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => { set('plantId', v); set('materialId', '') }} plants={plants} /></Field>
      <Field label="ABC 分类" req><Select value={f.abcClass} onChange={v => set('abcClass', v)} options={ABC_CLASS_OPTIONS} /></Field>
      <Field label="盘点备件物资" req full>
        <Select
          value={f.materialId}
          onChange={v => set('materialId', v)}
          all="请选择厂站备件物资"
          options={mats.map(m => ({ v: String(m.id), n: `${m.code} · ${m.name}（账面 ${fmtN(m.stock, 2)} ${m.unit} / ¥${fmtN(m.price, 2)}）` }))}
        />
      </Field>
      {selectedMat && <Field label="当前账面库存 / 单价" full>
        <div>账面库存 <b>{fmtN(selectedMat.stock, 2)} {selectedMat.unit}</b>，参考单价 <b>{fmtMoney(selectedMat.price)}</b></div>
      </Field>}
      <Field label="实盘数量" hint="留空则建为待盘点草稿"><Input type="number" value={f.actualQty} onChange={v => set('actualQty', v)} /></Field>
      <Field label="盘点差异原因"><Input value={f.reason} onChange={v => set('reason', v)} placeholder="例如：月度循环盘点" /></Field>
    </div>
  </Modal>
}

function AbcCountModal({ row, onClose, onSaved }) {
  const [actualQty, setActualQty] = useState(String(row.actualQty ?? row.bookQty ?? 0))
  const [reason, setReason] = useState(row.reason || '')
  const [run, busy] = useAct()
  const q = toNumOrNull(actualQty)
  const diff = q == null ? null : q - Number(row.bookQty ?? 0)

  const submit = () => run(async () => {
    if (q == null || q < 0) throw new Error('实盘数量必须为非负数字')
    return biz.post(`/t42-eam/abc-counts/${row.id}/count`, { actualQty: q, reason: reason.trim() })
  }, '实盘数量已录入').then(res => { if (res) onSaved(res) })

  return <Modal title={`录入实盘 · ${row.countCode}`} onClose={onClose} width={480} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存实盘</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="备件名称"><div>{row.materialName}（{row.abcClass}）</div></Field>
      <Field label="账面库存"><div><b>{fmtN(row.bookQty, 2)}</b></div></Field>
      <Field label="实盘数量" req><Input type="number" value={actualQty} onChange={setActualQty} /></Field>
      <Field label="预计盘盈亏"><div>{diff == null ? '--' : `${diff > 0 ? '+' : ''}${fmtN(diff, 2)}`}</div></Field>
      <Field label="盘点说明"><Area value={reason} onChange={setReason} placeholder="盘盈或盘亏原因说明" /></Field>
    </div>
  </Modal>
}

// ============================================================================
// 页签 3：特种设备超期锁票联动台账
// ============================================================================
function SpecialLockTab({ plants, canEdit, canApprove, focusId }) {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const status = qs('status')
  const kw = qs('kw')

  const [page, setPage] = useState(1)
  const [testForm, setTestForm] = useState({
    plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
    workArea: '二沉池起重吊装区',
    permitCode: 'PT-PRECHECK-01',
  })
  const [checkResult, setCheckResult] = useState(null)
  const [checking, setChecking] = useState(false)

  const lockLoad = useLoad(
    () => biz.get('/t42-eam/locks', { plantId, status, kw, page, size: 20 }),
    [plantId, status, kw, page]
  )
  const equipLoad = useLoad(
    () => biz.get('/t42-eam/special-equips', { plantId }),
    [plantId]
  )
  const [run, busy] = useAct()

  const d = lockLoad.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? {}
  const equips = equipLoad.data?.list ?? []
  const expiredEquipCount = equipLoad.data?.expiredCount ?? 0

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  const runPrecheck = async () => {
    const pid = testForm.plantId || (plants[0] ? String(plants[0].id) : '')
    if (!pid) {
      toast.err('请先选择检验厂站')
      return
    }
    setChecking(true)
    try {
      const res = await biz.post('/t42-eam/permits/precheck', {
        plantId: Number(pid),
        workArea: testForm.workArea.trim(),
        permitCode: testForm.permitCode.trim(),
      })
      setCheckResult({ ok: true, msg: res.message || '特种设备定检正常，安全放行' })
      toast.ok('特种设备联锁校验通过，允许作业')
    } catch (e) {
      setCheckResult({ ok: false, msg: e.message })
      toast.err(e.message)
      lockLoad.reload()
    } finally {
      setChecking(false)
    }
  }

  const unlockRow = row => {
    run(() => biz.post(`/t42-eam/locks/${row.id}/unlock`, {}), '已复核确认定检有效并解锁')
      .then(res => { if (res) lockLoad.reload() })
  }

  return <>
    <div className="biz-alert">
      特种设备超期锁票联动：系统实时扫描厂站内 <b>t41_eam_special_equips</b> 定检台账，
      一旦存在 <b>status=expired</b> 或超期未检设备且作业区域/设备关键词命中，作业票 Precheck 与大中小修开工均返回 <b>HTTP 400</b> 硬拦截，并落库锁票审计日志。
    </div>

    <div className="biz-stats">
      <Stat k="锁票拦截总计" v={stats.total} unit="次" icon="lock" tone="blue" />
      <Stat k="当前锁定中" v={stats.locked} unit="条" icon="alert" tone={Number(stats.locked) > 0 ? 'red' : 'green'}
        color={Number(stats.locked) > 0 ? '#dc2626' : '#047857'} />
      <Stat k="复检已解锁" v={stats.unlocked} unit="条" icon="checkCircle" tone="green" />
      <Stat k="超期未检特种设备" v={expiredEquipCount} unit="台" icon="shield"
        tone={expiredEquipCount > 0 ? 'red' : 'green'}
        color={expiredEquipCount > 0 ? '#dc2626' : '#047857'} />
    </div>

    <Card title="实时特种设备超期锁票联锁 Precheck 测验" sub="POST /api/biz/t42-eam/permits/precheck" icon="shield" style={{ marginBottom: 16 }}>
      <div className="biz-form biz-three">
        <Field label="检验厂站" req>
          <PlantSelect
            all={false}
            value={testForm.plantId || (plants[0] ? String(plants[0].id) : '')}
            onChange={v => setTestForm(s => ({ ...s, plantId: v }))}
            plants={plants}
          />
        </Field>
        <Field label="作业区域 / 设备关键词" hint="留空将校验整厂全部超期设备">
          <Input value={testForm.workArea} onChange={v => setTestForm(s => ({ ...s, workArea: v }))} placeholder="例如：二沉池起重吊装区 / 臭氧车间" />
        </Field>
        <Field label="关联作业票 / 检修单号">
          <Input value={testForm.permitCode} onChange={v => setTestForm(s => ({ ...s, permitCode: v }))} placeholder="例如：PT-2026-001" />
        </Field>
      </div>
      {(canEdit || canApprove) && <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginTop: 10, flexWrap: 'wrap' }}>
        <Btn kind="pri" icon="shield" loading={checking} onClick={runPrecheck}>执行联锁 Precheck 测验</Btn>
        <span className="biz-muted">提示：若命中超期特种设备，接口将返回 400 并自动追加一条锁票审计日志到下方台账。</span>
      </div>}
      {checkResult && (
        <div className={'biz-alert ' + (checkResult.ok ? 'biz-ok' : 'biz-err')} style={{ marginTop: 12, marginBottom: 0 }}>
          {checkResult.ok ? '放行通过：' : '锁票拦截（HTTP 400）：'}{checkResult.msg}
        </div>
      )}
    </Card>

    <Card flush title="在管特种设备定检状态速览" sub="联动 T41EamSpecialEquip 台账" style={{ marginBottom: 16 }}>
      <Table
        loading={equipLoad.loading}
        rows={equips}
        empty="暂无特种设备台账"
        columns={[
          { k: 'equipCode', t: '设备编号', w: 140 },
          { k: 'equipName', t: '特种设备名称', w: 220 },
          { k: 'specCategory', t: '设备类别', w: 110 },
          { k: 'certNo', t: '使用登记证号', w: 160 },
          { k: 'nextInspectAt', t: '下次定检日期', w: 130, r: r => r.nextInspectAt ? String(r.nextInspectAt).slice(0, 10) : '--' },
          {
            k: 'status', t: '定检状态', w: 110,
            r: r => {
              const meta = SPEC_STATUS_META[r.status] || ['gray', r.status]
              return <Tag c={meta[0]} dot>{meta[1]}</Tag>
            },
          },
        ]}
      />
    </Card>

    <Card flush title="特种设备超期锁票联动审计台账">
      <FilterBar right={<Btn icon="refresh" onClick={() => { lockLoad.reload(); equipLoad.reload() }}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
        <Select value={status} onChange={v => pickFilter({ status: v })} all="全部锁票状态" options={LOCK_STATUS_OPTIONS} />
        <Search value={kw} onChange={v => pickFilter({ kw: v })} placeholder="锁票单号/设备/作业区/票号" />
      </FilterBar>
      {!d && lockLoad.loading ? <Loading st={lockLoad} /> : <>
        <Table
          loading={lockLoad.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无特种设备锁票拦截审计日志"
          columns={[
            {
              k: 'lockCode', t: '锁票单号 / 厂站', w: 190,
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <b>{r.lockCode}</b>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'equipName', t: '关联特种设备', w: 200,
              r: r => <div>
                <div style={{ fontWeight: 500 }}>{r.equipName}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.equipCode}</div>
              </div>,
            },
            { k: 'workArea', t: '触发作业区域', w: 140 },
            { k: 'permitCode', t: '关联票/单号', w: 140, r: r => r.permitCode || '--' },
            { k: 'nextInspectAt', t: '原定检期限', w: 115, r: r => r.nextInspectAt ? String(r.nextInspectAt).slice(0, 10) : '--' },
            { k: 'lockReason', t: '锁票拦截原因', w: 260 },
            { k: 'triggeredAt', t: '触发时间', w: 150, r: r => fmtT(r.triggeredAt) },
            {
              k: 'status', t: '状态', w: 105,
              r: r => <Tag c={r.status === 'locked' ? 'red' : 'green'} dot>{r.statusName || (r.status === 'locked' ? '超期锁票中' : '复检已解锁')}</Tag>,
            },
            {
              k: 'op', t: '操作', fixed: 'right', w: 105,
              r: r => r.status === 'locked'
                ? (canApprove
                  ? <Btn sm kind="pri" disabled={busy} onClick={() => unlockRow(r)}>复核解锁</Btn>
                  : <span className="biz-muted">只读</span>)
                : <span className="biz-muted">已解锁</span>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>
  </>
}
