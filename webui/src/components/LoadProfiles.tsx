import { useCallback, useEffect, useState } from 'react'
import { loadProfileInference, modeldockApi } from '@/lib/api'
import { Button } from '@/components/ui/button'

type Settings = { engine: string; artifact_id: string; artifact_manifest_digest: string; parameters: Record<string, unknown> }
type Profile = { profile_id: string; name: string; instance: string; version: number; versions: (Settings & { version: number; saved_at: string })[] }
type Artifact = { artifact_id: string; manifest_digest: string; relative_main: string }
type Candidate = { candidate_id: string; name: string; file_state: string; reason?: string }
type Scan = { scan_id: string; candidates: Candidate[]; partial: boolean; continuation?: string; next?: number; root_id: string }
type Control = { boot_id: string; revision: number; admission: string; recovery_required: boolean }
type Use = { run_id: string; use_id?: string; model?: string; ready_token?: string; state: string; cleanup_state: string; frozen_at?: number }
const uuid = () => crypto.randomUUID()

export default function LoadProfiles({ name, control, refreshControl }: { name: string; control: Control; refreshControl: () => Promise<void> }) {
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [artifacts, setArtifacts] = useState<Artifact[]>([])
  const [roots, setRoots] = useState<string[]>([])
  const [root, setRoot] = useState('')
  const [filename, setFilename] = useState('')
  const [scan, setScan] = useState<Scan | null>(null)
  const [title, setTitle] = useState('')
  const [engine, setEngine] = useState('')
  const [artifact, setArtifact] = useState('')
  const [parameters, setParameters] = useState('{"context":4096}')
  const [editing, setEditing] = useState<Profile | null>(null)
  const [restoreVersion, setRestoreVersion] = useState(1)
  const [deleting, setDeleting] = useState<Profile | null>(null)
  const [pin, setPin] = useState('')
  const [use, setUse] = useState<Use | null>(null)
  const [reconnectID, setReconnectID] = useState('')
  const [prompt, setPrompt] = useState('')
  const [generation, setGeneration] = useState('{"max_tokens":256,"temperature":0.2}')
  const [detail, setDetail] = useState<unknown>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const refresh = useCallback(async () => {
    const [p, a, r] = await Promise.all([
      modeldockApi<{ profiles: Profile[] }>(name, 'load-profiles'),
      modeldockApi<{ artifacts: Artifact[] }>(name, 'inventory/artifacts'),
      modeldockApi<{ roots: string[] }>(name, 'inventory'),
    ])
    setProfiles(p.profiles ?? []); setArtifacts(a.artifacts ?? []); setRoots(r.roots ?? [])
  }, [name])
  useEffect(() => { void refresh().catch(e => setError(String(e))) }, [refresh])
  const envelope = async () => {
    const c = await modeldockApi<Control>(name, 'control')
    return { boot_id: c.boot_id, expected_revision: c.revision, idempotency_key: uuid() }
  }
  const act = async (fn: () => Promise<void>) => {
    if (pending) return
    setPending(true); setError('')
    try { await fn() } catch (e) { setError(`Failed or unknown; query before retrying: ${String(e)}`) }
    finally { try { await refresh(); await refreshControl() } catch { /* Original failure remains visible. */ } setPending(false) }
  }
  const inspectUse = useCallback(async () => {
    if (!use) return
    const next = await modeldockApi<Use>(name, `service-uses/${encodeURIComponent(use.run_id)}`)
    setUse(next); setDetail(next)
  }, [name, use])
  useEffect(() => {
    if (!use || use.frozen_at || pending) return
    const timer = window.setInterval(() => { void inspectUse().catch(e => setError(String(e))) }, 2000)
    return () => window.clearInterval(timer)
  }, [use, inspectUse, pending])
  const settings = (): Settings => {
    const a = artifacts.find(a => a.artifact_id === artifact)
    if (!a) throw new Error('Select an inventoried artifact')
    return { engine, artifact_id: a.artifact_id, artifact_manifest_digest: a.manifest_digest, parameters: JSON.parse(parameters) as Record<string, unknown> }
  }
  const edit = (p: Profile) => {
    const v = p.versions[p.versions.length - 1]!
    setEditing(p); setTitle(p.name); setEngine(v.engine); setArtifact(v.artifact_id); setParameters(JSON.stringify(v.parameters, null, 2)); setRestoreVersion(1); setDetail(p)
  }
  return <section aria-label="Named load configurations" className="space-y-3 rounded border p-3">
    <h3 className="text-lg font-semibold">具名加载配置 · Named load profiles</h3>
    <p className="text-sm">Only model, explicit engine and typed loading parameters are saved. Names are globally unique across this manager’s instances and engines (no engine prefix required). A saved profile cannot change engines; create a new profile instead. No test prompt, generation contract, publication or business-evidence gate. Files under data_dir/load-profiles are authoritative; deleting one never deletes models/history or stops an accepted use.</p>
    <p className="text-sm"><a className="underline" href="/api/guide" target="_blank" rel="noreferrer">API topic directory</a> · <a className="underline" href={engine ? `/api/engines/${engine}/parameters` : '/api'} target="_blank" rel="noreferrer">Engine parameter definitions (meaning, defaults, null / zero)</a>. Natural-language goals are interpreted only by the calling Agent; server requests remain typed.</p>
    {error && <p role="alert" className="text-destructive">{error}</p>}
    <Button variant="outline" disabled={pending} onClick={() => void act(refresh)}>Refresh profiles / inventory</Button>
    <fieldset disabled={pending} className="space-y-2 rounded border p-2"><legend>1 · Discover approved local models</legend>
      <label>Approved root <select aria-label="Approved model root" value={root} onChange={e => setRoot(e.target.value)}><option value="">Select root</option>{roots.map(r => <option key={r}>{r}</option>)}</select></label>
      <label className="block">Exact relative filename (optional) <input aria-label="Discovery filename" value={filename} onChange={e => setFilename(e.target.value)} className="rounded border bg-background p-1" /></label>
      <Button disabled={!root} onClick={() => void act(async () => { setScan(await modeldockApi<Scan>(name, 'inventory/scans', { root_id: root, filename })) })}>Discover local files</Button>
      {scan?.next !== undefined && scan.next !== null && <Button variant="outline" onClick={() => void act(async () => { setScan(await modeldockApi<Scan>(name, `inventory/scans/${scan.scan_id}?offset=${scan.next}`)) })}>Next discovery page</Button>}
      {scan?.partial && scan.continuation && <p>Partial scan; only listed candidates are known. <Button variant="outline" onClick={() => void act(async () => { setScan(await modeldockApi<Scan>(name, 'inventory/scans', { root_id: scan.root_id, filename, scan_id: scan.scan_id, continuation: scan.continuation })) })}>Continue discovery</Button></p>}
      {scan?.candidates.map(c => <div key={c.candidate_id}>{c.name} · {c.file_state} {c.reason}<Button variant="outline" onClick={() => void act(async () => { const a = await modeldockApi<Artifact & { manifest_digest: string }>(name, 'inventory/verify', { ...await envelope(), scan_id: scan.scan_id, candidate_id: c.candidate_id }); setArtifact(a.artifact_id); setDetail(a) })}>Verify {c.name}</Button></div>)}
    </fieldset>
    <fieldset disabled={pending} className="space-y-2 rounded border p-2"><legend>2 · {editing ? `Update ${editing.name} / v${editing.version}` : 'Save reusable load configuration'}</legend>
      <label className="block">Unique name <input aria-label="Load profile name" maxLength={128} value={title} onChange={e => setTitle(e.target.value)} className="rounded border bg-background p-1" /></label>
      <label className="block">Artifact <select aria-label="Load profile artifact" value={artifact} onChange={e => setArtifact(e.target.value)}><option value="">Select verified artifact</option>{artifacts.map(a => <option value={a.artifact_id} key={a.artifact_id}>{a.relative_main} · {a.artifact_id.slice(0, 12)}</option>)}</select></label>
      <label className="block">Explicit engine <select aria-label="Load profile engine" disabled={!!editing} value={engine} onChange={e => { setEngine(e.target.value); setParameters('{"context":4096}') }}><option value="">Select an explicit engine</option><option value="llama_cpp">llama.cpp</option><option value="strata">Strata</option></select></label>
      <p className="text-xs">{engine === 'strata' ? 'Strata: context / pool_workers / kv_resident (32768,49152,65536) / prefill / kv_grow only; administrator native model/executable pins still apply.' : 'llama.cpp typed loading fields only (e.g. context, gpu_layers, batch, ubatch, threads). No Strata knobs.'} Unsupported cross-engine fields are rejected, never silently dropped.</p>
      <label className="block">Typed load parameters <textarea aria-label="Load profile parameters" value={parameters} onChange={e => setParameters(e.target.value)} rows={3} className="block w-full rounded border bg-background p-2 font-mono text-sm" /></label>
      <Button disabled={!title.trim() || !artifact || !engine} onClick={() => void act(async () => { const p = await modeldockApi<Profile>(name, editing ? `load-profiles/${editing.profile_id}` : 'load-profiles', { name: title, ...settings(), ...(editing ? { expected_version: editing.version } : {}) }, editing ? 'PUT' : 'POST'); edit(p) })}>{editing ? 'Save new version' : 'Save named load profile'}</Button>
      {editing && <><Button variant="outline" onClick={() => { setEditing(null); setTitle('') }}>New profile instead</Button><label>Restore saved version <select aria-label="Restore load profile version" value={restoreVersion} onChange={e => setRestoreVersion(Number(e.target.value))}>{editing.versions.map(v => <option key={v.version} value={v.version}>{v.version} · {v.engine}</option>)}</select></label><Button variant="outline" onClick={() => void act(async () => { const p = await modeldockApi<Profile>(name, `load-profiles/${editing.profile_id}/restore`, { expected_version: editing.version, restore_version: restoreVersion }); edit(p) })}>Restore as new saved version (no start)</Button></>}
    </fieldset>
    <div className="overflow-auto"><table className="w-full text-left text-sm"><thead><tr><th>Name / version</th><th>Engine / artifact</th><th>Actions</th></tr></thead><tbody>{profiles.map(p => <tr key={p.profile_id} className="border-t"><td>{p.name} / {p.version}</td><td>{p.versions[p.versions.length - 1]?.engine} · {p.versions[p.versions.length - 1]?.artifact_id.slice(0, 12)}</td><td>
      <Button variant="outline" disabled={pending} onClick={() => void act(async () => edit(await modeldockApi<Profile>(name, `load-profiles/${p.profile_id}`)))}>Read / edit exact profile</Button>
      <Button disabled={pending || control.recovery_required || control.admission !== 'allowed' || !!(use && !use.frozen_at)} onClick={() => void act(async () => { const accepted = await modeldockApi<Use>(name, `load-profiles/${p.profile_id}/use`, { ...await envelope(), version: p.version, idle_seconds: 60 }); setUse(accepted); setDetail(accepted) })}>Use {p.name}</Button>
      <Button variant="outline" disabled={pending} onClick={() => { setDeleting(p); setPin('') }}>Delete {p.name}</Button>
    </td></tr>)}</tbody></table></div>
    {deleting && <form aria-label="Delete load profile confirmation" onSubmit={e => { e.preventDefault(); if (!/^[0-9]{4}$/.test(pin)) return; const target = deleting; const localPin = pin; setPin(''); setDeleting(null); void act(async () => { await modeldockApi(name, `load-profiles/${target.profile_id}`, { admin_pin: localPin }, 'DELETE'); if (editing?.profile_id === target.profile_id) { setEditing(null); setTitle('') } setDetail({ deleted: target.profile_id }) }) }} className="space-y-2 rounded border p-3">
      <p>Delete only “{deleting.name}” ({deleting.profile_id})? Existing accepted use continues. Administrator sets a separate PIN in software config; it is not the API key.</p>
      <label>Four-digit administrator PIN <input aria-label="Administrator deletion PIN" type="password" inputMode="numeric" autoComplete="off" pattern="[0-9]{4}" minLength={4} maxLength={4} value={pin} onChange={e => setPin(e.target.value)} /></label>
      <Button type="submit" disabled={pending || !/^[0-9]{4}$/.test(pin)}>Confirm single-request delete</Button><Button type="button" variant="outline" onClick={() => { setDeleting(null); setPin('') }}>Cancel deletion</Button>
    </form>}
    <label className="block">Reconnect exact accepted use ID <input aria-label="Reconnect use ID" value={reconnectID} onChange={e => setReconnectID(e.target.value)} /></label>
    <Button variant="outline" disabled={pending || !/^[a-f0-9]{32}$/.test(reconnectID)} onClick={() => void act(async () => { const next = await modeldockApi<Use>(name, `service-uses/${reconnectID}`); setUse(next); setDetail(next) })}>Reconnect accepted use (read only)</Button>
    {use && <fieldset disabled={pending} className="space-y-2 rounded border p-2"><legend>3 · Accepted use / caller request / release</legend>
      <p className="break-all">Use {use.run_id} · {use.ready_token ? 'ready' : use.state} · cleanup {use.cleanup_state}. Absolute lease is bounded; idle expiry releases. Reconnect: query this exact use, never replay acceptance blindly.</p>
      <Button variant="outline" onClick={() => void act(inspectUse)}>Query accepted use</Button><Button variant="outline" disabled={!!use.frozen_at} onClick={() => void act(async () => { await modeldockApi(name, `service-uses/${use.run_id}/release`, await envelope()); await inspectUse() })}>Release accepted use</Button>
      <label className="block">Caller prompt (not saved in profile) <textarea aria-label="Caller prompt" value={prompt} onChange={e => setPrompt(e.target.value)} className="block w-full rounded border bg-background p-2" /></label>
      <label className="block">Per-request generation JSON <textarea aria-label="Caller generation" value={generation} onChange={e => setGeneration(e.target.value)} className="block w-full rounded border bg-background p-2 font-mono text-sm" /></label>
      <Button disabled={!use.ready_token || !!use.frozen_at || !prompt} onClick={() => void act(async () => { const params = JSON.parse(generation) as Record<string, unknown>; setDetail(await loadProfileInference(name, use.use_id!, use.ready_token!, { ...params, model: use.model, messages: [{ role: 'user', content: prompt }] })) })}>Send one caller request</Button>
      <p className="text-xs">Quick smoke only. Fresh load/inference samples and their missing counts are in use evidence. Boundary samples can miss peaks; no stable performance, full-context or quality guarantee. Missing memory is UNKNOWN, never a successful margin.</p>
    </fieldset>}
    {detail !== null && <details><summary>Exact load-profile / use readback</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(detail, null, 2)}</pre></details>}
  </section>
}
