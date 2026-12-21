import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT,
} from './kit'

const API = '/t76-water-insure'

const POLICY_TYPES = ['财产一切险', '公众责任险', '机损险', '工程险']

const STATUS_LABEL = {
  待生效: '待生效',
  有效在保: '有效在保',
  已脱保: '已脱保',
  已续保归档: '已续保归档',
  待理赔: '待理赔',
  已核赔待打款: '已核赔待打款',
  已赔付: '已赔付',
  已驳回: '已驳回',
  待复核: '待复核',
  已核销: '已核销',
  待审批: '待审批',
  已完成续保: '已完成续保',
}

const STATUS_TONE = {
  待生效: 'blue',
  有效在保: 'green',
  已脱保: 'red',
  已续保归档: 'gray',
  待理赔: 'orange',
  已核赔待打款: 'blue',
  已赔付: 'green',
  已驳回: 'red',
  待复核: 'orange',
  已核销: 'green',
  待审批: 'orange',
  已完成续保: 'green',
}

function renderStatus(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'}>{STATUS_LABEL[v] || '其他状态'}</Tag>
}

function toISO(localStr) {
  if (!localStr) return null
  const d = new Date(localStr)
  return isNaN(d.getTime()) ? null : d.toISOString()
}

function defaultRange() {
  const pad = n => String(n).padStart(2, '0')
  const fmt = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
  const start = new Date()
  const end = new Date()
  end.setFullYear(end.getFullYear() + 1)
  return { start: fmt(start), end: fmt(end) }
}

