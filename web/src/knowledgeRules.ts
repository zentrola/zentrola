import { validText } from './composables'
import type { KnowledgeBase, KnowledgeCategory } from './knowledge'
import type { Model } from './types'

// 与后端约束一致的上限。
export const maxCategoryDepth = 3
export const maxVectorDimensions = 2000
export const minChunkTokens = 50
export const maxChunkTokens = 8000
export const maxArticleBytes = 1 << 20
export const maxSearchQueryBytes = 2000
export const maxSearchTopK = 20
export const defaultChunkConfig = { target: 400, max: 800, overlap: 50 }
// 向量相关度阈值是允许的最大余弦距离，取值 0.01～2，最多两位小数。
export const defaultMaxVectorDistance = 0.5
export const maxVectorDistanceLimit = 2
export const uploadAccept = '.md,.markdown,.txt,.pdf'

export type ArticleForm = { title: string; content: string; categoryId: string; sortOrder: string }
export type FileInfoForm = { title: string; categoryId: string; sortOrder: string }

export type CategoryNode = { category: KnowledgeCategory; depth: number }

function byOrder(a: KnowledgeCategory, b: KnowledgeCategory) {
  return a.sortOrder - b.sortOrder || (BigInt(a.id) < BigInt(b.id) ? -1 : 1)
}

// 把扁平的分类列表按父子关系展开成先序遍历的顺序，用于树和下拉选项的缩进展示。
export function flattenCategories(categories: KnowledgeCategory[]): CategoryNode[] {
  const children = new Map<string | null, KnowledgeCategory[]>()
  const ids = new Set(categories.map((category) => category.id))
  for (const category of categories) {
    // 父分类不在列表里（不应发生）时作为一级展示，避免整棵子树消失。
    const parent = category.parentId && ids.has(category.parentId) ? category.parentId : null
    children.set(parent, [...(children.get(parent) ?? []), category])
  }
  const result: CategoryNode[] = []
  const visit = (parent: string | null, depth: number) => {
    for (const category of [...(children.get(parent) ?? [])].sort(byOrder)) {
      result.push({ category, depth })
      visit(category.id, depth + 1)
    }
  }
  visit(null, 1)
  return result
}

// 分类的名称路径，如“产品 / 概览”；找不到时返回空串。
export function categoryPathLabel(categories: KnowledgeCategory[], id: string | null) {
  if (!id) return ''
  const byId = new Map(categories.map((category) => [category.id, category]))
  const names: string[] = []
  for (let current = byId.get(id); current && names.length <= maxCategoryDepth; ) {
    names.unshift(current.name)
    current = current.parentId ? byId.get(current.parentId) : undefined
  }
  return names.join(' / ')
}

// 分类自身及全部子孙的 ID。
export function subtreeIds(categories: KnowledgeCategory[], id: string) {
  const result = new Set([id])
  let grew = true
  while (grew) {
    grew = false
    for (const category of categories) {
      if (category.parentId && result.has(category.parentId) && !result.has(category.id)) {
        result.add(category.id)
        grew = true
      }
    }
  }
  return result
}

// 移动分类时可选的父分类：不能是自身或子孙，移动后整棵子树不能超过 3 级。
export function parentOptions(categories: KnowledgeCategory[], moving: KnowledgeCategory | null) {
  const nodes = flattenCategories(categories)
  if (!moving) return nodes.filter((node) => node.depth < maxCategoryDepth)
  const subtree = subtreeIds(categories, moving.id)
  const height =
    Math.max(...categories.filter((c) => subtree.has(c.id)).map((c) => c.depth)) - moving.depth + 1
  return nodes.filter(
    (node) => !subtree.has(node.category.id) && node.depth + height <= maxCategoryDepth,
  )
}

export function validCategoryName(name: string) {
  return validText(name, 128)
}

export function validSortOrder(value: string) {
  return /^-?\d{1,10}$/.test(value.trim()) && Math.abs(Number(value)) <= 2147483647
}

