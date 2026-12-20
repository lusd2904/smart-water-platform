// T41-05 一管一档拓扑质检与 CJJ 181-2012 CCTV 修复决策。
// 指数、管段等级和修复概算全部来自服务端，页面只展示接口返回值。
import React, { useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn, Field, Input, Select,
  Drawer, FilterBar, Pager, PlantSelect, fmtN, fmtT, today, toast,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const QA_TYPE = {
  reverse_slope: '逆坡',
  dia_mismatch: '管径突变',
  orphan_manhole: '孤立井',
  cross_connect: '雨污混接',
}
const QA_SEV = { high: ['高', 'red'], medium: ['中', 'orange'], low: ['低', 'gray'] }
const QA_ST = { open: ['未闭环', 'orange'], rectifying: ['整改中', 'blue'], resolved: ['已销项', 'green'] }
const CCTV_ST = { draft: ['草稿', 'gray'], evaluated: ['已评估', 'blue'], dispatched: ['已派单', 'orange'], repaired: ['已修复', 'green'] }
const GRADE_C = { 'Ⅰ': 'green', 'Ⅱ': 'blue', 'Ⅲ': 'orange', 'Ⅳ': 'red' }

function gradeTag(g) {
  return <Tag c={GRADE_C[g] || 'gray'}>{g || '--'}</Tag>
}
function numText(v, n) {
  return fmtN(v, n == null ? 2 : n)
}

export default function DrainageCctvOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('archive.household.edit') || can('safety.hazard.accept')
  const [get, set] = useQS()
  const tabParam = get('tab')
  const tab = tabParam === 'cctv' ? 'cctv' : 'qa'
  const focusId = Number(get('id')) || null
  const [plantId, setPlantId] = useState('')
  return <div>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'qa', n: '一管一档拓扑质检（含一键全网扫描与派单）', icon: 'map' },
      { k: 'cctv', n: 'CCTV 管段检测与 CJJ 181 修复决策', icon: 'video' },
    ]} />
    {tab === 'qa'
      ? <QaPane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />
      : <CctvPane plantId={plantId} setPlantId={setPlantId} canEdit={canEdit} focusId={focusId} />}
  </div>
}

