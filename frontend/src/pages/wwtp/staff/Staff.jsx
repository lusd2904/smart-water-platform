import React, { useEffect, useMemo, useState } from 'react'
import { DataTable, Pager, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudTag, HudDropdown, HudDeepLink, Icon } from '../../../components/hud'
import { usePlants, NoPlant } from '../shared/common'
import { HudPlantPicker, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import { w2api, dfmt } from '../control/api'
import '../shared/wwtp.css'
import './staff.css'

// 人员档案 /wwtp/staff（E 范式，驾驶舱只读）：岗位构成、班组周排班（四班三运转）、证书临期提醒、年龄结构、人员列表（手机号脱敏）、班组 / 各厂对比
// 档案维护、排班调整、证书更新在业务系统（人员考核）办理
const POSTS = ['厂长', '工艺', '中控', '设备', '化验', '安全']
const TEAMS = ['甲班', '乙班', '丙班', '丁班', '常日班']
const SHIFT = { 早: ['#34d399', '早班'], 中: ['#fbbf24', '中班'], 夜: ['#38bdf8', '夜班'], 休: ['#64748b', '休'] }
const POST_C = { 厂长: 'red', 工艺: 'blue', 中控: 'green', 设备: 'orange', 化验: 'amber', 安全: 'red' }
const STAFF_ST_C = { 在岗: 'green', 休假: 'gray', 培训: 'blue', 出差: 'cyan', 离岗: 'amber' }
const PIE_C = ['#38bdf8', '#2dd4bf', '#34d399', '#fbbf24', '#fb923c', '#a78bfa', '#f87171']
const kv = (arr, k) => arr?.find(x => x.k === k)?.n || 0
const iso = d => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

export default function Staff() {
  const { plants, pid, plant, setPid } = usePlants()
  const [st, setSt] = useState(null)
  const [scope, setScope] = useState(null)
  const [ro, setRo] = useState(null)
  const [week, setWeek] = useState('')
  const [f, setF] = useState({ post: '', team: '', cert: '', keyword: '' })
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const size = 6

  useEffect(() => { w2api.staffStats({}).then(setScope).catch(() => setScope(null)) }, [])
  useEffect(() => { if (!pid) return; setSt(null); w2api.staffStats({ plantId: pid }).then(setSt).catch(() => setSt(null)) }, [pid])
  useEffect(() => {
    if (!pid) return
    setRo(null)
    w2api.roster({ plantId: pid, ...(week ? { start: week } : {}) }).then(setRo).catch(() => setRo({ teams: [], days: [] }))
  }, [pid, week])
  useEffect(() => {
    if (!pid) return
    setList(l => ({ ...l, list: null }))
    const p = { plantId: pid, page, size }
    Object.entries(f).forEach(([k, v]) => { if (v) p[k] = v })
    w2api.staff(p).then(setList).catch(() => setList({ list: [], total: 0 }))
  }, [pid, f, page])
  const setFilter = (k, v) => { setPage(1); setF(o => ({ ...o, [k]: v })) }
  const shiftWeek = n => {
    const base = ro?.start ? new Date(ro.start + 'T00:00:00') : new Date()
    base.setDate(base.getDate() + n * 7); setWeek(iso(base))
  }

  const axN = { color: '#7f9bb8', fontSize: 11 }
  const postOpt = useMemo(() => st?.byPost?.length ? {
    animation: false,
    color: PIE_C, tooltip: { trigger: 'item', confine: true, formatter: '{b}：{c}人（{d}%）' }, legend: { show: false },
    series: [{ type: 'pie', radius: ['38%', '56%'], center: ['50%', '52%'], avoidLabelOverlap: true, minShowLabelAngle: 0,
      label: { color: '#cbd5e1', fontSize: 11, formatter: '{b} {c}人' }, labelLine: { length: 6, length2: 6 },
      itemStyle: { borderColor: '#0a1830', borderWidth: 2 }, data: st.byPost.map(x => ({ name: x.k, value: x.n })) }],
  } : null, [st])
  const ageOpt = useMemo(() => st?.byAge?.length ? {
    animation: false,
    grid: { left: 12, right: 16, top: 36, bottom: 10, containLabel: true }, tooltip: { trigger: 'axis', confine: true, axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: st.byAge.map(x => x.k), axisLabel: { color: '#7f9bb8', interval: 0, hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '人', minInterval: 1, nameTextStyle: axN, max: v => Math.ceil((v.max || 1) * 1.18), axisLabel: { color: '#7f9bb8', margin: 8 } },
    series: [{ type: 'bar', barWidth: 26, data: st.byAge.map(x => x.n), label: { show: true, position: 'top', color: '#cbd5e1', fontFamily: 'var(--font-num)' },
      itemStyle: { borderRadius: [3, 3, 0, 0], color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#38bdf8' }, { offset: 1, color: 'rgba(56,189,248,.15)' }] } } }],
  } : null, [st])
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
  const now = Date.now()
  const opTeams = TEAMS.slice(0, 4).reduce((s, t) => s + kv(st?.byTeam, t), 0)
  const skel = <div className="hud-skel" style={{ flex: 1 }} />

  return <div className="ww-e st">
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
      {scope && <>
        <WwCap k="当前组织范围" v={`${scope.byPlant.length} 厂 / ${scope.total}`} unit="人" />
        <WwCap k="证书临期（60 天）" v={scope.certExpiring} unit="人" color="var(--hud-warn)" />
        <WwCap k="证书过期" v={scope.certExpired} unit="人" color={scope.certExpired ? 'var(--hud-danger)' : undefined} />
        <span className="t-muted st-note">手机号已脱敏 · 姓名为虚构演示数据</span></>}
    </>} right={<HudDeepLink inline to="/biz/assess/staff" params={{ plantId: pid }}>人员档案：去业务系统办理</HudDeepLink>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k={`${plant?.shortName || ''}在册人数`} icon="users" v={st?.total} n={0} unit="人" color="var(--hud-aqua)" sub={st ? `平均年龄 ${fmt(st.avgAge, 1)} 岁` : null} />
      <HudKpi k="在岗 / 休假·培训" icon="user" kind="dual" sv={[
        { k: '在岗', v: st ? kv(st.byStatus, '在岗') : null, n: 0, unit: '人', color: 'var(--hud-ok)' },
        { k: '休假 + 培训', v: st ? kv(st.byStatus, '休假') + kv(st.byStatus, '培训') : null, n: 0, unit: '人' },
      ]} />
      <HudKpi k="班组构成" icon="clock" kind="dual" sv={[
        { k: '运行班组（四班）', v: st ? opTeams : null, n: 0, unit: '人', color: 'var(--hud-primary)' },
        { k: '常日班', v: st ? kv(st.byTeam, '常日班') : null, n: 0, unit: '人', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="证书临期（≤60 天）" icon="calendar" v={st?.certExpiring} n={0} unit="人" color="var(--hud-warn)" sub="含 30 天内即将到期" />
      <HudKpi k="证书已过期" icon="alert" v={st?.certExpired} n={0} unit="人" color={st?.certExpired ? 'var(--hud-danger)' : 'var(--hud-ok)'} sub="需尽快复审换证" />
    </HudKpis>

    <HudPanel title="岗位构成" icon="chart">{!st ? skel : postOpt ? <HudChart option={postOpt} /> : <Empty text="暂无岗位数据" />}</HudPanel>

    <HudPanel title="班组周排班 · 四班三运转" icon="calendar" bodyStyle={{ padding: '8px 12px', display: 'flex', flexDirection: 'column' }} ext={<span className="ww-row">
      <button className="hud-btn ghost sm" onClick={() => shiftWeek(-1)}><Icon n="chevLeft" s={13} />上周</button>
      <button className="hud-btn ghost sm" onClick={() => setWeek('')}>本周</button>
      <button className="hud-btn ghost sm" onClick={() => shiftWeek(1)}>下周<Icon n="chevRight" s={13} /></button>
      <HudDeepLink inline to="/biz/assess/shifts" params={{ plantId: pid }}>调班</HudDeepLink></span>}>
      {!ro ? <Loading /> : !ro.teams.length ? <Empty text="暂无排班" /> : <>
        <div className="ww-scroll"><table className="st-roster"><thead><tr><th style={{ width: 150 }}>班组 / 值班长</th>{ro.days.map(d => <th key={d.date} className={d.today ? 'today' : ''}>{d.week}{d.today && <em className="st-today-pill">今日</em>}<small>{d.label}</small></th>)}</tr></thead>
          <tbody>{ro.teams.map(t => <tr key={t.team}>
            <td><b>{t.team}</b> <span className="t-muted">{t.leader} · {t.members.length}人</span></td>
            {t.shifts.map((s, i) => <td key={i} className={ro.days[i].today ? 'today' : ''}><span className={'sh' + (s === '休' ? ' rest' : '')} style={{ color: SHIFT[s]?.[0], borderColor: SHIFT[s]?.[0], background: (SHIFT[s]?.[0] || '#64748b') + '1a' }}>{SHIFT[s]?.[1] || s}</span></td>)}
          </tr>)}
            <tr><td><b>常日班</b> <span className="t-muted">{ro.dayShift}人</span></td>{ro.days.map((d, i) => <td key={i} className={d.today ? 'today' : ''}>
              <span className="t-muted num" style={{ fontSize: 12 }}>{['周六', '周日'].includes(d.week) ? '休' : '08:30–17:00'}</span></td>)}</tr>
          </tbody></table></div>
        <div className="st-legend">{Object.entries(ro.shiftTime || {}).map(([k, v]) => <span key={k}><i style={{ background: SHIFT[k]?.[0] }} />{SHIFT[k]?.[1] || k} <span className="num">{v}</span></span>)}
          <span className="t-muted" style={{ marginLeft: 'auto' }}>{ro.rule}</span></div>
      </>}
    </HudPanel>

    <HudPanel title="证书临期提醒" icon="calendar" bodyStyle={{ display: 'flex', flexDirection: 'column' }}
      ext={<span className="ww-row"><span>60 天内到期及已过期</span><HudDeepLink inline to="/biz/assess/certs" params={{ plantId: pid }}>证书管理</HudDeepLink></span>}>
      {!st ? <Loading /> : !st.expiringList?.length ? <Empty text="无临期证书" /> :
        <div className="ww-scroll st-cert">{st.expiringList.map(s => {
          const days = Math.ceil((new Date(s.certExpire).getTime() - now) / 86400000)
          return <div key={s.id} className="it">
            <div className="d num" style={{ color: days < 0 ? 'var(--hud-danger)' : days <= 30 ? 'var(--hud-orange)' : 'var(--hud-warn)' }}>{days < 0 ? '过期' : days}<small>{days < 0 ? `${-days}天` : '天'}</small></div>
            <div className="t"><div><b>{s.name}</b> <HudTag c={POST_C[s.post] || 'gray'}>{s.post}</HudTag> <span className="t-muted">{s.title}</span></div>
              <div className="c" title={s.cert}>{s.cert} · 到期 <span className="num">{dfmt(s.certExpire)}</span></div></div>
          </div>
        })}</div>}
    </HudPanel>

    <HudPanel title="年龄结构" icon="chart">{!st ? skel : ageOpt ? <HudChart option={ageOpt} /> : <Empty text="暂无年龄数据" />}</HudPanel>

    <HudPanel title="人员列表" icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8, padding: '8px 12px' }}>
      <div className="st-bar">
        <HudDropdown value={f.post} items={[{ k: '', t: '全部岗位' }, ...POSTS.map(p => ({ k: p, t: p }))]} onChange={k => setFilter('post', k)} />
        <HudDropdown value={f.team} items={[{ k: '', t: '全部班组' }, ...TEAMS.map(p => ({ k: p, t: p }))]} onChange={k => setFilter('team', k)} />
        <HudDropdown value={f.cert} items={[{ k: '', t: '全部证书状态' }, { k: 'expiring', t: '60 天内到期' }, { k: 'expired', t: '已过期' }]} onChange={k => setFilter('cert', k)} menuWidth={160} />
        <input className="st-ipt" style={{ width: 170, marginLeft: 'auto' }} placeholder="姓名 / 工号 / 证书" value={kw} onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="hud-btn sm" onClick={() => setFilter('keyword', kw.trim())}><Icon n="search" s={13} />查询</button>
      </div>
      <div className="ww-scroll">
        <DataTable rows={list.list} columns={[
          { k: 'code', t: '工号', w: 70, r: s => <span className="num">{s.code}</span> },
          { k: 'name', t: '姓名', w: 70, r: s => <b style={{ fontWeight: 400, color: '#f1f5f9' }}>{s.name}</b> },
          { k: 'gender', t: '性别/年龄', w: 72, r: s => <span>{s.gender} · <span className="num">{s.age}</span></span> },
          { k: 'post', t: '岗位', w: 60, r: s => <HudTag c={POST_C[s.post] || 'gray'}>{s.post}</HudTag> },
          { k: 'title', t: '职务', w: 90 },
          { k: 'team', t: '班组', w: 60 },
          { k: 'cert', t: '持证', r: s => <span title={s.cert}>{s.cert}</span> },
          { k: 'certExpire', t: '证书到期', w: 92, r: s => { const dd = (new Date(s.certExpire).getTime() - now) / 86400000; return <span className="num" style={{ color: dd < 0 ? 'var(--hud-danger)' : dd < 60 ? 'var(--hud-warn)' : undefined }}>{dfmt(s.certExpire)}</span> } },
          { k: 'phone', t: '手机', w: 104, r: s => <span className="num">{s.phone}</span> },
          { k: 'status', t: '状态', w: 68, r: s => <HudTag c={STAFF_ST_C[s.status] || 'gray'}>{s.status}</HudTag> },
        ]} />
        {list.list && !list.list.length && <Empty text="没有符合条件的人员" />}
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </HudPanel>

    {single ? <HudPanel title="班组人数" icon="users" ext={<span>四班运行 + 常日班</span>}>{!st ? skel : teamOpt ? <HudChart option={teamOpt} /> : <Empty text="暂无班组数据" />}</HudPanel>
      : <HudPanel title="各厂人员对比" icon="factory" ext={<span>黄色为当前厂</span>}>{!scope ? skel : plantOpt ? <HudChart option={plantOpt} /> : <Empty text="暂无数据" />}</HudPanel>}
  </div>
}
