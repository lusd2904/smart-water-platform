// cockpit 模块路由：{ '/cockpit/xxx': Component }
import { lazy } from 'react'

const Overview = lazy(() => import('./Overview'))
const Region = lazy(() => import('./Region'))
const CityTwin = lazy(() => import('./CityTwin'))
const Benchmark = lazy(() => import('./Benchmark'))
const Business = lazy(() => import('./Business'))
const Project = lazy(() => import('./Project'))
const Safety = lazy(() => import('./Safety'))

export default {
  '/cockpit/overview': Overview,
  '/cockpit/region': Region,
  '/cockpit/city-twin': CityTwin,
  '/cockpit/benchmark': Benchmark,
  '/cockpit/business': Business,
  '/cockpit/project': Project,
  '/cockpit/safety': Safety,
}
