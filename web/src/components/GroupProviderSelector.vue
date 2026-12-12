<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../i18n'
import type { GroupProvider } from '../groupProviders'

const props = defineProps<{
  providers: GroupProvider[]
  selectableIds: string[]
  disabled?: boolean
}>()
const selectedIds = defineModel<string[]>('providerIds', { required: true })
const selectable = computed(() => new Set(props.selectableIds))
</script>

<template>
  <div class="group-provider-list">
    <label v-for="provider in providers" :key="provider.id" class="group-provider-option">
      <input
        v-model="selectedIds"
        type="checkbox"
        :value="provider.id"
        :aria-label="t('groups.providerSelection', { name: provider.name })"
        :disabled="disabled || !selectable.has(provider.id)"
      />
      <strong>{{ provider.name }}</strong>
      <span v-if="provider.status === 'DISABLED'" class="group-provider-tag">
        {{ t('groups.providerDisabled') }}
      </span>
    </label>
    <p v-if="!providers.length" class="empty-compact">{{ t('groups.noProviders') }}</p>
  </div>
</template>

<style scoped>
.group-provider-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 20px;
  max-height: 176px;
  overflow: auto;
  padding: 0;
}
.group-provider-option {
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
.group-provider-option input {
  width: 18px;
  height: 18px;
  padding: 0;
  margin: 0;
  accent-color: var(--blue);
}
.group-provider-option strong {
  min-width: 0;
  overflow-wrap: anywhere;
}
.group-provider-tag {
  flex: none;
  color: var(--muted);
  font-size: var(--font-size-small);
}
.group-provider-list > .empty-compact {
  flex-basis: 100%;
}
@media (max-width: 640px) {
  .group-provider-option {
    flex-basis: calc(50% - 12px);
  }
}
</style>
