import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ModelDock from '@/components/ModelDock'
import { modeldockApi } from '@/lib/api'

vi.mock('@/lib/api', () => ({ modeldockApi: vi.fn() }))
vi.mock('@/contexts/InstancesContext', () => ({ useInstances: () => ({ instances: [{ name: 'router' }] }) }))
const control = { boot_id: 'boot', revision: 7, state: 'stopped', running: false, engine: 'llama_cpp', engine_identity: 'llama.cpp/pinned', admission: 'allowed', models: ['synthetic'], ready_probe: 'exact model', recovery_required: false, engine_capabilities: { exact_ready: true } }
const run = { run_id: 'run-one', kind: 'evaluation', state: 'succeeded', cleanup_state: 'released', frozen_at: 1 }
const recipe = { recipe_id: 'draft-one', version: 1, publication_state: 'draft', recipe_digest: 'digest', recipe: { description: 'SYNTHETIC use case', engine_identity: 'strata/pinned', conclusion_level: 'synthetic_only' } }
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  vi.mocked(modeldockApi).mockImplementation(async (_name, path, body) => {
    if (body !== undefined) return { state: 'succeeded' }
    if (path === 'control') return control
    if (path === 'evaluation-runs') return { runs: [run] }
    if (path === 'recipes') return { recipes: [recipe] }
    if (path === 'llmfit') return { available: false, reason: 'llmfit_not_configured_or_pin_changed' }
    return { ...run, events: [] }
  })
})
afterEach(() => vi.restoreAllMocks())
async function select() {
  render(<ModelDock />)
  fireEvent.change(screen.getByLabelText('Controlled instance'), { target: { value: 'router' } })
  await screen.findByText(/llmfit_not_configured_or_pin_changed/)
}
describe('actual product routes and bounded intents', () => {
  it.each(['mismatch', 'unknown'])('keeps %s version advisory without extra apply confirmation', async status => {
    vi.mocked(modeldockApi).mockImplementation(async (_name, path, body) => {
      if (body !== undefined) return { state: 'succeeded' }
      if (path === 'control') return { ...control, observed_engine: { source: 'configured-executable', status, reason: 'synthetic', baseline_match: status } }
      if (path === 'llmfit') return { available: false, reason: 'llmfit_not_configured_or_pin_changed' }
      return {}
    })
    await select()
    expect(screen.getByText(/not a version allowlist/)).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Logical model'), { target: { value: 'synthetic' } })
    expect(screen.getByRole('button', { name: 'Confirm engine / load configuration' })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm engine / load configuration' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'operations', expect.objectContaining({ action: 'apply', engine: 'llama_cpp' })))
    expect(window.confirm).toHaveBeenCalledTimes(1)
  })
  it('keeps baseline separate from explicit configured-executable mismatch, never infers runtime or probes on refresh', async () => {
    let probed = false
    const observed = { ...control, observed_engine: { source: 'configured-executable', status: 'mismatch', reason: 'configured_executable_differs_from_adaptation_baseline', build: 'b11717', commit: '848bbda90', baseline_match: 'mismatch' } }
    vi.mocked(modeldockApi).mockImplementation(async (_name, path) => {
      if (path === 'control') return probed ? observed : control
      if (path === 'control?probe_engine=true') { probed = true; return observed }
      if (path === 'llmfit') return { available: false, reason: 'llmfit_not_configured_or_pin_changed' }
      return {}
    })
    await select()
    expect(screen.getByText(/Build unknown/)).toBeInTheDocument()
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[1].includes('probe_engine'))).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Probe configured executable version' }))
    await screen.findByText(/b11717 · reported commit 848bbda90/)
    expect(screen.getByText(/Adaptation baseline identity: llama.cpp\/pinned/)).toBeInTheDocument()
    expect(screen.getByText(/not running-process attestation/)).toBeInTheDocument()
    expect(modeldockApi).toHaveBeenCalledWith('router', 'control?probe_engine=true')
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[2] !== undefined)).toBe(false)
  })
  it('re-GETs recovery identity, requires independent administrator confirmation, and never uses resource-policy identity', async () => {
    let reads = 0
    vi.mocked(modeldockApi).mockImplementation(async (_name, path, body) => {
      if (path === 'control' && body === undefined) return { ...control, state: 'unknown', recovery_required: true, boot_id: ++reads > 1 ? 'fresh-instance-boot' : 'old-instance-boot', revision: reads > 1 ? 9 : 7 }
      if (path === 'control') return { ...control, state: 'stopped' }
      if (path === 'llmfit') return { available: false, reason: 'llmfit_not_configured_or_pin_changed' }
      return {}
    })
    await select()
    expect(screen.getByRole('note')).toHaveTextContent(/independently verify/)
    expect(screen.getByRole('button', { name: 'Confirm engine / load configuration' })).toBeDisabled()
    vi.mocked(window.confirm).mockReturnValueOnce(false)
    fireEvent.click(screen.getByRole('button', { name: 'Verify stopped state' }))
    await waitFor(() => expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining('independently verified owned process-tree exit')))
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[3] === 'PUT')).toBe(false)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Verify stopped state' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Verify stopped state' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'control', { boot_id: 'fresh-instance-boot', expected_revision: 9, verified_stopped: true }, 'PUT'))
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[1].includes('resource-policy') || c[1] === 'operations')).toBe(false)
  })
  it.each(['running', 'operation'])('refuses recovery if the fresh snapshot has %s', async blocked => {
    let reads = 0
    vi.mocked(modeldockApi).mockImplementation(async (_name, path) => {
      if (path === 'control') return { ...control, ...(++reads > 1 ? blocked === 'running' ? { running: true } : { active_operation: 'synthetic-active' } : {}) }
      if (path === 'llmfit') return { available: false, reason: 'llmfit_not_configured_or_pin_changed' }
      return {}
    })
    await select()
    fireEvent.click(screen.getByRole('button', { name: 'Verify stopped state' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(/Current snapshot is not stopped/)
    expect(window.confirm).not.toHaveBeenCalled()
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[3] === 'PUT')).toBe(false)
  })
  it('shows accurate state and unavailable estimator without fake results or writes on reconnect', async () => {
    await select()
    expect(screen.getByText(/Adaptation baseline identity: llama.cpp\/pinned/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Estimate recommendations/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Refresh / reconnect query' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'control'))
    expect(vi.mocked(modeldockApi).mock.calls.every(c => c[2] === undefined)).toBe(true)
  })
  it('keeps daily controlled status and stop available when optional N1 evidence is disabled', async () => {
    vi.mocked(modeldockApi).mockImplementation(async (_name, path) => {
      if (path === 'control') return control
      throw new Error('n1_not_enabled')
    })
    render(<ModelDock />)
    fireEvent.change(screen.getByLabelText('Controlled instance'), { target: { value: 'router' } })
    expect(await screen.findByText(/Capability unavailable: Error: n1_not_enabled/)).toBeInTheDocument()
    expect(screen.getByText(/Adaptation baseline identity: llama.cpp\/pinned/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop owned engine' })).toBeEnabled()
    expect(screen.getByRole('button', { name: /Estimate recommendations/ })).toBeDisabled()
    expect(vi.mocked(modeldockApi).mock.calls.every(c => c[2] === undefined)).toBe(true)
  })
  it('requires confirmation then uses exact engine envelope, never auto-publishes draft', async () => {
    await select()
    fireEvent.change(screen.getByLabelText('Engine'), { target: { value: 'strata' } })
    fireEvent.change(screen.getByLabelText('Logical model'), { target: { value: 'synthetic' } })
    vi.mocked(window.confirm).mockReturnValueOnce(false)
    fireEvent.click(screen.getByRole('button', { name: 'Confirm engine / load configuration' }))
    await waitFor(() => expect(window.confirm).toHaveBeenCalledOnce())
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[1] === 'operations')).toBe(false)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Confirm engine / load configuration' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Confirm engine / load configuration' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'operations', expect.objectContaining({ boot_id: 'boot', expected_revision: 7, engine: 'strata', model: 'synthetic', patch: { context: 4096 }, idempotency_key: expect.any(String) })))
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[1].endsWith('/publish'))).toBe(false)
  })
  it('restores original config only through explicit protected route, and queries saved evidence', async () => {
    await select()
    fireEvent.click(screen.getByRole('button', { name: 'Restore original config only' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'evaluation-runs/run-one/restore', expect.objectContaining({ boot_id: 'boot', expected_revision: 7 })))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Exact saved record' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Exact saved record' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'recipes/draft-one/versions/1'))
    expect(vi.mocked(modeldockApi).mock.calls.some(c => c[1] === 'operations' || c[1] === 'service-uses')).toBe(false)
  })
})
