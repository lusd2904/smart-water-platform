// T45-04：安全培训考试 / 消防设施点检与一键报修 / 电子围栏与人员定位 SOS 闭环
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Drawer, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check,
  BizChart, fmtN, fmtT, today,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const TRAIN_CATS = ['有限空间', '危化品', '防汛应急', '电气安全', '新员工三级']
const FIRE_TYPES = ['干粉灭火器', '室内消火栓', '可燃气体报警器', '应急照明', '防毒面具']
const SOS_TYPES = [
  { v: 'fence_intrusion', n: '电子围栏越界' },
  { v: 'sos_help', n: '人员一键 SOS' },
  { v: 'stay_timeout', n: '危险区超时滞留' },
]
const SOS_TYPE_NAME = Object.fromEntries(SOS_TYPES.map(x => [x.v, x.n]))

const TRAIN_STATUS = {
  scheduled: ['blue', '待考核'],
  passed: ['green', '已通过'],
  failed: ['red', '待补考'],
}
const FIRE_STATUS = {
  normal: ['green', '正常'],
  overdue: ['orange', '已超期'],
  fault: ['red', '故障待修'],
}
const SOS_STATUS = {
  open: ['red', '未响应'],
  acked: ['orange', '已确认处置中'],
  closed: ['green', '已闭环'],
}

const statusBadge = (dict, code) => {
  const item = dict[code] || ['gray', code || '--']
  return <Tag c={item[0]} dot>{item[1]}</Tag>
}

const numText = v => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : v)

function expireBadge(dateStr) {
  if (!dateStr) return <Tag c="gray">未设定</Tag>
  const now = today()
  if (dateStr < now) return <Tag c="red">已超期</Tag>
  const diffDays = Math.ceil((new Date(dateStr + 'T00:00:00').getTime() - new Date(now + 'T00:00:00').getTime()) / 86400000)
  if (diffDays <= 30) return <Tag c="orange">临期 {diffDays} 天</Tag>
  return <Tag c="green">有效期内</Tag>
}

