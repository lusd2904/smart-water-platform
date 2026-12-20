// 八大高危作业票办理：签发、复工、关票的硬门禁由服务端判定，页面只展示倒计时和 400 原因。
import React, { useEffect, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager,
  Drawer, Modal, Field, Input, Area, Select, PlantSelect, Check, fmtT, fmtN,
} from './kit'

const PERMIT_TYPES = [
  { v: 'confined_space', n: '受限空间' },
  { v: 'hot_work', n: '动火作业' },
  { v: 'height', n: '高处作业' },
  { v: 'hoist', n: '吊装作业' },
  { v: 'temp_elec', n: '临时用电' },
  { v: 'blind_plate', n: '盲板抽堵' },
  { v: 'excavation', n: '动土作业' },
  { v: 'road_break', n: '断路作业' },
]
const TYPE_NAME = Object.fromEntries(PERMIT_TYPES.map(item => [item.v, item.n]))
const STATUS = {
  draft: ['gray', '草稿'],
  gas_checked: ['blue', '已测气'],
  approved: ['purple', '已签发'],
  working: ['orange', '作业中'],
  suspended: ['red', '已暂停'],
  closed: ['green', '已关闭'],
  rejected: ['gray', '已驳回'],
}
const CERT_STATUS = { valid: ['green', '有效'], expiring: ['orange', '即将到期'], expired: ['red', '已过期'] }
const GAS_PHASES = [
  { v: 'pre_approve', n: '签发前检测' },
  { v: 'periodic', n: '作业中复测' },
  { v: 'resume', n: '复工重测' },
  { v: 'close', n: '关票检测' },
]
const PHASE_NAME = Object.fromEntries(GAS_PHASES.map(item => [item.v, item.n]))
const TABS = [
  { k: 'permits', n: '高危作业票办理与硬门禁监控', icon: 'shield' },
  { k: 'gas', n: '气体检测历史与现场复测', icon: 'activity' },
  { k: 'certs', n: '特种作业持证台账', icon: 'users' },
  { k: 'legacy', n: '历史作业票归档', icon: 'folder' },
]
const LEGACY_STATUS_COLOR = { 待审批: 'orange', 作业中: 'blue', 已关闭: 'gray', 已完成: 'green', 已作废: 'red' }
const LEGACY_SRC_OPTS = [
  { v: 'plant', n: '厂站有限空间票 (ww_confined_permits)' },
  { v: 'group', n: '集团高危作业票 (safety_permits)' },
]

const needsGas = type => type === 'confined_space' || type === 'hot_work'
const statusTag = status => {
  const item = STATUS[status] || ['gray', status || '未知']
  return <Tag c={item[0]}>{item[1]}</Tag>
}
const certTag = status => {
  const item = CERT_STATUS[status] || ['gray', status || '未知']
  return <Tag c={item[0]}>{item[1]}</Tag>
}
const levelTag = level => {
  if (level === 'ok') return <Tag c="green">窗口内</Tag>
  if (level === 'warn') return <Tag c="orange">即将超时</Tag>
  if (level === 'bad') return <Tag c="red">已失效</Tag>
  return <Tag c="gray">不强制</Tag>
}
function countText(value) {
  if (value == null || value === '') return '--'
  return value
}
function certIdList(raw) {
  if (Array.isArray(raw)) return raw.map(Number).filter(id => Number.isFinite(id) && id > 0)
  if (typeof raw !== 'string' || raw.trim() === '') return []
  try {
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed.map(Number).filter(id => Number.isFinite(id) && id > 0) : []
  } catch {
    return []
  }
}
function pad2(n) { return String(n).padStart(2, '0') }
function fmtRemain(ms) {
  if (ms == null || !Number.isFinite(ms)) return '尚未测气'
  if (ms <= 0) return '已超时'
  const total = Math.floor(ms / 1000)
  return `${Math.floor(total / 60)} 分 ${pad2(total % 60)} 秒`
}
function remainMs(at, minutes, now) {
  if (!at) return null
  const stamp = new Date(at).getTime()
  if (!Number.isFinite(stamp)) return null
  return minutes * 60 * 1000 - (now - stamp)
}
function parseMeasured(form) {
  const out = {}
  for (const key of ['o2Pct', 'lelPct', 'h2sPpm', 'coPpm']) {
    const text = String(form[key] ?? '').trim()
    if (text === '') return null
    const value = Number(text)
    if (!Number.isFinite(value)) return null
    out[key] = value
  }
  return out
}
function defaultPhase(status) {
  if (status === 'working') return 'periodic'
  if (status === 'suspended') return 'resume'
  if (status === 'approved') return 'close'
  return 'pre_approve'
}

