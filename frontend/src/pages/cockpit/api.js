// 驾驶舱模块接口封装（T12 新增，不改公共 api.js；复用公共 http 拦截器：token + X-Org-ID）
import { http } from '../../api'

export const ck = {
  // 城市数字孪生
  twinSummary: () => http.get('/cockpit/twin/summary'),
  twinLayer: params => http.get('/cockpit/twin/layer', { params }),
  twinPlant: id => http.get(`/cockpit/twin/plant/${id}`),
  twinReplay: (hours = 72) => http.get('/cockpit/twin/replay', { params: { hours } }),
  pointSeries: (id, hours = 72) => http.get(`/monitor/points/${id}/series`, { params: { hours } }),
  // 经营管理
  cost: preset => http.get('/cockpit/cost', { params: { preset } }),
  // 项目建设
  projects: params => http.get('/cockpit/projects', { params }),
  projectsInit: (force = false) => http.post('/cockpit/projects/init' + (force ? '?force=1' : '')),
  // 安全监管
  safety: () => http.get('/cockpit/safety'),
  hazardUpdate: (id, body) => http.patch(`/cockpit/safety/hazards/${id}`, body),
  // T25 第 1 批：集团态势扩展。PlantIDs 由后端按登录组织过滤。
  overviewExt: () => http.get('/cockpit/overview/ext'),
  region: regionId => http.get('/cockpit/region', { params: regionId ? { regionId } : {} }),
  twinEvents: () => http.get('/cockpit/twin/events'),
  benchmarkExt: params => http.get('/cockpit/benchmark/ext', { params }),
  businessDetail: params => http.get('/cockpit/business/detail', { params }),
  safetyMap: () => http.get('/cockpit/safety/map'),
}
