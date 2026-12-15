<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { all, errorText } from '../api'
import { useAction, useCollection, validText } from '../composables'
import { t } from '../i18n'
import {
  knowledgeApi,
  type KnowledgeBase,
  type ParsingConfig,
  type ReindexEstimate,
  type RetrievalConfig,
  type VectorConfig,
} from '../knowledge'
import {
  configForm,
  defaultMaxVectorDistance,
  knowledgeModelCompatible,
  parseMaxVectorDistance,
  vectorConfigError,
  vectorConfigPayload,
  type BaseConfigForm,
} from '../knowledgeRules'
import { showErrorToast, showSuccessToast } from '../toast'
import type { Model } from '../types'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ListSearch from '../components/ListSearch.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import KnowledgeBaseTable from '../components/knowledge/KnowledgeBaseTable.vue'
import KnowledgeBaseModal from '../components/knowledge/KnowledgeBaseModal.vue'

const keyword = ref('')
const statusFilter = ref('')
const applied = ref({ keyword: '', status: '' })
const hasFilters = computed(() => Boolean(applied.value.keyword || applied.value.status))
const {
  items,
  cursor,
  page,
  pageSize,
  total,
  loading,
  error,
  load,
  refresh,
  previous,
  retry,
  setPageSize,
} = useCollection<KnowledgeBase>(() => {
  const query = new URLSearchParams()
  if (applied.value.keyword) query.set('keyword', applied.value.keyword)
  if (applied.value.status) query.set('status', applied.value.status)
  return `/knowledge-bases?${query}`
})
const { busy, run } = useAction()

const models = ref<Model[]>([])
const rerankModels = ref<Model[]>([])
// 视觉模型：支持图片输入的对话模型，用于转写 PDF 的扫描页和乱码页。
const visionModels = ref<Model[]>([])
const modelsLoading = ref(false)
async function loadModels() {
  modelsLoading.value = true
  try {
    const list = await all<Model>('/models?status=ACTIVE')
    models.value = list.filter(
      (model) => model.status === 'ACTIVE' && knowledgeModelCompatible(model),
    )
    rerankModels.value = list.filter(
      (model) => model.status === 'ACTIVE' && model.modelType === 'RERANK',
    )
    visionModels.value = list.filter(
      (model) =>
        model.status === 'ACTIVE' &&
        model.modelType === 'CHAT' &&
        model.inputModalities.includes('IMAGE'),
    )
    // 打开新建弹窗时模型列表还没加载完：加载后再按第一个模型套用默认配置。
    if (editing.value && !editTarget.value && !config.embeddingModelId && models.value[0])
      Object.assign(config, configForm(null, models.value[0]))
  } catch (e) {
    showErrorToast(errorText(e))
  } finally {
    modelsLoading.value = false
  }
}

