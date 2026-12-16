export default async function t29n01Check({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, layers, backend] = await Promise.all([
    read('src/pages/drainage/Network.jsx'),
    read('src/pages/drainage/network/drainageNetLayers.js'),
    read('../backend/internal/handler/ext_netgeo_t29.go'),
  ])
  const require = (condition, label) => { if (!condition) throw new Error('T29-N01 契约失败：' + label) }
  require(layers.includes("http.get('/netgeo/v2/lines'") && layers.includes("http.get('/netgeo/lines'"), 'v2 接口优先并兼容旧接口回退')
  require(layers.includes('t29n01Width') && layers.includes("'trunk'") && layers.includes("'branch'"), '按管级分配线宽')
  require(layers.includes('net-direction-arrows') && layers.includes("'symbol-placement': 'line'"), '沿线流向箭头图层')
  require(page.includes("'manholes'") && page.includes('t29n01ManholesToFC'), '检查井图层接入')
  require(page.includes('DN1000+') && page.includes('DN600–800') && page.includes('DN300–400'), '雨污颜色和管级图例')
  require(backend.includes('derived_topology') && backend.includes('PlantIDs'), '拓扑来源和厂站权限隔离')
  require(!/Math\.random\s*\(/.test(layers) && !/Math\.random\s*\(/.test(page), '前端确定性渲染')
  return 'T29-N01：v2 拓扑接口、分级管线、流向箭头、检查井与确定性渲染契约通过'
}
