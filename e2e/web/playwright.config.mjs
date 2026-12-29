import { defineConfig } from '@playwright/test';

/**
 * CDX Web E2E 配置：由 e2e/run-web.sh 通过 e2e/harness.sh 拉起真实 cdx 守护进程后运行。
 * baseURL 取 harness 导出的 CDX_URL（带 ?token=…，首次访问种 session cookie）。
 *
 * 浏览器选择（优先级从高到低）：
 *   1. CDX_E2E_CHROMIUM —— 指定可执行文件（复用本机已缓存的 chromium/headless_shell）；
 *   2. CDX_E2E_CHANNEL  —— playwright channel（如 chrome），用系统安装的浏览器；
 *   3. 默认             —— Playwright 自带 chromium（CI 需 npx playwright install chromium）。
 * e2e/run-web.sh 会在本机缺少对应 revision 时自动回退到系统 Chrome。
 */
export default defineConfig({
  testDir: './tests',
  headless: true,
  workers: 1,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  reporter: [
    ['list'],
    ['json', { outputFile: 'test-results/results.json' }],
  ],
  outputDir: './test-results',
  use: {
    baseURL: process.env.CDX_URL,
    headless: true,
    channel: process.env.CDX_E2E_CHANNEL || undefined,
    launchOptions: process.env.CDX_E2E_CHROMIUM
      ? { executablePath: process.env.CDX_E2E_CHROMIUM }
      : undefined,
    viewport: { width: 1440, height: 900 },
    locale: 'zh-CN',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
});
