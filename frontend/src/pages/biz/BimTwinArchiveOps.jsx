import React, { useState } from 'react'
import { Area, Btn, Card, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, Tabs, Tag, useAct, useLoad, usePlants, biz } from './kit'

const base = '/t74-bim-twin'
const tabs = [{ k: 'models', n: '竣工模型台账' }, { k: 'checks', n: '移交质检' }, { k: 'asset-links', n: '构件资产挂接' }, { k: 'releases', n: '升版发布归档' }]
const blank = { plantId: '', modelId: '', modelCode: '', versionTag: '', modelName: '', discipline: '水厂构筑物', formatSpec: 'IFC4', fileDigest: '', checkNo: '', geometryScore: '', attributeScore: '', codingScore: '', remark: '', elementCode: '', assetCode: '', assetType: '设备', releaseNo: '', changeNote: '' }
const statusText = { 草稿: '草稿', 已发布: '已发布', 已归档: '已归档', 待复核: '待复核', 已生效: '已生效', 待批准: '待批准' }
const state = v => statusText[v] || '其他状态'
const dt = v => v ? String(v).replace('T', ' ').slice(0, 19) : '—'

export default function BimTwinArchiveOps() {
  const [tab, setTab] = useState('models'), [plantId, setPlantId] = useState(''), [form, setForm] = useState(null)
  const plants = usePlants(), [run, busy] = useAct()
  const st = useLoad(() => biz.get(base + '/' + tab, plantId ? { plantId } : {}), [tab, plantId])
  const modelSt = useLoad(() => biz.get(base + '/models', plantId ? { plantId } : {}), [plantId])
  const rows = st.data?.list || [], models = modelSt.data?.list || []
  const put = (k, v) => setForm(f => ({ ...f, [k]: v, ...(k === 'plantId' ? { modelId: '' } : {}) }))
  const create = () => { const pid = plantId || String(plants[0]?.id || ''); const m = models.find(x => String(x.plantId) === pid); setForm({ ...blank, plantId: pid, modelId: m ? String(m.id) : '' }) }
  const save = async () => {
    if (!form) return
    const body = { ...form, plantId: Number(form.plantId), modelId: Number(form.modelId || 0) }
    for (const k of ['geometryScore', 'attributeScore', 'codingScore']) body[k] = Number(form[k] || 0)
    const ok = await run(() => biz.post(base + '/' + tab, body), '保存成功')
    if (ok) { setForm(null); st.reload(); modelSt.reload() }
  }
  const action = async r => {
    const path = tab === 'asset-links' ? 'asset-links/' + r.id + '/review' : 'releases/' + r.id + '/approve'
    const ok = await run(() => biz.put(base + '/' + path, {}), '操作成功')
    if (ok) { st.reload(); modelSt.reload() }
  }
  const cols = {
    models: [{ k: 'modelCode', t: '模型编号' }, { k: 'versionTag', t: '版本' }, { k: 'modelName', t: '模型名称' }, { k: 'discipline', t: '专业' }, { k: 'formatSpec', t: '格式' }, { k: 'creator', t: '创建人' }, { k: 'status', t: '状态', r: r => <Tag>{state(r.status)}</Tag> }, { k: 'publishedAt', t: '发布时间', r: r => dt(r.publishedAt) }],
    checks: [{ k: 'checkNo', t: '质检单号' }, { k: 'modelId', t: '模型ID', num: true }, { k: 'geometryScore', t: '几何', num: true }, { k: 'attributeScore', t: '属性', num: true }, { k: 'codingScore', t: '编码', num: true }, { k: 'totalScore', t: '综合评分', num: true }, { k: 'passed', t: '门禁', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '通过' : '未通过'}</Tag> }, { k: 'checker', t: '质检人' }, { k: 'checkedAt', t: '质检时间', r: r => dt(r.checkedAt) }],
    'asset-links': [{ k: 'elementCode', t: '构件编码' }, { k: 'assetCode', t: '资产编码' }, { k: 'assetType', t: '资产类型' }, { k: 'creator', t: '创建人' }, { k: 'reviewer', t: '复核人' }, { k: 'status', t: '状态', r: r => <>{state(r.status)} {r.status === '待复核' && <Btn sm kind="pri" onClick={() => action(r)}>复核生效</Btn>}</> }, { k: 'reviewedAt', t: '复核时间', r: r => dt(r.reviewedAt) }],
    releases: [{ k: 'releaseNo', t: '发布单号' }, { k: 'modelId', t: '模型ID', num: true }, { k: 'changeNote', t: '变更说明' }, { k: 'proposer', t: '申请人' }, { k: 'approver', t: '批准人' }, { k: 'status', t: '状态', r: r => <>{state(r.status)} {r.status === '待批准' && <Btn sm kind="pri" onClick={() => action(r)}>批准发布</Btn>}</> }, { k: 'approvedAt', t: '批准时间', r: r => dt(r.approvedAt) }],
  }[tab]
  const titles = { models: '新建竣工模型', checks: '录入移交质检', 'asset-links': '新建构件挂接', releases: '申请模型升版发布' }
  return <div className="biz-page"><div className="biz-page-hd"><div><h2 className="biz-page-t">BIM/CIM 竣工模型台账与升版归档</h2><div className="biz-page-s">移交评分门禁、构件资产挂接复核与异人批准发布</div></div></div><Card><Tabs items={tabs} value={tab} onChange={setTab}/><FilterBar right={<><Btn onClick={() => { st.reload(); modelSt.reload() }}>刷新</Btn><Btn kind="pri" onClick={create}>+ 新建</Btn></>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId}/></FilterBar>{st.error && <div className="biz-alert biz-err">{st.error}</div>}<Table columns={cols} rows={rows} loading={st.loading} empty="暂无记录"/></Card>
  {form && <Modal title={titles[tab]} onClose={() => setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}><div className="biz-form-grid"><Field label="所属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => put('plantId', v)}/></Field>{tab !== 'models' && <Field label="竣工模型" req><Select value={form.modelId} onChange={v => put('modelId', v)} all="请选择模型" options={models.filter(m => String(m.plantId) === form.plantId).map(m => ({ v: String(m.id), n: m.modelCode + ' · ' + m.versionTag + ' · ' + state(m.status) }))}/></Field>}
  {tab === 'models' && <><Field label="模型编号" req><Input value={form.modelCode} onChange={v => put('modelCode', v)}/></Field><Field label="版本标识" req><Input value={form.versionTag} onChange={v => put('versionTag', v)}/></Field><Field label="模型名称" req><Input value={form.modelName} onChange={v => put('modelName', v)}/></Field><Field label="专业"><Select value={form.discipline} onChange={v => put('discipline', v)} options={['水厂构筑物','管网廊道','电气自控','综合CIM']}/></Field><Field label="模型格式"><Select value={form.formatSpec} onChange={v => put('formatSpec', v)} options={['IFC4','3DTiles','Revit']}/></Field><Field label="文件摘要"><Input value={form.fileDigest} onChange={v => put('fileDigest', v)}/></Field></>}
  {tab === 'checks' && <><Field label="质检单号" req><Input value={form.checkNo} onChange={v => put('checkNo', v)}/></Field>{[['geometryScore','几何质量分'],['attributeScore','属性完整分'],['codingScore','编码规范分']].map(([k,n]) => <Field key={k} label={n} req><Input type="number" value={form[k]} onChange={v => put(k,v)}/></Field>)}<Field label="质检备注" full><Area value={form.remark} onChange={v => put('remark', v)} rows={3}/></Field></>}
  {tab === 'asset-links' && <><Field label="构件编码" req><Input value={form.elementCode} onChange={v => put('elementCode', v)}/></Field><Field label="资产编码" req><Input value={form.assetCode} onChange={v => put('assetCode', v)}/></Field><Field label="资产类型"><Select value={form.assetType} onChange={v => put('assetType', v)} options={['设备','管段','仪表','阀门']}/></Field></>}
  {tab === 'releases' && <><Field label="升版单号" req><Input value={form.releaseNo} onChange={v => put('releaseNo', v)}/></Field><Field label="变更说明" full req><Area value={form.changeNote} onChange={v => put('changeNote', v)} rows={4}/></Field></>}</div></Modal>}</div>
}
