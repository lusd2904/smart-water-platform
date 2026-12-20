// 工程建设与转固总控台：概算红黄绿灯、设计变更超概拦截、进度款、竣工验收与一键转固。
import { useState } from 'react'
import { http } from '../../api'
import {
  biz, useLoad, useAct, useQS, useBiz, Card, Stat, Tag, Btn, Loading, Table, Drawer, Field, Input, Area, Select, PlantSelect,
  Check, fmtN,
} from './kit'

const TYPES = ['水厂扩建', '管网改造', '提标改造', '泵站新建', '智慧水务'].map(v => ({ v, n: v }))
const STATUS = [
  { v: 'planning', n: '立项' }, { v: 'building', n: '在建' }, { v: 'completed', n: '完工' }, { v: 'accepted', n: '竣工验收' },
]
const STATUS_NAME = { planning: '立项', building: '在建', completed: '完工', accepted: '竣工验收', transferred: '已转固' }
const LIGHT = { green: ['green', '绿灯'], yellow: ['orange', '黄灯'], red: ['red', '红灯'] }
const CHANGE_NAME = { pending: '待审', approved: '已批准', rejected: '已驳回' }
const PAY_NAME = { pending: '待支付', paid: '已支付' }

function numOrNull(s) {
  if (s == null || String(s).trim() === '') return null
  const n = Number(s)
  return Number.isFinite(n) ? n : null
}

function LightTag({ v }) {
  const it = LIGHT[v]
  if (!it) return <Tag c="gray">未评估</Tag>
  return <Tag c={it[0]} dot>{it[1]}</Tag>
}

function ratioText(v) {
  if (v == null || v === '') return '未核定'
  const n = Number(v)
  if (!Number.isFinite(n)) return '未核定'
  return (n * 100).toFixed(2) + '%'
}

function previewRatio(project, amount) {
  const budget = numOrNull(project?.budgetWan)
  const contract = numOrNull(project?.contractWan)
  const accum = numOrNull(project?.changeAccumWan)
  const add = numOrNull(amount)
  if (budget == null || budget <= 0 || contract == null || accum == null || add == null) return null
  return (contract + accum + add) / budget
}

