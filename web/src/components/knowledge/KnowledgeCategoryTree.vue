<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeCategory } from '../../knowledge'
import { flattenCategories, maxCategoryDepth } from '../../knowledgeRules'
import Icon from '../Icon.vue'

// 分类树（展示组件）：点击名称选中，悬停或聚焦时显示新建子分类、编辑、删除。selectedId 为空表示“全部”。
const props = defineProps<{
  categories: KnowledgeCategory[]
  selectedId: string
  loading: boolean
  busy: boolean
  // 每个分类旁显示的数量：文章页显示文章数，文件页显示文件数。
  countOf: (category: KnowledgeCategory) => number
}>()
const emit = defineEmits<{
  select: [id: string]
  create: [parent: KnowledgeCategory | null]
  edit: [category: KnowledgeCategory]
  delete: [category: KnowledgeCategory]
}>()
const nodes = computed(() => flattenCategories(props.categories))
</script>
<template>
  <div class="kb-tree">
    <div class="kb-tree-head">
      <strong>{{ t('knowledge.category.title') }}</strong>
      <button
        type="button"
        class="icon-button"
        :disabled="busy || loading"
        :aria-label="t('knowledge.category.createRoot')"
        :title="t('knowledge.category.createRoot')"
        @click="emit('create', null)"
      >
        <Icon name="plus" :size="16" />
      </button>
    </div>
    <ul role="tree" :aria-label="t('knowledge.category.title')">
      <li role="treeitem" :aria-selected="!selectedId">
        <div class="kb-tree-row" :class="{ selected: !selectedId }">
          <button type="button" class="kb-tree-name" @click="emit('select', '')">
            {{ t('knowledge.category.all') }}
          </button>
        </div>
      </li>
      <li
        v-for="node in nodes"
        :key="node.category.id"
        role="treeitem"
        :aria-level="node.depth"
        :aria-selected="selectedId === node.category.id"
      >
        <div
          class="kb-tree-row"
          :class="{ selected: selectedId === node.category.id }"
          :style="{ paddingLeft: `${(node.depth - 1) * 16 + 8}px` }"
        >
          <button type="button" class="kb-tree-name" @click="emit('select', node.category.id)">
            <span>{{ node.category.name }}</span>
            <small>{{ countOf(node.category) }}</small>
          </button>
          <span class="kb-tree-actions">
            <button
              v-if="node.depth < maxCategoryDepth"
              type="button"
              class="icon-button"
              :disabled="busy"
              :aria-label="t('knowledge.category.createChildOf', { name: node.category.name })"
              :title="t('knowledge.category.createChild')"
              @click="emit('create', node.category)"
            >
              <Icon name="plus" :size="14" />
            </button>
            <button
              type="button"
              class="icon-button"
              :disabled="busy"
              :aria-label="t('knowledge.category.editOf', { name: node.category.name })"
              :title="t('knowledge.category.edit')"
              @click="emit('edit', node.category)"
            >
              <Icon name="edit" :size="14" />
            </button>
            <button
              type="button"
              class="icon-button"
              :disabled="busy"
              :aria-label="t('knowledge.category.deleteOf', { name: node.category.name })"
              :title="t('knowledge.category.delete')"
              @click="emit('delete', node.category)"
            >
              <Icon name="trash" :size="14" />
            </button>
          </span>
        </div>
      </li>
    </ul>
    <p v-if="loading" class="kb-hint">{{ t('common.loading') }}</p>
    <p v-else-if="!categories.length" class="kb-hint">{{ t('knowledge.category.empty') }}</p>
  </div>
</template>
