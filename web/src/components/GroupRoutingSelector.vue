<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { listFormat } from '../composables'
import { t } from '../i18n'
import type { Model } from '../types'
import type { GroupProvider } from '../groupProviders'
import Icon from './Icon.vue'

const props = defineProps<{
  models: Model[]
  selectableModelIds: string[]
  providers: GroupProvider[]
  selectableProviderIds: string[]
  // 各服务商提供的模型 ID，按服务商 ID 取；取不到表示这家的映射还没加载出来。
  providerModelIds: Map<string, string[]>
  failedProviderIds: Set<string>
  disabled?: boolean
}>()
const emit = defineEmits<{ retryScope: [providerID: string] }>()
const modelIds = defineModel<string[]>('modelIds', { required: true })
const providerIds = defineModel<string[]>('providerIds', { required: true })
const viewProviderId = defineModel<string>('viewProviderId', { required: true })

const query = ref('')
const onlySelected = ref(false)
const providerTitleID = useId()
const modelTitleID = useId()
const selectedIDSet = computed(() => new Set(modelIds.value))
const selectableIDSet = computed(() => new Set(props.selectableModelIds))
const selectableProviderIDSet = computed(() => new Set(props.selectableProviderIds))
const grantedProviderIDSet = computed(() => new Set(providerIds.value))
const viewedProvider = computed(
  () =>
    props.providers.find((provider) => provider.id === viewProviderId.value) ||
    props.providers[0] ||
    null,
)
const viewedProviderID = computed(() => viewedProvider.value?.id ?? '')
const scopeModelIDs = computed(() =>
  viewedProviderID.value ? props.providerModelIds.get(viewedProviderID.value) || null : null,
)
const scopeFailed = computed(() =>
  viewedProviderID.value ? props.failedProviderIds.has(viewedProviderID.value) : false,
)
const scopeLoading = computed(
  () => !!viewedProviderID.value && !scopeFailed.value && scopeModelIDs.value === null,
)
const scopeModels = computed(() => {
  if (!scopeModelIDs.value) return []
  const ids = new Set(scopeModelIDs.value)
  return props.models.filter((model) => ids.has(model.id))
})
const scopeSelectedCount = computed(
  () => scopeModels.value.filter((model) => selectedIDSet.value.has(model.id)).length,
)
const catalogIDSet = computed(() => new Set(props.models.map((model) => model.id)))
// 每家服务商名下“已选 / 可选”的模型数；映射还没到位（加载中或失败）的不进这张表。
// 左栏角标、复选框可用性、服务商授权联动三处共用它，口径必须是同一套。
const scopeCounts = computed(() => {
  const counts = new Map<string, { selected: number; total: number }>()
  for (const provider of props.providers) {
    const ids = props.providerModelIds.get(provider.id)
    if (!ids) continue
    const inCatalog = ids.filter((id) => catalogIDSet.value.has(id))
    counts.set(provider.id, {
      selected: inCatalog.filter((id) => selectedIDSet.value.has(id)).length,
      total: inCatalog.length,
    })
  }
  return counts
})
// 任何一家映射失败都会让编辑弹窗无法保存；当前查看的那家在右栏提示，其余的在左栏置顶提示。
const otherFailedProviders = computed(() =>
  props.providers.filter(
    (provider) =>
      provider.id !== viewedProviderID.value && props.failedProviderIds.has(provider.id),
  ),
)
function retryOtherScopes() {
  for (const provider of otherFailedProviders.value) emit('retryScope', provider.id)
}
// 左栏角标统一是“已选 / 总数”。映射还没到（或加载失败）时总数先用列表接口给的
// modelCount 顶着，已选位置按项目约定用半角连字符占位，不让这一栏忽宽忽窄。
function scopeCountLabel(provider: GroupProvider) {
  const counts = scopeCounts.value.get(provider.id)
  if (!counts) return `- / ${provider.modelCount ?? 0}`
  return `${counts.selected} / ${counts.total}`
}
// 服务商授权以“名下至少勾了一个模型”为前提：一个模型都没勾时这条授权路由不到任何东西
// （网关取模型授权与服务商授权的交集），复选框禁用并保持未勾选，改为在右侧勾模型来授权。
// 还没加载出映射时，保留原授权，但不能新增。
function providerGrantable(providerID: string) {
  if (!selectableProviderIDSet.value.has(providerID)) return false
  const counts = scopeCounts.value.get(providerID)
  return !!counts && counts.selected > 0
}
const filteredModels = computed(() => {
  const keyword = query.value.trim().toLocaleLowerCase()
  return scopeModels.value.filter((model) => {
    if (onlySelected.value && !selectedIDSet.value.has(model.id)) return false
    if (!keyword) return true
    return [model.name, model.code, model.publisherProviderName || ''].some((value) =>
      value.toLocaleLowerCase().includes(keyword),
    )
  })
})
const filteredSelectableModels = computed(() =>
  filteredModels.value.filter((model) => selectableIDSet.value.has(model.id)),
)

