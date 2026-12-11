// ai 模块路由：{ '/ai/xxx': Component }（T11）
// T22-4：AI 模型与知识 / 智能报表 / 页面生成 已迁入 业务系统 › 基础配置（/biz/config/ai-*），旧地址由 biz/menu.js LEGACY 重定向
import { lazy } from 'react'

const Ask = lazy(() => import('./Ask'))
const Agent = lazy(() => import('./Agent'))
const Vision = lazy(() => import('./Vision'))
const Predict = lazy(() => import('./Predict'))
const Assistant = lazy(() => import('./Assistant'))

export default {
  '/ai/ask': Ask,
  '/ai/agent': Agent,
  '/ai/vision': Vision,
  '/ai/predict': Predict,
  '/ai/assistant': Assistant,
}
