import React, { useEffect, useMemo, useState } from 'react'
import { biz, Btn, Card, Check, Field, FilterBar, Input, Modal, PlantSelect, Select, Stat, Table, Tabs, Tag, toast, useAct, useLoad, usePlants } from './kit'

const STATUS = {
  simulated: ['blue', '已完成仿真'], approved: ['green', '已审批可下发'], rejected: ['red', '越界已回退基准方案'],
  manual_review: ['orange', '待人工研判'], emergency_dual_approval: ['red', '应急处置须双人审批'], manual_dual_approved: ['green', '双人审批通过，人工应急'],
  draft: ['gray', '待核算'], balanced: ['blue', '平衡待确认'], deviation_blocked: ['red', '偏差或计量异常，禁止确认'], confirmed: ['green', '收益已确认'],
}
const metaTag = value => { const [c, n] = STATUS[value] || ['gray', '状态未知']; return <Tag c={c}>{n}</Tag> }
const display = value => value == null || value === '' ? '--' : value
const initMPC = plantId => ({ plantId, cod: '', nh3N: '', tn: '', tp: '', do: '', mlss: '', baselineAir: '' })
const initShock = plantId => ({ plantId, flowM3D: '', cod: '', toxicityFactor: '', sensorValid: false, bufferAvailableM3: '' })
const initCHP = plantId => ({ plantId, wetSludgeT: '', moisturePct: '', heatingValueMjKg: '', biogasM3: '', biogasUsedM3: '', powerKwh: '', heatMj: '', dryingHeatMj: '', metersComplete: false })
const formFields = (form, setForm, specs) => specs.map(([key, label]) => <Field key={key} label={label} req><Input type="number" min="0" step="any" value={form[key]} onChange={value => setForm({ ...form, [key]: value })} /></Field>)
const values = (form, boolKeys = []) => Object.fromEntries(Object.entries(form).map(([key, value]) => [key, boolKeys.includes(key) ? value : Number(value)]))

