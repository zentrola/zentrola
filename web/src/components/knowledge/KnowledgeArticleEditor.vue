<script setup lang="ts">
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import type { KnowledgeCategory } from '../../knowledge'
import { flattenCategories, markdownPreview, type ArticleForm } from '../../knowledgeRules'
import Modal from '../Modal.vue'

// 编写或修改文章（展示组件）：标题、分类、排序与 Markdown 正文，正文旁实时预览。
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
const tab = ref<'edit' | 'preview'>('edit')
const nodes = computed(() => flattenCategories(props.categories))
// 预览只渲染转义后的受限 Markdown，不解析链接、图片和 HTML。
const preview = computed(() => markdownPreview(props.form.content))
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
            <div class="kb-editor-tabs" role="tablist">
              <button
                type="button"
                role="tab"
                :aria-selected="tab === 'edit'"
                :class="{ active: tab === 'edit' }"
                @click="tab = 'edit'"
              >
                {{ t('knowledge.article.write') }}
              </button>
              <button
                type="button"
                role="tab"
                :aria-selected="tab === 'preview'"
                :class="{ active: tab === 'preview' }"
                @click="tab = 'preview'"
              >
                {{ t('knowledge.article.preview') }}
              </button>
            </div>
            <div class="kb-editor" :class="`show-${tab}`">
              <textarea
                id="kb-article-content"
                v-model="form.content"
                class="kb-editor-input"
                :placeholder="t('knowledge.article.contentPlaceholder')"
                required
                spellcheck="false"
                :disabled="busy"
              />
              <!-- eslint-disable-next-line vue/no-v-html -->
              <div
                class="kb-markdown kb-editor-preview"
                :aria-label="t('knowledge.article.preview')"
                v-html="preview"
              />
            </div>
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
