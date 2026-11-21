import test from 'node:test';
import assert from 'node:assert/strict';
import {STRICT_WEBRTC, describeWebRTC, summarizeSignals, parsePublicIPResponse} from '../privacy-shield/core.mjs';

test('strict WebRTC is distinct from weaker modes',()=>{
  assert.match(describeWebRTC(STRICT_WEBRTC), /Строгая/);
  assert.match(describeWebRTC('default'), /Возможны/);
});
test('signals are explicitly incomplete and timezone mismatch is not a leak verdict',()=>{
  const signals=summarizeSignals({webRTCPolicy:STRICT_WEBRTC,geolocationSetting:'block',browserTimezone:'Europe/Warsaw',ipTimezone:'Europe/London'});
  assert.deepEqual([signals.webRTCRestricted,signals.browserGeolocationBlocked,signals.timezoneDiffers],[true,true,true]);
  const missing=summarizeSignals({webRTCPolicy:'default',geolocationSetting:'ask',browserTimezone:'',ipTimezone:''});
  assert.equal(missing.timezoneDiffers,false);
  assert.equal(missing.browserGeolocationBlocked,false);
});
test('parse valid public IP probe, limit uncontrolled strings',()=>{
  assert.deepEqual(parsePublicIPResponse({success:true,ip:'2a02:6b8::1',city:'A',country:'Country',timezone:{id:'Europe/Warsaw'}}),{ip:'2a02:6b8::1',city:'A',country:'Country',timezone:'Europe/Warsaw'});
  assert.throws(()=>parsePublicIPResponse({success:false,ip:'1.1.1.1'}));
  assert.throws(()=>parsePublicIPResponse({success:true,ip:'<svg/onload=alert(1)>'}));
});
