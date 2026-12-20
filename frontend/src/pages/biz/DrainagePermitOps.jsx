// T41-05 排水户许可、隔油池清掏、信用执法与入河排口查测溯治。
// 许可签发后的户档状态、排口销号门禁均由服务端事务判定，页面展示接口结果与拦截原因。
import React, { useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn, Field, Input, Select,
  Drawer, FilterBar, Pager, PlantSelect, Steps, fmtN, fmtT, today,
} from './kit'

const VALID_TABS = ['permit', 'grease', 'enf', 'outfall']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const BIZ = { new: '新办', renew: '延续', change: '变更', cancel: '注销' }
const PERMIT_ST = {
  submitted: ['待受理', 'orange'], reviewing: ['审批中', 'blue'], approved: ['已签发', 'green'],
  rejected: ['已驳回', 'red'], cancelled: ['已作废', 'gray'],
}
const GREASE_ST = { normal: ['正常', 'green'], due_soon: ['即将到期', 'orange'], overdue: ['已超期', 'red'] }
const ENF_ST = { issued: ['已立案', 'orange'], rectifying: ['整改中', 'blue'], verified: ['已核查', 'purple'], closed: ['已结案', 'green'] }
const OUT_ST = {
  checking: ['待查', 'gray'], measuring: ['待测', 'blue'], tracing: ['待溯', 'purple'],
  governing: ['待治 / 待销号', 'orange'], closed: ['已销号', 'green'],
}
const OUT_STEPS = [
  { k: 'check', n: '查', flag: 'stepCheck', note: 'checkNote', at: 'checkAt' },
  { k: 'measure', n: '测', flag: 'stepMeasure', note: 'measureNote', at: 'measureAt' },
  { k: 'trace', n: '溯', flag: 'stepTrace', note: 'traceNote', at: 'traceAt' },
  { k: 'govern', n: '治', flag: 'stepGovern', note: 'governNote', at: 'governAt' },
]

function stTag(map, key) {
  const x = map[key] || ['--', 'gray']
  return <Tag c={x[1]}>{x[0]}</Tag>
}
function numText(v, n) {
  return fmtN(v, n == null ? 2 : n)
}
function stepIndex(row) {
  if (!row || row.status === 'closed') return 4
  const i = OUT_STEPS.findIndex(s => !row[s.flag])
  return i < 0 ? 4 : i
}

export default function DrainagePermitOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('archive.household.edit') || can('safety.hazard.accept')
  const [get, set] = useQS()
  const tabParam = get('tab')
  const tab = VALID_TABS.includes(tabParam) ? tabParam : 'permit'
  const focusId = Number(get('id')) || null
  const [plantId, setPlantId] = useState('')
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
    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'permit', n: '排水户许可办理与台账同步', icon: 'file' },
      { k: 'grease', n: '重点餐饮/工业隔油池清掏', icon: 'drop' },
      { k: 'enf', n: '信用扣分与违法执法', icon: 'shield' },
      { k: 'outfall', n: '入河排口查测溯治销号', icon: 'wave' },
    ]} />
    {tab === 'permit' && <PermitPane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />}
    {tab === 'grease' && <GreasePane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />}
    {tab === 'enf' && <EnfPane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />}
    {tab === 'outfall' && <OutfallPane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />}
  </div>
}

function HouseSelect({ plantId, value, onChange }) {
  const refs = useLoad(() => biz.get('/t41-drainage/refs', { plantId }), [plantId])
  const rows = refs.data?.households || []
  return <Select value={value} onChange={onChange} all="请选择排水户" options={rows.map(h => ({
    v: String(h.id), n: `${h.name} · ${h.industry || '未分类'} · 许可${h.permit || '未办'}`,
  }))} />
}

