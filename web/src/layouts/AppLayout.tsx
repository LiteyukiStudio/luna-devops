import type { ReactNode } from 'react'
import type { AIAssistantView } from '@/components/common/ai-assistant/route-state'
import type { ProjectWorkspaceSection } from '@/pages/projects/overview/project-workspace-sections'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Bell, ChartNoAxesCombined, Check, ChevronsUpDown, CircleAlert, Container, Fingerprint, FolderKanban, GitBranch, LayoutDashboard, Megaphone, PanelLeft, Server, Settings, Sparkles, Store, Users } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api } from '@/api'
import { useDocumentTitle } from '@/app/document-title'
import { usePublicConfig } from '@/app/public-config-context'
import { useSession } from '@/app/session-context'
import { AccountMenu } from '@/components/common/account-menu'
import { useAIAssistantPresentationMode } from '@/components/common/ai-assistant/presentation-mode'
import {
  AI_ASSISTANT_ROUTE_PATH,
  createAIAssistantRouteState,
  isAIAssistantRoutePath,
} from '@/components/common/ai-assistant/route-state'
import { useAIAssistantRuntime } from '@/components/common/ai-assistant/runtime-context'
import { AIAssistantRuntimeProvider } from '@/components/common/ai-assistant/runtime-provider'
import { AnnouncementBanner } from '@/components/common/announcement-banner'
import { CommandPalette } from '@/components/common/command-palette'
import { HelpMenu } from '@/components/common/help-menu'
import { InboxTrigger } from '@/components/common/inbox/inbox-trigger'
import { AppLoadingState } from '@/components/common/loading-states'
import { PageMotion } from '@/components/common/motion'
import { WorkspaceChromeTargetsProvider } from '@/components/common/workspace-chrome-context'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuItem,
} from '@/components/ui/sidebar'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { normalizeProjectWorkspaceSection, projectWorkspaceSectionPath, projectWorkspaceSections } from '@/pages/projects/overview/project-workspace-sections'
import { ApplicationBreadcrumbSwitcher, ProjectBreadcrumbSwitcher } from './breadcrumb-switcher'

const AIAssistantDesktopHost = lazy(() => import('@/components/common/ai-assistant/desktop-host').then(module => ({ default: module.AIAssistantDesktopHost })))
const AIAssistantPage = lazy(() => import('@/pages/ai-assistant/AIAssistantPage').then(module => ({ default: module.AIAssistantPage })))

interface Breadcrumb {
  label: string
  loading?: boolean
  switcherKind?: 'application' | 'project'
  to?: string
}

interface NavItem {
  to: string
  labelKey: string
  icon: typeof LayoutDashboard
  permission?: string
  activeMatch?: (pathname: string) => boolean
}

interface NavSection {
  titleKey: string
  items: NavItem[]
}

// 全局导航按工作流分组：日常工作、接入的外部资源（代码源、镜像站、运行集群）、平台管理。
// 账号与账单收在头像菜单。
const navSections: NavSection[] = [
  {
    titleKey: 'nav.workbench',
    items: [
      { to: '/dashboard', labelKey: 'dashboard', icon: LayoutDashboard },
      { to: '/projects', labelKey: 'projects', icon: FolderKanban, activeMatch: pathname => pathname === '/projects' || pathname.startsWith('/projects/') },
      { to: '/app-templates', labelKey: 'appTemplates', icon: Store },
      { to: '/events', labelKey: 'events', icon: CircleAlert },
      { to: '/announcements', labelKey: 'announcements', icon: Megaphone, activeMatch: pathname => pathname === '/announcements' || pathname.startsWith('/announcements/') },
    ],
  },
  {
    titleKey: 'nav.integrations',
    items: [
      { to: '/code-repositories', labelKey: 'codeRepositories', icon: GitBranch },
      { to: '/registries', labelKey: 'registries', icon: Container },
      { to: '/clusters', labelKey: 'clusters', icon: Server },
      { to: '/notification-channels', labelKey: 'notificationChannels', icon: Bell },
    ],
  },
  {
    titleKey: 'nav.systemManagement',
    items: [
      { to: '/settings/auth-providers', labelKey: 'authProviders', icon: Fingerprint, permission: 'user.manage' },
      { to: '/settings/users', labelKey: 'users', icon: Users, permission: 'user.manage' },
      { to: '/settings/notifications', labelKey: 'notifications', icon: Bell, permission: 'user.manage' },
      { to: '/settings/operations', labelKey: 'operationsDashboard', icon: ChartNoAxesCombined, permission: 'user.manage' },
      { to: '/settings/site', labelKey: 'siteSettings', icon: Settings, permission: 'user.manage' },
    ],
  },
]

