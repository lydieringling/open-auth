import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { createRequire } from 'node:module';
import { gzipSync } from 'node:zlib';
import { chromium } from 'playwright';

const require = createRequire(import.meta.url);
const fixture = JSON.parse(readFileSync(0, 'utf8'));
const reviewOnly = process.env.OPEN_AUTH_P09_REVIEW === '1';
const baseline = process.env.OPEN_AUTH_P09_BASELINE === '1';
const mixed = process.env.OPEN_AUTH_P09_MIXED;
const evidence = process.env.OPEN_AUTH_P04_EVIDENCE;
const budget = process.env.OPEN_AUTH_P09_BUDGET;
const browser = await chromium.launch({ executablePath: process.env.OPEN_AUTH_P04_CHROMIUM || undefined });
const results = [];
const violations = [];
const browserErrors = [];
const storage = new Map();
const workspace = {
  member: '/account',
  cross: '/account/applications',
  manager: `/orgs/${fixture.department}`,
  multi: '/orgs',
  system: '/system',
};

function measure(page) {
  const scripts = new Map();
  const fonts = new Map();
  const api = [];
  function response(result) {
    const { pathname } = new URL(result.url());
    const type = result.request().resourceType();
    if (type === 'script' && result.ok()) scripts.set(pathname, result.body().then((body) => gzipSync(body).length));
    if (type === 'font') fonts.set(result.url(), result.body().then((body) => body.length));
    if (pathname.startsWith('/v1/')) api.push(pathname);
  }
  page.on('response', response);
  return async () => {
    page.off('response', response);
    const sumBytes = async (files) => (await Promise.all(files.values())).reduce((sum, length) => sum + length, 0);
    return { jsGzipBytes: await sumBytes(scripts), fontBytes: await sumBytes(fonts), fonts: [...fonts.keys()], api };
  };
}

async function inspect(page, label, width, theme, metrics, zoom = 1) {
  await page.getByRole('heading', { level: 1 }).waitFor();
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.fonts.ready);
  const viewport = await page.evaluate(() => ({
    cssWidth: innerWidth,
    scrollWidth: document.documentElement.scrollWidth,
    mainWidth: document.querySelector('main').clientWidth,
    mainScrollWidth: document.querySelector('main').scrollWidth,
    title: document.title,
    paintMs: Math.round(performance.getEntriesByName('first-contentful-paint')[0]?.startTime || 0),
    lastFontMs: Math.round(Math.max(0, ...performance.getEntriesByType('resource')
      .filter(({ name }) => name.endsWith('.woff2')).map(({ responseEnd }) => responseEnd))),
    devicePixelRatio,
    visualScale: visualViewport.scale,
  }));
  const sample = { label, width, theme, zoom, ...viewport, ...(metrics && await metrics()) };
  results.push(sample);
  if (!baseline) {
    assert.equal(viewport.cssWidth, Math.floor(width / zoom));
    assert(viewport.scrollWidth <= viewport.cssWidth && viewport.mainScrollWidth <= viewport.mainWidth,
      `${label} overflows at ${width}/${theme}/${zoom}: ${JSON.stringify(viewport)}`);
    if (zoom === 2) assert(viewport.devicePixelRatio === 2 && viewport.visualScale === 1, 'expected 200% browser zoom');
    if (metrics) {
      assert(sample.fonts.every((url) => new URL(url).origin === fixture.origin), `${label} requested an off-origin font`);
      assert(sample.fonts.some((url) => url.includes('/noto-serif-sc-ui-')), `${label} did not load the UI subset`);
      assert(sample.fonts.length <= 4 && sample.fontBytes <= 384 * 1024,
        `${label} exceeded the fixture font budget: ${sample.fonts.length} files, ${sample.fontBytes} bytes`);
      const fallback = await page.evaluate(() => [document.body, ...document.querySelectorAll('h1, input, nav a, button')]
        .filter((el) => el.checkVisibility() && !getComputedStyle(el).fontFamily.startsWith('"Noto Serif SC Variable"'))
        .map((el) => [el.tagName, getComputedStyle(el).fontFamily]));
      assert.deepEqual(fallback, [], `${label} font stack`);
    }
    await page.evaluate(readFileSync(require.resolve('axe-core/axe.min.js'), 'utf8'));
    const findings = await page.evaluate(async () => (await window.axe.run({
      runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'] },
    })).violations.map(({ id, impact, nodes }) => ({ id, impact, targets: nodes.map(({ target, html, failureSummary }) => ({ target, html, failureSummary })) })));
    const high = findings.filter(({ impact }) => impact === 'critical' || impact === 'serious');
    if (high.length) violations.push({ label, width, theme, findings: high });
  }
  if (evidence) await page.screenshot({ path: join(evidence, `p09-${baseline ? 'baseline' : 'candidate'}-${label}-${width}-${theme}${zoom > 1 ? '-200pct' : ''}.png`),
    mask: [page.locator('[name=password], [name=current_password], [name=action_code], [data-sensitive]')], animations: 'disabled' });
}

async function credentials(page, identity) {
  await page.locator('[name=username]').fill(identity.login);
  await page.locator('[name=password]').fill(identity.password);
  await page.locator('[name=password]').press('Enter');
}

async function signIn(page, identity, path = '/login') {
  await page.goto(fixture.origin + path);
  await credentials(page, identity);
  await page.waitForURL((url) => url.origin === fixture.origin && !url.pathname.startsWith('/login') && !url.pathname.startsWith('/oidc'));
}

