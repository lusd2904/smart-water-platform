import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, thisMonth, toast,
} from './kit'

const BASE = '/t79-sludge-gas'

const STATUS_LABEL = {
  正常产气: '正常产气',
  联锁切火炬: '联锁切火炬',
  停机检修: '停机检修',
  待核销: '待核销',
  已核销: '已核销',
  待双签: '待双签',
  已恢复产气: '已恢复产气',
}

const STATUS_TONE = {
  正常产气: 'green',
  联锁切火炬: 'red',
  停机检修: 'gray',
  待核销: 'orange',
  已核销: 'green',
  待双签: 'purple',
  已恢复产气: 'green',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

export default function SludgeBiogasChpOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('digesters')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    digesterCode: '',
    digesterName: '',
    maxH2sPpm: '200',
    minCh4Pct: '55',
    digesterId: '',
    checkNo: '',
    h2sPpm: '80',
    ch4Pct: '62',
    runNo: '',
    periodMonth: thisMonth(),
    biogasNm3: '20000',
    powerKwh: '38000',
    heatGj: '165',
    resumeNo: '',
    rectifyNote: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const digestersSt = useLoad(() => biz.get(`${BASE}/digesters`, { plantId }), [plantId])
  const checksSt = useLoad(() => biz.get(`${BASE}/gas-checks`, { plantId }), [plantId])
  const chpSt = useLoad(() => biz.get(`${BASE}/chp-runs`, { plantId }), [plantId])
  const resumesSt = useLoad(() => biz.get(`${BASE}/resumes`, { plantId }), [plantId])

  const digesters = digestersSt.data?.list || []
  const checks = checksSt.data?.list || []
  const chpRuns = chpSt.data?.list || []
  const resumes = resumesSt.data?.list || []

  const digesterMap = useMemo(() => {
    const m = new Map()
    digesters.forEach(d => m.set(Number(d.id), d))
    return m
  }, [digesters])

  const reloadAll = () => {
    digestersSt.reload()
    checksSt.reload()
    chpSt.reload()
    resumesSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    const scopedDigesters = digesters.filter(d => !defaultPlant || Number(d.plantId) === Number(defaultPlant))
    const preferredDigester = kind === 'resume'
      ? (scopedDigesters.find(d => d.status === '联锁切火炬') || scopedDigesters[0])
      : kind === 'chp'
        ? (scopedDigesters.find(d => d.status === '正常产气') || scopedDigesters[0])
        : scopedDigesters[0]
    setForm({
      plantId: defaultPlant,
      digesterCode: '',
      digesterName: '',
      maxH2sPpm: '200',
      minCh4Pct: '55',
      digesterId: preferredDigester ? String(preferredDigester.id) : '',
      checkNo: '',
      h2sPpm: '80',
      ch4Pct: '62',
      runNo: '',
      periodMonth: thisMonth(),
      biogasNm3: '20000',
      powerKwh: '38000',
      heatGj: '165',
      resumeNo: '',
      rectifyNote: '',
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      const defPlant = String(plantId || plants[0]?.id || '')
      if (!defPlant) return
      const scoped = digesters.filter(d => Number(d.plantId) === Number(defPlant))
      const preferred = modal === 'resume'
        ? (scoped.find(d => d.status === '联锁切火炬') || scoped[0])
        : modal === 'chp'
          ? (scoped.find(d => d.status === '正常产气') || scoped[0])
          : scoped[0]
      setForm(prev => ({
        ...prev,
        plantId: defPlant,
        digesterId: prev.digesterId || (preferred ? String(preferred.id) : ''),
      }))
    }
  }, [modal, form.plantId, plants, plantId, digesters])

  const digesterOptions = useMemo(() => {
    const scoped = digesters.filter(d => !form.plantId || Number(d.plantId) === Number(form.plantId))
    return [
      { v: '', n: '请选择厌氧消化池' },
      ...scoped.map(d => ({ v: String(d.id), n: `${d.digesterName}（${d.digesterCode} · ${showStatus(d.status)}）` })),
    ]
  }, [digesters, form.plantId])

  const digesterLabel = id => {
    const d = digesterMap.get(Number(id))
    return d ? `${d.digesterName}（${d.digesterCode}）` : `#${id || '--'}`
  }

  const handleSubmit = async () => {
    const p = Number(form.plantId)
    if (!p) {
      toast.err('请先选择归属污水厂')
      return
    }
    let ok
    if (modal === 'digester') {
      const maxH2sPpm = parseReqNum(form.maxH2sPpm)
      const minCh4Pct = parseReqNum(form.minCh4Pct)
      if (!Number.isFinite(maxH2sPpm) || maxH2sPpm <= 0) {
        toast.err('请填写大于 0 的硫化氢上限阈值')
        return
      }
      if (!Number.isFinite(minCh4Pct) || minCh4Pct <= 0 || minCh4Pct > 100) {
        toast.err('请填写 0~100 之间的甲烷最低含量阈值')
        return
      }
      ok = await run(() => biz.post(`${BASE}/digesters`, {
        plantId: p,
        digesterCode: form.digesterCode.trim(),
        digesterName: form.digesterName.trim(),
        maxH2sPpm,
        minCh4Pct,
      }), '厌氧消化池与沼气柜台账已登记')
    } else if (modal === 'check') {
      const did = Number(form.digesterId)
      if (!did) {
        toast.err('请选择所属厌氧消化池')
        return
      }
      const h2sPpm = parseReqNum(form.h2sPpm)
      const ch4Pct = parseReqNum(form.ch4Pct)
      if (!Number.isFinite(h2sPpm) || h2sPpm < 0) {
        toast.err('请填写有效的 H2S 实测浓度（不能留空或为负）')
        return
      }
      if (!Number.isFinite(ch4Pct) || ch4Pct < 0 || ch4Pct > 100) {
        toast.err('请填写 0~100 之间的 CH4 实测含量（不能留空）')
        return
      }
      ok = await run(() => biz.post(`${BASE}/gas-checks`, {
        plantId: p,
        digesterId: did,
        checkNo: form.checkNo.trim(),
        h2sPpm,
        ch4Pct,
      }), '沼气成分脱硫检测已录入')
    } else if (modal === 'chp') {
      const did = Number(form.digesterId)
      if (!did) {
        toast.err('请选择供气厌氧消化池')
        return
      }
      const biogasNm3 = parseReqNum(form.biogasNm3)
      const powerKwh = parseReqNum(form.powerKwh)
      const heatGj = parseReqNum(form.heatGj)
      if (!Number.isFinite(biogasNm3) || biogasNm3 <= 0) {
        toast.err('请填写大于 0 的沼气消耗量')
        return
      }
      if (!Number.isFinite(powerKwh) || powerKwh < 0) {
        toast.err('请填写有效的并网发电量（不能留空或为负）')
        return
      }
      if (!Number.isFinite(heatGj) || heatGj < 0) {
        toast.err('请填写有效的余热回收量（不能留空或为负）')
        return
      }
      if (powerKwh === 0 && heatGj === 0) {
        toast.err('并网发电量与余热回收量不能同时为 0')
        return
      }
      ok = await run(() => biz.post(`${BASE}/chp-runs`, {
        plantId: p,
        digesterId: did,
        runNo: form.runNo.trim(),
        periodMonth: form.periodMonth.trim(),
        biogasNm3,
        powerKwh,
        heatGj,
      }), 'CHP 热电并网运行记录已填报')
    } else if (modal === 'resume') {
      const did = Number(form.digesterId)
      if (!did) {
        toast.err('请选择申请复供的厌氧消化池')
        return
      }
      ok = await run(() => biz.post(`${BASE}/resumes`, {
        plantId: p,
        digesterId: did,
        resumeNo: form.resumeNo.trim(),
        rectifyNote: form.rectifyNote.trim(),
      }), '脱硫整改恢复产气申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleVerifyChp = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/chp-runs/${row.id}/verify`, {}),
      'CHP 热电并网发电与余热核销已完成',
    )
    if (ok) reloadAll()
  }

  const handleApproveResume = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/resumes/${row.id}/approve`, {}),
      '异人双签审批通过，消化池已恢复正常产气',
    )
    if (ok) reloadAll()
  }

  const stats = {
    totalDigesters: digesters.length,
    flaredCount: digesters.filter(d => d.status === '联锁切火炬').length,
    totalPowerKwh: chpRuns.reduce((s, r) => s + (Number(r.powerKwh) || 0), 0),
    totalHeatGj: chpRuns.reduce((s, r) => s + (Number(r.heatGj) || 0), 0),
    pendingChp: chpRuns.filter(r => r.status === '待核销').length,
    pendingResumes: resumes.filter(r => r.status === '待双签').length,
  }

  const digesterCols = [
    { k: 'digesterCode', t: '消化池编号' },
    { k: 'digesterName', t: '消化池与气柜名称' },
    { k: 'maxH2sPpm', t: 'H2S 上限 (ppm)', num: true, r: r => fmtN(r.maxH2sPpm, 1) },
    { k: 'minCh4Pct', t: 'CH4 下限 (%)', num: true, r: r => `${fmtN(r.minCh4Pct, 1)}%` },
    { k: 'lastTripAt', t: '最近切火炬时间', r: r => fmtT(r.lastTripAt) },
    { k: 'status', t: '运行状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const checkCols = [
    { k: 'checkNo', t: '检测单号' },
    { k: 'digesterId', t: '所属消化池', r: r => digesterLabel(r.digesterId) },
    { k: 'h2sPpm', t: 'H2S 实测 (ppm)', num: true, r: r => fmtN(r.h2sPpm, 1) },
    { k: 'ch4Pct', t: 'CH4 实测 (%)', num: true, r: r => `${fmtN(r.ch4Pct, 1)}%` },
    { k: 'passed', t: '脱硫联锁判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '成分达标' : '超标联锁切火炬'}</Tag> },
    { k: 'checkedAt', t: '检测时间', r: r => fmtT(r.checkedAt) },
    { k: 'checker', t: '化验检测人' },
  ]

  const chpCols = [
    { k: 'runNo', t: '运行单号' },
    { k: 'digesterId', t: '供气消化池', r: r => digesterLabel(r.digesterId) },
    { k: 'periodMonth', t: '账期月份' },
    { k: 'biogasNm3', t: '沼气耗量 (Nm³)', num: true, r: r => fmtN(r.biogasNm3, 1) },
    { k: 'powerKwh', t: '并网发电 (kWh)', num: true, r: r => fmtN(r.powerKwh, 1) },
    { k: 'heatGj', t: '余热回收 (GJ)', num: true, r: r => fmtN(r.heatGj, 1) },
    { k: 'operator', t: '填报人' },
    { k: 'reviewer', t: '核销复核人', r: r => r.reviewer || '--' },
    { k: 'status', t: '核销状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '双签核销',
      r: r => r.status === '待核销' ? (
        <Btn sm kind="ok" loading={busy} onClick={() => handleVerifyChp(r)}>异人核销</Btn>
      ) : fmtT(r.verifiedAt),
    },
  ]

  const resumeCols = [
    { k: 'resumeNo', t: '复供单号' },
    { k: 'digesterId', t: '消化池', r: r => digesterLabel(r.digesterId) },
    { k: 'rectifyNote', t: '脱硫整改与复测说明' },
    { k: 'applicant', t: '整改申请人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '审批状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '复供双签',
      r: r => r.status === '待双签' ? (
        <Btn sm kind="ok" loading={busy} onClick={() => handleApproveResume(r)}>双签恢复产气</Btn>
      ) : fmtT(r.approvedAt),
    },
  ]

  const activeState = { digesters: digestersSt, checks: checksSt, chp: chpSt, resumes: resumesSt }[tab]
  const activeRows = { digesters, checks, chp: chpRuns, resumes }[tab]
  const activeCols = { digesters: digesterCols, checks: checkCols, chp: chpCols, resumes: resumeCols }[tab]
  const modalMeta = {
    digester: { title: '登记厌氧消化池与沼气柜台账', action: '新增消化池' },
    check: { title: '录入沼气成分脱硫检测（超标自动切火炬）', action: '录入脱硫检测' },
    chp: { title: '填报 CHP 热电并网与余热运行记录', action: '填报 CHP 运行' },
    resume: { title: '提交脱硫整改复测复供双签申请', action: '提交复供申请' },
  }
  const tabCreateKind = { digesters: 'digester', checks: 'check', chp: 'chp', resumes: 'resume' }[tab]

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">厌氧消化沼气脱硫联锁与 CHP 热电核销</h2>
          <p className="biz-muted">厌氧消化池与沼气柜台账、H2S/CH4 脱硫检测超标自动联锁切火炬、CHP 热电并网与余热异人核销及复测复供三方双签</p>
        </div>
        <Btn kind="pri" onClick={() => openModal(tabCreateKind)}>+ {modalMeta[tabCreateKind].action}</Btn>
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="消化池台账" v={stats.totalDigesters} unit="座" tone="blue" />
        <Stat k="联锁切火炬" v={stats.flaredCount} unit="座" color={stats.flaredCount > 0 ? '#ef4444' : undefined} tone="red" />
        <Stat k="累计并网发电" v={fmtN(stats.totalPowerKwh, 0)} unit="kWh" tone="green" />
        <Stat k="累计余热回收" v={fmtN(stats.totalHeatGj, 1)} unit="GJ" tone="aqua" />
        <Stat k="待核销 CHP" v={stats.pendingChp} unit="笔" tone="orange" />
        <Stat k="待双签复供" v={stats.pendingResumes} unit="单" tone="purple" />
      </div>

      <Card title="污泥厌氧沼气与 CHP 热电运营台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          items={[
            { k: 'digesters', n: '厌氧消化池与气柜', c: digesters.length },
            { k: 'checks', n: '沼气脱硫检测联锁', c: checks.length },
            { k: 'chp', n: 'CHP 并网发电核销', c: stats.pendingChp },
            { k: 'resumes', n: '脱硫整改复供双签', c: stats.pendingResumes },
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
              onChange={v => setForm(prev => ({ ...prev, plantId: v, digesterId: '' }))}
            />
          </Field>

          {modal === 'digester' && (
            <>
              <Field label="消化池编号" req>
                <Input placeholder="例如 SG-DIG-01" value={form.digesterCode} onChange={v => setField('digesterCode', v)} />
              </Field>
              <Field label="消化池及沼气柜名称" req>
                <Input placeholder="输入消化池与双膜气柜名称" value={form.digesterName} onChange={v => setField('digesterName', v)} />
              </Field>
              <Field label="硫化氢 (H2S) 上限阈值 (ppm)" req hint="实测值超过该上限将自动联锁切火炬">
                <Input type="number" min="1" step="0.1" value={form.maxH2sPpm} onChange={v => setField('maxH2sPpm', v)} />
              </Field>
              <Field label="甲烷 (CH4) 最低含量阈值 (%)" req hint="实测值低于该下限将自动联锁切火炬">
                <Input type="number" min="1" max="100" step="0.1" value={form.minCh4Pct} onChange={v => setField('minCh4Pct', v)} />
              </Field>
            </>
          )}

          {modal !== 'digester' && (
            <Field label="所属厌氧消化池" req>
              <Select value={form.digesterId} onChange={v => setField('digesterId', v)} options={digesterOptions} />
            </Field>
          )}

          {modal === 'check' && (
            <>
              <Field label="脱硫检测单号" req>
                <Input placeholder="例如 SG-CHK-2026-001" value={form.checkNo} onChange={v => setField('checkNo', v)} />
              </Field>
              <Field label="H2S 实测浓度 (ppm)" req hint="检测时间与是否达标由服务端自动生成并执行切火炬联锁">
                <Input type="number" min="0" step="0.1" value={form.h2sPpm} onChange={v => setField('h2sPpm', v)} />
              </Field>
              <Field label="CH4 实测体积分数 (%)" req>
                <Input type="number" min="0" max="100" step="0.1" value={form.ch4Pct} onChange={v => setField('ch4Pct', v)} />
              </Field>
            </>
          )}

          {modal === 'chp' && (
            <>
              <Field label="CHP 运行单号" req>
                <Input placeholder="例如 SG-CHP-2026-001" value={form.runNo} onChange={v => setField('runNo', v)} />
              </Field>
              <Field label="核算账期月份 (YYYY-MM)" req hint="消化池处于联锁切火炬或停机检修时禁止填报">
                <Input placeholder="例如 2026-12" value={form.periodMonth} onChange={v => setField('periodMonth', v)} />
              </Field>
              <Field label="沼气消耗量 (Nm³)" req>
                <Input type="number" min="0.1" step="0.1" value={form.biogasNm3} onChange={v => setField('biogasNm3', v)} />
              </Field>
              <Field label="并网发电量 (kWh)" req>
                <Input type="number" min="0" step="0.1" value={form.powerKwh} onChange={v => setField('powerKwh', v)} />
              </Field>
              <Field label="余热回收量 (GJ)" req>
                <Input type="number" min="0" step="0.1" value={form.heatGj} onChange={v => setField('heatGj', v)} />
              </Field>
            </>
          )}

          {modal === 'resume' && (
            <>
              <Field label="复供申请单号" req>
                <Input placeholder="例如 SG-RES-2026-001" value={form.resumeNo} onChange={v => setField('resumeNo', v)} />
              </Field>
              <Field label="脱硫整改措施与复测说明" req hint="双签审批前须有切火炬后新录入的合格脱硫复测记录，且审批人须不同于申请人及复测检测人">
                <Area rows={4} placeholder="填写脱硫剂更换、管线排液、设备检修及复测情况" value={form.rectifyNote} onChange={v => setField('rectifyNote', v)} />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
