/** Pure, testable interpretation only. No geography spoofing or anti-abuse bypass. */
export const STRICT_WEBRTC = 'disable_non_proxied_udp';
export const IP_CHECK_ORIGIN = 'https://ipwho.is/*';
export const IP_CHECK_URL = 'https://ipwho.is/';

export function describeWebRTC(value) {
  if (value === STRICT_WEBRTC) return 'Строгая маршрутизация WebRTC';
  if (value === 'default_public_interface_only') return 'WebRTC ограничен публичным интерфейсом';
  return 'Возможны дополнительные сетевые адреса WebRTC';
}

export function summarizeSignals({webRTCPolicy, geolocationSetting, browserTimezone, ipTimezone}) {
  const result = {
    webRTCRestricted: webRTCPolicy === STRICT_WEBRTC,
    browserGeolocationBlocked: geolocationSetting === 'block',
    browserTimezone: browserTimezone || 'Недоступно',
    ipTimezone: ipTimezone || null,
    // Differences are normal when travelling or using a VPN and do not prove leaks.
    timezoneDiffers: !!(browserTimezone && ipTimezone && browserTimezone !== ipTimezone)
  };
  return result;
}

export function parsePublicIPResponse(value) {
  if (!value || typeof value !== 'object' || value.success !== true) {
    throw new Error('Сервис IP-диагностики не вернул корректный ответ');
  }
  const ip = typeof value.ip === 'string' ? value.ip.trim() : '';
  if (!/^[a-fA-F\d.:]{3,45}$/.test(ip)) throw new Error('Неверный IP в ответе диагностики');
  const country = typeof value.country === 'string' ? value.country.slice(0, 80) : '';
  const city = typeof value.city === 'string' ? value.city.slice(0, 80) : '';
  const timezone = typeof value.timezone?.id === 'string' ? value.timezone.id.slice(0, 90) : '';
  return {ip, country, city, timezone};
}