async function verifyPageControls() {
  for (const [width, role, path, unread] of [
    [320, 'member', '/account', 125], [1440, 'system', '/system/approvals', 0],
  ]) {
    const page = await browser.newPage({ storageState: storage.get(role), viewport: { width, height: 450 } });
    try {
      page.setDefaultTimeout(10000);
      await page.route('**/messages/unread', (route) => route.fulfill({ json: { unread } }));
      await page.goto(fixture.origin + path);
      const main = page.getByRole('main');
      const bar = main.locator('header').filter({ has: page.getByRole('heading', { level: 1 }) });
      await bar.waitFor();
      assert.equal(await bar.evaluate((node) => getComputedStyle(node).boxShadow), 'none');
      const bell = page.getByRole('banner').getByRole('button', { name: /^站内消息/ });
      await bell.waitFor();
      if (unread) await bell.getByText('99+').waitFor();
      const account = page.getByRole('button', { name: '账号操作' });
      const rect = await bell.boundingBox();
      const adjacent = await account.boundingBox();
      assert.equal(rect.width, adjacent.width);
      assert.equal(rect.height, adjacent.height);
      const accordion = page.locator('.MuiAccordion-root');
      const summary = accordion.locator('.MuiAccordionSummary-root');
      await summary.waitFor();
      for (let i = 0; i < 2; i++) {
        await summary.press('Enter');
        await accordion.evaluate(async (node) => {
          await Promise.all(node.getAnimations({ subtree: true }).map((animation) => animation.finished.catch(() => {})));
        });
        assert.deepEqual(await accordion.evaluate((node) => {
          const style = getComputedStyle(node);
          return [style.borderTopWidth, style.borderRightWidth, style.borderBottomWidth, style.borderLeftWidth];
        }), Array(4).fill('1px'));
      }
      if (role === 'system') {
        if (fixture.thumbnail) {
          await page.goto(fixture.origin + '/system/accounts');
          const photo = page.getByRole('gridcell', { name: 'P09 合成成员', exact: true }).locator('img');
          await photo.waitFor();
          assert(await photo.evaluate(async (img) => {
            await img.decode();
            return img.src.startsWith('data:image/jpeg;base64,') && img.naturalWidth <= 56 && img.naturalHeight === img.naturalWidth;
          }));
        }
        await page.goto(fixture.origin + '/system/organizations/' + fixture.department + '/members');
        await page.getByRole('grid').waitFor();
      }
      await page.waitForLoadState('networkidle');
      await main.evaluate((node) => { node.scrollTop = node.scrollHeight; });
      await main.locator('header[data-stuck]').waitFor();
      assert.notEqual(await bar.evaluate((node) => getComputedStyle(node).boxShadow), 'none');
      assert(await main.evaluate((node) => {
        const edge = node.getBoundingClientRect().top;
        return node.querySelector('.MuiBreadcrumbs-root').getBoundingClientRect().bottom <= edge &&
          Math.abs(node.querySelector('h1').closest('header').getBoundingClientRect().top - edge) <= 1;
      }), 'breadcrumbs scroll out while the page title stays below the toolbar');
      for (const action of await bar.locator('button, a').all()) {
        assert(await action.evaluate((node) => {
          const rect = node.getBoundingClientRect();
          return node.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
        }), 'title controls are directly clickable without scrolling');
      }
      if (evidence) await page.screenshot({ path: join(evidence, `p09-sticky-${width}.png`) });
      if (role === 'system') {
        await bar.getByRole('link', { name: '返回' }).click();
        await page.waitForURL(fixture.origin + '/system/organizations/' + fixture.department);
      } else {
        await main.evaluate((node) => { node.scrollTop = 0; });
        await main.locator('header[data-stuck]').waitFor({ state: 'detached' });
      }
    } finally { await page.context().close(); }
  }
}

async function verifyDashboardFrame() {
  const context = await browser.newContext({ storageState: storage.get('system'), viewport: { width: 1440, height: 900 } });
  try {
    const page = await context.newPage();
    page.setDefaultTimeout(12_000);
    page.on('pageerror', (error) => browserErrors.push({ role: 'frame', message: error.message }));
    await page.goto(fixture.origin + '/system');
    await page.waitForLoadState('networkidle');
    const nav = page.getByRole('navigation', { name: '主导航' });
    const link = await nav.locator('a[href="/system/accounts"]').elementHandle();
    const account = await page.getByRole('button', { name: '账号操作' }).elementHandle();
    const requests = [];
    page.on('request', (request) => {
      const path = new URL(request.url()).pathname;
      if (path.startsWith('/v1/')) requests.push(path);
    });
    const gate = Promise.withResolvers();
    await page.route('**/v1/management/me', async (route) => { await gate.promise; await route.continue(); }, { times: 1 });
    await link.click();
    await page.getByRole('status', { name: '正在核验会话' }).waitFor();
    assert(await link.evaluate((el) => el.isConnected && el.checkVisibility()));
    assert(await account.evaluate((el) => el.isConnected && el.closest('[inert]') !== null));
    assert.equal(await page.locator('main h1').count(), 0);
    assert.deepEqual(requests, ['/v1/management/me']);
    gate.resolve();
    await page.getByRole('heading', { level: 1, name: '全局账号' }).waitFor();
    assert(await link.evaluate((el) => el.isConnected && el.getAttribute('aria-current') === 'page'));
    assert(await account.evaluate((el) => el.isConnected && !el.closest('[inert]')));
    assert(!requests.some((path) => path === '/v1/profile' || path === '/v1/management/summary' || path.endsWith('/unread')));

    // Simulate another tab changing the account, then revoking the session.
    await context.clearCookies();
    await context.addCookies(storage.get('member').cookies);
    await nav.locator('a[href="/system"]').click();
    await page.getByRole('heading', { level: 1, name: '无法访问当前范围' }).waitFor();
    assert.equal(await nav.locator('a[href^="/system"]').count(), 0);
    await context.clearCookies();
    await nav.locator('a[href="/account"]').click();
    await page.getByRole('heading', { level: 1, name: '请先登录' }).waitFor();
    assert.equal(await nav.locator('a[href^="/account"]').count(), 0);
  } finally { await context.close(); }
}

