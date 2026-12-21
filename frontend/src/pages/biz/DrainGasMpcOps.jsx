import React, { useEffect, useMemo, useState } from 'react'
import { biz, Btn, Card, Check, Field, FilterBar, Input, Modal, PlantSelect, Select, Stat, Table, Tabs, Tag, toast, useAct, useLoad, usePlants } from './kit'

const GAS_STATUS = { normal: ['green', '正常'], warning: ['orange', '预警'], emergency: ['red', '紧急'], released: ['blue', '已复工放行'], unknown_blocked: ['gray', '测值无效，禁止复位'] }
const CSO_STATUS = { proposed: ['blue', '待人工审批'], ready: ['green', '已批准可执行'], blocked: ['red', '测点缺失或参数无效'] }
const metaTag = (map, value) => { const [c, n] = map[value] || ['gray', '状态未知']; return <Tag c={c}>{n}</Tag> }
const display = value => value == null || value === '' ? '--' : value
const freshGas = plantId => ({ plantId, pointName: '', h2s: '', ch4: '', co: '', o2: '' })
const freshCSO = plantId => ({ plantId, rainForecastMm: '', storageCapacityM3: '', storageAvailableM3: '', riverLevelM: '', influentWeight: '1', sensorsComplete: false })
const numericFields = (fields, setFields, specs) => specs.map(([key, label]) => <Field key={key} label={label} req><Input type="number" min="0" step="any" value={fields[key]} onChange={value => setFields({ ...fields, [key]: value })} /></Field>)

