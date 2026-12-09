import React, { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useApp } from '../../ctx'
import { api, http } from '../../api'
import { Icon } from './icons'
import { groupNav } from '../../navGroups'
import './portal.css'

// 门户首页：顶部一级导航（驾驶舱 / 业务系统 / 公众门户，见 navGroups.js；T22 由 4 个改为 3 个）
// 驾驶舱：各驾驶舱入口环绕"数据中心"枢纽（1:1 移植 demo-design/ui/portal.html），位置按 code 固定布局；status=reserved 的置灰为"建设中"
// 其余一级：中部展示该板块的模块卡片；当前一级记在 ?tab= 上，返回时保持
const POS = {
  cockpit: [600, 140], ai: [1320, 140], drainage: [330, 440], wwtp: [1590, 440], supply: [640, 700], hydro: [1280, 700],
}
const SLOTS = [[600, 140], [1320, 140], [330, 440], [1590, 440], [640, 700], [1280, 700]]
const ICON_OF = { cockpit: 'cockpit', supply: 'water', drainage: 'drain', wwtp: 'plant', hydro: 'hydro', ai: 'ai' }
const WEEK = ['日', '一', '二', '三', '四', '五', '六']

function useParticles(ref) {
  useEffect(() => {
    const c = ref.current, x = c.getContext('2d'); c.width = 1920; c.height = 1080
    const P = [...Array(110)].map(() => ({ x: Math.random() * 1920, y: Math.random() * 1080, vx: (Math.random() - .5) * .4, vy: (Math.random() - .5) * .4, r: Math.random() * 1.8 + .4 }))
    let raf
    const f = () => {
      x.clearRect(0, 0, 1920, 1080)
      for (const p of P) {
        p.x += p.vx; p.y += p.vy
        if (p.x < 0 || p.x > 1920) p.vx *= -1
        if (p.y < 0 || p.y > 1080) p.vy *= -1
        x.fillStyle = 'rgba(90,200,255,.8)'; x.beginPath(); x.arc(p.x, p.y, p.r, 0, 7); x.fill()
      }
      for (let i = 0; i < P.length; i++) for (let j = i + 1; j < P.length; j++) {
        const d = Math.hypot(P[i].x - P[j].x, P[i].y - P[j].y)
        if (d < 130) { x.strokeStyle = `rgba(0,160,255,${(1 - d / 130) * .25})`; x.beginPath(); x.moveTo(P[i].x, P[i].y); x.lineTo(P[j].x, P[j].y); x.stroke() }
      }
      raf = requestAnimationFrame(f)
    }
    f(); return () => cancelAnimationFrame(raf)
  }, [])
}

function Header({ now }) {
  const { me, flat, org, setOrgId, ver } = useApp()
  const go = useNavigate()
  const [todo, setTodo] = useState(0)
  const [menu, setMenu] = useState(false)
  useEffect(() => { api.alarms({ status: 'open' }).then(r => setTodo(r.total)).catch(() => {}) }, [ver])
  const base = me ? me.rootOrg.path.split('/').length : 0
  const p2 = n => String(n).padStart(2, '0')
  const hp = 'M0 60H560L600 88H1320L1360 60H1920'
  return <div className="pt-hd">
    <svg className="hbar" viewBox="0 0 1920 96" preserveAspectRatio="none">
      <defs><linearGradient id="pt-hg" x1="0" x2="1"><stop offset="0" stopColor="#00a8ff" stopOpacity="0" /><stop offset=".5" stopColor="#3fd0ff" /><stop offset="1" stopColor="#00a8ff" stopOpacity="0" /></linearGradient>
        <linearGradient id="pt-hf" y1="0" y2="1"><stop offset="0" stopColor="#0a3c88" stopOpacity=".7" /><stop offset="1" stopColor="#0a3c88" stopOpacity="0" /></linearGradient></defs>
      <path d={hp} stroke="url(#pt-hg)" strokeWidth="2" fill="none" />
      <path d="M560 60L600 88H1320L1360 60L1330 4H590Z" fill="url(#pt-hf)" />
      <path d="M590 4L560 60M1330 4L1360 60" stroke="#3fd0ff" strokeOpacity=".6" />
      <path d="M640 88h640" stroke="#7fe6ff" strokeWidth="3" strokeDasharray="60 18"><animate attributeName="stroke-dashoffset" from="0" to="-156" dur="2s" repeatCount="indefinite" /></path>
      <circle r="4" fill="#fff"><animateMotion dur="5s" repeatCount="indefinite" path={hp} /></circle>
    </svg>
    <div className="title">智慧水务 AI 综合管控平台</div>
    <div className="subtitle">SMART WATER · AI INTEGRATED MANAGEMENT PLATFORM</div>
    <div className="hl"><b>{p2(now.getHours())}:{p2(now.getMinutes())}:{p2(now.getSeconds())}</b>
      <span>{now.getFullYear()}-{p2(now.getMonth() + 1)}-{p2(now.getDate())} 星期{WEEK[now.getDay()]}</span></div>
    <div className="hr">
      <select className="pt-chip" value={org?.id || ''} onChange={e => setOrgId(e.target.value)} title="切换组织视角">
        {flat.map(o => <option key={o.id} value={o.id}>{'　'.repeat(Math.max(0, o.path.split('/').length - base))}{o.name}</option>)}
      </select>
      <button className="pt-chip" onClick={() => go('/biz')} title={todo > 0 ? `${todo} 条未处理预警` : '进入业务系统办理'}>业务系统{todo > 0 && <span className="badge">{todo}</span>}</button>
      <button className="pt-chip" onClick={() => go('/ai/assistant')}>AI 助手</button>
      <div className="pt-user">
        <button className="pt-chip" onClick={() => setMenu(m => !m)}>{me?.user?.name || '用户'} ▾</button>
        {menu && <div className="pt-menu" onMouseLeave={() => setMenu(false)}>
          <div className="info">{me?.user?.username} · {me?.rootOrg?.name}</div>
          <div onClick={() => go('/biz')}>业务系统</div>
          <div onClick={() => { localStorage.clear(); go('/login') }}>退出登录</div>
        </div>}
      </div>
    </div>
  </div>
}

