// T29-D1：调度规则版本维护。已保存版本当前只作业务配置台账，不接入调度计算。
import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, usePlants, Card, Tag, Btn, Loading, Table, Field,
  Input, Area, PlantSelect, Select, toast, today, fmtT,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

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
const NUMBER_META = Object.fromEntries(NUMBERS.map(([k, label, unit]) => [k, { label, unit }]))
const NUMBER_GROUPS = [
  {
    domain: 'load',
    title: '厂站负荷阈值',
    rule: '须满足：0 < 负荷富余提示线 < 可承接分流上限 < 厂负荷越限线 ≤ 100%',
    keys: ['loadLowPct', 'loadSparePct', 'loadPct'],
  },
  {
    domain: 'level',
    title: '前池液位与预降目标',
    rule: '须满足：泵站预降 < 前池关注液位 < 前池预警液位；调蓄预降 < 前池预警液位',
    keys: ['prelowerPumpM', 'levelM', 'prelowerStorageM', 'levelAlertM'],
  },
  {
    domain: 'storage_rain',
    title: '调蓄、雨量与截流',
    rule: '调蓄可用率 0–100%，雨量 0–500 mm；截流倍数 0–20 倍（留空表示缺测）',
    keys: ['storageAvailPct', 'rainMm', 'interceptN0'],
  },
]
const DOMAIN_FILTERS = [
  { v: '', n: '全部域' },
  { v: 'load', n: '厂站负荷阈值' },
  { v: 'level', n: '前池液位与预降' },
  { v: 'storage_rain', n: '调蓄、雨量与截流' },
  { v: 'flood', n: '防汛分级联动' },
]
const STATUS_FILTERS = [
  { v: '', n: '全部状态' },
  { v: 'active', n: '生效' },
  { v: 'draft', n: '草稿' },
  { v: 'retired', n: '停用' },
]
const csvVal = v => (v == null || v === '' ? '--' : v)
const csvTime = v => (v ? (fmtT(v, true) || '--') : '--')
const GRADE_NUMBERS = [['rain1hMm', '1 小时雨强', 'mm'], ['pondingPoints', '积水点数', '处'], ['depthCm', '积水水深', 'cm']]
const GRADE_BADGE = { 1: ['red', 'Ⅰ级 · 红色'], 2: ['orange', 'Ⅱ级 · 橙色'], 3: ['orange', 'Ⅲ级 · 黄色'], 4: ['blue', 'Ⅳ级 · 蓝色'] }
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

function formatWindow(version) {
  if (!version) return '—'
  if (version.status === 'draft') return '待发布生效'
  if (version.status === 'active') return `${timestamp(version.effectiveFrom)} 起持续生效`
  return `${timestamp(version.effectiveFrom)} 至 ${timestamp(version.effectiveTo)}`
}

function parseFinite(raw) {
  if (raw === '' || raw == null) return null
  const num = Number(raw)
  return Number.isFinite(num) ? num : NaN
}

