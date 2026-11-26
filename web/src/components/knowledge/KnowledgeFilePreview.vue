<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { errorText } from '../../api'
import { t } from '../../i18n'
import { knowledgeApi, type KnowledgeFile, type KnowledgeFileDetail } from '../../knowledge'
import Modal from '../Modal.vue'

// 只读预览文件解析出的文字（容器）。PDF 按页展示；尚未解析时提示稍后再看。
const props = defineProps<{ file: KnowledgeFile }>()
const emit = defineEmits<{ close: []; download: [file: KnowledgeFile] }>()
const detail = ref<KnowledgeFileDetail | null>(null)
const loading = ref(true)
const error = ref('')
async function load() {
  loading.value = true
  error.value = ''
  try {
    detail.value = await knowledgeApi.getFile(props.file.id)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
  }
}
const pages = computed(() => detail.value?.content?.split('\f') ?? [])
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
        <section v-for="(text, index) in pages" :key="index" class="kb-preview-page">
          <h3>{{ t('knowledge.page', { page: index + 1 }) }}</h3>
          <pre>{{ text }}</pre>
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
