import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { chromium } from 'playwright';

const require = createRequire(import.meta.url);
const fixture = JSON.parse(readFileSync(0, 'utf8'));
const origin = fixture.Origin;
const evidence = process.env.OPEN_AUTH_P04_EVIDENCE;
if (evidence) mkdirSync(evidence, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.OPEN_AUTH_P04_CHROMIUM || undefined });
const errors = [];
const selfPath = '/account?view=personnel';
const personnelPath = '/orgs/personnel';
const asButton = (page, name) => page.getByRole('button', { name, exact: true });
const asTab = (page, name) => page.getByRole('tab', { name, exact: true });
const bell = (page) => page.getByRole('button', { name: /^站内消息/ });
const preview = (page) => page.getByRole('dialog', { name: '通知预览' });
const archiveLinks = (page) => page.locator(`a[href="${selfPath}"], a[href="${personnelPath}"]`);
const sidebar = (page) => page.getByRole('navigation', { name: '主导航' });
const workspaceLink = (page) => sidebar(page).locator(`a[href="${personnelPath}"]`);
const memberName = 'P08 浏览器成员';
const appointmentName = 'P11 operator';
const zone = 'America/New_York';
const filterButton = (page) => page.getByRole('button', { name: /^筛选（已应用/ });
const personnelList = (page) => page.locator('main ul.MuiList-root');
const editorQuery = '?role=' + fixture.EditorGrantID + '&version=1';

async function waitPersonnel(page, child = '', tab) {
  await page.waitForURL(url => url.origin === origin && url.pathname === personnelPath + child &&
    (tab === undefined || url.searchParams.get('tab') === tab));
}

async function assertPersonnelPage(page, child, title) {
  await waitPersonnel(page, child);
  try {
    await page.getByRole('heading', { level: 1, name: title, exact: true }).waitFor();
  } catch (error) {
    console.error('Unexpected personnel subpage', new URL(page.url()).pathname,
      await page.locator('main h1').allTextContents(), await page.locator('main [role=alert]').allTextContents());
    throw error;
  }
  await asButton(page, '刷新').waitFor();
  await asButton(page, '返回').waitFor();
  await page.waitForFunction(() => !document.querySelector('main [inert]'));
  assert(new URL(page.url()).searchParams.has('role'), 'subpage must retain the selected authority');
  assert.equal(await page.locator('#personnel-working-role').count(), 0, 'subpage embeds the role selector');
  assert.equal(await page.getByRole('tablist', { name: '成员档案', exact: true }).count(), 0, 'subpage embeds the workspace tabs');
}

async function openPersonnelTab(page, name, tab) {
  await asTab(page, name).click();
  await waitPersonnel(page, '', tab);
  await page.getByRole('tab', { name, selected: true, exact: true }).waitFor();
}

function queryResponse(page, expected) {
  return page.waitForResponse(resp => {
    if (!resp.url().endsWith('/personnel/query') || resp.request().method() !== 'POST') return false;
    const data = resp.request().postDataJSON();
    return Object.entries(expected).every(([field, value]) => data?.[field] === value);
  });
}

async function login(identity, width, destination) {
  const context = await browser.newContext({ viewport: { width, height: 860 }, locale: 'zh-CN' });
  const page = await context.newPage();
  if (width === 1440) await page.clock.install();
  page.setDefaultTimeout(12_000);
  page.on('pageerror', (error) => errors.push(error.message));
  if (destination) {
    await page.goto(origin + destination);
    await page.getByRole('link', { name: '登录', exact: true }).click();
  } else {
    await page.goto(origin + '/login');
  }
  await page.locator('input[name=username]').fill(identity.login);
  await page.locator('input[name=password]').fill(identity.password);
  await page.locator('input[name=password]').press('Enter');
  if (destination) {
    const target = new URL(destination, origin);
    if (target.pathname === personnelPath || target.pathname.startsWith(personnelPath + '/')) {
      // The initial workspace route receives the verified role and tab after sign-in.
      await page.waitForURL(url => url.origin === origin && url.pathname === target.pathname &&
        [...target.searchParams].every(([key, value]) => url.searchParams.get(key) === value));
    } else await page.waitForURL(origin + destination);
  } else {
    await page.waitForURL((url) => url.origin === origin && !url.pathname.startsWith('/login') && !url.pathname.startsWith('/oidc'));
  }
  await bell(page).waitFor();
  return page;
}

async function waitForMessage(page, endpoint, action) {
  for (let i = 0; i < 25; i++) {
    const response = await page.request.get(origin + endpoint);
    assert.equal(response.status(), 200);
    const { data } = await response.json();
    const message = data.find((row) => row.changes?.some((item) => item.action === action));
    if (message) return message;
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
  assert.fail(`Missing expected member message ${action}`);
}

function observePersonnelRequests(page) {
  const calls = [];
  page.on('request', (request) => {
    const { pathname } = new URL(request.url());
    if (pathname.startsWith('/v1/personnel/')) {
      calls.push({ pathname, method: request.method(), body: request.postDataJSON() });
    }
  });
  return calls;
}

async function noArchiveLinks(page) {
  await page.waitForLoadState('networkidle');
  assert.equal(await archiveLinks(page).count(), 0);
}

async function onlySelfLink(page) {
  const link = page.getByRole('main').getByRole('link', { name: '查看本人档案', exact: true });
  await link.waitFor();
  assert.equal(await link.getAttribute('href'), selfPath);
  assert.equal(await archiveLinks(page).count(), 1);
  assert.equal(await page.locator(`a[href^="${personnelPath}"]`).count(), 0);
  return link;
}

async function setZone(page) {
  await page.goto(origin + '/account?view=profile');
  const input = page.getByRole('combobox', { name: '账户时区' });
  await input.fill(zone);
  await page.getByRole('option', { name: zone, exact: true }).click();
  const [saved] = await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/management/me/profile') && response.request().method() === 'POST'),
    asButton(page, '保存资料').click(),
  ]);
  assert.equal(saved.status(), 200);
  assert.equal(saved.request().postDataJSON().time_zone, zone);
  await page.waitForLoadState('networkidle');
  assert.equal((await (await page.request.get(origin + '/v1/profile')).json()).time_zone, zone);
}

async function checkSelf(page) {
  await page.getByRole('heading', { level: 1, name: '本人档案' }).waitFor();
  await page.getByRole('main').getByText('2018-06-07', { exact: true }).waitFor();
  assert.equal(await page.locator('main form, main input, main textarea, main [role=combobox]').count(), 0,
    'ordinary self personnel records must remain read-only');
}

async function switchLanguage(page, english) {
  await asButton(page, english ? '语言' : 'Language').click();
  await page.getByRole('menuitemradio', { name: english ? 'English' : '简体中文' }).click();
  await page.waitForFunction((lang) => document.documentElement.lang === lang, english ? 'en' : 'zh-CN');
}

async function assertEnglishMain(page) {
  let content = await page.getByRole('main').innerText();
  for (const name of [memberName, 'P11 部门管理员', 'P08 浏览器部门']) {
    content = content.replaceAll(name, '');
  }
  assert(!/\p{Script=Han}/u.test(content), 'unexpected Chinese text in the English personnel interface: ' + content);
}

async function settleLayout(page) {
  await page.evaluate(async () => {
    await document.fonts.ready;
    await new Promise(resolve => requestAnimationFrame(resolve));
    // The shared button theme transitions color when a query finishes or
    // the window changes color mode. Check the settled state, not a frame in
    // the middle of the transition (do not await infinite loading animations).
    await Promise.allSettled(document.getAnimations()
      .filter(animation => animation.effect?.getTiming().iterations !== Infinity)
      .map(animation => animation.finished));
  });
}

