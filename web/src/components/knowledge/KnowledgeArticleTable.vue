<script setup lang="ts">
import { computed } from 'vue'
import { count, date } from '../../composables'
import { t } from '../../i18n'
import type { KnowledgeArticle, KnowledgeCategory } from '../../knowledge'
import { categoryPathLabel } from '../../knowledgeRules'
import RowActionMenu from '../RowActionMenu.vue'
import TableScroll from '../TableScroll.vue'
import KnowledgeItemStatus from './KnowledgeItemStatus.vue'

const selected = defineModel<string[]>('selected', { required: true })
const props = defineProps<{
  articles: KnowledgeArticle[]
  categories: KnowledgeCategory[]
  busy: boolean
}>()
const emit = defineEmits<{
  edit: [article: KnowledgeArticle]
  chunks: [article: KnowledgeArticle]
  retry: [article: KnowledgeArticle]
  delete: [article: KnowledgeArticle]
}>()
const allSelected = computed(
  () =>
    props.articles.length > 0 &&
    props.articles.every((article) => selected.value.includes(article.id)),
)
function toggleAll() {
  selected.value = allSelected.value ? [] : props.articles.map((article) => article.id)
}
</script>
<template>
  <TableScroll has-actions>
    <table class="kb-item-table">
      <colgroup>
        <col class="kb-check-column" />
        <col class="kb-title-column" />
        <col class="kb-category-column" />
        <col class="kb-item-status-column" />
        <col class="kb-chunk-count-column" />
        <col class="kb-updated-column" />
        <col class="kb-item-action-column" />
      </colgroup>
      <thead>
        <tr>
          <th>
            <input
              type="checkbox"
              :checked="allSelected"
              :disabled="!articles.length"
              :aria-label="t('knowledge.selectAll')"
              @change="toggleAll"
            />
          </th>
          <th>{{ t('knowledge.article.title') }}</th>
          <th>{{ t('knowledge.category.label') }}</th>
          <th>{{ t('knowledge.status') }}</th>
          <th>{{ t('knowledge.chunkColumn') }}</th>
          <th>{{ t('common.updated') }}</th>
          <th class="align-right">{{ t('common.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="article in articles" :key="article.id">
          <td>
            <input
              v-model="selected"
              type="checkbox"
              :value="article.id"
              :aria-label="t('knowledge.selectItem', { name: article.title })"
            />
          </td>
          <td>
            <strong class="kb-title">{{ article.title }}</strong>
          </td>
          <td>
            {{ categoryPathLabel(categories, article.categoryId) || t('knowledge.category.none') }}
          </td>
          <td><KnowledgeItemStatus :status="article.status" :last-error="article.lastError" /></td>
          <td>
            {{ count(article.chunkCount) }}
            <small class="kb-muted">{{
              t('knowledge.tokens', { value: count(article.tokenCount) })
            }}</small>
          </td>
          <td>{{ date(article.updatedAt) }}</td>
          <td>
            <div class="row-actions">
              <button class="text-button" :disabled="busy" @click="emit('edit', article)">
                {{ t('knowledge.article.editAction') }}
              </button>
              <RowActionMenu
                :label="t('common.moreActionsFor', { name: article.title })"
                :title="t('common.moreActions')"
              >
                <button class="text-button" @click="emit('chunks', article)">
                  {{ t('knowledge.chunks.action') }}
                </button>
                <button
                  v-if="article.status === 'FAILED'"
                  class="text-button"
                  :disabled="busy"
                  @click="emit('retry', article)"
                >
                  {{ t('knowledge.retry') }}
                </button>
                <button
                  class="text-button danger"
                  :disabled="busy"
                  @click="emit('delete', article)"
                >
                  {{ t('knowledge.article.delete') }}
                </button>
              </RowActionMenu>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </TableScroll>
</template>
