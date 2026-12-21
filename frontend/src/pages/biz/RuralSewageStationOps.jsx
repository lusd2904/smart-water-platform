import React, { useMemo, useState } from 'react'
import { biz, useLoad, usePlants, FilterBar, PlantSelect, Card, Table, Btn, Modal, Field, Input, Select, useAct } from './kit'

const base = '/t72-rural-sewage'
const empty = { plantId: '', siteId: '', siteCode: '', townName: '', villageName: '', processType: 'A2O微动力', designM3Day: '', vendorName: '', monthlyFeeYuan: '', logNo: '', powerOnline: true, effluentCod: '', effluentNh3n: '', periodMonth: new Date().toISOString().slice(0, 7), orderNo: '', repairDesc: '' }
const fmt = v => v == null || v === '' ? '—' : v
export default function RuralSewageStationOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('sites')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(empty)
  const [run, busy] = useAct()
  const paths = { sites: '/sites', inspects: '/inspects', deductions: '/deductions', resumes: '/resumes' }
  const loaded = useLoad(() => biz.get(base + paths[tab], plantId ? { plantId } : {}), [tab, plantId])
  const sites = useLoad(() => biz.get(base + '/sites', plantId ? { plantId } : {}), [plantId])
  const rows = loaded.data?.list || []
  const siteOptions = (sites.data?.list || []).filter(s => !form.plantId || String(s.plantId) === String(form.plantId)).map(s => ({ v: String(s.id), n: s.siteCode + ' · ' + s.villageName }))
  const open = kind => { setForm({ ...empty, plantId: plantId || (plants[0] ? String(plants[0].id) : '') }); setModal(kind) }
  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const submit = async () => {
    const body = { ...form, plantId: Number(form.plantId), siteId: Number(form.siteId), designM3Day: Number(form.designM3Day || 0), monthlyFeeYuan: Number(form.monthlyFeeYuan || 0), effluentCod: Number(form.effluentCod || 0), effluentNh3n: Number(form.effluentNh3n || 0) }
    const ok = await run(() => biz.post(base + paths[modal], body), '保存成功')
    if (ok) { setModal(''); loaded.reload(); sites.reload() }
  }
  const action = async (row, type) => { const ok = await run(() => biz.put(base + '/' + type + '/' + row.id + '/' + (type === 'deductions' ? 'settle' : 'approve'), {}), type === 'deductions' ? '扣款已结算' : '站点已复运'); if (ok) loaded.reload() }
  const columns = useMemo(() => {
    if (tab === 'sites') return [{ k: 'siteCode', t: '站点编号' }, { k: 'townName', t: '乡镇' }, { k: 'villageName', t: '行政村' }, { k: 'processType', t: '处理工艺' }, { k: 'designM3Day', t: '设计规模（m³/d）', num: true }, { k: 'vendorName', t: '托管单位' }, { k: 'monthlyFeeYuan', t: '月费（元）', num: true }, { k: 'status', t: '运行状态' }]
    if (tab === 'inspects') return [{ k: 'logNo', t: '巡检单号' }, { k: 'siteId', t: '站点 ID' }, { k: 'powerOnline', t: '电源在线', r: r => r.powerOnline ? '在线' : '离线' }, { k: 'effluentCod', t: 'COD', num: true }, { k: 'effluentNh3n', t: '氨氮', num: true }, { k: 'passed', t: '核验结果', r: r => r.passed ? '达标' : '不达标' }, { k: 'inspector', t: '巡检人' }, { k: 'inspectedAt', t: '巡检时间', r: r => fmt(r.inspectedAt) }]
    if (tab === 'deductions') return [{ k: 'siteId', t: '站点 ID' }, { k: 'periodMonth', t: '结算月份' }, { k: 'failCount', t: '不合格次数', num: true }, { k: 'baseFeeYuan', t: '基础月费（元）', num: true }, { k: 'deductYuan', t: '扣款（元）', num: true }, { k: 'payableYuan', t: '应付（元）', num: true }, { k: 'calculator', t: '核算人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', fixed: 'right', r: r => r.status === '待复核' ? <Btn kind="pri" sm onClick={() => action(r, 'deductions')}>复核结算</Btn> : '—' }]
    return [{ k: 'orderNo', t: '复运单号' }, { k: 'siteId', t: '站点 ID' }, { k: 'repairDesc', t: '整改说明' }, { k: 'applicant', t: '申请人' }, { k: 'status', t: '状态' }, { k: 'approvedAt', t: '审批时间', r: r => fmt(r.approvedAt) }, { k: 'op', t: '操作', fixed: 'right', r: r => r.status === '待复核' ? <Btn kind="pri" sm onClick={() => action(r, 'resumes')}>批准复运</Btn> : '—' }]
  }, [tab])
  const title = { sites: '设施档案', inspects: '巡检与出水核验', deductions: '托管绩效扣款', resumes: '复运审批' }[tab]
  return <div>
    <div className="biz-page-hd"><h2>农村农污设施巡检与托管扣款结算</h2></div>
    <FilterBar right={<><Btn onClick={() => loaded.reload()}>刷新</Btn><Btn kind="pri" onClick={() => open(tab)}>＋ 新建</Btn></>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      <Select value={tab} onChange={setTab} options={[{ v: 'sites', n: '设施档案' }, { v: 'inspects', n: '巡检核验' }, { v: 'deductions', n: '扣款结算' }, { v: 'resumes', n: '复运审批' }]} />
    </FilterBar>
    <Card title={title}><Table columns={columns} rows={rows} loading={loaded.loading} empty="暂无记录" /></Card>
    {modal && <Modal title={{ sites: '登记农污站', inspects: '新增巡检核验', deductions: '核算托管扣款', resumes: '申请站点复运' }[modal]} onClose={() => setModal('')} footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交</Btn></>}>
      <div className="biz-form-grid">
        <Field label="厂站" req><PlantSelect plants={plants} value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v, siteId: '' }))} /></Field>
        {modal !== 'sites' && <Field label="农污站点" req><Select value={form.siteId} onChange={v => set('siteId', v)} options={siteOptions} all="请选择站点" /></Field>}
        {modal === 'sites' && <><Field label="站点编号" req><Input value={form.siteCode} onChange={v => set('siteCode', v)} /></Field><Field label="乡镇"><Input value={form.townName} onChange={v => set('townName', v)} /></Field><Field label="行政村"><Input value={form.villageName} onChange={v => set('villageName', v)} /></Field><Field label="处理工艺"><Select value={form.processType} onChange={v => set('processType', v)} options={['A2O微动力', '人工湿地', '净化槽']} /></Field><Field label="设计规模（m³/d）"><Input type="number" value={form.designM3Day} onChange={v => set('designM3Day', v)} /></Field><Field label="托管单位"><Input value={form.vendorName} onChange={v => set('vendorName', v)} /></Field><Field label="月费（元）"><Input type="number" value={form.monthlyFeeYuan} onChange={v => set('monthlyFeeYuan', v)} /></Field></>}
        {modal === 'inspects' && <><Field label="巡检单号"><Input value={form.logNo} onChange={v => set('logNo', v)} /></Field><Field label="电源在线"><Select value={form.powerOnline ? 'true' : 'false'} onChange={v => set('powerOnline', v === 'true')} options={[{ v: 'true', n: '在线' }, { v: 'false', n: '离线' }]} /></Field><Field label="出水 COD（mg/L）"><Input type="number" value={form.effluentCod} onChange={v => set('effluentCod', v)} /></Field><Field label="出水氨氮（mg/L）"><Input type="number" value={form.effluentNh3n} onChange={v => set('effluentNh3n', v)} /></Field></>}
        {modal === 'deductions' && <Field label="结算月份" req><Input type="month" value={form.periodMonth} onChange={v => set('periodMonth', v)} /></Field>}
        {modal === 'resumes' && <><Field label="复运单号"><Input value={form.orderNo} onChange={v => set('orderNo', v)} /></Field><Field label="整改说明"><Input value={form.repairDesc} onChange={v => set('repairDesc', v)} /></Field></>}
      </div>
    </Modal>}
  </div>
}
