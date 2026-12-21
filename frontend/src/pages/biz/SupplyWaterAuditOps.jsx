import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth,
} from './kit'

const API = '/t79-water-audit'

const LEAK_TYPES = ['物理暗漏', '明漏爆管', '表观误差']

const STATUS_LABEL = {
  测试中: '测试中',
  待评定: '待评定',
  已达标: '已达标',
  需整改: '需整改',
  合格: '合格',
  超标待整改: '超标待整改',
  整改中: '整改中',
  已销号: '已销号',
  已授牌: '已授牌',
}

const STATUS_TONE = {
  测试中: 'blue',
  待评定: 'orange',
  已达标: 'green',
  需整改: 'red',
  合格: 'green',
  超标待整改: 'red',
  整改中: 'orange',
  已销号: 'green',
  已授牌: 'green',
}

const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

function renderStatus(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'}>{STATUS_LABEL[v] || '其他状态'}</Tag>
}

export default function SupplyWaterAuditOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('plans')
  const [modal, setModal] = useState('')
  const [closeTarget, setCloseTarget] = useState(null)
  const [reviewNote, setReviewNote] = useState('')
  const [run, busy] = useAct()

  const plansSt = useLoad(() => biz.get(`${API}/plans`, { plantId }), [plantId])
  const balancesSt = useLoad(() => biz.get(`${API}/balances`, { plantId }), [plantId])
  const leaksSt = useLoad(() => biz.get(`${API}/leaks`, { plantId }), [plantId])
  const certsSt = useLoad(() => biz.get(`${API}/certs`, { plantId }), [plantId])

  const plans = plansSt.data?.list || []
  const balances = balancesSt.data?.list || []
  const leaks = leaksSt.data?.list || []
  const certs = certsSt.data?.list || []

  const reloadAll = () => {
    plansSt.reload()
    balancesSt.reload()
    leaksSt.reload()
    certsSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const planMap = useMemo(() => {
    const m = {}
    plans.forEach(p => { m[p.id] = p })
    return m
  }, [plans])

  const initForm = useMemo(() => ({
    plantId: '',
    planCode: '',
    planName: '',
    periodMonth: thisMonth(),
    maxLeakPct: '10',
    planId: '',
    recordNo: '',
    supplyM3: '',
    billedM3: '',
    leakNo: '',
    leakType: LEAK_TYPES[0],
    location: '',
    certNo: '',
  }), [])

  const [form, setForm] = useState(initForm)
  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const openModal = kind => {
    const defPlant = String(plantId || plants[0]?.id || '')
    setForm({
      ...initForm,
      plantId: defPlant,
      periodMonth: thisMonth(),
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      const defPlant = String(plantId || plants[0]?.id || '')
      if (!defPlant) return
      setForm(prev => ({ ...prev, plantId: defPlant }))
    }
  }, [modal, form.plantId, plants, plantId])

  const openCloseModal = row => {
    setCloseTarget(row)
    setReviewNote('')
  }

  const scopedPlans = useMemo(
    () => plans.filter(p => p.status !== '已达标' && (!form.plantId || Number(p.plantId) === Number(form.plantId))),
    [plans, form.plantId],
  )

  const planOptions = useMemo(
    () => scopedPlans.map(p => ({
      v: String(p.id),
      n: `${p.planCode} · ${p.planName}（${STATUS_LABEL[p.status] || '其他状态'} / 上限 ${fmtN(p.maxLeakPct)}%）`,
    })),
    [scopedPlans],
  )

  const leakTypeOptions = useMemo(
    () => LEAK_TYPES.map(t => ({ v: t, n: t })),
    [],
  )

  const stats = useMemo(() => {
    const compliantCount = plans.filter(p => p.status === '已达标').length
    const rectifyCount = plans.filter(p => p.status === '需整改').length
    const openLeakCount = leaks.filter(l => l.status === '整改中').length
    const pendingCertCount = certs.filter(c => c.status === '待评定').length
    const avgLeak = balances.length
      ? balances.reduce((acc, b) => acc + (Number(b.leakPct) || 0), 0) / balances.length
      : null
    return {
      planCount: plans.length,
      compliantCount,
      rectifyCount,
      openLeakCount,
      pendingCertCount,
      avgLeak,
    }
  }, [plans, balances, leaks, certs])

  const handleSubmit = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'plan') {
      const maxLeakPct = parseReqNum(form.maxLeakPct)
      if (!Number.isFinite(maxLeakPct) || maxLeakPct <= 0 || maxLeakPct > 100) {
        toast.err('请填写 (0, 100] 区间内的控制漏损率上限')
        return
      }
      ok = await run(() => biz.post(`${API}/plans`, {
        plantId: pid,
        planCode: form.planCode,
        planName: form.planName,
        periodMonth: form.periodMonth,
        maxLeakPct,
      }), '水平衡测试计划已登记')
    } else if (modal === 'balance') {
      const planIdNum = Number(form.planId)
      if (!planIdNum) {
        toast.err('请选择关联水平衡测试计划')
        return
      }
      const supplyM3 = parseReqNum(form.supplyM3)
      const billedM3 = parseReqNum(form.billedM3)
      if (!Number.isFinite(supplyM3) || supplyM3 <= 0) {
        toast.err('请填写大于 0 的供水量')
        return
      }
      if (!Number.isFinite(billedM3) || billedM3 < 0 || billedM3 > supplyM3) {
        toast.err('请填写有效的售水量（不能留空，且需在 0 至供水量之间）')
        return
      }
      ok = await run(() => biz.post(`${API}/balances`, {
        plantId: pid,
        planId: planIdNum,
        recordNo: form.recordNo,
        supplyM3,
        billedM3,
      }), '供售水漏损核算已提交')
    } else if (modal === 'leak') {
      const planIdNum = Number(form.planId)
      if (!planIdNum) {
        toast.err('请选择关联水平衡测试计划')
        return
      }
      ok = await run(() => biz.post(`${API}/leaks`, {
        plantId: pid,
        planId: planIdNum,
        leakNo: form.leakNo,
        leakType: form.leakType,
        location: form.location,
      }), '漏点整改单已登记')
    } else if (modal === 'cert') {
      const planIdNum = Number(form.planId)
      if (!planIdNum) {
        toast.err('请选择关联水平衡测试计划')
        return
      }
      ok = await run(() => biz.post(`${API}/certs`, {
        plantId: pid,
        planId: planIdNum,
        certNo: form.certNo,
      }), '节水型水厂评定申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleConfirmCloseLeak = async () => {
    if (!closeTarget) return
    const ok = await run(
      () => biz.put(`${API}/leaks/${closeTarget.id}/close`, { reviewNote }),
      '漏点复核销号已完成',
    )
    if (ok) {
      setCloseTarget(null)
      setReviewNote('')
      reloadAll()
    }
  }

  const handleApproveCert = async row => {
    const ok = await run(
      () => biz.put(`${API}/certs/${row.id}/approve`, {}),
      '节水型水厂双签授牌已完成，测试计划已标记达标',
    )
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    if (tab === 'plans') {
      return [
        { k: 'planCode', t: '计划编码' },
        { k: 'planName', t: '测试计划名称' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'periodMonth', t: '测试月份' },
        { k: 'maxLeakPct', t: '漏损率上限（%）', num: true, r: r => fmtN(r.maxLeakPct) },
        { k: 'creator', t: '制单人' },
        { k: 'status', t: '计划状态', r: r => renderStatus(r.status) },
      ]
    }
    if (tab === 'balances') {
      return [
        { k: 'recordNo', t: '核算单号' },
        { k: 'planId', t: '关联计划', r: r => planMap[r.planId]?.planCode || `计划#${r.planId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'supplyM3', t: '供水量（m³）', num: true, r: r => fmtN(r.supplyM3) },
        { k: 'billedM3', t: '售水量（m³）', num: true, r: r => fmtN(r.billedM3) },
        { k: 'leakPct', t: '漏损率（%）', num: true, r: r => fmtN(r.leakPct) },
        { k: 'passed', t: '达标判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '达标' : '超标'}</Tag> },
        { k: 'testedAt', t: '测试时间', r: r => fmtT(r.testedAt) },
        { k: 'operator', t: '操作人' },
        { k: 'status', t: '核算状态', r: r => renderStatus(r.status) },
      ]
    }
    if (tab === 'leaks') {
      return [
        { k: 'leakNo', t: '漏点单号' },
        { k: 'planId', t: '关联计划', r: r => planMap[r.planId]?.planCode || `计划#${r.planId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'leakType', t: '漏损类型' },
        { k: 'location', t: '漏点位置' },
        { k: 'creator', t: '登记人' },
        { k: 'reviewer', t: '复核销号人', r: r => r.reviewer || '--' },
        { k: 'reviewNote', t: '复核意见', r: r => r.reviewNote || '--' },
        { k: 'closedAt', t: '销号时间', r: r => fmtT(r.closedAt) },
        { k: 'status', t: '整改状态', r: r => renderStatus(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => r.status === '整改中' ? (
            <Btn sm kind="ok" loading={busy} onClick={() => openCloseModal(r)}>异人销号</Btn>
          ) : null,
        },
      ]
    }
    return [
      { k: 'certNo', t: '评定单号' },
      { k: 'planId', t: '关联计划', r: r => planMap[r.planId]?.planCode || `计划#${r.planId}` },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'applicant', t: '申请人' },
      { k: 'approver', t: '审批授牌人', r: r => r.approver || '--' },
      { k: 'approvedAt', t: '授牌时间', r: r => fmtT(r.approvedAt) },
      { k: 'status', t: '评定状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待评定' ? (
          <Btn sm kind="pri" loading={busy} onClick={() => handleApproveCert(r)}>双签授牌</Btn>
        ) : null,
      },
    ]
  }, [tab, plantNameMap, planMap, busy])

  const activeState = tab === 'plans' ? plansSt : tab === 'balances' ? balancesSt : tab === 'leaks' ? leaksSt : certsSt
  const activeRows = tab === 'plans' ? plans : tab === 'balances' ? balances : tab === 'leaks' ? leaks : certs

  const modalTitle = modal === 'plan'
    ? '新建水平衡测试计划'
    : modal === 'balance'
      ? '录入供售水漏损核算'
      : modal === 'leak'
        ? '登记管网漏点整改单'
        : '发起节水型水厂评定申请'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">供水水平衡测试与节水型水厂评定</h2>
          <p className="biz-muted">水平衡测试计划、供售水漏损率自动核算、管网漏点整改异人复核销号与节水型水厂双签授牌门禁</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'plans' && <Btn sm kind="pri" onClick={() => openModal('plan')}>+ 新建计划</Btn>}
          {tab === 'balances' && <Btn sm kind="pri" onClick={() => openModal('balance')}>+ 录入核算</Btn>}
          {tab === 'leaks' && <Btn sm kind="pri" onClick={() => openModal('leak')}>+ 登记漏点</Btn>}
          {tab === 'certs' && <Btn sm kind="pri" onClick={() => openModal('cert')}>+ 发起评定</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="水平衡测试计划" v={stats.planCount} unit="项" tone="blue" sub={`已达标 ${stats.compliantCount} / 需整改 ${stats.rectifyCount}`} />
        <Stat k="平均实测漏损率" v={stats.avgLeak == null ? '--' : fmtN(stats.avgLeak)} unit="%" tone="aqua" />
        <Stat k="在整改漏点数" v={stats.openLeakCount} unit="处" tone="orange" />
        <Stat k="待双签授牌评定" v={stats.pendingCertCount} unit="单" tone="purple" />
      </div>

      <Card title="水平衡测试与节水评定闭环台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'plans', n: '测试计划', c: plans.length },
            { k: 'balances', n: '漏损核算', c: balances.length },
            { k: 'leaks', n: '漏点整改', c: leaks.length },
            { k: 'certs', n: '节水评定', c: certs.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无水平衡测试与节水评定记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={handleSubmit}>提交</Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, planId: '' }))}
            />
          </Field>

          {modal === 'plan' && (
            <>
              <Field label="计划编码" req>
                <Input value={form.planCode} onChange={v => setField('planCode', v)} placeholder="例如 WA-PLAN-2026-01" />
              </Field>
              <Field label="计划名称" req>
                <Input value={form.planName} onChange={v => setField('planName', v)} placeholder="请输入水平衡测试计划名称" />
              </Field>
              <Field label="测试月份" req hint="格式 YYYY-MM">
                <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="例如 2026-04" />
              </Field>
              <Field label="控制漏损率上限（%）" req>
                <Input type="number" value={form.maxLeakPct} onChange={v => setField('maxLeakPct', v)} />
              </Field>
            </>
          )}

          {modal === 'balance' && (
            <>
              <Field label="关联水平衡测试计划" req>
                <Select
                  value={form.planId}
                  onChange={v => setField('planId', v)}
                  all="请选择测试计划"
                  options={planOptions}
                />
              </Field>
              <Field label="测试核算单号" req>
                <Input value={form.recordNo} onChange={v => setField('recordNo', v)} placeholder="例如 WA-BAL-2026-01" />
              </Field>
              <Field label="供水量（m³）" req>
                <Input type="number" value={form.supplyM3} onChange={v => setField('supplyM3', v)} />
              </Field>
              <Field label="售水量（m³）" req hint="服务端自动核算漏损率 (供水量-售水量)/供水量×100% 并自动联动计划状态">
                <Input type="number" value={form.billedM3} onChange={v => setField('billedM3', v)} />
              </Field>
            </>
          )}

          {modal === 'leak' && (
            <>
              <Field label="关联水平衡测试计划" req>
                <Select
                  value={form.planId}
                  onChange={v => setField('planId', v)}
                  all="请选择测试计划"
                  options={planOptions}
                />
              </Field>
              <Field label="漏点整改单号" req>
                <Input value={form.leakNo} onChange={v => setField('leakNo', v)} placeholder="例如 WA-LEAK-2026-01" />
              </Field>
              <Field label="漏损类型" req>
                <Select
                  value={form.leakType}
                  onChange={v => setField('leakType', v)}
                  all="请选择漏损类型"
                  options={leakTypeOptions}
                />
              </Field>
              <Field label="漏点位置" req>
                <Input value={form.location} onChange={v => setField('location', v)} placeholder="请输入详细管段、井室或点位位置" />
              </Field>
            </>
          )}

          {modal === 'cert' && (
            <>
              <Field label="关联水平衡测试计划" req hint="审批授牌时将自动校验该计划无未销号漏点且最新测试合格">
                <Select
                  value={form.planId}
                  onChange={v => setField('planId', v)}
                  all="请选择测试计划"
                  options={planOptions}
                />
              </Field>
              <Field label="节水评定单号" req>
                <Input value={form.certNo} onChange={v => setField('certNo', v)} placeholder="例如 WA-CERT-2026-01" />
              </Field>
            </>
          )}
        </Modal>
      )}

      {closeTarget && (
        <Modal
          title={`漏点复核销号 · ${closeTarget.leakNo}`}
          onClose={() => setCloseTarget(null)}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setCloseTarget(null)}>取消</Btn>
              <Btn sm kind="ok" loading={busy} onClick={handleConfirmCloseLeak}>确认异人销号</Btn>
            </>
          }
        >
          <Field label="漏点位置">
            <Input value={closeTarget.location} onChange={() => {}} disabled />
          </Field>
          <Field label="原登记人" hint="复核销号人必须与登记人为不同人员">
            <Input value={closeTarget.creator} onChange={() => {}} disabled />
          </Field>
          <Field label="复核验收意见">
            <Area
              value={reviewNote}
              onChange={setReviewNote}
              rows={3}
              placeholder="请填写现场复测压力、听漏或修复验收意见"
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
