import React, { useEffect, useMemo, useState } from 'react'
import { biz, usePlants, useLoad, useAct, Tabs, FilterBar, PlantSelect, Table, Btn, Modal, Field, Input, Area, Select, toast } from './kit'

const TABS = [{ k: 'catalogs', n: '数据目录' }, { k: 'share-reqs', n: '共享审批' }, { k: 'tokens', n: '令牌配额' }, { k: 'audit-logs', n: '水印审计' }]
const EMPTY = { plantId: '', catalogId: '', catalogCode: '', datasetName: '', secLevel: '一般数据', hasPII: false, ownerDept: '', reqNo: '', consumerName: '', purpose: '', maskRule: '', maxCalls: '100', applicant: '', approver: '', calledBy: '', reason: '' }
export default function DataPrivacyShareOps() {
  const plants = usePlants(); const [plantId, setPlantId] = useState(''); const [tab, setTab] = useState('catalogs'); const [modal, setModal] = useState(null); const [form, setForm] = useState(null); const [run, busy] = useAct()
  const st = useLoad(() => biz.get('/t69-data-privacy/' + tab, { plantId }), [tab, plantId])
  const catalogs = useLoad(() => biz.get('/t69-data-privacy/catalogs', { plantId }), [plantId]); const requests = useLoad(() => biz.get('/t69-data-privacy/share-reqs', { plantId }), [plantId]); const tokens = useLoad(() => biz.get('/t69-data-privacy/tokens', { plantId }), [plantId])
  const rows = st.data?.list || []; const catRows = catalogs.data?.list || []
  useEffect(() => { if (!plantId && plants.length) setPlantId(String(plants[0].id)) }, [plantId, plants])
  const refresh = () => { st.reload(); catalogs.reload(); requests.reload(); tokens.reload() }
  const open = kind => { setForm({ ...EMPTY, plantId: plantId || String(plants[0]?.id || '') }); setModal(kind) }
  const update = (key, value) => setForm(f => f ? { ...f, [key]: value, ...(key === 'plantId' ? { catalogId: '' } : {}) } : f)
  const submit = async () => { if (!form) return; if (!form.plantId) { toast.err('请先选择厂站'); return } const f = form; const base = '/t69-data-privacy'; let ok
    if (modal === 'catalog') ok = await run(() => biz.post(base + '/catalogs', { ...f, plantId: Number(f.plantId), hasPII: !!f.hasPII }), '目录已保存')
    if (modal === 'request') ok = await run(() => biz.post(base + '/share-reqs', { ...f, plantId: Number(f.plantId), catalogId: Number(f.catalogId), maxCalls: Number(f.maxCalls) }), '申请已提交')
    if (modal === 'approve') ok = await run(() => biz.put(base + '/share-reqs/' + f.id + '/approve', { approver: f.approver }), '已审批并签发令牌')
    if (modal === 'consume') ok = await run(() => biz.post(base + '/tokens/' + f.id + '/consume', { calledBy: f.calledBy }), '调用审计已记录')
    if (modal === 'revoke') ok = await run(() => biz.put(base + '/tokens/' + f.id + '/revoke', { reason: f.reason }), '令牌已吊销')
    if (ok) { setModal(null); setForm(null); refresh() }
  }
  const columns = useMemo(() => {
    if (tab === 'catalogs') return [{ k: 'catalogCode', t: '目录编码' }, { k: 'datasetName', t: '数据集' }, { k: 'secLevel', t: '分类级别' }, { k: 'hasPII', t: '含个人信息', r: row => row.hasPII ? '是' : '否' }, { k: 'ownerDept', t: '责任部门' }]
    if (tab === 'share-reqs') return [{ k: 'reqNo', t: '申请编号' }, { k: 'consumerName', t: '使用方' }, { k: 'purpose', t: '用途' }, { k: 'maskRule', t: '脱敏策略' }, { k: 'maxCalls', t: '配额', num: true }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: row => row.status === '待审批' ? <Btn kind="pri" sm onClick={() => { setForm({ ...EMPTY, plantId: String(row.plantId), id: row.id }); setModal('approve') }}>审批签发</Btn> : '' }]
    if (tab === 'tokens') return [{ k: 'tokenCode', t: '令牌掩码' }, { k: 'watermarkTag', t: '水印标签' }, { k: 'usedCalls', t: '已用', num: true }, { k: 'maxCalls', t: '总配额', num: true }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: row => row.status === '生效中' ? <><Btn sm onClick={() => { setForm({ ...EMPTY, plantId: String(row.plantId), id: row.id }); setModal('consume') }}>模拟调用</Btn><Btn sm kind="danger" onClick={() => { setForm({ ...EMPTY, plantId: String(row.plantId), id: row.id }); setModal('revoke') }}>吊销</Btn></> : '' }]
    return [{ k: 'consumerName', t: '使用方' }, { k: 'watermarkTag', t: '水印标签' }, { k: 'calledBy', t: '调用人' }, { k: 'calledAt', t: '调用时间' }]
  }, [tab])
  return <div className="biz-page"><div className="biz-page-hd"><div><h1>数据分类分级与共享脱敏</h1><p className="biz-muted">核心数据禁止共享；重要数据及个人信息必须脱敏；令牌配额原子扣减并追踪水印。</p></div></div>
    <Tabs items={TABS} value={tab} onChange={setTab} />
    <FilterBar right={<><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /><Btn onClick={refresh}>刷新</Btn>{tab === 'catalogs' && <Btn kind="pri" onClick={() => open('catalog')}>新增目录</Btn>}{tab === 'share-reqs' && <Btn kind="pri" onClick={() => open('request')}>新增共享申请</Btn>}</>} />
    {(st.error || catalogs.error || requests.error || tokens.error) && <div className="biz-alert biz-err">加载失败：{st.error || catalogs.error || requests.error || tokens.error}</div>}
    <Table columns={columns} rows={rows} empty="暂无记录" />
    {modal && form && <Modal title={{ catalog: '新增数据目录', request: '新增共享申请', approve: '审批签发令牌', consume: '模拟调用', revoke: '吊销令牌' }[modal]} onClose={() => { setModal(null); setForm(null) }} footer={<><Btn onClick={() => { setModal(null); setForm(null) }}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>确认</Btn></>}>
      <Field label="厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => update('plantId', v)} plants={plants} /></Field>
      {modal === 'catalog' && <><Field label="目录编码" req><Input value={form.catalogCode} onChange={v => update('catalogCode', v)} /></Field><Field label="数据集名称" req><Input value={form.datasetName} onChange={v => update('datasetName', v)} /></Field><Field label="分类级别" req><Select value={form.secLevel} onChange={v => update('secLevel', v)} options={['一般数据', '重要数据', '核心数据']} /></Field><Field label="含个人信息"><input type="checkbox" checked={form.hasPII} onChange={e => update('hasPII', e.target.checked)} /></Field><Field label="责任部门"><Input value={form.ownerDept} onChange={v => update('ownerDept', v)} /></Field></>}
      {modal === 'request' && <><Field label="数据目录" req><Select value={form.catalogId} onChange={v => update('catalogId', v)} all="请选择" options={catRows.filter(x => String(x.plantId) === form.plantId).map(x => ({ v: String(x.id), n: x.datasetName + ' · ' + x.secLevel }))} /></Field><Field label="申请编号"><Input value={form.reqNo} onChange={v => update('reqNo', v)} /></Field><Field label="使用方" req><Input value={form.consumerName} onChange={v => update('consumerName', v)} /></Field><Field label="申请人" req><Input value={form.applicant} onChange={v => update('applicant', v)} /></Field><Field label="用途" req><Area value={form.purpose} onChange={v => update('purpose', v)} /></Field><Field label="脱敏策略"><Area value={form.maskRule} onChange={v => update('maskRule', v)} /></Field><Field label="最大调用次数" req><Input type="number" value={form.maxCalls} onChange={v => update('maxCalls', v)} /></Field></>}
      {modal === 'approve' && <Field label="审批人" req><Input value={form.approver} onChange={v => update('approver', v)} /></Field>}{modal === 'consume' && <Field label="调用人" req><Input value={form.calledBy} onChange={v => update('calledBy', v)} /></Field>}{modal === 'revoke' && <Field label="吊销原因" req><Area value={form.reason} onChange={v => update('reason', v)} /></Field>}
    </Modal>}</div>
}
