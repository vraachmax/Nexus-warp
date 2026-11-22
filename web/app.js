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
    const toggle=document.createElement('button');toggle.className='btn '+(p.connected?'subtle':'primary');toggle.textContent=p.connected?'Отключить':'Подключить';
    toggle.addEventListener('click',async()=>{toggle.disabled=true;try{await request(p.connected?'/api/disconnect':'/api/connect','POST',{name:p.name});notice('Команда выполнена. Активный интерфейс не гарантирует работающий интернет или успешный handshake.');await refresh();}catch(e){notice(e.message,true)}finally{toggle.disabled=false}});
    const remove=document.createElement('button');remove.className='btn danger';remove.textContent='Удалить';remove.disabled=p.connected;
    remove.addEventListener('click',async()=>{if(!confirm(`Удалить профиль ${p.name}?`))return;try{await request('/api/profiles/'+encodeURIComponent(p.name),'DELETE');notice('Профиль удалён.');await refresh()}catch(e){notice(e.message,true)}});
    controls.append(toggle,remove);row.append(info,controls);target.append(row);
  }
  if (status.diagnostic) $('#sideStatus').textContent=status.diagnostic;
  else if (status.platform==='linux' && !status.root) notice('Для поднятия WireGuard через wg-quick требуются права администратора. Панель импорта и генерации работает без них.');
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
  const result=await request('/api/subscription-preview','POST',{link:data.link,consent:data.consent==='on'});
  $('#subscriptionResult').textContent=Object.entries(result.protocols).map(([p,n])=>`${p}: ${n}`).join(' · ')+' — форматы распознаны; узлы не проверены, VPN не подключён.';
 } catch(error) { $('#subscriptionResult').textContent=error.message; }
 finally { form.elements.link.value=''; setBusy(form,false); }
});

function switchMode(mode) {
 const vpn=mode==='vpn';
 $('#vpnView').hidden=!vpn; $('#aiView').hidden=vpn;
 for (const [id,active] of [['vpnMode',vpn],['aiMode',!vpn]]) {
  $('#'+id).classList.toggle('selected',active); $('#'+id).setAttribute('aria-pressed',String(active));
 }
 $('#notice').classList.add('hidden');
}
$('#vpnMode').addEventListener('click',()=>switchMode('vpn'));
$('#aiMode').addEventListener('click',()=>switchMode('ai'));
