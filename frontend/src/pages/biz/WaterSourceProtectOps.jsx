import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const TABS = { zones: '保护区台账', patrols: '涉违巡查整改', pollutions: '污染应急处置', samples: '溯源复检' }
const STATUS = { '正常取水': ['green', '正常取水'], '应急停水/切换备源': ['red', '应急停水/切换备源'], '整改中': ['orange', '整改中'], '待核查': ['purple', '待核查'], '已销号': ['green', '已销号'], '处置中': ['red', '处置中'], '已解封': ['green', '已解封'], '高': ['red', '高风险'], '中': ['orange', '中风险'], '低': ['green', '低风险'] }
const show = v => v == null || v === '' ? '--' : String(v)
const statusTag = v => { const [color, label] = STATUS[v] || ['gray', show(v)]; return <Tag c={color}>{label}</Tag> }

export default function WaterSourceProtectOps() {
  const [tab, setTab] = useState('zones')
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const [action, setAction] = useState(null)
  const plants = usePlants()
  const [run, busy] = useAct()
  const st = useLoad(() => biz.get('/t63-source-protect/' + tab, { plantId }), [tab, plantId])
  const rows = st.data?.list || []
  const put = (key, value) => setForm(f => ({ ...f, [key]: value }))
  const save = () => {
    if (!form?.plantId) { toast.err('请选择厂站'); return }
    const body = { ...form, plantId: Number(form.plantId) }
    for (const key of ['areaMu', 'measuredVal', 'limitVal', 'flowM3h', 'zoneId', 'incidentId']) {
      if (body[key] === '' || body[key] == null) delete body[key]
      else {
        body[key] = Number(body[key])
        if (!Number.isFinite(body[key])) { toast.err('数值格式无效'); return }
      }
    }
    run(async () => { await biz.post('/t63-source-protect/' + tab, body); setForm(null); st.reload() }, '保存成功')
  }
  const submitAction = () => run(async () => {
    const close = action.kind === 'close'
    const path = '/t63-source-protect/' + (close ? 'patrols' : 'pollutions') + '/' + action.row.id + '/' + (close ? 'close' : 'release')
    await biz.put(path, close ? { enforceOrderNo: action.enforceOrderNo, verifyConclusion: action.verifyConclusion } : { releasedBy: action.releasedBy })
    setAction(null); st.reload()
  }, action.kind === 'close' ? '巡查问题已销号' : '污染事件已解封')
  const openNew = () => setForm({ plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''), ...(tab === 'zones' ? { level: '二级', intakeStatus: '正常取水' } : tab === 'pollutions' ? { riskLevel: '中', chemical: '活性炭' } : {}) })
  const columns = tab === 'zones' ? [
    { k: 'name', t: '保护区名称', r: r => show(r.name) }, { k: 'level', t: '级别', r: r => show(r.level) },
    { k: 'plantId', t: '厂站', r: r => plants.find(p => p.id === r.plantId)?.name || '--' }, { k: 'intakeStatus', t: '取水状态', r: r => statusTag(r.intakeStatus) }, { k: 'areaMu', t: '面积（亩）', num: true, r: r => show(r.areaMu) },
  ] : tab === 'patrols' ? [
    { k: 'issueNo', t: '巡查编号', r: r => show(r.issueNo) }, { k: 'finding', t: '发现问题', r: r => show(r.finding) }, { k: 'violation', t: '违法情形', r: r => r.violation ? '是' : '否' }, { k: 'status', t: '状态', r: r => statusTag(r.status) },
    { k: 'op', t: '操作', r: r => r.status === '已销号' ? '已销号' : <Btn sm onClick={() => setAction({ kind: 'close', row: r, enforceOrderNo: '', verifyConclusion: '' })}>销号</Btn> },
  ] : tab === 'pollutions' ? [
    { k: 'incidentNo', t: '事件编号', r: r => show(r.incidentNo) }, { k: 'pollutant', t: '污染物', r: r => show(r.pollutant) }, { k: 'measuredVal', t: '实测值', num: true, r: r => show(r.measuredVal) }, { k: 'exceedRatio', t: '超标倍数', num: true, r: r => show(r.exceedRatio) }, { k: 'suggestedDoseKgH', t: '建议投加（kg/h）', num: true, r: r => show(r.suggestedDoseKgH) }, { k: 'riskLevel', t: '风险', r: r => statusTag(r.riskLevel) }, { k: 'status', t: '状态', r: r => statusTag(r.status) }, { k: 'op', t: '操作', r: r => r.status === '已解封' ? '已解封' : <Btn sm onClick={() => setAction({ kind: 'release', row: r, releasedBy: '' })}>解封</Btn> },
  ] : [
    { k: 'sampleNo', t: '样品编号', r: r => show(r.sampleNo) }, { k: 'tester', t: '化验员', r: r => show(r.tester) }, { k: 'measuredVal', t: '实测值', num: true, r: r => show(r.measuredVal) }, { k: 'passed', t: '复检结论', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '复检合格' : '复检未合格'}</Tag> },
  ]
  return <>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">水源地保护与污染应急</h2><div className="biz-page-s">保护区巡查、污染处置、双人复检与取水恢复闭环</div></div></div>
    <div className="biz-stats"><Stat k="当前记录" v={st.loading ? '--' : rows.length} unit="条" tone="blue" /><Stat k="待处置事件" v={st.loading ? '--' : rows.filter(r => ['整改中', '待核查', '处置中'].includes(r.status)).length} unit="条" tone="orange" /><Stat k="高风险预警" v={st.loading ? '--' : rows.filter(r => r.riskLevel === '高').length} unit="条" tone="red" /></div>
    <Tabs value={tab} onChange={setTab} items={Object.entries(TABS).map(([k, n]) => ({ k, n }))} />
    <FilterBar right={<><Btn onClick={st.reload}>刷新</Btn><Btn kind="pri" onClick={openNew}>新增记录</Btn></>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
    <Card title={TABS[tab]}>{st.error && <div className="biz-alert biz-err">{st.error}</div>}<Table loading={st.loading} rows={rows} empty="当前范围暂无记录" columns={columns} /></Card>
    {form && <Modal title={'新增' + TABS[tab]} onClose={() => !busy && setForm(null)} footer={<><Btn disabled={busy} onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={String(form.plantId || '')} onChange={v => put('plantId', v)} /></Field>
      {tab === 'zones' && <><Field label="保护区名称" req><Input value={form.name || ''} onChange={v => put('name', v)} /></Field><Field label="保护级别"><Select value={form.level || ''} onChange={v => put('level', v)} options={[{ v: '一级', n: '一级' }, { v: '二级', n: '二级' }, { v: '准保护区', n: '准保护区' }]} /></Field><Field label="面积（亩）"><Input type="number" value={form.areaMu ?? ''} onChange={v => put('areaMu', v)} /></Field><Field label="取水状态"><Select value={form.intakeStatus || ''} onChange={v => put('intakeStatus', v)} options={[{ v: '正常取水', n: '正常取水' }, { v: '应急停水/切换备源', n: '应急停水/切换备源' }]} /></Field></>}
      {tab === 'patrols' && <><Field label="保护区编号"><Input type="number" value={form.zoneId ?? ''} onChange={v => put('zoneId', v)} /></Field><Field label="巡查编号"><Input value={form.issueNo || ''} onChange={v => put('issueNo', v)} /></Field><Field label="发现问题"><Area value={form.finding || ''} onChange={v => put('finding', v)} /></Field><Field label="存在违法情形"><Select value={form.violation ? '是' : '否'} onChange={v => put('violation', v === '是')} options={[{ v: '是', n: '是' }, { v: '否', n: '否' }]} /></Field><Field label="整改措施"><Area value={form.rectification || ''} onChange={v => put('rectification', v)} /></Field></>}
      {tab === 'pollutions' && <><Field label="保护区编号"><Input type="number" value={form.zoneId ?? ''} onChange={v => put('zoneId', v)} /></Field><Field label="事件编号"><Input value={form.incidentNo || ''} onChange={v => put('incidentNo', v)} /></Field><Field label="污染物"><Input value={form.pollutant || ''} onChange={v => put('pollutant', v)} /></Field><Field label="实测值"><Input type="number" value={form.measuredVal ?? ''} onChange={v => put('measuredVal', v)} /></Field><Field label="限值"><Input type="number" value={form.limitVal ?? ''} onChange={v => put('limitVal', v)} /></Field><Field label="流量（立方米/小时）"><Input type="number" value={form.flowM3h ?? ''} onChange={v => put('flowM3h', v)} /></Field><Field label="药剂"><Select value={form.chemical || ''} onChange={v => put('chemical', v)} options={[{ v: '活性炭', n: '活性炭' }, { v: '高锰酸钾', n: '高锰酸钾' }, { v: '聚合氯化铝', n: '聚合氯化铝' }]} /></Field><Field label="风险等级"><Select value={form.riskLevel || ''} onChange={v => put('riskLevel', v)} options={[{ v: '高', n: '高' }, { v: '中', n: '中' }, { v: '低', n: '低' }]} /></Field><Field label="报告人"><Input value={form.reportedBy || ''} onChange={v => put('reportedBy', v)} /></Field></>}
      {tab === 'samples' && <><Field label="事件编号"><Input type="number" value={form.incidentId ?? ''} onChange={v => put('incidentId', v)} /></Field><Field label="样品编号"><Input value={form.sampleNo || ''} onChange={v => put('sampleNo', v)} /></Field><Field label="化验员"><Input value={form.tester || ''} onChange={v => put('tester', v)} /></Field><Field label="实测值"><Input type="number" value={form.measuredVal ?? ''} onChange={v => put('measuredVal', v)} /></Field><Field label="限值"><Input type="number" value={form.limitVal ?? ''} onChange={v => put('limitVal', v)} /></Field></>}
    </Modal>}
    {action && <Modal title={action.kind === 'close' ? '巡查整改销号' : '污染事件解封'} onClose={() => !busy && setAction(null)} footer={<><Btn disabled={busy} onClick={() => setAction(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitAction}>确认办理</Btn></>}>
      {action.kind === 'close' ? <><Field label="执法单号"><Input value={action.enforceOrderNo} onChange={v => setAction(a => ({ ...a, enforceOrderNo: v }))} /></Field><Field label="现场核查结论"><Area value={action.verifyConclusion} onChange={v => setAction(a => ({ ...a, verifyConclusion: v }))} /></Field></> : <Field label="解封负责人"><Input value={action.releasedBy} onChange={v => setAction(a => ({ ...a, releasedBy: v }))} /></Field>}
    </Modal>}
  </>
}
