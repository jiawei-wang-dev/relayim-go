import test from 'node:test';
import assert from 'node:assert/strict';
import { visibleThreads } from './preferences.js';
import { authRequest } from './account-center.js';
import { avatarTarget } from './avatar-proxy.mjs';
import { wireBody, parseWire, apiData } from './wire.js';

test('local presentation preferences never modify chat facts; hidden is recoverable and pins stable', () => {
  const rows = [{key:'1',name:'Alpha',kind:0,unread:0,time:'2026-11-17',confirmedRead:{messageId:'120'}}, {key:'2',name:'Beta',kind:1,unread:3,time:'2026-11-18'}, {key:'3',name:'Hidden',kind:0,unread:1}];
  const before=structuredClone(rows), prefs=new Map([['1',{pinned:true,manualUnread:true}],['2',{muted:true}],['3',{hidden:true}]]);
  assert.deepEqual(visibleThreads(rows,prefs,'all').map(t=>t.key),['1','2']);
  assert.deepEqual(visibleThreads(rows,prefs,'unread').map(t=>t.key),['1','2']);
  assert.deepEqual(visibleThreads(rows,prefs,'hidden').map(t=>t.key),['3']);
  assert.deepEqual(visibleThreads(rows,prefs,'group','beta').map(t=>t.key),['2']);
  assert.deepEqual(rows,before);
});
test('auth modes use purpose-specific endpoints and only intended fields', () => {
  assert.deepEqual(authRequest('password',{account:' a@example.com ',password:'secret',code:'123456'}),{path:'/api/user/loginPassword',body:{account:'a@example.com',password:'secret'}});
  assert.equal(authRequest('code',{account:'a',code:'123456'}).path,'/api/user/loginCode');
  assert.throws(()=>authRequest('register',{account:'a',password:'one',confirmPassword:'two'}),/不一致/);
  assert.equal(authRequest('register',{account:'a',password:'same',confirmPassword:'same',nickname:' A '}).body.nickname,'A');
});
test('notification selection serializes exact int64 array values without affecting legacy string IDs', () => {
  const value=wireBody({notificationIds:['726913028331520155'],receiveuserIds:['726913028331520156']});
  assert.match(value,/"notificationIds":\[726913028331520155\]/);
  assert.deepEqual(parseWire(value),{notificationIds:['726913028331520155'],receiveuserIds:['726913028331520156']});
});
test('legacy kick keeps string session identity while operator/member IDs remain exact numbers', () => {
  const data={sessionId:'726913028331520155',operatorId:'726913028331520156',memberIds:['726913028331520157']};
  const body=wireBody(data,{stringSessionID:true});
  assert.match(body,/"sessionId":"726913028331520155"/);
  assert.match(body,/"operatorId":726913028331520156/);
  assert.match(body,/"memberIds":\[726913028331520157\]/);
  assert.match(wireBody(data),/"sessionId":726913028331520155/);
});
test('API envelopes retain exact IDs and non-JSON failures do not expose parser errors or response bodies', () => {
  assert.deepEqual(apiData('{"code":0,"data":{"userId":726913028331520155}}',{ok:true,status:200}),{userId:'726913028331520155'});
  assert.throws(()=>apiData('field "account" is not set',{ok:false,status:400}),/^Error: 请求失败（HTTP 400）$/);
  assert.throws(()=>apiData('<html>unavailable</html>',{ok:true,status:200}),/无效响应/);
  assert.throws(()=>apiData('{"code":1,"message":"密码不正确"}',{ok:false,status:401}),/密码不正确/);
});
test('avatar relay rejects SSRF, traversal, foreign namespace and unsigned capabilities', () => {
  const endpoint=new URL('http://minio:9000'), path='/relayim/avatar/42/'+ 'a'.repeat(32)+'.png', query='?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Signature='+ 'b'.repeat(64);
  assert.equal(avatarTarget(endpoint.origin+path+query,endpoint,'relayim').pathname,path);
  for(const url of ['http://169.254.169.254'+path+query, endpoint.origin+'/relayim/other/'+query,endpoint.origin+path,endpoint.origin+path+query+'#fragment','http://user@minio:9000'+path+query,endpoint.origin+path.replace('.png','.svg')+query])assert.throws(()=>avatarTarget(url,endpoint,'relayim'));
});
