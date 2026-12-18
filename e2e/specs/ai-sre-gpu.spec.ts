import {
  expect,
  request as playwrightRequest,
  test,
  type APIRequestContext,
  type APIResponse,
  type Page,
} from '@playwright/test'

import { adminUser, importedClusterName, kindClusterName } from '../env'

const controlPlaneNodeName = `${kindClusterName}-control-plane`

// Headerless GPU endpoints (/api/v1/gpu/...) resolve the cluster from the
// x-cluster-name header; cluster-scoped resource paths embed it in the URL.
const clusterHeader = { 'x-cluster-name': importedClusterName }
const clusterPath = `/api/v1/_clusters/${encodeURIComponent(importedClusterName)}`

interface ChangePlanStepBody {
  id: number
  seq: number
  toolName: string
  status: string
}

interface ChangePlanBody {
  id: number
  status: string
  username: string
  dangerLevel: string
  blastRadiusJson?: string
  steps: ChangePlanStepBody[]
}

interface BlastRadiusBody {
  clusters?: string[]
  namespaces?: string[]
  resources?: string[]
}

async function expectJSON<T>(response: APIResponse, status: number) {
  const text = await response.text()
  expect(response.status(), text).toBe(status)
  return JSON.parse(text) as T
}

async function expectStatus(response: APIResponse, status: number) {
  const text = await response.text()
  expect(response.status(), text).toBe(status)
}

