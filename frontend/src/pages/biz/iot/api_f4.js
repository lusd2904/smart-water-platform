import { http } from '../../../api'

export const f4TsStatus = () => http.get('/iot/ts/status')
export const f4Shadow = code => http.get(`/iot/devices/${encodeURIComponent(code)}/shadow`)
export const f4Linkage = id => http.get(`/iot/alarms/${id}/linkage`)
export const f4LinkageStats = () => http.get('/iot/alarms/linkage-stats')
