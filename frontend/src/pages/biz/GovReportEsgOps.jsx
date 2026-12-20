// T50-06：住建/生态/水利三部委法定监管上报 12 项跨表勾稽校验打包中心、集团碳资产 CEA/CCER/GEC 交易台账与 ESG 年报引擎
import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs,
  Loading, Table, Pager, Drawer, Modal, Field, Input, Area, Select, Steps,
  PlantSelect, Search, FilterBar, BizChart, BizIcon, AttachPanel, toast, askText, fmtN, fmtT,
  thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const AUTH_OPTS = [
  { v: 'mohurd', n: '住建部·全国城镇污水处理系统' },
  { v: 'mee', n: '生态环境部·排污许可执行平台' },
  { v: 'mwr', n: '水利部·国家取水许可系统' },
]
const AUTH_SHORT = { mohurd: '住建部', mee: '生态环境部', mwr: '水利部' }
const AUTH_COLOR = { mohurd: 'blue', mee: 'green', mwr: 'purple' }

const PKG_STATUS_OPTS = [
  { v: 'draft', n: '草稿待体检' },
  { v: 'checked', n: '勾稽已校验' },
  { v: 'submitted', n: '已上报待回执' },
  { v: 'accepted', n: '部委已受理归档' },
  { v: 'rejected', n: '已退回补正' },
]
const PKG_STATUS_COLOR = {
  draft: 'red',
  checked: 'blue',
  submitted: 'orange',
  accepted: 'green',
  rejected: 'gray',
}

const ASSET_TYPE_OPTS = [
  { v: 'cea_quota', n: '碳排放配额 (CEA)' },
  { v: 'ccer_credit', n: '国家核证减排量 (CCER)' },
  { v: 'gec_cert', n: '绿色电力证书 (GEC)' },
]
const ASSET_TYPE_COLOR = { cea_quota: 'blue', ccer_credit: 'green', gec_cert: 'purple' }

const TRADE_STATUS_OPTS = [
  { v: 'holding', n: '持有待处' },
  { v: 'listed', n: '挂牌竞价' },
  { v: 'traded', n: '已售出变现' },
  { v: 'retired', n: '已履约注销' },
]
const TRADE_STATUS_COLOR = { holding: 'blue', listed: 'orange', traded: 'green', retired: 'gray' }

const ESG_RATING_OPTS = [
  { v: 'AAA', n: 'AAA 级' },
  { v: 'AA', n: 'AA 级' },
  { v: 'A', n: 'A 级' },
  { v: 'BBB', n: 'BBB 级' },
]
const ESG_RATING_STYLE = {
  AAA: { bg: '#ecfdf5', fg: '#047857', bd: '#6ee7b7', label: 'AAA · 行业标杆领跑' },
  AA: { bg: '#eff6ff', fg: '#1d4ed8', bd: '#93c5fd', label: 'AA · 卓越可持续治理' },
  A: { bg: '#fffbeb', fg: '#b45309', bd: '#fcd34d', label: 'A · 良好稳健达标' },
  BBB: { bg: '#f1f5f9', fg: '#475569', bd: '#cbd5e1', label: 'BBB · 基础合规提升' },
}

const PRINT_CSS = `
@media print {
  body * { visibility: hidden !important; }
  .t50-print-sheet, .t50-print-sheet * { visibility: visible !important; }
  .t50-print-sheet {
    position: fixed !important; left: 0 !important; top: 0 !important;
    width: 100% !important; max-width: none !important;
    padding: 20px 26px !important; background: #fff !important;
    border: none !important; box-shadow: none !important; z-index: 99999 !important;
  }
  .t50-no-print { display: none !important; }
}
`

function showNum(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 1) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

function sludgeRatioColor(r) {
  if (r == null || Number.isNaN(Number(r))) return '#475569'
  const n = Number(r)
  if (n < 0.45 || n > 1.35) return '#dc2626'
  if (n < 0.55 || n > 1.2) return '#d97706'
  return '#047857'
}

function pkgStepIndex(status) {
  if (status === 'draft') return 0
  if (status === 'checked' || status === 'rejected') return 1
  if (status === 'submitted') return 2
  if (status === 'accepted') return 3
  return 0
}

