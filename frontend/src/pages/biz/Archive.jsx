// T22-3 档案台账（业务系统浅色版）：排水户档案——组合筛选分页、行业/许可/风险统计、许可到期提醒、详情（接入监测点 + AI 研判）与排水许可维护
// 接口走 /api/biz/archive/*（统计与 AI 研判复用驾驶舱 drHouseholdStats / drHouseholdAI，数据按 PlantIDs 过滤）；
// 许可维护按钮码 archive.household.edit。驾驶舱旧地址 /drainage/household 经 LEGACY 重定向到本页。
import React, { useMemo, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { api, http } from '../../api'
import { Chart } from '../../components/ui'
import { exportCsv, NUM_STYLE } from './ReportMonthly'
import './archive-t29.css'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, toast, fmtN, today, light,
} from './kit'

const archiveChart = option => light({ animation: false, ...option })

const ARCHIVE_ENTITIES = [
  { k: 'household', n: '排水户档案', badge: '一户一档' },
  { k: 'plant', n: '水厂档案', badge: '一厂一档' },
  { k: 'pump', n: '泵站档案', badge: '一泵一档' },
  { k: 'network', n: '管网档案', badge: '一管一档' },
  { k: 'supply', n: '供水户档案', badge: '一户一档' },
]

export default function Archive() {
  const [qs, setQs] = useQS()
  const entity = ARCHIVE_ENTITIES.some(x => x.k === qs('entity')) ? qs('entity') : 'household'
  const switchEntity = next => setQs({
    entity: next === 'household' ? '' : next,
    id: '',
    industry: '',
    level: '',
    permit: '',
    risk: '',
    expire: '',
    quick: '',
    kw: '',
  })
  return (
    <div className="t29-archive-shell">
      {entity === 'household' && <Household entity={entity} onSwitchEntity={switchEntity} />}
      {entity === 'plant' && <PlantArchive entity={entity} onSwitchEntity={switchEntity} />}
      {entity === 'pump' && <PumpArchive entity={entity} onSwitchEntity={switchEntity} />}
      {entity === 'network' && <NetworkArchive entity={entity} onSwitchEntity={switchEntity} />}
      {entity === 'supply' && <SupplyUserArchive entity={entity} onSwitchEntity={switchEntity} />}
    </div>
  )
}

