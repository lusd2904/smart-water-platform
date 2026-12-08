// 智能控制 / 安全应急 / 人员档案 扩展接口（后端 backend/internal/handler/ext_wwtp2.go）
import { http } from '../../../api'
export const w2api = {
  suggest: pid => http.get(`/wwtp/control/${pid}/suggest`),
  adopt: (pid, body) => http.post(`/wwtp/control/${pid}/adopt`, body),
  controlLogs: params => http.get('/wwtp/control/logs', { params }),
  safety: plantId => http.get('/wwtp/safety', { params: { plantId } }),
  gasSeries: (id, hours = 24) => http.get(`/wwtp/safety/gas/${id}/series`, { params: { hours } }),
  hazardUpdate: (id, status) => http.patch(`/wwtp/safety/hazards/${id}`, { status }),
  staff: params => http.get('/wwtp/staff', { params }),
  staffStats: params => http.get('/wwtp/staff/stats', { params }),
  roster: params => http.get('/wwtp/staff/roster', { params }),
}

// 当前用户是否有某操作权限（role.perms 逗号分隔，* 为全部）
export const hasPerm = (me, p) => {
  const s = me?.user?.role?.perms || ''
  return s === '*' || (',' + s + ',').includes(',' + p + ',')
}
export const tfmt = (s, withYear) => s ? new Date(s).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false, ...(withYear ? { year: 'numeric' } : {}), month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '--'
export const dfmt = s => s ? new Date(s).toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' }) : '--'
