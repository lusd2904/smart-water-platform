import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { api } from './api'

// 全局上下文：当前用户、可见组织树、当前组织（切换后全站数据按该组织范围取数）
const Ctx = createContext(null)
export const useApp = () => useContext(Ctx)

// T22：已迁到业务系统的导航项（后端 status=moved，数据保留可恢复）不在驾驶舱出现
function liveNav(nav) {
  return (nav || []).filter(n => n.status !== 'moved').map(n => ({ ...n, children: (n.children || []).filter(c => c.status !== 'moved') }))
}

function flatten(nodes, out = []) {
  nodes?.forEach(n => { out.push(n); flatten(n.children, out) }); return out
}

const initErrBarStyle = {
  position: 'fixed',
  top: 14,
  left: '50%',
  transform: 'translateX(-50%)',
  zIndex: 9999,
  maxWidth: 'min(92vw, 680px)',
  display: 'flex',
  alignItems: 'center',
  gap: 12,
  padding: '10px 14px 10px 16px',
  borderRadius: 10,
  background: 'rgba(10, 22, 40, 0.88)',
  border: '1px solid rgba(248, 113, 113, 0.45)',
  boxShadow: '0 10px 30px rgba(0, 0, 0, 0.45)',
  backdropFilter: 'blur(12px)',
  WebkitBackdropFilter: 'blur(12px)',
  color: '#f1f5f9',
  fontSize: 13,
  lineHeight: 1.4,
}

const retryBtnStyle = {
  flexShrink: 0,
  padding: '4px 12px',
  borderRadius: 6,
  border: '1px solid rgba(56, 189, 248, 0.55)',
  background: 'rgba(14, 165, 233, 0.2)',
  color: '#e0f2fe',
  fontSize: 12,
  cursor: 'pointer',
  whiteSpace: 'nowrap',
}

export function AppProvider({ children }) {
  const [me, setMe] = useState(null)
  const [orgs, setOrgs] = useState([])
  const [nav, setNav] = useState([])
  const [orgId, setOrgIdState] = useState(localStorage.getItem('sw_org') || '')
  const [ver, setVer] = useState(0) // 切换组织时递增，页面依赖它刷新
  const [authed, setAuthed] = useState(false)
  const [initError, setInitError] = useState('')
  const reqSeq = useRef(0)
  const aliveRef = useRef(true)

  const reload = useCallback(() => {
    const seq = ++reqSeq.current
    setInitError('')
    return api.me().then(async m => {
      if (!aliveRef.current || seq !== reqSeq.current) return
      const [t, n] = await Promise.all([api.orgTree(), api.nav()])
      if (!aliveRef.current || seq !== reqSeq.current) return
      setMe(m); setOrgs(t); setNav(liveNav(n))
      if (!localStorage.getItem('sw_org')) {
        localStorage.setItem('sw_org', m.rootOrg.id)
        setOrgIdState(String(m.rootOrg.id))
      }
      setAuthed(true)
      setInitError('')
    }).catch(e => {
      if (!aliveRef.current || seq !== reqSeq.current) return
      setInitError(e?.message || '网络异常或服务暂不可用')
    })
  }, [])

  useEffect(() => {
    aliveRef.current = true
    reload()
    return () => { aliveRef.current = false }
  }, [reload])

  const setOrgId = id => { localStorage.setItem('sw_org', id); setOrgIdState(String(id)); setVer(v => v + 1) }
  const flat = flatten(orgs)
  const org = flat.find(o => String(o.id) === String(orgId)) || flat[0]
  const plantOrgs = flat.filter(o => o.type === 'plant')
  // 会话校验完成前仅渲染深色占位，避免未登录时子页面挂载闪烁或并发 401
  if (!authed && !initError) {
    return <div style={{ minHeight: '100vh', background: '#021028' }} />
  }
  return (
    <Ctx.Provider value={{ me, orgs, flat, org, orgId, setOrgId, nav, ver, plantOrgs, initError, reload }}>
      {initError && (
        <div role="alert" style={initErrBarStyle}>
          <span style={{ color: '#fca5a5', flexShrink: 0 }}>●</span>
          <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>初始化加载失败：{initError}</span>
          <button type="button" onClick={reload} style={retryBtnStyle}>重试</button>
        </div>
      )}
      {authed ? children : <div style={{ minHeight: '100vh', background: '#021028' }} />}
    </Ctx.Provider>
  )
}
