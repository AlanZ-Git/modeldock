import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import LoadProfiles from '@/components/LoadProfiles'
import { modeldockApi } from '@/lib/api'

vi.mock('@/lib/api', () => ({ modeldockApi: vi.fn(), loadProfileInference: vi.fn() }))
const profile = { profile_id: 'a'.repeat(32), name: 'SYNTHETIC daily', instance: 'router', version: 1, versions: [{ version: 1, engine: 'strata', artifact_id: 'artifact-one', artifact_manifest_digest: 'digest', parameters: { context: 4096 }, saved_at: '2026-11-26' }] }
const control = { boot_id: 'boot', revision: 1, admission: 'allowed', recovery_required: false }
beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(modeldockApi).mockImplementation(async (_name, path, _body, method) => {
    if (method === 'DELETE') return { deleted: true }
    if (path === 'load-profiles') return { profiles: [profile] }
    if (path === 'inventory/artifacts') return { artifacts: [{ artifact_id: 'artifact-one', manifest_digest: 'digest', relative_main: 'SYNTHETIC.gguf' }] }
    if (path === 'inventory') return { roots: ['fixture'] }
    if (path === 'control') return control
    return profile
  })
})
const show = () => render(<LoadProfiles name="router" control={control} refreshControl={async () => {}} />)
describe('named load profile UI', () => {
  it('collects a local four-ASCII-digit PIN before its ONLY DELETE', async () => {
    show(); await screen.findByText('SYNTHETIC daily / 1')
    fireEvent.click(screen.getByRole('button', { name: 'Delete SYNTHETIC daily' }))
    const deletes = () => vi.mocked(modeldockApi).mock.calls.filter(c => c[3] === 'DELETE')
    expect(deletes()).toHaveLength(0)
    const confirm = screen.getByRole('button', { name: 'Confirm single-request delete' })
    const pin = screen.getByLabelText('Administrator deletion PIN')
    expect(confirm).toBeDisabled()
    fireEvent.change(pin, { target: { value: '４２４２' } }); expect(confirm).toBeDisabled()
    fireEvent.change(pin, { target: { value: '004' } }); expect(confirm).toBeDisabled()
    fireEvent.change(pin, { target: { value: '0042' } }); expect(confirm).toBeEnabled()
    expect(deletes()).toHaveLength(0)
    fireEvent.click(confirm)
    await waitFor(() => expect(deletes()).toHaveLength(1))
    expect(deletes()[0]).toEqual(['router', `load-profiles/${profile.profile_id}`, { admin_pin: '0042' }, 'DELETE'])
    expect(screen.queryByLabelText('Administrator deletion PIN')).not.toBeInTheDocument()
  })
  it('cancel never preauthorizes or sends a speculative DELETE', async () => {
    show(); await screen.findByText('SYNTHETIC daily / 1')
    fireEvent.click(screen.getByRole('button', { name: 'Delete SYNTHETIC daily' }))
    fireEvent.change(screen.getByLabelText('Administrator deletion PIN'), { target: { value: '0042' } })
    fireEvent.click(screen.getByRole('button', { name: 'Cancel deletion' }))
    expect(vi.mocked(modeldockApi).mock.calls.filter(c => c[3] === 'DELETE')).toHaveLength(0)
  })
  it('keeps a saved engine bound while updating and links per-engine/topic documentation', async () => {
    show(); await screen.findByText('SYNTHETIC daily / 1')
    expect(screen.getByRole('link', { name: 'API topic directory' })).toHaveAttribute('href', '/api/guide')
    fireEvent.click(screen.getByRole('button', { name: 'Read / edit exact profile' }))
    await waitFor(() => expect(screen.getByLabelText('Load profile engine')).toHaveValue('strata'))
    expect(screen.getByLabelText('Load profile engine')).toBeDisabled()
    expect(screen.getByRole('link', { name: /Engine parameter definitions/ })).toHaveAttribute('href', '/api/engines/strata/parameters')
    fireEvent.change(screen.getByLabelText('Load profile parameters'), { target: { value: '{"context":8192}' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save new version' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', `load-profiles/${profile.profile_id}`, { name: profile.name, engine: 'strata', artifact_id: 'artifact-one', artifact_manifest_digest: 'digest', parameters: { context: 8192 }, expected_version: 1 }, 'PUT'))
    fireEvent.click(screen.getByRole('button', { name: 'New profile instead' }))
    expect(screen.getByLabelText('Load profile engine')).toBeEnabled()
  })
  it('requires explicit engine choice, resets cross-engine knobs and saves no caller contract', async () => {
    vi.mocked(modeldockApi).mockImplementation(async (_name, path, body) => {
      if (path === 'load-profiles' && body) return profile
      if (path === 'load-profiles') return { profiles: [] }
      if (path === 'inventory/artifacts') return { artifacts: [{ artifact_id: 'artifact-one', manifest_digest: 'digest', relative_main: 'SYNTHETIC.gguf' }] }
      return { roots: ['fixture'] }
    })
    show(); await screen.findByText(/SYNTHETIC.gguf/)
    fireEvent.change(screen.getByLabelText('Load profile name'), { target: { value: 'SYNTHETIC daily' } })
    fireEvent.change(screen.getByLabelText('Load profile artifact'), { target: { value: 'artifact-one' } })
    expect(screen.getByRole('button', { name: 'Save named load profile' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Load profile parameters'), { target: { value: '{"gpu_layers":99}' } })
    fireEvent.change(screen.getByLabelText('Load profile engine'), { target: { value: 'strata' } })
    expect(screen.getByLabelText('Load profile parameters')).toHaveValue('{"context":4096}')
    fireEvent.click(screen.getByRole('button', { name: 'Save named load profile' }))
    await waitFor(() => expect(modeldockApi).toHaveBeenCalledWith('router', 'load-profiles', { name: 'SYNTHETIC daily', engine: 'strata', artifact_id: 'artifact-one', artifact_manifest_digest: 'digest', parameters: { context: 4096 } }, 'POST'))
  })
})
