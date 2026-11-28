<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeBase, KnowledgeCategory } from '../../knowledge'
import { flattenCategories, type CategoryNode } from '../../knowledgeRules'
import Icon from '../Icon.vue'
import KnowledgeCategoryNode from './KnowledgeCategoryNode.vue'

const props = defineProps<{
  bases: KnowledgeBase[]
  basesLoading: boolean
  selectedBaseId: string
  categories: KnowledgeCategory[]
  selectedId: string
  loading: boolean
  busy: boolean
  countOf: (category: KnowledgeCategory) => number
}>()
const emit = defineEmits<{
  selectBase: [id: string]
  select: [id: string]
  create: [parent: KnowledgeCategory | null]
  edit: [category: KnowledgeCategory]
  delete: [category: KnowledgeCategory]
}>()
const libraryOpen = ref(true)
watch(
  () => props.selectedBaseId,
  () => {
    libraryOpen.value = true
  },
)

const branches = computed(() => {
  const children = new Map<string | null, CategoryNode[]>()
  for (const node of flattenCategories(props.categories)) {
    const parent = node.depth === 1 ? null : node.category.parentId
    const siblings = children.get(parent)
    if (siblings) siblings.push(node)
    else children.set(parent, [node])
  }
  return children
})
const roots = computed(() => branches.value.get(null) ?? [])

function selectLibrary(id: string) {
  libraryOpen.value = true
  if (id === props.selectedBaseId) emit('select', '')
  else emit('selectBase', id)
}
function toggleLibrary(id: string) {
  if (id === props.selectedBaseId) libraryOpen.value = !libraryOpen.value
  else selectLibrary(id)
}
function createRoot() {
  libraryOpen.value = true
  emit('create', null)
}
</script>

<template>
  <nav class="kb-tree" :aria-label="t('knowledge.base.picker')">
    <h2 class="kb-tree-heading">{{ t('knowledge.base.picker') }}</h2>
    <p v-if="!bases.length" class="kb-hint">
      {{ t(basesLoading ? 'common.loading' : 'knowledge.base.none') }}
    </p>
    <ul v-else class="kb-tree-libraries" role="list">
      <li v-for="base in bases" :key="base.id">
        <div
          class="kb-tree-row kb-tree-library"
          :class="{ selected: base.id === selectedBaseId && !selectedId }"
        >
          <button
            type="button"
            class="icon-button kb-tree-toggle"
            :aria-expanded="base.id === selectedBaseId && libraryOpen"
            :aria-label="
              t(
                base.id === selectedBaseId && libraryOpen
                  ? 'knowledge.tree.collapse'
                  : 'knowledge.tree.expand',
                { name: base.name },
              )
            "
            @click="toggleLibrary(base.id)"
          >
            <Icon name="arrow" :size="13" />
          </button>
          <button
            type="button"
            class="kb-tree-name"
            :aria-pressed="base.id === selectedBaseId && !selectedId"
            :title="base.name"
            @click="selectLibrary(base.id)"
          >
            <Icon name="knowledgeBases" :size="16" />
            <span>{{ base.name }}</span>
          </button>
          <button
            v-if="base.id === selectedBaseId"
            type="button"
            class="icon-button kb-tree-root-action"
            :disabled="busy || loading"
            :aria-label="t('knowledge.category.createRoot')"
            :title="t('knowledge.category.createRoot')"
            @click="createRoot"
          >
            <Icon name="plus" :size="16" />
          </button>
        </div>
        <div v-if="base.id === selectedBaseId" v-show="libraryOpen" class="kb-tree-branch">
          <p v-if="loading" class="kb-hint">{{ t('common.loading') }}</p>
          <p v-else-if="!roots.length" class="kb-hint">{{ t('knowledge.category.empty') }}</p>
          <ul v-else role="list">
            <KnowledgeCategoryNode
              v-for="node in roots"
              :key="node.category.id"
              :node="node"
              :branches="branches"
              :selected-id="selectedId"
              :busy="busy"
              :count-of="countOf"
              @select="emit('select', $event)"
              @create="emit('create', $event)"
              @edit="emit('edit', $event)"
              @delete="emit('delete', $event)"
            />
          </ul>
        </div>
      </li>
    </ul>
  </nav>
</template>