async function verifyPublicPages() {
  for (const width of [320, 390, 600, 900, 1440]) {
    for (const theme of ['light', 'dark']) {
      for (const [label, path] of [['overview', '/'], ['manual', '/manual']]) {
        const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme: theme, locale: 'zh-CN' });
        try {
          page.on('pageerror', (error) => browserErrors.push({ role: label, message: error.message }));
          const metrics = measure(page);
          await page.goto(fixture.origin + path);
          await inspect(page, label, width, theme, metrics);
          if (label === 'overview') {
            const heights = await page.locator('#management .MuiCard-root').evaluateAll((cards) => cards.map((el) => el.offsetHeight));
            assert.equal(heights.length, 3);
            if (width >= 600) assert.equal(new Set(heights).size, 1, 'uneven overview cards');
          } else {
            const ids = await page.locator('article [id]').evaluateAll((nodes) => nodes.map((el) => el.id));
            assert.equal(new Set(ids).size, ids.length);
            assert(ids.includes('guide-从我的应用快速登录') && ids.includes('protocol-应用组织目录') && ids.includes('personnel'));
            const headings = await page.locator('article h2[id], article h3[id]').count();
            assert.equal(await page.locator('#chapters a').count(), headings);
            assert.equal(await page.locator('article figure.manual-flowchart').count(), 2);
          }
        } finally { await page.context().close(); }
      }
    }
  }
}

async function verifyAccessFailure() {
  const cases = [
    { width: 320, language: 'zh-CN', theme: 'light' }, { width: 320, language: 'en', theme: 'dark' },
    { width: 1440, language: 'zh-CN', theme: 'dark' }, { width: 1440, language: 'en', theme: 'light' },
  ];
  for (const { width, language, theme } of cases) {
    const english = language === 'en';
    for (const kind of ['connection', 'dependency']) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, locale: language, colorScheme: theme });
      const requestId = '00000000-1111-2222-3333-444444444444';
      try {
        await page.addInitScript((locale) => localStorage.setItem('open-auth-locale', locale), language);
        if (kind === 'connection') {
          await page.route('**/v1/management/me', (route) => route.abort(), { times: 1 });
        } else {
          await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: fixture.origin });
          await page.route('**/v1/management/me', (route) => route.fulfill({
            status: 503, json: { error: { code: 'DEPENDENCY_UNAVAILABLE' }, request_id: requestId },
          }), { times: 1 });
        }
        await page.goto(fixture.origin + '/account');
        await page.getByRole('heading', { level: 1, name: english ? 'Access unavailable' : '暂时无法访问' }).waitFor();
        const messageText = kind === 'connection'
          ? (english ? 'Unable to connect. Try again later.' : '暂时无法连接服务，请稍后再试。')
          : (english ? 'Service unavailable. Try again later.' : '服务暂时不可用，请稍后重试。');
        const main = page.getByRole('main');
        const alert = main.getByRole('alert').filter({ hasText: messageText });
        const retry = main.getByRole('button', { name: english ? 'Retry' : '重试', exact: true });
        await retry.waitFor();
        assert.equal(await alert.getByRole('button').count(), 0, 'access message contains an action');
        if (kind === 'dependency') {
          await main.getByText(requestId, { exact: true }).waitFor();
          assert.equal(await alert.getByText(requestId, { exact: true }).count(), 0, 'request ID must be outside the error alert');
          await main.getByRole('button', { name: english ? 'Copy request ID' : '复制请求编号' }).press('Enter');
          await main.getByText(english ? 'Copied' : '已复制', { exact: true }).waitFor();
          assert.equal(await page.evaluate(() => navigator.clipboard.readText()), requestId);
        }
        await page.evaluate(() => document.fonts.ready);
        const [panel, icon, message, action] = await Promise.all([
          alert.boundingBox(), alert.locator('.MuiAlert-icon').boundingBox(),
          alert.locator('.MuiAlert-message').boundingBox(), retry.boundingBox(),
        ]);
        assert(panel && icon && message && action, `access error elements missing at ${width}px`);
        assert(action.y >= panel.y + panel.height + 4, `retry is not separated from alert at ${width}px`);
        assert(Math.abs(panel.x - action.x) <= 1 && Math.abs(panel.width - action.width) <= 1,
          `retry is not full-width inside the card at ${width}px`);
        assert(message.width > 120, `access error message is cramped at ${width}px`);
        if (kind === 'dependency') {
          const id = await main.getByText(requestId, { exact: true }).boundingBox();
          assert(id && id.y >= panel.y + panel.height && id.y + id.height <= action.y,
            `request ID is not independently positioned between alert and retry at ${width}px`);
        }
        assert(await main.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
          `access error overflows at ${width}px`);
        if (evidence) await page.screenshot({ path: join(evidence, `p11-access-${kind}-${width}-${language}-${theme}.png`), animations: 'disabled' });
        await retry.press('Enter');
        await page.getByRole('heading', { level: 1, name: english ? 'Sign in first' : '请先登录' }).waitFor();
      } finally { await page.context().close(); }
    }
  }
}

