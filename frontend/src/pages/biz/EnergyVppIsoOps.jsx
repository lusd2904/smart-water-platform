import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, FilterBar, PlantSelect, Modal, Tag, Btn, Field, Input, Select, Area, Check, Tabs, Table, toast } from './kit'

const tabs = [{ k: 'pump', n: '错峰抽水' }, { k: 'demand', n: '最大需量' }, { k: 'vpp', n: '需求响应' }, { k: 'enpi', n: '工艺能效' }]
const statusText = { planned: '已编计划', published: '已发布', normal: '正常', yellow: '黄色预警', red: '红色告警', 待核准: '待核准', 已结算: '已结算', 未达标: '未达标', 待评审: '待评审', 待改进审批: '待改进审批', 已批准: '已批准', '已编计划': '已编计划', '已发布': '已发布' }
const badge = s => <Tag c={s === 'red' || s === '未达标' ? 'red' : s === 'yellow' || s === '待改进审批' ? 'orange' : s === '已结算' || s === '已批准' || s === 'published' || s === '已发布' || s === 'normal' ? 'green' : 'blue'}>{statusText[s] || '待处理'}</Tag>
const blank = { plantId: '', name: '', peakPrice: '', flatPrice: '', valleyPrice: '', plannedVolume: '', predictedMinLevel: '', safetyLevel: '', worstPressure: '0.16', period: '', contractKw: '', measuredKw: '', peakShaving: '', eventName: '', declaredKw: '', durationHours: '', subsidyRate: '', processSection: '', baseline: '', measured: '', cause: '', improvement: '' }

