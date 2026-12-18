import {
  expect,
  request as playwrightRequest,
  test,
  type APIResponse,
  type Page,
  type Response,
} from '@playwright/test'

import { importedClusterName } from '../env'

// Headerless GPU endpoints (/api/v1/gpu/...) resolve the cluster from the
// x-cluster-name header.
const clusterHeader = { 'x-cluster-name': importedClusterName }

async function expectJSON<T>(response: APIResponse, status: number) {
  const text = await response.text()
  expect(response.status(), text).toBe(status)
  return JSON.parse(text) as T
}

async function expectStatus(response: APIResponse, status: number) {
  const text = await response.text()
  expect(response.status(), text).toBe(status)
}

// Same noise policy as ai-sre-gpu.spec.ts (duplicated on purpose: importing a
// spec file would re-register its tests). Uncaught exceptions, real console
// errors and API 5xx responses fail the test; the browser's own "Failed to
// load resource" lines for 4xx responses, the shared pod-metrics degradation
// log, canceled in-flight fetches and the designed AlertManager 503 /
// pod-metrics 500 degradations are tolerated.
function trackPageProblems(page: Page): string[] {
  const problems: string[] = []
  page.on('pageerror', (error) => problems.push(`pageerror: ${error.message}`))
  page.on('console', (message) => {
    if (
      message.type() === 'error' &&
      !/Failed to load resource/i.test(message.text()) &&
      !/Failed to get pod metrics from both Prometheus and metrics-server/.test(
        message.text()
      ) &&
      !/API request failed: TypeError: Failed to fetch/.test(message.text())
    ) {
      problems.push(`console.error: ${message.text()}`)
    }
  })
  page.on('response', (response) => {
    if (response.status() >= 500 && response.url().includes('/api/')) {
      if (
        (response.status() === 503 &&
          response.request().method() === 'GET' &&
          /\/alertmanager\/(alerts|silences|status)/.test(response.url())) ||
        (response.status() === 500 &&
          /\/prometheus\/pods\/.+\/metrics/.test(response.url()))
      ) {
        return
      }
      problems.push(
        `HTTP ${response.status()} ${response.request().method()} ${response.url()}`
      )
    }
  })
  return problems
}

function expectNoPageProblems(problems: string[]) {
  expect(problems, problems.join('\n')).toHaveLength(0)
}

test.describe('AI SRE home on a non-GPU cluster', () => {
  test('shows the cluster health card with working diagnostics and alerts entries', async ({
    page,
    request,
  }) => {
    const problems = trackPageProblems(page)

    // Pin the real cluster score via the API so the UI badge assertion cannot
    // pass on a blank or errored card.
    const report = await expectJSON<{ score: number }>(
      await request.get('/api/v1/health-report'),
      200
    )
    expect(report.score).toBeGreaterThanOrEqual(0)
    expect(report.score).toBeLessThanOrEqual(100)

    await page.goto('/')
    await expect(
      page.getByRole('heading', { name: 'AI SRE Operations' })
    ).toBeVisible()

    // Generic K8s health card: title, real score badge and counters render
    // even though the cluster has no GPUs, no Prometheus and no AlertManager.
    await expect(
      page.getByText('Cluster Health & Alerts', { exact: true })
    ).toBeVisible()
    // Exact: the "No abnormal checks detected." / "No firing alerts."
    // empty-state lines contain the same words as substrings.
    await expect(page.getByText('Abnormal checks', { exact: true })).toBeVisible()
    await expect(page.getByText('Firing alerts', { exact: true })).toBeVisible()
    // The score badge resolves to a number, never "—" or blank.
    await expect(page.locator('div.rounded-xl.text-xl')).toHaveText(/^\d{1,3}$/)

    // The GPU card degrades to the friendly no-GPU empty state, not to the
    // legacy "DCGM not connected" strip.
    await expect(page.getByText('No GPU nodes detected')).toBeVisible()
    await expect(page.getByText('DCGM not connected')).toHaveCount(0)

    // Entry jumps: diagnostics first.
    await page.getByRole('link', { name: 'Open Diagnostics' }).click()
    await page.waitForURL('**/diagnostics')
    await expect(
      page.getByRole('heading', { name: 'Health Diagnostics' })
    ).toBeVisible()

    // Then the alert center (the quick-links grid repeats the label, so the
    // card entry in the top grid is the first match in DOM order).
    await page.goto('/')
    await page.getByRole('link', { name: 'Alert Center' }).first().click()
    await page.waitForURL('**/alerts')
    await expect(
      page.getByRole('heading', { name: 'Alert Center', exact: true })
    ).toBeVisible()

    expectNoPageProblems(problems)
  })
})