function EntityBar({ entity, onSwitchEntity }) {
  return (
    <div role="tablist" aria-label="一户一档分类" style={{
      flex: 'none', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap',
      padding: '6px 10px', borderRadius: 10, background: '#fff', border: '1px solid #e6ecf5',
    }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        {ARCHIVE_ENTITIES.map(item => {
          const active = entity === item.k
          return (
            <button key={item.k} type="button" role="tab" aria-selected={active}
              className={'biz-chip-f' + (active ? ' biz-on' : '')}
              onClick={() => onSwitchEntity(item.k)}>
              <span>{item.n}</span>
              <span style={{ fontSize: 10.5, opacity: active ? .95 : .7 }}>{item.badge}</span>
            </button>
          )
        })}
      </div>
      <span className="biz-muted" style={{ fontSize: 12 }}>水厂 · 泵站 · 管网 · 排水户 · 供水户（按组织权限范围隔离）</span>
    </div>
  )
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

const CSV_EMPTY = '-'.repeat(2)
const csvText = v => {
  if (v == null) return CSV_EMPTY
  const s = String(v).trim()
  return s === '' || s === '—' || s === '缺测' ? CSV_EMPTY : s
}
const csvNumber = (v, digits = 0) => {
  const n = finiteNumber(v)
  return n == null ? CSV_EMPTY : Number(n).toFixed(digits)
}
const csvDate = v => {
  if (v == null) return CSV_EMPTY
  const s = String(v).trim().slice(0, 10)
  return /^\d{4}-\d{2}-\d{2}$/.test(s) ? s : CSV_EMPTY
}
const lastUpdatedOf = row => row?.updatedAt || row?.updated_at || row?.asOf || row?.as_of || row?.lastUpdate || row?.modifiedAt || ''
const STATUS_LABELS = {
  running: '运行', normal: '正常', active: '正常',
  standby: '备用', building: '在建',
  maintain: '检修', warning: '预警',
  fault: '故障', offline: '离线', stopped: '停运',
}
const statusLabel = s => STATUS_LABELS[String(s || '').trim()] || csvText(s)

function householdAlertReasons(h) {
  const reasons = []
  const p = h.profile || householdProfile(h, false)
  if (h.permit === '未办') reasons.push('未办排水许可')
  else if ((p.daysLeft != null && p.daysLeft < 0) || h.permit === '过期') reasons.push('许可已过期')
  else if ((p.daysLeft != null && p.daysLeft <= 90) || h.permit === '临期') reasons.push(p.daysLeft != null ? `许可${p.daysLeft}天内到期` : '许可临期')
  if (h.risk === '高') reasons.push('高风险')
  if (p.clean === 'red') reasons.push(`清掏红色超期${p.overdue}天`)
  else if (p.clean === 'yellow') reasons.push(`清掏黄色超期${p.overdue}天`)
  if (p.excess != null && p.excess > 0) reasons.push('接入超核定')
  return reasons
}
const isHouseholdAlert = h => householdAlertReasons(h).length > 0

function plantAlertReasons(p) {
  const reasons = []
  if (p.status === 'fault') reasons.push('运行故障')
  else if (p.status === 'warning') reasons.push('运行预警')
  else if (p.status === 'maintain') reasons.push('检修中')
  else if (p.status === 'offline' || p.status === 'stopped') reasons.push('停运/离线')
  const exp = dateValue(p.permitTo || p.licenseExpiry)
  const now = dateValue(today())
  if (exp != null && now != null) {
    const left = Math.floor((exp - now) / 86400000)
    if (left < 0) reasons.push('排污许可已过期')
    else if (left <= 90) reasons.push(`排污许可${left}天内到期`)
  }
  return reasons
}

function pumpAlertReasons(p) {
  const reasons = []
  if (p.status === 'fault') reasons.push('运行故障')
  else if (p.status === 'warning') reasons.push('运行预警')
  else if (p.status === 'maintain') reasons.push('检修中')
  else if (p.status === 'offline' || p.status === 'stopped') reasons.push('停运/离线')
  return reasons
}

function networkAlertReasons(z) {
  const reasons = []
  if (z.grade === 'C' || z.grade === 'D') reasons.push(`健康等级${z.grade}级`)
  if (numberOrNull(z.highRisk) > 0) reasons.push(`高风险管段${z.highRisk}段`)
  if (numberOrNull(z.cctv34) > 0) reasons.push(`CCTV 3/4级缺陷${z.cctv34}处`)
  if (numberOrNull(z.risk) >= 70) reasons.push(`管段高风险(${z.risk})`)
  return reasons
}

function supplyAlertReasons(d) {
  const reasons = []
  if (d.mnfOver) reasons.push('夜间最小流量偏高')
  if (numberOrNull(d.nrw) > 12) reasons.push(`漏损率超12%(${fmtN(d.nrw, 1)}%)`)
  return reasons
}

async function loadAllHouseholds(params) {
  const first = await biz.get(A, { ...params, page: 1, size: 200 })
  const list = [...(first?.list || [])]
  const total = numberOrNull(first?.total)
  if (total != null && total > list.length) {
    const pages = Math.min(5, Math.ceil(total / 200))
    for (let p = 2; p <= pages; p++) {
      const next = await biz.get(A, { ...params, page: p, size: 200 })
      const chunk = next?.list || []
      if (!chunk.length) break
      list.push(...chunk)
      if (list.length >= total) break
    }
  }
  return { list, total: total ?? list.length }
}

function QuickStatusFilter({ value, onChange, items }) {
  return (
    <div role="group" aria-label="快捷状态筛选" style={{ display: 'inline-flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
      {items.map(it => {
        const on = value === it.k
        return (
          <button
            key={it.k || 'all'}
            type="button"
            aria-pressed={on}
            className={'biz-chip-f' + (on ? ' biz-on' : '')}
            style={{ height: 28, padding: '0 10px', fontSize: 12 }}
            onClick={() => onChange(it.k)}
          >
            <span>{it.n}</span>
            {it.count != null && <b style={{ ...NUM_STYLE, fontSize: 11.5 }}>{it.count}</b>}
          </button>
        )
      })}
    </div>
  )
}

function CreditTag({ profile: p }) {
  return p.grade ? <Tag c={CREDIT_C[p.grade]} title="规则画像，非正式信用评级"><span style={NUM_STYLE}>{p.grade} 级 · {p.score} 分</span></Tag> : <Tag c="gray">待评估</Tag>
}
function CleanTag({ profile: p }) {
  const remaining = p.cycle - p.age
  return <Tag c={p.clean === 'red' ? 'red' : p.clean === 'yellow' ? 'orange' : p.clean === 'normal' ? 'green' : 'gray'}>
    <span style={NUM_STYLE}>
      {p.clean === 'unknown' ? '清掏待补证' : p.clean === 'normal' ? remaining === 0 ? '今日到期' : '周期内 · ' + remaining + ' 天后到期' : (p.clean === 'red' ? '红色' : '黄色') + '预警 · 超期 ' + p.overdue + ' 天'}
    </span>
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
  return <div style={{ minWidth: 170, ...NUM_STYLE }}>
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
  const creditChart = useMemo(() => archiveChart({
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
  : <span className={d < 0 ? 'biz-over' : 'biz-muted'} style={{ ...NUM_STYLE, fontSize: 12, color: d >= 0 && d <= 30 ? '#d97706' : undefined }}>{d < 0 ? `已过期 ${-d} 天` : `剩余 ${d} 天`}</span>

function DrawerLayer({ step, title, badge, children }) {
  return (
    <section style={{
      border: '1px solid #e6ecf5', borderRadius: 10, padding: '12px 14px', marginBottom: 12, background: '#fff',
    }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, marginBottom: 10 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <span style={{
            display: 'inline-flex', alignItems: 'center', justifyContent: 'center', height: 20, padding: '0 7px',
            borderRadius: 6, background: '#eff6ff', color: '#1d4ed8', fontSize: 11, fontWeight: 700,
          }}>{step}</span>
          <b style={{ fontSize: 14, color: '#0f172a' }}>{title}</b>
        </div>
        {badge}
      </div>
      {children}
    </section>
  )
}

function ArchiveCardGrid({ items, empty, selectedId, onSelect, renderCard }) {
  if (!items?.length) return <div className="biz-empty" style={{ flex: '1 1 auto' }}>{empty || '暂无档案记录'}</div>
  return (
    <div style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', padding: 14 }}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))', gap: 12 }}>
        {items.map((item, idx) => {
          const on = selectedId != null && String(item.id) === String(selectedId)
          return (
            <div key={item.id ?? idx} onClick={() => onSelect?.(item)} style={{
              cursor: onSelect ? 'pointer' : 'default',
              borderRadius: 12, padding: '12px 14px',
              background: on ? '#f5f9ff' : '#fff',
              border: `1px solid ${on ? '#1677ff' : '#e6ecf5'}`,
              boxShadow: on ? '0 0 0 2px rgba(22,119,255,.12)' : '0 1px 3px rgba(15,23,42,.04)',
              display: 'flex', flexDirection: 'column', gap: 8,
            }}>
              {renderCard(item)}
            </div>
          )
        })}
      </div>
    </div>
  )
}

function Household({ entity, onSwitchEntity }) {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const f = { plantId: qs('plantId'), industry: qs('industry'), level: qs('level'), permit: qs('permit'), risk: qs('risk'), kw: qs('kw'), expire: qs('expire'), quick: qs('quick') }
  const id = qs('id')
  const [page, setPage] = useState(1)
  const [demo, setDemo] = useState(false)
  const [viewMode, setViewMode] = useState('table')
  const [exporting, setExporting] = useState(false)
  const stats = useLoad(() => biz.get(A + '/stats'), [])
  const exp = useLoad(() => biz.get(A + '/expiring'), [])
  const queryParams = {
    plantId: f.plantId, industry: f.industry, level: f.level, permit: f.permit, risk: f.risk, kw: f.kw, expire: f.expire,
    sort: f.expire || f.quick === 'alert' ? 'permitTo' : '',
  }
  const serverPage = f.quick ? 0 : page
  const list = useLoad(
    () => f.quick ? loadAllHouseholds(queryParams) : biz.get(A, { ...queryParams, page, size: SIZE }),
    [f.plantId, f.industry, f.level, f.permit, f.risk, f.kw, f.expire, f.quick, serverPage]
  )
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { list.reload(); stats.reload(); exp.reload() }
  const s = stats.loading || stats.error ? null : stats.data, e = exp.loading || exp.error ? null : exp.data
  const d = list.loading || list.error ? null : list.data
  const asOf = today()
  const allRows = useMemo(() => (d?.list || []).map(h => ({ ...h, profile: householdProfile(h, demo, asOf) })), [d, demo, asOf])
  const filteredRows = useMemo(() => {
    if (f.quick === 'alert') return allRows.filter(isHouseholdAlert)
    if (f.quick === 'normal') return allRows.filter(h => !isHouseholdAlert(h))
    return allRows
  }, [allRows, f.quick])
  const rows = useMemo(
    () => f.quick ? filteredRows.slice((page - 1) * SIZE, page * SIZE) : filteredRows,
    [filteredRows, f.quick, page]
  )
  const displayTotal = f.quick ? filteredRows.length : numberOrNull(d?.total)
  const quickAlertCount = useMemo(() => {
    if (f.quick) return allRows.filter(isHouseholdAlert).length
    if (displayTotal != null && displayTotal <= SIZE) return allRows.filter(isHouseholdAlert).length
    return null
  }, [allRows, f.quick, displayTotal])
  const totalCounts = sumCounts(s?.industry)
  const total = totalCounts.value
  const totalLabel = displayNumber(total)

  const buildHouseholdCsvRows = items => items.map(h => {
    const p = h.profile || householdProfile(h, demo, asOf)
    const reasons = householdAlertReasons({ ...h, profile: p })
    return [
      csvText(h.code),
      csvText(h.name),
      csvText([h.plantName, h.zoneId ? '片区#' + h.zoneId : ''].filter(Boolean).join(' / ')),
      csvText(['排水许可证', h.industry, h.level ? h.level + '排水户' : ''].filter(Boolean).join(' · ')),
      csvText(h.permit),
      h.permit === '未办' ? '未办证' : csvDate(h.permitTo),
      h.permit === '未办' ? CSV_EMPTY : csvNumber(p.daysLeft),
      csvNumber(h.dailyFlow, 1),
      h.risk ? h.risk + '风险' : CSV_EMPTY,
      p.grade ? `${p.grade}级(${p.score}分)` : CSV_EMPTY,
      reasons.length ? reasons.join('；') : '正常',
      csvDate(lastUpdatedOf(h)),
    ]
  })
  const HOUSEHOLD_CSV_HEADERS = [
    '编号', '实体名称', '厂站/区域', '证照/档案类别', '许可状态', '有效期',
    '到期倒计时(天)', '档案日排量(m³/d)', '风险等级', '信用画像', '预警或异常状态', '末次更新日期',
  ]
  const handleExport = async () => {
    if (!rows.length || exporting) return
    setExporting(true)
    try {
      let target = f.quick ? filteredRows : rows
      if (!f.quick && displayTotal != null && displayTotal > rows.length) {
        try {
          const all = await loadAllHouseholds(queryParams)
          target = (all?.list || []).map(h => ({ ...h, profile: householdProfile(h, demo, asOf) }))
        } catch {
          target = rows
        }
      }
      exportCsv(`排水户合规台账_${today()}.csv`, HOUSEHOLD_CSV_HEADERS, buildHouseholdCsvRows(target))
      toast.ok(`已导出 ${target.length} 条排水户台账`)
    } finally {
      setExporting(false)
    }
  }
  const handleExportExpiring = () => {
    const items = (e?.list || []).map(h => ({ ...h, profile: householdProfile(h, false, asOf) }))
    if (!items.length) return
    exportCsv(`排污排水许可到期预警_${today()}.csv`, HOUSEHOLD_CSV_HEADERS, buildHouseholdCsvRows(items))
    toast.ok(`已导出 ${items.length} 条许可到期预警`)
  }

  const indO = useMemo(() => s?.industry && archiveChart({
    grid: { left: 64, right: 36, top: 8, bottom: 8 },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: s.industry.map(x => x.k) },
    series: [{ name: '户数', type: 'bar', barMaxWidth: 12, data: s.industry.map(x => numberOrNull(x.n)), label: { show: true, position: 'right', color: '#5b6b80' } }],
  }), [s])
  const PC = { 有效: '#16a34a', 临期: '#d97706', 过期: '#dc2626', 未办: '#7c3aed' }
  const permitO = useMemo(() => s?.permit && archiveChart({
    tooltip: { trigger: 'item' }, legend: { orient: 'vertical', right: 8, top: 'middle' },
    series: [{ type: 'pie', radius: ['45%', '70%'], center: ['36%', '50%'], label: { show: false },
      data: PERMITS.map(k => ({ name: k, value: cnt(s.permit, k), itemStyle: { color: PC[k] } })) }],
  }), [s])
  const expO = useMemo(() => s?.expiry && archiveChart({
    grid: { left: 40, right: 10, top: 16, bottom: 36 },
    xAxis: { type: 'category', data: s.expiry.map(x => String(displayText(x.month)).slice(2)), axisLabel: { rotate: 40 } }, yAxis: { type: 'value', minInterval: 1 },
    series: [{ name: '许可证到期', type: 'bar', barMaxWidth: 16, data: s.expiry.map(x => {
      const value = numberOrNull(x.n)
      return { value, itemStyle: { color: value == null ? '#94a3b8' : x.past ? '#dc2626' : value > 300 ? '#d97706' : '#3b82f6' } }
    }) }],
  }), [s])

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <EntityBar entity={entity} onSwitchEntity={onSwitchEntity} />
      <div className="biz-stats t29-archive-stats">
        <Stat k="排水户" v={s ? totalLabel : stats.loading ? '加载中' : '缺测'} unit="户" sub={s ? `${totalCounts.known}/${totalCounts.total} 有值` : undefined} onClick={() => pick({ level: '', permit: '', risk: '', expire: '', quick: '' })} />
        <Stat k="重点排水户" v={s ? displayNumber(cnt(s.level, '重点')) : stats.loading ? '加载中' : '缺测'} unit="户" color="#d97706" onClick={() => pick({ level: '重点' })} />
        <Stat k="高风险" v={s ? displayNumber(cnt(s.risk, '高')) : stats.loading ? '加载中' : '缺测'} unit="户" color="#dc2626" onClick={() => pick({ risk: '高' })} />
        <Stat k="许可已过期" v={e ? displayNumber(e.expired) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.expired) > 0 ? '#dc2626' : undefined} onClick={() => pick({ expire: 'expired', permit: '', quick: '' })} />
        <Stat k="30 天内到期" v={e ? displayNumber(e.in30) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.in30) > 0 ? '#d97706' : undefined} onClick={() => pick({ expire: '30', permit: '', quick: '' })} />
        <Stat k="90 天内到期" v={e ? displayNumber(e.in90) : exp.loading ? '加载中' : '缺测'} unit="户" onClick={() => pick({ expire: '90', permit: '', quick: '' })} />
        <Stat k="未办许可" v={e ? displayNumber(e.none) : exp.loading ? '加载中' : '缺测'} unit="户" color={numberOrNull(e?.none) > 0 ? '#7c3aed' : undefined} onClick={() => pick({ permit: '未办', expire: '', quick: '' })} />
      </div>
      <Tabs value={f.expire} onChange={v => pick({ expire: v })} items={EXPIRE} />
      <Card flush title="排水户档案" className="t29-archive-table-card" ext={<>
        <QuickStatusFilter value={f.quick} onChange={v => pick({ quick: v })} items={[
          { k: '', n: '全部' },
          { k: 'alert', n: '即将到期或异常', count: quickAlertCount },
          { k: 'normal', n: '合规正常' },
        ]} />
        <PlantSelect plants={plants} value={f.plantId} onChange={v => pick({ plantId: v })} />
        <Select value={f.industry} onChange={v => pick({ industry: v })} all="全部行业" options={(s?.industry || []).map(x => x.k)} />
        <Select value={f.level} onChange={v => pick({ level: v })} all="全部类别" options={LEVELS} />
        <Select value={f.permit} onChange={v => pick({ permit: v })} all="全部许可状态" options={PERMITS} />
        <Select value={f.risk} onChange={v => pick({ risk: v })} all="全部风险" options={RISKS} />
        <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="编号/名称" />
        <Btn sm kind={viewMode === 'table' ? 'pri' : undefined} onClick={() => setViewMode('table')}>台账</Btn>
        <Btn sm kind={viewMode === 'cards' ? 'pri' : undefined} onClick={() => setViewMode('cards')}>一户一档卡</Btn>
        <Btn sm icon="file" loading={exporting} disabled={!rows.length} onClick={handleExport}>导出 CSV</Btn>
        <Btn sm onClick={reload}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {!d ? <Loading st={{ ...list, data: null }} /> : <>
            {viewMode === 'cards' ? (
              <ArchiveCardGrid items={rows} selectedId={id} onSelect={h => setQs({ id: h.id })} empty="暂无符合条件的排水户档案" renderCard={h => <>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontWeight: 700, fontSize: 14, color: '#0f172a', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{displayText(h.name)}</div>
                    <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{displayText(h.code)} · {displayText(h.plantName)}</div>
                  </div>
                  <CreditTag profile={h.profile} />
                </div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  <Tag c="blue">{displayText(h.industry)}</Tag>
                  {h.level === '重点' && <Tag c="orange">重点</Tag>}
                  <PermitTag p={h.permit} />
                  <RiskTag r={h.risk} />
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12 }}>
                  <div><div className="biz-muted">档案日排量</div><b style={NUM_STYLE}>{displayNumber(h.dailyFlow, 1)} m³/d</b></div>
                  <div><div className="biz-muted">许可到期</div><div style={NUM_STYLE}>{h.permit === '未办' ? '未办证' : <>{day(h.permitTo)} <DaysLeft d={h.profile.daysLeft} /></>}</div></div>
                </div>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <CleanTag profile={h.profile} />
                  <NetworkLink h={h} compact />
                </div>
              </>} />
            ) : (
              <Table rows={rows} maxH="100%" selected={Number(id)} onRow={h => setQs({ id: h.id })} rowClass={h => (h.profile.clean === 'red' || h.profile.daysLeft < 0) && 'biz-row-over'} columns={[
                { k: 'code', t: '编号', w: 110, r: h => <span style={NUM_STYLE}>{displayText(h.code)}</span> },
                { k: 'name', t: '排水户名称', r: h => <span title={displayText(h.name)}>{displayText(h.name)}</span> },
                { k: 'plantName', t: '所属厂站', w: 140, r: h => displayText(h.plantName) },
                { k: 'industry', t: '行业', w: 90, r: h => displayText(h.industry) },
                { k: 'credit', t: '信用画像', w: 120, r: h => <CreditTag profile={h.profile} /> },
                { k: 'clean', t: '预处理设施 / 清掏', w: 210, r: h => <><div>{h.profile.facility || '设施待核查'}{demo && <Tag c="orange">演示</Tag>}</div><CleanTag profile={h.profile} /></> },
                { k: 'level', t: '类别', w: 70, r: h => h.level === '重点' ? <Tag c="orange">重点</Tag> : h.level === '一般' ? <Tag c="gray">一般</Tag> : displayText(h.level) },
                { k: 'dailyFlow', t: '档案日排量 m³/d', w: 110, num: true, r: h => displayNumber(h.dailyFlow, 1) },
                { k: 'load', t: '许可核定 / 实测接入 m³/d' + (demo ? '（演示）' : ''), w: 220, r: h => <LoadComparison profile={h.profile} /> },
                { k: 'permit', t: '排水许可', w: 80, r: h => <PermitTag p={h.permit} /> },
                { k: 'permitTo', t: '许可到期倒计时', w: 170, r: h => h.permit === '未办' ? <span className="biz-muted">未办证 · 请先办理</span> : <span style={NUM_STYLE}>{day(h.permitTo)} <DaysLeft d={h.profile.daysLeft} /></span> },
                { k: 'risk', t: '风险', w: 80, r: h => <RiskTag r={h.risk} /> },
                { k: 'updatedAt', t: '末次更新', w: 108, r: h => <span style={NUM_STYLE}>{day(lastUpdatedOf(h))}</span> },
                { k: 'op', t: '纳污管网溯源', w: 150, r: h => <NetworkLink h={h} compact /> },
              ]} />
            )}
            {displayTotal != null
              ? <Pager page={page} size={SIZE} total={displayTotal} onChange={setPage} />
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
          <div className="biz-muted" style={{ marginTop: 8 }}>信用与清掏统计覆盖当前筛选的本页样本，翻页后同步变化；全量许可统计见上方。核查日期：<span style={NUM_STYLE}>{asOf}</span>。</div>
        </Card>
        {d && <ProfileSummary rows={rows} demo={demo} />}
        <div className="t29-archive-grid t29-archive-grid-two">
          <Card flush title="许可到期提醒" ext={<>
            <span className="biz-muted">已过期与 90 天内到期，重点户优先，最多 50 条</span>
            <Btn sm icon="file" disabled={!e?.list?.length} onClick={handleExportExpiring}>导出到期 CSV</Btn>
          </>}>
            {!e ? <Loading st={{ ...exp, data: null }} /> : <Table rows={e.list} maxH="260px" onRow={h => setQs({ id: h.id })} empty="90 天内无到期许可" columns={[
              { k: 'name', t: '排水户', r: h => <>{h.level === '重点' && <Tag c="orange">重点</Tag>} {displayText(h.name)}</> },
              { k: 'plantName', t: '厂站', w: 130, r: h => displayText(h.plantName) },
              { k: 'permitTo', t: '到期日', w: 108, r: h => <span style={NUM_STYLE}>{day(h.permitTo)}</span> },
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
  const loadChart = useMemo(() => p && p.approved != null && p.measured != null ? archiveChart({
    tooltip: { trigger: 'axis' }, grid: { left: 60, right: 20, top: 30, bottom: 30 },
    xAxis: { type: 'category', data: ['许可证核定', '实测接入负荷'] }, yAxis: { type: 'value', name: 'm³/d' },
    series: [{ name: demo ? '演示日排水量' : '日排水量', type: 'bar', barMaxWidth: 60,
      data: [{ value: p.approved, itemStyle: { color: '#1677ff' } }, { value: p.measured, itemStyle: { color: p.excess > 0 ? '#dc2626' : '#16a34a' } }] }],
  }) : null, [p?.approved, p?.measured, p?.excess, demo])
  return <Drawer title={h ? displayText(h.name) : '排水户详情'} sub={h ? `排水户一户一档 · ${displayText(h.code)}` : undefined} onClose={onClose} width={720}
    footer={h && <><NetworkLink h={h} />{editable && <Btn kind="pri" onClick={() => setEdit(true)}>维护排水许可</Btn>}</>}>
    {!h ? <Loading st={{ ...st, data: null }} /> : <>
      {demo && <div className="biz-alert biz-warn">演示模式 · 信用画像中的清掏与负荷数据含样例，不作为执法或信用考核依据。</div>}
      <DrawerLayer step="L1" title="身份标识与风险态势" badge={<CreditTag profile={p} />}>
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center', marginBottom: 10 }}>
          <Tag c="blue">{displayText(h.industry)}</Tag>{h.level === '重点' && <Tag c="orange">重点排水户</Tag>}<PermitTag p={h.permit} /><RiskTag r={h.risk} /><CleanTag profile={p} />
          <span className="biz-muted" style={NUM_STYLE}>{displayText(h.code)}</span>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12.5 }}>
          <div><div className="biz-muted">档案日排量</div><b style={NUM_STYLE}>{displayNumber(h.dailyFlow, 1)} m³/d</b></div>
          <div><div className="biz-muted">许可有效期</div><div style={NUM_STYLE}>{h.permit === '未办' ? '未办证 · 请先办理' : <>{day(h.permitTo)} <DaysLeft d={p.daysLeft} /></>}</div></div>
          <div><div className="biz-muted">在线监测点</div><b style={NUM_STYLE}>{pts.length} 个</b></div>
        </div>
      </DrawerLayer>
      <DrawerLayer step="L2" title="基础台账与空间定位">
        <dl className="biz-desc" style={{ marginBottom: 0 }}>
          <div><dt>所属厂站</dt><dd>{displayText(h.plantName)}</dd></div><div><dt>行业</dt><dd>{displayText(h.industry)}</dd></div>
          <div><dt>类别</dt><dd>{displayText(h.level)}</dd></div><div><dt>日排水量</dt><dd style={NUM_STYLE}>{displayNumber(h.dailyFlow, 1)} m³/d</dd></div>
          <div><dt>排水许可</dt><dd><PermitTag p={h.permit} /></dd></div><div><dt>许可到期</dt><dd style={NUM_STYLE}>{h.permit === '未办' ? '未办证 · 请先办理' : <>{day(h.permitTo)} <DaysLeft d={p.daysLeft} /></>}</dd></div>
          <div><dt>风险等级</dt><dd>{displayText(h.risk)}</dd></div><div><dt>接入检查井</dt><dd style={NUM_STYLE}>{displayId(h.manholeId)}</dd></div>
          <div><dt>所属片区</dt><dd style={NUM_STYLE}>{displayId(h.zoneId)}</dd></div><div><dt>坐标</dt><dd style={NUM_STYLE}>{displayCoordinate(h.lng)}, {displayCoordinate(h.lat)}</dd></div>
        </dl>
      </DrawerLayer>
      <DrawerLayer step="L3" title={`许可合规、预处理清掏与负荷对比${demo ? '（演示）' : ''}`} badge={<CleanTag profile={p} />}>
        <div className="biz-muted" style={{ marginBottom: 6 }}>
          规则画像从 100 分起：未办许可 −30，已过期 −25，临期 −10；高风险 −25，中风险 −10；清掏黄色 −10、红色 −20；超核定每 5% 扣 5 分，最多 20 分。许可、风险、清掏凭证及日负荷任一缺失时待评估；A ≥90 / B ≥75 / C ≥60 / D &lt;60，非正式信用评级。
        </div>
        <div style={{ marginBottom: 8 }}>{p.score == null ? '许可、风险、清掏凭证或日负荷资料不完整，暂不评分。' : p.deductions.length ? p.deductions.map(([reason, value]) => reason + ' −' + value).join('；') : '已核查项无扣分。'}{p.clean === 'unknown' || p.excess == null ? ' 清掏 / 负荷凭证未齐，需补证复核。' : ''}</div>
        <dl className="biz-desc">
          <div><dt>预处理设施</dt><dd>{displayText(p.facility || (FACILITIES[p.industry] ? '待核查（建议核查' + FACILITIES[p.industry] + '）' : null))}</dd></div>
          <div><dt>清掏周期</dt><dd style={NUM_STYLE}>{p.cycle == null ? '缺测' : p.cycle + ' 天'}</dd></div>
          <div><dt>上次清掏</dt><dd style={NUM_STYLE}>{day(p.lastClean)}</dd></div><div><dt>下次应清掏</dt><dd style={NUM_STYLE}>{displayText(p.nextClean)}</dd></div>
        </dl>
        <LoadComparison profile={p} />
        {loadChart ? <div style={{ height: 220 }}><Chart option={loadChart} /></div> : <div className="biz-muted" style={{ marginTop: 8 }}>待接入许可核定量及同口径实测日累计（m³/d）。档案日排量和瞬时流量不替代实测日累计。</div>}
        <div className="biz-alert" style={{ marginTop: 12, marginBottom: 0 }}>纳污核查链路：{displayText(h.name)} → 接入检查井 {h.manholeId ? '#' + h.manholeId : '待补证'} → 下游管段 → 排口风险。深链已携带档案定位信息，当前管网页需手动选择接入分支。</div>
      </DrawerLayer>
      <DrawerLayer step="L4" title="偷排漏排 AI 研判与在线监测点">
        <div className="biz-muted" style={{ marginBottom: 8 }}>画像建议需结合原始监测与现场记录人工核查，不作为告警事实或考核结论。</div>
        {ai.loading ? <div className="biz-muted">研判中…</div> : ai.error ? <div className="biz-alert biz-err">{String(ai.error?.message || ai.error)}</div>
          : ai.data && <div className="biz-alert">
            <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 6 }}>
              <b>{displayText(ai.data.model)}</b>
              <span className="biz-muted">{metricProvenance(ai.data)}</span>
              <div className="biz-sp" />{ai.data.confidence != null && <span className="biz-muted">置信度 <b style={NUM_STYLE}>{displayNumber(ai.data.confidence, 0)}%</b></span>}
            </div>
            <div>待人工核查的模型画像：{displayText(ai.data.conclusion)}</div>
            {ai.data.evidence && <div style={{ marginTop: 6 }}><span className="biz-muted">依据：</span>{ai.data.evidence}</div>}
            {ai.data.action && <div style={{ marginTop: 6 }}><span className="biz-muted">建议：</span>{ai.data.action}</div>}
          </div>}
        <Table rows={pts} maxH="240px" empty="该排水户未安装在线监测" columns={[
          { k: 'name', t: '监测点', r: p => displayText(p.name) }, { k: 'code', t: '编号', w: 110, r: p => <span style={NUM_STYLE}>{displayText(p.code)}</span> },
          { k: 'last', t: '当前值', num: true, r: p => <><span className={monitorExceedsLimit(p) ? 'biz-over' : ''}>{displayMetric(p.last, p.source, 2)} {displayText(p.unit)}</span><div className="biz-muted" style={{ fontSize: 11 }}>{metricProvenance(p)}</div></> },
          { k: 'limit', t: '排放限值', num: true, r: p => numberOrNull(p.limit) == null ? '缺测' : p.limit > 0 ? `${displayNumber(p.limit, 2)} ${displayText(p.unit)}` : '—' },
          { k: 'online', t: '状态', w: 70, r: p => p.online == null ? '—' : p.online ? <Tag c="green">在线</Tag> : <Tag c="gray">离线</Tag> },
        ]} />
      </DrawerLayer>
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

// ---------------------------------------------------------------- 权限安全汇总辅助（缺测不兜底为零）
function sumField(rows, getter) {
  let acc = null
  for (const row of rows || []) {
    const val = numberOrNull(getter(row))
    if (val != null) acc = acc == null ? val : acc + val
  }
  return acc
}

function StatusPill({ status }) {
  const s = String(status || '').trim()
  const map = {
    running: ['运行', 'green'], normal: ['正常', 'green'], active: ['正常', 'green'],
    standby: ['备用', 'blue'], building: ['在建', 'blue'],
    maintain: ['检修', 'orange'], warning: ['预警', 'orange'],
    fault: ['故障', 'red'], offline: ['离线', 'gray'], stopped: ['停运', 'gray'],
  }
  const [label, color] = map[s] || [displayText(s), 'gray']
  return <Tag c={color}>{label}</Tag>
}

// ---------------------------------------------------------------- 水厂一厂一档
function PlantArchive({ entity, onSwitchEntity }) {
  const { menu } = useBiz()
  const [qs, setQs] = useQS()
  const id = qs('id'), kw = qs('kw'), quick = qs('quick')
  const [viewMode, setViewMode] = useState('cards')
  const hasEquip = menu('equip')
  const st = useLoad(() => api.plants(), [])
  const eqSt = useLoad(() => hasEquip ? biz.get('/equip/assets/plants', { keyword: kw, size: 200 }) : Promise.resolve(null), [hasEquip, kw])
  const baseRows = useMemo(() => {
    const eqMap = new Map((eqSt.data?.list || []).map(x => [x.id, x]))
    const base = (st.data || []).map(p => ({ ...p, ...(eqMap.get(p.id) || {}) }))
    if (!kw) return base
    const q = kw.toLowerCase()
    return base.filter(x => [x.name, x.shortName, x.orgCode, x.district, x.process, x.standard, statusLabel(x.status)].some(v => String(v || '').toLowerCase().includes(q)))
  }, [st.data, eqSt.data, kw])
  const alertCount = useMemo(() => baseRows.filter(x => plantAlertReasons(x).length > 0).length, [baseRows])
  const rows = useMemo(() => {
    if (quick === 'alert') return baseRows.filter(x => plantAlertReasons(x).length > 0)
    if (quick === 'normal') return baseRows.filter(x => plantAlertReasons(x).length === 0)
    return baseRows
  }, [baseRows, quick])
  const totalCap = sumField(baseRows, x => x.capacity)
  const runningN = baseRows.filter(x => x.status === 'running').length
  const sel = rows.find(x => String(x.id) === String(id)) || baseRows.find(x => String(x.id) === String(id))
  const handleExport = () => {
    if (!rows.length) return
    exportCsv(
      `水厂一厂一档台账_${today()}.csv`,
      ['实体名称', '厂站/区域', '证照/档案类别', '工艺路线', '排放/出厂标准', '设计规模(万m³/d)', '投运年份', '有效期', '预警或异常状态', '末次更新日期'],
      rows.map(p => {
        const reasons = plantAlertReasons(p)
        return [
          csvText(p.name),
          csvText([p.shortName, p.district].filter(Boolean).join(' / ')),
          csvText(p.facilityName ? `水厂档案 · ${p.facilityName}` : '水厂一厂一档'),
          csvText(p.process),
          csvText(p.standard),
          csvNumber(p.capacity, 1),
          csvNumber(p.builtYear),
          csvDate(p.permitTo || p.licenseExpiry),
          reasons.length ? reasons.join('；') : statusLabel(p.status),
          csvDate(lastUpdatedOf(p)),
        ]
      })
    )
    toast.ok(`已导出 ${rows.length} 条水厂档案`)
  }

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <EntityBar entity={entity} onSwitchEntity={onSwitchEntity} />
      <div className="biz-stats t29-archive-stats">
        <Stat k="水厂 / 厂站" v={st.loading ? '加载中' : displayNumber(baseRows.length)} unit="座" sub="权限范围内厂站" onClick={() => setQs({ quick: '' })} />
        <Stat k="在运厂站" v={st.loading ? '加载中' : displayNumber(runningN)} unit="座" color="#16a34a" onClick={() => setQs({ quick: 'normal' })} />
        <Stat k="即将到期或异常" v={st.loading ? '加载中' : displayNumber(alertCount)} unit="座" color={alertCount > 0 ? '#dc2626' : '#16a34a'} onClick={() => setQs({ quick: quick === 'alert' ? '' : 'alert' })} />
        <Stat k="设计总规模" v={st.loading ? '加载中' : displayNumber(totalCap, 1)} unit="万m³/d" color="#1677ff" />
        <Stat k="工艺路线覆盖" v={st.loading ? '加载中' : displayNumber(baseRows.filter(x => x.process).length)} unit="座" />
      </div>
      <Card flush title="水厂一厂一档" className="t29-archive-table-card" ext={<>
        <QuickStatusFilter value={quick} onChange={v => setQs({ quick: v })} items={[
          { k: '', n: '全部', count: baseRows.length },
          { k: 'alert', n: '即将到期或异常', count: alertCount },
          { k: 'normal', n: '正常在运' },
        ]} />
        <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="名称/简称/行政区/工艺/标准" />
        <Btn sm kind={viewMode === 'cards' ? 'pri' : undefined} onClick={() => setViewMode('cards')}>一厂一档卡</Btn>
        <Btn sm kind={viewMode === 'table' ? 'pri' : undefined} onClick={() => setViewMode('table')}>台账</Btn>
        <Btn sm icon="file" disabled={!rows.length} onClick={handleExport}>导出 CSV</Btn>
        <Btn sm onClick={() => { st.reload(); if (hasEquip) eqSt.reload() }}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {st.loading ? <Loading st={st} /> : viewMode === 'cards' ? (
            <ArchiveCardGrid items={rows} selectedId={id} onSelect={p => setQs({ id: p.id })} empty="当前权限范围暂无符合条件的水厂档案" renderCard={p => <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 700, fontSize: 14, color: '#0f172a' }}>{displayText(p.name)}</div>
                  <div className="biz-muted" style={{ fontSize: 12 }}>{displayText(p.shortName)} · {displayText(p.district)}</div>
                </div>
                <StatusPill status={p.status} />
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                <Tag c="blue">{displayText(p.facilityName || p.process)}</Tag>
                {p.standard && <Tag c="green">{p.standard}</Tag>}
                {p.modelRef && <Tag c="purple">3D: {p.modelRef}</Tag>}
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12 }}>
                <div><div className="biz-muted">设计规模</div><b style={NUM_STYLE}>{displayNumber(p.capacity, 1)} 万m³/d</b></div>
                <div><div className="biz-muted">投运年份</div><b style={NUM_STYLE}>{p.builtYear ? `${p.builtYear} 年` : '—'}</b></div>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12 }}>
                <span className="biz-muted">工艺：{displayText(p.process)}</span>
                <span style={{ color: '#1677ff', fontWeight: 500 }}>查看一厂一档 ›</span>
              </div>
            </>} />
          ) : (
            <Table rows={rows} maxH="100%" selected={Number(id)} onRow={p => setQs({ id: p.id })} rowClass={p => plantAlertReasons(p).length > 0 && 'biz-row-over'} empty="暂无水厂档案" columns={[
              { k: 'name', t: '厂站全称', r: p => displayText(p.name) },
              { k: 'shortName', t: '简称', r: p => displayText(p.shortName) },
              { k: 'district', t: '行政区', r: p => displayText(p.district) },
              { k: 'capacity', t: '设计规模 (万m³/d)', num: true, r: p => displayNumber(p.capacity, 1) },
              { k: 'process', t: '工艺路线', r: p => displayText(p.process) },
              { k: 'standard', t: '排放/出厂标准', r: p => displayText(p.standard) },
              { k: 'builtYear', t: '投运年份', num: true, r: p => displayNumber(p.builtYear) },
              { k: 'status', t: '状态', r: p => <StatusPill status={p.status} /> },
              { k: 'updatedAt', t: '末次更新', w: 108, r: p => <span style={NUM_STYLE}>{day(lastUpdatedOf(p))}</span> },
            ]} />
          )}
        </div>
      </Card>
    </div>
    {id && <PlantDetailDrawer id={id} base={sel} onClose={() => setQs({ id: '' })} />}
  </div>
}

function PlantDetailDrawer({ id, base, onClose }) {
  const st = useLoad(() => api.plantOverview(id), [id])
  const p = st.data?.plant || base
  const latest = st.data?.latest || {}
  const alarms = st.data?.alarms || []
  const devStat = st.data?.deviceStat || []
  return <Drawer title={p ? displayText(p.name) : '水厂一厂一档'} sub={p ? `水厂档案 · ${displayText(p.shortName)} · ${displayText(p.district)}` : undefined} width={720} onClose={onClose}
    footer={p && <div style={{ display: 'flex', gap: 8 }}>
      <Link className="biz-btn biz-soft" to={`/biz/equip/ledger?plantId=${p.id}`}>查看本厂设备台账 ›</Link>
      <Link className="biz-btn biz-pri" to="/wwtp/twin">进入水厂工艺孪生 ›</Link>
    </div>}>
    {!p && st.loading ? <Loading st={st} /> : !p ? <div className="biz-alert biz-err">{st.error || '无权查看该水厂档案'}</div> : <>
      <DrawerLayer step="L1" title="厂站身份与设计规模" badge={<StatusPill status={p.status} />}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12.5 }}>
          <div><div className="biz-muted">设计规模</div><b style={NUM_STYLE}>{displayNumber(p.capacity, 1)} 万m³/d</b></div>
          <div><div className="biz-muted">工艺路线</div><b>{displayText(p.process)}</b></div>
          <div><div className="biz-muted">投运年份</div><b style={NUM_STYLE}>{p.builtYear ? `${p.builtYear} 年` : '—'}</b></div>
        </div>
      </DrawerLayer>
      <DrawerLayer step="L2" title="基础台账与空间属性">
        <dl className="biz-desc" style={{ marginBottom: 0 }}>
          <div><dt>厂站全称</dt><dd>{displayText(p.name)}</dd></div>
          <div><dt>简称</dt><dd>{displayText(p.shortName)}</dd></div>
          <div><dt>行政区</dt><dd>{displayText(p.district)}</dd></div>
          <div><dt>排放标准</dt><dd>{displayText(p.standard)}</dd></div>
          <div><dt>3D 节点</dt><dd>{displayText(p.modelRef)}</dd></div>
          <div><dt>GIS 对象</dt><dd>{displayText(p.gisObjectId)}</dd></div>
        </dl>
      </DrawerLayer>
      <DrawerLayer step="L3" title="进出水实时快照与设备状态" badge={<Tag c="blue">未闭环告警 {alarms.length}</Tag>}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(130px, 1fr))', gap: 8, marginBottom: 10 }}>
          {[['进水流量', latest.inflow, 'm³/h'], ['出水 COD', latest.cod_out, 'mg/L'], ['出水氨氮', latest.nh3_out, 'mg/L'], ['出水总磷', latest.tp_out, 'mg/L']].map(([k, val, unit]) => (
            <div key={k} style={{ padding: '8px 10px', borderRadius: 8, background: '#f8fafc', border: '1px solid #eef2f6' }}>
              <div className="biz-muted" style={{ fontSize: 11.5 }}>{k}</div>
              <b style={{ fontSize: 14, ...NUM_STYLE }}>{displayNumber(val, 2)} <small className="biz-muted">{unit}</small></b>
            </div>
          ))}
        </div>
        {!!devStat.length && <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
          {devStat.map(x => <span key={x.Status || x.status} style={{ fontSize: 12 }}><StatusPill status={x.Status || x.status} /> <b style={NUM_STYLE}>{displayNumber(x.N ?? x.n)}</b> 台</span>)}
        </div>}
        <Table rows={alarms} maxH="200px" empty="当前无未闭环告警" columns={[
          { k: 'title', t: '告警标题', r: a => displayText(a.title || a.message) },
          { k: 'level', t: '级别', w: 80, r: a => <Tag c={a.level === 1 ? 'red' : 'orange'}>L{displayNumber(a.level)}</Tag> },
          { k: 'status', t: '状态', w: 90, r: a => <StatusPill status={a.status} /> },
        ]} />
      </DrawerLayer>
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 泵站一泵一档
function PumpArchive({ entity, onSwitchEntity }) {
  const { menu } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), id = qs('id'), quick = qs('quick')
  const [viewMode, setViewMode] = useState('cards')
  const hasEquip = menu('equip')
  const st = useLoad(() => api.pumpStations({ plantId }), [plantId])
  const eqSt = useLoad(() => hasEquip ? biz.get('/equip/assets/pumps', { plantId, keyword: kw, size: 200 }) : Promise.resolve(null), [hasEquip, plantId, kw])
  const plantMap = useMemo(() => Object.fromEntries(plants.map(p => [p.id, p.shortName || p.name])), [plants])
  const kindLabel = { sewage: '污水提升', rain: '雨水排涝', integrated: '合流一体化', storage: '调蓄池' }
  const baseRows = useMemo(() => {
    const eqMap = new Map((eqSt.data?.list || []).map(x => [x.id, x]))
    const base = (st.data || []).map(p => ({ ...p, ...(eqMap.get(p.id) || {}), plantName: eqMap.get(p.id)?.plantName || plantMap[p.plantId] }))
    if (!kw) return base
    const q = kw.toLowerCase()
    return base.filter(x => [x.name, x.code, x.plantName, kindLabel[x.kind], statusLabel(x.status)].some(v => String(v || '').toLowerCase().includes(q)))
  }, [st.data, eqSt.data, plantMap, kw])
  const alertCount = useMemo(() => baseRows.filter(x => pumpAlertReasons(x).length > 0).length, [baseRows])
  const rows = useMemo(() => {
    if (quick === 'alert') return baseRows.filter(x => pumpAlertReasons(x).length > 0)
    if (quick === 'normal') return baseRows.filter(x => pumpAlertReasons(x).length === 0)
    return baseRows
  }, [baseRows, quick])
  const totalCap = sumField(baseRows, x => x.capacity)
  const unmannedN = baseRows.filter(x => x.unmanned).length
  const sel = rows.find(x => String(x.id) === String(id)) || baseRows.find(x => String(x.id) === String(id))
  const handleExport = () => {
    if (!rows.length) return
    exportCsv(
      `泵站一泵一档台账_${today()}.csv`,
      ['编码', '实体名称', '厂站/区域', '证照/档案类别', '设计能力(m³/h)', '水泵台数', '前池液位(m)', '有效期', '预警或异常状态', '末次更新日期'],
      rows.map(p => {
        const reasons = pumpAlertReasons(p)
        return [
          csvText(p.code),
          csvText(p.name),
          csvText(p.plantName),
          csvText(['泵站一泵一档', kindLabel[p.kind] || p.kind, p.unmanned ? '无人值守' : '有人值守'].filter(Boolean).join(' · ')),
          csvNumber(p.capacity),
          csvNumber(p.pumpCount),
          csvNumber(p.level, 2),
          csvDate(p.permitTo || p.licenseExpiry),
          reasons.length ? reasons.join('；') : statusLabel(p.status),
          csvDate(lastUpdatedOf(p)),
        ]
      })
    )
    toast.ok(`已导出 ${rows.length} 条泵站档案`)
  }

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <EntityBar entity={entity} onSwitchEntity={onSwitchEntity} />
      <div className="biz-stats t29-archive-stats">
        <Stat k="泵站总数" v={st.loading ? '加载中' : displayNumber(baseRows.length)} unit="座" onClick={() => setQs({ quick: '' })} />
        <Stat k="运行泵站" v={st.loading ? '加载中' : displayNumber(baseRows.filter(x => x.status === 'running').length)} unit="座" color="#16a34a" onClick={() => setQs({ quick: 'normal' })} />
        <Stat k="故障/异常" v={st.loading ? '加载中' : displayNumber(alertCount)} unit="座" color={alertCount > 0 ? '#dc2626' : '#16a34a'} onClick={() => setQs({ quick: quick === 'alert' ? '' : 'alert' })} />
        <Stat k="无人值守" v={st.loading ? '加载中' : displayNumber(unmannedN)} unit="座" color="#1677ff" />
        <Stat k="总设计能力" v={st.loading ? '加载中' : displayNumber(totalCap)} unit="m³/h" />
      </div>
      <Card flush title="泵站一泵一档" className="t29-archive-table-card" ext={<>
        <QuickStatusFilter value={quick} onChange={v => setQs({ quick: v })} items={[
          { k: '', n: '全部', count: baseRows.length },
          { k: 'alert', n: '即将到期或异常', count: alertCount },
          { k: 'normal', n: '正常在运' },
        ]} />
        <PlantSelect plants={plants} value={plantId} onChange={v => setQs({ plantId: v })} />
        <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="编码/名称/厂站/类型" />
        <Btn sm kind={viewMode === 'cards' ? 'pri' : undefined} onClick={() => setViewMode('cards')}>一泵一档卡</Btn>
        <Btn sm kind={viewMode === 'table' ? 'pri' : undefined} onClick={() => setViewMode('table')}>台账</Btn>
        <Btn sm icon="file" disabled={!rows.length} onClick={handleExport}>导出 CSV</Btn>
        <Btn sm onClick={() => { st.reload(); if (hasEquip) eqSt.reload() }}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {st.loading ? <Loading st={st} /> : viewMode === 'cards' ? (
            <ArchiveCardGrid items={rows} selectedId={id} onSelect={p => setQs({ id: p.id })} empty="当前权限范围暂无符合条件的泵站档案" renderCard={p => <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 700, fontSize: 14 }}>{displayText(p.name)}</div>
                  <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{displayText(p.code)} · {displayText(p.plantName)}</div>
                </div>
                <StatusPill status={p.status} />
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                <Tag c="blue">{kindLabel[p.kind] || displayText(p.kind)}</Tag>
                {p.unmanned && <Tag c="aqua">无人值守</Tag>}
                {p.modelRef && <Tag c="purple">3D: {p.modelRef}</Tag>}
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 6, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12 }}>
                <div><div className="biz-muted">能力</div><b style={NUM_STYLE}>{displayNumber(p.capacity)} m³/h</b></div>
                <div><div className="biz-muted">泵组</div><b style={NUM_STYLE}>{displayNumber(p.pumpCount)} 台</b></div>
                <div><div className="biz-muted">前池液位</div><b style={NUM_STYLE}>{displayNumber(p.level, 2)} m</b></div>
              </div>
            </>} />
          ) : (
            <Table rows={rows} maxH="100%" selected={Number(id)} onRow={p => setQs({ id: p.id })} rowClass={p => pumpAlertReasons(p).length > 0 && 'biz-row-over'} empty="暂无泵站档案" columns={[
              { k: 'code', t: '编码', r: p => <span style={NUM_STYLE}>{displayText(p.code)}</span> },
              { k: 'name', t: '泵站名称', r: p => displayText(p.name) },
              { k: 'plantName', t: '归属厂站', r: p => displayText(p.plantName) },
              { k: 'kind', t: '类型', r: p => kindLabel[p.kind] || displayText(p.kind) },
              { k: 'capacity', t: '设计能力 (m³/h)', num: true, r: p => displayNumber(p.capacity) },
              { k: 'pumpCount', t: '水泵台数', num: true, r: p => displayNumber(p.pumpCount) },
              { k: 'level', t: '前池液位 (m)', num: true, r: p => displayNumber(p.level, 2) },
              { k: 'status', t: '状态', r: p => <StatusPill status={p.status} /> },
              { k: 'updatedAt', t: '末次更新', w: 108, r: p => <span style={NUM_STYLE}>{day(lastUpdatedOf(p))}</span> },
            ]} />
          )}
        </div>
      </Card>
    </div>
    {id && <PumpDetailDrawer id={id} base={sel} onClose={() => setQs({ id: '' })} />}
  </div>
}

