// T22-3 档案台账（业务系统浅色版）：排水户档案——组合筛选分页、行业/许可/风险统计、许可到期提醒、详情（接入监测点 + AI 研判）与排水许可维护
// 接口走 /api/biz/archive/*（统计与 AI 研判复用驾驶舱 drHouseholdStats / drHouseholdAI，数据按 PlantIDs 过滤）；
// 许可维护按钮码 archive.household.edit。驾驶舱旧地址 /drainage/household 经 LEGACY 重定向到本页。
import React, { useMemo, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { Chart } from '../../components/ui'
import './archive-t29.css'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, toast, fmtN, today, light,
} from './kit'

export default function Archive() {
  return <div className="t29-archive-shell"><Household /></div>
}

const A = '/archive/households'
const SIZE = 20
const PERMITS = ['有效', '临期', '过期', '未办']
const LEVELS = ['重点', '一般']
const RISKS = ['高', '中', '低']
const PERMIT_C = { 有效: 'green', 临期: 'orange', 过期: 'red', 未办: 'purple' }
const RISK_C = { 高: 'red', 中: 'orange', 低: 'green' }
const EXPIRE = [{ k: '', n: '全部' }, { k: 'expired', n: '已过期' }, { k: '30', n: '30 天内到期' }, { k: '90', n: '90 天内到期' }]
const day = t => t == null || t === '' ? '—' : String(t).slice(0, 10)
const displayText = value => value == null || (typeof value === 'string' && value.trim() === '') ? '—' : value
const displayNumber = (value, digits = 0) => finiteNumber(value) == null ? '缺测' : fmtN(value, digits)
const displayId = value => value == null || value === '' || value === 0 ? '—' : '#' + value
const displayCoordinate = value => {
  if (value == null || (typeof value === 'string' && value.trim() === '')) return '缺测'
  const coordinate = finiteNumber(value)
  return coordinate == null ? '缺测' : coordinate.toFixed(5)
}
const displayMetric = (value, source, digits = 0) => source === 'missing' ? '缺测' : displayNumber(value, digits)
const metricProvenance = point => {
  const source = { measured: '实测', estimated: '估算', seed: '种子', missing: '缺测' }[point?.source] || '来源未接入'
  const asOf = point?.asOf == null || point.asOf === '' ? '时间未接入' : String(point.asOf)
  return [point?.isDemo === true ? '演示' : null, source, asOf].filter(Boolean).join(' · ')
}
const monitorExceedsLimit = point => {
  const value = finiteNumber(point?.last), limit = finiteNumber(point?.limit)
  return point?.source !== 'missing' && value != null && limit != null && limit > 0 && value > limit
}
const cnt = (arr, k) => numberOrNull(arr?.find(x => x.k === k)?.n)
const sumCounts = rows => {
  if (!Array.isArray(rows)) return { value: null, known: 0, total: 0, complete: false }
  const values = rows.map(row => numberOrNull(row?.n)).filter(value => value != null)
  return { value: values.length || rows.length === 0 ? values.reduce((sum, value) => sum + value, 0) : null, known: values.length, total: rows.length, complete: values.length === rows.length }
}
const profileGrid = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(min(100%,340px),1fr))', gap: 16, alignItems: 'start' }
const INDUSTRIES = ['餐饮', '工业化工', '医疗', '建筑工地', '其他', '缺测']
const CREDIT_C = { A: 'green', B: 'blue', C: 'orange', D: 'red' }
const CREDIT_HEX = { A: '#16a34a', B: '#1677ff', C: '#d97706', D: '#dc2626' }
const FACILITIES = { 餐饮: '隔油池', 工业化工: '中和池 / 事故池', 医疗: '消毒池', 建筑工地: '沉淀池', 其他: '预处理设施' }
const DEMO_CYCLES = { 餐饮: 7, 工业化工: 30, 医疗: 30, 建筑工地: 15, 其他: 30 }
const finiteNumber = v => !['number', 'string'].includes(typeof v) || String(v).trim() === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const numberOrNull = v => finiteNumber(v) == null || Number(v) < 0 ? null : Number(v)
const dateValue = value => {
  const date = String(value || '').slice(0, 10)
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return null
  const time = Date.parse(date + 'T00:00:00Z')
  return Number.isFinite(time) && new Date(time).toISOString().slice(0, 10) === date ? time : null
}
const industryOf = h => {
  const industry = String(h.industry || '').trim()
  if (!industry) return '缺测'
  return /餐饮|餐厅|饭店/.test(industry) ? '餐饮'
    : /工业|化工/.test(industry) ? '工业化工' : /医疗|医院/.test(industry) ? '医疗'
      : /建筑|工地|施工/.test(industry) ? '建筑工地' : '其他'
}

