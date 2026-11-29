<script setup lang="ts">
import { computed, ref } from 'vue'
import { claudeUrl, codexUrl } from '../../accessSetup'
import { t } from '../../i18n'
import { showErrorToast, showSuccessToast } from '../../toast'
import Icon from '../Icon.vue'
import Modal from '../Modal.vue'

type Protocol = 'openai' | 'anthropic'
type Endpoint = { method: 'GET' | 'POST'; path: string; description: string }

const emit = defineEmits<{ close: [] }>()
const protocol = ref<Protocol>('openai')
const copied = ref(false)
const baseUrl = computed(() => (protocol.value === 'openai' ? codexUrl : claudeUrl))
const authHeader = computed(() =>
  protocol.value === 'openai' ? 'Authorization: Bearer <App Key>' : 'x-api-key: <App Key>',
)
// 接口路径相对于 Base URL：OpenAI 的 Base URL 已含 /v1，Anthropic 的 Base URL 已含 /anthropic。
const endpoints = computed<Endpoint[]>(() =>
  protocol.value === 'openai'
    ? [
        { method: 'GET', path: '/models', description: t('applications.apiModels') },
        {
          method: 'POST',
          path: '/chat/completions',
          description: t('applications.apiChat'),
        },
        { method: 'POST', path: '/responses', description: t('applications.apiResponses') },
        {
          method: 'POST',
          path: '/images/generations',
          description: t('applications.apiImages'),
        },
        { method: 'POST', path: '/embeddings', description: t('applications.apiEmbeddings') },
      ]
    : [
        {
          method: 'GET',
          path: '/v1/models',
          description: t('applications.apiModels'),
        },
        {
          method: 'POST',
          path: '/v1/messages',
          description: t('applications.apiMessages'),
        },
        {
          method: 'POST',
          path: '/v1/messages/count_tokens',
          description: t('applications.apiCountTokens'),
        },
      ],
)
const example = computed(() =>
  protocol.value === 'openai'
    ? [
        `curl '${codexUrl}/chat/completions'`,
        "-H 'Authorization: Bearer <App Key>'",
        "-H 'Content-Type: application/json'",
        `-d '{"model":"<model-code>","messages":[{"role":"user","content":"Hello"}]}'`,
      ].join(' ')
    : [
        `curl '${claudeUrl}/v1/messages'`,
        "-H 'x-api-key: <App Key>'",
        "-H 'anthropic-version: 2023-06-01'",
        "-H 'Content-Type: application/json'",
        `-d '{"model":"<model-code>","max_tokens":128,"messages":[{"role":"user","content":"Hello"}]}'`,
      ].join(' '),
)
function selectProtocol(value: Protocol) {
  protocol.value = value
  copied.value = false
}

function focusProtocol(value: Protocol) {
  selectProtocol(value)
  window.requestAnimationFrame(() =>
    document.querySelector<HTMLElement>(`#app-api-${value}-tab`)?.focus(),
  )
}

async function copyExample() {
  try {
    await navigator.clipboard.writeText(example.value)
    copied.value = true
    showSuccessToast(t('common.copied'))
  } catch {
    showErrorToast(t('common.copyFailed'))
  }
}
</script>

