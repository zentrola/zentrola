<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { errorText } from '../../api'
import { count } from '../../composables'
import { t } from '../../i18n'
import {
  knowledgeApi,
  type KnowledgeFile,
  type KnowledgeFileDetail,
  type KnowledgeFilePage,
} from '../../knowledge'
import Modal from '../Modal.vue'

// 只读预览文件解析出的文字（容器）。PDF 按页展示，并标出每页文字的来源和未转写的原因；
// 尚未解析时提示稍后再看。逐页记录取不到时仍展示正文，只是不带来源。
const props = defineProps<{ file: KnowledgeFile }>()
const emit = defineEmits<{ close: []; download: [file: KnowledgeFile] }>()
const detail = ref<KnowledgeFileDetail | null>(null)
const pageInfo = ref<KnowledgeFilePage[]>([])
const loading = ref(true)
const error = ref('')
async function load() {
  loading.value = true
  error.value = ''
  const isPDF = props.file.fileType === 'PDF'
  const [fileResult, pagesResult] = await Promise.allSettled([
    knowledgeApi.getFile(props.file.id),
    isPDF ? knowledgeApi.filePages(props.file.id) : Promise.resolve([]),
  ])
  if (fileResult.status === 'fulfilled') detail.value = fileResult.value
  else error.value = errorText(fileResult.reason)
  pageInfo.value = pagesResult.status === 'fulfilled' ? pagesResult.value : []
  loading.value = false
}
const pages = computed(() => {
  const byNo = new Map(pageInfo.value.map((page) => [page.pageNo, page]))
  return (detail.value?.content?.split('\f') ?? []).map((text, index) => ({
    no: index + 1,
    text,
    info: byNo.get(index + 1),
  }))
})
const failedPages = computed(() => detail.value?.failedPageCount ?? 0)
// 调用了视觉模型的页面及其 Token 合计；上游没有返回用量的页面按 0 计。
const vision = computed(() => {
  const used = pageInfo.value.filter((page) => page.modelId)
  return {
    pages: used.length,
    input: used.reduce((sum, page) => sum + (page.inputTokens ?? 0), 0),
    output: used.reduce((sum, page) => sum + (page.outputTokens ?? 0), 0),
  }
})
function pageModel(page: KnowledgeFilePage) {
  return t('knowledge.file.pageModel', {
    model: page.modelName ?? page.modelCode ?? page.modelId ?? '-',
    input: page.inputTokens === null ? '-' : count(page.inputTokens),
    output: page.outputTokens === null ? '-' : count(page.outputTokens),
  })
}
onMounted(load)
</script>
<template>
  <Modal
    :title="t('knowledge.file.previewTitle', { name: file.title })"
    wide
    @close="emit('close')"
  >
    <p v-if="error" class="alert error" role="alert">
      {{ error }}<button class="text-button" @click="load">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="loading" class="kb-hint">{{ t('common.loading') }}</p>
    <p v-else-if="!detail?.content" class="kb-hint">
      {{
        t(file.status === 'FAILED' ? 'knowledge.file.notParsedFailed' : 'knowledge.file.notParsed')
      }}
    </p>
    <div v-else class="kb-preview">
      <template v-if="file.fileType === 'PDF'">
        <p v-if="failedPages > 0" class="alert warning" role="status">
          {{ t('knowledge.file.failedPages', { count: failedPages }) }}
        </p>
        <p v-if="vision.pages > 0" class="kb-hint">
          {{
            t('knowledge.file.visionTokens', {
              pages: vision.pages,
              input: count(vision.input),
              output: count(vision.output),
            })
          }}
        </p>
        <section v-for="page in pages" :key="page.no" class="kb-preview-page">
          <h3>
            {{ t('knowledge.page', { page: page.no }) }}
            <template v-if="page.info">
              <span class="kb-page-source">
                {{ t(`knowledge.file.pageSource.${page.info.source}`) }}
              </span>
              <span v-if="page.info.status === 'FAILED'" class="kb-item-status failed">
                <i aria-hidden="true"></i>{{ t('knowledge.file.pageFailed') }}
              </span>
            </template>
          </h3>
          <small v-if="page.info?.modelId" class="kb-page-model">{{ pageModel(page.info) }}</small>
          <small v-if="page.info?.lastError" class="kb-item-error">{{ page.info.lastError }}</small>
          <pre>{{ page.text || '-' }}</pre>
        </section>
      </template>
      <pre v-else>{{ detail.content }}</pre>
    </div>
    <template #footer>
      <button type="button" class="button" @click="emit('download', file)">
        {{ t('knowledge.file.download') }}
      </button>
      <button type="button" class="button primary" @click="emit('close')">{{ t('close') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.kb-page-model {
  display: block;
  color: var(--muted);
}
</style>
