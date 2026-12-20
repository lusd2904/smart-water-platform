// 业务系统（/biz/*）：浅色后台布局，整页可滚动，不套 ScreenFit。
// 左侧 12 组菜单（4 段）按 /api/biz/me 的 menus 过滤，页面内按钮按 buttons 控制；切换组织后 ver+1，各页自动重取。
// 菜单、子页与页面组件统一在 ./menu.js 注册（T22-0）。
// T23：顶栏（折叠 / 面包屑 / ⌘K 命令面板 / 门户·驾驶舱胶囊 / 组织 / 铃铛 / 头像角色）与侧栏（232 ↔ 64 可折叠、SVG 图标、手风琴）按设计稿 02 重做；
//   路由、权限过滤、未读轮询逻辑与 T22 一致。「驾驶舱」优先回 ?from=（驾驶舱深链带入），否则回 sessionStorage 记录的上一个驾驶舱页面。
import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Navigate, useLocation, useNavigate, useParams, Routes, Route } from 'react-router-dom'
import { useApp } from '../../ctx'
import { api } from '../../api'
import { LAST_COCKPIT_KEY } from '../../components/Layout'
import { biz, useLoad, BizProvider, useBiz, ToastHost, PromptHost, Select, BizIcon, Btn, Empty, useEsc, fmtT } from './kit'
import { BIZ_MENUS, SECTIONS, GROUP_PAGES, SUB_REDIRECTS, bizMenu } from './menu'
import './biz.css'

export { BIZ_MENUS }

const FOLD_KEY = 'sw_biz_side_fold'

export default function BizApp() {
  const meSt = useLoad(() => biz.get('/me'), [])
  const me = meSt.data
  if (!me) {
    return <div className="biz-root"><div className="biz-loading" style={{ paddingTop: 120, alignItems: 'flex-start' }}>
      {meSt.error ? <div className="biz-alert biz-err" style={{ display: 'inline-block' }}>业务系统身份加载失败：{meSt.error}</div>
        : <><BizIcon n="loader" s={18} w={2.2} className="biz-spin" />加载中…</>}</div></div>
  }
  return <BizProvider me={me} reloadMe={meSt.reload}><Shell me={me} /></BizProvider>
}

function Shell({ me }) {
  const loc = useLocation()
  const go = useNavigate()
  const rootRef = useRef()
  const { unread, liveAlert, dismissAlert } = useLiveAlerts()
  const [fold, setFold] = useFold()
  const [cmdk, setCmdk] = useState(false)
  // ⌘K / Ctrl+K 打开命令面板（只在业务系统内监听）
  useEffect(() => {
    const f = e => { if ((e.metaKey || e.ctrlKey) && (e.key === 'k' || e.key === 'K')) { e.preventDefault(); setCmdk(v => !v) } }
    document.addEventListener('keydown', f); return () => document.removeEventListener('keydown', f)
  }, [])
  // 切换子页回到顶部（.biz-root 是滚动容器）
  useEffect(() => { if (rootRef.current) rootRef.current.scrollTop = 0 }, [loc.pathname])
  return <div className={'biz-root' + (fold ? ' biz-folded' : '')} ref={rootRef}>
    <TopBar fold={fold} onFold={() => setFold(!fold)} onCmd={() => setCmdk(true)} unread={unread} />
    <div className="biz-body">
      <SideMenu unread={unread} fold={fold} />
      <main className="biz-main">
        <Routes>
          <Route index element={<Navigate to={firstPath(me)} replace />} />
          <Route path=":code" element={<GroupIndex />} />
          <Route path=":code/:sub" element={<GroupPage />} />
        </Routes>
      </main>
    </div>
    {liveAlert && <div className={'biz-live-alert' + (liveAlert.critical ? ' is-crit' : '')} role="status" aria-live="polite">
      <div className="biz-live-hd">
        <BizIcon n="alert" s={15} />
        <b>{liveAlert.tag || '实时提醒'}</b>
        <button type="button" className="biz-live-x" aria-label="关闭提醒" onClick={dismissAlert}>×</button>
      </div>
      <div className="biz-live-t">{liveAlert.title}</div>
      {liveAlert.sub && <div className="biz-live-s">{liveAlert.sub}</div>}
      <div className="biz-live-ft">
        <Btn sm kind={liveAlert.critical ? 'danger' : 'pri'} onClick={() => { const to = liveAlert.link; dismissAlert(); go(to || '/biz/work/command-hub') }}>直达处置</Btn>
      </div>
    </div>}
    {cmdk && <CmdK onClose={() => setCmdk(false)} />}
    <ToastHost /><PromptHost />
  </div>
}

