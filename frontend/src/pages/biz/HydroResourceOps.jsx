// T49-04 水利取水权配额与生态基流、现代化灌区干-支-斗三级轮灌配水与农业水价计量、河湖长四乱巡河与闸泵维养
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Modal, Drawer, FilterBar, Search, PlantSelect,
  Steps, BizChart, toast, fmtN, today, thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const VALID_TABS = ['eco-flows', 'irrigations', 'river-gates']

const ECO_ST = {
  compliant: ['达标', 'green'],
  warning: ['预警/缓解中', 'orange'],
  breach: ['生态流量告警', 'red'],
}
const RG_KIND = {
  river_patrol: '河湖长“四乱”巡河',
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
const DROUGHT_ST = {
  normal: ['正常', 'green'],
  mild: ['轻旱', 'blue'],
  moderate: ['中旱', 'orange'],
  severe: ['重旱', 'red'],
}
const IRR_ST = {
  planned: ['已编计划', 'gray'],
  irrigating: ['轮灌供水中', 'blue'],
  settled: ['已计量结算', 'green'],
}
const IRR_STEPS = [
  { n: '配水计划', sub: '干-支-斗三级路径核定' },
  { n: '轮灌供水', sub: '斗口一体化闸门计量' },
  { n: '计量结算', sub: '利用系数与超定额加价' },
]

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

function wrapLabel(v, step = 7) {
  if (!v || v.length <= step) return v
  const parts = []
  for (let i = 0; i < v.length; i += step) parts.push(v.slice(i, i + step))
  return parts.slice(0, 2).join('\n')
}

function irrStepIndex(stage) {
  if (stage === 'settled') return 3
  if (stage === 'irrigating') return 1
  return 0
}

function escHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, ch => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[ch]))
}

