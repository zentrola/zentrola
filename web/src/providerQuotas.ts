import { onUnmounted, reactive } from 'vue'
import { api, errorText } from './api'
import { codeText, i18n, t } from './i18n'
import { showErrorToast, showSuccessToast } from './toast'
import type {
  ConnectionResult,
  Provider,
  QuotaRefreshResult,
  RateLimitResetCredits,
  ResetCreditConsumeResult,
  Resource,
  ResourceQuota,
} from './types'

const defaultQuotaWindows = ['codex.primary', 'codex.secondary', 'five_hour', 'seven_day']

export function displayableQuota(quota: ResourceQuota) {
  return (
    quota.remainingValue !== null ||
    quota.usedPercent !== null ||
    quota.limitValue !== null ||
    quota.usedValue !== null
  )
}

export function quotaWindowLabel(quota: ResourceQuota) {
  const seconds = quota.windowDurationSeconds
  let window = ''
  if (seconds && seconds % 86400 === 0)
    window = t('resources.quotaWindowDays', { value: seconds / 86400 })
  else if (seconds && seconds % 3600 === 0)
    window = t('resources.quotaWindowHours', { value: seconds / 3600 })
  else if (seconds && seconds % 60 === 0)
    window = t('resources.quotaWindowMinutes', { value: seconds / 60 })
  const name = quota.name?.trim() || (defaultQuotaWindows.includes(quota.code) ? '' : quota.code)
  return [name, window].filter(Boolean).join(' · ') || quota.code
}

export function quotaRemainingLabel(quota: ResourceQuota) {
  if (quota.remainingValue !== null) {
    return t('resources.quotaRemainingValue', {
      value: quota.remainingValue,
      unit: quota.unit ? ` ${quota.unit}` : '',
    })
  }
  if (quota.usedPercent !== null) {
    const value = new Intl.NumberFormat(i18n.global.locale.value, {
      maximumFractionDigits: 1,
    }).format(Math.max(0, 100 - quota.usedPercent))
    return t('resources.quotaRemainingPercent', { value })
  }
  if (quota.limitValue !== null && quota.usedValue !== null) {
    return t('resources.quotaUsageValue', {
      used: quota.usedValue,
      limit: quota.limitValue,
      unit: quota.unit ? ` ${quota.unit}` : '',
    })
  }
  return t('resources.quotaAmountUnknown')
}

export function errorCodeText(code: string) {
  return codeText('errors', code, t('errors.UNKNOWN'))
}

// 连接测试结果转文案：失败时按错误码展示，Codex App Server 不可用时提示可执行文件配置项。
export function connectionResultMessage(
  result: ConnectionResult,
  resource?: Resource,
  activation = false,
) {
  if (result.ok) {
    if (activation) return t('providers.activationPassed')
    return t(
      resource?.authType === 'SUBSCRIPTION' && resource.authAdapter !== 'ANTHROPIC_CLAUDE_CODE'
        ? 'resources.subscriptionTestPassed'
        : 'resources.testPassed',
    )
  }
  if (result.code === 'CODEX_APP_SERVER_UNAVAILABLE') {
    return t('errors.CODEX_APP_SERVER_UNAVAILABLE', { executable: 'CODEX_EXECUTABLE' })
  }
  return errorCodeText(result.code)
}

export type QuotaError = {
  message: string
  source: 'load' | 'refresh'
  retryable: boolean
}

// 只有上游临时故障或并发冲突适合直接重试；凭据失效等错误应引导用户修复凭据。
const retryableQuotaErrorCodes = new Set([
  'PROXY_SERVER_UNAVAILABLE',
  'RESOURCE_CHANGED',
  'SUBSCRIPTION_CHECK_BUSY',
  'SUBSCRIPTION_UNAVAILABLE',
  'UPSTREAM_INVALID_RESPONSE',
  'UPSTREAM_QUOTA_UNAVAILABLE',
  'UPSTREAM_RATE_LIMITED',
  'UPSTREAM_TIMEOUT',
  'UPSTREAM_UNAVAILABLE',
])

