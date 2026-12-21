import React, { useState } from 'react'
import { biz, useLoad, usePlants, PlantSelect, FilterBar, Table, Btn, Modal, Field, Input, Area, Select, Empty, toast } from './kit'

const root = '/t70-env-drill'
const names = { plans: '预案备案', drills: '演练评估', defects: '隐患销号', revisions: '预案修订' }
const blank = p => ({
  plantId: p || '',
  planId: '',
  drillId: '',
  planCode: '',
  planName: '',
  scenarioType: '原水污染',
  filingNo: '',
  reviewDueAt: '',
  drillNo: '',
  topic: '',
  participants: '',
  commander: '',
  organizer: '',
  defectDesc: '',
  severity: '一般',
  ownerName: '',
  versionNo: '',
  summary: '',
})
const val = x => (x == null || x === '' ? '—' : String(x))

export default function EnvEmergencyDrillOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('plans')
  const [plantId, setPlantId] = useState('')
  const [form, setForm] = useState(null)
  const [active, setActive] = useState(null)
  const [score, setScore] = useState('')
  const [action, setAction] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useLoad(() => biz.get(root + '/' + tab, { plantId }), [tab, plantId])
  const plansLoad = useLoad(() => biz.get(root + '/plans', { plantId }), [plantId])
  const drillsLoad = useLoad(() => biz.get(root + '/drills', { plantId }), [plantId])
  const rows = load.data?.list || []
  const planRows = plansLoad.data?.list || []
  const drillRows = drillsLoad.data?.list || []

  const reloadAll = () => {
    load.reload()
    plansLoad.reload()
    drillsLoad.reload()
  }

  const cols = {
    plans: [
      { k: 'planCode', t: '预案编号' },
      { k: 'planName', t: '预案名称' },
      { k: 'scenarioType', t: '场景类型' },
      { k: 'filingNo', t: '备案编号' },
      { k: 'reviewDueAt', t: '复审期限', r: x => val(x.reviewDueAt?.slice?.(0, 10)) },
      { k: 'status', t: '状态' },
    ],
    drills: [
      { k: 'drillNo', t: '演练编号' },
      { k: 'topic', t: '主题' },
      { k: 'participants', t: '参加人员' },
      { k: 'organizer', t: '组织人' },
      { k: 'score', t: '评分' },
      { k: 'status', t: '状态' },
      {
        k: 'op',
        t: '操作',
        r: x => (x.status === '已归档' ? '—' : <Btn kind="pri" sm onClick={() => { setActive(x); setScore('') }}>评估归档</Btn>),
      },
    ],
    defects: [
      { k: 'defectDesc', t: '隐患描述' },
      { k: 'severity', t: '等级' },
      { k: 'ownerName', t: '责任人' },
      { k: 'rectifyAction', t: '整改措施', r: x => val(x.rectifyAction) },
      { k: 'status', t: '状态' },
      {
        k: 'op',
        t: '操作',
        r: x => (x.status === '已销号' ? '—' : <Btn kind="pri" sm onClick={() => { setActive(x); setAction('') }}>核验销号</Btn>),
      },
    ],
    revisions: [
      { k: 'versionNo', t: '版本' },
      { k: 'summary', t: '修订摘要' },
      { k: 'drafter', t: '起草人' },
      { k: 'status', t: '状态' },
      {
        k: 'op',
        t: '操作',
        r: x => (x.status !== '待审批' ? '—' : <Btn kind="pri" sm onClick={() => setActive(x)}>批准生效</Btn>),
      },
    ],
  }

  const openCreate = () => {
    const pid = plantId || String(plants[0]?.id || '')
    const firstPlan = planRows.find(p => String(p.plantId) === String(pid))
    const firstDrill = drillRows.find(d => String(d.plantId) === String(pid) && d.status !== '已归档')
    setForm({
      ...blank(pid),
      planId: firstPlan ? String(firstPlan.id) : '',
      drillId: firstDrill ? String(firstDrill.id) : '',
    })
  }

  const submit = async () => {
    if (form === null) return
    setBusy(true)
    try {
      const v = {
        ...form,
        plantId: Number(form.plantId),
        planId: Number(form.planId || 0),
        drillId: Number(form.drillId || 0),
        reviewDueAt: form.reviewDueAt
          ? String(form.reviewDueAt).length === 10
            ? form.reviewDueAt + 'T00:00:00Z'
            : form.reviewDueAt
          : null,
      }
      await biz.post(root + '/' + tab, v)
      toast.ok('保存成功')
      setForm(null)
      reloadAll()
    } catch (e) {
      toast.err(e.message || '保存失败')
    } finally {
      setBusy(false)
    }
  }

  const run = async () => {
    if (!active) return
    setBusy(true)
    try {
      if (tab === 'drills') await biz.put(root + '/drills/' + active.id + '/archive', { score: Number(score) })
      if (tab === 'defects') await biz.put(root + '/defects/' + active.id + '/close', { rectifyAction: action })
      if (tab === 'revisions') await biz.put(root + '/revisions/' + active.id + '/approve', {})
      toast.ok('操作成功')
      setActive(null)
      reloadAll()
    } catch (e) {
      toast.err(e.message || '操作失败')
    } finally {
      setBusy(false)
    }
  }

  const planOpts = planRows
    .filter(p => String(p.plantId) === String(form?.plantId || ''))
    .map(p => ({ v: String(p.id), n: `${p.planCode || '—'} · ${p.planName || '—'}（${p.status || '—'}）` }))
  const drillOpts = drillRows
    .filter(d => String(d.plantId) === String(form?.plantId || '') && d.status !== '已归档')
    .map(d => ({ v: String(d.id), n: `${d.drillNo || '—'} · ${d.topic || '—'}` }))

  const textInput = (label, key, type = 'text') => (
    <Field label={label}>
      <Input type={type} value={form?.[key] || ''} onChange={v => setForm(f => (f ? { ...f, [key]: v } : f))} />
    </Field>
  )

  return (
    <div className="biz-page">
      <div className="biz-page-hd"><h2>突发水环境预案备案与演练评估归档</h2></div>
      <div className="biz-tabs">
        {Object.entries(names).map(([k, n]) => (
          <button type="button" key={k} className={'biz-tab' + (tab === k ? ' biz-on' : '')} onClick={() => { setTab(k); setActive(null) }}>
            {n}
          </button>
        ))}
      </div>
      <FilterBar right={<><Btn onClick={reloadAll}>刷新</Btn><Btn kind="pri" onClick={openCreate}>+ 新建</Btn></>}>
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
      </FilterBar>
      {load.error && <div className="biz-alert biz-err">加载失败：{load.error}</div>}
      <Table columns={cols[tab]} rows={rows} loading={load.loading} empty={<Empty text="暂无记录" />} />
      {form !== null && (
        <Modal
          title={'新增' + names[tab]}
          onClose={() => setForm(null)}
          footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}
        >
          <Field label="厂站" req>
            <PlantSelect
              all={false}
              value={form.plantId || String(plants[0]?.id || '')}
              onChange={v => setForm(f => (f ? { ...f, plantId: v, planId: '', drillId: '' } : f))}
              plants={plants}
            />
          </Field>
          {tab === 'plans' && (
            <>
              {textInput('预案编号', 'planCode')}
              {textInput('预案名称', 'planName')}
              {textInput('备案编号', 'filingNo')}
              {textInput('复审期限', 'reviewDueAt', 'date')}
              <Field label="场景类型">
                <Select value={form.scenarioType} onChange={v => setForm(f => (f ? { ...f, scenarioType: v } : f))} options={['原水污染', '危化品泄漏', '尾水超标', '汛期溢流']} />
              </Field>
            </>
          )}
          {tab === 'drills' && (
            <>
              <Field label="关联预案" req>
                <Select value={form.planId} onChange={v => setForm(f => (f ? { ...f, planId: v } : f))} all="请选择预案" options={planOpts} />
              </Field>
              {textInput('演练编号', 'drillNo')}
              {textInput('演练主题', 'topic')}
              {textInput('参加人员', 'participants')}
              {textInput('指挥人', 'commander')}
              {textInput('组织人', 'organizer')}
            </>
          )}
          {tab === 'defects' && (
            <>
              <Field label="关联演练" req>
                <Select value={form.drillId} onChange={v => setForm(f => (f ? { ...f, drillId: v } : f))} all="请选择未归档演练" options={drillOpts} />
              </Field>
              {textInput('隐患描述', 'defectDesc')}
              {textInput('责任人', 'ownerName')}
            </>
          )}
          {tab === 'revisions' && (
            <>
              <Field label="关联预案" req>
                <Select value={form.planId} onChange={v => setForm(f => (f ? { ...f, planId: v } : f))} all="请选择预案" options={planOpts} />
              </Field>
              {textInput('版本号', 'versionNo')}
              {textInput('修订摘要', 'summary')}
            </>
          )}
        </Modal>
      )}
      {active && (
        <Modal
          title={tab === 'drills' ? '演练评估归档' : tab === 'defects' ? '隐患核验销号' : '批准预案修订'}
          onClose={() => setActive(null)}
          footer={<><Btn onClick={() => setActive(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={run}>确认</Btn></>}
        >
          {tab === 'drills' && <Field label="评分" req><Input type="number" min="0" max="100" value={score} onChange={setScore} /></Field>}
          {tab === 'defects' && <Field label="整改措施" req><Area value={action} onChange={setAction} rows={3} /></Field>}
          {tab === 'revisions' && <p>确认批准修订：{val(active.versionNo)}？</p>}
        </Modal>
      )}
    </div>
  )
}