const pageMetaRules = [
  { match: (pathname: string) => pathname === '/dashboard', titleKey: 'dashboard' },
  { match: (pathname: string) => isAIAssistantRoutePath(pathname), titleKey: 'aiAssistant.title' },
  { match: (pathname: string) => /^\/projects\/[^/]+\/apps\/[^/]+\/deployments\/new$/.test(pathname), titleKey: 'nav.deploymentTargetCreate' },
  { match: (pathname: string) => /^\/projects\/[^/]+\/apps\/[^/]+\/deployments\/[^/]+\/edit$/.test(pathname), titleKey: 'nav.deploymentTargetEdit' },
  { match: (pathname: string) => /^\/projects\/[^/]+\/apps\/[^/]+$/.test(pathname), titleKey: 'apps.detailTitle' },
  { match: (pathname: string) => /^\/projects\/[^/]+$/.test(pathname), titleKey: 'projectSpaces.workspaceTitle' },
  { match: (pathname: string) => pathname === '/projects', titleKey: 'projectSpaces.title' },
  { match: (pathname: string) => pathname === '/events', titleKey: 'eventsPage.title' },
  { match: (pathname: string) => pathname === '/announcements' || pathname.startsWith('/announcements/'), titleKey: 'announcementsPage.title' },
  { match: (pathname: string) => pathname === '/inbox', titleKey: 'inbox.title' },
  { match: (pathname: string) => pathname === '/app-templates', titleKey: 'appTemplates' },
  { match: (pathname: string) => pathname === '/code-repositories', titleKey: 'codeRepositories' },
  { match: (pathname: string) => pathname === '/registries', titleKey: 'registries' },
  { match: (pathname: string) => pathname === '/clusters', titleKey: 'clusters' },
  { match: (pathname: string) => pathname === '/notification-channels', titleKey: 'notificationChannels' },
  { match: (pathname: string) => pathname === '/billing', titleKey: 'billing' },
  { match: (pathname: string) => pathname === '/settings/account', titleKey: 'account' },
  { match: (pathname: string) => pathname === '/settings/auth-providers', titleKey: 'authProvidersPage.title' },
  { match: (pathname: string) => pathname === '/settings/notifications', titleKey: 'notificationsPage.title' },
  { match: (pathname: string) => pathname === '/settings/operations', titleKey: 'operationsDashboard' },
  { match: (pathname: string) => pathname === '/settings/users', titleKey: 'usersPage.title' },
  { match: (pathname: string) => pathname === '/settings/site', titleKey: 'siteSettings' },
]

function sidebarMenuButtonClassName(active?: boolean) {
  return cn(
    'flex h-8.5 w-full min-w-0 max-w-full items-center gap-2.5 overflow-hidden rounded-control px-2.5 text-[13.5px] font-normal leading-snug text-foreground/85 transition-colors duration-fast hover:bg-sidebar-nav-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:stroke-[1.6] [&>svg]:text-muted-foreground',
    active && 'font-medium [background:var(--sidebar-nav-active)] text-sidebar-nav-active-text hover:[background:var(--sidebar-nav-active)] hover:text-sidebar-nav-active-text [&>svg]:text-sidebar-nav-active-text',
  )
}

function useChromeSlotPresence() {
  const [registrations, setRegistrations] = useState(0)
  const register = useCallback(() => {
    let active = true
    setRegistrations(current => current + 1)

    return () => {
      if (!active)
        return
      active = false
      setRegistrations(current => Math.max(0, current - 1))
    }
  }, [])

  return [registrations > 0, register] as const
}

