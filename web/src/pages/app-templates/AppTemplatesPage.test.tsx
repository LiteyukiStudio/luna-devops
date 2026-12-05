import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { PlatformRole } from '@/lib/roles'
import { AppTemplatesPage } from './AppTemplatesPage'

const mocks = vi.hoisted(() => ({
  createPlatformAppTemplate: vi.fn(),
  createProjectVolume: vi.fn(),
  deletePlatformAppTemplate: vi.fn(),
  exportPlatformAppTemplate: vi.fn(),
  getAppTemplate: vi.fn(),
  getProject: vi.fn(),
  getProjectVolume: vi.fn(),
  importPlatformAppTemplate: vi.fn(),
  installAppTemplate: vi.fn(),
  listAppTemplates: vi.fn(),
  listPlatformAppTemplates: vi.fn(),
  listProjectVolumes: vi.fn(),
  listProjectVolumeStorageClasses: vi.fn(),
  listProjects: vi.fn(),
  listRuntimeClusters: vi.fn(),
  toastError: vi.fn(),
  toastSuccess: vi.fn(),
  updatePlatformAppTemplate: vi.fn(),
  session: {
    user: {
      id: 'usr_1',
      role: 'user',
    },
  },
}))

vi.mock('@/app/session-context', () => ({
  useSession: () => mocks.session,
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      createPlatformAppTemplate: mocks.createPlatformAppTemplate,
      createProjectVolume: mocks.createProjectVolume,
      deletePlatformAppTemplate: mocks.deletePlatformAppTemplate,
      exportPlatformAppTemplate: mocks.exportPlatformAppTemplate,
      getAppTemplate: mocks.getAppTemplate,
      getProject: mocks.getProject,
      getProjectVolume: mocks.getProjectVolume,
      importPlatformAppTemplate: mocks.importPlatformAppTemplate,
      installAppTemplate: mocks.installAppTemplate,
      listAppTemplates: mocks.listAppTemplates,
      listPlatformAppTemplates: mocks.listPlatformAppTemplates,
      listProjectVolumes: mocks.listProjectVolumes,
      listProjectVolumeStorageClasses: mocks.listProjectVolumeStorageClasses,
      listProjects: mocks.listProjects,
      listRuntimeClusters: mocks.listRuntimeClusters,
      updatePlatformAppTemplate: mocks.updatePlatformAppTemplate,
    },
  }
})

vi.mock('sonner', () => ({
  toast: {
    error: mocks.toastError,
    success: mocks.toastSuccess,
  },
}))

const template = {
  id: 'redis',
  slug: 'redis',
  name: 'Redis',
  description: 'Redis cache',
  category: 'middleware',
  icon: '',
  officialWebsite: 'https://redis.io',
  officialRepository: 'https://github.com/redis/redis',
  popularityWeight: 100,
  featured: false,
  image: 'redis:7-alpine',
  version: '7',
  servicePort: 6379,
  defaultReplicas: 1,
  defaultCPU: '500m',
  defaultMemory: '512Mi',
  dataVolumes: [{ logicalName: 'data', sourceType: 'projectVolume' as const, mountPath: '/data' }],
  components: [],
  values: [{
    key: 'password',
    label: 'Password',
    description: 'Optional Redis password',
    default: '',
    required: false,
    secret: true,
    autoGenerate: false,
  }],
}

const createdVolume = {
  id: 'pvol_new',
  projectId: 'prj_1',
  displayName: 'Redis data',
  clusterId: 'cluster_1',
  namespace: 'project-one',
  claimName: 'pvc-pvol-new',
  ownershipMode: 'managed',
  sourceKind: 'blank',
  lifecycleState: 'provisioning',
  pendingOperation: 'provision',
  availability: 'unavailable',
  capacity: '10Gi',
  capacityBytes: 10 * 1024 * 1024 * 1024,
  storageClassName: 'fast',
  accessMode: 'ReadWriteOnce',
  volumeMode: 'Filesystem',
  bindingSummary: { active: 0, reserved: 0 },
  revision: 1,
  observation: {
    status: 'unavailable',
    exists: false,
    phase: '',
    capacity: '',
    storageClassName: '',
    accessModes: [],
    volumeMode: 'Filesystem',
    boundVolumeName: '',
    observedAt: '',
    observationCode: 'project_volume.not_observed',
  },
  createdAt: '2026-08-29T00:00:00Z',
  updatedAt: '2026-08-29T00:00:00Z',
}

