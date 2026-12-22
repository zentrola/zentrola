import { onScopeDispose } from 'vue'
import { api } from './api'
import { useAction } from './composables'
import { i18n, t } from './i18n'
import { showErrorToast, showSuccessToast, showWarningToast } from './toast'
import type { ProviderNetworkScope, ProxyTestResult } from './types'

export const defaultProxyTestURL = 'https://www.google.com'

export type ProxyTestTarget = { targetUrl: string; networkScope: ProviderNetworkScope }

export type ProxyTestInput = ProxyTestTarget & {
  providerId: string
  proxyUrl: string
  proxyHeaders: Array<{ key: string; value: string }>
}

function showResult(host: string, result: ProxyTestResult) {
  const params = { host, status: result.httpStatus ?? '-', latency: result.latencyMs }
  if (!result.ok) {
    const key = `errors.${result.code}`
    const text = t(i18n.global.te(key) ? key : 'errors.UNKNOWN')
    showErrorToast(
      result.httpStatus ? t('providers.proxyTestFailedStatus', { ...params, text }) : text,
    )
  } else if (result.httpStatus === 403) {
    // 403 说明代理可连通，但网站可能按出口地区或 IP 拒绝访问，不能直接当作可用。
    showWarningToast(t('providers.proxyTestForbidden', params))
  } else showSuccessToast(t('providers.proxyTestPassed', params))
}

// 用表单中尚未保存的代理配置访问指定网址；测试期间关闭弹出层后，迟到的结果不再提示。
export function useProviderProxyTest() {
  const { busy: testing, run } = useAction()
  let version = 0

  function invalidate() {
    version++
  }
  onScopeDispose(invalidate)

  function test(input: ProxyTestInput) {
    const current = version
    void run(async () => {
      try {
        const result = await api<ProxyTestResult>('/providers/test-proxy', 'POST', input)
        if (current === version) showResult(new URL(input.targetUrl).host, result)
      } catch (error) {
        if (current === version) throw error
      }
    })
  }

  return { testing, invalidate, test }
}
