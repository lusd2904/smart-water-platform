// T22-4 数据治理（浅色业务端）：数据集成 / 数据资产 / 数据质量（含整改）/ 指标语义 / 数据共享（含审批）/ 数据运维
// 接口 /api/biz/data/*（ext_biz_data.go，复用原数据中台 handler，数据按 PlantIDs 过滤）
// 写操作按钮码：data.quality.fix（问题整改/闭环）、data.share.approve（共享审批，仅区域及以上；厂长只读）
// 详情统一用抽屉；质量问题、共享申请、数据资产、指标支持 ?id= 深链直接打开详情
import React, { useMemo, useState } from 'react'
import { http, api } from '../../api'
import { Chart } from '../../components/ui'
import GovernanceWorkbench from './data/GovernanceWorkbench'
import { exportCsv, NUM_STYLE } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, Card, Tag, Btn, Loading, Empty, Table, Pager, Drawer, Select, Search, askText, fmtN, fmtT, today, toast, light, BizIcon } from './kit'

export default function Data({ sub }) {
  const pages = { asset: Asset, quality: Quality, metric: Metric, share: Share, ops: Ops }
  const Page = pages[sub] || Integration
  return <><GovernanceWorkbench /><Page /></>
}

// ---------------------------------------------------------------- 公共
const get = (p, params) => biz.get('/data' + p, params)
const p5 = (p, params) => http.get('/p5/data' + p, { params })
const patch = (p, body) => http.patch('/biz/data' + p, body)

const GREEN = '#16a34a', RED = '#dc2626', ORANGE = '#d97706', BLUE = '#1677ff'
const ST = {
  src: { online: ['在线', 'green'], delay: ['延迟', 'orange'], offline: ['离线', 'red'] },
  issue: { open: ['待整改', 'red'], fixing: ['整改中', 'orange'], closed: ['已闭环', 'green'] },
  apply: { pending: ['待审批', 'orange'], approved: ['已通过', 'green'], rejected: ['已驳回', 'red'] },
  job: { success: ['成功', 'green'], failed: ['失败', 'red'], running: ['运行中', 'blue'] },
  report: { success: ['已上报', 'green'], failed: ['上报失败', 'red'], pending: ['待上报', 'orange'] },
  level: { 1: ['严重', 'red'], 2: ['一般', 'orange'], 3: ['提示', 'blue'] },
}
const DEV_STATUS = { online: '在线', running: '运行', stopped: '停机', standby: '待机', maintain: '检修', fault: '故障', offline: '离线' }
const DEV_COLOR = { online: '#52c41a', running: '#52c41a', stopped: '#94a3b8', standby: '#1677ff', maintain: '#faad14', fault: '#f5222d', offline: '#64748b' }
const LAYERS = ['ODS', 'DWD', 'DWS', 'ADS']
const LAYER_DESC = { ODS: '贴源层', DWD: '明细层', DWS: '汇总层', ADS: '应用层' }
const LAYER_COLOR = { ODS: '#1677ff', DWD: '#13c2c2', DWS: '#52c41a', ADS: '#fa8c16' }
const SEC_COLOR = { 公开: '#52c41a', 内部: '#1677ff', 敏感: '#fa8c16' }
const SRC_KINDS = ['SCADA', 'IoT', '视频', '化验', '外部']
const TOPICS = ['水质', '设备', '能耗', '安全', '运营', '气象']
const DIMS = ['完整性', '准确性', '及时性', '一致性', '唯一性']
const ANOMALY_RULES = ['缺测', '超量程', '跳变', '死数']
const ANOMALY_RULE_FILTERS = [...ANOMALY_RULES, '其他']
const ANOMALY_TAG_COLOR = { 缺测: 'red', 超量程: 'orange', 跳变: 'purple', 死数: 'blue', 其他: 'gray' }
const JOB_KINDS = ['采集', '清洗', '计算', '同步', '上报', '备份']
const AGG = { sum: '求和', avg: '平均', max: '最大', min: '最小' }
// 物理数仓表清单（9 张数仓物理表 + 1 张 ELT 流水表，与后端 dataplatform.GetTableCounts 一致）
const WH_TABLES = [
  ['DWD', 'dwd_wq_hour', '水质小时明细'],
  ['DWD', 'dwd_energy_hour', '能耗小时明细'],
  ['DWD', 'dwd_alarm_event', '告警事件明细'],
  ['DWS', 'dws_wq_day', '水质日汇总'],
  ['DWS', 'dws_energy_day', '能耗日汇总'],
  ['DWS', 'dws_ops_day', '运营日汇总'],
  ['ADS', 'ads_cockpit_kpi', '驾驶舱宽表'],
  ['ADS', 'ads_gov_report', '监管上报宽表'],
  ['ADS', 'ads_assess_score', '考核评分宽表'],
  ['流水', 'dp_elt_runs', 'ELT 执行流水'],
]
const ELT_ST = {
  success: ['成功', 'green'],
  failed: ['失败', 'red'],
  running: ['运行中', 'blue'],
  skipped_lock: ['锁跳过', 'orange'],
}

const csvVal = v => (v == null || v === '' ? '--' : v)
const numVal = v => (v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v))

function classifyAnomalyRule(row, rule) {
  const explicit = row?.anomalyType || row?.ruleCategory || row?.ruleType
  if (ANOMALY_RULES.includes(explicit)) return explicit
  const q = numVal(row?.q ?? row?.qCode)
  if (q === 1) return '缺测'
  if (q === 2) return '超量程'
  if (q === 3) return '死数'
  if (q === 4) return '跳变'
  const ruleText = [row?.ruleName, rule?.name, rule?.expr].filter(Boolean).join(' ')
  if (/死数|恒值|零值|数值不变|卡死|冻结/i.test(ruleText)) return '死数'
  if (/跳变|突变|毛刺|骤增|骤降/i.test(ruleText)) return '跳变'
  if (/超量程|值域|越限|上下限|超标/i.test(ruleText)) return '超量程'
  if (/缺测|缺数|非空|完整率|缺失|断报|丢失/i.test(ruleText)) return '缺测'
  const titleText = String(row?.title || '')
  if (/死数|恒值|零值/i.test(titleText)) return '死数'
  if (/超量程/i.test(titleText)) return '超量程'
  if (/跳变|突变/i.test(titleText) && !/超值域/.test(titleText)) return '跳变'
  if (/缺测|缺数|缺失/i.test(titleText) || row?.dimension === '完整性') return '缺测'
  return '其他'
}

async function loadPagedData(path, params = {}) {
  const first = await get(path, { ...params, page: 1, size: 100 })
  const total = Number(first?.total || 0)
  const items = [...(first?.list || [])]
  const pages = Math.min(20, Math.ceil(total / 100))
  for (let p = 2; p <= pages && items.length < total; p++) {
    const next = await get(path, { ...params, page: p, size: 100 })
    const chunk = next?.list || []
    if (!chunk.length) break
    items.push(...chunk)
  }
  return { list: items, total: total || items.length }
}

function summarizePlantSources(sources) {
  const byPlant = new Map()
  ;(sources || []).forEach(src => {
    const pid = src?.plantId
    if (pid == null) return
    let acc = byPlant.get(pid)
    if (!acc) {
      acc = { expected: 0, received: 0, delaySum: 0, delayCnt: 0, lastAt: null }
      byPlant.set(pid, acc)
    }
    const exp = numVal(src.expected)
    const rec = numVal(src.received)
    if (exp != null && exp > 0) acc.expected += exp
    if (rec != null && rec >= 0) acc.received += rec
    const d = numVal(src.delay)
    const hasActivity = src.lastAt != null || (rec != null && rec > 0) || (d != null && d > 0)
    if (hasActivity && d != null && d >= 0) {
      acc.delaySum += d
      acc.delayCnt += 1
    }
    if (src.lastAt) {
      const t = new Date(src.lastAt).getTime()
      if (!Number.isNaN(t) && (!acc.lastAt || t > new Date(acc.lastAt).getTime())) acc.lastAt = src.lastAt
    }
  })
  const out = new Map()
  byPlant.forEach((acc, pid) => {
    const completeness = acc.expected > 0 ? (acc.received / acc.expected) * 100 : null
    const freshnessMin = acc.delayCnt > 0 ? (acc.delaySum / acc.delayCnt) / 60 : null
    out.set(pid, { completeness, freshnessMin, lastAt: acc.lastAt })
  })
  return out
}

const stTag = (dict, s) => { const [t, c] = dict[s] || [s || '--', 'gray']; return <Tag c={c}>{t}</Tag> }
const sourceTag = (s, idle) => idle ? <Tag c="gray">待机 / 未启用</Tag> : stTag(ST.src, s)
const opts = dict => Object.entries(dict).map(([v, [n]]) => ({ v, n }))
const rateColor = r => r >= 98 ? GREEN : r >= 95 ? BLUE : r >= 90 ? ORANGE : RED
const scoreColor = s => s >= 95 ? GREEN : s >= 90 ? BLUE : s >= 85 ? ORANGE : RED
const p2 = n => String(n).padStart(2, '0')
const ts = t => { if (!t) return '--'; const d = new Date(t); return isNaN(d) ? '--' : `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}` }
const big = v => v == null ? '--' : v >= 1e8 ? fmtN(v / 1e8, 2) + ' 亿' : v >= 1e4 ? fmtN(v / 1e4, 1) + ' 万' : fmtN(v, 0)
const sec = s => s == null ? '--' : s >= 3600 ? fmtN(s / 3600, 1) + ' h' : s >= 60 ? fmtN(s / 60, 1) + ' min' : fmtN(s, 1) + ' s'
const col = { display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }
const scroll = h => ({ maxHeight: h, overflow: 'auto' })

