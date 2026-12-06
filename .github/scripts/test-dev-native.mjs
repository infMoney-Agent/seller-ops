import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import net from 'node:net';
import crypto from 'node:crypto';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { activate, atomicJSON, healthy, startProcesses, stopProcesses, validateArchive, validateDatabase, validateManifest } from './deploy-dev-native.mjs';

const root = path.dirname(fileURLToPath(import.meta.url));
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'seller-native-cd-test-'));
const sha = value => crypto.createHash('sha256').update(value).digest('hex');
async function port() {
  const server = net.createServer(); await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const value = server.address().port; await new Promise(resolve => server.close(resolve)); return value;
}

test('development connection must use its own configured database', () => {
  const runtime = { backend: { MYSQL_DSN: 'app:dummy@tcp(localhost:3306)/seller_ops_gorm_v2?parseTime=true' }, auth: { DATABASE_URL: 'app:dummy@tcp(localhost:3306)/seller_ops' }, web: {} };
  assert.equal(validateDatabase(runtime, 'seller_ops_gorm_v2'), 'seller_ops_gorm_v2');
  assert.throws(() => validateDatabase(runtime, 'seller_screening_prod'), /isolated database/);
  runtime.auth.DATABASE_URL = runtime.backend.MYSQL_DSN;
  assert.throws(() => validateDatabase(runtime, 'seller_ops_gorm_v2'), /remain separate/);
});

test('manifest rejects a mixed-version or corrupted artifact before activation', () => {
  const directory = temp(); const revision = 'a'.repeat(40);
  try {
    fs.mkdirSync(path.join(directory, 'bin'));
    fs.mkdirSync(path.join(directory, 'web/apps/web'), { recursive: true });
    const elf = Buffer.alloc(64); Buffer.from([127, 69, 76, 70]).copy(elf); elf.writeUInt16LE(62, 18);
    const services = {};
    for (const [name, file] of Object.entries({ auth: 'bin/seller-auth', backend: 'bin/seller-backend', web: 'web/apps/web/server.js' })) {
      const body = name === 'web' ? Buffer.from('console.log("fixture")') : elf;
      fs.writeFileSync(path.join(directory, file), body);
      services[name] = { revision, path: file, sha256: sha(body) };
    }
    const write = () => fs.writeFileSync(path.join(directory, 'manifest.json'), JSON.stringify({ revision, services }));
    write(); assert.equal(validateManifest(directory, revision).revision, revision);
    services.auth.revision = 'b'.repeat(40); write(); assert.throws(() => validateManifest(directory, revision), /artifact version/);
    services.auth.revision = revision; write(); fs.appendFileSync(path.join(directory, 'bin/seller-backend'), 'bad');
    assert.throws(() => validateManifest(directory, revision), /checksum mismatch/);
  } finally { fs.rmSync(directory, { recursive: true, force: true }); }
});

test('real POSIX tar supports traced dependency links but rejects escaping paths and links', () => {
  const directory = temp();
  try {
    fs.mkdirSync(path.join(directory, 'web/node_modules'), { recursive: true });
    fs.mkdirSync(path.join(directory, 'web/.pkg'));
    fs.writeFileSync(path.join(directory, 'web/.pkg/index.js'), 'module.exports = 1;');
    fs.symlinkSync('../.pkg', path.join(directory, 'web/node_modules/pkg'));
    fs.writeFileSync(path.join(directory, 'manifest.json'), '{}');
    const archive = (...extra) => {
      const result = spawnSync('tar', ['--format=posix', '-czf', '-', '-C', directory, ...extra]);
      assert.equal(result.status, 0, result.stderr.toString()); return result.stdout;
    };
    validateArchive(archive('web', 'manifest.json'));
    assert.throws(() => validateArchive(archive('--transform=s|^manifest.json$|../manifest.json|', 'manifest.json')), /escapes release/);
    fs.symlinkSync('/etc', path.join(directory, 'web/escape'));
    assert.throws(() => validateArchive(archive('web')), /link escapes/);
  } finally { fs.rmSync(directory, { recursive: true, force: true }); }
});

