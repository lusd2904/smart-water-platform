import React from 'react'
import { useNavigate } from 'react-router-dom'

// PC 业务办理端（/biz/*）：浅色后台布局，可整页滚动，不套 ScreenFit。由 T17 填充菜单与页面。
export default function BizApp() {
  const go = useNavigate()
  return <div style={{ position: 'fixed', inset: 0, overflow: 'auto', background: '#f3f6fa', color: '#1f2d3d' }}>
    <div style={{ height: 56, display: 'flex', alignItems: 'center', padding: '0 24px', background: '#fff', borderBottom: '1px solid #e5eaf0', fontSize: 18, fontWeight: 700 }}>
      业务办理 <button style={{ marginLeft: 'auto' }} onClick={() => go('/')}>返回驾驶舱</button></div>
    <div style={{ padding: 24 }}>建设中</div>
  </div>
}
