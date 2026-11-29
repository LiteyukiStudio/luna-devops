// Every entry documents a dynamic key source that cannot be enumerated from the call expression alone.
// New or changed expressions fail check:i18n until their bounded source or fallback is reviewed here.
export const auditedDynamicTranslationCalls = {
  'src/api/core.ts|translationKey': 'The API error translator checks i18next.exists before calling t.',
  'src/components/common/access-token-scope.ts|key': 'The key is derived from the accessTokens.scopeLabels prefix and falls back to the raw scope value.',
  ['src/components/common/ai-assistant/suggestions.ts|`' + '$' + '{item.labelKey}.label`']: 'Preset suggestion keys are generated from the local preset catalog.',
  ['src/components/common/ai-assistant/suggestions.ts|`' + '$' + '{item.labelKey}.description`']: 'Preset suggestion description keys are generated from the local preset catalog.',
  ['src/components/common/ai-assistant/suggestions.ts|`' + '$' + '{item.messageKey}.message`']: 'Preset suggestion keys are generated from the local preset catalog.',
  'src/components/common/ai-assistant/timeline.tsx|runFailureTranslationKey(block.errorCode)': 'runFailureTranslationKey returns a bounded aiAssistant failure key.',
  'src/components/common/ai-assistant/tool-call-details.tsx|field.labelKey': 'The Agent card field checks i18next.exists and otherwise displays provider data.',
  'src/components/common/ai-assistant/tool-call.tsx|block.titleKey': 'The Agent card title checks i18next.exists and falls back to the tool display name.',
  'src/components/common/ai-assistant/tool-call.tsx|runFailureTranslationKey(errorCode)': 'runFailureTranslationKey returns a bounded aiAssistant failure key.',
  'src/components/common/ai-assistant/tool-call.tsx|block.result.summaryKey': 'The Agent card summary checks i18next.exists and falls back to resultAvailable.',
  'src/components/common/inbox/message-format.ts|titleKey': 'The key comes from the local titleCatalog and has an inbox fallback.',
  'src/components/common/inbox/message-format.ts|contentKey': 'The key comes from the local contentCatalog and has an inbox fallback.',
  'src/layouts/AppLayout.tsx|rule.titleKey': 'Page title keys come from the local route title catalog.',
  'src/layouts/AppLayout.tsx|section.titleKey': 'Sidebar section keys come from the local navigation catalog.',
  'src/layouts/AppLayout.tsx|item.labelKey': 'Sidebar item keys come from the local navigation catalog.',
  'src/layouts/AppLayout.tsx|section.labelKey': 'Project sidebar keys come from the project workspace section catalog (nav.projectSections).',
  'src/pages/applications/deployments/application-deployment-bundle-import-dialog.tsx|errorKey': 'The API error key is translated only after i18next.exists succeeds.',
  'src/pages/applications/deployments/application-deployment-bundle-import-dialog.tsx|fallbackKey': 'Callers pass bounded bundleImport fallback keys.',
  'src/pages/applications/gateway/application-gateway-panel.tsx|messageKey': 'The key is selected from three literal gateway domain result keys.',
  'src/pages/applications/gateway/application-gateway-panel.tsx|gatewayRouteTlsModeLabels[item.tlsMode]': 'TLS mode keys come from the local exhaustive mode map.',
  'src/pages/settings/identity/UsersPage.tsx|languageKeys[user.language] ?? \'languages.zhCN\'': 'Language keys come from a local supported-language map with a zh-CN fallback.',
  'src/pages/settings/ai/ai-assistant-settings.ts|messageKey': 'boundedInt callers pass literal settings.ai validation keys.',
}

// The Agent emits these keys in interaction-card/timeline payloads consumed by the Web UI.
// They are listed exactly so unrelated aiAssistant resources remain subject to the unused-key gate.
export const auditedExternalTranslationKeys = {
  'luna-agent/src/executor/cards.ts': [
    'aiAssistant.cards.created',
    'aiAssistant.cards.failed',
    'aiAssistant.cards.preparing',
    'aiAssistant.cards.preparingToolTitle',
    'aiAssistant.cards.toolTitle',
  ],
  'luna-agent/src/executor/internal-tools.ts': [
    'aiAssistant.tools.navigateToRoute',
    'aiAssistant.tools.navigateToRouteReady',
    'aiAssistant.tools.renameConversation',
    'aiAssistant.tools.renameConversationCompleted',
    'aiAssistant.tools.renameConversationLocked',
  ],
  'luna-agent/src/timeline-presenter.ts': [
    'aiAssistant.options.description',
    'aiAssistant.options.title',
  ],
}
