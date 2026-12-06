import assert from 'node:assert/strict';
import test from 'node:test';
import { DEFAULT_APP_ORIGIN, sanitizeSettings, normalizePushOrigin, loadSettings, saveSettings, syncDynamicContentScripts } from '../src/storage/settings.js';

test('production defaults exclude loopback and migrate old development targets', () => {
  assert.equal(sanitizeSettings().primaryAppOrigin, 'http://159.75.9.75');
  for (const origin of ['http://localhost:3000', 'http://127.0.0.1:3000', 'http://[::1]:3000']) assert.equal(normalizePushOrigin(origin), null);
  const old = {allowedOrigins: ['http://localhost:3000', 'http://127.0.0.1:3000', 'http://43.139.227.179'], primaryAppOrigin: 'http://43.139.227.179'};
  const migrated = sanitizeSettings(old, true);
  assert.equal(migrated.primaryAppOrigin, DEFAULT_APP_ORIGIN);
  assert.deepEqual(migrated.allowedOrigins, [DEFAULT_APP_ORIGIN, 'http://43.139.227.179']);
  assert.equal(sanitizeSettings({...migrated, primaryAppOrigin:'http://43.139.227.179'}).primaryAppOrigin, 'http://43.139.227.179');
  assert.equal(sanitizeSettings({...migrated, primaryAppOrigin:'https://unlisted.example'}).primaryAppOrigin, DEFAULT_APP_ORIGIN);
});

test('installed settings migrate once, preserve later explicit choices and never register local hosts', async () => {
  const previous = globalThis.chrome;
  let settings: unknown = {allowedOrigins:['http://localhost:3000','http://43.139.227.179'],primaryAppOrigin:'http://43.139.227.179'};
  let writes=0;let matches: string[]=[];
  globalThis.chrome = {storage:{sync:{get:async()=>({sellerops_extension_settings_v1:settings}),set:async(value:Record<string,unknown>)=>{writes++;settings=value.sellerops_extension_settings_v1;}}},permissions:{contains:async()=>true},scripting:{unregisterContentScripts:async()=>{},registerContentScripts:async(scripts:Array<{matches:string[]}>)=>{matches=scripts[0].matches;}}} as unknown as typeof chrome;
  try {
    const migrated=await loadSettings();assert.equal(migrated.primaryAppOrigin,DEFAULT_APP_ORIGIN);assert.equal(writes,1);
    await loadSettings();assert.equal(writes,1);
    await saveSettings({...migrated,primaryAppOrigin:'http://43.139.227.179'});
    assert.equal((await loadSettings()).primaryAppOrigin,'http://43.139.227.179');
    await syncDynamicContentScripts(['http://localhost:3000',DEFAULT_APP_ORIGIN,'http://43.139.227.179']);
    assert.deepEqual(matches,['http://43.139.227.179/*']);
  } finally {globalThis.chrome=previous;}
});
