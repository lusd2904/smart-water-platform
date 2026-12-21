import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Modal, Field, Input, Select, PlantSelect, FilterBar, toast } from './kit'

const API = '/t67-groundwater'
const asList = value => Array.isArray(value) ? value : Array.isArray(value?.list) ? value.list : []
const blank = { plantId: '', wellId: '', logNo: '', measuredDepthM: '', recordNo: '', extractM3: '', rechargeNo: '', rechargeM3: '', turbidityNtu: '', qualityPassed: true }
const fmt = value => value == null || value === '' ? '--' : String(value)
const num = value => Number.isFinite(Number(value)) ? Number(value).toLocaleString('zh-CN', { maximumFractionDigits: 2 }) : '--'

export default function GroundwaterWellOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('wells')
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const [unfreeze, setUnfreeze] = useState(null)
  const [run, busy] = useAct()
  const wellsState = useLoad(() => biz.get(API + '/wells', { plantId }), [plantId])
  const levelsState = useLoad(() => biz.get(API + '/level-logs', { plantId }), [plantId])
  const extractsState = useLoad(() => biz.get(API + '/extract-quotas', { plantId }), [plantId])
  const rechargesState = useLoad(() => biz.get(API + '/recharge-logs', { plantId }), [plantId])
  const wells = asList(wellsState.data)
  const levels = asList(levelsState.data)
  const extracts = asList(extractsState.data)
  const recharges = asList(rechargesState.data)
  const states = { wells: wellsState, levels: levelsState, extracts: extractsState, recharges: rechargesState }
  const current = states[tab]
  const reload = () => Object.values(states).forEach(s => s.reload())
  const set = (key, value) => setForm(previous => previous ? { ...previous, [key]: value } : previous)
  const open = () => {
    const firstPlant = plantId || (plants[0]?.id ? String(plants[0].id) : '')
    const firstWell = wells.find(w => String(w.plantId) === String(firstPlant))
    setForm({ ...blank, plantId: firstPlant, wellId: firstWell ? String(firstWell.id) : '' })
  }
  const plantWells = useMemo(() => wells.filter(w => String(w.plantId) === String(form?.plantId || '')), [wells, form?.plantId])
  const submit = () => {
    if (!form) return
    const body = { plantId: Number(form.plantId), wellId: Number(form.wellId) }
    if (!body.plantId || !body.wellId) { toast.err('请选择厂站和机井'); return }
    const field = tab === 'levels' ? 'measuredDepthM' : tab === 'extracts' ? 'extractM3' : 'rechargeM3'
    const value = Number(form[field])
    if (form[field] === '' || !Number.isFinite(value) || value < 0 || (tab !== 'levels' && value <= 0)) { toast.err('请输入有效的非负数值'); return }
    body[field] = value
    if (tab === 'levels') { if (!form.logNo?.trim()) { toast.err('请填写监测编号'); return }; body.logNo = form.logNo.trim() }
    if (tab === 'extracts') { if (!form.recordNo?.trim()) { toast.err('请填写核销编号'); return }; body.recordNo = form.recordNo.trim() }
    if (tab === 'recharges') {
      const turbidity = Number(form.turbidityNtu)
      if (form.turbidityNtu === '' || !Number.isFinite(turbidity) || turbidity < 0 || !form.rechargeNo?.trim()) { toast.err('请填写有效浊度和回灌编号'); return }
      body.turbidityNtu = turbidity; body.qualityPassed = !!form.qualityPassed; body.rechargeNo = form.rechargeNo.trim()
    }
    run(async () => { await biz.post(API + '/' + (tab === 'levels' ? 'level-logs' : tab === 'extracts' ? 'extract-quotas' : 'recharge-logs'), body); setForm(null); reload() }, '登记成功')
  }
  const doUnfreeze = () => {
    if (!unfreeze?.approver?.trim()) { toast.err('请填写审批人'); return }
    run(async () => { await biz.put(API + '/wells/' + unfreeze.id + '/unfreeze', { approver: unfreeze.approver.trim() }); setUnfreeze(null); reload() }, '机井已解封')
  }
  const columns = tab === 'wells' ? [
    { k: 'wellCode', t: '井号' }, { k: 'wellName', t: '机井名称' },
    { k: 'controlDepthM', t: '红警埋深（米）', num: true, r: row => num(row.controlDepthM) },
    { k: 'annualQuotaM3', t: '年配额（立方米）', num: true, r: row => num(row.annualQuotaM3) },
    { k: 'usedQuotaM3', t: '已取水（立方米）', num: true, r: row => num(row.usedQuotaM3) },
    { k: 'status', t: '状态', r: row => <Tag c={row.status === '限采锁定' ? 'red' : 'green'}>{fmt(row.status)}</Tag> },
    { k: 'op', t: '操作', r: row => row.status === '限采锁定' ? <Btn sm onClick={() => setUnfreeze({ id: row.id, approver: '' })}>达标回升后解封</Btn> : <span>—</span> },
  ] : tab === 'levels' ? [
    { k: 'logNo', t: '监测编号' }, { k: 'wellId', t: '机井编号' }, { k: 'measuredDepthM', t: '埋深（米）', num: true, r: row => num(row.measuredDepthM) },
    { k: 'alertLevel', t: '水位判定', r: row => <Tag c={row.alertLevel === '超采红警' ? 'red' : 'green'}>{fmt(row.alertLevel)}</Tag> }, { k: 'observedAt', t: '监测时间', r: row => fmt(row.observedAt) },
  ] : tab === 'extracts' ? [
    { k: 'recordNo', t: '核销编号' }, { k: 'wellId', t: '机井编号' }, { k: 'extractM3', t: '取水量（立方米）', num: true, r: row => num(row.extractM3) }, { k: 'operator', t: '操作人' }, { k: 'recordedAt', t: '核销时间', r: row => fmt(row.recordedAt) },
  ] : [
    { k: 'rechargeNo', t: '回灌编号' }, { k: 'wellId', t: '机井编号' }, { k: 'rechargeM3', t: '回灌量（立方米）', num: true, r: row => num(row.rechargeM3) },
    { k: 'turbidityNtu', t: '浊度（NTU）', num: true, r: row => num(row.turbidityNtu) }, { k: 'balanceRatePct', t: '采补平衡率（%）', num: true, r: row => num(row.balanceRatePct) }, { k: 'operator', t: '操作人' },
  ]
  const forms = { levels: [['logNo', '监测编号'], ['measuredDepthM', '水位埋深（米）']], extracts: [['recordNo', '核销编号'], ['extractM3', '取水量（立方米）']], recharges: [['rechargeNo', '回灌编号'], ['rechargeM3', '回灌量（立方米）'], ['turbidityNtu', '浊度（NTU）']] }
  return <><div className="biz-page-hd"><div><h2 className="biz-page-t">地下水井群取水与回灌管控</h2><div className="biz-page-s">埋深红警自动锁井，按年配额核销取水，水质达标后依据回升记录审批解封。</div></div></div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gap: 16 }}>
      <Stat k="纳管机井" v={wells.length} unit="眼" /><Stat k="限采锁定" v={wells.filter(w => w.status === '限采锁定').length} unit="眼" /><Stat k="年度剩余配额" v={num(wells.reduce((sum, w) => sum + Number(w.annualQuotaM3 || 0) - Number(w.usedQuotaM3 || 0), 0))} unit="立方米" />
    </div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'wells', n: '井群台账' }, { k: 'levels', n: '水位监测' }, { k: 'extracts', n: '取水核销' }, { k: 'recharges', n: '生态回灌' }]} />
    <FilterBar right={<><Btn onClick={reload}>刷新</Btn>{tab !== 'wells' && <Btn kind="pri" onClick={open}>新增记录</Btn>}</>}><PlantSelect value={plantId} onChange={setPlantId} /></FilterBar>
    {current.error && <div className="biz-alert biz-err">读取失败：{current.error}</div>}
    <Card title="地下水监管记录"><Table loading={current.loading} rows={tab === 'wells' ? wells : tab === 'levels' ? levels : tab === 'extracts' ? extracts : recharges} empty="暂无记录" columns={columns} /></Card>
    {form && <Modal title={tab === 'levels' ? '新增水位监测' : tab === 'extracts' ? '新增取水核销' : '新增生态回灌'} onClose={() => !busy && setForm(null)} footer={<><Btn disabled={busy} onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交记录</Btn></>}>
      <Field label="所属厂站" req><PlantSelect all={false} value={String(form.plantId || '')} onChange={v => { const match = wells.find(w => String(w.plantId) === String(v)); setForm(f => ({ ...f, plantId: v, wellId: match ? String(match.id) : '' })) }} /></Field>
      <Field label="机井" req><Select value={String(form.wellId || '')} all="选择机井" options={plantWells.map(w => ({ v: String(w.id), n: w.wellCode + ' · ' + w.wellName }))} onChange={v => set('wellId', v)} /></Field>
      {(forms[tab] || []).map(([key, label]) => <Field key={key} label={label} req><Input type={key === 'logNo' || key === 'recordNo' || key === 'rechargeNo' ? 'text' : 'number'} min={0} step="any" value={form[key] ?? ''} onChange={v => set(key, v)} /></Field>)}
      {tab === 'recharges' && <Field label="水质检测达标" req><Select value={form.qualityPassed ? 'yes' : 'no'} options={[{ v: 'yes', n: '达标' }, { v: 'no', n: '不达标' }]} onChange={v => set('qualityPassed', v === 'yes')} /></Field>}
    </Modal>}
    {unfreeze && <Modal title="机井解封审批" onClose={() => !busy && setUnfreeze(null)} footer={<><Btn disabled={busy} onClick={() => setUnfreeze(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={doUnfreeze}>审批并解封</Btn></>}>
      <div className="biz-alert">系统要求存在锁定后埋深恢复至红警阈值以内的监测记录，并由不同于操作人的审批人确认。</div><Field label="审批人" req><Input value={unfreeze.approver} onChange={v => setUnfreeze(f => ({ ...f, approver: v }))} /></Field>
    </Modal>}
  </>
}
