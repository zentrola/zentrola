import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: './tests',
  timeout: 45000,
  expect: { timeout: 7000 },
  fullyParallel: false,
  workers: 1,
  reporter: 'list',
  use: {
    baseURL: process.env.ZENTROLA_WEB_URL || 'http://127.0.0.1:9528',
    locale: 'zh-CN',
    viewport: { width: 1440, height: 1000 },
    trace: 'off',
    screenshot: 'off',
    video: 'off',
    // Linux 下 Chromium 按系统区域设置的字符集生成下载文件名，非 UTF-8 时中文名会退回为 "download"。
    launchOptions: { env: { ...process.env, LC_ALL: 'C.UTF-8' } },
  },
  webServer: process.env.ZENTROLA_WEB_URL
    ? undefined
    : {
        command: 'npm run dev',
        url: 'http://127.0.0.1:9528',
        reuseExistingServer: !process.env.CI,
        timeout: 30000,
      },
})
