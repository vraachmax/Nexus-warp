'use strict';
let token = '';
const $ = selector => document.querySelector(selector);
const notice = (message, error = false) => {
  const el = $('#notice'); el.textContent = message; el.classList.remove('hidden'); el.classList.toggle('error', error);
};
async function request(url, method = 'GET', data) {
  const options = {method, headers: {'X-Nexus-Token': token}};
  if (data !== undefined) {options.headers['Content-Type'] = 'application/json'; options.body = JSON.stringify(data);}
  const response = await fetch(url, options);
  const json = await response.json();
  if (!response.ok) throw new Error(json.error || `HTTP ${response.status}`);
  return json;
}
const setBusy = (form, busy) => { const btn = form.querySelector('button[type=submit]'); btn.disabled=busy; };
async function refresh() {
  const status = await request('/api/status');
  const active = status.profiles.filter(p => p.connected).length;
  const handshakes = status.profiles.filter(p => p.handshakeState === 'recent').length;
  $('#statState').textContent = handshakes ? `${handshakes} обмен ключами` : active ? `${active} без подтверждения` : 'Отключено';
  $('#statProfiles').textContent = String(status.profiles.length);
  $('#statOS').textContent = status.platform.toUpperCase();
  // Keep product overview and diagnostics bound to the actual local controller.
  $('#heroPlatform').textContent = status.platform.toUpperCase();
  $('#homeOS').textContent = status.platform.toUpperCase();
  $('#homeProfiles').textContent = String(status.profiles.length);
  $('#homeController').textContent = 'Контроллер отвечает';
  $('#vpnHeroStatus').textContent = handshakes ? 'Обмен ключами подтверждён' : active ? 'Интерфейс поднят, связь не подтверждена' : 'Нет активного туннеля';
  $('#vpnHeroHint').textContent = 'Не является проверкой внешнего IP, DNS или защиты от утечек.';
  $('#diagBackend').textContent = status.backend || '—';
  $('#diagInterface').textContent = String(active) + ' из ' + String(status.profiles.length);
  $('#diagHandshake').textContent = String(handshakes);
  $('#diagDiagnostic').textContent = status.diagnostic || 'wg отвечает. Для проверки интернета нужны отдельные тесты.';

  $('#sideStatus').textContent = handshakes ? 'Ключи обменяны · интернет и утечки не проверены' : active ? 'Интерфейс поднят · соединение не доказано' : 'Туннель неактивен';
  // Never display a green protection light until routing/DNS/IPv6 and failure states are verified.
  $('#light').classList.remove('on');
  const target = $('#profiles'); target.replaceChildren();
  if (status.profiles.length === 0) {
    const empty=document.createElement('div');empty.className='empty';empty.textContent='Нет профилей. Создайте свою сеть или импортируйте конфигурацию.';target.append(empty);
  }
  for (const p of status.profiles) {
    const row = document.createElement('div'); row.className='profile';
    const info = document.createElement('div');
    const name=document.createElement('div'); name.className='profile-name'; name.textContent = p.name;
    const meta=document.createElement('span'); meta.className='profile-meta';
    const states = {inactive:'Интерфейс отключён', unknown:'Состояние обмена ключами неизвестно', never:'Нет подтверждённого обмена ключами', stale:'Обмен ключами устарел', recent:'Недавний обмен ключами (не гарантия интернета)'};
    let handshake = p.lastHandshake ? ` · ${new Date(p.lastHandshake*1000).toLocaleString()}` : '';
    meta.textContent=(states[p.handshakeState] || 'Состояние неизвестно')+handshake;
    info.append(name,meta);
    const controls = document.createElement('div'); controls.className='profile-controls';
    const toggle=document.createElement('button');toggle.className='btn '+(p.connected?'subtle':'primary');toggle.textContent=p.connected?'Отключить':'Подключить';toggle.disabled=!['linux','windows'].includes(status.platform);toggle.title=!['linux','windows'].includes(status.platform)?'Управление WireGuard в текущем MVP доступно в Windows и Linux':'';
    toggle.addEventListener('click',async()=>{toggle.disabled=true;try{await request(p.connected?'/api/disconnect':'/api/connect','POST',{name:p.name});notice('Команда выполнена. Активный интерфейс не гарантирует работающий интернет или успешный handshake.');await refresh();}catch(e){notice(e.message,true)}finally{toggle.disabled=false}});
    const remove=document.createElement('button');remove.className='btn danger';remove.textContent='Удалить';remove.disabled=p.connected || !['linux','windows'].includes(status.platform);remove.title=!['linux','windows'].includes(status.platform)?'Удаление через панель требует проверки интерфейсов wg на Linux':'';
    remove.addEventListener('click',async()=>{if(!confirm(`Удалить профиль ${p.name}?`))return;try{await request('/api/profiles/'+encodeURIComponent(p.name),'DELETE');notice('Профиль удалён.');await refresh()}catch(e){notice(e.message,true)}});
    controls.append(toggle,remove);row.append(info,controls);target.append(row);
  }
  if (status.platform==='linux' && !status.root) notice('Для поднятия WireGuard через wg-quick требуются права администратора. Панель импорта и генерации работает без них.');
}
function fields(form) {return Object.fromEntries(new FormData(form).entries())}
$('#createForm').addEventListener('submit',async e=>{
 e.preventDefault();const form=e.currentTarget;setBusy(form,true);
 try{const data=fields(form);data.port=Number(data.port);const result=await request('/api/pairs','POST',data);
   $('#serverConf').textContent=result.serverConfig;$('#result').classList.remove('hidden');notice('Профиль создан, ключи записаны локально. Сервер необходимо отдельно настроить на VPS.');await refresh();$('#result').scrollIntoView({behavior:'smooth',block:'start'});
 }catch(err){notice(err.message,true)}finally{setBusy(form,false)}
});
$('#importForm').addEventListener('submit',async e=>{e.preventDefault();const form=e.currentTarget;setBusy(form,true);try{await request('/api/profiles','POST',fields(form));notice('Профиль импортирован.');form.reset();await refresh()}catch(err){notice(err.message,true)}finally{setBusy(form,false)}});
$('#copyServer').addEventListener('click',async()=>{try{await navigator.clipboard.writeText($('#serverConf').textContent);notice('Скопировано. Не делитесь приватным ключом сервера.')}catch{notice('Не удалось скопировать автоматически. Выделите текст вручную.',true)}});
$('#refresh').addEventListener('click',()=>refresh().catch(e=>notice(e.message,true)));
(async()=>{try{const r=await fetch('/api/bootstrap');if(!r.ok)throw new Error('Нет доступа к локальной панели');const boot=await r.json();token=boot.token;await refresh();await refreshDesktopShield();}catch(e){notice(e.message,true)}})();

