// 基础配置：表单设计（字段编辑 + 实时预览）、流程配置（节点名称/角色/时限）、报表模板（指标多选 + 预览）
import React, { useEffect, useMemo, useState } from 'react'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Table, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Check, fmtN, fmtT, light,
} from './kit'
import { AIModels, AIReport, AIPage } from './ConfigAI'

export default function Config({ sub }) {
  const aiPage = ['ai-models', 'ai-report', 'ai-page'].includes(sub)
  return <>{!aiPage && <GovernanceNotice />}<ConfigContent sub={sub} /></>
}

function ConfigContent({ sub }) {
  if (sub === 'ai-models') return <AIModels />
  if (sub === 'ai-report') return <AIReport />
  if (sub === 'ai-page') return <AIPage />
  if (sub === 'flows') return <Flows />
  if (sub === 'reports') return <ReportTpls />
  return <Forms />
}

function GovernanceNotice() {
  const { can } = useBiz()
  return <div className="biz-alert biz-warn">驾驶舱数据默认只读；本业务端的新增、保存等写操作仅向白名单按钮权限开放（{can('config.edit') ? '当前账号可维护基础配置' : '当前账号只读'}），服务端校验并记录安全审计。</div>
}

// ---------------------------------------------------------------- 表单设计
const formCats = ['运行填报', '工单任务', '物资采购', '运维考核']
const fieldTypes = [{ v: 'text', n: '单行文本' }, { v: 'number', n: '数字' }, { v: 'select', n: '下拉选择' }, { v: 'date', n: '日期' }, { v: 'textarea', n: '多行文本' }]
const bindBizTypes = [
  { v: 'workorder', n: '工单任务' },
  { v: 'task', n: '周期任务' },
  { v: 'daily', n: '运行日报' },
  { v: 'purchase', n: '采购申请' },
]
const bindBizName = Object.fromEntries(bindBizTypes.map(x => [x.v, x.n]))

function Forms() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const category = qs('category')
  const st = useLoad(() => biz.get('/config/forms', { category }), [category])
  const binds = useLoad(() => biz.get('/config/wf/bindings'), [])
  const [edit, setEdit] = useState(null)
  const [bindTarget, setBindTarget] = useState(null)
  const editable = can('config.edit')
  const bindByForm = useMemo(() => {
    const m = {}
    ;(binds.data || []).forEach(b => { (m[b.formId] ||= []).push(b) })
    return m
  }, [binds.data])
  const reloadAll = () => { st.reload(); binds.reload() }
  return <>
    <Card flush title="表单设计" ext={<>
      <Select value={category} onChange={v => setQs({ category: v })} all="全部业务" options={formCats} />
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增表单</Btn>}
    </>}>
      {!st.data ? <Loading st={st} /> : <Table rows={st.data} empty="暂无表单" onRow={f => setEdit(f)} columns={[
        { k: 'code', t: '编码', w: 140 }, { k: 'name', t: '表单名称' }, { k: 'category', t: '业务', r: f => <Tag c="blue">{f.category || '--'}</Tag> },
        { k: 'bind', t: '绑定业务对象', r: f => {
          const list = bindByForm[f.id] || []
          return list.length ? <span className="biz-chips">{list.map(b => <Tag key={`${b.bizType}-${b.subType}`} c={b.enabled ? 'green' : 'gray'}>
            {bindBizName[b.bizType] || b.bizType}{b.enabled ? '' : '（停用）'}</Tag>)}</span> : <span className="biz-muted">未绑定</span>
        } },
        { k: 'fields', t: '字段数', num: true, r: f => (f.fields || []).length },
        { k: 'req', t: '必填', num: true, r: f => (f.fields || []).filter(x => x.required).length },
        { k: 'version', t: '版本', num: true, r: f => 'v' + (f.version || 1) },
        { k: 'enabled', t: '状态', r: f => f.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
        { k: 'updater', t: '维护人' }, { k: 'updatedAt', t: '更新', r: f => fmtT(f.updatedAt) },
        { k: 'op', t: '操作', r: f => <span style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
          <Btn sm kind="link" onClick={() => setEdit(f)}>{editable ? '设计' : '查看'}</Btn>
          {editable && <Btn sm onClick={() => setBindTarget(f)}>绑定</Btn>}
        </span> },
      ]} />}
    </Card>
    {edit && <FormEdit f={edit} ro={!editable} bindList={bindByForm[edit.id] || []} onClose={() => setEdit(null)} onDone={() => { setEdit(null); reloadAll() }} />}
    {bindTarget && <FormBindModal form={bindTarget} bindings={binds.data || []} onClose={() => setBindTarget(null)} onDone={() => { setBindTarget(null); reloadAll() }} />}
  </>
}

