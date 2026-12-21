import React, { useMemo, useState } from 'react'
import { biz, usePlants, useLoad, useAct, Tabs, FilterBar, PlantSelect, Table, Btn, Modal, Field, Input, Select, Area, toast } from './kit'

const BASE = '/t68-biosolids'
const empty = '暂无记录'
const initialAsh = { plantId: '', kilnId: '', batchNo: '', ashType: '底渣', massTon: '', leachPassed: true, disposalWay: '建材利用', operator: '' }
export default function BiosolidsThermalOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('kilns')
  const [plantId, setPlantId] = useState('')
  const [tick, setTick] = useState(0)
  const [run, busy] = useAct()
  const [form, setForm] = useState(null)
  const [flueForm, setFlueForm] = useState(null)
  const [unlock, setUnlock] = useState(null)
  const [verifying, setVerifying] = useState(null)
  const query = plantId ? { plantId } : {}
  const kilns = useLoad(() => biz.get(BASE + '/kilns', query).then(r => r.list || []), [plantId, tick])
  const logs = useLoad(() => biz.get(BASE + '/flue-logs', query).then(r => r.list || []), [plantId, tick])
  const ashes = useLoad(() => biz.get(BASE + '/ash-batches', query).then(r => r.list || []), [plantId, tick])
  const audits = useLoad(() => biz.get(BASE + '/unlock-audits', query).then(r => r.list || []), [plantId, tick])
  const kilnOptions = useMemo(() => kilns.data || [], [kilns.data])
  const refresh = () => setTick(n => n + 1)
  const submitAsh = async () => {
    if (!form) return
    const result = await run(() => biz.post(BASE + '/ash-batches', { ...form, plantId: Number(form.plantId), kilnId: Number(form.kilnId), massTon: Number(form.massTon) }), '灰渣批次已登记')
    if (result) { setForm(null); refresh() }
  }
  const submitFlue = async () => {
    if (!flueForm) return
    const result = await run(() => biz.post(BASE + '/flue-logs', { ...flueForm, plantId: Number(flueForm.plantId), kilnId: Number(flueForm.kilnId), pmMgNm3: Number(flueForm.pmMgNm3), so2MgNm3: Number(flueForm.so2MgNm3), noxMgNm3: Number(flueForm.noxMgNm3), hclMgNm3: Number(flueForm.hclMgNm3), furnaceTempC: Number(flueForm.furnaceTempC) }), '烟气门禁记录已提交')
    if (result) { setFlueForm(null); refresh() }
  }
  const submitUnlock = async () => {
    if (!unlock) return
    const result = await run(() => biz.put(BASE + '/kilns/' + unlock.id + '/unlock', unlock.values), '焚烧窑已解锁')
    if (result) { setUnlock(null); refresh() }
  }
  const submitVerify = async () => {
    if (!verifying) return
    const result = await run(() => biz.put(BASE + '/ash-batches/' + verifying.id + '/verify', { verifier: verifying.verifier }), '灰渣已核销')
    if (result) { setVerifying(null); refresh() }
  }
  const kilnCols = [{ k: 'kilnCode', t: '窑炉编号' }, { k: 'kilnName', t: '窑炉名称' }, { k: 'dryCapTpd', t: '干化能力（吨/日）', num: true }, { k: 'status', t: '运行状态', r: r => <span>{r.status}</span> }, { k: 'lockReason', t: '锁定原因' }, { k: 'op', t: '操作', r: r => r.status === '超标停窑锁定' ? <Btn kind="pri" sm onClick={() => setUnlock({ id: r.id, values: { auditNo: '', rectifyNote: '', approver: '' } })}>复产解锁</Btn> : null }]
  const flueCols = [{ k: 'logNo', t: '化验编号' }, { k: 'kilnId', t: '窑炉' }, { k: 'pmMgNm3', t: '颗粒物', num: true }, { k: 'so2MgNm3', t: 'SO₂', num: true }, { k: 'noxMgNm3', t: 'NOₓ', num: true }, { k: 'hclMgNm3', t: 'HCl', num: true }, { k: 'furnaceTempC', t: '炉温℃', num: true }, { k: 'passed', t: '门禁结果', r: r => r.passed ? '合格' : '超标锁窑' }, { k: 'tester', t: '化验员' }, { k: 'monitoredAt', t: '检测时间', r: r => r.monitoredAt ? new Date(r.monitoredAt).toLocaleString() : '' }]
  const ashCols = [{ k: 'batchNo', t: '批次编号' }, { k: 'kilnId', t: '窑炉' }, { k: 'ashType', t: '灰渣类型' }, { k: 'massTon', t: '质量（吨）', num: true }, { k: 'leachPassed', t: '浸出检测', r: r => r.leachPassed ? '达标' : '未达标' }, { k: 'disposalWay', t: '处置方式' }, { k: 'operator', t: '经办人' }, { k: 'verifier', t: '核销人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '待核销' ? <Btn kind="pri" sm onClick={() => setVerifying({ id: r.id, verifier: '' })}>核销确认</Btn> : null }]
  const auditCols = [{ k: 'auditNo', t: '核查编号' }, { k: 'kilnId', t: '窑炉' }, { k: 'rectifyNote', t: '整改说明' }, { k: 'approver', t: '审批人' }, { k: 'approvedAt', t: '审批时间', r: r => r.approvedAt ? new Date(r.approvedAt).toLocaleString() : '' }]
  const current = tab === 'kilns' ? kilns : tab === 'flue-logs' ? logs : tab === 'ash-batches' ? ashes : audits
  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2 className="biz-page-t">污泥热干化焚烧与灰渣处置</h2><div className="biz-page-s">GB 18485 烟气门禁停窑锁定、双复测异人复产解锁与飞灰浸出核销</div></div></div>
    <Tabs items={[{ k: 'kilns', n: '焚烧窑' }, { k: 'flue-logs', n: '烟气门禁' }, { k: 'ash-batches', n: '灰渣外运核销' }, { k: 'unlock-audits', n: '复产解锁记录' }]} value={tab} onChange={setTab} />
    <FilterBar right={<>{tab === 'flue-logs' && <Btn kind="pri" onClick={() => { const p = plantId || (plants[0] ? String(plants[0].id) : ''); setFlueForm({ plantId: p, kilnId: '', logNo: '', pmMgNm3: '', so2MgNm3: '', noxMgNm3: '', hclMgNm3: '', furnaceTempC: '850', tester: '' }) }}>新增烟气检测</Btn>}{tab === 'ash-batches' && <Btn kind="pri" onClick={() => { const p = plantId || (plants[0] ? String(plants[0].id) : ''); setForm({ ...initialAsh, plantId: p }) }}>新增灰渣批次</Btn>}<Btn onClick={refresh}>刷新</Btn></>}>
      <PlantSelect value={plantId} onChange={setPlantId} plants={plants} all="全部厂站" />
    </FilterBar>
    {current.error && <div className="biz-alert biz-err">{current.error}</div>}
    <Table columns={tab === 'kilns' ? kilnCols : tab === 'flue-logs' ? flueCols : tab === 'ash-batches' ? ashCols : auditCols} rows={current.data || []} loading={current.loading} empty={empty} />
    {flueForm !== null && <Modal title="提交烟气门禁检测" onClose={() => setFlueForm(null)} footer={<><Btn onClick={() => setFlueForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitFlue}>提交检测</Btn></>}>
      <Field label="厂站" req><PlantSelect value={flueForm?.plantId || ''} onChange={v => setFlueForm(f => f ? { ...f, plantId: v, kilnId: '' } : f)} plants={plants} all={false} /></Field>
      <Field label="焚烧窑" req><Select value={flueForm?.kilnId || ''} onChange={v => setFlueForm(f => f ? { ...f, kilnId: v } : f)} options={kilnOptions.filter(k => !flueForm?.plantId || String(k.plantId) === String(flueForm.plantId)).map(k => ({ v: String(k.id), n: k.kilnCode + ' · ' + k.kilnName }))} all="请选择焚烧窑" /></Field>
      <Field label="化验编号" req><Input value={flueForm?.logNo || ''} onChange={v => setFlueForm(f => f ? { ...f, logNo: v } : f)} /></Field>
      <Field label="颗粒物 mg/Nm³" req><Input type="number" value={flueForm?.pmMgNm3 || ''} onChange={v => setFlueForm(f => f ? { ...f, pmMgNm3: v } : f)} /></Field>
      <Field label="SO₂ mg/Nm³" req><Input type="number" value={flueForm?.so2MgNm3 || ''} onChange={v => setFlueForm(f => f ? { ...f, so2MgNm3: v } : f)} /></Field>
      <Field label="NOₓ mg/Nm³" req><Input type="number" value={flueForm?.noxMgNm3 || ''} onChange={v => setFlueForm(f => f ? { ...f, noxMgNm3: v } : f)} /></Field>
      <Field label="HCl mg/Nm³" req><Input type="number" value={flueForm?.hclMgNm3 || ''} onChange={v => setFlueForm(f => f ? { ...f, hclMgNm3: v } : f)} /></Field>
      <Field label="炉温 ℃" req><Input type="number" value={flueForm?.furnaceTempC || ''} onChange={v => setFlueForm(f => f ? { ...f, furnaceTempC: v } : f)} /></Field>
      <Field label="化验员" req><Input value={flueForm?.tester || ''} onChange={v => setFlueForm(f => f ? { ...f, tester: v } : f)} /></Field>
    </Modal>}
    {form !== null && <Modal title="新增灰渣批次" onClose={() => setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitAsh}>提交</Btn></>}>
      <Field label="厂站" req><PlantSelect value={form?.plantId || ''} onChange={v => setForm(f => f ? { ...f, plantId: v, kilnId: '' } : f)} plants={plants} all={false} /></Field>
      <Field label="焚烧窑" req><Select value={form?.kilnId || ''} onChange={v => setForm(f => f ? { ...f, kilnId: v } : f)} options={kilnOptions.filter(k => !form?.plantId || String(k.plantId) === String(form.plantId)).map(k => ({ v: String(k.id), n: k.kilnCode + ' · ' + k.kilnName }))} all="请选择焚烧窑" /></Field>
      <Field label="批次编号" req><Input value={form?.batchNo || ''} onChange={v => setForm(f => f ? { ...f, batchNo: v } : f)} /></Field>
      <Field label="灰渣类型" req><Select value={form?.ashType || '底渣'} onChange={v => setForm(f => f ? { ...f, ashType: v, disposalWay: v === '飞灰' && !f.leachPassed ? '危废填埋' : f.disposalWay } : f)} options={['底渣', '飞灰']} /></Field>
      <Field label="质量（吨）" req><Input type="number" value={form?.massTon || ''} onChange={v => setForm(f => f ? { ...f, massTon: v } : f)} /></Field>
      <Field label="浸出毒性"><Select value={form?.leachPassed ? 'true' : 'false'} onChange={v => setForm(f => f ? { ...f, leachPassed: v === 'true', disposalWay: v === 'false' && f.ashType === '飞灰' ? '危废填埋' : f.disposalWay } : f)} options={[{ v: 'true', n: '达标' }, { v: 'false', n: '未达标' }]} /></Field>
      <Field label="处置方式" req><Select value={form?.disposalWay || '建材利用'} onChange={v => setForm(f => f ? { ...f, disposalWay: v } : f)} options={form?.ashType === '飞灰' && !form?.leachPassed ? ['危废填埋'] : ['建材利用', '危废填埋']} /></Field>
      <Field label="经办人" req><Input value={form?.operator || ''} onChange={v => setForm(f => f ? { ...f, operator: v } : f)} /></Field>
    </Modal>}
    {unlock !== null && <Modal title="复产解锁审批" onClose={() => setUnlock(null)} footer={<><Btn onClick={() => setUnlock(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitUnlock}>批准解锁</Btn></>}>
      <Field label="核查编号" req><Input value={unlock?.values?.auditNo || ''} onChange={v => setUnlock(f => f ? { ...f, values: { ...f.values, auditNo: v } } : f)} /></Field>
      <Field label="整改说明" req><Area value={unlock?.values?.rectifyNote || ''} onChange={v => setUnlock(f => f ? { ...f, values: { ...f.values, rectifyNote: v } } : f)} /></Field>
      <Field label="审批人" req><Input value={unlock?.values?.approver || ''} onChange={v => setUnlock(f => f ? { ...f, values: { ...f.values, approver: v } } : f)} /></Field>
    </Modal>}
    {verifying !== null && <Modal title="灰渣核销确认" onClose={() => setVerifying(null)} footer={<><Btn onClick={() => setVerifying(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitVerify}>确认核销</Btn></>}>
      <Field label="核销人" req><Input value={verifying?.verifier || ''} onChange={v => setVerifying(f => f ? { ...f, verifier: v } : f)} /></Field>
    </Modal>}
  </div>
}