async function scenario(fail) {
  const directory = temp(); const state = path.join(directory, 'state'); fs.mkdirSync(state);
  const oldDir = path.join(directory, 'old'); const newDir = path.join(directory, 'next'); fs.mkdirSync(oldDir); fs.mkdirSync(newDir);
  const fixture = path.join(directory, 'fixture.mjs');
  fs.writeFileSync(fixture, `import http from 'node:http';const s=http.createServer((q,r)=>{r.statusCode=process.env.ROLE==='auth'?(q.method==='POST'&&q.headers.origin&&q.headers['content-type']==='application/json'?401:403):200;r.end(process.env.MARKER)});s.listen(Number(process.env.PORT),'127.0.0.1');process.on('SIGTERM',()=>s.close(()=>process.exit(0)));`);
  const ports = { auth: await port(), backend: await port(), web: await port() };
  const commands = marker => ['auth', 'backend', 'web'].map(name => ({ name, command: process.execPath, args: [fixture], cwd: directory, env: { ...process.env, ROLE: name, PORT: String(ports[name]), MARKER: marker } }));
  const urls = { auth: `http://127.0.0.1:${ports.auth}/api/auth/session`, backend: `http://127.0.0.1:${ports.backend}/health`, web: `http://127.0.0.1:${ports.web}/auth/sign-in` };
  const previous = { revision: 'old', directory: oldDir, commands: commands('old'), processes: startProcesses(commands('old'), path.join(directory, 'old-logs')) };
  fs.symlinkSync(oldDir, path.join(state, 'current')); atomicJSON(path.join(oldDir, 'receipt.json'), previous);
  fs.writeFileSync(path.join(directory, 'business-data'), 'preserve this data');
  let cleanup = previous.processes;
  try {
    for (let i = 0; i < 50 && !await healthy(urls); i++) await sleep(50);
    assert.ok(await healthy(urls));
    const next = commands('new');
    if (fail) next[2].command = path.join(directory, 'missing-web');
    const action = () => activate({ previous, commands: next, revision: 'new', directory: newDir, state, runtimeState: directory, urls, timeoutMs: 3000 });
    if (fail) {
      await assert.rejects(action, /Could not launch web/);
      const receipt = JSON.parse(fs.readFileSync(path.join(oldDir, 'receipt.json')));
      cleanup = receipt.processes;
      assert.equal(fs.realpathSync(path.join(state, 'current')), oldDir);
      assert.equal(await (await fetch(urls.backend)).text(), 'old');
      assert.equal(await (await fetch(urls.web)).text(), 'old');
    } else {
      const receipt = await action(); cleanup = receipt.processes;
      assert.equal(fs.realpathSync(path.join(state, 'current')), newDir);
      assert.equal(await (await fetch(urls.backend)).text(), 'new');
      assert.equal(await (await fetch(urls.web)).text(), 'new');
    }
    assert.equal(fs.readFileSync(path.join(directory, 'business-data'), 'utf8'), 'preserve this data');
  } finally { await stopProcesses(cleanup); fs.rmSync(directory, { recursive: true, force: true }); }
}

test('successful activation switches all three actual processes', () => scenario(false));
test('partial startup failure restores all previous processes and keeps business data', () => scenario(true));

test('deployment mutex excludes concurrent runs and is not inherited by long-lived descendants', async () => {
  const directory = temp(); const state = path.join(directory, 'state'); fs.mkdirSync(state);
  fs.mkdirSync(path.join(directory, '.config/seller-ops-cd'), { recursive: true });
  const helper = path.join(directory, 'worker.mjs'); const pidFile = path.join(directory, 'child.pid');
  fs.writeFileSync(helper, `import fs from 'node:fs';import {spawn} from 'node:child_process';const child=spawn('sleep',['60'],{detached:true,stdio:'ignore'});child.unref();fs.writeFileSync(${JSON.stringify(pidFile)},String(child.pid));await new Promise(r=>setTimeout(r,500));`);
  fs.writeFileSync(path.join(directory, '.config/seller-ops-cd/dev.env'), `STATE_DIR='${state}'\nNATIVE_RUNTIME_FILE=/unused\nNATIVE_DEPLOY_SCRIPT='${helper}'\nEXPECTED_BUSINESS_DATABASE=seller_ops_gorm_v2\nLOCK_WAIT_SECONDS=0\nNODE_BIN='${process.execPath}'\n`);
  const env = { ...process.env, HOME: directory, SSH_ORIGINAL_COMMAND: `deploy ${'a'.repeat(40)}` };
  const entry = path.join(root, 'deploy-dev.sh');
  const first = spawn('bash', [entry], { env, stdio: 'ignore' });
  const finished = new Promise(resolve => first.on('exit', resolve));
  let child;
  try {
    for (let i = 0; i < 100 && !fs.existsSync(pidFile); i++) await sleep(10);
    assert.ok(fs.existsSync(pidFile)); child = Number(fs.readFileSync(pidFile));
    assert.equal(spawnSync('bash', [entry], { env }).status, 75, 'a concurrent deployment must remain excluded');
    assert.equal(await finished, 0);
    process.kill(child, 0);
    assert.equal(spawnSync('flock', ['-n', path.join(state, 'native-deploy.lock'), 'true']).status, 0, 'child remains alive but does not retain the deployment lock');
  } finally { if (child) process.kill(child, 'SIGTERM'); fs.rmSync(directory, { recursive: true, force: true }); }
});
