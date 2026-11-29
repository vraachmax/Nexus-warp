'use strict';
let token = '';
const $ = selector => document.querySelector(selector);
async function request(url, method = 'GET', data) {
  const options = {method, headers: {'X-Nexus-Token': token}};
  if (data !== undefined) {options.headers['Content-Type'] = 'application/json'; options.body = JSON.stringify(data);}
  const response = await fetch(url, options);
  const json = await response.json();
  if (!response.ok) throw new Error(json.error || `HTTP ${response.status}`);
  return json;
}
const setBusy = (form, busy) => { const btn = form.querySelector('button[type=submit]'); btn.disabled=busy; };
function fields(form) { return Object.fromEntries(new FormData(form).entries()); }
// Keep only local UI preferences here. Subscription credentials use Windows DPAPI.
if (typeof localStorage !== 'undefined') {
  for (const name of ['remember','lockexit','deviceID']) {
    const input = $('#persistentForm').elements[name];
    const key = 'nexus.preference.' + name;
    const saved = localStorage.getItem(key);
    if (saved !== null) input.checked = saved === 'true';
    input.addEventListener('change', () => localStorage.setItem(key,String(input.checked)));
  }
}
let previousAiNode = '';
async function selectAiNode(form) {
  const values = fields(form);
  const result = await request('/api/desktop-space', 'POST', {action:'nodes',deviceID:values.deviceID==='on',link:values.link.trim(),consent:true});
  const select = form.elements.node;
  select.replaceChildren(new Option('Выберите сервер', ''));
  for (const node of result.nodes) select.add(new Option(node.label,node.id));
  previousAiNode = result.saved;
  select.value = previousAiNode;
  $('#aiNodeLabel').hidden = false;
  select.focus();
}
const panels = ['vpn','ai','diag','settings'];
function showPanel(name) {
  for (const panel of panels) $('#'+panel).hidden = panel !== name;
  for (const button of document.querySelectorAll('[data-tab]')) {
    if (button.dataset.tab === name) button.setAttribute('aria-current','page');
    else button.removeAttribute('aria-current');
  }
  $('#desktopProgress').textContent = '';
}
for (const button of document.querySelectorAll('[data-tab]')) {
  button.addEventListener('click', () => showPanel(button.dataset.tab));
}
function operation(action, extra = {}) {
  const v = fields($('#persistentForm'));
  return request('/api/desktop-space','POST',{action, link:v.link.trim(), deviceID:v.deviceID==='on',
    consent:true, remember:v.remember==='on', lockExit:v.lockexit==='on', previousID:previousAiNode,
    nodeID:v.node || '', image:(v.image || '').trim(), ...extra});
}
async function run(message, task) {
  const progress = $('#desktopProgress');
  progress.dataset.kind = 'busy';
  progress.textContent = message;
  try { await task(progress); progress.dataset.kind = 'done'; }
  catch(error) { progress.dataset.kind = 'error'; progress.textContent = error.message; }
}
$('#manualServer').addEventListener('click', () => run('Получаем серверы…', async p => {
  await selectAiNode($('#persistentForm'));
  p.textContent = 'Выберите сервер в списке.';
}));
$('#pingNode').addEventListener('click', () => run('Измеряем задержку…',async p => {
  if (!$('#persistentForm').elements.node.value) throw new Error('Выберите сервер.');
  const result = await operation('ping');
  p.textContent = 'TCP-соединение с сервером: '+result.ms+' мс.';
}));
$('#persistentForm').addEventListener('submit',async event => {
  event.preventDefault();
  const form = event.currentTarget;
  setBusy(form,true);
  await run('Подключаем VPN…',async p => {
    const r = await operation('connect');
    previousAiNode = r.nodeID;
    p.textContent = r.message;
    await showSpaceState();
  });
  setBusy(form,false);
});
$('#openAI').addEventListener('click',() => run('Открываем рабочий стол…', async p => {
  const form = $('#persistentForm');
  const state = await request('/api/desktop-space','POST',{action:'state'});
  if (state.prepared === false && !form.elements.image.value.trim()) {
    p.textContent = 'Выберите установочный ISO Windows или загрузочный VHDX…';
    const result = await request('/api/desktop-space','POST',{action:'pick-image'});
    if (!result.path) {p.textContent='Запуск отменён. Образ Windows не выбран.';return;}
    form.elements.image.value=result.path;
  }
  const r = await operation('open'); p.textContent=r.message;
  await showSpaceState();
}));
$('#probe').addEventListener('click',() => run('Проверяем выход через VPN…',async p => {
  const r = await request('/api/desktop-space','POST',{action:'probe', consent:true});
  p.textContent = 'Выходной IP: '+r.ip+' · время HTTPS-запроса: '+r.ms+' мс.';
}));
$('#diagnostics').addEventListener('click',() => run('Открываем диагностику…',async p => {
  p.textContent = (await request('/api/desktop-space','POST',{action:'diagnostics'})).message;
}));
$('#stopGateway').addEventListener('click',() => run('Отключаем VPN…',async p => {
  p.textContent = (await request('/api/desktop-space','POST',{action:'stop'})).message;
  await showSpaceState();
}));
$('#forgetAiLink').addEventListener('click', async () => {
  try { $('#desktopProgress').textContent = (await request('/api/desktop-space','POST',{action:'forget'})).message; }
  catch (error) { $('#desktopProgress').textContent = error.message; }
});

