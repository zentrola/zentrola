import { computed, ref } from 'vue'
import { api } from './api'
import type { Model, ProviderDetail } from './types'

// 分组弹窗只加载启用服务商的映射。详情里的 models 是可供配置的目录，实际提供的模型以 mappings 为准。
export function useProviderModels() {
  const modelIDs = ref(new Map<string, string[]>())
  const loading = ref(new Set<string>())
  const failed = ref(new Set<string>())

  const offeredIDs = computed(() => {
    const ids = new Set<string>()
    for (const mappings of modelIDs.value.values()) {
      for (const id of mappings) ids.add(id)
    }
    return ids
  })

  // 从模型目录筛选，保持原有顺序，多家提供同一模型也只展示一次。
  function offeredModels(catalog: Model[]) {
    return catalog.filter((model) => model.status === 'ACTIVE' && offeredIDs.value.has(model.id))
  }

  function clear() {
    modelIDs.value = new Map()
    loading.value = new Set()
    failed.value = new Set()
  }

  async function load(providerID: string) {
    // 固定本次弹窗的容器，clear 后旧响应不能写入新弹窗，也不能提前清掉同一服务商的加载状态。
    const models = modelIDs.value
    const pending = loading.value
    const errors = failed.value
    if (models.has(providerID) || pending.has(providerID)) return
    pending.add(providerID)
    errors.delete(providerID)
    try {
      const detail = await api<ProviderDetail>(`/providers/${encodeURIComponent(providerID)}`)
      models.set(
        providerID,
        detail.status === 'ACTIVE' ? detail.mappings.map((mapping) => mapping.modelId) : [],
      )
    } catch {
      errors.add(providerID)
    } finally {
      pending.delete(providerID)
    }
  }

  return { modelIDs, loading, failed, clear, load, offeredModels }
}