const editing = ref(false)
const editTarget = ref<KnowledgeBase | null>(null)
const editReview = ref<{
  estimate: ReindexEstimate
  info: { name: string; description: string }
  config: VectorConfig
  // 检索、解析设置没有变化时为 undefined，不随请求提交。
  retrieval?: RetrievalConfig
  parsing?: ParsingConfig
} | null>(null)
const info = reactive({ name: '', description: '' })
const config = reactive<BaseConfigForm>(configForm(null))
const retrieval = reactive({ modelId: '', maxVectorDistance: '' })
const parsing = reactive({ visionModelId: '' })
function openEdit(base: KnowledgeBase | null = null) {
  editTarget.value = base
  editReview.value = null
  info.name = base?.name ?? ''
  info.description = base?.description ?? ''
  Object.assign(config, configForm(base, models.value[0]))
  retrieval.modelId = base?.rerankModelId ?? ''
  retrieval.maxVectorDistance = String(base?.maxVectorDistance ?? defaultMaxVectorDistance)
  parsing.visionModelId = base?.visionModelId ?? ''
  editing.value = true
  if (!models.value.length && !modelsLoading.value) void loadModels()
}
function modelOf(form: BaseConfigForm) {
  return models.value.find((model) => model.id === form.embeddingModelId)
}
function save() {
  const name = info.name.trim()
  const description = info.description.trim()
  if (!validText(name, 128)) return showErrorToast(t('knowledge.errors.name'))
  if (!validText(description, 2000, false)) return showErrorToast(t('knowledge.errors.description'))
  const target = editTarget.value
  const rerankModelId = retrieval.modelId || null
  const rerankChanged = Boolean(target && rerankModelId !== target.rerankModelId)
  if (
    rerankModelId &&
    (!target || rerankChanged) &&
    !rerankModels.value.some((model) => model.id === rerankModelId)
  )
    return showErrorToast(t('knowledge.errors.rerankModel'))
  const visionModelId = parsing.visionModelId || null
  const visionChanged = Boolean(target && visionModelId !== target.visionModelId)
  if (
    visionModelId &&
    (!target || visionChanged) &&
    !visionModels.value.some((model) => model.id === visionModelId)
  )
    return showErrorToast(t('knowledge.errors.visionModel'))
  const changedParsing: ParsingConfig | undefined = visionChanged ? { visionModelId } : undefined
  const maxVectorDistance = parseMaxVectorDistance(retrieval.maxVectorDistance)
  if (maxVectorDistance === null) return showErrorToast(t('knowledge.errors.maxVectorDistance'))
  const nextRetrieval: RetrievalConfig = { rerankModelId, maxVectorDistance }
  const changedRetrieval =
    target && (rerankChanged || maxVectorDistance !== target.maxVectorDistance)
      ? nextRetrieval
      : undefined
  const nextConfig = vectorConfigPayload(config)
  const configChanged = Boolean(
    target &&
      (Object.keys(nextConfig) as Array<keyof VectorConfig>).some(
        (key) => nextConfig[key] !== target[key],
      ),
  )
  if (!target || configChanged) {
    const invalid = vectorConfigError(config, modelOf(config))
    if (invalid) return showErrorToast(t(invalid))
  }
  void run(async () => {
    if (target && configChanged) {
      const estimate = await knowledgeApi.estimate(target.id, nextConfig)
      if (estimate.embeddingChanged) {
        editReview.value = {
          estimate,
          info: { name, description },
          config: nextConfig,
          retrieval: changedRetrieval,
          parsing: changedParsing,
        }
        return
      }
    }
    if (target)
      await knowledgeApi.updateBase(target.id, {
        name,
        description,
        retrieval: changedRetrieval,
        parsing: changedParsing,
      })
    else
      await knowledgeApi.createBase({
        name,
        description,
        ...nextRetrieval,
        visionModelId,
        ...nextConfig,
      })
    editing.value = false
    // 新建的知识库默认没有任何分组授权，提醒管理员去分组页授权。
    showSuccessToast(t(target ? 'common.saved' : 'knowledge.base.createdGrantHint'))
    await (target ? refresh() : load())
  })
}
function confirmEdit() {
  const target = editTarget.value
  const review = editReview.value
  if (!target || !review) return
  void run(async () => {
    await knowledgeApi.reconfigure(
      target.id,
      review.config,
      review.info,
      review.retrieval,
      review.parsing,
    )
    editing.value = false
    editReview.value = null
    showSuccessToast(t('knowledge.config.started'))
    await refresh()
  })
}

const statusTarget = ref<KnowledgeBase | null>(null)
const disableTarget = ref<KnowledgeBase | null>(null)
function changeStatus(base: KnowledgeBase) {
  if (base.status !== 'DISABLED') {
    disableTarget.value = base
    return
  }
  setStatus(base, true)
}
function setStatus(base: KnowledgeBase, enabled: boolean) {
  statusTarget.value = base
  void run(async () => {
    try {
      await knowledgeApi.setBaseStatus(base.id, enabled)
      disableTarget.value = null
      await refresh()
    } finally {
      statusTarget.value = null
    }
  })
}

const deleteTarget = ref<KnowledgeBase | null>(null)
function deleteBase() {
  const target = deleteTarget.value
  if (!target) return
  void run(async () => {
    await knowledgeApi.deleteBase(target.id)
    deleteTarget.value = null
    showSuccessToast(t('knowledge.base.deleted'))
    await load()
  })
}

