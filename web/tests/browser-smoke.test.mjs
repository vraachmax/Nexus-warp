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
      case '/api/desktop-space':
        if (JSON.parse(options.body).action === 'connect') {
          return {ok:false,json:async () => ({error:'Достигнут лимит устройств'})};
        }
        json = {connected:false,saved:false,prepared:false};
        break;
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

test('Connection uses the workspace endpoint and reports a provider rejection inline', async () => {
  const h = harness();
  await h.settle();
  const form = h.element('persistentForm');
  form.fields = {link:'https://provider.example/sub',deviceID:'on'};
  h.element('serverStep').hidden = true;
  await form.dispatch('submit');
  const call = h.calls.find(c => c.options.body && JSON.parse(c.options.body).action === 'connect');
  assert.ok(call);
  assert.equal(call.options.headers['X-Nexus-Token'], 'token-for-tests');
  assert.equal(JSON.parse(call.options.body).deviceID, true);
  assert.match(h.element('desktopProgress').textContent, /лимит устройств/);
  assert.equal(h.element('serverStep').hidden, true);
});
