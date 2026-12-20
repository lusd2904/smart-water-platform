// T50-03：水务供应链招采多维评分比价矩阵、供应商 ABCD 绩效冻结与药剂 VMI 再订货点 ROP 智补引擎
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, toast,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  Check, BizChart, Loading, AttachPanel, fmtN, fmtT, today,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const SCM_CAT_OPTS = [
  { v: 'chemical', n: '药剂化工' },
  { v: 'equipment', n: '机电主机' },
  { v: 'meter_iot', n: '表计仪表' },
  { v: 'sludge_service', n: '污泥与外包服务' },
]
const SCM_CAT_META = {
  chemical: ['aqua', '药剂化工'],
  equipment: ['blue', '机电主机'],
  meter_iot: ['purple', '表计仪表'],
  sludge_service: ['orange', '污泥与外包服务'],
}

const BID_STATUS_OPTS = [
  { v: 'evaluating', n: '评审中（有效不足）' },
  { v: 'recommended', n: '已推荐待定标' },
  { v: 'awarded', n: '已定标归档' },
  { v: 'cancelled', n: '已作废' },
]
const BID_STATUS_META = {
  evaluating: ['orange', '评审中'],
  recommended: ['blue', '推荐待定标'],
  awarded: ['green', '已定标'],
  cancelled: ['gray', '已作废'],
}

const GRADE_OPTS = [
  { v: 'A', n: 'A级（≥88分）' },
  { v: 'B', n: 'B级（75~87.9分）' },
  { v: 'C', n: 'C级（60~74.9分）' },
  { v: 'D', n: 'D级（<60 自动冻结）' },
]
const GRADE_META = {
  A: ['green', 'A级 · 优选'],
  B: ['blue', 'B级 · 合格'],
  C: ['orange', 'C级 · 观察'],
  D: ['red', 'D级 · 冻结'],
}

const VMI_ALERT_OPTS = [
  { v: 'critical_low', n: '危急低位（低于安全天数）' },
  { v: 'rop_reorder', n: '触发再订货点 ROP' },
  { v: 'normal', n: '库存安全受控' },
]
const VMI_ALERT_META = {
  critical_low: ['red', '危急低位'],
  rop_reorder: ['orange', '触发 ROP 补货'],
  normal: ['green', '安全充足'],
}

function safeNum(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function fmtVal(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
}

function tagOf(dict, code) {
  const it = dict[code] || ['gray', code || '--']
  return <Tag c={it[0]} dot>{it[1]}</Tag>
}

function ScmPrintStyle() {
  return <style>{`
    .t50-scm-print { display: none; }
    .t50-weight-bar { display: flex; height: 22px; border-radius: 6px; overflow: hidden; font-size: 11.5px; font-weight: 600; color: #fff; text-align: center; line-height: 22px; }
    .t50-row-win { background: #f0fdf4 !important; }
    .t50-row-disq { background: #fef2f2 !important; color: #991b1b; }
    .t50-rop-meter { position: relative; height: 12px; background: #e2e8f0; border-radius: 6px; overflow: visible; width: 100%; }
    .t50-rop-fill { height: 100%; border-radius: 6px; transition: width .25s ease; }
    .t50-rop-line { position: absolute; top: -4px; bottom: -4px; width: 2px; background: #dc2626; }
    .t50-gate-note { border-radius: 8px; padding: 10px 12px; font-size: 12.5px; line-height: 1.55; margin-top: 8px; }
    .t50-gate-note.ok { background: #f0fdf4; border: 1px solid #86efac; color: #166534; }
    .t50-gate-note.warn { background: #fffbeb; border: 1px solid #fcd34d; color: #92400e; }
    .t50-gate-note.err { background: #fef2f2; border: 1px solid #fca5a5; color: #991b1b; }
    @media print {
      @page { size: A4 landscape; margin: 12mm; }
      .biz-top, .biz-side, .biz-tabs, .biz-filter, .biz-pager, .biz-btn, .biz-toast-box, .biz-x { display: none !important; }
      .biz-mask { position: static !important; background: transparent !important; display: block !important; }
      .biz-drawer { width: 100% !important; max-width: none !important; box-shadow: none !important; position: static !important; }
      .t50-scm-print { display: block !important; margin-bottom: 14px; padding-bottom: 8px; border-bottom: 2px solid #0f172a; }
    }
  `}</style>
}

function TankRopGauge({ current, rop, maxCap, alertLevel }) {
  const cap = maxCap > 0 ? maxCap : 1
  const curPct = Math.max(0, Math.min(100, (safeNum(current) / cap) * 100))
  const ropPct = Math.max(2, Math.min(98, (safeNum(rop) / cap) * 100))
  const barColor = alertLevel === 'critical_low' ? '#ef4444' : alertLevel === 'rop_reorder' ? '#f59e0b' : '#10b981'
  return (
    <div style={{ minWidth: 130 }}>
      <div className="t50-rop-meter" title={`当前 ${fmtVal(current)}t / ROP警戒线 ${fmtVal(rop)}t / 储罐上限 ${fmtVal(maxCap)}t`}>
        <div className="t50-rop-fill" style={{ width: `${curPct}%`, background: barColor }} />
        <div className="t50-rop-line" style={{ left: `${ropPct}%` }} />
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 10.5, color: '#64748b', marginTop: 4, ...NUM_STYLE }}>
        <span>{curPct.toFixed(0)}%</span>
        <span style={{ color: '#dc2626' }}>ROP {fmtVal(rop, 1)}t</span>
      </div>
    </div>
  )
}