export function AppLayout() {
  const { i18n, t } = useTranslation()
  const reduceMotion = useReducedMotion()
  const { isLoading: sessionLoading, isLoggingOut, logout, user } = useSession()
  const configs = usePublicConfig()
  const location = useLocation()
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false)
  const [desktopSidebarCollapsed, setDesktopSidebarCollapsed] = useState(false)
  const [headingTarget, setHeadingTarget] = useState<HTMLDivElement | null>(null)
  const [descriptionTarget, setDescriptionTarget] = useState<HTMLDivElement | null>(null)
  const [tabsTarget, setTabsTarget] = useState<HTMLDivElement | null>(null)
  const [toolsTarget, setToolsTarget] = useState<HTMLDivElement | null>(null)
  const [hasCustomHeading, registerHeading] = useChromeSlotPresence()
  const [, registerTabs] = useChromeSlotPresence()
  const [, registerTools] = useChromeSlotPresence()
  const projects = useQuery({ queryKey: ['projects'], queryFn: () => api.listProjects(), enabled: Boolean(user) })
  // 布局层是 AI 访问状态的唯一查询者。Agent 短暂不可达时仍保留入口和已打开窗口，
  // 只有平台关闭助手或当前用户不在允许范围时才不挂载。
  const aiCapabilities = useQuery({
    queryKey: ['ai', 'capabilities'],
    queryFn: api.getAICapabilities,
    retry: 2,
    staleTime: 30_000,
    refetchInterval: 30_000,
    enabled: Boolean(user),
  })
  const enabledAICapabilities = aiCapabilities.data?.enabled ? aiCapabilities.data : undefined
  const assistantRoute = isAIAssistantRoutePath(location.pathname)
  const projectRouteMatch = location.pathname.match(/^\/projects\/([^/]+)/)
  const appRouteMatch = location.pathname.match(/^\/projects\/([^/]+)\/apps\/([^/]+)(\/deployments\/(?:new|[^/]+\/edit))?$/)
  const routeProjectId = projectRouteMatch?.[1] ?? ''
  const routeApplicationId = appRouteMatch?.[2] ?? ''
  const routeEditorMode = appRouteMatch?.[3]?.endsWith('/new') ? 'create' : appRouteMatch?.[3] ? 'edit' : null
  const isProjectWorkspaceRoute = /^\/projects\/[^/]+$/.test(location.pathname)
  const currentProject = useQuery({
    queryKey: ['project', routeProjectId || undefined],
    queryFn: () => api.getProject(routeProjectId),
    enabled: Boolean(user && routeProjectId),
  })
  const currentApplication = useQuery({
    queryKey: ['application', routeProjectId || undefined, routeApplicationId || undefined],
    queryFn: () => api.getApplication(routeProjectId, routeApplicationId),
    enabled: Boolean(user && routeProjectId && routeApplicationId),
  })
  const project = currentProject.data ?? (routeProjectId ? projects.data?.find(item => item.id === routeProjectId) : undefined)
  const application = routeApplicationId ? currentApplication.data : undefined
  const projectNameLoading = Boolean(routeProjectId && !project && (currentProject.isPending || projects.isPending))
  const applicationNameLoading = Boolean(routeApplicationId && !application && currentApplication.isPending)
  const activeProjectSection: ProjectWorkspaceSection = routeApplicationId
    ? 'apps'
    : normalizeProjectWorkspaceSection(new URLSearchParams(location.search).get('tab'))
  const pageMeta = useMemo(() => {
    const rule = pageMetaRules.find(item => item.match(location.pathname))
    let documentTitle = rule?.titleKey ? t(rule.titleKey) : configs['site.title'] || t('appName')
    let heading = documentTitle
    let headingLoading = false
    const breadcrumbs: Breadcrumb[] = []
    if (routeProjectId) {
      breadcrumbs.push({ label: t('projectSpaces.title'), to: '/projects' })
      if (project)
        breadcrumbs.push({ label: project.name, switcherKind: 'project', to: `/projects/${project.id}` })
      else if (projectNameLoading)
        breadcrumbs.push({ label: t('common.loading'), loading: true, to: `/projects/${routeProjectId}` })
    }
    if (isProjectWorkspaceRoute) {
      if (project) {
        documentTitle = t('projectSpaces.detailTopbarTitle', { name: project.name })
        heading = project.name
      }
      else if (projectNameLoading) {
        headingLoading = true
      }
    }
    if (application) {
      const projectName = project?.name ?? t('projectSpaces.title')
      breadcrumbs.push({
        label: application.name,
        switcherKind: 'application',
        to: `/projects/${application.projectId}/apps/${application.id}`,
      })
      // 部署配置编辑页是应用的下一级：应用进入可点击的上级层级，当前页由编辑页标题表达。
      if (routeEditorMode) {
        documentTitle = routeEditorMode === 'create'
          ? t('nav.deploymentTargetCreateDocumentTitle', { name: application.name, projectName })
          : t('nav.deploymentTargetEditDocumentTitle', { name: application.name, projectName })
        heading = routeEditorMode === 'create' ? t('nav.deploymentTargetCreate') : t('nav.deploymentTargetEdit')
        breadcrumbs.push({ label: heading })
      }
      else {
        documentTitle = t('apps.detailTopbarTitle', { name: application.name, projectName })
        heading = application.name
      }
    }
    else if (routeApplicationId && applicationNameLoading) {
      breadcrumbs.push({ label: t('common.loading'), loading: true, to: `/projects/${routeProjectId}/apps/${routeApplicationId}` })
      if (routeEditorMode) {
        heading = routeEditorMode === 'create' ? t('nav.deploymentTargetCreate') : t('nav.deploymentTargetEdit')
        breadcrumbs.push({ label: heading })
      }
      else {
        headingLoading = true
      }
    }
    if (breadcrumbs.length === 0)
      breadcrumbs.push({ label: heading })
    return { breadcrumbs, documentTitle, heading, headingLoading }
  }, [application, applicationNameLoading, configs, isProjectWorkspaceRoute, location.pathname, project, projectNameLoading, routeApplicationId, routeEditorMode, routeProjectId, t])
  useDocumentTitle(pageMeta.documentTitle)
  const workspaceChromeTargets = useMemo(() => ({
    description: descriptionTarget,
    heading: headingTarget,
    registerHeading,
    registerTabs,
    registerTools,
    tabs: tabsTarget,
    tools: toolsTarget,
  }), [descriptionTarget, headingTarget, registerHeading, registerTabs, registerTools, tabsTarget, toolsTarget])
  const pageMotionKey = /^\/projects\/[^/]+$/.test(location.pathname) ? '/projects/:projectId' : location.pathname
  const handleLogout = async () => {
    try {
      await logout()
    }
    catch (error) {
      toast.error(error instanceof Error ? error.message : t('errors.request.failed'))
    }
  }

  const renderGlobalNavigation = (onNavigate?: () => void) => {
    if (!user)
      return null

    return navSections.map((section, index) => {
      const items = section.items.filter(item => !item.permission || user.permissions.includes(item.permission))
      if (items.length === 0)
        return null

      return (
        <SidebarGroup key={section.titleKey} className={index > 0 ? 'mt-4' : undefined}>
          <SidebarGroupLabel>{t(section.titleKey)}</SidebarGroupLabel>
          <SidebarMenu>
            {items.map(item => (
              <SidebarMenuItem key={item.to}>
                <NavLink
                  className={({ isActive }) => sidebarMenuButtonClassName(isActive || item.activeMatch?.(location.pathname))}
                  title={t(item.labelKey)}
                  to={item.to}
                  onClick={onNavigate}
                >
                  <item.icon className="shrink-0" />
                  <span className="min-w-0 flex-1 truncate text-sm leading-snug">{t(item.labelKey)}</span>
                </NavLink>
              </SidebarMenuItem>
            ))}
          </SidebarMenu>
        </SidebarGroup>
      )
    })
  }

  const renderProjectNavigation = (projectId: string, onNavigate?: () => void) => (
    <>
      <Link
        className="mb-2 inline-flex h-8 w-full items-center gap-2 rounded-control px-3 text-sm text-muted-foreground transition-colors duration-fast hover:bg-sidebar-nav-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        to="/projects"
        onClick={onNavigate}
      >
        <ArrowLeft aria-hidden="true" className="size-4 shrink-0" />
        <span className="truncate">{t('nav.allProjectSpaces')}</span>
      </Link>
      <ProjectSwitcher
        currentProjectId={projectId}
        currentProjectName={project?.name}
        loading={projects.isPending}
        nameLoading={projectNameLoading}
        projects={projects.data ?? []}
        onNavigate={onNavigate}
      />
      <SidebarGroup className="mt-3">
        <SidebarMenu aria-label={t('nav.projectNavigation')}>
          {projectWorkspaceSections.map(section => (
            <SidebarMenuItem key={section.value}>
              <Link
                aria-current={activeProjectSection === section.value ? 'page' : undefined}
                className={sidebarMenuButtonClassName(activeProjectSection === section.value)}
                title={t(section.labelKey)}
                to={projectWorkspaceSectionPath(projectId, section.value)}
                onClick={onNavigate}
              >
                <section.icon className="shrink-0" />
                <span className="min-w-0 flex-1 truncate text-sm leading-snug">{t(section.labelKey)}</span>
              </Link>
            </SidebarMenuItem>
          ))}
        </SidebarMenu>
      </SidebarGroup>
    </>
  )

  const renderSidebarContent = (onNavigate?: () => void, inMobileSheet = false) => {
    if (!user)
      return null

    return (
      <>
        <SidebarHeader className={cn('flex h-12 shrink-0 items-center border-b border-(--kumo-button-line) px-2.5', inMobileSheet && 'pr-12')}>
          <Link
            aria-label={configs['site.title'] || t('appName')}
            className="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-control px-2 outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
            to="/dashboard"
            onClick={onNavigate}
          >
            <img
              alt=""
              className="size-6 shrink-0 rounded-control object-contain"
              src={configs['site.logoUrl'] || '/luna-devops-logo.svg'}
            />
            <span className="min-w-0 truncate text-sm font-semibold leading-5">{configs['site.title'] || t('appName')}</span>
          </Link>
        </SidebarHeader>
        <SidebarContent className="px-2.5 py-3">
          {projectRouteMatch
            ? renderProjectNavigation(projectRouteMatch[1], onNavigate)
            : renderGlobalNavigation(onNavigate)}
        </SidebarContent>
        <SidebarFooter className="border-t border-(--kumo-button-line) p-2">
          <AccountMenu
            logoutPending={isLoggingOut}
            user={user}
            variant="sidebar"
            onLogout={handleLogout}
          />
        </SidebarFooter>
      </>
    )
  }

  useEffect(() => {
    if (user?.language && i18n.language !== user.language)
      i18n.changeLanguage(user.language)
  }, [i18n, user?.language])

  if (sessionLoading) {
    return <AppLoadingState logoUrl={configs['site.logoUrl'] || '/luna-devops-logo.svg'} title={configs['site.title'] || t('appName')} />
  }

  if (!user) {
    const redirect = `${location.pathname}${location.search}`
    return <Navigate to={`/login?redirect=${encodeURIComponent(redirect)}`} replace />
  }

  return (
    <AIAssistantRuntimeProvider
      capabilities={enabledAICapabilities}
      capabilitiesError={aiCapabilities.isError ? aiCapabilities.error : null}
      capabilitiesRetrying={aiCapabilities.isFetching}
      onRetryCapabilities={() => void aiCapabilities.refetch()}
    >
      {assistantRoute
        ? (
            <div className="h-dvh min-h-0 overflow-hidden overscroll-none bg-surface text-foreground">
              <main className="size-full min-h-0 overflow-hidden">
                {aiCapabilities.isPending
                  ? <AppLoadingState logoUrl={configs['site.logoUrl'] || '/luna-devops-logo.svg'} title={t('aiAssistant.title')} />
                  : (
                      <Suspense fallback={<AppLoadingState logoUrl={configs['site.logoUrl'] || '/luna-devops-logo.svg'} title={t('aiAssistant.title')} />}>
                        <AIAssistantPage />
                      </Suspense>
                    )}
              </main>
            </div>
          )
        : (
            <div className="workspace-canvas flex h-dvh overflow-hidden overscroll-none bg-surface text-foreground" data-slot="workspace-shell">
              <AnimatePresence initial={false}>
                {!desktopSidebarCollapsed && (
                  <motion.div
                    key="desktop-sidebar"
                    animate={{ opacity: 1, width: 256 }}
                    className="hidden h-full shrink-0 overflow-hidden lg:flex"
                    exit={reduceMotion ? { opacity: 0 } : { opacity: 0, width: 0, transition: { duration: 0.18, ease: [0.4, 0, 1, 1] } }}
                    initial={reduceMotion ? { opacity: 0 } : { opacity: 0, width: 0 }}
                    transition={reduceMotion ? { duration: 0 } : { duration: 0.22, ease: [0.16, 1, 0.3, 1] }}
                  >
                    <Sidebar className="h-full w-64 min-w-64 max-w-64 border-r border-(--kumo-button-line) bg-(--sidebar-surface)">
                      {renderSidebarContent()}
                    </Sidebar>
                  </motion.div>
                )}
              </AnimatePresence>
              <Sheet open={mobileSidebarOpen} onOpenChange={setMobileSidebarOpen}>
                <SheetContent
                  className="flex h-full w-72 max-w-[86vw] flex-col gap-0 overflow-hidden border-r border-(--kumo-button-line) bg-(--sidebar-surface) p-0 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] pl-[env(safe-area-inset-left)] sm:max-w-80"
                  closeClassName="right-2 top-[calc(0.375rem+env(safe-area-inset-top))]"
                  side="left"
                >
                  <SheetTitle className="sr-only">{configs['site.title'] || t('appName')}</SheetTitle>
                  <SheetDescription className="sr-only">{t(projectRouteMatch ? 'nav.projectNavigation' : 'nav.workbench')}</SheetDescription>
                  {renderSidebarContent(() => setMobileSidebarOpen(false), true)}
                </SheetContent>
              </Sheet>

              <WorkspaceChromeTargetsProvider value={workspaceChromeTargets}>
                <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-(--workspace-background)">
                  <header className="flex h-12 shrink-0 items-center gap-2 border-b border-(--kumo-button-line) bg-surface px-4">
                    <Button
                      aria-expanded={mobileSidebarOpen}
                      aria-label={t('nav.openSidebar')}
                      className="-ml-1 size-8 shrink-0 text-muted-foreground lg:hidden"
                      size="icon"
                      variant="ghost"
                      onClick={() => setMobileSidebarOpen(true)}
                    >
                      <PanelLeft className="size-4" />
                    </Button>
                    <Button
                      aria-label={t('nav.toggleSidebar')}
                      aria-pressed={!desktopSidebarCollapsed}
                      className="-ml-1 hidden size-8 shrink-0 text-muted-foreground lg:inline-flex"
                      size="icon"
                      variant="ghost"
                      onClick={() => setDesktopSidebarCollapsed(collapsed => !collapsed)}
                    >
                      <PanelLeft className="size-4" />
                    </Button>
                    <span aria-hidden="true" className="mx-1 h-4 w-px shrink-0 bg-border" />
                    <ParentBackLink items={pageMeta.breadcrumbs} />
                    <Breadcrumbs
                      items={pageMeta.breadcrumbs}
                      label={t('nav.breadcrumb')}
                      renderSwitcher={(kind) => {
                        if (kind === 'project' && project) {
                          return (
                            <ProjectBreadcrumbSwitcher
                              currentProject={project}
                              currentProjectId={project.id}
                              currentSearch={location.search}
                              error={projects.isError}
                              isProjectWorkspaceRoute={isProjectWorkspaceRoute}
                              loading={projects.isPending}
                              mode="ancestor"
                              projects={projects.data ?? []}
                              onRetry={() => void projects.refetch()}
                            />
                          )
                        }
                        if (kind === 'application' && application) {
                          return (
                            <ApplicationBreadcrumbSwitcher
                              currentApplication={application}
                              currentApplicationId={application.id}
                              currentSearch={location.search}
                              isEditorRoute={Boolean(routeEditorMode)}
                              mode="ancestor"
                              projectId={application.projectId}
                            />
                          )
                        }
                        return null
                      }}
                    />
                    <div className="flex min-w-[min(12rem,45%)] flex-1 items-center gap-1">
                      <div
                        ref={setHeadingTarget}
                        className={cn(
                          'min-w-0 empty:hidden',
                          isProjectWorkspaceRoute && project ? 'shrink' : 'flex-1',
                        )}
                        data-slot="workspace-page-heading"
                      >
                        {!hasCustomHeading && (
                          pageMeta.headingLoading
                            ? <Skeleton aria-label={t('common.loading')} className="h-5 w-40" role="status" />
                            : application && !routeEditorMode
                              ? (
                                  <ApplicationBreadcrumbSwitcher
                                    currentApplication={application}
                                    currentApplicationId={application.id}
                                    currentSearch={location.search}
                                    headingLabel={application.name}
                                    isEditorRoute={false}
                                    mode="heading"
                                    projectId={application.projectId}
                                  />
                                )
                              : <h1 className="truncate text-base font-medium text-foreground">{pageMeta.heading}</h1>
                        )}
                      </div>
                      {isProjectWorkspaceRoute && project && (
                        <ProjectBreadcrumbSwitcher
                          currentProject={project}
                          currentProjectId={project.id}
                          currentSearch={location.search}
                          error={projects.isError}
                          isProjectWorkspaceRoute
                          loading={projects.isPending}
                          mode="ancestor"
                          projects={projects.data ?? []}
                          onRetry={() => void projects.refetch()}
                        />
                      )}
                    </div>
                    <CommandPalette
                      projectSections={projectRouteMatch
                        ? projectWorkspaceSections.map(section => ({ icon: section.icon, label: t(section.labelKey), to: projectWorkspaceSectionPath(projectRouteMatch[1], section.value) }))
                        : undefined}
                    />
                    <AIAssistantTopbarButton />
                    <InboxTrigger />
                    <HelpMenu />
                  </header>
                  <AnnouncementBanner />
                  {/* 工作区是页面布局的尺寸容器：纵向内边距放在内部内容层而非滚动容器本身，确保吸顶表头（sticky top-0）紧贴 Topbar 下沿无空隙 */}
                  <main className="@container/workspace min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-y-contain px-page-inline" data-slot="workspace-main">
                    <div className="flex min-h-full min-w-0 flex-col gap-group py-page-block" data-slot="workspace-main-content">
                      {/* 左侧依次是 Tabs 与页面描述，右侧是页面级操作；三者都为空时整行隐藏 */}
                      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-3 has-[[data-slot=workspace-page-tabs]:empty]:has-[[data-slot=workspace-page-description]:empty]:has-[[data-slot=workspace-page-tools]:empty]:hidden" data-slot="workspace-page-header">
                        <div className="grid min-w-0 flex-1 gap-2" data-slot="workspace-page-intro">
                          <div ref={setTabsTarget} className="min-w-0 empty:hidden" data-slot="workspace-page-tabs" />
                          <div ref={setDescriptionTarget} className="min-w-0 empty:hidden" data-slot="workspace-page-description" />
                        </div>
                        <div ref={setToolsTarget} className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2 empty:hidden" data-slot="workspace-page-tools" />
                      </div>
                      <PageMotion key={pageMotionKey} className="w-full min-w-0 max-w-full">
                        <Outlet />
                      </PageMotion>
                    </div>
                  </main>
                </div>
              </WorkspaceChromeTargetsProvider>
              <AIAssistantEntryHost />
            </div>
          )}
    </AIAssistantRuntimeProvider>
  )
}

