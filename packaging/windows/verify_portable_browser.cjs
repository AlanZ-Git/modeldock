// Linux disposable Chrome check; no API mocks, no model loading.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE);
(async () => {
  const browser = await chromium.launch({ executablePath: '/usr/bin/google-chrome', headless: true,
    args: ['--no-sandbox', '--disable-gpu'] });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.goto(process.env.PORTABLE_URL);
    await page.getByLabel('Management API Key', { exact: false }).fill(process.env.PORTABLE_KEY);
    await page.getByRole('button', { name: 'Login', exact: true }).click();
    await page.getByLabel('Controlled instance', { exact: true }).selectOption('local');
    const panel = page.getByRole('region', { name: 'Named load configurations', exact: true });
    await panel.getByRole('button', { name: 'Use Portable saved profile', exact: true }).waitFor();
    // Inspect current public documentation through the actual served product.
    const statuses = await page.evaluate(async () => {
      const paths = ['/api', '/api/guide', '/api/engines/llama_cpp/parameters', '/api/guide/discovery-save.md'];
      return Promise.all(paths.map(async path => ({ path, status: (await fetch(path)).status })));
    });
    assert(statuses.every(x => x.status === 200));
    await page.getByRole('button', { name: 'Query public GPU selection / manager exit', exact: true }).click();
    page.once('dialog', d => d.accept());
    const shutdown = page.waitForResponse(r => r.url().endsWith('/api/v1/manager/shutdown') && r.request().method() === 'POST');
    await page.getByRole('button', { name: 'Exit manager normally', exact: true }).click();
    assert.equal((await shutdown).status(), 202);
    assert.deepEqual(errors, []);
    fs.writeFileSync(process.env.PORTABLE_BROWSER_OUT, JSON.stringify({ result: 'passed',
      normal_login: true, saved_profile_visible: true, docs: statuses, ui_shutdown: 202,
      page_errors: errors, proof: 'actual Linux product HTTP/Chrome, no API mock, no model/GPU' }, null, 2));
    console.log('Linux browser normal login/profile/docs/UI shutdown passed');
  } finally { await browser.close(); }
})().catch(e => { console.error(e.message); process.exitCode = 1; });
