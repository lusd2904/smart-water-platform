import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, toast, fmtN, fmtT,
} from './kit'

const ROOT = '/t81-cis-credit'

const TABS = [
  { k: 'accounts', n: '欠费与保供台账' },
  { k: 'notices', n: '催缴送达记录' },
  { k: 'shutoffs', n: '停水令双签' },
  { k: 'waivers', n: '减免与缴费复水' },
]

const CUSTOMER_TYPE_OPTIONS = [
  { v: '居民', n: '居民' },
  { v: '工商', n: '工商' },
  { v: '医院学校消防', n: '医院学校消防（强制保供禁停）' },
]

const CHANNEL_OPTIONS = [
  { v: '短信', n: '短信' },
  { v: '上门送达', n: '上门送达' },
  { v: '挂号函', n: '挂号函' },
]

const WAIVER_ACTION_OPTIONS = [
  { v: '违约金减免', n: '违约金减免' },
  { v: '缴费复水', n: '缴费复水' },
]

const STATUS_MAP = {
  欠费催缴中: '欠费催缴中',
  已停水: '已停水',
  已结清复供: '已结清复供',
  待双签: '待双签',
  已执行停水: '已执行停水',
  已复水闭环: '已复水闭环',
  已核销: '已核销',
}

const STATUS_COLOR = {
  欠费催缴中: 'orange',
  已停水: 'red',
  已结清复供: 'green',
  待双签: 'orange',
  已执行停水: 'red',
  已复水闭环: 'green',
  已核销: 'green',
}

const numOf = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const statusText = v => STATUS_MAP[v] || '其他状态'
const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{statusText(v)}</Tag>
const listOf = st => Array.isArray(st?.data?.list) ? st.data.list : []

const initAccountForm = plantId => ({
  plantId,
  accountNo: '',
  customerName: '',
  customerType: '工商',
  isLifeline: false,
  arrearsYuan: '',
  lateFeeYuan: '0',
  overdueDays: '0',
})

const initNoticeForm = plantId => ({
  plantId,
  accountId: '',
  noticeNo: '',
  channel: '短信',
})

const initShutoffForm = plantId => ({
  plantId,
  accountId: '',
  orderNo: '',
  reason: '',
})

const initWaiverForm = plantId => ({
  plantId,
  accountId: '',
  recordNo: '',
  actionType: '违约金减免',
  waiveYuan: '',
  paidYuan: '',
  bankReceiptNo: '',
})

