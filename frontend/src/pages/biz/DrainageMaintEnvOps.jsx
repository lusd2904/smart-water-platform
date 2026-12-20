// T48-05 排水管网清淤养护、第三方施工保护、雨污混错接溯源改造与调蓄池/黑臭水体治理
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Check, Modal, Drawer, FilterBar, Search, PlantSelect,
  Steps, BizChart, toast, fmtN, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const VALID_TABS = ['desilting', 'third-party', 'misconnections', 'storage-rivers']

const FAC_TYPE = {
  sewer_pipe: '污水管',
  rain_pipe: '雨水管',
  manhole: '检查井',
  gully: '雨水口',
}
const DESILT_ST = {
  planned: ['待实施', 'gray'],
  executing: ['清淤中', 'blue'],
  verified: ['已验收', 'green'],
}
const RISK_ST = {
  high: ['高风险', 'red'],
  medium: ['中风险', 'orange'],
  low: ['低风险', 'green'],
}
const PROT_ST = {
  reported: ['已申报', 'gray'],
  scheme_approved: ['方案已批', 'blue'],
  guardian_on_site: ['进场监护中', 'purple'],
  accepted: ['复测已验收', 'green'],
  suspended: ['已责令停工', 'red'],
}
const PROT_STEPS = [
  { n: '施工申报', sub: '受影响管线建档' },
  { n: '方案审批', sub: '异人审核与交底' },
  { n: '旁站监护', sub: '现场签到留痕' },
  { n: '复测验收', sub: '沉降 ≤ 20mm' },
]
const MISCONN_TYPE = {
  sewage_to_rain: '污入雨',
  rain_to_sewage: '雨入污',
  illegal_direct: '直排河道',
}
const MISCONN_ST = {
  found: ['已排查', 'orange'],
  rectifying: ['改造中', 'blue'],
  verified: ['已销号', 'green'],
}
const STORAGE_MODE = {
  dry_standby: ['旱季空池待命', 'green'],
  rain_capture: ['降雨截流蓄水', 'blue'],
  post_drain_flush: ['雨后抽排冲洗', 'orange'],
}
const BO_GRADE = {
  clear: ['消除黑臭', 'green'],
  mild: ['轻度黑臭', 'orange'],
  severe: ['重度黑臭', 'red'],
}