export default function ProjectLifecycle() {
  const [qs, setQs] = useQS()
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('project.edit')
  const focusId = Number(qs('id')) || null
  const list = useLoad(() => biz.get('/t41-group/projects'), [])
  const legacySt = useLoad(() => http.get('/cockpit/projects').catch(() => null), [])
  const [pick, setPick] = useState(null)
  const [creating, setCreating] = useState(false)
  const activeId = pick ?? focusId
  const detail = useLoad(() => activeId ? biz.get(`/t41-group/projects/${activeId}`) : Promise.resolve(null), [activeId])
  const reload = () => { list.reload(); legacySt.reload(); if (activeId) detail.reload() }
  const stats = list.data?.stats
  const project = detail.data?.project
  return <>
    <div className="biz-alert biz-warn">累计承诺（合同额 + 已批变更）超过批复概算 90% 亮黄灯；超过 100% 且没有集团超概批复文号时，批准会被拒绝并亮红灯。只有竣工验收合格的工程可以一键转固，已转固的不能再转。</div>
    {focusId && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <span>已通过深链定位到工程记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
        <Btn sm onClick={() => { setQs({ id: '' }); if (pick === focusId) setPick(null) }}>清除定位</Btn>
      </div>
    )}
    {!list.data ? <Loading st={list} /> : <>
      <div className="biz-stats">
        <Stat k="工程总数" v={stats?.total} unit="项" icon="folder" tone="blue" />
        <Stat k="概算绿灯" v={stats?.green} unit="项" icon="checkCircle" tone="green" color="#047857" />
        <Stat k="概算黄灯" v={stats?.yellow} unit="项" icon="alert" tone="orange" color="#d97706" />
        <Stat k="概算红灯" v={stats?.red} unit="项" icon="xCircle" tone="red" color="#dc2626" />
        <Stat k="批复概算" v={fmtN(stats?.budgetWan)} unit="万元" icon="chart" tone="aqua" />
        <Stat k="累计已付" v={fmtN(stats?.paidWan)} unit="万元" icon="clipboard" tone="purple" />
      </div>
      <Card flush title="涉水工程台账" sub="承诺额 / 批复概算" ext={canEdit ? <Btn kind="pri" onClick={() => setCreating(true)}>+ 新建立项</Btn> : null}>
        <Table rows={list.data.list || []} empty="还没有涉水工程" selected={activeId} onRow={row => setPick(row.id)} columns={[
          { k: 'projCode', t: '工程编号', w: 130 },
          { k: 'projName', t: '工程名称', w: 180 },
          { k: 'projType', t: '类型', w: 100 },
          { k: 'budgetWan', t: '批复概算', w: 110, num: true, r: row => fmtN(row.budgetWan) },
          { k: 'contractWan', t: '合同额', w: 100, num: true, r: row => fmtN(row.contractWan) },
          { k: 'changeAccumWan', t: '累计变更', w: 100, num: true, r: row => fmtN(row.changeAccumWan) },
          { k: 'paidWan', t: '累计支付', w: 100, num: true, r: row => fmtN(row.paidWan) },
          { k: 'budgetLight', t: '概算灯', w: 90, r: row => <LightTag v={row.budgetLight} /> },
          { k: 'progressPct', t: '进度', w: 80, num: true, r: row => row.progressPct == null ? '--' : `${fmtN(row.progressPct, 1)}%` },
          { k: 'status', t: '状态', w: 100, r: row => <Tag c={row.status === 'transferred' ? 'green' : row.status === 'accepted' ? 'blue' : 'gray'}>{STATUS_NAME[row.status] || row.status}</Tag> },
        ]} />
      </Card>
    </>}
    {project && <ProjectDetail data={detail.data} reload={reload} loading={detail.loading} canEdit={canEdit} />}
    <LegacyProjectsPanel st={legacySt} />
    {creating && canEdit && <ProjectForm onClose={() => setCreating(false)} onDone={() => { setCreating(false); list.reload() }} />}
  </>
}

