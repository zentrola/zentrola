<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, all } from '../api'
import {
  useCollection,
  useAction,
  useListSearch,
  useTokenQuotaStatuses,
  date,
  validText,
} from '../composables'
import { t } from '../i18n'
import { showErrorToast, showSuccessToast } from '../toast'
import type { Group, Model } from '../types'
import Icon from '../components/Icon.vue'
import StatusSwitch from '../components/StatusSwitch.vue'
import Modal from '../components/Modal.vue'
import PageHeader from '../components/PageHeader.vue'
import ListFooter from '../components/ListFooter.vue'
import ListSearch from '../components/ListSearch.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import GroupRoutingSelector from '../components/GroupRoutingSelector.vue'
import GroupKnowledgeBaseSelector from '../components/GroupKnowledgeBaseSelector.vue'
import FieldHelp from '../components/FieldHelp.vue'
import { selectableKnowledgeBaseIDs, useGroupKnowledgeBases } from '../groupKnowledgeBases'
import { selectableProviderIDs, useGroupProviders } from '../groupProviders'
import { useProviderModels } from '../providerModels'
import TableScroll from '../components/TableScroll.vue'
import TechnicalValue from '../components/TechnicalValue.vue'
import TokenQuotaUsage from '../components/TokenQuotaUsage.vue'
import AddTokenQuotaModal from '../components/AddTokenQuotaModal.vue'
import RowActionMenu from '../components/RowActionMenu.vue'
const {
  items,
  cursor,
  page,
  pageSize,
  total,
  loading,
  error,
  load,
  refresh,
  previous,
  retry,
  setPageSize,
} = useCollection<Group>(() => '/groups')
const { busy, error: actionError, run } = useAction()
const creating = ref(false),
  name = ref(''),
  remark = ref(''),
  creationModels = ref<Model[]>([]),
  createModelIDs = ref<string[]>([]),
  createModelsReady = ref(false)
const selected = ref<Group | null>(null),
  editName = ref(''),
  editRemark = ref(''),
  editModelIDs = ref<string[]>([]),
  grantedModels = ref<Model[]>([]),
  modelCandidates = ref<Model[]>([]),
  relationReady = ref(false),
  statusTarget = ref<Group | null>(null),
  deleteTarget = ref<Group | null>(null),
  quotaTarget = ref<Group | null>(null),
  quotaRemovalTarget = ref<Group | null>(null)
const { keyword, query, visible, search, reset, searching, searchingAll } = useListSearch(
  items,
  (g) => `${g.name} ${g.id} ${g.remark || ''}`,
  () => '/groups',
  loading,
)
const knowledge = useGroupKnowledgeBases()
const createSelectableKnowledgeBaseIDs = computed(() =>
  selectableKnowledgeBaseIDs(knowledge.catalog.value, new Set(), true),
)
const editSelectableKnowledgeBaseIDs = computed(() =>
  selectableKnowledgeBaseIDs(
    knowledge.catalog.value,
    knowledge.grantedIDs.value,
    selected.value?.status === 'ACTIVE',
  ),
)
const providers = useGroupProviders()
const createSelectableProviderIDs = computed(() =>
  selectableProviderIDs(providers.catalog.value, new Set(), true),
)
const editSelectableProviderIDs = computed(() =>
  selectableProviderIDs(
    providers.catalog.value,
    providers.grantedIDs.value,
    selected.value?.status === 'ACTIVE',
  ),
)
// 左栏当前查看的服务商，null 表示“全部模型”。创建与编辑弹窗各记一份，互不影响。
const providerModels = useProviderModels()
const createViewProviderID = ref<string | null>(null)
const editViewProviderID = ref<string | null>(null)
// 左栏每行都要显示“已选 / 总数”，所以服务商目录一到位就把各家的模型映射并发拉齐，
// 不能等点到谁才拉谁：只有一家加载完的话，那一行的角标格式会和其他行不一样。
watch(providers.catalog, (list) => {
  for (const provider of list) void providerModels.load(provider.id)
})
function retryScope(providerID: string | null) {
  const ids = providerID ? [providerID] : [...providerModels.failed.value]
  for (const id of ids) void providerModels.load(id)
}
const grantedModelIDs = computed(() => new Set(grantedModels.value.map((model) => model.id)))
const createModels = computed(() => providerModels.offeredModels(creationModels.value))
const editModels = computed(() => providerModels.offeredModels(modelCandidates.value))
const createSelectableModelIDs = computed(() => createModels.value.map((model) => model.id))
const editSelectableModelIDs = computed(() =>
  editModels.value.filter(canEditModelSelection).map((model) => model.id),
)
onMounted(() => load())
const quotaStatuses = useTokenQuotaStatuses(visible, 'GROUP')

