import React, { useEffect, useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat, Tag, Btn, Modal, Field, Input, FilterBar, fmtN } from './kit'

const tabs = [{ k: 'inventories', n: '年度盘查' }, { k: 'factors', n: '排放因子' }, { k: 'vouchers', n: '抵消凭证' }, { k: 'reports', n: '年报审签' }]
const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : fmtN(Number(v), 2)
const stamp = v => { if (!v) return '--'; const d = new Date(v); return !Number.isFinite(d.getTime()) ? '--' : d.toISOString() }
const year = String(new Date().getFullYear())

export default function EsgCarbonAuditOps() {
  const plants = usePlants() || []
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('inventories')
  const [open, setOpen] = useState(false)
  const [run, busy] = useAct()
  const [form, setForm] = useState({ plantId: '', reportYear: year, batchNo: '', ch4Ton: '', n2oTon: '', scope2TCO2e: '', scope3TCO2e: '', compiler: '' })
  const path = { inventories: 'inventories', factors: 'factors', vouchers: 'vouchers', reports: 'report-locks' }[tab]
  const state = useLoad(() => biz.get('/t65-esg-carbon/' + path, { plantId }), [path, plantId])
  const rows = state.data?.list || []
  useEffect(() => { if (!form.plantId && (plantId || plants[0]?.id)) setForm(f => ({ ...f, plantId: plantId || String(plants[0].id) })) }, [plants, plantId, form.plantId])
  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const create = async () => {
    const body = { ...form, plantId: Number(form.plantId), reportYear: Number(form.reportYear) }
    for (const key of ['ch4Ton', 'n2oTon', 'scope2TCO2e', 'scope3TCO2e']) body[key] = form[key] === '' ? 0 : Number(form[key])
    const result = await run(() => biz.post('/t65-esg-carbon/inventories', body))
    if (result) { setOpen(false); setForm(f => ({ ...f, batchNo: '', ch4Ton: '', n2oTon: '', scope2TCO2e: '', scope3TCO2e: '' })); state.reload() }
  }
  const retire = async row => { const actor = window.prompt('核销人'); if (actor?.trim() && await run(() => biz.put('/t65-esg-carbon/vouchers/' + row.id + '/retire', { retiredBy: actor.trim() }))) state.reload() }
  const lock = async row => {
    const verifierOrg = window.prompt('核查机构'); if (!verifierOrg?.trim()) return
    const certNo = window.prompt('核查证书号'); if (!certNo?.trim()) return
    const approver = window.prompt('审批人'); if (approver?.trim() && await run(() => biz.put('/t65-esg-carbon/report-locks/' + row.id + '/lock', { verifierOrg: verifierOrg.trim(), certNo: certNo.trim(), approver: approver.trim() }))) state.reload()
  }
  const columns = tab === 'inventories' ? [
    { k: 'reportYear', t: '年度' }, { k: 'batchNo', t: '批次' }, { k: 'ch4Ton', t: 'CH₄(t)', r: num }, { k: 'n2oTon', t: 'N₂O(t)', r: num }, { k: 'scope1TCO2e', t: '范围一(tCO₂e)', r: num }, { k: 'scope2TCO2e', t: '范围二(tCO₂e)', r: num }, { k: 'scope3TCO2e', t: '范围三(tCO₂e)', r: num }, { k: 'totalTCO2e', t: '合计(tCO₂e)', r: num }, { k: 'recordedAt', t: '录入时间', r: stamp },
  ] : tab === 'factors' ? [
    { k: 'factorCode', t: '因子编码' }, { k: 'name', t: '名称' }, { k: 'scope', t: '范围' }, { k: 'unit', t: '单位' }, { k: 'valueKgCO2e', t: '排放因子', r: num }, { k: 'sourceDoc', t: '来源文件' }, { k: 'status', t: '状态' },
  ] : tab === 'vouchers' ? [
    { k: 'reportYear', t: '年度' }, { k: 'voucherNo', t: '凭证编号' }, { k: 'voucherType', t: '类型' }, { k: 'offsetTCO2e', t: '抵消量(tCO₂e)', r: num }, { k: 'registryOrg', t: '登记机构' }, { k: 'status', t: '状态' }, { k: 'retiredBy', t: '核销人' }, { k: 'retiredAt', t: '核销时间', r: stamp }, { k: 'actions', t: '操作', r: row => row.status === '可用' ? <Btn sm onClick={() => retire(row)}>核销</Btn> : <Tag c="green">已核销</Tag> },
  ] : [
    { k: 'reportYear', t: '年度' }, { k: 'reportNo', t: '年报编号' }, { k: 'compiler', t: '编制人' }, { k: 'grossTCO2e', t: '排放总量', r: num }, { k: 'offsetTCO2e', t: '抵消量', r: num }, { k: 'netTCO2e', t: '净排放量', r: num }, { k: 'verifierOrg', t: '核查机构' }, { k: 'certNo', t: '证书号' }, { k: 'status', t: '状态' }, { k: 'lockedAt', t: '锁定时间', r: stamp }, { k: 'actions', t: '操作', r: row => row.status === '草稿' ? <Btn sm onClick={() => lock(row)}>审签锁定</Btn> : <Tag c="green">已锁定</Tag> },
  ]
  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2 className="biz-page-t">水务集团温室气体盘查与年报审签</h2><div className="biz-page-s">ISO 14064 / GHG Protocol 范围一、二、三核算 · 绿证与 CCER 核销 · 年报审签锁定</div></div></div>
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
    <Tabs items={tabs} value={tab} onChange={setTab} />
    <Card><div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}><Stat k="记录数" v={rows.length} /><Btn onClick={() => setOpen(true)} disabled={tab !== 'inventories'}>新增年度盘查</Btn></div><Table columns={columns} rows={rows} loading={state.loading} empty="暂无记录" /></Card>
    {open && <Modal title="新增年度盘查" onClose={() => setOpen(false)} footer={<><Btn onClick={() => setOpen(false)}>取消</Btn><Btn kind="primary" loading={busy} onClick={create}>保存盘查</Btn></>}>
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="报告年度" req><Input value={form.reportYear} onChange={v => set('reportYear', v)} /></Field>
      <Field label="批次编号"><Input value={form.batchNo} onChange={v => set('batchNo', v)} /></Field>
      <Field label="CH₄（吨）"><Input value={form.ch4Ton} onChange={v => set('ch4Ton', v)} /></Field>
      <Field label="N₂O（吨）"><Input value={form.n2oTon} onChange={v => set('n2oTon', v)} /></Field>
      <Field label="范围二（tCO₂e）"><Input value={form.scope2TCO2e} onChange={v => set('scope2TCO2e', v)} /></Field>
      <Field label="范围三（tCO₂e）"><Input value={form.scope3TCO2e} onChange={v => set('scope3TCO2e', v)} /></Field>
      <Field label="编制人"><Input value={form.compiler} onChange={v => set('compiler', v)} /></Field>
    </Modal>}
  </div>
}