function PermitPane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [focus, setFocus] = useState(null)
  const q = useLoad(() => biz.get('/t41-drainage/permits', { plantId, page, size: 10 }), [plantId, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null
  return <>
    <Card title="排水户许可办理" sub="签发写入排水户档案的许可状态与有效期；注销则置为注销并清空有效期" icon="file" ext={
      canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>提交申请</Btn> : null
    }>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      </FilterBar>
      <div style={{ margin: '8px 0' }}><Stat k="许可申请" v={numText(total, 0)} icon="file" tone="blue" /></div>
      {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        onRow={setFocus} empty="还没有排水许可申请" columns={[
        { k: 'permitNo', t: '许可证编号', w: 200, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.permitNo}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'householdName', t: '排水户' },
        { k: 'bizType', t: '业务', w: 72, r: r => BIZ[r.bizType] || r.bizType },
        { k: 'drainCategory', t: '排水类别', w: 100 },
        { k: 'maxFlowTpd', t: '日排水量 t/d', w: 120, num: true, r: r => numText(r.maxFlowTpd, 2) },
        { k: 'expireAt', t: '有效期', w: 120, r: r => r.expireAt ? fmtT(r.expireAt).slice(0, 10) : '--' },
        { k: 'status', t: '状态', w: 88, r: r => stTag(PERMIT_ST, r.status) },
        { k: 'approver', t: '审批人', w: 90 },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
    {creating && canEdit && <PermitCreate plantId={plantId} onClose={() => setCreating(false)} onDone={() => { setCreating(false); q.reload() }} />}
    {focus && <PermitDecide row={focus} canEdit={canEdit} onClose={() => setFocus(null)} onDone={() => { setFocus(null); q.reload() }} />}
  </>
}

function PermitCreate({ plantId, onClose, onDone }) {
  const [householdId, setHouseholdId] = useState('')
  const [bizType, setBizType] = useState('new')
  const [drainCategory, setDrainCategory] = useState('生活污水')
  const [maxFlow, setMaxFlow] = useState('')
  const [expireAt, setExpireAt] = useState('')
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!householdId) throw new Error('请选择排水户')
    if (!drainCategory.trim()) throw new Error('请填写排水类别')
    const body = { householdId: Number(householdId), bizType, drainCategory: drainCategory.trim() }
    if (plantId) body.plantId = Number(plantId)
    if (bizType !== 'cancel') {
      if (maxFlow.trim() === '' || Number.isNaN(Number(maxFlow)) || Number(maxFlow) <= 0) throw new Error('请填写大于 0 的日排水量')
      if (!expireAt) throw new Error('请填写许可有效期')
      body.maxFlowTpd = Number(maxFlow)
      body.expireAt = expireAt
    }
    await biz.post('/t41-drainage/permits', body)
    onDone()
  }, '申请已提交')
  return <Drawer title="提交排水许可" onClose={onClose} width={520} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}>
    <div className="biz-form">
      <Field label="排水户" req full><HouseSelect plantId={plantId} value={householdId} onChange={setHouseholdId} /></Field>
      <Field label="业务类型" req>
        <Select value={bizType} onChange={setBizType} options={[{ v: 'new', n: '新办' }, { v: 'renew', n: '延续' }, { v: 'change', n: '变更' }, { v: 'cancel', n: '注销' }]} />
      </Field>
      <Field label="排水类别" req><Input value={drainCategory} onChange={setDrainCategory} /></Field>
      {bizType !== 'cancel' && <>
        <Field label="日排水量 t/d" req><Input value={maxFlow} onChange={setMaxFlow} placeholder="大于 0" /></Field>
        <Field label="有效期至" req><Input type="date" value={expireAt} onChange={setExpireAt} /></Field>
      </>}
    </div>
  </Drawer>
}

