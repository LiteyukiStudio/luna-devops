import { beforeEach, describe, expect, it } from 'vitest'
import i18next, { loadTranslationBundles } from '@/i18n'
import { supportedLanguages } from '@/i18n/config'
import { presetGroups, resolveAIPresetSuggestions } from './suggestions'

describe('ai assistant suggestion selection', () => {
  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
  })

  it('uses localized page presets with icons and concise descriptions before the first user turn', () => {
    const suggestions = resolveAIPresetSuggestions('/projects', i18next.t, true)

    expect(suggestions?.sourceKey).toBe('preset:/projects')
    expect(suggestions?.actions).toHaveLength(3)
    expect(suggestions?.actions.map(action => 'label' in action ? action.label : undefined)).toEqual([
      '查看项目空间',
      '创建项目空间',
      '部署代码仓库',
    ])
    expect(suggestions?.actions.map(action => 'description' in action ? action.description : undefined)).toEqual([
      '汇总各项目状态与异常项',
      '通过交互表单新建项目空间',
      '从绑定仓库到构建上线引导',
    ])
    expect(suggestions?.actions[0]).toMatchObject({
      tone: 'primary',
      type: 'send_message',
      visual: { type: 'icon', value: 'folder-kanban' },
    })
  })

  it('resolves non-empty localized labels, concise descriptions, messages, and icons across all routes and languages', async () => {
    const sampleRoutes = [...presetGroups.map(group => group.pathSample), '/unknown-route']
    for (const language of supportedLanguages) {
      await i18next.changeLanguage(language)
      await loadTranslationBundles(['aiAssistant'])
      for (const route of sampleRoutes) {
        const result = resolveAIPresetSuggestions(route, i18next.t, true)
        expect(result).not.toBeNull()
        for (const action of result!.actions) {
          expect(action.type).toBe('send_message')
          if (action.type !== 'send_message')
            continue
          expect(action.label).toBeTruthy()
          expect(action.label).not.toMatch(/^aiAssistant\./)
          expect(action.description).toBeTruthy()
          expect(action.description).not.toMatch(/^aiAssistant\./)
          expect(action.payload.message).toBeTruthy()
          expect(action.payload.message).not.toMatch(/^aiAssistant\./)
          expect(action.visual).toMatchObject({ type: 'icon' })
        }
      }
    }
  })

  it('does not flash presets before an existing conversation timeline loads', () => {
    expect(resolveAIPresetSuggestions('/projects', i18next.t, false)).toBeNull()
  })
})
