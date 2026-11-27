<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeBase } from '../../knowledge'
import {
  defaultKnowledgeDimensions,
  maxChunkTokens,
  maxVectorDimensions,
  minChunkTokens,
  type BaseConfigForm,
} from '../../knowledgeRules'
import type { Model } from '../../types'

// 向量模型、维度与切块参数；创建知识库与修改向量配置共用。form 由父组件持有。
const props = defineProps<{
  form: BaseConfigForm
  current?: KnowledgeBase | null
  models: Model[]
  busy: boolean
  modelsLoading: boolean
}>()
const selectedModel = computed(() =>
  props.models.find((model) => model.id === props.form.embeddingModelId),
)
const unavailableModel = computed(() => {
  const current = props.current
  return current && !props.models.some((model) => model.id === current.embeddingModelId)
    ? current
    : null
})
function chooseModel() {
  const model = selectedModel.value
  props.form.embeddingDimensions = model ? defaultKnowledgeDimensions(model) : ''
}
</script>
<template>
  <div class="kb-form-row">
    <label class="kb-form-label required-label" for="kb-model-input">{{
      t('knowledge.base.model')
    }}</label>
    <div class="kb-form-control">
      <select
        id="kb-model-input"
        v-model="form.embeddingModelId"
        required
        :disabled="busy || modelsLoading"
        @change="chooseModel"
      >
        <option value="">
          {{ t(modelsLoading ? 'common.loading' : 'knowledge.base.modelPlaceholder') }}
        </option>
        <option v-for="model in models" :key="model.id" :value="model.id">
          {{ model.name }} ({{ model.code }})
        </option>
        <option v-if="unavailableModel" :value="unavailableModel.embeddingModelId" disabled>
          {{ unavailableModel.embeddingModelName }} ({{ unavailableModel.embeddingModelCode }})
        </option>
      </select>
      <small class="kb-hint">{{
        t(models.length || modelsLoading ? 'knowledge.base.modelHint' : 'knowledge.base.noModels')
      }}</small>
    </div>
  </div>
  <div class="kb-form-row">
    <label class="kb-form-label required-label" for="kb-dimensions-input">{{
      t('knowledge.base.dimensions')
    }}</label>
    <div class="kb-form-control">
      <input
        id="kb-dimensions-input"
        v-model="form.embeddingDimensions"
        inputmode="numeric"
        required
        :placeholder="`1-${Math.min(maxVectorDimensions, selectedModel?.embeddingDimensions ?? maxVectorDimensions)}`"
        :disabled="busy || (selectedModel ? !selectedModel.supportsCustomDimensions : false)"
      />
      <small class="kb-hint">{{
        selectedModel && !selectedModel.supportsCustomDimensions
          ? t('knowledge.base.dimensionsFixed')
          : t('knowledge.base.dimensionsHint', {
              max: Math.min(
                maxVectorDimensions,
                selectedModel?.embeddingDimensions ?? maxVectorDimensions,
              ),
            })
      }}</small>
    </div>
  </div>
  <div class="kb-form-row">
    <div id="kb-chunk-title" class="kb-form-label required-label">
      {{ t('knowledge.base.chunking') }}
    </div>
    <div class="kb-form-control">
      <div class="kb-chunk-fields" role="group" aria-labelledby="kb-chunk-title">
        <label
          >{{ t('knowledge.base.chunkTarget')
          }}<input v-model="form.chunkTargetTokens" inputmode="numeric" required :disabled="busy"
        /></label>
        <label
          >{{ t('knowledge.base.chunkMax')
          }}<input v-model="form.chunkMaxTokens" inputmode="numeric" required :disabled="busy"
        /></label>
        <label
          >{{ t('knowledge.base.chunkOverlap')
          }}<input v-model="form.chunkOverlapTokens" inputmode="numeric" required :disabled="busy"
        /></label>
      </div>
      <small class="kb-hint">{{
        t('knowledge.base.chunkHint', { min: minChunkTokens, max: maxChunkTokens })
      }}</small>
    </div>
  </div>
</template>