function FormBindModal({ form, bindings, onClose, onDone }) {
  const existing = bindings.find(b => b.formId === form.id)
  const [bizType, setBizType] = useState(existing?.bizType || 'workorder')
  const [enabled, setEnabled] = useState(existing ? !!existing.enabled : true)
  const [run, busy] = useAct()
  const curHolder = bindings.find(b => b.bizType === bizType && !b.subType && b.formId !== form.id)
  const save = () => run(() => biz.put('/config/wf/bindings', { bizType, subType: '', formId: form.id, enabled }), '业务绑定已生效').then(r => r && onDone())
  const unbind = b => run(() => biz.put('/config/wf/bindings', { bizType: b.bizType, subType: b.subType || '', formId: 0 }), '已解除绑定').then(r => r && onDone())
  const mine = bindings.filter(b => b.formId === form.id)
  return <Modal title={`绑定业务单据 · ${form.name}`} width={520} onClose={onClose} footer={<>
    <Btn onClick={onClose}>关闭</Btn>
    <Btn kind="pri" disabled={busy} onClick={save}>保存绑定</Btn>
  </>}>
    <div className="biz-alert">绑定启用后，对应单据在新建或回执填报时将动态渲染本表单字段，并随单据提交校验与存档。</div>
    <div className="biz-form biz-one">
      <Field label="目标业务对象" req>
        <Select value={bizType} onChange={setBizType} options={bindBizTypes} />
      </Field>
      {curHolder && <div className="biz-alert biz-warn">当前「{bindBizName[bizType]}」已绑定表单「{curHolder.formName}」，保存后将替换为「{form.name}」。</div>}
      <Field><Check checked={enabled} onChange={setEnabled}>启用动态表单挂载</Check></Field>
      {mine.length > 0 && <Field label="本表单已绑定业务">
        <div className="biz-chips">{mine.map(b => <Tag key={`${b.bizType}-${b.subType}`} c={b.enabled ? 'green' : 'gray'}>
          {bindBizName[b.bizType] || b.bizType}
          <a style={{ marginLeft: 6 }} onClick={() => !busy && unbind(b)}>解绑</a>
        </Tag>)}</div>
      </Field>}
    </div>
  </Modal>
}

const numS = v => v == null ? '' : String(v)
const toRow = x => ({ key: x.key || '', label: x.label || '', type: x.type || 'text', required: !!x.required, unit: x.unit || '',
  opts: (x.options || []).join('，'), min: numS(x.min), max: numS(x.max), placeholder: x.placeholder || '' })
const splitOpts = s => s.split(/[,，\n]/).map(x => x.trim()).filter(Boolean)
const numOrNull = s => s === '' || isNaN(Number(s)) ? null : Number(s)

function FormEdit({ f, ro, bindList = [], onClose, onDone }) {
  const [base, setBase] = useState({ code: f.code || '', name: f.name || '', category: f.category || formCats[0], enabled: f.enabled ?? true, remark: f.remark || '' })
  const [bindBiz, setBindBiz] = useState(bindList[0]?.bizType || '')
  const [rows, setRows] = useState(() => (f.fields?.length ? f.fields : [{ key: 'field1', label: '字段1', type: 'text' }]).map(toRow))
  const [run, busy] = useAct()
  const b = k => ({ value: base[k], disabled: ro, onChange: v => setBase(x => ({ ...x, [k]: v })) })
  const setRow = (i, p) => setRows(l => l.map((x, j) => j === i ? { ...x, ...p } : x))
  const move = (i, d) => setRows(l => { const n = [...l]; const j = i + d; if (j < 0 || j >= n.length) return l; [n[i], n[j]] = [n[j], n[i]]; return n })
  const add = () => setRows(l => { let k = l.length + 1; while (l.some(x => x.key === 'field' + k)) k++; return [...l, toRow({ key: 'field' + k, label: '字段' + k })] })
  const dup = useMemo(() => { const c = {}; rows.forEach(r => { const k = r.key.trim(); if (k) c[k] = (c[k] || 0) + 1 }); return c }, [rows])
  const submit = () => {
    if (!base.name.trim()) return window.alert('表单名称必填')
    if (!rows.length) return window.alert('请至少配置一个字段')
    for (const [i, r] of rows.entries()) {
      if (!r.key.trim() || !r.label.trim()) return window.alert(`第 ${i + 1} 个字段的标识和名称必填`)
      if (!/^[A-Za-z][A-Za-z0-9_]*$/.test(r.key.trim())) return window.alert(`字段标识「${r.key}」只能用字母、数字、下划线，且以字母开头`)
      if (dup[r.key.trim()] > 1) return window.alert(`字段标识「${r.key}」重复`)
      if (r.type === 'select' && !splitOpts(r.opts).length) return window.alert(`下拉字段「${r.label}」至少需要一个选项`)
      if (r.type === 'number' && numOrNull(r.min) != null && numOrNull(r.max) != null && numOrNull(r.min) > numOrNull(r.max)) return window.alert(`字段「${r.label}」最小值大于最大值`)
    }
    const fields = rows.map(r => ({
      key: r.key.trim(), label: r.label.trim(), type: r.type, required: r.required, unit: r.type === 'number' ? r.unit.trim() : '',
      options: r.type === 'select' ? splitOpts(r.opts) : undefined, min: r.type === 'number' ? numOrNull(r.min) : null, max: r.type === 'number' ? numOrNull(r.max) : null,
      placeholder: r.placeholder.trim(),
    }))
    const body = { ...base, fields }
    run(async () => {
      const saved = await (f.id ? biz.put(`/config/forms/${f.id}`, body) : biz.post('/config/forms', body))
      if (saved?.id && bindBiz) {
        await biz.put('/config/wf/bindings', { bizType: bindBiz, subType: '', formId: saved.id, enabled: base.enabled })
      }
      return saved
    }, '表单已保存').then(r => r && onDone())
  }
  return <Modal title={f.id ? `${ro ? '查看' : '设计'}表单 · ${f.name}（v${f.version || 1}）` : '新增表单'} width={1180} onClose={onClose}
    footer={ro ? <Btn onClick={onClose}>关闭</Btn> : <><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存（版本 +1）</Btn></>}>
    <div className="biz-form biz-three" style={{ marginBottom: 12 }}>
      <Field label="表单名称" req><Input {...b('name')} /></Field>
      <Field label="编码" hint={f.id ? '编码创建后不可修改' : '留空自动生成'}><Input {...b('code')} disabled={ro || !!f.id} /></Field>
      <Field label="业务分类"><Select {...b('category')} options={formCats} /></Field>
      <Field label="绑定业务对象" hint="绑定后在对应单据填报/办理中自动渲染"><Select disabled={ro} value={bindBiz} onChange={setBindBiz} all="暂不绑定" options={bindBizTypes} /></Field>
      <Field label="说明" full><Input {...b('remark')} /></Field>
      {f.id && <Field full><Check disabled={ro} checked={base.enabled} onChange={v => setBase(x => ({ ...x, enabled: v }))}>启用</Check></Field>}
    </div>
    <div className="biz-grid2" style={{ gridTemplateColumns: '1.6fr 1fr', alignItems: 'start' }}>
      <Card flush title={`字段（${rows.length}）`} ext={!ro && <Btn sm kind="pri" onClick={add}>+ 添加字段</Btn>}>
        <Table rowKey="i" rows={rows.map((r, i) => ({ ...r, i }))} columns={[
          { k: 'i', t: '#', w: 36, r: r => r.i + 1 },
          { k: 'key', t: '标识', w: 110, r: r => <Input disabled={ro} bad={!r.key.trim() || dup[r.key.trim()] > 1} value={r.key} onChange={v => setRow(r.i, { key: v })} style={{ width: 100 }} /> },
          { k: 'label', t: '名称', w: 120, r: r => <Input disabled={ro} bad={!r.label.trim()} value={r.label} onChange={v => setRow(r.i, { label: v })} style={{ width: 110 }} /> },
          { k: 'type', t: '类型', w: 110, r: r => <Select disabled={ro} value={r.type} onChange={v => setRow(r.i, { type: v })} options={fieldTypes} /> },
          { k: 'required', t: '必填', w: 50, r: r => <Check disabled={ro} checked={r.required} onChange={v => setRow(r.i, { required: v })} /> },
          { k: 'ext', t: '属性', r: r => r.type === 'select'
            ? <Input disabled={ro} bad={!splitOpts(r.opts).length} placeholder="选项，用逗号分隔" value={r.opts} onChange={v => setRow(r.i, { opts: v })} style={{ width: '100%' }} />
            : r.type === 'number' ? <span style={{ display: 'flex', gap: 4 }}>
              <Input disabled={ro} placeholder="单位" value={r.unit} onChange={v => setRow(r.i, { unit: v })} style={{ width: 60 }} />
              <Input disabled={ro} type="number" placeholder="最小" value={r.min} onChange={v => setRow(r.i, { min: v })} style={{ width: 64 }} />
              <Input disabled={ro} type="number" placeholder="最大" value={r.max} onChange={v => setRow(r.i, { max: v })} style={{ width: 64 }} /></span>
            : <Input disabled={ro} placeholder="提示文字" value={r.placeholder} onChange={v => setRow(r.i, { placeholder: v })} style={{ width: '100%' }} /> },
          ...(ro ? [] : [{ k: 'op', t: '', w: 96, r: r => <span style={{ display: 'flex', gap: 2 }}>
            <Btn sm disabled={r.i === 0} onClick={() => move(r.i, -1)}>↑</Btn><Btn sm disabled={r.i === rows.length - 1} onClick={() => move(r.i, 1)}>↓</Btn>
            <Btn sm kind="danger" disabled={rows.length <= 1} onClick={() => setRows(l => l.filter((_, j) => j !== r.i))}>×</Btn></span> }]),
        ]} />
      </Card>
      <Card title="交互式填写沙盒试填" ext={<span className="biz-muted">{base.name || '未命名表单'}</span>}><FormSandbox rows={rows} /></Card>
    </div>
  </Modal>
}

