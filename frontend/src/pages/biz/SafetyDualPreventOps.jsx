// T50-06：安全生产 LEC（D=L×E×C）四色风险分级管控双重预防机制与安全生产标准化一级自评打分系统
import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs,
  Loading, Table, Pager, Drawer, Modal, Field, Input, Area, Select, Check,
  PlantSelect, Search, FilterBar, BizChart, BizIcon, AttachPanel, toast, askText, fmtN, fmtT,
  today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const LEC_L_OPTS = [
  { v: 10, n: '10 · 完全可以预料' },
  { v: 6, n: '6 · 相当可能' },
  { v: 3, n: '3 · 可能，但不经常' },
  { v: 1, n: '1 · 可能性小，完全意外' },
  { v: 0.5, n: '0.5 · 很不可能，可以设想' },
  { v: 0.2, n: '0.2 · 极不可能' },
  { v: 0.1, n: '0.1 · 实际不可能' },
]
const LEC_E_OPTS = [
  { v: 10, n: '10 · 连续暴露' },
  { v: 6, n: '6 · 每天工作时间暴露' },
  { v: 3, n: '3 · 每周一次或偶然暴露' },
  { v: 2, n: '2 · 每月一次暴露' },
  { v: 1, n: '1 · 每年几次暴露' },
  { v: 0.5, n: '0.5 · 非常罕见地暴露' },
]
const LEC_C_OPTS = [
  { v: 100, n: '100 · 大灾难（许多人死亡）' },
  { v: 40, n: '40 · 灾难（数人死亡）' },
  { v: 15, n: '15 · 非常严重（一人死亡）' },
  { v: 7, n: '7 · 严重（致残/重伤）' },
  { v: 3, n: '3 · 重大（较重伤害）' },
  { v: 1, n: '1 · 引人注目（轻伤）' },
]

const COLOR_OPTS = [
  { v: 'red', n: '重大风险 (红)' },
  { v: 'orange', n: '较大风险 (橙)' },
  { v: 'yellow', n: '一般风险 (黄)' },
  { v: 'blue', n: '低风险 (蓝)' },
]
const COLOR_META = {
  red: { tag: 'red', bg: '#fef2f2', fg: '#b91c1c', bd: '#ef4444', headerBg: '#dc2626', label: '重大风险 (红)', level: '集团公司级管控', short: '红' },
  orange: { tag: 'orange', bg: '#fff7ed', fg: '#c2410c', bd: '#f97316', headerBg: '#ea580c', label: '较大风险 (橙)', level: '厂级管控', short: '橙' },
  yellow: { tag: 'orange', bg: '#fefce8', fg: '#a16207', bd: '#eab308', headerBg: '#ca8a04', label: '一般风险 (黄)', level: '车间级管控', short: '黄' },
  blue: { tag: 'blue', bg: '#eff6ff', fg: '#1d4ed8', bd: '#3b82f6', headerBg: '#2563eb', label: '低风险 (蓝)', level: '班组级管控', short: '蓝' },
}

const GRADE_OPTS = [
  { v: 'level1', n: '一级达标 (≥90)' },
  { v: 'level2', n: '二级达标 (≥80)' },
  { v: 'level3', n: '三级达标 (≥70)' },
  { v: 'unqualified', n: '不达标 (<70/否决)' },
]
const GRADE_COLOR = { level1: 'green', level2: 'blue', level3: 'orange', unqualified: 'red' }

const EVAL_STATUS_OPTS = [
  { v: 'draft', n: '自评编制中' },
  { v: 'submitted', n: '已提交复核' },
  { v: 'certified', n: '已认证签发' },
]
const EVAL_STATUS_COLOR = { draft: 'gray', submitted: 'orange', certified: 'green' }

const BASE_ELEMENTS = [
  { code: 'goal_duty', name: '目标职责', maxScore: 10 },
  { code: 'policy_mgmt', name: '制度化管理', maxScore: 12 },
  { code: 'edu_train', name: '教育培训', maxScore: 12 },
  { code: 'site_mgmt', name: '现场管理', maxScore: 20 },
  { code: 'risk_ctrl', name: '安全风险管控及隐患排查治理', maxScore: 20 },
  { code: 'emergency', name: '应急管理', maxScore: 10 },
  { code: 'accident', name: '事故管理', maxScore: 8 },
  { code: 'improve', name: '持续改进', maxScore: 8 },
]

const PRINT_CSS = `
@media print {
  body * { visibility: hidden !important; }
  .t50s-print-sheet, .t50s-print-sheet * { visibility: visible !important; }
  .t50s-print-sheet {
    position: fixed !important; left: 0 !important; top: 0 !important;
    width: 100% !important; max-width: none !important;
    padding: 20px 26px !important; background: #fff !important;
    border: none !important; box-shadow: none !important; z-index: 99999 !important;
  }
  .t50s-no-print { display: none !important; }
}
`

function calcLec(l, e, c) {
  const d = Math.round(Number(l) * Number(e) * Number(c) * 100) / 100
  if (d > 320) return { d, color: 'red', meta: COLOR_META.red }
  if (d > 160) return { d, color: 'orange', meta: COLOR_META.orange }
  if (d > 70) return { d, color: 'yellow', meta: COLOR_META.yellow }
  return { d, color: 'blue', meta: COLOR_META.blue }
}

