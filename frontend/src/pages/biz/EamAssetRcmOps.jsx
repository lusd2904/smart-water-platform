// T50-03：EAM 固定资产全生命周期折旧卡片/大修资本化（CAS 4）+ RCM 旋转机械可靠性与油液铁谱预测
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, toast,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, Loading, AttachPanel, fmtN, fmtT, today, thisMonth,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const ASSET_CAT_OPTS = [
  { v: 'process_equip', n: '工艺主机' },
  { v: 'power_equip', n: '变配电设备' },
  { v: 'pipe_civil', n: '构筑物与管网' },
  { v: 'instrument_it', n: '仪表自控' },
]
const ASSET_CAT_META = {
  process_equip: ['blue', '工艺主机'],
  power_equip: ['purple', '变配电设备'],
  pipe_civil: ['aqua', '构筑物与管网'],
  instrument_it: ['green', '仪表自控'],
}

const DEP_METHOD_OPTS = [
  { v: 'straight_line', n: '年限平均法（直线法）' },
  { v: 'double_declining', n: '双倍余额递减法' },
]
const DEP_METHOD_LABEL = {
  straight_line: '年限平均法',
  double_declining: '双倍余额递减法',
}

const ASSET_STATUS_OPTS = [
  { v: 'in_use', n: '在用运行' },
  { v: 'idle', n: '封存备用' },
  { v: 'capital_repair', n: '资本化大修' },
  { v: 'scrapped', n: '已报废' },
]
const ASSET_STATUS_META = {
  in_use: ['green', '在用运行'],
  idle: ['gray', '封存备用'],
  capital_repair: ['orange', '资本化大修'],
  scrapped: ['red', '已报废'],
}

const RCM_GRADE_OPTS = [
  { v: 'D_immediate_stop', n: 'D级 · 立即停机' },
  { v: 'C_plan_overhaul', n: 'C级 · 计划检修' },
  { v: 'B_watch', n: 'B级 · 加密监测' },
  { v: 'A_normal', n: 'A级 · 运行健康' },
]
const RCM_GRADE_META = {
  A_normal: ['green', 'A级 · 运行健康'],
  B_watch: ['blue', 'B级 · 加密监测'],
  C_plan_overhaul: ['orange', 'C级 · 计划检修'],
  D_immediate_stop: ['red', 'D级 · 立即停机'],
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

function EamPrintStyle() {
  return <style>{`
    .t50-print-sheet { display: none; }
    .t50-light-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
    .t50-light-card { border: 1px solid #e2e8f0; border-radius: 10px; padding: 12px 14px; background: #fff; }
    .t50-light-card.is-danger { border-color: #fca5a5; background: #fef2f2; }
    .t50-light-card.is-warn { border-color: #fcd34d; background: #fffbeb; }
    .t50-light-card.is-ok { border-color: #86efac; background: #f0fdf4; }
    .t50-lamp { width: 10px; height: 10px; border-radius: 50%; display: inline-block; margin-right: 6px; }
    .t50-lamp.danger { background: #dc2626; box-shadow: 0 0 0 3px rgba(220,38,38,.18); }
    .t50-lamp.warn { background: #d97706; box-shadow: 0 0 0 3px rgba(217,119,6,.18); }
    .t50-lamp.ok { background: #16a34a; box-shadow: 0 0 0 3px rgba(22,163,74,.18); }
    .t50-dep-track { height: 12px; border-radius: 6px; background: #e2e8f0; overflow: hidden; position: relative; }
    .t50-dep-fill { height: 100%; border-radius: 6px; background: linear-gradient(90deg, #1677ff, #0ea5e9); transition: width .25s ease; }
    .t50-formula-box { background: #f8fafc; border: 1px solid #dbeafe; border-left: 3px solid #1677ff; border-radius: 8px; padding: 10px 14px; font-size: 12.5px; color: #1e293b; line-height: 1.6; }
    .t50-gate-box { border-radius: 8px; padding: 10px 12px; font-size: 12.5px; line-height: 1.55; margin-top: 8px; }
    .t50-gate-box.pass { background: #f0fdf4; border: 1px solid #86efac; color: #166534; }
    .t50-gate-box.fail { background: #fef2f2; border: 1px solid #fca5a5; color: #991b1b; }
    @media print {
      @page { size: A4 portrait; margin: 12mm; }
      .biz-top, .biz-side, .biz-tabs, .biz-filter, .biz-pager, .biz-btn, .biz-toast-box, .biz-x { display: none !important; }
      .biz-mask { position: static !important; background: transparent !important; display: block !important; }
      .biz-drawer { width: 100% !important; max-width: none !important; box-shadow: none !important; position: static !important; }
      .t50-print-sheet { display: block !important; margin-bottom: 14px; padding-bottom: 8px; border-bottom: 2px solid #0f172a; }
    }
  `}</style>
}

function DepProgressBar({ done, total, salvagePct }) {
  const safeTotal = total > 0 ? total : 1
  const pct = Math.max(0, Math.min(100, (safeNum(done) / safeTotal) * 100))
  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 6, ...NUM_STYLE }}>
        <span>已计提 <b>{safeNum(done)}</b> / {safeTotal} 期（<b>{pct.toFixed(1)}%</b>）</span>
        <span className="biz-muted">残值保护下限：{fmtVal(salvagePct, 1)}%</span>
      </div>
      <div className="t50-dep-track">
        <div className="t50-dep-fill" style={{ width: `${pct}%`, background: pct >= 99.5 ? '#10b981' : 'linear-gradient(90deg, #1677ff, #0ea5e9)' }} />
      </div>
    </div>
  )
}