// 有 work 权限时默认 /biz/work/home，否则跳第一个可见菜单
function firstPath(me) {
  const m = BIZ_MENUS.find(x => (me.menus || []).includes(x.code))
  return m ? `/biz/${m.code}/${m.subs[0].code}` : '/biz/work/home'
}

function GroupIndex() {
  const { code } = useParams()
  const { search } = useLocation() // 保留 ?tab= 等参数，如 /biz/work?tab=todo
  const m = bizMenu(code)
  return <Navigate to={m ? `/biz/${code}/${m.subs[0].code}${search}` : '/biz'} replace />
}

function GroupPage() {
  const { code, sub } = useParams()
  const { search } = useLocation()
  const { menu } = useBiz()
  const redir = SUB_REDIRECTS[`${code}/${sub}`]
  if (redir) {
    const [targetPath, targetQs = ''] = redir.split('?')
    const curParams = new URLSearchParams(search)
    const targetParams = new URLSearchParams(targetQs)
    targetParams.forEach((val, key) => {
      if (!curParams.get(key)) curParams.set(key, val)
    })
    const qsStr = curParams.toString()
    return <Navigate to={qsStr ? `${targetPath}?${qsStr}` : targetPath} replace />
  }
  const m = bizMenu(code)
  const s = m?.subs.find(x => x.code === sub)
  if (!m || !s) return <div className="biz-alert biz-warn">页面不存在，请从左侧菜单进入。</div>
  if (!menu(code)) return <div className="biz-alert biz-err">当前角色无「{m.name}」菜单权限。</div>
  const G = s.page || GROUP_PAGES[code]
  return <>
    <FromBar />
    {s.wip || !G ? <Wip m={m} s={s} />
      : <Suspense fallback={<div className="biz-loading"><BizIcon n="loader" s={18} w={2.2} className="biz-spin" />加载中…</div>}><G sub={sub} key={sub} /></Suspense>}
  </>
}

// 迁入中的子页占位
function Wip({ m, s }) {
  return <div className="biz-wip">
    <span className="biz-empty-ic"><BizIcon n={m.icon} s={22} /></span>
    <div className="biz-wip-t">{m.name} · {s.name}</div>
    <div className="biz-muted">该功能正在从驾驶舱迁入业务系统，建设中。</div>
    {s.from && <div className="biz-muted">来源：{s.from}</div>}
  </div>
}

// ---------------------------------------------------------------- 驾驶舱返回地址
// ?from= 只接受站内驾驶舱路径（以 / 开头、不是 /biz、不是 //），其余忽略
const cockpitPath = p => typeof p === 'string' && p.startsWith('/') && !p.startsWith('//') && !p.startsWith('/biz') && !p.startsWith('/login') ? p : ''
function useCockpitTarget() {
  const { search } = useLocation()
  const from = cockpitPath(new URLSearchParams(search).get('from') || '')
  let last = ''
  try { last = cockpitPath(sessionStorage.getItem(LAST_COCKPIT_KEY) || '') } catch { /* 隐私模式 */ }
  return { from, to: from || last || '/' }
}
// 驾驶舱深链跳入（?from=）时在页首提示，可一键返回
function FromBar() {
  const go = useNavigate()
  const { from } = useCockpitTarget()
  if (!from) return null
  return <div className="biz-from"><BizIcon n="compass" s={15} />从驾驶舱跳转办理，处理完成后可直接返回。
    <span className="biz-sp" /><Btn sm kind="soft" icon="chevLeft" onClick={() => go(from)}>返回驾驶舱</Btn></div>
}

// ---------------------------------------------------------------- 未读消息与 SSE 实时红线推送（断线指数退避 + 60s 轮询兜底）
function parseSseChunk(raw, onEvent) {
  const lines = raw.split(/\r?\n/)
  let ev = 'message'
  const dataLines = []
  for (const line of lines) {
    if (!line || line.startsWith(':')) continue
    if (line.startsWith('event:')) ev = line.slice(6).trim()
    else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim())
  }
  if (!dataLines.length) return
  try {
    onEvent(ev, JSON.parse(dataLines.join('\n')))
  } catch { /* 忽略非 JSON 心跳帧 */ }
}

