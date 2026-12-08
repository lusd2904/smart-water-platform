// 公众服务模块接口（T19）：大屏内部页走 /api/public/*（需登录，复用 http 封装：自动带 token 与 X-Org-ID）
// 诉求人/预约人的姓名、手机号由后端打码后返回，前端直接展示，不做二次处理
import { http } from '../../api'

export const papi = {
  meta: () => http.get('/public/meta'),
  // 诉求工单
  appealStats: days => http.get('/public/appeal/stats', { params: { days } }),
  appeals: params => http.get('/public/appeals', { params }),
  appeal: id => http.get(`/public/appeals/${id}`),
  appealCreate: body => http.post('/public/appeals', body),
  appealDispatch: (id, body) => http.post(`/public/appeals/${id}/dispatch`, body),
  appealHandle: (id, feedback) => http.post(`/public/appeals/${id}/handle`, { feedback }),
  appealVisit: (id, satisfaction, note) => http.post(`/public/appeals/${id}/visit`, { satisfaction, note }),
  // 信息公开
  discloseItems: () => http.get('/public/disclose/items'),
  discloseItemSave: body => http.put('/public/disclose/items', body),
  discloseRecords: params => http.get('/public/disclose/records', { params }),
  disclosePublish: (plantId, note) => http.post('/public/disclose/records', { plantId, note }),
  discloseRevoke: (id, reason) => http.post(`/public/disclose/records/${id}/revoke`, { reason }),
  // 开放日
  opendayStats: () => http.get('/public/openday/stats'),
  sessions: () => http.get('/public/openday/sessions'),
  sessionCreate: body => http.post('/public/openday/sessions', body),
  sessionUpdate: (id, status) => http.patch(`/public/openday/sessions/${id}`, { status }),
  bookings: params => http.get('/public/openday/bookings', { params }),
  bookingReview: (id, approve, note) => http.post(`/public/openday/bookings/${id}/review`, { approve, note }),
  science: () => http.get('/public/openday/science'),
  scienceSave: (id, body) => id ? http.put(`/public/openday/science/${id}`, body) : http.post('/public/openday/science', body),
}