async function inspectPersonnel(page, label, widths) {
  const original = page.viewportSize();
  const axe = readFileSync(require.resolve('axe-core/axe.min.js'), 'utf8');
  let layouts = 0;
  let audits = 0;
  try {
    for (const theme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of widths) {
        await page.setViewportSize({ width, height: 840 });
        await page.waitForLoadState('networkidle');
        await settleLayout(page);
        const dimensions = await page.evaluate(() => ({
          width: innerWidth, page: document.documentElement.scrollWidth,
          main: document.querySelector('main').clientWidth, content: document.querySelector('main').scrollWidth,
        }));
        assert(dimensions.page <= width + 1 && dimensions.content <= dimensions.main + 1,
          `${label} overflows at ${width}/${theme}: ${JSON.stringify(dimensions)}`);
        layouts++;
        if (width === widths[0] || width === widths.at(-1)) {
          if (!await page.evaluate(() => Boolean(window.axe))) await page.evaluate(axe);
          const violations = await page.evaluate(async () => (await window.axe.run({
            runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'] },
          })).violations.filter(({ impact }) => impact === 'serious' || impact === 'critical')
            .map(({ id, impact, nodes }) => ({ id, impact, targets: nodes.map(({ target, failureSummary, html }) => ({ target, failureSummary, html })) })));
          assert.deepEqual(violations, [], `${label} accessibility at ${width}/${theme}`);
          audits++;
          if (evidence) await page.screenshot({
            path: join(evidence, `p11-${label}-${width}-${theme}.png`), fullPage: true, animations: 'disabled',
          });
        }
      }
    }
  } finally {
    await page.setViewportSize(original);
    await page.emulateMedia({ colorScheme: 'light' });
  }
  console.log(`P11 ${label}: ${layouts} width/theme samples, ${audits} serious/critical accessibility checks passed`);
}

async function verifyTimeFilter(page) {
  const workingRole = page.locator('#personnel-working-role');
  assert.equal(await workingRole.getAttribute('aria-expanded'), 'true');
  await workingRole.click();
  assert.equal(await workingRole.getAttribute('aria-expanded'), 'false');
  await page.getByRole('combobox', { name: '办理身份', exact: true }).waitFor({ state: 'hidden' });
  await workingRole.click();
  await page.getByRole('combobox', { name: '办理身份', exact: true }).waitFor();
  assert.equal(await filterButton(page).getAttribute('aria-expanded'), 'false');
  await page.locator('input[name=as_of]').waitFor({ state: 'hidden' });
  await filterButton(page).click();
  assert.equal(await filterButton(page).getAttribute('aria-expanded'), 'true');
  assert.equal(await asButton(page, '查询').count(), 0, 'filters must apply on change');
  const time = page.locator('input[name=as_of]');
  await page.getByText('按 ' + zone + ' 解释输入时间', { exact: true }).waitFor();
  const observed = observePersonnelRequests(page);
  await time.fill('2024-03-10T02:30:00');
  await page.getByText(zone + ' 的时钟跳过了该时间，请另选时刻。', { exact: true }).waitFor();
  assert(await time.evaluate((node) => node.validity.customError));
  await time.fill('2024-11-03T01:30:00');
  const offset = page.getByRole('combobox', { name: '选择该时刻的 UTC 偏移' });
  await offset.waitFor();
  assert(await time.evaluate((node) => node.validity.customError), 'ambiguous time must require an explicit offset');
  assert.equal(observed.filter(({ body }) => body?.view === 'people').length, 0,
    'invalid or ambiguous time issued an automatic personnel query');
  await offset.click();
  await page.getByRole('option', { name: /GMT-4/ }).waitFor();
  const [instantQuery] = await Promise.all([
    queryResponse(page, { view: 'people', as_of: '2024-11-03T06:30:00.000Z' }),
    page.getByRole('option', { name: /GMT-5/ }).click(),
  ]);
  assert.equal(instantQuery.status(), 200);
  assert(await time.evaluate((node) => node.validity.valid));
  await page.locator('input[name=from]').fill('2018-06-07');
  const [filtered] = await Promise.all([
    queryResponse(page, { view: 'people', as_of: '2024-11-03T06:30:00.000Z', from: '2018-06-07', to: '2018-06-07' }),
    page.locator('input[name=to]').fill('2018-06-07'),
  ]);
  assert.equal(filtered.status(), 200);
  const input = filtered.request().postDataJSON();
  assert.equal(input.from, '2018-06-07');
  assert.equal(input.to, '2018-06-07');
  await asButton(page, '重置条件').click();
  await page.waitForLoadState('networkidle');
  assert.equal(await time.inputValue(), '');
  assert.equal(await page.locator('input[name=from]').inputValue(), '');
  assert.equal(await page.locator('input[name=to]').inputValue(), '');
}

async function pageSize(page, size) {
  await page.getByRole('combobox', { name: '每页条数', exact: true }).click();
  await page.getByRole('option', { name: String(size), exact: true }).click();
}

async function pageCount(page, number, count) {
  await page.getByText(`第 ${number} 页 · 本页 ${count} 条`, { exact: true }).waitFor();
  assert.equal(await personnelList(page).locator(':scope > li').count(), count);
}

async function assertFiveVisibleRows(page) {
  await page.waitForFunction(() => {
    const list = document.querySelector('main ul.MuiList-root');
    if (!list || list.children.length <= 5) return false;
    const viewport = list.parentElement;
    if (!viewport || viewport.scrollHeight <= viewport.clientHeight || viewport.tabIndex !== 0) return false;
    viewport.scrollTop = 0;
    const bounds = viewport.getBoundingClientRect();
    const fifth = list.children[4].getBoundingClientRect();
    const sixth = list.children[5].getBoundingClientRect();
    return fifth.bottom <= bounds.bottom + 1 && sixth.top >= bounds.bottom - 1;
  });
  // Check that the remaining rows are reachable within the same page.
  const viewport = personnelList(page).locator('..');
  await viewport.press('End');
  await viewport.evaluate(node => { node.scrollTop = node.scrollHeight; });
  await page.waitForFunction(() => {
    const list = document.querySelector('main ul.MuiList-root');
    return list?.lastElementChild?.getBoundingClientRect().bottom <= list?.parentElement?.getBoundingClientRect().bottom + 1;
  });
  await viewport.evaluate(node => { node.scrollTop = 0; });
}

async function verifyPagingBoundaries(page, total) {
  assert.equal(await page.getByRole('combobox', { name: '每页条数', exact: true }).innerText(), '10');
  await pageCount(page, 1, 10);
  await assertFiveVisibleRows(page);
  await pageSize(page, 50);
  await pageCount(page, 1, 50);
  await asButton(page, '下一页').click();
  await pageCount(page, 2, total - 50);
  assert(await asButton(page, '下一页').isDisabled());
  await asButton(page, '上一页').click();
  await pageCount(page, 1, 50);
  await pageSize(page, 100);
  await pageCount(page, 1, total);
  assert(await asButton(page, '下一页').isDisabled());
  await assertFiveVisibleRows(page);
  await pageSize(page, 5);
  await pageCount(page, 1, 5);
  assert(await asButton(page, '首页').isDisabled());
  assert(await asButton(page, '上一页').isDisabled());
  const firstPageRow = await personnelList(page).locator(':scope > li').first().innerText();
  await asButton(page, '下一页').click();
  await pageCount(page, 2, 5);
  assert.notEqual(await personnelList(page).locator(':scope > li').first().innerText(), firstPageRow);
}

async function verifyPeopleAndRequestPagination(page) {
  const search = page.locator('input[name=search]');
  const [filtered] = await Promise.all([
    queryResponse(page, { view: 'people', search: 'P11 page candidate' }),
    search.fill('P11 page candidate'),
  ]);
  assert.equal(filtered.status(), 200);
  await verifyPagingBoundaries(page, fixture.PaginationRows);
  const selection = personnelList(page).getByRole('button').first();
  const rowName = await selection.getAttribute('aria-label');
  await selection.click();
  await page.waitForURL(url => url.pathname.startsWith(personnelPath + '/people/'));
  const detailPath = new URL(page.url()).pathname.slice(personnelPath.length);
  await assertPersonnelPage(page, detailPath, '成员档案详情');
  assert.equal(await page.locator('main form').count(), 0);
  await asButton(page, '返回').click();
  await waitPersonnel(page, '', 'people');
  await pageCount(page, 2, 5);
  assert.equal(await search.inputValue(), 'P11 page candidate');
  assert.equal(await selection.getAttribute('aria-label'), rowName);
  await asButton(page, '首页').click();
  await pageCount(page, 1, 5);
  await pageSize(page, 10);
  await asButton(page, '重置条件').click();
  await pageCount(page, 1, 10);
  await filterButton(page).click();

  await openPersonnelTab(page, '我的档案申请', 'requests');
  await pageCount(page, 1, 10);
  await inspectPersonnel(page, 'requests-list', [320, 1440]);
  await verifyPagingBoundaries(page, fixture.PaginationRows + 1);
  const request = personnelList(page).getByRole('button', { name: '查看申请', exact: true }).first();
  assert(await request.evaluate(node => getComputedStyle(node).borderTopWidth === '0px'), 'request action has an outlined border');
  const requestRow = await request.locator('..').innerText();
  await request.click();
  await page.waitForURL(url => url.pathname.startsWith(personnelPath + '/requests/'));
  const requestPath = new URL(page.url()).pathname.slice(personnelPath.length);
  await assertPersonnelPage(page, requestPath, '档案申请详情');
  assert.equal(await page.locator('main form').count(), 0);
  await asButton(page, '返回').click();
  await waitPersonnel(page, '', 'requests');
  await pageCount(page, 2, 5);
  assert.equal(await request.locator('..').innerText(), requestRow);
  await asButton(page, '首页').click();
  await pageCount(page, 1, 5);
  await pageSize(page, 10);
  await openPersonnelTab(page, '人员查询', 'people');
  console.log('P11 people and request paging (5/10/50/100, sealed 50-row cursor), five-row viewport and detail return passed');
}

