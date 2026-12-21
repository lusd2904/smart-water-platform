import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Select,
  PlantSelect, Empty, Tag, BizChart,
} from './kit'

const n = v => v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 2 })
const STATUS_META = {
  online: ['green', '在线投运'],
  offline: ['gray', '离线待率定'],
  uncalibrated: ['orange', '待率定'],
  qualified: ['green', '合格'],
  failed: ['red', '不合格'],
  completed: ['green', '已完成'],
  drinkable: ['green', '可饮用'],
  blocked: ['red', '已阻断'],
  billing: ['green', '计费中'],
  paused: ['orange', '已暂停'],
  active: ['green', '正常服务'],
}
const RUN_TYPE_META = {
  calibration: ['blue', '参数率定'],
  burst: ['red', '爆管仿真'],
  normal: ['green', '常态求解'],
}
const tag = (val, meta = STATUS_META, fallback = '--') => {
  if (val == null || val === '') return fallback
  const [c, t] = meta[val] || ['gray', val]
  return <Tag c={c}>{t}</Tag>
}

export default function SupplyHydraulicOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('hyd')
  const [plantId, setPlantId] = useState('')
  const [editing, setEditing] = useState(null)
  const [sampleModal, setSampleModal] = useState(null)
  const [subModal, setSubModal] = useState(null)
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
  const plantOpts = plants.map(p => ({ v: String(p.id), n: p.shortName || p.name }))
  const netOpts = networkRows.map(x => ({ v: String(x.id), n: x.networkName || x.networkCode }))

  const pressureOption = useMemo(() => {
    const row = runRows[0]
    if (!row?.pressureJson) return null
    let obj
    try { obj = JSON.parse(row.pressureJson) } catch { obj = null }
    if (!obj || typeof obj !== 'object') return null
    const keys = Object.keys(obj)
    if (!keys.length) return null
    return {
      tooltip: { trigger: 'axis' },
      grid: { left: 48, right: 20, top: 28, bottom: 38 },
      xAxis: { type: 'category', data: keys },
      yAxis: { type: 'value', name: '水头(m)' },
      series: [{ name: '计算节点压力', type: 'bar', data: keys.map(k => obj[k]) }],
    }
  }, [runRows])

  const saveModel = () => {
    const payload = {
      ...editing,
      plantId: Number(editing.plantId),
      rmseLimit: Number(editing.rmseLimit),
    }
    return run(() => editing.id ? biz.put('/t60-supply-model/models/' + editing.id, payload) : biz.post('/t60-supply-model/models', payload), '模型档案已保存')
      .then(r => r && (setEditing(null), models.reload(), overview.reload()))
  }
  const calibrate = row => run(() => biz.post('/t60-supply-model/models/' + row.id + '/calibrate', {}), '率定运行已完成').then(r => r && (models.reload(), runs.reload(), overview.reload()))
  const burst = row => run(() => biz.post('/t60-supply-model/models/' + row.id + '/runs', { runType: 'burst', scenario: '爆管压降影响仿真' }), '爆管压降仿真已完成').then(r => r && runs.reload())
  const publish = row => run(() => biz.post('/t60-supply-model/dq/networks/' + row.id + '/publish', {}), '可饮用状态已发布').then(r => r && networks.reload())
  const saveSample = () => {
    const payload = {
      plantId: Number(sampleModal.plantId),
      networkId: Number(sampleModal.networkId),
      colonyCfu: Number(sampleModal.colonyCfu),
      turbidityNtu: Number(sampleModal.turbidityNtu),
      oxygenDemandMgL: Number(sampleModal.oxygenDemandMgL),
      residualChlorineMgL: Number(sampleModal.residualChlorineMgL),
    }
    return run(() => biz.post('/t60-supply-model/dq/samples', payload), '水质采样已登记')
      .then(r => r && (setSampleModal(null), samples.reload(), networks.reload(), dqOverview.reload()))
  }
  const saveSub = () => {
    const payload = {
      plantId: Number(subModal.plantId),
      networkId: Number(subModal.networkId),
      customerName: subModal.customerName,
      customerCode: subModal.customerCode,
      billingStatus: subModal.billingStatus,
    }
    return run(() => biz.post('/t60-supply-model/dq/subscriptions', payload), '计费订阅已保存')
      .then(r => r && (setSubModal(null), subscriptions.reload(), dqOverview.reload()))
  }

  const newModel = () => setEditing({ plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''), modelCode: '', modelName: '', gisSnapshotVersion: '', engineType: 'HAZEN-WILLIAMS', rmseLimit: 1, note: '' })
  const openSample = () => {
    const firstNet = networkRows[0]
    setSampleModal({
      plantId: plantId || (firstNet?.plantId ? String(firstNet.plantId) : (plants[0]?.id ? String(plants[0].id) : '')),
      networkId: firstNet ? String(firstNet.id) : '',
      colonyCfu: '15',
      turbidityNtu: '0.15',
      oxygenDemandMgL: '1.2',
      residualChlorineMgL: '0.32',
    })
  }
  const openSub = () => {
    const firstNet = networkRows[0]
    setSubModal({
      plantId: plantId || (firstNet?.plantId ? String(firstNet.plantId) : (plants[0]?.id ? String(plants[0].id) : '')),
      networkId: firstNet ? String(firstNet.id) : '',
      customerName: '',
      customerCode: '',
      billingStatus: 'billing',
    })
  }

  return <div>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">供水水力模型与分质直饮水运营</h2><div className="biz-page-s">GIS 拓扑快照绑定、Hazen-Williams 率定、爆管压降仿真与水质禁发门禁</div></div><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /></div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'hyd', n: '在线水力模型与爆管压降仿真' }, { k: 'dq', n: '分质供水与管道直饮水运营' }]} />
    {tab === 'hyd' ? <>
      <div className="biz-stat-grid"><Stat k="模型档案" v={n(overview.data?.modelCount)} unit="个" tone="blue" /><Stat k="水力运行" v={n(overview.data?.runCount)} unit="次" tone="aqua" /><Stat k="在线投运" v={n(modelRows.filter(x => x.onlineStatus === 'online').length)} unit="个" tone="green" /><Stat k="最新 RMSE" v={n(modelRows[0]?.calibrationRmse)} unit="m" tone="orange" /></div>
      <Card title="模型档案" ext={<Btn icon="plus" onClick={newModel}>新建模型</Btn>}><Table loading={models.loading} rows={modelRows} empty={<Empty text="暂无模型档案" />} columns={[{ k: 'name', t: '模型', r: r => <div><b>{r.modelName || '--'}</b><div className="biz-muted">{r.modelCode || '--'}</div></div> }, { k: 'gis', t: 'GIS 快照', r: r => r.gisSnapshotVersion || '--' }, { k: 'engine', t: '引擎', r: r => r.engineType === 'HAZEN-WILLIAMS' ? '海曾-威廉公式' : (r.engineType || '--') }, { k: 'rmse', t: 'RMSE(m)', num: true, r: r => n(r.calibrationRmse) }, { k: 'status', t: '状态', r: r => tag(r.onlineStatus || 'offline') }, { k: 'op', t: '操作', fixed: 'right', r: r => <span style={{ display: 'inline-flex', gap: 6 }}><Btn sm onClick={() => calibrate(r)} disabled={busy}>率定</Btn><Btn sm kind="soft" onClick={() => burst(r)} disabled={busy}>爆管仿真</Btn></span> }]} /></Card>
      <Card title="节点压力对比" sub="最近一次运行结果"><BizChart option={pressureOption} height={270} /></Card>
      <Card title="最近运行记录"><Table loading={runs.loading} rows={runRows.slice(0, 8)} empty={<Empty text="暂无运行记录" />} columns={[{ k: 'type', t: '运行类型', r: r => tag(r.runType, RUN_TYPE_META) }, { k: 'scenario', t: '场景', r: r => r.scenario || '--' }, { k: 'drop', t: '最大压降(m)', num: true, r: r => n(r.pressureDropM) }, { k: 'affected', t: '影响节点', num: true, r: r => n(r.affectedNodes) }, { k: 'status', t: '结果', r: r => tag(r.resultStatus) }]} /></Card>
    </> : <>
      <div className="biz-stat-grid"><Stat k="直饮水管网段" v={n(dqOverview.data?.networkCount)} unit="段" tone="blue" /><Stat k="采样记录" v={n(dqOverview.data?.sampleCount)} unit="条" tone="aqua" /><Stat k="计费订阅" v={n(dqOverview.data?.subscriptionCount)} unit="户" tone="green" /><Stat k="合格采样" v={n(sampleRows.filter(x => x.labStatus === 'qualified').length)} unit="条" tone="orange" /></div>
      <Card title="直饮水管网段"><Table loading={networks.loading} rows={networkRows} empty={<Empty text="暂无直饮水管网段" />} columns={[{ k: 'name', t: '管网段', r: r => <div><b>{r.networkName || '--'}</b><div className="biz-muted">{r.pipeSegment || '--'}</div></div> }, { k: 'flush', t: '冲洗', r: r => r.flushCompleted ? <Tag c="green">已完成</Tag> : <Tag c="red">未完成</Tag> }, { k: 'quality', t: '水质', r: r => tag(r.qualityStatus) }, { k: 'pub', t: '发布状态', r: r => tag(r.publishedStatus) }, { k: 'op', t: '操作', fixed: 'right', r: r => <Btn sm onClick={() => publish(r)} disabled={busy}>发布可饮用</Btn> }]} /></Card>
      <Card title="水质合规采样" ext={<Btn sm icon="plus" onClick={openSample} disabled={!networkRows.length}>新增采样</Btn>}><Table loading={samples.loading} rows={sampleRows.slice(0, 8)} empty={<Empty text="暂无采样记录" />} columns={[{ k: 'at', t: '采样时间', r: r => r.sampledAt ? String(r.sampledAt).slice(0, 16).replace('T', ' ') : '--' }, { k: 'colony', t: '菌落(CFU)', num: true, r: r => n(r.colonyCfu) }, { k: 'turb', t: '浊度(NTU)', num: true, r: r => n(r.turbidityNtu) }, { k: 'cod', t: '耗氧量(mg/L)', num: true, r: r => n(r.oxygenDemandMgL) }, { k: 'cl', t: '余氯(mg/L)', num: true, r: r => n(r.residualChlorineMgL) }, { k: 'status', t: '检验', r: r => tag(r.labStatus) }]} /></Card>
      <Card title="用户订阅门禁" ext={<Btn sm icon="plus" onClick={openSub} disabled={!networkRows.length}>新增计费订阅</Btn>}><Table loading={subscriptions.loading} rows={subRows.slice(0, 8)} empty={<Empty text="暂无计费订阅" />} columns={[{ k: 'no', t: '订阅号', r: r => r.subscriptionNo || '--' }, { k: 'customer', t: '用户', r: r => r.customerName || '--' }, { k: 'billing', t: '计费状态', r: r => tag(r.billingStatus) }, { k: 'status', t: '服务状态', r: r => tag(r.status) }, { k: 'reason', t: '门禁原因', r: r => r.blockedReason || '--' }]} /></Card>
    </>}
    {editing && <Modal title={editing.id ? '编辑水力模型' : '新建水力模型'} onClose={() => setEditing(null)} footer={<><Btn kind="soft" onClick={() => setEditing(null)}>取消</Btn><Btn onClick={saveModel} loading={busy}>保存</Btn></>}><Field label="厂站" req><Select value={String(editing.plantId || '')} onChange={v => setEditing({ ...editing, plantId: v })} options={plantOpts} /></Field><Field label="模型编码" req><Input value={editing.modelCode} onChange={v => setEditing({ ...editing, modelCode: v })} /></Field><Field label="模型名称" req><Input value={editing.modelName} onChange={v => setEditing({ ...editing, modelName: v })} /></Field><Field label="GIS 拓扑快照版本" req><Input value={editing.gisSnapshotVersion} onChange={v => setEditing({ ...editing, gisSnapshotVersion: v })} /></Field><Field label="引擎"><Select value={editing.engineType} onChange={v => setEditing({ ...editing, engineType: v })} options={[{ v: 'HAZEN-WILLIAMS', n: '海曾-威廉公式' }, { v: 'EPANET', n: 'EPANET' }]} /></Field><Field label="RMSE 门槛(m)"><Input type="number" value={editing.rmseLimit} onChange={v => setEditing({ ...editing, rmseLimit: Number(v) })} /></Field></Modal>}
    {sampleModal && <Modal title="新增直饮水水质采样" onClose={() => setSampleModal(null)} footer={<><Btn kind="soft" onClick={() => setSampleModal(null)}>取消</Btn><Btn kind="pri" onClick={saveSample} loading={busy}>提交采样</Btn></>}><Field label="厂站" req><Select value={String(sampleModal.plantId || '')} onChange={v => setSampleModal({ ...sampleModal, plantId: v })} options={plantOpts} /></Field><Field label="直饮水管网段" req><Select value={String(sampleModal.networkId || '')} onChange={v => setSampleModal({ ...sampleModal, networkId: v })} options={netOpts} /></Field><Field label="菌落总数(CFU/mL)" req><Input type="number" value={sampleModal.colonyCfu} onChange={v => setSampleModal({ ...sampleModal, colonyCfu: v })} /></Field><Field label="浊度(NTU)" req><Input type="number" value={sampleModal.turbidityNtu} onChange={v => setSampleModal({ ...sampleModal, turbidityNtu: v })} /></Field><Field label="耗氧量(mg/L)" req><Input type="number" value={sampleModal.oxygenDemandMgL} onChange={v => setSampleModal({ ...sampleModal, oxygenDemandMgL: v })} /></Field><Field label="余氯(mg/L)" req><Input type="number" value={sampleModal.residualChlorineMgL} onChange={v => setSampleModal({ ...sampleModal, residualChlorineMgL: v })} /></Field></Modal>}
    {subModal && <Modal title="新增直饮水计费订阅" onClose={() => setSubModal(null)} footer={<><Btn kind="soft" onClick={() => setSubModal(null)}>取消</Btn><Btn kind="pri" onClick={saveSub} loading={busy}>保存订阅</Btn></>}><Field label="厂站" req><Select value={String(subModal.plantId || '')} onChange={v => setSubModal({ ...subModal, plantId: v })} options={plantOpts} /></Field><Field label="直饮水管网段" req><Select value={String(subModal.networkId || '')} onChange={v => setSubModal({ ...subModal, networkId: v })} options={netOpts} /></Field><Field label="用户名称" req><Input value={subModal.customerName} onChange={v => setSubModal({ ...subModal, customerName: v })} /></Field><Field label="用户编码" req><Input value={subModal.customerCode} onChange={v => setSubModal({ ...subModal, customerCode: v })} /></Field><Field label="计费状态" req><Select value={subModal.billingStatus} onChange={v => setSubModal({ ...subModal, billingStatus: v })} options={[{ v: 'billing', n: '计费中' }, { v: 'paused', n: '已暂停' }]} /></Field></Modal>}
  </div>
}
