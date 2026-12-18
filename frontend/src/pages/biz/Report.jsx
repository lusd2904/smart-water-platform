// 运行填报：化验录入（超限预警）、运行日报（填报/提交/审核）、巡检记录（登记、异常转工单）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import { api } from '../../api'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, askText, fmtN, fmtT, today, light,
} from './kit'
import { Rural, Fault, ConsumptionBar, QualityLinks } from './ReportRural' // T22-3
import { standardFor, exceeds, limitText, finiteValue, INDUSTRY_AVG, consumptionWarning } from './ReportStdRule'
import ReportMonthly from './ReportMonthly'
import { exportCsv, ReportPrintStyle, NUM_STYLE } from './ReportMonthly'
import MaintPlanPanel from './MaintPlanPanel'

export default function Report({ sub }) {
  if (sub === 'daily') return <Daily />
  if (sub === 'monthly') return <ReportMonthly />
  if (sub === 'inspect') return <Inspect />
  if (sub === 'maint') return <MaintPlanPanel />
  if (sub === 'rural') return <Rural /> // T22-3
  if (sub === 'fault') return <Fault /> // T22-3
  return <Lab />
}

// 厂站 + 日期 工具条（写入 URL：?plantId=&day=）
function usePlantDay(plants) {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId') || (plants[0] ? String(plants[0].id) : '')
  const day = qs('day') || today()
  return [plantId, day, setQs]
}
function PlantDayBar({ plants, plantId, day, setQs, children }) {
  return <div className="biz-bar">
    <PlantSelect plants={plants} all={false} value={plantId} onChange={v => setQs({ plantId: v })} />
    <Input type="date" value={day} max={today()} onChange={v => setQs({ day: v })} />
    <Btn sm onClick={() => { const d = new Date(day); d.setDate(d.getDate() - 1); setQs({ day: d.toISOString().slice(0, 10) }) }}>前一天</Btn>
    <Btn sm disabled={day >= today()} onClick={() => { const d = new Date(day); d.setDate(d.getDate() + 1); setQs({ day: d.toISOString().slice(0, 10) }) }}>后一天</Btn>
    <div className="biz-sp" />{children}
  </div>
}

