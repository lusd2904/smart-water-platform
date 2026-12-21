import React, { useState } from 'react'
import { biz, usePlants, useLoad, useAct, toast, Stat, FilterBar, PlantSelect, Tabs, Card, Table, Btn, Modal, Field, Input, Select, Tag } from './kit'

const ROOT = '/t63-water-loss'
const TABS = [{ k: 'pmz-zones', n: '压力管理分区' }, { k: 'prv-schedules', n: 'PRV 调压方案' }, { k: 'mnf-alerts', n: 'MNF 夜间异常' }, { k: 'leak-repairs', n: '漏点修复验收' }]
const labels = { 'pmz-zones': '压力管理分区', 'prv-schedules': 'PRV 调压方案', 'mnf-alerts': 'MNF 夜间异常', 'leak-repairs': '漏点修复验收' }
const cell = (k, t, r) => ({ k, t, r })
const numberFields = ['plantId', 'zoneId', 'basePressureMPa', 'baseLeakM3D', 'favadN1', 'targetPressureMPa', 'worstPointPressureMPa', 'grossMnfM3H', 'legalNightM3H', 'thresholdM3H', 'beforeLeakM3H', 'beforePressureMPa', 'afterLeakM3H', 'afterPressureMPa']
function 状态({ value }) { const color = value === '已验收' || value === '已发布' ? 'green' : value === '待处置' ? 'orange' : value === '修复中' ? 'blue' : 'gray'; return <Tag c={color}>{value || '待办理'}</Tag> }
function payload(form) { const out = { ...form }; for (const key of numberFields) { if (out[key] === '' || out[key] == null) delete out[key]; else out[key] = Number(out[key]) }; return out }

