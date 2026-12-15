<script setup lang="ts">
import { computed } from 'vue'
import { count, date } from '../../composables'
import { t } from '../../i18n'
import type { KnowledgeCategory, KnowledgeFile } from '../../knowledge'
import { byteSize, categoryPathLabel } from '../../knowledgeRules'
import RowActionMenu from '../RowActionMenu.vue'
import TableScroll from '../TableScroll.vue'
import KnowledgeItemStatus from './KnowledgeItemStatus.vue'

const selected = defineModel<string[]>('selected', { required: true })
const props = defineProps<{
  files: KnowledgeFile[]
  categories: KnowledgeCategory[]
  busy: boolean
}>()
const emit = defineEmits<{
  preview: [file: KnowledgeFile]
  download: [file: KnowledgeFile]
  edit: [file: KnowledgeFile]
  chunks: [file: KnowledgeFile]
  retry: [file: KnowledgeFile]
  reparse: [file: KnowledgeFile]
  delete: [file: KnowledgeFile]
}>()
const allSelected = computed(
  () => props.files.length > 0 && props.files.every((file) => selected.value.includes(file.id)),
)
function toggleAll() {
  selected.value = allSelected.value ? [] : props.files.map((file) => file.id)
}
</script>
<template>
  <TableScroll has-actions>
    <table class="kb-item-table kb-file-table">
      <colgroup>
        <col class="kb-check-column" />
        <col class="kb-title-column" />
        <col class="kb-type-column" />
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
              :disabled="!files.length"
              :aria-label="t('knowledge.selectAll')"
              @change="toggleAll"
            />
          </th>
          <th>{{ t('knowledge.file.title') }}</th>
          <th>{{ t('knowledge.file.type') }}</th>
          <th>{{ t('knowledge.category.label') }}</th>
          <th>{{ t('knowledge.status') }}</th>
          <th>{{ t('knowledge.chunkColumn') }}</th>
          <th>{{ t('knowledge.file.uploadedAt') }}</th>
          <th class="align-right">{{ t('common.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="file in files" :key="file.id">
          <td>
            <input
              v-model="selected"
              type="checkbox"
              :value="file.id"
              :aria-label="t('knowledge.selectItem', { name: file.title })"
            />
          </td>
          <td>
            <div class="kb-name-cell">
              <strong class="kb-title">{{ file.title }}</strong>
              <small>{{ file.fileName }}</small>
            </div>
          </td>
          <td>
            <div class="kb-name-cell">
              <span>{{ t(`knowledge.fileType.${file.fileType}`) }}</span>
              <small
                >{{ byteSize(file.fileSize)
                }}<template v-if="file.pageCount">
                  · {{ t('knowledge.file.pageCount', { value: file.pageCount }) }}</template
                ></small
              >
            </div>
          </td>
          <td>
            {{ categoryPathLabel(categories, file.categoryId) || t('knowledge.category.none') }}
          </td>
          <td><KnowledgeItemStatus :status="file.status" :last-error="file.lastError" /></td>
          <td>
            {{ count(file.chunkCount) }}
            <small class="kb-muted">{{
              t('knowledge.tokens', { value: count(file.tokenCount) })
            }}</small>
          </td>
          <td>{{ date(file.createdAt) }}</td>
          <td>
            <div class="row-actions">
              <button class="text-button" @click="emit('preview', file)">
                {{ t('knowledge.file.preview') }}
              </button>
              <RowActionMenu
                :label="t('common.moreActionsFor', { name: file.title })"
                :title="t('common.moreActions')"
              >
                <button class="text-button" @click="emit('download', file)">
                  {{ t('knowledge.file.download') }}
                </button>
                <button class="text-button" :disabled="busy" @click="emit('edit', file)">
                  {{ t('knowledge.file.editAction') }}
                </button>
                <button class="text-button" @click="emit('chunks', file)">
                  {{ t('knowledge.chunks.action') }}
                </button>
                <button
                  v-if="file.status === 'FAILED'"
                  class="text-button"
                  :disabled="busy"
                  @click="emit('retry', file)"
                >
                  {{ t('knowledge.retry') }}
                </button>
                <button
                  v-if="
                    file.fileType === 'PDF' && (file.status === 'READY' || file.status === 'FAILED')
                  "
                  class="text-button"
                  :disabled="busy"
                  @click="emit('reparse', file)"
                >
                  {{ t('knowledge.file.reparse') }}
                </button>
                <button class="text-button danger" :disabled="busy" @click="emit('delete', file)">
                  {{ t('knowledge.file.delete') }}
                </button>
              </RowActionMenu>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </TableScroll>
</template>
