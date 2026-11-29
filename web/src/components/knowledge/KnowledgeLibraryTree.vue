<script setup lang="ts">
import { computed, provide, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeBase, KnowledgeCategory } from '../../knowledge'
import { flattenCategories, type CategoryNode } from '../../knowledgeRules'
import Icon from '../Icon.vue'
import KnowledgeCategoryNode from './KnowledgeCategoryNode.vue'
import { knowledgeTreeKey } from './knowledgeTreeContext'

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
// 展开状态放在树的外层：刷新分类时节点会重新渲染，状态不能跟着节点丢失。
const expandedIds = ref(new Set<string>())
watch(
  () => props.selectedBaseId,
  () => {
    libraryOpen.value = true
    expandedIds.value = new Set()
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
// 只有还没有分类可显示时才显示加载提示，刷新时保留已有的树。
const showLoading = computed(() => props.loading && !roots.value.length)

function setExpanded(id: string, open: boolean) {
  if (expandedIds.value.has(id) === open) return
  const next = new Set(expandedIds.value)
  if (open) next.add(id)
  else next.delete(id)
  expandedIds.value = next
}
provide(knowledgeTreeKey, {
  branches,
  expandedIds,
  selectedId: computed(() => props.selectedId),
  busy: computed(() => props.busy),
  countOf: (category) => props.countOf(category),
  setExpanded,
  select: (id) => emit('select', id),
  create: (parent) => emit('create', parent),
  edit: (category) => emit('edit', category),
  remove: (category) => emit('delete', category),
})
// 选中的分类（例如从地址栏或筛选进入）展开到可见。
watch(
  () => [props.selectedId, props.categories] as const,
  ([id, categories]) => {
    if (!id) return
    const parents = new Map(categories.map((category) => [category.id, category.parentId]))
    const next = new Set(expandedIds.value)
    let parent = parents.get(id)
    for (let steps = 0; parent && steps < categories.length; steps++) {
      next.add(parent)
      parent = parents.get(parent)
    }
    if (next.size !== expandedIds.value.size) expandedIds.value = next
  },
  { immediate: true },
)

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
            :aria-current="base.id === selectedBaseId && !selectedId ? 'true' : undefined"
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
          <p v-if="showLoading" class="kb-hint">{{ t('common.loading') }}</p>
          <p v-else-if="!roots.length" class="kb-hint">{{ t('knowledge.category.empty') }}</p>
          <ul v-else role="list">
            <KnowledgeCategoryNode v-for="node in roots" :key="node.category.id" :node="node" />
          </ul>
        </div>
      </li>
    </ul>
  </nav>
</template>
