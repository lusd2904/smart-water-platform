import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Btn, Field, Input, Area, Select, Modal, Tag, fmtT, toast } from './kit'

const API = '/t77-levee-ops'
const tabs = [{ k: 'sections', n: '险工险段台账' }, { k: 'patrols', n: '汛期巡堤查险' }, { k: 'hazards', n: '险情闭环销警' }, { k: 'materials', n: '抢险物料调运' }]
const labels = { sections: '河湖堤防险工险段台账', patrols: '汛期巡堤查险记录', hazards: '险情处置与异人复核销警', materials: '防汛抢险物料库存' }
const stateName = { 正常: '正常', 红色预警: '红色预警', 抢险中: '抢险中', 处置中: '处置中', 待复核销警: '待复核销警', 已销警: '已销警', 充足: '充足', 紧缺: '紧缺', 告急: '告急' }
const stateColor = { 正常: 'green', 红色预警: 'red', 抢险中: 'orange', 处置中: 'orange', 待复核销警: 'blue', 已销警: 'green', 充足: 'green', 紧缺: 'orange', 告急: 'red' }
const sevColor = { 黄警: 'orange', 橙警: 'orange', 红警: 'red' }
const riskLevels = ['一般', '重点', '极高']
const defects = ['无异常', '渗漏', '管涌', '滑坡', '漫溢']
const show = v => (v == null || v === '' ? '—' : v)
const stateTag = s => <Tag c={stateColor[s] || 'gray'}>{stateName[s] || '其他状态'}</Tag>
const qtyText = v => (v == null || v === '' || isNaN(v) ? '—' : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 2 }))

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

const blank = (tab, plantId) => {
  const base = { plantId: plantId ? Number(plantId) : '' }
  if (tab === 'sections') return { ...base, sectionCode: '', riverName: '', stakeRange: '', riskLevel: '重点', crestElevM: '', warnLevelM: '' }
  if (tab === 'patrols') return { ...base, sectionId: '', patrolNo: '', waterLevelM: '', defectType: '无异常', note: '' }
  return { ...base, itemCode: '', itemName: '', unit: '', stockQty: '', minReserveQty: '' }
}
const buildPayload = (tab, f) => {
  if (!Number(f.plantId)) {
    toast.err('请选择归属厂站')
    return null
  }
  const out = { ...f, plantId: Number(f.plantId) }
  if (tab === 'sections') {
    const crestElevM = parseRequiredNum(f.crestElevM, '堤顶高程(m)')
    if (crestElevM === null) return null
    const warnLevelM = parseRequiredNum(f.warnLevelM, '警戒水位(m)')
    if (warnLevelM === null) return null
    out.crestElevM = crestElevM
    out.warnLevelM = warnLevelM
  }
  if (tab === 'patrols') {
    if (!Number(f.sectionId)) {
      toast.err('请选择巡查堤段')
      return null
    }
    const waterLevelM = parseRequiredNum(f.waterLevelM, '当前水位(m)')
    if (waterLevelM === null) return null
    out.sectionId = Number(f.sectionId)
    out.waterLevelM = waterLevelM
  }
  if (tab === 'materials') {
    const stockQty = parseRequiredNum(f.stockQty, '当前库存')
    if (stockQty === null) return null
    const minReserveQty = parseRequiredNum(f.minReserveQty, '最低储备量')
    if (minReserveQty === null) return null
    out.stockQty = stockQty
    out.minReserveQty = minReserveQty
  }
  return out
}

