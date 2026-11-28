import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';

const app = readFileSync(new URL('../app.js', import.meta.url), 'utf8');

class Classes {
  values = new Set();
  add(v) {this.values.add(v);}
  remove(v) {this.values.delete(v);}
  toggle(v, flag) {
    if (flag === true) this.values.add(v);
    else if (flag === false) this.values.delete(v);
    else if (this.values.has(v)) this.values.delete(v);
    else this.values.add(v);
  }
  contains(v) {return this.values.has(v);}
}
class Element {
  constructor(name) {
    this.id = name;
    this.dataset = {};
    this.classList = new Classes();
    this.listeners = new Map();
    this.attributes = {};
    this.children = [];
    this.textContent = '';
    this.hidden = false;
    this.disabled = false;
    this.elements = {link: {value: 'private-credential'}};
    this.fields = {};
  }
  addEventListener(name, fn) {
    const values = this.listeners.get(name) || [];
    values.push(fn);
    this.listeners.set(name, values);
  }
  setAttribute(name, value) {this.attributes[name] = value;}
  removeAttribute(name) {delete this.attributes[name];}
  append(...parts) {this.children.push(...parts);}
  replaceChildren(...parts) {this.children = parts;}
  querySelector() {return new Element('submit');}
  scrollIntoView() {}
  reset() {}
  async dispatch(name) {
    const event = {currentTarget: this, preventDefault() {}};
    for (const fn of this.listeners.get(name) || []) await fn(event);
  }
}
function harness({platform = 'windows', profiles = []} = {}) {
  const elements = new Map();
  const element = (key) => {
    if (!elements.has(key)) elements.set(key, new Element(key));
    return elements.get(key);
  };
  const nav = ['home', 'vpn', 'ai', 'shield', 'diagnostics', 'settings'].map(mode => {
    const e = element(mode + 'Mode');
    e.dataset.view = mode;
    return e;
  });
  const go = ['vpn', 'ai', 'shield', 'diagnostics'].map(mode => {
    const e = element('go-' + mode);
    e.dataset.go = mode;
    return e;
  });
  const extraRefresh = element('extraRefresh');
  const document = {
    querySelector: query => element(query.slice(1)),
    querySelectorAll: query => {
      if (query === '[data-view]') return nav;
      if (query === '[data-view],[data-go]') return [...nav, ...go];
      if (query === '[data-refresh]') return [extraRefresh];
      return [];
    },
    getElementById: element,
    createElement: kind => new Element(kind),
    body: element('body')
  };
  const calls = [];
  const handlers = new Map();
  const window = {
    location: {hash: ''},
    scrollTo() {},
    addEventListener: (name, fn) => handlers.set(name, fn)
  };
  const navigator = {
    languages: ['ru-RU'],
    language: 'ru-RU',
    clipboard: {writeText: async () => {}},
    permissions: {query: async () => ({state: 'prompt'})}
  };
  async function fetch(path, options = {}) {
    calls.push({path, options});
    let json;
    switch (path) {
      case '/api/bootstrap': json = {token: 'token-for-tests'}; break;
      case '/api/status': json = {platform, backend: 'wg-quick (Linux)', root: false, profiles}; break;
      case '/api/desktop-shield': json = {platform, mode: 'Sandbox template', networkIsolation: 'Not verified'}; break;
      case '/api/subscription-preview': json = {protocols: {vless: 2}, connected: false}; break;
      default: json = {message: 'OK'};
    }
    return {ok: true, json: async () => json, blob: async () => new Uint8Array(0)};
  }
  class MockFormData {
    constructor(form) {this.values = form.fields;}
    entries() {return Object.entries(this.values);}
  }
  const safeUrl = {createObjectURL: () => 'blob:test', revokeObjectURL() {}};
  const context = {document, window, navigator, fetch, FormData: MockFormData, URL: safeUrl, confirm: () => true, Blob, Intl, console, Date, Object, Number, String};
  runInNewContext(app, context, {filename: 'app.js'});
  const settle = () => new Promise(resolve => setImmediate(resolve));
  return {element, nav, go, fetch, calls, settle, window};
}

test('bootstrap shows real backend state without claiming a verified VPN', async () => {
  const h = harness({platform: 'windows', profiles: [{name: 'office', connected: false, handshakeState: 'inactive'}]});
  await h.settle();
  assert.equal(h.element('homeController').textContent, 'Контроллер отвечает');
  assert.equal(h.element('homeProfiles').textContent, '1');
  assert.equal(h.element('homeOS').textContent, 'WINDOWS');
  assert.equal(h.element('vpnHeroStatus').textContent, 'Нет активного туннеля');
  assert.equal(h.element('profiles').children.length, 1);
  assert.equal(h.element('profiles').children[0].children[1].children[0].disabled, false);
  const apiCalls = h.calls.filter(call => call.path.startsWith('/api/') && call.path !== '/api/bootstrap');
  assert.ok(apiCalls.length >= 2);
  for (const call of apiCalls) assert.equal(call.options.headers['X-Nexus-Token'], 'token-for-tests');
});

test('navigation works for all six screens and deep links', async () => {
  const h = harness();
  await h.settle();
  assert.equal(h.element('currentSection').textContent, 'AI-пространство');
  for (const button of h.nav) {
    await button.dispatch('click');
    const id = button.dataset.view;
    assert.equal(h.element(id + 'View').hidden, false);
    assert.equal(h.window.location.hash, '#' + id);
    assert.equal(button.attributes['aria-current'], 'page');
  }
  await h.go[0].dispatch('click');
  assert.equal(h.element('vpnView').hidden, false);
  assert.equal(h.element('homeView').hidden, true);
});

test('subscription inspection uses consent and retains the masked link for workspace handoff', async () => {
  const h = harness();
  await h.settle();
  const form = h.element('subscriptionForm');
  form.fields = {link: 'https://vpn.example/SECRET', consent: 'on'};
  await form.dispatch('submit');
  const request = h.calls.find(call => call.path === '/api/subscription-preview');
  assert.ok(request);
  assert.equal(request.options.method, 'POST');
  assert.deepEqual(JSON.parse(request.options.body), {link: 'https://vpn.example/SECRET', consent: true, deviceID: false});
  assert.equal(form.elements.link.value, 'private-credential');
  assert.match(h.element('subscriptionResult').textContent, /узлы не проверены/);
  assert.doesNotMatch(h.element('subscriptionResult').textContent, /SECRET/);
});
