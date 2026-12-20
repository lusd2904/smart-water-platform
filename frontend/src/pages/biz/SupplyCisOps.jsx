// T42-01 供水 CIS 营业、96xxx 客服热线与报装接水业扩闭环
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager,
  Drawer, Modal, Field, Input, Area, Select, Check, PlantSelect, Search, FilterBar,
  Steps, Stars, BizChart, toast, fmtN, fmtT, thisMonth,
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

const PAGE_SIZE = 20

const CUST_TYPES = ['居民', '商业', '工业', '市政']
const ACCT_STATUS = {
  normal: ['green', '正常供水'],
  arrears: ['red', '欠费预警'],
  suspended: ['gray', '停水停供'],
}

const READ_STATUS = {
  draft: ['blue', '待出账'],
  pending_verify: ['red', '待人工复核'],
  verified: ['purple', '已复核待出账'],
  billed: ['green', '已出账'],
}

const INSTALL_STEPS = [
  { k: 'applied', n: '受理登记' },
  { k: 'surveyed', n: '现场勘察' },
  { k: 'budgeted', n: '工程预算' },
  { k: 'contracted', n: '合同签订' },
  { k: 'constructed', n: '接水施工' },
  { k: 'meter_installed', n: '装表通水' },
  { k: 'accepted', n: '竣工验收' },
]

const INSTALL_STATUS = {
  applied: ['gray', '受理登记'],
  surveyed: ['blue', '现场勘察'],
  budgeted: ['aqua', '工程预算'],
  contracted: ['purple', '合同签订'],
  constructed: ['orange', '接水施工'],
  meter_installed: ['blue', '装表通水'],
  accepted: ['green', '已验收开户'],
}

const TICKET_CATEGORIES = ['停水报修', '水压偏低', '水质异味', '抄表争议', '报装咨询']
const TICKET_URGENCIES = ['紧急', '普通']
const TICKET_STATUS = {
  open: ['orange', '待派单'],
  dispatched: ['blue', '已派运维单'],
  handled: ['purple', '已处置待回访'],
  supervising: ['red', '二次督办中'],
  closed: ['green', '已回访结案'],
}

function numOrNull(v) {
  if (v === '' || v == null) return null
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

function fmtDateTime(v) {
  if (!v || /^0001-/.test(String(v))) return '--'
  return fmtT(v)
}

export default function SupplyCisOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('public.appeal.handle') || can('public.appeal.visit')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['accounts', 'readings', 'install', 'hotline'].includes(rawTab) ? rawTab : 'accounts'
  const focusId = Number(qs('id')) || null

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">供水 CIS 营业、报装业扩与 96xxx 客服热线</h2>
        <div className="biz-page-s">户表强绑定档案 · 倒走/暴增抄表复核硬拦截出账 · 报装 7 步流程与验收自动开户 · 96xxx 派单与低分转督办闭环</div>
      </div>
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

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'accounts', n: '户表强绑定台账', icon: 'users' },
        { k: 'readings', n: '抄表与异常复核出账', icon: 'gauge' },
        { k: 'install', n: '报装接水业扩全周期', icon: 'wrench' },
        { k: 'hotline', n: '96xxx 客服热线与回访督办', icon: 'headset' },
      ]}
    />

    {tab === 'accounts' && <AccountsTab canEdit={canEdit} focusId={focusId} />}
    {tab === 'readings' && <ReadingsTab canEdit={canEdit} focusId={focusId} />}
    {tab === 'install' && <InstallTab canEdit={canEdit} focusId={focusId} />}
    {tab === 'hotline' && <HotlineTab canEdit={canEdit} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：户表强绑定台账
function AccountsTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [customerType, setCustomerType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t42-cis/accounts', { plantId, customerType, status, kw, page, size: PAGE_SIZE }),
    [plantId, customerType, status, kw, page],
  )
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary ?? {}

  const openCreate = () => {
    setEditing({
      id: null,
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      accountCode: '',
      customerName: '',
      customerType: '居民',
      address: '',
      meterCode: '',
      meterDnMm: '20',
      lastReading: '0',
      balanceYuan: '0',
      arrearsDays: '0',
      status: 'normal',
    })
  }

  const openEdit = r => {
    setEditing({
      id: r.id,
      plantId: String(r.plantId),
      accountCode: r.accountCode,
      customerName: r.customerName,
      customerType: r.customerType || '居民',
      address: r.address || '',
      meterCode: r.meterCode || '',
      meterDnMm: String(r.meterDnMm ?? 20),
      lastReading: String(r.lastReading ?? 0),
      balanceYuan: String(r.balanceYuan ?? 0),
      arrearsDays: String(r.arrearsDays ?? 0),
      status: r.status || 'normal',
    })
  }

  const cols = [
    { k: 'accountCode', t: '户号 / 绑定日期', w: 168, r: r => <div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <b>{r.accountCode}</b>
        <FocusBadge id={r.id} focusId={focusId} />
      </div>
      <div className="biz-muted" style={{ fontSize: 12 }}>{fmtDateTime(r.boundAt).slice(0, 10)}</div>
    </div> },
    { k: 'customerName', t: '用水户 / 所属水厂', r: r => <div>
      <b>{r.customerName}</b>
      <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`} · {r.address}</div>
    </div> },
    { k: 'customerType', t: '性质', w: 76, r: r => <Tag c="blue">{r.customerType}</Tag> },
    { k: 'meter', t: '绑定水表 / 口径', w: 165, r: r => <div>
      <b>{r.meterCode}</b>
      <div className="biz-muted" style={{ fontSize: 12 }}>DN{r.meterDnMm} mm{r.installAppId ? ` · 报装#${r.installAppId}` : ''}</div>
    </div> },
    { k: 'reading', t: '上期 / 最新读数', num: true, w: 135, r: r => <span>{fmtN(r.prevReading, 1)} / <b>{fmtN(r.lastReading, 1)}</b></span> },
    { k: 'balanceYuan', t: '账户余额(元)', num: true, w: 118, r: r => <b style={{ color: Number(r.balanceYuan) < 0 ? '#dc2626' : '#047857' }}>
      {fmtN(r.balanceYuan, 2)}
    </b> },
    { k: 'arrearsDays', t: '欠费天数', num: true, w: 88, r: r => Number(r.arrearsDays) > 0 ? <Tag c="red">{r.arrearsDays} 天</Tag> : <span className="biz-muted">0</span> },
    { k: 'status', t: '状态', w: 108, r: r => <Tag c={ACCT_STATUS[r.status]?.[0] ?? 'gray'} dot>{ACCT_STATUS[r.status]?.[1] ?? r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => canEdit ? <Btn sm onClick={() => openEdit(r)}>编辑</Btn> : <span className="biz-muted">只读</span> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="在册强绑定户表" icon="users" tone="blue" v={sum.totalCount ?? 0} unit="户" />
      <Stat k="正常供水户" icon="checkCircle" tone="green" v={sum.normalCount ?? 0} unit="户" onClick={() => { setStatus('normal'); setPage(1) }} />
      <Stat k="欠费预警户" icon="alert" tone={(sum.arrearsCount ?? 0) > 0 ? 'red' : 'green'}
        v={sum.arrearsCount ?? 0} unit="户" color={(sum.arrearsCount ?? 0) > 0 ? '#dc2626' : undefined}
        onClick={() => { setStatus('arrears'); setPage(1) }} />
      <Stat k="停水停供户" icon="info" tone="gray" v={sum.suspendedCount ?? 0} unit="户" onClick={() => { setStatus('suspended'); setPage(1) }} />
      <Stat k="汇总账户余额" icon="money" tone="aqua" v={sum.totalBalanceYuan != null ? fmtN(sum.totalBalanceYuan, 2) : '--'} unit="元" />
    </div>

    <Card title="供水户表强绑定台账" icon="users" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreate}>新建户表档案</Btn>}
    </>}>
      <FilterBar>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select value={customerType} onChange={v => { setCustomerType(v); setPage(1) }} all="全部用水性质" options={CUST_TYPES} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部账户状态"
          options={Object.entries(ACCT_STATUS).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="户号 / 户名 / 表号 / 地址" />
        {(plantId || customerType || status || kw) && <Btn sm onClick={() => { setPlantId(''); setCustomerType(''); setStatus(''); setKw(''); setPage(1) }}>清除</Btn>}
      </FilterBar>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无供水户表档案" emptyAct={canEdit ? <Btn sm kind="pri" onClick={openCreate}>立即开户</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {editing && <AccountModal
      init={editing}
      plants={plants}
      busy={busy}
      onClose={() => setEditing(null)}
      onSave={payload => {
        const req = editing.id
          ? biz.put(`/t42-cis/accounts/${editing.id}`, payload)
          : biz.post('/t42-cis/accounts', payload)
        run(() => req, editing.id ? '户表档案已更新' : '户表档案已建档')
          .then(res => { if (res) { setEditing(null); st.reload() } })
      }}
    />}
  </>
}

