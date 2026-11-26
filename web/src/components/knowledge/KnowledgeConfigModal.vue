<script setup lang="ts">
import { count } from '../../composables'
import { t } from '../../i18n'
import type { KnowledgeBase, ReindexEstimate } from '../../knowledge'
import type { BaseConfigForm } from '../../knowledgeRules'
import type { Model } from '../../types'
import Modal from '../Modal.vue'
import KnowledgeConfigFields from './KnowledgeConfigFields.vue'

// 修改向量模型、维度或切块参数：先预估影响，确认后才重新处理。estimate 不为空时展示确认步骤。
defineProps<{
  base: KnowledgeBase
  config: BaseConfigForm
  models: Model[]
  modelsLoading: boolean
  estimate: ReindexEstimate | null
  busy: boolean
}>()
const emit = defineEmits<{ close: []; estimate: []; confirm: []; back: [] }>()
</script>
<template>
  <Modal
    :title="t('knowledge.config.title', { name: base.name })"
    :busy="busy"
    medium
    @close="emit('close')"
  >
    <form v-if="!estimate" id="kb-config-form" class="kb-form" @submit.prevent="emit('estimate')">
      <p class="kb-hint kb-form-note">{{ t('knowledge.config.hint') }}</p>
      <KnowledgeConfigFields
        :form="config"
        :models="models"
        :models-loading="modelsLoading"
        :busy="busy"
      />
    </form>
    <div v-else class="kb-estimate" role="status">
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
          {{
            t(estimate.chunkingChanged ? 'knowledge.config.rechunk' : 'knowledge.config.reembed')
          }}
        </p>
      </template>
    </div>
    <template #footer>
      <template v-if="!estimate">
        <button type="button" class="button" :disabled="busy" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button type="submit" form="kb-config-form" class="button primary" :disabled="busy">
          {{ t(busy ? 'common.working' : 'knowledge.config.estimate') }}
        </button>
      </template>
      <template v-else>
        <button type="button" class="button" :disabled="busy" @click="emit('back')">
          {{ t('knowledge.config.back') }}
        </button>
        <button
          v-if="estimate.embeddingChanged"
          type="button"
          class="button primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          {{ t(busy ? 'common.working' : 'knowledge.config.confirm') }}
        </button>
      </template>
    </template>
  </Modal>
</template>
