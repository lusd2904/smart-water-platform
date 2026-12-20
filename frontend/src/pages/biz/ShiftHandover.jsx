// 生产电子交接班、工艺调整 24 小时追踪和环保异常专报。工况数字只展示服务端快照，缺测不补 0。
import React, { useEffect, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager,
  Drawer, Modal, Field, Input, Area, Select, PlantSelect, fmtT, today,
} from './kit'

const VALID_TABS = ['handover', 'adjust', 'env']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const TABS = [
  { k: 'handover', n: '电子交接班与工况快照', icon: 'clipboard' },
  { k: 'adjust', n: '工艺调整 24h 效果追踪', icon: 'activity' },
  { k: 'env', n: '环保异常专报', icon: 'leaf' },
]
const SHIFTS = ['早班', '中班', '晚班']
const HANDOVER_STATUS = { pending: ['orange', '待确认'], confirmed: ['green', '已确认'] }
const ADJUST_STATUS = { issued: ['blue', '已下达'], tracking: ['orange', '追踪中'], verified: ['green', '已核验'] }
const ENV_STATUS = { draft: ['gray', '草稿'], reported: ['orange', '已上报'], closed: ['green', '已闭环'] }
const VERDICTS = [{ v: '有效', n: '有效' }, { v: '偏差', n: '偏差' }, { v: '无效', n: '无效' }]

function countText(value) {
  if (value == null || value === '') return '暂无台账'
  return String(value)
}
function tagOf(dict, status) {
  const item = dict[status] || ['gray', status || '未知']
  return <Tag c={item[0]}>{item[1]}</Tag>
}
function hoursSince(value) {
  if (!value) return null
  const ms = Date.now() - new Date(value).getTime()
  if (!Number.isFinite(ms)) return null
  return Math.floor(ms / 3600000)
}
function parseRequiredNumber(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const value = Number(text)
  if (!Number.isFinite(value)) throw new Error(`${label}不是有效数值`)
  return value
}

export default function ShiftHandover({ sub }) {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('safety.hazard.handle') || can('safety.hazard.accept') || can('report.daily.edit')
  const [get, set] = useQS()
  const tabParam = get('tab')
  const fallback = sub === 'adjust' ? 'adjust' : sub === 'env' ? 'env' : 'handover'
  const tab = VALID_TABS.includes(tabParam) ? tabParam : fallback
  const focusId = Number(get('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tick, setTick] = useState(0)
  const reload = () => setTick(n => n + 1)
  useEffect(() => {
    if (plantId === '' && plants.length > 0) setPlantId(String(plants[0].id))
  }, [plants, plantId])
  return <>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <Tabs value={tab} onChange={k => set({ tab: k })} items={TABS} />
    {tab === 'handover' && <HandoverBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} focusId={focusId} />}
    {tab === 'adjust' && <AdjustBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} focusId={focusId} />}
    {tab === 'env' && <EnvBoard plantId={plantId} setPlantId={setPlantId} plants={plants} tick={tick} reload={reload} canEdit={canEdit} focusId={focusId} />}
  </>
}

