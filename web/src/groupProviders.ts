import { computed, ref } from 'vue'
import { all } from './api'

// 分组授权时展示的服务商摘要，与服务端 mgmt.ProviderSummary 一致；
// modelCount 只有服务商列表接口返回，分组已授权列表里没有，所以可缺省。
export interface GroupProvider {
  id: string
  code: string
  name: string
  status: 'ACTIVE' | 'DISABLED'
  modelCount?: number
}

// 分组停用时不能新增授权，只能保留或撤销已有的。目录里已经没有停用的服务商，不必再按状态过滤。
export function selectableProviderIDs(
  providers: GroupProvider[],
  granted: Set<string>,
  groupActive: boolean,
): string[] {
  return providers
    .filter((provider) => granted.has(provider.id) || groupActive)
    .map((provider) => provider.id)
}

// 新建与编辑分组时的服务商选择：catalog 只放启用的服务商，granted 为分组当前的授权。
// 服务商授权决定分组能走哪些上游，和模型授权一样是必填项：目录加载失败时 ready 为 false，页面禁止保存，
// 不能像知识库那样省略字段让服务端保留原值——那样用户以为改了却没改。
export function useGroupProviders() {
  const catalog = ref<GroupProvider[]>([])
  const granted = ref<GroupProvider[]>([])
  const selectedIDs = ref<string[]>([])
  const ready = ref(false)
  const failed = ref(false)
  const grantedIDs = computed(() => new Set(granted.value.map((provider) => provider.id)))

  function clear() {
    catalog.value = []
    granted.value = []
    selectedIDs.value = []
    ready.value = false
    failed.value = false
  }

  // 请求代数：同一个 composable 被创建弹窗与编辑弹窗共用，先发出的请求后返回时必须丢弃。
  // 否则它会覆盖后一次加载的结果，编辑弹窗显示成“一个都没授权”，用户随手勾一个保存，
  // providerIds 只带这一个，该分组其余服务商授权全被撤销。
  let generation = 0

  async function load(groupID?: string) {
    clear()
    const sequence = ++generation
    try {
      const [providers, current] = await Promise.all([
        all<GroupProvider>('/providers'),
        groupID
          ? all<GroupProvider>(`/groups/${encodeURIComponent(groupID)}/providers`)
          : Promise.resolve([]),
      ])
      if (sequence !== generation) return
      // 停用的服务商路由不到，界面上一律不展示；它们已有的授权也不再带进 selectedIDs，
      // 保存时服务端会把这些授权一并撤销，省得分组里长期挂着一串走不通的服务商。
      const routable = providers.filter((provider) => provider.status !== 'DISABLED')
      const routableIDs = new Set(routable.map((provider) => provider.id))
      catalog.value = routable
      granted.value = current
      selectedIDs.value = current
        .filter((provider) => routableIDs.has(provider.id))
        .map((provider) => provider.id)
      ready.value = true
    } catch {
      if (sequence !== generation) return
      failed.value = true
    }
  }

  return { catalog, granted, grantedIDs, selectedIDs, ready, failed, clear, load }
}
