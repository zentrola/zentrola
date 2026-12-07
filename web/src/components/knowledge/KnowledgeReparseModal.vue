<script setup lang="ts">
import { ref } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeFile } from '../../knowledge'
import Modal from '../Modal.vue'

// 选择重新解析 PDF 的范围（展示组件）：默认只重做失败的页面，确认后交给容器调用接口。
defineProps<{ file: KnowledgeFile; busy: boolean }>()
const emit = defineEmits<{ close: []; confirm: [onlyFailedPages: boolean] }>()
const scope = ref<'failed' | 'all'>('failed')
const options = [
  {
    value: 'failed',
    label: 'knowledge.file.reparseOnlyFailed',
    hint: 'knowledge.file.reparseOnlyFailedHint',
  },
  { value: 'all', label: 'knowledge.file.reparseAll', hint: 'knowledge.file.reparseAllHint' },
] as const
</script>
<template>
  <Modal
    :title="t('knowledge.file.reparseTitle', { name: file.title })"
    :busy="busy"
    @close="emit('close')"
  >
    <form id="kb-reparse-form" @submit.prevent="emit('confirm', scope === 'failed')">
      <p class="kb-hint kb-reparse-hint">{{ t('knowledge.file.reparseHint') }}</p>
      <div class="kb-reparse-options" role="radiogroup" :aria-label="t('knowledge.file.reparse')">
        <label
          v-for="option in options"
          :key="option.value"
          class="kb-reparse-option"
          :class="{ 'is-selected': scope === option.value }"
        >
          <input
            v-model="scope"
            type="radio"
            name="kb-reparse-scope"
            :value="option.value"
            :disabled="busy"
          />
          <span>
            <strong>{{ t(option.label) }}</strong>
            <small>{{ t(option.hint) }}</small>
          </span>
        </label>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="kb-reparse-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'knowledge.file.reparse') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.kb-reparse-hint {
  margin: 0 0 12px;
}
.kb-reparse-options {
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-control);
}
.kb-reparse-option {
  display: grid;
  grid-template-columns: 20px minmax(0, 1fr);
  align-items: start;
  gap: 12px;
  margin: 0;
  padding: 13px 14px;
  cursor: pointer;
  background: #fff;
}
.kb-reparse-option + .kb-reparse-option {
  border-top: 1px solid #e5ebf1;
}
.kb-reparse-option:hover {
  background: #f8fafc;
}
.kb-reparse-option.is-selected {
  background: var(--color-primary-soft);
}
.kb-reparse-option input {
  width: 16px;
  height: 16px;
  margin: 2px 0 0;
  accent-color: var(--blue);
}
.kb-reparse-option span {
  display: grid;
  gap: 3px;
}
.kb-reparse-option small {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
}
</style>