function AIAssistantEntryHost() {
  const location = useLocation()
  const navigate = useNavigate()
  const runtime = useAIAssistantRuntime()
  const { enabled, open, rememberWorkspaceLocation, transitionAssistantToPage } = runtime
  const presentationMode = useAIAssistantPresentationMode(location.pathname)
  const [assistantView, setAssistantView] = useState<AIAssistantView>('chat')

  useLayoutEffect(() => {
    if (!enabled || presentationMode !== 'page' || !open)
      return

    rememberWorkspaceLocation(location)
    transitionAssistantToPage()
    navigate(AI_ASSISTANT_ROUTE_PATH, {
      state: createAIAssistantRouteState(location, assistantView),
    })
  }, [assistantView, enabled, location, navigate, open, presentationMode, rememberWorkspaceLocation, transitionAssistantToPage])

  if (!runtime.enabled)
    return null

  if (presentationMode === 'window') {
    return (
      <Suspense fallback={null}>
        <AIAssistantDesktopHost
          view={assistantView}
          onExpand={() => {
            rememberWorkspaceLocation(location)
            transitionAssistantToPage()
            navigate(AI_ASSISTANT_ROUTE_PATH, {
              state: createAIAssistantRouteState(location),
            })
          }}
          onViewChange={setAssistantView}
        />
      </Suspense>
    )
  }

  if (!runtime.open)
    return null

  return <div aria-hidden="true" className="fixed inset-0 z-50 bg-surface" data-ai-assistant-transition />
}

