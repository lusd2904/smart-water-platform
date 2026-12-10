// 供水模块接口（T20 + T25）：/api/supply/* 与 /api/supply/t25/*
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

  // T25 第 3 批新增接口
  t25Overview: () => http.get('/supply/t25/overview'),
  rawWater: () => http.get('/supply/t25/raw-water'),
  sourceSeries: id => http.get(`/supply/t25/sources/${id}/series`),
  plantProcess: id => http.get(`/supply/t25/plants/${id}/process`),
  leakCjj92: () => http.get('/supply/t25/leak/cjj92'),
  network: () => http.get('/supply/t25/network'),
  burstAnalysis: pipeId => http.get('/supply/t25/burst-analysis', { params: pipeId ? { pipeId } : {} }),
  secondaryTanks: () => http.get('/supply/t25/secondary/tanks'),
  qualityClosure: () => http.get('/supply/t25/quality/closure'),
  dispatchEnhanced: () => http.get('/supply/t25/dispatch/enhanced'),
  dispatchSimulate: body => http.post('/supply/t25/dispatch/simulate', body),
  ruralSupply: params => http.get('/supply/t25/rural-supply', { params }),
  ruralSupplySeries: id => http.get(`/supply/t25/rural-supply/${id}/series`),
}