// 已选模型归零的服务商自动撤销授权。模型选择变化时要跑，某家的映射刚加载出来时也要跑：
// 升级前的分组被迁移回填了全部服务商，打开弹窗时就该把这些路由不到模型的空授权摘掉。
// 判断不了的一律留着——映射没到位（加载中或失败）、以及分组停用时勾不动的那些。
watch(
  [modelIds, () => props.providerModelIds, () => props.selectableProviderIds],
  () => {
    const next = providerIds.value.filter((id) => {
      if (!selectableProviderIDSet.value.has(id)) return true
      const counts = scopeCounts.value.get(id)
      return !counts || counts.selected > 0
    })
    if (next.length !== providerIds.value.length) providerIds.value = next
  },
  { deep: true, immediate: true },
)

// 在当前服务商的视图里勾模型，意思就是要走这家，顺手补上它的授权。
// 选中集合由调用方传进来：父组件绑了 v-model，刚写进 modelIds 的值要等父组件更新才读得到，
// 这时去读 selectedIDSet 等派生值拿到的还是上一轮的，判断会整个反过来。
function grantViewedProvider(selected: Set<string>) {
  const providerID = viewedProviderID.value
  if (!providerID || !selectableProviderIDSet.value.has(providerID)) return
  if (providerIds.value.includes(providerID)) return
  const ids = props.providerModelIds.get(providerID)
  if (!ids || !ids.some((id) => selected.has(id))) return
  providerIds.value = [...providerIds.value, providerID]
}

function updateSelection(change: (nextIDs: Set<string>) => void) {
  const nextIDs = new Set(modelIds.value)
  change(nextIDs)
  const orderedIDs = props.models.filter((model) => nextIDs.has(model.id)).map((model) => model.id)
  // 保留当前目录之外的原授权，包括尚未加载出映射的模型。
  for (const id of nextIDs) {
    if (!catalogIDSet.value.has(id)) orderedIDs.push(id)
  }
  modelIds.value = orderedIDs
  return new Set(orderedIDs)
}

function toggleModel(model: Model) {
  if (!selectableIDSet.value.has(model.id)) return
  const selecting = !selectedIDSet.value.has(model.id)
  const selected = updateSelection((nextIDs) => {
    if (nextIDs.has(model.id)) nextIDs.delete(model.id)
    else nextIDs.add(model.id)
  })
  if (selecting) grantViewedProvider(selected)
}

function selectAll() {
  grantViewedProvider(
    updateSelection((nextIDs) => {
      filteredSelectableModels.value.forEach((model) => nextIDs.add(model.id))
    }),
  )
}

function invertSelection() {
  grantViewedProvider(
    updateSelection((nextIDs) => {
      filteredSelectableModels.value.forEach((model) => {
        if (nextIDs.has(model.id)) nextIDs.delete(model.id)
        else nextIDs.add(model.id)
      })
    }),
  )
}

// 切换服务商时清掉搜索词：上一个服务商的关键字套到新清单上，常常是一片空白。
// 当前服务商被移除、自动回退到第一家时也会触发。
watch(viewedProviderID, () => {
  query.value = ''
})

function viewScope(providerID: string) {
  viewProviderId.value = providerID
}

function clearFilters() {
  query.value = ''
  onlySelected.value = false
}

function modalityLabel(values: string[]) {
  return values.map((value) => t(`models.${value}`)).join(' / ')
}
</script>

