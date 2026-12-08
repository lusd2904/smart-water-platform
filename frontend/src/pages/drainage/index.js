// drainage 模块路由：{ '/drainage/xxx': Component }
import Network from './Network.jsx'
import Pump from './Pump.jsx'
import Household from './Household.jsx'
import Outfall from './Outfall.jsx'
import Rural from './Rural.jsx'
import Twin from './Twin.jsx'
import Flood from './Flood.jsx'
import Dispatch from './Dispatch.jsx'

export default {
  '/drainage/twin': Twin,
  '/drainage/network': Network,
  '/drainage/pump': Pump,
  '/drainage/household': Household,
  '/drainage/outfall': Outfall,
  '/drainage/rural': Rural,
  '/drainage/flood': Flood,
  '/drainage/dispatch': Dispatch,
}