function HandoverBoard({ plantId, setPlantId, plants, tick, reload, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [openId, setOpenId] = useState(null)
  const preview = useLoad(() => plantId ? biz.get('/t41-ops/snapshot', { plantId }) : Promise.resolve(null), [plantId, tick])
  const list = useLoad(() => biz.get('/t41-ops/handovers', { plantId, page, size: 20 }), [plantId, page, tick])
  const snap = preview.data?.snapshot
  const carry = preview.data?.carryover
  return <>
    <div className="biz-bar biz-filter"><PlantSelect value={plantId} onChange={value => { setPlantId(value); setPage(1) }} all={false} plants={plants} /></div>
    <div className="biz-stats">
      <Stat k="未关闭告警" v={countText(snap?.alarmOpen)} tone={snap?.alarmOpen ? 'red' : 'blue'} />
      <Stat k="在办工单" v={countText(snap?.workOrderOpen)} />
      <Stat k="在线设备" v={snap ? `${countText(snap.deviceOnline)} / ${countText(snap.deviceTotal)}` : '暂无台账'} />
      <Stat k="核心指标" v={snap ? (snap.metrics || []).length : '--'} sub={snap?.takenAt ? `快照 ${fmtT(snap.takenAt, true)}` : '尚未抓取'} />
    </div>
    <Card title="当前厂站实时工况" icon="activity" sub="新建交班时由服务端抓取，页面不补缺测">
      {preview.loading && !preview.data ? <Loading st={preview} /> : <SnapshotBody snapshot={snap} carryover={carry} />}
      {canEdit && <div style={{ marginTop: 12 }}><Btn kind="pri" icon="plus" disabled={!plantId} onClick={() => setCreating(true)}>按此工况新建交班</Btn></div>}
    </Card>
    <Card title="交接班记录" icon="clipboard">
      <Table rows={sortFocusTop(list.data?.list || [], focusId)} loading={list.loading}
        rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有交接班记录" onRow={row => setOpenId(row.id)} columns={[
        { k: 'shiftDate', t: '日期', w: 170, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.shiftDate}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
        { k: 'shiftName', t: '班次', w: 80 },
        { k: 'handoverFrom', t: '交班人', w: 120 },
        { k: 'handoverTo', t: '接班人', w: 120 },
        { k: 'status', t: '状态', w: 90, r: row => tagOf(HANDOVER_STATUS, row.status) },
        { k: 'confirmedAt', t: '确认时间', w: 160, r: row => row.confirmedAt ? fmtT(row.confirmedAt, true) : '--' },
      ]} />
      <Pager page={page} size={20} total={list.data?.total} onChange={setPage} />
    </Card>
    {creating && canEdit && <HandoverEditor plantId={plantId} preview={preview.data} onClose={() => setCreating(false)} onSaved={() => { setCreating(false); reload() }} />}
    {openId && <HandoverDrawer id={openId} tick={tick} canEdit={canEdit} onClose={() => setOpenId(null)} onChanged={reload} />}
  </>
}

function SnapshotBody({ snapshot, carryover }) {
  if (!snapshot) return <div className="biz-muted">选择厂站后展示服务端工况快照。</div>
  const metrics = snapshot.metrics || []
  return <>
    <Table rows={metrics} empty="暂无核心工艺指标，未用 0 代替缺测" columns={[
      { k: 'name', t: '指标', w: 160 },
      { k: 'value', t: '最新值', num: true, r: row => `${row.value} ${row.unit || ''}` },
      { k: 'at', t: '时间', w: 170, r: row => fmtT(row.at, true) },
    ]} />
    <div style={{ marginTop: 12 }} className="biz-muted">上一班未闭环事项</div>
    {carryover == null ? <div className="biz-muted">暂无滚存记录</div> : carryover.length === 0 ? <div className="biz-muted">当前没有未闭环遗留事项。</div> : <ul>{carryover.map((item, index) => <li key={`${item.kind || 'item'}-${item.refId || index}`}>{item.title}</li>)}</ul>}
  </>
}