function printIrrigationSlip(rec, detail) {
  if (!rec) return
  const d = detail || {}
  const w = window.open('', '_blank', 'width=860,height=720')
  if (!w) {
    toast.err('浏览器拦截了打印窗口，请允许弹窗后重试')
    return
  }
  const titleText = rec.stage === 'settled' ? '现代化灌区农业水费计量结算单' : '现代化灌区干-支-斗三级轮灌配水调度令'
  const stageText = (IRR_ST[rec.stage] || [rec.stage])[0]
  const droughtText = (DROUGHT_ST[rec.droughtLevel] || [rec.droughtLevel])[0]
  const effStr = rec.canalEfficiency > 0 ? Number(rec.canalEfficiency).toFixed(4) : '--'
  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>${escHtml(titleText)} - ${escHtml(rec.planCode)}</title>
  <style>
    body{font-family:"PingFang SC","Microsoft YaHei",sans-serif;color:#0f172a;padding:32px;line-height:1.6}
    h1{font-size:22px;text-align:center;margin:0 0 6px}
    .sub{text-align:center;color:#475569;font-size:13px;margin-bottom:24px}
    table{width:100%;border-collapse:collapse;margin-bottom:18px;font-size:14px}
    th,td{border:1px solid #cbd5e1;padding:10px 12px;text-align:left}
    th{background:#f1f5f9;width:22%;color:#334155}
    .formula{background:#f8fafc;border:1px solid #cbd5e1;padding:12px 14px;border-radius:6px;margin-bottom:20px;font-size:13px}
    .warn{color:#b91c1c;font-weight:600}
    .sign{display:flex;justify-content:space-between;margin-top:40px;font-size:14px}
    @media print{.noprint{display:none}}
  </style></head><body>
  <h1>${escHtml(titleText)}</h1>
  <div class="sub">单据编号：${escHtml(rec.planCode)}　｜　当前阶段：${escHtml(stageText)}　｜　打印日期：${escHtml(today())}</div>
  <table>
    <tr><th>灌区名称</th><td>${escHtml(rec.districtName)}</td><th>旱情等级</th><td>${escHtml(droughtText)}</td></tr>
    <tr><th>干-支-斗渠系路径</th><td colspan="3">${escHtml(rec.canalHierarchy)}</td></tr>
    <tr><th>作物类型 / 轮次</th><td>${escHtml(rec.cropType)} / ${escHtml(rec.rotationRound)}</td><th>灌溉面积</th><td>${escHtml(fmtVal(rec.irrAreaWanMu, 2, ' 万亩'))}</td></tr>
    <tr><th>渠首引水量</th><td>${escHtml(fmtVal(rec.headIntakeWanM3, 2, ' 万m³'))}</td><th>核定定额水量</th><td>${escHtml(fmtVal(rec.quotaWanM3, 2, ' 万m³'))}</td></tr>
    <tr><th>末级斗口实配水量</th><td>${escHtml(fmtVal(rec.terminalDeliveredWanM3, 2, ' 万m³'))}</td><th>沿程输水损耗</th><td>${escHtml(fmtVal(d.lossWanM3, 2, ' 万m³'))}</td></tr>
    <tr><th>渠系水利用系数</th><td>${escHtml(effStr)} ${d.leakWarn ? '<span class="warn">（低于 0.55 渗漏预警）</span>' : '（行业标杆 ≥ 0.60）'}</td><th>农业基础水价</th><td>${escHtml(fmtVal(rec.baseWaterPrice, 4, ' 元/m³'))}</td></tr>
    <tr><th>超定额累进倍率</th><td>${escHtml(fmtVal(rec.excessSurchargeRate, 2, ' 倍'))}</td><th>应缴总水费</th><td><b>${escHtml(fmtVal(rec.totalWaterFeeWan, 2, ' 万元'))}</b></td></tr>
    <tr><th>灌区调度负责人</th><td>${escHtml(rec.managerName || '--')}</td><th>所属单位</th><td>${escHtml(rec.plantName || '--')}</td></tr>
    <tr><th>调度备注</th><td colspan="3">${escHtml(rec.note || '--')}</td></tr>
  </table>
  <div class="formula"><b>农业水价计量算式：</b>${escHtml(d.feeFormula || '--')}</div>
  <div class="sign"><span>调度签发人：______________</span><span>渠系管理员：______________</span><span>用水户协会确认：______________</span></div>
  <div class="noprint" style="text-align:center;margin-top:24px"><button onclick="window.print()" style="padding:8px 20px;font-size:14px;cursor:pointer">立即打印</button></div>
  </body></html>`
  w.document.open()
  w.document.write(html)
  w.document.close()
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
  const irr = d.irrigation || {}
  const rg = d.riverGates || {}
  const charts = d.charts || {}

  const ecoOpt = useMemo(() => {
    const arr = charts.ecoCompare || []
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 48, right: 20, top: 46, bottom: 44 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 6) },
      },
      yAxis: { type: 'value', name: 'm³/s' },
      series: [
        { name: '核定生态基流', type: 'bar', barWidth: 18, data: arr.map(x => x.minFlow), itemStyle: { color: '#94a3b8' } },
        {
          name: '实测下泄流量', type: 'bar', barWidth: 18,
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
      legend: { top: 0, left: 'center' },
      grid: { left: 48, right: 20, top: 44, bottom: 28 },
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
  const irrPending = (irr.planned ?? 0) + (irr.irrigating ?? 0)
  const rgPending = (rg.open ?? 0) + (rg.processing ?? 0)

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

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="生态基流达标率" v={fmtVal(eco.passRatePct, 1)} unit={eco.passRatePct != null ? '%' : ''} icon="wave"
        tone={eco.breach > 0 ? 'red' : eco.warning > 0 ? 'orange' : 'green'}
        sub={`告警断面 ${fmtVal(eco.breach, 0)} · 预警 ${fmtVal(eco.warning, 0)} · 共 ${fmtVal(eco.total, 0)} 个`} />
      <Stat k="取水权配额执行率" v={fmtVal(useRatio, 1)} unit={useRatio != null ? '%' : ''} icon="gauge" tone="blue"
        sub={`${fmtVal(eco.actualUseWanM3, 0)} / ${fmtVal(eco.waterRightWanM3, 0)} 万m³`} />
      <Stat k="灌区平均渠系水利用系数" v={irr.avgEfficiency != null ? Number(irr.avgEfficiency).toFixed(3) : '--'} icon="activity"
        tone={irr.leakageWarnCount > 0 ? 'orange' : 'green'}
        sub={`渗漏预警(<0.55) ${fmtVal(irr.leakageWarnCount, 0)} 段 · 标杆 ≥ 0.60`} />
      <Stat k="灌区累进水费汇总" v={fmtVal(irr.totalWaterFeeWan, 2)} unit="万元" icon="money" tone="aqua"
        sub={`灌溉面积 ${fmtVal(irr.totalAreaWanMu, 2, ' 万亩')} · 超定额 ${fmtVal(irr.excessCount, 0)} 轮次`} />
      <Stat k="河湖长“四乱”巡河待办" v={fmtVal(rg.patrolPending, 0)} unit={rg.patrolPending != null ? '件' : ''} icon="compass" tone="orange"
        sub={`待交办 ${fmtVal(rg.open, 0)} · 处置中 ${fmtVal(rg.processing, 0)}`} />
      <Stat k="闸泵机电维养待办" v={fmtVal(rg.gateMaintPending, 0)} unit={rg.gateMaintPending != null ? '项' : ''} icon="wrench" tone="purple"
        sub={`累计已闭环 ${fmtVal(rg.closed, 0)} 项`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="各考核断面实测流量 vs 生态基流目标" icon="chart" sub="实测低于核定基流自动标红告警">
        <BizChart option={ecoOpt} height={240} />
      </Card>
      <Card title="河湖长“四乱”巡河与闸泵机电维养闭环统计" icon="clipboard" sub="待交办 / 处置中 / 已销号">
        <BizChart option={rgOpt} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'eco-flows', n: '取水权与生态基流保障', icon: 'wave', c: eco.breach || undefined },
      { k: 'irrigations', n: '现代化灌区轮灌配水与农业水价', icon: 'sliders', c: irrPending || undefined },
      { k: 'river-gates', n: '河湖长“四乱”巡河与闸泵维养', icon: 'wrench', c: rgPending || undefined },
    ]} />

    {tab === 'eco-flows' && (
      <EcoFlowsPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'irrigations' && (
      <IrrigationsPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} charts={charts} onChanged={ov.reload} />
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
  const [detailRow, setDetailRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', basinOrRiver: '', controlSection: '', waterRightWanM3: '', actualUseWanM3: '',
    minEcoFlowM3S: '', actualFlowM3S: '', period: thisMonth(), note: '',
  })
  const [df, setDf] = useState({ dispatchMeasure: '', actualFlowM3S: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/eco-flows', { plantId, ecoStatus, keyword }), [plantId, ecoStatus, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/eco-flows/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || detailRow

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

  return <Card title="流域取水权与生态基流下泄保障台账" icon="wave" sub="点击行查看配额余量与调度详情；实测低于核定基流自动触发告警" ext={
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
    <Table loading={q.loading} rows={rows} empty="暂无生态基流考核记录" onRow={setDetailRow}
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
        { k: 'op', t: '操作', w: 110, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
          {canWrite ? (
            <Btn sm kind={r.ecoStatus === 'breach' ? 'danger' : 'pri'} onClick={() => {
              setDispRow(r)
              setDf({ dispatchMeasure: r.dispatchMeasure || '', actualFlowM3S: String(r.actualFlowM3S), note: r.note || '' })
            }}>补水调度</Btn>
          ) : <span className="biz-muted">--</span>}
        </div> },
      ]}
    />

    {detailRow && detRec && (
      <Drawer title={`生态基流与取水权详情 · ${detRec.flowCode}`} width={760} onClose={() => setDetailRow(null)}
        sub={`${detRec.basinOrRiver} · ${detRec.controlSection}`} ext={stTag(ECO_ST, detRec.ecoStatus)}>
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="取水权配额执行率" v={fmtVal(detData.quotaUsePct, 1)} unit="%" icon="gauge" tone="blue"
            sub={`剩余可用配额 ${fmtVal(detData.quotaLeft, 0, ' 万m³')}`} />
          <Stat k="实测 vs 核定差额" v={fmtVal(detData.flowGapM3S, 2)} unit="m³/s" icon="wave"
            tone={detData.flowGapM3S < 0 ? 'red' : 'green'} sub={`10% 警戒带 ${fmtVal(detData.warnBandM3S, 2, ' m³/s')}`} />
          <Stat k="生态下泄保障率" v={fmtVal(detRec.guaranteeRatePct, 1)} unit="%" icon="shield"
            tone={detRec.ecoStatus === 'breach' ? 'red' : detRec.ecoStatus === 'warning' ? 'orange' : 'green'} sub={`考核周期：${detRec.period || '--'}`} />
        </div>
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">所属单位：</span>{detRec.plantName || '--'}</div>
          <div><span className="biz-muted">记录责任人：</span>{detRec.recorderName || '--'}</div>
          <div><span className="biz-muted">许可取水总量：</span>{fmtVal(detRec.waterRightWanM3, 0, ' 万m³')}</div>
          <div><span className="biz-muted">实际累计取水：</span>{fmtVal(detRec.actualUseWanM3, 0, ' 万m³')}</div>
          <div><span className="biz-muted">核定生态基流：</span>{fmtVal(detRec.minEcoFlowM3S, 2, ' m³/s')}</div>
          <div><span className="biz-muted">实测下泄流量：</span>{fmtVal(detRec.actualFlowM3S, 2, ' m³/s')}</div>
        </div>
        <Card title="生态补水 / 开闸保障调度措施" icon="send" style={{ marginBottom: 12 }}>
          <div style={{ lineHeight: 1.75 }}>{detRec.dispatchMeasure || '尚未填报补水调度措施'}</div>
        </Card>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc' }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>考核说明</div>
          <div>{detRec.note || '暂无备注'}</div>
        </div>
      </Drawer>
    )}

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
            if (r) { setDispRow(null); q.reload(); onChanged(); det.reload() }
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

function IrrigationsPane({ plantId, setPlantId, canWrite, focusId, run, busy, charts, onChanged }) {
  const [stage, setStage] = useState('')
  const [droughtLevel, setDroughtLevel] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [settleRow, setSettleRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)

  const [cf, setCf] = useState({
    plantId: '', districtName: '吴中太湖生态灌区', canalHierarchy: '', cropType: '水稻',
    irrAreaWanMu: '', rotationRound: '第1轮灌', headIntakeWanM3: '', quotaWanM3: '',
    baseWaterPrice: '0.12', excessSurchargeRate: '1.5', droughtLevel: 'normal', managerName: '', note: '',
  })
  const [sf, setSf] = useState({ headIntakeWanM3: '', terminalDeliveredWanM3: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/irrigations', { plantId, stage, droughtLevel, keyword }), [plantId, stage, droughtLevel, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/irrigations/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || detailRow

  const effChartOpt = useMemo(() => {
    const arr = (charts.irrigationCompare || []).filter(x => x.delivered > 0)
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 52, right: 26, top: 46, bottom: 44 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 7) },
      },
      yAxis: { type: 'value', name: '利用系数', max: 0.9 },
      series: [
        {
          name: '渠系水利用系数', type: 'bar', barWidth: 26,
          data: arr.map(x => ({
            value: x.efficiency,
            itemStyle: { color: x.efficiency < 0.55 ? '#ef4444' : x.efficiency >= 0.6 ? '#10b981' : '#f59e0b' },
          })),
          markLine: {
            silent: true,
            symbol: 'none',
            data: [
              { yAxis: 0.55, lineStyle: { color: '#ef4444', type: 'dashed' }, label: { formatter: '渗漏预警 0.55', color: '#ef4444' } },
              { yAxis: 0.60, lineStyle: { color: '#10b981', type: 'dashed' }, label: { formatter: '行业标杆 0.60', color: '#10b981' } },
            ],
          },
        },
      ],
    }
  }, [charts.irrigationCompare])

  const volChartOpt = useMemo(() => {
    const arr = charts.irrigationCompare || []
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 50, right: 20, top: 46, bottom: 44 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 7) },
      },
      yAxis: { type: 'value', name: '万m³' },
      series: [
        { name: '渠首引水', type: 'bar', barWidth: 16, data: arr.map(x => x.headIntake), itemStyle: { color: '#94a3b8' } },
        { name: '核定定额', type: 'bar', barWidth: 16, data: arr.map(x => x.quota), itemStyle: { color: '#0ea5e9' } },
        { name: '末级实配', type: 'bar', barWidth: 16, data: arr.map(x => x.delivered), itemStyle: { color: '#1677ff' } },
      ],
    }
  }, [charts.irrigationCompare])

  const handleExport = () => {
    exportCsv(
      `现代化灌区轮灌配水与水价台账_${today()}.csv`,
      ['计划号', '灌区名称', '干-支-斗渠系路径', '作物', '面积(万亩)', '轮次', '渠首引水(万m³)', '定额(万m³)', '末级实配(万m³)', '利用系数', '基础水价(元/m³)', '超定额倍率', '总水费(万元)', '旱情', '阶段'],
      rows.map(r => [
        r.planCode, r.districtName, r.canalHierarchy, r.cropType, r.irrAreaWanMu, r.rotationRound,
        r.headIntakeWanM3, r.quotaWanM3, r.terminalDeliveredWanM3, r.canalEfficiency,
        r.baseWaterPrice, r.excessSurchargeRate, r.totalWaterFeeWan,
        (DROUGHT_ST[r.droughtLevel] || [r.droughtLevel])[0], (IRR_ST[r.stage] || [r.stage])[0],
      ])
    )
  }

  return <>
    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="各灌区渠系水利用系数 vs 标杆/渗漏预警线" icon="activity" sub="低于 0.55 自动标红预警渠系渗漏/淤积">
        <BizChart option={effChartOpt} height={228} />
      </Card>
      <Card title="渠首引水、核定定额与末级斗口实配水量对比" icon="chart" sub="严格校验实配水量 ≤ 渠首引水量（水量守恒）">
        <BizChart option={volChartOpt} height={228} />
      </Card>
    </div>

    <Card title="现代化灌区干-支-斗三级轮灌配水与农业水价计量台账" icon="sliders"
      sub="点击行打开抽屉查看损耗分解、累进水费算式并打印灌区配水调度令 / 水费结算单" ext={
        <div style={{ display: 'flex', gap: 8 }}>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建轮灌计划</Btn>}
        </div>
      }>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={setPlantId} />
        <Select value={stage} onChange={setStage} all="全部阶段" options={Object.entries(IRR_ST).map(([v, x]) => ({ v, n: x[0] }))} />
        <Select value={droughtLevel} onChange={setDroughtLevel} all="全部旱情" options={Object.entries(DROUGHT_ST).map(([v, x]) => ({ v, n: x[0] }))} />
        <Search value={keyword} onChange={setKeyword} placeholder="单号/灌区/渠系/作物" />
      </FilterBar>
      {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
      <Table loading={q.loading} rows={rows} empty="暂无灌区轮灌配水记录" onRow={setDetailRow}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        columns={[
          { k: 'planCode', t: '计划编号', w: 140, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.planCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'districtName', t: '灌区名称', w: 140 },
          { k: 'canalHierarchy', t: '干-支-斗渠系路径' },
          { k: 'cropType', t: '作物 / 轮次', w: 128, r: r => `${r.cropType} · ${r.rotationRound}` },
          { k: 'headIntakeWanM3', t: '引水/定额', w: 108, num: true, r: r => `${fmtVal(r.headIntakeWanM3, 0)} / ${fmtVal(r.quotaWanM3, 0)}` },
          { k: 'terminalDeliveredWanM3', t: '实配(万m³)', w: 96, num: true, r: r => fmtVal(r.terminalDeliveredWanM3, 1) },
          {
            k: 'canalEfficiency', t: '利用系数', w: 96, num: true,
            r: r => r.canalEfficiency > 0 ? <Tag c={r.canalEfficiency < 0.55 ? 'red' : r.canalEfficiency >= 0.6 ? 'green' : 'orange'}>{Number(r.canalEfficiency).toFixed(3)}</Tag> : '--',
          },
          { k: 'totalWaterFeeWan', t: '水费(万元)', w: 96, num: true, r: r => r.totalWaterFeeWan > 0 ? fmtVal(r.totalWaterFeeWan, 2) : '--' },
          { k: 'droughtLevel', t: '旱情', w: 72, r: r => stTag(DROUGHT_ST, r.droughtLevel) },
          { k: 'stage', t: '阶段', w: 104, r: r => stTag(IRR_ST, r.stage) },
          { k: 'op', t: '操作', w: 118, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
            {canWrite && r.stage === 'planned' && (
              <Btn sm kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/irrigations/${r.id}/advance`, { targetStage: 'irrigating' }), '已开启干支渠轮灌供水').then(x => { if (x) { q.reload(); onChanged() } })}>开闸供水</Btn>
            )}
            {canWrite && r.stage === 'irrigating' && (
              <Btn sm kind="ok" onClick={() => {
                setSettleRow(r)
                setSf({ headIntakeWanM3: String(r.headIntakeWanM3), terminalDeliveredWanM3: r.terminalDeliveredWanM3 > 0 ? String(r.terminalDeliveredWanM3) : '', note: r.note || '' })
              }}>计量结算</Btn>
            )}
            {r.stage === 'settled' && <Btn sm icon="file" onClick={() => setDetailRow(r)}>结算单</Btn>}
          </div> },
        ]}
      />
    </Card>

    {detailRow && detRec && (
      <Drawer title={`灌区轮灌配水与水价详情 · ${detRec.planCode}`} width={780} onClose={() => setDetailRow(null)}
        sub={`${detRec.districtName} · ${detRec.canalHierarchy}`}
        ext={<div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          {stTag(IRR_ST, detRec.stage)}
          <Btn sm kind="pri" icon="file" onClick={() => printIrrigationSlip(detRec, detData)}>
            {detRec.stage === 'settled' ? '打印水费结算单' : '打印配水调度令'}
          </Btn>
        </div>}>
        <div style={{ marginBottom: 16 }}>
          <Steps items={IRR_STEPS} cur={irrStepIndex(detRec.stage)} finished={detRec.stage === 'settled'} />
        </div>
        {detData.leakWarn && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <BizIcon n="alert" s={14} c="#ef4444" /> 当前渠系水利用系数 <b>{Number(detRec.canalEfficiency).toFixed(4)}</b> 低于 0.55 预警阈值，建议核查支渠/斗渠衬砌渗漏与淤积清障！
          </div>
        )}
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="渠系水利用系数" v={detRec.canalEfficiency > 0 ? Number(detRec.canalEfficiency).toFixed(4) : '--'} icon="activity"
            tone={detData.leakWarn ? 'red' : detRec.canalEfficiency >= 0.6 ? 'green' : 'orange'}
            sub="标杆 ≥ 0.60 · 预警 < 0.55" />
          <Stat k="沿程输水损耗" v={fmtVal(detData.lossWanM3, 2)} unit="万m³" icon="drop" tone="orange"
            sub={`引水 ${fmtVal(detRec.headIntakeWanM3, 1)} → 实配 ${fmtVal(detRec.terminalDeliveredWanM3, 1)}`} />
          <Stat k="应缴农业水费" v={fmtVal(detRec.totalWaterFeeWan, 2)} unit="万元" icon="money" tone="blue"
            sub={detData.excessWanM3 > 0 ? `含超定额 ${fmtVal(detData.excessWanM3, 2)} 万m³` : '定额内基础计价'} />
        </div>

        <Card title="渠首引水 → 末级斗口水量损耗分解" icon="layers" style={{ marginBottom: 14 }}>
          <div style={{ marginBottom: 8, fontSize: 13 }}>
            <span className="biz-muted">渠道层级路径：</span><b>{detRec.canalHierarchy}</b>
          </div>
          <div style={{ display: 'flex', height: 22, borderRadius: 11, overflow: 'hidden', background: '#e2e8f0', marginBottom: 8 }}>
            <div style={{ width: `${Math.min(100, Math.max(0, (detRec.canalEfficiency != null ? Number(detRec.canalEfficiency) : 0) * 100))}%`, background: detData.leakWarn ? '#ef4444' : '#10b981' }} />
            <div style={{ flex: 1, background: '#fca5a5' }} />
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
            <span>实配入田：<b>{fmtVal(detRec.terminalDeliveredWanM3, 2, ' 万m³')}</b>（{detRec.canalEfficiency > 0 ? `${(detRec.canalEfficiency * 100).toFixed(1)}%` : '--'}）</span>
            <span className="biz-muted">沿程渗漏与蒸发损耗：<b>{fmtVal(detData.lossWanM3, 2, ' 万m³')}</b></span>
          </div>
        </Card>

        <Card title="农业水价超定额累进加价核算明细" icon="money" style={{ marginBottom: 14 }}>
          <div className="biz-grid2" style={{ gap: 10, marginBottom: 10 }}>
            <div><span className="biz-muted">定额内水量 / 费用：</span>{fmtVal(detData.baseVolWanM3, 2, ' 万m³')} / {fmtVal(detData.baseFeeWan, 2, ' 万元')}</div>
            <div><span className="biz-muted">超定额水量 / 加价：</span>{fmtVal(detData.excessWanM3, 2, ' 万m³')} / {fmtVal(detData.excessFeeWan, 2, ' 万元')}</div>
            <div><span className="biz-muted">基础水价 / 累进倍率：</span>{fmtVal(detRec.baseWaterPrice, 4, ' 元/m³')} / {fmtVal(detRec.excessSurchargeRate, 2, ' 倍')}</div>
            <div><span className="biz-muted">作物 / 灌溉面积：</span>{detRec.cropType} / {fmtVal(detRec.irrAreaWanMu, 2, ' 万亩')}</div>
          </div>
          <div className="biz-alert" style={{ background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
            <b>核算公式：</b>{detData.feeFormula || '--'}
          </div>
        </Card>

        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>负责人：{detRec.managerName || '--'} · 旱情：{(DROUGHT_ST[detRec.droughtLevel] || [detRec.droughtLevel])[0]}</div>
          <div>{detRec.note || '暂无备注'}</div>
        </div>

        <div style={{ display: 'flex', gap: 8 }}>
          <Btn kind="pri" icon="file" onClick={() => printIrrigationSlip(detRec, detData)}>
            {detRec.stage === 'settled' ? '打印灌区水费结算单' : '打印灌区配水调度令'}
          </Btn>
          {canWrite && detRec.stage === 'planned' && (
            <Btn kind="ok" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/irrigations/${detRec.id}/advance`, { targetStage: 'irrigating' }), '已开启干支渠轮灌供水').then(x => { if (x) { q.reload(); onChanged(); det.reload() } })}>开闸启动轮灌</Btn>
          )}
          {canWrite && detRec.stage === 'irrigating' && (
            <Btn kind="ok" onClick={() => {
              setSettleRow(detRec)
              setSf({ headIntakeWanM3: String(detRec.headIntakeWanM3), terminalDeliveredWanM3: detRec.terminalDeliveredWanM3 > 0 ? String(detRec.terminalDeliveredWanM3) : '', note: detRec.note || '' })
            }}>办理计量结算</Btn>
          )}
        </div>
      </Drawer>
    )}

    {createOpen && (
      <Modal title="新建现代化灌区轮灌配水计划" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          const head = Number(cf.headIntakeWanM3)
          const quota = Number(cf.quotaWanM3)
          if (!cf.districtName.trim() || !cf.canalHierarchy.trim() || !cf.cropType.trim()) {
            return toast.err('灌区名称、干-支-斗路径和作物类型必填')
          }
          if (!Number.isFinite(head) || head <= 0) return toast.err('渠首引水量必须大于 0 万m³')
          run(() => biz.post('/t48-drain-hydro/irrigations', {
            plantId: pickPlantId(cf.plantId, plantId),
            districtName: cf.districtName.trim(),
            canalHierarchy: cf.canalHierarchy.trim(),
            cropType: cf.cropType.trim(),
            irrAreaWanMu: Number(cf.irrAreaWanMu),
            rotationRound: cf.rotationRound.trim(),
            headIntakeWanM3: head,
            quotaWanM3: Number.isFinite(quota) && quota >= 0 ? quota : head * 0.65,
            baseWaterPrice: Number(cf.baseWaterPrice),
            excessSurchargeRate: Number(cf.excessSurchargeRate),
            droughtLevel: cf.droughtLevel,
            managerName: cf.managerName.trim(),
            note: cf.note.trim(),
          }), '灌区轮灌计划已创建').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存计划</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属单位"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前单位" /></Field>
          <Field label="灌区名称" req><Input value={cf.districtName} onChange={v => setCf(s => ({ ...s, districtName: v }))} /></Field>
          <Field label="干-支-斗三级渠系路径" req full><Input value={cf.canalHierarchy} onChange={v => setCf(s => ({ ...s, canalHierarchy: v }))} placeholder="如：西干渠 → 二支渠 → 陆巷3#斗口" /></Field>
          <Field label="作物类型" req><Input value={cf.cropType} onChange={v => setCf(s => ({ ...s, cropType: v }))} /></Field>
          <Field label="轮灌轮次"><Input value={cf.rotationRound} onChange={v => setCf(s => ({ ...s, rotationRound: v }))} /></Field>
          <Field label="灌溉面积(万亩)"><Input type="number" step="0.01" value={cf.irrAreaWanMu} onChange={v => setCf(s => ({ ...s, irrAreaWanMu: v }))} /></Field>
          <Field label="旱情等级"><Select value={cf.droughtLevel} onChange={v => setCf(s => ({ ...s, droughtLevel: v }))} options={Object.entries(DROUGHT_ST).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="渠首引水量(万m³)" req><Input type="number" step="0.1" value={cf.headIntakeWanM3} onChange={v => setCf(s => ({ ...s, headIntakeWanM3: v }))} /></Field>
          <Field label="核定定额水量(万m³)"><Input type="number" step="0.1" value={cf.quotaWanM3} onChange={v => setCf(s => ({ ...s, quotaWanM3: v }))} /></Field>
          <Field label="基础水价(元/m³)"><Input type="number" step="0.01" value={cf.baseWaterPrice} onChange={v => setCf(s => ({ ...s, baseWaterPrice: v }))} /></Field>
          <Field label="超定额加价倍率"><Input type="number" step="0.1" value={cf.excessSurchargeRate} onChange={v => setCf(s => ({ ...s, excessSurchargeRate: v }))} /></Field>
          <Field label="负责人" full><Input value={cf.managerName} onChange={v => setCf(s => ({ ...s, managerName: v }))} placeholder="默认当前登录人" /></Field>
        </div>
      </Modal>
    )}

    {settleRow && (
      <Modal title={`灌区轮灌计量结算 · ${settleRow.planCode}`} onClose={() => setSettleRow(null)} footer={<>
        <Btn onClick={() => setSettleRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={() => {
          const head = Number(sf.headIntakeWanM3)
          const deliv = Number(sf.terminalDeliveredWanM3)
          if (!Number.isFinite(head) || head <= 0) return toast.err('渠首引水量必须大于 0')
          if (sf.terminalDeliveredWanM3 === '' || !Number.isFinite(deliv) || deliv <= 0) return toast.err('末级斗口实配水量必须大于 0')
          if (deliv > head) return toast.err('末级实配水量不得大于渠首引水量（违背水量守恒）')
          run(() => biz.post(`/t48-drain-hydro/irrigations/${settleRow.id}/advance`, {
            targetStage: 'settled',
            headIntakeWanM3: head,
            terminalDeliveredWanM3: deliv,
            note: sf.note.trim(),
          }), '已完成计量结算并生成累进水费').then(r => {
            if (r) {
              if (r.leakWarn) toast.err('注意：实测渠系水利用系数低于 0.55，已触发渗漏预警！')
              setSettleRow(null); q.reload(); onChanged(); det.reload()
            }
          })
        }}>确认结算</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          定额 {fmtVal(settleRow.quotaWanM3, 2, ' 万m³')} · 基础价 {fmtVal(settleRow.baseWaterPrice, 4, ' 元/m³')} · 超定额 {fmtVal(settleRow.excessSurchargeRate, 2, ' 倍')}。提交后服务端重算渠系利用系数与水费。
        </div>
        <div className="biz-form">
          <Field label="渠首引水量(万m³)" req><Input type="number" step="0.1" value={sf.headIntakeWanM3} onChange={v => setSf(s => ({ ...s, headIntakeWanM3: v }))} /></Field>
          <Field label="末级斗口实配水量(万m³)" req><Input type="number" step="0.1" value={sf.terminalDeliveredWanM3} onChange={v => setSf(s => ({ ...s, terminalDeliveredWanM3: v }))} /></Field>
          <Field label="结算备注" full><Area value={sf.note} onChange={v => setSf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </>
}

function RiverGatesPane({ plantId, setPlantId, canWrite, focusId, run, busy, onChanged }) {
  const [itemKind, setItemKind] = useState('')
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [closeRow, setCloseRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', itemKind: 'river_patrol', riverOrStationName: '', chiefOrMaintainer: '',
    issueOrTaskTitle: '', severity: 'medium', dueDate: '',
  })
  const [clf, setClf] = useState({ rectifyMeasure: '', photoVoucherNo: '', verifierName: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/river-gates', { plantId, itemKind, status, keyword }), [plantId, itemKind, status, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/river-gates/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || detailRow
  const detWo = detData.workOrder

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

  return <Card title="河湖长“四乱”巡河交办与闸泵站机电维养台账" icon="wrench" sub="点击行查看完整整改履历与关联工单；销号须填整改记录与复核影像编号" ext={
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
    <Table loading={q.loading} rows={rows} empty="暂无巡河或闸泵维养任务" onRow={setDetailRow}
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'itemCode', t: '任务编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.itemCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'itemKind', t: '类型', w: 132, r: r => <Tag c={r.itemKind === 'river_patrol' ? 'aqua' : 'purple'}>{RG_KIND[r.itemKind] || '--'}</Tag> },
        { k: 'riverOrStationName', t: '河道 / 闸泵站', w: 170 },
        { k: 'issueOrTaskTitle', t: '巡河问题 / 维养项目' },
        { k: 'chiefOrMaintainer', t: '河长 / 运维班组', w: 135, r: r => r.chiefOrMaintainer || '--' },
        { k: 'severity', t: '等级', w: 68, r: r => stTag(RG_SEV, r.severity) },
        { k: 'workOrderCode', t: '联动工单', w: 145, r: r => r.workOrderCode ? <Tag c="blue">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
        { k: 'status', t: '状态', w: 88, r: r => stTag(RG_ST, r.status) },
        { k: 'op', t: '操作', w: 115, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
          {r.status === 'open' && canWrite && (
            <Btn sm kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/river-gates/${r.id}/dispatch`, { createWorkOrder: true }), '已交办并生成工单').then(x => { if (x) { q.reload(); onChanged() } })}>交办派单</Btn>
          )}
          {r.status === 'processing' && canWrite && (
            <Btn sm kind="ok" onClick={() => { setCloseRow(r); setClf({ rectifyMeasure: r.rectifyMeasure || '', photoVoucherNo: r.photoVoucherNo || '', verifierName: '' }) }}>销号验收</Btn>
          )}
          {r.status === 'closed' && <span className="biz-muted">{r.verifierName || '--'}</span>}
        </div> },
      ]}
    />

    {detailRow && detRec && (
      <Drawer title={`河湖长/闸泵维养履历 · ${detRec.itemCode}`} width={760} onClose={() => setDetailRow(null)}
        sub={`${RG_KIND[detRec.itemKind] || '--'} · ${detRec.riverOrStationName}`} ext={stTag(RG_ST, detRec.status)}>
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">所属单位：</span>{detRec.plantName || '--'}</div>
          <div><span className="biz-muted">严重等级：</span>{stTag(RG_SEV, detRec.severity)}</div>
          <div><span className="biz-muted">河长 / 运维班组：</span>{detRec.chiefOrMaintainer || '--'}</div>
          <div><span className="biz-muted">巡查 / 维养日期：</span>{detRec.patrolOrMaintDate || '--'}</div>
          <div><span className="biz-muted">要求完成日期：</span>{detRec.dueDate || '--'}</div>
          <div><span className="biz-muted">现场复核影像编号：</span>{detRec.photoVoucherNo ? <Tag c="green">{detRec.photoVoucherNo}</Tag> : '--'}</div>
          <div><span className="biz-muted">验收销号人：</span>{detRec.verifierName || '--'}</div>
          <div><span className="biz-muted">关联工单编号：</span>{detRec.workOrderCode ? <Tag c="blue">{detRec.workOrderCode}</Tag> : '--'}</div>
        </div>
        <Card title="问题 / 维养项目描述" icon="clipboard" style={{ marginBottom: 12 }}>
          <div style={{ lineHeight: 1.75 }}>{detRec.issueOrTaskTitle || '--'}</div>
        </Card>
        <Card title="整改 / 机电维养记录与复核凭证" icon="checkCircle" style={{ marginBottom: 12 }}>
          <div style={{ lineHeight: 1.75 }}>{detRec.rectifyMeasure || '尚未填报整改/维养记录'}</div>
        </Card>
        {detWo && (
          <Card title="联动派发工单快照" icon="file" sub={detWo.code}>
            <div className="biz-grid2" style={{ gap: 8 }}>
              <div><span className="biz-muted">工单类型：</span>{detWo.type}</div>
              <div><span className="biz-muted">工单状态：</span>{detWo.status}</div>
              <div><span className="biz-muted">责任人：</span>{detWo.assignee || '--'}</div>
              <div><span className="biz-muted">派单人：</span>{detWo.creator || '--'}</div>
            </div>
          </Card>
        )}
      </Drawer>
    )}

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
          run(() => biz.post(`/t48-drain-hydro/river-gates/${closeRow.id}/close`, clf), '已完成销号验收').then(r => { if (r) { setCloseRow(null); q.reload(); onChanged(); det.reload() } })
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
