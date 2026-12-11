// 水利 T25 F2 接口。不改 hydro/api.js。
import { http } from '../../api'

export const hydF2 = {
  leveeDefense: () => http.get('/hydro/levee/defense'),
  forecast: () => http.get('/hydro/flood/forecast'),
  rehearsal: () => http.get('/hydro/flood/rehearsal'),
  draft: scheme => http.post('/hydro/flood/draft', { scheme }),
  profile: (hour = 0, river = '') => http.get('/hydro/flood/profile', { params: { hour, ...(river ? { river } : {}) } }),
  eco: id => http.get('/hydro/flood/eco', { params: id ? { id } : {} }),
}
