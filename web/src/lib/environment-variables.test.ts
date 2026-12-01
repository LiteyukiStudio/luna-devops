import { describe, expect, it } from 'vitest'
import i18next from '@/i18n'
import {
  buildEnvironmentToRows,
  createEnvironmentVariableRow,
  importDotEnvIntoRows,
  rowsToBuildEnvironment,
  splitRuntimeConfigSetRows,
  validateEnvironmentVariableRows,
} from './environment-variables'

describe('environment variable unified helpers', () => {
  it('round-trips build environment variables and secrets including keep, replace, clear, and mode switches', () => {
    const rows = buildEnvironmentToRows({ HTTP_PROXY: 'http://proxy:8080' }, { NPM_TOKEN: true, OLD_SECRET: true })
    expect(rows).toHaveLength(3)

    const updated = rows.map((row) => {
      if (row.key === 'OLD_SECRET')
        return { ...row, secretAction: 'clear' as const }
      return row
    })
    updated.push(createEnvironmentVariableRow({ key: 'NEW_SECRET', mode: 'secret', secretAction: 'set', value: 's3cr3t' }))

    expect(rowsToBuildEnvironment(updated)).toEqual({
      secrets: {
        NEW_SECRET: 's3cr3t',
        NPM_TOKEN: '',
      },
      variables: {
        HTTP_PROXY: 'http://proxy:8080',
      },
    })
  })

  it('splits runtime config set rows with conflict-safe clear-before-public ordering', () => {
    const originalSecrets = new Set(['DB_PASS', 'REMOVED_SECRET', 'KEPT_SECRET'])
    const rows = [
      createEnvironmentVariableRow({ key: 'DB_PASS', mode: 'public', stored: 'secret', value: 'plain-now' }),
      createEnvironmentVariableRow({ key: 'KEPT_SECRET', mode: 'secret', secretAction: 'keep', stored: 'secret', value: '' }),
      createEnvironmentVariableRow({ key: 'GEN_KEY', mode: 'secret', secretAction: 'generate', stored: 'none', value: '' }),
      createEnvironmentVariableRow({ key: 'APP_ENV', mode: 'public', stored: 'none', value: 'prod' }),
    ]

    const result = splitRuntimeConfigSetRows(rows, originalSecrets)
    expect(result.clearBeforePublicUpdate).toEqual([
      { key: 'DB_PASS', operation: 'clear', valueMode: 'secret' },
    ])
    expect(result.publicVariables).toEqual([
      { key: 'APP_ENV', value: 'prod', valueMode: 'public' },
      { key: 'DB_PASS', value: 'plain-now', valueMode: 'public' },
    ])
    expect(result.secretMutations).toEqual([
      { generation: { encoding: 'base64', length: 32 }, key: 'GEN_KEY', operation: 'generate', valueMode: 'secret' },
      { key: 'REMOVED_SECRET', operation: 'clear', valueMode: 'secret' },
    ])
  })

  it('validates duplicate keys across public and secret modes and preserves secrets during dotenv import', () => {
    const rows = [
      createEnvironmentVariableRow({ key: 'API_KEY', mode: 'secret', secretAction: 'keep', stored: 'secret', value: '' }),
      createEnvironmentVariableRow({ key: 'API_KEY', mode: 'public', stored: 'none', value: 'dup' }),
    ]
    const validation = validateEnvironmentVariableRows(rows, i18next.t)
    expect(validation.isValid).toBe(false)
    expect(validation.errors[1]?.key).toBeTruthy()

    const imported = importDotEnvIntoRows(
      [
        createEnvironmentVariableRow({ key: 'API_KEY', mode: 'secret', secretAction: 'keep', stored: 'secret', value: '' }),
        createEnvironmentVariableRow({ key: 'LOG_LEVEL', mode: 'public', stored: 'public', value: 'info' }),
      ],
      [
        { key: 'API_KEY', value: 'should-not-overwrite-secret' },
        { key: 'LOG_LEVEL', value: 'debug' },
        { key: 'TZ', value: 'Asia/Shanghai' },
      ],
      true,
    )
    expect(imported.find(row => row.key === 'API_KEY')).toMatchObject({ mode: 'secret', value: '' })
    expect(imported.find(row => row.key === 'LOG_LEVEL')).toMatchObject({ mode: 'public', value: 'debug' })
    expect(imported.find(row => row.key === 'TZ')).toMatchObject({ mode: 'public', value: 'Asia/Shanghai' })
  })
})
