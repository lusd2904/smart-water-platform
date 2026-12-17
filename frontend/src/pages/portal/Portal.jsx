import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useApp } from '../../ctx'
import { api, http } from '../../api'
import { Icon, HudDropdown } from '../../components/hud'
import CockpitCommandModal from '../../components/hud/CockpitCommandModal'
import { LAST_COCKPIT_KEY } from '../../components/Layout'
import { groupNav } from '../../navGroups'
import { cockpitIcon, picIcon } from './iconMap'
import { WaterChainBar } from '../../components/waterchain'
import coreArt from './assets/portal-core.jpg'
import './portal.css'

// T23 统一门户（/，ScreenFit 1920×1080）：悬浮玻璃顶栏 + 三态胶囊（驾驶舱 / 业务系统 / 公众门户，见 navGroups.js）
// 驾驶舱：中央晶体 AI 光枢，两侧 6 张玻璃卡用贝塞尔连线连到中心；status=reserved 或无子页的置灰为「建设中」
// 其余一级：模块卡片；当前一级记在 ?tab= 上，返回时保持。样式全部限定在 .pt 下（./portal.css）
const W = 326, H = 108
const CORE = { x: 960, y: 560 }
const POS = {
  cockpit: [330, 292], drainage: [230, 512], supply: [330, 732],
  ai: [1264, 292], wwtp: [1364, 512], hydro: [1264, 732],
}
const SLOTS = Object.values(POS)
const WEEK = ['日', '一', '二', '三', '四', '五', '六']
const p2 = n => String(n).padStart(2, '0')

// 私有品牌 Logo：水滴 + 节点
function BrandLogo({ s = 40 }) {
  return <svg width={s} height={s} viewBox="0 0 48 48" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id="pt-logo-g" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0%" stopColor="#38bdf8" /><stop offset="100%" stopColor="#2dd4bf" />
      </linearGradient>
    </defs>
    <rect x="1" y="1" width="46" height="46" rx="12" fill="rgba(56,189,248,.10)" stroke="rgba(56,189,248,.35)" />
    <path d="M24 9C24 9 13 21.5 13 28.5a11 11 0 0 0 22 0C35 21.5 24 9 24 9Z" stroke="url(#pt-logo-g)" strokeWidth="2.4" fill="rgba(56,189,248,.14)" />
    <circle cx="20" cy="29" r="2.2" fill="#7dd3fc" /><circle cx="28" cy="26" r="2.2" fill="#5eead4" /><circle cx="26" cy="34" r="2.2" fill="#7dd3fc" />
    <path d="M20 29l8-3-2 8z" stroke="#bae6fd" strokeWidth="1.2" fill="none" />
  </svg>
}

function Clock() {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  return <span className="num">{p2(now.getHours())}:{p2(now.getMinutes())}:{p2(now.getSeconds())}
    <i className="sep" />{now.getFullYear()}-{p2(now.getMonth() + 1)}-{p2(now.getDate())} 星期{WEEK[now.getDay()]}</span>
}

function UserMenu({ me, go }) {
  const [open, setOpen] = useState(false), ref = useRef()
  useEffect(() => {
    if (!open) return
    const f = e => { if (!ref.current?.contains(e.target)) setOpen(false) }
    const k = e => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', f); document.addEventListener('keydown', k)
    return () => { document.removeEventListener('mousedown', f); document.removeEventListener('keydown', k) }
  }, [open])
  const name = me?.user?.name || '用户'
  return <div className="pt-user" ref={ref}>
    <button className={'hud-pill pt-user-btn' + (open ? ' active' : '')} onClick={() => setOpen(v => !v)}>
      <span className="hud-avatar pt-av">{name.slice(0, 1)}</span><span>{name}</span>
      <Icon n="chevDown" s={13} style={{ opacity: .7, transform: open ? 'rotate(180deg)' : null, transition: 'transform .15s' }} />
    </button>
    {open && <div className="pt-menu">
      <div className="info"><b>{name}</b><span>{me?.user?.username} · {me?.rootOrg?.name}</span></div>
      <button onClick={() => go('/biz')}><Icon n="grid" s={15} />业务系统</button>
      <button className="danger" onClick={() => { localStorage.clear(); go('/login') }}><Icon n="logout" s={15} />退出登录</button>
    </div>}
  </div>
}

