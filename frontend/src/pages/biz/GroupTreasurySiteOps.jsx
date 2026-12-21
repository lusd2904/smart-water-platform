import React, { useState } from 'react'
import { biz, useLoad, usePlants, useAct, toast, Card, Stat, Table, Tag, Tabs, FilterBar, PlantSelect, Btn, Modal, Field, Input, fmtN, Loading } from './kit'

const rows = s => Array.isArray(s.data) ? s.data : []
const paymentStatus = { approved: ['green', '审批通过'], pending: ['orange', '待审批'], rejected: ['red', '已驳回'], paid: ['blue', '已支付'] }
const statusTag = value => { const m = paymentStatus[value] || ['gray', '待确认']; return <Tag c={m[0]}>{m[1]}</Tag> }
export default function GroupTreasurySiteOps() {
  const [tab, setTab] = useState('treasury')
  const [plantId, setPlantId] = useState('')
  const plants = usePlants()
  const [form, setForm] = useState(null)
  const [worker, setWorker] = useState(null)
  const [run, busy] = useAct()
  const accounts = useLoad(() => biz.get('/t60-treasury/accounts', { plantId }), [plantId])
  const collection = useLoad(() => biz.get('/t60-treasury/collection', { plantId }), [plantId])
  const payments = useLoad(() => biz.get('/t60-treasury/payments', { plantId }), [plantId])
  const wbs = useLoad(() => biz.get('/t60-treasury/site/wbs', { plantId }), [plantId])
  const workers = useLoad(() => biz.get('/t60-treasury/site/workers', { plantId }), [plantId])
  const refresh = () => [accounts, collection, payments, wbs, workers].forEach(s => s.reload())
  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const save = async () => {
    if (!form.plantId || !form.orderNo.trim() || !form.idempotencyKey.trim() || !form.contractNo.trim() || !form.payeeName.trim() || !form.maker.trim() || !form.approver.trim() || !(Number(form.amount) > 0)) return toast.err('请填写厂站、单号、合同、收款方、金额及制单审批人员')
    const result = await run(() => biz.post('/t60-treasury/payments', { ...form, plantId: Number(form.plantId), amount: Number(form.amount) }), '支付指令已创建')
    if (result) { setForm(null); refresh() }
  }
  const enter = async () => {
    const result = await run(() => biz.put('/t60-treasury/site/workers/' + worker.id + '/entry', {}), '劳务人员已放行')
    if (result) { setWorker(null); workers.reload() }
  }
  const table = (st, columns, empty) => st.error ? <Loading st={st} /> : <Table loading={st.loading} rows={rows(st)} columns={columns} empty={empty} />
  const sum = (st, k) => st.data == null || st.error ? '--' : fmtN(rows(st).reduce((n, r) => n + Number(r[k] || 0), 0))
  return <div className="biz-page">
    <div className="biz-stats">
      <Stat k="账户余额（元）" v={sum(accounts, 'balance')} icon="bank" />
      <Stat k="建议归集（元）" v={sum(collection, 'collectible')} tone="aqua" icon="wallet" />
      <Stat k="支付指令数" v={payments.data == null || payments.error ? '--' : rows(payments).length} />
      <Stat k="允许入场人数" v={workers.data == null || workers.error ? '--' : rows(workers).filter(r => r.entryAllowed).length} tone="green" />
    </div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'treasury', n: '集团司库与资金归集' }, { k: 'site', n: '智慧工地与劳务实名' }]} />
    <FilterBar right={<><Btn onClick={refresh}>刷新</Btn>{tab === 'treasury' && <Btn kind="pri" onClick={() => setForm({ plantId: plantId || String(plants[0]?.id || ''), orderNo: '', idempotencyKey: '', contractNo: '', payeeName: '', payeeAccount: '', amount: '', maker: '', approver: '' })}>新建支付指令</Btn>}</>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </FilterBar>
    {tab === 'treasury' ? <>
      <Card title="法人银行账户" sub="账号脱敏展示">{table(accounts, [{ t: '法人单位', k: 'legalEntity' }, { t: '开户银行', k: 'bankName' }, { t: '账号', k: 'accountMasked' }, { t: '资金池', k: 'poolCode' }, { t: '余额（元）', r: r => fmtN(r.balance) }, { t: '最低留存（元）', r: r => fmtN(r.minimumReserve) }, { t: '状态', r: r => <Tag c={r.enabled ? 'green' : 'gray'}>{r.enabled ? '已启用' : '已停用'}</Tag> }], '暂无集团账户')}</Card>
      <Card title="资金池归集测算">{table(collection, [{ t: '法人单位', k: 'legalEntity' }, { t: '资金池', k: 'poolCode' }, { t: '余额（元）', r: r => fmtN(r.balance) }, { t: '最低留存（元）', r: r => fmtN(r.reserve) }, { t: '建议归集（元）', r: r => fmtN(r.collectible) }], '暂无归集测算')}</Card>
      <Card title="支付指令" sub="服务端校验预算、合同白名单、幂等号和异人审批">{table(payments, [{ t: '指令编号', k: 'orderNo' }, { t: '合同编号', k: 'contractNo' }, { t: '收款方', k: 'payeeName' }, { t: '金额（元）', r: r => fmtN(r.amount) }, { t: '制单人', k: 'maker' }, { t: '审批人', k: 'approver' }, { t: '状态', r: r => statusTag(r.status) }], '暂无支付指令')}</Card>
    </> : <>
      <Card title="智慧工地与关键路径">{table(wbs, [{ t: '工作分解编码', k: 'wbsCode' }, { t: '工作项', k: 'name' }, { t: '模型构件', k: 'bimElementId' }, { t: '计划进度', r: r => fmtN(r.plannedProgress, 1) + '%' }, { t: '实际进度', r: r => fmtN(r.actualProgress, 1) + '%' }, { t: '关键路径', r: r => <Tag c={r.critical ? 'red' : 'gray'}>{r.critical ? '是' : '否'}</Tag> }], '暂无施工任务')}</Card>
      <Card title="劳务实名与安全教育">{table(workers, [{ t: '姓名', k: 'name' }, { t: '证件号', k: 'idMasked' }, { t: '实名核验', r: r => <Tag c={r.verified ? 'green' : 'red'}>{r.verified ? '已核验' : '未核验'}</Tag> }, { t: '三级教育', r: r => <Tag c={r.trainingLevel >= 3 ? 'green' : 'orange'}>{r.trainingLevel >= 3 ? '已完成' : '未完成'}</Tag> }, { t: '考勤天数', k: 'attendanceDays' }, { t: '入场状态', r: r => <Tag c={r.entryAllowed ? 'green' : 'red'}>{r.entryAllowed ? '允许入场' : '禁止入场'}</Tag> }, { k: 'op', t: '操作', r: r => <Btn sm disabled={r.entryAllowed || busy} onClick={() => setWorker(r)}>入场放行</Btn> }], '暂无劳务人员')}</Card>
    </>}
    {form && <Modal title="新建支付指令" onClose={() => !busy && setForm(null)} footer={<><Btn disabled={busy} onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交审批</Btn></>}>
      <div className="biz-form"><Field label="所属厂站" req><PlantSelect plants={plants} all="请选择厂站" value={form.plantId} onChange={v => set('plantId', v)} /></Field>
        {[['orderNo', '指令编号'], ['idempotencyKey', '幂等号'], ['contractNo', '合同编号'], ['payeeName', '收款方'], ['payeeAccount', '收款账号'], ['maker', '制单人'], ['approver', '审批人']].map(([k, n]) => <Field key={k} label={n} req><Input value={form[k]} onChange={v => set(k, v)} /></Field>)}
        <Field label="金额（元）" req hint="预算由合同里程碑余额自动计算"><Input type="number" min="0.01" step="0.01" value={form.amount} onChange={v => set('amount', v)} /></Field>
      </div>
    </Modal>}
    {worker && <Modal title="确认劳务入场放行" onClose={() => !busy && setWorker(null)} footer={<><Btn disabled={busy} onClick={() => setWorker(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={enter}>核验并放行</Btn></>}><p>为{worker.name}申请入场，服务端将核验实名和三级安全教育完成情况。</p></Modal>}
  </div>
}
