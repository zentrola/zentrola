<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import {
  isSocksProxyURL,
  maxProxyHeaders,
  splitProxyAddress,
  type ProxyHeaderDraft,
  type ProxyScheme,
} from '../../providerProxy'
import type { ProxyTestFeedback } from '../../providerProxyTest'
import Icon from '../Icon.vue'
import FieldHelp from '../FieldHelp.vue'
import ToggleSwitch from '../ToggleSwitch.vue'

export type ProxyDraft = {
  proxyEnabled: boolean
  proxyScheme: ProxyScheme
  proxyUrl: string
  proxyHeaders: ProxyHeaderDraft[]
}

// draft 由父组件持有的响应式对象，编辑器直接修改其字段。
const props = defineProps<{
  draft: ProxyDraft
  busy: boolean
  // 已保存代理用户名或密码时，说明如何沿用、修改或删除。
  savedCredentials: boolean
  // 测试需要访问服务商接口地址，未填写时不可用。
  canTest: boolean
  testing: boolean
  feedback: ProxyTestFeedback | null
}>()
const emit = defineEmits<{ test: [] }>()
const draft = computed(() => props.draft)

const proxyAddress = computed({
  get: () => splitProxyAddress(draft.value.proxyUrl, draft.value.proxyScheme).address,
  set: (value: string) => {
    const parsed = splitProxyAddress(value, draft.value.proxyScheme)
    draft.value.proxyScheme = parsed.scheme
    draft.value.proxyUrl = `${parsed.scheme}://${parsed.address}`
  },
})

function changeScheme(event: Event) {
  const scheme = (event.target as HTMLSelectElement).value as ProxyScheme
  const address = proxyAddress.value
  draft.value.proxyScheme = scheme
  draft.value.proxyUrl = `${scheme}://${address}`
}

function addHeader() {
  if (draft.value.proxyHeaders.length >= maxProxyHeaders) return
  draft.value.proxyHeaders.push({ key: '', value: '', configured: false, originalKey: '' })
}

function removeHeader(index: number) {
  draft.value.proxyHeaders.splice(index, 1)
}
</script>

