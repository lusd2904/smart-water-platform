import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Btn, Field, Input, Select, Modal, FilterBar, fmtT, toast } from './kit'

const ROOT = '/t77-misconnect'
const statusNames = {
  待整改: '待整改', 整改中: '整改中', 已销号: '已销号', 待复检: '待复检', 已完工: '已完工',
  不合格返工: '不合格返工', 待销号: '待销号', 待交底: '待交底', 受控施工: '受控施工', 停工整改: '停工整改', 已恢复: '已恢复',
}
const showStatus = v => statusNames[v] || '其他状态'
const mixTypes = ['雨入污', '污入雨', '错接合流']
const severities = ['一般', '严重', '重大']
const list = x => x.data?.list || []
const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}格式无效`)
    return null
  }
  return n
}
const empty = () => ({
  plantId: '', pointCode: '', location: '', mixType: '雨入污', severity: '一般', sourceUnit: '',
  pointId: '', orderNo: '', planDesc: '', contractor: '',
  rectifyId: '', recheckNo: '', passed: 'true', turbidityNtu: '', codMgL: '',
  projectCode: '', projectName: '', pipeZone: '', limitMm: '30', settlementMm: '', targetId: '',
})
const tabs = [{ k: 'points', n: '混错接点位' }, { k: 'rectifies', n: '整改工单' }, { k: 'rechecks', n: '复检销号' }, { k: 'protections', n: '涉排施工保护' }]
const titles = { point: '登记混错接点位', rectify: '开立整改单', recheck: '登记复检结果', protection: '登记涉排施工项目', monitor: '登记沉降监测' }

export default function DrainMisconnectOps() {
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('points')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(empty)
  const [tick, setTick] = useState(0)
  const plants = usePlants()
  const params = plantId ? { plantId } : {}
  const points = useLoad(() => biz.get(ROOT + '/points', params), [plantId, tick])
  const rectifies = useLoad(() => biz.get(ROOT + '/rectifies', params), [plantId, tick])
  const rechecks = useLoad(() => biz.get(ROOT + '/rechecks', params), [plantId, tick])
  const protections = useLoad(() => biz.get(ROOT + '/protections', params), [plantId, tick])
  const [run, busy] = useAct()
  const ps = list(points), rs = list(rectifies), cs = list(rechecks), prs = list(protections)
  const set = patch => setForm({ ...form, ...patch })
  const close = () => setModal('')
  const refresh = () => setTick(x => x + 1)
  // 写操作先等 run 成功，再关窗并刷新；失败时保留弹窗与已填内容。
  const submit = async (fn, msg) => { if (await run(fn, msg)) { close(); refresh() } }
  const openForm = (kind, patch = {}) => { setForm({ ...empty(), plantId: plantId || String(plants[0]?.id || ''), ...patch }); setModal(kind) }
  const pointName = id => { const x = ps.find(y => y.id === id); return x ? x.pointCode : String(id) }
  const sameScope = x => String(x.plantId) === String(form.plantId)
  const pointOptions = [{ v: '', n: '请选择点位' }, ...ps.filter(x => sameScope(x) && x.status === '待整改').map(x => ({ v: String(x.id), n: x.pointCode + ' · ' + x.location }))]
  const rectifyOptions = [{ v: '', n: '请选择待复检整改单' }, ...rs.filter(x => sameScope(x) && x.status === '待复检').map(x => ({ v: String(x.id), n: x.orderNo + ' · ' + pointName(x.pointId) }))]

  const save = () => {
    if (modal !== 'monitor' && !Number(form.plantId)) return toast.err('请选择归属厂站')
    const base = { plantId: Number(form.plantId) }
    if (modal === 'point') return submit(() => biz.post(ROOT + '/points', { ...base, pointCode: form.pointCode, location: form.location, mixType: form.mixType, severity: form.severity, sourceUnit: form.sourceUnit }), '点位已登记')
    if (modal === 'rectify') return submit(() => biz.post(ROOT + '/rectifies', { ...base, pointId: Number(form.pointId), orderNo: form.orderNo, planDesc: form.planDesc, contractor: form.contractor }), '整改单已开立')
    if (modal === 'recheck') {
      const turbidityNtu = parseRequiredNum(form.turbidityNtu, '浊度（NTU）')
      if (turbidityNtu === null) return
      const codMgL = parseRequiredNum(form.codMgL, 'COD（mg/L）')
      if (codMgL === null) return
      const r = rs.find(x => x.id === Number(form.rectifyId))
      return submit(() => biz.post(ROOT + '/rechecks', { ...base, pointId: Number(r?.pointId || 0), rectifyId: Number(form.rectifyId), recheckNo: form.recheckNo, passed: form.passed === 'true', turbidityNtu, codMgL }), '复检结果已登记')
    }
    if (modal === 'protection') {
      const limitMm = parseRequiredNum(form.limitMm, '沉降限值（mm）')
      if (limitMm === null) return
      return submit(() => biz.post(ROOT + '/protections', { ...base, projectCode: form.projectCode, projectName: form.projectName, pipeZone: form.pipeZone, limitMm }), '施工项目已登记')
    }
    const settlementMm = parseRequiredNum(form.settlementMm, '最新沉降（mm）')
    if (settlementMm === null) return
    return submit(() => biz.put(ROOT + '/protections/' + form.targetId + '/monitor', { settlementMm }), '沉降监测已登记')
  }

  const pointCols = [
    { k: 'pointCode', t: '点位编号' }, { k: 'location', t: '位置' }, { k: 'mixType', t: '混错接类型' }, { k: 'severity', t: '严重程度' },
    { k: 'sourceUnit', t: '来源单位' }, { k: 'foundAt', t: '发现时间', r: x => fmtT(x.foundAt) }, { k: 'reporter', t: '上报人' },
    { k: 'status', t: '状态', r: x => showStatus(x.status) },
  ]
  const rectifyCols = [
    { k: 'orderNo', t: '整改单号' }, { k: 'pointId', t: '点位', r: x => pointName(x.pointId) }, { k: 'planDesc', t: '整改方案' }, { k: 'contractor', t: '施工单位' },
    { k: 'creator', t: '开单人' }, { k: 'finishedAt', t: '完工时间', r: x => fmtT(x.finishedAt) }, { k: 'status', t: '状态', r: x => showStatus(x.status) },
    { k: 'op', t: '办理', r: x => x.status === '整改中' && <Btn sm onClick={() => submit(() => biz.put(ROOT + '/rectifies/' + x.id + '/finish', {}), '整改已完工，待复检')}>确认完工</Btn> },
  ]
  const recheckCols = [
    { k: 'recheckNo', t: '复检单号' }, { k: 'pointId', t: '点位', r: x => pointName(x.pointId) }, { k: 'passed', t: '复检结论', r: x => (x.passed ? '合格' : '不合格') },
    { k: 'turbidityNtu', t: '浊度（NTU）', num: true }, { k: 'codMgL', t: 'COD（mg/L）', num: true }, { k: 'checkedAt', t: '检测时间', r: x => fmtT(x.checkedAt) },
    { k: 'checker', t: '检测人' }, { k: 'reviewer', t: '核销人' }, { k: 'status', t: '状态', r: x => showStatus(x.status) },
    { k: 'op', t: '办理', r: x => x.status === '待销号' && <Btn sm onClick={() => submit(() => biz.put(ROOT + '/rechecks/' + x.id + '/close', {}), '点位已销号')}>异人销号</Btn> },
  ]
  const protectionCols = [
    { k: 'projectCode', t: '项目编号' }, { k: 'projectName', t: '施工项目' }, { k: 'pipeZone', t: '涉排管段' }, { k: 'briefed', t: '保护交底', r: x => (x.briefed ? '已交底' : '未交底') },
    { k: 'settlementMm', t: '最新沉降（mm）', num: true }, { k: 'limitMm', t: '限值（mm）', num: true }, { k: 'resumeApprover', t: '复工审批人' },
    { k: 'status', t: '状态', r: x => showStatus(x.status) },
    {
      k: 'op', t: '办理', r: x => <span style={{ display: 'inline-flex', gap: 6 }}>
        {!x.briefed && <Btn sm onClick={() => submit(() => biz.put(ROOT + '/protections/' + x.id + '/brief', {}), '保护交底已记录')}>完成交底</Btn>}
        <Btn sm onClick={() => openForm('monitor', { plantId: String(x.plantId), targetId: String(x.id) })}>沉降监测</Btn>
        {x.status === '停工整改' && <Btn sm kind="pri" onClick={() => submit(() => biz.put(ROOT + '/protections/' + x.id + '/resume', {}), '已双签复工')}>双签复工</Btn>}
      </span>,
    },
  ]
  const view = { points: [pointCols, ps, '暂无混错接点位'], rectifies: [rectifyCols, rs, '暂无整改工单'], rechecks: [recheckCols, cs, '暂无复检记录'], protections: [protectionCols, prs, '暂无涉排施工项目'] }[tab]
  const addBtn = { points: ['point', '登记点位'], rectifies: ['rectify', '开立整改单'], rechecks: ['recheck', '登记复检'], protections: ['protection', '登记施工项目'] }[tab]

  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2>雨污混错接溯源与涉排施工保护</h2><p>混错接点位溯源、整改工单与异人复检销号，第三方涉排施工交底、超限停工与双签复工</p></div></div>
    <FilterBar right={<Btn kind="pri" onClick={() => openForm(addBtn[0])}>{addBtn[1]}</Btn>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </FilterBar>
    <Tabs items={tabs} value={tab} onChange={setTab} />
    <Card flush><Table rows={view[1]} columns={view[0]} empty={view[2]} /></Card>
    {modal && <Modal title={titles[modal]} onClose={close} footer={<><Btn onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}>
      <div className="biz-grid">
        {modal !== 'monitor' && <Field label="归属厂站" req><PlantSelect plants={plants} all="请选择归属厂站" value={form.plantId} onChange={v => set({ plantId: v, pointId: '', rectifyId: '' })} /></Field>}
        {modal === 'point' && <>
          <Field label="点位编号" req><Input value={form.pointCode} onChange={v => set({ pointCode: v })} /></Field>
          <Field label="点位位置" req><Input value={form.location} onChange={v => set({ location: v })} /></Field>
          <Field label="混错接类型" req><Select value={form.mixType} onChange={v => set({ mixType: v })} options={mixTypes} /></Field>
          <Field label="严重程度" req><Select value={form.severity} onChange={v => set({ severity: v })} options={severities} /></Field>
          <Field label="来源单位" req><Input value={form.sourceUnit} onChange={v => set({ sourceUnit: v })} /></Field>
        </>}
        {modal === 'rectify' && <>
          <Field label="待整改点位" req><Select value={form.pointId} onChange={v => set({ pointId: v })} options={pointOptions} /></Field>
          <Field label="整改单号" req><Input value={form.orderNo} onChange={v => set({ orderNo: v })} /></Field>
          <Field label="整改方案" req><Input value={form.planDesc} onChange={v => set({ planDesc: v })} /></Field>
          <Field label="施工单位" req><Input value={form.contractor} onChange={v => set({ contractor: v })} /></Field>
        </>}
        {modal === 'recheck' && <>
          <Field label="待复检整改单" req><Select value={form.rectifyId} onChange={v => set({ rectifyId: v })} options={rectifyOptions} /></Field>
          <Field label="复检单号" req><Input value={form.recheckNo} onChange={v => set({ recheckNo: v })} /></Field>
          <Field label="复检结论" req><Select value={form.passed} onChange={v => set({ passed: v })} options={[{ v: 'true', n: '合格' }, { v: 'false', n: '不合格' }]} /></Field>
          <Field label="浊度（NTU）" req><Input type="number" value={form.turbidityNtu} onChange={v => set({ turbidityNtu: v })} /></Field>
          <Field label="COD（mg/L）" req><Input type="number" value={form.codMgL} onChange={v => set({ codMgL: v })} /></Field>
        </>}
        {modal === 'protection' && <>
          <Field label="施工项目编号" req><Input value={form.projectCode} onChange={v => set({ projectCode: v })} /></Field>
          <Field label="施工项目名称" req><Input value={form.projectName} onChange={v => set({ projectName: v })} /></Field>
          <Field label="涉排管段" req><Input value={form.pipeZone} onChange={v => set({ pipeZone: v })} /></Field>
          <Field label="沉降限值（mm）" req><Input type="number" value={form.limitMm} onChange={v => set({ limitMm: v })} /></Field>
        </>}
        {modal === 'monitor' && <Field label="最新沉降（mm）" req><Input type="number" value={form.settlementMm} onChange={v => set({ settlementMm: v })} /></Field>}
      </div>
    </Modal>}
  </div>
}
