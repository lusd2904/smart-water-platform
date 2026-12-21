import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Tabs, FilterBar, PlantSelect, Table, Modal, Field, Input, Select, Btn, toast } from './kit'

const tabs = [{ k: 'cost-audits', n: '成本监审' }, { k: 'tariff-plans', n: '调价审批' }, { k: 'hearing-records', n: '听证记录' }, { k: 'subsidy-claims', n: '亏损补贴' }]
const number = v => Number.isFinite(Number(v)) ? Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 2 }) : '—'
const schemas = {
  'cost-audits': [['auditNo', '监审编号'], ['periodYear', '监审年度', 'number'], ['permittedCostWan', '准许成本（万元）', 'number'], ['effectiveAssetWan', '有效资产（万元）', 'number'], ['returnRatePct', '准许收益率（%）', 'number'], ['preparer', '编制人']],
  'tariff-plans': [['planNo', '方案编号'], ['auditId', '关联监审 ID', 'number'], ['customerClass', '用户类别', 'select'], ['currentPriceYuan', '现行价格（元/m³）', 'number'], ['proposedPriceYuan', '拟调价格（元/m³）', 'number'], ['applicant', '申请人']],
  'hearing-records': [['planId', '调价方案 ID', 'number'], ['hearingNo', '听证编号'], ['venue', '听证地点'], ['attendeeCount', '参会人数', 'number'], ['summary', '听证摘要'], ['heldAt', '听证时间']],
  'subsidy-claims': [['claimNo', '申领编号'], ['policyBasis', '政策依据'], ['amountWan', '补贴金额（万元）', 'number'], ['applicant', '申请人']],
}
const endpoint = tab => '/t68-water-tariff/' + tab
export default function WaterTariffCostOps() {
  const plants = usePlants()
  const [tab, setTab] = useState(tabs[0].k)
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const costs = useLoad(() => biz.get(endpoint('cost-audits'), { plantId }), [plantId])
  const plans = useLoad(() => biz.get(endpoint('tariff-plans'), { plantId }), [plantId])
  const hearings = useLoad(() => biz.get(endpoint('hearing-records'), { plantId }), [plantId])
  const claims = useLoad(() => biz.get(endpoint('subsidy-claims'), { plantId }), [plantId])
  const states = { 'cost-audits': costs, 'tariff-plans': plans, 'hearing-records': hearings, 'subsidy-claims': claims }
  const st = states[tab]; const rows = st.data?.list || []
  const reloadAll = () => [costs, plans, hearings, claims].forEach(x => x.reload())
  const openCreate = () => {
    const pid = plantId || (plants[0]?.id ? String(plants[0].id) : '')
    const base = { plantId: pid }
    if (tab === 'tariff-plans') {
      base.customerClass = '居民生活'
      const firstAudit = (costs.data?.list || []).find(x => !pid || String(x.plantId) === String(pid))
      if (firstAudit) base.auditId = String(firstAudit.id)
    } else if (tab === 'hearing-records') {
      const firstPlan = (plans.data?.list || []).find(x => !pid || String(x.plantId) === String(pid))
      if (firstPlan) base.planId = String(firstPlan.id)
    }
    setForm(base)
    setModal({ type: 'create', tab })
  }
  const action = (row, type) => { setForm(type === 'review' ? { reviewer: '' } : { approver: '' }); setModal({ type, row }) }
  const edit = (k, v) => setForm(f => ({ ...(f || {}), [k]: v }))
  const submit = async () => {
    if (!form || !modal) return
    const ok = await run(async () => {
      const body = { ...form, plantId: Number(form.plantId) }
      for (const k of ['periodYear', 'permittedCostWan', 'effectiveAssetWan', 'returnRatePct', 'auditId', 'currentPriceYuan', 'proposedPriceYuan', 'planId', 'attendeeCount', 'amountWan']) if (body[k] !== undefined) body[k] = Number(body[k])
      if (body.heldAt) body.heldAt = new Date(body.heldAt).toISOString()
      await biz.post(endpoint(modal.tab), body); return true
    })
    if (ok) { toast.ok('记录已提交'); setModal(null); reloadAll() }
  }
  const runAction = async () => {
    if (!form || !modal) return
    const { row, type } = modal
    const path = type === 'review' ? '/cost-audits/' + row.id + '/review' : type === 'approve' ? '/tariff-plans/' + row.id + '/approve' : '/subsidy-claims/' + row.id + '/disburse'
    const ok = await run(async () => { await biz.put('/t68-water-tariff' + path, form); return true })
    if (ok) { toast.ok('流程已完成'); setModal(null); reloadAll() }
  }
  const columns = tab === 'cost-audits' ? [
    { k: 'auditNo', t: '监审编号' }, { k: 'periodYear', t: '年度' }, { k: 'permittedCostWan', t: '准许成本（万元）', r: r => number(r.permittedCostWan), num: true }, { k: 'effectiveAssetWan', t: '有效资产（万元）', r: r => number(r.effectiveAssetWan), num: true }, { k: 'returnRatePct', t: '收益率（%）', r: r => number(r.returnRatePct), num: true }, { k: 'permittedRevWan', t: '准许收入（万元）', r: r => number(r.permittedRevWan), num: true }, { k: 'reviewer', t: '审定人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '待审定' && <Btn sm onClick={() => action(r, 'review')}>审定</Btn> },
  ] : tab === 'tariff-plans' ? [
    { k: 'planNo', t: '方案编号' }, { k: 'customerClass', t: '用户类别' }, { k: 'currentPriceYuan', t: '现价（元/m³）', r: r => number(r.currentPriceYuan), num: true }, { k: 'proposedPriceYuan', t: '拟调价（元/m³）', r: r => number(r.proposedPriceYuan), num: true }, { k: 'applicant', t: '申请人' }, { k: 'approver', t: '批准人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '草稿' && <Btn sm onClick={() => action(r, 'approve')}>批准</Btn> },
  ] : tab === 'hearing-records' ? [
    { k: 'hearingNo', t: '听证编号' }, { k: 'planId', t: '方案 ID' }, { k: 'venue', t: '地点' }, { k: 'attendeeCount', t: '参会人数', num: true }, { k: 'summary', t: '听证摘要' }, { k: 'heldAt', t: '听证时间', r: r => r.heldAt ? new Date(r.heldAt).toLocaleString('zh-CN') : '—' },
  ] : [
    { k: 'claimNo', t: '申领编号' }, { k: 'policyBasis', t: '政策依据' }, { k: 'amountWan', t: '金额（万元）', r: r => number(r.amountWan), num: true }, { k: 'applicant', t: '申请人' }, { k: 'approver', t: '拨付人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '待拨付' && <Btn sm onClick={() => action(r, 'disburse')}>拨付</Btn> },
  ]
  const title = modal?.type === 'create' ? '新增' + tabs.find(x => x.k === modal.tab)?.n : modal?.type === 'review' ? '成本监审审定' : modal?.type === 'approve' ? '调价方案批准' : '财政补贴拨付'
  return <><div className="biz-page-hd"><div><h2 className="biz-page-t">供排水价格成本监审与调价审批</h2><div className="biz-page-s">成本审定、价格听证和政策性亏损补贴拨付</div></div></div><Tabs value={tab} onChange={setTab} items={tabs} /><FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn kind="pri" onClick={openCreate}>新增记录</Btn></FilterBar>{st.error && <div className="biz-alert biz-err">{st.error}</div>}<Table columns={columns} rows={rows} loading={st.loading} empty="暂无记录" />
    {modal && <Modal title={title} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={modal.type === 'create' ? submit : runAction}>提交</Btn></>}>
      {modal.type === 'create' ? <><Field label="厂站"><PlantSelect all={false} plants={plants} value={form?.plantId || ''} onChange={v => edit('plantId', v)} /></Field>{schemas[modal.tab].map(([k, label, kind]) => <Field key={k} label={label}>{kind === 'select' ? <Select value={form?.[k] || '居民生活'} onChange={v => edit(k, v)} options={[{ v: '居民生活', n: '居民生活' }, { v: '非居民', n: '非居民' }, { v: '特种行业', n: '特种行业' }]} /> : <Input type={kind === 'number' ? 'number' : k === 'heldAt' ? 'datetime-local' : 'text'} value={form?.[k] ?? ''} onChange={v => edit(k, v)} />}</Field>)}</> : <Field label={modal.type === 'review' ? '审定人' : '审批人'}><Input value={form?.[modal.type === 'review' ? 'reviewer' : 'approver'] ?? ''} onChange={v => edit(modal.type === 'review' ? 'reviewer' : 'approver', v)} /></Field>}
    </Modal>}</>
}
