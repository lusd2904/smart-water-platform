import React from 'react'
import { Navigate, Route, Routes, useParams } from 'react-router-dom'
import { ScreenFit } from './components/ui'
import Layout, { Building } from './components/Layout'
import { AppProvider, useApp } from './ctx'
import Login from './pages/Login'
import Portal from './pages/portal/Portal'
import Workbench from './pages/workbench/Workbench'
import registry from './pages/registry'

function Biz() {
  const { nav1, nav2 } = useParams()
  const { nav } = useApp()
  const Page = registry[`/${nav1}/${nav2}`]
  const n = nav.find(x => x.code === nav1)?.children?.find(c => c.path === `/${nav1}/${nav2}`)
  return <Layout>{Page ? <Page /> : <Building name={n?.name || '建设中'} />}</Layout>
}

function Authed({ children }) {
  if (!localStorage.getItem('sw_token')) return <Navigate to="/login" replace />
  return <AppProvider>{children}</AppProvider>
}

export default function App() {
  return <ScreenFit><Routes>
    <Route path="/login" element={<Login />} />
    <Route path="/" element={<Authed><Portal /></Authed>} />
    <Route path="/workbench" element={<Authed><Layout><Workbench /></Layout></Authed>} />
    <Route path="/:nav1/:nav2" element={<Authed><Biz /></Authed>} />
    <Route path="*" element={<Navigate to="/" replace />} />
  </Routes></ScreenFit>
}