function AccountModal({ init, plants, busy, onClose, onSave }) {
  const [f, setF] = useState(init)
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.customerName.trim() || !f.address.trim() || !f.meterCode.trim()) {
      toast.err('请填写户名、装表地址与绑定水表号')
      return
    }
    const dn = numOrNull(f.meterDnMm) ?? 20
    const lastR = numOrNull(f.lastReading) ?? 0
    const bal = numOrNull(f.balanceYuan) ?? 0
    const days = numOrNull(f.arrearsDays) ?? 0
    onSave({
      plantId: Number(f.plantId),
      accountCode: f.accountCode.trim(),
      customerName: f.customerName.trim(),
      customerType: f.customerType,
      address: f.address.trim(),
      meterCode: f.meterCode.trim(),
      meterDnMm: dn,
      lastReading: lastR,
      balanceYuan: bal,
      arrearsDays: days,
      status: f.status,
    })
  }
  return <Modal title={f.id ? `编辑户表：${f.accountCode}` : '新建供水户表强绑定档案'} onClose={onClose} width={600} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存</Btn>
  </>}>
    <div className="biz-form">
      {!f.id && <Field label="所属供水厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>}
      {!f.id && <Field label="户号（选填，留空自动生成）"><Input value={f.accountCode} onChange={v => set('accountCode', v)} placeholder="例如 KH20261201" /></Field>}
      <Field label="用水户名称" req><Input value={f.customerName} onChange={v => set('customerName', v)} placeholder="姓名或单位名称" /></Field>
      <Field label="用水性质" req><Select value={f.customerType} onChange={v => set('customerType', v)} options={CUST_TYPES} /></Field>
      <Field label="装表地址" req full><Input value={f.address} onChange={v => set('address', v)} placeholder="详细门牌与表井位置" /></Field>
      <Field label="绑定水表号" req><Input value={f.meterCode} onChange={v => set('meterCode', v)} placeholder="例如 WM-NB-202601" /></Field>
      <Field label="水表口径 (mm)" req><Input type="number" value={f.meterDnMm} onChange={v => set('meterDnMm', v)} /></Field>
      {!f.id && <Field label="初始表码读数"><Input type="number" value={f.lastReading} onChange={v => set('lastReading', v)} /></Field>}
      <Field label="账户余额 (元)"><Input type="number" value={f.balanceYuan} onChange={v => set('balanceYuan', v)} /></Field>
      <Field label="欠费天数"><Input type="number" value={f.arrearsDays} onChange={v => set('arrearsDays', v)} /></Field>
      <Field label="账户状态"><Select value={f.status} onChange={v => set('status', v)} options={Object.entries(ACCT_STATUS).map(([v, [, n]]) => ({ v, n }))} /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- Tab 2：抄表与异常复核出账
function ReadingsTab({ canEdit, focusId }) {
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [status, setStatus] = useState('')
  const [needVerifyOnly, setNeedVerifyOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState(null)
  const [verifying, setVerifying] = useState(null)
  const [gateErr, setGateErr] = useState('')
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t42-cis/readings', { plantId, periodMonth, status, needVerify: needVerifyOnly, kw, page, size: PAGE_SIZE }),
    [plantId, periodMonth, status, needVerifyOnly, kw, page],
  )
  const acctRef = useLoad(() => biz.get('/t42-cis/accounts', { plantId, page: 1, size: 200 }), [plantId])
  const accounts = acctRef.data?.list ?? []
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary ?? {}

  const handleBill = async r => {
    setGateErr('')
    try {
      await biz.post(`/t42-cis/readings/${r.id}/bill`, {})
      toast.ok(`抄表流水 ${r.readCode} 出账成功`)
      st.reload()
    } catch (e) {
      const msg = e?.message || '出账被服务端拦截'
      setGateErr(`出账拦截（HTTP 400）：${msg}`)
      toast.err(msg)
    }
  }

  const cols = [
    { k: 'readCode', t: '抄表流水 / 月份', w: 168, r: r => <div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <b>{r.readCode}</b>
        <FocusBadge id={r.id} focusId={focusId} />
      </div>
      <div className="biz-muted" style={{ fontSize: 12 }}>{r.periodMonth} · {r.reader || '--'}</div>
    </div> },
    { k: 'customer', t: '户号 / 户名', r: r => <div>
      <b>{r.customerName}</b>
      <div className="biz-muted" style={{ fontSize: 12 }}>{r.accountCode}{r.plantName ? ` · ${r.plantName}` : ''}</div>
    </div> },
    { k: 'indices', t: '上期 → 本期读数', num: true, w: 155, r: r => <span>
      {fmtN(r.lastIndex, 1)} → <b style={{ color: r.currIndex < r.lastIndex ? '#dc2626' : undefined }}>{fmtN(r.currIndex, 1)}</b>
    </span> },
    { k: 'usageM3', t: '本期水量(m³)', num: true, w: 112, r: r => <b style={{ color: r.usageM3 < 0 ? '#dc2626' : undefined }}>{fmtN(r.usageM3, 2)}</b> },
    { k: 'spikePct', t: '上月 / 环比暴增%', num: true, w: 145, r: r => <div>
      <span className="biz-muted">{fmtN(r.prevMonthUsageM3, 1)} m³</span>{' '}
      <b style={{ color: r.spikePct > 150 ? '#dc2626' : '#0f172a' }}>
        {r.prevMonthUsageM3 > 0 ? `${r.spikePct > 0 ? '+' : ''}${fmtN(r.spikePct, 1)}%` : '--'}
      </b>
    </div> },
    { k: 'abnormalReason', t: '异常判定 / 复核意见', w: 230, r: r => {
      if (r.needVerify || r.status === 'pending_verify') {
        return <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <Tag c="red" dot>需人工复核</Tag>
          <span style={{ color: '#b91c1c', fontSize: 12 }}>{r.abnormalReason}</span>
        </div>
      }
      if (r.verifiedBy) {
        return <div style={{ fontSize: 12 }}>
          <Tag c="purple">复核人：{r.verifiedBy}</Tag>
          <div className="biz-muted" style={{ marginTop: 2 }}>{r.verifyNote}</div>
        </div>
      }
      return <span className="biz-muted">正常</span>
    } },
    { k: 'waterFeeYuan', t: '水费(元)', num: true, w: 96, r: r => <b>{fmtN(r.waterFeeYuan, 2)}</b> },
    { k: 'status', t: '状态', w: 115, r: r => <Tag c={READ_STATUS[r.status]?.[0] ?? 'gray'} dot>{READ_STATUS[r.status]?.[1] ?? r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => !canEdit ? (
      <span className="biz-muted">{r.status === 'billed' ? '已出账' : '只读'}</span>
    ) : <div style={{ display: 'flex', gap: 6 }}>
      {(r.needVerify || r.status === 'pending_verify') && (
        <Btn sm kind="danger" onClick={() => { setGateErr(''); setVerifying(r) }}>人工复核</Btn>
      )}
      {r.status !== 'billed' && (
        <Btn sm kind={r.needVerify || r.status === 'pending_verify' ? 'soft' : 'pri'} disabled={busy} onClick={() => handleBill(r)}>出账</Btn>
      )}
      {r.status !== 'billed' && (
        <Btn sm onClick={() => { setGateErr(''); setEditing(r) }}>重算</Btn>
      )}
    </div> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="抄表流水总数" icon="gauge" tone="blue" v={sum.totalCount ?? 0} unit="笔" sub={`汇总水量 ${fmtN(sum.totalUsageM3 ?? 0, 1)} m³`} />
      <Stat k="待人工复核异常" icon="alert" tone={(sum.pendingVerifyCount ?? 0) > 0 ? 'red' : 'green'}
        v={sum.pendingVerifyCount ?? 0} unit="笔" color={(sum.pendingVerifyCount ?? 0) > 0 ? '#dc2626' : undefined}
        onClick={() => { setNeedVerifyOnly(true); setPage(1) }} sub="点击过滤倒走/暴增待复核" />
      <Stat k="已复核待出账" icon="checkCircle" tone="purple" v={sum.verifiedCount ?? 0} unit="笔" onClick={() => { setStatus('verified'); setPage(1) }} />
      <Stat k="已出账水费合计" icon="money" tone="green" v={sum.billedFeeYuan != null ? fmtN(sum.billedFeeYuan, 2) : '--'} unit="元" sub={`已出账 ${sum.billedCount ?? 0} 笔`} />
    </div>

    <div className="biz-alert biz-warn">
      <b>异常抄表硬拦截门禁：</b>当 <code>本期读数 &lt; 上期读数</code>（水表倒走）或环比上月水量暴增 <code>&gt; 150%</code> 时，服务端强制锁定为 <b>pending_verify</b>，直接出账将返回 <b>HTTP 400</b> 拦截；须先人工复核并填写复核意见后方准出账。
    </div>

    {gateErr && <div className="biz-alert biz-err">{gateErr}</div>}

    <Card title="抄表流水与异常复核出账" icon="gauge" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => { setGateErr(''); setCreating(true) }}>录入抄表</Btn>}
    </>}>
      <FilterBar>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Input type="month" style={{ width: 150 }} value={periodMonth} onChange={v => { setPeriodMonth(v); setPage(1) }} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(READ_STATUS).map(([v, [, n]]) => ({ v, n }))} />
        <Check checked={needVerifyOnly} onChange={v => { setNeedVerifyOnly(v); setPage(1) }}>仅看异常待复核</Check>
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="流水号 / 户号 / 户名" />
        {(plantId || periodMonth || status || needVerifyOnly || kw) && <Btn sm onClick={() => {
          setPlantId(''); setPeriodMonth(''); setStatus(''); setNeedVerifyOnly(false); setKw(''); setPage(1)
        }}>清除</Btn>}
      </FilterBar>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table
          columns={cols}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => [(r.needVerify || r.status === 'pending_verify') && 'biz-row-over', focusId > 0 && Number(r.id) === focusId && 'biz-row-on'].filter(Boolean).join(' ') || undefined}
          empty="暂无抄表流水"
          emptyAct={canEdit ? <Btn sm kind="pri" onClick={() => setCreating(true)}>立即录入抄表</Btn> : undefined}
        />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {(creating || editing) && <ReadingModal
      accounts={accounts}
      editing={editing}
      busy={busy}
      onClose={() => { setCreating(false); setEditing(null) }}
      onSave={payload => {
        const req = editing
          ? biz.put(`/t42-cis/readings/${editing.id}`, payload)
          : biz.post('/t42-cis/readings', payload)
        run(() => req, editing ? '抄表流水已重算' : '抄表流水已录入')
          .then(res => { if (res) { setCreating(false); setEditing(null); st.reload() } })
      }}
    />}

    {verifying && <VerifyModal
      item={verifying}
      busy={busy}
      onClose={() => setVerifying(null)}
      onSave={note => run(() => biz.post(`/t42-cis/readings/${verifying.id}/verify`, { verifyNote: note }), '人工复核通过，已允许出账')
        .then(res => { if (res) { setVerifying(null); setGateErr(''); st.reload() } })}
    />}
  </>
}