<template>
  <div class="group-routing-workspace">
    <section class="group-routing-pane group-routing-providers" :aria-labelledby="providerTitleID">
      <header class="group-routing-pane-head">
        <strong :id="providerTitleID">{{ t('groups.providers') }}</strong>
        <span class="group-routing-pane-count">{{ providerIds.length }}</span>
      </header>
      <div class="group-routing-provider-list">
        <p
          v-if="providers.length && !selectableProviderIds.length"
          class="group-routing-notice group-routing-provider-notice"
          data-provider-locked
        >
          {{ t('groups.providerLocked') }}
        </p>
        <p
          v-if="otherFailedProviders.length"
          class="group-routing-notice group-routing-provider-notice"
          role="alert"
          data-other-scopes-failed
        >
          {{
            t('groups.otherProviderModelsFailed', {
              names: listFormat(otherFailedProviders.map((provider) => provider.name)),
            })
          }}
          <button type="button" class="text-button" :disabled="disabled" @click="retryOtherScopes">
            {{ t('common.retry') }}
          </button>
        </p>
        <div
          v-for="provider in providers"
          :key="provider.id"
          class="group-routing-provider-row"
          :class="{ 'is-viewing': viewedProviderID === provider.id }"
        >
          <span
            class="group-routing-provider-check"
            :title="providerGrantable(provider.id) ? undefined : t('groups.providerNeedsModel')"
          >
            <input
              v-model="providerIds"
              type="checkbox"
              :value="provider.id"
              :aria-label="t('groups.providerSelection', { name: provider.name })"
              :disabled="disabled || !providerGrantable(provider.id)"
            />
          </span>
          <button type="button" class="group-routing-scope" @click="viewScope(provider.id)">
            <strong>{{ provider.name }}</strong>
            <span class="group-routing-scope-count">{{ scopeCountLabel(provider) }}</span>
          </button>
        </div>
        <p v-if="!providers.length" class="group-routing-empty">
          {{ t('groups.noActiveProviders') }}
        </p>
      </div>
    </section>

    <section class="group-routing-pane group-routing-models" :aria-labelledby="modelTitleID">
      <header class="group-routing-pane-head">
        <span class="group-routing-pane-title">
          <strong :id="modelTitleID">{{
            viewedProvider ? viewedProvider.name : t('groups.modelsTitle')
          }}</strong>
          <span class="group-routing-count-tag">{{
            scopeLoading || scopeFailed
              ? '-'
              : t('groups.scopeSelectedCount', {
                  selected: scopeSelectedCount,
                  total: scopeModels.length,
                })
          }}</span>
        </span>
        <span class="group-routing-bulk-actions">
          <button
            type="button"
            class="text-button group-routing-bulk-button"
            :disabled="disabled || !filteredSelectableModels.length"
            @click="selectAll"
          >
            {{ t('groups.selectAll') }}
          </button>
          <span class="group-routing-action-separator" aria-hidden="true">/</span>
          <button
            type="button"
            class="text-button group-routing-bulk-button"
            :disabled="disabled || !filteredSelectableModels.length"
            @click="invertSelection"
          >
            {{ t('groups.invertSelection') }}
          </button>
        </span>
      </header>
      <div class="group-routing-filters">
        <div class="group-routing-search-box">
          <input
            v-model="query"
            type="search"
            :aria-label="t('groups.modelSearch')"
            :placeholder="t('groups.modelSearchPlaceholder')"
            :disabled="disabled"
          />
          <button
            v-if="query"
            type="button"
            class="group-routing-search-clear"
            :aria-label="t('groups.clearModelSearch')"
            :disabled="disabled"
            @click="query = ''"
          >
            <Icon name="close" :size="14" />
          </button>
        </div>
        <label class="group-routing-only-selected">
          <input v-model="onlySelected" type="checkbox" :disabled="disabled" />
          {{ t('groups.onlySelectedModels') }}
        </label>
      </div>
      <!-- 一个模型都没勾时左栏那家本来就勾不上，这时提示“尚未勾选”只会让人去点一个点不动的框；
           只有用户手动取消了授权、它名下却还留着已选模型，这条提醒才有意义。 -->
      <p
        v-if="viewedProvider && !grantedProviderIDSet.has(viewedProvider.id) && scopeSelectedCount"
        class="group-routing-notice"
      >
        {{ t('groups.providerNotGranted', { name: viewedProvider.name }) }}
      </p>
      <p v-if="scopeLoading" class="group-routing-empty">{{ t('common.loading') }}</p>
      <p v-else-if="scopeFailed" class="group-routing-empty" data-scope-failed>
        {{ t('groups.providerModelsFailed') }}
        <button
          type="button"
          class="text-button"
          :disabled="disabled"
          @click="emit('retryScope', viewedProviderID)"
        >
          {{ t('common.retry') }}
        </button>
      </p>
      <div v-else-if="filteredModels.length" class="group-routing-model-list">
        <label
          v-for="model in filteredModels"
          :key="model.id"
          class="group-routing-model-row"
          :class="{ 'is-selected': selectedIDSet.has(model.id) }"
        >
          <span class="group-routing-model-check">
            <input
              type="checkbox"
              :checked="selectedIDSet.has(model.id)"
              :disabled="disabled || !selectableIDSet.has(model.id)"
              :aria-label="t('groups.modelSelection', { name: model.name })"
              @change="toggleModel(model)"
            />
          </span>
          <span class="group-routing-model-summary">
            <span class="group-routing-model-identity">
              <strong class="model-name-regular">{{ model.name }}</strong>
              <span class="group-routing-model-code">{{ model.code }}</span>
            </span>
            <span class="group-routing-model-tags">
              <span v-if="model.modelType !== 'CHAT'" class="modality-tag">{{
                t(`models.${model.modelType}`)
              }}</span>
              <span v-else-if="model.inputModalities.length" class="modality-tag">{{
                t('groups.inputModalityTag', { type: modalityLabel(model.inputModalities) })
              }}</span>
            </span>
          </span>
        </label>
      </div>
      <p v-else-if="!scopeModels.length" class="group-routing-empty">
        {{ viewedProvider ? t('groups.providerHasNoModels') : t('groups.noOfferedModels') }}
      </p>
      <p v-else class="group-routing-empty">
        {{ t('groups.noMatchingModels') }}
        <button type="button" class="text-button" @click="clearFilters">
          {{ t('groups.clearModelFilters') }}
        </button>
      </p>
    </section>
  </div>
