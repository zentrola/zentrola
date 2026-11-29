import type { ComputedRef, InjectionKey, Ref } from 'vue'
import type { KnowledgeCategory } from '../../knowledge'
import type { CategoryNode } from '../../knowledgeRules'

// 知识库树向各层节点共享的状态与操作，避免每一层都转发 props 和事件。
export type KnowledgeTreeContext = {
  branches: ComputedRef<ReadonlyMap<string | null, CategoryNode[]>>
  expandedIds: Readonly<Ref<ReadonlySet<string>>>
  selectedId: ComputedRef<string>
  busy: ComputedRef<boolean>
  countOf: (category: KnowledgeCategory) => number
  setExpanded: (id: string, open: boolean) => void
  select: (id: string) => void
  create: (parent: KnowledgeCategory) => void
  edit: (category: KnowledgeCategory) => void
  remove: (category: KnowledgeCategory) => void
}

export const knowledgeTreeKey: InjectionKey<KnowledgeTreeContext> = Symbol('knowledgeTree')