<template>
  <Modal
    wide
    :title="t('applications.apiDocsTitle')"
    description-id="app-api-docs-intro"
    @close="emit('close')"
  >
    <div class="api-docs">
      <p id="app-api-docs-intro" class="api-docs-intro">{{ t('applications.apiDocsIntro') }}</p>
      <div class="api-docs-tabs" role="tablist" :aria-label="t('applications.apiProtocol')">
        <button
          v-for="value in ['openai', 'anthropic'] as const"
          :id="`app-api-${value}-tab`"
          :key="value"
          type="button"
          role="tab"
          :aria-selected="protocol === value"
          aria-controls="app-api-docs-panel"
          :tabindex="protocol === value ? 0 : -1"
          :class="{ active: protocol === value }"
          @click="selectProtocol(value)"
          @keydown.right.prevent="focusProtocol('anthropic')"
          @keydown.left.prevent="focusProtocol('openai')"
          @keydown.home.prevent="focusProtocol('openai')"
          @keydown.end.prevent="focusProtocol('anthropic')"
        >
          {{ value === 'openai' ? 'OpenAI' : 'Anthropic' }}
        </button>
      </div>
      <div
        id="app-api-docs-panel"
        role="tabpanel"
        :aria-labelledby="`app-api-${protocol}-tab`"
        class="api-docs-panel"
      >
        <div class="api-docs-connection">
          <div>
            <span>{{ t('applications.apiBaseUrl') }}</span>
            <code>{{ baseUrl }}</code>
          </div>
          <div>
            <span>{{ t('applications.apiAuth') }}</span>
            <code>{{ authHeader }}</code>
          </div>
        </div>
        <p v-if="protocol === 'anthropic'" class="api-docs-note">
          {{ t('applications.apiAnthropicHeaders') }}
        </p>
        <h3>{{ t('applications.apiEndpoints') }}</h3>
        <div class="api-docs-endpoints">
          <div v-for="endpoint in endpoints" :key="endpoint.path" class="api-docs-endpoint">
            <span class="api-docs-method" :class="endpoint.method.toLowerCase()">{{
              endpoint.method
            }}</span>
            <code>{{ endpoint.path }}</code>
            <span>{{ endpoint.description }}</span>
          </div>
        </div>
        <p v-if="protocol === 'openai'" class="api-docs-note">
          {{ t('applications.apiOpenaiNote') }}
        </p>
        <div class="api-docs-example-head">
          <h3>{{ t('applications.apiExample') }}</h3>
          <button type="button" class="button subtle" @click="copyExample">
            <Icon :name="copied ? 'check' : 'copy'" :size="15" />
            {{ t(copied ? 'common.copied' : 'common.copy') }}
          </button>
        </div>
        <pre class="api-docs-example"><code>{{ example }}</code></pre>
        <p class="api-docs-note">{{ t('applications.apiExampleHint') }}</p>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.api-docs {
  display: grid;
  gap: 18px;
  min-width: 0;
}
.api-docs-intro,
.api-docs-note {
  margin: 0;
  color: var(--color-text-secondary);
  font-size: 13px;
  line-height: 1.65;
}
.api-docs-tabs {
  display: flex;
  gap: 6px;
  border-bottom: 1px solid var(--line);
}
.api-docs-tabs button {
  padding: 8px 16px;
  border: 0;
  border-bottom: 2px solid transparent;
  border-radius: 0;
  background: transparent;
  color: var(--color-text-secondary);
  font-weight: 600;
}
.api-docs-tabs button.active {
  border-bottom-color: var(--blue);
  color: var(--blue);
}
.api-docs-panel {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.api-docs-panel h3 {
  margin: 0;
  color: var(--color-text);
  font-size: var(--font-size-body);
}
.api-docs-connection {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.api-docs-connection > div {
  display: grid;
  gap: 8px;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: #f8fafc;
  font-size: 12px;
}
.api-docs-connection code,
.api-docs-endpoint code {
  overflow-wrap: anywhere;
  color: #29445d;
}
.api-docs-endpoints {
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
}
.api-docs-endpoint {
  display: grid;
  grid-template-columns: 52px minmax(170px, 1fr) minmax(160px, 1fr);
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  font-size: 12px;
}
.api-docs-endpoint + .api-docs-endpoint {
  border-top: 1px solid var(--line);
}
.api-docs-method {
  color: #336c58;
  font-size: 11px;
  font-weight: 700;
}
.api-docs-method.post {
  color: #3367a4;
}
.api-docs-example-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.api-docs-example-head button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
}
.api-docs-example {
  min-width: 0;
  max-width: 100%;
  margin: -8px 0 0;
  padding: 14px;
  border-radius: 8px;
  overflow-x: auto;
  background: #f5f8fb;
  color: #29445d;
  font:
    12px/1.7 Consolas,
    'SFMono-Regular',
    monospace;
}
@media (max-width: 640px) {
  .api-docs-connection {
    grid-template-columns: 1fr;
  }
  .api-docs-endpoint {
    grid-template-columns: 52px minmax(0, 1fr);
    gap: 4px 8px;
  }
  .api-docs-endpoint > span:last-child {
    grid-column: 2;
  }
}
</style>