describe('app template installation', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    mocks.session.user.role = PlatformRole.User
    await i18next.changeLanguage('en-US')
    mocks.listAppTemplates.mockResolvedValue([{ ...template, valueCount: 1, requiredValueCount: 0 }])
    mocks.listPlatformAppTemplates.mockResolvedValue([])
    mocks.getAppTemplate.mockResolvedValue(template)
    mocks.listProjects.mockResolvedValue([{
      id: 'prj_1',
      name: 'Project One',
      identifier: 'project-one',
      description: '',
    }])
    mocks.getProject.mockResolvedValue({
      id: 'prj_1',
      name: 'Project One',
      identifier: 'project-one',
      description: '',
      currentUserRole: 'developer',
      currentUserActions: ['project:read', 'project:write', 'volume:read', 'volume:write'],
    })
    mocks.listRuntimeClusters.mockResolvedValue([{ id: 'cluster_1', name: 'Primary cluster', isDefault: true }])
    mocks.listProjectVolumes.mockResolvedValue(page([]))
    mocks.listProjectVolumeStorageClasses.mockResolvedValue(page([{ name: 'fast', isDefault: true }], 'name'))
    mocks.createProjectVolume.mockResolvedValue(createdVolume)
    mocks.getProjectVolume.mockResolvedValue({
      ...createdVolume,
      availability: 'available',
      bindings: [],
      bindingPage: 1,
      bindingPageSize: 20,
      bindingTotal: 0,
      bindingTotalPages: 0,
      recentTransfers: [],
      transferPage: 1,
      transferPageSize: 20,
      transferTotal: 0,
      transferTotalPages: 0,
    })
    mocks.installAppTemplate.mockResolvedValue({
      application: { id: 'app_1', projectId: 'prj_1' },
      deploymentTarget: { id: 'dplt_1' },
      installation: { id: 'atpl_1' },
    })
  })

  it('creates a compatible volume in place, selects it, and installs with its ID', async () => {
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    expect(await within(installDialog).findByText(i18next.t('projectVolumes.deploymentSelectorEmpty'))).toBeInTheDocument()
    const initialIdentifier = (within(installDialog).getByDisplayValue(/^redis-/) as HTMLInputElement).value

    await user.click(within(installDialog).getByRole('button', { name: i18next.t('projectVolumes.create') }))
    const createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    expect(within(createDialog).getByDisplayValue('Primary cluster')).toBeDisabled()
    const blankSource = within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.createSource') })
    const filesystemMode = within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.volumeMode') })
    expect(blankSource).toHaveTextContent(i18next.t('projectVolumes.sourceBlank'))
    expect(blankSource).toBeDisabled()
    expect(filesystemMode).toHaveTextContent(i18next.t('deploymentsPage.kubernetesValues.Filesystem'))
    expect(filesystemMode).toBeDisabled()

    await user.type(within(createDialog).getByPlaceholderText(i18next.t('projectVolumes.displayNamePlaceholder')), 'Redis data')
    await selectComboboxOption(user, within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.storageClass') }), i18next.t('projectVolumes.storageClassDefault', { name: 'fast' }))
    await user.click(within(createDialog).getByRole('button', { name: i18next.t('projectVolumes.create') }))

    await waitFor(() => expect(mocks.createProjectVolume).toHaveBeenCalledWith('prj_1', {
      accessMode: 'ReadWriteOnce',
      capacity: '10Gi',
      clusterId: 'cluster_1',
      displayName: 'Redis data',
      source: { type: 'blank' },
      storageClassName: 'fast',
      volumeMode: 'Filesystem',
    }, expect.any(String)))

    const volumeSelect = within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') })
    await waitFor(() => expect(volumeSelect).toHaveTextContent('Redis data · 10Gi'))
    expect(within(installDialog).getByDisplayValue(initialIdentifier)).toBeInTheDocument()
    const installButton = within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') })
    expect(installButton).toBeEnabled()
    await user.click(installButton)

    await waitFor(() => expect(mocks.installAppTemplate).toHaveBeenCalledWith('prj_1', 'redis', expect.objectContaining({
      clusterId: 'cluster_1',
      projectVolumeId: 'pvol_new',
    })))
  })

  it('offers the optional recommended Redis password and submits it as a template value', async () => {
    const availableVolume = {
      ...createdVolume,
      id: 'pvol_existing',
      displayName: 'Existing Redis data',
      lifecycleState: 'ready',
      pendingOperation: '',
      availability: 'available',
    }
    mocks.listProjectVolumes.mockResolvedValue(page([availableVolume]))
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    const passwordLabel = i18next.t('appTemplatesPage.valueLabels.password')
    const passwordInput = within(installDialog).getByPlaceholderText(i18next.t('appTemplatesPage.valuePlaceholders.redisPassword'))
    expect(passwordInput).toHaveAccessibleName(passwordLabel)
    expect(passwordInput).toHaveAttribute('type', 'password')
    expect(passwordInput).toHaveAttribute('autocomplete', 'new-password')
    expect(passwordInput).not.toBeRequired()
    expect(passwordInput).toHaveAttribute('placeholder', i18next.t('appTemplatesPage.valuePlaceholders.redisPassword'))

    await user.hover(within(installDialog).getByRole('button', { name: `${passwordLabel}${i18next.t('common.helpSuffix')}` }))
    expect(await screen.findByRole('tooltip')).toHaveTextContent(i18next.t('appTemplatesPage.valueHints.redisPassword'))

    await selectComboboxOption(user, within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') }), 'Existing Redis data · 10Gi')
    await user.type(passwordInput, 'redis-test-password')
    await user.click(within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') }))

    await waitFor(() => expect(mocks.installAppTemplate).toHaveBeenCalledWith('prj_1', 'redis', expect.objectContaining({
      values: { password: 'redis-test-password' },
    })))
    expect(await screen.findByTestId('location')).toHaveTextContent('/projects/prj_1/apps/app_1?tab=deployments')
  })

  it('uses the project detail actions and keeps viewers from creating or installing', async () => {
    mocks.getProject.mockResolvedValue({
      id: 'prj_1',
      name: 'Project One',
      identifier: 'project-one',
      description: '',
      currentUserRole: 'viewer',
      currentUserActions: ['project:read', 'volume:read'],
    })
    const availableVolume = {
      ...createdVolume,
      id: 'pvol_existing',
      displayName: 'Existing Redis data',
      lifecycleState: 'ready',
      pendingOperation: '',
      availability: 'available',
    }
    mocks.listProjectVolumes.mockResolvedValue(page([availableVolume]))
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    await selectComboboxOption(user, within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') }), 'Existing Redis data · 10Gi')
    await waitFor(() => expect(mocks.getProject).toHaveBeenCalledWith('prj_1'))

    expect(within(installDialog).queryByRole('button', { name: i18next.t('projectVolumes.create') })).not.toBeInTheDocument()
    expect(within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') })).toBeDisabled()
    expect(within(installDialog).getByText(i18next.t('appTemplatesPage.projectWriteRequired'))).toBeInTheDocument()
  })

  it('authorizes template installation separately from inline volume creation', async () => {
    mocks.getProject.mockResolvedValue({
      id: 'prj_1',
      name: 'Project One',
      identifier: 'project-one',
      description: '',
      currentUserActions: ['project:read', 'project:write', 'volume:read'],
    })
    mocks.listProjectVolumes.mockResolvedValue(page([{
      ...createdVolume,
      id: 'pvol_existing',
      displayName: 'Existing Redis data',
      lifecycleState: 'ready',
      pendingOperation: '',
      availability: 'available',
    }]))
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    await selectComboboxOption(user, within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') }), 'Existing Redis data · 10Gi')
    await waitFor(() => expect(mocks.getProject).toHaveBeenCalledWith('prj_1'))

    expect(within(installDialog).queryByRole('button', { name: i18next.t('projectVolumes.create') })).not.toBeInTheDocument()
    expect(within(installDialog).queryByText(i18next.t('appTemplatesPage.projectWriteRequired'))).not.toBeInTheDocument()
    expect(within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') })).toBeEnabled()
  })

  it('prevents dismissing an in-flight volume creation', async () => {
    let resolveCreate!: (volume: typeof createdVolume) => void
    mocks.createProjectVolume.mockImplementation(() => new Promise((resolve) => {
      resolveCreate = resolve
    }))
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    await user.click(await within(installDialog).findByRole('button', { name: i18next.t('projectVolumes.create') }))
    const createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    await user.type(within(createDialog).getByPlaceholderText(i18next.t('projectVolumes.displayNamePlaceholder')), 'Redis data')
    await selectComboboxOption(user, within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.storageClass') }), i18next.t('projectVolumes.storageClassDefault', { name: 'fast' }))
    await user.click(within(createDialog).getByRole('button', { name: i18next.t('projectVolumes.create') }))
    await waitFor(() => expect(mocks.createProjectVolume).toHaveBeenCalledOnce())

    expect(within(createDialog).getByRole('button', { name: i18next.t('common.cancel') })).toBeDisabled()
    await user.keyboard('{Escape}')
    expect(screen.getByRole('dialog', { name: i18next.t('projectVolumes.create') })).toBeInTheDocument()

    resolveCreate(createdVolume)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: i18next.t('projectVolumes.create') })).not.toBeInTheDocument())
    expect(within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') })).toHaveTextContent('Redis data · 10Gi')
  })

  it('keeps the volume form and idempotency key available for retry after an ambiguous failure', async () => {
    mocks.createProjectVolume.mockRejectedValueOnce(new Error('network response lost')).mockResolvedValueOnce(createdVolume)
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    await user.click(await within(installDialog).findByRole('button', { name: i18next.t('projectVolumes.create') }))
    const createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    const nameInput = within(createDialog).getByPlaceholderText(i18next.t('projectVolumes.displayNamePlaceholder'))
    await user.type(nameInput, 'Redis data')
    await selectComboboxOption(user, within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.storageClass') }), i18next.t('projectVolumes.storageClassDefault', { name: 'fast' }))
    const createButton = within(createDialog).getByRole('button', { name: i18next.t('projectVolumes.create') })

    await user.click(createButton)
    await waitFor(() => expect(mocks.toastError).toHaveBeenCalledWith('network response lost'))
    expect(screen.getByRole('dialog', { name: i18next.t('projectVolumes.create') })).toBeInTheDocument()
    expect(nameInput).toHaveValue('Redis data')
    const firstIdempotencyKey = mocks.createProjectVolume.mock.calls[0][2]
    expect(firstIdempotencyKey).toEqual(expect.any(String))

    await waitFor(() => expect(createButton).toBeEnabled())
    await user.click(createButton)
    await waitFor(() => expect(mocks.createProjectVolume).toHaveBeenCalledTimes(2))
    expect(mocks.createProjectVolume.mock.calls[1][2]).toBe(firstIdempotencyKey)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: i18next.t('projectVolumes.create') })).not.toBeInTheDocument())
    expect(within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.projectVolume') })).toHaveTextContent('Redis data · 10Gi')
  })

  it('resets quick-create values after cancellation', async () => {
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    const openCreateDialog = () => within(installDialog).getByRole('button', { name: i18next.t('projectVolumes.create') })
    await user.click(openCreateDialog())
    let createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    await user.type(within(createDialog).getByPlaceholderText(i18next.t('projectVolumes.displayNamePlaceholder')), 'Discard me')
    await user.click(within(createDialog).getByRole('button', { name: i18next.t('common.cancel') }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: i18next.t('projectVolumes.create') })).not.toBeInTheDocument())

    await user.click(openCreateDialog())
    createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    expect(within(createDialog).getByPlaceholderText(i18next.t('projectVolumes.displayNamePlaceholder'))).toHaveValue('')
  })

  it('installs a multi-component template with one volume per persistent component', async () => {
    const component = (key: string, name: string, persistent: boolean) => ({
      key,
      name,
      image: `example/${key}:latest`,
      servicePort: 8080,
      defaultReplicas: 1,
      defaultCPU: '500m',
      defaultMemory: '512Mi',
      dataVolumes: persistent ? [{ logicalName: 'data', sourceType: 'projectVolume' as const, mountPath: '/data' }] : [],
    })
    const blogTemplate = {
      ...template,
      id: 'neo-blog',
      slug: 'neo-blog',
      name: 'Neo Blog',
      image: '',
      servicePort: 0,
      dataVolumes: [],
      components: [component('web', 'Frontend', false), component('api', 'Backend', true), component('postgres', 'PostgreSQL', true)],
      values: [{ key: 'databasePassword', label: 'Database password', description: '', default: '', required: true, secret: true, autoGenerate: true }],
    }
    mocks.listAppTemplates.mockResolvedValue([{ ...blogTemplate, valueCount: 1, requiredValueCount: 1 }])
    mocks.getAppTemplate.mockResolvedValue(blogTemplate)
    mocks.listProjectVolumes.mockResolvedValue(page([
      { ...createdVolume, id: 'pvol_api', displayName: 'Blog uploads', lifecycleState: 'ready', pendingOperation: '', availability: 'available' },
      { ...createdVolume, id: 'pvol_db', displayName: 'Blog database', lifecycleState: 'ready', pendingOperation: '', availability: 'available' },
    ]))
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Neo Blog')
    await expandCustomParameters(user, installDialog)
    expect(within(installDialog).queryByText(i18next.t('appTemplatesPage.imageRef'))).not.toBeInTheDocument()
    expect(within(installDialog).getByText('example/web:latest')).toBeInTheDocument()
    const identifier = within(installDialog).getByDisplayValue(/^neo-blog/) as HTMLInputElement
    expect(identifier.value.length + '-postgres'.length).toBeLessThanOrEqual(22)
    const installButton = within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') })

    const apiVolume = within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.componentProjectVolume', { name: 'Backend' }) })
    await selectComboboxOption(user, apiVolume, 'Blog uploads · 10Gi')
    expect(installButton).toBeEnabled()
    await user.click(installButton)
    expect(await within(installDialog).findByText(i18next.t('appTemplatesPage.validation.projectVolumeRequired'))).toBeInTheDocument()
    expect(mocks.installAppTemplate).not.toHaveBeenCalled()
    const databaseVolume = within(installDialog).getByRole('combobox', { name: i18next.t('appTemplatesPage.componentProjectVolume', { name: 'PostgreSQL' }) })
    await selectComboboxOption(user, databaseVolume, 'Blog database · 10Gi')
    expect(installButton).toBeEnabled()
    await user.click(installButton)

    await waitFor(() => expect(mocks.installAppTemplate).toHaveBeenCalledWith('prj_1', 'neo-blog', expect.objectContaining({
      componentProjectVolumeIds: { api: 'pvol_api', postgres: 'pvol_db' },
      cpuRequest: '',
      imageRef: '',
      memoryRequest: '',
      projectVolumeId: '',
      replicas: 0,
    })))
  })

  it('locks quick creation to a block volume when the template declares a device path', async () => {
    mocks.getAppTemplate.mockResolvedValue({
      ...template,
      dataVolumes: [{ logicalName: 'data', sourceType: 'projectVolume', devicePath: '/dev/redis-data' }],
    })
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)
    await user.click(await within(installDialog).findByRole('button', { name: i18next.t('projectVolumes.create') }))
    const createDialog = await screen.findByRole('dialog', { name: i18next.t('projectVolumes.create') })
    const blockMode = within(createDialog).getByRole('combobox', { name: i18next.t('projectVolumes.volumeMode') })

    expect(blockMode).toHaveTextContent(i18next.t('deploymentsPage.kubernetesValues.Block'))
    expect(blockMode).toBeDisabled()
  })

  it('filters templates by category chips with counts and pressed state', async () => {
    mocks.listAppTemplates.mockResolvedValue([
      { ...template, valueCount: 1, requiredValueCount: 0 },
      { ...template, id: 'postgresql', slug: 'postgresql', name: 'PostgreSQL', category: 'database', popularityWeight: 90, valueCount: 0, requiredValueCount: 0 },
      { ...template, id: 'mysql', slug: 'mysql', name: 'MySQL', category: 'database', popularityWeight: 80, valueCount: 0, requiredValueCount: 0 },
    ])
    const user = userEvent.setup()
    renderPage()

    const filters = await screen.findByRole('group', { name: i18next.t('appTemplatesPage.categoryFilter') })
    const all = await within(filters).findByRole('button', { name: `${i18next.t('appTemplatesPage.allCategories')} 3` })
    const database = within(filters).getByRole('button', { name: `${i18next.t('appTemplatesPage.categories.database')} 2` })
    expect(all).toHaveAttribute('aria-pressed', 'true')
    expect(database).toHaveAttribute('aria-pressed', 'false')

    await user.click(database)
    expect(database).toHaveAttribute('aria-pressed', 'true')
    expect(all).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: /^PostgreSQL/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^MySQL/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Redis/ })).not.toBeInTheDocument()

    await user.type(screen.getByRole('searchbox', { name: i18next.t('appTemplatesPage.searchPlaceholder') }), 'nothing-matches')
    expect(screen.getByText(i18next.t('appTemplatesPage.noResultsTitle'))).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: i18next.t('appTemplatesPage.clearFilters') }))
    expect(screen.getByRole('button', { name: /^Redis/ })).toBeInTheDocument()
    expect(within(filters).getByRole('button', { name: `${i18next.t('appTemplatesPage.allCategories')} 3` })).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows featured templates in their own section only while browsing all templates', async () => {
    mocks.listAppTemplates.mockResolvedValue([
      { ...template, valueCount: 1, requiredValueCount: 0 },
      { ...template, id: 'postgresql', slug: 'postgresql', name: 'PostgreSQL', category: 'database', featured: true, popularityWeight: 90, valueCount: 0, requiredValueCount: 0 },
      { ...template, id: 'mysql', slug: 'mysql', name: 'MySQL', category: 'database', popularityWeight: 80, valueCount: 0, requiredValueCount: 0 },
    ])
    const user = userEvent.setup()
    renderPage()

    const featured = await screen.findByRole('region', { name: i18next.t('appTemplatesPage.featuredSection') })
    const all = screen.getByRole('region', { name: i18next.t('appTemplatesPage.allTemplatesSection') })
    expect(within(featured).getByRole('button', { name: /^PostgreSQL/ })).toBeInTheDocument()
    expect(within(featured).queryByRole('button', { name: /^Redis/ })).not.toBeInTheDocument()
    expect(within(all).getByRole('button', { name: /^Redis/ })).toBeInTheDocument()
    expect(within(all).queryByRole('button', { name: /^PostgreSQL/ })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: `${i18next.t('appTemplatesPage.categories.database')} 2` }))
    expect(screen.queryByRole('region', { name: i18next.t('appTemplatesPage.featuredSection') })).not.toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /^PostgreSQL/ })).toHaveLength(1)

    await user.click(screen.getByRole('button', { name: `${i18next.t('appTemplatesPage.allCategories')} 3` }))
    await user.type(screen.getByRole('searchbox', { name: i18next.t('appTemplatesPage.searchPlaceholder') }), 'sql')
    expect(screen.queryByRole('region', { name: i18next.t('appTemplatesPage.featuredSection') })).not.toBeInTheDocument()
  })

  it('opens the install sheet from the whole card with the keyboard', async () => {
    const user = userEvent.setup()
    renderPage()

    const card = await screen.findByRole('button', { name: /^Redis/ })
    card.focus()
    await user.keyboard('{Enter}')

    const installDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.installDialogTitle', { name: 'Redis' }) })
    expect(within(installDialog).getByText(i18next.t('appTemplatesPage.templates.redis.description'))).toBeInTheDocument()
    expect(within(installDialog).getByRole('link', { name: i18next.t('appTemplatesPage.officialWebsite') })).toHaveAttribute('href', 'https://redis.io')
  })

  it('keeps custom parameters collapsed until a validation error needs them', async () => {
    const user = userEvent.setup()
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    const customParameters = await within(installDialog).findByRole('button', { name: i18next.t('appTemplatesPage.customParameters') })
    expect(customParameters).toHaveAttribute('aria-expanded', 'false')
    expect(within(installDialog).getByLabelText(new RegExp(`^${i18next.t('appTemplatesPage.applicationName')}`))).toHaveValue('Redis')
    expect(within(installDialog).queryByDisplayValue('redis:7-alpine')).not.toBeInTheDocument()
    expect(customParameters).toHaveTextContent('redis:7-alpine')

    const installButton = within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.install') })
    await waitFor(() => expect(installButton).toBeEnabled())
    await user.click(installButton)

    await waitFor(() => expect(customParameters).toHaveAttribute('aria-expanded', 'true'))
    expect(within(installDialog).getByDisplayValue('redis:7-alpine')).toBeInTheDocument()
    expect(within(installDialog).getByText(i18next.t('appTemplatesPage.validation.projectVolumeRequired'))).toBeInTheDocument()
    expect(mocks.installAppTemplate).not.toHaveBeenCalled()
  })

  it('shows suite topology overview on multi-component cards and install sheet, while hiding admin actions for regular users', async () => {
    const suiteTemplate = {
      ...template,
      id: 'neo-blog',
      slug: 'neo-blog',
      name: 'Neo Blog',
      source: 'platform' as const,
      image: '',
      servicePort: 0,
      dataVolumes: [],
      components: [
        {
          key: 'web',
          name: 'Frontend',
          image: 'example/web:latest',
          servicePort: 3000,
          defaultReplicas: 1,
          defaultCPU: '250m',
          defaultMemory: '256Mi',
          dataVolumes: [],
          dependencies: ['api'],
        },
        {
          key: 'api',
          name: 'Backend',
          image: 'example/api:latest',
          servicePort: 8080,
          defaultReplicas: 1,
          defaultCPU: '500m',
          defaultMemory: '512Mi',
          dataVolumes: [{ logicalName: 'data', sourceType: 'projectVolume' as const, mountPath: '/data' }],
          dependencies: [],
        },
      ],
      values: [],
    }
    mocks.listAppTemplates.mockResolvedValue([{ ...suiteTemplate, valueCount: 0, requiredValueCount: 0 }])
    mocks.getAppTemplate.mockResolvedValue(suiteTemplate)
    const user = userEvent.setup()
    renderPage()

    const card = await screen.findByRole('button', { name: /^Neo Blog/ })
    expect(card).toHaveTextContent('Frontend + Backend')
    expect(card).toHaveTextContent(i18next.t('appTemplatesPage.platformCustomBadge'))
    expect(screen.queryByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.manage') })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.create') })).not.toBeInTheDocument()

    // Searching by component name matches the multi-component suite.
    await user.type(screen.getByRole('searchbox', { name: i18next.t('appTemplatesPage.searchPlaceholder') }), 'backend')
    expect(screen.getByRole('button', { name: /^Neo Blog/ })).toBeInTheDocument()

    const installDialog = await openInstallSheet(user, 'Neo Blog')
    expect(await within(installDialog).findByText(i18next.t('appTemplatesPage.suiteOverviewTitle'))).toBeInTheDocument()
    expect(within(installDialog).getByText(i18next.t('appTemplatesPage.componentDependsOn', { targets: 'Backend' }))).toBeInTheDocument()
    expect(within(installDialog).getByText(i18next.t('appTemplatesPage.persistentVolumeBadge'))).toBeInTheDocument()
    expect(within(installDialog).queryByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.exportJson') })).not.toBeInTheDocument()
  })

  it('allows platform administrators to create, toggle, export, delete, and import platform templates', async () => {
    mocks.session.user.role = PlatformRole.Admin
    const existingPlatformTemplate = {
      id: 'ptpl_1',
      slug: 'internal-portal',
      name: 'Internal Portal',
      description: 'Internal operations portal',
      category: 'developerTool',
      icon: '',
      version: '1.2.0',
      isMultiComponent: false,
      enabled: true,
      featured: false,
      popularityWeight: 60,
      officialWebsite: 'https://portal.example.com',
      officialRepository: '',
      image: 'registry.example.com/portal:1.2.0',
      servicePort: 8080,
      defaultReplicas: 1,
      defaultCPU: '250m',
      defaultMemory: '256Mi',
      containerCommand: '',
      containerArgs: '',
      fsGroup: '',
      dataVolumes: [],
      env: { PORT: '8080' },
      secretEnv: {},
      configFiles: [],
      secretFiles: [],
      components: [],
      values: [],
      createdBy: 'usr_1',
      createdAt: '2026-08-29T00:00:00Z',
      updatedAt: '2026-08-29T00:00:00Z',
    }
    mocks.listPlatformAppTemplates.mockResolvedValue([existingPlatformTemplate])
    mocks.createPlatformAppTemplate.mockResolvedValue(existingPlatformTemplate)
    mocks.updatePlatformAppTemplate.mockResolvedValue({ ...existingPlatformTemplate, enabled: false })
    mocks.deletePlatformAppTemplate.mockResolvedValue(undefined)
    mocks.exportPlatformAppTemplate.mockResolvedValue({
      schemaVersion: 'luna.app-template/v1',
      slug: 'internal-portal',
      name: 'Internal Portal',
      category: 'developerTool',
      image: 'registry.example.com/portal:1.2.0',
      servicePort: 8080,
    })
    mocks.importPlatformAppTemplate.mockResolvedValue(existingPlatformTemplate)

    const originalCreateObjectURL = URL.createObjectURL
    const originalRevokeObjectURL = URL.revokeObjectURL
    URL.createObjectURL = vi.fn(() => 'blob:template-export')
    URL.revokeObjectURL = vi.fn()
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    try {
      const user = userEvent.setup()
      renderPage()

      // 1. Create a platform template via New template dialog
      await user.click(await screen.findByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.create') }))
      const createDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.createDialogTitle') })
      await user.type(within(createDialog).getByLabelText(new RegExp(`^${escapeRegExp(i18next.t('appTemplatesPage.platformAdmin.slug'))}`), { selector: 'input' }), 'custom-wiki')
      await user.type(within(createDialog).getByLabelText(new RegExp(`^${escapeRegExp(i18next.t('appTemplatesPage.platformAdmin.name'))}`), { selector: 'input' }), 'Custom Wiki')
      await user.type(within(createDialog).getByLabelText(new RegExp(`^${escapeRegExp(i18next.t('appTemplatesPage.imageRef'))}`), { selector: 'input' }), 'ghcr.io/requarks/wiki:2')
      await user.click(within(createDialog).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.save') }))

      await waitFor(() => expect(mocks.createPlatformAppTemplate).toHaveBeenCalledWith(expect.objectContaining({
        category: 'developerTool',
        enabled: true,
        image: 'ghcr.io/requarks/wiki:2',
        name: 'Custom Wiki',
        servicePort: 8080,
        slug: 'custom-wiki',
      })))
      await waitFor(() => expect(screen.queryByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.createDialogTitle') })).not.toBeInTheDocument())

      // 2. Manage existing platform templates: disable, export JSON, and delete
      await user.click(screen.getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.manage') }))
      const managerSheet = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.managerTitle') })
      expect(await within(managerSheet).findByText('Internal Portal')).toBeInTheDocument()

      await user.click(within(managerSheet).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.disableAction') }))
      await waitFor(() => expect(mocks.updatePlatformAppTemplate).toHaveBeenCalledWith('ptpl_1', expect.objectContaining({
        enabled: false,
        slug: 'internal-portal',
      })))

      await user.click(within(managerSheet).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.exportJson') }))
      await waitFor(() => expect(mocks.exportPlatformAppTemplate).toHaveBeenCalledWith('ptpl_1'))
      expect(URL.createObjectURL).toHaveBeenCalledOnce()

      await user.click(within(managerSheet).getByRole('button', { name: i18next.t('common.delete') }))
      const confirmDialog = await screen.findByRole('alertdialog')
      await user.click(within(confirmDialog).getByRole('button', { name: i18next.t('common.delete') }))
      await waitFor(() => expect(mocks.deletePlatformAppTemplate).toHaveBeenCalledWith('ptpl_1'))

      // 3. Import template JSON
      await user.click(within(managerSheet).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.importJson') }))
      const importDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.importDialogTitle') })
      const jsonInput = within(importDialog).getByLabelText(new RegExp(`^${escapeRegExp(i18next.t('appTemplatesPage.platformAdmin.jsonContent'))}`), { selector: 'textarea' })
      await user.click(jsonInput)
      await user.paste(JSON.stringify({
        schemaVersion: 'luna.app-template/v1',
        slug: 'imported-cache',
        name: 'Imported Cache',
        category: 'middleware',
        image: 'valkey/valkey:8-alpine',
        servicePort: 6379,
      }))
      await user.click(within(importDialog).getByRole('checkbox', { name: new RegExp(`^${escapeRegExp(i18next.t('appTemplatesPage.platformAdmin.overwriteExisting'))}`) }))
      await user.click(within(importDialog).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.importSubmit') }))

      await waitFor(() => expect(mocks.importPlatformAppTemplate).toHaveBeenCalledWith({
        bundle: expect.objectContaining({
          category: 'middleware',
          image: 'valkey/valkey:8-alpine',
          name: 'Imported Cache',
          servicePort: 6379,
          slug: 'imported-cache',
        }),
        overwrite: true,
      }))
    }
    finally {
      URL.createObjectURL = originalCreateObjectURL
      URL.revokeObjectURL = originalRevokeObjectURL
      clickSpy.mockRestore()
    }
  })

  it('displays normalized full image references with non-Docker Hub domains and separate tag suffixes on template cards', async () => {
    mocks.listAppTemplates.mockResolvedValue([
      {
        ...template,
        id: 'memcached',
        slug: 'memcached',
        name: 'Memcached',
        image: 'docker.io/library/memcached:1.6-alpine',
        version: '1.6-alpine',
      },
      {
        ...template,
        id: 'memos',
        slug: 'memos',
        name: 'Memos',
        image: 'ghcr.io/usememos/memos:stable',
        version: 'stable',
      },
    ])

    const { container } = renderPage()
    await screen.findByRole('button', { name: /^Memcached/ })

    const refs = [...container.querySelectorAll<HTMLElement>('[data-template-image-ref]')]
    expect(refs.map(el => el.getAttribute('title'))).toEqual([
      'memcached:1.6-alpine',
      'ghcr.io/usememos/memos:stable',
    ])
    expect(refs[0]).toHaveTextContent('memcached:1.6-alpine')
    expect(refs[1]?.firstElementChild).toHaveTextContent('ghcr.io/usememos/memos')
    expect(refs[1]?.lastElementChild).toHaveTextContent(':stable')
  })

  it('renders skeleton category chips instead of All categories 0 while templates are loading', () => {
    mocks.listAppTemplates.mockReturnValue(new Promise(() => undefined))
    renderPage()

    const categoryGroup = screen.getByRole('group', { name: i18next.t('appTemplatesPage.categoryFilter') })
    expect(within(categoryGroup).queryByRole('button')).not.toBeInTheDocument()
    expect(categoryGroup.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0)
  })

  it('renders skeleton in TemplateProjectVolumePicker while upstream project or cluster queries are pending', async () => {
    const user = userEvent.setup()
    mocks.listProjects.mockReturnValue(new Promise(() => undefined))
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)

    expect(installDialog.querySelector('[data-slot="template-volume-picker-skeleton"]')).toBeInTheDocument()
    expect(within(installDialog).queryByText(i18next.t('projectVolumes.deploymentSelectorEmpty'))).not.toBeInTheDocument()
  })

  it('keeps volume search input editable and offers retry when listProjectVolumes fails', async () => {
    const user = userEvent.setup()
    mocks.listProjectVolumes
      .mockRejectedValueOnce(new Error('volume list failed'))
      .mockResolvedValueOnce(page([{ ...createdVolume, id: 'pvol_ready', availability: 'available', lifecycleState: 'ready' }]))
    renderPage()

    const installDialog = await openInstallSheet(user, 'Redis')
    await expandCustomParameters(user, installDialog)

    expect(await within(installDialog).findByText(i18next.t('projectVolumes.loadFailedDescription'))).toBeInTheDocument()
    const searchInput = within(installDialog).getByLabelText(i18next.t('projectVolumes.deploymentSelectorPlaceholder'))
    expect(searchInput).toBeEnabled()

    await user.click(within(installDialog).getByRole('button', { name: i18next.t('common.retry') }))
    await waitFor(() => expect(mocks.listProjectVolumes).toHaveBeenCalledTimes(2))
    expect(within(installDialog).queryByText(i18next.t('projectVolumes.loadFailedDescription'))).not.toBeInTheDocument()
  })

  it('loads fresh platform template values when reopening edit from the install sheet after saving', async () => {
    mocks.session.user.role = PlatformRole.Admin
    const initialTemplate = {
      id: 'ptpl_portal',
      slug: 'internal-portal',
      name: 'Internal Portal',
      description: 'Internal operations portal',
      category: 'developerTool',
      icon: '',
      version: '1.2.0',
      isMultiComponent: false,
      enabled: true,
      featured: false,
      popularityWeight: 60,
      officialWebsite: 'https://portal.example.com',
      officialRepository: '',
      image: 'registry.example.com/portal:1.2.0',
      servicePort: 8080,
      defaultReplicas: 1,
      defaultCPU: '250m',
      defaultMemory: '512Mi',
      containerCommand: '',
      containerArgs: '',
      fsGroup: '',
      dataVolumes: [],
      env: {},
      secretEnv: {},
      configFiles: [],
      secretFiles: [],
      components: [],
      values: [],
      createdBy: 'usr_1',
      createdAt: '2026-08-29T00:00:00Z',
      updatedAt: '2026-08-29T00:00:00Z',
    }
    const updatedTemplate = {
      ...initialTemplate,
      defaultCPU: '2',
      defaultMemory: '2Gi',
      updatedAt: '2026-08-29T00:05:00Z',
    }
    const summary = {
      id: 'ptpl_portal',
      slug: 'internal-portal',
      name: 'Internal Portal',
      description: 'Internal operations portal',
      category: 'developerTool',
      source: 'platform' as const,
      icon: '',
      version: '1.2.0',
      image: 'registry.example.com/portal:1.2.0',
      servicePort: 8080,
      isMultiComponent: false,
      components: [],
      featured: false,
      popularityWeight: 60,
      hasPersistentVolume: false,
    }

    mocks.listAppTemplates.mockResolvedValue([summary])
    mocks.getAppTemplate.mockResolvedValue({
      ...summary,
      defaultReplicas: 1,
      defaultCPU: '250m',
      defaultMemory: '512Mi',
      officialWebsite: 'https://portal.example.com',
      officialRepository: '',
      dataVolumes: [],
      components: [],
      values: [],
    })
    mocks.listPlatformAppTemplates
      .mockResolvedValueOnce([initialTemplate])
      .mockResolvedValueOnce([updatedTemplate])
    mocks.updatePlatformAppTemplate.mockResolvedValue(updatedTemplate)

    const user = userEvent.setup()
    renderPage()

    // First edit from install sheet (PlatformTemplateManagerSheet remains closed).
    const firstInstallSheet = await openInstallSheet(user, 'Internal Portal')
    await user.click(await within(firstInstallSheet).findByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.edit') }))
    const firstEditDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.editDialogTitle') })

    const cpuInput = within(firstEditDialog).getByLabelText(i18next.t('appTemplatesPage.cpu'), { selector: 'input' })
    const memoryInput = within(firstEditDialog).getByLabelText(i18next.t('appTemplatesPage.memory'), { selector: 'input' })
    expect(cpuInput).toHaveValue('250')
    expect(memoryInput).toHaveValue('512')

    await user.clear(cpuInput)
    await user.type(cpuInput, '2')
    await selectComboboxOption(user, within(firstEditDialog).getByRole('combobox', { name: i18next.t('common.cpuUnitLabel') }), i18next.t('common.cpuUnitCore'))
    await user.clear(memoryInput)
    await user.type(memoryInput, '2')
    await selectComboboxOption(user, within(firstEditDialog).getByRole('combobox', { name: i18next.t('common.memoryUnitLabel') }), 'Gi')

    await user.click(within(firstEditDialog).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.save') }))
    await waitFor(() => expect(mocks.updatePlatformAppTemplate).toHaveBeenCalledWith('ptpl_portal', expect.objectContaining({
      defaultCPU: '2',
      defaultMemory: '2Gi',
    })))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.editDialogTitle') })).not.toBeInTheDocument())

    // Reopen edit from install sheet: must show 2 / 2Gi rather than stale 250m / 512Mi.
    const secondInstallSheet = await openInstallSheet(user, 'Internal Portal')
    await user.click(await within(secondInstallSheet).findByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.edit') }))
    const secondEditDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.editDialogTitle') })

    expect(mocks.listPlatformAppTemplates).toHaveBeenCalledTimes(2)
    expect(within(secondEditDialog).getByLabelText(i18next.t('appTemplatesPage.cpu'), { selector: 'input' })).toHaveValue('2')
    expect(within(secondEditDialog).getByLabelText(i18next.t('appTemplatesPage.memory'), { selector: 'input' })).toHaveValue('2')
    expect(within(secondEditDialog).getByRole('combobox', { name: i18next.t('common.cpuUnitLabel') })).toHaveTextContent(i18next.t('common.cpuUnitCore'))
    expect(within(secondEditDialog).getByRole('combobox', { name: i18next.t('common.memoryUnitLabel') })).toHaveTextContent('Gi')
  })

  it('renders template markdown descriptions in the install sheet, strips syntax on cards, and previews markdown in the editor', async () => {
    mocks.session.user.role = PlatformRole.Admin
    const markdownDesc = 'Hosted **Antigravity CLI**! [Docs](https://docs.liteyuki.org)'
    const platformTemplate = {
      id: 'ptpl_md',
      slug: 'agy-container',
      name: 'Agy Container',
      description: markdownDesc,
      category: 'developerTool',
      icon: '',
      version: '1.0.0',
      isMultiComponent: false,
      enabled: true,
      featured: false,
      popularityWeight: 60,
      officialWebsite: 'https://docs.liteyuki.org',
      officialRepository: '',
      image: 'reg.liteyuki.org/devops/agy:latest',
      servicePort: 8080,
      defaultReplicas: 1,
      defaultCPU: '2',
      defaultMemory: '2Gi',
      containerCommand: '',
      containerArgs: '',
      fsGroup: '',
      dataVolumes: [],
      env: {},
      secretEnv: {},
      configFiles: [],
      secretFiles: [],
      components: [],
      values: [],
      createdBy: 'usr_1',
      createdAt: '2026-08-29T00:00:00Z',
      updatedAt: '2026-08-29T00:00:00Z',
    }
    const summary = {
      id: 'ptpl_md',
      slug: 'agy-container',
      name: 'Agy Container',
      description: markdownDesc,
      category: 'developerTool',
      source: 'platform' as const,
      icon: '',
      version: '1.0.0',
      image: 'reg.liteyuki.org/devops/agy:latest',
      servicePort: 8080,
      isMultiComponent: false,
      components: [],
      featured: false,
      popularityWeight: 60,
      hasPersistentVolume: false,
    }

    mocks.listAppTemplates.mockResolvedValue([summary])
    mocks.getAppTemplate.mockResolvedValue({
      ...summary,
      defaultReplicas: 1,
      defaultCPU: '2',
      defaultMemory: '2Gi',
      officialWebsite: 'https://docs.liteyuki.org',
      officialRepository: '',
      dataVolumes: [],
      components: [],
      values: [],
    })
    mocks.listPlatformAppTemplates.mockResolvedValue([platformTemplate])

    const user = userEvent.setup()
    renderPage()

    // Card shows clean text without raw markdown link syntax.
    const card = await screen.findByRole('button', { name: /^Agy Container/ })
    expect(card).toHaveTextContent('Hosted Antigravity CLI! Docs')
    expect(card).not.toHaveTextContent('[Docs](https://docs.liteyuki.org)')

    // Install sheet renders Markdown with clickable external link.
    const installDialog = await openInstallSheet(user, 'Agy Container')
    const docsLink = within(installDialog).getByRole('link', { name: 'Docs' })
    expect(docsLink).toHaveAttribute('href', 'https://docs.liteyuki.org/')
    expect(docsLink).toHaveAttribute('target', '_blank')

    // Platform template editor supports Write / Preview tabs for description.
    await user.click(within(installDialog).getByRole('button', { name: i18next.t('appTemplatesPage.platformAdmin.edit') }))
    const editDialog = await screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.platformAdmin.editDialogTitle') })
    await user.click(within(editDialog).getByRole('tab', { name: i18next.t('common.markdownEditor.previewTab') }))
    const previewLink = within(editDialog).getByRole('link', { name: 'Docs' })
    expect(previewLink).toHaveAttribute('href', 'https://docs.liteyuki.org/')
  })
})

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/app-templates']}>
        <TooltipProvider>
          <AppTemplatesPage />
          <LocationProbe />
        </TooltipProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function LocationProbe() {
  const location = useLocation()
  return <output data-testid="location">{`${location.pathname}${location.search}`}</output>
}

async function openInstallSheet(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.click(await screen.findByRole('button', { name: new RegExp(`^${name}`) }))
  return screen.findByRole('dialog', { name: i18next.t('appTemplatesPage.installDialogTitle', { name }) })
}

async function expandCustomParameters(user: ReturnType<typeof userEvent.setup>, dialog: HTMLElement) {
  await user.click(await within(dialog).findByRole('button', { name: i18next.t('appTemplatesPage.customParameters') }))
}

async function selectComboboxOption(user: ReturnType<typeof userEvent.setup>, combobox: HTMLElement, optionName: string) {
  await waitFor(() => expect(combobox).toBeEnabled())
  await user.click(combobox)
  await user.click(await screen.findByRole('option', { name: optionName }))
}

function page<T>(items: T[], sortBy = 'displayName') {
  return {
    items,
    page: 1,
    pageSize: 20,
    sortBy,
    sortOrder: 'asc',
    total: items.length,
    totalPages: items.length > 0 ? 1 : 0,
  }
}
