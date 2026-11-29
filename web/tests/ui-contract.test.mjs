import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { Script } from 'node:vm';
const read = (path) => readFileSync(new URL(path, import.meta.url), 'utf8');
const html = read('../index.html');
const script = read('../app.js');
const css = read('../style.css');
const ids = [...html.matchAll(/\bid="([^"]+)"/g)].map((match) => match[1]);

test('JavaScript parses without syntax errors', () => {
  assert.doesNotThrow(() => new Script(script));
});

test('Document has unique IDs and JavaScript references exist', () => {
  assert.equal(new Set(ids).size, ids.length);
  const selectors = [...script.matchAll(/\$\('#([\w-]+)'\)/g)].map((match) => match[1]);
  for (const id of selectors) assert.ok(ids.includes(id), 'Missing DOM node: '+id);
});

test('One workspace entry point contains the masked subscription and connect action', () => {
  assert.equal((html.match(/name="link"/g) || []).length, 1);
  assert.match(html, /name="link" type="password"/);
  assert.match(html, /id="workspaceNext"[^>]+>Подключить/);
  assert.deepEqual([...html.matchAll(/data-tab="(.*?)"/g)].map(m => m[1]), ['vpn','ai','diag','settings']);
  assert.doesNotMatch(css, /url\(['"]?https?:/);
});
