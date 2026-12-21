import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Select, PlantSelect, FilterBar, Tag, toast } from './kit'

const ROOT = '/t63-fleet'
const TABS = [{ k: 'vehicles', n: '车辆台账' }, { k: 'dispatches', n: '出车调度' }, { k: 'fuel-logs', n: '油耗对账' }, { k: 'maint-records', n: '维保锁车' }]
const TYPES = ['工程抢修车', '移动泵车', '吸污车', '送水车']
const kindName = { vehicles: '车辆台账', dispatches: '出车派单', 'fuel-logs': '加油对账', 'maint-records': '维保记录' }
const tone = { 待命: 'green', 出车中: 'blue', 故障锁车: 'red', 停用: 'gray', 已归队: 'gray', 待结算: 'orange', 异常待核查: 'red', 已结算: 'green', 保养: 'blue', 小修: 'orange', 重大故障: 'red' }
const tag = value => <Tag c={tone[value] || 'gray'}>{value || '未设置'}</Tag>
const col = (k, t, r) => ({ k, t, ...(r ? { r } : {}) })
const dateText = value => value ? new Date(value).toLocaleDateString('zh-CN') : '未设置'

export default function FleetPumpTruckOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('vehicles')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState({})
  const [run, busy] = useAct()
  const vehiclesState = useLoad(() => biz.get(ROOT + '/vehicles', { plantId }), [plantId, tick])
  const dispatchState = useLoad(() => biz.get(ROOT + '/dispatches', { plantId }), [plantId, tick])
  const fuelState = useLoad(() => biz.get(ROOT + '/fuel-logs', { plantId }), [plantId, tick])
  const maintState = useLoad(() => biz.get(ROOT + '/maint-records', { plantId }), [plantId, tick])
  const states = { vehicles: vehiclesState, dispatches: dispatchState, 'fuel-logs': fuelState, 'maint-records': maintState }
  const rows = key => states[key].data?.list ?? []
  const fleet = rows('vehicles')
  const vehicleName = id => fleet.find(v => Number(v.id) === Number(id))?.plateNo || '车辆资料不可见'
  const open = (kind, row) => {
    const base = kind === 'vehicles' ? { vehicleType: TYPES[0], stdFuelPer100Km: '', odometerKm: '', inspectionDue: '', insuranceDue: '' }
      : kind === 'dispatches' ? { vehicleId: '', dispatchNo: '', driver: '', taskTitle: '', startKm: '' }
        : kind === 'fuel-logs' ? { vehicleId: '', logNo: '', mileageDeltaKm: '', actualLiters: '', unitPrice: '', recorder: '' }
          : { vehicleId: '', recordNo: '', maintType: '保养', description: '', cost: '' }
    setForm({ plantId: plantId || '', ...base, ...row })
    setModal({ kind, row })
  }
  const save = () => run(async () => {
    const kind = modal.kind
    const payload = { ...form }
    if (!modal.row && !payload.plantId) { toast.err('请选择归属厂站'); return }
    const numeric = kind === 'vehicles' ? ['plantId', 'stdFuelPer100Km', 'odometerKm'] : kind === 'dispatches' ? ['plantId', 'vehicleId', 'startKm'] : kind === 'fuel-logs' ? ['plantId', 'vehicleId', 'mileageDeltaKm', 'actualLiters', 'unitPrice'] : ['plantId', 'vehicleId', 'cost']
    for (const key of numeric) {
      if (payload[key] === '' || payload[key] == null) delete payload[key]
      else payload[key] = Number(payload[key])
    }
    if (kind === 'vehicles') {
      for (const key of ['inspectionDue', 'insuranceDue']) if (payload[key]) payload[key] = new Date(String(payload[key]).slice(0, 10) + 'T23:59:59').toISOString()
    }
    await biz.post(ROOT + '/' + kind, payload)
    toast.ok('办理完成，服务端校验已通过')
    setModal(null)
    setTick(value => value + 1)
  })
  const act = (path, payload, message) => run(async () => {
    await biz.put(ROOT + path, payload)
    toast.ok(message)
    setModal(null)
    setTick(value => value + 1)
  })
  const selectVehicle = <Field label="所属车辆" req><Select value={form.vehicleId || ''} options={fleet.map(v => ({ v: String(v.id), n: v.plateNo + ' · ' + v.vehicleType }))} onChange={v => setForm(f => ({ ...f, vehicleId: v }))} /></Field>
  const fields = () => {
    if (modal.kind === 'vehicles') return <>
      <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>
      <Field label="车牌号码" req><Input value={form.plateNo || ''} onChange={v => setForm(f => ({ ...f, plateNo: v }))} /></Field>
      <Field label="车辆类型" req><Select value={form.vehicleType} options={TYPES.map(v => ({ v, n: v }))} onChange={v => setForm(f => ({ ...f, vehicleType: v }))} /></Field>
      <Field label="百公里标准油耗（升）" req><Input type="number" min="0" step="0.1" value={form.stdFuelPer100Km} onChange={v => setForm(f => ({ ...f, stdFuelPer100Km: v }))} /></Field>
      <Field label="当前里程（公里）" req><Input type="number" min="0" step="0.1" value={form.odometerKm} onChange={v => setForm(f => ({ ...f, odometerKm: v }))} /></Field>
      <Field label="年检到期日" req><Input type="date" value={String(form.inspectionDue || '').slice(0, 10)} onChange={v => setForm(f => ({ ...f, inspectionDue: v }))} /></Field>
      <Field label="保险到期日" req><Input type="date" value={String(form.insuranceDue || '').slice(0, 10)} onChange={v => setForm(f => ({ ...f, insuranceDue: v }))} /></Field>
    </>
    if (modal.kind === 'dispatches') return <>
      <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>{selectVehicle}
      <Field label="派单编号" req><Input value={form.dispatchNo || ''} onChange={v => setForm(f => ({ ...f, dispatchNo: v }))} /></Field>
      <Field label="驾驶员" req><Input value={form.driver || ''} onChange={v => setForm(f => ({ ...f, driver: v }))} /></Field>
      <Field label="抢修任务" req><Input value={form.taskTitle || ''} onChange={v => setForm(f => ({ ...f, taskTitle: v }))} /></Field>
      <Field label="出车里程（公里）" req><Input type="number" min="0" value={form.startKm} onChange={v => setForm(f => ({ ...f, startKm: v }))} /></Field>
    </>
    if (modal.kind === 'fuel-logs') return <>
      <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>{selectVehicle}
      <Field label="加油单编号" req><Input value={form.logNo || ''} onChange={v => setForm(f => ({ ...f, logNo: v }))} /></Field>
      <Field label="核算里程（公里）" req><Input type="number" min="0" value={form.mileageDeltaKm} onChange={v => setForm(f => ({ ...f, mileageDeltaKm: v }))} /></Field>
      <Field label="实际加油量（升）" req><Input type="number" min="0" value={form.actualLiters} onChange={v => setForm(f => ({ ...f, actualLiters: v }))} /></Field>
      <Field label="燃油单价" req><Input type="number" min="0" value={form.unitPrice} onChange={v => setForm(f => ({ ...f, unitPrice: v }))} /></Field>
      <Field label="记录人" req><Input value={form.recorder || ''} onChange={v => setForm(f => ({ ...f, recorder: v }))} /></Field>
      <p className="biz-muted">理论油耗、偏差、金额和状态均由服务端核算。</p>
    </>
    return <>
      <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>{selectVehicle}
      <Field label="维保单编号" req><Input value={form.recordNo || ''} onChange={v => setForm(f => ({ ...f, recordNo: v }))} /></Field>
      <Field label="维保类型" req><Select value={form.maintType} options={['保养', '小修', '重大故障'].map(v => ({ v, n: v }))} onChange={v => setForm(f => ({ ...f, maintType: v }))} /></Field>
      <Field label="维保说明" req><Input value={form.description || ''} onChange={v => setForm(f => ({ ...f, description: v }))} /></Field>
      <Field label="费用" req><Input type="number" min="0" value={form.cost} onChange={v => setForm(f => ({ ...f, cost: v }))} /></Field>
    </>
  }
  const columns = {
    vehicles: [col('plateNo', '车牌'), col('vehicleType', '车辆类型'), col('stdFuelPer100Km', '标准油耗（升/百公里）'), col('odometerKm', '当前里程（公里）'), col('inspectionDue', '年检到期', r => dateText(r.inspectionDue)), col('insuranceDue', '保险到期', r => dateText(r.insuranceDue)), col('status', '状态', r => tag(r.status))],
    dispatches: [col('dispatchNo', '派单编号'), col('vehicleId', '车辆', r => vehicleName(r.vehicleId)), col('driver', '驾驶员'), col('taskTitle', '任务'), col('startKm', '出车里程'), col('endKm', '归队里程'), col('status', '状态', r => tag(r.status)), col('op', '办理', r => r.status === '出车中' ? <Btn sm onClick={() => { setForm({ endKm: '' }); setModal({ kind: 'return', row: r }) }}>归队登记</Btn> : '已完成')],
    'fuel-logs': [col('logNo', '加油单编号'), col('vehicleId', '车辆', r => vehicleName(r.vehicleId)), col('mileageDeltaKm', '核算里程'), col('actualLiters', '实际油量'), col('theoryLiters', '理论油量'), col('deviationPct', '偏差（％）'), col('amount', '金额'), col('status', '状态', r => tag(r.status)), col('op', '办理', r => r.status !== '已结算' ? <Btn sm onClick={() => { setForm({ reviewer: '', auditNote: '' }); setModal({ kind: 'settle', row: r }) }}>核查结算</Btn> : '已完成')],
    'maint-records': [col('recordNo', '维保单编号'), col('vehicleId', '车辆', r => vehicleName(r.vehicleId)), col('maintType', '维保类型', r => tag(r.maintType)), col('description', '维保说明'), col('cost', '费用'), col('closed', '闭环状态', r => r.closed ? '已闭环' : '处理中'), col('inspector', '验收人'), col('op', '办理', r => !r.closed ? <Btn sm onClick={() => { setForm({ inspector: '' }); setModal({ kind: 'close', row: r }) }}>闭环验收</Btn> : '已完成')],
  }
  const vehicleCount = fleet.length
  const dispatching = rows('dispatches').filter(r => r.status === '出车中').length
  const locked = fleet.filter(v => v.faultLocked || v.status === '故障锁车' || (v.inspectionDue && new Date(v.inspectionDue) < new Date()) || (v.insuranceDue && new Date(v.insuranceDue) < new Date())).length
  const abnormal = rows('fuel-logs').filter(r => r.status === '异常待核查').length
  const current = states[tab]
  return <div>
    <h2 className="biz-page-t">特种车队调度与油耗维保</h2>
    <p className="biz-muted">年检、保险及重大故障硬锁车；归队里程回写台账；异常油耗须异人复核。</p>
    <div className="biz-stats"><Stat k="在册车辆" v={vehicleCount} /><Stat k="出车中" v={dispatching} /><Stat k="故障或逾期锁车" v={locked} /><Stat k="异常待核查油单" v={abnormal} /></div>
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(v => v + 1)}>刷新</Btn></FilterBar>
    <Tabs value={tab} onChange={setTab} items={TABS} />
    <Card title={kindName[tab]} ext={<Btn kind="pri" onClick={() => open(tab, null)}>新增记录</Btn>}>
      {current.error && <div className="biz-alert" role="alert">{current.error}<Btn sm onClick={current.reload}>重试</Btn></div>}
      <Table loading={current.loading} rows={rows(tab)} columns={[col('plantId', '厂站', r => plants.find(p => Number(p.id) === Number(r.plantId))?.name || '未命名厂站'), ...columns[tab]]} empty="暂无记录，请选择厂站并新增" />
    </Card>
    {modal && <Modal title={modal.kind === 'return' ? '归队登记' : modal.kind === 'settle' ? '油单核查结算' : modal.kind === 'close' ? '维保闭环验收' : '新增' + kindName[modal.kind]} onClose={() => !busy && setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={() => {
      if (modal.kind === 'return') act('/dispatches/' + modal.row.id + '/return', { endKm: Number(form.endKm) }, '车辆归队完成')
      else if (modal.kind === 'settle') act('/fuel-logs/' + modal.row.id + '/settle', form, '油单结算完成')
      else if (modal.kind === 'close') act('/maint-records/' + modal.row.id + '/close', form, '维保闭环完成')
      else save()
    }}>提交办理</Btn></>}>
      {modal.kind === 'return' ? <Field label="归队里程（公里）" req><Input type="number" min="0" value={form.endKm} onChange={v => setForm(f => ({ ...f, endKm: v }))} /></Field>
        : modal.kind === 'settle' ? <><Field label="复核人"><Input value={form.reviewer} onChange={v => setForm(f => ({ ...f, reviewer: v }))} /></Field><Field label="核查说明"><Input value={form.auditNote} onChange={v => setForm(f => ({ ...f, auditNote: v }))} /></Field>{modal.row.status === '异常待核查' && <p className="biz-muted">异常油单必须由非记录人填写复核人和核查说明。</p>}</>
          : modal.kind === 'close' ? <Field label="验收人" req><Input value={form.inspector} onChange={v => setForm(f => ({ ...f, inspector: v }))} /></Field>
            : fields()}
    </Modal>}
  </div>
}
