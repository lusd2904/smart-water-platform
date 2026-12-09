import React, { useMemo, useRef, useState } from 'react'
import { fmt } from '../../../components/ui'

// 伪3D（斜二测）工艺流程孪生：工艺单元按 sort 从左到右排列；水线/污泥线/臭气线流动动画；单元可点击
const W = 1000, H = 500, G = 448        // 画布与地面基线
const KX = 0.3, KY = 0.56              // 纵深方向投影系数
const P = (x, y, z = 0) => [x + y * KX, G - y * KY - z]
const pts = arr => arr.map(p => p.join(',')).join(' ')
const Y0 = 30                             // 单元前沿纵深

function kind(u) {
  const n = u.name
  if (n.includes('除臭')) return 'odor'
  if (n.includes('污泥')) return 'sludge'
  if (n.includes('消毒')) return 'uv'
  if (n.includes('泵房')) return 'pump'
  if (n.includes('初沉') || n.includes('二沉')) return 'clar'
  if (n.includes('MBR') || n.includes('膜池')) return 'mbr'
  if (n.includes('滤池')) return 'filter'
  if (u.stage === '生物处理') return 'bio'
  return 'pool'
}
const isWater = k => k !== 'sludge' && k !== 'odor'

function Box({ x, y, z = 0, w, d, h, front, side, top, stroke = 'rgba(63,242,255,.55)' }) {
  return <>
    <polygon points={pts([P(x + w, y, z), P(x + w, y + d, z), P(x + w, y + d, z + h), P(x + w, y, z + h)])} fill={side} stroke={stroke} strokeWidth=".8" />
    <polygon points={pts([P(x, y, z), P(x + w, y, z), P(x + w, y, z + h), P(x, y, z + h)])} fill={front} stroke={stroke} strokeWidth=".8" />
    {top && <polygon points={pts([P(x, y, z + h), P(x + w, y, z + h), P(x + w, y + d, z + h), P(x, y + d, z + h)])} fill={top} stroke={stroke} strokeWidth=".8" />}
  </>
}

