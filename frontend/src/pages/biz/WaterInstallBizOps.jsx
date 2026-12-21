import React, { useState } from 'react'
import { biz, useLoad, usePlants, Table, Tabs, Input, PlantSelect, Modal, Btn, Field, Area, Select, toast } from './kit'

const BASE = '/t74-water-install'
const TABS = [{ k: 'applications', n: '报装受理' }, { k: 'surveys', n: '现场勘察' }, { k: 'acceptances', n: '双门禁验收' }, { k: 'fee-exempts', n: '三零减免' }]
const STATUS = { '待勘察': '待勘察', '设计施工中': '设计施工中', '已通水归档': '已通水归档', '已撤单': '已撤单', '待审核': '待审核', '已通过': '已通过', '待验收': '待验收', '已通水': '已通水', '待核销': '待核销', '已核销': '已核销' }
const blank = { plantId: '', appNo: '', applicantName: '', userType: '居民', caliberDn: '25', address: '' }
export default function WaterInstallBizOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('applications'), [plantId, setPlantId] = useState(''), [modal, setModal] = useState(null), [form, setForm] = useState(blank), [tick, setTick] = useState(0)
  const load = useLoad(() => biz.get(BASE + '/' + tab, { plantId }), [tab, plantId, tick])
  const appLoad = useLoad(() => biz.get(BASE + '/applications', { plantId: plantId || undefined }), [plantId, tick])
  const applications = appLoad.data?.list || []
  const rows = load.data?.list || []
  const change = (k, v) => setForm(x => ({ ...x, [k]: v }))
  const save = async () => {
    const body = { ...form }
    for (const k of ['plantId', 'appId']) if (body[k] !== undefined) body[k] = Number(body[k])
    for (const k of ['caliberDn', 'pipeLengthM', 'pressureMpa', 'flushTurbidityNtu', 'outerLineYuan']) if (body[k] !== undefined && body[k] !== '') body[k] = Number(body[k])
    const result = await biz.post(BASE + '/' + tab, body)
    if (result) { setModal(null); setTick(x => x + 1); toast.ok('记录已保存') }
  }
  const operate = async () => {
    const suffix = tab === 'surveys' ? 'approve' : tab === 'acceptances' ? 'accept' : 'review'
    const result = await biz.put(BASE + '/' + tab + '/' + modal.row.id + '/' + suffix, {})
    if (result) { setModal(null); setTick(x => x + 1); toast.ok('办理完成') }
  }
  const create = () => {
    const p = plantId || (plants[0]?.id ? String(plants[0].id) : '')
    const initial = tab === 'applications' ? { ...blank, plantId: p } : tab === 'surveys' ? { plantId: p, appId: '', surveyNo: '', pipeLengthM: '0', planSummary: '' } : tab === 'acceptances' ? { plantId: p, appId: '', acceptNo: '', pressureMpa: '0.6', flushTurbidityNtu: '1.0', meterNo: '' } : { plantId: p, appId: '', exemptNo: '', outerLineYuan: '0', reason: '' }
    setForm(initial); setModal({ kind: '新增' })
  }
  const columns = tab === 'applications' ? [{ k: 'appNo', t: '报装编号' }, { k: 'applicantName', t: '申请人' }, { k: 'userType', t: '用户类型' }, { k: 'caliberDn', t: '口径 DN', num: true }, { k: 'address', t: '地址' }, { k: 'status', t: '状态', r: row => STATUS[row.status] || '其他状态' }] : tab === 'surveys' ? [{ k: 'surveyNo', t: '勘察单号' }, { k: 'appId', t: '申请 ID' }, { k: 'pipeLengthM', t: '管长（米）', num: true }, { k: 'surveyor', t: '勘察人' }, { k: 'status', t: '状态', r: row => STATUS[row.status] || '其他状态' }, { k: 'op', t: '办理', r: row => row.status === '待审核' && <Btn sm onClick={() => setModal({ kind: '审核', row })}>异人审核</Btn> }] : tab === 'acceptances' ? [{ k: 'acceptNo', t: '验收单号' }, { k: 'appId', t: '申请 ID' }, { k: 'pressureMpa', t: '试压（MPa）', num: true }, { k: 'flushTurbidityNtu', t: '冲洗浊度（NTU）', num: true }, { k: 'meterNo', t: '水表号' }, { k: 'status', t: '状态', r: row => STATUS[row.status] || '其他状态' }, { k: 'op', t: '办理', r: row => row.status === '待验收' && <Btn sm onClick={() => setModal({ kind: '通水验收', row })}>验收</Btn> }] : [{ k: 'exemptNo', t: '减免单号' }, { k: 'appId', t: '申请 ID' }, { k: 'outerLineYuan', t: '外线费用（元）', num: true }, { k: 'reason', t: '减免事由' }, { k: 'status', t: '状态', r: row => STATUS[row.status] || '其他状态' }, { k: 'op', t: '办理', r: row => row.status === '待核销' && <Btn sm onClick={() => setModal({ kind: '核销', row })}>核销</Btn> }]
  return <div className="biz-page"><h2 className="biz-page-t">获得用水报装与三零服务</h2><div className="biz-toolbar"><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn kind="pri" onClick={create}>新增记录</Btn></div><Tabs items={TABS} value={tab} onChange={setTab} />{load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}{!load.error && <Table columns={columns} rows={rows} loading={load.loading} empty="暂无办理记录" />}
    {modal?.kind === '新增' && <Modal title="新增记录" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" onClick={save}>保存</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={form.plantId} onChange={v => change('plantId', v)} /></Field>
      {tab === 'applications' && <><Field label="报装编号" req><Input value={form.appNo} onChange={v => change('appNo', v)} /></Field><Field label="申请人" req><Input value={form.applicantName} onChange={v => change('applicantName', v)} /></Field><Field label="用户类型" req><Select value={form.userType} onChange={v => change('userType', v)} options={['居民', '非居民', '小微企业']} /></Field><Field label="口径 DN" req><Input type="number" value={form.caliberDn} onChange={v => change('caliberDn', v)} /></Field><Field label="用水地址" req><Input value={form.address} onChange={v => change('address', v)} /></Field></>}
      {tab !== 'applications' && <><Field label="所属报装申请" req><Select value={form.appId} onChange={v => change('appId', v)} options={applications.filter(r => String(r.plantId) === String(form.plantId)).map(r => ({ v: String(r.id), n: String(r.appNo) + ' · ' + (STATUS[r.status] || '其他状态') }))} /></Field>
      {tab === 'surveys' && <><Field label="勘察单号" req><Input value={form.surveyNo} onChange={v => change('surveyNo', v)} /></Field><Field label="管长（米）" req><Input type="number" value={form.pipeLengthM} onChange={v => change('pipeLengthM', v)} /></Field><Field label="方案摘要"><Area value={form.planSummary} onChange={v => change('planSummary', v)} /></Field></>}
      {tab === 'acceptances' && <><Field label="验收单号" req><Input value={form.acceptNo} onChange={v => change('acceptNo', v)} /></Field><Field label="试压（MPa）" req><Input type="number" value={form.pressureMpa} onChange={v => change('pressureMpa', v)} /></Field><Field label="冲洗浊度（NTU）" req><Input type="number" value={form.flushTurbidityNtu} onChange={v => change('flushTurbidityNtu', v)} /></Field><Field label="水表号" req><Input value={form.meterNo} onChange={v => change('meterNo', v)} /></Field></>}
      {tab === 'fee-exempts' && <><Field label="减免单号" req><Input value={form.exemptNo} onChange={v => change('exemptNo', v)} /></Field><Field label="外线费用（元）" req><Input type="number" value={form.outerLineYuan} onChange={v => change('outerLineYuan', v)} /></Field><Field label="减免事由" req><Area value={form.reason} onChange={v => change('reason', v)} /></Field></>}</>}</div></Modal>}
    {modal && modal.kind !== '新增' && <Modal title={modal.kind} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" onClick={operate}>确认办理</Btn></>}><div className="biz-muted">办理人由当前登录账号绑定，系统校验双签人员不同。</div></Modal>}</div>
}