async function verifyNotFound() {
  for (const [width, path, language, theme] of [
    [320, '/this-page-does-not-exist', 'zh-CN', 'light'], [320, '/orgs/not-an-id', 'en', 'dark'],
    [1440, '/orgs/not-an-id', 'zh-CN', 'dark'], [1440, '/this-page-does-not-exist', 'en', 'light'],
  ]) {
    const english = language === 'en';
    const title = english ? 'Page not found' : '未找到页面';
    const page = await browser.newPage({ viewport: { width, height: 900 }, locale: language, colorScheme: theme });
    try {
      await page.addInitScript((locale) => localStorage.setItem('open-auth-locale', locale), language);
      await page.route('**/v1/management/me', (route) => route.abort());
      const response = await page.goto(fixture.origin + path);
      assert.equal(response.status(), 404);
      assert.equal(new URL(page.url()).pathname, path);
      const heading = page.getByRole('heading', { level: 1, name: title, exact: true });
      await heading.waitFor();
      await page.waitForFunction((expected) => document.title === expected + ' · OpenAuth', title);
      assert.equal((await page.reload()).status(), 404);
      await heading.waitFor();
      if (evidence) await page.screenshot({ path: join(evidence, `p11-not-found-${width}-${language}-${theme}.png`), animations: 'disabled' });
      await page.getByRole('main').getByRole('link', { name: english ? 'Platform overview' : '返回平台概览', exact: true }).click();
      await page.waitForURL(fixture.origin + '/');
      await page.getByRole('main').getByRole('heading', { level: 1 }).waitFor();
    } finally { await page.context().close(); }
  }
}

async function verifyMixedBuilds() {
  assert(['candidate-gateway', 'candidate-frontend'].includes(mixed));
  for (const [role, path] of [['member', '/account'], ['cross', '/account/applications'], ['system', '/system']]) {
    const page = await browser.newPage();
    try {
      await signIn(page, fixture[role], '/login?return=' + encodeURIComponent(path));
      assert.equal(new URL(page.url()).pathname, path);
      await page.getByRole('heading', { level: 1 }).waitFor();
      const session = await page.request.get(fixture.origin + '/v1/management/me');
      assert.equal(session.status(), 200);
      const me = await session.json();
      assert.equal(Boolean(me.session_expires_at), mixed === 'candidate-gateway');
      if (mixed === 'candidate-frontend') {
        await page.getByRole('main').getByText(/会话将在/).waitFor({ state: 'hidden' });
        const summary = await page.request.get(fixture.origin + '/v1/management/summary?scope=personal');
        assert.equal(summary.status(), 404);
        if (role === 'system') {
          const list = await page.request.get(fixture.origin + '/v1/management/registrations/page');
          const app = (await list.json()).data.find((row) => row.name === 'M3 p09-fixture');
          await page.goto(fixture.origin + '/system/registrations/' + app.id + '?view=settings');
          await page.locator('input[name=name]').fill('P09 renamed');
          await page.locator('textarea[name=reason]').fill('P09 compatibility');
          const saved = page.waitForResponse((r) => r.url().endsWith('/lifecycle'));
          await page.getByRole('button', { name: '保存配置' }).click();
          const response = await saved;
          assert.equal(response.status(), 200);
          assert(!('sync_avatar' in response.request().postDataJSON()));
          assert.equal(await page.locator('input[name=avatar]').count(), 0);
          await page.getByRole('heading', { name: 'P09 renamed' }).waitFor();
        }
        if (role === 'member') {
          await page.getByRole('main').getByRole('link', { name: '我的资料', exact: true }).click();
          await page.getByRole('heading', { level: 1, name: '我的资料' }).waitFor();
        }
      }
    } finally { await page.context().close(); }
  }
  process.stdout.write(`P09 paired-version compatibility passed with ${mixed}.\n`);
}

try {
  if (mixed) await verifyMixedBuilds();
  else if (reviewOnly) await verifyReview();
  else await verifyMatrix();
} finally {
  if (evidence && !mixed && !reviewOnly) await writeFile(join(evidence, `p09-${baseline ? 'baseline' : 'candidate'}.json`),
    JSON.stringify({ chromium: browser.version(), results, violations, browserErrors }, null, 2));
  await browser.close();
}

