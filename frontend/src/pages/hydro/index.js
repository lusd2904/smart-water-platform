// hydro 模块路由：key 为二级导航 path（/hydro/<子项 code，以 ext_nav.go 为准>），value 为页面组件
import Rain from './Rain.jsx'
import Reservoir from './Reservoir.jsx'
import Levee from './Levee.jsx'
import Flood from './Flood.jsx'
import Project from './Project.jsx'

export default {
  '/hydro/rain': Rain,
  '/hydro/reservoir': Reservoir,
  '/hydro/levee': Levee,
  '/hydro/flood': Flood,
  '/hydro/project': Project,
}