function PermitDecide({ row, canEdit, onClose, onDone }) {
  const [run, busy] = useAct()
  const [synced, setSynced] = useState(null)
  const act = status => run(async () => {
    const r = await biz.post('/t41-drainage/permits/' + row.id + '/decide', { status })
    if (r.household) setSynced(r.household)
    else onDone()
  }, status === 'approved' ? '已签发并同步排水户档案' : '状态已更新')
  return <Drawer title={row.permitNo} sub={row.householdName} onClose={onClose} width={480} footer={<Btn onClick={synced ? onDone : onClose}>关闭</Btn>}>
    <div style={{ marginBottom: 12 }}>{stTag(PERMIT_ST, row.status)} <span className="biz-muted">{BIZ[row.bizType]} · {row.drainCategory}</span></div>
    {canEdit && row.status === 'submitted' && <div style={{ display: 'flex', gap: 8 }}>
      <Btn kind="pri" loading={busy} onClick={() => act('reviewing')}>受理</Btn>
      <Btn kind="danger" loading={busy} onClick={() => act('rejected')}>驳回</Btn>
    </div>}
    {canEdit && row.status === 'reviewing' && <div style={{ display: 'flex', gap: 8 }}>
      <Btn kind="pri" loading={busy} onClick={() => act('approved')}>签发并同步户档</Btn>
      <Btn kind="danger" loading={busy} onClick={() => act('rejected')}>驳回</Btn>
    </div>}
    {!canEdit && <div className="biz-muted">当前账号为只读权限</div>}
    {synced && <div className="biz-alert" style={{ marginTop: 12 }}>
      户档已更新：许可状态 {synced.permit || '--'}，有效期 {synced.permitTo ? fmtT(synced.permitTo).slice(0, 10) : '已清空'}
    </div>}
  </Drawer>
}

function GreasePane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [clean, setClean] = useState(null)
  const q = useLoad(() => biz.get('/t41-drainage/grease', { plantId, page, size: 10 }), [plantId, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null
  const overdue = list.filter(r => r.status === 'overdue').length
  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="隔油池台账" v={numText(total, 0)} icon="drop" tone="aqua" />
      <Stat k="本页超期" v={q.data ? String(overdue) : '--'} icon="alert" tone="red" />
    </div>
    <Card title="隔油池清掏" sub="按下次清掏日区分正常、即将到期和超期" icon="drop" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>登记隔油池</Btn> : null}>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      </FilterBar>
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有隔油池台账" columns={[
        { k: 'householdName', t: '排水户', r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.householdName}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'capacityM3', t: '容积 m³', w: 100, num: true, r: r => numText(r.capacityM3, 2) },
        { k: 'lastCleanAt', t: '上次清掏', w: 140, r: r => fmtT(r.lastCleanAt) },
        { k: 'nextCleanAt', t: '下次清掏', w: 140, r: r => fmtT(r.nextCleanAt) },
        { k: 'cleanVendor', t: '清掏单位' },
        { k: 'sludgeKg', t: '污泥 kg', w: 90, num: true, r: r => numText(r.sludgeKg, 1) },
        { k: 'status', t: '状态', w: 100, r: r => stTag(GREASE_ST, r.status) },
        { k: 'op', t: '操作', w: 90, r: r => canEdit ? <Btn sm kind="pri" onClick={() => setClean(r)}>登记清掏</Btn> : <span className="biz-muted">只读</span> },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
    {creating && canEdit && <GreaseCreate plantId={plantId} onClose={() => setCreating(false)} onDone={() => { setCreating(false); q.reload() }} />}
    {clean && canEdit && <GreaseClean row={clean} onClose={() => setClean(null)} onDone={() => { setClean(null); q.reload() }} />}
  </>
}