function ReadingModal({ accounts, editing, busy, onClose, onSave }) {
  const [accountId, setAccountId] = useState(editing ? String(editing.accountId) : (accounts[0] ? String(accounts[0].id) : ''))
  const [periodMonth, setPeriodMonth] = useState(editing ? editing.periodMonth : thisMonth())
  const [lastIndex, setLastIndex] = useState(editing ? String(editing.lastIndex) : (accounts[0] ? String(accounts[0].lastReading ?? 0) : '0'))
  const [currIndex, setCurrIndex] = useState(editing ? String(editing.currIndex) : '')
  const [prevMonthUsageM3, setPrevMonthUsageM3] = useState(editing ? String(editing.prevMonthUsageM3) : '20')
  const [reader, setReader] = useState(editing ? (editing.reader || '') : '')

  const onAcctChange = v => {
    setAccountId(v)
    const found = accounts.find(a => String(a.id) === v)
    if (found && !editing) {
      setLastIndex(String(found.lastReading ?? 0))
    }
  }

  const lNum = numOrNull(lastIndex)
  const cNum = numOrNull(currIndex)
  const pNum = numOrNull(prevMonthUsageM3) ?? 0
  const previewUsage = lNum != null && cNum != null ? cNum - lNum : null
  const previewSpike = previewUsage != null && pNum > 0 ? ((previewUsage - pNum) / pNum) * 100 : null
  const willLock = previewUsage != null && (previewUsage < 0 || (previewSpike != null && previewSpike > 150))

  const submit = () => {
    if (!editing && !accountId) {
      toast.err('请选择关联户表档案')
      return
    }
    if (lNum == null || cNum == null || lNum < 0 || cNum < 0) {
      toast.err('请填写有效的非负上期与本期读数')
      return
    }
    if (editing) {
      onSave({ lastIndex: lNum, currIndex: cNum, prevMonthUsageM3: pNum })
    } else {
      onSave({ accountId: Number(accountId), periodMonth, lastIndex: lNum, currIndex: cNum, prevMonthUsageM3: pNum, reader: reader.trim() })
    }
  }

  return <Modal title={editing ? `重算抄表流水：${editing.readCode}` : '录入抄表流水'} onClose={onClose} width={580} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>提交保存</Btn>
  </>}>
    <div className="biz-form">
      {!editing && <Field label="供水户表档案" req full>
        <Select value={accountId} onChange={onAcctChange} all="请选择户表"
          options={accounts.map(a => ({ v: String(a.id), n: `${a.accountCode} · ${a.customerName} (上期读数 ${a.lastReading})` }))} />
      </Field>}
      {!editing && <Field label="抄表月份" req><Input type="month" value={periodMonth} onChange={setPeriodMonth} /></Field>}
      {!editing && <Field label="抄表员"><Input value={reader} onChange={setReader} placeholder="默认当前操作人" /></Field>}
      <Field label="上期表码读数" req><Input type="number" value={lastIndex} onChange={setLastIndex} /></Field>
      <Field label="本期表码读数" req><Input type="number" value={currIndex} onChange={setCurrIndex} placeholder="输入本期实抄读数" /></Field>
      <Field label="上月对比水量 (m³)" full><Input type="number" value={prevMonthUsageM3} onChange={setPrevMonthUsageM3} /></Field>
    </div>
    {previewUsage != null && (
      <div className={'biz-alert ' + (willLock ? 'biz-err' : '')} style={{ marginTop: 12, marginBottom: 0 }}>
        预估水量：<b>{fmtN(previewUsage, 2)} m³</b>
        {previewSpike != null && <> · 环比波动：<b>{previewSpike > 0 ? `+${fmtN(previewSpike, 1)}` : fmtN(previewSpike, 1)}%</b></>}
        {willLock && <div>触发异常拦截条件（倒走或暴增 &gt;150%），提交后将自动锁定为待人工复核！</div>}
      </div>
    )}
  </Modal>
}

