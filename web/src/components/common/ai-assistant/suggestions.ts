import type { AIOptionIconName } from '@luna-devops/ai-interaction-card-contract'
import type { TFunction } from 'i18next'
import type { AIUIAction } from '@/api'

interface PresetSuggestion {
  icon: AIOptionIconName
  id: string
  labelKey: string
  messageKey: string
  tone?: 'default' | 'primary'
}

interface PresetGroup {
  matches: (pathname: string) => boolean
  pathSample: string
  suggestions: PresetSuggestion[]
}

export interface AISuggestionSet {
  actions: AIUIAction[]
  sourceKey: string
}

type PresetItemSpec = readonly [name: string, icon: AIOptionIconName]

export const presetGroups: PresetGroup[] = [
  preset('/dashboard', '/dashboard', 'dashboard', [
    ['overview', 'gauge'],
    ['failures', 'wrench'],
    ['projects', 'folder-kanban'],
    ['events', 'activity'],
  ]),
  preset(/^\/projects\/[^/]+\/apps\/[^/]+(?:\/deployments\/(?:new|[^/]+\/edit))?$/, '/projects/prj_1/apps/app_1', 'application', [
    ['status', 'activity'],
    ['releases', 'rocket'],
    ['logs', 'terminal'],
    ['config', 'settings'],
  ]),
  preset(/^\/projects\/[^/]+$/, '/projects/prj_1', 'project', [
    ['applications', 'box'],
    ['deploy', 'rocket'],
    ['health', 'activity'],
    ['gateway', 'globe'],
  ]),
  preset('/projects', '/projects', 'projects', [
    ['list', 'folder-kanban'],
    ['create', 'box'],
    ['deploy', 'rocket'],
  ]),
  preset('/events', '/events', 'events', [
    ['errors', 'activity'],
    ['recent', 'list-checks'],
    ['diagnose', 'wrench'],
  ]),
  preset('/inbox', '/inbox', 'inbox', [
    ['unread', 'message-circle'],
    ['actions', 'list-checks'],
    ['diagnose', 'wrench'],
  ]),
  preset('/code-repositories', '/code-repositories', 'repositories', [
    ['connected', 'git-branch'],
    ['add', 'code'],
    ['deploy', 'rocket'],
  ]),
  preset('/registries', '/registries', 'registries', [
    ['status', 'package'],
    ['add', 'box'],
    ['images', 'search'],
  ]),
  preset('/clusters', '/clusters', 'clusters', [
    ['health', 'cloud'],
    ['resources', 'gauge'],
    ['diagnose', 'wrench'],
  ]),
  preset('/app-templates', '/app-templates', 'templates', [
    ['search', 'search'],
    ['databases', 'database'],
    ['deploy', 'rocket'],
  ]),
  preset('/billing', '/billing', 'billing', [
    ['usage', 'gauge'],
    ['costs', 'activity'],
    ['alerts', 'shield-check'],
  ]),
  preset('/settings/account', '/settings/account', 'account', [
    ['profile', 'settings'],
    ['security', 'shield-check'],
    ['tokens', 'code'],
  ]),
  preset('/settings/auth-providers', '/settings/auth-providers', 'authProviders', [
    ['status', 'shield-check'],
    ['configure', 'settings'],
    ['diagnose', 'wrench'],
  ]),
  preset('/settings/notifications', '/settings/notifications', 'notifications', [
    ['channels', 'message-circle'],
    ['rules', 'settings'],
    ['test', 'rocket'],
  ]),
  preset('/notification-channels', '/notification-channels', 'notifications', [
    ['channels', 'message-circle'],
    ['rules', 'settings'],
    ['test', 'rocket'],
  ]),
  preset('/settings/operations', '/settings/operations', 'operations', [
    ['health', 'activity'],
    ['retention', 'database'],
    ['events', 'list-checks'],
  ]),
  preset('/settings/site', '/settings/site', 'site', [
    ['assistant', 'message-circle'],
    ['policies', 'shield-check'],
    ['configuration', 'settings'],
  ]),
  preset('/settings/users', '/settings/users', 'users', [
    ['list', 'list-checks'],
    ['permissions', 'shield-check'],
    ['invite', 'folder-kanban'],
  ]),
]

const fallbackSuggestions = suggestions('general', [
  ['overview', 'book-open'],
  ['diagnose', 'wrench'],
  ['guide', 'circle-help'],
])

export const MAX_WELCOME_SUGGESTIONS = 5

export function resolveAIPresetSuggestions(
  pathname: string,
  t: TFunction,
  allowPresets: boolean,
  insights: readonly AIUIAction[] = [],
): AISuggestionSet | null {
  if (!allowPresets)
    return null

  const group = presetGroups.find(candidate => candidate.matches(pathname))
  const presets = group?.suggestions ?? fallbackSuggestions
  const presetActions: AIUIAction[] = presets.map(item => ({
    version: 1,
    id: `preset-${item.id}`,
    repeatable: false,
    type: 'send_message',
    label: t(`${item.labelKey}.label`),
    description: t(`${item.labelKey}.description`),
    tone: item.tone ?? 'default',
    visual: { type: 'icon', value: item.icon },
    payload: { message: t(`${item.messageKey}.message`) },
  }))

  const merged: AIUIAction[] = []
  const seenIds = new Set<string>()
  for (const action of [...insights, ...presetActions]) {
    const key = action.id ?? `${action.type}:${action.label ?? ''}`
    if (seenIds.has(key))
      continue
    seenIds.add(key)
    merged.push(action)
    if (merged.length >= MAX_WELCOME_SUGGESTIONS)
      break
  }

  return {
    actions: merged,
    sourceKey: `preset:${group ? pathname : 'general'}`,
  }
}

function preset(path: string | RegExp, pathSample: string, group: string, items: readonly PresetItemSpec[]): PresetGroup {
  return {
    matches: typeof path === 'string' ? pathname => pathname === path : pathname => path.test(pathname),
    pathSample,
    suggestions: suggestions(group, items),
  }
}

function suggestions(group: string, items: readonly PresetItemSpec[]): PresetSuggestion[] {
  return items.map(([item, icon], index) => ({
    icon,
    id: `${group}-${item}`,
    labelKey: `aiAssistant.options.presets.${group}.${item}`,
    messageKey: `aiAssistant.options.presets.${group}.${item}`,
    tone: index === 0 ? 'primary' : 'default',
  }))
}