async function previewAndSubmit(page) {
  const [previewed] = await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/personnel/preview')),
    asButton(page, '预览影响').click(),
  ]);
  assert.equal(previewed.status(), 200);
  await page.getByRole('heading', { name: '变更影响预览' }).waitFor();
  const [submitted] = await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/personnel/submit')),
    asButton(page, '确认提交复核').click(),
  ]);
  assert.equal(submitted.status(), 200);
  const result = await submitted.json();
  assert.equal(result.state, 'pending');
  await assertPersonnelPage(page, '/requests/' + result.id, '档案申请详情');
  assert.equal(await page.locator('main form').count(), 0, 'submitted detail retained an editing form');
  await page.getByText(/已保存.*待审/).first().waitFor();
  return { preview: previewed.request().postDataJSON(), submit: submitted.request().postDataJSON() };
}

// Submit a second request against the same revision while the first review is open.
async function submitCompetingChange(editor, proposal) {
  const csrf = (await editor.context().cookies(origin)).find(({ name }) => name.endsWith('open_auth_csrf')).value;
  const send = async (action, data) => {
    const response = await editor.request.post(origin + '/v1/personnel/' + action, {
      data, headers: { Origin: origin, 'X-CSRF-Token': csrf, 'Idempotency-Key': randomUUID() },
    });
    assert.equal(response.status(), 200, await response.text());
    return response.json();
  };
  const competing = { ...proposal, request_id: randomUUID(), changes: proposal.changes.map(change => ({ ...change, value: '00ALT' })) };
  const { preview } = await send('preview', competing);
  assert.equal((await send('submit', { ...competing, preview })).state, 'pending');
}

async function rejectConflictingTask(page) {
  await asButton(page, '核对变更前后').click();
  await page.getByRole('alert').filter({ hasText: '无法批准' }).waitFor();
  await page.getByRole('main').getByText(/00ALT/).first().waitFor();
  await asButton(page, '复核申请').click();
  await page.getByRole('combobox', { name: '复核决定' }).click();
  assert.deepEqual(await page.getByRole('option').allTextContents(), ['驳回']);
  await page.getByRole('option', { name: '驳回', exact: true }).click();
  await page.locator('input[name=reason]').fill('Conflict with the approved request');
  await asButton(page, '提交复核决定').click();
  const [result] = await Promise.all([
    page.waitForResponse(response => response.url().endsWith('/personnel/decide')),
    page.getByRole('dialog').getByRole('button', { name: '提交复核决定', exact: true }).click(),
  ]);
  assert.equal(result.status(), 200);
  assert.equal((await result.json()).state, 'rejected');
  await waitPersonnel(page, '', 'tasks');
  await page.getByText('当前没有可复核的申请。', { exact: true }).waitFor();
  console.log('P11 conflicting task remained readable and allowed rejection only');
}

async function approveNext(page, expectedChange, checkLayout = false, beforeApproval) {
  await asButton(page, '核对变更前后').click();
  await page.waitForURL(url => url.pathname.startsWith(personnelPath + '/tasks/'));
  const detailPath = new URL(page.url()).pathname.slice(personnelPath.length);
  await assertPersonnelPage(page, detailPath, '档案申请详情');
  await page.getByRole('main').getByText('变更后', { exact: true }).waitFor();
  await page.getByRole('main').getByText(expectedChange).first().waitFor();
  assert.equal(await page.locator('main form').count(), 0, 'review task detail embeds an editing form');
  await asButton(page, '复核申请').click();
  await assertPersonnelPage(page, detailPath + '/review', '复核申请');
  await page.getByRole('main').getByText(expectedChange).first().waitFor();
  if (checkLayout) await inspectPersonnel(page, 'review', [320, 1440]);
  await beforeApproval?.();
  await page.getByRole('combobox', { name: '复核决定' }).click();
  await page.getByRole('option', { name: '批准', exact: true }).click();
  await page.locator('input[name=reason]').fill('P11 verified');
  await asButton(page, '提交复核决定').click();
  const [decision] = await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/personnel/decide')),
    page.getByRole('dialog').getByRole('button', { name: '提交复核决定', exact: true }).click(),
  ]);
  assert.equal(decision.status(), 200);
  assert.equal((await decision.json()).state, 'effective');
  await waitPersonnel(page, '', 'tasks');
  await page.getByText(/已保存.*已生效/).first().waitFor();
}

async function verifyWithdrawal(page) {
  await asButton(page, '返回').click();
  await waitPersonnel(page, '', 'requests');
  await openPersonnelTab(page, '人员查询', 'people');
  await page.getByRole('button', { name: new RegExp('查看档案 · ' + memberName) }).click();
  await asButton(page, '办理档案变更').click();
  await assertPersonnelPage(page, '/people/' + fixture.MemberID + '/change', '办理档案变更');
  await page.getByRole('combobox', { name: '事项', exact: true }).click();
  await page.getByRole('option', { name: '人员类别', exact: true }).click();
  await page.locator('input[name=value]').fill('P11 withdrawal fixture');
  await asButton(page, '加入本次变更').click();
  await page.locator('input[name=basis]').fill('Synthetic withdrawal');
  await page.locator('textarea[name=reason]').fill('P11 separate withdrawal page');
  const pending = await previewAndSubmit(page);
  const id = pending.submit.request_id;
  await asButton(page, '撤回申请').click();
  await assertPersonnelPage(page, '/requests/' + id + '/withdraw', '撤回申请');
  assert.equal(await page.getByRole('region', { name: '申请内容', exact: true }).count(), 0);
  await page.locator('input[name=reason]').fill('Withdraw through the separate operation page');
  await inspectPersonnel(page, 'withdraw', [320, 1440]);
  await asButton(page, '撤回申请').click();
  const [response] = await Promise.all([
    page.waitForResponse(resp => resp.url().endsWith('/personnel/decide')),
    page.getByRole('dialog').getByRole('button', { name: '撤回申请', exact: true }).click(),
  ]);
  assert.equal(response.status(), 200, await response.text());
  assert.equal(response.request().postDataJSON().decision, 'withdraw');
  assert.equal((await response.json()).state, 'withdrawn');
  await assertPersonnelPage(page, '/requests/' + id, '档案申请详情');
  await page.getByText(/已保存.*已撤回/).first().waitFor();
  assert.equal(await page.locator('main form').count(), 0);
  assert.equal(await asButton(page, '撤回申请').count(), 0);
  console.log('P11 pending request withdrawal uses a dedicated operation page and returns to the read-only result');
}

