import React, { useState } from 'react'
import { biz, usePlants, useLoad, useAct, FilterBar, PlantSelect, Table, Btn, Modal, Field, Input, Select, toast } from './kit'

const fmt = v => v ? String(v).slice(0, 16).replace('T', ' ') : '—'
const blankTank = { plantId: '', tankCode: '', communityName: '', pumpRoomName: '', volumeM3: '', cycleDays: 180 }
const blankOrder = { plantId: '', tankId: '', orderNo: '', vendorName: '', hygieneLicenseNo: '', workerName: '', healthCertNo: '', healthCertExpiry: '', washDate: '' }
const blankCheck = { plantId: '', tankId: '', orderId: '', residualChlorine: '', turbidityNtu: '', colonyCountCfu: '', labName: '' }

export default function SecondaryWaterTankOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('tanks')
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const tanks = useLoad(() => biz.get('/t70-sec-water/tanks', { plantId }), [plantId])
  const orders = useLoad(() => biz.get('/t70-sec-water/wash-orders', { plantId }), [plantId])
  const checks = useLoad(() => biz.get('/t70-sec-water/quality-checks', { plantId }), [plantId])
  const signs = useLoad(() => biz.get('/t70-sec-water/public-signs', { plantId }), [plantId])
  const current = tab === 'tanks' ? tanks : tab === 'orders' ? orders : tab === 'checks' ? checks : signs
  const rows = current.data?.list || []
  const reload = () => { tanks.reload(); orders.reload(); checks.reload(); signs.reload() }
  const selectedTanks = (tanks.data?.list || []).filter(x => !form?.plantId || String(x.plantId) === String(form.plantId))
  const selectedOrders = (orders.data?.list || []).filter(x => !form?.plantId || String(x.plantId) === String(form.plantId))

  const openCreate = kind => {
    const p = String(plantId || plants[0]?.id || '')
    if (!p) { toast.err('请先选择归属厂站'); return }
    setForm(kind === 'tank' ? { ...blankTank, plantId: p } : kind === 'order' ? { ...blankOrder, plantId: p } : { ...blankCheck, plantId: p })
  }
  const save = async () => {
    if (form === null) return
    const kind = form.tankCode != null ? 'tank' : form.orderNo != null ? 'order' : 'check'
    const path = kind === 'tank' ? '/t70-sec-water/tanks' : kind === 'order' ? '/t70-sec-water/wash-orders' : '/t70-sec-water/quality-checks'
    const body = { ...form }
    for (const k of ['plantId', 'tankId', 'orderId', 'cycleDays']) if (body[k] !== '' && body[k] != null) body[k] = Number(body[k])
    for (const k of ['volumeM3', 'residualChlorine', 'turbidityNtu', 'colonyCountCfu']) if (body[k] !== '' && body[k] != null) body[k] = Number(body[k])
    if (body.healthCertExpiry && String(body.healthCertExpiry).length === 10) body.healthCertExpiry += 'T23:59:59Z'
    else if (!body.healthCertExpiry) delete body.healthCertExpiry
    if (body.washDate && String(body.washDate).length === 10) body.washDate += 'T08:00:00Z'
    else if (!body.washDate) delete body.washDate
    const ok = await run(() => biz.post(path, body), '记录已保存')
    if (ok) { setForm(null); reload() }
  }
  const scan = async () => { const ok = await run(() => biz.post('/t70-sec-water/tanks/scan-overdue', {}), '已完成超期扫描'); if (ok) reload() }
  const verify = async row => { const ok = await run(() => biz.put('/t70-sec-water/wash-orders/' + row.id + '/verify', { verifier: '' }), '已验收并公示'); if (ok) reload() }
  const tankName = id => { const x = (tanks.data?.list || []).find(t => Number(t.id) === Number(id)); return x ? (x.tankCode || '水箱') + '（' + (x.communityName || '—') + '）' : '—' }
  const orderName = id => { const x = (orders.data?.list || []).find(t => Number(t.id) === Number(id)); return x ? x.orderNo || '—' : '—' }
  const columns = tab === 'tanks' ? [
    { k: 'tankCode', t: '水箱编号' }, { k: 'communityName', t: '服务社区' }, { k: 'pumpRoomName', t: '泵房' }, { k: 'volumeM3', t: '容积（m³）', num: true }, { k: 'cycleDays', t: '周期（天）', num: true }, { k: 'lastWashAt', t: '最近洗消', r: r => fmt(r.lastWashAt) }, { k: 'nextDueAt', t: '下次到期', r: r => fmt(r.nextDueAt) }, { k: 'status', t: '状态' },
  ] : tab === 'orders' ? [
    { k: 'orderNo', t: '洗消工单' }, { k: 'tankId', t: '水箱', r: r => tankName(r.tankId) }, { k: 'vendorName', t: '服务商' }, { k: 'hygieneLicenseNo', t: '涉水资质' }, { k: 'healthCertExpiry', t: '健康证有效期', r: r => fmt(r.healthCertExpiry) }, { k: 'creator', t: '创建人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '待复检' ? <Btn sm kind="pri" onClick={() => verify(r)}>验收公示</Btn> : '—' },
  ] : tab === 'checks' ? [
    { k: 'orderId', t: '工单', r: r => orderName(r.orderId) }, { k: 'tankId', t: '水箱', r: r => tankName(r.tankId) }, { k: 'residualChlorine', t: '余氯（mg/L）', num: true }, { k: 'turbidityNtu', t: '浑浊度（NTU）', num: true }, { k: 'colonyCountCfu', t: '菌落（CFU/mL）', num: true }, { k: 'analyst', t: '分析人' }, { k: 'passed', t: '结论', r: r => r.passed ? '合格' : '不合格' }, { k: 'sampledAt', t: '采样时间', r: r => fmt(r.sampledAt) },
  ] : [
    { k: 'orderId', t: '工单', r: r => orderName(r.orderId) }, { k: 'tankId', t: '水箱', r: r => tankName(r.tankId) }, { k: 'channel', t: '公示渠道' }, { k: 'publisher', t: '发布人' }, { k: 'publishedAt', t: '发布时间', r: r => fmt(r.publishedAt) }, { k: 'status', t: '状态' },
  ]

  return <div>
    <div className="biz-page-hd"><h2>二次供水泵房水箱洗消与复检公示</h2></div>
    <FilterBar><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /><Btn kind="soft" onClick={scan}>扫描半年超期</Btn>{tab === 'tanks' && <Btn kind="pri" onClick={() => openCreate('tank')}>新增水箱</Btn>}{tab === 'orders' && <Btn kind="pri" onClick={() => openCreate('order')}>新增洗消工单</Btn>}{tab === 'checks' && <Btn kind="pri" onClick={() => openCreate('check')}>新增复检</Btn>}</FilterBar>
    <div className="biz-tabs"><div className={'biz-tab' + (tab === 'tanks' ? ' biz-on' : '')} onClick={() => setTab('tanks')}>水箱台账</div><div className={'biz-tab' + (tab === 'orders' ? ' biz-on' : '')} onClick={() => setTab('orders')}>洗消工单</div><div className={'biz-tab' + (tab === 'checks' ? ' biz-on' : '')} onClick={() => setTab('checks')}>复检记录</div><div className={'biz-tab' + (tab === 'signs' ? ' biz-on' : '')} onClick={() => setTab('signs')}>公示记录</div></div>
    {current.error && <div className="biz-alert biz-err">加载失败：{current.error}</div>}
    <Table columns={columns} rows={rows} loading={current.loading} empty="暂无记录" />
    {form !== null && <Modal title={form.tankCode != null ? '新增水箱' : form.orderNo != null ? '新增洗消工单' : '新增复检记录'} onClose={() => setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <Field label="归属厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: String(v), tankId: '', orderId: '' }))} plants={plants} /></Field>
      {form.tankCode != null && <><Field label="水箱编号" req><Input value={form.tankCode} onChange={v => setForm(f => ({ ...f, tankCode: v }))} /></Field><Field label="服务社区" req><Input value={form.communityName} onChange={v => setForm(f => ({ ...f, communityName: v }))} /></Field><Field label="泵房名称" req><Input value={form.pumpRoomName} onChange={v => setForm(f => ({ ...f, pumpRoomName: v }))} /></Field><Field label="容积（m³）" req><Input type="number" value={form.volumeM3} onChange={v => setForm(f => ({ ...f, volumeM3: v }))} /></Field><Field label="洗消周期（天）"><Input type="number" value={form.cycleDays} onChange={v => setForm(f => ({ ...f, cycleDays: v }))} /></Field></>}
      {form.orderNo != null && <><Field label="水箱" req><Select value={form.tankId} onChange={v => setForm(f => ({ ...f, tankId: v }))} options={selectedTanks.map(x => ({ v: String(x.id), n: (x.tankCode || '水箱') + '（' + (x.communityName || '—') + '）' }))} /></Field>{[['orderNo','工单编号'],['vendorName','服务商'],['hygieneLicenseNo','涉水卫生许可证号'],['workerName','作业人员'],['healthCertNo','健康证号'],['healthCertExpiry','健康证有效期']].map(([k, n]) => <Field key={k} label={n} req><Input type={k === 'healthCertExpiry' ? 'date' : 'text'} value={form[k]} onChange={v => setForm(f => ({ ...f, [k]: v }))} /></Field>)}</>}
      {form.residualChlorine != null && <><Field label="工单" req><Select value={form.orderId} onChange={v => { const o = selectedOrders.find(x => String(x.id) === String(v)); setForm(f => ({ ...f, orderId: v, tankId: o ? String(o.tankId) : f.tankId })) }} options={selectedOrders.map(x => ({ v: String(x.id), n: x.orderNo || '—' }))} /></Field><Field label="水箱" req><Select value={form.tankId} onChange={v => setForm(f => ({ ...f, tankId: v }))} options={selectedTanks.map(x => ({ v: String(x.id), n: (x.tankCode || '水箱') + '（' + (x.communityName || '—') + '）' }))} /></Field>{[['residualChlorine','余氯（mg/L）'],['turbidityNtu','浑浊度（NTU）'],['colonyCountCfu','菌落总数（CFU/mL）']].map(([k, n]) => <Field key={k} label={n} req><Input type="number" value={form[k]} onChange={v => setForm(f => ({ ...f, [k]: v }))} /></Field>)}<Field label="实验室" req><Input value={form.labName} onChange={v => setForm(f => ({ ...f, labName: v }))} /></Field></>}
    </Modal>}
  </div>
}