function Unit({ u, k, x, w, d, st, sel, onClick, onHover }) {
  const y = Y0
  const cx = x + w / 2, cy = y + d / 2
  const hl = st?.avgHealth ?? 100
  const glow = hl >= 85 ? '#34d399' : hl >= 78 ? '#fbbf24' : '#fb923c'
  const fault = st?.status?.fault || 0
  let body, h = 34
  const inset = 3
  const water = <polygon points={pts([P(x + inset, y + inset, 31), P(x + w - inset, y + inset, 31), P(x + w - inset, y + d - inset, 31), P(x + inset, y + d - inset, 31)])} fill="url(#wwWater)" />
  const waterBase = <polygon points={pts([P(x + inset, y + inset, 31), P(x + w - inset, y + inset, 31), P(x + w - inset, y + d - inset, 31), P(x + inset, y + d - inset, 31)])} fill="#0a5fae" opacity=".85" />
  if (k === 'pump' || k === 'sludge' || k === 'odor' || k === 'uv') {
    h = { pump: 88, sludge: 94, odor: 62, uv: 50 }[k]
    const roof = { pump: '#1c6fc4', sludge: '#8a5a2b', odor: '#1f8a6a', uv: '#5b3fb3' }[k]
    const wins = []
    const nw = Math.max(2, Math.floor(w / 14))
    for (let i = 0; i < nw; i++) {
      const wx = x + 5 + i * (w - 10) / nw
      wins.push(<polygon key={i} points={pts([P(wx, y, h * .45), P(wx + (w - 10) / nw - 4, y, h * .45), P(wx + (w - 10) / nw - 4, y, h * .75), P(wx, y, h * .75)])}
        fill={k === 'uv' ? '#c08bff' : '#7fe6ff'} opacity=".75" className={k === 'uv' ? 'ww-uv' : ''} />)
    }
    body = <>
      <Box x={x} y={y} w={w} d={d} h={h} front="rgba(14,62,130,.95)" side="rgba(8,40,92,.95)" top={roof} />
      {wins}
      {k === 'odor' && <>
        <rect x={P(x + w * .7, y + d * .5, h)[0] - 5} y={P(x + w * .7, y + d * .5, h + 40)[1]} width="10" height="40" fill="#1f8a6a" stroke="rgba(63,242,255,.5)" />
        <ellipse cx={P(x + w * .7, y + d * .5, h + 40)[0]} cy={P(x + w * .7, y + d * .5, h + 40)[1]} rx="5" ry="2" fill="#2dd4bf" />
      </>}
      {k === 'sludge' && <ellipse cx={P(cx, cy, h)[0]} cy={P(cx, cy, h)[1]} rx={w * .18} ry={w * .07} fill="#c08a4a" opacity=".8" />}
    </>
  } else if (k === 'clar') {
    const [ex, ey] = P(cx, cy, 0)
    const rx = (w + d * KX) / 2 * .95, ry = d * KY / 2
    h = 34
    body = <>
      <path d={`M${ex - rx},${ey} L${ex - rx},${ey - h} A${rx},${ry} 0 0 0 ${ex + rx},${ey - h} L${ex + rx},${ey} A${rx},${ry} 0 0 1 ${ex - rx},${ey}Z`} fill="rgba(14,62,130,.95)" stroke="rgba(63,242,255,.55)" strokeWidth=".8" />
      <ellipse cx={ex} cy={ey - h} rx={rx} ry={ry} fill="#0a5fae" stroke="rgba(63,242,255,.8)" />
      <ellipse cx={ex} cy={ey - h} rx={rx - 3} ry={ry - 2} fill="url(#wwWater)" />
      <g transform={`translate(${ex},${ey - h}) scale(1,${ry / rx})`}>
        <g className="ww-rot"><line x1="0" y1="0" x2={rx - 4} y2="0" stroke="#fde68a" strokeWidth="2.5" /><circle r="4" fill="#38bdf8" /></g>
      </g>
    </>
  } else {
    body = <>
      <Box x={x} y={y} w={w} d={d} h={h} front="rgba(14,62,130,.95)" side="rgba(8,40,92,.95)" top="rgba(20,80,150,.9)" />
      {waterBase}{water}
      {k === 'bio' && Array.from({ length: 9 }).map((_, i) => {
        const [bx, by] = P(x + 6 + (i % 3) * (w - 12) / 2.2 + (i * 7 % 5), y + 8 + Math.floor(i / 3) * (d - 16) / 2.2, 32)
        return <circle key={i} cx={bx} cy={by} r="1.8" fill="#bff6ff" className="ww-bub" style={{ animationDelay: `${(i * .37) % 2.2}s` }} />
      })}
      {k === 'mbr' && Array.from({ length: 5 }).map((_, i) => {
        const mx = x + 8 + i * (w - 16) / 4
        return <polygon key={i} points={pts([P(mx, y + 8, 32), P(mx, y + d - 8, 32), P(mx, y + d - 8, 50), P(mx, y + 8, 50)])} fill="rgba(220,240,255,.35)" stroke="#bfe9ff" strokeWidth=".6" />
      })}
      {k === 'filter' && Array.from({ length: 3 }).map((_, i) =>
        <polyline key={i} points={pts([P(x + (i + 1) * w / 4, y + inset, 32), P(x + (i + 1) * w / 4, y + d - inset, 32)])} stroke="rgba(63,242,255,.7)" strokeWidth="1.2" />)}
    </>
  }
  // 单元顶部状态牌
  const [tx, ty] = P(cx, y + d, h + (k === 'odor' ? 42 : 6))
  const lines = u.name.length > 6 ? [u.name.slice(0, Math.ceil(u.name.length / 2)), u.name.slice(Math.ceil(u.name.length / 2))] : [u.name]
  const [lx, ly] = P(cx, y, 0)
  return <g className={'ww-unit' + (sel ? ' sel' : '')} onClick={onClick}
    onMouseMove={e => onHover({ u, st, e })} onMouseLeave={() => onHover(null)}>
    <polygon points={pts([P(x - 4, y - 4, 0), P(x + w + 4, y - 4, 0), P(x + w + 4, y + d + 4, 0), P(x - 4, y + d + 4, 0)])}
      fill="none" stroke={sel ? '#38bdf8' : glow} strokeOpacity={sel ? 1 : .5} strokeWidth={sel ? 2 : 1} strokeDasharray={sel ? '' : '3 3'} />
    {body}
    <g transform={`translate(${tx},${ty - 14})`}>
      <line x1="0" y1="14" x2="0" y2="4" stroke={glow} strokeOpacity=".6" />
      <rect x="-22" y="-12" width="44" height="16" rx="8" fill="rgba(2,24,60,.9)" stroke={glow} />
      <circle cx="-13" cy="-4" r="3" fill={glow} />
      <text x="4" y="0" fill="#fff" fontSize="11" textAnchor="middle" fontFamily="var(--font-num)">{fmt(hl, 0)}</text>
      {fault > 0 && <g className="ww-blink"><circle cx="22" cy="-12" r="8" fill="#f87171" /><text x="22" y="-8.5" fill="#fff" fontSize="10" textAnchor="middle">{fault}</text></g>}
    </g>
    {lines.map((l, i) => <text key={i} x={lx} y={ly + 16 + i * 14} fill={sel ? '#38bdf8' : '#cfe8ff'} fontSize="13" textAnchor="middle">{l}</text>)}
  </g>
}

