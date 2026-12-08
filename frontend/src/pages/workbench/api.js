// 统一工作台扩展接口
import { http } from '../../api'
export const wbApi = {
  summary: () => http.get('/workbench/summary'),
  assignees: () => http.get('/workbench/assignees'),
}
