import type { ReactNode } from 'react'
import type { LoginInput, LogoutOptions, RecentLoginUser, SessionContextValue } from './session-context'
import type { CurrentUser } from '@/api'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { api } from '@/api'
import { safeStorageGet, safeStorageRemove, safeStorageSet } from '@/lib/safe-storage'
import { enableBrowserTelemetry } from '@/lib/telemetry'
import { applyUserBrandColorPreference, clearActiveUserBrandColorPreference } from './brand-theme'
import { SessionContext } from './session-context'

const currentUserQueryKey = ['current-user'] as const
const recentLoginUsersStorageKey = 'luna-devops.auth.recentUsers'
const maxRecentLoginUsers = 3

export function SessionProvider({ children }: { children: ReactNode }) {
  const { i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [pendingLoginUsername, setPendingLoginUsername] = useState<string>()
  const [recentLoginUsers, setRecentLoginUsers] = useState<RecentLoginUser[]>(() => readRecentLoginUsers())
  const currentUser = useQuery({
    queryKey: currentUserQueryKey,
    queryFn: async () => {
      const user = await api.getCurrentUser()
      applyUserBrandColorPreference(user.id, user.brandColorPreset)
      setRecentLoginUsers(cacheRecentLoginUser(user))
      return user
    },
    retry: false,
    staleTime: 60 * 1000,
  })
  useEffect(() => {
    if (currentUser.data)
      enableBrowserTelemetry()
  }, [currentUser.data])

  const loginMutation = useMutation({
    mutationFn: api.login,
    onSuccess: (result) => {
      setCurrentUser(queryClient, result.user)
      setRecentLoginUsers(cacheRecentLoginUser(result.user))
    },
  })

  const logoutMutation = useMutation({
    mutationFn: async (_options?: LogoutOptions) => api.logout(),
    onSuccess: (_data, options) => {
      clearActiveUserBrandColorPreference()
      queryClient.clear()
      navigate(options?.redirectTo ?? '/login', options?.replace ? { replace: true } : undefined)
    },
  })

  const updateLanguageMutation = useMutation({
    mutationFn: api.updateCurrentUser,
    onSuccess: (result) => {
      safeStorageSet('luna-devops-language', result.language)
      i18n.changeLanguage(result.language)
      setCurrentUser(queryClient, result)
      setRecentLoginUsers(cacheRecentLoginUser(result))
    },
  })

  const updateProfileMutation = useMutation({
    mutationFn: api.updateCurrentUser,
    onSuccess: (result) => {
      safeStorageSet('luna-devops-language', result.language)
      i18n.changeLanguage(result.language)
      setCurrentUser(queryClient, result)
      setRecentLoginUsers(cacheRecentLoginUser(result))
    },
  })

  const value = useMemo<SessionContextValue>(() => ({
    initialized: currentUser.isFetched,
    isLoading: currentUser.isLoading,
    isLoggingIn: loginMutation.isPending,
    isLoggingOut: logoutMutation.isPending,
    pendingLoginUsername,
    recentLoginUsers,
    user: currentUser.data,
    async login(input: LoginInput) {
      setPendingLoginUsername(input.email)
      try {
        const result = await loginMutation.mutateAsync(input)
        return result.user
      }
      finally {
        setPendingLoginUsername(undefined)
      }
    },
    applyAuthenticatedUser(user: CurrentUser) {
      setCurrentUser(queryClient, user)
      setRecentLoginUsers(cacheRecentLoginUser(user))
    },
    async logout(options?: LogoutOptions) {
      await logoutMutation.mutateAsync(options)
    },
    async refreshUser() {
      await queryClient.invalidateQueries({ queryKey: currentUserQueryKey })
    },
    async updateProfile(input) {
      return updateProfileMutation.mutateAsync(input)
    },
    async updateLanguage(language: CurrentUser['language']) {
      return updateLanguageMutation.mutateAsync({ language })
    },
  }), [currentUser.data, currentUser.isFetched, currentUser.isLoading, loginMutation, logoutMutation, pendingLoginUsername, queryClient, recentLoginUsers, updateLanguageMutation, updateProfileMutation])

  return <SessionContext value={value}>{children}</SessionContext>
}

function setCurrentUser(queryClient: ReturnType<typeof useQueryClient>, user: CurrentUser) {
  safeStorageSet('luna-devops-language', user.language)
  applyUserBrandColorPreference(user.id, user.brandColorPreset)
  queryClient.setQueryData(currentUserQueryKey, user)
}

function cacheRecentLoginUser(user: CurrentUser) {
  return (currentUsers: RecentLoginUser[]) => {
    const nextUser: RecentLoginUser = {
      avatarUrl: user.avatarUrl || '',
      email: user.email,
      id: user.id,
      lastLoginAt: new Date().toISOString(),
      name: user.name,
    }
    const nextUsers = [
      nextUser,
      ...currentUsers.filter(item => item.id !== user.id && item.email !== user.email),
    ].slice(0, maxRecentLoginUsers)

    writeRecentLoginUsers(nextUsers)
    return nextUsers
  }
}

function readRecentLoginUsers(): RecentLoginUser[] {
  try {
    const raw = safeStorageGet(recentLoginUsersStorageKey)
    if (!raw)
      return []

    const parsed = JSON.parse(raw) as RecentLoginUser[]
    if (!Array.isArray(parsed))
      return []

    return parsed
      .filter(isRecentLoginUser)
      .slice(0, maxRecentLoginUsers)
  }
  catch {
    safeStorageRemove(recentLoginUsersStorageKey)
    return []
  }
}

function writeRecentLoginUsers(users: RecentLoginUser[]) {
  safeStorageSet(recentLoginUsersStorageKey, JSON.stringify(users))
}

function isRecentLoginUser(value: unknown): value is RecentLoginUser {
  if (!value || typeof value !== 'object')
    return false

  const user = value as Partial<RecentLoginUser>
  return Boolean(user.id && user.email && user.lastLoginAt)
}