// T27-29：缺少扩展数据时明确待补证；仅在用户开启演示后使用样例，绝不将档案日排量冒充许可核定量。
function householdProfile(h, demo = false, asOf = today()) {
  const industry = industryOf(h), facility = h.pretreatment || {}
  const seed = [...String(h.code || h.id || '')].reduce((sum, c) => sum + c.charCodeAt(0), 0)
  const baseline = numberOrNull(h.dailyFlow)
  const approved = numberOrNull(h.approvedDailyFlow) ?? (demo ? baseline : null)
  const measured = numberOrNull(h.measuredDailyFlow) ?? (demo && baseline != null ? Math.round(baseline * (.7 + seed % 70 / 100) * 10) / 10 : null)
  const cycle = numberOrNull(facility.cleanCycleDays) ?? (demo ? DEMO_CYCLES[industry] : null)
  const now = dateValue(asOf)
  const demoClean = now == null ? '' : new Date(now - (seed % 45) * 86400000).toISOString().slice(0, 10)
  const lastClean = facility.lastClean || (demo ? demoClean : '')
  const cleanedAt = dateValue(lastClean)
  const age = cleanedAt != null && now != null ? Math.floor((now - cleanedAt) / 86400000) : null
  const dueAt = cleanedAt != null && cycle > 0 ? new Date(cleanedAt + cycle * 86400000) : null
  const cleanKnown = Number.isInteger(cycle) && cycle > 0 && age != null && age >= 0 && Number.isFinite(dueAt?.getTime())
  const overdue = cleanKnown ? Math.max(0, age - cycle) : null
  const clean = !cleanKnown ? 'unknown' : overdue > 7 ? 'red' : overdue > 0 ? 'yellow' : 'normal'
  const nextClean = cleanKnown ? dueAt.toISOString().slice(0, 10) : ''
  const deviation = approved > 0 && measured != null ? (measured - approved) / approved * 100 : null
  const excess = approved != null && measured != null ? Math.max(0, measured - approved) : null
  const daysLeft = h.permit === '未办' ? null : dateValue(h.permitTo) != null && now != null
    ? Math.floor((dateValue(h.permitTo) - now) / 86400000) : null
  const deductions = []
  if (h.permit === '未办') deductions.push(['未办排水许可', 30])
  else if ((daysLeft != null && daysLeft < 0) || h.permit === '过期') deductions.push(['许可已过期', 25])
  else if ((daysLeft != null && daysLeft <= 30) || h.permit === '临期') deductions.push(['许可临期', 10])
  if (h.risk === '高') deductions.push(['高风险档案', 25])
  else if (h.risk === '中') deductions.push(['中风险档案', 10])
  if (clean === 'red') deductions.push(['清掏红色超期', 20])
  else if (clean === 'yellow') deductions.push(['清掏黄色超期', 10])
  if (excess > 0) deductions.push(['接入负荷超出核定量', deviation == null ? 20 : Math.min(20, Math.ceil(deviation / 5) * 5)])
  const score = PERMITS.includes(h.permit) && (h.permit === '未办' || daysLeft != null) && RISKS.includes(h.risk) && cleanKnown && approved != null && measured != null
    ? Math.max(0, 100 - deductions.reduce((sum, [, n]) => sum + n, 0)) : null
  const grade = score == null ? '' : score >= 90 ? 'A' : score >= 75 ? 'B' : score >= 60 ? 'C' : 'D'
  return { industry, approved, measured, deviation, excess, daysLeft, score, grade, deductions, clean, overdue, cycle, age, lastClean, nextClean, facility: facility.name || (demo ? FACILITIES[industry] : '') }
}