</template>

<style scoped>
.group-routing-workspace {
  display: grid;
  width: 100%;
  min-width: 0;
  height: min(46vh, 400px);
  min-height: 300px;
  gap: 14px;
  grid-template-columns: minmax(0, 0.72fr) minmax(0, 1.28fr);
}
.group-routing-pane {
  display: grid;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-control);
  background: #fff;
}
.group-routing-providers {
  grid-template-rows: auto minmax(0, 1fr);
}
.group-routing-models {
  grid-template-rows: auto auto minmax(0, 1fr);
}
.group-routing-pane-head {
  display: flex;
  min-width: 0;
  min-height: 42px;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 12px;
  border-bottom: 1px solid #e5ebf1;
  background: #f8fafc;
}
.group-routing-pane-head strong {
  color: var(--color-text);
  font-size: 12px;
}
.group-routing-pane-title {
  display: flex;
  flex: 1 1 auto;
  min-width: 0;
  align-items: center;
  gap: 8px;
}
.group-routing-pane-title strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.group-routing-pane-count {
  flex: none;
  color: #60788d;
  font-size: 11px;
}
.group-routing-count-tag {
  display: inline-flex;
  flex: none;
  min-height: 20px;
  align-items: center;
  padding: 1px 7px;
  color: var(--color-primary-hover);
  background: var(--color-primary-soft);
  border-radius: 999px;
  font-size: 10px;
  font-weight: 600;
  line-height: 18px;
}
.group-routing-bulk-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 2px;
}
.group-routing-action-separator {
  color: #94a3b8;
  font-size: 11px;
}
.group-routing-bulk-button {
  min-height: 24px;
  padding: 2px 4px;
  font-size: 11px;
}
.group-routing-provider-list {
  min-width: 0;
  min-height: 0;
  overflow-x: clip;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
}
.group-routing-provider-row {
  display: grid;
  min-width: 0;
  align-items: center;
  gap: 2px;
  grid-template-columns: 34px minmax(0, 1fr);
  border-bottom: 1px solid #f1f5f9;
  background: #fff;
}
.group-routing-provider-row.is-viewing {
  background: var(--color-primary-soft);
  box-shadow: inset 3px 0 var(--color-primary);
}
.group-routing-provider-check {
  display: grid;
  place-items: center;
}
.group-routing-provider-check input {
  width: 18px;
  height: 18px;
  margin: 0;
  padding: 0;
  accent-color: var(--blue);
}
/* 一个模型都没勾的服务商勾不上，禁用态要看得出来：不加这条，它和“可以勾、只是还没勾”
   的空框长得一模一样，用户只会反复去点。悬停时 title 说明原因。 */
