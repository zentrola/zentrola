import { stamp } from '../constants'
import type { MockContext, MockResult } from '../context'

// 知识库的内存模拟数据：一个知识库、两级分类、两篇文章（一篇失败）、一个已解析的 PDF。
export function createKnowledgeState() {
  let nextID = 5000n
  const next = () => String(nextID++)
  const bases: any[] = [
    {
      id: '4001',
      status: 'READY',
      name: '产品手册',
      description: '对外产品资料',
      embeddingModelId: '91',
      embeddingModelCode: 'text-embedding-v4',
      embeddingModelName: '文本向量 V4',
      rerankModelId: null,
      rerankModelCode: null,
      rerankModelName: null,
      visionModelId: null,
      visionModelCode: null,
      visionModelName: null,
      maxVectorDistance: 0.5,
      embeddingDimensions: 1024,
      embeddingVersion: 1,
      chunkTargetTokens: 400,
      chunkMaxTokens: 800,
      chunkOverlapTokens: 50,
      chunkConfigVersion: 1,
      reindexStartedAt: null,
      createdAt: stamp,
      updatedAt: stamp,
    },
  ]
  const categories: any[] = [
    { id: '4101', knowledgeBaseId: '4001', parentId: null, depth: 1, name: '产品', sortOrder: 0 },
    { id: '4102', knowledgeBaseId: '4001', parentId: '4101', depth: 2, name: '概览', sortOrder: 0 },
  ]
  const articles: any[] = [
    {
      id: '4201',
      knowledgeBaseId: '4001',
      categoryId: '4102',
      status: 'READY',
      title: '请假制度',
      content: '# 请假\n\n请假需要提前三天申请。',
      contentHash: 'a'.repeat(64),
      sortOrder: 0,
      chunkCount: 1,
      tokenCount: 20,
      attemptCount: 1,
      lastError: null,
      processedAt: stamp,
      createdAt: stamp,
      updatedAt: stamp,
    },
    {
      id: '4202',
      knowledgeBaseId: '4001',
      categoryId: null,
      status: 'FAILED',
      title: '报销流程',
      content: '报销需要审批。',
      contentHash: 'b'.repeat(64),
      sortOrder: 0,
      chunkCount: 0,
      tokenCount: 0,
      attemptCount: 5,
      lastError: '向量化失败：UPSTREAM_TIMEOUT',
      processedAt: null,
      createdAt: stamp,
      updatedAt: stamp,
    },
  ]
  const files: any[] = [
    {
      id: '4301',
      knowledgeBaseId: '4001',
      categoryId: '4101',
      status: 'READY',
      title: '产品介绍',
      fileName: '产品介绍.pdf',
      fileType: 'PDF',
      fileSize: 204800,
      fileHash: 'c'.repeat(64),
      pageCount: 2,
      failedPageCount: 0,
      pages: [1, 2].map((pageNo) => ({
        pageNo,
        source: 'TEXT_LAYER',
        status: 'DONE',
        textChars: 16,
        garbledRatio: 0,
        imageCoverage: 0,
        invisibleText: false,
        contentChars: 16,
        lastError: null,
        parserVersion: 3,
        modelId: null,
        modelCode: null,
        modelName: null,
        inputTokens: null,
        outputTokens: null,
      })),
      content: '第一页：Zentrola 是模型网关。\f第二页：支持知识库检索。',
      contentHash: 'd'.repeat(64),
      sortOrder: 0,
      chunkCount: 1,
      tokenCount: 30,
      attemptCount: 1,
      lastError: null,
      parsedAt: stamp,
      processedAt: stamp,
      createdAt: stamp,
      updatedAt: stamp,
      original: '%PDF-1.7 mock',
    },
  ]
  const chunks: any[] = [
    {
      id: '4401',
      knowledgeBaseId: '4001',
      articleId: '4201',
      fileId: null,
      seq: 0,
      headingPath: '请假',
      content: '请假需要提前三天申请。',
      tokenCount: 20,
    },
    {
      id: '4402',
      knowledgeBaseId: '4001',
      articleId: null,
      fileId: '4301',
      seq: 0,
      headingPath: '',
      pageStart: 1,
      pageEnd: 2,
      content: 'Zentrola 是模型网关，支持知识库检索。',
      tokenCount: 30,
    },
  ]
  return {
    bases,
    categories,
    articles,
    files,
    chunks,
    next,
    requests: [] as Array<{ method: string; path: string; body: any; query: URLSearchParams }>,
    uploads: [] as Array<{ names: string[]; query: URLSearchParams }>,
    downloads: [] as string[],
  }
}

