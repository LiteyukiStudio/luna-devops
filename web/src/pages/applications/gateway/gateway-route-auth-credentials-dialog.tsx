import type { GatewayRoute, GatewayRouteAuthCredential, GatewayRouteAuthCredentialKind } from '@/api'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { api } from '@/api'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { FormField as Field } from '@/components/common/form-field'
import { formatAbsoluteDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Dialog, DialogBody, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'

const BASIC_AUTH_USERNAME_PATTERN = /^[\w.@-]{1,64}$/

function utf8ByteLength(value: string) {
  return new TextEncoder().encode(value).length
}

function hasControlChar(value: string) {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || (code >= 0x7F && code <= 0x9F))
      return true
  }
  return false
}

export function GatewayRouteAuthCredentialsDialog({
  open,
  projectId,
  returnFocusTo,
  route,
  onOpenChange,
}: {
  open: boolean
  projectId: string
  returnFocusTo?: HTMLElement | null
  route: GatewayRoute | null
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [credentialToDelete, setCredentialToDelete] = useState<GatewayRouteAuthCredential | null>(null)
  const [createdToken, setCreatedToken] = useState<{ id: string, name: string, token: string } | null>(null)
  const [copiedToken, setCopiedToken] = useState(false)

  const credentialKind: GatewayRouteAuthCredentialKind = route?.authMode === 'basic' ? 'basic_user' : 'bearer_token'
  const isBasic = credentialKind === 'basic_user'

  const schema = useMemo(() => (isBasic
    ? z.object({
        expiresInDays: z.number().int().min(0).max(3650),
        name: z.string()
          .trim()
          .min(1, t('common.required'))
          .max(64, t('gatewayRoutesPage.authUsernameInvalid'))
          .refine(
            value => BASIC_AUTH_USERNAME_PATTERN.test(value) && !value.toLowerCase().startsWith('__luna_'),
            t('gatewayRoutesPage.authUsernameInvalid'),
          ),
        password: z.string()
          .refine(value => value.trim().length > 0 && utf8ByteLength(value) >= 8 && utf8ByteLength(value) <= 72, t('gatewayRoutesPage.authPasswordInvalid')),
      })
    : z.object({
        expiresInDays: z.number().int().min(0).max(3650),
        name: z.string()
          .trim()
          .min(1, t('common.required'))
          .max(64, t('gatewayRoutesPage.bearerTokenNameInvalid'))
          .refine(value => !hasControlChar(value), t('gatewayRoutesPage.bearerTokenNameInvalid')),
        password: z.string(),
      })), [isBasic, t])

  const form = useForm<{ expiresInDays: number, name: string, password: string }>({
    defaultValues: { expiresInDays: 90, name: '', password: '' },
    resolver: zodResolver(schema),
  })

  const routeId = route?.id ?? ''
  const credentialsQuery = useQuery({
    enabled: open && Boolean(projectId) && Boolean(routeId),
    queryFn: () => api.listGatewayRouteAuthCredentials(projectId, routeId, credentialKind),
    queryKey: ['gateway-route-auth-credentials', projectId, routeId, credentialKind],
    staleTime: 0,
  })

  const createCredential = useMutation({
    mutationFn: (variables: { expiresInDays?: number, kind: GatewayRouteAuthCredentialKind, name: string, password?: string, routeId: string }) =>
      api.createGatewayRouteAuthCredential(projectId, variables.routeId, {
        kind: variables.kind,
        name: variables.name.trim(),
        ...(variables.kind === 'basic_user'
          ? { password: variables.password ?? '' }
          : { expiresInDays: variables.expiresInDays ?? 0 }),
      }),
    onSuccess: async (created, variables) => {
      toast.success(t(variables.kind === 'basic_user' ? 'gatewayRoutesPage.authCredentialCreated' : 'gatewayRoutesPage.bearerTokenCreated'))
      if (variables.routeId === routeId) {
        form.reset({ expiresInDays: 90, name: '', password: '' })
        if (created.token) {
          setCreatedToken({ id: created.id, name: created.name, token: created.token })
          setCopiedToken(false)
        }
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['gateway-route-auth-credentials', projectId, variables.routeId] }),
        queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] }),
      ])
    },
    onError: error => toast.error(error.message),
  })

  const deleteCredential = useMutation({
    mutationFn: (variables: { routeId: string, credentialId: string }) =>
      api.deleteGatewayRouteAuthCredential(projectId, variables.routeId, variables.credentialId),
    onSuccess: async (_data, variables) => {
      toast.success(t(isBasic ? 'gatewayRoutesPage.authCredentialDeleted' : 'gatewayRoutesPage.bearerTokenDeleted'))
      if (variables.routeId === routeId) {
        setCredentialToDelete(null)
        setCreatedToken(current => (current?.id === variables.credentialId ? null : current))
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['gateway-route-auth-credentials', projectId, variables.routeId] }),
        queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] }),
      ])
    },
    onError: error => toast.error(error.message),
  })

  const items = credentialsQuery.data ?? []

  async function handleCopyToken() {
    if (!createdToken)
      return
    try {
      await navigator.clipboard.writeText(createdToken.token)
      setCopiedToken(true)
      toast.success(t('gatewayRoutesPage.bearerTokenCopied'))
    }
    catch {
      toast.error(t('gatewayRoutesPage.bearerTokenCopyFailed'))
    }
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            form.reset({ expiresInDays: 90, name: '', password: '' })
            setCredentialToDelete(null)
            setCreatedToken(null)
            setCopiedToken(false)
          }
          onOpenChange(nextOpen)
        }}
      >
        <DialogContent
          className="sm:max-w-lg"
          scrollable
          onCloseAutoFocus={(event) => {
            if (returnFocusTo && returnFocusTo.isConnected) {
              event.preventDefault()
              returnFocusTo.focus()
            }
          }}
          onEscapeKeyDown={(event) => {
            if (createdToken && !copiedToken)
              event.preventDefault()
          }}
          onInteractOutside={(event) => {
            if (createdToken && !copiedToken)
              event.preventDefault()
          }}
        >
          <DialogHeader>
            <DialogTitle>
              {isBasic
                ? t('gatewayRoutesPage.authCredentialsDialogTitle')
                : t('gatewayRoutesPage.bearerTokensDialogTitle')}
            </DialogTitle>
            <DialogDescription>
              {route
                ? t(
                    isBasic ? 'gatewayRoutesPage.authCredentialsDialogDescription' : 'gatewayRoutesPage.bearerTokensDialogDescription',
                    { host: route.host || route.id },
                  )
                : ''}
            </DialogDescription>
          </DialogHeader>
          <DialogBody className="grid gap-4">
            {createdToken && (
              <div className="grid gap-2 rounded-container border border-warning-border bg-warning-subtle p-3.5" role="status">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-medium text-warning">
                    {t('gatewayRoutesPage.bearerTokenOnceNotice', { name: createdToken.name })}
                  </span>
                  <Button size="sm" type="button" variant="outline" onClick={() => void handleCopyToken()}>
                    {copiedToken ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    {copiedToken ? t('common.copied') : t('common.copy')}
                  </Button>
                </div>
                <code className="block break-all rounded-control border border-border bg-surface-raised px-2.5 py-2 font-mono text-xs text-foreground select-all">
                  {createdToken.token}
                </code>
              </div>
            )}

            <form
              className="grid gap-3 rounded-container border border-border bg-surface-raised p-4"
              noValidate
              onSubmit={form.handleSubmit(values => routeId && createCredential.mutate({
                expiresInDays: values.expiresInDays,
                kind: credentialKind,
                name: values.name,
                password: values.password,
                routeId,
              }))}
            >
              {isBasic
                ? (
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field error={form.formState.errors.name?.message} label={t('gatewayRoutesPage.authUsername')} required>
                        <Input
                          {...form.register('name')}
                          aria-invalid={Boolean(form.formState.errors.name)}
                          autoComplete="off"
                          disabled={createCredential.isPending}
                          placeholder={t('gatewayRoutesPage.authUsernamePlaceholder')}
                        />
                      </Field>
                      <Field error={form.formState.errors.password?.message} label={t('gatewayRoutesPage.authPassword')} required>
                        <Input
                          {...form.register('password')}
                          aria-invalid={Boolean(form.formState.errors.password)}
                          autoComplete="new-password"
                          disabled={createCredential.isPending}
                          placeholder={t('gatewayRoutesPage.authPasswordPlaceholder')}
                          type="password"
                        />
                      </Field>
                    </div>
                  )
                : (
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field error={form.formState.errors.name?.message} label={t('gatewayRoutesPage.bearerTokenName')} required>
                        <Input
                          {...form.register('name')}
                          aria-invalid={Boolean(form.formState.errors.name)}
                          autoComplete="off"
                          disabled={createCredential.isPending}
                          placeholder={t('gatewayRoutesPage.bearerTokenNamePlaceholder')}
                        />
                      </Field>
                      <Field error={form.formState.errors.expiresInDays?.message} label={t('gatewayRoutesPage.bearerTokenExpiry')}>
                        {fieldControl => (
                          <Controller
                            control={form.control}
                            name="expiresInDays"
                            render={({ field }) => (
                              <Select
                                disabled={createCredential.isPending}
                                value={String(field.value ?? 90)}
                                onValueChange={next => field.onChange(Number(next))}
                              >
                                <SelectTrigger {...fieldControl} className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="7">{t('gatewayRoutesPage.bearerTokenExpiryDays', { count: 7 })}</SelectItem>
                                  <SelectItem value="30">{t('gatewayRoutesPage.bearerTokenExpiryDays', { count: 30 })}</SelectItem>
                                  <SelectItem value="90">{t('gatewayRoutesPage.bearerTokenExpiryDays', { count: 90 })}</SelectItem>
                                  <SelectItem value="365">{t('gatewayRoutesPage.bearerTokenExpiryDays', { count: 365 })}</SelectItem>
                                  <SelectItem value="0">{t('gatewayRoutesPage.bearerTokenExpiryNever')}</SelectItem>
                                </SelectContent>
                              </Select>
                            )}
                          />
                        )}
                      </Field>
                    </div>
                  )}
              <div className="flex items-center justify-between gap-2">
                <p className="text-xs text-muted-foreground">
                  {isBasic ? t('gatewayRoutesPage.authPasswordHint') : t('gatewayRoutesPage.bearerTokenCreateHint')}
                </p>
                <Button disabled={createCredential.isPending} size="sm" type="submit">
                  <Plus className="size-3.5" />
                  {isBasic ? t('gatewayRoutesPage.addAuthCredential') : t('gatewayRoutesPage.addBearerToken')}
                </Button>
              </div>
            </form>

            {credentialsQuery.isPending
              ? (
                  <div aria-busy="true" className="grid gap-2">
                    <Skeleton className="h-12 w-full rounded-control" />
                    <Skeleton className="h-12 w-full rounded-control" />
                  </div>
                )
              : credentialsQuery.isError
                ? (
                    <ErrorState
                      retrying={credentialsQuery.isFetching}
                      title={credentialsQuery.error.message}
                      onRetry={() => void credentialsQuery.refetch()}
                    />
                  )
                : items.length === 0
                  ? (
                      <EmptyState
                        description={t(isBasic ? 'gatewayRoutesPage.authCredentialsEmptyDescription' : 'gatewayRoutesPage.bearerTokensEmptyDescription')}
                        icon={<KeyRound className="size-5" />}
                        title={t(isBasic ? 'gatewayRoutesPage.authCredentialsEmptyTitle' : 'gatewayRoutesPage.bearerTokensEmptyTitle')}
                      />
                    )
                  : (
                      <div className="grid gap-2">
                        {items.map(item => (
                          <div
                            key={item.id}
                            className="flex items-center justify-between gap-3 rounded-control border border-border bg-surface-raised px-3 py-2.5"
                          >
                            <div className="min-w-0 space-y-0.5">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="truncate font-mono text-sm font-medium text-foreground">{item.name}</span>
                                {item.tokenPrefix && (
                                  <code className="rounded bg-surface-subtle px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
                                    {`${item.tokenPrefix}…`}
                                  </code>
                                )}
                              </div>
                              <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
                                <span>{formatAbsoluteDateTime(item.createdAt)}</span>
                                {!isBasic && (
                                  <span>
                                    {item.expiresAt
                                      ? t('gatewayRoutesPage.bearerTokenExpiresAt', { time: formatAbsoluteDateTime(item.expiresAt) })
                                      : t('gatewayRoutesPage.bearerTokenExpiryNever')}
                                  </span>
                                )}
                                {!isBasic && item.lastUsedAt && (
                                  <span>{t('gatewayRoutesPage.bearerTokenLastUsedAt', { time: formatAbsoluteDateTime(item.lastUsedAt) })}</span>
                                )}
                              </div>
                            </div>
                            <Button
                              aria-label={t(isBasic ? 'gatewayRoutesPage.deleteAuthCredentialAria' : 'gatewayRoutesPage.deleteBearerTokenAria', { name: item.name })}
                              disabled={deleteCredential.isPending}
                              size="icon"
                              type="button"
                              variant="ghost"
                              onClick={() => setCredentialToDelete(item)}
                            >
                              <Trash2 className="size-4 text-danger" />
                            </Button>
                          </div>
                        ))}
                      </div>
                    )}
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">{t('common.close')}</Button>
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        cancelText={t('common.cancel')}
        confirmText={t('common.delete')}
        description={credentialToDelete
          ? t(
              isBasic ? 'gatewayRoutesPage.deleteAuthCredentialDescription' : 'gatewayRoutesPage.deleteBearerTokenDescription',
              { name: credentialToDelete.name },
            )
          : ''}
        open={Boolean(credentialToDelete)}
        pending={deleteCredential.isPending}
        title={t(isBasic ? 'gatewayRoutesPage.deleteAuthCredentialTitle' : 'gatewayRoutesPage.deleteBearerTokenTitle')}
        onConfirm={() => {
          if (credentialToDelete && routeId)
            deleteCredential.mutate({ routeId, credentialId: credentialToDelete.id })
        }}
        onOpenChange={nextOpen => !nextOpen && setCredentialToDelete(null)}
      />
    </>
  )
}