test.describe('global FinOps cost display toggle', () => {
  test('hides money everywhere when disabled and restores the default', async ({
    page,
    request,
  }) => {
    const problems = trackPageProblems(page)

    const setCostDisplay = async (enabled: boolean) => {
      await expectStatus(
        await request.put('/api/v1/admin/general-setting/', {
          data: { finopsCostDisplayEnabled: enabled },
        }),
        200
      )
    }
    const costCapability = async () =>
      (
        await expectJSON<{
          capabilities: { finopsCostDisplayEnabled: boolean }
        }>(await request.get('/api/v1/bootstrap'), 200)
      ).capabilities.finopsCostDisplayEnabled

    try {
      // Baseline: the console ships with cost display on.
      expect(await costCapability()).toBe(true)

      await setCostDisplay(false)
      expect(await costCapability()).toBe(false)

      // The report strips money: costEnabled flips off and the currency is
      // emptied while card counts and utilization stay populated.
      const finops = await expectJSON<{
        costEnabled: boolean
        summary: { currency: string; totalRequested: number }
      }>(await request.get('/api/v1/gpu/finops', { headers: clusterHeader }), 200)
      expect(finops.costEnabled).toBe(false)
      expect(finops.summary.currency).toBe('')
      expect(Number.isFinite(finops.summary.totalRequested)).toBe(true)

      // The CSV export drops the pricing columns from its header entirely.
      const csvResponse = await request.get(
        '/api/v1/gpu/finops/export?format=csv',
        { headers: clusterHeader }
      )
      const csvText = await csvResponse.text()
      expect(csvResponse.status(), csvText.slice(0, 200)).toBe(200)
      expect(csvText.charCodeAt(0)).toBe(0xfeff)
      const headerLine = csvText
        .split('\n')[0]
        .replace(/^\uFEFF/, '')
        .replace(/\r$/, '')
      expect(headerLine).toContain('section,name,namespaces')
      expect(headerLine).not.toContain('estimated_hourly_cost')
      expect(headerLine).not.toContain('estimated_monthly_cost')
      expect(headerLine).not.toContain('estimated_monthly_waste')
      expect(headerLine).not.toContain('currency')

      // Fresh page load picks the capability up: the FinOps tab hides the
      // currency switch and the rate input, and shows pure compute KPIs.
      await page.goto('/gpu')
      await expect(
        page.getByRole('heading', { name: 'Accelerators' })
      ).toBeVisible()
      await page.getByRole('tab', { name: 'FinOps & Inference' }).click()
      await expect(
        page.getByText('Requested GPUs', { exact: true })
      ).toBeVisible()
      await expect(
        page.getByRole('button', { name: 'USD', exact: true })
      ).toHaveCount(0)
      await expect(
        page.getByRole('button', { name: 'CNY', exact: true })
      ).toHaveCount(0)
      await expect(page.getByText('Currency', { exact: true })).toHaveCount(0)
      await expect(
        page.getByText('Hourly rate / card', { exact: true })
      ).toHaveCount(0)
      await expect(
        page.getByText('No GPU allocations found in this cluster.')
      ).toBeVisible()
    } finally {
      // Always leave the console in its shipped state.
      await setCostDisplay(true)
    }

    // The restore is verified, not assumed.
    expect(await costCapability()).toBe(true)
    const finopsRestored = await expectJSON<{ costEnabled: boolean }>(
      await request.get('/api/v1/gpu/finops', { headers: clusterHeader }),
      200
    )
    expect(finopsRestored.costEnabled).toBe(true)

    expectNoPageProblems(problems)
  })
})