type KnowledgeState = ReturnType<typeof createKnowledgeState>

const article = ({ content: _, contentHash: __, ...rest }: any) => rest
const file = ({
  content: _,
  contentHash: __,
  original: ___,
  pages: ____,
  failedPageCount: _____,
  ...rest
}: any) => rest

function baseView(state: KnowledgeState, base: any) {
  const items = [...state.articles, ...state.files].filter(
    (item) => item.knowledgeBaseId === base.id,
  )
  return {
    ...base,
    articleCount: state.articles.filter((item) => item.knowledgeBaseId === base.id).length,
    fileCount: state.files.filter((item) => item.knowledgeBaseId === base.id).length,
    chunkCount: state.chunks.filter((chunk) => chunk.knowledgeBaseId === base.id).length,
    pendingCount: items.filter((item) => ['PENDING', 'PROCESSING'].includes(item.status)).length,
    failedCount: items.filter((item) => item.status === 'FAILED').length,
    authorizedGroups: base.authorizedGroups ?? [],
  }
}

function categoryView(state: KnowledgeState, category: any) {
  return {
    ...category,
    childCount: state.categories.filter((child) => child.parentId === category.id).length,
    articleCount: state.articles.filter((item) => item.categoryId === category.id).length,
    fileCount: state.files.filter((item) => item.categoryId === category.id).length,
    createdAt: stamp,
    updatedAt: stamp,
  }
}

function subtree(state: KnowledgeState, id: string) {
  const ids = new Set([id])
  for (let grew = true; grew; ) {
    grew = false
    for (const category of state.categories)
      if (category.parentId && ids.has(category.parentId) && !ids.has(category.id)) {
        ids.add(category.id)
        grew = true
      }
  }
  return ids
}

// 从 multipart 请求体里取出各文件的名称与内容（测试只上传小文本）。
function multipartFiles(raw: string) {
  const result: Array<{ name: string; content: string }> = []
  for (const part of raw.split(/--[-\w]+/)) {
    const name = part.match(/filename="([^"]*)"/)
    if (!name) continue
    const body = part.split('\r\n\r\n').slice(1).join('\r\n\r\n')
    result.push({ name: name[1], content: body.replace(/\r\n$/, '') })
  }
  return result
}

const pageOf = (ctx: MockContext, items: any[]) => {
  const sorted = [...items].sort((a, b) => (BigInt(a.id) > BigInt(b.id) ? -1 : 1))
  const after = ctx.url.searchParams.get('after')
  const limit = Number(ctx.url.searchParams.get('limit') ?? 50)
  const remaining = after ? sorted.filter((item) => BigInt(item.id) < BigInt(after)) : sorted
  const page = remaining.slice(0, limit)
  return ctx.reply({
    items: page,
    nextCursor: remaining.length > limit ? page.at(-1)?.id : null,
    total: sorted.length,
  })
}