export default function ScmBiddingVmiOps() {
  const { can, me } = useBiz() || { can: () => true, me: null }
  const canSupWrite = can('material.supplier.edit') || can('material.purchase.approve')
  const canBidWrite = can('material.purchase.apply') || can('material.purchase.approve') || can('material.supplier.edit')
  const canAward = can('material.purchase.approve') || can('material.supplier.edit')
  const canVmiWrite = can('material.txn') || can('material.purchase.apply') || can('material.item.edit')

  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'suppliers' ? 'suppliers' : rawTab === 'vmi' ? 'vmi' : 'biddings'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t50-eam-scm/overview', { plantId }), [plantId])
  const scm = ov.data?.scm || {}
  const charts = ov.data?.charts || {}
  const grades = scm.gradeCounts || {}

  // 左图：药剂当前库存 vs 再订货点 ROP 警戒线对比图
  const vmiChartOpt = useMemo(() => {
    const items = charts.vmiRopCompare || []
    if (!items.length) return null
    const slice = items.slice(0, 8)
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          if (!params?.length) return ''
          const row = slice[params[0].dataIndex]
          return `<b>${row.chemName}</b>（${row.specGrade || ''}）<br/>当前库存：<b>${fmtVal(row.currentStockT)} t</b><br/>再订货点 ROP：${fmtVal(row.ropPointT)} t<br/>储罐库容：${fmtVal(row.maxCapT)} t<br/>可支撑天数：<b>${fmtVal(row.daysOfSupply, 1)} 天</b>`
        },
      },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 50, right: 20, top: 46, bottom: 48 },
      xAxis: {
        type: 'category',
        data: slice.map(x => (x.chemName || '').slice(0, 6)),
        axisLabel: { fontSize: 11, rotate: 16 },
      },
      yAxis: { type: 'value', name: '吨(t)' },
      series: [
        {
          name: '当前库存(t)',
          type: 'bar',
          barMaxWidth: 26,
          data: slice.map(x => ({
            value: safeNum(x.currentStockT),
            itemStyle: {
              borderRadius: [4, 4, 0, 0],
              color: x.stockAlert === 'critical_low' ? '#ef4444' : x.stockAlert === 'rop_reorder' ? '#f59e0b' : '#10b981',
            },
          })),
        },
        {
          name: '再订货点 ROP(t)',
          type: 'line',
          symbolSize: 8,
          itemStyle: { color: '#dc2626' },
          lineStyle: { width: 2.2, type: 'dashed' },
          data: slice.map(x => safeNum(x.ropPointT)),
        },
      ],
    }
  }, [charts])

  // 右图：供应商 ABCD 等级分布与招采节资率图
  const supBidChartOpt = useMemo(() => {
    if (tab === 'suppliers') {
      const grs = charts.supplierGrades || []
      if (!grs.length) return null
      const colorMap = { A: '#10b981', B: '#1677ff', C: '#f59e0b', D: '#ef4444' }
      return {
        tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
        legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
        grid: { left: 48, right: 20, top: 46, bottom: 32 },
        xAxis: { type: 'category', data: grs.map(x => `${x.grade} 级供应商`) },
        yAxis: { type: 'value', name: '家数', minInterval: 1 },
        series: [{
          name: '供应商数量（家）',
          type: 'bar',
          barMaxWidth: 44,
          label: { show: true, position: 'top', formatter: '{c} 家' },
          data: grs.map(x => ({
            value: safeNum(x.count),
            itemStyle: { color: colorMap[x.grade] || '#64748b', borderRadius: [5, 5, 0, 0] },
          })),
        }],
      }
    }
    const bids = charts.bidSavings || []
    if (!bids.length) return null
    const slice = bids.slice(0, 7)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'cross' } },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 54, right: 50, top: 48, bottom: 44 },
      xAxis: { type: 'category', data: slice.map(x => x.bidCode.replace('BID-202612-', '#')), axisLabel: { fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '金额(万)' },
        { type: 'value', name: '节资率%' },
      ],
      series: [
        { name: '招标限价(万)', type: 'bar', yAxisIndex: 0, barMaxWidth: 18, itemStyle: { color: '#cbd5e1', borderRadius: [3, 3, 0, 0] }, data: slice.map(x => safeNum(x.budgetCapWan)) },
        { name: '推荐/中标价(万)', type: 'bar', yAxisIndex: 0, barMaxWidth: 18, itemStyle: { color: '#1677ff', borderRadius: [3, 3, 0, 0] }, data: slice.map(x => safeNum(x.winQuoteWan)) },
        { name: '节资率(%)', type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 7, itemStyle: { color: '#10b981' }, data: slice.map(x => safeNum(x.saveRatePct)) },
      ],
    }
  }, [charts, tab])

  return (
    <div>
      <ScmPrintStyle />
      <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
        <Stat k="合格供应商总数" v={safeNum(scm.supplierCount)} unit="家" icon="users" tone="blue"
          sub={`A:${safeNum(grades.A)} · B:${safeNum(grades.B)} · C:${safeNum(grades.C)}`} />
        <Stat k="D级冻结禁发单" v={safeNum(scm.frozenCount)} unit="家" icon="lock"
          tone={safeNum(scm.frozenCount) > 0 ? 'red' : 'green'}
          color={safeNum(scm.frozenCount) > 0 ? '#dc2626' : undefined}
          sub="自动拦截投标与补货" />
        <Stat k="招采项目 / 已定标" v={`${safeNum(scm.awardedCount)} / ${safeNum(scm.bidCount)}`} unit="项" icon="clipboard" tone="purple"
          sub="有效报价≥2家方可定标" />
        <Stat k="招采累计节资额" v={fmtVal(scm.totalSaveWan)} unit="万元" icon="trendDown" tone="green"
          sub={`平均节资率 ${fmtVal(scm.avgSaveRatePct, 2)}%`} />
        <Stat k="药剂 VMI 触发 ROP" v={safeNum(scm.vmiRopCount)} unit="项" icon="alert"
          tone={safeNum(scm.vmiCriticalCount) > 0 ? 'red' : safeNum(scm.vmiRopCount) > 0 ? 'orange' : 'green'}
          sub={`其中危急低位 ${safeNum(scm.vmiCriticalCount)} 项`} />
        <Stat k="建议补货预估金额" v={fmtVal(scm.totalSuggestedWan)} unit="万元" icon="box" tone="aqua"
          sub={`共监控 ${safeNum(scm.vmiCount)} 项药剂储罐`} />
      </div>

      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="药剂 VMI 当前库存 vs 再订货点 ROP 警戒线" icon="flask" sub="红虚线为再订货点 ROP，低于即触发补货建议">
          <BizChart option={vmiChartOpt} height={268} />
        </Card>
        <Card title={tab === 'suppliers' ? '合格供应商 ABCD 绩效等级分布' : '招采限价 vs 中标价与节资率对比'} icon="chart"
          sub={tab === 'suppliers' ? '综合分 < 60 分自动划入 D 级冻结' : '最低有效报价基准法自动核定节资成效'}>
          <BizChart option={supBidChartOpt} height={268} />
        </Card>
      </div>

      <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[
        { k: 'biddings', n: '招采比价多维评分决策矩阵', icon: 'layers', c: safeNum(scm.bidCount) || undefined },
        { k: 'suppliers', n: '供应商 ABCD 绩效与冻结', icon: 'users', c: safeNum(scm.frozenCount) || undefined },
        { k: 'vmi', n: '药剂 VMI 再订货点 ROP 智补引擎', icon: 'drop', c: safeNum(scm.vmiRopCount) || undefined },
      ]} />

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 10, marginBottom: 10, padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'biddings' && (
        <BiddingsPanel plants={plants} plantId={plantId} setPlantId={setPlantId} canBidWrite={canBidWrite} canAward={canAward} actorName={me?.name || me?.username || ''} focusId={focusId} onReloadOv={ov.reload} />
      )}
      {tab === 'suppliers' && (
        <SuppliersPanel plants={plants} plantId={plantId} setPlantId={setPlantId} canSupWrite={canSupWrite} focusId={focusId} onReloadOv={ov.reload} />
      )}
      {tab === 'vmi' && (
        <VmiStocksPanel plants={plants} plantId={plantId} setPlantId={setPlantId} canVmiWrite={canVmiWrite} focusId={focusId} onReloadOv={ov.reload} />
      )}
    </div>
  )
}

// ============================================================================
// Tab 1: 招采比价多维评分决策矩阵
// ============================================================================

