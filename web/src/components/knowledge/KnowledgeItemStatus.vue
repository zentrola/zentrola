<script setup lang="ts">
import { t } from '../../i18n'
import type { KnowledgeItemStatus } from '../../knowledge'

// 文章或文件的处理状态；失败时显示原因。
defineProps<{ status: KnowledgeItemStatus; lastError: string | null }>()
</script>
<template>
  <span class="kb-item-status" :class="status.toLowerCase()">
    <i aria-hidden="true"></i>{{ t(`knowledge.itemStatus.${status}`) }}
  </span>
  <small v-if="status === 'FAILED' && lastError" class="kb-item-error">{{ lastError }}</small>
</template>
