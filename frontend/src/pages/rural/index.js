// /drainage/rural 唯一入口：农污页面与 3D 统一由本模块维护。
import { lazy } from 'react'

const Rural = lazy(() => import('./Rural.jsx'))

export default {
  '/drainage/rural': Rural,
}