function useLiveAlerts() {
  const { me, menu } = useBiz()
  const { ver } = useApp() || {}
  const [unread, setUnread] = useState(0)
  const [liveAlert, setLiveAlert] = useState(null)
  const lastMsgIdRef = useRef(null)
  const lastRedlineRef = useRef(null)
  const hasWork = menu('work')

  useEffect(() => {
    if (!hasWork) {
      setUnread(0)
      setLiveAlert(null)
      return undefined
    }
    let alive = true
    let ctrl = null
    let retryTimer = null
    let backoff = 2000

    const pollUnread = () => {
      biz.get('/work/messages', { unread: 1, size: 1 })
        .then(d => { if (alive) setUnread(d?.unread || 0) })
        .catch(() => {})
    }

    const handleEvent = (evName, payload) => {
      if (!alive || !payload || typeof payload !== 'object') return
      if (typeof payload.unread === 'number') setUnread(payload.unread)

      const msg = payload.latestMsg
      const redCount = typeof payload.redlineCount === 'number' ? payload.redlineCount : null
      const topRed = Array.isArray(payload.topRedlines) && payload.topRedlines.length ? payload.topRedlines[0] : null

      if (evName === 'snapshot') {
        if (lastMsgIdRef.current == null) lastMsgIdRef.current = msg?.id || 0
        if (lastRedlineRef.current == null && redCount != null) lastRedlineRef.current = redCount
        return
      }
      if (evName === 'alert') {
        const prevMsgId = lastMsgIdRef.current ?? 0
        const prevRed = lastRedlineRef.current ?? 0
        if (msg?.id && msg.id > prevMsgId) {
          lastMsgIdRef.current = msg.id
          if (redCount != null) lastRedlineRef.current = redCount
          setLiveAlert({
            tag: msg.kind === 'alarm' ? '实时红线预警' : '新业务提醒',
            title: msg.title || payload.event?.title || '收到新消息提醒',
            sub: msg.sender ? `来源：${msg.sender}` : '',
            link: msg.link || payload.event?.link || '/biz/work/messages',
            critical: msg.kind === 'alarm',
          })
        } else if (redCount != null && redCount > prevRed && topRed) {
          lastRedlineRef.current = redCount
          setLiveAlert({
            tag: '红线阻塞新增',
            title: topRed.title || '检测到新的红线待办',
            sub: `${topRed.plantName || ''}${topRed.module ? ' · ' + topRed.module : ''}`,
            link: topRed.link || '/biz/work/command-hub',
            critical: topRed.severity === 'critical',
          })
        }
      }
    }

    const connect = async () => {
      if (!alive) return
      const org = localStorage.getItem('sw_org') || ''
      const headers = { Accept: 'text/event-stream' }
      if (org) headers['X-Org-ID'] = org
      ctrl = new AbortController()
      try {
        const res = await fetch('/api/biz/work/stream', {
          method: 'GET',
          credentials: 'same-origin',
          headers,
          signal: ctrl.signal,
        })
        if (res.status === 401) {
          if (location.pathname !== '/login') location.href = '/login'
          return
        }
        if (!res.ok || !res.body) throw new Error('sse unavailable')
        backoff = 2000
        const reader = res.body.getReader()
        const dec = new TextDecoder()
        let buf = ''
        while (alive) {
          const { value, done } = await reader.read()
          if (done) break
          buf += dec.decode(value, { stream: true })
          const parts = buf.split(/\r?\n\r?\n/)
          buf = parts.pop() || ''
          parts.forEach(p => parseSseChunk(p, handleEvent))
        }
      } catch {
        // 断线自动静默退避重连，避免产生 console error
      }
      if (alive) {
        retryTimer = setTimeout(connect, backoff)
        backoff = Math.min(30000, backoff * 2)
      }
    }

    pollUnread()
    connect()
    const pollTimer = setInterval(pollUnread, 60000)
    window.addEventListener('biz-msg-changed', pollUnread)
    return () => {
      alive = false
      if (retryTimer) clearTimeout(retryTimer)
      if (ctrl) ctrl.abort()
      clearInterval(pollTimer)
      window.removeEventListener('biz-msg-changed', pollUnread)
    }
  }, [hasWork, ver, me])

  return { unread: hasWork ? unread : 0, liveAlert, dismissAlert: () => setLiveAlert(null) }
}