<template>
  <div class="provider-field-row proxy-switch-row">
    <label class="provider-field-label" for="provider-proxy-enabled">{{
      t('providers.proxyEnabled')
    }}</label>
    <div class="provider-field-control proxy-switch-field">
      <ToggleSwitch
        id="provider-proxy-enabled"
        v-model="draft.proxyEnabled"
        :aria-label="t('providers.proxyEnabled')"
        :title="t('providers.proxyHint')"
        :disabled="busy"
      />
    </div>
  </div>
  <div v-if="draft.proxyEnabled" class="proxy-fields">
    <div class="provider-field-row proxy-url-row">
      <div class="provider-field-label proxy-url-label">
        <label for="provider-proxy-url">{{ t('providers.proxyUrl') }}</label>
        <FieldHelp
          :text="
            isSocksProxyURL(draft.proxyUrl)
              ? `${t('providers.proxyUrlCredentialHint')} · ${t('providers.socksProxyHint')}`
              : t('providers.proxyUrlCredentialHint')
          "
        />
      </div>
      <div class="provider-field-control proxy-url-control">
        <select
          id="provider-proxy-scheme"
          :value="draft.proxyScheme"
          :aria-label="t('providers.proxyProtocol')"
          :disabled="busy"
          @change="changeScheme"
        >
          <option value="http">HTTP</option>
          <option value="https">HTTPS</option>
          <option value="socks5">SOCKS5</option>
          <option value="socks5h">SOCKS5H</option>
        </select>
        <input
          id="provider-proxy-url"
          v-model="proxyAddress"
          type="text"
          placeholder="username:password@proxy.example.com:1080"
          autocomplete="off"
          spellcheck="false"
          :disabled="busy"
        />
        <button
          type="button"
          class="button"
          :disabled="busy || testing || !canTest"
          :title="t(canTest ? 'providers.proxyTestHint' : 'providers.proxyTestEndpointRequired')"
          @click="emit('test')"
        >
          {{ t(testing ? 'providers.proxyTesting' : 'providers.proxyTest') }}
        </button>
        <p v-if="savedCredentials" class="proxy-url-note">
          {{ t('providers.proxyCredentialKeepHint') }}
        </p>
        <p class="proxy-url-note" role="status" :class="feedback && `is-${feedback.tone}`">
          {{ feedback?.text }}
        </p>
      </div>
    </div>
    <template v-if="!isSocksProxyURL(draft.proxyUrl)">
      <div class="proxy-headers-head">
        <div>
          <strong>{{ t('providers.proxyHeaders') }}</strong>
          <FieldHelp :text="t('providers.proxyHeadersHint')" symbol="!" />
        </div>
        <button
          type="button"
          class="button compact"
          :disabled="busy || draft.proxyHeaders.length >= maxProxyHeaders"
          @click="addHeader"
        >
          <Icon name="plus" :size="15" />{{ t('providers.addProxyHeader') }}
        </button>
      </div>
      <div v-if="draft.proxyHeaders.length" class="proxy-header-list">
        <div v-for="(header, index) in draft.proxyHeaders" :key="index" class="proxy-header-row">
          <label class="proxy-header-field">
            <span>{{ t('providers.proxyHeaderKey') }}</span>
            <input
              v-model="header.key"
              spellcheck="false"
              maxlength="128"
              :disabled="busy"
              placeholder="Proxy-Authorization"
            />
          </label>
          <label class="proxy-header-field">
            <span>{{ t('providers.proxyHeaderValue') }}</span>
            <input
              v-model="header.value"
              type="text"
              autocomplete="off"
              spellcheck="false"
              :disabled="busy"
              :placeholder="
                header.configured
                  ? t('providers.proxyHeaderValueConfigured')
                  : t('providers.proxyHeaderValuePlaceholder')
              "
            />
          </label>
          <button
            type="button"
            class="icon-button proxy-header-remove"
            :disabled="busy"
            :aria-label="t('providers.removeProxyHeader', { index: index + 1 })"
            :title="t('common.remove')"
            @click="removeHeader(index)"
          >
            <Icon name="trash" :size="17" />
          </button>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.provider-field-row {
  display: grid;
  grid-template-columns: var(--provider-field-label-width) minmax(0, 1fr);
  align-items: start;
  gap: var(--form-label-gap);
}
.provider-field-label {
  display: block;
  margin: 0;
  padding-top: var(--form-label-offset);
  color: var(--color-text-secondary);
  font-size: var(--font-size-body);
  font-weight: 500;
  line-height: 1.4;
  text-align: right;
}
.provider-field-control {
  min-width: 0;
}
.proxy-switch-row {
  align-items: center;
  grid-column: 1 / -1;
  grid-template-columns: subgrid;
}
.proxy-switch-row .provider-field-label {
  padding-top: 0;
  text-align: left;
}
.proxy-switch-field {
  display: flex;
  align-items: center;
  min-height: var(--control-height);
}
.proxy-fields {
  display: grid;
  grid-column: 1 / -1;
  grid-template-columns: subgrid;
  gap: 12px 0;
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px solid var(--color-border);
}
.proxy-fields > label {
  margin: 0;
}
.proxy-url-row {
  grid-column: 1 / -1;
  grid-template-columns: subgrid;
}
.proxy-url-row .provider-field-label {
  text-align: left;
}
.proxy-url-label {
  display: flex;
  align-items: center;
  gap: 5px;
}
.proxy-url-label > label {
  margin: 0;
  font: inherit;
}
.proxy-url-control {
  display: grid;
  grid-template-columns: 124px minmax(0, 1fr) auto;
  gap: 8px;
}
.proxy-url-note {
  grid-column: 1 / -1;
  margin: 0;
  color: var(--color-text-secondary);
  font-size: var(--font-size-small);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.proxy-url-note:empty {
  display: none;
}
.proxy-url-note.is-success {
  color: #27845a;
}
.proxy-url-note.is-warning {
  color: var(--color-warning-text);
}
.proxy-url-note.is-error {
  color: var(--color-danger);
}
.proxy-headers-head {
  display: flex;
  grid-column: 1 / -1;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}
.proxy-headers-head > div {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 5px;
}
.proxy-headers-head strong {
  color: var(--color-text);
  font-size: 13px;
}
.button.compact {
  min-height: 34px;
  padding: 6px 11px;
  font-size: 12px;
}
.proxy-header-list {
  display: grid;
  grid-column: 1 / -1;
  grid-template-columns: subgrid;
  column-gap: var(--form-label-gap);
  row-gap: 9px;
}
.proxy-header-row {
  display: grid;
  grid-column: 2;
  grid-template-columns: minmax(100px, 0.7fr) minmax(160px, 1.3fr) 36px;
  align-items: end;
  gap: 10px;
}
.proxy-header-row label:nth-child(2) {
  grid-column: 2;
}
.proxy-header-remove {
  grid-column: 3;
}
.proxy-header-row label {
  min-width: 0;
  margin: 0;
}
.proxy-header-field {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: center;
  gap: 8px;
}
.proxy-header-field > span {
  display: block;
  margin: 0;
  color: #60788d;
  font-size: 11px;
  font-weight: 600;
}
.proxy-header-remove {
  width: var(--control-height);
  height: var(--control-height);
  color: var(--color-danger);
}
.proxy-header-remove:hover:not(:disabled) {
  color: #8f2f35;
}
@media (max-width: 760px) {
  .provider-toolbar-actions .button {
    flex: 1;
  }
  .provider-field-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .provider-field-label {
    padding-top: 0;
    text-align: left;
  }
  .proxy-editor,
  .proxy-fields,
  .proxy-header-list {
    grid-template-columns: minmax(0, 1fr);
  }
  .proxy-switch-row {
    grid-column: 1;
    grid-template-columns: auto 40px;
    gap: 12px;
  }
  .proxy-url-row {
    grid-column: 1;
    grid-template-columns: minmax(0, 1fr);
  }
  .proxy-url-control {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .proxy-url-control > select {
    grid-column: 1 / -1;
  }
  .proxy-headers-head {
    align-items: stretch;
    flex-direction: column;
    gap: 8px;
  }
  .proxy-headers-head > div {
    flex-wrap: wrap;
  }
  .proxy-headers-head .button {
    align-self: flex-start;
  }
  .proxy-header-row {
    grid-column: 1;
    grid-template-columns: minmax(0, 1fr) 36px;
  }
  .proxy-header-row label:nth-child(2) {
    grid-column: 1;
  }
  .proxy-header-remove {
    grid-column: 2;
    grid-row: 1 / span 2;
    align-self: center;
  }
}
</style>
