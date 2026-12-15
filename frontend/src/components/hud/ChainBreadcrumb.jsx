import React from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import './hud-pro.css'
export { default as GlobalChainBreadcrumb } from '../waterchain/GlobalChainBreadcrumb'

const safeInternalPath = value => {
  if (!value || typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//')) return ''
  return value
}

const makeEntityHref = (base, entityType, entityId, from) => {
  const target = safeInternalPath(base)
  if (!target) return ''
  const [pathname, query = ''] = target.split('?')
  const params = new URLSearchParams(query)
  if (entityType) params.set('entityType', entityType)
  if (entityId) params.set('entityId', entityId)
  if (from) params.set('from', from)
  const suffix = params.toString()
  return suffix ? pathname + '?' + suffix : pathname
}

export default function ChainBreadcrumb({ upstreamTo, downstreamTo, upstream, downstream, onUpstream, onDownstream, returnLabel = '返回来源驾驶舱', upstreamLabel = '查看上游', downstreamLabel = '查看下游', className = '', style }) {
  const location = useLocation()
  const navigate = useNavigate()
  const params = new URLSearchParams(location.search)
  const entityType = params.get('entityType') || ''
  const entityId = params.get('entityId') || ''
  const from = safeInternalPath(params.get('from'))
  const current = location.pathname + location.search
  const upstreamHref = makeEntityHref(upstreamTo, upstream?.entityType || entityType, upstream?.entityId || upstream?.id, current)
  const downstreamHref = makeEntityHref(downstreamTo, downstream?.entityType || entityType, downstream?.entityId || downstream?.id, current)

  const follow = (event, href, callback, relation) => {
    if (callback) { event.preventDefault(); callback({ entityType, entityId, relation, navigate }) }
    else if (href) { event.preventDefault(); navigate(href) }
    else event.preventDefault()
  }

  return <nav className={('water-hud-chain ' + className).trim()} style={style} aria-label="水务对象关系导航">
    {entityType && <span className="water-hud-chain-entity">{entityType}{entityId && <b>{entityId}</b>}</span>}
    {from && <a className="water-hud-chain-pill return" href={from} onClick={event => follow(event, from)}>{returnLabel}</a>}
    <a className={'water-hud-chain-pill ' + (upstreamHref || onUpstream ? '' : 'disabled')} href={upstreamHref || '#'} aria-disabled={!upstreamHref && !onUpstream}
      onClick={event => follow(event, upstreamHref, onUpstream, 'upstream')}>{upstreamLabel}</a>
    <a className={'water-hud-chain-pill ' + (downstreamHref || onDownstream ? '' : 'disabled')} href={downstreamHref || '#'} aria-disabled={!downstreamHref && !onDownstream}
      onClick={event => follow(event, downstreamHref, onDownstream, 'downstream')}>{downstreamLabel}</a>
  </nav>
}
