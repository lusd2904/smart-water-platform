// 农污驾驶舱 T25 接口（R01–R06）：接后端 /api/rural/*，列表分页复用 /api/rural
import { http, api } from '../../api'

export const ruralApi = {
  stations: params => api.rural(params),
  overview: () => http.get('/rural/overview'),
  geo: () => http.get('/rural/geo'),
  vendors: () => http.get('/rural/vendors'),
  detail: id => http.get(`/rural/stations/${id}/detail`),
  series: id => http.get(`/rural/stations/${id}/series`),
  video: id => http.get(`/rural/stations/${id}/video`),
  faultsSla: () => http.get('/rural/faults/sla'),
}
