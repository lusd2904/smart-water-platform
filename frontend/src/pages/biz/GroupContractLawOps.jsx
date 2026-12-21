import React, { useMemo, useState } from 'react'
import { Btn, Card, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, useAct, useLoad, usePlants, biz } from './kit'
const base = '/t72-contract-law'
const categories = ['特许经营', '工程总包', '运维托管', '大宗采购']
const riskLevels = ['低风险', '中风险', '红线否决']
const empty = { plantId: '', contractId: '', contractNo: '', contractName: '', category: '运维托管', counterparty: '', amountWan: '', riskLevel: '低风险', findings: '', sealType: '合同专用章', breachDesc: '', penaltyWan: '' }
const show = v => v == null || v === '' ? '—' : v
export default function GroupContractLawOps() {
  const plants = usePlants(); const [plantId, setPlantId] = useState(''); const [tab, setTab] = useState('drafts'); const [modal, setModal] = useState(''); const [form, setForm] = useState(empty); const [run, busy] = useAct()
  const params = plantId ? { plantId: Number(plantId) } : {}
  const drafts = useLoad(() => biz.get(base + '/drafts', params), [plantId]); const reviews = useLoad(() => biz.get(base + '/reviews', params), [plantId]); const seals = useLoad(() => biz.get(base + '/seals', params), [plantId]); const breaches = useLoad(() => biz.get(base + '/breaches', params), [plantId])
  const refresh = () => { drafts.reload(); reviews.reload(); seals.reload(); breaches.reload() }
  const contracts = drafts.data?.list || []; const options = useMemo(() => contracts.filter(x => !form.plantId || Number(x.plantId) === Number(form.plantId)).map(x => ({ v: String(x.id), n: x.contractNo + ' · ' + x.contractName + '（' + x.status + '）' })), [contracts, form.plantId])
  const open = type => { setForm({ ...empty, plantId: plantId ? Number(plantId) : (plants[0]?.id || '') }); setModal(type) }
  const patchForm = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const onPlant = v => { setPlantId(v); setForm(f => ({ ...f, plantId: v ? Number(v) : '', contractId: '' })) }
  const submit = async () => {
    const payload = { plantId: Number(form.plantId) }; let path = ''
    if (modal === 'draft') { Object.assign(payload, { contractNo: form.contractNo, contractName: form.contractName, category: form.category, counterparty: form.counterparty, amountWan: Number(form.amountWan) }); path = '/drafts' }
    if (modal === 'review') { Object.assign(payload, { contractId: Number(form.contractId), riskLevel: form.riskLevel, findings: form.findings }); path = '/reviews' }
    if (modal === 'seal') { Object.assign(payload, { contractId: Number(form.contractId), sealType: form.sealType }); path = '/seals' }
    if (modal === 'breach') { Object.assign(payload, { contractId: Number(form.contractId), breachDesc: form.breachDesc, penaltyWan: Number(form.penaltyWan) }); path = '/breaches' }
    const ok = await run(() => biz.post(base + path, payload), '提交成功'); if (ok) { setModal(''); refresh() }
  }
  const action = async (kind, id) => { const tail = kind === 'seals' ? 'approve' : 'close'; const ok = await run(() => biz.put(base + '/' + kind + '/' + Number(id) + '/' + tail, {}), '操作成功'); if (ok) refresh() }
  const tabs = [{ id: 'drafts', title: '合同台账', data: drafts, add: 'draft' }, { id: 'reviews', title: '法务审查', data: reviews, add: 'review' }, { id: 'seals', title: '用印双签', data: seals, add: 'seal' }, { id: 'breaches', title: '违约追责', data: breaches, add: 'breach' }]
  const active = tabs.find(x => x.id === tab); const rows = active.data.data?.list || []; const contract = id => contracts.find(x => Number(x.id) === Number(id))?.contractName || '—'
  const columns = tab === 'drafts' ? [{ k: 'contractNo', t: '合同编号' }, { k: 'contractName', t: '合同名称' }, { k: 'category', t: '类别' }, { k: 'counterparty', t: '相对方' }, { k: 'amountWan', t: '金额（万元）', num: true }, { k: 'drafter', t: '起草人' }, { k: 'status', t: '状态' }] : tab === 'reviews' ? [{ k: 'reviewNo', t: '审查编号' }, { k: 'contractId', t: '合同', r: r => contract(r.contractId) }, { k: 'riskLevel', t: '风险等级' }, { k: 'findings', t: '审查意见', r: r => show(r.findings) }, { k: 'reviewer', t: '审查人' }, { k: 'approved', t: '审查结论', r: r => r.approved ? '通过' : '红线否决' }] : tab === 'seals' ? [{ k: 'sealNo', t: '用印编号' }, { k: 'contractId', t: '合同', r: r => contract(r.contractId) }, { k: 'sealType', t: '印章类型' }, { k: 'applicant', t: '申请人' }, { k: 'approver', t: '审批人', r: r => show(r.approver) }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '待用印审批' && <Btn kind="pri" sm disabled={busy} onClick={() => action('seals', r.id)}>双签审批</Btn> }] : [{ k: 'claimNo', t: '追责编号' }, { k: 'contractId', t: '合同', r: r => contract(r.contractId) }, { k: 'breachDesc', t: '违约事项' }, { k: 'penaltyWan', t: '违约金额（万元）', num: true }, { k: 'proposer', t: '发起人' }, { k: 'verifier', t: '核验人', r: r => show(r.verifier) }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '追责中' && <Btn kind="pri" sm disabled={busy} onClick={() => action('breaches', r.id)}>核验结案</Btn> }]
  return <div><div className="biz-page-hd"><h2>集团涉水合同法务红线与用印闭环</h2></div><FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
    <Card title="合同法务闭环" ext={<Btn kind="pri" onClick={() => open(active.add)}>+ 新建{active.title}</Btn>}><div className="biz-tabs">{tabs.map(t => <button type="button" key={t.id} className={'biz-tab' + (tab === t.id ? ' biz-on' : '')} onClick={() => setTab(t.id)}>{t.title}</button>)}</div><Table columns={columns} rows={rows} loading={active.data.loading} empty="暂无记录" /></Card>
    {modal && <Modal title={'新建' + (tabs.find(x => x.add === modal)?.title || '')} onClose={() => setModal('')} footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交</Btn></>}>
      <Field label="厂站" req><PlantSelect plants={plants} value={String(form.plantId || '')} onChange={onPlant} /></Field>
      {modal === 'draft' && <><Field label="合同编号" req><Input value={form.contractNo} onChange={v => patchForm('contractNo', v)} /></Field><Field label="合同名称" req><Input value={form.contractName} onChange={v => patchForm('contractName', v)} /></Field><Field label="合同类别"><Select value={form.category} onChange={v => patchForm('category', v)} options={categories.map(value => ({ v: value, n: value }))} /></Field><Field label="合同相对方" req><Input value={form.counterparty} onChange={v => patchForm('counterparty', v)} /></Field><Field label="金额（万元）" req><Input type="number" value={form.amountWan} onChange={v => patchForm('amountWan', v)} /></Field></>}
      {modal !== 'draft' && <Field label="合同" req><Select all="请选择合同" value={String(form.contractId || '')} onChange={v => patchForm('contractId', Number(v))} options={options} /></Field>}
      {modal === 'review' && <><Field label="风险等级"><Select value={form.riskLevel} onChange={v => patchForm('riskLevel', v)} options={riskLevels.map(value => ({ v: value, n: value }))} /></Field><Field label="审查意见" req><Input value={form.findings} onChange={v => patchForm('findings', v)} /></Field></>}
      {modal === 'seal' && <Field label="印章类型"><Select value={form.sealType} onChange={v => patchForm('sealType', v)} options={['公章', '合同专用章'].map(value => ({ v: value, n: value }))} /></Field>}
      {modal === 'breach' && <><Field label="违约事项" req><Input value={form.breachDesc} onChange={v => patchForm('breachDesc', v)} /></Field><Field label="违约金额（万元）" req><Input type="number" value={form.penaltyWan} onChange={v => patchForm('penaltyWan', v)} /></Field></>}
    </Modal>}</div>
}