function showNum(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

export default function SafetyDualPreventOps() {
  const [qs, setQs] = useQS()
  const tab = ['risks', 'std'].includes(qs('tab')) ? qs('tab') : 'risks'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const topPlantId = qs('plantId')
  const plants = usePlants()
  const { me, can } = useBiz() || { can: () => false }
  const actorName = me?.user?.name || me?.user?.username || '--'
  const canEditRisk = can('safety.hazard.handle') || can('safety.hazard.accept') || can('safety.permit.approve')
  const canCertify = can('safety.permit.approve') || can('safety.hazard.accept')

  const [prefillLec, setPrefillLec] = useState(null)
  const ov = useLoad(() => biz.get('/t50-gov-hse-esg/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data
  const rc = d?.riskCounts

  const riskChartOption = useMemo(() => {
    const list = d?.riskColorSeries || []
    if (!list.length) return null
    const barColors = { red: '#ef4444', orange: '#f97316', yellow: '#eab308', blue: '#3b82f6' }
    return {
      legend: { data: ['风险点数量'], top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 48, right: 20, top: 44, bottom: 34 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '个', minInterval: 1 },
      series: [
        {
          name: '风险点数量',
          type: 'bar',
          barMaxWidth: 44,
          data: list.map(x => ({
            value: Number(x.count),
            itemStyle: { color: barColors[x.color] || '#64748b', borderRadius: [5, 5, 0, 0] },
          })),
          label: { show: true, position: 'top', fontWeight: 700 },
        },
      ],
    }
  }, [d])

  const stdRadarOption = useMemo(() => {
    const list = d?.stdElementSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['要素平均得分率(%)'], top: 0, left: 'center', textStyle: { fontSize: 11 } },
      tooltip: { trigger: 'item' },
      radar: {
        radius: '60%',
        center: ['50%', '58%'],
        indicator: list.map(x => ({
          name: x.name.length > 6 ? `${x.name.slice(0, 6)}…` : x.name,
          max: 100,
        })),
        splitArea: { areaStyle: { color: ['#f8fafc', '#f1f5f9'] } },
      },
      series: [
        {
          name: '8大核心要素得分率',
          type: 'radar',
          data: [
            {
              value: list.map(x => Number(x.pct)),
              name: '要素平均得分率(%)',
              areaStyle: { color: 'rgba(22, 119, 255, 0.20)' },
              lineStyle: { color: '#1677ff', width: 2 },
              itemStyle: { color: '#1677ff' },
            },
          ],
        },
      ],
    }
  }, [d])

  return (
    <div className="biz-page">
      <style>{PRINT_CSS}</style>

      <div className="t50s-no-print" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, marginBottom: 14, flexWrap: 'wrap' }}>
        <div>
          <h2 style={{ margin: 0, fontSize: 18, color: '#0f172a', display: 'flex', alignItems: 'center', gap: 8 }}>
            <BizIcon n="shield" s={19} c="#dc2626" />
            安全生产双重预防 (LEC 四色风险) 与一级标准化自评中心
          </h2>
          <div className="biz-muted" style={{ fontSize: 12, marginTop: 3 }}>
            作业条件危险性评价法 (D = L × E × C) 四色分级管控 · 红/橙风险四维措施硬门禁 · GB/T 33000 八要素与一票否决核验
          </div>
        </div>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          <PlantSelect plants={plants} value={topPlantId} onChange={v => setQs({ plantId: v })} />
          <Btn sm icon="refresh" onClick={ov.reload}>刷新统计</Btn>
        </div>
      </div>

      {/* 顶部 6 项核心 KPI（含红/橙/黄/蓝四色风险实数卡） */}
      <div className="t50s-no-print" style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(168px, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="重大风险 (红)"
          v={rc?.red ?? '--'}
          unit="处"
          icon="alert"
          tone="red"
          color="#dc2626"
          sub="D > 320 · 集团公司级"
          onClick={() => setQs({ tab: 'risks' })}
        />
        <Stat
          k="较大风险 (橙)"
          v={rc?.orange ?? '--'}
          unit="处"
          icon="flag"
          tone="orange"
          color="#ea580c"
          sub="160 < D ≤ 320 · 厂级"
          onClick={() => setQs({ tab: 'risks' })}
        />
        <Stat
          k="一般风险 (黄)"
          v={rc?.yellow ?? '--'}
          unit="处"
          icon="info"
          tone="orange"
          color="#ca8a04"
          sub="70 < D ≤ 160 · 车间级"
          onClick={() => setQs({ tab: 'risks' })}
        />
        <Stat
          k="低风险 (蓝)"
          v={rc?.blue ?? '--'}
          unit="处"
          icon="checkCircle"
          tone="blue"
          color="#2563eb"
          sub="D ≤ 70 · 班组级"
          onClick={() => setQs({ tab: 'risks' })}
        />
        <Stat
          k="标准化自评平均分"
          v={d ? showNum(d.stdAvgScore, 1) : '--'}
          unit="分"
          icon="target"
          tone="green"
          sub={`共 ${d?.stdEvalCount ?? '--'} 份评审打分卡`}
          onClick={() => setQs({ tab: 'std' })}
        />
        <Stat
          k="一级达标 / 否决警示"
          v={d ? `${d.stdLevel1Count} / ${d.stdVetoCount}` : '--'}
          icon="shield"
          tone={d?.stdVetoCount > 0 ? 'red' : 'green'}
          sub="≥90分无否决方可评一级"
          onClick={() => setQs({ tab: 'std' })}
        />
      </div>

      {/* 双 ECharts 图表 */}
      <div className="biz-grid2 t50s-no-print" style={{ marginBottom: 14 }}>
        <Card title="双重预防红 / 橙 / 黄 / 蓝四色风险分布" icon="chart" sub={`受控在册风险点合计 ${rc?.total ?? '--'} 处`}>
          <BizChart option={riskChartOption} height={240} />
        </Card>
        <Card title="安全生产标准化 8 大核心要素得分率雷达" icon="compass" sub="依据 GB/T 33000 与水利标准化评审准则">
          <BizChart option={stdRadarOption} height={240} />
        </Card>
      </div>

      {/* 内嵌交互式 LEC (D = L × E × C) 风险值实时试算器 */}
      <div className="t50s-no-print" style={{ marginBottom: 14 }}>
        <LecCalculatorCard
          onApply={lec => {
            setPrefillLec(lec)
            setQs({ tab: 'risks' })
          }}
        />
      </div>

      <div className="t50s-no-print" style={{ marginBottom: 12 }}>
        <Tabs
          value={tab}
          onChange={v => setQs({ tab: v })}
          items={[
            { k: 'risks', n: 'LEC 四色风险分级管控台账', icon: 'alert', c: rc?.total },
            { k: 'std', n: '安全生产标准化一级自评打分卡', icon: 'clipboard', c: d?.stdEvalCount },
          ]}
        />
      </div>

      {focusId > 0 && (
        <div className="biz-alert t50s-no-print" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12, padding: '8px 14px' }}>
          <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
          <Btn sm kind="soft" icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {tab === 'risks' && (
        <RiskPointsPane
          plants={plants}
          plantId={topPlantId}
          actorName={actorName}
          canEditRisk={canEditRisk}
          focusId={focusId}
          prefillLec={prefillLec}
          onConsumedPrefill={() => setPrefillLec(null)}
          onChanged={ov.reload}
        />
      )}
      {tab === 'std' && (
        <StdEvalsPane
          plants={plants}
          plantId={topPlantId}
          actorName={actorName}
          canCertify={canCertify}
          focusId={focusId}
          onChanged={ov.reload}
        />
      )}
    </div>
  )
}

