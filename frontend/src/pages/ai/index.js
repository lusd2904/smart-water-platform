// ai 模块路由：{ '/ai/xxx': Component }（T11）
import Ask from './Ask'
import Report from './Report'
import Models from './Models'
import Agent from './Agent'
import PageGen from './PageGen'
import Vision from './Vision'
import Predict from './Predict'
import Assistant from './Assistant'

export default {
  '/ai/models': Models,
  '/ai/ask': Ask,
  '/ai/report': Report,
  '/ai/page': PageGen,
  '/ai/agent': Agent,
  '/ai/vision': Vision,
  '/ai/predict': Predict,
  '/ai/assistant': Assistant,
}