async function verifyMatrix() {
  if (evidence) await mkdir(evidence, { recursive: true });
  for (const width of [320, 390, 600, 900, 1440]) {
    for (const theme of ['light', 'dark']) {
      for (const role of ['member', 'cross', 'manager', 'system']) {
        const options = { viewport: { width, height: 900 }, locale: 'zh-CN', colorScheme: theme };
        if (role === 'member' || !storage.has(role)) {
          const loginContext = await browser.newContext(options);
          try {
            const page = await loginContext.newPage();
            page.on('pageerror', (error) => browserErrors.push({ role: 'login', message: error.message }));
            page.setDefaultTimeout(15_000);
            const loginMetrics = role === 'member' ? measure(page) : undefined;
            const target = baseline ? workspace[role] : undefined;
            await page.goto(fixture.origin + '/login' + (target ? '?return=' + encodeURIComponent(target) : ''));
            if (role === 'member') await inspect(page, 'login', width, theme, loginMetrics);
            if (!storage.has(role)) {
              await credentials(page, fixture[role]);
              await page.waitForURL(fixture.origin + workspace[role]);
              storage.set(role, await loginContext.storageState());
            }
          } finally { await loginContext.close(); }
        }
        // A new context reuses just the fixture session, so login's assets stay out of the workbench cache.
        const context = await browser.newContext({ ...options, storageState: storage.get(role) });
        try {
          const page = await context.newPage();
          page.on('pageerror', (error) => browserErrors.push({ role, message: error.message }));
          page.setDefaultTimeout(15_000);
          const roleMetrics = measure(page);
          await page.goto(fixture.origin + workspace[role]);
          await inspect(page, role, width, theme, roleMetrics);
          if (!baseline && role === 'member') {
            const avatar = await page.locator('main .MuiAvatar-root').first().boundingBox();
            assert.equal(avatar.width, width < 600 ? 68 : 80);
            assert.equal(avatar.height, avatar.width);
          }
          if (!baseline && role === 'system' && width === 1440) {
            assert.equal(await page.getByRole('navigation', { name: '主导航' }).locator('a[href="/system"]').count(), 1);
          }
          if (role === 'member' && !baseline && [320, 1440].includes(width)) {
            for (const [label, path] of [['profile', '/account?view=profile'], ['messages', '/account/messages'], ['audit', '/account/audit']]) {
              await page.goto(fixture.origin + path);
              await inspect(page, label, width, theme);
            }
          }
        } finally { await context.close(); }
      }
    }
  }
  if (process.env.OPEN_AUTH_P04_CHROMIUM) {
    const temp = resolve(tmpdir());
    for (const theme of ['light', 'dark']) {
      const profile = await mkdtemp(join(temp, 'open-auth-p09-zoom-'));
      const context = await chromium.launchPersistentContext(profile, {
        executablePath: process.env.OPEN_AUTH_P04_CHROMIUM, viewport: { width: 1440, height: 900 }, locale: 'zh-CN', colorScheme: theme,
      });
      try {
        const settings = context.pages()[0];
        await settings.goto('chrome://settings/appearance');
        const zoom = await settings.evaluate(async () => {
          await chrome.settingsPrivate.setDefaultZoom(2);
          return new Promise((done) => chrome.settingsPrivate.getDefaultZoom(done));
        });
        assert.equal(zoom, 2);
        const page = await context.newPage();
        for (const width of [640, 1440]) {
          await page.setViewportSize({ width, height: 900 });
          await context.clearCookies();
          await context.addCookies(storage.get('member').cookies);
          const paths = baseline ? [['member', '/account']] : [
            ['member', '/account'], ['profile', '/account?view=profile'], ['applications', '/account/applications'],
            ['messages', '/account/messages'], ['audit', '/account/audit'], ['personnel-self', '/account?view=personnel'],
            ['manual', '/manual'], ['overview', '/'],
          ];
          for (const [label, path] of paths) {
            await page.goto(fixture.origin + path);
            await inspect(page, label, width, theme, undefined, zoom);
          }
          if (!baseline) {
            await context.clearCookies();
            await context.addCookies(storage.get('manager').cookies);
            await page.goto(fixture.origin + '/orgs/personnel');
            await page.getByRole('heading', { name: '人员与核验状态', exact: true }).waitFor();
            await inspect(page, 'personnel-workspace', width, theme, undefined, zoom);
          }
        }
      } finally {
        await context.close();
        assert.equal(dirname(profile), temp);
        await rm(profile, { recursive: true, force: true });
      }
    }
  }
  if (!baseline) {
    await verifyReview();
    await verifyPageControls();
    await verifyDashboardFrame();
    await verifyPublicPages();
    await verifyAccessFailure();
    await verifyNotFound();
    const multi = await browser.newPage();
    await signIn(multi, fixture.multi);
    assert.equal(new URL(multi.url()).pathname, '/orgs');
    await multi.context().close();

    const page = await browser.newPage({ viewport: { width: 390, height: 820 } });
    await page.clock.install();
    let expires;
    await page.route('**/v1/management/me', async (route) => {
      const response = await route.fetch();
      if (!response.ok()) return route.fulfill({ response });
      const me = await response.json();
      assert(Date.parse(me.session_expires_at) > Date.parse(me.session_authenticated_at));
      expires ??= new Date(Date.now() + 16 * 60_000).toISOString();
      await route.fulfill({ response, json: { ...me, session_expires_at: expires } });
    });
    await signIn(page, fixture.member, '/login?return=' + encodeURIComponent('/account?view=security'));
    await page.getByRole('heading', { level: 1, name: '登录与安全' }).waitFor();
    assert.equal(new URL(page.url()).search, '?view=security');
    await page.keyboard.press('Tab');
    const skip = page.getByRole('link', { name: '跳到主要内容' });
    await skip.focus();
    await page.keyboard.press('Enter');
    assert(await page.locator('main').evaluate((main) => main === document.activeElement));
    await page.clock.fastForward(120_000);
    const earlyWarning = page.getByRole('alert').filter({ hasText: '会话将在 15 分钟内到期' });
    await earlyWarning.getByRole('button', { name: '关闭' }).press('Enter');
    await earlyWarning.waitFor({ state: 'hidden' });
    await page.clock.fastForward(600_000);
    await page.getByText(/会话将在 5 分钟内到期/).waitFor();
    await page.getByRole('link', { name: '重新登录' }).click();
    await page.locator('[name=password]').waitFor();
    const reveal = page.getByRole('button', { name: '显示密码' });
    const eyeStyle = await reveal.evaluate((node) => {
      const style = getComputedStyle(node);
      return [style.borderWidth, style.backgroundColor];
    });
    assert.deepEqual(eyeStyle, ['0px', 'rgba(0, 0, 0, 0)']);
    await reveal.press('Space');
    assert.equal(await page.locator('[name=password]').getAttribute('type'), 'text');
    await page.getByRole('button', { name: '隐藏密码' }).press('Space');
    assert.equal(await page.locator('[name=password]').getAttribute('type'), 'password');
    await credentials(page, fixture.member);
    await page.waitForURL(fixture.origin + '/account?view=security');
    await page.goto(fixture.origin + '/account?view=wrong');
    await page.getByRole('alert').getByText('此个人中心链接包含无效参数。').waitFor();
    await page.context().close();
  }
  if (budget) {
    const reference = JSON.parse(await readFile(budget, 'utf8'));
    for (const result of results.filter(({ jsGzipBytes, label }) => jsGzipBytes !== undefined && !['overview', 'manual'].includes(label))) {
      const prior = reference.results.find(({ label, width, theme }) => result.label === label && result.width === width && result.theme === theme);
      assert(prior && result.jsGzipBytes <= prior.jsGzipBytes * 1.1,
        `${result.label} at ${result.width}/${result.theme} exceeded JS budget: ${result.jsGzipBytes} vs ${prior?.jsGzipBytes}`);
    }
  }
  assert.deepEqual(browserErrors, []);
  assert.deepEqual(violations, []);
  process.stdout.write(`P09 ${baseline ? 'baseline' : 'candidate'} browser matrix: ${results.length} samples, Chromium ${browser.version()}.\n`);
}