function Tag({ at, dx = 0, dy = -70, title, rows, color = '#38bdf8', w = 150 }) {
  const [x, y] = at
  const bx = x + dx - w / 2, by = y + dy - (rows.length * 16 + 22)
  return <g>
    <polyline points={`${x},${y} ${x + dx},${by + rows.length * 16 + 22}`} stroke={color} strokeOpacity=".7" fill="none" strokeDasharray="2 2" />
    <circle cx={x} cy={y} r="3" fill={color} className="ww-blink" />
    <rect x={bx} y={by} width={w} height={rows.length * 16 + 22} fill="rgba(2,24,60,.88)" stroke={color} strokeOpacity=".8" />
    <rect x={bx} y={by} width={w} height="18" fill={color} fillOpacity=".22" />
    <text x={bx + 8} y={by + 13} fill="#fff" fontSize="12" fontWeight="700">{title}</text>
    {rows.map((r, i) => <g key={i}>
      <text x={bx + 8} y={by + 33 + i * 16} fill="#8fc8ff" fontSize="11.5">{r[0]}</text>
      <text x={bx + w - 8} y={by + 33 + i * 16} fill={r[2] || '#fff'} fontSize="12" textAnchor="end" fontFamily="var(--font-num)">{r[1]}</text>
    </g>)}
  </g>
}

