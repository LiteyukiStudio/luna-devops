import type { GatewayRouteFormValues } from './application-gateway-form-fields'
import type { DeploymentTarget, GatewayRoute, GatewayRouteAuthConfig, GatewayRouteRateLimit, RuntimeCluster } from '@/api'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Gauge, KeyRound, Lock, MoreHorizontal, Pencil, Plus, RefreshCw, SearchCheck, ShieldCheck, Trash2, UserCheck } from 'lucide-react'
import { useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react'
import { Controller, useController, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { DataList } from '@/components/common/data-list'
import { EgressExceptionWarning } from '@/components/common/egress-exception-warning'
import { FormField as Field } from '@/components/common/form-field'
import { ProgressiveSection } from '@/components/common/progressive-section'
import { ResourceDeletionStatus } from '@/components/common/resource-deletion-status'
import { StatusBadge, StatusValueBadge } from '@/components/common/status-badge'
import { StatusIndicator } from '@/components/common/status-indicator'
import { statusIndicatorStateFor } from '@/components/common/status-tone'
import { formatAbsoluteDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Dialog, DialogBody, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { liveObservationQueryPolicy } from '@/lib/live-observation-query'
import { gatewayDeploymentTargetLabel } from '../application-config-utils'
import { AccessUrlLink } from './access-url-link'
import { GatewayRouteFormFields } from './application-gateway-form-fields'
import { GatewayRouteAuthCredentialsDialog } from './gateway-route-auth-credentials-dialog'
import {
  DEFAULT_GATEWAY_OIDC_SCOPES,
  parseGatewayBypassPathsText,
  parseGatewayOidcAllowedGroupsText,
  parseGatewayOidcScopesText,
  parseStrictRateLimitInt,
  validateGatewayRegexPath,
} from './gateway-route-auth-utils'
import { gatewayRouteAccessUrl } from './gateway-route-url'

type RouteForm = GatewayRouteFormValues

const routeDefaults: RouteForm = {
  applicationId: '',
  authAllowAnonymous: false,
  authAllowBearerBypass: false,
  authAllowPlatformPAT: false,
  authBypassPathsText: '',
  authMode: 'none',
  authOidcAllowedGroupsText: '',
  authOidcClearClientSecret: false,
  authOidcClientId: '',
  authOidcClientSecret: '',
  authOidcClientSecretSet: false,
  authOidcGroupClaim: '',
  authOidcIssuerUrl: '',
  authOidcScopesText: DEFAULT_GATEWAY_OIDC_SCOPES.join(' '),
  authPassUserHeaders: false,
  authSsoScope: 'project_members',
  backendWeight: 1,
  deploymentTargetId: '',
  dnsStatus: 'pending',
  domainSuffix: '',
  enabled: true,
  host: '',
  hostnameAliases: '',
  isDefault: false,
  parentGatewayName: '',
  parentGatewayNamespace: '',
  path: '/',
  pathMatchType: 'PathPrefix',
  rateLimitAverage: '100',
  rateLimitBurst: '200',
  rateLimitEnabled: false,
  rateLimitPeriod: '1s',
  requestHeaders: '',
  requestRedirect: '',
  responseHeaders: '',
  sectionName: '',
  servicePort: 8080,
  status: 'pending',
  tlsMode: 'http-only',
  urlRewrite: '',
}
const gatewayRouteTlsModeLabels: Record<GatewayRoute['tlsMode'], string> = {
  'http-challenge': 'gatewayRoutesPage.tlsHttpChallenge',
  'http-only': 'gatewayRoutesPage.tlsHttpOnly',
  'manual-cert': 'gatewayRoutesPage.tlsManualCert',
  'external': 'gatewayRoutesPage.tlsExternal',
}

function buildGatewayAuthConfigPayload(values: RouteForm): GatewayRouteAuthConfig {
  const mode = values.authMode || 'none'
  if (mode === 'none' || mode === 'basic')
    return {}
  const bypassPaths = parseGatewayBypassPathsText(values.authBypassPathsText || '')
  if (mode === 'bearer') {
    return {
      allowPlatformPAT: Boolean(values.authAllowPlatformPAT),
      bypassPaths,
      passUserHeaders: Boolean(values.authAllowPlatformPAT && values.authPassUserHeaders),
    }
  }
  if (mode === 'external_oidc') {
    const clientSecret = (values.authOidcClientSecret || '').trim()
    const groupClaim = (values.authOidcGroupClaim || '').trim()
    const allowedGroups = parseGatewayOidcAllowedGroupsText(values.authOidcAllowedGroupsText || '')
    return {
      allowAnonymous: Boolean(values.authAllowAnonymous),
      allowBearerBypass: Boolean(values.authAllowBearerBypass),
      bypassPaths,
      externalOidc: {
        ...(clientSecret ? { clientSecret } : {}),
        ...(values.authOidcClearClientSecret && !clientSecret ? { clearClientSecret: true } : {}),
        ...(groupClaim ? { groupClaim } : {}),
        ...(allowedGroups.length > 0 ? { allowedGroups } : {}),
        clientId: (values.authOidcClientId || '').trim(),
        issuerUrl: (values.authOidcIssuerUrl || '').trim(),
        scopes: parseGatewayOidcScopesText(values.authOidcScopesText || ''),
      },
      passUserHeaders: Boolean(values.authPassUserHeaders),
    }
  }
  const allowBearerBypass = Boolean(values.authAllowBearerBypass)
  return {
    allowBearerBypass,
    allowPlatformPAT: Boolean(allowBearerBypass && values.authAllowPlatformPAT),
    bypassPaths,
    passUserHeaders: Boolean(values.authPassUserHeaders),
    ssoScope: values.authSsoScope || 'project_members',
  }
}

function buildGatewayRateLimitPayload(values: RouteForm): GatewayRouteRateLimit | null {
  if (!values.rateLimitEnabled)
    return null
  const average = parseStrictRateLimitInt(values.rateLimitAverage || '')
  if (average === null)
    return null
  const rawBurst = (values.rateLimitBurst || '').trim()
  const burst = rawBurst ? parseStrictRateLimitInt(rawBurst) : average
  return {
    average,
    burst: burst ?? average,
    period: values.rateLimitPeriod || '1s',
  }
}

function routeSupportsManagedCredentials(route: GatewayRoute | null | undefined) {
  if (!route)
    return false
  if (route.authMode === 'basic' || route.authMode === 'bearer')
    return true
  return (route.authMode === 'platform_sso' || route.authMode === 'external_oidc') && Boolean(route.authConfig?.allowBearerBypass)
}

export interface ApplicationGatewayPanelHandle {
  openCreateDialog: () => void
}
export function ApplicationGatewayPanel({ applicationId, applicationIdentifier, deploymentTargets, listState, projectId, projectIdentifier, ref, routes }: {
  applicationId: string
  applicationIdentifier: string
  deploymentTargets: DeploymentTarget[]
  /** 访问入口列表的加载状态；loading、error、empty 互斥渲染。 */
  listState: {
    loading: boolean
    error?: { onRetry: () => void, retrying: boolean }
  }
  projectId: string
  projectIdentifier: string
  ref?: React.Ref<ApplicationGatewayPanelHandle>
  routes: GatewayRoute[]
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingRoute, setEditingRoute] = useState<GatewayRoute | null>(null)
  const [routeToDelete, setRouteToDelete] = useState<GatewayRoute | null>(null)
  const [authCredentialsRoute, setAuthCredentialsRoute] = useState<GatewayRoute | null>(null)
  const authCredentialsReturnFocusRef = useRef<HTMLElement | null>(null)
  const activeEditingRoute = useMemo(
    () => (editingRoute ? (routes.find(item => item.id === editingRoute.id) ?? editingRoute) : null),
    [editingRoute, routes],
  )
  function openAuthCredentialsDialog(route: GatewayRoute) {
    authCredentialsReturnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setAuthCredentialsRoute(route)
  }
  const form = useForm<RouteForm>({ defaultValues: routeDefaults, mode: 'onChange' })
  const enabledField = useController({ control: form.control, name: 'enabled' }).field
  const rateLimitEnabledField = useController({ control: form.control, name: 'rateLimitEnabled' }).field
  const runtimeClusters = useQuery({
    queryKey: ['runtime-clusters', projectId],
    queryFn: () => api.listRuntimeClusters(projectId),
    enabled: Boolean(projectId),
    ...liveObservationQueryPolicy,
  })
  const deploymentTargetOptions = useMemo(() => deploymentTargets.map(target => ({
    id: target.id,
    label: gatewayDeploymentTargetLabel(target, t),
  })), [deploymentTargets, t])
  const selectedDeploymentTargetId = form.watch('deploymentTargetId')
  const selectedDomainSuffix = form.watch('domainSuffix')
  const selectedAuthMode = form.watch('authMode') || 'none'
  const selectedPathMatchType = form.watch('pathMatchType') || 'PathPrefix'
  const selectedRateLimitEnabled = form.watch('rateLimitEnabled')
  const selectedRateLimitAverage = form.watch('rateLimitAverage')
  const selectedRateLimitBurst = form.watch('rateLimitBurst')
  const selectedRateLimitPeriod = form.watch('rateLimitPeriod') || '1s'
  const selectedAllowBearerBypass = form.watch('authAllowBearerBypass')
  const selectedAllowPlatformPAT = form.watch('authAllowPlatformPAT')
  const selectedDeploymentTarget = deploymentTargets.find(target => target.id === selectedDeploymentTargetId) ?? deploymentTargets[0]
  const selectedRuntimeCluster = runtimeClusterForDeploymentTarget(selectedDeploymentTarget, runtimeClusters.data ?? [])
  const gatewayAuthLoading = runtimeClusters.isPending
  const gatewayAuthSupported = !gatewayAuthLoading && runtimeClusterSupportsGatewayAuth(selectedRuntimeCluster)
  const domainSuffixOptions = useMemo(() => {
    return runtimeClusterDomainSuffixes(selectedRuntimeCluster).map(suffix => ({ label: suffix, value: suffix }))
  }, [selectedRuntimeCluster])
  const servicePortOptions = selectedDeploymentTarget ? deploymentTargetServicePortOptions(selectedDeploymentTarget) : []
  const defaultHostPlaceholder = defaultGatewayHostPlaceholder(projectIdentifier, applicationIdentifier, selectedDeploymentTarget?.stage, selectedDomainSuffix)
  useEffect(() => {
    if (!dialogOpen || selectedDomainSuffix || domainSuffixOptions.length === 0 || form.formState.dirtyFields.domainSuffix)
      return
    form.setValue('domainSuffix', domainSuffixOptions[0].value, { shouldValidate: true })
  }, [dialogOpen, domainSuffixOptions, form, selectedDomainSuffix])
  useEffect(() => {
    if (!dialogOpen)
      return
    const oidcFieldNames = [
      'authOidcIssuerUrl',
      'authOidcClientId',
      'authOidcClientSecret',
      'authOidcScopesText',
      'authOidcGroupClaim',
      'authOidcAllowedGroupsText',
    ] as const
    if (selectedAuthMode === 'none' || selectedAuthMode === 'basic') {
      form.clearErrors(['authBypassPathsText', ...oidcFieldNames])
      void form.trigger('authBypassPathsText')
    }
    else {
      if (form.getValues('authBypassPathsText'))
        void form.trigger('authBypassPathsText')
      if (selectedAuthMode === 'external_oidc') {
        void form.trigger([...oidcFieldNames])
      }
      else {
        form.clearErrors([...oidcFieldNames])
      }
    }
    if (!gatewayAuthLoading && selectedAuthMode !== 'none')
      void form.trigger('authMode')
  }, [dialogOpen, form, gatewayAuthLoading, gatewayAuthSupported, selectedAuthMode])
  useEffect(() => {
    if (!dialogOpen)
      return
    void form.trigger('path')
  }, [dialogOpen, form, selectedPathMatchType])
  useEffect(() => {
    if (!dialogOpen)
      return
    if (selectedRateLimitEnabled) {
      void form.trigger(['rateLimitAverage', 'rateLimitBurst'])
    }
    else {
      form.clearErrors(['rateLimitAverage', 'rateLimitBurst'])
      void form.trigger('path')
    }
  }, [dialogOpen, form, selectedRateLimitEnabled])
  const saveRoute = useMutation({
    mutationFn: (values: RouteForm) => {
      const target = deploymentTargets.find(item => item.id === values.deploymentTargetId)
      const domainSuffix = values.domainSuffix || firstGatewayDomainSuffix(target, runtimeClusters.data ?? [])
      const {
        authAllowAnonymous: _aa,
        authAllowBearerBypass: _ab,
        authAllowPlatformPAT: _ap,
        authBypassPathsText: _bp,
        authOidcAllowedGroupsText: _oagt,
        authOidcClearClientSecret: _ocs,
        authOidcClientId: _oci,
        authOidcClientSecret: _ocsec,
        authOidcClientSecretSet: _ocset,
        authOidcGroupClaim: _ogc,
        authOidcIssuerUrl: _oiu,
        authOidcScopesText: _ost,
        authPassUserHeaders: _pu,
        authSsoScope: _ss,
        rateLimitAverage: _rla,
        rateLimitBurst: _rlb,
        rateLimitEnabled: _rle,
        rateLimitPeriod: _rlp,
        ...rest
      } = values
      const payload = {
        ...rest,
        applicationId,
        authConfig: buildGatewayAuthConfigPayload(values),
        domainSuffix,
        rateLimit: buildGatewayRateLimitPayload(values),
        sectionName: '',
        servicePort: Number(values.servicePort) || deploymentTargetPrimaryServicePort(target),
      }
      return editingRoute ? api.updateGatewayRoute(projectId, editingRoute.id, payload) : api.createGatewayRoute(projectId, payload)
    },
    onSuccess: (savedRoute) => {
      const wasCreate = !editingRoute
      const previousAuthMode = editingRoute?.authMode || 'none'
      toast.success(t(editingRoute ? 'gatewayRoutesPage.routeUpdated' : 'gatewayRoutesPage.routeCreated'))
      setDialogOpen(false)
      setEditingRoute(null)
      form.reset(routeDefaults)
      queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] })
      const needsBasicCreds = savedRoute.authMode === 'basic'
        && (wasCreate || (previousAuthMode !== 'basic' && (savedRoute.authCredentialCount ?? 0) === 0))
      const needsBearerTokens = savedRoute.authMode === 'bearer'
        && !savedRoute.authConfig?.allowPlatformPAT
        && (wasCreate || (previousAuthMode !== 'bearer' && (savedRoute.authCredentialCount ?? 0) === 0))
      if (needsBasicCreds || needsBearerTokens)
        openAuthCredentialsDialog(savedRoute)
    },
    onError: error => toast.error(error.message),
  })
  const deleteRoute = useMutation({
    mutationFn: (routeId: string) => api.deleteGatewayRoute(projectId, routeId),
    onSuccess: () => {
      toast.success(t('gatewayRoutesPage.routeDeleted'))
      setRouteToDelete(null)
      queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const triggerExternalCert = useMutation({
    mutationFn: ({ force, routeId }: { force?: boolean, routeId: string }) =>
      api.triggerGatewayRouteExternalCertificate(projectId, routeId, { force }),
    onSuccess: (result) => {
      toast.success(
        result.action === 'skipped_covered'
          ? t('gatewayRoutesPage.externalCertSkippedCovered')
          : t('gatewayRoutesPage.externalCertTriggered'),
      )
      queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const checkDomain = useMutation({
    mutationFn: ({ deploymentTargetId, domainSuffix, host, routeId }: { deploymentTargetId?: string, domainSuffix?: string, host: string, routeId?: string }) => api.checkGatewayDomain(projectId, {
      deploymentTargetId,
      domainSuffix,
      host,
      routeId,
    }),
    onSuccess: (result) => {
      const messageKey = result.status === 'current'
        ? 'gatewayRoutesPage.domainCurrent'
        : result.available ? 'gatewayRoutesPage.domainAvailable' : 'gatewayRoutesPage.domainUnavailable'
      toast.success(t(messageKey, { host: result.host }))
    },
    onError: error => toast.error(error.message),
  })
  function openRouteDialog(route?: GatewayRoute) {
    setEditingRoute(route ?? null)
    const defaultTarget = deploymentTargets[0]
    const matchedTarget = deploymentTargets.find(target => target.id === route?.deploymentTargetId)
    const target = matchedTarget ?? defaultTarget
    const domainSuffix = route?.domainSuffix || firstGatewayDomainSuffix(target, runtimeClusters.data ?? [])
    form.reset(route
      ? {
          ...route,
          authAllowAnonymous: Boolean(route.authConfig?.allowAnonymous),
          authAllowBearerBypass: Boolean(route.authConfig?.allowBearerBypass),
          authAllowPlatformPAT: Boolean(route.authConfig?.allowPlatformPAT),
          authBypassPathsText: (route.authConfig?.bypassPaths ?? []).join('\n'),
          authMode: route.authMode || 'none',
          authOidcAllowedGroupsText: (route.authConfig?.externalOidc?.allowedGroups ?? []).join(', '),
          authOidcClearClientSecret: false,
          authOidcClientId: route.authConfig?.externalOidc?.clientId || '',
          authOidcClientSecret: '',
          authOidcClientSecretSet: Boolean(route.authConfig?.externalOidc?.clientSecretSet),
          authOidcGroupClaim: route.authConfig?.externalOidc?.groupClaim || '',
          authOidcIssuerUrl: route.authConfig?.externalOidc?.issuerUrl || '',
          authOidcScopesText: (route.authConfig?.externalOidc?.scopes?.length ? route.authConfig.externalOidc.scopes : DEFAULT_GATEWAY_OIDC_SCOPES).join(' '),
          authPassUserHeaders: Boolean(route.authConfig?.passUserHeaders),
          authSsoScope: route.authConfig?.ssoScope || 'project_members',
          deploymentTargetId: route.deploymentTargetId || target?.id || '',
          domainSuffix,
          rateLimitAverage: route.rateLimit?.average ? String(route.rateLimit.average) : '100',
          rateLimitBurst: route.rateLimit?.burst ? String(route.rateLimit.burst) : (route.rateLimit?.average ? String(route.rateLimit.average) : '200'),
          rateLimitEnabled: Boolean(route.rateLimit?.average),
          rateLimitPeriod: route.rateLimit?.period || '1s',
        }
      : { ...routeDefaults, applicationId, deploymentTargetId: defaultTarget?.id ?? '', domainSuffix, servicePort: deploymentTargetPrimaryServicePort(defaultTarget) })
    setDialogOpen(true)
  }
  useImperativeHandle(ref, () => ({ openCreateDialog: () => openRouteDialog() }))

  const inlineShowNewNotice = (selectedAuthMode === 'basic' && (!activeEditingRoute || activeEditingRoute.authMode !== 'basic'))
    || (selectedAuthMode === 'bearer' && !selectedAllowPlatformPAT && (!activeEditingRoute || activeEditingRoute.authMode !== 'bearer'))
  const inlineShowManageBar = Boolean(
    activeEditingRoute && (
      (selectedAuthMode === 'basic' && activeEditingRoute.authMode === 'basic')
      || (selectedAuthMode === 'bearer' && activeEditingRoute.authMode === 'bearer')
      || (selectedAuthMode === 'platform_sso' && activeEditingRoute.authMode === 'platform_sso' && selectedAllowBearerBypass && Boolean(activeEditingRoute.authConfig?.allowBearerBypass))
      || (selectedAuthMode === 'external_oidc' && activeEditingRoute.authMode === 'external_oidc' && selectedAllowBearerBypass && Boolean(activeEditingRoute.authConfig?.allowBearerBypass))
    ),
  )
  const inlineCredentialCount = activeEditingRoute?.authCredentialCount ?? 0
  const inlineCredentialsWarn = selectedAuthMode !== 'platform_sso'
    && selectedAuthMode !== 'external_oidc'
    && !(selectedAuthMode === 'bearer' && selectedAllowPlatformPAT)
    && inlineCredentialCount === 0

  return (
    <div className="grid gap-4">
      <DataList
        columns={[
          { key: 'host', header: t('gatewayRoutesPage.host'), width: 'primary', render: item => <GatewayRouteSummary item={item} /> },
          { key: 'deploymentTarget', header: t('gatewayRoutesPage.deploymentTarget'), width: 'secondary', render: item => <span className="text-sm">{gatewayRouteTargetLabel(item, deploymentTargets)}</span> },
          { key: 'path', header: t('gatewayRoutesPage.pathToPort'), width: 'compact', render: item => <span className="font-mono text-xs">{`${item.path || '/'} → ${item.servicePort || '-'}`}</span> },
          { key: 'tls', header: t('gatewayRoutesPage.tlsMode'), width: 'status', render: item => <GatewayRouteTlsSummary item={item} /> },
          { key: 'status', header: t('common.status'), width: 'status', render: (item) => {
            const status = gatewayRouteEffectiveStatus(item)
            return <StatusIndicator label={t(`gatewayRoutesPage.routeStatuses.${status}`, { defaultValue: status })} state={statusIndicatorStateFor(status)} />
          } },
          { key: 'actions', header: t('common.actions'), mobileActions: 'inline', sticky: 'right', width: 'actions', render: (item) => {
            const deleting = item.deleteStatus === 'deleting'
            return (
              <div className="flex items-center justify-end gap-1">
                <Button disabled={deleting} size="sm" variant="outline" onClick={() => openRouteDialog(item)}>
                  <Pencil className="size-4" />
                  {t('common.edit')}
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button aria-label={t('gatewayRoutesPage.moreActionsAria', { name: gatewayRouteDisplayName(item) })} size="icon" variant="ghost">
                      <MoreHorizontal className="size-4" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem disabled={deleting || checkDomain.isPending} onSelect={() => checkDomain.mutate({ deploymentTargetId: item.deploymentTargetId, domainSuffix: item.domainSuffix, host: item.host, routeId: item.id })}>
                      <SearchCheck className="size-4" />
                      {t('gatewayRoutesPage.checkDomain')}
                    </DropdownMenuItem>
                    {routeSupportsManagedCredentials(item) && (
                      <DropdownMenuItem disabled={Boolean(item.deleteStatus && item.deleteStatus !== 'active')} onSelect={() => openAuthCredentialsDialog(item)}>
                        <KeyRound className="size-4" />
                        {item.authMode === 'basic'
                          ? t('gatewayRoutesPage.manageAuthCredentials')
                          : t('gatewayRoutesPage.manageBearerTokens')}
                      </DropdownMenuItem>
                    )}
                    {item.tlsMode === 'external' && (
                      <>
                        <DropdownMenuItem disabled={deleting || triggerExternalCert.isPending} onSelect={() => triggerExternalCert.mutate({ force: false, routeId: item.id })}>
                          <ShieldCheck className="size-4" />
                          {t('gatewayRoutesPage.triggerExternalCert')}
                        </DropdownMenuItem>
                        <DropdownMenuItem disabled={deleting || triggerExternalCert.isPending} onSelect={() => triggerExternalCert.mutate({ force: true, routeId: item.id })}>
                          <RefreshCw className="size-4" />
                          {t('gatewayRoutesPage.forceExternalCert')}
                        </DropdownMenuItem>
                      </>
                    )}
                    <DropdownMenuSeparator />
                    <DropdownMenuItem disabled={deleting} variant="destructive" onSelect={() => setRouteToDelete(item)}>
                      <Trash2 className="size-4" />
                      {t('common.delete')}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            )
          } },
        ]}
        emptyActions={deploymentTargets.length > 0 && (
          <Button type="button" variant="outline" onClick={() => openRouteDialog()}>
            <Plus className="size-4" />
            {t('gatewayRoutesPage.createRoute')}
          </Button>
        )}
        emptyTitle={t('gatewayRoutesPage.emptyRoutes')}
        error={listState.error && { ...listState.error, description: t('gatewayRoutesPage.listLoadFailedDescription'), title: t('gatewayRoutesPage.listLoadFailedTitle') }}
        items={routes}
        loading={listState.loading}
        rowKey={item => item.id}
      />
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-2xl" scrollable>
          <DialogHeader>
            <DialogTitle>{editingRoute ? t('gatewayRoutesPage.editRoute') : t('gatewayRoutesPage.createRoute')}</DialogTitle>
            <DialogDescription>{t('gatewayRoutesPage.routeDialogDescription')}</DialogDescription>
          </DialogHeader>
          <form className="flex min-h-0 flex-1 flex-col overflow-hidden" onSubmit={form.handleSubmit(values => saveRoute.mutate(values))}>
            <DialogBody className="grid gap-3">
              {editingRoute ? null : <EgressExceptionWarning context="route" projectId={projectId} />}
              <ProgressiveSection
                defaultOpen
                description={t('gatewayRoutesPage.basicGatewayConfigDescription')}
                title={t('gatewayRoutesPage.basicGatewayConfig')}
              >
                <GatewayRouteFormFields
                  control={form.control}
                  deploymentTargets={deploymentTargetOptions}
                  domainSuffixError={runtimeClusters.isError}
                  domainSuffixLoading={runtimeClusters.isPending}
                  domainSuffixOptions={domainSuffixOptions}
                  domainSuffixRetrying={runtimeClusters.isFetching}
                  enabledField={enabledField}
                  errors={form.formState.errors}
                  gatewayAuthLoading={gatewayAuthLoading}
                  gatewayAuthSupported={gatewayAuthSupported}
                  gatewayPublicPort={selectedRuntimeCluster?.gatewayPublicPort}
                  gatewayPublicScheme={selectedRuntimeCluster?.gatewayPublicScheme}
                  hostField={form.register('host')}
                  hostPlaceholder={defaultHostPlaceholder}
                  pathField={form.register('path', {
                    validate: (value, formValues) =>
                      formValues.pathMatchType !== 'RegularExpression'
                      || validateGatewayRegexPath(value || '')
                      || t('gatewayRoutesPage.pathRegexInvalid'),
                  })}
                  savedOidcClientId={editingRoute?.authConfig?.externalOidc?.clientId}
                  savedOidcIssuerUrl={editingRoute?.authConfig?.externalOidc?.issuerUrl}
                  servicePortOptions={servicePortOptions}
                  onAllowBearerBypassChange={(checked) => {
                    if (!checked)
                      form.setValue('authAllowPlatformPAT', false, { shouldDirty: true })
                  }}
                  onAllowPlatformPATChange={(checked) => {
                    if (!checked && form.getValues('authMode') === 'bearer')
                      form.setValue('authPassUserHeaders', false, { shouldDirty: true })
                  }}
                  onDeploymentTargetChange={(targetId) => {
                    const target = deploymentTargets.find(item => item.id === targetId)
                    form.setValue('servicePort', deploymentTargetPrimaryServicePort(target), { shouldDirty: true, shouldValidate: true })
                    form.setValue('domainSuffix', firstGatewayDomainSuffix(target, runtimeClusters.data ?? []), { shouldDirty: true, shouldValidate: true })
                    const nextCluster = runtimeClusterForDeploymentTarget(target, runtimeClusters.data ?? [])
                    if (!runtimeClusterSupportsGatewayAuth(nextCluster)) {
                      if (form.getValues('authMode') !== 'none') {
                        form.setValue('authMode', 'none', { shouldDirty: true, shouldValidate: true })
                        toast.info(t('gatewayRoutesPage.authModeResetToPublicNotice'))
                      }
                      if (form.getValues('rateLimitEnabled')) {
                        form.setValue('rateLimitEnabled', false, { shouldDirty: true, shouldValidate: true })
                      }
                    }
                  }}
                  onRetryDomainSuffix={() => void runtimeClusters.refetch()}
                />
                {inlineShowNewNotice && (
                  <div className="flex items-start gap-2 rounded-control border border-warning-border bg-warning-subtle px-3 py-2 text-xs text-warning">
                    <Lock aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
                    <span>
                      {selectedAuthMode === 'basic'
                        ? t('gatewayRoutesPage.authModeCreateNotice')
                        : t('gatewayRoutesPage.authModeBearerCreateNotice')}
                    </span>
                  </div>
                )}
                {inlineShowManageBar && activeEditingRoute && (
                  <div
                    className={inlineCredentialsWarn
                      ? 'flex flex-wrap items-center justify-between gap-2 rounded-control border border-warning-border bg-warning-subtle px-3 py-2 text-xs text-warning'
                      : 'flex flex-wrap items-center justify-between gap-2 rounded-control border border-border bg-surface-subtle px-3 py-2 text-xs text-muted-foreground'}
                  >
                    <span className="flex items-center gap-1.5">
                      {inlineCredentialsWarn && <Lock aria-hidden="true" className="size-3.5 shrink-0" />}
                      {selectedAuthMode === 'basic'
                        ? (inlineCredentialCount === 0
                            ? t('gatewayRoutesPage.authCredentialsInlineEmptyHint')
                            : t('gatewayRoutesPage.authCredentialsInlineHint', { count: inlineCredentialCount }))
                        : (inlineCredentialCount === 0
                            ? t('gatewayRoutesPage.bearerTokensInlineEmptyHint')
                            : t('gatewayRoutesPage.bearerTokensInlineHint', { count: inlineCredentialCount }))}
                    </span>
                    <Button
                      disabled={Boolean(activeEditingRoute.deleteStatus && activeEditingRoute.deleteStatus !== 'active')}
                      size="sm"
                      type="button"
                      variant="outline"
                      onClick={() => openAuthCredentialsDialog(activeEditingRoute)}
                    >
                      <KeyRound className="size-3.5" />
                      {selectedAuthMode === 'basic'
                        ? t('gatewayRoutesPage.manageAuthCredentials')
                        : t('gatewayRoutesPage.manageBearerTokens')}
                    </Button>
                  </div>
                )}
              </ProgressiveSection>
              <ProgressiveSection
                key={`rate-limit-${editingRoute?.id ?? 'new'}`}
                defaultOpen={Boolean(editingRoute?.rateLimit?.average)}
                description={t('gatewayRoutesPage.rateLimitSectionDescription')}
                summary={
                  selectedRateLimitEnabled
                    ? t('gatewayRoutesPage.rateLimitSummaryOn', {
                        average: selectedRateLimitAverage || '100',
                        burst: selectedRateLimitBurst || selectedRateLimitAverage || '100',
                        period: selectedRateLimitPeriod,
                      })
                    : t('gatewayRoutesPage.rateLimitSummaryOff')
                }
                title={t('gatewayRoutesPage.rateLimitSectionTitle')}
              >
                <ControlledCheckboxField
                  description={!gatewayAuthLoading && !gatewayAuthSupported ? t('gatewayRoutesPage.rateLimitUnsupportedHint') : t('gatewayRoutesPage.rateLimitEnabledHint')}
                  disabled={gatewayAuthLoading || !gatewayAuthSupported}
                  field={rateLimitEnabledField}
                >
                  {t('gatewayRoutesPage.rateLimitEnabled')}
                </ControlledCheckboxField>
                {selectedRateLimitEnabled && (
                  <div className="grid gap-3 md:grid-cols-3">
                    <Field
                      error={form.formState.errors.rateLimitAverage?.message}
                      hint={t('gatewayRoutesPage.rateLimitAverageHint')}
                      label={t('gatewayRoutesPage.rateLimitAverage')}
                      required
                    >
                      <Input
                        {...form.register('rateLimitAverage', {
                          validate: (value, formValues) => {
                            if (!formValues.rateLimitEnabled)
                              return true
                            return parseStrictRateLimitInt(value || '') !== null || t('gatewayRoutesPage.rateLimitValueInvalid')
                          },
                        })}
                        aria-invalid={Boolean(form.formState.errors.rateLimitAverage)}
                        inputMode="numeric"
                        max={1000000}
                        min={1}
                        placeholder="100"
                        step={1}
                        type="number"
                      />
                    </Field>
                    <Field
                      error={form.formState.errors.rateLimitBurst?.message}
                      hint={t('gatewayRoutesPage.rateLimitBurstHint')}
                      label={t('gatewayRoutesPage.rateLimitBurst')}
                    >
                      <Input
                        {...form.register('rateLimitBurst', {
                          validate: (value, formValues) => {
                            if (!formValues.rateLimitEnabled)
                              return true
                            const trimmed = (value || '').trim()
                            if (!trimmed)
                              return true
                            return parseStrictRateLimitInt(trimmed) !== null || t('gatewayRoutesPage.rateLimitValueInvalid')
                          },
                        })}
                        aria-invalid={Boolean(form.formState.errors.rateLimitBurst)}
                        inputMode="numeric"
                        max={1000000}
                        min={1}
                        placeholder="200"
                        step={1}
                        type="number"
                      />
                    </Field>
                    <Field
                      hint={t('gatewayRoutesPage.rateLimitPeriodHint')}
                      label={t('gatewayRoutesPage.rateLimitPeriod')}
                    >
                      {fieldControl => (
                        <Controller
                          control={form.control}
                          name="rateLimitPeriod"
                          render={({ field }) => (
                            <Select value={field.value || '1s'} onValueChange={field.onChange}>
                              <SelectTrigger {...fieldControl} className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="1s">{t('gatewayRoutesPage.rateLimitPeriod1s')}</SelectItem>
                                <SelectItem value="10s">{t('gatewayRoutesPage.rateLimitPeriod10s')}</SelectItem>
                                <SelectItem value="1m">{t('gatewayRoutesPage.rateLimitPeriod1m')}</SelectItem>
                                <SelectItem value="1h">{t('gatewayRoutesPage.rateLimitPeriod1h')}</SelectItem>
                              </SelectContent>
                            </Select>
                          )}
                        />
                      )}
                    </Field>
                  </div>
                )}
              </ProgressiveSection>
              <ProgressiveSection
                description={t('gatewayRoutesPage.advancedGatewayConfigDescription')}
                title={t('gatewayRoutesPage.advancedGatewayConfig')}
              >
                <div className="grid gap-3 md:grid-cols-2">
                  <Field error={form.formState.errors.parentGatewayName?.message} hint={t('gatewayRoutesPage.parentGatewayNameHint')} label={t('gatewayRoutesPage.parentGatewayName')}>
                    <Input {...form.register('parentGatewayName')} aria-invalid={Boolean(form.formState.errors.parentGatewayName)} placeholder={t('gatewayRoutesPage.parentGatewayNamePlaceholder')} />
                  </Field>
                  <Field error={form.formState.errors.parentGatewayNamespace?.message} hint={t('gatewayRoutesPage.parentGatewayNamespaceHint')} label={t('gatewayRoutesPage.parentGatewayNamespace')}>
                    <Input {...form.register('parentGatewayNamespace')} aria-invalid={Boolean(form.formState.errors.parentGatewayNamespace)} placeholder={t('gatewayRoutesPage.parentGatewayNamespacePlaceholder')} />
                  </Field>
                  <Field error={form.formState.errors.pathMatchType?.message} hint={t('gatewayRoutesPage.pathMatchTypeHint')} label={t('gatewayRoutesPage.pathMatchType')}>
                    {fieldControl => (
                      <Controller
                        control={form.control}
                        name="pathMatchType"
                        render={({ field }) => (
                          <Select value={field.value || undefined} onValueChange={field.onChange}>
                            <SelectTrigger {...fieldControl} className="w-full">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="PathPrefix">{t('gatewayRoutesPage.pathMatchPrefix')}</SelectItem>
                              <SelectItem value="Exact">{t('gatewayRoutesPage.pathMatchExact')}</SelectItem>
                              <SelectItem value="RegularExpression">{t('gatewayRoutesPage.pathMatchRegex')}</SelectItem>
                            </SelectContent>
                          </Select>
                        )}
                      />
                    )}
                  </Field>
                  <Field error={form.formState.errors.backendWeight?.message} hint={t('gatewayRoutesPage.backendWeightHint')} label={t('gatewayRoutesPage.backendWeight')}>
                    <Input {...form.register('backendWeight', { valueAsNumber: true })} aria-invalid={Boolean(form.formState.errors.backendWeight)} min={1} type="number" />
                  </Field>
                  <Field error={form.formState.errors.hostnameAliases?.message} hint={t('gatewayRoutesPage.hostnameAliasesHint')} label={t('gatewayRoutesPage.hostnameAliases')}>
                    <Input {...form.register('hostnameAliases')} aria-invalid={Boolean(form.formState.errors.hostnameAliases)} placeholder={t('gatewayRoutesPage.hostnameAliasesPlaceholder')} />
                  </Field>
                </div>
                <Field error={form.formState.errors.requestHeaders?.message} hint={t('gatewayRoutesPage.requestHeadersHint')} label={t('gatewayRoutesPage.requestHeaders')}>
                  <Textarea {...form.register('requestHeaders')} aria-invalid={Boolean(form.formState.errors.requestHeaders)} placeholder={t('gatewayRoutesPage.headersPlaceholder')} rows={4} />
                </Field>
                <Field error={form.formState.errors.responseHeaders?.message} hint={t('gatewayRoutesPage.responseHeadersHint')} label={t('gatewayRoutesPage.responseHeaders')}>
                  <Textarea {...form.register('responseHeaders')} aria-invalid={Boolean(form.formState.errors.responseHeaders)} placeholder={t('gatewayRoutesPage.headersPlaceholder')} rows={4} />
                </Field>
                <Field error={form.formState.errors.urlRewrite?.message} hint={t('gatewayRoutesPage.urlRewriteHint')} label={t('gatewayRoutesPage.urlRewrite')}>
                  <Textarea {...form.register('urlRewrite')} aria-invalid={Boolean(form.formState.errors.urlRewrite)} placeholder={t('gatewayRoutesPage.urlRewritePlaceholder')} rows={3} />
                </Field>
                <Field error={form.formState.errors.requestRedirect?.message} hint={t('gatewayRoutesPage.requestRedirectHint')} label={t('gatewayRoutesPage.requestRedirect')}>
                  <Textarea {...form.register('requestRedirect')} aria-invalid={Boolean(form.formState.errors.requestRedirect)} placeholder={t('gatewayRoutesPage.requestRedirectPlaceholder')} rows={3} />
                </Field>
              </ProgressiveSection>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button disabled={saveRoute.isPending} type="button" variant="outline">{t('common.cancel')}</Button>
              </DialogClose>
              <Button disabled={!form.formState.isValid || saveRoute.isPending} type="submit">{editingRoute ? t('common.save') : t('gatewayRoutesPage.createRoute')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        cancelText={t('common.cancel')}
        confirmText={t('common.delete')}
        description={routeToDelete ? t('gatewayRoutesPage.deleteRouteDescription', { name: gatewayRouteDisplayName(routeToDelete) }) : ''}
        open={Boolean(routeToDelete)}
        pending={deleteRoute.isPending}
        title={t('gatewayRoutesPage.deleteRouteTitle')}
        onConfirm={() => routeToDelete && deleteRoute.mutate(routeToDelete.id)}
        onOpenChange={open => !open && setRouteToDelete(null)}
      />
      <GatewayRouteAuthCredentialsDialog
        key={authCredentialsRoute?.id ?? 'closed'}
        open={Boolean(authCredentialsRoute)}
        projectId={projectId}
        returnFocusTo={authCredentialsReturnFocusRef.current}
        route={authCredentialsRoute}
        onOpenChange={open => !open && setAuthCredentialsRoute(null)}
      />
    </div>
  )
}

/** 访问入口在确认框和可访问名称中的称呼：优先完整访问地址，其次域名。 */
function gatewayRouteDisplayName(item: GatewayRoute) {
  return gatewayRouteAccessUrl(item) || item.host || item.id
}

function gatewayRouteEffectiveStatus(item: GatewayRoute) {
  return item.enabled ? item.status : 'disabled'
}

function gatewayRouteTargetLabel(item: GatewayRoute, targets: DeploymentTarget[]) {
  return targets.find(target => target.id === item.deploymentTargetId)?.name ?? '-'
}

function GatewayRouteTlsSummary({ item }: { item: GatewayRoute }) {
  const { t } = useTranslation()
  const displayStatus = item.tlsMode === 'manual-cert' ? 'manual' : item.certificateStatus
  const failureMessage = item.certificateStatus === 'failed' ? item.certificateMessage?.trim() : ''
  const expiresAt = (item.certificateStatus === 'issued' || item.certificateStatus === 'ready' || item.certificateStatus === 'expired' || item.certificateStatus === 'degraded') && item.certificateNotAfter
    ? formatAbsoluteDateTime(item.certificateNotAfter)
    : ''
  const issuerKind = item.certificateIssuerKind?.trim()
  const issuerName = item.certificateIssuerName?.trim()
  const hasDetails = Boolean(failureMessage || expiresAt || issuerKind || issuerName)
  const summary = (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <span>{t(gatewayRouteTlsModeLabels[item.tlsMode])}</span>
      <StatusValueBadge labelKeyPrefix="gatewayRoutesPage.certificateStatuses" value={displayStatus} />
    </span>
  )

  if (!hasDetails)
    return summary

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="inline-flex w-fit max-w-full" tabIndex={0}>
          {summary}
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-96 whitespace-pre-wrap break-words leading-5" side="top">
        <dl className="grid gap-2">
          {failureMessage && (
            <div>
              <dt className="font-medium">{t('gatewayRoutesPage.certificateFailure')}</dt>
              <dd>{failureMessage}</dd>
            </div>
          )}
          {expiresAt && (
            <div>
              <dt className="font-medium">{t('gatewayRoutesPage.certificateExpiresAt')}</dt>
              <dd>{expiresAt}</dd>
            </div>
          )}
          {issuerKind && (
            <div>
              <dt className="font-medium">{t('gatewayRoutesPage.certificateIssuerKind')}</dt>
              <dd>{issuerKind}</dd>
            </div>
          )}
          {issuerName && (
            <div>
              <dt className="font-medium">{t('gatewayRoutesPage.certificateIssuerName')}</dt>
              <dd>{issuerName}</dd>
            </div>
          )}
        </dl>
      </TooltipContent>
    </Tooltip>
  )
}

function GatewayRouteSummary({ item }: { item: GatewayRoute }) {
  const { t } = useTranslation()
  const url = item.enabled ? gatewayRouteAccessUrl(item) : ''
  const authMode = item.authMode || 'none'
  const credentialCount = item.authCredentialCount ?? 0
  const ssoScope = item.authConfig?.ssoScope || 'project_members'
  return (
    <div className="min-w-0">
      <div className="flex flex-wrap items-center gap-2">
        {url
          ? <AccessUrlLink className="text-sm" url={url} />
          : <span className="block truncate font-mono text-sm text-muted-foreground" title={item.host}>{item.host || '-'}</span>}
        {authMode === 'basic' && (
          <StatusBadge tone={credentialCount > 0 ? 'info' : 'warning'}>
            <Lock aria-hidden="true" className="size-3" />
            {credentialCount > 0
              ? t('gatewayRoutesPage.authBadgeBasicCount', { count: credentialCount })
              : t('gatewayRoutesPage.authBadgeBasicEmpty')}
          </StatusBadge>
        )}
        {authMode === 'bearer' && (
          <StatusBadge tone={credentialCount > 0 || item.authConfig?.allowPlatformPAT ? 'info' : 'warning'}>
            <KeyRound aria-hidden="true" className="size-3" />
            {credentialCount > 0
              ? t('gatewayRoutesPage.authBadgeBearerCount', { count: credentialCount })
              : item.authConfig?.allowPlatformPAT
                ? t('gatewayRoutesPage.authBadgeBearerPat')
                : t('gatewayRoutesPage.authBadgeBearerEmpty')}
          </StatusBadge>
        )}
        {authMode === 'platform_sso' && (
          <StatusBadge tone="info">
            <UserCheck aria-hidden="true" className="size-3" />
            {ssoScope === 'project_admins'
              ? t('gatewayRoutesPage.authBadgeSsoAdmins')
              : ssoScope === 'platform_users'
                ? t('gatewayRoutesPage.authBadgeSsoUsers')
                : t('gatewayRoutesPage.authBadgeSsoMembers')}
          </StatusBadge>
        )}
        {authMode === 'external_oidc' && (
          <StatusBadge tone="info">
            <ShieldCheck aria-hidden="true" className="size-3" />
            {item.authConfig?.allowAnonymous
              ? t('gatewayRoutesPage.authBadgeExternalOidcAnonymous')
              : t('gatewayRoutesPage.authBadgeExternalOidcRequired')}
          </StatusBadge>
        )}
        {item.rateLimit?.average && (
          <StatusBadge tone="neutral">
            <Gauge aria-hidden="true" className="size-3" />
            {t('gatewayRoutesPage.rateLimitBadge', {
              average: item.rateLimit.average,
              period: item.rateLimit.period || '1s',
            })}
          </StatusBadge>
        )}
      </div>
      <ResourceDeletionStatus className="mt-1" message={item.deleteMessage} status={item.deleteStatus} />
    </div>
  )
}

function runtimeClusterSupportsGatewayAuth(cluster?: RuntimeCluster) {
  if (!cluster)
    return true
  const gatewayClass = (cluster.gatewayClassName || 'traefik').trim().toLowerCase()
  return gatewayClass === 'traefik'
}

function deploymentTargetPrimaryServicePort(target?: DeploymentTarget) {
  return target?.servicePorts?.[0]?.port || 8080
}

function deploymentTargetServicePortOptions(target: DeploymentTarget) {
  return target.servicePorts.map(item => ({
    label: item.name ? `${item.name} · ${item.port}` : String(item.port),
    value: item.port,
  }))
}

function firstGatewayDomainSuffix(target: DeploymentTarget | undefined, clusters: RuntimeCluster[]) {
  return runtimeClusterDomainSuffixes(runtimeClusterForDeploymentTarget(target, clusters))[0] ?? ''
}

/** 部署配置的生效集群只取后端解析结果（effectiveClusterId），不推断默认集群。 */
function runtimeClusterForDeploymentTarget(target: DeploymentTarget | undefined, clusters: RuntimeCluster[]) {
  if (!target?.effectiveClusterId)
    return undefined
  return clusters.find(cluster => cluster.id === target.effectiveClusterId)
}

function runtimeClusterDomainSuffixes(cluster?: RuntimeCluster) {
  const candidates = cluster?.gatewayDomainSuffixes ?? []
  const seen = new Set<string>()
  const suffixes: string[] = []
  for (const candidate of candidates) {
    const suffix = candidate.trim().toLowerCase().replace(/^\.+|\.+$/g, '')
    if (!suffix || seen.has(suffix))
      continue
    seen.add(suffix)
    suffixes.push(suffix)
  }
  return suffixes
}

function defaultGatewayHostPlaceholder(projectIdentifier: string, applicationIdentifier: string, stage: string | undefined, domainSuffix: string) {
  const suffix = domainSuffix.trim().toLowerCase().replace(/^\.+|\.+$/g, '')
  if (!suffix)
    return ''
  const prefix = [
    gatewayHostSegment(projectIdentifier),
    gatewayHostSegment(applicationIdentifier),
    gatewayHostSegment(stage || 'dev'),
  ].filter(Boolean).join('-')
  return prefix ? `${prefix}.${suffix}` : ''
}

const gatewayHostSegmentPattern = /[^a-z0-9-]+/g

function gatewayHostSegment(value: string) {
  return value.trim().toLowerCase().replace(gatewayHostSegmentPattern, '-').replace(/^-+|-+$/g, '')
}