// 侧栏折叠：用户手动切换后记住；未手动切换时 <1440 宽默认折叠到 64px
function useFold() {
  const read = () => { try { return localStorage.getItem(FOLD_KEY) } catch { return null } }
  const auto = () => typeof window !== 'undefined' && window.innerWidth < 1440
  const [fold, set] = useState(() => { const v = read(); return v == null ? auto() : v === '1' })
  useEffect(() => {
    const f = () => { if (read() == null) set(auto()) }
    window.addEventListener('resize', f); return () => window.removeEventListener('resize', f)
  }, [])
  const setFold = v => { try { localStorage.setItem(FOLD_KEY, v ? '1' : '0') } catch { /* ignore */ } set(v) }
  return [fold, setFold]
}

const ROLE_C = { admin: 'purple', jituan: 'red', quyu: 'orange', jinhu: 'blue' }

// ---------------------------------------------------------------- 顶栏
function TopBar({ fold, onFold, onCmd, unread }) {
  const go = useNavigate()
  const loc = useLocation()
  const { me, menu } = useBiz()
  const { flat, orgId, setOrgId } = useApp() || {}
  const { to: cockpit } = useCockpitTarget()
  const orgOpts = (flat || []).map(o => ({ v: String(o.id), n: (o.type === 'group' ? '【集团】' : o.type === 'plant' ? ' · ' : '【区域】') + o.name }))
  const [, , cur, curSub] = loc.pathname.split('/')
  const m = bizMenu(cur), s = m?.subs.find(x => x.code === curSub)
  const name = me.user?.name || me.user?.username || ''
  const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '')
  return <header className="biz-top">
    <div className="biz-top-l">
      <button type="button" className="biz-icon-btn" onClick={onFold} title={fold ? '展开侧栏' : '折叠侧栏'}><BizIcon n="panelToggle" s={18} /></button>
      <span className="biz-top-title">业务系统</span>
      <span className="biz-top-sep" />
      <nav className="biz-crumb" aria-label="面包屑">
        {m ? <>
          <a onClick={() => go(`/biz/${m.code}`)}>{m.name}</a>
          {s && <><BizIcon n="chevRight" s={12} className="biz-crumb-sep" /><b>{s.name}</b></>}
        </> : <b>首页</b>}
      </nav>
    </div>
    <div className="biz-top-r">
      <button type="button" className="biz-cmd" onClick={onCmd} title="搜索菜单（⌘K / Ctrl+K）">
        <BizIcon n="search" s={15} /><span>搜索功能 / 菜单</span><kbd className="biz-kbd">{isMac ? '⌘ K' : 'Ctrl K'}</kbd></button>
      <button type="button" className="biz-top-chip" onClick={() => go('/m')} title="进入移动外勤端（H5）"><BizIcon n="phone" s={15} /><span className="biz-chip-txt">外勤H5</span></button>
      <button type="button" className="biz-top-chip" onClick={() => go('/?tab=biz')} title="返回门户"><BizIcon n="home" s={15} /><span className="biz-chip-txt">门户</span></button>
      <button type="button" className="biz-top-chip biz-pri" onClick={() => go(cockpit)} title="回到驾驶舱"><BizIcon n="gauge" s={15} /><span className="biz-chip-txt">驾驶舱</span></button>
      <span className="biz-top-sep" />
      <span className="biz-top-org" title="切换组织视角"><BizIcon n="building" s={15} />
        <Select value={String(orgId || '')} onChange={v => setOrgId(v)} options={orgOpts} /></span>
      {menu('work') && <Bell unread={unread} />}
      <div className="biz-user" title={`${name} · ${me.labelName || me.roleName || ''}`}>
        <span className="biz-avatar">{(name || '用').slice(0, 1)}</span>
        <span className="biz-user-txt"><div className="biz-user-n">{name}</div>
          <span className={'biz-role-pill ' + (ROLE_C[me.label] || 'green')}>{me.labelName || me.roleName}</span></span>
      </div>
      <button type="button" className="biz-icon-btn" title="退出登录" onClick={() => { api.logout().finally(() => { localStorage.clear(); go('/login') }) }}><BizIcon n="logout" s={17} /></button>
    </div>
  </header>
}

