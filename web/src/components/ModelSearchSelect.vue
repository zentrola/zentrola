<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import type { Model } from '../types'
import Icon from './Icon.vue'

// 可按名称、编码、发布方搜索的单选模型下拉；空字符串表示"不使用"。
const props = defineProps<{
  models: Model[]
  inputId: string
  noneLabel: string
  searchPlaceholder: string
  emptyText: string
  // 当前已保存、但已不在可选列表里的模型：只显示，不能再次选中。
  unavailable?: { id: string; name: string; code: string } | null
  disabled?: boolean
}>()
const modelId = defineModel<string>({ required: true })

type Option = { id: string; label: string; disabled: boolean }

const root = ref<HTMLElement | null>(null)
const list = ref<HTMLElement | null>(null)
// 候选列表最高 260px；下方放不下且上方更宽裕时向上展开，免得被弹窗滚动区域裁掉。
const dropUp = ref(false)
const listMaxHeight = 260
const listboxID = useId()
const open = ref(false)
const query = ref('')
const active = ref(-1)

const modelLabel = (model: { name: string; code: string }) => `${model.name} (${model.code})`
const unavailableOption = computed<Option | null>(() => {
  const current = props.unavailable
  if (!current || props.models.some((model) => model.id === current.id)) return null
  return { id: current.id, label: modelLabel(current), disabled: true }
})
const selectedLabel = computed(() => {
  if (!modelId.value) return props.noneLabel
  const model = props.models.find((item) => item.id === modelId.value)
  if (model) return modelLabel(model)
  return unavailableOption.value?.id === modelId.value ? unavailableOption.value.label : ''
})
const options = computed<Option[]>(() => {
  const keyword = query.value.trim().toLocaleLowerCase()
  const matched = props.models
    .filter(
      (model) =>
        !keyword ||
        [model.name, model.code, model.publisherProviderName || ''].some((value) =>
          value.toLocaleLowerCase().includes(keyword),
        ),
    )
    .map((model) => ({ id: model.id, label: modelLabel(model), disabled: false }))
  if (keyword) return matched
  const head: Option[] = [{ id: '', label: props.noneLabel, disabled: false }]
  return unavailableOption.value
    ? [...head, ...matched, unavailableOption.value]
    : [...head, ...matched]
})

function show() {
  if (props.disabled || open.value) return
  open.value = true
  query.value = ''
  dropUp.value = shouldDropUp()
  active.value = options.value.findIndex((option) => option.id === modelId.value)
}
function shouldDropUp() {
  const box = root.value?.getBoundingClientRect()
  if (!box) return false
  let top = 0
  let bottom = window.innerHeight
  for (let node = root.value?.parentElement; node; node = node.parentElement) {
    if (!/(auto|scroll|hidden)/.test(getComputedStyle(node).overflowY)) continue
    const bounds = node.getBoundingClientRect()
    top = Math.max(top, bounds.top)
    bottom = Math.min(bottom, bounds.bottom)
  }
  const below = bottom - box.bottom
  return below < listMaxHeight && box.top - top > below
}
function close() {
  open.value = false
  query.value = ''
}
function choose(option: Option) {
  if (option.disabled) return
  modelId.value = option.id
  close()
}
function onInput(event: Event) {
  query.value = (event.target as HTMLInputElement).value
  if (!open.value) dropUp.value = shouldDropUp()
  open.value = true
  active.value = options.value.findIndex((option) => !option.disabled)
}
function move(step: number) {
  if (!open.value) return show()
  const count = options.value.length
  if (!count) return
  let next = active.value
  for (let i = 0; i < count; i++) {
    next = (next + step + count) % count
    if (!options.value[next].disabled) break
  }
  active.value = next
  void nextTick(() => {
    list.value?.querySelectorAll('[role="option"]')[next]?.scrollIntoView({ block: 'nearest' })
  })
}
function onEnter(event: KeyboardEvent) {
  // 下拉展开时回车只选中候选项，不提交外层表单。
  if (!open.value) return
  event.preventDefault()
  const option = options.value[active.value]
  if (option) choose(option)
}
</script>
<template>
  <div ref="root" class="model-search-select" :class="{ open }">
    <input
      :id="inputId"
      :value="open ? query : selectedLabel"
      type="search"
      role="combobox"
      autocomplete="off"
      aria-autocomplete="list"
      :aria-controls="listboxID"
      :aria-expanded="open"
      :placeholder="searchPlaceholder"
      :disabled="disabled"
      @focus="show"
      @click="show"
      @input="onInput"
      @blur="close"
      @keydown.down.prevent="move(1)"
      @keydown.up.prevent="move(-1)"
      @keydown.enter="onEnter"
      @keydown.esc.stop="close"
    />
    <Icon class="model-search-caret" name="arrow" :size="14" />
    <div
      v-if="open"
      :id="listboxID"
      ref="list"
      class="member-suggestions"
      :class="{ up: dropUp }"
      role="listbox"
      @mousedown.prevent
    >
      <button
        v-for="(option, index) in options"
        :key="option.id || '-'"
        type="button"
        role="option"
        tabindex="-1"
        :class="{ active: index === active }"
        :aria-selected="option.id === modelId"
        :disabled="option.disabled"
        @click="choose(option)"
      >
        <span>{{ option.label }}</span>
      </button>
      <p v-if="!options.length" class="autocomplete-empty">{{ emptyText }}</p>
    </div>
  </div>
</template>
<style scoped>
.model-search-select {
  position: relative;
  min-width: 0;
}
.model-search-select input {
  padding-right: 32px;
  cursor: pointer;
}
.model-search-select.open input {
  cursor: text;
}
.model-search-select input::-webkit-search-cancel-button {
  display: none;
}
.model-search-caret {
  position: absolute;
  top: 50%;
  right: 11px;
  color: var(--muted);
  pointer-events: none;
  transform: translateY(-50%) rotate(90deg);
  transition: transform 160ms ease;
}
.model-search-select.open .model-search-caret {
  transform: translateY(-50%) rotate(-90deg);
}
.member-suggestions.up {
  top: auto;
  bottom: calc(100% + 7px);
}
.member-suggestions button span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.member-suggestions button.active {
  background: var(--color-primary-soft);
}
.member-suggestions button[aria-selected='true'] {
  color: var(--color-primary);
}
.member-suggestions button:disabled {
  color: var(--muted);
  cursor: not-allowed;
}
</style>
