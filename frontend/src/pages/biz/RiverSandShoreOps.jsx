import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Select, PlantSelect, FilterBar, toast } from './kit'

const ROOT = '/t73-river-sand'
const STATUS_COLOR = {
  生效中: 'green', 禁采冻结: 'red', 已到期: 'gray', 已吊销: 'red',
  待发运: 'orange', 已核验: 'green',
  待审查: 'blue', 已审查待批: 'orange', 已批复: 'green', 已驳回: 'red',
  已查扣: 'red', 待缴款: 'orange', 已结案: 'green',
}
const statusLabel = s => STATUS_COLOR[s] ? s : '其他状态'
const TABS = [
  { k: 'permits', n: '采砂许可证' },
  { k: 'manifests', n: '电子四联单' },
  { k: 'shoreline-projects', n: '涉河岸线项目' },
  { k: 'seizures', n: '执法查扣结案' },
]
const BLANK = {
  plantId: '', station: '', permitNo: '', riverSection: '', vesselNo: '', approvedM3: '', closedStart: '06-01', closedEnd: '08-31',
  permitId: '', manifestNo: '', volumeM3: '', carrier: '', destination: '',
  projectNo: '', projectName: '', shorelineMeters: '', floodEvalDocNo: '',
  caseNo: '', vessel: '', party: '', riverLocation: '', seizedM3: '', fineAmount: '',
  reviewConclusion: '同意通过洪评审查', paymentVoucher: '',
}

