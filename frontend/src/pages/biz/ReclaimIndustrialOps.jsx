import React, { useState } from 'react'
import { biz, useLoad, usePlants, useAct, Tabs, Stat, Table, FilterBar, PlantSelect, Btn, Modal, Field, Input, Area, Select, Tag, toast } from './kit'

const tabs = [{ k: 'contracts', n: '分质水价协议' }, { k: 'quality-logs', n: '在线水质门禁' }, { k: 'return-events', n: '退水处置' }, { k: 'cooling-stats', n: '冷却水置换' }]
const fresh = () => ({ plantId: '', contractId: '', contractNo: '', enterpriseName: '', usageType: '循环冷却', unitPrice: '', quotaM3Day: '', sampleNo: '', turbidityNtu: '', conductivityUs: '', residualClMgL: '', sampledAt: new Date().toISOString().slice(0, 16), period: '', freshSavedM3: '', totalCoolingM3: '', targetRatePct: '65' })
const num = v => (v === '' || v == null ? 0 : Number(v))
const showNum = v => (v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : Number(v))

export default function ReclaimIndustrialOps() {
  const [tab, setTab] = useState('contracts')
  const [plantId, setPlantId] = useState('')
  const [open, setOpen] = useState(false)
  const [resume, setResume] = useState(null)
  const [form, setForm] = useState(fresh)
  const [run, busy] = useAct()
  const plants = usePlants()
  const st = useLoad(() => biz.get('/t65-reclaim-net/' + tab, { plantId }), [tab, plantId])
  const rows = st.data?.list || []
  const patch = v => setForm(old => ({ ...old, ...v }))
  const create = () => {
    setForm({ ...fresh(), plantId: plantId || (plants[0]?.id ? String(plants[0].id) : '') })
    setOpen(true)
  }
  const save = async () => {
    const body = { ...form, plantId: num(form.plantId || plantId), contractId: num(form.contractId) }
    if (!body.plantId) { toast.err('请选择厂站'); return }
    if (tab === 'contracts') Object.assign(body, { unitPrice: num(form.unitPrice), quotaM3Day: num(form.quotaM3Day) })
    if (tab === 'quality-logs') Object.assign(body, { turbidityNtu: num(form.turbidityNtu), conductivityUs: num(form.conductivityUs), residualClMgL: num(form.residualClMgL), sampledAt: form.sampledAt ? new Date(form.sampledAt).toISOString() : new Date().toISOString() })
    if (tab === 'cooling-stats') Object.assign(body, { freshSavedM3: num(form.freshSavedM3), totalCoolingM3: num(form.totalCoolingM3), targetRatePct: num(form.targetRatePct) })
    const ok = await run(() => biz.post('/t65-reclaim-net/' + tab, body), '记录已保存')
    if (ok) { setOpen(false); st.reload() }
  }
  const submitResume = async () => {
    if (!resume?.approver?.trim()) { toast.err('请填写审批人'); return }
    const ok = await run(() => biz.put('/t65-reclaim-net/return-events/' + resume.row.id + '/resume', { approver: resume.approver.trim(), resumeNote: (resume.resumeNote || '').trim() }), '已审批恢复供水')
    if (ok) { setResume(null); st.reload() }
  }
  const cols = tab === 'contracts'
    ? [{ k: 'contractNo', t: '协议编号' }, { k: 'enterpriseName', t: '企业' }, { k: 'usageType', t: '用途' }, { k: 'unitPrice', t: '水价', num: true, r: r => showNum(r.unitPrice) }, { k: 'quotaM3Day', t: '日配额（m³）', num: true, r: r => showNum(r.quotaM3Day) }, { k: 'supplyStatus', t: '供水状态', r: r => <Tag c={r.supplyStatus === '正常供水' ? 'green' : 'red'}>{r.supplyStatus || '--'}</Tag> }, { k: 'status', t: '履约状态' }]
    : tab === 'quality-logs'
      ? [{ k: 'sampleNo', t: '样品编号' }, { k: 'turbidityNtu', t: '浊度（NTU）', num: true, r: r => showNum(r.turbidityNtu) }, { k: 'conductivityUs', t: '电导率（μS/cm）', num: true, r: r => showNum(r.conductivityUs) }, { k: 'residualClMgL', t: '余氯（mg/L）', num: true, r: r => showNum(r.residualClMgL) }, { k: 'passed', t: '门禁结果', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格' : '不合格'}</Tag> }, { k: 'failReason', t: '判定说明', r: r => r.failReason || '--' }, { k: 'sampledAt', t: '采样时间', r: r => r.sampledAt ? String(r.sampledAt).slice(0, 16).replace('T', ' ') : '--' }]
      : tab === 'return-events'
        ? [{ k: 'eventNo', t: '事件编号' }, { k: 'triggerReason', t: '触发原因', r: r => r.triggerReason || '--' }, { k: 'divertedM3', t: '退水量（m³）', num: true, r: r => showNum(r.divertedM3) }, { k: 'operator', t: '操作人', r: r => r.operator || '--' }, { k: 'approver', t: '审批人', r: r => r.approver || '--' }, { k: 'status', t: '状态', r: r => <Tag c={r.status === '已恢复供水' ? 'green' : 'orange'}>{r.status || '--'}</Tag> }, { k: 'op', t: '办理', r: r => r.status === '待退水处置' ? <Btn sm kind="pri" onClick={() => setResume({ row: r, approver: '', resumeNote: '' })}>恢复外供</Btn> : '已恢复' }]
        : [{ k: 'period', t: '周期' }, { k: 'freshSavedM3', t: '节约新水（m³）', num: true, r: r => showNum(r.freshSavedM3) }, { k: 'totalCoolingM3', t: '冷却水量（m³）', num: true, r: r => showNum(r.totalCoolingM3) }, { k: 'replaceRatePct', t: '置换率（%）', num: true, r: r => showNum(r.replaceRatePct) }, { k: 'targetRatePct', t: '目标（%）', num: true, r: r => showNum(r.targetRatePct) }, { k: 'targetMet', t: '考核', r: r => <Tag c={r.targetMet ? 'green' : 'orange'}>{r.targetMet ? '达标' : '未达标'}</Tag> }]
  const field = (label, key, type = 'text') => <Field label={label}><Input type={type} value={form[key]} onChange={v => patch({ [key]: v })} /></Field>
  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">工业园区再生水专网运营</h2>
          <div className="biz-page-s">分质供水协议、GB/T 19923 在线退水门禁与冷却水置换考核</div>
        </div>
        {tab !== 'return-events' && <Btn kind="pri" onClick={create}>新增记录</Btn>}
      </div>
      <Tabs value={tab} onChange={setTab} items={tabs} />
      <FilterBar right={<Btn onClick={st.reload}>刷新</Btn>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
      <div className="biz-stats">
        <Stat k="当前记录" v={st.loading ? '--' : rows.length} unit="条" tone="blue" />
        <Stat k="在线合格率" v={tab === 'quality-logs' && rows.length ? String(Math.round(rows.filter(x => x.passed).length / rows.length * 100)) + '%' : '--'} tone="green" />
      </div>
      {st.error && <div className="biz-alert biz-err">{st.error}</div>}
      <Table rows={rows} loading={st.loading} columns={cols} empty="暂无记录" />
      {open && (
        <Modal title="新增业务记录" onClose={() => !busy && setOpen(false)} footer={<><Btn disabled={busy} onClick={() => setOpen(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
          <Field label="厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => patch({ plantId: v })} /></Field>
          {tab !== 'contracts' && field('协议ID', 'contractId', 'number')}
          {tab === 'contracts' && <>{field('协议号', 'contractNo')}{field('企业名称', 'enterpriseName')}<Field label="供水用途"><Select value={form.usageType} options={['循环冷却', '工艺冲洗', '绿化杂用']} onChange={v => patch({ usageType: v })} /></Field>{field('水价', 'unitPrice', 'number')}{field('日配额（m³）', 'quotaM3Day', 'number')}</>}
          {tab === 'quality-logs' && <>{field('样品编号', 'sampleNo')}{field('浊度（NTU）', 'turbidityNtu', 'number')}{field('电导率（μS/cm）', 'conductivityUs', 'number')}{field('余氯（mg/L）', 'residualClMgL', 'number')}</>}
          {tab === 'cooling-stats' && <>{field('周期', 'period')}{field('节约新水（m³）', 'freshSavedM3', 'number')}{field('冷却水量（m³）', 'totalCoolingM3', 'number')}{field('目标置换率（%）', 'targetRatePct', 'number')}</>}
        </Modal>
      )}
      {resume && (
        <Modal title="恢复外供审批" onClose={() => !busy && setResume(null)} footer={<><Btn disabled={busy} onClick={() => setResume(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitResume}>确认恢复</Btn></>}>
          <div className="biz-alert">退水事件：{resume.row.eventNo}。须存在晚于触发时间的同协议合格复测记录且由异人审批。</div>
          <Field label="审批人" req><Input value={resume.approver} onChange={v => setResume(x => ({ ...x, approver: v }))} /></Field>
          <Field label="恢复说明"><Area value={resume.resumeNote} onChange={v => setResume(x => ({ ...x, resumeNote: v }))} /></Field>
        </Modal>
      )}
    </div>
  )
}