export default function GovReportEsgOps() {
  const [qs, setQs] = useQS()
  const tab = ['packages', 'carbon', 'esg'].includes(qs('tab')) ? qs('tab') : 'packages'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const topPlantId = qs('plantId')
  const plants = usePlants()
  const { me, can } = useBiz() || { can: () => false }
  const actorName = me?.user?.name || me?.user?.username || '--'
  const canGovApprove = can('report.env.approve')
  const canCarbonApprove = can('finance.approve')
  const canEsgPublish = can('finance.approve') || can('report.env.approve')

  const ov = useLoad(() => biz.get('/t50-gov-hse-esg/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data

  const authChartOption = useMemo(() => {
    const list = d?.authoritySeries || []
    if (!list.length) return null
    return {
      legend: { data: ['12项勾稽通过率(%)', '阻塞红牌项数'], top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 52, right: 52, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '通过率%', min: 0, max: 100 },
        { type: 'value', name: '阻塞项', minInterval: 1 },
      ],
      series: [
        {
          name: '12项勾稽通过率(%)',
          type: 'bar',
          barMaxWidth: 38,
          data: list.map(x => Number(x.passRate)),
          itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] },
        },
        {
          name: '阻塞红牌项数',
          type: 'bar',
          yAxisIndex: 1,
          barMaxWidth: 26,
          data: list.map(x => Number(x.blockers)),
          itemStyle: { color: '#ef4444', borderRadius: [4, 4, 0, 0] },
        },
      ],
    }
  }, [d])

  const carbonChartOption = useMemo(() => {
    const list = d?.carbonTypeSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['账面成本(万元)', '公允市值(万元)', '浮动盈亏(万元)'], top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 56, right: 20, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '万元' },
      series: [
        {
          name: '账面成本(万元)',
          type: 'bar',
          barMaxWidth: 24,
          data: list.map(x => Number(x.book)),
          itemStyle: { color: '#94a3b8', borderRadius: [4, 4, 0, 0] },
        },
        {
          name: '公允市值(万元)',
          type: 'bar',
          barMaxWidth: 24,
          data: list.map(x => Number(x.market)),
          itemStyle: { color: '#0ea5e9', borderRadius: [4, 4, 0, 0] },
        },
        {
          name: '浮动盈亏(万元)',
          type: 'bar',
          barMaxWidth: 24,
          data: list.map(x => Number(x.pnl)),
          itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] },
        },
      ],
    }
  }, [d])

  const esgRadarOption = useMemo(() => {
    const list = d?.esgDimSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['维度平均得分'], top: 0, left: 'center', textStyle: { fontSize: 11 } },
      tooltip: { trigger: 'item' },
      radar: {
        radius: '62%',
        center: ['50%', '58%'],
        indicator: list.map(x => ({ name: x.name, max: 100 })),
        splitArea: { areaStyle: { color: ['#f8fafc', '#f1f5f9'] } },
      },
      series: [
        {
          name: 'ESG 维度得分',
          type: 'radar',
          data: [
            {
              value: list.map(x => Number(x.score)),
              name: '维度平均得分',
              areaStyle: { color: 'rgba(16, 185, 129, 0.22)' },
              lineStyle: { color: '#059669', width: 2 },
              itemStyle: { color: '#059669' },
            },
          ],
        },
      ],
    }
  }, [d])

  const pnlNum = d?.carbonPnlWan == null ? null : Number(d.carbonPnlWan)

  return (
    <div className="biz-page">
      <style>{PRINT_CSS}</style>

      <div className="t50-no-print" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, marginBottom: 14, flexWrap: 'wrap' }}>
        <div>
          <h2 style={{ margin: 0, fontSize: 18, color: '#0f172a', display: 'flex', alignItems: 'center', gap: 8 }}>
            <BizIcon n="file" s={19} c="#1677ff" />
            三部委法定监管上报、碳资产交易与 ESG 年报中心
          </h2>
          <div className="biz-muted" style={{ fontSize: 12, marginTop: 3 }}>
            住建 / 生态 / 水利 12 项跨表勾稽体检与阻塞硬拦截 · CEA/CCER/GEC 资产盈亏精算 · ESG 45/30/25 加权评级与 18 项披露
          </div>
        </div>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          <PlantSelect plants={plants} value={topPlantId} onChange={v => setQs({ plantId: v })} />
          <Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>
        </div>
      </div>

      {/* 顶部 6 项核心 KPI */}
      <div className="t50-no-print" style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(175px, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="12项勾稽综合通过率"
          v={d ? showNum(d.govPassRatePct, 1) : '--'}
          unit="%"
          icon="checkCircle"
          tone={d && Number(d.govPassRatePct) >= 90 ? 'green' : 'orange'}
          sub={`受理归档 ${d?.govAcceptedCount ?? '--'} / 总计 ${d?.govPkgCount ?? '--'} 包`}
          onClick={() => setQs({ tab: 'packages' })}
        />
        <Stat
          k="阻塞红牌上报包"
          v={d?.govBlockerPkgCount ?? '--'}
          unit="包"
          icon="alert"
          tone={d?.govBlockerPkgCount > 0 ? 'red' : 'green'}
          color={d?.govBlockerPkgCount > 0 ? '#dc2626' : '#047857'}
          sub={`累计阻塞项 ${d?.govBlockerSum ?? '--'} 条`}
          onClick={() => setQs({ tab: 'packages' })}
        />
        <Stat
          k="待回执归档包"
          v={d?.govPendingCount ?? '--'}
          unit="包"
          icon="clock"
          tone="orange"
          sub="须异人核验并填回执号"
          onClick={() => setQs({ tab: 'packages' })}
        />
        <Stat
          k="碳资产持仓公允市值"
          v={d ? showNum(d.carbonMarketValWan, 2) : '--'}
          unit="万元"
          icon="leaf"
          tone="aqua"
          sub={`在手配额/减排 ${d ? showNum(d.carbonTotalVol, 0) : '--'} tCO2e`}
          onClick={() => setQs({ tab: 'carbon' })}
        />
        <Stat
          k="持仓浮动盈亏"
          v={pnlNum == null ? '--' : `${pnlNum >= 0 ? '+' : ''}${showNum(pnlNum, 2)}`}
          unit="万元"
          icon="trendUp"
          tone={pnlNum != null && pnlNum >= 0 ? 'green' : 'red'}
          color={pnlNum != null && pnlNum >= 0 ? '#047857' : '#dc2626'}
          sub={`已交割变现 ${d ? showNum(d.carbonRealizedWan, 2) : '--'} 万元`}
          onClick={() => setQs({ tab: 'carbon' })}
        />
        <Stat
          k="最新 ESG 披露评级"
          v={d?.esgLatestRating || '--'}
          icon="star"
          tone="purple"
          sub={`综合得分 ${d ? showNum(d.esgLatestScore, 2) : '--'} 分 · ${d?.esgSnapCount ?? '--'} 份`}
          onClick={() => setQs({ tab: 'esg' })}
        />
      </div>

      {/* 双 ECharts 分析图（第三图在 ESG 标签或宽屏辅助展示） */}
      <div className="biz-grid2 t50-no-print" style={{ marginBottom: 14 }}>
        <Card title="三部委上报勾稽通过率与阻塞红牌分布" icon="chart" sub="住建部 / 生态环境部 / 水利部">
          <BizChart option={authChartOption} height={240} />
        </Card>
        <Card
          title={tab === 'esg' ? '集团 ESG 三维得分雷达 (45%E / 30%S / 25%G)' : '碳资产账面成本、公允市值与浮动盈亏'}
          icon={tab === 'esg' ? 'target' : 'leaf'}
          sub={tab === 'esg' ? '环境 / 社会 / 治理均衡度分析' : 'CEA / CCER / GEC 资产组合估值'}
        >
          <BizChart option={tab === 'esg' ? esgRadarOption : carbonChartOption} height={240} />
        </Card>
      </div>

      <div className="t50-no-print" style={{ marginBottom: 12 }}>
        <Tabs
          value={tab}
          onChange={v => setQs({ tab: v })}
          items={[
            { k: 'packages', n: '三部委法定上报 12 项勾稽中心', icon: 'clipboard', c: d?.govBlockerPkgCount },
            { k: 'carbon', n: '碳资产 CEA / CCER / GEC 交易台账', icon: 'leaf', c: d?.carbonAssetCount },
            { k: 'esg', n: '集团 ESG 年报生成与评级', icon: 'book', c: d?.esgSnapCount },
          ]}
        />
      </div>

      {focusId > 0 && (
        <div className="biz-alert t50-no-print" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12, padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'packages' && (
        <GovPackagesPane
          plants={plants}
          plantId={topPlantId}
          actorName={actorName}
          canGovApprove={canGovApprove}
          focusId={focusId}
          onChanged={ov.reload}
        />
      )}
      {tab === 'carbon' && (
        <CarbonAssetsPane
          plants={plants}
          plantId={topPlantId}
          canCarbonApprove={canCarbonApprove}
          focusId={focusId}
          onChanged={ov.reload}
        />
      )}
      {tab === 'esg' && (
        <EsgSnapshotsPane
          plants={plants}
          plantId={topPlantId}
          actorName={actorName}
          canEsgPublish={canEsgPublish}
          focusId={focusId}
          onChanged={ov.reload}
        />
      )}
    </div>
  )
}

// ============================================================================
// Tab 1：三部委法定上报数据包与 12 项跨表勾稽校验中心
// ============================================================================

