import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth, toast,
} from './kit'

const BASE = '/t79-hydro-power'

const STATUS_LABEL = {
  正常发电: '正常发电',
  生态红线锁机: '生态红线锁机',
  检修停运: '检修停运',
  待核销: '待核销',
  已核销: '已核销',
  待双签: '待双签',
  已复机: '已复机',
}

const STATUS_TONE = {
  正常发电: 'green',
  生态红线锁机: 'red',
  检修停运: 'orange',
  待核销: 'orange',
  已核销: 'green',
  待双签: 'purple',
  已复机: 'green',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

export default function HydroEcoPowerOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('units')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    unitCode: '',
    unitName: '',
    ratedKw: '1000',
    minEcoFlowM3s: '1.5',
    unitId: '',
    checkNo: '',
    actualFlowM3s: '1.8',
    periodMonth: thisMonth(),
    billNo: '',
    genKwh: '200000',
    tariffYuan: '0.32',
    resumeNo: '',
    rectifyNote: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const unitsSt = useLoad(() => biz.get(`${BASE}/units`, { plantId }), [plantId])
  const checksSt = useLoad(() => biz.get(`${BASE}/eco-checks`, { plantId }), [plantId])
  const gensSt = useLoad(() => biz.get(`${BASE}/generations`, { plantId }), [plantId])
  const resumesSt = useLoad(() => biz.get(`${BASE}/resumes`, { plantId }), [plantId])

  const units = unitsSt.data?.list || []
  const checks = checksSt.data?.list || []
  const generations = gensSt.data?.list || []
  const resumes = resumesSt.data?.list || []

  const unitMap = useMemo(() => {
    const m = new Map()
    units.forEach(u => m.set(Number(u.id), u))
    return m
  }, [units])

  const reloadAll = () => {
    unitsSt.reload()
    checksSt.reload()
    gensSt.reload()
    resumesSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    const scopedUnits = units.filter(u => !defaultPlant || Number(u.plantId) === Number(defaultPlant))
    const preferredUnit = kind === 'resume'
      ? (scopedUnits.find(u => u.status === '生态红线锁机') || scopedUnits[0])
      : kind === 'generation'
        ? (scopedUnits.find(u => u.status === '正常发电') || scopedUnits[0])
        : scopedUnits[0]
    setForm({
      plantId: defaultPlant,
      unitCode: '',
      unitName: '',
      ratedKw: '1000',
      minEcoFlowM3s: '1.5',
      unitId: preferredUnit ? String(preferredUnit.id) : '',
      checkNo: '',
      actualFlowM3s: '1.8',
      periodMonth: thisMonth(),
      billNo: '',
      genKwh: '200000',
      tariffYuan: '0.32',
      resumeNo: '',
      rectifyNote: '',
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      const defPlant = String(plantId || plants[0]?.id || '')
      if (!defPlant) return
      const scoped = units.filter(u => Number(u.plantId) === Number(defPlant))
      const preferred = modal === 'resume'
        ? (scoped.find(u => u.status === '生态红线锁机') || scoped[0])
        : modal === 'generation'
          ? (scoped.find(u => u.status === '正常发电') || scoped[0])
          : scoped[0]
      setForm(prev => ({
        ...prev,
        plantId: defPlant,
        unitId: prev.unitId || (preferred ? String(preferred.id) : ''),
      }))
    }
  }, [modal, form.plantId, plants, plantId, units])

  const unitOptions = useMemo(() => {
    const scoped = units.filter(u => !form.plantId || Number(u.plantId) === Number(form.plantId))
    return [
      { v: '', n: '请选择生态机组' },
      ...scoped.map(u => ({ v: String(u.id), n: `${u.unitName}（${u.unitCode} · ${showStatus(u.status)}）` })),
    ]
  }, [units, form.plantId])

  const unitLabel = id => {
    const u = unitMap.get(Number(id))
    return u ? `${u.unitName}（${u.unitCode}）` : `#${id || '--'}`
  }

  const estSettleYuan = useMemo(() => {
    const kwh = parseReqNum(form.genKwh)
    const tariff = parseReqNum(form.tariffYuan)
    if (!Number.isFinite(kwh) || !Number.isFinite(tariff) || kwh <= 0 || tariff <= 0) return 0
    return Math.round(kwh * tariff * 100) / 100
  }, [form.genKwh, form.tariffYuan])

  const handleSubmit = async () => {
    const p = Number(form.plantId)
    if (!p) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok
    if (modal === 'unit') {
      const ratedKw = parseReqNum(form.ratedKw)
      const minEcoFlowM3s = parseReqNum(form.minEcoFlowM3s)
      if (!Number.isFinite(ratedKw) || ratedKw <= 0) {
        toast.err('请填写大于 0 的额定装机功率')
        return
      }
      if (!Number.isFinite(minEcoFlowM3s) || minEcoFlowM3s <= 0) {
        toast.err('请填写大于 0 的最小生态基流红线')
        return
      }
      ok = await run(() => biz.post(`${BASE}/units`, {
        plantId: p,
        unitCode: form.unitCode.trim(),
        unitName: form.unitName.trim(),
        ratedKw,
        minEcoFlowM3s,
      }), '生态水电机组已登记')
    } else if (modal === 'check') {
      const uid = Number(form.unitId)
      if (!uid) {
        toast.err('请选择检测机组')
        return
      }
      const actualFlowM3s = parseReqNum(form.actualFlowM3s)
      if (!Number.isFinite(actualFlowM3s) || actualFlowM3s < 0) {
        toast.err('请填写有效的实测下泄流量（不能留空或为负）')
        return
      }
      ok = await run(() => biz.post(`${BASE}/eco-checks`, {
        plantId: p,
        unitId: uid,
        checkNo: form.checkNo.trim(),
        actualFlowM3s,
      }), '生态基流检测已登记')
    } else if (modal === 'generation') {
      const uid = Number(form.unitId)
      if (!uid) {
        toast.err('请选择发电结算机组')
        return
      }
      const genKwh = parseReqNum(form.genKwh)
      const tariffYuan = parseReqNum(form.tariffYuan)
      if (!Number.isFinite(genKwh) || genKwh <= 0) {
        toast.err('请填写大于 0 的上网发电量')
        return
      }
      if (!Number.isFinite(tariffYuan) || tariffYuan <= 0) {
        toast.err('请填写大于 0 的上网电价')
        return
      }
      ok = await run(() => biz.post(`${BASE}/generations`, {
        plantId: p,
        unitId: uid,
        periodMonth: form.periodMonth.trim(),
        billNo: form.billNo.trim(),
        genKwh,
        tariffYuan,
      }), '上网发电量与电费结算单已创建')
    } else if (modal === 'resume') {
      const uid = Number(form.unitId)
      if (!uid) {
        toast.err('请选择申请复机的机组')
        return
      }
      ok = await run(() => biz.post(`${BASE}/resumes`, {
        plantId: p,
        unitId: uid,
        resumeNo: form.resumeNo.trim(),
        rectifyNote: form.rectifyNote.trim(),
      }), '生态基流恢复复机申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleVerify = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/generations/${row.id}/verify`, {}),
      '电费结算异人双签核销成功',
    )
    if (ok) reloadAll()
  }

  const handleApprove = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/resumes/${row.id}/approve`, {}),
      '生态基流复核通过，异人双签复机成功',
    )
    if (ok) reloadAll()
  }

  const stats = {
    totalUnits: units.length,
    lockedUnits: units.filter(u => u.status === '生态红线锁机').length,
    maintUnits: units.filter(u => u.status === '检修停运').length,
    pendingBills: generations.filter(g => g.status === '待核销').length,
    totalSettleYuan: generations.reduce((acc, g) => acc + (Number(g.settleYuan) || 0), 0),
    pendingResumes: resumes.filter(r => r.status === '待双签').length,
  }

  const unitCols = [
    { k: 'unitCode', t: '机组编码' },
    { k: 'unitName', t: '机组名称' },
    { k: 'ratedKw', t: '额定功率（kW）', num: true, r: r => fmtN(r.ratedKw, 1) },
    { k: 'minEcoFlowM3s', t: '生态基流红线（m³/s）', num: true, r: r => fmtN(r.minEcoFlowM3s, 2) },
    { k: 'lastLockAt', t: '最近锁机时间', r: r => fmtT(r.lastLockAt) },
    { k: 'status', t: '运行状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const checkCols = [
    { k: 'checkNo', t: '检测单号' },
    { k: 'unitId', t: '关联机组', r: r => unitLabel(r.unitId) },
    { k: 'actualFlowM3s', t: '实测下泄流量（m³/s）', num: true, r: r => fmtN(r.actualFlowM3s, 2) },
    { k: 'passed', t: '红线判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '达标放行' : '破线锁机'}</Tag> },
    { k: 'checkedAt', t: '检测时间', r: r => fmtT(r.checkedAt) },
    { k: 'checker', t: '检测人' },
  ]

  const genCols = [
    { k: 'billNo', t: '结算单号' },
    { k: 'unitId', t: '发电机组', r: r => unitLabel(r.unitId) },
    { k: 'periodMonth', t: '结算月份' },
    { k: 'genKwh', t: '上网电量（kWh）', num: true, r: r => fmtN(r.genKwh, 1) },
    { k: 'tariffYuan', t: '上网电价（元/kWh）', num: true, r: r => fmtN(r.tariffYuan, 4) },
    { k: 'settleYuan', t: '结算电费（元）', num: true, r: r => fmtN(r.settleYuan, 2) },
    { k: 'operator', t: '经办人' },
    { k: 'reviewer', t: '核销复核人', r: r => r.reviewer || '--' },
    { k: 'status', t: '核销状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '核销操作',
      r: r => r.status === '待核销'
        ? <Btn sm kind="ok" loading={busy} onClick={() => handleVerify(r)}>双签核销</Btn>
        : fmtT(r.verifiedAt),
    },
  ]

  const resumeCols = [
    { k: 'resumeNo', t: '复机单号' },
    { k: 'unitId', t: '申请机组', r: r => unitLabel(r.unitId) },
    { k: 'rectifyNote', t: '生态整改与复核说明' },
    { k: 'applicant', t: '申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '审批状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '双签操作',
      r: r => r.status === '待双签'
        ? <Btn sm kind="ok" loading={busy} onClick={() => handleApprove(r)}>双签复机</Btn>
        : fmtT(r.approvedAt),
    },
  ]

  const activeState = { units: unitsSt, checks: checksSt, generations: gensSt, resumes: resumesSt }[tab]
  const activeRows = { units, checks, generations, resumes }[tab]
  const activeCols = { units: unitCols, checks: checkCols, generations: genCols, resumes: resumeCols }[tab]
  const modalMeta = {
    unit: { title: '登记生态水电机组台账', action: '新增机组' },
    check: { title: '登记生态基流下泄检测', action: '登记流量检测' },
    generation: { title: '登记月度上网发电结算', action: '新增发电结算' },
    resume: { title: '提交生态基流恢复复机申请', action: '提交复机申请' },
  }
  const tabCreateKind = { units: 'unit', checks: 'check', generations: 'generation', resumes: 'resume' }[tab]

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">生态电站下泄红线锁机与上网电费核销</h2>
          <p className="biz-muted">水库生态机组台账、生态基流红线自动锁机、月度上网电费防重结算核销及锁机后异人双签复机门禁</p>
        </div>
        <Btn kind="pri" onClick={() => openModal(tabCreateKind)}>+ {modalMeta[tabCreateKind].action}</Btn>
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="纳管生态机组" v={stats.totalUnits} unit="台" tone="blue" />
        <Stat k="生态红线锁机" v={stats.lockedUnits} unit="台" color={stats.lockedUnits > 0 ? '#ef4444' : undefined} tone="red" />
        <Stat k="检修停运" v={stats.maintUnits} unit="台" color={stats.maintUnits > 0 ? '#d97706' : undefined} tone="orange" />
        <Stat k="待核销结算单" v={stats.pendingBills} unit="笔" sub={`累计结算 ${fmtN(stats.totalSettleYuan, 2)} 元`} tone="green" />
        <Stat k="待双签复机" v={stats.pendingResumes} unit="单" tone="purple" />
      </div>

      <Card title="生态水电与上网电费运营台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          items={[
            { k: 'units', n: '生态机组台账', c: units.length },
            { k: 'checks', n: '生态基流红线检测', c: checks.length },
            { k: 'generations', n: '上网发电与电费核销', c: stats.pendingBills },
            { k: 'resumes', n: '生态复机异人双签', c: stats.pendingResumes },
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
              onChange={v => setForm(prev => ({ ...prev, plantId: v, unitId: '' }))}
            />
          </Field>

          {modal === 'unit' && (
            <>
              <Field label="机组编码" req>
                <Input placeholder="例如 HP-UNIT-001" value={form.unitCode} onChange={v => setField('unitCode', v)} />
              </Field>
              <Field label="机组名称" req>
                <Input placeholder="例如 青龙水库1号生态机组" value={form.unitName} onChange={v => setField('unitName', v)} />
              </Field>
              <Field label="额定装机功率（kW）" req>
                <Input type="number" min="1" step="0.1" value={form.ratedKw} onChange={v => setField('ratedKw', v)} />
              </Field>
              <Field label="最小生态基流红线（m³/s）" req hint="实测下泄流量低于此红线将自动触发锁机停发">
                <Input type="number" min="0.01" step="0.01" value={form.minEcoFlowM3s} onChange={v => setField('minEcoFlowM3s', v)} />
              </Field>
            </>
          )}

          {modal !== 'unit' && (
            <Field label="关联生态机组" req>
              <Select value={form.unitId} onChange={v => setField('unitId', v)} options={unitOptions} />
            </Field>
          )}

          {modal === 'check' && (
            <>
              <Field label="检测单号" req>
                <Input placeholder="例如 HP-CHK-2026-001" value={form.checkNo} onChange={v => setField('checkNo', v)} />
              </Field>
              <Field label="实测生态下泄流量（m³/s）" req hint="服务端自动与机组生态基流红线比对并记录检测时间，不达标立即锁机">
                <Input type="number" min="0" step="0.01" value={form.actualFlowM3s} onChange={v => setField('actualFlowM3s', v)} />
              </Field>
            </>
          )}

          {modal === 'generation' && (
            <>
              <Field label="结算月份（YYYY-MM）" req hint="同厂站同机组同月唯一防重，生态红线锁机或检修停运期间禁止新增">
                <Input type="month" value={form.periodMonth} onChange={v => setField('periodMonth', v)} />
              </Field>
              <Field label="结算单号" req>
                <Input placeholder="例如 HP-GEN-2026-001" value={form.billNo} onChange={v => setField('billNo', v)} />
              </Field>
              <Field label="上网发电量（kWh）" req>
                <Input type="number" min="0.1" step="0.1" value={form.genKwh} onChange={v => setField('genKwh', v)} />
              </Field>
              <Field label="上网电价（元/kWh）" req hint={`预计结算电费 ${fmtN(estSettleYuan, 2)} 元（以服务端计算为准）`}>
                <Input type="number" min="0.0001" step="0.001" value={form.tariffYuan} onChange={v => setField('tariffYuan', v)} />
              </Field>
            </>
          )}

          {modal === 'resume' && (
            <>
              <Field label="复机申请单号" req>
                <Input placeholder="例如 HP-RES-2026-001" value={form.resumeNo} onChange={v => setField('resumeNo', v)} />
              </Field>
              <Field label="生态基流整改与恢复说明" req hint="双签审批需存在锁机后的生态基流合格复核记录，且审批人须不同于申请人及该复核检测人">
                <Area rows={4} placeholder="填写泄流闸门调节、流量复测及生态基流恢复确认情况" value={form.rectifyNote} onChange={v => setField('rectifyNote', v)} />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