// Read-only browser signals. This is NOT a test of external IP, DNS or other origins.
(function privacySignals(){
  $('#privacyTimeZone').textContent = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Недоступно';
  $('#privacyLanguages').textContent = (navigator.languages||[navigator.language]).join(', ') || 'Недоступно';
  if(navigator.permissions?.query){
    navigator.permissions.query({name:'geolocation'}).then(p=>{
      $('#privacyGeo').textContent = p.state === 'denied' ? 'Запрещено' : p.state === 'granted' ? 'Разрешено этой панели' : 'Запрашивается по согласию';
    }).catch(()=>{$('#privacyGeo').textContent='Нет данных';});
  } else $('#privacyGeo').textContent='Нет данных';
})();

// Desktop Shield is capability reporting, NOT an implicit change of OS privacy permissions.
async function refreshDesktopShield(){
  const s=await request('/api/desktop-shield');
  $('#shieldLaunch').disabled = s.platform !== 'windows';
  $('#aiLaunch').querySelector('button').disabled = s.platform !== 'windows';
  $('#desktopOS').textContent = s.platform.toUpperCase();
  $('#desktopMode').textContent = s.mode;
  $('#desktopReady').textContent = s.platform==='linux' ?
    (s.linuxBubblewrapInstalled ? 'CLI-песочница доступна (нужен тест ядра)' : 'Установите bubblewrap') :
    (s.platform==='windows' ? 'Скачайте шаблон и запустите Windows Sandbox' : 'Нужна отдельная VM');
  $('#desktopNetwork').textContent = s.networkIsolation;
}
$('#desktopRefresh').addEventListener('click',()=>refreshDesktopShield().catch(e=>notice(e.message,true)));
$('#desktopWSB').addEventListener('click',async()=>{
  try {
    const res=await fetch('/api/desktop-shield/windows-template',{headers:{'X-Nexus-Token':token}});
    if(!res.ok) throw new Error('Не удалось создать шаблон');
    const blob=await res.blob();const url=URL.createObjectURL(blob);
    const a=document.createElement('a');a.href=url;a.download='nexus-offline.wsb';document.body.append(a);a.click();a.remove();URL.revokeObjectURL(url);
    notice('Шаблон Windows Sandbox создан: сеть, общий диск, буфер обмена, камера и микрофон отключены. Нужна поддерживаемая редакция Windows.');
  } catch(e) {notice(e.message,true)}
});

