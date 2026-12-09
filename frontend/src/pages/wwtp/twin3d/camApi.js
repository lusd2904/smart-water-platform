// 三维摄像头数据（T23-T）：GET /ai/vision/cameras?plantId=，返回该厂摄像头 + 在线状态 + 24h 事件统计 + 近期识别事件
import { useEffect, useState } from 'react'
import { http } from '../../../api'

export const camApi = {
  list: plantId => http.get('/ai/vision/cameras', { params: { plantId } }),
}

// 拉取并每分钟刷新；pid 为空时不请求（返回 null）。无权限 / 接口异常时返回 []，三维场景照常显示。
export function useTwinCameras(pid, every = 60000) {
  const [list, setList] = useState(null)
  useEffect(() => {
    setList(null)
    if (!pid) return
    let alive = true
    const load = () => camApi.list(pid).then(d => { if (alive) setList(Array.isArray(d) ? d : []) }).catch(() => { if (alive) setList(l => l || []) })
    load()
    const t = setInterval(load, every)
    return () => { alive = false; clearInterval(t) }
  }, [pid])
  return list
}
