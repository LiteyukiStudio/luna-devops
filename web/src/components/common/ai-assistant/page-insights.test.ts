import { QueryClient, QueryObserver } from '@tanstack/react-query'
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

describe('tier 2 AI page error insights (dashboard, inbox, events)', () => {
  const recentIso = () => new Date(Date.now() - 5 * 60 * 1000).toISOString()
  const futureIso = () => new Date(Date.now() + 60 * 60 * 1000).toISOString()

  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
    await loadTranslationBundles(['aiAssistant'])
  })

  it('extracts dashboard attention items, deduplicates recent apps, and gates readiness insights by platformAdmin', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['dashboard', 'related'], {
      generatedAt: recentIso(),
      summary: { projects: 2, applications: 3, activeBuilds: 0, activeReleases: 0, attentionItems: 1, healthyClusters: 0, totalClusters: 1 },
      projects: [{ id: 'prj_1', name: '核心业务', identifier: 'core', description: '', pinned: true, applicationCount: 2 }],
      attention: [
        {
          key: 'att_1',
          category: 'release',
          severity: 'error',
          occurrences: 3,
          latest: {
            id: 'evt_rel_1',
            type: 'release.failed',
            category: 'release',
            severity: 'error',
            status: 'failed',
            message: 'rollout failed',
            project: { id: 'prj_1', name: '核心业务', identifier: 'core' },
            application: { id: 'app_covered', name: 'api-gateway', identifier: 'api-gateway' },
            deploymentTarget: { id: 'dt_prod', name: 'prod', identifier: 'prod' },
            resourceType: 'release',
            resourceId: 'rel_99',
            links: {},
            occurredAt: recentIso(),
          },
        },
      ],
      activities: [],
      applicationActivities: [],
      readiness: {
        clusters: { status: 'unavailable', available: 0, total: 2 },
        registries: { status: 'not-configured', available: 0, total: 0 },
      },
    })
    queryClient.setQueryData(['dashboard-applications', 'prj_1', 20], {
      items: [
        {
          id: 'app_covered',
          projectId: 'prj_1',
          name: 'api-gateway',
          identifier: 'api-gateway',
          deleteStatus: 'active',
          deploymentSummary: { targetCount: 1, desiredReplicas: 2, readyReplicas: 0, status: 'unavailable', targets: [] },
        },
        {
          id: 'app_other',
          projectId: 'prj_1',
          name: 'worker-cron',
          identifier: 'worker-cron',
          deleteStatus: 'active',
          deploymentSummary: { targetCount: 1, desiredReplicas: 1, readyReplicas: 0, status: 'degraded', targets: [] },
        },
      ],
    })

    const memberInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/dashboard',
      search: '',
      hash: '',
    }, i18next.t, { isPlatformAdmin: false })
    expect(memberInsights.map(item => item.id)).toEqual(['ins-dash-att-evt_rel_1', 'ins-dash-app-app_other'])

    const adminInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/dashboard',
      search: '',
      hash: '',
    }, i18next.t, { isPlatformAdmin: true })
    expect(adminInsights).toHaveLength(3)
    expect(adminInsights.map(item => item.id)).toEqual([
      'ins-dash-att-evt_rel_1',
      'ins-dash-app-app_other',
      'ins-dash-clusters',
    ])
    const clusterInsight = adminInsights[2]
    expect(clusterInsight?.type === 'send_message' && clusterInsight.payload.message).not.toContain('0/2')
  })

  it('extracts inbox runtime self-heal diagnosis & proposal, skips expired/completed/billing messages, and validates all 5 locales', async () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['inbox', 'detail', 'msg_cb'], {
      id: 'msg_cb',
      type: 'runtime.pod_oom_killed',
      category: 'delivery',
      priority: 'critical',
      projectId: 'prj_1',
      resourceType: 'deployment_target',
      resourceId: 'dt_prod',
      deepLink: '/projects/prj_1/apps/app_1?tab=deployments',
      params: {
        applicationName: 'order-service',
        targetName: 'prod',
        aiCircuitBreakerTripped: true,
        aiRootCauseSummary: '连续两次扩容后 **JVM** 堆外内存仍溢出触发熔断',
        aiSuggestions: ['限制 DirectMemory 参数', '排查 native 内存泄漏'],
      },
      actionRequestId: 'req_cb',
      actionRequest: {
        id: 'req_cb',
        type: 'runtime.self_heal',
        status: 'failed',
        rowVersion: 2,
        allowedDecisions: [],
        proposal: {
          applicationId: 'app_1',
          deploymentTargetId: 'dt_prod',
          toolName: 'delivery_update_target_runtime',
          expectedSummary: '调整自动扩缩容上限',
          arguments: {
            project: 'core',
            application: 'order-service',
            target: 'prod',
            autoScaling: { enabled: true, minReplicas: 2, maxReplicas: 6, memoryPercent: 75 },
            secretKey: 'DO_NOT_INCLUDE',
          },
        },
      },
      createdAt: recentIso(),
    })
    queryClient.setQueryData(['inbox', 'list', 'all', 1, 20], {
      items: [
        {
          id: 'msg_pending_sh',
          type: 'runtime.pod_crash_loop',
          category: 'action',
          priority: 'high',
          projectId: 'prj_1',
          resourceType: 'deployment_target',
          resourceId: 'dt_api',
          params: {
            applicationName: 'auth-api',
            aiRootCauseSummary: '启动命令缺少配置文件路径导致退出码 2',
            aiSuggestions: ['回滚到上一稳定版本'],
          },
          actionRequestId: 'req_sh_1',
          actionRequest: {
            id: 'req_sh_1',
            type: 'runtime.self_heal',
            status: 'pending',
            rowVersion: 1,
            expiresAt: futureIso(),
            allowedDecisions: ['accept', 'reject'],
            proposal: {
              applicationId: 'app_2',
              deploymentTargetId: 'dt_api',
              toolName: 'delivery_rollback_target',
              expectedSummary: '回滚至稳定发布版本',
              arguments: { target: 'prod', toReleaseId: 'rel_prev' },
            },
          },
          createdAt: recentIso(),
        },
        {
          id: 'msg_completed_by_peer',
          type: 'runtime.pod_crash_loop',
          category: 'action',
          priority: 'high',
          params: { applicationName: 'already-fixed' },
          actionRequestId: 'req_done',
          actionRequest: {
            id: 'req_done',
            type: 'runtime.self_heal',
            status: 'completed',
            rowVersion: 2,
            allowedDecisions: [],
          },
          createdAt: recentIso(),
        },
        {
          id: 'msg_billing_transfer',
          type: 'project.billing_owner_transfer_completed',
          category: 'billing',
          priority: 'high',
          params: { projectName: 'core' },
          actionRequestId: '',
          createdAt: recentIso(),
        },
        {
          id: 'msg_expired',
          type: 'runtime.pod_crash_loop',
          category: 'action',
          priority: 'normal',
          readAt: recentIso(),
          params: {},
          actionRequestId: 'req_expired',
          actionRequest: {
            id: 'req_expired',
            type: 'runtime.self_heal',
            status: 'pending',
            rowVersion: 1,
            expiresAt: '2020-01-01T00:00:00Z',
            allowedDecisions: ['accept', 'reject'],
          },
          createdAt: '2020-01-01T00:00:00Z',
        },
      ],
    })

    for (const language of supportedLanguages) {
      await i18next.changeLanguage(language)
      await loadTranslationBundles(['aiAssistant'])
      const insights = extractAIPageErrorInsights(queryClient, {
        pathname: '/inbox',
        search: '?message=msg_cb',
        hash: '',
      }, i18next.t)
      expect(insights).toHaveLength(2)
      const parsed = parseAIOptionActions(insights)
      expect(parsed).toHaveLength(2)
      expect(parsed.map(item => item.id)).toEqual(['ins-inb-cb-msg_cb', 'ins-inb-sh-req_sh_1'])
      expect(parsed[0]?.label).toContain('order-service')
      if (parsed[0]?.type === 'send_message') {
        expect(parsed[0].payload.message).toContain('JVM')
        expect(parsed[0].payload.message).toContain('autoScaling.maxReplicas=6')
        expect(parsed[0].payload.message).not.toContain('DO_NOT_INCLUDE')
      }
      if (parsed[1]?.type === 'send_message') {
        expect(parsed[1].payload.message).toContain('toReleaseId=rel_prev')
      }
    }
  })

  it('surfaces selected abnormal event with diagnosis and aggregates remaining error events on /events', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['project-ai-diagnoses', 'prj_1', 1, 10, 'all', 'all'], {
      items: [
        {
          id: 'pdiag_bld',
          projectId: 'prj_1',
          applicationId: 'app_1',
          applicationName: 'web',
          deploymentTargetId: 'dt_1',
          deploymentTargetName: 'prod',
          category: 'delivery',
          subjectType: 'build_run',
          subjectId: 'br_77',
          status: 'succeeded',
          triggerCode: 'job_failed',
          rootCauseSummary: 'TypeScript 编译存在未定义类型引用',
          confidence: 'high',
          suggestions: ['修复类型导入后重新触发构建'],
          deepLink: '',
          createdAt: recentIso(),
        },
      ],
    })
    queryClient.setQueryData(['platform-event', 'evt_selected'], {
      id: 'evt_selected',
      type: 'build.failed',
      category: 'build',
      severity: 'error',
      status: 'failed',
      projectId: 'prj_1',
      applicationId: 'app_1',
      deploymentTargetId: 'dt_1',
      resourceType: 'build_run',
      resourceId: 'br_77',
    })
    queryClient.setQueryData(['platform-events', 1, 20], {
      items: [
        {
          id: 'evt_selected',
          type: 'build.failed',
          severity: 'error',
          status: 'failed',
          projectId: 'prj_1',
          resourceId: 'br_77',
        },
        {
          id: 'evt_other_1',
          type: 'certificate.failed',
          severity: 'error',
          status: 'failed',
          projectId: 'prj_1',
          applicationId: 'app_1',
          resourceId: 'gw_1',
        },
        {
          id: 'evt_other_2',
          type: 'gateway.apply_failed',
          severity: 'error',
          status: 'failed',
          projectId: 'prj_1',
          applicationId: 'app_1',
          resourceId: 'gw_2',
        },
      ],
    })

    const insights = extractAIPageErrorInsights(queryClient, {
      pathname: '/events',
      search: '?eventId=evt_selected',
      hash: '',
    }, i18next.t)
    expect(insights).toHaveLength(2)
    expect(insights[0]?.id).toBe('ins-evt-sel-evt_selected')
    expect(insights[0]?.description).toContain('TypeScript')
    expect(insights[1]?.id).toBe('ins-evt-list-evt_other_1')
    expect(insights[1]?.label).toContain('2')

    // Fallback to selectedEvent.detail.aiDiagnosis when project-ai-diagnoses is not in cache
    const directEventClient = new QueryClient()
    directEventClient.setQueryData(['platform-event', 'evt_rt'], {
      id: 'evt_rt',
      type: 'runtime.pod_oom_killed',
      category: 'runtime',
      severity: 'error',
      status: 'failed',
      projectId: 'prj_2',
      applicationId: 'app_2',
      deploymentTargetId: 'dt_2',
      resourceType: 'deployment_target',
      resourceId: 'dt_2',
      occurredAt: recentIso(),
      detail: {
        aiDiagnosis: {
          rootCauseSummary: 'Node.js Worker 内存溢出超过 512Mi',
          suggestions: ['提升 memoryRequest 至 1Gi'],
          proposedActionSummary: '扩容部署目标内存上限',
        },
      },
    })
    const snapshotInsights = extractAIPageErrorInsights(directEventClient, {
      pathname: '/events',
      search: '?eventId=evt_rt',
      hash: '',
    }, i18next.t)
    expect(snapshotInsights).toHaveLength(1)
    expect(snapshotInsights[0]?.description).toContain('Node.js Worker')
    if (snapshotInsights[0]?.type === 'send_message') {
      expect(snapshotInsights[0].payload.message).toContain('512Mi')
      expect(snapshotInsights[0].payload.message).toContain('扩容部署目标内存上限')
    }
  })
})