.group-routing-provider-check input:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}
.group-routing-scope {
  display: flex;
  min-width: 0;
  min-height: 42px;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px 7px 2px;
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.group-routing-scope strong {
  min-width: 0;
  overflow: hidden;
  color: var(--color-text);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.group-routing-scope-count {
  flex: none;
  color: var(--muted);
  font-size: 10px;
}
.group-routing-filters {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;
  margin: 10px;
}
.group-routing-search-box {
  position: relative;
  flex: 1 1 auto;
  min-width: 0;
}
.group-routing-search-box input[type='search'] {
  min-height: var(--control-height);
  padding: 5px 36px 5px 10px;
  font-size: 12px;
  background: #f8fafc;
}
.group-routing-search-box input[type='search']::-webkit-search-cancel-button {
  display: none;
}
.group-routing-search-clear {
  position: absolute;
  top: 5px;
  right: 5px;
  display: grid;
  width: 26px;
  height: 26px;
  padding: 0;
  place-items: center;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-radius: 6px;
}
.group-routing-search-clear:hover:not(:disabled) {
  color: var(--color-text);
  background: #e9eff6;
}
.group-routing-only-selected {
  display: flex;
  /* 全局 label 是上下结构（style.css 的 flex-direction: column），这里要显式改回一行。 */
  flex-direction: row;
  flex: none;
  align-items: center;
  margin-bottom: 0;
  gap: 6px;
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  /* 不让“只看已选”在搜索框旁边折成两行：它是整行里唯一不该被压缩的元素。 */
  white-space: nowrap;
  cursor: pointer;
}
.group-routing-only-selected input {
  width: 16px;
  height: 16px;
  margin: 0;
  padding: 0;
  accent-color: var(--blue);
}
.group-routing-notice {
  margin: 0 10px 8px;
  padding: 6px 9px;
  border-radius: 6px;
  background: #fff7ed;
  color: #9a3412;
  font-size: 11px;
  line-height: 1.5;
}
/* 左栏的提示在列表内置顶，和服务商行之间要留出和上边一样的间距；
   这条必须写在 .group-routing-notice 之后，否则同特异性下 margin 简写会把它覆盖掉。 */
.group-routing-provider-notice {
  margin-top: 8px;
}
.group-routing-model-list {
  min-width: 0;
  min-height: 0;
  overflow-x: clip;
  overflow-y: scroll;
  overscroll-behavior: contain;
  scrollbar-color: #94a3b8 #f1f5f9;
  scrollbar-gutter: stable;
}
.group-routing-model-list::-webkit-scrollbar {
  width: 12px;
}
.group-routing-model-list::-webkit-scrollbar-track {
  background: #f1f5f9;
}
.group-routing-model-list::-webkit-scrollbar-thumb {
  min-height: 40px;
  border: 3px solid #f1f5f9;
  border-radius: 999px;
  background: #94a3b8;
}
.group-routing-model-list::-webkit-scrollbar-thumb:hover {
  background: #64748b;
}
.group-routing-model-row {
  display: grid;
  min-width: 0;
  min-height: 62px;
  align-items: center;
  gap: 6px;
  grid-template-columns: 56px minmax(0, 1fr);
  margin: 0;
  padding: 7px 8px;
  border-bottom: 1px solid #f1f5f9;
  background: #fff;
  cursor: pointer;
}
.group-routing-model-row.is-selected {
  background: var(--color-primary-soft);
  box-shadow: inset 3px 0 var(--color-primary);
}
.group-routing-model-check {
  display: grid;
  place-items: center;
}
.group-routing-model-check input {
  width: 18px;
  height: 18px;
  margin: 0;
  padding: 0;
  accent-color: var(--blue);
}
.group-routing-model-summary {
  display: grid;
  min-width: 0;
  gap: 5px;
}
.group-routing-model-identity,
.group-routing-model-identity strong,
.group-routing-model-code {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.group-routing-model-identity {
  display: flex;
  align-items: baseline;
  gap: 10px;
}
.group-routing-model-identity strong {
  flex: 0 1 auto;
  color: var(--color-text);
  font-size: 12px;
}
.group-routing-model-code {
  flex: 1 1 auto;
  color: var(--muted);
  font-family: ui-monospace, SFMono-Regular, Consolas, 'Liberation Mono', monospace;
  font-size: 10px;
}
.group-routing-model-tags {
  display: flex;
  min-width: 0;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.modality-tag {
  display: inline-block;
  padding: 2px 5px;
  border-radius: 6px;
  color: var(--color-primary-hover);
  background: var(--color-primary-soft);
  font-size: 9px;
  line-height: 1.4;
  white-space: nowrap;
}
.group-routing-empty {
  align-self: start;
  margin: 0;
  padding: 18px 14px;
  color: var(--muted);
  font-size: 12px;
  text-align: center;
}
.group-routing-empty .text-button {
  margin-left: 6px;
}
@container group-model-selector (max-width: 620px) {
  .group-routing-workspace {
    height: auto;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(176px, 24vh) minmax(260px, 38vh);
  }
}
@media (max-width: 760px) {
  .group-routing-workspace {
    height: auto;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(176px, 24vh) minmax(260px, 38vh);
  }
}
</style>
