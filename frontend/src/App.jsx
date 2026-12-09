import React, { Suspense, lazy } from 'react'
import { Navigate, Route, Routes, useLocation, useParams } from 'react-router-dom'
import { ScreenFit } from './components/ui'
import Layout, { Building } from './components/Layout'
import { AppProvider, useApp } from './ctx'
import Login from './pages/Login'
import Portal from './pages/portal/Portal'
import registry from './pages/registry'
import { legacyTo } from './pages/biz/menu'

// 业务系统（浅色后台）与公众免登录页：不套 ScreenFit，按需加载
const BizApp = lazy(() => import('./pages/biz/BizApp'))
const OpenApp = lazy(() => import('./pages/open/OpenApp'))

function Biz() {
  const { nav1, nav2 } = useParams()
  const { search } = useLocation()
  const { nav } = useApp()
  // T22：已迁到业务系统的旧地址（数据中台、公众服务后台、排水户、人员档案、AI 配置三页）重定向，旧书签不失效
  const to = legacyTo(`/${nav1}/${nav2}`)
  if (to) return <Navigate to={to + search} replace />
  const Page = registry[`/${nav1}/${nav2}`]
  const n = nav.find(x => x.code === nav1)?.children?.find(c => c.path === `/${nav1}/${nav2}`)
  return <Layout>{Page ? <Page /> : <Building name={n?.name || '建设中'} />}</Layout>
}

function Authed({ children }) {
  if (!localStorage.getItem('sw_token')) return <Navigate to="/login" replace />
  return <AppProvider>{children}</AppProvider>
}

function Screen() {
  return <ScreenFit><Routes>
    <Route path="/login" element={<Login />} />
    <Route path="/" element={<Authed><Portal /></Authed>} />
    <Route path="/workbench" element={<Navigate to={legacyTo('/workbench')} replace />} />
    <Route path="/:nav1/:nav2" element={<Authed><Biz /></Authed>} />
    <Route path="*" element={<Navigate to="/" replace />} />
  </Routes></ScreenFit>
}

export default function App() {
  return <Suspense fallback={null}><Routes>
    <Route path="/biz/*" element={<Authed><BizApp /></Authed>} />
    <Route path="/open/*" element={<OpenApp />} />
    <Route path="*" element={<Screen />} />
  </Routes></Suspense>
}