export default function HsePermitsOps({ sub }) {
  const [qs, setQs] = useQS()
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('safety.hazard.handle') || can('safety.hazard.accept') || can('report.daily.edit')
  const canApprove = can('safety.permit.approve') || can('safety.hazard.accept')
  const validTabs = ['permits', 'gas', 'certs', 'legacy']
  const fallbackTab = validTabs.includes(sub) ? sub : 'permits'
  const qTab = qs('tab')
  const tab = validTabs.includes(qTab) ? qTab : fallbackTab
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tick, setTick] = useState(0)
  const reload = () => setTick(n => n + 1)
  useEffect(() => {
    if (plantId === '' && plants.length > 0) setPlantId(String(plants[0].id))
  }, [plants, plantId])
  const clearFocus = () => setQs({ id: '' })
  return <>
    <Tabs value={tab} onChange={k => setQs({ tab: k, id: '' })} items={TABS} />
    <div className="biz-alert">
      受限空间、动火作业按 GB 30871 服务端硬门禁：氧 19.5%～23.5%，可燃气体 &lt; 10%LEL，硫化氢 &lt; 10ppm，一氧化碳 &lt; 24ppm。签发须有 30 分钟内合格测气，作业中断超过 60 分钟须重测，关票或继续作业距上次合格测气不得超过 120 分钟。合格与否不接受页面传入。
    </div>
    {focusId && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <span>已通过深链定位到记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
        <Btn sm onClick={clearFocus}>清除定位</Btn>
      </div>
    )}
    {tab === 'permits' && <PermitBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'gas' && <GasBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} canApprove={canApprove} />}
    {tab === 'certs' && <CertBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} focusId={focusId} />}
    {tab === 'legacy' && <LegacyPermitBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canApprove={canApprove} focusId={focusId} />}
  </>
}

