// T41-04：药剂四维核销与工单领料扣库工作台
//   Tab 1：药剂有效含量折纯与四维对账（期初 + 入库 - 期末 = 账面实耗，有效含量折纯，SCADA 计量偏差比对）
//   Tab 2：危化品双人双锁领用（同人复核 HTTP 400 硬门禁拦截）
//   Tab 3：工单领料扣库与自动补货联动（单事务扣减库存、写流水，低库存自动幂等触发待审采购申请草稿）
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager,
  Modal, Field, Input, Area, Select, PlantSelect, Search, fmtN, fmtT, thisMonth, toast,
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

const CHEM_DEFAULT_CATALOG = [
  { code: 'PAC', name: '聚合氯化铝 PAC', defaultPurityPct: 28 },
  { code: 'PAM', name: '阳离子聚丙烯酰胺 PAM', defaultPurityPct: 90 },
  { code: 'SODIUM_ACETATE', name: '乙酸钠（碳源）', defaultPurityPct: 25 },
  { code: 'NAOCL', name: '次氯酸钠', defaultPurityPct: 10 },
]

const RECONCILE_STATUS_OPTIONS = [
  { v: 'draft', n: '草稿待核销' },
  { v: 'reconciled', n: '已核销确认' },
]

const DUALLOCK_STATUS_OPTIONS = [
  { v: 'pending_lock', n: '待双锁复核' },
  { v: 'issued', n: '已双锁放行' },
  { v: 'rejected', n: '已驳回' },
]

const DUALLOCK_STATUS_COLOR = {
  pending_lock: 'orange',
  issued: 'green',
  rejected: 'red',
}

function fmtNumOrDash(v, digits = 2, unit = '') {
  if (v == null || v === '') return '--'
  const n = Number(v)
  if (!Number.isFinite(n)) return '--'
  return unit ? `${fmtN(n, digits)} ${unit}` : fmtN(n, digits)
}

function fmtSignedPct(v) {
  if (v == null || v === '') return '--'
  const n = Number(v)
  if (!Number.isFinite(n)) return '--'
  return `${n > 0 ? '+' : ''}${fmtN(n, 2)}%`
}

export default function ChemReconcile() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('material.txn') || can('material.purchase.approve')
  const canApprove = can('material.purchase.approve') || can('material.item.edit')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['reconcile', 'duallock', 'wopick'].includes(rawTab) ? rawTab : 'reconcile'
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
      onChange={k => setQs({ tab: k === 'reconcile' ? '' : k })}
      items={[
        { k: 'reconcile', n: '药剂有效含量折纯与四维对账' },
        { k: 'duallock', n: '危化品双人双锁领用' },
        { k: 'wopick', n: '工单领料扣库与自动补货联动' },
      ]}
    />
    {tab === 'reconcile' && <ReconcileTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'duallock' && <DualLockTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'wopick' && <WoPickTab canEdit={canEdit} focusId={focusId} />}
  </>
}

