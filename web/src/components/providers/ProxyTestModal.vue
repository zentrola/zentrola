<script setup lang="ts">
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { normalizeURL, validURL } from '../../providerProxy'
import { defaultProxyTestURL, type ProxyTestTarget } from '../../providerProxyTest'
import { showErrorToast } from '../../toast'
import Modal from '../Modal.vue'

const props = defineProps<{
  // 表单中已填写的服务商接口地址，可一键填入。
  endpoints: ProxyTestTarget[]
  testing: boolean
}>()
const emit = defineEmits<{ close: []; test: [target: ProxyTestTarget] }>()

const url = ref(defaultProxyTestURL)
const shortcuts = computed(() => [
  ...new Set([defaultProxyTestURL, ...props.endpoints.map((item) => item.targetUrl)]),
])

function submit() {
  const input = url.value.trim()
  const targetUrl = normalizeURL(
    /^[a-z][a-z\d+.-]*:\/\//i.test(input) ? input : input && `https://${input}`,
  )
  // 只有服务商自己配置的私有网络地址才按私有网络访问，手动填写的网址一律按公网校验。
  const networkScope =
    props.endpoints.find((item) => item.targetUrl === targetUrl)?.networkScope ?? 'PUBLIC'
  if (!targetUrl || !validURL(targetUrl, true, networkScope)) {
    showErrorToast(t('providers.proxyTestURLInvalid'))
    return
  }
  url.value = targetUrl
  emit('test', { targetUrl, networkScope })
}
</script>

<template>
  <Modal :title="t('providers.proxyTest')" medium @close="emit('close')">
    <form id="proxy-test-form" class="proxy-test-form" novalidate @submit.prevent="submit">
      <label for="proxy-test-url">{{ t('providers.proxyTestURL') }}</label>
      <input
        id="proxy-test-url"
        v-model="url"
        type="url"
        autofocus
        autocomplete="off"
        spellcheck="false"
        :placeholder="defaultProxyTestURL"
        :readonly="testing"
      />
      <div
        class="proxy-test-shortcuts"
        role="group"
        :aria-label="t('providers.proxyTestQuickFill')"
      >
        <span>{{ t('providers.proxyTestQuickFill') }}</span>
        <button
          v-for="shortcut in shortcuts"
          :key="shortcut"
          type="button"
          class="button"
          :disabled="testing"
          @click="url = shortcut"
        >
          {{ shortcut }}
        </button>
      </div>
      <p class="proxy-test-hint">{{ t('providers.proxyTestHint') }}</p>
    </form>
    <template #footer>
      <button type="button" class="button" @click="emit('close')">{{ t('close') }}</button>
      <button type="submit" form="proxy-test-form" class="button primary" :disabled="testing">
        {{ t(testing ? 'providers.proxyTesting' : 'providers.proxyTestStart') }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.proxy-test-form {
  display: grid;
  gap: 10px;
}
.proxy-test-form > label {
  margin: 0;
}
.proxy-test-shortcuts {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  color: var(--color-text-secondary);
  font-size: var(--font-size-small);
}
.proxy-test-shortcuts .button {
  min-height: 28px;
  max-width: 100%;
  padding: 2px 10px;
  font-size: var(--font-size-small);
  overflow-wrap: anywhere;
  white-space: normal;
}
.proxy-test-hint {
  margin: 0;
  color: var(--color-text-secondary);
  font-size: var(--font-size-small);
  line-height: 1.5;
}
</style>
