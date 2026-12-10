// supply 模块路由：key 为二级导航 path，含 X46 农村供水与 X42 原水一张图直达路由
import Overview from './Overview.jsx'
import Source from './Source.jsx'
import Leak from './Leak.jsx'
import Secondary from './Secondary.jsx'
import Quality from './Quality.jsx'
import Dispatch from './Dispatch.jsx'
import RuralSupply from './RuralSupply.jsx'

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
