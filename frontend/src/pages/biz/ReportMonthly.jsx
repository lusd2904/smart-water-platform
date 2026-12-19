// T29-B4：运行月报填报与审核（月度自动聚合 + 补充说明填报 + 审核归档 + 月报列表）
import React, { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { INDUSTRY_AVG, consumptionWarning } from './ReportStdRule'
import {
  biz, useLoad, useQS, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Field,
  Input, Area, Select, PlantSelect, askText, fmtN, fmtT, thisMonth,
} from './kit'

export const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

export function exportCsv(filename, headers, rows) {
  const esc = v => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function ReportPrintStyle() {
  return <style>{`
    .biz-print-only { display: none; }
    @media print {
      @page { size: A4 landscape; margin: 12mm; }
      .biz-root { position: static !important; overflow: visible !important; background: #fff !important; }
      .biz-top, .biz-side, .biz-tabs, .biz-bar, .biz-pager, .biz-no-print, .biz-btn, .biz-toast-box { display: none !important; }
      .biz-main { padding: 0 !important; }
      .biz-print-only { display: block !important; margin-bottom: 12px; padding-bottom: 8px; border-bottom: 2px solid #0f172a; }
      .biz-card { box-shadow: none !important; border-color: #cbd5e1 !important; break-inside: avoid; margin-bottom: 12px !important; }
      .biz-grid2, .biz-grid3 { grid-template-columns: 1fr !important; }
      .biz-stats { grid-template-columns: repeat(5, minmax(0, 1fr)) !important; gap: 8px !important; }
      .biz-stat { box-shadow: none !important; border-color: #cbd5e1 !important; padding: 8px 10px !important; }
      .biz-table th, .biz-table td { padding: 6px 8px !important; font-size: 12px !important; }
    }
  `}</style>
}

const monthStatusColor = { draft: 'gray', submitted: 'orange', approved: 'green', rejected: 'red' }
const srcLabel = { measured: '已审核实测聚合', estimated: '含未审核日报暂估', missing: '本月暂无日报实测' }
const srcTag = s => s === 'measured' ? <Tag c="green">实测聚合</Tag> : s === 'estimated' ? <Tag c="orange">暂估汇总</Tag> : <Tag c="gray">缺测</Tag>
const rateColor = r => r == null ? undefined : r >= 98 ? '#047857' : r >= 95 ? '#1677ff' : '#dc2626'
const consColor = (v, avg) => {
  const w = consumptionWarning(v, avg)
  return v == null ? undefined : w === 'biz-err' ? '#dc2626' : w === 'biz-warn' ? '#d97706' : '#047857'
}
const consTag = (v, avg) => {
  if (v == null) return <Tag c="gray">待核算</Tag>
  const w = consumptionWarning(v, avg)
  if (w === 'biz-err') return <Tag c="red">超参考 10%</Tag>
  if (w === 'biz-warn') return <Tag c="orange">超参考均值</Tag>
  return <Tag c="green">达标可控</Tag>
}

function prevYM(ym) {
  const [y, m] = (ym || thisMonth()).split('-').map(Number)
  const d = new Date(y, m - 2, 1)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
}
function nextYM(ym) {
  const [y, m] = (ym || thisMonth()).split('-').map(Number)
  const d = new Date(y, m, 1)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
}

const monthlyNums = [
  ['inflowTotal', '月处理水量', 'm³', 1],
  ['powerTotal', '月电耗', 'kWh', 1],
  ['pacTotal', '月 PAC 投加量', 'kg', 1],
  ['carbonTotal', '月碳源投加量', 'kg', 1],
  ['sludgeTotal', '月脱水污泥', 't', 2],
]

export default function ReportMonthly() {
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'list' ? 'list' : 'fill'
  const st = useLoad(() => biz.get('/report/ops/monthly/list', { status: 'submitted', size: 1 }), [])
  return <>
    <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[{ k: 'fill', n: '月报填报与审核' }, { k: 'list', n: '月报台账列表', c: st.data?.pending }]} />
    {tab === 'list' ? <MonthlyList onSelect={(pid, m) => setQs({ tab: 'fill', plantId: String(pid), month: m })} /> : <MonthlyFill onChanged={st.reload} />}
  </>
}

function MonthlyFill({ onChanged }) {
  const go = useNavigate()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId') || (plants[0] ? String(plants[0].id) : '')
  const month = qs('month') || thisMonth()
  const st = useLoad(() => plantId ? biz.get('/report/ops/monthly', { plantId, month }) : Promise.resolve(null), [plantId, month])
  const [f, setF] = useState({})
  const [run, busy] = useAct()
  const curMonth = thisMonth()
  const d = String(st.data?.report?.plantId) === String(plantId) && st.data?.report?.month === month ? st.data : null
  const r = d?.report
  const agg = d?.aggregation

  useEffect(() => {
    if (!r) return
    const x = {}
    monthlyNums.forEach(([k]) => { x[k] = r[k] == null ? '' : String(r[k]) })
    x.summaryNote = r.summaryNote || ''
    x.equipNote = r.equipNote || ''
    x.planNextMonth = r.planNextMonth || ''
    setF(x)
  }, [r])

  if (!plants.length) return <div className="biz-alert biz-warn">当前组织下没有可填报的厂站。</div>

  const syncFromAgg = () => {
    if (!agg) return
    setF(x => {
      const next = { ...x }
      monthlyNums.forEach(([k]) => { next[k] = agg[k] == null ? '' : String(agg[k]) })
      return next
    })
  }

  const save = (action, refreshAgg = false) => {
    const body = {
      plantId: Number(plantId),
      month,
      action,
      refreshAgg,
      summaryNote: f.summaryNote || '',
      equipNote: f.equipNote || '',
      planNextMonth: f.planNextMonth || '',
    }
    for (const [k, n] of monthlyNums) {
      const raw = (f[k] ?? '').trim()
      if (raw === '') { body[k] = null; continue }
      const v = Number(raw)
      if (!Number.isFinite(v) || v < 0) return window.alert(`「${n}」请输入不小于 0 的数字`)
      body[k] = v
    }
    if (action === 'submit' && !body.summaryNote.trim()) {
      return window.alert('提交审核前请填写本月运行总结说明')
    }
    run(() => biz.post('/report/ops/monthly', body), action === 'submit' ? '月报已提交，等待审核' : '月报草稿已保存')
      .then(x => { if (x) { st.reload(); onChanged() } })
  }

  const approve = async pass => {
    const op = await askText(pass ? '月报审核通过' : '退回运行月报', {
      required: !pass,
      danger: !pass,
      placeholder: pass ? '审核意见（选填）' : '请填写退回原因',
    })
    if (op == null) return
    run(() => biz.post(`/report/ops/monthly/${r.id}/approve`, { pass, opinion: op }), pass ? '月报审核通过' : '月报已退回')
      .then(x => { if (x) { st.reload(); onChanged() } })
  }

  const inflowNum = f.inflowTotal === '' || f.inflowTotal == null ? null : Number(f.inflowTotal)
  const powerNum = f.powerTotal === '' || f.powerTotal == null ? null : Number(f.powerTotal)
  const pacNum = f.pacTotal === '' || f.pacTotal == null ? null : Number(f.pacTotal)
  const carbonNum = f.carbonTotal === '' || f.carbonTotal == null ? null : Number(f.carbonTotal)
  const unitPowerVal = inflowNum > 0 && powerNum != null ? powerNum / inflowNum : null
  const unitPower = unitPowerVal != null ? unitPowerVal.toFixed(3) : null
  const unitPacVal = inflowNum > 0 && pacNum != null ? pacNum * 1000 / inflowNum : null
  const unitPac = unitPacVal != null ? unitPacVal.toFixed(1) : null
  const unitCarbonVal = inflowNum > 0 && carbonNum != null ? carbonNum * 1000 / inflowNum : null
  const unitCarbon = unitCarbonVal != null ? unitCarbonVal.toFixed(1) : null
  const srcText = srcLabel[agg?.source || 'missing']

  const summaryRows = [
    ...monthlyNums.map(([k, n, u, dec]) => ({
      k,
      name: n,
      unit: u,
      aggVal: agg?.[k] != null ? fmtN(agg[k], dec) : '缺测',
      curVal: f[k] !== '' && f[k] != null ? fmtN(Number(f[k]), dec) : '缺测',
      source: srcTag(agg?.source || 'missing'),
      status: f[k] !== '' && f[k] != null ? <Tag c="green">已确认</Tag> : <Tag c="gray">待填/缺测</Tag>,
    })),
    {
      k: 'unitPower',
      name: '吨水电耗（衍生）',
      unit: 'kWh/m³',
      aggVal: agg?.inflowTotal > 0 && agg?.powerTotal != null ? (agg.powerTotal / agg.inflowTotal).toFixed(3) : '--',
      curVal: unitPower ?? '--',
      source: <span className="biz-muted" style={NUM_STYLE}>均值 ≤ {INDUSTRY_AVG.kwh}</span>,
      status: consTag(unitPowerVal, INDUSTRY_AVG.kwh),
    },
    {
      k: 'unitPac',
      name: 'PAC 单耗（衍生）',
      unit: 'g/m³',
      aggVal: agg?.inflowTotal > 0 && agg?.pacTotal != null ? (agg.pacTotal * 1000 / agg.inflowTotal).toFixed(1) : '--',
      curVal: unitPac ?? '--',
      source: <span className="biz-muted" style={NUM_STYLE}>均值 ≤ {INDUSTRY_AVG.pac}</span>,
      status: consTag(unitPacVal, INDUSTRY_AVG.pac),
    },
    {
      k: 'unitCarbon',
      name: '碳源单耗（衍生）',
      unit: 'g/m³',
      aggVal: agg?.inflowTotal > 0 && agg?.carbonTotal != null ? (agg.carbonTotal * 1000 / agg.inflowTotal).toFixed(1) : '--',
      curVal: unitCarbon ?? '--',
      source: <span className="biz-muted" style={NUM_STYLE}>均值 ≤ {INDUSTRY_AVG.carbon}</span>,
      status: consTag(unitCarbonVal, INDUSTRY_AVG.carbon),
    },
  ]

  const exportSheet = () => {
    if (!r) return
    exportCsv(
      `生产运行月报_${r.plantName || plantId}_${month}.csv`,
      ['厂站', '月份', '状态', '数据口径', '指标名称', '单位', '聚合参考值', '确认填报值'],
      [
        ...summaryRows.map(row => [r.plantName, month, r.statusName, srcText, row.name, row.unit, row.aggVal, row.curVal]),
        [r.plantName, month, r.statusName, srcText, '月水质达标率', '%', agg?.waterPassRate ?? '缺测', agg?.waterPassRate ?? '缺测'],
        [r.plantName, month, r.statusName, srcText, '日报覆盖/已审天数', '天', `${agg?.dailyCount ?? 0}/${agg?.approvedDaily ?? 0}`, `${agg?.dailyCount ?? 0}/${agg?.approvedDaily ?? 0}`],
        [r.plantName, month, r.statusName, srcText, '维保完成/维修工单', '次', `${agg?.maintDoneCount ?? 0}/${agg?.faultCount ?? 0}`, `${agg?.maintDoneCount ?? 0}/${agg?.faultCount ?? 0}`],
        [r.plantName, month, r.statusName, srcText, '本月运行总结', '-', '', f.summaryNote || ''],
        [r.plantName, month, r.statusName, srcText, '设备维保与故障复盘', '-', '', f.equipNote || ''],
        [r.plantName, month, r.statusName, srcText, '下月重点工作计划', '-', '', f.planNextMonth || ''],
      ]
    )
  }

  return <>
    <ReportPrintStyle />
    {r && <div className="biz-print-only">
      <h2 style={{ margin: '0 0 4px', fontSize: 18 }}>水务生产运行月报（{r.plantName} · {month}）</h2>
      <div style={{ fontSize: 12, color: '#475569', display: 'flex', gap: 18, flexWrap: 'wrap' }}>
        <span>审核状态：{r.statusName}</span>
        <span>数据来源：{srcText}</span>
        <span>填报人：{r.submitter || '--'}</span>
        <span>审核人：{r.approver || '--'}</span>
        <span>打印时间：{fmtT(new Date())}</span>
      </div>
    </div>}
    <div className="biz-bar">
      <PlantSelect plants={plants} all={false} value={plantId} onChange={v => setQs({ plantId: v })} />
      <Input type="month" value={month} max={curMonth} onChange={v => v && setQs({ month: v })} />
      <Btn sm onClick={() => setQs({ month: prevYM(month) })}>上个月</Btn>
      <Btn sm disabled={month >= curMonth} onClick={() => setQs({ month: nextYM(month) })}>下个月</Btn>
      <div className="biz-sp" />
      {d && <>
        <Btn sm icon="file" onClick={exportSheet}>导出 CSV</Btn>
        <Btn sm onClick={() => window.print()}>打印报表</Btn>
      </>}
      {d?.editable && agg && <Btn sm onClick={syncFromAgg}>同步最新月度聚合</Btn>}
      {d?.editable && <>
        <Btn disabled={busy} onClick={() => save('save')}>保存草稿</Btn>
        <Btn kind="pri" disabled={busy} onClick={() => save('submit')}>提交审核</Btn>
      </>}
      {d?.approvable && <>
        <Btn kind="danger" disabled={busy} onClick={() => approve(false)}>退回</Btn>
        <Btn kind="ok" disabled={busy} onClick={() => approve(true)}>审核通过</Btn>
      </>}
    </div>

    {!d ? <Loading st={st} /> : <>
      {d?.qualityLock?.locked && <div className="biz-alert biz-err" role="alert" style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <div style={{ flex: 1, minWidth: 260 }}>
          <b>数据质量反向锁定提示（T43-02 硬门禁）</b>：{d.qualityLock.reason}
          {d.qualityLock.compositeScore != null && <span style={{ marginLeft: 8, ...NUM_STYLE }}>
            （当前综合分 {fmtN(d.qualityLock.compositeScore, 1)} / 阈值 {fmtN(d.qualityLock.thresholdScore, 1)} · 严重问题 {d.qualityLock.openSevereCount ?? 0} 项）
          </span>}
          {r?.status === 'submitted' && <span style={{ marginLeft: 8 }}>当前月报处于待审态，需完成质量整改或经集团特批解锁后方可审核通过。</span>}
        </div>
        <Btn sm kind="danger" onClick={() => go('/biz/data/lineage-lock')}>前往数据质量整改 / 解锁</Btn>
      </div>}
      <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))' }}>
        <Stat k="日报覆盖 / 已审" v={`${agg?.dailyCount ?? 0} / ${agg?.approvedDaily ?? 0}`} unit="天" icon="calendar" tone="blue" sub={srcText} />
        <Stat k="月水质达标率" v={agg?.waterPassRate == null ? '缺测' : fmtN(agg.waterPassRate, 1)} unit={agg?.waterPassRate == null ? '' : '%'} icon="drop"
          tone={agg?.waterPassRate == null ? 'gray' : agg.waterPassRate >= 95 ? 'green' : 'red'}
          sub={`化验判定 ${agg?.labSampleCount ?? 0} 项次`} color={rateColor(agg?.waterPassRate)} />
        <Stat k="月度电单耗" v={unitPower ?? '--'} unit={unitPower ? 'kWh/m³' : ''} icon="zap"
          tone={unitPowerVal == null ? 'gray' : unitPowerVal > INDUSTRY_AVG.kwh * 1.1 ? 'red' : unitPowerVal > INDUSTRY_AVG.kwh ? 'orange' : 'green'}
          color={consColor(unitPowerVal, INDUSTRY_AVG.kwh)} sub={`参考均值 ${INDUSTRY_AVG.kwh} kWh/m³`} />
        <Stat k="月度 PAC 单耗" v={unitPac ?? '--'} unit={unitPac ? 'g/m³' : ''} icon="flask"
          tone={unitPacVal == null ? 'gray' : unitPacVal > INDUSTRY_AVG.pac * 1.1 ? 'red' : unitPacVal > INDUSTRY_AVG.pac ? 'orange' : 'green'}
          color={consColor(unitPacVal, INDUSTRY_AVG.pac)} sub={`参考均值 ${INDUSTRY_AVG.pac} g/m³`} />
        <Stat k="月度碳源单耗" v={unitCarbon ?? '--'} unit={unitCarbon ? 'g/m³' : ''} icon="flask"
          tone={unitCarbonVal == null ? 'gray' : unitCarbonVal > INDUSTRY_AVG.carbon * 1.1 ? 'red' : unitCarbonVal > INDUSTRY_AVG.carbon ? 'orange' : 'green'}
          color={consColor(unitCarbonVal, INDUSTRY_AVG.carbon)} sub={`参考均值 ${INDUSTRY_AVG.carbon} g/m³`} />
        <Stat k="本月维保 / 维修" v={`${agg?.maintDoneCount ?? 0} / ${agg?.faultCount ?? 0}`} unit="次" icon="wrench" tone="aqua" sub="维保完成 / 故障维修工单" />
      </div>

      <div className="biz-grid3">
        <div>
          <Card flush title={`生产运行月度汇总表 · ${r.plantName} · ${month}`} ext={srcTag(agg?.source || 'missing')}>
            <Table rowKey="k" rows={summaryRows} columns={[
              { k: 'name', t: '生产指标项', w: 170, r: row => <b>{row.name}</b> },
              { k: 'unit', t: '单位', w: 84, r: row => <span className="biz-muted">{row.unit}</span> },
              { k: 'aggVal', t: '聚合参考值', w: 120, num: true, r: row => <span className="biz-muted">{row.aggVal}</span> },
              { k: 'curVal', t: '确认填报值', w: 120, num: true, r: row => <b>{row.curVal}</b> },
              { k: 'source', t: '口径 / 基准', w: 120 },
              { k: 'status', t: '判定', w: 100 },
            ]} />
          </Card>

          <Card title={<>运行月报 · {r.plantName} · {month} <Tag c={monthStatusColor[r.status] || 'gray'}>{r.statusName}</Tag></>}
            ext={srcTag(agg?.source || 'missing')}>
            {r.status === 'rejected' && r.opinion && <div className="biz-alert biz-err">退回意见：{r.opinion}（{r.approver}）</div>}
            {r.status === 'approved' && <div className="biz-alert">已由 {r.approver} 于 {fmtT(r.approvedAt)} 审核通过{r.opinion ? '：' + r.opinion : ''}</div>}
            {agg?.source === 'missing' && <div className="biz-alert biz-warn">本月暂无运行日报记录，汇总指标按缺测（空值）处理，可先填报日报后再点「同步最新月度聚合」。</div>}
            <div className="biz-form biz-three">
              {monthlyNums.map(([k, n, u]) => <Field key={k} label={`${n}（${u}）`} hint={agg?.[k] != null ? `聚合参考 ${fmtN(agg[k], 2)}` : '缺测'}>
                <Input type="number" min="0" step="any" disabled={!d.editable} value={f[k]} placeholder="缺测" onChange={v => setF(x => ({ ...x, [k]: v }))} />
              </Field>)}
              <Field label="本月运行总结" req full>
                <Area disabled={!d.editable} value={f.summaryNote} onChange={v => setF(x => ({ ...x, summaryNote: v }))} placeholder="月度工艺运行工况、水质达标波动分析与节能降耗措施" />
              </Field>
              <Field label="设备维保与故障复盘" full>
                <Area disabled={!d.editable} value={f.equipNote} onChange={v => setF(x => ({ ...x, equipNote: v }))} placeholder="本月重点设备保养、故障维修闭环与备件消耗情况" />
              </Field>
              <Field label="下月重点工作计划" full>
                <Area disabled={!d.editable} value={f.planNextMonth} onChange={v => setF(x => ({ ...x, planNextMonth: v }))} placeholder="下月工艺优化、定期维保与预防性检修安排" />
              </Field>
            </div>
            {r.submitter && <div className="biz-muted" style={{ marginTop: 12, ...NUM_STYLE }}>填报人：{r.submitter}　提交时间：{fmtT(r.submittedAt)}　数据截止：{fmtT(r.asOf)}</div>}
          </Card>
        </div>

        <div>
          <Card title="本月聚合口径说明">
            <dl className="biz-desc" style={{ gridTemplateColumns: '1fr', marginBottom: 0 }}>
              <div><dt>数据来源</dt><dd>{srcText}</dd></div>
              <div><dt>日报天数</dt><dd style={NUM_STYLE}>已填 {agg?.dailyCount ?? 0} 天（已审核 {agg?.approvedDaily ?? 0} 天）</dd></div>
              <div><dt>化验样本</dt><dd style={NUM_STYLE}>{agg?.labSampleCount ?? 0} 项次{agg?.waterPassRate != null ? `，达标率 ${fmtN(agg.waterPassRate, 1)}%` : '（缺测）'}</dd></div>
              <div><dt>维保/维修</dt><dd style={NUM_STYLE}>维保 {agg?.maintDoneCount ?? 0} 次 · 维修单 {agg?.faultCount ?? 0} 单</dd></div>
            </dl>
          </Card>
          <Card flush title="近 12 个月月报">
            <Table rows={d.recent} onRow={x => setQs({ month: x.month })} empty="暂无历史月报" columns={[
              { k: 'month', t: '月份', w: 86, r: x => <span style={NUM_STYLE}>{x.month}</span> },
              { k: 'inflowTotal', t: '水量 m³', w: 105, num: true, r: x => x.inflowTotal == null ? '--' : fmtN(x.inflowTotal, 0) },
              { k: 'waterPassRate', t: '达标率', w: 76, num: true, r: x => x.waterPassRate == null ? '--' : <span style={{ color: rateColor(x.waterPassRate), fontWeight: 600 }}>{fmtN(x.waterPassRate, 1)}%</span> },
              { k: 'statusName', t: '状态', w: 78, r: x => <Tag c={monthStatusColor[x.status] || 'gray'}>{x.statusName}</Tag> },
            ]} />
          </Card>
        </div>
      </div>
    </>}
  </>
}

