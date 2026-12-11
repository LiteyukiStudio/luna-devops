import type { CurrentUser } from '@/api'
import { createContext, use } from 'react'

export interface LoginInput {
  email: string
  password: string
  captchaToken?: string
}

export interface RecentLoginUser {
  avatarUrl: string
  email: string
  id: string
  lastLoginAt: string
  name: string
}

export interface LogoutOptions {
  redirectTo?: string
  replace?: boolean
}

export interface SessionContextValue {
  initialized: boolean
  isLoading: boolean
  isLoggingIn: boolean
  isLoggingOut: boolean
  pendingLoginUsername?: string
  recentLoginUsers: RecentLoginUser[]
  user?: CurrentUser
  login: (input: LoginInput) => Promise<CurrentUser>
  applyAuthenticatedUser?: (user: CurrentUser) => void
  logout: (options?: LogoutOptions) => Promise<void>
  refreshUser: () => Promise<void>
  updateProfile: (input: { name: string, avatarUrl: string, language: CurrentUser['language'], brandColorPreset: CurrentUser['brandColorPreset'] }) => Promise<CurrentUser>
  updateLanguage: (language: CurrentUser['language']) => Promise<CurrentUser>
}

export const SessionContext = createContext<SessionContextValue | null>(null)

export function useSession() {
  const context = use(SessionContext)
  if (!context)
    throw new Error('useSession must be used inside SessionProvider')
  return context
}