function HandoverEditor({ plantId, preview, onClose, onSaved }) {
  const [form, setForm] = useState({ shiftDate: today(), shiftName: '早班', handoverFrom: '', handoverTo: '', keyEvents: '' })
  const [run, busy] = useAct()
  const set = (key, value) => setForm(prev => ({ ...prev, [key]: value }))
  const same = form.handoverFrom.trim() !== '' && form.handoverFrom.trim() === form.handoverTo.trim()
  const save = () => run(async () => {
    if (!form.handoverFrom.trim() || !form.handoverTo.trim()) {
      throw new Error('请填写交班人和接班人')
    }
    return biz.post('/t41-ops/handovers', { plantId: Number(plantId), ...form, handoverFrom: form.handoverFrom.trim(), handoverTo: form.handoverTo.trim() })
  }, '交接班已创建，工况快照已保存').then(row => { if (row) onSaved(row) })
  return <Modal title="新建电子交接班" onClose={onClose} width={760} dirty
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>生成交班记录</Btn></>}>
    {same && <div className="biz-alert biz-warn">交班人与接班人当前为同一人。记录可以先保存，接班确认时服务端会拒绝。</div>}
    <div className="biz-form">
      <Field label="交接日期" req><Input type="date" value={form.shiftDate} onChange={value => set('shiftDate', value)} /></Field>
      <Field label="班次" req><Select value={form.shiftName} onChange={value => set('shiftName', value)} options={SHIFTS} /></Field>
      <Field label="交班人" req><Input value={form.handoverFrom} onChange={value => set('handoverFrom', value)} /></Field>
      <Field label="接班人" req><Input value={form.handoverTo} onChange={value => set('handoverTo', value)} /></Field>
      <Field label="当班要事" full><Area value={form.keyEvents} onChange={value => set('keyEvents', value)} placeholder="工艺、设备、安全和未完成事项" /></Field>
    </div>
    <Card title="即将写入的工况快照" icon="activity">
      <SnapshotBody snapshot={preview?.snapshot} carryover={preview?.carryover} />
    </Card>
  </Modal>
}

function HandoverDrawer({ id, tick, canEdit, onClose, onChanged }) {
  const detail = useLoad(() => biz.get(`/t41-ops/handovers/${id}`), [id, tick])
  const [run, busy] = useAct()
  const row = detail.data
  // 同人接班会被服务端拒绝，useAct 用 toast.err 展示 400 原因。
  const confirm = () => run(() => biz.post(`/t41-ops/handovers/${id}/confirm`, {}), '接班已确认').then(saved => { if (saved) onChanged() })
  return <Drawer title={row ? `${row.shiftDate} ${row.shiftName}` : '交接班'} sub={row ? `${row.handoverFrom || '--'} → ${row.handoverTo || '--'}` : ''} onClose={onClose} width={760}
    footer={<><Btn onClick={onClose}>关闭</Btn>{row?.status === 'pending' && (canEdit ? <Btn kind="pri" loading={busy} onClick={confirm}>异人接班确认</Btn> : <span className="biz-muted">只读</span>)}</>}>
    {detail.loading && !row ? <Loading st={detail} /> : row && <>
      <div className="biz-bar" style={{ marginBottom: 12 }}>{tagOf(HANDOVER_STATUS, row.status)}<span className="biz-muted">{row.plantName || '厂站'} · {row.confirmedAt ? `确认于 ${fmtT(row.confirmedAt, true)}` : '待接班人确认'}</span></div>
      {row.handoverFrom && row.handoverFrom === row.handoverTo && <div className="biz-alert biz-err">交班人与接班人相同，确认时将被拒绝。</div>}
      <Field label="当班要事" full><div style={{ whiteSpace: 'pre-wrap' }}>{row.keyEvents || '--'}</div></Field>
      <SnapshotBody snapshot={row.snapshot} carryover={row.carryover} />
    </>}
  </Drawer>
}