export default function TwinStage({ units, stats, latest, limits = {}, selected, onSelect }) {
  const [tip, setTip] = useState(null)
  const box = useRef()
  const hover = t => {
    if (!t) return setTip(null)
    const r = box.current.getBoundingClientRect(), k = r.width / box.current.offsetWidth || 1
    setTip({ ...t, x: (t.e.clientX - r.left) / k, y: (t.e.clientY - r.top) / k })
  }
  const layout = useMemo(() => {
    const n = units.length || 1
    const X0 = 60, X1 = 920
    const slot = (X1 - X0) / n
    const d = Math.min(115, slot * 1.12)
    const w = Math.min(100, slot * .88 - d * KX)
    return units.map((u, i) => ({ u, k: kind(u), x: X0 + i * slot + (slot * .88 - w - d * KX) / 2, w, d }))
  }, [units])
  const sm = useMemo(() => Object.fromEntries((stats || []).map(s => [s.unitId, s])), [stats])
  if (!layout.length) return null
  const water = layout.filter(l => isWater(l.k))
  const mid = l => Y0 + l.d / 2
  // 主水线：进水 → 各水处理单元 → 出水
  const first = water[0], last = water[water.length - 1]
  const z = 9
  const mainPts = [P(8, mid(first), z)]
  water.forEach(l => { mainPts.push(P(l.x, mid(l), z)); mainPts.push(P(l.x + l.w, mid(l), z)) })
  const ox = last.x + last.w + 8
  const oFront = P(ox, 0, z)
  mainPts.push(P(ox, mid(last), z), oFront, [oFront[0], oFront[1] + 30])
  const mainD = 'M' + mainPts.map(p => p.join(',')).join(' L')
  // 污泥线：二沉池/生物单元 → 污泥脱水；臭气线：污泥 → 除臭
  const sl = layout.find(l => l.k === 'sludge')
  const src = [...layout].reverse().find(l => l.u.name.includes('二沉')) || [...layout].reverse().find(l => l.k === 'mbr' || l.k === 'bio')
  const back = Y0 + (layout[0].d) + 24
  const sludgeD = sl && src ? 'M' + [P(src.x + src.w / 2, Y0 + src.d, 4), P(src.x + src.w / 2, back, 4), P(sl.x + sl.w / 2, back, 4), P(sl.x + sl.w / 2, Y0 + sl.d, 4)].map(p => p.join(',')).join(' L') : null
  const od = layout.find(l => l.k === 'odor')
  const odorD = od ? 'M' + [P((sl || layout[0]).x + (sl || layout[0]).w / 2, back - 6, 30), P(od.x + od.w / 2, back - 6, 30), P(od.x + od.w / 2, Y0 + od.d, 30)].map(p => p.join(',')).join(' L') : null
  const bio = layout.find(l => l.k === 'bio') || layout.find(l => l.k === 'mbr')
  const L = latest || {}
  const ground = [P(10, 0), P(960, 0), P(960, back + 34), P(10, back + 34)]
  const gridLines = []
  for (let gx = 10; gx <= 960; gx += 38) gridLines.push(<polyline key={'x' + gx} points={pts([P(gx, 0), P(gx, back + 34)])} />)
  for (let gy = 0; gy <= back + 34; gy += 14) gridLines.push(<polyline key={'y' + gy} points={pts([P(10, gy), P(960, gy)])} />)
  const outEnd = [oFront[0], oFront[1] + 30]
  // 工艺段色带（顶部）
  const SC = { 预处理: '#60a5fa', 生物处理: '#34d399', 深度处理: '#38bdf8', 消毒: '#a78bfa', 污泥处理: '#f59e0b', 除臭: '#2dd4bf' }
  const bands = []
  layout.forEach(l => {
    const b = bands[bands.length - 1]
    if (b && b.stage === l.u.stage) b.to = l; else bands.push({ stage: l.u.stage, from: l, to: l })
  })
  const devTot = (stats || []).reduce((a, x) => a + x.total, 0)
  const devFault = (stats || []).reduce((a, x) => a + (x.status.fault || 0), 0)
  const weak = (stats || []).filter(x => x.avgHealth < 80).length
  const ratios = ['cod_out', 'nh3_out', 'tn_out', 'tp_out'].filter(c => limits[c] && L[c] != null).map(c => L[c] / limits[c])
  const rmax = ratios.length ? Math.max(...ratios) : null
  const outSt = rmax == null ? ['--', '#9cc9f0'] : rmax > 1 ? ['超标', '#f87171'] : rmax >= .8 ? ['接近限值', '#fbbf24'] : ['稳定达标', '#34d399']
  const hud = [
    ['工艺单元', layout.length, '个'], ['在册设备', fmt(devTot, 0), '台'], ['设备完好率', devTot ? fmt((devTot - devFault) / devTot * 100, 1) : '--', '%'],
    ['低健康单元', weak, '个', weak ? '#fbbf24' : '#34d399'], ['出水状态', outSt[0], '', outSt[1]], ['最高限值占比', rmax == null ? '--' : fmt(rmax * 100, 1), '%'],
  ]
  return <div className="ww-twin" ref={box}>
    <div className="ww-hud">{hud.map(([k, v, u, c]) => <div key={k}><span>{k}</span><b style={c ? { color: c } : null}>{v}<small>{u}</small></b></div>)}</div>
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="xMidYMid meet">
      <defs>
        <pattern id="wwWater" width="24" height="10" patternUnits="userSpaceOnUse">
          <rect width="24" height="10" fill="#0b6dc4" />
          <path d="M0 5 Q6 1 12 5 T24 5" stroke="#5fd8ff" strokeOpacity=".7" fill="none" strokeWidth="1" />
          <animateTransform attributeName="patternTransform" type="translate" from="0 0" to="24 0" dur="2s" repeatCount="indefinite" />
        </pattern>
        <linearGradient id="wwGround" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="rgba(0,120,255,.05)" /><stop offset="1" stopColor="rgba(0,150,255,.28)" />
        </linearGradient>
        <linearGradient id="wwScan" x1="0" x2="1"><stop offset="0" stopColor="rgba(63,242,255,0)" /><stop offset=".5" stopColor="rgba(63,242,255,.22)" /><stop offset="1" stopColor="rgba(63,242,255,0)" /></linearGradient>
        <clipPath id="wwGroundClip"><polygon points={pts(ground)} /></clipPath>
        <marker id="wwArrow" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path d="M0,0 L10,5 L0,10z" fill="#38bdf8" /></marker>
      </defs>
      {/* 地台 */}
      <polygon points={pts(ground)} fill="url(#wwGround)" stroke="rgba(63,242,255,.6)" strokeWidth="1.2" />
      <g stroke="rgba(56,189,248,.12)" strokeWidth=".6">{gridLines}</g>
      <g clipPath="url(#wwGroundClip)"><rect className="ww-scan" x="0" y="200" width="160" height="300" fill="url(#wwScan)" /></g>
      <polygon points={pts([P(10, 0), P(960, 0), P(960, 0, -8), P(10, 0, -8)])} fill="rgba(0,120,255,.35)" />
      {bands.map((b, i) => {
        const x1 = P(b.from.x, Y0)[0] - 2, x2 = P(b.to.x + b.to.w, Y0 + b.to.d)[0] + 2, c = SC[b.stage] || '#60a5fa'
        return <g key={i}>
          <path d={`M${x1},118 L${x1},110 L${x2},110 L${x2},118`} stroke={c} strokeOpacity=".8" fill="none" strokeWidth="1.5" />
          <rect x={x1} y="110" width={x2 - x1} height="8" fill={c} fillOpacity=".08" />
          <text x={(x1 + x2) / 2} y="102" fill={c} fontSize="13" textAnchor="middle" letterSpacing="2">{b.stage}</text>
        </g>
      })}
      {/* 管线 */}
      {sludgeD && <><path d={sludgeD} stroke="#4a2c12" strokeWidth="6" fill="none" /><path d={sludgeD} className="ww-flow slow" stroke="#f59e0b" strokeWidth="2.5" fill="none" /></>}
      {odorD && <><path d={odorD} stroke="#0c3d2e" strokeWidth="5" fill="none" /><path d={odorD} className="ww-flow slow" stroke="#2dd4bf" strokeWidth="2" fill="none" /></>}
      <path d={mainD} stroke="#06315f" strokeWidth="8" fill="none" strokeLinejoin="round" />
      <path d={mainD} className="ww-flow" stroke="#38bdf8" strokeWidth="3" fill="none" strokeLinejoin="round" />
      {[0, 1, 2, 3, 4, 5, 6, 7].map(i => <circle key={i} r="3.2" fill="#d6fbff" opacity=".95">
        <animateMotion dur="9s" begin={`${-i * 9 / 8}s`} repeatCount="indefinite" path={mainD} />
      </circle>)}
      {/* 单元 */}
      {layout.map(l => <Unit key={l.u.id} {...l} st={sm[l.u.id]} sel={selected === l.u.id} onClick={() => onSelect(l.u)} onHover={hover} />)}
      {/* 进出水 */}
      <text x={P(8, mid(first), z)[0] - 2} y={P(8, mid(first), z)[1] - 10} fill="#38bdf8" fontSize="13" fontWeight="700" dy="-6">进水</text>
      <polyline points={pts([outEnd, [outEnd[0], outEnd[1] + 16]])} stroke="#38bdf8" strokeWidth="3" markerEnd="url(#wwArrow)" />
      <text x={outEnd[0]} y={outEnd[1] + 34} fill="#38bdf8" fontSize="13" fontWeight="700" textAnchor="middle">达标排放</text>
      {/* 实时数据标牌 */}
      <Tag at={P(first.x + first.w / 2, Y0 + first.d, 116)} dx={40} dy={-24} title="进水实时" color="#38bdf8"
        rows={[['流量 m³/h', fmt(L.inflow, 0)], ['COD mg/L', fmt(L.cod_in, 1)], ['氨氮 mg/L', fmt(L.nh3_in, 2)]]} />
      {bio && <Tag at={P(bio.x + bio.w / 2, Y0 + bio.d, 60)} dx={10} dy={-70} title={bio.u.name} color="#34d399"
        rows={[['平均DO mg/L', fmt(L.do_avg, 2)], ['MLSS mg/L', fmt(L.mlss, 0)]]} />}
      <Tag at={P(last.x + last.w / 2, Y0 + last.d, 76)} dx={-20} dy={-40} title="出水实时" color="#fbbf24"
        rows={[['COD', fmt(L.cod_out, 1)], ['氨氮', fmt(L.nh3_out, 2)], ['总氮', fmt(L.tn_out, 2)], ['总磷', fmt(L.tp_out, 3)]]} w={130} />
    </svg>
    {tip && <div className="ww-tip" style={{ left: Math.min(tip.x + 14, (box.current?.offsetWidth || 900) - 300), top: tip.y + 14 }}>
      <div style={{ color: '#fff', fontWeight: 700 }}>{tip.u.name} <span className="muted">· {tip.u.stage}</span></div>
      {tip.st ? <div>设备 {tip.st.total} 台 · 运行 {tip.st.status.running || 0} · <span style={{ color: '#f87171' }}>故障 {tip.st.status.fault || 0}</span> · 检修 {tip.st.status.maintain || 0}
        <br />平均健康度 {fmt(tip.st.avgHealth, 1)} · 最低 {fmt(tip.st.minHealth, 1)}</div> : <div className="muted">暂无设备</div>}
      <div className="muted">点击查看设备清单</div>
    </div>}
  </div>
}
