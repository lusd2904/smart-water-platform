// T29-D1：调度规则版本维护。已保存版本当前只作业务配置台账，不接入调度计算。
import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, usePlants, Card, Tag, Btn, Loading, Table, Field,
  Input, Area, PlantSelect,
} from './kit'

const NUMBERS = [
  ['loadPct', '厂负荷越限线', '%'],
  ['loadLowPct', '负荷富余提示线', '%'],
  ['loadSparePct', '可承接分流上限', '%'],
  ['levelM', '前池关注液位', 'm'],
  ['levelAlertM', '前池预警液位', 'm'],
  ['storageAvailPct', '调蓄可用率阈值', '%'],
  ['rainMm', '调度雨量阈值', 'mm'],
  ['interceptN0', '截流倍数 n₀', '倍'],
  ['prelowerStorageM', '调蓄预降目标液位', 'm'],
  ['prelowerPumpM', '泵站预降目标液位', 'm'],
]
const GRADE_NUMBERS = [['rain1hMm', '1 小时雨强', 'mm'], ['pondingPoints', '积水点数', '处'], ['depthCm', '积水水深', 'cm']]
const STATUS = { draft: ['orange', '草稿'], active: ['green', '生效'], retired: ['gray', '停用'] }
const emptyValue = value => value == null ? '' : String(value)

function toForm(body = {}) {
  return {
    ...Object.fromEntries(NUMBERS.map(([key]) => [key, emptyValue(body[key]?.value)])),
    floodGrades: (body.floodGrades || []).map(grade => ({
      level: grade.level, name: grade.name || '', action: grade.action || '',
      ...Object.fromEntries(GRADE_NUMBERS.map(([key]) => [key, emptyValue(grade[key]?.value)])),
    })),
  }
}

function toPayload(form) {
  const value = raw => raw === '' ? null : Number(raw)
  return {
    ...Object.fromEntries(NUMBERS.map(([key]) => [key, value(form[key])])),
    floodGrades: form.floodGrades.map(grade => ({
      ...grade, ...Object.fromEntries(GRADE_NUMBERS.map(([key]) => [key, value(grade[key])])),
    })),
  }
}

function timestamp(value) {
  return value ? new Date(value).toLocaleString() : '—'
}