function AdjustBoard({ plantId, setPlantId, plants, tick, reload, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [current, setCurrent] = useState(null)
  const list = useLoad(() => biz.get('/t41-ops/adjusts', { plantId, page, size: 20 }), [plantId, page, tick])
  return <>
    <Card title="工艺调整指令" icon="activity" ext={<><PlantSelect value={plantId} onChange={value => { setPlantId(value); setPage(1) }} all="全部可见厂站" plants={plants} />{canEdit && <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>下达调整</Btn>}</>}>
      <Table rows={sortFocusTop(list.data?.list || [], focusId)} loading={list.loading}
        rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有工艺调整" onRow={setCurrent} columns={[
        { k: 'unitName', t: '工艺单元', w: 170, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.unitName}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
        { k: 'paramName', t: '参数', w: 120 },
        { k: 'beforeVal', t: '调整前', num: true, w: 90 },
        { k: 'targetVal', t: '目标', num: true, w: 90 },
        { k: 'status', t: '状态', w: 90, r: row => tagOf(ADJUST_STATUS, row.status) },
        { k: 'elapsed', t: '已过小时', w: 90, r: row => { const hours = hoursSince(row.issuedAt); return hours == null ? '--' : hours } },
        { k: 'effectVerdict', t: '效果', w: 80, r: row => row.effectVerdict || '--' },
        { k: 'operator', t: '下达人', w: 100 },
      ]} />
      <Pager page={page} size={20} total={list.data?.total} onChange={setPage} />
    </Card>
    {creating && canEdit && <AdjustEditor plantId={plantId} plants={plants} onClose={() => setCreating(false)} onSaved={() => { setCreating(false); reload() }} />}
    {current && <AdjustDrawer row={current} canEdit={canEdit} onClose={() => setCurrent(null)} onChanged={() => { setCurrent(null); reload() }} />}
  </>
}

function AdjustEditor({ plantId, plants, onClose, onSaved }) {
  const [form, setForm] = useState({ plantId: plantId || '', unitName: '', paramName: '', beforeVal: '', targetVal: '', reason: '' })
  const [run, busy] = useAct()
  const set = (key, value) => setForm(prev => ({ ...prev, [key]: value }))
  const save = () => run(async () => {
    const beforeVal = parseRequiredNumber(form.beforeVal, '调整前数值')
    const targetVal = parseRequiredNumber(form.targetVal, '目标数值')
    if (!form.plantId || !form.unitName.trim() || !form.paramName.trim() || !form.reason.trim()) {
      throw new Error('请填写厂站、工艺单元、参数和调整原因')
    }
    return biz.post('/t41-ops/adjusts', {
      plantId: Number(form.plantId), unitName: form.unitName.trim(), paramName: form.paramName.trim(),
      beforeVal, targetVal, reason: form.reason.trim(),
    })
  }, '工艺调整已下达').then(row => { if (row) onSaved(row) })
  return <Modal title="下达工艺调整" onClose={onClose} dirty footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>下达</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect value={form.plantId} onChange={value => set('plantId', value)} all={false} plants={plants} /></Field>
      <Field label="工艺单元" req><Input value={form.unitName} onChange={value => set('unitName', value)} placeholder="如好氧池" /></Field>
      <Field label="参数" req><Input value={form.paramName} onChange={value => set('paramName', value)} placeholder="如溶解氧" /></Field>
      <Field label="调整前" req><Input value={form.beforeVal} onChange={value => set('beforeVal', value)} /></Field>
      <Field label="目标值" req><Input value={form.targetVal} onChange={value => set('targetVal', value)} /></Field>
      <Field label="调整原因" full req><Area value={form.reason} onChange={value => set('reason', value)} /></Field>
    </div>
  </Modal>
}

