// 公众服务免登录门户（/open/*，T19）：门户首页 + 科普、出水水质公开、开放日预约、投诉建议与进度查询
// 不套 ScreenFit，可滚动；接口走 ./api 的原生 fetch（不带 token）；编号查询必须同时提供手机号后 4 位
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Routes, Route, NavLink, Link, Navigate, useLocation } from 'react-router-dom'
import { Chart, fmt } from '../../components/ui'
import { Icon } from '../../components/hud'
import { oapi, useOpen, compressPhoto, PHONE_RE, NAME_RE, PHONE4_RE, codeRe, len, tsFmt, weekday } from './api'
import heroArt from './assets/open-hero.jpg'
import './open.css'
import { DrinkingWaterReport, ServiceNoticeBoard, OpenDayGuide, SnapPhotoFields } from './pro/PublicBoards'
import { OpenProgressQuery } from './pro/OpenProgressQuery'
import OpenCitizenServices from './pro/OpenCitizenServices'
import OpenCitizenPlus from './pro/OpenCitizenPlus'

// T23：私有 Logo（圆角渐变底 + 白色水滴）
const OpenLogo = () => <svg width="34" height="34" viewBox="0 0 36 36" fill="none" aria-hidden="true">
  <defs><linearGradient id="open-logo-g" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stopColor="#1677ff" /><stop offset="100%" stopColor="#10b981" /></linearGradient></defs>
  <rect width="36" height="36" rx="10" fill="url(#open-logo-g)" />
  <path d="M18 8C18 8 11 16 11 21a7 7 0 0 0 14 0C25 16 18 8 18 8Z" fill="#fff" opacity=".95" />
</svg>

const NAV = [['/open', '首页', true], ['/open/quality', '出水水质'], ['/open/visit', '开放日预约'], ['/open/complaint', '投诉建议'], ['/open/service', '便民互动']]
const FREQ = { hourly: '每小时', daily: '每日' }
const BOOK_C = { pending: 'orange', approved: 'green', rejected: 'red' }
const APPEAL_C = { accepted: 'blue', dispatched: 'orange', handled: 'green', visited: 'green' }
const SESS_N = { open: ['报名中', 'green'], closed: ['已截止报名', 'gray'], cancelled: ['场次已取消', 'red'] }

export default function OpenApp() {
  const ref = useRef()
  const loc = useLocation()
  const [a11y, setA11y] = useState(() => localStorage.getItem('sw_open_a11y') === '1')
  useEffect(() => { ref.current?.scrollTo(0, 0) }, [loc.pathname])
  useEffect(() => { const t = document.title; document.title = '公众服务'; return () => { document.title = t } }, [])
  const toggleA11y = () => setA11y(v => { const next = !v; localStorage.setItem('sw_open_a11y', next ? '1' : '0'); return next })
  return <div className={'open-app' + (a11y ? ' is-a11y' : '')} ref={ref}>
    <header className="open-top"><div className="open-top-in">
      <Link to="/open" className="open-logo"><OpenLogo /><span>苏水环境 · 城乡供排水公众服务</span></Link>
      <span className="open-sub-badge">供水水质、停水公告与排水便民服务平台</span>
      <nav className="open-nav">{NAV.map(([to, t, end]) => <NavLink key={to} to={to} end={!!end}>{t}</NavLink>)}</nav>
      <button className="open-a11y-toggle" type="button" aria-pressed={a11y} aria-label="切换长辈关怀与无障碍模式" onClick={toggleA11y}>{a11y ? '标准模式' : '长辈关怀 / 无障碍'}</button>
    </div></header>
    <main className="open-main">
      <Routes>
        <Route index element={<Home />} />
        <Route path="quality" element={<Quality />} />
        <Route path="visit" element={<Visit />} />
        <Route path="complaint" element={<Complaint />} />
        <Route path="service" element={<OpenCitizenPlus />} />
        <Route path="*" element={<Navigate to="/open" replace />} />
      </Routes>
    </main>
    <footer className="open-foot">
      本页面信息由各污水处理厂站依法对外公开，数据以最新发布为准<br />
      您提交的姓名、手机号仅用于本次业务办理；凭编号查询时须同时提供手机号后 4 位
    </footer>
  </div>
}

/* ---------- 通用件 ---------- */
const Tag = ({ c = 'gray', children }) => <span className={'open-tag ' + c}>{children}</span>
const KV = ({ k, children }) => <div className="open-kv"><span>{k}</span><span>{children ?? '--'}</span></div>
const FR = ({ label, req, full, hint, children }) => <div className={'open-fr' + (full ? ' full' : '')}>
  <label>{label}{req && <i>*</i>}</label>{children}{hint && <span className="h">{hint}</span>}</div>

function Load({ st, children, empty = '暂无数据' }) {
  if (st.loading && !st.data) return <div className="open-loading">加载中…</div>
  if (st.error) return <div className="open-empty">{st.error}</div>
  if (!st.data || (Array.isArray(st.data) && !st.data.length)) return <div className="open-empty">{empty}</div>
  return children(st.data)
}