function PumpDetailDrawer({ id, base, onClose }) {
  const ops = useLoad(() => http.get(`/drainage/pumps/${id}/ops`), [id])
  const p = ops.data?.pump || base
  const devs = ops.data?.devices || []
  const kindLabel = { sewage: '污水提升', rain: '雨水排涝', integrated: '合流一体化', storage: '调蓄池' }
  return <Drawer title={p ? displayText(p.name) : '泵站一泵一档'} sub={p ? `泵站档案 · ${displayText(p.code)}` : undefined} width={720} onClose={onClose}
    footer={p && <div style={{ display: 'flex', gap: 8 }}>
      <Link className="biz-btn biz-soft" to={`/biz/equip/ledger?stationId=${p.id}`}>定位泵站设备台账 ›</Link>
      <Link className="biz-btn biz-pri" to="/drainage/pump">进入泵站三维态势 ›</Link>
    </div>}>
    {!p && ops.loading ? <Loading st={ops} /> : !p ? <div className="biz-alert biz-err">{ops.error || '无权查看该泵站档案'}</div> : <>
      <DrawerLayer step="L1" title="泵站核心参数与态势" badge={<StatusPill status={p.status} />}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12.5 }}>
          <div><div className="biz-muted">设计提升能力</div><b style={NUM_STYLE}>{displayNumber(p.capacity)} m³/h</b></div>
          <div><div className="biz-muted">前池液位</div><b style={NUM_STYLE}>{displayNumber(p.level, 2)} m</b></div>
          <div><div className="biz-muted">配置水泵</div><b style={NUM_STYLE}>{displayNumber(p.pumpCount)} 台</b></div>
        </div>
      </DrawerLayer>
      <DrawerLayer step="L2" title="台账属性与空间定位">
        <dl className="biz-desc" style={{ marginBottom: 0 }}>
          <div><dt>泵站编码</dt><dd style={NUM_STYLE}>{displayText(p.code)}</dd></div>
          <div><dt>泵站类型</dt><dd>{kindLabel[p.kind] || displayText(p.kind)}</dd></div>
          <div><dt>归属厂站</dt><dd>{displayText(p.plantName)}</dd></div>
          <div><dt>值守模式</dt><dd>{p.unmanned ? '无人值守' : '有人值守'}</dd></div>
          <div><dt>3D / GIS</dt><dd>{displayText(p.modelRef)} / {displayText(p.gisObjectId)}</dd></div>
          <div><dt>空间坐标</dt><dd style={NUM_STYLE}>{displayCoordinate(p.lng)}, {displayCoordinate(p.lat)}</dd></div>
        </dl>
      </DrawerLayer>
      <DrawerLayer step="L3" title="站内机组设备快照" badge={<span className="biz-muted">共 <b style={NUM_STYLE}>{displayNumber(devs.length)}</b> 台</span>}>
        <Table rows={devs} maxH="220px" empty="暂未关联站内机组设备" columns={[
          { k: 'code', t: '设备编码', r: d => <span style={NUM_STYLE}>{displayText(d.code)}</span> },
          { k: 'name', t: '设备名称', r: d => displayText(d.name) },
          { k: 'powerKw', t: '功率 (kW)', num: true, r: d => displayNumber(d.powerKw, 1) },
          { k: 'health', t: '健康度', num: true, r: d => displayNumber(d.health, 1) },
          { k: 'status', t: '状态', r: d => <StatusPill status={d.status} /> },
        ]} />
      </DrawerLayer>
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 管网一管一档
function NetworkArchive({ entity, onSwitchEntity }) {
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), id = qs('id'), quick = qs('quick')
  const [viewMode, setViewMode] = useState('cards')
  const healthSt = useLoad(() => http.get('/drainage/network/health'), [])
  const segSt = useLoad(() => api.segments({ plantId }), [plantId])
  const plantMap = useMemo(() => Object.fromEntries(plants.map(p => [p.id, p.shortName || p.name])), [plants])
  const baseRows = useMemo(() => {
    const zones = healthSt.data?.zones || []
    if (zones.length) {
      return zones.filter(z => {
        if (plantId && String(z.plantId) !== String(plantId)) return false
        if (!kw) return true
        const q = kw.toLowerCase()
        return [z.name, z.code, z.plantName, z.grade].some(v => String(v || '').toLowerCase().includes(q))
      })
    }
    return (segSt.data || []).map(s => ({ ...s, plantName: plantMap[s.plantId] })).filter(s => {
      if (!kw) return true
      const q = kw.toLowerCase()
      return [s.code, s.road, s.material, s.plantName].some(v => String(v || '').toLowerCase().includes(q))
    })
  }, [healthSt.data, segSt.data, plantId, kw, plantMap])
  const alertCount = useMemo(() => baseRows.filter(z => networkAlertReasons(z).length > 0).length, [baseRows])
  const rows = useMemo(() => {
    if (quick === 'alert') return baseRows.filter(z => networkAlertReasons(z).length > 0)
    if (quick === 'normal') return baseRows.filter(z => networkAlertReasons(z).length === 0)
    return baseRows
  }, [baseRows, quick])
  const gradeColor = { A: 'green', B: 'blue', C: 'orange', D: 'red' }
  const totalLenKm = sumField(baseRows, x => x.lengthKm ?? (x.length != null ? Number(x.length) / 1000 : null))
  const totalSegs = sumField(baseRows, x => x.pipeCount ?? x.count)
  const highRiskN = sumField(baseRows, x => x.highRisk)
  const sel = rows.find(x => String(x.id ?? x.zoneId) === String(id)) || baseRows.find(x => String(x.id ?? x.zoneId) === String(id))
  const handleExport = () => {
    if (!rows.length) return
    exportCsv(
      `管网一管一档台账_${today()}.csv`,
      ['编码', '实体名称', '厂站/区域', '证照/档案类别', '管长(km)', '管段数', 'CCTV 3/4级缺陷', '高风险管段', '健康等级', '有效期', '预警或异常状态', '末次更新日期'],
      rows.map(z => {
        const reasons = networkAlertReasons(z)
        return [
          csvText(z.code),
          csvText(z.name || z.road),
          csvText(z.plantName),
          csvText(z.road && !z.pipeCount ? '管网管段档案' : '管网分区健康档案'),
          csvNumber(z.lengthKm ?? (z.length != null ? Number(z.length) / 1000 : null), 2),
          csvNumber(z.pipeCount ?? z.count),
          csvNumber(z.cctv34),
          csvNumber(z.highRisk),
          z.grade ? `${z.grade}级(${csvNumber(z.score, 1)}分)` : CSV_EMPTY,
          csvDate(z.permitTo || z.nextInspectAt),
          reasons.length ? reasons.join('；') : '正常',
          csvDate(lastUpdatedOf(z)),
        ]
      })
    )
    toast.ok(`已导出 ${rows.length} 条管网档案`)
  }

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <EntityBar entity={entity} onSwitchEntity={onSwitchEntity} />
      <div className="biz-stats t29-archive-stats">
        <Stat k="管网分区/单元" v={healthSt.loading ? '加载中' : displayNumber(baseRows.length)} unit="个" onClick={() => setQs({ quick: '' })} />
        <Stat k="管网总长度" v={healthSt.loading ? '加载中' : displayNumber(totalLenKm, 2)} unit="km" color="#1677ff" />
        <Stat k="在册管段" v={healthSt.loading ? '加载中' : displayNumber(totalSegs)} unit="段" />
        <Stat k="高风险管段" v={healthSt.loading ? '加载中' : displayNumber(highRiskN)} unit="段" color={highRiskN > 0 ? '#dc2626' : '#16a34a'} onClick={() => setQs({ quick: quick === 'alert' ? '' : 'alert' })} />
      </div>
      <Card flush title="管网一管一档（分区健康与缺陷档案）" className="t29-archive-table-card" ext={<>
        <QuickStatusFilter value={quick} onChange={v => setQs({ quick: v })} items={[
          { k: '', n: '全部', count: baseRows.length },
          { k: 'alert', n: '即将到期或异常', count: alertCount },
          { k: 'normal', n: '健康正常' },
        ]} />
        <PlantSelect plants={plants} value={plantId} onChange={v => setQs({ plantId: v })} />
        <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="分区/编码/厂站/等级" />
        <Btn sm kind={viewMode === 'cards' ? 'pri' : undefined} onClick={() => setViewMode('cards')}>一管一档卡</Btn>
        <Btn sm kind={viewMode === 'table' ? 'pri' : undefined} onClick={() => setViewMode('table')}>台账</Btn>
        <Btn sm icon="file" disabled={!rows.length} onClick={handleExport}>导出 CSV</Btn>
        <Btn sm onClick={() => { healthSt.reload(); segSt.reload() }}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {healthSt.loading && segSt.loading ? <Loading st={healthSt} /> : viewMode === 'cards' ? (
            <ArchiveCardGrid items={rows} selectedId={id} onSelect={z => setQs({ id: z.id ?? z.zoneId })} empty="当前权限范围暂无符合条件的管网档案" renderCard={z => <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 700, fontSize: 14 }}>{displayText(z.name || z.code)}</div>
                  <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{displayText(z.code)} · {displayText(z.plantName)}</div>
                </div>
                {z.grade ? <Tag c={gradeColor[z.grade] || 'gray'}><span style={NUM_STYLE}>{z.grade} 级 · {displayNumber(z.score, 1)} 分</span></Tag> : <Tag c="gray">待评估</Tag>}
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 6, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12 }}>
                <div><div className="biz-muted">管长</div><b style={NUM_STYLE}>{displayNumber(z.lengthKm, 2)} km</b></div>
                <div><div className="biz-muted">3/4级缺陷</div><b className={z.cctv34 > 0 ? 'biz-over' : ''} style={NUM_STYLE}>{displayNumber(z.cctv34)} 处</b></div>
                <div><div className="biz-muted">平均淤积</div><b style={NUM_STYLE}>{displayNumber(z.siltRatio, 1)}%</b></div>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                <span className="biz-muted" style={NUM_STYLE}>平均管龄：{displayNumber(z.avgAge, 1)} 年</span>
                <span style={{ color: '#1677ff', fontWeight: 500 }}>查看管网档案 ›</span>
              </div>
            </>} />
          ) : (
            <Table rows={rows} maxH="100%" selected={Number(id)} onRow={z => setQs({ id: z.id ?? z.zoneId })} rowClass={z => networkAlertReasons(z).length > 0 && 'biz-row-over'} empty="暂无管网档案" columns={[
              { k: 'code', t: '编码', r: z => <span style={NUM_STYLE}>{displayText(z.code)}</span> },
              { k: 'name', t: '片区/管网名称', r: z => displayText(z.name || z.road) },
              { k: 'plantName', t: '归属厂站', r: z => displayText(z.plantName) },
              { k: 'lengthKm', t: '管长 (km)', num: true, r: z => displayNumber(z.lengthKm, 2) },
              { k: 'pipeCount', t: '管段数', num: true, r: z => displayNumber(z.pipeCount ?? z.count) },
              { k: 'cctv34', t: 'CCTV 3/4 级缺陷', num: true, r: z => displayNumber(z.cctv34) },
              { k: 'highRisk', t: '高风险管段', num: true, r: z => displayNumber(z.highRisk) },
              { k: 'grade', t: '健康等级', r: z => z.grade ? <Tag c={gradeColor[z.grade] || 'gray'}><span style={NUM_STYLE}>{z.grade} 级 ({displayNumber(z.score, 1)})</span></Tag> : '缺测' },
              { k: 'updatedAt', t: '末次更新', w: 108, r: z => <span style={NUM_STYLE}>{day(lastUpdatedOf(z))}</span> },
            ]} />
          )}
        </div>
      </Card>
    </div>
    {id && <NetworkDetailDrawer item={sel} segments={(segSt.data || []).filter(s => String(s.zoneId) === String(id))} onClose={() => setQs({ id: '' })} />}
  </div>
}