async function grantDuty(page, account, role, until) {
  const lead = role === 'lead';
  const form = page.getByRole('region', { name: '授权信息', exact: true });
  await form.waitFor();
  assert.equal(await page.getByRole('region', { name: '当前有效职责', exact: true }).count(), 0);
  const fields = form.getByRole('group', { name: '直接获准事项' });
  await form.locator('input[name=account]').fill(account);
  if (lead) {
    await fields.getByRole('checkbox', { name: '应用授权确认' }).check();
    await form.getByRole('group', { name: '可委派事项上限' }).getByRole('checkbox', { name: '正式工号' }).check();
    await form.locator('input[name=until_local]').fill('2090-01-01T12:00:00');
  } else {
    assert.equal(await fields.getByRole('checkbox').count(), 1);
    await fields.getByRole('checkbox', { name: '正式工号' }).check();
  }
  assert.equal(Date.parse(await form.locator('input[name=until]').inputValue()), Date.parse(until));
  await form.locator('textarea[name=reason]').fill('P11 browser duty management');
  await form.getByRole('button', { name: '确认授权', exact: true }).click();
  const [response] = await Promise.all([
    page.waitForResponse((value) => value.url().endsWith('/personnel/grants') && value.request().method() === 'POST'),
    page.getByRole('dialog').getByRole('button', { name: '确认授权', exact: true }).click(),
  ]);
  assert.equal(response.status(), 200, await response.text());
  const result = await response.json();
  const input = response.request().postDataJSON();
  assert.equal(result.state, 'active');
  assert.equal(input.base_id, fixture.BaseID);
  assert.equal(input.account_id, account);
  assert.equal(input.role, role);
  assert.equal(Date.parse(input.until), Date.parse(until));
  assert.deepEqual(input.scope.fields, lead ? ['confirm'] : ['staff']);
  assert.deepEqual(input.scope.delegate, lead ? ['staff'] : []);
  await assertPersonnelPage(page, '/grants/current', '当前有效职责');
  assert.equal(await page.locator('main form').count(), 0);
  await page.getByRole('region', { name: '当前有效职责' }).getByText(result.id, { exact: true }).waitFor();
  return { id: result.id, authority: input.authority_id };
}

async function revokeDuty(page, id, removeLead = false) {
  const list = page.getByRole('region', { name: '当前有效职责' });
  const action = removeLead ? '撤任档案负责人' : '撤销授权';
  const row = list.getByText(id, { exact: true }).locator(`xpath=ancestor::div[.//button[normalize-space(.)="${action}"]][1]`);
  await row.getByRole('button', { name: action, exact: true }).click();
  await assertPersonnelPage(page, '/grants/' + id + '/revoke', action);
  assert.equal(await list.count(), 0);
  await page.getByRole('textbox', { name: '调整原因' }).fill('P11 verified revocation');
  if (removeLead) await inspectPersonnel(page, 'lead-revoke', [320, 1440]);
  await asButton(page, action).click();
  const [response] = await Promise.all([
    page.waitForResponse((value) => value.url().endsWith('/personnel/grants') && value.request().method() === 'POST'),
    page.getByRole('dialog').getByRole('button', { name: action, exact: true }).click(),
  ]);
  assert.equal(response.status(), 200, await response.text());
  assert.equal(response.request().postDataJSON().id, id);
  assert.equal((await response.json()).state, 'revoked');
  await assertPersonnelPage(page, '/grants/current', '当前有效职责');
  await list.getByText(id, { exact: true }).waitFor({ state: 'hidden' });
}

async function enterGrantIssue(page, lead) {
  await page.getByRole('region', { name: lead ? '委派经办与复核职责' : '任免档案负责人' }).waitFor();
  assert.equal(await page.locator('main form').count(), 0);
  await asButton(page, lead ? '新增授权' : '任命档案负责人').click();
  await assertPersonnelPage(page, '/grants/issue', lead ? '委派经办与复核职责' : '任命档案负责人');
}

async function assertDisabledGrantStyle(page) {
  const confirm = asButton(page, '确认授权');
  await confirm.waitFor();
  assert(await confirm.isDisabled());
  for (const theme of ['light', 'dark']) {
    await page.emulateMedia({ colorScheme: theme });
    await settleLayout(page);
    const style = await confirm.evaluate(node => {
      const css = getComputedStyle(node);
      return { image: css.backgroundImage, shadow: css.boxShadow };
    });
    assert.deepEqual(style, { image: 'none', shadow: 'none' }, `disabled authorization retains active styling in ${theme}`);
    if (evidence) await confirm.screenshot({ path: join(evidence, `p11-disabled-confirm-${theme}.png`), animations: 'disabled' });
  }
  await page.emulateMedia({ colorScheme: 'light' });
  await page.locator('main').evaluate(node => { node.scrollTop = 0; });
}

async function assertCopySize(page) {
  const buttons = page.getByRole('region', { name: '当前有效职责' }).getByRole('button', { name: '复制结果编号', exact: true });
  assert(await buttons.count() > 0);
  const bounds = await buttons.first().boundingBox();
  assert(bounds && bounds.width >= 23 && bounds.width <= 27 && bounds.height >= 23 && bounds.height <= 27,
    `copy button is not the compact 24px target: ${JSON.stringify(bounds)}`);
}

async function noDuty(page) {
  await page.getByRole('alert').getByText(/当前账号没有有效的档案办理职责/).waitFor();
  await workspaceLink(page).waitFor({ state: 'hidden' });
  assert.equal(await page.locator('main form').count(), 0);
}

async function verifyOrganizationScopeUnavailable(page, destination) {
  await page.goto(origin + '/orgs/' + fixture.DepartmentID + '/duties?action=change');
  await page.getByRole('heading', { level: 1, name: '无法访问当前范围' }).waitFor();
  const warning = page.getByRole('alert').getByText('此组织没有你的有效管理职责。请选择可履职的组织或返回个人中心。', { exact: true });
  await warning.waitFor();
  const back = page.locator('main header').getByRole('link', { name: '返回', exact: true });
  await back.waitFor();
  assert.equal(await back.getAttribute('href'), destination);
  assert.equal(await page.getByRole('alert').getByRole('link').count(), 0);
  assert.equal(await page.locator('main form').count(), 0);
  await back.click();
  await page.waitForURL(origin + destination);
  console.log('Unauthorized organization duty page returned from its title bar to ' + destination);
}

// Create the complete-mirror fixture after the inbox assertions.
async function sharingRegistration(system) {
  const csrf = (await system.context().cookies(origin)).find(({ name }) => name.endsWith('open_auth_csrf')).value;
  const post = (path, data) => system.request.post(origin + '/v1/management/registrations' + path, {
    data, headers: { Origin: origin, 'X-CSRF-Token': csrf, 'Idempotency-Key': randomUUID() },
  });
  const created = await post('', {
    base_id: fixture.BaseID, app_key: 'p11-browser-policy', name: 'P11 browser sharing', client_id: 'p11-browser-policy',
    audience: 'p11-browser-policy', redirect_uri: origin + '/callback/p11-policy', ttl_seconds: 86400,
    mapping_mode: 'complete', reason: 'P11 browser policy fixture',
  });
  assert.equal(created.status(), 200);
  const { id } = await created.json();
  const directory = await post('/' + id + '/directory', {
    mapping_mode: 'complete', permission: 'mirror', local_accounts: 'maintenance', include_duties: false,
    root_ids: [fixture.BaseID], expected_version: '1', reason: 'P11 browser policy fixture',
  });
  assert.equal(directory.status(), 200, await directory.text());
  return id;
}

async function enterPolicy(page) {
  const read = (field) => page.locator('input[name=read_' + field + ']');
  const subscribe = (field) => page.locator('input[name=sub_' + field + ']');
  const staff = 'staff_number';
  const employment = 'employment_start';
  assert(await subscribe(staff).isDisabled());
  await read(staff).check();
  await subscribe(staff).check();
  await read(staff).uncheck();
  assert(await subscribe(staff).isDisabled() && !await subscribe(staff).isChecked());
  await read(staff).check();
  await read(employment).check();
  await subscribe(employment).check();
  assert(!await subscribe(staff).isChecked());
  await page.locator('textarea[name=hr_purpose]').fill('P11 browser policy');
  for (const label of ['当前档案组织', '历史档案组织（可选）']) {
    const scope = page.getByRole('region', { name: label, exact: true });
    await scope.getByRole('button', { name: '选择组织', exact: true }).click();
    await scope.locator('input[type=checkbox][value="' + fixture.BaseID + '"]').check();
    await scope.getByRole('button', { name: '选择组织', exact: true }).click();
  }
  await page.locator('input[name=hr_from_local]').fill('2024-11-03T02:15:00');
  const historyUntil = page.locator('input[name=hr_until_local]');
  const expires = page.locator('input[name=hr_expires_at_local]');
  await historyUntil.fill('2024-11-03T02:15:00');
  await page.getByText('截止时刻须晚于起点。', { exact: true }).waitFor();
  assert(await historyUntil.evaluate((node) => node.validity.customError));
  await expires.fill('2024-11-04T02:15:00');
  await page.getByText('请选择未来的截止时刻。', { exact: true }).waitFor();
  assert(await expires.evaluate((node) => node.validity.customError));
  await historyUntil.fill('2024-11-04T02:15:00');
  await expires.fill('2089-12-31T12:00:00');
  assert(await historyUntil.evaluate((node) => node.validity.valid));
  assert(await expires.evaluate((node) => node.validity.valid));
  return {
    read: [staff, employment], subscribe: [employment], org_ids: [fixture.BaseID], history_org_ids: [fixture.BaseID],
    from: '2024-11-03T07:15:00.000Z', until: '2024-11-04T07:15:00.000Z',
    expires_at: '2089-12-31T17:00:00.000Z', purpose: 'P11 browser policy',
  };
}