function PermitBoard({ plantId, setPlantId, plants, tick, reload, canEdit, canApprove, focusId }) {
  const [status, setStatus] = useState('')
  const [permitType, setPermitType] = useState('')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [openId, setOpenId] = useState(null)
  const [creating, setCreating] = useState(false)
  const summary = useLoad(() => biz.get('/t41-hse/summary', { plantId }), [plantId, tick])
  const list = useLoad(() => biz.get('/t41-hse/permits', { plantId, status, permitType, keyword, page, size: 20 }), [plantId, status, permitType, keyword, page, tick])
  const s = summary.data
  const pick = patch => { setPage(1); if (patch.status != null) setStatus(patch.status); if (patch.permitType != null) setPermitType(patch.permitType) }
  return <>
    <div className="biz-stats">
      <Stat k="作业票" v={countText(s?.total)} onClick={() => pick({ status: '' })} />
      <Stat k="草稿 / 已测气" v={s ? `${countText(s.byStatus?.draft)} / ${countText(s.byStatus?.gas_checked)}` : '--'} onClick={() => pick({ status: 'draft' })} />
      <Stat k="30 分钟内可签发" v={countText(s?.issueReady)} tone="green" />
      <Stat k="复测已超 120 分钟" v={countText(s?.retestDue)} color={s?.retestDue ? '#dc2626' : undefined} tone={s?.retestDue ? 'red' : 'blue'} />
      <Stat k="作业中" v={countText(s?.byStatus?.working)} onClick={() => pick({ status: 'working' })} />
      <Stat k="已暂停" v={countText(s?.byStatus?.suspended)} onClick={() => pick({ status: 'suspended' })} />
    </div>
    <Card title="作业票台账" icon="file" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>新建作业票</Btn> : null}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={value => { setPlantId(value); setPage(1) }} all="全部可见厂站" plants={plants} />
        <Select value={permitType} onChange={value => { setPermitType(value); setPage(1) }} all="全部类型" options={PERMIT_TYPES} />
        <Select value={status} onChange={value => { setStatus(value); setPage(1) }} all="全部状态" options={Object.entries(STATUS).map(([v, item]) => ({ v, n: item[1] }))} />
        <Input value={keyword} onChange={setKeyword} placeholder="票号 / 作业名称 / 人员" style={{ width: 220 }} />
        <Btn sm icon="search" onClick={() => setPage(1)}>查询</Btn>
      </div>
      {list.loading && !list.data ? <Loading st={list} /> : <Table
        rows={list.data?.list || []}
        selected={focusId}
        loading={list.loading}
        empty="当前筛选下没有作业票"
        onRow={row => setOpenId(row.id)}
        columns={[
          { k: 'code', t: '票号', w: 160 },
          { k: 'type', t: '类型', w: 110, r: row => TYPE_NAME[row.permitType] || row.permitTypeName || row.permitType },
          { k: 'title', t: '作业名称' },
          { k: 'workArea', t: '作业地点', w: 140 },
          { k: 'applicant', t: '申请人', w: 100 },
          { k: 'guardian', t: '监护人', w: 100 },
          { k: 'status', t: '状态', w: 90, r: row => statusTag(row.status) },
          { k: 'issue', t: '签发窗', w: 90, r: row => row.needsGas ? levelTag(row.issueLevel) : <Tag c="gray">不强制</Tag> },
          { k: 'retest', t: '复测窗', w: 90, r: row => row.needsGas ? levelTag(row.retestLevel) : <Tag c="gray">不强制</Tag> },
        ]}
      />}
      <Pager page={page} size={20} total={list.data?.total} onChange={setPage} />
    </Card>
    {creating && canEdit && <PermitEditor plantId={plantId} plants={plants} onClose={() => setCreating(false)} onSaved={() => { setCreating(false); reload() }} />}
    {openId && <PermitDrawer id={openId} tick={tick} onClose={() => setOpenId(null)} onChanged={reload} canEdit={canEdit} canApprove={canApprove} />}
  </>
}

function PermitEditor({ plantId, plants, onClose, onSaved }) {
  const [form, setForm] = useState({
    plantId: plantId || '', permitType: 'confined_space', title: '', workArea: '', applicant: '', guardian: '', certIds: [],
  })
  const [run, busy] = useAct()
  const certs = useLoad(() => biz.get('/t41-hse/certs', { plantId: form.plantId, size: 200 }), [form.plantId])
  const set = (key, value) => setForm(prev => ({ ...prev, [key]: value }))
  const toggleCert = (id, on) => setForm(prev => ({
    ...prev,
    certIds: on ? [...prev.certIds, id] : prev.certIds.filter(item => item !== id),
  }))
  const save = () => run(async () => {
    if (!form.plantId || !form.title.trim() || !form.applicant.trim()) {
      throw new Error('请选择厂站并填写作业名称、申请人')
    }
    return biz.post('/t41-hse/permits', {
      plantId: Number(form.plantId),
      permitType: form.permitType,
      title: form.title.trim(),
      workArea: form.workArea.trim(),
      applicant: form.applicant.trim(),
      guardian: form.guardian.trim(),
      workerCertIds: form.certIds,
    })
  }, '作业票已创建').then(row => { if (row) onSaved(row) })
  return <Modal title="新建高危作业票" onClose={onClose} width={720} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存草稿</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect value={form.plantId} onChange={value => set('plantId', value)} all={false} plants={plants} /></Field>
      <Field label="作业类型" req><Select value={form.permitType} onChange={value => set('permitType', value)} options={PERMIT_TYPES} /></Field>
      <Field label="作业名称" req><Input value={form.title} onChange={value => set('title', value)} /></Field>
      <Field label="作业地点"><Input value={form.workArea} onChange={value => set('workArea', value)} /></Field>
      <Field label="申请人" req><Input value={form.applicant} onChange={value => set('applicant', value)} /></Field>
      <Field label="监护人"><Input value={form.guardian} onChange={value => set('guardian', value)} /></Field>
      <Field label="关联持证人员" full hint="受限空间和动火签发时，所关联证书均不能过期。">
        {(certs.data?.list || []).length === 0
          ? <div className="biz-muted">该厂站还没有持证记录，可先到「特种作业持证台账」登记。</div>
          : (certs.data.list).map(cert => <Check key={cert.id} checked={form.certIds.includes(cert.id)} onChange={on => toggleCert(cert.id, on)}>
            {cert.personName} · {cert.certType} · {cert.certNo} · {CERT_STATUS[cert.status]?.[1] || cert.status} · 到期 {fmtT(cert.expireAt).slice(0, 10)}
          </Check>)}
      </Field>
    </div>
  </Modal>
}

