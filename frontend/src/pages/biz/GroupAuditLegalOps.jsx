import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar } from './kit'

const tabs = [{ k: 'decisions', n: '三重一大' }, { k: 'issues', n: '内审整改' }, { k: 'bids', n: '阳光招采' }, { k: 'legal', n: '法务合规' }]
const labels = { 待审议: '待审议', 审议中: '审议中', 已通过: '已通过', 待整改: '待整改', 整改中: '整改中', 已销号: '已销号', 正常: '正常', frozen: '冻结核查', 已定标: '已定标', 已废标: '已废标', 办理中: '办理中', 证据整理: '证据整理', 已闭环: '已闭环' }
const route = { decisions: 'decisions', issues: 'issues', bids: 'bids', legal: 'legal' }
const blank = { plantId: '', title: '', category: '重大决策', amountWan: '', partyRecord: '', legalOpinion: '', status: '待审议', owner: '', dueDate: '', evidence: '', auditor: '', reviewer: '', lot: '', bidder: '', ip: '', contact: '', quoteWan: '', checkSign: '', kind: '诉讼', riskLevel: '中', note: '' }
const color = s => ['已通过', '已销号', '已闭环', '已定标'].includes(s) ? 'green' : s === 'frozen' ? 'red' : ['整改中', '正常'].includes(s) ? 'blue' : 'orange'

