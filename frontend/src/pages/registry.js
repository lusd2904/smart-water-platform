// 页面注册表：key 为二级导航 path（/一级/二级），各模块在自己的 index.js 中导出 routes
import cockpit from './cockpit/index.js'
import wwtp from './wwtp/index.js'
import drainage from './drainage/index.js'
import ai from './ai/index.js'

export default { ...cockpit, ...wwtp, ...drainage, ...ai }
