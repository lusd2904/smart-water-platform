// T48/T49：变配电电气两票（GB 26860 标准票面打印与倒闸唱票实操台）/ 应急演练五步闭环与暴露问题整改跟踪
import React, { useMemo, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, askText,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer, Check,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar, Steps,
  BizChart, fmtN, today,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const TICKET_TYPES = [
  { v: 'work_first', n: '第一种工作票（停电检修）' },
  { v: 'work_second', n: '第二种工作票（带电/不接触）' },
  { v: 'switch_op', n: '倒闸操作票' },
]
const TICKET_TYPE_META = {
  work_first: ['red', '第一种工作票'],
  work_second: ['blue', '第二种工作票'],
  switch_op: ['purple', '倒闸操作票'],
}
const TICKET_STD_TITLE = {
  work_first: '变配电第一种工作票（GB 26860）',
  work_second: '变配电第二种工作票（GB 26860）',
  switch_op: '变配电倒闸操作票（GB 26860）',
}

const TICKET_STATUS_META = {
  draft: ['gray', '草稿'],
  issued: ['orange', '已签发待许可'],
  permitted: ['blue', '已许可'],
  executing: ['purple', '执行中'],
  closed: ['green', '已终结闭环'],
  cancelled: ['gray', '已作废'],
}

const TICKET_STEP_ITEMS = [
  { n: '草稿签发' },
  { n: '许可验证' },
  { n: '现场执行' },
  { n: '终结归档' },
]

function ticketStepProgress(status) {
  switch (status) {
    case 'draft': return { cur: 0, finished: false }
    case 'issued': return { cur: 1, finished: false }
    case 'permitted':
    case 'executing': return { cur: 2, finished: false }
    case 'closed': return { cur: 4, finished: true }
    default: return { cur: 0, finished: false }
  }
}

const VOLTAGES = ['10kV', '35kV', '0.4kV']

const SCENARIOS = [
  { v: 'flood', n: '防汛排涝' },
  { v: 'power_outage', n: '全厂停电' },
  { v: 'chemical_leak', n: '危化品泄漏' },
  { v: 'water_pollution', n: '原水突发污染' },
  { v: 'pipe_burst', n: '主干管爆管' },
  { v: 'confined_space', n: '有限空间救援' },
]
const SCENARIO_NAME = Object.fromEntries(SCENARIOS.map(x => [x.v, x.n]))

const DRILL_MODES = [
  { v: 'tabletop', n: '桌面推演' },
  { v: 'practical', n: '实战演练' },
  { v: 'blind', n: '无脚本盲演' },
]
const DRILL_MODE_NAME = Object.fromEntries(DRILL_MODES.map(x => [x.v, x.n]))

const DRILL_STAGES = ['planned', 'briefed', 'executed', 'evaluated', 'improved']
const DRILL_STAGE_META = {
  planned: ['gray', '已立项待宣贯'],
  briefed: ['blue', '已宣贯待实战'],
  executed: ['orange', '已执行待评估'],
  evaluated: ['purple', '已评估待整改'],
  improved: ['green', '已改进闭环'],
}
const DRILL_STEP_ITEMS = [
  { n: '计划' },
  { n: '宣贯' },
  { n: '实战' },
  { n: '评估' },
  { n: '改进' },
]

const SEV_OPTS = [
  { v: 'high', n: '高风险' },
  { v: 'medium', n: '中风险' },
  { v: 'low', n: '一般问题' },
]
const SEV_META = {
  high: ['red', '高风险'],
  medium: ['orange', '中风险'],
  low: ['gray', '一般'],
}
const ISSUE_STATUS_META = {
  open: ['orange', '待整改'],
  rectified: ['blue', '待异人复核'],
  verified: ['green', '已闭环'],
}

const PRINT_CSS = `
@media print {
  body * { visibility: hidden !important; }
  .t49-print-sheet, .t49-print-sheet * { visibility: visible !important; }
  .t49-print-sheet {
    position: fixed !important;
    left: 0 !important;
    top: 0 !important;
    width: 100% !important;
    margin: 0 !important;
    padding: 18px !important;
    border: 2px solid #000 !important;
    box-shadow: none !important;
    background: #fff !important;
    color: #000 !important;
    z-index: 99999 !important;
  }
  .t49-no-print { display: none !important; }
}
`

function fmtVal(v, dec = 1) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
}

function parseSteps(raw) {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId != null && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function tagOf(dict, code) {
  const item = dict[code] || ['gray', code || '--']
  return <Tag c={item[0]} dot>{item[1]}</Tag>
}

export default function SafetyTwoTicketsDrillOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('safety.hazard.handle') || can('safety.hazard.accept') || can('safety.permit.approve')
  const canApprove = can('safety.permit.approve') || can('safety.hazard.accept')
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'drills' ? 'drills' : 'two-tickets'
  const rawFocus = Number(qs('id'))
  const focusId = Number.isFinite(rawFocus) && rawFocus > 0 ? rawFocus : null

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-budget-safety/overview', { plantId }), [plantId])
  const d = ov.data

  const ticketChartOpt = useMemo(() => {
    const dist = d?.charts?.ticketDistribution || []
    if (!dist.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center', show: false },
      grid: { left: 48, right: 20, top: 28, bottom: 28 },
      xAxis: { type: 'category', data: dist.map(x => x.name) },
      yAxis: { type: 'value', name: '张', minInterval: 1 },
      series: [{
        name: '票证数量',
        type: 'bar',
        barMaxWidth: 42,
        data: dist.map(x => ({
          value: x.count,
          itemStyle: {
            borderRadius: [4, 4, 0, 0],
            color: x.type === 'work_first' ? '#ef4444' : x.type === 'switch_op' ? '#8b5cf6' : '#1677ff',
          },
        })),
      }],
    }
  }, [d])

  const drillChartOpt = useMemo(() => {
    const items = d?.charts?.drillByScenario || []
    if (!items.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center' },
      grid: { left: 48, right: 48, top: 50, bottom: 38 },
      xAxis: { type: 'category', data: items.map(x => SCENARIO_NAME[x.scenario] || x.scenario), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '场次', minInterval: 1 },
        { type: 'value', name: '均分', min: 0, max: 100 },
      ],
      series: [
        { name: '演练场次', type: 'bar', barMaxWidth: 28, itemStyle: { color: '#0ea5e9', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.count) },
        { name: '平均评估分', type: 'line', yAxisIndex: 1, symbolSize: 8, itemStyle: { color: '#10b981' }, data: items.map(x => x.avgScore) },
      ],
    }
  }, [d])

  const tk = d?.tickets
  const dr = d?.drills
  const closeRateText = dr?.closeRatePct == null ? '--' : fmtN(dr.closeRatePct, 1)
  const avgScoreText = dr?.avgScore == null ? '--' : fmtN(dr.avgScore, 1)

  return <>
    <style>{PRINT_CSS}</style>
    {focusId != null && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位记录 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <FilterBar style={{ marginBottom: 12 }} right={<Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>}>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      <span className="biz-muted" style={{ fontSize: 12 }}>
        GB 26860 强制红线：工作票签发人与负责人严禁同人 · 倒闸操作票须设专责监护人且 ≥2 步 · 演练问题须异人复核关闭
      </span>
    </FilterBar>

    <div className="biz-stats" style={{ marginBottom: 14, gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
      <Stat
        k="在执 / 待许可两票"
        v={tk ? `${tk.activeCount ?? '--'} / ${tk.issuedCount ?? '--'}` : '--'}
        unit="张"
        icon="zap"
        tone={tk?.issuedCount > 0 ? 'orange' : 'blue'}
        sub={tk ? `累计两票 ${tk.total ?? '--'} 张 · 已终结 ${tk.closedCount ?? '--'}` : '--'}
      />
      <Stat
        k="倒闸操作票数量"
        v={tk?.switchOpCount == null ? '--' : tk.switchOpCount}
        unit="张"
        icon="shield"
        tone="purple"
        sub="点击任意行进入唱票复诵打钩台"
      />
      <Stat
        k="演练闭环 / 待整改问题"
        v={closeRateText}
        unit={closeRateText === '--' ? '' : '%'}
        icon="checkSq"
        tone={dr?.openIssues > 0 ? 'orange' : 'green'}
        sub={dr ? `已改进 ${dr.improved ?? '--'}/${dr.total ?? '--'} 场 · 未闭环问题 ${dr.openIssues ?? '--'} 项` : '--'}
      />
      <Stat
        k="演练评估平均得分"
        v={avgScoreText}
        unit={avgScoreText === '--' ? '' : '分'}
        icon="target"
        tone="aqua"
        sub={dr ? `问题闭环率 ${dr.issueCloseRate == null ? '--' : fmtN(dr.issueCloseRate, 1) + '%'}` : '--'}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card icon="zap" title="电气两票类型分布" sub="第一种工作票 / 第二种工作票 / 倒闸操作票">
        <BizChart option={ticketChartOpt} height={240} />
      </Card>
      <Card icon="flag" title="应急演练场景覆盖与得分对比" sub="各专项场景演练频次与平均评估分">
        <BizChart option={drillChartOpt} height={240} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'two-tickets', n: '变配电电气两票与唱票台', icon: 'zap', c: tk?.issuedCount > 0 ? tk.issuedCount : null },
        { k: 'drills', n: '应急演练与问题整改闭环', icon: 'shield', c: dr?.openIssues > 0 ? dr.openIssues : null },
      ]}
    />

    {tab === 'two-tickets' ? (
      <TwoTicketsTab plants={plants} plantId={plantId} canWrite={canWrite} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    ) : (
      <DrillsTab plants={plants} plantId={plantId} canWrite={canWrite} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    )}
  </>
}