// 铃铛：未读数 + 最近 5 条消息预览；点击即标记已读并跳转
function Bell({ unread }) {
  const go = useNavigate()
  const [open, setOpen] = useState(false)
  const [st, setSt] = useState({ list: null, error: null })
  const ref = useRef()
  useEffect(() => {
    if (!open) return
    let alive = true
    setSt(x => ({ ...x, error: null }))
    biz.get('/work/messages', { size: 5 }).then(d => alive && setSt({ list: d?.list || [], error: null })).catch(e => alive && setSt({ list: [], error: e.message }))
    const f = e => { if (ref.current && !ref.current.contains(e.target)) setOpen(false) }
    document.addEventListener('mousedown', f)
    return () => { alive = false; document.removeEventListener('mousedown', f) }
  }, [open, unread])
  useEsc(() => setOpen(false), open)
  const pick = async m => {
    setOpen(false)
    if (!m.readAt) { await biz.post(`/work/messages/${m.id}/read`).catch(() => {}); window.dispatchEvent(new Event('biz-msg-changed')) }
    go(m.link || '/biz/work/messages')
  }
  return <div className="biz-pop-wrap" ref={ref}>
    <button type="button" className={'biz-icon-btn' + (open ? ' biz-on' : '')} onClick={() => setOpen(v => !v)} title="消息通知">
      <BizIcon n="bell" s={18} />{unread > 0 && <span className="biz-bell-dot">{unread > 99 ? '99+' : unread}</span>}</button>
    {open && <div className="biz-pop">
      <div className="biz-pop-hd">消息通知{unread > 0 && <span className="biz-muted" style={{ fontWeight: 400, fontSize: 12 }}>未读 {unread}</span>}<span className="biz-sp" /></div>
      {st.list == null ? <div className="biz-loading" style={{ padding: '24px 0' }}><BizIcon n="loader" s={16} className="biz-spin" />加载中…</div>
        : st.error ? <div className="biz-alert biz-err" style={{ margin: 12 }}>{st.error}</div>
          : !st.list.length ? <Empty text="暂无消息" icon="bell" />
            : st.list.map(m => <div key={m.id} className={'biz-msg-item' + (m.readAt ? '' : ' biz-unread')} onClick={() => pick(m)}>
              <i className="biz-msg-dot" />
              <div className="biz-msg-main"><div className="biz-msg-t"><span /><span>{m.title}</span></div>
                <div className="biz-msg-s">{m.sender ? m.sender + ' · ' : ''}{fmtT(m.createdAt)}</div></div>
            </div>)}
      <div className="biz-pop-ft"><a onClick={() => { setOpen(false); go('/biz/work/messages') }}>进入消息中心</a></div>
    </div>}
  </div>
}

// ---------------------------------------------------------------- 侧栏
function SideMenu({ unread, fold }) {
  const { menu } = useBiz()
  const go = useNavigate()
  const loc = useLocation()
  const [open, setOpen] = useState({}) // 未手动展开/折叠的组：只展开当前组
  const [, , cur, curSub] = loc.pathname.split('/')
  const isOpen = code => open[code] ?? code === cur
  const clickGrp = m => fold ? go(`/biz/${m.code}`) : setOpen(o => ({ ...o, [m.code]: !isOpen(m.code) }))
  return <nav className="biz-side">
    <div className="biz-brand">
      <span className="biz-brand-logo"><BizIcon n="drop" s={18} w={2} /></span>
      <span className="biz-brand-txt"><div className="biz-brand-t">业务系统</div><div className="biz-brand-s">BUSINESS SYSTEM</div></span>
    </div>
    <div className="biz-side-scroll">
      {SECTIONS.map(sec => {
        const ms = BIZ_MENUS.filter(m => m.section === sec.code && menu(m.code))
        if (!ms.length) return null
        return <div key={sec.code}>
          <div className="biz-sec-lbl">{sec.name}</div>
          {ms.map(m => {
            const op = isOpen(m.code)
            const badge = m.code === 'work' && unread > 0 ? (unread > 99 ? '99+' : unread) : null
            return <div key={m.code}>
              <div className={'biz-nav-grp' + (op ? ' biz-open' : '') + (cur === m.code ? ' biz-cur' : '')}
                onClick={() => clickGrp(m)} title={fold ? m.name : undefined}>
                <BizIcon n={m.icon} s={18} /><span className="biz-nav-n">{m.name}</span>
                {fold && badge && <span className="biz-badge">{badge}</span>}
                <BizIcon n="chevRight" s={14} className="biz-nav-caret" /></div>
              {op && <div className="biz-nav-subs">{m.subs.map(x => <div key={x.code}
                className={'biz-nav-sub' + (cur === m.code && curSub === x.code ? ' biz-on' : '')}
                onClick={() => go(`/biz/${m.code}/${x.code}`)}><span>{x.name}</span>
                {x.wip && <span className="biz-side-wip">建设中</span>}
                {m.code === 'work' && x.code === 'messages' && badge && <span className="biz-badge">{badge}</span>}</div>)}</div>}
            </div>
          })}
        </div>
      })}
    </div>
  </nav>
}