function pickPlantId(a, b) {
  const raw = a || b
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function fmtVal(v, digits = 2, suffix = '') {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(v, digits)}${suffix}`
}

function stTag(map, key) {
  const item = map[key]
  if (!item) return <Tag c="gray">--</Tag>
  return <Tag c={item[1]} dot>{item[0]}</Tag>
}

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function protStepIndex(stage) {
  if (stage === 'accepted') return 4
  if (stage === 'guardian_on_site') return 2
  if (stage === 'scheme_approved') return 1
  return 0
}

export default function DrainageMaintEnvOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('archive.household.edit') || can('safety.hazard.handle') || can('safety.hazard.accept')
  const canAccept = can('safety.hazard.accept') || can('archive.household.edit')
  const [get, set] = useQS()
  const rawTab = get('tab')
  const tab = VALID_TABS.includes(rawTab) ? rawTab : 'desilting'
  const focusId = Number(get('id')) || null
  const [plantId, setPlantId] = useState('')
  const [run, busy] = useAct()

  const ov = useLoad(() => biz.get('/t48-drain-hydro/overview', { plantId }), [plantId])
  const d = ov.data || {}
  const ds = d.desilting || {}
  const tp = d.thirdParty || {}
  const mc = d.misconnections || {}
  const sr = d.storageRivers || {}
  const charts = d.charts || {}

  const progressOpt = useMemo(() => {
    const arr = charts.drainProgress || []
    if (!arr.length) return null
    return {
      grid: { left: 48, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: arr.map(x => x.name) },
      yAxis: { type: 'value', name: '件', minInterval: 1 },
      series: [
        { name: '已完成/验收', type: 'bar', stack: 's', barWidth: 30, data: arr.map(x => x.done), itemStyle: { color: '#10b981' } },
        { name: '推进/监护中', type: 'bar', stack: 's', barWidth: 30, data: arr.map(x => x.doing), itemStyle: { color: '#1677ff' } },
        { name: '待办/停工', type: 'bar', stack: 's', barWidth: 30, data: arr.map(x => x.todo), itemStyle: { color: '#f59e0b' } },
      ],
    }
  }, [charts.drainProgress])

  const riverOpt = useMemo(() => {
    const arr = charts.riverQuality || []
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 52, right: 56, top: 52, bottom: 34 },
      xAxis: { type: 'category', data: arr.map(x => x.name), axisLabel: { interval: 0, fontSize: 11, formatter: v => (v && v.length > 8 ? v.slice(0, 8) + '\n' + v.slice(8) : v) } },
      yAxis: [
        { type: 'value', name: '透明度(cm)' },
        { type: 'value', name: 'DO(mg/L)' },
      ],
      series: [
        {
          name: '透明度(cm)', type: 'bar', barWidth: 26,
          data: arr.map(x => ({
            value: x.transparencyCm,
            itemStyle: { color: x.grade === 'severe' ? '#ef4444' : x.grade === 'mild' ? '#f59e0b' : '#10b981' },
          })),
        },
        {
          name: '溶解氧 DO(mg/L)', type: 'line', yAxisIndex: 1, smooth: true,
          data: arr.map(x => x.doMgL),
          itemStyle: { color: '#0ea5e9' }, lineStyle: { width: 2.5 },
        },
      ],
    }
  }, [charts.riverQuality])

  return <div>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="管网清淤完成率" v={fmtVal(ds.completePct, 1)} unit={ds.completePct != null ? '%' : ''} icon="pipe" tone="blue"
        sub={`淤泥合规处置 ${fmtVal(ds.sludgeM3, 1, ' m³')}`} />
      <Stat k="在监第三方施工" v={fmtVal(tp.activeGuard, 0)} unit={tp.activeGuard != null ? '处' : ''} icon="shield" tone="purple"
        sub={`高风险 ${fmtVal(tp.highRisk, 0)} · 停工 ${fmtVal(tp.suspended, 0)}`} />
      <Stat k="混错接整改销号率" v={fmtVal(mc.closePct, 1)} unit={mc.closePct != null ? '%' : ''} icon="drop" tone="aqua"
        sub={`日削减 COD ${fmtVal(mc.codReduceKgD, 1, ' kg/d')}`} />
      <Stat k="调蓄池待命 / 在蓄" v={sr.tankTotal != null ? `${sr.tankStandby} / ${sr.tankCapture}` : '--'} unit="座" icon="layers" tone="orange"
        sub={`雨后冲洗中 ${fmtVal(sr.tankFlush, 0)} 座`} />
      <Stat k="黑臭水体消除率" v={fmtVal(sr.riverClearPct, 1)} unit={sr.riverClearPct != null ? '%' : ''} icon="wave"
        tone={sr.riverSevere > 0 ? 'red' : sr.riverMild > 0 ? 'orange' : 'green'}
        sub={`重度 ${fmtVal(sr.riverSevere, 0)} · 轻度 ${fmtVal(sr.riverMild, 0)}`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="清淤、混错接与施工保护整改进度" icon="chart" sub="按闭环状态汇总">
        <BizChart option={progressOpt} height={240} />
      </Card>
      <Card title="河道断面透明度与溶解氧监测" icon="wave" sub="按住建部黑臭水体指南服务端自动分级">
        <BizChart option={riverOpt} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'desilting', n: '管网清淤与淤泥联单验收', icon: 'pipe', c: ((ds.planned ?? 0) + (ds.executing ?? 0)) || undefined },
      { k: 'third-party', n: '第三方施工保护四步审批', icon: 'shield', c: ((tp.reported ?? 0) + (tp.activeGuard ?? 0)) || undefined },
      { k: 'misconnections', n: '雨污混错接溯源改造', icon: 'drop', c: ((mc.found ?? 0) + (mc.rectifying ?? 0)) || undefined },
      { k: 'storage-rivers', n: '调蓄池三态与黑臭水体', icon: 'wave', c: sr.riverSevere || undefined },
    ]} />

    {tab === 'desilting' && (
      <DesiltingPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'third-party' && (
      <ThirdPartyPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'misconnections' && (
      <MisconnPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'storage-rivers' && (
      <StorageRiverPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
  </div>
}

function DesiltingPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [verifyRow, setVerifyRow] = useState(null)
  const [form, setForm] = useState({
    plantId: '', roadSection: '', facilityType: 'sewer_pipe', pipeDn: 'DN600',
    planLengthM: '', teamName: '姑苏管网养护一队', plannedDate: today(), note: '',
  })
  const [vf, setVf] = useState({ actualLengthM: '', sludgeM3: '', disposalVoucher: '', verifierName: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/desilting', { plantId, status, keyword }), [plantId, status, keyword])
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `排水管网清淤养护台账_${today()}.csv`,
      ['单号', '路段/片区', '设施类型', '管径', '计划长度(m)', '实清长度(m)', '淤泥量(m³)', '处置联单号', '养护班组', '状态', '验收人'],
      rows.map(r => [
        r.orderCode, r.roadSection, FAC_TYPE[r.facilityType] || r.facilityType, r.pipeDn,
        r.planLengthM, r.actualLengthM, r.sludgeM3, r.disposalVoucher || '--', r.teamName,
        (DESILT_ST[r.status] || [r.status])[0], r.verifierName || '--',
      ])
    )
  }

  const submitCreate = () => {
    const planLen = Number(form.planLengthM)
    if (!form.roadSection.trim() || !Number.isFinite(planLen) || planLen <= 0) {
      return toast.err('请填写路段/片区及大于 0 的计划清淤长度')
    }
    run(() => biz.post('/t48-drain-hydro/desilting', {
      plantId: pickPlantId(form.plantId, plantId),
      roadSection: form.roadSection.trim(),
      facilityType: form.facilityType,
      pipeDn: form.pipeDn.trim(),
      planLengthM: planLen,
      teamName: form.teamName.trim(),
      plannedDate: form.plannedDate,
      note: form.note.trim(),
    }), '清淤养护计划已创建').then(r => {
      if (r) { setCreateOpen(false); q.reload(); onChanged() }
    })
  }

  const submitVerify = () => {
    if (!verifyRow) return
    const actLen = Number(vf.actualLengthM)
    const sludge = Number(vf.sludgeM3)
    if (!Number.isFinite(actLen) || actLen <= 0) return toast.err('实清长度必须大于 0 m')
    if (!Number.isFinite(sludge) || sludge < 0 || vf.sludgeM3 === '') return toast.err('请填写有效淤泥量')
    if (!vf.disposalVoucher.trim()) return toast.err('必须填写合规淤泥外运处置联单号')
    if (!vf.verifierName.trim()) return toast.err('验收人姓名不能为空')
    run(() => biz.post(`/t48-drain-hydro/desilting/${verifyRow.id}/verify`, {
      actualLengthM: actLen,
      sludgeM3: sludge,
      disposalVoucher: vf.disposalVoucher.trim(),
      verifierName: vf.verifierName.trim(),
      note: vf.note.trim(),
    }), '清淤养护与淤泥处置联单已验收').then(r => {
      if (r) { setVerifyRow(null); q.reload(); onChanged() }
    })
  }

  return <Card title="排水管网清淤养护计划与验收台账" icon="pipe" sub="验收强制核验合规淤泥外运处置联单号，严防偷排" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建清淤计划</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={status} onChange={setStatus} all="全部状态" options={[
        { v: 'planned', n: '待实施' }, { v: 'executing', n: '清淤中' }, { v: 'verified', n: '已验收' },
      ]} />
      <Search value={keyword} onChange={setKeyword} placeholder="单号/路段/班组" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无清淤养护记录"
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'orderCode', t: '计划单号', w: 165, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.orderCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'roadSection', t: '路段 / 片区' },
        { k: 'facilityType', t: '设施类型', w: 92, r: r => FAC_TYPE[r.facilityType] || '--' },
        { k: 'pipeDn', t: '管径', w: 80, r: r => r.pipeDn || '--' },
        { k: 'planLengthM', t: '计划(m)', w: 92, num: true, r: r => fmtVal(r.planLengthM, 1) },
        { k: 'actualLengthM', t: '实清(m)', w: 92, num: true, r: r => fmtVal(r.actualLengthM, 1) },
        { k: 'sludgeM3', t: '淤泥(m³)', w: 92, num: true, r: r => fmtVal(r.sludgeM3, 1) },
        { k: 'disposalVoucher', t: '外运处置联单号', w: 155, r: r => r.disposalVoucher ? <Tag c="green">{r.disposalVoucher}</Tag> : <span className="biz-muted">--</span> },
        { k: 'status', t: '状态', w: 92, r: r => stTag(DESILT_ST, r.status) },
        { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => r.status !== 'verified' && canAccept ? (
          <Btn sm kind="ok" onClick={() => {
            setVerifyRow(r)
            setVf({ actualLengthM: r.actualLengthM > 0 ? String(r.actualLengthM) : String(r.planLengthM || ''), sludgeM3: r.sludgeM3 > 0 ? String(r.sludgeM3) : '', disposalVoucher: r.disposalVoucher || '', verifierName: '', note: r.note || '' })
          }}>验收核销</Btn>
        ) : <span className="biz-muted">{r.verifierName || '--'}</span> },
      ]}
    />

    {createOpen && (
      <Modal title="新建排水清淤养护计划" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submitCreate}>保存计划</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={form.plantId || plantId} onChange={v => setForm(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="设施类型" req><Select value={form.facilityType} onChange={v => setForm(s => ({ ...s, facilityType: v }))} options={Object.entries(FAC_TYPE).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="路段 / 片区" req full><Input value={form.roadSection} onChange={v => setForm(s => ({ ...s, roadSection: v }))} placeholder="如：姑苏区干将东路污水干管段" /></Field>
          <Field label="管径"><Input value={form.pipeDn} onChange={v => setForm(s => ({ ...s, pipeDn: v }))} placeholder="如：DN800" /></Field>
          <Field label="计划清淤长度(m)" req><Input type="number" value={form.planLengthM} onChange={v => setForm(s => ({ ...s, planLengthM: v }))} /></Field>
          <Field label="养护班组"><Input value={form.teamName} onChange={v => setForm(s => ({ ...s, teamName: v }))} /></Field>
          <Field label="计划日期"><Input type="date" value={form.plannedDate} onChange={v => setForm(s => ({ ...s, plannedDate: v }))} /></Field>
          <Field label="备注" full><Area value={form.note} onChange={v => setForm(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {verifyRow && (
      <Modal title={`清淤验收 · ${verifyRow.orderCode}`} onClose={() => setVerifyRow(null)} footer={<>
        <Btn onClick={() => setVerifyRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={submitVerify}>确认验收</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          验收门禁：必须录入真实实清长度、淤泥量、合规外运处置联单号及验收人姓名。
        </div>
        <div className="biz-form">
          <Field label="实清长度(m)" req><Input type="number" value={vf.actualLengthM} onChange={v => setVf(s => ({ ...s, actualLengthM: v }))} /></Field>
          <Field label="清出淤泥量(m³)" req><Input type="number" value={vf.sludgeM3} onChange={v => setVf(s => ({ ...s, sludgeM3: v }))} /></Field>
          <Field label="淤泥外运处置联单号" req full><Input value={vf.disposalVoucher} onChange={v => setVf(s => ({ ...s, disposalVoucher: v }))} placeholder="如：SZ-SL-202612-0501" /></Field>
          <Field label="验收人姓名" req full><Input value={vf.verifierName} onChange={v => setVf(s => ({ ...s, verifierName: v }))} /></Field>
          <Field label="验收说明" full><Area value={vf.note} onChange={v => setVf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

function ThirdPartyPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [stage, setStage] = useState('')
  const [keyword, setKeyword] = useState('')
  const [selected, setSelected] = useState(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [modalMode, setModalMode] = useState('') // approve|guard|checkin|accept|suspend
  const [cf, setCf] = useState({
    plantId: '', projectName: '', constructorOrg: '', affectedPipeDesc: '',
    distanceToPipeM: '', riskLevel: 'high', applicantName: '', note: '',
  })
  const [af, setAf] = useState({
    protSchemeNo: '', briefingRecord: '', approverName: '', guardianName: '',
    settlementMm: '', suspendReason: '', note: '',
  })

  const q = useLoad(() => biz.get('/t48-drain-hydro/third-party', { plantId, stage, keyword }), [plantId, stage, keyword])
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `第三方施工保护台账_${today()}.csv`,
      ['保护单号', '工程名称', '施工单位', '净距(m)', '风险等级', '保护方案号', '监护人', '签到次数', '沉降量(mm)', '阶段', '联动工单'],
      rows.map(r => [
        r.protCode, r.projectName, r.constructorOrg, r.distanceToPipeM,
        (RISK_ST[r.riskLevel] || [r.riskLevel])[0], r.protSchemeNo || '--',
        r.guardianName || '--', r.checkinCount, r.settlementMm,
        (PROT_ST[r.stage] || [r.stage])[0], r.workOrderCode || '--',
      ])
    )
  }

  const submitCreate = () => {
    if (!cf.projectName.trim() || !cf.constructorOrg.trim() || !cf.affectedPipeDesc.trim()) {
      return toast.err('工程名称、施工单位和受影响管线说明必填')
    }
    run(() => biz.post('/t48-drain-hydro/third-party', {
      plantId: pickPlantId(cf.plantId, plantId),
      projectName: cf.projectName.trim(),
      constructorOrg: cf.constructorOrg.trim(),
      affectedPipeDesc: cf.affectedPipeDesc.trim(),
      distanceToPipeM: Number(cf.distanceToPipeM),
      riskLevel: cf.riskLevel,
      applicantName: cf.applicantName.trim(),
      note: cf.note.trim(),
    }), '第三方施工保护已申报').then(r => {
      if (r) { setCreateOpen(false); q.reload(); onChanged() }
    })
  }

  const openAction = (row, mode) => {
    setSelected(row)
    setModalMode(mode)
    setAf({
      protSchemeNo: row.protSchemeNo || '',
      briefingRecord: row.briefingRecord || '',
      approverName: '',
      guardianName: row.guardianName || '',
      settlementMm: row.settlementMm > 0 ? String(row.settlementMm) : '',
      suspendReason: '',
      note: '',
    })
  }

  const submitAction = () => {
    if (!selected) return
    const base = `/t48-drain-hydro/third-party/${selected.id}`
    let req
    let okMsg
    if (modalMode === 'approve') {
      if (!af.protSchemeNo.trim() || !af.briefingRecord.trim()) return toast.err('方案编号与交底记录必填')
      req = () => biz.post(`${base}/approve-scheme`, {
        protSchemeNo: af.protSchemeNo.trim(),
        briefingRecord: af.briefingRecord.trim(),
        approverName: af.approverName.trim(),
        note: af.note.trim(),
      })
      okMsg = '保护方案已审批通过'
    } else if (modalMode === 'guard') {
      if (!af.guardianName.trim()) return toast.err('旁站监护人姓名必填')
      req = () => biz.post(`${base}/start-guard`, { guardianName: af.guardianName.trim(), note: af.note.trim() })
      okMsg = '已登记进场旁站监护'
    } else if (modalMode === 'checkin') {
      req = () => biz.post(`${base}/checkin`, { guardianName: af.guardianName.trim(), note: af.note.trim() })
      okMsg = '现场监护签到已记录'
    } else if (modalMode === 'accept') {
      const mm = Number(af.settlementMm)
      if (af.settlementMm === '' || !Number.isFinite(mm) || mm < 0) return toast.err('请填写有效沉降量(mm)')
      req = () => biz.post(`${base}/accept`, { settlementMm: mm, note: af.note.trim() })
      okMsg = '完工复测验收通过'
    } else if (modalMode === 'suspend') {
      if (!af.suspendReason.trim()) return toast.err('停工原因必填')
      req = () => biz.post(`${base}/suspend`, { suspendReason: af.suspendReason.trim(), createWorkOrder: true })
      okMsg = '已责令停工并生成巡查执法工单'
    }
    if (!req) return
    run(req, okMsg).then(r => {
      if (r) {
        setModalMode('')
        const updated = r.record || r
        setSelected(updated)
        q.reload()
        onChanged()
      }
    })
  }

  return <Card title="第三方施工保护四步受控审批" icon="shield" sub="对接《城镇排水与污水处理条例》第43条：严禁同人审批、跳步与无签到验收" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>申报施工保护</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={stage} onChange={setStage} all="全部阶段" options={Object.entries(PROT_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="单号/工程名/施工单位" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无第三方施工保护单" onRow={setSelected}
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'protCode', t: '保护单号', w: 160, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.protCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'projectName', t: '工程名称' },
        { k: 'constructorOrg', t: '施工单位', w: 170 },
        { k: 'distanceToPipeM', t: '净距(m)', w: 80, num: true, r: r => fmtVal(r.distanceToPipeM, 1) },
        { k: 'riskLevel', t: '风险', w: 82, r: r => stTag(RISK_ST, r.riskLevel) },
        { k: 'checkinCount', t: '签到(次)', w: 82, num: true, r: r => fmtVal(r.checkinCount, 0) },
        { k: 'settlementMm', t: '沉降(mm)', w: 92, num: true, r: r => r.stage === 'accepted' ? fmtVal(r.settlementMm, 1) : '--' },
        { k: 'stage', t: '当前阶段', w: 112, r: r => stTag(PROT_ST, r.stage) },
        { k: 'op', t: '快捷处置', w: 175, fixed: 'right', r: r => (
          <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
            {r.stage === 'reported' && canAccept && <Btn sm kind="pri" onClick={() => openAction(r, 'approve')}>审批方案</Btn>}
            {r.stage === 'scheme_approved' && canWrite && <Btn sm kind="pri" onClick={() => openAction(r, 'guard')}>进场监护</Btn>}
            {r.stage === 'guardian_on_site' && canWrite && <Btn sm onClick={() => openAction(r, 'checkin')}>签到</Btn>}
            {r.stage === 'guardian_on_site' && canAccept && <Btn sm kind="ok" onClick={() => openAction(r, 'accept')}>验收</Btn>}
            {r.stage !== 'accepted' && r.stage !== 'suspended' && canAccept && <Btn sm kind="danger" icon="flag" onClick={() => openAction(r, 'suspend')}>停工</Btn>}
          </div>
        ) },
      ]}
    />

    {selected && !modalMode && (
      <Drawer title={`第三方施工保护详情 · ${selected.protCode}`} width={680} onClose={() => setSelected(null)}
        sub={`${selected.projectName} · ${selected.constructorOrg}`}
        ext={stTag(PROT_ST, selected.stage)}>
        <div style={{ marginBottom: 16 }}>
          <Steps items={PROT_STEPS} cur={protStepIndex(selected.stage)} finished={selected.stage === 'accepted'} />
        </div>
        {selected.stage === 'suspended' && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <b>已责令停工整改：</b>{selected.suspendReason || '--'}
            {selected.workOrderCode && <span style={{ marginLeft: 8 }}>（联动执法工单：{selected.workOrderCode}）</span>}
          </div>
        )}
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">受影响管线：</span>{selected.affectedPipeDesc || '--'}</div>
          <div><span className="biz-muted">距管线净距：</span>{fmtVal(selected.distanceToPipeM, 2, ' m')}</div>
          <div><span className="biz-muted">保护方案编号：</span>{selected.protSchemeNo || '--'}</div>
          <div><span className="biz-muted">申报 / 审批人：</span>{selected.applicantName || '--'} / {selected.approverName || '--'}</div>
          <div><span className="biz-muted">旁站监护人：</span>{selected.guardianName || '--'}</div>
          <div><span className="biz-muted">现场签到 / 沉降：</span>{fmtVal(selected.checkinCount, 0, ' 次')} / {selected.stage === 'accepted' ? fmtVal(selected.settlementMm, 1, ' mm') : '--'}</div>
        </div>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>管线现场交底确认记录</div>
          <div>{selected.briefingRecord || '尚未完成交底记录'}</div>
        </div>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {selected.stage === 'reported' && canAccept && <Btn kind="pri" onClick={() => openAction(selected, 'approve')}>审批保护方案</Btn>}
          {selected.stage === 'scheme_approved' && canWrite && <Btn kind="pri" onClick={() => openAction(selected, 'guard')}>登记进场监护</Btn>}
          {selected.stage === 'guardian_on_site' && canWrite && <Btn icon="check" onClick={() => openAction(selected, 'checkin')}>现场监护签到</Btn>}
          {selected.stage === 'guardian_on_site' && canAccept && <Btn kind="ok" onClick={() => openAction(selected, 'accept')}>完工复测验收</Btn>}
          {selected.stage !== 'accepted' && selected.stage !== 'suspended' && canAccept && <Btn kind="danger" icon="flag" onClick={() => openAction(selected, 'suspend')}>责令停工整改</Btn>}
        </div>
      </Drawer>
    )}

    {createOpen && (
      <Modal title="申报第三方施工保护" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submitCreate}>提交申报</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="风险等级"><Select value={cf.riskLevel} onChange={v => setCf(s => ({ ...s, riskLevel: v }))} options={Object.entries(RISK_ST).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="工程名称" req full><Input value={cf.projectName} onChange={v => setCf(s => ({ ...s, projectName: v }))} /></Field>
          <Field label="施工单位" req full><Input value={cf.constructorOrg} onChange={v => setCf(s => ({ ...s, constructorOrg: v }))} /></Field>
          <Field label="受影响管线说明" req full><Input value={cf.affectedPipeDesc} onChange={v => setCf(s => ({ ...s, affectedPipeDesc: v }))} placeholder="管径、埋深及相对位置" /></Field>
          <Field label="距管线净距(m)"><Input type="number" value={cf.distanceToPipeM} onChange={v => setCf(s => ({ ...s, distanceToPipeM: v }))} /></Field>
          <Field label="申报人"><Input value={cf.applicantName} onChange={v => setCf(s => ({ ...s, applicantName: v }))} placeholder="默认当前登录人" /></Field>
        </div>
      </Modal>
    )}

    {modalMode && selected && (
      <Modal title={{
        approve: '审批保护方案（禁同人审批）',
        guard: '登记进场旁站监护',
        checkin: '现场监护签到',
        accept: '完工复测验收（限沉降 ≤ 20mm）',
        suspend: '责令停工整改（联动生成巡查工单）',
      }[modalMode]} onClose={() => setModalMode('')} footer={<>
        <Btn onClick={() => setModalMode('')}>取消</Btn>
        <Btn kind={modalMode === 'suspend' ? 'danger' : modalMode === 'accept' ? 'ok' : 'pri'} loading={busy} onClick={submitAction}>确认提交</Btn>
      </>}>
        <div className="biz-form">
          {modalMode === 'approve' && <>
            <Field label="保护方案编号" req full><Input value={af.protSchemeNo} onChange={v => setAf(s => ({ ...s, protSchemeNo: v }))} placeholder="如：BH-2026-GS021" /></Field>
            <Field label="现场交底确认记录" req full><Area value={af.briefingRecord} onChange={v => setAf(s => ({ ...s, briefingRecord: v }))} rows={3} /></Field>
            <Field label="审批人姓名" full hint={`不得与申报人「${selected.applicantName}」为同一人`}><Input value={af.approverName} onChange={v => setAf(s => ({ ...s, approverName: v }))} placeholder="默认当前登录人" /></Field>
          </>}
          {modalMode === 'guard' && <>
            <Field label="现场旁站监护人" req full><Input value={af.guardianName} onChange={v => setAf(s => ({ ...s, guardianName: v }))} /></Field>
            <Field label="备注" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} /></Field>
          </>}
          {modalMode === 'checkin' && <>
            <Field label="监护人" full><Input value={af.guardianName} onChange={v => setAf(s => ({ ...s, guardianName: v }))} placeholder={selected.guardianName || ''} /></Field>
            <Field label="旁站记录" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} /></Field>
          </>}
          {modalMode === 'accept' && <>
            <div className="biz-full biz-alert biz-warn">当前累计签到：{fmtVal(selected.checkinCount, 0, ' 次')}；沉降超 20mm 系统将硬拦截禁止验收。</div>
            <Field label="完工复测沉降量(mm)" req full><Input type="number" value={af.settlementMm} onChange={v => setAf(s => ({ ...s, settlementMm: v }))} /></Field>
            <Field label="验收备注" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} /></Field>
          </>}
          {modalMode === 'suspend' && <>
            <div className="biz-full biz-alert biz-err">提交后将置为停工红牌状态，并在事务内自动创建巡查执法工单。</div>
            <Field label="责令停工原因" req full><Area value={af.suspendReason} onChange={v => setAf(s => ({ ...s, suspendReason: v }))} rows={3} /></Field>
          </>}
        </div>
      </Modal>
    )}
  </Card>
}

function MisconnPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [verifyRow, setVerifyRow] = useState(null)
  const [rectifyRow, setRectifyRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', districtName: '姑苏区', addressDesc: '', misconnType: 'sewage_to_rain',
    sourceUnit: '', estLeakM3D: '', estCodReduceKgD: '', note: '',
  })
  const [rf, setRf] = useState({ designPlan: '', rectifyUnit: '', note: '' })
  const [vf, setVf] = useState({ waterTestPassed: false, verifierName: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/misconnections', { plantId, status, keyword }), [plantId, status, keyword])
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `雨污混错接排查改造台账_${today()}.csv`,
      ['编号', '行政区', '位置', '类型', '涉事单位', '日错接量(m³/d)', '日削减COD(kg/d)', '通水试验', '状态', '验收人'],
      rows.map(r => [
        r.caseCode, r.districtName, r.addressDesc, MISCONN_TYPE[r.misconnType] || r.misconnType,
        r.sourceUnit, r.estLeakM3D, r.estCodReduceKgD, r.waterTestPassed ? '合格' : '未通过',
        (MISCONN_ST[r.status] || [r.status])[0], r.verifierName || '--',
      ])
    )
  }

  return <Card title="雨污混错接排查溯源与工程改造闭环" icon="drop" sub="须先进入改造中并完成通水/闭水试验合格方可销号" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记混错接</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={status} onChange={setStatus} all="全部状态" options={Object.entries(MISCONN_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="编号/位置/涉事单位" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无雨污混错接记录"
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'caseCode', t: '案件编号', w: 160, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.caseCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'districtName', t: '区域', w: 90 },
        { k: 'addressDesc', t: '位置描述' },
        { k: 'misconnType', t: '类型', w: 96, r: r => <Tag c={r.misconnType === 'illegal_direct' ? 'red' : 'orange'}>{MISCONN_TYPE[r.misconnType] || '--'}</Tag> },
        { k: 'sourceUnit', t: '涉事单位', w: 155 },
        { k: 'estCodReduceKgD', t: 'COD削减(kg/d)', w: 118, num: true, r: r => fmtVal(r.estCodReduceKgD, 1) },
        { k: 'waterTestPassed', t: '通水试验', w: 90, r: r => r.waterTestPassed ? <Tag c="green">合格</Tag> : <Tag c="gray">未验</Tag> },
        { k: 'status', t: '状态', w: 88, r: r => stTag(MISCONN_ST, r.status) },
        { k: 'op', t: '操作', w: 115, fixed: 'right', r: r => (
          <>
            {r.status === 'found' && canWrite && <Btn sm kind="pri" onClick={() => { setRectifyRow(r); setRf({ designPlan: r.designPlan || '', rectifyUnit: r.rectifyUnit || '', note: r.note || '' }) }}>启动改造</Btn>}
            {r.status === 'rectifying' && canAccept && <Btn sm kind="ok" onClick={() => { setVerifyRow(r); setVf({ waterTestPassed: !!r.waterTestPassed, verifierName: '', note: r.note || '' }) }}>验收销号</Btn>}
            {r.status === 'verified' && <span className="biz-muted">{r.verifierName || '--'}</span>}
          </>
        ) },
      ]}
    />

    {createOpen && (
      <Modal title="登记雨污混错接排查记录" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!cf.addressDesc.trim() || !cf.sourceUnit.trim()) return toast.err('位置描述与涉事单位必填')
          run(() => biz.post('/t48-drain-hydro/misconnections', {
            plantId: pickPlantId(cf.plantId, plantId),
            districtName: cf.districtName.trim(),
            addressDesc: cf.addressDesc.trim(),
            misconnType: cf.misconnType,
            sourceUnit: cf.sourceUnit.trim(),
            estLeakM3D: Number(cf.estLeakM3D),
            estCodReduceKgD: Number(cf.estCodReduceKgD),
            note: cf.note.trim(),
          }), '混错接问题已登记').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="混错接类型" req><Select value={cf.misconnType} onChange={v => setCf(s => ({ ...s, misconnType: v }))} options={Object.entries(MISCONN_TYPE).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="行政区"><Input value={cf.districtName} onChange={v => setCf(s => ({ ...s, districtName: v }))} /></Field>
          <Field label="涉事单位" req><Input value={cf.sourceUnit} onChange={v => setCf(s => ({ ...s, sourceUnit: v }))} /></Field>
          <Field label="位置描述" req full><Input value={cf.addressDesc} onChange={v => setCf(s => ({ ...s, addressDesc: v }))} /></Field>
          <Field label="日错接水量(m³/d)"><Input type="number" value={cf.estLeakM3D} onChange={v => setCf(s => ({ ...s, estLeakM3D: v }))} /></Field>
          <Field label="日削减COD(kg/d)"><Input type="number" value={cf.estCodReduceKgD} onChange={v => setCf(s => ({ ...s, estCodReduceKgD: v }))} /></Field>
        </div>
      </Modal>
    )}

    {rectifyRow && (
      <Modal title={`启动改造 · ${rectifyRow.caseCode}`} onClose={() => setRectifyRow(null)} footer={<>
        <Btn onClick={() => setRectifyRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/misconnections/${rectifyRow.id}/start-rectify`, rf), '已启动工程改造').then(r => { if (r) { setRectifyRow(null); q.reload(); onChanged() } })}>确认启动</Btn>
      </>}>
        <div className="biz-form">
          <Field label="改造方案" full><Area value={rf.designPlan} onChange={v => setRf(s => ({ ...s, designPlan: v }))} rows={3} /></Field>
          <Field label="施工改造单位" full><Input value={rf.rectifyUnit} onChange={v => setRf(s => ({ ...s, rectifyUnit: v }))} /></Field>
        </div>
      </Modal>
    )}

    {verifyRow && (
      <Modal title={`混错接销号验收 · ${verifyRow.caseCode}`} onClose={() => setVerifyRow(null)} footer={<>
        <Btn onClick={() => setVerifyRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={() => {
          if (!vf.waterTestPassed) return toast.err('必须勾选通水/闭水试验合格方可销号')
          if (!vf.verifierName.trim()) return toast.err('验收人姓名不能为空')
          run(() => biz.post(`/t48-drain-hydro/misconnections/${verifyRow.id}/verify`, vf), '已完成验收销号').then(r => { if (r) { setVerifyRow(null); q.reload(); onChanged() } })
        }}>确认销号</Btn>
      </>}>
        <div className="biz-form">
          <div className="biz-full">
            <Check checked={vf.waterTestPassed} onChange={v => setVf(s => ({ ...s, waterTestPassed: v }))}>
              已完成通水 / 闭水试验且检测合格（必填硬门禁）
            </Check>
          </div>
          <Field label="验收人姓名" req full><Input value={vf.verifierName} onChange={v => setVf(s => ({ ...s, verifierName: v }))} /></Field>
          <Field label="复核备注" full><Area value={vf.note} onChange={v => setVf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

function StorageRiverPane({ plantId, setPlantId, canWrite, focusId, run, busy, onChanged }) {
  const [kind, setKind] = useState('')
  const [modeRow, setModeRow] = useState(null)
  const [sampleRow, setSampleRow] = useState(null)
  const [mf, setMf] = useState({ storageMode: 'post_drain_flush', currentVolM3: '', flushCompleted: false, note: '' })
  const [sf, setSf] = useState({ transparencyCm: '', doMgL: '', nh3nMgL: '', orpMv: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/storage-rivers', { plantId, recordKind: kind }), [plantId, kind])
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const tanks = rows.filter(r => r.recordKind === 'storage_tank')
  const rivers = rows.filter(r => r.recordKind === 'black_odorous_river')

  const handleExport = () => {
    exportCsv(
      `调蓄池与黑臭水体台账_${today()}.csv`,
      ['编码', '类型', '名称', '有效容积(m³)', '当前蓄水(m³)', '模式', '透明度(cm)', 'DO(mg/L)', '氨氮(mg/L)', 'ORP(mV)', '黑臭等级'],
      rows.map(r => [
        r.recordCode, r.recordKind === 'storage_tank' ? '调蓄池' : '河道断面', r.assetName,
        r.recordKind === 'storage_tank' ? r.designVolM3 : '--',
        r.recordKind === 'storage_tank' ? r.currentVolM3 : '--',
        r.recordKind === 'storage_tank' ? (STORAGE_MODE[r.storageMode] || [r.storageMode])[0] : '--',
        r.recordKind === 'black_odorous_river' ? r.transparencyCm : '--',
        r.recordKind === 'black_odorous_river' ? r.doMgL : '--',
        r.recordKind === 'black_odorous_river' ? r.nh3nMgL : '--',
        r.recordKind === 'black_odorous_river' ? r.orpMv : '--',
        r.recordKind === 'black_odorous_river' ? (BO_GRADE[r.blackOdorGrade] || [r.blackOdorGrade])[0] : '--',
      ])
    )
  }

  return <>
    <FilterBar right={<div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      <Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>
    </div>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={kind} onChange={setKind} all="全部类型" options={[
        { v: 'storage_tank', n: '初期雨水调蓄池' }, { v: 'black_odorous_river', n: '黑臭水体监测断面' },
      ]} />
    </FilterBar>

    {(kind === '' || kind === 'storage_tank') && (
      <Card title="调蓄池三态运行调度台账" icon="layers" sub="严禁跳过雨后抽排冲洗直接切回旱季空池待命；切回待命须余水 ≤ 5%" style={{ marginBottom: 12 }}>
        <Table loading={q.loading} rows={tanks} empty="暂无调蓄池记录"
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          columns={[
            { k: 'recordCode', t: '设施编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.recordCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'assetName', t: '调蓄池名称' },
            { k: 'designVolM3', t: '有效容积(m³)', w: 115, num: true, r: r => fmtVal(r.designVolM3, 0) },
            { k: 'currentVolM3', t: '当前蓄水(m³)', w: 115, num: true, r: r => fmtVal(r.currentVolM3, 0) },
            { k: 'ratio', t: '库容占比', w: 96, num: true, r: r => r.designVolM3 > 0 ? `${fmtN(r.currentVolM3 * 100 / r.designVolM3, 1)}%` : '--' },
            { k: 'flushCompleted', t: '雨后冲洗', w: 90, r: r => r.flushCompleted ? <Tag c="green">已完成</Tag> : <Tag c="orange">未完成</Tag> },
            { k: 'storageMode', t: '当前模式', w: 125, r: r => stTag(STORAGE_MODE, r.storageMode) },
            { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => canWrite ? (
              <Btn sm kind="pri" onClick={() => {
                setModeRow(r)
                setMf({ storageMode: r.storageMode, currentVolM3: String(r.currentVolM3), flushCompleted: !!r.flushCompleted, note: '' })
              }}>切换模式</Btn>
            ) : <span className="biz-muted">--</span> },
          ]}
        />
      </Card>
    )}

    {(kind === '' || kind === 'black_odorous_river') && (
      <Card title="城市黑臭水体长制久清监测评估" icon="wave" sub="透明度 / DO / 氨氮 / ORP 提交后由服务端严格自动分级">
        <Table loading={q.loading} rows={rivers} empty="暂无黑臭水体监测断面"
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          columns={[
            { k: 'recordCode', t: '断面编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.recordCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'assetName', t: '河道监测断面' },
            { k: 'transparencyCm', t: '透明度(cm)', w: 102, num: true, r: r => fmtVal(r.transparencyCm, 1) },
            { k: 'doMgL', t: 'DO(mg/L)', w: 92, num: true, r: r => fmtVal(r.doMgL, 2) },
            { k: 'nh3nMgL', t: '氨氮(mg/L)', w: 100, num: true, r: r => fmtVal(r.nh3nMgL, 2) },
            { k: 'orpMv', t: 'ORP(mV)', w: 92, num: true, r: r => fmtVal(r.orpMv, 0) },
            { k: 'blackOdorGrade', t: '黑臭等级', w: 108, r: r => stTag(BO_GRADE, r.blackOdorGrade) },
            { k: 'sampleDate', t: '采样日期', w: 105, r: r => r.sampleDate || '--' },
            { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => canWrite ? (
              <Btn sm kind="pri" onClick={() => {
                setSampleRow(r)
                setSf({ transparencyCm: String(r.transparencyCm), doMgL: String(r.doMgL), nh3nMgL: String(r.nh3nMgL), orpMv: String(r.orpMv), note: '' })
              }}>录入采样</Btn>
            ) : <span className="biz-muted">--</span> },
          ]}
        />
      </Card>
    )}

    {modeRow && (
      <Modal title={`切换调蓄池模式 · ${modeRow.assetName}`} onClose={() => setModeRow(null)} footer={<>
        <Btn onClick={() => setModeRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          const vol = Number(mf.currentVolM3)
          if (mf.currentVolM3 === '' || !Number.isFinite(vol) || vol < 0) return toast.err('请输入有效当前蓄水量')
          run(() => biz.post(`/t48-drain-hydro/storage-rivers/${modeRow.id}/switch-mode`, {
            storageMode: mf.storageMode,
            currentVolM3: vol,
            flushCompleted: mf.flushCompleted,
            note: mf.note.trim(),
          }), '调蓄池运行模式已更新').then(r => { if (r) { setModeRow(null); q.reload(); onChanged() } })
        }}>确认切换</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          有效容积 {fmtVal(modeRow.designVolM3, 0, ' m³')}；切回空池待命阈值 ≤ {fmtVal(modeRow.designVolM3 * 0.05, 0, ' m³')}（5%）。
        </div>
        <div className="biz-form">
          <Field label="目标运行模式" req><Select value={mf.storageMode} onChange={v => setMf(s => ({ ...s, storageMode: v }))} options={Object.entries(STORAGE_MODE).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="当前蓄水量(m³)" req><Input type="number" value={mf.currentVolM3} onChange={v => setMf(s => ({ ...s, currentVolM3: v }))} /></Field>
          <div className="biz-full"><Check checked={mf.flushCompleted} onChange={v => setMf(s => ({ ...s, flushCompleted: v }))}>雨后清淤与门式冲洗已完成</Check></div>
          <Field label="调度说明" full><Area value={mf.note} onChange={v => setMf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {sampleRow && (
      <Modal title={`河道水质采样评估 · ${sampleRow.assetName}`} onClose={() => setSampleRow(null)} footer={<>
        <Btn onClick={() => setSampleRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (sf.transparencyCm === '' || sf.doMgL === '' || sf.nh3nMgL === '' || sf.orpMv === '') {
            return toast.err('请完整填写四项监测指标')
          }
          run(() => biz.post(`/t48-drain-hydro/storage-rivers/${sampleRow.id}/sample`, {
            transparencyCm: Number(sf.transparencyCm),
            doMgL: Number(sf.doMgL),
            nh3nMgL: Number(sf.nh3nMgL),
            orpMv: Number(sf.orpMv),
            note: sf.note.trim(),
          }), '采样结果已录入并由服务端重新分级').then(r => { if (r) { setSampleRow(null); q.reload(); onChanged() } })
        }}>提交并判定</Btn>
      </>}>
        <div className="biz-form">
          <Field label="透明度(cm)" req><Input type="number" value={sf.transparencyCm} onChange={v => setSf(s => ({ ...s, transparencyCm: v }))} /></Field>
          <Field label="溶解氧 DO(mg/L)" req><Input type="number" value={sf.doMgL} onChange={v => setSf(s => ({ ...s, doMgL: v }))} /></Field>
          <Field label="氨氮 NH3-N(mg/L)" req><Input type="number" value={sf.nh3nMgL} onChange={v => setSf(s => ({ ...s, nh3nMgL: v }))} /></Field>
          <Field label="氧化还原电位 ORP(mV)" req><Input type="number" value={sf.orpMv} onChange={v => setSf(s => ({ ...s, orpMv: v }))} /></Field>
          <Field label="采样说明" full><Area value={sf.note} onChange={v => setSf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </>
}
