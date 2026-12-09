import React, { createContext, useContext, useEffect, useState } from 'react'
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

export function AppProvider({ children }) {
  const [me, setMe] = useState(null)
  const [orgs, setOrgs] = useState([])
  const [nav, setNav] = useState([])
  const [orgId, setOrgIdState] = useState(localStorage.getItem('sw_org') || '')
  const [ver, setVer] = useState(0) // 切换组织时递增，页面依赖它刷新

  useEffect(() => {
    Promise.all([api.me(), api.orgTree(), api.nav()]).then(([m, t, n]) => {
      setMe(m); setOrgs(t); setNav(liveNav(n))
      if (!localStorage.getItem('sw_org')) { localStorage.setItem('sw_org', m.rootOrg.id); setOrgIdState(String(m.rootOrg.id)) }
    }).catch(() => {})
  }, [])

  const setOrgId = id => { localStorage.setItem('sw_org', id); setOrgIdState(String(id)); setVer(v => v + 1) }
  const flat = flatten(orgs)
  const org = flat.find(o => String(o.id) === String(orgId)) || flat[0]
  const plantOrgs = flat.filter(o => o.type === 'plant')
  return <Ctx.Provider value={{ me, orgs, flat, org, orgId, setOrgId, nav, ver, plantOrgs }}>{children}</Ctx.Provider>
}
