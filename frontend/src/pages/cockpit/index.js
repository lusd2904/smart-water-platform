// cockpit 模块路由：{ '/cockpit/xxx': Component }
import Overview from './Overview'
import Region from './Region'
import CityTwin from './CityTwin'
import Benchmark from './Benchmark'
import Business from './Business'
import Project from './Project'
import Safety from './Safety'

export default {
  '/cockpit/overview': Overview,
  '/cockpit/region': Region,
  '/cockpit/city-twin': CityTwin,
  '/cockpit/benchmark': Benchmark,
  '/cockpit/business': Business,
  '/cockpit/project': Project,
  '/cockpit/safety': Safety,
}