// ---------------------------------------------------------------- ⌘K 命令面板：检索当前角色可见的全部子页
function CmdK({ onClose }) {
  const go = useNavigate()
  const { menu } = useBiz()
  const [q, setQ] = useState('')
  const [idx, setIdx] = useState(0)
  const listRef = useRef()
  useEsc(onClose)
  const all = useMemo(() => BIZ_MENUS.filter(m => menu(m.code)).flatMap(m => m.subs.map(s => ({
    key: m.code + '/' + s.code, path: `/biz/${m.code}/${s.code}`, name: s.name, grp: m.name, icon: m.icon, wip: s.wip,
    text: (m.name + ' ' + s.name + ' ' + m.code + ' ' + s.code + ' ' + (m.desc || '')).toLowerCase(),
  }))), [menu])
  const hits = useMemo(() => {
    const k = q.trim().toLowerCase()
    if (!k) return all
    const ws = k.split(/\s+/)
    return all.filter(x => ws.every(w => x.text.includes(w)))
      .sort((a, b) => (b.name.toLowerCase().includes(k) ? 1 : 0) - (a.name.toLowerCase().includes(k) ? 1 : 0))
  }, [all, q])
  useEffect(() => setIdx(0), [q])
  useEffect(() => { listRef.current?.querySelector('.biz-on')?.scrollIntoView({ block: 'nearest' }) }, [idx])
  const pick = x => { if (!x) return; onClose(); go(x.path) }
  const onKey = e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setIdx(i => Math.min(hits.length - 1, i + 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setIdx(i => Math.max(0, i - 1)) }
    else if (e.key === 'Enter') { e.preventDefault(); pick(hits[idx]) }
  }
  let lastGrp = null
  return <div className="biz-cmdk-mask" onMouseDown={e => e.target === e.currentTarget && onClose()}>
    <div className="biz-cmdk" role="dialog" aria-modal="true" aria-label="搜索菜单">
      <div className="biz-cmdk-hd"><BizIcon n="search" s={18} />
        <input autoFocus value={q} onChange={e => setQ(e.target.value)} onKeyDown={onKey} placeholder="输入功能名称，如 工单、化验、隐患…" />
        <kbd className="biz-kbd">Esc</kbd></div>
      <div className="biz-cmdk-list" ref={listRef}>
        {!hits.length && <div className="biz-cmdk-none">没有匹配「{q}」的功能</div>}
        {hits.map((x, i) => {
          const hd = x.grp !== lastGrp; lastGrp = x.grp
          return <React.Fragment key={x.key}>
            {hd && <div className="biz-cmdk-grp">{x.grp}</div>}
            <div className={'biz-cmdk-item' + (i === idx ? ' biz-on' : '')} onMouseEnter={() => setIdx(i)} onClick={() => pick(x)}>
              <span className="biz-cmdk-ic"><BizIcon n={x.icon} s={15} /></span>{x.name}
              {x.wip && <span className="biz-side-wip" style={{ marginLeft: 6 }}>建设中</span>}
              <span className="biz-cmdk-p">{x.grp} / {x.name}</span></div>
          </React.Fragment>
        })}
      </div>
      <div className="biz-cmdk-ft"><span><kbd className="biz-kbd">↑</kbd><kbd className="biz-kbd">↓</kbd> 选择</span>
        <span><kbd className="biz-kbd">Enter</kbd> 打开</span><span><kbd className="biz-kbd">Esc</kbd> 关闭</span></div>
    </div>
  </div>
}
