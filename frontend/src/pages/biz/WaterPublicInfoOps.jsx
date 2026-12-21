import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const base = '/t69-water-public'
const blank = (kind, plantId) => ({ plantId: String(plantId || ''), ...(kind === 'quality' ? { waterType: '出厂水', totalCount: '', passedCount: '', periodMonth: '', reportNo: '', preparer: '' } : kind === 'notice' ? { noticeType: '计划性停水', noticeNo: '', affectedArea: '', repairOrderNo: '', notifyAt: '', startAt: '', endAt: '', publisher: '' } : { noticeId: '', feedbackNo: '', satisfaction: '满意', comment: '', handler: '' }) })
const dateValue = value => value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '--'

export default function WaterPublicInfoOps() {
  const [tab, setTab] = useState('quality')
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const [action, setAction] = useState(null)
  const plants = usePlants()
  const [run, busy] = useAct()
  const quality = useLoad(() => biz.get(base + '/quality-reports', { plantId }), [plantId])
  const notices = useLoad(() => biz.get(base + '/outage-notices', { plantId }), [plantId])
  const logs = useLoad(() => biz.get(base + '/restore-logs', { plantId }), [plantId])
  const feedbacks = useLoad(() => biz.get(base + '/feedbacks', { plantId }), [plantId])
  const lists = { quality: quality.data?.list || [], notices: notices.data?.list || [], logs: logs.data?.list || [], feedbacks: feedbacks.data?.list || [] }
  const reloadAll = () => { quality.reload(); notices.reload(); logs.reload(); feedbacks.reload() }
  const openNew = kind => { setAction({ kind: 'create', type: kind }); setForm(blank(kind, plantId || String(plants[0]?.id || ''))) }
  const openAction = (kind, row) => { setAction({ kind, row }); setForm({ plantId: String(row.plantId), ...(kind === 'publish' ? { reviewer: '' } : kind === 'restore' ? { restoreNo: '', operator: '', note: '' } : { reviewer: '' }) }) }
  const close = () => { if (!busy) { setForm(null); setAction(null) } }
  const set = (key, value) => setForm(old => old ? { ...old, [key]: value } : old)
  const submit = async () => {
    if (!form) return
    if (action.kind === 'create' && !form.plantId) { toast.err('请选择厂站'); return }
    const type = action.type
    const body = { ...form, plantId: Number(form.plantId) }
    if (type === 'quality') { body.totalCount = Number(form.totalCount); body.passedCount = Number(form.passedCount) }
    if (type === 'feedback') { body.noticeId = Number(form.noticeId) }
    if (type === 'notice') { for (const key of ['notifyAt', 'startAt', 'endAt']) { const d = new Date(form[key]); if (Number.isNaN(d.getTime())) { toast.err('请填写有效时间'); return }; body[key] = d.toISOString() } }
    const path = action.kind === 'publish' ? base + '/quality-reports/' + action.row.id + '/publish' : action.kind === 'restore' ? base + '/outage-notices/' + action.row.id + '/restore' : action.kind === 'close' ? base + '/feedbacks/' + action.row.id + '/close' : base + '/' + (type === 'quality' ? 'quality-reports' : type === 'notice' ? 'outage-notices' : 'feedbacks')
    const result = await run(() => action.kind === 'create' ? biz.post(path, body) : biz.put(path, body), '办理成功')
    if (result) { setForm(null); setAction(null); reloadAll() }
  }
  const currentRows = lists[tab]
  const loading = quality.loading || notices.loading || logs.loading || feedbacks.loading
  const error = quality.error || notices.error || logs.error || feedbacks.error
  const plantName = id => { const p = plants.find(x => String(x.id) === String(id)); return p?.shortName || p?.name || '--' }
  const tabs = [{ k: 'quality', n: '水质月报审签公开' }, { k: 'notices', n: '停水公告' }, { k: 'logs', n: '复水记录' }, { k: 'feedbacks', n: '公众回访' }]
  return <>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">供水水质公开与停水回访</h2><div className="biz-page-s">月报异人审签公开、计划停水提前 24 小时公示、复水登记与满意度回访闭环</div></div></div>
    <Tabs value={tab} onChange={setTab} items={tabs} />
    <FilterBar right={<><Btn onClick={reloadAll}>刷新</Btn>{['quality', 'notices', 'feedbacks'].includes(tab) && <Btn kind="pri" onClick={() => openNew(tab === 'notices' ? 'notice' : tab === 'feedbacks' ? 'feedback' : tab)}>新增记录</Btn>}</>}>
      <PlantSelect plants={plants} value={plantId} onChange={v => { setPlantId(v); setForm(null); setAction(null) }} />
    </FilterBar>
    {error && <div className="biz-alert biz-err">读取失败：{error}</div>}
    <Card title={tabs.find(x => x.k === tab)?.n}>
      {tab === 'quality' && <Table loading={loading} rows={currentRows} empty="暂无记录" columns={[{ k: 'reportNo', t: '月报编号', r: row => row.reportNo }, { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'periodMonth', t: '月份', r: row => row.periodMonth }, { k: 'waterType', t: '水样类型', r: row => row.waterType }, { k: 'passedCount', t: '达标率', num: true, r: row => row.passRatePct + '%（' + row.passedCount + '/' + row.totalCount + '）' }, { k: 'status', t: '状态', r: row => <Tag c={row.status === '已发布' ? 'green' : 'orange'}>{row.status}</Tag> }, { k: 'op', t: '操作', r: row => row.status === '草稿' ? <Btn sm onClick={() => openAction('publish', row)}>审签发布</Btn> : <span>{row.reviewer} · {dateValue(row.publishedAt)}</span> }]} />}
      {tab === 'notices' && <Table loading={loading} rows={currentRows} empty="暂无记录" columns={[{ k: 'noticeNo', t: '公告编号', r: row => row.noticeNo }, { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'noticeType', t: '类型', r: row => row.noticeType }, { k: 'affectedArea', t: '影响区域', r: row => row.affectedArea }, { k: 'startAt', t: '停水开始', r: row => dateValue(row.startAt) }, { k: 'endAt', t: '预计复水', r: row => dateValue(row.endAt) }, { k: 'status', t: '状态', r: row => <Tag c={row.status === '已复水' ? 'green' : 'orange'}>{row.status}</Tag> }, { k: 'op', t: '操作', r: row => row.status === '公示中' ? <Btn sm onClick={() => openAction('restore', row)}>登记复水</Btn> : <span>{row.repairOrderNo || row.publisher}</span> }]} />}
      {tab === 'logs' && <Table loading={loading} rows={currentRows} empty="暂无记录" columns={[{ k: 'restoreNo', t: '复水编号', r: row => row.restoreNo }, { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'noticeId', t: '公告 ID', r: row => row.noticeId }, { k: 'operator', t: '操作人', r: row => row.operator }, { k: 'note', t: '备注', r: row => row.note }, { k: 'restoredAt', t: '复水时间', r: row => dateValue(row.restoredAt) }]} />}
      {tab === 'feedbacks' && <Table loading={loading} rows={currentRows} empty="暂无记录" columns={[{ k: 'feedbackNo', t: '回访编号', r: row => row.feedbackNo }, { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'noticeId', t: '关联公告', r: row => row.noticeId }, { k: 'satisfaction', t: '满意度', r: row => row.satisfaction }, { k: 'comment', t: '意见', r: row => row.comment || '--' }, { k: 'status', t: '状态', r: row => <Tag c={row.status === '已闭环' ? 'green' : 'orange'}>{row.status}</Tag> }, { k: 'op', t: '操作', r: row => row.status === '待回访' ? <Btn sm onClick={() => openAction('close', row)}>回访闭环</Btn> : <span>{row.reviewer} · {dateValue(row.closedAt)}</span> }]} />}
    </Card>
    {form !== null && action && <Modal title={action.kind === 'create' ? '新增记录' : action.kind === 'publish' ? '审签发布水质月报' : action.kind === 'restore' ? '登记复水' : '回访闭环'} onClose={close} width={680} footer={<><Btn disabled={busy} onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交办理</Btn></>}>
      {action.kind === 'create' && <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={String(form.plantId || '')} onChange={v => { set('plantId', v); if (action.type === 'feedback') set('noticeId', '') }} /></Field>}
      {action.kind === 'create' && action.type === 'quality' && <><Field label="月报编号" req><Input value={form.reportNo} onChange={v => set('reportNo', v)} /></Field><Field label="月份" req><Input type="month" value={form.periodMonth} onChange={v => set('periodMonth', v)} /></Field><Field label="水样类型" req><Select value={form.waterType} options={['出厂水', '管网末梢水']} onChange={v => set('waterType', v)} /></Field><Field label="检测总数" req><Input type="number" min="1" value={form.totalCount} onChange={v => set('totalCount', v)} /></Field><Field label="达标数" req><Input type="number" min="0" value={form.passedCount} onChange={v => set('passedCount', v)} /></Field><Field label="编制人" req><Input value={form.preparer} onChange={v => set('preparer', v)} /></Field></>}
      {action.kind === 'create' && action.type === 'notice' && <><Field label="公告编号" req><Input value={form.noticeNo} onChange={v => set('noticeNo', v)} /></Field><Field label="停水类型" req><Select value={form.noticeType} options={['计划性停水', '应急抢修停水']} onChange={v => set('noticeType', v)} /></Field><Field label="影响区域" req><Input value={form.affectedArea} onChange={v => set('affectedArea', v)} /></Field>{form.noticeType === '应急抢修停水' && <Field label="抢修单号" req><Input value={form.repairOrderNo} onChange={v => set('repairOrderNo', v)} /></Field>}<Field label="公示时间" req><Input type="datetime-local" value={form.notifyAt} onChange={v => set('notifyAt', v)} /></Field><Field label="停水开始" req><Input type="datetime-local" value={form.startAt} onChange={v => set('startAt', v)} /></Field><Field label="预计复水" req><Input type="datetime-local" value={form.endAt} onChange={v => set('endAt', v)} /></Field><Field label="发布人" req><Input value={form.publisher} onChange={v => set('publisher', v)} /></Field></>}
      {action.kind === 'create' && action.type === 'feedback' && <><Field label="关联停水公告" req><Select value={form.noticeId} all="请选择公告" options={lists.notices.filter(n => String(n.plantId) === String(form.plantId)).map(n => ({ v: String(n.id), n: n.noticeNo + ' · ' + n.affectedArea }))} onChange={v => set('noticeId', v)} /></Field><Field label="回访编号" req><Input value={form.feedbackNo} onChange={v => set('feedbackNo', v)} /></Field><Field label="满意度" req><Select value={form.satisfaction} options={['满意', '基本满意', '不满意']} onChange={v => set('satisfaction', v)} /></Field><Field label="公众意见"><Area value={form.comment} onChange={v => set('comment', v)} rows={3} /></Field><Field label="经办人" req><Input value={form.handler} onChange={v => set('handler', v)} /></Field></>}
      {action.kind === 'publish' && <Field label="审签人" req><Input value={form.reviewer} onChange={v => set('reviewer', v)} /></Field>}
      {action.kind === 'restore' && <><Field label="复水编号" req><Input value={form.restoreNo} onChange={v => set('restoreNo', v)} /></Field><Field label="操作人" req><Input value={form.operator} onChange={v => set('operator', v)} /></Field><Field label="复水说明"><Area value={form.note} onChange={v => set('note', v)} rows={3} /></Field></>}
      {action.kind === 'close' && <Field label="复核人" req><Input value={form.reviewer} onChange={v => set('reviewer', v)} /></Field>}
    </Modal>}
  </>
}
