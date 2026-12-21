import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Tabs, Table, Btn, FilterBar, PlantSelect, Modal, Field, Input, Area, toast } from './kit'

const tabs = [{ k: 'reservoirs', n: '水库台账' }, { k: 'pre-releases', n: '腾库预泄' }, { k: 'dispatch-orders', n: '泄洪调度令' }, { k: 'downstream-acks', n: '下游乡镇叫应' }]
const form0 = id => ({ plantId: String(id || ''), reservoirId: '', orderId: '', calcNo: '', orderNo: '', ackNo: '', townName: '', contactPerson: '', inflowM3S: '', outflowM3S: '', durationHours: '', targetOutflowM3S: '', drafter: '', reason: '', reviewer: '', ackNote: '' })
export default function FloodReservoirOps() {
  const plants = usePlants(); const [tab, setTab] = useState('reservoirs'); const [plant, setPlant] = useState(''); const [modal, setModal] = useState(''); const [form, setForm] = useState(null); const [run, busy] = useAct()
  const suffix = plant ? '?plantId=' + plant : ''
  const reservoirs = useLoad(() => biz.get('/t68-flood-reservoir/reservoirs' + suffix), [plant])
  const releases = useLoad(() => biz.get('/t68-flood-reservoir/pre-releases' + suffix), [plant])
  const dispatches = useLoad(() => biz.get('/t68-flood-reservoir/dispatch-orders' + suffix), [plant])
  const acknowledgements = useLoad(() => biz.get('/t68-flood-reservoir/downstream-acks' + suffix), [plant])
  const all = [reservoirs, releases, dispatches, acknowledgements]; const refresh = () => all.forEach(x => x.reload())
  const current = tab === 'reservoirs' ? reservoirs : tab === 'pre-releases' ? releases : tab === 'dispatch-orders' ? dispatches : acknowledgements
  const rows = current.data?.list || current.data || []; const set = (k,v) => setForm(x => x ? { ...x, [k]: v } : x)
  const open = key => { setForm(form0(plants?.[0]?.id)); setModal(key) }; const close = () => { setModal(''); setForm(null) }
  const submit = async () => {
    if (!form) return
    if (!form.plantId || (modal === 'pre' && !form.reservoirId) || (modal === 'order' && (!form.reservoirId || !form.drafter.trim())) || (modal === 'new-ack' && (!form.orderId || !form.townName.trim()))) { toast.err('请填写必填字段并选择关联记录'); return }
    let result
    if (modal === 'pre') result = await run(() => biz.post('/t68-flood-reservoir/pre-releases', { ...form, plantId: Number(form.plantId), reservoirId: Number(form.reservoirId), inflowM3S: Number(form.inflowM3S), outflowM3S: Number(form.outflowM3S), durationHours: Number(form.durationHours) }), '预泄演算已登记')
    if (modal === 'order') result = await run(() => biz.post('/t68-flood-reservoir/dispatch-orders', { ...form, plantId: Number(form.plantId), reservoirId: Number(form.reservoirId), targetOutflowM3S: Number(form.targetOutflowM3S) }), '调度令草案已建立')
    if (modal === 'new-ack') result = await run(() => biz.post('/t68-flood-reservoir/downstream-acks', { ...form, plantId: Number(form.plantId), orderId: Number(form.orderId) }), '下游乡镇叫应已登记')
    if (result) { close(); refresh() }
  }
  const changeStatus = async () => { if (!form) return; const issue = modal === 'issue'; const path = issue ? '/dispatch-orders/' + form.id + '/issue' : '/downstream-acks/' + form.id + '/ack'; const body = issue ? { reviewer: form.reviewer } : { ackNote: form.ackNote }; const result = await run(() => biz.put('/t68-flood-reservoir' + path, body), issue ? '调度令已签发' : '叫应已确认'); if (result) { close(); refresh() } }
  const assetRows = reservoirs.data?.list || reservoirs.data || []; const orderRows = dispatches.data?.list || dispatches.data || []
  const op = (row, key, label) => row.status === key ? <Btn kind="pri" onClick={() => { setForm({ id: row.id, reviewer: '', ackNote: '' }); setModal(key === '待双签' ? 'issue' : 'ack') }}>{label}</Btn> : null
  let columns
  if (tab === 'reservoirs') columns = [{ k: 'resCode', t: '水库编号' }, { k: 'resName', t: '水库名称' }, { k: 'floodLimitM', t: '汛限水位（m）', num: true }, { k: 'currentLevelM', t: '当前水位（m）', num: true }, { k: 'totalCapWanM3', t: '总库容（万m³）', num: true }, { k: 'status', t: '状态' }]
  else if (tab === 'pre-releases') columns = [{ k: 'calcNo', t: '演算编号' }, { k: 'reservoirId', t: '水库' }, { k: 'inflowM3S', t: '入流（m³/s）', num: true }, { k: 'outflowM3S', t: '出流（m³/s）', num: true }, { k: 'durationHours', t: '历时（小时）', num: true }, { k: 'vacatedWanM3', t: '腾库量（万m³）', num: true }, { k: 'operator', t: '操作人' }]
  else if (tab === 'dispatch-orders') columns = [{ k: 'orderNo', t: '调度令编号' }, { k: 'targetOutflowM3S', t: '目标流量（m³/s）', num: true }, { k: 'drafter', t: '起草人' }, { k: 'reviewer', t: '复核人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: row => op(row, '待双签', '双签签发') }]
  else columns = [{ k: 'ackNo', t: '叫应编号' }, { k: 'townName', t: '下游乡镇' }, { k: 'contactPerson', t: '联系人' }, { k: 'ackNote', t: '叫应记录' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: row => op(row, '待叫应', '确认叫应') }]
  return <><Tabs items={tabs} value={tab} onChange={setTab} /><FilterBar><PlantSelect value={plant} onChange={setPlant} all="全部厂站" plants={plants} /></FilterBar><FilterBar right={<>{tab === 'pre-releases' && <Btn kind="pri" onClick={() => open('pre')}>新增</Btn>}{tab === 'dispatch-orders' && <Btn kind="pri" onClick={() => open('order')}>新增</Btn>}{tab === 'downstream-acks' && <Btn kind="pri" onClick={() => open('new-ack')}>新增</Btn>}<Btn onClick={refresh}>刷新</Btn></>} /><Table columns={columns} rows={rows} loading={current.loading} empty="暂无记录" />
  {form && ['pre','order','new-ack'].includes(modal) && <Modal title={modal === 'pre' ? '腾库预泄演算' : modal === 'order' ? '新建泄洪调度令' : '登记下游乡镇叫应'} onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}><div className="biz-grid"><Field label="厂站" req><PlantSelect value={form.plantId} onChange={v => set('plantId',v)} all={false} plants={plants} /></Field>
  {modal === 'pre' && <><Field label="水库" req><select className="biz-in" value={form.reservoirId} onChange={e => set('reservoirId',e.target.value)}><option value="">请选择水库</option>{assetRows.filter(x => String(x.plantId) === form.plantId).map(x => <option key={x.id} value={x.id}>{x.resName}</option>)}</select></Field>{[['calcNo','演算编号','text'],['inflowM3S','入流（m³/s）','number'],['outflowM3S','出流（m³/s）','number'],['durationHours','历时（小时）','number']].map(([k,n,type]) => <Field key={k} label={n} req><Input type={type} value={form[k]} onChange={v => set(k,v)} /></Field>)}</>}
  {modal === 'order' && <><Field label="水库" req><select className="biz-in" value={form.reservoirId} onChange={e => set('reservoirId',e.target.value)}><option value="">请选择水库</option>{assetRows.filter(x => String(x.plantId) === form.plantId).map(x => <option key={x.id} value={x.id}>{x.resName}</option>)}</select></Field>{[['orderNo','调度令编号'],['targetOutflowM3S','目标流量（m³/s）'],['drafter','起草人']].map(([k,n]) => <Field key={k} label={n} req><Input type={k === 'targetOutflowM3S' ? 'number' : 'text'} value={form[k]} onChange={v => set(k,v)} /></Field>)}<Field label="调度原因" req><Area value={form.reason} onChange={v => set('reason',v)} /></Field></>}
  {modal === 'new-ack' && <><Field label="调度令" req><select className="biz-in" value={form.orderId} onChange={e => set('orderId',e.target.value)}><option value="">请选择调度令</option>{orderRows.filter(x => String(x.plantId) === form.plantId).map(x => <option key={x.id} value={x.id}>{x.orderNo}</option>)}</select></Field>{[['ackNo','叫应编号'],['townName','下游乡镇'],['contactPerson','联系人']].map(([k,n]) => <Field key={k} label={n} req><Input value={form[k]} onChange={v => set(k,v)} /></Field>)}</>}
  </div></Modal>}
  {form && ['issue','ack'].includes(modal) && <Modal title={modal === 'issue' ? '双签签发泄洪调度令' : '确认下游乡镇叫应'} onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={changeStatus}>确认</Btn></>}><Field label={modal === 'issue' ? '复核人' : '叫应记录'} req>{modal === 'issue' ? <Input value={form.reviewer} onChange={v => set('reviewer',v)} /> : <Area value={form.ackNote} onChange={v => set('ackNote',v)} />}</Field></Modal>}</>
}
