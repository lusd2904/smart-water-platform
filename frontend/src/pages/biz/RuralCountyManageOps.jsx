import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, FilterBar, Tabs, Card, Table, Btn, Field, Input, Select, Area, Modal, toast } from './kit'

const kinds = [{ k: 'stewards', n: '网格管护员' }, { k: 'fees', n: '水费收缴考核' }, { k: 'grants', n: '维修基金拨付' }, { k: 'audits', n: '末梢水质抽检' }]
const clean = value => value == null || value === '' ? '--' : value
const blank = (kind, plantId, stewardId = '') => ({ plantId, stewardId, ...(kind === 'stewards' ? { stewardCode: '', stewardName: '', villageName: '', annualFundWan: '' } : {}), ...(kind === 'fees' ? { period: '', dueYuan: '', collectedYuan: '' } : {}), ...(kind === 'grants' ? { grantNo: '', acceptDocNo: '', auditedWan: '', applicant: '' } : {}), ...(kind === 'audits' ? { auditNo: '', residualClMgL: '', turbidityNTU: '' } : {}), ...(kind === 'disburse' ? { approver: '' } : {}) })

export default function RuralCountyManageOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('stewards')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(null)
  const params = plantId ? { plantId } : {}
  const stewards = useLoad(() => biz.get('/t67-rural-manage/grid-stewards', params), [plantId])
  const fees = useLoad(() => biz.get('/t67-rural-manage/fee-collects', params), [plantId])
  const grants = useLoad(() => biz.get('/t67-rural-manage/fund-grants', params), [plantId])
  const audits = useLoad(() => biz.get('/t67-rural-manage/quality-audits', params), [plantId])
  const [run, busy] = useAct()
  const states = { stewards, fees, grants, audits }
  const active = states[tab]
  const rows = key => states[key].data?.list || []
  const error = Object.values(states).find(x => x.error)
  const reload = () => Object.values(states).forEach(x => x.reload())
  const defaultPlant = () => plantId || (plants[0]?.id ? String(plants[0].id) : '')
  const open = kind => {
    const selectedPlant = defaultPlant()
    const associated = rows('stewards').find(x => String(x.plantId) === String(selectedPlant)) || rows('stewards')[0]
    setForm(kind === 'disburse' ? blank(kind, selectedPlant) : blank(kind, selectedPlant, associated?.id ? String(associated.id) : ''))
    setModal(kind)
  }
  const close = () => { setModal(''); setForm(null) }
  const set = (key, value) => setForm(old => old ? { ...old, [key]: value } : old)
  const submit = async () => {
    if (!form) return
    const numericKeys = modal === 'stewards' ? ['annualFundWan'] : modal === 'fees' ? ['dueYuan', 'collectedYuan'] : modal === 'grants' ? ['auditedWan'] : modal === 'audits' ? ['residualClMgL', 'turbidityNTU'] : []
    const payload = { ...form, plantId: Number(form.plantId), stewardId: Number(form.stewardId) }
    for (const key of numericKeys) {
      const value = Number(form[key])
      if (form[key] === '' || !Number.isFinite(value) || value < 0) { toast.err('请填写有效的非负数值'); return }
      payload[key] = value
    }
    if (modal === 'disburse' && !String(form.approver || '').trim()) { toast.err('请填写拨付审批人'); return }
    if (modal !== 'restore' && modal !== 'disburse' && (!Number.isInteger(payload.plantId) || payload.plantId <= 0 || (modal !== 'stewards' && (!Number.isInteger(payload.stewardId) || payload.stewardId <= 0)))) { toast.err('请选择厂站和对应管护员'); return }
    const path = { stewards: '/grid-stewards', fees: '/fee-collects', grants: '/fund-grants', audits: '/quality-audits' }
    const ok = modal === 'disburse'
      ? await run(() => biz.put('/t67-rural-manage/fund-grants/' + form.id + '/disburse', { approver: form.approver }), '维修基金已核销拨付')
      : modal === 'restore'
        ? await run(() => biz.put('/t67-rural-manage/grid-stewards/' + form.id + '/assess-status', { assessStatus: '合格' }), '管护员考核状态已恢复')
      : await run(() => biz.post('/t67-rural-manage' + path[modal], payload), '记录已保存')
    if (ok) { close(); reload() }
  }
  const stewardOptions = (form?.plantId ? rows('stewards').filter(x => String(x.plantId) === String(form.plantId)) : rows('stewards')).map(x => ({ v: String(x.id), n: x.stewardName + ' · ' + x.villageName }))
  const plantField = <Field label="归属厂站" req><PlantSelect all={false} value={form?.plantId || ''} onChange={v => { if (!form) return; const next = rows('stewards').find(x => String(x.plantId) === String(v)); setForm(old => old ? { ...old, plantId: v, stewardId: modal === 'stewards' ? '' : (next?.id ? String(next.id) : '') } : old) }} /></Field>
  const stewardField = <Field label="网格管护员" req><Select value={form?.stewardId || ''} onChange={v => set('stewardId', v)} all="选择管护员" options={stewardOptions} /></Field>
  const numberField = (label, key, min = '0') => <Field label={label} req><Input type="number" min={min} value={form?.[key] ?? ''} onChange={v => set(key, v)} /></Field>
  const columns = {
    stewards: [{ k: 'stewardCode', t: '管护员编号', r: r => clean(r.stewardCode) }, { k: 'stewardName', t: '管护员', r: r => clean(r.stewardName) }, { k: 'villageName', t: '服务村', r: r => clean(r.villageName) }, { k: 'annualFundWan', t: '年度基金（万元）', num: true, r: r => clean(r.annualFundWan) }, { k: 'usedFundWan', t: '已拨付（万元）', num: true, r: r => clean(r.usedFundWan) }, { k: 'assessStatus', t: '考核状态', r: r => clean(r.assessStatus) }, { k: 'op', t: '操作', r: r => r.assessStatus === '待整改' && <Btn sm onClick={() => { setForm({ id: r.id }); setModal('restore') }}>整改复核恢复</Btn> }],
    fees: [{ k: 'period', t: '考核周期', r: r => clean(r.period) }, { k: 'stewardId', t: '管护员编号', r: r => clean(r.stewardId) }, { k: 'dueYuan', t: '应收（元）', num: true, r: r => clean(r.dueYuan) }, { k: 'collectedYuan', t: '实收（元）', num: true, r: r => clean(r.collectedYuan) }, { k: 'collectRatePct', t: '收缴率（%）', num: true, r: r => clean(r.collectRatePct) }, { k: 'targetMet', t: '考核结果', r: r => r.targetMet ? '达标' : '未达标' }],
    grants: [{ k: 'grantNo', t: '申请编号', r: r => clean(r.grantNo) }, { k: 'acceptDocNo', t: '验收单号', r: r => clean(r.acceptDocNo) }, { k: 'stewardId', t: '管护员编号', r: r => clean(r.stewardId) }, { k: 'auditedWan', t: '审核金额（万元）', num: true, r: r => clean(r.auditedWan) }, { k: 'applicant', t: '申请人', r: r => clean(r.applicant) }, { k: 'approver', t: '审批人', r: r => clean(r.approver) }, { k: 'status', t: '状态', r: r => clean(r.status) }, { k: 'op', t: '操作', r: r => r.status === '待拨付' && <Btn sm onClick={() => { setForm({ ...blank('disburse', String(r.plantId)), id: r.id }); setModal('disburse') }}>拨付核销</Btn> }],
    audits: [{ k: 'auditNo', t: '抽检编号', r: r => clean(r.auditNo) }, { k: 'stewardId', t: '管护员编号', r: r => clean(r.stewardId) }, { k: 'residualClMgL', t: '余氯（mg/L）', num: true, r: r => clean(r.residualClMgL) }, { k: 'turbidityNTU', t: '浊度（NTU）', num: true, r: r => clean(r.turbidityNTU) }, { k: 'passed', t: '结果', r: r => r.passed ? '合格' : '不合格 · 待整改' }, { k: 'auditedAt', t: '抽检时间', r: r => clean(r.auditedAt?.slice(0, 10)) }]
  }
  const titles = { stewards: '县域供水网格管护员', fees: '水费收缴考核', grants: '维修基金申请与拨付核销', audits: '农村末梢水质抽检联动' }
  return <div className="biz-page">
    <h2 className="biz-page-t">县域农村供水网格管护与运营</h2>
    <p className="biz-muted">统筹管护责任、收缴率目标、维修预算防重拨付，并联动末梢水质不合格整改。</p>
    {error && <div className="biz-alert biz-err" role="alert">加载失败：{error.error}</div>}
    <FilterBar><PlantSelect value={plantId} onChange={setPlantId} /></FilterBar>
    <Tabs items={kinds} value={tab} onChange={setTab} />
    <Card title={titles[tab]} ext={<Btn kind="pri" onClick={() => open(tab)}>新增记录</Btn>}>
      <Table columns={columns[tab]} rows={rows(tab)} loading={active.loading} empty="暂无记录" />
    </Card>
    {modal && form && <Modal title={modal === 'disburse' ? '维修基金拨付核销' : modal === 'restore' ? '整改复核确认' : '新增' + titles[modal]} onClose={() => !busy && close()} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>{modal === 'disburse' ? '确认核销' : modal === 'restore' ? '确认恢复' : '保存记录'}</Btn></>}>
      <div className="biz-grid">{modal !== 'restore' && modal !== 'disburse' && plantField}
        {modal === 'stewards' && <><Field label="管护员编号" req><Input value={form.stewardCode} onChange={v => set('stewardCode', v)} /></Field><Field label="管护员姓名" req><Input value={form.stewardName} onChange={v => set('stewardName', v)} /></Field><Field label="服务村" req><Input value={form.villageName} onChange={v => set('villageName', v)} /></Field>{numberField('年度维修基金（万元）', 'annualFundWan')}</>}
        {modal === 'fees' && <>{stewardField}<Field label="考核周期" req><Input value={form.period} onChange={v => set('period', v)} /></Field>{numberField('应收水费（元）', 'dueYuan')}{numberField('实收水费（元）', 'collectedYuan')}</>}
        {modal === 'grants' && <>{stewardField}<Field label="申请编号" req><Input value={form.grantNo} onChange={v => set('grantNo', v)} /></Field><Field label="工程验收单号" req><Input value={form.acceptDocNo} onChange={v => set('acceptDocNo', v)} /></Field>{numberField('审核金额（万元）', 'auditedWan')}<Field label="申请人" req><Input value={form.applicant} onChange={v => set('applicant', v)} /></Field></>}
        {modal === 'audits' && <>{stewardField}<Field label="抽检编号" req><Input value={form.auditNo} onChange={v => set('auditNo', v)} /></Field>{numberField('余氯（mg/L）', 'residualClMgL')}{numberField('浊度（NTU）', 'turbidityNTU')}<Field label="抽检备注"><Area value={form.remark || ''} onChange={v => set('remark', v)} /></Field></>}
        {modal === 'disburse' && <><Field label="拨付审批人" req><Input value={form.approver || ''} onChange={v => set('approver', v)} /></Field><p className="biz-muted">审批人需与申请人不同，服务端将再次校验可用年度预算并防止重复拨付。</p></>}
        {modal === 'restore' && <p className="biz-muted">请确认整改已完成，并经人工复核后恢复管护员考核状态。</p>}
      </div>
    </Modal>}
  </div>
}