function LegacyProjectsPanel({ st }) {
  const [expand, setExpand] = useState(false)
  const d = st.data
  const stats = d?.stats || {}
  const list = d?.list || []
  const shown = expand ? list : list.slice(0, 10)
  return (
    <Card
      flush
      style={{ marginTop: 16 }}
      title="存量工程建设台账对照（只读 · 原驾驶舱 projects 表）"
      sub="数据来源：GET /api/cockpit/projects（与新全生命周期项目台账 t41_water_projects 并排对照）"
      icon="book"
      ext={<>
        {list.length > 10 && <Btn sm onClick={() => setExpand(v => !v)}>{expand ? '收起列表' : `展开全部 (${list.length})`}</Btn>}
        <Btn sm icon="refresh" onClick={st.reload}>刷新对照</Btn>
      </>}
    >
      <div style={{ padding: '12px 16px 0' }}>
        <div className="biz-stats">
          <Stat k="存量工程总数" v={d ? (stats.count ?? '--') : '--'} unit="项" icon="folder" tone="blue" />
          <Stat k="总预算投资" v={d && stats.budget != null ? fmtN(stats.budget, 1) : '--'} unit="万元" icon="money" tone="aqua" />
          <Stat k="累计已完成" v={d && stats.spent != null ? fmtN(stats.spent, 1) : '--'} unit="万元" icon="chart" tone="purple" />
          <Stat k="按期推进率" v={d && stats.onTimeRate != null ? fmtN(stats.onTimeRate, 1) : '--'} unit="%" icon="checkCircle" tone="green" />
          <Stat k="滞后/延期项" v={d ? (stats.delayed ?? '--') : '--'} unit="项" icon="alert" tone={(stats.delayed ?? 0) > 0 ? 'red' : 'green'} />
        </div>
      </div>
      <Table
        rows={shown}
        loading={st.loading}
        empty={d === null ? '暂未获取到存量工程台账（已优雅降级，不影响主业务）' : '暂无存量工程记录'}
        columns={[
          { k: 'code', t: '项目编号', w: 120, r: r => <b>{r.code || '--'}</b> },
          { k: 'name', t: '项目名称', w: 210 },
          { k: 'type', t: '工程类型', w: 100, r: r => r.type || '--' },
          { k: 'plantName', t: '归属厂站', w: 115, r: r => r.plantName || '--' },
          { k: 'budget', t: '预算(万元)', w: 102, num: true, r: r => r.budget == null ? '--' : fmtN(r.budget, 1) },
          { k: 'spent', t: '已投(万元)', w: 102, num: true, r: r => r.spent == null ? '--' : fmtN(r.spent, 1) },
          { k: 'spendRate', t: '支付率', w: 84, num: true, r: r => r.spendRate == null ? '--' : `${fmtN(r.spendRate, 1)}%` },
          { k: 'progress', t: '实际/计划', w: 115, num: true, r: r => `${r.progress == null ? '--' : fmtN(r.progress, 0)}% / ${r.planProgress == null ? '--' : fmtN(r.planProgress, 0)}%` },
          { k: 'owner', t: '负责人', w: 88, r: r => r.owner || '--' },
          { k: 'status', t: '状态', w: 96, r: r => <Tag c={r.delayed ? 'red' : r.status === '完工' ? 'green' : r.status === '在建' ? 'blue' : 'gray'} dot>{r.status || '--'}</Tag> },
        ]}
      />
    </Card>
  )
}