// ---------------------------------------------------------------- 化验录入
function Lab() {
  const plants = usePlants()
  const [plantId, day, setQs] = usePlantDay(plants)
  const { can } = useBiz()
  const [vals, setVals] = useState({})
  const [standard, setStandard] = useState('suzhou')
  const sector = standard === 'supply' ? 'supply' : 'wwtp'
  const st = useLoad(() => plantId ? biz.get('/report/ops/lab', { plantId, day, sector, standard }) : Promise.resolve(null), [plantId, day, sector, standard])
  const [run, busy] = useAct()
  const d = String(st.data?.plantId) === String(plantId) && st.data?.day === day && st.data?.sector === sector ? st.data : null
  useEffect(() => {
    const v = {}; (d?.items || []).forEach(i => { v[i.code] = i.value == null ? '' : String(i.value) }); setVals(v)
  }, [d])
  const editable = can('report.lab.edit')
  const rule = i => {
    const r = standardFor(i, standard)
    if (r) return r
    if (i.min != null || i.hasMax) return { min: i.min ?? undefined, max: i.hasMax ? i.limit : undefined, label: i.rule || '行业标准' }
    return null
  }
  const isOver = i => exceeds(vals[i.code], rule(i))
  const online = useLoad(async () => {
    const codes = (d?.items || []).map(i => i.code)
    if (!plantId || !codes.length) return null
    const results = await Promise.all(Array.from({ length: Math.ceil(codes.length / 6) }, (_, n) => api.metricQuery({
      metrics: codes.slice(n * 6, n * 6 + 6), plantIds: [Number(plantId)], agg: 'avg', groupBy: 'none',
      timeRange: { start: `${day}T00:00:00+08:00`, end: `${day}T23:59:59+08:00` },
    })))
    return { plantId, day, values: Object.assign({}, ...results.map(x => x.rows?.[0] || {})) }
  }, [plantId, day, d])
  const onlineValues = !online.loading && !online.error && online.data?.plantId === plantId && online.data?.day === day ? online.data.values : {}
  const deviation = i => {
    const lab = finiteValue(vals[i.code]), avg = finiteValue(onlineValues[i.code])
    if (lab == null || avg == null) return null
    const delta = Math.abs(lab - avg), ratio = avg > 0 ? delta / avg : lab === 0 ? 0 : null
    return { avg, ratio, warn: avg === 0 ? lab > 0 : ratio > 0.2 }
  }
  const overN = (d?.items || []).filter(isOver).length
  const checkedN = (d?.items || []).filter(i => finiteValue(vals[i.code]) != null && rule(i)).length
  const passRate = checkedN > 0 ? Number(((checkedN - overN) * 100 / checkedN).toFixed(1)) : null
  const deviationN = (d?.items || []).filter(i => deviation(i)?.warn).length
  const plantName = plants.find(p => String(p.id) === String(plantId))?.name || ''
  const exportLab = () => {
    if (!d?.items?.length) return
    exportCsv(
      `化验报表_${plantName || plantId}_${day}.csv`,
      ['厂站', '日期', '项目', '单位', '适用限值', '检测值', '判定', '在线日均', '偏差(%)'],
      d.items.map(i => {
        const v = deviation(i)
        const stTxt = finiteValue(vals[i.code]) == null ? '未填/无效' : !rule(i) ? '仅记录' : isOver(i) ? '超限' : '达标'
        return [plantName, day, i.name, i.unit, limitText(rule(i)), vals[i.code] ?? '', stTxt, v ? fmtN(v.avg, 3) : '', v?.ratio != null ? (v.ratio * 100).toFixed(1) : '']
      })
    )
  }
  const save = () => {
    const values = {}
    for (const i of d.items) {
      const s = (vals[i.code] ?? '').trim()
      if (s === '') { values[i.code] = null; continue }
      const x = Number(s)
      if (!Number.isFinite(x) || x < 0) return alertBad(i.name)
      values[i.code] = x
    }
    run(() => biz.put('/report/ops/lab', { plantId: Number(plantId), day, sector, standard, values })).then(r => {
      if (!r) return
      st.reload()
      ;(r.over && (Array.isArray(r.over) ? r.over.length : r.over)) ? alertOver(r.over) : null
    })
  }
  const chart = useMemo(() => {
    if (!d?.history?.length) return null
    const codes = (d.items || []).filter(i => i.hasMax || i.limit > 0).slice(0, 5)
    return light({
      animation: false,
      legend: { data: codes.map(c => c.name), top: 0, right: 10, textStyle: { color: '#4b5b70' } },
      xAxis: { type: 'category', data: d.history.map(h => h.day.slice(5)) }, yAxis: { type: 'value', name: sector === 'supply' ? '检测值' : 'mg/L' },
      series: codes.map(c => ({ name: c.name, type: 'line', smooth: true, connectNulls: true, data: d.history.map(h => h.values?.[c.code] ?? null) })),
    })
  }, [d, sector])
  if (!plants.length) return <div className="biz-alert biz-warn">当前组织下没有可填报的厂站，请在顶栏切换到具体厂站或其上级组织。</div>
  return <>
    <ReportPrintStyle />
    <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>水质化验检测报表（{plantName || '--'} · {day}）</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>执行标准：{standard === 'supply' ? '供水 GB 5749-2022' : standard === 'gb' ? '污水 GB 18918 一级A' : '污水 苏州特别排放限值'} · 录入人：{d?.operator || '--'}</div>
    </div>
    <PlantDayBar plants={plants} plantId={plantId} day={day} setQs={setQs}>
      <QualityLinks plantId={plantId} day={day} supply={standard === 'supply'} />
      {d && <><Btn sm icon="file" onClick={exportLab}>导出 CSV</Btn><Btn sm onClick={() => window.print()}>打印报表</Btn></>}
      {editable && <Btn kind="pri" disabled={busy || !d} onClick={save}>保存化验数据</Btn>}
    </PlantDayBar>
    {!d ? <Loading st={st} /> : <>
      <div className="biz-stats">
        <Stat k="化验项目" v={d.items?.length} unit="项" icon="flask" tone="blue" />
        <Stat k="已填报" v={d.filled} unit="项" icon="clipboard" tone="aqua" />
        <Stat k="项目达标率" v={passRate == null ? '--' : fmtN(passRate, 1)} unit={passRate == null ? '' : '%'} icon="checkCircle" tone={overN ? 'red' : 'green'} color={overN ? '#dc2626' : '#047857'} sub={`判定 ${checkedN} 项`} />
        <Stat k="超限项目" v={overN} unit="项" icon="alert" tone={overN ? 'red' : 'green'} color={overN ? '#dc2626' : '#16a34a'} />
        <Stat k="在线偏差待核验" v={deviationN} unit="项" icon="activity" tone={deviationN ? 'orange' : 'green'} color={deviationN ? '#d97706' : '#16a34a'} sub="偏差 > 20% 提醒复测" />
        <Stat k="最后录入" v={<span style={{ fontSize: 15, ...NUM_STYLE }}>{d.operator || '--'} {d.updatedAt ? fmtT(d.updatedAt) : ''}</span>} icon="user" tone="gray" />
      </div>
      <div className="biz-alert" style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'center' }}>
        <b>业态与标准</b><Select value={standard} onChange={setStandard} options={[{ v: 'suzhou', n: '污水 · 苏州特别排放限值' }, { v: 'gb', n: '污水 · GB 18918 一级A' }, { v: 'supply', n: '供水 · GB 5749-2022' }]} />
        {sector === 'supply' ? <Tag c="blue">供水专属指标</Tag> : <Tag c="green">污水专属指标</Tag>}
        <span>{standard === 'supply' ? '浊度 ≤1 NTU · 出厂游离氯 0.3–4 · 末梢余氯 ≥0.05 · pH 6.5–8.5 · CODMn ≤3 · 菌落总数 ≤100 CFU/mL · 大肠菌群 0' : standard === 'gb' ? 'COD ≤50 · 氨氮 ≤5（≤12℃时 8）· 总氮 ≤15 · 总磷 ≤0.5 mg/L' : 'COD ≤30 · 氨氮 ≤1.5 · 总氮 ≤10 · 总磷 ≤0.3 mg/L'}</span>
      </div>
      <div className="biz-muted" style={{ marginBottom: 12 }}>按实际水样用途选择标准；苏州值为本系统项目预警口径，最终以排污许可为准。一级A氨氮暂按常温值预警；供水余氯按出厂水游离氯口径。无适用规则的进水/工艺项目不判为达标。</div>
      {overN > 0 && <div className="biz-alert biz-err">有 {overN} 项超出当前标准范围，请复核水样与处理工况；保存仍按厂站配置生成后台预警。</div>}
      <div className={`biz-alert ${deviationN ? 'biz-warn' : ''}`} role="status">在线偏差核验：同厂站、同日在线仪表日均值，偏差绝对值超过 20% 提醒复测（零均值单独提示）；{online.loading ? '正在读取…' : online.error ? '在线数据读取失败，请到水质趋势页核查。' : deviationN ? `${deviationN} 项待核验，请排查采样时点、仪表校准及录入单位。` : '逐项核验结果见下表，缺测不参与比较。'}{day === today() && ' 今日均值仅统计已到达数据。'}</div>
      <div className="biz-grid2">
        <Card flush title={`化验数据 · ${day}`}>
          <Table rowKey="code" rowClass={i => isOver(i) && 'biz-row-over'} rows={d.items} columns={[
            { k: 'name', t: '项目', w: 155 }, { k: 'unit', t: '单位', w: 80 },
            { k: 'limit', t: '适用限值', w: 108, num: true, r: i => <span title={rule(i)?.label}>{limitText(rule(i))}</span> },
            { k: 'value', t: '检测值', w: 145, r: i => editable
              ? <Input type="number" min="0" step="any" bad={isOver(i)} value={vals[i.code]} onChange={v => setVals(x => ({ ...x, [i.code]: v }))} style={{ width: 120, ...NUM_STYLE }} />
              : <span style={{ ...NUM_STYLE, color: isOver(i) ? '#dc2626' : rule(i) && finiteValue(vals[i.code]) != null ? '#047857' : undefined, fontWeight: 600 }}>{i.value ?? '--'}</span> },
            { k: 'st', t: '判定', w: 88, r: i => finiteValue(vals[i.code]) == null ? <Tag c="gray">未填/无效</Tag> : !rule(i) ? <Tag c="gray">仅记录</Tag> : isOver(i) ? <Tag c="red">超限</Tag> : <Tag c="green">达标</Tag> },
            { k: 'online', t: '在线日均 / 偏差', w: 165, num: true, r: i => { const v = deviation(i); return !v ? <span className="biz-muted">{online.loading ? '读取中' : '无可比数据'}</span> : <span style={{ color: v.warn ? '#dc2626' : '#047857', fontWeight: v.warn ? 600 : 500 }}>{fmtN(v.avg, 3)} / {v.ratio == null ? '零均值待核验' : `${(v.ratio * 100).toFixed(1)}%`}{v.warn && ' · 复核'}</span> } },
          ]} />
        </Card>
        <Card title="近 14 天出水关键指标">
          {chart ? <div className="biz-chart" style={{ height: 360 }}><Chart option={chart} /></div> : <div className="biz-empty">暂无历史数据</div>}
        </Card>
      </div>
    </>}
  </>
}
const alertBad = n => { window.alert(`「${n}」请输入不小于 0 的数字`) }
const alertOver = o => { const s = Array.isArray(o) ? o.map(x => x.name || x.code || x).join('、') : o + ' 项'; window.setTimeout(() => window.alert(`已保存。超限：${s}，系统已生成预警。`), 50) }