function PermitDrawer({ id, tick, onClose, onChanged, embedded, canEdit, canApprove }) {
  const [run, busy] = useAct()
  const detail = useLoad(() => biz.get(`/t41-hse/permits/${id}`), [id, tick])
  const gases = useLoad(() => biz.get('/t41-hse/gas-logs', { permitId: id, size: 50 }), [id, tick])
  const permit = detail.data
  const [gas, setGas] = useState(null)
  const [summary, setSummary] = useState('')
  useEffect(() => {
    if (!permit) return
    setGas({ o2Pct: '', lelPct: '', h2sPpm: '', coPpm: '', phase: defaultPhase(permit.status), remark: '' })
  }, [permit?.id, permit?.status])
  // 门禁不通过时，useAct 用 toast.err 展示服务端 400 原因。
  const act = (suffix, body, okMsg) => run(() => biz.post(`/t41-hse/permits/${id}${suffix}`, body || {}), okMsg).then(row => {
    if (row) onChanged()
  })
  const submitGas = () => run(async () => {
    const measured = parseMeasured(gas || {})
    if (!measured) {
      throw new Error('请完整填写氧气、可燃气体、硫化氢、一氧化碳四项实测值，缺测不能提交')
    }
    return biz.post(`/t41-hse/permits/${id}/gas`, { ...measured, phase: gas.phase, remark: gas.remark })
  }, '气体检测已记录').then(row => { if (row) onChanged() })
  const actions = permit?.actions || []
  const footer = <>
    {!embedded && <Btn onClick={onClose}>关闭</Btn>}
    {canApprove && actions.includes('approve') && <Btn kind="pri" loading={busy} onClick={() => act('/approve', {}, '已签发')}>审批签发</Btn>}
    {canApprove && actions.includes('start') && <Btn kind="pri" loading={busy} onClick={() => act('/start', {}, '已开工')}>开工</Btn>}
    {canApprove && actions.includes('suspend') && <Btn kind="danger" loading={busy} onClick={() => act('/suspend', {}, '已暂停')}>暂停</Btn>}
    {canApprove && actions.includes('resume') && <Btn kind="pri" loading={busy} onClick={() => act('/resume', {}, '已复工')}>复工</Btn>}
    {canApprove && actions.includes('reject') && <Btn loading={busy} onClick={() => act('/reject', {}, '已驳回')}>驳回</Btn>}
    {canApprove && actions.includes('close') && <Btn kind="ok" loading={busy} onClick={() => act('/close', { closeSummary: summary }, '已关票')}>关票</Btn>}
  </>
  const title = permit ? `${permit.code} · ${permit.title}` : '作业票'
  const sub = permit ? `${TYPE_NAME[permit.permitType] || permit.permitTypeName || ''} · ${permit.plantName || ''}` : ''
  const body = detail.loading && !permit ? <Loading st={detail} /> : permit && <>
    <div className="biz-bar" style={{ marginBottom: 12 }}>{statusTag(permit.status)}{permit.needsGas ? levelTag(permit.issueLevel) : null}<span className="biz-muted">申请人 {permit.applicant || '--'} · 监护人 {permit.guardian || '--'} · 审批人 {permit.approvedBy || '--'}</span></div>
    <GasClock permit={permit} />
    <div className="biz-form" style={{ marginTop: 12 }}>
      <Field label="作业地点"><div>{permit.workArea || '--'}</div></Field>
      <Field label="上次测气"><div>{permit.lastGasAt ? fmtT(permit.lastGasAt, true) : '尚未测气'}</div></Field>
      <Field label="上次结论"><div>{permit.lastGasAt ? (permit.lastGasPass ? '合格' : '不合格') : '无检测记录'}</div></Field>
      <Field label="关联证书"><div>{certIdList(permit.workerCertIds).length ? certIdList(permit.workerCertIds).join('、') : '未关联'}</div></Field>
    </div>
    {canEdit && actions.includes('gas') && gas && <Card title="录入四合一气体" icon="activity" style={{ marginTop: 12 }}>
      <div className="biz-form biz-three">
        <Field label="氧气 %" req><Input value={gas.o2Pct} onChange={value => setGas(prev => ({ ...prev, o2Pct: value }))} placeholder="19.5～23.5" /></Field>
        <Field label="可燃气体 %LEL" req><Input value={gas.lelPct} onChange={value => setGas(prev => ({ ...prev, lelPct: value }))} placeholder="须小于 10" /></Field>
        <Field label="硫化氢 ppm" req><Input value={gas.h2sPpm} onChange={value => setGas(prev => ({ ...prev, h2sPpm: value }))} placeholder="须小于 10" /></Field>
        <Field label="一氧化碳 ppm" req><Input value={gas.coPpm} onChange={value => setGas(prev => ({ ...prev, coPpm: value }))} placeholder="须小于 24" /></Field>
        <Field label="检测阶段"><Select value={gas.phase} onChange={value => setGas(prev => ({ ...prev, phase: value }))} options={GAS_PHASES} /></Field>
        <Field label="备注"><Input value={gas.remark} onChange={value => setGas(prev => ({ ...prev, remark: value }))} /></Field>
      </div>
      <div style={{ marginTop: 8 }}><Btn kind="pri" loading={busy} onClick={submitGas}>提交实测</Btn></div>
    </Card>}
    {canApprove && actions.includes('close') && <Field label="关票说明" full><Area value={summary} onChange={setSummary} placeholder="现场恢复、人员撤出和工器具清点情况" /></Field>}
    <Card title="气体检测历史" icon="clock" style={{ marginTop: 12 }}>
      <Table rows={gases.data?.list || []} loading={gases.loading} empty="还没有气体检测记录" columns={[
        { k: 'measuredAt', t: '测气时间', w: 160, r: row => fmtT(row.measuredAt, true) },
        { k: 'phase', t: '阶段', w: 110, r: row => PHASE_NAME[row.phase] || row.phase },
        { k: 'o2Pct', t: '氧 %', num: true, r: row => row.o2Pct },
        { k: 'lelPct', t: 'LEL %', num: true, r: row => row.lelPct },
        { k: 'h2sPpm', t: 'H₂S ppm', num: true, r: row => row.h2sPpm },
        { k: 'coPpm', t: 'CO ppm', num: true, r: row => row.coPpm },
        { k: 'passed', t: '结论', w: 80, r: row => row.passed ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag> },
        { k: 'tester', t: '检测人', w: 90 },
      ]} />
    </Card>
  </>
  if (embedded) return <Card title={title} icon="activity" sub={sub || '选择作业票后录入复测'} ext={footer}>{body}</Card>
  return <Drawer title={title} sub={sub} onClose={onClose} width={760} footer={footer}>{body}</Drawer>
}

