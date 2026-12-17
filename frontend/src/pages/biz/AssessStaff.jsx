// T22-2 人员考核组 · 人员三页：人员档案（统计 + 名册）、班组排班（四班三运转周视图）、证书管理（临期/过期提醒与复审换证登记）
// 来源：驾驶舱 污水厂 › 人员档案；接口 /biz/assess/staff*（数据按可见厂站过滤）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, http } from '../../api'
import { Chart } from '../../components/ui'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, fmtN, fmtT, today, toast, light,
} from './kit'

const fmtD = t => (t ? fmtT(t).slice(0, 10) : '--')
const certsTo = p => '/biz/assess/certs?' + new URLSearchParams(Object.entries(p).filter(([, v]) => v)).toString()
const usePlantName = () => {
  const ps = usePlants()
  return useMemo(() => { const m = {}; ps.forEach(p => { m[p.id] = p.shortName || p.name }); return m }, [ps])
}
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const rateColor = r => r == null ? undefined : r >= 95 ? '#047857' : r >= 85 ? '#d97706' : '#dc2626'
const scoreColor = s => s == null ? undefined : s >= 90 ? '#047857' : s >= 80 ? '#1677ff' : s >= 60 ? '#d97706' : '#dc2626'
const rateBarColor = r => r >= 95 ? '#10b981' : r >= 85 ? '#f59e0b' : '#ef4444'
const csvVal = v => (v == null || v === '' || (typeof v === 'number' && !Number.isFinite(v)) ? '--' : v)
const csvNum = (v, n = 1) => (v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : Number(v).toFixed(n))
const perfGrade = s => s == null ? '--' : s >= 90 ? '优秀' : s >= 80 ? '良好' : s >= 60 ? '合格' : '不合格'
const gradeTagColor = { 优秀: 'green', 良好: 'blue', 合格: 'orange', 不合格: 'red' }
const calcWeightedScore = pairs => {
  let num = 0, den = 0
  pairs.forEach(([v, w]) => {
    if (v != null && Number.isFinite(Number(v))) {
      num += Number(v) * w
      den += w
    }
  })
  return den > 0 ? Number((num / den).toFixed(1)) : null
}
async function loadAllStaff(params = {}) {
  const first = await biz.get('/assess/staff', { ...params, page: 1, size: 200 })
  const list = [...(first?.list || [])]
  const total = Number(first?.total || list.length)
  for (let p = 2; list.length < total && p <= 10; p += 1) {
    const next = await biz.get('/assess/staff', { ...params, page: p, size: 200 })
    const rows = next?.list || []
    if (!rows.length) break
    list.push(...rows)
  }
  return list
}
// 统计分组兼容 [{k,n}] 与 {k:n} 两种形态
const kv = a => Array.isArray(a) ? a.map(x => ({ k: x.k ?? x.name ?? x.post ?? x.team, n: x.n ?? x.value ?? x.count ?? 0 })) : Object.entries(a || {}).map(([k, n]) => ({ k, n }))
const barOpt = (rows, name) => light({
  animation: false,
  tooltip: { trigger: 'axis' }, grid: { left: 40, right: 16, top: 24, bottom: 40 },
  xAxis: { type: 'category', data: rows.map(x => x.k), axisLabel: { interval: 0, rotate: rows.length > 6 ? 30 : 0 } },
  yAxis: { type: 'value', minInterval: 1 },
  series: [{ name, type: 'bar', barMaxWidth: 28, itemStyle: { borderRadius: [4, 4, 0, 0] }, label: { show: true, position: 'top', fontFamily: 'DIN Alternate, Roboto Mono, monospace', color: '#334155' }, data: rows.map(x => x.n) }],
})
const rankBarOpt = (rows, { unit = '%', target = 95, maxVal } = {}) => {
  if (!rows.length) return null
  const asc = [...rows].reverse()
  return light({
    animation: false,
    grid: { left: 78, right: 56, top: 18, bottom: 26 },
    xAxis: { type: 'value', min: 0, max: maxVal ?? (unit === '%' ? 100 : undefined), axisLabel: { formatter: unit ? `{value}${unit}` : '{value}' } },
    yAxis: { type: 'category', data: asc.map(x => x.label) },
    series: [{
      name: '指标值', type: 'bar', barMaxWidth: 18,
      data: asc.map(x => ({
        value: x.value,
        itemStyle: { color: x.color || (unit === '%' ? rateBarColor(x.value) : '#1677ff'), borderRadius: [0, 4, 4, 0] },
      })),
      label: { show: true, position: 'right', formatter: `{c}${unit}`, fontFamily: 'DIN Alternate, Roboto Mono, monospace', color: '#0f172a' },
      ...(target != null ? {
        markLine: {
          silent: true, symbol: 'none', label: { fontSize: 11 },
          data: [{ xAxis: target, lineStyle: { color: '#10b981', type: 'dashed' }, label: { formatter: `达标 ${target}${unit}`, color: '#047857' } }],
        },
      } : {}),
    }],
  })
}
const certState = { expired: ['red', '已过期'], expiring: ['orange', '临期'], valid: ['green', '有效'] }
const SPECIAL_CERTS = ['电工', '有限空间', '化学检验', '化验', '危险化学品', '危化']
const isSpecialCert = value => SPECIAL_CERTS.some(name => String(value || '').includes(name))
const CertTag = ({ st, d }) => !st ? <span className="biz-muted">--</span>
  : <Tag c={certState[st][0]}>{st === 'expired' ? `已过期 ${-d} 天` : st === 'expiring' ? `${d} 天后到期` : '有效'}</Tag>