// ---------------------------------------------------------------- 运行日报
const dailyColor = { draft: 'gray', submitted: 'orange', approved: 'green', rejected: 'red' }
function Daily() {
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'fill'
  const st = useLoad(() => biz.get('/report/daily/list', { status: 'submitted', size: 1 }), [])
  return <>
    <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[{ k: 'fill', n: '日报填报' }, { k: 'list', n: '日报列表', c: st.data?.pending }, { k: 'monthly', n: '运行月报' }]} />
    {tab === 'monthly' ? <ReportMonthly /> : tab === 'list' ? <DailyList onChanged={st.reload} /> : <DailyFill onChanged={st.reload} />}
  </>
}

const dailyNums = [['inflow', '处理水量', 'm³'], ['power', '电耗', 'kWh'], ['pac', 'PAC 投加量', 'kg'], ['carbon', '碳源投加量', 'kg'], ['sludge', '脱水污泥', 't']]
const LAB_CONC_PAIRS = [['cod_in', 'cod_out', 'COD'], ['nh3_in', 'nh3_out', '氨氮'], ['tn_in', 'tn_out', '总氮'], ['tp_in', 'tp_out', '总磷']]

function buildPhysicsWarnings({ inflow, power, lab, onlineValues, day }) {
  const warnings = []
  const inflowVal = finiteValue(inflow)
  const powerVal = finiteValue(power)
  if (inflowVal > 0 && powerVal != null) {
    const kwh = powerVal / inflowVal
    if (kwh < 0.12 || kwh > 0.60) {
      warnings.push(`折算吨水电耗为 ${kwh.toFixed(3)} kWh/m³（${kwh < 0.12 ? '低于 0.12' : '高于 0.60'} kWh/m³ 常规区间），请核对电表与进水量计量读数。`)
    }
  }
  const meterInflow = finiteValue(lab?.inflow) ?? finiteValue(onlineValues?.inflow)
  if (meterInflow > 0 && inflowVal != null) {
    const ratio = inflowVal / meterInflow
    if (ratio > 1.15 || ratio < 0.75) {
      warnings.push(`水量平衡提醒：填报处理水量（${fmtN(inflowVal, 0)} m³）为进水量（${fmtN(meterInflow, 0)} m³）的 ${(ratio * 100).toFixed(1)}%（${ratio > 1.15 ? '超出 115%' : '低于 75%'}），请核对水量平衡与计量表读数${day === today() ? '（今日在线水量仅统计至当前时刻）' : ''}。`)
    }
  }
  for (const [inK, outK, label] of LAB_CONC_PAIRS) {
    const inV = finiteValue(lab?.[inK]) ?? finiteValue(onlineValues?.[inK])
    const outV = finiteValue(lab?.[outK]) ?? finiteValue(onlineValues?.[outK])
    if (inV != null && outV != null && outV > inV) {
      warnings.push(`出水浓度不得高于进水：${label}出水（${fmtN(outV, 2)} mg/L）大于进水（${fmtN(inV, 2)} mg/L），请复核化验或在线监测数据。`)
    }
  }
  return warnings
}

