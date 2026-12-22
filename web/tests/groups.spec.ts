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
    state.providerMappings.get('81')!.push({ modelId: '72' })
    state.models[1].status = 'DISABLED'
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page.getByRole('button', { name: '创建分组' }).click()
    const createDialog = modal(page)
    const createFormRows = createDialog.locator('.form-row')
    await expect(createFormRows).toHaveCount(4)
    // 加载授权数据期间表单控件都是 disabled，初始焦点不能落到字段说明图标上：
    // 它的气泡会立刻展开，盖住整个表单。
    expect(
      await page.evaluate(() => document.activeElement?.classList.contains('field-help') ?? false),
    ).toBe(false)
    await expect(createFormRows.locator('.form-row-label')).toHaveText([
      '名称',
      /^知识库\s*!$/,
      /^服务商与模型\s*!$/,
      '备注',
    ])
    const knowledgeHelp = createFormRows.nth(1).locator('.form-row-label .field-help')
    await expect(knowledgeHelp).toHaveText('!')
    await expect(knowledgeHelp).toHaveAttribute(
      'aria-label',
      '勾选后，组内成员和应用可用 Access Key 检索该知识库，保存后生效。停用的知识库不能新增授权；权限取所在分组的并集。',
    )
    await expect(createFormRows.nth(1).locator('.form-row-control')).not.toContainText('勾选后')
    await expect(createFormRows.first()).toHaveCSS('grid-template-columns', /\S+ \S+/)
    await expect(createDialog.getByLabel('名称', { exact: true })).toHaveAttribute('required', '')
    await expect(createFormRows.nth(2).locator('.form-row-label')).toHaveClass(/required-label/)
    await expect(createFormRows.nth(2).locator('.group-model-field')).toHaveAttribute(
      'aria-required',
      'true',
    )
    expect(state.modelQueries.at(-1)?.get('status')).toBe('ACTIVE')
    await expect(createDialog.getByLabel('备注', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('Claude Sonnet', { exact: true })).toHaveCount(0)
    // 左栏只列启用的服务商，默认查看第一家；角标是已选/总数。
    const createScopes = createDialog.locator('.group-routing-provider-row')
    await expect(createScopes).toHaveCount(1)
    await expect(createScopes.first()).toContainText('DeepSeek')
    await expect(createScopes.first()).toHaveClass(/is-viewing/)
    await expect(createScopes.first().locator('.group-routing-scope-count')).toHaveText('0 / 1')
    await expect(createDialog.getByRole('button', { name: /^全部模型/ })).toHaveCount(0)
    const createModelsHead = createDialog.locator('.group-routing-models .group-routing-pane-head')
    await expect(createModelsHead.getByText('DeepSeek', { exact: true })).toBeVisible()
    await expect(createModelsHead.locator('.group-routing-count-tag')).toHaveText('已选 0 / 1')
    const createBulkActions = createModelsHead.locator('.group-routing-bulk-actions')
    await expect(createBulkActions.getByRole('button', { name: '全选', exact: true })).toBeVisible()
    await expect(createBulkActions.locator('.group-routing-action-separator')).toHaveText('/')
    await expect(createBulkActions.getByRole('button', { name: '反选', exact: true })).toBeVisible()
    const createModelSearch = createDialog.getByRole('searchbox', { name: '搜索模型' })
    await expect(createModelSearch).toHaveAttribute('placeholder', '搜索模型名称、编码或厂商')
    await expect(createDialog.locator('.group-routing-search-box > svg')).toHaveCount(0)
    await createModelSearch.fill('deepseek-v4-flash')
    await expect(createDialog.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await createModelSearch.fill('不存在的模型')
    await expect(createDialog.locator('.group-routing-model-row')).toHaveCount(0)
    await expect(createDialog.locator('.group-routing-empty')).toContainText('没有匹配的模型。')
    await createDialog.getByRole('button', { name: '清除筛选', exact: true }).click()
    await expect(createModelSearch).toHaveValue('')
    await expect(createDialog.getByText('deepseek-v4-flash', { exact: true })).toBeVisible()
    const createModelRow = createDialog
      .locator('.group-routing-model-row')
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
      .locator('.group-routing-model-row')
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
    // 这个分组被回填过 DeepSeek 授权，却一个模型都没勾：打开就自动撤销，复选框也勾不上。
    const deepSeekGrant = dialog.getByRole('checkbox', {
      name: '授权路由到 DeepSeek',
      exact: true,
    })
    await expect(deepSeekGrant).not.toBeChecked()
    await expect(deepSeekGrant).toBeDisabled()
    await dialog.getByLabel('名称', { exact: true }).fill('研发平台组')
    await dialog.getByLabel('备注', { exact: true }).fill('更新后的备注')
    await active.check()
    // 在服务商的视图里有已选模型，这家就自动授权并可勾选了。
    await expect(deepSeekGrant).toBeEnabled()
    await expect(deepSeekGrant).toBeChecked()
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
    // 已选计数按当前服务商算，不随搜索词变化；左栏角标同样是已选/总数。
    const editModelsHead = dialog.locator('.group-routing-models .group-routing-pane-head')
    await expect(editModelsHead.locator('.group-routing-count-tag')).toHaveText('已选 1 / 1')
    const editScopeCounts = dialog
      .locator('.group-routing-provider-row')
      .locator('.group-routing-scope-count')
    await expect(editScopeCounts).toHaveText(['1 / 1'])
    await dialog.getByRole('button', { name: '清空模型搜索', exact: true }).click()
    await expect(active).toBeVisible()
    // “只看已选”能从当前服务商的模型里挑出已授权的模型，代替原来的已选模型面板。
    await dialog.getByLabel('只看已选', { exact: true }).check()
    await expect(dialog.locator('.group-routing-model-row')).toHaveCount(1)
    await expect(dialog.getByText('DeepSeek V4 Flash', { exact: true })).toBeVisible()
    await dialog.getByLabel('只看已选', { exact: true }).uncheck()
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

  test('只列出启用服务商实际提供的启用模型，保留不可见的历史授权', async ({ page }) => {
    const state = await fixture(page)
    state.providers[0].status = 'DISABLED'
    state.providers.push({ ...state.providers[0], id: '82', name: 'Relay', status: 'ACTIVE' })
    state.models.push(
      { ...state.models[1], id: '73', name: '未映射模型', code: 'unmapped' },
      { ...state.models[1], id: '74', name: '停用模型', code: 'disabled', status: 'DISABLED' },
    )
    state.providerMappings.set('82', [{ modelId: '72' }, { modelId: '74' }])
    state.groups.push({ id: '51', name: '研发组', status: 'ACTIVE', createdAt: stamp })
    state.relationships.set('groups/51/models', new Set(['71']))
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page.reload()
    const dialog = modal(page)
    const rows = dialog.locator('.group-routing-model-row strong')
    const counts = dialog.locator('.group-routing-scope-count')
    await page.getByRole('button', { name: '创建分组' }).click()
    await expect(rows).toHaveText(['Claude Sonnet'])
    await expect(counts).toHaveText(['0 / 1'])
    await expect(dialog.getByRole('button', { name: /^DeepSeek/ })).toHaveCount(0)
    await dialog.getByRole('searchbox').fill('deepseek')
    await expect(dialog.getByText('没有匹配的模型。')).toBeVisible()
    await dialog.getByRole('searchbox').fill('')
    await expect(rows).toHaveText(['Claude Sonnet'])
    await dialog.getByRole('button', { name: '关闭', exact: true }).click()

    await page.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(rows).toHaveText(['Claude Sonnet'])
    await expect(counts).toHaveText(['0 / 1'])
    await dialog.getByRole('button', { name: '全选', exact: true }).click()
    await expect(counts).toHaveText(['1 / 1'])
    await dialog.getByRole('button', { name: '反选', exact: true }).click()
    await dialog.getByLabel('名称', { exact: true }).fill('研发平台组')
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    expect(state.relationships.get('groups/51/models')).toEqual(new Set(['71']))

    // 发布方停用但另一家仍在提供，模型可见。再启用发布方也不会重复计数。
    state.providerMappings.get('82')!.push({ modelId: '71' })
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    await expect(counts).toHaveText(['1 / 2'])
    await expect(dialog.getByRole('checkbox', { name: '授权 DeepSeek V4 Flash' })).toBeChecked()
    await dialog.getByRole('button', { name: '关闭', exact: true }).click()
    state.providers[0].status = 'ACTIVE'
    await page.getByRole('button', { name: '创建分组' }).click()
    await expect(counts).toHaveText(['0 / 1', '0 / 2'])
    await expect(rows).toHaveText(['DeepSeek V4 Flash'])
    await dialog.getByRole('button', { name: /^Relay/ }).click()
    await expect(rows).toHaveText(['DeepSeek V4 Flash', 'Claude Sonnet'])
  })

  test('旧弹窗的服务商映射晚到不会让新弹窗显示未提供的模型', async ({ page }) => {
    const state = await fixture(page)
    let release = () => {}
    const released = new Promise<void>((resolve) => {
      release = resolve
    })
    await page.route(
      '**/api/v1/providers/81',
      async (route) => {
        await released
        await route.fulfill({
          json: { code: 'OK', data: { ...state.providers[0], mappings: [{ modelId: '71' }] } },
        })
      },
      { times: 1 },
    )
    await signIn(page)
    await navigateTo(page, '用户分组')
    const dialog = modal(page)
    const first = page.waitForRequest('**/api/v1/providers/81')
    await page.getByRole('button', { name: '创建分组' }).click()
    await first
    await expect(dialog.locator('.group-routing-models .group-routing-empty')).toBeVisible()
    await expect(dialog.locator('.group-routing-model-row')).toHaveCount(0)
    await dialog.getByRole('button', { name: '关闭', exact: true }).click()

    state.providerMappings.set('81', [])
    await page.getByRole('button', { name: '创建分组' }).click()
    const empty = dialog.getByText('该服务商暂无启用的模型。')
    await expect(empty).toBeVisible()
    const stale = page.waitForResponse('**/api/v1/providers/81')
    release()
    await stale
    await dialog.getByRole('button', { name: /^DeepSeek/ }).click()
    await expect(dialog.getByText('该服务商暂无启用的模型。')).toBeVisible()
    await expect(empty).toBeVisible()
    await expect(dialog.locator('.group-routing-model-row')).toHaveCount(0)
    await expect(dialog.locator('.group-routing-scope-count')).toHaveText(['0 / 0'])
  })

  test('访问模型支持对当前筛选结果全选和反选', async ({ page }) => {
    const state = await fixture(page)
    state.providerMappings.get('81')!.push({ modelId: '72' })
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
    const createCatalog = createDialog.locator('.group-routing-models')
    const createSelectAll = createCatalog.getByRole('button', { name: '全选', exact: true })
    const createInvertSelection = createCatalog.getByRole('button', {
      name: '反选',
      exact: true,
    })
    const createSearch = createDialog.getByRole('searchbox', { name: '搜索模型' })
    const createSelectedCount = createCatalog.locator('.group-routing-count-tag')
    await expect(createDialog.locator('.group-routing-workspace')).toHaveCSS(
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
    await expect(createSelectedCount).toHaveText('已选 2 / 2')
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
    await expect(createSelectedCount).toHaveText('已选 1 / 2')
    await createSearch.fill('')
    await expect(claude).toBeChecked()
    await claude.uncheck()
    await expect(createSelectedCount).toHaveText('已选 0 / 2')
    await createDialog.getByRole('button', { name: '关闭', exact: true }).click()

    await page.getByRole('button', { name: '编辑', exact: true }).click()
    const editDialog = modal(page)
    const editCatalog = editDialog.locator('.group-routing-models')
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

  test('创建和编辑分组时授权服务商，停用的服务商不显示且保存时撤销授权', async ({ page }) => {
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
    const official = createDialog.getByRole('checkbox', {
      name: '授权路由到 DeepSeek',
      exact: true,
    })
    await createDialog
      .getByRole('checkbox', { name: '授权 DeepSeek V4 Flash', exact: true })
      .check()
    // 停用的服务商路由不到，左栏里一个都不列。
    await expect(
      createDialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true }),
    ).toHaveCount(0)
    await expect(createDialog.locator('.group-routing-provider-row')).toHaveCount(1)

    // 勾选服务商的模型会自动授权；服务商仍是必填项，取消后阻止提交，不发请求。
    await expect(official).toBeChecked()
    await official.uncheck()
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(page.locator('.toast')).toContainText('请至少勾选一个服务商')
    await expect(createDialog).toHaveCount(1)

    await official.check()
    await createDialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(createDialog).toHaveCount(0)
    const created = state.groups.find((group) => group.name === '官方组')!
    expect([...state.relationships.get(`groups/${created.id}/providers`)!]).toEqual(['81'])

    // 服务商被停用后，它的授权既不展示也不再提交，保存时一并撤销。
    state.relationships.get(`groups/${created.id}/providers`)!.add('82')
    await page
      .getByRole('row', { name: /官方组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const editDialog = modal(page)
    await expect(editDialog.getByRole('checkbox', { name: '授权路由到 DeepSeek' })).toBeChecked()
    await expect(
      editDialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true }),
    ).toHaveCount(0)
    const update = page.waitForRequest(
      (request) =>
        request.method() === 'PUT' && request.url().endsWith(`/api/v1/groups/${created.id}`),
    )
    await editDialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editDialog).toHaveCount(0)
    expect((await update).postDataJSON().providerIds).toEqual(['81'])
    expect([...state.relationships.get(`groups/${created.id}/providers`)!]).toEqual(['81'])
  })

  test('分组停用且已授权服务商都停用时仍能保存，服务商授权保持原样', async ({ page }) => {
    const state = await fixture(page)
    // DeepSeek 是这个分组唯一授权过的服务商，后来被停用；CC Vibe 启用着但从没授权过。
    state.providers[0].status = 'DISABLED'
    state.providers.push({
      ...state.providers[0],
      id: '82',
      name: 'CC Vibe',
      code: 'cc-vibe',
      status: 'ACTIVE',
    })
    state.groups.push({
      id: '51',
      code: 'engineering',
      name: '研发组',
      status: 'DISABLED',
      createdAt: stamp,
    })
    state.relationships.set('groups/51/providers', new Set(['81']))
    state.relationships.set('groups/51/models', new Set(['71']))
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page
      .getByRole('row', { name: /研发组/ })
      .getByRole('button', { name: '编辑', exact: true })
      .click()
    const dialog = modal(page)
    // 停用的 DeepSeek 不列出；CC Vibe 列出但勾不上——分组停用时不能新增授权。
    await expect(dialog.getByRole('checkbox', { name: '授权路由到 DeepSeek' })).toHaveCount(0)
    await expect(
      dialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true }),
    ).toBeDisabled()
    await expect(dialog.locator('[data-provider-locked]')).toContainText('保存后保持原样')
    // 一个都勾不上时不该被必填校验拦住，也不提交 providerIds：服务端保留原有授权。
    const update = page.waitForRequest(
      (request) => request.method() === 'PUT' && request.url().endsWith('/api/v1/groups/51'),
    )
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    expect((await update).postDataJSON().providerIds).toBeUndefined()
    expect([...state.relationships.get('groups/51/providers')!]).toEqual(['81'])
  })

  test('左栏没有全部模型，点击服务商只看它提供的模型并联动授权', async ({ page }) => {
    const state = await fixture(page)
    state.providers.push({
      ...state.providers[0],
      id: '82',
      name: 'CC Vibe',
      code: 'cc-vibe',
      status: 'ACTIVE',
    })
    // CC Vibe 只提供 Claude Sonnet；DeepSeek V4 Flash 不在它名下。
    state.providerMappings.set('82', [
      {
        id: '93',
        providerId: '82',
        modelId: '72',
        upstreamModelCode: 'claude-sonnet',
        priority: 100,
        createdAt: stamp,
        updatedAt: stamp,
      },
    ])
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组' }).click()
    const dialog = modal(page)
    const deepSeekModel = dialog.getByRole('checkbox', {
      name: '授权 DeepSeek V4 Flash',
      exact: true,
    })
    const claudeModel = dialog.getByRole('checkbox', { name: '授权 Claude Sonnet', exact: true })
    const scopeRows = dialog.locator('.group-routing-provider-row')
    // 左栏只列服务商，默认查看第一家 DeepSeek，右侧只显示它提供的模型。
    await expect(scopeRows).toHaveCount(2)
    await expect(dialog.getByRole('button', { name: /^全部模型/ })).toHaveCount(0)
    await expect(scopeRows.first()).toHaveClass(/is-viewing/)
    await expect(deepSeekModel).toBeVisible()
    await expect(claudeModel).toHaveCount(0)

    await dialog.getByRole('button', { name: /^CC Vibe/ }).click()
    await expect(dialog.locator('.group-routing-models .group-routing-pane-head')).toContainText(
      'CC Vibe',
    )
    await expect(deepSeekModel).toHaveCount(0)
    await expect(claudeModel).toBeVisible()
    // 一个模型都没勾时这家路由不到任何东西：左栏勾不上，也不提示“尚未勾选”。
    const vibeGrant = dialog.getByRole('checkbox', { name: '授权路由到 CC Vibe', exact: true })
    await expect(vibeGrant).toBeDisabled()
    await expect(vibeGrant).not.toBeChecked()
    await expect(dialog.locator('.group-routing-notice')).toHaveCount(0)
    await mkdir('../.cache/web-visual', { recursive: true })
    await dialog.screenshot({ path: '../.cache/web-visual/group-provider-needs-model.png' })

    // 在这家的视图里勾模型就是要走这家，授权自动补上；
    // 模型授权是全局的，切到别家再切回 CC Vibe 照样是勾选状态。
    await claudeModel.check()
    await expect(
      dialog
        .locator('.group-routing-provider-row')
        .filter({ hasText: 'CC Vibe' })
        .locator('.group-routing-scope-count'),
    ).toHaveText('1 / 1')
    await expect(vibeGrant).toBeEnabled()
    await expect(vibeGrant).toBeChecked()
    // 手动取消授权后才提示：它名下勾着的模型不会经它路由。
    await vibeGrant.uncheck()
    await expect(dialog.locator('.group-routing-notice')).toContainText('尚未勾选 CC Vibe')
    await vibeGrant.check()
    await expect(dialog.locator('.group-routing-notice')).toHaveCount(0)
    // 把这家最后一个已选模型取消掉，授权跟着自动撤销。
    await claudeModel.uncheck()
    await expect(vibeGrant).not.toBeChecked()
    await expect(vibeGrant).toBeDisabled()
    await claudeModel.check()
    await expect(vibeGrant).toBeChecked()
    // 左栏角标按服务商各算各的：勾的是 CC Vibe 的模型，DeepSeek 那行不动。
    await expect(scopeRows.first().locator('.group-routing-scope-count')).toHaveText('0 / 1')
    await expect(
      scopeRows.filter({ hasText: 'CC Vibe' }).locator('.group-routing-scope-count'),
    ).toHaveText('1 / 1')
    await dialog.getByRole('button', { name: /^DeepSeek\b/ }).click()
    await expect(claudeModel).toHaveCount(0)
    await expect(deepSeekModel).toBeVisible()
    await expect(deepSeekModel).not.toBeChecked()
    await expect(
      dialog.locator('.group-routing-models .group-routing-pane-head strong'),
    ).toHaveText('DeepSeek')
    await dialog.getByRole('button', { name: /^CC Vibe\b/ }).click()
    await expect(deepSeekModel).toHaveCount(0)
    await expect(claudeModel).toBeChecked()

    await dialog.getByLabel('名称', { exact: true }).fill('三方组')
    await dialog.getByRole('button', { name: '创建', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    const created = state.groups.find((group) => group.name === '三方组')!
    expect([...state.relationships.get(`groups/${created.id}/models`)!]).toEqual(['72'])
    expect([...state.relationships.get(`groups/${created.id}/providers`)!]).toEqual(['82'])
  })

  test('服务商模型加载失败时可重试，不影响其他服务商', async ({ page }) => {
    await fixture(page)
    let attempts = 0
    await page.route('**/api/v1/providers/81', async (route) => {
      attempts += 1
      if (attempts <= 2) {
        await route.fulfill({
          status: 503,
          json: { code: 'SERVICE_UNAVAILABLE', message: 'Service unavailable.' },
        })
        return
      }
      await route.fallback()
    })
    await signIn(page)
    await navigateTo(page, '用户分组')

    await page.getByRole('button', { name: '创建分组' }).click()
    const dialog = modal(page)
    const count = dialog
      .locator('.group-routing-provider-row')
      .first()
      .locator('.group-routing-scope-count')
    // 映射没拉到时已选位置用半角连字符占位，总数退回列表接口给的 modelCount。
    await expect(count).toHaveText('- / 1')
    const failed = dialog.locator('[data-scope-failed]')
    await expect(failed).toBeVisible()
    await expect(dialog.locator('.group-routing-model-row')).toHaveCount(0)
    await expect(dialog.getByRole('button', { name: '全选', exact: true })).toBeDisabled()
    await failed.getByRole('button', { name: '重试' }).click()
    await expect.poll(() => attempts).toBe(2)
    await dialog.getByRole('button', { name: /^DeepSeek\b/ }).click()
    await expect(dialog.locator('[data-scope-failed]')).toContainText('服务商模型加载失败。')
    await dialog
      .locator('[data-scope-failed]')
      .getByRole('button', { name: '重试', exact: true })
      .click()
    await expect(
      dialog.getByRole('checkbox', { name: '授权 DeepSeek V4 Flash', exact: true }),
    ).toBeVisible()
    await expect(count).toHaveText('0 / 1')
  })

  test('编辑时服务商映射失败不能绕过授权校验，重试后可正常保存', async ({ page }) => {
    const state = await fixture(page)
    state.groups.push({ id: '51', name: '研发组', status: 'ACTIVE', createdAt: stamp })
    state.relationships.set('groups/51/models', new Set(['71']))
    await page.route(
      '**/api/v1/providers/81',
      (route) => route.fulfill({ status: 503, json: { code: 'SERVICE_UNAVAILABLE' } }),
      { times: 1 },
    )
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    const dialog = modal(page)
    const save = dialog.getByRole('button', { name: '保存', exact: true })
    const failed = dialog.locator('[data-scope-failed]')
    await expect(failed).toBeVisible()
    await expect(save).toBeDisabled()
    await failed.getByRole('button', { name: '重试' }).click()
    await expect(dialog.getByRole('checkbox', { name: '授权 DeepSeek V4 Flash' })).toBeChecked()
    await save.click()
    await expect(page.locator('.toast')).toContainText('请至少勾选一个服务商')
    await dialog.getByRole('checkbox', { name: '授权路由到 DeepSeek' }).check()
    await save.click()
    await expect(dialog).toHaveCount(0)
    expect(state.relationships.get('groups/51/providers')).toEqual(new Set(['81']))
  })

  test('未查看的服务商映射失败时提示原因，重试后可保存', async ({ page }) => {
    const state = await fixture(page)
    state.providers.push({
      ...state.providers[0],
      id: '82',
      name: 'CC Vibe',
      code: 'cc-vibe',
      status: 'ACTIVE',
    })
    state.providerMappings.set('82', [{ modelId: '72' }])
    state.groups.push({ id: '51', name: '研发组', status: 'ACTIVE', createdAt: stamp })
    state.relationships.set('groups/51/models', new Set(['71']))
    state.relationships.set('groups/51/providers', new Set(['81']))
    await page.route(
      '**/api/v1/providers/82',
      (route) => route.fulfill({ status: 503, json: { code: 'SERVICE_UNAVAILABLE' } }),
      { times: 1 },
    )
    await signIn(page)
    await navigateTo(page, '用户分组')
    await page.getByRole('button', { name: '编辑', exact: true }).click()
    const dialog = modal(page)
    const save = dialog.getByRole('button', { name: '保存', exact: true })
    const notice = dialog.locator('[data-other-scopes-failed]')
    // 当前查看的 DeepSeek 正常，失败的是另一家，保存被禁用时要能看到原因。
    await expect(dialog.getByRole('checkbox', { name: '授权 DeepSeek V4 Flash' })).toBeChecked()
    await expect(notice).toContainText('CC Vibe 的模型加载失败，请重试后再保存。')
    await expect(dialog.locator('[data-scope-failed]')).toHaveCount(0)
    await expect(save).toBeDisabled()
    await notice.getByRole('button', { name: '重试' }).click()
    await expect(notice).toHaveCount(0)
    await save.click()
    await expect(dialog).toHaveCount(0)
    expect(state.relationships.get('groups/51/providers')).toEqual(new Set(['81']))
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
