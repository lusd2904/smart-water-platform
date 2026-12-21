import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Select, PlantSelect, FilterBar } from './kit'

const STATUS_TEXT = {
  正常受控: '正常受控', 超标整改: '超标整改',
  允许上岗: '允许上岗', 锁定调离: '锁定调离',
  在库: '在库', 已过期: '已过期', 耗尽: '耗尽',
}
const statusLabel = value => STATUS_TEXT[value] || '其他状态'
const TABS = [
  { k: 'posts', n: '危害岗位' },
  { k: 'monitors', n: '场所监测' },
  { k: 'exams', n: '健康体检' },
  { k: 'ppe', n: '防护装备' },
]

export default function OccHealthSafetyOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('posts')
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState(false)
  const [issuing, setIssuing] = useState(false)
  const [form, setForm] = useState({})
  const [run, busy] = useAct()

  const load = useLoad(async () => {
    const params = plantId ? { plantId } : {}
    const [posts, monitors, exams, ppe, logs] = await Promise.all(
      ['posts', 'monitors', 'exams', 'ppe', 'ppe-logs'].map(x => biz.get('/t73-occ-health/' + x, params)),
    )
    return {
      posts: posts?.list || [],
      monitors: monitors?.list || [],
      exams: exams?.list || [],
      ppe: ppe?.list || [],
      logs: logs?.list || [],
    }
  }, [plantId])

  const rows = load.data?.[tab] || []
  const postOptions = useMemo(
    () => (load.data?.posts || [])
      .filter(x => !form.plantId || String(x.plantId) === String(form.plantId))
      .map(x => ({ v: String(x.id), n: x.postName + '（' + x.postCode + '）' })),
    [load.data, form.plantId],
  )

  const open = () => {
    setIssuing(false)
    setForm({ plantId: String(plantId || plants[0]?.id || ''), hazardFactor: '氯气', examType: '在岗期间', conclusion: '正常', examinedAt: '', expiryDate: '' })
    setModal(true)
  }
  const close = () => { if (!busy) setModal(false) }

  const save = async () => {
    const payload = {
      ...form,
      plantId: Number(form.plantId),
      postId: form.postId ? Number(form.postId) : undefined,
      ppeIssueId: form.ppeIssueId ? Number(form.ppeIssueId) : undefined,
      limitVal: form.limitVal === '' || form.limitVal === undefined ? undefined : Number(form.limitVal),
      measuredVal: form.measuredVal === '' || form.measuredVal === undefined ? undefined : Number(form.measuredVal),
      stockQty: form.stockQty === '' || form.stockQty === undefined ? undefined : Number(form.stockQty),
      qty: form.qty === '' || form.qty === undefined ? undefined : Number(form.qty),
    }
    if (form.examinedAt) payload.examinedAt = new Date(form.examinedAt + 'T00:00:00Z').toISOString()
    else delete payload.examinedAt
    if (form.expiryDate) payload.expiryDate = new Date(form.expiryDate + 'T00:00:00Z').toISOString()
    else delete payload.expiryDate

    const path = issuing ? 'ppe-logs' : tab
    const ok = await run(() => biz.post('/t73-occ-health/' + path, payload), '保存成功')
    if (ok) { setModal(false); load.reload() }
  }

  const unlock = async row => {
    const ok = await run(() => biz.put('/t73-occ-health/' + (tab === 'posts' ? 'posts' : 'exams') + '/' + row.id + '/unlock', {}), '操作成功')
    if (ok) load.reload()
  }

  const columns = useMemo(() => {
    if (tab === 'posts') return [
      { k: 'postCode', t: '岗位编码' },
      { k: 'postName', t: '岗位名称' },
      { k: 'hazardFactor', t: '危害因素' },
      { k: 'limitVal', t: '法定限值', num: true },
      { k: 'unit', t: '单位' },
      { k: 'status', t: '状态', r: r => <Tag c={r.status === '超标整改' ? 'red' : 'green'}>{statusLabel(r.status)}</Tag> },
      { k: 'actions', t: '操作', r: r => r.status === '超标整改' ? <Btn sm disabled={busy} onClick={() => unlock(r)}>复测解锁</Btn> : '--' },
    ]
    if (tab === 'monitors') return [
      { k: 'monitorNo', t: '监测单号' },
      { k: 'postId', t: '岗位编号', num: true },
      { k: 'measuredVal', t: '实测值', num: true },
      { k: 'passed', t: '结果', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格' : '超标'}</Tag> },
      { k: 'monitor', t: '监测人', r: r => r.monitor || '--' },
    ]
    if (tab === 'exams') return [
      { k: 'examNo', t: '体检单号' },
      { k: 'employeeName', t: '员工' },
      { k: 'examType', t: '类型' },
      { k: 'conclusion', t: '结论' },
      { k: 'qualification', t: '上岗资格', r: r => <Tag c={r.qualification === '锁定调离' ? 'red' : 'green'}>{statusLabel(r.qualification)}</Tag> },
      { k: 'actions', t: '操作', r: r => r.qualification === '锁定调离' ? <Btn sm disabled={busy} onClick={() => unlock(r)}>复查解禁</Btn> : '--' },
    ]
    return [
      { k: 'equipmentCode', t: '装备编码' },
      { k: 'equipmentName', t: '装备名称' },
      { k: 'stockQty', t: '库存', num: true },
      { k: 'expiryDate', t: '有效期至', r: r => r.expiryDate ? new Date(r.expiryDate).toLocaleDateString('zh-CN') : '未设置' },
      { k: 'status', t: '状态', r: r => <Tag c={r.status === '在库' ? 'green' : r.status === '已过期' ? 'red' : 'gray'}>{statusLabel(r.status)}</Tag> },
      { k: 'actions', t: '操作', r: r => <Btn sm disabled={busy || r.status !== '在库' || Number(r.stockQty) <= 0} onClick={() => { setIssuing(true); setForm({ plantId: String(r.plantId), ppeIssueId: String(r.id), issueNo: '', employeeName: '', qty: '1' }); setModal(true) }}>发放</Btn> },
    ]
  }, [tab, busy])

  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2 className="biz-page-t">职业健康与防护作业</h2><div className="biz-page-s">危害监测锁定、体检复查解禁与 PPE 效期防超发闭环</div></div></div>
    <Tabs items={TABS} value={tab} onChange={setTab} />
    <FilterBar right={<><Btn onClick={() => load.reload()}>刷新</Btn><Btn kind="pri" onClick={open}>新增记录</Btn></>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </FilterBar>
    {load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}
    <Card title={TABS.find(x => x.k === tab)?.n}>
      <Table columns={columns} rows={rows} loading={load.loading} empty="暂无记录" />
    </Card>
    {modal && <Modal title={issuing ? '登记装备发放' : '新增业务记录'} onClose={close} footer={<><Btn disabled={busy} onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      {issuing
        ? <Field label="厂站"><Input value={plants.find(p => String(p.id) === String(form.plantId))?.shortName || plants.find(p => String(p.id) === String(form.plantId))?.name || String(form.plantId || '')} disabled /></Field>
        : <Field label="厂站" req><PlantSelect plants={plants} all={false} value={String(form.plantId || '')} onChange={v => setForm({ ...form, plantId: v, postId: '' })} /></Field>}
      {issuing && <><Field label="发放单号" req><Input value={form.issueNo || ''} onChange={v => setForm({ ...form, issueNo: v })} /></Field><Field label="领用员工" req><Input value={form.employeeName || ''} onChange={v => setForm({ ...form, employeeName: v })} /></Field><Field label="发放数量" req><Input type="number" min="1" value={form.qty || ''} onChange={v => setForm({ ...form, qty: v })} /></Field></>}
      {!issuing && tab === 'posts' && <><Field label="岗位编码" req><Input value={form.postCode || ''} onChange={v => setForm({ ...form, postCode: v })} /></Field><Field label="岗位名称" req><Input value={form.postName || ''} onChange={v => setForm({ ...form, postName: v })} /></Field><Field label="危害因素"><Select value={form.hazardFactor || '氯气'} options={['氯气', '硫化氢', '噪声', '粉尘']} onChange={v => setForm({ ...form, hazardFactor: v })} /></Field><Field label="法定限值" req><Input type="number" value={form.limitVal || ''} onChange={v => setForm({ ...form, limitVal: v })} /></Field><Field label="单位"><Input value={form.unit || ''} onChange={v => setForm({ ...form, unit: v })} /></Field></>}
      {!issuing && tab === 'monitors' && <><Field label="岗位" req><Select all="请选择岗位" value={String(form.postId || '')} options={postOptions} onChange={v => setForm({ ...form, postId: v })} /></Field><Field label="监测单号" req><Input value={form.monitorNo || ''} onChange={v => setForm({ ...form, monitorNo: v })} /></Field><Field label="实测值" req><Input type="number" value={form.measuredVal || ''} onChange={v => setForm({ ...form, measuredVal: v })} /></Field></>}
      {!issuing && tab === 'exams' && <><Field label="岗位" req><Select all="请选择岗位" value={String(form.postId || '')} options={postOptions} onChange={v => setForm({ ...form, postId: v })} /></Field><Field label="员工姓名" req><Input value={form.employeeName || ''} onChange={v => setForm({ ...form, employeeName: v })} /></Field><Field label="员工编号" req><Input value={form.employeeCode || ''} onChange={v => setForm({ ...form, employeeCode: v })} /></Field><Field label="体检单号" req><Input value={form.examNo || ''} onChange={v => setForm({ ...form, examNo: v })} /></Field><Field label="体检类型"><Select value={form.examType || '在岗期间'} options={['上岗前', '在岗期间', '复查']} onChange={v => setForm({ ...form, examType: v })} /></Field><Field label="结论"><Select value={form.conclusion || '正常'} options={['正常', '职业禁忌症', '疑似职业病']} onChange={v => setForm({ ...form, conclusion: v })} /></Field><Field label="检查日期" req><Input type="date" value={form.examinedAt || ''} onChange={v => setForm({ ...form, examinedAt: v })} /></Field></>}
      {!issuing && tab === 'ppe' && <><Field label="装备编码" req><Input value={form.equipmentCode || ''} onChange={v => setForm({ ...form, equipmentCode: v })} /></Field><Field label="装备名称" req><Input value={form.equipmentName || ''} onChange={v => setForm({ ...form, equipmentName: v })} /></Field><Field label="库存数量" req><Input type="number" min="0" value={form.stockQty || ''} onChange={v => setForm({ ...form, stockQty: v })} /></Field><Field label="有效期"><Input type="date" value={form.expiryDate || ''} onChange={v => setForm({ ...form, expiryDate: v })} /></Field></>}
    </Modal>}
  </div>
}