export default function EamAssetRcmOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('equip.inspect.edit') || can('equip.spare.txn') || can('equip.asset.edit')
  const canWo = can('equip.inspect.towo') || canWrite
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'rcm' ? 'rcm' : 'assets'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t50-eam-scm/overview', { plantId }), [plantId])
  const eam = ov.data?.eam || {}
  const charts = ov.data?.charts || {}

  // 固定资产原值 / 累计折旧 / 账面净值按类别堆叠柱状图
  const assetChartOpt = useMemo(() => {
    const items = charts.assetByCategory || []
    if (!items.length) return null
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          if (!params?.length) return ''
          const idx = params[0].dataIndex
          const row = items[idx]
          return `<b>${row.label}</b><br/>资产原值：${fmtVal(row.origWan)} 万元<br/>累计折旧：${fmtVal(row.accumWan)} 万元<br/>账面净值：<b>${fmtVal(row.netBookWan)} 万元</b>`
        },
      },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 12 } },
      grid: { left: 60, right: 24, top: 46, bottom: 32 },
      xAxis: { type: 'category', data: items.map(x => x.label), axisLabel: { fontSize: 12 } },
      yAxis: { type: 'value', name: '万元' },
      series: [
        { name: '累计折旧', type: 'bar', stack: 'book', barMaxWidth: 42, itemStyle: { color: '#f59e0b' }, data: items.map(x => safeNum(x.accumWan)) },
        { name: '账面净值', type: 'bar', stack: 'book', barMaxWidth: 42, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: items.map(x => safeNum(x.netBookWan)) },
        { name: '资产原值', type: 'line', symbolSize: 8, itemStyle: { color: '#0f172a' }, lineStyle: { width: 2, type: 'dashed' }, data: items.map(x => safeNum(x.origWan)) },
      ],
    }
  }, [charts])

  // 关键主机 MTBF/OEE 与油液磨粒监测复合图
  const rcmChartOpt = useMemo(() => {
    const items = charts.rcmHealth || []
    if (!items.length) return null
    const topItems = items.slice(0, 8)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'cross' } },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 52, right: 52, top: 48, bottom: 48 },
      xAxis: {
        type: 'category',
        data: topItems.map(x => (x.assetName || x.assetCode || '').slice(0, 8)),
        axisLabel: { fontSize: 11, rotate: 16 },
      },
      yAxis: [
        { type: 'value', name: '铁谱磨粒 ppm', position: 'left' },
        { type: 'value', name: 'OEE %', position: 'right', max: 100 },
      ],
      series: [
        {
          name: '铁谱磨粒(ppm)',
          type: 'bar',
          yAxisIndex: 0,
          barMaxWidth: 26,
          data: topItems.map(x => ({
            value: safeNum(x.ironWearPpm),
            itemStyle: {
              borderRadius: [4, 4, 0, 0],
              color: x.rcmGrade === 'D_immediate_stop' ? '#ef4444' : x.rcmGrade === 'C_plan_overhaul' ? '#f59e0b' : x.rcmGrade === 'B_watch' ? '#0ea5e9' : '#10b981',
            },
          })),
          markLine: {
            silent: true,
            symbol: 'none',
            label: { formatter: '磨损警戒 100ppm', fontSize: 10 },
            data: [{ yAxis: 100, lineStyle: { color: '#ef4444', type: 'dashed' } }],
          },
        },
        {
          name: '综合效率 OEE(%)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 7,
          itemStyle: { color: '#6366f1' },
          lineStyle: { width: 2.2 },
          data: topItems.map(x => safeNum(x.oeePct)),
        },
      ],
    }
  }, [charts])

  return (
    <div>
      <EamPrintStyle />
      <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
        <Stat k="固定资产总原值" v={fmtVal(eam.totalOriginalWan)} unit="万元" icon="building" tone="blue"
          sub={`在册卡片 ${safeNum(eam.assetCount)} 张`} />
        <Stat k="累计折旧 / 综合成新" v={fmtVal(eam.totalAccumDepWan)} unit="万元" icon="trendDown" tone="orange"
          sub={`折旧率 ${fmtVal(eam.depRatioPct, 1)}%`} />
        <Stat k="账面总净值" v={fmtVal(eam.totalNetBookWan)} unit="万元" icon="money" tone="aqua"
          sub={`已资本化大修 ${fmtVal(eam.totalCapRepairWan)} 万`} />
        <Stat k="本期应提月折旧" v={fmtVal(eam.totalMonthlyDepWan)} unit="万元/月" icon="calendar" tone="purple"
          sub="含直线/双倍余额精算" />
        <Stat k="RCM C/D 级预警" v={safeNum(eam.rcmAlertCount)} unit="台次" icon="alert"
          tone={safeNum(eam.rcmGradeDCount) > 0 ? 'red' : safeNum(eam.rcmAlertCount) > 0 ? 'orange' : 'green'}
          color={safeNum(eam.rcmGradeDCount) > 0 ? '#dc2626' : undefined}
          sub={`D级停机 ${safeNum(eam.rcmGradeDCount)} · C级检修 ${safeNum(eam.rcmGradeCCount)}`} />
        <Stat k="关键主机平均 OEE" v={fmtVal(eam.avgOeePct, 1)} unit="%" icon="gauge" tone="green"
          sub={`平均 MTBF ${fmtVal(eam.avgMtbfHours, 0)} h`} />
      </div>

      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="固定资产原值 / 累计折旧 / 账面净值结构" icon="chart"
          sub="按设备与构筑物类别汇总（万元）">
          <BizChart option={assetChartOpt} height={268} />
        </Card>
        <Card title="关键旋转机械铁谱磨粒与综合效率 OEE 监测" icon="activity"
          sub="铁谱磨粒 >100 ppm 自动预警异常磨损">
          <BizChart option={rcmChartOpt} height={268} />
        </Card>
      </div>

      <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[
        { k: 'assets', n: '固定资产折旧卡片与大修资本化', icon: 'clipboard', c: safeNum(eam.assetCount) || undefined },
        { k: 'rcm', n: 'RCM 可靠性、油液铁谱化验与故障预测', icon: 'flask', c: safeNum(eam.rcmAlertCount) || undefined },
      ]} />

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 10, marginBottom: 10, padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'assets' ? (
        <AssetCardsPanel plants={plants} plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} focusId={focusId} onReloadOv={ov.reload} />
      ) : (
        <RcmOilPanel plants={plants} plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canWo={canWo} focusId={focusId} onReloadOv={ov.reload} />
      )}
    </div>
  )
}

// ============================================================================
// Tab 1: 固定资产折旧卡片与大修资本化面板
// ============================================================================

