import { computed, ref } from 'vue'
import { api } from './api'
import { useAction } from './composables'
import { i18n, t } from './i18n'
import type { ProviderNetworkScope, ProxyTestResult } from './types'

export type ProxyTestInput = {
  providerId: string
  baseUrl: string
  networkScope: ProviderNetworkScope
  proxyUrl: string
  proxyHeaders: Array<{ key: string; value: string }>
}

export type ProxyTestFeedback = { tone: 'success' | 'warning' | 'error'; text: string }

function feedbackFor(host: string, result: ProxyTestResult): ProxyTestFeedback {
  const params = { host, status: result.httpStatus ?? '-', latency: result.latencyMs }
  if (!result.ok) {
    const key = `errors.${result.code}`
    const text = t(i18n.global.te(key) ? key : 'errors.UNKNOWN')
    return {
      tone: 'error',
      text: result.httpStatus ? t('providers.proxyTestFailedStatus', { ...params, text }) : text,
    }
  }
  // 403 说明代理可连通，但服务商可能按出口地区或 IP 拒绝访问，不能直接当作可用。
  return result.httpStatus === 403
    ? { tone: 'warning', text: t('providers.proxyTestForbidden', params) }
    : { tone: 'success', text: t('providers.proxyTestPassed', params) }
}

// 用表单中尚未保存的代理配置访问服务商地址；表单改动后旧结果作废，迟到的响应也不再展示。
export function useProviderProxyTest() {
  const { busy: testing, run } = useAction()
  const outcome = ref<{ host: string; result: ProxyTestResult } | null>(null)
  const feedback = computed(() =>
    outcome.value ? feedbackFor(outcome.value.host, outcome.value.result) : null,
  )
  let version = 0

  function invalidate() {
    version++
    outcome.value = null
  }

  function test(input: ProxyTestInput) {
    void run(async () => {
      invalidate()
      const current = version
      const result = await api<ProxyTestResult>('/providers/test-proxy', 'POST', input)
      if (current === version) outcome.value = { host: new URL(input.baseUrl).host, result }
    })
  }

  return { testing, feedback, invalidate, test }
}