function CreditTag({ profile: p }) {
  return p.grade ? <Tag c={CREDIT_C[p.grade]} title="规则画像，非正式信用评级">{p.grade} 级 · {p.score} 分</Tag> : <Tag c="gray">待评估</Tag>
}
function CleanTag({ profile: p }) {
  const remaining = p.cycle - p.age
  return <Tag c={p.clean === 'red' ? 'red' : p.clean === 'yellow' ? 'orange' : p.clean === 'normal' ? 'green' : 'gray'}>
    {p.clean === 'unknown' ? '清掏待补证' : p.clean === 'normal' ? remaining === 0 ? '今日到期' : '周期内 · ' + remaining + ' 天后到期' : (p.clean === 'red' ? '红色' : '黄色') + '预警 · 超期 ' + p.overdue + ' 天'}
  </Tag>
}
function NetworkLink({ h, compact = false }) {
  const location = useLocation()
  const params = new URLSearchParams({ householdId: String(h.id), from: location.pathname + location.search })
  for (const key of ['plantId', 'zoneId', 'manholeId', 'lng', 'lat']) {
    if (h[key] != null && h[key] !== '') params.set(key, String(h[key]))
  }
  return <Link className="biz-btn biz-soft biz-sm" to={'/drainage/network?' + params.toString()} onClick={event => event.stopPropagation()}
    title="携带排水户、厂站、片区、接入井与坐标直达管网，核查下游管段及排口风险；地图可手动选择接入分支">
    {compact ? '查看纳污管网' : '在排水管网定位纳污分支'}
  </Link>
}
function LoadComparison({ profile: p }) {
  return <div style={{ minWidth: 170 }}>
    <div>核定 <b>{displayNumber(p.approved, 1)}</b> / 接入 <b>{displayNumber(p.measured, 1)}</b></div>
    <span className={p.excess > 0 ? 'biz-over' : 'biz-muted'} style={{ fontSize: 12 }}>
      {p.excess == null ? '核定量或实测日累计未接入' : p.excess > 0 ? '超核定 ' + displayNumber(p.excess, 1) + ' m³/d' + (p.deviation == null ? '' : '（+' + displayNumber(p.deviation, 1) + '%）') : '未超核定' + (p.deviation == null ? '' : '（' + displayNumber(p.deviation, 1) + '%）')}
    </span>
  </div>
}
function ProfileSummary({ rows, demo }) {
  const groups = useMemo(() => INDUSTRIES.map(industry => {
    const profiles = rows.filter(h => h.profile.industry === industry).map(h => h.profile)
    return { id: industry, industry, total: profiles.length,
      grades: Object.fromEntries(Object.keys(CREDIT_C).map(grade => [grade, profiles.filter(p => p.grade === grade).length])),
      red: profiles.filter(p => p.clean === 'red').length, yellow: profiles.filter(p => p.clean === 'yellow').length,
      unknown: profiles.filter(p => p.clean === 'unknown').length, ungraded: profiles.filter(p => !p.grade).length }
  }), [rows])
  const creditChart = useMemo(() => light({
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } }, legend: { top: 0 },
    grid: { left: 80, right: 20, top: 35, bottom: 24 },
    xAxis: { type: 'value', minInterval: 1 }, yAxis: { type: 'category', inverse: true, data: INDUSTRIES },
    series: [...Object.keys(CREDIT_C).map(grade => ({ name: grade + '级', type: 'bar', stack: 'credit', barMaxWidth: 20, itemStyle: { color: CREDIT_HEX[grade] }, data: groups.map(g => g.grades[grade]) })),
      { name: '待评估', type: 'bar', stack: 'credit', itemStyle: { color: '#94a3b8' }, data: groups.map(g => g.ungraded) }],
  }), [groups])
  return <div className="t29-archive-profile" style={profileGrid}>
    <Card title="分行业信用画像" ext={<Tag c={demo ? 'orange' : 'blue'}>{demo ? '演示画像' : '规则画像'} · 本页 {rows.length} 户</Tag>}>
      <div style={{ height: 260 }}><Chart option={creditChart} /></div>
      <div className="biz-muted">A ≥90，B 75–89，C 60–74，D &lt;60；满 100 分按许可、风险、清掏超期与超核定规则扣减。任一关键项缺失则待评估，非正式信用评级。</div>
    </Card>
    <Card flush title="预处理设施清掏周期预警" ext={<span className="biz-muted">本页行业统计 · 单位：户</span>}>
      <Table rows={groups} maxH="260px" columns={[
        { k: 'industry', t: '行业 / 核查设施', r: g => <><b>{g.industry}</b><div className="biz-muted" style={{ fontSize: 12 }}>{displayText(FACILITIES[g.industry])}</div></> },
        { k: 'total', t: '户数', num: true },
        { k: 'red', t: '红色', num: true, r: g => <Tag c={g.red ? 'red' : 'gray'}>{g.red}</Tag> },
        { k: 'yellow', t: '黄色', num: true, r: g => <Tag c={g.yellow ? 'orange' : 'gray'}>{g.yellow}</Tag> },
        { k: 'unknown', t: '待补证', num: true },
      ]} />
      <div className="biz-muted" style={{ padding: '10px 16px' }}>超期 1–7 天为黄色，超过 7 天为红色；到期当天仍在周期内。清掏日期缺失、晚于今天或周期无效时待补证。</div>
    </Card>
  </div>
}

