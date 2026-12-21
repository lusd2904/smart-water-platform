import React, { useState } from 'react'
import { biz, useLoad, usePlants, useAct, toast, Card, Stat, Table, Tag, Tabs, FilterBar, PlantSelect, Btn, Modal, Field, Input, Area, Select, Check, fmtN, fmtT, Loading } from './kit'
const rows = s => Array.isArray(s.data) ? s.data : []
const names = { testing: ['orange', '测试中'], passed: ['green', '验收通过'], blocked: ['red', '验收阻断'], pending: ['gray', '待验收'], failed: ['red', '未通过'], open: ['red', '待整改'], closed: ['green', '整改完成'], processing: ['orange', '整改中'], high: ['red', '高风险'], medium: ['orange', '中风险'], low: ['blue', '低风险'], toxic: ['red', '剧毒化学品'], precursor: ['red', '易制毒化学品'], corrosive: ['orange', '腐蚀品'], general: ['blue', '一般危化品'], inbound: ['green', '入库'], outbound: ['orange', '领用出库'], '整改中': ['orange', '整改中'], '剧毒化学品': ['red', '剧毒化学品'], '易制毒化学品': ['red', '易制毒化学品'], '腐蚀品': ['orange', '腐蚀品'], '一般危化品': ['blue', '一般危化品'] }
const tag = v => { const m = names[v] || ['gray', '待确认']; return <Tag c={m[0]}>{m[1]}</Tag> }
export default function SecurityComplianceOps() {
  const [tab, setTab] = useState('chem')
  const [plantId, setPlantId] = useState('')
  const plants = usePlants()
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()
  const lots = useLoad(() => biz.get('/t60-hazchem/lots', { plantId }), [plantId])
  const txns = useLoad(() => biz.get('/t60-hazchem/transactions', { plantId }), [plantId])
  const matrix = useLoad(() => biz.get('/t60-compliance/matrix', { plantId }), [plantId])
  const checks = useLoad(() => biz.get('/t60-compliance/checks', { plantId }), [plantId])
  const summary = useLoad(() => biz.get('/t60-compliance/summary', { plantId }), [plantId])
  const refresh = () => [lots, txns, matrix, checks, summary].forEach(s => s.reload())
  const set = (k, v) => setEditing(e => ({ ...e, form: { ...e.form, [k]: v } }))
  const openTxn = (r, txnType) => setEditing({ kind: 'txn', form: { plantId: String(r.plantId), lotNo: r.lotNo, txnType, quantity: '', zoneCode: r.zoneCode, operatorOne: '', operatorTwo: '', note: '' } })
  const save = async () => {
    const { kind, form: f } = editing
    let result
    if (kind === 'txn') {
      if (!(Number(f.quantity) > 0) || !f.zoneCode.trim() || !f.operatorOne.trim()) return toast.err('请填写正数数量、储区和操作人员')
      result = await run(() => biz.post('/t60-hazchem/transactions', { ...f, plantId: Number(f.plantId), quantity: Number(f.quantity) }), '危化品流转已登记')
    } else {
      result = await run(() => biz.put('/t60-compliance/' + (kind === 'matrix' ? 'matrix/' : 'checks/') + f.id, f), kind === 'matrix' ? '兼容验收已更新' : '整改进度已更新')
    }
    if (result) { setEditing(null); refresh() }
  }
  const table = (st, columns, empty) => st.error ? <Loading st={st} /> : <Table loading={st.loading} rows={rows(st)} columns={columns} empty={empty} />
  const f = editing?.form
  return <div className="biz-page">
    <div className="biz-stats">
      <Stat k="危化品批次数" v={lots.data == null || lots.error ? '--' : rows(lots).length} />
      <Stat k="兼容验收通过" v={matrix.data == null || matrix.error ? '--' : rows(matrix).filter(r => r.status === 'passed').length} tone="green" />
      <Stat k="合规控制项" v={summary.error ? '--' : summary.data?.total ?? '--'} tone="aqua" />
      <Stat k="上线阻断项" v={summary.error ? '--' : summary.data?.blockers ?? '--'} tone="red" />
    </div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'chem', n: '危化品全生命周期' }, { k: 'matrix', n: '信创兼容验收' }, { k: 'checks', n: '等保三级与商密评' }]} />
    <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
    {tab === 'chem' && <>
      <Card title="危化品批次台账" sub="入库校验安全技术说明书与储区相容；领用执行双人双签">{table(lots, [{ t: '批次', k: 'lotNo' }, { t: '化学品名称', k: 'name' }, { t: '化学文摘登记号', k: 'casNo' }, { t: '联合国编号', k: 'unNo' }, { t: '危险类别', r: r => tag(r.hazardLevel) }, { t: '说明书有效期', r: r => fmtT(r.sdsExpiresAt) }, { t: '公安备案号', r: r => r.policeFilingNo || '--' }, { t: '一书一签', r: r => <Tag c={r.oneBookIssued && r.oneLabelIssued ? 'green' : 'red'}>{r.oneBookIssued && r.oneLabelIssued ? '已发放' : '待补齐'}</Tag> }, { t: '储区', k: 'zoneCode' }, { t: '库存量', r: r => fmtN(r.quantity) }, { k: 'op', t: '操作', r: r => <><Btn sm onClick={() => openTxn(r, 'inbound')}>入库</Btn><Btn sm onClick={() => openTxn(r, 'outbound')}>双签领用</Btn></> }], '暂无危化品批次')}</Card>
      <Card title="入库与领用记录">{table(txns, [{ t: '批次', k: 'lotNo' }, { t: '流转类型', r: r => tag(r.txnType) }, { t: '数量', r: r => fmtN(r.quantity) }, { t: '储区', k: 'zoneCode' }, { t: '操作人一', k: 'operatorOne' }, { t: '操作人二', k: 'operatorTwo' }, { t: '备注', k: 'note' }], '暂无危化品流转记录')}</Card>
    </>}
    {tab === 'matrix' && <Card title="国产化软硬件兼容验收" sub="通过验收须具备有效签章测试报告">{table(matrix, [{ t: '系统平台', k: 'platform' }, { t: '数据库', k: 'database' }, { t: '版本批次', k: 'version' }, { t: '验收状态', r: r => tag(r.status) }, { t: '签章报告', r: r => r.reportSigned && r.reportFile ? r.reportFile : '--' }, { t: '验收记录', k: 'acceptanceNote' }, { k: 'op', t: '操作', r: r => <Btn sm onClick={() => setEditing({ kind: 'matrix', form: { ...r } })}>更新验收</Btn> }], '暂无兼容验收记录')}</Card>}
    {tab === 'checks' && <Card title="等保三级与商密评差距整改">{table(checks, [{ t: '框架', k: 'framework' }, { t: '控制项', k: 'controlCode' }, { t: '检查内容', k: 'controlName' }, { t: '差距等级', r: r => tag(r.gapLevel) }, { t: '上线阻断', r: r => <Tag c={r.blockRelease ? 'red' : 'gray'}>{r.blockRelease ? '是' : '否'}</Tag> }, { t: '整改状态', r: r => tag(r.status) }, { t: '责任人', k: 'owner' }, { t: '整改期限', k: 'dueDate' }, { t: '整改措施', k: 'remediation' }, { k: 'op', t: '操作', r: r => <Btn sm onClick={() => setEditing({ kind: 'check', form: { ...r } })}>更新整改</Btn> }], '暂无合规控制项')}</Card>}
    {editing && <Modal title={editing.kind === 'txn' ? (f.txnType === 'inbound' ? '危化品入库' : '危化品双人双签领用') : editing.kind === 'matrix' ? '更新信创兼容验收' : '更新差距整改'} onClose={() => !busy && setEditing(null)} footer={<><Btn disabled={busy} onClick={() => setEditing(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <div className="biz-form">
        {editing.kind === 'txn' ? <>
          <Field label="所属厂站"><Select value={f.plantId} disabled options={plants.map(p => ({ v: String(p.id), n: p.shortName || p.name }))} onChange={() => {}} /></Field>
          <Field label="批次"><Input value={f.lotNo} readOnly onChange={() => {}} /></Field>
          <Field label="数量" req><Input type="number" min="0.01" step="0.01" value={f.quantity} onChange={v => set('quantity', v)} /></Field>
          <Field label="储区" req><Input value={f.zoneCode} onChange={v => set('zoneCode', v)} /></Field>
          <Field label="操作人一" req><Input value={f.operatorOne} onChange={v => set('operatorOne', v)} /></Field>
          <Field label="操作人二" req={f.txnType === 'outbound'}><Input value={f.operatorTwo} onChange={v => set('operatorTwo', v)} /></Field>
          <Field label="备注" full><Area value={f.note} onChange={v => set('note', v)} /></Field>
        </> : editing.kind === 'matrix' ? <>
          <Field label="验收状态"><Select value={f.status} onChange={v => set('status', v)} options={[{ v: 'testing', n: '测试中' }, { v: 'passed', n: '验收通过' }, { v: 'blocked', n: '验收阻断' }]} /></Field>
          <Field label="报告文件"><Input value={f.reportFile} onChange={v => set('reportFile', v)} /></Field>
          <Field label="报告签章"><Check checked={f.reportSigned} onChange={v => set('reportSigned', v)}>报告已有效签章</Check></Field>
          <Field label="验收记录" full><Area value={f.acceptanceNote} onChange={v => set('acceptanceNote', v)} /></Field>
        </> : <>
          <Field label="整改状态"><Select value={f.status === '整改中' ? 'processing' : f.status} onChange={v => set('status', v)} options={[{ v: 'open', n: '待整改' }, { v: 'processing', n: '整改中' }, { v: 'closed', n: '整改完成' }]} /></Field>
          <Field label="责任人"><Input value={f.owner} onChange={v => set('owner', v)} /></Field>
          <Field label="整改期限"><Input type="date" value={f.dueDate} onChange={v => set('dueDate', v)} /></Field>
          <Field label="整改措施" full><Area value={f.remediation} onChange={v => set('remediation', v)} /></Field>
          <Field label="佐证材料" full><Area value={f.evidence} onChange={v => set('evidence', v)} /></Field>
        </>}
      </div>
    </Modal>}
  </div>
}
