import type { DeploymentTargetFormValues } from '../deployment-target-form'
import type { EnvironmentRowError, EnvironmentVariableRow } from '@/lib/environment-variables'
import { useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { EnvironmentVariablesTable } from '@/components/common/environment-variables-table'
import { maxRuntimeEnvironmentVariables } from '../deployment-target-form'

/**
 * 普通配置与加密配置的统一键值表。名称在两种模式之间唯一；
 * 加密行的替换、重新生成与清除都只暂存在表单里，随部署配置一起保存。
 */
export function RuntimeEnvironmentTable() {
  const { t } = useTranslation()
  const { control, formState, setValue, trigger } = useFormContext<DeploymentTargetFormValues>()
  const rows = useWatch({ control, name: 'environmentVariables' })

  const tableRows: EnvironmentVariableRow[] = rows.map((row, index) => ({
    id: row.id ?? `env-row-${index}`,
    key: row.key,
    mode: row.mode,
    secretAction: row.secretAction,
    stored: row.stored,
    value: row.value,
  }))

  const errors: Record<number, EnvironmentRowError> = {}
  const fieldErrors = formState.errors.environmentVariables
  if (Array.isArray(fieldErrors)) {
    fieldErrors.forEach((entry, index) => {
      if (!entry)
        return
      const key = typeof entry.key?.message === 'string' ? entry.key.message : undefined
      const value = typeof entry.value?.message === 'string' ? entry.value.message : undefined
      if (key || value)
        errors[index] = { key, value }
    })
  }

  const handleChange = (nextRows: EnvironmentVariableRow[]) => {
    setValue(
      'environmentVariables',
      nextRows.map(({ id, key, mode, secretAction, stored, value }) => ({ id, key, mode, secretAction, stored, value })),
      { shouldDirty: true, shouldValidate: formState.isSubmitted },
    )
    if (formState.isSubmitted)
      void trigger('environmentVariables')
  }

  return (
    <EnvironmentVariablesTable
      allowEncryption
      allowGenerateSecret
      errors={errors}
      hint={t('deploymentsPage.runtimeEnvVarsHint')}
      maxRows={maxRuntimeEnvironmentVariables}
      rows={tableRows}
      title={t('common.envEditor.environmentTableTitle')}
      onChange={handleChange}
    />
  )
}
