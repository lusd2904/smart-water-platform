// 水利 T25 第 4 批 F1。新接口只放这里，不改 hydro/api.js。
import { http } from '../../api'

export const hydF1Api = {
  defense: () => http.get('/hydro/rain/defense'),
  features: () => http.get('/hydro/reservoir/features'),
  gates: () => http.get('/hydro/reservoir/gates'),
  safety: () => http.get('/hydro/project/safety'),
  safetySeries: id => http.get(`/hydro/project/safety/points/${id}/series`),
}
