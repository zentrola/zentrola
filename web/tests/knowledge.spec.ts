import { test, expect } from '@playwright/test'
import { stamp } from './mock/constants'
import { fixture } from './mock/fixture'
import { signIn, modal, navigateTo } from './mock/helpers'

const embeddingModel = {
  id: '91',
  code: 'text-embedding-v4',
  name: '文本向量 V4',
  status: 'ACTIVE',
  modelType: 'EMBEDDING',
  inputModalities: ['TEXT'],
  embeddingDimensions: 1024,
  supportsCustomDimensions: true,
  maxInputTokens: 8192,
  remark: '',
  publisherProviderId: null,
  publisherProviderName: null,
  createdAt: stamp,
  updatedAt: stamp,
}

const rerankModel = {
  ...embeddingModel,
  id: '94',
  code: 'bge-reranker-v2-m3',
  name: 'BGE 重排序',
  modelType: 'RERANK',
  embeddingDimensions: null,
  supportsCustomDimensions: false,
}

test.describe('知识库', () => {
  test('创建时可选重排序模型，编辑时切换不触发重新处理', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel, rerankModel)
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await page.getByRole('button', { name: '新建知识库' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('知识库名称').fill('重排序测试库')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    const rerank = dialog.getByRole('combobox', { name: '重排序模型', exact: true })
    const rerankOptions = dialog.getByRole('listbox').getByRole('option')
    await expect(rerank).toHaveValue('不使用')
    // 只列出重排序模型，可按编码搜索。
    await rerank.click()
    await expect(rerankOptions).toHaveText(['不使用', 'BGE 重排序 (bge-reranker-v2-m3)'])
    await rerank.fill('embedding')
    await expect(rerankOptions).toHaveCount(0)
    await expect(dialog.getByText('没有匹配的重排序模型')).toBeVisible()
    await rerank.fill('BGE-RERANKER')
    await rerankOptions.filter({ hasText: 'BGE 重排序' }).click()
    await expect(rerank).toHaveValue('BGE 重排序 (bge-reranker-v2-m3)')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    const created = state.knowledge.requests.find(
      (request) => request.method === 'POST' && request.path === '/knowledge-bases',
    )
    expect(created?.body).toMatchObject({ rerankModelId: '94', maxVectorDistance: 0.5 })
    const row = page.getByRole('row').filter({ hasText: '重排序测试库' })
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(rerank).toHaveValue('BGE 重排序 (bge-reranker-v2-m3)')
    await rerank.click()
    await rerankOptions.filter({ hasText: '不使用' }).click()
    await expect(rerank).toHaveValue('不使用')
    const distance = dialog.getByLabel('相关度阈值', { exact: true })
    await expect(distance).toHaveValue('0.5')
    await distance.fill('2.5')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('.toast')).toContainText('相关度阈值必须在 0.01 至 2 之间')
    await distance.fill('0.65')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    expect(state.knowledge.requests.some((request) => request.path.endsWith('/reconfigure'))).toBe(
      false,
    )
    // 名称、说明与检索设置一次提交。
    const updates = state.knowledge.requests.filter((request) => request.method === 'PATCH')
    expect(updates).toHaveLength(1)
    expect(updates[0].body).toEqual({
      name: '重排序测试库',
      description: '',
      retrieval: { rerankModelId: null, maxVectorDistance: 0.65 },
    })
    const saved = state.knowledge.bases.find((base) => base.name === '重排序测试库')
    expect(saved?.rerankModelId).toBeNull()
    expect(saved?.maxVectorDistance).toBe(0.65)
  })
  test('知识库可选绑定支持图片输入的视觉模型', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel, rerankModel)
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await page.getByRole('button', { name: '新建知识库' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('知识库名称').fill('扫描件资料库')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    const vision = dialog.getByRole('combobox', { name: '视觉模型', exact: true })
    const visionOptions = dialog.getByRole('listbox').getByRole('option')
    await expect(vision).toHaveValue('不使用')
    // 只列出支持图片输入的对话模型。
    await vision.click()
    await expect(visionOptions).toHaveText(['不使用', 'Claude Sonnet (claude-sonnet)'])
    // 按名称、编码搜索。
    await vision.fill('不存在')
    await expect(visionOptions).toHaveCount(0)
    await expect(dialog.getByText('没有匹配的视觉模型')).toBeVisible()
    await vision.fill('SONNET')
    await expect(visionOptions).toHaveText(['Claude Sonnet (claude-sonnet)'])
    // 回车选中高亮项，不提交表单。
    await vision.press('Enter')
    await expect(visionOptions).toHaveCount(0)
    await expect(dialog).toBeVisible()
    await expect(vision).toHaveValue('Claude Sonnet (claude-sonnet)')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    const created = state.knowledge.requests.find(
      (request) => request.method === 'POST' && request.path === '/knowledge-bases',
    )
    expect(created?.body).toMatchObject({ visionModelId: '72', rerankModelId: null })

    const row = page.getByRole('row').filter({ hasText: '扫描件资料库' })
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(vision).toHaveValue('Claude Sonnet (claude-sonnet)')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    // 没有修改时不提交解析设置。
    let updates = state.knowledge.requests.filter((request) => request.method === 'PATCH')
    expect(updates.at(-1)?.body.parsing).toBeUndefined()

    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await vision.click()
    await visionOptions.filter({ hasText: '不使用' }).click()
    await expect(vision).toHaveValue('不使用')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    updates = state.knowledge.requests.filter((request) => request.method === 'PATCH')
    expect(updates.at(-1)?.body).toMatchObject({ parsing: { visionModelId: null } })
    const saved = state.knowledge.bases.find((base) => base.name === '扫描件资料库')
    expect(saved?.visionModelId).toBeNull()
  })

  test('视觉模型已不可用时编辑弹窗保留当前值，后端拒绝时显示提示', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel)
    Object.assign(state.knowledge.bases[0], {
      visionModelId: '71',
      visionModelCode: 'deepseek-v4-flash',
      visionModelName: 'DeepSeek V4 Flash',
    })
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await page
      .getByRole('row')
      .filter({ hasText: '产品手册' })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const dialog = modal(page)
    const vision = dialog.getByRole('combobox', { name: '视觉模型', exact: true })
    await expect(vision).toHaveValue('DeepSeek V4 Flash (deepseek-v4-flash)')
    await vision.click()
    const visionList = dialog.getByRole('listbox')
    const current = visionList.getByRole('option', {
      name: 'DeepSeek V4 Flash (deepseek-v4-flash)',
    })
    await expect(current).toBeDisabled()
    await expect(current).toHaveAttribute('aria-selected', 'true')
    await visionList.getByRole('option', { name: 'Claude Sonnet (claude-sonnet)' }).click()
    await expect(vision).toHaveValue('Claude Sonnet (claude-sonnet)')
    // 打开弹窗后模型被去掉了图片输入：后端拒绝，弹窗保持打开。
    const sonnet = state.models.find((model) => model.id === '72')
    if (sonnet) sonnet.inputModalities = ['TEXT']
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('.toast')).toContainText('支持图片输入')
    await expect(dialog).toBeVisible()
    expect(state.knowledge.bases[0].visionModelId).toBe('71')
  })

  test('列表与编辑弹窗只读显示授权分组，新建后提示去分组授权', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel)
    state.knowledge.bases[0].authorizedGroups = [
      { id: '52', name: '客服组', status: 'ACTIVE' },
      { id: '51', name: '研发组', status: 'DISABLED' },
    ]
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await expect(page.getByRole('columnheader', { name: '授权分组' })).toBeVisible()
    const row = page.getByRole('row').filter({ hasText: '产品手册' })
    await expect(row).toContainText('客服组、研发组（已停用）')

    await row.getByRole('button', { name: '编辑', exact: true }).click()
    const dialog = modal(page)
    await expect(dialog.locator('.kb-authorized-groups')).toHaveText('客服组、研发组（已停用）')
    const help = dialog.locator('.form-row').filter({ hasText: '授权分组' }).locator('.field-help')
    await expect(help).toHaveText('!')
    await expect(help).toHaveAttribute('aria-label', /授权在“用户分组”页修改/)
    await dialog.getByRole('button', { name: '取消' }).click()
    await expect(dialog).toHaveCount(0)

    await page.getByRole('button', { name: '新建知识库' }).click()
    await expect(dialog.locator('.kb-authorized-groups')).toHaveCount(0)
    await dialog.getByLabel('知识库名称').fill('未授权的库')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('.toast')).toContainText(
      '知识库已创建。在“用户分组”中授权后，成员和应用才能检索。',
    )
    await expect(page.getByRole('row').filter({ hasText: '未授权的库' })).toContainText('-')
  })

  test('重排序模型不可用时显示对应提示', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel, rerankModel)
    state.knowledge.bases[0].rerankModelId = '91'
    state.knowledge.bases[0].rerankModelName = '文本向量 V4'
    state.knowledge.bases[0].rerankModelCode = 'text-embedding-v4'
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await page
      .getByRole('row')
      .filter({ hasText: '产品手册' })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const dialog = modal(page)
    // 已保存的模型不在可选列表里时仍显示当前值，但不能再选中。
    const rerank = dialog.getByRole('combobox', { name: '重排序模型', exact: true })
    await expect(rerank).toHaveValue('文本向量 V4 (text-embedding-v4)')
    await rerank.click()
    await expect(
      dialog.getByRole('listbox').getByRole('option', { name: '文本向量 V4 (text-embedding-v4)' }),
    ).toBeDisabled()
    await rerank.press('Escape')
    await dialog.getByLabel('相关度阈值', { exact: true }).fill('0.6')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('.toast')).toContainText('API Key 凭证的服务商的重排序模型')
  })
  test('知识库名称与状态共同筛选，翻页保留条件，重置恢复完整列表', async ({ page }) => {
    const state = await fixture(page)
    const seed = state.knowledge.bases[0]
    for (let index = 1; index <= 21; index++) {
      state.knowledge.bases.push({ ...seed, id: String(4100 + index), name: `PDF_${index}` })
    }
    state.knowledge.bases.push({ ...seed, id: '4200', name: 'PDF_停用', status: 'DISABLED' })
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    const filters = page.getByRole('search')
    const name = filters.getByRole('searchbox', { name: '知识库名称' })
    const status = filters.getByRole('combobox', { name: '状态' })
    const pagination = page.getByRole('navigation', { name: '列表分页' })
    await name.fill('  pdf_  ')
    await status.selectOption('READY')
    await filters.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(pagination).toContainText('共 21 条')
    await expect(page.getByText('PDF_停用', { exact: true })).toHaveCount(0)
    await pagination.getByRole('button', { name: '下一页' }).click()
    await expect(pagination).toContainText('第 2 / 2 页')
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.getByText('PDF_1', { exact: true })).toBeVisible()
    expect(Object.fromEntries(state.knowledge.requests.at(-1)!.query)).toMatchObject({
      keyword: 'pdf_',
      status: 'READY',
      after: '4102',
    })
    await filters.getByRole('button', { name: '重置', exact: true }).click()
    await expect(name).toHaveValue('')
    await expect(status).toHaveValue('')
    await expect(pagination).toContainText('第 1 / 2 页')
    await expect(pagination).toContainText('共 23 条')
    await expect(page.getByText('PDF_停用', { exact: true })).toBeVisible()
  })

  test('编辑包含新建的全部配置，确认后一起保存，并可从行内删除', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel)
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    const row = page.getByRole('row').filter({ hasText: '产品手册' })
    await expect(row.locator('.row-actions button')).toHaveText(['编辑', '删除'])
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    const dialog = modal(page)
    await expect(dialog.getByLabel('知识库名称')).toHaveValue('产品手册')
    await expect(dialog.getByLabel('说明')).toHaveValue('对外产品资料')
    await expect(dialog.getByLabel('向量模型', { exact: true })).toHaveValue('91')
    await expect(dialog.getByLabel('向量维度')).toHaveValue('1024')
    // 编辑时多一行只读的“授权分组”，同样带感叹号提示。
    await expect(dialog.locator('.form-label-with-help .field-help')).toHaveText([
      '!',
      '!',
      '!',
      '!',
      '!',
      '!',
      '!',
    ])
    const chunkHelp = dialog.getByRole('img', { name: /新建时按模型输入上限自动设置/ })
    await chunkHelp.hover()
    await expect
      .poll(() => chunkHelp.evaluate((element) => getComputedStyle(element, '::after').opacity))
      .toBe('1')
    const chunks = dialog.getByRole('group', { name: '切块参数' })
    await expect(chunks.getByLabel('最大长度')).toHaveValue('800')
    await expect(chunks.getByLabel('重叠长度')).toHaveValue('50')
    await expect(chunks.getByLabel('目标长度')).toHaveAttribute('readonly', '')
    await expect(chunks.getByLabel('最大长度')).toHaveAttribute('readonly', '')
    await dialog.getByLabel('知识库名称').fill('新版手册')
    await dialog.getByLabel('说明').fill('更新后的说明')
    await chunks.getByLabel('重叠长度').fill('40')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog.getByRole('status')).toContainText('切块参数变化')
    expect(state.knowledge.bases[0]).toMatchObject({ name: '产品手册', chunkOverlapTokens: 50 })
    await dialog.getByRole('button', { name: '确认并重新处理' }).click()
    await expect(dialog).toHaveCount(0)
    expect(state.knowledge.bases[0]).toMatchObject({
      name: '新版手册',
      description: '更新后的说明',
      chunkTargetTokens: 400,
      chunkOverlapTokens: 40,
      status: 'REINDEXING',
    })

    await page
      .getByRole('row')
      .filter({ hasText: '新版手册' })
      .getByRole('button', { name: '删除', exact: true })
      .click()
    await expect(dialog).toContainText('删除知识库“新版手册”')
    await dialog.getByRole('button', { name: '删除知识库', exact: true }).click()
    await expect(page.getByText('新版手册', { exact: true })).toHaveCount(0)
  })

  test('高维模型仅在支持自定义维度时可选，默认使用知识库上限', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(
      {
        ...embeddingModel,
        id: '92',
        code: 'text-embedding-3-large',
        name: 'Text embedding 3 large',
        embeddingDimensions: 3072,
      },
      {
        ...embeddingModel,
        id: '93',
        code: 'fixed-embedding-3072',
        name: '固定 3072 维',
        embeddingDimensions: 3072,
        supportsCustomDimensions: false,
      },
    )
    await signIn(page, 'home')
    await navigateTo(page, '模型管理')
    await expect(page.getByRole('row').filter({ hasText: '固定 3072 维' })).toContainText(
      '知识库不可用（上限 2000 维）',
    )
    await page
      .getByRole('row')
      .filter({ hasText: 'Text embedding 3 large' })
      .getByRole('button', {
        name: '编辑',
      })
      .click()
    await expect(
      modal(page).getByRole('img', { name: /本平台使用的向量维度，最多 2000 维/ }),
    ).toHaveText('!')
    await modal(page).getByRole('button', { name: '取消' }).click()

    await navigateTo(page, '知识库')
    await page.getByRole('button', { name: '新建知识库' }).click()
    const dialog = modal(page)
    await expect(
      dialog.getByLabel('向量模型', { exact: true }).locator('option[value="93"]'),
    ).toHaveCount(0)
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('92')
    await expect(dialog.getByLabel('向量维度')).toHaveValue('2000')
    await dialog.getByLabel('知识库名称').fill('高维模型知识库')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    expect(
      state.knowledge.requests.find(
        (request) => request.method === 'POST' && request.path === '/knowledge-bases',
      )?.body,
    ).toMatchObject({
      embeddingModelId: '92',
      embeddingDimensions: 2000,
    })
  })

  test('切块长度随模型输入上限自动设置，已有值可手动恢复为推荐值', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(
      embeddingModel,
      {
        ...embeddingModel,
        id: '95',
        code: 'short-embedding',
        name: '短输入向量',
        maxInputTokens: 512,
      },
      { ...embeddingModel, id: '96', code: 'too-short', name: '输入过短', maxInputTokens: 32 },
      { ...embeddingModel, id: '97', code: 'long-embedding', name: '长输入向量' },
    )
    state.knowledge.bases[0].chunkTargetTokens = 300
    state.knowledge.bases[0].chunkMaxTokens = 600
    await signIn(page, 'home')
    await navigateTo(page, '知识库')
    await page.getByRole('button', { name: '新建知识库' }).click()
    const dialog = modal(page)
    const chunks = dialog.getByRole('group', { name: '切块参数' })
    await expect(
      dialog.getByLabel('向量模型', { exact: true }).locator('option[value="96"]'),
    ).toHaveCount(0)
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('95')
    await expect(chunks.getByLabel('目标长度')).toHaveValue('256')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('512')
    await expect(chunks.getByLabel('重叠长度')).toHaveValue('32')
    await chunks.getByLabel('重叠长度').fill('20')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    await expect(chunks.getByLabel('目标长度')).toHaveValue('400')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('800')
    await expect(chunks.getByLabel('重叠长度')).toHaveValue('50')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('95')
    await dialog.getByLabel('知识库名称').fill('短输入库')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    expect(
      state.knowledge.requests.find(
        (request) => request.method === 'POST' && request.path === '/knowledge-bases',
      )?.body,
    ).toMatchObject({ chunkTargetTokens: 256, chunkMaxTokens: 512, chunkOverlapTokens: 32 })

    const row = page.getByRole('row').filter({ hasText: '产品手册' })
    await row.getByRole('button', { name: '编辑' }).click()
    await expect(chunks.getByLabel('目标长度')).toHaveValue('300')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('600')
    // 换成输入上限足够的模型时保留原切块；超过上限时改用推荐值；换回原模型恢复原配置。
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('97')
    await expect(chunks.getByLabel('目标长度')).toHaveValue('300')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('600')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('95')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('512')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    await expect(chunks.getByLabel('目标长度')).toHaveValue('300')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('600')
    await expect(dialog.getByLabel('向量维度', { exact: true })).toHaveValue('1024')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog).toHaveCount(0)
    expect(
      state.knowledge.requests.some((request) => request.path.endsWith('/reindex-estimate')),
    ).toBe(false)
    await row.getByRole('button', { name: '编辑' }).click()
    await dialog.getByRole('button', { name: '使用模型推荐值' }).click()
    await expect(chunks.getByLabel('目标长度')).toHaveValue('400')
    await expect(chunks.getByLabel('最大长度')).toHaveValue('800')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog.getByRole('status')).toContainText('切块参数变化')
    await dialog.getByRole('button', { name: '返回修改' }).click()
    await dialog.getByRole('button', { name: '取消' }).click()
  })

  test('新建知识库、在编辑中修改向量配置并确认重新处理', async ({ page }) => {
    const state = await fixture(page)
    state.models.push(embeddingModel)
    await signIn(page, 'home')
    await expect(page.locator('.sidebar .nav-section')).toContainText(['知识库'])
    await navigateTo(page, '知识库')
    await expect(page.getByRole('heading', { name: '知识库', exact: true })).toBeVisible()
    const row = page.getByRole('row').filter({ hasText: '产品手册' })
    await expect(row).toContainText('文本向量 V4')
    await expect(row).toContainText('2 篇文章 · 1 个文件')
    await expect(row).toContainText('1 项失败')

    await page.getByRole('button', { name: '新建知识库' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('知识库名称').fill('人事制度')
    await dialog.getByLabel('向量模型', { exact: true }).selectOption('91')
    await expect(dialog.getByLabel('向量维度')).toHaveValue('1024')
    await dialog.getByLabel('向量维度').fill('4096')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('.toast')).toContainText('向量维度超出范围')
    await dialog.getByLabel('向量维度').fill('512')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    await expect(page.getByRole('row').filter({ hasText: '人事制度' })).toContainText('512 维')
    const created = state.knowledge.requests.find(
      (request) => request.method === 'POST' && request.path === '/knowledge-bases',
    )
    expect(created?.body).toMatchObject({
      name: '人事制度',
      embeddingModelId: '91',
      embeddingDimensions: 512,
      chunkTargetTokens: 400,
      chunkMaxTokens: 800,
      chunkOverlapTokens: 50,
    })

    await row.getByRole('button', { name: '编辑' }).click()
    await dialog.getByRole('group', { name: '切块参数' }).getByLabel('重叠长度').fill('40')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(dialog.getByRole('status')).toContainText('将删除现有的 2 个切块')
    await expect(dialog.getByRole('status')).toContainText('切块参数变化')
    await dialog.getByRole('button', { name: '确认并重新处理' }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    await expect(row).toContainText('重新处理中 0/3')
    await expect(row.getByRole('switch')).toBeDisabled()
  })

  test('文章管理只允许选择未停用的知识库', async ({ page }) => {
    const state = await fixture(page)
    const ready = state.knowledge.bases[0]
    state.knowledge.bases.push(
      { ...ready, id: '4002', name: '小说', status: 'DISABLED' },
      { ...ready, id: '4000', name: '重处理中的资料', status: 'REINDEXING' },
    )
    await signIn(page, 'home')
    await page.goto('/#/knowledge-articles?kb=4002')

    const tree = page.getByRole('navigation', { name: '知识库', exact: true })
    await expect(tree.getByRole('button', { name: '产品手册', exact: true })).toHaveAttribute(
      'aria-current',
      'true',
    )
    await expect(tree.getByRole('button', { name: '重处理中的资料', exact: true })).toBeVisible()
    await expect(tree.getByText('小说', { exact: false })).toHaveCount(0)
    await expect(page).toHaveURL(/kb=4001$/)
    await expect(page.getByText('请假制度', { exact: true })).toBeVisible()
    expect(
      state.knowledge.requests.some(({ path }) => path.startsWith('/knowledge-bases/4002/')),
    ).toBe(false)

    for (const base of state.knowledge.bases) base.status = 'DISABLED'
    const requestsBeforeReload = state.knowledge.requests.length
    await page.reload()
    await expect(tree).toContainText('暂无知识库')
    await expect(tree.getByRole('button')).toHaveCount(0)
    await expect(page).toHaveURL(/#\/knowledge-articles$/)
    await expect(page.getByRole('button', { name: '添加文章' })).toBeDisabled()
    expect(state.knowledge.requests.slice(requestsBeforeReload).map(({ path }) => path)).toEqual([
      '/knowledge-bases',
    ])
  })

  test('知识库树筛选分类、添加与编辑文章、重试和查看切块', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page, 'home')
    await navigateTo(page, '文章管理')
    await expect(page).toHaveURL(/kb=4001/)
    const tree = page.getByRole('navigation', { name: '知识库', exact: true })
    await expect(tree.getByRole('button', { name: '折叠 产品手册' })).toBeVisible()
    await expect(page.locator('tbody tr')).toHaveCount(2)
    const failed = page.getByRole('row').filter({ hasText: '报销流程' })
    await expect(failed).toContainText('向量化失败：UPSTREAM_TIMEOUT')

    const categoryToggle = tree.getByRole('button', { name: '展开 产品', exact: true })
    await categoryToggle.focus()
    await categoryToggle.press('Enter')
    await tree.getByRole('button', { name: /^概览/ }).click()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    expect(state.knowledge.requests.at(-1)?.query.get('categoryId')).toBe('4102')
    await tree.getByRole('button', { name: '产品手册', exact: true }).click()
    await expect(page.locator('tbody tr')).toHaveCount(2)

    await page.getByRole('button', { name: '新建一级分类' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('分类名称').fill('制度')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(tree.getByRole('button', { name: /^制度/ })).toBeVisible()
    // 刷新分类后保留展开状态，新建的子分类可见。
    await expect(tree.getByRole('button', { name: '折叠 产品', exact: true })).toBeVisible()
    await tree.getByRole('button', { name: '在 概览 下新建子分类' }).click()
    await dialog.getByLabel('分类名称').fill('指标')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(tree.getByRole('button', { name: /^指标/ })).toBeVisible()
    await expect(tree.getByRole('button', { name: '折叠 产品', exact: true })).toBeVisible()
    await expect(tree.getByRole('button', { name: '折叠 概览', exact: true })).toBeVisible()
    await page.getByRole('button', { name: '删除分类 产品' }).click()
    await modal(page).getByRole('button', { name: '删除分类' }).click()
    await expect(page.locator('.toast')).toContainText('分类下还有子分类、文章或文件')
    // 删除失败时确认框保持打开，与其他页面一致。
    await modal(page).getByRole('button', { name: '取消' }).click()
    await expect(page.locator('dialog')).toHaveCount(0)

    await page.getByRole('button', { name: '添加文章' }).click()
    await expect(dialog).toHaveAccessibleName('添加文章')
    await dialog.getByLabel('标题').fill('加班制度')
    // 正文只有输入框，不渲染预览；提示说明到列表的切块查看中确认实际结构。
    await expect(dialog.getByRole('tab')).toHaveCount(0)
    await expect(dialog.getByLabel('正文')).toHaveAccessibleDescription(/切块/)
    await dialog.getByLabel('正文').fill('# 加班\n\n加班需要审批。')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('.toast')).toContainText('正在排队处理')
    const created = page.getByRole('row').filter({ hasText: '加班制度' })
    await expect(created).toContainText('待处理')

    await page
      .getByRole('row')
      .filter({ hasText: '请假制度' })
      .getByRole('button', { name: '编辑' })
      .click()
    await expect(dialog.getByLabel('标题')).toHaveValue('请假制度')
    await expect(dialog.getByRole('status')).toHaveCount(0)
    await dialog.getByLabel('正文').fill('# 请假\n\n请假需要提前五天申请。')
    await expect(dialog.getByRole('status')).toContainText('保存后将重新切块')
    await dialog.getByRole('button', { name: '保存' }).click()
    await expect(page.locator('dialog')).toHaveCount(0)

    await failed.locator('summary').click()
    await page.getByRole('button', { name: '重试' }).click()
    await expect(page.locator('.toast')).toContainText('已重新排队处理')
    await expect(failed).toContainText('待处理')

    await page.getByRole('row').filter({ hasText: '请假制度' }).locator('summary').click()
    await page.getByRole('button', { name: '查看切块' }).click()
    await expect(modal(page)).toContainText('请假需要提前三天申请。')
    await expect(modal(page)).toContainText('已向量化')
  })

  test('文件管理按知识库和分类切换，并在窄屏隐藏停用库', async ({ page }) => {
    const state = await fixture(page)
    const base = state.knowledge.bases[0]
    state.knowledge.bases.push(
      { ...base, id: '4000', name: '备用知识库' },
      { ...base, id: '4002', name: '已停用的资料', status: 'DISABLED' },
    )
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    await page.setViewportSize({ width: 390, height: 800 })
    const tree = page.getByRole('navigation', { name: '知识库', exact: true })
    const pdf = page.getByRole('row').filter({ hasText: '产品介绍' })
    await expect(pdf).toBeVisible()
    await expect(tree.getByText('已停用的资料')).toHaveCount(0)
    const category = tree.getByRole('button', { name: /^产品\s+1$/ })
    await category.click()
    await expect(category).toHaveAttribute('aria-current', 'true')
    await expect(pdf).toBeVisible()
    await expect.poll(() => state.knowledge.requests.at(-1)?.query.get('categoryId')).toBe('4101')

    await tree.getByRole('button', { name: '展开 备用知识库', exact: true }).click()
    await expect(page).toHaveURL(/kb=4000$/)
    await expect(tree.getByRole('button', { name: '备用知识库', exact: true })).toHaveAttribute(
      'aria-current',
      'true',
    )
    await expect(category).toHaveCount(0)
    await expect(pdf).toHaveCount(0)
    await expect(tree).toContainText('还没有分类')
    await tree.getByRole('button', { name: '折叠 备用知识库', exact: true }).click()
    await expect(tree.getByText('还没有分类')).toBeHidden()
    await tree.getByRole('button', { name: '产品手册', exact: true }).click()
    await expect(pdf).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  })

  test('上传文件、重复确认、预览与下载', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    const pdf = page.getByRole('row').filter({ hasText: '产品介绍' })
    await expect(pdf).toContainText('PDF')
    await expect(pdf).toContainText('2 页')

    await page.getByRole('button', { name: '上传文件' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('分类').selectOption('4102')
    await dialog.getByLabel('选择文件').setInputFiles([
      {
        name: '新手指南.md',
        mimeType: 'text/markdown',
        buffer: Buffer.from('# 新手指南\n\n欢迎使用。'),
      },
      { name: '副本.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.7 mock') },
      { name: '报告.docx', mimeType: 'application/octet-stream', buffer: Buffer.from('x') },
    ])
    await expect(dialog.locator('.kb-upload-list li')).toHaveCount(3)
    await dialog.getByRole('button', { name: '上传 3 个文件' }).click()
    const results = dialog.getByRole('list', { name: '上传结果' })
    await expect(results.locator('li').filter({ hasText: '新手指南.md' })).toContainText('已上传')
    await expect(results.locator('li').filter({ hasText: '副本.pdf' })).toContainText(
      '与已有文件“产品介绍”内容相同',
    )
    await expect(results.locator('li').filter({ hasText: '报告.docx' })).toContainText('只支持')
    expect(state.knowledge.uploads[0].query.get('categoryId')).toBe('4102')
    await dialog.getByRole('button', { name: '仍然上传重复文件' }).click()
    await expect(results.locator('li').filter({ hasText: '副本.pdf' })).toContainText('已上传')
    expect(state.knowledge.uploads[1].names).toEqual(['副本.pdf'])
    expect(state.knowledge.uploads[1].query.get('allowDuplicate')).toBe('true')
    await dialog.getByRole('button', { name: '关闭', exact: true }).last().click()
    await expect(page.getByRole('row').filter({ hasText: '新手指南' })).toBeVisible()

    await pdf.getByRole('button', { name: '预览' }).click()
    await expect(modal(page).locator('.kb-preview-page')).toHaveCount(2)
    await expect(modal(page).locator('.kb-preview-page').nth(1)).toContainText(
      '第二页：支持知识库检索。',
    )
    const download = page.waitForEvent('download')
    await modal(page).getByRole('button', { name: '下载' }).click()
    expect((await download).suggestedFilename()).toBe('产品介绍.pdf')
    expect(state.knowledge.downloads).toEqual(['4301'])
  })

  test('PDF 预览标出每页文字来源与未转写的页', async ({ page }) => {
    const state = await fixture(page)
    const pdf = state.knowledge.files[0]
    const pageBreak = String.fromCharCode(12)
    const info = (pageNo: number, source: string, status = 'DONE', lastError = null as any) => ({
      ...pdf.pages[0],
      pageNo,
      source,
      status,
      lastError,
    })
    Object.assign(pdf, {
      pageCount: 3,
      content: ['第一页：Zentrola 是模型网关。', '', ''].join(pageBreak),
      failedPageCount: 1,
      pages: [
        info(1, 'TEXT_LAYER'),
        info(
          2,
          'VISION',
          'FAILED',
          '这一页是扫描件或文字层是乱码，需要视觉模型转写；知识库没有绑定视觉模型',
        ),
        info(3, 'SKIPPED'),
      ],
    })
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    await page
      .getByRole('row')
      .filter({ hasText: '产品介绍' })
      .getByRole('button', { name: '预览' })
      .click()
    const dialog = modal(page)
    await expect(dialog.getByRole('status')).toContainText('有 1 页没能取得文字')
    const pages = dialog.locator('.kb-preview-page')
    await expect(pages).toHaveCount(3)
    await expect(pages.nth(0).locator('h3')).toHaveText(/第 1 页\s*文字层/)
    await expect(pages.nth(1).locator('h3')).toContainText('模型转写')
    await expect(pages.nth(1).locator('h3')).toContainText('未转写')
    await expect(pages.nth(1)).toContainText('知识库没有绑定视觉模型')
    await expect(pages.nth(1).locator('pre')).toHaveText('-')
    await expect(pages.nth(1).locator('.kb-page-model')).toHaveCount(0)
    await expect(pages.nth(2).locator('h3')).toContainText('空白页')
    await expect(pages.nth(2).locator('.kb-item-status')).toHaveCount(0)
  })

  test('PDF 预览显示模型转写的页面、所用模型与 Token', async ({ page }) => {
    const state = await fixture(page)
    const pdf = state.knowledge.files[0]
    const pageBreak = String.fromCharCode(12)
    Object.assign(pdf, {
      content: ['第一页：Zentrola 是模型网关。', '第二页：扫描件上的文字由模型转写。'].join(
        pageBreak,
      ),
      pages: [
        pdf.pages[0],
        {
          ...pdf.pages[1],
          source: 'VISION',
          textChars: 0,
          imageCoverage: 1,
          modelId: '72',
          modelCode: 'claude-sonnet',
          modelName: 'Claude Sonnet',
          inputTokens: 1520,
          outputTokens: 86,
        },
      ],
    })
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    await page
      .getByRole('row')
      .filter({ hasText: '产品介绍' })
      .getByRole('button', { name: '预览' })
      .click()
    const dialog = modal(page)
    await expect(dialog).toContainText('模型转写共 1 页，消耗输入 1,520 / 输出 86 Token。')
    const pages = dialog.locator('.kb-preview-page')
    await expect(pages.nth(0).locator('.kb-page-model')).toHaveCount(0)
    await expect(pages.nth(1).locator('h3')).toContainText('模型转写')
    await expect(pages.nth(1).locator('.kb-item-status')).toHaveCount(0)
    await expect(pages.nth(1).locator('.kb-page-model')).toHaveText(
      'Claude Sonnet · 输入 1,520 / 输出 86 Token',
    )
    await expect(pages.nth(1).locator('pre')).toHaveText('第二页：扫描件上的文字由模型转写。')
  })

  test('重新解析 PDF 可选只重做失败的页面或全部重新解析', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    const row = page.getByRole('row').filter({ hasText: '产品介绍' })
    await row.locator('summary').click()
    await page.getByRole('button', { name: '重新解析' }).click()
    const dialog = modal(page)
    await expect(dialog.getByRole('radio', { name: /只重做失败的页面/ })).toBeChecked()
    await dialog.getByRole('button', { name: '取消' }).click()
    await expect(dialog).toHaveCount(0)
    expect(state.knowledge.requests.some((request) => request.path.endsWith('/reparse'))).toBe(
      false,
    )

    await row.locator('summary').click()
    await page.getByRole('button', { name: '重新解析' }).click()
    await dialog.getByRole('radio', { name: /全部重新解析/ }).check()
    await dialog.getByRole('button', { name: '重新解析' }).click()
    await expect(page.locator('.toast')).toContainText('已重新排队解析')
    await expect(row).toContainText('待处理')
    const request = state.knowledge.requests.find((item) => item.path.endsWith('/reparse'))
    expect(request?.body).toEqual({ onlyFailedPages: false })
    // 待处理的文件和非 PDF 文件不提供重新解析。
    await row.locator('summary').click()
    await expect(page.getByRole('button', { name: '重新解析' })).toHaveCount(0)
  })

  test('逐页记录取不到时 PDF 预览仍展示正文', async ({ page }) => {
    await fixture(page)
    await page.route('**/api/v1/knowledge-files/*/pages', (route) =>
      route.fulfill({ status: 500, contentType: 'application/json', body: '{}' }),
    )
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    await page
      .getByRole('row')
      .filter({ hasText: '产品介绍' })
      .getByRole('button', { name: '预览' })
      .click()
    const pages = modal(page).locator('.kb-preview-page')
    await expect(pages).toHaveCount(2)
    await expect(pages.nth(1)).toContainText('第二页：支持知识库检索。')
    await expect(pages.nth(1).locator('.kb-page-source')).toHaveCount(0)
  })

  test('确认上传重复文件时只重传重复的那个同名文件', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page, 'home')
    await navigateTo(page, '文件管理')
    await page.getByRole('button', { name: '上传文件' }).click()
    const dialog = modal(page)
    // 两个同名文件：第一个与已有的“产品介绍”内容相同，第二个是新内容。
    await dialog.getByLabel('选择文件').setInputFiles([
      { name: '副本.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.7 mock') },
      {
        name: '副本.pdf',
        mimeType: 'application/pdf',
        buffer: Buffer.from('%PDF-1.7 another document'),
      },
    ])
    await expect(dialog.locator('.kb-upload-list li')).toHaveCount(2)
    await dialog.getByRole('button', { name: '上传 2 个文件' }).click()
    const items = dialog.getByRole('list', { name: '上传结果' }).locator('li')
    await expect(items.nth(0)).toContainText('与已有文件“产品介绍”内容相同')
    await expect(items.nth(1)).toContainText('已上传')

    await dialog.getByRole('button', { name: '仍然上传重复文件' }).click()
    await expect(items.nth(0)).toContainText('已上传')
    await expect(items.nth(1)).toContainText('已上传')
    expect(state.knowledge.uploads[1].names).toEqual(['副本.pdf'])
    const another = state.knowledge.files.filter(
      (item) => item.original === '%PDF-1.7 another document',
    )
    expect(another).toHaveLength(1)
  })

  test('检索测试展示来源、页码与两路名次', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page, 'home')
    await navigateTo(page, '检索测试')
    await page.getByLabel('问题').fill('Zentrola')
    await page.getByLabel('返回条数').selectOption('3')
    await page.getByRole('button', { name: '检索', exact: true }).click()
    const result = page.locator('.kb-result').first()
    await expect(result).toContainText('产品介绍')
    await expect(result).toContainText('产品介绍.pdf')
    await expect(result).toContainText('第 1-2 页')
    await expect(result).toContainText('向量第 1 名')
    await expect(result).toContainText('关键词第 1 名')
    await expect(page.locator('.kb-search-summary')).toContainText('混合检索')
    const request = state.knowledge.requests.find((item) => item.path.endsWith('/search'))
    expect(request?.body).toEqual({ query: 'Zentrola', categoryId: null, topK: 3 })
  })

  test('检索期间切换知识库时丢弃上一个库的结果', async ({ page }) => {
    const state = await fixture(page)
    state.knowledge.bases.push({ ...state.knowledge.bases[0], id: '4002', name: '制度库' })
    // 让检索响应晚一点返回，以便在等待期间切换知识库。
    let release!: () => void
    const released = new Promise<void>((resolve) => (release = resolve))
    await page.route('**/knowledge-bases/*/search', async (route) => {
      await released
      await route.fallback()
    })
    await signIn(page, 'home')
    await navigateTo(page, '检索测试')
    await page.getByLabel('问题').fill('Zentrola')
    const response = page.waitForResponse('**/knowledge-bases/*/search')
    const picker = page.locator('select[aria-label="知识库"]')
    const other = (await picker.inputValue()) === '4001' ? '4002' : '4001'
    await page.getByRole('button', { name: '检索', exact: true }).click()
    await picker.selectOption(other)
    release()
    await response
    // 等检索结束（按钮恢复可用）后再检查，确保旧结果如果被写入已经渲染出来。
    await expect(page.getByRole('button', { name: '检索', exact: true })).toBeEnabled()
    await expect(page.locator('.kb-search-summary')).toHaveCount(0)
  })
})
