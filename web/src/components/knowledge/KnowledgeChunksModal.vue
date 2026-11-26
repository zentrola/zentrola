<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { errorText } from '../../api'
import { count } from '../../composables'
import { t } from '../../i18n'
import { knowledgeApi, type KnowledgeChunk } from '../../knowledge'
import Modal from '../Modal.vue'

// 查看文章或文件当前的切块（容器）：用于排查切块与向量化结果。
const props = defineProps<{ source: 'article' | 'file'; id: string; title: string }>()
const emit = defineEmits<{ close: [] }>()
const chunks = ref<KnowledgeChunk[]>([])
const loading = ref(true)
const error = ref('')
async function load() {
  loading.value = true
  error.value = ''
  try {
    chunks.value = await (props.source === 'article'
      ? knowledgeApi.articleChunks(props.id)
      : knowledgeApi.fileChunks(props.id))
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>
<template>
  <Modal :title="t('knowledge.chunks.title', { name: title })" wide @close="emit('close')">
    <p v-if="error" class="alert error" role="alert">
      {{ error }}<button class="text-button" @click="load">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="loading" class="kb-hint">{{ t('common.loading') }}</p>
    <p v-else-if="!chunks.length" class="kb-hint">{{ t('knowledge.chunks.empty') }}</p>
    <ol v-else class="kb-chunks">
      <li v-for="chunk in chunks" :key="chunk.id">
        <div class="kb-chunk-meta">
          <strong>#{{ chunk.seq + 1 }}</strong>
          <span v-if="chunk.headingPath">{{ chunk.headingPath }}</span>
          <span v-if="chunk.pageStart">{{
            chunk.pageStart === chunk.pageEnd
              ? t('knowledge.page', { page: chunk.pageStart })
              : t('knowledge.pages', {
                  start: chunk.pageStart,
                  end: chunk.pageEnd ?? chunk.pageStart,
                })
          }}</span>
          <span>{{ t('knowledge.chunks.tokens', { value: count(chunk.tokenCount) }) }}</span>
          <span :class="chunk.embedded ? 'kb-ok' : 'kb-failed'">{{
            t(chunk.embedded ? 'knowledge.chunks.embedded' : 'knowledge.chunks.notEmbedded')
          }}</span>
        </div>
        <pre class="kb-chunk-content">{{ chunk.content }}</pre>
      </li>
    </ol>
  </Modal>
</template>
