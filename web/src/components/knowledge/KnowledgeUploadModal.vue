<script setup lang="ts">
import { computed, ref } from 'vue'
import { useAction } from '../../composables'
import { t } from '../../i18n'
import { knowledgeApi, type KnowledgeCategory, type UploadItem } from '../../knowledge'
import {
  byteSize,
  duplicateIndexes,
  flattenCategories,
  replaceResults,
  uploadAccept,
} from '../../knowledgeRules'
import { codeText } from '../../i18n'
import Icon from '../Icon.vue'
import Modal from '../Modal.vue'

// 上传文件（容器）：选择或拖入多个文件、指定分类后上传，逐个展示结果；同一知识库已有相同内容的文件
// 默认不保存，确认后再带 allowDuplicate 上传这些文件。
const props = defineProps<{
  knowledgeBaseId: string
  categories: KnowledgeCategory[]
  categoryId: string
}>()
const emit = defineEmits<{ close: []; uploaded: [] }>()
const { busy, run } = useAction()
const chosen = ref<File[]>([])
const categoryId = ref(props.categoryId)
const results = ref<UploadItem[] | null>(null)
// submitted 与 results 按下标对应：results[i] 是 submitted[i] 的上传结果。
const submitted = ref<File[]>([])
const dragging = ref(false)
const nodes = computed(() => flattenCategories(props.categories))
const duplicates = computed(() =>
  (results.value ?? []).filter((item) => item.outcome === 'DUPLICATE'),
)

function add(list: FileList | null) {
  if (!list) return
  const names = new Set(chosen.value.map((file) => `${file.name}:${file.size}`))
  for (const file of Array.from(list)) {
    if (!names.has(`${file.name}:${file.size}`)) chosen.value.push(file)
  }
  results.value = null
}
function onDrop(event: DragEvent) {
  dragging.value = false
  add(event.dataTransfer?.files ?? null)
}
function remove(index: number) {
  chosen.value.splice(index, 1)
}
function send(files: File[], allowDuplicate: boolean) {
  return knowledgeApi.uploadFiles(props.knowledgeBaseId, files, {
    categoryId: categoryId.value || null,
    allowDuplicate,
  })
}
function uploadAll() {
  void run(async () => {
    const files = [...chosen.value]
    const response = await send(files, false)
    submitted.value = files
    results.value = response.items
    if (response.items.some((item) => item.outcome === 'CREATED')) emit('uploaded')
  })
}
// 只重传结果为“重复”的那几个文件，并按下标用新结果替换；同名但内容不同的文件不受影响。
function uploadDuplicates() {
  const current = results.value
  if (!current) return
  const indexes = duplicateIndexes(current)
  void run(async () => {
    const response = await send(
      indexes.map((index) => submitted.value[index]),
      true,
    )
    results.value = replaceResults(current, indexes, response.items)
    if (response.items.some((item) => item.outcome === 'CREATED')) emit('uploaded')
  })
}
function resultText(item: UploadItem) {
  if (item.outcome === 'CREATED') return t('knowledge.upload.created')
  if (item.outcome === 'DUPLICATE')
    return t('knowledge.upload.duplicate', { name: item.duplicates[0]?.title ?? '-' })
  return item.error ? codeText('errors', item.error.code, item.error.message) : t('errors.UNKNOWN')
}
</script>
<template>
  <Modal :title="t('knowledge.upload.title')" :busy="busy" medium @close="emit('close')">
    <div class="kb-form">
      <div class="kb-form-row">
        <label class="kb-form-label" for="kb-upload-category">{{
          t('knowledge.category.label')
        }}</label>
        <div class="kb-form-control">
          <select id="kb-upload-category" v-model="categoryId" :disabled="busy">
            <option value="">{{ t('knowledge.category.none') }}</option>
            <option v-for="node in nodes" :key="node.category.id" :value="node.category.id">
              {{ '　'.repeat(node.depth - 1) + node.category.name }}
            </option>
          </select>
        </div>
      </div>
      <label
        class="kb-dropzone"
        :class="{ dragging }"
        @dragover.prevent="dragging = true"
        @dragleave="dragging = false"
        @drop.prevent="onDrop"
      >
        <Icon name="upload" :size="28" />
        <span>{{ t('knowledge.upload.drop') }}</span>
        <small>{{ t('knowledge.upload.hint') }}</small>
        <input
          type="file"
          multiple
          :accept="uploadAccept"
          :aria-label="t('knowledge.upload.choose')"
          :disabled="busy"
          @change="
            add(($event.target as HTMLInputElement).files)
            ;($event.target as HTMLInputElement).value = ''
          "
        />
      </label>
      <ul v-if="chosen.length && !results" class="kb-upload-list">
        <li v-for="(file, index) in chosen" :key="`${file.name}:${file.size}`">
          <span>{{ file.name }}</span>
          <small>{{ byteSize(file.size) }}</small>
          <button
            type="button"
            class="icon-button"
            :disabled="busy"
            :aria-label="t('knowledge.upload.remove', { name: file.name })"
            @click="remove(index)"
          >
            <Icon name="close" :size="14" />
          </button>
        </li>
      </ul>
      <ul v-if="results" class="kb-upload-list" :aria-label="t('knowledge.upload.results')">
        <li
          v-for="(item, index) in results"
          :key="index"
          :class="`outcome-${item.outcome.toLowerCase()}`"
        >
          <span>{{ item.fileName || '-' }}</span>
          <small>{{ resultText(item) }}</small>
        </li>
      </ul>
      <p v-if="duplicates.length" class="alert" role="status">
        {{ t('knowledge.upload.duplicateHint', { count: duplicates.length }) }}
      </p>
    </div>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t(results ? 'close' : 'common.cancel') }}
      </button>
      <button
        v-if="duplicates.length"
        type="button"
        class="button"
        :disabled="busy"
        @click="uploadDuplicates"
      >
        {{ t('knowledge.upload.keepDuplicates') }}
      </button>
      <button
        v-if="!results"
        type="button"
        class="button primary"
        :disabled="busy || !chosen.length"
        @click="uploadAll"
      >
        {{
          t(busy ? 'knowledge.upload.uploading' : 'knowledge.upload.submit', {
            count: chosen.length,
          })
        }}
      </button>
    </template>
  </Modal>
</template>
