import React, { useState } from 'react'
import { biz, useLoad, Tabs, Table, Btn, Modal, Field, Input, Select, PlantSelect, toast } from './kit'

const tabs = [{ k: 'excavations', n: '开挖占道许可' }, { k: 'pressure-tests', n: '供水打压试验' }, { k: 'watertight-tests', n: '排水闭水试验' }, { k: 'gis-intakes', n: '竣工 GIS 移交' }]
const blank = { plantId: '', permitNo: '', projectName: '', roadSection: '', pipeBriefed: '', builder: '', supervisor: '', startDate: '', endDate: '', excavationId: '', testNo: '', pipeSection: '', designPressureMPa: '', testPressureMPa: '', drop10MinMPa: '', allowedLeakM3: '', measuredLeakM3: '', tester: '', testType: '打压', testId: '', segmentCode: '' }

export default function PipelineConstructOps() {
  const [tab, setTab] = useState('excavations')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(blank)
  const [busy, setBusy] = useState(false)
  const load = useLoad(() => biz.get('/t64-pipeline-ops/' + tab), [tab])
  const rows = load.data?.list || []
  const set = (key, value) => setForm(old => ({ ...old, [key]: value }))
  const open = kind => { setForm({ ...blank, startDate: new Date().toISOString().slice(0, 10), endDate: new Date().toISOString().slice(0, 10) }); setModal(kind) }
  const submit = async () => {
    if (busy) return
    setBusy(true)
    try {
      const payload = { ...form }
      ;['designPressureMPa', 'testPressureMPa', 'drop10MinMPa', 'allowedLeakM3', 'measuredLeakM3'].forEach(key => { if (payload[key] === '') delete payload[key]; else payload[key] = Number(payload[key]) })
      ;['plantId', 'excavationId', 'testId'].forEach(key => { if (payload[key] === '') delete payload[key]; else payload[key] = Number(payload[key]) })
      ;['startDate', 'endDate'].forEach(key => { if (payload[key]) payload[key] = new Date(String(payload[key]).slice(0, 10) + 'T00:00:00Z').toISOString() })
      if (modal === 'excavation') await biz.post('/t64-pipeline-ops/excavations', payload)
      if (modal === 'pressure') await biz.post('/t64-pipeline-ops/pressure-tests', payload)
      if (modal === 'watertight') await biz.post('/t64-pipeline-ops/watertight-tests', payload)
      if (modal === 'intake') await biz.post('/t64-pipeline-ops/gis-intakes', payload)
      if (modal === 'ingest') await biz.put('/t64-pipeline-ops/gis-intakes/' + form.id + '/ingest', {})
      toast.ok(modal === 'ingest' ? '竣工 GIS 已入库' : '记录已保存')
      setModal('')
      load.reload()
    } catch (e) { toast.err(e?.message || '操作未完成') } finally { setBusy(false) }
  }
  const cols = tab === 'excavations' ? [
    { k: 'permitNo', t: '许可编号' }, { k: 'projectName', t: '工程名称' }, { k: 'roadSection', t: '道路区段' }, { k: 'builder', t: '施工方' }, { k: 'status', t: '状态' },
    { k: 'op', t: '办理', r: row => row.status === '申报中' ? <Btn sm onClick={async () => { try { await biz.put('/t64-pipeline-ops/excavations/' + row.id + '/status', { status: '已批准' }); toast.ok('许可已批准'); load.reload() } catch (e) { toast.err(e?.message || '办理失败') } }}>批准</Btn> : '' },
  ] : tab === 'pressure-tests' ? [{ k: 'testNo', t: '试验编号' }, { k: 'pipeSection', t: '管段' }, { k: 'designPressureMPa', t: '设计压力（兆帕）' }, { k: 'testPressureMPa', t: '试验压力（兆帕）' }, { k: 'drop10MinMPa', t: '十分钟压降（兆帕）' }, { k: 'passed', t: '结果', r: row => row.passed ? '通过' : '未通过' }] : tab === 'watertight-tests' ? [{ k: 'testNo', t: '试验编号' }, { k: 'pipeSection', t: '管段' }, { k: 'allowedLeakM3', t: '允许渗水量（立方米）' }, { k: 'measuredLeakM3', t: '实测渗水量（立方米）' }, { k: 'passed', t: '结果', r: row => row.passed ? '通过' : '未通过' }] : [{ k: 'segmentCode', t: 'GIS 管段编码' }, { k: 'testType', t: '试验类型' }, { k: 'testId', t: '试验记录号' }, { k: 'builder', t: '施工方' }, { k: 'supervisor', t: '监理复核人' }, { k: 'status', t: '入库状态' }, { k: 'op', t: '办理', r: row => row.status === '待入库' ? <Btn sm onClick={() => { setForm({ ...blank, id: row.id, segmentCode: row.segmentCode }); setModal('ingest') }}>核验并入库</Btn> : '' }]
  const formFields = modal === 'excavation' ? <><Field label="厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field><Field label="许可编号" req><Input value={form.permitNo} onChange={v => set('permitNo', v)} /></Field><Field label="工程名称" req><Input value={form.projectName} onChange={v => set('projectName', v)} /></Field><Field label="道路区段" req><Input value={form.roadSection} onChange={v => set('roadSection', v)} /></Field><Field label="地下管线交底" req><Input value={form.pipeBriefed} onChange={v => set('pipeBriefed', v)} /></Field><Field label="施工方" req><Input value={form.builder} onChange={v => set('builder', v)} /></Field><Field label="现场监理"><Input value={form.supervisor} onChange={v => set('supervisor', v)} /></Field><Field label="开工日期" req><Input type="date" value={form.startDate} onChange={v => set('startDate', v)} /></Field><Field label="完工日期" req><Input type="date" value={form.endDate} onChange={v => set('endDate', v)} /></Field></> : modal === 'pressure' || modal === 'watertight' ? <><Field label="厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field><Field label="开挖许可记录号" req><Input type="number" value={form.excavationId} onChange={v => set('excavationId', v)} /></Field><Field label="试验编号" req><Input value={form.testNo} onChange={v => set('testNo', v)} /></Field><Field label="管段" req><Input value={form.pipeSection} onChange={v => set('pipeSection', v)} /></Field>{modal === 'pressure' ? <><Field label="设计压力（兆帕）" req><Input type="number" value={form.designPressureMPa} onChange={v => set('designPressureMPa', v)} /></Field><Field label="试验压力（兆帕）" req><Input type="number" value={form.testPressureMPa} onChange={v => set('testPressureMPa', v)} /></Field><Field label="十分钟压降（兆帕）" req><Input type="number" value={form.drop10MinMPa} onChange={v => set('drop10MinMPa', v)} /></Field></> : <><Field label="允许渗水量（立方米）" req><Input type="number" value={form.allowedLeakM3} onChange={v => set('allowedLeakM3', v)} /></Field><Field label="实测渗水量（立方米）" req><Input type="number" value={form.measuredLeakM3} onChange={v => set('measuredLeakM3', v)} /></Field></>}<Field label="试验员" req><Input value={form.tester} onChange={v => set('tester', v)} /></Field></> : modal === 'intake' ? <><Field label="厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => set('plantId', v)} /></Field><Field label="试验类型" req><Select value={form.testType} onChange={v => set('testType', v)} options={[{ v: '打压', n: '打压' }, { v: '闭水', n: '闭水' }]} /></Field><Field label="试验记录号" req><Input type="number" value={form.testId} onChange={v => set('testId', v)} /></Field><Field label="GIS 管段编码" req><Input value={form.segmentCode} onChange={v => set('segmentCode', v)} /></Field><Field label="施工方" req><Input value={form.builder} onChange={v => set('builder', v)} /></Field><Field label="监理复核人" req><Input value={form.supervisor} onChange={v => set('supervisor', v)} /></Field></> : <div className="biz-alert">系统将校验试验通过状态、厂站一致性及监理复核人后完成原子入库：{form.segmentCode}</div>
  return <><div className="biz-page-hd"><div><h2 className="biz-page-t">管网施工与竣工移交</h2><div className="biz-page-s">开挖占道审批、供水打压、排水闭水及竣工 GIS 入库门禁</div></div><Btn kind="pri" onClick={() => open(tab === 'excavations' ? 'excavation' : tab === 'pressure-tests' ? 'pressure' : tab === 'watertight-tests' ? 'watertight' : 'intake')}>新建记录</Btn></div>{load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}<Tabs items={tabs} value={tab} onChange={setTab} /><Table columns={cols} rows={rows} loading={load.loading} empty="暂无管网施工记录" />{modal && <Modal title={modal === 'ingest' ? '竣工 GIS 入库核验' : '新建管网施工记录'} onClose={() => setModal('')} footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>{modal === 'ingest' ? '确认入库' : '保存'}</Btn></>}><div className="biz-form">{formFields}</div></Modal>}</>
}
