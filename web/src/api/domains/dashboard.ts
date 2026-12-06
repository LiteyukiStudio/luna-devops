import type { DashboardOverview, DashboardReadiness, ResultVisibility } from '../types'
import { request } from '../core'

export const dashboardApi = {
  getDashboard: (visibility?: ResultVisibility, options?: { includeReadiness?: boolean }) => {
    const search = new URLSearchParams()
    if (visibility)
      search.set('visibility', visibility)
    if (options?.includeReadiness === false)
      search.set('includeReadiness', 'false')
    const query = search.toString()
    return request<DashboardOverview>(`/dashboard${query ? `?${query}` : ''}`)
  },
  getDashboardReadiness: (visibility?: ResultVisibility) => {
    const query = visibility ? `?visibility=${visibility}` : ''
    return request<DashboardReadiness>(`/dashboard/readiness${query}`)
  },
}
