// 页面注册表：key 为二级导航 path（/一级/二级），各模块在自己的 index.js 中用 lazy() 导出页面。
// 再包一层 Suspense，页面分包加载时只挡住页面本身，不把 App 整棵路由退成空白。
import React, { Suspense } from 'react'
import cockpit from './cockpit/index.js'
import wwtp from './wwtp/index.js'
import drainage from './drainage/index.js'
import ai from './ai/index.js'
import supply from './supply/index.js'
import hydro from './hydro/index.js'
import rural from './rural/index.js'
// T22：数据中台、公众服务后台已迁到业务系统（/biz/data、/biz/public），旧地址由 App.jsx 重定向

function withPageSuspense(routes) {
  const wrapped = {}
  for (const [path, Page] of Object.entries(routes)) {
    wrapped[path] = function LazyPage() {
      return React.createElement(Suspense, { fallback: null }, React.createElement(Page))
    }
  }
  return wrapped
}

cockpit['/cockpit/crossdomain'] = React.lazy(() => import('./crossdomain/Crossdomain.jsx'))
export default withPageSuspense({ ...cockpit, ...wwtp, ...drainage, ...ai, ...supply, ...hydro, ...rural })