// ============================================================================
// Tab 1：药剂有效含量折纯与四维对账
// ============================================================================
function ReconcileTab({ canEdit, canApprove, focusId }) {
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const periodMonth = qs('periodMonth')
  const chemCode = qs('chemCode')
  const status = qs('status')

  const [page, setPage] = useState(1)
  const [editRow, setEditRow] = useState(null)
  const [confirmRow, setConfirmRow] = useState(null)

  const st = useLoad(
    () => biz.get('/t41-sludge-chem/chem-reconciles', { plantId, periodMonth, chemCode, status, page, size: 20 }),
    [plantId, periodMonth, chemCode, status, page]
  )
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? null
  const catalog = d?.chemCatalog?.length ? d.chemCatalog : CHEM_DEFAULT_CATALOG

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  return <>
    {stats && <div className="biz-stats">
      <Stat k="对账记录总数" icon="file" tone="blue" v={stats.total} unit="条"
        sub={`已核销 ${stats.reconciled ?? '--'} 条 · 待核销 ${stats.draft ?? '--'} 条`} />
      <Stat k="累计账面实耗" icon="layers" tone="aqua" v={fmtNumOrDash(stats.totalBookKg, 0)} unit="kg"
        sub="期初 + 入库 − 期末" />
      <Stat k="累计有效折纯消耗" icon="activity" tone="purple" v={fmtNumOrDash(stats.totalPureKg, 0)} unit="kg"
        sub="按 PAC/PAM/乙酸钠/次氯酸钠含量折纯" />
      <Stat k="账实/SCADA 偏差>5%" icon="alert" tone={stats.varianceWarn > 0 ? 'red' : 'green'}
        v={stats.varianceWarn} unit="条" color={stats.varianceWarn > 0 ? '#dc2626' : '#16a34a'}
        sub="超 5% 核销须附差异核查结论" />
    </div>}

    <div className="biz-alert">
      四维核销口径：账面实耗 = 期初库存 + 本期入库 − 期末盘点；有效折纯量 = 账面实耗 × 有效成分含量%；
      账实偏差率 = (账面实耗 − SCADA 计量消耗) ÷ SCADA 计量消耗 × 100%。SCADA 缺测显示为「--」，严禁以 0 伪造计量值。
    </div>

    <Card flush title="药剂有效含量折纯与四维对账台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
      <Input type="month" value={periodMonth} onChange={v => pickFilter({ periodMonth: v })} style={{ width: 150 }} title="按月份筛选" />
      <Select value={chemCode} onChange={v => pickFilter({ chemCode: v })} all="全部药剂"
        options={catalog.map(c => ({ v: c.code, n: `${c.name} (${c.defaultPurityPct}%)` }))} />
      <Select value={status} onChange={v => pickFilter({ status: v })} all="全部状态" options={RECONCILE_STATUS_OPTIONS} />
      <Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>
      {canEdit && <Btn kind="pri" icon="plus" onClick={() => setEditRow({})}>新建四维对账</Btn>}
    </>}>
      {!d && st.loading ? <Loading st={st} /> : st.error && !d ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => [r.varianceWarn && r.status !== 'reconciled' && 'biz-row-over', focusId > 0 && Number(r.id) === focusId && 'biz-row-on'].filter(Boolean).join(' ') || undefined}
          empty="暂无药剂四维对账记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setEditRow({})}>新建四维对账</Btn> : undefined}
          columns={[
            {
              k: 'periodMonth', t: '账期 / 厂站',
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <b>{r.periodMonth}</b>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'chemName', t: '药剂与有效含量',
              r: r => <div>
                <div><b>{r.chemName}</b> <Tag c="blue">{r.chemCode}</Tag></div>
                <div className="biz-muted" style={{ fontSize: 12 }}>有效成分含量：{fmtNumOrDash(r.purityPct, 1, '%')}</div>
              </div>,
            },
            {
              k: 'stocks', t: '期初 / 入库 / 期末 (kg)', num: true,
              r: r => <div>
                <div>期初 {fmtNumOrDash(r.beginStockKg, 0)} · 入库 +{fmtNumOrDash(r.inStockKg, 0)}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>期末盘点 {fmtNumOrDash(r.endStockKg, 0)}</div>
              </div>,
            },
            {
              k: 'bookUsedKg', t: '账面实耗 (kg)', num: true,
              r: r => <b>{fmtNumOrDash(r.bookUsedKg, 2)}</b>,
            },
            {
              k: 'pureUsedKg', t: '折纯消耗 (kg)', num: true,
              r: r => <b style={{ color: '#2563eb' }}>{fmtNumOrDash(r.pureUsedKg, 2)}</b>,
            },
            {
              k: 'scadaMeterKg', t: 'SCADA 计量 (kg)', num: true,
              r: r => r.scadaMeterKg == null ? <span className="biz-muted">--（未接入）</span> : fmtNumOrDash(r.scadaMeterKg, 2),
            },
            {
              k: 'variancePct', t: '账实偏差率',
              r: r => r.variancePct == null
                ? <span className="biz-muted">--</span>
                : <Tag c={r.varianceWarn ? 'red' : 'green'} dot>{fmtSignedPct(r.variancePct)}</Tag>,
            },
            {
              k: 'status', t: '状态 / 核销人',
              r: r => <div>
                <Tag c={r.status === 'reconciled' ? 'green' : 'orange'}>{r.statusName || r.status}</Tag>
                {r.reconciler && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>核销：{r.reconciler}</div>}
              </div>,
            },
            {
              k: 'op', t: '操作', fixed: 'right',
              r: r => r.status === 'reconciled'
                ? <span className="biz-muted" title={r.conclusion}>{r.conclusion ? '已核销' : '已完成'}</span>
                : (!canEdit && !canApprove)
                  ? <span className="biz-muted">只读</span>
                  : <div style={{ display: 'inline-flex', gap: 6 }}>
                    {canEdit && <Btn sm onClick={() => setEditRow(r)}>编辑</Btn>}
                    {canApprove && <Btn sm kind="pri" onClick={() => setConfirmRow(r)}>确认核销</Btn>}
                  </div>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {editRow && (
      <ReconcileEditModal
        row={editRow}
        plants={plants}
        catalog={catalog}
        defaultPlantId={plantId}
        onClose={() => setEditRow(null)}
        onSaved={() => { setEditRow(null); st.reload() }}
      />
    )}

    {confirmRow && (
      <ReconcileConfirmModal
        row={confirmRow}
        onClose={() => setConfirmRow(null)}
        onSaved={() => { setConfirmRow(null); st.reload() }}
      />
    )}
  </>
}

function ReconcileEditModal({ row, plants, catalog, defaultPlantId, onClose, onSaved }) {
  const isEdit = Boolean(row.id)
  const initialPlant = row.plantId ? String(row.plantId) : (defaultPlantId || (plants[0] ? String(plants[0].id) : ''))
  const [f, setF] = useState({
    plantId: initialPlant,
    periodMonth: row.periodMonth || thisMonth(),
    chemCode: row.chemCode || 'PAC',
    purityPct: row.purityPct != null ? String(row.purityPct) : '28',
    beginStockKg: row.beginStockKg != null ? String(row.beginStockKg) : '',
    inStockKg: row.inStockKg != null ? String(row.inStockKg) : '',
    endStockKg: row.endStockKg != null ? String(row.endStockKg) : '',
    scadaMeterKg: row.scadaMeterKg != null ? String(row.scadaMeterKg) : '',
    conclusion: row.conclusion || '',
  })
  const [run, busy] = useAct()

  const setField = k => v => setF(prev => ({ ...prev, [k]: v }))
  const onChemChange = code => {
    const spec = catalog.find(x => x.code === code)
    setF(prev => ({
      ...prev,
      chemCode: code,
      purityPct: spec ? String(spec.defaultPurityPct) : prev.purityPct,
    }))
  }

  const preview = useMemo(() => {
    const b = Number(f.beginStockKg)
    const i = Number(f.inStockKg)
    const e = Number(f.endStockKg)
    const p = Number(f.purityPct)
    if (!Number.isFinite(b) || !Number.isFinite(i) || !Number.isFinite(e) || f.beginStockKg === '' || f.inStockKg === '' || f.endStockKg === '') {
      return { book: null, pure: null, variance: null }
    }
    const book = b + i - e
    const pure = Number.isFinite(p) && p > 0 ? book * p / 100 : null
    const scada = f.scadaMeterKg === '' ? NaN : Number(f.scadaMeterKg)
    const variance = Number.isFinite(scada) && scada > 0 ? (book - scada) / scada * 100 : null
    return { book, pure, variance }
  }, [f.beginStockKg, f.inStockKg, f.endStockKg, f.purityPct, f.scadaMeterKg])

  const submit = () => {
    const scadaTrim = String(f.scadaMeterKg).trim()
    const payload = {
      plantId: Number(f.plantId),
      periodMonth: f.periodMonth,
      chemCode: f.chemCode,
      purityPct: Number(f.purityPct),
      beginStockKg: Number(f.beginStockKg),
      inStockKg: Number(f.inStockKg),
      endStockKg: Number(f.endStockKg),
      scadaMeterKg: scadaTrim === '' ? null : Number(scadaTrim),
      conclusion: f.conclusion.trim(),
    }
    const req = isEdit
      ? () => biz.put(`/t41-sludge-chem/chem-reconciles/${row.id}`, payload)
      : () => biz.post('/t41-sludge-chem/chem-reconciles', payload)
    run(req, isEdit ? '对账草稿已更新' : '药剂四维对账已保存').then(res => { if (res) onSaved() })
  }

  return (
    <Modal
      title={isEdit ? `编辑药剂对账 · ${row.chemName}` : '新建药剂有效含量折纯与四维对账'}
      onClose={onClose}
      width={600}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>保存草稿</Btn>
      </>}
    >
      <div className="biz-form">
        {!isEdit && <>
          <Field label="所属厂站" req>
            <PlantSelect value={f.plantId} onChange={setField('plantId')} all={false} plants={plants} />
          </Field>
          <Field label="核销月份" req>
            <Input type="month" value={f.periodMonth} onChange={setField('periodMonth')} />
          </Field>
          <Field label="药剂品种" req>
            <Select value={f.chemCode} onChange={onChemChange}
              options={catalog.map(c => ({ v: c.code, n: `${c.name}（默认 ${c.defaultPurityPct}%）` }))} />
          </Field>
        </>}
        <Field label="有效成分含量 (%)" req hint="如 PAC 28% / NaOCl 10% / 乙酸钠 25%">
          <Input type="number" step="0.1" value={f.purityPct} onChange={setField('purityPct')} />
        </Field>
        <Field label="期初库存 (kg)" req>
          <Input type="number" step="0.01" value={f.beginStockKg} onChange={setField('beginStockKg')} placeholder="期初盘点重量" />
        </Field>
        <Field label="本期入库 (kg)" req>
          <Input type="number" step="0.01" value={f.inStockKg} onChange={setField('inStockKg')} placeholder="本期到货入库量" />
        </Field>
        <Field label="期末盘点库存 (kg)" req>
          <Input type="number" step="0.01" value={f.endStockKg} onChange={setField('endStockKg')} placeholder="期末实盘重量" />
        </Field>
        <Field label="SCADA 计量消耗 (kg)" hint="未接入时留空，不伪造 0">
          <Input type="number" step="0.01" value={f.scadaMeterKg} onChange={setField('scadaMeterKg')} placeholder="选填：加药泵流量计累计" />
        </Field>
        <Field label="四维折算预览" full>
          <div className="biz-alert" style={{ margin: 0, padding: '8px 10px' }}>
            账面实耗：<b>{preview.book == null ? '--' : `${fmtN(preview.book, 2)} kg`}</b> ·
            有效折纯：<b>{preview.pure == null ? '--' : `${fmtN(preview.pure, 2)} kg`}</b> ·
            SCADA 偏差：<b>{preview.variance == null ? '--' : fmtSignedPct(preview.variance)}</b>
          </div>
        </Field>
        <Field label="核查说明" full>
          <Area rows={2} value={f.conclusion} onChange={setField('conclusion')} placeholder="选填：投加波动或流量计校核情况" />
        </Field>
      </div>
    </Modal>
  )
}

function ReconcileConfirmModal({ row, onClose, onSaved }) {
  const [conclusion, setConclusion] = useState(row.conclusion || '')
  const [run, busy] = useAct()

  const submit = () => {
    run(
      () => biz.post(`/t41-sludge-chem/chem-reconciles/${row.id}/confirm`, { conclusion: conclusion.trim() }),
      `${row.chemName}（${row.periodMonth}）已完成核销确认`
    ).then(res => { if (res) onSaved() })
  }

  return (
    <Modal
      title={`确认核销 · ${row.chemName}（${row.periodMonth}）`}
      onClose={onClose}
      width={520}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>确认核销归档</Btn>
      </>}
    >
      <div className={'biz-alert' + (row.varianceWarn ? ' biz-err' : '')} style={{ marginBottom: 12 }}>
        账面实耗 <b>{fmtNumOrDash(row.bookUsedKg, 2, 'kg')}</b>，折纯消耗 <b>{fmtNumOrDash(row.pureUsedKg, 2, 'kg')}</b>，
        SCADA 计量 <b>{row.scadaMeterKg == null ? '未接入' : fmtNumOrDash(row.scadaMeterKg, 2, 'kg')}</b>，
        账实偏差 <b>{fmtSignedPct(row.variancePct)}</b>。
        {row.varianceWarn ? ' 当前偏差超过 ±5%，核销必须填写差异核查结论。' : ''}
      </div>
      <Field label="核销结论" req={row.varianceWarn} full>
        <Area rows={3} value={conclusion} onChange={setConclusion} placeholder="填写核销确认结论或偏差原因分析" />
      </Field>
    </Modal>
  )
}