function validateForm(form, remark) {
  const errors = []
  const fieldErrors = {}
  if (!form) return { errors, fieldErrors }
  const setErr = (key, msg) => {
    if (!fieldErrors[key]) fieldErrors[key] = msg
    if (!errors.includes(msg)) errors.push(msg)
  }
  const reqNum = (key, label, min, max, inclusiveMin = false) => {
    const val = parseFinite(form[key])
    if (val === null) { setErr(key, `${label}不能为空`); return null }
    if (Number.isNaN(val)) { setErr(key, `${label}须为有效数值`); return null }
    if ((inclusiveMin ? val < min : val <= min) || val > max) {
      setErr(key, `${label}须${inclusiveMin ? '在 ' + min : '大于 ' + min} 至 ${max} 之间`)
      return null
    }
    return val
  }

  const loadPct = reqNum('loadPct', '厂负荷越限线', 0, 100)
  const loadLowPct = reqNum('loadLowPct', '负荷富余提示线', 0, 100)
  const loadSparePct = reqNum('loadSparePct', '可承接分流上限', 0, 100)
  if (loadPct != null && loadLowPct != null && loadSparePct != null && !(loadLowPct < loadSparePct && loadSparePct < loadPct)) {
    const msg = '负荷富余线必须低于可承接分流上限，分流上限必须低于越限线'
    setErr('loadLowPct', msg); setErr('loadSparePct', msg); setErr('loadPct', msg)
  }

  const levelM = reqNum('levelM', '前池关注液位', 0, 20)
  const levelAlertM = reqNum('levelAlertM', '前池预警液位', 0, 30)
  if (levelM != null && levelAlertM != null && !(levelAlertM > levelM)) {
    const msg = '前池预警液位必须高于关注液位'
    setErr('levelM', msg); setErr('levelAlertM', msg)
  }

  reqNum('storageAvailPct', '调蓄可用率阈值', 0, 100, true)
  reqNum('rainMm', '调度雨量阈值', 0, 500, true)

  const n0Raw = form.interceptN0
  if (n0Raw !== '' && n0Raw != null) {
    const n0 = parseFinite(n0Raw)
    if (Number.isNaN(n0) || n0 <= 0 || n0 > 20) setErr('interceptN0', '截流倍数 n₀ 须大于 0 且不超过 20（留空表示缺测）')
  }

  const prelowerPumpM = reqNum('prelowerPumpM', '泵站预降目标液位', 0, 10)
  if (prelowerPumpM != null && levelM != null && !(prelowerPumpM < levelM)) {
    setErr('prelowerPumpM', '泵站预降目标必须低于前池关注液位')
  }
  const prelowerStorageM = reqNum('prelowerStorageM', '调蓄预降目标液位', 0, 10)
  if (prelowerStorageM != null && levelAlertM != null && !(prelowerStorageM < levelAlertM)) {
    setErr('prelowerStorageM', '调蓄预降目标必须低于前池预警液位')
  }

  const byLevel = {}
  for (const grade of form.floodGrades || []) {
    const lvName = 'ⅠⅡⅢⅣ'[grade.level - 1] + '级'
    const gKey = f => `grade:${grade.level}:${f}`
    const rain = parseFinite(grade.rain1hMm)
    const pts = parseFinite(grade.pondingPoints)
    const depth = parseFinite(grade.depthCm)
    if (rain === null || Number.isNaN(rain) || rain <= 0 || rain > 500) setErr(gKey('rain1hMm'), `${lvName}雨强须大于 0 且不超过 500 mm`)
    if (pts === null || Number.isNaN(pts) || !Number.isInteger(pts) || pts < 0 || pts > 10000) setErr(gKey('pondingPoints'), `${lvName}积水点数须为 0–10000 的整数`)
    if (depth === null || Number.isNaN(depth) || depth <= 0 || depth > 500) setErr(gKey('depthCm'), `${lvName}积水水深须大于 0 且不超过 500 cm`)
    if (!String(grade.name || '').trim()) setErr(gKey('name'), `${lvName}名称不能为空`)
    else if (String(grade.name).trim().length > 64) setErr(gKey('name'), `${lvName}名称不得超过 64 字`)
    if (!String(grade.action || '').trim()) setErr(gKey('action'), `${lvName}行动要求不能为空`)
    else if (String(grade.action).trim().length > 200) setErr(gKey('action'), `${lvName}行动要求不得超过 200 字`)
    byLevel[grade.level] = { rain, pts, depth }
  }
  const g4 = byLevel[4], g3 = byLevel[3], g2 = byLevel[2], g1 = byLevel[1]
  if (g4 && g3 && g2 && g1) {
    if ([g4.rain, g3.rain, g2.rain, g1.rain].every(v => v != null && !Number.isNaN(v)) && !(g4.rain < g3.rain && g3.rain < g2.rain && g2.rain < g1.rain)) {
      const msg = 'Ⅰ级雨强必须大于Ⅱ级，Ⅱ级大于Ⅲ级，Ⅲ级大于Ⅳ级'
      ;[1, 2, 3, 4].forEach(lv => setErr(`grade:${lv}:rain1hMm`, msg))
    }
    if ([g4.pts, g3.pts, g2.pts, g1.pts].every(v => v != null && !Number.isNaN(v)) && (g4.pts > g3.pts || g3.pts > g2.pts || g2.pts > g1.pts)) {
      const msg = '积水点数须随预警级别升高而不减少（Ⅳ级 ≤ Ⅲ级 ≤ Ⅱ级 ≤ Ⅰ级）'
      ;[1, 2, 3, 4].forEach(lv => setErr(`grade:${lv}:pondingPoints`, msg))
    }
    if ([g4.depth, g3.depth, g2.depth, g1.depth].every(v => v != null && !Number.isNaN(v)) && (g4.depth > g3.depth || g3.depth > g2.depth || g2.depth > g1.depth)) {
      const msg = '积水水深须随预警级别升高而不减少（Ⅳ级 ≤ Ⅲ级 ≤ Ⅱ级 ≤ Ⅰ级）'
      ;[1, 2, 3, 4].forEach(lv => setErr(`grade:${lv}:depthCm`, msg))
    }
  }
  if ((remark || '').trim().length > 500) setErr('remark', '版本说明请控制在 500 字以内')
  return { errors, fieldErrors }
}

