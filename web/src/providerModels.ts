import { ref } from 'vue'
import { api } from './api'
import type { ProviderDetail } from './types'

// 分组弹窗里按服务商浏览模型时，要知道某个服务商实际提供哪些模型。
// 这取决于 provider_model 映射，只有服务商详情接口返回（列表接口只给数量），所以点到哪个服务商才拉哪个。
// 结果按服务商 ID 缓存：同一个弹窗里来回切不会重复请求；响应先后顺序也不影响结果，
// 因为每个键写进去的值都只由它自己那次请求决定，不像整表加载那样会互相覆盖。
export function useProviderModels() {
  const modelIDs = ref(new Map<string, string[]>())
  const loading = ref(new Set<string>())
  const failed = ref(new Set<string>())

  function clear() {
    modelIDs.value = new Map()
    loading.value = new Set()
    failed.value = new Set()
  }

  async function load(providerID: string) {
    if (modelIDs.value.has(providerID) || loading.value.has(providerID)) return
    loading.value.add(providerID)
    failed.value.delete(providerID)
    try {
      const detail = await api<ProviderDetail>(`/providers/${encodeURIComponent(providerID)}`)
      modelIDs.value.set(
        providerID,
        detail.mappings.map((mapping) => mapping.modelId),
      )
    } catch {
      failed.value.add(providerID)
    } finally {
      loading.value.delete(providerID)
    }
  }

  return { modelIDs, loading, failed, clear, load }
}