function search() {
  applied.value = { keyword: keyword.value.trim(), status: statusFilter.value }
  void load()
}
function resetFilters() {
  keyword.value = ''
  statusFilter.value = ''
  search()
}

// 重新处理中的知识库定时刷新进度。
const reindexing = computed(() => items.value.some((base) => base.status === 'REINDEXING'))
let poll: ReturnType<typeof setInterval> | undefined
watch(reindexing, (active) => {
  clearInterval(poll)
  poll = active
    ? setInterval(() => !busy.value && !loading.value && void refresh(), 5000)
    : undefined
})
onBeforeUnmount(() => clearInterval(poll))
onMounted(() => {
  void load()
  void loadModels()
})
</script>
<template>
  <PageHeader name="knowledgeBases" />
  <section class="panel">
    <ListSearch
      v-model="keyword"
      :label="t('knowledge.base.name')"
      :placeholder="t('knowledge.base.searchPlaceholder')"
      :maxlength="128"
      :loading="loading"
      @search="search"
      @reset="resetFilters"
    >
      <template #filters>
        <label class="kb-filter">
          <span>{{ t('common.status') }}</span>
          <select v-model="statusFilter" :aria-label="t('common.status')" :disabled="loading">
            <option value="">{{ t('common.all') }}</option>
            <option
              v-for="value in ['READY', 'REINDEXING', 'DISABLED']"
              :key="value"
              :value="value"
            >
              {{ t(`knowledge.baseStatus.${value}`) }}
            </option>
          </select>
        </label>
      </template>
      <template #actions>
        <div class="list-toolbar-actions">
          <button type="button" class="button primary" :disabled="busy" @click="openEdit()">
            <Icon name="plus" :size="18" />{{ t('knowledge.base.create') }}
          </button>
        </div>
      </template>
    </ListSearch>
    <p v-if="error" class="alert error" role="alert">
      {{ error }}<button class="text-button" @click="retry">{{ t('common.retry') }}</button>
    </p>
    <KnowledgeBaseTable
      :bases="items"
      :busy="busy"
      :loading="loading"
      :status-target-id="statusTarget?.id"
      @edit="openEdit"
      @change-status="changeStatus"
      @delete="deleteTarget = $event"
    />
    <div v-if="!items.length" class="empty-state">
      <Icon name="knowledgeBases" :size="32" />
      <p>
        {{
          t(loading ? 'common.loading' : hasFilters ? 'common.noResults' : 'knowledge.base.empty')
        }}
      </p>
    </div>
    <ListFooter
      :cursor="cursor"
      :page="page"
      :page-size="pageSize"
      :total="total"
      :loading="loading"
      @first="load()"
      @previous="previous"
      @more="load(true)"
      @page-size="setPageSize"
    />
  </section>
  <KnowledgeBaseModal
    v-if="editing"
    :edit-target="editTarget"
    :info="info"
    :config="config"
    :models="models"
    :retrieval="retrieval"
    :rerank-models="rerankModels"
    :parsing="parsing"
    :vision-models="visionModels"
    :models-loading="modelsLoading"
    :busy="busy"
    :estimate="editReview?.estimate"
    @close="editing = false"
    @submit="save"
    @back="editReview = null"
    @confirm="confirmEdit"
  />
  <ConfirmDialog
    v-if="disableTarget"
    :title="t('common.disableTitle')"
    :message="t('knowledge.base.disableQuestion', { name: disableTarget.name })"
    :hint="t('knowledge.base.disableConsequence')"
    :confirm-label="t('common.disableAction')"
    :busy="busy"
    tone="warning"
    @close="disableTarget = null"
    @confirm="setStatus(disableTarget, false)"
  />
  <ConfirmDialog
    v-if="deleteTarget"
    :title="t('knowledge.base.deleteTitle')"
    :message="t('knowledge.base.deleteQuestion', { name: deleteTarget.name })"
    :hint="t('knowledge.base.deleteConsequence')"
    :confirm-label="t('knowledge.base.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTarget = null"
    @confirm="deleteBase"
  />
</template>