function ProjectDetail({ data, reload, loading, canEdit }) {
  const project = data.project
  const [changeOn, setChangeOn] = useState(false)
  const [payOn, setPayOn] = useState(false)
  const [approve, setApprove] = useState(null)
  const [run, busy] = useAct()
  const liveRatio = data.commitmentRatio
  const accept = () => run(() => biz.post(`/t41-group/projects/${project.id}/accept`), '已标记竣工验收合格').then(ok => ok && reload())
  const transfer = () => run(() => biz.post(`/t41-group/projects/${project.id}/transfer-assets`), '已生成设备资产').then(ok => ok && reload())
  const canTransfer = project.status === 'accepted' && !project.transferredToAsset
  return <Card title={`${project.projName} · 变更、进度款与转固`} sub={project.projCode} style={{ marginTop: 16 }}
    ext={loading ? <span className="biz-muted">刷新中</span> : <Btn sm icon="refresh" onClick={reload}>刷新</Btn>}>
    <div className="biz-stats">
      <Stat k="当前承诺比" v={ratioText(liveRatio)} icon="chart" tone={project.budgetLight === 'red' ? 'red' : project.budgetLight === 'yellow' ? 'orange' : 'green'} />
      <Stat k="形象进度" v={project.progressPct == null ? '--' : fmtN(project.progressPct, 1)} unit={project.progressPct == null ? '' : '%'} icon="activity" tone="blue" />
      <Stat k="已转固设备" v={project.transferredCount} unit="台" icon="cpu" tone={project.transferredToAsset ? 'green' : 'gray'} />
    </div>
    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 12 }}>
      {canEdit && <Btn kind="pri" disabled={busy || project.status === 'accepted' || project.status === 'transferred'} onClick={accept}>竣工验收合格</Btn>}
      {canEdit && <Btn kind="ok" disabled={busy || !canTransfer} onClick={transfer}>一键转固生成设备资产</Btn>}
      {!canTransfer && <span className="biz-muted">{project.transferredToAsset ? '该工程已转固，不能重复生成资产。' : '需先竣工验收合格，才能转固。'}</span>}
    </div>
    <div className="biz-grid2">
      <Card flush title="设计变更与超概审批" ext={canEdit ? <Btn sm onClick={() => setChangeOn(true)}>+ 登记变更</Btn> : null}>
        <Table rows={data.changes || []} empty="还没有设计变更" columns={[
          { k: 'changeCode', t: '变更单号', w: 150 },
          { k: 'reason', t: '原因', w: 180 },
          { k: 'amountWan', t: '金额(万元)', w: 110, num: true, r: row => fmtN(row.amountWan) },
          { k: 'groupApproveRef', t: '集团批复', w: 150, r: row => row.groupApproved ? (row.groupApproveRef || '已批复') : <span className="biz-muted">未附文号</span> },
          { k: 'status', t: '状态', w: 80, r: row => <Tag c={row.status === 'approved' ? 'green' : row.status === 'rejected' ? 'red' : 'orange'}>{CHANGE_NAME[row.status] || row.status}</Tag> },
          { k: 'op', t: '操作', w: 120, r: row => row.status === 'pending' && canEdit ? <span style={{ display: 'flex', gap: 6 }}>
            <Btn sm kind="link" onClick={() => setApprove(row)}>审批</Btn>
            <Btn sm kind="link" onClick={() => run(() => biz.post(`/t41-group/changes/${row.id}/reject`), '已驳回变更').then(ok => ok && reload())}>驳回</Btn>
          </span> : (row.approver || '') },
        ]} />
      </Card>
      <Card flush title="进度款台账" ext={canEdit ? <Btn sm onClick={() => setPayOn(true)}>+ 登记进度款</Btn> : null}>
        <Table rows={data.payments || []} empty="还没有进度款" columns={[
          { k: 'payCode', t: '支付单号', w: 150 },
          { k: 'milestone', t: '节点', w: 140 },
          { k: 'payAmountWan', t: '金额(万元)', w: 110, num: true, r: row => fmtN(row.payAmountWan) },
          { k: 'payRatioPct', t: '占合同', w: 90, num: true, r: row => row.payRatioPct == null ? '--' : `${fmtN(row.payRatioPct, 2)}%` },
          { k: 'status', t: '状态', w: 90, r: row => <Tag c={row.status === 'paid' ? 'green' : 'orange'}>{PAY_NAME[row.status] || row.status}</Tag> },
          { k: 'op', t: '操作', w: 90, r: row => row.status === 'pending' && canEdit
            ? <Btn sm kind="link" onClick={() => run(() => biz.put(`/t41-group/payments/${row.id}`, { status: 'paid' }), '已确认支付').then(ok => ok && reload())}>确认支付</Btn>
            : (row.payDate || '') },
        ]} />
      </Card>
    </div>
    <Card title="已转固资产明细" flush style={{ marginTop: 12 }}>
      <Table rows={data.assets || []} empty={project.transferredToAsset ? '转固前缀下没有设备' : '尚未转固'} columns={[
        { k: 'code', t: '设备编码', w: 180 },
        { k: 'name', t: '名称', w: 160 },
        { k: 'category', t: '类别', w: 100 },
        { k: 'model', t: '型号', w: 120 },
        { k: 'maker', t: '厂家', w: 120 },
        { k: 'powerKw', t: '功率(kW)', w: 100, num: true, r: row => fmtN(row.powerKw, 1) },
        { k: 'critical', t: '关键设备', w: 90, r: row => row.critical ? <Tag c="red">是</Tag> : <Tag c="gray">否</Tag> },
        { k: 'status', t: '状态', w: 90 },
      ]} />
    </Card>
    {changeOn && <ChangeForm project={project} onClose={() => setChangeOn(false)} onDone={() => { setChangeOn(false); reload() }} />}
    {payOn && <PayForm project={project} onClose={() => setPayOn(false)} onDone={() => { setPayOn(false); reload() }} />}
    {approve && <ApproveForm row={approve} project={project} onClose={() => setApprove(null)} onDone={() => { setApprove(null); reload() }} />}
  </Card>
}