export type BaseConfigForm = {
  embeddingModelId: string
  embeddingDimensions: string
  chunkTargetTokens: string
  chunkMaxTokens: string
  chunkOverlapTokens: string
}

// 模型默认维度可以高于知识库索引上限；只有支持自定义维度时才能降维使用。
export function knowledgeModelCompatible(model: Model) {
  const dimensions = model.embeddingDimensions
  return (
    model.modelType === 'EMBEDDING' &&
    dimensions !== null &&
    dimensions >= 1 &&
    (dimensions <= maxVectorDimensions || model.supportsCustomDimensions) &&
    (model.maxInputTokens === null || model.maxInputTokens >= minChunkTokens)
  )
}

export function defaultKnowledgeDimensions(model: Model) {
  return knowledgeModelCompatible(model)
    ? String(Math.min(model.embeddingDimensions!, maxVectorDimensions))
    : ''
}

// 模型输入上限只是硬约束；常规切块仍以 400/800 Token 为上限，避免长上下文模型产生过大的检索片段。
export function recommendedChunkConfig(model?: Model) {
  const max = Math.min(defaultChunkConfig.max, model?.maxInputTokens ?? defaultChunkConfig.max)
  const target = Math.max(minChunkTokens, Math.min(defaultChunkConfig.target, Math.floor(max / 2)))
  return { target, max, overlap: Math.min(defaultChunkConfig.overlap, Math.floor(target / 8)) }
}

// 解析向量相关度阈值输入，无效时返回 null。
export function parseMaxVectorDistance(value: string) {
  const text = value.trim()
  if (!/^\d+(\.\d{1,2})?$/.test(text)) return null
  const parsed = Number(text)
  return parsed > 0 && parsed <= maxVectorDistanceLimit ? parsed : null
}

// 表单中的切块最大长度是否不超过模型的单次输入上限；上限未知时视为满足。
export function chunksFitModel(form: BaseConfigForm, model: Model) {
  const max = integer(form.chunkMaxTokens)
  return Number.isFinite(max) && (model.maxInputTokens === null || max <= model.maxInputTokens)
}

function integer(value: string) {
  return /^\d{1,6}$/.test(value.trim()) ? Number(value) : NaN
}

// 返回配置表单的第一个错误的文案键；通过时返回空串。与后端的校验规则保持一致。
export function vectorConfigError(form: BaseConfigForm, model: Model | undefined) {
  if (!form.embeddingModelId || !model) return 'knowledge.errors.modelRequired'
  const dimensions = integer(form.embeddingDimensions)
  const defaultDimensions = model.embeddingDimensions ?? maxVectorDimensions
  if (!(dimensions >= 1 && dimensions <= Math.min(maxVectorDimensions, defaultDimensions)))
    return 'knowledge.errors.dimensions'
  if (!model.supportsCustomDimensions && dimensions !== defaultDimensions)
    return 'knowledge.errors.fixedDimensions'
  const target = integer(form.chunkTargetTokens)
  const max = integer(form.chunkMaxTokens)
  const overlap = integer(form.chunkOverlapTokens)
  if (!(target >= minChunkTokens && target <= maxChunkTokens)) return 'knowledge.errors.chunkTarget'
  if (!(max >= target && max <= maxChunkTokens)) return 'knowledge.errors.chunkMax'
  if (model.maxInputTokens && max > model.maxInputTokens) return 'knowledge.errors.chunkMaxModel'
  if (!(overlap >= 0 && overlap < target)) return 'knowledge.errors.chunkOverlap'
  return ''
}

export function vectorConfigPayload(form: BaseConfigForm) {
  return {
    embeddingModelId: form.embeddingModelId,
    embeddingDimensions: Number(form.embeddingDimensions),
    chunkTargetTokens: Number(form.chunkTargetTokens),
    chunkMaxTokens: Number(form.chunkMaxTokens),
    chunkOverlapTokens: Number(form.chunkOverlapTokens),
  }
}