async function verifyReview() {
  for (const role of ['member', 'manager', 'cross']) {
    if (storage.has(role)) continue;
    const page = await browser.newPage();
    await signIn(page, fixture[role]);
    storage.set(role, await page.context().storageState());
    await page.context().close();
  }
  const failures = [];
  for (const test of [verifyCredentialWarning, verifyDeadlineResume, verifyProfileRetry, verifyPersonalRequests, verifyLogoRange]) {
    const role = test === verifyProfileRetry ? 'manager' : 'member';
    const page = await browser.newPage({ storageState: storage.get(role), viewport: { width: 390, height: 700 } });
    page.setDefaultTimeout(12000);
    try {
      await test(page);
      console.log(test.name, 'passed');
    } catch (error) {
      failures.push(error);
      console.error(test.name, error);
    } finally { await page.context().close(); }
  }
  assert.equal(failures.length, 0);
}

async function verifyCredentialWarning(page) {
  await page.route('**/v1/management/me', async (route) => {
    const response = await route.fetch();
    if (!response.ok()) return route.fulfill({ response });
    await route.fulfill({ response, json: { ...await response.json(), session_expires_at: new Date(Date.now() + 240000).toISOString() } });
  });
  await page.goto(fixture.origin + '/');
  await page.waitForLoadState('networkidle');
  assert.equal(await page.evaluate(() => Object.keys(sessionStorage).some((key) => key.startsWith('open-auth.expiry-warning'))), false);
  await page.goto(fixture.origin + '/credentials/password');
  await page.locator('[name=current]').waitFor();
  const alert = page.getByRole('alert').filter({ hasText: /会话将在/ });
  await alert.filter({ hasText: '5 分钟内到期' }).waitFor();
  assert.equal(await alert.count(), 1);
  assert.equal(await alert.getByRole('link').getAttribute('href'), '/platform/login?reauth=true&return=%2Faccount');
  await alert.getByRole('button', { name: '关闭' }).click();
  await page.goto(fixture.origin + '/account');
  await page.waitForLoadState('networkidle');
  assert.equal(await alert.count(), 0);
  await page.reload();
  await page.waitForLoadState('networkidle');
  assert.equal(await alert.count(), 0);

  await switchSession(page, 'manager');
  await page.goto(fixture.origin + '/credentials/email#code=fixture-only');
  await alert.waitFor();
  assert.equal(await alert.getByRole('link').getAttribute('href'), '/platform/login?reauth=true&return=%2Faccount');
  assert.equal(await page.locator('input[name=code]').inputValue(), 'fixture-only');
  await switchSession(page);
  await page.getByRole('heading', { name: '请先登录' }).waitFor();
  assert.equal(await page.locator('input[name=code]').count(), 0);
}

async function verifyDeadlineResume(page) {
  await page.clock.install();
  const expires = new Date(Date.now() + 16 * 60000).toISOString();
  await page.route('**/v1/management/me', async (route) => {
    const response = await route.fetch();
    if (!response.ok()) return route.fulfill({ response });
    await route.fulfill({ response, json: { ...await response.json(), session_expires_at: expires } });
  });
  await page.goto(fixture.origin + '/credentials/password');
  await page.locator('[name=current]').waitFor();
  const visible = (value) => page.evaluate((show) => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: !show });
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: show ? 'visible' : 'hidden' });
    document.dispatchEvent(new Event('visibilitychange'));
  }, value);
  await visible(false);
  await page.clock.fastForward(120000);
  assert.equal(await page.getByText(/会话将在/).count(), 0);
  await visible(true);
  await page.getByText(/会话将在 15 分钟/).waitFor();
  await page.clock.fastForward(600000);
  await page.getByText(/会话将在 5 分钟/).waitFor();
  await page.context().clearCookies();
  await page.clock.fastForward(300000);
  await page.getByRole('heading', { name: '请先登录' }).waitFor();
  assert.equal(await page.locator('[name=current]').count(), 0);
}

