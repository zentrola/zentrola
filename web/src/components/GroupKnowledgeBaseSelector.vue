<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../i18n'
import type { GroupKnowledgeBase } from '../groupKnowledgeBases'

const props = defineProps<{
  bases: GroupKnowledgeBase[]
  selectableIds: string[]
  disabled?: boolean
}>()
const selectedIds = defineModel<string[]>('knowledgeBaseIds', { required: true })
const selectable = computed(() => new Set(props.selectableIds))
</script>

<template>
  <div class="group-knowledge-list">
    <label v-for="base in bases" :key="base.id" class="group-knowledge-option">
      <input
        v-model="selectedIds"
        type="checkbox"
        :value="base.id"
        :aria-label="t('groups.knowledgeBaseSelection', { name: base.name })"
        :disabled="disabled || !selectable.has(base.id)"
      />
      <strong>{{ base.name }}</strong>
      <span v-if="base.status === 'DISABLED'" class="group-knowledge-tag">
        {{ t('groups.knowledgeBaseDisabled') }}
      </span>
    </label>
    <p v-if="!bases.length" class="empty-compact">{{ t('groups.noKnowledgeBases') }}</p>
  </div>
  <p class="field-hint group-knowledge-hint">{{ t('groups.knowledgeBaseHint') }}</p>
</template>

<style scoped>
.group-knowledge-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 20px;
  max-height: 176px;
  overflow: auto;
  padding: 0;
}
.group-knowledge-option {
  display: flex;
  flex-direction: row;
  align-items: center;
  flex: 0 1 180px;
  gap: 8px;
  padding: 5px 0;
  margin: 0;
  min-width: 0;
  cursor: pointer;
}
.group-knowledge-option input {
  width: 18px;
  height: 18px;
  padding: 0;
  margin: 0;
  accent-color: var(--blue);
}
.group-knowledge-option strong {
  min-width: 0;
  overflow-wrap: anywhere;
}
.group-knowledge-tag {
  flex: none;
  color: var(--muted);
  font-size: var(--font-size-small);
}
.group-knowledge-hint {
  margin-bottom: 0;
}
.group-knowledge-list > .empty-compact {
  flex-basis: 100%;
}
@media (max-width: 640px) {
  .group-knowledge-option {
    flex-basis: calc(50% - 12px);
  }
}
</style>
