import { test, expect } from '@playwright/test'
import { mkdir } from 'node:fs/promises'
import { stamp } from './mock/constants'
import { fixture } from './mock/fixture'
import { signIn, modal, expectOnlyModalBodyScrolls, navigateTo } from './mock/helpers'

test.describe('模型', () => {
  test('模型搜索结果保留分页并按筛选结果计算总数', async ({ page }) => {
    const state = await fixture(page)
    for (let index = 1; index <= 43; index++) {
      state.models.push({
        ...state.models[0],
        id: String(100 + index),
        code: `paged-model-${index}`,
        name: `分页模型 ${index}`,
      })
    }
    await signIn(page)
    await navigateTo(page, '模型管理')
    const pagination = page.getByRole('navigation', { name: '列表分页' })
    await page.getByRole('searchbox', { name: '模型名称' }).fill('分页模型')
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(pagination).toContainText('第 1 / 3 页')
    await expect(pagination).toContainText('共 43 条')
    await expect(page.locator('tbody tr')).toHaveCount(20)

    const requestsAfterSearch = state.modelQueries.length
    await pagination.getByRole('button', { name: '下一页' }).click()
    await expect(pagination).toContainText('第 2 / 3 页')
    await expect(page.locator('tbody tr')).toHaveCount(20)
    await pagination.getByRole('button', { name: '下一页' }).click()
    await expect(pagination).toContainText('第 3 / 3 页')
    await expect(page.locator('tbody tr')).toHaveCount(3)
    await expect(pagination.getByRole('button', { name: '下一页' })).toBeDisabled()
    expect(state.modelQueries).toHaveLength(requestsAfterSearch)

    await pagination.getByRole('button', { name: '上一页' }).click()
    await expect(pagination).toContainText('第 2 / 3 页')
    await pagination.getByRole('button', { name: '首页' }).click()
    await expect(pagination).toContainText('第 1 / 3 页')
    await pagination.getByRole('combobox', { name: '每页' }).selectOption('50')
    await expect(pagination).toContainText('第 1 / 1 页')
    await expect(page.locator('tbody tr')).toHaveCount(43)
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(pagination.getByRole('combobox', { name: '每页' })).toHaveValue('50')
    await page.getByRole('searchbox', { name: '模型名称' }).clear()
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(pagination.getByRole('combobox', { name: '每页' })).toHaveValue('50')
    await expect(pagination).toContainText('共 45 条')
  })

  test('只筛选模型厂商时保留分页并按匹配模型翻页', async ({ page }) => {
    const state = await fixture(page)
    for (let index = 1; index <= 20; index++) {
      state.models.push({
        ...state.models[0],
        id: String(100 + index),
        code: `deepseek-filter-${index}`,
        name: `厂商测试模型 ${index}`,
      })
    }
    let releaseModelSearch = () => {}
    const modelSearchResponse = new Promise<void>((resolve) => {
      releaseModelSearch = resolve
    })
    await page.route('**/api/v1/models?**', async (route) => {
      if (new URL(route.request().url()).searchParams.get('limit') === '100') {
        await modelSearchResponse
      }
      await route.fallback()
    })
    await signIn(page)
    await navigateTo(page, '模型管理')
    await page.getByRole('combobox', { name: '模型厂商' }).selectOption('81')
    await expect(page.getByRole('searchbox', { name: '模型名称' })).toHaveValue('')
    const pagination = page.getByRole('navigation', { name: '列表分页' })
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    try {
      await expect(pagination).toBeVisible()
      await expect(pagination.getByRole('combobox', { name: '每页' })).toBeDisabled()
    } finally {
      releaseModelSearch()
    }
    await expect(pagination).toContainText('共 21 条')
    await expect(pagination).toContainText('第 1 / 2 页')
    await expect(page.locator('tbody tr')).toHaveCount(20)
    await expect(page.getByText('Claude Sonnet', { exact: true })).toHaveCount(0)
    await pagination.getByRole('button', { name: '下一页' }).click()
    await expect(pagination).toContainText('第 2 / 2 页')
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.getByText('厂商测试模型 20', { exact: true })).toBeVisible()
  })

  test('厂商筛选无结果时不显示可横向滚动的空表', async ({ page }) => {
    const state = await fixture(page)
    state.providers.push({ ...state.providers[0], id: '901', code: 'xai', name: 'xAI' })
    await signIn(page)
    await navigateTo(page, '模型管理')
    await page.setViewportSize({ width: 900, height: 800 })
    const tableScroll = page.locator('.models-table').locator('..')
    await expect(tableScroll).toBeVisible()
    await expect
      .poll(() => tableScroll.evaluate((el) => el.scrollWidth - el.clientWidth))
      .toBeGreaterThan(0)

    await page.getByRole('combobox', { name: '模型厂商' }).selectOption('901')
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(page.getByText('没有匹配的记录', { exact: true })).toBeVisible()
    await expect(page.getByRole('table')).toHaveCount(0)
    await expect(page.getByRole('navigation', { name: '列表分页' })).toContainText('共 0 条')

    await page.getByRole('button', { name: '重置', exact: true }).click()
    await expect(tableScroll).toBeVisible()
    await expect
      .poll(() => tableScroll.evaluate((el) => el.scrollWidth - el.clientWidth))
      .toBeGreaterThan(0)
  })

  test('模型厂商下拉只列官方厂商，含已停用的，并保留非官方的原厂商', async ({ page }) => {
    const state = await fixture(page)
    state.providers.push(
      {
        ...state.providers[0],
        id: '902',
        code: 'kimi-official',
        name: '月之暗面',
        status: 'DISABLED',
      },
      { ...state.providers[0], id: '903', code: 'cc-vibe', name: 'CC Vibe', type: 'CUSTOM' },
    )
    state.models[1].publisherProviderId = '902'
    state.models[1].publisherProviderName = '月之暗面'
    await signIn(page)
    await navigateTo(page, '模型管理')
    const publisherFilter = page.getByRole('combobox', { name: '模型厂商', exact: true })
    // 三方服务商启用了也不算厂商；官方厂商停用后，名下的模型仍要能筛出来。
    await expect(publisherFilter.locator('option')).toHaveText(['全部', 'DeepSeek', '月之暗面'])
    await publisherFilter.selectOption('902')
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.locator('tbody tr')).toContainText('Claude Sonnet')
    await page.getByRole('button', { name: '重置', exact: true }).click()

    const publisherField = modal(page).getByLabel('模型厂商', { exact: true })
    const row = page.getByRole('row').filter({ hasText: 'DeepSeek V4 Flash' })
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(publisherField).toHaveValue('81')
    await expect(publisherField.locator('option')).toHaveText([
      '请选择模型厂商（可选）',
      'DeepSeek',
      '月之暗面',
    ])

    // 以前归到三方服务商名下的模型，编辑时仍保留该选项，保存不会把厂商清空。
    state.models[0].publisherProviderId = '903'
    state.models[0].publisherProviderName = 'CC Vibe'
    await page.reload()
    await expect(publisherFilter.locator('option')).toHaveText(['全部', 'DeepSeek', '月之暗面'])
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(publisherField).toHaveValue('903')
    await expect(publisherField.locator('option')).toHaveText([
      '请选择模型厂商（可选）',
      'DeepSeek',
      '月之暗面',
      'CC Vibe',
    ])
    await modal(page).getByRole('button', { name: '保存', exact: true }).click()
    await expect(modal(page)).toHaveCount(0)
    expect(state.models[0].publisherProviderId).toBe('903')
  })

  test('模型新增编辑、模态校验、冲突恢复和窄屏表单', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page)
    await navigateTo(page, '模型管理')
    await expect.poll(() => state.providerQueries.at(-1)?.get('type')).toBeNull()
    await expect(page.getByRole('columnheader')).toHaveText([
      'ID',
      '模型名称',
      '模型厂商',
      '启用状态',
      '模型类型',
      '规格',
      '备注',
      '操作',
    ])
    const existingModelRow = page.getByRole('row').filter({ hasText: 'DeepSeek V4 Flash' })
    await expect(existingModelRow.locator('.person strong')).toHaveText('DeepSeek V4 Flash')
    await expect(existingModelRow.locator('.person small')).toHaveText('deepseek-v4-flash')
    await expect(existingModelRow.getByRole('cell')).toHaveCount(8)
    await expect(existingModelRow.getByRole('cell').first().locator('code')).toHaveText('71')
    await expect(
      existingModelRow.getByRole('cell').first().locator('.technical-value-copy'),
    ).toHaveCount(0)
    await expect(existingModelRow.getByRole('cell').nth(2)).toHaveText('DeepSeek')
    const publisherFilter = page.getByRole('combobox', { name: '模型厂商', exact: true })
    await expect(publisherFilter.locator('..')).toHaveCSS('flex-direction', 'row')
    await expect(publisherFilter.locator('option')).toHaveText(['全部', 'DeepSeek'])
    await publisherFilter.selectOption('81')
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(existingModelRow).toBeVisible()
    await expect(page.getByRole('row').filter({ hasText: 'Claude Sonnet' })).toHaveCount(0)
    await page.getByRole('button', { name: '重置', exact: true }).click()
    await expect(publisherFilter).toHaveValue('')
    await expect(page.locator('tbody tr')).toHaveCount(2)
    await page.getByRole('button', { name: '添加模型' }).click()
    const dialog = modal(page)
    const modelFormRows = dialog.locator('.form-row')
    await expect(modelFormRows).toHaveCount(7)
    // 带字段说明的标签后跟感叹号图标，说明文字悬停显示。
    await expect(modelFormRows.locator('.form-row-label')).toHaveText([
      '模型编码',
      '模型名称',
      '模型厂商!',
      '模型类型!',
      '输入类型!',
      '最大输入长度!',
      '备注',
    ])
    await expect(dialog.getByLabel('模型类型', { exact: true })).toHaveValue('CHAT')
    await expect(
      dialog.getByRole('group', { name: '输入类型' }).getByLabel('文本', { exact: true }),
    ).toBeChecked()
    await expect(modelFormRows.first()).toHaveCSS('grid-template-columns', /\S+ \S+/)
    await dialog.getByLabel('模型名称', { exact: true }).fill('测试官方模型')
    await dialog.getByLabel('模型编码', { exact: true }).fill('official-test-v1')
    await dialog.getByLabel('模型厂商', { exact: true }).selectOption('81')
    await dialog
      .getByRole('group', { name: '输入类型' })
      .getByLabel('文本', { exact: true })
      .uncheck()
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('至少选择一种输入类型')
    await expect(dialog.locator('.alert.error')).toHaveCount(0)
    await dialog
      .getByRole('group', { name: '输入类型' })
      .getByLabel('文本', { exact: true })
      .check()
    await dialog
      .getByRole('group', { name: '输入类型' })
      .getByLabel('图片', { exact: true })
      .check()
    await dialog.getByLabel('备注', { exact: true }).fill('图文理解用途')
    state.conflict(true)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('操作冲突')
    await expect(dialog.getByLabel('模型编码', { exact: true })).toHaveValue('official-test-v1')
    state.conflict(false)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    const row = page.getByRole('row').filter({ hasText: 'official-test-v1' })
    await expect(row).not.toContainText('多模态')
    await expect(row.getByText('图片', { exact: true })).toBeVisible()
    await expect(row.getByText('文本', { exact: true })).toHaveCount(1)
    await expect(row.getByText('对话', { exact: true })).toBeVisible()
    await expect(row).toContainText('图文理解用途')
    const created = state.models.find((model) => model.code === 'official-test-v1')
    expect(created.inputModalities).toEqual(['TEXT', 'IMAGE'])
    expect(created.modelType).toBe('CHAT')
    expect(created.embeddingDimensions).toBeNull()
    expect(created.status).toBe('DISABLED')
    expect(created.publisherProviderId).toBe('81')
    expect(created.publisherProviderName).toBe('DeepSeek')
    await expect(row.getByRole('cell').nth(2)).toHaveText('DeepSeek')
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(dialog.getByLabel('发布方编码', { exact: true })).toHaveCount(0)
    await expect(dialog.getByLabel('模型厂商', { exact: true })).toHaveValue('81')
    await mkdir('../.cache/web-visual', { recursive: true })
    await dialog.screenshot({ path: '../.cache/web-visual/model-edit-desktop.png' })
    await expect(
      dialog.getByRole('group', { name: '输入类型' }).getByLabel('图片', { exact: true }),
    ).toBeChecked()
    await dialog.getByLabel('模型编码', { exact: true }).fill('official-test-v2')
    await expect(dialog.getByRole('status')).toContainText('客户端需要使用新编码')
    await dialog
      .getByRole('group', { name: '输入类型' })
      .getByLabel('音频', { exact: true })
      .check()
    await page.setViewportSize({ width: 390, height: 480 })
    await expectOnlyModalBodyScrolls(dialog)
    await expect(
      dialog.locator('.modal-footer').getByRole('button', { name: '保存' }),
    ).toBeVisible()
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(dialog.getByRole('button', { name: '保存', exact: true })).toBeVisible()
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await mkdir('../.cache/web-visual', { recursive: true })
    await page.screenshot({ path: '../.cache/web-visual/model-edit-mobile.png' })
    await dialog.getByLabel('模型厂商', { exact: true }).selectOption('')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    expect(created.code).toBe('official-test-v2')
    expect(created.status).toBe('DISABLED')
    expect(created.inputModalities).toEqual(['TEXT', 'IMAGE', 'AUDIO'])
    expect(created.publisherProviderId).toBeNull()
    expect(created.publisherProviderName).toBeNull()
    await page.setViewportSize({ width: 1440, height: 1000 })
    const modelSearch = page.getByRole('searchbox', { name: '模型名称' })
    await expect(modelSearch).toHaveAttribute('placeholder', '请输入模型名称')
    await expect(page.locator('.list-search-label')).toHaveText('模型名称')
    const modelQueryCount = state.modelQueries.length
    await modelSearch.fill('图文理解用途')
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    expect(state.modelQueries).toHaveLength(modelQueryCount + 1)
    await expect(page.getByRole('row').filter({ hasText: 'official-test-v2' })).toHaveCount(1)
    await page.screenshot({ path: '../.cache/web-visual/model-catalog-desktop.png' })
    const updatedRow = page.getByRole('row').filter({ hasText: 'official-test-v2' })
    await expect(updatedRow.getByRole('cell').nth(2)).toHaveText('-')
    await updatedRow.locator('summary').click()
    await updatedRow.getByRole('button', { name: '删除', exact: true }).click()
    const deleteDialog = modal(page)
    await expect(deleteDialog).toContainText('相关服务商映射和分组授权将同时失效')
    await deleteDialog.getByRole('button', { name: '删除', exact: true }).click()
    await expect(page.getByRole('row').filter({ hasText: 'official-test-v2' })).toHaveCount(0)
    expect(state.models.some((model) => model.id === created.id)).toBe(false)
  })

  test('模型页面配置服务商优先级，编辑服务商不重置配置', async ({ page }) => {
    const state = await fixture(page)
    state.providerMappings.get('81')![0].priority = 25
    await signIn(page)
    await navigateTo(page, '服务商')
    const edit = page.getByRole('row').filter({ hasText: 'DeepSeek' }).getByRole('button', {
      name: '编辑',
    })
    await edit.click()
    const dialog = modal(page)
    await expect(dialog.getByText('路由优先级')).toHaveCount(0)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    expect(state.providerInputs.at(-1)?.mappings[0].priority).toBeUndefined()
    expect(state.providerMappings.get('81')![0].priority).toBe(25)
    state.resources.push({ providerId: '81' })

    await navigateTo(page, '模型管理')
    const providerTrigger = page
      .getByRole('row')
      .filter({ hasText: 'DeepSeek V4 Flash' })
      .getByRole('button', { name: 'DeepSeek V4 Flash 的服务商优先级' })
    await expect(providerTrigger).toHaveText('服务提供商')
    await providerTrigger.click()
    const priorityDialog = page.getByRole('dialog', { name: 'DeepSeek V4 Flash 的服务商优先级' })
    await expect(priorityDialog.getByRole('columnheader')).toHaveText(['服务商', '状态', '优先级'])
    await expect(
      priorityDialog.getByRole('row').filter({ hasText: 'DeepSeek' }).getByRole('cell').nth(1),
    ).toHaveText('正常')
    const priority = priorityDialog.getByRole('textbox', { name: 'DeepSeek 的优先级' })
    await expect(priority).toHaveValue('25')
    await priority.fill('0')
    await priorityDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(priorityDialog.getByRole('alert')).toContainText('优先级必须是 1 到 100 的整数')
    await priority.fill('5')
    state.conflict(true)
    await priorityDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(priorityDialog.getByRole('alert')).toBeVisible()
    state.conflict(false)
    await priorityDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(priorityDialog).toHaveCount(0)
    expect(state.providerMappings.get('81')![0].priority).toBe(5)
    await expect(providerTrigger).toHaveText('服务提供商')
  })

  test('模型编码旁显示服务商入口，点击后才读取映射', async ({ page }) => {
    const state = await fixture(page)
    let priorityReads = 0
    await page.route('**/api/v1/models/*/provider-priorities', async (route) => {
      if (route.request().method() === 'GET') priorityReads++
      await route.fallback()
    })
    state.providers.push({
      ...state.providers[0],
      id: '82',
      name: '备用服务商',
      status: 'DISABLED',
    })
    state.providerMappings.set('82', [
      {
        id: '94',
        providerId: '82',
        modelId: '71',
        upstreamModelCode: 'deepseek-v4-flash',
        priority: 10,
        createdAt: stamp,
        updatedAt: stamp,
      },
    ])
    await signIn(page)
    await navigateTo(page, '模型管理')
    const row = page.getByRole('row').filter({ hasText: 'DeepSeek V4 Flash' })
    const trigger = row.getByRole('button', { name: 'DeepSeek V4 Flash 的服务商优先级' })
    await expect(trigger).toHaveText('服务提供商')
    expect(priorityReads).toBe(0)
    await trigger.click()
    const dialog = page.getByRole('dialog', { name: 'DeepSeek V4 Flash 的服务商优先级' })
    await expect(dialog.getByRole('row').filter({ hasText: '备用服务商' })).toContainText(
      '服务商禁用',
    )
    await expect(dialog.getByRole('textbox', { name: '备用服务商 的优先级' })).toHaveValue('10')
    expect(priorityReads).toBe(1)
    await dialog.getByRole('button', { name: '关闭' }).click()
    await expect(
      page
        .getByRole('row')
        .filter({ hasText: 'Claude Sonnet' })
        .getByRole('button', { name: 'Claude Sonnet 的服务商优先级' }),
    ).toHaveText('服务提供商')
  })

  test('切换模型时忽略前一个优先级弹层的延迟响应', async ({ page }) => {
    await fixture(page)
    await page.route('**/api/v1/models/71/provider-priorities', async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 400))
      await route.fallback()
    })
    await signIn(page)
    await navigateTo(page, '模型管理')
    await page
      .getByRole('row')
      .filter({ hasText: 'DeepSeek V4 Flash' })
      .getByRole('button', { name: 'DeepSeek V4 Flash 的服务商优先级' })
      .click()
    await page
      .getByRole('dialog', { name: 'DeepSeek V4 Flash 的服务商优先级' })
      .getByRole('button', { name: '关闭' })
      .click()
    await page
      .getByRole('row')
      .filter({ hasText: 'Claude Sonnet' })
      .getByRole('button', { name: 'Claude Sonnet 的服务商优先级' })
      .click()
    const dialog = page.getByRole('dialog', { name: 'Claude Sonnet 的服务商优先级' })
    await expect(dialog.getByText('当前模型暂无服务商提供服务。')).toBeVisible()
    await page.waitForTimeout(500)
    await expect(dialog.getByText('当前模型暂无服务商提供服务。')).toBeVisible()
    await expect(dialog.getByRole('textbox')).toHaveCount(0)
  })

  test('存量超限维度的模型只能原样保留维度', async ({ page }) => {
    const state = await fixture(page)
    state.models.push({
      ...state.models[0],
      id: '930',
      code: 'legacy-embedding',
      name: '旧向量模型',
      modelType: 'EMBEDDING',
      inputModalities: ['TEXT'],
      embeddingDimensions: 3072,
      supportsCustomDimensions: false,
      maxInputTokens: 8192,
    })
    await signIn(page)
    await navigateTo(page, '模型管理')
    await page
      .getByRole('row')
      .filter({ hasText: 'legacy-embedding' })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const dialog = modal(page)
    const dimensions = dialog.getByLabel('向量维度', { exact: true })
    await expect(dimensions).toHaveValue('3072')
    await dimensions.fill('3000')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('.toast').last()).toContainText('向量维度必须是 1 到 2000 的整数')
    await dimensions.fill('3072')
    await dialog.getByLabel('模型名称', { exact: true }).fill('旧向量模型（停用）')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    expect(state.models.find((model) => model.id === '930')).toMatchObject({
      name: '旧向量模型（停用）',
      embeddingDimensions: 3072,
    })
  })

  test('向量模型填写维度与输入上限，列表显示规格', async ({ page }) => {
    const state = await fixture(page)
    await signIn(page)
    await navigateTo(page, '模型管理')
    await page.getByRole('button', { name: '添加模型' }).click()
    const dialog = modal(page)
    await dialog.getByLabel('模型编码', { exact: true }).fill('text-embedding-v4')
    await dialog.getByLabel('模型名称', { exact: true }).fill('通用向量模型')
    await dialog.getByLabel('模型类型', { exact: true }).selectOption('EMBEDDING')
    await expect(dialog.getByRole('group', { name: '输入类型' })).toHaveCount(0)
    const dimensions = dialog.getByLabel('向量维度', { exact: true })
    await expect(dimensions).toHaveAttribute('type', 'number')
    await expect(dimensions).toHaveAttribute('max', '2000')
    await dimensions.fill('2001')
    await dialog.getByLabel('最大输入长度', { exact: true }).fill('0')
    expect(
      await dimensions.evaluate((input: HTMLInputElement) => input.validity.rangeOverflow),
    ).toBe(true)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(dimensions).toBeFocused()
    await dimensions.fill('2000')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('.toast').last()).toContainText('最大输入长度必须是正整数')
    await dialog.getByLabel('最大输入长度', { exact: true }).fill('8192')
    await dialog.getByLabel('模型支持通过 dimensions 参数指定输出维度时勾选。').check()
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    const created = state.models.find((model) => model.code === 'text-embedding-v4')
    expect(created).toMatchObject({
      modelType: 'EMBEDDING',
      inputModalities: ['TEXT'],
      embeddingDimensions: 2000,
      supportsCustomDimensions: true,
      maxInputTokens: 8192,
    })
    const row = page.getByRole('row').filter({ hasText: 'text-embedding-v4' })
    await expect(row.getByText('向量', { exact: true })).toBeVisible()
    await expect(row.locator('.modality-tag')).toHaveText(['2000 维', '可自定义维度'])
    await row.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(dialog.getByLabel('向量维度', { exact: true })).toHaveValue('2000')
    await dialog.getByLabel('模型类型', { exact: true }).selectOption('RERANK')
    await expect(dialog.getByLabel('向量维度', { exact: true })).toHaveCount(0)
    // 最大输入长度对所有类型可见，切换类型后保留已填写的值，可以清空。
    await expect(dialog.getByLabel('最大输入长度', { exact: true })).toHaveValue('8192')
    await dialog.getByLabel('最大输入长度', { exact: true }).fill('')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    expect(created).toMatchObject({
      modelType: 'RERANK',
      embeddingDimensions: null,
      supportsCustomDimensions: false,
      maxInputTokens: null,
    })
    await expect(row.getByText('重排序', { exact: true })).toBeVisible()
    await expect(row.getByRole('cell').nth(5)).toHaveText('-')
  })
})