function MonthlyList({ onSelect }) {
  const [status, setStatus] = useState('')
  const [plantId, setPlantId] = useState('')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/report/ops/monthly/list', { status, plantId, page, size: 20 }), [status, plantId, page])
  const d = st.data
  const exportList = () => {
    if (!d?.list?.length) return
    exportCsv(
      `运行月报台账_第${page}页.csv`,
      ['月份', '厂站', '处理水量(m³)', '电耗(kWh)', '吨水电耗(kWh/m³)', '达标率(%)', '填报人', '提交时间', '状态', '审核人'],
      d.list.map(x => [
        x.month, x.plantName, x.inflowTotal ?? '', x.powerTotal ?? '',
        x.inflowTotal > 0 && x.powerTotal != null ? (x.powerTotal / x.inflowTotal).toFixed(3) : '',
        x.waterPassRate ?? '', x.submitter || '', fmtT(x.submittedAt), x.statusName, x.approver || '',
      ])
    )
  }
  return <>
    <ReportPrintStyle />
    <div className="biz-print-only"><h2 style={{ margin: 0, fontSize: 18 }}>水务生产运行月报台账</h2></div>
    <Card flush title="运行月报台账" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
      <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态"
        options={[{ v: 'draft', n: '草稿' }, { v: 'submitted', n: '待审核' }, { v: 'approved', n: '已审核' }, { v: 'rejected', n: '已退回' }]} />
      {d?.list?.length > 0 && <>
        <Btn sm icon="file" onClick={exportList}>导出 CSV</Btn>
        <Btn sm onClick={() => window.print()}>打印台账</Btn>
      </>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} onRow={x => onSelect(x.plantId, x.month)} empty="暂无运行月报记录" columns={[
          { k: 'month', t: '月份', w: 88, r: x => <span style={NUM_STYLE}>{x.month}</span> },
          { k: 'plantName', t: '厂站', w: 145 },
          { k: 'inflowTotal', t: '处理水量 m³', w: 120, num: true, r: x => x.inflowTotal == null ? '--' : fmtN(x.inflowTotal, 0) },
          { k: 'powerTotal', t: '电耗 kWh', w: 110, num: true, r: x => x.powerTotal == null ? '--' : fmtN(x.powerTotal, 0) },
          { k: 'per', t: '吨水电耗', w: 96, num: true, r: x => { const v = x.inflowTotal > 0 && x.powerTotal != null ? x.powerTotal / x.inflowTotal : null; return v == null ? '--' : <span style={{ color: consColor(v, INDUSTRY_AVG.kwh), fontWeight: 600 }}>{v.toFixed(3)}</span> } },
          { k: 'waterPassRate', t: '达标率', w: 88, num: true, r: x => x.waterPassRate == null ? '--' : <b style={{ color: rateColor(x.waterPassRate) }}>{fmtN(x.waterPassRate, 1)}%</b> },
          { k: 'submitter', t: '填报人', w: 90 },
          { k: 'submittedAt', t: '提交时间', w: 145, r: x => <span style={NUM_STYLE}>{fmtT(x.submittedAt)}</span> },
          { k: 'statusName', t: '状态', w: 86, r: x => <Tag c={monthStatusColor[x.status] || 'gray'}>{x.statusName}</Tag> },
          { k: 'approver', t: '审核人', w: 90 },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
  </>
}
