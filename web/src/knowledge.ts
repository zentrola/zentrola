import { all, api, download, upload } from './api'

// 知识库管理接口的类型与调用。64 位 ID 一律按字符串传递。

export type KnowledgeBaseStatus = 'READY' | 'REINDEXING' | 'DISABLED'
export type KnowledgeItemStatus = 'PENDING' | 'PROCESSING' | 'READY' | 'FAILED'
export type KnowledgeFileType = 'MARKDOWN' | 'TEXT' | 'PDF'

export interface KnowledgeBase {
  id: string
  status: KnowledgeBaseStatus
  name: string
  description: string
  embeddingModelId: string
  embeddingModelCode: string
  embeddingModelName: string
  rerankModelId: string | null
  rerankModelCode: string | null
  rerankModelName: string | null
  // 转写 PDF 扫描页和乱码页的视觉模型，未绑定时为 null。
  visionModelId: string | null
  visionModelCode: string | null
  visionModelName: string | null
  maxVectorDistance: number
  embeddingDimensions: number
  embeddingVersion: number
  chunkTargetTokens: number
  chunkMaxTokens: number
  chunkOverlapTokens: number
  chunkConfigVersion: number
  reindexStartedAt: string | null
  articleCount: number
  fileCount: number
  chunkCount: number
  pendingCount: number
  failedCount: number
  createdAt: string
  updatedAt: string
  // 授权了该知识库的分组，只读展示；授权在用户分组页修改。
  authorizedGroups: AuthorizedGroup[]
}

export interface AuthorizedGroup {
  id: string
  name: string
  status: 'ACTIVE' | 'DISABLED'
}

export interface VectorConfig {
  embeddingModelId: string
  embeddingDimensions: number
  chunkTargetTokens: number
  chunkMaxTokens: number
  chunkOverlapTokens: number
}

// 只影响检索、不触发重新处理的设置。
export interface RetrievalConfig {
  rerankModelId: string | null
  maxVectorDistance: number
}

// 解析 PDF 的设置，不触发重新处理；修改后只影响之后解析的文件。
export interface ParsingConfig {
  visionModelId: string | null
}

export interface ReindexEstimate {
  embeddingChanged: boolean
  chunkingChanged: boolean
  articleCount: number
  fileCount: number
  chunkCount: number
  estimatedTokens: number
}

export interface KnowledgeCategory {
  id: string
  knowledgeBaseId: string
  parentId: string | null
  depth: number
  name: string
  sortOrder: number
  childCount: number
  articleCount: number
  fileCount: number
  createdAt: string
  updatedAt: string
}

