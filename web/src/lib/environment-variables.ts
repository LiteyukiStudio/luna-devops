import type { TFunction } from 'i18next'
import type {
  BuildVariableSet,
  DeploymentTargetRuntimeSecretsPayload,
  ProjectRuntimeConfigSet,
  ProjectRuntimeConfigSetPayload,
  RuntimeEnvironmentVariable,
  RuntimeEnvironmentVariableInput,
} from '@/api'
import { api } from '@/api'

type RuntimeSecretMutationItem = DeploymentTargetRuntimeSecretsPayload['items'][number]

export interface EnvironmentVariableRow {
  id: string
  key: string
  mode: 'public' | 'secret'
  value: string
  stored: 'none' | 'public' | 'secret'
  secretAction: 'keep' | 'set' | 'generate' | 'clear'
}

export interface EnvironmentRowError {
  key?: string
  value?: string
}

/** 与后端 isBuildEnvKey 一致的环境变量名规则。 */
export const environmentVariableKeyPattern = /^[A-Z_]\w{0,127}$/i
export const maxEnvironmentVariables = 128
export const maxEnvironmentVariableValueLength = 8192

export function createEnvironmentVariableRow(overrides?: Partial<EnvironmentVariableRow>): EnvironmentVariableRow {
  return {
    id: crypto.randomUUID(),
    key: '',
    mode: 'public',
    secretAction: 'keep',
    stored: 'none',
    value: '',
    ...overrides,
  }
}

export function validateEnvironmentVariableRows(
  rows: readonly EnvironmentVariableRow[],
  t: TFunction,
  options?: { allowEmptyRows?: boolean },
): { errors: Record<number, EnvironmentRowError>, isValid: boolean } {
  const errors: Record<number, EnvironmentRowError> = {}
  const seenKeys = new Set<string>()
  const allowEmptyRows = options?.allowEmptyRows ?? false

  rows.forEach((row, index) => {
    const trimmedKey = row.key.trim()
    if (row.mode === 'secret' && row.secretAction === 'clear')
      return
    if (allowEmptyRows && !trimmedKey && !row.value && row.stored === 'none')
      return

    const rowError: EnvironmentRowError = {}
    if (!environmentVariableKeyPattern.test(trimmedKey))
      rowError.key = t('common.envEditor.environmentKey')
    else if (seenKeys.has(trimmedKey))
      rowError.key = t('common.envEditor.environmentKeyDuplicate')

    if (trimmedKey)
      seenKeys.add(trimmedKey)

    if (row.value.length > maxEnvironmentVariableValueLength)
      rowError.value = t('common.envEditor.maxLength', { max: maxEnvironmentVariableValueLength })
    else if (row.mode === 'secret' && row.secretAction === 'set' && !row.value)
      rowError.value = t('common.envEditor.secretValueRequired')
    else if (row.mode === 'public' && row.stored === 'secret' && !row.value)
      rowError.value = t('common.envEditor.reenterValue')

    if (rowError.key || rowError.value)
      errors[index] = rowError
  })

  return {
    errors,
    isValid: Object.keys(errors).length === 0,
  }
}

export function importDotEnvIntoRows(
  rows: readonly EnvironmentVariableRow[],
  entries: ReadonlyArray<{ key: string, value: string }>,
  overwrite: boolean,
): EnvironmentVariableRow[] {
  const next = [...rows]
  for (const entry of entries) {
    const index = next.findIndex(row => row.key.trim() === entry.key && !(row.mode === 'secret' && row.secretAction === 'clear'))
    if (index < 0) {
      next.push(createEnvironmentVariableRow({ key: entry.key, value: entry.value }))
    }
    else if (overwrite && next[index]?.mode === 'public') {
      next[index] = { ...next[index], value: entry.value }
    }
  }
  return next
}

export function runtimeEnvironmentToRows(items: readonly RuntimeEnvironmentVariable[] | undefined): EnvironmentVariableRow[] {
  return (items ?? []).map(item => createEnvironmentVariableRow({
    key: item.key,
    mode: item.valueMode,
    secretAction: 'keep',
    stored: item.valueMode === 'secret' && item.configured ? 'secret' : item.valueMode === 'public' ? 'public' : 'none',
    value: item.valueMode === 'public' ? (item.value ?? '') : '',
  }))
}

export function splitRuntimeConfigSetRows(
  rows: readonly EnvironmentVariableRow[],
  originalSecretKeys: ReadonlySet<string>,
): {
  publicVariables: RuntimeEnvironmentVariableInput[]
  clearBeforePublicUpdate: RuntimeSecretMutationItem[]
  secretMutations: RuntimeSecretMutationItem[]
} {
  const publicVariables: RuntimeEnvironmentVariableInput[] = []
  const clearBeforePublicUpdate: RuntimeSecretMutationItem[] = []
  const secretMutations: RuntimeSecretMutationItem[] = []
  const retainedSecretKeys = new Set<string>()

  for (const row of rows) {
    const key = row.key.trim()
    if (!key)
      continue
    if (row.mode === 'public') {
      publicVariables.push({ key, value: row.value, valueMode: 'public' })
      if (originalSecretKeys.has(key)) {
        clearBeforePublicUpdate.push({ key, operation: 'clear', valueMode: 'secret' })
        retainedSecretKeys.add(key)
      }
      continue
    }

    retainedSecretKeys.add(key)
    if (row.secretAction === 'set') {
      secretMutations.push({ key, operation: 'set', value: row.value, valueMode: 'secret' })
    }
    else if (row.secretAction === 'generate') {
      secretMutations.push({
        generation: { encoding: 'base64', length: 32 },
        key,
        operation: 'generate',
        valueMode: 'secret',
      })
    }
    else if (row.secretAction === 'clear' && originalSecretKeys.has(key)) {
      secretMutations.push({ key, operation: 'clear', valueMode: 'secret' })
    }
  }

  for (const originalKey of originalSecretKeys) {
    if (!retainedSecretKeys.has(originalKey))
      secretMutations.push({ key: originalKey, operation: 'clear', valueMode: 'secret' })
  }

  const clearedBeforeKeys = new Set(clearBeforePublicUpdate.map(item => item.key))
  const dedupedSecretMutations = secretMutations.filter(item => !(item.operation === 'clear' && clearedBeforeKeys.has(item.key)))

  publicVariables.sort((left, right) => left.key.localeCompare(right.key))
  return { clearBeforePublicUpdate, publicVariables, secretMutations: dedupedSecretMutations }
}

