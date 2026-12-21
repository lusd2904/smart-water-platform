import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Btn, Field, Input, Area, toast, fmtN } from './kit'

const show = v => v == null || v === '' ? '--' : v
const money = v => v == null || v === '' ? '--' : '¥' + fmtN(v, 2)
const initialInvoice = { plantId: '', accountNo: '', billNo: '', idempotencyKey: '', amount: '', taxAmount: '' }

export default function CisEinvoiceClearingOps() {
  const [tab, setTab] = useState('invoice')
  const [plantId, setPlantId] = useState('')
  const plants = usePlants()
  const [run, busy] = useAct()
  const [invoice, setInvoice] = useState(initialInvoice)
  const [batch, setBatch] = useState({ plantId: '', batchNo: '', bankName: '', lines: '[]' })
  const [collection, setCollection] = useState({ plantId: '', channelTxnNo: '', billNo: '', accountNo: '', amount: '' })
  const [hearing, setHearing] = useState({ plantId: '', version: '', oldRate: '', newRate: '' })
  const [preview, setPreview] = useState({ oldRate: '', newRate: '', usage: '' })
  const [review, setReview] = useState({ applicant: '', reviewer: '' })
  const [audit, setAudit] = useState({ fieldChecked: false, reviewer: '', recoveryAmount: '' })
  const [activeId, setActiveId] = useState('')
  const [workflow, setWorkflow] = useState({ action: 'hearing', record: '', approver: '', publicDays: '7' })
  const params = plantId ? { plantId } : {}
  const invoices = useLoad(() => biz.get('/t60-cis-fin/einvoices', params), [plantId, tab])
  const collections = useLoad(() => biz.get('/t60-cis-fin/collections', params), [plantId, tab])
  const rules = useLoad(() => biz.get('/t60-cis-fin/clearing-rules', params), [plantId, tab])
  const hearings = useLoad(() => biz.get('/t60-cis-fin/tariff-hearings', params), [plantId, tab])
  const users = useLoad(() => biz.get('/t60-cis-fin/key-users', params), [plantId, tab])
  const signals = useLoad(() => biz.get('/t60-cis-fin/audit-signals', params), [plantId, tab])
  const reload = () => { invoices.reload(); collections.reload(); rules.reload(); hearings.reload(); users.reload(); signals.reload() }
  const act = async (fn, message) => { const result = await run(fn, message); if (result) reload(); return result }
  const opts = plants.map(p => ({ v: String(p.id), n: p.shortName || p.name }))
  const tabs = [
    { k: 'invoice', n: '数电票管理' },
    { k: 'clearing', n: '银企对账与清分' },
    { k: 'tariff', n: '调价听证与版本' },
    { k: 'audit', n: '大用户稽查线索' },
  ]

  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2>水务营销与财务协同</h2><p className="biz-muted">数电票、银企对账、政策听证与重点用户稽查全过程管理</p></div><Btn onClick={reload}>刷新</Btn></div>
    <div className="biz-bar"><PlantSelect value={plantId} onChange={setPlantId} plants={plants} all="全部厂站" /></div>
    <Tabs items={tabs} value={tab} onChange={setTab} />

    {tab === 'invoice' && <Card title="数电票全生命周期" sub="申请、税务回执签发与红冲留痕">
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>
        <Field label="厂站" req><select className="biz-in" value={invoice.plantId} onChange={e => setInvoice({ ...invoice, plantId: e.target.value })}><option value="">请选择厂站</option>{opts.map(x => <option key={x.v} value={x.v}>{x.n}</option>)}</select></Field>
        <Field label="户号" req><Input value={invoice.accountNo} onChange={v => setInvoice({ ...invoice, accountNo: v })} /></Field>
        <Field label="账单号" req><Input value={invoice.billNo} onChange={v => setInvoice({ ...invoice, billNo: v })} /></Field>
        <Field label="幂等键" req><Input value={invoice.idempotencyKey} onChange={v => setInvoice({ ...invoice, idempotencyKey: v })} /></Field>
        <Field label="票面金额" req><Input type="number" value={invoice.amount} onChange={v => setInvoice({ ...invoice, amount: v })} /></Field>
        <Field label="税额" req><Input type="number" value={invoice.taxAmount} onChange={v => setInvoice({ ...invoice, taxAmount: v })} /></Field>
      </div>
      <div className="biz-bar"><Btn kind="pri" loading={busy} onClick={() => act(() => biz.post('/t60-cis-fin/einvoices', { ...invoice, plantId: Number(invoice.plantId), amount: Number(invoice.amount), taxAmount: Number(invoice.taxAmount) }), '开票申请已提交')}>提交开票申请</Btn></div>
      <Table rows={invoices.data || []} empty="暂无数电票记录" columns={[
        { k: 'invoiceNo', t: '发票号码', r: r => show(r.invoiceNo) }, { k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'billNo', t: '账单号', r: r => show(r.billNo) },
        { k: 'amount', t: '金额', num: true, r: r => money(r.amount) }, { k: 'taxAmount', t: '税额', num: true, r: r => money(r.taxAmount) }, { k: 'status', t: '状态', r: r => show(r.status) },
        { k: 'op', t: '操作', r: r => <span className="biz-actions">{r.status === 'applied' && <Btn sm onClick={() => act(() => biz.post('/t60-cis-fin/einvoices/' + r.id + '/issue'), '税务回执已签发')}>模拟签发</Btn>}{r.status === 'issued' && <Btn sm kind="danger" onClick={() => act(() => biz.post('/t60-cis-fin/einvoices/' + r.id + '/red', { amount: r.amount, taxAmount: r.taxAmount, reason: '业务申请红冲' }), '红冲已登记')}>红冲作废</Btn>}</span> },
      ]} />
    </Card>}

    {tab === 'clearing' && <><Card title="银企流水自动对账" sub="按渠道交易号与账单号双键匹配，差错进入长短款队列">
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>
        <Field label="渠道收款厂站"><select className="biz-in" value={collection.plantId} onChange={e => setCollection({ ...collection, plantId: e.target.value })}><option value="">请选择厂站</option>{opts.map(x => <option key={x.v} value={x.v}>{x.n}</option>)}</select></Field>
        <Field label="渠道交易号"><Input value={collection.channelTxnNo} onChange={v => setCollection({ ...collection, channelTxnNo: v })} /></Field>
        <Field label="账单号"><Input value={collection.billNo} onChange={v => setCollection({ ...collection, billNo: v })} /></Field>
        <Field label="户号"><Input value={collection.accountNo} onChange={v => setCollection({ ...collection, accountNo: v })} /></Field>
        <Field label="渠道金额"><Input type="number" value={collection.amount} onChange={v => setCollection({ ...collection, amount: v })} /></Field>
      </div>
      <div className="biz-bar"><Btn kind="soft" onClick={() => act(() => biz.post('/t60-cis-fin/collections', { ...collection, plantId: Number(collection.plantId), amount: Number(collection.amount) }), '渠道收款已登记')}>登记渠道收款</Btn></div>
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(190px,1fr))' }}>
        <Field label="厂站" req><select className="biz-in" value={batch.plantId} onChange={e => setBatch({ ...batch, plantId: e.target.value })}><option value="">请选择厂站</option>{opts.map(x => <option key={x.v} value={x.v}>{x.n}</option>)}</select></Field>
        <Field label="批次号" req><Input value={batch.batchNo} onChange={v => setBatch({ ...batch, batchNo: v })} /></Field>
        <Field label="银行名称"><Input value={batch.bankName} onChange={v => setBatch({ ...batch, bankName: v })} /></Field>
        <Field label="银行流水 JSON" req hint="字段：channelTxnNo、billNo、accountNo、amount"><Area value={batch.lines} onChange={v => setBatch({ ...batch, lines: v })} rows={3} /></Field>
      </div>
      <div className="biz-bar"><Btn kind="pri" loading={busy} onClick={() => { try { const lines = JSON.parse(batch.lines); act(() => biz.post('/t60-cis-fin/collections/reconcile', { plantId: Number(batch.plantId), batchNo: batch.batchNo, bankName: batch.bankName, lines }), '对账批次已处理') } catch { toast.err('银行流水 JSON 格式无效') } }}>执行自动对账</Btn></div>
      <Table rows={collections.data || []} empty="暂无对账明细" columns={[{ k: 'channelTxnNo', t: '渠道交易号', r: r => show(r.channelTxnNo) }, { k: 'billNo', t: '账单号', r: r => show(r.billNo) }, { k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'amount', t: '应收金额', num: true, r: r => money(r.amount) }, { k: 'bankAmount', t: '银行金额', num: true, r: r => money(r.bankAmount) }, { k: 'status', t: '对账状态', r: r => show(r.status) }, { k: 'exception', t: '差错原因', r: r => show(r.exception) }, { k: 'op', t: '退款复核', r: r => <Btn sm onClick={() => { setActiveId(r.id); act(() => biz.post('/t60-cis-fin/collections/' + r.id + '/refund-review', review), '退款双人复核已登记') }}>复核退款</Btn> }]} />
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}><Field label="退款申请人"><Input value={review.applicant} onChange={v => setReview({ ...review, applicant: v })} /></Field><Field label="退款复核人"><Input value={review.reviewer} onChange={v => setReview({ ...review, reviewer: v })} /></Field></div>
      {activeId && <span className="biz-muted">当前复核明细：{activeId}</span>}
    </Card><Card title="清分规则版本" sub="锁定版本不可修改"><Table rows={rules.data || []} empty="暂无清分规则" columns={[{ k: 'version', t: '规则版本', r: r => show(r.version) }, { k: 'channel', t: '渠道', r: r => show(r.channel) }, { k: 'feeRate', t: '手续费率', r: r => show(r.feeRate) }, { k: 'locked', t: '版本状态', r: r => r.locked ? '已锁定' : '可编辑' }]} /></Card></>}

    {tab === 'tariff' && <><Card title="阶梯水价听证与政策版本" sub="草案 → 听证 → 公示至少七天 → 审批 → 生效">
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>
        <Field label="厂站" req><select className="biz-in" value={hearing.plantId} onChange={e => setHearing({ ...hearing, plantId: e.target.value })}><option value="">请选择厂站</option>{opts.map(x => <option key={x.v} value={x.v}>{x.n}</option>)}</select></Field>
        <Field label="政策版本" req><Input value={hearing.version} onChange={v => setHearing({ ...hearing, version: v })} /></Field>
        <Field label="原水价" req><Input type="number" value={hearing.oldRate} onChange={v => setHearing({ ...hearing, oldRate: v })} /></Field>
        <Field label="新水价" req><Input type="number" value={hearing.newRate} onChange={v => setHearing({ ...hearing, newRate: v })} /></Field>
      </div>
      <div className="biz-bar"><Btn kind="pri" loading={busy} onClick={() => act(() => biz.post('/t60-cis-fin/tariff-hearings', { ...hearing, plantId: Number(hearing.plantId), oldRate: Number(hearing.oldRate), newRate: Number(hearing.newRate) }), '调价草案已建立')}>建立调价草案</Btn></div>
      <Table rows={hearings.data || []} empty="暂无调价听证政策" columns={[{ k: 'version', t: '版本', r: r => show(r.version) }, { k: 'oldRate', t: '原水价', r: r => money(r.oldRate) }, { k: 'newRate', t: '新水价', r: r => money(r.newRate) }, { k: 'status', t: '流程状态', r: r => show(r.status) }, { k: 'op', t: '流程推进', r: r => <Btn sm onClick={() => { setActiveId(r.id); act(() => biz.post('/t60-cis-fin/tariff-hearings/' + r.id + '/advance', { ...workflow, publicDays: Number(workflow.publicDays) }), '政策流程已推进') }}>执行节点</Btn> }]} />
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>
        <Field label="当前听证编号"><Input value={activeId} onChange={setActiveId} /></Field>
        <Field label="流程节点"><select className="biz-in" value={workflow.action} onChange={e => setWorkflow({ ...workflow, action: e.target.value })}><option value="hearing">登记听证</option><option value="public">完成公示</option><option value="approve">审批</option><option value="activate">启用</option></select></Field>
        <Field label="听证记录"><Input value={workflow.record} onChange={v => setWorkflow({ ...workflow, record: v })} /></Field>
        <Field label="公示天数"><Input type="number" value={workflow.publicDays} onChange={v => setWorkflow({ ...workflow, publicDays: v })} /></Field>
        <Field label="审批人"><Input value={workflow.approver} onChange={v => setWorkflow({ ...workflow, approver: v })} /></Field>
      </div>
    </Card><Card title="新旧水价账单影响预演"><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>{[['oldRate','原水价'],['newRate','新水价'],['usage','用水量']].map(([k,n]) => <Field key={k} label={n}><Input type="number" value={preview[k]} onChange={v => setPreview({ ...preview, [k]: v })} /></Field>)}</div><Btn onClick={() => act(() => biz.post('/t60-cis-fin/tariff-hearings/preview', { oldRate: Number(preview.oldRate), newRate: Number(preview.newRate), usage: Number(preview.usage) }), '账单影响预演完成')}>计算影响</Btn></Card></>}

    {tab === 'audit' && <><Card title="大用户用水画像与稽查线索" sub="AI 结果只用于筛查，现场核查与人工复核通过后方可形成追补结论">
      <Table rows={users.data || []} empty="暂无重点用户画像" columns={[{ k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'userName', t: '用户', r: r => show(r.userName) }, { k: 'seasonalBaseline', t: '季节基线', num: true, r: r => show(r.seasonalBaseline) }, { k: 'nightMinFlow', t: '夜间最小流量', num: true, r: r => show(r.nightMinFlow) }, { k: 'recentUsage', t: '近期用水量', num: true, r: r => show(r.recentUsage) }, { k: 'op', t: '生成线索', r: r => <Btn sm onClick={() => act(() => biz.post('/t60-cis-fin/key-users/' + r.id + '/score'), 'AI 稽查线索已生成')}>运行分析</Btn> }]} />
      <Table rows={signals.data || []} empty="暂无稽查线索" columns={[{ k: 'score', t: '模型得分', num: true, r: r => show(r.score) }, { k: 'evidence', t: '多源证据与解释', r: r => show(r.evidence) }, { k: 'status', t: '处置状态', r: r => show(r.status) }, { k: 'op', t: '人工核查', r: r => <Btn sm onClick={() => act(() => biz.post('/t60-cis-fin/audit-signals/' + r.id + '/verify', audit), '现场核查与人工复核已登记')}>确认追补</Btn> }]} />
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}><Field label="复核人"><Input value={audit.reviewer} onChange={v => setAudit({ ...audit, reviewer: v })} /></Field><Field label="追补金额"><Input type="number" value={audit.recoveryAmount} onChange={v => setAudit({ ...audit, recoveryAmount: v })} /></Field><Field label="现场核查"><label className="biz-check"><input type="checkbox" checked={audit.fieldChecked} onChange={e => setAudit({ ...audit, fieldChecked: e.target.checked })} />已完成人工现场核查</label></Field></div>
    </Card></>}
  </div>
}
