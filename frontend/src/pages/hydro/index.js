// hydro 模块路由：key 为二级导航 path（/hydro/<子项 code，以 ext_nav.go 为准>），value 为页面组件
import { createElement, lazy } from 'react'
import { HydroQualityBoundary } from './hydro_quality'

const Rain = lazy(() => import('./Rain.jsx'))
const Reservoir = lazy(() => import('./Reservoir.jsx'))
const Levee = lazy(() => import('./Levee.jsx'))
const Flood = lazy(() => import('./Flood.jsx'))
const Project = lazy(() => import('./Project.jsx'))

const withQuality = (Page, endpoint, emergency = false) => function HydroQualityPage() {
  return createElement(HydroQualityBoundary, { endpoint, emergency }, createElement(Page))
}

export default {
  '/hydro/rain': Rain,
  '/hydro/reservoir': withQuality(Reservoir, '/hydro/reservoir/overview'),
  '/hydro/levee': Levee,
  '/hydro/flood': withQuality(Flood, '/hydro/flood/overview', true),
  '/hydro/project': withQuality(Project, '/hydro/project/safety'),
}