/**
 * 统一保存共享运行配置（含新建时同步写入密钥，以及编辑时安全处理 密钥↔明文 切换冲突）。
 */
export async function saveProjectRuntimeConfigSetWithSecrets({
  editingSet,
  onCreated,
  onPartialMutation,
  payload,
  projectId,
  rows,
}: {
  projectId: string
  editingSet: ProjectRuntimeConfigSet | null
  payload: Omit<ProjectRuntimeConfigSetPayload, 'environmentVariables'>
  rows: readonly EnvironmentVariableRow[]
  onCreated?: (created: ProjectRuntimeConfigSet) => void
  onPartialMutation?: () => void
}): Promise<ProjectRuntimeConfigSet> {
  const originalSecretKeys = new Set(
    (editingSet?.environmentVariables ?? [])
      .filter(item => item.valueMode === 'secret' && item.configured)
      .map(item => item.key),
  )
  const { clearBeforePublicUpdate, publicVariables, secretMutations } = splitRuntimeConfigSetRows(rows, originalSecretKeys)

  // 1. 已有密钥转为明文时，必须先清除密钥，否则更新普通配置会触发同名键冲突。
  if (editingSet && clearBeforePublicUpdate.length > 0) {
    const clearPayload: DeploymentTargetRuntimeSecretsPayload = { items: clearBeforePublicUpdate }
    await api.updateProjectRuntimeConfigSetRuntimeSecrets(projectId, editingSet.id, clearPayload)
  }

  // 2. 创建或更新运行配置主体与普通环境变量。
  const body: ProjectRuntimeConfigSetPayload = {
    configFiles: payload.configFiles?.trim() ?? '',
    enabled: Boolean(payload.enabled),
    environmentVariables: publicVariables,
    name: payload.name.trim(),
    secretFiles: payload.secretFiles?.trim() ?? '',
  }
  let saved: ProjectRuntimeConfigSet
  try {
    saved = editingSet
      ? await api.updateProjectRuntimeConfigSet(projectId, editingSet.id, body)
      : await api.createProjectRuntimeConfigSet(projectId, body)
  }
  catch (error) {
    if (editingSet && clearBeforePublicUpdate.length > 0)
      onPartialMutation?.()
    throw error
  }

  if (!editingSet)
    onCreated?.(saved)

  // 3. 写入、生成或清除密钥变量（支持新建时一次性落库）。
  if (secretMutations.length > 0) {
    const secretPayload: DeploymentTargetRuntimeSecretsPayload = { items: secretMutations }
    const secretResult = await api.updateProjectRuntimeConfigSetRuntimeSecrets(projectId, saved.id, secretPayload)
    return {
      ...saved,
      environmentVariables: secretResult.environmentVariables,
    }
  }

  return saved
}

export function buildEnvironmentToRows(
  variables: BuildVariableSet['variables'] | undefined,
  secrets: BuildVariableSet['secrets'] | undefined,
): EnvironmentVariableRow[] {
  const parsedVariables = parseBuildVariableRecord(variables)
  const publicRows = Object.entries(parsedVariables).map(([key, value]) =>
    createEnvironmentVariableRow({ key, mode: 'public', stored: 'public', value }),
  )
  const secretRows = Object.keys(secrets ?? {}).map(key =>
    createEnvironmentVariableRow({ key, mode: 'secret', secretAction: 'keep', stored: 'secret', value: '' }),
  )
  return [...publicRows, ...secretRows]
}

export function rowsToBuildEnvironment(rows: readonly EnvironmentVariableRow[]): {
  variables: Record<string, string>
  secrets: Record<string, string>
} {
  const variables: Record<string, string> = {}
  const secrets: Record<string, string> = {}

  for (const row of rows) {
    const key = row.key.trim()
    if (!key)
      continue
    if (row.mode === 'secret') {
      if (row.secretAction === 'clear')
        continue
      if (row.secretAction === 'keep' && row.stored === 'secret') {
        secrets[key] = ''
        continue
      }
      secrets[key] = row.value
      continue
    }
    variables[key] = row.value
  }

  return { secrets, variables }
}

function parseBuildVariableRecord(value: BuildVariableSet['variables'] | undefined): Record<string, string> {
  if (typeof value === 'string') {
    try {
      const parsed = JSON.parse(value)
      if (parsed && typeof parsed === 'object')
        return Object.fromEntries(Object.entries(parsed).map(([key, raw]) => [key, String(raw)]))
    }
    catch {
      return {}
    }
  }
  return Object.fromEntries(Object.entries(value ?? {}).map(([key, raw]) => [key, String(raw)]))
}