$('#subscriptionForm').addEventListener('submit', async e => {
 e.preventDefault(); const form=e.currentTarget; setBusy(form,true);
 $('#subscriptionResult').textContent='Проверяем…';
 try {
  const data=fields(form);
  if (/^happ:\/\/(?:crypto|crypt[2-5])\//i.test(data.link.trim())) {
    $('#subscriptionResult').textContent = 'Зашифрованная ссылка Happ. Нажмите «Открыть в Happ», чтобы импортировать её.';
    return;
  }
  const result=await request('/api/subscription-preview','POST',{link:data.link,deviceID:data.deviceID==='on',consent:data.consent==='on'});
  $('#subscriptionResult').textContent=Object.entries(result.protocols).map(([p,n])=>`${p}: ${n}`).join(' · ')+' — форматы распознаны; узлы не проверены, VPN не подключён.';
 } catch(error) { $('#subscriptionResult').textContent=error.message; }
 finally { setBusy(form,false); }
});

// All screens share one localhost dashboard and the same capability truth.
const viewNames = ['home', 'vpn', 'ai', 'shield', 'diagnostics', 'settings'];
const viewTitles = {home:'Главная',vpn:'VPN',ai:'AI-пространство',shield:'Shield',diagnostics:'Диагностика',settings:'Настройки'};
function switchMode(mode) {
  if (!viewNames.includes(mode)) mode = 'home';
  for (const name of viewNames) {
    const panel = document.getElementById(name === 'diagnostics' ? 'diagnosticsView' : name === 'settings' ? 'settingsView' : name === 'shield' ? 'shieldView' : name+'View');
    panel.hidden = name !== mode;
  }
  for (const button of document.querySelectorAll('[data-view]')) {
    const active = button.dataset.view === mode;
    button.classList.toggle('selected',active);
    if (active) button.setAttribute('aria-current','page');
    else button.removeAttribute('aria-current');
  }
  $('#currentSection').textContent = viewTitles[mode];
  $('#notice').classList.add('hidden');
  window.scrollTo({top:0,behavior:'instant'});
}
function navigate(mode) {
  switchMode(mode);
  if (window.location.hash !== '#'+mode) window.location.hash='#'+mode;
}
document.querySelectorAll('[data-view],[data-go]').forEach(button => {
  button.addEventListener('click',() => navigate(button.dataset.view || button.dataset.go));
});
window.addEventListener('hashchange',()=>switchMode(window.location.hash.slice(1)));
switchMode(window.location.hash.slice(1) || 'ai');
function updateAll() {
  return Promise.all([refresh(),refreshDesktopShield()]).catch(error => notice(error.message,true));
}
$('#globalRefresh').addEventListener('click', updateAll);
document.querySelectorAll('[data-refresh]').forEach(button => button.addEventListener('click',updateAll));


async function launchGuest(button, tool, online, persist = false, gateway = '') {
  button.disabled = true;
  try {
    const result = await request('/api/sandbox/launch', 'POST', {tool, online, persist, gateway});
    notice(result.message);
  } catch (error) { notice(error.message, true); }
  finally { button.disabled = false; }
}
$('#aiLaunch').addEventListener('submit', event => {
  event.preventDefault();
  const form = event.currentTarget;
  launchGuest(form.querySelector('button'), form.elements.tool.value, form.elements.online.checked, form.elements.persist.checked, form.elements.gateway.value.trim());
});
$('#shieldLaunch').addEventListener('click', event => launchGuest(event.currentTarget, 'shield', false));

