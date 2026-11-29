<script setup lang="ts">
// 字段旁的圆形提示图标，悬停、键盘聚焦或点按时显示说明文本，默认在右侧，
// 右侧空间不足（如居中的上传框）时用 placement="top" 显示在上方。
// 不设 title：浏览器原生提示会和自绘提示重复出现。
withDefaults(defineProps<{ text: string; symbol?: string; placement?: 'right' | 'top' }>(), {
  symbol: 'i',
  placement: 'right',
})
</script>

<template>
  <span
    class="field-help"
    :class="{ 'field-help-top': placement === 'top' }"
    role="img"
    tabindex="0"
    :aria-label="text"
    :data-tooltip="text"
    @click.prevent
    >{{ symbol }}</span
  >
</template>

<style scoped>
.field-help {
  position: relative;
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 15px;
  height: 15px;
  border: 1px solid #8ca0b2;
  border-radius: 50%;
  color: #60788d;
  font-size: 10px;
  font-weight: 700;
  line-height: 1;
  cursor: help;
}
.field-help::after {
  position: absolute;
  top: 50%;
  left: calc(100% + 8px);
  z-index: 3;
  width: max-content;
  max-width: 260px;
  padding: 6px 8px;
  border-radius: 5px;
  background: var(--color-sidebar);
  box-shadow: 0 4px 12px rgb(15 23 42 / 18%);
  color: #fff;
  content: attr(data-tooltip);
  font-size: var(--font-size-small);
  font-weight: 400;
  line-height: 1.5;
  opacity: 0;
  pointer-events: none;
  text-align: left;
  transform: translate(4px, -50%);
  transition:
    opacity 0.15s,
    transform 0.15s;
}
.field-help:hover::after,
.field-help:focus::after {
  opacity: 1;
  transform: translate(0, -50%);
}
.field-help-top::after {
  top: auto;
  bottom: calc(100% + 8px);
  left: 50%;
  transform: translate(-50%, 4px);
}
.field-help-top:hover::after,
.field-help-top:focus::after {
  transform: translate(-50%, 0);
}
.field-help:focus-visible {
  outline: 2px solid #bfdbfe;
  outline-offset: 2px;
}
</style>