function Dlg({ title, onClose, width, children }) {
  useEffect(() => {
    const f = e => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', f); return () => window.removeEventListener('keydown', f)
  }, [onClose])
  return <div className="open-mask" onClick={onClose}>
    <div className="open-dlg" style={width ? { maxWidth: width } : null} onClick={e => e.stopPropagation()}>
      <div className="open-dlg-h"><b title={title}>{title}</b><button aria-label="关闭" title="关闭" onClick={onClose}><Icon n="x" s={18} /></button></div>
      <div className="open-dlg-b">{children}</div>
    </div>
  </div>
}

// 浅色图表：覆盖 ui.jsx 中 baseOption / axisCommon 的深色默认值
const LAX = { axisLine: { lineStyle: { color: '#d6dde8' } }, axisTick: { show: false }, axisLabel: { color: '#6b7a8c' }, splitLine: { lineStyle: { color: '#eef1f5' } }, nameTextStyle: { color: '#8492a6' } }
const lightOpt = o => ({
  textStyle: { color: '#4a5b70' }, color: ['#1677ff', '#13c2c2'], grid: { left: 52, right: 28, top: 40, bottom: 28 },
  tooltip: { trigger: 'axis', backgroundColor: '#fff', borderColor: '#e6ebf2', textStyle: { color: '#1f2d3d' }, extraCssText: 'box-shadow:0 4px 14px rgba(0,0,0,.08)' },
  legend: { show: false }, ...o, xAxis: { ...LAX, ...o.xAxis }, yAxis: { ...LAX, ...o.yAxis },
})

// 编号 + 手机号后 4 位查询
function QueryBox({ prefix, init, fetcher, render, label }) {
  const [code, setCode] = useState(init || ''), [p4, setP4] = useState('')
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false), [res, setRes] = useState(null)
  useEffect(() => { if (init) { setCode(init); setRes(null); setErr('') } }, [init])
  const go = () => {
    const c = code.trim().toUpperCase()
    const msg = !codeRe(prefix).test(c) ? `${label}格式不正确（${prefix} 开头加 12 位数字）` : !PHONE4_RE.test(p4) ? '请输入手机号后 4 位数字' : ''
    if (msg) { setErr(msg); setRes(null); return }
    setBusy(true); setErr('')
    fetcher(c, p4).then(setRes).catch(e => { setErr(e.message); setRes(null) }).finally(() => setBusy(false))
  }
  const enter = e => { if (e.key === 'Enter') go() }
  return <div className="open-card">
    <div className="open-form">
      <FR label={label} req><input className="open-ipt open-num" maxLength={14} placeholder={`${prefix}000000000000`} value={code}
        onKeyDown={enter} onChange={e => setCode(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, ''))} /></FR>
      <FR label="手机号后 4 位" req><input className="open-ipt open-num" maxLength={4} inputMode="numeric" placeholder="提交时填写的手机号后 4 位" value={p4}
        onKeyDown={enter} onChange={e => setP4(e.target.value.replace(/\D/g, ''))} /></FR>
    </div>
    <div className="open-actions"><button className="open-btn" disabled={busy} onClick={go}>{busy ? '查询中…' : '查询'}</button>{err && <span className="open-err">{err}</span>}</div>
    {res && <div style={{ marginTop: 16 }}>{render(res)}</div>}
  </div>
}