function GasClock({ permit }) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  if (!permit?.needsGas) return <div className="biz-alert">本类型不强制连续测气。若作业暂停超过 60 分钟，复工前仍须补测合格气体。</div>
  const issue = remainMs(permit.lastGasAt, 30, now)
  const retest = remainMs(permit.lastGasAt, 120, now)
  const bad = !permit.lastGasAt || !permit.lastGasPass || (issue != null && issue <= 0)
  const warn = !bad && issue != null && issue < 10 * 60 * 1000
  const cls = bad ? 'biz-alert biz-err' : warn ? 'biz-alert biz-warn' : 'biz-alert'
  return <div className={cls}>
    {!permit.lastGasAt && '尚未录入气体检测，不能签发受限空间或动火作业票。'}
    {permit.lastGasAt && !permit.lastGasPass && `最近一次测气不合格（${fmtT(permit.lastGasAt, true)}），不能作为签发、复工或关票依据。`}
    {permit.lastGasAt && permit.lastGasPass && <>
      <div>签发窗口（30 分钟）：{fmtRemain(issue)}</div>
      <div>复测窗口（120 分钟）：{fmtRemain(retest)}{retest != null && retest <= 0 ? '，须补测合格后才能关票或继续作业。' : ''}</div>
    </>}
  </div>
}

