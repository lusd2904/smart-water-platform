// 设备运维模块接口（扩展接口，不改全局 api.js；后端 backend/internal/handler/ext_equipment.go）
import { http } from '../../../api'
export const eqApi = {
  phmRank: limit => http.get('/devices/phm/rank', { params: { limit } }),
  phm: id => http.get(`/devices/${id}/phm`),
  criticalCount: () => http.get('/devices', { params: { critical: 1, size: 1 } }),
  criticalFault: () => http.get('/devices', { params: { critical: 1, status: 'fault', size: 1 } }),
  // 设备 BOM
  bom: id => http.get(`/devices/${id}/bom`),
  // 备品备件
  spares: params => http.get('/equipment/spares', { params }),
  spareStats: params => http.get('/equipment/spares/stats', { params }),
  spareTxns: id => http.get(`/equipment/spares/${id}/txns`),
  spareTxn: (id, body) => http.post(`/equipment/spares/${id}/txn`, body),
  // 巡检计划与记录
  inspectPlans: params => http.get('/equipment/inspect/plans', { params }),
  inspectPlanSet: (id, status) => http.patch(`/equipment/inspect/plans/${id}`, { status }),
  inspectRecords: params => http.get('/equipment/inspect/records', { params }),
  inspectStats: params => http.get('/equipment/inspect/stats', { params }),
  inspectToWO: id => http.post(`/equipment/inspect/records/${id}/workorder`),
}
export const tfmt = s => s ? new Date(s).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '--'
export const dfmt = s => s ? new Date(s).toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' }) : '--'
