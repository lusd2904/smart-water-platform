import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../api'

export default function Login() {
  const [u, setU] = useState('jituan'), [p, setP] = useState(''), [err, setErr] = useState('')
  const go = useNavigate()
  const submit = async e => {
    e.preventDefault(); setErr('')
    try {
      const r = await api.login(u, p)
      localStorage.setItem('sw_token', r.token); localStorage.setItem('sw_org', r.user.orgId)
      location.href = '/'
    } catch (x) { setErr(x.message) }
  }
  return <div style={{ position: 'absolute', inset: 0, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
    <form onSubmit={submit} className="panel" style={{ width: 420, padding: 30, gap: 16 }}>
      <div style={{ fontSize: 26, fontWeight: 900, textAlign: 'center', letterSpacing: 4, color: '#fff' }}>智慧水务AI综合管控平台</div>
      <div className="muted" style={{ textAlign: 'center', marginTop: -8 }}>苏水环境集团（演示）</div>
      <input className="ipt" value={u} onChange={e => setU(e.target.value)} placeholder="账号" />
      <input className="ipt" type="password" value={p} onChange={e => setP(e.target.value)} placeholder="密码" />
      {err && <div style={{ color: 'var(--red)' }}>{err}</div>}
      <button className="btn" style={{ padding: 10, fontSize: 16 }}>登 录</button>
      <div className="muted" style={{ fontSize: 12 }}>演示账号：jituan（集团）/ quyu（区域）/ jinhu（厂长）</div>
    </form></div>
}