function NetworkDetailDrawer({ item, segments, onClose }) {
  const gradeColor = { A: 'green', B: 'blue', C: 'orange', D: 'red' }
  return <Drawer title={item ? displayText(item.name || item.code) : '管网一管一档'} sub={item ? `管网档案 · ${displayText(item.code)}` : undefined} width={720} onClose={onClose}
    footer={<Link className="biz-btn biz-pri" to="/drainage/network">前往管网一张图排查 ›</Link>}>
    {!item ? <div className="biz-empty">未找到该管网档案或无数据权限</div> : <>
      <DrawerLayer step="L1" title="管网健康评估与风险概览" badge={item.grade ? <Tag c={gradeColor[item.grade] || 'gray'}><span style={NUM_STYLE}>{item.grade} 级 · {displayNumber(item.score, 1)} 分</span></Tag> : <Tag c="gray">待评估</Tag>}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12.5 }}>
          <div><div className="biz-muted">总管长</div><b style={NUM_STYLE}>{displayNumber(item.lengthKm, 2)} km</b></div>
          <div><div className="biz-muted">管段数</div><b style={NUM_STYLE}>{displayNumber(item.pipeCount)} 段</b></div>
          <div><div className="biz-muted">3/4级缺陷</div><b className={item.cctv34 > 0 ? 'biz-over' : ''} style={NUM_STYLE}>{displayNumber(item.cctv34)} 处</b></div>
          <div><div className="biz-muted">待修复长度</div><b style={NUM_STYLE}>{displayNumber(item.repairKm, 2)} km</b></div>
        </div>
      </DrawerLayer>
      <DrawerLayer step="L2" title="片区管网指标">
        <dl className="biz-desc" style={{ marginBottom: 0 }}>
          <div><dt>归属厂站</dt><dd>{displayText(item.plantName)}</dd></div>
          <div><dt>平均管龄</dt><dd style={NUM_STYLE}>{displayNumber(item.avgAge, 1)} 年</dd></div>
          <div><dt>平均淤积率</dt><dd style={NUM_STYLE}>{displayNumber(item.siltRatio, 1)} %</dd></div>
          <div><dt>高风险管段</dt><dd style={NUM_STYLE}>{displayNumber(item.highRisk)} 段</dd></div>
        </dl>
      </DrawerLayer>
      <DrawerLayer step="L3" title="本分区主要管段台账" badge={<span className="biz-muted">共 <b style={NUM_STYLE}>{displayNumber(segments.length)}</b> 段</span>}>
        <Table rows={segments.slice(0, 50)} maxH="240px" empty="当前分区暂无管段明细" columns={[
          { k: 'code', t: '管段编码', r: s => <span style={NUM_STYLE}>{displayText(s.code)}</span> },
          { k: 'road', t: '所在道路', r: s => displayText(s.road) },
          { k: 'diameter', t: '管径 (mm)', num: true, r: s => displayNumber(s.diameter) },
          { k: 'length', t: '长度 (m)', num: true, r: s => displayNumber(s.length, 1) },
          { k: 'material', t: '管材', r: s => displayText(s.material) },
          { k: 'risk', t: '风险分', num: true, r: s => <Tag c={s.risk >= 70 ? 'red' : s.risk >= 40 ? 'orange' : 'green'}><span style={NUM_STYLE}>{displayNumber(s.risk)}</span></Tag> },
        ]} />
      </DrawerLayer>
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 供水户一户一档（DMA 用水分区 + 农村供水户表）
function SupplyUserArchive({ entity, onSwitchEntity }) {
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), id = qs('id'), quick = qs('quick')
  const [viewMode, setViewMode] = useState('cards')
  const leakSt = useLoad(() => http.get('/supply/leak/overview'), [])
  const plantMap = useMemo(() => Object.fromEntries(plants.map(p => [p.id, p.shortName || p.name])), [plants])
  const baseRows = useMemo(() => {
    const list = leakSt.data?.dmas || []
    return list.filter(x => {
      if (plantId && String(x.plantId) !== String(plantId)) return false
      if (!kw) return true
      const q = kw.toLowerCase()
      return [x.name, x.code, x.plantName, plantMap[x.plantId]].some(v => String(v || '').toLowerCase().includes(q))
    }).map(x => ({ ...x, plantName: x.plantName || plantMap[x.plantId] }))
  }, [leakSt.data, plantId, kw, plantMap])
  const alertCount = useMemo(() => baseRows.filter(d => supplyAlertReasons(d).length > 0).length, [baseRows])
  const rows = useMemo(() => {
    if (quick === 'alert') return baseRows.filter(d => supplyAlertReasons(d).length > 0)
    if (quick === 'normal') return baseRows.filter(d => supplyAlertReasons(d).length === 0)
    return baseRows
  }, [baseRows, quick])
  const totalUsers = sumField(baseRows, x => x.users)
  const totalSupply = sumField(baseRows, x => x.supply)
  const sel = rows.find(x => String(x.id) === String(id)) || baseRows.find(x => String(x.id) === String(id))
  const handleExport = () => {
    if (!rows.length) return
    exportCsv(
      `供水户DMA一户一档台账_${today()}.csv`,
      ['编码', '实体名称', '厂站/区域', '证照/档案类别', '供水户数', '日供水量(m³/d)', '综合漏损率(%)', '夜间最小流量(m³/h)', '有效期', '预警或异常状态', '末次更新日期'],
      rows.map(d => {
        const reasons = supplyAlertReasons(d)
        return [
          csvText(d.code),
          csvText(d.name),
          csvText(d.plantName),
          '供水户 DMA 分区档案',
          csvNumber(d.users),
          csvNumber(d.supply, 0),
          csvNumber(d.nrw, 1),
          csvNumber(d.mnf, 1),
          csvDate(d.permitTo || d.licenseExpiry),
          reasons.length ? reasons.join('；') : '正常',
          csvDate(lastUpdatedOf(d)),
        ]
      })
    )
    toast.ok(`已导出 ${rows.length} 条供水户档案`)
  }

  return <div className="t29-archive-view">
    <div className="t29-archive-primary">
      <EntityBar entity={entity} onSwitchEntity={onSwitchEntity} />
      <div className="biz-stats t29-archive-stats">
        <Stat k="供水 DMA 分区" v={leakSt.loading ? '加载中' : displayNumber(baseRows.length)} unit="个" onClick={() => setQs({ quick: '' })} />
        <Stat k="服务供水户数" v={leakSt.loading ? '加载中' : displayNumber(totalUsers)} unit="户" color="#1677ff" />
        <Stat k="日供水量合计" v={leakSt.loading ? '加载中' : displayNumber(totalSupply, 0)} unit="m³/d" />
        <Stat k="漏损关注分区" v={leakSt.loading ? '加载中' : displayNumber(alertCount)} unit="个" color={alertCount > 0 ? '#d97706' : '#16a34a'} onClick={() => setQs({ quick: quick === 'alert' ? '' : 'alert' })} />
      </div>
      <Card flush title="供水户一户一档（DMA 用水分区档案）" className="t29-archive-table-card" ext={<>
        <QuickStatusFilter value={quick} onChange={v => setQs({ quick: v })} items={[
          { k: '', n: '全部', count: baseRows.length },
          { k: 'alert', n: '即将到期或异常', count: alertCount },
          { k: 'normal', n: '运行正常' },
        ]} />
        <PlantSelect plants={plants} value={plantId} onChange={v => setQs({ plantId: v })} />
        <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="分区名称/编码/水厂" />
        <Btn sm kind={viewMode === 'cards' ? 'pri' : undefined} onClick={() => setViewMode('cards')}>一户一档卡</Btn>
        <Btn sm kind={viewMode === 'table' ? 'pri' : undefined} onClick={() => setViewMode('table')}>台账</Btn>
        <Btn sm icon="file" disabled={!rows.length} onClick={handleExport}>导出 CSV</Btn>
        <Btn sm onClick={leakSt.reload}>刷新</Btn>
      </>}>
        <div className="t29-archive-table-area">
          {leakSt.loading ? <Loading st={leakSt} /> : <>
            {viewMode === 'cards' ? (
              <ArchiveCardGrid items={rows} selectedId={id} onSelect={d => setQs({ id: d.id })} empty="当前权限范围暂无符合条件的供水户 DMA 档案" renderCard={d => <>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontWeight: 700, fontSize: 14 }}>{displayText(d.name)}</div>
                    <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{displayText(d.code)} · {displayText(d.plantName)}</div>
                  </div>
                  <Tag c={d.mnfOver ? 'orange' : 'green'}>{d.mnfOver ? '夜间流量偏高' : '运行正常'}</Tag>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 6, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12 }}>
                  <div><div className="biz-muted">服务户数</div><b style={NUM_STYLE}>{displayNumber(d.users)} 户</b></div>
                  <div><div className="biz-muted">日供水量</div><b style={NUM_STYLE}>{displayNumber(d.supply, 0)} m³/d</b></div>
                  <div><div className="biz-muted">漏损率</div><b className={d.nrw != null && d.nrw > 12 ? 'biz-over' : ''} style={NUM_STYLE}>{displayNumber(d.nrw, 1)}%</b></div>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                  <span className="biz-muted" style={NUM_STYLE}>MNF：{displayNumber(d.mnf, 1)} m³/h</span>
                  <span style={{ color: '#1677ff', fontWeight: 500 }}>查看供水档案 ›</span>
                </div>
              </>} />
            ) : (
              <Table rows={rows} maxH="100%" selected={Number(id)} onRow={d => setQs({ id: d.id })} rowClass={d => supplyAlertReasons(d).length > 0 && 'biz-row-over'} empty="暂无供水户档案" columns={[
                { k: 'code', t: '编码', r: d => <span style={NUM_STYLE}>{displayText(d.code)}</span> },
                { k: 'name', t: '用水分区名称', r: d => displayText(d.name) },
                { k: 'plantName', t: '所属水厂', r: d => displayText(d.plantName) },
                { k: 'users', t: '供水户数', num: true, r: d => displayNumber(d.users) },
                { k: 'supply', t: '日供水量 (m³/d)', num: true, r: d => displayNumber(d.supply, 0) },
                { k: 'nrw', t: '综合漏损率 (%)', num: true, r: d => displayNumber(d.nrw, 1) },
                { k: 'mnf', t: '夜间最小流量 (m³/h)', num: true, r: d => displayNumber(d.mnf, 1) },
                { k: 'status', t: '态势', r: d => <Tag c={d.mnfOver ? 'orange' : 'green'}>{d.mnfOver ? '关注' : '正常'}</Tag> },
                { k: 'updatedAt', t: '末次更新', w: 108, r: d => <span style={NUM_STYLE}>{day(lastUpdatedOf(d))}</span> },
              ]} />
            )}
            <div className="biz-muted t29-archive-note">口径隔离：供水户 DMA 分区与排水户按各自台账独立统计，排水户不作为供水用户主数据；缺测指标保持「缺测」，不兜底为零。</div>
          </>}
        </div>
      </Card>
    </div>
    {id && <SupplyUserDetailDrawer id={id} base={sel} onClose={() => setQs({ id: '' })} />}
  </div>
}

