import { test, expect } from '@playwright/test'
import { mkdir } from 'node:fs/promises'
import { stamp } from './mock/constants'
import { fixture } from './mock/fixture'
import { signIn, modal, navigateTo } from './mock/helpers'

test.describe('用户分组', () => {
  test('分组编辑表单与创建一致、失败恢复及停用授权限制', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'ACTIVE',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/providers', new Set(['81']))
    state.models[1].status = 'DISABLED'
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page.getByRole('button', { name: '创建分组' }).click()
    const createDialog = modal(page)
    const createFormRows = createDialog.locator('.form-row')
    await expect(createFormRows).toHaveCount(5)
    // 加载授权数据期间表单控件都是 disabled，初始焦点不能落到字段说明图标上：
    // 它的气泡会立刻展开，盖住整个表单。
    expect(
      await page.evaluate(() => document.activeElement?.classList.contains('field-help') ?? false),
    ).toBe(false)
    await expect(createFormRows.locator('.form-row-label')).toHaveText([
      '名称',
      '访问模型',
      /^服务商\s*!$/,
      /^知识库\s*!$/,
      '备注',
    ])
    const knowledgeHelp = createFormRows.nth(3).locator('.form-row-label .field-help')
    await expect(knowledgeHelp).toHaveText('!')
    await expect(knowledgeHelp).toHaveAttribute(
      'aria-label',
      '勾选后，组内成员和应用可用 Access Key 检索该知识库，保存后生效。停用的知识库不能新增授权；权限取所在分组的并集。',
    )
    await expect(createFormRows.nth(3).locator('.form-row-control')).not.toContainText('勾选后')
    await expect(createFormRows.first()).toHaveCSS('grid-template-columns', /\S+ \S+/)
    await expect(createDialog.getByLabel('名称', { exact: true })).toHaveAttribute('required', '')
    await expect(createFormRows.nth(1).locator('.form-row-label')).toHaveClass(/required-label/)
    await expect(createFormRows.nth(1).locator('.group-model-field')).toHaveAttribute(
      'aria-required',
      'true',
    )
    expect(state.modelQueries.at(-1)?.get('status')).toBe('ACTIVE')
    await expect(createDialog.getByLabel('备注', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('Claude Sonnet', { exact: true })).toHaveCount(0)
    const createSelectedPane = createDialog.locator('.group-model-selected')
    await expect(createSelectedPane.locator('.group-model-pane-head > span')).toHaveText('0')
    await expect(createSelectedPane).toContainText('尚未选择模型，请从模型列表中勾选。')
    const createModelSearch = createDialog.getByRole('searchbox', { name: '搜索模型' })
    await expect(createModelSearch).toHaveAttribute('placeholder', '搜索模型名称、编码或厂商')
    await expect(createDialog.locator('.group-model-search-box > svg')).toHaveCount(0)
    await createModelSearch.fill('deepseek-v4-flash')
    await expect(createDialog.getByText('显示 1 个', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await createModelSearch.fill('不存在的模型')
    await expect(createDialog.getByText('显示 0 个', { exact: true })).toBeVisible()
    await expect(createDialog.locator('.group-model-filter-empty')).toContainText(
      '没有匹配的模型。',
    )
    await createDialog.getByRole('button', { name: '清除筛选', exact: true }).click()
    await expect(createModelSearch).toHaveValue('')
    const createCatalogHead = createDialog.locator('.group-model-catalog .group-model-pane-head')
    await expect(createCatalogHead.getByText('模型列表', { exact: true })).toBeVisible()
    await expect(createCatalogHead.locator('.group-model-count-tag')).toHaveText('1')
    const createBulkActions = createCatalogHead.locator('.group-model-bulk-actions')
    await expect(createBulkActions.getByRole('button', { name: '全选', exact: true })).toBeVisible()
    await expect(createBulkActions.locator('.group-model-action-separator')).toHaveText('/')
    await expect(createBulkActions.getByRole('button', { name: '反选', exact: true })).toBeVisible()
    await expect(createCatalogHead.getByText('名称', { exact: true })).toHaveCount(0)
    await expect(createDialog.locator('.group-model-catalog .group-model-list-head')).toHaveCount(0)
    await expect(createDialog.getByText('deepseek-v4-flash', { exact: true })).toBeVisible()
    const createModelRow = createDialog
      .locator('.group-model-catalog-row')
      .filter({ hasText: 'DeepSeek V4 Flash' })
    await expect(createModelRow.locator('.modality-tag')).toHaveText(['输入：文本'])
    await createDialog.getByLabel('名称', { exact: true }).fill('必填校验分组')
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('必须选择至少一个访问模型')
    await expect(createDialog.locator('.alert.error')).toHaveCount(0)
    await createDialog.getByRole('button', { name: '关闭', exact: true }).click()
    state.models[1].status = 'ACTIVE'
    await page.getByRole('button', { name: '创建分组' }).click()
    const multimodalRow = modal(page)
      .locator('.group-model-catalog-row')
      .filter({ hasText: 'Claude Sonnet' })
    await expect(multimodalRow.locator('.modality-tag')).toHaveText(['输入：文本 / 图片'])
    await modal(page).getByRole('button', { name: '关闭', exact: true }).click()
    state.models[1].status = 'DISABLED'
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    expect(state.modelQueries.at(-1)?.get('status')).toBe('ACTIVE')
    const dialog = modal(page)
    const active = dialog.getByRole('checkbox', { name: '授权 DeepSeek V4 Flash', exact: true })
    const disabled = dialog.getByRole('checkbox', { name: '授权 Claude Sonnet', exact: true })
    await expect(dialog.getByLabel('名称', { exact: true })).toHaveValue('研发组')
    await expect(dialog.getByLabel('备注', { exact: true })).toBeVisible()
    await expect(active).toBeEnabled()
    await expect(active).not.toBeChecked()
    await expect(disabled).toHaveCount(0)
    await dialog.getByLabel('名称', { exact: true }).fill('研发平台组')
    await dialog.getByLabel('备注', { exact: true }).fill('更新后的备注')
    await active.check()
    state.conflict(true)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('操作冲突')
    await expect(active).toBeChecked()
    expect(state.relationships.get('groups/51/models')?.has('71')).toBe(false)
    state.conflict(false)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(page.locator('dialog')).toHaveCount(0)
    expect(state.groups[0].name).toBe('研发平台组')
    expect(state.groups[0].remark).toBe('更新后的备注')
    expect(state.relationships.get('groups/51/models')?.has('71')).toBe(true)

    await page.getByRole('button', { name: '编辑', exact: true }).click()
    const editModelSearch = dialog.getByRole('searchbox', { name: '搜索模型' })
    await expect(editModelSearch).toBeVisible()
    await expect(active).toBeVisible()
    await expect(active).toBeChecked()
    await editModelSearch.fill('没有匹配项')
    await expect(active).toHaveCount(0)
    const editSelectedPane = dialog.locator('.group-model-selected')
    await expect(editSelectedPane.locator('.group-model-pane-head > span')).toHaveText('1')
    await expect(editSelectedPane.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await dialog.getByRole('button', { name: '清空模型搜索', exact: true }).click()
    await expect(active).toBeVisible()
    await expect(dialog.getByRole('button', { name: '移除 DeepSeek V4 Flash' })).toBeVisible()
    await mkdir('../.cache/web-visual', { recursive: true })
    await dialog.screenshot({ path: '../.cache/web-visual/group-model-checklist.png' })
    await dialog.getByRole('button', { name: '关闭', exact: true }).click()
    state.relationships.get('groups/51/models')!.add('72')
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(disabled).toHaveCount(0)
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    expect(state.relationships.get('groups/51/models')?.has('72')).toBe(false)
    state.groups[0].status = 'DISABLED'
    await navigateTo(page, '模型管理')
    await navigateTo(page, '用户分组')
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(active).toBeChecked()
    await expect(active).toBeEnabled()
    await active.uncheck()
    await expect(active).not.toBeChecked()
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    expect(state.relationships.get('groups/51/models')?.has('71')).toBe(false)
  })

  test('访问模型支持对当前筛选结果全选和反选', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'ACTIVE',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/models', new Set(['71']))
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组', exact: true }).click()
    const createDialog = modal(page)
    const createCatalog = createDialog.locator('.group-model-catalog')
    const createSelectAll = createCatalog.getByRole('button', { name: '全选', exact: true })
    const createInvertSelection = createCatalog.getByRole('button', {
      name: '反选',
      exact: true,
    })
    const createSearch = createDialog.getByRole('searchbox', { name: '搜索模型' })
    const createSelectedPane = createDialog.locator('.group-model-selected')
    await expect(createDialog.locator('.group-model-workspace')).toHaveCSS(
      'grid-template-columns',
      /\S+ \S+/,
    )
    const deepSeek = createDialog.getByRole('checkbox', {
      name: '授权 DeepSeek V4 Flash',
      exact: true,
    })
    const claude = createDialog.getByRole('checkbox', { name: '授权 Claude Sonnet', exact: true })
    await createSelectAll.click()
    await expect(deepSeek).toBeChecked()
    await expect(claude).toBeChecked()
    await expect(createSelectedPane.locator('.group-model-pane-head > span')).toHaveText('2')
    await expect(createSelectedPane.locator('.group-model-list-head')).toHaveCount(0)
    await createInvertSelection.click()
    await expect(deepSeek).not.toBeChecked()
    await expect(claude).not.toBeChecked()

    await createSearch.fill('DeepSeek')
    await createSelectAll.click()
    await expect(deepSeek).toBeChecked()
    await createSearch.fill('Claude')
    await createSelectAll.click()
    await expect(claude).toBeChecked()
    await createSearch.fill('DeepSeek')
    await createInvertSelection.click()
    await expect(deepSeek).not.toBeChecked()
    await expect(createSelectedPane.locator('.group-model-pane-head > span')).toHaveText('1')
    await createSearch.fill('')
    await expect(claude).toBeChecked()
    await createSelectedPane.getByRole('button', { name: '移除 Claude Sonnet' }).click()
    await expect(claude).not.toBeChecked()
    await expect(createSelectedPane.locator('.group-model-pane-head > span')).toHaveText('0')
    await createDialog.getByRole('button', { name: '关闭', exact: true }).click()

    await page.getByRole('button', { name: '编辑', exact: true }).click()
    const editDialog = modal(page)
    const editCatalog = editDialog.locator('.group-model-catalog')
    const editSelectAll = editCatalog.getByRole('button', { name: '全选', exact: true })
    const editInvertSelection = editCatalog.getByRole('button', { name: '反选', exact: true })
    const editDeepSeek = editDialog.getByRole('checkbox', {
      name: '授权 DeepSeek V4 Flash',
      exact: true,
    })
    const editClaude = editDialog.getByRole('checkbox', {
      name: '授权 Claude Sonnet',
      exact: true,
    })
    await expect(editDeepSeek).toBeChecked()
    await expect(editClaude).not.toBeChecked()
    await editSelectAll.click()
    await expect(editDeepSeek).toBeChecked()
    await expect(editClaude).toBeChecked()
    await editInvertSelection.click()
    await expect(editDeepSeek).not.toBeChecked()
    await expect(editClaude).not.toBeChecked()
  })

  test('创建和编辑分组时授权知识库，停用的知识库不能新增授权', async ({ page }) => {
    const state = await fixture(page)
    const disabledBase = {
      ...state.knowledge.bases[0],
      id: '4002',
      name: '旧版手册',
      status: 'DISABLED',
    }
    state.knowledge.bases.push(disabledBase)
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组' }).click()
    const createDialog = modal(page)
    await createDialog.getByLabel('名称', { exact: true }).fill('客服组')
    await createDialog
      .getByRole('checkbox', { name: '授权 DeepSeek V4 Flash', exact: true })
      .check()
    await createDialog.getByRole('checkbox', { name: '授权路由到 DeepSeek', exact: true }).check()
    const product = createDialog.getByRole('checkbox', { name: '授权检索 产品手册', exact: true })
    const legacy = createDialog.getByRole('checkbox', { name: '授权检索 旧版手册', exact: true })
    await expect(legacy).toBeDisabled()
    await product.check()
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(createDialog).toHaveCount(0)
    const created = state.groups.find((group) => group.name === '客服组')!
    expect([...state.relationships.get(`groups/${created.id}/knowledge-bases`)!]).toEqual(['4001'])

    // 已授权的停用知识库可以保留或撤销，未授权的停用知识库仍不能勾选。
    state.relationships.get(`groups/${created.id}/knowledge-bases`)!.add('4002')
    await page
      .getByRole('row', { name: /客服组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    const editLegacy = editDialog.getByRole('checkbox', { name: '授权检索 旧版手册', exact: true })
    await expect(editLegacy).toBeChecked()
    await expect(editLegacy).toBeEnabled()
    await editLegacy.uncheck()
    await editDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editDialog).toHaveCount(0)
    expect([...state.relationships.get(`groups/${created.id}/knowledge-bases`)!]).toEqual(['4001'])
  })

  test('创建和编辑分组时授权服务商，停用的服务商不能新增授权', async ({ page }) => {
    const state = await fixture(page)
    state.providers.push({
      ...state.providers[0],
      id: '82',
      name: 'CC Vibe',
      code: 'cc-vibe',
      status: 'DISABLED',
    })
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组' }).click()
    const createDialog = modal(page)
    await createDialog.getByLabel('名称', { exact: true }).fill('官方组')
    await createDialog
      .getByRole('checkbox', { name: '授权 DeepSeek V4 Flash', exact: true })
      .check()
    const official = createDialog.getByRole('checkbox', {
      name: '授权路由到 DeepSeek',
      exact: true,
    })
    const relay = createDialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true })
    await expect(relay).toBeDisabled()

    // 服务商是必填项：一个都没勾时阻止提交，不发请求。
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('请至少勾选一个服务商。')
    await expect(createDialog).toHaveCount(1)

    await official.check()
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(createDialog).toHaveCount(0)
    const created = state.groups.find((group) => group.name === '官方组')!
    expect([...state.relationships.get(`groups/${created.id}/providers`)!]).toEqual(['81'])

    // 已授权的停用服务商可以保留或撤销，未授权的停用服务商仍不能勾选。
    state.relationships.get(`groups/${created.id}/providers`)!.add('82')
    await page
      .getByRole('row', { name: /官方组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    const editRelay = editDialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true })
    await expect(editRelay).toBeChecked()
    await expect(editRelay).toBeEnabled()
    await editRelay.uncheck()
    await editDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editDialog).toHaveCount(0)
    expect([...state.relationships.get(`groups/${created.id}/providers`)!]).toEqual(['81'])
  })

  test('服务商加载失败时不能保存分组', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'ACTIVE',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/providers', new Set(['81']))
    await page.route('**/api/v1/groups/51/providers?*', (route) =>
      route.fulfill({
        status: 503,
        json: { code: 'SERVICE_UNAVAILABLE', message: 'Service unavailable.' },
      }),
    )
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page
      .getByRole('row', { name: /研发组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    await expect(editDialog.getByText('服务商加载失败，请重试后再保存。')).toBeVisible()
    // 服务商授权决定分组能走哪些上游，加载不出来时禁止保存，避免把授权当成空集合提交。
    await expect(editDialog.getByRole('button', { name: '保存', exact: true })).toBeDisabled()
    expect([...state.relationships.get('groups/51/providers')!]).toEqual(['81'])
  })

  test('知识库加载失败时仍可保存分组且不修改知识库授权', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'ACTIVE',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/knowledge-bases', new Set(['4001']))
    state.relationships.set('groups/51/providers', new Set(['81']))
    await page.route('**/api/v1/knowledge-bases?*', (route) =>
      route.fulfill({
        status: 503,
        json: { code: 'SERVICE_UNAVAILABLE', message: 'Service unavailable.' },
      }),
    )
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page
      .getByRole('row', { name: /研发组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    await expect(editDialog.getByText('知识库加载失败，保存时不会修改知识库授权。')).toBeVisible()
    const update = page.waitForRequest(
      (request) => request.method() === 'PUT' && request.url().endsWith('/api/v1/groups/51'),
    )
    await editDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editDialog).toHaveCount(0)
    expect((await update).postDataJSON()).not.toHaveProperty('knowledgeBaseIds')
    expect([...state.relationships.get('groups/51/knowledge-bases')!]).toEqual(['4001'])
  })

  test('创建弹窗的过期知识库响应不覆盖编辑弹窗的已授权知识库', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'ACTIVE',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/knowledge-bases', new Set(['4001']))
    state.relationships.set('groups/51/providers', new Set(['81']))

    // 扣住创建弹窗那次知识库目录请求，等编辑弹窗加载完再放行：过期响应必须被丢弃，
    // 否则 selectedIDs 被清空而 ready 仍为 true，保存就把该分组的知识库授权全撤销。
    let armed = false
    let release = () => {}
    const released = new Promise<void>((resolve) => {
      release = () => resolve()
    })
    await page.route('**/api/v1/knowledge-bases?*', async (route) => {
      if (armed) {
        armed = false
        await released
      }
      await route.fallback()
    })

    await signIn(page)
    await navigateTo(page, '用户分组')

    armed = true
    await page.getByRole('button', { name: '创建分组' }).click()
    await expect(modal(page)).toHaveCount(1)
    await page.keyboard.press('Escape')
    await expect(modal(page)).toHaveCount(0)

    await page
      .getByRole('row', { name: /研发组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    const product = editDialog.getByRole('checkbox', { name: '授权检索 产品手册', exact: true })
    await expect(product).toBeChecked()

    const stale = page.waitForResponse((response) =>
      response.url().includes('/api/v1/knowledge-bases?'),
    )
    release()
    await stale
    await expect(product).toBeChecked()

    const keep = page.waitForRequest(
      (request) => request.method() === 'PUT' && request.url().endsWith('/api/v1/groups/51'),
    )
    await editDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editDialog).toHaveCount(0)
    expect((await keep).postDataJSON().knowledgeBaseIds).toEqual(['4001'])
    expect([...state.relationships.get('groups/51/knowledge-bases')!]).toEqual(['4001'])
  })

  test('没有模型时提示先添加模型且不打开创建分组弹窗', async ({ page }) => {
    const state = await fixture(page)
    state.models.splice(0)
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组' }).click()

    await expect(page.getByRole('alert')).toHaveText('请先添加模型。')
    await expect(modal(page)).toHaveCount(0)
    expect(state.modelQueries.at(-1)?.get('status')).toBe('ACTIVE')
  })

  test('分组列表按最新记录倒序显示并提示输入分组名称', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push(
      {
        id: '51',
        code: 'earlier-group',
        name: '较早分组',
        remark: '核心服务组',
        status: 'ACTIVE',
        createdAt: '2026-09-06T14:10:00Z',
      },
      {
        id: '52',
        code: 'latest-group',
        name: '最新分组',
        status: 'ACTIVE',
        createdAt: '2026-09-06T16:13:00Z',
      },
    )
    await signIn(page)
    await navigateTo(page, '用户分组')

    await expect(page.getByRole('columnheader')).toHaveText([
      'ID',
      '名称',
      '启用状态',
      '月度额度',
      '创建时间',
      '备注',
      '操作',
    ])
    await expect(page.locator('tbody tr .person strong')).toHaveText(['最新分组', '较早分组'])
    await expect(
      page
        .getByRole('row')
        .filter({ hasText: '最新分组' })
        .getByRole('cell')
        .first()
        .locator('code'),
    ).toHaveText('52')
    await expect(
      page
        .getByRole('row')
        .filter({ hasText: '最新分组' })
        .getByRole('cell')
        .first()
        .locator('.technical-value-copy'),
    ).toHaveCount(0)
    await expect(page.locator('tbody tr .avatar')).toHaveText(['最', '较'])
    await expect(
      page.getByRole('row').filter({ hasText: '最新分组' }).getByRole('cell').nth(5),
    ).toHaveText('-')
    await expect(
      page.getByRole('row').filter({ hasText: '较早分组' }).getByRole('cell').nth(5),
    ).toHaveText('核心服务组')
    await expect(page.getByRole('searchbox', { name: '分组名称' })).toHaveAttribute(
      'placeholder',
      '请输入分组名称',
    )
    await expect(page.locator('.list-search-label')).toHaveText('分组名称')

    const latestSwitch = page.getByRole('switch', { name: '最新分组的启用状态' })
    await expect(latestSwitch).toHaveText('')
    await expect(latestSwitch).toBeChecked()
    await latestSwitch.click()
    await expect(latestSwitch).not.toBeChecked()
    await expect(modal(page)).toHaveCount(0)
    expect(state.groups.find((group) => group.id === '52')?.status).toBe('DISABLED')

    await navigateTo(page, '用户管理')
    await page.getByRole('button', { name: '创建用户' }).click()
    await expect(modal(page).getByRole('checkbox', { name: '选择分组 最新分组' })).toHaveCount(0)
    await expect(modal(page).getByRole('checkbox', { name: '选择分组 较早分组' })).toBeVisible()
  })
})