export default function CisArrearsGateOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('accounts')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [accountForm, setAccountForm] = useState(() => initAccountForm(''))
  const [noticeForm, setNoticeForm] = useState(() => initNoticeForm(''))
  const [shutoffForm, setShutoffForm] = useState(() => initShutoffForm(''))
  const [waiverForm, setWaiverForm] = useState(() => initWaiverForm(''))
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const accountsSt = useLoad(() => biz.get(ROOT + '/accounts', params), [plantId, tick])
  const noticesSt = useLoad(() => biz.get(ROOT + '/notices', params), [plantId, tick])
  const shutoffsSt = useLoad(() => biz.get(ROOT + '/shutoffs', params), [plantId, tick])
  const waiversSt = useLoad(() => biz.get(ROOT + '/waivers', params), [plantId, tick])

  const accounts = listOf(accountsSt)
  const notices = listOf(noticesSt)
  const shutoffs = listOf(shutoffsSt)
  const waivers = listOf(waiversSt)

  const accountMap = useMemo(() => new Map(accounts.map(x => [x.id, x])), [accounts])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'account') setAccountForm(initAccountForm(pid))
    if (kind === 'notice') setNoticeForm(initNoticeForm(pid))
    if (kind === 'shutoff') setShutoffForm(initShutoffForm(pid))
    if (kind === 'waiver') setWaiverForm(initWaiverForm(pid))
    setModal(kind)
  }

  useEffect(() => {
    if (!modal || plants.length === 0) return
    const pid = String(plantId || plants[0]?.id || '')
    if (!pid) return
    if (modal === 'account' && !accountForm.plantId) setAccountForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'notice' && !noticeForm.plantId) setNoticeForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'shutoff' && !shutoffForm.plantId) setShutoffForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'waiver' && !waiverForm.plantId) setWaiverForm(s => (s.plantId ? s : { ...s, plantId: pid }))
  }, [modal, plants, plantId, accountForm.plantId, noticeForm.plantId, shutoffForm.plantId, waiverForm.plantId])

  const lifelineCount = accounts.filter(x => Boolean(x.isLifeline) || x.customerType === '医院学校消防').length
  const shutoffCount = accounts.filter(x => x.status === '已停水').length
  const restoredCount = accounts.filter(x => x.status === '已结清复供').length
  const pendingShutoffCount = shutoffs.filter(x => x.status === '待双签').length
  const pendingWaiverCount = waivers.filter(x => x.status === '待双签').length
  const totalArrearsYuan = accounts.reduce((sum, x) => sum + numOf(x.arrearsYuan) + numOf(x.lateFeeYuan), 0)

  const loadErr = [accountsSt, noticesSt, shutoffsSt, waiversSt].find(x => x.error)

  const activeNoticeAccounts = useMemo(() => ([
    { v: '', n: '请选择欠费户' },
    ...accounts
      .filter(x => x.status !== '已结清复供' && (!noticeForm.plantId || String(x.plantId) === String(noticeForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.accountNo} · ${x.customerName}（已催缴 ${numOf(x.noticeCount)} 次 / 逾期 ${numOf(x.overdueDays)} 天）`,
      })),
  ]), [accounts, noticeForm.plantId])

  const shutoffAccountOptions = useMemo(() => ([
    { v: '', n: '请选择欠费催缴中账户' },
    ...accounts
      .filter(x => x.status === '欠费催缴中' && (!shutoffForm.plantId || String(x.plantId) === String(shutoffForm.plantId)))
      .map(x => {
        const locked = Boolean(x.isLifeline) || x.customerType === '医院学校消防'
        const flag = locked ? ' [保供禁停锁]' : ` [催缴${numOf(x.noticeCount)}次/逾期${numOf(x.overdueDays)}天]`
        return { v: String(x.id), n: `${x.accountNo} · ${x.customerName}${flag}` }
      }),
  ]), [accounts, shutoffForm.plantId])

  const waiverAccountOptions = useMemo(() => ([
    { v: '', n: '请选择待减免或待缴费复水账户' },
    ...accounts
      .filter(x => x.status !== '已结清复供' && (!waiverForm.plantId || String(x.plantId) === String(waiverForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.accountNo} · ${x.customerName}（欠费 ${fmtN(numOf(x.arrearsYuan), 2)} + 违约金 ${fmtN(numOf(x.lateFeeYuan), 2)} 元）`,
      })),
  ]), [accounts, waiverForm.plantId])

  const selectedWaiverAccount = accountMap.get(numOf(waiverForm.accountId))

  const accountLabel = accountId => {
    const acc = accountMap.get(accountId)
    return acc ? `${acc.accountNo} · ${acc.customerName}` : `#${numOf(accountId)}`
  }

  const accountCols = [
    { k: 'accountNo', t: '水费户号' },
    { k: 'customerName', t: '客户名称' },
    {
      k: 'customerType',
      t: '客户类型',
      r: row => <Tag c={row.customerType === '医院学校消防' ? 'red' : row.customerType === '工商' ? 'blue' : 'gray'}>{row.customerType || '--'}</Tag>,
    },
    {
      k: 'isLifeline',
      t: '保供禁停锁',
      r: row => (Boolean(row.isLifeline) || row.customerType === '医院学校消防')
        ? <Tag c="red">禁停红线锁定</Tag>
        : <Tag c="gray">常规管控</Tag>,
    },
    { k: 'arrearsYuan', t: '欠费本金(元)', num: true, r: row => fmtN(numOf(row.arrearsYuan), 2) },
    { k: 'lateFeeYuan', t: '违约金(元)', num: true, r: row => fmtN(numOf(row.lateFeeYuan), 2) },
    { k: 'overdueDays', t: '逾期天数', num: true, r: row => `${numOf(row.overdueDays)} 天` },
    { k: 'noticeCount', t: '催缴次数', num: true, r: row => `${numOf(row.noticeCount)} 次` },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const noticeCols = [
    { k: 'noticeNo', t: '催缴单号' },
    { k: 'accountId', t: '关联欠费户', r: row => accountLabel(row.accountId) },
    { k: 'channel', t: '送达渠道', r: row => <Tag c="blue">{row.channel || '--'}</Tag> },
    { k: 'sentAt', t: '送达时间', r: row => fmtT(row.sentAt) },
    { k: 'operator', t: '经办人', r: row => row.operator || '--' },
  ]

  const shutoffCols = [
    { k: 'orderNo', t: '停水令编号' },
    { k: 'accountId', t: '关联欠费户', r: row => accountLabel(row.accountId) },
    { k: 'reason', t: '停水事由', r: row => row.reason || '--' },
    { k: 'proposer', t: '提请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '批准停水时间', r: row => fmtT(row.approvedAt) },
    { k: 'restoredAt', t: '复水闭环时间', r: row => fmtT(row.restoredAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签' && (
        <Btn
          sm
          kind="danger"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/shutoffs/${row.id}/approve`, {}), '停水令已完成异人双签并更新账户为已停水')}
        >
          异人双签停水
        </Btn>
      ),
    },
  ]

  const waiverCols = [
    { k: 'recordNo', t: '业务单号' },
    { k: 'accountId', t: '关联欠费户', r: row => accountLabel(row.accountId) },
    {
      k: 'actionType',
      t: '业务类型',
      r: row => <Tag c={row.actionType === '缴费复水' ? 'purple' : 'blue'}>{row.actionType || '--'}</Tag>,
    },
    { k: 'waiveYuan', t: '减免违约金(元)', num: true, r: row => fmtN(numOf(row.waiveYuan), 2) },
    { k: 'paidYuan', t: '实缴金额(元)', num: true, r: row => fmtN(numOf(row.paidYuan), 2) },
    { k: 'bankReceiptNo', t: '银行回单号', r: row => row.bankReceiptNo || '--' },
    { k: 'proposer', t: '提请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '核销时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(
            () => biz.put(`${ROOT}/waivers/${row.id}/approve`, {}),
            row.actionType === '缴费复水' ? '缴费回单已异人双签核销并完成复水闭环' : '违约金减免已异人双签核销',
          )}
        >
          异人双签核销
        </Btn>
      ),
    },
  ]

  const submitAccount = () => {
    const pid = parseReqNum(accountForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const arrearsYuan = parseReqNum(accountForm.arrearsYuan)
    if (!Number.isFinite(arrearsYuan) || arrearsYuan <= 0) {
      toast.err('请输入大于 0 的有效欠费本金')
      return
    }
    const lateFeeRaw = String(accountForm.lateFeeYuan ?? '').trim()
    const lateFeeYuan = lateFeeRaw === '' ? 0 : Number(lateFeeRaw)
    if (!Number.isFinite(lateFeeYuan) || lateFeeYuan < 0) {
      toast.err('请输入有效的违约金金额')
      return
    }
    const overdueRaw = String(accountForm.overdueDays ?? '').trim()
    const overdueDays = overdueRaw === '' ? 0 : Number(overdueRaw)
    if (!Number.isInteger(overdueDays) || overdueDays < 0) {
      toast.err('请输入有效的非负整数逾期天数')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/accounts`, {
        plantId: pid,
        accountNo: accountForm.accountNo.trim(),
        customerName: accountForm.customerName.trim(),
        customerType: accountForm.customerType,
        isLifeline: accountForm.customerType === '医院学校消防' ? true : Boolean(accountForm.isLifeline),
        arrearsYuan,
        lateFeeYuan,
        overdueDays,
      }),
      '欠费户档案已登记',
      true,
    )
  }

  const submitNotice = () => {
    const pid = parseReqNum(noticeForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const aid = parseReqNum(noticeForm.accountId)
    if (!Number.isInteger(aid) || aid <= 0) {
      toast.err('请选择关联欠费户')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/notices`, {
        plantId: pid,
        accountId: aid,
        noticeNo: noticeForm.noticeNo.trim(),
        channel: noticeForm.channel,
      }),
      '催缴送达记录已登记并累计催缴次数',
      true,
    )
  }

  const submitShutoff = () => {
    const pid = parseReqNum(shutoffForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const aid = parseReqNum(shutoffForm.accountId)
    if (!Number.isInteger(aid) || aid <= 0) {
      toast.err('请选择关联欠费户')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/shutoffs`, {
        plantId: pid,
        accountId: aid,
        orderNo: shutoffForm.orderNo.trim(),
        reason: shutoffForm.reason.trim(),
      }),
      '停水令已提交待异人双签审批',
      true,
    )
  }

  const submitWaiver = () => {
    const pid = parseReqNum(waiverForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const aid = parseReqNum(waiverForm.accountId)
    if (!Number.isInteger(aid) || aid <= 0) {
      toast.err('请选择关联欠费户')
      return
    }
    const isRestore = waiverForm.actionType === '缴费复水'
    let waiveYuan = 0
    let paidYuan = 0
    if (isRestore) {
      paidYuan = parseReqNum(waiverForm.paidYuan)
      if (!Number.isFinite(paidYuan) || paidYuan <= 0) {
        toast.err('请输入大于 0 的有效实缴金额')
        return
      }
      if (!waiverForm.bankReceiptNo.trim()) {
        toast.err('请输入银行回单号')
        return
      }
    } else {
      waiveYuan = parseReqNum(waiverForm.waiveYuan)
      if (!Number.isFinite(waiveYuan) || waiveYuan <= 0) {
        toast.err('请输入大于 0 的有效减免违约金金额')
        return
      }
    }
    return execAction(
      () => biz.post(`${ROOT}/waivers`, {
        plantId: pid,
        accountId: aid,
        recordNo: waiverForm.recordNo.trim(),
        actionType: waiverForm.actionType,
        waiveYuan,
        paidYuan,
        bankReceiptNo: isRestore ? waiverForm.bankReceiptNo.trim() : '',
      }),
      isRestore ? '缴费复水申请已提交待双签核销' : '违约金减免申请已提交待双签核销',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">供水欠费催缴与复水管控</h2>
          <p className="biz-muted">欠费户档案与医院/学校/消防保供禁停红线锁、满次催缴停水令双签、违约金减免与银行回单防重复水闭环</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="欠费台账户数" v={accounts.length} unit="户" tone="blue" sub={`保供禁停锁 ${lifelineCount} 户`} />
        <Stat k="应收欠费与违约金" v={fmtN(totalArrearsYuan, 2)} unit="元" tone="orange" sub={`累计催缴 ${notices.length} 次`} />
        <Stat k="已执行停水户" v={shutoffCount} unit="户" tone="red" sub={`待双签停水令 ${pendingShutoffCount} 份`} />
        <Stat k="已结清复供户" v={restoredCount} unit="户" tone="green" sub={`待双签减免/复水 ${pendingWaiverCount} 份`} />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'accounts' && (
        <Card
          title="欠费与保供台账"
          sub="医院、学校、消防等民生保供户由服务端强制锁定禁停红线，任何流程均不得执行停水"
          ext={<Btn kind="pri" onClick={() => openModal('account')}>+ 欠费户建档</Btn>}
        >
          <Table columns={accountCols} rows={accounts} loading={accountsSt.loading} empty="暂无欠费户台账记录" />
        </Card>
      )}

      {tab === 'notices' && (
        <Card
          title="催缴送达记录"
          sub="每次登记有效送达记录自动原子递增欠费户催缴次数，送达时间由服务端强制记录"
          ext={<Btn kind="pri" onClick={() => openModal('notice')}>+ 登记催缴送达</Btn>}
        >
          <Table columns={noticeCols} rows={notices} loading={noticesSt.loading} empty="暂无催缴送达记录" />
        </Card>
      )}

      {tab === 'shutoffs' && (
        <Card
          title="停水令双签"
          sub="须同时满足非保供户、满 2 次催缴、逾期满 30 天且无在途待双签单，审批强制异人双签"
          ext={<Btn kind="pri" onClick={() => openModal('shutoff')}>+ 发起停水令</Btn>}
        >
          <Table columns={shutoffCols} rows={shutoffs} loading={shutoffsSt.loading} empty="暂无停水令记录" />
        </Card>
      )}

      {tab === 'waivers' && (
        <Card
          title="减免与缴费复水"
          sub="违约金减免防超额负值；缴费复水校验银行回单全库唯一且足额缴清后自动清零欠费并复水闭环"
          ext={<Btn kind="pri" onClick={() => openModal('waiver')}>+ 发起减免/缴费复水</Btn>}
        >
          <Table columns={waiverCols} rows={waivers} loading={waiversSt.loading} empty="暂无减免与缴费复水记录" />
        </Card>
      )}

      {modal === 'account' && (
        <Modal
          title="新建供水欠费户档案"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitAccount}>确认建档</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={accountForm.plantId} onChange={v => setAccountForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="水费户号" req>
              <Input placeholder="例如 CC-BIZ-202601" value={accountForm.accountNo} onChange={v => setAccountForm(s => ({ ...s, accountNo: v }))} />
            </Field>
            <Field label="客户名称" req>
              <Input placeholder="单位或居民户名称" value={accountForm.customerName} onChange={v => setAccountForm(s => ({ ...s, customerName: v }))} />
            </Field>
            <Field label="客户类型" req>
              <Select
                value={accountForm.customerType}
                onChange={v => setAccountForm(s => ({
                  ...s,
                  customerType: v,
                  isLifeline: v === '医院学校消防' ? true : s.isLifeline,
                }))}
                options={CUSTOMER_TYPE_OPTIONS}
              />
            </Field>
            <Field label="欠费本金（元）" req>
              <Input type="number" min="0.01" step="0.01" value={accountForm.arrearsYuan} onChange={v => setAccountForm(s => ({ ...s, arrearsYuan: v }))} />
            </Field>
            <Field label="违约金（元）">
              <Input type="number" min="0" step="0.01" value={accountForm.lateFeeYuan} onChange={v => setAccountForm(s => ({ ...s, lateFeeYuan: v }))} />
            </Field>
            <Field label="逾期天数（天）">
              <Input type="number" min="0" step="1" value={accountForm.overdueDays} onChange={v => setAccountForm(s => ({ ...s, overdueDays: v }))} />
            </Field>
            <Field label="民生保供禁停锁">
              <Check
                checked={accountForm.customerType === '医院学校消防' || accountForm.isLifeline}
                disabled={accountForm.customerType === '医院学校消防'}
                onChange={v => setAccountForm(s => ({ ...s, isLifeline: v }))}
              >
                锁定为民生保供禁停户
              </Check>
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'notice' && (
        <Modal
          title="登记欠费催缴送达记录"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitNotice}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={noticeForm.plantId} onChange={v => setNoticeForm(s => ({ ...s, plantId: v, accountId: '' }))} />
            </Field>
            <Field label="关联欠费户" req>
              <Select value={noticeForm.accountId} onChange={v => setNoticeForm(s => ({ ...s, accountId: v }))} options={activeNoticeAccounts} />
            </Field>
            <Field label="催缴单号" req>
              <Input placeholder="例如 CC-NT-202601" value={noticeForm.noticeNo} onChange={v => setNoticeForm(s => ({ ...s, noticeNo: v }))} />
            </Field>
            <Field label="送达渠道" req>
              <Select value={noticeForm.channel} onChange={v => setNoticeForm(s => ({ ...s, channel: v }))} options={CHANNEL_OPTIONS} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'shutoff' && (
        <Modal
          title="发起欠费停水令双签申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitShutoff}>提交双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={shutoffForm.plantId} onChange={v => setShutoffForm(s => ({ ...s, plantId: v, accountId: '' }))} />
            </Field>
            <Field label="关联欠费户" req>
              <Select value={shutoffForm.accountId} onChange={v => setShutoffForm(s => ({ ...s, accountId: v }))} options={shutoffAccountOptions} />
            </Field>
            <Field label="停水令编号" req full>
              <Input placeholder="例如 CC-SO-202601" value={shutoffForm.orderNo} onChange={v => setShutoffForm(s => ({ ...s, orderNo: v }))} />
            </Field>
            <Field label="停水事由与催缴说明" req full>
              <Area rows={3} placeholder="注明催缴送达情况、逾期天数与现场关阀风险评估" value={shutoffForm.reason} onChange={v => setShutoffForm(s => ({ ...s, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'waiver' && (
        <Modal
          title="发起违约金减免 / 缴费复水申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitWaiver}>提交双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={waiverForm.plantId} onChange={v => setWaiverForm(s => ({ ...s, plantId: v, accountId: '' }))} />
            </Field>
            <Field label="关联欠费户" req>
              <Select value={waiverForm.accountId} onChange={v => setWaiverForm(s => ({ ...s, accountId: v }))} options={waiverAccountOptions} />
            </Field>
            <Field label="业务单号" req>
              <Input placeholder="例如 CC-WV-202601" value={waiverForm.recordNo} onChange={v => setWaiverForm(s => ({ ...s, recordNo: v }))} />
            </Field>
            <Field label="业务类型" req>
              <Select value={waiverForm.actionType} onChange={v => setWaiverForm(s => ({ ...s, actionType: v }))} options={WAIVER_ACTION_OPTIONS} />
            </Field>
            {waiverForm.actionType === '违约金减免' ? (
              <Field
                label="减免违约金（元）"
                req
                full
                hint={selectedWaiverAccount ? `当前应缴违约金上限：${fmtN(numOf(selectedWaiverAccount.lateFeeYuan), 2)} 元` : '不得超过账户当前应缴违约金'}
              >
                <Input type="number" min="0.01" step="0.01" value={waiverForm.waiveYuan} onChange={v => setWaiverForm(s => ({ ...s, waiveYuan: v }))} />
              </Field>
            ) : (
              <>
                <Field
                  label="实缴金额（元）"
                  req
                  hint={selectedWaiverAccount
                    ? `应结清总额：${fmtN(numOf(selectedWaiverAccount.arrearsYuan) + numOf(selectedWaiverAccount.lateFeeYuan), 2)} 元`
                    : '须足额结清欠费本金与违约金'}
                >
                  <Input type="number" min="0.01" step="0.01" value={waiverForm.paidYuan} onChange={v => setWaiverForm(s => ({ ...s, paidYuan: v }))} />
                </Field>
                <Field label="银行回单号（全库防重）" req>
                  <Input placeholder="输入唯一银行电子回单号" value={waiverForm.bankReceiptNo} onChange={v => setWaiverForm(s => ({ ...s, bankReceiptNo: v }))} />
                </Field>
              </>
            )}
          </div>
        </Modal>
      )}
    </div>
  )
}