function Header({ groups, cur, onTab, cmdOpen, onOpenCmd }) {
  const { me, flat, org, setOrgId, ver } = useApp()
  const go = useNavigate()
  const [todo, setTodo] = useState(0)
  useEffect(() => { api.alarms({ status: 'open' }).then(r => setTodo(r.total)).catch(() => {}) }, [ver])
  const base = me?.rootOrg?.path ? me.rootOrg.path.split('/').length : 0
  const orgItems = (flat || []).map(o => ({ k: o.id, t: o.name, indent: Math.max(0, o.path.split('/').length - base) }))
  return <header className="pt-hd">
    <div className="pt-brand">
      <BrandLogo />
      <div className="pt-brand-t"><b>智慧水务 AI 综合管控平台</b><Clock /></div>
    </div>
    <nav className="pt-seg">
      {groups.map(g => <button key={g.code} className={'item' + (g === cur ? ' on' : '')} onClick={() => onTab(g)}
        title={g.code === 'biz' && todo > 0 ? `${todo} 条未处理预警` : g.desc}>
        <Icon n={picIcon(g.icon)} s={16} />{g.name}
        {g.code === 'biz' && todo > 0 && <span className="mini-dot num">{todo > 99 ? '99+' : todo}</span>}
      </button>)}
    </nav>
    <div className="pt-right">
      <button type="button" className={'hud-pill hud-cmd-trigger pt-cmd-btn' + (cmdOpen ? ' active' : '')}
        onClick={onOpenCmd} aria-expanded={cmdOpen} aria-haspopup="dialog"
        aria-keyshortcuts="Meta+k Control+k Alt+k"
        title="全局指挥快搜（⌘K / Ctrl+K / Alt+K）">
        <Icon n="search" s={14} /><span>全局指挥快搜</span><kbd className="hud-cmd-kbd">⌘K</kbd>
      </button>
      <button type="button" className="hud-pill pt-open-btn" onClick={() => go('/open')}
        title="进入免登录市民公众门户（/open）：出水水质公开、开放日预约、投诉建议">
        <Icon n="eye" s={14} c="#6ee7b7" /><span>市民公众门户</span>
      </button>
      <HudDropdown value={org?.id ?? ''} items={orgItems} onChange={k => setOrgId(String(k))}
        icon="building" align="right" menuWidth={260} title="切换组织视角" label={org?.name} />
      <button className="hud-pill ai-btn" onClick={() => go('/ai/assistant')}><Icon n="spark" s={15} c="#7dd3fc" /><span>AI 助手</span></button>
      <UserMenu me={me} go={go} />
    </div>
  </header>
}

// 卡片边缘 → 中心光枢的贝塞尔连线
function linkOf(d) {
  const left = d.x + W / 2 < CORE.x, sy = d.y + H / 2, sx = left ? d.x + W : d.x
  const tx = left ? CORE.x - 134 : CORE.x + 134
  const ty = CORE.y + Math.max(-44, Math.min(44, (sy - CORE.y) * 0.2))
  const k = tx - sx
  return { p: `M ${sx} ${sy} C ${sx + k * 0.5} ${sy}, ${tx - k * 0.35} ${ty}, ${tx} ${ty}`, sx, sy }
}

