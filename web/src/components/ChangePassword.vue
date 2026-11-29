<script setup lang="ts">
import { computed, ref, nextTick } from 'vue'
import { api, ApiError, errorText } from '../api'
import { t } from '../i18n'
import { showErrorToast } from '../toast'
import FieldHelp from './FieldHelp.vue'
import Modal from './Modal.vue'

defineProps<{ username: string }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const currentPassword = ref(''),
  newPassword = ref(''),
  confirmation = ref('')
const busy = ref(false),
  submitted = ref(false)
const form = ref<HTMLFormElement>()
const errors = computed(() => {
  const characters = Array.from(newPassword.value).length
  return {
    currentPassword: currentPassword.value ? '' : t('passwordChange.currentRequired'),
    newPassword: !newPassword.value
      ? t('setup.passwordRequired')
      : characters < 6
        ? t('setup.passwordShort')
        : characters > 30
          ? t('setup.passwordLong')
          : !/^[\x21-\x7e]+$/.test(newPassword.value)
            ? t('setup.passwordCharacters')
            : newPassword.value === currentPassword.value
              ? t('passwordChange.same')
              : '',
    confirmation: !confirmation.value
      ? t('setup.confirmRequired')
      : confirmation.value !== newPassword.value
        ? t('setup.mismatch')
        : '',
  }
})
async function submit() {
  if (busy.value) return
  submitted.value = true
  const invalid = (Object.keys(errors.value) as (keyof typeof errors.value)[]).find(
    (key) => errors.value[key],
  )
  if (invalid) {
    form.value?.querySelector<HTMLInputElement>(`[name="${invalid}"]`)?.focus()
    return
  }
  busy.value = true
  try {
    await api('/auth/password', 'POST', {
      currentPassword: currentPassword.value,
      newPassword: newPassword.value,
    })
    currentPassword.value = newPassword.value = confirmation.value = ''
    emit('changed')
  } catch (e) {
    showErrorToast(errorText(e))
    if (e instanceof ApiError && e.code === 'CURRENT_PASSWORD_INCORRECT') {
      currentPassword.value = ''
      busy.value = false
      await nextTick()
      form.value?.querySelector<HTMLInputElement>('[name="currentPassword"]')?.focus()
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Modal :title="t('passwordChange.title')" :busy="busy" @close="emit('close')">
    <form id="password-change-form" ref="form" novalidate @submit.prevent="submit">
      <input type="text" name="username" autocomplete="username" :value="username" hidden />
      <div class="form-rows">
        <div class="form-row">
          <label class="form-row-label" for="current-password">{{
            t('passwordChange.current')
          }}</label>
          <div class="form-row-control">
            <input
              id="current-password"
              v-model="currentPassword"
              name="currentPassword"
              type="password"
              autocomplete="current-password"
              required
              autofocus
              :disabled="busy"
              :aria-invalid="submitted && !!errors.currentPassword"
              :aria-describedby="
                submitted && errors.currentPassword ? 'current-password-error' : undefined
              "
            />
            <p
              v-if="submitted && errors.currentPassword"
              id="current-password-error"
              class="auth-field-error"
              role="alert"
            >
              {{ errors.currentPassword }}
            </p>
          </div>
        </div>
        <div class="form-row">
          <div class="form-row-label form-label-with-help">
            <label for="new-password">{{ t('passwordChange.new') }}</label>
            <FieldHelp id="new-password-hint" :text="t('passwordChange.hint')" symbol="!" />
          </div>
          <div class="form-row-control">
            <input
              id="new-password"
              v-model="newPassword"
              name="newPassword"
              type="password"
              autocomplete="new-password"
              required
              :disabled="busy"
              :aria-invalid="submitted && !!errors.newPassword"
              :aria-describedby="
                submitted && errors.newPassword
                  ? 'new-password-hint new-password-error'
                  : 'new-password-hint'
              "
            />
            <p
              v-if="submitted && errors.newPassword"
              id="new-password-error"
              class="auth-field-error"
              role="alert"
            >
              {{ errors.newPassword }}
            </p>
          </div>
        </div>
        <div class="form-row">
          <label class="form-row-label" for="confirm-new-password">{{
            t('passwordChange.confirm')
          }}</label>
          <div class="form-row-control">
            <input
              id="confirm-new-password"
              v-model="confirmation"
              name="confirmation"
              type="password"
              autocomplete="new-password"
              required
              :disabled="busy"
              :aria-invalid="submitted && !!errors.confirmation"
              :aria-describedby="
                submitted && errors.confirmation ? 'confirm-new-password-error' : undefined
              "
            />
            <p
              v-if="submitted && errors.confirmation"
              id="confirm-new-password-error"
              class="auth-field-error"
              role="alert"
            >
              {{ errors.confirmation }}
            </p>
          </div>
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="password-change-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'passwordChange.submit') }}
      </button>
    </template>
  </Modal>
</template>