/* ---------- 首页 ---------- */
function Home() {
  const ov = useOpen(() => oapi.overview(), [])
  const meta = useOpen(() => oapi.meta(), [])
  const [cat, setCat] = useState('')
  const sci = useOpen(() => oapi.science(cat), [cat])
  const [art, setArt] = useState(null)
  const q = useOpen(() => oapi.quality(), [])
  const d = ov.data, a = d?.appeal, o = d?.openday
  const cats = [['', '全部'], ...(meta.data?.scienceCats || []).map(c => [c, c])]
  const qPlants = q.data?.plants || []
  const ENTRY = [
    ['/open/quality', 'drop', '#1677ff', 'linear-gradient(135deg,#e0f2fe,#dbeafe)', '出水水质公开', '查看各厂站 COD、氨氮、总氮、总磷等出水指标及近 7 日趋势'],
    ['/open/visit', 'calendar', '#059669', 'linear-gradient(135deg,#d1fae5,#ccfbf1)', '开放日预约', `${o ? `当前 ${o.upcoming} 场开放报名，` : ''}走进污水处理厂，了解水的“重生”`],
    ['/open/complaint', 'shield', '#0891b2', 'linear-gradient(135deg,#e0f2fe,#cffafe)', '投诉建议', '反映冒溢、异味、噪声等问题，凭受理编号查询处置进度'],
  ]
  const APPEAL = a ? [['受理诉求', fmt(a.total, 0), '件'], ['已处置', fmt(a.handled, 0), '件'],
    ['按时处置率', a.onTimeRate ?? '--', '%', '#059669'], ['回访满意度', a.avgScore ? fmt(a.avgScore, 1) : '--', '分 / 5', '#1677ff']] : []
  return <>
    <section className="open-hero">
      <div className="open-hero-art" aria-hidden="true"><img src={heroArt} alt="" /></div>
      <h1>让每一滴水都清清楚楚</h1>
      <p>出水水质依法公开，开放日欢迎走进厂站，排水问题随时反映、全程可查。</p>
      <div className="open-hero-stats">
        <div><b className="open-num">{fmt(d?.plants, 0)}<small>座</small></b><span>运营污水处理厂站</span></div>
        <div><b className="open-num">{fmt(d?.capacity, 1)}<small>万m³/日</small></b><span>设计处理规模</span></div>
        <div><b className="open-num">{fmt(d?.publicPlants, 0)}<small>座</small></b><span>已公开出水水质</span></div>
        <div><b className="open-num">{fmt(o?.visitors, 0)}<small>人次</small></b><span>开放日累计参观</span></div>
      </div>
    </section>
    {ov.error && <div className="open-note warn" style={{ marginTop: 16 }}>{ov.error}</div>}

    <section className="open-sec open-grid open-g2 open-public-boards">
      <DrinkingWaterReport />
      <ServiceNoticeBoard />
    </section>
    <OpenProgressQuery />
    <OpenCitizenServices />

    <section className="open-sec open-grid open-g3">
      {ENTRY.map(([to, ic, c, bg, t, s]) => <Link key={to} to={to} className="open-card open-entry">
        <i style={{ background: bg, color: c }}><Icon n={ic} s={24} c={c} /></i>
        <div><b>{t}</b><span>{s}</span></div>
        <Icon n="chevRight" s={18} className="open-arr" />
      </Link>)}
    </section>

    {/* T23：首页出水水质实时公示（取 oapi.quality() 前 2 座厂站，实测值 / 限值进度条） */}
    <section className="open-sec">
      <div className="open-sec-h"><i className="open-live-dot" /><h2>出水水质实时公示</h2>
        {q.data?.updatedAt && <span className="open-live-pill open-num">更新于 {tsFmt(q.data.updatedAt)}</span>}<span className="sp" />
        {qPlants.length > 0 && <Link to="/open/quality" className="open-more">查看全部 {qPlants.length} 座厂站<Icon n="chevRight" s={15} /></Link>}</div>
      <Load st={q} empty="暂无厂站公开水质信息">{dd => (dd.plants || []).length
        ? <div className="open-grid open-g2">{dd.plants.slice(0, 2).map(p => <QualityCard key={p.plant.id} p={p} />)}</div>
        : <div className="open-card open-empty">暂无厂站公开水质信息</div>}</Load>
    </section>

    {/* T23：诉求办理公示 + 科普园地 */}
    <section className="open-sec open-grid open-g2 open-bottom">
      <div className="open-card">
        <div className="open-card-h"><h2>诉求办理公示</h2><span className="sp" />{a && <span className="open-muted">近 {a.days} 天统计</span>}</div>
        {a ? <div className="open-appeal-grid">{APPEAL.map(([k, v, u, c]) => <div key={k} className="open-appeal-box">
          <span>{k}</span><b className="open-num" style={c ? { color: c } : null}>{v}<small>{u}</small></b></div>)}</div>
          : <div className="open-empty">{ov.loading ? '加载中…' : '暂无诉求办理数据'}</div>}
      </div>
      <div className="open-card">
        <div className="open-card-h"><h2>科普园地</h2><span className="sp" />
          <div className="open-seg">{cats.map(([v, t]) => <button key={v} className={cat === v ? 'on' : ''} onClick={() => setCat(v)}>{t}</button>)}</div></div>
        <Load st={sci} empty="该栏目暂无内容">{list => <div className="open-sci-list">{list.map(s =>
          <div key={s.id} className="open-sci-item" role="button" tabIndex={0} title={s.summary || s.title} onClick={() => setArt(s.id)} onKeyDown={e => e.key === 'Enter' && setArt(s.id)}>
            <Tag c="blue">{s.category}</Tag>
            <b>{s.title}</b>
            <span className="dt open-num">{tsFmt(s.publishedAt, 'date')}</span>
            <Icon n="chevRight" s={15} className="open-arr" />
          </div>)}</div>}</Load>
      </div>
    </section>
    {art && <ScienceDlg id={art} onClose={() => setArt(null)} />}
  </>
}