function GreaseCreate({ plantId, onClose, onDone }) {
  const [householdId, setHouseholdId] = useState('')
  const [capacity, setCapacity] = useState('')
  const [nextCleanAt, setNextCleanAt] = useState('')
  const [vendor, setVendor] = useState('')
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!householdId) throw new Error('请选择排水户')
    if (capacity.trim() === '' || Number(capacity) <= 0) throw new Error('请填写大于 0 的容积')
    const body = { householdId: Number(householdId), capacityM3: Number(capacity), cleanVendor: vendor }
    if (plantId) body.plantId = Number(plantId)
    if (nextCleanAt) body.nextCleanAt = nextCleanAt
    await biz.post('/t41-drainage/grease', body)
    onDone()
  }, '隔油池已登记')
  return <Drawer title="登记隔油池" onClose={onClose} width={480} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="排水户" req full><HouseSelect plantId={plantId} value={householdId} onChange={setHouseholdId} /></Field>
      <Field label="容积 m³" req><Input value={capacity} onChange={setCapacity} /></Field>
      <Field label="下次清掏"><Input type="date" value={nextCleanAt} onChange={setNextCleanAt} /></Field>
      <Field label="清掏单位" full><Input value={vendor} onChange={setVendor} /></Field>
    </div>
  </Drawer>
}

function GreaseClean({ row, onClose, onDone }) {
  const [cleanAt, setCleanAt] = useState(today())
  const [nextCleanAt, setNextCleanAt] = useState('')
  const [vendor, setVendor] = useState(row.cleanVendor || '')
  const [sludge, setSludge] = useState('')
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!nextCleanAt) throw new Error('请填写下次清掏日期')
    if (sludge.trim() === '' || Number.isNaN(Number(sludge)) || Number(sludge) < 0) throw new Error('请填写本次污泥量')
    await biz.post('/t41-drainage/grease/' + row.id + '/clean', {
      cleanAt, nextCleanAt, cleanVendor: vendor, sludgeKg: Number(sludge),
    })
    onDone()
  }, '清掏已登记')
  return <Drawer title={'清掏 · ' + row.householdName} onClose={onClose} width={460} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="本次清掏"><Input type="date" value={cleanAt} onChange={setCleanAt} /></Field>
      <Field label="下次清掏" req><Input type="date" value={nextCleanAt} onChange={setNextCleanAt} /></Field>
      <Field label="清掏单位"><Input value={vendor} onChange={setVendor} /></Field>
      <Field label="污泥 kg" req><Input value={sludge} onChange={setSludge} /></Field>
    </div>
  </Drawer>
}

function EnfPane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const q = useLoad(() => biz.get('/t41-drainage/enforcements', { plantId, page, size: 10 }), [plantId, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null
  const [run] = useAct()
  const move = (row, status) => run(async () => {
    await biz.put('/t41-drainage/enforcements/' + row.id, { status })
    q.reload()
  }, '执法状态已更新')
  return <>
    <Card title="信用扣分与违法执法" sub="立案、整改、核查、结案" icon="shield" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>立案</Btn> : null}>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      </FilterBar>
      <div style={{ margin: '8px 0' }}><Stat k="执法案件" v={numText(total, 0)} icon="shield" tone="orange" /></div>
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有执法案件" columns={[
        { k: 'caseNo', t: '案件编号', w: 200, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.caseNo}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'householdName', t: '排水户' },
        { k: 'violationType', t: '违法类型' },
        { k: 'deductPoints', t: '扣分', w: 70, num: true, r: r => numText(r.deductPoints, 0) },
        { k: 'fineYuan', t: '罚款 元', w: 100, num: true, r: r => numText(r.fineYuan, 0) },
        { k: 'deadlineAt', t: '整改期限', w: 120, r: r => r.deadlineAt ? fmtT(r.deadlineAt).slice(0, 10) : '--' },
        { k: 'status', t: '状态', w: 88, r: r => stTag(ENF_ST, r.status) },
        { k: 'op', t: '操作', w: 120, r: r => !canEdit ? <span className="biz-muted">只读</span> : <span>
          {r.status === 'issued' && <Btn sm onClick={() => move(r, 'rectifying')}>转整改</Btn>}
          {r.status === 'rectifying' && <Btn sm onClick={() => move(r, 'verified')}>核查</Btn>}
          {r.status === 'verified' && <Btn sm kind="ok" onClick={() => move(r, 'closed')}>结案</Btn>}
        </span> },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
    {creating && canEdit && <EnfCreate plantId={plantId} onClose={() => setCreating(false)} onDone={() => { setCreating(false); q.reload() }} />}
  </>
}

