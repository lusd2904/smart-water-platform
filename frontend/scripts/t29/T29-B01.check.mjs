// T29-B01：双主线总览、跨域回放参数与全局面包屑契约。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [api, panel, page, breadcrumb, hud] = await Promise.all([
    read('src/pages/crossdomain/api.js'),
    read('src/pages/crossdomain/BusinessLinePanel.jsx'),
    read('src/pages/crossdomain/Crossdomain.jsx'),
    read('src/components/waterchain/GlobalChainBreadcrumb.jsx'),
    read('src/components/hud/ChainBreadcrumb.jsx'),
  ])
  const require = (condition, message) => { if (!condition) throw new Error('T29-B01：' + message) }

  require(api.includes("http.get('/bizline/overview'") && api.includes("http.get('/bizline/scenarios'"), '缺少业务线只读接口调用')
  require(panel.includes('overview?.physicalStages') && panel.includes('overview?.opsStages'), '两条主线必须分别使用接口节点')
  require(panel.includes('crossdomainApi.bizlineOverview') && panel.includes('crossdomainApi.bizlineScenarios'), '总览应从业务线接口取数')
  require(panel.includes("event,") && panel.includes("eventSource:") && panel.includes("scenario:") && panel.includes("step:"), '场景跳转未携带事件与步骤上下文')
  require(panel.includes('stage.recordCountMeta') && panel.includes('近期实测') && panel.includes('台账记录待核验'), '节点记录数或采样数据口径没有在界面说明')
  require(panel.includes("get('event')") && panel.includes("returnParams.set('event'"), '回放返回地址没有保留选中事件')
  require(panel.includes('setOverview(null)') && panel.includes('setScenarioData(null)'), '切换授权范围必须清理上一范围结果')
  require(page.includes('<BusinessLinePanel') && page.includes('setBusinessLineOpen(true)'), '跨域总览入口没有挂载在既有页面')
  require(breadcrumb.includes("http.get('/bizline/overview'") && breadcrumb.includes('上游：') && breadcrumb.includes('下游：'), '全局面包屑未读取节点状态或上下游路由')
  require(breadcrumb.includes("safeChainReturnPath(params.get('from'))"), '面包屑跳转未保留回放来源')
  require(hud.includes("export { default as GlobalChainBreadcrumb }"), 'HUD 公共导出缺少全局链路组件')
  return 'T29-B01 双主线、范围切换、来源展示、场景上下文与面包屑契约检查通过'
}
