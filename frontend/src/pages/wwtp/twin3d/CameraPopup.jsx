// 三维摄像头弹窗（T23-T）：只读视图。HUD 玻璃风格、标题栏可拖动、16:9 画面。
// 有 streamUrl 时用 <video> 原生播放（mp4 / webm / 浏览器原生 HLS），播放失败回落为模拟画面；
// 无 streamUrl 时由 world.renderCamView 复用主 renderer 从镜头位置离屏渲染，约 15fps，不新开 WebGL 上下文。
// OSD：编号、名称、实时时间、REC；待处理事件的 bbox（0–1 比例 [x,y,w,h]）叠加为识别框。不放任何写操作。
import React, { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Icon } from '../../../components/hud'
import { C } from './core/palette.js'

const ST = { pending: '待处理', confirmed: '已确认', false: '误报' }
const LV = { 1: '低', 2: '中', 3: '高' }
const FPS = 15, VW = 480, VH = 270   // T23 性能：模拟画面 480×270 离屏出图，弹窗内按 CSS 缩放显示
const pad = n => String(n).padStart(2, '0')
const osdTime = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
const shortTime = t => { const d = new Date(t); return isNaN(d) ? '' : `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}` }
function parseBox(s) {
  try {
    const a = typeof s === 'string' ? JSON.parse(s) : s
    if (!Array.isArray(a) || a.length !== 4 || !a.every(v => typeof v === 'number' && isFinite(v))) return null
    const [x, y, w, h] = a.map(v => Math.min(1, Math.max(0, v)))
    return w > 0 && h > 0 ? { x, y, w: Math.min(w, 1 - x), h: Math.min(h, 1 - y) } : null
  } catch (e) { return null }
}
export const alarmHref = e => (e?.alarmId ? `/biz/work/alarms?id=${e.alarmId}` : '/biz/work/alarms')