function defaultExpireNextYear() {
  const d = new Date()
  d.setFullYear(d.getFullYear() + 1)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

export default function SafetyProtectOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('safety.hazard.handle') || can('safety.hazard.accept')
  const canApprove = can('safety.hazard.accept') || can('safety.permit.approve')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'fire' ? 'fire' : rawTab === 'sos' ? 'sos' : 'training'
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t45-safety-doc/overview', { plantId }), [plantId])
  const d = ov.data

  const passRateVal = d?.training?.passRatePct == null ? '--' : fmtN(d.training.passRatePct, 1)
  const fireBad = d?.fire ? (d.fire.overdue ?? 0) + (d.fire.fault ?? 0) : null

  return <>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <div className="biz-stats" style={{ marginBottom: 14 }}>
      <Stat
        k="培训考核通过率"
        v={passRateVal}
        unit={passRateVal === '--' ? '' : '%'}
        icon="users"
        tone="green"
        sub={d?.training ? `通过 ${numText(d.training.passed)} / 待补考 ${numText(d.training.failed)} / 待考 ${numText(d.training.scheduled)}` : '加载中'}
        onClick={() => setQs({ tab: 'training' })}
      />
      <Stat
        k="消防设施正常数"
        v={d?.fire?.normal ?? '--'}
        unit="台套"
        icon="shield"
        tone="blue"
        sub={d?.fire ? `台账总数 ${numText(d.fire.total)}` : '加载中'}
        onClick={() => setQs({ tab: 'fire' })}
      />
      <Stat
        k="消防超期 / 故障"
        v={fireBad == null ? '--' : fireBad}
        unit="台套"
        icon="wrench"
        tone="orange"
        color={fireBad > 0 ? '#d97706' : undefined}
        sub={d?.fire ? `超期 ${numText(d.fire.overdue)} · 故障 ${numText(d.fire.fault)}` : '加载中'}
        onClick={() => setQs({ tab: 'fire' })}
      />
      <Stat
        k="未闭环围栏 / SOS"
        v={d?.sos?.unclosed ?? '--'}
        unit="起"
        icon="alert"
        tone="red"
        color={(d?.sos?.unclosed ?? 0) > 0 ? '#dc2626' : undefined}
        sub={d?.sos ? `未响应 ${numText(d.sos.open)} · 处置中 ${numText(d.sos.acked)}` : '加载中'}
        onClick={() => setQs({ tab: 'sos' })}
      />
    </div>

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'training', n: '安全培训与考核准入', icon: 'users', c: d?.training?.failed },
        { k: 'fire', n: '消防设施点检与一键报修', icon: 'shield', c: fireBad },
        { k: 'sos', n: '电子围栏与人员定位 SOS 闭环', icon: 'alert', c: d?.sos?.unclosed },
      ]}
    />

    {tab === 'training' && (
      <TrainingTab
        plants={plants}
        plantId={plantId}
        setPlantId={setPlantId}
        chartRows={d?.charts?.trainingByCategory || []}
        onChanged={ov.reload}
        canEdit={canEdit}
        canApprove={canApprove}
        focusId={focusId}
      />
    )}
    {tab === 'fire' && (
      <FireTab
        plants={plants}
        plantId={plantId}
        setPlantId={setPlantId}
        onChanged={ov.reload}
        canEdit={canEdit}
        focusId={focusId}
      />
    )}
    {tab === 'sos' && (
      <SosTab
        plants={plants}
        plantId={plantId}
        setPlantId={setPlantId}
        onChanged={ov.reload}
        canEdit={canEdit}
        canApprove={canApprove}
        focusId={focusId}
      />
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1: 安全培训与考核准入

function TrainingTab({ plants, plantId, setPlantId, chartRows, onChanged, canEdit, canApprove, focusId }) {
  const [category, setCategory] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const size = 12
  const st = useLoad(
    () => biz.get('/t45-safety-doc/trainings', { plantId, category, status, kw, page, size }),
    [plantId, category, status, kw, page],
  )
  const [run, busy] = useAct()
  const [createOpen, setCreateOpen] = useState(false)
  const [scoreRow, setScoreRow] = useState(null)

  const [newForm, setNewForm] = useState({
    plantId: '', topic: '', category: '有限空间', traineeName: '', teamName: '', trainDate: today(), passLine: '80', examiner: '',
  })
  const [scoreForm, setScoreForm] = useState({
    examScore: '', passLine: '80', status: '', certNo: '', validUntil: '', issueCert: false, examiner: '',
  })

  const chartOption = useMemo(() => {
    if (!chartRows?.length) return null
    return {
      legend: { data: ['已通过', '待补考', '待考核'], top: 0, right: 12 },
      grid: { left: 42, right: 20, top: 34, bottom: 28 },
      xAxis: { type: 'category', data: chartRows.map(x => x.category) },
      yAxis: { type: 'value', minInterval: 1 },
      series: [
        { name: '已通过', type: 'bar', stack: 't', data: chartRows.map(x => x.passed), itemStyle: { color: '#10b981' }, barMaxWidth: 32 },
        { name: '待补考', type: 'bar', stack: 't', data: chartRows.map(x => x.failed), itemStyle: { color: '#ef4444' }, barMaxWidth: 32 },
        { name: '待考核', type: 'bar', stack: 't', data: chartRows.map(x => x.scheduled), itemStyle: { color: '#1677ff' }, barMaxWidth: 32 },
      ],
    }
  }, [chartRows])

  const openCreate = () => {
    setNewForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      topic: '', category: '有限空间', traineeName: '', teamName: '', trainDate: today(), passLine: '80', examiner: '',
    })
    setCreateOpen(true)
  }

  const openScore = row => {
    setScoreForm({
      examScore: row.status === 'scheduled' ? '' : String(row.examScore ?? ''),
      passLine: String(row.passLine ?? 80),
      status: '',
      certNo: '',
      validUntil: row.validUntil || defaultExpireNextYear(),
      issueCert: false,
      examiner: row.examiner || '',
    })
    setScoreRow(row)
  }

  const submitCreate = async () => {
    const r = await run(() => biz.post('/t45-safety-doc/trainings', {
      plantId: Number(newForm.plantId),
      topic: newForm.topic,
      category: newForm.category,
      traineeName: newForm.traineeName,
      teamName: newForm.teamName,
      trainDate: newForm.trainDate,
      passLine: Number(newForm.passLine || 80),
      examiner: newForm.examiner,
    }), '已新建安全培训记录')
    if (r) {
      setCreateOpen(false)
      st.reload()
      onChanged?.()
    }
  }

  const submitScore = async () => {
    if (!scoreRow) return
    const rawScore = String(scoreForm.examScore).trim()
    const payload = {
      examScore: rawScore === '' ? NaN : Number(rawScore),
      passLine: Number(scoreForm.passLine || scoreRow.passLine || 80),
      status: scoreForm.status,
      certNo: scoreForm.certNo,
      validUntil: scoreForm.validUntil,
      issueCert: scoreForm.issueCert,
      examiner: scoreForm.examiner,
    }
    const r = await run(() => biz.post(`/t45-safety-doc/trainings/${scoreRow.id}/score`, payload), '考核成绩已录入并判定')
    if (r) {
      setScoreRow(null)
      st.reload()
      onChanged?.()
    }
  }

  const doExport = () => {
    const rows = st.data?.list || []
    exportCsv('安全培训考核台账.csv',
      ['培训编号', '厂站', '培训主题', '类别', '参训人员', '班组', '培训日期', '成绩', '合格线', '证书编号', '有效期至', '状态', '考核人'],
      rows.map(r => [
        r.trainCode, r.plantName || r.plantId, r.topic, r.category, r.traineeName, r.teamName,
        r.trainDate, r.status === 'scheduled' ? '--' : r.examScore, r.passLine, r.certNo || '--',
        r.validUntil || '--', TRAIN_STATUS[r.status]?.[1] || r.status, r.examiner || '--',
      ]))
  }

  const columns = [
    { k: 'trainCode', t: '培训编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.trainCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'plantName', t: '厂站', w: 110, r: r => r.plantName || '--' },
    { k: 'topic', t: '培训主题', r: r => <b>{r.topic}</b> },
    { k: 'category', t: '类别', w: 95, r: r => <Tag c="blue">{r.category}</Tag> },
    { k: 'traineeName', t: '参训人员', w: 100 },
    { k: 'teamName', t: '班组', w: 105, r: r => r.teamName || '--' },
    { k: 'trainDate', t: '培训日期', w: 105, r: r => <span style={NUM_STYLE}>{r.trainDate || '--'}</span> },
    {
      k: 'examScore', t: '成绩 / 合格线', w: 120, num: true,
      r: r => <span style={NUM_STYLE}>{r.status === 'scheduled' ? '--' : fmtN(r.examScore, 1)} / {fmtN(r.passLine, 0)}</span>,
    },
    { k: 'certNo', t: '证书编号 / 有效期', w: 170, r: r => r.certNo ? <div style={NUM_STYLE}><div>{r.certNo}</div><div className="biz-muted" style={{ fontSize: 12 }}>至 {r.validUntil || '--'}</div></div> : <span className="biz-muted">--</span> },
    { k: 'status', t: '状态', w: 95, r: r => statusBadge(TRAIN_STATUS, r.status) },
    {
      k: 'op', t: '操作', w: 105, fixed: 'right',
      r: r => canApprove
        ? <Btn sm kind={r.status === 'passed' ? 'soft' : 'pri'} onClick={() => openScore(r)}>{r.status === 'failed' ? '补考录分' : '录入成绩'}</Btn>
        : <span className="biz-muted">只读</span>,
    },
  ]

  return <>
    <Card title="分类考核分布" icon="chart" style={{ marginBottom: 14 }}>
      <BizChart option={chartOption} height={210} />
    </Card>
    <Card title="安全培训与准入考核台账" icon="users" flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn icon="refresh" onClick={() => { st.reload(); onChanged?.() }}>刷新</Btn>
          <Btn onClick={doExport}>导出 CSV</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新建培训</Btn>}
        </>}>
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
          <Select value={category} onChange={v => { setCategory(v); setPage(1) }} all="全部类别" options={TRAIN_CATS} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[{ v: 'scheduled', n: '待考核' }, { v: 'passed', n: '已通过' }, { v: 'failed', n: '待补考' }]} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="主题 / 人员 / 证号" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={sortFocusTop(st.data?.list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading} empty="暂无培训考核记录" />
      <div style={{ padding: '8px 16px 12px' }}>
        <Pager page={page} size={size} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>

    {createOpen && (
      <Modal
        title="新建安全培训考核记录"
        onClose={() => setCreateOpen(false)}
        footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>保存</Btn>
        </>}
      >
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={newForm.plantId} onChange={v => setNewForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} /></Field>
          <Field label="培训类别" req><Select value={newForm.category} onChange={v => setNewForm(x => ({ ...x, category: v }))} options={TRAIN_CATS} /></Field>
          <Field label="培训主题" req full><Input value={newForm.topic} onChange={v => setNewForm(x => ({ ...x, topic: v }))} placeholder="如：有限空间气体检测与救援实操" /></Field>
          <Field label="参训人员" req><Input value={newForm.traineeName} onChange={v => setNewForm(x => ({ ...x, traineeName: v }))} placeholder="姓名" /></Field>
          <Field label="所属班组"><Input value={newForm.teamName} onChange={v => setNewForm(x => ({ ...x, teamName: v }))} placeholder="如：运行一班" /></Field>
          <Field label="培训日期"><Input type="date" value={newForm.trainDate} onChange={v => setNewForm(x => ({ ...x, trainDate: v }))} /></Field>
          <Field label="合格分数线"><Input type="number" value={newForm.passLine} onChange={v => setNewForm(x => ({ ...x, passLine: v }))} /></Field>
          <Field label="主考 / 考核人" full><Input value={newForm.examiner} onChange={v => setNewForm(x => ({ ...x, examiner: v }))} placeholder="默认当前操作人" /></Field>
        </div>
      </Modal>
    )}

    {scoreRow && (
      <Modal
        title={`录入考核成绩 · ${scoreRow.traineeName}`}
        onClose={() => setScoreRow(null)}
        footer={<>
          <Btn onClick={() => setScoreRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitScore}>提交判定</Btn>
        </>}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          服务端硬门禁：成绩低于合格线（默认 80 分）时严禁判定通过或颁证；正常录入低分将自动置为「待补考」并清空证书编号。
        </div>
        <div className="biz-grid2">
          <Field label="考试成绩（0~100）" req><Input type="number" value={scoreForm.examScore} onChange={v => setScoreForm(x => ({ ...x, examScore: v }))} placeholder="如：88" /></Field>
          <Field label="合格分数线"><Input type="number" value={scoreForm.passLine} onChange={v => setScoreForm(x => ({ ...x, passLine: v }))} /></Field>
          <Field label="证书编号（合格自动生成）"><Input value={scoreForm.certNo} onChange={v => setScoreForm(x => ({ ...x, certNo: v }))} placeholder="留空则系统自动签发" /></Field>
          <Field label="证书有效期至"><Input type="date" value={scoreForm.validUntil} onChange={v => setScoreForm(x => ({ ...x, validUntil: v }))} /></Field>
          <Field label="考核人"><Input value={scoreForm.examiner} onChange={v => setScoreForm(x => ({ ...x, examiner: v }))} /></Field>
          <Field label="强制判定选项">
            <Check checked={scoreForm.issueCert} onChange={v => setScoreForm(x => ({ ...x, issueCert: v, status: v ? 'passed' : '' }))}>
              同时申请颁发合格证书
            </Check>
          </Field>
        </div>
      </Modal>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2: 消防设施点检与一键报修

function FireTab({ plants, plantId, setPlantId, onChanged, canEdit, focusId }) {
  const [facType, setFacType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const size = 12
  const st = useLoad(
    () => biz.get('/t45-safety-doc/fire-facilities', { plantId, facType, status, kw, page, size }),
    [plantId, facType, status, kw, page],
  )
  const [run, busy] = useAct()
  const [createOpen, setCreateOpen] = useState(false)
  const [inspectRow, setInspectRow] = useState(null)

  const [newForm, setNewForm] = useState({
    plantId: '', name: '', facType: '干粉灭火器', location: '', expireDate: defaultExpireNextYear(), pressureOk: true,
  })
  const [inspForm, setInspForm] = useState({
    pressureOk: true, faultDesc: '', createWorkOrder: true,
  })

  const openCreate = () => {
    setNewForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      name: '', facType: '干粉灭火器', location: '', expireDate: defaultExpireNextYear(), pressureOk: true,
    })
    setCreateOpen(true)
  }

  const openInspect = row => {
    setInspForm({
      pressureOk: row.pressureOk !== false,
      faultDesc: '',
      createWorkOrder: true,
    })
    setInspectRow(row)
  }

  const submitCreate = async () => {
    const r = await run(() => biz.post('/t45-safety-doc/fire-facilities', {
      plantId: Number(newForm.plantId),
      name: newForm.name,
      facType: newForm.facType,
      location: newForm.location,
      expireDate: newForm.expireDate,
      pressureOk: newForm.pressureOk,
    }), '已新增消防设施台账')
    if (r) {
      setCreateOpen(false)
      st.reload()
      onChanged?.()
    }
  }

  const submitInspect = async () => {
    if (!inspectRow) return
    const r = await run(
      () => biz.post(`/t45-safety-doc/fire-facilities/${inspectRow.id}/inspect`, inspForm),
      '点检结果已保存',
    )
    if (r) {
      setInspectRow(null)
      st.reload()
      onChanged?.()
    }
  }

  const doExport = () => {
    const rows = st.data?.list || []
    exportCsv('消防设施点检台账.csv',
      ['设施编码', '厂站', '名称', '类型', '安装位置', '有效期至', '压力正常', '状态', '最近点检', '关联工单'],
      rows.map(r => [
        r.facCode, r.plantName || r.plantId, r.name, r.facType, r.location, r.expireDate || '--',
        r.pressureOk ? '正常' : '异常', FIRE_STATUS[r.status]?.[1] || r.status, fmtT(r.lastInspectAt), r.workOrderCode || '--',
      ]))
  }

  const columns = [
    { k: 'facCode', t: '设施编码', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.facCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'plantName', t: '厂站', w: 105, r: r => r.plantName || '--' },
    { k: 'name', t: '设施名称', r: r => <b>{r.name}</b> },
    { k: 'facType', t: '类型', w: 120, r: r => <Tag c="purple">{r.facType}</Tag> },
    { k: 'location', t: '安装位置', w: 180 },
    { k: 'expireDate', t: '到期日 / 预警', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}><span style={NUM_STYLE}>{r.expireDate || '--'}</span>{expireBadge(r.expireDate)}</div> },
    { k: 'pressureOk', t: '压力/状态', w: 95, r: r => r.pressureOk ? <Tag c="green">正常</Tag> : <Tag c="red">异常</Tag> },
    { k: 'lastInspectAt', t: '最近点检', w: 145, r: r => <span style={NUM_STYLE}>{fmtT(r.lastInspectAt)}</span> },
    { k: 'workOrderCode', t: '关联维修工单', w: 155, r: r => r.workOrderCode ? <Tag c="orange">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
    { k: 'status', t: '台账状态', w: 100, r: r => statusBadge(FIRE_STATUS, r.status) },
    { k: 'op', t: '操作', w: 96, fixed: 'right', r: r => canEdit ? <Btn sm kind="pri" onClick={() => openInspect(r)}>执行点检</Btn> : <span className="biz-muted">只读</span> },
  ]

  return <>
    <Card title="消防设施与月度点检台账" icon="shield" flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn icon="refresh" onClick={() => { st.reload(); onChanged?.() }}>刷新</Btn>
          <Btn onClick={doExport}>导出 CSV</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新增消防设施</Btn>}
        </>}>
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
          <Select value={facType} onChange={v => { setFacType(v); setPage(1) }} all="全部类型" options={FIRE_TYPES} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[{ v: 'normal', n: '正常' }, { v: 'overdue', n: '已超期' }, { v: 'fault', n: '故障待修' }]} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="名称 / 位置 / 工单号" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={sortFocusTop(st.data?.list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading} empty="暂无消防设施记录" />
      <div style={{ padding: '8px 16px 12px' }}>
        <Pager page={page} size={size} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>

    {createOpen && (
      <Modal
        title="新增消防设施台账"
        onClose={() => setCreateOpen(false)}
        footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>保存</Btn>
        </>}
      >
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={newForm.plantId} onChange={v => setNewForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} /></Field>
          <Field label="设施类型" req><Select value={newForm.facType} onChange={v => setNewForm(x => ({ ...x, facType: v }))} options={FIRE_TYPES} /></Field>
          <Field label="设施名称" req full><Input value={newForm.name} onChange={v => setNewForm(x => ({ ...x, name: v }))} placeholder="如：4kg ABC 干粉灭火器 #08" /></Field>
          <Field label="安装位置" req full><Input value={newForm.location} onChange={v => setNewForm(x => ({ ...x, location: v }))} placeholder="如：综合楼二层西侧楼梯口" /></Field>
          <Field label="有效期至"><Input type="date" value={newForm.expireDate} onChange={v => setNewForm(x => ({ ...x, expireDate: v }))} /></Field>
          <Field label="初始压力状态">
            <Check checked={newForm.pressureOk} onChange={v => setNewForm(x => ({ ...x, pressureOk: v }))}>压力/外观正常</Check>
          </Field>
        </div>
      </Modal>
    )}

    {inspectRow && (
      <Modal
        title={`月度点检 · ${inspectRow.name}`}
        onClose={() => setInspectRow(null)}
        footer={<>
          <Btn onClick={() => setInspectRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitInspect}>提交点检结果</Btn>
        </>}
      >
        <div className="biz-muted" style={{ marginBottom: 10 }}>
          编码：{inspectRow.facCode} · 位置：{inspectRow.location} · 到期日：{inspectRow.expireDate || '--'}
        </div>
        <div className="biz-grid2">
          <Field label="压力 / 状态核查" full>
            <Check checked={inspForm.pressureOk} onChange={v => setInspForm(x => ({ ...x, pressureOk: v }))}>
              压力指示绿区、铅封完好、外观正常
            </Check>
          </Field>
          <Field label="故障 / 缺陷描述（异常时必填）" full>
            <Area rows={3} value={inspForm.faultDesc} onChange={v => setInspForm(x => ({ ...x, faultDesc: v }))} placeholder="如：压力指针跌入红区 / 传感器无响应" />
          </Field>
          <Field label="联动派单" full>
            <Check checked={inspForm.createWorkOrder} onChange={v => setInspForm(x => ({ ...x, createWorkOrder: v }))}>
              点检异常时在事务内自动派发安全维修工单并回写单号
            </Check>
          </Field>
        </div>
      </Modal>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 3: 电子围栏与人员定位 SOS 闭环

function SosTab({ plants, plantId, setPlantId, onChanged, canEdit, canApprove, focusId }) {
  const [eventType, setEventType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const size = 12
  const st = useLoad(
    () => biz.get('/t45-safety-doc/sos-events', { plantId, eventType, status, kw, page, size }),
    [plantId, eventType, status, kw, page],
  )
  const [run, busy] = useAct()
  const [createOpen, setCreateOpen] = useState(false)
  const [closeRow, setCloseRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)

  const [newForm, setNewForm] = useState({
    plantId: '', eventType: 'fence_intrusion', zoneName: '', personName: '', badgeNo: '',
  })
  const [handleNote, setHandleNote] = useState('')

  const openCreate = () => {
    setNewForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      eventType: 'fence_intrusion', zoneName: '', personName: '', badgeNo: '',
    })
    setCreateOpen(true)
  }

  const submitCreate = async () => {
    const r = await run(() => biz.post('/t45-safety-doc/sos-events', {
      plantId: Number(newForm.plantId),
      eventType: newForm.eventType,
      zoneName: newForm.zoneName,
      personName: newForm.personName,
      badgeNo: newForm.badgeNo,
    }), '已登记电子围栏/SOS 告警')
    if (r) {
      setCreateOpen(false)
      st.reload()
      onChanged?.()
    }
  }

  const doAck = async row => {
    const r = await run(() => biz.post(`/t45-safety-doc/sos-events/${row.id}/ack`, {}), '已确认响应告警')
    if (r) {
      st.reload()
      onChanged?.()
    }
  }

  const openClose = row => {
    setHandleNote(row.handleNote || '')
    setCloseRow(row)
  }

  const submitClose = async () => {
    if (!closeRow) return
    const r = await run(() => biz.post(`/t45-safety-doc/sos-events/${closeRow.id}/close`, { handleNote }), '已完成现场处置并闭环')
    if (r) {
      setCloseRow(null)
      st.reload()
      onChanged?.()
    }
  }

  const doExport = () => {
    const rows = st.data?.list || []
    exportCsv('电子围栏与SOS告警台账.csv',
      ['事件编号', '厂站', '告警类型', '区域名称', '涉事人员', '定位工牌', '触发时间', '确认人', '确认时间', '处置说明', '闭环人', '状态'],
      rows.map(r => [
        r.eventCode, r.plantName || r.plantId, SOS_TYPE_NAME[r.eventType] || r.eventType, r.zoneName,
        r.personName, r.badgeNo || '--', fmtT(r.triggeredAt, true), r.ackBy || '--', fmtT(r.ackAt),
        r.handleNote || '--', r.closedBy || '--', SOS_STATUS[r.status]?.[1] || r.status,
      ]))
  }

  const columns = [
    { k: 'eventCode', t: '事件编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.eventCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'plantName', t: '厂站', w: 105, r: r => r.plantName || '--' },
    { k: 'eventType', t: '告警类型', w: 125, r: r => <Tag c={r.eventType === 'sos_help' ? 'red' : r.eventType === 'fence_intrusion' ? 'orange' : 'purple'}>{SOS_TYPE_NAME[r.eventType] || r.eventType}</Tag> },
    { k: 'zoneName', t: '防区 / 区域', r: r => <b>{r.zoneName}</b> },
    { k: 'personName', t: '人员 / 工牌', w: 145, r: r => <div>{r.personName}<div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.badgeNo || '--'}</div></div> },
    { k: 'triggeredAt', t: '触发时间', w: 150, r: r => <span style={NUM_STYLE}>{fmtT(r.triggeredAt)}</span> },
    { k: 'ackBy', t: '确认响应人', w: 135, r: r => r.ackBy ? <div>{r.ackBy}<div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{fmtT(r.ackAt)}</div></div> : <span className="biz-muted">--</span> },
    { k: 'status', t: '状态', w: 120, r: r => statusBadge(SOS_STATUS, r.status) },
    {
      k: 'op', t: '操作', w: 190, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6 }}>
        <Btn sm icon="eye" onClick={() => setDetailRow(r)}>详情</Btn>
        {canEdit && r.status === 'open' && <Btn sm kind="danger" loading={busy} onClick={() => doAck(r)}>确认响应</Btn>}
        {canApprove && r.status === 'acked' && <Btn sm kind="ok" loading={busy} onClick={() => openClose(r)}>处置闭环</Btn>}
      </div>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      电子围栏与人员定位 SOS 闭环硬门禁：必须先经值班人员确认响应（ack），并填写非空现场处置说明后才允许闭环（close）；已闭环事件严禁重复操作。
    </div>
    <Card title="电子围栏越界与人员定位 SOS 告警列表" icon="alert" flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn icon="refresh" onClick={() => { st.reload(); onChanged?.() }}>刷新</Btn>
          <Btn onClick={doExport}>导出 CSV</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>登记告警</Btn>}
        </>}>
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
          <Select value={eventType} onChange={v => { setEventType(v); setPage(1) }} all="全部类型" options={SOS_TYPES} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[{ v: 'open', n: '未响应' }, { v: 'acked', n: '已确认处置中' }, { v: 'closed', n: '已闭环' }]} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="区域 / 人员 / 工牌" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={sortFocusTop(st.data?.list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading} empty="暂无电子围栏或 SOS 告警" />
      <div style={{ padding: '8px 16px 12px' }}>
        <Pager page={page} size={size} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>

    {createOpen && (
      <Modal
        title="登记电子围栏 / SOS 告警事件"
        onClose={() => setCreateOpen(false)}
        footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>登记</Btn>
        </>}
      >
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={newForm.plantId} onChange={v => setNewForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} /></Field>
          <Field label="告警类型" req><Select value={newForm.eventType} onChange={v => setNewForm(x => ({ ...x, eventType: v }))} options={SOS_TYPES} /></Field>
          <Field label="防区 / 区域名称" req full><Input value={newForm.zoneName} onChange={v => setNewForm(x => ({ ...x, zoneName: v }))} placeholder="如：进水泵房深井禁入区" /></Field>
          <Field label="涉事人员" req><Input value={newForm.personName} onChange={v => setNewForm(x => ({ ...x, personName: v }))} placeholder="姓名" /></Field>
          <Field label="定位工牌号"><Input value={newForm.badgeNo} onChange={v => setNewForm(x => ({ ...x, badgeNo: v }))} placeholder="如：UWB-2041" /></Field>
        </div>
      </Modal>
    )}

    {closeRow && (
      <Modal
        title={`现场处置闭环 · ${closeRow.eventCode}`}
        onClose={() => setCloseRow(null)}
        footer={<>
          <Btn onClick={() => setCloseRow(null)}>取消</Btn>
          <Btn kind="ok" loading={busy} onClick={submitClose}>确认闭环</Btn>
        </>}
      >
        <div className="biz-muted" style={{ marginBottom: 10 }}>
          区域：{closeRow.zoneName} · 人员：{closeRow.personName} · 已确认人：{closeRow.ackBy || '--'}
        </div>
        <Field label="现场处置说明" req full>
          <Area rows={4} value={handleNote} onChange={setHandleNote} placeholder="请详细填写现场核查、人员劝离/救援及安全复核情况（必填）" />
        </Field>
      </Modal>
    )}

    {detailRow && (
      <Drawer title={`告警详情 · ${detailRow.eventCode}`} onClose={() => setDetailRow(null)} width={520}>
        <div className="biz-kv">
          <div><span>所属厂站</span><b>{detailRow.plantName || '--'}</b></div>
          <div><span>当前状态</span>{statusBadge(SOS_STATUS, detailRow.status)}</div>
          <div><span>告警类型</span><b>{SOS_TYPE_NAME[detailRow.eventType] || detailRow.eventType}</b></div>
          <div><span>防区 / 区域</span><b>{detailRow.zoneName}</b></div>
          <div><span>涉事人员</span><b>{detailRow.personName}（{detailRow.badgeNo || '--'}）</b></div>
          <div><span>触发时间</span><b style={NUM_STYLE}>{fmtT(detailRow.triggeredAt, true)}</b></div>
          <div><span>确认响应人</span><b>{detailRow.ackBy || '--'}</b></div>
          <div><span>确认时间</span><b style={NUM_STYLE}>{fmtT(detailRow.ackAt, true)}</b></div>
          <div><span>闭环人员</span><b>{detailRow.closedBy || '--'}</b></div>
          <div><span>闭环时间</span><b style={NUM_STYLE}>{fmtT(detailRow.closedAt, true)}</b></div>
        </div>
        <div style={{ marginTop: 16 }}>
          <div className="biz-muted" style={{ marginBottom: 6 }}>现场处置说明</div>
          <div style={{ padding: 12, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0', minHeight: 72 }}>
            {detailRow.handleNote || '尚未填写处置说明'}
          </div>
        </div>
      </Drawer>
    )}
  </>
}