function DailyFill({ onChanged }) {
  const go = useNavigate()
  const plants = usePlants()
  const [plantId, day, setQs] = usePlantDay(plants)
  const st = useLoad(() => plantId ? biz.get('/report/daily', { plantId, day }) : Promise.resolve(null), [plantId, day])
  const online = useLoad(async () => {
    if (!plantId || !day) return null
    const tr = { start: `${day}T00:00:00+08:00`, end: `${day}T23:59:59+08:00` }
    const groups = [['inflow', 'power', 'cod_in', 'cod_out', 'nh3_in', 'nh3_out'], ['tn_in', 'tn_out', 'tp_in', 'tp_out']]
    const results = await Promise.all(groups.map(metrics => api.metricQuery({
      metrics, plantIds: [Number(plantId)], groupBy: 'none', timeRange: tr,
    })))
    return { plantId, day, values: Object.assign({}, ...results.map(x => x.rows?.[0] || {})) }
  }, [plantId, day])
  const [f, setF] = useState({})
  const [run, busy] = useAct()
  const d = String(st.data?.report?.plantId) === String(plantId) && st.data?.report?.day === day ? st.data : null, r = d?.report
  const onlineValues = !online.loading && !online.error && online.data?.plantId === plantId && online.data?.day === day ? online.data.values : {}
  useEffect(() => {
    if (!r) return
    const x = {}; dailyNums.forEach(([k]) => { x[k] = r.id ? String(r[k] ?? '') : '' })
    ;['runNote', 'equipNote', 'remark'].forEach(k => { x[k] = r[k] || '' }); setF(x)
  }, [r])
  const inflowVal = finiteValue(f.inflow), powerVal = finiteValue(f.power)
  const pacVal = finiteValue(f.pac), carbonVal = finiteValue(f.carbon)
  const unitPower = inflowVal > 0 && powerVal != null ? powerVal / inflowVal : null
  const unitPac = inflowVal > 0 && pacVal != null ? pacVal * 1000 / inflowVal : null
  const unitCarbon = inflowVal > 0 && carbonVal != null ? carbonVal * 1000 / inflowVal : null
  const load = inflowVal > 0 && d?.capacity ? inflowVal / (d.capacity * 10000) * 100 : null
  const physicsWarnings = useMemo(() => d ? buildPhysicsWarnings({
    inflow: f.inflow, power: f.power, lab: d.lab, onlineValues, day,
  }) : [], [d, f.inflow, f.power, onlineValues, day])
  if (!plants.length) return <div className="biz-alert biz-warn">当前组织下没有厂站。</div>
  const save = (action, trend = false) => {
    const body = { plantId: Number(plantId), day, action, runNote: f.runNote, equipNote: f.equipNote, remark: f.remark }
    for (const [k, n] of dailyNums) {
      const x = f[k] === '' ? 0 : Number(f[k])
      if (!Number.isFinite(x) || x < 0) return window.alert(`「${n}」请输入不小于 0 的数字`)
      body[k] = x
    }
    if (action === 'submit' && (!body.inflow || !f.runNote?.trim())) return window.alert('提交前请填写处理水量和运行情况')
    run(() => biz.post('/report/daily', body), action === 'submit' ? '已提交，等待厂长审核' : '草稿已保存').then(x => { if (x) { st.reload(); onChanged(); if (trend) go(`/wwtp/quality?plantId=${encodeURIComponent(plantId)}&day=${encodeURIComponent(day)}`) } })
  }
  const approve = async pass => {
    const op = await askText(pass ? '审核通过' : '退回日报', { required: !pass, placeholder: pass ? '审核意见（选填）' : '请填写退回原因' })
    if (op == null) return
    run(() => biz.post(`/report/daily/${r.id}/approve`, { pass, opinion: op }), pass ? '审核通过' : '已退回').then(x => { if (x) { st.reload(); onChanged() } })
  }
  const exportDailyFill = () => {
    if (!r) return
    exportCsv(
      `运行日报_${r.plantName || plantId}_${day}.csv`,
      ['厂站', '日期', '状态', '项目', '单位', '填报/核验值'],
      [
        ...dailyNums.map(([k, n, u]) => [r.plantName || '', day, r.statusName || '', n, u, f[k] ?? '']),
        [r.plantName || '', day, r.statusName || '', '折算吨水电耗', 'kWh/m³', unitPower != null ? unitPower.toFixed(3) : ''],
        [r.plantName || '', day, r.statusName || '', '折算 PAC 单耗', 'g/m³', unitPac != null ? unitPac.toFixed(1) : ''],
        [r.plantName || '', day, r.statusName || '', '折算碳源单耗', 'g/m³', unitCarbon != null ? unitCarbon.toFixed(1) : ''],
        [r.plantName || '', day, r.statusName || '', '设计负荷率', '%', load != null ? load.toFixed(1) : ''],
        ...Object.entries(d?.lab || {}).map(([k, v]) => [r.plantName || '', day, r.statusName || '', `当日化验(${k})`, '', v ?? '']),
        [r.plantName || '', day, r.statusName || '', '运行情况', '-', f.runNote || ''],
        [r.plantName || '', day, r.statusName || '', '设备情况', '-', f.equipNote || ''],
        [r.plantName || '', day, r.statusName || '', '备注', '-', f.remark || ''],
      ]
    )
  }
  return <>
    <ReportPrintStyle />
    {r && <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>水务生产运行日报（{r.plantName} · {day}）</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>状态：{r.statusName} · 设计规模：{d?.capacity ?? '--'} 万m³/d · 填报人：{r.submitter || '--'} · 审核人：{r.approver || '--'} · 打印时间：{fmtT(new Date())}</div>
    </div>}
    <PlantDayBar plants={plants} plantId={plantId} day={day} setQs={setQs}>
      <QualityLinks plantId={plantId} day={day} both />
      {d && <><Btn sm icon="file" onClick={exportDailyFill}>导出 CSV</Btn><Btn sm onClick={() => window.print()}>打印报表</Btn></>}
      {d?.editable && <><Btn disabled={busy} onClick={() => save('save')}>保存草稿</Btn><Btn disabled={busy} onClick={() => save('submit', true)}>提交并核查趋势</Btn><Btn kind="pri" disabled={busy} onClick={() => save('submit')}>提交审核</Btn></>}
      {d?.approvable && <><Btn kind="danger" disabled={busy} onClick={() => approve(false)}>退回</Btn><Btn kind="ok" disabled={busy} onClick={() => approve(true)}>审核通过</Btn></>}
    </PlantDayBar>
    {!d ? <Loading st={st} /> : <div className="biz-grid3">
      <Card title={<>运行日报 · {r.plantName} · {day} <Tag c={dailyColor[r.status] || 'gray'}>{r.statusName}</Tag></>}>
        {r.status === 'rejected' && r.opinion && <div className="biz-alert biz-err">退回意见：{r.opinion}（{r.approver}）</div>}
        {r.status === 'approved' && <div className="biz-alert">已由 {r.approver} 于 {fmtT(r.approvedAt)} 审核通过{r.opinion ? '：' + r.opinion : ''}</div>}
        {!d.editable && r.status !== 'approved' && r.status !== 'rejected' && r.status !== 'submitted' && <div className="biz-alert biz-warn">当前角色无日报填报权限，只能查看。</div>}
        {physicsWarnings.length > 0 && <div className="biz-alert biz-warn" role="status" aria-live="polite" style={{ borderLeft: '4px solid #f59e0b' }}>
          <div style={{ fontWeight: 700, marginBottom: 4 }}>水务物理守恒合理性软提示（仅提示复核，不阻塞正常提交）</div>
          <ul style={{ margin: 0, paddingLeft: 18, lineHeight: 1.65 }}>
            {physicsWarnings.map((w, idx) => <li key={idx}>{w}</li>)}
          </ul>
        </div>}
        <div className="biz-form biz-three">
          {dailyNums.map(([k, n, u]) => <Field key={k} label={`${n}（${u}）`} req={k === 'inflow'}>
            <Input type="number" min="0" step="any" disabled={!d.editable} value={f[k]} onChange={v => setF(x => ({ ...x, [k]: v }))} /></Field>)}
          <Field label="单耗预警" full><ConsumptionBar values={f} /></Field>
          <Field label="运行情况" req full><Area disabled={!d.editable} value={f.runNote} onChange={v => setF(x => ({ ...x, runNote: v }))} placeholder="工艺运行、水质波动、调整措施等" /></Field>
          <Field label="设备情况" full><Area disabled={!d.editable} value={f.equipNote} onChange={v => setF(x => ({ ...x, equipNote: v }))} placeholder="设备运行、故障与检修情况" /></Field>
          <Field label="备注" full><Input disabled={!d.editable} value={f.remark} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field>
        </div>
        {r.submitter && <div className="biz-muted" style={{ marginTop: 12, ...NUM_STYLE }}>填报人：{r.submitter}　提交时间：{fmtT(r.submittedAt)}</div>}
      </Card>
      <div>
        <Card title="当日化验">
          {Object.keys(d.lab || {}).length ? <div className="biz-desc" style={{ gridTemplateColumns: '1fr', marginBottom: 0 }}>
            {Object.entries(d.lab).map(([k, v]) => <div key={k}><dt>{k}</dt><dd style={NUM_STYLE}>{fmtN(v, 3)}</dd></div>)}</div>
            : <div className="biz-muted">当日未录入化验数据</div>}
          {load != null && <div style={{ marginTop: 10, ...NUM_STYLE }}>负荷率：<b style={{ color: load > 100 ? '#dc2626' : load >= 60 ? '#047857' : '#d97706' }}>{load.toFixed(1)}%</b> <span className="biz-muted">（设计 {d.capacity} 万m³/d）</span></div>}
        </Card>
        <Card flush title="近 14 天日报">
          <Table rows={d.recent} onRow={x => setQs({ day: x.day })} columns={[
            { k: 'day', t: '日期', w: 100, r: x => <span style={NUM_STYLE}>{x.day}</span> },
            { k: 'inflow', t: '水量 m³', w: 96, num: true, r: x => fmtN(x.inflow, 0) },
            { k: 'statusName', t: '状态', w: 78, r: x => <Tag c={dailyColor[x.status] || 'gray'}>{x.statusName}</Tag> }]} />
        </Card>
      </div>
    </div>}
  </>
}

