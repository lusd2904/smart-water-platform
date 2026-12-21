import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Tabs, Card, Table, Stat, Tag, Btn, Modal, Field, Input, Select,
  fmtN, fmtT, thisMonth,
} from './kit'

const ROOT = '/t82-rural-fee'

const STATUS_TONE = {
  正常收缴: 'green',
  暂停供水: 'red',
  待收缴: 'orange',
  已核销: 'green',
  待双签: 'orange',
  已减免: 'green',
  待双签拨付: 'purple',
  已拨付到账: 'green',
}

const statusTag = v => <Tag c={STATUS_TONE[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => st.data?.list || []

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}必须为有效数字`)
    return null
  }
  return n
}

const initClusterForm = plantId => ({
  plantId,
  clusterCode: '',
  villageName: '',
  householdCount: '40',
  unitPriceYuan: '2.60',
})

const initBillForm = plantId => ({
  plantId,
  clusterId: '',
  periodMonth: thisMonth(),
  billNo: '',
  volumeM3: '',
})

const initExemptForm = plantId => ({
  plantId,
  clusterId: '',
  periodMonth: thisMonth(),
  exemptNo: '',
  householdCode: '',
  householdName: '',
  exemptYuan: '',
})

const initTransferForm = plantId => ({
  plantId,
  periodMonth: thisMonth(),
  transferNo: '',
  voucherNo: '',
  grantYuan: '',
})

export default function RuralWaterFeeOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [tab, setTab] = useState('clusters')
  const [modal, setModal] = useState('')
  const [verifyTarget, setVerifyTarget] = useState(null)
  const [verifyForm, setVerifyForm] = useState({ paidYuan: '', bankReceiptNo: '' })
  const [clusterForm, setClusterForm] = useState(() => initClusterForm(''))
  const [billForm, setBillForm] = useState(() => initBillForm(''))
  const [exemptForm, setExemptForm] = useState(() => initExemptForm(''))
  const [transferForm, setTransferForm] = useState(() => initTransferForm(''))
  const [tick, setTick] = useState(0)
  const [run, busy] = useAct()

  const baseParams = useMemo(() => ({ plantId }), [plantId])
  const monthParams = useMemo(() => ({ plantId, periodMonth }), [plantId, periodMonth])

  const clustersSt = useLoad(() => biz.get(`${ROOT}/clusters`, baseParams), [plantId, tick])
  const billsSt = useLoad(() => biz.get(`${ROOT}/bills`, monthParams), [plantId, periodMonth, tick])
  const exemptsSt = useLoad(() => biz.get(`${ROOT}/exempts`, monthParams), [plantId, periodMonth, tick])
  const transfersSt = useLoad(() => biz.get(`${ROOT}/transfers`, monthParams), [plantId, periodMonth, tick])

  const clusters = listOf(clustersSt)
  const bills = listOf(billsSt)
  const exempts = listOf(exemptsSt)
  const transfers = listOf(transfersSt)

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(p.id, p.shortName || p.name || `厂站#${p.id}`))
    return m
  }, [plants])

  const clusterMap = useMemo(() => new Map(clusters.map(c => [c.id, c])), [clusters])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const closeVerify = () => setVerifyTarget(null)
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  useEffect(() => {
    if (!modal || !plants.length) return
    const pid = String(plantId || plants[0]?.id || '')
    if (!pid) return
    if (modal === 'cluster' && !clusterForm.plantId) setClusterForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'bill' && !billForm.plantId) setBillForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'exempt' && !exemptForm.plantId) setExemptForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'transfer' && !transferForm.plantId) setTransferForm(s => (s.plantId ? s : { ...s, plantId: pid }))
  }, [modal, plants, plantId, clusterForm.plantId, billForm.plantId, exemptForm.plantId, transferForm.plantId])

  const execAction = async (fn, okMsg, after) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (after) after()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'cluster') setClusterForm(initClusterForm(pid))
    if (kind === 'bill') setBillForm(initBillForm(pid))
    if (kind === 'exempt') setExemptForm(initExemptForm(pid))
    if (kind === 'transfer') setTransferForm(initTransferForm(pid))
    setModal(kind)
  }

  const openVerifyModal = row => {
    setVerifyTarget(row)
    setVerifyForm({
      paidYuan: row.receivableYuan != null ? String(row.receivableYuan) : '',
      bankReceiptNo: '',
    })
  }

  const normalClusterOptions = useMemo(() => ([
    { v: '', n: '请选择正常收缴联户' },
    ...clusters
      .filter(c => c.status === '正常收缴' && (!billForm.plantId || String(c.plantId) === String(billForm.plantId)))
      .map(c => ({ v: String(c.id), n: `${c.clusterCode} · ${c.villageName}（${fmtN(c.unitPriceYuan, 2)} 元/m³）` })),
  ]), [clusters, billForm.plantId])

  const exemptClusterOptions = useMemo(() => ([
    { v: '', n: '请选择所属农村联户' },
    ...clusters
      .filter(c => !exemptForm.plantId || String(c.plantId) === String(exemptForm.plantId))
      .map(c => ({ v: String(c.id), n: `${c.clusterCode} · ${c.villageName}` })),
  ]), [clusters, exemptForm.plantId])

  const previewReceivable = useMemo(() => {
    const clu = clusterMap.get(Number(billForm.clusterId))
    const vol = Number(billForm.volumeM3)
    if (!clu || !vol || vol <= 0) return null
    return Math.round(vol * Number(clu.unitPriceYuan || 0) * 100) / 100
  }, [clusterMap, billForm.clusterId, billForm.volumeM3])

  const stats = useMemo(() => {
    const normalClusters = clusters.filter(c => c.status === '正常收缴').length
    const receivableSum = bills.reduce((s, b) => s + (Number(b.receivableYuan) || 0), 0)
    const paidSum = bills.filter(b => b.status === '已核销').reduce((s, b) => s + (Number(b.paidYuan) || 0), 0)
    const approvedExemptSum = exempts.filter(e => e.status === '已减免').reduce((s, e) => s + (Number(e.exemptYuan) || 0), 0)
    const pendingExemptCount = exempts.filter(e => e.status === '待双签').length
    const approvedGrantSum = transfers.filter(t => t.status === '已拨付到账').reduce((s, t) => s + (Number(t.grantYuan) || 0), 0)
    const pendingTransferCount = transfers.filter(t => t.status === '待双签拨付').length
    return {
      normalClusters,
      receivableSum,
      paidSum,
      approvedExemptSum,
      pendingExemptCount,
      approvedGrantSum,
      pendingTransferCount,
    }
  }, [clusters, bills, exempts, transfers])

  const tabs = useMemo(() => [
    { k: 'clusters', n: '村级联户台账', c: clusters.length },
    { k: 'bills', n: '联户水费账单', c: bills.length },
    { k: 'exempts', n: '特困/五保减免', c: exempts.length },
    { k: 'transfers', n: '财政转移支付', c: transfers.length },
  ], [clusters.length, bills.length, exempts.length, transfers.length])

  const loadErr = [clustersSt, billsSt, exemptsSt, transfersSt].find(x => x.error)

  const clusterCols = [
    { k: 'clusterCode', t: '联户编码' },
    { k: 'plantId', t: '归属厂站', r: row => plantNameMap.get(row.plantId) || `厂站#${row.plantId}` },
    { k: 'villageName', t: '村组联户名称' },
    { k: 'householdCount', t: '联户数(户)', num: true, r: row => fmtN(row.householdCount, 0) },
    { k: 'unitPriceYuan', t: '执行水价(元/m³)', num: true, r: row => fmtN(row.unitPriceYuan, 2) },
    { k: 'status', t: '供水收缴状态', r: row => statusTag(row.status) },
  ]

  const billCols = [
    { k: 'billNo', t: '账单编号' },
    {
      k: 'clusterId',
      t: '关联联户',
      r: row => {
        const clu = clusterMap.get(row.clusterId)
        return clu ? `${clu.clusterCode} · ${clu.villageName}` : `联户#${row.clusterId}`
      },
    },
    { k: 'periodMonth', t: '账期月份' },
    { k: 'volumeM3', t: '用水量(m³)', num: true, r: row => fmtN(row.volumeM3, 2) },
    { k: 'receivableYuan', t: '应收水费(元)', num: true, r: row => fmtN(row.receivableYuan, 2) },
    { k: 'paidYuan', t: '实缴水费(元)', num: true, r: row => fmtN(row.paidYuan, 2) },
    { k: 'bankReceiptNo', t: '银行回单号', r: row => row.bankReceiptNo || '--' },
    { k: 'billedAt', t: '开账时间', r: row => fmtT(row.billedAt) },
    { k: 'creator', t: '制单人', r: row => row.creator || '--' },
    { k: 'reviewer', t: '核销复核人', r: row => row.reviewer || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待收缴' && (
        <Btn sm kind="ok" loading={busy} onClick={() => openVerifyModal(row)}>
          异人核销
        </Btn>
      ),
    },
  ]

  const exemptCols = [
    { k: 'exemptNo', t: '减免单号' },
    {
      k: 'clusterId',
      t: '所属联户',
      r: row => {
        const clu = clusterMap.get(row.clusterId)
        return clu ? `${clu.clusterCode} · ${clu.villageName}` : `联户#${row.clusterId}`
      },
    },
    { k: 'periodMonth', t: '账期月份' },
    { k: 'householdCode', t: '特困户号' },
    { k: 'householdName', t: '户主姓名' },
    { k: 'exemptYuan', t: '减免金额(元)', num: true, r: row => fmtN(row.exemptYuan, 2) },
    { k: 'applicant', t: '申请人', r: row => row.applicant || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/exempts/${row.id}/approve`, {}), '特困/五保户水费减免已异人双签通过')}
        >
          双签审批
        </Btn>
      ),
    },
  ]

  const transferCols = [
    { k: 'transferNo', t: '拨付单号' },
    { k: 'plantId', t: '归属厂站', r: row => plantNameMap.get(row.plantId) || `厂站#${row.plantId}` },
    { k: 'periodMonth', t: '账期月份' },
    { k: 'voucherNo', t: '财政凭证号' },
    { k: 'grantYuan', t: '拨付金额(元)', num: true, r: row => fmtN(row.grantYuan, 2) },
    { k: 'proposer', t: '申报人', r: row => row.proposer || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '拨付到账时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签拨付' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/transfers/${row.id}/approve`, {}), '县财政运维转移支付已双签拨付到账')}
        >
          双签拨付
        </Btn>
      ),
    },
  ]

  const submitCluster = () => {
    if (!Number(clusterForm.plantId)) {
      toast.err('请先选择归属厂站')
      return
    }
    const householdCount = parseRequiredNum(clusterForm.householdCount, '联户户数')
    if (householdCount === null) return
    const unitPriceYuan = parseRequiredNum(clusterForm.unitPriceYuan, '执行水价')
    if (unitPriceYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/clusters`, {
        plantId: Number(clusterForm.plantId),
        clusterCode: clusterForm.clusterCode.trim(),
        villageName: clusterForm.villageName.trim(),
        householdCount,
        unitPriceYuan,
      }),
      '农村联户台账已登记',
      closeModal,
    )
  }

  const submitBill = () => {
    if (!Number(billForm.plantId) || !Number(billForm.clusterId)) {
      toast.err('请先选择归属厂站与正常收缴联户')
      return
    }
    const volumeM3 = parseRequiredNum(billForm.volumeM3, '抄表用水量')
    if (volumeM3 === null) return
    execAction(
      () => biz.post(`${ROOT}/bills`, {
        plantId: Number(billForm.plantId),
        clusterId: Number(billForm.clusterId),
        periodMonth: billForm.periodMonth.trim(),
        billNo: billForm.billNo.trim(),
        volumeM3,
      }),
      '联户水费账单已生成',
      closeModal,
    )
  }

  const submitVerify = () => {
    if (!verifyTarget) return
    const paidYuan = parseRequiredNum(verifyForm.paidYuan, '实缴金额')
    if (paidYuan === null) return
    execAction(
      () => biz.put(`${ROOT}/bills/${verifyTarget.id}/verify`, {
        paidYuan,
        bankReceiptNo: verifyForm.bankReceiptNo.trim(),
      }),
      '水费账单已完成异人回单核销',
      closeVerify,
    )
  }

  const submitExempt = () => {
    if (!Number(exemptForm.plantId) || !Number(exemptForm.clusterId)) {
      toast.err('请先选择归属厂站与所属联户')
      return
    }
    const exemptYuan = parseRequiredNum(exemptForm.exemptYuan, '减免金额')
    if (exemptYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/exempts`, {
        plantId: Number(exemptForm.plantId),
        clusterId: Number(exemptForm.clusterId),
        periodMonth: exemptForm.periodMonth.trim(),
        exemptNo: exemptForm.exemptNo.trim(),
        householdCode: exemptForm.householdCode.trim(),
        householdName: exemptForm.householdName.trim(),
        exemptYuan,
      }),
      '特困/五保户水费减免申请已提交待双签',
      closeModal,
    )
  }

  const submitTransfer = () => {
    if (!Number(transferForm.plantId)) {
      toast.err('请先选择归属厂站')
      return
    }
    const grantYuan = parseRequiredNum(transferForm.grantYuan, '拨付金额')
    if (grantYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/transfers`, {
        plantId: Number(transferForm.plantId),
        periodMonth: transferForm.periodMonth.trim(),
        transferNo: transferForm.transferNo.trim(),
        voucherNo: transferForm.voucherNo.trim(),
        grantYuan,
      }),
      '财政运维转移支付申请已提交待双签拨付',
      closeModal,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">农村联户水费收缴与财政转移支付</h2>
          <p className="biz-muted">村级联户分摊开账与回单防重核销、特困/五保户单户封顶兜底减免双签、县财政运维补贴闭环拨付</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="村级联户台账" v={clusters.length} unit="个" tone="blue" sub={`正常收缴 ${stats.normalClusters} 个`} />
        <Stat k="联户应收水费" v={fmtN(stats.receivableSum, 2)} unit="元" tone="aqua" sub={`已核销 ${fmtN(stats.paidSum, 2)} 元`} />
        <Stat k="特困兜底减免" v={fmtN(stats.approvedExemptSum, 2)} unit="元" tone="orange" sub={`待双签 ${stats.pendingExemptCount} 户`} />
        <Stat k="财政运维拨付" v={fmtN(stats.approvedGrantSum, 2)} unit="元" tone="green" sub={`待拨付 ${stats.pendingTransferCount} 笔`} />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Input
          style={{ width: 150 }}
          placeholder="账期月份 YYYY-MM"
          value={periodMonth}
          onChange={setPeriodMonth}
        />
        {periodMonth && <Btn sm onClick={() => setPeriodMonth('')}>清除月份</Btn>}
      </FilterBar>

      <Tabs items={tabs} value={tab} onChange={setTab} />

      {tab === 'clusters' && (
        <Card
          title="村级联户台账"
          sub="仅正常收缴状态的联户允许按月生成分摊水费账单"
          ext={<Btn kind="pri" onClick={() => openModal('cluster')}>+ 新增农村联户</Btn>}
        >
          <Table columns={clusterCols} rows={clusters} loading={clustersSt.loading} empty="暂无村级联户台账" />
        </Card>
      )}

      {tab === 'bills' && (
        <Card
          title="联户分摊水费账单与回单核销"
          sub="同厂站同联户同月唯一防重，应收水费由服务端按水量 × 执行水价自动核算，核销须异人双签且银行回单全库唯一"
          ext={<Btn kind="pri" onClick={() => openModal('bill')}>+ 生成联户账单</Btn>}
        >
          <Table columns={billCols} rows={bills} loading={billsSt.loading} empty="暂无联户水费账单" />
        </Card>
      )}

      {tab === 'exempts' && (
        <Card
          title="特困/五保户兜底减免审批"
          sub="单户每月兜底封顶 200 元，同厂站同户同月防重，须异人双签审批"
          ext={<Btn kind="pri" onClick={() => openModal('exempt')}>+ 申报特困减免</Btn>}
        >
          <Table columns={exemptCols} rows={exempts} loading={exemptsSt.loading} empty="暂无特困减免记录" />
        </Card>
      )}

      {tab === 'transfers' && (
        <Card
          title="县财政运维转移支付双签拨付"
          sub="需同厂站当月存在联户账单且凭证号唯一；审批拨付前当月特困减免须全部双签闭环"
          ext={<Btn kind="pri" onClick={() => openModal('transfer')}>+ 申报财政转移支付</Btn>}
        >
          <Table columns={transferCols} rows={transfers} loading={transfersSt.loading} empty="暂无财政转移支付记录" />
        </Card>
      )}

      {modal === 'cluster' && (
        <Modal
          title="新增农村供水联户台账"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitCluster}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={clusterForm.plantId} onChange={v => setClusterForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="联户编码" req>
              <Input placeholder="例如 RF-CLU-2026-01" value={clusterForm.clusterCode} onChange={v => setClusterForm(s => ({ ...s, clusterCode: v }))} />
            </Field>
            <Field label="村组联户名称" req full>
              <Input placeholder="例如 青山村一组集中供水联户" value={clusterForm.villageName} onChange={v => setClusterForm(s => ({ ...s, villageName: v }))} />
            </Field>
            <Field label="联户户数（户）" req>
              <Input type="number" min="1" step="1" value={clusterForm.householdCount} onChange={v => setClusterForm(s => ({ ...s, householdCount: v }))} />
            </Field>
            <Field label="执行水价（元/m³）" req>
              <Input type="number" min="0.01" step="0.01" value={clusterForm.unitPriceYuan} onChange={v => setClusterForm(s => ({ ...s, unitPriceYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'bill' && (
        <Modal
          title="生成联户分摊水费账单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBill}>确认开账</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={billForm.plantId} onChange={v => setBillForm(s => ({ ...s, plantId: v, clusterId: '' }))} />
            </Field>
            <Field label="正常收缴联户" req>
              <Select value={billForm.clusterId} onChange={v => setBillForm(s => ({ ...s, clusterId: v }))} options={normalClusterOptions} />
            </Field>
            <Field label="账期月份" req hint="格式 YYYY-MM，同联户同月仅可开账一次">
              <Input placeholder="2026-04" value={billForm.periodMonth} onChange={v => setBillForm(s => ({ ...s, periodMonth: v }))} />
            </Field>
            <Field label="账单编号" req>
              <Input placeholder="例如 RF-BILL-202604-01" value={billForm.billNo} onChange={v => setBillForm(s => ({ ...s, billNo: v }))} />
            </Field>
            <Field label="抄表用水量（m³）" req full hint={previewReceivable != null ? `预计应收水费：${fmtN(previewReceivable, 2)} 元（以服务端核算为准）` : '提交后由服务端按联户执行水价强制核算应收金额'}>
              <Input type="number" min="0.01" step="0.01" placeholder="输入当月联户总表水量" value={billForm.volumeM3} onChange={v => setBillForm(s => ({ ...s, volumeM3: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {verifyTarget && (
        <Modal
          title={`异人回单核销 · ${verifyTarget.billNo}`}
          onClose={closeVerify}
          footer={(
            <>
              <Btn onClick={closeVerify}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitVerify}>确认核销</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="应收水费金额" hint="实缴金额须不低于应收金额 - 0.01 元，且不可由制单人自核">
              <Input value={`${fmtN(verifyTarget.receivableYuan, 2)} 元`} disabled onChange={() => {}} />
            </Field>
            <Field label="实缴金额（元）" req>
              <Input type="number" min="0.01" step="0.01" value={verifyForm.paidYuan} onChange={v => setVerifyForm(s => ({ ...s, paidYuan: v }))} />
            </Field>
            <Field label="银行回单号（全库唯一）" req full>
              <Input placeholder="输入唯一银行电子回单号" value={verifyForm.bankReceiptNo} onChange={v => setVerifyForm(s => ({ ...s, bankReceiptNo: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'exempt' && (
        <Modal
          title="申报特困/五保户水费兜底减免"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitExempt}>提交待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={exemptForm.plantId} onChange={v => setExemptForm(s => ({ ...s, plantId: v, clusterId: '' }))} />
            </Field>
            <Field label="所属联户" req>
              <Select value={exemptForm.clusterId} onChange={v => setExemptForm(s => ({ ...s, clusterId: v }))} options={exemptClusterOptions} />
            </Field>
            <Field label="账期月份" req>
              <Input placeholder="2026-04" value={exemptForm.periodMonth} onChange={v => setExemptForm(s => ({ ...s, periodMonth: v }))} />
            </Field>
            <Field label="减免单号" req>
              <Input placeholder="例如 RF-EX-202604-01" value={exemptForm.exemptNo} onChange={v => setExemptForm(s => ({ ...s, exemptNo: v }))} />
            </Field>
            <Field label="特困/五保户号" req hint="同厂站同户同月唯一防重">
              <Input placeholder="例如 HH-TK-001" value={exemptForm.householdCode} onChange={v => setExemptForm(s => ({ ...s, householdCode: v }))} />
            </Field>
            <Field label="户主姓名" req>
              <Input placeholder="输入户主真实姓名" value={exemptForm.householdName} onChange={v => setExemptForm(s => ({ ...s, householdName: v }))} />
            </Field>
            <Field label="减免金额（元）" req full hint="单户每月兜底减免封顶 200 元">
              <Input type="number" min="0.01" max="200" step="0.01" placeholder="1 ~ 200" value={exemptForm.exemptYuan} onChange={v => setExemptForm(s => ({ ...s, exemptYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'transfer' && (
        <Modal
          title="申报县财政运维转移支付"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTransfer}>提交待双签拨付</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={transferForm.plantId} onChange={v => setTransferForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="账期月份" req hint="当月须已生成联户水费账单，同厂站同月仅一笔">
              <Input placeholder="2026-04" value={transferForm.periodMonth} onChange={v => setTransferForm(s => ({ ...s, periodMonth: v }))} />
            </Field>
            <Field label="拨付单号" req>
              <Input placeholder="例如 RF-TR-202604-01" value={transferForm.transferNo} onChange={v => setTransferForm(s => ({ ...s, transferNo: v }))} />
            </Field>
            <Field label="财政凭证号（唯一）" req>
              <Input placeholder="例如 CZ-ZY-202604-01" value={transferForm.voucherNo} onChange={v => setTransferForm(s => ({ ...s, voucherNo: v }))} />
            </Field>
            <Field label="拨付金额（元）" req full hint="双签审批前须确认该厂站当月特困减免单已全部审批闭环">
              <Input type="number" min="0.01" step="0.01" placeholder="输入财政转移支付金额" value={transferForm.grantYuan} onChange={v => setTransferForm(s => ({ ...s, grantYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
