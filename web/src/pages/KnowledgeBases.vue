<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { all, errorText } from '../api'
import { useAction, useCollection, validText } from '../composables'
import { t } from '../i18n'
import { knowledgeApi, type KnowledgeBase, type ReindexEstimate } from '../knowledge'
import {
  configForm,
  knowledgeModelCompatible,
  vectorConfigError,
  vectorConfigPayload,
  type BaseConfigForm,
} from '../knowledgeRules'
import { showErrorToast, showSuccessToast } from '../toast'
import type { Model } from '../types'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import KnowledgeBaseTable from '../components/knowledge/KnowledgeBaseTable.vue'
import KnowledgeBaseModal from '../components/knowledge/KnowledgeBaseModal.vue'
import KnowledgeConfigModal from '../components/knowledge/KnowledgeConfigModal.vue'

const router = useRouter()
const statusFilter = ref('')
const appliedStatus = ref('')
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
} = useCollection<KnowledgeBase>(() =>
  appliedStatus.value ? `/knowledge-bases?status=${appliedStatus.value}` : '/knowledge-bases',
)
const { busy, run } = useAction()

const models = ref<Model[]>([])
const modelsLoading = ref(false)
async function loadModels() {
  modelsLoading.value = true
  try {
    const list = await all<Model>('/models?status=ACTIVE')
    models.value = list.filter(
      (model) => model.status === 'ACTIVE' && knowledgeModelCompatible(model),
    )
  } catch (e) {
    showErrorToast(errorText(e))
  } finally {
    modelsLoading.value = false
  }
}

const editing = ref(false)
const editTarget = ref<KnowledgeBase | null>(null)
const info = reactive({ name: '', description: '' })
const config = reactive<BaseConfigForm>(configForm(null))
function openEdit(base: KnowledgeBase | null = null) {
  editTarget.value = base
  info.name = base?.name ?? ''
  info.description = base?.description ?? ''
  Object.assign(config, configForm(base, models.value[0]))
  editing.value = true
  if (!base && !models.value.length) void loadModels()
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
  if (!target) {
    const invalid = vectorConfigError(config, modelOf(config))
    if (invalid) return showErrorToast(t(invalid))
  }
  void run(async () => {
    if (target) await knowledgeApi.updateBase(target.id, { name, description })
    else await knowledgeApi.createBase({ name, description, ...vectorConfigPayload(config) })
    editing.value = false
    showSuccessToast(t('common.saved'))
    await (target ? refresh() : load())
  })
}

const configTarget = ref<KnowledgeBase | null>(null)
const estimate = ref<ReindexEstimate | null>(null)
function openConfig(base: KnowledgeBase) {
  configTarget.value = base
  estimate.value = null
  Object.assign(config, configForm(base))
  if (!models.value.length) void loadModels()
}
function estimateConfig() {
  const target = configTarget.value
  if (!target) return
  const invalid = vectorConfigError(config, modelOf(config))
  if (invalid) return showErrorToast(t(invalid))
  void run(async () => {
    estimate.value = await knowledgeApi.estimate(target.id, vectorConfigPayload(config))
  })
}
function confirmConfig() {
  const target = configTarget.value
  if (!target) return
  void run(async () => {
    await knowledgeApi.reconfigure(target.id, vectorConfigPayload(config))
    configTarget.value = null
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
  appliedStatus.value = statusFilter.value
  void load()
}
function open(name: 'knowledgeArticles' | 'knowledgeFiles', base: KnowledgeBase) {
  void router.push({ name, query: { kb: base.id } })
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
    <form class="table-toolbar list-search" @submit.prevent="search">
      <label class="kb-filter">
        <span>{{ t('common.status') }}</span>
        <select v-model="statusFilter" :aria-label="t('common.status')" :disabled="loading">
          <option value="">{{ t('common.all') }}</option>
          <option v-for="value in ['READY', 'REINDEXING', 'DISABLED']" :key="value" :value="value">
            {{ t(`knowledge.baseStatus.${value}`) }}
          </option>
        </select>
      </label>
      <button type="submit" class="button" :disabled="loading">
        {{ t('common.searchAction') }}
      </button>
      <div class="list-toolbar-actions">
        <button type="button" class="button primary" :disabled="busy" @click="openEdit()">
          <Icon name="plus" :size="18" />{{ t('knowledge.base.create') }}
        </button>
      </div>
    </form>
    <p v-if="error" class="alert error" role="alert">
      {{ error }}<button class="text-button" @click="retry">{{ t('common.retry') }}</button>
    </p>
    <KnowledgeBaseTable
      :bases="items"
      :busy="busy"
      :loading="loading"
      :status-target-id="statusTarget?.id"
      @edit="openEdit"
      @configure="openConfig"
      @change-status="changeStatus"
      @articles="open('knowledgeArticles', $event)"
      @files="open('knowledgeFiles', $event)"
      @delete="deleteTarget = $event"
    />
    <div v-if="!items.length" class="empty-state">
      <Icon name="knowledgeBases" :size="32" />
      <p>
        {{
          t(
            loading
              ? 'common.loading'
              : appliedStatus
                ? 'common.noResults'
                : 'knowledge.base.empty',
          )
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
    :models-loading="modelsLoading"
    :busy="busy"
    @close="editing = false"
    @submit="save"
  />
  <KnowledgeConfigModal
    v-if="configTarget"
    :base="configTarget"
    :config="config"
    :models="models"
    :models-loading="modelsLoading"
    :estimate="estimate"
    :busy="busy"
    @close="configTarget = null"
    @estimate="estimateConfig"
    @back="estimate = null"
    @confirm="confirmConfig"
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