// 沙盒试填：按当前正在编辑的字段列表实时渲染真实控件（所见即所得），支持必填 / 数字上下限 / 选项校验与「提交测试」，数据不落库
const sbCheck = (r, val) => {
  const s = val == null ? '' : String(val).trim()
  if (!s) return r.required ? '必填项不能为空' : ''
  if (r.type === 'number') {
    const n = Number(s), mn = numOrNull(r.min), mx = numOrNull(r.max)
    if (isNaN(n)) return '请输入有效数字'
    if (mn != null && n < mn) return `低于下限 ${mn}${r.unit ? ' ' + r.unit : ''}`
    if (mx != null && n > mx) return `超过上限 ${mx}${r.unit ? ' ' + r.unit : ''}`
  }
  if (r.type === 'select' && !splitOpts(r.opts).includes(s)) return '请选择有效选项'
  return ''
}

function FormSandbox({ rows }) {
  const [v, setV] = useState({})
  const [tried, setTried] = useState(false)
  const [result, setResult] = useState(null)
  const on = k => x => { setV(s => ({ ...s, [k]: x })); setResult(null) }
  const items = rows.map((r, i) => { const k = r.key.trim() || '_' + i; return { r, k, i, err: sbCheck(r, v[k]) } })
  const reqTotal = items.filter(x => x.r.required).length
  const reqDone = items.filter(x => x.r.required && String(v[x.k] ?? '').trim()).length
  const errs = items.filter(x => x.err)
  const reset = () => { setV({}); setTried(false); setResult(null) }
  const submit = () => {
    setTried(true)
    if (errs.length) return setResult({ ok: false, errs })
    const data = {}
    items.forEach(({ r, k }) => {
      const s = v[k] == null ? '' : String(v[k]).trim()
      data[k] = s === '' ? null : r.type === 'number' ? Number(s) : s
    })
    setResult({ ok: true, data })
  }
  return <div>
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
      <Tag c={reqTotal && reqDone === reqTotal ? 'green' : 'blue'}>必填 {reqDone}/{reqTotal}</Tag>
      <Tag c={errs.length && (tried || Object.keys(v).length) ? 'red' : 'gray'}>校验问题 {errs.length}</Tag>
      <span className="biz-muted" style={{ fontSize: 12 }}>字段随左侧配置实时变化，试填数据不会保存</span>
    </div>
    <div className="biz-form biz-one">
      {items.map(({ r, k, i, err }) => {
        const label = (r.label || '（未命名）') + (r.type === 'number' && r.unit ? `（${r.unit}）` : '')
        const shown = err && (tried || v[k] !== undefined)
        const range = r.type === 'number' && (r.min !== '' || r.max !== '') ? `范围 ${r.min || '-∞'} ~ ${r.max || '+∞'}` : undefined
        return <Field key={i} label={label} req={r.required} hint={shown ? <span style={{ color: '#dc2626' }}>{err}</span> : range}>
          {r.type === 'select' ? <Select value={v[k]} onChange={on(k)} all="请选择" options={splitOpts(r.opts)} />
            : r.type === 'textarea' ? <Area value={v[k]} onChange={on(k)} placeholder={r.placeholder} />
              : <Input type={r.type === 'number' ? 'number' : r.type === 'date' ? 'date' : 'text'} step={r.type === 'number' ? 'any' : undefined} bad={!!shown}
                value={v[k]} onChange={on(k)} placeholder={r.placeholder} />}
        </Field>
      })}
    </div>
    <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
      <Btn sm kind="pri" onClick={submit}>提交测试</Btn>
      <Btn sm onClick={reset}>清空重填</Btn>
    </div>
    {result && (result.ok
      ? <div style={{ marginTop: 10 }}>
        <div className="biz-alert">试填校验通过，字段类型与边界均符合配置；以下为将提交的数据（仅测试，未落库）。</div>
        <pre className="biz-pre" style={{ maxHeight: 180, overflow: 'auto', margin: 0 }}>{JSON.stringify(result.data, null, 2)}</pre>
      </div>
      : <div className="biz-alert biz-warn" style={{ marginTop: 10 }}>
        提交测试未通过，共 {result.errs.length} 项问题：{result.errs.map(x => `${x.r.label || '（未命名）'}（${x.err}）`).join('；')}
      </div>)}
  </div>
}