function DailyList({ onChanged }) {
  const go = useNavigate()
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [plantId, setPlantId] = useState('')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/report/daily/list', { status, plantId, page, size: 20 }), [status, plantId, page])
  const d = st.data
  const plantName = plants.find(p => String(p.id) === String(plantId))?.name || '全部厂站'
  const statusLabel = { '': '全部状态', draft: '草稿', submitted: '待审核', approved: '已审核', rejected: '已退回' }[status] || status
  const exportDaily = () => {
    if (!d?.list?.length) return
    exportCsv(
      `运行日报台账_第${page}页_${today()}.csv`,
      ['日期', '厂站', '处理水量(m³)', '电耗(kWh)', '吨水电耗(kWh/m³)', '填报人', '提交时间', '状态', '审核人'],
      d.list.map(x => [x.day, x.plantName, x.inflow, x.power, x.inflow > 0 ? (x.power / x.inflow).toFixed(3) : '', x.submitter || '', fmtT(x.submittedAt), x.statusName, x.approver || ''])
    )
  }
  return <>
    <ReportPrintStyle />
    <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>水务生产运行日报台账</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>厂站：{plantName} · 状态：{statusLabel} · 第 {page} 页 · 打印时间：{fmtT(new Date())}</div>
    </div>
    <Card flush title="日报列表" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
      <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={[{ v: 'draft', n: '草稿' }, { v: 'submitted', n: '待审核' }, { v: 'approved', n: '已审核' }, { v: 'rejected', n: '已退回' }]} />
      {d?.list?.length > 0 && <><Btn sm icon="file" onClick={exportDaily}>导出 CSV</Btn><Btn sm onClick={() => window.print()}>打印报表</Btn></>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} onRow={x => go(`/biz/report/daily?plantId=${x.plantId}&day=${x.day}`)} columns={[
          { k: 'day', t: '日期', w: 105, r: x => <span style={NUM_STYLE}>{x.day}</span> },
          { k: 'plantName', t: '厂站', w: 145 },
          { k: 'inflow', t: '处理水量 m³', w: 115, num: true, r: x => fmtN(x.inflow, 0) },
          { k: 'power', t: '电耗 kWh', w: 105, num: true, r: x => fmtN(x.power, 0) },
          { k: 'per', t: '吨水电耗', w: 96, num: true, r: x => { if (!(x.inflow > 0)) return '--'; const v = x.power / x.inflow; const w = consumptionWarning(v, INDUSTRY_AVG.kwh); return <span style={{ color: w === 'biz-err' ? '#dc2626' : w === 'biz-warn' ? '#d97706' : '#047857', fontWeight: 600 }}>{v.toFixed(3)}</span> } },
          { k: 'submitter', t: '填报人', w: 90 },
          { k: 'submittedAt', t: '提交时间', w: 145, r: x => <span style={NUM_STYLE}>{fmtT(x.submittedAt)}</span> },
          { k: 'statusName', t: '状态', w: 86, r: x => <Tag c={dailyColor[x.status] || 'gray'}>{x.statusName}</Tag> },
          { k: 'approver', t: '审核人', w: 90 },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
  </>
}

// ---------------------------------------------------------------- 统一巡检记录、计划与闭环验收
const acceptColor = { none: 'gray', wait_wo: 'blue', ready_accept: 'orange', accepted: 'green', rejected: 'red' }

function Inspect() {
  const [qs, setQs] = useQS()
  const itab = ['records', 'plans', 'maint'].includes(qs('itab')) ? qs('itab') : 'records'
  return <>
    <Tabs value={itab} onChange={k => setQs({ itab: k })} items={[
      { k: 'records', n: '巡检执行与闭环验收' },
      { k: 'plans', n: '巡检计划管理' },
      { k: 'maint', n: '定期维保与设备报修' },
    ]} />
    {itab === 'plans' ? <InspectPlans /> : itab === 'maint' ? <MaintPlanPanel /> : <InspectRecords />}
  </>
}

function InspectRecords() {
  const [qs, setQs] = useQS()
  const { can } = useBiz()
  const plants = usePlants()
  const plantId = qs('plantId'), day = qs('day'), abnormal = qs('abnormal') === '1', id = qs('id')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/report/ops/inspect/records', { plantId, day, abnormal, page, size: 20 }), [plantId, day, abnormal, page])
  const d = st.data
  const plantName = plants.find(p => String(p.id) === String(plantId))?.name || '全部厂站'
  const exportInspectRecords = () => {
    if (!d?.list?.length) return
    exportCsv(
      `巡检记录台账_第${page}页_${today()}.csv`,
      ['日期', '班次', '厂站', '关联计划', '巡检路线', '巡检人', '巡检点数', '异常数', '闭环验收状态', '登记时间', '备注'],
      d.list.map(x => [
        x.day, x.shift, x.plantName, x.planName || '通用巡检', x.route,
        x.inspector, x.total, x.abnormal ?? 0, x.acceptStatusName || '无需验收',
        fmtT(x.createdAt), x.remark || '',
      ])
    )
  }
  return <>
    <ReportPrintStyle />
    <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>巡检执行与闭环验收记录台账</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>厂站：{plantName} · 日期：{day || '全部'} · 范围：{abnormal ? '仅异常记录' : '全部记录'} · 第 {page} 页 · 打印时间：{fmtT(new Date())}</div>
    </div>
    {d && <div className="biz-stats">
      <Stat k="今日巡检" v={d.stats?.today} unit="次" />
      <Stat k="异常待转工单" v={d.stats?.pendingAbnormal} color={d.stats?.pendingAbnormal ? '#dc2626' : undefined} onClick={() => setQs({ abnormal: '1' })} />
      <Stat k="待验收(工单已闭环)" v={d.stats?.readyAccept ?? 0} color={d.stats?.readyAccept ? '#d97706' : '#16a34a'} onClick={() => setQs({ abnormal: '1' })} />
      <Stat k="记录总数" v={d.total} />
    </div>}
    <Card flush title="巡检记录（计划 → 执行 → 工单 → 验收闭环）" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setQs({ plantId: v }) }} />
      <Input type="date" value={day} onChange={v => { setPage(1); setQs({ day: v }) }} />
      <Btn kind={abnormal ? 'pri' : undefined} onClick={() => { setPage(1); setQs({ abnormal: abnormal ? '' : '1' }) }}>只看异常</Btn>
      {d?.list?.length > 0 && <><Btn sm icon="file" onClick={exportInspectRecords}>导出 CSV</Btn><Btn sm onClick={() => window.print()}>打印报表</Btn></>}
      {can('report.inspect.edit') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 巡检登记</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} columns={[
          { k: 'day', t: '日期', w: 102, r: x => <span style={NUM_STYLE}>{x.day}</span> },
          { k: 'shift', t: '班次', w: 68 }, { k: 'plantName', t: '厂站', w: 130 },
          { k: 'planName', t: '关联计划', w: 145, r: x => x.planName || <span className="biz-muted">通用巡检</span> },
          { k: 'route', t: '巡检路线', w: 140 },
          { k: 'inspector', t: '巡检人', w: 85 }, { k: 'total', t: '巡检点', w: 72, num: true },
          { k: 'abnormal', t: '异常', w: 68, num: true, r: x => x.abnormal ? <span className="biz-over">{x.abnormal}</span> : <span style={{ color: '#047857' }}>0</span> },
          { k: 'acceptStatusName', t: '闭环验收', w: 112, r: x => <Tag c={acceptColor[x.acceptStatus] || 'gray'}>{x.acceptStatusName || '无需验收'}</Tag> },
          { k: 'createdAt', t: '登记时间', w: 145, r: x => <span style={NUM_STYLE}>{fmtT(x.createdAt)}</span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <InspDetail id={id} onClose={() => setQs({ id: '' })} onChanged={st.reload} />}
    {adding && <InspAdd onClose={() => setAdding(false)} onDone={nid => { setAdding(false); st.reload(); setQs({ id: nid }) }} />}
  </>
}

function InspDetail({ id, onClose, onChanged }) {
  const go = useNavigate()
  const st = useLoad(() => biz.get(`/report/ops/inspect/records/${id}`), [id])
  const [run, busy] = useAct()
  const d = st.data
  const toWo = it => run(() => biz.post(`/report/ops/inspect/items/${it.id}/towo`), '已转工单').then(w => { if (w) { st.reload(); onChanged() } })
  const acceptItem = async (it, pass) => {
    const note = await askText(pass ? `验收通过：${it.point}` : `退回整改：${it.point}`, {
      required: !pass, danger: !pass, placeholder: pass ? '验收复核意见（选填）' : '请填写退回整改原因（必填）',
    })
    if (note == null) return
    run(() => biz.post('/report/ops/inspect/accept', { itemId: it.id, pass, note }), pass ? '已验收闭环' : '已退回并派发复查工单')
      .then(r => { if (r) { st.reload(); onChanged() } })
  }
  return <Drawer title="巡检详情与验收闭环" onClose={onClose} width={820}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div><dt>厂站</dt><dd>{d.inspection.plantName}</dd></div><div><dt>日期班次</dt><dd>{d.inspection.day} {d.inspection.shift}</dd></div>
        <div><dt>关联计划</dt><dd>{d.planName || '通用全厂巡检'}</dd></div><div><dt>巡检路线</dt><dd>{d.inspection.route}</dd></div>
        <div><dt>巡检人</dt><dd>{d.inspection.inspector}</dd></div><div><dt>备注</dt><dd>{d.inspection.remark || '--'}</dd></div>
      </dl>
      <Table rows={d.items} rowClass={x => x.result === 'abnormal' && 'biz-row-over'} columns={[
        { k: 'area', t: '区域' }, { k: 'point', t: '巡检点' },
        { k: 'result', t: '结果', r: x => x.result === 'abnormal' ? <Tag c="red">异常</Tag> : <Tag c="green">正常</Tag> },
        { k: 'detail', t: '描述' },
        { k: 'wo', t: '工单与验收', r: x => {
          if (x.result !== 'abnormal') return <span className="biz-muted">正常</span>
          if (!x.workOrderId) return d.canToWo ? <Btn sm kind="pri" disabled={busy} onClick={() => toWo(x)}>转工单</Btn> : <Tag c="gray">待转单</Tag>
          return <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <a onClick={() => go(`/biz/order/workorders?id=${x.workOrderId}`)}>{x.woCode} {x.woStatusName}</a>
            <div style={{ display: 'flex', gap: 4, alignItems: 'center', flexWrap: 'wrap' }}>
              <Tag c={acceptColor[x.acceptStatus] || 'gray'}>{x.acceptStatusName || '处理中'}</Tag>
              {x.acceptStatus === 'ready_accept' && d.canAccept && <>
                <Btn sm kind="ok" disabled={busy} onClick={() => acceptItem(x, true)}>验收通过</Btn>
                <Btn sm kind="danger" disabled={busy} onClick={() => acceptItem(x, false)}>退回</Btn>
              </>}
            </div>
            {x.acceptedBy && <span className="biz-muted" style={{ fontSize: 12 }}>{x.acceptedBy}：{x.acceptNote}</span>}
          </div>
        } },
      ]} />
    </>}
  </Drawer>
}

function InspAdd({ onClose, onDone }) {
  const plants = usePlants()
  const pts = useLoad(() => biz.get('/report/inspect-points'), [])
  const [f, setF] = useState({ plantId: '', planId: '', day: today(), shift: new Date().getHours() >= 8 && new Date().getHours() < 20 ? '白班' : '夜班', route: '全厂工艺巡检', remark: '' })
  const [items, setItems] = useState([])
  const [run, busy] = useAct()
  const plansSt = useLoad(() => f.plantId ? biz.get('/report/ops/inspect/plans', { plantId: f.plantId }) : Promise.resolve([]), [f.plantId])
  const plans = (plansSt.data || []).filter(p => p.status === 'enabled')

  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  useEffect(() => {
    if (f.planId) {
      const p = plans.find(x => String(x.id) === String(f.planId))
      if (p?.parsedItems?.length) {
        setItems(p.parsedItems.map(it => ({ ...it, result: 'normal', detail: '' })))
        setF(x => ({ ...x, route: p.route || p.name }))
        return
      }
    }
    if (pts.data) setItems(pts.data.map(p => ({ ...p, result: 'normal', detail: '' })))
  }, [pts.data, f.planId, plansSt.data])

  const setIt = (i, patch) => setItems(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const abn = items.filter(x => x.result === 'abnormal').length
  const submit = () => {
    if (!f.plantId || !f.route.trim()) return window.alert('请选择厂站并填写巡检路线')
    const bad = items.find(x => x.result === 'abnormal' && !x.detail.trim())
    if (bad) return window.alert(`「${bad.point}」为异常，请填写异常描述`)
    run(() => biz.post('/report/ops/inspect/records', {
      ...f, plantId: Number(f.plantId), planId: Number(f.planId || 0),
      items: items.map(({ area, point, result, detail }) => ({ area, point, result, detail })),
    }), abn ? `已登记，${abn} 个异常点` : '巡检已登记').then(r => r && onDone(r.id))
  }
  return <Modal title="统一巡检登记" width={820} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>提交</Btn></>}>
    <div className="biz-form biz-three" style={{ marginBottom: 12 }}>
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v, planId: '' }))} /></Field>
      <Field label="关联巡检计划"><Select value={f.planId} onChange={v => setF(x => ({ ...x, planId: v }))} all="通用全厂巡检（12 点位）"
        options={plans.map(p => ({ v: String(p.id), n: `${p.code} ${p.name} (${p.cycle})` }))} /></Field>
      <Field label="日期" req><Input type="date" max={today()} value={f.day} onChange={v => setF(x => ({ ...x, day: v }))} /></Field>
      <Field label="班次" req><Select value={f.shift} onChange={v => setF(x => ({ ...x, shift: v }))} options={['白班', '夜班']} /></Field>
      <Field label="巡检路线" req style={{ gridColumn: 'span 2' }}><Input value={f.route} onChange={v => setF(x => ({ ...x, route: v }))} /></Field>
    </div>
    {!pts.data ? <Loading st={pts} /> : <Table rowKey="point" rows={items.map((x, i) => ({ ...x, i }))} rowClass={x => x.result === 'abnormal' && 'biz-row-over'} columns={[
      { k: 'area', t: '区域', w: 110 }, { k: 'point', t: '巡检点' },
      { k: 'result', t: '结果', w: 120, r: x => <Select value={x.result} onChange={v => setIt(x.i, { result: v })} options={[{ v: 'normal', n: '正常' }, { v: 'abnormal', n: '异常' }]} /> },
      { k: 'detail', t: '异常描述', r: x => <Input value={x.detail} disabled={x.result !== 'abnormal'} bad={x.result === 'abnormal' && !x.detail.trim()}
        placeholder={x.result === 'abnormal' ? '必填' : ''} onChange={v => setIt(x.i, { detail: v })} style={{ width: '100%' }} /> },
    ]} />}
    <div className="biz-form biz-one" style={{ marginTop: 12 }}><Field label="备注"><Input value={f.remark} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field></div>
  </Modal>
}

