import React, { useState } from 'react'
import { biz, useLoad, usePlants, useAct, Table, Tabs, Btn, Input, Area, Field, Modal, Tag, FilterBar, PlantSelect, toast } from './kit'

const tabs = [{ k: 'gates', n: '闸门台账' }, { k: 'orders', n: '启闭指令' }, { k: 'flow-calcs', n: '流量核算' }, { k: 'patrols', n: '巡闸记录' }]
const num = v => (v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : Number(v).toFixed(2))
const dt = v => { if (!v) return '--'; const d = new Date(v); return Number.isFinite(d.getTime()) ? d.toISOString().slice(0, 16).replace('T', ' ') : '--' }

export default function HydroGateAutoOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('gates')
  const [form, setForm] = useState({ plantId: '', gateId: '', orderNo: '', targetOpenM: '', issuer: '', reason: '' })
  const [execModal, setExecModal] = useState(null)
  const [closeModal, setCloseModal] = useState(null)
  const [run, busy] = useAct()
  const data = useLoad(() => biz.get('/t65-hydro-gate/' + tab, { plantId }), [tab, plantId])
  const rows = data.data?.list || []
  const set = k => v => setForm(f => ({ ...f, [k]: v }))

  const submit = async () => {
    const p = form.plantId || (plants[0]?.id ? String(plants[0].id) : '')
    if (!p || !form.gateId || !form.orderNo.trim() || form.targetOpenM === '' || !form.issuer.trim()) {
      toast.err('请完整填写厂站、指令编号、闸门、目标开度和签发人')
      return
    }
    const ok = await run(() => biz.post('/t65-hydro-gate/orders', {
      plantId: Number(p),
      gateId: Number(form.gateId),
      orderNo: form.orderNo.trim(),
      targetOpenM: Number(form.targetOpenM),
      issuer: form.issuer.trim(),
      reason: form.reason.trim(),
    }), '启闭指令已创建')
    if (ok) {
      setForm({ plantId: '', gateId: '', orderNo: '', targetOpenM: '', issuer: '', reason: '' })
      data.reload()
    }
  }

  const submitExecute = async () => {
    if (!execModal) return
    const ok = await run(() => biz.put('/t65-hydro-gate/orders/' + execModal.row.id + '/execute', { reviewer: (execModal.reviewer || '').trim() }), '指令已执行')
    if (ok) { setExecModal(null); data.reload() }
  }

  const submitClose = async () => {
    if (!closeModal) return
    const ok = await run(() => biz.put('/t65-hydro-gate/patrols/' + closeModal.row.id + '/close', {}), '巡闸记录已闭环')
    if (ok) { setCloseModal(null); data.reload() }
  }

  const cols = tab === 'gates'
    ? [{ k: 'gateCode', t: '闸门编号' }, { k: 'gateName', t: '闸门名称' }, { k: 'widthM', t: '闸宽(m)', num: true, r: x => num(x.widthM) }, { k: 'currentOpenM', t: '当前开度(m)', num: true, r: x => num(x.currentOpenM) }, { k: 'controlMode', t: '控制方式' }, { k: 'status', t: '状态', r: x => <Tag c={x.status === '正常' ? 'green' : 'red'}>{x.status || '--'}</Tag> }]
    : tab === 'orders'
      ? [{ k: 'orderNo', t: '指令编号' }, { k: 'targetOpenM', t: '目标开度(m)', num: true, r: x => num(x.targetOpenM) }, { k: 'deltaOpenM', t: '变化量(m)', num: true, r: x => num(x.deltaOpenM) }, { k: 'issuer', t: '签发人' }, { k: 'reviewer', t: '复核人', r: x => x.reviewer || '--' }, { k: 'status', t: '状态', r: x => <Tag c={x.status === '已执行' ? 'green' : 'orange'}>{x.status || '--'}</Tag> }, { k: 'executedAt', t: '执行时间', r: x => dt(x.executedAt) }, { k: 'op', t: '操作', r: x => x.status === '待执行' ? <Btn sm kind="pri" onClick={() => setExecModal({ row: x, reviewer: '' })}>执行</Btn> : '--' }]
      : tab === 'flow-calcs'
        ? [{ k: 'calcNo', t: '核算编号' }, { k: 'openM', t: '开度(m)', num: true, r: x => num(x.openM) }, { k: 'headDiffM', t: '水头差(m)', num: true, r: x => num(x.headDiffM) }, { k: 'dischargeCoeff', t: '流量系数', num: true, r: x => num(x.dischargeCoeff) }, { k: 'calcFlowM3S', t: '流量(m³/s)', num: true, r: x => num(x.calcFlowM3S) }, { k: 'calcAt', t: '核算时间', r: x => dt(x.calcAt) }]
        : [{ k: 'patrolNo', t: '巡闸编号' }, { k: 'defectLevel', t: '缺陷等级', r: x => <Tag c={x.defectLevel === '严重' ? 'red' : x.defectLevel === '一般' ? 'orange' : 'green'}>{x.defectLevel || '--'}</Tag> }, { k: 'description', t: '巡检描述' }, { k: 'inspector', t: '巡检人' }, { k: 'status', t: '状态' }, { k: 'patrolledAt', t: '巡检时间', r: x => dt(x.patrolledAt) }, { k: 'op', t: '操作', r: x => x.status === '待整改' ? <Btn sm kind="pri" onClick={() => setCloseModal({ row: x })}>闭环</Btn> : '--' }]

  return (
    <section className="biz-page">
      <header className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">灌区与排涝泵闸自动化调度</h2>
          <div className="biz-page-s">孔流核算、机电联锁与汛期巡闸闭环留痕</div>
        </div>
        <span className="biz-sp" />
        <Btn sm onClick={() => data.reload()}>刷新</Btn>
      </header>
      <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
      <Tabs value={tab} onChange={setTab} items={tabs} />
      {tab === 'orders' && (
        <div className="biz-card" style={{ display: 'flex', gap: 8, flexWrap: 'wrap', padding: 12, marginBottom: 12 }}>
          <PlantSelect all={false} plants={plants} value={form.plantId || (plants[0]?.id ? String(plants[0].id) : '')} onChange={set('plantId')} />
          <Input value={form.orderNo} onChange={set('orderNo')} placeholder="指令编号" style={{ width: 150 }} />
          <Input type="number" value={form.gateId} onChange={set('gateId')} placeholder="闸门ID" style={{ width: 100 }} />
          <Input type="number" value={form.targetOpenM} onChange={set('targetOpenM')} placeholder="目标开度(m)" style={{ width: 120 }} />
          <Input value={form.issuer} onChange={set('issuer')} placeholder="签发人" style={{ width: 120 }} />
          <Area value={form.reason} onChange={set('reason')} placeholder="调度原因" style={{ width: 220, height: 34 }} />
          <Btn kind="pri" loading={busy} onClick={submit}>新建指令</Btn>
        </div>
      )}
      {data.error && <div className="biz-alert biz-err">{data.error}</div>}
      <Table columns={cols} rows={rows} loading={data.loading} empty="暂无记录" />
      {execModal && (
        <Modal title={'执行启闭指令：' + execModal.row.orderNo} onClose={() => !busy && setExecModal(null)} footer={<><Btn disabled={busy} onClick={() => setExecModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitExecute}>确认执行</Btn></>}>
          <div className="biz-alert">单次开度变化达到 1.0m 时必须由异人复核；闸门处于检修锁定或存在严重未闭环缺陷时将硬拦截。</div>
          <Field label="复核人"><Input value={execModal.reviewer} onChange={v => setExecModal(m => ({ ...m, reviewer: v }))} placeholder="大开度变更必填（不得与签发人相同）" /></Field>
        </Modal>
      )}
      {closeModal && (
        <Modal title="巡闸缺陷闭环确认" onClose={() => !busy && setCloseModal(null)} footer={<><Btn disabled={busy} onClick={() => setCloseModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitClose}>确认闭环</Btn></>}>
          <p>确认巡闸记录“{closeModal.row.patrolNo}”已完成现场整改并闭环？</p>
        </Modal>
      )}
    </section>
  )
}