// 首页水质公示卡：每项指标显示实测值与「实测 / 限值」进度条；无数据 / 无限值时不画进度
function QualityCard({ p }) {
  const ms = (p.metrics || []).slice(0, 4)
  const meta = [p.plant.standard && `执行标准：${p.plant.standard}`, p.plant.capacity ? `${fmt(p.plant.capacity, 1)} 万m³/日` : ''].filter(Boolean).join(' · ')
  return <div className="open-card">
    <div className="open-plant-hd"><b title={p.plant.name}>{p.plant.name}</b>
      {p.allOk ? <Tag c="green">全部达标</Tag> : <Tag c="red">存在超标</Tag>}
      {meta && <span className="meta">{meta}</span>}</div>
    {ms.length ? <div className="open-metrics">{ms.map(m => {
      const na = m.value == null, bad = !na && !m.ok
      const pct = !na && m.limit > 0 ? Math.min(100, m.value / m.limit * 100) : 0
      return <div key={m.code} className={'open-mt' + (na ? ' na' : bad ? ' bad' : '')}>
        <div className="k">{m.name}</div>
        <div className="v open-num">{na ? '暂无数据' : fmt(m.value, 2)}{!na && <small>{m.unit}</small>}</div>
        <div className="open-mt-bar"><i style={{ width: `${pct}%` }} /></div>
        <div className="lim open-num">限值 ≤ {m.limit ?? '--'}{m.unit ? ` ${m.unit}` : ''}</div>
      </div>
    })}</div> : <div className="open-empty">该厂站暂未发布指标</div>}
  </div>
}

function ScienceDlg({ id, onClose }) {
  const st = useOpen(() => oapi.scienceOne(id), [id])
  return <Dlg title={st.data?.title || '科普文章'} onClose={onClose}>
    <Load st={st}>{s => <>
      <div style={{ display: 'flex', gap: 10, alignItems: 'center', marginBottom: 12, flexWrap: 'wrap' }}>
        <Tag c="blue">{s.category}</Tag><span className="open-muted open-num" style={{ fontSize: 13 }}>{tsFmt(s.publishedAt)}</span>
        <span className="open-muted" style={{ fontSize: 13 }}>阅读 {fmt(s.views, 0)}</span></div>
      {s.summary && <div className="open-note" style={{ marginBottom: 14 }}>{s.summary}</div>}
      <div className="open-article">{s.content}</div>
    </>}</Load>
  </Dlg>
}

/* ---------- 出水水质 ---------- */
function Quality() {
  const q = useOpen(() => oapi.quality(), [])
  const [kw, setKw] = useState('')
  const [tr, setTr] = useState(null)
  const k = kw.trim()
  const freqs = q.data?.freqs ? Object.entries(q.data.freqs).map(([, v]) => v).join('、') : ''
  return <>
    <div className="open-sec-h"><h2>出水水质公开</h2>
      {q.data && <span className="open-muted open-num" style={{ fontSize: 13 }}>更新于 {tsFmt(q.data.updatedAt)}</span>}<span className="sp" />
      <input className="open-ipt" style={{ width: 240 }} maxLength={30} placeholder="搜索厂站 / 行政区" value={kw} onChange={e => setKw(e.target.value)} /></div>
    <div className="open-note" style={{ marginBottom: 16 }}>以下为各厂站主动公开的出水指标{freqs ? `，更新频次分为 ${freqs}` : ''}。数值不超过排放限值即为达标；点击指标可查看近 7 日趋势。</div>
    <Load st={q} empty="暂无厂站公开水质信息">{d => {
      const list = d.plants.filter(p => !k || [p.plant.name, p.plant.shortName, p.plant.district].some(x => (x || '').includes(k)))
      if (!list.length) return <div className="open-empty">未找到匹配的厂站</div>
      return <div className="open-grid open-g2">{list.map(p => <div key={p.plant.id} className="open-card">
        <div className="open-q-h">
          <div className="n"><b title={p.plant.name}>{p.plant.name}</b>
            <span>{[p.plant.district, p.plant.process, p.plant.capacity ? `${fmt(p.plant.capacity, 1)} 万m³/日` : ''].filter(Boolean).join(' · ') || '--'}</span></div>
          {p.allOk ? <Tag c="green">全部达标</Tag> : <Tag c="red">存在超标</Tag>}
        </div>
        <div className="open-ms">{p.metrics.map(m => {
          const na = m.value == null, bad = !na && !m.ok
          return <button key={m.code} className={'open-m' + (na ? ' na' : bad ? ' bad' : '')} onClick={() => setTr({ plant: p.plant, metric: m })}>
            <div className="k"><span>{m.name}</span><span>≤ {m.limit} {m.unit}</span></div>
            <div className="v open-num">{na ? '暂无数据' : fmt(m.value, 2)}{!na && <small>{m.unit}</small>}</div>
            <div className="l">{FREQ[m.freq] || '--'}更新 · {na ? '--' : bad ? '超出限值' : '达标'}</div>
          </button>
        })}</div>
        <div className="open-tip" style={{ marginTop: 10 }}>执行标准：{p.plant.standard || '--'} · 发布时间 <span className="open-num">{tsFmt(p.publishedAt)}</span></div>
      </div>)}</div>
    }}</Load>
    {tr && <TrendDlg {...tr} onClose={() => setTr(null)} />}
  </>
}

