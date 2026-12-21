import React, { useEffect, useMemo, useState } from 'react'
import { Area, Btn, Card, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, Tabs, Tag, toast, useAct, useLoad, usePlants, biz } from './kit'

const TABS = [
  { k: 'projects', n: '海绵项目' },
  { k: 'checks', n: '径流核查' },
  { k: 'points', n: '积水点' },
  { k: 'plans', n: '一点一策' },
]
const emptyForm = { plantId: '', projectId: '', projectNo: '', zoneName: '', areaHa: '', targetControlPct: '', checkNo: '', hardAreaHa: '', greenAreaHa: '', hardCoeff: '', greenCoeff: '', pointCode: '', locationName: '', riskLevel: '中', pointId: '', planNo: '', measureDesc: '', owner: '' }
const n = v => Number(v)
const text = v => (v == null || v === '' ? '--' : String(v))

export default function SpongeFloodPointOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('projects')
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  useEffect(() => { if (!plantId && plants.length) setPlantId(String(plants[0].id)) }, [plants, plantId])
  const endpoint = tab === 'projects' ? 'projects' : tab === 'checks' ? 'runoff-checks' : tab === 'points' ? 'waterlog-points' : 'rectify-plans'
  const load = useLoad(() => biz.get('/t66-sponge-flood/' + endpoint, { plantId }), [endpoint, plantId])
  const rows = load.data?.list || []
  const projectRows = useLoad(() => biz.get('/t66-sponge-flood/projects', { plantId }), [plantId])
  const pointRows = useLoad(() => biz.get('/t66-sponge-flood/waterlog-points', { plantId }), [plantId])
  const projects = projectRows.data?.list || []
  const points = pointRows.data?.list || []
  const projectMap = useMemo(() => Object.fromEntries(projects.map(x => [x.id, x])), [projects])
  const pointMap = useMemo(() => Object.fromEntries(points.map(x => [x.id, x])), [points])
  const change = (k, v) => setForm(x => ({ ...(x || emptyForm), [k]: v }))
  const openNew = () => { setForm({ ...emptyForm, plantId: plantId || (plants[0]?.id ? String(plants[0].id) : '') }); setModal({ kind: 'new' }) }
  const openAction = (kind, row) => setModal({ kind, row, verifier: '', verifyRainMM: '', maxDepthCM: '' })
  const reload = () => { load.reload(); projectRows.reload(); pointRows.reload() }
  const save = async () => {
    if (!form) return
    const body = { ...form, plantId: n(form.plantId) }
    const path = '/' + endpoint
    if (!body.plantId) { toast.err('请选择所属厂站'); return }
    if (tab === 'checks') Object.assign(body, { projectId: n(form.projectId), hardAreaHa: n(form.hardAreaHa), greenAreaHa: n(form.greenAreaHa), hardCoeff: n(form.hardCoeff), greenCoeff: n(form.greenCoeff) })
    if (tab === 'projects') Object.assign(body, { areaHa: n(form.areaHa), targetControlPct: n(form.targetControlPct) })
    if (tab === 'plans') body.pointId = n(form.pointId)
    const result = await run(() => biz.post('/t66-sponge-flood' + path, body), '已保存')
    if (result) { setModal(null); reload() }
  }
  const action = async () => {
    if (!modal?.row) return
    const path = modal.kind === 'archive' ? '/projects/' + modal.row.id + '/archive' : '/rectify-plans/' + modal.row.id + '/close'
    const body = modal.kind === 'close' ? { verifier: modal.verifier, verifyRainMM: n(modal.verifyRainMM), maxDepthCM: n(modal.maxDepthCM) } : {}
    const result = await run(() => biz.put('/t66-sponge-flood' + path, body), modal.kind === 'archive' ? '项目已归档' : '积水点已销号')
    if (result) { setModal(null); reload() }
  }
  const columns = tab === 'projects' ? [
    { k: 'projectNo', t: '项目编号' }, { k: 'zoneName', t: '区域' }, { k: 'areaHa', t: '面积（ha）', num: true, r: row => text(row.areaHa) },
    { k: 'targetControlPct', t: '目标控制率', num: true, r: row => text(row.targetControlPct) + '%' }, { k: 'status', t: '状态', r: row => <Tag c={row.status === '已归档' ? 'green' : 'orange'}>{text(row.status)}</Tag> },
    { k: 'op', t: '操作', r: row => row.status === '建设中' ? <Btn sm kind="pri" onClick={() => openAction('archive', row)}>归档</Btn> : <span className="biz-muted">已完成</span> },
  ] : tab === 'checks' ? [
    { k: 'checkNo', t: '核查编号' }, { k: 'projectId', t: '项目', r: row => text(projectMap[row.projectId]?.projectNo) }, { k: 'compositeCoeff', t: '综合系数', num: true, r: row => text(row.compositeCoeff) },
    { k: 'actualControlPct', t: '实际控制率', num: true, r: row => text(row.actualControlPct) + '%' }, { k: 'passed', t: '结论', r: row => <Tag c={row.passed ? 'green' : 'red'}>{row.passed ? '达标' : '未达标'}</Tag> },
  ] : tab === 'points' ? [
    { k: 'pointCode', t: '点位编号' }, { k: 'locationName', t: '位置' }, { k: 'riskLevel', t: '风险等级' }, { k: 'status', t: '状态' },
  ] : [
    { k: 'planNo', t: '方案编号' }, { k: 'pointId', t: '积水点', r: row => text(pointMap[row.pointId]?.pointCode) }, { k: 'owner', t: '责任人' }, { k: 'status', t: '状态' },
    { k: 'op', t: '操作', r: row => row.status === '整改中' ? <Btn sm kind="pri" onClick={() => openAction('close', row)}>复核销号</Btn> : <span className="biz-muted">已完成</span> },
  ]
  return <div className="biz-page">
    <Card title="海绵城市与积水点闭环" sub="年径流控制率归档门禁 · 暴雨复核销号" ext={<Btn kind="pri" onClick={openNew}>新增记录</Btn>}>
      <FilterBar right={<Btn sm kind="soft" onClick={reload}>刷新</Btn>}><PlantSelect value={plantId} onChange={setPlantId} /></FilterBar>
      <Tabs items={TABS} value={tab} onChange={setTab} />
      {load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}
      {!load.error && <Table columns={columns} rows={rows} loading={load.loading} empty="暂无记录" />}
    </Card>
    {modal?.kind === 'new' && form && <Modal title={'新增' + (TABS.find(x => x.k === tab)?.n || '记录')} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <div className="biz-form">
        <Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => change('plantId', v)} /></Field>
        {tab === 'projects' && <><Field label="项目编号" req><Input value={form.projectNo} onChange={v => change('projectNo', v)} /></Field><Field label="区域名称" req><Input value={form.zoneName} onChange={v => change('zoneName', v)} /></Field><Field label="面积（ha）" req><Input type="number" value={form.areaHa} onChange={v => change('areaHa', v)} /></Field><Field label="目标控制率（%）" req><Input type="number" value={form.targetControlPct} onChange={v => change('targetControlPct', v)} /></Field></>}
        {tab === 'checks' && <><Field label="海绵项目" req><Select value={form.projectId} onChange={v => change('projectId', v)} options={projects.map(x => ({ v: String(x.id), n: x.projectNo }))} /></Field><Field label="核查编号" req><Input value={form.checkNo} onChange={v => change('checkNo', v)} /></Field><Field label="硬化面积（ha）" req><Input type="number" value={form.hardAreaHa} onChange={v => change('hardAreaHa', v)} /></Field><Field label="绿地面积（ha）" req><Input type="number" value={form.greenAreaHa} onChange={v => change('greenAreaHa', v)} /></Field><Field label="硬化径流系数" req><Input type="number" value={form.hardCoeff} onChange={v => change('hardCoeff', v)} /></Field><Field label="绿地径流系数" req><Input type="number" value={form.greenCoeff} onChange={v => change('greenCoeff', v)} /></Field></>}
        {tab === 'points' && <><Field label="点位编号" req><Input value={form.pointCode} onChange={v => change('pointCode', v)} /></Field><Field label="位置名称" req><Input value={form.locationName} onChange={v => change('locationName', v)} /></Field><Field label="风险等级" req><Select value={form.riskLevel} onChange={v => change('riskLevel', v)} options={['高', '中', '低']} /></Field></>}
        {tab === 'plans' && <><Field label="积水点" req><Select value={form.pointId} onChange={v => change('pointId', v)} options={points.map(x => ({ v: String(x.id), n: x.pointCode + ' · ' + x.locationName }))} /></Field><Field label="方案编号" req><Input value={form.planNo} onChange={v => change('planNo', v)} /></Field><Field label="整改责任人" req><Input value={form.owner} onChange={v => change('owner', v)} /></Field><Field label="措施说明" req><Area value={form.measureDesc} onChange={v => change('measureDesc', v)} /></Field></>}
      </div>
    </Modal>}
    {modal?.kind === 'archive' && <Modal title="归档海绵项目" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={action}>确认归档</Btn></>}><p>系统将校验最新径流核查达标后归档项目。</p></Modal>}
    {modal?.kind === 'close' && <Modal title="暴雨复核销号" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={action}>确认销号</Btn></>}><div className="biz-form"><Field label="复核人" req><Input value={modal.verifier} onChange={v => setModal(x => ({ ...x, verifier: v }))} /></Field><Field label="复核暴雨量（mm）" req><Input type="number" value={modal.verifyRainMM} onChange={v => setModal(x => ({ ...x, verifyRainMM: v }))} /></Field><Field label="最大积水深度（cm）" req><Input type="number" value={modal.maxDepthCM} onChange={v => setModal(x => ({ ...x, maxDepthCM: v }))} /></Field></div></Modal>}
  </div>
}