export default function WaterAssetInsureOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('policies')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const policiesSt = useLoad(() => biz.get(`${API}/policies`, { plantId }), [plantId])
  const claimsSt = useLoad(() => biz.get(`${API}/claims`, { plantId }), [plantId])
  const payoutsSt = useLoad(() => biz.get(`${API}/payouts`, { plantId }), [plantId])
  const renewalsSt = useLoad(() => biz.get(`${API}/renewals`, { plantId }), [plantId])

  const policies = policiesSt.data?.list || []
  const claims = claimsSt.data?.list || []
  const payouts = payoutsSt.data?.list || []
  const renewals = renewalsSt.data?.list || []

  const reloadAll = () => {
    policiesSt.reload()
    claimsSt.reload()
    payoutsSt.reload()
    renewalsSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const policyMap = useMemo(() => {
    const m = {}
    policies.forEach(p => { m[p.id] = p })
    return m
  }, [policies])

  const claimMap = useMemo(() => {
    const m = {}
    claims.forEach(c => { m[c.id] = c })
    return m
  }, [claims])

  const initForm = useMemo(() => {
    const { start, end } = defaultRange()
    return {
      plantId: '',
      policyNo: '',
      insurerName: '',
      policyType: POLICY_TYPES[0],
      coverageYuan: '1000000',
      deductibleYuan: '10000',
      startAt: start,
      endAt: end,
      policyId: '',
      claimNo: '',
      incidentDesc: '',
      assessedLossYuan: '',
      claimId: '',
      bankReceiptNo: '',
      amountYuan: '',
      oldPolicyId: '',
      newPolicyNo: '',
      newCoverageYuan: '1200000',
      newDeductibleYuan: '10000',
      newEndAt: end,
    }
  }, [])

  const [form, setForm] = useState(initForm)
  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const openModal = kind => {
    const { start, end } = defaultRange()
    const defPlant = String(plantId || plants[0]?.id || '')
    setForm({
      ...initForm,
      plantId: defPlant,
      startAt: start,
      endAt: end,
      newEndAt: end,
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      setForm(prev => (prev.plantId ? prev : { ...prev, plantId: String(plantId || plants[0].id) }))
    }
  }, [modal, form.plantId, plants, plantId])

  const scopedPolicies = useMemo(
    () => policies.filter(p => !form.plantId || Number(p.plantId) === Number(form.plantId)),
    [policies, form.plantId],
  )
  const activePolicies = useMemo(
    () => scopedPolicies.filter(p => p.status === '有效在保'),
    [scopedPolicies],
  )
  const renewablePolicies = useMemo(
    () => scopedPolicies.filter(p => p.status === '有效在保' || p.status === '已脱保'),
    [scopedPolicies],
  )
  const approvedClaims = useMemo(
    () => claims.filter(c => c.status === '已核赔待打款' && (!form.plantId || Number(c.plantId) === Number(form.plantId))),
    [claims, form.plantId],
  )

  const policyOptions = useMemo(
    () => [{ v: '', n: '请选择有效保单' }, ...activePolicies.map(p => ({ v: String(p.id), n: `${p.policyNo}（${p.policyType} / 余额 ${fmtN(p.remainingYuan)} 元）` }))],
    [activePolicies],
  )
  const renewPolicyOptions = useMemo(
    () => [{ v: '', n: '请选择待续保保单' }, ...renewablePolicies.map(p => ({ v: String(p.id), n: `${p.policyNo}（${STATUS_LABEL[p.status] || '其他状态'}）` }))],
    [renewablePolicies],
  )
  const approvedClaimOptions = useMemo(
    () => [{ v: '', n: '请选择已核赔待打款理赔单' }, ...approvedClaims.map(c => ({ v: String(c.id), n: `${c.claimNo}（应赔 ${fmtN(c.payableYuan)} 元）` }))],
    [approvedClaims],
  )

  const stats = useMemo(() => {
    const activeList = policies.filter(p => p.status === '有效在保')
    const remainTotal = activeList.reduce((acc, p) => acc + (Number(p.remainingYuan) || 0), 0)
    const pendingClaims = claims.filter(c => c.status === '待理赔' || c.status === '已核赔待打款').length
    const pendingSign = payouts.filter(p => p.status === '待复核').length + renewals.filter(r => r.status === '待审批').length
    return {
      activeCount: activeList.length,
      lapsedCount: policies.filter(p => p.status === '已脱保').length,
      remainTotal,
      pendingClaims,
      pendingSign,
    }
  }, [policies, claims, payouts, renewals])

  const handleSubmit = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'policy') {
      ok = await run(() => biz.post(`${API}/policies`, {
        plantId: pid,
        policyNo: form.policyNo,
        insurerName: form.insurerName,
        policyType: form.policyType,
        coverageYuan: Number(form.coverageYuan),
        deductibleYuan: Number(form.deductibleYuan),
        startAt: toISO(form.startAt),
        endAt: toISO(form.endAt),
      }), '保单台账已登记')
    } else if (modal === 'claim') {
      ok = await run(() => biz.post(`${API}/claims`, {
        plantId: pid,
        policyId: Number(form.policyId),
        claimNo: form.claimNo,
        incidentDesc: form.incidentDesc,
        assessedLossYuan: Number(form.assessedLossYuan),
      }), '出险理赔单已提交')
    } else if (modal === 'payout') {
      ok = await run(() => biz.post(`${API}/payouts`, {
        plantId: pid,
        claimId: Number(form.claimId),
        bankReceiptNo: form.bankReceiptNo,
        amountYuan: Number(form.amountYuan),
      }), '银行回单已登记，等待异人复核')
    } else if (modal === 'renewal') {
      ok = await run(() => biz.post(`${API}/renewals`, {
        plantId: pid,
        oldPolicyId: Number(form.oldPolicyId),
        newPolicyNo: form.newPolicyNo,
        newCoverageYuan: Number(form.newCoverageYuan),
        newDeductibleYuan: Number(form.newDeductibleYuan),
        newEndAt: toISO(form.newEndAt),
      }), '续保申请已提交审批')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleApproveClaim = async row => {
    const ok = await run(() => biz.put(`${API}/claims/${row.id}/approve`, {}), '核赔扣减保额已完成')
    if (ok) reloadAll()
  }

  const handleVerifyPayout = async row => {
    const ok = await run(() => biz.put(`${API}/payouts/${row.id}/verify`, {}), '银行回单双签核销已完成')
    if (ok) reloadAll()
  }

  const handleApproveRenewal = async row => {
    const ok = await run(() => biz.put(`${API}/renewals/${row.id}/approve`, {}), '续保审批通过，新旧保单已原子切换')
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    if (tab === 'policies') {
      return [
        { k: 'policyNo', t: '保单号' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'policyType', t: '险种类型' },
        { k: 'insurerName', t: '承保机构' },
        { k: 'coverageYuan', t: '总保额（元）', num: true, r: r => fmtN(r.coverageYuan) },
        { k: 'remainingYuan', t: '剩余保额（元）', num: true, r: r => fmtN(r.remainingYuan) },
        { k: 'deductibleYuan', t: '免赔额（元）', num: true, r: r => fmtN(r.deductibleYuan) },
        { k: 'period', t: '保险期限', r: r => `${fmtT(r.startAt)} ~ ${fmtT(r.endAt)}` },
        { k: 'status', t: '保单状态', r: r => renderStatus(r.status) },
      ]
    }
    if (tab === 'claims') {
      return [
        { k: 'claimNo', t: '理赔单号' },
        { k: 'policyId', t: '关联保单', r: r => policyMap[r.policyId]?.policyNo || `保单#${r.policyId}` },
        { k: 'incidentDesc', t: '出险说明' },
        { k: 'assessedLossYuan', t: '定损金额（元）', num: true, r: r => fmtN(r.assessedLossYuan) },
        { k: 'deductibleApplied', t: '适用免赔（元）', num: true, r: r => fmtN(r.deductibleApplied) },
        { k: 'payableYuan', t: '应赔金额（元）', num: true, r: r => fmtN(r.payableYuan) },
        { k: 'occurredAt', t: '出险时间', r: r => fmtT(r.occurredAt) },
        { k: 'reporter', t: '报案人' },
        { k: 'status', t: '理赔状态', r: r => renderStatus(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => r.status === '待理赔' ? (
            <Btn sm kind="pri" loading={busy} onClick={() => handleApproveClaim(r)}>核赔扣减</Btn>
          ) : null,
        },
      ]
    }
    if (tab === 'payouts') {
      return [
        { k: 'bankReceiptNo', t: '银行回单号' },
        { k: 'claimId', t: '关联理赔单', r: r => claimMap[r.claimId]?.claimNo || `理赔#${r.claimId}` },
        { k: 'amountYuan', t: '打款金额（元）', num: true, r: r => fmtN(r.amountYuan) },
        { k: 'creator', t: '制单人' },
        { k: 'reviewer', t: '复核人', r: r => r.reviewer || '--' },
        { k: 'verifiedAt', t: '核销时间', r: r => fmtT(r.verifiedAt) },
        { k: 'status', t: '核销状态', r: r => renderStatus(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => r.status === '待复核' ? (
            <Btn sm kind="ok" loading={busy} onClick={() => handleVerifyPayout(r)}>双签核销</Btn>
          ) : null,
        },
      ]
    }
    return [
      { k: 'newPolicyNo', t: '新保单号' },
      { k: 'oldPolicyId', t: '原保单', r: r => policyMap[r.oldPolicyId]?.policyNo || `保单#${r.oldPolicyId}` },
      { k: 'newCoverageYuan', t: '新保额（元）', num: true, r: r => fmtN(r.newCoverageYuan) },
      { k: 'newDeductibleYuan', t: '新免赔额（元）', num: true, r: r => fmtN(r.newDeductibleYuan) },
      { k: 'newEndAt', t: '新到期时间', r: r => fmtT(r.newEndAt) },
      { k: 'proposer', t: '发起人' },
      { k: 'approver', t: '审批人', r: r => r.approver || '--' },
      { k: 'status', t: '审批状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待审批' ? (
          <Btn sm kind="pri" loading={busy} onClick={() => handleApproveRenewal(r)}>审批切换</Btn>
        ) : null,
      },
    ]
  }, [tab, plantNameMap, policyMap, claimMap, busy])

  const activeState = tab === 'policies' ? policiesSt : tab === 'claims' ? claimsSt : tab === 'payouts' ? payoutsSt : renewalsSt
  const activeRows = tab === 'policies' ? policies : tab === 'claims' ? claims : tab === 'payouts' ? payouts : renewals

  const modalTitle = modal === 'policy'
    ? '登记资产与责任保单'
    : modal === 'claim'
      ? '发起出险理赔报案'
      : modal === 'payout'
        ? '登记理赔银行回单'
        : '发起保单续保申请'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水务资产保单与理赔风控</h2>
          <p className="biz-muted">保单脱保锁、出险免赔与防超保额原子扣减、银行回单防重双签核销、续保原子切换</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'policies' && <Btn kind="pri" onClick={() => openModal('policy')}>+ 登记保单</Btn>}
          {tab === 'claims' && <Btn kind="pri" onClick={() => openModal('claim')}>+ 出险报案</Btn>}
          {tab === 'payouts' && <Btn kind="pri" onClick={() => openModal('payout')}>+ 登记银行回单</Btn>}
          {tab === 'renewals' && <Btn kind="pri" onClick={() => openModal('renewal')}>+ 发起续保</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="有效在保保单" v={stats.activeCount} unit="份" tone="green" sub={`已脱保 ${stats.lapsedCount} 份`} />
        <Stat k="在保剩余总保额" v={fmtN(stats.remainTotal, 0)} unit="元" tone="blue" />
        <Stat k="在办理赔案件" v={stats.pendingClaims} unit="笔" tone="orange" />
        <Stat k="待异人双签事项" v={stats.pendingSign} unit="项" tone="purple" />
      </div>

      <Card title="保险与理赔闭环台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'policies', n: '保单台账', c: policies.length },
            { k: 'claims', n: '出险理赔', c: claims.length },
            { k: 'payouts', n: '回单核销', c: payouts.length },
            { k: 'renewals', n: '续保审批', c: renewals.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无保险理赔记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={handleSubmit}>提交</Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, policyId: '', claimId: '', oldPolicyId: '' }))}
            />
          </Field>

          {modal === 'policy' && (
            <>
              <Field label="保单号" req>
                <Input value={form.policyNo} onChange={v => setField('policyNo', v)} placeholder="例如 WI-POL-2026-09" />
              </Field>
              <Field label="承保机构" req>
                <Input value={form.insurerName} onChange={v => setField('insurerName', v)} placeholder="承保保险公司全称" />
              </Field>
              <Field label="险种类型" req>
                <Select
                  value={form.policyType}
                  onChange={v => setField('policyType', v)}
                  options={POLICY_TYPES.map(t => ({ v: t, n: t }))}
                />
              </Field>
              <Field label="总保额（元）" req>
                <Input type="number" value={form.coverageYuan} onChange={v => setField('coverageYuan', v)} />
              </Field>
              <Field label="免赔额（元）" req>
                <Input type="number" value={form.deductibleYuan} onChange={v => setField('deductibleYuan', v)} />
              </Field>
              <Field label="起保时间" req>
                <Input type="datetime-local" value={form.startAt} onChange={v => setField('startAt', v)} />
              </Field>
              <Field label="到期时间" req>
                <Input type="datetime-local" value={form.endAt} onChange={v => setField('endAt', v)} />
              </Field>
            </>
          )}

          {modal === 'claim' && (
            <>
              <Field label="关联有效保单" req>
                <Select value={form.policyId} onChange={v => setField('policyId', v)} options={policyOptions} />
              </Field>
              <Field label="理赔单号" req>
                <Input value={form.claimNo} onChange={v => setField('claimNo', v)} placeholder="例如 WI-CLM-2026-09" />
              </Field>
              <Field label="定损金额（元）" req hint="服务端自动扣除保单免赔额计算应赔金额">
                <Input type="number" value={form.assessedLossYuan} onChange={v => setField('assessedLossYuan', v)} />
              </Field>
              <Field label="出险情况说明" req>
                <Area value={form.incidentDesc} onChange={v => setField('incidentDesc', v)} rows={3} placeholder="请描述出险部位、受损设备及初步定损依据" />
              </Field>
            </>
          )}

          {modal === 'payout' && (
            <>
              <Field label="关联已核赔理赔单" req>
                <Select
                  value={form.claimId}
                  onChange={v => {
                    const hit = approvedClaims.find(c => String(c.id) === String(v))
                    setForm(prev => ({
                      ...prev,
                      claimId: v,
                      amountYuan: hit ? String(hit.payableYuan) : prev.amountYuan,
                    }))
                  }}
                  options={approvedClaimOptions}
                />
              </Field>
              <Field label="银行回单号" req hint="全库唯一索引防重，禁止重复提交核销">
                <Input value={form.bankReceiptNo} onChange={v => setField('bankReceiptNo', v)} placeholder="例如 BANK-WI-2026-09" />
              </Field>
              <Field label="打款金额（元）" req>
                <Input type="number" value={form.amountYuan} onChange={v => setField('amountYuan', v)} />
              </Field>
            </>
          )}

          {modal === 'renewal' && (
            <>
              <Field label="原保单" req>
                <Select value={form.oldPolicyId} onChange={v => setField('oldPolicyId', v)} options={renewPolicyOptions} />
              </Field>
              <Field label="新保单号" req>
                <Input value={form.newPolicyNo} onChange={v => setField('newPolicyNo', v)} placeholder="例如 WI-POL-2027-09" />
              </Field>
              <Field label="新保额（元）" req>
                <Input type="number" value={form.newCoverageYuan} onChange={v => setField('newCoverageYuan', v)} />
              </Field>
              <Field label="新免赔额（元）" req>
                <Input type="number" value={form.newDeductibleYuan} onChange={v => setField('newDeductibleYuan', v)} />
              </Field>
              <Field label="新到期时间" req>
                <Input type="datetime-local" value={form.newEndAt} onChange={v => setField('newEndAt', v)} />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
