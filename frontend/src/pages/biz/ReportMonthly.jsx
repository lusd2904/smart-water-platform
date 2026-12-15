// T29-B4：运行月报填报与审核（月度自动聚合 + 补充说明填报 + 审核归档 + 月报列表）
import React, { useEffect, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Field,
  Input, Area, Select, PlantSelect, askText, fmtN, fmtT, thisMonth,
} from './kit'

const monthStatusColor = { draft: 'gray', submitted: 'orange', approved: 'green', rejected: 'red' }
const srcLabel = { measured: '已审核实测聚合', estimated: '含未审核日报暂估', missing: '本月暂无日报实测' }
const srcTag = s => s === 'measured' ? <Tag c="green">实测聚合</Tag> : s === 'estimated' ? <Tag c="orange">暂估汇总</Tag> : <Tag c="gray">缺测</Tag>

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
  const unitPower = inflowNum > 0 && powerNum != null ? (powerNum / inflowNum).toFixed(3) : null

  return <>
    <div className="biz-bar">
      <PlantSelect plants={plants} all={false} value={plantId} onChange={v => setQs({ plantId: v })} />
      <Input type="month" value={month} max={curMonth} onChange={v => v && setQs({ month: v })} />
      <Btn sm onClick={() => setQs({ month: prevYM(month) })}>上个月</Btn>
      <Btn sm disabled={month >= curMonth} onClick={() => setQs({ month: nextYM(month) })}>下个月</Btn>
      <div className="biz-sp" />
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
      <div className="biz-stats">
        <Stat k="日报覆盖 / 已审" v={`${agg?.dailyCount ?? 0} / ${agg?.approvedDaily ?? 0}`} unit="天" sub={srcLabel[agg?.source || 'missing']} />
        <Stat k="月水质达标率" v={agg?.waterPassRate == null ? '缺测' : fmtN(agg.waterPassRate, 1)} unit={agg?.waterPassRate == null ? '' : '%'}
          sub={`化验判定 ${agg?.labSampleCount ?? 0} 项次`} color={agg?.waterPassRate != null && agg.waterPassRate < 95 ? '#dc2626' : undefined} />
        <Stat k="月度电单耗" v={unitPower ?? '--'} unit={unitPower ? 'kWh/m³' : ''} sub="实测电耗 ÷ 处理水量" />
        <Stat k="本月维保 / 维修" v={`${agg?.maintDoneCount ?? 0} / ${agg?.faultCount ?? 0}`} unit="次" sub="维保完成 / 故障维修工单" />
      </div>

      <div className="biz-grid3">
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
          {r.submitter && <div className="biz-muted" style={{ marginTop: 12 }}>填报人：{r.submitter}　提交时间：{fmtT(r.submittedAt)}　数据截止：{fmtT(r.asOf)}</div>}
        </Card>

        <div>
          <Card title="本月聚合口径说明">
            <dl className="biz-desc" style={{ gridTemplateColumns: '1fr', marginBottom: 0 }}>
              <div><dt>数据来源</dt><dd>{srcLabel[agg?.source || 'missing']}</dd></div>
              <div><dt>日报天数</dt><dd>已填 {agg?.dailyCount ?? 0} 天（已审核 {agg?.approvedDaily ?? 0} 天）</dd></div>
              <div><dt>化验样本</dt><dd>{agg?.labSampleCount ?? 0} 项次{agg?.waterPassRate != null ? `，达标率 ${fmtN(agg.waterPassRate, 1)}%` : '（缺测）'}</dd></div>
              <div><dt>维保/维修</dt><dd>维保 {agg?.maintDoneCount ?? 0} 次 · 维修单 {agg?.faultCount ?? 0} 单</dd></div>
            </dl>
          </Card>
          <Card flush title="近 12 个月月报">
            <Table rows={d.recent} onRow={x => setQs({ month: x.month })} empty="暂无历史月报" columns={[
              { k: 'month', t: '月份' },
              { k: 'inflowTotal', t: '水量 m³', num: true, r: x => x.inflowTotal == null ? '--' : fmtN(x.inflowTotal, 0) },
              { k: 'statusName', t: '状态', r: x => <Tag c={monthStatusColor[x.status] || 'gray'}>{x.statusName}</Tag> },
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
  return <Card flush title="运行月报台账" ext={<>
    <PlantSelect value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
    <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态"
      options={[{ v: 'draft', n: '草稿' }, { v: 'submitted', n: '待审核' }, { v: 'approved', n: '已审核' }, { v: 'rejected', n: '已退回' }]} />
  </>}>
    {!d ? <Loading st={st} /> : <>
      <Table rows={d.list} onRow={x => onSelect(x.plantId, x.month)} empty="暂无运行月报记录" columns={[
        { k: 'month', t: '月份' }, { k: 'plantName', t: '厂站' },
        { k: 'inflowTotal', t: '处理水量 m³', num: true, r: x => x.inflowTotal == null ? '--' : fmtN(x.inflowTotal, 0) },
        { k: 'powerTotal', t: '电耗 kWh', num: true, r: x => x.powerTotal == null ? '--' : fmtN(x.powerTotal, 0) },
        { k: 'waterPassRate', t: '达标率', num: true, r: x => x.waterPassRate == null ? '--' : `${fmtN(x.waterPassRate, 1)}%` },
        { k: 'submitter', t: '填报人' }, { k: 'submittedAt', t: '提交时间', r: x => fmtT(x.submittedAt) },
        { k: 'statusName', t: '状态', r: x => <Tag c={monthStatusColor[x.status] || 'gray'}>{x.statusName}</Tag> },
        { k: 'approver', t: '审核人' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}
