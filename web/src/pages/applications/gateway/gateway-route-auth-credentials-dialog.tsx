import type { GatewayRoute, GatewayRouteAuthCredential } from '@/api'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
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
import { Skeleton } from '@/components/ui/skeleton'

const BASIC_AUTH_USERNAME_PATTERN = /^[\w.@-]{1,64}$/

function utf8ByteLength(value: string) {
  return new TextEncoder().encode(value).length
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

  const schema = useMemo(() => z.object({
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
  }), [t])

  const form = useForm<z.infer<typeof schema>>({
    defaultValues: { name: '', password: '' },
    resolver: zodResolver(schema),
  })

  const routeId = route?.id ?? ''
  const credentialsQuery = useQuery({
    enabled: open && Boolean(projectId) && Boolean(routeId),
    queryFn: () => api.listGatewayRouteAuthCredentials(projectId, routeId),
    queryKey: ['gateway-route-auth-credentials', projectId, routeId],
    staleTime: 0,
  })

  const createCredential = useMutation({
    mutationFn: (variables: { routeId: string, name: string, password: string }) =>
      api.createGatewayRouteAuthCredential(projectId, variables.routeId, {
        kind: 'basic_user',
        name: variables.name.trim(),
        password: variables.password,
      }),
    onSuccess: async (_data, variables) => {
      toast.success(t('gatewayRoutesPage.authCredentialCreated'))
      if (variables.routeId === routeId)
        form.reset({ name: '', password: '' })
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
      toast.success(t('gatewayRoutesPage.authCredentialDeleted'))
      if (variables.routeId === routeId)
        setCredentialToDelete(null)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['gateway-route-auth-credentials', projectId, variables.routeId] }),
        queryClient.invalidateQueries({ queryKey: ['gateway-routes', projectId] }),
      ])
    },
    onError: error => toast.error(error.message),
  })

  const items = credentialsQuery.data ?? []

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            form.reset({ name: '', password: '' })
            setCredentialToDelete(null)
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
        >
          <DialogHeader>
            <DialogTitle>{t('gatewayRoutesPage.authCredentialsDialogTitle')}</DialogTitle>
            <DialogDescription>
              {route ? t('gatewayRoutesPage.authCredentialsDialogDescription', { host: route.host || route.id }) : ''}
            </DialogDescription>
          </DialogHeader>
          <DialogBody className="grid gap-4">
            <form
              className="grid gap-3 rounded-container border border-border bg-surface-raised p-4"
              noValidate
              onSubmit={form.handleSubmit(values => routeId && createCredential.mutate({ routeId, name: values.name, password: values.password }))}
            >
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
              <div className="flex items-center justify-between gap-2">
                <p className="text-xs text-muted-foreground">{t('gatewayRoutesPage.authPasswordHint')}</p>
                <Button disabled={createCredential.isPending} size="sm" type="submit">
                  <Plus className="size-3.5" />
                  {t('gatewayRoutesPage.addAuthCredential')}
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
                        description={t('gatewayRoutesPage.authCredentialsEmptyDescription')}
                        icon={<KeyRound className="size-5" />}
                        title={t('gatewayRoutesPage.authCredentialsEmptyTitle')}
                      />
                    )
                  : (
                      <div className="grid gap-2">
                        {items.map(item => (
                          <div
                            key={item.id}
                            className="flex items-center justify-between gap-3 rounded-control border border-border bg-surface-raised px-3 py-2.5"
                          >
                            <div className="min-w-0">
                              <div className="truncate font-mono text-sm font-medium text-foreground">{item.name}</div>
                              <div className="text-xs text-muted-foreground">
                                {formatAbsoluteDateTime(item.createdAt)}
                              </div>
                            </div>
                            <Button
                              aria-label={t('gatewayRoutesPage.deleteAuthCredentialAria', { name: item.name })}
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
        description={credentialToDelete ? t('gatewayRoutesPage.deleteAuthCredentialDescription', { name: credentialToDelete.name }) : ''}
        open={Boolean(credentialToDelete)}
        pending={deleteCredential.isPending}
        title={t('gatewayRoutesPage.deleteAuthCredentialTitle')}
        onConfirm={() => {
          if (credentialToDelete && routeId)
            deleteCredential.mutate({ routeId, credentialId: credentialToDelete.id })
        }}
        onOpenChange={nextOpen => !nextOpen && setCredentialToDelete(null)}
      />
    </>
  )
}
