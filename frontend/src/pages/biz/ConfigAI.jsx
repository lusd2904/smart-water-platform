// T22-4 基础配置 › AI 三页（浅色业务端）：AI 模型与知识 / AI 智能报表 / AI 页面生成
// 来源：原驾驶舱 AI 中枢 pages/ai 下 Models.jsx、Report.jsx、PageGen.jsx，按业务端列表 + 详情抽屉重组，功能不减
// 报表与页面读写接口统一走 /api/biz/config/ai/* 代理（ext_biz_audit_fix.go）：按 PlantIDs 与组织归属隔离，写操作校验 config.edit 并记录 biz_audit_logs
// 纯函数（口径描述、时间范围、限值映射、CSV 导出、引擎名称）复用 pages/ai/common；图表、表格、组件全部改浅色
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api'
import { Chart } from '../../components/ui'
import { aiApi } from '../ai/api'
import { CHART_LABEL, dslRows, exportCSV, focusKey, limitMap, rangeText, tm, useEngine, valueCols } from '../ai/common'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Empty, Table, Drawer, Input, toast, fmtN, light, BizIcon } from './kit'

const GREEN = '#16a34a', RED = '#dc2626', ORANGE = '#d97706', BLUE = '#1677ff'
const ellip = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 }
const AL = { color: '#5b6b80', fontSize: 11 }

function GovernanceNotice() {
  const { can } = useBiz()
  return <div className="biz-alert biz-warn">驾驶舱指标与页面默认只读；AI 报表与页面写操作仅向白名单权限（config.edit）开放（{can('config.edit') ? '当前账号可维护 AI 配置' : '当前账号只读'}），由服务端校验 PlantIDs 与归属并记录安全审计。</div>
}