function VerifyModal({ item, busy, onClose, onSave }) {
  const [note, setNote] = useState('')
  return <Modal title={`异常抄表人工复核：${item.readCode}`} onClose={onClose} width={520} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={() => {
      if (!note.trim()) { toast.err('请填写人工复核意见'); return }
      onSave(note.trim())
    }}>复核通过并解锁出账</Btn>
  </>}>
    <div className="biz-alert biz-err">
      <b>异常告警：</b>{item.abnormalReason}
    </div>
    <dl className="biz-desc">
      <div><dt>户名</dt><dd>{item.customerName}</dd></div>
      <div><dt>户号</dt><dd>{item.accountCode}</dd></div>
      <div><dt>上期/本期</dt><dd>{fmtN(item.lastIndex, 2)} → {fmtN(item.currIndex, 2)}</dd></div>
      <div><dt>水量/暴增</dt><dd>{fmtN(item.usageM3, 2)} m³ ({fmtN(item.spikePct, 1)}%)</dd></div>
    </dl>
    <Field label="人工复核意见" req full>
      <Area value={note} onChange={setNote} placeholder="请说明现场复表核实结果、换表说明或漏水确认意见" />
    </Field>
  </Modal>
}

// ---------------------------------------------------------------- Tab 3：报装接水业扩全周期
function InstallTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [active, setActive] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t42-cis/install-apps', { plantId, status, kw, page, size: PAGE_SIZE }),
    [plantId, status, kw, page],
  )
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0
  const cnts = st.data?.counts ?? {}

  const surveyBudget = (cnts.surveyed ?? 0) + (cnts.budgeted ?? 0) + (cnts.contracted ?? 0)
  const constructMeter = (cnts.constructed ?? 0) + (cnts.meter_installed ?? 0)

  const cols = [
    { k: 'appCode', t: '报装单号 / 受理日', w: 168, r: r => <div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <b>{r.appCode}</b>
        <FocusBadge id={r.id} focusId={focusId} />
      </div>
      <div className="biz-muted" style={{ fontSize: 12 }}>{fmtDateTime(r.appliedAt).slice(0, 10)}</div>
    </div> },
    { k: 'applicant', t: '申报单位/个人', r: r => <div>
      <b>{r.applicantName}</b> <Tag c="blue">{r.customerType || '居民'}</Tag>
      <div className="biz-muted" style={{ fontSize: 12 }}>{r.phone} · {r.projectAddr}</div>
    </div> },
    { k: 'spec', t: '管径 / 用水量', w: 135, r: r => <span>DN{r.pipeDnMm} · {fmtN(r.expectedFlowTpd, 1)} t/d</span> },
    { k: 'budgetYuan', t: '工程预算(元)', num: true, w: 112, r: r => r.budgetYuan > 0 ? fmtN(r.budgetYuan, 2) : <span className="biz-muted">--</span> },
    { k: 'progress', t: '合同 / 班组 / 水表', w: 185, r: r => <div style={{ fontSize: 12 }}>
      {r.contractNo ? <div>合同：{r.contractNo}</div> : null}
      {r.constructTeam ? <div>施工：{r.constructTeam}</div> : null}
      {r.meterCode ? <div>表号：<b>{r.meterCode}</b></div> : <span className="biz-muted">尚未装表</span>}
    </div> },
    { k: 'accountCode', t: '自动开户绑表号', w: 148, r: r => r.accountCode
      ? <Tag c="green" dot>{r.accountCode}</Tag>
      : <span className="biz-muted">验收后自动开户</span> },
    { k: 'status', t: '当前阶段', w: 110, r: r => <Tag c={INSTALL_STATUS[r.status]?.[0] ?? 'gray'} dot>{INSTALL_STATUS[r.status]?.[1] ?? r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => <Btn sm kind={r.status === 'accepted' || !canEdit ? 'soft' : 'pri'} onClick={() => setActive(r)}>
      {r.status === 'accepted' ? '验收档案' : (canEdit ? '推进流程' : '查看详情')}
    </Btn> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="报装接水总受理" icon="wrench" tone="blue" v={cnts.total ?? 0} unit="宗" />
      <Stat k="勘察/预算/签约" icon="clipboard" tone="purple" v={surveyBudget} unit="宗" />
      <Stat k="施工与装表通水" icon="pipe" tone="orange" v={constructMeter} unit="宗" />
      <Stat k="已竣工验收开户" icon="checkCircle" tone="green" v={cnts.accepted ?? 0} unit="宗" onClick={() => { setStatus('accepted'); setPage(1) }} />
    </div>

    <Card title="报装接水业扩 7 步全周期台账" icon="wrench" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCreating(true)}>登记报装申请</Btn>}
    </>}>
      <FilterBar>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部阶段"
          options={INSTALL_STEPS.map(s => ({ v: s.k, n: s.n }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="单号 / 申报人 / 地址 / 户号" />
        {(plantId || status || kw) && <Btn sm onClick={() => { setPlantId(''); setStatus(''); setKw(''); setPage(1) }}>清除</Btn>}
      </FilterBar>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={setActive} empty="暂无报装接水申请" emptyAct={canEdit ? <Btn sm kind="pri" onClick={() => setCreating(true)}>新增报装</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {creating && canEdit && <InstallCreateModal
      plants={plants}
      defaultPlant={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSave={payload => run(() => biz.post('/t42-cis/install-apps', payload), '报装接水申请已登记')
        .then(res => { if (res) { setCreating(false); st.reload() } })}
    />}

    {active && <InstallDrawer
      item={active}
      canEdit={canEdit}
      onClose={() => setActive(null)}
      onUpdated={updated => { setActive(updated); st.reload() }}
    />}
  </>
}

function InstallCreateModal({ plants, defaultPlant, busy, onClose, onSave }) {
  const [f, setF] = useState({
    plantId: defaultPlant || (plants[0] ? String(plants[0].id) : ''),
    applicantName: '',
    customerType: '居民',
    phone: '',
    projectAddr: '',
    pipeDnMm: '50',
    expectedFlowTpd: '30',
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    const dn = numOrNull(f.pipeDnMm)
    const flow = numOrNull(f.expectedFlowTpd) ?? 0
    if (!f.applicantName.trim() || !f.phone.trim() || !f.projectAddr.trim() || dn == null || dn <= 0) {
      toast.err('请填写申报人、联系电话、项目地址与有效管径 DN')
      return
    }
    onSave({
      plantId: Number(f.plantId),
      applicantName: f.applicantName.trim(),
      customerType: f.customerType,
      phone: f.phone.trim(),
      projectAddr: f.projectAddr.trim(),
      pipeDnMm: dn,
      expectedFlowTpd: flow,
    })
  }
  return <Modal title="登记报装接水申请" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>提交申请</Btn>
  </>}>
    <div className="biz-form">
      <Field label="所属供水厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="用水性质" req><Select value={f.customerType} onChange={v => set('customerType', v)} options={CUST_TYPES} /></Field>
      <Field label="申报人/单位" req><Input value={f.applicantName} onChange={v => set('applicantName', v)} /></Field>
      <Field label="联系电话" req><Input value={f.phone} onChange={v => set('phone', v)} /></Field>
      <Field label="接水项目地址" req full><Input value={f.projectAddr} onChange={v => set('projectAddr', v)} /></Field>
      <Field label="申请管径 DN (mm)" req><Input type="number" value={f.pipeDnMm} onChange={v => set('pipeDnMm', v)} /></Field>
      <Field label="预计日用水量 (t/d)"><Input type="number" value={f.expectedFlowTpd} onChange={v => set('expectedFlowTpd', v)} /></Field>
    </div>
  </Modal>
}

function InstallDrawer({ item, canEdit, onClose, onUpdated }) {
  const curIdx = INSTALL_STEPS.findIndex(s => s.k === item.status)
  const nextStep = curIdx >= 0 && curIdx < INSTALL_STEPS.length - 1 ? INSTALL_STEPS[curIdx + 1] : null

  const [surveyNote, setSurveyNote] = useState(item.surveyNote || '')
  const [budgetYuan, setBudgetYuan] = useState(item.budgetYuan > 0 ? String(item.budgetYuan) : '')
  const [contractNo, setContractNo] = useState(item.contractNo || '')
  const [constructTeam, setConstructTeam] = useState(item.constructTeam || '')
  const [meterCode, setMeterCode] = useState(item.meterCode || '')
  const [errMsg, setErrMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const advanceTo = async targetKey => {
    setErrMsg('')
    setBusy(true)
    try {
      const res = await biz.post(`/t42-cis/install-apps/${item.id}/advance`, {
        targetStatus: targetKey,
        surveyNote: surveyNote.trim(),
        budgetYuan: numOrNull(budgetYuan),
        contractNo: contractNo.trim(),
        constructTeam: constructTeam.trim(),
        meterCode: meterCode.trim(),
      })
      const app = res?.app || res
      if (res?.account) {
        toast.ok(`竣工验收完成，已自动开户绑定户号：${res.account.accountCode}`)
      } else {
        toast.ok(`已推进至「${INSTALL_STATUS[app.status]?.[1] ?? app.status}」`)
      }
      onUpdated(app)
    } catch (e) {
      const msg = e?.message || '流程推进失败'
      setErrMsg(msg)
      toast.err(msg)
    } finally {
      setBusy(false)
    }
  }

  return <Drawer
    title={`报装业扩详情：${item.appCode}`}
    sub={`${item.applicantName} · ${item.projectAddr}`}
    width={720}
    onClose={onClose}
    footer={<Btn onClick={onClose}>关闭</Btn>}
  >
    <Steps items={INSTALL_STEPS} cur={curIdx < 0 ? 0 : curIdx} finished={item.status === 'accepted'} />

    {item.status === 'accepted' && (
      <div className="biz-alert" style={{ borderColor: '#a7f3d0', background: '#ecfdf5', color: '#065f46' }}>
        <b>竣工验收已完成并自动开户绑表！</b> 生成供水户号：<b>{item.accountCode}</b>（户档 ID #{item.accountId}），绑定水表：<b>{item.meterCode}</b>，验收时间：{fmtDateTime(item.acceptedAt)}。
      </div>
    )}

    {errMsg && <div className="biz-alert biz-err">{errMsg}</div>}

    <dl className="biz-desc">
      <div><dt>申报人</dt><dd>{item.applicantName} ({item.customerType || '居民'})</dd></div>
      <div><dt>联系电话</dt><dd>{item.phone}</dd></div>
      <div className="biz-full"><dt>项目地址</dt><dd>{item.projectAddr}</dd></div>
      <div><dt>申请口径</dt><dd>DN{item.pipeDnMm} mm · {fmtN(item.expectedFlowTpd, 1)} t/d</dd></div>
      <div><dt>当前经办</dt><dd>{item.handler || '--'}</dd></div>
      <div><dt>勘察意见</dt><dd>{item.surveyNote || '--'}</dd></div>
      <div><dt>工程预算</dt><dd>{item.budgetYuan > 0 ? `${fmtN(item.budgetYuan, 2)} 元` : '--'}</dd></div>
      <div><dt>合同编号</dt><dd>{item.contractNo || '--'}</dd></div>
      <div><dt>施工班组</dt><dd>{item.constructTeam || '--'}</dd></div>
      <div><dt>安装水表</dt><dd>{item.meterCode || '--'}</dd></div>
      <div><dt>绑定户号</dt><dd>{item.accountCode ? <Tag c="green">{item.accountCode}</Tag> : '--'}</dd></div>
    </dl>

    {nextStep && canEdit && (
      <Card title={`阶段推进：下一步 → ${nextStep.n}`} icon="arrowRight">
        <div className="biz-form biz-one">
          {nextStep.k === 'surveyed' && (
            <Field label="现场勘察意见" req><Area value={surveyNote} onChange={setSurveyNote} placeholder="填写接水点干管口径、水压与开梯可行性" /></Field>
          )}
          {nextStep.k === 'budgeted' && (
            <Field label="工程预算金额 (元)" req><Input type="number" value={budgetYuan} onChange={setBudgetYuan} placeholder="必须大于 0" /></Field>
          )}
          {nextStep.k === 'contracted' && (
            <Field label="接水工程合同编号" req><Input value={contractNo} onChange={setContractNo} placeholder="例如 HT-BZ-202608" /></Field>
          )}
          {nextStep.k === 'constructed' && (
            <Field label="施工班组/单位" req><Input value={constructTeam} onChange={setConstructTeam} placeholder="例如 城建管道工程一队" /></Field>
          )}
          {nextStep.k === 'meter_installed' && (
            <Field label="安装水表表号" req><Input value={meterCode} onChange={setMeterCode} placeholder="例如 WM-DN50-9901" /></Field>
          )}
          {nextStep.k === 'accepted' && (
            <div className="biz-alert" style={{ marginBottom: 0 }}>
              确认竣工验收后，系统将在单 DB 事务内自动在「供水户表强绑定台账」新建户档并强绑定水表 <b>{item.meterCode}</b>。
            </div>
          )}
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 8 }}>
            <Btn kind="pri" loading={busy} onClick={() => advanceTo(nextStep.k)}>
              {nextStep.k === 'accepted' ? '确认验收并自动开户绑表' : `确认推进至「${nextStep.n}」`}
            </Btn>
          </div>
        </div>
      </Card>
    )}
  </Drawer>
}

// ---------------------------------------------------------------- Tab 4：96xxx 客服热线与回访督办
function HotlineTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [category, setCategory] = useState('')
  const [urgency, setUrgency] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [visiting, setVisiting] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t42-cis/tickets', { plantId, category, urgency, status, kw, page, size: PAGE_SIZE }),
    [plantId, category, urgency, status, kw, page],
  )
  const statReq = useLoad(() => biz.get('/t42-cis/hotline-stats', { plantId }), [plantId, st.data])
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary ?? {}
  const stats = statReq.data ?? {}

  const chartOpt = useMemo(() => {
    const byCat = stats.byCategory ?? []
    if (!byCat.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['诉求工单数', '紧急诉求数', '平均满意度(分)'] },
      grid: { left: 46, right: 48, top: 38, bottom: 28, containLabel: true },
      xAxis: { type: 'category', data: byCat.map(x => x.category) },
      yAxis: [
        { type: 'value', name: '件', minInterval: 1 },
        { type: 'value', name: '分', min: 0, max: 5 },
      ],
      series: [
        { name: '诉求工单数', type: 'bar', barMaxWidth: 24, itemStyle: { color: '#1677ff' }, data: byCat.map(x => x.count) },
        { name: '紧急诉求数', type: 'bar', barMaxWidth: 24, itemStyle: { color: '#ef4444' }, data: byCat.map(x => x.urgentCount) },
        { name: '平均满意度(分)', type: 'line', yAxisIndex: 1, smooth: true, itemStyle: { color: '#10b981' }, data: byCat.map(x => x.avgScore) },
      ],
    }
  }, [stats])

  const dispatchWO = r => {
    run(() => biz.post(`/t42-cis/tickets/${r.id}/to-wo`, {}), '已派发运维工单').then(res => res && st.reload())
  }
  const markHandled = r => {
    run(() => biz.post(`/t42-cis/tickets/${r.id}/handle`, {}), '已标记处置完成，请开展回访').then(res => res && st.reload())
  }

  const cols = [
    { k: 'ticketCode', t: '热线单号 / 热线', w: 168, r: r => <div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <b>{r.ticketCode}</b>
        <FocusBadge id={r.id} focusId={focusId} />
      </div>
      <div className="biz-muted" style={{ fontSize: 12 }}><Tag c="aqua">{r.hotlineNo || '96011'}</Tag> {r.plantName || ''}</div>
    </div> },
    { k: 'caller', t: '来电人 / 电话', w: 138, r: r => <div>
      <b>{r.callerName}</b>
      <div className="biz-muted" style={{ fontSize: 12 }}>{r.callerPhone}</div>
    </div> },
    { k: 'category', t: '诉求类别 / 紧急度', w: 148, r: r => <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
      <Tag c="blue">{r.category}</Tag>
      <Tag c={r.urgency === '紧急' ? 'red' : 'gray'}>{r.urgency}</Tag>
    </div> },
    { k: 'content', t: '地址与诉求内容', r: r => <div>
      {r.address && <div style={{ fontSize: 12, fontWeight: 600 }}>{r.address}</div>}
      <div className="biz-muted" style={{ fontSize: 12.5 }}>{r.content}</div>
    </div> },
    { k: 'workOrderCode', t: '关联运维工单', w: 138, r: r => r.workOrderCode
      ? <Tag c="purple">{r.workOrderCode}</Tag>
      : <span className="biz-muted">未派运维单</span> },
    { k: 'satisfyScore', t: '回访满意度', w: 128, r: r => r.satisfyScore > 0
      ? <Stars n={r.satisfyScore} />
      : <span className="biz-muted">未评分</span> },
    { k: 'status', t: '状态', w: 118, r: r => <Tag c={TICKET_STATUS[r.status]?.[0] ?? 'gray'} dot>{TICKET_STATUS[r.status]?.[1] ?? r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => !canEdit ? (
      <span className="biz-muted">{r.status === 'closed' ? '已结案' : '只读'}</span>
    ) : <div style={{ display: 'flex', gap: 6 }}>
      {r.status !== 'closed' && !r.workOrderId && !r.workOrderCode && (
        <Btn sm kind="soft" disabled={busy} onClick={() => dispatchWO(r)}>派工单</Btn>
      )}
      {(r.status === 'open' || r.status === 'dispatched') && (
        <Btn sm disabled={busy} onClick={() => markHandled(r)}>处置完成</Btn>
      )}
      {r.status !== 'closed' && (
        <Btn sm kind="pri" onClick={() => setVisiting(r)}>回访/督办</Btn>
      )}
    </div> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="96xxx 热线工单" icon="headset" tone="blue" v={sum.totalCount ?? 0} unit="件" sub={`待派/在办 ${(sum.openCount ?? 0) + (sum.dispatchedCount ?? 0)} 件`} />
      <Stat k="二次督办工单" icon="alert" tone={(sum.supervisingCount ?? 0) > 0 ? 'red' : 'green'}
        v={sum.supervisingCount ?? 0} unit="件" color={(sum.supervisingCount ?? 0) > 0 ? '#dc2626' : undefined}
        onClick={() => { setStatus('supervising'); setPage(1) }} sub="低满意度自动转督办" />
      <Stat k="已回访结案" icon="checkCircle" tone="green" v={sum.closedCount ?? 0} unit="件" onClick={() => { setStatus('closed'); setPage(1) }} />
      <Stat k="平均回访满意度" icon="spark" tone="aqua" v={sum.avgSatisfyScore > 0 ? fmtN(sum.avgSatisfyScore, 2) : '--'} unit={sum.avgSatisfyScore > 0 ? '分' : ''}
        sub={`满意率 ${fmtN(stats.satisfyRatePct ?? 0, 1)}%`} />
    </div>

    {chartOpt && (
      <Card title="96xxx 热线诉求分布与满意度统计" icon="chart">
        <BizChart option={chartOpt} height={220} />
      </Card>
    )}

    <Card title="96xxx 客服热线工单与满意度闭环" icon="phone" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCreating(true)}>登记 96xxx 热线</Btn>}
    </>}>
      <FilterBar>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select value={category} onChange={v => { setCategory(v); setPage(1) }} all="全部诉求类别" options={TICKET_CATEGORIES} />
        <Select value={urgency} onChange={v => { setUrgency(v); setPage(1) }} all="全部紧急度" options={TICKET_URGENCIES} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(TICKET_STATUS).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="单号 / 来电人 / 地址 / 工单号" />
        {(plantId || category || urgency || status || kw) && <Btn sm onClick={() => {
          setPlantId(''); setCategory(''); setUrgency(''); setStatus(''); setKw(''); setPage(1)
        }}>清除</Btn>}
      </FilterBar>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无 96xxx 热线工单" emptyAct={canEdit ? <Btn sm kind="pri" onClick={() => setCreating(true)}>登记来电</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {creating && <TicketCreateModal
      plants={plants}
      defaultPlant={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSave={payload => run(() => biz.post('/t42-cis/tickets', payload), '热线工单已登记')
        .then(res => { if (res) { setCreating(false); st.reload() } })}
    />}

    {visiting && <TicketVisitModal
      item={visiting}
      onClose={() => setVisiting(null)}
      onDone={() => { setVisiting(null); st.reload() }}
    />}
  </>
}

