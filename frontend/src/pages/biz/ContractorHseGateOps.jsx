import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, Check, fmtT, toast,
} from './kit'

const BASE = '/t76-contractor-hse'

const STATUS_LABEL = {
  正常准入: '正常准入',
  资质过期锁定: '资质过期锁定',
  熔断停工: '熔断停工',
  已签入场证: '已签入场证',
  未通过禁入: '未通过禁入',
  过期失效: '过期失效',
  已记分: '已记分',
  触发熔断: '触发熔断',
  待双签: '待双签',
  已复工解锁: '已复工解锁',
  已驳回: '已驳回',
}

const STATUS_TONE = {
  正常准入: 'green',
  资质过期锁定: 'orange',
  熔断停工: 'red',
  已签入场证: 'green',
  未通过禁入: 'red',
  过期失效: 'gray',
  已记分: 'orange',
  触发熔断: 'red',
  待双签: 'purple',
  已复工解锁: 'green',
  已驳回: 'gray',
}

const CATEGORY_OPTIONS = [
  { v: '一般违章', n: '一般违章（建议 3 分）' },
  { v: '严重违章', n: '严重违章（建议 6 分）' },
  { v: '红线违章', n: '红线违章（直接 12 分熔断）' },
]

const CATEGORY_DEFAULT_POINTS = {
  一般违章: '3',
  严重违章: '6',
  红线违章: '12',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'

function toIso(val) {
  const s = String(val || '').trim()
  if (!s) return ''
  const d = new Date(s)
  if (isNaN(d.getTime())) return ''
  return d.toISOString()
}

function defaultLocalDatetime(daysOffset) {
  const d = new Date(Date.now() + daysOffset * 86400000)
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export default function ContractorHseGateOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('contractors')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    unitCode: '',
    unitName: '',
    licenseNo: '',
    licenseDueAt: '',
    contractorId: '',
    trainNo: '',
    workerName: '',
    score: '85',
    validUntil: '',
    recordNo: '',
    category: '一般违章',
    points: '3',
    detail: '',
    resumeNo: '',
    rectifySummary: '',
    rectifyPassed: true,
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const contractorsSt = useLoad(() => biz.get(`${BASE}/contractors`, { plantId }), [plantId])
  const trainingsSt = useLoad(() => biz.get(`${BASE}/trainings`, { plantId }), [plantId])
  const violationsSt = useLoad(() => biz.get(`${BASE}/violations`, { plantId }), [plantId])
  const resumesSt = useLoad(() => biz.get(`${BASE}/resumes`, { plantId }), [plantId])

  const contractors = contractorsSt.data?.list || []
  const trainings = trainingsSt.data?.list || []
  const violations = violationsSt.data?.list || []
  const resumes = resumesSt.data?.list || []

  const contractorMap = useMemo(() => {
    const m = new Map()
    contractors.forEach(c => m.set(Number(c.id), c))
    return m
  }, [contractors])

  const reloadAll = () => {
    contractorsSt.reload()
    trainingsSt.reload()
    violationsSt.reload()
    resumesSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    const plantUnits = contractors.filter(c => !defaultPlant || Number(c.plantId) === Number(defaultPlant))
    setForm({
      plantId: defaultPlant,
      unitCode: '',
      unitName: '',
      licenseNo: '',
      licenseDueAt: defaultLocalDatetime(365),
      contractorId: plantUnits[0] ? String(plantUnits[0].id) : '',
      trainNo: '',
      workerName: '',
      score: '85',
      validUntil: defaultLocalDatetime(180),
      recordNo: '',
      category: '一般违章',
      points: '3',
      detail: '',
      resumeNo: '',
      rectifySummary: '',
      rectifyPassed: true,
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      setForm(prev => (prev.plantId ? prev : { ...prev, plantId: String(plantId || plants[0].id) }))
    }
  }, [modal, form.plantId, plants, plantId])

  const contractorOptions = useMemo(() => {
    const scoped = contractors.filter(c => !form.plantId || Number(c.plantId) === Number(form.plantId))
    return [
      { v: '', n: '请选择承包商单位' },
      ...scoped.map(c => ({ v: String(c.id), n: `${c.unitName}（${c.unitCode} · ${showStatus(c.status)}）` })),
    ]
  }, [contractors, form.plantId])

  const unitLabel = id => {
    const c = contractorMap.get(Number(id))
    return c ? `${c.unitName}（${c.unitCode}）` : `#${id || '--'}`
  }

  const handleSubmit = async () => {
    const p = Number(form.plantId)
    if (!p) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok
    if (modal === 'contractor') {
      const dueIso = toIso(form.licenseDueAt)
      if (!dueIso) {
        toast.err('请填写有效的安许有效期')
        return
      }
      ok = await run(() => biz.post(`${BASE}/contractors`, {
        plantId: p,
        unitCode: form.unitCode.trim(),
        unitName: form.unitName.trim(),
        licenseNo: form.licenseNo.trim(),
        licenseDueAt: dueIso,
      }), '承包商资质档案已登记')
    } else if (modal === 'training') {
      const cid = Number(form.contractorId)
      const validIso = toIso(form.validUntil)
      if (!cid) {
        toast.err('请选择所属承包商')
        return
      }
      if (!validIso) {
        toast.err('请填写有效的入场证有效期')
        return
      }
      ok = await run(() => biz.post(`${BASE}/trainings`, {
        plantId: p,
        contractorId: cid,
        trainNo: form.trainNo.trim(),
        workerName: form.workerName.trim(),
        score: Number(form.score),
        validUntil: validIso,
      }), '三级安全教育考试已登记')
    } else if (modal === 'violation') {
      const cid = Number(form.contractorId)
      if (!cid) {
        toast.err('请选择违章所属承包商')
        return
      }
      ok = await run(() => biz.post(`${BASE}/violations`, {
        plantId: p,
        contractorId: cid,
        recordNo: form.recordNo.trim(),
        category: form.category,
        points: Number(form.points),
        detail: form.detail.trim(),
      }), '违章记分已原子累计')
    } else if (modal === 'resume') {
      const cid = Number(form.contractorId)
      if (!cid) {
        toast.err('请选择申请复工的承包商')
        return
      }
      ok = await run(() => biz.post(`${BASE}/resumes`, {
        plantId: p,
        contractorId: cid,
        resumeNo: form.resumeNo.trim(),
        rectifySummary: form.rectifySummary.trim(),
        rectifyPassed: !!form.rectifyPassed,
      }), '停工整改复工申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleApprove = async (row, reject) => {
    const ok = await run(
      () => biz.put(`${BASE}/resumes/${row.id}/approve`, { reject }),
      reject ? '已驳回复工申请' : '异人双签复工解锁成功，违章记分已清零',
    )
    if (ok) reloadAll()
  }

  const stats = {
    totalUnits: contractors.length,
    suspended: contractors.filter(c => c.status === '熔断停工').length,
    expired: contractors.filter(c => c.status === '资质过期锁定').length,
    issuedPermits: trainings.filter(t => t.permitStatus === '已签入场证').length,
    pendingResumes: resumes.filter(r => r.status === '待双签').length,
  }

  const contractorCols = [
    { k: 'unitCode', t: '承包商编码' },
    { k: 'unitName', t: '承包商名称' },
    { k: 'licenseNo', t: '安许证号' },
    { k: 'licenseDueAt', t: '安许有效期', r: r => fmtT(r.licenseDueAt) },
    { k: 'pointsTotal', t: '累计违章分', num: true, r: r => <Tag c={Number(r.pointsTotal) >= 12 ? 'red' : Number(r.pointsTotal) >= 6 ? 'orange' : 'blue'}>{Number(r.pointsTotal) || 0} / 12</Tag> },
    { k: 'lastSuspendAt', t: '最近熔断时间', r: r => fmtT(r.lastSuspendAt) },
    { k: 'status', t: '门禁状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const trainingCols = [
    { k: 'trainNo', t: '培训单号' },
    { k: 'contractorId', t: '所属承包商', r: r => unitLabel(r.contractorId) },
    { k: 'workerName', t: '受训人员' },
    { k: 'score', t: '考试成绩', num: true, r: r => `${Number(r.score ?? 0)} 分` },
    { k: 'passed', t: '考核判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格（≥80）' : '不合格'}</Tag> },
    { k: 'validUntil', t: '入场证有效期', r: r => fmtT(r.validUntil) },
    { k: 'testedAt', t: '考试时间', r: r => fmtT(r.testedAt) },
    { k: 'trainer', t: '登记人' },
    { k: 'permitStatus', t: '入场证状态', r: r => <Tag c={STATUS_TONE[r.permitStatus] || 'gray'}>{showStatus(r.permitStatus)}</Tag> },
  ]

  const violationCols = [
    { k: 'recordNo', t: '违章单号' },
    { k: 'contractorId', t: '责任承包商', r: r => unitLabel(r.contractorId) },
    { k: 'category', t: '违章级别', r: r => <Tag c={r.category === '红线违章' ? 'red' : r.category === '严重违章' ? 'orange' : 'blue'}>{r.category || '一般违章'}</Tag> },
    { k: 'points', t: '本次记分', num: true, r: r => `+${Number(r.points) || 0}` },
    { k: 'detail', t: '违章事实' },
    { k: 'occurredAt', t: '登记时间', r: r => fmtT(r.occurredAt) },
    { k: 'reporter', t: '巡查人' },
    { k: 'status', t: '处置结果', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const resumeCols = [
    { k: 'resumeNo', t: '复工单号' },
    { k: 'contractorId', t: '承包商单位', r: r => unitLabel(r.contractorId) },
    { k: 'rectifySummary', t: '整改落实情况' },
    { k: 'rectifyPassed', t: '验收结论', r: r => <Tag c={r.rectifyPassed ? 'green' : 'red'}>{r.rectifyPassed ? '验收合格' : '未通过'}</Tag> },
    { k: 'submittedAt', t: '提交时间', r: r => fmtT(r.submittedAt) },
    { k: 'applicant', t: '整改申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '审批状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '双签操作',
      r: r => r.status === '待双签' ? (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="ok" loading={busy} onClick={() => handleApprove(r, false)}>双签复工</Btn>
          <Btn sm kind="danger" loading={busy} onClick={() => handleApprove(r, true)}>驳回</Btn>
        </div>
      ) : fmtT(r.approvedAt),
    },
  ]

  const activeState = { contractors: contractorsSt, trainings: trainingsSt, violations: violationsSt, resumes: resumesSt }[tab]
  const activeRows = { contractors, trainings, violations, resumes }[tab]
  const activeCols = { contractors: contractorCols, trainings: trainingCols, violations: violationCols, resumes: resumeCols }[tab]
  const modalMeta = {
    contractor: { title: '登记承包商资质档案', action: '新增承包商' },
    training: { title: '登记三级安全教育考试', action: '办理三级教育' },
    violation: { title: '登记违章记分（满12分自动熔断）', action: '登记违章记分' },
    resume: { title: '提交停工整改复工申请', action: '提交复工申请' },
  }
  const tabCreateKind = { contractors: 'contractor', trainings: 'training', violations: 'violation', resumes: 'resume' }[tab]

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">承包商 HSE 准入门禁与 12 分熔断停工</h2>
          <p className="biz-muted">安全生产许可证有效期硬锁、三级安全教育考试（≥80 分签发入场证）、违章记分原子累计 12 分熔断及异人双签复工解锁</p>
        </div>
        <Btn kind="pri" onClick={() => openModal(tabCreateKind)}>+ {modalMeta[tabCreateKind].action}</Btn>
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="登记承包商" v={stats.totalUnits} unit="家" tone="blue" />
        <Stat k="熔断停工" v={stats.suspended} unit="家" color={stats.suspended > 0 ? '#ef4444' : undefined} tone="red" />
        <Stat k="资质过期锁定" v={stats.expired} unit="家" color={stats.expired > 0 ? '#d97706' : undefined} tone="orange" />
        <Stat k="有效入场证" v={stats.issuedPermits} unit="张" tone="green" />
        <Stat k="待双签复工" v={stats.pendingResumes} unit="单" tone="purple" />
      </div>

      <Card title="承包商安全门禁运营台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          items={[
            { k: 'contractors', n: '资质与安许台账', c: contractors.length },
            { k: 'trainings', n: '三级安全教育门禁', c: trainings.length },
            { k: 'violations', n: '违章记分与熔断', c: violations.length },
            { k: 'resumes', n: '停工复工异人双签', c: stats.pendingResumes },
          ]}
          value={tab}
          onChange={setTab}
        />
        <Table columns={activeCols} rows={activeRows} loading={activeState.loading} empty="当前筛选范围暂无记录" />
      </Card>

      {modal && (
        <Modal
          title={modalMeta[modal].title}
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={handleSubmit}>确认提交</Btn>
            </>
          )}
        >
          <Field label="归属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, contractorId: '' }))}
            />
          </Field>

          {modal === 'contractor' && (
            <>
              <Field label="承包商编码" req>
                <Input placeholder="例如 CH-UNIT-001" value={form.unitCode} onChange={v => setField('unitCode', v)} />
              </Field>
              <Field label="承包商名称" req>
                <Input placeholder="输入承包商单位全称" value={form.unitName} onChange={v => setField('unitName', v)} />
              </Field>
              <Field label="安全生产许可证号" req>
                <Input placeholder="例如 JZ安许证字[2025]0001" value={form.licenseNo} onChange={v => setField('licenseNo', v)} />
              </Field>
              <Field label="安许有效期至" req hint="若早于当前时间将自动锁定为资质过期状态">
                <Input type="datetime-local" value={form.licenseDueAt} onChange={v => setField('licenseDueAt', v)} />
              </Field>
            </>
          )}

          {modal !== 'contractor' && (
            <Field label="所属承包商" req>
              <Select value={form.contractorId} onChange={v => setField('contractorId', v)} options={contractorOptions} />
            </Field>
          )}

          {modal === 'training' && (
            <>
              <Field label="培训单号" req>
                <Input placeholder="例如 CH-TRN-2026-001" value={form.trainNo} onChange={v => setField('trainNo', v)} />
              </Field>
              <Field label="受训人员姓名" req>
                <Input placeholder="输入入场作业人员姓名" value={form.workerName} onChange={v => setField('workerName', v)} />
              </Field>
              <Field label="三级安全教育成绩（0-100）" req hint="仅成绩 ≥ 80 分且证件未过期时签发入场证">
                <Input type="number" min="0" max="100" value={form.score} onChange={v => setField('score', v)} />
              </Field>
              <Field label="入场证有效期至" req>
                <Input type="datetime-local" value={form.validUntil} onChange={v => setField('validUntil', v)} />
              </Field>
            </>
          )}

          {modal === 'violation' && (
            <>
              <Field label="违章单号" req>
                <Input placeholder="例如 CH-VIO-2026-001" value={form.recordNo} onChange={v => setField('recordNo', v)} />
              </Field>
              <Field label="违章级别" req>
                <Select
                  value={form.category}
                  onChange={v => setForm(prev => ({ ...prev, category: v, points: CATEGORY_DEFAULT_POINTS[v] || prev.points }))}
                  options={CATEGORY_OPTIONS}
                />
              </Field>
              <Field label="本次记分（1-12）" req hint="事务内原子累加，红线违章固定记 12 分直接熔断停工">
                <Input
                  type="number"
                  min="1"
                  max="12"
                  disabled={form.category === '红线违章'}
                  value={form.category === '红线违章' ? '12' : form.points}
                  onChange={v => setField('points', v)}
                />
              </Field>
              <Field label="违章事实描述" req>
                <Area rows={3} placeholder="描述现场违章行为、区域与风险点" value={form.detail} onChange={v => setField('detail', v)} />
              </Field>
            </>
          )}

          {modal === 'resume' && (
            <>
              <Field label="复工申请单号" req>
                <Input placeholder="例如 CH-RES-2026-001" value={form.resumeNo} onChange={v => setField('resumeNo', v)} />
              </Field>
              <Field label="整改落实与复训说明" req hint="必须晚于最近一次熔断时间提交，由异人双签审批后解锁并清零积分">
                <Area rows={4} placeholder="填写停工整顿措施、全员复训及现场复查记录" value={form.rectifySummary} onChange={v => setField('rectifySummary', v)} />
              </Field>
              <Field label="整改验收结论">
                <Check checked={form.rectifyPassed} onChange={v => setField('rectifyPassed', v)}>
                  现场安全整改验收已通过（未通过时双签审批将被硬锁拦截）
                </Check>
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