// ========================================================================= 1. 变配电电气两票 & GB 26860 票面打印与唱票实操台

function TwoTicketsTab({ plants, plantId, canWrite, canApprove, focusId, onChanged }) {
  const [ticketType, setTicketType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [issueRow, setIssueRow] = useState(null)
  const [permitRow, setPermitRow] = useState(null)
  const [closeRow, setCloseRow] = useState(null)
  const [detailId, setDetailId] = useState(null)
  const [detailTick, setDetailTick] = useState(0)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/two-tickets', { plantId, ticketType, status, kw, page, size: PAGE_SIZE }),
    [plantId, ticketType, status, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const createWo = r => {
    if (!window.confirm(`确定为电气两票 ${r.ticketCode} 联动生成安全/电气检修工单？`)) return
    run(() => biz.post(`/t48-budget-safety/two-tickets/${r.id}/create-wo`, {}), '已联动创建检修工单').then(x => {
      if (x) { st.reload(); setDetailTick(t => t + 1); onChanged() }
    })
  }

  const exportRows = () => {
    if (!rows.length) return
    exportCsv(
      `变配电电气两票台账_第${page}页.csv`,
      ['票号', '厂站', '票种', '变配电站', '电压等级', '工作/操作内容', '签发人', '负责人/操作人', '监护人', '许可人', '接地确认', '关联工单', '状态'],
      rows.map(r => [
        r.ticketCode, r.plantName, TICKET_TYPE_META[r.ticketType]?.[1] || r.ticketType,
        r.substationName, r.voltageLevel, r.workContent, r.issuerName, r.leaderName,
        r.guardianName, r.permitterName, r.groundConfirmed ? '已确认' : '未确认', r.workOrderCode || '', TICKET_STATUS_META[r.status]?.[1] || r.status,
      ])
    )
  }

  return <>
    <Card
      flush
      title="变配电电气“两票”台账"
      sub="点击任意行打开 GB 26860 标准票面预览、打印与倒闸操作票逐项唱票打钩实操台"
      ext={<>
        <Btn sm icon="file" onClick={exportRows} disabled={!rows.length}>导出 CSV</Btn>
        {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建两票</Btn>}
      </>}
    >
      <div style={{ padding: '10px 14px 0' }}>
        <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
          <Select value={ticketType} onChange={v => { setPage(1); setTicketType(v) }} all="全部票种"
            options={Object.entries(TICKET_TYPE_META).map(([v, [, n]]) => ({ v, n }))} />
          <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态"
            options={Object.entries(TICKET_STATUS_META).map(([v, [, n]]) => ({ v, n }))} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="票号/变电站/责任人" />
        </FilterBar>
      </div>
      <Table
        loading={st.loading}
        rows={rows}
        onRow={r => setDetailId(r.id)}
        empty="暂无电气两票记录"
        columns={[
          { k: 'ticketCode', t: '票号 / 票种', w: 170, r: r => <div><div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.ticketCode}</b><FocusBadge id={r.id} focusId={focusId} /></div><div style={{ marginTop: 3 }}>{tagOf(TICKET_TYPE_META, r.ticketType)}</div></div> },
          { k: 'substationName', t: '变配电站 / 电压', w: 155, r: r => <div>{r.substationName}<div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · <b style={NUM_STYLE}>{r.voltageLevel}</b></div></div> },
          { k: 'workContent', t: '作业任务与安全措施', w: 230, r: r => <div><div>{r.workContent}</div><div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{r.safetyMeasures || '未填安全措施'}</div></div> },
          { k: 'people', t: '签发 / 负责 / 监护', w: 150, r: r => <div style={{ fontSize: 12 }}><div>签发：{r.issuerName || '--'}</div><div>负责：{r.leaderName || '--'}</div>{r.guardianName && <div className="biz-muted">监护：{r.guardianName}</div>}</div> },
          {
            k: 'steps', t: '操作步骤 / 接地', w: 130, r: r => {
              if (r.ticketType === 'switch_op') {
                const steps = parseSteps(r.switchStepsJson)
                const doneCnt = steps.filter(x => x.done).length
                return <Tag c={doneCnt === steps.length && steps.length >= 2 ? 'green' : 'purple'}>步骤 {doneCnt}/{steps.length}</Tag>
              }
              return r.ticketType === 'work_first'
                ? (r.groundConfirmed ? <Tag c="green" icon="check">已验电接地</Tag> : <Tag c="orange">待确认接地</Tag>)
                : <span className="biz-muted">带电安全距</span>
            },
          },
          { k: 'status', t: '状态 / 工单', w: 125, r: r => <div>{tagOf(TICKET_STATUS_META, r.status)}{r.workOrderCode && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2, ...NUM_STYLE }}>{r.workOrderCode}</div>}</div> },
          {
            k: 'op', t: '操作', w: 215, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
                <Btn sm icon="clipboard" onClick={() => setDetailId(r.id)}>{r.ticketType === 'switch_op' ? '票面/唱票' : '票面/打印'}</Btn>
                {canApprove && r.status === 'draft' && <Btn sm kind="pri" onClick={() => setIssueRow(r)}>签发</Btn>}
                {canApprove && r.status === 'issued' && <Btn sm kind="pri" onClick={() => setPermitRow(r)}>许可</Btn>}
                {canApprove && (r.status === 'permitted' || r.status === 'executing') && <Btn sm kind="ok" onClick={() => setCloseRow(r)}>终结</Btn>}
                {canWrite && !r.workOrderCode && r.status !== 'cancelled' && <Btn sm onClick={() => createWo(r)}>派工单</Btn>}
              </div>
            ),
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {createOpen && (
      <TicketCreateModal
        plants={plants}
        busy={busy}
        onClose={() => setCreateOpen(false)}
        onSubmit={body => run(() => biz.post('/t48-budget-safety/two-tickets', body), '电气两票草稿已创建').then(x => {
          if (x) { setCreateOpen(false); st.reload(); onChanged() }
        })}
      />
    )}

    {issueRow && (
      <TicketIssueModal
        row={issueRow}
        busy={busy}
        onClose={() => setIssueRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/two-tickets/${issueRow.id}/issue`, body), '电气两票已签发').then(x => {
          if (x) { setIssueRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {permitRow && (
      <TicketPermitModal
        row={permitRow}
        busy={busy}
        onClose={() => setPermitRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/two-tickets/${permitRow.id}/permit`, body), '已办理开工许可').then(x => {
          if (x) { setPermitRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {closeRow && (
      <TicketCloseModal
        row={closeRow}
        busy={busy}
        onClose={() => setCloseRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/two-tickets/${closeRow.id}/close`, body), '电气两票已终结闭环').then(x => {
          if (x) { setCloseRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {detailId != null && (
      <TicketDetailDrawer
        ticketId={detailId}
        reloadTick={detailTick}
        canWrite={canWrite}
        canApprove={canApprove}
        onClose={() => setDetailId(null)}
        onAction={(type, row) => {
          if (type === 'issue') setIssueRow(row)
          if (type === 'permit') setPermitRow(row)
          if (type === 'close') setCloseRow(row)
          if (type === 'wo') createWo(row)
        }}
        onChanged={() => { st.reload(); onChanged() }}
      />
    )}
  </>
}

function TicketDetailDrawer({ ticketId, reloadTick, canWrite, canApprove, onClose, onAction, onChanged }) {
  const det = useLoad(() => biz.get(`/t48-budget-safety/two-tickets/${ticketId}/detail`), [ticketId, reloadTick])
  const [run, busy] = useAct()

  const tk = det.data?.ticket
  const steps = det.data?.switchSteps || []
  const doneSteps = det.data?.doneSteps ?? 0
  const totalSteps = det.data?.totalSteps ?? 0
  const timeline = det.data?.timeline || []
  const wo = det.data?.workOrder
  const isSwitch = tk?.ticketType === 'switch_op'
  const canToggle = isSwitch && canWrite && (tk?.status === 'permitted' || tk?.status === 'executing')
  const prog = ticketStepProgress(tk?.status)
  const stepPct = totalSteps > 0 ? Math.round((doneSteps / totalSteps) * 100) : 0

  const toggleStep = step => {
    run(
      () => biz.post(`/t48-budget-safety/two-tickets/${ticketId}/toggle-step`, {
        seq: step.seq,
        done: !step.done,
      }),
      !step.done ? `第 ${step.seq} 步已完成唱票复诵确认` : `已取消第 ${step.seq} 步确认`
    ).then(x => {
      if (x) { det.reload(); onChanged() }
    })
  }

  return (
    <Drawer
      width={820}
      title={tk ? `GB 26860 标准票面 & 唱票实操台 · ${tk.ticketCode}` : '电气两票详情加载中…'}
      sub={tk ? `${tk.plantName || '--'} · ${tk.substationName} · ${tk.voltageLevel}` : ''}
      onClose={onClose}
      ext={tk && (
        <div className="t49-no-print" style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <Btn sm icon="file" onClick={() => window.print()}>打印标准票面</Btn>
          {canApprove && tk.status === 'draft' && <Btn sm kind="pri" onClick={() => onAction('issue', tk)}>签发</Btn>}
          {canApprove && tk.status === 'issued' && <Btn sm kind="pri" onClick={() => onAction('permit', tk)}>许可</Btn>}
          {canApprove && (tk.status === 'permitted' || tk.status === 'executing') && <Btn sm kind="ok" onClick={() => onAction('close', tk)}>终结</Btn>}
          {canWrite && !tk.workOrderCode && tk.status !== 'cancelled' && <Btn sm onClick={() => onAction('wo', tk)}>派工单</Btn>}
        </div>
      )}
    >
      {det.loading && !tk ? (
        <div className="biz-loading">正在读取 GB 26860 票面与操作步骤…</div>
      ) : tk ? <>
        <div className="t49-no-print" style={{ marginBottom: 14, background: '#f8fafc', padding: '12px 16px', borderRadius: 10, border: '1px solid #e2e8f0' }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
            <b style={{ fontSize: 13 }}>安全红线四步闭环进度</b>
            {tagOf(TICKET_STATUS_META, tk.status)}
          </div>
          <Steps items={TICKET_STEP_ITEMS} cur={prog.cur} finished={prog.finished} />
        </div>

        {/* GB 26860 可打印标准票面 */}
        <div className="t49-print-sheet" style={{ background: '#fff', border: '1.5px solid #1e293b', borderRadius: 6, padding: 16, marginBottom: 14 }}>
          <div style={{ textAlign: 'center', borderBottom: '2px solid #0f172a', paddingBottom: 10, marginBottom: 12 }}>
            <div style={{ fontSize: 18, fontWeight: 700, letterSpacing: 1 }}>
              {TICKET_STD_TITLE[tk.ticketType] || '变配电电气工作/操作票'}
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginTop: 6, color: '#334155', ...NUM_STYLE }}>
              <span>使用单位：{tk.plantName || '--'}</span>
              <span>编号：<b>{tk.ticketCode}</b></span>
              <span>电压等级：<b>{tk.voltageLevel}</b></span>
            </div>
          </div>

          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13, marginBottom: 12 }}>
            <tbody>
              <tr>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', width: '18%', background: '#f8fafc', fontWeight: 600 }}>变配电站</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', width: '32%' }}>{tk.substationName}</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', width: '18%', background: '#f8fafc', fontWeight: 600 }}>关联检修工单</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', width: '32%', ...NUM_STYLE }}>{tk.workOrderCode || '未联动生成'}</td>
              </tr>
              <tr>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', background: '#f8fafc', fontWeight: 600 }}>计划开工时间</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', ...NUM_STYLE }}>{tk.plannedStart || '--'}</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', background: '#f8fafc', fontWeight: 600 }}>计划终结时间</td>
                <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', ...NUM_STYLE }}>{tk.plannedEnd || '--'}</td>
              </tr>
              <tr>
                <td style={{ border: '1px solid #94a3b8', padding: '8px 10px', background: '#f8fafc', fontWeight: 600 }}>
                  {isSwitch ? '操作任务' : '工作任务'}
                </td>
                <td colSpan={3} style={{ border: '1px solid #94a3b8', padding: '8px 10px', lineHeight: 1.6 }}>{tk.workContent}</td>
              </tr>
              <tr>
                <td style={{ border: '1px solid #94a3b8', padding: '8px 10px', background: '#f8fafc', fontWeight: 600 }}>安全措施与接地</td>
                <td colSpan={3} style={{ border: '1px solid #94a3b8', padding: '8px 10px', lineHeight: 1.6 }}>
                  <div>{tk.safetyMeasures || '--'}</div>
                  <div style={{ marginTop: 6, fontSize: 12, display: 'flex', gap: 18, flexWrap: 'wrap' }}>
                    <span>[ {tk.groundConfirmed ? '✓' : ' '} ] 停电范围核实</span>
                    <span>[ {tk.groundConfirmed ? '✓' : ' '} ] 验电无电压</span>
                    <span>[ {tk.groundConfirmed ? '✓' : ' '} ] 装设接地线编号核对</span>
                    <span>[ {tk.groundConfirmed ? '✓' : ' '} ] 悬挂“禁止合闸”标示牌</span>
                  </div>
                </td>
              </tr>
              {isSwitch && (
                <tr>
                  <td style={{ border: '1px solid #94a3b8', padding: '8px 10px', background: '#f8fafc', fontWeight: 600, verticalAlign: 'top' }}>
                    操作项目<br /><span className="biz-muted" style={{ fontSize: 11, fontWeight: 400 }}>({doneSteps}/{totalSteps})</span>
                  </td>
                  <td colSpan={3} style={{ border: '1px solid #94a3b8', padding: 0 }}>
                    <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 12 }}>
                      <thead>
                        <tr style={{ background: '#f1f5f9' }}>
                          <th style={{ borderBottom: '1px solid #cbd5e1', padding: '5px 8px', width: 46, textAlign: 'center' }}>序号</th>
                          <th style={{ borderBottom: '1px solid #cbd5e1', padding: '5px 8px', textAlign: 'left' }}>操作步骤（唱票复诵内容）</th>
                          <th style={{ borderBottom: '1px solid #cbd5e1', padding: '5px 8px', width: 64, textAlign: 'center' }}>执行✓</th>
                          <th style={{ borderBottom: '1px solid #cbd5e1', padding: '5px 8px', width: 165, textAlign: 'left' }}>确认时间/人员</th>
                        </tr>
                      </thead>
                      <tbody>
                        {steps.map(s => (
                          <tr key={s.seq}>
                            <td style={{ borderBottom: '1px solid #e2e8f0', padding: '6px 8px', textAlign: 'center', ...NUM_STYLE }}>{s.seq}</td>
                            <td style={{ borderBottom: '1px solid #e2e8f0', padding: '6px 8px' }}>{s.step}</td>
                            <td style={{ borderBottom: '1px solid #e2e8f0', padding: '6px 8px', textAlign: 'center', fontWeight: 700, color: s.done ? '#059669' : '#94a3b8' }}>
                              {s.done ? '✓' : '□'}
                            </td>
                            <td style={{ borderBottom: '1px solid #e2e8f0', padding: '6px 8px', fontSize: 11, color: '#475569', ...NUM_STYLE }}>
                              {s.done ? `${s.checkedAt || ''} ${s.checkedBy || ''}` : '待唱票确认'}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </td>
                </tr>
              )}
              {tk.closeNote && (
                <tr>
                  <td style={{ border: '1px solid #94a3b8', padding: '7px 10px', background: '#f8fafc', fontWeight: 600 }}>终结说明</td>
                  <td colSpan={3} style={{ border: '1px solid #94a3b8', padding: '7px 10px' }}>{tk.closeNote}</td>
                </tr>
              )}
            </tbody>
          </table>

          {/* 四栏签字区 */}
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 8, borderTop: '1.5px solid #334155', paddingTop: 10, fontSize: 12 }}>
            <div>
              <div className="biz-muted">工作票签发人</div>
              <div style={{ fontWeight: 700, fontSize: 14, marginTop: 2 }}>{tk.issuerName || '________'}</div>
              <div className="biz-muted" style={{ fontSize: 10, ...NUM_STYLE }}>{timeline[1]?.time || '待签发'}</div>
            </div>
            <div>
              <div className="biz-muted">{isSwitch ? '操作人' : '工作负责人'}</div>
              <div style={{ fontWeight: 700, fontSize: 14, marginTop: 2 }}>{tk.leaderName || '________'}</div>
              <div className="biz-muted" style={{ fontSize: 10 }}>（严禁与签发人同人）</div>
            </div>
            <div>
              <div className="biz-muted">专责监护人</div>
              <div style={{ fontWeight: 700, fontSize: 14, marginTop: 2 }}>{tk.guardianName || '________'}</div>
              <div className="biz-muted" style={{ fontSize: 10 }}>{isSwitch ? '（倒闸票必填）' : '现场安全监护'}</div>
            </div>
            <div>
              <div className="biz-muted">工作许可人</div>
              <div style={{ fontWeight: 700, fontSize: 14, marginTop: 2 }}>{tk.permitterName || '________'}</div>
              <div className="biz-muted" style={{ fontSize: 10, ...NUM_STYLE }}>{timeline[2]?.time || '待许可'}</div>
            </div>
          </div>
        </div>

        {/* 倒闸操作票专属交互式唱票打钩实操台 */}
        {isSwitch && (
          <Card
            className="t49-no-print"
            icon="checkSq"
            title="倒闸操作票逐项唱票复诵打钩实操台"
            sub={canToggle ? '勾选即实时落库并记录确认时间与人员；首步勾选后自动推进至「执行中」' : '当前状态为只读（仅已许可或执行中允许现场勾选）'}
            ext={<Tag c={doneSteps === totalSteps && totalSteps >= 2 ? 'green' : 'purple'}>进度 {doneSteps}/{totalSteps} ({stepPct}%)</Tag>}
            style={{ marginBottom: 14 }}
          >
            <div style={{ height: 8, background: '#e2e8f0', borderRadius: 4, overflow: 'hidden', marginBottom: 12 }}>
              <div style={{ width: `${stepPct}%`, height: '100%', background: stepPct === 100 ? '#10b981' : '#7c3aed', transition: 'width .2s ease' }} />
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {steps.map(s => (
                <div key={s.seq} style={{
                  display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12,
                  padding: '10px 12px', borderRadius: 8,
                  background: s.done ? '#ecfdf5' : '#f8fafc',
                  border: `1px solid ${s.done ? '#a7f3d0' : '#e2e8f0'}`,
                }}>
                  <Check checked={s.done} disabled={!canToggle || busy} onChange={() => toggleStep(s)}>
                    <span style={{ fontWeight: 600, ...NUM_STYLE }}>第 {s.seq} 步：</span>
                    <span style={{ color: s.done ? '#065f46' : '#0f172a' }}>{s.step}</span>
                  </Check>
                  <div style={{ fontSize: 11, textAlign: 'right', flexShrink: 0, ...NUM_STYLE }}>
                    {s.done ? (
                      <>
                        <div style={{ color: '#059669', fontWeight: 600 }}>已复诵确认</div>
                        <div className="biz-muted">{s.checkedAt || '--'}</div>
                        <div className="biz-muted">{s.checkedBy || '--'}</div>
                      </>
                    ) : (
                      <Tag c="gray">待唱票执行</Tag>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </Card>
        )}

        <div className="t49-no-print biz-grid2">
          <Card icon="clock" title="票证流转时间线">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {timeline.map((item, idx) => (
                <div key={idx} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12, padding: '5px 8px', borderRadius: 6, background: item.done ? '#f0fdf4' : '#f8fafc' }}>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                    <BizIcon n={item.done ? 'checkCircle' : 'clock'} s={14} c={item.done ? '#059669' : '#94a3b8'} />
                    <b>{item.label}</b>
                    <span className="biz-muted">{item.actor || '--'}</span>
                  </span>
                  <span className="biz-muted" style={NUM_STYLE}>{item.time || (item.done ? '已推进' : '待流转')}</span>
                </div>
              ))}
            </div>
          </Card>
          <Card icon="wrench" title="联动检修工单信息">
            {wo ? (
              <div style={{ fontSize: 12, display: 'flex', flexDirection: 'column', gap: 6 }}>
                <div>工单编号：<b style={NUM_STYLE}>{wo.code}</b></div>
                <div>工单标题：<b>{wo.title}</b></div>
                <div>类型/状态：<Tag c="blue">{wo.type}</Tag> <Tag c="gray">{wo.status}</Tag></div>
                <div className="biz-muted">发起人：{wo.creator || '--'}</div>
              </div>
            ) : (
              <div className="biz-muted" style={{ fontSize: 12 }}>暂未关联维修工单，可在操作栏点击「派工单」一键联动创建。</div>
            )}
          </Card>
        </div>
      </> : <div className="biz-alert biz-err">{det.error || '未能加载电气两票详情'}</div>}
    </Drawer>
  )
}

function TicketCreateModal({ plants, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    ticketType: 'work_first',
    substationName: '',
    voltageLevel: '10kV',
    workContent: '',
    safetyMeasures: '',
    issuerName: '',
    leaderName: '',
    guardianName: '',
    plannedStart: today() + ' 08:30',
    plannedEnd: today() + ' 16:30',
  })
  const [stepsText, setStepsText] = useState('核对开关柜运行方式及保护定值\n断开断路器并确认分闸位置\n将断路器小车摇至试验位置\n验电无电压后装设接地线并挂牌')
  const samePerson = f.issuerName.trim() !== '' && f.issuerName.trim() === f.leaderName.trim()
  const sameGuard = f.ticketType === 'switch_op' && f.guardianName.trim() !== '' && f.guardianName.trim() === f.leaderName.trim()

  const save = () => {
    if (!f.substationName.trim() || !f.workContent.trim() || !f.leaderName.trim()) {
      return window.alert('请填写变配电站、工作任务及负责人/操作人')
    }
    const lines = stepsText.split('\n').map(s => s.trim()).filter(Boolean)
    if (f.ticketType === 'switch_op') {
      if (!f.guardianName.trim()) return window.alert('倒闸操作票必须指定专责监护人')
      if (sameGuard) return window.alert('倒闸操作票中操作人与专责监护人严禁为同一人')
      if (lines.length < 2) return window.alert('倒闸操作票至少须包含 2 条有效操作步骤（每行一条）')
    }
    const switchStepsJson = f.ticketType === 'switch_op'
      ? JSON.stringify(lines.map((step, i) => ({ seq: i + 1, step, done: false })))
      : '[]'
    onSubmit({
      ...f,
      plantId: Number(f.plantId),
      switchStepsJson,
    })
  }

  return <Modal width={660} title="新建变配电电气两票" onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>创建草稿</Btn>
  </>}>
    {samePerson && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>⚠ 签发人与工作负责人不得为同一人（签发阶段将被 GB 26860 门禁拦截）</div>}
    {sameGuard && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>⚠ 倒闸操作票中操作人与专责监护人严禁为同一人</div>}
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="票种类型" req><Select value={f.ticketType} onChange={v => setF(x => ({ ...x, ticketType: v }))} options={TICKET_TYPES} /></Field>
      <Field label="变配电站名称" req><Input value={f.substationName} onChange={v => setF(x => ({ ...x, substationName: v }))} placeholder="如：10kV 总配电室" /></Field>
      <Field label="电压等级" req><Select value={f.voltageLevel} onChange={v => setF(x => ({ ...x, voltageLevel: v }))} options={VOLTAGES} /></Field>
      <Field label="工作任务 / 操作内容" req full><Area value={f.workContent} onChange={v => setF(x => ({ ...x, workContent: v }))} /></Field>
      <Field label="安全措施与停电验电接地要求" full><Area value={f.safetyMeasures} onChange={v => setF(x => ({ ...x, safetyMeasures: v }))} /></Field>
      <Field label="签发人 / 审核人"><Input value={f.issuerName} onChange={v => setF(x => ({ ...x, issuerName: v }))} placeholder="如：周明辉" /></Field>
      <Field label="工作负责人 / 操作人" req><Input value={f.leaderName} onChange={v => setF(x => ({ ...x, leaderName: v }))} placeholder="严禁与签发人同人" /></Field>
      <Field label="专责监护人" req={f.ticketType === 'switch_op'}><Input value={f.guardianName} onChange={v => setF(x => ({ ...x, guardianName: v }))} placeholder="倒闸操作票必填" /></Field>
      <Field label="计划开始时间"><Input value={f.plannedStart} onChange={v => setF(x => ({ ...x, plannedStart: v }))} /></Field>
      {f.ticketType === 'switch_op' && (
        <Field label="倒闸操作步骤（每行一步，至少 2 步）" req full>
          <Area rows={4} value={stepsText} onChange={setStepsText} />
        </Field>
      )}
    </div>
  </Modal>
}

function TicketIssueModal({ row, busy, onClose, onSubmit }) {
  const [issuerName, setIssuerName] = useState(row.issuerName || '')
  const [leaderName, setLeaderName] = useState(row.leaderName || '')
  const [guardianName, setGuardianName] = useState(row.guardianName || '')
  const [safetyMeasures, setSafetyMeasures] = useState(row.safetyMeasures || '')
  const same = issuerName.trim() !== '' && issuerName.trim() === leaderName.trim()

  const save = () => {
    if (!issuerName.trim() || !leaderName.trim()) return window.alert('签发人与负责人不能为空')
    if (same) return window.alert('违反 GB 26860：签发人与工作负责人严禁为同一人！')
    if (!safetyMeasures.trim()) return window.alert('请填写完整安全措施')
    onSubmit({
      issuerName: issuerName.trim(),
      leaderName: leaderName.trim(),
      guardianName: guardianName.trim(),
      safetyMeasures: safetyMeasures.trim(),
    })
  }
  return <Modal title={`签发电气两票 · ${row.ticketCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} disabled={same} onClick={save}>确认签发</Btn>
  </>}>
    {same && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>签发人与工作负责人不可为同一人，请调整后签发。</div>}
    <div className="biz-form biz-two">
      <Field label="签发人" req><Input value={issuerName} onChange={setIssuerName} /></Field>
      <Field label="工作负责人/操作人" req><Input value={leaderName} onChange={setLeaderName} /></Field>
      <Field label="专责监护人" req={row.ticketType === 'switch_op'}><Input value={guardianName} onChange={setGuardianName} /></Field>
      <Field label="安全措施与验电/接地要求" req full><Area value={safetyMeasures} onChange={setSafetyMeasures} /></Field>
    </div>
  </Modal>
}

function TicketPermitModal({ row, busy, onClose, onSubmit }) {
  const [permitterName, setPermitterName] = useState(row.permitterName || '')
  const [groundConfirmed, setGroundConfirmed] = useState(!!row.groundConfirmed)
  const needGround = row.ticketType === 'work_first'

  const save = () => {
    if (!permitterName.trim()) return window.alert('请填写工作许可人姓名')
    if (needGround && !groundConfirmed) return window.alert('第一种工作票许可前必须确认停电、验电、接地措施已全部落实！')
    onSubmit({ permitterName: permitterName.trim(), groundConfirmed })
  }
  return <Modal title={`办理开工许可 · ${row.ticketCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>确认许可开工</Btn>
  </>}>
    <div className="biz-form">
      <Field label="工作许可人" req><Input value={permitterName} onChange={setPermitterName} placeholder="如：林晓峰" /></Field>
      <Field label="现场安全措施确认" req={needGround}>
        <Check checked={groundConfirmed} onChange={setGroundConfirmed}>
          已确认停电范围准确、验电无电压、装设接地线编号核对无误且已悬挂“禁止合闸，有人工作”标示牌
        </Check>
      </Field>
    </div>
  </Modal>
}

function TicketCloseModal({ row, busy, onClose, onSubmit }) {
  const [closeNote, setCloseNote] = useState('')
  const [steps, setSteps] = useState(() => parseSteps(row.switchStepsJson))
  const isSwitch = row.ticketType === 'switch_op'
  const allDone = !isSwitch || (steps.length >= 2 && steps.every(s => s.done))

  const toggle = idx => {
    setSteps(prev => prev.map((st, i) => i === idx ? { ...st, done: !st.done } : st))
  }

  const save = () => {
    if (!closeNote.trim()) return window.alert('请填写终结关闭说明')
    if (!allDone) return window.alert('倒闸操作票尚有未勾选确认的步骤，禁止终结关闭')
    onSubmit({
      closeNote: closeNote.trim(),
      switchStepsJson: isSwitch ? JSON.stringify(steps) : '',
    })
  }

  return <Modal title={`终结关闭电气两票 · ${row.ticketCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="ok" loading={busy} onClick={save}>确认终结闭环</Btn>
  </>}>
    {isSwitch && (
      <div style={{ marginBottom: 12 }}>
        <div style={{ fontWeight: 600, marginBottom: 6 }}>倒闸操作票步骤勾选确认（需全部完成）</div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6, background: '#f8fafc', padding: 10, borderRadius: 6, border: '1px solid #e2e8f0' }}>
          {steps.map((s, idx) => (
            <Check key={idx} checked={s.done} onChange={() => toggle(idx)}>
              <span style={NUM_STYLE}>第 {s.seq} 步：</span>{s.step}
            </Check>
          ))}
        </div>
      </div>
    )}
    <Field label="终结关闭说明（拆接地线、恢复送电、现场清理情况）" req>
      <Area value={closeNote} onChange={setCloseNote} placeholder="必填：核验现场无遗留工具及人员，接地线已全部拆除" />
    </Field>
  </Modal>
}

// ========================================================================= 2. 应急演练五步闭环与暴露问题整改跟踪

function DrillsTab({ plants, plantId, canWrite, canApprove, focusId, onChanged }) {
  const [scenario, setScenario] = useState('')
  const [stage, setStage] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [advRow, setAdvRow] = useState(null)
  const [detailId, setDetailId] = useState(null)
  const [detailTick, setDetailTick] = useState(0)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/drills', { plantId, scenario, stage, kw, page, size: PAGE_SIZE }),
    [plantId, scenario, stage, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const exportRows = () => {
    if (!rows.length) return
    exportCsv(
      `应急预案演练台账_第${page}页.csv`,
      ['演练编号', '厂站', '演练方案', '场景', '模式', '计划日期', '实际日期', '总指挥', '参演人数', '阶段', '响应耗时(分钟)', '评估分', '暴露问题', '改进措施', '复核说明'],
      rows.map(r => [
        r.drillCode, r.plantName, r.planTitle, SCENARIO_NAME[r.scenario] || r.scenario,
        DRILL_MODE_NAME[r.drillMode] || r.drillMode, r.plannedDate, r.actualDate || '',
        r.commanderName, r.participantCount, DRILL_STAGE_META[r.stage]?.[1] || r.stage,
        r.responseMinutes, r.score > 0 ? r.score : '', r.issuesFound || '', r.improveActions || '', r.verifyNote || '',
      ])
    )
  }

  return <>
    <Card
      flush
      title="应急预案演练五步闭环台账"
      sub="计划 → 宣贯 → 实战 → 评估 → 改进 · 点击任意行打开暴露问题整改子表与评估报告打印抽屉"
      ext={<>
        <Btn sm icon="file" onClick={exportRows} disabled={!rows.length}>导出 CSV</Btn>
        {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建演练计划</Btn>}
      </>}
    >
      <div style={{ padding: '10px 14px 0' }}>
        <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
          <Select value={scenario} onChange={v => { setPage(1); setScenario(v) }} all="全部场景" options={SCENARIOS} />
          <Select value={stage} onChange={v => { setPage(1); setStage(v) }} all="全部阶段"
            options={Object.entries(DRILL_STAGE_META).map(([v, [, n]]) => ({ v, n }))} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="编号/标题/总指挥" />
        </FilterBar>
      </div>
      <Table
        loading={st.loading}
        rows={rows}
        onRow={r => setDetailId(r.id)}
        empty="暂无应急演练记录"
        columns={[
          { k: 'drillCode', t: '演练编号', w: 130, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.drillCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'planTitle', t: '方案标题 / 场景', w: 230, r: r => <div><b>{r.planTitle}</b><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · {SCENARIO_NAME[r.scenario] || r.scenario} · {DRILL_MODE_NAME[r.drillMode] || r.drillMode}</div></div> },
          { k: 'plannedDate', t: '计划 / 实际日期', w: 120, r: r => <span style={NUM_STYLE}>{r.plannedDate}<div className="biz-muted" style={{ fontSize: 11 }}>{r.actualDate || '待执行'}</div></span> },
          { k: 'commanderName', t: '指挥 / 人数', w: 105, r: r => <span>{r.commanderName}<div className="biz-muted" style={{ fontSize: 11 }}>{r.participantCount} 人</div></span> },
          {
            k: 'stage', t: '五步闭环进度', w: 145, r: r => (
              <div>
                {tagOf(DRILL_STAGE_META, r.stage)}
                <div className="biz-muted" style={{ fontSize: 11, marginTop: 2, ...NUM_STYLE }}>
                  响应：{r.responseMinutes > 0 ? `${fmtVal(r.responseMinutes)} 分钟` : '--'}
                </div>
              </div>
            ),
          },
          { k: 'score', t: '评估分', w: 78, num: true, r: r => r.score > 0 ? <b style={{ color: r.score >= 85 ? '#059669' : r.score >= 70 ? '#d97706' : '#dc2626' }}>{fmtVal(r.score, 0)}</b> : '--' },
          { k: 'issuesFound', t: '问题 / 整改措施', w: 195, r: r => <span className="biz-muted" style={{ fontSize: 12 }}>{r.improveActions || r.issuesFound || '--'}</span> },
          {
            k: 'op', t: '操作', w: 190, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                <Btn sm icon="clipboard" onClick={() => setDetailId(r.id)}>整改/报告</Btn>
                {canWrite && r.stage !== 'improved' && <Btn sm kind="pri" onClick={() => setAdvRow(r)}>推进阶段</Btn>}
              </div>
            ),
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {createOpen && (
      <DrillCreateModal
        plants={plants}
        busy={busy}
        onClose={() => setCreateOpen(false)}
        onSubmit={body => run(() => biz.post('/t48-budget-safety/drills', body), '应急演练计划已创建').then(x => {
          if (x) { setCreateOpen(false); st.reload(); onChanged() }
        })}
      />
    )}

    {advRow && (
      <DrillAdvanceModal
        row={advRow}
        busy={busy}
        onClose={() => setAdvRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/drills/${advRow.id}/advance`, body), '演练阶段已推进').then(x => {
          if (x) { setAdvRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {detailId != null && (
      <DrillDetailDrawer
        drillId={detailId}
        reloadTick={detailTick}
        canWrite={canWrite}
        canApprove={canApprove}
        onClose={() => setDetailId(null)}
        onAdvance={dr => setAdvRow(dr)}
        onChanged={() => { st.reload(); onChanged() }}
      />
    )}
  </>
}

function DrillDetailDrawer({ drillId, reloadTick, canWrite, canApprove, onClose, onAdvance, onChanged }) {
  const det = useLoad(() => biz.get(`/t48-budget-safety/drills/${drillId}/detail`), [drillId, reloadTick])
  const [run, busy] = useAct()
  const [showAdd, setShowAdd] = useState(false)
  const [form, setForm] = useState({
    issueDesc: '',
    severity: 'medium',
    ownerDept: '设备运行部',
    ownerName: '',
    dueDate: today(),
    rectifyAction: '',
  })

  const dr = det.data?.drill
  const issues = det.data?.issues || []
  const ist = det.data?.issueStats
  const curIdx = dr ? DRILL_STAGES.indexOf(dr.stage) : 0

  const submitIssue = () => {
    if (!form.issueDesc.trim() || !form.ownerName.trim()) return window.alert('请填写暴露问题描述与整改责任人')
    run(
      () => biz.post('/t48-budget-safety/drill-issues', {
        drillId,
        issueDesc: form.issueDesc.trim(),
        severity: form.severity,
        ownerDept: form.ownerDept.trim(),
        ownerName: form.ownerName.trim(),
        dueDate: form.dueDate,
        rectifyAction: form.rectifyAction.trim(),
      }),
      '演练暴露问题已登记入跟踪台账'
    ).then(x => {
      if (x) {
        setShowAdd(false)
        setForm({ issueDesc: '', severity: 'medium', ownerDept: '设备运行部', ownerName: '', dueDate: today(), rectifyAction: '' })
        det.reload()
        onChanged()
      }
    })
  }

  const doRectify = async item => {
    const action = await askText(`登记问题整改措施 · ${item.issueCode}`, {
      required: true,
      placeholder: '必填：请填写已完成的具体整改措施',
      okText: '提交整改待复核',
    })
    if (!action) return
    run(
      () => biz.post(`/t48-budget-safety/drill-issues/${item.id}/verify`, {
        action: 'rectify',
        rectifyAction: action,
      }),
      '已登记整改措施，等待异人复核闭环'
    ).then(x => {
      if (x) { det.reload(); onChanged() }
    })
  }

  const doVerify = async item => {
    const vNote = await askText(`异人复核关闭 · ${item.issueCode}（责任人：${item.ownerName}）`, {
      required: true,
      placeholder: '必填：现场复核验证结论（严禁责任人自核）',
      okText: '确认复核闭环',
    })
    if (!vNote) return
    run(
      () => biz.post(`/t48-budget-safety/drill-issues/${item.id}/verify`, {
        action: 'verify',
        rectifyAction: item.rectifyAction,
        verifyNote: vNote,
      }),
      '已完成异人复核并闭环关闭'
    ).then(x => {
      if (x) { det.reload(); onChanged() }
    })
  }

  return (
    <Drawer
      width={800}
      title={dr ? `应急演练评估报告 & 问题整改闭环 · ${dr.drillCode}` : '演练详情加载中…'}
      sub={dr ? `${dr.plantName || '--'} · ${SCENARIO_NAME[dr.scenario] || dr.scenario} · ${DRILL_MODE_NAME[dr.drillMode] || dr.drillMode}` : ''}
      onClose={onClose}
      ext={dr && (
        <div className="t49-no-print" style={{ display: 'flex', gap: 6 }}>
          <Btn sm icon="file" onClick={() => window.print()}>打印评估报告</Btn>
          {canWrite && dr.stage !== 'improved' && <Btn sm kind="pri" onClick={() => onAdvance(dr)}>推进阶段</Btn>}
        </div>
      )}
    >
      {det.loading && !dr ? (
        <div className="biz-loading">正在加载演练评估报告与暴露问题整改子表…</div>
      ) : dr ? <>
        <div className="t49-no-print" style={{ marginBottom: 14, background: '#f8fafc', padding: '12px 16px', borderRadius: 10, border: '1px solid #e2e8f0' }}>
          <Steps items={DRILL_STEP_ITEMS} cur={curIdx} finished={dr.stage === 'improved'} />
        </div>

        {/* 可打印应急演练评估报告 */}
        <div className="t49-print-sheet" style={{ background: '#fff', border: '1.5px solid #334155', borderRadius: 8, padding: 16, marginBottom: 14 }}>
          <div style={{ textAlign: 'center', borderBottom: '2px solid #0f172a', paddingBottom: 10, marginBottom: 12 }}>
            <div style={{ fontSize: 17, fontWeight: 700 }}>应急预案演练综合评估报告</div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginTop: 6, color: '#334155', ...NUM_STYLE }}>
              <span>厂站：{dr.plantName || '--'}</span>
              <span>编号：<b>{dr.drillCode}</b></span>
              <span>阶段：<b>{DRILL_STAGE_META[dr.stage]?.[1] || dr.stage}</b></span>
            </div>
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginBottom: 12 }}>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '8px 10px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>参演人数</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700 }}>{dr.participantCount} 人</div>
            </div>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '8px 10px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>应急响应耗时</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#0ea5e9' }}>{dr.responseMinutes > 0 ? `${fmtVal(dr.responseMinutes)} 分钟` : '--'}</div>
            </div>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '8px 10px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>演练评估得分</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: dr.score >= 85 ? '#059669' : dr.score > 0 ? '#d97706' : '#64748b' }}>{dr.score > 0 ? `${fmtVal(dr.score, 0)} 分` : '--'}</div>
            </div>
            <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '8px 10px' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>问题闭环率</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: ist?.closeRatePct === 100 ? '#059669' : '#d97706' }}>
                {ist?.closeRatePct == null ? '--' : `${fmtVal(ist.closeRatePct, 1)}%`}
              </div>
            </div>
          </div>

          <div style={{ fontSize: 12, display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, marginBottom: 10 }}>
            <div><b>演练方案：</b>{dr.planTitle}</div>
            <div><b>总指挥 / 评估人：</b>{dr.commanderName || '--'} / {dr.evaluatorName || '--'}</div>
            <div><b>计划日期：</b><span style={NUM_STYLE}>{dr.plannedDate || '--'}</span></div>
            <div><b>实际日期：</b><span style={NUM_STYLE}>{dr.actualDate || '待执行'}</span></div>
          </div>
          <div style={{ fontSize: 12, borderTop: '1px solid #e2e8f0', paddingTop: 8, display: 'flex', flexDirection: 'column', gap: 6 }}>
            <div><b>暴露问题汇总：</b>{dr.issuesFound || '暂未录入'}</div>
            <div><b>总体改进措施：</b>{dr.improveActions || '暂未录入'}</div>
            <div><b>复核验收结论：</b>{dr.verifyNote || '待复核归档'}</div>
          </div>
        </div>

        <Card
          flush
          icon="alert"
          title={`暴露问题整改跟踪子表 (${issues.length} 项)`}
          sub={ist ? `待整改 ${ist.open} · 待复核 ${ist.rectified} · 已闭环 ${ist.verified}` : ''}
          ext={canWrite && (
            <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(s => !s)}>
              {showAdd ? '收起表单' : '新增暴露问题'}
            </Btn>
          )}
        >
          {showAdd && (
            <div style={{ padding: 14, borderBottom: '1px solid #e2e8f0', background: '#f8fafc' }}>
              <div className="biz-form biz-two">
                <Field label="问题描述" req full><Area rows={2} value={form.issueDesc} onChange={v => setForm(x => ({ ...x, issueDesc: v }))} placeholder="必填：具体描述现场暴露的短板或隐患" /></Field>
                <Field label="风险等级" req><Select value={form.severity} onChange={v => setForm(x => ({ ...x, severity: v }))} options={SEV_OPTS} /></Field>
                <Field label="整改期限" req><Input type="date" value={form.dueDate} onChange={v => setForm(x => ({ ...x, dueDate: v }))} /></Field>
                <Field label="责任部门"><Input value={form.ownerDept} onChange={v => setForm(x => ({ ...x, ownerDept: v }))} /></Field>
                <Field label="整改责任人" req><Input value={form.ownerName} onChange={v => setForm(x => ({ ...x, ownerName: v }))} placeholder="复核人严禁与责任人同人" /></Field>
                <Field label="初始整改措施（选填）" full><Input value={form.rectifyAction} onChange={v => setForm(x => ({ ...x, rectifyAction: v }))} /></Field>
              </div>
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 10 }}>
                <Btn onClick={() => setShowAdd(false)}>取消</Btn>
                <Btn kind="pri" loading={busy} onClick={submitIssue}>确认新增</Btn>
              </div>
            </div>
          )}

          <Table
            rows={issues}
            empty="暂无演练暴露问题，可点击右上角「新增暴露问题」"
            columns={[
              { k: 'issueCode', t: '问题编号', w: 120, r: it => <div><b style={NUM_STYLE}>{it.issueCode}</b><div style={{ marginTop: 2 }}>{tagOf(SEV_META, it.severity)}</div></div> },
              { k: 'issueDesc', t: '问题描述 / 整改措施', w: 230, r: it => <div><div style={{ fontSize: 12 }}>{it.issueDesc}</div>{it.rectifyAction && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>整改：{it.rectifyAction}</div>}</div> },
              { k: 'ownerName', t: '责任 / 期限', w: 115, r: it => <div style={{ fontSize: 12 }}><div>{it.ownerName}</div><div className="biz-muted" style={{ fontSize: 11 }}>{it.ownerDept || '--'} · {it.dueDate}</div></div> },
              { k: 'issueStatus', t: '状态 / 复核', w: 130, r: it => <div>{tagOf(ISSUE_STATUS_META, it.issueStatus)}{it.verifyNote && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{it.verifierName}：{it.verifyNote}</div>}</div> },
              {
                k: 'op', t: '操作', w: 135, fixed: 'right', r: it => it.issueStatus === 'verified' ? (
                  <span className="biz-muted" style={{ fontSize: 12 }}>已闭环</span>
                ) : (
                  <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                    {canWrite && <Btn sm onClick={() => doRectify(it)}>整改</Btn>}
                    {canApprove && it.rectifyAction && <Btn sm kind="ok" onClick={() => doVerify(it)}>复核关闭</Btn>}
                  </div>
                ),
              },
            ]}
          />
        </Card>
      </> : <div className="biz-alert biz-err">{det.error || '未能加载应急演练详情'}</div>}
    </Drawer>
  )
}

function DrillCreateModal({ plants, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    planTitle: '',
    scenario: 'flood',
    drillMode: 'practical',
    plannedDate: today(),
    commanderName: '',
    participantCount: '15',
  })
  const save = () => {
    const cnt = Number(f.participantCount)
    if (!f.planTitle.trim() || !f.commanderName.trim()) return window.alert('请填写方案标题与总指挥')
    if (!Number.isFinite(cnt) || cnt <= 0) return window.alert('参演人数必须大于 0')
    onSubmit({
      plantId: Number(f.plantId),
      planTitle: f.planTitle.trim(),
      scenario: f.scenario,
      drillMode: f.drillMode,
      plannedDate: f.plannedDate,
      commanderName: f.commanderName.trim(),
      participantCount: Math.floor(cnt),
    })
  }
  return <Modal title="新建应急预案演练计划" onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>确认立项</Btn>
  </>}>
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="计划演练日期" req><Input type="date" value={f.plannedDate} onChange={v => setF(x => ({ ...x, plannedDate: v }))} /></Field>
      <Field label="演练方案标题" req full><Input value={f.planTitle} onChange={v => setF(x => ({ ...x, planTitle: v }))} /></Field>
      <Field label="演练场景" req><Select value={f.scenario} onChange={v => setF(x => ({ ...x, scenario: v }))} options={SCENARIOS} /></Field>
      <Field label="演练模式" req><Select value={f.drillMode} onChange={v => setF(x => ({ ...x, drillMode: v }))} options={DRILL_MODES} /></Field>
      <Field label="总指挥" req><Input value={f.commanderName} onChange={v => setF(x => ({ ...x, commanderName: v }))} /></Field>
      <Field label="参演人数" req><Input type="number" min="1" value={f.participantCount} onChange={v => setF(x => ({ ...x, participantCount: v }))} /></Field>
    </div>
  </Modal>
}

function DrillAdvanceModal({ row, busy, onClose, onSubmit }) {
  const curIdx = DRILL_STAGES.indexOf(row.stage)
  const nextStage = DRILL_STAGES[curIdx + 1]
  const [actualDate, setActualDate] = useState(row.actualDate || today())
  const [responseMinutes, setResponseMinutes] = useState(row.responseMinutes > 0 ? String(row.responseMinutes) : '')
  const [score, setScore] = useState(row.score > 0 ? String(row.score) : '')
  const [issuesFound, setIssuesFound] = useState(row.issuesFound || '')
  const [improveActions, setImproveActions] = useState(row.improveActions || '')
  const [evaluatorName, setEvaluatorName] = useState(row.evaluatorName || '')
  const [verifyNote, setVerifyNote] = useState(row.verifyNote || '')

  const save = () => {
    const body = { targetStage: nextStage }
    if (nextStage === 'executed') {
      body.actualDate = actualDate
      if (responseMinutes.trim() !== '') {
        const rm = Number(responseMinutes)
        if (!Number.isFinite(rm) || rm < 0) return window.alert('响应耗时不得为负数')
        body.responseMinutes = rm
      }
    }
    if (nextStage === 'evaluated') {
      const sc = Number(score)
      if (!Number.isFinite(sc) || sc < 1 || sc > 100) return window.alert('请填写 1~100 之间的评估总分')
      if (!issuesFound.trim()) return window.alert('进入评估阶段必须填写暴露问题清单')
      body.score = sc
      body.issuesFound = issuesFound.trim()
      body.evaluatorName = evaluatorName.trim()
    }
    if (nextStage === 'improved') {
      if (!improveActions.trim() || !verifyNote.trim()) return window.alert('必须填写整改改进措施与复核验证说明')
      body.improveActions = improveActions.trim()
      body.verifyNote = verifyNote.trim()
    }
    onSubmit(body)
  }

  return <Modal title={`推进演练闭环 · ${row.drillCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>推进至「{DRILL_STAGE_META[nextStage]?.[1] || nextStage}」</Btn>
  </>}>
    <div style={{ marginBottom: 14 }}>
      <Steps items={DRILL_STEP_ITEMS} cur={curIdx + 1} finished={false} />
    </div>
    <div className="biz-form">
      {nextStage === 'briefed' && (
        <div className="biz-alert">确认已完成演练方案宣贯、参演人员交底与应急物资清点，进入待实战阶段。</div>
      )}
      {nextStage === 'executed' && <>
        <Field label="实际演练日期" req><Input type="date" value={actualDate} onChange={setActualDate} /></Field>
        <Field label="实际应急响应耗时(分钟)"><Input type="number" step="0.1" value={responseMinutes} onChange={setResponseMinutes} /></Field>
      </>}
      {nextStage === 'evaluated' && <>
        <Field label="评估总分 (1~100)" req><Input type="number" min="1" max="100" value={score} onChange={setScore} /></Field>
        <Field label="评估人"><Input value={evaluatorName} onChange={setEvaluatorName} placeholder="如：安全生产部-黄芳" /></Field>
        <Field label="暴露问题清单" req><Area value={issuesFound} onChange={setIssuesFound} placeholder="必填：记录响应短板、物资缺口或配合盲点" /></Field>
      </>}
      {nextStage === 'improved' && <>
        <Field label="整改改进措施" req><Area value={improveActions} onChange={setImproveActions} placeholder="必填：逐项对应暴露问题落实整改措施" /></Field>
        <Field label="复核验证说明" req><Area value={verifyNote} onChange={setVerifyNote} placeholder="必填：现场复核验收结果及闭环结论" /></Field>
      </>}
    </div>
  </Modal>
}