/** 顶栏右上角的助手入口：桌面窗口模式切换右侧停靠面板，页面模式进入全页助手。 */
function AIAssistantTopbarButton() {
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const runtime = useAIAssistantRuntime()
  const presentationMode = useAIAssistantPresentationMode(location.pathname)
  if (!runtime.enabled)
    return null

  const open = presentationMode === 'window' && runtime.open
  return (
    <Button
      aria-pressed={open}
      className={cn(
        'h-8 w-8 shrink-0 gap-1.5 px-0 text-xs sm:w-auto sm:px-2.5',
        open ? 'bg-muted text-foreground hover:bg-muted/80' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
      )}
      data-ai-assistant-trigger
      size="sm"
      title={t('aiAssistant.open')}
      variant="ghost"
      onClick={() => {
        if (presentationMode === 'window') {
          if (runtime.open)
            runtime.closeAssistant()
          else
            runtime.openAssistant()
          return
        }
        runtime.rememberWorkspaceLocation(location)
        navigate(AI_ASSISTANT_ROUTE_PATH, {
          state: createAIAssistantRouteState(location),
        })
      }}
    >
      <Sparkles aria-hidden="true" className="size-4 sm:text-primary-text" />
      <span className="max-sm:sr-only">{t('aiAssistantNav')}</span>
    </Button>
  )
}

