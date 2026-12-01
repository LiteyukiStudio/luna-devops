import type { ResultVisibility } from '@/api'
import { useCallback, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { parseResultVisibility } from '@/lib/result-visibility'
import { updateLocationSearchParams } from '@/lib/search-params'

export function useResultVisibility(canViewAll: boolean) {
  const location = useLocation()
  const navigate = useNavigate()
  const searchParams = useMemo(() => new URLSearchParams(location.search), [location.search])
  const requestedVisibility = parseResultVisibility(searchParams.get('visibility'))
  const visibility: ResultVisibility = canViewAll ? requestedVisibility : 'related'

  const updateVisibility = useCallback((nextVisibility: ResultVisibility) => {
    updateLocationSearchParams(location, navigate, (nextSearchParams) => {
      if (nextVisibility === 'related')
        nextSearchParams.delete('visibility')
      else
        nextSearchParams.set('visibility', nextVisibility)
    })
  }, [location, navigate])

  return [visibility, updateVisibility] as const
}
