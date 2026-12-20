// T48-06：变配电电气两票（工作票 + 倒闸操作票，GB 26860）/ 应急演练五步闭环评估
import React, { useMemo, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Check,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar, Steps,
  BizChart, fmtN, fmtT, today,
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

const TICKET_STATUS_META = {
  draft: ['gray', '草稿'],
  issued: ['orange', '已签发待许可'],
  permitted: ['blue', '已许可'],
  executing: ['purple', '执行中'],
  closed: ['green', '已终结闭环'],
  cancelled: ['gray', '已作废'],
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
      grid: { left: 45, right: 18, top: 24, bottom: 28 },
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
      grid: { left: 48, right: 48, top: 50, bottom: 36 },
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
        GB 26860 强制红线：工作票签发人与负责人严禁同人 · 倒闸操作票须设专责监护人且 ≥2 步 · 演练五步禁跳步
      </span>
    </FilterBar>

    <div className="biz-stats" style={{ marginBottom: 14, gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
      <Stat
        k="在执 / 待许可两票"
        v={tk ? `${tk.activeCount ?? 0} / ${tk.issuedCount ?? 0}` : '--'}
        unit="张"
        icon="zap"
        tone={tk?.issuedCount > 0 ? 'orange' : 'blue'}
        sub={tk ? `累计两票 ${tk.total ?? 0} 张 · 已终结 ${tk.closedCount ?? 0}` : '--'}
      />
      <Stat
        k="倒闸操作票数量"
        v={tk?.switchOpCount == null ? '--' : tk.switchOpCount}
        unit="张"
        icon="shield"
        tone="purple"
        sub="须唱票复诵并逐项勾选闭环"
      />
      <Stat
        k="应急演练改进闭环率"
        v={closeRateText}
        unit={closeRateText === '--' ? '' : '%'}
        icon="checkSq"
        tone="green"
        sub={dr ? `已改进 ${dr.improved ?? 0} / 总计 ${dr.total ?? 0} 场` : '--'}
      />
      <Stat
        k="演练评估平均得分"
        v={avgScoreText}
        unit={avgScoreText === '--' ? '' : '分'}
        icon="target"
        tone="aqua"
        sub="按实战/盲演/桌面推演综合评估"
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
        { k: 'two-tickets', n: '变配电电气两票管理', icon: 'zap', c: tk?.issuedCount > 0 ? tk.issuedCount : null },
        { k: 'drills', n: '应急演练五步闭环', icon: 'shield' },
      ]}
    />

    {tab === 'two-tickets' ? (
      <TwoTicketsTab plants={plants} plantId={plantId} canWrite={canWrite} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    ) : (
      <DrillsTab plants={plants} plantId={plantId} canWrite={canWrite} focusId={focusId} onChanged={ov.reload} />
    )}
  </>
}

function TwoTicketsTab({ plants, plantId, canWrite, canApprove, focusId, onChanged }) {
  const [ticketType, setTicketType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [issueRow, setIssueRow] = useState(null)
  const [permitRow, setPermitRow] = useState(null)
  const [closeRow, setCloseRow] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/two-tickets', { plantId, ticketType, status, kw, page, size: PAGE_SIZE }),
    [plantId, ticketType, status, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const createWo = r => {
    if (!window.confirm(`确定为电气两票 ${r.ticketCode} 联动生成安全/电气检修工单？`)) return
    run(() => biz.post(`/t48-budget-safety/two-tickets/${r.id}/create-wo`, {}), '已联动创建检修工单').then(x => {
      if (x) { st.reload(); onChanged() }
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
            k: 'op', t: '操作', w: 175, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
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
          if (x) { setIssueRow(null); st.reload(); onChanged() }
        })}
      />
    )}

    {permitRow && (
      <TicketPermitModal
        row={permitRow}
        busy={busy}
        onClose={() => setPermitRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/two-tickets/${permitRow.id}/permit`, body), '已办理开工许可').then(x => {
          if (x) { setPermitRow(null); st.reload(); onChanged() }
        })}
      />
    )}

    {closeRow && (
      <TicketCloseModal
        row={closeRow}
        busy={busy}
        onClose={() => setCloseRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/two-tickets/${closeRow.id}/close`, body), '电气两票已终结闭环').then(x => {
          if (x) { setCloseRow(null); st.reload(); onChanged() }
        })}
      />
    )}
  </>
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
  const [stepsText, setStepsText] = useState('核对开关柜运行方式及保护定值\n断开断路器并确认分闸位置\n验电无电压后装设接地线并挂牌')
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

function DrillsTab({ plants, plantId, canWrite, focusId, onChanged }) {
  const [scenario, setScenario] = useState('')
  const [stage, setStage] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [advRow, setAdvRow] = useState(null)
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
      sub="计划 → 宣贯 → 实战 → 评估 → 改进（严格禁止跳步）"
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
          { k: 'issuesFound', t: '问题 / 整改措施', w: 200, r: r => <span className="biz-muted" style={{ fontSize: 12 }}>{r.improveActions || r.issuesFound || '--'}</span> },
          {
            k: 'op', t: '操作', w: 110, fixed: 'right', r: r => canWrite && r.stage !== 'improved'
              ? <Btn sm kind="pri" onClick={() => setAdvRow(r)}>推进阶段</Btn>
              : <span className="biz-muted">{r.stage === 'improved' ? '已闭环' : '只读'}</span>,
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
          if (x) { setAdvRow(null); st.reload(); onChanged() }
        })}
      />
    )}
  </>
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