function BiddingsPanel({ plants, plantId, setPlantId, canBidWrite, canAward, actorName, focusId, onReloadOv }) {
  const [category, setCategory] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [detailId, setDetailId] = useState(null)
  const [showCreate, setShowCreate] = useState(false)
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `biddings:${focusId}`) {
      focusedRef.current = `biddings:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(() => biz.get('/t50-eam-scm/biddings', {
    plantId, category, status, kw, page, size: PAGE_SIZE,
  }), [plantId, category, status, kw, page])
  const rows = st.data?.list || []
  const total = safeNum(st.data?.total)

  const handleExport = () => {
    if (!rows.length) return toast.err('当前页无数据可导出')
    exportCsv(
      `水务招采综合评分比价台账_${today()}.csv`,
      ['招标单号', '厂站', '项目名称', '类别', '最高限价(万)', '权重(技/商/价)', '推荐/中标供应商', '中标价(万)', '节资额(万)', '节资率(%)', '发起人', '审批人', '状态'],
      rows.map(r => [
        r.bidCode, r.plantName, r.bidTitle, SCM_CAT_META[r.category]?.[1] || r.category,
        r.budgetCapWan, `${r.weightTechPct}/${r.weightBizPct}/${r.weightPricePct}`,
        r.winnerName, r.winQuoteWan, r.saveAmountWan, r.saveRatePct,
        r.applicantName, r.approverName, BID_STATUS_META[r.bidStatus]?.[1] || r.bidStatus,
      ])
    )
  }

  return (
    <Card flush title="招采询比价多维评分决策台账" icon="layers" sub="三权重之和强制 100%，自动淘汰超限价与 D 级冻结供应商，定标须异人审批">
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={() => { st.reload(); onReloadOv() }}>刷新</Btn>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canBidWrite && <Btn sm kind="pri" icon="plus" onClick={() => setShowCreate(true)}>发起招采比价</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
          <Select value={category} onChange={v => { setPage(1); setCategory(v) }} all="全部品类" options={SCM_CAT_OPTS} />
          <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={BID_STATUS_OPTS} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="单号/项目名称/中标方" />
        </FilterBar>
      </div>

      <Table
        loading={st.loading}
        rows={rows}
        selected={focusId > 0 ? focusId : detailId}
        empty="暂无符合条件的招采比价项目"
        onRow={r => setDetailId(r.id)}
        columns={[
          { k: 'bidCode', t: '招标单号', w: 145, r: r => <b style={{ color: '#1677ff', ...NUM_STYLE }}>{r.bidCode}</b> },
          { k: 'bidTitle', t: '招标项目名称 / 厂站', w: 245, r: r => (
            <div>
              <div style={{ fontWeight: 600 }}>{r.bidTitle}</div>
              <div className="biz-muted" style={{ fontSize: 11.5 }}>{r.plantName || '--'} · 发起：{r.applicantName || '--'}</div>
            </div>
          ) },
          { k: 'category', t: '品类', w: 110, r: r => tagOf(SCM_CAT_META, r.category) },
          { k: 'weights', t: '权重 (技/商/价)', w: 122, r: r => (
            <span style={{ fontSize: 12, ...NUM_STYLE }}>{r.weightTechPct}% / {r.weightBizPct}% / {r.weightPricePct}%</span>
          ) },
          { k: 'budgetCapWan', t: '最高限价(万)', w: 108, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.budgetCapWan)}</span> },
          { k: 'winnerName', t: '推荐/中标单位', w: 165, r: r => r.winnerName ? <b style={{ color: '#059669' }}>{r.winnerName}</b> : <span className="biz-muted">暂无有效推荐</span> },
          { k: 'saveAmountWan', t: '节资额 / 节资率', w: 132, num: true, r: r => safeNum(r.winQuoteWan) > 0 ? (
            <div style={NUM_STYLE}>
              <b style={{ color: '#059669' }}>{fmtVal(r.saveAmountWan)} 万</b>
              <div className="biz-muted" style={{ fontSize: 11 }}>{fmtVal(r.saveRatePct, 2)}%</div>
            </div>
          ) : '--' },
          { k: 'bidStatus', t: '状态', w: 108, r: r => tagOf(BID_STATUS_META, r.bidStatus) },
          { k: 'op', t: '操作', w: 128, fixed: 'right', r: r => (
            <div onClick={e => e.stopPropagation()}>
              <Btn sm kind="pri" onClick={() => setDetailId(r.id)}>评分矩阵</Btn>
            </div>
          ) },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />

      {detailId && (
        <BiddingMatrixDrawer
          bidId={detailId}
          canBidWrite={canBidWrite}
          canAward={canAward}
          actorFallback={actorName}
          onClose={() => setDetailId(null)}
          onUpdated={() => { st.reload(); onReloadOv() }}
        />
      )}

      {showCreate && (
        <BiddingCreateModal
          plants={plants}
          onClose={() => setShowCreate(false)}
          onSaved={() => { setShowCreate(false); st.reload(); onReloadOv() }}
        />
      )}
    </Card>
  )
}

function BiddingMatrixDrawer({ bidId, canBidWrite, canAward, actorFallback, onClose, onUpdated }) {
  const st = useLoad(() => biz.get(`/t50-eam-scm/biddings/${bidId}/detail`), [bidId])
  const [awardNote, setAwardNote] = useState('')
  const [pickCode, setPickCode] = useState('')
  const [run, busy] = useAct()

  const d = st.data
  const b = d?.bidding
  const quotes = d?.quotes || []
  const actor = d?.actorName || actorFallback
  const isSamePerson = b && actor && String(b.applicantName || '').trim() === String(actor).trim()

  const doAward = async () => {
    if (!b) return
    const res = await run(() => biz.post(`/t50-eam-scm/biddings/${b.id}/award`, {
      winnerCode: pickCode || b.winnerCode,
      awardNote: awardNote.trim(),
    }))
    if (res) {
      toast.ok(`定标审批完成！中标单位：${res.bidding?.winnerName}，节资 ${fmtVal(res.bidding?.saveAmountWan)} 万元`)
      setAwardNote('')
      setPickCode('')
      st.reload()
      onUpdated()
    }
  }

  return (
    <Drawer
      width={840}
      title={b ? `招采综合评分比价矩阵 · ${b.bidCode}` : '招采综合评分比价矩阵'}
      sub={b ? `${b.bidTitle} ｜ ${b.plantName || '--'}` : undefined}
      onClose={onClose}
      ext={b && <Btn sm icon="file" onClick={() => window.print()}>打印《招采综合评分定标决议表》</Btn>}
      footer={b && (
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {canAward && b.bidStatus !== 'awarded' && b.bidStatus !== 'cancelled' && (
            <Btn kind="ok" icon="check" loading={busy} onClick={doAward}>
              核准异人定标
            </Btn>
          )}
        </>
      )}
    >
      {!d ? <Loading st={st} /> : (
        <div>
          <div className="t50-scm-print">
            <h2 style={{ margin: '0 0 6px', fontSize: 20 }}>水务集团招采综合评分定标决议表</h2>
            <div style={{ fontSize: 12, color: '#475569', display: 'flex', gap: 18, flexWrap: 'wrap' }}>
              <span>招标单号：{b.bidCode}</span>
              <span>项目名称：{b.bidTitle}</span>
              <span>最高限价：{fmtVal(b.budgetCapWan)} 万元</span>
              <span>发起人：{b.applicantName || '--'}</span>
              <span>审批人：{b.approverName || '待定标'}</span>
              <span>打印时间：{fmtT(new Date())}</span>
            </div>
          </div>

          <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 14 }}>
            <Stat k="最高招标限价" v={fmtVal(b.budgetCapWan)} unit="万元" tone="blue" sub={`有效 ${safeNum(d.validCount)} 家 / 淘汰 ${safeNum(d.disqualCount)} 家`} />
            <Stat k="推荐/中标报价" v={safeNum(b.winQuoteWan) > 0 ? fmtVal(b.winQuoteWan) : '--'} unit="万元" tone="aqua" sub={b.winnerName || '暂无有效推荐'} />
            <Stat k="核算节资额" v={safeNum(b.winQuoteWan) > 0 ? fmtVal(b.saveAmountWan) : '--'} unit="万元" tone="green" sub="限价 - 中标价" />
            <Stat k="综合节资率" v={safeNum(b.winQuoteWan) > 0 ? fmtVal(b.saveRatePct, 2) : '--'} unit="%" tone="purple" sub={BID_STATUS_META[b.bidStatus]?.[1] || b.bidStatus} />
          </div>

          <Card title="评标权重配置（技术 / 商务 / 价格）" icon="sliders" ext={tagOf(BID_STATUS_META, b.bidStatus)} style={{ marginBottom: 14 }}>
            <div className="t50-weight-bar">
              <div style={{ width: `${safeNum(b.weightTechPct)}%`, background: '#1677ff' }}>技术 {b.weightTechPct}%</div>
              <div style={{ width: `${safeNum(b.weightBizPct)}%`, background: '#8b5cf6' }}>商务 {b.weightBizPct}%</div>
              <div style={{ width: `${safeNum(b.weightPricePct)}%`, background: '#10b981' }}>价格 {b.weightPricePct}%</div>
            </div>
            <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 8 }}>
              价格分计算口径：最低有效报价基准法（PriceScore = 最低有效未淘汰报价 ÷ 当前报价 × 100）；超最高限价或属于 D 级冻结供应商的报价由服务端自动淘汰并归零得分。
            </div>
          </Card>

          <Card flush title="多供应商横向评分比价决策表" icon="list" style={{ marginBottom: 14 }}>
            <Table
              rowKey="supplierCode"
              rows={quotes}
              empty="暂无供应商报价数据"
              rowClass={q => q.disqualified ? 't50-row-disq' : q.isWinner ? 't50-row-win' : undefined}
              columns={[
                { k: 'supplierName', t: '投标供应商', w: 205, r: q => (
                  <div>
                    <div style={{ fontWeight: 600 }}>
                      {q.isWinner && !q.disqualified && <Tag c="green" style={{ marginRight: 4 }}>中标推荐</Tag>}
                      {q.supplierName}
                    </div>
                    <div className="biz-muted" style={{ fontSize: 11 }}>
                      {q.supplierCode} {q.ratingGrade ? `· ${q.ratingGrade}级` : ''} {q.frozenFlag ? '（已冻结）' : ''}
                    </div>
                  </div>
                ) },
                { k: 'quoteWan', t: '报价(万元)', w: 98, num: true, r: q => <b style={{ color: q.quoteWan > b.budgetCapWan ? '#dc2626' : '#0f172a', ...NUM_STYLE }}>{fmtVal(q.quoteWan)}</b> },
                { k: 'techScore', t: `技术(${b.weightTechPct}%)`, w: 86, num: true, r: q => <span style={NUM_STYLE}>{fmtVal(q.techScore, 1)}</span> },
                { k: 'bizScore', t: `商务(${b.weightBizPct}%)`, w: 86, num: true, r: q => <span style={NUM_STYLE}>{fmtVal(q.bizScore, 1)}</span> },
                { k: 'priceScore', t: `价格(${b.weightPricePct}%)`, w: 88, num: true, r: q => <span style={NUM_STYLE}>{q.disqualified ? '0.0' : fmtVal(q.priceScore, 2)}</span> },
                { k: 'totalScore', t: '综合总分', w: 88, num: true, r: q => <b style={{ color: q.disqualified ? '#dc2626' : q.isWinner ? '#059669' : '#1677ff', fontSize: 14, ...NUM_STYLE }}>{q.disqualified ? '淘汰' : fmtVal(q.totalScore, 2)}</b> },
                { k: 'status', t: '合规与淘汰说明', w: 170, r: q => q.disqualified ? (
                  <Tag c="red" dot>{q.reason || '已淘汰'}</Tag>
                ) : q.isWinner ? (
                  <Tag c="green" dot>综合第一推荐</Tag>
                ) : (
                  <Tag c="blue">有效参与评标</Tag>
                ) },
              ]}
            />
          </Card>

          <Card title="定标审批门禁与决议意见" icon="shield">
            <dl className="biz-desc" style={{ gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', marginBottom: 8 }}>
              <div><dt>招采发起人</dt><dd><b>{b.applicantName || '--'}</b></dd></div>
              <div><dt>定标审批人</dt><dd><b>{b.approverName || '待异人审批'}</b></dd></div>
              <div style={{ gridColumn: '1 / -1' }}><dt>定标/评审备注</dt><dd>{b.awardNote || '无'}</dd></div>
            </dl>

            {b.bidStatus === 'awarded' ? (
              <div className="t50-gate-note ok">
                已完成正式定标：中标供应商 <b>{b.winnerName}</b>（报价 {fmtVal(b.winQuoteWan)} 万元，较限价节约 {fmtVal(b.saveAmountWan)} 万元 / {fmtVal(b.saveRatePct, 2)}%）。
              </div>
            ) : (
              <>
                {safeNum(d.validCount) < 2 && (
                  <div className="t50-gate-note err">
                    硬门禁拦截提示：有效未淘汰供应商不足 2 家（当前仅 {safeNum(d.validCount)} 家有效），服务端将拦截定标请求（400），请补充邀请合格供应商参与比价。
                  </div>
                )}
                {isSamePerson && (
                  <div className="t50-gate-note warn">
                    异人审批提醒：当前登录账号（{actor}）与招采发起人（{b.applicantName}）相同，提交定标将被服务端拦截（400），请切换审批人账号复核。
                  </div>
                )}
                {canAward && (
                  <div style={{ marginTop: 12 }}>
                    <div className="biz-form biz-two">
                      <Field label="拟定标供应商（默认综合第一）">
                        <Select
                          value={pickCode || b.winnerCode || ''}
                          onChange={setPickCode}
                          options={quotes.filter(q => !q.disqualified).map(q => ({ v: q.supplierCode, n: `${q.supplierName}（${fmtVal(q.totalScore, 2)}分 / ${fmtVal(q.quoteWan)}万）` }))}
                        />
                      </Field>
                      <Field label="定标决议说明">
                        <Input value={awardNote} onChange={setAwardNote} placeholder="输入核准意见或授标依据" />
                      </Field>
                    </div>
                  </div>
                )}
              </>
            )}
          </Card>

          <div style={{ marginTop: 14 }}>
            <AttachPanel bizType="scm_bidding" bizId={b.id} plantId={b.plantId} canEdit={canBidWrite || canAward} title="佐证附件与影像留档" />
          </div>
        </div>
      )}
    </Drawer>
  )
}

function BiddingCreateModal({ plants, onClose, onSaved }) {
  const supLoad = useLoad(() => biz.get('/t50-eam-scm/suppliers', { size: 50 }), [])
  const sups = supLoad.data?.list || []
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    bidTitle: '',
    category: 'chemical',
    budgetCapWan: '150',
    weightTechPct: '50',
    weightBizPct: '20',
    weightPricePct: '30',
    awardNote: '',
  })
  const [quoteRows, setQuoteRows] = useState([
    { supplierCode: '', quoteWan: '132', techScore: '91', bizScore: '88' },
    { supplierCode: '', quoteWan: '128', techScore: '84', bizScore: '82' },
    { supplierCode: '', quoteWan: '156', techScore: '76', bizScore: '74' },
  ])
  const [run, busy] = useAct()

  const wSum = safeNum(f.weightTechPct) + safeNum(f.weightBizPct) + safeNum(f.weightPricePct)
  const wValid = Math.abs(wSum - 100) <= 0.01

  const updateQuote = (idx, patch) => {
    setQuoteRows(list => list.map((item, i) => i === idx ? { ...item, ...patch } : item))
  }

  const submit = async () => {
    if (!f.plantId) return toast.err('请选择归属厂站')
    if (!f.bidTitle.trim()) return toast.err('请填写招标项目名称')
    const prepared = quoteRows.map((q, i) => ({
      supplierCode: q.supplierCode || sups[i]?.supplierCode || '',
      quoteWan: safeNum(q.quoteWan),
      techScore: safeNum(q.techScore),
      bizScore: safeNum(q.bizScore),
    })).filter(q => q.supplierCode)
    if (!prepared.length) return toast.err('请至少选择 1 家报价供应商')
    const res = await run(() => biz.post('/t50-eam-scm/biddings', {
      plantId: Number(f.plantId),
      bidTitle: f.bidTitle.trim(),
      category: f.category,
      budgetCapWan: safeNum(f.budgetCapWan),
      weightTechPct: safeNum(f.weightTechPct),
      weightBizPct: safeNum(f.weightBizPct),
      weightPricePct: safeNum(f.weightPricePct),
      quotes: prepared,
      awardNote: f.awardNote,
    }))
    if (res) {
      toast.ok(`招采比价项目已生成（有效未淘汰 ${safeNum(res.validCount)} 家）`)
      onSaved()
    }
  }

  return (
    <Modal width={760} title="新建招采询比价多供应商评分项目" onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>生成综合评分矩阵</Btn>
    </>}>
      <div className="biz-form biz-two">
        <Field label="归属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="招采品类" req><Select value={f.category} onChange={v => setF(x => ({ ...x, category: v }))} options={SCM_CAT_OPTS} /></Field>
        <Field label="招标项目名称" req full><Input value={f.bidTitle} onChange={v => setF(x => ({ ...x, bidTitle: v }))} placeholder="如 2027年上半年液体PAC及助凝剂框架招标" /></Field>
        <Field label="最高招标限价（万元）" req><Input type="number" step="0.01" value={f.budgetCapWan} onChange={v => setF(x => ({ ...x, budgetCapWan: v }))} /></Field>
        <Field label="评标权重（技术 / 商务 / 价格 %）" req>
          <div style={{ display: 'flex', gap: 6 }}>
            <Input type="number" value={f.weightTechPct} onChange={v => setF(x => ({ ...x, weightTechPct: v }))} placeholder="技术" />
            <Input type="number" value={f.weightBizPct} onChange={v => setF(x => ({ ...x, weightBizPct: v }))} placeholder="商务" />
            <Input type="number" value={f.weightPricePct} onChange={v => setF(x => ({ ...x, weightPricePct: v }))} placeholder="价格" />
          </div>
        </Field>
      </div>
      <div className={`t50-gate-note ${wValid ? 'ok' : 'err'}`} style={{ marginBottom: 12 }}>
        当前三项权重合计：<b>{wSum.toFixed(1)}%</b>（硬门禁要求严格等于 100%，否则服务端拦截 400）
      </div>

      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
        <b style={{ fontSize: 13 }}>多供应商报价与分项打分明细（D 级冻结或超限价将自动淘汰）</b>
        <Btn sm icon="plus" onClick={() => setQuoteRows(l => [...l, { supplierCode: '', quoteWan: '120', techScore: '80', bizScore: '80' }])}>增加供应商</Btn>
      </div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {quoteRows.map((q, idx) => (
          <div key={idx} style={{ display: 'grid', gridTemplateColumns: '2.2fr 1fr 0.8fr 0.8fr auto', gap: 8, alignItems: 'center' }}>
            <Select
              value={q.supplierCode || sups[idx]?.supplierCode || ''}
              onChange={v => updateQuote(idx, { supplierCode: v })}
              options={sups.map(s => ({ v: s.supplierCode, n: `${s.supplierName}（${s.ratingGrade}级${s.frozenFlag ? '·冻结' : ''}）` }))}
            />
            <Input type="number" step="0.01" value={q.quoteWan} onChange={v => updateQuote(idx, { quoteWan: v })} placeholder="报价(万)" />
            <Input type="number" value={q.techScore} onChange={v => updateQuote(idx, { techScore: v })} placeholder="技术分" />
            <Input type="number" value={q.bizScore} onChange={v => updateQuote(idx, { bizScore: v })} placeholder="商务分" />
            <Btn sm icon="x" disabled={quoteRows.length <= 1} onClick={() => setQuoteRows(l => l.filter((_, i) => i !== idx))} />
          </div>
        ))}
      </div>
    </Modal>
  )
}

// ============================================================================
// Tab 2: 供应商 ABCD 绩效与冻结管理
// ============================================================================

function SuppliersPanel({ plants, plantId, setPlantId, canSupWrite, focusId, onReloadOv }) {
  const [category, setCategory] = useState('')
  const [grade, setGrade] = useState('')
  const [frozenOnly, setFrozenOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [showCreate, setShowCreate] = useState(false)
  const [rateTarget, setRateTarget] = useState(null)
  const focusedRef = useRef('')

  const st = useLoad(() => biz.get('/t50-eam-scm/suppliers', {
    category, grade, frozenOnly: frozenOnly ? 1 : '', kw, page, size: PAGE_SIZE,
  }), [category, grade, frozenOnly, kw, page])
  const rows = st.data?.list || []
  const total = safeNum(st.data?.total)

  useEffect(() => {
    if (focusId > 0 && rows.length > 0 && focusedRef.current !== `suppliers:${focusId}`) {
      const hit = rows.find(r => Number(r.id) === focusId)
      if (hit) {
        focusedRef.current = `suppliers:${focusId}`
        if (canSupWrite) setRateTarget(hit)
      }
    }
  }, [focusId, rows, canSupWrite])

  const handleExport = () => {
    if (!rows.length) return toast.err('当前页无数据可导出')
    exportCsv(
      `水务合格供应商ABCD绩效台账_${today()}.csv`,
      ['供应商编码', '名称', '品类', '信用代码', '质量(40%)', '交期(25%)', '价格(20%)', '售后(15%)', '加权总分', '评级', '是否冻结', '冻结原因', '年框额(万)', '联系人'],
      rows.map(r => [
        r.supplierCode, r.supplierName, SCM_CAT_META[r.category]?.[1] || r.category, r.creditCode,
        r.qualityScore, r.deliveryScore, r.priceScore, r.serviceScore, r.totalScore,
        r.ratingGrade, r.frozenFlag ? '是' : '否', r.freezeReason || '', r.annualContractWan, r.contactName,
      ])
    )
  }

  return (
    <Card flush title="合格供应商准入与四维年审 ABCD 冻结台账" icon="users" sub="质量 40% · 交期 25% · 价格 20% · 售后 15%，低于 60 分自动 D 级冻结禁发新单">
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={() => { st.reload(); onReloadOv() }}>刷新</Btn>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canSupWrite && <Btn sm kind="pri" icon="plus" onClick={() => setShowCreate(true)}>新增供应商</Btn>}
        </>}>
          <Select value={category} onChange={v => { setPage(1); setCategory(v) }} all="全部品类" options={SCM_CAT_OPTS} />
          <Select value={grade} onChange={v => { setPage(1); setGrade(v) }} all="全部等级" options={GRADE_OPTS} />
          <Check checked={frozenOnly} onChange={v => { setPage(1); setFrozenOnly(v) }}>仅看 D 级冻结</Check>
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="编码/名称/信用代码" />
        </FilterBar>
      </div>

      <Table
        loading={st.loading}
        rows={rows}
        selected={focusId > 0 ? focusId : rateTarget?.id}
        empty="暂无符合条件的供应商档案"
        rowClass={r => r.frozenFlag ? 't50-row-disq' : undefined}
        columns={[
          { k: 'supplierCode', t: '编码', w: 112, r: r => <b style={{ color: '#1677ff', ...NUM_STYLE }}>{r.supplierCode}</b> },
          { k: 'supplierName', t: '供应商名称 / 信用代码', w: 220, r: r => (
            <div>
              <div style={{ fontWeight: 600 }}>{r.supplierName}</div>
              <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{r.creditCode || '--'} · {r.contactName || '--'}</div>
            </div>
          ) },
          { k: 'category', t: '品类', w: 112, r: r => tagOf(SCM_CAT_META, r.category) },
          { k: 'dims', t: '四维评分（质/交/价/服）', w: 162, r: r => (
            <span style={{ fontSize: 12, ...NUM_STYLE }}>
              {fmtVal(r.qualityScore, 0)} / {fmtVal(r.deliveryScore, 0)} / {fmtVal(r.priceScore, 0)} / {fmtVal(r.serviceScore, 0)}
            </span>
          ) },
          { k: 'totalScore', t: '综合总分', w: 92, num: true, r: r => (
            <b style={{ fontSize: 14, color: safeNum(r.totalScore) < 60 ? '#dc2626' : safeNum(r.totalScore) >= 88 ? '#059669' : '#1677ff', ...NUM_STYLE }}>
              {fmtVal(r.totalScore, 2)}
            </b>
          ) },
          { k: 'ratingGrade', t: 'ABCD 评级', w: 114, r: r => tagOf(GRADE_META, r.ratingGrade) },
          { k: 'annualContractWan', t: '年框额(万)', w: 98, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.annualContractWan, 0)}</span> },
          { k: 'freezeReason', t: '冻结/备注', w: 205, r: r => r.frozenFlag ? (
            <span style={{ color: '#b91c1c', fontSize: 12 }}><BizIcon n="lock" s={12} style={{ verticalAlign: -2, marginRight: 4 }} />{r.freezeReason || 'D级自动冻结'}</span>
          ) : <span className="biz-muted">准入正常</span> },
          { k: 'op', t: '操作', w: 112, fixed: 'right', r: r => canSupWrite ? (
            <Btn sm kind="soft" onClick={() => setRateTarget(r)}>年审评分</Btn>
          ) : <span className="biz-muted">只读</span> },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />

      {showCreate && (
        <SupplierModal
          plants={plants}
          onClose={() => setShowCreate(false)}
          onSaved={() => { setShowCreate(false); st.reload(); onReloadOv() }}
        />
      )}

      {rateTarget && (
        <SupplierModal
          plants={plants}
          editing={rateTarget}
          onClose={() => setRateTarget(null)}
          onSaved={() => { setRateTarget(null); st.reload(); onReloadOv() }}
        />
      )}
    </Card>
  )
}

function SupplierModal({ plants, editing, onClose, onSaved }) {
  const isRate = !!editing
  const [f, setF] = useState({
    supplierCode: editing?.supplierCode || '',
    plantId: editing ? String(editing.plantId ?? 0) : '0',
    supplierName: editing?.supplierName || '',
    category: editing?.category || 'chemical',
    creditCode: editing?.creditCode || '',
    qualityScore: String(editing?.qualityScore ?? 85),
    deliveryScore: String(editing?.deliveryScore ?? 85),
    priceScore: String(editing?.priceScore ?? 82),
    serviceScore: String(editing?.serviceScore ?? 84),
    annualContractWan: String(editing?.annualContractWan ?? 120),
    contactName: editing?.contactName || '',
    freezeReason: editing?.freezeReason || '',
  })
  const [run, busy] = useAct()

  const q = safeNum(f.qualityScore), d = safeNum(f.deliveryScore), p = safeNum(f.priceScore), s = safeNum(f.serviceScore)
  const total = q * 0.40 + d * 0.25 + p * 0.20 + s * 0.15
  const previewGrade = total >= 88 ? 'A' : total >= 75 ? 'B' : total >= 60 ? 'C' : 'D'

  const submit = async () => {
    if (!isRate && !f.supplierName.trim()) return toast.err('请填写供应商名称')
    const url = isRate ? `/t50-eam-scm/suppliers/${editing.id}/rate` : '/t50-eam-scm/suppliers'
    const payload = isRate ? {
      qualityScore: q, deliveryScore: d, priceScore: p, serviceScore: s, freezeReason: f.freezeReason,
    } : {
      ...f,
      plantId: Number(f.plantId),
      qualityScore: q, deliveryScore: d, priceScore: p, serviceScore: s,
      annualContractWan: safeNum(f.annualContractWan),
    }
    const res = await run(() => biz.post(url, payload))
    if (res) {
      toast.ok(`已保存评级：${res.ratingGrade} 级（${fmtVal(res.totalScore, 2)} 分）${res.frozenFlag ? '，已触发自动冻结' : ''}`)
      onSaved()
    }
  }

  return (
    <Modal width={600} title={isRate ? `四维绩效年审复评 · ${editing.supplierName}` : '新增合格供应商档案'} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind={previewGrade === 'D' ? 'danger' : 'pri'} loading={busy} onClick={submit}>
        {previewGrade === 'D' ? '确认评定并自动冻结' : '保存评级'}
      </Btn>
    </>}>
      <div className="biz-form biz-two">
        {!isRate && <>
          <Field label="供应商名称" req full><Input value={f.supplierName} onChange={v => setF(x => ({ ...x, supplierName: v }))} placeholder="企业全称" /></Field>
          <Field label="供应商编码（留空自动）"><Input value={f.supplierCode} onChange={v => setF(x => ({ ...x, supplierCode: v }))} placeholder="如 SUP-SZ-015" /></Field>
          <Field label="主营品类" req><Select value={f.category} onChange={v => setF(x => ({ ...x, category: v }))} options={SCM_CAT_OPTS} /></Field>
          <Field label="统一社会信用代码"><Input value={f.creditCode} onChange={v => setF(x => ({ ...x, creditCode: v }))} /></Field>
          <Field label="归属范围">
            <Select value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} options={[{ v: '0', n: '集团共享准入' }, ...plants.map(pl => ({ v: String(pl.id), n: pl.shortName || pl.name }))]} />
          </Field>
          <Field label="年框合同额（万元）"><Input type="number" value={f.annualContractWan} onChange={v => setF(x => ({ ...x, annualContractWan: v }))} /></Field>
          <Field label="业务联系人"><Input value={f.contactName} onChange={v => setF(x => ({ ...x, contactName: v }))} /></Field>
        </>}
        <Field label="质量分（0-100，权重 40%）" req><Input type="number" value={f.qualityScore} onChange={v => setF(x => ({ ...x, qualityScore: v }))} /></Field>
        <Field label="交期及时率分（权重 25%）" req><Input type="number" value={f.deliveryScore} onChange={v => setF(x => ({ ...x, deliveryScore: v }))} /></Field>
        <Field label="价格竞争力分（权重 20%）" req><Input type="number" value={f.priceScore} onChange={v => setF(x => ({ ...x, priceScore: v }))} /></Field>
        <Field label="售后响应分（权重 15%）" req><Input type="number" value={f.serviceScore} onChange={v => setF(x => ({ ...x, serviceScore: v }))} /></Field>
        <Field label="冻结/考核说明（D级建议必填）" full><Area rows={2} value={f.freezeReason} onChange={v => setF(x => ({ ...x, freezeReason: v }))} placeholder="如抽检合格率不达标或交期严重延误情况" /></Field>
      </div>
      <div className={`t50-gate-note ${previewGrade === 'D' ? 'err' : previewGrade === 'C' ? 'warn' : 'ok'}`}>
        加权总分预判：<b style={NUM_STYLE}>{total.toFixed(2)} 分 → {previewGrade} 级</b>
        {previewGrade === 'D' && ' ｜ 低于 60 分红线，保存后将自动冻结并禁止参与招采与药剂补货！'}
      </div>
    </Modal>
  )
}

// ============================================================================
// Tab 3: 药剂 VMI 再订货点 ROP 智补引擎
// ============================================================================

function VmiStocksPanel({ plants, plantId, setPlantId, canVmiWrite, focusId, onReloadOv }) {
  const [alertFilter, setAlertFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [repTarget, setRepTarget] = useState(null)
  const [showCreate, setShowCreate] = useState(false)
  const focusedRef = useRef('')

  const st = useLoad(() => biz.get('/t50-eam-scm/vmi-stocks', {
    plantId, alert: alertFilter, kw, page, size: PAGE_SIZE,
  }), [plantId, alertFilter, kw, page])
  const rows = st.data?.list || []
  const total = safeNum(st.data?.total)

  useEffect(() => {
    if (focusId > 0 && rows.length > 0 && focusedRef.current !== `vmi:${focusId}`) {
      const hit = rows.find(r => Number(r.id) === focusId)
      if (hit) {
        focusedRef.current = `vmi:${focusId}`
        if (canVmiWrite) setRepTarget(hit)
      }
    }
  }, [focusId, rows, canVmiWrite])

  const handleExport = () => {
    if (!rows.length) return toast.err('当前页无数据可导出')
    exportCsv(
      `水务药剂VMI再订货点智补台账_${today()}.csv`,
      ['编码', '厂站', '药剂名称', '规格', '供应商', '当前库存(t)', '日均耗量(t/d)', '提前期(天)', '安全天数(天)', '再订货点ROP(t)', '最大库容(t)', '可用天数', '建议补货量(t)', '在途(t)', '预警状态'],
      rows.map(r => [
        r.stockCode, r.plantName, r.chemName, r.specGrade, r.supplierName,
        r.currentStockT, r.avgDailyUseT, r.leadTimeDays, r.safetyDays, r.ropPointT,
        r.maxCapT, r.daysOfSupply, r.suggestedOrderT, r.pendingOrderT,
        VMI_ALERT_META[r.stockAlert]?.[1] || r.stockAlert,
      ])
    )
  }

  return (
    <Card flush title="药剂 VMI 安全库存与再订货点（ROP）智补台账" icon="drop" sub="ROP = 日均耗量 × (提前期 + 安全天数)，补货自动校验储罐库容与供应商冻结状态">
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={() => { st.reload(); onReloadOv() }}>刷新</Btn>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canVmiWrite && <Btn sm kind="pri" icon="plus" onClick={() => setShowCreate(true)}>新增药剂储罐</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
          <Select value={alertFilter} onChange={v => { setPage(1); setAlertFilter(v) }} all="全部库存状态" options={VMI_ALERT_OPTS} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="药剂/规格/供应商" />
        </FilterBar>
      </div>

      <Table
        loading={st.loading}
        rows={rows}
        selected={focusId > 0 ? focusId : repTarget?.id}
        empty="暂无药剂 VMI 库存监控条目"
        rowClass={r => r.stockAlert === 'critical_low' ? 't50-row-disq' : undefined}
        columns={[
          { k: 'chemName', t: '药剂 / 厂站与规格', w: 205, r: r => (
            <div>
              <div style={{ fontWeight: 600 }}>{r.chemName}</div>
              <div className="biz-muted" style={{ fontSize: 11.5 }}>{r.plantName || '--'} · {r.specGrade}</div>
            </div>
          ) },
          { k: 'supplierName', t: '绑定供应商', w: 165, r: r => (
            <div>
              <div style={{ fontSize: 12.5 }}>{r.supplierName || '--'}</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>{r.supplierCode}</div>
            </div>
          ) },
          { k: 'gauge', t: '液位与 ROP 红线', w: 150, r: r => (
            <TankRopGauge current={r.currentStockT} rop={r.ropPointT} maxCap={r.maxCapT} alertLevel={r.stockAlert} />
          ) },
          { k: 'currentStockT', t: '当前 / 最大(t)', w: 112, num: true, r: r => (
            <div style={NUM_STYLE}>
              <b>{fmtVal(r.currentStockT, 1)}</b> / {fmtVal(r.maxCapT, 0)}
              {safeNum(r.pendingOrderT) > 0 && <div style={{ fontSize: 11, color: '#1677ff' }}>在途 +{fmtVal(r.pendingOrderT, 1)}t</div>}
            </div>
          ) },
          { k: 'daysOfSupply', t: '可用天数', w: 92, num: true, r: r => (
            <b style={{ color: r.stockAlert === 'critical_low' ? '#dc2626' : r.stockAlert === 'rop_reorder' ? '#d97706' : '#059669', ...NUM_STYLE }}>
              {fmtVal(r.daysOfSupply, 1)} 天
            </b>
          ) },
          { k: 'suggestedOrderT', t: '建议补货量', w: 110, num: true, r: r => safeNum(r.suggestedOrderT) > 0 ? (
            <div style={NUM_STYLE}>
              <b style={{ color: '#1677ff' }}>{fmtVal(r.suggestedOrderT, 2)} t</b>
              <div className="biz-muted" style={{ fontSize: 11 }}>约 {fmtVal(r.suggestedOrderT * r.unitPriceYuanT / 10000, 2)}万</div>
            </div>
          ) : <span className="biz-muted">无需补货</span> },
          { k: 'stockAlert', t: '库存预警 / 采购单号', w: 152, r: r => (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
              {tagOf(VMI_ALERT_META, r.stockAlert)}
              {r.lastPurchaseCode && <Tag c={r.stockAlert === 'normal' ? 'green' : 'blue'}>{r.lastPurchaseCode}</Tag>}
            </div>
          ) },
          { k: 'op', t: '操作', w: 122, fixed: 'right', r: r => canVmiWrite ? (
            <Btn sm kind={r.stockAlert === 'normal' ? 'soft' : 'pri'} onClick={() => setRepTarget(r)}>安全补货</Btn>
          ) : <span className="biz-muted">只读</span> },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />

      {repTarget && (
        <VmiReplenishModal
          stock={repTarget}
          onClose={() => setRepTarget(null)}
          onDone={() => { setRepTarget(null); st.reload(); onReloadOv() }}
        />
      )}

      {showCreate && (
        <VmiCreateModal
          plants={plants}
          onClose={() => setShowCreate(false)}
          onSaved={() => { setShowCreate(false); st.reload(); onReloadOv() }}
        />
      )}
    </Card>
  )
}

function VmiReplenishModal({ stock, onClose, onDone }) {
  const supLoad = useLoad(() => biz.get('/t50-eam-scm/suppliers', { category: 'chemical', size: 50 }), [])
  const sups = supLoad.data?.list || []
  const defaultQty = safeNum(stock.suggestedOrderT) > 0 ? safeNum(stock.suggestedOrderT) : Math.max(0, stock.maxCapT * 0.85 - stock.currentStockT - stock.pendingOrderT)
  const [supplierCode, setSupplierCode] = useState(stock.supplierCode || '')
  const [orderQtyT, setOrderQtyT] = useState(defaultQty > 0 ? defaultQty.toFixed(2) : '5')
  const [receiveNow, setReceiveNow] = useState(false)
  const [note, setNote] = useState('')
  const [run, busy] = useAct()

  const pickedSup = sups.find(s => s.supplierCode === supplierCode)
  const isFrozenSup = pickedSup ? (pickedSup.frozenFlag || pickedSup.ratingGrade === 'D') : false
  const qty = safeNum(orderQtyT)
  const projected = safeNum(stock.currentStockT) + safeNum(stock.pendingOrderT) + qty
  const overCap = projected > safeNum(stock.maxCapT) + 0.001
  const remainCap = Math.max(0, safeNum(stock.maxCapT) - safeNum(stock.currentStockT) - safeNum(stock.pendingOrderT))
  const estCostWan = qty * safeNum(stock.unitPriceYuanT) / 10000

  const submit = async () => {
    if (qty <= 0) return toast.err('补货下单量必须大于 0 吨')
    const res = await run(() => biz.post(`/t50-eam-scm/vmi-stocks/${stock.id}/replenish`, {
      orderQtyT: qty,
      supplierCode,
      receiveNow,
      note: note.trim(),
    }))
    if (res) {
      toast.ok(`补货指令已下达（${res.receiveMode} ${fmtVal(res.orderQtyT)} t，预估 ${fmtVal(res.estCostWan)} 万元）`)
      onDone()
    }
  }

  return (
    <Modal width={580} title={`药剂 VMI 安全补货下单 · ${stock.chemName}`} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>提交补货单</Btn>
    </>}>
      <div style={{ fontSize: 13, marginBottom: 12, color: '#334155', lineHeight: 1.65 }}>
        厂站：<b>{stock.plantName || '--'}</b> ｜ 规格：{stock.specGrade}<br />
        当前库存：<b style={NUM_STYLE}>{fmtVal(stock.currentStockT)} t</b> ｜ 在途：<b style={NUM_STYLE}>{fmtVal(stock.pendingOrderT)} t</b> ｜ 储罐上限：<b style={NUM_STYLE}>{fmtVal(stock.maxCapT)} t</b>（最大可补 <b>{fmtVal(remainCap)} t</b>）
      </div>
      <div className="biz-form biz-two">
        <Field label="配送供应商" req full>
          <Select
            value={supplierCode}
            onChange={setSupplierCode}
            options={sups.length ? sups.map(s => ({ v: s.supplierCode, n: `${s.supplierName}（${s.ratingGrade}级${s.frozenFlag ? '·已冻结禁发' : ''}）` })) : [{ v: stock.supplierCode, n: stock.supplierName || stock.supplierCode }]}
          />
        </Field>
        <Field label="本次补货量（吨）" req>
          <Input type="number" step="0.1" value={orderQtyT} onChange={setOrderQtyT} />
        </Field>
        <Field label="预估采购金额（万元）">
          <div style={{ padding: '7px 10px', background: '#f8fafc', borderRadius: 6, fontWeight: 700, color: '#1677ff', ...NUM_STYLE }}>
            {fmtVal(estCostWan)} 万元
          </div>
        </Field>
        <Field label="入库方式" full>
          <Check checked={receiveNow} onChange={setReceiveNow}>立即确认到罐入库（否则计入在途订单）</Check>
        </Field>
        <Field label="补货说明" full>
          <Area rows={2} value={note} onChange={setNote} placeholder="配送窗口期、槽车压力及卸药安全交底要求" />
        </Field>
      </div>
      {isFrozenSup && (
        <div className="t50-gate-note err">
          冻结供应商拦截预警：当前所选供应商处于 D 级冻结状态，服务端将拦截补货单（400），请先切换至 A/B/C 级合格供应商。
        </div>
      )}
      {overCap && (
        <div className="t50-gate-note err">
          超库容拦截预警：补货后预计总量 <b>{fmtVal(projected)} t</b> 超过储罐最大库容 <b>{fmtVal(stock.maxCapT)} t</b>，请调减至 <b>{fmtVal(remainCap)} t</b> 以内。
        </div>
      )}
      {!isFrozenSup && !overCap && (
        <div className="t50-gate-note ok">
          安全校核通过：补货后预计总量 <b>{fmtVal(projected)} t</b>（库容占用 {stock.maxCapT > 0 ? (projected / stock.maxCapT * 100).toFixed(1) : '0.0'}%）。
        </div>
      )}
    </Modal>
  )
}

function VmiCreateModal({ plants, onClose, onSaved }) {
  const supLoad = useLoad(() => biz.get('/t50-eam-scm/suppliers', { category: 'chemical', size: 50 }), [])
  const sups = supLoad.data?.list || []
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    chemName: '',
    specGrade: '10%液体食品级',
    supplierCode: '',
    currentStockT: '12',
    avgDailyUseT: '2.5',
    leadTimeDays: '3',
    safetyDays: '7',
    maxCapT: '60',
    unitPriceYuanT: '920',
  })
  const [run, busy] = useAct()

  const ropPreview = safeNum(f.avgDailyUseT) * (safeNum(f.leadTimeDays) + safeNum(f.safetyDays))

  const submit = async () => {
    if (!f.plantId) return toast.err('请选择厂站')
    if (!f.chemName.trim()) return toast.err('请填写药剂名称')
    const res = await run(() => biz.post('/t50-eam-scm/vmi-stocks', {
      plantId: Number(f.plantId),
      chemName: f.chemName.trim(),
      specGrade: f.specGrade.trim(),
      supplierCode: f.supplierCode || sups[0]?.supplierCode || '',
      currentStockT: safeNum(f.currentStockT),
      avgDailyUseT: safeNum(f.avgDailyUseT),
      leadTimeDays: safeNum(f.leadTimeDays),
      safetyDays: safeNum(f.safetyDays),
      maxCapT: safeNum(f.maxCapT),
      unitPriceYuanT: safeNum(f.unitPriceYuanT),
    }))
    if (res) {
      toast.ok(`药剂 VMI 监控条目已创建，计算再订货点 ROP = ${fmtVal(res.ropPointT)} t`)
      onSaved()
    }
  }

  return (
    <Modal width={620} title="新增药剂 VMI 智能库存监控储罐" onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>保存并启用 ROP 预警</Btn>
    </>}>
      <div className="biz-form biz-two">
        <Field label="归属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="药剂名称" req><Input value={f.chemName} onChange={v => setF(x => ({ ...x, chemName: v }))} placeholder="如 聚合氯化铝 PAC" /></Field>
        <Field label="规格等级"><Input value={f.specGrade} onChange={v => setF(x => ({ ...x, specGrade: v }))} /></Field>
        <Field label="绑定供应商">
          <Select value={f.supplierCode || sups[0]?.supplierCode || ''} onChange={v => setF(x => ({ ...x, supplierCode: v }))}
            options={sups.map(s => ({ v: s.supplierCode, n: `${s.supplierName}（${s.ratingGrade}级）` }))} />
        </Field>
        <Field label="当前库存（吨）" req><Input type="number" step="0.1" value={f.currentStockT} onChange={v => setF(x => ({ ...x, currentStockT: v }))} /></Field>
        <Field label="储罐最大库容（吨）" req><Input type="number" step="0.1" value={f.maxCapT} onChange={v => setF(x => ({ ...x, maxCapT: v }))} /></Field>
        <Field label="近30日日均耗量（t/d）" req><Input type="number" step="0.1" value={f.avgDailyUseT} onChange={v => setF(x => ({ ...x, avgDailyUseT: v }))} /></Field>
        <Field label="采购配送提前期（天）" req><Input type="number" step="0.5" value={f.leadTimeDays} onChange={v => setF(x => ({ ...x, leadTimeDays: v }))} /></Field>
        <Field label="安全储备天数（天）" req><Input type="number" step="0.5" value={f.safetyDays} onChange={v => setF(x => ({ ...x, safetyDays: v }))} /></Field>
        <Field label="合同单价（元/吨）"><Input type="number" step="1" value={f.unitPriceYuanT} onChange={v => setF(x => ({ ...x, unitPriceYuanT: v }))} /></Field>
      </div>
      <div className="t50-gate-note ok">
        预估再订货点 ROP：<b style={NUM_STYLE}>{ropPreview.toFixed(2)} 吨</b>（公式：日均耗量 × (提前期 + 安全储备天数)）。
      </div>
    </Modal>
  )
}
