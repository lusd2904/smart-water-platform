import React, { useEffect, useMemo, useState } from 'react'
import { Area, Btn, Card, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, Tabs, toast, useAct, useLoad, usePlants } from './kit'
import { biz } from './kit'

const listOf = x => Array.isArray(x?.list) ? x.list : []
const fmt = (v, digits = 2) => Number.isFinite(Number(v)) ? Number(v).toFixed(digits) : '--'

export default function DesalinationSwroOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('trains')
  const [modal, setModal] = useState('')
  const [verifyRow, setVerifyRow] = useState(null)
  const [run, busy] = useAct()
  const trainsState = useLoad(() => biz.get('/t66-desalination/trains', { plantId }), [plantId])
  const logsState = useLoad(() => biz.get('/t66-desalination/ro-logs', { plantId }), [plantId])
  const cipState = useLoad(() => biz.get('/t66-desalination/cip-orders', { plantId }), [plantId])
  const brineState = useLoad(() => biz.get('/t66-desalination/brine-discharges', { plantId }), [plantId])
  const trains = useMemo(() => listOf(trainsState.data), [trainsState.data])
  const logs = useMemo(() => listOf(logsState.data), [logsState.data])
  const cips = useMemo(() => listOf(cipState.data), [cipState.data])
  const brines = useMemo(() => listOf(brineState.data), [brineState.data])
  const states = [trainsState, logsState, cipState, brineState]
  const loadError = states.find(s => s.error)?.error
  const reload = () => { trainsState.reload(); logsState.reload(); cipState.reload(); brineState.reload() }
  const currentPlant = plantId || (plants[0]?.id ? String(plants[0].id) : '')
  const trainOptions = trains.map(t => ({ v: String(t.id), n: (t.trainCode || '膜列') + ' · ' + (t.trainName || '') }))
  const showModal = type => { setModal(type); setVerifyRow(null) }
  const closeModal = () => { setModal(''); setVerifyRow(null) }
  const verify = async () => {
    if (!verifyRow) return
    const result = await run(() => biz.put('/t66-desalination/cip-orders/' + verifyRow.id + '/verify', { verifier: verifyRow.verifier, postDeltaPBar: Number(verifyRow.postDeltaPBar) }), '清洗验收已完成')
    if (result) { closeModal(); reload() }
  }
  return <div>
    {loadError && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>加载失败：{loadError}</div>}
    <FilterBar right={<><Btn onClick={reload}>刷新</Btn><Btn kind="pri" onClick={() => showModal('log')}>新增运行日志</Btn><Btn kind="pri" onClick={() => showModal('brine')}>登记浓盐水排放</Btn></>}>
      <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
    </FilterBar>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'trains', n: '膜列状态' }, { k: 'logs', n: '运行能效' }, { k: 'cip', n: 'CIP 清洗验收' }, { k: 'brine', n: '浓盐水排放' }]} />
    {tab === 'trains' && <Card title="SWRO 膜组运行状态"><Table empty="暂无记录" rows={trains} columns={[
      { k: 'trainCode', t: '膜列编号' }, { k: 'trainName', t: '膜列名称' }, { k: 'capacityM3Day', t: '设计产能（m³/d）', num: true, r: row => fmt(row.capacityM3Day, 0) }, { k: 'status', t: '运行状态' },
    ]} /></Card>}
    {tab === 'logs' && <Card title="运行日志与能效核算"><Table empty="暂无记录" rows={logs} columns={[
      { k: 'logNo', t: '记录编号' }, { k: 'trainId', t: '膜列', r: row => trains.find(t => t.id === row.trainId)?.trainCode || ('#' + row.trainId) }, { k: 'recoveryPct', t: '回收率（%）', num: true, r: row => fmt(row.recoveryPct) }, { k: 'saltRejPct', t: '脱盐率（%）', num: true, r: row => fmt(row.saltRejPct) }, { k: 'specEnergyKwhM3', t: '吨水电耗（kWh/m³）', num: true, r: row => fmt(row.specEnergyKwhM3) }, { k: 'deltaPBar', t: '压差（bar）', num: true, r: row => fmt(row.deltaPBar) }, { k: 'needCip', t: 'CIP 门禁', r: row => row.needCip ? '需清洗' : '正常' }, { k: 'loggedAt', t: '记录时间', r: row => row.loggedAt ? new Date(row.loggedAt).toLocaleString() : '--' },
    ]} /></Card>}
    {tab === 'cip' && <Card title="CIP 工单与独立验收"><Table empty="暂无记录" rows={cips} columns={[
      { k: 'orderNo', t: '工单编号' }, { k: 'trainId', t: '膜列', r: row => trains.find(t => t.id === row.trainId)?.trainCode || ('#' + row.trainId) }, { k: 'chemicalPlan', t: '清洗方案', r: row => row.chemicalPlan || '--' }, { k: 'operator', t: '操作人' }, { k: 'status', t: '状态' }, { k: 'postDeltaPBar', t: '清洗后压差（bar）', num: true, r: row => row.postDeltaPBar == null ? '--' : fmt(row.postDeltaPBar) }, { k: 'op', t: '操作', r: row => row.status === '待清洗' ? <Btn sm kind="pri" onClick={() => setVerifyRow({ ...row, verifier: '', postDeltaPBar: '' })}>验收</Btn> : '—' },
    ]} /></Card>}
    {tab === 'brine' && <Card title="浓盐水合规排放记录"><Table empty="暂无记录" rows={brines} columns={[
      { k: 'dischargeNo', t: '排放编号' }, { k: 'trainId', t: '膜列', r: row => trains.find(t => t.id === row.trainId)?.trainCode || ('#' + row.trainId) }, { k: 'brineFlowM3H', t: '排放流量（m³/h）', num: true, r: row => fmt(row.brineFlowM3H) }, { k: 'residualClMgL', t: '余氯（mg/L）', num: true, r: row => fmt(row.residualClMgL, 3) }, { k: 'tempRiseC', t: '温升（℃）', num: true, r: row => fmt(row.tempRiseC) }, { k: 'salinityG_L', t: '盐度（g/L）', num: true, r: row => fmt(row.salinityG_L) }, { k: 'operator', t: '操作人' }, { k: 'dischargedAt', t: '排放时间', r: row => row.dischargedAt ? new Date(row.dischargedAt).toLocaleString() : '--' },
    ]} /></Card>}
    {modal && <CreateModal type={modal} plantId={currentPlant} trains={trainOptions} busy={busy} onClose={closeModal} onSubmit={async body => { const path = modal === 'log' ? '/t66-desalination/ro-logs' : '/t66-desalination/brine-discharges'; const result = await run(() => biz.post(path, body), modal === 'log' ? '运行日志已保存' : '排放记录已登记'); if (result) { closeModal(); reload() } }} />}
    {verifyRow && <Modal title="CIP 清洗验收" onClose={() => setVerifyRow(null)} footer={<><Btn onClick={() => setVerifyRow(null)}>取消</Btn><Btn kind="pri" disabled={busy} onClick={verify}>确认验收</Btn></>}>
      <Field label="验收人" req><Input value={verifyRow.verifier} onChange={v => setVerifyRow(s => ({ ...s, verifier: v }))} placeholder="请输入独立验收人" /></Field>
      <Field label="清洗后压差（bar）" req><Input type="number" value={verifyRow.postDeltaPBar} onChange={v => setVerifyRow(s => ({ ...s, postDeltaPBar: v }))} min="0" step="0.01" /></Field>
      <div className="biz-hint">须低于 2.0 bar，且验收人不得与操作人相同。</div>
    </Modal>}
  </div>
}

