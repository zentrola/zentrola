<script setup lang="ts">
import { count } from '../../composables'
import { t } from '../../i18n'
import type { ReindexEstimate } from '../../knowledge'

defineProps<{ estimate: ReindexEstimate }>()
</script>

<template>
  <div class="kb-estimate" role="status">
    <p v-if="!estimate.embeddingChanged">{{ t('knowledge.config.unchanged') }}</p>
    <template v-else>
      <p class="alert">
        {{
          t('knowledge.config.consequence', {
            chunks: count(estimate.chunkCount),
            articles: count(estimate.articleCount),
            files: count(estimate.fileCount),
            tokens: count(estimate.estimatedTokens),
          })
        }}
      </p>
      <p class="kb-hint">
        {{ t(estimate.chunkingChanged ? 'knowledge.config.rechunk' : 'knowledge.config.reembed') }}
      </p>
    </template>
  </div>
</template>