function GasBoard({ plantId, setPlantId, plants, tick, reload, canEdit, canApprove }) {
  const [permitId, setPermitId] = useState('')
  const permits = useLoad(() => biz.get('/t41-hse/permits', { plantId, size: 100 }), [plantId, tick])
  const rows = permits.data?.list || []
  useEffect(() => {
    if (!permits.data) return
    if (rows.some(row => String(row.id) === String(permitId))) return
    setPermitId(rows.length > 0 ? String(rows[0].id) : '')
  }, [permits.data, permitId, rows])
  return <>
    <Card title="选择作业票后查看检测历史并补测" icon="activity" ext={<PlantSelect value={plantId} onChange={setPlantId} all="全部可见厂站" plants={plants} />}>
      <Select value={permitId} onChange={setPermitId} all="请选择作业票" options={rows.map(row => ({ v: String(row.id), n: `${row.code} · ${row.title}` }))} style={{ minWidth: 360 }} />
    </Card>
    {permitId ? <PermitDrawer embedded id={permitId} tick={tick} onChanged={reload} canEdit={canEdit} canApprove={canApprove} /> : <div className="biz-muted">请选择一张作业票查看气体检测历史。</div>}
  </>
}

function CertBoard({ plantId, setPlantId, plants, tick, reload, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [editing, setEditing] = useState(null)
  const list = useLoad(() => biz.get('/t41-hse/certs', { plantId, status, page, size: 20 }), [plantId, status, page, tick])
  return <>
    <Card title="特种作业与监护人持证" icon="users" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setEditing({ plantId })}>登记证书</Btn> : null}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={value => { setPlantId(value); setPage(1) }} all="全部可见厂站" plants={plants} />
        <Select value={status} onChange={value => { setStatus(value); setPage(1) }} all="全部状态" options={[{ v: 'valid', n: '有效' }, { v: 'expiring', n: '即将到期' }, { v: 'expired', n: '已过期' }]} />
      </div>
      <Table rows={list.data?.list || []} selected={focusId} loading={list.loading} empty="还没有持证记录" onRow={canEdit ? row => setEditing(row) : undefined} columns={[
        { k: 'personName', t: '姓名', w: 120 },
        { k: 'certType', t: '证书类型', w: 140 },
        { k: 'certNo', t: '证书编号', w: 180 },
        { k: 'expireAt', t: '到期时间', w: 140, r: row => fmtT(row.expireAt).slice(0, 10) },
        { k: 'status', t: '状态', w: 100, r: row => certTag(row.status) },
      ]} />
      <Pager page={page} size={20} total={list.data?.total} onChange={setPage} />
    </Card>
    {editing && canEdit && <CertEditor row={editing} plants={plants} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); reload() }} />}
  </>
}

