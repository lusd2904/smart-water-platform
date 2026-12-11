// 农污板块 T25 独立入口（接管 /drainage/rural 路由，零修改 pages/drainage）
import { lazy } from 'react'

const Rural = lazy(() => import('./Rural.jsx'))

export default {
  '/drainage/rural': Rural,
}
