// supply 模块路由：key 为二级导航 path（/supply/<子项 code，以 ext_nav.go 为准>），value 为页面组件
import Overview from './Overview.jsx'
import Source from './Source.jsx'
import Leak from './Leak.jsx'

export default {
  '/supply/overview': Overview,
  '/supply/source': Source,
  '/supply/leak': Leak,
}