function TrendDlg({ plant, metric, onClose }) {
  const t = useOpen(() => oapi.trend(plant.id, metric.code), [plant.id, metric.code])
  const opt = useMemo(() => {
    const d = t.data
    if (!d) return null
    const vals = d.days.map(x => x.v).filter(v => v != null)
    const top = Math.max(d.limit || 0, ...vals, 0)
    return lightOpt({
      tooltip: { trigger: 'axis', backgroundColor: '#fff', borderColor: '#e6ebf2', textStyle: { color: '#1f2d3d' }, valueFormatter: v => v == null ? '无数据' : `${fmt(v, 2)} ${d.unit}` },
      xAxis: { type: 'category', boundaryGap: false, data: d.days.map(x => x.d) },
      yAxis: { type: 'value', name: d.unit, min: 0, max: top > 0 ? Number((top * 1.2).toPrecision(2)) : null },
      series: [{
        name: d.name, type: 'line', smooth: true, connectNulls: false, symbolSize: 7, data: d.days.map(x => x.v),
        itemStyle: { color: '#1677ff' }, areaStyle: { color: 'rgba(22,119,255,.08)' },
        markLine: d.limit > 0 ? { symbol: 'none', silent: true, lineStyle: { color: '#cf1322', type: 'dashed' },
          label: { formatter: `限值 ${d.limit}`, color: '#cf1322', position: 'insideEndTop' }, data: [{ yAxis: d.limit }] } : undefined,
      }],
    })
  }, [t.data])
  return <Dlg title={`${plant.name} · ${metric.name} 近 7 日`} onClose={onClose}>
    <Load st={t}>{d => <>
      <div className="open-chart"><Chart option={opt} /></div>
      <div className="open-tip">日均值，单位 {d.unit}；红色虚线为排放限值 {d.limit} {d.unit}；空缺表示当日无有效数据。</div>
    </>}</Load>
  </Dlg>
}

/* ---------- 开放日预约 ---------- */
function Visit() {
  const [ver, setVer] = useState(0)
  const ss = useOpen(() => oapi.sessions(), [ver])
  const [sel, setSel] = useState(null)
  const [res, setRes] = useState(null)
  const [qCode, setQCode] = useState('')
  const s = (ss.data || []).find(x => x.id === sel)
  const pick = x => { if (x.remain > 0) { setSel(x.id); setRes(null) } }
  return <>
    <div className="open-sec-h"><h2>开放日预约</h2><span className="open-muted" style={{ fontSize: 13 }}>选择场次后填写预约信息，提交后由厂站审核</span></div>
    <OpenDayGuide />
    <div className="open-grid open-g2" style={{ alignItems: 'start' }}>
      <div>
        <Load st={ss} empty="近期暂无开放报名的场次，敬请关注">{list => <div className="open-grid">{list.map(x => {
          const d = new Date(x.startAt), full = x.remain <= 0
          return <div key={x.id} className={'open-card open-sess' + (x.id === sel ? ' on' : '') + (full ? ' dis' : '')} onClick={() => pick(x)}>
            <div className="open-date"><span>{isNaN(d) ? '--' : `${d.getMonth() + 1}月`}</span><b className="open-num">{isNaN(d) ? '--' : d.getDate()}</b><span>{weekday(x.startAt)}</span></div>
            <div className="m">
              <b title={x.title}>{x.title}</b>
              <span className="open-num">{tsFmt(x.startAt, 'hm')}–{tsFmt(x.endAt, 'hm')} · {x.plantName}</span>
              <span title={x.address}>{x.address || x.district || '--'}{x.process ? ` · ${x.process}` : ''}</span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 6 }}>
                <div className="open-bar" style={{ flex: 1, marginTop: 0 }}><i style={{ width: `${x.capacity ? Math.min(100, (x.capacity - x.remain) / x.capacity * 100) : 0}%` }} /></div>
                {full ? <Tag c="gray">名额已满</Tag> : <span style={{ fontSize: 12 }}>剩余 <b className="open-num" style={{ color: '#16a34a' }}>{x.remain}</b> / {x.capacity}</span>}
              </div>
            </div>
          </div>
        })}</div>}</Load>
      </div>
      <div style={{ position: 'sticky', top: 76 }}>
        {res ? <div className="open-receipt">
          <div className="t">预约已提交，等待审核</div>
          <div className="open-muted" style={{ fontSize: 13 }}>预约号（请截图或记下，查询时需要）</div>
          <div className="code open-num">{res.code}</div>
          <KV k="当前状态"><Tag c={BOOK_C[res.status]}>{res.statusName}</Tag></KV>
          <KV k="场次">{res.sessionTitle}</KV>
          <KV k="时间"><span className="open-num">{tsFmt(res.startAt)} {weekday(res.startAt)}</span></KV>
          <KV k="集合地点">{res.address}</KV>
          <KV k="人数">{res.people} 人</KV>
          <div className="open-actions">
            <button className="open-btn ghost sm" onClick={() => { setQCode(res.code); document.getElementById('open-bq')?.scrollIntoView({ behavior: 'smooth' }) }}>查询审核结果</button>
            <button className="open-btn ghost sm" onClick={() => { setRes(null); setSel(null) }}>预约其他场次</button>
          </div>
        </div> : s ? <BookForm s={s} onDone={r => { setRes(r); setVer(v => v + 1) }} />
          : <div className="open-card open-empty">请在左侧选择要预约的场次</div>}
      </div>
    </div>

    <section className="open-sec" id="open-bq">
      <div className="open-sec-h"><h2>预约查询</h2><span className="open-muted" style={{ fontSize: 13 }}>凭预约号与手机号后 4 位查询审核结果</span></div>
      <QueryBox prefix="YY" label="预约号" init={qCode} fetcher={oapi.bookQuery} render={b => {
        const sn = SESS_N[b.sessionStatus]
        return <div className="open-grid open-g2">
          <div>
            <KV k="预约号"><span className="open-num">{b.code}</span></KV>
            <KV k="审核状态"><Tag c={BOOK_C[b.status]}>{b.statusName}</Tag></KV>
            <KV k="预约人">{b.name}</KV>
            <KV k="人数">{b.people} 人</KV>
            <KV k="提交时间"><span className="open-num">{tsFmt(b.createdAt)}</span></KV>
            <KV k="审核时间"><span className="open-num">{tsFmt(b.reviewedAt)}</span></KV>
          </div>
          <div>
            <KV k="场次">{b.sessionTitle}</KV>
            <KV k="时间"><span className="open-num">{tsFmt(b.startAt)}–{tsFmt(b.endAt, 'hm')}</span></KV>
            <KV k="集合地点">{b.address}</KV>
            <KV k="场次状态">{sn ? <Tag c={sn[1]}>{sn[0]}</Tag> : '--'}</KV>
            {b.status === 'rejected' && <KV k="未通过原因">{b.reviewNote || '--'}</KV>}
          </div>
          {b.sessionStatus === 'cancelled' && <div className="open-note warn" style={{ gridColumn: '1/-1' }}>该场次已取消，给您带来不便敬请谅解，欢迎预约其他场次。</div>}
          {b.status === 'approved' && b.sessionStatus !== 'cancelled' && b.note && <div className="open-note" style={{ gridColumn: '1/-1', whiteSpace: 'pre-wrap' }}>参观须知：{b.note}</div>}
        </div>
      }} />
    </section>
  </>
}

