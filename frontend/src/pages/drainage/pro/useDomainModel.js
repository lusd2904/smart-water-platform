import { useEffect, useState } from 'react'
import { http } from '../../../api'

// The shared interceptor replaces Axios errors with Error(message). Capture the
// HTTP status before it runs so that a real 404 alone enables local inference.
export function useDomainModel(path, params, identity) {
  const [result, setResult] = useState({ identity: null, state: 'loading' })
  const query = JSON.stringify(params)
  useEffect(() => {
    if (identity == null) return
    const controller = new AbortController()
    let responseStatus
    setResult({ identity, state: 'loading' })
    http.get(path, {
      params: JSON.parse(query), signal: controller.signal,
      validateStatus: status => {
        responseStatus = status
        return status >= 200 && status < 300
      },
    }).then(data => {
      if (!controller.signal.aborted) setResult({ identity, state: 'remote', data })
    }).catch(error => {
      if (!controller.signal.aborted) setResult({ identity, state: responseStatus === 404 ? 'fallback' : 'error', error: error.message })
    })
    return () => controller.abort()
  }, [path, query, identity])
  return identity == null ? { state: 'empty' } : result.identity === identity ? result : { state: 'loading' }
}

export const number = value => value == null || value === '' || typeof value === 'boolean' || !Number.isFinite(Number(value)) ? null : Number(value)
export const firstNumber = (...values) => values.map(number).find(value => value != null) ?? null
export const rows = value => Array.isArray(value) ? value : []
export const clamp = (value, min, max) => Math.max(min, Math.min(max, value))
export const flag = value => value === true || value === 1 || value === '1' || value === 'true'