function LegacyPermitBoard({ plantId, setPlantId, plants, tick, reload, canApprove, focusId }) {
  const [src, setSrc] = useState('plant')
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()
  const st = useLoad(
    () => biz.get('/safety/permits', { src, plantId, status, keyword, page, size: 20 }),
    [src, plantId, status, keyword, page, tick],
  )
  const d = st.data
  const byStatus = d?.byStatus || {}
  const actLegacy = (row, action, okMsg) => run(
    () => biz.post(`/safety/permits/${row.id}/${action}`, { src: row.src || src }),
    okMsg,
  ).then(res => { if (res) { setDetail(null); st.reload(); reload() } })
  const statusOpts = src === 'plant'
    ? ['待审批', '作业中', '已关闭']
    : ['待审批', '作业中', '已完成', '已作废']
  return <>
    <div className="biz-stats">
      <Stat k="历史作业票总数" v={d?.total ?? '--'} unit="张" icon="folder" tone="blue" onClick={() => { setStatus(''); setPage(1) }} />
      <Stat k="待审批" v={d ? (byStatus['待审批'] ?? 0) : '--'} unit="张" icon="clock" tone="orange" onClick={() => { setStatus('待审批'); setPage(1) }} />
      <Stat k="作业中" v={d ? (byStatus['作业中'] ?? 0) : '--'} unit="张" icon="activity" tone="blue" onClick={() => { setStatus('作业中'); setPage(1) }} />
      <Stat k={src === 'plant' ? '已关闭' : '已完成 / 已作废'} v={d ? (src === 'plant' ? (byStatus['已关闭'] ?? 0) : `${byStatus['已完成'] ?? 0} / ${byStatus['已作废'] ?? 0}`) : '--'} unit="张" icon="checkCircle" tone="green" />
    </div>
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    <Card
      flush
      title="历史作业票归档（原有限空间与集团危险作业票）"
      sub="数据来源：GET /api/biz/safety/permits（与八大高危作业票同页收口）"
      icon="folder"
      ext={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}
    >
      <div className="biz-bar biz-filter">
        <Select value={src} onChange={v => { setSrc(v); setStatus(''); setPage(1) }} options={LEGACY_SRC_OPTS} style={{ minWidth: 260 }} />
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} all="全部可见厂站" plants={plants} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={statusOpts} />
        <Input value={keyword} onChange={v => { setKeyword(v); setPage(1) }} placeholder="票号 / 地点 / 作业人 / 监护人" style={{ width: 220 }} />
      </div>
      {st.loading && !d ? <Loading st={st} /> : (
        <Table
          rows={d?.list || []}
          selected={focusId}
          loading={st.loading}
          empty="当前筛选下无历史作业票"
          onRow={setDetail}
          columns={[
            { k: 'code', t: '票号', w: 160, r: r => <b>{r.code || '--'}</b> },
            { k: 'plantName', t: '厂站', w: 120, r: r => r.plantName || '--' },
            { k: 'kind', t: '作业类别', w: 110, r: r => r.workType || r.kind || '--' },
            { k: 'location', t: '作业地点', w: 150, r: r => r.location || '--' },
            { k: 'leader', t: '申请/负责人', w: 100, r: r => r.leader || '--' },
            { k: 'guardian', t: '监护人', w: 90, r: r => r.guardian || '--' },
            {
              k: 'gas', t: '气体检测 (O₂/H₂S/CH₄)', w: 185,
              r: r => (
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', fontSize: 12 }}>
                  <span>{r.o2 == null ? '--' : fmtN(r.o2, 1)}% / {r.h2s == null ? '--' : fmtN(r.h2s, 1)} / {r.ch4 == null ? '--' : fmtN(r.ch4, 1)}</span>
                  {r.confined && <Tag c={r.gasOk ? 'green' : 'red'}>{r.gasOk ? '合格' : '超限'}</Tag>}
                </div>
              ),
            },
            { k: 'startAt', t: '作业开始', w: 150, r: r => fmtT(r.startAt) },
            { k: 'status', t: '状态', w: 88, r: r => <Tag c={LEGACY_STATUS_COLOR[r.status] || 'gray'} dot>{r.status || '--'}</Tag> },
            {
              k: 'op', t: '操作', w: 170, fixed: 'right',
              r: r => (
                <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                  <Btn sm kind="link" onClick={() => setDetail(r)}>详情</Btn>
                  {canApprove && (r.actions || []).includes('approve') && (
                    <Btn sm kind="pri" disabled={busy} onClick={() => actLegacy(r, 'approve', '历史作业票已审批通过')}>审批</Btn>
                  )}
                  {canApprove && ((r.actions || []).includes('close') || (r.actions || []).includes('void')) && (
                    <Btn sm kind="ok" disabled={busy} onClick={() => actLegacy(r, 'close', '历史作业票已关闭')}>关闭</Btn>
                  )}
                </div>
              ),
            },
          ]}
        />
      )}
      <Pager page={page} size={20} total={d?.total} onChange={setPage} />
    </Card>
    {detail && (
      <Drawer
        title={`历史作业票 · ${detail.code || '--'}`}
        sub={`${detail.plantName || '--'} · ${detail.workType || detail.kind || '--'}`}
        onClose={() => setDetail(null)}
        width={620}
        footer={<>
          <Btn onClick={() => setDetail(null)}>关闭</Btn>
          {canApprove && (detail.actions || []).includes('approve') && (
            <Btn kind="pri" loading={busy} onClick={() => actLegacy(detail, 'approve', '历史作业票已审批通过')}>审批</Btn>
          )}
          {canApprove && ((detail.actions || []).includes('close') || (detail.actions || []).includes('void')) && (
            <Btn kind="ok" loading={busy} onClick={() => actLegacy(detail, 'close', '历史作业票已关闭')}>关闭/作废</Btn>
          )}
        </>}
      >
        <dl className="biz-desc">
          <div><dt>状态</dt><dd><Tag c={LEGACY_STATUS_COLOR[detail.status] || 'gray'}>{detail.status || '--'}</Tag></dd></div>
          <div><dt>来源台账</dt><dd>{detail.src === 'group' ? '集团高危作业票' : '厂站有限空间票'}</dd></div>
          <div><dt>作业地点</dt><dd>{detail.location || '--'}</dd></div>
          <div><dt>作业人数</dt><dd>{detail.workers ?? '--'}</dd></div>
          <div><dt>申请/负责人</dt><dd>{detail.leader || '--'}</dd></div>
          <div><dt>监护人</dt><dd>{detail.guardian || '--'}</dd></div>
          <div><dt>审批人</dt><dd>{detail.approver || '--'}</dd></div>
          <div><dt>气体结论</dt><dd>{detail.confined ? (detail.gasOk ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag>) : '非受限空间'}</dd></div>
          <div><dt>O₂ / H₂S</dt><dd>{detail.o2 ?? '--'}% / {detail.h2s ?? '--'} ppm</dd></div>
          <div><dt>CH₄ / CO</dt><dd>{detail.ch4 ?? '--'} %LEL / {detail.co ?? '--'} ppm</dd></div>
          <div><dt>开始时间</dt><dd>{fmtT(detail.startAt)}</dd></div>
          <div><dt>结束时间</dt><dd>{fmtT(detail.endAt)}</dd></div>
        </dl>
      </Drawer>
    )}
  </>
}

