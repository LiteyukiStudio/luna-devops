import type { User } from '@/api'
import type { DataListColumn } from '@/components/common/data-list'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Save, UserPlus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { api, ApiError } from '@/api'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { DataList } from '@/components/common/data-list'
import { EditActionButton } from '@/components/common/edit-action-button'
import { FormField as Field } from '@/components/common/form-field'
import { PageChromeTools } from '@/components/common/page-chrome'
import { PageShell } from '@/components/common/page-shell'
import { StatusBadge, StatusValueBadge } from '@/components/common/status-badge'
import { formatAbsoluteDateTime } from '@/components/common/time-format'
import { UserAvatar } from '@/components/common/user-avatar'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import i18next from '@/i18n'
import { useBillingAmountDisplay } from '@/lib/billing-display'
import { PLATFORM_ROLES, PlatformRole } from '@/lib/roles'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'

const schema = z.object({
  email: z.string().email({ error: () => i18next.t('common.validEmailRequired') }),
  name: z.string().min(1, { error: () => i18next.t('usersPage.nameRequired') }),
  password: z.string(),
  role: z.enum(PLATFORM_ROLES),
  language: z.enum(['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR']),
  disabled: z.boolean(),
})

type UserForm = z.infer<typeof schema>

const defaultValues: UserForm = {
  email: '',
  name: '',
  password: '',
  role: PlatformRole.User,
  language: 'zh-CN',
  disabled: false,
}

const PAGE_SIZE_OPTIONS = [10, 20, 50, 100]

