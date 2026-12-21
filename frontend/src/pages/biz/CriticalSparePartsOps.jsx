import React, { useMemo, useState } from 'react'
import { biz, usePlants, useLoad, useAct, Stat, FilterBar, PlantSelect, Tabs, Card, Table, Btn, Modal, Field, Input, Select, Check, Tag, toast } from './kit'

const ROOT = '/t72-spare-parts'
const tabs = [
  { k: 'catalogs', n: '备件目录与库存' },
  { k: 'issues', n: 'ABC调拨领用' },
  { k: 'returns', n: '以旧换新核销' },
  { k: 'replenish', n: '补货申请' },
]
const labels = Object.fromEntries(tabs.map(x => [x.k, x.n]))
const numeric = ['plantId', 'catalogId', 'issueId', 'safeStock', 'onHandQty', 'unitCostYuan', 'issueQty', 'requestQty', 'estAmountYuan']
const cell = (k, t, r) => ({ k, t, r: r || (row => row[k] == null || row[k] === '' ? '—' : row[k]) })

function payload(form) {
  const out = { ...form }
  numeric.forEach(k => {
    if (out[k] === '' || out[k] == null) delete out[k]
    else out[k] = Number(out[k])
  })
  if (typeof out.requireOldReturn !== 'boolean') out.requireOldReturn = out.requireOldReturn === true || out.requireOldReturn === 'true'
  return out
}

function Status({ value }) {
  const color = value === '正常' || value === '已核销' || value === '已批准' ? 'green' : value === '低库存预警' ? 'red' : value === '待审批' || value === '已出库待还旧' ? 'orange' : 'gray'
  return <Tag c={color}>{value || '—'}</Tag>
}

