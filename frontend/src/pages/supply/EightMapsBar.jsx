// X47 供水「八张图」主链导航条 + X46 农村供水入口
import React, { useEffect, useRef } from 'react'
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
  const currentRef = useRef(null)
  useEffect(() => { if (stage) currentRef.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) }, [stage, active, pathname, search])
  const isCurrent = m => {
    if (active) return active === m.k
    return (pathname + search).startsWith(m.to)
  }

  return <div className={'sup-8bar' + (stage ? ' stage' : '')}>
    <div className="sup-8links" aria-label="供水主链导航">
    <span className="sup-8bar-lbl"><Icon n="layers" s={12} c="var(--hud-primary)" /> 供水主链</span>
    {MAPS.map(m => <button key={m.k} ref={isCurrent(m) ? currentRef : undefined} aria-current={isCurrent(m) ? 'page' : undefined} className={'sup-8pill' + (isCurrent(m) ? ' on' : '')} onClick={() => go(m.to)}>
      {m.t}
    </button>)}
    <button className={'sup-8pill' + (pathname === '/supply/rural-supply' ? ' on' : '')} onClick={() => go('/supply/rural-supply')}>
      农村供水(X46)
    </button>
    </div>
    {extra && <div className="sup-8extra">{extra}</div>}
    {!stage && <span className="sup-8note" title="从综合一张图沿水务主链查看原水、制水、管网、漏损、二供、水质与调度">水务主链 · 原水→制水→管网→服务</span>}
  </div>
}
