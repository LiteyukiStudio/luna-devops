import type { ProjectVolume } from '@/api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import { ProjectVolumeFileBrowser } from './project-volume-file-browser'

const mocks = vi.hoisted(() => ({
  closeProjectVolumeBrowseSession: vi.fn(),
  listProjectVolumeFiles: vi.fn(),
  previewProjectVolumeFile: vi.fn(),
  startProjectVolumeFileDownload: vi.fn(),
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      closeProjectVolumeBrowseSession: mocks.closeProjectVolumeBrowseSession,
      listProjectVolumeFiles: mocks.listProjectVolumeFiles,
      previewProjectVolumeFile: mocks.previewProjectVolumeFile,
    },
  }
})

vi.mock('./volume-file-download', () => ({
  startProjectVolumeFileDownload: mocks.startProjectVolumeFileDownload,
}))

const adminCapabilities = {
  canDelete: true,
  canExport: true,
  canImport: true,
  canManageOtherTransfers: true,
  canWrite: true,
  transferEnabled: true,
  userId: 'usr_1',
}

const baseVolume: ProjectVolume = {
  id: 'vol_1',
  projectId: 'prj_1',
  clusterId: 'clu_1',
  namespace: 'prj-demo',
  claimName: 'pvc-data',
  displayName: 'App Data',
  capacity: '10Gi',
  capacityBytes: 10 * 1024 ** 3,
  storageClassName: 'local-path',
  accessMode: 'ReadWriteOnce',
  volumeMode: 'Filesystem',
  sourceKind: 'blank',
  ownershipMode: 'managed',
  availability: 'available',
  lifecycleState: 'ready',
  bindingSummary: { active: 0, reserved: 0 },
  revision: 1,
  lastErrorCode: '',
  observation: {
    status: 'available',
    exists: true,
    phase: 'Bound',
    capacity: '10Gi',
    storageClassName: 'local-path',
    accessModes: ['ReadWriteOnce'],
    volumeMode: 'Filesystem',
    boundVolumeName: 'pv-1',
    observedAt: '2026-12-07T00:00:00Z',
    observationCode: '',
  },
  createdAt: '2026-12-07T00:00:00Z',
  updatedAt: '2026-12-07T00:00:00Z',
}

function renderBrowser(overrides?: { capabilities?: Partial<typeof adminCapabilities>, volume?: Partial<ProjectVolume> }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <ProjectVolumeFileBrowser
        capabilities={{ ...adminCapabilities, ...overrides?.capabilities }}
        projectId="prj_1"
        volume={{ ...baseVolume, ...overrides?.volume }}
      />
    </QueryClientProvider>,
  )
}

