// 工单任务：工单中心（配置化审批流 + 动态扩展表单 + biz_wo_logs 留痕）、任务中心、超时督办、周期任务模板
import React, { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useApp } from '../../ctx'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, askText, fmtT, prioTag, woStatusColor, BizIcon } from './kit'
import { Leak, Dispatch } from './OrderOps' // T22-3
import { orderRule, orderSla, slaMatches, SlaBadges, EntityBadges as EntityLinks } from './OrderProHelper'

// ---------------------------------------------------------------- 动态表单渲染与校验工具
function DynamicFormFields({ fields, values, onChange }) {
  if (!fields?.length) return null
  const set = (k, v) => onChange({ ...values, [k]: v })
  return <>
    {fields.map(f => {
      const val = values[f.key] ?? ''
      const n = Number(val)
      const out = f.type === 'number' && val !== '' && ((f.min != null && n < f.min) || (f.max != null && n > f.max))
      const label = f.label + (f.type === 'number' && f.unit ? `（${f.unit}）` : '')
      const hint = f.type === 'number' && (f.min != null || f.max != null) ? `范围 ${f.min ?? '-∞'} ~ ${f.max ?? '+∞'}` : undefined
      return <Field key={f.key} label={label} req={f.required} full={f.type === 'textarea'} hint={out ? '超出允许范围' : hint}>
        {f.type === 'select' ? <Select value={val} onChange={v => set(f.key, v)} all="请选择" options={f.options || []} />
          : f.type === 'textarea' ? <Area value={val} onChange={v => set(f.key, v)} placeholder={f.placeholder} />
            : <Input type={f.type === 'number' ? 'number' : f.type === 'date' ? 'date' : 'text'} bad={out} value={val} onChange={v => set(f.key, v)} placeholder={f.placeholder} />}
      </Field>
    })}
  </>
}

function validateDynamicForm(fields, values) {
  for (const f of fields || []) {
    const raw = values?.[f.key]
    const s = raw == null ? '' : String(raw).trim()
    if (f.required && !s) return `扩展字段「${f.label}」为必填项`
    if (!s) continue
    if (f.type === 'number') {
      const n = Number(s)
      if (isNaN(n)) return `扩展字段「${f.label}」须填写数字`
      if (f.min != null && n < f.min) return `扩展字段「${f.label}」不能小于 ${f.min}`
      if (f.max != null && n > f.max) return `扩展字段「${f.label}」不能大于 ${f.max}`
    }
    if (f.type === 'select' && (f.options || []).length && !f.options.includes(s)) {
      return `扩展字段「${f.label}」选项无效`
    }
  }
  return null
}

function DynamicFormView({ sub }) {
  if (!sub?.fields?.length) return null
  return <Card title={`扩展表单 · ${sub.formName || sub.formCode}（v${sub.formVersion || 1}）`}
    ext={<span className="biz-muted">{sub.submitter || '--'} {fmtT(sub.updatedAt || sub.createdAt)}</span>}>
    <dl className="biz-desc">
      {sub.fields.map(f => {
        const val = sub.values?.[f.key]
        const disp = val == null || val === '' ? '--' : `${val}${f.unit ? ' ' + f.unit : ''}`
        return <div key={f.key} className={f.type === 'textarea' ? 'biz-full' : undefined}>
          <dt>{f.label}</dt><dd>{disp}</dd>
        </div>
      })}
    </dl>
  </Card>
}

export default function Order({ sub }) {
  if (sub === 'leak') return <Leak /> // T22-3
  if (sub === 'dispatch') return <Dispatch /> // T22-3
  if (sub === 'tasks') return <Tasks />
  if (sub === 'overdue') return <Overdue />
  if (sub === 'templates') return <Templates />
  return <WorkOrders />
}

