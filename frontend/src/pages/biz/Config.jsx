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
const typeName = Object.fromEntries(fieldTypes.map(x => [x.v, x.n]))

function Forms() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const category = qs('category')
  const st = useLoad(() => biz.get('/config/forms', { category }), [category])
  const [edit, setEdit] = useState(null)
  const editable = can('config.edit')
  return <>
    <Card flush title="表单设计" ext={<>
      <Select value={category} onChange={v => setQs({ category: v })} all="全部业务" options={formCats} />
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增表单</Btn>}
    </>}>
      {!st.data ? <Loading st={st} /> : <Table rows={st.data} empty="暂无表单" onRow={f => setEdit(f)} columns={[
        { k: 'code', t: '编码', w: 150 }, { k: 'name', t: '表单名称' }, { k: 'category', t: '业务', r: f => <Tag c="blue">{f.category || '--'}</Tag> },
        { k: 'fields', t: '字段数', num: true, r: f => (f.fields || []).length },
        { k: 'req', t: '必填', num: true, r: f => (f.fields || []).filter(x => x.required).length },
        { k: 'version', t: '版本', num: true, r: f => 'v' + (f.version || 1) },
        { k: 'enabled', t: '状态', r: f => f.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
        { k: 'updater', t: '维护人' }, { k: 'updatedAt', t: '更新', r: f => fmtT(f.updatedAt) },
        { k: 'op', t: '操作', r: f => <Btn sm kind="link">{editable ? '设计' : '查看'}</Btn> },
      ]} />}
    </Card>
    {edit && <FormEdit f={edit} ro={!editable} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </>
}

const numS = v => v == null ? '' : String(v)
const toRow = x => ({ key: x.key || '', label: x.label || '', type: x.type || 'text', required: !!x.required, unit: x.unit || '',
  opts: (x.options || []).join('，'), min: numS(x.min), max: numS(x.max), placeholder: x.placeholder || '' })
const splitOpts = s => s.split(/[,，\n]/).map(x => x.trim()).filter(Boolean)
const numOrNull = s => s === '' || isNaN(Number(s)) ? null : Number(s)

function FormEdit({ f, ro, onClose, onDone }) {
  const [base, setBase] = useState({ code: f.code || '', name: f.name || '', category: f.category || formCats[0], enabled: f.enabled ?? true, remark: f.remark || '' })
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
    run(() => f.id ? biz.put(`/config/forms/${f.id}`, body) : biz.post('/config/forms', body), '表单已保存').then(r => r && onDone())
  }
  return <Modal title={f.id ? `${ro ? '查看' : '设计'}表单 · ${f.name}（v${f.version || 1}）` : '新增表单'} width={1180} onClose={onClose}
    footer={ro ? <Btn onClick={onClose}>关闭</Btn> : <><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存（版本 +1）</Btn></>}>
    <div className="biz-form biz-three" style={{ marginBottom: 12 }}>
      <Field label="表单名称" req><Input {...b('name')} /></Field>
      <Field label="编码" hint={f.id ? '编码创建后不可修改' : '留空自动生成'}><Input {...b('code')} disabled={ro || !!f.id} /></Field>
      <Field label="业务分类"><Select {...b('category')} options={formCats} /></Field>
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
      <Card title="实时预览" ext={<span className="biz-muted">{base.name || '未命名表单'}</span>}><FormPreview rows={rows} /></Card>
    </div>
  </Modal>
}

// 预览：按字段配置渲染一张可填写的表单（不提交）
function FormPreview({ rows }) {
  const [v, setV] = useState({})
  const on = k => x => setV(s => ({ ...s, [k]: x }))
  return <div className="biz-form biz-one">
    {rows.map((r, i) => {
      const k = r.key || '_' + i, label = (r.label || '（未命名）') + (r.type === 'number' && r.unit ? `（${r.unit}）` : '')
      const n = Number(v[k]), out = r.type === 'number' && v[k] && ((numOrNull(r.min) != null && n < numOrNull(r.min)) || (numOrNull(r.max) != null && n > numOrNull(r.max)))
      const hint = r.type === 'number' && (r.min !== '' || r.max !== '') ? `范围 ${r.min || '-∞'} ~ ${r.max || '+∞'}` : undefined
      return <Field key={i} label={label} req={r.required} hint={out ? '超出范围' : hint}>
        {r.type === 'select' ? <Select value={v[k]} onChange={on(k)} all="请选择" options={splitOpts(r.opts)} />
          : r.type === 'textarea' ? <Area value={v[k]} onChange={on(k)} placeholder={r.placeholder} />
            : <Input type={r.type === 'number' ? 'number' : r.type === 'date' ? 'date' : 'text'} bad={out} value={v[k]} onChange={on(k)} placeholder={r.placeholder} />}
      </Field>
    })}
  </div>
}

