import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Stat, Tag, Table, Btn, Field, Input, Area, Select, Check, Modal, toast, fmtN } from './kit'

const show = v => v == null || v === '' ? '--' : v
const money = v => v == null || v === '' ? '--' : '¥' + fmtN(v, 2)
const STATE = {
  applied: ['orange', '待签发'], issued: ['green', '已签发'], red: ['purple', '红字票'], voided: ['gray', '已作废'],
  pending: ['orange', '待对账'], matched: ['green', '已匹配'], exception: ['red', '长短款差错'], reconciled: ['green', '已完成'],
  approved: ['green', '已审批'], draft: ['gray', '草案'], hearing: ['blue', '听证中'], public: ['orange', '公示中'], active: ['green', '已生效'],
  ai_review: ['orange', '待人工复核'], recovery_confirmed: ['green', '已确认追补'], watch: ['purple', '重点关注'],
}
function StateTag({ value }) { const [tone, label] = STATE[value] || ['gray', '未知']; return <Tag c={tone}>{label}</Tag> }

const EMPTY_INVOICE = { plantId: '', accountNo: '', billNo: '', idempotencyKey: '', amount: '', taxAmount: '' }
const EMPTY_COLLECTION = { plantId: '', channelTxnNo: '', billNo: '', accountNo: '', amount: '' }
const EMPTY_BATCH = { plantId: '', batchNo: '', bankName: '', lines: '[]' }
const EMPTY_HEARING = { plantId: '', version: '', oldRate: '', newRate: '' }
const EMPTY_RULE = { plantId: '', version: '', channel: '', feeRate: '', locked: false }
const EMPTY_AUDIT = { fieldChecked: false, reviewer: '', recoveryAmount: '' }