/** 当前页面之前、可导航的上级层级；最后一项是当前页面本身，由 h1 表达。 */
function breadcrumbAncestors(items: Breadcrumb[]) {
  return items.slice(0, -1).filter(item => item.to)
}

/** 窄屏隐藏面包屑后，在标题左侧保留“返回上级”入口，目标为面包屑的上一级。 */
function ParentBackLink({ items }: { items: Breadcrumb[] }) {
  const { t } = useTranslation()
  const parent = breadcrumbAncestors(items).at(-1)
  if (!parent?.to)
    return null

  const label = parent.loading ? t('common.back') : t('nav.backToParent', { name: parent.label })

  return (
    <Button asChild className="size-8 shrink-0 text-muted-foreground md:hidden" size="icon" variant="ghost">
      <Link aria-label={label} title={label} to={parent.to}>
        <ArrowLeft aria-hidden="true" className="size-4" />
      </Link>
    </Button>
  )
}

/** 面板顶栏里标题前的上级层级（如 项目空间 / xxx /），当前页面由 h1 表达；窄屏隐藏。 */
function Breadcrumbs({ items, label, renderSwitcher }: {
  items: Breadcrumb[]
  label: string
  renderSwitcher?: (kind: NonNullable<Breadcrumb['switcherKind']>) => ReactNode
}) {
  const ancestors = breadcrumbAncestors(items)
  if (ancestors.length === 0)
    return null

  return (
    <nav aria-label={label} className="hidden min-w-0 shrink md:block">
      <ol className="flex min-w-0 items-center gap-1.5 text-sm text-muted-foreground">
        {ancestors.map(item => (
          <li key={`${item.label}-${item.to}`} className="flex min-w-0 items-center gap-1">
            {item.loading
              ? <Skeleton aria-label={item.label} className="h-4 w-24" role="status" />
              : <Link className="min-w-0 max-w-44 truncate rounded-sm outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring" title={item.label} to={item.to ?? '/'}>{item.label}</Link>}
            {!item.loading && item.switcherKind && renderSwitcher?.(item.switcherKind)}
            <span aria-hidden="true" className="pl-0.5 text-muted-foreground/60">/</span>
          </li>
        ))}
      </ol>
    </nav>
  )
}