function AssetCardsPanel({ plants, plantId, setPlantId, canWrite, focusId, onReloadOv }) {
  const [category, setCategory] = useState('')
  const [depMethod, setDepMethod] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [detailId, setDetailId] = useState(null)
  const [showCreate, setShowCreate] = useState(false)
  const [capTarget, setCapTarget] = useState(null)
  const [run, busy] = useAct()
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `assets:${focusId}`) {
      focusedRef.current = `assets:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(() => biz.get('/t50-eam-scm/assets', {
    plantId, category, depMethod, status, kw, page, size: PAGE_SIZE,
  }), [plantId, category, depMethod, status, kw, page])
  const rows = st.data?.list || []
  const total = safeNum(st.data?.total)

  const handleExport = () => {
    if (!rows.length) return toast.err('当前页无数据可导出')
    exportCsv(
      `水务固定资产折旧卡片台账_${today()}.csv`,
      ['资产编码', '厂站', '资产名称', '类别', '原值(万元)', '残值率(%)', '折旧年限(年)', '折旧方法', '已提月数', '月折旧(万元)', '累计折旧(万元)', '账面净值(万元)', '已资本化大修(万元)', '状态', '保管人'],
      rows.map(r => [
        r.assetCode, r.plantName, r.assetName, ASSET_CAT_META[r.assetCategory]?.[1] || r.assetCategory,
        r.originalValWan, r.salvageRatePct, r.usefulYears, DEP_METHOD_LABEL[r.depMethod] || r.depMethod,
        r.depreciatedMonths, r.monthlyDepWan, r.accumDepWan, r.netBookValWan, r.capitalizedRepairWan,
        ASSET_STATUS_META[r.assetStatus]?.[1] || r.assetStatus, r.custodianName,
      ])
    )
  }

  const quickDepreciate = async row => {
    const res = await run(() => biz.post(`/t50-eam-scm/assets/${row.id}/depreciate`, {
      period: thisMonth(),
      note: '台账一键按月计提折旧',
    }))
    if (res) {
      toast.ok(`已完成「${row.assetName}」本月折旧计提 ${fmtVal(res.periodDepWan, 4)} 万元`)
      st.reload()
      onReloadOv()
    }
  }

  const syncFromProjects = async () => {
    const res = await run(() => biz.post('/t50-eam-scm/assets/sync-from-projects', plantId ? { plantId: Number(plantId) } : {}))
    if (res) {
      toast.ok(`同步完成：新增 ${safeNum(res.createdCount)} 张资产卡片，跳过 ${safeNum(res.skippedCount)} 条`)
      st.reload()
      onReloadOv()
    }
  }

  return (
    <Card flush title="固定资产财务一体化卡片台账" icon="clipboard" sub="支持直线法/双倍余额递减精算与 CAS 4 大修资本化硬门禁">
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={() => { st.reload(); onReloadOv() }}>刷新</Btn>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canWrite && <Btn sm kind="soft" icon="layers" loading={busy} onClick={syncFromProjects}>从已转固工程同步资产卡片</Btn>}
          {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setShowCreate(true)}>新增资产卡片</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
          <Select value={category} onChange={v => { setPage(1); setCategory(v) }} all="全部类别" options={ASSET_CAT_OPTS} />
          <Select value={depMethod} onChange={v => { setPage(1); setDepMethod(v) }} all="全部折旧方法" options={DEP_METHOD_OPTS} />
          <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={ASSET_STATUS_OPTS} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="编码/资产名称/保管人" />
        </FilterBar>
      </div>

      <Table
        loading={st.loading}
        rows={rows}
        selected={focusId > 0 ? focusId : detailId}
        empty="暂无符合条件的固定资产卡片"
        onRow={r => setDetailId(r.id)}
        columns={[
          { k: 'assetCode', t: '资产编码', w: 148, r: r => (
            <div>
              <b style={{ color: '#1677ff', ...NUM_STYLE }}>{r.assetCode}</b>
              {(r.equipmentCode || r.projectCode) && (
                <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap', marginTop: 3 }}>
                  {r.equipmentCode && <Tag c="blue">{r.equipmentCode}</Tag>}
                  {r.projectCode && <Tag c="purple">{r.projectCode}</Tag>}
                </div>
              )}
            </div>
          ) },
          { k: 'assetName', t: '资产名称 / 厂站', w: 220, r: r => (
            <div>
              <div style={{ fontWeight: 600 }}>{r.assetName}</div>
              <div className="biz-muted" style={{ fontSize: 11.5 }}>{r.plantName || '--'} · 投运 {r.commissionDate || '--'}</div>
            </div>
          ) },
          { k: 'assetCategory', t: '类别', w: 112, r: r => tagOf(ASSET_CAT_META, r.assetCategory) },
          { k: 'depMethod', t: '折旧方法 / 年限', w: 132, r: r => (
            <div style={{ fontSize: 12 }}>
              <div>{DEP_METHOD_LABEL[r.depMethod] || r.depMethod}</div>
              <div className="biz-muted" style={NUM_STYLE}>{r.usefulYears} 年 · 已提 {safeNum(r.depreciatedMonths)}/{r.usefulYears * 12} 月</div>
            </div>
          ) },
          { k: 'originalValWan', t: '原值(万元)', w: 108, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.originalValWan)}</span> },
          { k: 'monthlyDepWan', t: '月折旧(万元)', w: 112, num: true, r: r => <span style={{ color: '#7c3aed', fontWeight: 600, ...NUM_STYLE }}>{fmtVal(r.monthlyDepWan, 4)}</span> },
          { k: 'accumDepWan', t: '累计折旧', w: 104, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.accumDepWan)}</span> },
          { k: 'netBookValWan', t: '账面净值', w: 108, num: true, r: r => <b style={{ color: '#0f172a', ...NUM_STYLE }}>{fmtVal(r.netBookValWan)}</b> },
          { k: 'assetStatus', t: '状态', w: 106, r: r => tagOf(ASSET_STATUS_META, r.assetStatus) },
          { k: 'op', t: '操作', w: 205, fixed: 'right', r: r => (
            <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
              <Btn sm kind="link" onClick={() => setDetailId(r.id)}>卡片详情</Btn>
              {canWrite && r.assetStatus !== 'scrapped' && (
                <>
                  <Btn sm disabled={busy || safeNum(r.monthlyDepWan) <= 0} onClick={() => quickDepreciate(r)}>计提</Btn>
                  <Btn sm kind="soft" onClick={() => setCapTarget(r)}>大修判定</Btn>
                </>
              )}
            </div>
          ) },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />

      {detailId && (
        <AssetCardDrawer
          assetId={detailId}
          canWrite={canWrite}
          onClose={() => setDetailId(null)}
          onUpdated={() => { st.reload(); onReloadOv() }}
          onOpenCap={a => setCapTarget(a)}
        />
      )}

      {showCreate && (
        <AssetCreateModal
          plants={plants}
          onClose={() => setShowCreate(false)}
          onSaved={() => { setShowCreate(false); st.reload(); onReloadOv() }}
        />
      )}

      {capTarget && (
        <AssetCapitalizeModal
          asset={capTarget}
          onClose={() => setCapTarget(null)}
          onDone={() => { setCapTarget(null); st.reload(); onReloadOv() }}
        />
      )}
    </Card>
  )
}

function AssetCardDrawer({ assetId, canWrite, onClose, onUpdated, onOpenCap }) {
  const st = useLoad(() => biz.get(`/t50-eam-scm/assets/${assetId}/detail`), [assetId])
  const [run, busy] = useAct()
  const [depNote, setDepNote] = useState('')
  const d = st.data
  const a = d?.asset

  const scheduleOpt = useMemo(() => {
    const items = d?.schedule || []
    if (!items.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 56, right: 56, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: items.map(x => x.label), axisLabel: { fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '当期折旧(万)' },
        { type: 'value', name: '账面净值(万)' },
      ],
      series: [
        {
          name: '当期折旧额(万)',
          type: 'bar',
          yAxisIndex: 0,
          barMaxWidth: 22,
          data: items.map(x => ({
            value: safeNum(x.depWan),
            itemStyle: { color: x.switchStraight ? '#f59e0b' : '#7c3aed', borderRadius: [3, 3, 0, 0] },
          })),
        },
        {
          name: '预计账面净值(万)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 6,
          itemStyle: { color: '#1677ff' },
          data: items.map(x => safeNum(x.netBookWan)),
        },
      ],
    }
  }, [d])

  const doDepreciate = async () => {
    if (!a) return
    const res = await run(() => biz.post(`/t50-eam-scm/assets/${a.id}/depreciate`, {
      period: thisMonth(),
      note: depNote.trim() || '卡片详情抽屉人工核验计提',
    }))
    if (res) {
      toast.ok(`已计提本期折旧 ${fmtVal(res.periodDepWan, 4)} 万元，账面净值更新为 ${fmtVal(res.asset?.netBookValWan)} 万元`)
      setDepNote('')
      st.reload()
      onUpdated()
    }
  }

  return (
    <Drawer
      width={800}
      title={a ? `水务固定资产卡片 · ${a.assetCode}` : '水务固定资产卡片'}
      sub={a ? `${a.assetName} ｜ ${a.plantName || '--'}` : undefined}
      onClose={onClose}
      ext={a && <Btn sm icon="file" onClick={() => window.print()}>打印《水务固定资产卡片》</Btn>}
      footer={a && (
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {canWrite && a.assetStatus !== 'scrapped' && (
            <>
              <Btn kind="soft" icon="wrench" onClick={() => onOpenCap(a)}>大修资本化判定</Btn>
              <Btn kind="pri" icon="check" loading={busy} disabled={d?.fullyDepreciated} onClick={doDepreciate}>
                {d?.fullyDepreciated ? '已提足折旧' : '计提本月折旧'}
              </Btn>
            </>
          )}
        </>
      )}
    >
      {!d ? <Loading st={st} /> : (
        <div>
          <div className="t50-print-sheet">
            <h2 style={{ margin: '0 0 6px', fontSize: 20 }}>水务集团固定资产卡片</h2>
            <div style={{ fontSize: 12, color: '#475569', display: 'flex', gap: 18, flexWrap: 'wrap' }}>
              <span>资产编号：{a.assetCode}</span>
              <span>归属厂站：{a.plantName || '--'}</span>
              <span>打印时间：{fmtT(new Date())}</span>
            </div>
          </div>

          <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 14 }}>
            <Stat k="资产原值" v={fmtVal(a.originalValWan)} unit="万元" tone="blue" sub={`资本化追加 ${fmtVal(a.capitalizedRepairWan)} 万`} />
            <Stat k="累计折旧" v={fmtVal(a.accumDepWan)} unit="万元" tone="orange" sub={`预计净残值 ${fmtVal(d.salvageWan, 4)} 万`} />
            <Stat k="账面净值" v={fmtVal(a.netBookValWan)} unit="万元" tone="aqua" sub={`净值率 ${a.originalValWan > 0 ? fmtVal(a.netBookValWan / a.originalValWan * 100, 1) : '0.0'}%`} />
            <Stat k="下一期月折旧" v={fmtVal(d.nextMonthlyDepWan, 4)} unit="万元" tone="purple" sub={d.switchStraight ? '已切换末2年直线法' : DEP_METHOD_LABEL[a.depMethod]} />
          </div>

          <Card title="折旧进度与 CAS 4 会计核算公式核验" icon="sliders" style={{ marginBottom: 14 }}>
            <DepProgressBar done={a.depreciatedMonths} total={d.totalMonths} salvagePct={a.salvageRatePct} />
            <div className="t50-formula-box" style={{ marginTop: 12 }}>
              <div style={{ fontWeight: 600, marginBottom: 4, color: '#1d4ed8' }}>
                <BizIcon n="info" s={14} style={{ verticalAlign: -2, marginRight: 5 }} />
                当前折旧精算核验（{DEP_METHOD_LABEL[a.depMethod]}）
              </div>
              <div style={NUM_STYLE}>{d.formulaText}</div>
              <div className="biz-muted" style={{ marginTop: 4, fontSize: 11.5 }}>
                大修资本化金额门槛（原值 20%）：<b>{fmtVal(d.capitalizeThreshWan)} 万元</b>，或延长使用寿命 <b>≥ 2 年</b> 方可追加原值。
              </div>
            </div>

            {canWrite && !d.fullyDepreciated && a.assetStatus !== 'scrapped' && (
              <div style={{ marginTop: 12, display: 'flex', gap: 10, alignItems: 'center' }}>
                <div style={{ flex: 1 }}>
                  <Input value={depNote} onChange={setDepNote} placeholder="计提备注（选填，例如：2026年12月月末财务结账计提）" />
                </div>
                <Btn kind="pri" sm loading={busy} onClick={doDepreciate}>确认计提 1 期</Btn>
              </div>
            )}
            {d.fullyDepreciated && (
              <div className="t50-gate-box pass" style={{ marginTop: 10 }}>
                该资产已达到折旧年限或账面净值已触及预计净残值（{fmtVal(d.salvageWan, 4)} 万元）保护下限，系统已自动停止继续计提。
              </div>
            )}
          </Card>

          <Card title="基础档案信息" icon="file" style={{ marginBottom: 14 }}>
            <dl className="biz-desc" style={{ gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', marginBottom: 0 }}>
              <div><dt>资产名称</dt><dd><b>{a.assetName}</b></dd></div>
              <div><dt>资产状态</dt><dd>{tagOf(ASSET_STATUS_META, a.assetStatus)}</dd></div>
              <div><dt>资产类别</dt><dd>{tagOf(ASSET_CAT_META, a.assetCategory)}</dd></div>
              <div><dt>投运转固日期</dt><dd style={NUM_STYLE}>{a.commissionDate || '--'}</dd></div>
              <div><dt>折旧年限 / 剩余</dt><dd style={NUM_STYLE}>{a.usefulYears} 年（剩余 {safeNum(d.remainingMonths)} 个月）</dd></div>
              <div><dt>责任保管人</dt><dd>{a.custodianName || '--'}</dd></div>
              <div><dt>关联设备编码</dt><dd>{a.equipmentCode ? <Tag c="blue">{a.equipmentCode}</Tag> : '--'}</dd></div>
              <div><dt>来源转固工程</dt><dd>{a.projectCode ? <Tag c="purple">{a.projectCode}</Tag> : '--'}</dd></div>
              <div style={{ gridColumn: '1 / -1' }}><dt>卡片备注</dt><dd>{a.note || '无'}</dd></div>
            </dl>
          </Card>

          <Card title="未来 12 期折旧摊销预测曲线" icon="chart" sub="橙色柱代表双倍余额法进入最后 2 年自动转直线法" style={{ marginBottom: 14 }}>
            <BizChart option={scheduleOpt} height={220} />
          </Card>

          <Card flush title="关联 RCM 油液铁谱检测记录" icon="activity" style={{ marginBottom: 14 }}>
            <Table
              rows={d.rcmHistory || []}
              empty="该资产暂无关联 RCM 油液检测记录"
              columns={[
                { k: 'recordCode', t: '记录编码', w: 140, r: r => <span style={NUM_STYLE}>{r.recordCode}</span> },
                { k: 'oilSampleDate', t: '取样日期', w: 100, r: r => <span style={NUM_STYLE}>{r.oilSampleDate}</span> },
                { k: 'ironWearPpm', t: '铁谱磨粒', w: 88, num: true, r: r => `${fmtVal(r.ironWearPpm, 0)} ppm` },
                { k: 'oilWaterPpm', t: '水分', w: 88, num: true, r: r => `${fmtVal(r.oilWaterPpm, 0)} ppm` },
                { k: 'oeePct', t: 'OEE', w: 72, num: true, r: r => `${fmtVal(r.oeePct, 1)}%` },
                { k: 'rcmGrade', t: 'RCM等级', w: 128, r: r => tagOf(RCM_GRADE_META, r.rcmGrade) },
              ]}
            />
          </Card>

          <AttachPanel bizType="fixed_asset" bizId={a.id} plantId={a.plantId} canEdit={canWrite} title="佐证附件与影像留档" />
        </div>
      )}
    </Drawer>
  )
}

function AssetCreateModal({ plants, onClose, onSaved }) {
  const [f, setF] = useState({
    assetCode: '',
    plantId: plants[0] ? String(plants[0].id) : '',
    assetName: '',
    assetCategory: 'process_equip',
    originalValWan: '180',
    salvageRatePct: '5',
    usefulYears: '12',
    depMethod: 'straight_line',
    commissionDate: today(),
    assetStatus: 'in_use',
    custodianName: '',
    note: '',
  })
  const [run, busy] = useAct()

  const orig = safeNum(f.originalValWan)
  const sal = safeNum(f.salvageRatePct)
  const yrs = Math.max(1, Math.round(safeNum(f.usefulYears)))
  const previewDep = orig > 0 ? (
    f.depMethod === 'double_declining'
      ? orig * (2 / (yrs * 12))
      : orig * (1 - sal / 100) / (yrs * 12)
  ) : 0

  const submit = async () => {
    if (!f.plantId) return toast.err('请选择归属厂站')
    if (!f.assetName.trim()) return toast.err('请填写资产名称')
    if (orig <= 0) return toast.err('资产原值必须大于 0 万元')
    const res = await run(() => biz.post('/t50-eam-scm/assets', {
      ...f,
      plantId: Number(f.plantId),
      originalValWan: orig,
      salvageRatePct: sal,
      usefulYears: yrs,
    }))
    if (res) {
      toast.ok('固定资产卡片已创建')
      onSaved()
    }
  }

  return (
    <Modal width={640} title="新增水务固定资产卡片" onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>保存并核算首月折旧</Btn>
    </>}>
      <div className="biz-form biz-two">
        <Field label="归属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="资产编码（留空自动生成）"><Input value={f.assetCode} onChange={v => setF(x => ({ ...x, assetCode: v }))} placeholder="如 FA-2026-CN-015" /></Field>
        <Field label="资产名称" req full><Input value={f.assetName} onChange={v => setF(x => ({ ...x, assetName: v }))} placeholder="如 3# 磁悬浮离心鼓风机组" /></Field>
        <Field label="资产类别" req><Select value={f.assetCategory} onChange={v => setF(x => ({ ...x, assetCategory: v }))} options={ASSET_CAT_OPTS} /></Field>
        <Field label="折旧方法" req><Select value={f.depMethod} onChange={v => setF(x => ({ ...x, depMethod: v }))} options={DEP_METHOD_OPTS} /></Field>
        <Field label="资产原值（万元）" req><Input type="number" step="0.01" value={f.originalValWan} onChange={v => setF(x => ({ ...x, originalValWan: v }))} /></Field>
        <Field label="预计净残值率（%）" req><Input type="number" step="0.1" value={f.salvageRatePct} onChange={v => setF(x => ({ ...x, salvageRatePct: v }))} /></Field>
        <Field label="折旧年限（年）" req><Input type="number" value={f.usefulYears} onChange={v => setF(x => ({ ...x, usefulYears: v }))} /></Field>
        <Field label="投运转固日期" req><Input type="date" value={f.commissionDate} onChange={v => setF(x => ({ ...x, commissionDate: v }))} /></Field>
        <Field label="资产状态"><Select value={f.assetStatus} onChange={v => setF(x => ({ ...x, assetStatus: v }))} options={ASSET_STATUS_OPTS} /></Field>
        <Field label="责任保管人"><Input value={f.custodianName} onChange={v => setF(x => ({ ...x, custodianName: v }))} placeholder="姓名" /></Field>
        <Field label="卡片备注" full><Area rows={2} value={f.note} onChange={v => setF(x => ({ ...x, note: v }))} placeholder="技术参数、安装位置及维保等级说明" /></Field>
      </div>
      <div className="t50-formula-box" style={{ marginTop: 10 }}>
        预估首月折旧额：<b style={{ color: '#7c3aed', ...NUM_STYLE }}>{fmtVal(previewDep, 4)} 万元</b>（最终以服务端精算结果为准）。
      </div>
    </Modal>
  )
}

function AssetCapitalizeModal({ asset, onClose, onDone }) {
  const [repairAmountWan, setRepairAmountWan] = useState('')
  const [extendYears, setExtendYears] = useState('0')
  const [note, setNote] = useState('')
  const [run, busy] = useAct()

  const amt = safeNum(repairAmountWan)
  const ext = Math.max(0, Math.round(safeNum(extendYears)))
  const orig = safeNum(asset.originalValWan)
  const ratioPct = orig > 0 ? amt / orig * 100 : 0
  const threshWan = orig * 0.20
  const passGate = amt > threshWan || ext >= 2

  const submit = async () => {
    if (amt <= 0) return toast.err('大修支出金额必须大于 0 万元')
    const res = await run(() => biz.post(`/t50-eam-scm/assets/${asset.id}/capitalize`, {
      repairAmountWan: amt,
      extendYears: ext,
      note: note.trim(),
    }))
    if (res) {
      toast.ok(`大修资本化入账成功（触发规则：${res.triggerRule}），原值已更新为 ${fmtVal(res.newOriginalWan)} 万元`)
      onDone()
    }
  }

  return (
    <Modal width={560} title={`大修支出资本化判定 · ${asset.assetCode}`} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>提交服务端判定并入账</Btn>
    </>}>
      <div style={{ fontSize: 13, marginBottom: 12, color: '#334155' }}>
        资产名称：<b>{asset.assetName}</b> ｜ 当前原值：<b style={NUM_STYLE}>{fmtVal(orig)} 万元</b> ｜ 20% 资本化门槛：<b style={NUM_STYLE}>{fmtVal(threshWan)} 万元</b>
      </div>
      <div className="biz-form biz-two">
        <Field label="大修支出金额（万元）" req>
          <Input type="number" step="0.01" value={repairAmountWan} onChange={setRepairAmountWan} placeholder={`超 ${fmtVal(threshWan)} 万满足资本化`} />
        </Field>
        <Field label="延长使用寿命（年）">
          <Input type="number" value={extendYears} onChange={setExtendYears} placeholder="≥ 2 年满足资本化" />
        </Field>
        <Field label="大修方案及验收依据" full>
          <Area rows={3} value={note} onChange={setNote} placeholder="说明核心总成更换、性能恢复及使用寿命评估依据" />
        </Field>
      </div>
      <div className={`t50-gate-box ${passGate ? 'pass' : 'fail'}`}>
        <b>{passGate ? '准则核验预判：符合资本化条件' : '准则核验预判：将被拦截（请费用化处理）'}</b>
        <div style={NUM_STYLE}>
          当前大修支出占原值比例：<b>{ratioPct.toFixed(2)}%</b>（阈值 &gt; 20%）｜ 延寿年限：<b>{ext} 年</b>（阈值 ≥ 2 年）
        </div>
        <div style={{ fontSize: 11.5, marginTop: 2 }}>
          依据企业会计准则，仅当支出超原值 20% 或延长寿命 ≥ 2 年时允许资本化追加原值，否则服务端将返回 400 拦截并提示费用化计入维保成本。
        </div>
      </div>
    </Modal>
  )
}

// ============================================================================
// Tab 2: RCM 可靠性、油液铁谱化验与故障预测面板
// ============================================================================

function RcmOilPanel({ plants, plantId, setPlantId, canWrite, canWo, focusId, onReloadOv }) {
  const [grade, setGrade] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [detailId, setDetailId] = useState(null)
  const [showCreate, setShowCreate] = useState(false)
  const [run, busy] = useAct()
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `rcm:${focusId}`) {
      focusedRef.current = `rcm:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(() => biz.get('/t50-eam-scm/rcm-healths', {
    plantId, grade, kw, page, size: PAGE_SIZE,
  }), [plantId, grade, kw, page])
  const rows = st.data?.list || []
  const total = safeNum(st.data?.total)

  const handleExport = () => {
    if (!rows.length) return toast.err('当前页无数据可导出')
    exportCsv(
      `RCM油液铁谱化验监测台账_${today()}.csv`,
      ['记录编码', '厂站', '资产编码', '资产名称', '周期', 'MTBF(h)', 'MTTR(h)', '可用率(%)', 'OEE(%)', '粘度(cSt)', '水分(ppm)', '铁谱磨粒(ppm)', '轴温(℃)', 'RCM评级', '潜在失效模式', '关联工单'],
      rows.map(r => [
        r.recordCode, r.plantName, r.assetCode, r.assetName, r.periodMonth,
        r.mtbfHours, r.mttrHours, r.availRatePct, r.oeePct,
        r.oilViscosityCst, r.oilWaterPpm, r.ironWearPpm, r.bearingTempC,
        RCM_GRADE_META[r.rcmGrade]?.[1] || r.rcmGrade, r.fmeaMode, r.workOrderCode || '',
      ])
    )
  }

  const dispatchWo = async row => {
    const res = await run(() => biz.post(`/t50-eam-scm/rcm-healths/${row.id}/create-wo`, {}))
    if (res) {
      toast.ok(`已派生预测性检修工单：${res.workOrder?.code || res.rcm?.workOrderCode}`)
      st.reload()
      onReloadOv()
    }
  }

  return (
    <Card flush title="RCM 旋转机械可靠性与油液铁谱化验台账" icon="flask" sub="自动核算 MTBF/MTTR/OEE 并按水分>500ppm、铁谱>100ppm 自动预警">
      <div style={{ padding: '12px 14px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={() => { st.reload(); onReloadOv() }}>刷新</Btn>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setShowCreate(true)}>录入油液化验</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
          <Select value={grade} onChange={v => { setPage(1); setGrade(v) }} all="全部 RCM 等级" options={RCM_GRADE_OPTS} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="记录/资产/失效模式" />
        </FilterBar>
      </div>

      <Table
        loading={st.loading}
        rows={rows}
        selected={focusId > 0 ? focusId : detailId}
        empty="暂无符合条件的 RCM 油液检测记录"
        onRow={r => setDetailId(r.id)}
        columns={[
          { k: 'recordCode', t: '记录编码', w: 140, r: r => <b style={{ color: '#1677ff', ...NUM_STYLE }}>{r.recordCode}</b> },
          { k: 'assetName', t: '设备名称 / 厂站', w: 205, r: r => (
            <div>
              <div style={{ fontWeight: 600 }}>{r.assetName}</div>
              <div className="biz-muted" style={{ fontSize: 11.5 }}>{r.plantName || '--'} · {r.assetCode}</div>
            </div>
          ) },
          { k: 'mtbf', t: 'MTBF / MTTR', w: 120, num: true, r: r => (
            <div style={NUM_STYLE}>
              <div><b>{fmtVal(r.mtbfHours, 0)}</b> h</div>
              <div className="biz-muted" style={{ fontSize: 11 }}>MTTR {fmtVal(r.mttrHours, 1)} h</div>
            </div>
          ) },
          { k: 'oeePct', t: '可用率 / OEE', w: 112, num: true, r: r => (
            <div style={NUM_STYLE}>
              <b style={{ color: safeNum(r.oeePct) < 82 ? '#dc2626' : '#059669' }}>{fmtVal(r.oeePct, 1)}%</b>
              <div className="biz-muted" style={{ fontSize: 11 }}>可用 {fmtVal(r.availRatePct, 1)}%</div>
            </div>
          ) },
          { k: 'oilWaterPpm', t: '水分(ppm)', w: 94, num: true, r: r => (
            <span style={{ color: safeNum(r.oilWaterPpm) > 500 ? '#dc2626' : safeNum(r.oilWaterPpm) > 250 ? '#d97706' : '#334155', fontWeight: safeNum(r.oilWaterPpm) > 500 ? 700 : 400, ...NUM_STYLE }}>
              {fmtVal(r.oilWaterPpm, 0)}
            </span>
          ) },
          { k: 'ironWearPpm', t: '铁谱磨粒(ppm)', w: 108, num: true, r: r => (
            <span style={{ color: safeNum(r.ironWearPpm) > 100 ? '#dc2626' : safeNum(r.ironWearPpm) > 60 ? '#d97706' : '#334155', fontWeight: safeNum(r.ironWearPpm) > 100 ? 700 : 400, ...NUM_STYLE }}>
              {fmtVal(r.ironWearPpm, 0)}
            </span>
          ) },
          { k: 'bearingTempC', t: '轴温(℃)', w: 82, num: true, r: r => (
            <span style={{ color: safeNum(r.bearingTempC) >= 85 ? '#dc2626' : '#334155', ...NUM_STYLE }}>
              {fmtVal(r.bearingTempC, 1)}
            </span>
          ) },
          { k: 'rcmGrade', t: 'RCM 评级', w: 132, r: r => tagOf(RCM_GRADE_META, r.rcmGrade) },
          { k: 'workOrderCode', t: '联动工单', w: 132, r: r => r.workOrderCode ? <Tag c="purple">{r.workOrderCode}</Tag> : <span className="biz-muted">未派单</span> },
          { k: 'op', t: '操作', w: 164, fixed: 'right', r: r => (
            <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
              <Btn sm kind="link" onClick={() => setDetailId(r.id)}>诊断详情</Btn>
              {canWo && (r.rcmGrade === 'C_plan_overhaul' || r.rcmGrade === 'D_immediate_stop') && !r.workOrderID && !r.workOrderId && (
                <Btn sm kind="danger" loading={busy} onClick={() => dispatchWo(r)}>派检修单</Btn>
              )}
            </div>
          ) },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />

      {detailId && (
        <RcmDetailDrawer
          rcmId={detailId}
          canWo={canWo}
          onClose={() => setDetailId(null)}
          onUpdated={() => { st.reload(); onReloadOv() }}
        />
      )}

      {showCreate && (
        <RcmCreateModal
          plants={plants}
          onClose={() => setShowCreate(false)}
          onSaved={() => { setShowCreate(false); st.reload(); onReloadOv() }}
        />
      )}
    </Card>
  )
}

function RcmDetailDrawer({ rcmId, canWo, onClose, onUpdated }) {
  const st = useLoad(() => biz.get(`/t50-eam-scm/rcm-healths/${rcmId}/detail`), [rcmId])
  const [run, busy] = useAct()
  const d = st.data
  const r = d?.rcm

  const trendOpt = useMemo(() => {
    const hist = d?.history || []
    if (!hist.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 52, right: 52, top: 44, bottom: 28 },
      xAxis: { type: 'category', data: hist.map(x => x.oilSampleDate || x.periodMonth) },
      yAxis: [
        { type: 'value', name: 'ppm' },
        { type: 'value', name: '轴温 ℃' },
      ],
      series: [
        { name: '铁谱磨粒(ppm)', type: 'line', yAxisIndex: 0, smooth: true, itemStyle: { color: '#dc2626' }, data: hist.map(x => safeNum(x.ironWearPpm)) },
        { name: '水分含量(ppm)', type: 'line', yAxisIndex: 0, smooth: true, itemStyle: { color: '#0ea5e9' }, data: hist.map(x => safeNum(x.oilWaterPpm)) },
        { name: '轴承温度(℃)', type: 'line', yAxisIndex: 1, smooth: true, itemStyle: { color: '#f59e0b' }, data: hist.map(x => safeNum(x.bearingTempC)) },
      ],
    }
  }, [d])

  const dispatchWo = async () => {
    if (!r) return
    const res = await run(() => biz.post(`/t50-eam-scm/rcm-healths/${r.id}/create-wo`, {}))
    if (res) {
      toast.ok(`已派生预测性检修工单：${res.workOrder?.code || res.rcm?.workOrderCode}`)
      st.reload()
      onUpdated()
    }
  }

  return (
    <Drawer
      width={800}
      title={r ? `RCM 油液铁谱诊断 · ${r.recordCode}` : 'RCM 油液铁谱诊断'}
      sub={r ? `${r.assetName}（${r.assetCode}）｜ 取样日期 ${r.oilSampleDate}` : undefined}
      onClose={onClose}
      ext={r && <Btn sm icon="file" onClick={() => window.print()}>打印诊断单</Btn>}
      footer={r && (
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {canWo && d?.canDispatchWo && (
            <Btn kind="danger" icon="wrench" loading={busy} onClick={dispatchWo}>
              一键派生预测性检修工单
            </Btn>
          )}
        </>
      )}
    >
      {!d ? <Loading st={st} /> : (
        <div>
          <div className="t50-print-sheet">
            <h2 style={{ margin: '0 0 6px', fontSize: 20 }}>关键旋转机械 RCM 油液诊断报告单</h2>
            <div style={{ fontSize: 12, color: '#475569', display: 'flex', gap: 18 }}>
              <span>诊断单号：{r.recordCode}</span>
              <span>设备：{r.assetName}</span>
              <span>评级：{d.gradeLabel}</span>
              <span>打印时间：{fmtT(new Date())}</span>
            </div>
          </div>

          <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 14 }}>
            <Stat k="MTBF 无故障时间" v={fmtVal(r.mtbfHours, 1)} unit="h" tone="blue" sub={`运行 ${fmtVal(r.runHours, 0)} h / 故障 ${safeNum(r.failureCount)} 次`} />
            <Stat k="MTTR 平均修复" v={fmtVal(r.mttrHours, 1)} unit="h" tone="orange" sub={`停机总计 ${fmtVal(r.downtimeHours, 1)} h`} />
            <Stat k="设备固有可用率" v={fmtVal(r.availRatePct, 2)} unit="%" tone="aqua" sub="Run / (Run + Down)" />
            <Stat k="综合效率 OEE" v={fmtVal(r.oeePct, 2)} unit="%" tone={safeNum(r.oeePct) < 82 ? 'red' : 'green'} sub={d.gradeLabel} />
          </div>

          <Card title="油液铁谱与轴承温度四维告警灯" icon="thermo" ext={tagOf(RCM_GRADE_META, r.rcmGrade)} style={{ marginBottom: 14 }}>
            <div className="t50-light-grid">
              {(d.indicators || []).map(ind => (
                <div key={ind.key} className={`t50-light-card is-${ind.status}`}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                    <span style={{ fontWeight: 600, fontSize: 13 }}>
                      <span className={`t50-lamp ${ind.status}`} />
                      {ind.name}
                    </span>
                    <Tag c={ind.status === 'danger' ? 'red' : ind.status === 'warn' ? 'orange' : 'green'}>
                      {ind.status === 'danger' ? '超限告警' : ind.status === 'warn' ? '临界关注' : '指标正常'}
                    </Tag>
                  </div>
                  <div style={{ fontSize: 22, fontWeight: 700, ...NUM_STYLE }}>
                    {fmtVal(ind.value, ind.key === 'viscosity' || ind.key === 'temp' ? 1 : 0)}
                    <small style={{ fontSize: 12, fontWeight: 400, marginLeft: 4, color: '#64748b' }}>{ind.unit}</small>
                  </div>
                  <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 4 }}>
                    判据：{ind.threshold}
                    {ind.key === 'viscosity' && ` ｜ 偏差 ${safeNum(d.viscosityDevPct) > 0 ? '+' : ''}${fmtVal(d.viscosityDevPct, 1)}%`}
                  </div>
                </div>
              ))}
            </div>
          </Card>

          <Card title="FMEA 潜在失效模式分析与处置建议" icon="shield" style={{ marginBottom: 14 }}>
            <dl className="biz-desc" style={{ gridTemplateColumns: '1fr', marginBottom: 0 }}>
              <div><dt>潜在失效模式</dt><dd><b>{r.fmeaMode || '常规运行无显著异常模式'}</b></dd></div>
              <div><dt>工程处置建议</dt><dd style={{ lineHeight: 1.65 }}>{r.actionAdvice || '--'}</dd></div>
              <div>
                <dt>检修工单联动</dt>
                <dd>
                  {r.workOrderCode ? (
                    <Tag c="purple" dot>已派单：{r.workOrderCode}</Tag>
                  ) : d.canDispatchWo ? (
                    <span style={{ color: '#dc2626', fontWeight: 600 }}>处于 C/D 级风险窗口，尚未派生预测性检修工单</span>
                  ) : (
                    <span className="biz-muted">A/B 级设备无需派生强制性检修工单</span>
                  )}
                </dd>
              </div>
            </dl>
          </Card>

          <Card title="同设备油液磨粒 / 水分 / 轴温历史趋势" icon="trendUp">
            <BizChart option={trendOpt} height={225} />
          </Card>
        </div>
      )}
    </Drawer>
  )
}

