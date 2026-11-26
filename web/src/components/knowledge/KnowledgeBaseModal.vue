<script setup lang="ts">
import { t } from '../../i18n'
import type { KnowledgeBase } from '../../knowledge'
import type { BaseConfigForm } from '../../knowledgeRules'
import type { Model } from '../../types'
import Modal from '../Modal.vue'
import KnowledgeConfigFields from './KnowledgeConfigFields.vue'

// 新建知识库（名称、说明与向量配置）或修改名称与说明；表单由父组件持有。
defineProps<{
  editTarget: KnowledgeBase | null
  info: { name: string; description: string }
  config: BaseConfigForm
  models: Model[]
  modelsLoading: boolean
  busy: boolean
}>()
const emit = defineEmits<{ close: []; submit: [] }>()
</script>
<template>
  <Modal
    :title="t(editTarget ? 'knowledge.base.edit' : 'knowledge.base.create')"
    :busy="busy"
    medium
    @close="emit('close')"
  >
    <form id="kb-base-form" class="kb-form" @submit.prevent="emit('submit')">
      <div class="kb-form-row">
        <label class="kb-form-label required-label" for="kb-name-input">{{
          t('knowledge.base.name')
        }}</label>
        <div class="kb-form-control">
          <input id="kb-name-input" v-model="info.name" required :disabled="busy" autofocus />
        </div>
      </div>
      <div class="kb-form-row">
        <label class="kb-form-label" for="kb-description-input">{{
          t('knowledge.base.description')
        }}</label>
        <div class="kb-form-control">
          <textarea
            id="kb-description-input"
            v-model="info.description"
            rows="3"
            :disabled="busy"
          />
        </div>
      </div>
      <KnowledgeConfigFields
        v-if="!editTarget"
        :form="config"
        :models="models"
        :models-loading="modelsLoading"
        :busy="busy"
      />
      <p v-else class="kb-hint kb-form-note">{{ t('knowledge.base.editHint') }}</p>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="kb-base-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
</template>
