import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright';
import { localTimeOptions } from '../src/time/calendar.ts';

const fixture = JSON.parse(readFileSync(0, 'utf8'));
const origin = fixture.origin;
const browser = await chromium.launch({ executablePath: process.env.OPEN_AUTH_P04_CHROMIUM || undefined });
const errors = [];

function heading(page, title) {
  return page.getByRole('heading', { level: 1, name: title, exact: true }).waitFor();
}

function button(page, name) {
  return page.getByRole('button', { name, exact: true });
}

async function visit(page, path, title) {
  const response = await page.goto(origin + path);
  assert.equal(response.status(), 200);
  await heading(page, title);
}

async function login(page, identity, path) {
  await page.goto(origin + '/login');
  await page.locator('input[name=username]').fill(identity.login);
  await page.locator('input[name=password]').fill(identity.password);
  await page.locator('input[name=password]').press('Enter');
  await page.waitForURL(origin + path);
}

async function saveZone(page, selected, phone) {
  const combobox = page.getByRole('combobox', { name: '账户时区' });
  if (phone) await page.locator('input[name=phone]').fill(phone);
  await combobox.fill(selected);
  await page.getByRole('option', { name: selected, exact: true }).click();
  const updated = page.waitForResponse((response) => response.url().endsWith('/v1/management/me/profile') && response.request().method() === 'POST');
  await button(page, '保存资料').click();
  assert.equal((await updated).status(), 200);
  assert.equal((await (await page.request.get(origin + '/v1/management/me')).json()).time_zone, selected);
  if (phone) assert.equal((await (await page.request.get(origin + '/v1/profile')).json()).phone, phone);
}

async function saveProfileField(page, field, value, property) {
  await page.locator('input[name=' + field + ']').fill(value);
  const saved = page.waitForResponse((response) => response.url().endsWith('/v1/management/me/profile') && response.request().method() === 'POST');
  await button(page, '保存资料').click();
  const response = await saved;
  assert.equal(response.status(), 200);
  assert.equal(response.request().postDataJSON().time_zone, undefined);
  const profile = await (await page.request.get(origin + '/v1/profile')).json();
  assert.equal(profile[property], value);
  assert.equal(profile.time_zone, 'Etc/GMT-8');
}

async function assertLayout(page) {
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), 'page overflows its viewport');
}

async function pageAt(width) {
  const context = await browser.newContext({ locale: 'zh-CN', timezoneId: 'Asia/Tokyo', viewport: { width, height: 900 } });
  const page = await context.newPage();
  page.setDefaultTimeout(12000);
  page.on('pageerror', (error) => errors.push(error.message));
  return page;
}