export default function CameraPopup({ cam, getWorld, onClose }) {
  const ref = useRef(null), cvs = useRef(null)
  const [pos, setPos] = useState(null) // null：初始位置由 CSS 决定（B 范式下 twin.css 避开 HUD），拖动后改用内联坐标
  const [now, setNow] = useState(() => new Date())
  const [vidErr, setVidErr] = useState(false)
  const online = !!cam.online
  const useVideo = online && !!cam.streamUrl && !vidErr
  const sim = online && !useVideo

  useEffect(() => { setVidErr(false) }, [cam.id, cam.streamUrl])
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  // Esc 关闭
  useEffect(() => { const k = e => { if (e.key === 'Escape') onClose?.() }; window.addEventListener('keydown', k); return () => window.removeEventListener('keydown', k) }, [onClose])
  // 模拟画面：交给三维主循环在主画面渲染后同帧离屏出图（约 10fps），不在定时器里单独驱动 WebGL
  useEffect(() => {
    if (!sim) return
    const w = getWorld(), c = cvs.current; if (!w || !c) return
    if (w.attachCamView) { w.attachCamView(cam.id, c); return () => w.detachCamView(c) }
    const iv = setInterval(() => { if (!document.hidden) try { w.renderCamView(cam.id, c) } catch (e) { /* ignore */ } }, 1000 / FPS)
    return () => clearInterval(iv)
  }, [sim, cam.id])

  // 拖动：按舞台实际缩放换算位移，并限制在舞台内
  const drag = e => {
    if (e.button !== 0 || e.target.closest('button,a')) return
    const el = ref.current, p = el?.offsetParent; if (!p) return
    const sc = p.getBoundingClientRect().width / (p.clientWidth || 1) || 1
    const sx = e.clientX, sy = e.clientY, x0 = el.offsetLeft, y0 = el.offsetTop
    const mv = ev => setPos({
      x: Math.max(0, Math.min(p.clientWidth - el.offsetWidth, x0 + (ev.clientX - sx) / sc)),
      y: Math.max(+(p.dataset.minTop || 0), Math.min(p.clientHeight - el.offsetHeight, y0 + (ev.clientY - sy) / sc)),
    })
    const up = () => { window.removeEventListener('pointermove', mv); window.removeEventListener('pointerup', up) }
    window.addEventListener('pointermove', mv); window.addEventListener('pointerup', up); e.preventDefault()
  }

  const recent = cam.recent || []
  const boxes = online ? recent.filter(e => e.status === 'pending').map(e => ({ e, b: parseBox(e.bbox) })).filter(x => x.b) : []
  const todo = recent.find(e => e.status === 'pending' && e.alarmId) || recent.find(e => e.alarmId)
  const algos = (cam.algoNames?.length ? cam.algoNames : cam.algos) || []
  const conf = v => (v == null ? '' : (v * 100).toFixed(0) + '%')

  return <div ref={ref} className="t3-cam" style={pos ? { left: pos.x, top: pos.y } : undefined}>
    <div className="t3-cam-hd" onPointerDown={drag}>
      <i className={'t3-cam-st ' + (!online ? 'off' : cam.pending24h > 0 ? 'alarm' : 'on')} />
      <b className="nm" title={cam.name}>{cam.name}</b>
      <span className="code num">{cam.code}</span>
      <span className={'t3-cam-tag ' + (online ? 'on' : 'off')}>{online ? '在线' : '离线'}</span>
      <button className="x" onClick={onClose} title="关闭"><Icon n="x" s={14} /></button>
    </div>
    <div className="t3-cam-view">
      {useVideo && <video key={cam.streamUrl} src={cam.streamUrl} autoPlay muted loop playsInline onError={() => setVidErr(true)} />}
      {sim && <canvas ref={cvs} width={VW} height={VH} />}
      {!online && <div className="t3-cam-off"><b>设备离线</b><small className="num">{cam.code} · 无信号</small></div>}
      {online && <>
        <div className="t3-cam-osd tl"><span className="num">{cam.code}</span><span>{cam.unitName || cam.name}</span></div>
        <div className="t3-cam-osd tr"><i className="rec" />REC <span className="num">{osdTime(now)}</span></div>
        {sim && <div className="t3-cam-osd bl">模拟画面 · 未接入视频流</div>}
        {boxes.map(({ e, b }) => <div key={e.id} className="t3-cam-box" style={{ left: b.x * 100 + '%', top: b.y * 100 + '%', width: b.w * 100 + '%', height: b.h * 100 + '%' }}>
          <span>{e.algoName || e.algo} {conf(e.confidence)}</span>
        </div>)}
      </>}
    </div>
    <div className="t3-cam-meta">
      <span>{cam.location}{cam.unitName ? ' · ' + cam.unitName : ''}</span>
      <span>算法 {algos.join(' / ') || '--'}</span>
      <span>24h 事件 <b className="num">{cam.events24h ?? 0}</b> · 待处理 <b className="num" style={{ color: cam.pending24h ? C.fault : undefined }}>{cam.pending24h ?? 0}</b></span>
    </div>
    <div className="t3-cam-ev">
      <div className="t3-cam-ev-hd">近期识别事件</div>
      {!recent.length ? <div className="empty">近 7 天无识别事件</div> : recent.map(e => <div key={e.id} className="row">
        <i className={'lv lv' + (e.level || 1)} title={'等级 ' + (LV[e.level] || e.level || '--')} />
        <span className="al">{e.algoName || e.algo}</span>
        <span className="num cf">{conf(e.confidence)}</span>
        <span className={'st st-' + e.status}>{ST[e.status] || e.status}</span>
        <span className="num tm">{shortTime(e.createdAt)}</span>
      </div>)}
    </div>
    <div className="t3-cam-ft"><span>只读视图 · 处置请在业务系统完成</span><Link to={alarmHref(todo)}>去业务系统办理 →</Link></div>
  </div>
}