export default function LeveeFloodPatrolOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('sections')
  const [form, setForm] = useState(null)
  const [submitting, setSubmitting] = useState(null)
  const [measure, setMeasure] = useState('')
  const [moving, setMoving] = useState(null)
  const [moveQty, setMoveQty] = useState('')
  const [dispatchNo, setDispatchNo] = useState('')
  const [run, busy] = useAct()
  const params = plantId ? { plantId } : {}
  const sec = useLoad(() => biz.get(API + '/sections', params), [plantId])
  const pat = useLoad(() => biz.get(API + '/patrols', params), [plantId])
  const haz = useLoad(() => biz.get(API + '/hazards', params), [plantId])
  const mat = useLoad(() => biz.get(API + '/materials', params), [plantId])
  const rows = { sections: sec.data?.list || [], patrols: pat.data?.list || [], hazards: haz.data?.list || [], materials: mat.data?.list || [] }
  const reload = () => { sec.reload(); pat.reload(); haz.reload(); mat.reload() }
  const sectionName = id => { const s = rows.sections.find(x => x.id === id); return s ? s.sectionCode : '#' + id }
  const sectionOptions = rows.sections.filter(s => form && Number(form.plantId) === s.plantId).map(s => ({ v: String(s.id), n: String(s.sectionCode) + ' · ' + String(s.riverName) }))

  const save = async () => {
    const body = buildPayload(tab, form)
    if (!body) return
    if (await run(() => biz.post(API + '/' + tab, body), tab === 'patrols' ? '巡查记录已提交，超警/险情将自动生成险情单' : '记录已提交')) { setForm(null); reload() }
  }
  const submitHazard = async () => {
    if (await run(() => biz.put(API + '/hazards/' + submitting.id + '/submit', { measureDesc: measure }), '险情已提交复核')) { setSubmitting(null); setMeasure(''); reload() }
  }
  const closeHazard = async r => { if (await run(() => biz.put(API + '/hazards/' + r.id + '/close', {}), '险情已异人复核销警')) reload() }
  const doMove = async () => {
    const qty = parseRequiredNum(moveQty, moving.kind === 'dispatch' ? '调运数量' : '补库数量')
    if (qty === null) return
    if (moving.kind === 'dispatch' && !String(dispatchNo || '').trim()) {
      toast.err('请填写调运单号')
      return
    }
    const path = API + '/materials/' + moving.row.id + '/' + moving.kind
    const body = moving.kind === 'dispatch' ? { qty, dispatchNo: String(dispatchNo).trim() } : { qty }
    if (await run(() => biz.put(path, body), moving.kind === 'dispatch' ? '物料已调运' : '物料已补库')) { setMoving(null); setMoveQty(''); setDispatchNo(''); reload() }
  }
  const set = (key, v) => setForm(x => ({ ...x, [key]: v }))
  const text = (key, label, req = true) => <Field label={label} req={req}><Input value={form[key]} onChange={v => set(key, v)} /></Field>
  const num = (key, label) => <Field label={label} req><Input type="number" step="0.01" value={form[key]} onChange={v => set(key, v)} /></Field>
  const pick = (key, label, options) => <Field label={label} req><Select value={form[key]} onChange={v => set(key, v)} options={options} /></Field>

  const cols = {
    sections: [
      { k: 'sectionCode', t: '堤段编号', r: r => show(r.sectionCode) }, { k: 'riverName', t: '河流', r: r => show(r.riverName) }, { k: 'stakeRange', t: '桩号范围', r: r => show(r.stakeRange) },
      { k: 'riskLevel', t: '险段等级', r: r => show(r.riskLevel) }, { k: 'crestElevM', t: '堤顶高程(m)', num: true, r: r => qtyText(r.crestElevM) }, { k: 'warnLevelM', t: '警戒水位(m)', num: true, r: r => qtyText(r.warnLevelM) },
      { k: 'status', t: '状态', r: r => stateTag(r.status) },
    ],
    patrols: [
      { k: 'patrolNo', t: '巡查编号', r: r => show(r.patrolNo) }, { k: 'sectionId', t: '堤段', r: r => sectionName(r.sectionId) }, { k: 'waterLevelM', t: '水位(m)', num: true, r: r => qtyText(r.waterLevelM) },
      { k: 'defectType', t: '险情类型', r: r => show(r.defectType) }, { k: 'patroller', t: '巡查人', r: r => show(r.patroller) }, { k: 'patrolledAt', t: '巡查时间', r: r => fmtT(r.patrolledAt) },
      { k: 'alertTriggered', t: '告警', r: r => (r.alertTriggered ? <Tag c="red">已触发红警</Tag> : <Tag c="green">无告警</Tag>) },
    ],
    hazards: [
      { k: 'hazardNo', t: '险情单号', r: r => show(r.hazardNo) }, { k: 'sectionId', t: '堤段', r: r => sectionName(r.sectionId) }, { k: 'defectType', t: '险情类型', r: r => show(r.defectType) },
      { k: 'severity', t: '等级', r: r => <Tag c={sevColor[r.severity] || 'gray'}>{show(r.severity)}</Tag> }, { k: 'measureDesc', t: '处置措施', r: r => show(r.measureDesc) },
      { k: 'creator', t: '创建人', r: r => show(r.creator) }, { k: 'reviewer', t: '复核人', r: r => show(r.reviewer) }, { k: 'status', t: '状态', r: r => stateTag(r.status) },
      { k: 'op', t: '办理', r: r => r.status === '处置中' ? <Btn sm onClick={() => { setSubmitting(r); setMeasure(r.measureDesc || '') }}>提交复核</Btn> : r.status === '待复核销警' ? <Btn sm kind="pri" disabled={busy} onClick={() => closeHazard(r)}>异人复核销警</Btn> : null },
    ],
    materials: [
      { k: 'itemCode', t: '物料编号', r: r => show(r.itemCode) }, { k: 'itemName', t: '物料名称', r: r => show(r.itemName) }, { k: 'unit', t: '单位', r: r => show(r.unit) },
      { k: 'stockQty', t: '库存', num: true, r: r => qtyText(r.stockQty) }, { k: 'minReserveQty', t: '最低储备', num: true, r: r => qtyText(r.minReserveQty) },
      { k: 'lastDispatchNo', t: '最近调运单', r: r => show(r.lastDispatchNo) }, { k: 'updatedBy', t: '经办人', r: r => show(r.updatedBy) }, { k: 'status', t: '状态', r: r => stateTag(r.status) },
      { k: 'op', t: '办理', r: r => <><Btn sm kind="pri" onClick={() => { setMoving({ kind: 'dispatch', row: r }); setMoveQty(''); setDispatchNo('') }}>调运</Btn> <Btn sm onClick={() => { setMoving({ kind: 'restock', row: r }); setMoveQty('') }}>补库</Btn></> },
    ],
  }
  const loading = [sec, pat, haz, mat].some(x => x.loading)
  const canAdd = tab !== 'hazards'

  return <div className="biz-page">
    <h2 className="biz-page-t">河湖堤防巡查报险与抢险物料调运</h2>
    <p className="biz-muted">险工险段台账 · 汛期巡堤超警自动红警 · 抢险物料原子调运防超发 · 险情异人复核销警</p>
    <div className="biz-bar"><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></div>
    <Tabs items={tabs} value={tab} onChange={setTab} />
    <Card title={labels[tab]} ext={canAdd && <Btn kind="pri" onClick={() => setForm(blank(tab, plantId || plants[0]?.id))}>新增记录</Btn>}>
      <Table columns={cols[tab]} rows={rows[tab]} empty="暂无记录" loading={loading} />
    </Card>
    {form && <Modal title={'新增' + labels[tab]} onClose={() => !busy && setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}>
      <div className="biz-grid">
        <Field label="所属厂站" req><PlantSelect plants={plants} all="请选择归属厂站" value={form.plantId ? String(form.plantId) : ''} onChange={v => setForm(x => ({ ...x, plantId: v ? Number(v) : '', sectionId: '' }))} /></Field>
        {tab === 'sections' && <>
          {text('sectionCode', '堤段编号')}{text('riverName', '河流名称')}{text('stakeRange', '桩号范围')}{pick('riskLevel', '险段等级', riskLevels)}{num('crestElevM', '堤顶高程(m)')}{num('warnLevelM', '警戒水位(m)')}
        </>}
        {tab === 'patrols' && <>
          {pick('sectionId', '巡查堤段', [{ v: '', n: '请选择堤段' }, ...sectionOptions])}{text('patrolNo', '巡查编号')}{num('waterLevelM', '当前水位(m)')}{pick('defectType', '险情类型', defects)}
          <Field label="巡查说明"><Area value={form.note} onChange={v => set('note', v)} /></Field>
        </>}
        {tab === 'materials' && <>
          {text('itemCode', '物料编号')}{text('itemName', '物料名称')}{text('unit', '计量单位')}{num('stockQty', '当前库存')}{num('minReserveQty', '最低储备量')}
        </>}
      </div>
    </Modal>}
    {submitting && <Modal title="险情提交复核" onClose={() => !busy && setSubmitting(null)} footer={<><Btn onClick={() => setSubmitting(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitHazard}>提交复核</Btn></>}>
      <Field label="处置措施与结果"><Area value={measure} onChange={setMeasure} /></Field>
    </Modal>}
    {moving && <Modal title={(moving.kind === 'dispatch' ? '物料调运：' : '物料补库：') + moving.row.itemName} onClose={() => !busy && setMoving(null)} footer={<><Btn onClick={() => setMoving(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={doMove}>确认</Btn></>}>
      <div className="biz-grid">
        <Field label={'数量（' + (moving.row.unit || '') + '）'} req><Input type="number" step="0.01" value={moveQty} onChange={setMoveQty} /></Field>
        {moving.kind === 'dispatch' && <Field label="调运单号" req><Input value={dispatchNo} onChange={setDispatchNo} /></Field>}
      </div>
    </Modal>}
  </div>
}