describe('tier 3 AI page error insights (clusters, repos, registries, billing, notifications, ops, auth)', () => {
  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
    await loadTranslationBundles(['aiAssistant'])
  })

  it('extracts cluster connectivity, pressure, and active resource-tab anomalies on /clusters', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['runtime-clusters', 'page', 1, 10, 'all'], {
      items: [
        { id: 'clu_1', name: 'prod-ap-east', status: 'active', deleteStatus: 'active' },
        { id: 'clu_2', name: 'staging-k8s', status: 'active', deleteStatus: 'active' },
      ],
    })
    queryClient.setQueryData(['runtime-cluster-pressure', '', ['clu_1', 'clu_2']], [
      { clusterId: 'clu_1', status: 'unavailable', pressureLevel: 'unavailable', observationCode: 'cluster.unreachable', observedAt: '2026-11-30T01:00:00Z' },
      { clusterId: 'clu_2', status: 'ready', pressureLevel: 'full', pressureScore: 94, observedAt: '2026-11-30T01:00:00Z' },
    ])
    // Inactive resource query (0 observers) must NOT leak onto main clusters tab
    queryClient.setQueryData(['runtime-cluster-resources', 'clu_2', 'workloads', 1, 10, 'all'], {
      items: [
        { id: 'res_1', kind: 'Deployment', name: 'payment-api', namespace: 'prj-core', status: 'Ready', children: [{ id: 'pod_1', kind: 'Pod', name: 'payment-api-xyz', namespace: 'prj-core', status: 'CrashLoopBackOff' }] },
      ],
    })

    const clusterTabInsights = extractAIPageErrorInsights(queryClient, {
      pathname: '/clusters',
      search: '',
      hash: '',
    }, i18next.t)
    expect(clusterTabInsights.map(item => item.id)).toEqual(['ins-clu-unav-clu_1', 'ins-clu-load-clu_2'])
  })

  it('extracts repositories, registries, and billing anomalies without false positives on optional uninstalled probe or platform_total', () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['git-accounts', 1, 10, 'related'], {
      items: [{ id: 'gita_1', username: 'octocat', scope: 'user', accessTokenSet: true, status: 'unavailable', observationCode: 'git.token_expired' }],
    })
    expect(extractAIPageErrorInsights(queryClient, { pathname: '/code-repositories', search: '', hash: '' }, i18next.t)[0]?.id).toBe('ins-git-acc-gita_1')

    queryClient.setQueryData(['registry-credentials', 'all', 1, 10, 'all'], {
      items: [{ id: 'rc_1', registryId: 'reg_1', name: 'harbor-push', usage: 'push-pull', passwordSet: false, tokenSet: false }],
    })
    queryClient.setQueryData(['registries', 1, 10, 'all'], { items: [], total: 0 })
    expect(extractAIPageErrorInsights(queryClient, { pathname: '/registries', search: '', hash: '' }, i18next.t, { isPlatformAdmin: true }).map(item => item.id)).toEqual([
      'ins-reg-cred-rc_1',
      'ins-reg-empty',
    ])
    expect(extractAIPageErrorInsights(queryClient, { pathname: '/registries', search: '', hash: '' }, i18next.t, { isPlatformAdmin: false }).map(item => item.id)).toEqual([
      'ins-reg-cred-rc_1',
    ])

    // Billing: platform_total and uninstalled probe must NOT trigger false alarms
    const cleanBillingClient = new QueryClient()
    cleanBillingClient.setQueryData(['billing', 'summary', 'account'], {
      balanceScope: 'platform_total',
      balanceStatus: 'low',
    })
    cleanBillingClient.setQueryData(['billing', 'gateway-traffic-status'], {
      installed: false,
      available: false,
      status: 'not-configured',
    })
    expect(extractAIPageErrorInsights(cleanBillingClient, { pathname: '/billing', search: '', hash: '' }, i18next.t)).toHaveLength(0)

    const alertBillingClient = new QueryClient()
    alertBillingClient.setQueryData(['billing', 'summary', 'account'], {
      balanceScope: 'account',
      balanceStatus: 'insufficient',
    })
    alertBillingClient.setQueryData(['billing', 'gateway-traffic-status'], {
      installed: true,
      available: false,
      status: 'unavailable',
      observationCode: 'gateway_probe.stale',
    })
    expect(extractAIPageErrorInsights(alertBillingClient, { pathname: '/billing', search: '', hash: '' }, i18next.t).map(item => item.id)).toEqual([
      'ins-bill-insuf',
      'ins-bill-probe',
    ])
  })

  it('extracts notifications, operations, and auth-provider insights without leaking sensitive fields and validates all 5 locales', async () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData(['my-notification-channels', 1], {
      items: [{
        id: 'mch_1',
        name: '飞书值班群',
        adapterKind: 'webhook',
        enabled: true,
        config: { webhookUrl: 'https://open.feishu.cn/secret-hook-token' },
        lastDeliveryStatus: 'failed',
        lastDeliveryError: 'POST https://open.feishu.cn/secret-hook-token 401',
      }],
    })
    queryClient.setQueryData(['my-notification-deliveries', 1], {
      items: [{
        id: 'dlv_1',
        eventType: 'release.failed',
        channelId: 'mch_1',
        channelName: '飞书值班群',
        status: 'failed',
        attemptCount: 3,
        errorMessage: 'secret-hook-token',
        requestSnapshot: 'Authorization: Bearer top-secret',
      }],
    })
    queryClient.setQueryData(['agent-observability', '24h'], {
      observationCode: 'ai.observability.partial',
      sourceStatus: { prometheus: 'ready', loki: 'unavailable', tempo: 'unavailable' },
    })
    queryClient.setQueryData(['agent-observability-turns', '24h', 1, 20, ''], {
      items: [{
        id: 'turn_fail_1',
        conversationId: 'conv_9',
        runId: 'run_9',
        traceId: 'trace_9',
        status: 'failed',
        userMessage: 'PRIVATE_USER_PROMPT_DO_NOT_LEAK',
        assistantMessage: 'PRIVATE_ASSISTANT_TEXT',
      }],
    })
    queryClient.setQueryData(['agent-observability-tools', '24h', 1, 20, ''], {
      items: [{
        operationId: 'delivery_deploy_target',
        totalCalls: 10,
        succeededCalls: 5,
        failedCalls: 5,
        otherCalls: 0,
        successRate: 50,
      }],
    })
    queryClient.setQueryData(['auth-admission-policy'], {
      allowLocalLogin: false,
      allowOidcLogin: true,
    })
    queryClient.setQueryData(['auth-providers', 'admin'], [
      { id: 'ap_1', name: 'Okta SSO', enabled: false, clientSecretSet: false },
    ])
    queryClient.setQueryData(['auth-oidc-callback-config'], {
      configured: false,
      callbackUrl: '',
      publicBaseUrl: '',
    })

    // Non-admin must receive 0 insights on admin-only routes
    expect(extractAIPageErrorInsights(queryClient, { pathname: '/settings/operations', search: '', hash: '' }, i18next.t, { isPlatformAdmin: false })).toHaveLength(0)
    expect(extractAIPageErrorInsights(queryClient, { pathname: '/settings/auth-providers', search: '', hash: '' }, i18next.t, { isPlatformAdmin: false })).toHaveLength(0)

    for (const language of supportedLanguages) {
      await i18next.changeLanguage(language)
      await loadTranslationBundles(['aiAssistant'])

      const accountNotifInsights = parseAIOptionActions(extractAIPageErrorInsights(queryClient, {
        pathname: '/settings/account',
        search: '',
        hash: '#tab=notifications',
      }, i18next.t))
      expect(accountNotifInsights).toHaveLength(2)
      for (const action of accountNotifInsights) {
        if (action.type === 'send_message') {
          expect(action.payload.message).not.toContain('secret-hook-token')
          expect(action.payload.message).not.toContain('top-secret')
        }
      }

      const opsInsights = parseAIOptionActions(extractAIPageErrorInsights(queryClient, {
        pathname: '/settings/operations',
        search: '',
        hash: '',
      }, i18next.t, { isPlatformAdmin: true }))
      expect(opsInsights).toHaveLength(3)
      for (const action of opsInsights) {
        expect(action.label).not.toMatch(/^aiAssistant\./)
        if (action.type === 'send_message') {
          expect(action.payload.message).not.toContain('PRIVATE_USER_PROMPT_DO_NOT_LEAK')
        }
      }

      const oidcInsights = parseAIOptionActions(extractAIPageErrorInsights(queryClient, {
        pathname: '/settings/auth-providers',
        search: '',
        hash: '',
      }, i18next.t, { isPlatformAdmin: true }))
      expect(oidcInsights.map(item => item.id)).toEqual(['ins-oidc-lockout', 'ins-oidc-cb'])
    }
  })

  it('guards against Tier 3 false positives, disabled observers, replaceState tabs, and query key collisions', () => {
    // 1. Billing: ready gateway probe waiting for traffic report must NOT fire; userId filter is preserved
    const billingClient = new QueryClient()
    billingClient.setQueryData(['billing', 'gateway-traffic-status'], {
      installed: true,
      status: 'ready',
      available: false,
      observationCode: 'billing.gateway_traffic_waiting_report',
    })
    expect(extractAIPageErrorInsights(billingClient, { pathname: '/billing', search: '', hash: '' }, i18next.t)).toHaveLength(0)

    billingClient.setQueryData(['billing', 'summary', 'account', '2026-11', 'usr_alice', true, 'Asia/Shanghai'], {
      balanceScope: 'account',
      balanceStatus: 'insufficient',
    })
    const aliceInsights = extractAIPageErrorInsights(billingClient, { pathname: '/billing', search: '', hash: '' }, i18next.t)
    expect(aliceInsights[0]?.id).toBe('ins-bill-insuf-usr_alice')
    if (aliceInsights[0]?.type === 'send_message') {
      expect(aliceInsights[0].payload.message).toContain('userId=usr_alice')
    }

    // 2. Auth providers: allowOidcLogin=true while ['auth-providers', 'admin'] is still loading must NOT fire lockout
    const loadingOidcClient = new QueryClient()
    loadingOidcClient.setQueryData(['auth-admission-policy'], {
      allowLocalLogin: false,
      allowOidcLogin: true,
    })
    expect(extractAIPageErrorInsights(loadingOidcClient, {
      pathname: '/settings/auth-providers',
      search: '',
      hash: '',
    }, i18next.t, { isPlatformAdmin: true })).toHaveLength(0)

    // 3. Clusters: disabled observer (enabled: false) on resource tab must NOT leak; partial pressure subset merges cleanly
    const clusterClient = new QueryClient()
    clusterClient.setQueryData(['runtime-clusters', 'page', 1, 10, 'all'], {
      items: [
        { id: 'clu_1', name: 'prod-1', status: 'not-configured', observationCode: 'runtime_cluster.kubeconfig_not_configured', networkPolicyProbeCode: 'stale.cni_code' },
        { id: 'clu_2', name: 'prod-2', status: 'active' },
      ],
    })
    clusterClient.setQueryData(['runtime-cluster-pressure', '', ['clu_1', 'clu_2']], [
      { clusterId: 'clu_1', status: 'unavailable', pressureLevel: 'unavailable', observationCode: 'runtime_cluster.invalid_kubeconfig', observedAt: '2026-11-30T01:00:00Z' },
      { clusterId: 'clu_2', status: 'ready', pressureLevel: 'heavy', observedAt: '2026-11-30T01:00:00Z' },
    ])
    // Fresher partial project subset must not drop clu_1
    clusterClient.setQueryData(['runtime-cluster-pressure', 'prj_1', ['clu_2']], [
      { clusterId: 'clu_2', status: 'ready', pressureLevel: 'heavy', observedAt: '2026-11-30T01:05:00Z' },
    ])
    clusterClient.setQueryData(['runtime-cluster-resources', 'clu_2', 'namespaces', 1, 10, 'all'], {
      items: [{ id: 'ns_1', kind: 'Namespace', name: 'broken-ns', namespace: 'default', status: 'Failed' }],
    })
    const disabledObserver = new QueryObserver(clusterClient, {
      queryKey: ['runtime-cluster-resources', 'clu_2', 'namespaces', 1, 10, 'all'],
      queryFn: async () => ({ items: [] }),
      enabled: false,
    })
    const unsubscribeDisabled = disabledObserver.subscribe(() => {})
    const clusterResults = extractAIPageErrorInsights(clusterClient, { pathname: '/clusters', search: '', hash: '' }, i18next.t)
    expect(clusterResults.map(item => item.id)).toEqual(['ins-clu-unav-clu_1', 'ins-clu-load-clu_2'])
    if (clusterResults[0]?.type === 'send_message') {
      expect(clusterResults[0].payload.message).toContain('runtime_cluster.invalid_kubeconfig')
      expect(clusterResults[0].payload.message).not.toContain('stale.cni_code')
    }
    unsubscribeDisabled()

    // 4. Account settings: active notification observer works with empty React Router hash; replaceState to #tab=profile suppresses it
    const accountClient = new QueryClient()
    accountClient.setQueryData(['my-notification-channels', 1], {
      items: [{ id: 'mch_9', name: '告警机器人', adapterKind: 'webhook', enabled: true, lastDeliveryStatus: 'failed' }],
    })
    const activeAcctObserver = new QueryObserver(accountClient, {
      queryKey: ['my-notification-channels', 1],
      queryFn: async () => ({ items: [] }),
      enabled: true,
    })
    const unsubscribeAcct = activeAcctObserver.subscribe(() => {})
    expect(extractAIPageErrorInsights(accountClient, { pathname: '/settings/account', search: '', hash: '' }, i18next.t)).toHaveLength(1)
    unsubscribeAcct()

    const prevHref = window.location.href
    window.history.replaceState(null, '', '/settings/account#tab=profile')
    expect(extractAIPageErrorInsights(accountClient, { pathname: '/settings/account', search: '', hash: '#tab=notifications' }, i18next.t)).toHaveLength(0)
    window.history.replaceState(null, '', prevHref)

    // 5. Notifications, Operations & Registries collisions
    const collisionClient = new QueryClient()
    collisionClient.setQueryData(['scoped-notification-channels', 'bindable', 'prj_1'], {
      items: [{ id: 'sch_bindable', name: 'Bindable Hook', adapterKind: 'webhook', enabled: true, lastDeliveryStatus: 'failed' }],
    })
    expect(extractAIPageErrorInsights(collisionClient, { pathname: '/notification-channels', search: '', hash: '' }, i18next.t)).toHaveLength(0)

    collisionClient.setQueryData(['notifications', 'channels', 1, ''], {
      items: [{ id: 'nch_ok', name: 'Slack Ops', adapterKind: 'webhook', enabled: true, lastDeliveryStatus: 'succeeded' }],
    })
    collisionClient.setQueryData(['notifications', 'deliveries', 1, '', ''], {
      items: [
        { id: 'dlv_new', eventType: 'release.succeeded', channelId: 'nch_ok', channelName: 'Slack Ops', status: 'succeeded', attemptCount: 1 },
        { id: 'dlv_old_fail', eventType: 'release.failed', channelId: 'nch_ok', channelName: 'Slack Ops', status: 'failed', attemptCount: 2 },
      ],
    })
    expect(extractAIPageErrorInsights(collisionClient, { pathname: '/settings/notifications', search: '', hash: '' }, i18next.t)).toHaveLength(0)

    collisionClient.setQueryData(['agent-observability', '1h'], {
      range: '1h',
      sourceStatus: { prometheus: 'ready', loki: 'ready', tempo: 'ready' },
    })
    collisionClient.setQueryData(['agent-observability-tools', '7d', 1, 20, ''], {
      items: [{ operationId: 'delivery_deploy_target', totalCalls: 5, succeededCalls: 1, failedCalls: 4, otherCalls: 0, successRate: 20 }],
    })
    expect(extractAIPageErrorInsights(collisionClient, { pathname: '/settings/operations', search: '', hash: '' }, i18next.t, { isPlatformAdmin: true })).toHaveLength(0)

    collisionClient.setQueryData(['registries', 1, 10, 'related'], { items: [], total: 0 })
    expect(extractAIPageErrorInsights(collisionClient, { pathname: '/registries', search: '', hash: '' }, i18next.t, { isPlatformAdmin: true })).toHaveLength(0)

    collisionClient.setQueryData(['registries', 1, 10, 'all'], {
      items: [{ id: 'reg_bad', name: 'Harbor Prod', provider: 'harbor', status: 'unavailable', observationCode: 'registry.upstream_unavailable' }],
      total: 1,
    })
    expect(extractAIPageErrorInsights(collisionClient, { pathname: '/registries', search: '', hash: '' }, i18next.t, { isPlatformAdmin: true })[0]?.id).toBe('ins-reg-unav-reg_bad')
  })
})
