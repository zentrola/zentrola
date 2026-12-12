import { computed, ref } from 'vue'
import { all } from './api'
import { knowledgeApi } from './knowledge'

// 分组授权时展示的知识库摘要，与服务端 mgmt.KnowledgeBaseSummary 一致。
export interface GroupKnowledgeBase {
  id: string
  name: string
  description: string
  status: 'READY' | 'REINDEXING' | 'DISABLED'
}

// 停用的知识库不能新增授权；已授权的可以保留或撤销。分组停用时也不能新增授权。
export function selectableKnowledgeBaseIDs(
  bases: GroupKnowledgeBase[],
  granted: Set<string>,
  groupActive: boolean,
): string[] {
  return bases
    .filter((base) => granted.has(base.id) || (groupActive && base.status !== 'DISABLED'))
    .map((base) => base.id)
}

// 新建与编辑分组时的知识库选择：catalog 为全部知识库，granted 为分组当前的授权。
// 知识库目录加载失败时 ready 为 false，保存时不提交 knowledgeBaseIds，服务端保留现有授权。
export function useGroupKnowledgeBases() {
  const catalog = ref<GroupKnowledgeBase[]>([])
  const granted = ref<GroupKnowledgeBase[]>([])
  const selectedIDs = ref<string[]>([])
  const ready = ref(false)
  const failed = ref(false)
  const grantedIDs = computed(() => new Set(granted.value.map((base) => base.id)))

  function clear() {
    catalog.value = []
    granted.value = []
    selectedIDs.value = []
    ready.value = false
    failed.value = false
  }

  // 请求代数：同一个 composable 被创建弹窗与编辑弹窗共用，先发出的请求后返回时必须丢弃。
  // 否则它会覆盖后一次加载的结果，编辑弹窗显示成“一个都没授权”，而 ready 仍为 true，
  // 用户随手保存就带上空的 knowledgeBaseIds，该分组全部知识库授权被撤销。
  let generation = 0

  // 知识库是可选授权，加载失败不阻塞分组的其他字段，由 failed 提示重试。
  async function load(groupID?: string) {
    clear()
    const sequence = ++generation
    try {
      const [bases, current] = await Promise.all([
        knowledgeApi.allBases(),
        groupID
          ? all<GroupKnowledgeBase>(`/groups/${encodeURIComponent(groupID)}/knowledge-bases`)
          : Promise.resolve([]),
      ])
      if (sequence !== generation) return
      catalog.value = bases
      granted.value = current
      selectedIDs.value = current.map((base) => base.id)
      ready.value = true
    } catch {
      if (sequence !== generation) return
      failed.value = true
    }
  }

  // 只有目录加载成功才提交知识库授权，避免把未加载的空列表当成“撤销全部”。
  function payload(): { knowledgeBaseIds?: string[] } {
    return ready.value ? { knowledgeBaseIds: selectedIDs.value } : {}
  }

  return { catalog, granted, grantedIDs, selectedIDs, ready, failed, clear, load, payload }
}
