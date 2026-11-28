<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useAction } from '../composables'
import { t } from '../i18n'
import { knowledgeApi, type SearchHit, type SearchResult } from '../knowledge'
import { flattenCategories, maxSearchQueryBytes, maxSearchTopK, utf8Bytes } from '../knowledgeRules'
import { useKnowledgeBaseSelection } from '../knowledgeSelection'
import { showErrorToast } from '../toast'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import KnowledgeBasePicker from '../components/knowledge/KnowledgeBasePicker.vue'

const selection = useKnowledgeBaseSelection()
const { bases, selectedId, selected, categories } = selection
const categoryId = ref('')
const query = ref('')
const topK = ref(5)
const result = ref<SearchResult | null>(null)
const { busy, run } = useAction()
const nodes = computed(() => flattenCategories(categories.value))
watch(selectedId, () => {
  categoryId.value = ''
  result.value = null
})

function search() {
  const text = query.value.trim()
  if (!text) return showErrorToast(t('knowledge.search.queryRequired'))
  if (utf8Bytes(text) > maxSearchQueryBytes)
    return showErrorToast(t('knowledge.search.queryTooLong'))
  const id = selectedId.value
  const category = categoryId.value
  void run(async () => {
    const response = await knowledgeApi.search(id, {
      query: text,
      categoryId: category || null,
      topK: topK.value,
    })
    // 检索期间切换了知识库或分类时丢弃这次结果，避免在新的条件下显示旧结果。
    if (selectedId.value === id && categoryId.value === category) result.value = response
  })
}
function location(hit: SearchHit) {
  const parts = [...hit.categoryPath]
  if (hit.headingPath) parts.push(hit.headingPath)
  if (hit.pageStart)
    parts.push(
      hit.pageStart === hit.pageEnd || !hit.pageEnd
        ? t('knowledge.page', { page: hit.pageStart })
        : t('knowledge.pages', { start: hit.pageStart, end: hit.pageEnd }),
    )
  return parts.join(' · ')
}
onMounted(() => void selection.loadBases())
</script>
<template>
  <PageHeader name="knowledgeSearch" />
  <section class="panel">
    <form class="kb-search-form" @submit.prevent="search">
      <div class="kb-search-filters">
        <KnowledgeBasePicker
          v-model="selectedId"
          :bases="bases"
          :loading="selection.loading.value"
        />
        <label class="kb-picker">
          <span>{{ t('knowledge.category.label') }}</span>
          <select
            v-model="categoryId"
            :aria-label="t('knowledge.category.label')"
            :disabled="!selectedId"
          >
            <option value="">{{ t('knowledge.category.all') }}</option>
            <option v-for="node in nodes" :key="node.category.id" :value="node.category.id">
              {{ '　'.repeat(node.depth - 1) + node.category.name }}
            </option>
          </select>
        </label>
        <label class="kb-picker kb-picker-narrow">
          <span>{{ t('knowledge.search.topK') }}</span>
          <select v-model.number="topK" :aria-label="t('knowledge.search.topK')">
            <option v-for="value in [3, 5, 10, maxSearchTopK]" :key="value" :value="value">
              {{ value }}
            </option>
          </select>
        </label>
      </div>
      <div class="kb-search-box">
        <textarea
          v-model="query"
          rows="2"
          :aria-label="t('knowledge.search.query')"
          :placeholder="t('knowledge.search.placeholder')"
          :disabled="!selectedId"
          @keydown.enter.exact.prevent="search"
        />
        <button
          type="submit"
          class="button primary"
          :disabled="busy || !selectedId || selected?.status === 'DISABLED'"
        >
          <Icon name="knowledgeSearch" :size="18" />{{
            t(busy ? 'knowledge.search.searching' : 'knowledge.search.action')
          }}
        </button>
      </div>
      <p v-if="selected?.status === 'DISABLED'" class="alert" role="status">
        {{ t('knowledge.search.disabled') }}
      </p>
      <p v-if="selection.error.value" class="alert error" role="alert">
        {{ selection.error.value
        }}<button type="button" class="text-button" @click="selection.loadBases">
          {{ t('common.retry') }}
        </button>
      </p>
    </form>
    <template v-if="result">
      <p v-if="result.reindexing" class="alert" role="status">
        {{ t('knowledge.search.incomplete', result.progress ?? { done: 0, total: 0 }) }}
      </p>
      <p v-if="result.mode !== 'HYBRID'" class="alert" role="status">
        {{ t(`knowledge.search.mode.${result.mode}`) }}
      </p>
      <p v-if="result.rerankErrorCode" class="alert" role="status">
        {{ t('knowledge.search.rerankFallback') }}
      </p>
      <div class="kb-search-summary">
        <span>{{ t('knowledge.search.resultCount', { count: result.results.length }) }}</span>
        <span
          >{{ t('knowledge.search.modeLabel') }}:
          {{ t(`knowledge.search.modeName.${result.mode}`) }}</span
        >
        <span v-if="result.keywords.length"
          >{{ t('knowledge.search.keywords') }}: {{ result.keywords.join('、') }}</span
        >
        <span>{{ t('knowledge.search.timing', result.timing) }}</span>
        <span v-if="result.rerankApplied">{{
          t('knowledge.search.rerankApplied', { value: result.timing.rerankMs })
        }}</span>
      </div>
      <ol v-if="result.results.length" class="kb-results">
        <li v-for="(hit, index) in result.results" :key="hit.chunkId" class="kb-result">
          <div class="kb-result-head">
            <span class="kb-result-rank">{{ index + 1 }}</span>
            <span class="kb-source-tag">{{ t(`knowledge.search.source.${hit.sourceType}`) }}</span>
            <strong>{{ hit.title }}</strong>
            <small v-if="hit.fileName">{{ hit.fileName }}</small>
          </div>
          <p v-if="location(hit)" class="kb-result-location">{{ location(hit) }}</p>
          <pre class="kb-chunk-content">{{ hit.content }}</pre>
          <div class="kb-result-scores">
            <span v-if="hit.rerankScore !== undefined">{{
              t('knowledge.search.rerankScore', { value: hit.rerankScore.toFixed(4) })
            }}</span>
            <span>{{ t('knowledge.search.score', { value: hit.score.toFixed(4) }) }}</span>
            <span>{{
              hit.vectorRank
                ? t('knowledge.search.vectorRank', {
                    rank: hit.vectorRank,
                    distance: (hit.vectorDistance ?? 0).toFixed(3),
                  })
                : t('knowledge.search.vectorMiss')
            }}</span>
            <span>{{
              hit.keywordRank
                ? t('knowledge.search.keywordRank', { rank: hit.keywordRank })
                : t('knowledge.search.keywordMiss')
            }}</span>
          </div>
        </li>
      </ol>
      <div v-else class="empty-state">
        <Icon name="knowledgeSearch" :size="32" />
        <p>{{ t('knowledge.search.empty') }}</p>
      </div>
    </template>
    <div v-else class="empty-state">
      <Icon name="knowledgeSearch" :size="32" />
      <p>{{ t(selectedId ? 'knowledge.search.intro' : 'knowledge.base.chooseFirst') }}</p>
    </div>
  </section>
</template>