// ---------------------------------------------------------------- 人员档案
export function Staff() {
  const go = useNavigate()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), post = qs('post'), team = qs('team'), kw = qs('kw'), cert = qs('cert'), id = qs('id')
  const [page, setPage] = useState(1)
  const [perfMode, setPerfMode] = useState('team')
  const [perfPage, setPerfPage] = useState(1)
  const sts = useLoad(() => biz.get('/assess/staff/stats', { plantId }), [plantId])
  const certsSt = useLoad(() => biz.get('/assess/staff/certs', { plantId }), [plantId])
  const allStaffSt = useLoad(() => loadAllStaff({ plantId }), [plantId])
  const woSt = useLoad(() => api.workorders({ size: 200 }).catch(() => ({ list: [] })), [])
  const inspSt = useLoad(() => http.get('/equipment/inspect/stats', { params: { days: 14 } }).catch(() => null), [])
  const inspRecSt = useLoad(() => http.get('/equipment/inspect/records', { params: { size: 200 } }).catch(() => ({ list: [] })), [])
  const st = useLoad(() => biz.get('/assess/staff', { plantId, post, team, keyword: kw, cert, page, size: 20 }), [plantId, post, team, kw, cert, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setPerfPage(1); setQs(p) }
  const posts = kv(s?.byPost), teams = kv(s?.byTeam), ages = kv(s?.byAge)
  const sel = d?.list?.find(x => String(x.id) === id) || (allStaffSt.data || []).find(x => String(x.id) === id)
  const specialSoon30 = s?.expiringList?.filter(x => isSpecialCert(x.cert) && x.certExpire && new Date(x.certExpire) >= new Date() && new Date(x.certExpire) < new Date(Date.now() + 30 * 86400000)).length || 0
  const specialExpired = s?.expiringList?.filter(x => isSpecialCert(x.cert) && x.certExpire && new Date(x.certExpire) < new Date()).length || 0

  const woAgg = useMemo(() => {
    const byPlant = new Map(), byPerson = new Map()
    const now = Date.now()
    ;(woSt.data?.list || []).forEach(w => {
      const dueMs = w.dueAt ? new Date(w.dueAt).getTime() : NaN
      const endMs = w.status === 'done' && w.updatedAt ? new Date(w.updatedAt).getTime() : now
      const overdue = w.overdue === true || (Number.isFinite(dueMs) && endMs > dueMs)
      const add = (map, key) => {
        if (key == null || key === '') return
        const cur = map.get(key) || { total: 0, timely: 0 }
        cur.total += 1
        if (!overdue) cur.timely += 1
        map.set(key, cur)
      }
      add(byPlant, String(w.plantId))
      if (w.assignee) add(byPerson, String(w.assignee).trim())
    })
    const toRate = x => x && x.total > 0 ? Number((x.timely * 100 / x.total).toFixed(1)) : null
    return { byPlant, byPerson, toRate }
  }, [woSt.data])

  const inspAgg = useMemo(() => {
    const byPlant = new Map(), byPerson = new Map()
    ;(inspSt.data?.byPlant || []).forEach(p => {
      const done = Number(p.done || 0), missed = Number(p.missed || 0)
      const rate = p.rate != null ? Number(Number(p.rate).toFixed(1)) : (done + missed > 0 ? Number((done * 100 / (done + missed)).toFixed(1)) : null)
      byPlant.set(String(p.plantId), { done, missed, rate })
    })
    ;(inspRecSt.data?.list || []).forEach(r => {
      if (!r.executor || r.status === 'doing') return
      const key = String(r.executor).trim()
      const cur = byPerson.get(key) || { done: 0, missed: 0 }
      if (r.status === 'done' || r.status === 'abnormal') cur.done += 1
      else if (r.status === 'missed') cur.missed += 1
      byPerson.set(key, cur)
    })
    const personRate = name => {
      const cur = byPerson.get(String(name || '').trim())
      if (!cur || cur.done + cur.missed <= 0) return null
      return Number((cur.done * 100 / (cur.done + cur.missed)).toFixed(1))
    }
    return { byPlant, personRate }
  }, [inspSt.data, inspRecSt.data])

  const teamScoreRows = useMemo(() => {
    const certList = certsSt.data?.list || []
    const byT = new Map()
    teams.forEach(t => {
      if (!t.k) return
      byT.set(t.k, { team: t.k, headcount: t.n, certTotal: 0, valid: 0, expiring: 0, soon30: 0, expired: 0 })
    })
    certList.forEach(c => {
      const k = c.team || '未分班组'
      const cur = byT.get(k) || { team: k, headcount: 0, certTotal: 0, valid: 0, expiring: 0, soon30: 0, expired: 0 }
      cur.certTotal += 1
      if (c.state === 'expired') cur.expired += 1
      else if (c.state === 'expiring') {
        cur.expiring += 1
        if (c.daysLeft < 30) cur.soon30 += 1
      } else cur.valid += 1
      byT.set(k, cur)
    })
    return [...byT.values()].map(x => ({
      ...x,
      complianceRate: x.certTotal > 0 ? Number(((x.certTotal - x.expired) * 100 / x.certTotal).toFixed(1)) : null,
      validRate: x.certTotal > 0 ? Number((x.valid * 100 / x.certTotal).toFixed(1)) : null,
    })).sort((a, b) => (b.complianceRate ?? -1) - (a.complianceRate ?? -1) || b.headcount - a.headcount)
  }, [teams, certsSt.data])

  const teamPerfRows = useMemo(() => {
    const allList = allStaffSt.data || []
    return teamScoreRows.map(t => {
      const members = allList.filter(m => (m.team || '未分班组') === t.team)
      const plantNames = [...new Set(members.map(m => pn[m.plantId]).filter(Boolean))]
      const plantLabel = plantNames.length ? plantNames.join('、') : (plantId ? (pn[plantId] || '--') : '--')
      const onDutyRate = members.length ? Number((members.filter(m => !m.status || m.status === '在岗').length * 100 / members.length).toFixed(1)) : null
      const woRates = members.map(m => woAgg.toRate(woAgg.byPerson.get(m.name)) ?? woAgg.toRate(woAgg.byPlant.get(String(m.plantId)))).filter(v => v != null)
      const woTimelyRate = woRates.length ? Number((woRates.reduce((a, b) => a + b, 0) / woRates.length).toFixed(1)) : null
      const inspRates = members.map(m => inspAgg.personRate(m.name) ?? inspAgg.byPlant.get(String(m.plantId))?.rate ?? null).filter(v => v != null)
      const inspectRate = inspRates.length ? Number((inspRates.reduce((a, b) => a + b, 0) / inspRates.length).toFixed(1)) : null
      const qualScore = calcWeightedScore([[t.complianceRate, 0.6], [onDutyRate, 0.4]])
      const perfScore = calcWeightedScore([[woTimelyRate, 0.35], [inspectRate, 0.35], [qualScore, 0.30]])
      return {
        ...t,
        plantLabel,
        onDutyRate,
        woTimelyRate,
        inspectRate,
        perfScore,
        grade: perfGrade(perfScore),
      }
    }).sort((a, b) => (b.perfScore ?? -1) - (a.perfScore ?? -1) || (b.complianceRate ?? -1) - (a.complianceRate ?? -1) || b.headcount - a.headcount)
      .map((x, idx) => ({ ...x, rank: idx + 1 }))
  }, [teamScoreRows, allStaffSt.data, pn, plantId, woAgg, inspAgg])

  const staffPerfRows = useMemo(() => {
    const base = allStaffSt.data || d?.list || []
    const now = Date.now(), soon60 = now + 60 * 86400000
    const q = kw.trim().toLowerCase()
    const filtered = base.filter(x => {
      if (post && x.post !== post) return false
      if (team && x.team !== team) return false
      if (cert === 'expiring') {
        const t = x.certExpire ? new Date(x.certExpire).getTime() : NaN
        if (!Number.isFinite(t) || t < now || t >= soon60) return false
      }
      if (q && ![x.name, x.code, x.cert, x.phone].some(v => String(v || '').toLowerCase().includes(q))) return false
      return true
    })
    return filtered.map(x => {
      const plantName = pn[x.plantId] || '--'
      const woTimelyRate = woAgg.toRate(woAgg.byPerson.get(x.name)) ?? woAgg.toRate(woAgg.byPlant.get(String(x.plantId)))
      const inspectRate = inspAgg.personRate(x.name) ?? inspAgg.byPlant.get(String(x.plantId))?.rate ?? null
      const daysLeft = x.certExpire ? Math.ceil((new Date(x.certExpire) - now) / 86400000) : null
      const certScore = !x.cert ? null : daysLeft == null ? 100 : daysLeft < 0 ? 0 : daysLeft < 30 ? 85 : daysLeft < 60 ? 92 : 100
      const dutyScore = x.status === '在岗' ? 100 : x.status === '培训' ? 90 : x.status ? 75 : null
      const qualScore = calcWeightedScore([[certScore, 0.6], [dutyScore, 0.4]])
      const perfScore = calcWeightedScore([[woTimelyRate, 0.35], [inspectRate, 0.35], [qualScore, 0.30]])
      return {
        ...x,
        plantName,
        woTimelyRate,
        inspectRate,
        certScore,
        perfScore,
        grade: perfGrade(perfScore),
      }
    }).sort((a, b) => (b.perfScore ?? -1) - (a.perfScore ?? -1) || (b.woTimelyRate ?? -1) - (a.woTimelyRate ?? -1) || String(a.code || '').localeCompare(String(b.code || '')))
      .map((x, idx) => ({ ...x, rank: idx + 1 }))
  }, [allStaffSt.data, d, post, team, kw, cert, pn, woAgg, inspAgg])

  const exportPerfCsv = () => {
    const scope = plantId ? `${pn[plantId] || plantId}_` : ''
    if (perfMode === 'team') {
      if (!teamPerfRows.length) return
      exportCsv(
        `班组绩效考核台账_${scope}${today()}.csv`,
        ['排名', '姓名/班组', '所属厂站', '人数', '持证合规率(%)', '在岗率(%)', '工单响应及时率(%)', '巡检完成率(%)', '综合绩效分', '评级'],
        teamPerfRows.map(x => [
          x.rank, csvVal(x.team), csvVal(x.plantLabel), csvVal(x.headcount),
          csvNum(x.complianceRate, 1), csvNum(x.onDutyRate, 1),
          csvNum(x.woTimelyRate, 1), csvNum(x.inspectRate, 1),
          csvNum(x.perfScore, 1), csvVal(x.grade),
        ])
      )
      toast.ok(`已导出 ${teamPerfRows.length} 条班组绩效台账`)
      return
    }
    if (!staffPerfRows.length) return
    exportCsv(
      `员工绩效考核台账_${scope}${today()}.csv`,
      ['排名', '姓名/班组', '工号', '班组', '岗位', '所属厂站', '工单响应及时率(%)', '巡检完成率(%)', '持证合规分', '综合绩效分', '评级'],
      staffPerfRows.map(x => [
        x.rank, csvVal(x.name), csvVal(x.code), csvVal(x.team), csvVal(x.post), csvVal(x.plantName),
        csvNum(x.woTimelyRate, 1), csvNum(x.inspectRate, 1), csvNum(x.certScore, 1),
        csvNum(x.perfScore, 1), csvVal(x.grade),
      ])
    )
    toast.ok(`已导出 ${staffPerfRows.length} 条员工绩效台账`)
  }
  const teamRankChart = useMemo(() => {
    const withCerts = teamScoreRows.filter(x => x.complianceRate != null)
    if (withCerts.length) {
      return rankBarOpt(withCerts.map(x => ({
        label: x.team,
        value: x.complianceRate,
        color: x.expired > 0 ? '#ef4444' : x.soon30 > 0 ? '#f59e0b' : '#10b981',
      })), { unit: '%', target: 100, maxVal: 100 })
    }
    if (teamScoreRows.length) {
      return rankBarOpt(teamScoreRows.map(x => ({ label: x.team, value: x.headcount })), { unit: '人', target: null })
    }
    return null
  }, [teamScoreRows])
  return <>
    {s && <div className="biz-stats">
      <Stat k="在册人员" v={s.total} unit="人" icon="users" tone="blue" onClick={() => pick({ post: '', team: '', cert: '' })} />
      <Stat k="平均年龄" v={fmtN(s.avgAge, 1)} unit="岁" icon="user" tone="aqua" />
      <Stat k="特种证 30 天内到期" v={specialSoon30} unit="人" icon="alert" tone={specialSoon30 ? 'red' : 'green'} color={specialSoon30 ? '#dc2626' : '#16a34a'} onClick={() => go(certsTo({ state: 'soon30', kind: 'special', plantId }))} />
      <Stat k="特种证已过期" v={specialExpired} unit="人" icon="xCircle" tone={specialExpired ? 'red' : 'green'} color={specialExpired ? '#dc2626' : '#16a34a'} onClick={() => go(certsTo({ state: 'expired', kind: 'special', plantId }))} />
      <Stat k="证书临期（60 天内）" v={s.certExpiring} unit="人" icon="clock" tone={s.certExpiring ? 'orange' : 'green'} color={s.certExpiring ? '#d97706' : '#16a34a'} onClick={() => pick({ cert: cert === 'expiring' ? '' : 'expiring' })} />
      <Stat k="证书已过期" v={s.certExpired} unit="人" icon="alert" tone={s.certExpired ? 'red' : 'green'} color={s.certExpired ? '#dc2626' : '#16a34a'} onClick={() => go(certsTo({ state: 'expired', plantId }))} />
      <Stat k="班组" v={teams.length} unit="个" icon="layers" tone="blue" onClick={() => go(`/biz/assess/shifts${plantId ? `?plantId=${plantId}` : ''}`)} />
      <Stat k="应急救援队伍" v="值守力量" icon="shield" tone="purple" onClick={() => go(`/biz/assess/shifts?tab=teams${plantId ? `&plantId=${plantId}` : ''}`)} />
    </div>}
    {s && teamScoreRows.length > 0 && <div className="biz-grid2">
      <Card title="班组持证合规率排名" sub="绿 100% 全部有效 · 橙 含30天内临期 · 红 存在过期证书">
        {teamRankChart ? <div className="biz-chart" style={{ height: Math.max(210, teamScoreRows.length * 34 + 42) }}><Chart option={teamRankChart} /></div>
          : <div className="biz-empty">暂无班组统计数据</div>}
      </Card>
      <Card flush title="班组人员与资质计分卡" ext={team && <Btn sm onClick={() => pick({ team: '' })}>全部班组</Btn>}>
        <Table rowKey="team" rows={teamScoreRows} selected={team} onRow={x => pick({ team: team === x.team ? '' : x.team })} rowClass={x => x.expired > 0 && 'biz-row-over'} columns={[
          { k: 'team', t: '班组', w: 92, r: x => <b>{x.team}</b> },
          { k: 'headcount', t: '人数', w: 68, num: true, r: x => <span style={NUM_STYLE}>{x.headcount ?? '--'}</span> },
          { k: 'certTotal', t: '持证', w: 68, num: true, r: x => <span style={NUM_STYLE}>{x.certTotal ?? '--'}</span> },
          { k: 'valid', t: '有效', w: 68, num: true, r: x => <span style={{ ...NUM_STYLE, color: '#047857' }}>{x.valid}</span> },
          { k: 'expiring', t: '临期', w: 68, num: true, r: x => <span style={{ ...NUM_STYLE, color: x.expiring ? '#d97706' : undefined }}>{x.expiring}</span> },
          { k: 'expired', t: '过期', w: 68, num: true, r: x => <span style={{ ...NUM_STYLE, color: x.expired ? '#dc2626' : '#047857', fontWeight: x.expired ? 700 : 500 }}>{x.expired}</span> },
          { k: 'complianceRate', t: '持证合规率', w: 108, num: true, r: x => x.complianceRate == null ? <span className="biz-muted">--</span> : <b style={{ ...NUM_STYLE, color: rateColor(x.complianceRate) }}>{fmtN(x.complianceRate, 1)}%</b> },
        ]} />
      </Card>
    </div>}
    {s && <Card flush title="班组及员工绩效排名" sub="综合绩效分 = 工单响应及时率×35% + 巡检完成率×35% + 资质在岗×30%（缺项按有效项折算）" ext={<>
      <Btn sm kind={perfMode === 'team' ? 'pri' : undefined} onClick={() => { setPerfMode('team'); setPerfPage(1) }}>班组排名 ({teamPerfRows.length})</Btn>
      <Btn sm kind={perfMode === 'staff' ? 'pri' : undefined} onClick={() => { setPerfMode('staff'); setPerfPage(1) }}>员工排名 ({staffPerfRows.length})</Btn>
      <Btn sm icon="file" disabled={!(perfMode === 'team' ? teamPerfRows.length : staffPerfRows.length)} onClick={exportPerfCsv}>导出绩效台账 CSV</Btn>
    </>}>
      {perfMode === 'team' ? (
        <Table rowKey="team" rows={teamPerfRows} empty="暂无班组绩效数据" selected={team} onRow={x => pick({ team: team === x.team ? '' : x.team })} rowClass={x => x.grade === '不合格' && 'biz-row-over'} columns={[
          { k: 'rank', t: '排名', w: 64, num: true, r: x => <b style={{ ...NUM_STYLE, color: x.rank <= 3 ? '#1677ff' : undefined }}>{x.rank}</b> },
          { k: 'team', t: '班组', w: 96, r: x => <b>{x.team}</b> },
          { k: 'plantLabel', t: '所属厂站', w: 200, r: x => <span title={x.plantLabel}>{x.plantLabel}</span> },
          { k: 'headcount', t: '人数', w: 68, num: true, r: x => <span style={NUM_STYLE}>{x.headcount ?? '--'}</span> },
          { k: 'complianceRate', t: '持证合规率', w: 102, num: true, r: x => x.complianceRate == null ? <span className="biz-muted">--</span> : <span style={{ ...NUM_STYLE, color: rateColor(x.complianceRate) }}>{fmtN(x.complianceRate, 1)}%</span> },
          { k: 'onDutyRate', t: '在岗率', w: 86, num: true, r: x => x.onDutyRate == null ? <span className="biz-muted">--</span> : <span style={NUM_STYLE}>{fmtN(x.onDutyRate, 1)}%</span> },
          { k: 'woTimelyRate', t: '工单响应及时率', w: 122, num: true, r: x => x.woTimelyRate == null ? <span className="biz-muted">--</span> : <span style={{ ...NUM_STYLE, color: rateColor(x.woTimelyRate) }}>{fmtN(x.woTimelyRate, 1)}%</span> },
          { k: 'inspectRate', t: '巡检完成率', w: 104, num: true, r: x => x.inspectRate == null ? <span className="biz-muted">--</span> : <span style={{ ...NUM_STYLE, color: rateColor(x.inspectRate) }}>{fmtN(x.inspectRate, 1)}%</span> },
          { k: 'perfScore', t: '综合绩效分', w: 104, num: true, r: x => x.perfScore == null ? <span className="biz-muted">--</span> : <b style={{ ...NUM_STYLE, color: scoreColor(x.perfScore) }}>{fmtN(x.perfScore, 1)}</b> },
          { k: 'grade', t: '评级', w: 82, r: x => x.grade && x.grade !== '--' ? <Tag c={gradeTagColor[x.grade] || 'gray'}>{x.grade}</Tag> : <span className="biz-muted">--</span> },
        ]} />
      ) : (
        <>
          <Table rowKey="id" rows={staffPerfRows.slice((perfPage - 1) * 15, perfPage * 15)} empty="暂无员工绩效数据" selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.grade === '不合格' && 'biz-row-over'} columns={[
            { k: 'rank', t: '排名', w: 64, num: true, r: x => <b style={{ ...NUM_STYLE, color: x.rank <= 3 ? '#1677ff' : undefined }}>{x.rank}</b> },
            { k: 'code', t: '工号', w: 92, r: x => <span style={NUM_STYLE}>{x.code || '--'}</span> },
            { k: 'name', t: '姓名', w: 90, r: x => <b>{x.name}</b> },
            { k: 'team', t: '班组', w: 82, r: x => x.team || '--' },
            { k: 'post', t: '岗位', w: 76, r: x => x.post || '--' },
            { k: 'plantName', t: '所属厂站', w: 130 },
            { k: 'woTimelyRate', t: '工单响应及时率', w: 122, num: true, r: x => x.woTimelyRate == null ? <span className="biz-muted">--</span> : <span style={{ ...NUM_STYLE, color: rateColor(x.woTimelyRate) }}>{fmtN(x.woTimelyRate, 1)}%</span> },
            { k: 'inspectRate', t: '巡检完成率', w: 104, num: true, r: x => x.inspectRate == null ? <span className="biz-muted">--</span> : <span style={{ ...NUM_STYLE, color: rateColor(x.inspectRate) }}>{fmtN(x.inspectRate, 1)}%</span> },
            { k: 'perfScore', t: '综合绩效分', w: 104, num: true, r: x => x.perfScore == null ? <span className="biz-muted">--</span> : <b style={{ ...NUM_STYLE, color: scoreColor(x.perfScore) }}>{fmtN(x.perfScore, 1)}</b> },
            { k: 'grade', t: '评级', w: 82, r: x => x.grade && x.grade !== '--' ? <Tag c={gradeTagColor[x.grade] || 'gray'}>{x.grade}</Tag> : <span className="biz-muted">--</span> },
          ]} />
          <Pager page={perfPage} size={15} total={staffPerfRows.length} onChange={setPerfPage} />
        </>
      )}
    </Card>}
    {s && <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 16 }}>
      <Card title="岗位分布">{posts.length ? <div className="biz-chart" style={{ height: 220 }}><Chart option={barOpt(posts, '人数')} /></div> : <div className="biz-empty">暂无数据</div>}</Card>
      <Card title="年龄结构">{ages.length ? <div className="biz-chart" style={{ height: 220 }}><Chart option={barOpt(ages, '人数')} /></div> : <div className="biz-empty">暂无数据</div>}</Card>
      <Card title="证书临期提醒" ext={<Btn sm kind="link" onClick={() => go(certsTo({ state: 'expiring', plantId }))}>全部临期 ›</Btn>}>
        {s.expiringList?.length ? s.expiringList.slice(0, 6).map((x, i) => <div key={x.id ?? i} className="biz-list-item" style={{ display: 'flex', justifyContent: 'space-between', padding: '6px 0' }}>
          <span>{x.name} <span className="biz-muted">{x.post} · {x.cert}</span></span><span className="biz-over" style={NUM_STYLE}>{fmtD(x.certExpire)}</span></div>)
          : <div className="biz-empty">60 天内无到期证书</div>}
      </Card>
    </div>}
    <Card flush title="人员名册" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={post} onChange={v => pick({ post: v })} all="全部岗位" options={posts.map(x => x.k)} />
      <Select value={team} onChange={v => pick({ team: v })} all="全部班组" options={teams.map(x => x.k)} />
      <Select value={cert} onChange={v => pick({ cert: v })} all="全部证书状态" options={[{ v: 'expiring', n: '证书临期' }]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="姓名/工号/电话" />
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} columns={[
          { k: 'code', t: '工号', w: 95, r: x => <span style={NUM_STYLE}>{x.code}</span> },
          { k: 'name', t: '姓名', w: 90 }, { k: 'gender', t: '性别', w: 60 },
          { k: 'age', t: '年龄', w: 68, num: true, r: x => <span style={NUM_STYLE}>{x.age ?? '--'}</span> },
          { k: 'plantId', t: '厂站', w: 130, r: x => pn[x.plantId] || '--' },
          { k: 'post', t: '岗位', w: 80 }, { k: 'title', t: '职称/职务', w: 100 },
          { k: 'team', t: '班组', w: 80, r: x => x.team || '--' },
          { k: 'cert', t: '证书', w: 150, r: x => <>{x.cert || '--'}{isSpecialCert(x.cert) && <Tag c="blue">特种作业</Tag>}</> },
          { k: 'certExpire', t: '证书有效期', w: 165, r: x => { const days = x.certExpire ? Math.ceil((new Date(x.certExpire) - new Date()) / 86400000) : null; return <span style={NUM_STYLE} className={days != null && days < 0 ? 'biz-over' : days != null && days < 30 ? 'biz-over' : undefined}>{fmtD(x.certExpire)}{isSpecialCert(x.cert) && days != null && days < 30 && <Tag c="red">{days < 0 ? '已过期' : '30 天内到期'}</Tag>}</span> } },
          { k: 'entryYear', t: '入职年份', w: 88, num: true, r: x => <span style={NUM_STYLE}>{x.entryYear ?? '--'}</span> },
          { k: 'status', t: '状态', w: 76, r: x => <Tag c={x.status === '在岗' ? 'green' : 'gray'}>{x.status || '--'}</Tag> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {sel && <Drawer title={`${sel.name}（${sel.code}）`} width={560} onClose={() => setQs({ id: '' })}
      footer={sel.cert && <Btn onClick={() => go(`/biz/assess/certs?plantId=${sel.plantId}&kw=${encodeURIComponent(sel.code || sel.name)}`)}>证书复审换证 ›</Btn>}>
      <dl className="biz-desc">
        <div><dt>姓名</dt><dd><b>{sel.name}</b></dd></div><div><dt>工号</dt><dd>{sel.code}</dd></div>
        <div><dt>性别</dt><dd>{sel.gender || '--'}</dd></div><div><dt>年龄</dt><dd>{sel.age ?? '--'}</dd></div>
        <div><dt>厂站</dt><dd>{pn[sel.plantId] || '--'}</dd></div><div><dt>岗位</dt><dd>{sel.post || '--'}</dd></div>
        <div><dt>职称/职务</dt><dd>{sel.title || '--'}</dd></div><div><dt>班组</dt><dd>{sel.team || '--'}</dd></div>
        <div><dt>证书</dt><dd>{sel.cert || '--'}</dd></div><div><dt>证书有效期</dt><dd>{fmtD(sel.certExpire)}</dd></div>
        <div><dt>电话</dt><dd>{sel.phone || '--'}</dd></div><div><dt>入职年份</dt><dd>{sel.entryYear || '--'}</dd></div>
        <div><dt>状态</dt><dd>{sel.status || '--'}</dd></div>
      </dl>
    </Drawer>}
  </>
}

// ---------------------------------------------------------------- 班组排班与应急救援队伍
const shiftColor = v => !v ? 'gray' : /休/.test(v) ? 'gray' : /夜/.test(v) ? 'purple' : /中/.test(v) ? 'orange' : 'blue'
const addDays = (d, n) => { const t = new Date(d + 'T00:00:00'); t.setDate(t.getDate() + n); const p = x => String(x).padStart(2, '0'); return `${t.getFullYear()}-${p(t.getMonth() + 1)}-${p(t.getDate())}` }
const dutyColor = { 待命: 'green', 值守中: 'blue', 出动中: 'red', 休整: 'gray' }
const teamSpecialties = ['综合抢险', '防汛排涝', '管网抢修', '水质应急', '危化处置', '供电保障']
const teamStatuses = ['待命', '值守中', '出动中', '休整']
const equipStatuses = ['完好', '备勤', '检修', '已出动']

export function Shifts() {
  const ps = usePlants()
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'teams' ? 'teams' : 'roster'
  const plantId = qs('plantId'), start = qs('start')
  useEffect(() => { if (tab === 'roster' && !plantId && ps.length) setQs({ plantId: String(ps[0].id) }) }, [tab, plantId, ps])
  const st = useLoad(() => tab === 'roster' && plantId ? biz.get('/assess/staff/roster', { plantId, start }) : Promise.resolve(null), [tab, plantId, start])
  const d = st.data
  const cur = d?.start || start || today()
  const shiftTime = d?.shiftTime && typeof d.shiftTime === 'object' ? Object.entries(d.shiftTime) : []
  const teamDutyRows = useMemo(() => (d?.teams || []).map(t => {
    const members = t.members || []
    const total = members.length
    const onDuty = members.filter(m => !m.status || m.status === '在岗').length
    const rate = total > 0 ? Number((onDuty * 100 / total).toFixed(1)) : 0
    return { team: t.team, leader: t.leader || '--', total, onDuty, rate }
  }).sort((a, b) => b.rate - a.rate || b.total - a.total), [d])
  const totalRoster = teamDutyRows.reduce((a, x) => a + x.total, 0)
  const totalOnDuty = teamDutyRows.reduce((a, x) => a + x.onDuty, 0)
  const overallDutyRate = totalRoster > 0 ? Number((totalOnDuty * 100 / totalRoster).toFixed(1)) : null
  const dutyRankChart = useMemo(() => rankBarOpt(teamDutyRows.map(x => ({
    label: x.team,
    value: x.rate,
    color: x.rate >= 90 ? '#10b981' : x.rate >= 75 ? '#f59e0b' : '#ef4444',
  })), { unit: '%', target: 90, maxVal: 100 }), [teamDutyRows])
  return <>
    <Tabs value={tab} onChange={k => setQs({ tab: k === 'roster' ? '' : k, teamId: '' })} items={[
      { k: 'roster', n: '日常倒班表' },
      { k: 'teams', n: '应急救援队伍与值守力量' },
    ]} />
    {tab === 'teams' ? <EmergencyTeams /> : <>
      {d?.rule && <div className="biz-alert">{d.rule}</div>}
      {d && teamDutyRows.length > 0 && <div className="biz-stats">
        <Stat k="运行班组" v={teamDutyRows.length} unit="个" icon="layers" tone="blue" />
        <Stat k="班组编组人数" v={totalRoster} unit="人" icon="users" tone="aqua" />
        <Stat k="在岗人员" v={totalOnDuty} unit="人" icon="checkCircle" tone="green" color="#047857" />
        <Stat k="班组综合在岗率" v={overallDutyRate == null ? '--' : fmtN(overallDutyRate, 1)} unit={overallDutyRate == null ? '' : '%'} icon="chart" tone={overallDutyRate >= 90 ? 'green' : 'orange'} color={rateColor(overallDutyRate)} sub="在岗人数 ÷ 编组总人数" />
      </div>}
      <Card flush title="班组排班（周视图）" ext={<>
        <PlantSelect value={plantId} all={false} onChange={v => setQs({ plantId: v })} />
        <Btn sm onClick={() => setQs({ start: addDays(cur, -7) })}>‹ 上一周</Btn>
        <Btn sm onClick={() => setQs({ start: '' })}>本周</Btn>
        <Btn sm onClick={() => setQs({ start: addDays(cur, 7) })}>下一周 ›</Btn>
      </>}>
        {!plantId ? <div className="biz-empty">请选择厂站</div> : !d ? <Loading st={st} /> : !d.teams?.length ? <div className="biz-empty">该厂站暂无班组人员</div> :
          <div className="biz-table-wrap"><table className="biz-table">
            <thead><tr><th style={{ width: 90 }}>班组</th><th style={{ width: 90 }}>班长</th><th className="biz-num" style={{ width: 72, textAlign: 'right' }}>在岗/人数</th>
              {d.days.map(x => <th key={x.date} style={x.today ? { color: '#1677ff' } : undefined}>{x.label || x.date.slice(5)}<div className="biz-muted">{x.week}{x.today ? ' · 今天' : ''}</div></th>)}</tr></thead>
            <tbody>{d.teams.map(t => {
              const ms = t.members || [], on = ms.filter(m => !m.status || m.status === '在岗').length
              return <tr key={t.team}>
                <td><b>{t.team}</b></td><td>{t.leader || '--'}</td>
                <td className="biz-num" style={NUM_STYLE} title={ms.map(m => `${m.name}（${m.post || m.title || ''}）`).join('、')}><span style={{ color: on === ms.length ? '#047857' : '#d97706' }}>{on}</span>/{ms.length}</td>
                {(t.shifts || []).map((v, i) => <td key={i} style={d.days[i]?.today ? { background: '#f0f7ff' } : undefined}><Tag c={shiftColor(v)}>{v || '--'}</Tag></td>)}
              </tr>
            })}</tbody>
          </table></div>}
      </Card>
      {d && <div className="biz-grid2">
        <Card title="班组在岗率排名" sub="虚线为 90% 在岗达标线">
          {dutyRankChart ? <div className="biz-chart" style={{ height: Math.max(180, teamDutyRows.length * 34 + 40) }}><Chart option={dutyRankChart} /></div> : <div className="biz-empty">暂无排班数据</div>}
        </Card>
        <Card title="班次时间与班组成员">
          {shiftTime.length ? <dl className="biz-desc">{shiftTime.map(([k, v]) => <div key={k}><dt>{k}</dt><dd style={NUM_STYLE}>{String(v)}</dd></div>)}</dl>
            : <div className="biz-muted">{typeof d.shiftTime === 'string' ? d.shiftTime : '--'}</div>}
          {d.dayShift && <div className="biz-muted" style={{ marginBottom: 10 }}>今日当班：{typeof d.dayShift === 'object' ? Object.entries(d.dayShift).map(([k, v]) => `${k} ${v}`).join('，') : String(d.dayShift)}</div>}
          {(d.teams || []).map(t => <div key={t.team} style={{ marginBottom: 6 }}><b>{t.team}</b>{t.leader ? `（班长 ${t.leader}）` : ''}：
            <span className="biz-muted">{(t.members || []).map(m => `${m.name}${m.status && m.status !== '在岗' ? `[${m.status}]` : ''}`).join('、') || '--'}</span></div>)}
        </Card>
      </div>}
    </>}
  </>
}

function EmergencyTeams() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), specialty = qs('specialty'), dutyStatus = qs('dutyStatus'), kw = qs('kw'), teamId = qs('teamId')
  const st = useLoad(() => biz.get('/assess/emergency-teams', { plantId, specialty, dutyStatus, kw }), [plantId, specialty, dutyStatus, kw])
  const [edit, setEdit] = useState(null)
  const [dutyDlg, setDutyDlg] = useState(null)
  const [run, busy] = useAct()
  const canEdit = can('assess.team.edit')
  const d = st.data, stats = d?.stats || {}
  const sel = (d?.list || []).find(x => String(x.id) === teamId)

  const deleteTeam = (team) => {
    if (!window.confirm(`确认删除应急队伍「${team.name}（${team.code}）」？`)) return
    run(() => http.delete(`/biz/assess/emergency-teams/${team.id}`), '应急队伍已删除').then(r => { if (r) { setQs({ teamId: '' }); st.reload() } })
  }

  return <>
    {d && <div className="biz-stats">
      <Stat k="应急队伍" v={stats.total || 0} unit="支" onClick={() => setQs({ dutyStatus: '' })} />
      <Stat k="值守中" v={stats.onDuty || 0} unit="支" color="#1677ff" onClick={() => setQs({ dutyStatus: dutyStatus === '值守中' ? '' : '值守中' })} />
      <Stat k="待命备勤" v={stats.standby || 0} unit="支" color="#16a34a" onClick={() => setQs({ dutyStatus: dutyStatus === '待命' ? '' : '待命' })} />
      <Stat k="出动中" v={stats.dispatched || 0} unit="支" color={stats.dispatched ? '#dc2626' : undefined} onClick={() => setQs({ dutyStatus: dutyStatus === '出动中' ? '' : '出动中' })} />
      <Stat k="编组队员" v={stats.members || 0} unit="人" />
      <Stat k="装备清单" v={stats.equips || 0} unit="项" />
    </div>}
    <Card flush title="应急抢险分队与值守力量" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v, teamId: '' })} />
      <Select value={specialty} onChange={v => setQs({ specialty: v })} all="全部专业方向" options={d?.specialties || teamSpecialties} />
      <Select value={dutyStatus} onChange={v => setQs({ dutyStatus: v })} all="全部值守状态" options={d?.statuses || teamStatuses} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="队伍/队长/电话/驻地" />
      {canEdit && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增应急队伍</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} selected={Number(teamId)} onRow={t => setQs({ teamId: t.id })} empty="暂无应急救援队伍" columns={[
        { k: 'code', t: '编号' },
        { k: 'name', t: '队伍名称' },
        { k: 'specialty', t: '专业方向', r: t => <Tag c="blue">{t.specialty}</Tag> },
        { k: 'plantName', t: '所属厂站' },
        { k: 'leader', t: '队长 / 电话', r: t => <>{t.leader} <span className="biz-muted">{t.leaderPhone || ''}</span></> },
        { k: 'dutyPhone', t: '24h 值守电话', r: t => t.dutyPhone || '--' },
        { k: 'shiftWindow', t: '值守时段', r: t => t.shiftWindow || '--' },
        { k: 'assemblyMinutes', t: '集结响应', w: 96, num: true, r: t => { const m = t.assemblyMinutes || 20; return <span style={{ color: m <= 20 ? '#047857' : m <= 30 ? '#d97706' : '#dc2626', fontWeight: 600 }}>{m} 分钟</span> } },
        { k: 'cnt', t: '队员 / 装备', w: 112, num: true, r: t => `${t.memberCount || 0} 人 / ${t.equipCount || 0} 项` },
        { k: 'dutyStatus', t: '值守状态', r: t => <Tag c={dutyColor[t.dutyStatus] || 'gray'}>{t.dutyStatus}</Tag> },
        { k: 'op', t: '操作', r: t => <span style={{ display: 'flex', gap: 4 }} onClick={e => e.stopPropagation()}>
          <Btn sm kind="link" onClick={() => setQs({ teamId: t.id })}>详情</Btn>
          {canEdit && <>
            <Btn sm kind="link" onClick={() => setDutyDlg(t)}>值守调度</Btn>
            <Btn sm kind="link" onClick={() => setEdit(t)}>编辑</Btn>
          </>}
        </span> },
      ]} />}
    </Card>
    {d && <Card flush title="应急通讯录速查">
      <Table rows={d.list} empty="暂无通讯录" columns={[
        { k: 'name', t: '救援分队' }, { k: 'plantName', t: '厂站' }, { k: 'specialty', t: '专业方向' },
        { k: 'leader', t: '队长' }, { k: 'leaderPhone', t: '队长手机', r: t => t.leaderPhone || '--' },
        { k: 'dutyPhone', t: '值班室 24h 电话', r: t => t.dutyPhone || '--' },
        { k: 'baseLocation', t: '集结驻地', r: t => t.baseLocation || '--' },
        { k: 'dutyStatus', t: '当前状态', r: t => <Tag c={dutyColor[t.dutyStatus] || 'gray'}>{t.dutyStatus}</Tag> },
      ]} />
    </Card>}
    {sel && <TeamDrawer team={sel} canEdit={canEdit} busy={busy} onClose={() => setQs({ teamId: '' })}
      onEdit={() => setEdit(sel)} onDuty={() => setDutyDlg(sel)} onDelete={() => deleteTeam(sel)} />}
    {edit && <TeamEditModal team={edit} plantId={plantId} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
    {dutyDlg && <TeamDutyModal team={dutyDlg} onClose={() => setDutyDlg(null)} onDone={() => { setDutyDlg(null); st.reload() }} />}
  </>
}

