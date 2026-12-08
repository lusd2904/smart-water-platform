// 数据中台页面注册（T18）：key 为 /${nav1}/${nav2}，子项 code 与 backend ext_nav.go 一致
import Integration from './Integration'
import Asset from './Asset'
import Quality from './Quality'
import Metric from './Metric'
import Share from './Share'
import Ops from './Ops'

export default {
  '/data/integration': Integration,
  '/data/asset': Asset,
  '/data/quality': Quality,
  '/data/metric': Metric,
  '/data/share': Share,
  '/data/ops': Ops,
}