async function switchSession(page, role) {
  await page.context().clearCookies();
  if (role) await page.context().addCookies(storage.get(role).cookies);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
}

function refreshButton(page) { return page.locator('main header').getByRole('button', { name: '刷新', exact: true }); }

async function verifyProfileRetry(page) {
  const writes = [];
  page.on('request', (request) => {
    if (request.method() !== 'GET' && request.url().endsWith('/profile')) writes.push(request);
  });
  await page.goto(fixture.origin + '/account?view=profile');
  const name = page.locator('input[name=name]');
  const phone = page.locator('input[name=phone]');
  const zone = page.getByRole('combobox');
  await name.fill('P09 草稿');
  await phone.fill('12345678901');
  await zone.fill('Asia/Tokyo');
  await page.getByRole('option', { name: 'Asia/Tokyo', exact: true }).click();
  await page.route('**/v1/profile', (route) => route.fulfill({ status: 503, json: {} }), { times: 1 });
  await refreshButton(page).click();
  await page.getByRole('button', { name: '重试' }).click();
  await page.waitForLoadState('networkidle');
  assert.equal(await name.inputValue(), 'P09 草稿');
  assert.equal(await phone.inputValue(), '12345678901');
  assert.equal(await zone.inputValue(), 'Asia/Tokyo');
  assert.equal(writes.length, 0);
  const back = page.getByRole('navigation', { name: '面包屑' }).getByRole('link', { name: '个人中心' });
  await back.click();
  await page.getByRole('button', { name: '继续编辑' }).click();
  const save = page.getByRole('button', { name: '保存资料' });
  const saved = page.waitForResponse('**/management/me/profile');
  await save.click();
  assert.equal((await saved).status(), 200);
  await page.locator('button[aria-label="编辑头像"]:enabled').waitFor();
  await page.waitForFunction(() => document.querySelector('input[name=name]')?.value === 'P09 草稿');
  assert(await save.isDisabled());
  assert.equal(await name.inputValue(), 'P09 草稿');
  assert.equal(writes.length, 1);

  // A real second write advances the version without refreshing this form.
  const remote = async (display_name) => {
    const profile = await (await page.request.get(fixture.origin + '/v1/profile')).json();
    const csrf = (await page.context().cookies()).find(({ name }) => name.endsWith('open_auth_csrf'));
    const result = await page.request.post(fixture.origin + '/v1/management/me/profile', {
      headers: { Origin: fixture.origin, 'X-CSRF-Token': csrf.value, 'Idempotency-Key': crypto.randomUUID() },
      data: { display_name, phone: profile.phone, expected_version: profile.version },
    });
    assert.equal(result.status(), 200);
  };
  await name.fill('P09 本地');
  await remote('P09 远端');
  await refreshButton(page).click();
  const keep = page.getByRole('button', { name: '已核对，保留输入' });
  await keep.waitFor();
  assert(await save.isDisabled());
  assert.equal(await name.inputValue(), 'P09 本地');
  await keep.click();
  await remote('P09 再次更新');
  const conflict = page.waitForResponse('**/management/me/profile');
  await save.click();
  assert.equal((await conflict).status(), 409);
  await keep.waitFor();
  assert.equal(await name.inputValue(), 'P09 本地');
  await page.getByRole('button', { name: '放弃输入' }).click();
  assert.equal(await name.inputValue(), 'P09 再次更新');
  await name.fill('P09 丢弃');
  await back.click();
  await page.getByRole('button', { name: '放弃更改并离开' }).click();
  await page.waitForURL(fixture.origin + '/account');
  await page.goto(fixture.origin + '/account?view=profile');
  assert.equal(await name.inputValue(), 'P09 再次更新');
  if (fixture.thumbnail) {
    const png = await page.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = 32;
      canvas.getContext('2d').fillRect(0, 0, 32, 32);
      return canvas.toDataURL().split(',')[1];
    });
    for (const action of ['上传头像', '更新头像', '移除头像']) {
      const method = action === '移除头像' ? 'DELETE' : 'PUT';
      await page.getByRole('button', { name: '编辑头像' }).click();
      const item = page.getByRole('menuitem', { name: action });
      await item.waitFor();
      const before = await (await page.request.get(fixture.origin + '/v1/profile')).json();
      const mutate = async () => {
        if (method === 'DELETE') return item.click();
        const [chooser] = await Promise.all([page.waitForEvent('filechooser'), item.click()]);
        await chooser.setFiles({ name: 'avatar-' + before.version + '.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') });
      };
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith('/profile/avatar') && r.request().method() === method),
        mutate(),
      ]);
      assert(response.ok(), action + ' ' + response.status());
      const after = await (await page.request.get(fixture.origin + '/v1/profile')).json();
      assert(BigInt(after.version) > BigInt(before.version));
      assert.equal(after.has_avatar, method === 'PUT');
      const image = page.locator('main img[src*="/profile/avatar"]');
      if (after.has_avatar) await page.locator('main img[src$="/profile/avatar?v=' + after.version + '"]').evaluate((img) => img.decode());
      else await image.waitFor({ state: 'detached' });
      await page.locator('button[aria-label="编辑头像"]:enabled').waitFor();
    }
  }
  await name.fill('P09 不跨会话');
  await switchSession(page, 'member');
  await page.waitForFunction(() => document.querySelector('input[name=name]')?.value === 'P09 合成成员');
  await name.fill('P09 失效');
  await switchSession(page);
  await page.getByRole('heading', { name: '请先登录' }).waitFor();
  assert.equal(await name.count(), 0);
}

