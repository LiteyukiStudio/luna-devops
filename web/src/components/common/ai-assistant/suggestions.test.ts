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

  it('prepends page error insights ahead of static presets and caps total options at 5', () => {
    const insights = [
      {
        version: 1 as const,
        id: 'ins-app-build-1',
        repeatable: false,
        type: 'send_message' as const,
        label: '修复 main 构建失败',
        description: 'AI 已诊断 · 缺少锁文件',
        tone: 'danger' as const,
        visual: { type: 'icon' as const, value: 'wrench' as const },
        payload: { message: '请修复构建 1' },
      },
      {
        version: 1 as const,
        id: 'ins-app-rel-2',
        repeatable: false,
        type: 'send_message' as const,
        label: '修复 prod 发布失败',
        description: '滚动更新超时',
        tone: 'danger' as const,
        visual: { type: 'icon' as const, value: 'rocket' as const },
        payload: { message: '请修复发布 2' },
      },
    ]
    const result = resolveAIPresetSuggestions('/projects/prj_1/apps/app_1', i18next.t, true, insights)
    expect(result?.actions).toHaveLength(5)
    expect(result?.actions.slice(0, 2).map(item => item.id)).toEqual(['ins-app-build-1', 'ins-app-rel-2'])
    expect(result?.actions.slice(2).map(item => item.id)).toEqual([
      'preset-application-status',
      'preset-application-releases',
      'preset-application-logs',
    ])
  })
})
