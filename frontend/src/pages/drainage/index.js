// drainage 模块路由：{ '/drainage/xxx': Component }
import { lazy } from 'react'

const Network = lazy(() => import('./Network.jsx'))
const Pump = lazy(() => import('./Pump.jsx'))
const Outfall = lazy(() => import('./Outfall.jsx'))
const Rural = lazy(() => import('./Rural.jsx'))
const Twin = lazy(() => import('./Twin.jsx'))
const Flood = lazy(() => import('./Flood.jsx'))
const Dispatch = lazy(() => import('./Dispatch.jsx'))

export default {
  '/drainage/twin': Twin,
  '/drainage/network': Network,
  '/drainage/pump': Pump,
  '/drainage/outfall': Outfall,
  '/drainage/rural': Rural,
  '/drainage/flood': Flood,
  '/drainage/dispatch': Dispatch,
}
