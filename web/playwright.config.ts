import { defineConfig } from '@playwright/test'
import { runTag } from './e2e/support/env.ts'

// Set here so every worker and the teardown share the same tag.
runTag()

export default defineConfig({
  testDir: 'e2e',
  // Not *.test.ts or *.spec.ts: vitest would pick those up.
  testMatch: '**/*.e2e.ts',
  globalSetup: './e2e/support/global-setup.ts',
  globalTeardown: './e2e/support/global-teardown.ts',
  // The suite shares two WordPress sites and one AI endpoint; one worker keeps it predictable.
  workers: 1,
  fullyParallel: false,
  retries: 0,
  // The machine is shared and often busy: generous limits, no absolute timing in tests.
  timeout: 240_000,
  expect: { timeout: 30_000 },
  outputDir: 'e2e/.results',
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'e2e/.report' }]],
  use: {
    channel: 'msedge',
    headless: process.env.E2E_HEADED ? false : true,
    // Traces record request bodies, and connecting sends an application password. Screenshots
    // only show password fields as dots.
    trace: 'off',
    video: 'off',
    screenshot: 'only-on-failure',
    actionTimeout: 30_000,
    navigationTimeout: 60_000,
    viewport: { width: 1440, height: 900 },
    locale: 'en-IN',
    timezoneId: 'Europe/London',
  },
})