function AdjustDrawer({ row, canEdit, onClose, onChanged }) {
  const [note, setNote] = useState(row.track24hResult || '')
  const [verdict, setVerdict] = useState(row.effectVerdict || '有效')
  const [run, busy] = useAct()
  const hours = hoursSince(row.issuedAt)
  const track = () => run(() => biz.post(`/t41-ops/adjusts/${row.id}/track`, { track24hResult: note }), '已记入追踪').then(saved => { if (saved) onChanged() })
  const verify = () => run(() => biz.post(`/t41-ops/adjusts/${row.id}/verify`, { track24hResult: note, effectVerdict: verdict }), '效果已核验').then(saved => { if (saved) onChanged() })
  return <Drawer title={`${row.unitName} · ${row.paramName}`} sub={`${row.beforeVal} → ${row.targetVal}`} onClose={onClose} width={680}
    footer={<>
      <Btn onClick={onClose}>关闭</Btn>
      {row.status !== 'verified' && (canEdit ? <>
        <Btn loading={busy} onClick={track}>登记追踪</Btn>
        <Btn kind="pri" loading={busy} onClick={verify}>核验效果</Btn>
      </> : <span className="biz-muted">只读</span>)}
    </>}>
    <div className="biz-bar" style={{ marginBottom: 12 }}>{tagOf(ADJUST_STATUS, row.status)}<span className="biz-muted">下达人 {row.operator || '--'} · {row.issuedAt ? fmtT(row.issuedAt, true) : '--'}</span></div>
    <div className={hours != null && hours < 24 ? 'biz-alert biz-warn' : 'biz-alert'}>
      {hours == null ? '下达时间缺失，无法计算已追踪时长。' : `自下达已过 ${hours} 小时。${hours < 24 ? '未满 24 小时也可以先登记过程，结论仍以现场复核为准。' : '已满 24 小时，可填写效果结论。'}`}
    </div>
    <Field label="调整原因" full><div>{row.reason || '--'}</div></Field>
    {row.status !== 'verified' && canEdit ? <>
      <Field label="24 小时效果说明" full><Area value={note} onChange={setNote} placeholder="水质、污泥、能耗或设备侧的变化" /></Field>
      <Field label="效果结论"><Select value={verdict} onChange={setVerdict} options={VERDICTS} /></Field>
    </> : <>
      <Field label="效果结论"><div>{row.effectVerdict || '--'}</div></Field>
      <Field label="核验说明" full><div style={{ whiteSpace: 'pre-wrap' }}>{row.track24hResult || '--'}</div></Field>
    </>}
  </Drawer>
}

function EnvBoard({ plantId, setPlantId, plants, tick, reload, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [current, setCurrent] = useState(null)
  const list = useLoad(() => biz.get('/t41-ops/env-reports', { plantId, page, size: 20 }), [plantId, page, tick])
  return <>
    <Card title="环保异常专报" icon="leaf" ext={<><PlantSelect value={plantId} onChange={value => { setPlantId(value); setPage(1) }} all="全部可见厂站" plants={plants} />{canEdit && <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>登记专报</Btn>}</>}>
      <Table rows={sortFocusTop(list.data?.list || [], focusId)} loading={list.loading}
        rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有环保异常专报" onRow={setCurrent} columns={[
        { k: 'reportCode', t: '专报编号', w: 210, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.reportCode}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
        { k: 'eventType', t: '事件', w: 120 },
        { k: 'metricName', t: '指标', w: 120 },
        { k: 'measuredVal', t: '实测', num: true, w: 90 },
        { k: 'standardLimit', t: '限值', num: true, w: 90 },
        { k: 'status', t: '状态', w: 90, r: row => tagOf(ENV_STATUS, row.status) },
        { k: 'reportTarget', t: '报备对象', w: 140, r: row => row.reportTarget || '--' },
        { k: 'occurredAt', t: '发生时间', w: 160, r: row => row.occurredAt ? fmtT(row.occurredAt, true) : '--' },
      ]} />
      <Pager page={page} size={20} total={list.data?.total} onChange={setPage} />
    </Card>
    {creating && canEdit && <EnvEditor plantId={plantId} plants={plants} onClose={() => setCreating(false)} onSaved={() => { setCreating(false); reload() }} />}
    {current && <EnvDrawer row={current} canEdit={canEdit} onClose={() => setCurrent(null)} onChanged={() => { setCurrent(null); reload() }} />}
  </>
}

