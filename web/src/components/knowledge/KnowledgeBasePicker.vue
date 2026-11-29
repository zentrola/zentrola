<script setup lang="ts">
import { t } from '../../i18n'
import type { KnowledgeBase } from '../../knowledge'

// 知识库下拉：文章、文件、检索页共用。
const selected = defineModel<string>({ required: true })
defineProps<{ bases: KnowledgeBase[]; loading: boolean }>()
</script>
<template>
  <label class="kb-picker">
    <span>{{ t('knowledge.base.picker') }}</span>
    <select
      v-model="selected"
      :aria-label="t('knowledge.base.picker')"
      :disabled="loading || !bases.length"
    >
      <option v-if="!bases.length" value="">
        {{ t(loading ? 'common.loading' : 'knowledge.base.none') }}
      </option>
      <option v-for="base in bases" :key="base.id" :value="base.id">
        {{ base.name
        }}{{ base.status === 'DISABLED' ? ` (${t('knowledge.baseStatus.DISABLED')})` : '' }}
      </option>
    </select>
  </label>
</template>