export default function DispatchRules() {
  const plants = usePlants()
  const { can } = useBiz()
  const [plantId, setPlantId] = useState('')
  const [remark, setRemark] = useState('')
  const [form, setForm] = useState(null)
  const [loadedMeta, setLoadedMeta] = useState(null)
  const [domainFilter, setDomainFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [run, busy] = useAct()
  const selectedPlant = plantId || String(plants[0]?.id || '')
  const rules = useLoad(() => selectedPlant
    ? biz.get('/config/dispatch-rules', { plantId: selectedPlant })
    : Promise.resolve(null), [selectedPlant])
  const editable = can('config.dispatch.edit') || can('config.edit')
  const versions = rules.data?.versions || []
  const active = rules.data?.active
  const catalog = rules.data?.catalog
  const baselineBody = active?.body || catalog?.body

  useEffect(() => {
    if (!form && rules.data?.plantId === Number(selectedPlant) && catalog?.body) {
      setForm(toForm(active?.body || catalog.body))
      setLoadedMeta(active ? { version: active.version, status: active.status } : null)
    }
  }, [form, active, catalog, rules.data, selectedPlant])

  const updateNumber = (key, value) => setForm(current => ({ ...current, [key]: value }))
  const updateGrade = (index, patch) => setForm(current => ({
    ...current, floodGrades: current.floodGrades.map((grade, i) => i === index ? { ...grade, ...patch } : grade),
  }))
  const loadVersion = version => {
    setForm(toForm(version.body))
    setRemark(version.remark || '')
    setLoadedMeta({ version: version.version, status: version.status })
  }
  const resetToBaseline = () => {
    if (!baselineBody) return
    setForm(toForm(baselineBody))
    setRemark(active?.remark || '')
    setLoadedMeta(active ? { version: active.version, status: active.status } : null)
  }

  const validation = useMemo(() => validateForm(form, remark), [form, remark])
  const isDirty = useMemo(() => {
    if (!form || !baselineBody) return false
    return JSON.stringify(toForm(baselineBody)) !== JSON.stringify(form) || (active?.remark || '') !== remark
  }, [form, baselineBody, active?.remark, remark])

  const save = publish => {
    if (!selectedPlant || !form || validation.errors.length > 0) return
    run(() => biz.post('/config/dispatch-rules', {
      plantId: Number(selectedPlant), remark, publish, body: toPayload(form),
    }), publish ? '规则版本已保存并生效' : '规则草稿已保存').then(result => {
      if (result) {
        setForm(null)
        rules.reload()
      }
    })
  }
  const transition = (version, action, label) => run(
    () => biz.post('/config/dispatch-rules/' + version.id + '/' + action), label + '完成',
  ).then(result => {
    if (result) {
      setForm(null)
      rules.reload()
    }
  })

  const history = useMemo(() => versions.map(version => ({ ...version, _status: STATUS[version.status] || ['gray', version.status] })), [versions])
  const draftCount = useMemo(() => versions.filter(v => v.status === 'draft').length, [versions])
  const statusCounts = useMemo(() => {
    const counts = { all: history.length, active: 0, draft: 0, retired: 0 }
    for (const v of history) {
      if (counts[v.status] != null) counts[v.status] += 1
    }
    return counts
  }, [history])
  const filteredHistory = useMemo(() => (statusFilter ? history.filter(v => v.status === statusFilter) : history), [history, statusFilter])
  const visibleNumberGroups = useMemo(
    () => (!domainFilter ? NUMBER_GROUPS : domainFilter === 'flood' ? [] : NUMBER_GROUPS.filter(g => g.domain === domainFilter)),
    [domainFilter],
  )
  const showFloodCard = !domainFilter || domainFilter === 'flood'
  const currentPlantName = useMemo(() => {
    const found = plants.find(p => String(p.id) === String(selectedPlant))
    return found?.shortName || found?.name || (selectedPlant ? `厂站#${selectedPlant}` : '--')
  }, [plants, selectedPlant])

  const exportRulesCsv = () => {
    if (!form) return
    const verLabel = loadedMeta ? `v${loadedMeta.version}` : active ? `v${active.version}` : '目录种子'
    const stateLabel = loadedMeta ? (STATUS[loadedMeta.status]?.[1] || loadedMeta.status) : active ? '生效' : '种子'
    const srcLabel = active ? (active.source || '--') : (catalog?.source || '--')
    const csvRows = []
    for (const group of visibleNumberGroups) {
      for (const key of group.keys) {
        const meta = NUMBER_META[key]
        const baseRaw = baselineBody?.[key]?.value
        csvRows.push([
          currentPlantName,
          verLabel,
          stateLabel,
          group.title,
          meta.label,
          csvVal(form[key]),
          baseRaw == null ? '--' : baseRaw,
          meta.unit,
          baselineBody?.[key]?.source || srcLabel,
          group.rule,
        ])
      }
    }
    if (showFloodCard) {
      for (const grade of form.floodGrades || []) {
        const baseGrade = (baselineBody?.floodGrades || []).find(g => g.level === grade.level)
        const lvLabel = GRADE_BADGE[grade.level]?.[1] || 'ⅠⅡⅢⅣ'[grade.level - 1] + '级'
        const actionDesc = `[${csvVal(grade.name)}] ${csvVal(grade.action)}`
        for (const [gKey, gLabel, gUnit] of GRADE_NUMBERS) {
          const baseVal = baseGrade?.[gKey]?.value
          csvRows.push([
            currentPlantName,
            verLabel,
            stateLabel,
            '防汛分级联动',
            `${lvLabel} · ${gLabel}`,
            csvVal(grade[gKey]),
            baseVal == null ? '--' : baseVal,
            gUnit,
            baseGrade?.[gKey]?.source || srcLabel,
            actionDesc,
          ])
        }
      }
    }
    const domainName = DOMAIN_FILTERS.find(d => d.v === domainFilter)?.n || '全部域'
    exportCsv(
      `自动化联调触发规则清单_${currentPlantName}_${domainName}_${today()}.csv`,
      ['厂站', '规则版本基准', '启用状态', '规则域', '规则项/预警级别', '当前设定值', '基准参考值', '单位', '数据源', '约束/联动行动说明'],
      csvRows,
    )
    toast.ok(`已导出 ${csvRows.length} 条调度触发规则`)
  }

  const exportVersionsCsv = () => {
    if (!filteredHistory.length) return
    const stName = STATUS_FILTERS.find(s => s.v === statusFilter)?.n || '全部状态'
    exportCsv(
      `调度规则版本台账_${currentPlantName}_${stName}_${today()}.csv`,
      ['厂站', '版本号', '启用状态', '来源', '生效窗口', '生效时间', '停用/结束时间', '维护人', '厂负荷越限(%)', '前池预警液位(m)', '调度雨量阈值(mm)', '截流倍数n0', '版本说明'],
      filteredHistory.map(v => [
        currentPlantName,
        v.version == null ? '--' : `v${v.version}`,
        v._status?.[1] || csvVal(v.status),
        (v.source || '--') + (v.isDemo ? ' · 演示' : ''),
        formatWindow(v),
        csvTime(v.effectiveFrom),
        csvTime(v.effectiveTo),
        csvVal(v.updater),
        v.body?.loadPct?.value ?? '--',
        v.body?.levelAlertM?.value ?? '--',
        v.body?.rainMm?.value ?? '--',
        v.body?.interceptN0?.value ?? '--',
        csvVal(v.remark),
      ]),
    )
    toast.ok(`已导出 ${filteredHistory.length} 条规则版本记录`)
  }

  if (selectedPlant && rules.data?.plantId !== Number(selectedPlant)) return <Loading st={rules} />
  if (!selectedPlant) return <div className="biz-alert biz-warn">当前账号没有可维护的厂站。</div>
  if (!rules.data) return null

  return <>
    <div className="biz-alert biz-warn">{rules.data.note} 目录值和人工维护值都是规则配置，不是测点实测；截流倍数没有代码常量，留空表示缺测。</div>
    <Card flush title="调度规则版本" sub="按厂站保存，可追溯草稿、生效和停用版本" ext={<>
      <PlantSelect all={false} value={selectedPlant} plants={plants} onChange={value => { setPlantId(value); setForm(null); setRemark(''); setLoadedMeta(null) }} />
      <Btn sm icon="file" disabled={!form} onClick={exportRulesCsv}>导出规则 CSV</Btn>
      <Btn sm loading={rules.loading} disabled={busy} onClick={rules.reload}>刷新</Btn>
    </>}>
      {rules.error && <div className="biz-alert biz-err">读取失败：{rules.error}</div>}
      <div className="biz-stats" style={{ padding: '12px 16px 0' }}>
        <div><span className="biz-muted">计算读路径</span><div><Tag c="orange" dot>仍使用代码常量</Tag></div></div>
        <div>
          <span className="biz-muted">当前生效版本</span>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2 }}>
            {active ? <><Tag c="green" dot><span style={NUM_STYLE}>v{active.version}</span> 生效中</Tag></> : <Tag c="gray">暂无生效版本</Tag>}
          </div>
        </div>
        <div>
          <span className="biz-muted">版本生效窗口</span>
          <div style={{ fontSize: 13, fontWeight: 600, marginTop: 2, ...NUM_STYLE }}>{active ? formatWindow(active) : '尚未发布规则版本'}</div>
        </div>
        <div>
          <span className="biz-muted">版本台账与目录来源</span>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2, flexWrap: 'wrap' }}>
            <Tag c="blue"><span style={NUM_STYLE}>共 {versions.length} 版 · 草稿 {draftCount}</span></Tag>
            <Tag c="gray">{catalog?.source || 'missing'}{catalog?.isDemo ? ' · 演示' : ''}</Tag>
          </div>
        </div>
      </div>

      <div style={{ margin: '12px 16px 0', padding: '10px 14px', borderRadius: 10, border: '1px solid #dbeafe', background: '#f8fbff', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap', fontSize: 12.5 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <b>生效窗口与编辑基准：</b>
          {active ? <>
            <span style={NUM_STYLE}>现行版本 <b>v{active.version}</b>（生效自 {timestamp(active.effectiveFrom)}，{active.effectiveTo ? '至 ' + timestamp(active.effectiveTo) : '长期有效直至新版本发布或停用'}，维护人 {active.updater || '—'}）</span>
          </> : <span>当前厂站暂无已发布生效版本，编辑基准取自目录常量种子。</span>}
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          {loadedMeta && <Tag c={STATUS[loadedMeta.status]?.[0] || 'gray'}><span style={NUM_STYLE}>正在基于 v{loadedMeta.version}（{STATUS[loadedMeta.status]?.[1] || loadedMeta.status}）编辑</span></Tag>}
          {isDirty ? <Tag c="orange" dot>有未保存修改</Tag> : <Tag c="green">与当前基准一致</Tag>}
        </div>
      </div>

      <div style={{ margin: '10px 16px 0', display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <span className="biz-muted" style={{ fontSize: 12.5 }}>规则域快筛：</span>
        {DOMAIN_FILTERS.map(item => (
          <button key={item.v || 'all'} type="button" className={'biz-chip-f' + (domainFilter === item.v ? ' biz-on' : '')}
            onClick={() => setDomainFilter(cur => (cur === item.v && item.v !== '' ? '' : item.v))}>
            {item.n}
          </button>
        ))}
      </div>

      {!form ? <Loading st={rules} /> : <>
        <div className="biz-grid2" style={{ padding: 16, alignItems: 'start', gridTemplateColumns: visibleNumberGroups.length && showFloodCard ? undefined : 'minmax(0, 1fr)' }}>
          {visibleNumberGroups.length > 0 && <Card title="调度约束与预降目标" sub="分组对照当前基准值；空值按缺测保存">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
              {visibleNumberGroups.map(group => (
                <div key={group.title} style={{ border: '1px solid #e6ecf5', borderRadius: 10, padding: '10px 12px', background: '#fbfdff' }}>
                  <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                    <b style={{ fontSize: 13, color: '#0f172a' }}>{group.title}</b>
                    <span className="biz-muted" style={{ fontSize: 11.5, ...NUM_STYLE }}>{group.rule}</span>
                  </div>
                  <div className="biz-form biz-two">
                    {group.keys.map(key => {
                      const meta = NUMBER_META[key]
                      const baseRaw = baselineBody?.[key]?.value
                      const baseLabel = baseRaw == null ? '缺测' : `${baseRaw} ${meta.unit}`
                      const changed = emptyValue(baseRaw) !== String(form[key] ?? '')
                      const err = validation.fieldErrors[key]
                      return (
                        <Field key={key} label={<span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                          <span>{meta.label}（{meta.unit}）</span>
                          {changed && <Tag c="blue">已改</Tag>}
                        </span>} hint={err
                          ? <span style={{ color: '#dc2626', fontWeight: 500 }}>{err}</span>
                          : <span style={NUM_STYLE}>{`${active ? '生效基准' : '目录种子'}：${baseLabel}${key === 'interceptN0' ? ' · 留空表示缺测' : ''}`}</span>}>
                          <Input type="number" step="any" style={NUM_STYLE} bad={!!err} value={form[key]} disabled={!editable || busy} onChange={value => updateNumber(key, value)} />
                        </Field>
                      )
                    })}
                  </div>
                </div>
              ))}
              <Field label="版本说明" hint={validation.fieldErrors.remark ? <span style={{ color: '#dc2626' }}>{validation.fieldErrors.remark}</span> : <span style={NUM_STYLE}>{remark.length}/500 字</span>}>
                <Area value={remark} disabled={!editable || busy} onChange={setRemark} rows={2} maxLength={500} placeholder="记录本次规则调整原因、适用季节或变更摘要" />
              </Field>
            </div>
          </Card>}
          {showFloodCard && <Card title="防汛分级阈值与行动矩阵" sub="Ⅳ → Ⅰ级雨强须严格递增，积水点与水深须不减少">
            <Table rowKey="level" rows={form.floodGrades.map((grade, index) => ({ ...grade, _index: index }))} columns={[
              { k: 'level', t: '级别', w: 96, r: grade => <Tag c={GRADE_BADGE[grade.level]?.[0] || 'gray'} dot>{GRADE_BADGE[grade.level]?.[1] || 'ⅠⅡⅢⅣ'[grade.level - 1] + '级'}</Tag> },
              { k: 'rain1hMm', t: '1h 雨强（mm）', w: 112, num: true, r: grade => <Input type="number" step="any" style={NUM_STYLE} bad={!!validation.fieldErrors[`grade:${grade.level}:rain1hMm`]} value={grade.rain1hMm} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { rain1hMm: value })} /> },
              { k: 'pondingPoints', t: '积水点（处）', w: 108, num: true, r: grade => <Input type="number" step="1" style={NUM_STYLE} bad={!!validation.fieldErrors[`grade:${grade.level}:pondingPoints`]} value={grade.pondingPoints} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { pondingPoints: value })} /> },
              { k: 'depthCm', t: '水深（cm）', w: 102, num: true, r: grade => <Input type="number" step="any" style={NUM_STYLE} bad={!!validation.fieldErrors[`grade:${grade.level}:depthCm`]} value={grade.depthCm} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { depthCm: value })} /> },
              { k: 'name', t: '名称', w: 118, r: grade => <Input bad={!!validation.fieldErrors[`grade:${grade.level}:name`]} value={grade.name} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { name: value })} /> },
              { k: 'action', t: '行动要求', r: grade => <Input bad={!!validation.fieldErrors[`grade:${grade.level}:action`]} value={grade.action} disabled={!editable || busy} onChange={value => updateGrade(grade._index, { action: value })} /> },
            ]} />
            <div style={{ marginTop: 10, fontSize: 12 }} className="biz-muted">
              当前规则校验：Ⅳ级 → Ⅰ级须随级别升高逐级加严（雨强严格递增，积水点数与水深不减少）。
            </div>
          </Card>}
        </div>

        <div style={{ padding: '0 16px 12px' }}>
          {validation.errors.length > 0 ? (
            <div role="alert" className="biz-alert biz-err" style={{ marginBottom: 10 }}>
              <b>编辑校验未通过（请修正以下 {validation.errors.length} 项后再保存）：</b>
              <ul style={{ margin: '4px 0 0', paddingLeft: 18 }}>
                {validation.errors.map((msg, idx) => <li key={idx}>{msg}</li>)}
              </ul>
            </div>
          ) : (
            <div className="biz-alert" style={{ marginBottom: 10, borderColor: '#bbf7d0', background: '#f0fdf4', color: '#166534' }}>
              <b>校验通过：</b>全部阈值区间、大小约束关系及防汛分级单调性检查合法，可保存草稿或直接发布生效。
            </div>
          )}
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', alignItems: 'center', flexWrap: 'wrap' }}>
            {!editable && <span className="biz-muted">当前账号只有查看权限。</span>}
            {editable && <>
              <Btn disabled={busy} onClick={resetToBaseline}>重置为当前生效值</Btn>
              <Btn disabled={busy || validation.errors.length > 0} onClick={() => save(false)}>保存草稿</Btn>
              <Btn kind="pri" disabled={busy || validation.errors.length > 0} onClick={() => save(true)}>保存并生效</Btn>
            </>}
          </div>
        </div>
      </>}
    </Card>
    <Card flush title="版本记录" sub="目录默认值标记为 seed；人工维护的规则不标记为测点实测" ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
      {STATUS_FILTERS.map(s => {
        const cnt = s.v === '' ? statusCounts.all : (statusCounts[s.v] ?? 0)
        return (
          <button key={s.v || 'all'} type="button" className={'biz-chip-f' + (statusFilter === s.v ? ' biz-on' : '')}
            onClick={() => setStatusFilter(cur => (cur === s.v && s.v !== '' ? '' : s.v))}>
            {s.n} <b style={NUM_STYLE}>{cnt}</b>
          </button>
        )
      })}
      <Select value={statusFilter} onChange={setStatusFilter} options={STATUS_FILTERS.filter(s => s.v !== '')} all="全部状态" aria-label="按启用状态筛选" />
      <Btn sm icon="file" disabled={!filteredHistory.length} onClick={exportVersionsCsv}>导出版本 CSV</Btn>
    </div>}>
      <Table rows={filteredHistory} empty={statusFilter ? '当前启用状态下暂无规则版本' : '该厂站还没有已保存的规则版本'} columns={[
        { k: 'version', t: '版本', w: 78, r: version => <b style={NUM_STYLE}>v{version.version}</b> },
        { k: '_status', t: '状态', w: 92, r: version => <Tag c={version._status[0]} dot>{version._status[1]}</Tag> },
        { k: 'source', t: '来源', w: 120, r: version => (version.source || 'missing') + (version.isDemo ? ' · 演示' : '') },
        { k: 'window', t: '生效窗口', w: 220, r: version => <span style={NUM_STYLE}>{formatWindow(version)}</span> },
        { k: 'effectiveFrom', t: '生效时间', w: 160, r: version => <span style={NUM_STYLE}>{timestamp(version.effectiveFrom)}</span> },
        { k: 'effectiveTo', t: '停用/结束时间', w: 160, r: version => <span style={NUM_STYLE}>{timestamp(version.effectiveTo)}</span> },
        { k: 'updater', t: '维护人', w: 110 },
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
