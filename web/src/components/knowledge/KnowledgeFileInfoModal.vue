<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeCategory, KnowledgeFile } from '../../knowledge'
import { flattenCategories, type FileInfoForm } from '../../knowledgeRules'
import Modal from '../Modal.vue'

// 修改文件的标题、分类与排序（展示组件）；文件内容只读。
const props = defineProps<{
  file: KnowledgeFile
  form: FileInfoForm
  categories: KnowledgeCategory[]
  busy: boolean
}>()
const emit = defineEmits<{ close: []; submit: [] }>()
const nodes = computed(() => flattenCategories(props.categories))
</script>
<template>
  <Modal :title="t('knowledge.file.edit')" :busy="busy" medium @close="emit('close')">
    <p class="kb-hint kb-form-note">
      {{ t('knowledge.file.readonlyHint', { name: file.fileName }) }}
    </p>
    <form id="kb-file-form" class="kb-form" @submit.prevent="emit('submit')">
      <div class="kb-form-row">
        <label class="kb-form-label required-label" for="kb-file-title">{{
          t('knowledge.file.title')
        }}</label>
        <div class="kb-form-control">
          <input id="kb-file-title" v-model="form.title" required :disabled="busy" autofocus />
        </div>
      </div>
      <div class="kb-form-row">
        <label class="kb-form-label" for="kb-file-category">{{
          t('knowledge.category.label')
        }}</label>
        <div class="kb-form-control">
          <select id="kb-file-category" v-model="form.categoryId" :disabled="busy">
            <option value="">{{ t('knowledge.category.none') }}</option>
            <option v-for="node in nodes" :key="node.category.id" :value="node.category.id">
              {{ '　'.repeat(node.depth - 1) + node.category.name }}
            </option>
          </select>
        </div>
      </div>
      <div class="kb-form-row">
        <label class="kb-form-label" for="kb-file-sort">{{ t('knowledge.sortOrder') }}</label>
        <div class="kb-form-control">
          <input id="kb-file-sort" v-model="form.sortOrder" inputmode="numeric" :disabled="busy" />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="kb-file-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
</template>
