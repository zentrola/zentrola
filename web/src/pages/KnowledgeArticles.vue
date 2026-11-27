<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useAction, useCollection } from '../composables'
import { t } from '../i18n'
import { knowledgeApi, knowledgeListPath, type KnowledgeArticle } from '../knowledge'
import { maxArticleBytes, utf8Bytes, validSortOrder, type ArticleForm } from '../knowledgeRules'
import { useKnowledgeBaseSelection } from '../knowledgeSelection'
import { showErrorToast, showSuccessToast } from '../toast'
import { validText } from '../composables'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import KnowledgeBasePicker from '../components/knowledge/KnowledgeBasePicker.vue'
import KnowledgeCategoryPanel from '../components/knowledge/KnowledgeCategoryPanel.vue'
import KnowledgeArticleTable from '../components/knowledge/KnowledgeArticleTable.vue'
import KnowledgeArticleEditor from '../components/knowledge/KnowledgeArticleEditor.vue'
import KnowledgeChunksModal from '../components/knowledge/KnowledgeChunksModal.vue'

const selection = useKnowledgeBaseSelection({ excludeDisabled: true })
const { bases, selectedId, categories } = selection
const categoryId = ref('')
const keyword = ref('')
const status = ref('')
// 生效的筛选条件：只有点“搜索”才更新，翻页与刷新沿用它。
const applied = reactive({ keyword: '', status: '' })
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
} = useCollection<KnowledgeArticle>(() => {
  const query = new URLSearchParams()
  if (categoryId.value) query.set('categoryId', categoryId.value)
  if (applied.status) query.set('status', applied.status)
  if (applied.keyword) query.set('keyword', applied.keyword)
  return `${knowledgeListPath.articles(selectedId.value)}?${query}`
})
const { busy, run } = useAction()
const checked = ref<string[]>([])
function reload() {
  checked.value = []
  if (selectedId.value) void load()
  else items.value = []
}
watch(selectedId, () => {
  categoryId.value = ''
  keyword.value = status.value = applied.keyword = applied.status = ''
  reload()
})
watch(categoryId, reload)
function search() {
  applied.keyword = keyword.value.trim()
  applied.status = status.value
  reload()
}
function resetFilters() {
  keyword.value = status.value = applied.keyword = applied.status = ''
  reload()
}

const editorOpen = ref(false)
const editTarget = ref<KnowledgeArticle | null>(null)
const editorLoading = ref(false)
const originalContent = ref('')
const form = reactive<ArticleForm>({ title: '', content: '', categoryId: '', sortOrder: '0' })
const contentChanged = computed(
  () => Boolean(editTarget.value) && form.content.replace(/\r\n/g, '\n') !== originalContent.value,
)
function openCreate() {
  editTarget.value = null
  originalContent.value = ''
  Object.assign(form, { title: '', content: '', categoryId: categoryId.value, sortOrder: '0' })
  editorOpen.value = true
}
async function openEdit(article: KnowledgeArticle) {
  editTarget.value = article
  editorOpen.value = true
  editorLoading.value = true
  try {
    const detail = await knowledgeApi.getArticle(article.id)
    originalContent.value = detail.content
    Object.assign(form, {
      title: detail.title,
      content: detail.content,
      categoryId: detail.categoryId ?? '',
      sortOrder: String(detail.sortOrder),
    })
  } catch {
    editorOpen.value = false
    showErrorToast(t('knowledge.article.loadFailed'))
  } finally {
    editorLoading.value = false
  }
}
function save() {
  const title = form.title.trim()
  if (!validText(title, 512)) return showErrorToast(t('knowledge.errors.title'))
  if (!form.content.trim()) return showErrorToast(t('knowledge.errors.contentRequired'))
  if (utf8Bytes(form.content) > maxArticleBytes)
    return showErrorToast(t('knowledge.errors.contentTooLarge'))
  if (!validSortOrder(form.sortOrder)) return showErrorToast(t('knowledge.errors.sortOrder'))
  const body = {
    title,
    content: form.content,
    categoryId: form.categoryId || null,
    sortOrder: Number(form.sortOrder),
  }
  const target = editTarget.value
  void run(async () => {
    if (target) await knowledgeApi.updateArticle(target.id, body)
    else await knowledgeApi.createArticle(selectedId.value, body)
    editorOpen.value = false
    showSuccessToast(
      t(target && !contentChanged.value ? 'common.saved' : 'knowledge.article.queued'),
    )
    await (target ? refresh() : load())
    void selection.loadCategories()
  })
}

