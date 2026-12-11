// hydro 模块路由：key 为二级导航 path（/hydro/<子项 code，以 ext_nav.go 为准>），value 为页面组件
import { lazy } from 'react'

const Rain = lazy(() => import('./Rain.jsx'))
const Reservoir = lazy(() => import('./Reservoir.jsx'))
const Levee = lazy(() => import('./Levee.jsx'))
const Flood = lazy(() => import('./Flood.jsx'))
const Project = lazy(() => import('./Project.jsx'))

export default {
  '/hydro/rain': Rain,
  '/hydro/reservoir': Reservoir,
  '/hydro/levee': Levee,
  '/hydro/flood': Flood,
  '/hydro/project': Project,
}
