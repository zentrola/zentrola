<script setup lang="ts">
import { computed, inject } from 'vue'
import { t } from '../../i18n'
import { maxCategoryDepth, type CategoryNode } from '../../knowledgeRules'
import Icon from '../Icon.vue'
import { knowledgeTreeKey } from './knowledgeTreeContext'

const props = defineProps<{ node: CategoryNode }>()
const tree = inject(knowledgeTreeKey)!
const category = computed(() => props.node.category)
const children = computed(() => tree.branches.value.get(category.value.id) ?? [])
const expanded = computed(() => tree.expandedIds.value.has(category.value.id))
const selected = computed(() => tree.selectedId.value === category.value.id)
function addChild() {
  tree.setExpanded(category.value.id, true)
  tree.create(category.value)
}
</script>

<template>
  <li>
    <div class="kb-tree-row" :class="{ selected }">
      <button
        v-if="children.length"
        type="button"
        class="icon-button kb-tree-toggle"
        :aria-expanded="expanded"
        :aria-label="
          t(expanded ? 'knowledge.tree.collapse' : 'knowledge.tree.expand', { name: category.name })
        "
        @click="tree.setExpanded(category.id, !expanded)"
      >
        <Icon name="arrow" :size="13" />
      </button>
      <span v-else class="kb-tree-toggle-spacer" aria-hidden="true"></span>
      <button
        type="button"
        class="kb-tree-name"
        :aria-current="selected ? 'true' : undefined"
        :title="category.name"
        @click="tree.select(category.id)"
      >
        <span>{{ category.name }}</span>
        <small>{{ tree.countOf(category) }}</small>
      </button>
      <span class="kb-tree-actions">
        <button
          v-if="node.depth < maxCategoryDepth"
          type="button"
          class="icon-button"
          :disabled="tree.busy.value"
          :aria-label="t('knowledge.category.createChildOf', { name: category.name })"
          :title="t('knowledge.category.createChild')"
          @click="addChild"
        >
          <Icon name="plus" :size="14" />
        </button>
        <button
          type="button"
          class="icon-button"
          :disabled="tree.busy.value"
          :aria-label="t('knowledge.category.editOf', { name: category.name })"
          :title="t('knowledge.category.edit')"
          @click="tree.edit(category)"
        >
          <Icon name="edit" :size="14" />
        </button>
        <button
          type="button"
          class="icon-button"
          :disabled="tree.busy.value"
          :aria-label="t('knowledge.category.deleteOf', { name: category.name })"
          :title="t('knowledge.category.delete')"
          @click="tree.remove(category)"
        >
          <Icon name="trash" :size="14" />
        </button>
      </span>
    </div>
    <ul v-if="children.length" v-show="expanded" class="kb-tree-branch" role="list">
      <KnowledgeCategoryNode v-for="child in children" :key="child.category.id" :node="child" />
    </ul>
  </li>
</template>
