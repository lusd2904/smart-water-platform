// 水利模块接口（T21）：/api/hydro/*
import { http } from '../../api'

export const hydApi = {
  perm: () => http.get('/hydro/perm'),
  rain: () => http.get('/hydro/rain/overview'),
  stationSeries: id => http.get(`/hydro/rain/stations/${id}/series`),
  reservoir: () => http.get('/hydro/reservoir/overview'),
  resSeries: id => http.get(`/hydro/reservoir/reservoirs/${id}/series`),
  levee: () => http.get('/hydro/levee/overview'),
  leveeSeries: id => http.get(`/hydro/levee/levees/${id}/series`),
  hazards: params => http.get('/hydro/levee/hazards', { params }),
  hazCreate: body => http.post('/hydro/levee/hazards', body),
  hazUpdate: (id, status, remark) => http.patch(`/hydro/levee/hazards/${id}`, { status, remark }),
  flood: () => http.get('/hydro/flood/overview'),
  jointFlood: () => http.get('/hydro/flood/joint'),
  jointFloodRehearsal: () => http.post('/hydro/flood/joint/rehearsal'),
  floodLaunch: body => http.post('/hydro/flood/responses', body),
  floodUpdate: (id, body) => http.patch(`/hydro/flood/responses/${id}`, body),
  project: () => http.get('/hydro/project/overview'),
  y11: () => http.get('/hydro/project/y11'),
}