const woStatuses = [['draft', '待确认'], ['pending', '待接单'], ['processing', '处理中'], ['review', '待审核'], ['done', '已结案']]
const woTypes = ['供水爆管', '管网溢流', '内涝积水', '常规巡检消缺', '维修', '巡检', '保养', '工艺调整', '安全', '养护', '执法检查', '溯源排查']
const actName = { confirm: '确认派发', accept: '接单', submit: '提交审核', approve: '审核结案', reject: '退回重办', assign: '改派', supervise: '督办', comment: '处理意见' }
const actKind = { approve: 'ok', reject: 'danger', supervise: 'danger', accept: 'pri', submit: 'pri', confirm: 'pri' }
const WoTag = ({ w }) => <Tag c={woStatusColor[w.status] || 'gray'}>{w.statusName || w.status}</Tag>
const due = w => w.dueAt ? <span className={w.overdue ? 'biz-over' : ''}>{fmtT(w.dueAt)}{w.overdue ? ' 超时' : ''}</span> : '--'
function useOrderClock() {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 15_000)
    return () => clearInterval(timer)
  }, [])
  return now
}
const slaLate = (w, now) => orderSla(w, now).some(s => s.state === 'overdue')
function EntityBadges({ w }) {
  // 污水厂驾驶舱使用既有厂站记忆；其余驾驶舱保留实体查询参数供现场核对。
  return <EntityLinks w={w} onOpen={entity => {
    if (entity.href.startsWith('/wwtp/twin?')) {
      try { localStorage.setItem('sw_wwtp_plant', String(w.plantId)) } catch { /* 存储不可用时仍允许打开驾驶舱 */ }
    }
  }} />
}
function SlaGuide({ children }) {
  return <div className="biz-alert" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
    <span><b>水务抢修 SLA</b> · 爆管 30分钟到场 / 24小时修复 · 溢流、内涝 2小时应急控制 · 巡检消缺 48小时闭环。</span>
    <span className="biz-muted">创建时间起算，每15秒更新；缺少回执需核实。系统超时筛选按处理时限统计。</span>
    {children}
  </div>
}

