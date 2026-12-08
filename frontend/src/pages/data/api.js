// 数据中台接口（T18）：/data/* 扩展接口；指标试算复用通用 /metrics/query
import { http, api } from '../../api'

export { api }
export const dataApi = {
  integration: () => http.get('/data/integration/overview'),
  sources: params => http.get('/data/integration/sources', { params }),
  assetOverview: () => http.get('/data/asset/overview'),
  assets: params => http.get('/data/asset/list', { params }),
  lineage: id => http.get(`/data/asset/${id}/lineage`),
  quality: () => http.get('/data/quality/overview'),
  issues: params => http.get('/data/quality/issues', { params }),
  issueUpdate: (id, body) => http.patch(`/data/quality/issues/${id}`, body),
  metric: () => http.get('/data/metric/overview'),
  share: () => http.get('/data/share/overview'),
  applies: params => http.get('/data/share/applies', { params }),
  applyUpdate: (id, body) => http.patch(`/data/share/applies/${id}`, body),
  ops: () => http.get('/data/ops/overview'),
  jobs: params => http.get('/data/ops/jobs', { params }),
}