function ProjectSwitcher({ currentProjectId, currentProjectName, loading = false, nameLoading = false, onNavigate, projects }: {
  currentProjectId: string
  currentProjectName?: string
  loading?: boolean
  nameLoading?: boolean
  onNavigate?: () => void
  projects: { id: string, name: string }[]
}) {
  const { t } = useTranslation()
  const name = currentProjectName ?? projects.find(item => item.id === currentProjectId)?.name ?? ''
  const showSkeleton = nameLoading && !name

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          aria-label={name ? `${name} · ${t('nav.switchProject')}` : t('nav.switchProject')}
          className="flex h-10 w-full min-w-0 items-center gap-2 rounded-control border border-border bg-surface px-3 text-left text-sm outline-none transition-colors duration-fast hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-muted/60"
          title={t('nav.switchProject')}
          type="button"
        >
          {showSkeleton
            ? (
                <>
                  <Skeleton aria-hidden="true" className="size-6 shrink-0 rounded-control" />
                  <Skeleton aria-label={t('common.loading')} className="h-4 flex-1" role="status" />
                </>
              )
            : (
                <>
                  <span aria-hidden="true" className="grid size-6 shrink-0 place-items-center rounded-control bg-muted text-xs font-semibold text-foreground">
                    {name.slice(0, 1).toUpperCase()}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
                </>
              )}
          <ChevronsUpDown aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 w-(--radix-dropdown-menu-trigger-width) min-w-56 overflow-y-auto">
        <DropdownMenuLabel>{t('projectSpaces.title')}</DropdownMenuLabel>
        {loading && projects.length === 0 && (
          <div className="px-2 py-1.5 text-xs text-muted-foreground" role="status">
            {t('common.loading')}
          </div>
        )}
        {projects.map(item => (
          <DropdownMenuItem key={item.id} asChild>
            <Link to={`/projects/${item.id}`} onClick={onNavigate}>
              <span className="min-w-0 flex-1 truncate">{item.name}</span>
              {item.id === currentProjectId && <Check aria-hidden="true" />}
            </Link>
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/projects" onClick={onNavigate}>{t('nav.allProjectSpaces')}</Link>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