export default function Portal() {
  const { nav, ver } = useApp()
  const go = useNavigate()
  const [sp, setSp] = useSearchParams()
  const [plants, setPlants] = useState(null)
  const [cmdOpen, setCmdOpen] = useState(false)

  // 门户全局指挥快搜快捷键（监听 window，兼容真实按键与合成 KeyboardEvent）
  useEffect(() => {
    const onKeyDown = e => {
      if (e.defaultPrevented || e.isComposing || e.repeat) return
      if (e.key?.toLowerCase() !== 'k') return
      if (!e.metaKey && !e.ctrlKey && !e.altKey) return
      const target = e.target
      const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
      const inCmdModal = Boolean(target?.closest?.('.hud-cmd-dialog'))
      if (typing && !inCmdModal) return
      e.preventDefault()
      setCmdOpen(v => !v)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  useEffect(() => {
    let alive = true
    api.plants().then(r => {
      const n = Array.isArray(r) ? r.length : Array.isArray(r?.list) ? r.list.length : Array.isArray(r?.items) ? r.items.length : null
      if (alive) setPlants(n)
    }).catch(() => alive && setPlants(null))
    return () => { alive = false }
  }, [ver])

  const groups = groupNav(nav)
  const cur = groups.find(g => g.code === sp.get('tab')) || groups[0]
  const isCockpit = cur === groups[0]
  const onTab = g => setSp(g === groups[0] ? {} : { tab: g.code })

  const used = new Set()
  const nodes = []
  groups[0].items.forEach(n => {
    let p = POS[n.code]
    if (!p || used.has(p.join())) p = SLOTS.find(s => !used.has(s.join()))
    if (!p) return // 超过 6 个入口时不在环绕布局里显示（当前 nav 为 6 个）
    used.add(p.join())
    const off = n.status === 'reserved' || !n.children?.length
    // 集团驾驶舱在一级"驾驶舱"下显示为"驾驶舱总览"，避免与一级重名
    const ov = n.code === 'cockpit' ? { name: '驾驶舱总览', nameEn: 'COCKPIT OVERVIEW' } : null
    nodes.push({ ...n, ...ov, x: p[0], y: p[1], off, ic: cockpitIcon(n) })
  })
  const enter = d => { if (!d.off) go(d.children[0].path) }
  const metaOf = d => {
    if (d.off) return '建设中 · 预留扩展'
    const mods = `${d.children.length} 个模块`
    if (d.code === 'cockpit' && plants != null) return `${plants} 座厂站 · ${mods}`
    return d.desc ? `${mods} · ${d.desc}` : mods
  }

  // 继续上次驾驶舱：Layout 在 sessionStorage 记录的最近一次驾驶舱地址，能在 nav 中找到才显示
  const last = useMemo(() => { try { return sessionStorage.getItem(LAST_COCKPIT_KEY) } catch { return null } }, [])
  const lastLabel = useMemo(() => {
    if (!last || last === '/') return null
    const pn = last.split('?')[0]
    for (const n of nav || []) for (const c of n.children || []) {
      if (c.path && (pn === c.path || pn.startsWith(c.path + '/'))) return `${n.code === 'cockpit' ? '驾驶舱总览' : n.name} · ${c.name}`
    }
    return null
  }, [last, nav])

  return <div className="pt">
    <div className="pt-bg" />
    <Header groups={groups} cur={cur} onTab={onTab} cmdOpen={cmdOpen} onOpenCmd={() => setCmdOpen(v => !v)} />

    {isCockpit ? <>
      <WaterChainBar variant="drawer" />
      {lastLabel && <button className="pt-resume" onClick={() => go(last)} title={last}>
        <Icon n="clock" s={15} c="#7dd3fc" /><span>继续上次驾驶舱</span><b>{lastLabel}</b><Icon n="arrowRight" s={15} />
      </button>}

      <div className="pt-core" style={{ left: CORE.x - 200, top: CORE.y - 200 }}><img src={coreArt} alt="" /></div>

      <svg className="pt-links" viewBox="0 0 1920 1080" aria-hidden="true">
        <defs>
          <linearGradient id="pt-lk-l" x1="0" x2="1"><stop offset="0%" stopColor="#38bdf8" stopOpacity=".85" /><stop offset="100%" stopColor="#2dd4bf" stopOpacity=".3" /></linearGradient>
          <linearGradient id="pt-lk-r" x1="1" x2="0"><stop offset="0%" stopColor="#38bdf8" stopOpacity=".85" /><stop offset="100%" stopColor="#2dd4bf" stopOpacity=".3" /></linearGradient>
        </defs>
        {nodes.map((d, i) => {
          const { p, sx, sy } = linkOf(d), left = d.x + W / 2 < CORE.x
          return <g key={d.code} className={d.off ? 'off' : ''}>
            <path d={p} fill="none" stroke={`url(#pt-lk-${left ? 'l' : 'r'})`} strokeWidth="1.6" strokeDasharray={d.off ? '4 8' : null} />
            {!d.off && <path d={p} fill="none" stroke="#bae6fd" strokeWidth="2" strokeDasharray="18 420" className="flow" style={{ animationDuration: `${3 + i * .35}s` }} />}
            <circle cx={sx} cy={sy} r="4" fill={d.off ? '#475569' : '#7dd3fc'} />
          </g>
        })}
      </svg>

      {nodes.map(d => <button key={d.code} className={'pt-node' + (d.off ? ' off' : '')} style={{ left: d.x, top: d.y }}
        onClick={() => enter(d)} title={d.off ? '预留扩展，建设中' : `进入${d.name} · ${d.children[0].name}`}>
        <span className="ico"><Icon n={d.ic} s={28} /></span>
        <span className="tx">
          <b>{d.name}</b>
          <span className="meta"><i className={'dot' + (d.off ? ' off' : '')} /><em>{metaOf(d)}</em></span>
        </span>
        {!d.off && <Icon n="chevRight" s={16} className="arr" />}
      </button>)}

      <div className="pt-core-label"><b>数据与 AI 孪生引擎</b><span>DATA · TWIN · AI ENGINE</span></div>
    </> : <Panel g={cur} go={go} />}

    <div className="pt-guide" role="region" aria-label="快捷导航与快捷键提示">
      <button type="button" className="pt-guide-chip is-cmd" onClick={() => setCmdOpen(true)}
        title="打开全局指挥快搜面板（⌘K / Ctrl+K / Alt+K）">
        <Icon n="search" s={12} c="#7dd3fc" />
        <kbd className="hud-cmd-kbd">⌘K</kbd>
        <span>全局指挥快搜 · 跨屏秒级直达</span>
      </button>
      <span className="pt-guide-sep" aria-hidden="true" />
      <span className="pt-guide-item" title="进入驾驶舱大屏后，按 / 或 Ctrl+K 唤起底部 AI 副驾驶提问条">
        <kbd className="hud-cmd-kbd">/</kbd>
        <span>大屏内呼出 AI 副驾驶</span>
      </span>
      <span className="pt-guide-sep" aria-hidden="true" />
      <span className="pt-guide-item">
        <kbd className="hud-cmd-kbd">Esc</kbd>
        <span>关闭弹窗 / 抽屉</span>
      </span>
      <span className="pt-guide-sep" aria-hidden="true" />
      <button type="button" className="pt-guide-chip" onClick={() => go('/cockpit/crossdomain')}
        title="直达跨域一张图联合态势大屏">
        <Icon n="map" s={12} c="#5eead4" />
        <span>跨域一张图</span>
      </button>
      <button type="button" className="pt-guide-chip" onClick={() => go('/open')}
        title="进入免登录市民公众门户（/open）">
        <Icon n="eye" s={12} c="#6ee7b7" />
        <span>市民公众门户 (/open)</span>
      </button>
    </div>

    <CockpitCommandModal open={cmdOpen} onClose={() => setCmdOpen(false)} />
  </div>
}

// 非驾驶舱一级：模块卡片。业务系统按 4 段展示 12 组，按 /api/biz/me 的菜单权限置灰；公众门户新窗口打开
function Panel({ g, go }) {
  const [perm, setPerm] = useState(null)
  const [unread, setUnread] = useState(0)
  useEffect(() => {
    if (!g.sections) return
    let alive = true
    http.get('/biz/me').then(m => {
      if (!alive) return
      const ms = m?.menus || []
      setPerm(new Set(ms))
      if (ms.includes('work')) http.get('/biz/work/messages', { params: { unread: 1, size: 1 } }).then(d => alive && setUnread(d?.unread || 0)).catch(() => {})
    }).catch(() => alive && setPerm(new Set()))
    return () => { alive = false }
  }, [g.code])
  const deny = it => !!(g.sections && perm && !perm.has(it.code))
  const open = it => { if (it.off || deny(it)) return; it.external ? window.open(it.path, '_blank') : go(it.path) }
  const card = it => {
    const dn = deny(it), dis = it.off || dn
    return <button type="button" key={it.path} className={'pt-card' + (dis ? ' off' : '')}
      onClick={() => open(it)} title={dn ? '当前角色无此菜单权限' : it.off ? '建设中' : it.external ? `新窗口打开${it.name}` : `进入${it.name}`}>
      <span className="ic"><Icon n={picIcon(it.icon)} s={24} /></span>
      <span className="tx">
        <span className="nm"><b>{it.name}</b>
          {it.tag && <span className="tg">{it.tag}</span>}
          {it.code === 'work' && unread > 0 && <span className="tg red num">{unread > 99 ? '99+' : unread} 未读</span>}
          {dn && <span className="tg gray"><Icon n="lock" s={11} />无权限</span>}
        </span>
        <span className="ds">{it.desc}</span>
      </span>
      {!dis && <Icon n={it.external ? 'arrowRight' : 'chevRight'} s={16} className="arr" />}
    </button>
  }
  return <div className="pt-panel">
    <div className="pt-ph">
      <span className="ic"><Icon n={picIcon(g.icon)} s={26} /></span>
      <div className="t"><b>{g.name}</b><span>{g.en}</span></div>
      <div className="ds">{g.desc}</div>
      {g.code === 'biz' && <button className="hud-btn" onClick={() => go('/biz')}>进入业务系统<Icon n="arrowRight" s={15} /></button>}
    </div>
    {g.sections ? <div className="pt-secs">{g.sections.map(sec => {
      const its = g.items.filter(it => it.section === sec.code)
      return <section key={sec.code} className="pt-sec">
        <div className="st"><i />{sec.name}<em className="num">{its.length}</em></div>
        {its.length ? <div className="pt-grid">{its.map(card)}</div> : <div className="pt-empty sm">建设中 · 预留扩展</div>}
      </section>
    })}</div>
      : g.items.length ? <div className="pt-grid solo">{g.items.map(card)}</div> : <div className="pt-empty">建设中 · 预留扩展</div>}
  </div>
}
