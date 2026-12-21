import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth, toast,
} from './kit'

const BASE = '/t83-wwtp-energy'

const STAGE_OPTIONS = [
  { v: '鼓风曝气', n: '鼓风曝气' },
  { v: '进水提升', n: '进水提升' },
  { v: '污泥脱水', n: '污泥脱水' },
  { v: '深度过滤', n: '深度过滤' },
]

const UNIT_STATUS_OPTIONS = [
  { v: '运行监控', n: '运行监控' },
  { v: '检修停运', n: '检修停运' },
]

const STATUS_LABEL = {
  运行监控: '运行监控',
  检修停运: '检修停运',
  正常达标: '正常达标',
  超耗待核: '超耗待核',
  已复核归因: '已复核归因',
  待双签: '待双签',
  已启用: '已启用',
  待双签锁定: '待双签锁定',
  已定稿锁定: '已定稿锁定',
}

const STATUS_TONE = {
  运行监控: 'green',
  检修停运: 'gray',
  正常达标: 'green',
  超耗待核: 'red',
  已复核归因: 'blue',
  待双签: 'orange',
  已启用: 'green',
  待双签锁定: 'orange',
  已定稿锁定: 'purple',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'

const parseRequiredNum = (raw, label, { min = null, allowZero = false } = {}) => {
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
  if (min != null && (allowZero ? n < min : n <= min)) {
    toast.err(`${label}必须${allowZero ? '大于等于' : '大于'} ${min}`)
    return null
  }
  return n
}

export default function WwtpEnergyBenchOps() {
  const plants = usePlants()
  const wwtpPlants = useMemo(() => plants.filter(p => p.bizType === 'wwtp'), [plants])
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [tab, setTab] = useState('units')
  const [modal, setModal] = useState('')
  const [reviewRow, setReviewRow] = useState(null)
  const [reviewNote, setReviewNote] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    unitCode: '',
    unitName: '',
    processStage: '鼓风曝气',
    benchKwhPerM3: '0.16',
    unitStatus: '运行监控',
    unitId: '',
    logNo: '',
    periodMonth: thisMonth(),
    treatedM3: '20000',
    powerKwh: '3200',
    planNo: '',
    targetSavePct: '15',
    doLowerBoundMgL: '1.8',
    strategyDesc: '',
    lockNo: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const unitsSt = useLoad(() => biz.get(`${BASE}/units`, { plantId }), [plantId])
  const logsSt = useLoad(() => biz.get(`${BASE}/logs`, { plantId, periodMonth }), [plantId, periodMonth])
  const plansSt = useLoad(() => biz.get(`${BASE}/plans`, { plantId }), [plantId])
  const locksSt = useLoad(() => biz.get(`${BASE}/locks`, { plantId, periodMonth }), [plantId, periodMonth])

  const units = unitsSt.data?.list || []
  const logs = logsSt.data?.list || []
  const plans = plansSt.data?.list || []
  const locks = locksSt.data?.list || []
  const loadError = [unitsSt, logsSt, plansSt, locksSt].find(s => s.error)?.error

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(Number(p.id), p.shortName || p.name || `厂站#${p.id}`))
    return m
  }, [plants])

  const unitMap = useMemo(() => {
    const m = new Map()
    units.forEach(u => m.set(Number(u.id), u))
    return m
  }, [units])

  const stats = useMemo(() => {
    const runningUnits = units.filter(u => u.status === '运行监控').length
    const openOverLogs = logs.filter(l => l.status === '超耗待核').length
    const enabledPlans = plans.filter(p => p.status === '已启用').length
    const finalizedLocks = locks.filter(k => k.status === '已定稿锁定').length
    return { runningUnits, openOverLogs, enabledPlans, finalizedLocks }
  }, [units, logs, plans, locks])

  const reloadAll = () => {
    unitsSt.reload()
    logsSt.reload()
    plansSt.reload()
    locksSt.reload()
  }

  const activeUnitsForForm = useMemo(() => {
    const pid = Number(form.plantId)
    return units.filter(u => u.status === '运行监控' && (!pid || Number(u.plantId) === pid))
  }, [units, form.plantId])

  const unitSelectOptions = useMemo(() => activeUnitsForForm.map(u => ({
    v: String(u.id),
    n: `${u.unitCode} · ${u.unitName}（${u.processStage} · 基准 ${fmtN(u.benchKwhPerM3, 4)} kWh/m³）`,
  })), [activeUnitsForForm])

  const selectedUnitForForm = useMemo(
    () => unitMap.get(Number(form.unitId)) || null,
    [unitMap, form.unitId],
  )

  const logPreview = useMemo(() => {
    const m3Str = String(form.treatedM3 ?? '').trim()
    const kwhStr = String(form.powerKwh ?? '').trim()
    if (!m3Str || !kwhStr) return null
    const m3 = Number(m3Str)
    const kwh = Number(kwhStr)
    if (!Number.isFinite(m3) || m3 <= 0 || !Number.isFinite(kwh) || kwh <= 0) return null
    const unitKwh = kwh / m3
    const bench = Number(selectedUnitForForm?.benchKwhPerM3 || 0)
    const overPct = bench > 0 ? ((unitKwh - bench) / bench) * 100 : null
    return { unitKwh, overPct }
  }, [form.treatedM3, form.powerKwh, selectedUnitForForm])

  const openModal = kind => {
    const defaultPlant = String(plantId || wwtpPlants[0]?.id || '')
    const defaultUnits = units.filter(u => u.status === '运行监控' && (!defaultPlant || Number(u.plantId) === Number(defaultPlant)))
    const nowSeq = String(Date.now()).slice(-6)
    const pm = periodMonth || thisMonth()
    setForm({
      plantId: defaultPlant,
      unitCode: `WE-UNIT-${nowSeq}`,
      unitName: '',
      processStage: '鼓风曝气',
      benchKwhPerM3: '0.16',
      unitStatus: '运行监控',
      unitId: defaultUnits[0] ? String(defaultUnits[0].id) : '',
      logNo: `WE-LOG-${nowSeq}`,
      periodMonth: pm,
      treatedM3: '20000',
      powerKwh: '3200',
      planNo: `WE-PLAN-${nowSeq}`,
      targetSavePct: '15',
      doLowerBoundMgL: '1.8',
      strategyDesc: '',
      lockNo: `WE-LOCK-${pm.replace('-', '')}-${nowSeq.slice(-3)}`,
    })
    setModal(kind)
  }

  const handlePlantChangeInModal = nextPid => {
    const nextUnits = units.filter(u => u.status === '运行监控' && Number(u.plantId) === Number(nextPid))
    setForm(prev => ({
      ...prev,
      plantId: nextPid,
      unitId: nextUnits[0] ? String(nextUnits[0].id) : '',
    }))
  }

  const submitUnit = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!String(form.unitCode || '').trim()) return toast.err('请填写高耗能单元编码')
    if (!String(form.unitName || '').trim()) return toast.err('请填写高耗能单元名称')
    const benchKwhPerM3 = parseRequiredNum(form.benchKwhPerM3, '基准吨水电耗(kWh/m³)', { min: 0 })
    if (benchKwhPerM3 == null) return
    const ok = await run(() => biz.post(`${BASE}/units`, {
      plantId: Number(form.plantId),
      unitCode: String(form.unitCode).trim(),
      unitName: String(form.unitName).trim(),
      processStage: form.processStage,
      benchKwhPerM3,
      status: form.unitStatus,
    }), '高耗能单元台账已登记')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitLog = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!Number(form.unitId)) return toast.err('请选择运行监控中的高耗能单元')
    if (!String(form.logNo || '').trim()) return toast.err('请填写电耗监测单号')
    const treatedM3 = parseRequiredNum(form.treatedM3, '处理水量(m³)', { min: 0 })
    if (treatedM3 == null) return
    const powerKwh = parseRequiredNum(form.powerKwh, '耗电量(kWh)', { min: 0 })
    if (powerKwh == null) return
    const ok = await run(() => biz.post(`${BASE}/logs`, {
      plantId: Number(form.plantId),
      unitId: Number(form.unitId),
      logNo: String(form.logNo).trim(),
      periodMonth: String(form.periodMonth || '').trim(),
      treatedM3,
      powerKwh,
    }), '吨水电耗记录已核算落库')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitPlan = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!Number(form.unitId)) return toast.err('请选择运行监控中的高耗能单元')
    if (!String(form.planNo || '').trim()) return toast.err('请填写错峰曝气方案编号')
    if (!String(form.strategyDesc || '').trim()) return toast.err('请填写错峰曝气优化策略说明')
    const targetSavePct = parseRequiredNum(form.targetSavePct, '目标节电率(%)', { min: 0 })
    if (targetSavePct == null) return
    const doLowerBoundMgL = parseRequiredNum(form.doLowerBoundMgL, 'DO安全下限(mg/L)', { min: 0, allowZero: true })
    if (doLowerBoundMgL == null) return
    if (doLowerBoundMgL < 1.5) return toast.err('溶解氧 DO 控制下限不得低于 1.5 mg/L 安全红线')
    const ok = await run(() => biz.post(`${BASE}/plans`, {
      plantId: Number(form.plantId),
      unitId: Number(form.unitId),
      planNo: String(form.planNo).trim(),
      targetSavePct,
      doLowerBoundMgL,
      strategyDesc: String(form.strategyDesc).trim(),
    }), '低谷错峰曝气优化方案已提交，等待异人双签')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitLock = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!String(form.periodMonth || '').trim()) return toast.err('请填写定稿月份（YYYY-MM）')
    if (!String(form.lockNo || '').trim()) return toast.err('请填写月度定稿单号')
    const ok = await run(() => biz.post(`${BASE}/locks`, {
      plantId: Number(form.plantId),
      periodMonth: String(form.periodMonth).trim(),
      lockNo: String(form.lockNo).trim(),
    }), '月度能效定稿单已汇总生成')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitReview = async () => {
    if (!reviewRow) return
    if (!reviewNote.trim()) return toast.err('请填写红牌超耗归因复核说明')
    const ok = await run(
      () => biz.put(`${BASE}/logs/${reviewRow.id}/review`, { reviewNote: reviewNote.trim() }),
      '红牌超耗记录已完成异人复核归因',
    )
    if (ok) {
      setReviewRow(null)
      setReviewNote('')
      reloadAll()
    }
  }

  const handleApprovePlan = async row => {
    if (!window.confirm(`确认对错峰曝气方案「${row.planNo}」（目标节电 ${fmtN(row.targetSavePct, 2)}%，DO 下限 ${fmtN(row.doLowerBoundMgL, 2)} mg/L）执行异人双签启用吗？`)) {
      return
    }
    const ok = await run(
      () => biz.put(`${BASE}/plans/${row.id}/approve`, {}),
      '错峰曝气优化方案已双签启用',
    )
    if (ok) reloadAll()
  }

  const handleFinalizeLock = async row => {
    const plantName = plantNameMap.get(Number(row.plantId)) || `厂站#${row.plantId}`
    if (!window.confirm(`确认对「${plantName} · ${row.periodMonth}」月度能效定稿单（${row.lockNo}）执行异人双签定稿锁定吗？锁定后严禁该月补录电耗记录。`)) {
      return
    }
    const ok = await run(
      () => biz.put(`${BASE}/locks/${row.id}/lock`, {}),
      '月度能效已定稿锁定',
    )
    if (ok) reloadAll()
  }

  const unitCols = [
    { k: 'unitCode', t: '单元编码' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'unitName', t: '高耗能单元名称' },
    { k: 'processStage', t: '工艺段', r: r => <Tag c="blue">{r.processStage || '--'}</Tag> },
    { k: 'benchKwhPerM3', t: '基准吨水电耗(kWh/m³)', num: true, r: r => fmtN(r.benchKwhPerM3, 4) },
    { k: 'status', t: '监控状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const logCols = [
    { k: 'logNo', t: '监测单号' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'unitId',
      t: '高耗能单元',
      r: r => {
        const u = unitMap.get(Number(r.unitId))
        return u ? `${u.unitName} (${u.processStage})` : `单元#${r.unitId}`
      },
    },
    { k: 'periodMonth', t: '核算月份' },
    { k: 'treatedM3', t: '处理水量(m³)', num: true, r: r => fmtN(r.treatedM3, 1) },
    { k: 'powerKwh', t: '耗电量(kWh)', num: true, r: r => fmtN(r.powerKwh, 1) },
    { k: 'unitKwhPerM3', t: '实测吨水电耗(kWh/m³)', num: true, r: r => fmtN(r.unitKwhPerM3, 4) },
    {
      k: 'overPct',
      t: '超耗偏差(%)',
      num: true,
      r: r => <Tag c={r.overAlert ? 'red' : 'green'}>{`${Number(r.overPct) > 0 ? '+' : ''}${fmtN(r.overPct, 2)}%`}</Tag>,
    },
    { k: 'operator', t: '登记人' },
    { k: 'loggedAt', t: '记录时间', r: r => fmtT(r.loggedAt) },
    { k: 'reviewer', t: '红牌归因复核', r: r => r.reviewer ? `${r.reviewer}：${r.reviewNote || ''}` : '--' },
    { k: 'status', t: '状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '超耗待核'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => { setReviewRow(r); setReviewNote('') }}>异人复核</Btn>
        : <span className="biz-muted">--</span>),
    },
  ]

  const planCols = [
    { k: 'planNo', t: '方案编号' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'unitId',
      t: '高耗能单元',
      r: r => {
        const u = unitMap.get(Number(r.unitId))
        return u ? `${u.unitName} (${u.unitCode})` : `单元#${r.unitId}`
      },
    },
    { k: 'targetSavePct', t: '目标节电率(%)', num: true, r: r => `${fmtN(r.targetSavePct, 2)}%` },
    {
      k: 'doLowerBoundMgL',
      t: 'DO安全下限(mg/L)',
      num: true,
      r: r => <Tag c={Number(r.doLowerBoundMgL) >= 1.5 ? 'green' : 'red'}>{`${fmtN(r.doLowerBoundMgL, 2)} mg/L`}</Tag>,
    },
    { k: 'strategyDesc', t: '错峰调控策略' },
    { k: 'proposer', t: '提报人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '启用时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '方案状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待双签'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => handleApprovePlan(r)}>异人双签启用</Btn>
        : <span className="biz-muted">已启用</span>),
    },
  ]

  const lockCols = [
    { k: 'lockNo', t: '定稿单号' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'periodMonth', t: '核算月份' },
    { k: 'totalTreatedM3', t: '月处理水量(m³)', num: true, r: r => fmtN(r.totalTreatedM3, 1) },
    { k: 'totalPowerKwh', t: '月累计电耗(kWh)', num: true, r: r => fmtN(r.totalPowerKwh, 1) },
    { k: 'avgKwhPerM3', t: '综合吨水电耗(kWh/m³)', num: true, r: r => fmtN(r.avgKwhPerM3, 4) },
    { k: 'creator', t: '汇总发起人' },
    { k: 'approver', t: '双签定稿人', r: r => r.approver || '--' },
    { k: 'lockedAt', t: '定稿时间', r: r => fmtT(r.lockedAt) },
    { k: 'status', t: '定稿状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待双签锁定'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => handleFinalizeLock(r)}>异人定稿锁定</Btn>
        : <span className="biz-muted">已锁定</span>),
    },
  ]

  return <div className="biz-page">
    <div className="biz-grid-4">
      <Stat k="运行监控单元" v={stats.runningUnits} unit="套" tone="blue" icon="cpu" />
      <Stat k="超耗红牌待核" v={stats.openOverLogs} unit="条" tone="red" icon="alert" />
      <Stat k="已启用错峰方案" v={stats.enabledPlans} unit="项" tone="green" icon="zap" />
      <Stat k="已定稿能效月报" v={stats.finalizedLocks} unit="份" tone="purple" icon="lock" />
    </div>

    <Card
      title="污水厂吨水电耗红牌审计与错峰曝气管控"
      sub="高耗能单元台账 · 吨水电耗超 15% 红牌异人复核 · 低谷错峰曝气 DO≥1.5 双签与月度能效定稿锁"
      ext={<>
        <Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新</Btn>
        <Btn sm kind="pri" onClick={() => openModal('unit')}>+ 新增高耗能单元</Btn>
        <Btn sm kind="ok" onClick={() => openModal('log')}>+ 登记吨水电耗</Btn>
        <Btn sm onClick={() => openModal('plan')}>+ 提交错峰方案</Btn>
        <Btn sm onClick={() => openModal('lock')}>+ 生成月度定稿</Btn>
      </>}
    >
      {loadError && <div className="biz-alert biz-err">加载失败：{loadError}</div>}

      <FilterBar>
        <PlantSelect plants={wwtpPlants} value={plantId} onChange={setPlantId} />
        <Input
          style={{ width: 150 }}
          placeholder="月份如 2026-12"
          value={periodMonth}
          onChange={setPeriodMonth}
        />
        {periodMonth && <Btn sm kind="soft" onClick={() => setPeriodMonth('')}>清除月份</Btn>}
      </FilterBar>

      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { k: 'units', n: '高耗能单元', c: units.length },
          { k: 'logs', n: '吨水电耗监测', c: stats.openOverLogs || logs.length },
          { k: 'plans', n: '错峰曝气方案', c: plans.length },
          { k: 'locks', n: '月度能效定稿', c: locks.length },
        ]}
      />

      {tab === 'units' && <Table columns={unitCols} rows={units} loading={unitsSt.loading} empty="暂无高耗能单元台账" />}
      {tab === 'logs' && <Table columns={logCols} rows={logs} loading={logsSt.loading} empty="暂无吨水电耗监测记录" />}
      {tab === 'plans' && <Table columns={planCols} rows={plans} loading={plansSt.loading} empty="暂无低谷错峰曝气方案" />}
      {tab === 'locks' && <Table columns={lockCols} rows={locks} loading={locksSt.loading} empty="暂无月度能效定稿记录" />}
    </Card>

    {modal === 'unit' && (
      <Modal
        title="新增高耗能工艺单元台账"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitUnit}>保存单元台账</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={wwtpPlants} all="请选择归属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} />
          </Field>
          <Field label="单元编码" req>
            <Input value={form.unitCode} onChange={v => setField('unitCode', v)} placeholder="如 WE-UNIT-01" />
          </Field>
          <Field label="单元名称" req full>
            <Input value={form.unitName} onChange={v => setField('unitName', v)} placeholder="如 一期生物池磁悬浮鼓风机组" />
          </Field>
          <Field label="所属工艺段" req>
            <Select value={form.processStage} onChange={v => setField('processStage', v)} options={STAGE_OPTIONS} />
          </Field>
          <Field label="基准吨水电耗(kWh/m³)" req hint="必须大于 0，超基准 15% 将自动触发红牌告警">
            <Input type="number" step="0.001" value={form.benchKwhPerM3} onChange={v => setField('benchKwhPerM3', v)} />
          </Field>
          <Field label="监控状态" req>
            <Select value={form.unitStatus} onChange={v => setField('unitStatus', v)} options={UNIT_STATUS_OPTIONS} />
          </Field>
        </div>
      </Modal>
    )}

    {modal === 'log' && (
      <Modal
        title="登记单元吨水电耗监测"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitLog}>提交并自动核算</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={wwtpPlants} all="请选择归属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
          </Field>
          <Field label="监测单号" req>
            <Input value={form.logNo} onChange={v => setField('logNo', v)} placeholder="如 WE-LOG-202612-01" />
          </Field>
          <Field label="高耗能单元" req full hint="仅允许选择运行监控状态的同厂站单元，已定稿锁定月份禁止补录">
            <Select
              value={form.unitId}
              onChange={v => setField('unitId', v)}
              all="请选择运行监控单元"
              options={unitSelectOptions}
            />
          </Field>
          <Field label="核算月份(YYYY-MM)" req>
            <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="2026-12" />
          </Field>
          <Field label="处理水量(m³)" req>
            <Input type="number" step="1" value={form.treatedM3} onChange={v => setField('treatedM3', v)} />
          </Field>
          <Field label="耗电量(kWh)" req>
            <Input type="number" step="1" value={form.powerKwh} onChange={v => setField('powerKwh', v)} />
          </Field>
          {logPreview && (
            <Field label="实时单耗试算" full>
              <div className="biz-muted" style={{ fontSize: 13 }}>
                预计吨水电耗 <b>{fmtN(logPreview.unitKwh, 4)} kWh/m³</b>
                {logPreview.overPct != null && `，相对基准偏差 ${logPreview.overPct > 0 ? '+' : ''}${fmtN(logPreview.overPct, 2)}%（超过 +15% 将触发红牌超耗待核）`}
              </div>
            </Field>
          )}
        </div>
      </Modal>
    )}

    {modal === 'plan' && (
      <Modal
        title="提交低谷错峰曝气优化方案"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitPlan}>提交双签审批</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={wwtpPlants} all="请选择归属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
          </Field>
          <Field label="方案编号" req>
            <Input value={form.planNo} onChange={v => setField('planNo', v)} placeholder="如 WE-PLAN-202612-01" />
          </Field>
          <Field label="适用高耗能单元" req full>
            <Select
              value={form.unitId}
              onChange={v => setField('unitId', v)}
              all="请选择运行监控单元"
              options={unitSelectOptions}
            />
          </Field>
          <Field label="目标节电率(%)" req hint="合理区间 (0, 40]%">
            <Input type="number" step="0.5" value={form.targetSavePct} onChange={v => setField('targetSavePct', v)} />
          </Field>
          <Field label="DO安全下限(mg/L)" req hint="硬红线 ≥ 1.5 mg/L，确保硝化出水水质安全">
            <Input type="number" step="0.1" value={form.doLowerBoundMgL} onChange={v => setField('doLowerBoundMgL', v)} />
          </Field>
          <Field label="错峰调控策略说明" req full>
            <Area
              rows={4}
              value={form.strategyDesc}
              onChange={v => setField('strategyDesc', v)}
              placeholder="请明确谷电/峰电时段鼓风机频率区间、溶解氧闭环联动阈值与出水氨氮保障措施"
            />
          </Field>
        </div>
      </Modal>
    )}

    {modal === 'lock' && (
      <Modal
        title="生成月度能效定稿单"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitLock}>汇总生成定稿单</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={wwtpPlants} all="请选择归属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} />
          </Field>
          <Field label="核算月份(YYYY-MM)" req hint="同厂站同月份仅允许生成一份月度定稿单">
            <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="2026-12" />
          </Field>
          <Field label="定稿单号" req full>
            <Input value={form.lockNo} onChange={v => setField('lockNo', v)} placeholder="如 WE-LOCK-202612-01" />
          </Field>
        </div>
      </Modal>
    )}

    {reviewRow && (
      <Modal
        title={`红牌超耗归因复核 · ${reviewRow.logNo}`}
        onClose={() => setReviewRow(null)}
        footer={<>
          <Btn onClick={() => setReviewRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitReview}>确认异人复核归因</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="超耗红牌概况" full>
            <div className="biz-muted" style={{ fontSize: 13 }}>
              实测吨水电耗 <b>{fmtN(reviewRow.unitKwhPerM3, 4)} kWh/m³</b>，
              超耗偏差 <b>+{fmtN(reviewRow.overPct, 2)}%</b>，
              核算月份：{reviewRow.periodMonth}，登记操作人：{reviewRow.operator || '--'}
            </div>
          </Field>
          <Field label="超耗归因复核结论" req full hint="复核人必须与电耗登记操作人为不同人员">
            <Area
              rows={4}
              value={reviewNote}
              onChange={setReviewNote}
              placeholder="请填写进水负荷突变、高氨氮冲击、鼓风机喘振检修或仪表校准等具体归因结论"
            />
          </Field>
        </div>
      </Modal>
    )}
  </div>
}
