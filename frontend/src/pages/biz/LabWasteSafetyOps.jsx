import React, { useState } from 'react'
import { biz, useLoad, useAct, toast, Tabs, Table, Stat, Card, FilterBar, PlantSelect, Modal, Tag, Btn, Field, Input, Select, Area, usePlants } from './kit'

const tabs = { reagents: '危化试剂', txns: '双人双锁领用', drums: 'HW49暂存桶', manifests: '转移联单' }
const statusName = { 在库: '在库', 过期冻结: '过期冻结', 耗尽: '耗尽', 待复核: '待复核', 已核销: '已核销', 暂存中: '暂存中', 超期待转: '超期待转', 满容待转: '满容待转', 已转出: '已转出', 偏差拦截: '偏差拦截', 已结案: '已结案' }
const tone = s => ({ 在库: 'green', 已核销: 'green', 暂存中: 'green', 已转出: 'green', 已结案: 'green', 待复核: 'orange', 超期待转: 'red', 满容待转: 'red', 偏差拦截: 'red', 过期冻结: 'red', 耗尽: 'gray' }[s] || 'gray')
const endpoint = { reagents: 'reagents', txns: 'reagent-txns', drums: 'drums', manifests: 'manifests' }
const emptyForm = (pid = '') => ({
  plantId: String(pid || ''),
  reagentCode: '',
  name: '',
  category: '剧毒',
  stockGram: 0,
  unit: 'g',
  expiryDate: '',
  reagentId: '',
  txnNo: '',
  txnType: '领用',
  qtyGram: 1,
  purpose: '',
  drumCode: '',
  wasteCode: 'HW49',
  capacityKg: 100,
  currentKg: 0,
  drumId: '',
  addKg: '',
  manifestId: '',
  manifestNo: '',
  carrier: '',
  outWeightKg: 0,
  recvWeightKg: 0,
  reviewNote: '',
  delta: 1,
})