$('#openSubscription').addEventListener('click', async event => {
  const button = event.currentTarget;
  const form = button.form;
  if (!form.reportValidity()) return;
  button.disabled = true;
  try {
    const result = await request('/api/subscription-import', 'POST', {
      link: form.elements.link.value, consent: form.elements.consent.checked
    });
    $('#subscriptionResult').textContent = result.message;
    form.elements.link.value = '';
  } catch (error) { $('#subscriptionResult').textContent = error.message; }
  finally { button.disabled = false; }
});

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
      $('#happOptions').parentElement.open = true;
      $('#happOptions').open = true;
      $('#desktopProgress').textContent = 'Нажмите «Передать ссылку в Happ», выберите сервер и подключите его локальный порт.';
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

$('#workspaceSubscription').addEventListener('click', event => {
  const source = event.currentTarget.form.elements.link;
  if (!source.reportValidity()) return;
  $('#persistentForm').elements.link.value = source.value.trim();
  $('#persistentForm').elements.deviceID.checked = event.currentTarget.form.elements.deviceID.checked;
  showWorkspaceStep(false);
  source.value = '';
  navigate('ai');
  $('#workspaceNext').focus();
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
  if ($('#aiView').hidden || $('#homeOS').textContent !== 'WINDOWS') return;
  try {
    const s = await request('/api/desktop-space','POST',{action:'state'});
    $('#savedLinkHint').hidden = !s.saved;
    $('#stopGateway').hidden = !s.connected;
    if (!showedDesktopSetup && s.prepared === false) {
      $('#desktopSetup').open = true;
      showedDesktopSetup = true;
    }
    $('#spaceState').textContent = [s.notice || (s.connected ? 'Шлюз работает' : 'Шлюз остановлен'),
      s.saved ? 'Подписка сохранена' : '', s.ip ? 'Закреплён IP ' + s.ip : ''].filter(Boolean).join(' · ');
  } catch { /* The launcher holds the operation lock during provisioning. */ }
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

$('#enterWorkspace').addEventListener('click', async () => {
  navigate('ai');
  if ($('#homeOS').textContent !== 'WINDOWS') return;
  const form = $('#persistentForm');
  try {
    const state = await request('/api/desktop-space','POST',{action:'state'});
    if (!state.prepared || !state.saved) {
      form.elements.link.focus();
      return;
    }
    setBusy(form,true);
    $('#desktopProgress').textContent = 'Открываем сохранённое пространство…';
    const result = await request('/api/desktop-space','POST',{action:'open',consent:true,deviceID:form.elements.deviceID.checked});
    $('#desktopProgress').textContent = result.message;
  } catch(error) { $('#desktopProgress').textContent = error.message; }
  finally { setBusy(form,false); }
});

async function handoffHapp(form,report) {
  const result = await request('/api/subscription-import','POST',{
    client:'happ',link:form.elements.link.value.trim(),consent:form.id === 'persistentForm' || form.elements.consent.checked
  });
  if (form.id === 'subscriptionForm') {
    $('#persistentForm').elements.link.value = form.elements.link.value.trim();
    form.elements.link.value = '';
    navigate('ai');
  }
  $('#happOptions').parentElement.open = true;
  $('#happOptions').open = true;
  $('#desktopProgress').textContent = result.message;
  $(report).textContent = result.message;
}
for (const [button,report] of [['#aiHapp','#desktopProgress'],['#vpnHapp','#subscriptionResult']]) {
  $(button).addEventListener('click',async event => {
    try { await handoffHapp(event.currentTarget.form,report); }
    catch(error) { $(report).textContent = error.message; }
  });
}
$('#useHappPort').addEventListener('click',event => {
  const form = event.currentTarget.form;
  const port = Number(form.elements.happPort.value);
  if (!Number.isInteger(port) || port<1 || port>65535) {
    $('#desktopProgress').textContent = 'Введите порт SOCKS5 из настроек Happ.'; return;
  }
  form.elements.link.value = 'socks5://127.0.0.1:' + port + '#Happ';
  form.elements.lockexit.checked = true;
  form.elements.node.replaceChildren();
  showWorkspaceStep(false);
  $('#desktopProgress').textContent = 'Подтвердите подключение, затем нажмите «Показать серверы».';
});