// ---------------------------------------------------------------- 标准编号识别 & 文件导出
// 识别 GB / GB/T / CJJ / CJ / SL / ISO / DB32 等行业国标、行标、地标编号（前缀后须跟编号，DB32 等地标可单独识别）
const STD_RE = /(^|[^A-Za-z0-9])(DB\d{2}(?:\/T)?(?:\s?\d[\d.\-–—:]*)?|(?:GB(?:\/T)?|GBJ|CJJ(?:\/T)?|CJ(?:\/T)?|SL(?:\/T)?|ISO|IEC|HJ(?:\/T)?|DL(?:\/T)?|JGJ(?:\/T)?|CECS|AQ(?:\/T)?|WS(?:\/T)?|HG(?:\/T)?)\s?\d[\d.\-–—:]*)/g
const trimStd = t => t.replace(/[.\-–—:]+$/, '')
// 返回 [{ text, std }] 片段序列，std=true 表示标准编号
function splitStd(text) {
  const str = String(text ?? ''), out = []
  let last = 0
  for (const m of str.matchAll(STD_RE)) {
    const code = trimStd(m[2]), start = m.index + m[1].length
    if (start > last) out.push({ text: str.slice(last, start) })
    out.push({ text: code, std: true })
    last = start + code.length
    STD_RE.lastIndex = last
  }
  if (last < str.length) out.push({ text: str.slice(last) })
  return out
}
const findStds = (...texts) => [...new Set(texts.flatMap(t => splitStd(t).filter(x => x.std).map(x => x.text.replace(/\s+/g, ' '))))]
const stdPill = { display: 'inline-block', padding: '0 7px', margin: '0 1px', fontSize: 12, lineHeight: '18px', borderRadius: 9, background: '#e8f1ff', border: '1px solid #b7d4ff', color: BLUE, fontWeight: 600, whiteSpace: 'nowrap' }
// 文本中的标准编号自动标蓝胶囊
function StdText({ text }) {
  return <>{splitStd(text).map((x, i) => x.std ? <span key={i} style={stdPill} title="行业国标 / 行标 / 地标编号">{x.text}</span> : <React.Fragment key={i}>{x.text}</React.Fragment>)}</>
}
const fileSafe = n => String(n || '未命名').replace(/[\\/:*?"<>|\s]+/g, '_').slice(0, 60)
function downloadBlob(blob, name) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob); a.download = name; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}
// CSV 单元格：转义 + 防公式注入
const csvCell = v => {
  let t = v == null ? '' : String(v)
  if (/^[=+\-@]/.test(t)) t = "'" + t
  return /[",\n\r]/.test(t) ? `"${t.replace(/"/g, '""')}"` : t
}
function exportModelsCSV(list) {
  const head = ['编号', '模型名称', '板块(一级导航)', '二级导航', '类型', '核心算法', '输入数据', '输出结果', '应用场景', '建设阶段', '上线状态', '准确率']
  const lines = [head.join(',')]
  list.forEach(m => lines.push([m.code, m.name, m.nav1, m.nav2, m.type, m.algorithm, m.inputs, m.outputs, m.scene, m.phase, MST[m.status]?.[0] || m.status,
    m.accuracy > 0 ? (m.accuracy * 100).toFixed(1) + '%' : '待评估'].map(csvCell).join(',')))
  downloadBlob(new Blob(['\ufeff' + lines.join('\n')], { type: 'text/csv;charset=utf-8' }), `AI模型清单_${new Date().toISOString().slice(0, 10)}.csv`)
  toast.ok(`已导出 ${list.length} 个模型`)
}

// ---------------------------------------------------------------- 公共小组件
function S({ k, v, unit, color, sub, onClick }) {
  return <div className={'biz-stat' + (onClick ? ' biz-click' : '')} onClick={onClick}>
    <div className="biz-stat-k">{k}</div>
    <div className="biz-stat-v" style={color ? { color } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {sub && <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{sub}</div>}
  </div>
}
function Desc({ items }) {
  return <dl className="biz-desc">{items.map(([k, v, full]) => <div key={k} className={full ? 'biz-full' : undefined}><dt>{k}</dt><dd>{v == null || v === '' ? '--' : v}</dd></div>)}</dl>
}
function Chips({ value, onChange, options }) {
  return <span style={{ display: 'inline-flex', flexWrap: 'wrap', gap: 4 }}>{options.map(([v, t]) =>
    <Btn key={v} sm kind={value === v ? 'pri' : undefined} onClick={() => onChange(v)}>{t}</Btn>)}</span>
}
function FRow({ label, children }) {
  return <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}><span className="biz-muted" style={{ width: 64, flex: 'none' }}>{label}</span>{children}</div>
}
function Bar({ rate, color = BLUE }) {
  return <div style={{ flex: 1, height: 8, background: '#eef2f7', borderRadius: 4, overflow: 'hidden' }}>
    <i style={{ display: 'block', height: '100%', width: `${Math.max(0, Math.min(100, rate || 0))}%`, background: color }} /></div>
}
function Ch({ option, h = 280, onClick }) {
  return <div className="biz-chart" style={{ height: h }}><Chart option={option} onClick={onClick} /></div>
}
// 对外模型名称 + 是否接入大模型（未接入时规则兜底）
function Engine({ suffix }) {
  const e = useEngine()
  return <span title={e.llm ? '大模型在线' : '大模型未接入，当前由规则引擎兜底，功能完整可演示'}
    style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, fontWeight: 400, color: '#4b5b70', marginLeft: 10, verticalAlign: 'middle' }}>
    <i style={{ width: 7, height: 7, borderRadius: '50%', background: e.llm ? GREEN : ORANGE }} />{e.name}{suffix ? ` · ${suffix}` : ''}
    {!e.llm && <Tag c="orange">规则兜底</Tag>}</span>
}
// 置信度条（0-1）
function Conf({ v, label = '置信度' }) {
  const pct = Math.round((v || 0) * 100)
  const c = pct >= 90 ? GREEN : pct >= 75 ? BLUE : pct >= 60 ? ORANGE : '#ea580c'
  return <div style={{ display: 'flex', alignItems: 'center', gap: 10, fontSize: 13, margin: '10px 0' }}>
    <span className="biz-muted" style={{ width: 84, flex: 'none' }}>{label}</span><Bar rate={pct} color={c} />
    <b style={{ color: c, width: 44, textAlign: 'right' }}>{pct}%</b></div>
}
// 本页 AI 能力：按 nav2 过滤 AI 中枢模型
function PageAbility({ nav2 }) {
  const st = useLoad(() => api.aiModels({ nav1: 'AI中枢' }), [])
  const list = (st.data || []).filter(m => m.nav2 === nav2)
  if (!list.length) return null
  return <span className="biz-muted" title={list.map(m => `${m.code} ${m.name}（${m.algorithm}）`).join('\n')}>本页 AI 能力：{list.map(m => m.name).join('、')}</span>
}
// 查询口径（业务中文描述）
function DslView({ q, defs, plants, scopeCount }) {
  return <Desc items={dslRows(q, defs, plants, scopeCount).map(([k, v]) => [k, v, true])} />
}
const numFmt = v => fmtN(v, v > 100 ? 0 : 3)
function ResultTable({ result, limits = {} }) {
  if (!result) return null
  const rows = (result.rows || []).map((r, i) => ({ ...r, _k: i }))
  return <Table rowKey="_k" rows={rows} empty="暂无数据" columns={(result.columns || []).map(c => ({
    k: c.key, t: c.unit ? `${c.name}(${c.unit})` : c.name, num: c.key !== 'dim',
    r: c.key === 'dim' ? r => r.dim : r => { const v = r[c.key], lim = limits[c.key]; return <span className={lim && v > lim ? 'biz-over' : ''}>{numFmt(v)}</span> },
  }))} />
}
function Kpis({ result }) {
  const row = result?.rows?.[0] || {}
  return <div className="biz-stats" style={{ marginBottom: 0 }}>{valueCols(result).map(c => <Stat key={c.key} k={c.name} v={numFmt(row[c.key])} unit={c.unit} />)}</div>
}

// 指标 DSL 结果 → 浅色图表（同 ai/common chartOption 的口径：line 趋势 / rank 排名 / bar 对比）
function chartOpt(result, limits = {}, typeOverride) {
  if (!result?.rows?.length) return null
  const q = result.query || {}, type = typeOverride || q.chart || 'kpi'
  const cols = valueCols(result), fk = focusKey(result)
  if (type === 'line') {
    const rows = [...result.rows].sort((a, b) => String(a.dim).localeCompare(String(b.dim)))
    const show = fk === 'kwh_t' ? cols.filter(c => c.key === 'kwh_t') : cols
    const units = [...new Set(show.map(c => c.unit))]
    return light({
      grid: { left: 60, right: units.length > 1 ? 60 : 24, top: 36, bottom: 30 },
      xAxis: { type: 'category', boundaryGap: false, axisLabel: AL, data: rows.map(r => q.granularity === 'hour' ? String(r.dim).slice(11) : String(r.dim).slice(5)) },
      yAxis: units.map((u, i) => ({ type: 'value', name: u, scale: true, axisLabel: AL, ...(i ? { splitLine: { show: false } } : {}) })),
      series: show.map((c, i) => ({
        name: c.name, type: 'line', smooth: true, symbolSize: 6, yAxisIndex: units.indexOf(c.unit), data: rows.map(r => r[c.key]),
        ...(i === 0 ? {
          areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(22,119,255,.18)' }, { offset: 1, color: 'rgba(22,119,255,0)' }] } },
          markPoint: { symbolSize: 40, label: { fontSize: 10, color: '#fff' }, data: [{ type: 'max', name: '峰值' }, { type: 'min', name: '谷值' }] },
        } : {}),
        ...(limits[c.key] ? { markLine: { symbol: 'none', lineStyle: { color: '#f5222d', type: 'dashed' }, label: { color: '#c81e1e', formatter: `限值 ${limits[c.key]}` }, data: [{ yAxis: limits[c.key] }] } } : {}),
      })),
    })
  }
  if (type === 'rank') {
    const col = cols.find(c => c.key === fk)
    const rows = [...result.rows].filter(r => r[fk] != null).sort((a, b) => q.order && !q.order.desc && q.order.by === fk ? a[fk] - b[fk] : b[fk] - a[fk])
    return light({
      grid: { left: 96, right: 96, top: 10, bottom: 10 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, backgroundColor: '#fff', borderColor: '#e5eaf0', textStyle: { color: '#1f2d3d' } },
      xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: rows.map(r => r.dim), axisTick: { show: false }, axisLabel: { color: '#1f2d3d', fontSize: 12 } },
      series: [{
        type: 'bar', barWidth: 14, name: col?.name, showBackground: true, backgroundStyle: { color: '#f2f5f9', borderRadius: [0, 7, 7, 0] },
        data: rows.map((r, i) => ({ value: r[fk], itemStyle: { color: i === 0 ? '#fa8c16' : BLUE, borderRadius: [0, 7, 7, 0] } })),
        label: { show: true, position: 'right', color: '#4b5b70', formatter: p => fmtN(p.value, p.value > 100 ? 0 : 3) + ' ' + (col?.unit || '') },
      }],
    })
  }
  if (type === 'bar' || type === 'table') {
    const rows = result.rows
    const units = [...new Set(cols.map(c => c.unit))], leftUnit = units[0]
    return light({
      grid: { left: 64, right: units.length > 1 ? 64 : 20, top: 36, bottom: 30 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, backgroundColor: '#fff', borderColor: '#e5eaf0', textStyle: { color: '#1f2d3d' } },
      xAxis: { type: 'category', data: rows.map(r => r.dim), axisLabel: AL },
      yAxis: [{ type: 'value', name: leftUnit, axisLabel: AL }, ...(units.length > 1 ? [{ type: 'value', name: units.slice(1).join('/'), axisLabel: AL, splitLine: { show: false } }] : [])],
      series: cols.map(c => c.unit === leftUnit
        ? { name: c.name, type: 'bar', barMaxWidth: 18, data: rows.map(r => r[c.key]), itemStyle: { borderRadius: [3, 3, 0, 0] } }
        : { name: c.name, type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 7, data: rows.map(r => r[c.key]) }),
    })
  }
  return null
}

// ================================================================ AI 模型与知识
const MST = { online: ['已上线', 'green'], training: ['训练中', 'orange'], planned: ['规划中', 'gray'] }
const MST_COLOR = { online: '#52c41a', training: '#faad14', planned: '#94a3b8' }
const mTag = s => <Tag c={MST[s]?.[1] || 'gray'}>{MST[s]?.[0] || s}</Tag>
const ORDER1 = ['驾驶舱', '污水厂', '排水', 'AI中枢', '供水', '水利']
const KB_CAT = { 规程: 'blue', 手册: 'green', 预案: 'red', 标准: 'orange', 案例: 'purple' }

export function AIModels() {
  const [qs, setQs] = useQS()
  const view = qs('view') || 'card'
  const st = useLoad(() => api.aiModels(), [])
  const kbAllSt = useLoad(() => aiApi.knowledge(), [])
  const [nav1, setNav1] = useState('')
  const [nav2, setNav2] = useState('')
  const [status, setStatus] = useState('')
  const [phase, setPhase] = useState('')
  const [kw, setKw] = useState('')
  const [kbCat, setKbCat] = useState('')
  const [kb, setKb] = useState(null)
  const [kbOpen, setKbOpen] = useState(null)
  const all = st.data || []
  const kbAll = kbAllSt.data?.list || []

  // 知识库检索：250ms 防抖
  useEffect(() => {
    if (view !== 'kb') return
    const t = setTimeout(() => aiApi.knowledge({ q: kw || undefined, category: kbCat || undefined }).then(r => setKb(r.list || [])).catch(() => setKb([])), 250)
    return () => clearTimeout(t)
  }, [view, kw, kbCat])

  const nav1s = useMemo(() => [...new Set(all.map(m => m.nav1))].sort((a, b) => ORDER1.indexOf(a) - ORDER1.indexOf(b)), [all])
  const nav2s = useMemo(() => [...new Set(all.filter(m => !nav1 || m.nav1 === nav1).map(m => m.nav2))], [all, nav1])
  const phases = useMemo(() => [...new Set(all.map(m => m.phase))].sort(), [all])
  const list = all.filter(m => (!nav1 || m.nav1 === nav1) && (!nav2 || m.nav2 === nav2) && (!status || m.status === status) && (!phase || m.phase === phase)
    && (!kw || [m.name, m.code, m.algorithm, m.scene, m.type].join(' ').includes(kw)))
  const cnt = s => all.filter(m => m.status === s).length
  const [stdOnly, setStdOnly] = useState(false)
  const filtered = !!(nav1 || nav2 || status || phase || kw)
  const resetFilter = () => { setNav1(''); setNav2(''); setStatus(''); setPhase(''); setKw('') }
  const evaluated = all.filter(m => m.accuracy > 0)
  const avgAcc = evaluated.length ? evaluated.reduce((a, m) => a + m.accuracy, 0) / evaluated.length : 0
  const pickNav1 = v => { setNav1(v); setNav2('') }

  const kbShown = useMemo(() => (kb && stdOnly ? kb.filter(k => findStds(k.title, k.content, k.tags, k.source).length) : kb), [kb, stdOnly])

  const id = qs('id')
  const cur = id ? all.find(m => String(m.id) === id || m.code === id) : null
  const open = m => setQs({ id: m ? m.id : '' })

  const barOpt = useMemo(() => light({
    grid: { left: 70, right: 20, top: 30, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, backgroundColor: '#fff', borderColor: '#e5eaf0', textStyle: { color: '#1f2d3d' } },
    xAxis: { type: 'value', minInterval: 1, axisLabel: AL }, yAxis: { type: 'category', inverse: true, data: nav1s, axisLabel: { ...AL, fontSize: 12 } },
    series: ['online', 'training', 'planned'].map(s => ({ name: MST[s][0], type: 'bar', stack: 'a', barWidth: 12, color: MST_COLOR[s], data: nav1s.map(n => all.filter(m => m.nav1 === n && m.status === s).length) })),
  }), [all, nav1s])
  const pieOpt = useMemo(() => light({
    tooltip: { trigger: 'item', backgroundColor: '#fff', borderColor: '#e5eaf0', textStyle: { color: '#1f2d3d' } },
    legend: { orient: 'vertical', right: 16, top: 'middle', itemWidth: 10, itemHeight: 8, textStyle: { color: '#4b5b70' } },
    color: ['#1677ff', '#13c2c2', '#722ed1', '#94a3b8', '#fa8c16'],
    series: [{ type: 'pie', radius: ['48%', '72%'], center: ['36%', '52%'], label: { show: false }, itemStyle: { borderColor: '#fff', borderWidth: 2 },
      data: phases.map(p => ({ name: p, value: all.filter(m => m.phase === p).length })) }],
  }), [all, phases])

  return <>
    <GovernanceNotice />
    <div className="biz-alert">知识依据按知识库文档记录展示版本与出处；模型目录展示算法、输入输出和应用场景，详情中的知识文档来源与版本以原文元数据为准。</div>
    <div className="biz-bar"><b style={{ color: '#102a4c' }}>模型仓总览</b><Engine /><div className="biz-sp" /></div>
    <div className="biz-stats">
      <S k="模型总数" v={all.length} unit="个" onClick={() => { pickNav1(''); setStatus(''); setPhase('') }} />
      <S k="已上线" v={cnt('online')} unit="个" color={GREEN} onClick={() => setStatus(status === 'online' ? '' : 'online')} />
      <S k="训练中 / 规划中" v={`${cnt('training')} / ${cnt('planned')}`} />
      <S k="已评估模型平均准确率" v={fmtN(avgAcc * 100, 1)} unit="%" color={BLUE} />
      <S k="知识库文档" v={kbAll.length} unit="篇" sub="规程·手册·预案·标准·案例" onClick={() => setQs({ view: 'kb' })} />
      <S k="对外模型名称" v={<span style={{ fontSize: 18 }}>苏水智脑</span>} sub="水务大模型（私有化）" />
    </div>
    <div className="biz-grid2" style={{ marginBottom: 16 }}>
      <Card title="按业务域分布" ext={<span className="biz-muted">点击柱子筛选业务域</span>}>
        {!st.data ? <Loading st={st} /> : <Ch h={Math.max(220, nav1s.length * 34 + 60)} option={barOpt} onClick={p => p.name && pickNav1(nav1 === p.name ? '' : p.name)} />}</Card>
      <Card title="按建设阶段" ext={<span className="biz-muted">点击扇区筛选阶段</span>}>
        {!st.data ? <Loading st={st} /> : <Ch h={Math.max(220, nav1s.length * 34 + 60)} option={pieOpt} onClick={p => p.name && setPhase(phase === p.name ? '' : p.name)} />}</Card>
    </div>
    <Card flush title={view === 'kb' ? '水务行业知识库' : 'AI 模型目录'} ext={<>
      <span className="biz-muted">{view === 'kb' ? `检索结果 ${kbShown?.length ?? 0} 篇` : `筛选结果 ${list.length} 个`}</span>
      {view !== 'kb' && <Btn sm disabled={!list.length} onClick={() => exportModelsCSV(list)}>导出模型清单 CSV</Btn>}
      <Chips value={view} onChange={v => setQs({ view: v === 'card' ? '' : v })} options={[['card', '模型卡片'], ['table', '模型表格'], ['kb', '知识库']]} />
    </>}>
      {view === 'kb' ? <KB list={kbShown} stdOnly={stdOnly} setStdOnly={setStdOnly} cat={kbCat} setCat={setKbCat} kw={kw} setKw={setKw} onOpen={setKbOpen} /> : <>
        <div style={{ padding: '12px 16px', borderBottom: '1px solid #eef2f6', display: 'flex', flexDirection: 'column', gap: 8 }}>
          <FRow label="一级导航"><Chips value={nav1} onChange={pickNav1} options={[['', '全部'], ...nav1s.map(n => [n, `${n} ${all.filter(m => m.nav1 === n).length}`])]} /></FRow>
          <FRow label="二级导航"><Chips value={nav2} onChange={setNav2} options={[['', '全部'], ...nav2s.map(n => [n, n])]} /></FRow>
          <FRow label="状态"><Chips value={status} onChange={setStatus} options={[['', `全部 ${all.length}`], ...Object.entries(MST).map(([k, v]) => [k, `${v[0]} ${cnt(k)}`])]} />
            <span className="biz-muted" style={{ marginLeft: 16 }}>阶段</span><Chips value={phase} onChange={setPhase} options={[['', '全部'], ...phases.map(p => [p, p])]} />
            <span style={{ flex: 1 }} />{filtered && <Btn sm kind="link" onClick={resetFilter}>重置筛选</Btn>}<Input value={kw} onChange={setKw} placeholder="搜索模型名称 / 算法 / 场景" style={{ width: 240 }} /></FRow>
        </div>
        {!st.data ? <Loading st={st} /> : !list.length ? <Empty text="没有符合条件的模型" />
          : view === 'card' ? <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))', gap: 12, padding: 16 }}>
            {list.map(m => <ModelCard key={m.id} m={m} onClick={() => open(m)} />)}</div>
            : <Table rows={list} onRow={open} selected={cur?.id} columns={[
              { k: 'code', t: '编号', w: 70 }, { k: 'name', t: '模型名称' }, { k: 'nav', t: '所属导航', r: m => `${m.nav1} / ${m.nav2}` }, { k: 'type', t: '类型' },
              { k: 'algorithm', t: '算法', r: m => <div style={{ ...ellip, maxWidth: 220 }} title={m.algorithm}>{m.algorithm}</div> },
              { k: 'outputs', t: '输出', r: m => <div style={{ ...ellip, maxWidth: 220 }} title={m.outputs}>{m.outputs}</div> },
              { k: 'phase', t: '阶段' }, { k: 'status', t: '状态', r: m => mTag(m.status) },
              { k: 'accuracy', t: '准确率', num: true, r: m => m.accuracy > 0 ? `${(m.accuracy * 100).toFixed(0)}%` : <span className="biz-muted">--</span> },
            ]} />}
      </>}
    </Card>
    {id && st.data && <Drawer width={560} title={cur ? `${cur.code} · ${cur.name}` : '模型详情'} onClose={() => open(null)}>
      {!cur ? <Empty text="模型不存在" /> : <Desc items={[['所属导航', `${cur.nav1} / ${cur.nav2}`, true], ['模型类型', cur.type], ['建设阶段', cur.phase], ['状态', mTag(cur.status)],
        ['准确率', cur.accuracy > 0 ? `${(cur.accuracy * 100).toFixed(1)}%` : '待评估'], ['核心算法', cur.algorithm, true], ['输入数据', cur.inputs, true], ['输出结果', cur.outputs, true], ['应用场景', cur.scene, true]]} />}
    </Drawer>}
    {kbOpen && <Drawer width={600} title={kbOpen.title} onClose={() => setKbOpen(null)}>
      <Desc items={[['编号', kbOpen.code], ['分类', <Tag c={KB_CAT[kbOpen.category] || 'gray'}>{kbOpen.category}</Tag>], ['版本', kbOpen.version], ['出处', <StdText text={kbOpen.source} />], ['标签', kbOpen.tags, true],
        ['涉及标准规范', (() => { const l = findStds(kbOpen.title, kbOpen.content, kbOpen.tags, kbOpen.source); return l.length ? l.map(x => <span key={x} style={stdPill}>{x}</span>) : null })(), true]]} />
      <div style={{ lineHeight: 1.9, fontSize: 14, color: '#1f2d3d', whiteSpace: 'pre-wrap' }}><StdText text={kbOpen.content} /></div>
    </Drawer>}
  </>
}

function KB({ list, cat, setCat, kw, setKw, onOpen, stdOnly, setStdOnly }) {
  return <>
    <div style={{ padding: '12px 16px', borderBottom: '1px solid #eef2f6', display: 'flex', flexDirection: 'column', gap: 8 }}>
      <FRow label="分类"><Chips value={cat} onChange={setCat} options={[['', '全部'], ...Object.keys(KB_CAT).map(c => [c, c])]} />
        <Btn sm kind={stdOnly ? 'pri' : undefined} onClick={() => setStdOnly(!stdOnly)}>仅看含标准编号</Btn>
        <span style={{ flex: 1 }} /><Input value={kw} onChange={setKw} placeholder="检索：如 总氮超标 / 鼓风机振动 / 有限空间 / GB 18918" style={{ width: 300 }} /></FRow>
      <div className="biz-muted" style={{ fontSize: 12 }}>演示版为关键词检索（二元组打分，命中标题加权）；二期接向量库做 RAG，问答答案标注出处。</div>
    </div>
    {!list ? <div className="biz-loading">加载中…</div> : !list.length ? <Empty text="没有匹配的文档" />
      : <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(320px, 1fr))', gap: 12, padding: 16 }}>{list.map(k =>
        <div key={k.code} onClick={() => onOpen(k)} style={{ border: '1px solid #e5eaf0', borderRadius: 8, padding: '10px 12px', cursor: 'pointer', background: '#fff', minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}><Tag c={KB_CAT[k.category] || 'gray'}>{k.category}</Tag>
            <b style={{ ...ellip, flex: 1, color: '#102a4c' }} title={k.title}>{k.title}</b>
            {k.score != null && <span style={{ fontSize: 12, color: BLUE }}>相关度 {k.score.toFixed(1)}</span>}</div>
          <div style={{ fontSize: 13, color: '#4b5b70', lineHeight: 1.7, margin: '8px 0', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}><StdText text={k.content} /></div>
          {(() => { const l = findStds(k.title, k.content, k.tags, k.source); return l.length ? <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginBottom: 8 }}>
            {l.slice(0, 4).map(x => <span key={x} style={stdPill} title="行业国标 / 行标 / 地标编号">{x}</span>)}
            {l.length > 4 && <span className="biz-muted" style={{ fontSize: 12 }}>+{l.length - 4}</span>}</div> : null })()}
          <div className="biz-muted" style={{ fontSize: 12, display: 'flex', gap: 12, flexWrap: 'wrap' }}><span>{k.code}</span><span>{k.version}</span><span>出处：{k.source}</span></div>
        </div>)}</div>}
  </>
}

function ModelCard({ m, onClick }) {
  const acc = m.accuracy > 0 ? m.accuracy : null
  return <div onClick={onClick} style={{ border: '1px solid #e5eaf0', borderTop: `3px solid ${MST_COLOR[m.status] || '#94a3b8'}`, borderRadius: 8, padding: '10px 12px', cursor: 'pointer', background: '#fff', minWidth: 0 }}>
    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}><code className="biz-muted">{m.code}</code>
      <b style={{ ...ellip, flex: 1, color: '#102a4c' }} title={m.name}>{m.name}</b>{mTag(m.status)}</div>
    <div className="biz-muted" style={{ fontSize: 12, margin: '4px 0 6px' }}>{m.nav1} / {m.nav2} · {m.type} · {m.phase}</div>
    {[['算法', m.algorithm], ['输入', m.inputs], ['输出', m.outputs], ['场景', m.scene]].map(([k, v]) =>
      <div key={k} style={{ display: 'flex', gap: 8, fontSize: 12, lineHeight: '20px' }}><span className="biz-muted" style={{ flex: 'none' }}>{k}</span>
        <span style={{ ...ellip, flex: 1, color: '#1f2d3d' }} title={v}>{v || '--'}</span></div>)}
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12, marginTop: 8 }}><span className="biz-muted">准确率</span>
      <Bar rate={(acc || 0) * 100} color={GREEN} /><b style={{ color: acc ? GREEN : '#8492a6' }}>{acc ? (acc * 100).toFixed(0) + '%' : '待评估'}</b></div>
  </div>
}

// ================================================================ AI 智能报表
const kindOf = n => (n.match(/【(.+?)】/) || [])[1]
const PRESET = '系统预置'

export function AIReport() {
  const { me, can } = useBiz()
  const canEdit = can('config.edit')
  const [qs, setQs] = useQS()
  const plants = usePlants()
  const defsSt = useLoad(() => api.metricDefs(), [])
  const defs = defsSt.data || []
  const limits = useMemo(() => limitMap(defs), [defs])
  // 首次进入且有维护权限时先初始化示例模板（已存在则跳过），之后只取按 PlantIDs 隔离的列表
  const inited = useRef(false)
  const listSt = useLoad(async () => {
    if (!inited.current) {
      inited.current = true
      if (canEdit) await biz.post('/config/ai/reports/init').catch(() => {})
    }
    return biz.get('/config/ai/reports')
  }, [canEdit])
  const list = listSt.data
  const id = qs('id')
  const cur = list ? (id && list.find(t => String(t.id) === id)) || list.find(t => t.creator === PRESET) || list[0] : null
  const runSt = useLoad(() => cur ? biz.post(`/config/ai/reports/${cur.id}/exec`) : Promise.resolve(null), [cur?.id])
  const [act, busy] = useAct()
  const run = runSt.data
  const result = run?.result
  const q = useMemo(() => { try { return cur ? JSON.parse(cur.dsl) : null } catch { return null } }, [cur])
  const opt = useMemo(() => chartOpt(result, limits, result?.query?.chart === 'table' ? 'bar' : undefined), [result, limits])
  // 达标判断（有限值的指标）
  const limitCols = (result?.columns || []).filter(c => limits[c.key])
  const compliance = limitCols.length && result ? result.rows.map(r => ({ dim: r.dim, over: limitCols.filter(c => r[c.key] > limits[c.key]).map(c => c.name) })) : null
  const canDel = t => t.creator !== PRESET && canEdit && (me?.role === 'admin' || (t.creatorId ? t.creatorId === me?.user?.id : t.creator === me?.user?.name))

  const del = async (t, e) => {
    e.stopPropagation()
    if (!window.confirm(`删除报表模板「${t.name}」？`)) return
    const ok = await act(() => biz.post(`/config/ai/reports/${t.id}/delete`), '报表模板已删除')
    if (ok) { if (cur?.id === t.id) setQs({ id: '' }); listSt.reload() }
  }
  const init = async () => {
    const r = await act(() => biz.post('/config/ai/reports/init'))
    if (!r) return
    listSt.reload()
    toast.ok(r.created ? '已初始化示例模板' : '示例模板已存在')
  }

  return <><GovernanceNotice /><div style={{ display: 'grid', gridTemplateColumns: '360px minmax(0, 1fr)', gap: 16, alignItems: 'start' }}>
    <Card flush title="报表模板" ext={<><span className="biz-muted">{list?.length ?? 0} 个</span>{canEdit && <Btn sm disabled={busy} onClick={init}>初始化示例模板</Btn>}</>}>
      {!list ? <Loading st={listSt} /> : !list.length ? <Empty text="暂无报表模板" /> : list.map(t => {
        const k = kindOf(t.name)
        let tq = {}; try { tq = JSON.parse(t.dsl) } catch { /* noop */ }
        const on = cur?.id === t.id
        return <div key={t.id} className="biz-list-item" onClick={() => setQs({ id: t.id })}
          style={{ cursor: 'pointer', background: on ? '#e8f1ff' : undefined, borderLeft: `3px solid ${on ? BLUE : 'transparent'}` }}>
          <div className="biz-li-main">
            <div className="biz-li-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>{k && <Tag c="blue">{k}</Tag>}<span style={ellip}>{t.name.replace(/【.+?】/, '')}</span></div>
            <div className="biz-li-sub" style={{ whiteSpace: 'normal' }}>{t.prompt}</div>
            <div className="biz-muted" style={{ fontSize: 12, marginTop: 4, display: 'flex', gap: 10, flexWrap: 'wrap' }}><span>{rangeText(tq.timeRange)}</span><span>{CHART_LABEL[tq.chart] || ''}</span><span>{t.creator}</span></div>
          </div>
          {canDel(t) && <div className="biz-li-side"><Btn sm kind="link" disabled={busy} onClick={e => del(t, e)}>删除</Btn></div>}
        </div>
      })}
      <div className="biz-muted" style={{ fontSize: 12, padding: '10px 16px', lineHeight: 1.7, borderTop: '1px solid #eef2f6' }}>在“智能问数”中对任一回答点击“保存为报表”，即可沉淀为模板。模板保存的是查询口径而非 SQL，运行时按当前组织视角与数据权限重新取数，相对时间自动滚动。</div>
    </Card>

    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
      <Card title={<>{cur ? cur.name : '报表'}<Engine suffix="报表解读" /></>} ext={cur && <>
        <Btn sm disabled={runSt.loading} onClick={runSt.reload}>↻ 重新运行</Btn>
        <Btn sm kind="pri" disabled={!result} onClick={() => exportCSV(result, cur.name.replace(/【.+?】/, ''))}>导出 CSV</Btn></>}>
        {!cur ? <Empty text={list ? '请选择左侧报表模板' : '加载中…'} /> : <>
          <div className="biz-muted" style={{ fontSize: 12, marginBottom: 4 }}>AI 报表解读</div>
          <div style={{ background: '#f7f9fc', border: '1px solid #e5eaf0', borderRadius: 6, padding: '10px 12px', lineHeight: 1.8, marginBottom: 6, whiteSpace: 'pre-wrap' }}>
            {runSt.loading ? '运行中…' : runSt.error ? <span style={{ color: RED }}>{runSt.error}</span> : run?.answer || '--'}</div>
          <div className="biz-muted" style={{ fontSize: 12, marginBottom: 12 }}>依据：下方查询口径（语义层指标 + 当前数据权限），运行时按相对时间重新取数</div>
          <DslView q={q} defs={defs} plants={plants} scopeCount={plants.length} />
        </>}
      </Card>
      <Card title="报表图表" ext={result && <span className="biz-muted">{result.rows.length} 行 · {rangeText(result.query?.timeRange)}</span>}>
        {result?.rows?.length ? (opt ? <Ch h={320} option={opt} /> : <ResultTable result={result} limits={limits} />) : <Empty text={runSt.loading ? '运行中…' : '暂无数据'} />}
      </Card>
      <Card flush title="报表数据" ext={compliance && <span className="biz-muted">达标 <b style={{ color: GREEN }}>{compliance.filter(c => !c.over.length).length}</b> / {compliance.length} 座</span>}>
        {!result ? <Empty text={runSt.loading ? '运行中…' : '暂无数据'} /> : compliance
          ? <ComplianceTable result={result} limits={limits} compliance={compliance} />
          : <ResultTable result={result} limits={limits} />}
      </Card>
    </div>
  </div></>
}

function ComplianceTable({ result, limits, compliance }) {
  const rows = result.rows.map((r, i) => ({ ...r, _k: i }))
  return <Table rowKey="_k" rows={rows} rowClass={r => compliance[r._k].over.length && 'biz-row-over'} columns={[
    ...result.columns.map(c => ({
      k: c.key, num: c.key !== 'dim',
      t: <>{c.unit ? `${c.name}(${c.unit})` : c.name}{limits[c.key] ? <span className="biz-muted"> ≤{limits[c.key]}</span> : null}</>,
      r: c.key === 'dim' ? r => r.dim : r => <span className={limits[c.key] && r[c.key] > limits[c.key] ? 'biz-over' : ''}>{fmtN(r[c.key], 3)}
        {limits[c.key] ? <span className="biz-muted" style={{ marginLeft: 6, fontSize: 11 }}>{Math.round(r[c.key] / limits[c.key] * 100)}%</span> : null}</span>,
    })),
    { k: '_ok', t: '达标情况', r: r => compliance[r._k].over.length ? <Tag c="red">超标：{compliance[r._k].over.join('、')}</Tag> : <Tag c="green">全部达标</Tag> },
  ]} />
}

// ================================================================ AI 页面生成
const EXAMPLES = ['做一个金湖厂出水水质监控页', '各厂能耗对比看板', '东湖厂进水水质大屏', '太湖湾厂药耗监控', '平江厂出水总氮监控', '生物池曝气运行看板']
// 水务典型页面生成快捷模板：点击仅填入描述，由用户确认后再生成
const PAGE_TPLS = [
  { t: '各水厂今日吨水电耗对标看板', p: '做一个各水厂今日吨水电耗对标看板：按吨水电耗对各厂排名，并展示近 7 天电耗趋势与限值对比' },
  { t: '汛期排口水质与内涝风险监测页', p: '做一个汛期排口水质与内涝风险监测页：展示重点排口 COD、氨氮、总磷近 24 小时趋势及超标告警' },
  { t: '五级 DMA 夜间漏损 TOP10 追踪页', p: '做一个五级 DMA 夜间漏损 TOP10 追踪页：按夜间最小流量排名，展示漏损率趋势与明细' },
  { t: '污水厂四工艺药耗与污泥产量统计页', p: '做一个污水厂四工艺药耗与污泥产量统计页：按各厂统计 PAC、碳源、除磷药剂消耗与污泥产量对比' },
  { t: '农村污水三率达标率排名页', p: '做一个农村污水三率达标率排名页：按运行率、出水达标率、设施完好率对各站点排名' },
  { t: '重点排水户超排预警监管页', p: '做一个重点排水户超排预警监管页：展示重点排水户 COD、氨氮超标次数排名、近 30 天趋势与预警明细' },
]
const TYPE = { kpi: '指标卡', line: '趋势图', bar: '柱状图', rank: '排名图', table: '数据表' }

export function AIPage() {
  const { me, can } = useBiz()
  const canEdit = can('config.edit')
  const [prompt, setPrompt] = useState(EXAMPLES[0])
  const [gen, setGen] = useState(null) // {spec, checks, mode, confidence, ms, prompt, saved}
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [curId, setCurId] = useState(null)
  const [name, setName] = useState('')
  const [msg, setMsg] = useState('')
  const [showJson, setShowJson] = useState(false)
  const [act, acting] = useAct()
  const defsSt = useLoad(() => api.metricDefs(), [])
  const limits = useMemo(() => limitMap(defsSt.data), [defsSt.data])
  const pagesSt = useLoad(() => biz.get('/config/ai/pages').catch(() => []), [])
  const pages = pagesSt.data
  // 删除/修改：需 config.edit 且仅创建人或 admin（后端 aiPageDelete / t29b1PageUpdate 同样校验）
  const canDel = pg => canEdit && (me?.role === 'admin' || (pg.creatorId ? pg.creatorId === me?.user?.id : pg.creator === me?.user?.name))

  const generate = async p => {
    const q = (p ?? prompt).trim()
    if (!q || busy) return
    setPrompt(q); setBusy(true); setErr(''); setMsg(''); setCurId(null)
    try {
      const r = await biz.post('/config/ai/page/gen', { prompt: q })
      await new Promise(ok => setTimeout(ok, 600))
      setGen({ ...r, prompt: q }); setName(r.spec.title)
    } catch (e) { setGen(null); setErr(e.message) } finally { setBusy(false) }
  }
  const save = async () => {
    try {
      const pg = await biz.post('/config/ai/pages', { name: name.trim(), prompt: gen.prompt, spec: JSON.stringify(gen.spec) })
      setMsg(`✓ 已保存「${pg.name}」`); setCurId(pg.id); pagesSt.reload()
    } catch (e) { setMsg('保存失败：' + e.message) }
  }
  const update = async () => {
    if (!curId || !name.trim()) return
    try {
      const pg = await biz.put(`/config/ai/pages/${curId}`, { name: name.trim(), prompt: gen.prompt, spec: JSON.stringify(gen.spec) })
      setMsg(`✓ 已更新「${pg.name}」`); setGen(g => g ? { ...g, saved: pg, spec: JSON.parse(pg.spec) } : g); pagesSt.reload()
    } catch (e) { setMsg('更新失败：' + e.message) }
  }
  const open = pg => {
    try { const sp = JSON.parse(pg.spec); setGen({ spec: sp, prompt: pg.prompt, saved: pg }); setCurId(pg.id); setName(pg.name); setMsg(''); setErr('') } catch { setErr('页面配置损坏') }
  }
  const del = async (pg, e) => {
    e.stopPropagation()
    if (!window.confirm(`删除页面「${pg.name}」？`)) return
    const ok = await act(() => biz.post(`/config/ai/pages/${pg.id}/delete`), '页面已删除')
    if (ok) { pagesSt.reload(); if (curId === pg.id) { setGen(null); setCurId(null) } }
  }

  const sp = gen?.spec
  const specText = () => JSON.stringify(sp, null, 2)
  const copySpec = async () => {
    const text = specText()
    try {
      if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text)
      else {
        const ta = document.createElement('textarea')
        ta.value = text; ta.style.position = 'fixed'; ta.style.opacity = '0'
        document.body.appendChild(ta); ta.select(); const ok = document.execCommand('copy'); document.body.removeChild(ta)
        if (!ok) throw new Error('浏览器不允许复制')
      }
      toast.ok('页面 Spec JSON 已复制到剪贴板')
    } catch (e) { toast.err('复制失败：' + (e.message || '请在 HTTPS 环境或手动复制')) }
  }
  const downloadSpec = () => {
    downloadBlob(new Blob([specText()], { type: 'application/json;charset=utf-8' }), `${fileSafe(name || sp.title)}_页面Spec_${new Date().toISOString().slice(0, 10)}.json`)
    toast.ok('页面 Spec JSON 已导出')
  }
  const okAll = gen?.checks ? gen.checks.every(c => c.ok) : true
  return <><GovernanceNotice /><div style={{ display: 'grid', gridTemplateColumns: '380px minmax(0, 1fr)', gap: 16, alignItems: 'start' }}>
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
      <Card title={<>一句话生成页面<Engine /></>}>
        <textarea className="biz-in" rows={3} value={prompt} placeholder="描述你要的监控看板，例如：做一个金湖厂出水水质监控页" onChange={e => setPrompt(e.target.value)}
          onKeyDown={e => e.key === 'Enter' && (e.ctrlKey || e.metaKey) && generate()} />
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', margin: '8px 0' }}>
          <span className="biz-muted" style={{ fontSize: 12 }}>大模型输出页面 JSON，组件绑定指标 DSL · Ctrl/⌘+Enter 生成</span>
          <Btn kind="pri" icon={busy ? undefined : 'zap'} disabled={busy || !prompt.trim()} onClick={() => generate()}>{busy ? '生成中…' : '生成页面'}</Btn></div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>{EXAMPLES.map(x => <Btn key={x} sm disabled={busy} onClick={() => generate(x)}>{x}</Btn>)}</div>
        <div className="biz-muted" style={{ fontSize: 12, margin: '12px 0 6px' }}>水务典型页面模板（点击填入描述，可修改后再生成）</div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>{PAGE_TPLS.map(x => {
          const on = prompt === x.p
          return <button key={x.t} type="button" disabled={busy} title={x.p} onClick={() => setPrompt(x.p)}
            style={{ padding: '3px 12px', fontSize: 12, lineHeight: '20px', borderRadius: 999, cursor: busy ? 'not-allowed' : 'pointer', opacity: busy ? .5 : 1,
              border: `1px solid ${on ? BLUE : '#b7d4ff'}`, background: on ? BLUE : '#f0f6ff', color: on ? '#fff' : BLUE }}>{x.t}</button>
        })}</div>
      </Card>
      <Card title="生成结果校验" ext={gen?.checks && <Tag c={okAll ? 'green' : 'red'}>{okAll ? '全部通过' : '存在未通过组件'}</Tag>}>
        {!gen ? (err ? <div className="biz-alert biz-err">{err}</div> : <Empty text="生成后在这里查看口径校验与权限检查" />) : gen.checks ? <>
          <Desc items={[['生成方式', gen.mode === 'llm' ? '大模型生成' : '规则兜底（识别厂名 + 主题关键词，套 2×2 模板）', true],
            ['布局', `${sp.cols} 列 × ${sp.rows} 行 · ${sp.components.length} 个组件 · 耗时 ${gen.ms} ms`, true]]} />
          <Conf v={gen.confidence} label="生成置信度" />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, margin: '8px 0' }}>{gen.checks.map(c => <div key={c.id} style={{ display: 'flex', gap: 8, fontSize: 13, lineHeight: 1.6 }}>
            <b style={{ color: c.ok ? GREEN : RED, flex: 'none' }}><BizIcon n={c.ok ? 'checkCircle' : 'xCircle'} s={15} style={{ verticalAlign: '-3px' }} /></b><span><b style={{ fontWeight: 600 }}>{c.title}</b> <span className="biz-muted">{c.msg}</span></span></div>)}</div>
          <div className="biz-alert">每个组件的指标须在语义层登记、厂站须在当前数据权限内，校验通过才取数；页面 JSON 不含 SQL。</div>
        </> : <Desc items={[['已保存页面', gen.saved?.name, true], ['原始描述', gen.prompt, true], ['创建', `${gen.saved?.creator || '--'} · ${tm(gen.saved?.createdAt)}`, true],
          ['说明', '按当前组织视角与数据权限实时取数', true]]} />}
        {gen && err && <div className="biz-alert biz-err">{err}</div>}
      </Card>
      <Card flush title="已保存页面" ext={<span className="biz-muted">{pages?.length ?? 0} 个</span>}>
        {!pages ? <Loading st={pagesSt} /> : !pages.length ? <Empty text="还没有保存的页面" /> : <div style={{ maxHeight: 420, overflow: 'auto' }}>{pages.map(pg =>
          <div key={pg.id} className="biz-list-item" onClick={() => open(pg)}
            style={{ cursor: 'pointer', background: curId === pg.id ? '#e8f1ff' : undefined, borderLeft: `3px solid ${curId === pg.id ? BLUE : 'transparent'}` }}>
            <div className="biz-li-main"><div className="biz-li-title" title={pg.prompt}>{pg.name}</div>
              <div className="biz-li-sub">{pg.comps} 组件 · {pg.creator} · {tm(pg.createdAt)}</div></div>
            {canDel(pg) && <div className="biz-li-side"><Btn sm kind="link" disabled={acting} onClick={e => del(pg, e)}>删除</Btn></div>}
          </div>)}</div>}
      </Card>
    </div>

    <Card title="页面预览" ext={sp ? <>
      <Input value={name} onChange={setName} style={{ width: 240 }} placeholder="页面名称" />
      <Btn sm onClick={() => setShowJson(!showJson)}>{showJson ? '隐藏' : '查看'}页面 JSON</Btn>
      <Btn sm onClick={copySpec}>复制 JSON</Btn>
      <Btn sm onClick={downloadSpec}>下载 .json</Btn>
      {gen.checks && canEdit && <Btn sm kind="pri" disabled={!okAll || !name.trim()} onClick={save}>保存页面</Btn>}
      {!gen.checks && gen.saved && canDel(gen.saved) && <Btn sm kind="pri" disabled={!name.trim() || acting} onClick={update}>更新页面</Btn>}
      {msg && <span style={{ color: msg.startsWith('✓') ? GREEN : RED, fontSize: 13, display: 'inline-flex', alignItems: 'center', gap: 4 }}>{msg.startsWith('✓') && <BizIcon n="checkCircle" s={14} />}{msg.replace(/^✓ ?/, '')}</span>}
    </> : <PageAbility nav2="页面生成" />}>
      {busy ? <div className="biz-loading" style={{ padding: '80px 0' }}><div style={{ fontSize: 16, color: '#102a4c', marginBottom: 8 }}>正在理解需求并编排组件…</div>
        <div>识别厂站 → 匹配指标语义层 → 选择布局模板 → 生成组件 DSL → 权限校验</div></div>
        : !sp ? <div className="biz-empty" style={{ padding: '80px 0' }}><div style={{ fontSize: 16, color: '#102a4c', marginBottom: 8 }}>一句话 · 生成监控看板</div>
          <div>在左侧输入描述或点击示例，生成的页面会在这里实时渲染</div></div>
          : showJson ? <pre className="biz-pre" style={{ maxHeight: 640, overflow: 'auto', margin: 0 }}>{JSON.stringify(sp, null, 2)}</pre>
            : <PageRender spec={sp} limits={limits} />}
    </Card>
  </div></>
}

// 通用页面渲染器：按 spec 栅格摆放组件，每个组件按自己的 DSL 取数（经后端权限校验）
const ROW_H = 260, GAP = 12
export function PageRender({ spec, limits }) {
  return <div>
    <div style={{ display: 'flex', alignItems: 'baseline', gap: 12, marginBottom: 12 }}>
      <h3 style={{ margin: 0, fontSize: 16, color: '#102a4c' }}>{spec.title}</h3><span className="biz-muted">{spec.desc}</span></div>
    <div style={{ display: 'grid', gridTemplateColumns: `repeat(${spec.cols}, minmax(0, 1fr))`, gridAutoRows: ROW_H, gap: GAP }}>
      {spec.components.map(c => <Comp key={c.id + JSON.stringify(c.dsl)} c={c} limits={limits} />)}
    </div>
  </div>
}

function Comp({ c, limits }) {
  const st = useLoad(() => api.metricQuery(c.dsl), [JSON.stringify(c.dsl)])
  const r = st.data
  const opt = useMemo(() => r && c.type !== 'kpi' && c.type !== 'table' ? chartOpt(r, limits, c.type) : null, [r, c, limits])
  const h = (c.h || 1) * ROW_H + ((c.h || 1) - 1) * GAP - 58
  const sorted = r && c.type === 'table' && c.dsl.groupBy === 'time' ? { ...r, rows: [...r.rows].sort((a, b) => String(b.dim).localeCompare(String(a.dim))) } : r
  return <div style={{ gridColumn: `${c.x + 1} / span ${c.w}`, gridRow: `${c.y + 1} / span ${c.h}`, border: '1px solid #e5eaf0', borderRadius: 8, background: '#fff',
    display: 'flex', flexDirection: 'column', minWidth: 0, minHeight: 0, overflow: 'hidden' }}>
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '8px 12px', borderBottom: '1px solid #eef2f6' }}>
      <b style={{ ...ellip, flex: 1, color: '#102a4c' }} title={c.title}>{c.title}</b><Tag c="blue">{TYPE[c.type] || c.type}</Tag>
      <span className="biz-muted" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>{rangeText(c.dsl?.timeRange)}</span></div>
    <div style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: 8 }}>
      {st.error && !r ? <div className="biz-alert biz-err">{st.error}</div> : !r ? <div className="biz-loading">取数中…</div> : !r.rows?.length ? <Empty text="该时间范围内没有数据" />
        : c.type === 'kpi' ? <div style={{ height: '100%', display: 'flex', alignItems: 'center' }}><div style={{ width: '100%' }}><Kpis result={r} /></div></div>
          : c.type === 'table' ? <ResultTable result={sorted} limits={limits} />
            : opt ? <Ch h={h} option={opt} /> : <ResultTable result={r} limits={limits} />}
    </div>
  </div>
}