function ProjectForm({ onClose, onDone }) {
  const [f, setF] = useState({ projCode: '', projName: '', plantId: '', projType: '提标改造', budgetWan: '', contractWan: '', progressPct: '', status: 'planning', assetEquipSpec: '' })
  const [run, busy] = useAct()
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const submit = () => {
    const budget = numOrNull(f.budgetWan)
    const contract = numOrNull(f.contractWan)
    const progress = f.progressPct === '' ? 0 : numOrNull(f.progressPct)
    if (!f.projCode.trim() || !f.projName.trim() || !f.plantId) return window.alert('请填写工程编号、名称和厂站')
    if (budget == null || budget <= 0 || contract == null || contract < 0 || progress == null) return window.alert('请填写有效的批复概算和合同额')
    let spec = f.assetEquipSpec.trim()
    if (spec) {
      try { JSON.parse(spec) } catch { return window.alert('待转固设备清单须是 JSON 数组') }
    }
    run(() => biz.post('/t41-group/projects', {
      projCode: f.projCode.trim(), projName: f.projName.trim(), plantId: Number(f.plantId), projType: f.projType,
      budgetWan: budget, contractWan: contract, progressPct: progress, status: f.status, assetEquipSpec: spec,
    }), '工程已立项').then(ok => ok && onDone())
  }
  return <Drawer title="新建立项" onClose={onClose} dirty width={720} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="工程编号" req><Input value={f.projCode} onChange={v => set('projCode', v)} /></Field>
      <Field label="工程名称" req><Input value={f.projName} onChange={v => set('projName', v)} /></Field>
      <Field label="厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="工程类型" req><Select value={f.projType} onChange={v => set('projType', v)} options={TYPES} /></Field>
      <Field label="批复概算（万元）" req><Input value={f.budgetWan} onChange={v => set('budgetWan', v)} /></Field>
      <Field label="合同金额（万元）" req><Input value={f.contractWan} onChange={v => set('contractWan', v)} /></Field>
      <Field label="形象进度（%）"><Input value={f.progressPct} onChange={v => set('progressPct', v)} placeholder="可留空，按 0 保存" /></Field>
      <Field label="状态"><Select value={f.status} onChange={v => set('status', v)} options={STATUS} /></Field>
      <Field label="待转固设备清单" full hint="JSON 数组，字段 code、name、category、model、maker、powerKw、critical。留空则转固时生成默认成套设备。">
        <Area value={f.assetEquipSpec} onChange={v => set('assetEquipSpec', v)} placeholder='[{"code":"BLOWER-01","name":"离心鼓风机","category":"鼓风机","powerKw":90,"critical":true}]' />
      </Field>
    </div>
  </Drawer>
}