function InspectPlans() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/report/ops/inspect/plans', { plantId }), [plantId])
  const [run, busy] = useAct()
  const plantName = plants.find(p => String(p.id) === String(plantId))?.name || '全部厂站'
  const toggle = p => {
    const to = p.status === 'enabled' ? 'paused' : 'enabled'
    run(() => biz.post(`/report/ops/inspect/plans/${p.id}/status`, { status: to }), to === 'paused' ? '计划已暂停' : '计划已启用')
      .then(r => r && st.reload())
  }
  const exportInspectPlans = () => {
    if (!st.data?.length) return
    exportCsv(
      `巡检计划台账_${today()}.csv`,
      ['编号', '厂站', '计划名称', '类型', '路线', '周期', '点位数', '负责人', '近14天执行率(%)', '近14天次数', '状态'],
      st.data.map(p => [p.code, p.plantName, p.name, p.kind, p.route, p.cycle, p.points, p.owner || '', fmtN(p.rate14, 1), p.count14 ?? 0, p.status === 'enabled' ? '启用' : '已暂停'])
    )
  }
  return <>
    <ReportPrintStyle />
    <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>统一巡检计划管理台账</h2>
      <div style={{ fontSize: 12, color: '#475569' }}>厂站：{plantName} · 打印时间：{fmtT(new Date())}</div>
    </div>
    <Card flush title="统一巡检计划（EqInspectPlan）" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      {st.data?.length > 0 && <><Btn sm icon="file" onClick={exportInspectPlans}>导出 CSV</Btn><Btn sm onClick={() => window.print()}>打印报表</Btn></>}
      {can('equip.inspect.edit') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 新建巡检计划</Btn>}
    </>}>
      {!st.data ? <Loading st={st} /> : <Table rows={st.data} rowClass={p => p.status !== 'enabled' && 'biz-muted'} empty="暂无巡检计划" columns={[
        { k: 'code', t: '编号', w: 115, r: p => <span style={NUM_STYLE}>{p.code}</span> },
        { k: 'plantName', t: '厂站', w: 130 }, { k: 'name', t: '计划名称', w: 165 }, { k: 'kind', t: '类型', w: 88 },
        { k: 'route', t: '路线', w: 140 }, { k: 'cycle', t: '周期', w: 68 }, { k: 'points', t: '点位数', w: 74, num: true },
        { k: 'owner', t: '负责人', w: 84 },
        { k: 'rate14', t: '近14天执行率', w: 145, num: true, r: p => <span style={{ color: p.rate14 >= 95 ? '#047857' : p.rate14 >= 80 ? '#d97706' : '#dc2626', fontWeight: 600 }}>{fmtN(p.rate14, 1)}% <span className="biz-muted">({p.count14}次)</span></span> },
        { k: 'status', t: '状态', w: 80, r: p => p.status === 'enabled' ? <Tag c="green">启用</Tag> : <Tag c="gray">已暂停</Tag> },
        { k: 'op', t: '操作', w: 76, r: p => can('equip.inspect.edit') ? <Btn sm kind="link" disabled={busy} onClick={() => toggle(p)}>{p.status === 'enabled' ? '暂停' : '启用'}</Btn> : '--' },
      ]} />}
    </Card>
    {adding && <InspectPlanCreate onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload() }} />}
  </>
}

