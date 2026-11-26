<script setup lang="ts">
import { count, date } from '../../composables'
import { t } from '../../i18n'
import type { KnowledgeBase } from '../../knowledge'
import { reindexProgress } from '../../knowledgeRules'
import RowActionMenu from '../RowActionMenu.vue'
import StatusSwitch from '../StatusSwitch.vue'
import TableScroll from '../TableScroll.vue'

defineProps<{ bases: KnowledgeBase[]; busy: boolean; loading: boolean; statusTargetId?: string }>()
const emit = defineEmits<{
  edit: [base: KnowledgeBase]
  configure: [base: KnowledgeBase]
  changeStatus: [base: KnowledgeBase]
  articles: [base: KnowledgeBase]
  files: [base: KnowledgeBase]
  delete: [base: KnowledgeBase]
}>()
function percent(base: KnowledgeBase) {
  const { done, total } = reindexProgress(base)
  return total ? Math.floor((done / total) * 100) : 100
}
</script>
<template>
  <TableScroll has-actions>
    <table class="kb-table">
      <colgroup>
        <col class="kb-name-column" />
        <col class="kb-status-column" />
        <col class="kb-model-column" />
        <col class="kb-chunk-column" />
        <col class="kb-content-column" />
        <col class="kb-updated-column" />
        <col class="kb-action-column" />
      </colgroup>
      <thead>
        <tr>
          <th>{{ t('knowledge.base.name') }}</th>
          <th>{{ t('common.enableStatus') }}</th>
          <th>{{ t('knowledge.base.model') }}</th>
          <th>{{ t('knowledge.base.chunking') }}</th>
          <th>{{ t('knowledge.base.content') }}</th>
          <th>{{ t('common.updated') }}</th>
          <th class="align-right">{{ t('common.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="base in bases" :key="base.id">
          <td>
            <div class="kb-name-cell">
              <strong>{{ base.name }}</strong>
              <small>{{ base.description || t('common.none') }}</small>
            </div>
          </td>
          <td>
            <StatusSwitch
              :value="base.status === 'DISABLED' ? 'DISABLED' : 'ACTIVE'"
              :name="base.name"
              :disabled="busy || loading || base.status === 'REINDEXING'"
              :busy="busy && statusTargetId === base.id"
              :title="
                base.status === 'REINDEXING' ? t('knowledge.base.reindexingLocked') : undefined
              "
              @change="emit('changeStatus', base)"
            />
            <div v-if="base.status === 'REINDEXING'" class="kb-progress" role="status">
              <span>{{ t('knowledge.base.reindexing', reindexProgress(base)) }}</span>
              <progress
                max="100"
                :value="percent(base)"
                :aria-label="t('knowledge.base.reindexProgress')"
              />
            </div>
          </td>
          <td>
            <div class="kb-name-cell">
              <span>{{ base.embeddingModelName }}</span>
              <small>{{
                t('knowledge.base.dimensionsValue', { value: base.embeddingDimensions })
              }}</small>
            </div>
          </td>
          <td>
            {{
              t('knowledge.base.chunkValue', {
                target: base.chunkTargetTokens,
                max: base.chunkMaxTokens,
                overlap: base.chunkOverlapTokens,
              })
            }}
          </td>
          <td>
            <div class="kb-name-cell">
              <span>{{
                t('knowledge.base.contentValue', {
                  articles: count(base.articleCount),
                  files: count(base.fileCount),
                })
              }}</span>
              <small
                >{{ t('knowledge.base.chunkCount', { value: count(base.chunkCount) })
                }}<template v-if="base.failedCount">
                  ·
                  <span class="kb-failed">{{
                    t('knowledge.base.failedCount', { value: count(base.failedCount) })
                  }}</span></template
                ></small
              >
            </div>
          </td>
          <td>{{ date(base.updatedAt) }}</td>
          <td>
            <div class="row-actions">
              <button class="text-button" :disabled="busy" @click="emit('edit', base)">
                {{ t('knowledge.base.editAction') }}
              </button>
              <button class="text-button" :disabled="busy" @click="emit('configure', base)">
                {{ t('knowledge.config.action') }}
              </button>
              <RowActionMenu
                :label="t('common.moreActionsFor', { name: base.name })"
                :title="t('common.moreActions')"
              >
                <button class="text-button" @click="emit('articles', base)">
                  {{ t('knowledge.base.manageArticles') }}
                </button>
                <button class="text-button" @click="emit('files', base)">
                  {{ t('knowledge.base.manageFiles') }}
                </button>
                <button class="text-button danger" :disabled="busy" @click="emit('delete', base)">
                  {{ t('knowledge.base.delete') }}
                </button>
              </RowActionMenu>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </TableScroll>
</template>
<style scoped>
.kb-table {
  min-width: 1100px;
  table-layout: fixed;
}
.kb-name-column {
  width: 22%;
}
.kb-status-column {
  width: 150px;
}
.kb-model-column {
  width: 17%;
}
.kb-chunk-column {
  width: 120px;
}
.kb-content-column {
  width: 16%;
}
.kb-updated-column {
  width: 150px;
}
.kb-action-column {
  width: 170px;
}
.kb-progress {
  display: grid;
  gap: 4px;
  margin-top: 6px;
  color: var(--color-text-secondary);
  font-size: 12px;
}
.kb-progress progress {
  width: 100%;
  height: 6px;
}
.kb-failed {
  color: var(--danger);
}
</style>
