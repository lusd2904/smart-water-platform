import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const riskMeta = { low: ['green', '低风险'], medium: ['orange', '中风险'], high: ['red', '高风险'] }
const show = v => v == null || v === '' ? '--' : v
const percent = v => v == null || v === '' ? '--' : (Number(v) * 100).toFixed(0) + '%'
const empty = () => ({ plantId: '', name: '', radarCoverage: '.9', rainGaugeOnline: '.9', hydroQc: '.9', threshold: '.8', rainMm: '', runoffCoefficient: '.6', areaKm2: '', initialRainMm: '', evapMm: '0', storageMm: '0', population: '', damSection: '', antTrail: '', riskLevel: 'medium', owner: '' })

export default function HydroModelThreeLinesOps() {
  const [tab, setTab] = useState('forecast'), [plantId, setPlantId] = useState(''), [modal, setModal] = useState(false), [form, setForm] = useState(empty)
  const [reviewTarget, setReviewTarget] = useState(null), [reviewer, setReviewer] = useState('')
  const plants = usePlants(), [run, busy] = useAct()
  const forecast = useLoad(() => biz.get('/t60-hydro-model/three-line-runs', { plantId }), [plantId])
  const xaj = useLoad(() => biz.get('/t60-hydro-model/xaj-scenarios', { plantId }), [plantId])
  const termite = useLoad(() => biz.get('/t60-hydro-model/termite-hazards', { plantId }), [plantId])
  const states = { forecast, xaj, termite }, rows = states[tab].data?.list ?? [], refresh = () => Object.values(states).forEach(s => s.reload())
  const act = (path, body, message) => run(async () => { await biz.post(path, body); toast.ok(message); refresh(); return true })
  const create = () => { setForm({ ...empty(), plantId: plantId || (plants[0] ? String(plants[0].id) : '') }); setModal(true) }
  const save = () => {
    const n = key => Number(form[key]), base = { plantId: Number(form.plantId), name: form.name.trim() }
    let path, body
    if (tab === 'forecast') { path = '/t60-hydro-model/three-line-runs'; body = { ...base, radarCoverage: n('radarCoverage'), rainGaugeOnline: n('rainGaugeOnline'), hydroQc: n('hydroQc'), threshold: n('threshold'), rainMm: n('rainMm'), runoffCoefficient: n('runoffCoefficient') } }
    if (tab === 'xaj') { path = '/t60-hydro-model/xaj-scenarios'; body = { ...base, areaKm2: n('areaKm2'), initialRainMm: n('initialRainMm'), evapMm: n('evapMm'), storageMm: n('storageMm'), runoffCoefficient: n('runoffCoefficient'), population: n('population') } }
    if (tab === 'termite') { path = '/t60-hydro-model/termite-hazards'; body = { plantId: Number(form.plantId), damSection: form.damSection.trim(), antTrail: form.antTrail.trim(), riskLevel: form.riskLevel, owner: form.owner.trim() } }
    if (!body.plantId || (tab === 'termite' ? !body.damSection : !body.name)) { toast.err('请选择厂站并填写必填内容'); return }
    run(async () => { await biz.post(path, body); toast.ok('已保存并完成推演'); setModal(false); refresh(); return true })
  }
  const columns = tab === 'forecast' ? [
    { k: 'name', t: '融合预报' }, { k: 'radarCoverage', t: '雷达覆盖率', r: r => percent(r.radarCoverage) }, { k: 'rainGaugeOnline', t: '雨量站在线率', r: r => percent(r.rainGaugeOnline) }, { k: 'hydroQc', t: '水文质控率', r: r => percent(r.hydroQc) }, { k: 'runoffMm', t: '径流深（毫米）', r: r => show(r.runoffMm) },
    { k: 'status', t: '状态', r: r => <Tag c={r.status === 'degraded' ? 'orange' : 'green'}>{r.status === 'degraded' ? '降级预报' : '正常'}</Tag> }, { k: 'op', t: '操作', r: r => <Btn sm disabled={r.published || r.status === 'degraded'} onClick={() => act('/t60-hydro-model/three-line-runs/' + r.id + '/publish', {}, '确定性预警已发布')}>{r.published ? '已发布' : '发布预警'}</Btn> },
  ] : tab === 'xaj' ? [
    { k: 'name', t: '推演场景' }, { k: 'peakM3s', t: '洪峰（立方米/秒）', r: r => show(r.peakM3s) }, { k: 'volumeM3', t: '洪量（立方米）', r: r => show(r.volumeM3) }, { k: 'inundationKm2', t: '淹没面积（平方公里）', r: r => show(r.inundationKm2) }, { k: 'population', t: '影响人口', r: r => show(r.population) }, { k: 'reviewed', t: '专家审签', r: r => r.reviewed ? '已审签' : '待审签' },
    { k: 'op', t: '操作', r: r => <span><Btn sm disabled={r.reviewed} onClick={() => { setReviewTarget(r); setReviewer('') }}>专家复核</Btn><Btn sm disabled={r.evacuationBasis} onClick={() => act('/t60-hydro-model/xaj-scenarios/' + r.id + '/evacuation-basis', {}, '已设置撤离依据')}>{r.evacuationBasis ? '已设为依据' : '设为撤离依据'}</Btn></span> },
  ] : [
    { k: 'damSection', t: '坝段' }, { k: 'antTrail', t: '蚁路与隐患' }, { k: 'riskLevel', t: '风险等级', r: r => { const [c, n] = riskMeta[r.riskLevel] || ['gray', '--']; return <Tag c={c}>{n}</Tag> } }, { k: 'owner', t: '责任人' },
    { k: 'op', t: '闭环操作', r: r => <span><Btn sm onClick={() => act('/t60-hydro-model/termite-hazards/' + r.id + '/dispatch', {}, '已派单')}>派单</Btn><Btn sm onClick={() => act('/t60-hydro-model/termite-hazards/' + r.id + '/recheck', {}, '已复查')}>复查</Btn><Btn sm kind='ok' onClick={() => act('/t60-hydro-model/termite-hazards/' + r.id + '/close', {}, '隐患已销号')}>销号</Btn></span> },
  ]
  const title = tab === 'forecast' ? '三道防线雨洪预报' : tab === 'xaj' ? '新安江与溃坝推演' : '小水库白蚁隐患巡查'
  return <><div className='biz-page-hd'><div><h2 className='biz-page-t'>水利模型与小水库运行</h2><div className='biz-page-s'>融合监测、洪水演算及小水库隐患闭环管理</div></div><span className='biz-sp'/><Btn sm icon='refresh' onClick={refresh}>刷新</Btn></div>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'forecast', n: '三道防线雨洪预报' }, { k: 'xaj', n: '新安江与溃坝推演' }, { k: 'termite', n: '小水库白蚁隐患巡查' }]}/>
    <div className='biz-stats'><Stat k='当前记录' v={rows.length} unit='条' tone='blue'/><Stat k='待处置' v={tab === 'forecast' ? rows.filter(r => r.status === 'degraded').length : tab === 'xaj' ? rows.filter(r => !r.reviewed).length : rows.filter(r => !r.closed).length} unit='条' tone='orange'/><Stat k='发布、审签或销号' v={tab === 'forecast' ? rows.filter(r => r.published).length : tab === 'xaj' ? rows.filter(r => r.reviewed).length : rows.filter(r => r.closed).length} unit='条' tone='green'/></div>
    <Card title={title} sub={tab === 'forecast' ? '覆盖率不足时降级并拦截确定性预警' : tab === 'xaj' ? '专家复核审签后方可作为撤离依据' : '高风险隐患须派单并复查后销号'}><FilterBar right={<Btn kind='pri' onClick={create}>+ 新建记录</Btn>}><PlantSelect value={plantId} onChange={setPlantId} plants={plants}/></FilterBar><Table loading={states[tab].loading} rows={rows} columns={columns}/></Card>
    {modal && <Modal title={'新增' + title} onClose={() => setModal(false)} footer={<><Btn onClick={() => setModal(false)}>取消</Btn><Btn kind='pri' loading={busy} onClick={save}>保存</Btn></>}><Field label='厂站' req><PlantSelect value={form.plantId} onChange={v => setForm({ ...form, plantId: v })} all={false} plants={plants}/></Field>{tab !== 'termite' && <Field label='名称' req><Input value={form.name} onChange={v => setForm({ ...form, name: v })}/></Field>}
      {tab === 'forecast' && <>{[['radarCoverage', '雷达覆盖率'], ['rainGaugeOnline', '雨量站在线率'], ['hydroQc', '水文质控率'], ['threshold', '降级阈值'], ['rainMm', '滚动降雨（毫米）'], ['runoffCoefficient', '产流系数']].map(([k, label]) => <Field key={k} label={label}><Input type='number' min='0' step='0.01' value={form[k]} onChange={v => setForm({ ...form, [k]: v })}/></Field>)}</>}
      {tab === 'xaj' && <>{[['areaKm2', '流域面积（平方公里）'], ['initialRainMm', '初期降雨（毫米）'], ['evapMm', '蒸散（毫米）'], ['storageMm', '蓄水容量（毫米）'], ['runoffCoefficient', '径流系数'], ['population', '预估影响人口（人）']].map(([k, label]) => <Field key={k} label={label}><Input type='number' min='0' step='0.01' value={form[k]} onChange={v => setForm({ ...form, [k]: v })}/></Field>)}</>}
      {tab === 'termite' && <><Field label='坝段' req><Input value={form.damSection} onChange={v => setForm({ ...form, damSection: v })}/></Field><Field label='蚁路与隐患'><Area value={form.antTrail} onChange={v => setForm({ ...form, antTrail: v })}/></Field><Field label='风险等级'><Select value={form.riskLevel} onChange={v => setForm({ ...form, riskLevel: v })} options={Object.entries(riskMeta).map(([v, [, n]]) => ({ v, n }))}/></Field><Field label='责任人'><Input value={form.owner} onChange={v => setForm({ ...form, owner: v })}/></Field></>}
    </Modal>}
    {reviewTarget && <Modal title='专家复核审签' onClose={() => setReviewTarget(null)} footer={<><Btn onClick={() => setReviewTarget(null)}>取消</Btn><Btn kind='pri' loading={busy} onClick={() => { if (!reviewer.trim()) { toast.err('请填写专家姓名及审签信息'); return } run(async () => { await biz.post('/t60-hydro-model/xaj-scenarios/' + reviewTarget.id + '/review', { reviewer: reviewer.trim() }); toast.ok('专家复核已审签'); setReviewTarget(null); refresh(); return true }) }}>确认审签</Btn></>}><p>场景：{show(reviewTarget.name)}</p><Field label='专家姓名与审签信息' req><Input value={reviewer} onChange={setReviewer}/></Field></Modal>}</>
}