export default function EnergyVppIsoOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('pump')
  const [plantId, setPlantId] = useState('')
  const [show, setShow] = useState(false)
  const [statusFilter, setStatusFilter] = useState('')
  const [acknowledged, setAcknowledged] = useState(false)
  const [run, busy] = useAct()
  const paths = { pump: '/pump-plans', demand: '/demand-records', vpp: '/vpp-responses', enpi: '/enpi-reviews' }
  const state = useLoad(() => biz.get('/t62-energy-mgt' + paths[tab], plantId ? { plantId } : {}), [tab, plantId])
  const rows = (state.data?.list || []).filter(r => !statusFilter || r.status === statusFilter)
  const reload = () => state.reload()
  const action = (row, suffix, label) => <Btn sm disabled={busy} onClick={async () => { const done = await run(() => biz.put('/t62-energy-mgt' + paths[tab] + '/' + row.id + '/' + suffix, {}), label + '完成'); if (done) reload() }}>{label}</Btn>
  const createLabel = { pump: '新增抽水计划', demand: '登记需量', vpp: '登记需求响应', enpi: '新增工艺评审' }[tab]
  const columns = tab === 'pump' ? [
    { k: 'name', t: '计划名称' }, { k: 'plannedVolume', t: '计划抽水量（m³）' }, { k: 'predictedMinLevel', t: '预测最低液位（m）' }, { k: 'worstPressure', t: '最不利点压力（MPa）' }, { k: 'savingEstimate', t: '节省估算（元）' }, { k: 'status', t: '状态', r: r => badge(r.status) }, { k: 'op', t: '操作', r: r => (r.status === 'published' || r.status === '已发布') ? badge(r.status) : action(r, 'publish', '发布') },
  ] : tab === 'demand' ? [
    { k: 'period', t: '统计期间' }, { k: 'contractKw', t: '合同需量（kW）' }, { k: 'measuredKw', t: '实测最大需量（kW）' }, { k: 'loadRate', t: '负荷率（%）' }, { k: 'status', t: '状态', r: r => badge(r.status) }, { k: 'peakShaving', t: '削峰措施' }, { k: 'op', t: '操作', r: r => r.archived ? badge('已批准') : action(r, 'archive', '闭环归档') },
  ] : tab === 'vpp' ? [
    { k: 'eventName', t: '响应事件' }, { k: 'declaredKw', t: '申报削减（kW）' }, { k: 'measuredKw', t: '实测削减（kW）' }, { k: 'achievementRate', t: '达标率（%）' }, { k: 'subsidyAmount', t: '核算补贴（元）' }, { k: 'status', t: '状态', r: r => badge(r.status) }, { k: 'op', t: '操作', r: r => r.status === '已结算' ? badge(r.status) : action(r, 'settle', '核准结算') },
  ] : [
    { k: 'processSection', t: '工艺段' }, { k: 'baseline', t: '能耗基线' }, { k: 'measured', t: '实测单耗' }, { k: 'deviationRate', t: '偏差率（%）' }, { k: 'cause', t: '原因分析' }, { k: 'status', t: '状态', r: r => badge(r.status) }, { k: 'op', t: '操作', r: r => r.status === '已批准' ? badge(r.status) : action(r, 'approve', '审批改进') },
  ]
  const [formState, setFormState] = useState(blank)
  const set = k => v => setFormState(f => ({ ...f, [k]: v }))
  const values = formState
  const submit = async () => {
    if (!Number(values.plantId || plantId)) { toast.err('请先选择所属厂站'); return }
    const payload = { ...values, plantId: Number(values.plantId || plantId) }
    const numberKeys = ['peakPrice','flatPrice','valleyPrice','plannedVolume','predictedMinLevel','safetyLevel','worstPressure','contractKw','measuredKw','declaredKw','durationHours','subsidyRate','baseline','measured']
    numberKeys.forEach(k => { if (payload[k] === '' || payload[k] == null) delete payload[k]; else payload[k] = Number(payload[k]) })
    const done = await run(() => biz.post('/t62-energy-mgt' + paths[tab], payload), '业务记录已保存')
    if (done) { setShow(false); setFormState(blank); reload() }
  }
  return <>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">能源管理与虚拟电厂运营</h2><div className="biz-page-s">统筹能源绩效、清水池错峰调度、需量风险与需求响应结算</div></div><span className="biz-sp" /><Btn sm onClick={reload}>刷新</Btn></div>
    <div className="biz-stats"><Stat k="当前业务记录" v={rows.length} unit="条" tone="blue" icon="layers" /><Stat k="安全液位红线" v="在线校验" tone="green" icon="shield" /><Stat k="最不利点压力" v="0.16" unit="MPa" tone="aqua" icon="drop" /><Stat k="需量预警线" v="90%" tone="orange" icon="alert" /></div>
    <Tabs items={tabs} value={tab} onChange={setTab} />
    <FilterBar right={<Btn kind="pri" onClick={() => {setAcknowledged(false);setFormState({ ...blank, plantId: plantId || (plants[0] ? String(plants[0].id) : '')});setShow(true)}}>{createLabel}</Btn>}><PlantSelect value={plantId} onChange={setPlantId} plants={plants} /><Select value={statusFilter} onChange={setStatusFilter} all="全部状态" options={[{v:'normal',n:'正常'},{v:'yellow',n:'黄色预警'},{v:'red',n:'红色告警'},{v:'待核准',n:'待核准'},{v:'已结算',n:'已结算'},{v:'待评审',n:'待评审'},{v:'待改进审批',n:'待改进审批'},{v:'已批准',n:'已批准'}]} /></FilterBar>
    <Card title={tabs.find(x => x.k === tab)?.n}>{state.error && <div className="biz-alert biz-err">加载失败：{state.error}</div>}<Table columns={columns} rows={rows} loading={state.loading} empty="暂无业务记录" /></Card>
    {show && <Modal title={createLabel} onClose={() => setShow(false)} width={720} footer={<><Btn onClick={() => setShow(false)}>取消</Btn><Btn kind="pri" disabled={!acknowledged} loading={busy} onClick={submit}>保存</Btn></>}>
      <div className="biz-form-grid"><Field label="所属厂站" req><PlantSelect value={values.plantId} onChange={set('plantId')} plants={plants} all={false} /></Field>
      {tab === 'pump' && <><Field label="计划名称" req><Input value={values.name} onChange={set('name')} /></Field><Field label="峰段电价（元/kWh）"><Input type="number" value={values.peakPrice} onChange={set('peakPrice')} /></Field><Field label="平段电价（元/kWh）"><Input type="number" value={values.flatPrice} onChange={set('flatPrice')} /></Field><Field label="谷段电价（元/kWh）"><Input type="number" value={values.valleyPrice} onChange={set('valleyPrice')} /></Field><Field label="计划抽水量（m³）"><Input type="number" value={values.plannedVolume} onChange={set('plannedVolume')} /></Field><Field label="预测最低液位（m）"><Input type="number" value={values.predictedMinLevel} onChange={set('predictedMinLevel')} /></Field><Field label="安全液位红线（m）"><Input type="number" value={values.safetyLevel} onChange={set('safetyLevel')} /></Field><Field label="最不利点压力（MPa）"><Input type="number" value={values.worstPressure} onChange={set('worstPressure')} /></Field></>}
      {tab === 'demand' && <><Field label="统计期间"><Input value={values.period} onChange={set('period')} /></Field><Field label="合同需量（kW）"><Input type="number" value={values.contractKw} onChange={set('contractKw')} /></Field><Field label="实测最大需量（kW）"><Input type="number" value={values.measuredKw} onChange={set('measuredKw')} /></Field><Field label="削峰措施"><Area value={values.peakShaving} onChange={set('peakShaving')} /></Field></>}
      {tab === 'vpp' && <><Field label="响应事件"><Input value={values.eventName} onChange={set('eventName')} /></Field><Field label="申报削减功率（kW）"><Input type="number" value={values.declaredKw} onChange={set('declaredKw')} /></Field><Field label="响应时长（小时）"><Input type="number" value={values.durationHours} onChange={set('durationHours')} /></Field><Field label="补贴单价（元/kWh）"><Input type="number" value={values.subsidyRate} onChange={set('subsidyRate')} /></Field><Field label="实测削减功率（kW）"><Input type="number" value={values.measuredKw} onChange={set('measuredKw')} /></Field></>}
      {tab === 'enpi' && <><Field label="工艺段"><Input value={values.processSection} onChange={set('processSection')} /></Field><Field label="能耗基线"><Input type="number" value={values.baseline} onChange={set('baseline')} /></Field><Field label="实测单耗"><Input type="number" value={values.measured} onChange={set('measured')} /></Field><Field label="超基线原因分析"><Area value={values.cause} onChange={set('cause')} /></Field><Field label="改进措施"><Area value={values.improvement} onChange={set('improvement')} /></Field></>}
      </div>
      <Check checked={acknowledged} onChange={setAcknowledged}>我已核对厂站、计量口径与填报内容</Check>
      {tab === 'pump' && <div className="biz-alert">液位低于安全红线或最不利点压力低于 0.16 MPa 时，服务端将拦截发布。</div>}
    </Modal>}
  </>
}
