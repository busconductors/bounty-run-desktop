// The inline script in index.html sets data-theme before first paint from the
// localStorage mirror. Run it against a fake document and storage.
import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const html = readFileSync(fileURLToPath(new URL('../index.html', import.meta.url)), 'utf8');
const head = html.slice(0, html.indexOf('</head>'));
const inline = [...head.matchAll(/<script(?![^>]*\bsrc=)[^>]*>([\s\S]*?)<\/script>/g)].map((m) => m[1]);

function run(storage) {
  const document = { documentElement: { dataset: {} } };
  vm.runInNewContext(inline[0], { document, localStorage: storage });
  return document.documentElement.dataset.theme;
}
const store = (v) => ({ getItem: (k) => (k === 'br.theme.resolved' ? v : null) });

test('index.html has one inline script in head, before the module script', () => {
  assert.equal(inline.length, 1);
  assert.ok(html.indexOf(inline[0]) < html.indexOf('type="module"'));
});

test('light mirror gives light', () => assert.equal(run(store('light')), 'light'));
test('dark mirror gives dark', () => assert.equal(run(store('dark')), 'dark'));
test('missing mirror gives dark', () => assert.equal(run(store(null)), 'dark'));
test('garbage mirror gives dark', () => {
  for (const v of ['purple', '', 'system', 'LIGHT']) assert.equal(run(store(v)), 'dark');
});
test('throwing localStorage gives dark', () => {
  assert.equal(run({ getItem() { throw new Error('denied'); } }), 'dark');
});
test('missing localStorage object gives dark', () => {
  const document = { documentElement: { dataset: {} } };
  vm.runInNewContext(inline[0], { document });
  assert.equal(document.documentElement.dataset.theme, 'dark');
});
