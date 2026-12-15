import { useCallback, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'

export const CHAIN_FOCUS_KEYS = Object.freeze([
  'householdId', 'manholeId', 'pipeId', 'segmentId', 'zoneId', 'plantId',
  'stationId', 'reservoirId', 'entityId', 'entityType', 'lng', 'lat',
  'from', 'sector', 'workorderId',
])

const ID_KEYS = ['householdId', 'manholeId', 'pipeId', 'segmentId', 'zoneId', 'plantId', 'stationId', 'reservoirId', 'entityId', 'workorderId']
const text = value => typeof value === 'string' ? value.trim() : ''
const validId = value => /^[1-9]\d*$/.test(text(value)) ? text(value) : ''
const coordinate = (value, min, max) => {
  const raw = text(value)
  if (!raw || !/^-?(?:\d+\.?\d*|\.\d+)$/.test(raw)) return null
  const n = Number(raw)
  return Number.isFinite(n) && n >= min && n <= max ? n : null
}

// `from` is a router path, never an arbitrary URL. Reject protocol-relative,
// backslash, control, and encoded slash tricks before handing it to navigate.
export function safeChainReturnPath(value) {
  const path = text(value)
  if (path !== value) return ''
  if (!path.startsWith('/') || path.startsWith('//') || /[\\\u0000-\u001f\u007f]/.test(path)) return ''
  let decoded = path
  try { decoded = decodeURIComponent(path) } catch { return '' }
  if (decoded.startsWith('//') || decoded.includes('\\')) return ''
  try {
    const parsed = new URL(path, 'https://waterchain.invalid')
    if (parsed.origin !== 'https://waterchain.invalid') return ''
  } catch { return '' }
  return path
}

export function parseChainFocus(search = '') {
  const params = search instanceof URLSearchParams ? search : new URLSearchParams(String(search || '').replace(/^\?/, ''))
  const focus = Object.fromEntries(ID_KEYS.map(key => [key, validId(params.get(key))]))
  const lng = coordinate(params.get('lng'), -180, 180)
  const lat = coordinate(params.get('lat'), -90, 90)
  const from = safeChainReturnPath(params.get('from'))
  return { ...focus, entityType: text(params.get('entityType')), lng, lat, hasCoordinates: lng != null && lat != null, from, sector: text(params.get('sector')), hasFocus: ID_KEYS.some(key => !!focus[key]) || lng != null || lat != null }
}

export function clearChainFocusSearch(search = '') {
  const params = search instanceof URLSearchParams ? new URLSearchParams(search) : new URLSearchParams(String(search || '').replace(/^\?/, ''))
  CHAIN_FOCUS_KEYS.forEach(key => params.delete(key))
  const value = params.toString()
  return value ? `?${value}` : ''
}

export function useChainFocus() {
  const location = useLocation()
  const navigate = useNavigate()
  const focus = useMemo(() => parseChainFocus(location.search), [location.search])
  const goTrace = useCallback((targetPath, entityType, entityId, fromPath = location.pathname + location.search) => {
    const from = safeChainReturnPath(fromPath) || '/'
    const query = new URLSearchParams({ entityType: String(entityType || ''), entityId: String(entityId || ''), from })
    navigate(targetPath + (targetPath.includes('?') ? '&' : '?') + query)
  }, [location.pathname, location.search, navigate])
  const clearFocus = useCallback(() => navigate({ pathname: location.pathname, search: clearChainFocusSearch(location.search), hash: location.hash }, { replace: true }), [location.hash, location.pathname, location.search, navigate])
  const returnToFrom = useCallback(() => { if (focus.from) navigate(focus.from) }, [focus.from, navigate])
  return { ...focus, goTrace, clearFocus, returnToFrom }
}

export function goTrace(navigate, targetPath, entityType, entityId, fromPath = '/') {
  const from = safeChainReturnPath(fromPath) || '/'
  const query = new URLSearchParams({ entityType: String(entityType || ''), entityId: String(entityId || ''), from })
  navigate(targetPath + (targetPath.includes('?') ? '&' : '?') + query)
}