const PermitTag = ({ p }) => <Tag c={PERMIT_C[p] || 'gray'}>{displayText(p)}</Tag>
const RiskTag = ({ r }) => <Tag c={RISK_C[r] || 'gray'}>{r ? r + '风险' : '—'}</Tag>
const DaysLeft = ({ d }) => d == null ? <span className="biz-muted">到期日待补证</span>
  : <span className={d < 0 ? 'biz-over' : 'biz-muted'} style={{ fontSize: 12, color: d >= 0 && d <= 30 ? '#d97706' : undefined }}>{d < 0 ? `已过期 ${-d} 天` : `剩余 ${d} 天`}</span>

function Household() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const f = { plantId: qs('plantId'), industry: qs('industry'), level: qs('level'), permit: qs('permit'), risk: qs('risk'), kw: qs('kw'), expire: qs('expire') }
  const id = qs('id')
  const [page, setPage] = useState(1)
  const [demo, setDemo] = useState(false)
  const stats = useLoad(() => biz.get(A + '/stats'), [])
  const exp = useLoad(() => biz.get(A + '/expiring'), [])
  const list = useLoad(() => biz.get(A, { ...f, sort: f.expire ? 'permitTo' : '', page, size: SIZE }),
    [f.plantId, f.industry, f.level, f.permit, f.risk, f.kw, f.expire, page])
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { list.reload(); stats.reload(); exp.reload() }
  const s = stats.loading || stats.error ? null : stats.data, e = exp.loading || exp.error ? null : exp.data
  const d = list.loading || list.error ? null : list.data
  const asOf = today()
  const rows = useMemo(() => (d?.list || []).map(h => ({ ...h, profile: householdProfile(h, demo, asOf) })), [d, demo, asOf])
  const totalCounts = sumCounts(s?.industry)
  const total = totalCounts.value
  const totalLabel = displayNumber(total)

  const indO = useMemo(() => s?.industry && light({
    grid: { left: 64, right: 36, top: 8, bottom: 8 },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: s.industry.map(x => x.k) },
    series: [{ name: '户数', type: 'bar', barMaxWidth: 12, data: s.industry.map(x => numberOrNull(x.n)), label: { show: true, position: 'right', color: '#5b6b80' } }],
  }), [s])
  const PC = { 有效: '#16a34a', 临期: '#d97706', 过期: '#dc2626', 未办: '#7c3aed' }
  const permitO = useMemo(() => s?.permit && light({
    tooltip: { trigger: 'item' }, legend: { orient: 'vertical', right: 8, top: 'middle' },
    series: [{ type: 'pie', radius: ['45%', '70%'], center: ['36%', '50%'], label: { show: false },
      data: PERMITS.map(k => ({ name: k, value: cnt(s.permit, k), itemStyle: { color: PC[k] } })) }],
  }), [s])
  const expO = useMemo(() => s?.expiry && light({
    grid: { left: 40, right: 10, top: 16, bottom: 36 },
    xAxis: { type: 'category', data: s.expiry.map(x => String(displayText(x.month)).slice(2)), axisLabel: { rotate: 40 } }, yAxis: { type: 'value', minInterval: 1 },
    series: [{ name: '许可证到期', type: 'bar', barMaxWidth: 16, data: s.expiry.map(x => {
      const value = numberOrNull(x.n)
      return { value, itemStyle: { color: value == null ? '#94a3b8' : x.past ? '#dc2626' : value > 300 ? '#d97706' : '#3b82f6' } }
    }) }],
  }), [s])

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <div className="biz-stats t29-archive-stats">
        <Stat k="排水户" v={s ? totalLabel : stats.loading ? '加载中' : '缺测'} unit="户" sub={s ? `${totalCounts.known}/${totalCounts.total} 有值` : undefined} onClick={() => pick({ level: '', permit: '', risk: '', expire: '' })} />
        <Stat k="重点排水户" v={s ? displayNumber(cnt(s.level, '重点')) : stats.loading ? '加载中' : '缺测'} unit="户" color="#d97706" onClick={() => pick({ level: '重点' })} />
        <Stat k="高风险" v={s ? displayNumber(cnt(s.risk, '高')) : stats.loading ? '加载中' : '缺测'} unit="户" color="#dc2626" onClick={() => pick({ risk: '高' })} />
        <Stat k="许可已过期" v={e ? displayNumber(e.expired) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.expired) > 0 ? '#dc2626' : undefined} onClick={() => pick({ expire: 'expired', permit: '' })} />
        <Stat k="30 天内到期" v={e ? displayNumber(e.in30) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.in30) > 0 ? '#d97706' : undefined} onClick={() => pick({ expire: '30', permit: '' })} />
        <Stat k="90 天内到期" v={e ? displayNumber(e.in90) : exp.loading ? '加载中' : '缺测'} unit="户" onClick={() => pick({ expire: '90', permit: '' })} />
        <Stat k="未办许可" v={e ? displayNumber(e.none) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.none) > 0 ? '#7c3aed' : undefined} onClick={() => pick({ permit: '未办', expire: '' })} />
      </div>
      <Tabs value={f.expire} onChange={v => pick({ expire: v })} items={EXPIRE} />
      <Card flush title="排水户档案" className="t29-archive-table-card" ext={<>
        <PlantSelect plants={plants} value={f.plantId} onChange={v => pick({ plantId: v })} />
        <Select value={f.industry} onChange={v => pick({ industry: v })} all="全部行业" options={(s?.industry || []).map(x => x.k)} />
        <Select value={f.level} onChange={v => pick({ level: v })} all="全部类别" options={LEVELS} />
        <Select value={f.permit} onChange={v => pick({ permit: v })} all="全部许可状态" options={PERMITS} />
        <Select value={f.risk} onChange={v => pick({ risk: v })} all="全部风险" options={RISKS} />
        <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="编号/名称" />
        <Btn sm onClick={reload}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {!d ? <Loading st={{ ...list, data: null }} /> : <>
            <Table rows={rows} maxH="100%" selected={Number(id)} onRow={h => setQs({ id: h.id })} rowClass={h => (h.profile.clean === 'red' || h.profile.daysLeft < 0) && 'biz-row-over'} columns={[
              { k: 'code', t: '编号', w: 110, r: h => displayText(h.code) },
              { k: 'name', t: '排水户名称', r: h => <span title={displayText(h.name)}>{displayText(h.name)}</span> },
              { k: 'plantName', t: '所属厂站', w: 140, r: h => displayText(h.plantName) },
              { k: 'industry', t: '行业', w: 90, r: h => displayText(h.industry) },
              { k: 'credit', t: '信用画像', w: 120, r: h => <CreditTag profile={h.profile} /> },
              { k: 'clean', t: '预处理设施 / 清掏', w: 210, r: h => <><div>{h.profile.facility || '设施待核查'}{demo && <Tag c="orange">演示</Tag>}</div><CleanTag profile={h.profile} /></> },
              { k: 'level', t: '类别', w: 70, r: h => h.level === '重点' ? <Tag c="orange">重点</Tag> : h.level === '一般' ? <Tag c="gray">一般</Tag> : displayText(h.level) },
              { k: 'dailyFlow', t: '档案日排量 m³/d', w: 110, num: true, r: h => displayNumber(h.dailyFlow, 1) },
              { k: 'load', t: '许可核定 / 实测接入 m³/d' + (demo ? '（演示）' : ''), w: 220, r: h => <LoadComparison profile={h.profile} /> },
              { k: 'permit', t: '排水许可', w: 80, r: h => <PermitTag p={h.permit} /> },
              { k: 'permitTo', t: '许可到期倒计时', w: 160, r: h => h.permit === '未办' ? <span className="biz-muted">未办证 · 请先办理</span> : <>{day(h.permitTo)} <DaysLeft d={h.profile.daysLeft} /></> },
              { k: 'risk', t: '风险', w: 80, r: h => <RiskTag r={h.risk} /> },
              { k: 'op', t: '纳污管网溯源', w: 150, r: h => <NetworkLink h={h} compact /> },
            ]} />
            {numberOrNull(d.total) != null
              ? <Pager page={page} size={SIZE} total={numberOrNull(d.total)} onChange={setPage} />
              : <div className="biz-muted t29-archive-total-missing">共 <b>缺测</b> 条</div>}
            <div className="biz-muted t29-archive-note">深链携带户 ID、厂站、片区、接入检查井与坐标直达管网，供核查下游管段及排口风险；到达管网后可据接入井 / 坐标手动选择分支。</div>
          </>}
        </div>
      </Card>
    </div>
    <details className="t29-archive-secondary">
      <summary>分析与到期提醒</summary>
      <div className="t29-archive-secondary-panel">
        <Card title="排水户信用画像与纳管核查" ext={<label style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
          <input type="checkbox" checked={demo} onChange={event => setDemo(event.target.checked)} />开启演示数据
        </label>}>
          <div className={'biz-alert' + (demo ? ' biz-warn' : '')} role="status" style={{ margin: 0 }}>
            {demo ? '演示模式：缺失的核定量以档案日排水量作样例基线，接入负荷、设施周期及清掏日期为固定规则生成的演示值，仅供预览，非实际许可或监测记录。'
            : '档案模式：许可与风险来自台账；现有接口未提供许可核定日排水量、实测日累计及清掏凭证时显示待补证，关键项不齐不评级。规则画像仅供核查参考。'}
          </div>
          <div className="biz-muted" style={{ marginTop: 8 }}>信用与清掏统计覆盖当前筛选的本页样本，翻页后同步变化；全量许可统计见上方。核查日期：{asOf}。</div>
        </Card>
        {d && <ProfileSummary rows={rows} demo={demo} />}
        <div className="t29-archive-grid t29-archive-grid-two">
          <Card flush title="许可到期提醒" ext={<span className="biz-muted">已过期与 90 天内到期，重点户优先，最多 50 条</span>}>
            {!e ? <Loading st={{ ...exp, data: null }} /> : <Table rows={e.list} maxH="260px" onRow={h => setQs({ id: h.id })} empty="90 天内无到期许可" columns={[
              { k: 'name', t: '排水户', r: h => <>{h.level === '重点' && <Tag c="orange">重点</Tag>} {displayText(h.name)}</> },
              { k: 'plantName', t: '厂站', w: 130, r: h => displayText(h.plantName) },
              { k: 'permitTo', t: '到期日', w: 100, r: h => day(h.permitTo) },
              { k: 'daysLeft', t: '状态', w: 110, r: h => <DaysLeft d={householdProfile(h, false, asOf).daysLeft} /> },
            ]} />}
          </Card>
          <Card title="许可证到期分布" ext={<span className="biz-muted"><i style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: '#dc2626', verticalAlign: '-1px' }} /> 已过期月份 <i style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: '#d97706', verticalAlign: '-1px', marginLeft: 8 }} /> 集中到期</span>}>
            {expO ? <div style={{ height: 280 }}><Chart option={expO} /></div> : <Loading st={{ ...stats, data: null }} />}
          </Card>
        </div>
        <div className="t29-archive-grid t29-archive-grid-three">
          <Card title="行业分布">{indO ? <div style={{ height: 260 }}><Chart option={indO} /></div> : <Loading st={{ ...stats, data: null }} />}</Card>
          <Card title="排水许可状态">{permitO ? <div style={{ height: 260 }}><Chart option={permitO} /></div> : <Loading st={{ ...stats, data: null }} />}</Card>
          <Card flush title="风险等级">
            {!s ? <Loading st={{ ...stats, data: null }} /> : <Table rowKey="k" rows={RISKS.map(k => ({ k, n: cnt(s.risk, k) }))} maxH="220px" onRow={x => pick({ risk: x.k })} columns={[
              { k: 'k', t: '等级', r: x => <RiskTag r={x.k} /> }, { k: 'n', t: '户数', num: true, r: x => displayNumber(x.n, 0) },
              { k: 'p', t: '占比', num: true, r: x => x.n == null || !totalCounts.complete || total === 0 ? '缺测' : (x.n * 100 / total).toFixed(1) + '%' },
            ]} />}
          </Card>
        </div>
      </div>
    </details>
    {id && <HouseholdDetail key={id} id={id} demo={demo} editable={can('archive.household.edit')} onClose={() => setQs({ id: '' })} onChanged={reload} />}
  </div>
}