function TeamDrawer({ team, canEdit, busy, onClose, onEdit, onDuty, onDelete }) {
  return <Drawer title={`${team.name}（${team.code}）`} width={740} onClose={onClose} footer={canEdit && <>
    <Btn kind="danger" disabled={busy} onClick={onDelete}>删除</Btn>
    <Btn onClick={onDuty}>切换值守状态</Btn>
    <Btn kind="pri" onClick={onEdit}>编辑编组与装备</Btn>
  </>}>
    <dl className="biz-desc">
      <div><dt>值守状态</dt><dd><Tag c={dutyColor[team.dutyStatus] || 'gray'}>{team.dutyStatus}</Tag></dd></div>
      <div><dt>专业方向</dt><dd>{team.specialty}</dd></div>
      <div><dt>所属厂站</dt><dd>{team.plantName}</dd></div>
      <div><dt>集结响应</dt><dd>{team.assemblyMinutes} 分钟内到位</dd></div>
      <div><dt>队长</dt><dd>{team.leader}（{team.leaderPhone || '--'}）</dd></div>
      <div><dt>24h 值守电话</dt><dd>{team.dutyPhone || '--'}</dd></div>
      <div><dt>值守时段</dt><dd>{team.shiftWindow || '--'}</dd></div>
      <div><dt>集结驻地</dt><dd>{team.baseLocation || '--'}</dd></div>
      <div className="biz-full"><dt>备注说明</dt><dd>{team.remark || '--'}</dd></div>
    </dl>
    <h4 style={{ margin: '16px 0 8px' }}>抢险队员编组（{team.members?.length || 0} 人）</h4>
    {!team.members?.length ? <div className="biz-muted">尚未编组队员</div> :
      <Table rowKey="name" rows={team.members} columns={[
        { k: 'name', t: '姓名' }, { k: 'role', t: '队内分工' }, { k: 'post', t: '岗位' },
        { k: 'cert', t: '资质证书', r: m => m.cert || '--' }, { k: 'phone', t: '联系电话', r: m => m.phone || '--' },
      ]} />}
    <h4 style={{ margin: '16px 0 8px' }}>应急装备编组（{team.equipment?.length || 0} 项）</h4>
    {!team.equipment?.length ? <div className="biz-muted">尚未配置应急装备</div> :
      <Table rowKey="name" rows={team.equipment} columns={[
        { k: 'name', t: '装备名称' }, { k: 'spec', t: '规格型号' },
        { k: 'qty', t: '数量', num: true, r: e => `${fmtN(e.qty, 0)} ${e.unit}` },
        { k: 'status', t: '状态', r: e => <Tag c={e.status === '完好' || e.status === '备勤' ? 'green' : e.status === '已出动' ? 'red' : 'orange'}>{e.status}</Tag> },
      ]} />}
  </Drawer>
}

