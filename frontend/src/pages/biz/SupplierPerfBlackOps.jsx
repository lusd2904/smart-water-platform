import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Btn, Modal, Field, Input, Select } from './kit'

const statusName = { '正常准入': '正常准入', '观察降级': '观察降级', '黑名单冻结': '黑名单冻结', '冻结中': '冻结中', '已解除': '已解除', '待核销': '待核销', '已核销': '已核销' }
const showStatus = v => statusName[v] || '其他状态'
const emptyForm = (pid = '') => ({
  plantId: String(pid || ''),
  vendorCode: '',
  vendorName: '',
  category: '药剂',
  creditCode: '',
  vendorId: '',
  evalNo: '',
  quarter: '',
  qualityScore: '',
  deliveryScore: '',
  serviceScore: '',
  caseNo: '',
  reason: '',
  bannedUntil: '',
  claimNo: '',
  issueDesc: '',
  claimAmountYuan: '',
  claimId: '',
  voucherNo: '',
})

export default function SupplierPerfBlackOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('vendors')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(() => emptyForm())
  const vendors = useLoad(() => biz.get('/t75-supplier-perf/vendors', { plantId }), [plantId])
  const blacklists = useLoad(() => biz.get('/t75-supplier-perf/blacklists', { plantId }), [plantId])
  const claims = useLoad(() => biz.get('/t75-supplier-perf/claims', { plantId }), [plantId])
  const evals = useLoad(() => biz.get('/t75-supplier-perf/evals', { plantId }), [plantId])
  const reload = () => { vendors.reload(); blacklists.reload(); claims.reload(); evals.reload() }
  const [run, busy] = useAct()
  const submit = async (fn, msg = '操作已完成') => {
    if (await run(fn, msg)) {
      setModal('')
      reload()
    }
  }
  const open = kind => { setForm(emptyForm(plantId || plants[0]?.id || '')); setModal(kind) }
  const data = { vendors: vendors.data?.list || [], blacklists: blacklists.data?.list || [], claims: claims.data?.list || [], evals: evals.data?.list || [] }
  const loadMap = { vendors, evals, blacklists, claims }
  const loadErr = [vendors, evals, blacklists, claims].find(x => x.error)
  const selectedVendors = data.vendors.filter(v => !form.plantId || Number(v.plantId) === Number(form.plantId))
  const handleModalSubmit = () => {
    if (modal === 'vendor') {
      return submit(() => biz.post('/t75-supplier-perf/vendors', {
        plantId: Number(form.plantId),
        vendorCode: form.vendorCode,
        vendorName: form.vendorName,
        category: form.category,
        creditCode: form.creditCode,
      }), '供应商已新增')
    }
    if (modal === 'eval') {
      return submit(() => biz.post('/t75-supplier-perf/evals', {
        plantId: Number(form.plantId),
        vendorId: Number(form.vendorId),
        evalNo: form.evalNo,
        quarter: form.quarter,
        qualityScore: Number(form.qualityScore),
        deliveryScore: Number(form.deliveryScore),
        serviceScore: Number(form.serviceScore),
      }), '季度评分已提交')
    }
    if (modal === 'blacklist') {
      const body = {
        plantId: Number(form.plantId),
        vendorId: Number(form.vendorId),
        caseNo: form.caseNo,
        reason: form.reason,
      }
      if (form.bannedUntil) body.bannedUntil = form.bannedUntil
      return submit(() => biz.post('/t75-supplier-perf/blacklists', body), '黑名单已登记')
    }
    if (modal === 'claim') {
      return submit(() => biz.post('/t75-supplier-perf/claims', {
        plantId: Number(form.plantId),
        vendorId: Number(form.vendorId),
        claimNo: form.claimNo,
        issueDesc: form.issueDesc,
        claimAmountYuan: Number(form.claimAmountYuan),
      }), '索赔单已提交')
    }
    return submit(() => biz.put('/t75-supplier-perf/claims/' + form.claimId + '/settle', { voucherNo: form.voucherNo }), '索赔单已核销')
  }
  const cols = tab === 'vendors' ? [
    { k: 'vendorCode', t: '供应商编号' }, { k: 'vendorName', t: '供应商名称' }, { k: 'category', t: '类别' }, { k: 'grade', t: '等级' }, { k: 'status', t: '准入状态', r: row => showStatus(row.status) },
  ] : tab === 'blacklists' ? [
    { k: 'caseNo', t: '案件编号' }, { k: 'vendorId', t: '供应商编号' }, { k: 'reason', t: '不良行为' }, { k: 'bannedUntil', t: '禁入截止' }, { k: 'status', t: '状态', r: row => showStatus(row.status) },
    { k: 'action', t: '操作', r: row => row.status === '冻结中' && <Btn sm onClick={() => submit(() => biz.put('/t75-supplier-perf/blacklists/' + row.id + '/release', {}), '黑名单已解除')}>期满解除</Btn> },
  ] : tab === 'claims' ? [
    { k: 'claimNo', t: '索赔单号' }, { k: 'vendorId', t: '供应商编号' }, { k: 'claimAmountYuan', t: '索赔金额', num: true }, { k: 'voucherNo', t: '赔付凭证' }, { k: 'status', t: '状态', r: row => showStatus(row.status) },
    { k: 'action', t: '操作', r: row => row.status === '待核销' && <Btn sm onClick={() => { setForm({ ...emptyForm(row.plantId || plantId || ''), claimId: row.id, voucherNo: '' }); setModal('settle') }}>核销</Btn> },
  ] : [{ k: 'evalNo', t: '评定单号' }, { k: 'quarter', t: '季度' }, { k: 'vendorId', t: '供应商编号' }, { k: 'totalScore', t: '加权总分', num: true }, { k: 'gradeResult', t: '评定等级' }]
  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2>供应商履约与黑名单</h2><p>供应商准入档案、季度评分、黑名单解除与索赔核销</p></div><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></div>
    {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}
    <Tabs items={[{ k: 'vendors', n: '准入档案' }, { k: 'evals', n: '季度评分' }, { k: 'blacklists', n: '黑名单处置' }, { k: 'claims', n: '质量索赔' }]} value={tab} onChange={setTab} />
    <div className="biz-toolbar">{tab === 'vendors' && <Btn kind="pri" onClick={() => open('vendor')}>新增供应商</Btn>}{tab === 'evals' && <Btn kind="pri" onClick={() => open('eval')}>新建季度评分</Btn>}{tab === 'blacklists' && <Btn kind="pri" onClick={() => open('blacklist')}>登记黑名单</Btn>}{tab === 'claims' && <Btn kind="pri" onClick={() => open('claim')}>新建索赔单</Btn>}</div>
    <Table columns={cols} rows={data[tab]} loading={loadMap[tab]?.loading} empty="暂无记录" />
    {modal && <Modal
      title={modal === 'vendor' ? '新增供应商' : modal === 'eval' ? '新建季度评分' : modal === 'blacklist' ? '登记黑名单' : modal === 'claim' ? '新建索赔单' : '赔付核销'}
      onClose={() => !busy && setModal('')}
      footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={handleModalSubmit}>提交</Btn></>}
    >
      {modal !== 'settle' && <Field label="厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: v, vendorId: '' })} /></Field>}
      {modal === 'vendor' && <><Field label="供应商编号" req><Input value={form.vendorCode} onChange={v => setForm({ ...form, vendorCode: v })} /></Field><Field label="供应商名称" req><Input value={form.vendorName} onChange={v => setForm({ ...form, vendorName: v })} /></Field><Field label="类别" req><Select value={form.category} onChange={v => setForm({ ...form, category: v })} options={['药剂', '设备', '管材', '工程服务']} /></Field><Field label="统一社会信用代码"><Input value={form.creditCode} onChange={v => setForm({ ...form, creditCode: v })} /></Field></>}
      {modal !== 'vendor' && modal !== 'settle' && <Field label="供应商" req><Select all="请选择..." value={form.vendorId} onChange={v => setForm({ ...form, vendorId: v })} options={selectedVendors.map(v => ({ v: String(v.id), n: v.vendorName }))} /></Field>}
      {modal === 'eval' && <><Field label="评定单号" req><Input value={form.evalNo} onChange={v => setForm({ ...form, evalNo: v })} /></Field><Field label="季度" req><Input placeholder="例如 2026-Q4" value={form.quarter} onChange={v => setForm({ ...form, quarter: v })} /></Field>{[['qualityScore', '质量得分'], ['deliveryScore', '交付得分'], ['serviceScore', '服务得分']].map(([k, n]) => <Field key={k} label={n} req><Input type="number" value={form[k] ?? ''} onChange={v => setForm({ ...form, [k]: v })} /></Field>)}</>}
      {modal === 'blacklist' && <><Field label="案件编号" req><Input value={form.caseNo} onChange={v => setForm({ ...form, caseNo: v })} /></Field><Field label="不良行为" req><Input value={form.reason} onChange={v => setForm({ ...form, reason: v })} /></Field><Field label="禁入截止日期" req><Input type="date" value={(form.bannedUntil || '').slice(0, 10)} onChange={v => setForm({ ...form, bannedUntil: v ? v + 'T23:59:59+08:00' : '' })} /></Field></>}
      {modal === 'claim' && <><Field label="索赔单号" req><Input value={form.claimNo} onChange={v => setForm({ ...form, claimNo: v })} /></Field><Field label="质量异议说明"><Input value={form.issueDesc} onChange={v => setForm({ ...form, issueDesc: v })} /></Field><Field label="索赔金额（元）" req><Input type="number" min="0" step="0.01" value={form.claimAmountYuan} onChange={v => setForm({ ...form, claimAmountYuan: v })} /></Field></>}
      {modal === 'settle' && <Field label="赔付凭证号" req><Input value={form.voucherNo} onChange={v => setForm({ ...form, voucherNo: v })} /></Field>}
    </Modal>}
  </div>
}
