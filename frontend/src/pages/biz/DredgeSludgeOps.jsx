import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const tabs = [{ k: 'projects', n: '清淤项目' }, { k: 'dewater-batches', n: '脱水批次' }, { k: 'disposal-sites', n: '消纳场' }, { k: 'haul-manifests', n: '运输联单' }]
const show = v => v == null || v === '' ? '--' : String(v)
const status = v => <Tag c={v === '已核销' || v === '已完工' || v === '达标待运' || v === '开放' ? 'green' : v === '返工脱水' || v === '满容停收' ? 'red' : 'orange'}>{show(v)}</Tag>
const blank = { plantId: '', projectId: '', batchId: '', siteId: '', projectNo: '', waterbodyName: '', targetVolM3: '', actualVolM3: '', method: '绞吸', batchNo: '', inWetWeightT: '', inMoisturePct: '', outMoisturePct: '', siteCode: '', siteName: '', siteType: '建材利用', totalCapT: '', usedCapT: '', manifestNo: '', vehicleNo: '', sendWeightT: '', recvWeightT: '', operator: '' }

export default function DredgeSludgeOps() {
  const [tab, setTab] = useState('projects')
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const [action, setAction] = useState(null)
  const plants = usePlants()
  const [run, busy] = useAct()
  const st = useLoad(() => biz.get('/t65-dredge/' + tab, { plantId }), [tab, plantId])
  const rows = st.data?.list || []
  const put = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const open = () => setForm({ ...blank, plantId: plantId || (plants[0]?.id ? String(plants[0].id) : '') })
  const numKeys = { projects: ['plantId', 'targetVolM3', 'actualVolM3'], 'dewater-batches': ['plantId', 'projectId', 'inWetWeightT', 'inMoisturePct', 'outMoisturePct'], 'disposal-sites': ['plantId', 'totalCapT', 'usedCapT'], 'haul-manifests': ['plantId', 'batchId', 'siteId', 'sendWeightT', 'recvWeightT'] }[tab]
  const save = () => {
    if (!form?.plantId) { toast.err('请选择厂站'); return }
    const body = { ...form }
    for (const k of numKeys) {
      if (body[k] === '' || body[k] == null) delete body[k]
      else { body[k] = Number(body[k]); if (!Number.isFinite(body[k])) { toast.err('数值格式无效'); return } }
    }
    return run(async () => { await biz.post('/t65-dredge/' + tab, body); setForm(null); st.reload() }, '记录已保存')
  }
  const settle = () => run(async () => {
    await biz.put('/t65-dredge/haul-manifests/' + action.row.id + '/settle', { reviewer: action.reviewer, diffNote: action.diffNote })
    setAction(null); st.reload()
  }, '联单已核销')
  const columns = tab === 'projects' ? [
    { k: 'projectNo', t: '项目编号', r: r => show(r.projectNo) }, { k: 'waterbodyName', t: '河湖库名称', r: r => show(r.waterbodyName) }, { k: 'method', t: '清淤方式', r: r => show(r.method) }, { k: 'targetVolM3', t: '计划方量（m³）', num: true, r: r => show(r.targetVolM3) }, { k: 'actualVolM3', t: '完成方量（m³）', num: true, r: r => show(r.actualVolM3) }, { k: 'status', t: '状态', r: r => status(r.status) },
  ] : tab === 'dewater-batches' ? [
    { k: 'batchNo', t: '批次编号', r: r => show(r.batchNo) }, { k: 'inWetWeightT', t: '进泥湿重（吨）', num: true, r: r => show(r.inWetWeightT) }, { k: 'inMoisturePct', t: '进泥含水率（%）', num: true, r: r => show(r.inMoisturePct) }, { k: 'outMoisturePct', t: '出泥含水率（%）', num: true, r: r => show(r.outMoisturePct) }, { k: 'drySolidT', t: '干基重（吨）', num: true, r: r => show(r.drySolidT) }, { k: 'outWetWeightT', t: '出泥湿重（吨）', num: true, r: r => show(r.outWetWeightT) }, { k: 'status', t: '状态', r: r => status(r.status) },
  ] : tab === 'disposal-sites' ? [
    { k: 'siteCode', t: '场地编码', r: r => show(r.siteCode) }, { k: 'siteName', t: '消纳场名称', r: r => show(r.siteName) }, { k: 'siteType', t: '利用类型', r: r => show(r.siteType) }, { k: 'totalCapT', t: '总库容（吨）', num: true, r: r => show(r.totalCapT) }, { k: 'usedCapT', t: '已用库容（吨）', num: true, r: r => show(r.usedCapT) }, { k: 'status', t: '状态', r: r => status(r.status) },
  ] : [
    { k: 'manifestNo', t: '联单编号', r: r => show(r.manifestNo) }, { k: 'vehicleNo', t: '车辆', r: r => show(r.vehicleNo) }, { k: 'sendWeightT', t: '发运重量（吨）', num: true, r: r => show(r.sendWeightT) }, { k: 'recvWeightT', t: '接收重量（吨）', num: true, r: r => show(r.recvWeightT) }, { k: 'diffPct', t: '磅单偏差（%）', num: true, r: r => show(r.diffPct) }, { k: 'status', t: '状态', r: r => status(r.status) }, { k: 'op', t: '核销', r: r => r.status === '待核销' ? <Btn sm onClick={() => setAction({ row: r, reviewer: '', diffNote: '' })}>核验核销</Btn> : '已核销' },
  ]
  const field = (label, key, numeric = false) => <Field label={label} req><Input type={numeric ? 'number' : 'text'} value={form?.[key] ?? ''} onChange={v => put(key, v)} /></Field>
  const formBody = form && (tab === 'projects' ? <>{field('项目编号', 'projectNo')}{field('河湖库名称', 'waterbodyName')}<Field label="清淤方式"><Select value={form.method} onChange={v => put('method', v)} options={['绞吸', '抓斗', '干挖'].map(v => ({ v, n: v }))} /></Field>{field('计划清淤方量（立方米）', 'targetVolM3', true)}{field('实际清淤方量（立方米）', 'actualVolM3', true)}</> : tab === 'dewater-batches' ? <>{field('项目编号', 'projectId', true)}{field('批次编号', 'batchNo')}{field('进泥湿重（吨）', 'inWetWeightT', true)}{field('进泥含水率（%）', 'inMoisturePct', true)}{field('出泥含水率（%）', 'outMoisturePct', true)}</> : tab === 'disposal-sites' ? <>{field('场地编码', 'siteCode')}{field('消纳场名称', 'siteName')}<Field label="利用类型"><Select value={form.siteType} onChange={v => put('siteType', v)} options={['建材利用', '园林基质', '合规填埋'].map(v => ({ v, n: v }))} /></Field>{field('总库容（吨）', 'totalCapT', true)}{field('已用库容（吨）', 'usedCapT', true)}</> : <>{field('脱水批次编号', 'batchId', true)}{field('消纳场编号', 'siteId', true)}{field('联单编号', 'manifestNo')}{field('运输车辆', 'vehicleNo')}{field('发运重量（吨）', 'sendWeightT', true)}{field('接收重量（吨）', 'recvWeightT', true)}{field('运输经办人', 'operator')}</>)
  return <><div className="biz-page-hd"><div><h2 className="biz-page-t">河湖库底泥清淤与资源化利用</h2><div className="biz-page-s">清淤方量、脱水含水率门禁、运输轨迹联单与消纳库容平衡核销</div></div></div><div className="biz-stats"><Stat k="当前记录" v={st.loading ? '--' : rows.length} unit="条" tone="blue" /><Stat k="待核销联单" v={st.loading ? '--' : rows.filter(r => r.status === '待核销').length} unit="条" tone="orange" /><Stat k="返工脱水批次" v={st.loading ? '--' : rows.filter(r => r.status === '返工脱水').length} unit="条" tone="red" /></div><Tabs items={tabs} value={tab} onChange={setTab} /><FilterBar right={<><Btn onClick={st.reload}>刷新</Btn><Btn kind="pri" onClick={open}>新增记录</Btn></>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar><Card title={tabs.find(t => t.k === tab)?.n}>{st.error && <div className="biz-alert biz-err">加载失败：{st.error}</div>}<Table columns={columns} rows={rows} loading={st.loading} empty="暂无记录" /></Card>{form && <Modal title={'新增' + (tabs.find(t => t.k === tab)?.n || '记录')} onClose={() => !busy && setForm(null)} footer={<><Btn disabled={busy} onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}><Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={String(form.plantId || '')} onChange={v => put('plantId', v)} /></Field>{formBody}</Modal>}{action && <Modal title="运输联单核销" onClose={() => !busy && setAction(null)} footer={<><Btn disabled={busy} onClick={() => setAction(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={settle}>确认核销</Btn></>}><div className="biz-alert">核销将校验接收重量、消纳场剩余库容及偏差复核要求。</div><Field label="复核人" req><Input value={action.reviewer} onChange={v => setAction(a => ({ ...a, reviewer: v }))} /></Field><Field label="偏差说明"><Area value={action.diffNote} onChange={v => setAction(a => ({ ...a, diffNote: v }))} /></Field></Modal>}</>
}
