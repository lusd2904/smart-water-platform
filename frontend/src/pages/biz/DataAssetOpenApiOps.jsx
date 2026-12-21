import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Tabs, Card, Table, Btn, Stat, FilterBar, PlantSelect, Modal, Field, Input, Select, Check, Tag, toast } from './kit'

const names = { draft: '草稿', registered: '已登记', published: '已挂牌', approved: '已审批', active: '启用', disabled: '停用', dead: '死信待签审', ready: '待投递', replaying: '重放中', monthly: '按月订阅', usage: '按量计费', annual: '按年订阅', water: '水务', tax: '税务', bank: '银行', weather: '气象', housing: '住建', environment: '生态环境', idle: '待升级', gray: '灰度中', rolled_back: '已回滚' }
const tagged = new Set(['status', 'industry', 'billingMode', 'deadLetterState', 'upgradeStatus'])
const bools = new Set(['reviewed', 'costReviewed', 'sensitiveRiskReviewed', 'online', 'criticalAction', 'humanSigned'])
const numberKeys = new Set(['plantId', 'assetId', 'consumerId', 'amount', 'quota', 'benchmarkScore', 'safetyScore', 'percent', 'grayPercent'])
const choices = keys => keys.map(v => ({ v, n: names[v] }))
const F = (k, label, type = 'text', options) => ({ k, label, type, options })
const plant = F('plantId', '归属厂站', 'plant')
const asset = F('assetId', '关联资产', 'asset')
const consumer = F('consumerId', '关联应用', 'consumer')
const secret = F('secret', '签名密钥（至少24位）', 'password')
const columns = (...pairs) => pairs.map(([k, t]) => ({ k, t }))
const action = (title, suffix, fields = [], defaults = {}) => ({ title, suffix, fields, defaults })

// 两个运营页面共用受控表单与错误提示，保留领域各自的接口与动作。
export function OpsWorkspace({ title, sections }) {
  const plants = usePlants()
  const [tab, setTab] = useState(sections[0].k)
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState({})
  const [path, setPath] = useState(null)
  const [run, busy] = useAct()
  const current = sections.find(s => s.k === tab)
  const st = useLoad(async () => {
    const entries = await Promise.all(sections.map(async s => [s.k, await biz.get(s.url, s.scoped ? { plantId } : {})]))
    return Object.fromEntries(entries)
  }, [plantId])
  const rows = st.data?.[tab] || []
  const filtered = rows.filter(r => !status || (r.status || r.upgradeStatus || r.deadLetterState) === status)
  const open = (section, act, row) => {
    const defaults = { ...act.defaults }
    act.fields.forEach(f => { if (!(f.k in defaults)) defaults[f.k] = f.type === 'check' ? false : f.type === 'plant' ? plantId : f.options?.[0]?.v ?? '' })
    setForm(defaults)
    setModal({ section, act, row })
  }
  const submit = () => run(async () => {
    const payload = Object.fromEntries(Object.entries(form).map(([k, v]) => [k, numberKeys.has(k) ? Number(v) : v]))
    if (modal.act.fields.some(f => f.type === 'plant') && !payload.plantId) { toast.err('请选择归属厂站'); return }
    const url = modal.act.url || modal.section.url + (modal.row ? '/' + modal.row.id : '') + (modal.act.suffix || '')
    const result = modal.act.query ? await biz.get(url, { ...payload, plantId }) : modal.row ? await biz.put(url, payload) : await biz.post(url, payload)
    if (modal.act.query) setPath(result?.path || [])
    toast.ok(modal.act.title + '成功')
    setModal(null)
    st.reload()
  })
  const renderCell = (r, k) => {
    const value = r[k]
    if (bools.has(k)) return <Tag c={value ? 'green' : 'orange'}>{value == null ? '--' : value ? '是' : '否'}</Tag>
    if (tagged.has(k)) return <Tag>{names[value] || '未知状态'}</Tag>
    if (k === 'plantId') return plants.find(p => p.id === value)?.name || '--'
    return value == null || value === '' ? '--' : String(value)
  }
  const fieldOptions = f => {
    if (f.type === 'asset') return (st.data?.assets || []).filter(r => !form.plantId || r.plantId === Number(form.plantId)).map(r => ({ v: String(r.id), n: r.name }))
    if (f.type === 'consumer') return (st.data?.consumers || []).map(r => ({ v: String(r.id), n: r.name }))
    return f.options
  }
  return <div className="biz-page">
    <div className="biz-page-hd"><h2 className="biz-page-t">{title}</h2><Btn onClick={st.reload}>刷新</Btn></div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="当前台账记录" v={st.data && !st.error ? rows.length : '--'} unit="条" />
      <Stat k="待处理记录" v={st.data && !st.error ? rows.filter(r => r.status === 'draft' || r.deadLetterState === 'dead' || (r.criticalAction && !r.humanSigned)).length : '--'} unit="条" tone="orange" />
      <Stat k="已完成审批或启用" v={st.data && !st.error ? rows.filter(r => ['registered', 'published', 'approved', 'active'].includes(r.status) || r.humanSigned).length : '--'} unit="条" tone="green" />
    </div>
    <Tabs value={tab} onChange={v => { setTab(v); setStatus(''); setPath(null) }} items={sections.map(s => ({ k: s.k, n: s.title }))} />
    {st.error && <div className="biz-alert biz-err">{st.error}</div>}
    <Card title={current.title}>
      <FilterBar right={<><Btn kind="pri" onClick={() => open(current, { title: '新增' + current.title, fields: current.fields, defaults: current.defaults })}>新增记录</Btn>{current.query && <Btn onClick={() => open(current, current.query)}>检索关联路径</Btn>}</>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Select all="全部状态" value={status} onChange={setStatus} options={choices([...new Set(rows.map(r => r.status || r.upgradeStatus || r.deadLetterState).filter(Boolean))])} />
      </FilterBar>
      <Table rows={filtered} loading={st.loading} columns={[...current.columns.map(c => ({ ...c, r: r => renderCell(r, c.k) })), { k: 'actions', t: '操作', r: r => <div style={{ display: 'flex', gap: 6 }}>{(current.actions || []).filter(a => !a.when || a.when(r)).map(a => <Btn key={a.title} sm loading={busy} onClick={() => open(current, a, r)}>{a.title}</Btn>)}</div> }]} />
      {path && <p>关联路径：{path.length ? path.join(' → ') : '--'}</p>}
    </Card>
    {modal && <Modal title={modal.act.title} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>确认提交</Btn></>}>
      <div className="biz-form">{modal.act.fields.map(f => <Field key={f.k} label={f.label} req={f.type !== 'check'}>
        {f.type === 'plant' ? <PlantSelect plants={plants} all="请选择厂站" value={form[f.k]} onChange={v => setForm(x => ({ ...x, [f.k]: v, assetId: '' }))} />
          : f.type === 'check' ? <Check checked={form[f.k]} onChange={v => setForm(x => ({ ...x, [f.k]: v }))}>{f.label}</Check>
          : fieldOptions(f) ? <Select all="请选择" options={fieldOptions(f)} value={form[f.k]} onChange={v => setForm(x => ({ ...x, [f.k]: v }))} />
          : <Input type={numberKeys.has(f.k) ? 'number' : f.type} value={form[f.k]} onChange={v => setForm(x => ({ ...x, [f.k]: v }))} />}
      </Field>)}</div>
      {!modal.act.fields.length && <p>确认对“{modal.row?.name || '当前记录'}”执行{modal.act.title}？</p>}
    </Modal>}
  </div>
}