function CertEditor({ row, plants, onClose, onSaved }) {
  const [form, setForm] = useState({
    plantId: String(row.plantId || ''),
    personName: row.personName || '',
    certType: row.certType || '',
    certNo: row.certNo || '',
    expireAt: row.expireAt ? String(row.expireAt).slice(0, 10) : '',
  })
  const [run, busy] = useAct()
  const set = (key, value) => setForm(prev => ({ ...prev, [key]: value }))
  const save = () => run(async () => {
    if (!form.plantId || !form.personName.trim() || !form.certType.trim() || !form.certNo.trim() || !form.expireAt) {
      throw new Error('请完整填写姓名、证书类型、证书编号和到期日期')
    }
    const body = { plantId: Number(form.plantId), personName: form.personName.trim(), certType: form.certType.trim(), certNo: form.certNo.trim(), expireAt: form.expireAt }
    if (row.id) return biz.put(`/t41-hse/certs/${row.id}`, body)
    return biz.post('/t41-hse/certs', body)
  }, '证书已保存').then(saved => { if (saved) onSaved(saved) })
  return <Modal title={row.id ? '更新持证信息' : '登记持证信息'} onClose={onClose} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect value={form.plantId} onChange={value => set('plantId', value)} all={false} plants={plants} /></Field>
      <Field label="姓名" req><Input value={form.personName} onChange={value => set('personName', value)} /></Field>
      <Field label="证书类型" req><Input value={form.certType} onChange={value => set('certType', value)} placeholder="如受限空间、动火、监护" /></Field>
      <Field label="证书编号" req><Input value={form.certNo} onChange={value => set('certNo', value)} /></Field>
      <Field label="到期日期" req><Input type="date" value={form.expireAt} onChange={value => set('expireAt', value)} /></Field>
    </div>
  </Modal>
}
