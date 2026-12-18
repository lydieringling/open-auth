import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright';

const fixture = JSON.parse(readFileSync(0, 'utf8'));
const origin = fixture.Origin;
const browser = await chromium.launch({ executablePath: process.env.OPEN_AUTH_P04_CHROMIUM || undefined });
const errors = [];
const asButton = (page, name) => page.getByRole('button', { name, exact: true });
const bell = (page) => page.getByRole('button', { name: /^站内消息/ });
const preview = (page) => page.getByRole('dialog', { name: '通知预览' });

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
    await page.waitForURL(origin + destination);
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

try {
  const desk = await login(fixture.Member, 1440);
  const admin = await login(fixture.Admin, 1280, '/system/accounts/' + fixture.MemberID + '?action=hireDate');
  await admin.locator('input[name=hire_date]').fill('2018-06-07');
  await admin.locator('[name=reason]').fill('P08 浏览器验收');
  const save = admin.waitForResponse((response) => response.url().endsWith('/hire-date') && response.request().method() === 'POST');
  await asButton(admin, '保存入职日期').click();
  assert.equal((await save).status(), 200);
  const memberMessage = await waitForMessage(desk, '/v1/management/messages', 'change_hire_date');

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
  await preview(desk).getByRole('link', { name: /入职日期变更/ }).waitFor();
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
    return url.pathname === '/v1/management/messages' && url.searchParams.get('kind') === 'member_change' && response.ok();
  });
  await desk.getByRole('option', { name: '个人信息变更', exact: true }).click();
  assert((await (await filter).json()).data.every((message) => message.kind === 'member_change'));
  await desk.waitForURL(origin + '/account/messages?kind=member_change');
  await desk.getByRole('main').getByRole('link', { name: /入职日期变更/ }).click();
  await asButton(desk, '标记为已读').click();
  await desk.getByRole('main').getByText('已读', { exact: true }).waitFor();
  await desk.waitForFunction(() => document.activeElement?.textContent === '已读');
  await asButton(desk, '站内消息').waitFor();
  await desk.getByRole('link', { name: '查看本人审计记录' }).click();
  await desk.waitForURL(origin + '/account/audit?record=' + memberMessage.activity_id);
  await desk.getByRole('heading', { name: '本人审计详情' }).waitFor();
  await desk.getByRole('main').getByText('2018-06-07', { exact: true }).waitFor();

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
  await memberAudit.getByRole('main').getByText('2018-06-07', { exact: true }).waitFor();

  const scopedAudit = await login(fixture.Admin, 1280, '/system/audit?tab=personal&record=' + fixture.AdminAudit);
  await scopedAudit.getByRole('tab', { name: '本人审计', selected: true }).waitFor();
  const scopedChange = scopedAudit.getByRole('main').getByText('变更后', { exact: true }).locator('..')
    .getByText('P08 管理员本人资料', { exact: true });
  await scopedChange.waitFor();
  await scopedAudit.goto(origin + '/audit?tab=personal&record=' + fixture.AdminAudit);
  await scopedAudit.waitForURL(origin + '/account/audit?record=' + fixture.AdminAudit);
  await scopedChange.waitFor();

  const restrictedMessage = await login(fixture.Cross, 320, '/account?section=messages&message=' + own.id);
  await restrictedMessage.getByRole('main').getByText('P08 跨基地资料', { exact: true }).waitFor();
  const restrictedProfile = await login(fixture.Cross, 320, '/account?view=profile');
  await restrictedProfile.locator('input[name=name]').waitFor();
  await restrictedProfile.reload();
  await restrictedProfile.locator('input[name=name]').waitFor();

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
  assert.deepEqual(errors, []);
  console.log('A02/A05/A06 visible-session polling, desktop and 320px preview, focus and dismissal, read status, personal audit link and cross-base gates passed');
  console.log('R03 both same-name registration IDs are visible in the inbox and audit details');
  console.log('The cross-base account sees the re-enable notice and both states in the linked audit');
  console.log('An anonymous page visit and sign-in preserve the hire-date form, personal and scoped audit details, and restricted message detail');
  console.log('P09 organization search, roster page filter, tree focus and management audit cursor navigation passed');
} finally {
  await browser.close();
}