test.describe('admin MCP audit log', () => {
  test('renders the MCP tool call audit tab and keeps the API admin-only', async ({
    page,
    request,
  }, testInfo) => {
    const problems = trackPageProblems(page)
    const baseURL = testInfo.project.use.baseURL
    if (typeof baseURL !== 'string') {
      throw new Error('Playwright baseURL is required')
    }

    await page.goto('/settings?tab=audit')
    await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible()

    // Switch to the MCP Tool Calls tab and require its data request to
    // succeed; the table and its filter controls must render.
    const mcpResponsePromise = page.waitForResponse(
      (response) =>
        response.url().includes('/api/v1/admin/mcp-audit-logs') &&
        response.request().method() === 'GET'
    )
    await page.getByRole('tab', { name: 'MCP Tool Calls' }).click()
    const mcpResponse = await mcpResponsePromise
    expect(mcpResponse.status(), await mcpResponse.text()).toBe(200)

    await expect(
      page.getByText('MCP Tool Call Audit', { exact: true })
    ).toBeVisible()
    await expect(page.getByPlaceholder('Filter by user')).toBeVisible()
    await expect(page.getByPlaceholder('Tool name')).toBeVisible()

    // API side: the authenticated admin context can list the audit log.
    await expectStatus(
      await request.get('/api/v1/admin/mcp-audit-logs'),
      200
    )

    // Permission check: an anonymous caller never reaches the audit data.
    const anonymous = await playwrightRequest.newContext({
      baseURL,
      storageState: { cookies: [], origins: [] },
    })
    try {
      await expectStatus(
        await anonymous.get('/api/v1/admin/mcp-audit-logs'),
        401
      )
    } finally {
      await anonymous.dispose()
    }

    expectNoPageProblems(problems)
  })
})

test.describe('topology view', () => {
  test('loads with namespace, unhealthy filter and zoom controls', async ({
    page,
  }) => {
    const problems = trackPageProblems(page)

    // Cluster-scoped calls embed the cluster in the path
    // (/api/v1/_clusters/<name>/topology?namespace=...), so match the API
    // segment — without the /api/ guard the SPA document GET /topology (HTML)
    // would match too.
    const isTopologyGET = (response: Response) =>
      response.url().includes('/api/') &&
      new URL(response.url()).pathname.endsWith('/topology') &&
      response.request().method() === 'GET'
    const topologyResponsePromise = page.waitForResponse(isTopologyGET)
    await page.goto('/topology')
    const topologyResponse = await topologyResponsePromise
    const topologyText = await topologyResponse.text()
    expect(topologyResponse.status(), topologyText.slice(0, 200)).toBe(200)
    const topology = JSON.parse(topologyText) as { available: boolean }

    await expect(
      page.getByRole('heading', { name: 'Topology' })
    ).toBeVisible()
    await expect(page.getByText('Unhealthy only')).toBeVisible()
    await expect(
      page.getByRole('switch', { name: 'Unhealthy only' })
    ).toBeVisible()

    // Zoom controls clamp within [50%, 150%] and reset back to 100%.
    await expect(page.getByRole('button', { name: 'Zoom out' })).toBeVisible()
    await page.getByRole('button', { name: 'Zoom in' }).click()
    await expect(page.getByText('110%', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Reset' }).click()
    await expect(page.getByText('100%', { exact: true })).toBeVisible()

    // The namespace selector offers the cluster-wide _all scope next to the
    // concrete namespaces, and selecting it reloads the graph cleanly.
    await page.getByRole('combobox').first().click()
    await expect(
      page.getByRole('option', { name: 'All namespaces' })
    ).toBeVisible()
    const allNamespacesResponsePromise = page.waitForResponse(
      (response) =>
        isTopologyGET(response) &&
        new URL(response.url()).searchParams.get('namespace') === '_all'
    )
    await page.getByRole('option', { name: 'All namespaces' }).click()
    expect((await allNamespacesResponsePromise).status()).toBe(200)

    // Graceful degradation: without the sync engine the page keeps its
    // controls and explains the missing data instead of erroring.
    const syncBadge = page.getByText(/Sync engine data unavailable/)
    if (!topology.available) {
      await expect(syncBadge).toBeVisible()
    } else {
      await expect(syncBadge).toHaveCount(0)
    }

    expectNoPageProblems(problems)
  })
})