function HouseholdDetail({ id, demo, editable, onClose, onChanged }) {
  const st = useLoad(() => biz.get(`${A}/${id}`), [id])
  const ai = useLoad(() => biz.get(`${A}/${id}/ai`), [id])
  const [edit, setEdit] = useState(false)
  const h = st.loading || st.error ? null : st.data?.household, pts = st.data?.points || []
  const p = h && householdProfile(h, demo)
  const loadChart = useMemo(() => p && p.approved != null && p.measured != null ? light({
    tooltip: { trigger: 'axis' }, grid: { left: 60, right: 20, top: 30, bottom: 30 },
    xAxis: { type: 'category', data: ['许可证核定', '实测接入负荷'] }, yAxis: { type: 'value', name: 'm³/d' },
    series: [{ name: demo ? '演示日排水量' : '日排水量', type: 'bar', barMaxWidth: 60,
      data: [{ value: p.approved, itemStyle: { color: '#1677ff' } }, { value: p.measured, itemStyle: { color: p.excess > 0 ? '#dc2626' : '#16a34a' } }] }],
  }) : null, [p?.approved, p?.measured, p?.excess, demo])
  return <Drawer title={h ? displayText(h.name) : '排水户详情'} onClose={onClose} width={680}
    footer={h && <><NetworkLink h={h} />{editable && <Btn kind="pri" onClick={() => setEdit(true)}>维护排水许可</Btn>}</>}>
    {!h ? <Loading st={{ ...st, data: null }} /> : <>
      {demo && <div className="biz-alert biz-warn">演示模式 · 信用画像中的清掏与负荷数据含样例，不作为执法或信用考核依据。</div>}
      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center', marginBottom: 12 }}>
        <Tag c="blue">{displayText(h.industry)}</Tag>{h.level === '重点' && <Tag c="orange">重点排水户</Tag>}<PermitTag p={h.permit} /><RiskTag r={h.risk} />
        <span className="biz-muted">{displayText(h.code)}</span>
      </div>
      <dl className="biz-desc">
        <div><dt>所属厂站</dt><dd>{displayText(h.plantName)}</dd></div><div><dt>行业</dt><dd>{displayText(h.industry)}</dd></div>
        <div><dt>类别</dt><dd>{displayText(h.level)}</dd></div><div><dt>日排水量</dt><dd>{displayNumber(h.dailyFlow, 1)} m³/d</dd></div>
        <div><dt>排水许可</dt><dd><PermitTag p={h.permit} /></dd></div><div><dt>许可到期</dt><dd>{h.permit === '未办' ? '未办证 · 请先办理' : <>{day(h.permitTo)} <DaysLeft d={p.daysLeft} /></>}</dd></div>
        <div><dt>风险等级</dt><dd>{displayText(h.risk)}</dd></div><div><dt>接入检查井</dt><dd>{displayId(h.manholeId)}</dd></div>
        <div><dt>所属片区</dt><dd>{displayId(h.zoneId)}</dd></div><div><dt>坐标</dt><dd>{displayCoordinate(h.lng)}, {displayCoordinate(h.lat)}</dd></div>
      </dl>
      <h4 style={{ margin: '16px 0 8px' }}>信用画像与预处理设施{demo ? '（演示）' : ''}</h4>
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}><CreditTag profile={p} /><CleanTag profile={p} /></div>
      <div className="biz-muted" style={{ margin: '8px 0' }}>
        规则画像从 100 分起：未办许可 −30，已过期 −25，临期 −10；高风险 −25，中风险 −10；清掏黄色 −10、红色 −20；超核定每 5% 扣 5 分，最多 20 分。许可、风险、清掏凭证及日负荷任一缺失时待评估；A ≥90 / B ≥75 / C ≥60 / D &lt;60，非正式信用评级。
      </div>
      <div>{p.score == null ? '许可、风险、清掏凭证或日负荷资料不完整，暂不评分。' : p.deductions.length ? p.deductions.map(([reason, value]) => reason + ' −' + value).join('；') : '已核查项无扣分。'}{p.clean === 'unknown' || p.excess == null ? ' 清掏 / 负荷凭证未齐，需补证复核。' : ''}</div>
      <dl className="biz-desc" style={{ marginTop: 10 }}>
        <div><dt>预处理设施</dt><dd>{displayText(p.facility || (FACILITIES[p.industry] ? '待核查（建议核查' + FACILITIES[p.industry] + '）' : null))}</dd></div>
        <div><dt>清掏周期</dt><dd>{p.cycle == null ? '缺测' : p.cycle + ' 天'}</dd></div>
        <div><dt>上次清掏</dt><dd>{day(p.lastClean)}</dd></div><div><dt>下次应清掏</dt><dd>{displayText(p.nextClean)}</dd></div>
      </dl>
      <h4 style={{ margin: '16px 0 8px' }}>许可证核定日排水量 vs 实测接入负荷{demo ? '（演示）' : ''}</h4>
      <LoadComparison profile={p} />
      {loadChart ? <div style={{ height: 220 }}><Chart option={loadChart} /></div> : <div className="biz-muted" style={{ marginTop: 8 }}>待接入许可核定量及同口径实测日累计（m³/d）。档案日排量和瞬时流量不替代实测日累计。</div>}
      <div className="biz-alert" style={{ marginTop: 12 }}>纳污核查链路：{displayText(h.name)} → 接入检查井 {h.manholeId ? '#' + h.manholeId : '待补证'} → 下游管段 → 排口风险。深链已携带档案定位信息，当前管网页需手动选择接入分支。</div>
      <h4 style={{ margin: '16px 0 8px' }}>偷排漏排 AI 研判</h4>
      <div className="biz-muted" style={{ marginBottom: 8 }}>画像建议需结合原始监测与现场记录人工核查，不作为告警事实或考核结论。</div>
      {ai.loading ? <div className="biz-muted">研判中…</div> : ai.error ? <div className="biz-alert biz-err">{String(ai.error?.message || ai.error)}</div>
        : ai.data && <div className="biz-alert">
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 6 }}>
            <b>{displayText(ai.data.model)}</b>
            <span className="biz-muted">{metricProvenance(ai.data)}</span>
            <div className="biz-sp" />{ai.data.confidence != null && <span className="biz-muted">置信度 <b>{displayNumber(ai.data.confidence, 0)}%</b></span>}
          </div>
          <div>待人工核查的模型画像：{displayText(ai.data.conclusion)}</div>
          {ai.data.evidence && <div style={{ marginTop: 6 }}><span className="biz-muted">依据：</span>{ai.data.evidence}</div>}
          {ai.data.action && <div style={{ marginTop: 6 }}><span className="biz-muted">建议：</span>{ai.data.action}</div>}
        </div>}
      <h4 style={{ margin: '16px 0 8px' }}>接入监测点</h4>
      <Table rows={pts} maxH="240px" empty="该排水户未安装在线监测" columns={[
        { k: 'name', t: '监测点', r: p => displayText(p.name) }, { k: 'code', t: '编号', w: 110, r: p => displayText(p.code) },
        { k: 'last', t: '当前值', num: true, r: p => <><span className={monitorExceedsLimit(p) ? 'biz-over' : ''}>{displayMetric(p.last, p.source, 2)} {displayText(p.unit)}</span><div className="biz-muted" style={{ fontSize: 11 }}>{metricProvenance(p)}</div></> },
        { k: 'limit', t: '排放限值', num: true, r: p => numberOrNull(p.limit) == null ? '缺测' : p.limit > 0 ? `${displayNumber(p.limit, 2)} ${displayText(p.unit)}` : '—' },
        { k: 'online', t: '状态', w: 70, r: p => p.online == null ? '—' : p.online ? <Tag c="green">在线</Tag> : <Tag c="gray">离线</Tag> },
      ]} />
    </>}
    {edit && h && <PermitEdit h={h} levels={st.data.levels || LEVELS} risks={st.data.risks || RISKS} permits={st.data.permits || PERMITS}
      onClose={() => setEdit(false)} onDone={() => { setEdit(false); st.reload(); ai.reload(); onChanged() }} />}
  </Drawer>
}

