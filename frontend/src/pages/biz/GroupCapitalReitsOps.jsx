import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Select, PlantSelect, FilterBar, Tag, toast } from './kit'

const ROOT = '/t66-cap-finance'
const tabs = [{ k: 'instruments', n: '融资工具' }, { k: 'drawdowns', n: '募投拨付' }, { k: 'repayments', n: '还本付息' }, { k: 'dscr-tests', n: 'DSCR压力测试' }]
const money = value => Number(value || 0).toFixed(2)
const statusTag = value => <Tag c={value === '健康' || value === '有效' || value === '已划款' ? 'green' : value === '红色预警' || value === '已结清' ? 'red' : 'orange'}>{value || '待办理'}</Tag>
const col = (k, t, r, num = false) => ({ k, t, ...(r ? { r } : {}), ...(num ? { num: true } : {}) })

export default function GroupCapitalReitsOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('instruments')
  const [tick, setTick] = useState(0)
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const instruments = useLoad(() => biz.get(ROOT + '/instruments', { plantId }), [plantId, tick])
  const drawdowns = useLoad(() => biz.get(ROOT + '/drawdowns', { plantId }), [plantId, tick])
  const repayments = useLoad(() => biz.get(ROOT + '/repayments', { plantId }), [plantId, tick])
  const dscr = useLoad(() => biz.get(ROOT + '/dscr-tests', { plantId }), [plantId, tick])
  const states = { instruments, drawdowns, repayments, 'dscr-tests': dscr }
  const rows = key => states[key]?.data?.list || []
  const set = (key, value) => setForm(current => current ? { ...current, [key]: value } : current)
  const open = (kind, row = {}) => {
    const defPlant = plantId || String(plants[0]?.id || '')
    const candidates = rows('instruments').filter(r => String(r.plantId) === defPlant && (kind !== 'drawdown' || r.status === '有效'))
    setForm({ kind, plantId: defPlant, instrumentId: candidates[0]?.id ? String(candidates[0].id) : '', purposeType: '涉水工程', amountWan: '', ebitdaWan: '', debtServiceWan: '', ...row })
  }
  const submit = async () => {
    if (!form) return
    const current = { ...form }
    const kind = current.kind
    delete current.kind
    current.plantId = Number(current.plantId)
    current.instrumentId = Number(current.instrumentId)
    const numFields = kind === 'drawdown' ? ['amountWan'] : ['ebitdaWan', 'debtServiceWan']
    for (const k of numFields) {
      if (current[k] === '' || current[k] == null || !Number.isFinite(Number(current[k]))) {
        toast.err('请填写有效数值')
        return
      }
      current[k] = Number(current[k])
    }
    const ok = await run(() => biz.post(ROOT + '/' + (kind === 'drawdown' ? 'drawdowns' : 'dscr-tests'), current), '办理成功')
    if (ok) { setForm(null); setTick(value => value + 1) }
  }
  const pay = row => setForm({ kind: 'pay', repaymentId: row.id, payer: '', plantId: row.plantId })
  const openApprove = row => setForm({ kind: 'approve', drawdownId: row.id, drawdownNo: row.drawdownNo, amountWan: row.amountWan, approver: '' })
  const submitApprove = async () => {
    if (!form) return
    const current = { ...form }
    const ok = await run(() => biz.put(ROOT + '/drawdowns/' + current.drawdownId + '/approve', { approver: current.approver }), '审批拨付成功')
    if (ok) { setForm(null); setTick(value => value + 1) }
  }
  const submitPay = async () => {
    if (!form) return
    const current = { ...form }
    const ok = await run(() => biz.put(ROOT + '/repayments/' + current.repaymentId + '/pay', { payer: current.payer }), '划款核销成功')
    if (ok) { setForm(null); setTick(value => value + 1) }
  }
  const columns = {
    instruments: [col('instrumentNo', '工具编号'), col('name', '名称'), col('instrumentType', '类型'), col('totalAmountWan', '发行额（万元）', r => money(r.totalAmountWan), true), col('usedAmountWan', '已使用（万元）', r => money(r.usedAmountWan), true), col('couponRatePct', '票面利率（%）', r => money(r.couponRatePct), true), col('status', '状态', r => statusTag(r.status))],
    drawdowns: [col('drawdownNo', '拨付编号'), col('purposeType', '用途'), col('amountWan', '金额（万元）', r => money(r.amountWan), true), col('auditDocNo', '审核单号'), col('applicant', '申请人'), col('approver', '审批人'), col('status', '状态', r => <Tag c={r.status === '已拨付' ? 'green' : 'orange'}>{r.status || '已拨付'}</Tag>), col('op', '操作', r => r.status === '待审批' ? <Btn sm kind="pri" onClick={() => openApprove(r)}>审批拨付</Btn> : '—')],
    repayments: [col('repayNo', '还款计划'), col('dueDate', '到期日', r => String(r.dueDate || '').slice(0, 10)), col('principalWan', '本金（万元）', r => money(r.principalWan), true), col('interestWan', '利息（万元）', r => money(r.interestWan), true), col('totalWan', '合计（万元）', r => money(r.totalWan), true), col('status', '状态', r => statusTag(r.status)), col('op', '操作', r => r.status === '待划款' ? <Btn sm onClick={() => pay(r)}>划款核销</Btn> : statusTag('已划款'))],
    'dscr-tests': [col('testNo', '测试编号'), col('scenarioName', '压力场景'), col('ebitdaWan', 'EBITDA（万元）', r => money(r.ebitdaWan), true), col('debtServiceWan', '偿债服务额（万元）', r => money(r.debtServiceWan), true), col('dscrRatio', 'DSCR', r => money(r.dscrRatio), true), col('riskLevel', '风险等级', r => statusTag(r.riskLevel))]
  }
  const state = states[tab]
  const action = tab === 'drawdowns' || tab === 'dscr-tests'
  return <div>
    <h2 className="biz-page-t">水务集团专项债与公募 REITs 运营</h2>
    <p className="biz-muted">募投专款专用拨付门禁 · 还本付息计划核销 · DSCR偿债压力情景测算</p>
    <div className="biz-stats"><Stat k="融资工具" v={rows('instruments').length} /><Stat k="募投拨付记录" v={rows('drawdowns').length} /><Stat k="待划款计划" v={rows('repayments').filter(row => row.status === '待划款').length} /><Stat k="红色预警情景" v={rows('dscr-tests').filter(row => row.riskLevel === '红色预警').length} /></div>
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(value => value + 1)}>刷新</Btn></FilterBar>
    <Tabs items={tabs} value={tab} onChange={setTab} />
    <Card title={tabs.find(item => item.k === tab)?.n} ext={action ? <Btn kind="pri" onClick={() => open(tab === 'drawdowns' ? 'drawdown' : 'dscr')}>{tab === 'drawdowns' ? '新增拨付' : '新增压力测试'}</Btn> : null}>
      {state?.error && <div className="biz-alert">{state.error}</div>}
      <Table columns={columns[tab]} rows={rows(tab)} loading={state?.loading} empty="暂无记录" />
    </Card>
    {form && <Modal title={form.kind === 'pay' ? '还本付息划款核销' : form.kind === 'approve' ? '审批募投拨付：' + (form.drawdownNo || '') : form.kind === 'drawdown' ? '新增募投拨付' : '新增DSCR压力测试'} onClose={() => !busy && setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={form.kind === 'pay' ? submitPay : form.kind === 'approve' ? submitApprove : submit}>提交</Btn></>}>
      {form.kind === 'pay' ? <Field label="划款人" req><Input value={form.payer || ''} onChange={value => set('payer', value)} /></Field> : form.kind === 'approve' ? <>
        <div className="biz-muted" style={{ marginBottom: 8 }}>待审批金额：{money(form.amountWan)} 万元（审批身份以当前登录账号为准，不得与申请人为同一人）</div>
        <Field label="复核备注/审批人"><Input value={form.approver || ''} onChange={value => set('approver', value)} placeholder="留空则默认取当前登录账号姓名" /></Field>
      </> : <>
        <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={value => set('plantId', value)} /></Field>
        {form.kind === 'drawdown' ? <>
          <Field label="融资工具" req><Select value={form.instrumentId || ''} onChange={value => set('instrumentId', value)} options={rows('instruments').filter(row => String(row.plantId) === String(form.plantId) && row.status === '有效').map(row => ({ v: String(row.id), n: row.name + ' · ' + row.instrumentNo }))} /></Field>
          <Field label="拨付编号" req><Input value={form.drawdownNo || ''} onChange={value => set('drawdownNo', value)} /></Field>
          <Field label="专款用途" req><Select value={form.purposeType || '涉水工程'} onChange={value => set('purposeType', value)} options={['涉水工程', '管网改造', '设备购置', '项目资本金', '其他支出'].map(value => ({ v: value, n: value }))} /></Field>
          <Field label="金额（万元）" req><Input type="number" value={form.amountWan ?? ''} onChange={value => set('amountWan', value)} /></Field>
          <Field label="审核单号" req><Input value={form.auditDocNo || ''} onChange={value => set('auditDocNo', value)} /></Field>
          <Field label="申请人"><Input value={form.applicant || ''} onChange={value => set('applicant', value)} placeholder="默认取当前登录账号姓名" /></Field>
        </> : <>
          <Field label="融资工具" req><Select value={form.instrumentId || ''} onChange={value => set('instrumentId', value)} options={rows('instruments').filter(row => String(row.plantId) === String(form.plantId)).map(row => ({ v: String(row.id), n: row.name + ' · ' + row.instrumentNo }))} /></Field>
          <Field label="测试编号" req><Input value={form.testNo || ''} onChange={value => set('testNo', value)} /></Field>
          <Field label="压力场景" req><Input value={form.scenarioName || ''} onChange={value => set('scenarioName', value)} /></Field>
          <Field label="EBITDA（万元）" req><Input type="number" value={form.ebitdaWan ?? ''} onChange={value => set('ebitdaWan', value)} /></Field>
          <Field label="偿债服务额（万元）" req><Input type="number" value={form.debtServiceWan ?? ''} onChange={value => set('debtServiceWan', value)} /></Field>
        </>}
      </>}
    </Modal>}
  </div>
}