async function verifyPersonalRequests(page) {
  await page.goto(fixture.origin + '/account/requests');
  const next = page.getByRole('button', { name: '下一页' });
  await next.waitFor();
  await page.getByRole('combobox', { name: '每页条数' }).click();
  await page.getByRole('option', { name: '50', exact: true }).click();
  await page.route('**/requests/page?*', (route) => route.fulfill({ status: 400, json: {} }), { times: 1 });
  await next.click();
  await page.getByRole('button', { name: '返回第一页' }).click();
  for (let i = 0; i < 3; i++) {
    await next.click();
    await page.waitForLoadState('networkidle');
  }
  await page.locator('a[href="/account/requests/' + fixture.oldest + '"]').click();
  await page.waitForURL(fixture.origin + '/account/requests/' + fixture.oldest);
  await page.getByRole('button', { name: '撤回', exact: true }).waitFor();
  await page.goto(fixture.origin + '/account/requests');
  await page.getByRole('button', { name: '仅看进行中' }).click();
  await page.locator('a[href="/account/requests/' + fixture.oldest + '"]').waitFor();
  assert.equal(await page.locator('main li.MuiCard-root').count(), 1);
}

async function verifyLogoRange(page) {
  let apps = [];
  const ids = [];
  const body = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="40" height="40" fill="blue"/></svg>');
  await page.route('**/me/applications', (route) => route.fulfill({ json: apps }));
  await page.route('**/me/applications/*/logo*', (route) => {
    const url = new URL(route.request().url());
    ids.push(url.pathname.split('/').at(-2));
    if (url.searchParams.get('v') === 'failed') return route.fulfill({ status: 404 });
    return route.fulfill({ body, contentType: 'image/svg+xml' });
  });
  const counts = [];
  for (const size of [20, 80]) {
    apps = Array.from({ length: size }, (_, i) => ({
      id: 'app-' + i, name: 'Review ' + i, sources: [], state: 'active', available: true,
      base_id: String(i % 2), base_name: '基地 ' + i % 2, has_logo: true, branding_version: '1',
    }));
    ids.length = 0;
    await page.goto(fixture.origin + '/account/applications');
    await page.getByText('Review 0', { exact: true }).waitFor();
    await page.waitForLoadState('networkidle');
    assert.equal(await page.locator('main').evaluate((el) => el.scrollTop), 0);
    counts.push([ids.length, new Set(ids).size, ids.length * body.length]);
    console.log('Logo', size, counts.at(-1));
  }
  assert.deepEqual(counts[0], counts[1]);
  assert(ids.length > 0 && ids.length < 20 && !ids.includes('app-79'));
  await page.locator('main').evaluate((node) => { node.scrollTop = node.scrollHeight; });
  await page.locator('img[src*="/app-79/logo"]').evaluate((el) => el.decode());
  await page.getByRole('button', { name: '收藏 Review 79', exact: true }).click();
  await page.getByRole('button', { name: '仅看收藏' }).click();
  const search = page.getByRole('searchbox');
  await search.fill('Review 79');
  await page.getByRole('combobox', { name: /应用排序/ }).click();
  await page.getByRole('option', { name: '按最近启动' }).click();
  await page.getByRole('combobox', { name: /归属基地/ }).click();
  await page.getByRole('option', { name: '基地 0' }).click();
  await page.getByText('Review 79', { exact: true }).waitFor({ state: 'detached' });
  await page.getByRole('button', { name: '清除筛选' }).click();
  await search.fill('Review 79');
  const logo = page.locator('main img[src*="/logo"]');
  apps[79].branding_version = '2';
  await refreshButton(page).click();
  await page.locator('img[src$="/app-79/logo?v=2"]').evaluate((img) => img.decode());
  apps[79].branding_version = 'failed';
  const failed = page.waitForResponse('**/app-79/logo?v=failed');
  await refreshButton(page).click();
  assert.equal((await failed).status(), 404);
  await logo.waitFor({ state: 'detached' });
  apps[79].has_logo = false;
  apps[79].name = 'Review 79 without logo';
  await refreshButton(page).click();
  await page.getByText(apps[79].name, { exact: true }).waitFor();
  assert.equal(await logo.count(), 0);
  apps = apps.slice(0, 1);
  await page.goto(fixture.origin + '/account');
  await page.getByText('Review 0', { exact: true }).scrollIntoViewIfNeeded();
  await logo.evaluate((img) => img.decode());
  apps = [];
  await refreshButton(page).click();
  await logo.waitFor({ state: 'detached' });
  apps = [{ id: 'cross', name: 'Cross', sources: [], state: 'active', available: true, has_logo: true }];
  await switchSession(page, 'cross');
  await page.goto(fixture.origin + '/account/applications');
  await page.locator('img[src$="/cross/logo"]').evaluate((img) => img.decode());
  apps = [];
  await switchSession(page, 'member');
  await logo.waitFor({ state: 'detached' });
}