export default function WaterLossPmzOps() {
 const plants = usePlants(); const [plantId, setPlantId] = useState(''); const [tab, setTab] = useState('pmz-zones'); const [tick, setTick] = useState(0); const [modal, setModal] = useState(null); const [form, setForm] = useState({}); const [run, busy] = useAct()
 const zones = useLoad(() => biz.get(ROOT + '/pmz-zones', { plantId }), [plantId, tick])
 const schedules = useLoad(() => biz.get(ROOT + '/prv-schedules', { plantId }), [plantId, tick])
 const alerts = useLoad(() => biz.get(ROOT + '/mnf-alerts', { plantId }), [plantId, tick])
 const repairs = useLoad(() => biz.get(ROOT + '/leak-repairs', { plantId }), [plantId, tick])
 const states = { 'pmz-zones': zones, 'prv-schedules': schedules, 'mnf-alerts': alerts, 'leak-repairs': repairs }
 const rows = key => states[key].data?.list ?? []
 const zoneName = id => rows('pmz-zones').find(x => Number(x.id) === Number(id))?.zoneName || '分区记录'
 const open = (kind, row) => {
  let initial = {}
  if (kind === 'pmz-zones') initial = { status: '运行中', basePressureMPa: '', baseLeakM3D: '', favadN1: '1' }
  if (kind === 'prv-schedules') initial = { windowLabel: '夜间00:00-05:00', targetPressureMPa: '', worstPointPressureMPa: '0.16' }
  if (kind === 'mnf-alerts') initial = { monitorDate: new Date().toISOString().slice(0, 10), grossMnfM3H: '', legalNightM3H: '', thresholdM3H: '', remark: '' }
  if (kind === 'leak-repairs') initial = { beforeLeakM3H: '', beforePressureMPa: '', afterLeakM3H: '', afterPressureMPa: '', verifier: '' }
  setForm({ plantId, ...initial, ...row }); setModal({ kind, row })
 }
 const save = () => run(async () => {
  const p = payload(form); const kind = modal.kind
  if (!modal.row && !p.plantId && kind !== 'leak-repairs') { toast.err('请选择归属厂站'); return }
  let path = ROOT + '/' + kind
  if (kind === 'leak-repairs' && modal.row?.status === '修复中') path += '/' + modal.row.id + '/verify'
  if (kind === 'leak-repairs' && !modal.row) path = ROOT + '/mnf-alerts/' + modal.row.id + '/repair'
  if (modal.action === 'repair') path = ROOT + '/mnf-alerts/' + modal.row.id + '/repair'
  if (modal.action === 'publish') path = ROOT + '/prv-schedules/' + modal.row.id + '/publish'
  if (modal.row && !modal.action && kind !== 'leak-repairs') { toast.err('该记录仅支持专用办理操作'); return }
  if (modal.action === 'publish' || modal.action === 'repair' || (kind === 'leak-repairs' && modal.row)) await biz.put(path, p)
  else await biz.post(path, p)
  toast.ok('办理完成'); setModal(null); setTick(v => v + 1)
 })
 const publish = row => { setForm({ targetPressureMPa: String(row.targetPressureMPa), worstPointPressureMPa: String(row.worstPointPressureMPa) }); setModal({ kind: 'prv-schedules', row, action: 'publish' }) }
 const repair = row => { setForm({ repairNo: '漏点修复记录', location: '现场听漏定位点', pipeDn: '', repairer: '', beforeLeakM3H: String(row.suspectLeakM3H), beforePressureMPa: '', alertId: row.id, plantId: row.plantId }); setModal({ kind: 'leak-repairs', row, action: 'repair' }) }
 const columns = {
  'pmz-zones': [cell('zoneCode', '分区编号'), cell('zoneName', '分区名称'), cell('basePressureMPa', '基准压力（兆帕）'), cell('baseLeakM3D', '基准漏量（立方米/日）'), cell('favadN1', '漏失指数'), cell('worstPointDesc', '最不利点'), cell('status', '状态', r => <状态 value={r.status} />)],
  'prv-schedules': [cell('scheduleNo', '方案编号'), cell('zoneId', '分区', r => zoneName(r.zoneId)), cell('windowLabel', '调压时段'), cell('targetPressureMPa', '目标压力（兆帕）'), cell('worstPointPressureMPa', '最不利点压力（兆帕）'), cell('expectedSavingM3D', '预计日节水（立方米）'), cell('status', '状态', r => <状态 value={r.status} />), cell('op', '办理', r => r.status === '草稿' && <Btn sm kind="pri" onClick={() => publish(r)}>发布方案</Btn>)],
  'mnf-alerts': [cell('alertNo', '告警编号'), cell('monitorDate', '监测日期'), cell('zoneId', '压力分区', r => zoneName(r.zoneId)), cell('grossMnfM3H', '夜间总流量'), cell('legalNightM3H', '合法用水量'), cell('suspectLeakM3H', '疑似漏失流量'), cell('thresholdM3H', '告警阈值'), cell('status', '状态', r => <状态 value={r.status} />), cell('op', '办理', r => r.status === '待处置' && <Btn sm kind="pri" onClick={() => repair(r)}>转修复</Btn>)],
  'leak-repairs': [cell('repairNo', '修复编号'), cell('location', '漏点位置'), cell('pipeDn', '管径'), cell('repairer', '修复人员'), cell('beforeLeakM3H', '修复前漏失'), cell('afterLeakM3H', '修复后漏失'), cell('savedLeakM3H', '验收节水流量'), cell('verifier', '验收人员'), cell('status', '状态', r => <状态 value={r.status} />), cell('op', '办理', r => r.status === '修复中' && <Btn sm kind="pri" onClick={() => open('leak-repairs', r)}>修复验收</Btn>)],
 }
 const create = kind => {
  if (kind === 'prv-schedules' && !rows('pmz-zones').length) { toast.err('请先创建压力管理分区'); return }
  if (kind === 'leak-repairs') { toast.err('请从待处置告警转入修复'); return }
  open(kind)
 }
 const current = states[tab], list = rows(tab)
 const pending = rows('mnf-alerts').filter(x => x.status === '待处置').length
 const saving = rows('prv-schedules').filter(x => x.status === '已发布').reduce((sum, x) => sum + (Number(x.expectedSavingM3D) || 0), 0)
 const accepted = rows('leak-repairs').filter(x => x.status === '已验收').reduce((sum, x) => sum + (Number(x.savedLeakM3H) || 0), 0)
 const fields = kind => {
  if (kind === 'pmz-zones') return <><Field label="分区编号" req><Input value={form.zoneCode || ''} onChange={v => setForm(f => ({ ...f, zoneCode: v }))} /></Field><Field label="分区名称" req><Input value={form.zoneName || ''} onChange={v => setForm(f => ({ ...f, zoneName: v }))} /></Field><Field label="基准压力（兆帕）" req><Input type="number" min="0.01" step="0.01" value={form.basePressureMPa} onChange={v => setForm(f => ({ ...f, basePressureMPa: v }))} /></Field><Field label="基准日漏量（立方米）" req><Input type="number" min="0" step="0.01" value={form.baseLeakM3D} onChange={v => setForm(f => ({ ...f, baseLeakM3D: v }))} /></Field><Field label="漏失指数" req><Input type="number" min="0.5" max="1.5" step="0.1" value={form.favadN1} onChange={v => setForm(f => ({ ...f, favadN1: v }))} /></Field><Field label="最不利点描述" req><Input value={form.worstPointDesc || ''} onChange={v => setForm(f => ({ ...f, worstPointDesc: v }))} /></Field></>
  if (kind === 'prv-schedules') return <><Field label="归属分区" req><Select value={form.zoneId || ''} options={rows('pmz-zones').filter(x => Number(x.plantId) === Number(form.plantId)).map(x => ({ v: String(x.id), n: x.zoneName }))} onChange={v => setForm(f => ({ ...f, zoneId: v }))} /></Field>{!modal.action && <><Field label="方案编号" req><Input value={form.scheduleNo || ''} onChange={v => setForm(f => ({ ...f, scheduleNo: v }))} /></Field><Field label="调压时段" req><Input value={form.windowLabel || ''} onChange={v => setForm(f => ({ ...f, windowLabel: v }))} /></Field></>}<Field label="目标压力（兆帕）" req><Input type="number" min="0.01" step="0.01" value={form.targetPressureMPa} onChange={v => setForm(f => ({ ...f, targetPressureMPa: v }))} /></Field><Field label="最不利点压力（兆帕）" req hint="发布门槛为不低于0.16兆帕"><Input type="number" min="0.16" step="0.01" value={form.worstPointPressureMPa} onChange={v => setForm(f => ({ ...f, worstPointPressureMPa: v }))} /></Field></>
  if (kind === 'mnf-alerts') return <><Field label="归属分区" req><Select value={form.zoneId || ''} options={rows('pmz-zones').filter(x => Number(x.plantId) === Number(form.plantId)).map(x => ({ v: String(x.id), n: x.zoneName }))} onChange={v => setForm(f => ({ ...f, zoneId: v }))} /></Field><Field label="告警编号" req><Input value={form.alertNo || ''} onChange={v => setForm(f => ({ ...f, alertNo: v }))} /></Field><Field label="监测日期" req><Input type="date" value={form.monitorDate || ''} onChange={v => setForm(f => ({ ...f, monitorDate: v }))} /></Field><Field label="夜间总流量（立方米/时）" req><Input type="number" min="0" step="0.01" value={form.grossMnfM3H} onChange={v => setForm(f => ({ ...f, grossMnfM3H: v }))} /></Field><Field label="合法夜间用水量（立方米/时）" req><Input type="number" min="0" step="0.01" value={form.legalNightM3H} onChange={v => setForm(f => ({ ...f, legalNightM3H: v }))} /></Field><Field label="告警阈值（立方米/时）" req><Input type="number" min="0" step="0.01" value={form.thresholdM3H} onChange={v => setForm(f => ({ ...f, thresholdM3H: v }))} /></Field><Field label="核实说明"><Input value={form.remark || ''} onChange={v => setForm(f => ({ ...f, remark: v }))} /></Field></>
  if (modal.action === 'repair') return <><Field label="修复编号" req><Input value={form.repairNo || ''} onChange={v => setForm(f => ({ ...f, repairNo: v }))} /></Field><Field label="漏点位置" req><Input value={form.location || ''} onChange={v => setForm(f => ({ ...f, location: v }))} /></Field><Field label="管径" req><Input value={form.pipeDn || ''} onChange={v => setForm(f => ({ ...f, pipeDn: v }))} /></Field><Field label="修复人员" req><Input value={form.repairer || ''} onChange={v => setForm(f => ({ ...f, repairer: v }))} /></Field><Field label="修复前漏失流量（立方米/时）" req><Input type="number" min="0.01" step="0.01" value={form.beforeLeakM3H} onChange={v => setForm(f => ({ ...f, beforeLeakM3H: v }))} /></Field><Field label="修复前压力（兆帕）" req><Input type="number" min="0.01" step="0.01" value={form.beforePressureMPa} onChange={v => setForm(f => ({ ...f, beforePressureMPa: v }))} /></Field></>
  return <><Field label="验收人" req><Input value={form.verifier || ''} onChange={v => setForm(f => ({ ...f, verifier: v }))} /></Field><Field label="修复后漏失流量（立方米/时）" req><Input type="number" min="0" step="0.01" value={form.afterLeakM3H ?? ''} onChange={v => setForm(f => ({ ...f, afterLeakM3H: v }))} /></Field><Field label="修复后压力（兆帕）" req><Input type="number" min="0.16" step="0.01" value={form.afterPressureMPa ?? ''} onChange={v => setForm(f => ({ ...f, afterPressureMPa: v }))} /></Field></>
 }
 const title = modal?.action === 'publish' ? '发布调压方案' : modal?.action === 'repair' ? '告警转入漏点修复' : modal?.row ? '修复验收' : '新增' + labels[modal?.kind]
 return <div><h2 className="biz-page-t">PMZ压力管理与漏损治理</h2><p className="biz-muted">按分区基准和FAVAD幂律核算降压节水，保障最不利点压力不低于0.16兆帕，并闭环验收漏点修复效果。</p><div className="biz-stats"><Stat k="PMZ分区数" v={rows('pmz-zones').length} /><Stat k="预计日节水量" v={saving.toFixed(2)} unit="立方米" /><Stat k="待处置MNF告警" v={pending} /><Stat k="累计已验收节水流量" v={accepted.toFixed(2)} unit="立方米/时" /></div><FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(v => v + 1)}>刷新</Btn></FilterBar><Tabs value={tab} onChange={setTab} items={TABS} /><Card title={labels[tab]} ext={<Btn kind="pri" onClick={() => create(tab)}>新增记录</Btn>}>{current.error && <div className="biz-alert" role="alert">{current.error}<Btn sm onClick={current.reload}>重试</Btn></div>}<Table loading={current.loading} rows={list} columns={[cell('plantId', '厂站', r => plants.find(p => Number(p.id) === Number(r.plantId))?.name || '所属厂站'), ...columns[tab]]} empty="暂无记录，请选择厂站并新增" /></Card>{modal && <Modal title={title} onClose={() => !busy && setModal(null)} footer={<><Btn onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>{modal.action === 'publish' ? '确认发布' : modal.action === 'repair' ? '转入修复' : modal.row ? '确认验收' : '提交保存'}</Btn></>}>{!modal.row && <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId || ''} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>}{fields(modal.kind)}</Modal>}</div>
}
