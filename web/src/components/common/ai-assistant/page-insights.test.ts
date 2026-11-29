import { QueryClient } from '@tanstack/react-query'
import { beforeEach, describe, expect, it } from 'vitest'
import i18next, { loadTranslationBundles } from '@/i18n'
import { supportedLanguages } from '@/i18n/config'
import { parseAIOptionActions } from './actions'
import { extractAIPageErrorInsights, sliceUtf16Safe, truncateInline } from './page-insights'
import { resolveAIPresetSuggestions } from './suggestions'

describe('tier 1 AI page error insights', () => {
  const recentIso = () => new Date(Date.now() - 5 * 60 * 1000).toISOString()

  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
    await loadTranslationBundles(['aiAssistant'])
  })

  it('surfaces failed latest build with existing AI diagnosis context and strips non-allowlisted proposed arguments', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['build-runs', 'prj_1', 'app_1'], [
      {
        id: 'br_failed_latest',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        status: 'failed',
        failureCode: 'job_failed',
        sourceBranch: 'main',
        createdAt: recentIso(),
        aiDiagnosis: {
          id: 'diag_1',
          subjectType: 'build_run',
          subjectId: 'br_failed_latest',
          status: 'succeeded',
          failureCode: 'job_failed',
          rootCauseSummary: 'Dockerfile 第 12 行 pnpm install 缺少 lockfile 导致退出码 1',
          confidence: 'high',
          suggestions: ['将 --frozen-lockfile 调整为提交最新 pnpm-lock.yaml', '确认构建上下文目录包含根锁文件'],
          proposedAction: {
            toolName: 'delivery_update_target_build',
            summary: '修正构建上下文目录为仓库根目录',
            arguments: {
              deploymentTargetId: 'dt_prod',
              buildContext: '.',
              secretEnvToken: 'MUST_NOT_LEAK_SECRET',
            },
          },
          createdAt: recentIso(),
        },
      },
    ])

    const insights = extractAIPageErrorInsights(queryClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=builds',
      hash: '',
    }, i18next.t)

    expect(insights).toHaveLength(1)
    const parsed = parseAIOptionActions(insights)
    expect(parsed).toHaveLength(1)
    expect(parsed[0]).toMatchObject({
      tone: 'danger',
      type: 'send_message',
      label: '修复 main 构建失败',
    })
    expect(parsed[0]?.description).toContain('AI 已诊断')
    expect(parsed[0]?.description).toContain('pnpm install')
    if (parsed[0]?.type === 'send_message') {
      expect(parsed[0].payload.message).toContain('br_failed_latest')
      expect(parsed[0].payload.message).toContain('【已有 AI 诊断结论】')
      expect(parsed[0].payload.message).toContain('Dockerfile 第 12 行')
      expect(parsed[0].payload.message).toContain('delivery_update_target_build')
      expect(parsed[0].payload.message).toContain('buildContext=.')
      expect(parsed[0].payload.message).not.toContain('MUST_NOT_LEAK_SECRET')
      expect(parsed[0].payload.message).not.toContain('secretEnvToken')
    }

    const merged = resolveAIPresetSuggestions('/projects/prj_1/apps/app_1', i18next.t, true, insights)
    expect(merged?.actions).toHaveLength(5)
    expect(merged?.actions[0]?.id).toBe(parsed[0]?.id)
  })

  it('ignores older failed builds or filtered status=failed pages when latest build succeeded unless focused via #buildRunId', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['build-runs', 'prj_1', 'app_1'], [
      {
        id: 'br_old_failed',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        status: 'failed',
        failureCode: 'job_failed',
        sourceBranch: 'feat/old',
        createdAt: '2026-11-29T10:00:00Z',
      },
      {
        id: 'br_new_ok',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        status: 'succeeded',
        failureCode: '',
        sourceBranch: 'main',
        createdAt: '2026-11-30T00:10:00Z',
      },
    ])
    // Filtered status='failed' query should not fool latestBuild when direct build-runs isn't present
    const filteredOnlyClient = new QueryClient()
    filteredOnlyClient.setQueryData(['build-runs-page', 'prj_1', 'app_1', 1, 10, '', '', 'failed', '', ''], {
      items: [
        {
          id: 'br_filtered_failed',
          projectId: 'prj_1',
          applicationId: 'app_1',
          deploymentTargetId: 'dt_prod',
          status: 'failed',
          failureCode: 'job_failed',
          sourceBranch: 'main',
          createdAt: '2026-11-29T10:00:00Z',
        },
      ],
    })

    expect(extractAIPageErrorInsights(queryClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=builds',
      hash: '',
    }, i18next.t)).toHaveLength(0)

    expect(extractAIPageErrorInsights(filteredOnlyClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=builds',
      hash: '',
    }, i18next.t)).toHaveLength(0)

    const hashFocused = extractAIPageErrorInsights(filteredOnlyClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=builds',
      hash: '#buildRunId=br_filtered_failed',
    }, i18next.t)
    expect(hashFocused).toHaveLength(1)
    expect(hashFocused[0]?.type === 'send_message' && hashFocused[0].payload.message).toContain('br_filtered_failed')
  })

  it('prioritizes tab-relevant insights on deployments, gateway, and settings tabs, and avoids stale runtime diagnosis injection', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['build-runs', 'prj_1', 'app_1'], [
      {
        id: 'br_fail',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        status: 'timeout',
        failureCode: 'timeout',
        sourceBranch: 'main',
        createdAt: recentIso(),
      },
    ])
    queryClient.setQueryData(['deployment-targets', 'prj_1', 'app_1'], [
      {
        id: 'dt_prod',
        projectId: 'prj_1',
        applicationId: 'app_1',
        name: '生产环境',
        stage: 'prod',
        enabled: true,
        status: 'degraded',
        observationCode: 'runtime.image_pull_failed',
        desiredReplicas: 2,
        readyReplicas: 1,
        deleteStatus: 'active',
        deleteCode: '',
      },
    ])
    // Old mismatched OOM diagnosis should NOT be injected into an image_pull_failed runtime issue
    queryClient.setQueryData(['project-ai-diagnoses', 'prj_1', 1, 10, 'all', 'all'], {
      items: [
        {
          id: 'pdiag_mismatched',
          projectId: 'prj_1',
          applicationId: 'app_1',
          applicationName: 'api',
          deploymentTargetId: 'dt_prod',
          deploymentTargetName: 'prod',
          category: 'runtime',
          subjectType: 'runtime_incident',
          subjectId: 'inc_old',
          status: 'succeeded',
          triggerCode: 'runtime.pod_oom_killed',
          rootCauseSummary: '旧的 OOM 诊断不应注入镜像拉取错误',
          confidence: 'high',
          suggestions: [],
          deepLink: '',
          createdAt: recentIso(),
        },
      ],
    })
    queryClient.setQueryData(['releases', 'prj_1', 'app_1'], [
      {
        id: 'rel_fail',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        status: 'failed',
        failureCode: 'rollout_timeout',
        createdAt: recentIso(),
      },
    ])
    queryClient.setQueryData(['gateway-routes', 'prj_1', 'app_1'], [
      {
        id: 'gw_1',
        projectId: 'prj_1',
        applicationId: 'app_1',
        deploymentTargetId: 'dt_prod',
        host: 'api.example.com',
        enabled: true,
        tlsMode: 'http-challenge',
        certificateStatus: 'failed',
        dnsStatus: 'verified',
        status: 'ready',
        deleteStatus: 'active',
      },
    ])
    queryClient.setQueryData(['repository-bindings', 'prj_1', 'all'], [
      {
        id: 'rb_1',
        projectId: 'prj_1',
        applicationId: 'app_1',
        owner: 'liteyuki',
        repo: 'devops',
        webhookEnabled: true,
        webhookStatus: 'unavailable',
        webhookObservationCode: 'git.webhook_unreachable',
      },
    ])

    const gatewayTabInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=gateway',
      hash: '',
    }, i18next.t)
    expect(gatewayTabInsights).toHaveLength(3)
    expect(gatewayTabInsights[0]?.label).toContain('api.example.com')

    const deploymentsTabInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=deployments',
      hash: '',
    }, i18next.t)
    expect(deploymentsTabInsights).toHaveLength(3)
    expect(deploymentsTabInsights[0]?.label).toContain('生产环境')
    for (const action of deploymentsTabInsights) {
      if (action.type === 'send_message')
        expect(action.payload.message).not.toContain('旧的 OOM 诊断不应注入镜像拉取错误')
    }

    const settingsTabInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/projects/prj_1/apps/app_1',
      search: '?tab=settings',
      hash: '',
    }, i18next.t)
    expect(settingsTabInsights[0]?.label).toContain('liteyuki/devops')
  })

  it('merges matching runtime AI diagnosis onto abnormal project app without emitting duplicate cards, and validates all 5 locales', async () => {
    const queryClient = new QueryClient()
    const freshCreatedAt = recentIso()
    queryClient.setQueryData(['project-ai-diagnoses', 'prj_1', 1, 10, 'all', 'all'], {
      items: [
        {
          id: 'pdiag_oom',
          projectId: 'prj_1',
          applicationId: 'app_1',
          applicationName: 'billing-worker',
          deploymentTargetId: 'dt_prod',
          deploymentTargetName: 'prod',
          category: 'runtime',
          subjectType: 'runtime_incident',
          subjectId: 'inc_1',
          status: 'succeeded',
          triggerCode: 'runtime.pod_oom_killed',
          rootCauseSummary: '容器内存上限 256Mi 不足导致 OOMKilled',
          confidence: 'high',
          suggestions: ['将内存配额提升至 512Mi'],
          proposedAction: {
            toolName: 'delivery_update_target_runtime',
            summary: '调高内存上限至 512Mi',
            arguments: { deploymentTargetId: 'dt_prod', memoryLimit: '512Mi' },
          },
          circuitBreakerTripped: true,
          deepLink: '/projects/prj_1/apps/app_1?tab=deployments',
          createdAt: freshCreatedAt,
        },
        {
          id: 'pdiag_release',
          projectId: 'prj_1',
          applicationId: 'app_2',
          applicationName: 'web-portal',
          deploymentTargetId: 'dt_web',
          deploymentTargetName: 'prod',
          category: 'delivery',
          subjectType: 'release',
          subjectId: 'rel_web_1',
          status: 'succeeded',
          triggerCode: 'pre_hook_failed',
          rootCauseSummary: '数据库迁移前置钩子超时',
          confidence: 'high',
          suggestions: ['检查迁移脚本锁等待'],
          deepLink: '/projects/prj_1/apps/app_2?tab=deployments',
          createdAt: freshCreatedAt,
        },
      ],
    })
    queryClient.setQueryData(['project-volumes', 'prj_1', { page: 1 }], {
      items: [
        {
          id: 'pvol_1',
          projectId: 'prj_1',
          displayName: 'postgres-data',
          claimName: 'pvc-pg',
          availability: 'unavailable',
          lifecycleState: 'error',
          lastErrorCode: 'volume.provision_failed',
        },
      ],
    })
    queryClient.setQueryData(['applications', 'prj_1', 1, 10], {
      items: [
        {
          id: 'app_1',
          projectId: 'prj_1',
          name: 'billing-worker',
          identifier: 'billing-worker',
          deleteStatus: 'active',
          deploymentSummary: {
            targetCount: 1,
            desiredReplicas: 2,
            readyReplicas: 1,
            status: 'degraded',
            targets: [{
              id: 'dt_prod',
              stage: 'prod',
              enabled: true,
              deployed: true,
              desiredReplicas: 2,
              readyReplicas: 1,
              status: 'degraded',
              observationCode: 'runtime.oom_killed',
            }],
          },
        },
      ],
    })
    // Older failed build followed by newer succeeded build on the same target must NOT trigger a false build failure insight
    queryClient.setQueryData(['project-overview-build-runs', 'prj_1'], {
      items: [
        {
          id: 'br_latest_ok',
          projectId: 'prj_1',
          applicationId: 'app_1',
          deploymentTargetId: 'dt_prod',
          status: 'succeeded',
          failureCode: '',
          sourceBranch: 'main',
          createdAt: freshCreatedAt,
        },
        {
          id: 'br_older_fail',
          projectId: 'prj_1',
          applicationId: 'app_1',
          deploymentTargetId: 'dt_prod',
          status: 'failed',
          failureCode: 'job_failed',
          sourceBranch: 'main',
          createdAt: '2026-11-28T00:00:00Z',
        },
      ],
    })

    for (const language of supportedLanguages) {
      await i18next.changeLanguage(language)
      await loadTranslationBundles(['aiAssistant'])
      const insights = extractAIPageErrorInsights(queryClient, {
        pathname: '/projects/prj_1',
        search: '?tab=ai-diagnosis',
        hash: '',
      }, i18next.t)
      expect(insights).toHaveLength(3)
      // pdiag_oom is merged onto prj-app-app_1 rather than duplicated, leaving room for pdiag_release and pvol_1
      expect(insights.map(item => item.id)).toEqual([
        'ins-prj-diag-pdiag_release',
        'ins-prj-app-app_1',
        'ins-prj-vol-pvol_1',
      ])
      const appCard = insights.find(item => item.id === 'ins-prj-app-app_1')
      expect(appCard?.type === 'send_message' && appCard.payload.message).toContain('OOMKilled')

      const parsed = parseAIOptionActions(insights)
      expect(parsed).toHaveLength(3)
      for (const action of parsed) {
        expect(action.label).toBeTruthy()
        expect(action.label).not.toMatch(/^aiAssistant\./)
        expect(action.description).toBeTruthy()
        expect(action.description).not.toMatch(/^aiAssistant\./)
        if (action.type === 'send_message') {
          expect(action.payload.message).not.toMatch(/^aiAssistant\./)
        }
      }
    }
  })

  it('slices UTF-16 strings without splitting surrogate pairs', () => {
    const emojiText = 'abc🚀def'
    // '🚀' occupies indices 3 (high surrogate) and 4 (low surrogate)
    expect(sliceUtf16Safe(emojiText, 4)).toBe('abc')
    const truncated = truncateInline(emojiText, 5)
    expect(truncated).toBe('abc…')
    expect(truncated.includes('\uFFFD')).toBe(false)
  })
})