function EnfCreate({ plantId, onClose, onDone }) {
  const [householdId, setHouseholdId] = useState('')
  const [violationType, setViolationType] = useState('')
  const [points, setPoints] = useState('')
  const [fine, setFine] = useState('')
  const [deadlineAt, setDeadlineAt] = useState('')
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!householdId) throw new Error('请选择排水户')
    if (!violationType.trim()) throw new Error('请填写违法类型')
    if (points.trim() === '' || Number(points) < 0 || fine.trim() === '' || Number(fine) < 0) throw new Error('请填写扣分和罚款，不能为负')
    const body = {
      householdId: Number(householdId), violationType: violationType.trim(),
      deductPoints: Number(points), fineYuan: Number(fine),
    }
    if (plantId) body.plantId = Number(plantId)
    if (deadlineAt) body.deadlineAt = deadlineAt
    await biz.post('/t41-drainage/enforcements', body)
    onDone()
  }, '案件已立案')
  return <Drawer title="排水违法立案" onClose={onClose} width={480} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>立案</Btn></>}>
    <div className="biz-form">
      <Field label="排水户" req full><HouseSelect plantId={plantId} value={householdId} onChange={setHouseholdId} /></Field>
      <Field label="违法类型" req full><Input value={violationType} onChange={setViolationType} placeholder="如超标排放、无证排水" /></Field>
      <Field label="信用扣分" req><Input value={points} onChange={setPoints} /></Field>
      <Field label="罚款 元" req><Input value={fine} onChange={setFine} /></Field>
      <Field label="整改期限"><Input type="date" value={deadlineAt} onChange={setDeadlineAt} /></Field>
    </div>
  </Drawer>
}

function OutfallPane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [focus, setFocus] = useState(null)
  const q = useLoad(() => biz.get('/t41-drainage/outfalls', { plantId, page, size: 10 }), [plantId, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null
  const closed = list.filter(r => r.status === 'closed').length
  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="排口整治" v={numText(total, 0)} icon="wave" tone="blue" />
      <Stat k="本页已销号" v={q.data ? String(closed) : '--'} icon="check" tone="green" />
    </div>
    <Card title="入河排口查测溯治" sub="四步结论齐全才能销号，缺任一步会被服务端拒绝" icon="wave" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>登记排口</Btn> : null}>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      </FilterBar>
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        onRow={setFocus} empty="还没有入河排口整治记录" columns={[
        { k: 'outfallCode', t: '排口编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.outfallCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'outfallName', t: '名称' },
        { k: 'riverName', t: '河道', w: 120 },
        { k: 'steps', t: '查测溯治', w: 220, r: r => <span>{OUT_STEPS.map(s => <Tag key={s.k} c={r[s.flag] ? 'green' : 'gray'}>{r[s.flag] ? '✓' : '○'}{s.n}</Tag>)}</span> },
        { k: 'status', t: '状态', w: 120, r: r => stTag(OUT_ST, r.status) },
        { k: 'closedAt', t: '销号时间', w: 140, r: r => fmtT(r.closedAt) },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
    {creating && canEdit && <OutfallCreate plantId={plantId} onClose={() => setCreating(false)} onDone={() => { setCreating(false); q.reload() }} />}
    {focus && <OutfallDetail row={focus} canEdit={canEdit} onClose={() => setFocus(null)} onChanged={q.reload} />}
  </>
}

function OutfallCreate({ plantId, onClose, onDone }) {
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [river, setRiver] = useState('')
  const [pid, setPid] = useState(plantId)
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!pid) throw new Error('请选择厂站')
    if (!code.trim() || !name.trim() || !river.trim()) throw new Error('请填写排口编号、名称和河道')
    await biz.post('/t41-drainage/outfalls', { plantId: Number(pid), outfallCode: code.trim(), outfallName: name.trim(), riverName: river.trim() })
    onDone()
  }, '排口已登记')
  return <Drawer title="登记入河排口" onClose={onClose} width={480} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req full><PlantSelect value={pid} onChange={setPid} all={false} /></Field>
      <Field label="排口编号" req><Input value={code} onChange={setCode} /></Field>
      <Field label="排口名称" req><Input value={name} onChange={setName} /></Field>
      <Field label="河道" req full><Input value={river} onChange={setRiver} /></Field>
    </div>
  </Drawer>
}

