// 供水模块接口（T20）：/api/supply/*
import { http } from '../../api'

export const supApi = {
  perm: () => http.get('/supply/perm'),
  overview: () => http.get('/supply/overview'),
  source: () => http.get('/supply/source/overview'),
  plantSeries: id => http.get(`/supply/source/plants/${id}/series`),
  leak: () => http.get('/supply/leak/overview'),
  dma: id => http.get(`/supply/leak/dmas/${id}`),
  leakOrders: params => http.get('/supply/leak/orders', { params }),
  leakCreate: body => http.post('/supply/leak/orders', body),
  leakUpdate: (id, status, remark) => http.patch(`/supply/leak/orders/${id}`, { status, remark }),
  secondary: () => http.get('/supply/secondary/overview'),
  phSeries: id => http.get(`/supply/secondary/pumphouses/${id}/series`),
  quality: () => http.get('/supply/quality/overview'),
  qpSeries: id => http.get(`/supply/quality/points/${id}/series`),
  dispatch: () => http.get('/supply/dispatch/overview'),
  dispOrders: params => http.get('/supply/dispatch/orders', { params }),
  dispCreate: body => http.post('/supply/dispatch/orders', body),
  dispUpdate: (id, status) => http.patch(`/supply/dispatch/orders/${id}`, { status }),
}