function SideDeco() {
  return [0, 1].map(i => <svg key={i} className={'pt-side ' + (i ? 'r' : 'l')} viewBox="0 0 120 870">
    <path d="M110 0C10 200 10 670 110 870" stroke="#1fa8ff" strokeWidth="3" fill="none" strokeOpacity=".7" />
    <path d="M90 30C20 230 20 640 90 840" stroke="#1fa8ff" strokeWidth="1" fill="none" strokeDasharray="4 8" strokeOpacity=".6" />
    <path d="M110 0C10 200 10 670 110 870" stroke="#bff" strokeWidth="4" fill="none" strokeDasharray="40 900"><animate attributeName="stroke-dashoffset" from="940" to="0" dur="3s" repeatCount="indefinite" /></path>
  </svg>)
}

export default function Portal() {
  const { nav } = useApp()
  const go = useNavigate()
  const cv = useRef()
  const [now, setNow] = useState(new Date())
  const [sp, setSp] = useSearchParams()
  useParticles(cv)
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])

  const groups = groupNav(nav)
  const cur = groups.find(g => g.code === sp.get('tab')) || groups[0]
  const isCockpit = cur === groups[0]

  const used = new Set()
  const nodes = groups[0].items.map(n => {
    let p = POS[n.code]
    if (!p || used.has(p.join())) p = SLOTS.find(s => !used.has(s.join())) || [960, 900]
    used.add(p.join())
    const off = n.status === 'reserved' || !n.children?.length
    // 集团驾驶舱在一级"驾驶舱"下显示为"驾驶舱总览"，与顶栏标题一致、避免与一级重名
    const ov = n.code === 'cockpit' ? { name: '驾驶舱总览', nameEn: 'COCKPIT OVERVIEW' } : null
    return { ...n, ...ov, x: p[0], y: p[1], off, ic: ICON_OF[n.code] || n.icon }
  })
  const enter = d => { if (!d.off) go(d.children[0].path) }

  return <div className="pt">
    <canvas ref={cv} className="pt-bg" /><div className="pt-vig" /><div className="pt-floor" /><div className="pt-scan" />
    <Header now={now} />
    <div className="pt-tabs">{groups.map(g => <button key={g.code} className={'pt-tab' + (g === cur ? ' on' : '') + (g.off ? ' off' : '')}
      onClick={() => setSp(g === groups[0] ? {} : { tab: g.code })}><Icon n={g.icon} s={20} />{g.name}</button>)}</div>
    <SideDeco />
    <div className={'pt-stage' + (isCockpit ? '' : ' dim')}>
      <div className="disc d1" /><div className="disc d2" /><div className="disc d3" /><div className="disc d4" /><div className="disc d5" />
      {isCockpit && <>
      <div className="beam" />
      <div className="core">
        <div className="hex">
          <svg viewBox="0 0 170 190">
            <defs><linearGradient id="pt-cg" y1="0" y2="1"><stop offset="0" stopColor="#5fe0ff" /><stop offset="1" stopColor="#0060ff" /></linearGradient></defs>
            <polygon points="85,6 160,48 160,142 85,184 10,142 10,48" fill="rgba(0,60,160,.55)" stroke="url(#pt-cg)" strokeWidth="3" />
            <polygon points="85,26 142,58 142,132 85,164 28,132 28,58" fill="none" stroke="#7ff" strokeOpacity=".5" strokeDasharray="6 6">
              <animateTransform attributeName="transform" type="rotate" from="0 85 95" to="360 85 95" dur="20s" repeatCount="indefinite" /></polygon>
            <g transform="translate(53,63)" stroke="#dff" fill="none" strokeWidth="2.6"><ellipse cx="32" cy="10" rx="24" ry="8" />
              <path d="M8 10v40c0 4 11 8 24 8s24-4 24-8V10M8 30c0 4 11 8 24 8s24-4 24-8" /></g>
          </svg>
          <div className="orbit" /><div className="orbit b" />
        </div>
        <div className="lab">数据中心</div><div className="en">DATA · TWIN ENGINE · AI MODELS</div>
      </div>
      <svg className="links" viewBox="0 0 1920 1080">
        <defs><linearGradient id="pt-lg"><stop offset="0" stopColor="#00c8ff" stopOpacity=".1" /><stop offset="1" stopColor="#3ff2ff" /></linearGradient>
          <filter id="pt-gl"><feGaussianBlur stdDeviation="3" /></filter></defs>
        {nodes.map((d, i) => {
          const tx = d.x, ty = d.y + 180, cx = 960, cy = 600, mx = (tx + cx) / 2, my = Math.min(ty, cy) - 60
          const p = `M${cx} ${cy} Q${mx} ${my} ${tx} ${ty}`, dur = `${2 + i * .3}s`
          return <g key={d.code}>
            <path d={p} stroke="url(#pt-lg)" strokeWidth="2" fill="none" {...(d.off ? { strokeDasharray: '4 8', opacity: .4 } : {})} />
            {!d.off && <><path d={p} stroke="#7ff" strokeWidth="3" fill="none" strokeDasharray="30 400" filter="url(#pt-gl)">
              <animate attributeName="stroke-dashoffset" from="430" to="0" dur={dur} repeatCount="indefinite" /></path>
              <circle r="4" fill="#fff"><animateMotion dur={dur} repeatCount="indefinite" path={p} /></circle></>}
          </g>
        })}
      </svg>
      {nodes.map(d => <div key={d.code} className={'node' + (d.off ? ' off' : '')} style={{ left: d.x, top: d.y }}
        onClick={() => enter(d)} title={d.off ? '预留扩展，建设中' : `进入${d.name} · ${d.children[0].name}`}>
        <div className="ped"><div className="ring r1" /><div className="ring r2" /><div className="light" />
          <div className="ico"><Icon n={d.ic} s={60} /></div></div>
        <div className="nname">{d.name}</div>
        <div className="nen">{(d.nameEn || '').toUpperCase()}</div>
        {d.off ? <span className="tag">建设中 · 预留扩展</span> : <div className="sub">{d.children.length} 个业务模块 · {d.desc}</div>}
      </div>)}
      </>}
    </div>
    {!isCockpit && <Panel g={cur} go={go} />}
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
  const card = (it, sm) => <div key={it.path} className={'pt-card' + (sm ? ' sm' : '') + (it.off || deny(it) ? ' off' : '')}
    onClick={() => open(it)} title={deny(it) ? '当前角色无此菜单权限' : it.off ? '建设中' : `进入${it.name}`}>
    <div className="ic"><Icon n={it.icon} s={sm ? 32 : 40} /></div>
    <div className="nm">{it.name}{it.tag && <span className="tg">{it.tag}</span>}
      {it.code === 'work' && unread > 0 && <span className="tg">{unread > 99 ? '99+' : unread} 未读</span>}</div>
    <div className="ds">{it.desc}</div>
  </div>
  return <div className="pt-panel">
    <div className="pt-ph"><div className="nm">{g.name}</div><div className="en">{g.en}</div><div className="ds">{g.desc}</div></div>
    {g.sections ? <div className="pt-secs">{g.sections.map(sec => <div key={sec.code} className="pt-sec">
      <div className="st">{sec.name}</div>
      <div className="pt-grid">{g.items.filter(it => it.section === sec.code).map(it => card(it, true))}</div>
    </div>)}</div>
      : g.items.length ? <div className="pt-grid">{g.items.map(it => card(it))}</div> : <div className="pt-empty">建设中 · 预留扩展</div>}
  </div>
}
