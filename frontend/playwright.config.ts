import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { defineConfig, devices } from '@playwright/test'

// Local database settings (E2E_DATABASE_URL, PGPASSWORD) may live in the
// git-ignored ../.env.test. Variables already set win, so CI is unaffected.
// The API started below inherits them, and its Postgres driver reads
// PGPASSWORD when the URL carries no password.
loadLocalEnv(fileURLToPath(new URL('../.env.test', import.meta.url)))

// The smoke test runs the real stack: the Go API on a disposable database,
// with the fake payment provider standing in for Paystack, and Vite in
// front of it. E2E_DATABASE_URL must point at a database the run may fill.
const databaseUrl = process.env.E2E_DATABASE_URL ?? 'postgres://postgres:postgres@localhost:5432/crumb_e2e?sslmode=disable'
const ci = !!process.env.CI

export default defineConfig({
  testDir: './e2e',
  timeout: 90_000,
  // The servers start cold: Vite compiles the app on the first page load,
  // which can slow the first requests on a small machine or CI runner well
  // past the 5s default.
  expect: { timeout: 15_000 },
  retries: ci ? 1 : 0,
  reporter: ci ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: 'http://localhost:5173',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: [
    {
      command: 'go run ./cmd/api',
      cwd: '../backend',
      url: 'http://localhost:8080/readyz',
      timeout: 240_000,
      reuseExistingServer: !ci,
      // The API logs to stdout, including why it failed to start.
      stdout: 'pipe',
      stderr: 'pipe',
      env: {
        APP_ENV: 'development',
        PORT: '8080',
        DATABASE_URL: databaseUrl,
        PAYMENT_PROVIDER: 'fake',
        DEMO_MODE: 'true',
        ALLOWED_ORIGINS: 'http://localhost:5173',
        APP_BASE_URL: 'http://localhost:5173',
      },
    },
    {
      command: 'npm run dev',
      url: 'http://localhost:5173',
      timeout: 60_000,
      reuseExistingServer: !ci,
    },
  ],
})

function loadLocalEnv(path: string) {
  if (!existsSync(path)) return
  for (const raw of readFileSync(path, 'utf8').split(/\r?\n/)) {
    const line = raw.trim()
    if (!line || line.startsWith('#')) continue
    const eq = line.indexOf('=')
    if (eq < 1) continue
    const key = line.slice(0, eq).replace(/^export\s+/, '').trim()
    let value = line.slice(eq + 1).trim()
    if (value.length >= 2 && (value[0] === '"' || value[0] === "'") && value.at(-1) === value[0]) value = value.slice(1, -1)
    if (process.env[key] === undefined) process.env[key] = value
  }
}