export default function DispatchRules() {
  const plants = usePlants()
  const { can } = useBiz()
  const [plantId, setPlantId] = useState('')
  const [remark, setRemark] = useState('')
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const selectedPlant = plantId || String(plants[0]?.id || '')
  const rules = useLoad(() => selectedPlant
    ? biz.get('/config/dispatch-rules', { plantId: selectedPlant })
    : Promise.resolve(null), [selectedPlant])
  const editable = can('config.dispatch.edit') || can('config.edit')
  const versions = rules.data?.versions || []
  const active = rules.data?.active
  const catalog = rules.data?.catalog

  useEffect(() => {
    if (!form && rules.data?.plantId === Number(selectedPlant) && catalog?.body) setForm(toForm(active?.body || catalog.body))
  }, [form, active, catalog, rules.data, selectedPlant])

  const updateNumber = (key, value) => setForm(current => ({ ...current, [key]: value }))
  const updateGrade = (index, patch) => setForm(current => ({
    ...current, floodGrades: current.floodGrades.map((grade, i) => i === index ? { ...grade, ...patch } : grade),
  }))
  const loadVersion = version => {
    setForm(toForm(version.body))
    setRemark(version.remark || '')
  }
  const save = publish => {
    if (!selectedPlant || !form) return
    run(() => biz.post('/config/dispatch-rules', {
      plantId: Number(selectedPlant), remark, publish, body: toPayload(form),
    }), publish ? '规则版本已保存并生效' : '规则草稿已保存').then(result => {
      if (result) rules.reload()
    })
  }
  const transition = (version, action, label) => run(
    () => biz.post('/config/dispatch-rules/' + version.id + '/' + action), label + '完成',
  ).then(result => result && rules.reload())

  const history = useMemo(() => versions.map(version => ({ ...version, _status: STATUS[version.status] || ['gray', version.status] })), [versions])

  if (selectedPlant && rules.data?.plantId !== Number(selectedPlant)) return <Loading st={rules} />
  if (!selectedPlant) return <div className="biz-alert biz-warn">当前账号没有可维护的厂站。</div>
  if (!rules.data) return null

  return <>
    <div className="biz-alert biz-warn">{rules.data.note} 目录值和人工维护值都是规则配置，不是测点实测；截流倍数没有代码常量，留空表示缺测。</div>
    <Card flush title="调度规则版本" sub="按厂站保存，可追溯草稿、生效和停用版本" ext={<>
      <PlantSelect all={false} value={selectedPlant} plants={plants} onChange={value => { setPlantId(value); setForm(null); setRemark('') }} />
      <Btn sm loading={rules.loading} disabled={busy} onClick={rules.reload}>刷新</Btn>
    </>}>
      {rules.error && <div className="biz-alert biz-err">读取失败：{rules.error}</div>}
      <div className="biz-stats" style={{ padding: '12px 16px 0' }}>
        <div><span className="biz-muted">计算读路径</span><div><Tag c="orange">仍使用代码常量</Tag></div></div>
        <div><span className="biz-muted">当前生效版本</span><div>{active ? 'v' + active.version : '暂无'}</div></div>
        <div><span className="biz-muted">目录来源</span><div><Tag c="gray">{catalog?.source || 'missing'}{catalog?.isDemo ? ' · 演示' : ''}</Tag></div></div>
      </div>
      {!form ? <Loading st={rules} /> : <>
        <div className="biz-grid2" style={{ padding: 16, alignItems: 'start' }}>
          <Card title="调度约束与预降目标" sub="空值按缺测保存；单位固定">
            <div className="biz-form biz-two">
              {NUMBERS.map(([key, label, unit]) => <Field key={key} label={label + '（' + unit + '）'} hint={key === 'interceptN0' ? '当前代码没有该常量，可按业务维护或留空' : undefined}>
                <Input type="number" step="any" value={form[key]} disabled={!editable || busy} onChange={value => updateNumber(key, value)} />
              </Field>)}
              <Field label="版本说明" full><Area value={remark} disabled={!editable || busy} onChange={setRemark} rows={2} maxLength={500} placeholder="记录本次规则调整原因" /></Field>
            </div>
          </Card>
          <Card title="防汛分级" sub="阈值与行动要求按版本保存">
            <Table rowKey="level" rows={form.floodGrades.map((grade, index) => ({ ...grade, _index: index }))} columns={[
              { k: 'level', t: '级别', w: 72, r: grade => 'ⅠⅡⅢⅣ'[grade.level - 1] + '级' },
              { k: 'rain1hMm', t: '雨强（mm）', r: grade => <Input type="number" step="any" value={grade.rain1hMm} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { rain1hMm: value })} /> },
              { k: 'pondingPoints', t: '积水点（处）', r: grade => <Input type="number" step="1" value={grade.pondingPoints} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { pondingPoints: value })} /> },
              { k: 'depthCm', t: '水深（cm）', r: grade => <Input type="number" step="any" value={grade.depthCm} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { depthCm: value })} /> },
              { k: 'name', t: '名称', r: grade => <Input value={grade.name} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { name: value })} /> },
              { k: 'action', t: '行动要求', r: grade => <Input value={grade.action} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { action: value })} /> },
            ]} />
          </Card>
        </div>
        <div style={{ display: 'flex', gap: 8, padding: '0 16px 16px', justifyContent: 'flex-end' }}>
          {!editable && <span className="biz-muted">当前账号只有查看权限。</span>}
          {editable && <>
            <Btn disabled={busy} onClick={() => setForm(toForm(active?.body || catalog?.body))}>重置为当前生效值</Btn>
            <Btn disabled={busy} onClick={() => save(false)}>保存草稿</Btn>
            <Btn kind="pri" disabled={busy} onClick={() => save(true)}>保存并生效</Btn>
          </>}
        </div>
      </>}
    </Card>
    <Card flush title="版本记录" sub="目录默认值标记为 seed；人工维护的规则不标记为测点实测">
      <Table rows={history} empty="该厂站还没有已保存的规则版本" columns={[
        { k: 'version', t: '版本', w: 75, r: version => 'v' + version.version },
        { k: '_status', t: '状态', w: 90, r: version => <Tag c={version._status[0]}>{version._status[1]}</Tag> },
        { k: 'source', t: '来源', w: 120, r: version => (version.source || 'missing') + (version.isDemo ? ' · 演示' : '') },
        { k: 'effectiveFrom', t: '生效时间', w: 170, r: version => timestamp(version.effectiveFrom) },
        { k: 'updater', t: '维护人', w: 120 },
        { k: 'remark', t: '说明', r: version => version.remark || '—' },
        { k: 'op', t: '操作', w: 240, r: version => <span style={{ display: 'flex', gap: 6 }} onClick={event => event.stopPropagation()}>
          <Btn sm onClick={() => loadVersion(version)}>载入编辑</Btn>
          {editable && version.status === 'draft' && <Btn sm kind="pri" disabled={busy} onClick={() => transition(version, 'publish', '规则发布')}>发布</Btn>}
          {editable && version.status !== 'retired' && <Btn sm kind="danger" disabled={busy} onClick={() => transition(version, 'retire', '规则停用')}>停用</Btn>}
        </span> },
      ]} />
    </Card>
  </>
}
