// wwtp 模块路由：{ '/wwtp/xxx': Component }
import { lazy } from 'react'

const Equipment = lazy(() => import('./equipment/Equipment'))
// T08 孪生总览/生产运行/水质合规/污泥能源
const Twin = lazy(() => import('./twin/Twin'))
const Production = lazy(() => import('./production/Production'))
const Quality = lazy(() => import('./quality/Quality'))
const Sludge = lazy(() => import('./sludge/Sludge'))
// T10 智能控制/安全应急/人员档案
const Control = lazy(() => import('./control/Control'))
const Safety = lazy(() => import('./safety/Safety'))
const Staff = lazy(() => import('./staff/Staff'))
export default {
  '/wwtp/twin': Twin,
  '/wwtp/production': Production,
  '/wwtp/quality': Quality,
  '/wwtp/sludge': Sludge,
  '/wwtp/equipment': Equipment,
  '/wwtp/control': Control,
  '/wwtp/safety': Safety,
  '/wwtp/staff': Staff,
}
