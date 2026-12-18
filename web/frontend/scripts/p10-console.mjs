import { readFileSync, writeFileSync } from 'node:fs';
import { chromium } from 'playwright';
import assert from 'node:assert/strict';

const f = JSON.parse(readFileSync(0, 'utf8'));
const browser = await chromium.launch({ executablePath: process.env.OPEN_AUTH_P04_CHROMIUM });
const dir = process.env.OPEN_AUTH_P04_EVIDENCE;
const page = await browser.newPage();
page.setDefaultTimeout(7000);
const requests = [];
page.on('request', r => { if (r.url().includes('/directory/')) requests.push(r.url().slice(f.origin.length)); });
try {
  await page.goto(f.origin + '/login?return=%2Faccount%2Forganizations');
  await page.locator('[name=username]').fill(f.member.login);
  await page.locator('[name=password]').fill(f.member.password);
  await page.locator('[name=password]').press('Enter');
  const tree = page.getByRole('tree');
  await tree.waitFor();
  await page.waitForLoadState('networkidle');
  if (dir) await page.context().tracing.start({ screenshots: true });
  const initial = await tree.elementHandle();
  const base = tree.getByRole('treeitem').first();
  if (await base.getAttribute('aria-expanded') !== 'true') { await base.focus(); await page.keyboard.press('ArrowRight'); }
  for (const name of ['P09 合成运营部','P09 合成研发部']) {
    await tree.getByText(name, { exact: true }).first().click();
    await page.waitForLoadState('networkidle');
  }
  const sameTree = await initial.evaluate(el => el.isConnected);
  if (dir) writeFileSync(dir + '/tree.json', JSON.stringify({ requests, sameTree }, null, 2));
  assert(sameTree);
  assert.equal(requests.filter(url => url.includes('children?parent_id=00000000')).length, 1);
  if (dir) await page.screenshot({ path: dir + '/tree.png' });
  await page.setViewportSize({ width: 1280, height: 480 });
  await page.locator('main').evaluate(el => { el.scrollTop = el.scrollHeight; });
  await page.waitForFunction(() => {
    const main = document.querySelector('main');
    const header = main.querySelector('header');
    let rail = main.querySelector('[role=tree]');
    while (rail && getComputedStyle(rail).position !== 'sticky') rail = rail.parentElement;
    return rail && main.scrollTop > 0 && rail.getBoundingClientRect().top >= header.getBoundingClientRect().bottom - 1
      && rail.getBoundingClientRect().bottom <= main.getBoundingClientRect().bottom + 1;
  });
  assert(await tree.evaluate(el => {
    const section = el.closest('section');
    const style = getComputedStyle(section);
    if (style.overflowY !== 'auto' || !parseFloat(style.borderTopWidth) || !parseFloat(style.borderBottomWidth)) return false;
    for (let node = el.parentElement; node !== section; node = node.parentElement) {
      if (['auto','scroll'].includes(getComputedStyle(node).overflowY)) return false;
    }
    section.scrollTop = section.scrollHeight;
    return section.scrollTop > 0;
  }));
  if (dir) await page.screenshot({ path: dir + '/sticky.png' });
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goBack();
  await tree.waitFor();
  assert(await initial.evaluate(el => el.isConnected));
  await page.waitForLoadState('networkidle');
  let release;
  const delayed = new Promise(resolve => { release = resolve; });
  const pathQuery = '**/directory/' + f.department + '/path';
  await page.route(pathQuery, async route => {
    const response = await route.fetch();
    await delayed;
    await route.fulfill({ response });
  }, { times: 1 });
  const request = page.waitForRequest(pathQuery);
  await tree.getByText('P09 合成研发部', { exact: true }).first().click();
  await request;
  await tree.getByText('P09 合成运营部', { exact: true }).first().click();
  release();
  await tree.locator('[aria-selected=true]').filter({ hasText: '合成运营部' }).waitFor();
  await page.getByRole('heading', { name: 'P09 合成运营部', exact: true }).waitFor();
  await page.waitForLoadState('networkidle');
  assert(!page.url().includes(f.department));
  assert(await initial.evaluate(el => el.isConnected));
  assert.match(await tree.locator('[aria-selected=true]').innerText(), /合成运营部/);
  await page.goto(f.origin + '/account?view=profile');
  const number = page.locator('[name=employee_number]');
  await number.fill(' 0007Ab ');
  await page.getByRole('button', { name: '保存资料' }).click();
  await page.getByText('资料已保存。').waitFor();
  await page.reload();
  assert.equal(await number.inputValue(), '0007Ab');
  await page.getByRole('button', { name: '语言', exact: true }).click();
  await page.getByText('English', { exact: true }).click();
  await page.getByRole('heading', { name: 'My profile', exact: true }).first().waitFor();
  await page.reload();
  await number.waitFor();
  assert.equal(await page.locator('html').getAttribute('lang'), 'en');
  assert.equal(await number.inputValue(), '0007Ab');
  await page.goto(f.origin + '/account?view=security');
  await page.getByText('Previous sign-in', { exact: true }).waitFor();
  await page.goto(f.origin + '/account/organizations');
  const chips = page.locator('main tbody td:last-child .MuiChip-label');
  await chips.first().waitFor();
  assert(await chips.evaluateAll(nodes => nodes.every(el => el.scrollWidth <= el.clientWidth)));
  await page.locator('main').evaluate(el => { el.scrollTop = el.scrollHeight; });
  if (dir) await page.screenshot({ path: dir + '/roster.png' });
  assert(await chips.first().evaluate(el => {
    const style = getComputedStyle(el.closest('table').parentElement);
    return parseFloat(style.borderTopWidth) && parseFloat(style.borderBottomWidth);
  }));
  const size = page.locator('.MuiDataGrid-footerContainer').getByRole('combobox', { name: 'Rows per page' });
  const nextPage = page.getByRole('button', { name: 'Next page', exact: true });
  const previousPage = page.getByRole('button', { name: 'Previous page', exact: true });
  const firstPage = page.getByRole('button', { name: 'First page', exact: true });
  const loaded = (number, count) => page.getByText('Page ' + number + ' · ' + count + ' on this page', { exact: true }).waitFor();
  const calls = [];
  page.on('request', request => {
    const url = new URL(request.url());
    if (url.pathname.endsWith('/requests/page')) calls.push(url);
  });
  await page.goto(f.origin + '/account/requests');
  await loaded(1, 10);
  assert(await firstPage.isDisabled() && await previousPage.isDisabled());
  const firstBatch = calls.length;
  const viewport = page.locator('.MuiDataGrid-virtualScroller');
  await viewport.evaluate(el => { el.scrollTop = el.scrollHeight; });
  await nextPage.click();
  await loaded(2, 10);
  assert.equal(await viewport.evaluate(el => el.scrollTop), 0);
  assert.equal(calls.length, firstBatch);
  await size.click();
  await page.getByRole('option', { name: '25', exact: true }).click();
  await loaded(1, 25);
  for (const n of [2, 3]) { await nextPage.click(); await loaded(n, 25); }
  assert.equal(calls.length, firstBatch + 1);
  await previousPage.click();
  await loaded(2, 25);
  await size.click();
  await page.getByRole('option', { name: '100', exact: true }).click();
  await loaded(1, 100);
  await nextPage.click();
  await loaded(2, 51);
  assert(await nextPage.isDisabled());
  assert(calls.every(url => !url.searchParams.has('limit')));
  if (dir) {
    await page.locator('main').evaluate(el => { el.scrollTop = el.scrollHeight; });
    await page.screenshot({ path: dir + '/pagination.png', animations: 'disabled' });
  }
  await firstPage.click();
  await loaded(1, 100);
  await size.click();
  await page.getByRole('option', { name: '5', exact: true }).click();
  await loaded(1, 5);
  await nextPage.click();
  await loaded(2, 5);
  await page.getByRole('button', { name: 'In progress only' }).click();
  await loaded(1, 1);
  assert(await firstPage.isDisabled() && await previousPage.isDisabled() && await nextPage.isDisabled());
  const local = await browser.newPage();
  local.setDefaultTimeout(8000);
  await local.route('**/management/duties?*', route => route.fulfill({ json: Array.from({ length: 11 }, (_, i) => ({
    id: crypto.randomUUID(), display_name: 'Person ' + i, state: 'active', login_name: 'demo' + i,
  })) }));
  await local.goto(f.origin + '/login?return=' + encodeURIComponent('/orgs/' + f.department + '/duties'));
  await local.locator('[name=username]').fill(f.manager.login);
  await local.locator('[name=password]').fill(f.manager.password);
  await local.locator('[name=password]').press('Enter');
  await local.getByText('1–10 共 11').waitFor();
  await local.getByRole('button', { name: '下一页', exact: true }).click();
  await local.getByText('11–11 共 11').waitFor();
  await local.getByText('Person 10', { exact: true }).first().waitFor();
  await local.getByRole('combobox', { name: '每页条数' }).click();
  await local.getByRole('option', { name: '25', exact: true }).click();
  await local.getByText('1–11 共 11').waitFor();
  await local.setViewportSize({ width: 320, height: 700 });
  const footer = local.locator('.MuiDataGrid-footerContainer');
  await footer.scrollIntoViewIfNeeded();
  await footer.getByRole('combobox').waitFor();
  if (dir) await local.screenshot({ path: dir + '/narrow-grid.png', animations: 'disabled' });
  assert(await footer.evaluate(el => {
    const area = el.getBoundingClientRect();
    return [...el.querySelectorAll('[role=combobox], button')].every(control => {
      const rect = control.getBoundingClientRect();
      return rect.width && rect.left >= area.left - 1 && rect.right <= area.right + 1 && rect.bottom <= area.bottom + 1;
    });
  }));
  await local.close();
  const cards = [false, true].map((quick, i) => ({
    id: crypto.randomUUID(), name: i ? 'Launch test' : 'Direct test', base_id: '1', base_name: 'Base',
    state: 'active', base_member: true, base_duty: false, session_policy: 'managed', sources: [], available: true, quick_login: quick,
    entry_url: 'https://' + 'site'.repeat(i ? 15 : 1) + '.example.org/',
  }));
  const preview = [...cards, ...cards.map(card => ({ ...card, id: crypto.randomUUID(), name: card.name + ' extended title for compact layout' }))];
  await page.route('**/me/applications', route => route.fulfill({ json: preview }));
  await page.context().route('https://site.example.org/**', route => route.fulfill({ body: 'Direct' }));
  let overviewHeight;
  for (const path of ['/account', '/account/applications']) {
    await page.goto(f.origin + path);
    const direct = page.getByRole('region', { name: 'Direct test', exact: true });
    const quick = page.getByRole('region', { name: 'Launch test', exact: true });
    await quick.waitFor();
    await direct.scrollIntoViewIfNeeded();
    const a = await direct.boundingBox(), b = await quick.boundingBox();
    assert.equal(a.height, b.height);
    if (path === '/account') {
      overviewHeight = a.height;
      const last = await page.getByRole('region', { name: preview[3].name, exact: true }).boundingBox();
      assert.equal(last.y, a.y);
      assert.equal(last.height, a.height);
    }
    else assert(a.height > overviewHeight);
    assert(Math.abs(a.width - b.width) < 1);
    assert(await quick.getByRole('link').last().evaluate(el => el.scrollWidth > el.clientWidth && getComputedStyle(el).textOverflow === 'ellipsis'));
    const title = direct.getByRole('link').first();
    await title.hover();
    assert(await title.evaluate(el => getComputedStyle(el).textDecorationLine === 'none' && getComputedStyle(el, '::before').content === 'none'));
    const tooltip = page.getByRole('tooltip');
    await tooltip.getByText('Quick sign-in unavailable').waitFor();
    const position = await tooltip.boundingBox();
    await direct.hover({ position: { x: 12, y: 20 } });
    await page.waitForFunction(x => Math.abs(document.querySelector('[role=tooltip]').getBoundingClientRect().x - x) > 20, position.x);
    const entry = direct.getByRole('link').last();
    await entry.hover();
    assert(await entry.evaluate(el => getComputedStyle(el).textDecorationLine === 'underline' && getComputedStyle(el, '::before').content === 'none'));
    await quick.hover();
    await tooltip.getByText('Quick sign-in unavailable').waitFor({ state: 'detached' });
    await page.getByRole('tooltip').getByText('Quick sign-in available').waitFor();
    await page.getByRole('tooltip').getByText('Grant sources (1)', { exact: true }).waitFor();
    await page.getByRole('tooltip').getByText('Direct base member', { exact: true }).waitFor();
    await page.waitForFunction(x => document.querySelector('[role=tooltip]').getBoundingClientRect().x > x, a.x + a.width / 2);
    if (dir) await page.screenshot({ animations: 'disabled', path: dir + (path === '/account' ? '/compact.png' : '/cards.png') });
    const pending = page.waitForEvent('popup');
    await direct.getByRole('link', { name: 'Direct test', exact: true }).press('Enter');
    const target = await pending;
    await target.waitForURL(cards[0].entry_url);
    assert.equal(await target.evaluate(() => window.opener), null);
    await target.close();
  }
  const changes = Array.from({ length: 25 }, (_, index) => ({
    id: crypto.randomUUID(), occurred_at: new Date().toISOString(), actor_name: 'Actor ' + index,
    changes: [{ category: 'identity', action: 'profile_employee_number', result: 'changed' }],
  }));
  await page.route('**/v1/profile/audit**', route => {
    const url = new URL(route.request().url());
    const item = changes.find(change => url.pathname.endsWith('/' + change.id));
    return route.fulfill({ json: item ?? (url.searchParams.get('cursor')
      ? { data: changes.slice(0, 2) } : { data: changes, next_cursor: 'next' }) });
  });
  await page.goto(f.origin + '/account/audit');
  const results = page.locator('main ul[tabindex="0"]');
  await page.getByRole('combobox', { name: 'Rows per page' }).click();
  await page.getByRole('option', { name: '25', exact: true }).click();
  await page.getByText('Page 1 · 25 on this page').waitFor();
  assert.equal(await page.locator('.MuiDataGrid-footerContainer').count(), 0);
  if (dir) {
    await page.locator('main').evaluate(el => { el.scrollTop = el.scrollHeight; });
    await page.screenshot({ path: dir + '/plain-list.png', animations: 'disabled' });
  }
  await results.focus();
  await page.keyboard.press('End');
  await page.waitForFunction(() => document.querySelector('main ul[tabindex="0"]').scrollTop > 0);
  await results.getByText(/Actor 24/).click();
  await page.locator('main header').getByRole('link', { name: 'Back to my audit history' }).click();
  await results.waitFor();
  assert(await results.evaluate(el => el.scrollTop > 0));
  await page.getByRole('button', { name: 'Next page' }).click();
  await page.waitForFunction(() => document.querySelectorAll('main ul[tabindex="0"] li').length === 2);
  assert(await results.evaluate(el => el.scrollTop === 0 && el.scrollHeight === el.clientHeight));
  await page.setViewportSize({ width: 360, height: 640 });
  for (const path of ['/account/audit', '/account/applications', '/manual', '/']) {
    await page.goto(f.origin + path);
    await page.waitForLoadState('networkidle');
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), path);
    if (path === '/account/applications') {
      await page.getByRole('button', { name: 'View details for Launch test', exact: true }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByText('Direct base member').waitFor();
      await page.waitForFunction(() => getComputedStyle(document.querySelector('[role=dialog]')).opacity === '1');
      assert(await dialog.evaluate(el => el.getBoundingClientRect().right <= innerWidth && el.scrollWidth <= el.clientWidth));
      if (dir) await page.screenshot({ animations: 'disabled', path: dir + '/mobile-info.png' });
      await page.keyboard.press('Escape');
      await dialog.waitFor({ state: 'hidden' });
    }
    if (path === '/manual') {
      await page.locator('#protocol').waitFor();
      const search = page.getByRole('textbox', { name: 'Search manual' });
      const count = page.locator('[role="search"] [role="status"]');
      await search.fill('SiGn');
      await search.press('Enter');
      assert.match(await count.innerText(), /^2 \/ /);
      await search.press('Shift+Enter');
      assert.match(await count.innerText(), /^1 \/ /);
      await search.fill('[]*missing');
      assert.equal(await count.innerText(), 'No matches');
      await search.press('Escape');
      assert.equal(await search.inputValue(), '');
      assert(!/[一-龥]/.test(await page.locator('article').innerText()));
    }
  }
  const publicPage = await browser.newPage({ viewport: { width: 320, height: 650 } });
  await publicPage.goto(f.origin + '/login');
  await publicPage.getByRole('button', { name: '语言', exact: true }).click();
  await publicPage.getByText('English', { exact: true }).click();
  await publicPage.getByRole('button', { name: 'Sign in', exact: true }).waitFor();
  assert(await publicPage.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
  await publicPage.close();
  await page.evaluate(() => localStorage.setItem('open-auth-locale', 'invalid'));
  await page.reload();
  await page.waitForFunction(() => document.documentElement.lang === 'zh-CN');
} finally {
  if (dir) {
    await page.screenshot({ path: dir + '/final.png' });
    await page.context().tracing.stop({ path: dir + '/tree.zip' });
  }
  await page.context().close();
  await browser.close();
}