function TicketCreateModal({ plants, defaultPlant, busy, onClose, onSave }) {
  const [f, setF] = useState({
    plantId: defaultPlant || (plants[0] ? String(plants[0].id) : ''),
    hotlineNo: '96011',
    callerName: '',
    callerPhone: '',
    category: '停水报修',
    urgency: '普通',
    address: '',
    content: '',
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.callerName.trim() || !f.callerPhone.trim() || !f.content.trim()) {
      toast.err('请填写来电人、联系电话与诉求内容')
      return
    }
    onSave({
      plantId: Number(f.plantId),
      hotlineNo: f.hotlineNo.trim() || '96011',
      callerName: f.callerName.trim(),
      callerPhone: f.callerPhone.trim(),
      category: f.category,
      urgency: f.urgency,
      address: f.address.trim(),
      content: f.content.trim(),
    })
  }
  return <Modal title="登记 96xxx 客服热线工单" onClose={onClose} width={580} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>登记来电</Btn>
  </>}>
    <div className="biz-form">
      <Field label="所属供水厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="服务热线号码"><Input value={f.hotlineNo} onChange={v => set('hotlineNo', v)} placeholder="默认 96011" /></Field>
      <Field label="来电人姓名" req><Input value={f.callerName} onChange={v => set('callerName', v)} /></Field>
      <Field label="来电号码" req><Input value={f.callerPhone} onChange={v => set('callerPhone', v)} /></Field>
      <Field label="诉求类别" req><Select value={f.category} onChange={v => set('category', v)} options={TICKET_CATEGORIES} /></Field>
      <Field label="紧急程度" req><Select value={f.urgency} onChange={v => set('urgency', v)} options={TICKET_URGENCIES} /></Field>
      <Field label="事发地址" full><Input value={f.address} onChange={v => set('address', v)} /></Field>
      <Field label="诉求内容" req full><Area value={f.content} onChange={v => set('content', v)} placeholder="详细描述停水、水压、水质或抄表诉求" /></Field>
    </div>
  </Modal>
}

