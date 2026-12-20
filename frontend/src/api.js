// 统一接口层：自动带 token 与当前组织（X-Org-ID），401 跳登录
import axios from 'axios'

export const http = axios.create({ baseURL: '/api', timeout: 60000 })

http.interceptors.request.use(cfg => {
  const t = localStorage.getItem('sw_token')
  if (t) cfg.headers.Authorization = 'Bearer ' + t
  const org = localStorage.getItem('sw_org')
  if (org) cfg.headers['X-Org-ID'] = org
  return cfg
})
http.interceptors.response.use(
  r => {
    if (r.data && r.data.code !== 0) return Promise.reject(new Error(r.data.msg || '请求失败'))
    return r.data.data
  },
  e => {
    if (e.response?.status === 401) { localStorage.removeItem('sw_token'); location.href = '/login' }
    return Promise.reject(new Error(e.response?.data?.msg || e.message))
  })

export const api = {
  login: (username, password) => http.post('/auth/login', { username, password }),
  logout: () => http.post('/auth/logout').catch(() => {}),
  me: () => http.get('/auth/me'),
  orgTree: () => http.get('/orgs/tree'),
  nav: () => http.get('/nav'),
  groupDashboard: () => http.get('/dashboard/group'),
  plants: () => http.get('/plants'),
  plantOverview: id => http.get(`/plants/${id}/overview`),
  plantUnits: id => http.get(`/plants/${id}/units`),
  plantDevices: (id, unitId) => http.get(`/plants/${id}/devices`, { params: { unitId } }),
  plantSeries: (id, codes, hours = 24) => http.get(`/plants/${id}/series`, { params: { codes: codes.join(','), hours } }),
  metricDefs: () => http.get('/metrics/defs'),
  metricQuery: dsl => http.post('/metrics/query', dsl),
  alarms: params => http.get('/alarms', { params }),
  alarmUpdate: (id, status) => http.patch(`/alarms/${id}`, { status }),
  workorders: params => http.get('/workorders', { params }),
  workorderCreate: w => http.post('/workorders', w),
  workorderUpdate: (id, body) => http.patch(`/workorders/${id}`, body),
  aiModels: params => http.get('/ai/models', { params }),
  aiAsk: question => http.post('/ai/ask', { question }),
  reports: () => http.get('/ai/reports'),
  reportSave: t => http.post('/ai/reports', t),
  reportRun: id => http.post(`/ai/reports/${id}/run`),
  netStats: () => http.get('/network/stats'),
  netGeo: params => http.get('/network/geo', { params }),
  zones: params => http.get('/network/zones', { params }),
  segments: params => http.get('/network/segments', { params }),
  manholes: params => http.get('/network/manholes', { params }),
  trace: id => http.get(`/network/segments/${id}/trace`),
  pumpStations: params => http.get('/pumpstations', { params }),
  outfalls: params => http.get('/outfalls', { params }),
  households: params => http.get('/households', { params }),
  rural: params => http.get('/rural', { params }),
  monitorPoints: params => http.get('/monitor/points', { params }),
  pointSeries: (id, hours = 72) => http.get(`/monitor/points/${id}/series`, { params: { hours } }),
  devices: params => http.get('/devices', { params }),
  deviceStats: () => http.get('/devices/stats'),
  deviceTelemetry: id => http.get(`/devices/${id}/telemetry`),
  deviceMaint: id => http.get(`/devices/${id}/maint`),
}

// 底图瓦片：统一走后端 /api/tiles 代理（后端拉取高德瓦片并缓存，内网/离线可用）
export const TILE_URL = () => `/api/tiles/{z}/{x}/{y}.png?token=${encodeURIComponent(localStorage.getItem('sw_token') || '')}`

// useApi：页面取数小工具
import { useEffect, useState } from 'react'
export function useApi(fn, deps = []) {
  const [state, set] = useState({ data: null, loading: true, error: null })
  useEffect(() => {
    let alive = true
    set(s => ({ ...s, loading: true }))
    fn().then(d => alive && set({ data: d, loading: false, error: null }))
      .catch(e => alive && set({ data: null, loading: false, error: e.message }))
    return () => { alive = false }
    // eslint-disable-next-line
  }, deps)
  return state
}
