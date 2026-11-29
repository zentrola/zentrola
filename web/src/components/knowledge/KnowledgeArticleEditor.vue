<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeCategory } from '../../knowledge'
import { flattenCategories, type ArticleForm } from '../../knowledgeRules'
import Modal from '../Modal.vue'

// 编写或修改文章（展示组件）：标题、分类、排序与 Markdown 正文。不做渲染预览：正文给切块与模型使用，
// 实际结构以后端切块结果为准，在列表的切块查看中确认。
// contentChanged 为 true 时提示保存后会重新处理。
const props = defineProps<{
  editing: boolean
  form: ArticleForm
  categories: KnowledgeCategory[]
  loading: boolean
  contentChanged: boolean
  busy: boolean
}>()
const emit = defineEmits<{ close: []; submit: [] }>()
const nodes = computed(() => flattenCategories(props.categories))
</script>
<template>
  <Modal
    :title="t(editing ? 'knowledge.article.edit' : 'knowledge.article.create')"
    :busy="busy"
    wide
    @close="emit('close')"
  >
    <p v-if="loading" class="kb-hint">{{ t('common.loading') }}</p>
    <form
      v-else
      id="kb-article-form"
      class="kb-form kb-article-form"
      @submit.prevent="emit('submit')"
    >
      <div class="form-rows">
        <div class="form-row">
          <label class="form-row-label required-label" for="kb-article-title">{{
            t('knowledge.article.title')
          }}</label>
          <div class="form-row-control">
            <input id="kb-article-title" v-model="form.title" required :disabled="busy" autofocus />
          </div>
        </div>
        <div class="form-row">
          <label class="form-row-label" for="kb-article-category">{{
            t('knowledge.category.label')
          }}</label>
          <div class="form-row-control">
            <select id="kb-article-category" v-model="form.categoryId" :disabled="busy">
              <option value="">{{ t('knowledge.category.none') }}</option>
              <option v-for="node in nodes" :key="node.category.id" :value="node.category.id">
                {{ '　'.repeat(node.depth - 1) + node.category.name }}
              </option>
            </select>
          </div>
        </div>
        <div class="form-row">
          <label class="form-row-label" for="kb-article-sort">{{ t('knowledge.sortOrder') }}</label>
          <div class="form-row-control">
            <input
              id="kb-article-sort"
              v-model="form.sortOrder"
              inputmode="numeric"
              :disabled="busy"
            />
          </div>
        </div>
        <div class="form-row">
          <label class="form-row-label required-label" for="kb-article-content">{{
            t('knowledge.article.content')
          }}</label>
          <div class="form-row-control">
            <textarea
              id="kb-article-content"
              v-model="form.content"
              class="kb-editor-input"
              :placeholder="t('knowledge.article.contentPlaceholder')"
              aria-describedby="kb-article-content-hint"
              required
              spellcheck="false"
              :disabled="busy"
            />
            <p id="kb-article-content-hint" class="kb-hint">
              {{ t('knowledge.article.contentHint') }}
            </p>
          </div>
        </div>
      </div>
      <p v-if="contentChanged" class="alert" role="status">
        {{ t('knowledge.article.reprocessHint') }}
      </p>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button
        type="submit"
        form="kb-article-form"
        class="button primary"
        :disabled="busy || loading"
      >
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
</template>
