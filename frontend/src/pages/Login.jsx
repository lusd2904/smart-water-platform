// T23 登录页：左品牌区 + 右玻璃登录卡（样式见 ./login.css，全部限定在 .lg-root 下）
// 登录逻辑与旧版一致：api.login → 写 sw_token / sw_org → 跳转 '/'
import React, { useRef, useState } from 'react'
import { api } from '../api'
import { Icon } from '../components/hud'
import loginArt from './portal/assets/login-art.jpg'
import './login.css'

// 演示角色：只填入账号并聚焦密码框，不保存、不自动提交任何密码
const ROLES = [
  { u: 'jituan', t: '集团', icon: 'building' },
  { u: 'quyu', t: '区域', icon: 'map' },
  { u: 'jinhu', t: '厂长', icon: 'factory' },
]

const BADGES = [
  { icon: 'compass', t: '全网孪生感知' },
  { icon: 'spark', t: 'AI 辅助研判' },
  { icon: 'shield', t: '业务闭环协同' },
]

// 私有品牌 Logo：水滴 + 节点
function BrandLogo({ s = 52 }) {
  return <svg width={s} height={s} viewBox="0 0 48 48" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id="lg-logo-g" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0%" stopColor="#38bdf8" /><stop offset="100%" stopColor="#2dd4bf" />
      </linearGradient>
    </defs>
    <rect x="1" y="1" width="46" height="46" rx="12" fill="rgba(56,189,248,.10)" stroke="rgba(56,189,248,.35)" />
    <path d="M24 9C24 9 13 21.5 13 28.5a11 11 0 0 0 22 0C35 21.5 24 9 24 9Z" stroke="url(#lg-logo-g)" strokeWidth="2.4" fill="rgba(56,189,248,.14)" />
    <circle cx="20" cy="29" r="2.2" fill="#7dd3fc" />
    <circle cx="28" cy="26" r="2.2" fill="#5eead4" />
    <circle cx="26" cy="34" r="2.2" fill="#7dd3fc" />
    <path d="M20 29l8-3-2 8z" stroke="#bae6fd" strokeWidth="1.2" fill="none" />
  </svg>
}

// 私有图标：密码隐藏（PATHS 中没有 eyeOff）
function EyeOff({ s = 18 }) {
  return <svg width={s} height={s} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M3 3l18 18" />
    <path d="M10.6 5.1A10.5 10.5 0 0 1 12 5c6 0 10 7 10 7a17.6 17.6 0 0 1-3.2 3.9M6.6 6.6C3.8 8.4 2 12 2 12s4 7 10 7a9.6 9.6 0 0 0 5.4-1.6" />
    <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
  </svg>
}

export default function Login() {
  const [u, setU] = useState('jituan'), [p, setP] = useState(''), [err, setErr] = useState('')
  const [show, setShow] = useState(false), [busy, setBusy] = useState(false)
  const pRef = useRef(null)
  const submit = async e => {
    e.preventDefault(); setErr(''); setBusy(true)
    try {
      const r = await api.login(u, p)
      localStorage.setItem('sw_token', r.token); localStorage.setItem('sw_org', r.user.orgId)
      location.href = '/'
    } catch (x) { setErr(x.message); setBusy(false) }
  }
  const pick = r => { setU(r.u); setErr(''); pRef.current?.focus() }

  return <div className="lg-root">
    <div className="lg-bg" />
    <div className="lg-art"><img src={loginArt} alt="" /></div>

    <div className="lg-brand">
      <BrandLogo />
      <div className="lg-brand-t">
        <b>苏水环境集团</b>
        <span>SUSHUI ENVIRONMENT GROUP</span>
      </div>
    </div>

    <div className="lg-hero">
      <h1>智慧水务 AI 综合管控平台</h1>
      <p>供水 · 排水 · 污水处理 · 水利 全业务一体化数字孪生与智能管控</p>
      <div className="lg-badges">
        {BADGES.map(b => <span key={b.t} className="lg-badge"><Icon n={b.icon} s={17} c="#7dd3fc" />{b.t}</span>)}
      </div>
    </div>

    <div className="lg-copy">苏水环境集团数字化研究院 · v2.0 Dark Spatial HUD</div>

    <form className="lg-card" onSubmit={submit}>
      <div className="lg-card-h">
        <b>欢迎登录</b>
        <span>请使用平台账号登录管控平台</span>
      </div>

      <label className="lg-field">
        <span className="lg-label">账号</span>
        <span className="lg-ipt">
          <Icon n="user" s={18} c="#7f9bb8" />
          <input value={u} onChange={e => setU(e.target.value)} placeholder="请输入账号" autoComplete="username" />
        </span>
      </label>

      <label className="lg-field">
        <span className="lg-label">密码</span>
        <span className="lg-ipt">
          <Icon n="lock" s={18} c="#7f9bb8" />
          <input ref={pRef} type={show ? 'text' : 'password'} value={p} onChange={e => setP(e.target.value)} placeholder="请输入密码" autoComplete="current-password" />
          <button type="button" className="lg-eye" onClick={() => setShow(v => !v)} title={show ? '隐藏密码' : '显示密码'} aria-label={show ? '隐藏密码' : '显示密码'}>
            {show ? <EyeOff /> : <Icon n="eye" s={18} />}
          </button>
        </span>
      </label>

      <div className="lg-err" role="alert">{err ? <><Icon n="alert" s={15} c="#f87171" />{err}</> : null}</div>

      <button className="lg-submit" disabled={busy}>
        {busy ? '登录中…' : <>登 录<Icon n="arrowRight" s={18} c="#fff" /></>}
      </button>

      <div className="lg-div"><i /><span>演示角色快捷登录</span><i /></div>
      <div className="lg-roles">
        {ROLES.map(r => <button type="button" key={r.u} className={'lg-role' + (u === r.u ? ' on' : '')} onClick={() => pick(r)}>
          <Icon n={r.icon} s={16} /><span>{r.t}</span><em className="num">{r.u}</em>
        </button>)}
      </div>
      <div className="lg-tip">选择角色将自动填入演示账号，输入密码后登录</div>
    </form>
  </div>
}