export default function DrainGasMpcOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('gas')
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [modal, setModal] = useState('')
  const [target, setTarget] = useState(null)
  const [gasForm, setGasForm] = useState(freshGas(''))
  const [csoForm, setCsoForm] = useState(freshCSO(''))
  const [gateForm, setGateForm] = useState({ h2s: '', ch4: '', co: '', o2: '', ventConfirmed: false, evacuationCounted: false })
  const [run, busy] = useAct()
  const gasState = useLoad(() => biz.get('/t60-drain-mpc/gas', { plantId }), [plantId])
  const csoState = useLoad(() => biz.get('/t60-drain-mpc/cso', { plantId }), [plantId])
  const gasRows = useMemo(() => (gasState.data?.list || []).filter(row => !status || row.status === status), [gasState.data, status])
  const csoRows = useMemo(() => (csoState.data?.list || []).filter(row => !status || row.status === status), [csoState.data, status])
  useEffect(() => {
    if (plants.length && !gasForm.plantId) setGasForm(freshGas(String(plants[0].id)))
    if (plants.length && !csoForm.plantId) setCsoForm(freshCSO(String(plants[0].id)))
  }, [plants, gasForm.plantId, csoForm.plantId])
  const refresh = () => { gasState.reload(); csoState.reload() }
  const startNew = () => { if (!plants.length) { toast.err('当前账号没有可用厂站'); return }; setTarget(null); if (tab === 'gas') { setGasForm(freshGas(String(plants[0].id))); setModal('gas') } else { setCsoForm(freshCSO(String(plants[0].id))); setModal('cso') } }
  const submitGas = async () => {
    if (!gasForm.plantId || !gasForm.pointName.trim() || [gasForm.h2s, gasForm.ch4, gasForm.co, gasForm.o2].some(v => v === '')) { toast.err('请完整填写厂站、测点和四项气体测值'); return }
    const ok = await run(() => biz.post('/t60-drain-mpc/gas', { ...gasForm, plantId: Number(gasForm.plantId), h2s: Number(gasForm.h2s), ch4: Number(gasForm.ch4), co: Number(gasForm.co), o2: Number(gasForm.o2) }), '气体测值已评估并登记')
    if (ok) { setModal(''); refresh() }
  }
  const submitCSO = async () => {
    if (!csoForm.plantId || [csoForm.rainForecastMm, csoForm.storageCapacityM3, csoForm.storageAvailableM3, csoForm.riverLevelM, csoForm.influentWeight].some(v => v === '')) { toast.err('请完整填写厂站、降雨、水位、库容和冲击权重'); return }
    const ok = await run(() => biz.post('/t60-drain-mpc/cso', { ...csoForm, plantId: Number(csoForm.plantId), rainForecastMm: Number(csoForm.rainForecastMm), storageCapacityM3: Number(csoForm.storageCapacityM3), storageAvailableM3: Number(csoForm.storageAvailableM3), riverLevelM: Number(csoForm.riverLevelM), influentWeight: Number(csoForm.influentWeight) }), '初雨滚动调度方案已生成')
    if (ok) { setModal(''); refresh() }
  }
  const openReset = row => { setTarget(row); setGateForm({ h2s: '', ch4: '', co: '', o2: '', ventConfirmed: false, evacuationCounted: false }); setModal('reset') }
  const submitReset = async () => {
    if (!target || [gateForm.h2s, gateForm.ch4, gateForm.co, gateForm.o2].some(v => v === '') || !gateForm.ventConfirmed || !gateForm.evacuationCounted) { toast.err('复测值、通风确认和撤离清点均须完成'); return }
    const ok = await run(() => biz.put('/t60-drain-mpc/gas/' + target.id + '/reset', { retested: true, ventConfirmed: gateForm.ventConfirmed, evacuationCounted: gateForm.evacuationCounted, h2s: Number(gateForm.h2s), ch4: Number(gateForm.ch4), co: Number(gateForm.co), o2: Number(gateForm.o2) }), '复测通过，联锁已复位并放行')
    if (ok) { setModal(''); refresh() }
  }
  const approveCSO = row => run(() => biz.put('/t60-drain-mpc/cso/' + row.id + '/approve', {}), '调度方案已审批').then(ok => ok && refresh())
  const plantName = id => { const plant = plants.find(p => String(p.id) === String(id)); return plant?.shortName || plant?.name || '--' }
  const gasColumns = [
    { k: 'plantId', t: '厂站', r: row => plantName(row.plantId) }, { k: 'pointName', t: '测点名称' },
    { k: 'h2s', t: 'H₂S（ppm）', num: true, r: row => display(row.h2s) }, { k: 'ch4', t: 'CH₄（%LEL）', num: true, r: row => display(row.ch4) },
    { k: 'co', t: 'CO（ppm）', num: true, r: row => display(row.co) }, { k: 'o2', t: 'O₂（%）', num: true, r: row => display(row.o2) },
    { k: 'status', t: '联锁状态', r: row => metaTag(GAS_STATUS, row.status) }, { k: 'op', t: '操作', fixed: 'right', r: row => <Btn sm kind="soft" onClick={() => openReset(row)}>复测与复位</Btn> },
  ]
  const csoColumns = [
    { k: 'rainForecastMm', t: '预报雨量（毫米）', num: true, r: row => display(row.rainForecastMm) }, { k: 'storageAvailableM3', t: '可用库容（立方米）', num: true, r: row => display(row.storageAvailableM3) },
    { k: 'riverLevelM', t: '下游河道水位（米）', num: true, r: row => display(row.riverLevelM) }, { k: 'diversionM3', t: '建议调度量（立方米）', num: true, r: row => display(row.diversionM3) },
    { k: 'overflowReductionPct', t: '溢流削减率（%）', num: true, r: row => display(row.overflowReductionPct) }, { k: 'status', t: '方案状态', r: row => metaTag(CSO_STATUS, row.status) },
    { k: 'op', t: '操作', fixed: 'right', r: row => <Btn sm kind="soft" disabled={!row.sensorsComplete || !row.inputsValid || row.approved} onClick={() => approveCSO(row)}>人工审批</Btn> },
  ]
  const activeRows = tab === 'gas' ? gasRows : csoRows
  const activeState = tab === 'gas' ? gasState : csoState
  const emptyPlant = plants.length === 0
  return <div style={{ display: 'grid', gap: 14 }}>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">井下气体与作业联锁、CSO 初雨调度</h2><div className="biz-page-s">气体复测、通风与人员清点联锁；结合雨量、调蓄库容、河道水位和进厂冲击生成初雨滚动方案</div></div></div>
    <Tabs value={tab} onChange={value => { setTab(value); setStatus('') }} items={[{ k: 'gas', n: '井下气体与作业联锁', icon: 'shield' }, { k: 'cso', n: 'CSO 与初雨多目标调度', icon: 'cloudRain' }]} />
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))', gap: 10 }}>
      <Stat k="当前厂站记录" v={activeRows.length} tone="blue" icon="clipboard" />
      <Stat k="安全门禁阻断" v={activeRows.filter(row => tab === 'gas' ? ['emergency', 'unknown_blocked'].includes(row.status) : row.status === 'blocked').length} tone="red" icon="alertTriangle" />
      <Stat k={tab === 'gas' ? '预警测点' : '待人工审批'} v={activeRows.filter(row => tab === 'gas' ? row.status === 'warning' : row.status === 'proposed').length} tone="orange" icon="activity" />
    </div>
    <Card title={tab === 'gas' ? '气体监测记录' : '初雨调度方案'} icon={tab === 'gas' ? 'shield' : 'cloudRain'}>
      <FilterBar right={<><Btn sm icon="refresh" disabled={activeState.loading} onClick={refresh}>刷新</Btn><Btn sm kind="pri" icon="plus" onClick={startNew}>新建记录</Btn></>}>
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
        <Select value={status} onChange={setStatus} all="全部状态" options={Object.entries(tab === 'gas' ? GAS_STATUS : CSO_STATUS).map(([v, [, n]]) => ({ v, n }))} />
      </FilterBar>
      {emptyPlant && <div className="biz-alert biz-err">当前账号没有可访问的厂站，无法查看或登记业务数据。</div>}
      <Table columns={tab === 'gas' ? gasColumns : csoColumns} rows={activeRows} loading={activeState.loading} empty={emptyPlant ? '没有可访问的厂站' : '暂无业务记录'} />
    </Card>
    {modal === 'gas' && <Modal title="登记井下气体测值" onClose={() => !busy && setModal('')} width={680} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitGas}>评估并保存</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect value={gasForm.plantId} onChange={plantId => setGasForm({ ...gasForm, plantId })} all={false} plants={plants} /></Field><Field label="测点名称" req><Input value={gasForm.pointName} onChange={pointName => setGasForm({ ...gasForm, pointName })} placeholder="如：北区检查井 G-07" /></Field>{numericFields(gasForm, setGasForm, [['h2s', 'H₂S（ppm）'], ['ch4', 'CH₄（%LEL）'], ['co', 'CO（ppm）'], ['o2', 'O₂（%）']])}</div></Modal>}
    {modal === 'cso' && <Modal title="生成 CSO 初雨滚动方案" onClose={() => !busy && setModal('')} width={700} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCSO}>计算并保存</Btn></>}><div className="biz-form"><Field label="所属厂站" req><PlantSelect value={csoForm.plantId} onChange={plantId => setCsoForm({ ...csoForm, plantId })} all={false} plants={plants} /></Field>{numericFields(csoForm, setCsoForm, [['rainForecastMm', '预报雨量（毫米）'], ['storageCapacityM3', '调蓄池总库容（立方米）'], ['storageAvailableM3', '当前可用库容（立方米）'], ['riverLevelM', '下游河道水位（米）'], ['influentWeight', '进厂冲击权重']])}<Field label="关键测点状态" hint="缺测时方案将被阻断，需补齐后重新生成"><Check checked={csoForm.sensorsComplete} onChange={sensorsComplete => setCsoForm({ ...csoForm, sensorsComplete })}>关键测点数据齐全</Check></Field></div></Modal>}
    {modal === 'reset' && target && <Modal title="气体复测与联锁复位" onClose={() => !busy && setModal('')} width={680} footer={<><Btn disabled={busy} onClick={() => setModal('')}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitReset}>复测确认并放行</Btn></>}><div className="biz-alert" style={{ marginBottom: 12 }}>复测结果须处于合格范围，同时确认已通风并完成人员撤离清点。任何一项未完成都会拒绝复位。</div><div className="biz-form">{numericFields(gateForm, setGateForm, [['h2s', '复测 H₂S（ppm）'], ['ch4', '复测 CH₄（%LEL）'], ['co', '复测 CO（ppm）'], ['o2', '复测 O₂（%）']])}<Field label="现场安全确认" full><Check checked={gateForm.ventConfirmed} onChange={ventConfirmed => setGateForm({ ...gateForm, ventConfirmed })}>通风已确认</Check><Check checked={gateForm.evacuationCounted} onChange={evacuationCounted => setGateForm({ ...gateForm, evacuationCounted })}>作业人员已撤离并清点</Check></Field></div></Modal>}
  </div>
}
