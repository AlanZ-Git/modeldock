// Explicit synthetic actual-product browser test. No API mocks or real GPUs.
// PLAYWRIGHT_MODULE points to an isolated playwright-core install; Chrome stays local.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright-core');
const state = process.env.SYNTHETIC_STATE;
const out = process.env.SYNTHETIC_BROWSER_OUT;
if (!state || !out) throw new Error('SYNTHETIC_STATE and new SYNTHETIC_BROWSER_OUT required');
const manifest = JSON.parse(fs.readFileSync(path.join(state, 'acceptance.json')));
assert.equal(manifest.proof, 'SYNTHETIC/no GPU/no business quality');
const token = fs.readFileSync(manifest.credential_file, 'utf8');
const prepare = process.argv.includes('--prepare');
fs.mkdirSync(out, { recursive: false });
(async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROME || '/usr/bin/google-chrome', headless: true, args: ['--no-sandbox', '--disable-gpu'] });
  try {
    const context = await browser.newContext({ viewport: { width: 1440, height: 1100 } });
    await context.addInitScript(key => sessionStorage.setItem('llamactl_management_key', key), token);
    const page = await context.newPage();
    const errors = []; const deletes = [];
    page.on('pageerror', e => errors.push(e.message));
    page.on('request', r => { if (r.method() === 'DELETE' && r.url().includes('/load-profiles/')) deletes.push({ url: r.url(), valid: /^[0-9]{4}$/.test(JSON.parse(r.postData()).admin_pin) }); });
    const response = (method, suffix) => page.waitForResponse(r => r.request().method() === method && new URL(r.url()).pathname.endsWith(suffix));
    await page.goto(manifest.origin);
    await page.getByLabel('Controlled instance', { exact: true }).selectOption('router');
    const panel = page.getByRole('region', { name: 'Named load configurations', exact: true });
    await panel.waitFor();
    if (prepare) {
      await panel.getByLabel('Approved model root', { exact: true }).selectOption('synthetic');
      await panel.getByLabel('Discovery filename', { exact: true }).fill('SYNTHETIC.gguf');
      let pending = response('POST', '/inventory/scans');
      await panel.getByRole('button', { name: 'Discover local files', exact: true }).click(); assert.equal((await pending).status(), 200);
      pending = response('POST', '/inventory/verify');
      await panel.getByRole('button', { name: 'Verify SYNTHETIC.gguf', exact: true }).click(); assert.equal((await pending).status(), 200);
      for (const engine of ['llama_cpp', 'strata']) {
        await panel.getByLabel('Load profile name', { exact: true }).fill(`r4-browser-${engine}`);
        await panel.getByLabel('Load profile artifact', { exact: true }).selectOption(manifest.artifact_id);
        await panel.getByLabel('Load profile engine', { exact: true }).selectOption(engine);
        pending = response('POST', '/load-profiles');
        await panel.getByRole('button', { name: 'Save named load profile', exact: true }).click();
        const saved = await pending; assert.equal(saved.status(), 201);
        const p = await saved.json(); assert.equal(p.versions[0].engine, engine); assert.equal(p.versions[0].request_contract, undefined);
        await panel.getByRole('button', { name: 'New profile instead', exact: true }).click();
      }
      await page.screenshot({ path: path.join(out, 'saved-before-server-restart.png'), fullPage: true });
    } else {
      for (const engine of ['llama_cpp', 'strata']) {
        const title = `r4-browser-${engine}`;
        const row = panel.getByRole('row').filter({ hasText: `${title} / 1` });
        await row.waitFor();
        await row.getByRole('button', { name: 'Read / edit exact profile', exact: true }).click();
        await panel.getByLabel('Load profile parameters', { exact: true }).fill('{"context":8192}');
        let pending = response('PUT', '/load-profiles/' + (await page.evaluate(async () => { const r = await fetch('/api/v1/instances/router/load-profiles', { headers: { Authorization: 'Bearer ' + sessionStorage.getItem('llamactl_management_key') } }); return (await r.json()).profiles; })).find(p => p.name === title).profile_id);
        await panel.getByRole('button', { name: 'Save new version', exact: true }).click(); assert.equal((await pending).status(), 200);
        await panel.getByLabel('Restore load profile version', { exact: true }).selectOption('1');
        pending = page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/restore'));
        await panel.getByRole('button', { name: 'Restore as new saved version (no start)', exact: true }).click(); assert.equal((await pending).status(), 200);
        pending = page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/use'));
        await panel.getByRole('button', { name: `Use ${title}`, exact: true }).click(); const accepted = await pending; assert.equal(accepted.status(), 202);
        await panel.getByText(/· ready · cleanup/).waitFor({ timeout: 20000 });
        await panel.getByLabel('Caller prompt', { exact: true }).fill(`SYNTHETIC browser caller prompt ${engine}`);
        await panel.getByLabel('Caller generation', { exact: true }).fill('{"max_tokens":777,"temperature":0.7}');
        pending = response('POST', '/proxy/v1/chat/completions');
        await panel.getByRole('button', { name: 'Send one caller request', exact: true }).click(); assert.equal((await pending).status(), 200);
        pending = page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/release'));
        await panel.getByRole('button', { name: 'Release accepted use', exact: true }).click(); assert.equal((await pending).status(), 200);
        await panel.getByText(/cleanup released/).waitFor({ timeout: 20000 });
        const before = deletes.length;
        await panel.getByRole('button', { name: `Delete ${title}`, exact: true }).click();
        assert.equal(deletes.length, before, 'UI sent speculative DELETE');
        assert.equal(await panel.getByRole('button', { name: 'Confirm single-request delete', exact: true }).isDisabled(), true);
        await panel.getByLabel('Administrator deletion PIN', { exact: true }).fill('0042');
        pending = page.waitForResponse(r => r.request().method() === 'DELETE' && r.url().includes('/load-profiles/'));
        await panel.getByRole('button', { name: 'Confirm single-request delete', exact: true }).click(); const deleted = await pending; assert.equal(deleted.status(), 200);
        assert.equal(deletes.length, before + 1); assert.equal(deletes.at(-1).valid, true); assert.equal(new URL(deletes.at(-1).url).search, '');
        const id = (await deleted.json()).profile_id;
        const exact = await context.request.get(`${manifest.origin}/api/v1/instances/router/load-profiles/${id}`, { headers: { Authorization: `Bearer ${token}` } }); assert.equal(exact.status(), 404);
        await panel.getByRole('button', { name: `Use ${title}`, exact: true }).waitFor({ state: 'detached' });
      }
      await page.getByRole('button', { name: 'Query public GPU selection / manager exit', exact: true }).click();
      await page.getByText('Configured UUID selection affects actual child CUDA visibility and stage sampling.', { exact: false }).waitFor();
      await page.screenshot({ path: path.join(out, 'used-released-deleted.png'), fullPage: true });
    }
    assert.deepEqual(errors, []);
    if (process.argv.includes('--shutdown')) {
      await page.getByRole('button', { name: 'Query public GPU selection / manager exit', exact: true }).click();
      page.once('dialog', dialog => dialog.accept());
      const stopped = response('POST', '/manager/shutdown');
      await page.getByRole('button', { name: 'Exit manager normally', exact: true }).click();
      assert.equal((await stopped).status(), 202);
    }
    fs.writeFileSync(path.join(out, 'result.json'), JSON.stringify({ result: 'passed', phase: prepare ? 'prepare' : 'exercise-after-server-restart', engines: ['llama_cpp', 'strata'], actual_product_http_ui: true, no_api_mocks: true, delete_requests: deletes.length, browser_errors: errors, proof: manifest.proof }, null, 2));
    console.log('Actual product browser phase passed:', prepare ? 'prepare' : 'exercise-after-server-restart');
  } finally { await browser.close(); }
})().catch(e => { console.error(e.message); process.exitCode = 1; });