function retryArticle(article: KnowledgeArticle) {
  void run(async () => {
    await knowledgeApi.retryArticle(article.id)
    showSuccessToast(t('knowledge.retried'))
    await refresh()
  })
}

const deleteTargets = ref<KnowledgeArticle[]>([])
function askDelete(targets: KnowledgeArticle[]) {
  deleteTargets.value = targets
}
const checkedArticles = computed(() =>
  items.value.filter((article) => checked.value.includes(article.id)),
)
function confirmDelete() {
  const targets = deleteTargets.value
  void run(async () => {
    for (const article of targets) await knowledgeApi.deleteArticle(article.id)
    deleteTargets.value = []
    checked.value = []
    showSuccessToast(t('knowledge.deleted', { count: targets.length }))
    await load()
    void selection.loadCategories()
  })
}

const chunksTarget = ref<KnowledgeArticle | null>(null)
onMounted(() => void selection.loadBases())
</script>
<template>
  <PageHeader name="knowledgeArticles" />
  <div class="kb-layout">
    <aside class="panel kb-sidebar">
      <KnowledgeBasePicker v-model="selectedId" :bases="bases" :loading="selection.loading.value" />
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
        v-if="selectedId"
        :knowledge-base-id="selectedId"
        :categories="categories"
        :selected-id="categoryId"
        :loading="selection.categoriesLoading.value"
        :count-of="(category) => category.articleCount"
        @select="categoryId = $event"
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
            :aria-label="t('knowledge.article.searchLabel')"
            :placeholder="t('knowledge.article.searchPlaceholder')"
            :disabled="!selectedId"
          />
        </div>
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
            @click="askDelete(checkedArticles)"
          >
            <Icon name="trash" :size="16" />{{
              t('knowledge.deleteSelected', { count: checked.length })
            }}
          </button>
          <button
            type="button"
            class="button primary"
            :disabled="busy || !selectedId"
            @click="openCreate"
          >
            <Icon name="plus" :size="18" />{{ t('knowledge.article.create') }}
          </button>
        </div>
      </form>
      <p v-if="error" class="alert error" role="alert">
        {{ error }}<button class="text-button" @click="retry">{{ t('common.retry') }}</button>
      </p>
      <KnowledgeArticleTable
        v-model:selected="checked"
        :articles="items"
        :categories="categories"
        :busy="busy"
        @edit="openEdit"
        @chunks="chunksTarget = $event"
        @retry="retryArticle"
        @delete="askDelete([$event])"
      />
      <div v-if="!items.length" class="empty-state">
        <Icon name="knowledgeArticles" :size="32" />
        <p>
          {{
            t(
              !selectedId
                ? 'knowledge.base.chooseFirst'
                : loading
                  ? 'common.loading'
                  : applied.keyword || applied.status || categoryId
                    ? 'common.noResults'
                    : 'knowledge.article.empty',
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
  <KnowledgeArticleEditor
    v-if="editorOpen"
    :editing="Boolean(editTarget)"
    :form="form"
    :categories="categories"
    :loading="editorLoading"
    :content-changed="contentChanged"
    :busy="busy"
    @close="editorOpen = false"
    @submit="save"
  />
  <KnowledgeChunksModal
    v-if="chunksTarget"
    source="article"
    :id="chunksTarget.id"
    :title="chunksTarget.title"
    @close="chunksTarget = null"
  />
  <ConfirmDialog
    v-if="deleteTargets.length"
    :title="t('knowledge.article.deleteTitle')"
    :message="
      deleteTargets.length === 1
        ? t('knowledge.article.deleteQuestion', { name: deleteTargets[0].title })
        : t('knowledge.article.deleteManyQuestion', { count: deleteTargets.length })
    "
    :hint="t('knowledge.article.deleteConsequence')"
    :confirm-label="t('knowledge.article.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTargets = []"
    @confirm="confirmDelete"
  />
</template>