function TeamDutyModal({ team, onClose, onDone }) {
  const [f, setF] = useState({ dutyStatus: team.dutyStatus || '待命', shiftWindow: team.shiftWindow || '', remark: team.remark || '' })
  const [run, busy] = useAct()
  const submit = () => run(() => biz.post(`/assess/emergency-teams/${team.id}/duty`, f), `已切换为「${f.dutyStatus}」`).then(r => r && onDone())
  return <Modal title={`值守调度：${team.name}`} width={480} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>确认更新</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="当前值守状态" req><Select value={f.dutyStatus} onChange={v => setF(x => ({ ...x, dutyStatus: v }))} options={teamStatuses} /></Field>
      <Field label="值守时段"><Input value={f.shiftWindow} onChange={v => setF(x => ({ ...x, shiftWindow: v }))} placeholder="如：24小时应急值守" /></Field>
      <Field label="调度备注"><Area rows={2} value={f.remark} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field>
    </div>
  </Modal>
}

function TeamEditModal({ team, plantId, onClose, onDone }) {
  const plants = usePlants()
  const isCreate = !team.id
  const [f, setF] = useState({
    plantId: team.plantId ? String(team.plantId) : (plantId || ''),
    code: team.code || '',
    name: team.name || '',
    specialty: team.specialty || teamSpecialties[0],
    leader: team.leader || '',
    leaderPhone: team.leaderPhone || '',
    dutyPhone: team.dutyPhone || '',
    dutyStatus: team.dutyStatus || '待命',
    shiftWindow: team.shiftWindow || '24小时应急值守',
    baseLocation: team.baseLocation || '',
    assemblyMinutes: String(team.assemblyMinutes ?? 20),
    remark: team.remark || '',
  })
  const [members, setMembers] = useState(() => team.members?.length ? team.members : [])
  const [equipment, setEquipment] = useState(() => team.equipment?.length ? team.equipment : [])
  const [pickStaffId, setPickStaffId] = useState('')
  const staffSt = useLoad(() => f.plantId ? biz.get('/assess/emergency-team-staff', { plantId: f.plantId }) : Promise.resolve([]), [f.plantId])
  const staffList = staffSt.data || []
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })

  const addStaffMember = (sid) => {
    setPickStaffId('')
    const s = staffList.find(x => String(x.id) === sid)
    if (!s || members.some(m => m.name === s.name)) return
    setMembers(l => [...l, { staffId: s.id, name: s.name, role: members.length === 0 ? '队长' : '队员', post: s.post || '', phone: s.phone || '', cert: s.cert || '' }])
    if (!f.leader) setF(x => ({ ...x, leader: s.name, leaderPhone: x.leaderPhone || s.phone || '' }))
  }
  const setM = (i, patch) => setMembers(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const setE = (i, patch) => setEquipment(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))

  const submit = () => {
    if (!f.plantId) return window.alert('请选择厂站')
    if (!f.name.trim() || !f.leader.trim()) return window.alert('队伍名称与队长必填')
    const mins = Number(f.assemblyMinutes || 20)
    if (isNaN(mins) || mins < 1 || mins > 240) return window.alert('集结响应时间须在 1~240 分钟之间')
    const body = {
      ...f,
      plantId: Number(f.plantId),
      assemblyMinutes: mins,
      members: members.filter(m => m.name.trim()),
      equipment: equipment.filter(e => e.name.trim()).map(e => ({ ...e, qty: Number(e.qty || 1) })),
    }
    run(() => isCreate ? biz.post('/assess/emergency-teams', body) : biz.put(`/assess/emergency-teams/${team.id}`, body), '应急队伍已保存').then(r => r && onDone())
  }

  return <Modal title={isCreate ? '新增应急救援队伍' : `编辑应急队伍：${team.name}`} width={860} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存队伍</Btn></>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} disabled={!isCreate} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="队伍编号" hint="留空自动生成"><Input {...b('code')} disabled={!isCreate} /></Field>
      <Field label="队伍名称" req><Input {...b('name')} placeholder="如：供水应急抢修突击队" /></Field>
      <Field label="专业方向"><Select {...b('specialty')} options={teamSpecialties} /></Field>
      <Field label="队长" req><Input {...b('leader')} /></Field>
      <Field label="队长电话"><Input {...b('leaderPhone')} /></Field>
      <Field label="24h 值守电话"><Input {...b('dutyPhone')} /></Field>
      <Field label="值守状态"><Select {...b('dutyStatus')} options={teamStatuses} /></Field>
      <Field label="值守时段"><Input {...b('shiftWindow')} /></Field>
      <Field label="集结响应（分钟）"><Input type="number" min="1" max="240" {...b('assemblyMinutes')} /></Field>
      <Field label="集结驻地" full><Input {...b('baseLocation')} /></Field>
      <Field label="备注" full><Input {...b('remark')} /></Field>
    </div>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', margin: '14px 0 8px' }}>
      <h4 style={{ margin: 0 }}>队员编组（{members.length} 人）</h4>
      <div style={{ display: 'flex', gap: 8 }}>
        <Select value={pickStaffId} onChange={addStaffMember} all="从人员名册快选添加…" style={{ width: 220 }}
          options={staffList.map(s => ({ v: String(s.id), n: `${s.name}（${s.post}${s.cert ? ' · ' + s.cert : ''}）` }))} />
        <Btn sm onClick={() => setMembers(l => [...l, { staffId: 0, name: '', role: '队员', post: '', phone: '', cert: '' }])}>+ 手动添加</Btn>
      </div>
    </div>
    <Table rowKey="i" rows={members.map((x, i) => ({ ...x, i }))} empty="暂未添加队员" columns={[
      { k: 'name', t: '姓名', r: x => <Input value={x.name} onChange={v => setM(x.i, { name: v })} /> },
      { k: 'role', t: '队内分工', r: x => <Input value={x.role} onChange={v => setM(x.i, { role: v })} placeholder="队长/安全员/队员" /> },
      { k: 'post', t: '岗位', r: x => <Input value={x.post} onChange={v => setM(x.i, { post: v })} /> },
      { k: 'phone', t: '电话', r: x => <Input value={x.phone} onChange={v => setM(x.i, { phone: v })} /> },
      { k: 'cert', t: '资质', r: x => <Input value={x.cert} onChange={v => setM(x.i, { cert: v })} /> },
      { k: 'op', t: '', r: x => <Btn sm kind="link" onClick={() => setMembers(l => l.filter((_, j) => j !== x.i))}>移除</Btn> },
    ]} />
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', margin: '14px 0 8px' }}>
      <h4 style={{ margin: 0 }}>装备编组（{equipment.length} 项）</h4>
      <Btn sm onClick={() => setEquipment(l => [...l, { name: '', spec: '', qty: 1, unit: '台', status: '完好' }])}>+ 添加装备</Btn>
    </div>
    <Table rowKey="i" rows={equipment.map((x, i) => ({ ...x, i }))} empty="暂未配置装备" columns={[
      { k: 'name', t: '装备名称', r: x => <Input value={x.name} onChange={v => setE(x.i, { name: v })} /> },
      { k: 'spec', t: '规格型号', r: x => <Input value={x.spec} onChange={v => setE(x.i, { spec: v })} /> },
      { k: 'qty', t: '数量', w: 90, r: x => <Input type="number" min="1" value={x.qty} onChange={v => setE(x.i, { qty: v })} /> },
      { k: 'unit', t: '单位', w: 80, r: x => <Input value={x.unit} onChange={v => setE(x.i, { unit: v })} /> },
      { k: 'status', t: '状态', w: 110, r: x => <Select value={x.status} onChange={v => setE(x.i, { status: v })} options={equipStatuses} /> },
      { k: 'op', t: '', r: x => <Btn sm kind="link" onClick={() => setEquipment(l => l.filter((_, j) => j !== x.i))}>移除</Btn> },
    ]} />
  </Modal>
}