try {
  assert.deepEqual(localTimeOptions('2026-12-09T09:30', 'Asia/Shanghai'), ['2026-12-09T01:30:00.000Z']);
  assert.deepEqual(localTimeOptions('2026-12-08T17:30', 'America/Los_Angeles'), ['2026-12-09T01:30:00.000Z']);
  assert.deepEqual(localTimeOptions('2026-03-08T02:30', 'America/Los_Angeles'), []);
  assert.deepEqual(localTimeOptions('2026-11-01T01:30', 'America/Los_Angeles'), ['2026-11-01T08:30:00.000Z', '2026-11-01T09:30:00.000Z']);

  const narrow = await pageAt(390);
  await visit(narrow, '/manual', '系统手册');
  const toc = narrow.getByRole('navigation', { name: '本页目录' });
  const chapters = ['identity', 'organization', 'applications', 'integration', 'guide', 'protocol'];
  await narrow.locator('article #protocol-应用组织目录').waitFor();
  await button(toc, '展开小节').click();
  await toc.getByRole('link', { name: '处理审批', exact: true }).press('Enter');
  await narrow.waitForFunction(() => document.activeElement?.id === '处理审批');
  await button(toc, '收起小节').click();
  for (const id of chapters) {
    await toc.locator('a[href="/manual#' + id + '"]').press('Enter');
    await narrow.waitForURL(origin + '/manual#' + id);
    await narrow.waitForFunction((id) => document.activeElement?.id === id, id);
    await assertLayout(narrow);
  }
  await narrow.locator('article #protocol-可选快速登录 + p').getByRole('link', { name: '接入指南' }).click();
  await narrow.waitForFunction(() => document.activeElement?.id === 'guide-从我的应用快速登录');
  await narrow.locator('article #guide').getByRole('link').click();
  await narrow.locator('article').getByRole('link', { name: '应用组织目录协议' }).click();
  assert.match(decodeURIComponent(narrow.url()), /\/manual#protocol-应用组织目录$/);
  const guide = Promise.withResolvers();
  await narrow.route('**/v2/public/integration/guide.md', async (route) => {
    await guide.promise;
    await route.continue();
  }, { times: 1 });
  await narrow.reload();
  await heading(narrow, '系统手册');
  await narrow.locator('article #protocol-应用组织目录').waitFor();
  guide.resolve();
  await narrow.locator('article #guide-从我的应用快速登录').waitFor();
  await narrow.evaluate(() => document.fonts.ready);
  await narrow.waitForFunction(() => {
    const top = document.getElementById('protocol-应用组织目录')?.getBoundingClientRect().top;
    const edge = document.querySelector('main header').getBoundingClientRect().bottom;
    const gap = parseFloat(getComputedStyle(document.getElementById('protocol-应用组织目录')).scrollMarginTop);
    return top >= edge - 1 && top <= edge + gap + 1;
  });
  for (const old of ['/onboarding', '/onboarding/guide', '/onboarding/protocol', '/manual/missing',
    '/manual/identity', '/manual/organization', '/manual/applications', '/manual/integration',
    '/manual/integration/guide', '/manual/integration/protocol']) {
    assert.equal((await narrow.request.get(origin + old, { maxRedirects: 0 })).status(), 404);
  }

  await login(narrow, fixture.Cross, '/account/applications');
  await heading(narrow, '我的应用');
  const ownApp = narrow.getByRole('region', { name: 'M3 p07-browser-app', exact: true });
  await ownApp.locator('img[src*="/logo?v="]').evaluate((image) => image.decode());
  await button(ownApp, '收藏 M3 p07-browser-app').click();
  await narrow.reload();
  await button(ownApp, '取消收藏 M3 p07-browser-app').waitFor();
  await button(narrow, '仅看收藏').click();
  assert.equal(await narrow.getByRole('region', { name: 'M3 p07-browser-peer', exact: true }).count(), 0);
  await button(narrow, '清除筛选').click();
  await narrow.getByText('P07 browser second base', { exact: true }).first().waitFor();
  await narrow.getByRole('combobox', { name: '基地' }).click();
  await narrow.getByRole('option', { name: 'P07 browser second base', exact: true }).click();
  await narrow.getByRole('heading', { name: 'M3 p07-browser-peer', exact: true }).waitFor();
  assert.equal(await narrow.getByRole('heading', { name: 'M3 p07-browser-app', exact: true }).count(), 0);
  assert.equal(await narrow.locator('main .MuiAlert-root a, main .MuiAlert-root button').count(), 0);
  await visit(narrow, '/account?view=profile', '我的资料');
  await heading(narrow, '我的资料');
  assert.equal(await narrow.getByRole('link', { name: '修改密码', exact: true }).count(), 0);
  assert.equal(await narrow.getByRole('combobox', { name: '账户时区' }).inputValue(), 'Asia/Shanghai');
  assert(await button(narrow, '展开时区选项').evaluate((indicator) => {
    const input = indicator.closest('.MuiOutlinedInput-root').getBoundingClientRect();
    const control = indicator.getBoundingClientRect();
    return getComputedStyle(indicator).borderTopWidth === '0px' && control.top > input.top && control.bottom < input.bottom;
  }), 'time zone toggle should sit inside the input without a second border');
  await saveProfileField(narrow, 'name', 'P07 browser updated cross', 'display_name');
  await visit(narrow, '/account?view=profile', '我的资料');
  await saveProfileField(narrow, 'phone', '021-5550-4321', 'phone');
  await visit(narrow, '/account?view=profile', '我的资料');
  await saveZone(narrow, 'America/Los_Angeles', '021-5550-1234');
  await narrow.goto(origin + '/credentials/password');
  await narrow.waitForURL(origin + '/account/applications');
  await narrow.goto(origin + '/system');
  await narrow.waitForURL(origin + '/account/applications?notice=restricted');
  await narrow.getByText(/当前受限会话无法打开原页面/).waitFor();
  await narrow.goto(origin + '/account?view=security');
  await narrow.waitForURL(origin + '/account/applications?notice=restricted');
  await assertLayout(narrow);
  await narrow.context().clearCookies();
  await login(narrow, fixture.Reader, '/account');
  await heading(narrow, '个人中心');
  await visit(narrow, '/account/applications', '我的应用');
  await button(ownApp, '收藏 M3 p07-browser-app').waitFor();
  await narrow.context().close();

  const desktop = await pageAt(1440);
  await login(desktop, fixture.Admin, '/system');
  await heading(desktop, '系统概览');
  await visit(desktop, '/system/audit', '审计记录');
  const fieldTops = await desktop.locator('main [name=from], main [name=to], main [name=action], main [name=outcome]')
    .evaluateAll(nodes => nodes.map(node => node.closest('.MuiOutlinedInput-root').getBoundingClientRect().top));
  assert.equal(fieldTops.length, 4);
  assert(Math.max(...fieldTops) - Math.min(...fieldTops) <= 1, 'audit filters should share the same input baseline');
  await desktop.getByRole('tab', { name: '本人审计', exact: true }).click();
  await desktop.getByRole('tabpanel').getByRole('combobox', { name: '记录类别' }).waitFor();
  await desktop.getByRole('tab', { name: '管理审计', exact: true }).click();
  await desktop.locator('input[name=action]').fill('p07_fixed_time');
  await desktop.getByRole('row').filter({ hasText: 'p07_fixed_time' }).getByText(/09:30:00/).waitFor();
  await visit(desktop, '/account?view=profile', '我的资料');
  await saveZone(desktop, 'America/Los_Angeles');
  await visit(desktop, '/system/audit', '审计记录');
  await desktop.locator('input[name=action]').fill('p07_fixed_time');
  await desktop.getByRole('row').filter({ hasText: 'p07_fixed_time' }).getByText(/17:30:00/).waitFor();
  const filter = desktop.waitForRequest((request) => request.url().includes('/v1/management/audit?') &&
    new URL(request.url()).searchParams.get('from') === '2026-12-09T01:30:00.000Z');
  await desktop.locator('input[name=from]').fill('2026-12-08T17:30');
  await filter;
  await desktop.locator('input[name=from]').fill('2026-03-08T02:30');
  await desktop.getByText(/跳过了该时间/).waitFor();

  const app = '/system/registrations/' + fixture.app;
  await visit(desktop, app + '?view=lifecycle', 'M3 p07-browser-app');
  await desktop.getByRole('combobox', { name: '选择操作' }).click();
  const schedule = desktop.getByRole('option', { name: /预约|计划/ });
  await schedule.click();
  await desktop.locator('input[name=close_at]').fill('2027-11-07T01:30');
  await desktop.getByRole('combobox', { name: '选择该时刻的 UTC 偏移' }).click();
  await desktop.getByRole('option', { name: /GMT-8/ }).click();
  await desktop.locator('textarea[name=reason]').fill('P07 browser UTC schedule');
  const scheduled = desktop.waitForResponse((response) => response.url().endsWith('/lifecycle') && response.request().method() === 'POST');
  await desktop.locator('form').getByRole('button', { name: /预约|计划/ }).click();
  assert.equal((await scheduled).status(), 200);
  await visit(desktop, '/account?view=profile', '我的资料');
  await saveZone(desktop, 'UTC');
  await visit(desktop, app + '?view=delivery', 'M3 p07-browser-app');
  await desktop.getByText(/09:30:00/).waitFor();

  await visit(desktop, '/system/accounts/' + fixture.Subject, 'P07 browser roster person');
  const history = desktop.getByRole('region', { name: '直属关系与历史' });
  await history.getByLabel('核对业务日期').fill('2026-02-01');
  await button(history, '查询关系').click();
  await history.getByRole('heading', { name: 'P07 browser former department · 历史关系' }).waitFor();
  await history.getByText('历史样板职位', { exact: true }).waitFor();
  await history.getByText('P07-HISTORY · 历史样板职位', { exact: true }).waitFor();

  const base = '/system/organizations/' + fixture.Base;
  await visit(desktop, base, 'M3 base');
  const dictionary = desktop.getByRole('region', { name: '职位字典' });
  await button(dictionary, '新增职位').click();
  await dictionary.getByLabel('稳定编码').fill('P07-UI');
  await dictionary.getByLabel('职位名称').fill('浏览器样板职位');
  await dictionary.locator('textarea[name=reason]').fill('P07 browser dictionary');
  await button(dictionary, '保存职位').click();
  await dictionary.getByText(/P07-UI.*浏览器样板职位/).waitFor();
  await button(dictionary.getByText(/P07-UI.*浏览器样板职位/).locator('..'), '编辑').click();
  await dictionary.getByLabel('职位名称').fill('已更名样板职位');
  await dictionary.locator('textarea[name=reason]').fill('P07 browser rename');
  await button(dictionary, '保存职位').click();
  await dictionary.getByText(/P07-UI.*已更名样板职位/).waitFor();
  await button(dictionary, '新增职位').click();
  await dictionary.getByLabel('稳定编码').fill('P07-SECOND');
  await dictionary.getByLabel('职位名称').fill('第二个样板职位');
  await dictionary.locator('textarea[name=reason]').fill('P07 browser second position');
  await button(dictionary, '保存职位').click();
  await dictionary.getByText(/P07-SECOND.*第二个样板职位/).waitFor();

  const org = '/system/organizations/' + fixture.Organization;
  const person = org + '/members/' + fixture.Subject;
  await visit(desktop, person, 'P07 browser roster person');
  async function assignPosition(optionName, currentName) {
    await button(desktop, '设置职位标签').click();
    await desktop.getByRole('combobox', { name: '职位标签' }).click();
    await desktop.getByRole('option', { name: optionName }).click();
    await desktop.locator('textarea[name=reason]').fill('P07 browser assignment');
    const saved = desktop.waitForResponse((response) => /\/memberships\/[^/]+\/position$/.test(response.url()) &&
      response.request().method() === 'POST');
    await button(desktop, '保存职位标签').click();
    assert.equal((await saved).status(), 200);
    await desktop.getByRole('combobox', { name: '职位标签' }).waitFor({ state: 'detached' });
    await desktop.getByText(currentName, { exact: true }).waitFor();
  }
  await assignPosition(/P07-UI/, '已更名样板职位');
  await assignPosition(/P07-SECOND/, '第二个样板职位');
  await visit(desktop, base, 'M3 base');
  const searchPosition = dictionary.getByRole('searchbox');
  const second = dictionary.getByText(/P07-SECOND.*第二个样板职位/);
  await searchPosition.fill('p07-second');
  await second.waitFor();
  assert.equal(await dictionary.getByText(/P07-UI/).count(), 0);
  await searchPosition.fill('no-such-position');
  await dictionary.getByText('没有匹配的职位。').waitFor();
  await searchPosition.fill('第二个');
  await second.locator('..').getByText('启用', { exact: true }).waitFor();
  await second.locator('..').getByRole('button', { name: '编辑', exact: true }).click();
  await dictionary.getByRole('checkbox', { name: '启用' }).uncheck();
  await dictionary.locator('textarea[name=reason]').fill('P07 browser disable');
  await button(dictionary, '保存职位').click();
  await second.locator('..').getByText('停用', { exact: true }).waitFor();
  await searchPosition.clear();
  await visit(desktop, person, 'P07 browser roster person');
  await desktop.getByText('第二个样板职位', { exact: true }).waitFor();
  await assignPosition('未标注', '未标注');
  await visit(desktop, org, 'P07 browser department');
  const visibility = desktop.getByRole('region', { name: '直属名单可见性' });
  await button(visibility, '编辑').click();
  await visibility.getByRole('combobox').click();
  await desktop.getByRole('option', { name: '向本基地成员开放' }).click();
  await visibility.locator('textarea[name=reason]').fill('P07 browser visibility');
  await button(visibility, '保存名单可见性').click();
  await visibility.getByText('向本基地成员开放', { exact: true }).waitFor();
  const reader = await pageAt(390);
  await login(reader, fixture.Reader, '/account');
  await visit(reader, '/account/organizations/' + fixture.Organization, '组织浏览');
  await reader.getByRole('link', { name: '查看开放的直属名单', exact: true }).click();
  const rosterItems = reader.getByRole('region', { name: /的直属成员$/ }).getByRole('listitem');
  await reader.getByRole('combobox', { name: '每页条数' }).click();
  await reader.getByRole('option', { name: '50', exact: true }).click();
  await button(reader, '下一页').click();
  await button(reader, '上一页').and(reader.locator('button:enabled')).waitFor();
  await desktop.goto(origin + org + '?action=rename');
  const renamed = 'P07 browser renamed department';
  await desktop.locator('main input[name=name]').fill(renamed);
  await desktop.locator('main textarea[name=reason]').fill('P07 browser stale roster cursor');
  await button(desktop, '保存名称').click();
  await heading(desktop, renamed);
  await reader.evaluate(() => window.dispatchEvent(new Event('focus')));
  await reader.getByText('名单分页已失效，请从第一页重新查看。', { exact: true }).waitFor();
  await button(reader, '从第一页查看').click();
  await button(reader, '下一页').and(reader.locator('button:enabled')).waitFor();
  assert.equal(await rosterItems.count(), 50);
  assert.equal(await button(reader, '上一页').isEnabled(), false);
  await button(visibility, '编辑').click();
  await visibility.getByRole('combobox').click();
  await desktop.getByRole('option', { name: '限现有授权', exact: true }).click();
  await visibility.locator('textarea[name=reason]').fill('P07 browser closed roster');
  await button(visibility, '保存名单可见性').click();
  await visibility.getByText('限现有授权', { exact: true }).waitFor();
  await reader.evaluate(() => window.dispatchEvent(new Event('focus')));
  await reader.getByText('限现有授权', { exact: true }).waitFor();
  assert.equal(await rosterItems.count(), 0);
  await assertLayout(reader);
  await assertLayout(desktop);
  assert.deepEqual(errors, []);
  console.log('A03/A06/A09/A11/A14/A15 real browser verified position lifecycle, roster cursor recovery and closure, restricted navigation, manual bookmarks, and time-zone updates');
} finally {
  await browser.close();
}
