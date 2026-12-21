import React, { useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, Card, Stat, Tabs, Table, Btn, Modal,
  Field, Input, Area, Select, PlantSelect, FilterBar, Tag, toast,
} from './kit'

const ROOT = '/t61-site-hse'
const TYPES = [
  { k: 'projects', n: '危大工程审签门禁' }, { k: 'readings', n: '位移沉降与地下水监测' },
  { k: 'environments', n: '扬尘噪声联动' }, { k: 'assessments', n: '八大要素自评' },
  { k: 'issues', n: '扣分及否决项整改' }, { k: 'reviews', n: '年度复评留痕' },
]
const NUMBERS = ['displacementLimit', 'settlementLimit', 'waterLimit', 'displacement', 'settlement', 'water', 'pm10', 'noise', 'pm10Limit', 'noiseLimit', 'year', 'deduction']
const FIELDS = {
  projects: [['name', '工程名称'], ['kind', '危大工程类型', 'kind'], ['displacementLimit', '位移控制值（毫米）', 'number'], ['settlementLimit', '沉降控制值（毫米）', 'number'], ['waterLimit', '地下水位变化控制值（米）', 'number']],
  readings: [['projectId', '危大工程', 'project'], ['displacement', '位移（毫米）', 'number'], ['settlement', '沉降（毫米）', 'number'], ['water', '地下水位变化（米）', 'number'], ['retest', '本次是否整改后复测', 'boolean']],
  environments: [['location', '监测位置'], ['pm10', 'PM10（微克/立方米）', 'number'], ['noise', '噪声（分贝）', 'number'], ['pm10Limit', 'PM10限值（微克/立方米）', 'number'], ['noiseLimit', '噪声限值（分贝）', 'number']],
  assessments: [['year', '自评年度', 'number'], ['evaluator', '自评人']],
  issues: [['assessmentId', '关联自评', 'assessment'], ['element', '核心要素', 'element'], ['description', '问题及扣分依据', 'area'], ['deduction', '扣分（0至12.5分）', 'number'], ['veto', '是否一票否决项', 'boolean'], ['owner', '整改责任人']],
  reviews: [['assessmentId', '关联自评', 'assessment'], ['year', '复评年度', 'number'], ['reviewer', '复评人'], ['conclusion', '年度复评结论', 'area']],
  approve: [['expert', '论证专家'], ['opinion', '论证通过意见', 'area'], ['approvalDoc', '专家论证审签文件编号']],
  rectify: [['note', '整改措施及完成情况', 'area']],
  close: [['note', '整改措施及验证证据', 'area'], ['verifier', '销号核验人']],
}
const LABELS = { approve: '专家论证通过审签', start: '确认开工', rectify: '登记完成整改', resume: '确认复工', submit: '申报一级达标评审', close: '整改核验销号' }
const field = (k, t, render) => ({ k, t, ...(render ? { r: render } : {}) })

