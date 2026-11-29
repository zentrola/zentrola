<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeCategory } from '../../knowledge'
import { maxCategoryDepth, type CategoryNode } from '../../knowledgeRules'
import Icon from '../Icon.vue'

const props = defineProps<{
  node: CategoryNode
  branches: ReadonlyMap<string | null, CategoryNode[]>
  expandedIds: ReadonlySet<string>
  selectedId: string
  busy: boolean
  countOf: (category: KnowledgeCategory) => number
}>()
const emit = defineEmits<{
  toggle: [id: string, open: boolean]
  select: [id: string]
  create: [parent: KnowledgeCategory]
  edit: [category: KnowledgeCategory]
  delete: [category: KnowledgeCategory]
}>()
const category = computed(() => props.node.category)
const children = computed(() => props.branches.get(category.value.id) ?? [])
const expanded = computed(() => props.expandedIds.has(category.value.id))
function addChild() {
  emit('toggle', category.value.id, true)
  emit('create', category.value)
}
</script>

<template>
  <li>
    <div class="kb-tree-row" :class="{ selected: selectedId === category.id }">
      <button
        v-if="children.length"
        type="button"
        class="icon-button kb-tree-toggle"
        :aria-expanded="expanded"
        :aria-label="
          t(expanded ? 'knowledge.tree.collapse' : 'knowledge.tree.expand', { name: category.name })
        "
        @click="emit('toggle', category.id, !expanded)"
      >
        <Icon name="arrow" :size="13" />
      </button>
      <span v-else class="kb-tree-toggle-spacer" aria-hidden="true"></span>
      <button
        type="button"
        class="kb-tree-name"
        :aria-pressed="selectedId === category.id"
        :title="category.name"
        @click="emit('select', category.id)"
      >
        <span>{{ category.name }}</span>
        <small>{{ countOf(category) }}</small>
      </button>
      <span class="kb-tree-actions">
        <button
          v-if="node.depth < maxCategoryDepth"
          type="button"
          class="icon-button"
          :disabled="busy"
          :aria-label="t('knowledge.category.createChildOf', { name: category.name })"
          :title="t('knowledge.category.createChild')"
          @click="addChild"
        >
          <Icon name="plus" :size="14" />
        </button>
        <button
          type="button"
          class="icon-button"
          :disabled="busy"
          :aria-label="t('knowledge.category.editOf', { name: category.name })"
          :title="t('knowledge.category.edit')"
          @click="emit('edit', category)"
        >
          <Icon name="edit" :size="14" />
        </button>
        <button
          type="button"
          class="icon-button"
          :disabled="busy"
          :aria-label="t('knowledge.category.deleteOf', { name: category.name })"
          :title="t('knowledge.category.delete')"
          @click="emit('delete', category)"
        >
          <Icon name="trash" :size="14" />
        </button>
      </span>
    </div>
    <ul v-if="children.length" v-show="expanded" class="kb-tree-branch" role="list">
      <KnowledgeCategoryNode
        v-for="child in children"
        :key="child.category.id"
        :node="child"
        :branches="branches"
        :expanded-ids="expandedIds"
        :selected-id="selectedId"
        :busy="busy"
        :count-of="countOf"
        @toggle="(id, open) => emit('toggle', id, open)"
        @select="emit('select', $event)"
        @create="emit('create', $event)"
        @edit="emit('edit', $event)"
        @delete="emit('delete', $event)"
      />
    </ul>
  </li>
</template>