export default function RiverSandShoreOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('permits')
  const [plantId, setPlantId] = useState('')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState(BLANK)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get(ROOT + '/' + tab), [tab, tick])
  const permitSt = useLoad(() => biz.get(ROOT + '/permits'), [tick])
  const allRows = st.data?.list || []
  const rows = useMemo(() => plantId ? allRows.filter(r => String(r.plantId) === String(plantId)) : allRows, [allRows, plantId])
  const permits = useMemo(() => {
    const list = permitSt.data?.list || []
    return list.filter(p => !form.plantId || String(p.plantId) === String(form.plantId))
  }, [permitSt.data, form.plantId])

  const plantName = id => {
    const p = plants.find(x => String(x.id) === String(id))
    return p?.shortName || p?.name || '--'
  }
  const set = (k, v) => setForm(old => ({ ...old, [k]: v }))
  const reloadAll = () => setTick(v => v + 1)

  const openCreate = () => {
    setForm({ ...BLANK, plantId: String(plantId || plants[0]?.id || '') })
    setModal({ kind: 'create', tab })
  }
  const openAction = (kind, row) => {
    setForm({ ...BLANK, reviewConclusion: '同意通过洪评审查', paymentVoucher: '' })
    setModal({ kind, row })
  }
  const close = () => { if (!busy) setModal(null) }

  const submit = async () => {
    if (!modal) return
    if (modal.kind === 'review') {
      const ok = await run(() => biz.put(ROOT + '/shoreline-projects/' + modal.row.id + '/review', { reviewConclusion: form.reviewConclusion.trim() }), '已完成洪评审查')
      if (ok) { setModal(null); reloadAll() }
      return
    }
    if (modal.kind === 'close') {
      if (!form.paymentVoucher.trim()) { toast.err('请填写缴款凭证号'); return }
      const ok = await run(() => biz.put(ROOT + '/seizures/' + modal.row.id + '/close', { paymentVoucher: form.paymentVoucher.trim() }), '案件已复核结案')
      if (ok) { setModal(null); reloadAll() }
      return
    }
    const p = Number(form.plantId)
    if (!p) { toast.err('请选择所属厂站'); return }
    let path = ROOT + '/' + modal.tab
    let body = { plantId: p }
    if (modal.tab === 'permits') {
      body = { ...body, station: form.station.trim(), permitNo: form.permitNo.trim(), riverSection: form.riverSection.trim(), vesselNo: form.vesselNo.trim(), approvedM3: Number(form.approvedM3), closedStart: form.closedStart.trim(), closedEnd: form.closedEnd.trim() }
    } else if (modal.tab === 'manifests') {
      if (!Number(form.permitId) || !Number(form.volumeM3)) { toast.err('请选择采砂许可并填写运砂量'); return }
      body = { ...body, permitId: Number(form.permitId), manifestNo: form.manifestNo.trim(), volumeM3: Number(form.volumeM3), carrier: form.carrier.trim(), destination: form.destination.trim() }
    } else if (modal.tab === 'shoreline-projects') {
      body = { ...body, projectNo: form.projectNo.trim(), projectName: form.projectName.trim(), riverSection: form.riverSection.trim(), shorelineMeters: Number(form.shorelineMeters), floodEvalDocNo: form.floodEvalDocNo.trim() }
    } else {
      body = { ...body, caseNo: form.caseNo.trim(), vessel: form.vessel.trim(), party: form.party.trim(), riverLocation: form.riverLocation.trim(), seizedM3: Number(form.seizedM3), fineAmount: Number(form.fineAmount) }
    }
    const ok = await run(() => biz.post(path, body), '记录已保存')
    if (ok) { setModal(null); reloadAll() }
  }

  const doPut = async (url, msg) => {
    const ok = await run(() => biz.put(url, {}), msg)
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    const stCol = { k: 'status', t: '状态', r: r => <Tag c={STATUS_COLOR[r.status] || 'gray'}>{statusLabel(r.status)}</Tag> }
    if (tab === 'permits') return [
      { k: 'permitNo', t: '许可证号' },
      { k: 'plantId', t: '厂站', r: r => plantName(r.plantId) },
      { k: 'riverSection', t: '河段' },
      { k: 'vesselNo', t: '采砂船号' },
      { k: 'approvedM3', t: '许可量（m³）', num: true },
      { k: 'usedM3', t: '已采运量（m³）', num: true },
      { k: 'closedStart', t: '禁采期', r: r => (r.closedStart && r.closedEnd) ? r.closedStart + ' ~ ' + r.closedEnd : '--' },
      stCol,
    ]
    if (tab === 'manifests') return [
      { k: 'manifestNo', t: '四联单号' },
      { k: 'plantId', t: '厂站', r: r => plantName(r.plantId) },
      { k: 'carrier', t: '运砂船/车牌' },
      { k: 'destination', t: '卸砂去向' },
      { k: 'volumeM3', t: '运砂量（m³）', num: true },
      { k: 'issuer', t: '签发人', r: r => r.issuer || '--' },
      stCol,
      { k: 'op', t: '操作', r: r => r.status === '待发运' ? <Btn sm kind="pri" disabled={busy} onClick={() => doPut(ROOT + '/manifests/' + r.id + '/verify', '联单已异人核验')}>核验</Btn> : '--' },
    ]
    if (tab === 'shoreline-projects') return [
      { k: 'projectNo', t: '项目编号' },
      { k: 'projectName', t: '项目名称' },
      { k: 'plantId', t: '厂站', r: r => plantName(r.plantId) },
      { k: 'riverSection', t: '占用河段' },
      { k: 'shorelineMeters', t: '岸线长度（m）', num: true },
      { k: 'floodEvalDocNo', t: '洪评文号', r: r => r.floodEvalDocNo || '--' },
      stCol,
      { k: 'op', t: '操作', r: r => r.status === '待审查' ? <Btn sm disabled={busy} onClick={() => openAction('review', r)}>审查</Btn> : r.status === '已审查待批' ? <Btn sm kind="pri" disabled={busy} onClick={() => doPut(ROOT + '/shoreline-projects/' + r.id + '/approve', '项目已异人批复')}>批复</Btn> : '--' },
    ]
    return [
      { k: 'caseNo', t: '案件编号' },
      { k: 'plantId', t: '厂站', r: r => plantName(r.plantId) },
      { k: 'vessel', t: '涉事船只' },
      { k: 'riverLocation', t: '河段位置' },
      { k: 'seizedM3', t: '查扣方量（m³）', num: true },
      { k: 'fineAmount', t: '拟罚款（元）', num: true },
      { k: 'paymentVoucher', t: '缴款凭证号', r: r => r.paymentVoucher || '--' },
      stCol,
      { k: 'op', t: '操作', r: r => r.status === '已查扣' ? <Btn sm disabled={busy} onClick={() => doPut(ROOT + '/seizures/' + r.id + '/payable', '已转入待缴款')}>转待缴款</Btn> : r.status === '待缴款' ? <Btn sm kind="pri" disabled={busy} onClick={() => openAction('close', r)}>复核结案</Btn> : '--' },
    ]
  }, [tab, plants, busy])

  return <div className="biz-page">
    <div className="biz-page-hd"><div><h2 className="biz-page-t">河湖采砂禁采与岸线洪评管控</h2><div className="biz-page-s">采砂许可禁采期锁、电子运砂四联单防超量、岸线洪评异人双签及执法查扣闭环</div></div></div>
    <Tabs items={TABS} value={tab} onChange={setTab} />
    <FilterBar right={<><Btn onClick={reloadAll}>刷新</Btn><Btn kind="pri" onClick={openCreate}>新增记录</Btn></>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </FilterBar>
    {st.error && <div className="biz-alert biz-err">加载失败：{st.error}</div>}
    <Card title={TABS.find(x => x.k === tab)?.n}>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无记录" />
    </Card>
    {modal && <Modal title={modal.kind === 'review' ? '洪评审查' : modal.kind === 'close' ? '执法案件复核结案' : '新增' + (TABS.find(x => x.k === modal.tab)?.n || '记录')} onClose={close} footer={<><Btn disabled={busy} onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交</Btn></>}>
      {modal.kind === 'review' && <Field label="审查结论" req><Input value={form.reviewConclusion} onChange={v => set('reviewConclusion', v)} /></Field>}
      {modal.kind === 'close' && <Field label="缴款凭证号" req><Input value={form.paymentVoucher} onChange={v => set('paymentVoucher', v)} /></Field>}
      {modal.kind === 'create' && <>
        <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={form.plantId} onChange={v => setForm(old => ({ ...old, plantId: v, permitId: '' }))} /></Field>
        {modal.tab === 'permits' && <><Field label="管理站"><Input value={form.station} onChange={v => set('station', v)} /></Field><Field label="许可证号" req><Input value={form.permitNo} onChange={v => set('permitNo', v)} /></Field><Field label="河段名称" req><Input value={form.riverSection} onChange={v => set('riverSection', v)} /></Field><Field label="采砂船号" req><Input value={form.vesselNo} onChange={v => set('vesselNo', v)} /></Field><Field label="许可方量（m³）" req><Input type="number" min="1" value={form.approvedM3} onChange={v => set('approvedM3', v)} /></Field><Field label="禁采开始月日"><Input value={form.closedStart} onChange={v => set('closedStart', v)} placeholder="06-01" /></Field><Field label="禁采结束月日"><Input value={form.closedEnd} onChange={v => set('closedEnd', v)} placeholder="08-31" /></Field></>}
        {modal.tab === 'manifests' && <><Field label="采砂许可证" req><Select all="请选择许可证" value={form.permitId} options={permits.map(p => ({ v: String(p.id), n: p.permitNo + ' · ' + p.riverSection }))} onChange={v => set('permitId', v)} /></Field><Field label="四联单号" req><Input value={form.manifestNo} onChange={v => set('manifestNo', v)} /></Field><Field label="运砂量（m³）" req><Input type="number" min="0.1" step="0.1" value={form.volumeM3} onChange={v => set('volumeM3', v)} /></Field><Field label="运砂船/车牌" req><Input value={form.carrier} onChange={v => set('carrier', v)} /></Field><Field label="卸砂去向" req><Input value={form.destination} onChange={v => set('destination', v)} /></Field></>}
        {modal.tab === 'shoreline-projects' && <><Field label="项目编号" req><Input value={form.projectNo} onChange={v => set('projectNo', v)} /></Field><Field label="项目名称" req><Input value={form.projectName} onChange={v => set('projectName', v)} /></Field><Field label="占用河段" req><Input value={form.riverSection} onChange={v => set('riverSection', v)} /></Field><Field label="岸线长度（m）" req><Input type="number" min="1" value={form.shorelineMeters} onChange={v => set('shorelineMeters', v)} /></Field><Field label="洪评报告文号"><Input value={form.floodEvalDocNo} onChange={v => set('floodEvalDocNo', v)} /></Field></>}
        {modal.tab === 'seizures' && <><Field label="案件编号" req><Input value={form.caseNo} onChange={v => set('caseNo', v)} /></Field><Field label="涉事船只" req><Input value={form.vessel} onChange={v => set('vessel', v)} /></Field><Field label="当事人" req><Input value={form.party} onChange={v => set('party', v)} /></Field><Field label="河段位置" req><Input value={form.riverLocation} onChange={v => set('riverLocation', v)} /></Field><Field label="查扣方量（m³）" req><Input type="number" min="0.1" step="0.1" value={form.seizedM3} onChange={v => set('seizedM3', v)} /></Field><Field label="拟罚款金额（元）" req><Input type="number" min="0" value={form.fineAmount} onChange={v => set('fineAmount', v)} /></Field></>}
      </>}
    </Modal>}
  </div>
}
