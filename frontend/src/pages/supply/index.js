// supply 模块路由：key 为二级导航 path，含 X46 农村供水与 X42 原水一张图直达路由
import { lazy } from 'react'

const Overview = lazy(() => import('./Overview.jsx'))
const Source = lazy(() => import('./Source.jsx'))
const Leak = lazy(() => import('./Leak.jsx'))
const Secondary = lazy(() => import('./Secondary.jsx'))
const Quality = lazy(() => import('./Quality.jsx'))
const Dispatch = lazy(() => import('./Dispatch.jsx'))
const RuralSupply = lazy(() => import('./RuralSupply.jsx'))

export default {
  '/supply/overview': Overview,
  '/supply/source': Source,
  '/supply/raw': Source,
  '/supply/leak': Leak,
  '/supply/secondary': Secondary,
  '/supply/quality': Quality,
  '/supply/dispatch': Dispatch,
  '/supply/rural-supply': RuralSupply,
}