// ============================================================================
// 交互式 LEC (D = L × E × C) 风险值实时试算器
// ============================================================================

function LecCalculatorCard({ onApply }) {
  const [l, setL] = useState(3)
  const [e, setE] = useState(6)
  const [c, setC] = useState(40)
  const res = useMemo(() => calcLec(l, e, c), [l, e, c])

  return (
    <Card
      title="交互式 LEC 作业条件危险性实时试算器"
      icon="sliders"
      sub="D = L（事故可能性）× E（人员暴露频次）× C（后果严重度）"
      ext={
        <Btn sm kind="pri" icon="plus" onClick={() => onApply?.({ l, e, c })}>
          带入参数新建风险点
        </Btn>
      }
    >
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(210px, 1fr))', gap: 12, alignItems: 'center' }}>
        <Field label="L · 事故发生可能性">
          <Select value={String(l)} onChange={v => setL(Number(v))} options={LEC_L_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <Field label="E · 人员暴露频繁程度">
          <Select value={String(e)} onChange={v => setE(Number(v))} options={LEC_E_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <Field label="C · 事故后果严重程度">
          <Select value={String(c)} onChange={v => setC(Number(v))} options={LEC_C_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <div
          style={{
            padding: '10px 14px',
            borderRadius: 8,
            background: res.meta.bg,
            border: `1.5px solid ${res.meta.bd}`,
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            gap: 10,
          }}
        >
          <div>
            <div style={{ fontSize: 11, color: '#475569' }}>算式：{l} × {e} × {c}</div>
            <div style={{ fontSize: 22, fontWeight: 800, color: res.meta.fg, ...NUM_STYLE }}>D = {res.d}</div>
          </div>
          <div style={{ textAlign: 'right' }}>
            <div style={{ display: 'inline-block', padding: '2px 10px', borderRadius: 99, background: res.meta.headerBg, color: '#fff', fontSize: 12, fontWeight: 700 }}>
              {res.meta.label}
            </div>
            <div style={{ fontSize: 11, color: res.meta.fg, marginTop: 4, fontWeight: 600 }}>{res.meta.level}</div>
          </div>
        </div>
      </div>
      <div style={{ marginTop: 8, fontSize: 11.5, color: '#64748b' }}>
        国家双重预防分级标准：<b style={{ color: '#dc2626' }}>红(D&gt;320) 重大</b>　|　
        <b style={{ color: '#ea580c' }}>橙(160&lt;D≤320) 较大</b>　|　
        <b style={{ color: '#ca8a04' }}>黄(70&lt;D≤160) 一般</b>　|　
        <b style={{ color: '#2563eb' }}>蓝(D≤70) 低风险</b>
        　（注：红/橙风险入库必须同时填全工程、管理、个体防护与应急处置四维管控措施）
      </div>
    </Card>
  )
}

// ============================================================================
// Tab 1：LEC 四色风险分级管控台账
// ============================================================================

function RiskPointsPane({ plants, plantId, actorName, canEditRisk, focusId, prefillLec, onConsumedPrefill, onChanged }) {
  const [page, setPage] = useState(1)
  const [riskColor, setRiskColor] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const focusedRef = useRef('')

  useEffect(() => {
    if (prefillLec) setCreateOpen(true)
  }, [prefillLec])

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `risks:${focusId}`) {
      focusedRef.current = `risks:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(
    () => biz.get('/t50-gov-hse-esg/risk-points', { plantId, riskColor, kw, page, size: 12 }),
    [plantId, riskColor, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const handleExport = () => {
    if (!rows.length) return toast.err('暂无可导出的风险点台账')
    exportCsv(
      'LEC四色风险分级管控清单.csv',
      ['风险编码', '厂站', '风险单元/区域', '危险源', 'L', 'E', 'C', 'D值', '风险等级', '管控层级', '责任人', '巡检频次(天)'],
      rows.map(r => [
        r.riskCode, r.plantName, r.areaOrUnit, r.hazardSource,
        r.scoreL, r.scoreE, r.scoreC, r.scoreD,
        r.riskColorName || r.riskColor, r.controlLevel, r.ownerName, r.inspectFreqDays,
      ]),
    )
  }

  const reloadAll = () => {
    st.reload()
    onChanged?.()
  }

  return (
    <Card
      title="四色安全风险分级管控清单"
      icon="alert"
      sub="点击任意行查看 LEC 算式拆解、四维管控清单、派生专项治理工单与打印《岗位重大安全风险告知牌》"
      ext={
        <div className="t50s-no-print" style={{ display: 'flex', gap: 8 }}>
          <Btn sm icon="file" onClick={handleExport}>导出清单</Btn>
          <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新增风险点评估</Btn>
        </div>
      }
    >
      <FilterBar className="t50s-no-print" style={{ marginBottom: 10 }}>
        <Select value={riskColor} onChange={v => { setRiskColor(v); setPage(1) }} all="全部四色等级" options={COLOR_OPTS} style={{ minWidth: 145 }} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码 / 区域 / 危险源 / 责任人" />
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
            empty="暂无风险点记录"
            columns={[
              {
                k: 'riskCode',
                t: '风险编码 / 单元区域',
                w: 200,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600, color: '#0f172a', ...NUM_STYLE }}>{r.riskCode}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · {r.areaOrUnit}</div>
                  </div>
                ),
              },
              {
                k: 'hazardSource',
                t: '主要危险源及事故类型',
                r: r => <div style={{ fontSize: 12.5, lineHeight: 1.5 }}>{r.hazardSource}</div>,
              },
              {
                k: 'lec',
                t: 'L × E × C',
                w: 112,
                align: 'center',
                r: r => <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.scoreL}×{r.scoreE}×{r.scoreC}</span>,
              },
              {
                k: 'scoreD',
                t: '风险值 D',
                num: true,
                w: 88,
                r: r => {
                  const m = COLOR_META[r.riskColor] || COLOR_META.blue
                  return <b style={{ color: m.fg, fontSize: 14, ...NUM_STYLE }}>{showNum(r.scoreD, 1)}</b>
                },
              },
              {
                k: 'riskColor',
                t: '四色等级 / 层级',
                w: 145,
                r: r => {
                  const m = COLOR_META[r.riskColor] || COLOR_META.blue
                  return (
                    <div>
                      <span style={{ display: 'inline-block', padding: '1px 8px', borderRadius: 99, fontSize: 11.5, fontWeight: 700, background: m.bg, color: m.fg, border: `1px solid ${m.bd}` }}>
                        {m.label}
                      </span>
                      <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{r.controlLevel}</div>
                    </div>
                  )
                },
              },
              {
                k: 'ownerName',
                t: '责任人 / 频次',
                w: 110,
                r: r => (
                  <div style={{ fontSize: 12 }}>
                    <div>{r.ownerName || '--'}</div>
                    <div className="biz-muted">每 {r.inspectFreqDays} 天巡检</div>
                  </div>
                ),
              },
              {
                k: 'op',
                t: '操作',
                w: 96,
                r: r => <Btn sm icon="eye" onClick={e => { e.stopPropagation(); setDetailId(r.id) }}>告知牌</Btn>,
              },
            ]}
          />
          <Pager page={page} size={12} total={total} onChange={setPage} />
        </>
      )}

      {createOpen && (
        <RiskCreateModal
          plants={plants}
          prefill={prefillLec}
          onClose={() => { setCreateOpen(false); onConsumedPrefill?.() }}
          onSaved={id => { setCreateOpen(false); onConsumedPrefill?.(); reloadAll(); if (id) setDetailId(id) }}
        />
      )}
      {detailId && (
        <RiskDetailDrawer
          id={detailId}
          actorName={actorName}
          canEditRisk={canEditRisk}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
        />
      )}
    </Card>
  )
}

function RiskCreateModal({ plants, prefill, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [f, setF] = useState({
    plantId: plants[0]?.id ? String(plants[0].id) : '',
    areaOrUnit: '',
    hazardSource: '',
    scoreL: String(prefill?.l ?? 3),
    scoreE: String(prefill?.e ?? 6),
    scoreC: String(prefill?.c ?? 40),
    measureEng: '',
    measureMgmt: '',
    measurePpe: '',
    measureEmerg: '',
    ownerName: '',
    inspectFreqDays: '1',
  })
  const set = (k, v) => setF(s => ({ ...s, [k]: v }))
  const lec = useMemo(() => calcLec(f.scoreL, f.scoreE, f.scoreC), [f.scoreL, f.scoreE, f.scoreC])
  const needAll4 = lec.color === 'red' || lec.color === 'orange'

  const submit = async () => {
    const r = await act(() => biz.post('/t50-gov-hse-esg/risk-points', {
      plantId: Number(f.plantId),
      areaOrUnit: f.areaOrUnit.trim(),
      hazardSource: f.hazardSource.trim(),
      scoreL: Number(f.scoreL),
      scoreE: Number(f.scoreE),
      scoreC: Number(f.scoreC),
      measureEng: f.measureEng.trim(),
      measureMgmt: f.measureMgmt.trim(),
      measurePpe: f.measurePpe.trim(),
      measureEmerg: f.measureEmerg.trim(),
      ownerName: f.ownerName.trim(),
      inspectFreqDays: Number(f.inspectFreqDays),
    }), '已完成 LEC 风险点评级并入库')
    if (r) onSaved(r.id)
  }

  return (
    <Modal
      title="新增安全生产 LEC 四色风险点评估"
      width={720}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>评估并保存入库</Btn>
        </>
      }
    >
      <div className="biz-grid2" style={{ gap: 12 }}>
        <Field label="归属厂站" req>
          <PlantSelect all={false} plants={plants} value={f.plantId} onChange={v => set('plantId', v)} />
        </Field>
        <Field label="风险单元 / 作业区域" req>
          <Input value={f.areaOrUnit} onChange={v => set('areaOrUnit', v)} placeholder="如：粗格栅有限空间提升井" />
        </Field>
        <Field label="危险源及可能导致的事故类型" req full>
          <Input value={f.hazardSource} onChange={v => set('hazardSource', v)} placeholder="如：硫化氢积聚中毒窒息、火灾爆炸、触电、淹溺" />
        </Field>
        <Field label="L 可能性" req>
          <Select value={f.scoreL} onChange={v => set('scoreL', v)} options={LEC_L_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <Field label="E 暴露频次" req>
          <Select value={f.scoreE} onChange={v => set('scoreE', v)} options={LEC_E_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <Field label="C 后果严重度" req>
          <Select value={f.scoreC} onChange={v => set('scoreC', v)} options={LEC_C_OPTS.map(o => ({ v: String(o.v), n: o.n }))} />
        </Field>
        <Field label="服务端四色分级预览">
          <div style={{ padding: '6px 10px', borderRadius: 6, background: lec.meta.bg, color: lec.meta.fg, border: `1px solid ${lec.meta.bd}`, fontWeight: 700, fontSize: 13, ...NUM_STYLE }}>
            D = {lec.d} · {lec.meta.label}（{lec.meta.level}）
          </div>
        </Field>
        {needAll4 && (
          <div style={{ gridColumn: '1 / -1', padding: '8px 12px', borderRadius: 6, background: '#fef2f2', border: '1px solid #fecaca', color: '#991b1b', fontSize: 12 }}>
            <b>硬门禁提示：</b>重大(红)/较大(橙)风险必须同时填全以下 <b>四维管控措施</b>，缺任一维度将被服务端拦截 400。
          </div>
        )}
        <Field label="工程技术措施" req={needAll4}>
          <Area rows={2} value={f.measureEng} onChange={v => set('measureEng', v)} placeholder="报警联锁、防爆隔离、护栏围堰等" />
        </Field>
        <Field label="安全管理措施" req={needAll4}>
          <Area rows={2} value={f.measureMgmt} onChange={v => set('measureMgmt', v)} placeholder="作业票审批、双人监护、定期检测等" />
        </Field>
        <Field label="个体防护措施" req={needAll4}>
          <Area rows={2} value={f.measurePpe} onChange={v => set('measurePpe', v)} placeholder="正压空气呼吸器、防化服、绝缘靴等" />
        </Field>
        <Field label="应急处置措施" req={needAll4}>
          <Area rows={2} value={f.measureEmerg} onChange={v => set('measureEmerg', v)} placeholder="三脚架绞盘、洗眼冲淋、疏散吹扫预案" />
        </Field>
        <Field label="管控责任人">
          <Input value={f.ownerName} onChange={v => set('ownerName', v)} placeholder="留空取当前经办人" />
        </Field>
        <Field label="巡检频次 (天/次)">
          <Input type="number" value={f.inspectFreqDays} onChange={v => set('inspectFreqDays', v)} />
        </Field>
      </div>
    </Modal>
  )
}

function RiskDetailDrawer({ id, actorName, canEditRisk, onClose, onChanged }) {
  const [act, busy] = useAct()
  const st = useLoad(() => biz.get(`/t50-gov-hse-esg/risk-points/${id}/detail`), [id])
  const r = st.data?.risk
  const meta = COLOR_META[r?.riskColor] || COLOR_META.blue

  const createWo = async () => {
    const title = await askText('请输入派生安全隐患治理工单标题（可选修改）', {
      required: false,
      placeholder: `[${meta.label}]${r.areaOrUnit} 专项隐患治理单`,
      okText: '一键派发治理工单',
    })
    if (title === null) return
    const res = await act(() => biz.post(`/t50-gov-hse-esg/risk-points/${id}/create-wo`, {
      title: title || '',
      dueDays: r.riskColor === 'red' ? 1 : 3,
    }), '已一键派生专项安全隐患治理工单')
    if (res?.woCode) {
      toast.ok(`工单编号：${res.woCode}`)
      onChanged?.()
    }
  }

  return (
    <Drawer
      width={800}
      title={r ? `安全风险管控详情 · ${r.riskCode}` : '风险点详情'}
      sub={r ? `${r.plantName || '--'} · ${r.areaOrUnit}` : ''}
      onClose={onClose}
      ext={
        r && (
          <div className="t50s-no-print" style={{ display: 'flex', gap: 6 }}>
            <Btn sm kind="pri" icon="wrench" loading={busy} onClick={createWo}>一键派生治理工单</Btn>
            <Btn sm icon="file" onClick={() => window.print()}>打印风险告知牌</Btn>
          </div>
        )
      }
    >
      {st.loading && !r ? (
        <Loading st={st} />
      ) : !r ? null : (
        <div className="t50s-print-sheet" style={{ background: '#fff', border: `2.5px solid ${meta.bd}`, borderRadius: 8, overflow: 'hidden' }}>
          {/* 告知牌色带抬头 */}
          <div style={{ background: meta.headerBg, color: '#fff', padding: '14px 20px', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <div style={{ fontSize: 19, fontWeight: 800, letterSpacing: 1.5 }}>岗位重大安全风险告知牌</div>
              <div style={{ fontSize: 12, opacity: 0.92, marginTop: 3 }}>
                {r.plantName || '--'} · {r.areaOrUnit} · 编码：{r.riskCode}
              </div>
            </div>
            <div style={{ background: '#fff', color: meta.fg, padding: '6px 14px', borderRadius: 6, textAlign: 'center', fontWeight: 800 }}>
              <div style={{ fontSize: 15 }}>{meta.label}</div>
              <div style={{ fontSize: 11 }}>{r.controlLevel}</div>
            </div>
          </div>

          <div style={{ padding: 18 }}>
            {/* LEC 算式拆解卡 */}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 10, marginBottom: 14, textAlign: 'center' }}>
              <div style={{ padding: 10, borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1' }}>
                <div className="biz-muted" style={{ fontSize: 11 }}>可能性 (L)</div>
                <div style={{ fontSize: 20, fontWeight: 700, ...NUM_STYLE }}>{r.scoreL}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1' }}>
                <div className="biz-muted" style={{ fontSize: 11 }}>暴露频次 (E)</div>
                <div style={{ fontSize: 20, fontWeight: 700, ...NUM_STYLE }}>{r.scoreE}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1' }}>
                <div className="biz-muted" style={{ fontSize: 11 }}>后果严重度 (C)</div>
                <div style={{ fontSize: 20, fontWeight: 700, ...NUM_STYLE }}>{r.scoreC}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 6, background: meta.bg, border: `1.5px solid ${meta.bd}` }}>
                <div style={{ fontSize: 11, color: meta.fg }}>危险性 D = L×E×C</div>
                <div style={{ fontSize: 22, fontWeight: 800, color: meta.fg, ...NUM_STYLE }}>{showNum(r.scoreD, 1)}</div>
              </div>
            </div>

            <div style={{ padding: '10px 14px', borderRadius: 6, background: '#f8fafc', border: '1px solid #e2e8f0', marginBottom: 14, fontSize: 13 }}>
              <b style={{ color: '#0f172a' }}>主要危险源及可能导致事故类型：</b>
              <span>{r.hazardSource}</span>
            </div>

            <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 8, color: '#0f172a' }}>四维本质安全管控措施清单</div>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginBottom: 14 }}>
              {[
                { t: '一、工程技术措施', v: r.measureEng, bg: '#eff6ff', bd: '#bfdbfe', fg: '#1e40af' },
                { t: '二、安全管理措施', v: r.measureMgmt, bg: '#f0fdf4', bd: '#bbf7d0', fg: '#166534' },
                { t: '三、个体防护措施 (PPE)', v: r.measurePpe, bg: '#fff7ed', bd: '#fed7aa', fg: '#9a3412' },
                { t: '四、应急处置措施', v: r.measureEmerg, bg: '#fef2f2', bd: '#fecaca', fg: '#991b1b' },
              ].map(m => (
                <div key={m.t} style={{ padding: 12, borderRadius: 6, background: m.bg, border: `1px solid ${m.bd}`, fontSize: 12.5, lineHeight: 1.65 }}>
                  <div style={{ fontWeight: 700, color: m.fg, marginBottom: 4 }}>{m.t}</div>
                  <div style={{ color: '#1e293b' }}>{m.v || '（未填报）'}</div>
                </div>
              ))}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', paddingTop: 10, borderTop: '1px dashed #cbd5e1', fontSize: 12 }}>
              <span>管控责任人：<b>{r.ownerName || '--'}</b></span>
              <span>巡检周期：每 <b>{r.inspectFreqDays}</b> 天一次</span>
              <span>最近检查：{r.lastInspectDate || '--'}</span>
              <span>急救电话：120 / 厂调度 8000 · 打印：{actorName}</span>
            </div>
            <div className="t50s-no-print" style={{ marginTop: 14 }}>
              <AttachPanel bizType="hse_risk" bizId={r.id} plantId={r.plantId} canEdit={canEditRisk} title="佐证附件与影像留档" />
            </div>
          </div>
        </div>
      )}
    </Drawer>
  )
}

// ============================================================================
// Tab 2：安全生产标准化一级达标自评打分卡
// ============================================================================

function StdEvalsPane({ plants, plantId, actorName, canCertify, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [targetGrade, setTargetGrade] = useState('')
  const [evalStatus, setEvalStatus] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const focusedRef = useRef('')

  useEffect(() => {
    if (focusId > 0 && focusedRef.current !== `std:${focusId}`) {
      focusedRef.current = `std:${focusId}`
      setDetailId(focusId)
    }
  }, [focusId])

  const st = useLoad(
    () => biz.get('/t50-gov-hse-esg/std-evals', { plantId, targetGrade, evalStatus, page, size: 12 }),
    [plantId, targetGrade, evalStatus, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const reloadAll = () => {
    st.reload()
    onChanged?.()
  }

  return (
    <Card
      title="安全生产标准化一级达标自评打分卡"
      icon="clipboard"
      sub="8 大核心要素百分制折算；触发亡人责任事故一票否决红线强制判不达标；认证须异人审签"
      ext={
        <div className="t50s-no-print">
          <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建标准化自评</Btn>
        </div>
      }
    >
      <FilterBar className="t50s-no-print" style={{ marginBottom: 10 }}>
        <Select value={targetGrade} onChange={v => { setTargetGrade(v); setPage(1) }} all="全部目标等级" options={GRADE_OPTS} style={{ minWidth: 150 }} />
        <Select value={evalStatus} onChange={v => { setEvalStatus(v); setPage(1) }} all="全部状态" options={EVAL_STATUS_OPTS} style={{ minWidth: 130 }} />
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
            empty="暂无安全生产标准化自评记录"
            columns={[
              {
                k: 'evalCode',
                t: '评审编号 / 年度',
                w: 165,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.evalCode}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'} · {r.evalYear}年度</div>
                  </div>
                ),
              },
              { k: 'evalOrg', t: '评审机构', w: 195 },
              { k: 'rawScore', t: '折算得分', num: true, w: 94, r: r => <b style={{ fontSize: 14, ...NUM_STYLE }}>{showNum(r.rawScore, 2)}</b> },
              { k: 'deductCount', t: '扣分项数', num: true, w: 86, r: r => <span style={NUM_STYLE}>{r.deductCount}</span> },
              {
                k: 'vetoTriggered',
                t: '一票否决核验',
                w: 118,
                r: r => r.vetoTriggered ? <Tag c="red">已触发否决</Tag> : <Tag c="green">无否决事项</Tag>,
              },
              {
                k: 'targetGrade',
                t: '评定等级',
                w: 102,
                r: r => <Tag c={GRADE_COLOR[r.targetGrade] || 'gray'}>{r.targetGradeName || r.targetGrade}</Tag>,
              },
              {
                k: 'evalStatus',
                t: '状态',
                w: 108,
                r: r => <Tag dot c={EVAL_STATUS_COLOR[r.evalStatus] || 'gray'}>{r.evalStatusName || r.evalStatus}</Tag>,
              },
              {
                k: 'op',
                t: '操作',
                w: 102,
                r: r => <Btn sm icon="clipboard" onClick={e => { e.stopPropagation(); setDetailId(r.id) }}>评分报告</Btn>,
              },
            ]}
          />
          <Pager page={page} size={12} total={total} onChange={setPage} />
        </>
      )}

      {createOpen && (
        <StdCreateModal
          plants={plants}
          onClose={() => setCreateOpen(false)}
          onSaved={id => { setCreateOpen(false); reloadAll(); if (id) setDetailId(id) }}
        />
      )}
      {detailId && (
        <StdDetailDrawer
          id={detailId}
          actorName={actorName}
          canCertify={canCertify}
          onClose={() => setDetailId(null)}
          onChanged={reloadAll}
        />
      )}
    </Card>
  )
}

function StdCreateModal({ plants, onClose, onSaved }) {
  const [act, busy] = useAct()
  const [plantId, setPlantId] = useState(plants[0]?.id ? String(plants[0].id) : '')
  const [evalYear, setEvalYear] = useState('2026')
  const [evalOrg, setEvalOrg] = useState('水务集团安全生产标准化评审委员会')
  const [veto, setVeto] = useState(false)
  const [summary, setSummary] = useState('')
  const [els, setEls] = useState(() =>
    BASE_ELEMENTS.map(b => ({
      ...b,
      score: Math.round(b.maxScore * 0.93 * 10) / 10,
      deductNote: '',
      ownerName: '',
    })),
  )

  const sumScore = useMemo(() => els.reduce((acc, x) => acc + Number(x.score), 0), [els])
  const grade = veto ? '不达标（一票否决）' : sumScore >= 90 ? '一级达标' : sumScore >= 80 ? '二级达标' : sumScore >= 70 ? '三级达标' : '不达标'

  const updateEl = (idx, field, val) => {
    setEls(prev => prev.map((it, i) => (i === idx ? { ...it, [field]: val } : it)))
  }

  const submit = async () => {
    const payload = els.map(x => ({
      code: x.code,
      name: x.name,
      maxScore: x.maxScore,
      score: Number(x.score),
      deductCount: Number(x.score) < x.maxScore ? 1 : 0,
      deductNote: x.deductNote.trim(),
      ownerName: x.ownerName.trim(),
    }))
    const r = await act(() => biz.post('/t50-gov-hse-esg/std-evals', {
      plantId: Number(plantId),
      evalYear: Number(evalYear),
      evalOrg: evalOrg.trim(),
      elementsJson: JSON.stringify(payload),
      vetoTriggered: veto,
      summaryNote: summary.trim(),
    }), '已创建标准化自评打分卡')
    if (r) onSaved(r.id)
  }

  return (
    <Modal
      title="新建安全生产标准化一级自评打分卡"
      width={760}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>提交自评打分卡</Btn>
        </>
      }
    >
      <div className="biz-grid2" style={{ gap: 12, marginBottom: 12 }}>
        <Field label="受评厂站" req>
          <PlantSelect all={false} plants={plants} value={plantId} onChange={setPlantId} />
        </Field>
        <Field label="评审年度" req>
          <Input type="number" value={evalYear} onChange={setEvalYear} />
        </Field>
        <Field label="评审组织机构" full>
          <Input value={evalOrg} onChange={setEvalOrg} />
        </Field>
      </div>

      <table className="biz-table" style={{ fontSize: 12, marginBottom: 12 }}>
        <thead>
          <tr>
            <th style={{ width: 175 }}>核心要素</th>
            <th style={{ width: 64 }}>满分</th>
            <th style={{ width: 92 }}>自评得分</th>
            <th>扣分项说明</th>
            <th style={{ width: 100 }}>整改责任人</th>
          </tr>
        </thead>
        <tbody>
          {els.map((el, idx) => (
            <tr key={el.code}>
              <td style={{ fontWeight: 600 }}>{el.name}</td>
              <td style={NUM_STYLE}>{el.maxScore}</td>
              <td>
                <Input
                  type="number"
                  step="0.1"
                  value={String(el.score)}
                  onChange={v => updateEl(idx, 'score', v)}
                />
              </td>
              <td>
                <Input
                  value={el.deductNote}
                  onChange={v => updateEl(idx, 'deductNote', v)}
                  placeholder="无扣分可留空"
                />
              </td>
              <td>
                <Input
                  value={el.ownerName}
                  onChange={v => updateEl(idx, 'ownerName', v)}
                  placeholder="责任人"
                />
              </td>
            </tr>
          ))}
        </tbody>
      </table>

      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '10px 12px', borderRadius: 6, background: veto ? '#fef2f2' : '#f8fafc', border: `1px solid ${veto ? '#fecaca' : '#cbd5e1'}`, marginBottom: 10, flexWrap: 'wrap', gap: 10 }}>
        <Check checked={veto} onChange={setVeto}>
          <span style={{ color: veto ? '#dc2626' : '#0f172a', fontWeight: 600 }}>当年发生一般及以上亡人生产安全责任事故（触发一票否决）</span>
        </Check>
        <div style={{ fontSize: 13, fontWeight: 700, color: veto ? '#dc2626' : '#047857', ...NUM_STYLE }}>
          折算总分：{sumScore.toFixed(2)} 分 · 判定：{grade}
        </div>
      </div>

      <Field label="自评结论综述">
        <Area rows={2} value={summary} onChange={setSummary} placeholder="简述年度双重预防落实、演练闭环与持续改进举措" />
      </Field>
    </Modal>
  )
}

function StdDetailDrawer({ id, actorName, canCertify, onClose, onChanged }) {
  const [act, busy] = useAct()
  const st = useLoad(() => biz.get(`/t50-gov-hse-esg/std-evals/${id}/detail`), [id])
  const ev = st.data?.eval
  const els = st.data?.elements || []

  const certify = async () => {
    const note = await askText('请输入认证审签意见（须异人审签）', {
      required: false,
      placeholder: '经复核 8 大核心要素得分属实且无否决事项，准予认证',
      okText: '确认认证签发',
    })
    if (note === null) return
    const r = await act(() => biz.post(`/t50-gov-hse-esg/std-evals/${id}/certify`, {
      summaryNote: note || '',
    }), '已完成安全生产标准化等级认证签发')
    if (r) { st.reload(); onChanged?.() }
  }

  return (
    <Drawer
      width={840}
      title={ev ? `安全生产标准化自评报告 · ${ev.evalCode}` : '标准化自评详情'}
      sub={ev ? `${ev.plantName || '--'} · ${ev.evalYear}年度 · ${ev.evalOrg}` : ''}
      onClose={onClose}
      ext={
        ev && (
          <div className="t50s-no-print" style={{ display: 'flex', gap: 6 }}>
            <Btn sm icon="file" onClick={() => window.print()}>打印一级自评报告</Btn>
            {canCertify && ev.evalStatus !== 'certified' && (
              <Btn sm kind="ok" icon="shield" loading={busy} onClick={certify}>异人审签认证</Btn>
            )}
          </div>
        )
      }
    >
      {st.loading && !ev ? (
        <Loading st={st} />
      ) : !ev ? null : (
        <div className="t50s-print-sheet" style={{ background: '#fff', border: '1.5px solid #0f172a', borderRadius: 6, padding: 20 }}>
          <div style={{ textAlign: 'center', borderBottom: '2px solid #0f172a', paddingBottom: 10, marginBottom: 14 }}>
            <div style={{ fontSize: 19, fontWeight: 700, color: '#0f172a' }}>安全生产标准化一级自评报告</div>
            <div style={{ fontSize: 12, color: '#475569', marginTop: 4 }}>
              依据 GB/T 33000 / 水利安全生产标准化评审标准 · 编号：{ev.evalCode} · 评审年度：{ev.evalYear}
            </div>
          </div>

          {ev.vetoTriggered && (
            <div style={{ marginBottom: 14, padding: '10px 14px', borderRadius: 6, background: '#fef2f2', border: '1.5px solid #ef4444', color: '#991b1b', fontSize: 13 }}>
              <b>一票否决红线触发：</b>该单位本评审年度存在一般及以上亡人生产安全责任事故，无论 8 大要素得分多高（当前 {showNum(ev.rawScore, 2)} 分），系统均强制判为<b>「不达标」</b>并拦截一级认证签发。
            </div>
          )}

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 10, marginBottom: 14, textAlign: 'center' }}>
            <div style={{ padding: 10, borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>折算百分制得分</div>
              <div style={{ fontSize: 22, fontWeight: 800, color: '#0f172a', ...NUM_STYLE }}>{showNum(ev.rawScore, 2)}</div>
            </div>
            <div style={{ padding: 10, borderRadius: 6, background: '#f8fafc', border: '1px solid #cbd5e1' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>扣分项总数</div>
              <div style={{ fontSize: 22, fontWeight: 700, color: '#d97706', ...NUM_STYLE }}>{ev.deductCount}</div>
            </div>
            <div style={{ padding: 10, borderRadius: 6, background: ev.vetoTriggered ? '#fef2f2' : '#ecfdf5', border: `1px solid ${ev.vetoTriggered ? '#fca5a5' : '#6ee7b7'}` }}>
              <div style={{ fontSize: 11, color: '#475569' }}>一票否决核验</div>
              <div style={{ fontSize: 16, fontWeight: 700, marginTop: 4, color: ev.vetoTriggered ? '#dc2626' : '#047857' }}>
                {ev.vetoTriggered ? '已触发红线' : '合规无否决'}
              </div>
            </div>
            <div style={{ padding: 10, borderRadius: 6, background: '#eff6ff', border: '1px solid #93c5fd' }}>
              <div style={{ fontSize: 11, color: '#1e40af' }}>自动评定等级</div>
              <div style={{ fontSize: 18, fontWeight: 800, marginTop: 3, color: ev.targetGrade === 'unqualified' ? '#dc2626' : '#1d4ed8' }}>
                {ev.targetGradeName || ev.targetGrade}
              </div>
            </div>
          </div>

          <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 8, color: '#0f172a' }}>8 大核心要素逐项得分与扣分整改明细</div>
          <table className="biz-table" style={{ fontSize: 12 }}>
            <thead>
              <tr>
                <th style={{ width: 52 }}>序号</th>
                <th style={{ width: 190 }}>核心评审要素</th>
                <th style={{ width: 70 }}>满分</th>
                <th style={{ width: 76 }}>实得</th>
                <th style={{ width: 82 }}>得分率</th>
                <th>扣分项说明</th>
                <th style={{ width: 92 }}>责任人</th>
              </tr>
            </thead>
            <tbody>
              {els.map((el, i) => {
                const pct = el.maxScore > 0 ? (Number(el.score) / Number(el.maxScore)) * 100 : 0
                return (
                  <tr key={el.code} style={{ background: pct < 85 ? '#fffbeb' : undefined }}>
                    <td style={NUM_STYLE}>{i + 1}</td>
                    <td style={{ fontWeight: 600 }}>{el.name}</td>
                    <td style={NUM_STYLE}>{showNum(el.maxScore, 1)}</td>
                    <td style={{ fontWeight: 700, color: pct >= 90 ? '#047857' : pct >= 80 ? '#1d4ed8' : '#d97706', ...NUM_STYLE }}>
                      {showNum(el.score, 1)}
                    </td>
                    <td style={NUM_STYLE}>{pct.toFixed(1)}%</td>
                    <td className="biz-muted">{el.deductNote || '全项符合无扣分'}</td>
                    <td>{el.ownerName || '--'}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>

          <div style={{ marginTop: 14, padding: '10px 14px', background: '#f8fafc', borderLeft: '4px solid #1677ff', borderRadius: 4, fontSize: 12.5, lineHeight: 1.7 }}>
            <b>评审结论意见：</b>{ev.summaryNote || '无'}
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 16, paddingTop: 10, borderTop: '1px dashed #cbd5e1', fontSize: 12 }}>
            <span>自评人：{ev.evaluatorName || '--'}</span>
            <span>审签认证人（异人）：{ev.reviewerName || '--'}</span>
            <span>状态：{ev.evalStatusName || ev.evalStatus}</span>
            <span>打印：{actorName} · {today()}</span>
          </div>
          <div className="t50s-no-print" style={{ marginTop: 14 }}>
            <AttachPanel bizType="safety_std" bizId={ev.id} plantId={ev.plantId} canEdit={canCertify} title="佐证附件与影像留档" />
          </div>
        </div>
      )}
    </Drawer>
  )
}