export default function GroupAuditLegalOps() {
 const plants = usePlants(); const [tab, setTab] = useState('decisions'); const [plantId, setPlantId] = useState(''); const [editing, setEditing] = useState(false); const [form, setForm] = useState(blank); const [tick, setTick] = useState(0); const [act, busy] = useAct()
 const result = useLoad(() => biz.get('/t62-group-audit/' + route[tab], { plantId }), [tab, plantId, tick]); const rows = result.data?.list || []
 const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
 const close = () => { setEditing(false); setForm(blank) }
 const defaultStatus = { decisions: '待审议', issues: '待整改', bids: '正常', legal: '办理中' }
 const create = () => { setForm({ ...blank, plantId: String(plantId || plants[0]?.id || ''), status: defaultStatus[tab] || '待审议' }); setEditing(true) }
 const save = async () => { const body = { ...form, plantId: Number(form.plantId), amountWan: Number(form.amountWan || 0), quoteWan: Number(form.quoteWan || 0) }; const ok = await act(() => form.id ? biz.put('/t62-group-audit/' + route[tab] + '/' + form.id, body) : biz.post('/t62-group-audit/' + route[tab], body), '业务记录已保存'); if (ok) { close(); setTick(t => t + 1) } }
 const columns = useMemo(() => {
  const status = r => <Tag c={color(r.status)} dot>{labels[r.status] || '待审议'}</Tag>
  const op = r => <Btn size="sm" onClick={() => { setForm({ ...blank, ...r }); setEditing(true) }}>查看 / 编辑</Btn>
  if (tab === 'decisions') return [{ k: 'title', t: '事项名称' }, { k: 'category', t: '事项类型' }, { k: 'amountWan', t: '金额（万元）' }, { k: 'status', t: '状态', r: status }, { k: 'op', t: '操作', r: op }]
  if (tab === 'issues') return [{ k: 'title', t: '审计问题' }, { k: 'owner', t: '责任人 / 部门' }, { k: 'dueDate', t: '整改期限' }, { k: 'status', t: '整改状态', r: status }, { k: 'op', t: '操作', r: op }]
  if (tab === 'bids') return [{ k: 'lot', t: '招采标段' }, { k: 'bidder', t: '投标单位' }, { k: 'ip', t: '投标 IP' }, { k: 'contact', t: '联系人' }, { k: 'quoteWan', t: '报价（万元）' }, { k: 'status', t: '定标状态', r: status }, { k: 'op', t: '操作', r: op }]
  return [{ k: 'title', t: '案件名称' }, { k: 'kind', t: '案件类型' }, { k: 'amountWan', t: '涉案金额（万元）' }, { k: 'riskLevel', t: '风险等级' }, { k: 'status', t: '闭环状态', r: status }, { k: 'op', t: '操作', r: op }]
 }, [tab])
 const field = (k, n, type = 'text') => <Field key={k} label={n}><Input type={type} value={form[k]} onChange={v => set(k, v)} /></Field>
 let fields
 if (tab === 'decisions') fields = <>{field('title', '事项名称')}<Field label="事项类型"><Select value={form.category} onChange={v => set('category', v)} options={['重大决策', '重要人事', '重大项目', '大额资金']} /></Field>{field('amountWan', '金额（万元）', 'number')}<Field label="党委前置研究记录"><Area value={form.partyRecord} onChange={v => set('partyRecord', v)} /></Field><Field label="法务合法性审查意见"><Area value={form.legalOpinion} onChange={v => set('legalOpinion', v)} /></Field><Field label="审批状态"><Select value={form.status} onChange={v => set('status', v)} options={[{ v: '待审议', n: '待审议' }, { v: '审议中', n: '审议中' }, { v: '已通过', n: '已通过' }]} /></Field></>
 else if (tab === 'issues') fields = <>{field('title', '审计问题')}{field('owner', '责任人 / 部门')}{field('dueDate', '整改期限')}{field('auditor', '审计员')}{field('reviewer', '整改复核人')}<Field label="整改佐证说明"><Area value={form.evidence} onChange={v => set('evidence', v)} /></Field><Field label="整改状态"><Select value={form.status} onChange={v => set('status', v)} options={[{ v: '待整改', n: '待整改' }, { v: '整改中', n: '整改中' }, { v: '已销号', n: '已销号' }]} /></Field></>
 else if (tab === 'bids') fields = <>{field('lot', '招采标段')}{field('bidder', '投标单位')}{field('ip', '投标 IP')}{field('contact', '联系人')}{field('quoteWan', '报价（万元）', 'number')}{field('checkSign', '纪检核查签字')}<Field label="定标状态"><Select value={form.status} onChange={v => set('status', v)} options={[{ v: '正常', n: '待定标' }, { v: 'frozen', n: '冻结核查' }, { v: '已定标', n: '已定标' }, { v: '已废标', n: '已废标' }]} /></Field></>
 else fields = <>{field('title', '案件名称')}{field('amountWan', '涉案金额（万元）', 'number')}{field('note', '风险说明')}<Field label="案件类型"><Select value={form.kind} onChange={v => set('kind', v)} options={['诉讼', '仲裁', '履约风险']} /></Field><Field label="风险等级"><Select value={form.riskLevel} onChange={v => set('riskLevel', v)} options={['低', '中', '高']} /></Field><Field label="闭环状态"><Select value={form.status} onChange={v => set('status', v)} options={[{ v: '办理中', n: '办理中' }, { v: '证据整理', n: '证据整理' }, { v: '已闭环', n: '已闭环' }]} /></Field></>
 const pending = rows.filter(r => !['已通过', '已销号', '已定标', '已闭环'].includes(r.status)).length
 return <div><Card title="集团审计与法务合规" sub="决策留痕、审计整改、招采预警与案件闭环"><FilterBar><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /><Btn onClick={create}>新建记录</Btn></FilterBar><Tabs items={tabs} value={tab} onChange={setTab} /><div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gap: 12, margin: '14px 0' }}><Stat k="当前记录" v={rows.length} unit="条" /><Stat k="待办事项" v={pending} unit="项" /><Stat k="高风险案件" v={rows.filter(r => r.riskLevel === '高').length} unit="项" /></div><Table columns={columns} rows={rows} loading={result.loading} empty="暂无业务记录" /></Card>{editing && <Modal title={tabs.find(x => x.k === tab).n + '登记'} onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn loading={busy} onClick={save}>保存记录</Btn></>}><Field label="所属厂站"><PlantSelect value={String(form.plantId || '')} onChange={v => set('plantId', v)} plants={plants} all={false} /></Field>{fields}</Modal>}</div>
}