// 统计卡（带副标题）
function S({ k, v, unit, color, sub, onClick }) {
  return <div className={'biz-stat' + (onClick ? ' biz-click' : '')} onClick={onClick}>
    <div className="biz-stat-k">{k}</div>
    <div className="biz-stat-v" style={color ? { ...NUM_STYLE, color } : NUM_STYLE}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {sub && <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{sub}</div>}
  </div>
}
// 分段筛选
function Seg({ value, options, onChange }) {
  return <span style={{ display: 'inline-flex', gap: 4 }}>{options.map(([v, t]) => <Btn key={v} sm kind={value === v ? 'pri' : undefined} onClick={() => onChange(v)}>{t}</Btn>)}</span>
}
// 详情描述列表：[[标签, 值, 是否整行]]
function Desc({ items }) {
  return <dl className="biz-desc">{items.map(([k, v, full]) => <div key={k} className={full ? 'biz-full' : undefined}><dt>{k}</dt><dd>{v == null || v === '' ? '--' : v}</dd></div>)}</dl>
}
function Bar({ rate, color }) {
  const c = color || rateColor(rate)
  return <div style={{ flex: 1, height: 8, background: '#eef2f7', borderRadius: 4, overflow: 'hidden', margin: '6px 0' }}>
    <i style={{ display: 'block', height: '100%', width: `${Math.max(0, Math.min(100, rate || 0))}%`, background: c }} /></div>
}
// 名称 + 进度条 + 百分比
function RateRow({ name, rate, extra, color, idle = false }) {
  const rateTextColor = idle ? '#64748b' : (color || rateColor(rate))
  return <div style={{ display: 'flex', alignItems: 'center', gap: 10, fontSize: 13, padding: '2px 0' }}>
    <span style={{ width: 120, flex: 'none', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={name}>{name}</span>
    <Bar rate={rate} color={idle ? '#94a3b8' : color} />
    <span style={{ ...NUM_STYLE, width: 120, flex: 'none', textAlign: 'right', color: rateTextColor }}>{idle ? '待机' : `${fmtN(rate, 2)}%`}{extra && <span className="biz-muted"> · {extra}</span>}</span>
  </div>
}
function Ch({ option, h = 280, onClick }) {
  return <div className="biz-chart" style={{ height: h }}><Chart option={option} onClick={onClick} /></div>
}

// ?id= 深链：先在当前列表里找，找不到再按 id 单独取
function useDeep(rows, fetchOne) {
  const [qs, setQs] = useQS()
  const id = qs('id')
  const hit = id ? (rows || []).find(r => String(r.id) === id) : null
  const one = useLoad(() => id && !hit && fetchOne ? fetchOne(id) : Promise.resolve(null), [id, !!hit])
  return [id, hit || one.data, r => setQs({ id: r ? r.id : '' })]
}

// ---------------------------------------------------------------- 浅色图表配置
const AL = { color: '#5b6b80', fontSize: 11 }
const wan = v => v >= 1e4 ? (v / 1e4).toFixed(0) + '万' : v
const legendOn = { top: 0, right: 10, itemWidth: 12, itemHeight: 8, textStyle: { color: '#4b5b70' } }

function pie(data, unit = '') {
  return light({
    animation: false,
    tooltip: { trigger: 'item', formatter: `{b}<br/>{c}${unit}（{d}%）` },
    legend: { orient: 'vertical', right: 16, top: 'middle', itemWidth: 10, itemHeight: 8, textStyle: { color: '#4b5b70' } },
    series: [{ type: 'pie', radius: ['48%', '72%'], center: ['36%', '52%'], label: { show: false }, itemStyle: { borderColor: '#fff', borderWidth: 2 }, data }],
  })
}
function bar(cats, series, { horizontal = false, rotate = 0, yName, grid } = {}) {
  const c = { type: 'category', data: cats, axisLabel: { ...AL, rotate, interval: 0 } }
  const v = { type: 'value', name: yName, axisLabel: { ...AL, formatter: wan } }
  return light({
    animation: false,
    grid: grid || { left: horizontal ? 110 : 50, right: horizontal ? 48 : 20, top: 34, bottom: horizontal ? 20 : rotate ? 52 : 28 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    legend: series.length > 1 ? legendOn : { show: false },
    xAxis: horizontal ? v : c, yAxis: horizontal ? { ...c, inverse: true } : v,
    series: series.map(s => ({ type: 'bar', barMaxWidth: 18, ...s })),
  })
}
// 柱（量）+ 线（率或第二指标）双轴
function dual(cats, bars, lines, { barName, lineName, barUnit, lineUnit, pct = true, lineColor = '#52c41a' } = {}) {
  return light({
    animation: false,
    grid: { left: 52, right: 52, top: 34, bottom: 28 },
    legend: legendOn,
    xAxis: { type: 'category', data: cats, axisLabel: AL },
    yAxis: [{ type: 'value', name: barUnit, axisLabel: { ...AL, formatter: wan } },
      pct ? { type: 'value', max: 100, min: v => Math.max(0, Math.floor(v.min - 3)), axisLabel: { ...AL, formatter: '{value}%' }, splitLine: { show: false } }
        : { type: 'value', name: lineUnit, axisLabel: AL, splitLine: { show: false } }],
    series: [
      { name: barName, type: 'bar', barMaxWidth: 18, data: bars, itemStyle: { color: BLUE } },
      { name: lineName, type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 6, data: lines, lineStyle: { color: lineColor }, itemStyle: { color: lineColor } },
    ],
  })
}
function line(cats, series, { unit } = {}) {
  return light({
    animation: false,
    grid: { left: 50, right: 24, top: 34, bottom: 28 },
    legend: series.length > 1 ? legendOn : { show: false },
    xAxis: { type: 'category', data: cats, boundaryGap: false, axisLabel: AL },
    yAxis: { type: 'value', name: unit, scale: true, axisLabel: AL },
    series: series.map(s => ({ type: 'line', smooth: true, showSymbol: false, ...s })),
  })
}

// ================================================================ 数据集成
function Integration() {
  const [qs, setQs] = useQS()
  const kind = qs('kind'), status = qs('status'), kw = qs('kw')
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const ov = useLoad(() => get('/integration/overview'), [])
  const list = useLoad(() => get('/integration/sources', { kind, status, keyword: kw, page, size: 10 }), [kind, status, kw, page])
  const pick = p => { setPage(1); setQs(p) }
  const toggle = (k, v) => pick({ [k]: qs(k) === v ? '' : v })
  const d = ov.data
  const iotIdle = d?.iotEnabled === false
  const p5i = useLoad(() => p5('/integration'), [])
  const rate = r => r.expected ? r.received / r.expected * 100 : null
  const [exporting, setExporting] = useState(false)
  const exportSourcesCsv = async () => {
    setExporting(true)
    try {
      const res = await loadPagedData('/integration/sources', { kind, status, keyword: kw })
      const rows = res.list || []
      if (!rows.length) return
      exportCsv(
        `数据接入源质量核查_${today()}.csv`,
        ['监测点/数据集名称', '所属厂站', '接入类型', '协议', '数据鲜度(min)', '完整率(%)', '异常规则分类', '处理状态', '最后上报时间'],
        rows.map(r => {
          const hasData = r.lastAt != null || (numVal(r.received) ?? 0) > 0 || (numVal(r.delay) ?? 0) > 0
          const freshMin = hasData && numVal(r.delay) != null ? (Number(r.delay) / 60).toFixed(1) : '--'
          const comp = iotIdle ? '--' : rate(r) == null ? '--' : rate(r).toFixed(2)
          const ruleCat = iotIdle ? '待机' : r.status === 'offline' || r.status === 'delay' ? '缺测' : '正常'
          const stText = iotIdle ? '待机' : (ST.src[r.status]?.[0] || r.status || '--')
          return [
            csvVal(r.name),
            csvVal(r.plantName || '集团'),
            csvVal(r.kind),
            csvVal(r.protocol),
            freshMin,
            comp,
            ruleCat,
            stText,
            r.lastAt ? fmtT(r.lastAt, true) : '--',
          ]
        })
      )
      toast.ok(`已导出 ${rows.length} 条接入源核查记录`)
    } catch (e) {
      toast.err(e?.message || '导出失败')
    } finally {
      setExporting(false)
    }
  }

  return <>
    {!d ? <Loading st={ov} /> : <>
      {iotIdle && <div style={{ margin: '0 0 12px', padding: '8px 12px', border: '1px solid rgba(56,189,248,.25)', borderRadius: 6, background: 'rgba(56,189,248,.07)', color: '#58718a', fontSize: 13 }}>{d.iotModeNote || '当前为轻量演示模式（未启用 iot 实时链路），在线率展示待机状态，非设备故障'}</div>}
      <div className="biz-stats">
        <S k="接入源" v={fmtN(d.kpi.sources, 0)} unit="个" sub={`覆盖厂站 ${d.plants.length} 座`} />
        <S k="在线" v={iotIdle ? '待机' : fmtN(d.kpi.online, 0)} unit={iotIdle ? '' : '个'} color={iotIdle ? '#64748b' : GREEN} sub={iotIdle ? '实时链路未启用' : `延迟 ${d.kpi.delay} · 离线 ${d.kpi.offline}`} onClick={iotIdle ? undefined : () => toggle('status', 'online')} />
        <S k="接入点位" v={big(d.kpi.points)} unit="个" />
        <S k="今日应到" v={big(d.kpi.expected)} unit="条" />
        <S k="今日到报率" v={iotIdle ? '待机' : fmtN(d.kpi.rate, 2)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.kpi.rate)} />
        <S k="平均时延" v={sec(d.kpi.avgDelay)} />
      </div>
      {d.caliber && <div className="biz-muted" style={{ margin: '-4px 0 12px', fontSize: 12 }}>{d.caliber}</div>}
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="近 14 天到报情况">{d.trend.length ? <Ch option={dual(d.trend.map(x => x.k), d.trend.map(x => x.received), d.trend.map(x => x.rate),
          { barName: '实到条数', lineName: '到报率', barUnit: '条' })} /> : <Empty text="暂无到报记录" />}</Card>
        <Card title="接入类型与到报率" ext={<span className="biz-muted">点击柱子筛选类型</span>}>
          <Ch option={dual(d.byKind.map(x => x.k), d.byKind.map(x => x.n), d.byKind.map(x => x.rate), { barName: '接入源数', lineName: '今日到报率', barUnit: '个' })}
            onClick={p => p.name && toggle('kind', p.name)} /></Card>
      </div>
    </>}
    <Card title="外部系统与多源感知" style={{ marginBottom: 16 }} ext={<span className="biz-muted">{p5i.data?.caliber || '演示口径，非考核'}</span>}>
      <Table rows={p5i.data?.items || []} maxH={240} rowKey={r => r.plantId + '-' + r.name} empty="当前范围暂无外部系统接入"
        columns={[
          { k: 'plantName', t: '厂站' },
          { k: 'name', t: '外部源 / 感知类' },
          { k: 'status', t: '状态', r: r => <Tag c={r.status === '在线' ? 'green' : r.status === '延迟' ? 'orange' : 'red'}>{r.status}</Tag> },
          { k: 'delaySec', t: '延迟(s)', num: true, r: r => <span style={NUM_STYLE}>{fmtN(r.delaySec, 0)}</span> },
        ]} />
    </Card>
    <div className="biz-grid3">
      <div style={col}>
        <Card flush title="接入源清单" ext={<>
          <Select value={kind} onChange={v => pick({ kind: v })} all="全部类型" options={SRC_KINDS} />
          <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={opts(ST.src)} />
          <Search value={kw} onChange={v => pick({ kw: v })} placeholder="接入源名称" />
          <Btn sm loading={exporting} disabled={!list.data?.total} onClick={exportSourcesCsv} title="导出当前筛选接入源（UTF-8 BOM，缺值显示 --）">导出 CSV</Btn>
        </>}>
          {!list.data ? <Loading st={list} /> : <>
            <Table rows={list.data.list} onRow={setSel} selected={sel?.id} empty="暂无接入源" columns={[
              { k: 'name', t: '接入源', r: r => <span title={`${r.plantName || ''} · ${r.name}`}>{r.name}</span> },
              { k: 'plantName', t: '厂站' }, { k: 'kind', t: '类型' }, { k: 'protocol', t: '协议' },
              { k: 'points', t: '点位', num: true, r: r => <span style={NUM_STYLE}>{fmtN(r.points, 0)}</span> },
              { k: 'rate', t: '到报率', num: true, r: r => { const rv = rate(r); return <span style={{ ...NUM_STYLE, color: iotIdle || rv == null ? '#64748b' : rateColor(rv) }}>{iotIdle ? '待机' : rv == null ? '--' : `${fmtN(rv, 2)}%`}</span> } },
              { k: 'delay', t: '时延', num: true, r: r => <span style={NUM_STYLE}>{sec(r.delay)}</span> },
              { k: 'status', t: '状态', r: r => sourceTag(r.status, iotIdle) },
            ]} />
            <Pager page={page} size={10} total={list.data.total} onChange={setPage} />
          </>}
        </Card>
        {d && <Card title="接入协议分布"><Ch h={Math.max(200, d.byProtocol.length * 34 + 40)} option={bar(d.byProtocol.map(x => x.k), [
          { name: '接入源', data: d.byProtocol.map(x => x.n), itemStyle: { color: '#13c2c2' }, label: { show: true, position: 'right', color: '#4b5b70', fontSize: 11 } },
        ], { horizontal: true })} /></Card>}
      </div>
      {d && <div style={col}>
        <Card flush title="异常接入源" ext={<span className="biz-muted" style={NUM_STYLE}>{d.kpi.delay + d.kpi.offline} 个</span>}>
          {d.abnormal.length ? <div style={scroll(360)}>{d.abnormal.map(s => <div key={s.id} className="biz-list-item">
            <div className="biz-li-main"><div className="biz-li-title" onClick={() => setSel(s)}>{s.name}</div>
              <div className="biz-li-sub" style={NUM_STYLE}>{s.kind} · {s.protocol} · 最后到报 {ts(s.lastAt)}</div></div>
            <div className="biz-li-side">{sourceTag(s.status, iotIdle)}<span style={NUM_STYLE}>{iotIdle ? '链路待机' : `时延 ${sec(s.delay)}`}</span></div>
          </div>)}</div> : <Empty text="全部接入源在线" />}
        </Card>
        <Card title="厂站到报率（低 → 高）">
          {d.plants.length ? <div style={scroll(420)}>{d.plants.map(p => <RateRow key={p.k} name={p.k} rate={p.rate} extra={`${p.n}源`} idle={iotIdle} />)}</div> : <Empty text="暂无厂站" />}
        </Card>
      </div>}
    </div>
    {sel && <Drawer title={`接入源 · ${sel.name}`} onClose={() => setSel(null)}>
      <Desc items={[['编码', sel.code], ['名称', sel.name], ['厂站', sel.plantName], ['类型', sel.kind], ['协议', sel.protocol], ['点位数', fmtN(sel.points, 0)],
        ['采集频率', sel.freq], ['状态', sourceTag(sel.status, iotIdle)], ['今日应到', fmtN(sel.expected, 0)], ['今日实到', fmtN(sel.received, 0)],
        ['到报率', rate(sel) == null ? '--' : `${fmtN(rate(sel), 2)}%`], ['时延', sec(sel.delay)], ['最后到报', fmtT(sel.lastAt, true), true]]} />
    </Drawer>}
  </>
}

// ================================================================ 数据资产
function lineageOpt(lg) {
  const byLayer = {}
  lg.nodes.forEach(n => { (byLayer[n.layer] = byLayer[n.layer] || []).push(n) })
  const data = lg.nodes.map(n => {
    const arr = byLayer[n.layer], i = arr.indexOf(n), self = n.dir === 'self'
    return {
      name: n.code, x: Math.max(0, LAYERS.indexOf(n.layer)) * 220, y: (i - (arr.length - 1) / 2) * 56, label: n.name || n.code, layer: n.layer,
      symbol: 'roundRect', symbolSize: self ? [150, 34] : [136, 28],
      itemStyle: { color: self ? '#e8f1ff' : '#fff', borderColor: self ? BLUE : LAYER_COLOR[n.layer] || '#c9d3df', borderWidth: self ? 2 : 1 },
    }
  })
  return light({
    tooltip: { trigger: 'item', formatter: p => p.dataType === 'node' ? `${p.data.layer} · ${p.data.label}<br/>${p.data.name}` : `${p.data.source} → ${p.data.target}` },
    series: [{
      type: 'graph', layout: 'none', roam: true, data, edgeSymbol: ['none', 'arrow'], edgeSymbolSize: 7,
      label: { show: true, color: '#1f2d3d', fontSize: 11, formatter: p => { const l = p.data.label || ''; return l.length > 10 ? l.slice(0, 10) + '…' : l } },
      lineStyle: { color: '#9fb3c8', width: 1.2, curveness: 0.15 },
      links: lg.edges.map(e => ({ source: e.from, target: e.to })),
    }],
  })
}
const layerTag = l => <span style={{ display: 'inline-block', padding: '0 6px', lineHeight: '20px', borderRadius: 4, fontSize: 12, color: '#fff', background: LAYER_COLOR[l] || '#94a3b8' }}>{l}</span>

function Asset() {
  const [qs, setQs] = useQS()
  const layer = qs('layer'), topic = qs('topic'), kw = qs('kw')
  const [page, setPage] = useState(1)
  const ov = useLoad(() => get('/asset/overview'), [])
  const list = useLoad(() => get('/asset/list', { layer, topic, keyword: kw, page, size: 10 }), [layer, topic, kw, page])
  const pick = p => { setPage(1); setQs(p) }
  const toggle = (k, v) => pick({ [k]: qs(k) === v ? '' : v })
  const d = ov.data
  const p5a = useLoad(() => p5('/asset'), [])
  const [id, row, open] = useDeep([...(list.data?.list || []), ...(d?.hot || [])])
  const lg = useLoad(() => id ? get(`/asset/${id}/lineage`) : Promise.resolve(null), [id])
  const lgOpt = useMemo(() => lg.data && lg.data.nodes?.length > 1 ? lineageOpt(lg.data) : null, [lg.data])
  const self = lg.data?.nodes?.find(n => n.dir === 'self')

  return <>
    {!d ? <Loading st={ov} /> : <>
      <div className="biz-stats">
        <S k="数据资产" v={fmtN(d.kpi.assets, 0)} unit="项" />
        <S k="记录总量" v={big(d.kpi.rows)} unit="条" />
        <S k="存储量" v={fmtN(d.kpi.sizeGb, 1)} unit="GB" />
        <S k="字段数" v={fmtN(d.kpi.fields, 0)} unit="个" />
        <S k="主题域" v={d.kpi.topics} unit="个" />
        <S k="覆盖厂站" v={d.kpi.plants} unit="座" />
        <S k="管段连通率" v={p5a.data?.spatial?.connectedRate != null ? fmtN(p5a.data.spatial.connectedRate, 1) : null} unit="%" sub={p5a.data?.caliber} />
      </div>
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="数据分层" ext={<span className="biz-muted">点击柱子筛选分层</span>}>
          <Ch option={dual(d.byLayer.map(x => `${x.k}\n${LAYER_DESC[x.k] || ''}`), d.byLayer.map(x => ({ value: x.n, itemStyle: { color: LAYER_COLOR[x.k] } })), d.byLayer.map(x => x.v),
            { barName: '资产数', lineName: '存储(GB)', barUnit: '项', lineUnit: 'GB', pct: false, lineColor: '#faad14' })}
            onClick={p => p.dataIndex != null && d.byLayer[p.dataIndex] && toggle('layer', d.byLayer[p.dataIndex].k)} />
        </Card>
        <Card title="主题域分布" ext={<span className="biz-muted">点击扇区筛选主题</span>}>
          <Ch option={pie(d.byTopic.map(x => ({ name: x.k, value: x.n })), ' 项')} onClick={p => p.name && toggle('topic', p.name)} />
        </Card>
      </div>
    </>}
    <div className="biz-grid3">
      <Card flush title="资产目录" ext={<>
        <Select value={layer} onChange={v => pick({ layer: v })} all="全部分层" options={LAYERS.map(l => ({ v: l, n: `${l} ${LAYER_DESC[l]}` }))} />
        <Select value={topic} onChange={v => pick({ topic: v })} all="全部主题" options={TOPICS} />
        <Search value={kw} onChange={v => pick({ kw: v })} placeholder="资产名/表名" />
      </>}>
        {!list.data ? <Loading st={list} /> : <>
          <Table rows={list.data.list} onRow={open} selected={row?.id} empty="暂无资产" columns={[
            { k: 'layer', t: '分层', r: r => layerTag(r.layer) },
            { k: 'name', t: '资产名称' }, { k: 'table', t: '物理表', r: r => <code>{r.table}</code> }, { k: 'topic', t: '主题' },
            { k: 'security', t: '分级', r: r => <span style={{ color: SEC_COLOR[r.security] }}>{r.security || '--'}</span> },
            { k: 'rows', t: '记录数', num: true, r: r => big(r.rows) }, { k: 'plantName', t: '厂站' }, { k: 'owner', t: '负责人' },
            { k: 'op', t: '', r: () => <span className="biz-muted">血缘<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></span> },
          ]} />
          <Pager page={page} size={10} total={list.data.total} onChange={setPage} />
        </>}
      </Card>
      {d && <div style={col}>
        <Card title="空间与拓扑健康"><div className="biz-list-item"><span>端点坐标匹配率（代理）</span><b style={NUM_STYLE}>{p5a.data?.spatial?.coordinateRate != null ? fmtN(p5a.data.spatial.coordinateRate, 1) + '%' : '--'}</b></div><div className="biz-list-item"><span>孤立管段</span><b style={NUM_STYLE}>{p5a.data?.spatial?.isolatedCount ?? '--'} 条</b></div><div className="biz-list-item"><span>血缘绑定</span><b style={NUM_STYLE}>{p5a.data?.lineage?.length ?? 0} 条</b></div><small className="biz-muted">{p5a.data?.spatial?.coordinateBasis}</small></Card>
        <Card title="设备读数与小时指标真实血缘"><div style={scroll(300)}>{(p5a.data?.lineage||[]).map((x,i)=><div className="biz-list-item" key={x.iotCode+'-'+x.property+'-'+i}><div className="biz-li-main"><b>{x.device} · {x.property}</b><div className="biz-li-sub">{x.origin} · 原始 {x.raw.map(r=>r.table+(r.hasData?' 有读数':' 无读数')).join(' / ')||'无原始绑定'} · 小时指标 {x.metrics.map(m=>m.code+(m.hasData?' 有数据':' 无数据')).join(' / ')||'无指标绑定'}</div></div></div>)}{!p5a.data?.lineage?.length&&<Empty text="当前权限范围没有匹配的已绑定读数链路"/>}</div></Card>
        <Card flush title="热点资产 TOP8（记录数）">
          {d.hot.length ? d.hot.map((a, i) => <div key={a.id} className="biz-list-item">
            <b style={{ width: 20, color: i < 3 ? BLUE : '#94a3b8' }}>{i + 1}</b>
            <div className="biz-li-main"><div className="biz-li-title" onClick={() => open(a)}>{a.name}</div>
              <div className="biz-li-sub">{a.plantName} · {a.table} · 更新 {ts(a.updatedAt)}</div></div>
            <div className="biz-li-side"><b style={{ color: '#102a4c' }}>{big(a.rows)}</b>{layerTag(a.layer)}</div>
          </div>) : <Empty />}
        </Card>
        <Card title="安全分级"><Ch h={240} option={pie(d.bySecurity.map(x => ({ name: x.k, value: x.n, itemStyle: { color: SEC_COLOR[x.k] } })), ' 项')} /></Card>
      </div>}
    </div>
    {id && <Drawer width={820} title={`数据资产 · ${row?.name || self?.name || id}`} onClose={() => open(null)}>
      {row && <Desc items={[['编码', row.code], ['名称', row.name], ['物理表', row.table], ['分层', `${row.layer} ${LAYER_DESC[row.layer] || ''}`],
        ['主题域', row.topic], ['安全分级', row.security], ['字段数', fmtN(row.fields, 0)], ['记录数', fmtN(row.rows, 0)],
        ['存储', `${fmtN(row.sizeMb, 1)} MB`], ['负责人', row.owner], ['厂站', row.plantName], ['更新时间', fmtT(row.updatedAt, true)]]} />}
      <h4 style={{ margin: '4px 0 8px' }}>数据血缘 <span className="biz-muted" style={{ fontWeight: 400, fontSize: 12 }}>ODS → DWD → DWS → ADS，可拖动缩放</span></h4>
      {!lg.data ? <Loading st={lg} /> : !lgOpt ? <Empty text="该资产无上下游" />
        : <div style={{ height: 380, border: '1px solid #e5eaf0', borderRadius: 6 }}><Chart option={lgOpt} /></div>}
    </Drawer>}
  </>
}

// ================================================================ 数据质量（含整改）
function radarOpt(dims) {
  return light({
    animation: false,
    tooltip: { trigger: 'item' },
    radar: {
      center: ['50%', '54%'], radius: '66%', indicator: dims.map(x => ({ name: x.k, max: 100, min: 50 })), splitNumber: 5,
      axisName: { color: '#4b5b70', fontSize: 12 }, splitLine: { lineStyle: { color: '#e5eaf0' } },
      splitArea: { areaStyle: { color: ['#fff', '#f7f9fc'] } }, axisLine: { lineStyle: { color: '#e5eaf0' } },
    },
    series: [{ type: 'radar', symbolSize: 5, data: [{ name: '维度得分', value: dims.map(x => x.v) }], lineStyle: { color: BLUE }, itemStyle: { color: BLUE },
      areaStyle: { color: 'rgba(22,119,255,.15)' }, label: { show: true, color: '#1f2d3d', fontSize: 11 } }],
  })
}

function Quality() {
  const { can } = useBiz()
  const canFix = can('data.quality.fix')
  const [qs, setQs] = useQS()
  const status = qs('status') || 'todo', dimension = qs('dimension'), ruleKind = qs('ruleKind')
  const [page, setPage] = useState(1)
  const ov = useLoad(() => get('/quality/overview'), [])
  const list = useLoad(() => loadPagedData('/quality/issues', { status: status === 'all' ? '' : status, dimension }), [status, dimension])
  const srcSt = useLoad(() => loadPagedData('/integration/sources').catch(() => ({ list: [], total: 0 })), [])
  const pick = p => { setPage(1); setQs(p) }
  const [run, busy] = useAct()
  const [execBusy, setExecBusy] = useState(false)
  const [execRes, setExecRes] = useState(null)
  const d = ov.data
  const dimValue = name => d?.dims?.find(x => x.k === name)?.v

  const runQualityRules = async () => {
    if (!canFix || execBusy) return
    setExecBusy(true)
    try {
      const res = await biz.post('/data/quality/execute', {})
      const rulesEvaluated = Number(res?.rulesEvaluated ?? 0)
      const issuesFound = Number(res?.issuesFound ?? 0)
      setExecRes({
        rulesEvaluated,
        issuesFound,
        plantAvg: res?.plantAvg ?? null,
        at: new Date().toISOString(),
      })
      toast.ok(`SQL 质量规则执行完成：评估 ${rulesEvaluated} 条规则，发现 ${issuesFound} 个问题`)
      ov.reload()
      list.reload()
    } catch (e) {
      toast.err(e?.message || '实时执行 SQL 质量规则失败')
    } finally {
      setExecBusy(false)
    }
  }

  const ruleById = useMemo(() => new Map((d?.rules || []).map(r => [r.id, r])), [d?.rules])
  const plantSourceMap = useMemo(() => summarizePlantSources(srcSt.data?.list), [srcSt.data?.list])

  const enrichIssue = r => {
    const rule = ruleById.get(r.ruleId)
    const plantSrc = plantSourceMap.get(r.plantId)
    const directFreshMin = numVal(r.freshnessMin ?? r.delayMin)
    const directDelaySec = numVal(r.delaySec)
    return {
      ...r,
      _anomalyRule: classifyAnomalyRule(r, rule),
      _freshnessMin: directFreshMin != null ? directFreshMin : directDelaySec != null ? directDelaySec / 60 : (plantSrc?.freshnessMin ?? null),
      _completeness: numVal(r.completeness ?? r.completeRate ?? r.arrivalRate) ?? plantSrc?.completeness ?? null,
      _lastReportAt: r.lastReportAt || r.lastReportedAt || r.lastAt || plantSrc?.lastAt || r.foundAt || null,
      _targetName: r.pointName || r.datasetName || r.asset || r.title || '--',
    }
  }

  const enrichedIssues = useMemo(() => (list.data?.list || []).map(enrichIssue), [list.data?.list, ruleById, plantSourceMap])

  const ruleCounts = useMemo(() => {
    const counts = {}
    enrichedIssues.forEach(r => { counts[r._anomalyRule] = (counts[r._anomalyRule] || 0) + 1 })
    return counts
  }, [enrichedIssues])

  const filteredIssues = useMemo(() => (
    ruleKind ? enrichedIssues.filter(r => r._anomalyRule === ruleKind) : enrichedIssues
  ), [enrichedIssues, ruleKind])

  const safePage = Math.min(page, Math.max(1, Math.ceil(filteredIssues.length / 10)))
  const pageRows = useMemo(() => filteredIssues.slice((safePage - 1) * 10, safePage * 10), [filteredIssues, safePage])

  const [id, rawRow, open] = useDeep(enrichedIssues, x => get('/quality/issues', { id: x, size: 1 }).then(r => r?.list?.[0] || null))
  const row = useMemo(() => (rawRow ? (rawRow._anomalyRule ? rawRow : enrichIssue(rawRow)) : null), [rawRow, ruleById, plantSourceMap])

  const exportIssuesCsv = () => {
    if (!filteredIssues.length) return
    const statusLabel = status === 'todo' ? '待核查' : status === 'all' ? '全部' : (ST.issue[status]?.[0] || status)
    exportCsv(
      `数据质量问题清单_${statusLabel}${ruleKind ? '_' + ruleKind : ''}_${today()}.csv`,
      ['问题编号', '监测点/数据集名称', '问题描述', '所属厂站', '数据鲜度(min)', '完整率(%)', '异常规则分类', '质量维度', '处理状态', '最后上报时间', '责任人', '发现时间'],
      filteredIssues.map(r => [
        csvVal(r.code),
        csvVal(r._targetName),
        csvVal(r.title),
        csvVal(r.plantName || '集团'),
        r._freshnessMin == null ? '--' : Number(r._freshnessMin).toFixed(1),
        r._completeness == null ? '--' : Number(r._completeness).toFixed(2),
        csvVal(r._anomalyRule),
        csvVal(r.dimension),
        csvVal(ST.issue[r.status]?.[0] || r.status),
        r._lastReportAt ? fmtT(r._lastReportAt, true) : '--',
        csvVal(r.assignee),
        r.foundAt ? fmtT(r.foundAt, true) : '--',
      ])
    )
    toast.ok(`已导出 ${filteredIssues.length} 条质量问题记录`)
  }

  const act = async (r, st) => {
    const body = { status: st }
    if (st === 'fixing') {
      const v = await askText(`转入整改 · ${r.code}`, { placeholder: '整改责任人（选填）', okText: '转入整改' })
      if (v == null) return
      if (v) body.assignee = v
    } else if (!window.confirm(`确认将问题 ${r.code} 闭环？闭环后不可再变更。`)) return
    const ok = await run(() => patch(`/quality/issues/${r.id}`, body), st === 'closed' ? `${r.code} 已闭环` : `${r.code} 已转入整改`)
    if (ok) { open(null); list.reload(); ov.reload() }
  }
  const ops = (r, sm = true) => r.status === 'closed' ? null : !canFix ? <span className="biz-muted">无整改权限</span> : <span style={{ display: 'inline-flex', gap: 4 }}>
    {r.status === 'open' && <Btn sm={sm} kind={sm ? 'link' : 'pri'} disabled={busy} onClick={e => { e.stopPropagation(); act(r, 'fixing') }}>整改</Btn>}
    <Btn sm={sm} kind={sm ? 'link' : 'ok'} disabled={busy} onClick={e => { e.stopPropagation(); act(r, 'closed') }}>闭环</Btn></span>

  return <>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, marginBottom: 12, padding: '8px 12px', border: '1px solid #e5eaf0', borderRadius: 8, background: '#fafcff' }}>
      <div style={{ display: 'inline-flex', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <span style={{ fontSize: 13, fontWeight: 600, color: '#1f2d3d' }}>SQL 质量规则引擎</span>
        {execRes ? (
          <Tag c={execRes.issuesFound > 0 ? 'orange' : 'green'} dot>
            本次实时执行：评估 {fmtN(execRes.rulesEvaluated, 0)} 条规则 · 发现 {fmtN(execRes.issuesFound, 0)} 个问题
            {execRes.plantAvg != null ? ` · 厂站均分 ${fmtN(execRes.plantAvg, 1)}` : ''} · {fmtT(execRes.at, true)}
          </Tag>
        ) : (
          <span className="biz-muted" style={{ fontSize: 12 }}>支持按需实时执行 SQL 质量规则并刷新统计与问题清单</span>
        )}
      </div>
      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
        {canFix ? (
          <Btn sm kind="pri" icon="play" loading={execBusy} disabled={execBusy} onClick={runQualityRules}>
            实时执行 SQL 质量规则
          </Btn>
        ) : (
          <span className="biz-muted" style={{ fontSize: 12 }}>需质量整改权限（只读）</span>
        )}
      </div>
    </div>
    {!d ? <Loading st={ov} /> : <>
      <div className="biz-stats">
        <S k="数据鲜度" v={fmtN(d.kpi.freshness ?? d.kpi.timeliness ?? dimValue('及时性') ?? d.kpi.score, 1)} unit="%" color={scoreColor(d.kpi.freshness ?? d.kpi.timeliness ?? dimValue('及时性') ?? d.kpi.score)} />
        <S k="数据完整率" v={fmtN(d.kpi.completeness ?? dimValue('完整性'), 1)} unit="%" color={scoreColor(d.kpi.completeness ?? dimValue('完整性'))} />
        <S k="数据一致性" v={fmtN(d.kpi.consistency ?? dimValue('一致性'), 1)} unit="%" color={scoreColor(d.kpi.consistency ?? dimValue('一致性'))} />
        <S k="异常规则" v={d.kpi.rules} unit="条" sub={`${d.rules.filter(r => r.enabled).length} 条启用`} />
        <S k="待整改" v={d.kpi.open} unit="个" color={d.kpi.open ? RED : undefined} onClick={() => pick({ status: 'open' })} />
        <S k="闭环率" v={fmtN(d.kpi.fixRate, 1)} unit="%" color={GREEN} onClick={() => pick({ status: 'closed' })} />
      </div>
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="五维度得分"><Ch option={radarOpt(d.dims)} /></Card>
        <Card title="近 30 天质量得分趋势">{d.trend.length ? <Ch option={line(d.trend.map(x => x.k), [
          { name: '综合得分', data: d.trend.map(x => x.v), lineStyle: { color: BLUE }, itemStyle: { color: BLUE }, areaStyle: { color: 'rgba(22,119,255,.12)' } },
        ], { unit: '分' })} /> : <Empty text="暂无评分" />}</Card>
      </div>
    </>}
    <div className="biz-grid3">
      <Card flush title="问题清单与整改" ext={<>
        <Seg value={status} onChange={v => pick({ status: v })} options={[['todo', '待核查'], ['open', '待整改'], ['fixing', '整改中'], ['closed', '已闭环'], ['all', '全部']]} />
        <Select value={dimension} onChange={v => pick({ dimension: v })} all="全部维度" options={DIMS} />
        <Btn sm disabled={!filteredIssues.length} onClick={exportIssuesCsv} title="导出当前筛选结果（UTF-8 BOM，缺值显示 --）">导出 CSV</Btn>
        {!canFix && <span className="biz-muted">当前角色只读</span>}
      </>}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, padding: '10px 14px', borderBottom: '1px solid #eef2f6', background: '#fafcff' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
            <span className="biz-muted" style={{ fontSize: 12 }}>异常规则快筛：</span>
            <Btn sm kind={!ruleKind ? 'pri' : undefined} onClick={() => pick({ ruleKind: '' })}><span style={NUM_STYLE}>全部规则 ({enrichedIssues.length})</span></Btn>
            {ANOMALY_RULE_FILTERS.map(k => (
              <Btn key={k} sm kind={ruleKind === k ? 'pri' : undefined} onClick={() => pick({ ruleKind: ruleKind === k ? '' : k })}>
                <span style={NUM_STYLE}>{k} ({ruleCounts[k] || 0})</span>
              </Btn>
            ))}
          </span>
          {(ruleKind || dimension || status !== 'todo') && (
            <Btn sm kind="link" onClick={() => pick({ status: 'todo', dimension: '', ruleKind: '' })}>重置筛选</Btn>
          )}
        </div>
        {!list.data ? <Loading st={list} /> : <>
          <Table rows={pageRows} onRow={open} selected={row?.id} empty="暂无匹配的质量问题" columns={[
            { k: 'level', t: '级别', r: r => stTag(ST.level, r.level) },
            { k: 'code', t: '编号', r: r => <code style={NUM_STYLE}>{r.code || '--'}</code> },
            { k: 'asset', t: '监测点 / 数据集', r: r => <div title={r.title}><code style={{ fontWeight: 600 }}>{r._targetName}</code><div className="biz-muted" style={{ fontSize: 12, maxWidth: 240, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r.title || '--'}</div></div> },
            { k: 'plantName', t: '所属厂站', r: r => r.plantName || '集团' },
            { k: 'anomalyRule', t: '异常规则', r: r => <Tag c={ANOMALY_TAG_COLOR[r._anomalyRule] || 'gray'}>{r._anomalyRule}</Tag> },
            { k: 'freshness', t: '鲜度(min)', num: true, r: r => <span style={NUM_STYLE}>{r._freshnessMin == null ? '--' : fmtN(r._freshnessMin, 1)}</span> },
            { k: 'completeness', t: '完整率(%)', num: true, r: r => <span style={{ ...NUM_STYLE, color: r._completeness == null ? '#64748b' : rateColor(r._completeness) }}>{r._completeness == null ? '--' : `${fmtN(r._completeness, 2)}%`}</span> },
            { k: 'lastReportAt', t: '最后上报时间', r: r => <span style={NUM_STYLE}>{ts(r._lastReportAt)}</span> },
            { k: 'status', t: '状态', r: r => stTag(ST.issue, r.status) },
            { k: 'op', t: '操作', r: r => ops(r) || <span className="biz-muted">{r.assignee || '--'}</span> },
          ]} />
          <Pager page={safePage} size={10} total={filteredIssues.length} onChange={setPage} />
        </>}
      </Card>
      {d && <div style={col}>
        <Card title="未闭环问题按维度" ext={<span className="biz-muted">点击柱子筛选</span>}>
          <Ch h={240} option={bar(d.issueDims.map(x => x.k), [
            { name: '未闭环', data: d.issueDims.map(x => x.n), itemStyle: { color: '#fa8c16' }, label: { show: true, position: 'top', color: '#4b5b70', fontSize: 11 } },
          ])} onClick={p => p.name && pick({ dimension: dimension === p.name ? '' : p.name, status: 'todo' })} />
        </Card>
        <Card title="厂站质量得分（高 → 低）">
          {d.plants.length ? <div style={scroll(320)}>{d.plants.map(p => <RateRow key={p.k} name={p.k} rate={p.v} color={scoreColor(p.v)} />)}</div> : <Empty text="暂无厂站" />}
        </Card>
        <Card flush title="质量规则" ext={<span className="biz-muted" style={NUM_STYLE}>{d.rules.filter(r => r.enabled).length} 条启用</span>}>
          <div style={scroll(420)}>{d.rules.map(r => <div key={r.id} className="biz-list-item">
            <code style={{ ...NUM_STYLE, width: 48, flex: 'none' }}>{r.code}</code>
            <div className="biz-li-main"><div style={{ fontWeight: 600 }}>{r.name}{!r.enabled && <span className="biz-muted">（停用）</span>}</div>
              <div className="biz-li-sub" title={r.expr}>{r.dimension} · {r.expr}</div></div>
            <div className="biz-li-side"><b style={{ ...NUM_STYLE, color: r.open ? ORANGE : GREEN }}>{r.open}</b><span>未闭环</span></div>
          </div>)}</div>
        </Card>
      </div>}
    </div>
    {id && <Drawer title={row ? `质量问题 ${row.code}` : '质量问题'} onClose={() => open(null)} footer={row && ops(row, false)}>
      {!row ? <Empty text="问题不存在或不在当前权限范围内" /> : <Desc items={[['编号', row.code], ['级别', stTag(ST.level, row.level)], ['问题', row.title, true],
        ['异常规则分类', <Tag c={ANOMALY_TAG_COLOR[row._anomalyRule] || 'gray'}>{row._anomalyRule}</Tag>], ['维度', row.dimension], ['规则', row.ruleName],
        ['监测点 / 数据集', row._targetName], ['影响记录', fmtN(row.count, 0)], ['厂站', row.plantName || '集团'],
        ['数据鲜度', row._freshnessMin == null ? '--' : `${fmtN(row._freshnessMin, 1)} min`],
        ['完整率', row._completeness == null ? '--' : `${fmtN(row._completeness, 2)}%`],
        ['状态', stTag(ST.issue, row.status)], ['责任人', row.assignee], ['最后上报时间', fmtT(row._lastReportAt, true)], ['发现时间', fmtT(row.foundAt, true)], ['闭环时间', fmtT(row.closedAt, true)]]} />}
    </Drawer>}
  </>
}

// ================================================================ 指标语义
function trendOf(res, code) {
  if (!res || !res.columns?.length) return null
  const val = res.columns.find(c => c.key === code) || res.columns[res.columns.length - 1]
  const dim = res.columns.find(c => c !== val) || res.columns[0]
  const rows = res.rows || []
  return { unit: val.unit, name: val.name, cats: rows.map(r => String(r[dim.key] ?? '').slice(5, 10) || String(r[dim.key] ?? '')), vals: rows.map(r => r[val.key] == null ? null : +(+r[val.key]).toFixed(2)) }
}

function Metric() {
  const [qs, setQs] = useQS()
  const category = qs('category'), kw = qs('kw')
  const [page, setPage] = useState(1)
  const ov = useLoad(() => get('/metric/overview'), [])
  const d = ov.data
  const p5m = useLoad(() => p5('/metric'), [])
  const pick = p => { setPage(1); setQs(p) }
  const all = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return (d?.items || []).filter(m => (!category || m.category === category) && (!k || [m.code, m.name, m.synonyms].some(s => (s || '').toLowerCase().includes(k))))
  }, [d, category, kw])
  const rows = all.slice((page - 1) * 10, page * 10)
  const id = qs('id')
  const sel = id ? (d?.items || []).find(m => String(m.id) === id || m.code === id) : null
  const open = m => setQs({ id: m ? m.id : '' })
  const q = useLoad(() => sel ? api.metricQuery({ metrics: [sel.code], groupBy: 'time', granularity: 'day', timeRange: { preset: 'last_7d' } }) : Promise.resolve(null), [sel?.code])
  const tr = useMemo(() => trendOf(q.data, sel?.code), [q.data, sel?.code])
  const j = sel?.job

  return <>
    {!d ? <Loading st={ov} /> : <>
      <div className="biz-stats">
        <S k="指标总数" v={d.kpi.metrics} unit="个" />
        <S k="已发布" v={d.kpi.published} unit="个" color={GREEN} />
        <S k="指标分类" v={d.kpi.categories} unit="类" />
        <S k="计算成功" v={d.kpi.jobsOk} unit="个" color={BLUE} />
        <S k="计算失败" v={d.kpi.jobsFailed} unit="个" color={d.kpi.jobsFailed ? RED : undefined} />
        <S k="语义维度" v={d.kpi.dims} unit="个" />
      </div>
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="指标分类" ext={<span className="biz-muted">点击柱子筛选分类</span>}>{d.byCategory.length ? <Ch option={bar(d.byCategory.map(x => x.k), [
          { name: '指标数', data: d.byCategory.map(x => x.n), itemStyle: { color: BLUE } },
          { name: '已发布', data: d.byCategory.map(x => x.v), itemStyle: { color: '#52c41a' } },
        ], { rotate: d.byCategory.length > 5 ? 30 : 0 })} onClick={p => p.name && pick({ category: category === p.name ? '' : p.name })} /> : <Empty text="暂无指标" />}</Card>
        <Card title="调度模式"><Ch option={pie(d.byMode.map(x => ({ name: x.k, value: x.n })), ' 个')} /></Card>
      </div>
    </>}
    <div className="biz-grid3">
      <Card flush title="指标目录" ext={<>
        <Select value={category} onChange={v => pick({ category: v })} all="全部分类" options={(d?.byCategory || []).map(x => x.k)} />
        <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/同义词" />
        <span className="biz-muted">来源 metric_defs · 点击行试算 · 最近计算由调度表提供</span>
      </>}>
        {!d ? <Loading st={ov} /> : <>
          <Table rows={rows} onRow={open} selected={sel?.id} empty="暂无指标" columns={[
            { k: 'code', t: '指标编码', r: r => <code>{r.code}</code> }, { k: 'name', t: '指标名称' }, { k: 'category', t: '分类' },
            { k: 'unit', t: '单位', r: r => r.unit || '--' }, { k: 'agg', t: '聚合', r: r => AGG[r.agg] || r.agg || '--' },
            { k: 'mode', t: '调度', r: r => (p5m.data?.items||[]).find(x=>x.code===r.code)?.schedule?.period || r.job?.mode || '--' }, { k: 'version', t: '版本', r: r => (p5m.data?.items||[]).find(x=>x.code===r.code)?.schedule?.version || r.job?.version || '--' },
            { k: 'pub', t: '发布', r: r => r.job?.published ? <Tag c="green">已发布</Tag> : <Tag c="gray">草稿</Tag> },
            { k: 'status', t: '计算', r: r => r.job ? stTag(ST.job, r.job.status) : <span className="biz-muted">未调度</span> },
            { k: 'last', t: '最近计算', r: r => ts((p5m.data?.items||[]).find(x=>x.code===r.code)?.lastComputedAt) },
          ]} />
          <Pager page={page} size={10} total={all.length} onChange={setPage} />
        </>}
      </Card>
      {d && <Card flush title="语义维度">
        {d.dims.map(x => <div key={x.k} className="biz-list-item">
          <div className="biz-li-main"><div style={{ fontWeight: 600 }}>{x.k}</div><div className="biz-li-sub">{x.desc}</div></div>
          <div className="biz-li-side"><b style={{ color: '#102a4c', fontSize: 14 }}>{fmtN(x.n, 0)}</b></div>
        </div>)}
      </Card>}
    </div>
    {id && d && <Drawer width={760} title={sel ? `指标 · ${sel.name}` : '指标详情'} onClose={() => open(null)}>
      {!sel ? <Empty text="指标不存在" /> : <>
        <Desc items={[['指标编码', sel.code], ['指标名称', sel.name], ['单位', sel.unit], ['分类', sel.category], ['默认聚合', AGG[sel.agg] || sel.agg],
          ['标准限值', sel.limit ? `${sel.limit} ${sel.unit || ''}` : '无'], ['同义词', sel.synonyms, true],
          ['调度模式', j ? `${j.mode} · ${j.cron}` : '未调度'], ['版本', j?.version], ['发布状态', j ? (j.published ? '已发布' : '草稿') : null],
          ['计算状态', j ? stTag(ST.job, j.status) : null], ['最近计算', j ? fmtT(j.lastRun, true) : null], ['计算耗时', j ? `${fmtN(j.costMs, 0)} ms` : null]]} />
        <h4 style={{ margin: '4px 0 8px' }}>指标试算 <span className="biz-muted" style={{ fontWeight: 400, fontSize: 12 }}>近 7 天 / 日{tr?.unit ? ` · 单位 ${tr.unit}` : ''}</span></h4>
        {q.error ? <div className="biz-alert biz-err">{q.error}</div> : !q.data ? <div className="biz-loading">试算中…</div>
          : !tr || !tr.vals.length ? <Empty text="该指标近 7 天无数据" />
            : <Ch option={line(tr.cats, [{
              name: tr.name || sel.name, data: tr.vals, showSymbol: true, symbolSize: 6, lineStyle: { color: BLUE }, itemStyle: { color: BLUE }, areaStyle: { color: 'rgba(22,119,255,.12)' },
              ...(sel.limit ? { markLine: { symbol: 'none', data: [{ yAxis: sel.limit, name: '限值' }], lineStyle: { color: '#f5222d', type: 'dashed' }, label: { color: '#c81e1e', formatter: `限值 ${sel.limit}` } } } : {}),
            }], { unit: tr.unit })} />}
      </>}
    </Drawer>}
  </>
}

// ================================================================ 数据共享（含审批）
function Share() {
  const { can } = useBiz()
  const canApprove = can('data.share.approve')
  const [qs, setQs] = useQS()
  const status = qs('status') || 'pending'
  const [page, setPage] = useState(1)
  const [apiSel, setApiSel] = useState(null)
  const ov = useLoad(() => get('/share/overview'), [])
  const list = useLoad(() => get('/share/applies', { status: status === 'all' ? '' : status, page, size: 10 }), [status, page])
  const pick = p => { setPage(1); setQs(p) }
  const [id, row, open] = useDeep(list.data?.list, x => get('/share/applies', { id: x, size: 1 }).then(r => r?.list?.[0] || null))
  const [run, busy] = useAct()
  const d = ov.data

  const act = async (r, st) => {
    const ok1 = st === 'approved'
    const v = await askText(`${ok1 ? '通过' : '驳回'}共享申请 · ${r.code}`, {
      placeholder: ok1 ? '审批意见（选填，默认「同意」）' : '驳回原因（选填，默认「不符合共享范围」）', okText: ok1 ? '通过' : '驳回', danger: !ok1,
    })
    if (v == null) return
    const opinion = v || (ok1 ? '同意' : '不符合共享范围')
    const ok = await run(() => patch(`/share/applies/${r.id}`, { status: st, opinion }), `${r.code} ${ok1 ? '已通过' : '已驳回'}`)
    if (ok) { open(null); list.reload(); ov.reload() }
  }
  const ops = (r, sm = true) => r.status !== 'pending' ? null
    : !canApprove ? <span className="biz-muted" title="厂站可查看共享申请，审批由区域及以上执行">仅区域及以上可审批</span>
      : <span style={{ display: 'inline-flex', gap: 4 }}>
        <Btn sm={sm} kind={sm ? 'link' : 'ok'} disabled={busy} onClick={e => { e.stopPropagation(); act(r, 'approved') }}>通过</Btn>
        <Btn sm={sm} kind={sm ? 'link' : 'danger'} disabled={busy} onClick={e => { e.stopPropagation(); act(r, 'rejected') }}>驳回</Btn></span>

  return <>
    {!d ? <Loading st={ov} /> : <div className="biz-stats">
      <S k="API 服务" v={d.kpi.apis} unit="个" sub={`在线 ${d.kpi.online}`} />
      <S k="累计调用" v={big(d.kpi.calls)} unit="次" />
      <S k="调用错误率" v={fmtN(d.kpi.errPct, 2)} unit="%" color={d.kpi.errPct >= 1 ? ORANGE : GREEN} />
      <S k="共享申请" v={d.kpi.applies} unit="单" sub={`通过 ${d.kpi.approved} · 驳回 ${d.kpi.rejected}`} onClick={() => pick({ status: 'all' })} />
      <S k="待审批" v={d.kpi.pending} unit="单" color={d.kpi.pending ? ORANGE : undefined} onClick={() => pick({ status: 'pending' })} />
      <S k="上报任务" v={d.kpi.reports} unit="个" color={d.kpi.reportFailed ? RED : undefined} sub={`失败 ${d.kpi.reportFailed}`} />
    </div>}
    <Card flush title="共享申请审批" ext={<>
      <Seg value={status} onChange={v => pick({ status: v })} options={[['pending', '待审批'], ['approved', '已通过'], ['rejected', '已驳回'], ['all', '全部']]} />
      {!canApprove && <span className="biz-muted">当前角色可查看，仅区域及以上可审批</span>}
    </>}>
      {!list.data ? <Loading st={list} /> : <>
        <Table rows={list.data.list} onRow={open} selected={row?.id} empty="暂无申请" columns={[
          { k: 'code', t: '申请单', r: r => <code>{r.code}</code> }, { k: 'apiName', t: '申请服务', r: r => r.apiName || '--' },
          { k: 'applicant', t: '申请方' }, { k: 'plantName', t: '厂站', r: r => r.plantName || '集团' },
          { k: 'purpose', t: '用途', r: r => <span title={r.purpose}>{r.purpose}</span> }, { k: 'days', t: '期限', num: true, r: r => `${r.days} 天` },
          { k: 'createdAt', t: '申请时间', r: r => ts(r.createdAt) }, { k: 'status', t: '状态', r: r => stTag(ST.apply, r.status) },
          { k: 'op', t: '审批', r: r => ops(r) || <span className="biz-muted" title={r.opinion}>{r.approver || '--'}</span> },
        ]} />
        <Pager page={page} size={10} total={list.data.total} onChange={setPage} />
      </>}
    </Card>
    {d && <>
      <div className="biz-grid2" style={{ margin: '16px 0' }}>
        <Card title="近 14 天调用趋势">{d.trend.length ? <Ch option={dual(d.trend.map(x => x.k), d.trend.map(x => x.n), d.trend.map(x => x.v),
          { barName: '调用量', lineName: '错误数', barUnit: '次', lineUnit: '次', pct: false, lineColor: '#fa8c16' })} /> : <Empty text="暂无调用" />}</Card>
        <Card title="申请状态" ext={<span className="biz-muted">点击扇区筛选</span>}>
          <Ch option={pie(d.applyStatus.map(x => ({ name: ST.apply[x.k]?.[0] || x.k, value: x.n, k: x.k, itemStyle: { color: { pending: '#faad14', approved: '#52c41a', rejected: '#f5222d' }[x.k] } })), ' 单')}
            onClick={p => p.data?.k && pick({ status: p.data.k })} />
        </Card>
      </div>
      <div className="biz-grid3">
        <Card flush title="API 服务目录" ext={<span className="biz-muted">{d.kpi.online}/{d.kpi.apis} 在线</span>}>
          <Table rows={d.apis} onRow={setApiSel} selected={apiSel?.id} empty="暂无服务" columns={[
            { k: 'path', t: '接口', r: r => <span title={`${r.method} ${r.path}`}><Tag c={r.method === 'GET' ? 'green' : 'blue'}>{r.method}</Tag> <code>{r.path}</code></span> },
            { k: 'name', t: '服务名称' }, { k: 'topic', t: '主题' }, { k: 'auth', t: '鉴权' },
            { k: 'calls', t: '调用量', num: true, r: r => <span style={NUM_STYLE}>{big(r.calls)}</span> },
            { k: 'errPct', t: '错误率', num: true, r: r => <span style={{ ...NUM_STYLE, color: r.errPct >= 1 ? ORANGE : GREEN }}>{fmtN(r.errPct, 2)}%</span> },
            { k: 'avgMs', t: '时延', num: true, r: r => <span style={NUM_STYLE}>{`${fmtN(r.avgMs, 0)} ms`}</span> },
            { k: 'status', t: '状态', r: r => r.status === 'online' ? <Tag c="green">在线</Tag> : <Tag c="red">下线</Tag> },
          ]} />
        </Card>
        <div style={col}>
          <Card title="服务调用量 TOP">{(() => {
            const top = [...d.apis].sort((a, b) => b.calls - a.calls).slice(0, 8)
            return top.length ? <Ch h={Math.max(200, top.length * 32 + 40)} option={bar(top.map(x => x.name), [
              { name: '调用量', data: top.map(x => x.calls), itemStyle: { color: '#13c2c2' }, label: { show: true, position: 'right', color: '#4b5b70', fontSize: 11, formatter: p => big(p.value) } },
            ], { horizontal: true, grid: { left: 120, right: 60, top: 6, bottom: 20 } })} /> : <Empty />
          })()}</Card>
          <Card flush title="监管上报任务" ext={<span className="biz-muted">失败 {d.kpi.reportFailed} · 成功 {d.kpi.reportOk}</span>}>
            {d.reports.length ? <div style={scroll(420)}>{d.reports.map(r => <div key={r.id} className="biz-list-item">
              <div className="biz-li-main"><div style={{ fontWeight: 600 }}>{r.name}</div>
                <div className="biz-li-sub">{r.plantName} → {r.target} · {r.cycle}报 · 上次 {ts(r.lastAt)} · 下次 {ts(r.nextAt)}</div></div>
              <div className="biz-li-side">{stTag(ST.report, r.status)}<span>{big(r.records)} 条</span></div>
            </div>)}</div> : <Empty text="暂无上报任务" />}
          </Card>
        </div>
      </div>
    </>}
    {id && <Drawer title={row ? `共享申请 ${row.code}` : '共享申请'} onClose={() => open(null)} footer={row && ops(row, false)}>
      {!row ? <Empty text="申请不存在或不在当前权限范围内" /> : <Desc items={[['申请单', row.code], ['状态', stTag(ST.apply, row.status)],
        ['申请服务', row.apiName], ['申请方', row.applicant], ['厂站', row.plantName || '集团'], ['期限', `${row.days} 天`], ['用途', row.purpose, true],
        ['申请时间', fmtT(row.createdAt, true)], ['审批时间', fmtT(row.decidedAt, true)], ['审批人', row.approver], ['审批意见', row.opinion]]} />}
    </Drawer>}
    {apiSel && <Drawer title={`API 服务 · ${apiSel.name}`} onClose={() => setApiSel(null)}>
      <Desc items={[['编码', apiSel.code], ['服务名称', apiSel.name], ['方法', apiSel.method], ['路径', <code>{apiSel.path}</code>], ['主题', apiSel.topic], ['鉴权', apiSel.auth],
        ['累计调用', fmtN(apiSel.calls, 0)], ['错误率', `${fmtN(apiSel.errPct, 2)}%`], ['平均时延', `${fmtN(apiSel.avgMs, 0)} ms`], ['状态', apiSel.status === 'online' ? '在线' : '下线']]} />
    </Drawer>}
  </>
}

// ================================================================ 数据运维
function Ops() {
  const { can } = useBiz()
  const canFix = can('data.quality.fix')
  const [qs, setQs] = useQS()
  const status = qs('status'), kind = qs('kind')
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [eltBusy, setEltBusy] = useState(false)
  const ov = useLoad(() => get('/ops/overview'), [])
  const list = useLoad(() => get('/ops/jobs', { status, kind, page, size: 10 }), [status, kind, page])
  const eltSt = useLoad(() => biz.get('/data/elt/status').catch(() => null), [])
  const migSt = useLoad(() => biz.get('/data/schema/migrations').catch(() => null), [])
  const rtSt = useLoad(() => biz.get('/data/runtime/health').catch(() => null), [])
  const pick = p => { setPage(1); setQs(p) }
  const d = ov.data
  const iotIdle = d?.iotEnabled === false
  const p5o = useLoad(() => p5('/ops'), [])

  const elt = eltSt.data
  const lr = elt?.latestRun || null
  const wh = elt?.warehouseTables || {}
  const mig = migSt.data
  const rt = rtSt.data

  const triggerElt = async () => {
    if (!canFix || eltBusy) return
    setEltBusy(true)
    try {
      const res = await biz.post('/data/elt/run', { lookbackDays: 35 })
      const stLabel = ELT_ST[res?.status]?.[0] || res?.status || '完成'
      toast.ok(`真实 ELT 汇算${stLabel}：DWD ${fmtN(res?.dwdRows ?? 0, 0)} · DWS ${fmtN(res?.dwsRows ?? 0, 0)} · ADS ${fmtN(res?.adsRows ?? 0, 0)} · 耗时 ${fmtN(res?.durationMs ?? 0, 0)} ms`)
      eltSt.reload()
      ov.reload()
    } catch (e) {
      toast.err(e?.message || '触发真实 ELT 汇算失败')
    } finally {
      setEltBusy(false)
    }
  }

  return <>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10, marginBottom: 12, padding: '8px 12px', border: '1px solid #e5eaf0', borderRadius: 8, background: '#fafcff', fontSize: 12 }}>
      <div style={{ display: 'inline-flex', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
        <span style={{ fontWeight: 600, color: '#1f2d3d' }}>运行态诊断</span>
        <span>Go <code style={NUM_STYLE}>{rt?.goVersion || '--'}</code></span>
        <span>Goroutine <b style={NUM_STYLE}>{rt?.goroutines != null ? fmtN(rt.goroutines, 0) : '--'}</b></span>
        <span>内存 <b style={NUM_STYLE}>{rt?.allocMB != null ? fmtN(rt.allocMB, 1) : '--'} / {rt?.sysMB != null ? fmtN(rt.sysMB, 1) : '--'}</b> MB</span>
        <span>DB 连接池 <b style={NUM_STYLE}>{rt?.db?.inUse != null ? fmtN(rt.db.inUse, 0) : '--'} / {rt?.db?.openConns != null ? fmtN(rt.db.openConns, 0) : '--'}</b></span>
        <span>缓存 <Tag c={rt?.cacheMode ? 'blue' : 'gray'}>{rt?.cacheMode || '待接入'}</Tag></span>
        <span>模式版本 <code style={NUM_STYLE}>{rt?.schemaVersion || mig?.latestVersion || '--'}</code></span>
      </div>
      <Btn sm icon="refresh" onClick={rtSt.reload}>刷新诊断</Btn>
    </div>

    <Card title="真实数仓 ELT 汇算与物理数仓表监控" style={{ marginBottom: 16 }} ext={<>
      <Btn sm icon="refresh" onClick={eltSt.reload}>刷新状态</Btn>
      {canFix ? (
        <Btn sm kind="pri" icon="play" loading={eltBusy} disabled={eltBusy} onClick={triggerElt}>
          立即触发真实 ELT 汇算
        </Btn>
      ) : (
        <span className="biz-muted" style={{ fontSize: 12 }}>仅授权角色可触发 ELT</span>
      )}
    </>}>
      {!elt ? (
        <div className="biz-muted" style={{ fontSize: 13 }}>暂未获取到 ELT 运行状态（后端接口未就绪或当前不可达）</div>
      ) : <>
        <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 10, marginBottom: 12, padding: '8px 12px', borderRadius: 6, background: '#f8fafc', border: '1px solid #eef2f6', fontSize: 12 }}>
          <span>调度周期：<b style={NUM_STYLE}>{elt.intervalMin != null ? `${elt.intervalMin} 分钟` : '--'}</b></span>
          <span title={elt.lockKey || ''}>分布式锁：<Tag c={elt.locked ? 'orange' : 'green'} dot>{elt.locked ? '运行中（已加锁）' : '空闲'}</Tag></span>
          {lr ? <>
            <span>最近流水：<code style={NUM_STYLE}>{lr.runId || '--'}</code></span>
            <span>{stTag(ELT_ST, lr.status)}</span>
            <span>触发：<b>{lr.triggerMode || lr.trigger || '--'}</b></span>
            <span>耗时：<b style={NUM_STYLE}>{lr.durationMs != null ? `${fmtN(lr.durationMs, 0)} ms` : '--'}</b></span>
            <span>DWD/DWS/ADS：<b style={NUM_STYLE}>{fmtN(lr.dwdRows ?? 0, 0)} / {fmtN(lr.dwsRows ?? 0, 0)} / {fmtN(lr.adsRows ?? 0, 0)}</b></span>
            <span>规则/问题：<b style={NUM_STYLE}>{fmtN(lr.rulesEvaluated ?? 0, 0)} / {fmtN(lr.issuesFound ?? 0, 0)}</b></span>
            <span className="biz-muted">开始于 {fmtT(lr.startedAt, true)}</span>
          </> : <span className="biz-muted">尚无 ELT 执行流水记录</span>}
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(175px, 1fr))', gap: 10 }}>
          {WH_TABLES.map(([layer, tbl, label]) => (
            <div key={tbl} style={{ border: '1px solid #e5eaf0', borderRadius: 6, padding: '8px 10px', background: '#fff' }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4 }}>
                <span style={{ display: 'inline-block', padding: '0 6px', lineHeight: '18px', borderRadius: 4, fontSize: 11, color: '#fff', background: LAYER_COLOR[layer] || '#64748b' }}>{layer}</span>
                <b style={{ ...NUM_STYLE, fontSize: 15, color: '#102a4c' }}>{wh[tbl] != null ? fmtN(wh[tbl], 0) : '--'}</b>
              </div>
              <div style={{ fontSize: 12, fontWeight: 600, color: '#334155' }}>{label}</div>
              <div className="biz-muted" style={{ fontSize: 11, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={tbl}><code>{tbl}</code></div>
            </div>
          ))}
        </div>
      </>}
    </Card>

    <Card flush title="版本化 SQL 迁移台账（sw_schema_migrations）" style={{ marginBottom: 16 }} ext={<>
      {mig && <>
        <Tag c="blue">{mig.dialect || '--'}</Tag>
        <span className="biz-muted" style={{ fontSize: 12 }}>
          最新 <code style={NUM_STYLE}>{mig.latestVersion || '--'}</code> · 已应用 <b style={{ ...NUM_STYLE, color: GREEN }}>{fmtN(mig.appliedCount ?? 0, 0)}</b> · 待应用 <b style={{ ...NUM_STYLE, color: (mig.pendingCount || 0) > 0 ? ORANGE : '#64748b' }}>{fmtN(mig.pendingCount ?? 0, 0)}</b>
        </span>
      </>}
      <Btn sm icon="refresh" onClick={migSt.reload}>刷新台账</Btn>
    </>}>
      {!mig ? (
        <Empty text="暂未获取到版本化 SQL 迁移台账" />
      ) : (
        <Table rows={mig.items || []} rowKey="version" maxH={260} empty="暂无 SQL 迁移记录" columns={[
          { k: 'version', t: '版本号', r: r => <code style={NUM_STYLE}>{r.version || '--'}</code> },
          { k: 'name', t: '名称', r: r => r.name || '--' },
          { k: 'checksumOk', t: '校验和状态', r: r => !r.applied ? <Tag c="orange">待应用</Tag> : r.checksumOk !== false ? <Tag c="green" title={r.checksum || ''}>通过</Tag> : <Tag c="red" title={r.checksum || ''}>异常</Tag> },
          { k: 'durationMs', t: '耗时(ms)', num: true, r: r => <span style={NUM_STYLE}>{r.applied ? fmtN(r.durationMs ?? 0, 0) : '--'}</span> },
          { k: 'appliedAt', t: '应用时间', r: r => <span style={NUM_STYLE}>{r.appliedAt ? fmtT(r.appliedAt, true) : '--'}</span> },
        ]} />
      )}
    </Card>

    {!d ? <Loading st={ov} /> : <>
      {iotIdle && <div style={{ margin: '0 0 12px', padding: '8px 12px', border: '1px solid rgba(56,189,248,.25)', borderRadius: 6, background: 'rgba(56,189,248,.07)', color: '#58718a', fontSize: 13 }}>{d.iotModeNote || '当前为轻量演示模式（未启用 iot 实时链路），在线率展示待机状态，非设备故障'}</div>}
      {p5o.data && <Card title="多中心监管上报任务与回执" ext={<span className="biz-muted">成功 {p5o.data.stats.success} · 失败 {p5o.data.stats.failed} · 迟报 {p5o.data.stats.late} · {p5o.data.caliber}</span>}><Table rows={p5o.data.items || []} maxH={260} rowKey={r => r.plantId + '-' + r.center + '-' + r.name + '-' + r.at} empty="当前范围暂无演示上报任务" columns={[{ k: 'center', t: '监管中心' }, { k: 'name', t: '任务' }, { k: 'plantName', t: '厂站' }, { k: 'period', t: '周期' }, { k: 'at', t: '时间', r: r => ts(r.at) }, { k: 'status', t: '结果', r: r => r.status === 'success' ? '成功' : '失败' }, { k: 'delay', t: '迟报', r: r => r.delay ? '是' : '否' }]} /><div className="biz-muted">{p5o.data.note || '演示口径，非考核'} · 不会真实调用外部监管中心。</div></Card>}
      <div className="biz-stats">
        <S k="物联网设备" v={fmtN(d.kpi.devices, 0)} unit="台" sub={iotIdle ? '链路待机' : `在线 ${d.kpi.online}`} />
        <S k="物联网在线率" v={iotIdle ? '待机' : fmtN(d.kpi.onlineRate, 2)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.kpi.onlineRate)} sub={iotIdle ? '实时链路未启用' : `在线 ${d.kpi.online} / ${d.kpi.devices}`} />
        <S k="今日有效率" v={fmtN(d.kpi.runRate, 2)} unit="%" sub={d.kpi.received != null ? `有效 ${fmtN(d.kpi.valid, 0)} / 实收 ${fmtN(d.kpi.received, 0)}` : `运行 ${d.kpi.running} · 故障 ${d.kpi.fault}`} />
        <S k="采集链路" v={d.kpi.links} unit="条" sub={`延迟 ${d.kpi.linkDelay} · 离线 ${d.kpi.linkOffline}`} />
        <S k="链路在线率" v={iotIdle ? '待机' : fmtN(d.kpi.linkRate, 2)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.kpi.linkRate)} />
        <S k="24h 任务" v={d.kpi.jobs} unit="次" color={d.kpi.jobFailed ? ORANGE : undefined} sub={`失败 ${d.kpi.jobFailed} · 运行中 ${d.kpi.jobRunning}`}
          onClick={() => pick({ status: status === 'failed' ? '' : 'failed' })} />
      </div>
      {d.caliber && <div className="biz-muted" style={{ margin: '-4px 0 12px', fontSize: 12 }}>{d.caliber}</div>}
      <Card title="物联网设备在线率（按板块）" style={{ marginBottom: 16 }}>
        {d.deviceTypes.length ? <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 12 }}>{d.deviceTypes.map(x => <div key={x.k} style={{ border: '1px solid #e5eaf0', borderRadius: 6, padding: '10px 12px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between' }}><span>{x.k}</span><b style={{ ...NUM_STYLE, color: iotIdle ? '#64748b' : rateColor(x.rate) }}>{iotIdle ? '待机' : `${fmtN(x.rate, 2)}%`}</b></div>
          <Bar rate={x.rate} color={iotIdle ? '#94a3b8' : undefined} />
          <div className="biz-muted" style={{ fontSize: 12 }}>设备 {x.n} · 在线 {x.online} · 运行 {x.running} · 故障 <span style={{ color: x.fault ? RED : undefined }}>{x.fault}</span></div>
        </div>)}</div> : <Empty text="暂无设备" />}
      </Card>
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="采集链路监控" ext={<span className="biz-muted">在线 {d.kpi.linkOnline}/{d.kpi.links}</span>}>
          {d.links.length ? <>
            <Ch h={190} option={bar(d.links.map(x => x.k), [
              { name: '链路数', data: d.links.map(x => x.n), itemStyle: { color: BLUE } },
              { name: '在线', data: d.links.map(x => x.v), itemStyle: { color: '#52c41a' } },
            ])} />
            {d.links.map(x => <RateRow key={x.k} name={x.k} rate={x.rate} extra={`${fmtN(x.v, 0)}/${x.n}`} idle={iotIdle} />)}
          </> : <Empty text="暂无采集链路" />}
        </Card>
        <Card title="物联网设备状态">{d.deviceStatus.length ? <Ch h={320} option={pie(d.deviceStatus.map(x => ({ name: DEV_STATUS[x.k] || x.k, value: x.n, itemStyle: { color: DEV_COLOR[x.k] } })), ' 台')} /> : <Empty text="暂无设备" />}</Card>
      </div>
    </>}
    <div className="biz-grid3">
      <div style={col}>
        <Card flush title="任务日志" ext={<>
          <Seg value={status} onChange={v => pick({ status: v })} options={[['', '全部'], ['failed', '失败'], ['running', '运行中'], ['success', '成功']]} />
          <Select value={kind} onChange={v => pick({ kind: v })} all="全部类型" options={JOB_KINDS} />
        </>}>
          {!list.data ? <Loading st={list} /> : <>
            <Table rows={list.data.list} onRow={setSel} selected={sel?.id} empty="暂无任务" columns={[
              { k: 'startAt', t: '开始时间', r: r => <span style={NUM_STYLE}>{ts(r.startAt)}</span> }, { k: 'name', t: '任务' }, { k: 'kind', t: '类型' },
              { k: 'plantName', t: '范围', r: r => r.plantName || '--' }, { k: 'seconds', t: '耗时', num: true, r: r => <span style={NUM_STYLE}>{sec(r.seconds)}</span> },
              { k: 'rows', t: '处理量', num: true, r: r => <span style={NUM_STYLE}>{big(r.rows)}</span> }, { k: 'status', t: '状态', r: r => stTag(ST.job, r.status) },
              { k: 'msg', t: '说明', r: r => <span className="biz-muted" title={r.msg}>{r.msg || '--'}</span> },
            ]} />
            <Pager page={page} size={10} total={list.data.total} onChange={setPage} />
          </>}
        </Card>
        {d && <Card title="24h 任务类型（总数 / 失败）" ext={<span className="biz-muted">点击柱子筛选类型</span>}>
          <Ch h={240} option={bar(d.jobKinds.map(x => x.k), [
            { name: '执行次数', data: d.jobKinds.map(x => x.n), itemStyle: { color: '#13c2c2' } },
            { name: '失败', data: d.jobKinds.map(x => x.v), itemStyle: { color: '#f5222d' } },
          ])} onClick={p => p.name && pick({ kind: kind === p.name ? '' : p.name })} />
        </Card>}
      </div>
      {d && <div style={col}>
        <Card title="厂站物联网在线率（低 → 高）">
          {d.devicePlants.length ? <div style={scroll(360)}>{d.devicePlants.map(p => <RateRow key={p.k} name={p.k} rate={p.rate} extra={`${p.n}台`} idle={iotIdle} />)}</div> : <Empty text="暂无厂站" />}
        </Card>
        <Card flush title="数据备份" ext={d.kpi.backupVisible && <span className="biz-muted">近 30 次成功率 {fmtN(d.kpi.backupRate, 1)}% · {fmtN(d.kpi.backupGb, 1)} GB</span>}>
          {!d.kpi.backupVisible ? <Empty text="数据备份为平台级运维信息，仅集团视角可见" />
            : d.backups.length ? d.backups.slice(0, 8).map(b => <div key={b.id} className="biz-list-item">
              <div className="biz-li-main"><div style={{ fontWeight: 600 }}>{b.name}</div><div className="biz-li-sub">{b.kind} · {b.target} · {ts(b.at)} · 保留 {b.keepDays} 天</div></div>
              <div className="biz-li-side"><b style={{ color: b.status === 'success' ? GREEN : RED }}>{fmtN(b.sizeGb, 1)} GB</b><span>{b.status === 'success' ? `成功 · ${sec(b.seconds)}` : '失败'}</span></div>
            </div>) : <Empty text="暂无备份记录" />}
        </Card>
      </div>}
    </div>
    {sel && <Drawer title={`任务 · ${sel.name}`} onClose={() => setSel(null)}>
      <Desc items={[['任务', sel.name, true], ['类型', sel.kind], ['范围', sel.plantName], ['状态', stTag(ST.job, sel.status)], ['开始时间', fmtT(sel.startAt, true)],
        ['耗时', sec(sel.seconds)], ['处理量', fmtN(sel.rows, 0)], ['说明', sel.msg, true]]} />
    </Drawer>}
  </>
}
