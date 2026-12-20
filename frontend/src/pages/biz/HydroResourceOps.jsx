// T48-05 水利取水权配额与生态基流下泄保障、河湖长日常巡河交办与闸泵站机电维养
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Modal, FilterBar, Search, PlantSelect,
  BizChart, toast, fmtN, today, thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const VALID_TABS = ['eco-flows', 'river-gates']

const ECO_ST = {
  compliant: ['达标', 'green'],
  warning: ['预警/缓解中', 'orange'],
  breach: ['生态流量告警', 'red'],
}
const RG_KIND = {
  river_patrol: '河湖长巡河',
  gate_maint: '闸泵机电维养',
}
const RG_SEV = {
  high: ['高', 'red'],
  medium: ['中', 'orange'],
  low: ['低', 'green'],
}
const RG_ST = {
  open: ['待交办', 'orange'],
  processing: ['处置中', 'blue'],
  closed: ['已销号', 'green'],
}

function pickPlantId(a, b) {
  const raw = a || b
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function fmtVal(v, digits = 2, suffix = '') {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(v, digits)}${suffix}`
}

function stTag(map, key) {
  const item = map[key]
  if (!item) return <Tag c="gray">--</Tag>
  return <Tag c={item[1]} dot>{item[0]}</Tag>
}

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

export default function HydroResourceOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('order.dispatch.edit') || can('safety.levee.close') || can('safety.hazard.handle') || can('safety.hazard.accept')
  const [get, set] = useQS()
  const rawTab = get('tab')
  const tab = VALID_TABS.includes(rawTab) ? rawTab : 'eco-flows'
  const focusId = Number(get('id')) || null
  const [plantId, setPlantId] = useState('')
  const [run, busy] = useAct()

  const ov = useLoad(() => biz.get('/t48-drain-hydro/overview', { plantId }), [plantId])
  const d = ov.data || {}
  const eco = d.ecoFlows || {}
  const rg = d.riverGates || {}
  const charts = d.charts || {}

  const ecoOpt = useMemo(() => {
    const arr = charts.ecoCompare || []
    if (!arr.length) return null
    return {
      grid: { left: 48, right: 20, top: 40, bottom: 44 },
      xAxis: { type: 'category', data: arr.map(x => x.name), axisLabel: { interval: 0, fontSize: 11, formatter: v => (v && v.length > 7 ? v.slice(0, 7) + '\n' + v.slice(7) : v) } },
      yAxis: { type: 'value', name: 'm³/s' },
      series: [
        { name: '核定生态基流', type: 'bar', barWidth: 22, data: arr.map(x => x.minFlow), itemStyle: { color: '#94a3b8' } },
        {
          name: '实测下泄流量', type: 'bar', barWidth: 22,
          data: arr.map(x => ({
            value: x.actualFlow,
            itemStyle: { color: x.status === 'breach' ? '#ef4444' : x.status === 'warning' ? '#f59e0b' : '#10b981' },
          })),
        },
      ],
    }
  }, [charts.ecoCompare])

  const rgOpt = useMemo(() => {
    const arr = charts.riverGateStat || []
    if (!arr.length) return null
    return {
      grid: { left: 48, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: arr.map(x => x.name) },
      yAxis: { type: 'value', name: '件', minInterval: 1 },
      series: [
        { name: '待交办', type: 'bar', stack: 's', barWidth: 34, data: arr.map(x => x.open), itemStyle: { color: '#f59e0b' } },
        { name: '处置中', type: 'bar', stack: 's', barWidth: 34, data: arr.map(x => x.processing), itemStyle: { color: '#1677ff' } },
        { name: '已销号', type: 'bar', stack: 's', barWidth: 34, data: arr.map(x => x.closed), itemStyle: { color: '#10b981' } },
      ],
    }
  }, [charts.riverGateStat])

  const useRatio = eco.waterRightWanM3 > 0 ? eco.actualUseWanM3 * 100 / eco.waterRightWanM3 : null

  return <div>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="生态基流达标率" v={fmtVal(eco.passRatePct, 1)} unit={eco.passRatePct != null ? '%' : ''} icon="wave"
        tone={eco.breach > 0 ? 'red' : eco.warning > 0 ? 'orange' : 'green'}
        sub={`告警断面 ${fmtVal(eco.breach, 0)} · 预警 ${fmtVal(eco.warning, 0)}`} />
      <Stat k="取水权配额执行率" v={fmtVal(useRatio, 1)} unit={useRatio != null ? '%' : ''} icon="gauge" tone="blue"
        sub={`${fmtVal(eco.actualUseWanM3, 0)} / ${fmtVal(eco.waterRightWanM3, 0)} 万m³`} />
      <Stat k="河湖长巡河待办" v={fmtVal(rg.patrolPending, 0)} unit={rg.patrolPending != null ? '件' : ''} icon="compass" tone="orange"
        sub={`待交办 ${fmtVal(rg.open, 0)} · 处置中 ${fmtVal(rg.processing, 0)}`} />
      <Stat k="闸泵机电维养待办" v={fmtVal(rg.gateMaintPending, 0)} unit={rg.gateMaintPending != null ? '项' : ''} icon="wrench" tone="purple"
        sub={`累计已闭环 ${fmtVal(rg.closed, 0)} 项`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="各考核断面实测流量 vs 生态基流目标" icon="chart" sub="实测低于核定基流自动标红告警">
        <BizChart option={ecoOpt} height={240} />
      </Card>
      <Card title="河湖长巡河与闸泵机电维养闭环统计" icon="clipboard" sub="待交办 / 处置中 / 已销号">
        <BizChart option={rgOpt} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'eco-flows', n: '取水权配额与生态基流下泄保障', icon: 'wave', c: eco.breach || undefined },
      { k: 'river-gates', n: '河湖长巡河交办与闸泵站机电维养', icon: 'wrench', c: ((rg.open ?? 0) + (rg.processing ?? 0)) || undefined },
    ]} />

    {tab === 'eco-flows' && (
      <EcoFlowsPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'river-gates' && (
      <RiverGatesPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
  </div>
}

function EcoFlowsPane({ plantId, setPlantId, canWrite, focusId, run, busy, onChanged }) {
  const [ecoStatus, setEcoStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [dispRow, setDispRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', basinOrRiver: '', controlSection: '', waterRightWanM3: '', actualUseWanM3: '',
    minEcoFlowM3S: '', actualFlowM3S: '', period: thisMonth(), note: '',
  })
  const [df, setDf] = useState({ dispatchMeasure: '', actualFlowM3S: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/eco-flows', { plantId, ecoStatus, keyword }), [plantId, ecoStatus, keyword])
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `取水权与生态基流保障台账_${today()}.csv`,
      ['编码', '流域/河湖', '考核断面', '取水权总量(万m³)', '实取水量(万m³)', '核定基流(m³/s)', '实测流量(m³/s)', '保障率(%)', '状态', '补水调度措施', '月份'],
      rows.map(r => [
        r.flowCode, r.basinOrRiver, r.controlSection, r.waterRightWanM3, r.actualUseWanM3,
        r.minEcoFlowM3S, r.actualFlowM3S, r.guaranteeRatePct, (ECO_ST[r.ecoStatus] || [r.ecoStatus])[0],
        r.dispatchMeasure || '--', r.period,
      ])
    )
  }

  return <Card title="流域取水权与生态基流下泄保障台账" icon="wave" sub="实测低于核定基流自动触发告警，须执行补水调度措施方可缓解" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记考核断面</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={ecoStatus} onChange={setEcoStatus} all="全部状态" options={Object.entries(ECO_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="编码/流域/断面" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无生态基流考核记录"
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'flowCode', t: '台账编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.flowCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'basinOrRiver', t: '流域 / 河湖', w: 145 },
        { k: 'controlSection', t: '考核断面' },
        { k: 'waterRightWanM3', t: '配额(万m³)', w: 100, num: true, r: r => fmtVal(r.waterRightWanM3, 0) },
        { k: 'actualUseWanM3', t: '实取(万m³)', w: 100, num: true, r: r => fmtVal(r.actualUseWanM3, 0) },
        { k: 'minEcoFlowM3S', t: '核定基流', w: 92, num: true, r: r => fmtVal(r.minEcoFlowM3S, 2) },
        { k: 'actualFlowM3S', t: '实测流量', w: 92, num: true, r: r => fmtVal(r.actualFlowM3S, 2) },
        { k: 'guaranteeRatePct', t: '保障率', w: 86, num: true, r: r => r.guaranteeRatePct != null ? `${fmtN(r.guaranteeRatePct, 1)}%` : '--' },
        { k: 'ecoStatus', t: '状态', w: 118, r: r => stTag(ECO_ST, r.ecoStatus) },
        { k: 'op', t: '操作', w: 110, fixed: 'right', r: r => canWrite ? (
          <Btn sm kind={r.ecoStatus === 'breach' ? 'danger' : 'pri'} onClick={() => {
            setDispRow(r)
            setDf({ dispatchMeasure: r.dispatchMeasure || '', actualFlowM3S: String(r.actualFlowM3S), note: r.note || '' })
          }}>补水调度</Btn>
        ) : <span className="biz-muted">--</span> },
      ]}
    />

    {createOpen && (
      <Modal title="登记取水权与生态基流断面" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!cf.basinOrRiver.trim() || !cf.controlSection.trim()) return toast.err('流域与考核断面必填')
          const minF = Number(cf.minEcoFlowM3S)
          if (!Number.isFinite(minF) || minF <= 0) return toast.err('核定生态基流必须大于 0')
          run(() => biz.post('/t48-drain-hydro/eco-flows', {
            plantId: pickPlantId(cf.plantId, plantId),
            basinOrRiver: cf.basinOrRiver.trim(),
            controlSection: cf.controlSection.trim(),
            waterRightWanM3: Number(cf.waterRightWanM3),
            actualUseWanM3: Number(cf.actualUseWanM3),
            minEcoFlowM3S: minF,
            actualFlowM3S: Number(cf.actualFlowM3S),
            period: cf.period,
            note: cf.note.trim(),
          }), '生态基流记录已登记').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="考核月份"><Input type="month" value={cf.period} onChange={v => setCf(s => ({ ...s, period: v }))} /></Field>
          <Field label="流域 / 河湖" req><Input value={cf.basinOrRiver} onChange={v => setCf(s => ({ ...s, basinOrRiver: v }))} /></Field>
          <Field label="考核断面" req><Input value={cf.controlSection} onChange={v => setCf(s => ({ ...s, controlSection: v }))} /></Field>
          <Field label="取水权总量(万m³)"><Input type="number" value={cf.waterRightWanM3} onChange={v => setCf(s => ({ ...s, waterRightWanM3: v }))} /></Field>
          <Field label="实取水量(万m³)"><Input type="number" value={cf.actualUseWanM3} onChange={v => setCf(s => ({ ...s, actualUseWanM3: v }))} /></Field>
          <Field label="核定生态基流(m³/s)" req><Input type="number" value={cf.minEcoFlowM3S} onChange={v => setCf(s => ({ ...s, minEcoFlowM3S: v }))} /></Field>
          <Field label="实测下泄流量(m³/s)" req><Input type="number" value={cf.actualFlowM3S} onChange={v => setCf(s => ({ ...s, actualFlowM3S: v }))} /></Field>
          <Field label="备注" full><Area value={cf.note} onChange={v => setCf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {dispRow && (
      <Modal title={`生态补水调度 · ${dispRow.controlSection}`} onClose={() => setDispRow(null)} footer={<>
        <Btn onClick={() => setDispRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!df.dispatchMeasure.trim()) return toast.err('必须填写生态补水/开闸调度保障措施')
          const body = { dispatchMeasure: df.dispatchMeasure.trim(), note: df.note.trim() }
          if (df.actualFlowM3S !== '') body.actualFlowM3S = Number(df.actualFlowM3S)
          run(() => biz.post(`/t48-drain-hydro/eco-flows/${dispRow.id}/dispatch`, body), '生态补水调度措施已执行').then(r => {
            if (r) { setDispRow(null); q.reload(); onChanged() }
          })
        }}>下达调度</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          核定基流：{fmtVal(dispRow.minEcoFlowM3S, 2, ' m³/s')}；当前实测：{fmtVal(dispRow.actualFlowM3S, 2, ' m³/s')}。
        </div>
        <div className="biz-form">
          <Field label="补水 / 开闸调度保障措施" req full><Area value={df.dispatchMeasure} onChange={v => setDf(s => ({ ...s, dispatchMeasure: v }))} rows={3} placeholder="如：开启上游节制闸增加生态下泄流量 2.5 m³/s" /></Field>
          <Field label="调度后实测流量(m³/s)" full><Input type="number" value={df.actualFlowM3S} onChange={v => setDf(s => ({ ...s, actualFlowM3S: v }))} /></Field>
          <Field label="备注" full><Area value={df.note} onChange={v => setDf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

function RiverGatesPane({ plantId, setPlantId, canWrite, focusId, run, busy, onChanged }) {
  const [itemKind, setItemKind] = useState('')
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [closeRow, setCloseRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', itemKind: 'river_patrol', riverOrStationName: '', chiefOrMaintainer: '',
    issueOrTaskTitle: '', severity: 'medium', dueDate: '',
  })
  const [clf, setClf] = useState({ rectifyMeasure: '', photoVoucherNo: '', verifierName: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/river-gates', { plantId, itemKind, status, keyword }), [plantId, itemKind, status, keyword])
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `河湖长巡河与闸泵维养台账_${today()}.csv`,
      ['编号', '类型', '河道/闸泵站', '责任人/班组', '问题/维养内容', '严重程度', '截止日期', '关联工单', '影像编号', '状态'],
      rows.map(r => [
        r.itemCode, RG_KIND[r.itemKind] || r.itemKind, r.riverOrStationName, r.chiefOrMaintainer,
        r.issueOrTaskTitle, (RG_SEV[r.severity] || [r.severity])[0], r.dueDate || '--',
        r.workOrderCode || '--', r.photoVoucherNo || '--', (RG_ST[r.status] || [r.status])[0],
      ])
    )
  }

  return <Card title="河湖长巡河交办与闸泵站机电维养台账" icon="wrench" sub="交办自动联动工单；严禁从待交办跳步直关，销号须填整改记录与复核影像编号" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建巡河 / 维养</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={itemKind} onChange={setItemKind} all="全部类型" options={Object.entries(RG_KIND).map(([v, n]) => ({ v, n }))} />
      <Select value={status} onChange={setStatus} all="全部状态" options={Object.entries(RG_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="编号/河道/闸泵/问题" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无巡河或闸泵维养任务"
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'itemCode', t: '任务编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.itemCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'itemKind', t: '类型', w: 112, r: r => <Tag c={r.itemKind === 'river_patrol' ? 'aqua' : 'purple'}>{RG_KIND[r.itemKind] || '--'}</Tag> },
        { k: 'riverOrStationName', t: '河道 / 闸泵站', w: 170 },
        { k: 'issueOrTaskTitle', t: '巡河问题 / 维养项目' },
        { k: 'chiefOrMaintainer', t: '河长 / 运维班组', w: 135, r: r => r.chiefOrMaintainer || '--' },
        { k: 'severity', t: '等级', w: 68, r: r => stTag(RG_SEV, r.severity) },
        { k: 'workOrderCode', t: '联动工单', w: 145, r: r => r.workOrderCode ? <Tag c="blue">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
        { k: 'status', t: '状态', w: 88, r: r => stTag(RG_ST, r.status) },
        { k: 'op', t: '操作', w: 115, fixed: 'right', r: r => (
          <>
            {r.status === 'open' && canWrite && (
              <Btn sm kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/river-gates/${r.id}/dispatch`, { createWorkOrder: true }), '已交办并生成工单').then(x => { if (x) { q.reload(); onChanged() } })}>交办派单</Btn>
            )}
            {r.status === 'processing' && canWrite && (
              <Btn sm kind="ok" onClick={() => { setCloseRow(r); setClf({ rectifyMeasure: r.rectifyMeasure || '', photoVoucherNo: r.photoVoucherNo || '', verifierName: '' }) }}>销号验收</Btn>
            )}
            {r.status === 'closed' && <span className="biz-muted">{r.verifierName || '--'}</span>}
          </>
        ) },
      ]}
    />

    {createOpen && (
      <Modal title="新建巡河问题或闸泵维养任务" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!cf.riverOrStationName.trim() || !cf.issueOrTaskTitle.trim()) return toast.err('河道/闸泵站名称与任务内容必填')
          run(() => biz.post('/t48-drain-hydro/river-gates', {
            plantId: pickPlantId(cf.plantId, plantId),
            itemKind: cf.itemKind,
            riverOrStationName: cf.riverOrStationName.trim(),
            chiefOrMaintainer: cf.chiefOrMaintainer.trim(),
            issueOrTaskTitle: cf.issueOrTaskTitle.trim(),
            severity: cf.severity,
            dueDate: cf.dueDate,
          }), '任务已创建').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="任务类型" req><Select value={cf.itemKind} onChange={v => setCf(s => ({ ...s, itemKind: v }))} options={Object.entries(RG_KIND).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="河道 / 闸泵站" req full><Input value={cf.riverOrStationName} onChange={v => setCf(s => ({ ...s, riverOrStationName: v }))} /></Field>
          <Field label="河长 / 运维班组"><Input value={cf.chiefOrMaintainer} onChange={v => setCf(s => ({ ...s, chiefOrMaintainer: v }))} /></Field>
          <Field label="严重程度"><Select value={cf.severity} onChange={v => setCf(s => ({ ...s, severity: v }))} options={Object.entries(RG_SEV).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="巡河问题 / 维养项目" req full><Area value={cf.issueOrTaskTitle} onChange={v => setCf(s => ({ ...s, issueOrTaskTitle: v }))} rows={2} /></Field>
          <Field label="整改截止日期"><Input type="date" value={cf.dueDate} onChange={v => setCf(s => ({ ...s, dueDate: v }))} /></Field>
        </div>
      </Modal>
    )}

    {closeRow && (
      <Modal title={`销号 / 维养验收 · ${closeRow.itemCode}`} onClose={() => setCloseRow(null)} footer={<>
        <Btn onClick={() => setCloseRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={() => {
          if (!clf.rectifyMeasure.trim() || !clf.photoVoucherNo.trim()) return toast.err('整改/维养记录与现场复核影像编号必填')
          run(() => biz.post(`/t48-drain-hydro/river-gates/${closeRow.id}/close`, clf), '已完成销号验收').then(r => { if (r) { setCloseRow(null); q.reload(); onChanged() } })
        }}>确认销号</Btn>
      </>}>
        <div className="biz-form">
          <Field label="整改 / 维养记录" req full><Area value={clf.rectifyMeasure} onChange={v => setClf(s => ({ ...s, rectifyMeasure: v }))} rows={3} /></Field>
          <Field label="现场复核影像编号" req full><Input value={clf.photoVoucherNo} onChange={v => setClf(s => ({ ...s, photoVoucherNo: v }))} placeholder="如：IMG-PJ-20261215" /></Field>
          <Field label="验收人" full><Input value={clf.verifierName} onChange={v => setClf(s => ({ ...s, verifierName: v }))} placeholder="默认当前登录人" /></Field>
        </div>
      </Modal>
    )}
  </Card>
}