async function verifySharing(lead, system, leadID) {
  const registration = await sharingRegistration(system);
  await asButton(lead, '返回').click();
  await waitPersonnel(lead, '', 'grants');
  await openPersonnelTab(lead, '应用共享确认', 'confirmation');
  assert.equal(await lead.locator('main form').count(), 0);
  await asButton(lead, '确认应用档案共享').click();
  await assertPersonnelPage(lead, '/confirmation', '确认应用档案共享');
  await lead.locator('input[name=registration]').fill(registration);
  await lead.locator('input[name=version]').fill('2');
  const expected = await enterPolicy(lead);
  await inspectPersonnel(lead, 'lead-confirmation', [320, 1440]);
  await switchLanguage(lead, true);
  await lead.getByRole('heading', { name: 'Confirm app access to personnel records' }).waitFor();
  await assertEnglishMain(lead);
  await inspectPersonnel(lead, 'lead-confirmation-en', [320]);
  await switchLanguage(lead, false);
  await asButton(lead, '生成确认 ID').click();
  const [confirmed] = await Promise.all([
    lead.waitForResponse((response) => response.url().endsWith('/personnel/confirm') && response.request().method() === 'POST'),
    lead.getByRole('dialog').getByRole('button', { name: '生成确认 ID', exact: true }).click(),
  ]);
  assert.equal(confirmed.status(), 200, await confirmed.text());
  const confirmation = await confirmed.json();
  assert.equal(confirmation.state, 'confirmed');
  const input = confirmed.request().postDataJSON();
  assert.equal(input.grant_id, leadID);
  assert.equal(input.registration_id, registration);
  assert.equal(input.expected_version, '2');
  assert.deepEqual(input.policy, expected);
  await lead.getByRole('alert').getByText(confirmation.id, { exact: true }).waitFor();

  await system.setViewportSize({ width: 1440, height: 860 });
  await setZone(system);
  await system.goto(origin + '/system/registrations/' + registration + '?view=settings');
  await system.locator('input[name=hr_change]').check();
  await enterPolicy(system);
  await system.locator('input[name=hr_confirmation_id]').fill(confirmation.id);
  await system.locator('textarea[name=reason]').fill('Apply confirmed P11 browser policy');
  await inspectPersonnel(system, 'registration-policy', [320, 1440]);
  await switchLanguage(system, true);
  await system.getByRole('heading', { name: 'Personnel record sharing' }).waitFor();
  await assertEnglishMain(system);
  await inspectPersonnel(system, 'registration-policy-en', [320]);
  await switchLanguage(system, false);
  const [configured] = await Promise.all([
    system.waitForResponse((response) => response.url().endsWith('/registrations/' + registration + '/lifecycle')),
    asButton(system, '保存配置').click(),
  ]);
  assert.equal(configured.status(), 200, await configured.text());
  assert.equal(configured.request().postDataJSON().expected_version, '2');
  assert.deepEqual(configured.request().postDataJSON().streams.personnel, { ...expected, confirmation_id: confirmation.id });
  await system.reload();
  await system.locator('input[name=hr_change]').check();
  assert(await system.locator('input[name=read_staff_number]').isChecked());
  assert(!await system.locator('input[name=sub_staff_number]').isChecked());
  assert(await system.locator('input[name=sub_employment_start]').isChecked());
  assert.equal(Date.parse(await system.locator('input[name=hr_from]').inputValue()), Date.parse(expected.from));
  assert.equal(Date.parse(await system.locator('input[name=hr_until]').inputValue()), Date.parse(expected.until));
  assert.equal(Date.parse(await system.locator('input[name=hr_expires_at]').inputValue()), Date.parse(expected.expires_at));
  console.log('P11 lead confirmation and registration sharing save, invalid time guard, subscription subset and restored UTC policy passed');
}

async function verifyDutyManagement(lead, system) {
  const delegatee = await login(fixture.Delegatee, 1280, personnelPath);
  await noDuty(delegatee);
  assert.equal((await (await delegatee.request.get(origin + '/v1/management/me')).json()).duties?.length ?? 0, 0);
  const owner = await login(fixture.Owner, 1280, personnelPath);
  await workspaceLink(owner).waitFor();
  await verifyOrganizationScopeUnavailable(owner, '/orgs');
  await workspaceLink(owner).click();
  await waitPersonnel(owner);
  const navPaths = await sidebar(owner).locator('a').evaluateAll(nodes => nodes.map(node => new URL(node.href).pathname));
  const orgAudit = navPaths.findIndex(path => path.startsWith('/orgs/') && path.endsWith('/audit'));
  assert(navPaths.indexOf(personnelPath) >= 0 && (orgAudit < 0 || navPaths.indexOf(personnelPath) < orgAudit),
    'personnel sidebar is below organization audit');
  await openPersonnelTab(owner, '档案职责管理', 'grants');
  await enterGrantIssue(owner, false);
  await inspectPersonnel(owner, 'base-duty', [320, 1440]);
  await owner.getByText('按 Asia/Shanghai 解释输入时间', { exact: true }).first().waitFor();
  const until = '2090-01-01T04:00:00.000Z';
  const appointed = await grantDuty(owner, fixture.MemberID, 'lead', until);
  await assertCopySize(owner);
  await inspectPersonnel(owner, 'base-current-grants', [320, 1440]);

  await lead.goto(origin + personnelPath);
  await workspaceLink(lead).waitFor();
  await lead.getByRole('region', { name: '委派经办与复核职责' }).waitFor();
  assert.equal((await (await lead.request.get(origin + '/v1/management/me')).json()).duties?.length ?? 0, 0);
  await enterGrantIssue(lead, true);
  await assertDisabledGrantStyle(lead);
  await inspectPersonnel(lead, 'lead-grants', [320, 1440]);
  const delegated = await grantDuty(lead, fixture.DelegateeID, 'editor', until);
  assert.equal(delegated.authority, appointed.id);
  await asButton(delegatee, '刷新').click();
  await workspaceLink(delegatee).waitFor();
  await asTab(delegatee, '我的档案申请').waitFor();
  assert.equal(await asTab(delegatee, '档案职责管理').count(), 0);
  assert.equal(await asTab(delegatee, '应用共享确认').count(), 0);
  // Enter an authorized detail before revocation, then refresh that exact URL.
  await filterButton(delegatee).click();
  const [person] = await Promise.all([
    queryResponse(delegatee, { view: 'people', search: memberName }),
    delegatee.locator('input[name=search]').fill(memberName),
  ]);
  assert.equal(person.status(), 200);
  await delegatee.getByRole('button', { name: new RegExp('查看档案 · ' + memberName) }).click();
  await assertPersonnelPage(delegatee, '/people/' + fixture.MemberID, '成员档案详情');
  await revokeDuty(lead, delegated.id);
  await asButton(delegatee, '刷新').click();
  await noDuty(delegatee);
  await delegatee.goto(origin + '/account');
  await delegatee.getByRole('main').getByRole('link', { name: '本人档案', exact: true }).waitFor();
  console.log('P11 base duty appointment, restricted lead delegation and revocation, and independent navigation refresh passed');

  await verifySharing(lead, system, appointed.id);
  // Revoking the lead must also remove a further active delegation.
  await asButton(lead, '返回').click();
  await waitPersonnel(lead, '', 'confirmation');
  await openPersonnelTab(lead, '档案职责管理', 'grants');
  await enterGrantIssue(lead, true);
  await grantDuty(lead, fixture.DelegateeID, 'editor', until);
  await delegatee.goto(origin + personnelPath);
  await workspaceLink(delegatee).waitFor();
  await asTab(delegatee, '我的档案申请').waitFor();
  await revokeDuty(owner, appointed.id, true);
  for (const page of [lead, delegatee]) {
    await asButton(page, '刷新').click();
    await noDuty(page);
  }
  await lead.goto(origin + selfPath);
  await checkSelf(lead);
  console.log('P11 base duty lead revocation, cascading delegated role loss and continued self access passed');
}

