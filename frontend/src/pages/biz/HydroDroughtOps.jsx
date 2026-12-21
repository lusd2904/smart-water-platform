import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, toast,
} from './kit'

const BASE = '/t83-hydro-drought'

const GRADE_TONE = {
  常态: 'green',
  黄色抗旱: 'orange',
  红色特旱锁工业: 'red',
}

const USE_TONE = {
  城乡生活保供: 'blue',
  农业灌溉: 'green',
  工业生产: 'purple',
}

const STATUS_TONE = {
  已核销放水: 'green',
  待双签派遣: 'orange',
  已完成送水: 'green',
  待双签解警: 'purple',
  已解除旱警: 'green',
}

const USE_OPTIONS = [
  { v: '城乡生活保供', n: '城乡生活保供（特旱期唯一放行）' },
  { v: '农业灌溉', n: '农业灌溉（红色特旱锁工业期禁批）' },
  { v: '工业生产', n: '工业生产（红色特旱锁工业期禁批）' },
]

const parseRequiredNum = (raw, label, { min = null, allowZero = false, integer = false } = {}) => {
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
  if (integer && !Number.isInteger(n)) {
    toast.err(`${label}必须为整数`)
    return null
  }
  if (min != null && (allowZero ? n < min : n <= min)) {
    toast.err(`${label}必须${allowZero ? '大于等于' : '大于'} ${min}`)
    return null
  }
  return n
}

