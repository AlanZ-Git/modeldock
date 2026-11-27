import { useCallback, useEffect, useRef, useState } from 'react'
import { useInstances } from '@/contexts/InstancesContext'
import { managerSystemApi, modeldockApi } from '@/lib/api'
import LoadProfiles from '@/components/LoadProfiles'
import { Button } from '@/components/ui/button'

type ObservedEngine = { source: string; status: string; reason: string; build?: string; commit?: string; baseline_match: string; observed_at?: string }
type Control = { boot_id: string; revision: number; state: string; running: boolean; engine: string; engine_identity: string; observed_engine?: ObservedEngine; admission: string; models: string[]; target_model?: string; actual_model?: string; active_operation?: string; ready_probe: string; recovery_required: boolean; engine_capabilities: Record<string, boolean>; configured_parameters: Record<string, Record<string, unknown>> }
type Run = { run_id: string; state: string; cleanup_state: string; kind: string; frozen_at?: number }
type Recipe = { recipe_id: string; version: number; publication_state: string; recipe_digest: string; recipe: { description: string; engine_identity: string; conclusion_level: string } }
type Estimate = { name: string; runtime: string; fit_level: string; estimated_tps: number | null; memory_required_gb: number | null; memory_available_gb: number | null }
type View = Run & { events?: { event_type: string; payload: { models?: Estimate[] } }[] }
const key = () => crypto.randomUUID()

