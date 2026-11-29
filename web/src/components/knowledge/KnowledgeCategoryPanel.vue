<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useAction } from '../../composables'
import { t } from '../../i18n'
import { knowledgeApi, type KnowledgeBase, type KnowledgeCategory } from '../../knowledge'
import { parentOptions, validCategoryName, validSortOrder } from '../../knowledgeRules'
import { showErrorToast, showSuccessToast } from '../../toast'
import ConfirmDialog from '../ConfirmDialog.vue'
import FieldHelp from '../FieldHelp.vue'
import Modal from '../Modal.vue'
import KnowledgeLibraryTree from './KnowledgeLibraryTree.vue'

// 文章页与文件页共用的知识库导航及分类维护。
const props = defineProps<{
  bases: KnowledgeBase[]
  basesLoading: boolean
  knowledgeBaseId: string
  categories: KnowledgeCategory[]
  selectedId: string
  loading: boolean
  countOf: (category: KnowledgeCategory) => number
}>()
const emit = defineEmits<{ selectBase: [id: string]; select: [id: string]; changed: [] }>()
const { busy, run } = useAction()

const editing = ref(false)
const editTarget = ref<KnowledgeCategory | null>(null)
const form = reactive({ name: '', parentId: '', sortOrder: '0' })
const options = computed(() => parentOptions(props.categories, editTarget.value))
function openCreate(parent: KnowledgeCategory | null) {
  editTarget.value = null
  Object.assign(form, { name: '', parentId: parent?.id ?? '', sortOrder: '0' })
  editing.value = true
}
function openEdit(category: KnowledgeCategory) {
  editTarget.value = category
  Object.assign(form, {
    name: category.name,
    parentId: category.parentId ?? '',
    sortOrder: String(category.sortOrder),
  })
  editing.value = true
}
function save() {
  const name = form.name.trim()
  if (!validCategoryName(name)) return showErrorToast(t('knowledge.errors.categoryName'))
  if (!validSortOrder(form.sortOrder)) return showErrorToast(t('knowledge.errors.sortOrder'))
  const body = { name, parentId: form.parentId || null, sortOrder: Number(form.sortOrder) }
  const target = editTarget.value
  void run(async () => {
    if (target) await knowledgeApi.updateCategory(target.id, body)
    else await knowledgeApi.createCategory(props.knowledgeBaseId, body)
    editing.value = false
    showSuccessToast(t('common.saved'))
    emit('changed')
  })
}

const deleteTarget = ref<KnowledgeCategory | null>(null)
function confirmDelete() {
  const target = deleteTarget.value
  if (!target) return
  void run(async () => {
    await knowledgeApi.deleteCategory(target.id)
    deleteTarget.value = null
    if (props.selectedId === target.id) emit('select', '')
    emit('changed')
  })
}
</script>
<template>
  <KnowledgeLibraryTree
    :bases="bases"
    :bases-loading="basesLoading"
    :selected-base-id="knowledgeBaseId"
    :categories="categories"
    :selected-id="selectedId"
    :loading="loading"
    :busy="busy || !knowledgeBaseId"
    :count-of="countOf"
    @select-base="emit('selectBase', $event)"
    @select="emit('select', $event)"
    @create="openCreate"
    @edit="openEdit"
    @delete="deleteTarget = $event"
  />
  <Modal
    v-if="editing"
    :title="t(editTarget ? 'knowledge.category.edit' : 'knowledge.category.create')"
    :busy="busy"
    medium
    @close="editing = false"
  >
    <form id="kb-category-form" class="kb-form" @submit.prevent="save">
      <div class="kb-form-row">
        <label class="kb-form-label required-label" for="kb-category-name">{{
          t('knowledge.category.name')
        }}</label>
        <div class="kb-form-control">
          <input id="kb-category-name" v-model="form.name" required :disabled="busy" autofocus />
        </div>
      </div>
      <div class="kb-form-row">
        <div class="kb-form-label form-label-with-help">
          <label for="kb-category-parent">{{ t('knowledge.category.parent') }}</label>
          <FieldHelp :text="t('knowledge.category.parentHint')" symbol="!" />
        </div>
        <div class="kb-form-control">
          <select id="kb-category-parent" v-model="form.parentId" :disabled="busy">
            <option value="">{{ t('knowledge.category.rootLevel') }}</option>
            <option v-for="node in options" :key="node.category.id" :value="node.category.id">
              {{ '　'.repeat(node.depth - 1) + node.category.name }}
            </option>
          </select>
        </div>
      </div>
      <div class="kb-form-row">
        <div class="kb-form-label form-label-with-help">
          <label for="kb-category-sort">{{ t('knowledge.sortOrder') }}</label>
          <FieldHelp :text="t('knowledge.sortOrderHint')" symbol="!" />
        </div>
        <div class="kb-form-control">
          <input
            id="kb-category-sort"
            v-model="form.sortOrder"
            inputmode="numeric"
            :disabled="busy"
          />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="editing = false">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="kb-category-form" class="button primary" :disabled="busy">
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
  <ConfirmDialog
    v-if="deleteTarget"
    :title="t('knowledge.category.deleteTitle')"
    :message="t('knowledge.category.deleteQuestion', { name: deleteTarget.name })"
    :hint="t('knowledge.category.deleteConsequence')"
    :confirm-label="t('knowledge.category.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTarget = null"
    @confirm="confirmDelete"
  />
</template>
