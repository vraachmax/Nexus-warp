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
  showWorkspaceStep(true);
  select.focus();
}
function showWorkspaceStep(server) {
  $('#subscriptionStep').hidden = server;
  $('#serverStep').hidden = !server;
  $('#editSubscription').hidden = !server;
  $('#workspaceNext').textContent = server ? 'Открыть рабочий стол' : 'Подключить';
  if (!server) $('#aiNodeLabel').hidden = true;
}
$('#manualServer').addEventListener('click', async event => {
  try { await selectAiNode(event.currentTarget.form); }
  catch (error) { $('#desktopProgress').textContent = error.message; }
});
$('#editSubscription').addEventListener('click', () => {
  showWorkspaceStep(false);
  $('#desktopProgress').textContent = '';
  $('#persistentForm').elements.link.focus();
});
$('#persistentForm').addEventListener('submit', async event => {
  event.preventDefault();
  const form = event.currentTarget;
  const values = fields(form);
  setBusy(form, true);
  $('#desktopProgress').textContent = 'Подготовка диска и защищённого подключения…';
  try {
    if (/^happ:\/\/(?:crypto|crypt[2-5])\//i.test(values.link.trim())) {
      $('#desktopProgress').textContent = 'Это зашифрованная ссылка. Для подключения в Nexus нужна HTTPS-ссылка на подписку.';
      return;
    }
    if ($('#serverStep').hidden) {
      $('#desktopProgress').textContent = 'Подключаем шлюз и проверяем выход через сервер…';
      const result = await request('/api/desktop-space','POST',{action:'connect',link:values.link.trim(),deviceID:values.deviceID==='on',consent:true,remember:values.remember==='on',lockExit:values.lockexit==='on'});
      previousAiNode = result.nodeID;
      form.elements.node.replaceChildren(new Option('Подключённый сервер',result.nodeID));
      $('#aiNodeLabel').hidden = true;
      showWorkspaceStep(true);
      $('#desktopProgress').textContent = result.message;
      $('#stopGateway').hidden = false;
      return;
    }
    if (!values.node) throw new Error('Выберите сервер для AI.');
    if (values.node && previousAiNode && values.node !== previousAiNode &&
        !confirm('Сменить закреплённый сервер AI? Внешний IP может измениться.')) return;
    const result = await request('/api/desktop-space', 'POST', {
      action: 'open', deviceID:values.deviceID==='on', lockExit: values.lockexit === 'on', remember: values.remember === 'on', nodeID: values.node || '', previousID: previousAiNode, image: values.image.trim(), link: values.link.trim(), consent: true
    });
    $('#desktopProgress').textContent = result.message;
    form.elements.link.value = '';
    form.elements.node.replaceChildren();
    showWorkspaceStep(false);
  } catch (error) {
    $('#desktopProgress').textContent = error.message;
    if (error.message.startsWith('Выберите сервер вручную')) {
      try { await selectAiNode(form); } catch (e) { $('#desktopProgress').textContent = e.message; }
    }
  }
  finally { setBusy(form, false); }
});
$('#stopGateway').addEventListener('click', async () => {
  try { $('#desktopProgress').textContent = (await request('/api/desktop-space','POST',{action:'stop'})).message; showWorkspaceStep(false); $('#stopGateway').hidden = true; }
  catch (error) { $('#desktopProgress').textContent = error.message; }
});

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
    $('#stopGateway').hidden = !s.connected;
    if (!showedDesktopSetup && s.prepared === false) {
      $('#desktopSetup').open = true;
      showedDesktopSetup = true;
    }
    $('#spaceState').dataset.connected = String(s.connected);
    $('#spaceState').textContent = [s.notice || (s.connected ? 'Шлюз подключён' : 'Шлюз отключён'),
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