export default function HydroDroughtOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('sources')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    sourceCode: '',
    sourceName: '',
    deadLevelM: '120',
    currentLevelM: '124.5',
    availableWanM3: '180',
    sourceId: '',
    allocNo: '',
    useCategory: '城乡生活保供',
    requestWanM3: '5',
    orderNo: '',
    targetTown: '',
    truckCount: '6',
    volumeM3: '120',
    liftNo: '',
    observedLevelM: '125',
    replenishNote: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const sourcesSt = useLoad(() => biz.get(`${BASE}/sources`, { plantId }), [plantId])
  const allocsSt = useLoad(() => biz.get(`${BASE}/allocs`, { plantId }), [plantId])
  const tankersSt = useLoad(() => biz.get(`${BASE}/tankers`, { plantId }), [plantId])
  const liftsSt = useLoad(() => biz.get(`${BASE}/lifts`, { plantId }), [plantId])

  const sources = sourcesSt.data?.list || []
  const allocs = allocsSt.data?.list || []
  const tankers = tankersSt.data?.list || []
  const lifts = liftsSt.data?.list || []

  const sourceMap = useMemo(() => {
    const m = new Map()
    sources.forEach(s => m.set(Number(s.id), s))
    return m
  }, [sources])

  const reloadAll = () => {
    sourcesSt.reload()
    allocsSt.reload()
    tankersSt.reload()
    liftsSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    const scopedSources = sources.filter(s => !defaultPlant || Number(s.plantId) === Number(defaultPlant))
    const preferredSource = kind === 'lift'
      ? (scopedSources.find(s => s.droughtGrade !== '常态') || scopedSources[0])
      : kind === 'tanker'
        ? (scopedSources.find(s => s.droughtGrade === '红色特旱锁工业') || scopedSources[0])
        : scopedSources[0]
    const safeLevel = preferredSource ? String(Number((Number(preferredSource.deadLevelM || 0) + 3.5).toFixed(2))) : '125'
    setForm({
      plantId: defaultPlant,
      sourceCode: '',
      sourceName: '',
      deadLevelM: '120',
      currentLevelM: '124.5',
      availableWanM3: '180',
      sourceId: preferredSource ? String(preferredSource.id) : '',
      allocNo: '',
      useCategory: '城乡生活保供',
      requestWanM3: '5',
      orderNo: '',
      targetTown: '',
      truckCount: '6',
      volumeM3: '120',
      liftNo: '',
      observedLevelM: safeLevel,
      replenishNote: '',
    })
    setModal(kind)
  }

  const sourceOptions = useMemo(() => {
    const scoped = sources.filter(s => !form.plantId || Number(s.plantId) === Number(form.plantId))
    return [
      { v: '', n: '请选择抗旱水源' },
      ...scoped.map(s => ({
        v: String(s.id),
        n: `${s.sourceName}（${s.sourceCode} · ${s.droughtGrade} · 可用 ${fmtN(s.availableWanM3, 2)} 万m³）`,
      })),
    ]
  }, [sources, form.plantId])

  const selectedSource = sourceMap.get(Number(form.sourceId))

  const sourceLabel = id => {
    const s = sourceMap.get(Number(id))
    return s ? `${s.sourceName}（${s.sourceCode}）` : `#${id || '--'}`
  }

  const handleSubmit = async () => {
    const p = Number(form.plantId)
    if (!p) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok
    if (modal === 'source') {
      const deadLevelM = parseRequiredNum(form.deadLevelM, '死水位红线（m）', { min: 0 })
      if (deadLevelM == null) return
      const currentLevelM = parseRequiredNum(form.currentLevelM, '当前实时水位（m）', { min: 0, allowZero: true })
      if (currentLevelM == null) return
      const availableWanM3 = parseRequiredNum(form.availableWanM3, '可用抗旱库容（万m³）', { min: 0, allowZero: true })
      if (availableWanM3 == null) return
      ok = await run(() => biz.post(`${BASE}/sources`, {
        plantId: p,
        sourceCode: form.sourceCode.trim(),
        sourceName: form.sourceName.trim(),
        deadLevelM,
        currentLevelM,
        availableWanM3,
      }), '抗旱水源水库已登记并自动定级')
    } else if (modal === 'alloc') {
      const sid = Number(form.sourceId)
      if (!sid) {
        toast.err('请选择放水水源')
        return
      }
      const requestWanM3 = parseRequiredNum(form.requestWanM3, '申请核销水量（万m³）', { min: 0 })
      if (requestWanM3 == null) return
      ok = await run(() => biz.post(`${BASE}/allocs`, {
        plantId: p,
        sourceId: sid,
        allocNo: form.allocNo.trim(),
        useCategory: form.useCategory,
        requestWanM3,
      }), '分档供水配额已原子扣减并核销放水')
    } else if (modal === 'tanker') {
      const sid = Number(form.sourceId)
      if (!sid) {
        toast.err('请选择取水水源')
        return
      }
      const truckCount = parseRequiredNum(form.truckCount, '拉水车次（辆）', { min: 0, integer: true })
      if (truckCount == null) return
      const volumeM3 = parseRequiredNum(form.volumeM3, '预计送水方量（m³）', { min: 0 })
      if (volumeM3 == null) return
      ok = await run(() => biz.post(`${BASE}/tankers`, {
        plantId: p,
        sourceId: sid,
        orderNo: form.orderNo.trim(),
        targetTown: form.targetTown.trim(),
        truckCount,
        volumeM3,
      }), '应急拉水车队派遣申请已提交')
    } else if (modal === 'lift') {
      const sid = Number(form.sourceId)
      if (!sid) {
        toast.err('请选择申请解警的水源')
        return
      }
      const observedLevelM = parseRequiredNum(form.observedLevelM, '实测复核水位（m）', { min: 0 })
      if (observedLevelM == null) return
      ok = await run(() => biz.post(`${BASE}/lifts`, {
        plantId: p,
        sourceId: sid,
        liftNo: form.liftNo.trim(),
        observedLevelM,
        replenishNote: form.replenishNote.trim(),
      }), '旱情解除复核申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleApproveTanker = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/tankers/${row.id}/approve`, {}),
      '应急拉水车队异人双签派遣成功',
    )
    if (ok) reloadAll()
  }

  const handleApproveLift = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/lifts/${row.id}/approve`, {}),
      '安全水位复核通过，异人双签已解除旱警',
    )
    if (ok) reloadAll()
  }

  const stats = {
    totalSources: sources.length,
    redSources: sources.filter(s => s.droughtGrade === '红色特旱锁工业').length,
    yellowSources: sources.filter(s => s.droughtGrade === '黄色抗旱').length,
    totalAllocWanM3: allocs.reduce((acc, a) => acc + (Number(a.requestWanM3) || 0), 0),
    pendingTankers: tankers.filter(t => t.status === '待双签派遣').length,
    pendingLifts: lifts.filter(l => l.status === '待双签解警').length,
  }

  const sourceCols = [
    { k: 'sourceCode', t: '水源编码' },
    { k: 'sourceName', t: '水源水库名称' },
    { k: 'deadLevelM', t: '死水位（m）', num: true, r: r => fmtN(r.deadLevelM, 2) },
    { k: 'currentLevelM', t: '当前水位（m）', num: true, r: r => fmtN(r.currentLevelM, 2) },
    {
      k: 'marginM',
      t: '距死水位余量（m）',
      num: true,
      r: r => {
        const diff = (Number(r.currentLevelM) || 0) - (Number(r.deadLevelM) || 0)
        return <span style={{ color: diff <= 1 ? '#ef4444' : diff <= 3 ? '#d97706' : '#10b981', fontWeight: 600 }}>{fmtN(diff, 2)}</span>
      },
    },
    { k: 'availableWanM3', t: '可用抗旱库容（万m³）', num: true, r: r => fmtN(r.availableWanM3, 4) },
    { k: 'droughtGrade', t: '旱情分级', r: r => <Tag c={GRADE_TONE[r.droughtGrade] || 'gray'}>{r.droughtGrade || '未知'}</Tag> },
  ]

  const allocCols = [
    { k: 'allocNo', t: '核销单号' },
    { k: 'sourceId', t: '供水水源', r: r => sourceLabel(r.sourceId) },
    { k: 'useCategory', t: '用水类别', r: r => <Tag c={USE_TONE[r.useCategory] || 'gray'}>{r.useCategory}</Tag> },
    { k: 'requestWanM3', t: '核销水量（万m³）', num: true, r: r => fmtN(r.requestWanM3, 4) },
    { k: 'allocatedAt', t: '核销放水时间', r: r => fmtT(r.allocatedAt) },
    { k: 'operator', t: '经办人' },
    { k: 'status', t: '核销状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{r.status}</Tag> },
  ]

  const tankerCols = [
    { k: 'orderNo', t: '派遣单号' },
    { k: 'sourceId', t: '取水水源', r: r => sourceLabel(r.sourceId) },
    { k: 'targetTown', t: '受旱保供乡镇' },
    { k: 'truckCount', t: '拉水车次（辆）', num: true, r: r => fmtN(r.truckCount, 0) },
    { k: 'volumeM3', t: '送水方量（m³）', num: true, r: r => fmtN(r.volumeM3, 2) },
    { k: 'proposer', t: '申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '派遣状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{r.status}</Tag> },
    {
      k: 'op',
      t: '双签派遣',
      r: r => r.status === '待双签派遣'
        ? <Btn sm kind="ok" loading={busy} onClick={() => handleApproveTanker(r)}>双签派遣</Btn>
        : fmtT(r.approvedAt),
    },
  ]

  const liftCols = [
    { k: 'liftNo', t: '解警单号' },
    { k: 'sourceId', t: '关联水源', r: r => sourceLabel(r.sourceId) },
    { k: 'observedLevelM', t: '复核水位（m）', num: true, r: r => fmtN(r.observedLevelM, 2) },
    { k: 'replenishNote', t: '补水与水位复核说明' },
    { k: 'observedAt', t: '复核观测时间', r: r => fmtT(r.observedAt) },
    { k: 'applicant', t: '申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '解警状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{r.status}</Tag> },
    {
      k: 'op',
      t: '双签解警',
      r: r => r.status === '待双签解警'
        ? <Btn sm kind="ok" loading={busy} onClick={() => handleApproveLift(r)}>双签解警</Btn>
        : fmtT(r.approvedAt),
    },
  ]

  const activeState = { sources: sourcesSt, allocs: allocsSt, tankers: tankersSt, lifts: liftsSt }[tab]
  const activeRows = { sources, allocs, tankers, lifts }[tab]
  const activeCols = { sources: sourceCols, allocs: allocCols, tankers: tankerCols, lifts: liftCols }[tab]
  const modalMeta = {
    source: { title: '登记流域抗旱水源水库', action: '新增水源' },
    alloc: { title: '分档供水配额核销放水', action: '核销配额放水' },
    tanker: { title: '提交应急拉水车队派遣单', action: '申请应急拉水' },
    lift: { title: '提交旱情解除水位复核申请', action: '提交解警复核' },
  }
  const tabCreateKind = { sources: 'source', allocs: 'alloc', tankers: 'tanker', lifts: 'lift' }[tab]

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">流域抗旱死水位硬锁与分档配额应急调度</h2>
          <p className="biz-muted">抗旱水源死水位分级硬锁、先生活后工业分档供水配额原子扣减、应急拉水车队异人双签派遣与安全水位解警复核</p>
        </div>
        <Btn kind="pri" onClick={() => openModal(tabCreateKind)}>+ {modalMeta[tabCreateKind].action}</Btn>
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="纳管抗旱水源" v={stats.totalSources} unit="座" tone="blue" />
        <Stat k="红色特旱锁工业" v={stats.redSources} unit="座" color={stats.redSources > 0 ? '#ef4444' : undefined} tone="red" />
        <Stat k="黄色抗旱预警" v={stats.yellowSources} unit="座" color={stats.yellowSources > 0 ? '#d97706' : undefined} tone="orange" />
        <Stat k="累计核销放水" v={fmtN(stats.totalAllocWanM3, 2)} unit="万m³" sub={`共 ${allocs.length} 笔核销`} tone="green" />
        <Stat k="待双签派遣 / 解警" v={`${stats.pendingTankers} / ${stats.pendingLifts}`} unit="单" tone="purple" />
      </div>

      <Card title="流域抗旱调度与应急保供台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          items={[
            { k: 'sources', n: '抗旱水源台账', c: sources.length },
            { k: 'allocs', n: '分档配额放水', c: allocs.length },
            { k: 'tankers', n: '应急拉水双签', c: stats.pendingTankers },
            { k: 'lifts', n: '旱警复核解除', c: stats.pendingLifts },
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
              onChange={v => setForm(prev => ({ ...prev, plantId: v, sourceId: '' }))}
            />
          </Field>

          {modal === 'source' && (
            <>
              <Field label="水源编码" req>
                <Input placeholder="例如 HD-SRC-001" value={form.sourceCode} onChange={v => setField('sourceCode', v)} />
              </Field>
              <Field label="水源水库名称" req>
                <Input placeholder="例如 青龙湖饮用水源水库" value={form.sourceName} onChange={v => setField('sourceName', v)} />
              </Field>
              <Field label="死水位红线（m）" req hint="水位 <= 死水位+1.0m 自动定级「红色特旱锁工业」；<= 死水位+3.0m 定级「黄色抗旱」">
                <Input type="number" min="0.01" step="0.01" value={form.deadLevelM} onChange={v => setField('deadLevelM', v)} />
              </Field>
              <Field label="当前实时水位（m）" req>
                <Input type="number" min="0" step="0.01" value={form.currentLevelM} onChange={v => setField('currentLevelM', v)} />
              </Field>
              <Field label="可用抗旱库容（万m³）" req>
                <Input type="number" min="0" step="0.01" value={form.availableWanM3} onChange={v => setField('availableWanM3', v)} />
              </Field>
            </>
          )}

          {modal !== 'source' && (
            <Field label="关联抗旱水源" req>
              <Select value={form.sourceId} onChange={v => setField('sourceId', v)} options={sourceOptions} />
            </Field>
          )}

          {modal === 'alloc' && (
            <>
              <Field label="核销放水单号" req>
                <Input placeholder="例如 HD-ALC-2026-001" value={form.allocNo} onChange={v => setField('allocNo', v)} />
              </Field>
              <Field
                label="分档用水类别"
                req
                hint={selectedSource && (selectedSource.droughtGrade === '红色特旱锁工业' || Number(selectedSource.currentLevelM) <= Number(selectedSource.deadLevelM))
                  ? '该水源已触发红色特旱锁工业/死水位红线，仅放行「城乡生活保供」，工业与农业用水将被服务端硬阻断'
                  : '遵循“先生活、后农业、再工业”国家抗旱供水原则'}
              >
                <Select value={form.useCategory} onChange={v => setField('useCategory', v)} options={USE_OPTIONS} />
              </Field>
              <Field
                label="申请核销水量（万m³）"
                req
                hint={selectedSource ? `当前可用抗旱库容 ${fmtN(selectedSource.availableWanM3, 4)} 万m³，服务端原子扣减防超扣` : '服务端原子扣减防并发超扣'}
              >
                <Input type="number" min="0.0001" step="0.1" value={form.requestWanM3} onChange={v => setField('requestWanM3', v)} />
              </Field>
            </>
          )}

          {modal === 'tanker' && (
            <>
              <Field label="应急派遣单号" req>
                <Input placeholder="例如 HD-TNK-2026-001" value={form.orderNo} onChange={v => setField('orderNo', v)} />
              </Field>
              <Field label="受旱保供乡镇" req>
                <Input placeholder="例如 青云乡高山自然村集中供水点" value={form.targetTown} onChange={v => setField('targetTown', v)} />
              </Field>
              <Field label="拉水车次（辆）" req>
                <Input type="number" min="1" step="1" value={form.truckCount} onChange={v => setField('truckCount', v)} />
              </Field>
              <Field label="预计送水方量（m³）" req hint="提交后需经不同身份审批人异人双签方可完成派遣闭环">
                <Input type="number" min="0.1" step="0.1" value={form.volumeM3} onChange={v => setField('volumeM3', v)} />
              </Field>
            </>
          )}

          {modal === 'lift' && (
            <>
              <Field label="旱警解除单号" req>
                <Input placeholder="例如 HD-LFT-2026-001" value={form.liftNo} onChange={v => setField('liftNo', v)} />
              </Field>
              <Field
                label="实测复核水位（m）"
                req
                hint={selectedSource
                  ? `须严格高于死水位 + 3.0m 安全线（> ${fmtN(Number(selectedSource.deadLevelM || 0) + 3, 2)} m），且无未闭环待派遣拉水单`
                  : '仅非常态水源可提交，解警双签时须高于死水位 + 3.0m 且无待派遣拉水单'}
              >
                <Input type="number" min="0.01" step="0.01" value={form.observedLevelM} onChange={v => setField('observedLevelM', v)} />
              </Field>
              <Field label="补水来源与水位复核说明" req>
                <Area rows={4} placeholder="填写跨流域补水、降雨入库及现场水位标尺复核情况" value={form.replenishNote} onChange={v => setField('replenishNote', v)} />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
