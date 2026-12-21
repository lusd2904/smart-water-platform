import React, { useMemo, useState } from 'react'
import { biz, Btn, Card, Empty, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, Tag, useAct, useLoad, usePlants } from './kit'

const base = '/t72-meter-verify'
const fmt = v => v ? new Date(v).toLocaleDateString('zh-CN') : '—'
const statusTone = s => s === '正常计费' || s === '已结案' || s === '已审定' ? 'green' : s === '超期预警' ? 'red' : s === '拆检中' || s === '待核定' ? 'orange' : 'blue'
const emptyForm = { plantId: '', meterId: '', orderId: '', certId: '', meterCode: '', customerName: '', caliberDN: '', installAt: '', nextVerifyDue: '', orderNo: '', verifyAgency: '', oldReadingM3: '', certNo: '', errorPct: '', tester: '', billNo: '', disputeM3: '', unitPrice: '' }
export default function TradeMeterVerifyOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('meters')
  const [modal, setModal] = useState(false)
  const [form, setForm] = useState(emptyForm)
  const [run, busy] = useAct()
  const params = plantId ? { plantId: Number(plantId) } : {}
  const meters = useLoad(() => biz.get(base + '/meters', params), [plantId])
  const orders = useLoad(() => biz.get(base + '/orders', params), [plantId])
  const certs = useLoad(() => biz.get(base + '/certs', params), [plantId])
  const adjusts = useLoad(() => biz.get(base + '/adjusts', params), [plantId])
  const refreshAll = () => [meters, orders, certs, adjusts].forEach(x => x.reload())
  const list = st => st.data?.list || []
  const meterRows = list(meters), orderRows = list(orders), certRows = list(certs), adjustRows = list(adjusts)
  const set = (k, v) => setForm(x => ({ ...x, [k]: v }))
  const begin = () => { setForm({ ...emptyForm, plantId: plantId ? String(plantId) : '' }); setModal(true) }
  const submit = async () => {
    const p = Number(form.plantId)
    const numeric = v => Number(v || 0)
    let path, body
    if (tab === 'meters') { path = base + '/meters'; body = { plantId: p, meterCode: form.meterCode.trim(), customerName: form.customerName.trim(), caliberDN: numeric(form.caliberDN), installAt: form.installAt ? new Date(form.installAt).toISOString() : undefined, nextVerifyDue: form.nextVerifyDue ? new Date(form.nextVerifyDue).toISOString() : undefined } }
    if (tab === 'orders') { path = base + '/orders'; body = { plantId: p, meterId: numeric(form.meterId), orderNo: form.orderNo.trim(), verifyAgency: form.verifyAgency.trim(), oldReadingM3: numeric(form.oldReadingM3) } }
    if (tab === 'certs') { path = base + '/certs'; body = { plantId: p, orderId: numeric(form.orderId), certNo: form.certNo.trim(), errorPct: numeric(form.errorPct), tester: form.tester.trim() } }
    if (tab === 'adjusts') { path = base + '/adjusts'; body = { plantId: p, certId: numeric(form.certId), billNo: form.billNo.trim(), disputeM3: numeric(form.disputeM3), unitPrice: numeric(form.unitPrice) } }
    const ok = await run(() => biz.post(path, body), '已保存')
    if (ok) { setModal(false); refreshAll() }
  }
  const approve = async row => { const ok = await run(() => biz.put(base + '/adjusts/' + Number(row.id) + '/approve', {}), '已审定'); if (ok) refreshAll() }
  const scan = async () => { const ok = await run(() => biz.post(base + '/meters/scan-overdue', {}), '超期扫描完成'); if (ok) refreshAll() }
  const selectableMeters = useMemo(() => meterRows.filter(x => !plantId || Number(x.plantId) === Number(plantId)), [meterRows, plantId])
  const input = (label, key, type = 'text', req = false) => <Field label={label} req={req}><Input type={type} value={form[key]} onChange={v => set(key, v)} /></Field>
  const childSelect = (label, key, rows, name, extra) => <Field label={label} req><Select value={form[key]} onChange={v => set(key, v)} all="请选择" options={rows.filter(x => !form.plantId || Number(x.plantId) === Number(form.plantId)).map(x => ({ v: String(x.id), n: x[name] + (extra ? '（' + extra(x) + '）' : '') }))} /></Field>
  const columns = {
    meters: [{ k: 'meterCode', t: '水表编号' }, { k: 'customerName', t: '客户' }, { k: 'caliberDN', t: '口径 DN', num: true }, { k: 'nextVerifyDue', t: '下次检定', r: x => fmt(x.nextVerifyDue) }, { k: 'status', t: '状态', r: x => <Tag c={statusTone(x.status)}>{x.status || '—'}</Tag> }],
    orders: [{ k: 'orderNo', t: '工单号' }, { k: 'meterId', t: '水表 ID', num: true }, { k: 'verifyAgency', t: '检定机构' }, { k: 'oldReadingM3', t: '拆表读数（m³）', num: true }, { k: 'status', t: '状态', r: x => <Tag c={statusTone(x.status)}>{x.status || '—'}</Tag> }],
    certs: [{ k: 'certNo', t: '证书号' }, { k: 'orderId', t: '工单 ID', num: true }, { k: 'errorPct', t: '示值误差（%）', num: true }, { k: 'passed', t: '检定结论', r: x => <Tag c={x.passed ? 'green' : 'red'}>{x.passed ? '合格' : '超差'}</Tag> }, { k: 'verifiedAt', t: '检定日期', r: x => fmt(x.verifiedAt) }],
    adjusts: [{ k: 'billNo', t: '退补单号' }, { k: 'direction', t: '方向' }, { k: 'disputeM3', t: '争议水量（m³）', num: true }, { k: 'adjustYuan', t: '金额（元）', num: true }, { k: 'status', t: '状态', r: x => <Tag c={statusTone(x.status)}>{x.status || '—'}</Tag> }, { k: 'op', t: '操作', r: x => x.status === '待审定' ? <Btn kind="pri" sm disabled={busy} onClick={() => approve(x)}>审定</Btn> : '—' }],
  }
  const rows = tab === 'meters' ? meterRows : tab === 'orders' ? orderRows : tab === 'certs' ? certRows : adjustRows
  return <div>
    <div className="biz-page-hd"><h2>大口径贸易水表强制检定与退补水费</h2></div>
    <FilterBar right={<><Btn onClick={scan}>扫描超期</Btn><Btn kind="pri" onClick={begin}>+ 新建</Btn></>}>
      <PlantSelect plants={plants} value={plantId} onChange={v => setPlantId(v)} />
      <Select value={tab} onChange={setTab} options={[{ v: 'meters', n: '水表台账' }, { v: 'orders', n: '检定工单' }, { v: 'certs', n: '检定证书' }, { v: 'adjusts', n: '退补账单' }]} />
    </FilterBar>
    <Card title={{ meters: '大口径贸易水表', orders: '强制检定工单', certs: '检定证书与示值误差', adjusts: '误差退补水费' }[tab]} flush>
      <Table columns={columns[tab]} rows={rows} empty={<Empty text="暂无记录" />} />
    </Card>
    {modal && <Modal title={{ meters: '登记贸易水表', orders: '创建检定工单', certs: '录入检定证书', adjusts: '创建误差退补单' }[tab]} onClose={() => setModal(false)} footer={<><Btn onClick={() => setModal(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
      <div className="biz-form-grid">
        <Field label="厂站" req><PlantSelect plants={plants} value={form.plantId} onChange={v => setForm(x => ({ ...emptyForm, plantId: v }))} /></Field>
        {tab === 'meters' && <>{input('水表编号', 'meterCode', 'text', true)}{input('客户名称', 'customerName', 'text', true)}{input('公称口径 DN', 'caliberDN', 'number', true)}{input('安装日期', 'installAt', 'date')}{input('下次检定日期', 'nextVerifyDue', 'date')}</>}
        {tab === 'orders' && <>{childSelect('贸易水表', 'meterId', selectableMeters, 'meterCode', x => x.customerName)}{input('工单编号', 'orderNo', 'text', true)}{input('检定机构', 'verifyAgency', 'text', true)}{input('拆表读数（m³）', 'oldReadingM3', 'number', true)}</>}
        {tab === 'certs' && <>{childSelect('检定工单', 'orderId', orderRows, 'orderNo')}{input('证书编号', 'certNo', 'text', true)}{input('示值误差（%）', 'errorPct', 'number', true)}{input('检定人员', 'tester')}</>}
        {tab === 'adjusts' && <>{childSelect('检定证书', 'certId', certRows.filter(x => !x.passed), 'certNo')}{input('退补单编号', 'billNo', 'text', true)}{input('争议水量（m³）', 'disputeM3', 'number', true)}{input('水价（元/m³）', 'unitPrice', 'number', true)}</>}
      </div>
    </Modal>}
  </div>
}
