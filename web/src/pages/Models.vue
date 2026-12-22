<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { all, api, errorText } from '../api'
import { useCollection, useAction, useListSearch } from '../composables'
import { t } from '../i18n'
import {
  fillModelForm,
  modelFormError,
  modelPayload,
  modelSpecTags,
  type ModelForm,
} from '../modelForm'
import { showErrorToast } from '../toast'
import type { Model, Provider } from '../types'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ListSearch from '../components/ListSearch.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ModelEditorModal from '../components/models/ModelEditorModal.vue'
import ModelPriorityModal from '../components/models/ModelPriorityModal.vue'
import ModelTable from '../components/models/ModelTable.vue'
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
} = useCollection<Model>(() => '/models')
const { busy, error: actionError, run } = useAction()
const editing = ref(false)
const editTarget = ref<Model | null>(null)
const deleteTarget = ref<Model | null>(null)
const providers = ref<Provider[]>([])
const priorityTarget = ref<Model | null>(null)
const providerLoading = ref(false)
const providerError = ref('')
// 厂商是模型的研发方，只有官方厂商才算；三方服务商只提供调用通道，不作为厂商。
// 是否启用只影响路由，不影响归属，所以停用的官方厂商也要列出来。
const publishers = computed(() => providers.value.filter((p) => p.type === 'OFFICIAL'))
// 编辑已归属非官方服务商的模型时补回原厂商，避免保存时把已有厂商清空。
const editorPublishers = computed(() => {
  const current = editTarget.value?.publisherProviderId
  if (!current || publishers.value.some((p) => p.id === current)) return publishers.value
  const original = providers.value.find((p) => p.id === current)
  return original ? [...publishers.value, original] : publishers.value
})
const form = reactive<ModelForm>({
  name: '',
  code: '',
  publisherProviderId: '',
  modelType: 'CHAT',
  inputModalities: [],
  embeddingDimensions: '',
  supportsCustomDimensions: false,
  maxInputTokens: '',
  remark: '',
})
function openEdit(model: Model | null = null) {
  editTarget.value = model
  fillModelForm(form, model)
  actionError.value = ''
  editing.value = true
}
function save() {
  const invalid = modelFormError(form, editTarget.value)
  if (invalid) {
    showErrorToast(invalid)
    return
  }
  void run(async () => {
    await api(
      editTarget.value ? `/models/${editTarget.value.id}` : '/models',
      editTarget.value ? 'PUT' : 'POST',
      modelPayload(form),
    )
    editing.value = false
    await load()
  })
}
const statusTarget = ref<Model | null>(null)
const publisherProviderId = ref('')
const appliedPublisherProviderId = ref('')
const {
  keyword,
  query,
  visible: searchVisible,
  search: searchKeyword,
  reset: resetKeyword,
  searching,
  searchingAll,
} = useListSearch(
  items,
  (model) =>
    `${model.name} ${model.code} ${model.id} ${model.publisherProviderName ?? ''} ${model.remark ?? ''} ${t(`models.${model.modelType}`)} ${modelSpecTags(model).join(' ')}`,
  () => '/models',
  loading,
)
const listLoading = computed(() => loading.value || searching.value)
const visible = computed(() =>
  searchVisible.value.filter(
    (model) =>
      !appliedPublisherProviderId.value ||
      model.publisherProviderId === appliedPublisherProviderId.value,
  ),
)
const searchPage = ref(1)
const searchPageSize = ref(pageSize.value)
const lastSearchPage = computed(() =>
  Math.max(1, Math.ceil(visible.value.length / searchPageSize.value)),
)
const displayedSearchPage = computed(() => Math.min(searchPage.value, lastSearchPage.value))
const displayedModels = computed(() =>
  searchingAll.value
    ? visible.value.slice(
        (displayedSearchPage.value - 1) * searchPageSize.value,
        displayedSearchPage.value * searchPageSize.value,
      )
    : visible.value,
)
watch([lastSearchPage, searching], ([lastPage, pending]) => {
  if (searchingAll.value && !pending) searchPage.value = Math.min(searchPage.value, lastPage)
})
function search() {
  if (!keyword.value.trim() && !publisherProviderId.value) {
    reset()
    return
  }
  appliedPublisherProviderId.value = publisherProviderId.value
  searchPage.value = 1
  if (!searchingAll.value) searchPageSize.value = pageSize.value
  void searchKeyword(Boolean(appliedPublisherProviderId.value))
}
function reset() {
  const wasSearching = searchingAll.value
  resetKeyword()
  publisherProviderId.value = ''
  appliedPublisherProviderId.value = ''
  if (!wasSearching) return
  if (searchPageSize.value !== pageSize.value) void setPageSize(searchPageSize.value)
  else if (page.value > 1) void load()
}
function firstPage() {
  if (searchingAll.value) searchPage.value = 1
  else void load()
}
function previousPage() {
  if (searchingAll.value) searchPage.value--
  else void previous()
}
function nextPage() {
  if (searchingAll.value) searchPage.value++
  else void load(true)
}
function changePageSize(value: number) {
  if (searchingAll.value) {
    searchPageSize.value = value
    searchPage.value = 1
  } else void setPageSize(value)
}
async function loadProviders() {
  providerLoading.value = true
  providerError.value = ''
  try {
    providers.value = await all<Provider>('/providers')
  } catch (error) {
    providerError.value = errorText(error)
  } finally {
    providerLoading.value = false
  }
}
function retryAll() {
  void retry()
  void loadProviders()
}
onMounted(() => {
  void load()
  void loadProviders()
})
function changeStatus(model: Model) {
  actionError.value = ''
  statusTarget.value = model
  void run(async () => {
    try {
      await api(`/models/${model.id}/status`, 'PATCH', {
        status: model.status === 'ACTIVE' ? 'DISABLED' : 'ACTIVE',
      })
      await refresh()
    } finally {
      statusTarget.value = null
    }
  })
}
function openDelete(model: Model) {
  actionError.value = ''
  deleteTarget.value = model
}
function deleteModel() {
  if (!deleteTarget.value) return
  const modelID = deleteTarget.value.id
  void run(async () => {
    await api(`/models/${modelID}`, 'DELETE')
    deleteTarget.value = null
    await load()
  })
}
</script>
<template>
  <PageHeader name="models" />
  <section class="panel">
    <ListSearch
      v-model="keyword"
      :loading="listLoading"
      :label="t('models.searchLabel')"
      :placeholder="t('models.searchPlaceholder')"
      @search="search"
      @reset="reset"
    >
      <template #filters>
        <label class="model-publisher-filter">
          <span>{{ t('models.publisher') }}</span>
          <select
            v-model="publisherProviderId"
            :aria-label="t('models.publisher')"
            :disabled="listLoading || providerLoading"
          >
            <option value="">{{ t('common.all') }}</option>
            <option v-for="provider in publishers" :key="provider.id" :value="provider.id">
              {{ provider.name }}
            </option>
          </select>
        </label>
      </template>
      <template #actions>
        <div class="list-toolbar-actions">
          <button type="button" class="button primary" :disabled="busy" @click="openEdit()">
            <Icon name="plus" :size="18" />{{ t('models.create') }}
          </button>
        </div>
      </template>
    </ListSearch>
    <p v-if="error || providerError" class="alert error" role="alert">
      {{ error || providerError
      }}<button class="text-button" @click="retryAll">{{ t('common.retry') }}</button>
    </p>
    <ModelTable
      v-if="displayedModels.length"
      :models="displayedModels"
      :busy="busy"
      :loading="listLoading"
      :status-target-id="statusTarget?.id"
      @priorities="priorityTarget = $event"
      @change-status="changeStatus"
      @edit="openEdit"
      @delete="openDelete"
    />
    <div v-else class="empty-state">
      <Icon name="models" :size="32" />
      <p>
        {{
          t(
            listLoading
              ? 'common.loading'
              : query || appliedPublisherProviderId
                ? 'common.noResults'
                : 'models.empty',
          )
        }}
      </p>
    </div>
    <ListFooter
      :cursor="searchingAll ? undefined : cursor"
      :page="searchingAll ? displayedSearchPage : page"
      :page-size="searchingAll ? searchPageSize : pageSize"
      :total="searchingAll ? visible.length : total"
      :loading="listLoading"
      @first="firstPage"
      @previous="previousPage"
      @more="nextPage"
      @page-size="changePageSize"
    />
  </section>
  <ModelEditorModal
    v-if="editing"
    :edit-target="editTarget"
    :form="form"
    :busy="busy"
    :providers="editorPublishers"
    :provider-loading="providerLoading"
    @close="editing = false"
    @submit="save"
  />
  <ConfirmDialog
    v-if="deleteTarget"
    :title="t('models.deleteTitle')"
    :message="t('models.deleteQuestion', { name: deleteTarget.name })"
    :hint="t('models.deleteConsequence')"
    :confirm-label="t('models.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTarget = null"
    @confirm="deleteModel"
  />
  <ModelPriorityModal
    v-if="priorityTarget"
    :key="priorityTarget.id"
    :model="priorityTarget"
    @close="priorityTarget = null"
  />
</template>
<style scoped>
.model-publisher-filter {
  display: flex;
  flex: none;
  flex-direction: row;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--color-text-secondary);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
}
.model-publisher-filter select {
  width: 144px;
  background: var(--color-surface);
  border-color: var(--color-border);
}
@media (max-width: 640px) {
  .model-publisher-filter {
    width: 100%;
  }
  .model-publisher-filter select {
    flex: 1;
    width: auto;
  }
}
</style>