// ============================================================================
// Tab 2：危化品双人双锁领用
// ============================================================================
function DualLockTab({ canEdit, canApprove, focusId }) {
  const { me } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const status = qs('dlStatus')
  const kw = qs('dlKw')

  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [reviewRow, setReviewRow] = useState(null)
  const [gateError, setGateError] = useState('')

  const st = useLoad(
    () => biz.get('/t41-sludge-chem/dual-locks', { plantId, status, kw, page, size: 20 }),
    [plantId, status, kw, page]
  )
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? null
  const currentActor = me?.user?.name || me?.user?.username || '当前登录用户'

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  return <>
    {stats && <div className="biz-stats">
      <Stat k="领用申请总数" icon="shield" tone="blue" v={stats.total} unit="单" />
      <Stat k="待第二人双锁复核" icon="clock" tone={stats.pending > 0 ? 'orange' : 'green'}
        v={stats.pending} unit="单" color={stats.pending > 0 ? '#d97706' : '#16a34a'}
        onClick={() => pickFilter({ dlStatus: status === 'pending_lock' ? '' : 'pending_lock' })} />
      <Stat k="已双锁放行" icon="checkCircle" tone="green" v={stats.issued} unit="单" color="#16a34a" />
      <Stat k="已驳回" icon="xCircle" tone="red" v={stats.rejected} unit="单" />
      <Stat k="累计双锁放行量" icon="layers" tone="purple" v={fmtNumOrDash(stats.issuedQtyKg, 1)} unit="kg" />
    </div>}

    <div className="biz-alert">
      危化品双人双锁硬门禁：出库必须由「申领人」与「复核放行人」两人独立确认；若复核放行人（当前账号：<b>{currentActor}</b>）与申领人为同一人，
      服务端直接返回 <b>HTTP 400</b> 拒绝放行。
    </div>

    {gateError && <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
      <span>双人双锁硬门禁拦截：{gateError}</span>
      <Btn sm onClick={() => setGateError('')}>关闭</Btn>
    </div>}

    <Card flush title="危化品双人双锁领用台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
      <Select value={status} onChange={v => pickFilter({ dlStatus: v })} all="全部状态" options={DUALLOCK_STATUS_OPTIONS} />
      <Search value={kw} onChange={v => pickFilter({ dlKw: v })} placeholder="单号/危化品/申领人/复核人" />
      <Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>
      {canEdit && <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>发起危化品领用</Btn>}
    </>}>
      {!d && st.loading ? <Loading st={st} /> : st.error && !d ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无危化品双人双锁领用记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>发起危化品领用</Btn> : undefined}
          columns={[
            {
              k: 'lockNo', t: '双锁领用单号 / 厂站',
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <b>{r.lockNo}</b>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'chemName', t: '危化品 / 关联物资',
              r: r => <div>
                <b>{r.chemName}</b>
                {r.materialName && r.materialName !== r.chemName && (
                  <div className="biz-muted" style={{ fontSize: 12 }}>{r.materialName}</div>
                )}
              </div>,
            },
            { k: 'quantityKg', t: '领用数量 (kg)', num: true, r: r => <b>{fmtNumOrDash(r.quantityKg, 2)}</b> },
            { k: 'purpose', t: '领用用途' },
            { k: 'applicant', t: '第一人（申领人）' },
            {
              k: 'coLocker', t: '第二人（双锁复核）',
              r: r => r.coLocker
                ? <div><div>{r.coLocker}</div><div className="biz-muted" style={{ fontSize: 11 }}>{fmtT(r.issuedAt)}</div></div>
                : <span className="biz-muted">待第二人复核</span>,
            },
            {
              k: 'status', t: '状态',
              r: r => <div>
                <Tag c={DUALLOCK_STATUS_COLOR[r.status] || 'gray'} dot>{r.statusName || r.status}</Tag>
                {r.rejectReason && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>驳回：{r.rejectReason}</div>}
              </div>,
            },
            {
              k: 'op', t: '操作', fixed: 'right',
              r: r => r.status === 'pending_lock'
                ? (canApprove
                  ? <Btn sm kind="pri" onClick={() => { setGateError(''); setReviewRow(r) }}>双锁复核</Btn>
                  : <span className="biz-muted">只读</span>)
                : <span className="biz-muted">已完结</span>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {creating && (
      <DualLockCreateModal
        plants={plants}
        defaultPlantId={plantId}
        onClose={() => setCreating(false)}
        onSaved={() => { setCreating(false); st.reload() }}
      />
    )}

    {reviewRow && (
      <DualLockReviewModal
        row={reviewRow}
        currentActor={currentActor}
        onClose={() => setReviewRow(null)}
        onGateError={msg => setGateError(msg)}
        onSaved={() => { setReviewRow(null); setGateError(''); st.reload() }}
      />
    )}
  </>
}

function DualLockCreateModal({ plants, defaultPlantId, onClose, onSaved }) {
  const initialPlant = defaultPlantId || (plants[0] ? String(plants[0].id) : '')
  const [f, setF] = useState({
    plantId: initialPlant,
    chemName: '次氯酸钠（有效氯 10%）',
    quantityKg: '',
    purpose: '',
  })
  const [run, busy] = useAct()
  const setField = k => v => setF(prev => ({ ...prev, [k]: v }))

  const submit = () => {
    run(
      () => biz.post('/t41-sludge-chem/dual-locks', {
        plantId: Number(f.plantId),
        chemName: f.chemName.trim(),
        quantityKg: Number(f.quantityKg),
        purpose: f.purpose.trim(),
      }),
      '危化品双人双锁申请已提交，等待第二人复核放行'
    ).then(res => { if (res) onSaved() })
  }

  return (
    <Modal
      title="发起危化品双人双锁领用申请"
      onClose={onClose}
      width={520}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>提交申请（第一锁）</Btn>
      </>}
    >
      <div className="biz-form">
        <Field label="所属厂站" req full>
          <PlantSelect value={f.plantId} onChange={setField('plantId')} all={false} plants={plants} />
        </Field>
        <Field label="危化品名称" req full>
          <Input value={f.chemName} onChange={setField('chemName')} placeholder="例如 次氯酸钠 / 浓硫酸 / 盐酸" />
        </Field>
        <Field label="申请领用数量 (kg)" req full>
          <Input type="number" step="0.01" value={f.quantityKg} onChange={setField('quantityKg')} placeholder="输入大于 0 的数量" />
        </Field>
        <Field label="领用用途与作业位置" req full>
          <Area rows={3} value={f.purpose} onChange={setField('purpose')} placeholder="例如 消毒间加药储罐补液 / 化验室 COD 消解配置" />
        </Field>
      </div>
    </Modal>
  )
}

function DualLockReviewModal({ row, currentActor, onClose, onGateError, onSaved }) {
  const [rejectReason, setRejectReason] = useState('')
  const [busy, setBusy] = useState(false)

  const submitAction = async action => {
    if (busy) return
    setBusy(true)
    try {
      await biz.post(`/t41-sludge-chem/dual-locks/${row.id}/co-lock`, {
        action,
        rejectReason: rejectReason.trim(),
      })
      toast.ok(action === 'issue' ? `双锁单 ${row.lockNo} 已由 ${currentActor} 复核放行` : `双锁单 ${row.lockNo} 已驳回`)
      onSaved()
    } catch (e) {
      onGateError(e.message)
      toast.err(e.message)
    } finally {
      setBusy(false)
    }
  }

  const samePersonHint = row.applicant && currentActor && row.applicant.trim() === currentActor.trim()

  return (
    <Modal
      title={`危化品双人双锁复核 · ${row.lockNo}`}
      onClose={onClose}
      width={540}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="danger" loading={busy} disabled={!rejectReason.trim()} onClick={() => submitAction('reject')}>驳回申请</Btn>
        <Btn kind="ok" loading={busy} onClick={() => submitAction('issue')}>确认第二锁放行</Btn>
      </>}
    >
      <div className={'biz-alert' + (samePersonHint ? ' biz-err' : '')} style={{ marginBottom: 12 }}>
        危化品：<b>{row.chemName}</b> · 数量：<b>{fmtNumOrDash(row.quantityKg, 2, 'kg')}</b><br />
        第一人（申领人）：<b>{row.applicant}</b> · 当前复核人：<b>{currentActor}</b>
        {samePersonHint && <div style={{ marginTop: 6 }}>提示：当前账号与申领人同名，点击放行将触发服务端 HTTP 400 双人双锁硬门禁拦截。</div>}
      </div>
      <Field label="驳回原因（仅驳回时必填）" full>
        <Area rows={3} value={rejectReason} onChange={setRejectReason} placeholder="如需驳回，请填写原因；放行可留空" />
      </Field>
    </Modal>
  )
}

