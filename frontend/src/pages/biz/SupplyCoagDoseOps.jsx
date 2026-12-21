import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth, toast,
} from './kit'

const BASE = '/t83-supply-chem'

const CHEM_TYPE_OPTIONS = [
  { v: '聚合氯化铝PAC', n: '聚合氯化铝PAC（混凝剂）' },
  { v: '聚丙烯酰胺PAM', n: '聚丙烯酰胺PAM（助凝剂）' },
  { v: '次氯酸钠', n: '次氯酸钠（消毒剂）' },
]

const STATUS_LABEL = {
  正常投加: '正常投加',
  超红线锁线: '超红线锁线',
  正常: '正常',
  应急提量运行: '应急提量运行',
  待审批: '待审批',
  已生效: '已生效',
  已驳回: '已驳回',
  已关闭: '已关闭',
  待定稿: '待定稿',
  已定稿: '已定稿',
}

const STATUS_TONE = {
  正常投加: 'green',
  超红线锁线: 'red',
  正常: 'green',
  应急提量运行: 'orange',
  待审批: 'orange',
  已生效: 'blue',
  已驳回: 'gray',
  已关闭: 'gray',
  待定稿: 'orange',
  已定稿: 'purple',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'
const statusTag = v => <Tag dot c={STATUS_TONE[v] || 'gray'}>{showStatus(v)}</Tag>

const pad2 = n => String(n).padStart(2, '0')
const toLocalDateTimeInput = d => `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`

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

const isSupplyPlant = p => {
  const bt = String(p?.bizType || '').trim().toLowerCase()
  return bt === 'supply' || bt === 'water_supply'
}

export default function SupplyCoagDoseOps() {
  const plants = usePlants()
  const selectablePlants = useMemo(() => {
    const matched = plants.filter(isSupplyPlant)
    return matched.length ? matched : plants
  }, [plants])

  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [tab, setTab] = useState('lines')
  const [modal, setModal] = useState('')
  const [rejectRow, setRejectRow] = useState(null)
  const [rejectNote, setRejectNote] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState(() => ({
    plantId: '',
    lineCode: '',
    lineName: '',
    chemType: '聚合氯化铝PAC',
    stdDoseMgL: '22',
    maxDoseMgL: '35',
    lineId: '',
    logNo: '',
    inflowM3: '25000',
    actualKg: '550',
    dosedAt: toLocalDateTimeInput(new Date()),
    boostNo: '',
    turbidityNtu: '180',
    requestedDoseMgL: '45',
    reason: '',
    validUntil: toLocalDateTimeInput(new Date(Date.now() + 8 * 3600 * 1000)),
    periodMonth: thisMonth(),
  }))

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const linesSt = useLoad(() => biz.get(`${BASE}/lines`, { plantId }), [plantId])
  const logsSt = useLoad(() => biz.get(`${BASE}/logs`, { plantId, periodMonth }), [plantId, periodMonth])
  const boostsSt = useLoad(() => biz.get(`${BASE}/boosts`, { plantId }), [plantId])
  const locksSt = useLoad(() => biz.get(`${BASE}/month-locks`, { plantId, periodMonth }), [plantId, periodMonth])

  const lines = linesSt.data?.list || []
  const logs = logsSt.data?.list || []
  const boosts = boostsSt.data?.list || []
  const monthLocks = locksSt.data?.list || []
  const loadError = [linesSt, logsSt, boostsSt, locksSt].find(s => s.error)?.error

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(Number(p.id), p.shortName || p.name || `水厂#${p.id}`))
    return m
  }, [plants])

  const lineMap = useMemo(() => {
    const m = new Map()
    lines.forEach(l => m.set(Number(l.id), l))
    return m
  }, [lines])

  const stats = useMemo(() => {
    const lockedLines = lines.filter(l => l.status === '超红线锁线').length
    const activeBoosts = boosts.filter(b => b.status === '已生效').length
    const pendingBoosts = boosts.filter(b => b.status === '待审批').length
    const finalizedMonths = monthLocks.filter(m => m.status === '已定稿').length
    return { lockedLines, activeBoosts, pendingBoosts, finalizedMonths }
  }, [lines, boosts, monthLocks])

  const reloadAll = () => {
    linesSt.reload()
    logsSt.reload()
    boostsSt.reload()
    locksSt.reload()
  }

  const linesForFormPlant = useMemo(() => {
    const pid = Number(form.plantId)
    return lines.filter(l => !pid || Number(l.plantId) === pid)
  }, [lines, form.plantId])

  const lineSelectOptions = useMemo(() => linesForFormPlant.map(l => ({
    v: String(l.id),
    n: `${l.lineCode} · ${l.lineName}（${l.chemType} · 红线 ${fmtN(l.maxDoseMgL, 2)} mg/L）`,
  })), [linesForFormPlant])

  const selectedLine = useMemo(
    () => lineMap.get(Number(form.lineId)) || null,
    [lineMap, form.lineId],
  )

  const dosePreview = useMemo(() => {
    const inflowStr = String(form.inflowM3 ?? '').trim()
    const kgStr = String(form.actualKg ?? '').trim()
    if (!inflowStr || !kgStr) return null
    const inflow = Number(inflowStr)
    const kg = Number(kgStr)
    if (!Number.isFinite(inflow) || inflow <= 0 || !Number.isFinite(kg) || kg <= 0) return null
    const dose = (kg * 1000) / inflow
    const std = Number(selectedLine?.stdDoseMgL || 0)
    const max = Number(selectedLine?.maxDoseMgL || 0)
    const dev = std > 0 ? ((dose - std) / std) * 100 : null
    const overRed = max > 0 && dose > max
    return { dose, dev, overRed, max }
  }, [form.inflowM3, form.actualKg, selectedLine])

  const openModal = (kind, presetLine = null) => {
    const defaultPlant = String(presetLine?.plantId || plantId || selectablePlants[0]?.id || '')
    const candidateLines = lines.filter(l => !defaultPlant || Number(l.plantId) === Number(defaultPlant))
    const chosenLine = presetLine || candidateLines[0] || null
    const nowSeq = String(Date.now()).slice(-6)
    const maxDose = Number(chosenLine?.maxDoseMgL || 35)
    setForm({
      plantId: defaultPlant,
      lineCode: `SC-LN-${nowSeq}`,
      lineName: '',
      chemType: '聚合氯化铝PAC',
      stdDoseMgL: '22',
      maxDoseMgL: '35',
      lineId: chosenLine ? String(chosenLine.id) : '',
      logNo: `SC-LOG-${nowSeq}`,
      inflowM3: '25000',
      actualKg: chosenLine ? String(Math.round(Number(chosenLine.stdDoseMgL || 20) * 25 * 100) / 100) : '550',
      dosedAt: toLocalDateTimeInput(new Date()),
      boostNo: `SC-BST-${nowSeq}`,
      turbidityNtu: '180',
      requestedDoseMgL: String(Math.round(maxDose * 1.3 * 1000) / 1000),
      reason: '',
      validUntil: toLocalDateTimeInput(new Date(Date.now() + 8 * 3600 * 1000)),
      periodMonth: periodMonth || thisMonth(),
    })
    setModal(kind)
  }

  const handlePlantChangeInModal = nextPid => {
    const nextLines = lines.filter(l => Number(l.plantId) === Number(nextPid))
    setForm(prev => ({
      ...prev,
      plantId: nextPid,
      lineId: nextLines[0] ? String(nextLines[0].id) : '',
    }))
  }

  const submitLine = async () => {
    const pid = Number(form.plantId)
    if (!pid) return toast.err('请选择归属水厂')
    if (!String(form.lineCode || '').trim()) return toast.err('请填写投加线编码')
    if (!String(form.lineName || '').trim()) return toast.err('请填写投加线名称')
    const stdDose = parseRequiredNum(form.stdDoseMgL, '基准投加率(mg/L)')
    if (stdDose == null) return
    const maxDose = parseRequiredNum(form.maxDoseMgL, '常规红线上限(mg/L)')
    if (maxDose == null) return
    if (stdDose <= 0 || maxDose <= stdDose) {
      return toast.err('基准投加率须大于 0 且常规红线上限须大于基准投加率')
    }
    const ok = await run(() => biz.post(`${BASE}/lines`, {
      plantId: pid,
      lineCode: String(form.lineCode).trim(),
      lineName: String(form.lineName).trim(),
      chemType: form.chemType,
      stdDoseMgL: stdDose,
      maxDoseMgL: maxDose,
    }), '药剂投加线台账已新建')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitLog = async () => {
    const pid = Number(form.plantId)
    const lid = Number(form.lineId)
    if (!pid) return toast.err('请选择归属水厂')
    if (!lid) return toast.err('请选择药剂投加线')
    if (!String(form.logNo || '').trim()) return toast.err('请填写投加单号')
    const inflow = parseRequiredNum(form.inflowM3, '进水处理量(m³)')
    if (inflow == null) return
    const kg = parseRequiredNum(form.actualKg, '实际投加重量(kg)')
    if (kg == null) return
    if (inflow <= 0 || kg <= 0) return toast.err('进水处理量与实际投加重量必须大于 0')
    let dosedAtIso
    if (String(form.dosedAt || '').trim()) {
      const dt = new Date(form.dosedAt)
      if (Number.isNaN(dt.getTime())) return toast.err('投加时间格式无效')
      dosedAtIso = dt.toISOString()
    }
    const ok = await run(() => biz.post(`${BASE}/logs`, {
      plantId: pid,
      lineId: lid,
      logNo: String(form.logNo).trim(),
      inflowM3: inflow,
      actualKg: kg,
      ...(dosedAtIso ? { dosedAt: dosedAtIso } : {}),
    }), '投加运行记录已登记')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitBoost = async () => {
    const pid = Number(form.plantId)
    const lid = Number(form.lineId)
    if (!pid) return toast.err('请选择归属水厂')
    if (!lid) return toast.err('请选择药剂投加线')
    if (!String(form.boostNo || '').trim()) return toast.err('请填写应急提量单号')
    if (!String(form.reason || '').trim()) return toast.err('请填写高浊应急提量事由')
    const turbidity = parseRequiredNum(form.turbidityNtu, '原水浊度(NTU)')
    if (turbidity == null) return
    const reqDose = parseRequiredNum(form.requestedDoseMgL, '申请应急投加率(mg/L)')
    if (reqDose == null) return
    if (turbidity <= 0 || reqDose <= 0) return toast.err('原水浊度与申请应急投加率必须大于 0')
    if (!String(form.validUntil || '').trim()) return toast.err('请选择应急提量有效期截止时间')
    const vuDate = new Date(form.validUntil)
    if (Number.isNaN(vuDate.getTime())) return toast.err('有效期截止时间格式无效')
    const ok = await run(() => biz.post(`${BASE}/boosts`, {
      plantId: pid,
      lineId: lid,
      boostNo: String(form.boostNo).trim(),
      turbidityNtu: turbidity,
      requestedDoseMgL: reqDose,
      reason: String(form.reason).trim(),
      validUntil: vuDate.toISOString(),
    }), '高浊应急提量申请已提交，等待异人双签审批')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitMonthLock = async () => {
    const pid = Number(form.plantId)
    if (!pid) return toast.err('请选择归属水厂')
    const pm = String(form.periodMonth || '').trim()
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(pm)) return toast.err('请填写有效考核月份（YYYY-MM）')
    const ok = await run(() => biz.post(`${BASE}/month-locks`, {
      plantId: pid,
      periodMonth: pm,
    }), '月度药耗考核草稿已生成/刷新')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleUnlockLine = async row => {
    if (!window.confirm(`确定对投加线「${row.lineCode} · ${row.lineName}」执行异人解锁吗？需具备锁后合格正常投加或已生效高浊应急提量单。`)) {
      return
    }
    const ok = await run(() => biz.put(`${BASE}/lines/${row.id}/unlock`, {}), '投加线已完成异人双签解锁')
    if (ok) reloadAll()
  }

  const handleApproveBoost = async row => {
    if (!window.confirm(`确定三方异人双签批准「${row.boostNo}」应急提量至 ${fmtN(row.requestedDoseMgL, 3)} mg/L 生效吗？`)) {
      return
    }
    const ok = await run(
      () => biz.put(`${BASE}/boosts/${row.id}/approve`, { reviewNote: '经工艺复核同意高浊应急提量生效' }),
      '高浊应急提量单已双签生效',
    )
    if (ok) reloadAll()
  }

  const submitRejectBoost = async () => {
    if (!rejectRow) return
    if (!rejectNote.trim()) return toast.err('请填写驳回原因说明')
    const ok = await run(
      () => biz.put(`${BASE}/boosts/${rejectRow.id}/reject`, { reviewNote: rejectNote.trim() }),
      '高浊应急提量申请已驳回',
    )
    if (ok) {
      setRejectRow(null)
      setRejectNote('')
      reloadAll()
    }
  }

  const handleCloseBoost = async row => {
    if (!window.confirm(`确定关闭高浊应急提量单「${row.boostNo}」并恢复按常规红线上限管控吗？`)) {
      return
    }
    const ok = await run(() => biz.put(`${BASE}/boosts/${row.id}/close`, {}), '高浊应急提量单已关闭')
    if (ok) reloadAll()
  }

  const handleLockMonth = async row => {
    const pName = plantNameMap.get(Number(row.plantId)) || `水厂#${row.plantId}`
    if (!window.confirm(`确定对「${pName} · ${row.periodMonth}」月度药耗考核执行异人定稿锁定吗？锁定后该月禁止新增或改动投加记录。`)) {
      return
    }
    const ok = await run(() => biz.put(`${BASE}/month-locks/${row.id}/lock`, {}), '月度药耗考核已异人定稿锁定')
    if (ok) reloadAll()
  }

  const lineCols = [
    { k: 'lineCode', t: '投加线编码' },
    { k: 'plantId', t: '归属水厂', r: r => plantNameMap.get(Number(r.plantId)) || `水厂#${r.plantId}` },
    { k: 'lineName', t: '投加线名称' },
    { k: 'chemType', t: '药剂类型' },
    { k: 'stdDoseMgL', t: '基准投加率(mg/L)', num: true, r: r => fmtN(r.stdDoseMgL, 3) },
    { k: 'maxDoseMgL', t: '常规红线(mg/L)', num: true, r: r => fmtN(r.maxDoseMgL, 3) },
    { k: 'cap150', t: '150%应急上限(mg/L)', num: true, r: r => fmtN(Number(r.maxDoseMgL || 0) * 1.5, 3) },
    { k: 'lastLocker', t: '最近锁线人', r: r => r.lastLocker || '--' },
    { k: 'lastLockAt', t: '最近锁线时间', r: r => fmtT(r.lastLockAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <Btn sm disabled={busy} onClick={() => openModal('log', r)}>登记投加</Btn>
          <Btn sm disabled={busy} onClick={() => openModal('boost', r)}>应急提量</Btn>
          {r.status === '超红线锁线' && (
            <Btn sm kind="pri" loading={busy} onClick={() => handleUnlockLine(r)}>异人解锁</Btn>
          )}
        </div>
      ),
    },
  ]

  const logCols = [
    { k: 'logNo', t: '投加单号' },
    { k: 'plantId', t: '归属水厂', r: r => plantNameMap.get(Number(r.plantId)) || `水厂#${r.plantId}` },
    {
      k: 'lineId',
      t: '投加线',
      r: r => {
        const ln = lineMap.get(Number(r.lineId))
        return ln ? `${ln.lineCode} (${ln.chemType})` : `投加线#${r.lineId}`
      },
    },
    { k: 'periodMonth', t: '归属月份' },
    { k: 'inflowM3', t: '进水量(m³)', num: true, r: r => fmtN(r.inflowM3, 2) },
    { k: 'actualKg', t: '实际投加(kg)', num: true, r: r => fmtN(r.actualKg, 3) },
    { k: 'actualDoseMgL', t: '实测投加率(mg/L)', num: true, r: r => fmtN(r.actualDoseMgL, 3) },
    { k: 'effectiveLimitMgL', t: '生效上限(mg/L)', num: true, r: r => fmtN(r.effectiveLimitMgL, 3) },
    {
      k: 'deviationPct',
      t: '偏差率(%)',
      num: true,
      r: r => <Tag c={r.overRedline ? 'red' : Number(r.deviationPct) > 0 ? 'orange' : 'green'}>{`${Number(r.deviationPct) > 0 ? '+' : ''}${fmtN(r.deviationPct, 2)}%`}</Tag>,
    },
    { k: 'operator', t: '操作人' },
    { k: 'dosedAt', t: '投加时间', r: r => fmtT(r.dosedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
  ]

  const boostCols = [
    { k: 'boostNo', t: '提量单号' },
    { k: 'plantId', t: '归属水厂', r: r => plantNameMap.get(Number(r.plantId)) || `水厂#${r.plantId}` },
    {
      k: 'lineId',
      t: '投加线',
      r: r => {
        const ln = lineMap.get(Number(r.lineId))
        return ln ? `${ln.lineCode} · ${ln.chemType}` : `投加线#${r.lineId}`
      },
    },
    { k: 'turbidityNtu', t: '原水浊度(NTU)', num: true, r: r => fmtN(r.turbidityNtu, 2) },
    { k: 'maxDoseMgL', t: '常规红线(mg/L)', num: true, r: r => fmtN(r.maxDoseMgL, 3) },
    {
      k: 'requestedDoseMgL',
      t: '申请剂量(mg/L)',
      num: true,
      r: r => {
        const ratio = Number(r.maxDoseMgL) > 0 ? (Number(r.requestedDoseMgL) / Number(r.maxDoseMgL)) * 100 : 0
        return `${fmtN(r.requestedDoseMgL, 3)} (${fmtN(ratio, 1)}%)`
      },
    },
    { k: 'validUntil', t: '有效期截止', r: r => fmtT(r.validUntil) },
    { k: 'creator', t: '申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status === '待审批' && (
            <>
              <Btn sm kind="pri" loading={busy} onClick={() => handleApproveBoost(r)}>双签生效</Btn>
              <Btn sm kind="danger" disabled={busy} onClick={() => { setRejectRow(r); setRejectNote('') }}>驳回</Btn>
            </>
          )}
          {r.status === '已生效' && (
            <Btn sm kind="soft" loading={busy} onClick={() => handleCloseBoost(r)}>关闭提量</Btn>
          )}
          {r.status !== '待审批' && r.status !== '已生效' && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const monthLockCols = [
    { k: 'plantId', t: '归属水厂', r: r => plantNameMap.get(Number(r.plantId)) || `水厂#${r.plantId}` },
    { k: 'periodMonth', t: '考核月份' },
    { k: 'totalKg', t: '月累计药耗(kg)', num: true, r: r => fmtN(r.totalKg, 3) },
    { k: 'avgDeviationPct', t: '平均偏差率(%)', num: true, r: r => `${fmtN(r.avgDeviationPct, 2)}%` },
    {
      k: 'openLockCount',
      t: '未闭环锁线',
      num: true,
      r: r => <Tag c={Number(r.openLockCount) > 0 ? 'red' : 'green'}>{Number(r.openLockCount) || 0}</Tag>,
    },
    {
      k: 'pendingBoostCount',
      t: '待审批提量单',
      num: true,
      r: r => <Tag c={Number(r.pendingBoostCount) > 0 ? 'orange' : 'green'}>{Number(r.pendingBoostCount) || 0}</Tag>,
    },
    { k: 'creator', t: '月报发起人' },
    { k: 'approver', t: '双签定稿人', r: r => r.approver || '--' },
    { k: 'lockedAt', t: '定稿时间', r: r => fmtT(r.lockedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待定稿'
        ? <Btn sm kind="pri" loading={busy} onClick={() => handleLockMonth(r)}>异人定稿锁定</Btn>
        : <span className="biz-muted">已定稿</span>),
    },
  ]

  return (
    <div className="biz-page">
      <div className="biz-grid-4">
        <Stat k="超红线锁线投加线" v={stats.lockedLines} unit="条" tone="red" icon="alert" />
        <Stat k="生效高浊应急提量" v={stats.activeBoosts} unit="单" tone="blue" icon="checkCircle" />
        <Stat k="待审批应急提量" v={stats.pendingBoosts} unit="单" tone="orange" icon="clock" />
        <Stat k="已定稿药耗月报" v={stats.finalizedMonths} unit="份" tone="purple" icon="lock" />
      </div>

      <Card
        title="水厂混凝剂/消毒剂投加红线锁线与高浊双签"
        sub="超常规红线自动锁线 · 高浊应急提量（上限150%）三方异人双签 · 月度药耗考核定稿锁"
        ext={(
          <>
            <Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新</Btn>
            <Btn sm kind="pri" onClick={() => openModal('line')}>+ 新建投加线</Btn>
            <Btn sm kind="ok" onClick={() => openModal('log')}>+ 登记投加记录</Btn>
            <Btn sm onClick={() => openModal('boost')}>+ 高浊应急提量</Btn>
            <Btn sm onClick={() => openModal('monthLock')}>生成/刷新月报</Btn>
          </>
        )}
      >
        {loadError && <div className="biz-alert biz-err">加载失败：{loadError}</div>}

        <FilterBar>
          <PlantSelect plants={selectablePlants} value={plantId} onChange={setPlantId} />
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
            { k: 'lines', n: '投加线台账与锁线', c: stats.lockedLines || lines.length },
            { k: 'logs', n: '投加运行记录', c: logs.length },
            { k: 'boosts', n: '高浊应急提量双签', c: stats.pendingBoosts || boosts.length },
            { k: 'monthLocks', n: '月度药耗定稿锁', c: monthLocks.length },
          ]}
        />

        {tab === 'lines' && <Table columns={lineCols} rows={lines} loading={linesSt.loading} empty="暂无水厂药剂投加线台账" />}
        {tab === 'logs' && <Table columns={logCols} rows={logs} loading={logsSt.loading} empty="暂无投加运行记录" />}
        {tab === 'boosts' && <Table columns={boostCols} rows={boosts} loading={boostsSt.loading} empty="暂无高浊应急提量申请单" />}
        {tab === 'monthLocks' && <Table columns={monthLockCols} rows={monthLocks} loading={locksSt.loading} empty="暂无月度药耗考核记录" />}
      </Card>

      {modal === 'line' && (
        <Modal
          title="新建供水厂药剂投加线台账"
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitLine}>保存投加线</Btn>
            </>
          )}
        >
          <div className="biz-form">
            <Field label="归属水厂" req>
              <PlantSelect plants={selectablePlants} all="请选择归属水厂" value={form.plantId} onChange={v => setField('plantId', v)} />
            </Field>
            <Field label="投加线编码" req>
              <Input value={form.lineCode} onChange={v => setField('lineCode', v)} placeholder="如 SC-LN-001" />
            </Field>
            <Field label="投加线名称" req>
              <Input value={form.lineName} onChange={v => setField('lineName', v)} placeholder="如 一车间PAC主投加线" />
            </Field>
            <Field label="药剂类型" req>
              <Select value={form.chemType} onChange={v => setField('chemType', v)} options={CHEM_TYPE_OPTIONS} />
            </Field>
            <Field label="基准投加率(mg/L)" req>
              <Input type="number" step="0.01" value={form.stdDoseMgL} onChange={v => setField('stdDoseMgL', v)} />
            </Field>
            <Field label="常规红线上限(mg/L)" req hint="超常规红线且无生效高浊应急提量单将自动锁线">
              <Input type="number" step="0.01" value={form.maxDoseMgL} onChange={v => setField('maxDoseMgL', v)} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'log' && (
        <Modal
          title="登记药剂投加运行记录"
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitLog}>提交投加记录</Btn>
            </>
          )}
        >
          <div className="biz-form">
            <Field label="归属水厂" req>
              <PlantSelect plants={selectablePlants} all="请选择归属水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
            </Field>
            <Field label="投加单号" req>
              <Input value={form.logNo} onChange={v => setField('logNo', v)} placeholder="如 SC-LOG-202612-01" />
            </Field>
            <Field label="药剂投加线" req full>
              <Select value={form.lineId} onChange={v => setField('lineId', v)} all="请选择药剂投加线" options={lineSelectOptions} />
            </Field>
            <Field label="进水处理量(m³)" req>
              <Input type="number" step="1" value={form.inflowM3} onChange={v => setField('inflowM3', v)} />
            </Field>
            <Field label="实际投加重量(kg)" req>
              <Input type="number" step="0.01" value={form.actualKg} onChange={v => setField('actualKg', v)} />
            </Field>
            <Field label="投加时间" req full hint="不得晚于当前时间，已定稿锁定月份禁止新增投加">
              <Input type="datetime-local" value={form.dosedAt} onChange={v => setField('dosedAt', v)} />
            </Field>
            {dosePreview && (
              <Field label="投加率实时核算预览" full>
                <div className="biz-muted" style={{ fontSize: 13 }}>
                  预计实测投加率 <b>{fmtN(dosePreview.dose, 3)} mg/L</b>
                  {dosePreview.dev != null && `（相对基准偏差 ${dosePreview.dev > 0 ? '+' : ''}${fmtN(dosePreview.dev, 2)}%）`}
                  {dosePreview.overRed && ` · 已超过常规红线 ${fmtN(dosePreview.max, 3)} mg/L（无生效高浊应急提量单将触发自动锁线）`}
                </div>
              </Field>
            )}
          </div>
        </Modal>
      )}

      {modal === 'boost' && (
        <Modal
          title="发起高浊度应急提量申请（上限 150%）"
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBoost}>提交提量申请</Btn>
            </>
          )}
        >
          <div className="biz-form">
            <Field label="归属水厂" req>
              <PlantSelect plants={selectablePlants} all="请选择归属水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
            </Field>
            <Field label="提量单号" req>
              <Input value={form.boostNo} onChange={v => setField('boostNo', v)} placeholder="如 SC-BST-202612-01" />
            </Field>
            <Field label="药剂投加线" req full>
              <Select value={form.lineId} onChange={v => setField('lineId', v)} all="请选择药剂投加线" options={lineSelectOptions} />
            </Field>
            <Field label="原水浊度(NTU)" req>
              <Input type="number" step="0.1" value={form.turbidityNtu} onChange={v => setField('turbidityNtu', v)} />
            </Field>
            <Field
              label="申请应急投加率(mg/L)"
              req
              hint={selectedLine
                ? `须大于常规红线 ${fmtN(selectedLine.maxDoseMgL, 3)} 且不超过 150% 上限 ${fmtN(Number(selectedLine.maxDoseMgL) * 1.5, 3)} mg/L`
                : '须位于常规红线 (100%, 150%] 区间内'}
            >
              <Input type="number" step="0.01" value={form.requestedDoseMgL} onChange={v => setField('requestedDoseMgL', v)} />
            </Field>
            <Field label="有效期截止时间" req full hint="必须晚于当前时间，经三方异人双签审批生效后方可用于容忍高剂量或解锁">
              <Input type="datetime-local" value={form.validUntil} onChange={v => setField('validUntil', v)} />
            </Field>
            <Field label="高浊/突发水质事由说明" req full>
              <Area
                rows={3}
                value={form.reason}
                onChange={v => setField('reason', v)}
                placeholder="请说明降雨径流、原水浊度飙升、烧杯试验结果及监控措施"
              />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'monthLock' && (
        <Modal
          title="生成或刷新月度药耗考核草稿"
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitMonthLock}>生成/刷新草稿</Btn>
            </>
          )}
        >
          <div className="biz-form">
            <Field label="归属水厂" req>
              <PlantSelect plants={selectablePlants} all="请选择归属水厂" value={form.plantId} onChange={v => setField('plantId', v)} />
            </Field>
            <Field label="考核月份(YYYY-MM)" req hint="刷新草稿仅更新统计指标不覆写原发起人；定稿需无未闭环锁线、无待审批提量单并异人双签">
              <Input value={form.periodMonth} onChange={v => setField('periodMonth', v)} placeholder="2026-12" />
            </Field>
          </div>
        </Modal>
      )}

      {rejectRow && (
        <Modal
          title={`驳回高浊应急提量申请 · ${rejectRow.boostNo}`}
          onClose={() => setRejectRow(null)}
          footer={(
            <>
              <Btn onClick={() => setRejectRow(null)}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitRejectBoost}>确认驳回</Btn>
            </>
          )}
        >
          <div className="biz-form">
            <Field label="申请概况" full>
              <div className="biz-muted" style={{ fontSize: 13 }}>
                原水浊度 <b>{fmtN(rejectRow.turbidityNtu, 2)} NTU</b>，申请投加率 <b>{fmtN(rejectRow.requestedDoseMgL, 3)} mg/L</b>，
                申请人：{rejectRow.creator || '--'}
              </div>
            </Field>
            <Field label="驳回原因说明" req full hint="驳回审批人必须与申请人为不同人员">
              <Area
                rows={4}
                value={rejectNote}
                onChange={setRejectNote}
                placeholder="请填写驳回高浊应急提量申请的具体原因"
              />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