function BookForm({ s, onDone }) {
  const [v, setV] = useState({ name: '', phone: '', people: 1, unit: '' })
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const set = (k, x) => setV(o => ({ ...o, [k]: x }))
  const maxP = Math.max(1, Math.min(10, s.remain))
  useEffect(() => { setErr(''); setV(o => ({ ...o, people: Math.min(o.people, maxP) })) }, [s.id, maxP])
  const ok = () => {
    const name = v.name.trim(), phone = v.phone.trim(), unit = v.unit.trim(), people = Number(v.people)
    const msg = !NAME_RE.test(name) ? '请填写姓名（1–20 个汉字或字母）' : !PHONE_RE.test(phone) ? '请填写正确的 11 位手机号'
      : !(Number.isInteger(people) && people >= 1 && people <= 10) ? '人数需为 1–10 人' : people > s.remain ? `该场次仅剩 ${s.remain} 个名额`
      : len(unit) > 30 ? '单位 / 团体名称不超过 30 字' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr('')
    oapi.book({ sessionId: s.id, name, phone, people, unit }).then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  return <div className="open-card">
    <div style={{ fontSize: 16, fontWeight: 600, marginBottom: 4 }}>{s.title}</div>
    <div className="open-tip" style={{ marginBottom: 14 }}>{tsFmt(s.startAt)} {weekday(s.startAt)} · {s.plantName} · 剩余 {s.remain} 个名额</div>
    <div className="open-form">
      <FR label="姓名" req><input className="open-ipt" maxLength={20} value={v.name} onChange={e => set('name', e.target.value)} /></FR>
      <FR label="手机号" req><input className="open-ipt open-num" maxLength={11} inputMode="numeric" value={v.phone} onChange={e => set('phone', e.target.value.replace(/\D/g, ''))} /></FR>
      <FR label="参观人数" req hint="每个预约最多 10 人"><select className="open-ipt" value={v.people} onChange={e => set('people', Number(e.target.value))}>
        {Array.from({ length: maxP }, (_, i) => i + 1).map(n => <option key={n} value={n}>{n} 人</option>)}</select></FR>
      <FR label="单位 / 团体" hint="可空，个人参观无需填写"><input className="open-ipt" maxLength={30} value={v.unit} onChange={e => set('unit', e.target.value)} /></FR>
    </div>
    {s.note && <div className="open-note" style={{ marginTop: 14, whiteSpace: 'pre-wrap' }}>参观须知：{s.note}</div>}
    <div className="open-actions"><button className="open-btn" disabled={busy} onClick={ok}>{busy ? '提交中…' : '提交预约'}</button>{err && <span className="open-err">{err}</span>}</div>
    <div className="open-tip" style={{ marginTop: 8 }}>同一手机号每个场次只能预约一次；提交后请保存预约号，凭预约号与手机号后 4 位查询审核结果。</div>
  </div>
}

/* ---------- 投诉建议 ---------- */
const EMPTY_C = { category: '', location: '', content: '', name: '', phone: '' }
function Complaint() {
  const meta = useOpen(() => oapi.meta(), [])
  const cats = meta.data?.categories || []
  const [v, setV] = useState(EMPTY_C)
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false), [res, setRes] = useState(null)
  const [receiptDlg, setReceiptDlg] = useState(null)
  const [copied, setCopied] = useState(false)
  const [qCode, setQCode] = useState('')
  const [photoFiles, setPhotoFiles] = useState([])
  const set = (k, x) => setV(o => ({ ...o, [k]: x }))

  const copyCode = async code => {
    if (!code) return
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(code)
      } else {
        const el = document.createElement('textarea')
        el.value = code
        el.style.position = 'fixed'
        el.style.opacity = '0'
        document.body.appendChild(el)
        el.select()
        document.execCommand('copy')
        document.body.removeChild(el)
      }
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      /* 剪贴板权限受限时静默忽略 */
    }
  }

  const ok = async () => {
    const b = { category: v.category, location: v.location.trim(), content: v.content.trim(), name: v.name.trim(), phone: v.phone.trim() }
    const msg = !cats.some(c => c.name === b.category) ? '请选择问题类别' : len(b.location) < 2 || len(b.location) > 100 ? '问题位置需 2–100 字'
      : len(b.content) < 10 || len(b.content) > 500 ? '问题描述需 10–500 字' : b.name && !NAME_RE.test(b.name) ? '称呼需为 1–20 个汉字或字母'
      : !PHONE_RE.test(b.phone) ? '请填写正确的 11 位手机号' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr(''); setCopied(false)
    try {
      const r = await oapi.complain(b)
      const phoneLast4 = b.phone.slice(-4)
      let photoNote = null
      if (photoFiles.length > 0) {
        try {
          const compressed = await Promise.all(photoFiles.slice(0, 3).map(f => compressPhoto(f)))
          const photos = compressed.map(dataUrl => ({ dataUrl }))
          await oapi.uploadComplaintPhotos(r.code, phoneLast4, photos)
          photoNote = { ok: true, msg: `已随案上传 ${photos.length} 张压缩现场照片` }
          setPhotoFiles([])
        } catch (pe) {
          photoNote = { ok: false, msg: `诉求已受理，但现场照片上传失败：${pe?.message || '请记下受理编号后联系客服补充'}` }
        }
      }
      const receipt = { ...r, photoNote }
      setRes(receipt)
      setReceiptDlg(receipt)
      setV(EMPTY_C)
    } catch (e) {
      setErr(e.message)
    } finally {
      setBusy(false)
    }
  }
  const cur = cats.find(c => c.name === v.category)
  return <>
    <div className="open-sec-h"><h2>投诉建议</h2><span className="open-muted" style={{ fontSize: 13 }}>排水管网冒溢、井盖缺失、厂站异味噪声等问题均可反映</span></div>
    <div className="open-grid open-g2" style={{ alignItems: 'start' }}>
      <div className="open-card">
        {meta.error && <div className="open-note warn" style={{ marginBottom: 12 }}>{meta.error}</div>}
        <div className="open-form">
          <FR label="问题类别" req full hint={cur ? `承诺 ${cur.hours} 小时内处置` : null}>
            <select className="open-ipt" value={v.category} onChange={e => set('category', e.target.value)}>
              <option value="">请选择</option>{cats.map(c => <option key={c.name} value={c.name}>{c.name}</option>)}</select></FR>
          <SnapPhotoFields category={v.category} categories={cats} onCategory={category => set('category', category)} files={photoFiles} onFiles={setPhotoFiles} />
          <FR label="问题位置" req full hint={`${len(v.location.trim())} / 100 字`}><input className="open-ipt" maxLength={110} placeholder="道路门牌 / 小区 / 路口等，便于现场查找" value={v.location} onChange={e => set('location', e.target.value)} /></FR>
          <FR label="问题描述" req full hint={`${len(v.content.trim())} / 500 字，至少 10 字`}><textarea className="open-ipt" maxLength={520} placeholder="请描述发现时间、现象和影响范围" value={v.content} onChange={e => set('content', e.target.value)} /></FR>
          <FR label="称呼" hint="可空"><input className="open-ipt" maxLength={20} placeholder="如：王先生" value={v.name} onChange={e => set('name', e.target.value)} /></FR>
          <FR label="手机号" req hint="用于回访与进度查询，不会对外公开"><input className="open-ipt open-num" maxLength={11} inputMode="numeric" value={v.phone} onChange={e => set('phone', e.target.value.replace(/\D/g, ''))} /></FR>
        </div>
        <div className="open-actions"><button className="open-btn" disabled={busy || !cats.length} onClick={ok}>{busy ? (photoFiles.length ? '提交并上传照片中…' : '提交中…') : '提交'}</button>{err && <span className="open-err">{err}</span>}</div>
        <div className="open-tip" style={{ marginTop: 8 }}>如遇人身安全或严重冒溢等紧急情况，请同时拨打 12345 热线。</div>
      </div>
      <div>
        {res ? <div className="open-receipt">
          <div className="t">提交成功，已受理</div>
          <div className="open-muted" style={{ fontSize: 13 }}>受理编号（请截图或记下，查询时需要）</div>
          <div className="open-receipt-code-row">
            <div className="code open-num">{res.code}</div>
            <button type="button" className="open-btn ghost sm" onClick={() => copyCode(res.code)}>{copied ? '已复制 ✓' : '复制受理编号'}</button>
          </div>
          {res.photoNote && <div className={'open-note' + (res.photoNote.ok ? '' : ' warn')} style={{ margin: '8px 0 10px' }}>{res.photoNote.msg}</div>}
          <KV k="问题类别">{res.category}</KV>
          <KV k="当前状态"><Tag c={APPEAL_C[res.status]}>{res.statusName}</Tag></KV>
          <KV k="受理时间"><span className="open-num">{tsFmt(res.acceptedAt)}</span></KV>
          <KV k="承诺处置"><span className="open-num">{res.hours} 小时内（{tsFmt(res.deadlineAt)} 前）</span></KV>
          <div className="open-actions">
            <button className="open-btn ghost sm" onClick={() => { setQCode(res.code); document.getElementById('open-cq')?.scrollIntoView({ behavior: 'smooth' }) }}>查询处置进度</button>
            <button className="open-btn ghost sm" onClick={() => { setRes(null); setReceiptDlg(null) }}>继续反映</button>
          </div>
        </div> : <div className="open-card">
          <div style={{ fontWeight: 600, marginBottom: 8 }}>办理时限</div>
          {cats.length ? cats.map(c => <KV key={c.name} k={c.name}>{c.hours} 小时内处置</KV>) : <div className="open-empty">{meta.loading ? '加载中…' : '--'}</div>}
          <div className="open-tip" style={{ marginTop: 10 }}>受理后转交属地厂站处置，处置完成后将电话回访，全程可凭受理编号查询。</div>
        </div>}
      </div>
    </div>
    {receiptDlg && <Dlg title="投诉受理成功" width={520} onClose={() => setReceiptDlg(null)}>
      <div className="open-receipt" style={{ marginBottom: 12 }}>
        <div className="t">您的诉求已正式受理</div>
        <div className="open-muted" style={{ fontSize: 13 }}>请保存下方受理编号，凭编号与手机号后 4 位查询处置进度</div>
        <div className="open-receipt-code-row">
          <div className="code open-num">{receiptDlg.code}</div>
          <button type="button" className="open-btn sm" onClick={() => copyCode(receiptDlg.code)}>{copied ? '已复制 ✓' : '复制受理编号'}</button>
        </div>
        {receiptDlg.photoNote && <div className={'open-note' + (receiptDlg.photoNote.ok ? '' : ' warn')} style={{ margin: '8px 0 10px' }}>{receiptDlg.photoNote.msg}</div>}
        <KV k="问题类别">{receiptDlg.category}</KV>
        <KV k="受理时间"><span className="open-num">{tsFmt(receiptDlg.acceptedAt)}</span></KV>
        <KV k="承诺处置"><span className="open-num">{receiptDlg.hours} 小时内（{tsFmt(receiptDlg.deadlineAt)} 前）</span></KV>
      </div>
      <div className="open-actions" style={{ justifyContent: 'flex-end', marginTop: 8 }}>
        <button type="button" className="open-btn ghost sm" onClick={() => { setQCode(receiptDlg.code); setReceiptDlg(null); document.getElementById('open-cq')?.scrollIntoView({ behavior: 'smooth' }) }}>查询处置进度</button>
        <button type="button" className="open-btn sm" onClick={() => setReceiptDlg(null)}>我知道了</button>
      </div>
    </Dlg>}

    <section className="open-sec" id="open-cq">
      <div className="open-sec-h"><h2>进度查询</h2><span className="open-muted" style={{ fontSize: 13 }}>凭受理编号与手机号后 4 位查询</span></div>
      <QueryBox prefix="GS" label="受理编号" init={qCode} fetcher={oapi.complainQuery} render={c => <div className="open-grid open-g2">
        <div>
          <KV k="受理编号"><span className="open-num">{c.code}</span></KV>
          <KV k="当前状态"><Tag c={APPEAL_C[c.status]}>{c.statusName}</Tag></KV>
          <KV k="受理渠道">{c.source}</KV>
          <KV k="问题类别">{c.category}</KV>
          <KV k="受理时间"><span className="open-num">{tsFmt(c.acceptedAt)}</span></KV>
          <KV k="承诺处置"><span className="open-num">{tsFmt(c.deadlineAt)} 前</span></KV>
        </div>
        <div>
          <ul className="open-tl">{(c.timeline || []).map(t => <li key={t.k} className={t.done ? 'done' : ''}><i />
            <b>{t.name}</b><span className="open-num">{t.done ? tsFmt(t.at) : '待办理'}</span></li>)}</ul>
        </div>
        {c.feedback && <div className="open-note" style={{ gridColumn: '1/-1', whiteSpace: 'pre-wrap' }}>处置结果：{c.feedback}</div>}
      </div>} />
    </section>
  </>
}
