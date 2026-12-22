import { useQuery } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { Me, Settings, User } from '../../lib/api'

export const sessionKey = ['session', 'me'] as const

export interface SessionState {
  user: User | undefined
  settings: Settings | undefined
  isLoading: boolean
  signedOut: boolean
  error: Error | null
}

/**
 * Reads the signed-in account. A 401 is not an error state — it is the normal
 * "signed out" answer, so pages can redirect instead of showing a failure.
 */
export function useSession(): SessionState {
  const query = useQuery<Me, Error>({
    queryKey: sessionKey,
    queryFn: api.me,
    retry: false,
    staleTime: 30_000,
  })

  const signedOut =
    query.isError && query.error instanceof ApiError && query.error.isUnauthenticated()

  return {
    user: query.data?.user,
    settings: query.data?.settings,
    isLoading: query.isLoading,
    signedOut,
    error: signedOut ? null : query.error,
  }
}