async function refreshBackups() {
  const result = await request('/api/desktop-space','POST',{action:'backups'});
  $('#backupName').replaceChildren(...result.names.map(name => new Option(name,name)));
  return result.names.length;
}
$('#listDisks').addEventListener('click', async () => {
  try { $('#backupReport').textContent = 'Доступно копий: ' + await refreshBackups(); }
  catch(error) { $('#backupReport').textContent = error.message; }
});
async function updateBackup(action) {
  const backup = $('#backupName').value;
  if (action === 'restore' && (!backup || !confirm('Восстановить диск из ' + backup + '? Текущий диск будет сохранён отдельной копией.'))) return;
  $('#backupReport').textContent = 'Копирование диска…';
  try {
    const result = await request('/api/desktop-space','POST',{action,backup,consent:true});
    $('#backupReport').textContent = result.message;
    await refreshBackups();
  } catch(error) { $('#backupReport').textContent = error.message; }
}
$('#backupDisk').addEventListener('click', () => updateBackup('backup'));
$('#restoreDisk').addEventListener('click', () => updateBackup('restore'));

let showedDesktopSetup = false;
async function showSpaceState() {
  if (!token) return;
  try {
    const s = await request('/api/desktop-space','POST',{action:'state'});
    $('#savedLinkHint').hidden = !s.saved;
    $('#stopGateway').hidden = !(s.gateway || s.connected);
    $('#guestState').textContent = s.prepared ? 'Рабочий диск готов к запуску.' : 'Первый запуск: потребуется установочный ISO Windows или загрузочный VHDX.';
    if (!showedDesktopSetup && s.prepared === false) {
      $('#desktopSetup').open = true;
      showedDesktopSetup = true;
    }
    $('#spaceState').dataset.connected = String(s.connected);
    $('#spaceState').textContent = [s.notice || (s.connected ? 'VPN подключён' : s.gateway ? 'Подключено только AI-пространство' : 'VPN отключён'),
      s.saved ? 'Подписка сохранена' : '', s.ip ? 'Закреплён IP ' + s.ip : ''].filter(Boolean).join(' · ');
   } catch (error) {
    if (!error.message.includes('Операция уже выполняется')) $('#spaceState').textContent = error.message;
  }
}
$('#resetExit').addEventListener('click', async () => {
  if (!confirm('Сбросить закреплённый внешний IP? При следующем входе адрес может измениться.')) return;
  try { $('#desktopProgress').textContent = (await request('/api/desktop-space','POST',{action:'reset-exit',consent:true})).message; await showSpaceState(); }
  catch(error) { $('#desktopProgress').textContent = error.message; }
});
if (typeof setInterval === 'function') setInterval(showSpaceState,5000);

$('#pickImage').addEventListener('click',async event => {
  const button = event.currentTarget; button.disabled = true;
  try {
    const result = await request('/api/desktop-space','POST',{action:'pick-image'});
    if (result.path) button.form.elements.image.value = result.path;
  } catch(error) { $('#hostReport').textContent = error.message; }
  finally { button.disabled = false; }
});
$('#checkHost').addEventListener('click', async () => {
  $('#hostReport').textContent = 'Проверяем Windows…';
  try {
    const s = await request('/api/desktop-space','POST',{action:'preflight'});
    $('#hostReport').textContent = [s.edition,s.admin ? 'Права администратора есть' : 'Откройте NEXUS от администратора',
      s.hyperv ? 'Hyper-V работает' : 'Включите Hyper-V в компонентах Windows и перезагрузите компьютер',
      'Свободно памяти: ' + s.freeMemoryGiB + ' ГБ', s.machine ? 'Пространство: ' + s.machine : ''].filter(Boolean).join(' · ');
  } catch(error) { $('#hostReport').textContent = error.message; }
});


(async () => {
  try {
    const boot = await request('/api/bootstrap');
    token = boot.token;
    await showSpaceState();
  } catch (error) { $('#spaceState').textContent = error.message; }
})();