function EnvEditor({ plantId, plants, onClose, onSaved }) {
  const [form, setForm] = useState({
    plantId: plantId || '', eventType: '', metricName: '', measuredVal: '', standardLimit: '', reportTarget: '', measureTaken: '', occurredAt: '',
  })
  const [run, busy] = useAct()
  const set = (key, value) => setForm(prev => ({ ...prev, [key]: value }))
  const save = () => run(async () => {
    const measuredVal = parseRequiredNumber(form.measuredVal, '实测值')
    const standardLimit = parseRequiredNumber(form.standardLimit, '标准限值')
    if (!form.plantId || !form.eventType.trim() || !form.metricName.trim()) {
      throw new Error('请填写厂站、事件类型和指标名称')
    }
    return biz.post('/t41-ops/env-reports', {
      plantId: Number(form.plantId), eventType: form.eventType.trim(), metricName: form.metricName.trim(),
      measuredVal, standardLimit, reportTarget: form.reportTarget.trim(), measureTaken: form.measureTaken.trim(), occurredAt: form.occurredAt,
    })
  }, '专报草稿已保存').then(row => { if (row) onSaved(row) })
  return <Modal title="登记环保异常" onClose={onClose} width={720} dirty footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存草稿</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect value={form.plantId} onChange={value => set('plantId', value)} all={false} plants={plants} /></Field>
      <Field label="事件类型" req><Input value={form.eventType} onChange={value => set('eventType', value)} placeholder="如出水超标" /></Field>
      <Field label="指标" req><Input value={form.metricName} onChange={value => set('metricName', value)} /></Field>
      <Field label="发生时间"><Input type="datetime-local" value={form.occurredAt} onChange={value => set('occurredAt', value)} /></Field>
      <Field label="实测值" req><Input value={form.measuredVal} onChange={value => set('measuredVal', value)} /></Field>
      <Field label="标准限值" req><Input value={form.standardLimit} onChange={value => set('standardLimit', value)} /></Field>
      <Field label="报备对象"><Input value={form.reportTarget} onChange={value => set('reportTarget', value)} placeholder="如生态环境局" /></Field>
      <Field label="已采取措施" full><Area value={form.measureTaken} onChange={value => set('measureTaken', value)} /></Field>
    </div>
  </Modal>
}

function EnvDrawer({ row, canEdit, onClose, onChanged }) {
  const [target, setTarget] = useState(row.reportTarget || '')
  const [measure, setMeasure] = useState(row.measureTaken || '')
  const [run, busy] = useAct()
  const report = () => run(() => biz.post(`/t41-ops/env-reports/${row.id}/report`, { reportTarget: target, measureTaken: measure }), '已上报').then(saved => { if (saved) onChanged() })
  const close = () => run(() => biz.post(`/t41-ops/env-reports/${row.id}/close`, {}), '专报已闭环').then(saved => { if (saved) onChanged() })
  return <Drawer title={row.reportCode} sub={row.eventType} onClose={onClose} width={680}
    footer={<>
      <Btn onClick={onClose}>关闭</Btn>
      {row.status === 'draft' && (canEdit ? <Btn kind="pri" loading={busy} onClick={report}>上报</Btn> : <span className="biz-muted">只读</span>)}
      {row.status === 'reported' && (canEdit ? <Btn kind="ok" loading={busy} onClick={close}>闭环</Btn> : <span className="biz-muted">只读</span>)}
    </>}>
    <div className="biz-bar" style={{ marginBottom: 12 }}>{tagOf(ENV_STATUS, row.status)}<span className="biz-muted">报告人 {row.reporter || '--'}</span></div>
    <div className="biz-form">
      <Field label="指标"><div>{row.metricName || '--'}</div></Field>
      <Field label="实测 / 限值"><div>{row.measuredVal} / {row.standardLimit}</div></Field>
      <Field label="发生时间"><div>{row.occurredAt ? fmtT(row.occurredAt, true) : '--'}</div></Field>
    </div>
    {row.status === 'draft' && canEdit ? <>
      <Field label="报备对象" req><Input value={target} onChange={setTarget} /></Field>
      <Field label="已采取措施" full req><Area value={measure} onChange={setMeasure} /></Field>
    </> : <>
      <Field label="报备对象"><div>{row.reportTarget || '--'}</div></Field>
      <Field label="已采取措施" full><div style={{ whiteSpace: 'pre-wrap' }}>{row.measureTaken || '--'}</div></Field>
    </>}
  </Drawer>
}
