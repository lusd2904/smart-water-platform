import { useCallback, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'

export function useChainFocus() {
  const location = useLocation(), navigate = useNavigate()
  const focus = useMemo(() => { const q = new URLSearchParams(location.search); return { entityType: q.get('entityType') || '', entityId: q.get('entityId') || '', from: q.get('from') || '' } }, [location.search])
  const goTrace = useCallback((targetPath, entityType, entityId, fromPath = location.pathname) => { const q = new URLSearchParams({ entityType: String(entityType || ''), entityId: String(entityId || ''), from: fromPath || '/' }); navigate(targetPath + (targetPath.includes('?') ? '&' : '?') + q) }, [location.pathname, navigate])
  return { ...focus, goTrace }
}
export function goTrace(navigate, targetPath, entityType, entityId, fromPath = '/') { const q = new URLSearchParams({ entityType: String(entityType || ''), entityId: String(entityId || ''), from: fromPath }); navigate(targetPath + '?' + q) }
