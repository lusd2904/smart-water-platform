import { normalizeBalance } from './models.js'

export async function loadBalance(read, regionId, signal) {
  let status = null
  try {
    const data = await read('/t27/domain/water-balance', {
      params: { regionId }, signal,
      // Capture status before the existing http response interceptor wraps it.
      validateStatus: code => { status = code; return code >= 200 && code < 300 },
    })
    return { state: 'ready', balance: normalizeBalance(data) }
  } catch (error) {
    if (signal?.aborted || status !== 404) throw error
    let supply = null
    try { supply = await read('/supply/overview', { signal }) } catch (fallbackError) {
      if (signal?.aborted) throw fallbackError
    }
    return { state: 'fallback', supply }
  }
}