// ---------------------------------------------------------------- 证书管理
export function Certs() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), state = qs('state') || 'all', post = qs('post'), kw = qs('kw'), kind = qs('kind')
  const st = useLoad(() => biz.get('/assess/staff/certs', { plantId, post, keyword: kw }), [plantId, post, kw])
  const [renew, setRenew] = useState(null)
  const d = st.data, ss = d?.stats || {}
  const records = (d?.list || []).filter(x => !kind || kind !== 'special' || isSpecialCert(x.cert))
  const soon30 = records.filter(x => x.state === 'expiring' && x.daysLeft < 30)
  const expired = records.filter(x => x.state === 'expired')
  const shown = state === 'soon30' ? soon30 : state === 'expired' ? expired : state === 'expiring' ? records.filter(x => x.state === 'expiring') : state === 'valid' ? records.filter(x => x.state === 'valid') : records
  const toggle = k => setQs({ state: state === k ? '' : k })
  const certRankOpt = useMemo(() => {
    if (!records.length) return null
    const byTeam = new Map()
    records.forEach(x => {
      const k = x.team || '未分班组'
      const cur = byTeam.get(k) || { team: k, total: 0, expired: 0 }
      cur.total += 1
      if (x.state === 'expired') cur.expired += 1
      byTeam.set(k, cur)
    })
    const rows = [...byTeam.values()].map(x => ({
      label: x.team,
      value: Number(((x.total - x.expired) * 100 / x.total).toFixed(1)),
      color: x.expired > 0 ? '#ef4444' : '#10b981',
    })).sort((a, b) => b.value - a.value)
    return rankBarOpt(rows, { unit: '%', target: 100, maxVal: 100 })
  }, [records])
  return <>
    {d && <div className="biz-stats">
      <Stat k="持证人员" v={records.length} unit="人" icon="users" tone="blue" onClick={() => setQs({ state: '' })} />
      <Stat k={kind === 'special' ? '特种证已过期' : '已过期'} v={kind === 'special' ? expired.length : ss.expired} unit="人" icon="xCircle" tone={(kind === 'special' ? expired.length : ss.expired) ? 'red' : 'green'} color={(kind === 'special' ? expired.length : ss.expired) ? '#dc2626' : '#16a34a'} onClick={() => setQs({ state: 'expired' })} />
      <Stat k={kind === 'special' ? '特种证 30 天内到期' : '30 天内到期'} v={soon30.length} unit="人" icon="alert" tone={soon30.length ? 'red' : 'green'} color={soon30.length ? '#dc2626' : '#16a34a'} onClick={() => setQs({ state: 'soon30' })} />
      <Stat k={`临期（${d.warnDays} 天内）`} v={kind === 'special' ? records.filter(x => x.state === 'expiring').length : ss.expiring} unit="人" icon="clock" tone="orange" color="#d97706" onClick={() => toggle('expiring')} />
      <Stat k="有效" v={kind === 'special' ? records.filter(x => x.state === 'valid').length : ss.valid} unit="人" icon="checkCircle" tone="green" color="#16a34a" onClick={() => toggle('valid')} />
    </div>}
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    {d?.byCert && Object.keys(d.byCert).length > 0 && <div className="biz-chips" style={{ marginBottom: 8 }}>
      {Object.entries(d.byCert).map(([k, n]) => <span key={k} className="biz-tag gray" style={NUM_STYLE}>{k} {n}</span>)}</div>}
    {certRankOpt && <Card title="各班组持证有效率排名" sub="含已过期证书扣减（100% 为全部在期达标）">
      <div className="biz-chart" style={{ height: Math.max(170, (new Set(records.map(x => x.team || '未分班组'))).size * 32 + 38) }}><Chart option={certRankOpt} /></div>
    </Card>}
    <Card flush title="证书台账" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <Select value={kind} onChange={v => setQs({ kind: v })} all="全部证书类型" options={[{ v: 'special', n: '特种作业证' }]} />
      <Select value={state === 'all' ? '' : state} onChange={v => setQs({ state: v })} all="全部状态" options={[{ v: 'expired', n: '已过期' }, { v: 'soon30', n: '30 天内到期' }, { v: 'expiring', n: '60 天内到期' }, { v: 'valid', n: '有效' }]} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="姓名/工号/证书" />
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={shown} empty="暂无持证人员" rowClass={x => (x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30)) && 'biz-row-over'} columns={[
        { k: 'code', t: '工号', w: 95, r: x => <span style={NUM_STYLE}>{x.code}</span> },
        { k: 'name', t: '姓名', w: 90 }, { k: 'plantName', t: '厂站', w: 130 }, { k: 'post', t: '岗位', w: 80 }, { k: 'team', t: '班组', w: 80, r: x => x.team || '--' },
        { k: 'cert', t: '证书', w: 160, r: x => <>{x.cert}{isSpecialCert(x.cert) && <Tag c="blue">特种作业</Tag>}</> },
        { k: 'certExpire', t: '有效期至', w: 115, r: x => <span style={NUM_STYLE} className={x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30) ? 'biz-over' : undefined}>{fmtD(x.certExpire)}</span> },
        { k: 'state', t: '状态', w: 120, r: x => x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30) ? <Tag c="red">{x.state === 'expired' ? `已过期 ${-x.daysLeft} 天` : `${x.daysLeft} 天内到期`}</Tag> : <CertTag st={x.state} d={x.daysLeft} /> },
        { k: 'op', t: '操作', w: 100, r: x => can('assess.staff.edit') && <Btn sm kind="link" onClick={() => setRenew(x)}>复审换证</Btn> },
      ]} />}
    </Card>
    {renew && <CertRenew s={renew} onClose={() => setRenew(null)} onDone={() => { setRenew(null); st.reload() }} />}
  </>
}

function CertRenew({ s, onClose, onDone }) {
  const [f, setF] = useState({ cert: s.cert || '', expire: '' })
  const [run, busy] = useAct()
  const submit = () => {
    if (!f.cert.trim()) return window.alert('请填写证书名称')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(f.expire) || f.expire <= today()) return window.alert('新有效期须为今天之后的日期')
    run(() => biz.post(`/assess/staff/${s.id}/cert`, { cert: f.cert.trim(), expire: f.expire }), '换证已登记').then(r => r && onDone())
  }
  return <Modal title={`复审换证：${s.name}（${s.code}）`} width={460} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>登记</Btn></>}>
    <div className="biz-alert">原证书 {s.cert || '--'}，有效期至 {fmtD(s.certExpire)}</div>
    <div className="biz-form biz-one">
      <Field label="证书名称" req><Input value={f.cert} maxLength={64} onChange={v => setF(x => ({ ...x, cert: v }))} /></Field>
      <Field label="新有效期至" req hint="今天之后、10 年以内"><Input type="date" min={addDays(today(), 1)} value={f.expire} onChange={v => setF(x => ({ ...x, expire: v }))} /></Field>
    </div>
  </Modal>
}
