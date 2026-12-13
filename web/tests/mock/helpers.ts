import { expect, type Locator, type Page } from '@playwright/test'
import { stamp } from './constants'

export async function expectOnlyModalBodyScrolls(dialog: Locator) {
  const layout = await dialog.evaluate((element) => {
    const body = element.querySelector('.modal-body') as HTMLElement
    const head = element.querySelector('.modal-head') as HTMLElement
    const footer = element.querySelector('.modal-footer') as HTMLElement
    const before = {
      headTop: head.getBoundingClientRect().top,
      footerTop: footer.getBoundingClientRect().top,
      dialogTop: element.getBoundingClientRect().top,
    }
    body.scrollTop = body.scrollHeight
    return {
      scrollable: body.scrollHeight > body.clientHeight,
      scrollTop: body.scrollTop,
      bodyOverflow: getComputedStyle(body).overflowY,
      dialogOverflow: getComputedStyle(element).overflowY,
      headTopUnchanged: head.getBoundingClientRect().top === before.headTop,
      footerTopUnchanged: footer.getBoundingClientRect().top === before.footerTop,
      dialogTopUnchanged: element.getBoundingClientRect().top === before.dialogTop,
    }
  })
  expect(layout).toEqual({
    scrollable: true,
    scrollTop: expect.any(Number),
    bodyOverflow: 'auto',
    dialogOverflow: 'hidden',
    headTopUnchanged: true,
    footerTopUnchanged: true,
    dialogTopUnchanged: true,
  })
  expect(layout.scrollTop).toBeGreaterThan(0)
}
// Claude 订阅额度来自推理响应头中的统一限额，连接测试或手动刷新额度后写入。
export function recordClaudeQuota(resource: any, fiveHour: number, sevenDay: number) {
  resource.quotaStatus = 'AVAILABLE'
  resource.quotaCheckedAt = stamp
  resource.quotaResetsAt = stamp
  resource.quotaDetails = [
    {
      code: 'subscription',
      name: 'Subscription',
      status: 'AVAILABLE',
      unit: null,
      limitValue: null,
      usedValue: null,
      remainingValue: null,
      usedPercent: null,
      windowDurationSeconds: null,
      resetsAt: null,
      reachedType: null,
      observedAt: stamp,
    },
    {
      code: 'five_hour',
      name: null,
      status: 'AVAILABLE',
      unit: 'PERCENT',
      limitValue: null,
      usedValue: null,
      remainingValue: null,
      usedPercent: fiveHour,
      windowDurationSeconds: 18000,
      resetsAt: stamp,
      reachedType: null,
      observedAt: stamp,
    },
    {
      code: 'seven_day',
      name: null,
      status: 'AVAILABLE',
      unit: 'PERCENT',
      limitValue: null,
      usedValue: null,
      remainingValue: null,
      usedPercent: sevenDay,
      windowDurationSeconds: 604800,
      resetsAt: stamp,
      reachedType: null,
      observedAt: stamp,
    },
  ]
}

const navigationGroups: Record<string, string> = {
  用户管理: '基础配置',
  应用管理: '基础配置',
  用户分组: '基础配置',
  模型管理: '基础配置',
  服务商: '基础配置',
  Providers: 'Basic configuration',
  知识库: '知识库',
  文章管理: '知识库',
  文件管理: '知识库',
  检索测试: '知识库',
  用量分析: '使用记录',
  成本管理: '使用记录',
  操作日志: '使用记录',
}

export async function navigateTo(page: Page, name: keyof typeof navigationGroups) {
  const openNavigation = page.getByRole('button', { name: '打开导航' })
  if (
    (await openNavigation.isVisible()) &&
    !(await page.locator('.sidebar').evaluate((element) => element.classList.contains('open')))
  ) {
    await openNavigation.click()
  }
  const group = page.getByRole('button', { name: navigationGroups[name], exact: true })
  if ((await group.getAttribute('aria-expanded')) !== 'true') await group.click()
  await page.getByRole('link', { name, exact: true }).click()
  // 页面组件是懒加载的：开发服务器冷启动时要先编译目标页，点完链接旧页面还会在屏幕上停留百来毫秒。
  // 不等新页面的标题出现就接着操作，会点到旧页面上文本恰好匹配的元素（例如用户管理页里
  // 分组列写着“研发组”的成员行），那次点击随后被路由切换抹掉，看起来就是“点了没反应”。
  // 会话已失效时路由守卫把导航送回登录页，这也是稳定下来的一种结果，由调用方自己断言。
  const heading = page.locator('main h1', { hasText: name })
  const signInButton = page.getByRole('button', { name: '登录控制台' })
  await expect(heading.or(signInButton).first()).toBeVisible()
}

export async function signIn(page: Page, destination: 'home' | 'members' = 'members') {
  await page.goto('/')
  await page.getByLabel('管理员账号').fill('admin')
  await page.getByLabel('密码', { exact: true }).fill('fixture-password')
  await page.getByRole('button', { name: '登录控制台' }).click()
  await expect(page.getByRole('heading', { name: '首页', exact: true })).toBeVisible()
  if (destination === 'home') return
  await navigateTo(page, '用户管理')
  await expect(page.getByRole('heading', { name: '用户管理', exact: true })).toBeVisible()
}
export const modal = (page: Page) => page.locator('dialog').last()