async function quotaSaved() {
  quotaTarget.value = null
  await refresh()
}
function removeTokenQuota() {
  if (!quotaRemovalTarget.value) return
  const groupID = quotaRemovalTarget.value.id
  void run(async () => {
    await api(`/groups/${groupID}/token-quota`, 'DELETE')
    quotaRemovalTarget.value = null
    await refresh()
    showSuccessToast(t('tokenQuota.removed'))
  })
}
function canEditModelSelection(model: Model) {
  return (
    grantedModelIDs.value.has(model.id) ||
    (model.status === 'ACTIVE' && selected.value?.status === 'ACTIVE')
  )
}
function newGroup() {
  name.value = ''
  remark.value = ''
  creationModels.value = []
  createModelIDs.value = []
  createModelsReady.value = false
  actionError.value = ''
  creating.value = false
  createViewProviderID.value = null
  providerModels.clear()
  void knowledge.load()
  void providers.load()
  void run(async () => {
    await loadCreateModels()
    if (!creationModels.value.length) {
      showErrorToast(t('groups.addModelFirst'))
      return
    }
    creating.value = true
  })
}
async function loadCreateModels() {
  createModelsReady.value = false
  creationModels.value = await all<Model>('/models?status=ACTIVE')
  createModelsReady.value = true
}
function create() {
  if (!name.value) {
    showErrorToast(t('groups.nameRequired'))
    return
  }
  if (!validText(name.value, 128) || !validText(remark.value, 2000, false)) {
    showErrorToast(t('common.byteLimit'))
    return
  }
  if (!createModelIDs.value.length) {
    showErrorToast(t('groups.modelRequired'))
    return
  }
  if (!providers.selectedIDs.value.length) {
    showErrorToast(t('groups.providerRequired'))
    return
  }
  void run(async () => {
    await api('/groups', 'POST', {
      name: name.value,
      ...(remark.value ? { remark: remark.value } : {}),
      modelIds: createModelIDs.value,
      providerIds: providers.selectedIDs.value,
      ...knowledge.payload(),
    })
    creating.value = false
    await load()
  })
}
async function refreshModels() {
  relationReady.value = false
  const [current, available] = await Promise.all([
    all<Model>(`/groups/${selected.value!.id}/models`),
    all<Model>('/models?status=ACTIVE'),
  ])
  grantedModels.value = current
  modelCandidates.value = available
  const activeIDs = new Set(modelCandidates.value.map((model) => model.id))
  editModelIDs.value = current.filter((model) => activeIDs.has(model.id)).map((model) => model.id)
  relationReady.value = true
}
function manage(group: Group) {
  selected.value = group
  editName.value = group.name
  editRemark.value = group.remark || ''
  editModelIDs.value = []
  grantedModels.value = []
  modelCandidates.value = []
  actionError.value = ''
  editViewProviderID.value = null
  providerModels.clear()
  void knowledge.load(group.id)
  void providers.load(group.id)
  void run(refreshModels)
}
// 映射缺失时不能判定已有授权是否仍有服务商提供。没有启用模型时不展示选择器，也无需等待映射。
const canSaveEdit = computed(
  () =>
    !busy.value &&
    relationReady.value &&
    providers.ready.value &&
    (!modelCandidates.value.length ||
      (providerModels.loading.value.size === 0 && providerModels.failed.value.size === 0)),
)
function saveEdit() {
  if (!selected.value || !canSaveEdit.value) return
  if (!validText(editName.value, 128) || !validText(editRemark.value, 2000, false)) {
    showErrorToast(t('common.byteLimit'))
    return
  }
  // 一个服务商都勾不上时（分组已停用、且它已授权的服务商全被停用，或系统里没有启用的服务商），
  // 这次保存不对服务商授权表态：省略 providerIds 让服务端保留原值，与知识库加载失败时的处理一致。
  // 否则必填校验永远过不去，弹窗里连改个名字都保存不了，而界面上也没有任何能勾的复选框。
  const adjustable = editSelectableProviderIDs.value.length > 0
  // 服务商授权跟着模型走：模型全部取消时左栏会把授权一并撤下，这时再要求“至少勾一个服务商”
  // 会把弹窗锁死（左栏一个都勾不上），连改个名字都保存不了。有模型才要求有服务商。
  // 暂无启用服务商提供的历史授权保持原样，不计入界面已选数，也不要求为它勾选服务商。
  const selectedIDs = new Set(editModelIDs.value)
  const hasOfferedSelection = editModels.value.some((model) => selectedIDs.has(model.id))
  if (adjustable && hasOfferedSelection && !providers.selectedIDs.value.length) {
    showErrorToast(t('groups.providerRequired'))
    return
  }
  const groupID = selected.value.id
  void run(async () => {
    await api(`/groups/${groupID}`, 'PUT', {
      name: editName.value,
      remark: editRemark.value,
      modelIds: editModelIDs.value,
      ...(adjustable ? { providerIds: providers.selectedIDs.value } : {}),
      ...knowledge.payload(),
    })
    selected.value = null
    await load()
  })
}
function openDelete(group: Group) {
  actionError.value = ''
  deleteTarget.value = group
}
function changeStatus(group: Group) {
  actionError.value = ''
  statusTarget.value = group
  void run(async () => {
    try {
      await api(`/groups/${group.id}/status`, 'PATCH', {
        status: group.status === 'ACTIVE' ? 'DISABLED' : 'ACTIVE',
      })
      await refresh()
    } finally {
      statusTarget.value = null
    }
  })
}
function deleteGroup() {
  if (!deleteTarget.value) return
  const groupID = deleteTarget.value.id
  void run(async () => {
    await api(`/groups/${groupID}`, 'DELETE')
    deleteTarget.value = null
    await load()
  })
}
</script>
<template>
  <PageHeader name="groups" />
  <section class="panel">
    <ListSearch
      v-model="keyword"
      :loading="loading || searching"
      :label="t('groups.searchLabel')"
      :placeholder="t('groups.searchPlaceholder')"
      @search="search"
      @reset="reset"
    >
      <template #actions>
        <div class="list-toolbar-actions">
          <button type="button" class="button primary" @click="newGroup">
            <Icon name="plus" :size="18" />{{ t('groups.create') }}
          </button>
        </div>
      </template>
    </ListSearch>
    <p v-if="error" class="alert error" role="alert">
      {{ error }}<button class="text-button" @click="retry">{{ t('common.retry') }}</button>
    </p>
    <TableScroll has-actions>
      <table class="groups-table">
        <colgroup>
          <col class="record-id-column" />
          <col class="group-name-column" />
          <col class="group-status-column" />
          <col class="group-quota-column" />
          <col class="group-created-column" />
          <col class="group-remark-column" />
          <col class="group-action-column" />
        </colgroup>
        <thead>
          <tr>
            <th>{{ t('common.id') }}</th>
            <th>{{ t('common.name') }}</th>
            <th>{{ t('common.enableStatus') }}</th>
            <th>{{ t('tokenQuota.column') }}</th>
            <th>{{ t('common.created') }}</th>
            <th>{{ t('common.remark') }}</th>
            <th class="align-right">{{ t('common.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="group in visible" :key="group.id">
            <td class="record-id-cell"><TechnicalValue :value="group.id" :copyable="false" /></td>
            <td>
              <div class="person">
                <span class="avatar">{{ group.name.slice(0, 1) }}</span>
                <strong>{{ group.name }}</strong>
              </div>
            </td>
            <td>
              <StatusSwitch
                :value="group.status"
                :name="group.name"
                :disabled="busy || loading"
                :busy="busy && statusTarget?.id === group.id"
                @change="changeStatus(group)"
              />
            </td>
            <td>
              <TokenQuotaUsage :limit="group.monthlyTokenLimit" :status="quotaStatuses[group.id]" />
            </td>
            <td>{{ date(group.createdAt) }}</td>
            <td class="remark-cell" :title="group.remark || ''">
              {{ group.remark || t('common.none') }}
            </td>
            <td>
              <div class="row-actions">
                <button class="text-button" :disabled="busy || loading" @click="manage(group)">
                  {{ t('groups.models') }}
                </button>
                <RowActionMenu
                  :label="t('common.moreActionsFor', { name: group.name })"
                  :title="t('common.moreActions')"
                >
                  <button
                    class="text-button"
                    :disabled="busy || loading"
                    @click="quotaTarget = group"
                  >
                    {{ t('tokenQuota.addAction') }}
                  </button>
                  <button
                    v-if="group.monthlyTokenLimit"
                    class="text-button"
                    :disabled="busy || loading"
                    @click="quotaRemovalTarget = group"
                  >
                    {{ t('tokenQuota.removeAction') }}
                  </button>
                  <button
                    class="text-button danger"
                    :disabled="busy || loading"
                    @click="openDelete(group)"
                  >
                    {{ t('groups.delete') }}
                  </button>
                </RowActionMenu>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </TableScroll>
    <div v-if="!visible.length" class="empty-state">
      <Icon name="groups" :size="32" />
      <h3>
        {{
          t(loading || searching ? 'common.loading' : query ? 'common.noResults' : 'common.empty')
        }}
      </h3>
      <p v-if="!loading && !searching && !query">{{ t('groups.empty') }}</p>
    </div>
    <ListFooter
      v-if="!searchingAll"
      :cursor="cursor"
      :page="page"
      :page-size="pageSize"
      :total="total"
      :loading="loading"
      @first="load()"
      @previous="previous"
      @more="load(true)"
      @page-size="setPageSize"
    />
  </section>
  <AddTokenQuotaModal
    v-if="quotaTarget"
    :name="quotaTarget.name"
    :path="`/groups/${quotaTarget.id}`"
    @close="quotaTarget = null"
    @saved="quotaSaved"
  />
  <Modal v-if="creating" :title="t('groups.create')" :busy="busy" wide @close="creating = false"
    ><form id="group-create-form" class="group-form" @submit.prevent="create">
      <div class="group-form-fields">
        <div class="form-row">
          <label class="form-row-label required-label" for="create-group-name-input">{{
            t('common.name')
          }}</label>
          <div class="form-row-control">
            <input
              id="create-group-name-input"
              v-model="name"
              required
              :disabled="busy"
              autofocus
            />
          </div>
        </div>
        <div class="form-row">
          <div id="create-knowledge-title" class="form-row-label group-model-label">
            <span class="group-label-with-help">
              {{ t('groups.knowledgeBases') }}
              <FieldHelp :text="t('groups.knowledgeBaseHint')" symbol="!" />
            </span>
          </div>
          <section class="form-row-control" aria-labelledby="create-knowledge-title">
            <GroupKnowledgeBaseSelector
              v-if="knowledge.ready.value"
              v-model:knowledge-base-ids="knowledge.selectedIDs.value"
              :bases="knowledge.catalog.value"
              :selectable-ids="createSelectableKnowledgeBaseIDs"
              :disabled="busy"
            />
            <p v-else-if="knowledge.failed.value" class="empty-compact">
              {{ t('groups.knowledgeBasesFailed') }}
              <button type="button" class="text-button" :disabled="busy" @click="knowledge.load()">
                {{ t('common.retry') }}
              </button>
            </p>
            <p v-else class="empty-compact">{{ t('common.loading') }}</p>
          </section>
        </div>
        <div class="form-row">
          <div id="create-routing-title" class="form-row-label group-model-label required-label">
            <span class="group-label-with-help">
              {{ t('groups.routing') }}
              <FieldHelp :text="t('groups.routingHint')" symbol="!" />
            </span>
          </div>
          <section
            class="form-row-control group-model-field"
            aria-labelledby="create-routing-title"
            aria-required="true"
          >
            <GroupRoutingSelector
              v-if="createModelsReady && creationModels.length && providers.ready.value"
              v-model:model-ids="createModelIDs"
              v-model:provider-ids="providers.selectedIDs.value"
              v-model:view-provider-id="createViewProviderID"
              :models="createModels"
              :selectable-model-ids="createSelectableModelIDs"
              :providers="providers.catalog.value"
              :selectable-provider-ids="createSelectableProviderIDs"
              :provider-model-ids="providerModels.modelIDs.value"
              :failed-provider-ids="providerModels.failed.value"
              :disabled="busy"
              @retry-scope="retryScope(createViewProviderID)"
            />
            <p v-else-if="providers.failed.value" class="empty-compact">
              {{ t('groups.providersFailed') }}
              <button type="button" class="text-button" :disabled="busy" @click="providers.load()">
                {{ t('common.retry') }}
              </button>
            </p>
            <p v-else-if="createModelsReady && !creationModels.length" class="empty-compact">
              {{ t('groups.noModelCatalog') }}
            </p>
            <p v-else class="empty-compact">{{ t('common.loading') }}</p>
          </section>
        </div>
        <div class="form-row">
          <label class="form-row-label" for="create-group-remark-input">{{
            t('common.remark')
          }}</label>
          <div class="form-row-control">
            <textarea
              id="create-group-remark-input"
              v-model="remark"
              rows="3"
              :disabled="busy"
            ></textarea>
          </div>
        </div>
      </div>
      <p v-if="actionError && !createModelsReady" class="form-retry">
        <button type="button" class="text-button" :disabled="busy" @click="run(loadCreateModels)">
          {{ t('common.retry') }}
        </button>
      </p>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="creating = false">
        {{ t('common.cancel') }}
      </button>
      <button
        type="submit"
        form="group-create-form"
        class="button primary"
        :disabled="busy || !createModelsReady || !providers.ready.value || !createModels.length"
      >
        {{ t(busy ? 'common.working' : 'common.create') }}
      </button>
    </template></Modal
  >
  <Modal
    v-if="selected"
    :title="t('groups.editTitle', { name: selected.name })"
    :busy="busy"
    wide
    @close="selected = null"
  >
    <form id="group-edit-form" class="group-form" @submit.prevent="saveEdit">
      <div class="group-form-fields">
        <div class="form-row">
          <label class="form-row-label required-label" for="edit-group-name-input">{{
            t('common.name')
          }}</label>
          <div class="form-row-control">
            <input
              id="edit-group-name-input"
              v-model="editName"
              required
              :disabled="busy"
              autofocus
            />
          </div>
        </div>
        <div class="form-row">
          <div id="edit-knowledge-title" class="form-row-label group-model-label">
            <span class="group-label-with-help">
              {{ t('groups.knowledgeBases') }}
              <FieldHelp :text="t('groups.knowledgeBaseHint')" symbol="!" />
            </span>
          </div>
          <section class="form-row-control" aria-labelledby="edit-knowledge-title">
            <GroupKnowledgeBaseSelector
              v-if="knowledge.ready.value"
              v-model:knowledge-base-ids="knowledge.selectedIDs.value"
              :bases="knowledge.catalog.value"
              :selectable-ids="editSelectableKnowledgeBaseIDs"
              :disabled="busy"
            />
            <p v-else-if="knowledge.failed.value" class="empty-compact">
              {{ t('groups.knowledgeBasesFailed') }}
              <button
                type="button"
                class="text-button"
                :disabled="busy"
                @click="knowledge.load(selected.id)"
              >
                {{ t('common.retry') }}
              </button>
            </p>
            <p v-else class="empty-compact">{{ t('common.loading') }}</p>
          </section>
        </div>
        <div class="form-row">
          <div id="edit-routing-title" class="form-row-label group-model-label required-label">
            <span class="group-label-with-help">
              {{ t('groups.routing') }}
              <FieldHelp :text="t('groups.routingHint')" symbol="!" />
            </span>
          </div>
          <section
            class="form-row-control group-model-field"
            aria-labelledby="edit-routing-title"
            aria-required="true"
          >
            <GroupRoutingSelector
              v-if="relationReady && modelCandidates.length && providers.ready.value"
              v-model:model-ids="editModelIDs"
              v-model:provider-ids="providers.selectedIDs.value"
              v-model:view-provider-id="editViewProviderID"
              :models="editModels"
              :selectable-model-ids="editSelectableModelIDs"
              :providers="providers.catalog.value"
              :selectable-provider-ids="editSelectableProviderIDs"
              :provider-model-ids="providerModels.modelIDs.value"
              :failed-provider-ids="providerModels.failed.value"
              :disabled="busy"
              @retry-scope="retryScope(editViewProviderID)"
            />
            <p v-else-if="providers.failed.value" class="empty-compact">
              {{ t('groups.providersFailed') }}
              <button
                type="button"
                class="text-button"
                :disabled="busy"
                @click="providers.load(selected.id)"
              >
                {{ t('common.retry') }}
              </button>
            </p>
            <p v-else-if="relationReady && !modelCandidates.length" class="empty-compact">
              {{ t('groups.noModelCatalog') }}
            </p>
            <p v-else class="empty-compact">{{ t('common.loading') }}</p>
          </section>
        </div>
        <div class="form-row">
          <label class="form-row-label" for="edit-group-remark-input">{{
            t('common.remark')
          }}</label>
          <div class="form-row-control">
            <textarea
              id="edit-group-remark-input"
              v-model="editRemark"
              rows="3"
              :disabled="busy"
            ></textarea>
          </div>
        </div>
      </div>
      <p v-if="actionError && !relationReady" class="form-retry">
        <button type="button" class="text-button" :disabled="busy" @click="run(refreshModels)">
          {{ t('common.retry') }}
        </button>
      </p>
    </form>
    <template #footer>
      <button type="button" class="button" :disabled="busy" @click="selected = null">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" form="group-edit-form" class="button primary" :disabled="!canSaveEdit">
        {{ t(busy ? 'common.working' : 'common.save') }}
      </button>
    </template>
  </Modal>
  <ConfirmDialog
    v-if="quotaRemovalTarget"
    :title="t('tokenQuota.removeTitle')"
    :message="t('tokenQuota.removeQuestion', { name: quotaRemovalTarget.name })"
    :hint="t('tokenQuota.removeHint')"
    :confirm-label="t('tokenQuota.removeAction')"
    :busy="busy"
    tone="warning"
    @close="quotaRemovalTarget = null"
    @confirm="removeTokenQuota"
  />
  <ConfirmDialog
    v-if="deleteTarget"
    :title="t('groups.deleteTitle')"
    :message="t('groups.deleteQuestion', { name: deleteTarget.name })"
    :hint="t('groups.deleteConsequence')"
    :confirm-label="t('groups.delete')"
    :busy="busy"
    tone="danger"
    @close="deleteTarget = null"
    @confirm="deleteGroup"
  />
</template>
<style scoped>
.groups-table {
  min-width: 1042px;
  table-layout: fixed;
}
.group-name-column {
  width: 20%;
}
.group-quota-column {
  width: 190px;
}
.group-status-column {
  width: 120px;
}
.group-created-column {
  width: 160px;
}
.group-remark-column {
  width: calc(80% - 712px);
}
.group-action-column {
  width: 132px;
}
.group-form-fields {
  display: grid;
  gap: 16px;
}
.group-model-field {
  container: group-model-selector / inline-size;
}
.group-model-label {
  padding-top: 2px;
}
.group-label-with-help {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
@media (max-width: 640px) {
  .group-model-label {
    padding-top: 0;
    text-align: left;
  }
}
</style>
