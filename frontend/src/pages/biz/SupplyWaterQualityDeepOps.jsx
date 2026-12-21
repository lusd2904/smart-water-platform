import React, { useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Field, Input, Area, Select, Check, PlantSelect, FilterBar, toast,
} from './kit'

const QUALITY = {
  raw: {
    name: '原水多水源联调',
    hint: '预测氯化物超过 250 mg/L、氨氮超过 0.5 mg/L 或嗅味超过 3 级的水源不可分配。许可量与需求量使用相同体积单位。',
    fields: [
      ['name', '调度方案', 'text'], ['demand', '需求量（立方米）', 'number'],
      ['sources', '水源预测及许可明细', 'json', 'JSON 数组：每项填写 name、chloride、ammonia、odor、quota（许可总量）、used（累计取水量）；系统重算 allocation（分配量）。'],
      ['allocate', '执行自动分配', 'bool'],
    ],
    results: [['allocated', '可分配量（立方米）'], ['status', '预警状态']],
  },
  residual: {
    name: '余氯与水龄',
    hint: '一级衰减模型 C=C₀×exp(-k×t)，用于运行估算；正式水质结论仍需现场采样验证。',
    fields: [
      ['site', '监测点', 'text'], ['initial', '出厂余氯（mg/L）', 'number'],
      ['decay', '一级衰减系数（每小时）', 'number'], ['age', '水龄（小时）', 'number'],
      ['conclude', '提交达标结论', 'bool'], ['dispatch', '派发冲洗补氯任务', 'bool'],
    ],
    results: [['residual', '末梢余氯（mg/L）'], ['status', '水质状态'], ['task', '处置任务']],
  },
  dosing: {
    name: '加药、加氯与滤池前馈',
    hint: '系统按原水浊度、氨氮与滤池水头损失计算建议；安全范围为混凝 5–50 mg/L、加氯 0.3–4 mg/L、反冲洗 5–15 分钟，超限禁止审批下发。',
    fields: [
      ['process', '工艺', 'select', ['混凝加药', '加氯消毒', '滤池反冲洗']],
      ['current', '当前运行值', 'number'], ['turbidity', '原水浊度（NTU）', 'number'],
      ['ammonia', '原水氨氮（mg/L）', 'number'], ['headLoss', '滤池水头损失（米）', 'number'],
      ['approved', '审批并下发', 'bool'],
    ],
    results: [['suggested', '前馈建议'], ['minimum', '安全下限'], ['maximum', '安全上限'], ['approved', '审批状态']],
  },
}
const valueText = value => value == null || value === '' ? '--' : typeof value === 'object' ? JSON.stringify(value) : String(value)
function Cell({ value, flag }) {
  if (typeof value === 'boolean') return <Tag c={value ? 'green' : 'gray'}>{value ? '已完成' : '未完成'}</Tag>
  if (flag) return <Tag c={String(value).includes('预警') || String(value).includes('拦截') ? 'red' : 'green'}>{valueText(value)}</Tag>
  return <span style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{valueText(value)}</span>
}

// 两个页面共享筛选、受控编辑和门禁提示，业务定义均来自各页字段目录。
export function SupplyDeepWorkspace({ title, groups }) {
  const [tab, setTab] = useState(Object.keys(groups)[0])
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const plants = usePlants()
  const [run, busy] = useAct()
  const spec = groups[tab]
  const st = useLoad(() => biz.get('/t61-supply-deep/' + tab, { plantId }), [tab, plantId])
  const rows = st.data || []
  const field = spec.fields[0][0]
  const set = (key, value) => setForm(previous => ({ ...previous, [key]: value }))
  const open = row => setForm(row ? { ...row } : { plantId, ...(tab === 'dosing' ? { process: '混凝加药' } : {}) })
  const save = () => {
    if (!form.plantId) { toast.err('请选择厂站'); return }
    const body = { ...form, plantId: Number(form.plantId) }
    for (const [key, , type] of spec.fields) {
      if (type === 'number') {
        body[key] = form[key] === '' || form[key] == null ? null : Number(form[key])
        if (body[key] != null && !Number.isFinite(body[key])) { toast.err('数值格式无效'); return }
      }
      if (type === 'bool') body[key] = !!form[key]
      if (type === 'json') {
        try { if (!Array.isArray(JSON.parse(form[key] || ''))) throw new Error() }
        catch { toast.err('明细须填写有效的 JSON 数组'); return }
      }
    }
    run(async () => {
      const path = '/t61-supply-deep/' + tab
      if (form.id) await biz.put(path + '/' + form.id, body)
      else await biz.post(path, body)
      setForm(null)
      st.reload()
    }, '保存成功，门禁校验已通过')
  }
  const missing = st.loading || st.error
  return <>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">{title}</h2><div className="biz-page-s">{spec.hint}</div></div></div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gap: 16 }}>
      <Stat k="当前厂站记录" v={missing ? '--' : rows.length} unit="条" />
      <Stat k="风险预警" v={missing ? '--' : rows.filter(row => row.status?.includes('预警') || row.status?.includes('拦截')).length} unit="条" />
      <Stat k="已派处置任务" v={missing ? '--' : rows.filter(row => row.task).length} unit="条" />
    </div>
    <Tabs value={tab} onChange={setTab} items={Object.entries(groups).map(([k, group]) => ({ k, n: group.name }))} />
    <FilterBar right={<><Btn onClick={st.reload}>刷新</Btn><Btn kind="pri" onClick={() => open()}>新增记录</Btn></>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </FilterBar>
    {st.error && <div className="biz-alert biz-err">读取失败：{st.error}</div>}
    <Card title={spec.name}>
      <Table loading={st.loading} rows={rows} empty="当前范围暂无业务记录" columns={[
        { k: field, t: spec.fields[0][1], r: row => <Cell value={row[field]} /> },
        { k: 'plantId', t: '厂站', r: row => plants.find(p => p.id === row.plantId)?.name || '--' },
        ...spec.results.map(([k, t]) => ({ k, t, r: row => <Cell value={row[k]} flag={k === 'status'} /> })),
        { k: 'op', t: '操作', r: row => <Btn sm onClick={() => open(row)}>查看与办理</Btn> },
      ]} />
    </Card>
    {form && <Modal title={(form.id ? '办理：' : '新建：') + spec.name} onClose={() => !busy && setForm(null)} width={760}
      footer={<><Btn disabled={busy} onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存并校验</Btn></>}>
      <div className="biz-alert">{spec.hint}</div>
      <Field label="所属厂站" req><PlantSelect plants={plants} value={String(form.plantId || '')} onChange={v => set('plantId', v)} /></Field>
      {spec.fields.map(([key, label, type, extra]) => <Field key={key} label={label} hint={type === 'json' ? extra : undefined}>
        {type === 'bool' ? <Check checked={!!form[key]} onChange={v => set(key, v)}>{label}</Check>
          : type === 'select' ? <Select value={form[key]} options={extra} onChange={v => set(key, v)} />
            : type === 'json' ? <Area rows={5} value={form[key] ?? ''} onChange={v => set(key, v)} />
              : <Input type={type} step={type === 'number' ? 'any' : undefined} value={form[key] ?? ''} onChange={v => set(key, v)} />}
      </Field>)}
      {spec.results.map(([key, label]) => <Field key={key} label={label}><Cell value={form[key]} flag={key === 'status'} /></Field>)}
    </Modal>}
  </>
}
export default function SupplyWaterQualityDeepOps() {
  return <SupplyDeepWorkspace title="原水联调、管网水质与工艺前馈" groups={QUALITY} />
}