function GovPackagesPane({ plants, plantId, actorName, canGovApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [authority, setAuthority] = useState('')
  const [pkgStatus, setPkgStatus] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `packages:${focusId}`) {
      focusedRef.current = `packages:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(
    () => biz.get('/t50-gov-hse-esg/gov-packages', { plantId, authority, pkgStatus, kw, page, size: 12 }),
    [plantId, authority, pkgStatus, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const handleExport = () => {
    if (!rows.length) return toast.err('暂无可导出的上报数据包')
    exportCsv(
      '三部委法定监管上报台账.csv',
      ['数据包编号', '厂站', '部委', '统计周期', '水量(万m³)', 'COD削减(t)', '绝干泥(t)', '干泥/COD比', '吨水电耗', 'HJ212有效率%', '通过项', '阻塞项', '状态', '回执号'],
      rows.map(r => [
        r.pkgCode, r.plantName, AUTH_SHORT[r.authority] || r.authority, r.periodLabel,
        r.waterVolWanM3, r.codReducedT, r.drySludgeT, r.sludgeRatioKgPerKgCod,
        r.powerKwhM3, r.onlineValidRatePct, r.passedChecks, r.blockerCount,
        r.pkgStatusName || r.pkgStatus, r.receiptNo || '',
      ]),
    )
  }

  const reloadAll = () => {
    st.reload()
    onChanged?.()
  }

  return (
    <Card
      title="法定监管上报数据包台账"
      icon="clipboard"
      sub="点击任意行打开 12 项跨表勾稽体检清单、阻塞硬拦截说明与《法定监管数据上报核验回执单》打印视图"
      ext={
        <div className="t50-no-print" style={{ display: 'flex', gap: 8 }}>
          <Btn sm icon="file" onClick={handleExport}>导出台账</Btn>
          <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建上报数据包</Btn>
        </div>
      }
    >
      <FilterBar className="t50-no-print" style={{ marginBottom: 10 }}>
        <Select value={authority} onChange={v => { setAuthority(v); setPage(1) }} all="全部部委" options={AUTH_OPTS} style={{ minWidth: 180 }} />
        <Select value={pkgStatus} onChange={v => { setPkgStatus(v); setPage(1) }} all="全部状态" options={PKG_STATUS_OPTS} style={{ minWidth: 130 }} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="包编号 / 周期 / 回执号" />
      </FilterBar>

      {st.loading && !st.data ? (
        <Loading st={st} />
      ) : (
        <>
          <Table
            rows={rows}
            selected={focusId > 0 ? focusId : detailId}
            loading={st.loading}
            onRow={r => setDetailId(r.id)}
            empty="暂无法定上报数据包"
            columns={[
              {
                k: 'pkgCode',
                t: '数据包编号 / 周期',
                w: 175,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600, color: '#0f172a', ...NUM_STYLE }}>{r.pkgCode}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · {r.periodLabel}</div>
                  </div>
                ),
              },
              {
                k: 'authority',
                t: '上报部委',
                w: 112,
                r: r => <Tag c={AUTH_COLOR[r.authority] || 'gray'}>{AUTH_SHORT[r.authority] || r.authority}</Tag>,
              },
              { k: 'waterVolWanM3', t: '水量(万m³)', num: true, w: 102, r: r => <span style={NUM_STYLE}>{showNum(r.waterVolWanM3, 1)}</span> },
              {
                k: 'sludgeRatioKgPerKgCod',
                t: '绝干泥产率',
                num: true,
                w: 106,
                r: r => (
                  <span style={{ ...NUM_STYLE, fontWeight: 600, color: sludgeRatioColor(r.sludgeRatioKgPerKgCod) }} title="法定合理区间 0.45 ~ 1.35 kg绝干泥/kgCOD">
                    {showNum(r.sludgeRatioKgPerKgCod, 3)}
                  </span>
                ),
              },
              {
                k: 'onlineValidRatePct',
                t: 'HJ212有效率',
                num: true,
                w: 102,
                r: r => (
                  <span style={{ ...NUM_STYLE, color: Number(r.onlineValidRatePct) < 90 ? '#dc2626' : '#0f172a' }}>
                    {showPct(r.onlineValidRatePct, 1)}
                  </span>
                ),
              },
              {
                k: 'checks',
                t: '12项勾稽结果',
                w: 145,
                r: r => (
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                    <Tag c="green">{r.passedChecks}/12 通过</Tag>
                    {r.blockerCount > 0 ? <Tag c="red">{r.blockerCount} 阻塞</Tag> : r.failedChecks > 0 ? <Tag c="orange">{r.failedChecks} 提示</Tag> : null}
                  </div>
                ),
              },
              {
                k: 'pkgStatus',
                t: '状态',
                w: 112,
                r: r => <Tag dot c={PKG_STATUS_COLOR[r.pkgStatus] || 'gray'}>{r.pkgStatusName || r.pkgStatus}</Tag>,
              },
              {
                k: 'receiptNo',
                t: '回执编号',
                w: 148,
                r: r => <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.receiptNo || '--'}</span>,
              },
              {
                k: 'op',
                t: '操作',
                w: 96,
                r: r => (
                  <Btn sm icon="eye" onClick={e => { e.stopPropagation(); setDetailId(r.id) }}>体检详情</Btn>
                ),
              },
            ]}
          />
          <Pager page={page} size={12} total={total} onChange={setPage} />
        </>
      )}

      {createOpen && (
        <GovPkgCreateModal
          plants={plants}
          onClose={() => setCreateOpen(false)}
          onSaved={id => { setCreateOpen(false); reloadAll(); if (id) setDetailId(id) }}
        />
      )}

      {detailId && (
        <GovPkgDetailDrawer
          id={detailId}
          actorName={actorName}
          canGovApprove={canGovApprove}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
        />
      )}
    </Card>
  )
}

function GovPkgCreateModal({ plants, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [f, setF] = useState({
    pkgCode: '',
    plantId: plants[0]?.id ? String(plants[0].id) : '',
    authority: 'mohurd',
    periodLabel: thisMonth(),
    waterVolWanM3: '520',
    codReducedT: '1280',
    drySludgeT: '980',
    powerKwhM3: '0.315',
    onlineValidRatePct: '98.5',
    labPassRatePct: '99.2',
    pendingMarkCount: '0',
    note: '',
  })
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const cod = Number(f.codReducedT)
  const sludge = Number(f.drySludgeT)
  const ratio = cod > 0 ? sludge / cod : null
  const ratioBad = ratio != null && (ratio < 0.45 || ratio > 1.35)

  const submit = async () => {
    const r = await act(() => biz.post('/t50-gov-hse-esg/gov-packages', {
      pkgCode: f.pkgCode.trim(),
      plantId: Number(f.plantId),
      authority: f.authority,
      periodLabel: f.periodLabel.trim(),
      waterVolWanM3: Number(f.waterVolWanM3),
      codReducedT: Number(f.codReducedT),
      drySludgeT: Number(f.drySludgeT),
      powerKwhM3: Number(f.powerKwhM3),
      onlineValidRatePct: Number(f.onlineValidRatePct),
      labPassRatePct: Number(f.labPassRatePct),
      pendingMarkCount: Number(f.pendingMarkCount),
      note: f.note.trim(),
    }), '数据包已创建并完成 12 项跨表勾稽体检')
    if (r) onSaved(r.id)
  }

  return (
    <Modal
      title="新建三部委法定监管上报数据包"
      width={680}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>创建并运行 12 项勾稽</Btn>
        </>
      }
    >
      <div className="biz-grid2" style={{ gap: 12 }}>
        <Field label="归属厂站" req>
          <PlantSelect all={false} plants={plants} value={f.plantId} onChange={v => set('plantId', v)} />
        </Field>
        <Field label="目标上报部委" req>
          <Select value={f.authority} onChange={v => set('authority', v)} options={AUTH_OPTS} />
        </Field>
        <Field label="统计周期" req hint="格式示例：2026-11 / 2026-Q4 / 2026年度">
          <Input value={f.periodLabel} onChange={v => set('periodLabel', v)} placeholder="2026-11" />
        </Field>
        <Field label="数据包编号（留空自动生成）">
          <Input value={f.pkgCode} onChange={v => set('pkgCode', v)} placeholder="GOV-ZJ-202611-P01" />
        </Field>
        <Field label="本期水量 (万m³)" req>
          <Input type="number" value={f.waterVolWanM3} onChange={v => set('waterVolWanM3', v)} />
        </Field>
        <Field label="COD 削减总量 (t)" req>
          <Input type="number" value={f.codReducedT} onChange={v => set('codReducedT', v)} />
        </Field>
        <Field label="绝干污泥量 (t)" req>
          <Input type="number" value={f.drySludgeT} onChange={v => set('drySludgeT', v)} />
        </Field>
        <Field label="吨水电耗 (kWh/m³)" req hint="合理区间 0.15 ~ 0.85">
          <Input type="number" step="0.001" value={f.powerKwhM3} onChange={v => set('powerKwhM3', v)} />
        </Field>
        <Field label="HJ 212 在线有效率 (%)" req hint="红线 ≥ 90%">
          <Input type="number" step="0.1" value={f.onlineValidRatePct} onChange={v => set('onlineValidRatePct', v)} />
        </Field>
        <Field label="LIMS 化验达标率 (%)" req hint="红线 ≥ 95%">
          <Input type="number" step="0.1" value={f.labPassRatePct} onChange={v => set('labPassRatePct', v)} />
        </Field>
        <Field label="未审结在线异常标记数" hint="必须为 0 方可上报">
          <Input type="number" value={f.pendingMarkCount} onChange={v => set('pendingMarkCount', v)} />
        </Field>
        <Field label="实时绝干泥产率预检">
          <div style={{
            padding: '7px 10px', borderRadius: 6, fontSize: 13, fontWeight: 600, ...NUM_STYLE,
            background: ratioBad ? '#fef2f2' : '#ecfdf5',
            color: ratioBad ? '#dc2626' : '#047857',
            border: `1px solid ${ratioBad ? '#fecaca' : '#a7f3d0'}`,
          }}>
            {ratio == null ? '--' : `${ratio.toFixed(4)} kg干泥/kgCOD`}
            {ratioBad ? '（超出 0.45~1.35 红牌区间！）' : '（合理区间内）'}
          </div>
        </Field>
        <Field label="编制备注" full>
          <Area rows={2} value={f.note} onChange={v => set('note', v)} placeholder="选填本期口径调整或核查说明" />
        </Field>
      </div>
    </Modal>
  )
}

function GovPkgDetailDrawer({ id, actorName, canGovApprove, onClose, onChanged }) {
  const [act, busy] = useAct()
  const st = useLoad(() => biz.get(`/t50-gov-hse-esg/gov-packages/${id}/detail`), [id])
  const pkg = st.data?.pkg
  const checks = st.data?.checks || []

  const runChecks = async () => {
    const r = await act(() => biz.post(`/t50-gov-hse-esg/gov-packages/${id}/run-checks`), '12 项跨表勾稽校验已完成')
    if (r) { st.reload(); onChanged?.() }
  }

  const submitPkg = async () => {
    const r = await act(() => biz.post(`/t50-gov-hse-esg/gov-packages/${id}/submit`), '上报数据包已锁账提交，等待部委回执')
    if (r) { st.reload(); onChanged?.() }
  }

  const acceptPkg = async () => {
    const rcp = await askText('请输入部委法定上报电子回执编号（必填，异人审核）', {
      required: true,
      placeholder: '如 MOHURD-2026-11-08421',
      okText: '确认受理归档',
    })
    if (!rcp) return
    const r = await act(() => biz.post(`/t50-gov-hse-esg/gov-packages/${id}/accept`, {
      action: 'accept',
      receiptNo: rcp,
      note: '经核验回执一致正式归档',
    }), '已完成部委回执受理归档')
    if (r) { st.reload(); onChanged?.() }
  }

  const rejectPkg = async () => {
    const reason = await askText('请输入退回补正原因说明（必填）', {
      required: true,
      danger: true,
      placeholder: '说明需补正的台账或异常项',
      okText: '退回补正',
    })
    if (!reason) return
    const r = await act(() => biz.post(`/t50-gov-hse-esg/gov-packages/${id}/accept`, {
      action: 'reject',
      note: reason,
    }), '已退回补正')
    if (r) { st.reload(); onChanged?.() }
  }

  return (
    <Drawer
      width={840}
      title={pkg ? `法定监管上报核验 · ${pkg.pkgCode}` : '法定上报数据包详情'}
      sub={pkg ? `${pkg.plantName || '--'} · ${pkg.authorityName || pkg.authority} · ${pkg.periodLabel}` : ''}
      onClose={onClose}
      ext={
        pkg && (
          <div className="t50-no-print" style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            <Btn sm icon="file" onClick={() => window.print()}>打印核验回执单</Btn>
            {pkg.pkgStatus !== 'accepted' && (
              <Btn sm icon="refresh" loading={busy} onClick={runChecks}>重跑 12 项勾稽</Btn>
            )}
            {canGovApprove && (pkg.pkgStatus === 'draft' || pkg.pkgStatus === 'checked' || pkg.pkgStatus === 'rejected') && (
              <Btn sm kind="pri" icon="send" loading={busy} onClick={submitPkg}>上报锁账</Btn>
            )}
            {canGovApprove && pkg.pkgStatus === 'submitted' && (
              <>
                <Btn sm kind="ok" icon="check" loading={busy} onClick={acceptPkg}>录入回执归档</Btn>
                <Btn sm kind="danger" icon="x" loading={busy} onClick={rejectPkg}>退回补正</Btn>
              </>
            )}
          </div>
        )
      }
    >
      {st.loading && !pkg ? (
        <Loading st={st} />
      ) : !pkg ? null : (
        <div>
          <div className="t50-no-print" style={{ marginBottom: 14, padding: '12px 16px', background: '#f8fafc', borderRadius: 10, border: '1px solid #e2e8f0' }}>
            <Steps
              cur={pkgStepIndex(pkg.pkgStatus)}
              finished={pkg.pkgStatus === 'accepted'}
              items={[
                { n: '数据归集与草稿', sub: pkg.submitterName || '--' },
                { n: '12项跨表勾稽体检', sub: `${pkg.passedChecks}/12 通过` },
                { n: '上报锁账提交', sub: pkg.submittedAt ? fmtT(pkg.submittedAt) : '待提交' },
                { n: '部委回执归档', sub: pkg.receiptNo || '待录入' },
              ]}
            />
          </div>

          {pkg.blockerCount > 0 && (
            <div className="t50-no-print" style={{ marginBottom: 14, padding: '10px 14px', borderRadius: 8, background: '#fef2f2', border: '1px solid #fecaca', color: '#991b1b', fontSize: 13 }}>
              <BizIcon n="alert" s={15} c="#dc2626" style={{ verticalAlign: -3, marginRight: 6 }} />
              <b>硬门禁阻断提醒：</b>当前数据包存在 <b>{pkg.blockerCount}</b> 项阻塞级勾稽红牌未通过，系统已严禁执行「上报锁账」。请按下方红牌明细核查整改后重跑勾稽。
            </div>
          )}

          {/* 可打印标准单据：《法定监管数据上报核验回执单》 */}
          <div className="t50-print-sheet" style={{ background: '#fff', border: '1.5px solid #1e293b', borderRadius: 6, padding: 18 }}>
            <div style={{ textAlign: 'center', borderBottom: '2px solid #0f172a', paddingBottom: 10, marginBottom: 12 }}>
              <div style={{ fontSize: 18, fontWeight: 700, color: '#0f172a', letterSpacing: 1 }}>法定监管数据上报核验回执单</div>
              <div style={{ fontSize: 12, color: '#475569', marginTop: 4 }}>
                {pkg.authorityName || pkg.authority} · 编号：{pkg.pkgCode} · 打印人：{actorName}
              </div>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 8, marginBottom: 14, fontSize: 12 }}>
              <div style={{ padding: 8, background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 4 }}>
                <div className="biz-muted">归属厂站</div>
                <div style={{ fontWeight: 600, marginTop: 2 }}>{pkg.plantName || '--'}</div>
              </div>
              <div style={{ padding: 8, background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 4 }}>
                <div className="biz-muted">统计周期</div>
                <div style={{ fontWeight: 600, marginTop: 2, ...NUM_STYLE }}>{pkg.periodLabel}</div>
              </div>
              <div style={{ padding: 8, background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 4 }}>
                <div className="biz-muted">绝干泥产率 (0.45~1.35)</div>
                <div style={{ fontWeight: 700, marginTop: 2, color: sludgeRatioColor(pkg.sludgeRatioKgPerKgCod), ...NUM_STYLE }}>
                  {showNum(pkg.sludgeRatioKgPerKgCod, 4)}
                </div>
              </div>
              <div style={{ padding: 8, background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 4 }}>
                <div className="biz-muted">部委回执号</div>
                <div style={{ fontWeight: 600, marginTop: 2, ...NUM_STYLE }}>{pkg.receiptNo || '待核验录入'}</div>
              </div>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 8, marginBottom: 14, fontSize: 12, textAlign: 'center' }}>
              <div style={{ border: '1px solid #cbd5e1', padding: '6px 4px', borderRadius: 4 }}>
                <div className="biz-muted">本期水量</div>
                <b style={NUM_STYLE}>{showNum(pkg.waterVolWanM3, 1)} 万m³</b>
              </div>
              <div style={{ border: '1px solid #cbd5e1', padding: '6px 4px', borderRadius: 4 }}>
                <div className="biz-muted">COD 削减量</div>
                <b style={NUM_STYLE}>{showNum(pkg.codReducedT, 1)} t</b>
              </div>
              <div style={{ border: '1px solid #cbd5e1', padding: '6px 4px', borderRadius: 4 }}>
                <div className="biz-muted">绝干污泥量</div>
                <b style={NUM_STYLE}>{showNum(pkg.drySludgeT, 1)} t</b>
              </div>
              <div style={{ border: '1px solid #cbd5e1', padding: '6px 4px', borderRadius: 4 }}>
                <div className="biz-muted">吨水电耗</div>
                <b style={NUM_STYLE}>{showNum(pkg.powerKwhM3, 3)} kWh/m³</b>
              </div>
              <div style={{ border: '1px solid #cbd5e1', padding: '6px 4px', borderRadius: 4 }}>
                <div className="biz-muted">HJ212 有效率</div>
                <b style={{ ...NUM_STYLE, color: Number(pkg.onlineValidRatePct) < 90 ? '#dc2626' : '#0f172a' }}>
                  {showPct(pkg.onlineValidRatePct, 1)}
                </b>
              </div>
            </div>

            <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 8, color: '#0f172a' }}>
              12 项跨表与逻辑勾稽校验逐条明细（通过 {pkg.passedChecks} / 失败 {pkg.failedChecks} / 阻塞 {pkg.blockerCount}）
            </div>
            <table className="biz-table" style={{ fontSize: 12 }}>
              <thead>
                <tr>
                  <th style={{ width: 68 }}>编号</th>
                  <th style={{ width: 170 }}>校验项 / 类别</th>
                  <th style={{ width: 135 }}>法定基准值</th>
                  <th style={{ width: 135 }}>实报/实测值</th>
                  <th style={{ width: 76 }}>结果</th>
                  <th>诊断结论与数据源</th>
                </tr>
              </thead>
              <tbody>
                {checks.map(ck => (
                  <tr
                    key={ck.code}
                    style={{
                      background: !ck.passed && ck.severity === 'blocker' ? '#fef2f2' : !ck.passed ? '#fffbeb' : undefined,
                    }}
                  >
                    <td style={{ fontWeight: 600, ...NUM_STYLE }}>{ck.code}</td>
                    <td>
                      <div style={{ fontWeight: 600 }}>{ck.name}</div>
                      <div className="biz-muted" style={{ fontSize: 11 }}>{ck.category} · {ck.severity === 'blocker' ? '阻塞级' : '提示级'}</div>
                    </td>
                    <td style={NUM_STYLE}>{ck.expected}</td>
                    <td style={{ fontWeight: 600, color: ck.passed ? '#047857' : '#dc2626', ...NUM_STYLE }}>{ck.actual}</td>
                    <td>
                      {ck.passed ? (
                        <Tag c="green">通过</Tag>
                      ) : ck.severity === 'blocker' ? (
                        <Tag c="red">红牌阻塞</Tag>
                      ) : (
                        <Tag c="orange">警示提示</Tag>
                      )}
                    </td>
                    <td>
                      <div style={{ color: ck.passed ? '#334155' : '#991b1b' }}>{ck.msg}</div>
                      <div className="biz-muted" style={{ fontSize: 11 }}>数据来源：{ck.source}</div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>

            <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 16, paddingTop: 10, borderTop: '1px dashed #cbd5e1', fontSize: 12 }}>
              <span>提交人：{pkg.submitterName || '--'}</span>
              <span>核验审签人（异人）：{pkg.approverName || '--'}</span>
              <span>核验状态：{pkg.pkgStatusName || pkg.pkgStatus}</span>
              <span>印章日期：{fmtT(new Date()).slice(0, 10)}</span>
            </div>
          </div>

          <div className="t50-no-print" style={{ marginTop: 14 }}>
            <AttachPanel bizType="gov_package" bizId={pkg.id} plantId={pkg.plantId} canEdit={canGovApprove} title="佐证附件与影像留档" />
          </div>
        </div>
      )}
    </Drawer>
  )
}

// ============================================================================
// Tab 2：集团碳资产 CEA / CCER / GEC 交易台账
// ============================================================================

function CarbonAssetsPane({ plants, plantId, canCarbonApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [assetType, setAssetType] = useState('')
  const [tradeStatus, setTradeStatus] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [disposeTarget, setDisposeTarget] = useState(null)

  const st = useLoad(
    () => biz.get('/t50-gov-hse-esg/carbon-assets', { plantId, assetType, tradeStatus, kw, page, size: 12 }),
    [plantId, assetType, tradeStatus, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const reloadAll = () => {
    st.reload()
    onChanged?.()
  }

  return (
    <Card
      title="碳排放配额 (CEA)、CCER 与绿证 (GEC) 资产组合"
      icon="leaf"
      sub="自动精算账面成本、公允市值与浮动盈亏；已交易/已注销资产严禁重复处置"
      ext={
        <div className="t50-no-print" style={{ display: 'flex', gap: 8 }}>
          <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记碳资产</Btn>
        </div>
      }
    >
      <FilterBar className="t50-no-print" style={{ marginBottom: 10 }}>
        <Select value={assetType} onChange={v => { setAssetType(v); setPage(1) }} all="全部资产类型" options={ASSET_TYPE_OPTS} style={{ minWidth: 165 }} />
        <Select value={tradeStatus} onChange={v => { setTradeStatus(v); setPage(1) }} all="全部状态" options={TRADE_STATUS_OPTS} style={{ minWidth: 130 }} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号 / 项目 / 登记号" />
      </FilterBar>

      {st.loading && !st.data ? (
        <Loading st={st} />
      ) : (
        <>
          <Table
            rows={rows}
            selected={focusId > 0 ? focusId : null}
            loading={st.loading}
            empty="暂无碳资产台账记录"
            columns={[
              {
                k: 'assetCode',
                t: '资产编号 / 来源项目',
                w: 220,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600, color: '#0f172a', ...NUM_STYLE }}>{r.assetCode}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.projectSource}</div>
                  </div>
                ),
              },
              {
                k: 'assetType',
                t: '类型 / 年份',
                w: 150,
                r: r => (
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <Tag c={ASSET_TYPE_COLOR[r.assetType] || 'gray'}>
                      {r.assetType === 'cea_quota' ? 'CEA' : r.assetType === 'ccer_credit' ? 'CCER' : 'GEC'}
                    </Tag>
                    <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.vintageYear}</span>
                  </div>
                ),
              },
              { k: 'plantName', t: '归属厂站', w: 100 },
              { k: 'volumeTco2e', t: '核证量(tCO2e)', num: true, w: 112, r: r => <span style={NUM_STYLE}>{showNum(r.volumeTco2e, 0)}</span> },
              {
                k: 'unitCostYuan',
                t: '成本/市价(元/t)',
                num: true,
                w: 126,
                r: r => <span style={NUM_STYLE}>{showNum(r.unitCostYuan, 1)} / <b>{showNum(r.marketPriceYuan, 1)}</b></span>,
              },
              { k: 'marketValWan', t: '公允市值(万元)', num: true, w: 112, r: r => <span style={NUM_STYLE}>{showNum(r.marketValWan, 2)}</span> },
              {
                k: 'unrealizedPnlWan',
                t: '浮盈/变现(万元)',
                num: true,
                w: 124,
                r: r => r.tradeStatus === 'traded' ? (
                  <span style={{ color: '#047857', fontWeight: 600, ...NUM_STYLE }}>已变现 {showNum(r.realizedRevWan, 2)}</span>
                ) : (
                  <span style={{ color: Number(r.unrealizedPnlWan) >= 0 ? '#047857' : '#dc2626', fontWeight: 600, ...NUM_STYLE }}>
                    {Number(r.unrealizedPnlWan) >= 0 ? '+' : ''}{showNum(r.unrealizedPnlWan, 2)}
                  </span>
                ),
              },
              {
                k: 'tradeStatus',
                t: '状态',
                w: 102,
                r: r => <Tag dot c={TRADE_STATUS_COLOR[r.tradeStatus] || 'gray'}>{r.tradeStatusName || r.tradeStatus}</Tag>,
              },
              {
                k: 'op',
                t: '操作',
                w: 104,
                r: r => (r.tradeStatus === 'holding' || r.tradeStatus === 'listed') ? (
                  canCarbonApprove ? (
                    <Btn sm kind="pri" icon="money" onClick={() => setDisposeTarget(r)}>交易/注销</Btn>
                  ) : (
                    <span className="biz-muted" style={{ fontSize: 12 }}>待审批权限</span>
                  )
                ) : (
                  <span className="biz-muted" style={{ fontSize: 12 }}>已锁结</span>
                ),
              },
            ]}
          />
          <Pager page={page} size={12} total={total} onChange={setPage} />
        </>
      )}

      {createOpen && (
        <CarbonCreateModal
          plants={plants}
          onClose={() => setCreateOpen(false)}
          onSaved={() => { setCreateOpen(false); reloadAll() }}
        />
      )}
      {disposeTarget && (
        <CarbonDisposeModal
          asset={disposeTarget}
          onClose={() => setDisposeTarget(null)}
          onSaved={() => { setDisposeTarget(null); reloadAll() }}
        />
      )}
    </Card>
  )
}

function CarbonCreateModal({ plants, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [f, setF] = useState({
    plantId: plants[0]?.id ? String(plants[0].id) : '',
    assetType: 'ccer_credit',
    projectSource: '',
    vintageYear: '2026',
    registryNo: '',
    volumeTco2e: '2500',
    unitCostYuan: '52',
    marketPriceYuan: '79.5',
    tradeStatus: 'holding',
    note: '',
  })
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const mktWan = Number(f.volumeTco2e) * Number(f.marketPriceYuan) / 10000
  const pnlWan = (Number(f.marketPriceYuan) - Number(f.unitCostYuan)) * Number(f.volumeTco2e) / 10000

  const submit = async () => {
    const r = await act(() => biz.post('/t50-gov-hse-esg/carbon-assets', {
      plantId: Number(f.plantId),
      assetType: f.assetType,
      projectSource: f.projectSource.trim(),
      vintageYear: Number(f.vintageYear),
      registryNo: f.registryNo.trim(),
      volumeTco2e: Number(f.volumeTco2e),
      unitCostYuan: Number(f.unitCostYuan),
      marketPriceYuan: Number(f.marketPriceYuan),
      tradeStatus: f.tradeStatus,
      note: f.note.trim(),
    }), '碳资产登记成功并已精算市值盈亏')
    if (r) onSaved()
  }

  return (
    <Modal
      title="登记集团碳资产 / 绿电证书"
      width={620}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>保存登记</Btn>
        </>
      }
    >
      <div className="biz-grid2" style={{ gap: 12 }}>
        <Field label="归属厂站" req>
          <PlantSelect all={false} plants={plants} value={f.plantId} onChange={v => set('plantId', v)} />
        </Field>
        <Field label="资产类型" req>
          <Select value={f.assetType} onChange={v => set('assetType', v)} options={ASSET_TYPE_OPTS} />
        </Field>
        <Field label="来源项目名称" req full>
          <Input value={f.projectSource} onChange={v => set('projectSource', v)} placeholder="如：厂区屋顶 2MW 光伏并网减排项目" />
        </Field>
        <Field label="签发年份" req>
          <Input type="number" value={f.vintageYear} onChange={v => set('vintageYear', v)} />
        </Field>
        <Field label="登记机构编号">
          <Input value={f.registryNo} onChange={v => set('registryNo', v)} placeholder="BJ-CCER-2026-XXXXX" />
        </Field>
        <Field label="核证数量 (tCO2e)" req>
          <Input type="number" value={f.volumeTco2e} onChange={v => set('volumeTco2e', v)} />
        </Field>
        <Field label="初始状态">
          <Select value={f.tradeStatus} onChange={v => set('tradeStatus', v)} options={[{ v: 'holding', n: '持有待处' }, { v: 'listed', n: '挂牌竞价' }]} />
        </Field>
        <Field label="开发/购入成本 (元/t)" req>
          <Input type="number" step="0.1" value={f.unitCostYuan} onChange={v => set('unitCostYuan', v)} />
        </Field>
        <Field label="当前市场参考价 (元/t)" req>
          <Input type="number" step="0.1" value={f.marketPriceYuan} onChange={v => set('marketPriceYuan', v)} />
        </Field>
        <Field label="服务端精算预览" full>
          <div style={{ padding: '8px 12px', background: '#f0fdf4', border: '1px solid #bbf7d0', borderRadius: 6, fontSize: 13, ...NUM_STYLE }}>
            预计公允市值：<b>{Number.isFinite(mktWan) ? mktWan.toFixed(4) : '--'} 万元</b>　|　
            预计浮动盈亏：<b style={{ color: pnlWan >= 0 ? '#047857' : '#dc2626' }}>{Number.isFinite(pnlWan) ? `${pnlWan >= 0 ? '+' : ''}${pnlWan.toFixed(4)}` : '--'} 万元</b>
          </div>
        </Field>
        <Field label="备注说明" full>
          <Area rows={2} value={f.note} onChange={v => set('note', v)} />
        </Field>
      </div>
    </Modal>
  )
}

function CarbonDisposeModal({ asset, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [action, setAction] = useState('trade')
  const [price, setPrice] = useState(String(asset.marketPriceYuan))
  const [note, setNote] = useState('')
  const estRev = Number(asset.volumeTco2e) * Number(price) / 10000

  const submit = async () => {
    const r = await act(() => biz.post(`/t50-gov-hse-esg/carbon-assets/${asset.id}/dispose`, {
      action,
      tradedPriceYuan: action === 'trade' ? Number(price) : 0,
      note: note.trim(),
    }), action === 'trade' ? '碳资产已交割变现' : '碳资产已完成履约注销')
    if (r) onSaved()
  }

  return (
    <Modal
      title={`碳资产处置 · ${asset.assetCode}`}
      width={520}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind={action === 'trade' ? 'pri' : 'danger'} loading={busy} onClick={submit}>
            {action === 'trade' ? '确认出售交割' : '确认履约注销'}
          </Btn>
        </>
      }
    >
      <div style={{ marginBottom: 12, padding: 10, background: '#f8fafc', borderRadius: 6, fontSize: 12, lineHeight: 1.8 }}>
        <div><b>来源项目：</b>{asset.projectSource}</div>
        <div><b>持仓数量：</b><span style={NUM_STYLE}>{showNum(asset.volumeTco2e, 0)} tCO2e</span>　<b>成本价：</b>{showNum(asset.unitCostYuan, 1)} 元/t　<b>市场价：</b>{showNum(asset.marketPriceYuan, 1)} 元/t</div>
      </div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <Field label="处置动作" req>
          <Select
            value={action}
            onChange={setAction}
            options={[
              { v: 'trade', n: '出售变现 (记入已实现收益)' },
              { v: 'retire', n: '履约注销抵扣 (集团碳清缴锁死)' },
            ]}
          />
        </Field>
        {action === 'trade' && (
          <Field label="成交单价 (元/t)" req hint={`预计变现金额：${Number.isFinite(estRev) ? estRev.toFixed(4) : '--'} 万元`}>
            <Input type="number" step="0.1" value={price} onChange={setPrice} />
          </Field>
        )}
        <Field label="交割/注销说明">
          <Area rows={2} value={note} onChange={setNote} placeholder="填写交易对手方、协议编号或清缴年度" />
        </Field>
      </div>
    </Modal>
  )
}

// ============================================================================
// Tab 3：集团 ESG 可持续发展年报生成与评级引擎
// ============================================================================

function EsgSnapshotsPane({ plants, plantId, actorName, canEsgPublish, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [esgRating, setEsgRating] = useState('')
  const [genOpen, setGenOpen] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `esg:${focusId}`) {
      focusedRef.current = `esg:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(
    () => biz.get('/t50-gov-hse-esg/esg-snapshots', { plantId, esgRating, page, size: 12 }),
    [plantId, esgRating, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const reloadAll = () => {
    st.reload()
    onChanged?.()
  }

  return (
    <Card
      title="集团年度 ESG 可持续发展快照与评级档案"
      icon="book"
      sub="按 45% 环境(E) + 30% 社会(S) + 25% 治理(G) 模型加权核算，点击打开 18 项披露指标与年报打印视图"
      ext={
        <div className="t50-no-print">
          <Btn sm kind="pri" icon="plus" onClick={() => setGenOpen(true)}>生成 ESG 评估快照</Btn>
        </div>
      }
    >
      <FilterBar className="t50-no-print" style={{ marginBottom: 10 }}>
        <Select value={esgRating} onChange={v => { setEsgRating(v); setPage(1) }} all="全部评级" options={ESG_RATING_OPTS} style={{ minWidth: 130 }} />
      </FilterBar>

      {st.loading && !st.data ? (
        <Loading st={st} />
      ) : (
        <>
          <Table
            rows={rows}
            selected={focusId > 0 ? focusId : detailId}
            loading={st.loading}
            onRow={r => setDetailId(r.id)}
            empty="暂无 ESG 可持续发展评估快照"
            columns={[
              {
                k: 'snapCode',
                t: '快照编号 / 年度',
                w: 170,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.snapCode}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · {r.reportYear}年度</div>
                  </div>
                ),
              },
              { k: 'envScore', t: '环境 (E·45%)', num: true, w: 108, r: r => <span style={{ color: '#047857', fontWeight: 600, ...NUM_STYLE }}>{showNum(r.envScore, 1)}</span> },
              { k: 'socScore', t: '社会 (S·30%)', num: true, w: 108, r: r => <span style={{ color: '#1d4ed8', fontWeight: 600, ...NUM_STYLE }}>{showNum(r.socScore, 1)}</span> },
              { k: 'govScore', t: '治理 (G·25%)', num: true, w: 108, r: r => <span style={{ color: '#6d28d9', fontWeight: 600, ...NUM_STYLE }}>{showNum(r.govScore, 1)}</span> },
              { k: 'totalEsgScore', t: '加权总分', num: true, w: 98, r: r => <b style={{ fontSize: 14, ...NUM_STYLE }}>{showNum(r.totalEsgScore, 2)}</b> },
              {
                k: 'esgRating',
                t: '评级',
                w: 92,
                r: r => {
                  const s = ESG_RATING_STYLE[r.esgRating] || ESG_RATING_STYLE.BBB
                  return (
                    <span style={{ display: 'inline-block', padding: '2px 10px', borderRadius: 99, fontWeight: 700, fontSize: 12, background: s.bg, color: s.fg, border: `1px solid ${s.bd}` }}>
                      {r.esgRating}
                    </span>
                  )
                },
              },
              {
                k: 'snapStatus',
                t: '发布状态',
                w: 112,
                r: r => <Tag dot c={r.snapStatus === 'published' ? 'green' : 'orange'}>{r.snapStatusName || r.snapStatus}</Tag>,
              },
              { k: 'publisherName', t: '签发人', w: 90 },
              {
                k: 'op',
                t: '操作',
                w: 102,
                r: r => <Btn sm icon="book" onClick={e => { e.stopPropagation(); setDetailId(r.id) }}>查看年报</Btn>,
              },
            ]}
          />
          <Pager page={page} size={12} total={total} onChange={setPage} />
        </>
      )}

      {genOpen && (
        <EsgGenerateModal
          plants={plants}
          onClose={() => setGenOpen(false)}
          onSaved={id => { setGenOpen(false); reloadAll(); if (id) setDetailId(id) }}
        />
      )}
      {detailId && (
        <EsgDetailDrawer
          id={detailId}
          actorName={actorName}
          canEsgPublish={canEsgPublish}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
        />
      )}
    </Card>
  )
}

function EsgGenerateModal({ plants, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [f, setF] = useState({
    plantId: plants[0]?.id ? String(plants[0].id) : '',
    reportYear: '2026',
    envScore: '92.5',
    socScore: '90.0',
    govScore: '89.0',
    executiveSummary: '',
  })
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const total = 0.45 * Number(f.envScore) + 0.30 * Number(f.socScore) + 0.25 * Number(f.govScore)
  const rating = total >= 90 ? 'AAA' : total >= 82 ? 'AA' : total >= 74 ? 'A' : 'BBB'

  const submit = async () => {
    const body = {
      plantId: Number(f.plantId),
      reportYear: Number(f.reportYear),
      executiveSummary: f.executiveSummary.trim(),
    }
    if (f.envScore !== '') body.envScore = Number(f.envScore)
    if (f.socScore !== '') body.socScore = Number(f.socScore)
    if (f.govScore !== '') body.govScore = Number(f.govScore)
    const r = await act(() => biz.post('/t50-gov-hse-esg/esg-snapshots/generate', body), '已生成 ESG 综合评级快照与 18 项披露指标')
    if (r) onSaved(r.id)
  }

  return (
    <Modal
      title="聚合生成 ESG 可持续发展快照"
      width={560}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>生成年报快照</Btn>
        </>
      }
    >
      <div className="biz-grid2" style={{ gap: 12 }}>
        <Field label="归属厂站" req>
          <PlantSelect all={false} plants={plants} value={f.plantId} onChange={v => set('plantId', v)} />
        </Field>
        <Field label="报告年度" req>
          <Input type="number" value={f.reportYear} onChange={v => set('reportYear', v)} />
        </Field>
        <Field label="环境 E 得分 (45%)" hint="留空自动从真实台账核算">
          <Input type="number" step="0.1" value={f.envScore} onChange={v => set('envScore', v)} />
        </Field>
        <Field label="社会 S 得分 (30%)" hint="0 ~ 100">
          <Input type="number" step="0.1" value={f.socScore} onChange={v => set('socScore', v)} />
        </Field>
        <Field label="治理 G 得分 (25%)" hint="0 ~ 100">
          <Input type="number" step="0.1" value={f.govScore} onChange={v => set('govScore', v)} />
        </Field>
        <Field label="加权评级预估">
          <div style={{ padding: '7px 10px', borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1', fontSize: 13, fontWeight: 700, ...NUM_STYLE }}>
            {Number.isFinite(total) ? `${total.toFixed(2)} 分 · ${rating} 级` : '--'}
          </div>
        </Field>
        <Field label="管理层综述（留空自动生成）" full>
          <Area rows={3} value={f.executiveSummary} onChange={v => set('executiveSummary', v)} placeholder="可选填写年度绿色转型、低碳收益及合规治理亮点" />
        </Field>
      </div>
    </Modal>
  )
}

function EsgDetailDrawer({ id, actorName, canEsgPublish, onClose, onChanged }) {
  const [act, busy] = useAct()
  const [dimFilter, setDimFilter] = useState('ALL')
  const st = useLoad(() => biz.get(`/t50-gov-hse-esg/esg-snapshots/${id}/detail`), [id])
  const snap = st.data?.snapshot
  const metrics = st.data?.metrics || []
  const linked = st.data?.linkedSources || null
  const filteredMetrics = useMemo(
    () => (dimFilter === 'ALL' ? metrics : metrics.filter(m => m.dim === dimFilter)),
    [metrics, dimFilter],
  )

  const publishSnap = async () => {
    const r = await act(() => biz.post(`/t50-gov-hse-esg/esg-snapshots/${id}/publish`), 'ESG 年度报告快照已正式披露发布')
    if (r) { st.reload(); onChanged?.() }
  }

  const rs = ESG_RATING_STYLE[snap?.esgRating] || ESG_RATING_STYLE.BBB

  return (
    <Drawer
      width={840}
      title={snap ? `ESG 可持续发展报告 · ${snap.snapCode}` : 'ESG 年报详情'}
      sub={snap ? `${snap.plantName || '--'} · ${snap.reportYear}年度` : ''}
      onClose={onClose}
      ext={
        snap && (
          <div className="t50-no-print" style={{ display: 'flex', gap: 6 }}>
            <Btn sm icon="file" onClick={() => window.print()}>打印年度 ESG 报告</Btn>
            {canEsgPublish && snap.snapStatus === 'draft' && (
              <Btn sm kind="ok" icon="check" loading={busy} onClick={publishSnap}>正式披露发布</Btn>
            )}
          </div>
        )
      }
    >
      {st.loading && !snap ? (
        <Loading st={st} />
      ) : !snap ? null : (
        <div className="t50-print-sheet" style={{ background: '#fff', border: '1.5px solid #0f172a', borderRadius: 6, padding: 20 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', borderBottom: '2px solid #0f172a', paddingBottom: 12, marginBottom: 16 }}>
            <div>
              <div style={{ fontSize: 19, fontWeight: 700, color: '#0f172a' }}>水务集团年度 ESG 可持续发展报告</div>
              <div style={{ fontSize: 12, color: '#475569', marginTop: 4 }}>
                报告对象：{snap.plantName || '--'} · 报告年度：{snap.reportYear} · 编码：{snap.snapCode}
              </div>
            </div>
            <div style={{ textAlign: 'center', padding: '10px 18px', borderRadius: 10, background: rs.bg, border: `2px solid ${rs.bd}` }}>
              <div style={{ fontSize: 28, fontWeight: 800, color: rs.fg, lineHeight: 1.05 }}>{snap.esgRating}</div>
              <div style={{ fontSize: 11, color: rs.fg, marginTop: 2, fontWeight: 600 }}>{showNum(snap.totalEsgScore, 2)} 分</div>
            </div>
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 12, marginBottom: 14 }}>
            {[
              { lbl: '环境维度 (E · 权重 45%)', val: snap.envScore, fg: '#047857', bg: '#ecfdf5', bar: '#10b981' },
              { lbl: '社会维度 (S · 权重 30%)', val: snap.socScore, fg: '#1d4ed8', bg: '#eff6ff', bar: '#3b82f6' },
              { lbl: '治理维度 (G · 权重 25%)', val: snap.govScore, fg: '#6d28d9', bg: '#f5f3ff', bar: '#8b5cf6' },
            ].map(item => (
              <div key={item.lbl} style={{ padding: 12, borderRadius: 8, background: item.bg, border: '1px solid #e2e8f0' }}>
                <div style={{ fontSize: 12, color: '#475569' }}>{item.lbl}</div>
                <div style={{ fontSize: 22, fontWeight: 700, color: item.fg, margin: '4px 0 6px', ...NUM_STYLE }}>{showNum(item.val, 1)}</div>
                <div style={{ height: 6, background: '#e2e8f0', borderRadius: 99, overflow: 'hidden' }}>
                  <div style={{ height: '100%', width: `${Math.min(100, Math.max(0, Number(item.val)))}%`, background: item.bar }} />
                </div>
              </div>
            ))}
          </div>

          <div style={{ padding: '10px 14px', background: '#f8fafc', borderLeft: '4px solid #0ea5e9', borderRadius: 4, fontSize: 12.5, lineHeight: 1.7, color: '#1e293b', marginBottom: 14 }}>
            <b>管理层披露摘要：</b>{snap.executiveSummary}
          </div>

          {linked && (
            <Card icon="layers" title="跨模块数据溯源核验" sub="自动联动双碳盘查、绿电光伏、水质合格率与双重预防红橙风险台账" style={{ marginBottom: 14 }}>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
                <div style={{ padding: '8px 10px', borderRadius: 6, background: '#f0fdf4', border: '1px solid #bbf7d0' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>双碳盘查净排放</div>
                  <div style={{ fontSize: 16, fontWeight: 700, color: '#047857', marginTop: 2, ...NUM_STYLE }}>
                    {showNum(linked.netEmissionTco2e ?? linked.carbonNetTco2e ?? linked.carbonNetEmissionT, 2)} <small style={{ fontSize: 11 }}>tCO2e</small>
                  </div>
                </div>
                <div style={{ padding: '8px 10px', borderRadius: 6, background: '#eff6ff', border: '1px solid #bfdbfe' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>绿电发电 / 抵扣量</div>
                  <div style={{ fontSize: 16, fontWeight: 700, color: '#1d4ed8', marginTop: 2, ...NUM_STYLE }}>
                    {showNum(linked.greenPowerMwh ?? linked.greenOffsetTco2e ?? linked.pvGenMwh, 2)} <small style={{ fontSize: 11 }}>{linked.greenPowerMwh != null || linked.pvGenMwh != null ? 'MWh' : 'tCO2e'}</small>
                  </div>
                </div>
                <div style={{ padding: '8px 10px', borderRadius: 6, background: '#ecfeff', border: '1px solid #a5f3fc' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>水质综合合格率</div>
                  <div style={{ fontSize: 16, fontWeight: 700, color: '#0891b2', marginTop: 2, ...NUM_STYLE }}>
                    {showPct(linked.waterPassRatePct ?? linked.labPassRatePct ?? linked.qualityPassRatePct, 2)}
                  </div>
                </div>
                <div style={{ padding: '8px 10px', borderRadius: 6, background: '#fef2f2', border: '1px solid #fecaca' }}>
                  <div className="biz-muted" style={{ fontSize: 11 }}>红橙风险点数量</div>
                  <div style={{ fontSize: 16, fontWeight: 700, color: '#dc2626', marginTop: 2, ...NUM_STYLE }}>
                    {linked.redOrangeRiskCount ?? linked.highRiskCount ?? '--'} <small style={{ fontSize: 11 }}>处</small>
                  </div>
                </div>
              </div>
            </Card>
          )}

          <div className="t50-no-print" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
            <b style={{ fontSize: 13 }}>18 项核心量化披露指标明细</b>
            <div style={{ display: 'flex', gap: 6 }}>
              {[['ALL', '全部 (18)'], ['E', '环境 E'], ['S', '社会 S'], ['G', '治理 G']].map(([k, n]) => (
                <Btn sm key={k} kind={dimFilter === k ? 'pri' : undefined} onClick={() => setDimFilter(k)}>{n}</Btn>
              ))}
            </div>
          </div>

          <table className="biz-table" style={{ fontSize: 12 }}>
            <thead>
              <tr>
                <th style={{ width: 64 }}>编号</th>
                <th style={{ width: 58 }}>维度</th>
                <th style={{ width: 175 }}>核心披露指标</th>
                <th style={{ width: 92 }}>实测值</th>
                <th style={{ width: 88 }}>目标值</th>
                <th style={{ width: 72 }}>评价</th>
                <th>口径说明</th>
              </tr>
            </thead>
            <tbody>
              {filteredMetrics.map(m => (
                <tr key={m.code}>
                  <td style={{ fontWeight: 600, ...NUM_STYLE }}>{m.code}</td>
                  <td><Tag c={m.dim === 'E' ? 'green' : m.dim === 'S' ? 'blue' : 'purple'}>{m.dim}</Tag></td>
                  <td style={{ fontWeight: 600 }}>{m.name}</td>
                  <td style={{ fontWeight: 700, ...NUM_STYLE }}>{m.value} {m.unit}</td>
                  <td className="biz-muted" style={NUM_STYLE}>{m.target}</td>
                  <td>
                    <Tag c={m.status === 'good' ? 'green' : m.status === 'warn' ? 'orange' : 'red'}>
                      {m.status === 'good' ? '达标' : m.status === 'warn' ? '关注' : '预警'}
                    </Tag>
                  </td>
                  <td className="biz-muted">{m.desc}</td>
                </tr>
              ))}
            </tbody>
          </table>

          <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 16, paddingTop: 10, borderTop: '1px dashed #cbd5e1', fontSize: 12 }}>
            <span>评级结论：{rs.label}</span>
            <span>签发人：{snap.publisherName || '--'}</span>
            <span>状态：{snap.snapStatusName || snap.snapStatus}</span>
            <span>打印人：{actorName} · {fmtT(new Date()).slice(0, 10)}</span>
          </div>
          <div className="t50-no-print" style={{ marginTop: 14 }}>
            <AttachPanel bizType="esg_snapshot" bizId={snap.id} plantId={snap.plantId} canEdit={canEsgPublish} title="佐证附件与影像留档" />
          </div>
        </div>
      )}
    </Drawer>
  )
}
