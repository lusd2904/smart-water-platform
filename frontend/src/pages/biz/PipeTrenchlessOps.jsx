import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Select, Check, PlantSelect, FilterBar, toast } from './kit'

const blank = plantId => ({ plantId, projectId: '', projectNo: '', pipeSegmentCode: '', defectLevel: '2', method: 'CIPP紫外光固化', lengthM: '', checkNo: '', o2Pct: '20.9', h2sPpm: '0', ch4LelPct: '0.1', coPpm: '0', tester: '', permitNo: '', applicant: '', acceptNo: '', waterTightPassed: false, cctvPassed: false, operator: '', approver: '', verifier: '', note: '' })
const show = v => v == null || v === '' ? '—' : v
const state = s => <Tag c={s === '已销号' || s === '已签发' || s === '已验收销号' ? 'green' : s === '待复核' ? 'orange' : 'blue'}>{s || '—'}</Tag>

export default function PipeTrenchlessOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('projects'), [plantId, setPlantId] = useState(''), [modal, setModal] = useState(''), [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const projects = useLoad(() => biz.get('/t69-pipe-rehab/projects', { plantId }), [plantId])
  const gases = useLoad(() => biz.get('/t69-pipe-rehab/gas-checks', { plantId }), [plantId])
  const permits = useLoad(() => biz.get('/t69-pipe-rehab/entry-permits', { plantId }), [plantId])
  const accepts = useLoad(() => biz.get('/t69-pipe-rehab/acceptances', { plantId }), [plantId])
  const lists = [projects, gases, permits, accepts]
  const refresh = () => lists.forEach(x => x.reload())
  const open = kind => { setForm(blank(plantId || (plants[0] ? String(plants[0].id) : ''))); setModal(kind) }
  const update = (key, value) => setForm(f => f ? { ...f, [key]: value } : f)
  const selectedProjects = projects.data?.list ?? []
  const post = (path, body, message) => run(async () => { await biz.post(path, body); toast.ok(message); return true })
  const save = async () => {
    if (!form) return
    const id = Number(form.plantId), projectId = Number(form.projectId)
    let path, body
    if (modal === 'project') { path = '/t69-pipe-rehab/projects'; body = { plantId: id, projectNo: form.projectNo.trim(), pipeSegmentCode: form.pipeSegmentCode.trim(), defectLevel: Number(form.defectLevel), method: form.method, lengthM: Number(form.lengthM) } }
    if (modal === 'gas') { path = '/t69-pipe-rehab/gas-checks'; body = { plantId: id, projectId, checkNo: form.checkNo.trim(), o2Pct: Number(form.o2Pct), h2sPpm: Number(form.h2sPpm), ch4LelPct: Number(form.ch4LelPct), coPpm: Number(form.coPpm), tester: form.tester.trim() } }
    if (modal === 'permit') { path = '/t69-pipe-rehab/entry-permits'; body = { plantId: id, projectId, permitNo: form.permitNo.trim(), applicant: form.applicant.trim() } }
    if (modal === 'accept') { path = '/t69-pipe-rehab/acceptances'; body = { plantId: id, projectId, acceptNo: form.acceptNo.trim(), waterTightPassed: form.waterTightPassed, cctvPassed: form.cctvPassed, operator: form.operator.trim() } }
    if (!id || (modal !== 'project' && !projectId)) { toast.err('请先选择厂站和关联项目'); return }
    if (!await run(async () => { await biz.post(path, body); toast.ok('记录已保存'); return true })) return
    setModal(''); refresh()
  }
  const projOptions = selectedProjects.filter(p => String(p.plantId) === String(form?.plantId || '')).map(p => ({ v: String(p.id), n: p.projectNo + ' · ' + p.pipeSegmentCode }))
  const cols = tab === 'projects' ? [
    { k: 'projectNo', t: '项目编号' }, { k: 'pipeSegmentCode', t: '管段' }, { k: 'defectLevel', t: '缺陷等级', num: true }, { k: 'method', t: '修复工法' }, { k: 'lengthM', t: '长度（m）', num: true }, { k: 'status', t: '状态', r: r => state(r.status) },
  ] : tab === 'gas' ? [
    { k: 'checkNo', t: '检测编号' }, { k: 'projectId', t: '项目ID' }, { k: 'o2Pct', t: 'O₂（%）', num: true }, { k: 'h2sPpm', t: 'H₂S（ppm）', num: true }, { k: 'ch4LelPct', t: 'CH₄（%LEL）', num: true }, { k: 'coPpm', t: 'CO（ppm）', num: true }, { k: 'tester', t: '检测人' }, { k: 'passed', t: '判定', r: r => r.passed ? state('合格') : <span title={r.failReason}><Tag c='red'>不合格</Tag></span> },
  ] : tab === 'permit' ? [
    { k: 'permitNo', t: '许可编号' }, { k: 'projectId', t: '项目ID' }, { k: 'applicant', t: '申请人' }, { k: 'approver', t: '审批人' }, { k: 'status', t: '状态', r: r => state(r.status) }, { k: 'op', t: '操作', r: r => <Btn sm kind='pri' disabled={r.status !== '待签发'} onClick={() => { setForm({ ...blank(String(r.plantId)), approver: '' }); setModal('issue:' + r.id) }}>签发</Btn> },
  ] : [
    { k: 'acceptNo', t: '验收编号' }, { k: 'projectId', t: '项目ID' }, { k: 'operator', t: '施工操作人' }, { k: 'waterTightPassed', t: '闭水', r: r => r.waterTightPassed ? '通过' : '未通过' }, { k: 'cctvPassed', t: 'CCTV', r: r => r.cctvPassed ? '通过' : '未通过' }, { k: 'status', t: '状态', r: r => state(r.status) }, { k: 'op', t: '操作', r: r => <Btn sm kind='ok' disabled={r.status !== '待复核'} onClick={() => { setForm({ ...blank(String(r.plantId)), verifier: '', note: '' }); setModal('close:' + r.id) }}>复核销号</Btn> },
  ]
  const current = tab === 'projects' ? projects : tab === 'gas' ? gases : tab === 'permit' ? permits : accepts
  const rows = current.data?.list ?? []
  const err = lists.find(x => x.error)?.error
  const plantChange = value => setForm(f => f ? { ...f, plantId: value, projectId: '' } : f)
  const modalKind = modal.split(':')[0]
  const title = { project: '新增非开挖修复项目', gas: '登记有限空间气体检测', permit: '申请下井作业许可', accept: '登记闭水与CCTV验收', issue: '签发下井作业许可', close: '复核验收并销号' }[modalKind]
  const submit = async () => {
    if (!form) return
    if (modalKind === 'issue') {
      if (await run(async () => { await biz.put('/t69-pipe-rehab/entry-permits/' + modal.split(':')[1] + '/issue', { approver: form.approver }); toast.ok('下井许可已签发'); return true })) { setModal(''); refresh() }
      return
    }
    if (modalKind === 'close') {
      if (await run(async () => { await biz.put('/t69-pipe-rehab/acceptances/' + modal.split(':')[1] + '/close', { verifier: form.verifier, note: form.note }); toast.ok('验收已销号'); return true })) { setModal(''); refresh() }
      return
    }
    return save()
  }
  const f = form
  return <><div className='biz-page-hd'><div><h2 className='biz-page-t'>排水管网非开挖修复与有限空间作业</h2><div className='biz-page-s'>气体检测门禁、下井许可签发、闭水及CCTV复检异人销号</div></div><span className='biz-sp'/><Btn sm onClick={refresh}>刷新</Btn></div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'projects', n: '修复项目' }, { k: 'gas', n: '气体检测' }, { k: 'permit', n: '下井许可' }, { k: 'accept', n: '验收销号' }]}/>
    <FilterBar right={<Btn kind='pri' onClick={() => open(({ projects: 'project', gas: 'gas', permit: 'permit', accept: 'accept' })[tab])}>+ 新增记录</Btn>}><PlantSelect value={plantId} onChange={setPlantId} plants={plants}/></FilterBar>
    {err && <div className='biz-alert biz-err'>加载失败：{err}</div>}
    <Card title={({ projects: '非开挖修复项目', gas: '有限空间气体检测', permit: '下井作业许可', accept: '闭水与CCTV验收' })[tab]} sub='签发须有最新合格气检；验收销号须闭水与CCTV双通过并由他人复核'><Table columns={cols} rows={rows} loading={current.loading} empty='暂无记录'/></Card>
    {modal && <Modal title={title} onClose={() => setModal('')} footer={<><Btn onClick={() => setModal('')}>取消</Btn><Btn kind='pri' loading={busy} onClick={submit}>提交</Btn></>}>
      {f && <>
        {['project', 'gas', 'permit', 'accept', 'issue', 'close'].includes(modalKind) && <Field label='厂站' req><PlantSelect value={f.plantId} onChange={plantChange} all={false} plants={plants}/></Field>}
        {modalKind === 'project' && <><Field label='项目编号' req><Input value={f.projectNo} onChange={v => update('projectNo', v)}/></Field><Field label='管段编码' req><Input value={f.pipeSegmentCode} onChange={v => update('pipeSegmentCode', v)}/></Field><Field label='缺陷等级' req><Select value={f.defectLevel} onChange={v => update('defectLevel', v)} options={['1','2','3','4']}/></Field><Field label='修复工法' req><Select value={f.method} onChange={v => update('method', v)} options={['CIPP紫外光固化','局部树脂固化','不锈钢双胀环']}/></Field><Field label='修复长度（m）' req><Input type='number' min='0' value={f.lengthM} onChange={v => update('lengthM', v)}/></Field></>}
        {['gas', 'permit', 'accept'].includes(modalKind) && <Field label='关联项目' req><Select value={f.projectId} onChange={v => update('projectId', v)} all='选择项目' options={projOptions}/></Field>}
        {modalKind === 'gas' && <><Field label='检测编号' req><Input value={f.checkNo} onChange={v => update('checkNo', v)}/></Field><Field label='检测人' req><Input value={f.tester} onChange={v => update('tester', v)}/></Field><Field label='O₂（%）' req><Input type='number' value={f.o2Pct} onChange={v => update('o2Pct', v)}/></Field><Field label='H₂S（ppm）' req><Input type='number' min='0' value={f.h2sPpm} onChange={v => update('h2sPpm', v)}/></Field><Field label='CH₄（%LEL）' req><Input type='number' min='0' value={f.ch4LelPct} onChange={v => update('ch4LelPct', v)}/></Field><Field label='CO（ppm）' req><Input type='number' min='0' value={f.coPpm} onChange={v => update('coPpm', v)}/></Field></>}
        {modalKind === 'permit' && <><Field label='许可编号' req><Input value={f.permitNo} onChange={v => update('permitNo', v)}/></Field><Field label='申请人' req><Input value={f.applicant} onChange={v => update('applicant', v)}/></Field></>}
        {modalKind === 'accept' && <><Field label='验收编号' req><Input value={f.acceptNo} onChange={v => update('acceptNo', v)}/></Field><Field label='施工操作人' req><Input value={f.operator} onChange={v => update('operator', v)}/></Field><Field><Check checked={f.waterTightPassed} onChange={v => update('waterTightPassed', v)}>闭水试验通过</Check></Field><Field><Check checked={f.cctvPassed} onChange={v => update('cctvPassed', v)}>CCTV复检通过</Check></Field></>}
        {modalKind === 'issue' && <Field label='审批人' req><Input value={f.approver} onChange={v => update('approver', v)}/></Field>}
        {modalKind === 'close' && <><Field label='复核人' req><Input value={f.verifier} onChange={v => update('verifier', v)}/></Field><Field label='销号说明' req><Input value={f.note} onChange={v => update('note', v)}/></Field></>}
      </>}
    </Modal>}</>
}