export function UsersPage() {
  const { i18n, t } = useTranslation()
  const queryClient = useQueryClient()
  const billingDisplay = useBillingAmountDisplay(i18n.language)
  const [editingUser, setEditingUser] = useState<User | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const { page, pageSize, setPage, setPageSize } = usePaginationSearchParams({
    defaultPageSize: 10,
    pageSizeOptions: PAGE_SIZE_OPTIONS,
  })
  const [search, setSearch] = useState('')
  const users = useQuery({
    queryKey: ['users', page, pageSize, search],
    queryFn: () => api.listUsers({ page, pageSize, search, sortBy: 'createdAt', sortOrder: 'desc' }),
  })
  const form = useForm<UserForm>({ resolver: zodResolver(schema), mode: 'onChange', defaultValues })
  const password = form.watch('password')
  const passwordError = !editingUser && password.length < 8 ? t('usersPage.passwordMin') : form.formState.errors.password?.message
  const canSubmit = form.formState.isValid && (editingUser || password.length >= 8)

  useEffect(() => {
    if (!editingUser) {
      form.reset(defaultValues)
      return
    }
    form.reset({
      email: editingUser.email,
      name: editingUser.name,
      password: '',
      role: editingUser.role,
      language: editingUser.language,
      disabled: editingUser.disabled,
    })
  }, [editingUser, form])

  const save = useMutation({
    mutationFn: (values: UserForm) => {
      if (editingUser)
        return api.updateUser(editingUser.id, values)
      return api.createUser(values)
    },
    onSuccess: () => {
      toast.success(editingUser ? t('usersPage.updated') : t('usersPage.created'))
      if (!editingUser)
        setPage(1)
      setEditingUser(null)
      setDialogOpen(false)
      form.reset(defaultValues)
      queryClient.invalidateQueries({ queryKey: ['users'] })
    },
    onError: error => toast.error(error.message),
  })

  const userItems = users.data?.items ?? []
  const columns: DataListColumn<User>[] = [
    {
      key: 'name',
      header: t('usersPage.name'),
      width: 'primary',
      render: user => (
        <div className="flex min-w-0 items-center gap-3">
          <UserAvatar className="size-9" user={user} />
          <div className="min-w-0">
            <p className="truncate font-medium text-foreground">{user.name}</p>
            <p className="truncate text-xs text-muted-foreground">{user.email}</p>
          </div>
        </div>
      ),
    },
    {
      key: 'role',
      header: t('usersPage.globalRole'),
      width: 'compact',
      render: user => <span className="text-sm text-muted-foreground">{user.role === PlatformRole.Admin ? t('usersPage.platformAdmin') : t('usersPage.normalUser')}</span>,
    },
    {
      key: 'authentication',
      header: t('usersPage.authentication'),
      width: 'secondary',
      render: user => (
        <span className="inline-flex items-center gap-2 text-sm text-muted-foreground">
          {t('usersPage.passwordLogin')}
          <StatusBadge tone="neutral">{user.passwordSet ? t('common.enabled') : t('common.disabled')}</StatusBadge>
        </span>
      ),
    },
    {
      key: 'language',
      header: t('language'),
      width: 'compact',
      cellClassName: 'text-muted-foreground',
      mobile: 'hidden',
      render: (user) => {
        const languageKeys: Record<string, string> = { 'zh-CN': 'languages.zhCN', 'zh-TW': 'languages.zhTW', 'en-US': 'languages.enUS', 'ja-JP': 'languages.jaJP', 'ko-KR': 'languages.koKR' }
        return t(languageKeys[user.language] ?? 'languages.zhCN')
      },
    },
    {
      key: 'status',
      header: t('usersPage.status'),
      width: 'status',
      render: user => <StatusValueBadge value={user.disabled ? 'disabled' : 'active'} />,
    },
    {
      key: 'balance',
      header: t('usersPage.balance'),
      width: 'number',
      cellClassName: 'font-medium tabular-nums',
      mobile: 'hidden',
      render: user => billingDisplay.formatAmountWithUnit(user.balanceCredits),
    },
    {
      key: 'createdAt',
      header: t('usersPage.createdAt'),
      width: 'compact',
      cellClassName: 'whitespace-nowrap text-muted-foreground',
      mobile: 'hidden',
      render: user => formatAbsoluteDateTime(user.createdAt),
    },
    {
      key: 'actions',
      header: t('usersPage.actions'),
      className: 'text-right whitespace-nowrap',
      sticky: 'right',
      width: 'actions',
      render: user => (
        <div className="flex justify-end">
          <EditActionButton
            type="button"
            label={t('edit')}
            onClick={() => {
              setEditingUser(user)
              setDialogOpen(true)
            }}
          />
        </div>
      ),
    },
  ]

  return (
    <PageShell>
      <PageChromeTools>
        <Button
          onClick={() => {
            setEditingUser(null)
            form.reset(defaultValues)
            setDialogOpen(true)
          }}
        >
          <UserPlus size={16} />
          {t('usersPage.createTitle')}
        </Button>
      </PageChromeTools>
      <DataList
        columns={columns}
        emptyDescription={t('usersPage.emptyDescription')}
        emptyMode={search ? 'filtered' : 'actionable'}
        emptyTitle={t('usersPage.emptyTitle')}
        error={users.isError
          ? {
              description: users.error instanceof ApiError && users.error.status === 403
                ? t('common.platformAdminPermissionRequired')
                : (users.error instanceof Error ? users.error.message : undefined),
              onRetry: () => void users.refetch(),
              retrying: users.isFetching,
              title: t('usersPage.loadFailedTitle'),
            }
          : undefined}
        items={userItems}
        loading={users.isPending}
        pagination={{
          defaultPageSize: 10,
          page: users.data?.page ?? page,
          pageSize: users.data?.pageSize ?? pageSize,
          pageSizeOptions: PAGE_SIZE_OPTIONS,
          syncSearchParams: true,
          total: users.data?.total ?? 0,
          totalPages: users.data?.totalPages ?? 0,
          pageInfoLabel: t('pagination.pageInfo', {
            page: users.data?.page ?? page,
            totalPages: users.data?.totalPages ?? 0,
            total: users.data?.total ?? 0,
          }),
          onPageChange: setPage,
          onPageSizeChange: setPageSize,
        }}
        rowKey={user => user.id}
        search={{
          value: search,
          placeholder: t('usersPage.searchPlaceholder'),
          onChange: (value) => {
            setSearch(value)
            setPage(1)
          },
        }}
      />

      <Dialog
        open={dialogOpen}
        onOpenChange={(open) => {
          setDialogOpen(open)
          if (!open) {
            setEditingUser(null)
            form.reset(defaultValues)
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editingUser ? t('usersPage.editTitle') : t('usersPage.createTitle')}</DialogTitle>
            <DialogDescription>{t('usersPage.description')}</DialogDescription>
          </DialogHeader>
          <form className="grid gap-3" onSubmit={form.handleSubmit(values => save.mutate(values))}>
            <Field error={form.formState.errors.email?.message} hint={t('usersPage.emailHint')} label={t('usersPage.email')} required>
              <Input {...form.register('email')} aria-invalid={Boolean(form.formState.errors.email)} autoComplete="username" type="email" />
            </Field>
            <Field error={form.formState.errors.name?.message} hint={t('usersPage.nameHint')} label={t('usersPage.name')} required>
              <Input {...form.register('name')} aria-invalid={Boolean(form.formState.errors.name)} autoComplete="name" />
            </Field>
            <Field error={passwordError} hint={editingUser ? t('usersPage.resetPasswordHint') : t('usersPage.passwordHint')} label={editingUser ? t('usersPage.resetPassword') : t('usersPage.password')} required={!editingUser}>
              <Input {...form.register('password')} aria-invalid={Boolean(passwordError)} autoComplete="new-password" placeholder={editingUser ? t('usersPage.resetPasswordPlaceholder') : t('usersPage.passwordPlaceholder')} type="password" />
            </Field>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field error={form.formState.errors.role?.message} hint={t('usersPage.globalRoleHint')} label={t('usersPage.globalRole')} required>
                {fieldControl => (
                  <Controller
                    control={form.control}
                    name="role"
                    render={({ field }) => (
                      <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                        <SelectTrigger {...fieldControl} ref={field.ref} className="w-full" onBlur={field.onBlur}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value={PlatformRole.User}>{t('usersPage.normalUser')}</SelectItem>
                          <SelectItem value={PlatformRole.Admin}>{t('usersPage.platformAdmin')}</SelectItem>
                        </SelectContent>
                      </Select>
                    )}
                  />
                )}
              </Field>
              <Field error={form.formState.errors.language?.message} hint={t('usersPage.languageHint')} label={t('language')} required>
                {fieldControl => (
                  <Controller
                    control={form.control}
                    name="language"
                    render={({ field }) => (
                      <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                        <SelectTrigger {...fieldControl} ref={field.ref} className="w-full" onBlur={field.onBlur}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="zh-CN">{t('languages.zhCN')}</SelectItem>
                          <SelectItem value="zh-TW">{t('languages.zhTW')}</SelectItem>
                          <SelectItem value="en-US">{t('languages.enUS')}</SelectItem>
                          <SelectItem value="ja-JP">{t('languages.jaJP')}</SelectItem>
                          <SelectItem value="ko-KR">{t('languages.koKR')}</SelectItem>
                        </SelectContent>
                      </Select>
                    )}
                  />
                )}
              </Field>
            </div>
            <Controller
              control={form.control}
              name="disabled"
              render={({ field }) => (
                <ControlledCheckboxField field={field}>
                  {t('usersPage.disabled')}
                </ControlledCheckboxField>
              )}
            />
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setDialogOpen(false)
                  setEditingUser(null)
                }}
              >
                {t('common.cancel')}
              </Button>
              <Button disabled={save.isPending || !canSubmit} type="submit">
                {editingUser ? <Save size={16} /> : <UserPlus size={16} />}
                {editingUser ? t('usersPage.save') : t('usersPage.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </PageShell>
  )
}