function TicketVisitModal({ item, onClose, onDone }) {
  const [score, setScore] = useState(String(item.satisfyScore ?? 5))
  const [visitNote, setVisitNote] = useState(item.visitNote || '')
  const [errMsg, setErrMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const submitClose = async () => {
    setErrMsg('')
    setBusy(true)
    try {
      await biz.post(`/t42-cis/tickets/${item.id}/close`, {
        satisfyScore: Number(score),
        visitNote: visitNote.trim(),
      })
      toast.ok(`热线工单 ${item.ticketCode} 已回访结案`)
      onDone()
    } catch (e) {
      const msg = e?.message || '结案被服务端拦截'
      setErrMsg(msg)
      toast.err(msg)
    } finally {
      setBusy(false)
    }
  }

  const submitSupervise = async () => {
    setErrMsg('')
    setBusy(true)
    try {
      await biz.post(`/t42-cis/tickets/${item.id}/supervise`, {
        satisfyScore: Number(score),
        visitNote: visitNote.trim(),
      })
      toast.ok(`热线工单 ${item.ticketCode} 已转入二次督办`)
      onDone()
    } catch (e) {
      const msg = e?.message || '转督办失败'
      setErrMsg(msg)
      toast.err(msg)
    } finally {
      setBusy(false)
    }
  }

  return <Modal title={`回访结案与督办：${item.ticketCode}`} onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="danger" loading={busy} onClick={submitSupervise}>转二次督办</Btn>
    <Btn kind="pri" loading={busy} onClick={submitClose}>提交结案</Btn>
  </>}>
    <div className="biz-alert biz-warn">
      <b>满意度硬门禁：</b>回访评分 <code>≤ 2 分</code>（含未评分）禁止草率结案（服务端返回 400 拦截），请先转「二次督办」整改复访满意（≥ 3 分）后方准结案。
    </div>
    {errMsg && <div className="biz-alert biz-err">{errMsg}</div>}
    <div className="biz-form biz-one">
      <Field label="客户回访满意度评分" req>
        <Select value={score} onChange={setScore} options={[
          { v: '5', n: '5 分 - 非常满意' },
          { v: '4', n: '4 分 - 满意' },
          { v: '3', n: '3 分 - 基本满意' },
          { v: '2', n: '2 分 - 不满意（触发拦截/督办）' },
          { v: '1', n: '1 分 - 非常不满意（触发拦截/督办）' },
          { v: '0', n: '0 分 - 未评分（触发拦截）' },
        ]} />
      </Field>
      <Field label="回访记录 / 督办意见" full>
        <Area value={visitNote} onChange={setVisitNote} placeholder="填写电话回访结果或二次督办要求" />
      </Field>
    </div>
  </Modal>
}
