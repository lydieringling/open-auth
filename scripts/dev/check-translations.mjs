import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

const directory = new URL('../../web/frontend/src/i18n/', import.meta.url);
const files = lang => readdirSync(new URL(lang + '/', directory)).filter(name => name.endsWith('.ts') && name !== 'index.ts').sort();

function entries(value, path = '') {
  if (value !== null && typeof value === 'object') {
    return Object.entries(value).flatMap(([key, child]) => entries(child, path + '.' + key));
  }
  return [path + '=' + [...String(value).matchAll(/{{[^}]+}}/g)].map(match => match[0]).sort().join()];
}

assert.deepEqual(files('en'), files('zh-CN'));
let count = 0;
for (const name of files('en')) {
  const read = async lang => entries((await import(new URL(lang + '/' + name, directory))).default).sort();
  const en = await read('en');
  assert.deepEqual(en, await read('zh-CN'), name);
  count += en.length;
}
console.log('Matched translation keys and placeholders', count);
