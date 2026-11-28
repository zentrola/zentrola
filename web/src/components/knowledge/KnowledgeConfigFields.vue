<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeBase } from '../../knowledge'
import {
  defaultKnowledgeDimensions,
  maxVectorDimensions,
  recommendedChunkConfig,
  type BaseConfigForm,
} from '../../knowledgeRules'
import type { Model } from '../../types'
import FieldHelp from '../FieldHelp.vue'

// 向量模型、维度与切块参数；新建和编辑知识库共用。form 由父组件持有。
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
const recommended = computed(() => recommendedChunkConfig(selectedModel.value))
const hasCustomChunks = computed(
  () =>
    props.form.chunkTargetTokens !== String(recommended.value.target) ||
    props.form.chunkMaxTokens !== String(recommended.value.max) ||
    props.form.chunkOverlapTokens !== String(recommended.value.overlap),
)
function useRecommendedChunks() {
  const { target, max, overlap } = recommended.value
  props.form.chunkTargetTokens = String(target)
  props.form.chunkMaxTokens = String(max)
  props.form.chunkOverlapTokens = String(overlap)
}
function chooseModel() {
  const model = selectedModel.value
  props.form.embeddingDimensions = model ? defaultKnowledgeDimensions(model) : ''
  useRecommendedChunks()
}
</script>
<template>
  <div class="kb-form-row">
    <div class="kb-form-label kb-form-label-with-help">
      <label class="required-label" for="kb-model-input">{{ t('knowledge.base.model') }}</label>
      <FieldHelp :text="t('knowledge.base.modelHint')" symbol="!" />
    </div>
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
      <small v-if="!models.length && !modelsLoading" class="kb-hint">{{
        t('knowledge.base.noModels')
      }}</small>
    </div>
  </div>
  <div class="kb-form-row">
    <div class="kb-form-label kb-form-label-with-help">
      <label class="required-label" for="kb-dimensions-input">{{
        t('knowledge.base.dimensions')
      }}</label>
      <FieldHelp
        :text="
          selectedModel && !selectedModel.supportsCustomDimensions
            ? t('knowledge.base.dimensionsFixed')
            : t('knowledge.base.dimensionsHint', {
                max: Math.min(
                  maxVectorDimensions,
                  selectedModel?.embeddingDimensions ?? maxVectorDimensions,
                ),
              })
        "
        symbol="!"
      />
    </div>
    <div class="kb-form-control">
      <input
        id="kb-dimensions-input"
        v-model="form.embeddingDimensions"
        inputmode="numeric"
        required
        :placeholder="`1-${Math.min(maxVectorDimensions, selectedModel?.embeddingDimensions ?? maxVectorDimensions)}`"
        :disabled="busy || (selectedModel ? !selectedModel.supportsCustomDimensions : false)"
      />
    </div>
  </div>
  <div class="kb-form-row">
    <div class="kb-form-label kb-form-label-with-help">
      <span id="kb-chunk-title" class="required-label">{{ t('knowledge.base.chunking') }}</span>
      <FieldHelp :text="t('knowledge.base.chunkHint')" symbol="!" />
    </div>
    <div class="kb-form-control">
      <div class="kb-chunk-fields" role="group" aria-labelledby="kb-chunk-title">
        <label
          >{{ t('knowledge.base.chunkTarget')
          }}<input :value="form.chunkTargetTokens" readonly :disabled="busy"
        /></label>
        <label
          >{{ t('knowledge.base.chunkMax')
          }}<input :value="form.chunkMaxTokens" readonly :disabled="busy"
        /></label>
        <label
          >{{ t('knowledge.base.chunkOverlap')
          }}<input v-model="form.chunkOverlapTokens" inputmode="numeric" required :disabled="busy"
        /></label>
      </div>
      <button
        v-if="current && selectedModel && hasCustomChunks"
        type="button"
        class="text-button kb-chunk-recommend"
        :disabled="busy"
        @click="useRecommendedChunks"
      >
        {{ t('knowledge.base.chunkRecommend') }}
      </button>
    </div>
  </div>
</template>
