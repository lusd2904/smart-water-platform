import React, { Suspense, lazy } from 'react'
import { Navigate, Route, Routes, useLocation, useParams } from 'react-router-dom'
import ErrorBoundary from './components/ErrorBoundary'
import { ScreenFit } from './components/ui'
import Layout, { Building } from './components/Layout'
import { AppProvider, useApp } from './ctx'
import Login from './pages/Login'
import Portal from './pages/portal/Portal'
import registry from './pages/registry'
import { legacyTo } from './pages/biz/menu'

// 业务系统（浅色后台）、移动外勤 H5（/m）与公众免登录页：不套 ScreenFit，按需加载
const BizApp = lazy(() => import('./pages/biz/BizApp'))
const MobileApp = lazy(() => import('./pages/mobile/MobileApp'))
const OpenApp = lazy(() => import('./pages/open/OpenApp'))
const SectorWorkspaceShell = lazy(() => import('./pages/biz/SectorWorkspaceShell'))

function Biz() {
  const { nav1, nav2 } = useParams()
  const { pathname, search } = useLocation()
  const { nav } = useApp()
  // T22：已迁到业务系统的旧地址（数据中台、公众服务后台、排水户、人员档案、AI 配置三页）重定向，旧书签不失效
  const to = legacyTo(`/${nav1}/${nav2}`)
  if (to) return <Navigate to={to + search} replace />
  const Page = registry[`/${nav1}/${nav2}`]
  const n = nav.find(x => x.code === nav1)?.children?.find(c => c.path === `/${nav1}/${nav2}`)
  // 业务屏异常隔离放在 Layout 内部，确保顶栏与二级导航始终可用
  return (
    <Layout>
      <ErrorBoundary variant="dark" scopeName={n?.name || '驾驶舱业务屏'} resetKeys={[pathname]}>
        {Page ? <Page /> : <Building name={n?.name || '建设中'} />}
      </ErrorBoundary>
    </Layout>
  )
}

function Authed({ children }) {
  return <AppProvider>{children}</AppProvider>
}

function Screen() {
  const { pathname } = useLocation()
  return <ScreenFit><Routes>
    <Route path="/login" element={<Login />} />
    <Route path="/" element={<Authed><ErrorBoundary variant="dark" scopeName="统一门户" resetKeys={[pathname]}><Portal /></ErrorBoundary></Authed>} />
    <Route path="/workbench" element={<Navigate to={legacyTo('/workbench')} replace />} />
    <Route path="/cockpit" element={<Navigate to="/cockpit/overview" replace />} />
    <Route path="/supply" element={<Navigate to="/supply/overview" replace />} />
    <Route path="/drainage" element={<Navigate to="/drainage/twin" replace />} />
    <Route path="/wwtp" element={<Navigate to="/wwtp/twin" replace />} />
    <Route path="/rural" element={<Navigate to="/rural/rural" replace />} />
    <Route path="/hydro" element={<Navigate to="/hydro/rain" replace />} />
    <Route path="/ai" element={<Navigate to="/ai/ask" replace />} />
    <Route path="/:nav1/:nav2" element={<Authed><ErrorBoundary variant="dark" scopeName="驾驶舱模块" resetKeys={[pathname]}><Biz /></ErrorBoundary></Authed>} />
    <Route path="*" element={<Navigate to="/" replace />} />
  </Routes></ScreenFit>
}

export default function App() {
  const { pathname } = useLocation()
  return <Suspense fallback={null}><Routes>
    <Route path="/biz/*" element={<Authed><ErrorBoundary variant="light" scopeName="业务系统" resetKeys={[pathname]}><BizApp /></ErrorBoundary></Authed>} />
    <Route path="/sys" element={<Navigate to="/sys/supply" replace />} />
    <Route path="/sys/:sector/*" element={<Authed><ErrorBoundary variant="light" scopeName="独立业务子系统" resetKeys={[pathname]}><SectorWorkspaceShell /></ErrorBoundary></Authed>} />
    <Route path="/m/*" element={<Authed><ErrorBoundary variant="light" scopeName="移动外勤端" resetKeys={[pathname]}><MobileApp /></ErrorBoundary></Authed>} />
    <Route path="/open/*" element={<ErrorBoundary variant="light" scopeName="公众服务门户" resetKeys={[pathname]}><OpenApp /></ErrorBoundary>} />
    <Route path="*" element={<Screen />} />
  </Routes></Suspense>
}