function OutfallDetail({ row, canEdit, onClose, onChanged }) {
  const [cur, setCur] = useState(row)
  const [note, setNote] = useState('')
  const [doneAt, setDoneAt] = useState(today())
  const [run, busy] = useAct()
  const next = OUT_STEPS.find(s => !cur[s.flag])
  const reloadOne = async () => {
    const page = await biz.get('/t41-drainage/outfalls', { plantId: String(cur.plantId), size: 50 })
    const found = (page.list || []).find(x => x.id === cur.id)
    if (found) setCur(found)
    onChanged()
  }
  const pushStep = () => run(async () => {
    if (!next) return
    if (!note.trim()) throw new Error('请填写本步结论')
    if (!doneAt) throw new Error('请填写本步完成时间')
    const saved = await biz.put('/t41-drainage/outfalls/' + cur.id, { step: next.k, note: note.trim(), doneAt })
    setCur(saved)
    setNote('')
    onChanged()
  }, next ? next.n + '已完成' : '已完成')
  const closeCase = () => run(async () => {
    const saved = await biz.post('/t41-drainage/outfalls/' + cur.id + '/close', {})
    setCur(saved)
    onChanged()
  }, '排口已销号')
  return <Drawer title={cur.outfallName} sub={`${cur.outfallCode} · ${cur.riverName}`} onClose={onClose} width={640} footer={<>
    <Btn onClick={onClose}>关闭</Btn>
    {canEdit && cur.status !== 'closed' && <Btn kind="ok" loading={busy} onClick={closeCase}>销号</Btn>}
  </>}>
    <div style={{ marginBottom: 8 }}>{stTag(OUT_ST, cur.status)}</div>
    <Steps items={OUT_STEPS.map(s => ({ n: s.n, sub: cur[s.flag] ? '已完成' : '未完成' }))} cur={stepIndex(cur)} finished={cur.status === 'closed'} />
    <div style={{ marginTop: 12 }}>
      {OUT_STEPS.map(s => <div key={s.k} style={{ display: 'flex', gap: 8, alignItems: 'flex-start', marginBottom: 8 }}>
        <Tag c={cur[s.flag] ? 'green' : 'gray'}>{cur[s.flag] ? '已勾' : '未勾'}{s.n}</Tag>
        <div>
          <div>{cur[s.note] || '尚无结论'}</div>
          <div className="biz-muted" style={{ fontSize: 12 }}>{fmtT(cur[s.at])}</div>
        </div>
      </div>)}
    </div>
    {canEdit && cur.status !== 'closed' && next && <div className="biz-form" style={{ marginTop: 8 }}>
      <Field label={'填写「' + next.n + '」的结论'} req full>
        <Input value={note} onChange={setNote} placeholder="本步排查或治理结论" />
      </Field>
      <Field label="完成时间" req><Input type="date" value={doneAt} onChange={setDoneAt} /></Field>
      <Field label=" ">
        <Btn kind="pri" loading={busy} onClick={pushStep}>完成本步</Btn>
        <Btn sm onClick={reloadOne}>刷新</Btn>
      </Field>
    </div>}
    {cur.status !== 'closed' && !next && <div className="biz-alert">四步均已勾选。若结论或时间为空，销号仍会被拒绝。</div>}
  </Drawer>
}
