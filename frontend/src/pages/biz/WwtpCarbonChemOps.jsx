import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth, toast,
} from './kit'

const BASE = '/t77-carbon-chem'

const CHEM_TYPE_OPTIONS = [
  { v: '乙酸钠', n: '乙酸钠（碳源）' },
  { v: '葡萄糖', n: '葡萄糖（碳源）' },
  { v: 'PAC', n: 'PAC（聚合氯化铝·除磷）' },
  { v: '聚合硫酸铁', n: '聚合硫酸铁（除磷）' },
]

const BENCHMARK_STATUS_OPTIONS = [
  { v: '生效中', n: '生效中' },
  { v: '停用', n: '停用' },
]

const STATUS_LABEL = {
  合格在库: '合格在库',
  拒收锁批: '拒收锁批',
  耗尽: '耗尽',
  正常: '正常',
  超耗待复核: '超耗待复核',
  已复核归因: '已复核归因',
  生效中: '生效中',
  停用: '停用',
  待定稿: '待定稿',
  已锁定: '已锁定',
}

const STATUS_TONE = {
  合格在库: 'green',
  拒收锁批: 'red',
  耗尽: 'gray',
  正常: 'green',
  超耗待复核: 'red',
  已复核归因: 'blue',
  生效中: 'green',
  停用: 'gray',
  待定稿: 'orange',
  已锁定: 'purple',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}格式无效`)
    return null
  }
  return n
}

export default function WwtpCarbonChemOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [tab, setTab] = useState('batches')
  const [modal, setModal] = useState('')
  const [reviewRow, setReviewRow] = useState(null)
  const [reviewNote, setReviewNote] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    batchNo: '',
    chemType: '乙酸钠',
    minPurityPct: '25',
    actualPurityPct: '26.5',
    stockTon: '15',
    batchId: '',
    dosageNo: '',
    periodMonth: thisMonth(),
    inflowM3: '20000',
    targetDoseMgL: '50',
    actualKg: '1000',
    stdDoseMgL: '50',
    maxOverPct: '15',
    status: '生效中',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const batchesSt = useLoad(() => biz.get(`${BASE}/batches`, { plantId }), [plantId])
  const dosagesSt = useLoad(() => biz.get(`${BASE}/dosages`, { plantId, periodMonth }), [plantId, periodMonth])
  const benchmarksSt = useLoad(() => biz.get(`${BASE}/benchmarks`, { plantId }), [plantId])
  const auditsSt = useLoad(() => biz.get(`${BASE}/audits`, { plantId, periodMonth }), [plantId, periodMonth])

  const batches = batchesSt.data?.list || []
  const dosages = dosagesSt.data?.list || []
  const benchmarks = benchmarksSt.data?.list || []
  const audits = auditsSt.data?.list || []

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(Number(p.id), p.shortName || p.name || `厂站#${p.id}`))
    return m
  }, [plants])

  const batchMap = useMemo(() => {
    const m = new Map()
    batches.forEach(b => m.set(Number(b.id), b))
    return m
  }, [batches])

  const stats = useMemo(() => {
    const qualifiedBatches = batches.filter(b => b.status === '合格在库').length
    const rejectedBatches = batches.filter(b => b.status === '拒收锁批').length
    const openAlerts = dosages.filter(d => d.status === '超耗待复核').length
    const lockedAudits = audits.filter(a => a.status === '已锁定').length
    return { qualifiedBatches, rejectedBatches, openAlerts, lockedAudits }
  }, [batches, dosages, audits])

  const reloadAll = () => {
    batchesSt.reload()
    dosagesSt.reload()
    benchmarksSt.reload()
    auditsSt.reload()
  }

  const availableBatchesForForm = useMemo(() => {
    const pid = Number(form.plantId)
    return batches.filter(b => b.status === '合格在库' && Number(b.stockTon) > 0 && (!pid || Number(b.plantId) === pid))
  }, [batches, form.plantId])

  const batchSelectOptions = useMemo(() => availableBatchesForForm.map(b => ({
    v: String(b.id),
    n: `${b.batchNo} · ${b.chemType}（余 ${fmtN(b.stockTon, 3)} t / 纯度 ${fmtN(b.actualPurityPct, 1)}%）`,
  })), [availableBatchesForForm])

  const dosagePreview = useMemo(() => {
    const inflow = Number(form.inflowM3)
    const kg = Number(form.actualKg)
    const target = Number(form.targetDoseMgL)
    if (!inflow || inflow <= 0 || !kg || kg <= 0) return null
    const actualDose = (kg * 1000) / inflow
    const dev = target > 0 ? ((actualDose - target) / target) * 100 : null
    return { actualDose, dev }
  }, [form.inflowM3, form.actualKg, form.targetDoseMgL])

  const wwtpPlants = useMemo(
    () => plants.filter(p => ((p.bizType || '').trim() || 'wwtp') === 'wwtp'),
    [plants],
  )

  const openModal = kind => {
    const defaultPlant = String(plantId || wwtpPlants[0]?.id || '')
    const defaultBatches = batches.filter(b => b.status === '合格在库' && Number(b.stockTon) > 0 && (!defaultPlant || Number(b.plantId) === Number(defaultPlant)))
    const nowSeq = String(Date.now()).slice(-6)
    setForm({
      plantId: defaultPlant,
      batchNo: `CC-BT-${nowSeq}`,
      chemType: '乙酸钠',
      minPurityPct: '25',
      actualPurityPct: '26.5',
      stockTon: '15',
      batchId: defaultBatches[0] ? String(defaultBatches[0].id) : '',
      dosageNo: `CC-DS-${nowSeq}`,
      periodMonth: periodMonth || thisMonth(),
      inflowM3: '20000',
      targetDoseMgL: '50',
      actualKg: '1000',
      stdDoseMgL: '50',
      maxOverPct: '15',
      status: '生效中',
    })
    setModal(kind)
  }

  const handlePlantChangeInModal = nextPid => {
    const nextBatches = batches.filter(b => b.status === '合格在库' && Number(b.stockTon) > 0 && Number(b.plantId) === Number(nextPid))
    setForm(prev => ({
      ...prev,
      plantId: nextPid,
      batchId: nextBatches[0] ? String(nextBatches[0].id) : '',
    }))
  }

  const submitBatch = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!String(form.batchNo || '').trim()) return toast.err('请填写药剂批次号')
    const minPurityPct = parseRequiredNum(form.minPurityPct, '最低合格纯度(%)')
    if (minPurityPct === null) return
    const actualPurityPct = parseRequiredNum(form.actualPurityPct, '实测有效纯度(%)')
    if (actualPurityPct === null) return
    const stockTon = parseRequiredNum(form.stockTon, '入库重量(吨)')
    if (stockTon === null) return
    const ok = await run(() => biz.post(`${BASE}/batches`, {
      plantId: Number(form.plantId),
      batchNo: String(form.batchNo).trim(),
      chemType: form.chemType,
      minPurityPct,
      actualPurityPct,
      stockTon,
    }), '药剂批次化验台账已登记')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitDosage = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!Number(form.batchId)) return toast.err('请选择合格在库的药剂批次')
    if (!String(form.dosageNo || '').trim()) return toast.err('请填写投加单号')
    const inflowM3 = parseRequiredNum(form.inflowM3, '进水处理量(m³)')
    if (inflowM3 === null) return
    const targetDoseMgL = parseRequiredNum(form.targetDoseMgL, '基准/目标单耗(mg/L)')
    if (targetDoseMgL === null) return
    const actualKg = parseRequiredNum(form.actualKg, '实际投加重量(kg)')
    if (actualKg === null) return
    const ok = await run(() => biz.post(`${BASE}/dosages`, {
      plantId: Number(form.plantId),
      batchId: Number(form.batchId),
      dosageNo: String(form.dosageNo).trim(),
      periodMonth: String(form.periodMonth || '').trim(),
      inflowM3,
      targetDoseMgL,
      actualKg,
    }), '精准投加记录已提交并扣减库存')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitBenchmark = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    const stdDoseMgL = parseRequiredNum(form.stdDoseMgL, '标准投加单耗(mg/L)')
    if (stdDoseMgL === null) return
    const maxOverPct = parseRequiredNum(form.maxOverPct, '超耗告警上限(%)')
    if (maxOverPct === null) return
    const ok = await run(() => biz.post(`${BASE}/benchmarks`, {
      plantId: Number(form.plantId),
      chemType: form.chemType,
      stdDoseMgL,
      maxOverPct,
      status: form.status,
    }), '单耗基准配置已保存')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitAudit = async () => {
    if (!Number(form.plantId)) return toast.err('请选择所属污水厂')
    if (!String(form.periodMonth || '').trim()) return toast.err('请填写考核月份（YYYY-MM）')
    const ok = await run(() => biz.post(`${BASE}/audits`, {
      plantId: Number(form.plantId),
      periodMonth: String(form.periodMonth).trim(),
    }), '月度单耗考核汇总已生成')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitReview = async () => {
    if (!reviewRow) return
    if (!reviewNote.trim()) return toast.err('请填写超耗异常归因说明')
    const ok = await run(
      () => biz.put(`${BASE}/dosages/${reviewRow.id}/review`, { reviewNote: reviewNote.trim() }),
      '超耗异常已完成异人复核归因',
    )
    if (ok) {
      setReviewRow(null)
      setReviewNote('')
      reloadAll()
    }
  }

  const handleLockAudit = async row => {
    if (!window.confirm(`确定对「${plantNameMap.get(Number(row.plantId)) || `厂站#${row.plantId}`} · ${row.periodMonth}」月度单耗考核执行异人双签定稿锁定吗？锁定后该月禁止补录投加。`)) {
      return
    }
    const ok = await run(
      () => biz.put(`${BASE}/audits/${row.id}/lock`, {}),
      '月度单耗考核已定稿锁定',
    )
    if (ok) reloadAll()
  }

  const batchCols = [
    { k: 'batchNo', t: '批次号' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'chemType', t: '药剂类型' },
    { k: 'minPurityPct', t: '最低纯度(%)', num: true, r: r => fmtN(r.minPurityPct, 2) },
    { k: 'actualPurityPct', t: '实测纯度(%)', num: true, r: r => fmtN(r.actualPurityPct, 2) },
    { k: 'stockTon', t: '当前库存(t)', num: true, r: r => fmtN(r.stockTon, 4) },
    { k: 'inspector', t: '化验人' },
    { k: 'testedAt', t: '化验时间', r: r => fmtT(r.testedAt) },
    { k: 'status', t: '批次状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const dosageCols = [
    { k: 'dosageNo', t: '投加单号' },
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'batchId',
      t: '药剂批次',
      r: r => {
        const b = batchMap.get(Number(r.batchId))
        return b ? `${b.batchNo} (${b.chemType})` : `批次#${r.batchId}`
      },
    },
    { k: 'periodMonth', t: '考核月份' },
    { k: 'inflowM3', t: '进水量(m³)', num: true, r: r => fmtN(r.inflowM3, 1) },
    { k: 'actualKg', t: '投加量(kg)', num: true, r: r => fmtN(r.actualKg, 2) },
    { k: 'targetDoseMgL', t: '基准单耗(mg/L)', num: true, r: r => fmtN(r.targetDoseMgL, 2) },
    { k: 'actualDoseMgL', t: '实测单耗(mg/L)', num: true, r: r => fmtN(r.actualDoseMgL, 2) },
    {
      k: 'deviationPct',
      t: '单耗偏差(%)',
      num: true,
      r: r => <Tag c={r.overAlert ? 'red' : 'green'}>{`${Number(r.deviationPct) > 0 ? '+' : ''}${fmtN(r.deviationPct, 2)}%`}</Tag>,
    },
    { k: 'operator', t: '操作人' },
    { k: 'reviewer', t: '复核归因', r: r => r.reviewer ? `${r.reviewer}：${r.reviewNote || ''}` : '--' },
    { k: 'status', t: '状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '超耗待复核'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => { setReviewRow(r); setReviewNote('') }}>复核归因</Btn>
        : <span className="biz-muted">--</span>),
    },
  ]

  const benchmarkCols = [
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'chemType', t: '药剂类型' },
    { k: 'stdDoseMgL', t: '标准单耗(mg/L)', num: true, r: r => fmtN(r.stdDoseMgL, 2) },
    { k: 'maxOverPct', t: '超耗告警上限(%)', num: true, r: r => `+${fmtN(r.maxOverPct, 2)}%` },
    { k: 'updatedBy', t: '维护人' },
    { k: 'status', t: '状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const auditCols = [
    { k: 'plantId', t: '所属厂站', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'periodMonth', t: '考核月份' },
    { k: 'totalTon', t: '月累计药耗(t)', num: true, r: r => fmtN(r.totalTon, 4) },
    { k: 'avgDeviationPct', t: '平均单耗偏差(%)', num: true, r: r => `${fmtN(r.avgDeviationPct, 2)}%` },
    {
      k: 'openAlertCount',
      t: '待复核超耗数',
      num: true,
      r: r => <Tag c={Number(r.openAlertCount) > 0 ? 'red' : 'green'}>{Number(r.openAlertCount) || 0}</Tag>,
    },
    { k: 'creator', t: '汇总发起人' },
    { k: 'approver', t: '双签定稿人', r: r => r.approver || '--' },
    { k: 'lockedAt', t: '锁定时间', r: r => fmtT(r.lockedAt) },
    { k: 'status', t: '考核状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待定稿'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => handleLockAudit(r)}>异人定稿锁定</Btn>
        : <span className="biz-muted">已锁定</span>),
    },
  ]

  return <div className="biz-page">
    <div className="biz-grid-4">
      <Stat k="合格在库批次" v={stats.qualifiedBatches} unit="批" tone="green" icon="checkCircle" />
      <Stat k="拒收锁批拦截" v={stats.rejectedBatches} unit="批" tone="red" icon="xCircle" />
      <Stat k="待复核超耗告警" v={stats.openAlerts} unit="条" tone="orange" icon="alert" />
      <Stat k="已锁定考核月报" v={stats.lockedAudits} unit="份" tone="purple" icon="lock" />
    </div>

    <Card
      title="污水厂外加碳源与除磷药剂管控"
      sub="批次化验拒收锁批 · 精准投加与 C/N 超耗告警 · 异人复核归因与月度单耗考核定稿"
      ext={<>
        <Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新</Btn>
        <Btn sm kind="pri" onClick={() => openModal('batch')}>+ 批次化验入库</Btn>
        <Btn sm kind="ok" onClick={() => openModal('dosage')}>+ 精准投加登记</Btn>
        <Btn sm onClick={() => openModal('benchmark')}>配置单耗基准</Btn>
        <Btn sm onClick={() => openModal('audit')}>生成月度考核</Btn>
      </>}
    >
      <FilterBar>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} bizType="wwtp" />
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
          { k: 'batches', n: '药剂批次台账', c: batches.length },
          { k: 'dosages', n: '精准投加与超耗告警', c: stats.openAlerts || undefined },
          { k: 'benchmarks', n: '单耗基准配置', c: benchmarks.length },
          { k: 'audits', n: '月度单耗考核', c: audits.length },
        ]}
      />

      {tab === 'batches' && <Table columns={batchCols} rows={batches} loading={batchesSt.loading} empty="暂无药剂批次化验记录" />}
      {tab === 'dosages' && <Table columns={dosageCols} rows={dosages} loading={dosagesSt.loading} empty="暂无精准投加记录" />}
      {tab === 'benchmarks' && <Table columns={benchmarkCols} rows={benchmarks} loading={benchmarksSt.loading} empty="暂无药剂单耗基准配置" />}
      {tab === 'audits' && <Table columns={auditCols} rows={audits} loading={auditsSt.loading} empty="暂无月度单耗考核台账" />}
    </Card>

    {modal === 'batch' && (
      <Modal
        title="药剂到厂批次化验登记"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitBatch}>提交化验结果</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={plants} all="请选择所属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} bizType="wwtp" />
          </Field>
          <Field label="批次号" req>
            <Input value={form.batchNo} onChange={v => setField('batchNo', v)} placeholder="如 CC-BT-202612-01" />
          </Field>
          <Field label="药剂类型" req>
            <Select value={form.chemType} onChange={v => setField('chemType', v)} options={CHEM_TYPE_OPTIONS} />
          </Field>
          <Field label="入库重量(吨)" req>
            <Input type="number" step="0.01" value={form.stockTon} onChange={v => setField('stockTon', v)} />
          </Field>
          <Field label="最低合格纯度(%)" req>
            <Input type="number" step="0.1" value={form.minPurityPct} onChange={v => setField('minPurityPct', v)} />
          </Field>
          <Field label="实测有效纯度(%)" req hint="低于最低合格纯度将自动置为“拒收锁批”并禁止投加">
            <Input type="number" step="0.1" value={form.actualPurityPct} onChange={v => setField('actualPurityPct', v)} />
          </Field>
        </div>
      </Modal>
    )}

    {modal === 'dosage' && (
      <Modal
        title="精准投加与单耗核算登记"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitDosage}>确认投加并扣库存</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={plants} all="请选择所属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} bizType="wwtp" />
          </Field>
          <Field label="投加单号" req>
            <Input value={form.dosageNo} onChange={v => setField('dosageNo', v)} placeholder="如 CC-DS-202612-01" />
          </Field>
          <Field label="选用合格批次" req full hint="系统已自动过滤拒收锁批及耗尽批次，仅允许合格在库批次投加">
            <Select
              value={form.batchId}
              onChange={v => setField('batchId', v)}
              all="请选择合格在库批次"
              options={batchSelectOptions}
            />
          </Field>
          <Field label="考核月份(YYYY-MM)" req>
            <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="2026-12" />
          </Field>
          <Field label="进水处理量(m³)" req>
            <Input type="number" step="1" value={form.inflowM3} onChange={v => setField('inflowM3', v)} />
          </Field>
          <Field label="基准/目标单耗(mg/L)" req hint="填 0 将自动匹配生效中单耗基准">
            <Input type="number" step="0.1" value={form.targetDoseMgL} onChange={v => setField('targetDoseMgL', v)} />
          </Field>
          <Field label="实际投加重量(kg)" req>
            <Input type="number" step="0.1" value={form.actualKg} onChange={v => setField('actualKg', v)} />
          </Field>
          {dosagePreview && (
            <Field label="实时单耗试算" full>
              <div className="biz-muted" style={{ fontSize: 13 }}>
                预计实测单耗 <b>{fmtN(dosagePreview.actualDose, 2)} mg/L</b>
                {dosagePreview.dev != null && `，相对目标偏差 ${dosagePreview.dev > 0 ? '+' : ''}${fmtN(dosagePreview.dev, 2)}%（超过基准阈值将触发超耗待复核告警）`}
              </div>
            </Field>
          )}
        </div>
      </Modal>
    )}

    {modal === 'benchmark' && (
      <Modal
        title="配置厂站药剂单耗基准"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitBenchmark}>保存单耗基准</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={plants} all="请选择所属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} bizType="wwtp" />
          </Field>
          <Field label="药剂类型" req>
            <Select value={form.chemType} onChange={v => setField('chemType', v)} options={CHEM_TYPE_OPTIONS} />
          </Field>
          <Field label="标准投加单耗(mg/L)" req>
            <Input type="number" step="0.1" value={form.stdDoseMgL} onChange={v => setField('stdDoseMgL', v)} />
          </Field>
          <Field label="超耗告警上限(%)" req hint="默认 +15%">
            <Input type="number" step="0.5" value={form.maxOverPct} onChange={v => setField('maxOverPct', v)} />
          </Field>
          <Field label="基准状态" req>
            <Select value={form.status} onChange={v => setField('status', v)} options={BENCHMARK_STATUS_OPTIONS} />
          </Field>
        </div>
      </Modal>
    )}

    {modal === 'audit' && (
      <Modal
        title="生成/汇总月度单耗考核"
        onClose={() => setModal('')}
        footer={<>
          <Btn onClick={() => setModal('')}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitAudit}>生成月报汇总</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="所属污水厂" req>
            <PlantSelect plants={plants} all="请选择所属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} bizType="wwtp" />
          </Field>
          <Field label="考核月份(YYYY-MM)" req hint="仅汇总未锁定月份；定稿锁定需由异人双签且当月无待复核超耗告警">
            <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="2026-12" />
          </Field>
        </div>
      </Modal>
    )}

    {reviewRow && (
      <Modal
        title={`超耗异常归因复核 · ${reviewRow.dosageNo}`}
        onClose={() => setReviewRow(null)}
        footer={<>
          <Btn onClick={() => setReviewRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitReview}>确认异人复核归因</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="超耗概况" full>
            <div className="biz-muted" style={{ fontSize: 13 }}>
              实测单耗 <b>{fmtN(reviewRow.actualDoseMgL, 2)} mg/L</b>，基准 <b>{fmtN(reviewRow.targetDoseMgL, 2)} mg/L</b>，
              偏差 <b>+{fmtN(reviewRow.deviationPct, 2)}%</b>，投加操作人：{reviewRow.operator || '--'}
            </div>
          </Field>
          <Field label="异常归因核查说明" req full hint="复核人须与投加操作人为不同人员">
            <Area
              rows={4}
              value={reviewNote}
              onChange={setReviewNote}
              placeholder="请填写进水碳氮比波动、降雨冲击或仪表校准等具体归因结论"
            />
          </Field>
        </div>
      </Modal>
    )}
  </div>
}