export function handleKnowledge(ctx: MockContext): MockResult {
  const { method, segments, url, body, reply } = ctx
  if (!segments[0]?.startsWith('knowledge-')) return undefined
  const state = ctx.state.knowledge
  state.requests.push({
    method,
    path: ctx.path,
    body,
    query: new URLSearchParams(url.searchParams),
  })
  const notFound = () => reply(null, 404, 'NOT_FOUND')
  const [resource, id, action] = segments

  if (resource === 'knowledge-bases' && !id) {
    if (method === 'GET') {
      const status = url.searchParams.get('status')
      const keyword = (url.searchParams.get('keyword') ?? '').trim().toLowerCase()
      return pageOf(
        ctx,
        state.bases
          .filter(
            (base) =>
              (!status || base.status === status) && base.name.toLowerCase().includes(keyword),
          )
          .map((base) => baseView(state, base)),
      )
    }
    if (method === 'POST') {
      if (state.bases.some((base) => base.name === body.name))
        return reply(null, 409, 'KNOWLEDGE_BASE_NAME_EXISTS')
      const model = ctx.state.models.find((item: any) => item.id === body.embeddingModelId)
      const rerankModel = ctx.state.models.find((item: any) => item.id === body.rerankModelId)
      const parsingError = parsingFailure({ visionModelId: body.visionModelId })
      if (parsingError) return reply(null, 409, parsingError)
      const visionModel = ctx.state.models.find((item: any) => item.id === body.visionModelId)
      const base = {
        id: state.next(),
        status: 'READY',
        name: body.name,
        description: body.description,
        embeddingModelId: body.embeddingModelId,
        embeddingModelCode: model?.code ?? '',
        embeddingModelName: model?.name ?? '',
        rerankModelId: body.rerankModelId ?? null,
        rerankModelCode: rerankModel?.code ?? null,
        rerankModelName: rerankModel?.name ?? null,
        visionModelId: body.visionModelId ?? null,
        visionModelCode: visionModel?.code ?? null,
        visionModelName: visionModel?.name ?? null,
        maxVectorDistance: body.maxVectorDistance ?? 0.5,
        embeddingDimensions: body.embeddingDimensions,
        embeddingVersion: 1,
        chunkTargetTokens: body.chunkTargetTokens,
        chunkMaxTokens: body.chunkMaxTokens,
        chunkOverlapTokens: body.chunkOverlapTokens,
        chunkConfigVersion: 1,
        reindexStartedAt: null,
        createdAt: stamp,
        updatedAt: stamp,
      }
      state.bases.push(base)
      return reply(baseView(state, base), 201)
    }
  }

  // 与后端一致：视觉模型必须是支持图片输入的已启用对话模型。
  function parsingFailure(parsing: any) {
    if (!parsing.visionModelId) return ''
    const model = ctx.state.models.find((item: any) => item.id === parsing.visionModelId)
    return model?.status === 'ACTIVE' &&
      model.modelType === 'CHAT' &&
      model.inputModalities.includes('IMAGE')
      ? ''
      : 'KNOWLEDGE_VISION_MODEL_UNAVAILABLE'
  }
  function applyParsing(base: any, parsing: any) {
    const model = ctx.state.models.find((item: any) => item.id === parsing.visionModelId)
    Object.assign(base, {
      visionModelId: parsing.visionModelId ?? null,
      visionModelCode: model?.code ?? null,
      visionModelName: model?.name ?? null,
    })
  }

  // 与后端一致：重排序模型必须是 RERANK 模型，名称与检索设置一起保存，失败时都不修改。
  const rerankModelOf = (retrieval: any) =>
    ctx.state.models.find((item: any) => item.id === retrieval.rerankModelId)
  const retrievalFailure = (retrieval: any) =>
    retrieval.rerankModelId && rerankModelOf(retrieval)?.modelType !== 'RERANK'
      ? 'KNOWLEDGE_RERANK_MODEL_UNAVAILABLE'
      : ''
  const applyRetrieval = (base: any, retrieval: any) => {
    const model = rerankModelOf(retrieval)
    Object.assign(base, {
      rerankModelId: retrieval.rerankModelId ?? null,
      rerankModelCode: model?.code ?? null,
      rerankModelName: model?.name ?? null,
      maxVectorDistance: retrieval.maxVectorDistance,
    })
  }

  if (resource === 'knowledge-bases' && id) {
    const base = state.bases.find((item) => item.id === id)
    if (!base) return notFound()
    if (!action) {
      if (method === 'GET') return reply(baseView(state, base))
      if (method === 'PATCH') {
        const failure =
          (body.retrieval && retrievalFailure(body.retrieval)) ||
          (body.parsing && parsingFailure(body.parsing))
        if (failure) return reply(null, 409, failure)
        Object.assign(base, { name: body.name, description: body.description })
        if (body.retrieval) applyRetrieval(base, body.retrieval)
        if (body.parsing) applyParsing(base, body.parsing)
        return reply(baseView(state, base))
      }
      if (method === 'DELETE') {
        state.bases.splice(state.bases.indexOf(base), 1)
        return reply({ deleted: true })
      }
    }
    if (action === 'status' && method === 'POST') {
      base.status = body.status === 'ACTIVE' ? 'READY' : 'DISABLED'
      return reply(baseView(state, base))
    }
    if (action === 'reindex-estimate' && method === 'POST') {
      const view = baseView(state, base)
      const chunking =
        body.chunkTargetTokens !== base.chunkTargetTokens ||
        body.chunkMaxTokens !== base.chunkMaxTokens ||
        body.chunkOverlapTokens !== base.chunkOverlapTokens
      const embedding =
        chunking ||
        body.embeddingModelId !== base.embeddingModelId ||
        body.embeddingDimensions !== base.embeddingDimensions
      return reply({
        embeddingChanged: embedding,
        chunkingChanged: chunking,
        articleCount: view.articleCount,
        fileCount: view.fileCount,
        chunkCount: view.chunkCount,
        estimatedTokens: 50,
      })
    }
    if (action === 'reconfigure' && method === 'POST') {
      if (body.info && state.bases.some((item) => item !== base && item.name === body.info.name))
        return reply(null, 409, 'KNOWLEDGE_BASE_NAME_EXISTS')
      const failure =
        (body.retrieval && retrievalFailure(body.retrieval)) ||
        (body.parsing && parsingFailure(body.parsing))
      if (failure) return reply(null, 409, failure)
      if (body.retrieval) applyRetrieval(base, body.retrieval)
      if (body.parsing) applyParsing(base, body.parsing)
      Object.assign(base, {
        ...body.info,
        status: 'REINDEXING',
        reindexStartedAt: stamp,
        embeddingVersion: base.embeddingVersion + 1,
        embeddingModelId: body.embeddingModelId,
        embeddingDimensions: body.embeddingDimensions,
        chunkTargetTokens: body.chunkTargetTokens,
        chunkMaxTokens: body.chunkMaxTokens,
        chunkOverlapTokens: body.chunkOverlapTokens,
      })
      for (const item of [...state.articles, ...state.files])
        if (item.knowledgeBaseId === base.id)
          Object.assign(item, { status: 'PENDING', chunkCount: 0 })
      state.chunks.splice(
        0,
        state.chunks.length,
        ...state.chunks.filter((c) => c.knowledgeBaseId !== base.id),
      )
      return reply(baseView(state, base))
    }
    if (action === 'categories') {
      if (method === 'GET')
        return reply(
          state.categories
            .filter((category) => category.knowledgeBaseId === base.id)
            .map((category) => categoryView(state, category)),
        )
      if (method === 'POST') {
        const parent = state.categories.find((category) => category.id === body.parentId)
        if (body.parentId && !parent) return reply(null, 404, 'KNOWLEDGE_CATEGORY_NOT_FOUND')
        if (parent && parent.depth >= 3) return reply(null, 422, 'KNOWLEDGE_CATEGORY_TOO_DEEP')
        const category = {
          id: state.next(),
          knowledgeBaseId: base.id,
          parentId: body.parentId,
          depth: parent ? parent.depth + 1 : 1,
          name: body.name,
          sortOrder: body.sortOrder,
        }
        state.categories.push(category)
        return reply(categoryView(state, category), 201)
      }
    }
    const listFilter = (item: any) => {
      const category = url.searchParams.get('categoryId')
      const status = url.searchParams.get('status')
      const keyword = url.searchParams.get('keyword')?.toLowerCase()
      const fileType = url.searchParams.get('fileType')
      return (
        item.knowledgeBaseId === base.id &&
        (!category || (item.categoryId && subtree(state, category).has(item.categoryId))) &&
        (!status || item.status === status) &&
        (!fileType || item.fileType === fileType) &&
        (!keyword || `${item.title} ${item.fileName ?? ''}`.toLowerCase().includes(keyword))
      )
    }
    if (action === 'articles') {
      if (method === 'GET') return pageOf(ctx, state.articles.filter(listFilter).map(article))
      if (method === 'POST') {
        const created = {
          id: state.next(),
          knowledgeBaseId: base.id,
          categoryId: body.categoryId,
          status: 'PENDING',
          title: body.title,
          content: body.content,
          contentHash: 'e'.repeat(64),
          sortOrder: body.sortOrder,
          chunkCount: 0,
          tokenCount: 0,
          attemptCount: 0,
          lastError: null,
          processedAt: null,
          createdAt: stamp,
          updatedAt: stamp,
        }
        state.articles.push(created)
        return reply(created, 201)
      }
    }
    if (action === 'files') {
      if (method === 'GET') return pageOf(ctx, state.files.filter(listFilter).map(file))
      if (method === 'POST') {
        const uploaded = multipartFiles(ctx.req.postDataBuffer()?.toString('utf8') ?? '')
        state.uploads.push({
          names: uploaded.map((item) => item.name),
          query: new URLSearchParams(url.searchParams),
        })
        const allowDuplicate = url.searchParams.get('allowDuplicate') === 'true'
        const items = uploaded.map(({ name, content }) => {
          const extension = name.split('.').pop()?.toLowerCase() ?? ''
          if (!['md', 'markdown', 'txt', 'pdf'].includes(extension))
            return {
              fileName: name,
              outcome: 'REJECTED',
              file: null,
              duplicates: [],
              error: { code: 'KNOWLEDGE_FILE_TYPE_UNSUPPORTED', message: 'unsupported' },
            }
          const duplicates = state.files
            .filter((item) => item.knowledgeBaseId === base.id && item.original === content)
            .map((item) => ({
              id: item.id,
              title: item.title,
              fileName: item.fileName,
              createdAt: stamp,
            }))
          if (duplicates.length && !allowDuplicate)
            return { fileName: name, outcome: 'DUPLICATE', file: null, duplicates, error: null }
          const created = {
            id: state.next(),
            knowledgeBaseId: base.id,
            categoryId: url.searchParams.get('categoryId'),
            status: 'PENDING',
            title: name.replace(/\.[^.]+$/, ''),
            fileName: name,
            fileType: extension === 'pdf' ? 'PDF' : extension === 'txt' ? 'TEXT' : 'MARKDOWN',
            fileSize: content.length,
            fileHash: 'f'.repeat(64),
            pageCount: null,
            content: extension === 'pdf' ? null : content,
            contentHash: null,
            sortOrder: 0,
            chunkCount: 0,
            tokenCount: 0,
            attemptCount: 0,
            lastError: null,
            parsedAt: null,
            processedAt: null,
            createdAt: stamp,
            updatedAt: stamp,
            original: content,
          }
          state.files.push(created)
          return {
            fileName: name,
            outcome: 'CREATED',
            file: file(created),
            duplicates,
            error: null,
          }
        })
        return reply({ items })
      }
    }
    if (action === 'search' && method === 'POST') {
      const terms = String(body.query).split(/\s+/).filter(Boolean)
      const hits = state.chunks
        .filter(
          (chunk) =>
            chunk.knowledgeBaseId === base.id && terms.some((term) => chunk.content.includes(term)),
        )
        .slice(0, body.topK)
        .map((chunk, index) => {
          const source = chunk.articleId
            ? state.articles.find((item) => item.id === chunk.articleId)
            : state.files.find((item) => item.id === chunk.fileId)
          const category = state.categories.find((item) => item.id === source?.categoryId)
          return {
            chunkId: chunk.id,
            sourceType: chunk.articleId ? 'ARTICLE' : 'FILE',
            sourceId: source?.id,
            title: source?.title,
            ...(chunk.fileId ? { fileName: source?.fileName } : {}),
            categoryPath: category ? [category.name] : [],
            headingPath: chunk.headingPath,
            ...(chunk.pageStart ? { pageStart: chunk.pageStart, pageEnd: chunk.pageEnd } : {}),
            content: chunk.content,
            score: 0.0328 - index * 0.001,
            vectorRank: index + 1,
            vectorDistance: 0.18,
            ...(index === 0 ? { keywordRank: 1 } : {}),
          }
        })
      const view = baseView(state, base)
      return reply({
        mode: 'HYBRID',
        keywords: terms,
        reindexing: base.status === 'REINDEXING',
        progress:
          base.status === 'REINDEXING'
            ? {
                done: view.articleCount + view.fileCount - view.pendingCount,
                total: view.articleCount + view.fileCount,
              }
            : null,
        results: hits,
        timing: { embedMs: 120, vectorMs: 8, keywordMs: 5, totalMs: 135 },
      })
    }
  }

  if (resource === 'knowledge-categories' && id) {
    const category = state.categories.find((item) => item.id === id)
    if (!category) return notFound()
    if (method === 'PATCH') {
      if (body.parentId && subtree(state, id).has(body.parentId))
        return reply(null, 422, 'KNOWLEDGE_CATEGORY_CYCLE')
      const parent = state.categories.find((item) => item.id === body.parentId)
      Object.assign(category, {
        name: body.name,
        parentId: body.parentId,
        sortOrder: body.sortOrder,
        depth: parent ? parent.depth + 1 : 1,
      })
      return reply(categoryView(state, category))
    }
    if (method === 'DELETE') {
      const view = categoryView(state, category)
      if (view.childCount || view.articleCount || view.fileCount)
        return reply(null, 409, 'KNOWLEDGE_CATEGORY_NOT_EMPTY')
      state.categories.splice(state.categories.indexOf(category), 1)
      return reply({ deleted: true })
    }
  }

  if (resource === 'knowledge-articles' && id) {
    const item = state.articles.find((entry) => entry.id === id)
    if (!item) return notFound()
    if (!action && method === 'GET') return reply(item)
    if (!action && method === 'PATCH') {
      if (body.content !== item.content)
        Object.assign(item, { status: 'PENDING', content: body.content })
      Object.assign(item, {
        title: body.title,
        categoryId: body.categoryId,
        sortOrder: body.sortOrder,
      })
      return reply(item)
    }
    if (!action && method === 'DELETE') {
      state.articles.splice(state.articles.indexOf(item), 1)
      return reply({ deleted: true })
    }
    if (action === 'retry' && method === 'POST') {
      if (item.status !== 'FAILED') return reply(null, 409, 'KNOWLEDGE_NOT_RETRYABLE')
      Object.assign(item, { status: 'PENDING', attemptCount: 0, lastError: null })
      return reply(item)
    }
    if (action === 'chunks' && method === 'GET')
      return reply(
        state.chunks
          .filter((chunk) => chunk.articleId === id)
          .map(({ articleId: _, fileId: __, knowledgeBaseId: ___, ...chunk }) => ({
            ...chunk,
            embedded: true,
            embeddingVersion: 1,
            createdAt: stamp,
            updatedAt: stamp,
          })),
      )
  }

  if (resource === 'knowledge-files' && id) {
    const item = state.files.find((entry) => entry.id === id)
    if (!item) return notFound()
    if (!action && method === 'GET') {
      const { original: _, pages: __, ...detail } = item
      return reply({ failedPageCount: 0, ...detail })
    }
    if (!action && method === 'PATCH') {
      Object.assign(item, {
        title: body.title,
        categoryId: body.categoryId,
        sortOrder: body.sortOrder,
      })
      return reply(file(item))
    }
    if (!action && method === 'DELETE') {
      state.files.splice(state.files.indexOf(item), 1)
      return reply({ deleted: true })
    }
    if (action === 'download' && method === 'GET') {
      state.downloads.push(id)
      return ctx.route.fulfill({
        status: 200,
        contentType: item.fileType === 'PDF' ? 'application/pdf' : 'text/plain; charset=utf-8',
        body: item.original,
      })
    }
    if (action === 'retry' && method === 'POST') {
      if (item.status !== 'FAILED') return reply(null, 409, 'KNOWLEDGE_NOT_RETRYABLE')
      Object.assign(item, { status: 'PENDING', attemptCount: 0, lastError: null })
      return reply(file(item))
    }
    if (action === 'reparse' && method === 'POST') {
      if (item.fileType !== 'PDF' || !['READY', 'FAILED'].includes(item.status))
        return reply(null, 409, 'KNOWLEDGE_FILE_NOT_REPARSABLE')
      Object.assign(item, {
        status: 'PENDING',
        content: null,
        contentHash: null,
        failedPageCount: 0,
        attemptCount: 0,
        lastError: null,
      })
      if (!body.onlyFailedPages) item.pages = []
      return reply(file(item))
    }
    if (action === 'pages' && method === 'GET') return reply(item.pages ?? [])
    if (action === 'chunks' && method === 'GET')
      return reply(
        state.chunks
          .filter((chunk) => chunk.fileId === id)
          .map(({ articleId: _, fileId: __, knowledgeBaseId: ___, ...chunk }) => ({
            ...chunk,
            embedded: true,
            embeddingVersion: 1,
            createdAt: stamp,
            updatedAt: stamp,
          })),
      )
  }
  return notFound()
}