export default function WwtpMpcShockOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('mpc')
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [modal, setModal] = useState('')
  const [target, setTarget] = useState(null)
  const [mpcForm, setMpcForm] = useState(initMPC(''))
  const [shockForm, setShockForm] = useState(initShock(''))
  const [chpForm, setChpForm] = useState(initCHP(''))
  const [approvers, setApprovers] = useState({ one: '', two: '' })
  const [run, busy] = useAct()
  const mpcState = useLoad(() => biz.get('/t60-wwtp-mpc/mpc', { plantId }), [plantId])
  const shockState = useLoad(() => biz.get('/t60-wwtp-mpc/shocks', { plantId }), [plantId])
  const chpState = useLoad(() => biz.get('/t60-wwtp-mpc/chp', { plantId }), [plantId])
  const rowsByTab = { mpc: mpcState.data?.list || [], shock: shockState.data?.list || [], chp: chpState.data?.list || [] }
  const stateByTab = { mpc: mpcState, shock: shockState, chp: chpState }
  const rows = useMemo(() => (rowsByTab[tab] || []).filter(row => !status || row.status === status), [tab, status, mpcState.data, shockState.data, chpState.data])
  const activeState = stateByTab[tab]
  useEffect(() => {
    if (!plants.length) return
    const first = String(plants[0].id)
    if (!mpcForm.plantId) setMpcForm(initMPC(first))
    if (!shockForm.plantId) setShockForm(initShock(first))
    if (!chpForm.plantId) setChpForm(initCHP(first))
  }, [plants, mpcForm.plantId, shockForm.plantId, chpForm.plantId])
  const refresh = () => { mpcState.reload(); shockState.reload(); chpState.reload() }
  const openNew = () => {
    if (!plants.length) { toast.err('当前账号没有可用厂站'); return }
    const first = String(plants[0].id)
    if (tab === 'mpc') { setMpcForm(initMPC(first)); setModal('mpc') }
    if (tab === 'shock') { setShockForm(initShock(first)); setModal('shock') }
    if (tab === 'chp') { setChpForm(initCHP(first)); setModal('chp') }
  }
  const submitMPC = async () => {
    if (!mpcForm.plantId || ['cod', 'nh3N', 'tn', 'tp', 'do', 'mlss', 'baselineAir'].some(key => mpcForm[key] === '')) { toast.err('请完整填写厂站与全部进水、工艺参数'); return }
    const ok = await run(() => biz.post('/t60-wwtp-mpc/mpc', values(mpcForm)), 'MPC 仿真已完成')
    if (ok) { setModal(''); refresh() }
  }
  const submitShock = async () => {
    if (!shockForm.plantId || ['flowM3D', 'cod', 'toxicityFactor', 'bufferAvailableM3'].some(key => shockForm[key] === '')) { toast.err('请完整填写厂站、流量、COD、毒性因子和池容'); return }
    const ok = await run(() => biz.post('/t60-wwtp-mpc/shocks', values(shockForm, ['sensorValid'])), '冲击识别与应急分流测算已完成')
    if (ok) { setModal(''); refresh() }
  }
  const submitCHP = async () => {
    if (!chpForm.plantId || ['wetSludgeT', 'moisturePct', 'heatingValueMjKg', 'biogasM3', 'biogasUsedM3', 'powerKwh', 'heatMj', 'dryingHeatMj'].some(key => chpForm[key] === '')) { toast.err('请完整填写厂站、污泥、沼气、发电与热量计量'); return }
    const ok = await run(() => biz.post('/t60-wwtp-mpc/chp', values(chpForm, ['metersComplete'])), '污泥与 CHP 能量平衡已核算')
    if (ok) { setModal(''); refresh() }
  }
  const approveMPC = row => run(() => biz.put('/t60-wwtp-mpc/mpc/' + row.id + '/approve', {}), 'MPC 方案已审批').then(ok => ok && refresh())
  const startShockApproval = row => { setTarget(row); setApprovers({ one: '', two: '' }); setModal('shockApprove') }
  const submitShockApproval = async () => {
    const one = approvers.one.trim(); const two = approvers.two.trim()
    if (!one || !two || one === two) { toast.err('两名审批人必须填写且不能为同一人'); return }
    const ok = await run(() => biz.put('/t60-wwtp-mpc/shocks/' + target.id + '/approve', { approverOne: one, approverTwo: two }), '双人审批已记录，保持人工应急处置')
    if (ok) { setModal(''); refresh() }
  }
  const confirmCHP = row => run(() => biz.put('/t60-wwtp-mpc/chp/' + row.id + '/confirm', {}), '能源回收收益已确认').then(ok => ok && refresh())
  const plantName = id => { const plant = plants.find(p => String(p.id) === String(id)); return plant?.shortName || plant?.name || '--' }
  const columns = tab === 'mpc' ? [
    { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'cod', t: 'COD（毫克/升）', num: true, r: row => display(row.cod) }, { k: 'nh3N', t: 'NH₃-N（毫克/升）', num: true, r: row => display(row.nh3N) },
    { k: 'targetAir', t: '目标风量', num: true, r: row => display(row.targetAir) }, { k: 'chemicalKg', t: '加药量（千克）', num: true, r: row => display(row.chemicalKg) }, { k: 'returnRatio', t: '外回流比', num: true, r: row => display(row.returnRatio) },
    { k: 'energySavingPct', t: '预期节电（%）', num: true, r: row => display(row.energySavingPct) }, { k: 'status', t: '状态', r: row => metaTag(row.status) }, { k: 'op', t: '审批', fixed: 'right', r: row => <Btn sm kind="soft" disabled={!row.withinBounds || row.approved} onClick={() => approveMPC(row)}>审批下发</Btn> },
  ] : tab === 'shock' ? [
    { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'flowM3D', t: '进水流量（立方米/日）', num: true, r: row => display(row.flowM3D) }, { k: 'cod', t: 'COD（毫克/升）', num: true, r: row => display(row.cod) },
    { k: 'toxicityFactor', t: '毒性因子', num: true, r: row => display(row.toxicityFactor) }, { k: 'bufferAvailableM3', t: '可用池容（立方米）', num: true, r: row => display(row.bufferAvailableM3) },
    { k: 'diversionHours', t: '分流时长（小时）', num: true, r: row => display(row.diversionHours) }, { k: 'autoBypassAllowed', t: '自动旁路', r: row => <Tag c={row.autoBypassAllowed ? 'orange' : 'red'}>{row.autoBypassAllowed ? '受控准入' : '禁止'}</Tag> },
    { k: 'status', t: '处置状态', r: row => metaTag(row.status) }, { k: 'op', t: '审批', fixed: 'right', r: row => <Btn sm kind="soft" disabled={row.status === 'manual_dual_approved'} onClick={() => startShockApproval(row)}>双人审批</Btn> },
  ] : [
    { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'wetSludgeT', t: '湿污泥（吨）', num: true, r: row => display(row.wetSludgeT) }, { k: 'drySludgeT', t: '干基质量（吨）', num: true, r: row => display(row.drySludgeT) },
    { k: 'moisturePct', t: '含水率（%）', num: true, r: row => display(row.moisturePct) }, { k: 'biogasM3', t: '沼气产量（立方米）', num: true, r: row => display(row.biogasM3) },
    { k: 'powerKwh', t: 'CHP 发电（千瓦时）', num: true, r: row => display(row.powerKwh) }, { k: 'heatMj', t: '供热（兆焦）', num: true, r: row => display(row.heatMj) },
    { k: 'dryingHeatMj', t: '干化耗热（兆焦）', num: true, r: row => display(row.dryingHeatMj) }, { k: 'deviationPct', t: '守恒偏差（%）', num: true, r: row => display(row.deviationPct) }, { k: 'status', t: '状态', r: row => metaTag(row.status) },
    { k: 'op', t: '操作', fixed: 'right', r: row => <Btn sm kind="soft" disabled={row.status === 'confirmed' || row.confirmed} onClick={() => confirmCHP(row)} title={row.status === 'deviation_blocked' ? '计量完整且守恒偏差不超过 ±10% 后方可确认' : undefined}>确认收益</Btn> },
  ]
  const statuses = tab === 'mpc' ? ['simulated', 'approved', 'rejected'] : tab === 'shock' ? ['manual_review', 'emergency_dual_approval', 'manual_dual_approved'] : ['draft', 'balanced', 'deviation_blocked', 'confirmed']
  const statusOptions = statuses.map(value => ({ v: value, n: STATUS[value][1] }))
  const needsAttention = rows.filter(row => tab === 'mpc' ? row.status === 'rejected' : tab === 'shock' ? row.status === 'emergency_dual_approval' : row.status === 'deviation_blocked').length
  return <div style={{ display: 'grid', gap: 14 }}>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">污水处理 MPC、异常进水应急与能源平衡</h2><div className="biz-page-s">过程控制建议先仿真、再按安全边界审批；异常进水由人工双人会审，能源收益按计量完整度和守恒偏差确认</div></div></div>
    <Tabs value={tab} onChange={value => { setTab(value); setStatus('') }} items={[{ k: 'mpc', n: '精准曝气/加药 MPC 仿真', icon: 'sliders' }, { k: 'shock', n: '异常进水冲击应急', icon: 'alertTriangle' }, { k: 'chp', n: '污泥与沼气 CHP 能量平衡', icon: 'activity' }]} />
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))', gap: 10 }}><Stat k="当前厂站记录" v={rows.length} tone="blue" icon="clipboard" /><Stat k="安全门禁关注" v={needsAttention} tone="red" icon="shield" /><Stat k={tab === 'mpc' ? '可审批下发' : tab === 'shock' ? '待双人审批' : '待确认收益'} v={rows.filter(row => tab === 'mpc' ? row.withinBounds && !row.approved : tab === 'shock' ? row.status === 'emergency_dual_approval' : row.status === 'balanced').length} tone="orange" icon="checkCircle" /></div>
    <Card title={tab === 'mpc' ? '精准曝气、加药与回流仿真' : tab === 'shock' ? '异常进水冲击与应急分流' : '污泥干化焚烧与沼气 CHP 能量平衡'} icon={tab === 'mpc' ? 'sliders' : tab === 'shock' ? 'alertTriangle' : 'activity'}>
      <FilterBar right={<><Btn sm icon="refresh" disabled={activeState.loading} onClick={refresh}>刷新</Btn><Btn sm kind="pri" icon="plus" onClick={openNew}>新建测算</Btn></>}><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /><Select value={status} onChange={setStatus} all="全部状态" options={statusOptions} /></FilterBar>
      {!plants.length && <div className="biz-alert biz-err">当前账号没有可访问的厂站，无法查看或登记业务数据。</div>}
      <Table columns={columns} rows={rows} loading={activeState.loading} empty={!plants.length ? '没有可访问的厂站' : '暂无业务记录'} />
    </Card>
    {modal === 'mpc' && <Modal title="精准曝气与加药 MPC 仿真" onClose={() => !busy && setModal('')} width={760} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitMPC}>运行仿真</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect value={mpcForm.plantId} onChange={plantId => setMpcForm({ ...mpcForm, plantId })} all={false} plants={plants} /></Field>{formFields(mpcForm, setMpcForm, [['cod', '进水 COD（毫克/升）'], ['nh3N', '进水 NH₃-N（毫克/升）'], ['tn', '进水 TN（毫克/升）'], ['tp', '进水 TP（毫克/升）'], ['do', '溶解氧 DO（毫克/升）'], ['mlss', '污泥浓度 MLSS（毫克/升）'], ['baselineAir', '基准风量（立方米/小时）']] )}</div><div className="biz-muted">系统校验变化率、设备边界和出水限值；超界自动回退基准风量并禁止审批下发。</div></Modal>}
    {modal === 'shock' && <Modal title="异常进水冲击测算" onClose={() => !busy && setModal('')} width={700} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitShock}>识别并测算</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect value={shockForm.plantId} onChange={plantId => setShockForm({ ...shockForm, plantId })} all={false} plants={plants} /></Field>{formFields(shockForm, setShockForm, [['flowM3D', '进水流量（立方米/日）'], ['cod', 'COD（毫克/升）'], ['toxicityFactor', '毒性因子'], ['bufferAvailableM3', '调蓄可用池容（立方米）']])}<Field label="关键测点状态"><Check checked={shockForm.sensorValid} onChange={sensorValid => setShockForm({ ...shockForm, sensorValid })}>关键测点有效</Check></Field></div><div className="biz-alert">毒性超标或关键测点失效时禁止自动旁路排放，并转人工应急双人审批。</div></Modal>}
    {modal === 'chp' && <Modal title="污泥与沼气 CHP 能量平衡核算" onClose={() => !busy && setModal('')} width={760} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCHP}>核算并保存</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect value={chpForm.plantId} onChange={plantId => setChpForm({ ...chpForm, plantId })} all={false} plants={plants} /></Field>{formFields(chpForm, setChpForm, [['wetSludgeT', '湿污泥量（吨）'], ['moisturePct', '含水率（%）'], ['heatingValueMjKg', '污泥热值（兆焦/千克）'], ['biogasM3', '沼气产量（立方米）'], ['biogasUsedM3', '沼气用量（立方米）'], ['powerKwh', 'CHP 发电量（千瓦时）'], ['heatMj', 'CHP 供热量（兆焦）'], ['dryingHeatMj', '干化耗热（兆焦）']])}<Field label="计量状态"><Check checked={chpForm.metersComplete} onChange={metersComplete => setChpForm({ ...chpForm, metersComplete })}>关键计量数据完整</Check></Field></div><div className="biz-muted">系统计算湿/干基质量、能量输入与守恒偏差；计量缺失或偏差超过 ±10% 时禁止确认能源回收收益。</div></Modal>}
    {modal === 'shockApprove' && target && <Modal title="异常进水人工应急双人审批" onClose={() => !busy && setModal('')} width={560} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitShockApproval}>提交双人审批</Btn></>}><div className="biz-alert" style={{ marginBottom: 12 }}>双人审批只登记人工应急处置责任人，不会启用自动旁路排放。</div><div className="biz-form"><Field label="第一审批人" req><Input value={approvers.one} onChange={one => setApprovers({ ...approvers, one })} placeholder="姓名" /></Field><Field label="第二审批人" req><Input value={approvers.two} onChange={two => setApprovers({ ...approvers, two })} placeholder="须与第一审批人不同" /></Field></div></Modal>}
  </div>
}