export interface KnowledgeArticle {
  id: string
  knowledgeBaseId: string
  categoryId: string | null
  status: KnowledgeItemStatus
  title: string
  byteSize: number
  sortOrder: number
  chunkCount: number
  tokenCount: number
  attemptCount: number
  lastError: string | null
  processedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface KnowledgeArticleDetail extends KnowledgeArticle {
  content: string
  contentHash: string
}

export interface KnowledgeFile {
  id: string
  knowledgeBaseId: string
  categoryId: string | null
  status: KnowledgeItemStatus
  title: string
  fileName: string
  fileType: KnowledgeFileType
  fileSize: number
  fileHash: string
  pageCount: number | null
  contentSize: number | null
  sortOrder: number
  chunkCount: number
  tokenCount: number
  attemptCount: number
  lastError: string | null
  parsedAt: string | null
  processedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface KnowledgeFileDetail extends KnowledgeFile {
  content: string | null
  contentHash: string | null
  failedPageCount: number
}

export type KnowledgePageSource = 'TEXT_LAYER' | 'VISION' | 'SKIPPED'
export type KnowledgePageStatus = 'DONE' | 'FAILED'

export interface KnowledgeFilePage {
  pageNo: number
  source: KnowledgePageSource
  status: KnowledgePageStatus
  textChars: number
  garbledRatio: number
  imageCoverage: number
  invisibleText: boolean
  contentChars: number
  lastError: string | null
  parserVersion: number
  // 转写这一页的视觉模型与 Token，没有调用模型时为 null。
  modelId: string | null
  modelCode: string | null
  modelName: string | null
  inputTokens: number | null
  outputTokens: number | null
}

export interface KnowledgeChunk {
  id: string
  seq: number
  headingPath: string
  pageStart?: number
  pageEnd?: number
  content: string
  tokenCount: number
  embedded: boolean
  embeddingVersion: number | null
  createdAt: string
  updatedAt: string
}

export interface DuplicateFile {
  id: string
  title: string
  fileName: string
  createdAt: string
}

export type UploadOutcome = 'CREATED' | 'DUPLICATE' | 'REJECTED'

export interface UploadItem {
  fileName: string
  outcome: UploadOutcome
  file: KnowledgeFile | null
  duplicates: DuplicateFile[]
  error: { code: string; message: string } | null
}

export type SearchMode = 'HYBRID' | 'VECTOR_ONLY' | 'KEYWORD_ONLY'

export interface SearchHit {
  chunkId: string
  sourceType: 'ARTICLE' | 'FILE'
  sourceId: string
  title: string
  fileName?: string
  categoryId?: string
  categoryPath: string[]
  headingPath: string
  pageStart?: number
  pageEnd?: number
  content: string
  score: number
  rerankScore?: number
  vectorRank?: number
  vectorDistance?: number
  keywordRank?: number
}

export interface SearchResult {
  mode: SearchMode
  keywords: string[]
  reindexing: boolean
  progress: { done: number; total: number } | null
  results: SearchHit[]
  rerankApplied: boolean
  rerankErrorCode?: string
  timing: {
    embedMs: number
    vectorMs: number
    keywordMs: number
    rerankMs: number
    totalMs: number
  }
}

const base = (id: string) => `/knowledge-bases/${encodeURIComponent(id)}`
const category = (id: string) => `/knowledge-categories/${encodeURIComponent(id)}`
const article = (id: string) => `/knowledge-articles/${encodeURIComponent(id)}`
const file = (id: string) => `/knowledge-files/${encodeURIComponent(id)}`

// 文件上传可能较大，读取与处理的时间按上传超时放宽。
const uploadTimeoutMs = 5 * 60 * 1000
const downloadTimeoutMs = 2 * 60 * 1000
const searchTimeoutMs = 60 * 1000

export const knowledgeApi = {
  allBases: (signal?: AbortSignal) => all<KnowledgeBase>('/knowledge-bases', { signal }),
  getBase: (id: string) => api<KnowledgeBase>(base(id)),
  createBase: (
    body: { name: string; description: string } & RetrievalConfig & ParsingConfig & VectorConfig,
  ) => api<KnowledgeBase>('/knowledge-bases', 'POST', body),
  // 名称、说明、检索与解析设置在同一事务中保存；retrieval、parsing 不传时不修改。
  updateBase: (
    id: string,
    body: {
      name: string
      description: string
      retrieval?: RetrievalConfig
      parsing?: ParsingConfig
    },
  ) => api<KnowledgeBase>(base(id), 'PATCH', body),
  estimate: (id: string, body: VectorConfig) =>
    api<ReindexEstimate>(`${base(id)}/reindex-estimate`, 'POST', body),
  reconfigure: (
    id: string,
    config: VectorConfig,
    info?: { name: string; description: string },
    retrieval?: RetrievalConfig,
    parsing?: ParsingConfig,
  ) =>
    api<KnowledgeBase>(`${base(id)}/reconfigure`, 'POST', { ...config, info, retrieval, parsing }),
  setBaseStatus: (id: string, enabled: boolean) =>
    api<KnowledgeBase>(`${base(id)}/status`, 'POST', { status: enabled ? 'ACTIVE' : 'DISABLED' }),
  deleteBase: (id: string) => api<void>(base(id), 'DELETE'),

  categories: (knowledgeBaseId: string, signal?: AbortSignal) =>
    api<KnowledgeCategory[]>(`${base(knowledgeBaseId)}/categories`, 'GET', undefined, { signal }),
  createCategory: (
    knowledgeBaseId: string,
    body: { name: string; parentId: string | null; sortOrder: number },
  ) => api<KnowledgeCategory>(`${base(knowledgeBaseId)}/categories`, 'POST', body),
  updateCategory: (
    id: string,
    body: { name: string; parentId: string | null; sortOrder: number },
  ) => api<KnowledgeCategory>(category(id), 'PATCH', body),
  deleteCategory: (id: string) => api<void>(category(id), 'DELETE'),

  getArticle: (id: string) => api<KnowledgeArticleDetail>(article(id)),
  createArticle: (
    knowledgeBaseId: string,
    body: { title: string; content: string; categoryId: string | null; sortOrder: number },
  ) => api<KnowledgeArticleDetail>(`${base(knowledgeBaseId)}/articles`, 'POST', body),
  updateArticle: (
    id: string,
    body: { title: string; content: string; categoryId: string | null; sortOrder: number },
  ) => api<KnowledgeArticleDetail>(article(id), 'PATCH', body),
  retryArticle: (id: string) => api<KnowledgeArticleDetail>(`${article(id)}/retry`, 'POST'),
  deleteArticle: (id: string) => api<void>(article(id), 'DELETE'),
  articleChunks: (id: string) => api<KnowledgeChunk[]>(`${article(id)}/chunks`),

  getFile: (id: string) => api<KnowledgeFileDetail>(file(id)),
  uploadFiles: (
    knowledgeBaseId: string,
    files: File[],
    options: { categoryId: string | null; allowDuplicate: boolean },
  ) => {
    const form = new FormData()
    for (const item of files) form.append('files', item, item.name)
    const query = new URLSearchParams()
    if (options.categoryId) query.set('categoryId', options.categoryId)
    if (options.allowDuplicate) query.set('allowDuplicate', 'true')
    const suffix = query.size ? `?${query}` : ''
    return upload<{ items: UploadItem[] }>(`${base(knowledgeBaseId)}/files${suffix}`, form, {
      timeoutMs: uploadTimeoutMs,
    })
  },
  updateFile: (id: string, body: { title: string; categoryId: string | null; sortOrder: number }) =>
    api<KnowledgeFile>(file(id), 'PATCH', body),
  retryFile: (id: string) => api<KnowledgeFile>(`${file(id)}/retry`, 'POST'),
  // 重新解析 PDF；onlyFailedPages 为 true 时复用已转写成功的页面，只重做失败的页面。
  reparseFile: (id: string, onlyFailedPages: boolean) =>
    api<KnowledgeFile>(`${file(id)}/reparse`, 'POST', { onlyFailedPages }),
  deleteFile: (id: string) => api<void>(file(id), 'DELETE'),
  fileChunks: (id: string) => api<KnowledgeChunk[]>(`${file(id)}/chunks`),
  filePages: (id: string) => api<KnowledgeFilePage[]>(`${file(id)}/pages`),
  downloadFile: (id: string) => download(`${file(id)}/download`, { timeoutMs: downloadTimeoutMs }),

  search: (
    knowledgeBaseId: string,
    body: { query: string; categoryId: string | null; topK: number },
  ) =>
    api<SearchResult>(`${base(knowledgeBaseId)}/search`, 'POST', body, {
      timeoutMs: searchTimeoutMs,
    }),
}

export const knowledgeListPath = {
  articles: (knowledgeBaseId: string) => `${base(knowledgeBaseId)}/articles`,
  files: (knowledgeBaseId: string) => `${base(knowledgeBaseId)}/files`,
}