export default function CriticalSparePartsOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('catalogs')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState({})
  const [run, busy] = useAct()
  const catalogs = useLoad(() => biz.get(ROOT + '/catalogs', { plantId }), [plantId, tick])
  const issues = useLoad(() => biz.get(ROOT + '/issues', { plantId }), [plantId, tick])
  const returns = useLoad(() => biz.get(ROOT + '/returns', { plantId }), [plantId, tick])
  const replenish = useLoad(() => biz.get(ROOT + '/replenish', { plantId }), [plantId, tick])
  const states = { catalogs, issues, returns, replenish }
  const rows = key => states[key].data?.list || []
  const plantName = id => plants.find(p => Number(p.id) === Number(id))?.shortName || plants.find(p => Number(p.id) === Number(id))?.name || '—'
  const catalogName = id => rows('catalogs').find(x => Number(x.id) === Number(id))?.partName || '—'
  const issueName = id => rows('issues').find(x => Number(x.id) === Number(id))?.orderNo || '—'
  const current = states[tab]
  const availableCatalogs = useMemo(() => rows('catalogs').filter(x => !form.plantId || Number(x.plantId) === Number(form.plantId)), [catalogs.data, form.plantId])
  const availableIssues = useMemo(() => rows('issues').filter(x => x.status === '已出库待还旧' && (!form.plantId || Number(x.plantId) === Number(form.plantId))), [issues.data, form.plantId])

  const openCreate = kind => {
    const defaultPlant = plantId || (plants[0]?.id ? String(plants[0].id) : '')
    const base = { plantId: defaultPlant }
    if (kind === 'catalogs') Object.assign(base, { partCode: '', partName: '', abcClass: 'A类关键', safeStock: '', onHandQty: '', unitCostYuan: '' })
    if (kind === 'issues') Object.assign(base, { catalogId: '', orderNo: '', workOrderNo: '', issueQty: '', requireOldReturn: false })
    if (kind === 'returns') Object.assign(base, { issueId: '', returnNo: '', oldSerialNo: '', scrapDisposal: '返修' })
    if (kind === 'replenish') Object.assign(base, { catalogId: '', reqNo: '', requestQty: '', estAmountYuan: '' })
    setForm(base)
    setModal({ kind, row: null })
  }

  const openApprove = (kind, row) => {
    setForm({ approver: '' })
    setModal({ kind, row, action: 'approve' })
  }

  const save = async () => {
    const data = payload(form)
    if (!data.plantId && !modal.row) { toast.err('请选择归属厂站'); return }
    if (!modal.action && modal.kind === 'issues' && !data.catalogId) { toast.err('请选择备件'); return }
    if (!modal.action && modal.kind === 'returns' && !data.issueId) { toast.err('请选择待还旧领用单'); return }
    if (!modal.action && modal.kind === 'replenish' && !data.catalogId) { toast.err('请选择备件'); return }
    const ok = await run(async () => {
      const path = modal.action === 'approve' ? ROOT + '/' + modal.kind + '/' + modal.row.id + '/approve' : ROOT + '/' + modal.kind
      await (modal.action === 'approve' ? biz.put(path, data) : biz.post(path, data))
    }, modal.action === 'approve' ? '审批已完成' : '记录已保存')
    if (ok) { setModal(null); setTick(v => v + 1) }
  }

  const columns = {
    catalogs: [cell('plantId', '厂站', r => plantName(r.plantId)), cell('partCode', '备件编码'), cell('partName', '备件名称'), cell('abcClass', 'ABC分类'), cell('safeStock', '安全库存'), cell('onHandQty', '现有库存'), cell('unitCostYuan', '单价（元）'), cell('status', '状态', r => <Status value={r.status} />)],
    issues: [cell('plantId', '厂站', r => plantName(r.plantId)), cell('orderNo', '领用单号'), cell('workOrderNo', '工单号'), cell('catalogId', '备件', r => catalogName(r.catalogId)), cell('issueQty', '领用数量'), cell('requireOldReturn', '需还旧', r => r.requireOldReturn ? '是' : '否'), cell('applicant', '申请人'), cell('approver', '审批人'), cell('status', '状态', r => <Status value={r.status} />), cell('op', '办理', r => r.status === '待审批' ? <Btn sm kind="pri" onClick={() => openApprove('issues', r)}>审批</Btn> : null)],
    returns: [cell('plantId', '厂站', r => plantName(r.plantId)), cell('issueId', '关联领用单', r => issueName(r.issueId)), cell('returnNo', '还旧单号'), cell('oldSerialNo', '旧件序列号'), cell('scrapDisposal', '处置方式'), cell('receiver', '核收人'), cell('returnedAt', '核收时间', r => r.returnedAt ? String(r.returnedAt).slice(0, 16).replace('T', ' ') : '—')],
    replenish: [cell('plantId', '厂站', r => plantName(r.plantId)), cell('catalogId', '备件', r => catalogName(r.catalogId)), cell('reqNo', '补货单号'), cell('requestQty', '申请数量'), cell('estAmountYuan', '估算金额（元）'), cell('proposer', '申请人'), cell('approver', '审批人'), cell('status', '状态', r => <Status value={r.status} />), cell('op', '办理', r => r.status === '待审批' ? <Btn sm kind="pri" onClick={() => openApprove('replenish', r)}>审批</Btn> : null)],
  }

  const formBody = () => {
    if (modal.action === 'approve') return <Field label="审批人" req><Input value={form.approver || ''} onChange={v => setForm(f => ({ ...f, approver: v }))} placeholder="当前登录人姓名" /></Field>
    if (modal.kind === 'catalogs') return <><Field label="备件编码" req><Input value={form.partCode} onChange={v => setForm(f => ({ ...f, partCode: v }))} /></Field><Field label="备件名称" req><Input value={form.partName} onChange={v => setForm(f => ({ ...f, partName: v }))} /></Field><Field label="ABC分类" req><Select value={form.abcClass} options={['A类关键', 'B类重要', 'C类通用']} onChange={v => setForm(f => ({ ...f, abcClass: v }))} /></Field><Field label="安全库存" req><Input type="number" min="0" value={form.safeStock} onChange={v => setForm(f => ({ ...f, safeStock: v }))} /></Field><Field label="现有库存" req><Input type="number" min="0" value={form.onHandQty} onChange={v => setForm(f => ({ ...f, onHandQty: v }))} /></Field><Field label="单价（元）" req><Input type="number" min="0" step="0.01" value={form.unitCostYuan} onChange={v => setForm(f => ({ ...f, unitCostYuan: v }))} /></Field></>
    if (modal.kind === 'issues') return <><Field label="备件" req><Select value={form.catalogId} all="请选择" options={availableCatalogs.map(x => ({ v: String(x.id), n: x.partName + '（' + x.partCode + '）' }))} onChange={v => setForm(f => ({ ...f, catalogId: v }))} /></Field><Field label="领用单号" req><Input value={form.orderNo} onChange={v => setForm(f => ({ ...f, orderNo: v }))} /></Field><Field label="关联工单号"><Input value={form.workOrderNo} onChange={v => setForm(f => ({ ...f, workOrderNo: v }))} /></Field><Field label="领用数量" req><Input type="number" min="1" value={form.issueQty} onChange={v => setForm(f => ({ ...f, issueQty: v }))} /></Field><Check checked={form.requireOldReturn} onChange={v => setForm(f => ({ ...f, requireOldReturn: v }))}>申请时要求归还旧件（A类关键由服务端强制）</Check></>
    if (modal.kind === 'returns') return <><Field label="待还旧领用单" req><Select value={form.issueId} all="请选择" options={availableIssues.map(x => ({ v: String(x.id), n: x.orderNo + '（' + catalogName(x.catalogId) + '）' }))} onChange={v => setForm(f => ({ ...f, issueId: v }))} /></Field><Field label="还旧单号" req><Input value={form.returnNo} onChange={v => setForm(f => ({ ...f, returnNo: v }))} /></Field><Field label="旧件序列号" req><Input value={form.oldSerialNo} onChange={v => setForm(f => ({ ...f, oldSerialNo: v }))} /></Field><Field label="处置方式" req><Select value={form.scrapDisposal} options={['返修', '报废入库']} onChange={v => setForm(f => ({ ...f, scrapDisposal: v }))} /></Field></>
    return <><Field label="备件" req><Select value={form.catalogId} all="请选择" options={availableCatalogs.map(x => ({ v: String(x.id), n: x.partName + '（' + x.partCode + '）' }))} onChange={v => setForm(f => ({ ...f, catalogId: v }))} /></Field><Field label="补货单号" req><Input value={form.reqNo} onChange={v => setForm(f => ({ ...f, reqNo: v }))} /></Field><Field label="申请数量" req><Input type="number" min="1" value={form.requestQty} onChange={v => setForm(f => ({ ...f, requestQty: v }))} /></Field><Field label="估算金额（元）" req><Input type="number" min="0" step="0.01" value={form.estAmountYuan} onChange={v => setForm(f => ({ ...f, estAmountYuan: v }))} /></Field></>
  }

  return <div className="biz-page"><div className="biz-page-hd"><h2>关键机电备件安全库存与以旧换新</h2></div><div className="biz-stats"><Stat k="备件目录" v={rows('catalogs').length} /><Stat k="低库存预警" v={rows('catalogs').filter(x => x.status === '低库存预警').length} tone="red" /><Stat k="待审批领用" v={rows('issues').filter(x => x.status === '待审批').length} tone="orange" /><Stat k="待审批补货" v={rows('replenish').filter(x => x.status === '待审批').length} tone="orange" /></div><FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(v => v + 1)}>刷新</Btn></FilterBar><Tabs items={tabs} value={tab} onChange={setTab} /><Card title={labels[tab]} ext={<Btn kind="pri" onClick={() => openCreate(tab)}>新增记录</Btn>}>{current.error && <div className="biz-alert biz-err">加载失败：{current.error}</div>}<Table columns={columns[tab]} rows={rows(tab)} loading={current.loading} empty="暂无记录" /></Card>{modal && <Modal title={modal.action === 'approve' ? '审批' + labels[modal.kind] : '新增' + labels[modal.kind]} onClose={() => !busy && setModal(null)} footer={<><Btn kind="err" onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}>{!modal.row && <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={String(form.plantId || '')} onChange={v => setForm(f => ({ ...f, plantId: v, catalogId: '', issueId: '' }))} /></Field>}{formBody()}</Modal>}</div>
}
