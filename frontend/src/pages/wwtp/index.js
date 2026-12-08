// wwtp 模块路由：{ '/wwtp/xxx': Component }
import Equipment from './equipment/Equipment'
// T08 孪生总览/生产运行/水质合规/污泥能源
import Twin from './twin/Twin'
import Production from './production/Production'
import Quality from './quality/Quality'
import Sludge from './sludge/Sludge'
// T10 智能控制/安全应急/人员档案
import Control from './control/Control'
import Safety from './safety/Safety'
import Staff from './staff/Staff'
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
