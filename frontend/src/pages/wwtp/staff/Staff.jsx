import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { DataTable, Pager, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudDropdown, Icon } from '../../../components/hud'
import { usePlants, NoPlant } from '../shared/common'
import { HudPlantPicker, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import { w2api, dfmt } from '../control/api'
import { eqApi } from '../equipment/api'
import '../shared/wwtp.css'
import './staff.css'

// 人员调度与班组能效 /wwtp/staff（E 范式，纯展示）
const POSTS = ['厂长', '工艺', '中控', '设备', '化验', '安全']
const TEAMS = ['甲班', '乙班', '丙班', '丁班', '常日班']
const OP_TEAMS = ['甲班', '乙班', '丙班', '丁班']
const SHIFT = { 早: ['#34d399', '早班'], 中: ['#fbbf24', '中班'], 夜: ['#38bdf8', '夜班'], 休: ['#64748b', '休'] }
const SHIFT_HOURS = { 早: '08:00–16:00', 中: '16:00–24:00', 夜: '00:00–08:00' }
const POST_C = { 厂长: 'red', 工艺: 'blue', 中控: 'green', 设备: 'orange', 化验: 'amber', 安全: 'red' }
const STAFF_ST_C = { 在岗: 'green', 休假: 'gray', 培训: 'blue', 出差: 'cyan', 离岗: 'amber' }
const PIE_C = ['#38bdf8', '#2dd4bf', '#34d399', '#fbbf24', '#fb923c', '#a78bfa', '#f87171']

const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const kv = (arr, k) => arr?.find(x => x.k === k)?.n ?? 0
const iso = d => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
const addDaysIso = (dateStr, delta) => {
  const d = new Date(dateStr + 'T00:00:00')
  d.setDate(d.getDate() + delta)
  return iso(d)
}

const isSpecialCert = cert => /电工|焊接|热切割|起重|危险化学品|有限空间/.test(cert || '')
const isSafetyCert = cert => /安全生产|安全管理|注册安全工程师/.test(cert || '')
const certKind = cert => isSpecialCert(cert) ? { t: '特种作业', c: 'orange' } : isSafetyCert(cert) ? { t: '安全管理', c: 'red' } : { t: '岗位技能', c: 'cyan' }

export default function Staff() {
  const { plants, pid, plant, setPid } = usePlants()
  const [st, setSt] = useState(null)
  const [scope, setScope] = useState(null)
  const [ro, setRo] = useState(null)
  const [nowRo, setNowRo] = useState(null)
  const [prevRo, setPrevRo] = useState(null)
  const [allStaff, setAllStaff] = useState(null)
  const [insStats, setInsStats] = useState(null)
  const [insPlans, setInsPlans] = useState(null)
  const [pwrRows, setPwrRows] = useState(null)
  const [week, setWeek] = useState('')
  const [f, setF] = useState({ post: '', team: '', cert: '' })
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const [leftTab, setLeftTab] = useState('post')
  const [perfTab, setPerfTab] = useState('energy')
  const [rightTab, setRightTab] = useState('plant')
  const size = 7

  useEffect(() => { w2api.staffStats({}).then(setScope).catch(() => setScope(null)) }, [])

  useEffect(() => {
    if (!pid) return
    let active = true
    setSt(null); setNowRo(null); setPrevRo(null); setAllStaff(null)
    setInsStats(null); setInsPlans(null); setPwrRows(null)

    w2api.staffStats({ plantId: pid }).then(d => active && setSt(d)).catch(() => active && setSt(null))
    w2api.staff({ plantId: pid, page: 1, size: 200 }).then(d => active && setAllStaff(d)).catch(() => active && setAllStaff({ list: [], total: 0 }))
    eqApi.inspectStats({ plantId: pid, days: 14 }).then(d => active && setInsStats(d)).catch(() => active && setInsStats({}))
    eqApi.inspectPlans({ plantId: pid }).then(d => active && setInsPlans(Array.isArray(d) ? d : [])).catch(() => active && setInsPlans([]))
    api.metricQuery({ plantIds: [pid], metrics: ['inflow', 'power'], groupBy: 'time', granularity: 'hour', timeRange: { preset: 'last_7d' } })
      .then(d => active && setPwrRows(d?.rows || [])).catch(() => active && setPwrRows([]))
    w2api.roster({ plantId: pid }).then(d => {
      if (!active) return
      setNowRo(d)
      if (d?.start) {
        w2api.roster({ plantId: pid, start: addDaysIso(d.start, -7) }).then(p => active && setPrevRo(p)).catch(() => active && setPrevRo({ teams: [], days: [] }))
      }
    }).catch(() => { if (active) { setNowRo({ teams: [], days: [] }); setPrevRo({ teams: [], days: [] }) } })

    return () => { active = false }
  }, [pid])

  useEffect(() => {
    if (!pid) return
    let active = true
    setRo(null)
    w2api.roster({ plantId: pid, ...(week ? { start: week } : {}) }).then(d => active && setRo(d)).catch(() => active && setRo({ teams: [], days: [] }))
    return () => { active = false }
  }, [pid, week])

  useEffect(() => {
    if (!pid) return
    let active = true
    setList(l => ({ ...l, list: null }))
    const p = { plantId: pid, page, size }
    Object.entries(f).forEach(([k, v]) => { if (v) p[k] = v })
    w2api.staff(p).then(d => active && setList(d)).catch(() => active && setList({ list: [], total: 0 }))
    return () => { active = false }
  }, [pid, f, page])

  const setFilter = (k, v) => { setPage(1); setF(o => ({ ...o, [k]: v })) }
  const shiftWeek = n => {
    const base = ro?.start ? new Date(ro.start + 'T00:00:00') : new Date()
    base.setDate(base.getDate() + n * 7)
    setWeek(iso(base))
  }

  const now = Date.now()
  const curHour = new Date().getHours()
  const curShiftKey = curHour < 8 ? '夜' : curHour < 16 ? '早' : '中'

  // 今日当班班组与在岗人数实态（基于本周官方排班表与在册全量人员状态）
  const todayDuty = useMemo(() => {
    if (!nowRo?.days?.length || !nowRo?.teams?.length) return null
    const idx = nowRo.days.findIndex(d => d.today)
    if (idx < 0) return null
    const dayObj = nowRo.days[idx]
    const shiftCards = ['早', '中', '夜'].map(sk => {
      const team = nowRo.teams.find(t => t.shifts?.[idx] === sk)
      const total = team?.members?.length ?? null
      const onDuty = team ? team.members.filter(m => m.status === '在岗').length : null
      return {
        key: sk,
        label: SHIFT[sk][1],
        hours: SHIFT_HOURS[sk],
        color: SHIFT[sk][0],
        team: team?.team || '--',
        leader: team?.leader || '--',
        onDuty,
        total,
        live: sk === curShiftKey,
      }
    })
    const isWeekday = !['周六', '周日'].includes(dayObj.week)
    const dayMembers = allStaff?.list?.filter(s => s.team === '常日班') || []
    const dayTotal = allStaff?.list?.length ? dayMembers.length : num(nowRo.dayShift)
    const dayOnDuty = allStaff?.list?.length ? dayMembers.filter(s => s.status === '在岗').length : null
    const dayCard = {
      key: '常日',
      label: '常日班',
      hours: isWeekday ? '08:30–17:00' : '周末轮休',
      color: '#a78bfa',
      team: isWeekday ? '常日保障' : '周末休',
      leader: '专业组',
      onDuty: isWeekday ? dayOnDuty : 0,
      total: dayTotal,
      live: isWeekday && curHour >= 8 && curHour < 17,
    }
    const opOnDutySum = shiftCards.every(x => x.onDuty != null) ? shiftCards.reduce((a, x) => a + x.onDuty, 0) : null
    const todayTotalOnDuty = opOnDutySum != null ? opOnDutySum + (isWeekday && dayOnDuty != null ? dayOnDuty : 0) : null
    const curShift = shiftCards.find(x => x.live)
    return { cards: [...shiftCards, dayCard], opOnDutySum, dayOnDuty, isWeekday, todayTotalOnDuty, curShift }
  }, [nowRo, allStaff, curHour, curShiftKey])

  // 特种作业持证与安全资质有效率统计（基于全量员工记录，绝不补零）
  const certStats = useMemo(() => {
    const rows = allStaff?.list
    const hasFull = Array.isArray(rows) && rows.length > 0 && rows.length >= (allStaff?.total || 0)
    if (!hasFull) return null
    const evalGroup = list => {
      const withExp = list.filter(s => s.cert && s.certExpire)
      if (!withExp.length) return { total: 0, valid: 0, expiring: 0, expired: 0, rate: null }
      let valid = 0, expiring = 0, expired = 0
      withExp.forEach(s => {
        const ms = new Date(s.certExpire).getTime()
        if (!Number.isFinite(ms)) return
        if (ms < now) expired++
        else {
          valid++
          if (ms < now + 60 * 86400000) expiring++
        }
      })
      return { total: withExp.length, valid, expiring, expired, rate: withExp.length ? valid / withExp.length * 100 : null }
    }
    const all = evalGroup(rows)
    const secRows = rows.filter(s => isSpecialCert(s.cert) || isSafetyCert(s.cert))
    const specialRows = rows.filter(s => isSpecialCert(s.cert))
    const security = evalGroup(secRows)
    const special = evalGroup(specialRows)
    const byCertMap = new Map()
    secRows.forEach(s => {
      if (!s.cert) return
      const cur = byCertMap.get(s.cert) || { cert: s.cert, kind: certKind(s.cert), total: 0, valid: 0, expiring: 0, expired: 0 }
      cur.total++
      const ms = s.certExpire ? new Date(s.certExpire).getTime() : NaN
      if (Number.isFinite(ms)) {
        if (ms < now) cur.expired++
        else {
          cur.valid++
          if (ms < now + 60 * 86400000) cur.expiring++
        }
      }
      byCertMap.set(s.cert, cur)
    })
    const byCert = [...byCertMap.values()].sort((a, b) => (b.expired - a.expired) || (b.expiring - a.expiring) || (b.total - a.total))
    return { all, security, special, byCert }
  }, [allStaff, now])

  // 近 7 天四班三运转小时排班 × 实测水电量归集 → 班组能耗绩效分布
  const teamEnergy = useMemo(() => {
    if (!nowRo?.days?.length || !pwrRows?.length) return null
    const shiftByDate = new Map()
    ;[prevRo, nowRo].filter(Boolean).forEach(r => {
      ;(r.days || []).forEach((d, idx) => {
        const m = {}
        ;(r.teams || []).forEach(t => {
          const s = t.shifts?.[idx]
          if (s && s !== '休') m[s] = t.team
        })
        if (Object.keys(m).length) shiftByDate.set(d.date, m)
      })
    })
    if (!shiftByDate.size) return null

    const acc = new Map(OP_TEAMS.map(t => [t, { team: t, inflow: 0, power: 0, hours: 0 }]))
    let totalInflow = 0, totalPower = 0
    pwrRows.forEach(row => {
      const dim = String(row.dim || '')
      const date = dim.slice(0, 10)
      const hr = Number(dim.slice(11, 13))
      const inf = num(row.inflow)
      const pw = num(row.power)
      if (!Number.isFinite(hr) || inf == null || inf <= 0 || pw == null || pw < 0) return
      const sk = hr < 8 ? '夜' : hr < 16 ? '早' : '中'
      const teamName = shiftByDate.get(date)?.[sk]
      if (!teamName || !acc.has(teamName)) return
      const bucket = acc.get(teamName)
      bucket.inflow += inf
      bucket.power += pw
      bucket.hours++
      totalInflow += inf
      totalPower += pw
    })
    const plantAvg = totalInflow > 0 ? totalPower / totalInflow : null
    const rows = OP_TEAMS.map(t => {
      const b = acc.get(t)
      const kwh = b.hours > 0 && b.inflow > 0 ? b.power / b.inflow : null
      const devPct = kwh != null && plantAvg != null && plantAvg > 0 ? (kwh - plantAvg) / plantAvg * 100 : null
      const rm = nowRo.teams?.find(x => x.team === t)
      const onDuty = rm?.members?.length ? rm.members.filter(m => m.status === '在岗').length : null
      return { ...b, kwh, devPct, onDuty, memberCount: rm?.members?.length ?? null }
    })
    const hasAny = rows.some(r => r.kwh != null)
    return { rows, plantAvg, hasAny }
  }, [nowRo, prevRo, pwrRows])

  // 巡检计划按负责班组汇总到位率
  const teamInspectRows = useMemo(() => {
    if (!insPlans?.length) return []
    const byTeam = new Map()
    insPlans.forEach(item => {
      const p = item.plan || {}
      const team = p.team || '未指定'
      const cur = byTeam.get(team) || { team, plans: 0, done: 0, missed: 0, abnormal: 0 }
      cur.plans++
      const tot = num(item.count14) ?? 0
      const mis = num(item.missed14) ?? 0
      const abn = num(item.abnormal14) ?? 0
      cur.done += Math.max(0, tot - mis)
      cur.missed += mis
      cur.abnormal += abn
      byTeam.set(team, cur)
    })
    return [...byTeam.values()].map(x => {
      const denom = x.done + x.missed
      return { ...x, rate: denom > 0 ? x.done / denom * 100 : null }
    })
  }, [insPlans])

  const axN = { color: '#7f9bb8', fontSize: 11 }
  const postOpt = useMemo(() => st?.byPost?.length ? {
    animation: false,
    color: PIE_C, tooltip: { trigger: 'item', confine: true, formatter: '{b}：{c}人（{d}%）' }, legend: { show: false },
    series: [{ type: 'pie', radius: ['40%', '60%'], center: ['50%', '52%'], avoidLabelOverlap: true, minShowLabelAngle: 0,
      label: { color: '#cbd5e1', fontSize: 11, formatter: '{b} {c}人' }, labelLine: { length: 6, length2: 6 },
      itemStyle: { borderColor: '#0a1830', borderWidth: 2 }, data: st.byPost.map(x => ({ name: x.k, value: x.n })) }],
  } : null, [st])

  const ageOpt = useMemo(() => st?.byAge?.length ? {
    animation: false,
    grid: { left: 12, right: 16, top: 32, bottom: 10, containLabel: true }, tooltip: { trigger: 'axis', confine: true, axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: st.byAge.map(x => x.k), axisLabel: { color: '#7f9bb8', interval: 0, hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '人', minInterval: 1, nameTextStyle: axN, max: v => Math.ceil((v.max || 1) * 1.18), axisLabel: { color: '#7f9bb8', margin: 8 } },
    series: [{ type: 'bar', barWidth: 26, data: st.byAge.map(x => x.n), label: { show: true, position: 'top', color: '#cbd5e1', fontFamily: 'var(--font-num)' },
      itemStyle: { borderRadius: [3, 3, 0, 0], color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#38bdf8' }, { offset: 1, color: 'rgba(56,189,248,.15)' }] } } }],
  } : null, [st])

  const teamEnergyOpt = useMemo(() => {
    if (!teamEnergy?.hasAny) return null
    const avg = teamEnergy.plantAvg
    return {
      animation: false,
      grid: { left: 12, right: 20, top: 28, bottom: 6, containLabel: true },
      tooltip: { trigger: 'axis', confine: true, valueFormatter: v => v == null ? '缺测' : `${fmt(v, 3)} kWh/m³` },
      xAxis: { type: 'category', data: teamEnergy.rows.map(r => r.team), axisLabel: { color: '#cbd5e1', interval: 0 } },
      yAxis: { type: 'value', name: 'kWh/m³', nameTextStyle: axN, scale: true, axisLabel: { color: '#7f9bb8' } },
      series: [{
        type: 'bar', barWidth: 24,
        data: teamEnergy.rows.map(r => ({
          value: r.kwh != null ? +r.kwh.toFixed(3) : null,
          itemStyle: { borderRadius: [3, 3, 0, 0], color: r.devPct != null && r.devPct > 2 ? '#fb923c' : r.devPct != null && r.devPct < -1 ? '#34d399' : '#38bdf8' },
        })),
        label: { show: true, position: 'top', color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: p => p.value == null ? '--' : fmt(p.value, 3) },
        markLine: avg != null ? { silent: true, symbol: 'none', data: [{ yAxis: +avg.toFixed(3), lineStyle: { color: '#fbbf24', type: 'dashed' }, label: { color: '#fbbf24', position: 'insideEndTop', formatter: `均 ${fmt(avg, 3)}` } }] } : undefined,
      }],
    }
  }, [teamEnergy])

  const teamInspectOpt = useMemo(() => {
    if (!teamInspectRows.length) return null
    return {
      animation: false,
      grid: { left: 10, right: 44, top: 14, bottom: 8, containLabel: true },
      tooltip: { trigger: 'axis', confine: true, valueFormatter: v => v == null ? '--' : `${fmt(v, 1)}%` },
      xAxis: { type: 'value', min: v => Math.max(0, Math.floor((v.min != null && Number.isFinite(v.min) ? v.min : 80) - 5)), max: 100, axisLabel: { color: '#7f9bb8', formatter: '{value}%' } },
      yAxis: { type: 'category', inverse: true, data: teamInspectRows.map(x => x.team), axisLabel: { color: '#cbd5e1' } },
      series: [{
        type: 'bar', barWidth: 14,
        data: teamInspectRows.map(x => ({
          value: x.rate != null ? +x.rate.toFixed(1) : null,
          itemStyle: { borderRadius: [0, 3, 3, 0], color: x.rate >= 98 ? '#34d399' : x.rate >= 90 ? '#fbbf24' : '#fb923c' },
        })),
        label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: p => p.value == null ? '--' : fmt(p.value, 1) + '%' },
      }],
    }
  }, [teamInspectRows])

  const single = scope && scope.byPlant.length <= 1
  const teamOpt = useMemo(() => st?.byTeam?.length ? {
    animation: false,
    grid: { left: 12, right: 16, top: 36, bottom: 10, containLabel: true }, tooltip: { trigger: 'axis', confine: true, axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: st.byTeam.map(x => x.k), axisLabel: { color: '#7f9bb8', interval: 0, hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '人', minInterval: 1, nameTextStyle: axN, max: v => Math.ceil((v.max || 1) * 1.18), axisLabel: { color: '#7f9bb8', margin: 8 } },
    series: [{ type: 'bar', barWidth: 26, data: st.byTeam.map(x => ({ value: x.n, itemStyle: { borderRadius: [3, 3, 0, 0], color: x.k === '常日班' ? '#fbbf24' : '#34d399' } })),
      label: { show: true, position: 'top', color: '#cbd5e1', fontFamily: 'var(--font-num)' } }],
  } : null, [st])

  const plantOpt = useMemo(() => scope?.byPlant?.length ? {
    animation: false,
    grid: { left: 10, right: 36, top: 10, bottom: 8, containLabel: true }, tooltip: { trigger: 'axis', confine: true, axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', minInterval: 1, max: v => Math.ceil((v.max || 1) * 1.16), axisLabel: { color: '#7f9bb8' } },
    yAxis: { type: 'category', data: scope.byPlant.map(x => x.name).reverse(), axisLabel: { color: '#cbd5e1' } },
    series: [{ type: 'bar', barWidth: 12, label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)' },
      data: scope.byPlant.map(x => ({ value: x.n, itemStyle: { borderRadius: [0, 3, 3, 0], color: x.plantId === pid ? '#fbbf24' : '#38bdf8' } })).reverse() }],
  } : null, [scope, pid])

  if (plants && !plants.length) return <NoPlant />

  const opTeams = TEAMS.slice(0, 4).reduce((s, t) => s + kv(st?.byTeam, t), 0)
  const onDutyCount = st ? kv(st.byStatus, '在岗') : null
  const onDutyRate = st && st.total > 0 && onDutyCount != null ? onDutyCount / st.total * 100 : null
  const insDenom = (num(insStats?.finished) ?? 0) + (num(insStats?.missed) ?? 0)
  const insRate = insStats && insDenom > 0 ? num(insStats.rate) : null
  const allCertValidRate = st && st.total > 0 ? (st.total - (num(st.certExpired) ?? 0)) / st.total * 100 : null
  const secValidRate = certStats?.security?.rate ?? allCertValidRate
  const skel = <div className="hud-skel" style={{ flex: 1 }} />

  return <div className="ww-e st">
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
      {scope && <>
        <WwCap k="组织规模" v={`${scope.byPlant.length} 厂 / ${scope.total}`} unit="人" />
        {todayDuty?.curShift && <WwCap k="此刻当班" v={`${todayDuty.curShift.team} (${todayDuty.curShift.label})`} color="var(--hud-ok)" />}
        <WwCap k="证书临期（60 天）" v={scope.certExpiring} unit="人" color="var(--hud-warn)" />
        <WwCap k="证书过期" v={scope.certExpired} unit="人" color={scope.certExpired ? 'var(--hud-danger)' : undefined} />
        <span className="t-muted st-note">手机号已脱敏 · 排班及绩效基于实测工单与小时能耗归集</span></>}
    </>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k={`${plant?.shortName || ''}在岗与当班调度`} icon="users" kind="dual" sv={[
        { k: `全厂在岗率 ${onDutyRate != null ? fmt(onDutyRate, 1) + '%' : '--'}`, v: onDutyCount, n: 0, unit: '人', color: 'var(--hud-ok)' },
        { k: todayDuty ? `三班 ${todayDuty.opOnDutySum ?? '--'} + 常日 ${todayDuty.isWeekday ? (todayDuty.dayOnDuty ?? '--') : '休'}` : '今日排班加载中', v: todayDuty?.todayTotalOnDuty, n: 0, unit: '人', color: 'var(--hud-primary)' },
      ]} />
      <HudKpi k="特种作业 / 安全资质有效率" icon="shield" kind="gauge" v={secValidRate} pct={secValidRate != null ? Math.min(secValidRate, 100) : 0} n={1} unit="%"
        ringColor={secValidRate != null && secValidRate < 95 ? 'var(--hud-warn)' : 'var(--hud-ok)'}
        color={secValidRate != null && secValidRate < 95 ? 'var(--hud-warn)' : 'var(--hud-ok)'}
        sub={certStats ? `特种与安管有效 ${certStats.security.valid}/${certStats.security.total} · 全员 ${certStats.all.valid}/${certStats.all.total}` : (st ? `在册 ${st.total} 人 · 过期 ${st.certExpired ?? '--'} 人` : '加载中')} />
      <HudKpi k="巡检执行到位率（14天）" icon="checkSq" kind="gauge" v={insRate} pct={insRate != null ? Math.min(insRate, 100) : 0} n={1} unit="%"
        ringColor={insRate != null && insRate < 95 ? 'var(--hud-warn)' : 'var(--hud-ok)'}
        color={insRate != null && insRate < 95 ? 'var(--hud-warn)' : 'var(--hud-ok)'}
        sub={insStats && insDenom > 0 ? `完成 ${fmt(insStats.finished, 0)} · 漏检 ${fmt(insStats.missed, 0)} · 异常 ${fmt(insStats.abnormal, 0)}` : '暂无近14天巡检记录'} />
      <HudKpi k="班组排班编制" icon="clock" kind="dual" sv={[
        { k: '四班三运转', v: st ? opTeams : null, n: 0, unit: '人', color: 'var(--hud-primary)' },
        { k: '常日班', v: st ? kv(st.byTeam, '常日班') : null, n: 0, unit: '人', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="证书预警与复审" icon="alert" kind="dual" sv={[
        { k: '60 天内临期', v: st?.certExpiring, n: 0, unit: '人', color: 'var(--hud-warn)' },
        { k: '已过期未换证', v: st?.certExpired, n: 0, unit: '人', color: st?.certExpired ? 'var(--hud-danger)' : 'var(--hud-ok)' },
      ]} />
    </HudKpis>

    <HudPanel title="岗位与安全资质分布" icon="chart"
      ext={<HudSeg items={[{ k: 'post', t: '岗位' }, { k: 'cert', t: '安全资质' }, { k: 'age', t: '年龄' }]} value={leftTab} onChange={setLeftTab} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      {leftTab === 'post' ? (!st ? skel : postOpt ? <HudChart option={postOpt} /> : <Empty text="暂无岗位数据" />)
        : leftTab === 'age' ? (!st ? skel : ageOpt ? <HudChart option={ageOpt} /> : <Empty text="暂无年龄数据" />)
        : !certStats ? <Loading /> : !certStats.byCert.length ? <Empty text="暂无特种作业及安全资质台账" /> :
          <div className="ww-scroll st-qual-list">
            {certStats.byCert.map(c => {
              const rate = c.total > 0 ? c.valid / c.total * 100 : null
              const barColor = c.expired > 0 ? '#f87171' : c.expiring > 0 ? '#fbbf24' : '#34d399'
              return <div key={c.cert} className="st-qual-row">
                <div className="st-qual-top">
                  <span title={c.cert} style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{c.cert}</span>
                  <HudTag c={c.kind.c}>{c.kind.t}</HudTag>
                </div>
                <div className="st-qual-bar"><div className="st-qual-fill" style={{ width: `${rate != null ? rate : 0}%`, background: barColor }} /></div>
                <div className="st-qual-sub">
                  <span>持证 <b style={{ color: '#f1f5f9' }}>{c.total}</b> 人 · 有效 <b style={{ color: '#34d399' }}>{c.valid}</b></span>
                  <span>{c.expired > 0 ? <b style={{ color: 'var(--hud-danger)' }}>过期 {c.expired}</b> : c.expiring > 0 ? <b style={{ color: 'var(--hud-warn)' }}>临期 {c.expiring}</b> : <span style={{ color: '#34d399' }}>有效率 {fmt(rate, 0)}%</span>}</span>
                </div>
              </div>
            })}
          </div>}
    </HudPanel>

    <HudPanel title="班组周排班 · 四班三运转与当班在岗" icon="calendar" bodyStyle={{ padding: '8px 12px', display: 'flex', flexDirection: 'column' }} ext={<span className="ww-row">
      <button type="button" className="hud-btn ghost sm" onClick={() => shiftWeek(-1)}><Icon n="chevLeft" s={13} />上周</button>
      <button type="button" className="hud-btn ghost sm" onClick={() => setWeek('')}>本周</button>
      <button type="button" className="hud-btn ghost sm" onClick={() => shiftWeek(1)}>下周<Icon n="chevRight" s={13} /></button>
    </span>}>
      {todayDuty && <div className="st-duty-strip" aria-label="今日各班次当班在岗">
        {todayDuty.cards.map(c => <div key={c.key} className={'st-duty-card' + (c.live ? ' live' : '')}>
          <div className="st-duty-top">
            <span><b style={{ color: c.color }}>{c.label}</b> · {c.hours}</span>
            {c.live && <HudTag c="green">当班中</HudTag>}
          </div>
          <div className="st-duty-mid">
            <strong>{c.team}</strong>
            <span>{c.onDuty != null && c.total != null ? `在岗 ${c.onDuty}/${c.total}人` : c.total != null ? `编制 ${c.total}人` : '--'}</span>
          </div>
          <div className="st-duty-sub">值班长：{c.leader}</div>
        </div>)}
      </div>}
      {!ro ? <Loading /> : !ro.teams.length ? <Empty text="暂无排班" /> : <>
        <div className="ww-scroll"><table className="st-roster"><thead><tr><th style={{ width: 146 }}>班组 / 值班长</th>{ro.days.map(d => <th key={d.date} className={d.today ? 'today' : ''}>{d.week}{d.today && <em className="st-today-pill">今日</em>}<small>{d.label}</small></th>)}</tr></thead>
          <tbody>{ro.teams.map(t => {
            const onCnt = t.members ? t.members.filter(m => m.status === '在岗').length : null
            return <tr key={t.team}>
              <td title={`${t.team} 值班长 ${t.leader} · 在岗 ${onCnt ?? '--'}/${t.members?.length ?? '--'}人`}><b>{t.team}</b> <span className="t-muted">{t.leader} · {onCnt ?? '--'}/{t.members?.length ?? '--'}</span></td>
              {t.shifts.map((s, i) => <td key={i} className={ro.days[i].today ? 'today' : ''}><span className={'sh' + (s === '休' ? ' rest' : '')} style={{ color: SHIFT[s]?.[0], borderColor: SHIFT[s]?.[0], background: (SHIFT[s]?.[0] || '#64748b') + '1a' }}>{SHIFT[s]?.[1] || s}</span></td>)}
            </tr>
          })}
            <tr><td><b>常日班</b> <span className="t-muted">{ro.dayShift}人</span></td>{ro.days.map((d, i) => <td key={i} className={d.today ? 'today' : ''}>
              <span className="t-muted num" style={{ fontSize: 11.5 }}>{['周六', '周日'].includes(d.week) ? '休' : '08:30–17:00'}</span></td>)}</tr>
          </tbody></table></div>
        <div className="st-legend">{Object.entries(ro.shiftTime || {}).map(([k, v]) => <span key={k}><i style={{ background: SHIFT[k]?.[0] }} />{SHIFT[k]?.[1] || k} <span className="num">{v}</span></span>)}
          <span className="t-muted" style={{ marginLeft: 'auto' }}>{ro.rule}</span></div>
      </>}
    </HudPanel>

    <HudPanel title="安全资质与持证临期提醒" icon="calendar" bodyStyle={{ display: 'flex', flexDirection: 'column' }}
      ext={<span>60 天内到期及已过期</span>}>
      {certStats && <div className="st-cert-sum">
        <span>特种/安全证有效 <b style={{ color: 'var(--hud-ok)' }}>{certStats.security.valid}</b>/{certStats.security.total}</span>
        <span>临期 <b style={{ color: 'var(--hud-warn)' }}>{certStats.security.expiring}</b></span>
        <span>过期 <b style={{ color: certStats.security.expired ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{certStats.security.expired}</b></span>
      </div>}
      {!st ? <Loading /> : !st.expiringList?.length ? <Empty text="暂无临期或过期证书" /> :
        <div className="ww-scroll st-cert">{st.expiringList.map(s => {
          const days = Math.ceil((new Date(s.certExpire).getTime() - now) / 86400000)
          const kd = certKind(s.cert)
          return <div key={s.id} className="it">
            <div className="d num" style={{ color: days < 0 ? 'var(--hud-danger)' : days <= 30 ? 'var(--hud-orange)' : 'var(--hud-warn)' }}>{days < 0 ? '过期' : days}<small>{days < 0 ? `${-days}天` : '天'}</small></div>
            <div className="t">
              <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
                <b>{s.name}</b>
                <HudTag c={POST_C[s.post] || 'gray'}>{s.post}</HudTag>
                <HudTag c={kd.c}>{kd.t}</HudTag>
                <span className="t-muted" style={{ fontSize: 11.5 }}>{s.team} · {s.title}</span>
              </div>
              <div className="c">{s.cert} · 到期 <span className="num">{dfmt(s.certExpire)}</span></div>
            </div>
          </div>
        })}</div>}
    </HudPanel>

    <HudPanel title="班组能耗绩效与巡检协同" icon="zap"
      ext={<HudSeg items={[{ k: 'energy', t: '吨水电耗' }, { k: 'inspect', t: '巡检到位' }]} value={perfTab} onChange={setPerfTab} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      {perfTab === 'energy' ? (
        !teamEnergy ? skel : !teamEnergy.hasAny ? <Empty text="近 7 天暂无足够小时电耗数据归集" /> : <>
          <div style={{ flex: 1, minHeight: 110, display: 'flex', flexDirection: 'column' }}>
            <HudChart option={teamEnergyOpt} />
          </div>
          <div className="st-perf-grid">
            {teamEnergy.rows.map(r => <div key={r.team} className="st-perf-row">
              <b>{r.team}</b>
              <span className="meta">水量 {fmt(r.inflow / 1e4, 2)} 万m³ · 实测 {r.hours}h</span>
              <span className="val">{r.kwh != null ? `${fmt(r.kwh, 3)}` : '--'} <small className="t-muted" style={{ fontWeight: 400 }}>kWh/m³</small></span>
              <span className="dev" style={{ color: r.devPct == null ? '#7f9bb8' : r.devPct > 2 ? 'var(--hud-orange)' : r.devPct < 0 ? 'var(--hud-ok)' : '#cbd5e1' }}>
                {r.devPct != null ? `${r.devPct > 0 ? '+' : ''}${fmt(r.devPct, 1)}%` : '--'}
              </span>
            </div>)}
          </div>
        </>
      ) : (
        !insPlans ? skel : !teamInspectRows.length ? <Empty text="暂无班组巡检计划数据" /> : <>
          <div style={{ flex: 1, minHeight: 110, display: 'flex', flexDirection: 'column' }}>
            <HudChart option={teamInspectOpt} />
          </div>
          <div className="st-perf-grid">
            {teamInspectRows.map(r => <div key={r.team} className="st-perf-row">
              <b>{r.team}</b>
              <span className="meta">{r.plans} 项计划 · 完成 {r.done} / 漏检 {r.missed}</span>
              <span className="val" style={{ color: r.rate != null && r.rate >= 98 ? 'var(--hud-ok)' : 'var(--hud-warn)' }}>{r.rate != null ? `${fmt(r.rate, 1)}%` : '--'}</span>
              <span className="dev" style={{ color: r.abnormal ? 'var(--hud-orange)' : '#7f9bb8' }}>异常 {r.abnormal}</span>
            </div>)}
          </div>
        </>
      )}
    </HudPanel>

    <HudPanel title="在册人员与资质档案" icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, padding: '8px 12px' }}>
      <div className="st-bar">
        <HudDropdown value={f.post} items={[{ k: '', t: '全部岗位' }, ...POSTS.map(p => ({ k: p, t: p }))]} onChange={k => setFilter('post', k)} />
        <HudDropdown value={f.team} items={[{ k: '', t: '全部班组' }, ...TEAMS.map(p => ({ k: p, t: p }))]} onChange={k => setFilter('team', k)} />
        <HudDropdown value={f.cert} items={[{ k: '', t: '全部证书状态' }, { k: 'expiring', t: '60 天内到期' }, { k: 'expired', t: '已过期' }]} onChange={k => setFilter('cert', k)} menuWidth={160} />
        {(f.post || f.team || f.cert) && <button type="button" className="hud-btn ghost sm" onClick={() => { setPage(1); setF({ post: '', team: '', cert: '' }) }}>重置</button>}
        <span className="t-muted num" style={{ marginLeft: 'auto', fontSize: 12 }}>匹配 <b style={{ color: '#f8fafc' }}>{fmt(list.total, 0)}</b> 人</span>
      </div>
      <div className="ww-scroll">
        <DataTable rows={list.list} columns={[
          { k: 'name', t: '姓名 / 工号', w: 118, r: s => <div><b style={{ fontWeight: 500, color: '#f1f5f9' }}>{s.name}</b> <small className="t-muted">{s.gender}·{s.age}</small><div className="num t-muted" style={{ fontSize: 11 }}>{s.code}</div></div> },
          { k: 'post', t: '岗位 / 职务', w: 122, r: s => <div style={{ display: 'flex', alignItems: 'center', gap: 5 }}><HudTag c={POST_C[s.post] || 'gray'}>{s.post}</HudTag><span>{s.title}</span></div> },
          { k: 'team', t: '班组', w: 62 },
          { k: 'cert', t: '持证与安全资质', r: s => {
            const kd = certKind(s.cert)
            return <div className="st-cert-cell"><HudTag c={kd.c} style={{ marginRight: 5 }}>{kd.t}</HudTag><span>{s.cert || '--'}</span></div>
          } },
          { k: 'certExpire', t: '资质到期', w: 106, r: s => {
            if (!s.certExpire) return <span className="t-muted">--</span>
            const dd = Math.ceil((new Date(s.certExpire).getTime() - now) / 86400000)
            return <div className="num"><span style={{ color: dd < 0 ? 'var(--hud-danger)' : dd < 60 ? 'var(--hud-warn)' : undefined }}>{dfmt(s.certExpire)}</span>
              <div style={{ fontSize: 11, color: dd < 0 ? 'var(--hud-danger)' : dd < 60 ? 'var(--hud-warn)' : '#7f9bb8' }}>{dd < 0 ? `逾期${-dd}天` : dd < 60 ? `剩${dd}天` : '有效'}</div></div>
          } },
          { k: 'phone', t: '联系手机', w: 100, r: s => <span className="num">{s.phone}</span> },
          { k: 'status', t: '状态', w: 64, r: s => <HudTag c={STAFF_ST_C[s.status] || 'gray'}>{s.status}</HudTag> },
        ]} />
        {list.list && !list.list.length && <Empty text="没有符合条件的人员" />}
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </HudPanel>

    <HudPanel title={single || rightTab === 'team' ? '本厂班组人员编制' : '各厂人员对比'} icon={single || rightTab === 'team' ? 'users' : 'factory'}
      ext={!single ? <HudSeg items={[{ k: 'plant', t: '各厂人数' }, { k: 'team', t: '本厂班组' }]} value={rightTab} onChange={setRightTab} /> : <span>四班运行 + 常日班</span>}>
      {(single || rightTab === 'team')
        ? (!st ? skel : teamOpt ? <HudChart option={teamOpt} /> : <Empty text="暂无班组数据" />)
        : (!scope ? skel : plantOpt ? <HudChart option={plantOpt} /> : <Empty text="暂无数据" />)}
    </HudPanel>
  </div>
}
