import { http } from '../../api'

export const crossdomainApi = {
  overview: signal => http.get('/crossdomain/overview', { signal }),
}