function PermitEdit({ h, levels, risks, permits, onClose, onDone }) {
  const [v, setV] = useState({ permit: h.permit || '未办', permitTo: h.permitTo ? day(h.permitTo) : '', level: h.level || '', risk: h.risk || '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const none = v.permit === '未办'
  const ok = () => {
    const t = today()
    const msg = !permits.includes(v.permit) ? '请选择许可状态'
      : none ? '' : !v.permitTo ? '请填写许可有效期'
      : v.permitTo < t && v.permit !== '过期' ? '有效期早于今天，许可状态应为“过期”'
      : v.permitTo >= t && v.permit === '过期' ? '有效期未到，许可状态不能为“过期”' : ''
    if (msg) return toast.err(msg)
    run(() => biz.put(`${A}/${h.id}/permit`, { permit: v.permit, permitTo: none ? '' : v.permitTo, level: v.level, risk: v.risk }), '排水许可已更新').then(x => x && onDone(x))
  }
  return <Modal title={`维护排水许可 · ${h.name}`} width={560} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="许可状态" req><Select value={v.permit} onChange={x => setV(o => ({ ...o, permit: x, permitTo: x === '未办' ? '' : o.permitTo }))} options={permits} /></Field>
      <Field label="有效期至" req={!none} hint={none ? '未办证时不填' : '早于今天时状态须为“过期”'}><Input type="date" {...b('permitTo')} disabled={none} /></Field>
      <Field label="类别"><Select {...b('level')} options={levels} /></Field>
      <Field label="风险等级"><Select {...b('risk')} options={risks} /></Field>
    </div>
    <div className="biz-muted" style={{ marginTop: 8 }}>“临期”一般指 90 天内到期；保存后列表、到期提醒与驾驶舱统计同步更新。</div>
  </Modal>
}