export default function SiteDangerHseStdOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('projects')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState({})
  const [run, busy] = useAct()
  const projects = useLoad(() => biz.get(ROOT + '/projects', { plantId }), [plantId, tick])
  const readings = useLoad(() => biz.get(ROOT + '/readings', { plantId }), [plantId, tick])
  const environments = useLoad(() => biz.get(ROOT + '/environments', { plantId }), [plantId, tick])
  const assessments = useLoad(() => biz.get(ROOT + '/assessments', { plantId }), [plantId, tick])
  const issues = useLoad(() => biz.get(ROOT + '/issues', { plantId }), [plantId, tick])
  const reviews = useLoad(() => biz.get(ROOT + '/reviews', { plantId }), [plantId, tick])
  const elements = useLoad(() => biz.get(ROOT + '/elements', { plantId }), [plantId])
  const states = { projects, readings, environments, assessments, issues, reviews }
  const rows = name => states[name].data?.list ?? []
  const st = states[tab]
  const plantName = id => plants.find(p => Number(p.id) === Number(id))?.name ?? '--'
  const projectName = id => rows('projects').find(p => p.id === id)?.name ?? '关联工程暂不可见'
  const assessmentName = a => `${plantName(a.plantId)} · ${a.year}年度 · #${a.id}`
  const open = (kind = tab, row = null) => {
    setForm({
      plantId: plantId || '', year: String(new Date().getFullYear()), kind: '深基坑', retest: 'false', veto: 'false', element: '0',
      pm10Limit: '150', noiseLimit: '70', scores: Array(8).fill(''), ...row,
    })
    setModal({ kind, row })
  }
  const save = () => run(async () => {
    const payload = { ...form }
    if (modal.row) {
      await biz.put(`${ROOT}/${tab}/${modal.row.id}/${modal.kind}`, payload)
    } else {
      const required = FIELDS[modal.kind] ?? []
      if (required.some(([key]) => payload[key] === '' || payload[key] == null)) {
        toast.err('请完整填写必填字段'); return
      }
      if (['projects', 'environments', 'assessments'].includes(modal.kind) && !payload.plantId) {
        toast.err('请选择归属厂站'); return
      }
      for (const key of NUMBERS) {
        if (payload[key] != null) {
          if (String(payload[key]).trim() === '' || !Number.isFinite(Number(payload[key]))) {
            toast.err('数值字段必须填写有效数字'); return
          }
          payload[key] = Number(payload[key])
        }
      }
      for (const key of ['plantId', 'projectId', 'assessmentId', 'element']) {
        if (payload[key] != null) payload[key] = Number(payload[key])
      }
      payload.retest = payload.retest === 'true'
      payload.veto = payload.veto === 'true'
      if (modal.kind === 'assessments') {
        if (payload.scores.some(v => v === '' || Number(v) < 0 || Number(v) > 12.5 || !Number.isFinite(Number(v)))) {
          toast.err('请完整填写八个要素得分，每项0至12.5分'); return
        }
        payload.scoresJson = JSON.stringify(payload.scores.map(Number))
      }
      delete payload.scores
      await biz.post(ROOT + '/' + modal.kind, payload)
    }
    toast.ok('已保存，服务端门禁校验通过')
    setModal(null)
    setTick(v => v + 1)
  })
  const actions = (r, names) => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
    {names.map(n => <Btn sm key={n} onClick={() => open(n, r)}>{LABELS[n]}</Btn>)}
  </div>
  const cols = {
    projects: [field('name', '工程名称'), field('kind', '类型'), field('status', '状态'), field('approvalDoc', '审签文件'), field('limits', '位移/沉降/水位控制值', r => `${r.displacementLimit}毫米 / ${r.settlementLimit}毫米 / ${r.waterLimit}米`), field('op', '办理', r => actions(r, r.status === '待论证' ? ['approve'] : r.status === '已审签' ? ['start'] : r.status === '停工整改' ? ['rectify', 'resume'] : []))],
    readings: [field('projectId', '工程', r => projectName(r.projectId)), field('displacement', '位移（毫米）'), field('settlement', '沉降（毫米）'), field('water', '水位变化（米）'), field('exceeded', '监测结论', r => <Tag c={r.exceeded ? 'red' : 'green'}>{r.exceeded ? '超控制值，停工整改' : r.retest ? '整改复测合格' : '监测正常'}</Tag>), field('measuredAt', '监测时间', r => r.measuredAt ? new Date(r.measuredAt).toLocaleString('zh-CN') : '--')],
    environments: [field('location', '监测位置'), field('pm10', 'PM10'), field('noise', '噪声（分贝）'), field('status', '联动状态'), field('sprayOrder', '喷淋降尘指令')],
    assessments: [field('year', '年度'), field('evaluator', '自评人'), field('score', '扣分后总分'), field('status', '状态'), field('op', '办理', r => actions(r, r.status === '已申报' ? [] : ['submit']))],
    issues: [field('assessmentId', '自评编号'), field('element', '核心要素', r => elements.data?.list?.[r.element] ?? '--'), field('description', '扣分及否决依据'), field('deduction', '扣分'), field('veto', '否决项', r => <Tag c={r.veto ? 'red' : 'gray'}>{r.veto ? '一票否决' : '一般扣分'}</Tag>), field('owner', '责任人'), field('status', '闭环状态'), field('remedy', '整改证据'), field('verifier', '核验人'), field('op', '办理', r => actions(r, r.status === '已销号' ? [] : ['close']))],
    reviews: [field('year', '复评年度'), field('assessmentId', '自评编号'), field('score', '复评得分'), field('reviewer', '复评人'), field('conclusion', '复评结论'), field('status', '结果')],
  }
  const options = kind => {
    if (kind === 'kind') return ['深基坑', '高支模', '起重吊装'].map(v => ({ v, n: v }))
    if (kind === 'boolean') return [{ v: 'false', n: '否' }, { v: 'true', n: '是' }]
    if (kind === 'project') return rows('projects').map(p => ({ v: String(p.id), n: `${plantName(p.plantId)} · ${p.name}` }))
    if (kind === 'assessment') return rows('assessments').map(a => ({ v: String(a.id), n: assessmentName(a) }))
    return (elements.data?.list ?? []).map((v, i) => ({ v: String(i), n: v }))
  }
  return <div>
    <h2 className="biz-page-t">智慧工地与安全标准化持续达标</h2>
    <p className="biz-muted">未经专家论证通过禁开工 · 超控制值停工、整改复测合格方可复工 · 否决项未销号禁申报一级评审</p>
    <div className="biz-stats">
      <Stat k="危大工程" v={projects.data ? rows('projects').length : '--'} />
      <Stat k="停工整改" v={projects.data ? rows('projects').filter(p => p.status === '停工整改').length : '--'} />
      <Stat k="扬尘噪声联动" v={environments.data ? rows('environments').filter(p => p.status === '已联动').length : '--'} />
      <Stat k="未销号否决项" v={issues.data ? rows('issues').filter(p => p.veto && p.status !== '已销号').length : '--'} />
    </div>
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(v => v + 1)}>刷新</Btn></FilterBar>
    <Tabs value={tab} onChange={setTab} items={TYPES} />
    <Card title={TYPES.find(t => t.k === tab)?.n} ext={<Btn kind="pri" onClick={() => open()}>新增记录</Btn>}>
      {st.error && <div className="biz-alert" role="alert">{st.error}<Btn sm onClick={st.reload}>重试</Btn></div>}
      <Table loading={st.loading} rows={rows(tab)} columns={[field('plantId', '厂站', r => plantName(r.plantId)), ...cols[tab]]} empty="暂无记录，请选择厂站并新增" />
    </Card>
    {modal && <Modal title={LABELS[modal.kind] ?? '新增' + TYPES.find(t => t.k === modal.kind)?.n} onClose={() => !busy && setModal(null)} width={720} footer={<><Btn disabled={busy} onClick={() => setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交办理</Btn></>}>
      {!modal.row && ['projects', 'environments', 'assessments'].includes(modal.kind) && <Field label="归属厂站" req><PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} /></Field>}
      {(FIELDS[modal.kind] ?? []).map(([key, label, type]) => <Field key={key} label={label} req>
        {['kind', 'boolean', 'project', 'assessment', 'element'].includes(type)
          ? <Select all={false} value={form[key] ?? ''} options={[{ v: '', n: '请选择' }, ...options(type)]} onChange={v => setForm(f => ({ ...f, [key]: v }))} />
          : type === 'area' ? <Area value={form[key] ?? ''} onChange={v => setForm(f => ({ ...f, [key]: v }))} />
            : <Input type={type === 'number' ? 'number' : 'text'} step="any" value={form[key] ?? ''} onChange={v => setForm(f => ({ ...f, [key]: v }))} />}
      </Field>)}
      {modal.kind === 'assessments' && <><p>GB/T 33000 八大核心要素，每项满分12.5分，总分100分。</p>{elements.error && <div role="alert">{elements.error}</div>}{(elements.data?.list ?? []).map((label, i) => <Field key={label} label={label} req><Input type="number" min="0" max="12.5" step="0.1" value={form.scores[i]} onChange={v => setForm(f => ({ ...f, scores: f.scores.map((s, j) => j === i ? v : s) }))} /></Field>)}</>}
      {['start', 'resume', 'submit'].includes(modal.kind) && <p>确认办理「{LABELS[modal.kind]}」？服务端将核验专家审签、整改复测或扣分否决项状态。</p>}
    </Modal>}
  </div>
}