export default function ModelDock() {
  const { instances } = useInstances()
  const [name, setName] = useState('')
  const [control, setControl] = useState<Control | null>(null)
  const [engine, setEngine] = useState('llama_cpp')
  const [model, setModel] = useState('')
  const [patch, setPatch] = useState('{"context":4096}')
  const [runs, setRuns] = useState<Run[]>([])
  const [recipes, setRecipes] = useState<Recipe[]>([])
  const [detail, setDetail] = useState<unknown>(null)
  const [fit, setFit] = useState<{ available: boolean; reason: string } | null>(null)
  const [estimates, setEstimates] = useState<Estimate[]>([])
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [system, setSystem] = useState<Awaited<ReturnType<typeof managerSystemApi.get>> | null>(null)
  const [shuttingDown, setShuttingDown] = useState(false)
  const busy = useRef(false)
  const selection = useRef(name)
  selection.current = name
  const refresh = useCallback(async () => {
    if (!name) return
    try {
      const c = await modeldockApi<Control>(name, 'control')
      if (selection.current !== name) return
      setControl(c)
      const [r, p, f] = await Promise.allSettled([
        modeldockApi<{ runs: Run[] }>(name, 'evaluation-runs'),
        modeldockApi<{ recipes: Recipe[] }>(name, 'recipes'),
        modeldockApi<{ available: boolean; reason: string }>(name, 'llmfit'),
      ])
      if (selection.current !== name) return
      setRuns(r.status === 'fulfilled' ? r.value.runs ?? [] : [])
      setRecipes(p.status === 'fulfilled' ? p.value.recipes ?? [] : [])
      setFit(f.status === 'fulfilled' ? f.value : { available: false, reason: `Capability unavailable: ${String(f.reason)}` })
      const unavailable = [r, p, f].filter(result => result.status === 'rejected')
      setError(unavailable.length ? 'Some tuning evidence or estimator capabilities are unavailable. Controlled engine status remains visible; no operation was replayed.' : '')
    } catch (e) { if (selection.current === name) { setControl(null); setError(String(e)) } }
  }, [name])
  useEffect(() => { setControl(null); setDetail(null); setEstimates([]); setError(''); void refresh() }, [refresh])
  useEffect(() => { const t = window.setInterval(() => { if (!document.hidden && !busy.current) void refresh() }, 3000); return () => window.clearInterval(t) }, [refresh])
  const act = async (action: string) => {
    if (!control || busy.current) return
    busy.current = true; setPending(true); setError('')
    const envelope = { boot_id: control.boot_id, expected_revision: control.revision, idempotency_key: key() }
    let failure = ''
    try {
      if (action === 'recover') {
        const latest = await modeldockApi<Control>(name, 'control')
        setControl(latest)
        if (latest.running || latest.active_operation) throw new Error('Current snapshot is not stopped; independently inspect owned processes, port and state before recovery.')
        if (!window.confirm(`Current state: ${latest.state}, revision ${latest.revision}. Have you independently verified owned process-tree exit, configured port release and instance state? Only an administrator may confirm verified_stopped. The server rechecks and unknown release remains fenced. This never resumes, starts or loads. Resource-policy uses its own GET identity.`)) return
        setDetail(await modeldockApi(name, 'control', { boot_id: latest.boot_id, expected_revision: latest.revision, verified_stopped: true }, 'PUT'))
      } else if (action === 'probe') {
        const latest = await modeldockApi<Control>(name, 'control?probe_engine=true')
        setControl(latest)
      } else if (action === 'llmfit') {
        const view = await modeldockApi<View>(name, 'llmfit', envelope)
        setDetail(view); setEstimates(view.events?.find(e => e.event_type === 'llmfit_recommendation')?.payload.models ?? [])
      } else {
        if (action === 'apply' && !window.confirm(`Apply ${engine} to ${model}? Closes old admission, stops its owned tree, persists, then loads the selected configuration. This is not an automatic tuning recommendation apply.`)) return
        const body = { ...envelope, action, ...(action === 'apply' ? { model, engine, patch: JSON.parse(patch) as unknown } : {}) }
        setDetail(await modeldockApi(name, 'operations', body))
      }
    } catch (e) { failure = `Result failed or unknown: ${String(e)}. Not replayed. Refresh/query status before another action.` }
    finally { await refresh(); if (failure) setError(failure); busy.current = false; setPending(false) }
  }
  const inspect = async (run: Run, cancel = false) => {
    if (busy.current || !control) return
    busy.current = true; setPending(true)
    try { setDetail(await modeldockApi(name, `${run.kind === 'evaluation' ? 'evaluation-runs' : 'service-uses'}/${encodeURIComponent(run.run_id)}${cancel ? '/cancel' : ''}`, cancel ? { boot_id: control.boot_id, expected_revision: control.revision, idempotency_key: key() } : undefined)) }
    catch (e) { setError(String(e)) }
    finally { await refresh(); busy.current = false; setPending(false) }
  }
  const restore = async (run: Run) => {
    if (busy.current || !control || !window.confirm('Restore the original configuration saved by this evaluation? Requires stopped state. Does not resume the owner, start an engine or load any model.')) return
    busy.current = true; setPending(true); setError('')
    try { setDetail(await modeldockApi(name, `evaluation-runs/${encodeURIComponent(run.run_id)}/restore`, { boot_id: control.boot_id, expected_revision: control.revision, idempotency_key: key() })) }
    catch (e) { setError(`Restore failed or unknown; query status, do not replay: ${String(e)}`) }
    finally { await refresh(); busy.current = false; setPending(false) }
  }
  const recipeAction = async (r: Recipe, action: 'read' | 'publish' | 'use') => {
    if (busy.current || !control) return
    if (action !== 'read' && !window.confirm(action === 'publish' ? `Publish exact recipe ${r.recipe_id}/${r.version}? Quality conclusion remains ${r.recipe.conclusion_level}; synthetic evidence is NOT business validation. Publication does not load.` : `Apply published recipe ${r.recipe_id}/${r.version}? This explicitly stops the old owned engine and loads the saved configuration.`)) return
    busy.current = true; setPending(true); setError('')
    const path = `recipes/${encodeURIComponent(r.recipe_id)}/versions/${r.version}`
    try {
      if (action === 'read') setDetail(await modeldockApi(name, path))
      else if (action === 'publish') setDetail(await modeldockApi(name, `${path}/publish`, { expected_version: r.version, conclusion_level: r.recipe.conclusion_level }))
      else setDetail(await modeldockApi(name, 'service-uses', { boot_id: control.boot_id, expected_revision: control.revision, idempotency_key: key(), recipe_id: r.recipe_id, version: r.version }))
    } catch (e) { setError(`Result failed or unknown; query evidence before another action: ${String(e)}`) }
    finally { await refresh(); busy.current = false; setPending(false) }
  }
  return <section aria-label="ModelDock engines and recommendations" className="mb-8 space-y-4 rounded-lg border p-4">
    <h2 className="text-xl font-semibold">ModelDock · Controlled engines</h2>
    <p className="text-sm text-muted-foreground">One local owner, one large-model lane. Available files ≠ verified configurations ≠ loaded models. Windows uses its own locally installed engines; no Linux service is required.</p>
    <div className="space-y-2 rounded border p-2" aria-label="Manager lifecycle and GPU selection">
      <Button variant="outline" onClick={() => { void managerSystemApi.get().then(setSystem).catch(e => setError(String(e))) }}>Query public GPU selection / manager exit</Button>
      {system && <><p className="text-sm">{system.configuration_changes}</p><pre className="whitespace-pre-wrap break-all text-xs">{JSON.stringify(system.gpu_selection, null, 2)}</pre><p className="text-xs">Configured UUID selection affects actual child CUDA visibility and stage sampling. Resolved public nvidia-smi identity is not running-process attestation; unresolved stays unknown.</p>{system.shutdown_available && <Button variant="outline" disabled={shuttingDown} onClick={() => { if (!window.confirm('Exit this manager normally and release only its owned engine trees? Edit the fixed software config, then relaunch to apply non-PIN changes. No automatic restart.')) return; setShuttingDown(true); void managerSystemApi.shutdown().then(() => setDetail({ state: 'Manager exit requested. Relaunch the fixed local launcher after editing config.' })).catch(e => { setError(String(e)); setShuttingDown(false) }) }}>Exit manager normally</Button>}</>}
    </div>
    <label>Controlled instance <select aria-label="Controlled instance" className="ml-2 rounded border bg-background p-2" value={name} disabled={pending} onChange={e => setName(e.target.value)}><option value="">Select instance</option>{instances.map(i => <option key={i.name}>{i.name}</option>)}</select></label>
    <Button variant="outline" disabled={pending || !name} onClick={() => void refresh()}>Refresh / reconnect query</Button>
    {error && <p role="alert" className="break-words text-destructive">{error}</p>}
    {control && <>
      <dl className="grid gap-2 text-sm sm:grid-cols-2"><div>Engine: <strong>{control.engine}</strong></div><div>State: <strong>{control.state}</strong> · running {String(control.running)}</div><div className="break-all">Adaptation baseline identity: {control.engine_identity}</div><div>Admission: {control.admission} · revision {control.revision}</div><div>Actual model: {control.actual_model || 'none / unverified'}</div><div>Operation: {control.active_operation || 'none'}</div></dl>
      <div className="space-y-1 rounded border p-3 text-sm" aria-label="Configured executable observation">
        <p>Configured executable observation: <strong>{control.observed_engine?.status ?? 'unknown'}</strong> · source {control.observed_engine?.source ?? 'configured-executable'} · baseline match {control.observed_engine?.baseline_match ?? 'unknown'}</p>
        <p className="break-all">{control.observed_engine?.build ?? 'Build unknown'} · reported commit {control.observed_engine?.commit ?? 'unknown'} · {control.observed_engine?.reason ?? 'not_probed'}{control.observed_engine?.observed_at && ` · ${control.observed_engine.observed_at}`}</p>
        <p>This is not running-process attestation. Runtime libraries, driver and GPU identity are not established by this report. Baseline/recipe identities are unchanged. Refresh alone never probes or runs inference.</p>
        <p>Recommended reference: llama.cpp b12359 / CUDA13.5, not a version allowlist. A different build/runtime or unknown version is advisory only: compatibility is unverified, but version differences do not block start or inference and require no extra override confirmation. Actual interface, resource and ownership checks still apply.</p>
        <Button variant="outline" disabled={pending || control.running || !!control.active_operation} onClick={() => void act('probe')}>Probe configured executable version</Button>
      </div>
      {control.recovery_required && <p role="note" className="text-sm">Recovery required: GET a current control snapshot, independently verify owned process-tree exit, port release and state, then administrator-confirm verified_stopped using that GET's boot_id/revision. Unknown stays fenced; no automatic unlock. Owner resource-policy requires its own GET identity, not instance control identity.</p>}
      <p className="text-xs break-all">Exact ready probe: {control.ready_probe}. Capabilities: {Object.entries(control.engine_capabilities ?? {}).filter(([,v]) => v).map(([k]) => k).join(', ')}</p>
      <div className="flex flex-wrap gap-2"><Button disabled={pending} onClick={() => void act('stop')}>Stop owned engine</Button><Button variant="outline" disabled={pending || control.running} onClick={() => void act('recover')}>Verify stopped state</Button></div>
      <fieldset disabled={pending || !!control.active_operation || control.recovery_required || control.admission !== 'allowed'} className="space-y-2 rounded border p-3">
        <legend>User-confirmed configuration apply</legend>
        <label>Engine <select aria-label="Engine" value={engine} onChange={e => setEngine(e.target.value)} className="rounded border bg-background p-2"><option value="llama_cpp">llama.cpp (reference b12359, other versions allowed)</option><option value="strata">Strata v0.2.16 (administrator pin required)</option></select></label>
        <label className="ml-2">Model <select aria-label="Logical model" value={model} onChange={e => setModel(e.target.value)} className="rounded border bg-background p-2"><option value="">Select approved model</option>{control.models.map(id => <option key={id}>{id}</option>)}</select></label>
        <label className="block">Typed deployment patch (no shell, paths or raw arguments)<textarea aria-label="Deployment patch" value={patch} onChange={e => setPatch(e.target.value)} rows={3} className="block w-full rounded border bg-background p-2 font-mono text-sm" /></label>
        <Button disabled={!model} onClick={() => void act('apply')}>Confirm engine / load configuration</Button>
      </fieldset>
      <LoadProfiles key={name} name={name} control={control} refreshControl={refresh} />
      <h3 className="font-medium">Bounded tuning · external Agent evidence</h3>
      <p className="text-sm">Measurements and external Agent decisions use the protected evaluator client. Native Strata rules are deterministic, not AI decisions. Recommendations default to DRAFT; no automatic publication or daily apply. Synthetic quality is not business validation.</p>
      <div className="max-h-64 overflow-auto"><table className="w-full min-w-[650px] text-left text-sm"><thead className="sticky top-0 bg-card"><tr>{['Run','Kind','Execution','Cleanup','Actions'].map(h => <th className="p-2" key={h}>{h}</th>)}</tr></thead><tbody>{runs.map(r => <tr className="border-t" key={r.run_id}><td className="p-2">{r.run_id}</td><td>{r.kind}</td><td>{r.state}</td><td>{r.cleanup_state}</td><td><Button variant="outline" disabled={pending} onClick={() => void inspect(r)}>Evidence</Button><Button variant="outline" disabled={pending} onClick={() => void inspect(r,true)}>Cancel / release</Button>{r.kind === 'evaluation' && <Button variant="outline" disabled={pending || control.running || !r.frozen_at} onClick={() => void restore(r)}>Restore original config only</Button>}</td></tr>)}</tbody></table></div>
      <div className="max-h-64 overflow-auto"><table className="w-full min-w-[750px] text-left text-sm"><thead className="sticky top-0 bg-card"><tr>{['Recipe','Description','Engine identity','Publication','Quality / evidence'].map(h => <th className="p-2" key={h}>{h}</th>)}</tr></thead><tbody>{recipes.map(r => <tr className="border-t" key={`${r.recipe_id}/${r.version}`}><td className="p-2">{r.recipe_id} / {r.version}</td><td>{r.recipe.description}</td><td className="break-all">{r.recipe.engine_identity}</td><td>{r.publication_state}</td><td>{r.recipe.conclusion_level}<details><summary>Exact record digest</summary>{r.recipe_digest}</details><Button variant="outline" disabled={pending} onClick={() => void recipeAction(r,'read')}>Exact saved record</Button>{r.publication_state === 'draft' && <Button variant="outline" disabled={pending} onClick={() => void recipeAction(r,'publish')}>Confirm publication</Button>}{r.publication_state === 'published' && <Button variant="outline" disabled={pending || control.recovery_required || control.admission !== 'allowed'} onClick={() => void recipeAction(r,'use')}>Confirm saved recipe apply</Button>}</td></tr>)}</tbody></table></div>
      <h3 className="font-medium">llmfit 1.1.20 · recommendations only</h3>
      <p className="text-sm">{fit?.available ? 'Pinned executable available; requires stopped instance and owner permission.' : fit?.reason || 'Capability unknown'}. Estimates are not measured performance, verified availability, or Strata compatibility. No pull/download/start/run authority.</p>
      <Button disabled={pending || !fit?.available || control.running || control.recovery_required || control.admission !== 'allowed'} onClick={() => void act('llmfit')}>Estimate recommendations (max 5 / 15 seconds)</Button>
      {estimates.length > 0 && <div className="overflow-auto"><table className="w-full min-w-[650px] text-left text-sm"><thead className="sticky top-0 bg-card"><tr>{['Model','Runtime','Fit','Estimated tok/s','Required GB','Available GB'].map(h => <th key={h} className="p-2">{h}</th>)}</tr></thead><tbody>{estimates.map(m => <tr key={m.name} className="border-t"><td className="p-2">{m.name}</td><td>{m.runtime}</td><td>{m.fit_level}</td><td>{m.estimated_tps ?? 'UNKNOWN'}</td><td>{m.memory_required_gb ?? 'UNKNOWN'}</td><td>{m.memory_available_gb ?? 'UNKNOWN'}</td></tr>)}</tbody></table></div>}
      {detail !== null && <details open><summary>Exact operation / persisted evidence readback</summary><pre className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded bg-muted p-3 text-xs">{JSON.stringify(detail,null,2)}</pre></details>}
    </>}
  </section>
}
