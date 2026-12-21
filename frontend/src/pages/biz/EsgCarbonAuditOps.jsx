import React, { useEffect, useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat, Tag, Btn, Modal, Field, Input, FilterBar, fmtN, toast } from './kit'

const tabs = [{ k: 'inventories', n: '年度盘查' }, { k: 'factors', n: '排放因子' }, { k: 'vouchers', n: '抵消凭证' }, { k: 'reports', n: '年报审签' }]
const num = v => (v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : fmtN(Number(v), 2))
const stamp = v => { if (!v) return '--'; const d = new Date(v); return !Number.isFinite(d.getTime()) ? '--' : d.toISOString().slice(0, 16).replace('T', ' ') }
const numCol = (k, t) => ({ k, t, num: true, r: row => num(row[k]) })
const stampCol = (k, t) => ({ k, t, r: row => stamp(row[k]) })
const year = String(new Date().getFullYear())

export default function EsgCarbonAuditOps() {
  const plants = usePlants() || []
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('inventories')
  const [open, setOpen] = useState(false)
  const [retireModal, setRetireModal] = useState(null)
  const [lockModal, setLockModal] = useState(null)
  const [run, busy] = useAct()
  const [form, setForm] = useState({ plantId: '', reportYear: year, batchNo: '', ch4Ton: '', n2oTon: '', scope2TCO2e: '', scope3TCO2e: '', compiler: '' })
  const path = { inventories: 'inventories', factors: 'factors', vouchers: 'vouchers', reports: 'report-locks' }[tab]
  const state = useLoad(() => biz.get('/t65-esg-carbon/' + path, { plantId }), [path, plantId])
  const rows = state.data?.list || []
  useEffect(() => { if (!form.plantId && (plantId || plants[0]?.id)) setForm(f => ({ ...f, plantId: plantId || String(plants[0].id) })) }, [plants, plantId, form.plantId])
  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))

  const openNew = () => {
    setForm(f => ({ ...f, plantId: plantId || (plants[0]?.id ? String(plants[0].id) : '') }))
    setOpen(true)
  }

  const create = async () => {
    if (!form.plantId) { toast.err('请选择厂站'); return }
    const body = { ...form, plantId: Number(form.plantId), reportYear: Number(form.reportYear) }
    for (const key of ['ch4Ton', 'n2oTon', 'scope2TCO2e', 'scope3TCO2e']) body[key] = form[key] === '' ? 0 : Number(form[key])
    const result = await run(() => biz.post('/t65-esg-carbon/inventories', body), '年度盘查已保存')
    if (result) { setOpen(false); setForm(f => ({ ...f, batchNo: '', ch4Ton: '', n2oTon: '', scope2TCO2e: '', scope3TCO2e: '' })); state.reload() }
  }

  const submitRetire = async () => {
    if (!retireModal?.retiredBy?.trim()) { toast.err('请填写核销人'); return }
    const ok = await run(() => biz.put('/t65-esg-carbon/vouchers/' + retireModal.row.id + '/retire', { retiredBy: retireModal.retiredBy.trim() }), '凭证已核销')
    if (ok) { setRetireModal(null); state.reload() }
  }

  const submitLock = async () => {
    if (!lockModal?.verifierOrg?.trim() || !lockModal?.certNo?.trim() || !lockModal?.approver?.trim()) {
      toast.err('请填写核查机构、证书号和审批人')
      return
    }
    const ok = await run(() => biz.put('/t65-esg-carbon/report-locks/' + lockModal.row.id + '/lock', {
      verifierOrg: lockModal.verifierOrg.trim(),
      certNo: lockModal.certNo.trim(),
      approver: lockModal.approver.trim(),
    }), '年报已审签锁定')
    if (ok) { setLockModal(null); state.reload() }
  }

  const columns = tab === 'inventories' ? [
    { k: 'reportYear', t: '年度' }, { k: 'batchNo', t: '批次' }, numCol('ch4Ton', 'CH₄(t)'), numCol('n2oTon', 'N₂O(t)'), numCol('scope1TCO2e', '范围一(tCO₂e)'), numCol('scope2TCO2e', '范围二(tCO₂e)'), numCol('scope3TCO2e', '范围三(tCO₂e)'), numCol('totalTCO2e', '合计(tCO₂e)'), stampCol('recordedAt', '录入时间'),
  ] : tab === 'factors' ? [
    { k: 'factorCode', t: '因子编码' }, { k: 'name', t: '名称' }, { k: 'scope', t: '范围' }, { k: 'unit', t: '单位' }, numCol('valueKgCO2e', '排放因子'), { k: 'sourceDoc', t: '来源文件' }, { k: 'status', t: '状态' },
  ] : tab === 'vouchers' ? [
    { k: 'reportYear', t: '年度' }, { k: 'voucherNo', t: '凭证编号' }, { k: 'voucherType', t: '类型' }, numCol('offsetTCO2e', '抵消量(tCO₂e)'), { k: 'registryOrg', t: '登记机构' }, { k: 'status', t: '状态' }, { k: 'retiredBy', t: '核销人', r: r => r.retiredBy || '--' }, stampCol('retiredAt', '核销时间'), { k: 'op', t: '操作', r: row => row.status === '可用' ? <Btn sm kind="pri" onClick={() => setRetireModal({ row, retiredBy: '' })}>核销</Btn> : <Tag c="green">已核销</Tag> },
  ] : [
    { k: 'reportYear', t: '年度' }, { k: 'reportNo', t: '年报编号' }, { k: 'compiler', t: '编制人' }, numCol('grossTCO2e', '排放总量'), numCol('offsetTCO2e', '抵消量'), numCol('netTCO2e', '净排放量'), { k: 'verifierOrg', t: '核查机构', r: r => r.verifierOrg || '--' }, { k: 'certNo', t: '证书号', r: r => r.certNo || '--' }, { k: 'status', t: '状态' }, stampCol('lockedAt', '锁定时间'), { k: 'op', t: '操作', r: row => row.status === '草稿' ? <Btn sm kind="pri" onClick={() => setLockModal({ row, verifierOrg: '', certNo: '', approver: '' })}>审签锁定</Btn> : <Tag c="green">已锁定</Tag> },
  ]

  return (
    <div className="biz-page">
      <div className="biz-page-hd"><div><h2 className="biz-page-t">水务集团温室气体盘查与年报审签</h2><div className="biz-page-s">ISO 14064 / GHG Protocol 范围一、二、三核算 · 绿证与 CCER 核销 · 年报审签锁定</div></div></div>
      <FilterBar right={<Btn onClick={state.reload}>刷新</Btn>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
      <Tabs items={tabs} value={tab} onChange={setTab} />
      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
          <Stat k="记录数" v={state.loading ? '--' : rows.length} />
          <Btn kind="pri" onClick={openNew} disabled={tab !== 'inventories'}>新增年度盘查</Btn>
        </div>
        {state.error && <div className="biz-alert biz-err">{state.error}</div>}
        <Table columns={columns} rows={rows} loading={state.loading} empty="暂无记录" />
      </Card>
      {open && (
        <Modal title="新增年度盘查" onClose={() => !busy && setOpen(false)} footer={<><Btn disabled={busy} onClick={() => setOpen(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={create}>保存盘查</Btn></>}>
          <Field label="厂站" req><PlantSelect plants={plants} all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field>
          <Field label="报告年度" req><Input value={form.reportYear} onChange={v => set('reportYear', v)} /></Field>
          <Field label="批次编号"><Input value={form.batchNo} onChange={v => set('batchNo', v)} /></Field>
          <Field label="CH₄（吨）"><Input value={form.ch4Ton} onChange={v => set('ch4Ton', v)} /></Field>
          <Field label="N₂O（吨）"><Input value={form.n2oTon} onChange={v => set('n2oTon', v)} /></Field>
          <Field label="范围二（tCO₂e）"><Input value={form.scope2TCO2e} onChange={v => set('scope2TCO2e', v)} /></Field>
          <Field label="范围三（tCO₂e）"><Input value={form.scope3TCO2e} onChange={v => set('scope3TCO2e', v)} /></Field>
          <Field label="编制人"><Input value={form.compiler} onChange={v => set('compiler', v)} /></Field>
        </Modal>
      )}
      {retireModal && (
        <Modal title={'核销抵消凭证：' + retireModal.row.voucherNo} onClose={() => !busy && setRetireModal(null)} footer={<><Btn disabled={busy} onClick={() => setRetireModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitRetire}>确认核销</Btn></>}>
          <div className="biz-alert">核销后不可撤销；若该厂站对应年度年报已锁定，将禁止核销。</div>
          <Field label="核销人" req><Input value={retireModal.retiredBy} onChange={v => setRetireModal(m => ({ ...m, retiredBy: v }))} /></Field>
        </Modal>
      )}
      {lockModal && (
        <Modal title={'年报审签锁定：' + lockModal.row.reportNo} onClose={() => !busy && setLockModal(null)} footer={<><Btn disabled={busy} onClick={() => setLockModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitLock}>确认锁定</Btn></>}>
          <div className="biz-alert">锁定后将自动汇总净排放量并永久冻结该年度盘查与凭证核销；审批人不得与编制人相同。</div>
          <Field label="核查机构" req><Input value={lockModal.verifierOrg} onChange={v => setLockModal(m => ({ ...m, verifierOrg: v }))} /></Field>
          <Field label="核查证书号" req><Input value={lockModal.certNo} onChange={v => setLockModal(m => ({ ...m, certNo: v }))} /></Field>
          <Field label="审批人" req><Input value={lockModal.approver} onChange={v => setLockModal(m => ({ ...m, approver: v }))} /></Field>
        </Modal>
      )}
    </div>
  )
}