function QaPane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [issueType, setIssueType] = useState('')
  const [scanNote, setScanNote] = useState('')
  const [run, busy] = useAct()
  const q = useLoad(() => biz.get('/t41-drainage/qa/issues', { plantId, status, issueType, page, size: 10 }), [plantId, status, issueType, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null

  const scan = () => run(async () => {
    const body = {}
    if (plantId) body.plantId = Number(plantId)
    const r = await biz.post('/t41-drainage/qa/scan', body)
    setScanNote(`新发现问题 ${r.created} 条，未闭环同类跳过 ${r.skipped} 条。${r.rules || ''}`)
    q.reload()
    return r
  }, '全网扫描完成')

  const dispatch = row => run(async () => {
    const r = await biz.post('/t41-drainage/qa/' + row.id + '/to-wo', {})
    toast.ok('已派发工单 ' + (r.workOrder?.code || ''))
    q.reload()
  })

  const resolve = row => run(async () => {
    await biz.put('/t41-drainage/qa/' + row.id, { status: 'resolved' })
    q.reload()
  }, '已销项')

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="台账总数" v={numText(total, 0)} icon="list" tone="blue" />
      <Stat k="本页条数" v={q.data ? String(list.length) : '--'} icon="inbox" tone="aqua" />
      <Stat k="扫描规则" v="逆坡 / 管径 / 孤立井 / 混接" sub="同类未闭环不重复建账" icon="shield" tone="orange" />
    </div>
    <Card title="一管一档拓扑质检" sub="扫描真实管段与检查井，派发整改工单" icon="map" ext={
      canEdit ? <Btn kind="pri" icon="search" loading={busy} onClick={scan}>一键全网扫描</Btn> : null
    }>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select value={issueType} onChange={v => { setIssueType(v); setPage(1) }} all="全部问题" options={[
          { v: 'reverse_slope', n: '逆坡' }, { v: 'dia_mismatch', n: '管径突变' },
          { v: 'orphan_manhole', n: '孤立井' }, { v: 'cross_connect', n: '雨污混接' },
        ]} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[
          { v: 'open', n: '未闭环' }, { v: 'rectifying', n: '整改中' }, { v: 'resolved', n: '已销项' },
        ]} />
      </FilterBar>
      {scanNote && <div className="biz-alert" style={{ marginTop: 8 }}>{scanNote}</div>}
      {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="还没有质检问题，可先做一次全网扫描" columns={[
        { k: 'issueCode', t: '问题编号', w: 200, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.issueCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'pipeCode', t: '管段 / 井', w: 120 },
        { k: 'issueType', t: '类型', w: 100, r: r => QA_TYPE[r.issueType] || r.issueType },
        { k: 'severity', t: '程度', w: 72, r: r => { const x = QA_SEV[r.severity] || ['--', 'gray']; return <Tag c={x[1]}>{x[0]}</Tag> } },
        { k: 'detail', t: '说明' },
        { k: 'status', t: '状态', w: 88, r: r => { const x = QA_ST[r.status] || ['--', 'gray']; return <Tag c={x[1]}>{x[0]}</Tag> } },
        { k: 'foundAt', t: '发现时间', w: 150, r: r => fmtT(r.foundAt) },
        { k: 'op', t: '操作', w: 160, r: r => !canEdit ? <span className="biz-muted">只读</span> : <span onClick={e => e.stopPropagation()}>
          {r.status === 'open' && !r.workOrderId && <Btn sm kind="pri" onClick={() => dispatch(r)}>派单</Btn>}
          {r.status !== 'resolved' && <Btn sm onClick={() => resolve(r)}>销项</Btn>}
        </span> },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
  </>
}

function CctvPane({ plantId, setPlantId, canEdit, focusId }) {
  const [page, setPage] = useState(1)
  const [openId, setOpenId] = useState(null)
  const [creating, setCreating] = useState(false)
  const q = useLoad(() => biz.get('/t41-drainage/cctv', { plantId, page, size: 10 }), [plantId, page])
  const list = q.data?.list || []
  const total = q.data ? q.data.total : null
  const bad = list.filter(r => r.pipeGrade === 'Ⅲ' || r.pipeGrade === 'Ⅳ').length
  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="检测单" v={numText(total, 0)} icon="video" tone="blue" />
      <Stat k="本页 Ⅲ / Ⅳ 级" v={q.data ? String(bad) : '--'} sub="需修复决策的管段" icon="alert" tone="red" />
      <Stat k="评定标准" v="CJJ 181-2012" sub="单点 1～4 级，管段 Ⅰ～Ⅳ 级" icon="file" tone="purple" />
    </div>
    <Card title="CCTV 管段检测与修复决策" sub="录入单点缺陷后，由服务端重算修复指数、养护指数、管段等级和概算" icon="video" ext={
      canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>新增检测</Btn> : null
    }>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      </FilterBar>
      {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
      <Table loading={q.loading} rows={sortFocusTop(list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        onRow={r => setOpenId(r.id)} empty="还没有 CCTV 检测单" columns={[
        { k: 'inspectCode', t: '检测单号', w: 200, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.inspectCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'pipeCode', t: '管段', w: 110 },
        { k: 'diameterMm', t: '管径 mm', w: 90, num: true, r: r => numText(r.diameterMm, 0) },
        { k: 'lengthM', t: '长度 m', w: 90, num: true, r: r => numText(r.lengthM, 1) },
        { k: 'structRi', t: '修复指数 RI', w: 110, num: true, r: r => numText(r.structRi, 2) },
        { k: 'funcMi', t: '养护指数 MI', w: 110, num: true, r: r => numText(r.funcMi, 2) },
        { k: 'pipeGrade', t: '管段等级', w: 88, r: r => gradeTag(r.pipeGrade) },
        { k: 'estCostYuan', t: '修复概算 元', w: 120, num: true, r: r => numText(r.estCostYuan, 0) },
        { k: 'status', t: '状态', w: 88, r: r => { const x = CCTV_ST[r.status] || ['--', 'gray']; return <Tag c={x[1]}>{x[0]}</Tag> } },
      ]} />
      <Pager page={page} size={10} total={total == null ? 0 : total} onChange={setPage} />
    </Card>
    {creating && canEdit && <CreateCctv plantId={plantId} onClose={() => setCreating(false)} onDone={id => { setCreating(false); setOpenId(id); q.reload() }} />}
    {openId != null && <CctvDetail id={openId} canEdit={canEdit} onClose={() => setOpenId(null)} onChanged={q.reload} />}
  </>
}

function CreateCctv({ plantId, onClose, onDone }) {
  const refs = useLoad(() => biz.get('/t41-drainage/refs', { plantId }), [plantId])
  const pipes = refs.data?.pipes || []
  const [pipeId, setPipeId] = useState('')
  const [inspector, setInspector] = useState('')
  const [inspectDate, setInspectDate] = useState(today())
  const [run, busy] = useAct()
  const save = () => run(async () => {
    if (!pipeId) throw new Error('请选择管段')
    const row = await biz.post('/t41-drainage/cctv', { plantId: plantId ? Number(plantId) : undefined, pipeId: Number(pipeId), inspector, inspectDate })
    onDone(row.id)
  }, '检测单已建立')
  return <Drawer title="新增 CCTV 检测" sub="管径与长度取自一管一档，不在页面手填" onClose={onClose} width={520} footer={<>
    <Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>建立检测单</Btn>
  </>}>
    <div className="biz-form">
      <Field label="管段" req full>
        <Select value={pipeId} onChange={setPipeId} all="请选择管段" options={pipes.map(p => ({ v: String(p.id), n: `${p.code} · ${p.kind || ''} · DN${p.diameter} · ${p.length} m` }))} />
      </Field>
      <Field label="检测人"><Input value={inspector} onChange={setInspector} placeholder="留空则取当前办理人" /></Field>
      <Field label="检测日期"><Input type="date" value={inspectDate} onChange={setInspectDate} /></Field>
    </div>
  </Drawer>
}

function CctvDetail({ id, canEdit, onClose, onChanged }) {
  const pack = useLoad(() => biz.get('/t41-drainage/cctv/' + id), [id])
  const cat = useLoad(() => biz.get('/t41-drainage/cctv/catalog'), [])
  const [run, busy] = useAct()
  const ins = pack.data?.inspection
  const defects = pack.data?.defects || []
  const structural = cat.data?.structural || []
  const functional = cat.data?.functional || []
  const specs = [...structural, ...functional]
  const [code, setCode] = useState('PL')
  const spec = specs.find(s => s.code === code)
  const maxLevel = spec ? spec.maxLevel : 4
  const [level, setLevel] = useState('1')
  const [distance, setDistance] = useState('')
  const [clockPos, setClockPos] = useState('')
  const [remark, setRemark] = useState('')
  const levelNum = Number(level)
  const levelOk = levelNum >= 1 && levelNum <= maxLevel

  const addDefect = () => run(async () => {
    if (!spec) throw new Error('请选择缺陷代码')
    if (!levelOk) throw new Error('单点缺陷等级只能是 1 到 ' + maxLevel)
    if (distance.trim() === '' || Number.isNaN(Number(distance))) throw new Error('请填写缺陷距离')
    await biz.post('/t41-drainage/cctv/' + id + '/defects', {
      defectCode: code, defectLevel: levelNum, distanceM: Number(distance), clockPos, remark,
    })
    setDistance('')
    setRemark('')
    pack.reload()
    onChanged()
  }, '缺陷已计入，指数已重算')

  const removeDefect = def => run(async () => {
    await biz.post('/t41-drainage/cctv/' + id + '/defects/' + def.id + '/remove', {})
    pack.reload()
    onChanged()
  }, '已删除并重算')

  const evaluate = () => run(async () => {
    await biz.post('/t41-drainage/cctv/' + id + '/evaluate', {})
    pack.reload()
    onChanged()
  }, '已按 CJJ 181 结算')

  const dispatch = () => run(async () => {
    const r = await biz.post('/t41-drainage/cctv/' + id + '/to-wo', {})
    toast.ok('已派发修复工单 ' + (r.workOrder?.code || r.inspection?.workOrderCode || ''))
    pack.reload()
    onChanged()
  })

  const markRepaired = () => run(async () => {
    await biz.put('/t41-drainage/cctv/' + id, { status: 'repaired' })
    pack.reload()
    onChanged()
  }, '已标记修复')

  const canDispatch = ins && (ins.pipeGrade === 'Ⅲ' || ins.pipeGrade === 'Ⅳ' || defects.some(d => d.defectLevel === 4))
    && ins.status !== 'dispatched' && ins.status !== 'repaired' && !ins.workOrderId

  return <Drawer title={ins ? ins.inspectCode : '检测单'} sub={ins ? `${ins.pipeCode} · ${ins.material || '材质未填'} · DN${ins.diameterMm} · ${numText(ins.lengthM, 1)} m` : ''} onClose={onClose} width={860} footer={<>
    <Btn onClick={onClose}>关闭</Btn>
    {canEdit && ins && ins.status === 'draft' && <Btn loading={busy} onClick={evaluate}>评估结算</Btn>}
    {canEdit && canDispatch && <Btn kind="pri" loading={busy} onClick={dispatch}>Ⅲ/Ⅳ 级一键派发维修工单</Btn>}
    {canEdit && ins && (ins.status === 'dispatched' || ins.status === 'evaluated') && <Btn kind="ok" loading={busy} onClick={markRepaired}>标记已修复</Btn>}
  </>}>
    {pack.error && !pack.data && <div className="biz-alert biz-err">加载失败：{pack.error}</div>}
    {ins && <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
        <Stat k="修复指数 RI" v={numText(ins.structRi, 2)} tone="blue" />
        <Stat k="养护指数 MI" v={numText(ins.funcMi, 2)} tone="aqua" />
        <Stat k="管段等级" v={ins.pipeGrade || '--'} sub="Ⅰ 优 → Ⅳ 差" tone={ins.pipeGrade === 'Ⅳ' ? 'red' : ins.pipeGrade === 'Ⅲ' ? 'orange' : 'green'} />
        <Stat k="修复概算" v={numText(ins.estCostYuan, 0)} unit="元" tone="purple" />
      </div>
      <div className="biz-muted" style={{ marginBottom: 8 }}>{ins.repairAdvice}</div>
      {ins.workOrderCode && <div style={{ marginBottom: 8 }}>修复工单 <Tag c="orange">{ins.workOrderCode}</Tag></div>}
      <div className="biz-muted" style={{ fontSize: 12, marginBottom: 12 }}>{pack.data.caliber}</div>
      <Table rows={defects} empty="尚未录入单点缺陷" columns={[
        { k: 'distanceM', t: '距离 m', w: 80, num: true, r: r => numText(r.distanceM, 2) },
        { k: 'kind', t: '类别', w: 80, r: r => r.kind === 'structural' ? '结构性' : '功能性' },
        { k: 'defectCode', t: '代码', w: 70 },
        { k: 'defectName', t: '缺陷' },
        { k: 'defectLevel', t: '单点等级', w: 88, r: r => <Tag c={r.defectLevel >= 4 ? 'red' : r.defectLevel === 3 ? 'orange' : 'blue'}>{r.defectLevel} 级</Tag> },
        { k: 'clockPos', t: '时钟', w: 70 },
        { k: 'remark', t: '备注' },
        { k: 'op', t: '操作', w: 80, r: r => (ins.status === 'repaired' || !canEdit) ? <span className="biz-muted">{canEdit ? '' : '只读'}</span> : <Btn sm onClick={() => removeDefect(r)}>删除</Btn> },
      ]} />
      {canEdit && ins.status !== 'repaired' && <div className="biz-form" style={{ marginTop: 12 }}>
        <Field label="缺陷代码" req>
          <Select value={code} onChange={v => { setCode(v); setLevel('1') }} options={specs.map(s => ({ v: s.code, n: `${s.kind === 'structural' ? '结构' : '功能'} ${s.code} ${s.name}` }))} />
        </Field>
        <Field label="单点等级 1～4" req hint={spec ? `该缺陷最高 ${maxLevel} 级，1 轻、4 重` : ''}>
          <Select value={levelOk ? level : '1'} onChange={setLevel} options={Array.from({ length: maxLevel }, (_, i) => ({ v: String(i + 1), n: (i + 1) + ' 级' }))} />
        </Field>
        <Field label="纵向距离 m" req><Input value={distance} onChange={setDistance} placeholder="从管段起点计" /></Field>
        <Field label="时钟位置"><Input value={clockPos} onChange={setClockPos} placeholder="如 03" /></Field>
        <Field label="备注" full><Input value={remark} onChange={setRemark} /></Field>
        <Field label=" ">
          <Btn kind="pri" loading={busy} onClick={addDefect}>录入本条缺陷并重算</Btn>
        </Field>
      </div>}
    </>}
  </Drawer>
}