// ============================================================================
// Tab 3：工单领料扣库与自动补货联动
// ============================================================================
function WoPickTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const kw = qs('pkKw')

  const [page, setPage] = useState(1)
  const [picking, setPicking] = useState(false)
  const [lastResult, setLastResult] = useState(null)
  const [pickError, setPickError] = useState('')

  const st = useLoad(
    () => biz.get('/t41-sludge-chem/wo-picks', { plantId, kw, page, size: 20 }),
    [plantId, kw, page]
  )
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? null

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  return <>
    {stats && <div className="biz-stats">
      <Stat k="工单领料累计次数" icon="wrench" tone="blue" v={stats.total} unit="次" />
      <Stat k="触发自动采购草稿" icon="file" tone="purple" v={stats.autoPrCount} unit="单"
        sub="低于安全库存自动幂等触发" />
      <Stat k="当前低库存预警物资" icon="alert" tone={stats.lowStockMat > 0 ? 'red' : 'green'}
        v={stats.lowStockMat} unit="项" color={stats.lowStockMat > 0 ? '#dc2626' : '#16a34a'} />
    </div>}

    <div className="biz-alert">
      单事务扣库与补货联动：提交工单领料后，服务端在单个数据库事务内原子扣减物资库存并写入出库流水；
      若库存不足直接返回 <b>HTTP 400</b> 回滚；若扣减后库存低于安全库存红线，则自动幂等生成一条待审采购申请单并回显单号。
    </div>

    {lastResult && (
      <div className="biz-alert" style={{
        background: lastResult.lowStock ? '#fffbeb' : '#ecfdf5',
        borderColor: lastResult.lowStock ? '#fcd34d' : '#86efac',
        color: '#0f172a',
        display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap',
      }}>
        <div>
          <b>领料扣库成功：</b>领料单 <b>{lastResult.pick?.pickNo}</b> · 关联工单 <b>{lastResult.pick?.workOrderCode}</b> ·
          出库流水 #{lastResult.txn?.id} · 变动后库存 <b>{fmtNumOrDash(lastResult.stockAfter, 2, lastResult.pick?.unit || '')}</b>
          （安全库存 {fmtNumOrDash(lastResult.safeStock, 2, lastResult.pick?.unit || '')}）。
          {lastResult.lowStock && lastResult.purchaseReqCode && (
            <span style={{ marginLeft: 8 }}>
              <Tag c={lastResult.purchaseAutoCreated ? 'orange' : 'blue'} dot>
                {lastResult.purchaseAutoCreated
                  ? `已自动生成待审采购申请单：${lastResult.purchaseReqCode}`
                  : `已关联既有待审采购申请单（幂等防重）：${lastResult.purchaseReqCode}`}
              </Tag>
            </span>
          )}
        </div>
        <Btn sm onClick={() => setLastResult(null)}>收起提示</Btn>
      </div>
    )}

    {pickError && (
      <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
        <span>领料扣库拦截（HTTP 400）：{pickError}</span>
        <Btn sm onClick={() => setPickError('')}>关闭</Btn>
      </div>
    )}

    <Card flush title="工单领料扣库与自动补货明细" ext={<>
      <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
      <Search value={kw} onChange={v => pickFilter({ pkKw: v })} placeholder="领料单/工单号/物资/采购单号" />
      <Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>
      {canEdit && <Btn kind="pri" icon="plus" onClick={() => { setPickError(''); setPicking(true) }}>发起工单领料扣库</Btn>}
    </>}>
      {!d && st.loading ? <Loading st={st} /> : st.error && !d ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => [r.safeStock > 0 && r.stockAfter < r.safeStock && 'biz-row-over', focusId > 0 && Number(r.id) === focusId && 'biz-row-on'].filter(Boolean).join(' ') || undefined}
          empty="暂无工单领料扣库记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setPicking(true)}>发起工单领料扣库</Btn> : undefined}
          columns={[
            {
              k: 'pickNo', t: '领料单号 / 厂站',
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <b>{r.pickNo}</b>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'workOrderCode', t: '关联工单',
              r: r => <div>
                <b>{r.workOrderCode || '--'}</b>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.workOrderTitle || '--'}</div>
              </div>,
            },
            { k: 'materialName', t: '领用物资' },
            {
              k: 'qty', t: '本次领料', num: true,
              r: r => <b>{fmtNumOrDash(r.qty, 2, r.unit || '')}</b>,
            },
            {
              k: 'stockAfter', t: '扣库后余量 / 安全线', num: true,
              r: r => {
                const isLow = r.safeStock > 0 && r.stockAfter < r.safeStock
                return <div>
                  <span className={isLow ? 'biz-over' : ''}><b>{fmtNumOrDash(r.stockAfter, 2, r.unit || '')}</b></span>
                  <div className="biz-muted" style={{ fontSize: 12 }}>安全线 {fmtNumOrDash(r.safeStock, 2, r.unit || '')}</div>
                </div>
              },
            },
            {
              k: 'txnId', t: '出库流水 ID', num: true,
              r: r => r.txnId > 0 ? `#${r.txnId}` : <span className="biz-muted">--</span>,
            },
            {
              k: 'purchaseReqCode', t: '自动联动采购单',
              r: r => r.purchaseReqCode
                ? <Tag c="orange" dot>{r.purchaseReqCode}</Tag>
                : <span className="biz-muted">未触发</span>,
            },
            {
              k: 'picker', t: '领料人 / 时间',
              r: r => <div>
                <div>{r.picker || '--'}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{fmtT(r.pickedAt)}</div>
              </div>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {picking && (
      <WoPickCreateModal
        plants={plants}
        defaultPlantId={plantId}
        onClose={() => setPicking(false)}
        onError={msg => setPickError(msg)}
        onSaved={res => {
          setPicking(false)
          setPickError('')
          setLastResult(res)
          st.reload()
        }}
      />
    )}
  </>
}

function WoPickCreateModal({ plants, defaultPlantId, onClose, onError, onSaved }) {
  const initialPlant = defaultPlantId || (plants[0] ? String(plants[0].id) : '')
  const [selPlant, setSelPlant] = useState(initialPlant)
  const [workOrderId, setWorkOrderId] = useState('')
  const [materialId, setMaterialId] = useState('')
  const [qty, setQty] = useState('')
  const [remark, setRemark] = useState('')
  const [busy, setBusy] = useState(false)

  const optSt = useLoad(
    () => biz.get('/t41-sludge-chem/wo-picks/options', { plantId: selPlant }),
    [selPlant]
  )
  const workOrders = optSt.data?.workOrders ?? []
  const materials = optSt.data?.materials ?? []
  const selectedMat = materials.find(m => String(m.id) === String(materialId)) || null

  const submit = async () => {
    if (busy) return
    setBusy(true)
    try {
      const res = await biz.post('/t41-sludge-chem/wo-picks', {
        workOrderId: Number(workOrderId),
        materialId: Number(materialId),
        qty: Number(qty),
        remark: remark.trim(),
      })
      if (res?.lowStock && res?.purchaseReqCode) {
        toast.ok(`领料扣库完成，已联动待审采购单 ${res.purchaseReqCode}`)
      } else {
        toast.ok('工单领料扣库成功')
      }
      onSaved(res)
    } catch (e) {
      onError(e.message)
      toast.err(e.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title="工单领料实时扣库"
      onClose={onClose}
      width={580}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} disabled={!workOrderId || !materialId || !qty} onClick={submit}>确认领料并扣库</Btn>
      </>}
    >
      <div className="biz-form">
        <Field label="所属厂站" req full>
          <PlantSelect
            value={selPlant}
            onChange={v => { setSelPlant(v); setWorkOrderId(''); setMaterialId('') }}
            all={false}
            plants={plants}
          />
        </Field>
        <Field label="关联工单" req full>
          <Select
            value={workOrderId}
            onChange={setWorkOrderId}
            all={optSt.loading ? '正在加载工单…' : '请选择工单'}
            options={workOrders.map(w => ({ v: String(w.id), n: `${w.code} · ${w.title}（${w.status}）` }))}
          />
        </Field>
        <Field label="领用物资" req full>
          <Select
            value={materialId}
            onChange={setMaterialId}
            all={optSt.loading ? '正在加载物资…' : '请选择物资'}
            options={materials.map(m => ({
              v: String(m.id),
              n: `${m.code} · ${m.name}（现存 ${fmtN(m.stock, 2)} / 安全 ${fmtN(m.safeStock, 2)} ${m.unit}）`,
            }))}
          />
        </Field>
        {selectedMat && (
          <Field label="当前库存状态" full>
            <div className={'biz-alert' + (selectedMat.warn ? ' biz-err' : '')} style={{ margin: 0, padding: '8px 10px' }}>
              当前可用库存：<b>{fmtNumOrDash(selectedMat.stock, 2, selectedMat.unit)}</b> ·
              安全库存红线：<b>{fmtNumOrDash(selectedMat.safeStock, 2, selectedMat.unit)}</b> ·
              参考单价：<b>¥ {fmtNumOrDash(selectedMat.price, 2)}</b>
              {qty !== '' && Number.isFinite(Number(qty)) && Number(qty) > 0 && (
                <div style={{ marginTop: 4 }}>
                  预计扣减后库存：<b>{fmtN(Number(selectedMat.stock) - Number(qty), 2)} {selectedMat.unit}</b>
                  {Number(qty) > Number(selectedMat.stock)
                    ? '（库存不足，提交将被服务端 HTTP 400 拦截）'
                    : (selectedMat.safeStock > 0 && Number(selectedMat.stock) - Number(qty) < selectedMat.safeStock
                      ? '（低于安全库存，提交后将自动幂等触发待审采购申请草稿）'
                      : '（库存充裕）')}
                </div>
              )}
            </div>
          </Field>
        )}
        <Field label={`领料数量${selectedMat ? ` (${selectedMat.unit})` : ''}`} req full>
          <Input type="number" step="0.01" value={qty} onChange={setQty} placeholder="输入大于 0 的领料数量" />
        </Field>
        <Field label="领料备注" full>
          <Area rows={2} value={remark} onChange={setRemark} placeholder="选填：维修部位或换件说明" />
        </Field>
      </div>
    </Modal>
  )
}
