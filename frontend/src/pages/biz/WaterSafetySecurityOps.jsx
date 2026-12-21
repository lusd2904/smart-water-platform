import React, { useState } from 'react'
import { biz, useLoad, usePlants, Table, Tabs, Select, Input, PlantSelect, Modal, Btn, Field, Area, toast } from './kit'

const BASE = '/t64-water-safety'
const TABS = [{ k: 'sec-checks', n: '反恐安防巡查' }, { k: 'hazwaste', n: '危废转移联单' }, { k: 'sentiments', n: '突发舆情' }, { k: 'drills', n: '反恐应急演练' }]
const blank = { plantId: '', checkNo: '', areaName: '', inspector: '', dualLockOK: false, fenceOK: false, cameraOK: false }
export default function WaterSafetySecurityOps() {
 const plants = usePlants()
 const [tab, setTab] = useState(TABS[0].k), [plantId, setPlantId] = useState(''), [modal, setModal] = useState(null), [form, setForm] = useState(blank), [tick, setTick] = useState(0)
 const load = useLoad(() => biz.get(BASE + '/' + tab, { plantId }), [tab, plantId, tick])
 const rows = load.data?.list || []
 const change = (k, v) => setForm(x => ({ ...x, [k]: v }))
 const save = async () => {
  const body = { ...form }
  if (body.plantId === '') delete body.plantId; else body.plantId = Number(body.plantId)
  for (const k of ['participants', 'score', 'sendWeightKg', 'recvWeightKg']) { if (body[k] === '') delete body[k]; else if (body[k] != null) body[k] = Number(body[k]) }
  try { await biz.post(BASE + '/' + tab, body); toast.ok('记录已保存'); setModal(null); setTick(x => x + 1) } catch (e) { toast.err(e.message) }
 }
 const act = async () => {
  const path = modal.kind === '复核' ? '/sec-checks/' + modal.row.id + '/verify' : modal.kind === '归档' ? '/hazwaste/' + modal.row.id + '/archive' : '/sentiments/' + modal.row.id + '/close'
  const body = { ...modal.form }
  if (modal.kind === '归档') body.licenseNo = modal.row.licenseNo || ''
  try { await biz.put(BASE + path, body); toast.ok('办理完成'); setModal(null); setTick(x => x + 1) } catch (e) { toast.err(e.message) }
 }
 const columns = tab === 'sec-checks' ? [{ k: 'checkNo', t: '巡查编号' }, { k: 'areaName', t: '重点部位' }, { k: 'inspector', t: '巡查人' }, { k: 'status', t: '状态' }, { k: 'op', t: '办理', r: r => r.status !== '已复核' && <Btn sm onClick={() => setModal({ kind: '复核', row: r, form: { verifier: '', conclusion: '' } })}>复核</Btn> }]
  : tab === 'hazwaste' ? [{ k: 'manifestNo', t: '联单编号' }, { k: 'wasteName', t: '废物名称' }, { k: 'sendWeightKg', t: '发送重量（千克）', num: true }, { k: 'recvWeightKg', t: '接收重量（千克）', num: true }, { k: 'diffPct', t: '偏差（%）', num: true }, { k: 'status', t: '状态' }, { k: 'op', t: '办理', r: r => r.status !== '已归档' && <Btn sm onClick={() => setModal({ kind: '归档', row: r, form: { approver: '', reviewNote: '' } })}>归档</Btn> }]
  : tab === 'sentiments' ? [{ k: 'eventNo', t: '事件编号' }, { k: 'title', t: '事件标题' }, { k: 'level', t: '等级' }, { k: 'channel', t: '渠道' }, { k: 'status', t: '状态' }, { k: 'op', t: '办理', r: r => r.status !== '已关闭' && <Btn sm onClick={() => setModal({ kind: '关闭', row: r, form: { approver: '', noticeDocNo: '' } })}>关闭</Btn> }]
  : [{ k: 'drillNo', t: '演练编号' }, { k: 'scenario', t: '演练场景' }, { k: 'participants', t: '参加人数', num: true }, { k: 'score', t: '评估分数', num: true }, { k: 'assessor', t: '评估人' }, { k: 'status', t: '状态' }]
 return <div className="biz-page">
  <h2 className="biz-page-t">厂站反恐安防与环境风险办理</h2>
  <div className="biz-toolbar"><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn kind="pri" onClick={() => { const defPlant = plantId || (plants[0]?.id ? String(plants[0].id) : ''); setForm({ ...blank, plantId: defPlant }); setModal({ kind: '新增' }) }}>新增记录</Btn></div>
  <Tabs items={TABS} value={tab} onChange={setTab} />
  {load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}
  {!load.error && <Table columns={columns} rows={rows} loading={load.loading} empty="暂无办理记录" />}
  {modal?.kind === '新增' && <Modal title="新增记录" onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" onClick={save}>保存</Btn></>}>
   <div className="biz-form"><Field label="所属厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => change('plantId', v)} /></Field>
    {tab === 'sec-checks' && <><Field label="巡查编号" req><Input value={form.checkNo} onChange={v => change('checkNo', v)} /></Field><Field label="重点部位" req><Input value={form.areaName} onChange={v => change('areaName', v)} /></Field><Field label="巡查人" req><Input value={form.inspector} onChange={v => change('inspector', v)} /></Field>{['dualLockOK', 'fenceOK', 'cameraOK'].map(k => <Field key={k} label={{ dualLockOK: '双人双锁', fenceOK: '围界完好', cameraOK: '视频监控正常' }[k]}><Select value={form[k] ? '是' : '否'} onChange={v => change(k, v === '是')} options={['是', '否']} /></Field>)}</>}
    {tab === 'hazwaste' && <><Field label="联单编号"><Input value={form.manifestNo || ''} onChange={v => change('manifestNo', v)} /></Field><Field label="废物名称"><Input value={form.wasteName || ''} onChange={v => change('wasteName', v)} /></Field><Field label="废物代码"><Input value={form.wasteCode || ''} onChange={v => change('wasteCode', v)} /></Field><Field label="接收单位"><Input value={form.receiverName || ''} onChange={v => change('receiverName', v)} /></Field><Field label="发送重量（千克）"><Input type="number" value={form.sendWeightKg ?? ''} onChange={v => change('sendWeightKg', v)} /></Field><Field label="接收重量（千克）"><Input type="number" value={form.recvWeightKg ?? ''} onChange={v => change('recvWeightKg', v)} /></Field><Field label="制单人"><Input value={form.creator || ''} onChange={v => change('creator', v)} /></Field></>}
    {tab === 'sentiments' && <><Field label="事件编号"><Input value={form.eventNo || ''} onChange={v => change('eventNo', v)} /></Field><Field label="事件标题"><Input value={form.title || ''} onChange={v => change('title', v)} /></Field><Field label="响应等级"><Select value={form.level || '蓝色'} onChange={v => change('level', v)} options={['蓝色', '黄色', '橙色', '红色']} /></Field><Field label="发现渠道"><Input value={form.channel || ''} onChange={v => change('channel', v)} /></Field><Field label="处置人"><Input value={form.handler || ''} onChange={v => change('handler', v)} /></Field></>}
    {tab === 'drills' && <><Field label="演练编号"><Input value={form.drillNo || ''} onChange={v => change('drillNo', v)} /></Field><Field label="演练场景"><Area value={form.scenario || ''} onChange={v => change('scenario', v)} /></Field><Field label="参加人数"><Input type="number" value={form.participants ?? ''} onChange={v => change('participants', v)} /></Field><Field label="评估分数"><Input type="number" value={form.score ?? ''} onChange={v => change('score', v)} /></Field><Field label="评估人"><Input value={form.assessor || ''} onChange={v => change('assessor', v)} /></Field><Field label="评估总结"><Area value={form.summary || ''} onChange={v => change('summary', v)} /></Field></>}
   </div>
  </Modal>}
  {modal && modal.kind !== '新增' && <Modal title={modal.kind + '：' + (modal.row.eventNo || modal.row.manifestNo || modal.row.checkNo)} onClose={() => setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" onClick={act}>确认办理</Btn></>}>
   {modal.kind === '复核' ? <><Field label="复核人" req><Input value={modal.form.verifier} onChange={v => setModal(x => ({ ...x, form: { ...x.form, verifier: v } }))} /></Field><Field label="复核结论" req><Area value={modal.form.conclusion} onChange={v => setModal(x => ({ ...x, form: { ...x.form, conclusion: v } }))} /></Field></> : modal.kind === '归档' ? <><Field label="接收方许可证号" req><Input value={modal.row.licenseNo || ''} onChange={v => setModal(x => ({ ...x, row: { ...x.row, licenseNo: v } }))} /></Field><Field label="审签人"><Input value={modal.form.approver} onChange={v => setModal(x => ({ ...x, form: { ...x.form, approver: v } }))} /></Field><Field label="偏差复核意见"><Area value={modal.form.reviewNote} onChange={v => setModal(x => ({ ...x, form: { ...x.form, reviewNote: v } }))} /></Field></> : <><Field label="审签人"><Input value={modal.form.approver} onChange={v => setModal(x => ({ ...x, form: { ...x.form, approver: v } }))} /></Field><Field label="官方通报文号"><Input value={modal.form.noticeDocNo} onChange={v => setModal(x => ({ ...x, form: { ...x.form, noticeDocNo: v } }))} /></Field></>}
  </Modal>}
 </div>
}
