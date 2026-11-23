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

test('Every section has a navigable view', () => {
  for (const mode of ['home', 'vpn', 'ai', 'shield', 'diagnostics', 'settings']) {
    assert.match(html, new RegExp('data-view="'+mode+'"'));
    assert.match(html, new RegExp('id="'+mode+'View"'));
  }
  assert.match(script, /switchMode\(mode\)/);
  assert.match(script, /hashchange/);
});

test('Document has unique IDs and JavaScript references exist', () => {
  assert.equal(new Set(ids).size, ids.length);
  const selectors = [...script.matchAll(/\$\('#([\w-]+)'\)/g)].map((match) => match[1]);
  for (const id of selectors) assert.ok(ids.includes(id), 'Missing DOM node: '+id);
});

test('Critical existing VPN features remain wired', () => {
  for (const id of ['subscriptionForm', 'subscriptionResult', 'importForm', 'createForm', 'profiles', 'serverConf', 'desktopWSB', 'desktopRefresh', 'privacyTimeZone']) {
    assert.ok(ids.includes(id), id);
  }
  for (const route of ['/api/status', '/api/connect', '/api/disconnect', '/api/pairs', '/api/profiles', '/api/subscription-preview', '/api/desktop-shield/windows-template']) {
    assert.ok(script.includes(route), 'Missing real endpoint: '+route);
  }
});

test('Preview limitations are clear and no misleading success status is hard-coded', () => {
  assert.match(html, /не реализованы/);
  assert.match(html, /не подтверждает/);
  assert.match(html, /в разработке/i);
  assert.match(html, /name="consent" type="checkbox" required/);
  assert.match(html, /name="link" type="password"/);
  assert.doesNotMatch(html, /412 Мбит|Утечки не обнаружены|100% защищено/);
  assert.doesNotMatch(css, /url\(['"]?https?:/);
});


test('Reference design uses shared scenery and built-in vector navigation icons', () => {
  assert.match(html, /id="nx-mountains"/);
  assert.equal([...html.matchAll(/href="#nx-mountains"/g)].length, 6);
  for (const icon of ['home', 'shield', 'sparkles', 'box', 'activity', 'settings']) {
    assert.match(html, new RegExp('id="nx-'+icon+'"'));
    assert.match(html, new RegExp('href="#nx-'+icon+'"'));
  }
  assert.match(css, /\.scene-heading/);
  assert.match(css, /\.nav-svg/);
  assert.doesNotMatch(html, /src="https?:\/\//);
});
