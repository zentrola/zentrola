<script setup lang="ts">
import { ref } from 'vue'
import { t } from '../../i18n'
import type { ModelQuickAddInput } from '../../modelQuickAdd'
import Modal from '../Modal.vue'

defineProps<{ busy: boolean }>()
const emit = defineEmits<{ close: []; submit: [input: ModelQuickAddInput] }>()
const code = ref('')
const name = ref('')
</script>

<template>
  <Modal :title="t('providers.quickAddTitle')" :busy="busy" medium @close="emit('close')">
    <p class="alert">{{ t('providers.quickAddHint') }}</p>
    <form
      id="model-quick-add-form"
      class="form-rows"
      @submit.prevent="emit('submit', { code, name })"
    >
      <div class="form-row">
        <label class="form-row-label required-label" for="model-quick-add-code">{{
          t('models.code')
        }}</label>
        <div class="form-row-control">
          <input
            id="model-quick-add-code"
            v-model="code"
            required
            autofocus
            autocomplete="off"
            spellcheck="false"
            :disabled="busy"
          />
        </div>
      </div>
      <div class="form-row">
        <label class="form-row-label required-label" for="model-quick-add-name">{{
          t('models.name')
        }}</label>
        <div class="form-row-control">
          <input
            id="model-quick-add-name"
            v-model="name"
            required
            autocomplete="off"
            :disabled="busy"
          />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="model-quick-add-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'providers.quickAddSubmit') }}
      </button>
    </template>
  </Modal>
</template>