function ChangeForm({ project, onClose, onDone }) {
  const [f, setF] = useState({ reason: '', amountWan: '', groupApproved: false, groupApproveRef: '', applicant: '' })
  const [run, busy] = useAct()
  const ratio = previewRatio(project, f.amountWan)
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const submit = () => {
    const amount = numOrNull(f.amountWan)
    if (!f.reason.trim() || amount == null || amount <= 0) return window.alert('请填写变更原因和大于 0 的金额')
    if (f.groupApproved && !f.groupApproveRef.trim()) return window.alert('勾选集团批复时必须填写文号')
    run(() => biz.post('/t41-group/changes', {
      projectId: project.id, reason: f.reason.trim(), amountWan: amount,
      groupApproved: !!f.groupApproved, groupApproveRef: f.groupApproveRef.trim(), applicant: f.applicant.trim(),
    }), '变更已登记，批准时才会累计').then(ok => ok && onDone())
  }
  return <Drawer title="登记设计变更" sub={project.projName} onClose={onClose} dirty footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>登记</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="变更原因" req><Area value={f.reason} onChange={v => set('reason', v)} /></Field>
      <Field label="变更金额（万元）" req><Input value={f.amountWan} onChange={v => set('amountWan', v)} /></Field>
      <Field label="申请人"><Input value={f.applicant} onChange={v => set('applicant', v)} /></Field>
      <Field label="集团超概批复"><Check checked={f.groupApproved} onChange={v => set('groupApproved', v)}>已取得集团超概批复</Check></Field>
      {f.groupApproved && <Field label="批复文号" req><Input value={f.groupApproveRef} onChange={v => set('groupApproveRef', v)} /></Field>}
      <div className={'biz-alert ' + (ratio != null && ratio > 1 ? 'biz-err' : 'biz-warn')}>
        {ratio == null ? '填写金额后可预览承诺比，最终以批准时的服务端核算为准。' : `预览承诺比 ${ratioText(ratio)}。${ratio > 1 ? '已超过 100%，批准时如果没有集团批复文号会被拒绝。' : ratio > 0.9 ? '已超过 90%，批准后工程亮黄灯。' : '未超过 90%，批准后仍为绿灯。'}`}
      </div>
    </div>
  </Drawer>
}

function PayForm({ project, onClose, onDone }) {
  const [f, setF] = useState({ milestone: '', payAmountWan: '', payDate: '' })
  const [run, busy] = useAct()
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const submit = () => {
    const amount = numOrNull(f.payAmountWan)
    if (!f.milestone.trim() || amount == null || amount <= 0) return window.alert('请填写节点和大于 0 的支付金额')
    run(() => biz.post('/t41-group/payments', {
      projectId: project.id, milestone: f.milestone.trim(), payAmountWan: amount, payDate: f.payDate.trim(),
    }), '进度款已登记').then(ok => ok && onDone())
  }
  return <Drawer title="登记进度款" sub={project.projName} onClose={onClose} dirty footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>登记</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="进度节点" req><Input value={f.milestone} onChange={v => set('milestone', v)} placeholder="例如：主体完工" /></Field>
      <Field label="支付金额（万元）" req><Input value={f.payAmountWan} onChange={v => set('payAmountWan', v)} /></Field>
      <Field label="计划支付日"><Input value={f.payDate} onChange={v => set('payDate', v)} placeholder="YYYY-MM-DD，可留空" /></Field>
      <p className="biz-muted">支付比例由服务端按支付额 / 合同额核算。确认支付后才计入累计支付。</p>
    </div>
  </Drawer>
}

function ApproveForm({ row, project, onClose, onDone }) {
  const [f, setF] = useState({ groupApproved: !!row.groupApproved, groupApproveRef: row.groupApproveRef || '', approver: '' })
  const [run, busy] = useAct()
  const ratio = previewRatio(project, row.amountWan)
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const submit = () => {
    if (f.groupApproved && !f.groupApproveRef.trim()) return window.alert('勾选集团批复时必须填写文号')
    run(() => biz.post(`/t41-group/changes/${row.id}/approve`, {
      groupApproved: !!f.groupApproved, groupApproveRef: f.groupApproveRef.trim(), approver: f.approver.trim(),
    }), '变更已批准').then(ok => ok && onDone())
  }
  return <Drawer title="批准设计变更" sub={row.changeCode} onClose={onClose} width={520} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>批准</Btn></>}>
    <div className="biz-form biz-one">
      <p>变更金额 <b>{fmtN(row.amountWan)}</b> 万元。预览承诺比 {ratioText(ratio)}。</p>
      <Field label="集团超概批复"><Check checked={f.groupApproved} onChange={v => set('groupApproved', v)}>附带集团超概批复</Check></Field>
      <Field label="批复文号"><Input value={f.groupApproveRef} onChange={v => set('groupApproveRef', v)} /></Field>
      <Field label="批准人"><Input value={f.approver} onChange={v => set('approver', v)} /></Field>
    </div>
  </Drawer>
}