export default function CisEinvoiceClearingOps() {
  const [tab, setTab] = useState('invoice')
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState('')
  const [selected, setSelected] = useState(null)
  const plants = usePlants()
  const [run, busy] = useAct()
  const [invoice, setInvoice] = useState(EMPTY_INVOICE)
  const [collection, setCollection] = useState(EMPTY_COLLECTION)
  const [batch, setBatch] = useState(EMPTY_BATCH)
  const [hearing, setHearing] = useState(EMPTY_HEARING)
  const [workflow, setWorkflow] = useState({ action: 'hearing', record: '', approver: '', publicDays: '7' })
  const [rule, setRule] = useState(EMPTY_RULE)
  const [refund, setRefund] = useState({ applicant: '', reviewer: '' })
  const [audit, setAudit] = useState(EMPTY_AUDIT)
  const [preview, setPreview] = useState({ oldRate: '', newRate: '', usage: '' })
  const [previewResult, setPreviewResult] = useState(null)
  const params = plantId ? { plantId } : {}
  const overview = useLoad(() => biz.get('/t60-cis-fin/overview', params), [plantId])
  const invoices = useLoad(() => biz.get('/t60-cis-fin/einvoices', params), [plantId, tab])
  const collections = useLoad(() => biz.get('/t60-cis-fin/collections', params), [plantId, tab])
  const rules = useLoad(() => biz.get('/t60-cis-fin/clearing-rules', params), [plantId, tab])
  const hearings = useLoad(() => biz.get('/t60-cis-fin/tariff-hearings', params), [plantId, tab])
  const users = useLoad(() => biz.get('/t60-cis-fin/key-users', params), [plantId, tab])
  const signals = useLoad(() => biz.get('/t60-cis-fin/audit-signals', params), [plantId, tab])
  const reload = () => { overview.reload(); invoices.reload(); collections.reload(); rules.reload(); hearings.reload(); users.reload(); signals.reload() }
  const options = plants.map(p => ({ v: String(p.id), n: p.shortName || p.name }))
  const close = () => { setModal(''); setSelected(null) }
  const submit = async (fn, message) => { const result = await run(fn, message); if (result) { close(); reload() } }
  const tabs = [
    { k: 'invoice', n: '数电票管理' }, { k: 'clearing', n: '银企对账与清分' },
    { k: 'tariff', n: '调价听证与版本' }, { k: 'audit', n: '大用户稽查线索' },
  ]
  const plantField = (value, onChange, label = '厂站') => <Field label={label} req><Select value={value} onChange={onChange} all="请选择厂站" options={options} /></Field>

  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2>水务营销与财务协同</h2><p className="biz-muted">数电票、银企对账、调价听证与重点用户稽查全过程管理</p></div><Btn onClick={reload}>刷新</Btn></div>
    <div className="biz-bar"><PlantSelect value={plantId} onChange={setPlantId} plants={plants} all="全部厂站" /></div>
    <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>
      <Stat k="数电票记录" v={show(overview.data?.invoices)} tone="blue" />
      <Stat k="渠道收款明细" v={show(overview.data?.collections)} tone="aqua" />
      <Stat k="调价听证政策" v={show(overview.data?.hearings)} tone="purple" />
      <Stat k="稽查线索" v={show(overview.data?.signals)} tone="orange" />
    </div>
    <Tabs items={tabs} value={tab} onChange={setTab} />

    {tab === 'invoice' && <Card title="数电票全生命周期" sub="申请、税务回执签发与红冲留痕" ext={<Btn kind="pri" onClick={() => { setInvoice(EMPTY_INVOICE); setModal('invoice') }}>新建开票申请</Btn>}>
      <Table rows={invoices.data || []} empty="暂无数电票记录" columns={[
        { k: 'invoiceNo', t: '发票号码', r: r => show(r.invoiceNo) }, { k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'billNo', t: '账单号', r: r => show(r.billNo) },
        { k: 'amount', t: '金额', num: true, r: r => money(r.amount) }, { k: 'taxAmount', t: '税额', num: true, r: r => money(r.taxAmount) }, { k: 'status', t: '状态', r: r => <StateTag value={r.status} /> },
        { k: 'op', t: '操作', r: r => <span className="biz-actions">{r.status === 'applied' && <Btn sm onClick={() => submit(() => biz.post('/t60-cis-fin/einvoices/' + r.id + '/issue'), '税务回执已签发')}>模拟签发</Btn>}{r.status === 'issued' && <Btn sm kind="danger" onClick={() => { setSelected(r); setModal('red') }}>红冲作废</Btn>}</span> },
      ]} />
    </Card>}

    {tab === 'clearing' && <><Card title="银企对账与渠道清分" sub="按渠道交易号、账单号双键匹配，金额及户号差异进入差错队列" ext={<><Btn kind="soft" onClick={() => { setCollection(EMPTY_COLLECTION); setModal('collection') }}>登记渠道收款</Btn><Btn kind="pri" onClick={() => { setBatch(EMPTY_BATCH); setModal('reconcile') }}>导入银行流水</Btn></>}>
      <Table rows={collections.data || []} empty="暂无对账明细" columns={[{ k: 'channelTxnNo', t: '渠道交易号', r: r => show(r.channelTxnNo) }, { k: 'billNo', t: '账单号', r: r => show(r.billNo) }, { k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'amount', t: '渠道金额', num: true, r: r => money(r.amount) }, { k: 'bankAmount', t: '银行金额', num: true, r: r => money(r.bankAmount) }, { k: 'status', t: '对账状态', r: r => <StateTag value={r.status} /> }, { k: 'exception', t: '差错原因', r: r => show(r.exception) }, { k: 'op', t: '退款复核', r: r => <Btn sm onClick={() => { setSelected(r); setRefund({ applicant: '', reviewer: '' }); setModal('refund') }}>双人复核</Btn> }]} />
    </Card><Card title="清分规则版本" sub="锁定版本不可修改" ext={<Btn kind="soft" onClick={() => { setRule(EMPTY_RULE); setModal('rule') }}>新建规则版本</Btn>}><Table rows={rules.data || []} empty="暂无清分规则" columns={[{ k: 'version', t: '规则版本', r: r => show(r.version) }, { k: 'channel', t: '渠道', r: r => show(r.channel) }, { k: 'feeRate', t: '手续费率', r: r => show(r.feeRate) }, { k: 'locked', t: '版本状态', r: r => <Tag c={r.locked ? 'blue' : 'gray'}>{r.locked ? '已锁定' : '可编辑'}</Tag> }]} /></Card></>}

    {tab === 'tariff' && <><Card title="阶梯水价听证与政策版本" sub="草案 → 听证 → 公示至少七天 → 审批 → 生效" ext={<Btn kind="pri" onClick={() => { setHearing(EMPTY_HEARING); setModal('hearing-new') }}>新建听证草案</Btn>}>
      <Table rows={hearings.data || []} empty="暂无调价听证政策" columns={[{ k: 'version', t: '政策版本', r: r => show(r.version) }, { k: 'oldRate', t: '原水价', r: r => money(r.oldRate) }, { k: 'newRate', t: '新水价', r: r => money(r.newRate) }, { k: 'publicDays', t: '公示天数', r: r => show(r.publicDays) }, { k: 'status', t: '流程状态', r: r => <StateTag value={r.status} /> }, { k: 'op', t: '流程推进', r: row => <Btn sm onClick={() => { setSelected(row); setWorkflow({ action: 'hearing', record: '', approver: '', publicDays: '7' }); setModal('workflow') }}>办理节点</Btn> }]} />
    </Card><Card title="新旧水价账单影响预演" ext={<Btn kind="soft" onClick={() => { setPreview({ oldRate: '', newRate: '', usage: '' }); setPreviewResult(null); setModal('preview') }}>设置预演参数</Btn>}>
      {previewResult ? <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}><Stat k="原水价账单" v={money(previewResult.oldAmount)} tone="gray" /><Stat k="新水价账单" v={money(previewResult.newAmount)} tone="blue" /><Stat k="账单变化" v={money(previewResult.delta)} tone="orange" /></div> : <div className="biz-muted">尚未计算账单影响，点击“设置预演参数”开始计算。</div>}
    </Card></>}

    {tab === 'audit' && <Card title="大用户用水画像与稽查线索" sub="AI 结果只用于筛查，现场核查及人工复核后方可形成追补结论">
      <Table rows={users.data || []} empty="暂无重点用户画像" columns={[{ k: 'accountNo', t: '户号', r: r => show(r.accountNo) }, { k: 'userName', t: '用户', r: r => show(r.userName) }, { k: 'seasonalBaseline', t: '季节基线', num: true, r: r => show(r.seasonalBaseline) }, { k: 'nightMinFlow', t: '夜间最小流量', num: true, r: r => show(r.nightMinFlow) }, { k: 'recentUsage', t: '近期用水量', num: true, r: r => show(r.recentUsage) }, { k: 'op', t: '生成线索', r: r => <Btn sm onClick={() => submit(() => biz.post('/t60-cis-fin/key-users/' + r.id + '/score'), 'AI 稽查线索已生成')}>运行分析</Btn> }]} />
      <Table rows={signals.data || []} empty="暂无稽查线索" columns={[{ k: 'score', t: '模型得分', num: true, r: r => show(r.score) }, { k: 'evidence', t: '多源证据与解释', r: r => show(r.evidence) }, { k: 'status', t: '处置状态', r: r => <StateTag value={r.status} /> }, { k: 'recoveryAmount', t: '追补金额', num: true, r: r => money(r.recoveryAmount) }, { k: 'op', t: '人工核查', r: row => <Btn sm onClick={() => { setSelected(row); setAudit(EMPTY_AUDIT); setModal('audit') }}>现场复核</Btn> }]} />
    </Card>}

    {modal === 'invoice' && <Modal title="新建数电票申请" onClose={close} width={720} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/einvoices', { ...invoice, plantId: Number(invoice.plantId), amount: Number(invoice.amount), taxAmount: Number(invoice.taxAmount) }), '开票申请已提交')}>提交申请</Btn></>}>
      <div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}>{plantField(invoice.plantId, v => setInvoice({ ...invoice, plantId: v }))}<Field label="户号" req><Input value={invoice.accountNo} onChange={v => setInvoice({ ...invoice, accountNo: v })} /></Field><Field label="账单号" req><Input value={invoice.billNo} onChange={v => setInvoice({ ...invoice, billNo: v })} /></Field><Field label="幂等键" req><Input value={invoice.idempotencyKey} onChange={v => setInvoice({ ...invoice, idempotencyKey: v })} /></Field><Field label="票面金额" req><Input type="number" value={invoice.amount} onChange={v => setInvoice({ ...invoice, amount: v })} /></Field><Field label="税额" req><Input type="number" value={invoice.taxAmount} onChange={v => setInvoice({ ...invoice, taxAmount: v })} /></Field></div>
    </Modal>}
    {modal === 'red' && <Modal title="红冲作废确认" onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="danger" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/einvoices/' + selected.id + '/red', { amount: selected.amount, taxAmount: selected.taxAmount, reason: '业务申请红冲' }), '红冲已登记')}>确认红冲</Btn></>}><p>将按原蓝字票金额 {money(selected?.amount)}、税额 {money(selected?.taxAmount)} 提交红冲校验。</p></Modal>}
    {modal === 'collection' && <Modal title="登记渠道收款" onClose={close} width={680} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/collections', { ...collection, plantId: Number(collection.plantId), amount: Number(collection.amount) }), '渠道收款已登记')}>登记收款</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(200px,1fr))' }}>{plantField(collection.plantId, v => setCollection({ ...collection, plantId: v }))}<Field label="渠道交易号" req><Input value={collection.channelTxnNo} onChange={v => setCollection({ ...collection, channelTxnNo: v })} /></Field><Field label="账单号" req><Input value={collection.billNo} onChange={v => setCollection({ ...collection, billNo: v })} /></Field><Field label="户号" req><Input value={collection.accountNo} onChange={v => setCollection({ ...collection, accountNo: v })} /></Field><Field label="渠道金额" req><Input type="number" value={collection.amount} onChange={v => setCollection({ ...collection, amount: v })} /></Field></div></Modal>}
    {modal === 'reconcile' && <Modal title="导入银行流水并对账" onClose={close} width={720} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => { try { const lines = JSON.parse(batch.lines); submit(() => biz.post('/t60-cis-fin/collections/reconcile', { plantId: Number(batch.plantId), batchNo: batch.batchNo, bankName: batch.bankName, lines }), '对账批次已处理') } catch { toast.err('银行流水 JSON 格式无效') } }}>执行自动对账</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}>{plantField(batch.plantId, v => setBatch({ ...batch, plantId: v }))}<Field label="批次号" req><Input value={batch.batchNo} onChange={v => setBatch({ ...batch, batchNo: v })} /></Field><Field label="银行名称"><Input value={batch.bankName} onChange={v => setBatch({ ...batch, bankName: v })} /></Field><Field label="银行流水 JSON" req full hint="字段：channelTxnNo、billNo、accountNo、amount"><Area value={batch.lines} onChange={v => setBatch({ ...batch, lines: v })} rows={5} /></Field></div></Modal>}
    {modal === 'refund' && <Modal title="退款双人复核" onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/collections/' + selected.id + '/refund-review', refund), '退款双人复核已登记')}>提交复核</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}><Field label="退款申请人" req><Input value={refund.applicant} onChange={v => setRefund({ ...refund, applicant: v })} /></Field><Field label="退款复核人" req><Input value={refund.reviewer} onChange={v => setRefund({ ...refund, reviewer: v })} /></Field></div><p className="biz-muted">申请人与复核人必须为不同人员。</p></Modal>}
    {modal === 'rule' && <Modal title="新建清分规则版本" onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/clearing-rules', { ...rule, plantId: Number(rule.plantId), feeRate: Number(rule.feeRate) }), '清分规则版本已保存')}>保存规则</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}>{plantField(rule.plantId, v => setRule({ ...rule, plantId: v }))}<Field label="规则版本" req><Input value={rule.version} onChange={v => setRule({ ...rule, version: v })} /></Field><Field label="渠道" req><Input value={rule.channel} onChange={v => setRule({ ...rule, channel: v })} /></Field><Field label="手续费率" req><Input type="number" value={rule.feeRate} onChange={v => setRule({ ...rule, feeRate: v })} /></Field><Field label="版本锁定"><Check checked={rule.locked} onChange={v => setRule({ ...rule, locked: v })}>保存后锁定版本</Check></Field></div><p className="biz-muted">已锁定的规则版本不可修改。</p></Modal>}
    {modal === 'hearing-new' && <Modal title="新建调价听证草案" onClose={close} width={680} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/tariff-hearings', { ...hearing, plantId: Number(hearing.plantId), oldRate: Number(hearing.oldRate), newRate: Number(hearing.newRate) }), '调价草案已建立')}>建立草案</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}>{plantField(hearing.plantId, v => setHearing({ ...hearing, plantId: v }))}<Field label="政策版本" req><Input value={hearing.version} onChange={v => setHearing({ ...hearing, version: v })} /></Field><Field label="原水价" req><Input type="number" value={hearing.oldRate} onChange={v => setHearing({ ...hearing, oldRate: v })} /></Field><Field label="新水价" req><Input type="number" value={hearing.newRate} onChange={v => setHearing({ ...hearing, newRate: v })} /></Field></div></Modal>}
    {modal === 'workflow' && <Modal title="调价听证流程办理" onClose={close} width={680} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/tariff-hearings/' + selected.id + '/advance', { ...workflow, publicDays: Number(workflow.publicDays) }), '政策流程节点已办理')}>提交节点</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(210px,1fr))' }}><Field label="流程节点" req><Select value={workflow.action} onChange={v => setWorkflow({ ...workflow, action: v })} options={[{ v: 'hearing', n: '登记听证' }, { v: 'public', n: '完成公示' }, { v: 'approve', n: '审批' }, { v: 'activate', n: '启用' }]} /></Field><Field label="听证记录"><Input value={workflow.record} onChange={v => setWorkflow({ ...workflow, record: v })} /></Field><Field label="公示天数"><Input type="number" value={workflow.publicDays} onChange={v => setWorkflow({ ...workflow, publicDays: v })} /></Field><Field label="审批人"><Input value={workflow.approver} onChange={v => setWorkflow({ ...workflow, approver: v })} /></Field></div><p className="biz-muted">公示天数至少为七天，未完成审批的版本不能启用。</p></Modal>}
    {modal === 'preview' && <Modal title="新旧水价账单影响预演" onClose={close} footer={<><Btn onClick={close}>关闭</Btn><Btn kind="pri" loading={busy} onClick={async () => { const result = await run(() => biz.post('/t60-cis-fin/tariff-hearings/preview', { oldRate: Number(preview.oldRate), newRate: Number(preview.newRate), usage: Number(preview.usage) }), '账单影响预演完成'); if (result) { setPreviewResult(result); close() } }}>计算影响</Btn></>}><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))' }}>{[['oldRate', '原水价'], ['newRate', '新水价'], ['usage', '用水量']].map(([key, label]) => <Field key={key} label={label} req><Input type="number" value={preview[key]} onChange={v => setPreview({ ...preview, [key]: v })} /></Field>)}</div></Modal>}
    {modal === 'audit' && <Modal title="现场核查与追补复核" onClose={close} width={620} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => submit(() => biz.post('/t60-cis-fin/audit-signals/' + selected.id + '/verify', { ...audit, recoveryAmount: Number(audit.recoveryAmount || 0) }), '现场核查与人工复核已登记')}>确认追补结论</Btn></>}><p>AI 稽查线索仅用于筛查，需完成现场核查并由人工复核。</p><div className="biz-grid" style={{ gridTemplateColumns: 'repeat(auto-fit,minmax(200px,1fr))' }}><Field label="复核人" req><Input value={audit.reviewer} onChange={v => setAudit({ ...audit, reviewer: v })} /></Field><Field label="追补金额" req><Input type="number" value={audit.recoveryAmount} onChange={v => setAudit({ ...audit, recoveryAmount: v })} /></Field></div><label className="biz-check"><input type="checkbox" checked={audit.fieldChecked} onChange={e => setAudit({ ...audit, fieldChecked: e.target.checked })} />已完成人工现场核查</label></Modal>}
  </div>
}