function CreateModal({ type, plantId, trains, busy, onClose, onSubmit }) {
  const [form, setForm] = useState(() => type === 'log' ? { plantId, trainId: trains[0]?.v || '', logNo: '', feedFlowM3H: '', permeateFlowM3H: '', feedTdsMgL: '', permeateTdsMgL: '', powerKW: '', deltaPBar: '' } : { plantId, trainId: trains[0]?.v || '', dischargeNo: '', brineFlowM3H: '', residualClMgL: '', tempRiseC: '', salinityG_L: '', operator: '' })
  const trainState = useLoad(() => biz.get('/t66-desalination/trains', { plantId: form?.plantId }), [form?.plantId])
  const plantTrains = listOf(trainState.data).map(t => ({ v: String(t.id), n: (t.trainCode || '膜列') + ' · ' + (t.trainName || '') }))
  const availableTrains = plantTrains.length ? plantTrains : (form?.plantId === plantId ? trains : [])
  useEffect(() => { if (form && !form.trainId && availableTrains[0]?.v) setForm(s => s ? { ...s, trainId: availableTrains[0].v } : s) }, [form, availableTrains])
  const set = (k, v) => setForm(s => s ? { ...s, [k]: v } : s)
  const submit = () => {
    if (!form) return
    if (!form.plantId || !form.trainId) { toast.err('请选择厂站和膜列'); return }
    const common = { plantId: Number(form.plantId), trainId: Number(form.trainId) }
    const keys = type === 'log' ? ['feedFlowM3H', 'permeateFlowM3H', 'feedTdsMgL', 'permeateTdsMgL', 'powerKW', 'deltaPBar'] : ['brineFlowM3H', 'residualClMgL', 'tempRiseC', 'salinityG_L']
    const numeric = Object.fromEntries(keys.map(k => [k, Number(form[k])]))
    if (Object.values(numeric).some(v => !Number.isFinite(v))) { toast.err('请填写有效数值'); return }
    const body = type === 'log' ? { ...common, logNo: form.logNo.trim(), ...numeric } : { ...common, dischargeNo: form.dischargeNo.trim(), operator: form.operator.trim(), ...numeric }
    onSubmit(body)
  }
  if (!form) return null
  return <Modal title={type === 'log' ? '新增 SWRO 运行日志' : '登记浓盐水排放'} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <Field label="厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(s => s ? { ...s, plantId: v, trainId: '' } : s)} all={false} /></Field>
    <Field label="膜列" req><Select value={form.trainId} onChange={v => set('trainId', v)} options={availableTrains} all="选择膜列" /></Field>
    {type === 'log' ? <><Field label="记录编号"><Input value={form.logNo} onChange={v => set('logNo', v)} placeholder="可选" /></Field><Field label="进水流量（m³/h）" req><Input type="number" value={form.feedFlowM3H} onChange={v => set('feedFlowM3H', v)} min="0" step="0.01" /></Field><Field label="产水流量（m³/h）" req><Input type="number" value={form.permeateFlowM3H} onChange={v => set('permeateFlowM3H', v)} min="0" step="0.01" /></Field><Field label="进水 TDS（mg/L）" req><Input type="number" value={form.feedTdsMgL} onChange={v => set('feedTdsMgL', v)} min="0" step="1" /></Field><Field label="产水 TDS（mg/L）" req><Input type="number" value={form.permeateTdsMgL} onChange={v => set('permeateTdsMgL', v)} min="0" step="1" /></Field><Field label="功率（kW）" req><Input type="number" value={form.powerKW} onChange={v => set('powerKW', v)} min="0" step="0.01" /></Field><Field label="压差（bar）" req><Input type="number" value={form.deltaPBar} onChange={v => set('deltaPBar', v)} min="0" step="0.01" /></Field><Area value="服务端自动核算能效，达到门限时自动建立 CIP 工单。" onChange={() => {}} readOnly rows={2} /></> : <><Field label="排放编号"><Input value={form.dischargeNo} onChange={v => set('dischargeNo', v)} placeholder="可选" /></Field><Field label="排放流量（m³/h）" req><Input type="number" value={form.brineFlowM3H} onChange={v => set('brineFlowM3H', v)} min="0" step="0.01" /></Field><Field label="余氯（mg/L）" req><Input type="number" value={form.residualClMgL} onChange={v => set('residualClMgL', v)} min="0" step="0.001" /></Field><Field label="温升（℃）" req><Input type="number" value={form.tempRiseC} onChange={v => set('tempRiseC', v)} min="0" step="0.01" /></Field><Field label="盐度（g/L）" req><Input type="number" value={form.salinityG_L} onChange={v => set('salinityG_L', v)} min="0" step="0.1" /></Field><Field label="操作人"><Input value={form.operator} onChange={v => set('operator', v)} /></Field></>}
  </Modal>
}
