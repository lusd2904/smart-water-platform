// ai 模块路由：{ '/ai/xxx': Component }（T11）
// T22-4：AI 模型与知识 / 智能报表 / 页面生成 已迁入 业务系统 › 基础配置（/biz/config/ai-*），旧地址由 biz/menu.js LEGACY 重定向
import Ask from './Ask'
import Agent from './Agent'
import Vision from './Vision'
import Predict from './Predict'
import Assistant from './Assistant'

export default {
  '/ai/ask': Ask,
  '/ai/agent': Agent,
  '/ai/vision': Vision,
  '/ai/predict': Predict,
  '/ai/assistant': Assistant,
}