// ---------------------------------------------------------------- 工单中心
function WorkOrders() {
  const [qs, setQs] = useQS()
  const now = useOrderClock()
  const go = useNavigate()
  const { can } = useBiz()
  const status = qs('status'), plantId = qs('plantId'), kw = qs('kw'), overdue = qs('overdue') === '1', id = qs('id'), sla = qs('sla')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/order/workorders', { status, plantId, kw, overdue, page, size: 20 }), [status, plantId, kw, overdue, page])
  const d = st.data
  const cnt = {}; (d?.statusCount || []).forEach(x => { cnt[x.k] = x.n })
  const all = Object.values(cnt).reduce((a, b) => a + b, 0)
  const pick = patch => { setPage(1); setQs(patch) }
  const rows = (d?.list || []).filter(w => slaMatches(w, now, sla))
  return <>
    <SlaGuide>
      <Btn sm kind={overdue ? 'danger' : undefined} onClick={() => pick({ overdue: overdue ? '' : '1', status: '', sla: '', id: '' })}>{overdue ? '退出系统超时筛选' : '筛选系统超时工单'}</Btn>
      <Btn sm onClick={() => go('/biz/order/overdue')}>进入超时督办</Btn>
    </SlaGuide>
    <Tabs value={overdue ? 'overdue' : status} onChange={k => pick(k === 'overdue' ? { overdue: '1', status: '' } : { status: k, overdue: '' })}
      items={[{ k: '', n: `全部 ${all || ''}` }, ...woStatuses.map(([k, n]) => ({ k, n: `${n} ${cnt[k] || 0}` })), { k: 'overdue', n: '系统已超时', c: d?.overdue }]} />
    <Card flush title="工单列表" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/标题/处理人" />
      <Select value={sla} onChange={v => setQs({ sla: v })} all="本页 SLA 全部" options={[{ v: 'near', n: '本页 SLA 临期' }, { v: 'overdue', n: '本页 SLA 超时待核实' }]} />
      <Btn sm onClick={st.reload}>刷新</Btn>
      {can('order.create') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 新建工单</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        {sla && <div className="biz-alert biz-warn">仅筛选当前页 {d.list.length} 单，命中 {rows.length} 单；翻页可检查其余工单。SLA 超时请先核实到场 / 处置回执，再在详情中督办。</div>}
        <Table rows={rows} empty={sla ? '当前页无匹配 SLA 工单，可切换页码或清除筛选' : undefined} selected={Number(id)} onRow={w => setQs({ id: w.id })} rowClass={w => (w.overdue || slaLate(w, now)) && 'biz-row-over'} columns={[
          { k: 'code', t: '编号', w: 150 }, { k: 'title', t: '标题', r: w => <>{w.fromAi && <Tag c="purple">AI</Tag>} {w.alarmId > 0 && <Tag c="red">预警</Tag>} {w.title}</> },
          { k: 'entities', t: '实体 · 驾驶舱', r: w => <EntityBadges w={w} /> }, { k: 'type', t: '类型' }, { k: 'priority', t: '优先级', r: w => prioTag(w.priority) },
          { k: 'sla', t: '抢修 SLA', r: w => <SlaBadges w={w} now={now} /> },
          { k: 'status', t: '状态', r: w => <WoTag w={w} /> }, { k: 'assignee', t: '处理人', r: w => w.assignee || <span className="biz-muted">未指派</span> },
          { k: 'dueAt', t: '时限', r: due }, { k: 'supervise', t: '督办', num: true, r: w => w.supervise ? <Tag c="red">{w.supervise} 次</Tag> : '' },
          { k: 'createdAt', t: '创建', r: w => fmtT(w.createdAt) },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <WoDetail id={id} onClose={() => setQs({ id: '' })} onChanged={st.reload} />}
    {adding && <WoCreate onClose={() => setAdding(false)} onDone={w => { setAdding(false); st.reload(); setQs({ id: w.id }) }} />}
  </>
}

export function WoDetail({ id, onClose, onChanged }) {
  const now = useOrderClock()
  const st = useLoad(() => biz.get(`/order/workorders/${id}`), [id])
  const instSt = useLoad(() => biz.get('/wf/instances', { bizType: 'workorder', bizId: id }), [id])
  const subSt = useLoad(() => biz.get('/wf/submissions', { bizType: 'workorder', bizId: id }), [id])
  const schemaSt = useLoad(() => biz.get('/wf/schema', { bizType: 'workorder' }), [id])
  const [run, busy] = useAct()
  const [assign, setAssign] = useState(false)
  const [fillExt, setFillExt] = useState(false)
  const [extVals, setExtVals] = useState({})
  const d = st.data, w = d?.workorder
  const inst = instSt.data?.instance, canActNode = instSt.data?.canAct
  const wfLogs = instSt.data?.logs || []
  const sub = subSt.data
  const boundForm = schemaSt.data?.form
  const done = () => { st.reload(); instSt.reload(); subSt.reload(); onChanged?.() }
  const act = async a => {
    if (a === 'assign') return setAssign(true)
    const need = a === 'reject' || a === 'supervise' || a === 'comment' || a === 'submit'
    const op = await askText(actName[a], { required: need, placeholder: a === 'submit' ? '处理结果（必填）' : need ? '请填写意见' : '意见（选填）', danger: a === 'reject' || a === 'supervise' })
    if (op == null) return
    run(() => biz.post(`/order/workorders/${id}/action`, { action: a, opinion: op }), actName[a] + '成功').then(r => r && done())
  }
  const advanceNode = async action => {
    const title = action === 'reject' ? `退回当前节点：${inst?.currentName || ''}` : `推进节点：${inst?.currentName || ''}`
    const op = await askText(title, {
      required: action === 'reject',
      placeholder: action === 'reject' ? '退回原因（必填）' : '办理/审批意见（选填）',
      danger: action === 'reject',
    })
    if (op == null) return
    run(() => biz.post('/wf/instances/advance', { bizType: 'workorder', bizId: Number(id), action, opinion: op }),
      action === 'reject' ? '已退回' : '节点已通过').then(r => r && done())
  }
  const saveExt = () => {
    const err = validateDynamicForm(boundForm?.fields, extVals)
    if (err) return window.alert(err)
    run(() => biz.post('/wf/submissions', { bizType: 'workorder', bizId: Number(id), subType: w?.type || '', values: extVals }), '扩展表单已保存')
      .then(r => { if (r) { setFillExt(false); done() } })
  }
  const nodes = inst?.nodes?.length ? inst.nodes : (d?.flow || [])
  const flowIdx = inst ? inst.currentStep : (w ? ['pending', 'processing', 'review', 'done'].indexOf(w.status === 'draft' ? 'pending' : w.status) : -1)
  const auxActions = (d?.actions || []).filter(a => ['assign', 'supervise', 'comment'].includes(a))
  const legacyActions = inst?.status === 'active' ? [] : (d?.actions || []).filter(a => !['assign', 'supervise', 'comment'].includes(a))
  return <Drawer title={w ? `工单 ${w.code}` : '工单详情'} onClose={onClose} width={780}
    footer={<>
      {inst?.status === 'active' && canActNode && <>
        <Btn kind="pri" disabled={busy} onClick={() => advanceNode('pass')}>通过：{inst.currentName}</Btn>
        {inst.currentStep > 0 && <Btn kind="danger" disabled={busy} onClick={() => advanceNode('reject')}>退回上一步</Btn>}
      </>}
      {legacyActions.map(a => <Btn key={a} kind={actKind[a]} disabled={busy} onClick={() => act(a)}>{actName[a] || a}</Btn>)}
      {auxActions.map(a => <Btn key={a} kind={actKind[a]} disabled={busy} onClick={() => act(a)}>{actName[a] || a}</Btn>)}
    </>}>
    {!d ? <Loading st={st} /> : <>
      <div className="biz-steps">
        {nodes.map((n, i) => <div key={n.key} className={'biz-step' + (i < flowIdx ? ' biz-done' : i === flowIdx ? ' biz-cur' : '')}>
          <div className="biz-step-dot">{i < flowIdx ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n.name}<div className="biz-muted" style={{ fontSize: 12 }}>{n.role} · {n.hours}h</div></div>)}
        <div className={'biz-step' + (w.status === 'done' || inst?.status === 'approved' ? ' biz-done' : '')}><div className="biz-step-dot">{<BizIcon n="check" s={14} w={2.4} />}</div>结案</div>
      </div>
      {inst && <div className="biz-alert" style={{ marginBottom: 10 }}>
        当前流转节点：<b>{inst.currentName}</b>（v{inst.flowVersion || 1}）
        {inst.dueAt && <> · 节点时限：<span className={inst.overdue ? 'biz-over' : ''}>{fmtT(inst.dueAt)}{inst.overdue ? '（已超时）' : ''}</span></>}
        {inst.status === 'active' && !canActNode && instSt.data?.actReason && <span className="biz-muted"> · {instSt.data.actReason}</span>}
      </div>}
      <dl className="biz-desc">
        <div className="biz-full"><dt>标题</dt><dd><b>{w.title}</b></dd></div>
        <div><dt>状态</dt><dd><WoTag w={w} /> {w.supervise > 0 && <Tag c="red">督办 {w.supervise} 次</Tag>}</dd></div><div><dt>优先级</dt><dd>{prioTag(w.priority)}</dd></div>
        <div><dt>厂站</dt><dd>{w.plantName}</dd></div><div><dt>类型</dt><dd>{w.type}</dd></div>
        <div><dt>处理人</dt><dd>{w.assignee || '未指派'}</dd></div><div><dt>创建人</dt><dd>{w.creator}</dd></div>
        <div><dt>创建时间</dt><dd>{fmtT(w.createdAt)}</dd></div><div><dt>处理时限</dt><dd>{due(w)}</dd></div>
        <div className="biz-full"><dt>抢修 SLA</dt><dd><SlaBadges w={w} now={now} logs={d.logs} /></dd></div>
        <div className="biz-full"><dt>现场态势</dt><dd><EntityBadges w={w} /><span className="biz-muted">打开对应驾驶舱后，请按实体编号核对现场。</span></dd></div>
        <div className="biz-full"><dt>内容</dt><dd>{w.content || '--'}</dd></div>
      </dl>
      {sub && <DynamicFormView sub={sub} />}
      {!sub && boundForm && <Card title={`扩展表单 · ${boundForm.name}`} ext={<Btn sm kind="pri" onClick={() => setFillExt(v => !v)}>{fillExt ? '收起' : '补充填写'}</Btn>}>
        {fillExt ? <div className="biz-form">
          <DynamicFormFields fields={boundForm.fields} values={extVals} onChange={setExtVals} />
          <div className="biz-full"><Btn kind="pri" disabled={busy} onClick={saveExt}>提交扩展表单</Btn></div>
        </div> : <span className="biz-muted">已绑定动态表单「{boundForm.name}」，可点击右上角补充填写。</span>}
      </Card>}
      {orderRule(w) && <SlaGuide>{slaLate(w, now) && <span className="biz-over">请核实现场回执；有督办权限时可通过底部“督办”记录要求。</span>}</SlaGuide>}
      {d.alarm?.id > 0 && <div className="biz-alert biz-warn">关联预警：{d.alarm.title}（{d.alarm.category}，{fmtT(d.alarm.createdAt)}）</div>}
      {!d.actions?.length && !(inst?.status === 'active' && canActNode) && <div className="biz-alert">当前状态下你没有可执行的操作。</div>}
      <h4 style={{ margin: '8px 0 12px' }}>流转记录</h4>
      {!d.logs?.length && !wfLogs.length ? <div className="biz-muted">暂无流转记录</div> : <div className="biz-timeline">
        {d.logs.map(l => <div className="biz-tl-item" key={'wo-' + l.id}>
          <div className="biz-tl-hd">{l.actor} · {actName[l.action] || l.action}
            {l.fromStatus && l.toStatus && l.fromStatus !== l.toStatus && <span>{statusN(l.fromStatus)} → {statusN(l.toStatus)}</span>}<span>{fmtT(l.createdAt)}</span></div>
          {l.opinion && <div className="biz-tl-bd">{l.opinion}</div>}
        </div>)}
        {wfLogs.map(l => <div className="biz-tl-item" key={'wf-' + l.id}>
          <div className="biz-tl-hd">{l.actor} · 节点「{l.nodeName}」（{l.action}）<span>{fmtT(l.createdAt)}</span></div>
          {l.opinion && <div className="biz-tl-bd">{l.opinion}</div>}
        </div>)}
      </div>}
    </>}
    {assign && w && <AssignDlg w={w} onClose={() => setAssign(false)} onDone={() => { setAssign(false); done() }} />}
  </Drawer>
}
const statusN = s => (woStatuses.find(x => x[0] === s) || [, s])[1]

function AssignDlg({ w, onClose, onDone }) {
  const ns = useLoad(() => biz.get('/order/assignees', { plantId: w.plantId }), [w.plantId])
  const [who, setWho] = useState(w.assignee || '')
  const [op, setOp] = useState('')
  const [run, busy] = useAct()
  const names = (ns.data || []).map(x => typeof x === 'string' ? x : x.name)
  return <Modal title="改派处理人" width={440} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || !who} onClick={() => run(() => biz.post(`/order/workorders/${w.id}/action`, { action: 'assign', assignee: who, opinion: op }), '已改派').then(r => r && onDone())}>确定</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="处理人" req><Select value={who} onChange={setWho} all="请选择" options={names} /></Field>
      <Field label="说明"><Area value={op} onChange={setOp} placeholder="选填" /></Field>
    </div>
  </Modal>
}

function WoCreate({ onClose, onDone, init }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: '', type: '维修', title: '', content: '', priority: '2', assignee: '', dueHours: '', ...init })
  const [formValues, setFormValues] = useState({})
  const ns = useLoad(() => f.plantId ? biz.get('/order/assignees', { plantId: f.plantId }) : Promise.resolve([]), [f.plantId])
  const schemaSt = useLoad(() => biz.get('/wf/schema', { bizType: 'workorder', subType: f.type }), [f.type])
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const names = (ns.data || []).map(x => typeof x === 'string' ? x : x.name)
  const boundForm = schemaSt.data?.form
  const flowNodes = schemaSt.data?.flow?.nodes || []
  const submit = () => {
    if (!f.title.trim()) return window.alert('工单标题必填')
    const err = validateDynamicForm(boundForm?.fields, formValues)
    if (err) return window.alert(err)
    run(() => biz.post('/wf/workorders', {
      ...f,
      plantId: Number(f.plantId),
      priority: Number(f.priority),
      dueHours: f.dueHours === '' ? 0 : Number(f.dueHours),
      formValues,
    }), '工单已创建').then(r => r && onDone(r.workorder || r))
  }
  return <Modal title="新建工单" width={680} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>创建</Btn></>}>
    {flowNodes.length > 0 && <div className="biz-alert" style={{ marginBottom: 12 }}>
      当前审批流：<b>{flowNodes.map(n => `${n.name}(${n.hours}h)`).join(' → ')}</b>
    </div>}
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} {...b('plantId')} /></Field>
      <Field label="类型" req><Select {...b('type')} options={woTypes} /></Field>
      <Field label="标题" req full><Input {...b('title')} placeholder="简要描述问题" /></Field>
      {orderRule(f) && <div className="biz-full"><SlaGuide /><span className="biz-muted">创建后自动展示 SLA；工单处理时限仍由下方配置单独确定。</span></div>}
      <Field label="优先级"><Select {...b('priority')} options={[{ v: '1', n: '紧急' }, { v: '2', n: '重要' }, { v: '3', n: '一般' }]} /></Field>
      <Field label="处理人" hint="不指派则进入待接单池"><Select {...b('assignee')} all="暂不指派" options={names} /></Field>
      <Field label="处理时限（小时）" hint="留空按流程配置节点时限 × 优先级系数"><Input type="number" min="0" {...b('dueHours')} /></Field>
      <Field label="详细内容" full><Area {...b('content')} /></Field>
      {boundForm && <>
        <div className="biz-full" style={{ borderTop: '1px solid #eef2f6', paddingTop: 10, marginTop: 4 }}>
          <b>扩展表单 · {boundForm.name}</b> <span className="biz-muted">（来自基础配置-表单绑定 v{boundForm.version}）</span>
        </div>
        <DynamicFormFields fields={boundForm.fields} values={formValues} onChange={setFormValues} />
      </>}
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 任务中心
const taskKinds = ['化验', '巡检', '保养', '安全', '加药']
function Tasks() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const status = qs('status') || 'todo', plantId = qs('plantId'), kind = qs('kind')
  const [page, setPage] = useState(1)
  const [doneTarget, setDoneTarget] = useState(null)
  const [flowTarget, setFlowTarget] = useState(null)
  const st = useLoad(() => biz.get('/order/tasks', { status, plantId, kind, page, size: 20 }), [status, plantId, kind, page])
  const schemaSt = useLoad(() => biz.get('/wf/schema', { bizType: 'task' }), [])
  const [run, busy] = useAct()
  const d = st.data
  const taskFlow = schemaSt.data?.flow
  const boundForm = schemaSt.data?.form
  const sup = async t => {
    const r = await askText(`督办：${t.title}`, { required: true, placeholder: '督办要求', okText: '发送督办', danger: true })
    if (r == null) return
    run(() => biz.post('/wf/instances/advance', { bizType: 'task', bizId: t.id, action: 'supervise', opinion: r }), '已督办').then(x => x && st.reload())
  }
  const pick = p => { setPage(1); setQs(p) }
  return <>
    {taskFlow?.nodes?.length > 0 && <div className="biz-alert" style={{ marginBottom: 12 }}>
      周期任务流程：<b>{taskFlow.nodes.map(n => `${n.name}(${n.hours}h)`).join(' → ')}</b>
      {boundForm && <> · 已挂载动态回执表单：<Tag c="blue">{boundForm.name}</Tag></>}
    </div>}
    {d && <div className="biz-stats">
      <Stat k="待完成" v={d.stats?.todo} color="#1677ff" onClick={() => pick({ status: 'todo' })} />
      <Stat k="已超时" v={d.stats?.overdue} color={d.stats?.overdue ? '#dc2626' : undefined} onClick={() => pick({ status: 'overdue' })} />
      <Stat k="今日完成" v={d.stats?.doneToday} color="#16a34a" onClick={() => pick({ status: 'done' })} />
    </div>}
    <Card flush title="周期任务" ext={<>
      <Select value={status} onChange={v => pick({ status: v })} options={[{ v: 'todo', n: '待完成' }, { v: 'overdue', n: '已超时' }, { v: 'done', n: '已完成' }, { v: 'all', n: '全部' }]} />
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={kind} onChange={v => pick({ kind: v })} all="全部类别" options={taskKinds} />
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={t => t.overdue && 'biz-row-over'} columns={[
          { k: 'title', t: '任务' }, { k: 'kind', t: '类别', r: t => <Tag c="blue">{t.kind}</Tag> }, { k: 'plantName', t: '厂站' },
          { k: 'period', t: '周期' }, { k: 'dueAt', t: '截止', r: t => <span className={t.overdue ? 'biz-over' : ''}>{fmtT(t.dueAt)}</span> },
          { k: 'status', t: '状态', r: t => t.status === 'done' ? <Tag c="green">已完成</Tag> : t.overdue ? <Tag c="red">已超时</Tag> : <Tag c="orange">待完成</Tag> },
          { k: 'supervise', t: '督办', r: t => t.supervise ? <Tag c="red">{t.supervise} 次</Tag> : '' },
          { k: 'doneBy', t: '完成人', r: t => t.doneBy ? `${t.doneBy} ${fmtT(t.doneAt)}` : '' },
          { k: 'result', t: '结果' },
          { k: 'op', t: '操作', r: t => <span style={{ display: 'flex', gap: 6 }}>
            <Btn sm onClick={() => setFlowTarget(t)}>流程/回执</Btn>
            {t.status !== 'done' && can('task.done') && <Btn sm kind="pri" disabled={busy} onClick={() => setDoneTarget(t)}>完成</Btn>}
            {t.status !== 'done' && can('task.supervise') && t.overdue && <Btn sm kind="danger" disabled={busy} onClick={() => sup(t)}>督办</Btn>}
          </span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {doneTarget && <TaskDoneModal task={doneTarget} form={boundForm} onClose={() => setDoneTarget(null)} onDone={() => { setDoneTarget(null); st.reload() }} />}
    {flowTarget && <TaskFlowDrawer task={flowTarget} onClose={() => setFlowTarget(null)} onChanged={st.reload} />}
  </>
}

function TaskDoneModal({ task, form, onClose, onDone }) {
  const [result, setResult] = useState('')
  const [formValues, setFormValues] = useState({})
  const [run, busy] = useAct()
  const submit = () => {
    const err = validateDynamicForm(form?.fields, formValues)
    if (err) return window.alert(err)
    run(() => biz.post(`/wf/tasks/${task.id}/done`, { result, formValues }), '任务已提交流转').then(r => r && onDone())
  }
  return <Modal title={`完成任务 · ${task.title}`} width={580} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>确认提交</Btn>
  </>}>
    <div className="biz-form biz-one">
      <Field label="执行结果"><Area value={result} onChange={setResult} placeholder="执行情况与说明（选填，留空默认已按要求完成）" /></Field>
      {form && <>
        <div style={{ borderTop: '1px solid #eef2f6', paddingTop: 8 }}>
          <b>扩展回执表单 · {form.name}</b> <span className="biz-muted">（v{form.version}）</span>
        </div>
        <DynamicFormFields fields={form.fields} values={formValues} onChange={setFormValues} />
      </>}
    </div>
  </Modal>
}

function TaskFlowDrawer({ task, onClose, onChanged }) {
  const instSt = useLoad(() => biz.get('/wf/instances', { bizType: 'task', bizId: task.id }), [task.id])
  const subSt = useLoad(() => biz.get('/wf/submissions', { bizType: 'task', bizId: task.id }), [task.id])
  const [run, busy] = useAct()
  const inst = instSt.data?.instance, canAct = instSt.data?.canAct, logs = instSt.data?.logs || []
  const advance = async action => {
    const op = await askText(action === 'reject' ? '退回任务' : `推进节点：${inst?.currentName || ''}`, {
      required: action === 'reject',
      placeholder: action === 'reject' ? '退回原因（必填）' : '审核意见（选填）',
      danger: action === 'reject',
    })
    if (op == null) return
    run(() => biz.post('/wf/instances/advance', { bizType: 'task', bizId: task.id, action, opinion: op }), '已处理')
      .then(r => { if (r) { instSt.reload(); onChanged?.() } })
  }
  return <Drawer title={`任务流程与回执 · ${task.title}`} width={660} onClose={onClose}
    footer={inst?.status === 'active' && canAct ? <>
      <Btn kind="pri" disabled={busy} onClick={() => advance('pass')}>通过：{inst.currentName}</Btn>
      {inst.currentStep > 0 && <Btn kind="danger" disabled={busy} onClick={() => advance('reject')}>退回重做</Btn>}
    </> : null}>
    {!inst ? <Loading st={instSt} /> : <>
      <div className="biz-steps">
        {(inst.nodes || []).map((n, i) => <div key={n.key} className={'biz-step' + (i < inst.currentStep ? ' biz-done' : i === inst.currentStep ? ' biz-cur' : '')}>
          <div className="biz-step-dot">{i < inst.currentStep ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n.name}<div className="biz-muted" style={{ fontSize: 12 }}>{n.role} · {n.hours}h</div></div>)}
        <div className={'biz-step' + (inst.status === 'approved' ? ' biz-done' : '')}><div className="biz-step-dot"><BizIcon n="check" s={14} w={2.4} /></div>办结</div>
      </div>
      <dl className="biz-desc">
        <div><dt>厂站</dt><dd>{task.plantName}</dd></div><div><dt>周期</dt><dd>{task.period}</dd></div>
        <div><dt>当前节点</dt><dd>{inst.currentName}</dd></div><div><dt>截止时间</dt><dd>{fmtT(task.dueAt)}</dd></div>
        <div className="biz-full"><dt>执行结果</dt><dd>{task.result || '--'}</dd></div>
      </dl>
      {subSt.data && <DynamicFormView sub={subSt.data} />}
      <h4 style={{ margin: '12px 0' }}>节点留痕</h4>
      {!logs.length ? <div className="biz-muted">暂无留痕</div> : <div className="biz-timeline">
        {logs.map(l => <div className="biz-tl-item" key={l.id}>
          <div className="biz-tl-hd">{l.actor} · {l.nodeName}（{l.action}）<span>{fmtT(l.createdAt)}</span></div>
          {l.opinion && <div className="biz-tl-bd">{l.opinion}</div>}
        </div>)}
      </div>}
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 超时督办
function Overdue() {
  const now = useOrderClock()
  const { can } = useBiz()
  const go = useNavigate()
  const st = useLoad(() => biz.get('/order/overdue'), [])
  const [run, busy] = useAct()
  const [id, setId] = useState('')
  const d = st.data
  const supWo = async w => {
    const r = await askText(`督办工单 ${w.code}`, { required: true, placeholder: '督办要求', okText: '发送督办', danger: true })
    if (r == null) return
    run(() => biz.post(`/order/workorders/${w.id}/action`, { action: 'supervise', opinion: r }), '已督办').then(x => x && st.reload())
  }
  const supTask = async t => {
    const r = await askText(`督办任务：${t.title}`, { required: true, placeholder: '督办要求', okText: '发送督办', danger: true })
    if (r == null) return
    run(() => biz.post(`/order/tasks/${t.id}/supervise`, { opinion: r }), '已督办').then(x => x && st.reload())
  }
  if (!d) return <Loading st={st} />
  return <>
    <SlaGuide><Btn sm onClick={() => go('/biz/order/workorders?sla=overdue')}>核查工单 SLA 超时</Btn><span className="biz-muted">此页列出系统处理时限超时项；核实责任人和现场回执后督办。</span></SlaGuide>
    <div className="biz-stats">
      <Stat k="超时工单" v={d.workorders?.length} color={d.workorders?.length ? '#dc2626' : undefined} />
      <Stat k="超时任务" v={d.tasks?.length} color={d.tasks?.length ? '#dc2626' : undefined} />
    </div>
    <Card flush title="超时工单" ext={<Btn sm onClick={st.reload}>刷新</Btn>}>
      <Table rows={d.workorders} empty="没有超时工单" onRow={w => setId(w.id)} columns={[
        { k: 'code', t: '编号' }, { k: 'title', t: '标题' }, { k: 'entities', t: '实体 · 驾驶舱', r: w => <EntityBadges w={w} /> }, { k: 'status', t: '状态', r: w => <WoTag w={w} /> },
        { k: 'sla', t: '抢修 SLA', r: w => <SlaBadges w={w} now={now} /> },
        { k: 'assignee', t: '处理人' }, { k: 'dueAt', t: '时限', r: w => <span className="biz-over">{fmtT(w.dueAt)}</span> },
        { k: 'supervise', t: '已督办', r: w => w.supervise ? `${w.supervise} 次` : '' },
        { k: 'op', t: '操作', r: w => can('order.supervise') && <Btn sm kind="danger" disabled={busy} onClick={e => { e.stopPropagation(); supWo(w) }}>督办</Btn> },
      ]} />
    </Card>
    <Card flush title="超时任务" ext={<a onClick={() => go('/biz/order/tasks?status=overdue')}>任务中心<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a>}>
      <Table rows={d.tasks} empty="没有超时任务" columns={[
        { k: 'title', t: '任务' }, { k: 'kind', t: '类别' }, { k: 'plantName', t: '厂站' }, { k: 'assignee', t: '执行人' },
        { k: 'dueAt', t: '截止', r: t => <span className="biz-over">{fmtT(t.dueAt)}</span> }, { k: 'supervise', t: '已督办', r: t => t.supervise ? `${t.supervise} 次` : '' },
        { k: 'op', t: '操作', r: t => can('task.supervise') && <Btn sm kind="danger" disabled={busy} onClick={() => supTask(t)}>督办</Btn> },
      ]} />
    </Card>
    {id && <WoDetail id={id} onClose={() => setId('')} onChanged={st.reload} />}
  </>
}

// ---------------------------------------------------------------- 周期任务模板
const cycleName = { daily: '每日', weekly: '每周', monthly: '每月' }
function Templates() {
  const { can } = useBiz()
  const st = useLoad(() => biz.get('/order/templates'), [])
  const [edit, setEdit] = useState(null)
  const editable = can('task.template.edit')
  return <Card flush title="周期任务模板" ext={<>
    <span className="biz-muted">按模板周期自动生成到适用组织下各厂站；上级下发的模板只读</span>
    {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增模板</Btn>}</>}>
    {!st.data ? <Loading st={st} /> : <Table rows={st.data} columns={[
      { k: 'title', t: '任务名称' }, { k: 'kind', t: '类别', r: t => <Tag c="blue">{t.kind}</Tag> }, { k: 'cycle', t: '周期', r: t => cycleName[t.cycle] || t.cycle },
      { k: 'dueHour', t: '截止钟点', r: t => `${t.dueHour}:00` }, { k: 'orgName', t: '适用组织' }, { k: 'plants', t: '覆盖厂站', num: true },
      { k: 'enabled', t: '状态', r: t => t.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
      { k: 'creator', t: '维护人' }, { k: 'updatedAt', t: '更新', r: t => fmtT(t.updatedAt) },
      { k: 'op', t: '操作', r: t => editable && (t.writable ? <Btn sm kind="link" onClick={() => setEdit(t)}>编辑</Btn> : <span className="biz-muted">上级下发</span>) },
    ]} />}
    {edit && <TplEdit t={edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </Card>
}
function TplEdit({ t, onClose, onDone }) {
  const { flat, orgId } = useApp() || {}
  const [f, setF] = useState({ title: t.title || '', kind: t.kind || '巡检', cycle: t.cycle || 'daily', dueHour: String(t.dueHour ?? 17), detail: t.detail || '', enabled: t.enabled ?? true, orgId: String(orgId || '') })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.title.trim()) return window.alert('任务名称必填')
    const body = { ...f, dueHour: Number(f.dueHour), orgId: Number(f.orgId) }
    run(() => t.id ? biz.put(`/order/templates/${t.id}`, body) : biz.post('/order/templates', body), '模板已保存').then(r => r && onDone())
  }
  return <Modal title={t.id ? '编辑任务模板' : '新增任务模板'} onClose={onClose} width={600} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="任务名称" req full><Input {...b('title')} /></Field>
      <Field label="类别"><Select {...b('kind')} options={taskKinds} /></Field>
      <Field label="周期"><Select {...b('cycle')} options={Object.entries(cycleName).map(([v, n]) => ({ v, n }))} /></Field>
      <Field label="截止钟点" hint="周期首日的该钟点前完成"><Select {...b('dueHour')} options={Array.from({ length: 24 }, (_, i) => ({ v: String(i), n: `${i}:00` }))} /></Field>
      {!t.id && <Field label="适用组织" hint="下发到该组织及下级全部厂站"><Select {...b('orgId')} options={(flat || []).map(o => ({ v: String(o.id), n: o.name }))} /></Field>}
      <Field label="执行要求" full><Area {...b('detail')} /></Field>
      <Field full><Check checked={f.enabled} onChange={v => setF(x => ({ ...x, enabled: v }))}>启用</Check></Field>
    </div>
  </Modal>
}
