<script setup lang="ts">
import { t } from '../../i18n'
import type { KnowledgeBase, ReindexEstimate } from '../../knowledge'
import {
  authorizedGroupNames,
  defaultMaxVectorDistance,
  type BaseConfigForm,
} from '../../knowledgeRules'
import type { Model } from '../../types'
import FieldHelp from '../FieldHelp.vue'
import Modal from '../Modal.vue'
import KnowledgeConfigFields from './KnowledgeConfigFields.vue'
import KnowledgeReindexImpact from './KnowledgeReindexImpact.vue'

// 新建和编辑共用输入项；编辑引起重新处理时先展示影响。
defineProps<{
  editTarget: KnowledgeBase | null
  info: { name: string; description: string }
  config: BaseConfigForm
  models: Model[]
  retrieval: { modelId: string; maxVectorDistance: string }
  rerankModels: Model[]
  parsing: { visionModelId: string }
  visionModels: Model[]
  modelsLoading: boolean
  busy: boolean
  estimate?: ReindexEstimate
}>()
const emit = defineEmits<{ close: []; submit: []; back: []; confirm: [] }>()
</script>
<template>
  <Modal
    :title="t(editTarget ? 'knowledge.base.edit' : 'knowledge.base.create')"
    :busy="busy"
    medium
    @close="emit('close')"
  >
    <form v-if="!estimate" id="kb-base-form" class="kb-form" @submit.prevent="emit('submit')">
      <div class="form-row">
        <label class="form-row-label required-label" for="kb-name-input">{{
          t('knowledge.base.name')
        }}</label>
        <div class="form-row-control">
          <input id="kb-name-input" v-model="info.name" required :disabled="busy" autofocus />
        </div>
      </div>
      <div class="form-row">
        <label class="form-row-label" for="kb-description-input">{{
          t('knowledge.base.description')
        }}</label>
        <div class="form-row-control">
          <textarea
            id="kb-description-input"
            v-model="info.description"
            rows="3"
            :disabled="busy"
          />
        </div>
      </div>
      <p v-if="editTarget && editTarget.status !== 'DISABLED'" class="kb-hint kb-form-note">
        {{ t('knowledge.config.hint') }}
      </p>
      <KnowledgeConfigFields
        :form="config"
        :current="editTarget"
        :models="models"
        :models-loading="modelsLoading"
        :busy="busy || editTarget?.status === 'DISABLED'"
      />
      <div class="form-row">
        <div class="form-row-label form-label-with-help">
          <label for="kb-rerank-model-input">{{ t('knowledge.base.rerankModel') }}</label>
          <FieldHelp :text="t('knowledge.base.rerankHint')" symbol="!" />
        </div>
        <div class="form-row-control">
          <select
            id="kb-rerank-model-input"
            v-model="retrieval.modelId"
            :disabled="busy || modelsLoading || editTarget?.status === 'DISABLED'"
          >
            <option value="">{{ t('knowledge.base.rerankNone') }}</option>
            <option v-for="model in rerankModels" :key="model.id" :value="model.id">
              {{ model.name }} ({{ model.code }})
            </option>
            <option
              v-if="
                editTarget?.rerankModelId &&
                !rerankModels.some((model) => model.id === editTarget?.rerankModelId)
              "
              :value="editTarget.rerankModelId"
              disabled
            >
              {{ editTarget.rerankModelName }} ({{ editTarget.rerankModelCode }})
            </option>
          </select>
        </div>
      </div>
      <div class="form-row">
        <div class="form-row-label form-label-with-help">
          <label class="required-label" for="kb-vector-distance-input">{{
            t('knowledge.base.maxVectorDistance')
          }}</label>
          <FieldHelp
            :text="t('knowledge.base.maxVectorDistanceHint', { value: defaultMaxVectorDistance })"
            symbol="!"
          />
        </div>
        <div class="form-row-control">
          <input
            id="kb-vector-distance-input"
            v-model="retrieval.maxVectorDistance"
            inputmode="decimal"
            required
            :placeholder="String(defaultMaxVectorDistance)"
            :disabled="busy || editTarget?.status === 'DISABLED'"
          />
        </div>
      </div>
      <div class="form-row">
        <div class="form-row-label form-label-with-help">
          <label for="kb-vision-model-input">{{ t('knowledge.base.visionModel') }}</label>
          <FieldHelp :text="t('knowledge.base.visionHint')" symbol="!" />
        </div>
        <div class="form-row-control">
          <select
            id="kb-vision-model-input"
            v-model="parsing.visionModelId"
            :disabled="busy || modelsLoading || editTarget?.status === 'DISABLED'"
          >
            <option value="">{{ t('knowledge.base.visionNone') }}</option>
            <option v-for="model in visionModels" :key="model.id" :value="model.id">
              {{ model.name }} ({{ model.code }})
            </option>
            <option
              v-if="
                editTarget?.visionModelId &&
                !visionModels.some((model) => model.id === editTarget?.visionModelId)
              "
              :value="editTarget.visionModelId"
              disabled
            >
              {{ editTarget.visionModelName }} ({{ editTarget.visionModelCode }})
            </option>
          </select>
        </div>
      </div>
      <div v-if="editTarget" class="form-row">
        <div class="form-row-label form-label-with-help">
          <span id="kb-authorized-groups-label">{{ t('knowledge.base.authorizedGroups') }}</span>
          <FieldHelp :text="t('knowledge.base.authorizedGroupsHint')" symbol="!" />
        </div>
        <div class="form-row-control">
          <p class="kb-authorized-groups" aria-labelledby="kb-authorized-groups-label">
            {{
              authorizedGroupNames(
                editTarget.authorizedGroups,
                t('knowledge.base.groupDisabled'),
              ) ?? t('common.none')
            }}
          </p>
        </div>
      </div>
      <p v-if="editTarget?.status === 'DISABLED'" class="kb-hint kb-form-note">
        {{ t('knowledge.base.editDisabledHint') }}
      </p>
    </form>
    <KnowledgeReindexImpact v-else :estimate="estimate" />
    <template #footer>
      <template v-if="estimate">
        <button type="button" class="button" :disabled="busy" @click="emit('back')">
          {{ t('knowledge.config.back') }}
        </button>
        <button type="button" class="button primary" :disabled="busy" @click="emit('confirm')">
          {{ t(busy ? 'common.working' : 'knowledge.config.confirm') }}
        </button>
      </template>
      <template v-else>
        <button type="button" class="button" :disabled="busy" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button type="submit" form="kb-base-form" class="button primary" :disabled="busy">
          {{ t(busy ? 'common.working' : 'common.save') }}
        </button>
      </template>
    </template>
  </Modal>
</template>
<style scoped>
.kb-authorized-groups {
  margin: 0;
  padding-top: var(--form-label-offset);
  line-height: 1.4;
  overflow-wrap: anywhere;
}
</style>
