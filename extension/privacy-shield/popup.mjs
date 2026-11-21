import {STRICT_WEBRTC, IP_CHECK_ORIGIN, IP_CHECK_URL, describeWebRTC, parsePublicIPResponse, summarizeSignals} from './core.mjs';
const $ = id => document.getElementById(id);
const WEBRTC_SETTING = chrome.privacy.network.webRTCIPHandlingPolicy;
const GEO_SETTING = chrome.contentSettings.location;

function message(text, ok = false) {
  const el = $('message'); el.textContent = text;
  el.classList.remove('hidden'); el.classList.toggle('ok', ok);
}
function getTimezone() {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || 'Недоступно'; }
  catch {return 'Недоступно';}
}
async function readSettings() {
  const [saved, rtc, geo] = await Promise.all([
    chrome.storage.local.get({webRTCEnabled: false, geolocationBlocked: false}),
    WEBRTC_SETTING.get({}),
    GEO_SETTING.get({primaryUrl:'https://claude.ai/'})
  ]);
  // Never claim that we control a preference just because it happens to equal our target.
  const rtcControlled = rtc.levelOfControl === 'controlled_by_this_extension';
  $('webrtc').checked = saved.webRTCEnabled === true && rtcControlled && rtc.value === STRICT_WEBRTC;
  $('webrtc').disabled = rtc.levelOfControl === 'not_controllable' || rtc.levelOfControl === 'controlled_by_other_extensions';
  $('webrtc-state').textContent = describeWebRTC(rtc.value);
  $('geo').checked = saved.geolocationBlocked === true && geo.setting === 'block';
  $('geo-state').textContent = geo.setting === 'block' ? 'Запрещена для claude.ai' : geo.setting === 'allow' ? 'Разрешена для claude.ai' : 'Запрос разрешения';
  $('timezone').textContent = getTimezone();
  $('language').textContent = (navigator.languages || [navigator.language]).join(', ') || 'Не определён';
  $('dot').classList.toggle('on', $('webrtc').checked || $('geo').checked);
  return {rtc, geo};
}

$('webrtc').addEventListener('change', async event => {
  const el = event.target; el.disabled = true;
  try {
    if (el.checked) await WEBRTC_SETTING.set({value:STRICT_WEBRTC,scope:'regular'});
    else await WEBRTC_SETTING.clear({scope:'regular'});
    await chrome.storage.local.set({webRTCEnabled:el.checked});
    message(el.checked ? 'WebRTC ограничен. Это может нарушить звонки и видеосвязь.' : 'Ограничение WebRTC от NEXUS снято.', true);
  } catch (error) { message('WebRTC: '+error.message); }
  finally { await readSettings(); }
});

$('geo').addEventListener('change', async event => {
  const el = event.target; el.disabled = true;
  try {
    if (el.checked) await GEO_SETTING.set({primaryPattern:'<all_urls>',setting:'block',scope:'regular'});
    else await GEO_SETTING.clear({scope:'regular'});
    await chrome.storage.local.set({geolocationBlocked:el.checked});
    message(el.checked ? 'Общее правило запрета геопозиции добавлено. Проверьте индивидуальные разрешения сайтов.' : 'Общее правило NEXUS удалено. Восстановлены настройки браузера/других правил.', true);
  } catch (error) { message('Геолокация: '+error.message); }
  finally { el.disabled = false; await readSettings(); }
});

$('probe').addEventListener('click', async () => {
  const button=$('probe'); button.disabled=true;
  $('ip-result').classList.add('hidden');
  try {
    // This is optional and only triggered by an explicit click; no passive tracking.
    const granted = await chrome.permissions.request({origins:[IP_CHECK_ORIGIN]});
    if (!granted) { message('Проверка не выполнена: вы не предоставили разрешение на запрос к ipwho.is.'); return; }
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 10000);
    let response;
    try {response = await fetch(IP_CHECK_URL, {cache:'no-store', signal:controller.signal});}
    finally {clearTimeout(timeout);}
    if (!response.ok) throw new Error('HTTP ' + response.status);
    const result = parsePublicIPResponse(await response.json());
    const browserTimezone = getTimezone();
    const signals = summarizeSignals({
      webRTCPolicy:(await WEBRTC_SETTING.get({})).value,
      geolocationSetting:(await GEO_SETTING.get({primaryUrl:'https://claude.ai/'})).setting,
      browserTimezone,
      ipTimezone:result.timezone
    });
    const block=$('ip-result'); block.replaceChildren();
    const title=document.createElement('strong');title.textContent='Что видит IP-диагностика';
    const details=document.createElement('div');details.textContent=`IP: ${result.ip} · Страна: ${result.country || 'не определена'} · Город: ${result.city || 'не определён'}`;
    const zone=document.createElement('div');zone.textContent=`Часовой пояс по IP: ${result.timezone || 'не определён'}`;
    block.append(title, details, zone);
    if (signals.timezoneDiffers) {
      const warning=document.createElement('div');warning.textContent='Часовые пояса браузера и IP отличаются. Это не доказательство утечки и не означает блокировку аккаунта.';block.append(warning);
    }
    block.classList.remove('hidden');
    message('Проверка проведена. IP-адрес был передан только внешнему сервису ipwho.is по вашему запросу.',true);
  } catch (error) {message('Проверка IP не удалась: '+error.message);}
  finally {button.disabled=false;}
});

$('revoke').addEventListener('click', async () => {
  try {await chrome.permissions.remove({origins:[IP_CHECK_ORIGIN]});message('Разрешение доступа к ipwho.is отозвано.',true);}
  catch(e){message('Не удалось отозвать разрешение: '+e.message);}
});

readSettings().catch(error=>message('Не удалось загрузить настройки браузера: '+error.message));