// ---------------------------------------------------------------- 流程配置
const flowRoleOpts = [
  { v: '', n: '不限制' },
  { v: 'operator', n: '运行班组' },
  { v: 'plant_mgr', n: '厂长' },
  { v: 'region', n: '区域负责人' },
  { v: 'group', n: '集团负责人' },
  { v: 'admin', n: '管理员' },
]
const flowCondOpts = [
  { v: '', n: '无条件必经' },
  { v: 'amount >= threshold', n: '金额 ≥ 阈值' },
  { v: 'overdue_only', n: '仅超时触发' },
]
const flowKindOpts = [
  { v: 'handle', n: '办理执行' },
  { v: 'approve', n: '审批签核' },
  { v: 'review', n: '审核验收' },
  { v: 'supervise', n: '督办跟进' },
]
// 总标准 SLA 时限：自动累计各节点时限（含条件节点；cond 为条件节点数，min 为条件节点全部跳过时的最短时限）
const flowSla = nodes => {
  let total = 0, cond = 0, condH = 0
  ;(nodes || []).forEach(n => { const h = Number(n.hours) || 0; total += h; if (n.condition) { cond++; condH += h } })
  return { total, cond, min: total - condH }
}
const slaDays = h => (h >= 24 ? `约 ${fmtN(h / 24, 1)} 天` : '不足 1 天')
const stepColor = { handle: '#64748b', approve: '#1677ff', review: '#16a34a', supervise: '#d97706' }

// 流程图式紧凑步骤条：实线=必经节点，虚线=条件节点，颜色区分节点类型
function FlowSteps({ nodes }) {
  return <span style={{ display: 'inline-flex', flexWrap: 'wrap', alignItems: 'center', gap: 4 }}>
    {(nodes || []).map((n, i) => {
      const c = stepColor[n.kind] || stepColor.approve
      const kind = flowKindOpts.find(x => x.v === n.kind)?.n || '审批签核'
      return <React.Fragment key={i}>
        {i > 0 && <span style={{ color: '#94a3b8', fontSize: 12 }}>›</span>}
        <span title={`${kind} · ${n.role || '不限角色'} · ${Number(n.hours) || 0}h${n.condition ? ' · 条件节点' : ''}`}
          style={{ padding: '1px 8px', fontSize: 12, lineHeight: '18px', borderRadius: 10, border: `1px ${n.condition ? 'dashed' : 'solid'} ${c}`, color: c, background: '#fff', whiteSpace: 'nowrap' }}>
          {i + 1}. {n.name || n.key || '未命名'}<span style={{ opacity: .7, marginLeft: 4 }}>{Number(n.hours) || 0}h</span>
        </span>
      </React.Fragment>
    })}
  </span>
}

const quickNodeTpls = [
  { key: 'safety_check', name: '安全复核', role: '厂长 / 安全员', roleCode: 'plant_mgr', hours: 4, kind: 'approve', condition: '' },
  { key: 'region_audit', name: '区域会签', role: '区域负责人', roleCode: 'region', hours: 12, kind: 'approve', condition: '' },
  { key: 'group_review', name: '集团复核', role: '集团负责人', roleCode: 'group', hours: 24, kind: 'approve', condition: 'amount >= threshold' },
  { key: 'verify', name: '验收销号', role: '厂长', roleCode: 'plant_mgr', hours: 8, kind: 'review', condition: '' },
]

