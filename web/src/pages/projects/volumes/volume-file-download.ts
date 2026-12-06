import { api } from '@/api'

interface VolumeFileDownloadDependencies {
  authorize: (projectId: string, volumeId: string, path: string) => Promise<{ ticket: string }>
  fileURL: (projectId: string, volumeId: string, path: string, ticket: string) => string
  triggerDownload: (url: string, filename: string) => void
}

const defaultDependencies: VolumeFileDownloadDependencies = {
  authorize: (projectId, volumeId, path) => api.authorizeProjectVolumeFileDownload(projectId, volumeId, path),
  fileURL: (projectId, volumeId, path, ticket) => api.projectVolumeFileDownloadURL(projectId, volumeId, path, ticket),
  triggerDownload: (url, filename) => {
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = filename
    anchor.rel = 'noopener'
    anchor.hidden = true
    document.body.append(anchor)
    anchor.click()
    anchor.remove()
  },
}

// Preflights permissions, file existence, and size bounds via a CSRF-protected
// POST before initiating native streaming download with a single-use ticket.
export async function startProjectVolumeFileDownload(
  input: { filename: string, path: string, projectId: string, volumeId: string },
  dependencies: VolumeFileDownloadDependencies = defaultDependencies,
) {
  const authorization = await dependencies.authorize(input.projectId, input.volumeId, input.path)
  dependencies.triggerDownload(
    dependencies.fileURL(input.projectId, input.volumeId, input.path, authorization.ticket),
    input.filename,
  )
}
