import React, { useMemo, useState } from 'react'
import { biz, useLoad, usePlants, useAct, Table, Tabs, Select, Input, PlantSelect, Modal, Btn, Field, Area, FilterBar, toast } from './kit'

const BASE = '/t68-smart-valve'
const TABS = [{ k: 'assets', n: '阀门与消火栓资产' }, { k: 'hammer-events', n: '水锤事件' }, { k: 'hydrant-checks', n: '消火栓巡检' }, { k: 'work-orders', n: '运维工单' }]
const blank = { plantId: '', assetId: '', eventNo: '', peakPressureMpa: '', durationSec: '', operator: '', checkNo: '', staticPressureMpa: '', hasLeak: false, suspectTheft: false, inspector: '', checkNote: '', verifier: '' }
const fmt = v => v ? new Date(v).toLocaleString('zh-CN') : '--'

export default function SmartValveHydrantOps() {
  const plants = usePlants()
  const [tab, setTab] = useState(TABS[0].k)
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState(blank)
  const [tick, setTick] = useState(0)
  const [run, busy] = useAct()
  const load = useLoad(() => biz.get(BASE + '/' + tab, { plantId }), [tab, plantId, tick])
  const assetPlant = (modal?.kind === 'hammer' || modal?.kind === 'hydrant') ? form.plantId : plantId
  const assetsLoad = useLoad(() => biz.get(BASE + '/assets', { plantId: assetPlant }), [assetPlant, tick])
  const rows = load.data?.list || []
  const assets = assetsLoad.data?.list || []
  const visibleAssets = useMemo(() => modal?.kind === 'hydrant' ? assets.filter(a => a.assetType === '市政消火栓') : assets, [assets, modal])
  const change = (k, v) => setForm(x => ({ ...x, [k]: v }))
  const selectedPlant = plantId || (plants[0]?.id ? String(plants[0].id) : '')
  const refresh = () => setTick(x => x + 1)

  const openCreate = kind => { setForm({ ...blank, plantId: selectedPlant }); setModal({ kind }) }
  const save = async () => {
    if (!form.plantId || !form.assetId) { toast.err('请选择厂站和资产'); return }
    const body = { ...form, plantId: Number(form.plantId), assetId: Number(form.assetId) }
    const path = modal?.kind === 'hammer' ? '/hammer-events' : '/hydrant-checks'
    if (modal?.kind === 'hammer') { body.peakPressureMpa = Number(body.peakPressureMpa); body.durationSec = Number(body.durationSec) }
    else body.staticPressureMpa = Number(body.staticPressureMpa)
    const ok = await run(() => biz.post(BASE + path, body), '登记成功')
    if (ok) { setModal(null); refresh() }
  }
  const close = async () => {
    if (!modal?.row || !modal.form) return
    const ok = await run(() => biz.put(BASE + '/work-orders/' + modal.row.id + '/close', modal.form), '工单已闭环')
    if (ok) { setModal(null); refresh() }
  }

  const columns = tab === 'assets'
    ? [{ k: 'assetCode', t: '资产编号', r: r => r.assetCode }, { k: 'assetName', t: '资产名称', r: r => r.assetName }, { k: 'assetType', t: '资产类型', r: r => r.assetType }, { k: 'location', t: '位置', r: r => r.location }, { k: 'designPressureMpa', t: '设计压力（MPa）', r: r => r.designPressureMpa, num: true }, { k: 'status', t: '状态', r: r => r.status }]
    : tab === 'hammer-events'
      ? [{ k: 'eventNo', t: '事件编号', r: r => r.eventNo }, { k: 'assetId', t: '资产ID', r: r => r.assetId }, { k: 'peakPressureMpa', t: '峰值压力（MPa）', r: r => r.peakPressureMpa, num: true }, { k: 'durationSec', t: '持续时间（秒）', r: r => r.durationSec, num: true }, { k: 'alertLevel', t: '告警级别', r: r => r.alertLevel }, { k: 'operator', t: '操作人', r: r => r.operator }, { k: 'observedAt', t: '发生时间', r: r => fmt(r.observedAt) }]
      : tab === 'hydrant-checks'
        ? [{ k: 'checkNo', t: '巡检编号', r: r => r.checkNo }, { k: 'assetId', t: '资产ID', r: r => r.assetId }, { k: 'staticPressureMpa', t: '静压（MPa）', r: r => r.staticPressureMpa, num: true }, { k: 'hasLeak', t: '漏水', r: r => r.hasLeak ? '是' : '否' }, { k: 'suspectTheft', t: '疑似盗水', r: r => r.suspectTheft ? '是' : '否' }, { k: 'passed', t: '结果', r: r => r.passed ? '通过' : '不通过' }, { k: 'failReason', t: '不通过原因', r: r => r.failReason }, { k: 'inspector', t: '巡检人', r: r => r.inspector }]
        : [{ k: 'orderNo', t: '工单编号', r: r => r.orderNo }, { k: 'orderType', t: '工单类型', r: r => r.orderType }, { k: 'assetId', t: '资产ID', r: r => r.assetId }, { k: 'operator', t: '操作人', r: r => r.operator }, { k: 'status', t: '状态', r: r => r.status }, { k: 'verifier', t: '验收人', r: r => r.verifier }, { k: 'op', t: '操作', r: r => r.status === '待处置' ? <Btn sm kind="pri" onClick={() => { setForm(blank); setModal({ kind: 'close', row: r, form: { checkNote: '', verifier: '' } }) }}>验收闭环</Btn> : '—' }]

  return <div className="biz-page">
    <h2 className="biz-page-t">供水管网智慧调流调压与消火栓运维</h2>
    <FilterBar right={tab === 'hammer-events' ? <Btn kind="pri" onClick={() => openCreate('hammer')}>登记水锤事件</Btn> : tab === 'hydrant-checks' ? <Btn kind="pri" onClick={() => openCreate('hydrant')}>登记消火栓巡检</Btn> : null}>
      <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
    </FilterBar>
    <Tabs items={TABS} value={tab} onChange={setTab} />
    {load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}
    {!load.error && <Table columns={columns} rows={rows} loading={load.loading} empty="暂无记录" />}

    {modal?.kind === 'hammer' && <Modal title="登记水锤事件" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <div className="biz-form"><Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm(x => ({ ...x, plantId: v, assetId: '' }))} /></Field>
        <Field label="资产" req><Select value={form.assetId} onChange={v => change('assetId', v)} options={assets.map(a => ({ v: String(a.id), n: a.assetCode + ' · ' + a.assetName }))} all="请选择资产" /></Field>
        <Field label="事件编号" req><Input value={form.eventNo} onChange={v => change('eventNo', v)} /></Field>
        <Field label="峰值压力（MPa）" req><Input type="number" value={form.peakPressureMpa} onChange={v => change('peakPressureMpa', v)} /></Field>
        <Field label="持续时间（秒）" req><Input type="number" value={form.durationSec} onChange={v => change('durationSec', v)} /></Field>
        <Field label="操作人" req><Input value={form.operator} onChange={v => change('operator', v)} /></Field>
      </div>
    </Modal>}
    {modal?.kind === 'hydrant' && <Modal title="登记消火栓巡检" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <div className="biz-form"><Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm(x => ({ ...x, plantId: v, assetId: '' }))} /></Field>
        <Field label="市政消火栓" req><Select value={form.assetId} onChange={v => change('assetId', v)} options={visibleAssets.map(a => ({ v: String(a.id), n: a.assetCode + ' · ' + a.assetName }))} all="请选择消火栓" /></Field>
        <Field label="巡检编号" req><Input value={form.checkNo} onChange={v => change('checkNo', v)} /></Field>
        <Field label="静压（MPa）" req><Input type="number" value={form.staticPressureMpa} onChange={v => change('staticPressureMpa', v)} /></Field>
        <Field label="漏水"><Select value={form.hasLeak ? '是' : '否'} onChange={v => change('hasLeak', v === '是')} options={['否', '是']} /></Field>
        <Field label="疑似盗水"><Select value={form.suspectTheft ? '是' : '否'} onChange={v => change('suspectTheft', v === '是')} options={['否', '是']} /></Field>
        <Field label="巡检人" req><Input value={form.inspector} onChange={v => change('inspector', v)} /></Field>
      </div>
    </Modal>}
    {modal?.kind === 'close' && modal.form && <Modal title={'工单验收闭环：' + modal.row.orderNo} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={close}>确认闭环</Btn></>}>
      <div className="biz-form"><Field label="验收备注" req><Area value={modal.form.checkNote} onChange={v => setModal(x => x ? { ...x, form: { ...x.form, checkNote: v } } : x)} /></Field>
        <Field label="验收人" req><Input value={modal.form.verifier} onChange={v => setModal(x => x ? { ...x, form: { ...x.form, verifier: v } } : x)} /></Field>
      </div>
    </Modal>}
  </div>
}
