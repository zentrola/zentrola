<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { errorText } from '../api'
import { useAction, useCollection, validText } from '../composables'
import { saveBlob } from '../files'
import { t } from '../i18n'
import { knowledgeApi, knowledgeListPath, type KnowledgeFile } from '../knowledge'
import { validSortOrder, type FileInfoForm } from '../knowledgeRules'
import { useKnowledgeBaseSelection } from '../knowledgeSelection'
import { showErrorToast, showSuccessToast } from '../toast'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import KnowledgeCategoryPanel from '../components/knowledge/KnowledgeCategoryPanel.vue'
import KnowledgeFileTable from '../components/knowledge/KnowledgeFileTable.vue'
import KnowledgeUploadModal from '../components/knowledge/KnowledgeUploadModal.vue'
import KnowledgeFilePreview from '../components/knowledge/KnowledgeFilePreview.vue'
import KnowledgeFileInfoModal from '../components/knowledge/KnowledgeFileInfoModal.vue'
import KnowledgeChunksModal from '../components/knowledge/KnowledgeChunksModal.vue'
import KnowledgeReparseModal from '../components/knowledge/KnowledgeReparseModal.vue'

const selection = useKnowledgeBaseSelection({ excludeDisabled: true })
const { bases, selectedId, categories } = selection
const categoryId = ref('')
const keyword = ref('')
const status = ref('')
const fileType = ref('')
const applied = reactive({ keyword: '', status: '', fileType: '' })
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
} = useCollection<KnowledgeFile>(() => {
  const query = new URLSearchParams()
  if (categoryId.value) query.set('categoryId', categoryId.value)
  if (applied.status) query.set('status', applied.status)
  if (applied.fileType) query.set('fileType', applied.fileType)
  if (applied.keyword) query.set('keyword', applied.keyword)
  return `${knowledgeListPath.files(selectedId.value)}?${query}`
})
const { busy, run } = useAction()
const checked = ref<string[]>([])
function reload() {
  checked.value = []
  if (selectedId.value) void load()
  else items.value = []
}
function clearFilters() {
  keyword.value = status.value = fileType.value = ''
  applied.keyword = applied.status = applied.fileType = ''
}
watch(selectedId, () => {
  categoryId.value = ''
  clearFilters()
  reload()
})
function selectCategory(id: string) {
  if (categoryId.value === id) return
  categoryId.value = id
  reload()
}
function search() {
  applied.keyword = keyword.value.trim()
  applied.status = status.value
  applied.fileType = fileType.value
  reload()
}
function resetFilters() {
  clearFilters()
  reload()
}

const uploading = ref(false)
function uploaded() {
  void load()
  void selection.loadCategories()
}

const previewTarget = ref<KnowledgeFile | null>(null)
const downloading = ref('')
async function downloadFile(file: KnowledgeFile) {
  if (downloading.value) return
  downloading.value = file.id
  try {
    saveBlob(await knowledgeApi.downloadFile(file.id), file.fileName)
  } catch (e) {
    showErrorToast(errorText(e))
  } finally {
    downloading.value = ''
  }
}

const infoTarget = ref<KnowledgeFile | null>(null)
const infoForm = reactive<FileInfoForm>({ title: '', categoryId: '', sortOrder: '0' })
function openInfo(file: KnowledgeFile) {
  infoTarget.value = file
  Object.assign(infoForm, {
    title: file.title,
    categoryId: file.categoryId ?? '',
    sortOrder: String(file.sortOrder),
  })
}
function saveInfo() {
  const target = infoTarget.value
  if (!target) return
  const title = infoForm.title.trim()
  if (!validText(title, 512)) return showErrorToast(t('knowledge.errors.title'))
  if (!validSortOrder(infoForm.sortOrder)) return showErrorToast(t('knowledge.errors.sortOrder'))
  void run(async () => {
    await knowledgeApi.updateFile(target.id, {
      title,
      categoryId: infoForm.categoryId || null,
      sortOrder: Number(infoForm.sortOrder),
    })
    infoTarget.value = null
    showSuccessToast(t('common.saved'))
    await refresh()
    void selection.loadCategories()
  })
}

function retryFile(file: KnowledgeFile) {
  void run(async () => {
    await knowledgeApi.retryFile(file.id)
    showSuccessToast(t('knowledge.retried'))
    await refresh()
  })
}

const reparseTarget = ref<KnowledgeFile | null>(null)
function reparseFile(onlyFailedPages: boolean) {
  const target = reparseTarget.value
  if (!target) return
  void run(async () => {
    await knowledgeApi.reparseFile(target.id, onlyFailedPages)
    reparseTarget.value = null
    showSuccessToast(t('knowledge.file.reparsed'))
    await refresh()
  })
}

const deleteTargets = ref<KnowledgeFile[]>([])
const checkedFiles = computed(() => items.value.filter((file) => checked.value.includes(file.id)))
function confirmDelete() {
  const targets = deleteTargets.value
  void run(async () => {
    for (const file of targets) await knowledgeApi.deleteFile(file.id)
    deleteTargets.value = []
    checked.value = []
    showSuccessToast(t('knowledge.deleted', { count: targets.length }))
    await load()
    void selection.loadCategories()
  })
}