export default function LabWasteSafetyOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('reagents')
  const [open, setOpen] = useState('')
  const [form, setForm] = useState(() => emptyForm())
  const set = (k, v) => setForm(x => ({ ...x, [k]: v }))
  const [act, busy] = useAct()
  const load = useLoad(() => biz.get('/t75-lab-waste/' + endpoint[tab], { plantId }), [tab, plantId])
  const rows = load.data?.list || []
  const refresh = () => load.reload()
  const defaultPlantId = () => String(plantId || plants[0]?.id || '')
  const openCreate = () => {
    setForm(emptyForm(defaultPlantId()))
    setOpen('create')
  }
  const save = async () => {
    const p = Number(form.plantId || plantId)
    if (!p) { toast.err('请先选择归属厂站'); return }
    let result
    if (tab === 'reagents') result = await act(() => biz.post('/t75-lab-waste/reagents', { plantId: p, reagentCode: form.reagentCode, name: form.name, category: form.category, stockGram: Number(form.stockGram), unit: form.unit, expiryDate: form.expiryDate ? new Date(form.expiryDate + 'T00:00:00Z').toISOString() : null }), '试剂台账已保存')
    if (tab === 'txns') result = await act(() => biz.post('/t75-lab-waste/reagent-txns', { plantId: p, reagentId: Number(form.reagentId), txnNo: form.txnNo, txnType: form.txnType, qtyGram: Number(form.qtyGram), purpose: form.purpose }), '领用单已提交复核')
    if (tab === 'drums') result = await act(() => biz.post('/t75-lab-waste/drums', { plantId: p, drumCode: form.drumCode, wasteCode: form.wasteCode, capacityKg: Number(form.capacityKg), currentKg: Number(form.currentKg) }), '暂存桶已建档')
    if (tab === 'manifests') result = await act(() => biz.post('/t75-lab-waste/manifests', { plantId: p, drumId: Number(form.drumId), manifestNo: form.manifestNo, carrier: form.carrier, outWeightKg: Number(form.outWeightKg), recvWeightKg: Number(form.recvWeightKg) }), '转移联单已提交')
    if (result) { setOpen(''); refresh() }
  }
  const simple = (label, key, type = 'text') => <Field label={label} req><Input type={type} value={form[key]} onChange={v => set(key, v)} /></Field>
  const columns = tab === 'reagents'
    ? [{ k: 'code', t: '试剂编号', r: r => r.reagentCode }, { k: 'name', t: '名称', r: r => r.name }, { k: 'category', t: '类别', r: r => r.category }, { k: 'stock', t: '库存(g)', num: true, r: r => r.stockGram }, { k: 'expiry', t: '有效期', r: r => String(r.expiryDate || '').slice(0, 10) }, { k: 'status', t: '状态', r: r => <Tag c={tone(r.status)}>{statusName[r.status] || '其他状态'}</Tag> }, { k: 'adjust', t: '补库/盘点(g)', r: r => <Btn sm onClick={() => { setForm({ ...emptyForm(r.plantId || defaultPlantId()), reagentId: String(r.id), delta: 1 }); setOpen('adjust') }}>调整</Btn> }]
    : tab === 'txns'
      ? [{ k: 'no', t: '单号', r: r => r.txnNo }, { k: 'type', t: '类型', r: r => r.txnType }, { k: 'qty', t: '数量(g)', num: true, r: r => r.qtyGram }, { k: 'applicant', t: '申请人', r: r => r.applicant }, { k: 'status', t: '状态', r: r => <Tag c={tone(r.status)}>{statusName[r.status] || '其他状态'}</Tag> }, { k: 'op', t: '操作', r: r => r.status === '待复核' ? <Btn sm onClick={() => act(() => biz.put('/t75-lab-waste/reagent-txns/' + r.id + '/confirm', {}), '领用单已核销').then(ok => { if (ok) refresh() })}>复核核销</Btn> : null }]
      : tab === 'drums'
        ? [{ k: 'code', t: '桶号', r: r => r.drumCode }, { k: 'waste', t: '废物代码', r: r => r.wasteCode }, { k: 'amount', t: '重量/容量(kg)', r: r => String(r.currentKg) + ' / ' + String(r.capacityKg) }, { k: 'first', t: '首次投放', r: r => String(r.firstFillAt || '').slice(0, 10) }, { k: 'status', t: '状态', r: r => <Tag c={tone(r.status)}>{statusName[r.status] || '其他状态'}</Tag> }, { k: 'op', t: '投倒', r: r => r.status === '暂存中' ? <Btn sm onClick={() => { setForm({ ...emptyForm(r.plantId || defaultPlantId()), drumId: String(r.id), drumCode: r.drumCode || '', addKg: '' }); setOpen('dump') }}>记录投倒</Btn> : null }]
        : [{ k: 'no', t: '联单号', r: r => r.manifestNo }, { k: 'carrier', t: '承运单位', r: r => r.carrier }, { k: 'weights', t: '出厂/接收(kg)', r: r => String(r.outWeightKg) + ' / ' + String(r.recvWeightKg) }, { k: 'deviation', t: '偏差', r: r => String(r.deviationPct) + '%' }, { k: 'status', t: '状态', r: r => <Tag c={tone(r.status)}>{statusName[r.status] || '其他状态'}</Tag> }, { k: 'op', t: '结案', r: r => ['待复核', '偏差拦截'].includes(r.status) ? <Btn sm onClick={() => { setForm({ ...emptyForm(r.plantId || defaultPlantId()), manifestId: String(r.id), reviewNote: '' }); setOpen('close') }}>复核结案</Btn> : null }]
  const modalTitle = open === 'adjust' ? '补库或盘点' : open === 'dump' ? ('记录危废投倒' + (form.drumCode ? ' · ' + form.drumCode : '')) : open === 'close' ? '联单复核结案' : '新增' + tabs[tab]
  const handleSubmit = async () => {
    if (open === 'adjust') {
      const ok = await act(() => biz.put('/t75-lab-waste/reagents/' + form.reagentId + '/stock', { delta: Number(form.delta) }), '库存已调整')
      if (ok) { setOpen(''); refresh() }
    } else if (open === 'dump') {
      const weight = Number(form.addKg)
      if (!Number.isFinite(weight) || weight <= 0) { toast.err('请输入大于 0 的投倒重量'); return }
      const ok = await act(() => biz.post('/t75-lab-waste/drums/' + form.drumId + '/dump', { addKg: weight }), '投倒记录已保存')
      if (ok) { setOpen(''); refresh() }
    } else if (open === 'close') {
      const ok = await act(() => biz.put('/t75-lab-waste/manifests/' + form.manifestId + '/close', { reviewNote: form.reviewNote }), '联单已结案')
      if (ok) { setOpen(''); refresh() }
    } else {
      await save()
    }
  }
  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2 className="biz-page-t">化验室危化试剂与HW49危废闭环</h2><p className="biz-muted">双人双锁、90天暂存期限、转移重量偏差复核</p></div><Btn kind="pri" onClick={openCreate}>新增{tabs[tab]}</Btn></div>
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn sm kind="soft" onClick={refresh}>刷新</Btn></FilterBar>
    <div className="biz-stats"><Stat k="当前台账" v={rows.length} /><Stat k="危废暂存期限" v="90" unit="天" /><Stat k="联单偏差门槛" v="5" unit="%" /><Stat k="双签规则" v="异人复核" /></div>
    <Card title="安全运营台账">{load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}<Tabs items={Object.keys(tabs).map(k => ({ k, n: tabs[k] }))} value={tab} onChange={setTab} /><Table columns={columns} rows={rows} loading={load.loading} empty="暂无记录" /></Card>
    {open && <Modal title={modalTitle} onClose={() => !busy && setOpen('')} footer={<><Btn kind="soft" onClick={() => setOpen('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={handleSubmit}>提交</Btn></>}>
      {open === 'create' && <Field label="厂站" req><PlantSelect plants={plants} all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field>}
      {open === 'adjust' ? simple('库存调整量(g)', 'delta', 'number')
        : open === 'dump' ? <Field label="本次投倒重量(kg)" req><Input type="number" step="0.01" min="0.01" placeholder="请输入投倒重量(kg)" value={form.addKg} onChange={v => set('addKg', v)} /></Field>
          : open === 'close' ? <Field label="核查说明"><Area value={form.reviewNote} onChange={v => set('reviewNote', v)} rows={4} /></Field>
            : tab === 'reagents' ? <>{simple('试剂编号', 'reagentCode')}{simple('名称', 'name')}<Field label="类别"><Select value={form.category} onChange={v => set('category', v)} options={['剧毒', '易制爆', '强腐蚀'].map(v => ({ v, n: v }))} /></Field>{simple('库存(g)', 'stockGram', 'number')}{simple('单位', 'unit')}{simple('有效期', 'expiryDate', 'date')}</>
              : tab === 'txns' ? <>{simple('试剂ID', 'reagentId', 'number')}{simple('单号', 'txnNo')}<Field label="类型"><Select value={form.txnType} onChange={v => set('txnType', v)} options={['领用', '归还'].map(v => ({ v, n: v }))} /></Field>{simple('数量(g)', 'qtyGram', 'number')}{simple('用途', 'purpose')}</>
                : tab === 'drums' ? <>{simple('桶号', 'drumCode')}{simple('废物代码', 'wasteCode')}{simple('容量(kg)', 'capacityKg', 'number')}{simple('当前重量(kg)', 'currentKg', 'number')}</>
                  : <>{simple('联单号', 'manifestNo')}{simple('暂存桶ID', 'drumId', 'number')}{simple('承运单位', 'carrier')}{simple('出厂重量(kg)', 'outWeightKg', 'number')}{simple('接收重量(kg)', 'recvWeightKg', 'number')}</>}
    </Modal>}
  </div>
}