// ---------------------------------------------------------------- 流程配置
function Flows() {
  const { can } = useBiz()
  const st = useLoad(() => biz.get('/config/flows'), [])
  const editable = can('config.edit')
  if (!st.data) return <Loading st={st} />
  return <>
    <div className="biz-alert">节点与业务状态绑定，只能调整节点名称、处理角色和时限（0~720 小时）；工单时限 = 节点时限 × 优先级系数。</div>
    {st.data.map(f => <FlowCard key={f.code || f.id} f={f} editable={editable && f.id > 0} onSaved={st.reload} />)}
  </>
}

function FlowCard({ f, editable, onSaved }) {
  const init = () => ({ name: f.name || '', remark: f.remark || '', nodes: (f.nodes || []).map(n => ({ ...n, hours: String(n.hours ?? 0) })) })
  const [s, setS] = useState(init)
  const [run, busy] = useAct()
  useEffect(() => setS(init()), [f]) // eslint-disable-line
  const setNode = (i, p) => setS(x => ({ ...x, nodes: x.nodes.map((n, j) => j === i ? { ...n, ...p } : n) }))
  const badH = n => { const h = Number(n.hours); return n.hours === '' || isNaN(h) || h < 0 || h > 720 }
  const total = s.nodes.reduce((a, n) => a + (Number(n.hours) || 0), 0)
  const save = () => {
    const bad = s.nodes.find(n => !n.name.trim() || badH(n))
    if (bad) return window.alert(`节点「${bad.key}」名称必填，时限需在 0~720 小时之间`)
    run(() => biz.put(`/config/flows/${f.id}`, { name: s.name, remark: s.remark, nodes: s.nodes.map(n => ({ key: n.key, name: n.name.trim(), role: (n.role || '').trim(), hours: Number(n.hours) })) }), '流程已保存')
      .then(r => r && onSaved())
  }
  return <Card flush title={<>{f.name} <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>{f.code} · {f.biz}</span></>} ext={<>
    {f.id > 0 ? <span className="biz-muted">v{f.version} · {f.updater || '--'} {fmtT(f.updatedAt)}</span> : <Tag c="gray">系统默认（未落库，只读）</Tag>}
    <span>合计时限 <b>{fmtN(total, 1)}</b> h</span>
    {editable && <><Btn sm onClick={() => setS(init())}>重置</Btn><Btn sm kind="pri" disabled={busy} onClick={save}>保存</Btn></>}
  </>}>
    <Table rowKey="key" rows={s.nodes.map((n, i) => ({ ...n, i }))} columns={[
      { k: 'i', t: '步骤', w: 60, r: n => n.i + 1 }, { k: 'key', t: '节点标识', w: 130, r: n => <code>{n.key}</code> },
      { k: 'name', t: '节点名称', r: n => editable ? <Input bad={!n.name.trim()} value={n.name} onChange={v => setNode(n.i, { name: v })} style={{ width: 180 }} /> : n.name },
      { k: 'role', t: '处理角色', r: n => editable ? <Input value={n.role} onChange={v => setNode(n.i, { role: v })} style={{ width: 220 }} /> : n.role },
      { k: 'hours', t: '时限（小时）', w: 140, r: n => editable ? <Input type="number" min="0" max="720" step="any" bad={badH(n)} value={n.hours} onChange={v => setNode(n.i, { hours: v })} style={{ width: 100 }} /> : n.hours },
    ]} />
    {editable && <div style={{ padding: '10px 16px' }}><Input value={s.remark} onChange={v => setS(x => ({ ...x, remark: v }))} placeholder="变更说明（选填）" style={{ width: '100%' }} /></div>}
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