function InspectPlanCreate({ onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: '', name: '', kind: '日常巡检', route: '', cycle: '每日', team: '甲班', owner: '', items: '' })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const submit = () => {
    if (!f.plantId || !f.name.trim() || !f.items.trim()) return window.alert('请选择厂站并填写计划名称和巡检点位项')
    run(() => biz.post('/report/ops/inspect/plans', { ...f, plantId: Number(f.plantId) }), '巡检计划已新增').then(r => r && onDone())
  }
  return <Modal title="新建巡检计划" width={600} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="计划名称" req><Input value={f.name} placeholder="如：二沉池与鼓风机专项巡检" onChange={v => setF(x => ({ ...x, name: v }))} /></Field>
      <Field label="类型"><Select value={f.kind} onChange={v => setF(x => ({ ...x, kind: v }))} options={['日常巡检', '专项巡检', '安全巡检']} /></Field>
      <Field label="周期"><Select value={f.cycle} onChange={v => setF(x => ({ ...x, cycle: v }))} options={['每班', '每日', '每周']} /></Field>
      <Field label="巡检路线"><Input value={f.route} placeholder="默认同计划名称" onChange={v => setF(x => ({ ...x, route: v }))} /></Field>
      <Field label="责任班组"><Input value={f.team} onChange={v => setF(x => ({ ...x, team: v }))} /></Field>
      <Field label="巡检点位/检查项（用分号或换行分隔）" req full>
        <Area value={f.items} placeholder="例如：粗格栅液位与运行声音；进水泵房电机温度；生物池曝气均匀性" onChange={v => setF(x => ({ ...x, items: v }))} />
      </Field>
    </div>
  </Modal>
}
