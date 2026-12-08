import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Stat, Chart, DataTable, Pager, Tag, fmt } from '../../../components/ui'
import { usePlants, PlantPicker, NoPlant } from '../shared/common'
import { w2api, dfmt } from '../control/api'
import '../shared/wwtp.css'
import '../safety/safety.css'
import './staff.css'

// 人员档案 /wwtp/staff：岗位构成、班组周排班（四班三运转）、证书临期提醒、人员列表（手机号脱敏）
const POSTS = ['厂长', '工艺', '中控', '设备', '化验', '安全']
const TEAMS = ['甲班', '乙班', '丙班', '丁班', '常日班']
const SHIFT = { 早: ['#2ee6a6', '早班'], 中: ['#ffc53d', '中班'], 夜: ['#5b8ff9', '夜班'], 休: ['#466', '休'] }
const POST_C = { 厂长: 'red', 工艺: 'blue', 中控: 'green', 设备: 'orange', 化验: 'yellow', 安全: 'red' }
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

  const postOpt = useMemo(() => st && {
    tooltip: { trigger: 'item' }, legend: { show: false },
    series: [{ type: 'pie', radius: ['40%', '64%'], center: ['50%', '52%'], minShowLabelAngle: 0, label: { color: '#cfe8ff', formatter: '{b} {c}人', overflow: 'none' }, labelLine: { length: 8, length2: 6 },
      itemStyle: { borderColor: '#031533', borderWidth: 2 }, data: st.byPost.map(x => ({ name: x.k, value: x.n })) }],
  }, [st])
  const ageOpt = useMemo(() => st && {
    grid: { left: 40, right: 16, top: 24, bottom: 24 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: st.byAge.map(x => x.k) }, yAxis: { type: 'value', name: '人', minInterval: 1 },
    series: [{ type: 'bar', barWidth: 26, data: st.byAge.map(x => x.n), label: { show: true, position: 'top', color: '#cfe8ff' },
      itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#3ff2ff' }, { offset: 1, color: 'rgba(47,180,255,.15)' }] } } }],
  }, [st])
  const single = scope && scope.byPlant.length <= 1
  const teamOpt = useMemo(() => st && {
    grid: { left: 40, right: 16, top: 24, bottom: 24 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: st.byTeam.map(x => x.k) }, yAxis: { type: 'value', name: '人', minInterval: 1 },
    series: [{ type: 'bar', barWidth: 26, data: st.byTeam.map(x => ({ value: x.n, itemStyle: { color: x.k === '常日班' ? '#ffc53d' : '#2ee6a6' } })), label: { show: true, position: 'top', color: '#cfe8ff' } }],
  }, [st])
  const plantOpt = useMemo(() => scope && {
    grid: { left: 60, right: 30, top: 8, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', minInterval: 1 }, yAxis: { type: 'category', data: scope.byPlant.map(x => x.name).reverse() },
    series: [{ type: 'bar', barWidth: 12, label: { show: true, position: 'right', color: '#cfe8ff' },
      data: scope.byPlant.map(x => ({ value: x.n, itemStyle: { color: x.plantId === pid ? '#ffc53d' : '#2fb4ff' } })).reverse() }],
  }, [scope, pid])

  if (plants && !plants.length) return <NoPlant />
  const now = Date.now()
  const opTeams = TEAMS.slice(0, 4).reduce((s, t) => s + kv(st?.byTeam, t), 0)

  return <div className="grid st-page" style={{ gridTemplateColumns: '420px 1fr 440px', gridTemplateRows: '50px 96px 1fr 1fr' }}>
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">厂站</span><PlantPicker plants={plants} pid={pid} setPid={setPid} />
      {scope && <div className="ww-chips">
        <span className="ww-chip">当前组织范围<b className="num">{scope.byPlant.length}</b> 厂 / <b className="num">{scope.total}</b> 人</span>
        <span className="ww-chip">证书临期(60天)<b className="num" style={{ color: '#ffc53d' }}>{scope.certExpiring}</b></span>
        <span className="ww-chip">证书过期<b className="num" style={{ color: '#ff4d4f' }}>{scope.certExpired}</b></span>
        <span className="ww-chip">手机号已脱敏 · 姓名为虚构演示数据</span>
      </div>}
    </div>
    <div className="ww-kpis" style={{ gridColumn: '1/4', gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k={`${plant?.shortName || ''}在册人数`} v={st?.total} unit="人" color="#3ff2ff" />
      <Stat k="平均年龄" v={fmt(st?.avgAge, 1)} unit="岁" />
      <Stat k="在岗" v={st ? kv(st.byStatus, '在岗') : null} unit="人" color="#2ee6a6" />
      <Stat k="休假 / 培训" v={st ? `${kv(st.byStatus, '休假')} / ${kv(st.byStatus, '培训')}` : null} unit="人" />
      <Stat k="运行班组（四班）" v={st ? opTeams : null} unit="人" />
      <Stat k="常日班" v={st ? kv(st.byTeam, '常日班') : null} unit="人" />
      <Stat k="证书临期 ≤60天" v={st?.certExpiring} unit="人" color="#ffc53d" />
      <Stat k="证书已过期" v={st?.certExpired} unit="人" color="#ff4d4f" />
    </div>

    <Panel title="岗位构成"><Chart option={postOpt} /></Panel>

    <Panel title="班组周排班 · 四班三运转" ext={<>
      <button className="btn ghost sm" onClick={() => shiftWeek(-1)}>‹ 上周</button>
      <button className="btn ghost sm" onClick={() => setWeek('')}>本周</button>
      <button className="btn ghost sm" onClick={() => shiftWeek(1)}>下周 ›</button></>} bodyStyle={{ padding: '8px 12px', display: 'flex', flexDirection: 'column' }}>
      {!ro ? <div className="loading">加载中…</div> : !ro.teams.length ? <div className="empty">暂无排班</div> : <>
        <table className="st-roster"><thead><tr><th style={{ width: 150 }}>班组 / 值班长</th>{ro.days.map(d => <th key={d.date} className={d.today ? 'today' : ''}>{d.week}<small>{d.label}</small></th>)}</tr></thead>
          <tbody>{ro.teams.map(t => <tr key={t.team}>
            <td><b>{t.team}</b> <span className="muted">{t.leader} · {t.members.length}人</span></td>
            {t.shifts.map((s, i) => <td key={i} className={ro.days[i].today ? 'today' : ''}><span className="sh" style={{ color: SHIFT[s][0], borderColor: SHIFT[s][0] }}>{SHIFT[s][1]}</span></td>)}
          </tr>)}
            <tr><td><b>常日班</b> <span className="muted">{ro.dayShift}人</span></td>{ro.days.map((d, i) => <td key={i} className={d.today ? 'today' : ''}>
              <span className="muted" style={{ fontSize: 12 }}>{['周六', '周日'].includes(d.week) ? '休' : '08:30–17:00'}</span></td>)}</tr>
          </tbody></table>
        <div className="st-legend">{Object.entries(ro.shiftTime).map(([k, v]) => <span key={k}><i style={{ background: SHIFT[k][0] }} />{SHIFT[k][1]} {v}</span>)}
          <span className="muted" style={{ marginLeft: 'auto' }}>{ro.rule}</span></div>
      </>}
    </Panel>

    <Panel title="证书临期提醒" ext={<span>60 天内到期及已过期</span>}>
      {!st ? <div className="loading">加载中…</div> : !st.expiringList.length ? <div className="empty">无临期证书</div> :
        <div className="st-cert">{st.expiringList.map(s => {
          const days = Math.ceil((new Date(s.certExpire).getTime() - now) / 86400000)
          return <div key={s.id} className="it">
            <div className="d" style={{ color: days < 0 ? '#ff4d4f' : days <= 30 ? '#ff8a3d' : '#ffc53d' }}>{days < 0 ? '过期' : days}<small>{days < 0 ? `${-days}天` : '天'}</small></div>
            <div className="t"><div><b>{s.name}</b> <Tag c={POST_C[s.post]}>{s.post}</Tag> <span className="muted">{s.title}</span></div>
              <div className="c" title={s.cert}>{s.cert} · 到期 {dfmt(s.certExpire)}</div></div>
          </div>
        })}</div>}
    </Panel>

    <Panel title="年龄结构"><Chart option={ageOpt} /></Panel>

    <Panel title="人员列表" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '8px 12px' }}>
      <div className="toolbar">
        <select className="ipt" value={f.post} onChange={e => setFilter('post', e.target.value)}><option value="">全部岗位</option>{POSTS.map(p => <option key={p}>{p}</option>)}</select>
        <select className="ipt" value={f.team} onChange={e => setFilter('team', e.target.value)}><option value="">全部班组</option>{TEAMS.map(p => <option key={p}>{p}</option>)}</select>
        <select className="ipt" value={f.cert} onChange={e => setFilter('cert', e.target.value)}><option value="">全部证书状态</option><option value="expiring">60天内到期</option><option value="expired">已过期</option></select>
        <input className="ipt" style={{ width: 170, marginLeft: 'auto' }} placeholder="姓名 / 工号 / 证书" value={kw} onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="btn" onClick={() => setFilter('keyword', kw.trim())}>查询</button>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <DataTable rows={list.list} columns={[
          { k: 'code', t: '工号', w: 70, r: s => <span className="num">{s.code}</span> },
          { k: 'name', t: '姓名', w: 70, r: s => <b style={{ fontWeight: 400, color: '#fff' }}>{s.name}</b> },
          { k: 'gender', t: '性别/年龄', w: 72, r: s => <span>{s.gender} · <span className="num">{s.age}</span></span> },
          { k: 'post', t: '岗位', w: 56, r: s => <Tag c={POST_C[s.post]}>{s.post}</Tag> },
          { k: 'title', t: '职务', w: 90 },
          { k: 'team', t: '班组', w: 60 },
          { k: 'cert', t: '持证', r: s => <span title={s.cert}>{s.cert}</span> },
          { k: 'certExpire', t: '证书到期', w: 92, r: s => { const dd = (new Date(s.certExpire).getTime() - now) / 86400000; return <span className="num" style={{ color: dd < 0 ? '#ff4d4f' : dd < 60 ? '#ffc53d' : undefined }}>{dfmt(s.certExpire)}</span> } },
          { k: 'phone', t: '手机', w: 104, r: s => <span className="num">{s.phone}</span> },
          { k: 'status', t: '状态', w: 50, r: s => <Tag c={s.status === '在岗' ? 'green' : s.status === '休假' ? 'gray' : 'blue'}>{s.status}</Tag> },
        ]} />
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </Panel>

    {single ? <Panel title="班组人数" ext={<span>四班运行 + 常日班</span>}><Chart option={teamOpt} /></Panel>
      : <Panel title="各厂人员对比" ext={<span>黄色为当前厂</span>}><Chart option={plantOpt} /></Panel>}
  </div>
}