function SupplyUserDetailDrawer({ id, base, onClose }) {
  const st = useLoad(() => http.get(`/supply/leak/dmas/${id}`), [id])
  const dma = st.data?.dma || base
  const series = st.data?.series || []
  const trendChart = useMemo(() => series.length ? archiveChart({
    tooltip: { trigger: 'axis' },
    legend: { data: ['供水量', '产销水量'] },
    xAxis: { type: 'category', data: series.map(x => String(displayText(x.date)).slice(5)) },
    yAxis: { type: 'value', name: 'm³/d' },
    series: [
      { name: '供水量', type: 'line', connectNulls: false, data: series.map(x => numberOrNull(x.supply)) },
      { name: '产销水量', type: 'line', connectNulls: false, data: series.map(x => numberOrNull(x.sales)) },
    ],
  }) : null, [series])
  return <Drawer title={dma ? displayText(dma.name) : '供水户一户一档'} sub={dma ? `供水 DMA 档案 · ${displayText(dma.code)}` : undefined} width={720} onClose={onClose}
    footer={<Link className="biz-btn biz-pri" to="/supply/leak">进入供水管网漏损控制 ›</Link>}>
    {!dma && st.loading ? <Loading st={st} /> : !dma ? <div className="biz-alert biz-err">{st.error || '无权查看该供水户档案'}</div> : <>
      <DrawerLayer step="L1" title="供水服务规模与漏损态势" badge={<Tag c={dma.mnfOver ? 'orange' : 'green'}>{dma.mnfOver ? '夜间最小流量超关注线' : '用水正常'}</Tag>}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 8, padding: '8px 10px', borderRadius: 8, background: '#f8fafc', fontSize: 12.5 }}>
          <div><div className="biz-muted">服务户数</div><b style={NUM_STYLE}>{displayNumber(dma.users)} 户</b></div>
          <div><div className="biz-muted">日供水量</div><b style={NUM_STYLE}>{displayNumber(dma.supply, 0)} m³/d</b></div>
          <div><div className="biz-muted">综合漏损率</div><b style={NUM_STYLE}>{displayNumber(dma.nrw, 1)}%</b></div>
          <div><div className="biz-muted">夜间最小流量</div><b style={NUM_STYLE}>{displayNumber(dma.mnf, 1)} m³/h</b></div>
        </div>
      </DrawerLayer>
      <DrawerLayer step="L2" title="DMA 基础台账与口径说明">
        <dl className="biz-desc" style={{ marginBottom: 8 }}>
          <div><dt>分区编码</dt><dd style={NUM_STYLE}>{displayText(dma.code)}</dd></div>
          <div><dt>所属水厂</dt><dd>{displayText(dma.plantName)}</dd></div>
          <div><dt>夜间流量占比</dt><dd style={NUM_STYLE}>{displayNumber(dma.mnfRatio, 1)}%</dd></div>
          <div><dt>关注阈值</dt><dd style={NUM_STYLE}>{displayNumber(dma.mnfLimit, 1)}%</dd></div>
        </dl>
        <div className="biz-muted">供水 DMA 分区档案与排水户档案独立隔离，监测趋势未接入实测读数时显示缺测断线。</div>
      </DrawerLayer>
      <DrawerLayer step="L3" title="近期供水与产销水量趋势">
        {trendChart ? <div style={{ height: 220 }}><Chart option={trendChart} /></div> : <div className="biz-muted">暂无供水趋势曲线数据</div>}
      </DrawerLayer>
    </>}
  </Drawer>
}
