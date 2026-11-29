<script setup lang="ts">
import { t } from '../../i18n'
import {
  dimensionsInputMax,
  maxEmbeddingDimensions,
  modalities,
  modelTypes,
  type ModelForm,
} from '../../modelForm'
import type { Model, Provider } from '../../types'
import FieldHelp from '../FieldHelp.vue'
import Modal from '../Modal.vue'

// form 由父组件持有，弹窗只负责字段编辑与提交。
defineProps<{
  editTarget: Model | null
  form: ModelForm
  busy: boolean
  providers: Provider[]
  providerLoading: boolean
}>()
const emit = defineEmits<{ close: []; submit: [] }>()
</script>

<template>
  <Modal
    :title="t(editTarget ? 'models.edit' : 'models.create')"
    :busy="busy"
    medium
    @close="emit('close')"
  >
    <p v-if="!editTarget" class="model-form-hint">{{ t('models.createHint') }}</p>
    <form id="model-form" class="model-form" @submit.prevent="emit('submit')">
      <div class="model-form-row">
        <label class="model-form-label required-label" for="model-code-input">{{
          t('models.code')
        }}</label>
        <div class="model-form-control">
          <input
            id="model-code-input"
            v-model="form.code"
            required
            :disabled="busy"
            spellcheck="false"
            autofocus
          />
        </div>
      </div>
      <div class="model-form-row">
        <label class="model-form-label required-label" for="model-name-input">{{
          t('models.name')
        }}</label>
        <div class="model-form-control">
          <input id="model-name-input" v-model="form.name" required :disabled="busy" />
        </div>
      </div>
      <p v-if="editTarget && form.code !== editTarget.code" class="alert" role="status">
        {{ t('models.codeChange') }}
      </p>
      <div class="model-form-row">
        <div class="model-form-label form-label-with-help">
          <label for="model-publisher-input">{{ t('models.publisher') }}</label>
          <FieldHelp :text="t('models.publisherHint')" symbol="!" />
        </div>
        <div class="model-form-control">
          <select
            id="model-publisher-input"
            v-model="form.publisherProviderId"
            :disabled="busy || providerLoading"
          >
            <option value="">{{ t('models.publisherPlaceholder') }}</option>
            <option v-for="provider in providers" :key="provider.id" :value="provider.id">
              {{ provider.name }}
            </option>
          </select>
        </div>
      </div>
      <div class="model-form-row">
        <div class="model-form-label form-label-with-help">
          <label class="required-label" for="model-type-input">{{ t('models.type') }}</label>
          <FieldHelp :text="t('models.typeHint')" symbol="!" />
        </div>
        <div class="model-form-control">
          <select id="model-type-input" v-model="form.modelType" :disabled="busy">
            <option v-for="value in modelTypes" :key="value" :value="value">
              {{ t(`models.${value}`) }}
            </option>
          </select>
        </div>
      </div>
      <div v-if="form.modelType === 'CHAT'" class="model-form-row">
        <div class="model-form-label form-label-with-help">
          <span id="model-input-title" class="required-label">{{ t('models.input') }}</span>
          <FieldHelp :text="t('models.inputHint')" symbol="!" />
        </div>
        <div class="model-form-control">
          <div class="modality-options" role="group" aria-labelledby="model-input-title">
            <label v-for="value in modalities" :key="value"
              ><input
                v-model="form.inputModalities"
                type="checkbox"
                :value="value"
                :disabled="busy"
              />{{ t(`models.${value}`) }}</label
            >
          </div>
        </div>
      </div>
      <template v-if="form.modelType === 'EMBEDDING'">
        <div class="model-form-row">
          <div class="model-form-label form-label-with-help">
            <label class="required-label" for="model-dimensions-input">{{
              t('models.dimensions')
            }}</label>
            <FieldHelp
              :text="t('models.dimensionsHint', { max: maxEmbeddingDimensions })"
              symbol="!"
            />
          </div>
          <div class="model-form-control">
            <input
              id="model-dimensions-input"
              type="number"
              inputmode="numeric"
              min="1"
              :max="dimensionsInputMax(editTarget)"
              step="1"
              :value="form.embeddingDimensions"
              :placeholder="`1-${maxEmbeddingDimensions}`"
              required
              :disabled="busy"
              @input="form.embeddingDimensions = ($event.target as HTMLInputElement).value"
            />
          </div>
        </div>
        <div class="model-form-row">
          <div class="model-form-label">{{ t('models.customDimensions') }}</div>
          <div class="model-form-control modality-options">
            <label
              ><input v-model="form.supportsCustomDimensions" type="checkbox" :disabled="busy" />{{
                t('models.customDimensionsHint')
              }}</label
            >
          </div>
        </div>
      </template>
      <div class="model-form-row">
        <div class="model-form-label form-label-with-help">
          <label
            :class="{ 'required-label': form.modelType === 'EMBEDDING' }"
            for="model-max-input-input"
            >{{ t('models.maxInputTokens') }}</label
          >
          <FieldHelp :text="t('models.maxInputTokensHint')" symbol="!" />
        </div>
        <div class="model-form-control">
          <input
            id="model-max-input-input"
            v-model="form.maxInputTokens"
            inputmode="numeric"
            :required="form.modelType === 'EMBEDDING'"
            :disabled="busy"
          />
        </div>
      </div>
      <div class="model-form-row">
        <label class="model-form-label" for="model-remark-input">{{ t('common.remark') }}</label>
        <div class="model-form-control">
          <textarea
            id="model-remark-input"
            v-model="form.remark"
            :disabled="busy"
            :placeholder="t('models.remarkPlaceholder')"
            rows="3"
          />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="model-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.model-form {
  display: grid;
  gap: 16px;
}
.model-form label {
  margin-bottom: 0;
}
.model-form-hint {
  margin: 0 0 20px;
  color: var(--muted);
}
.model-form-row {
  display: grid;
  grid-template-columns: var(--form-label-width) minmax(0, 1fr);
  gap: var(--form-label-gap);
  align-items: start;
}
.model-form-label {
  display: block;
  margin: 0;
  padding-top: var(--form-label-offset);
  color: var(--color-text-secondary);
  font-size: var(--font-size-body);
  font-weight: 500;
  line-height: 1.4;
  text-align: right;
}
.model-form-control {
  min-width: 0;
}
.required-label::after {
  content: '*';
  margin-left: 4px;
  color: var(--danger);
}
.modality-options {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.modality-options label {
  display: inline-flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
  min-height: 32px;
  margin: 0;
  font-weight: 400;
  cursor: pointer;
}
.modality-options {
  min-height: 38px;
}
.modality-options input {
  width: 16px;
  height: 16px;
  margin: 0;
  padding: 0;
  accent-color: var(--blue);
}
@media (max-width: 640px) {
  .model-form-row {
    grid-template-columns: 1fr;
    gap: 8px;
  }
  .model-form-label {
    padding-top: 0;
    text-align: left;
  }
}
</style>
