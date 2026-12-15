import { http } from '../../api'

export const crossdomainApi = {
  overview: signal => http.get('/crossdomain/overview', { signal }),
  bizlineOverview: signal => http.get('/bizline/overview', { signal }),
  bizlineScenarios: signal => http.get('/bizline/scenarios', { signal }),
}