// 凭据弹窗中的订阅额度、额度重置卡与刷新状态。
export function useCredentialQuotas(options: {
  loadResources: () => Promise<void>
  resourcesFor: (provider: Provider) => Resource[]
}) {
  const quotas = reactive<Record<string, ResourceQuota[]>>({})
  const resetCredits = reactive<Record<string, RateLimitResetCredits>>({})
  const refreshing = reactive<Record<string, boolean>>({})
  const quotaErrors = reactive<Record<string, QuotaError>>({})
  const consuming = reactive<Record<string, boolean>>({})
  const idempotencyKeys: Record<string, string> = {}
  // 凭据弹窗会话号：关闭或切换服务商后递增，进行中的缓存额度读取据此丢弃旧结果。
  let session = 0

  function displayableQuotas(resourceID: string) {
    return (quotas[resourceID] || []).filter(displayableQuota)
  }

  // 手动刷新订阅额度：Codex 只读查询，Claude 由后端发送一次最小推理请求；不改变运行状态。
  async function refreshQuota(resource: Resource) {
    if (refreshing[resource.id]) return
    refreshing[resource.id] = true
    delete quotaErrors[resource.id]
    try {
      const result = await api<QuotaRefreshResult>(
        `/resources/${resource.id}/refresh-quota`,
        'POST',
      )
      if (result.quotas) quotas[resource.id] = result.quotas
      if (!result.ok) {
        quotaErrors[resource.id] = {
          message: connectionResultMessage(
            { ok: false, code: result.code, latencyMs: result.latencyMs },
            resource,
          ),
          source: 'refresh',
          retryable: retryableQuotaErrorCodes.has(result.code),
        }
        return
      }
      if (result.resetCredits) resetCredits[resource.id] = result.resetCredits
      else delete resetCredits[resource.id]
      await options.loadResources()
      showSuccessToast(t('resources.quotaRefreshed'))
    } catch (error) {
      quotaErrors[resource.id] = {
        message: errorText(error),
        source: 'refresh',
        retryable: true,
      }
    } finally {
      delete refreshing[resource.id]
    }
  }

  async function consumeResetCredit(resource: Resource) {
    if (consuming[resource.id]) return
    consuming[resource.id] = true
    try {
      const idempotencyKey =
        idempotencyKeys[resource.id] || (idempotencyKeys[resource.id] = crypto.randomUUID())
      const creditID = resetCredits[resource.id]?.credits.find(
        (credit) => credit.status === 'available',
      )?.id
      const result = await api<ResetCreditConsumeResult>(
        `/resources/${resource.id}/rate-limit-reset-credit/consume`,
        'POST',
        {
          idempotencyKey,
          ...(creditID ? { creditId: creditID } : {}),
        },
      )
      if (result.resetCredits) resetCredits[resource.id] = result.resetCredits
      quotas[resource.id] = await api<ResourceQuota[]>(`/resources/${resource.id}/quotas`)
      await options.loadResources()
      if (result.outcome === 'reset' || result.outcome === 'alreadyRedeemed') {
        showSuccessToast(t('resources.resetCreditConsumed'))
      } else {
        showErrorToast(t(`resources.resetCreditOutcomes.${result.outcome}`))
      }
      delete idempotencyKeys[resource.id]
    } catch (error) {
      showErrorToast(errorText(error))
    } finally {
      delete consuming[resource.id]
    }
  }

  // 打开凭据弹窗只读取已记录的额度，不触发上游查询。
  async function loadRecordedQuota(resource: Resource, current: number) {
    try {
      const latest = await api<ResourceQuota[]>(`/resources/${resource.id}/quotas`)
      if (current !== session) return
      quotas[resource.id] = latest
      if (quotaErrors[resource.id]?.source === 'load') delete quotaErrors[resource.id]
    } catch (error) {
      if (current !== session) return
      quotaErrors[resource.id] = {
        message: errorText(error),
        source: 'load',
        retryable: true,
      }
    }
  }

  async function loadProviderQuotas(provider: Provider, current: number) {
    await options.loadResources()
    if (current !== session) return
    const subscriptions = options
      .resourcesFor(provider)
      .filter((resource) => resource.authType === 'SUBSCRIPTION')
    await Promise.all(subscriptions.map((resource) => loadRecordedQuota(resource, current)))
  }

  function retryQuota(resource: Resource) {
    if (quotaErrors[resource.id]?.source === 'load') {
      delete quotaErrors[resource.id]
      void loadRecordedQuota(resource, session)
      return
    }
    void refreshQuota(resource)
  }

  // 打开凭据弹窗时开启新会话并读取缓存额度；关闭时结束会话，丢弃后续缓存读取结果。
  function openSession(provider: Provider) {
    const current = ++session
    for (const resource of options.resourcesFor(provider)) {
      if (resource.authType === 'SUBSCRIPTION') delete quotaErrors[resource.id]
    }
    void loadProviderQuotas(provider, current)
  }
  function closeSession() {
    session++
  }
  onUnmounted(closeSession)

  return {
    quotas,
    resetCredits,
    refreshing,
    quotaErrors,
    consuming,
    displayableQuotas,
    refreshQuota,
    retryQuota,
    consumeResetCredit,
    openSession,
    closeSession,
  }
}

export type CredentialQuotas = ReturnType<typeof useCredentialQuotas>
