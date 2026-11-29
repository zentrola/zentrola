import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { errorText, isAbortError } from './api'
import { knowledgeApi, type KnowledgeBase, type KnowledgeCategory } from './knowledge'

// 文章、文件、检索页共用：知识库下拉与地址栏的 kb 参数同步，切换知识库时重新加载分类树。
export function useKnowledgeBaseSelection({ excludeDisabled = false } = {}) {
  const route = useRoute()
  const router = useRouter()
  const bases = ref<KnowledgeBase[]>([])
  const loading = ref(false)
  const error = ref('')
  const selectedId = ref('')
  const categories = ref<KnowledgeCategory[]>([])
  const categoriesLoading = ref(false)
  const categoriesError = ref('')
  let controller: AbortController | null = null
  let categoryController: AbortController | null = null
  let categoryRevision = 0

  const selected = computed(() => bases.value.find((base) => base.id === selectedId.value) ?? null)

  async function loadBases() {
    controller?.abort()
    controller = new AbortController()
    loading.value = true
    error.value = ''
    try {
      const loaded = await knowledgeApi.allBases(controller.signal)
      bases.value = excludeDisabled ? loaded.filter((base) => base.status !== 'DISABLED') : loaded
      const fromQuery = typeof route.query.kb === 'string' ? route.query.kb : ''
      const keep = bases.value.some((base) => base.id === selectedId.value)
      selectedId.value = bases.value.some((base) => base.id === fromQuery)
        ? fromQuery
        : keep
          ? selectedId.value
          : (bases.value[0]?.id ?? '')
      if (excludeDisabled && !selectedId.value && route.query.kb !== undefined) {
        void router.replace({ query: { ...route.query, kb: undefined } })
      }
    } catch (e) {
      if (!isAbortError(e)) error.value = errorText(e)
    } finally {
      loading.value = false
    }
  }

  async function loadCategories() {
    categoryController?.abort()
    const revision = ++categoryRevision
    const id = selectedId.value
    if (!id) {
      categories.value = []
      categoriesLoading.value = false
      return
    }
    categoryController = new AbortController()
    categoriesLoading.value = true
    categoriesError.value = ''
    try {
      const result = await knowledgeApi.categories(id, categoryController.signal)
      if (revision === categoryRevision) categories.value = result
    } catch (e) {
      if (revision === categoryRevision && !isAbortError(e)) categoriesError.value = errorText(e)
    } finally {
      if (revision === categoryRevision) categoriesLoading.value = false
    }
  }

  watch(selectedId, (id, previous) => {
    if (id && route.query.kb !== id) void router.replace({ query: { ...route.query, kb: id } })
    if (id !== previous) {
      categories.value = []
      void loadCategories()
    }
  })

  onBeforeUnmount(() => {
    controller?.abort()
    categoryController?.abort()
  })

  return {
    bases,
    loading,
    error,
    selectedId,
    selected,
    loadBases,
    categories,
    categoriesLoading,
    categoriesError,
    loadCategories,
  }
}