const sections = [
  { k: 'assets', title: '数据资产', url: '/t60-data-asset/assets', scoped: true, fields: [plant, F('name', '资产名称'), F('source', '来源系统'), F('ownershipBasis', '权属依据'), F('costVoucher', '成本凭证号')], columns: columns(['name', '资产名称'], ['plantId', '厂站'], ['source', '来源'], ['costVoucher', '成本凭证'], ['classification', '分类分级'], ['costReviewed', '财务复核'], ['sensitiveRiskReviewed', '风险复核'], ['status', '状态']), actions: [action('分类分级与风险复核', '/review', [F('classification', '分类分级', 'select', ['一般数据', '重要数据', '核心数据'].map(v => ({ v, n: v }))), F('sensitiveRiskReviewed', '确认敏感风险复核通过', 'check')])] },
  { k: 'costs', title: '成本凭证', url: '/t60-data-asset/costs', scoped: true, fields: [plant, asset, F('voucherNo', '凭证编号'), F('amount', '归集金额'), F('memo', '成本说明')], columns: columns(['assetId', '关联资产'], ['plantId', '厂站'], ['voucherNo', '凭证编号'], ['amount', '金额'], ['reviewed', '财务复核']), actions: [action('财务复核', '/review')] },
  { k: 'products', title: '数据产品', url: '/t60-data-asset/products', scoped: true, fields: [plant, asset, F('name', '产品名称'), F('contractNo', '合同编号'), F('billingMode', '计费模式', 'select', choices(['monthly', 'usage', 'annual'])), F('quota', '订阅配额')], columns: columns(['name', '产品名称'], ['plantId', '厂站'], ['contractNo', '合同编号'], ['billingMode', '计费模式'], ['quota', '配额'], ['status', '状态']), actions: [action('挂牌发布', '/publish')] },
  { k: 'consumers', title: '开放应用', url: '/t60-openapi/consumers', fields: [F('name', '应用名称'), F('industry', '行业', 'select', choices(['water', 'tax', 'bank', 'weather', 'housing', 'environment'])), secret, F('quota', '调用配额'), F('ipAllowlist', '来源地址白名单')], columns: columns(['name', '应用名称'], ['industry', '行业'], ['keyPrefix', '凭证前缀'], ['quota', '配额'], ['used', '已用'], ['status', '状态']) },
  { k: 'webhooks', title: '回调订阅', url: '/t60-openapi/webhooks', fields: [consumer, F('targetUrl', '公开回调地址'), secret], columns: columns(['consumerId', '应用编号'], ['targetUrl', '回调地址'], ['status', '状态'], ['deadLetterState', '死信状态'], ['lastError', '最近错误']), actions: [action('人工签审并重放', '/replay', [F('humanSigned', '确认人工签审通过', 'check')])] },
]
export default function DataAssetOpenApiOps() { return <OpsWorkspace title="数据资产登记与开放运营" sections={sections} /> }