const chunksTarget = ref<KnowledgeFile | null>(null)
onMounted(() => void selection.loadBases())
</script>
<template>
  <PageHeader name="knowledgeFiles" />
  <div class="kb-layout">
    <aside class="panel kb-sidebar">
      <p v-if="selection.error.value" class="alert error" role="alert">
        {{ selection.error.value
        }}<button class="text-button" @click="selection.loadBases">{{ t('common.retry') }}</button>
      </p>
      <p v-if="selection.categoriesError.value" class="alert error" role="alert">
        {{ selection.categoriesError.value
        }}<button class="text-button" @click="selection.loadCategories">
          {{ t('common.retry') }}
        </button>
      </p>
      <KnowledgeCategoryPanel
        :bases="bases"
        :bases-loading="selection.loading.value"
        :knowledge-base-id="selectedId"
        :categories="categories"
        :selected-id="categoryId"
        :loading="selection.categoriesLoading.value"
        :count-of="(category) => category.fileCount"
        @select-base="selectedId = $event"
        @select="selectCategory"
        @changed="selection.loadCategories"
      />
    </aside>
    <section class="panel kb-main">
      <form class="table-toolbar list-search" role="search" @submit.prevent="search">
        <div class="search-box">
          <input
            v-model="keyword"
            type="search"
            maxlength="512"
            :aria-label="t('knowledge.file.searchLabel')"
            :placeholder="t('knowledge.file.searchPlaceholder')"
            :disabled="!selectedId"
          />
        </div>
        <label class="kb-filter">
          <span>{{ t('knowledge.file.type') }}</span>
          <select v-model="fileType" :aria-label="t('knowledge.file.type')" :disabled="!selectedId">
            <option value="">{{ t('common.all') }}</option>
            <option v-for="value in ['MARKDOWN', 'TEXT', 'PDF']" :key="value" :value="value">
              {{ t(`knowledge.fileType.${value}`) }}
            </option>
          </select>
        </label>
        <label class="kb-filter">
          <span>{{ t('knowledge.status') }}</span>
          <select v-model="status" :aria-label="t('knowledge.status')" :disabled="!selectedId">
            <option value="">{{ t('common.all') }}</option>
            <option
              v-for="value in ['PENDING', 'PROCESSING', 'READY', 'FAILED']"
              :key="value"
              :value="value"
            >
              {{ t(`knowledge.itemStatus.${value}`) }}
            </option>
          </select>
        </label>
        <button type="submit" class="button" :disabled="!selectedId || loading">
          {{ t('common.searchAction') }}
        </button>
        <button type="button" class="button subtle" :disabled="!selectedId" @click="resetFilters">
          {{ t('common.reset') }}
        </button>
        <div class="list-toolbar-actions">
          <button
            v-if="checked.length"
            type="button"
            class="button"
            :disabled="busy"
            @click="deleteTargets = checkedFiles"
          >
            <Icon name="trash" :size="16" />{{
              t('knowledge.deleteSelected', { count: checked.length })
            }}
          </button>
          <button
            type="button"
            class="button primary"
            :disabled="!selectedId"
            @click="uploading = true"
          >
            <Icon name="upload" :size="18" />{{ t('knowledge.upload.action') }}
          </button>
        </div>
      </form>
      <p v-if="error" class="alert error" role="alert">
        {{ error }}<button class="text-button" @click="retry">{{ t('common.retry') }}</button>
      </p>
      <KnowledgeFileTable
        v-model:selected="checked"
        :files="items"
        :categories="categories"
        :busy="busy"
        @preview="previewTarget = $event"
        @download="downloadFile"
        @edit="openInfo"
        @chunks="chunksTarget = $event"
        @retry="retryFile"
        @reparse="reparseTarget = $event"
        @delete="deleteTargets = [$event]"
      />
      <div v-if="!items.length" class="empty-state">
        <Icon name="knowledgeFiles" :size="32" />
        <p>
          {{
            t(
              !selectedId
                ? 'knowledge.base.chooseFirst'
                : loading
                  ? 'common.loading'
                  : applied.keyword || applied.status || applied.fileType || categoryId
                    ? 'common.noResults'
                    : 'knowledge.file.empty',
            )
          }}
        </p>
      </div>
      <ListFooter
        v-if="selectedId"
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
  </div>
  <KnowledgeUploadModal
    v-if="uploading"
    :knowledge-base-id="selectedId"
    :categories="categories"
    :category-id="categoryId"
    @close="uploading = false"
    @uploaded="uploaded"
  />
  <KnowledgeFilePreview
    v-if="previewTarget"
    :file="previewTarget"
    @close="previewTarget = null"
    @download="downloadFile"
  />
  <KnowledgeFileInfoModal
    v-if="infoTarget"
    :file="infoTarget"
    :form="infoForm"
    :categories="categories"
    :busy="busy"
    @close="infoTarget = null"
    @submit="saveInfo"
  />
  <KnowledgeReparseModal
    v-if="reparseTarget"
    :file="reparseTarget"
    :busy="busy"
    @close="reparseTarget = null"
    @confirm="reparseFile"
  />
  <KnowledgeChunksModal
    v-if="chunksTarget"
    source="file"
    :id="chunksTarget.id"
    :title="chunksTarget.title"
    @close="chunksTarget = null"
  />
  <ConfirmDialog
    v-if="deleteTargets.length"
    :title="t('knowledge.file.deleteTitle')"
    :message="
      deleteTargets.length === 1
        ? t('knowledge.file.deleteQuestion', { name: deleteTargets[0].title })
        : t('knowledge.file.deleteManyQuestion', { count: deleteTargets.length })
    "
    :hint="t('knowledge.file.deleteConsequence')"
    :confirm-label="t('knowledge.file.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTargets = []"
    @confirm="confirmDelete"
  />
</template>