function RcmCreateModal({ plants, onClose, onSaved }) {
  const assetsLoad = useLoad(() => biz.get('/t50-eam-scm/assets', { size: 100 }), [])
  const assets = assetsLoad.data?.list || []
  const [f, setF] = useState({
    assetId: '',
    periodMonth: thisMonth(),
    oilSampleDate: today(),
    runHours: '680',
    failureCount: '1',
    downtimeHours: '6',
    oilViscosityCst: '46.5',
    oilWaterPpm: '280',
    ironWearPpm: '68',
    bearingTempC: '76',
    fmeaMode: '',
    actionAdvice: '',
  })
  const [run, busy] = useAct()

  const submit = async () => {
    const aid = Number(f.assetId || (assets[0]?.id))
    if (!aid) return toast.err('请选择关联的关键旋转机械资产卡片')
    const res = await run(() => biz.post('/t50-eam-scm/rcm-healths', {
      assetId: aid,
      periodMonth: f.periodMonth,
      oilSampleDate: f.oilSampleDate,
      runHours: safeNum(f.runHours),
      failureCount: Math.max(0, Math.round(safeNum(f.failureCount))),
      downtimeHours: safeNum(f.downtimeHours),
      oilViscosityCst: safeNum(f.oilViscosityCst),
      oilWaterPpm: safeNum(f.oilWaterPpm),
      ironWearPpm: safeNum(f.ironWearPpm),
      bearingTempC: safeNum(f.bearingTempC),
      fmeaMode: f.fmeaMode,
      actionAdvice: f.actionAdvice,
    }))
    if (res) {
      toast.ok(`已录入 RCM 油液检测记录，自动评级：${RCM_GRADE_META[res.rcmGrade]?.[1] || res.rcmGrade}`)
      onSaved()
    }
  }

  return (
    <Modal width={660} title="录入 RCM 可靠性与润滑油液铁谱化验记录" onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>保存并自动评级</Btn>
    </>}>
      <div className="biz-form biz-two">
        <Field label="关联资产卡片" req full>
          <Select
            value={f.assetId || (assets[0] ? String(assets[0].id) : '')}
            onChange={v => setF(x => ({ ...x, assetId: v }))}
            options={assets.map(a => ({ v: String(a.id), n: `${a.assetCode} · ${a.assetName}（${a.plantName || '--'}）` }))}
          />
        </Field>
        <Field label="统计月份" req><Input type="month" value={f.periodMonth} onChange={v => setF(x => ({ ...x, periodMonth: v }))} /></Field>
        <Field label="油液取样日期" req><Input type="date" value={f.oilSampleDate} onChange={v => setF(x => ({ ...x, oilSampleDate: v }))} /></Field>
        <Field label="月运行小时（h）" req><Input type="number" step="0.1" value={f.runHours} onChange={v => setF(x => ({ ...x, runHours: v }))} /></Field>
        <Field label="故障停机次数"><Input type="number" value={f.failureCount} onChange={v => setF(x => ({ ...x, failureCount: v }))} /></Field>
        <Field label="故障修复总时长（h）"><Input type="number" step="0.1" value={f.downtimeHours} onChange={v => setF(x => ({ ...x, downtimeHours: v }))} /></Field>
        <Field label="40℃ 运动粘度（cSt，基准 46）" req><Input type="number" step="0.1" value={f.oilViscosityCst} onChange={v => setF(x => ({ ...x, oilViscosityCst: v }))} /></Field>
        <Field label="水分含量（ppm，>500乳化）" req><Input type="number" step="1" value={f.oilWaterPpm} onChange={v => setF(x => ({ ...x, oilWaterPpm: v }))} /></Field>
        <Field label="铁谱磨粒浓度（ppm，>100磨损）" req><Input type="number" step="1" value={f.ironWearPpm} onChange={v => setF(x => ({ ...x, ironWearPpm: v }))} /></Field>
        <Field label="轴承运行温度（℃）" req><Input type="number" step="0.1" value={f.bearingTempC} onChange={v => setF(x => ({ ...x, bearingTempC: v }))} /></Field>
        <Field label="FMEA 潜在失效模式" full><Input value={f.fmeaMode} onChange={v => setF(x => ({ ...x, fmeaMode: v }))} placeholder="如 轴承内圈剥落 / 润滑油乳化 / 叶轮气蚀" /></Field>
        <Field label="处置建议（留空由系统自动生成）" full><Area rows={2} value={f.actionAdvice} onChange={v => setF(x => ({ ...x, actionAdvice: v }))} /></Field>
      </div>
      <div className="t50-formula-box" style={{ marginTop: 10 }}>
        服务端将自动精算 <b>MTBF / MTTR / 可用率 / OEE</b>，并按油液水分、铁谱磨粒、运动粘度偏差及轴温自动评定 A/B/C/D 风险等级。
      </div>
    </Modal>
  )
}