export function configForm(base: KnowledgeBase | null, model?: Model): BaseConfigForm {
  const recommended = recommendedChunkConfig(model)
  return base
    ? {
        embeddingModelId: base.embeddingModelId,
        embeddingDimensions: String(base.embeddingDimensions),
        chunkTargetTokens: String(base.chunkTargetTokens),
        chunkMaxTokens: String(base.chunkMaxTokens),
        chunkOverlapTokens: String(base.chunkOverlapTokens),
      }
    : {
        embeddingModelId: model?.id ?? '',
        embeddingDimensions: model ? defaultKnowledgeDimensions(model) : '',
        chunkTargetTokens: String(recommended.target),
        chunkMaxTokens: String(recommended.max),
        chunkOverlapTokens: String(recommended.overlap),
      }
}

// 重新处理的进度：已处理完的文章与文件 / 总数。
export function reindexProgress(base: KnowledgeBase) {
  const total = base.articleCount + base.fileCount
  return { done: Math.max(total - base.pendingCount, 0), total }
}

// 上传结果与提交的文件按下标一一对应（后端按上传顺序逐个返回）。同名文件可能内容不同，
// 重传重复文件时按下标挑选和替换，不能按文件名。
export function duplicateIndexes(results: { outcome: string }[]) {
  return results.flatMap((item, index) => (item.outcome === 'DUPLICATE' ? [index] : []))
}

export function replaceResults<T>(results: T[], indexes: number[], replacements: T[]) {
  const next = [...results]
  indexes.forEach((target, position) => {
    if (position < replacements.length) next[target] = replacements[position]
  })
  return next
}

export function byteSize(value: number) {
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 / 1024).toFixed(1)} MB`
}

export function utf8Bytes(value: string) {
  return new TextEncoder().encode(value).length
}

const escapes: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}
function escapeHtml(text: string) {
  return text.replace(/[&<>"']/g, (char) => escapes[char])
}
function inline(text: string) {
  return escapeHtml(text)
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
}

// 简单的 Markdown 预览：标题、段落、列表、引用、围栏代码与行内代码、粗体。所有文本先转义再拼接，
// 不解析链接、图片和原始 HTML，结果可以安全地用于 v-html。
export function markdownPreview(source: string) {
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const html: string[] = []
  let paragraph: string[] = []
  let list: { ordered: boolean; items: string[] } | null = null
  const flushParagraph = () => {
    if (paragraph.length) html.push(`<p>${inline(paragraph.join(' '))}</p>`)
    paragraph = []
  }
  const flushList = () => {
    if (!list) return
    const tag = list.ordered ? 'ol' : 'ul'
    html.push(`<${tag}>${list.items.map((item) => `<li>${inline(item)}</li>`).join('')}</${tag}>`)
    list = null
  }
  for (let index = 0; index < lines.length; index++) {
    const line = lines[index]
    const fence = line.match(/^\s{0,3}(```|~~~)/)
    if (fence) {
      flushParagraph()
      flushList()
      const code: string[] = []
      for (index++; index < lines.length && !lines[index].trimStart().startsWith(fence[1]); index++)
        code.push(lines[index])
      html.push(`<pre><code>${escapeHtml(code.join('\n'))}</code></pre>`)
      continue
    }
    const heading = line.match(/^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/)
    const item = line.match(/^\s{0,3}(?:([-*+])|(\d+)[.)])\s+(.*)$/)
    const quote = line.match(/^\s{0,3}>\s?(.*)$/)
    if (!line.trim()) {
      flushParagraph()
      flushList()
    } else if (heading) {
      flushParagraph()
      flushList()
      html.push(`<h${heading[1].length}>${inline(heading[2])}</h${heading[1].length}>`)
    } else if (item) {
      flushParagraph()
      const ordered = Boolean(item[2])
      if (list && list.ordered !== ordered) flushList()
      list ??= { ordered, items: [] }
      list.items.push(item[3])
    } else if (quote) {
      flushParagraph()
      flushList()
      html.push(`<blockquote>${inline(quote[1])}</blockquote>`)
    } else {
      flushList()
      paragraph.push(line.trim())
    }
  }
  flushParagraph()
  flushList()
  return html.join('\n')
}