function Flows() {
  const { can } = useBiz()
  const st = useLoad(() => biz.get('/config/wf/flows'), [])
  const [adding, setAdding] = useState(false)
  const editable = can('config.edit')
  if (!st.data) return <Loading st={st} />
  return <>
    <div className="biz-bar" style={{ marginBottom: 12 }}>
      <div className="biz-alert" style={{ flex: 1, marginBottom: 0 }}>
        审批流引擎已支持<b>节点增删、顺序调整、审批角色级别、条件跳过</b>与<b>动态采购金额阈值</b>；保存后即时驱动工单、周期任务、运行日报与采购审批。
      </div>
      {editable && <Btn kind="pri" onClick={() => setAdding(true)}>+ 新增审批流</Btn>}
    </div>
    <Card flush title="流程总览" ext={<span className="biz-muted">总标准 SLA 为各节点时限自动累计 · 点击行定位到流程</span>}>
      <Table rowKey="code" rows={st.data} empty="暂无审批流" onRow={f => document.getElementById(`flow-${f.code}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' })} columns={[
        { k: 'name', t: '流程', r: f => <span><b>{f.name}</b> <span className="biz-muted">{f.code}</span></span> },
        { k: 'biz', t: '适用业务' },
        { k: 'nodes', t: '节点数', num: true, r: f => (f.nodes || []).length },
        { k: 'sla', t: '总标准 SLA 时限', num: true, r: f => {
          const x = flowSla(f.nodes)
          return <span title={x.cond ? `含 ${x.cond} 个条件节点，条件均不触发时最短 ${fmtN(x.min, 1)} h` : '全部为必经节点'}>
            <b>{fmtN(x.total, 1)}</b> h <span className="biz-muted" style={{ fontSize: 12 }}>{slaDays(x.total)}</span></span>
        } },
        { k: 'steps', t: '流程步骤条', r: f => <FlowSteps nodes={f.nodes} /> },
        { k: 'enabled', t: '引擎', r: f => f.enabled === false ? <Tag c="gray">停用</Tag> : <Tag c="green">启用</Tag> },
      ]} />
    </Card>
    <div style={{ height: 12 }} />
    {st.data.map(f => <div key={f.code || f.id} id={`flow-${f.code}`}><FlowCard f={f} editable={editable} onSaved={st.reload} /></div>)}
    {adding && <NewFlowModal onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload() }} />}
  </>
}

function NewFlowModal({ onClose, onDone }) {
  const [f, setF] = useState({ code: '', name: '', biz: '', purchaseThreshold: '50000', autoSuperviseHours: '24' })
  const [run, busy] = useAct()
  const submit = () => {
    if (!/^[A-Za-z][A-Za-z0-9_]*$/.test(f.code.trim()) || !f.name.trim()) return window.alert('流程编码（字母开头）和名称必填')
    run(() => biz.post('/config/wf/flows', {
      code: f.code.trim(),
      name: f.name.trim(),
      biz: f.biz.trim() || '自定义审批流程',
      purchaseThreshold: Number(f.purchaseThreshold) || 0,
      autoSuperviseHours: Number(f.autoSuperviseHours) || 24,
      nodes: [
        { key: 'start_handle', name: '发起办理', role: '运行班组', roleCode: 'operator', hours: 8, kind: 'handle' },
        { key: 'final_approve', name: '审核通过', role: '厂长', roleCode: 'plant_mgr', hours: 12, kind: 'review' },
      ],
    }), '审批流已创建').then(r => r && onDone())
  }
  return <Modal title="新增审批流程" width={520} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>创建</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="流程编码" req hint="字母开头，仅含字母数字下划线"><Input value={f.code} onChange={v => setF(x => ({ ...x, code: v }))} placeholder="如 emergency_wo" /></Field>
      <Field label="流程名称" req><Input value={f.name} onChange={v => setF(x => ({ ...x, name: v }))} placeholder="如 应急抢修流程" /></Field>
      <Field label="适用业务说明"><Input value={f.biz} onChange={v => setF(x => ({ ...x, biz: v }))} /></Field>
      <Field label="金额阈值（元）"><Input type="number" min="0" value={f.purchaseThreshold} onChange={v => setF(x => ({ ...x, purchaseThreshold: v }))} /></Field>
      <Field label="超时督办阈值（小时）"><Input type="number" min="0" max="720" value={f.autoSuperviseHours} onChange={v => setF(x => ({ ...x, autoSuperviseHours: v }))} /></Field>
    </div>
  </Modal>
}

function FlowCard({ f, editable, onSaved }) {
  const init = () => ({
    name: f.name || '',
    remark: f.remark || '',
    enabled: f.enabled ?? true,
    allowSkip: f.allowSkip ?? true,
    purchaseThreshold: String(f.purchaseThreshold ?? 0),
    autoSuperviseHours: String(f.autoSuperviseHours ?? 24),
    nodes: (f.nodes || []).map(n => ({
      ...n,
      roleCode: n.roleCode || '',
      condition: n.condition || '',
      kind: n.kind || 'approve',
      hours: String(n.hours ?? 0),
    })),
  })
  const [s, setS] = useState(init)
  const [sim, setSim] = useState({ amount: '30000', priority: '2', overdue: false, result: null })
  const [run, busy] = useAct()
  useEffect(() => setS(init()), [f]) // eslint-disable-line
  const setNode = (i, p) => setS(x => ({ ...x, nodes: x.nodes.map((n, j) => j === i ? { ...n, ...p } : n) }))
  const moveNode = (i, d) => setS(x => {
    const arr = [...x.nodes]; const j = i + d
    if (j < 0 || j >= arr.length) return x
    ;[arr[i], arr[j]] = [arr[j], arr[i]]
    return { ...x, nodes: arr }
  })
  const removeNode = i => setS(x => x.nodes.length <= 1 ? x : { ...x, nodes: x.nodes.filter((_, j) => j !== i) })
  const addNode = tpl => setS(x => {
    let idx = x.nodes.length + 1
    let k = tpl?.key || ('step_' + idx)
    while (x.nodes.some(n => n.key === k)) { idx++; k = (tpl?.key || 'step') + '_' + idx }
    const node = tpl ? { ...tpl, key: k, hours: String(tpl.hours) }
      : { key: k, name: '自定义审批' + idx, role: '区域负责人', roleCode: 'region', hours: '12', condition: '', kind: 'approve' }
    return { ...x, nodes: [...x.nodes, node] }
  })
  const dup = useMemo(() => { const c = {}; s.nodes.forEach(n => { const k = (n.key || '').trim(); if (k) c[k] = (c[k] || 0) + 1 }); return c }, [s.nodes])
  const badH = n => { const h = Number(n.hours); return n.hours === '' || isNaN(h) || h < 0 || h > 720 }
  const sla = flowSla(s.nodes)
  const total = sla.total
  const save = () => {
    if (!s.nodes.length) return window.alert('流程至少保留 1 个节点')
    for (const [i, n] of s.nodes.entries()) {
      const k = (n.key || '').trim()
      if (!/^[A-Za-z][A-Za-z0-9_]*$/.test(k)) return window.alert(`第 ${i + 1} 步节点标识须以字母开头`)
      if (dup[k] > 1) return window.alert(`节点标识「${k}」重复`)
      if (!n.name.trim() || badH(n)) return window.alert(`节点「${k}」名称必填，时限需在 0~720 小时之间`)
    }
    const thr = Number(s.purchaseThreshold)
    const sup = Number(s.autoSuperviseHours)
    if (isNaN(thr) || thr < 0) return window.alert('采购金额阈值不能为负')
    if (isNaN(sup) || sup < 0 || sup > 720) return window.alert('超时督办阈值须在 0~720 小时之间')
    run(() => biz.put(`/config/wf/flows/${f.code}`, {
      name: s.name,
      remark: s.remark,
      enabled: s.enabled,
      allowSkip: s.allowSkip,
      purchaseThreshold: thr,
      autoSuperviseHours: sup,
      nodes: s.nodes.map(n => ({
        key: n.key.trim(), name: n.name.trim(), role: (n.role || '').trim(),
        roleCode: n.roleCode || '', hours: Number(n.hours), condition: n.condition || '', kind: n.kind || 'approve',
      })),
    }), '流程配置已保存并生效').then(r => r && onSaved())
  }
  const simulate = () => {
    run(() => biz.post(`/config/wf/flows/${f.code}/simulate`, {
      amount: Number(sim.amount) || 0,
      priority: Number(sim.priority) || 2,
      overdue: sim.overdue,
    })).then(r => r && setSim(x => ({ ...x, result: r })))
  }
  const showThreshold = f.code === 'purchase' || s.nodes.some(n => n.condition === 'amount >= threshold')
  return <Card flush title={<>{f.name} <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>{f.code} · {f.biz}</span></>} ext={<>
    <Tag c={s.enabled ? 'green' : 'gray'}>{s.enabled ? '引擎启用' : '引擎停用'}</Tag>
    {f.version > 0 && <span className="biz-muted">v{f.version} · {f.updater || '--'} {fmtT(f.updatedAt)}</span>}
    <span title={sla.cond ? `含 ${sla.cond} 个条件节点，条件均不触发时最短 ${fmtN(sla.min, 1)} h` : '全部为必经节点'}>总标准 SLA 时限 <b>{fmtN(total, 1)}</b> h</span>
    {editable && <><Btn sm onClick={() => setS(init())}>重置</Btn><Btn sm kind="pri" disabled={busy} onClick={save}>保存生效</Btn></>}
  </>}>
    <div style={{ padding: '10px 16px', borderBottom: '1px solid #eef2f6', display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
      <span className="biz-muted" style={{ fontSize: 12 }}>流程预览</span><FlowSteps nodes={s.nodes} />
    </div>
    <Table rowKey="i" rows={s.nodes.map((n, i) => ({ ...n, i }))} columns={[
      { k: 'i', t: '步骤', w: 54, r: n => n.i + 1 },
      { k: 'key', t: '节点标识', w: 130, r: n => editable ? <Input bad={!n.key.trim() || dup[n.key.trim()] > 1} value={n.key} onChange={v => setNode(n.i, { key: v })} style={{ width: 120 }} /> : <code>{n.key}</code> },
      { k: 'name', t: '节点名称', w: 140, r: n => editable ? <Input bad={!n.name.trim()} value={n.name} onChange={v => setNode(n.i, { name: v })} style={{ width: 130 }} /> : n.name },
      { k: 'kind', t: '类型', w: 110, r: n => editable ? <Select value={n.kind} onChange={v => setNode(n.i, { kind: v })} options={flowKindOpts} /> : (flowKindOpts.find(x => x.v === n.kind)?.n || n.kind) },
      { k: 'roleCode', t: '校验角色', w: 125, r: n => editable ? <Select value={n.roleCode} onChange={v => setNode(n.i, { roleCode: v })} options={flowRoleOpts} /> : (flowRoleOpts.find(x => x.v === n.roleCode)?.n || '不限制') },
      { k: 'role', t: '角色说明', r: n => editable ? <Input value={n.role} onChange={v => setNode(n.i, { role: v })} style={{ width: 150 }} /> : n.role },
      { k: 'hours', t: '时限(h)', w: 96, r: n => editable ? <Input type="number" min="0" max="720" step="any" bad={badH(n)} value={n.hours} onChange={v => setNode(n.i, { hours: v })} style={{ width: 80 }} /> : n.hours },
      { k: 'condition', t: '流转条件', w: 140, r: n => editable ? <Select value={n.condition} onChange={v => setNode(n.i, { condition: v })} options={flowCondOpts} /> : (flowCondOpts.find(x => x.v === n.condition)?.n || '必经') },
      ...(editable ? [{ k: 'op', t: '顺序/操作', w: 120, r: n => <span style={{ display: 'flex', gap: 3 }}>
        <Btn sm disabled={n.i === 0} onClick={() => moveNode(n.i, -1)} title="上移">↑</Btn>
        <Btn sm disabled={n.i === s.nodes.length - 1} onClick={() => moveNode(n.i, 1)} title="下移">↓</Btn>
        <Btn sm kind="danger" disabled={s.nodes.length <= 1} onClick={() => removeNode(n.i)} title="删除">×</Btn>
      </span> }] : []),
    ]} />
    <div style={{ padding: '10px 16px', display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center', borderTop: '1px solid #eef2f6' }}>
      {editable && <>
        <Btn sm kind="pri" onClick={() => addNode(null)}>+ 添加节点</Btn>
        <Select value="" onChange={k => { const t = quickNodeTpls.find(x => x.key === k); if (t) addNode(t) }} all="快捷插入常用节点…" options={quickNodeTpls.map(x => ({ v: x.key, n: `${x.name}（${x.hours}h）` }))} style={{ width: 170 }} />
      </>}
      {showThreshold && <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
        <span className="biz-muted">采购高额阈值(元):</span>
        <Input disabled={!editable} type="number" min="0" value={s.purchaseThreshold} onChange={v => setS(x => ({ ...x, purchaseThreshold: v }))} style={{ width: 110 }} />
      </span>}
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
        <span className="biz-muted">超时督办(h):</span>
        <Input disabled={!editable} type="number" min="0" max="720" value={s.autoSuperviseHours} onChange={v => setS(x => ({ ...x, autoSuperviseHours: v }))} style={{ width: 80 }} />
      </span>
      <Check disabled={!editable} checked={s.allowSkip} onChange={v => setS(x => ({ ...x, allowSkip: v }))}>条件不满足自动跳过</Check>
      <Check disabled={!editable} checked={s.enabled} onChange={v => setS(x => ({ ...x, enabled: v }))}>启用配置化引擎</Check>
    </div>
    {editable && <div style={{ padding: '0 16px 10px' }}><Input value={s.remark} onChange={v => setS(x => ({ ...x, remark: v }))} placeholder="变更说明（选填）" style={{ width: '100%' }} /></div>}
    <div style={{ padding: '8px 16px 12px', background: '#f8fafc', borderTop: '1px solid #eef2f6', display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
      <span className="biz-muted" style={{ fontSize: 12 }}>路径试算：</span>
      {f.code === 'purchase' && <Input type="number" value={sim.amount} onChange={v => setSim(x => ({ ...x, amount: v }))} placeholder="测试金额" style={{ width: 110 }} />}
      {f.code === 'workorder' && <Select value={sim.priority} onChange={v => setSim(x => ({ ...x, priority: v }))} options={[{ v: '1', n: '紧急(×0.5)' }, { v: '2', n: '重要(×1)' }, { v: '3', n: '一般(×1.5)' }]} style={{ width: 120 }} />}
      {f.code === 'task' && <Check checked={sim.overdue} onChange={v => setSim(x => ({ ...x, overdue: v }))}>模拟超时</Check>}
      <Btn sm disabled={busy} onClick={simulate}>试算已保存配置</Btn>
      {sim.result && <span style={{ fontSize: 12 }}>
        生效步骤：{(sim.result.activeNodes || []).map(n => n.name).join(' → ')}（共 {sim.result.effectiveHours}h）
        {sim.result.skippedKeys?.length > 0 && <span className="biz-muted"> · 自动跳过：{sim.result.skippedKeys.join(', ')}</span>}
      </span>}
    </div>
  </Card>
}

// ---------------------------------------------------------------- 报表模板
const tplCats = ['日报', '周报', '月报', '专题']
const periodName = { daily: '近 7 天（日）', weekly: '近 14 天（日）', monthly: '近 30 天（日）' }
const chartName = { line: '折线图', bar: '柱状图', table: '表格' }

function ReportTpls() {
  const { can } = useBiz()
  const st = useLoad(() => biz.get('/config/report-tpls'), [])
  const ms = useLoad(() => biz.get('/config/metrics'), [])
  const [edit, setEdit] = useState(null)
  const [view, setView] = useState(null)
  const editable = can('config.edit')
  const mName = useMemo(() => Object.fromEntries((ms.data || []).map(m => [m.code, m.name])), [ms.data])
  return <>
    <Card flush title="报表模板" ext={<>
      <span className="biz-muted">基于化验录入与运行日报数据生成</span>
      {editable && <Btn kind="pri" disabled={!ms.data} onClick={() => setEdit({})}>+ 新增模板</Btn>}
    </>}>
      {!st.data ? <Loading st={st} /> : <Table rows={st.data} empty="暂无报表模板" columns={[
        { k: 'name', t: '模板名称' }, { k: 'category', t: '类别', r: t => <Tag c="blue">{t.category}</Tag> },
        { k: 'period', t: '统计周期', r: t => periodName[t.period] || t.period },
        { k: 'metrics', t: '指标', r: t => <span className="biz-chips">{(t.metrics || '').split(',').filter(Boolean).map(c => <Tag key={c} c="gray">{mName[c] || c}</Tag>)}</span> },
        { k: 'chart', t: '展示', r: t => chartName[t.chart] || t.chart },
        { k: 'enabled', t: '状态', r: t => t.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
        { k: 'updater', t: '维护人' },
        { k: 'op', t: '操作', r: t => <span style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="pri" onClick={() => setView(t)}>预览</Btn>{editable && <Btn sm kind="link" onClick={() => setEdit(t)}>编辑</Btn>}</span> },
      ]} />}
    </Card>
    {edit && ms.data && <TplEdit t={edit} metrics={ms.data} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
    {view && <TplPreview t={view} onClose={() => setView(null)} />}
  </>
}

function TplEdit({ t, metrics, onClose, onDone }) {
  const [f, setF] = useState({ name: t.name || '', category: t.category || '日报', period: t.period || 'daily', chart: t.chart || 'line', enabled: t.enabled ?? true, remark: t.remark || '' })
  const [sel, setSel] = useState(() => new Set((t.metrics || '').split(',').filter(Boolean)))
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const groups = useMemo(() => { const g = {}; metrics.forEach(m => { (g[m.group || '其他'] ||= []).push(m) }); return Object.entries(g) }, [metrics])
  const toggle = (c, on) => setSel(s => { const n = new Set(s); on ? n.add(c) : n.delete(c); return n })
  const submit = () => {
    if (!f.name.trim()) return window.alert('模板名称必填')
    if (!sel.size) return window.alert('请至少选择一个指标')
    const body = { ...f, name: f.name.trim(), metrics: metrics.map(m => m.code).filter(c => sel.has(c)) }
    run(() => t.id ? biz.put(`/config/report-tpls/${t.id}`, body) : biz.post('/config/report-tpls', body), '模板已保存').then(r => r && onDone())
  }
  return <Modal title={t.id ? '编辑报表模板' : '新增报表模板'} width={720} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="模板名称" req><Input {...b('name')} /></Field>
      <Field label="类别"><Select {...b('category')} options={tplCats} /></Field>
      <Field label="统计周期"><Select {...b('period')} options={Object.entries(periodName).map(([v, n]) => ({ v, n }))} /></Field>
      <Field label="展示方式"><Select {...b('chart')} options={Object.entries(chartName).map(([v, n]) => ({ v, n }))} /></Field>
      <Field label={`指标（已选 ${sel.size}）`} req full>
        {groups.map(([g, list]) => <div key={g} style={{ marginBottom: 8 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>{g}
            <a style={{ marginLeft: 8 }} onClick={() => list.forEach(m => toggle(m.code, true))}>全选</a>
            <a style={{ marginLeft: 8 }} onClick={() => list.forEach(m => toggle(m.code, false))}>清空</a></div>
          <div className="biz-chips">{list.map(m => <Check key={m.code} checked={sel.has(m.code)} onChange={v => toggle(m.code, v)}>
            {m.name}{m.unit ? `（${m.unit}）` : ''}</Check>)}</div>
        </div>)}
      </Field>
      <Field label="说明" full><Input {...b('remark')} /></Field>
      <Field full><Check checked={f.enabled} onChange={v => setF(x => ({ ...x, enabled: v }))}>启用</Check></Field>
    </div>
  </Modal>
}

function TplPreview({ t, onClose }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  useEffect(() => { if (!plantId && plants[0]) setPlantId(String(plants[0].id)) }, [plants]) // eslint-disable-line
  const st = useLoad(() => plantId ? biz.get(`/config/report-tpls/${t.id}/preview`, { plantId }) : Promise.resolve(null), [plantId, t.id])
  const d = st.data
  const chart = useMemo(() => {
    if (!d || d.tpl?.chart === 'table' || !d.series?.length) return null
    const type = d.tpl?.chart === 'bar' ? 'bar' : 'line'
    return light({
      legend: { data: d.series.map(s => s.name), type: 'scroll' },
      grid: { left: 56, right: 20, top: 40, bottom: 28 },
      xAxis: { type: 'category', data: d.days.map(x => String(x).slice(5)) }, yAxis: { type: 'value' },
      series: d.series.map(s => ({ name: s.name, type, smooth: true, connectNulls: true, data: s.values })),
    })
  }, [d])
  return <Drawer title={`报表预览 · ${t.name}`} width={1000} onClose={onClose}>
    <div className="biz-bar">
      <PlantSelect plants={plants} all={false} value={plantId} onChange={setPlantId} />
      <div className="biz-sp" />{d && <span className="biz-muted">{d.plantName} · 生成于 {d.generatedAt}</span>}
    </div>
    {!plants.length ? <div className="biz-alert biz-warn">当前组织下没有厂站。</div> : !d ? <Loading st={st} /> : <>
      <div className="biz-stats">
        <Stat k="统计天数" v={d.days?.length} unit="天" />
        <Stat k="指标数" v={d.series?.length} />
        <Stat k="超限天次" v={(d.series || []).reduce((a, s) => a + (s.over || 0), 0)} color={(d.series || []).some(s => s.over) ? '#dc2626' : '#16a34a'} />
      </div>
      {chart && <Card title={chartName[d.tpl.chart] || '趋势'}><div className="biz-chart" style={{ height: 340 }}><Chart option={chart} /></div></Card>}
      <Card flush title="指标汇总">
        <Table rowKey="code" rows={d.series} rowClass={s => s.over > 0 && 'biz-row-over'} columns={[
          { k: 'name', t: '指标' }, { k: 'group', t: '来源', r: s => <Tag c={s.group === '化验' ? 'purple' : 'blue'}>{s.group}</Tag> }, { k: 'unit', t: '单位' },
          { k: 'avg', t: '均值', num: true, r: s => fmtN(s.avg, 3) }, { k: 'max', t: '最大', num: true, r: s => fmtN(s.max, 3) }, { k: 'min', t: '最小', num: true, r: s => fmtN(s.min, 3) },
          { k: 'limit', t: '限值', num: true, r: s => s.limit > 0 ? '≤ ' + s.limit : '--' },
          { k: 'over', t: '超限天数', num: true, r: s => s.over ? <span className="biz-over">{s.over}</span> : 0 },
        ]} />
      </Card>
      {d.tpl?.chart === 'table' && <Card flush title="逐日明细">
        <Table rowKey="day" rows={d.days.map((day, i) => ({ day, i }))} columns={[
          { k: 'day', t: '日期', w: 110 },
          ...d.series.map(s => ({ k: s.code, t: s.name + (s.unit ? `（${s.unit}）` : ''), num: true,
            r: r => { const v = s.values[r.i]; return <span className={s.limit > 0 && v > s.limit ? 'biz-over' : ''}>{fmtN(v, 3)}</span> } })),
        ]} />
      </Card>}
    </>}
  </Drawer>
}
