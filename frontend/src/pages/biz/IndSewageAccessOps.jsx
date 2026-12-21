import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, FilterBar, PlantSelect, Tabs, Table, Tag, Btn, Modal, Field, Input, Select } from './kit'

const tabs = [{ k: 'enterprises', n: '纳管企业' }, { k: 'monitors', n: '排口监测' }, { k: 'bills', n: '加价单' }, { k: 'valve-orders', n: '阀控令' }]
const empty = { plantId: '', enterpriseId: '', entCode: '', entName: '', industryType: '', permitNo: '', codLimit: '', nh3nLimit: '', tpLimit: '', monitorNo: '', codVal: '', nh3nVal: '', tpVal: '', flowM3: '', reason: '' }
export default function IndSewageAccessOps() {
  const plants = usePlants(), [plantId, setPlantId] = useState(''), [tab, setTab] = useState('enterprises'), [modal, setModal] = useState(''), [form, setForm] = useState(null), [run, busy] = useAct()
  const ent = useLoad(() => biz.get('/t71-ind-sewage/enterprises', plantId ? { plantId } : {}), [plantId])
  const mon = useLoad(() => biz.get('/t71-ind-sewage/monitors', plantId ? { plantId } : {}), [plantId])
  const bills = useLoad(() => biz.get('/t71-ind-sewage/bills', plantId ? { plantId } : {}), [plantId])
  const orders = useLoad(() => biz.get('/t71-ind-sewage/valve-orders', plantId ? { plantId } : {}), [plantId])
  const data = { enterprises: ent, monitors: mon, bills, 'valve-orders': orders }, current = data[tab]
  const rows = current?.data?.list || [], ents = ent.data?.list || []
  const dash = v => (v == null || v === '' ? '—' : v)
  const refresh = () => [ent, mon, bills, orders].forEach(x => x.reload())
  const open = kind => { setForm({ ...empty, plantId: plantId || String(plants[0]?.id || '') }); setModal(kind) }
  const edit = (k, v) => setForm(f => f ? { ...f, [k]: v, ...(k === 'plantId' ? { enterpriseId: '' } : {}) } : f)
  const save = async () => {
    if (!form) return
    const route = modal === 'enterprise' ? 'enterprises' : modal === 'monitor' ? 'monitors' : 'valve-orders'
    const body = modal === 'enterprise'
      ? { plantId: Number(form.plantId), entCode: form.entCode, entName: form.entName, industryType: form.industryType, permitNo: form.permitNo, codLimit: Number(form.codLimit), nh3nLimit: Number(form.nh3nLimit), tpLimit: Number(form.tpLimit) }
      : modal === 'monitor'
        ? { plantId: Number(form.plantId), enterpriseId: Number(form.enterpriseId), monitorNo: form.monitorNo, codVal: Number(form.codVal), nh3nVal: Number(form.nh3nVal), tpVal: Number(form.tpVal), flowM3: Number(form.flowM3) }
        : { plantId: Number(form.plantId), enterpriseId: Number(form.enterpriseId), reason: form.reason }
    const ok = await run(() => biz.post('/t71-ind-sewage/' + route, body), '提交成功')
    if (ok) { setModal(''); setForm(null); refresh() }
  }
  const action = async (path, msg) => { const ok = await run(() => biz.put(path, {}), msg); if (ok) refresh() }
  const scoped = useMemo(() => ents.filter(e => !form?.plantId || String(e.plantId) === String(form.plantId)), [ents, form?.plantId])
  const cols = {
    enterprises: [{ k: 'entCode', t: '企业编号', r: r => dash(r.entCode) }, { k: 'entName', t: '企业名称', r: r => dash(r.entName) }, { k: 'industryType', t: '行业', r: r => dash(r.industryType) }, { k: 'codLimit', t: 'COD限值', num: true }, { k: 'nh3nLimit', t: '氨氮限值', num: true }, { k: 'tpLimit', t: '总磷限值', num: true }, { k: 'status', t: '纳管状态', r: r => <Tag c={r.status === '正常纳管' ? 'green' : r.status === '限排预警' ? 'orange' : 'red'}>{dash(r.status)}</Tag> }],
    monitors: [{ k: 'monitorNo', t: '监测编号', r: r => dash(r.monitorNo) }, { k: 'enterpriseId', t: '企业ID' }, { k: 'codVal', t: 'COD', num: true }, { k: 'nh3nVal', t: '氨氮', num: true }, { k: 'tpVal', t: '总磷', num: true }, { k: 'exceedRatio', t: '超标倍数', num: true }, { k: 'surchargeYuan', t: '加价（元）', num: true }, { k: 'redLineTriggered', t: '红线', r: r => <Tag c={r.redLineTriggered ? 'red' : 'green'}>{r.redLineTriggered ? '触发红线' : '正常'}</Tag> }],
    bills: [{ k: 'billNo', t: '账单编号', r: r => dash(r.billNo) }, { k: 'enterpriseId', t: '企业ID' }, { k: 'amountYuan', t: '金额（元）', num: true }, { k: 'status', t: '状态', r: r => dash(r.status) }, { k: 'settler', t: '核销人', r: r => dash(r.settler) }, { k: 'actions', t: '操作', r: r => r.status === '待核销' ? <Btn kind="pri" sm onClick={() => action('/t71-ind-sewage/bills/' + r.id + '/settle', '核销完成')}>核销</Btn> : '—' }],
    'valve-orders': [{ k: 'orderNo', t: '指令编号', r: r => dash(r.orderNo) }, { k: 'enterpriseId', t: '企业ID' }, { k: 'actionType', t: '动作', r: r => dash(r.actionType) }, { k: 'reason', t: '原因', r: r => dash(r.reason) }, { k: 'proposer', t: '申请人', r: r => dash(r.proposer) }, { k: 'status', t: '状态', r: r => dash(r.status) }, { k: 'actions', t: '操作', r: r => r.actionType === '复排令' && r.status === '待审批' ? <Btn kind="pri" sm onClick={() => action('/t71-ind-sewage/valve-orders/' + r.id + '/approve', '复排审批完成')}>审批复排</Btn> : '—' }]
  }
  const title = modal === 'enterprise' ? '新增纳管企业' : modal === 'monitor' ? '录入排口监测' : '申请复排令'
  return <div><div className="biz-page-hd"><h2>工业企业纳管超标加价、关阀与复排双签</h2></div><Tabs items={tabs} value={tab} onChange={setTab} /><FilterBar right={<><Btn onClick={refresh}>刷新</Btn>{tab !== 'bills' && <Btn kind="pri" onClick={() => open(tab === 'enterprises' ? 'enterprise' : tab === 'monitors' ? 'monitor' : 'reopen')}>新增记录</Btn>}</>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar><Table loading={current?.loading} rows={rows} columns={cols[tab]} empty="暂无记录" />
    {modal && form && <Modal title={title} onClose={() => !busy && setModal('')} footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}><Field label="厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => edit('plantId', v)} /></Field>
      {modal === 'enterprise' && [['entCode','企业编号','text'],['entName','企业名称','text'],['industryType','行业类型','text'],['permitNo','排污许可证','text'],['codLimit','COD限值','number'],['nh3nLimit','氨氮限值','number'],['tpLimit','总磷限值','number']].map(([k,n,t]) => <Field key={k} label={n} req><Input type={t} value={form[k]} onChange={v => edit(k,v)} /></Field>)}
      {modal !== 'enterprise' && <><Field label="纳管企业" req><Select value={form.enterpriseId} onChange={v => edit('enterpriseId',v)} options={scoped.map(e => ({v:String(e.id),n:e.entName}))} all="请选择企业" /></Field>{modal === 'monitor' ? [['monitorNo','监测编号','text'],['codVal','COD','number'],['nh3nVal','氨氮','number'],['tpVal','总磷','number'],['flowM3','排水量（m³）','number']].map(([k,n,t]) => <Field key={k} label={n} req><Input type={t} value={form[k]} onChange={v => edit(k,v)} /></Field>) : <Field label="复排原因" req><Input value={form.reason} onChange={v => edit('reason',v)} /></Field>}</>}
    </Modal>}</div>
}