try {
  const desk = await login(fixture.Member, 1440);
  const memberMessage = await waitForMessage(desk, '/v1/management/messages', 'personnel_effective');

  await desk.bringToFront();
  await desk.waitForFunction(() => !document.hidden);
  const poll = desk.waitForResponse((response) => response.url().endsWith('/v1/management/messages/unread'));
  await desk.clock.fastForward(61_000);
  assert.equal((await (await poll).json()).unread, 1);
  const refreshCount = desk.waitForResponse((response) => response.url().endsWith('/v1/management/messages/unread'));
  const refreshList = desk.waitForResponse((response) => new URL(response.url()).pathname === '/v1/management/messages');
  await bell(desk).press('Enter');
  assert.equal((await refreshCount).status(), 200);
  assert.equal((await refreshList).status(), 200);
  await preview(desk).getByRole('link', { name: /您的档案已更新/ }).waitFor();
  assert.equal((await (await desk.request.get(origin + '/v1/management/messages/' + memberMessage.id)).json()).read_at, undefined);
  await asButton(desk, '关闭通知预览').press('Escape');
  await preview(desk).waitFor({ state: 'hidden' });
  assert(await bell(desk).evaluate((node) => node === document.activeElement));
  await bell(desk).click();
  await preview(desk).waitFor();
  await desk.mouse.click(9, 820);
  await preview(desk).waitFor({ state: 'hidden' });
  assert(await bell(desk).evaluate((node) => node === document.activeElement));
  await bell(desk).click();
  await preview(desk).waitFor();
  await bell(desk).click();
  await desk.waitForURL(origin + '/account/messages');
  await desk.getByRole('combobox', { name: '消息类型' }).click();
  const filter = desk.waitForResponse((response) => {
    const url = new URL(response.url());
    return url.pathname === '/v1/management/messages' && url.searchParams.get('kind') === 'personnel' && response.ok();
  });
  await desk.getByRole('option', { name: '成员档案', exact: true }).click();
  assert((await (await filter).json()).data.every((message) => message.kind === 'personnel'));
  await desk.waitForURL(origin + '/account/messages?kind=personnel');
  await desk.getByRole('main').getByRole('link', { name: /您的档案已更新/ }).click();
  await desk.getByRole('main').getByText('您的档案已更新', { exact: true }).first().waitFor();
  await onlySelfLink(desk);
  await asButton(desk, '标记为已读').click();
  await desk.getByRole('main').getByText('已读', { exact: true }).waitFor();
  await desk.waitForFunction(() => document.activeElement?.textContent === '已读');
  await asButton(desk, '站内消息').waitFor();
  await desk.getByRole('link', { name: '查看本人审计记录' }).click();
  await desk.waitForURL(origin + '/account/audit?record=' + memberMessage.activity_id);
  await desk.getByRole('heading', { name: '本人审计详情' }).waitFor();
  await desk.getByRole('main').getByText('您的档案已更新', { exact: true }).first().waitFor();

  await desk.goto(origin + '/account/messages/' + fixture.PermissionMessage);
  for (const id of fixture.RegistrationIDs) await desk.getByText(id, { exact: true }).waitFor();
  await desk.getByRole('link', { name: '查看本人审计记录' }).click();
  await desk.getByRole('heading', { name: '本人审计详情' }).waitFor();
  for (const id of fixture.RegistrationIDs) await desk.getByText(id, { exact: true }).waitFor();

  const narrow = await login(fixture.Cross, 320);
  const own = await waitForMessage(narrow, '/v1/profile/messages', 'profile_display_name');
  await bell(narrow).click();
  await preview(narrow).getByRole('link', { name: /显示名变更/ }).waitFor();
  const bounds = await preview(narrow).boundingBox();
  assert(bounds && bounds.x >= 0 && bounds.x + bounds.width <= 321, 'preview does not fit the narrow viewport');
  await preview(narrow).getByRole('link', { name: '查看全部消息' }).click();
  await narrow.waitForURL(origin + '/account?section=messages');
  await narrow.getByRole('main').getByRole('link', { name: /显示名变更/ }).click();
  await narrow.waitForURL(origin + '/account?section=messages&message=' + own.id);
  await asButton(narrow, '标记为已读').click();
  await narrow.getByRole('main').getByText('已读', { exact: true }).waitFor();
  await narrow.getByRole('link', { name: '查看本人审计记录' }).click();
  await narrow.waitForURL(origin + '/account/audit?record=' + own.activity_id);
  await narrow.getByRole('heading', { name: '本人审计详情' }).waitFor();

  const recovered = await waitForMessage(narrow, '/v1/profile/messages', 'change_account_status');
  await bell(narrow).click();
  await preview(narrow).getByRole('link', { name: /账号状态变更/ }).click();
  await narrow.waitForURL(origin + '/account?section=messages&message=' + recovered.id);
  await narrow.getByRole('main').getByText('已停用', { exact: true }).waitFor();
  await narrow.getByRole('main').getByText('有效', { exact: true }).waitFor();
  await narrow.getByRole('link', { name: '查看本人审计记录' }).click();
  await narrow.getByRole('heading', { name: '本人审计详情' }).waitFor();
  await narrow.getByRole('main').getByText('已停用', { exact: true }).waitFor();
  await narrow.getByRole('main').getByText('有效', { exact: true }).waitFor();
  assert.equal((await narrow.request.get(origin + '/v1/management/messages')).status(), 403);
  assert.equal((await narrow.request.get(origin + '/v1/management/accounts')).status(), 403);
  await narrow.goto(origin + '/account/messages');
  await narrow.waitForURL(origin + '/account/applications?notice=restricted');

  const memberAudit = await login(fixture.Member, 1440, '/account/audit?record=' + memberMessage.activity_id);
  await memberAudit.getByRole('heading', { name: '本人审计详情' }).waitFor();
  await memberAudit.getByRole('main').getByText('您的档案已更新', { exact: true }).first().waitFor();
  const auditSelfLink = await onlySelfLink(memberAudit);
  const memberCalls = observePersonnelRequests(memberAudit);
  await auditSelfLink.click();
  await memberAudit.waitForURL(origin + selfPath);
  await checkSelf(memberAudit);
  await memberAudit.goto(origin + '/account');
  await memberAudit.getByRole('main').getByRole('link', { name: '本人档案', exact: true }).press('Enter');
  await memberAudit.waitForURL(origin + selfPath);
  await checkSelf(memberAudit);
  assert.equal(await sidebar(memberAudit).locator(`a[href="${selfPath}"], a[href="${personnelPath}"]`).count(), 0);
  await memberAudit.goto(origin + '/account?view=security');
  await memberAudit.locator('main h1').waitFor();
  await noArchiveLinks(memberAudit);
  await setZone(memberAudit);
  await memberAudit.getByRole('main').getByRole('link', { name: '查看本人档案', exact: true }).click();
  await memberAudit.waitForURL(origin + selfPath);
  await checkSelf(memberAudit);
  await switchLanguage(memberAudit, true);
  await memberAudit.getByRole('heading', { level: 1, name: 'My personnel record' }).waitFor();
  await memberAudit.getByText('2018-06-07', { exact: true }).waitFor();
  await assertEnglishMain(memberAudit);
  await switchLanguage(memberAudit, false);
  await memberAudit.goto(origin + personnelPath);
  await memberAudit.getByRole('alert').getByText(/当前账号没有有效的档案办理职责/).waitFor();
  await noArchiveLinks(memberAudit);
  assert.equal(await workspaceLink(memberAudit).count(), 0);
  assert.equal(await memberAudit.locator('main form').count(), 0);
  await memberAudit.goto(origin + personnelPath + '/people/' + fixture.MemberID + '/change' + editorQuery);
  await memberAudit.getByRole('alert').getByText(/原办理身份已失效|当前账号没有有效的档案办理职责/).first().waitFor();
  await noDuty(memberAudit);
  assert(memberCalls.some(({ body }) => body?.view === 'self'));
  assert(memberCalls.every(({ pathname, method, body }) => (
    pathname === '/v1/personnel/workspace' && method === 'GET' ||
    pathname === '/v1/personnel/query' && body?.view === 'self' && !body.grant_id && !body.duty_id
  )), 'ordinary account invoked extra personnel workflow APIs');
  await verifyOrganizationScopeUnavailable(memberAudit, '/account');
  await memberAudit.goto(origin + selfPath);
  await checkSelf(memberAudit);

  const editor = await login(fixture.Editor, 1280, personnelPath);
  await workspaceLink(editor).waitFor();
  assert.equal((await (await editor.request.get(origin + '/v1/management/me')).json()).duties?.length ?? 0, 0);
  await editor.getByRole('heading', { name: '人员与核验状态', exact: true }).waitFor();
  await setZone(editor);
  await workspaceLink(editor).click();
  await waitPersonnel(editor, '', 'people');
  await editor.getByRole('heading', { name: '人员与核验状态', exact: true }).waitFor();
  await editor.setViewportSize({ width: 320, height: 840 });
  await editor.reload();
  await editor.locator('#personnel-working-role').waitFor();
  assert.equal(await editor.locator('#personnel-working-role').getAttribute('aria-expanded'), 'false');
  assert.equal(await filterButton(editor).getAttribute('aria-expanded'), 'false');
  await pageCount(editor, 1, 10);
  if (evidence) {
    await settleLayout(editor);
    await editor.screenshot({ path: join(evidence, 'p11-collapsed-default-320-light.png'), fullPage: true, animations: 'disabled' });
  }
  await editor.setViewportSize({ width: 1280, height: 860 });
  await editor.reload();
  await editor.getByRole('heading', { name: '人员与核验状态', exact: true }).waitFor();
  await verifyTimeFilter(editor);
  await verifyPeopleAndRequestPagination(editor);
  await switchLanguage(editor, true);
  await editor.getByRole('heading', { name: 'People and verification status', exact: true }).waitFor();
  await editor.getByRole('combobox', { name: 'Working role' }).waitFor();
  await assertEnglishMain(editor);
  await switchLanguage(editor, false);
  await inspectPersonnel(editor, 'editor-list', [320, 900, 1440]);
  await filterButton(editor).click();
  const [found] = await Promise.all([
    queryResponse(editor, { view: 'people', search: memberName }),
    editor.locator('input[name=search]').fill(memberName),
  ]);
  assert.equal(found.status(), 200);
  await editor.getByRole('button', { name: new RegExp('查看档案 · ' + memberName) }).click();
  await assertPersonnelPage(editor, '/people/' + fixture.MemberID, '成员档案详情');
  await editor.getByRole('main').getByText('2018-06-07', { exact: true }).first().waitFor();
  assert.equal(await editor.locator('main form').count(), 0);
  await inspectPersonnel(editor, 'person-detail', [320, 1440]);
  await editor.setViewportSize({ width: 320, height: 840 });
  const revisionButton = asButton(editor, '查阅修订');
  assert(await revisionButton.evaluate(node => getComputedStyle(node).whiteSpace === 'nowrap' && node.scrollWidth <= node.clientWidth + 1),
    'history action text wraps or overflows');
  await editor.setViewportSize({ width: 1280, height: 860 });
  await revisionButton.click();
  const historyPath = '/people/' + fixture.MemberID + '/history';
  await assertPersonnelPage(editor, historyPath, '查阅修订');
  assert.equal(await asButton(editor, '办理档案变更').count(), 0);
  await editor.locator('input[name=revision]').fill('1');
  const [revision] = await Promise.all([
    queryResponse(editor, { view: 'history', person_id: fixture.MemberID, revision: '1' }),
    asButton(editor, '查阅修订').click(),
  ]);
  assert.equal(revision.status(), 200);
  await editor.waitForURL(url => url.searchParams.get('revision') === '1');
  await editor.getByRole('main').getByText('2018-06-07', { exact: true }).first().waitFor();
  await inspectPersonnel(editor, 'person-history', [320, 1440]);
  // The actual role/version/record parameters must survive an anonymous login
  // return and a full reload on a child page.
  const deepLink = new URL(editor.url());
  const editorDeep = await login(fixture.Editor, 1280, deepLink.pathname + deepLink.search);
  await assertPersonnelPage(editorDeep, historyPath, '查阅修订');
  await editorDeep.reload();
  await editorDeep.getByRole('main').getByText('2018-06-07', { exact: true }).first().waitFor();
  assert.equal(new URL(editorDeep.url()).searchParams.get('revision'), '1');
  await editorDeep.context().close();
  await asButton(editor, '返回').click();
  await assertPersonnelPage(editor, '/people/' + fixture.MemberID, '成员档案详情');
  await asButton(editor, '办理档案变更').click();
  await assertPersonnelPage(editor, '/people/' + fixture.MemberID + '/change', '办理档案变更');
  assert.equal(await asButton(editor, '查阅修订').count(), 0);
  console.log('P11 personal entry, independent workbench entry, read-only and DST filter passed');
  const scopedAudit = await login(fixture.Admin, 1280, '/system/audit?tab=personal&record=' + fixture.AdminAudit);
  await scopedAudit.getByRole('tab', { name: '本人审计', selected: true }).waitFor();
  const scopedChange = scopedAudit.getByRole('main').getByText('变更后', { exact: true }).locator('..')
    .getByText('P08 管理员本人资料', { exact: true });
  await scopedChange.waitFor();
  await scopedAudit.goto(origin + '/audit?tab=personal&record=' + fixture.AdminAudit);
  await scopedAudit.waitForURL(origin + '/account/audit?record=' + fixture.AdminAudit);
  await scopedChange.waitFor();
  const adminCalls = observePersonnelRequests(scopedAudit);
  for (const path of ['/account', '/account?view=profile']) {
    await scopedAudit.goto(origin + path);
    await scopedAudit.locator('main h1').waitFor();
    await noArchiveLinks(scopedAudit);
  }
  await scopedAudit.goto(origin + '/system/accounts/' + fixture.MemberID);
  await scopedAudit.getByRole('heading', { name: /P08 浏览器部门.*在册/ }).waitFor();
  await noArchiveLinks(scopedAudit);
  assert.equal(await scopedAudit.getByRole('link', { name: '提报任职', exact: true }).count(), 0);
  for (const path of [selfPath, personnelPath, personnelPath + '/people/' + fixture.MemberID + '/change' + editorQuery]) {
    await scopedAudit.goto(origin + path);
    await scopedAudit.getByRole('alert').getByText('当前账号无法访问成员档案。你可以返回个人中心。', { exact: true }).waitFor();
    await noArchiveLinks(scopedAudit);
  }
  assert.deepEqual(adminCalls, [], 'system administrator invoked personnel workflow APIs');

  const restrictedMessage = await login(fixture.Cross, 320, '/account?section=messages&message=' + own.id);
  await restrictedMessage.getByRole('main').getByText('P08 跨基地资料', { exact: true }).waitFor();
  const restrictedProfile = await login(fixture.Cross, 320, '/account?view=profile');
  await restrictedProfile.locator('input[name=name]').waitFor();
  await restrictedProfile.reload();
  await restrictedProfile.locator('input[name=name]').waitFor();
  const crossCalls = observePersonnelRequests(restrictedProfile);
  await noArchiveLinks(restrictedProfile);
  for (const path of [selfPath, personnelPath, personnelPath + '/people/' + fixture.MemberID + '/change' + editorQuery]) {
    await restrictedProfile.goto(origin + path);
    await restrictedProfile.waitForURL(origin + '/account/applications?notice=restricted');
    await restrictedProfile.locator('main h1').waitFor();
    await noArchiveLinks(restrictedProfile);
  }
  assert.deepEqual(crossCalls, [], 'cross-base account invoked personnel workflow APIs');
  console.log('P11 ordinary, cross-base and system administrator personnel permissions passed');

  const directory = await login(fixture.Member, 320, '/account/organizations');
  const organization = origin + '/account/organizations/' + fixture.DepartmentID;
  await directory.getByRole('searchbox', { name: '搜索组织名称或 ID' }).fill('P08 浏览器部门');
  await directory.getByRole('button', { name: new RegExp(fixture.DepartmentID) }).click();
  await directory.waitForURL(organization);
  const rosterSearch = directory.getByRole('searchbox', { name: '在本页按显示名筛选' });
  await rosterSearch.fill('P08 浏览器成员');
  await directory.getByText(/本页 \d+ 人，显示 1 人/).waitFor();
  await asButton(directory, '返回组织树').click();
  await asButton(directory, '定位我的组织').click();
  await directory.getByRole('button', { name: /P08 浏览器部门/ }).click();
  await directory.waitForFunction((name) => document.activeElement?.getAttribute('role') === 'treeitem' &&
    document.activeElement?.textContent?.includes(name), 'P08 浏览器部门');
  await asButton(directory, '打开组织详情').click();
  await rosterSearch.waitFor();

  await scopedAudit.goto(origin + '/system/audit');
  await scopedAudit.locator('input[name=action]').fill('p09_audit_page_fixture');
  await scopedAudit.getByRole('gridcell', { name: '未识别的操作（p09_audit_page_fixture）', exact: true }).first().waitFor();
  const size = scopedAudit.locator('.MuiDataGrid-footerContainer').getByRole('combobox', { name: /每页条数/ });
  await scopedAudit.getByText('第 1 页 · 本页 10 条').waitFor();
  assert.equal(await size.innerText(), '10');
  await asButton(scopedAudit, '下一页').click();
  await scopedAudit.getByText('第 2 页 · 本页 10 条').waitFor();
  await asButton(scopedAudit, '首页').click();
  await scopedAudit.getByText('第 1 页 · 本页 10 条').waitFor();
  await size.click();
  await scopedAudit.getByRole('option', { name: '50', exact: true }).click();
  await scopedAudit.getByText('已载入 50 条审计记录', { exact: true }).waitFor();
  await scopedAudit.setViewportSize({ width: 1024, height: 430 });
  const grid = scopedAudit.getByRole('grid');
  await grid.locator('.MuiDataGrid-row').nth(4).waitFor();
  await scopedAudit.waitForFunction(() => {
    const viewport = document.querySelector('.MuiDataGrid-virtualScroller');
    const fifth = document.querySelectorAll('.MuiDataGrid-row')[4];
    const bar = document.querySelector('.MuiDataGrid-scrollbar--horizontal');
    return fifth && fifth.getBoundingClientRect().bottom <= viewport.getBoundingClientRect().bottom - (bar?.offsetHeight ?? 0) + 1;
  });
  await asButton(scopedAudit, '下一页').click();
  await scopedAudit.getByText('已载入 1 条审计记录', { exact: true }).waitFor();
  await asButton(scopedAudit, '上一页').click();
  await scopedAudit.getByText('已载入 50 条审计记录', { exact: true }).waitFor();
  await size.click();
  await scopedAudit.getByRole('option', { name: '100', exact: true }).click();
  await scopedAudit.getByText('第 1 页 · 本页 51 条').waitFor();
  assert(await asButton(scopedAudit, '下一页').isDisabled());
  await editor.getByRole('combobox', { name: '事项', exact: true }).click();
  await editor.getByRole('option', { name: '正式工号', exact: true }).click();
  await editor.locator('input[name=value]').fill('00P11');
  assert.equal(await editor.locator('input[name=from]').inputValue(), '2018-06-07');
  await asButton(editor, '加入本次变更').click();
  await editor.locator('input[name=basis]').fill('P11 browser fixture');
  await editor.locator('textarea[name=reason]').fill('P11 browser test');
  await editor.locator('input[name=effective]').fill('2024-11-03T02:15:00');
  await inspectPersonnel(editor, 'editor-draft', [320, 1440]);
  const staff = await previewAndSubmit(editor);
  for (const payload of [staff.preview, staff.submit]) {
    assert.equal(payload.effective_at, '2024-11-03T07:15:00.000Z');
    const change = payload.changes.find((entry) => entry.kind === 'staff');
    assert.equal(change.from, '2018-06-07');
    assert.equal(change.value, '00P11');
  }
  const reviewer = await login(fixture.Reviewer, 1280, personnelPath);
  await workspaceLink(reviewer).waitFor();
  assert.equal((await (await reviewer.request.get(origin + '/v1/management/me')).json()).duties?.length ?? 0, 0);
  await approveNext(reviewer, /00P11/, true, () => submitCompetingChange(editor, staff.preview));
  await rejectConflictingTask(reviewer);
  await memberAudit.reload();
  await memberAudit.getByText(/00P11/).first().waitFor();
  await verifyWithdrawal(editor);

  const manager = await login(fixture.Manager, 1280, '/orgs/' + fixture.DepartmentID + '/members/' + fixture.MemberID);
  const managerMe = await (await manager.request.get(origin + '/v1/management/me')).json();
  assert.deepEqual(managerMe.duties.map((duty) => duty.organization_id), [fixture.DepartmentID]);
  const propose = manager.getByRole('main').getByRole('link', { name: '提报任职', exact: true });
  await propose.waitFor();
  assert.equal(await propose.count(), 1);
  await propose.press('Enter');
  await assertPersonnelPage(manager, '/people/' + fixture.MemberID + '/position', '提报任职');
  await manager.getByRole('combobox', { name: '事项', exact: true }).click();
  assert.deepEqual(await manager.getByRole('option').allTextContents(), ['任职']);
  await manager.getByRole('option', { name: '任职', exact: true }).click();
  await manager.getByRole('combobox', { name: '直属关系', exact: true }).click();
  const relations = await manager.getByRole('option').allTextContents();
  assert.equal(relations.filter((text) => text !== '—').length, 1, 'position task exposes a relation outside the direct duty');
  await manager.getByRole('option', { name: /P08 浏览器部门/ }).click();
  await manager.getByRole('combobox', { name: '职位', exact: true }).click();
  await manager.getByRole('option', { name: 'P11-FIX · ' + appointmentName, exact: true }).click();
  assert(await manager.getByRole('checkbox', { name: '使用直属关系的实际开始时刻' }).isChecked());
  await asButton(manager, '加入本次变更').click();
  await manager.locator('input[name=basis]').fill('Appointment fixture');
  await manager.locator('textarea[name=reason]').fill('P11 direct duty proposal');
  const appointment = await previewAndSubmit(manager);
  const position = appointment.submit.changes[0];
  assert.equal(appointment.submit.person_id, fixture.MemberID);
  assert.equal(appointment.submit.org_id, fixture.DepartmentID);
  assert(appointment.submit.duty_id && position.membership_id);
  assert.equal(position.org_id, fixture.DepartmentID);
  assert.equal(position.position_id, fixture.PositionID);
  await reviewer.reload();
  await approveNext(reviewer, new RegExp(appointmentName));
  await memberAudit.reload();
  await memberAudit.getByText(new RegExp(appointmentName)).first().waitFor();
  await memberAudit.getByText('2018-06-07', { exact: true }).waitFor();
  const displayedStart = await memberAudit.evaluate(({ instant, timeZone }) => new Intl.DateTimeFormat('zh-CN', {
    timeZone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
    timeZoneName: 'shortOffset',
  }).format(new Date(instant)), { instant: position.from, timeZone: zone });
  assert((await memberAudit.getByRole('main').innerText()).includes(displayedStart));
  await inspectPersonnel(memberAudit, 'self', [320, 390, 600, 900, 1440]);
  console.log('P11 editor and direct organization submissions, reviewer impact and approval, UTC and pure date checks, and self refresh passed');
  await verifyDutyManagement(memberAudit, scopedAudit);
  assert.deepEqual(errors, []);
  console.log('A02/A05/A06 visible-session polling, desktop and 320px preview, focus and dismissal, read status, personal audit link and cross-base gates passed');
  console.log('R03 both same-name registration IDs are visible in the inbox and audit details');
  console.log('The cross-base account sees the re-enable notice and both states in the linked audit');
  console.log('An anonymous page visit and sign-in preserve personnel activity, personal and scoped audit details, and restricted message detail');
  console.log('P09 organization search, roster page filter, tree focus and management audit cursor navigation passed');
} finally {
  await browser.close();
}
