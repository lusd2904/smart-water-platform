// AI 中枢模块接口（T11 扩展接口 backend/internal/handler/ext_ai.go；通用接口见 src/api.js）
import { http } from '../../api'

export const aiApi = {
  health: () => http.get('/health'),
  engine: () => http.get('/ai/engine'),
  // 问数（带越权识别、置信度、追问建议、建议动作）
  query: question => http.post('/ai/query', { question }),
  // 智能报表
  reportInit: () => http.post('/ai/reports/init'),
  reportExec: id => http.post(`/ai/reports/${id}/exec`),
  reportDelete: id => http.delete(`/ai/reports/${id}`),
  // 智能体研判
  agentAnalyze: alarmId => http.get(`/ai/agent/alarms/${alarmId}`),
  agentSign: (alarmId, body) => http.post(`/ai/agent/alarms/${alarmId}/sign`, body),
  agentReports: params => http.get('/ai/agent/reports', { params }),
  // 页面生成
  pageGen: prompt => http.post('/ai/page/gen', { prompt }),
  pages: () => http.get('/ai/pages'),
  pageSave: body => http.post('/ai/pages', body),
  pageDelete: id => http.delete(`/ai/pages/${id}`),
  // 知识库
  knowledge: params => http.get('/ai/knowledge', { params }),
  // 视觉算法
  visionOverview: () => http.get('/ai/vision/overview'),
  visionEvents: params => http.get('/ai/vision/events', { params }),
  visionEventUpdate: (id, body) => http.patch(`/ai/vision/events/${id}`, body),
  // 预测优化
  predict: (plantId, target) => http.get(`/ai/predict/${plantId}`, { params: { target } }),
  predictAccuracy: () => http.get('/ai/predict/accuracy'),
  // AI 助手
  assistant: (message, page) => http.post('/ai/assistant/chat', { message, page }),
  p5Models: () => http.get('/p5/ai/models'),
  p5Cases: () => http.get('/p5/ai/cases'),
  p5Vision: () => http.get('/p5/ai/vision'),
  p5Spatial: q => http.get('/p5/ai/spatial-search', { params: { q } }),
  predictExt: plantId => http.get('/wwtp/predict/ext', { params: { plantId } }),
  askCatalog: () => http.get('/wwtp/ask/catalog'),
}