describe('projectVolumeFileBrowser', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18next.changeLanguage('zh-CN')
  })

  it('lists directories, navigates breadcrumbs, previews text/binary files, and downloads', async () => {
    mocks.listProjectVolumeFiles.mockImplementation(async (_projectId: string, _volumeId: string, params: { path?: string }) => {
      if (params.path === '/logs') {
        return {
          path: '/logs',
          entries: [
            { name: 'app.log', path: '/logs/app.log', type: 'file', sizeBytes: 128, modTime: '2026-12-07T00:00:00Z', mode: '-rw-r--r--', readable: true },
            { name: 'dump.bin', path: '/logs/dump.bin', type: 'file', sizeBytes: 4096, modTime: '2026-12-07T00:00:00Z', mode: '-rw-r--r--', readable: true },
          ],
          totalReturned: 2,
          truncated: false,
        }
      }
      return {
        path: '/',
        entries: [
          { name: 'logs', path: '/logs', type: 'dir', sizeBytes: 0, modTime: '2026-12-07T00:00:00Z', mode: 'drwxr-xr-x', readable: true },
          { name: 'locked', path: '/locked', type: 'dir', sizeBytes: 0, modTime: '2026-12-07T00:00:00Z', mode: 'drwx------', readable: false },
          { name: 'latest', path: '/latest', type: 'symlink', sizeBytes: 0, modTime: '2026-12-07T00:00:00Z', mode: 'Lrwxrwxrwx', symlinkTarget: 'logs', readable: false },
        ],
        totalReturned: 3,
        truncated: false,
      }
    })
    mocks.previewProjectVolumeFile.mockImplementation(async (_projectId: string, _volumeId: string, params: { path: string }) => {
      if (params.path === '/logs/dump.bin') {
        return { path: params.path, name: 'dump.bin', sizeBytes: 4096, truncated: false, isBinary: true, contentType: 'application/octet-stream', content: '' }
      }
      return { path: params.path, name: 'app.log', sizeBytes: 128, truncated: false, isBinary: false, contentType: 'text/plain; charset=utf-8', content: 'server started\n' }
    })
    mocks.closeProjectVolumeBrowseSession.mockResolvedValue(undefined)
    mocks.startProjectVolumeFileDownload.mockResolvedValue(undefined)

    const user = userEvent.setup()
    renderBrowser()

    // Root directory entries rendered, locked dir shows unreadable badge, symlink shows target
    expect(await screen.findByRole('button', { name: 'logs' })).toBeInTheDocument()
    expect(screen.getByText('不可读')).toBeInTheDocument()
    expect(screen.getByText('符号链接')).toBeInTheDocument()

    // Click into /logs
    await user.click(screen.getByRole('button', { name: 'logs' }))
    expect(await screen.findByRole('button', { name: 'app.log' })).toBeInTheDocument()

    // Preview text file by clicking its name
    await user.click(screen.getByRole('button', { name: 'app.log' }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText('server started')).toBeInTheDocument()
    await user.click(within(dialog).getAllByRole('button', { name: '关闭' })[0])

    // Preview binary file by clicking its name
    await user.click(screen.getByRole('button', { name: 'dump.bin' }))
    const binDialog = await screen.findByRole('dialog')
    expect(await within(binDialog).findByText('二进制文件无法在线文本预览')).toBeInTheDocument()
    await user.click(within(binDialog).getAllByRole('button', { name: '关闭' })[0])

    // Trigger single-file download
    await user.click(screen.getByRole('button', { name: '下载 app.log' }))
    expect(mocks.startProjectVolumeFileDownload).toHaveBeenCalledWith({
      filename: 'app.log',
      path: '/logs/app.log',
      projectId: 'prj_1',
      volumeId: 'vol_1',
    })

    // Close browse session -> shows closed EmptyState and allows explicit reopen
    await user.click(screen.getByRole('button', { name: '释放会话' }))
    expect(mocks.closeProjectVolumeBrowseSession).toHaveBeenCalledWith('prj_1', 'vol_1')
    expect(await screen.findByText('只读浏览会话已释放')).toBeInTheDocument()
    const callsBeforeReopen = mocks.listProjectVolumeFiles.mock.calls.length
    await user.click(screen.getByRole('button', { name: '重新打开浏览会话' }))
    expect(await screen.findByRole('button', { name: 'app.log' })).toBeInTheDocument()
    expect(mocks.listProjectVolumeFiles.mock.calls.length).toBeGreaterThan(callsBeforeReopen)

    // Filter to zero matches -> shared EmptyState with clear filter button
    await user.type(screen.getByPlaceholderText('按名称筛选当前目录…'), 'nonexistent')
    expect(screen.getByText('当前目录下没有匹配的文件或文件夹')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '清除筛选' }))
    expect(screen.getByRole('button', { name: 'app.log' })).toBeInTheDocument()
  })

  it('shows guard notices when lacking permission or using Block mode', () => {
    const { rerender } = renderBrowser({ capabilities: { canExport: false } })
    expect(screen.getByText('需要数据卷导出权限')).toBeInTheDocument()
    expect(mocks.listProjectVolumeFiles).not.toHaveBeenCalled()

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    rerender(
      <QueryClientProvider client={client}>
        <ProjectVolumeFileBrowser
          capabilities={adminCapabilities}
          projectId="prj_1"
          volume={{ ...baseVolume, volumeMode: 'Block' }}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByText('Block 模式数据卷不支持文件浏览')).toBeInTheDocument()
    expect(mocks.listProjectVolumeFiles).not.toHaveBeenCalled()
  })
})
