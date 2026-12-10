// X47 供水「八张图」主链导航条 + X46 农村供水入口
import React from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Icon } from '../../components/hud'

const MAPS = [
  { k: 'overview', t: '1.综合一张图', to: '/supply/overview' },
  { k: 'raw', t: '2.原水一张图', to: '/supply/source?view=raw' },
  { k: 'plant', t: '3.制水生产', to: '/supply/source?view=plant' },
  { k: 'network', t: '4.管网与关阀', to: '/supply/leak?view=network' },
  { k: 'leak', t: '5.漏损与五级分区', to: '/supply/leak?view=cjj92' },
  { k: 'secondary', t: '6.二次供水', to: '/supply/secondary' },
  { k: 'quality', t: '7.水质保障', to: '/supply/quality' },
  { k: 'dispatch', t: '8.供水调度', to: '/supply/dispatch' },
]

export default function EightMapsBar({ active, stage = false, extra }) {
  const go = useNavigate()
  const { pathname, search } = useLocation()
  const isCurrent = m => {
    if (active) return active === m.k
    return (pathname + search).startsWith(m.to)
  }

  return <div className={'sup-8bar' + (stage ? ' stage' : '')}>
    <span className="sup-8bar-lbl"><Icon n="layers" s={12} c="var(--hud-primary)" /> 供水主链</span>
    {MAPS.map(m => <button key={m.k} className={'sup-8pill' + (isCurrent(m) ? ' on' : '')} onClick={() => go(m.to)}>
      {m.t}
    </button>)}
    <button className={'sup-8pill' + (pathname === '/supply/rural-supply' ? ' on' : '')} onClick={() => go('/supply/rural-supply')}>
      农村供水(X46)
    </button>
    {extra}
    {!stage && <span className="sup-8note" title="物联网一张图归口 /biz/iot；报警/经营/安全专题归第5批">物联→/biz/iot · 专题→第5批</span>}
  </div>
}