// Uncaught exceptions, real console errors and API 5xx responses fail the
// test. The browser's own "Failed to load resource" console lines for 4xx
// responses are noise here (covered by explicit status assertions instead).
function trackPageProblems(page: Page): string[] {
  const problems: string[] = []
  page.on('pageerror', (error) => problems.push(`pageerror: ${error.message}`))
  page.on('console', (message) => {
    if (
      message.type() === 'error' &&
      !/Failed to load resource/i.test(message.text()) &&
      // The shared fetch helper logs the designed pod-metrics degradation
      // (neither Prometheus nor metrics-server on the cluster) the same way.
      !/Failed to get pod metrics from both Prometheus and metrics-server/.test(
        message.text()
      ) &&
      // An in-flight request canceled by the test's own page navigation
      // rejects with this TypeError; it is a timing artifact, not a defect.
      !/API request failed: TypeError: Failed to fetch/.test(message.text())
    ) {
      problems.push(`console.error: ${message.text()}`)
    }
  })
  page.on('response', (response) => {
    if (response.status() >= 500 && response.url().includes('/api/')) {
      // Designed degradation responses, not page problems: GET 503 from the
      // alertmanager endpoints ("AlertManager not configured for this
      // cluster") and the pod metrics 500 returned when the cluster has
      // neither Prometheus nor metrics-server. The UI renders its empty
      // states for both.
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

const configMapYaml = (name: string) => `apiVersion: v1
kind: ConfigMap
metadata:
  name: ${name}
  namespace: default
data:
  owner: kube-osprey-e2e
`

// POST /api/v1/change-plans with one safe apply_resource step; returns the
// parsed plan plus the raw body so the test can prove no secret leaks.
async function createConfigMapPlan(
  request: APIRequestContext,
  description: string,
  configMapName: string
) {
  const response = await request.post('/api/v1/change-plans', {
    data: {
      description,
      steps: [
        {
          toolName: 'apply_resource',
          description: `E2E: create ConfigMap ${configMapName} in default`,
          args: {
            cluster: importedClusterName,
            yaml: configMapYaml(configMapName),
          },
        },
      ],
    },
  })
  const raw = await response.text()
  expect(response.status(), raw).toBe(201)
  return { plan: JSON.parse(raw) as ChangePlanBody, raw }
}

test.describe('AI SRE home and Kubernetes base', () => {
  test('renders the AI SRE home with real cluster health and the no-GPU friendly state', async ({
    page,
    request,
  }) => {
    const problems = trackPageProblems(page)

    // The home health card shows the cluster's real score; pin the API shape
    // first so the UI assertion below cannot pass on a blank card.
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

    // kind nodes expose no nvidia.com/gpu resource, so the GPU health card
    // renders its friendly empty state instead of the legacy "DCGM not
    // connected" degradation strip. The page description also mentions
    // "GPU compute health", so pin the card title.
    await expect(
      page.getByText('GPU Compute Health', { exact: true })
    ).toBeVisible()
    await expect(page.getByText('No GPU nodes detected')).toBeVisible()
    await expect(page.getByText('DCGM not connected')).toHaveCount(0)

    // The generic K8s health card complements the GPU card on non-GPU
    // clusters: the score badge resolves to a number, never "—" or blank.
    await expect(
      page.getByText('Cluster Health & Alerts', { exact: true })
    ).toBeVisible()
    await expect(page.locator('div.rounded-xl.text-xl')).toHaveText(/^\d{1,3}$/)

    await page.getByRole('link', { name: 'Open GPU Monitor' }).click()
    await page.waitForURL('**/gpu')
    await expect(
      page.getByRole('heading', { name: 'Accelerators' })
    ).toBeVisible()

    // The base overview entry card keeps the K8s console one click away.
    await page.goto('/')
    await page.getByRole('link', { name: /Kubernetes Base Overview/ }).click()
    await page.waitForURL('**/cluster-overview')
    await expect(
      page.getByRole('heading', { name: 'Overview', exact: true })
    ).toBeVisible()

    expectNoPageProblems(problems)
  })
})

test.describe('GPU console', () => {
  test('renders every /gpu tab with CPU-only graceful degradation', async ({
    page,
    request,
  }) => {
    const problems = trackPageProblems(page)

    await page.goto('/gpu')
    await expect(
      page.getByRole('heading', { name: 'Accelerators' })
    ).toBeVisible()

    // kind nodes expose no nvidia.com/gpu resource: the nodes tab shows its
    // empty state, not an error.
    const nodesTab = page.getByRole('tab', { name: 'Nodes' })
    await expect(nodesTab).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByText('No GPU nodes in this cluster')).toBeVisible()

    await page.getByRole('tab', { name: 'Queue' }).click()
    await expect(page.getByText('No GPU workloads are queued')).toBeVisible()

    await page.getByRole('tab', { name: 'Diagnosis' }).click()
    await expect(page.getByText('No GPU fault signals found')).toBeVisible()

    // Without Kueue/Volcano the scheduler card renders nothing; the tab
    // itself must still mount and switch cleanly.
    const schedulerTab = page.getByRole('tab', { name: 'Scheduler' })
    await schedulerTab.click()
    await expect(schedulerTab).toHaveAttribute('aria-selected', 'true')

    await page.getByRole('tab', { name: 'FinOps & Inference' }).click()
    await expect(page.getByText('Live GPU metrics unavailable')).toBeVisible()
    await expect(
      page.getByText('No GPU allocations found in this cluster.')
    ).toBeVisible()

    // Currency switch: USD -> CNY refetches the report with currency=CNY.
    const cnyButton = page.getByRole('button', { name: 'CNY', exact: true })
    const usdButton = page.getByRole('button', { name: 'USD', exact: true })
    const cnyResponsePromise = page.waitForResponse(
      (response) =>
        response.url().includes('/api/v1/gpu/finops?') &&
        response.url().includes('currency=CNY')
    )
    await cnyButton.click()
    expect((await cnyResponsePromise).status()).toBe(200)
    await expect(cnyButton).toHaveAttribute('aria-pressed', 'true')
    await expect(usdButton).toHaveAttribute('aria-pressed', 'false')

    await page.getByRole('tab', { name: 'Trends' }).click()
    await expect(page.getByText('GPU history unavailable')).toBeVisible()

    expectNoPageProblems(problems)

    // Export API: both formats serve attachment downloads built from the same
    // degraded report; neither may 500 on a cluster without Prometheus.
    const csvResponse = await request.get(
      '/api/v1/gpu/finops/export?format=csv',
      { headers: clusterHeader }
    )
    const csvText = await csvResponse.text()
    expect(csvResponse.status(), csvText.slice(0, 200)).toBe(200)
    expect(csvResponse.headers()['content-type']).toContain('text/csv')
    const csvDisposition = csvResponse.headers()['content-disposition']
    expect(csvDisposition).toContain('attachment')
    expect(csvDisposition).toContain('.csv')
    // UTF-8 BOM so Excel decodes the file as UTF-8, then the flat schema.
    expect(csvText.charCodeAt(0)).toBe(0xfeff)
    expect(csvText).toContain('section,name,namespaces')

    const jsonResponse = await request.get(
      '/api/v1/gpu/finops/export?format=json',
      { headers: clusterHeader }
    )
    expect(jsonResponse.headers()['content-disposition']).toContain('.json')
    const report = await expectJSON<{
      dcgmAvailable: boolean
      summary: { currency: string; totalRequested: number }
    }>(jsonResponse, 200)
    expect(report.dcgmAvailable).toBe(false)
    expect(report.summary.currency).toBe('USD')
    expect(Number.isFinite(report.summary.totalRequested)).toBe(true)
  })

  test('loads the /gpu-fleet multi-cluster rollup', async ({ page }) => {
    const problems = trackPageProblems(page)

    await page.goto('/gpu-fleet')
    await expect(
      page.getByRole('heading', { name: 'Multi-cluster GPU Fleet' })
    ).toBeVisible()
    await expect(page.getByText('Clusters', { exact: true }).first()).toBeVisible()
    await expect(page.getByText(importedClusterName).first()).toBeVisible()

    expectNoPageProblems(problems)
  })
})

test.describe('change plan lifecycle', () => {
  test('creates a plan, deep-links the blast radius sheet, guards self-approval and closes the loop', async ({
    page,
    request,
  }, testInfo) => {
    const baseURL = testInfo.project.use.baseURL
    if (typeof baseURL !== 'string') {
      throw new Error('Playwright baseURL is required')
    }

    const suffix = Date.now().toString(36)
    const approveConfigMap = `e2e-ai-sre-cm-approve-${suffix}`
    const rejectConfigMap = `e2e-ai-sre-cm-reject-${suffix}`
    const approverUsername = `e2e-approver-${suffix}`
    const approverPassword = 'E2EApprover!2345'
    const roleName = `e2e-approver-role-${suffix}`

    let approverRequest: APIRequestContext | undefined
    let approverUserId: number | undefined
    let roleId: number | undefined

    try {
      // 1. Create a safe plan over the REST API (201, PENDING, blast radius).
      const { plan, raw } = await createConfigMapPlan(
        request,
        `E2E AI SRE spec: approve and apply ConfigMap ${approveConfigMap}`,
        approveConfigMap
      )
      expect(plan.status).toBe('PENDING')
      expect(plan.steps).toHaveLength(1)
      expect(plan.steps[0].toolName).toBe('apply_resource')
      // The one-time approval token is stored server-side only and must
      // never be serialized back to any client.
      expect(raw).not.toContain('approvalToken')

      const blastRadius = JSON.parse(
        plan.blastRadiusJson ?? ''
      ) as BlastRadiusBody
      expect(blastRadius.namespaces).toContain('default')
      expect(blastRadius.resources).toContain(
        `ConfigMap/${approveConfigMap}`
      )

      // 2. Separation of duties: the creator cannot approve their own plan.
      const selfApprove = await request.post(
        `/api/v1/change-plans/${plan.id}/approve`
      )
      const selfApproveBody = await expectJSON<{ error: string }>(
        selfApprove,
        409
      )
      expect(selfApproveBody.error).toContain('creator')

      // 3. ?planId= deep link opens the detail sheet with the blast radius.
      await page.goto(`/change-plans?planId=${plan.id}`)
      const sheet = page.getByRole('dialog')
      await expect(sheet).toBeVisible()
      await expect(sheet.getByText(`Change Plan #${plan.id}`)).toBeVisible()
      await expect(sheet.getByText('Blast Radius')).toBeVisible()
      await expect(sheet.getByText('Namespaces:')).toBeVisible()
      // The plan badge and the per-step badges share the exact "PENDING"
      // text; the plan-level badge is the first one in the sheet.
      await expect(
        sheet.getByText('PENDING', { exact: true }).first()
      ).toBeVisible()
      await expect(
        sheet.getByText(`Created by ${adminUser.username}`)
      ).toBeVisible()

      // 4. Bootstrap a second user whose only power is change_plans:approve.
      const approverUser = await expectJSON<{ id: number }>(
        await request.post('/api/v1/admin/users/', {
          data: {
            username: approverUsername,
            password: approverPassword,
            name: 'E2E ChangePlan Approver',
          },
        }),
        201
      )
      approverUserId = approverUser.id

      const createdRole = await expectJSON<{ role: { id: number } }>(
        await request.post('/api/v1/admin/roles/', {
          data: {
            name: roleName,
            description: 'E2E: approve change plans cluster-wide',
            clusters: ['*'],
            namespaces: ['*'],
            resources: ['change_plans'],
            verbs: ['approve'],
          },
        }),
        201
      )
      roleId = createdRole.role.id
      await expectJSON(
        await request.post(`/api/v1/admin/roles/${roleId}/assign`, {
          data: { subjectType: 'user', subject: approverUsername },
        }),
        201
      )

      approverRequest = await playwrightRequest.newContext({
        baseURL,
        storageState: { cookies: [], origins: [] },
      })
      const login = await approverRequest.post('/api/auth/login/password', {
        data: { username: approverUsername, password: approverPassword },
      })
      expect([200, 204]).toContain(login.status())
      if (login.status() === 200) {
        // 200 means the admin-created user must first clear the forced
        // password rotation; reusing the credential keeps the test unchanged.
        await expectJSON(
          await approverRequest.post('/api/users/me/password', {
            data: {
              current_password: approverPassword,
              new_password: approverPassword,
            },
          }),
          200
        )
      }

      // 5. Reject path: a rejected plan never touches the cluster.
      const rejectPlan = await createConfigMapPlan(
        request,
        `E2E AI SRE spec: reject ConfigMap ${rejectConfigMap}`,
        rejectConfigMap
      )
      await expectJSON(
        await approverRequest.post(
          `/api/v1/change-plans/${rejectPlan.plan.id}/reject`
        ),
        200
      )
      const rejected = await expectJSON<ChangePlanBody>(
        await request.get(`/api/v1/change-plans/${rejectPlan.plan.id}`),
        200
      )
      expect(rejected.status).toBe('REJECTED')
      expect(
        (
          await request.get(
            `${clusterPath}/configmaps/default/${rejectConfigMap}`
          )
        ).status()
      ).toBe(404)

      // 6. Approve path: UI-created plans auto-apply once approved, so the
      // ConfigMap lands in the cluster; verify, then clean up.
      await expectJSON(
        await approverRequest.post(`/api/v1/change-plans/${plan.id}/approve`),
        200
      )
      // GET /change-plans/{id} returns the full plan body; poll its status.
      await expect
        .poll(
          async () => {
            const response = await request.get(
              `/api/v1/change-plans/${plan.id}`
            )
            const body = (await response.json()) as ChangePlanBody
            return body.status
          },
          { timeout: 30_000 }
        )
        .toBe('APPLIED')
      const applied = await expectJSON<ChangePlanBody>(
        await request.get(`/api/v1/change-plans/${plan.id}`),
        200
      )
      expect(applied.steps[0].status).toBe('APPLIED')

      const appliedConfigMap = await expectJSON<{
        metadata: { name: string; namespace: string }
      }>(
        await request.get(
          `${clusterPath}/configmaps/default/${approveConfigMap}`
        ),
        200
      )
      expect(appliedConfigMap.metadata.name).toBe(approveConfigMap)
      expect(appliedConfigMap.metadata.namespace).toBe('default')

      // The deep-linked sheet reflects the terminal state of the loop.
      await page.goto(`/change-plans?planId=${plan.id}`)
      const appliedSheet = page.getByRole('dialog')
      await expect(appliedSheet).toBeVisible()
      await expect(
        appliedSheet.getByText('APPLIED', { exact: true }).first()
      ).toBeVisible()
      await expect(
        appliedSheet.getByText(`Approved by ${approverUsername}`)
      ).toBeVisible()

      // Cleanup: applied ConfigMap, temporary approver user and its role.
      await expectStatus(
        await request.delete(
          `${clusterPath}/configmaps/default/${approveConfigMap}`
        ),
        200
      )
      // Defensive: the rejected plan's ConfigMap must never exist.
      const rejectCleanup = await request.delete(
        `${clusterPath}/configmaps/default/${rejectConfigMap}`
      )
      expect([200, 404]).toContain(rejectCleanup.status())
      await approverRequest.dispose()
      approverRequest = undefined
      await expectStatus(
        await request.delete(`/api/v1/admin/users/${approverUserId}`),
        200
      )
      approverUserId = undefined
      await expectStatus(
        await request.delete(`/api/v1/admin/roles/${roleId}`),
        200
      )
      roleId = undefined
    } finally {
      await approverRequest?.dispose()
    }
  })
})

test.describe('CPU-only resource details', () => {
  test('keeps node and pod detail pages free of GPU noise', async ({
    page,
    request,
  }) => {
    const problems = trackPageProblems(page)

    const pods = await expectJSON<{
      items: Array<{ metadata: { name: string } }>
    }>(await request.get(`${clusterPath}/pods/kube-system`), 200)
    const corednsPod = pods.items.find((pod) =>
      pod.metadata.name.startsWith('coredns')
    )
    expect(corednsPod, 'kind must run coredns in kube-system').toBeTruthy()

    await page.goto(`/pods/kube-system/${corednsPod!.metadata.name}`)
    // The breadcrumb now renders the capitalized catalog titles.
    await expect(
      page.getByRole('navigation', { name: 'breadcrumb' })
    ).toContainText(/pods/i)
    // CPU-only pods render no GPU context cards at all (zero disturbance).
    await expect(page.getByText('GPU usage', { exact: true })).toHaveCount(0)
    await expect(page.getByText('GPU findings')).toHaveCount(0)

    await page.goto(`/nodes/${controlPlaneNodeName}`)
    await expect(
      page.getByRole('navigation', { name: 'breadcrumb' })
    ).toContainText(/nodes/i)
    await expect(page.getByText('GPU node', { exact: true })).toHaveCount(0)

    expectNoPageProblems(problems)
  })
})
