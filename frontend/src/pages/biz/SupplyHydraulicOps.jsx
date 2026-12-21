import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Select,
  PlantSelect, Loading, Empty, Tag, BizChart,
} from './kit'

const n = v => v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 2 })
const tagColor = s => s === 'online' || s === 'qualified' || s === 'drinkable' ? 'green' : s === 'failed' || s === 'blocked' ? 'red' : 'orange'

export default function SupplyHydraulicOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('hyd')
  const [plantId, setPlantId] = useState('')
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()
  const overview = useLoad(() => biz.get('/t60-supply-model/overview', { plantId }), [plantId])
  const dqOverview = useLoad(() => biz.get('/t60-supply-model/dq/overview', { plantId }), [plantId])
  const models = useLoad(() => biz.get('/t60-supply-model/models', { plantId }), [plantId])
  const runs = useLoad(() => biz.get('/t60-supply-model/runs', { plantId }), [plantId])
  const networks = useLoad(() => biz.get('/t60-supply-model/dq/networks', { plantId }), [plantId])
  const samples = useLoad(() => biz.get('/t60-supply-model/dq/samples', { plantId }), [plantId])
  const subscriptions = useLoad(() => biz.get('/t60-supply-model/dq/subscriptions', { plantId }), [plantId])
  const modelRows = Array.isArray(models.data?.list) ? models.data.list : []
  const runRows = Array.isArray(runs.data) ? runs.data : []
  const networkRows = Array.isArray(networks.data) ? networks.data : []
  const sampleRows = Array.isArray(samples.data) ? samples.data : []
  const subRows = Array.isArray(subscriptions.data) ? subscriptions.data : []
  const pressureOption = useMemo(() => {
    const row = runRows[0]
    if (!row?.pressureJson) return null
    let obj
    try { obj = JSON.parse(row.pressureJson) } catch { obj = null }
    if (!obj || typeof obj !== 'object') return null
    const keys = Object.keys(obj)
    if (!keys.length) return null
    return { tooltip: { trigger: 'axis' }, grid: { left: 48, right: 20, top: 28, bottom: 38 }, xAxis: { type: 'category', data: keys }, yAxis: { type: 'value', name: '水头(m)' }, series: [{ name: '计算节点压力', type: 'bar', data: keys.map(k => obj[k]) }] }
  }, [runRows])
  const saveModel = () => run(() => editing.id ? biz.put('/t60-supply-model/models/' + editing.id, editing) : biz.post('/t60-supply-model/models', editing), '模型档案已保存').then(r => r && (setEditing(null), models.reload(), overview.reload()))
  const calibrate = row => run(() => biz.post('/t60-supply-model/models/' + row.id + '/calibrate', {}), '率定运行已完成').then(r => r && (models.reload(), runs.reload(), overview.reload()))
  const burst = row => run(() => biz.post('/t60-supply-model/models/' + row.id + '/runs', { runType: 'burst', scenario: '爆管压降影响仿真' }), '爆管压降仿真已完成').then(r => r && runs.reload())
  const publish = row => run(() => biz.post('/t60-supply-model/dq/networks/' + row.id + '/publish', {}), '可饮用状态已发布').then(r => r && networks.reload())
  const newModel = () => setEditing({ plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''), modelCode: '', modelName: '', gisSnapshotVersion: '', engineType: 'HAZEN-WILLIAMS', rmseLimit: 1, note: '' })
  return <div>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">供水水力模型与分质直饮水运营</h2><div className="biz-page-s">GIS 拓扑快照绑定、Hazen-Williams 率定、爆管压降仿真与水质禁发门禁</div></div><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /></div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'hyd', n: '在线水力模型与爆管压降仿真' }, { k: 'dq', n: '分质供水与管道直饮水运营' }]} />
    {tab === 'hyd' ? <>
      <div className="biz-stat-grid"><Stat k="模型档案" v={n(overview.data?.modelCount)} unit="个" tone="blue" /><Stat k="水力运行" v={n(overview.data?.runCount)} unit="次" tone="aqua" /><Stat k="在线投运" v={n(modelRows.filter(x => x.onlineStatus === 'online').length)} unit="个" tone="green" /><Stat k="最新 RMSE" v={n(modelRows[0]?.calibrationRmse)} unit="m" tone="orange" /></div>
      <Card title="模型档案" ext={<Btn icon="plus" onClick={newModel}>新建模型</Btn>}><Table loading={models.loading} rows={modelRows} empty={<Empty text="暂无模型档案" />} columns={[{ k: 'name', t: '模型', r: r => <div><b>{r.modelName || '--'}</b><div className="biz-muted">{r.modelCode || '--'}</div></div> }, { k: 'gis', t: 'GIS 快照', r: r => r.gisSnapshotVersion || '--' }, { k: 'engine', t: '引擎', r: r => r.engineType || '--' }, { k: 'rmse', t: 'RMSE(m)', num: true, r: r => n(r.calibrationRmse) }, { k: 'status', t: '状态', r: r => <Tag c={tagColor(r.onlineStatus)}>{r.onlineStatus || 'offline'}</Tag> }, { k: 'op', t: '操作', fixed: 'right', r: r => <span style={{ display: 'inline-flex', gap: 6 }}><Btn sm onClick={() => calibrate(r)} disabled={busy}>率定</Btn><Btn sm kind="soft" onClick={() => burst(r)} disabled={busy}>爆管仿真</Btn></span> }]} /></Card>
      <Card title="节点压力对比" sub="最近一次运行结果"><BizChart option={pressureOption} height={270} /></Card>
      <Card title="最近运行记录"><Table loading={runs.loading} rows={runRows.slice(0, 8)} empty={<Empty text="暂无运行记录" />} columns={[{ k: 'type', t: '运行类型', r: r => r.runType || '--' }, { k: 'scenario', t: '场景', r: r => r.scenario || '--' }, { k: 'drop', t: '最大压降(m)', num: true, r: r => n(r.pressureDropM) }, { k: 'affected', t: '影响节点', num: true, r: r => n(r.affectedNodes) }, { k: 'status', t: '结果', r: r => <Tag c={tagColor(r.resultStatus)}>{r.resultStatus || '--'}</Tag> }]} /></Card>
    </> : <>
      <div className="biz-stat-grid"><Stat k="直饮水管网段" v={n(dqOverview.data?.networkCount)} unit="段" tone="blue" /><Stat k="采样记录" v={n(dqOverview.data?.sampleCount)} unit="条" tone="aqua" /><Stat k="计费订阅" v={n(dqOverview.data?.subscriptionCount)} unit="户" tone="green" /><Stat k="合格采样" v={n(sampleRows.filter(x => x.labStatus === 'qualified').length)} unit="条" tone="orange" /></div>
      <Card title="直饮水管网段"><Table loading={networks.loading} rows={networkRows} empty={<Empty text="暂无直饮水管网段" />} columns={[{ k: 'name', t: '管网段', r: r => <div><b>{r.networkName || '--'}</b><div className="biz-muted">{r.pipeSegment || '--'}</div></div> }, { k: 'flush', t: '冲洗', r: r => r.flushCompleted ? <Tag c="green">已完成</Tag> : <Tag c="red">未完成</Tag> }, { k: 'quality', t: '水质', r: r => <Tag c={tagColor(r.qualityStatus)}>{r.qualityStatus || '--'}</Tag> }, { k: 'pub', t: '发布状态', r: r => r.publishedStatus || '--' }, { k: 'op', t: '操作', fixed: 'right', r: r => <Btn sm onClick={() => publish(r)} disabled={busy}>发布可饮用</Btn> }]} /></Card>
      <Card title="水质合规采样"><Table loading={samples.loading} rows={sampleRows.slice(0, 8)} empty={<Empty text="暂无采样记录" />} columns={[{ k: 'at', t: '采样时间', r: r => r.sampledAt ? String(r.sampledAt).slice(0, 16).replace('T', ' ') : '--' }, { k: 'colony', t: '菌落(CFU)', num: true, r: r => n(r.colonyCfu) }, { k: 'turb', t: '浊度(NTU)', num: true, r: r => n(r.turbidityNtu) }, { k: 'cod', t: '耗氧量(mg/L)', num: true, r: r => n(r.oxygenDemandMgL) }, { k: 'cl', t: '余氯(mg/L)', num: true, r: r => n(r.residualChlorineMgL) }, { k: 'status', t: '检验', r: r => <Tag c={tagColor(r.labStatus)}>{r.labStatus || '--'}</Tag> }]} /></Card>
      <Card title="用户订阅门禁"><Table loading={subscriptions.loading} rows={subRows.slice(0, 8)} empty={<Empty text="暂无计费订阅" />} columns={[{ k: 'no', t: '订阅号', r: r => r.subscriptionNo || '--' }, { k: 'customer', t: '用户', r: r => r.customerName || '--' }, { k: 'billing', t: '计费状态', r: r => r.billingStatus || '--' }, { k: 'status', t: '服务状态', r: r => <Tag c={tagColor(r.status)}>{r.status || '--'}</Tag> }, { k: 'reason', t: '门禁原因', r: r => r.blockedReason || '--' }]} /></Card>
    </>}
    {editing && <Modal title={editing.id ? '编辑水力模型' : '新建水力模型'} onClose={() => setEditing(null)} footer={<><Btn kind="soft" onClick={() => setEditing(null)}>取消</Btn><Btn onClick={saveModel} loading={busy}>保存</Btn></>}><Field label="厂站" req><Select value={String(editing.plantId || '')} onChange={v => setEditing({ ...editing, plantId: v })} options={plants.map(p => ({ v: String(p.id), n: p.name }))} /></Field><Field label="模型编码" req><Input value={editing.modelCode} onChange={v => setEditing({ ...editing, modelCode: v })} /></Field><Field label="模型名称" req><Input value={editing.modelName} onChange={v => setEditing({ ...editing, modelName: v })} /></Field><Field label="GIS 拓扑快照版本" req><Input value={editing.gisSnapshotVersion} onChange={v => setEditing({ ...editing, gisSnapshotVersion: v })} /></Field><Field label="引擎"><Select value={editing.engineType} onChange={v => setEditing({ ...editing, engineType: v })} options={[{ v: 'HAZEN-WILLIAMS', n: 'Hazen-Williams' }, { v: 'EPANET', n: 'EPANET' }]} /></Field><Field label="RMSE 门槛(m)"><Input type="number" value={editing.rmseLimit} onChange={v => setEditing({ ...editing, rmseLimit: Number(v) })} /></Field></Modal>}
  </div>
}
