import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import zlib from 'node:zlib';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { once } from 'node:events';

const MAX_UPLOAD = 256 * 1024 * 1024;
const MAX_UNPACKED = 512 * 1024 * 1024;
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
const hash = value => crypto.createHash('sha256').update(value).digest('hex');
const requireValue = (value, message) => { if (!value) throw new Error(message); };
const readJSON = file => JSON.parse(fs.readFileSync(file, 'utf8'));

export function atomicJSON(file, value) {
  fs.writeFileSync(`${file}.next`, JSON.stringify(value, null, 2), { mode: 0o600 });
  fs.renameSync(`${file}.next`, file);
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: 'utf8', ...options });
  // Do not include argv or environment: they can contain private runtime settings.
  requireValue(result.status === 0, `${path.basename(command)} failed: ${(result.stderr || '').slice(-1500)}`);
  return result.stdout;
}

export function validateArchive(compressed) {
  const tar = zlib.gunzipSync(compressed, { maxOutputLength: MAX_UNPACKED });
  const text = b => b.toString('utf8').replace(/\0.*$/s, '');
  let nextName, nextLink, pax = {};
  const names = new Set();
  const links = new Set();
  for (let at = 0; at + 512 <= tar.length;) {
    const header = tar.subarray(at, at + 512);
    if (header.every(x => x === 0)) break;
    const size = parseInt(text(header.subarray(124, 136)).trim() || '0', 8);
    requireValue(Number.isSafeInteger(size) && size >= 0 && at + 512 + size <= tar.length, 'Invalid tar length');
    const body = tar.subarray(at + 512, at + 512 + size);
    const type = String.fromCharCode(header[156]);
    let name = text(header.subarray(0, 100));
    const prefix = text(header.subarray(345, 500));
    if (prefix) name = `${prefix}/${name}`;
    let link = text(header.subarray(157, 257));
    at += 512 + Math.ceil(size / 512) * 512;
    if (type === 'L') { nextName = text(body); continue; }
    if (type === 'K') { nextLink = text(body); continue; }
    if (type === 'x' || type === 'g') {
      const values = {};
      for (let p = 0; p < body.length;) {
        const space = body.indexOf(32, p);
        const length = Number(body.subarray(p, space).toString());
        requireValue(space > p && length > 0 && p + length <= body.length, 'Invalid PAX metadata');
        const entry = body.subarray(space + 1, p + length - 1).toString();
        const equal = entry.indexOf('=');
        values[entry.slice(0, equal)] = entry.slice(equal + 1);
        p += length;
      }
      pax = { ...pax, ...values };
      continue;
    }
    name = nextName || pax.path || name;
    link = nextLink || pax.linkpath || link;
    nextName = nextLink = undefined;
    pax = {};
    requireValue(!path.posix.isAbsolute(name) && !name.split('/').includes('..'), 'Archive path escapes release');
    const normalized = path.posix.normalize(name).replace(/\/$/, '');
    if (normalized === '.') continue;
    requireValue(/^(bin|web)(\/|$)|^(manifest\.json|auth\.revision|backend\.revision|web\.revision)$/.test(normalized), 'Unexpected archive entry');
    requireValue(!names.has(normalized), 'Duplicate archive entry');
    for (const parent of links) requireValue(!normalized.startsWith(`${parent}/`), 'Archive writes through a link');
    names.add(normalized);
    requireValue(['0', '\0', '5', '1', '2'].includes(type), 'Unsupported archive entry type');
    if (type === '1' || type === '2') {
      const destination = type === '2' ? path.posix.resolve('/release', path.posix.dirname(normalized), link) : path.posix.resolve('/release', link);
      requireValue(destination.startsWith('/release/') && !path.posix.isAbsolute(link), 'Archive link escapes release');
      if (type === '1') requireValue(names.has(path.posix.normalize(link)) && !links.has(path.posix.normalize(link)), 'Invalid archive hard link');
      links.add(normalized);
    }
  }
}

export function validateManifest(directory, revision) {
  const manifest = readJSON(path.join(directory, 'manifest.json'));
  requireValue(manifest.revision === revision, 'Artifact revision differs from requested dev revision');
  for (const [service, file] of Object.entries({ auth: 'bin/seller-auth', backend: 'bin/seller-backend', web: 'web/apps/web/server.js' })) {
    const item = manifest.services?.[service];
    requireValue(item?.revision === revision && item.path === file, `Incorrect ${service} artifact version`);
    const content = fs.readFileSync(path.join(directory, file));
    requireValue(hash(content) === item.sha256, `${service} artifact checksum mismatch`);
    if (service !== 'web') {
      requireValue(content.subarray(0, 4).equals(Buffer.from([127, 69, 76, 70])) && content.readUInt16LE(18) === 62, `Expected Linux amd64 ${service}`);
      fs.chmodSync(path.join(directory, file), 0o700);
    }
  }
  return manifest;
}

export function validateDatabase(runtime, expected) {
  let dsn = runtime.backend.MYSQL_DSN;
  if (!dsn && runtime.backend.ENV_FILE) {
    const match = fs.readFileSync(runtime.backend.ENV_FILE, 'utf8').match(/^\s*(?:export\s+)?MYSQL_DSN\s*=\s*(.*)$/m);
    dsn = match?.[1]?.trim().replace(/^(['"])(.*)\1$/, '$2');
  }
  const database = dsn?.match(/@tcp\([^)]*\)\/([^?]+)/)?.[1];
  requireValue(database === expected && database !== 'seller_screening_prod', 'Development business database does not match configured isolated database');
  const authDatabase = runtime.auth.DATABASE_URL?.match(/@tcp\([^)]*\)\/([^?]+)/)?.[1];
  requireValue(authDatabase && authDatabase !== database, 'Authentication and business databases must remain separate');
  for (const env of [runtime.backend, runtime.web]) {
    requireValue(!['SCREENING_BROWSER_FIXTURE', 'ECOM_BROWSER_FIXTURE'].some(k => ['1', 'true'].includes(env[k])), 'Browser fixture mode must be disabled');
  }
  return database;
}

function processIdentity(pid) {
  try {
    requireValue(fs.statSync(`/proc/${pid}`).uid === process.getuid(), 'Process belongs to a different user');
    const stat = fs.readFileSync(`/proc/${pid}/stat`, 'utf8');
    const fields = stat.slice(stat.lastIndexOf(')') + 2).split(' ');
    return fields[0] === 'Z' ? null : fields[19];
  } catch (error) { if (error.code === 'ENOENT') return null; throw error; }
}

export async function stopProcesses(records) {
  const live = [];
  for (const record of records) {
    const identity = processIdentity(record.pid);
    if (identity === null) continue;
    requireValue(identity === record.identity, `Refusing to stop replaced ${record.name} process`);
    live.push(record);
  }
  for (const record of live) process.kill(record.pid, 'SIGTERM');
  for (let attempt = 0; attempt < 150; attempt++) {
    if (records.every(r => !r.identity || processIdentity(r.pid) !== r.identity)) return;
    await pause(100);
  }
  for (const record of records) if (record.identity && processIdentity(record.pid) === record.identity) process.kill(record.pid, 'SIGKILL');
  await pause(200);
}

export function startProcesses(commands, logDir) {
  fs.mkdirSync(logDir, { recursive: true, mode: 0o700 });
  const records = [];
  for (const command of commands) {
    const fd = fs.openSync(path.join(logDir, `${command.name}.log`), 'a', 0o600);
    const child = spawn(command.command, command.args, { cwd: command.cwd, env: command.env, detached: true, stdio: ['ignore', fd, fd] });
    child.on('error', () => {});
    child.unref();
    fs.closeSync(fd);
    if (!child.pid) { const error = new Error(`Could not launch ${command.name}`); error.processes = records; throw error; }
    records.push({ name: command.name, pid: child.pid, identity: processIdentity(child.pid) });
  }
  return records;
}

async function httpStatus(url, options = {}) {
  const response = await fetch(url, { ...options, redirect: 'manual', signal: AbortSignal.timeout(2500) });
  await response.arrayBuffer();
  return response.status;
}

export async function healthy(urls) {
  try {
    return await httpStatus(urls.backend) === 200 && await httpStatus(urls.auth, { method: 'POST', headers: { 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1', Origin: urls.origin || new URL(urls.web).origin }, body: '{}' }) === 401 && [200, 302, 307].includes(await httpStatus(urls.web));
  } catch { return false; }
}

async function waitHealthy(urls, timeoutMs) {
  const until = Date.now() + timeoutMs;
  do { if (await healthy(urls)) return true; await pause(300); } while (Date.now() < until);
  return false;
}

export function resolveLogDir(directory, configuredLogDir) {
  const candidates = [process.env.SELLER_OPS_LOG_DIR, configuredLogDir, '/var/log/seller-ops'].filter(Boolean);
  for (const candidate of candidates) {
    try {
      fs.accessSync(candidate, fs.constants.W_OK);
      return candidate;
    } catch {
      // Directory not initialized or not writable by current user; try next candidate.
    }
  }
  return path.join(directory, 'logs');
}

export async function activate({ previous, commands, revision, directory, state, runtimeState, logDir, urls, timeoutMs = 60000 }) {
  await stopProcesses(previous.processes);
  let processes = [];
  const effectiveLogDir = resolveLogDir(directory, logDir);
  try {
    processes = startProcesses(commands, effectiveLogDir);
    atomicJSON(path.join(runtimeState, 'processes.json'), processes.map(({ name, pid }) => ({ name, pid })));
    requireValue(await waitHealthy(urls, timeoutMs), 'Native release did not pass backend/auth/web health checks');
    const receipt = { revision, directory, logDir: effectiveLogDir, commands, processes, urls, deployedAt: new Date().toISOString() };
    atomicJSON(path.join(directory, 'receipt.json'), receipt);
    const next = path.join(state, 'current.next');
    fs.rmSync(next, { force: true });
    fs.symlinkSync(directory, next);
    fs.renameSync(next, path.join(state, 'current'));
    return receipt;
  } catch (error) {
    console.error('Activation failed; restoring the previous native processes');
    processes = error.processes || processes;
    await stopProcesses(processes);
    const restored = startProcesses(previous.commands, path.join(state, 'rollback-logs'));
    atomicJSON(path.join(runtimeState, 'processes.json'), restored.map(({ name, pid }) => ({ name, pid })));
    previous.processes = restored;
    atomicJSON(path.join(state, 'last-rollback.json'), previous);
    // The current release must contain the newly restored PIDs for the next deploy.
    if (previous.directory) atomicJSON(path.join(previous.directory, 'receipt.json'), previous);
    requireValue(await waitHealthy(urls, timeoutMs), 'Previous native processes could not be restored; inspect private rollback logs');
    throw error;
  }
}

function legacyReceipt(runtime) {
  const records = readJSON(path.join(runtime.state, 'processes.json'));
  const commands = [
    { name: 'auth', command: path.join(runtime.state, 'bin/seller-auth'), args: [], cwd: path.join(runtime.root, 'apps/auth'), env: runtime.auth },
    { name: 'backend', command: path.join(runtime.state, 'bin/seller-backend'), args: ['serve'], cwd: path.join(runtime.root, 'apps/backend'), env: runtime.backend },
    { name: 'web', command: runtime.node, args: [path.join(runtime.root, 'apps/web/node_modules/next/dist/bin/next'), 'start', '--hostname', '127.0.0.1', '--port', '18443'], cwd: path.join(runtime.root, 'apps/web'), env: runtime.web },
  ];
  const processes = commands.map(command => {
    const record = records.find(r => r.name === command.name);
    requireValue(record?.pid > 1, `Missing current ${command.name} process`);
    requireValue(fs.realpathSync(`/proc/${record.pid}/cwd`) === command.cwd, `Unexpected ${command.name} working directory`);
    if (command.name !== 'web') requireValue(fs.readFileSync(`/proc/${record.pid}/cmdline`, 'utf8').split('\0')[0] === command.command, `Unexpected ${command.name} executable`);
    return { ...record, identity: processIdentity(record.pid) };
  });
  return { revision: 'pre-native-cd', commands, processes };
}

async function receiveBundle(destination) {
  const file = fs.createWriteStream(destination, { mode: 0o600 });
  const digest = crypto.createHash('sha256');
  let header = Buffer.alloc(0), expected, bytes = 0;
  try {
    for await (let chunk of process.stdin) {
      if (!expected) {
        const newline = chunk.indexOf(10);
        if (newline === -1) { header = Buffer.concat([header, chunk]); requireValue(header.length <= 64, 'Invalid bundle checksum header'); continue; }
        header = Buffer.concat([header, chunk.subarray(0, newline)]);
        expected = header.toString();
        requireValue(/^[a-f0-9]{64}$/.test(expected), 'Expected SHA-256 header followed by native artifact bundle');
        chunk = chunk.subarray(newline + 1);
      }
      bytes += chunk.length;
      requireValue(bytes <= MAX_UPLOAD, 'Native artifact bundle exceeds upload limit');
      digest.update(chunk);
      if (!file.write(chunk)) await once(file, 'drain');
    }
    file.end(); await once(file, 'finish');
    requireValue(expected && bytes > 0 && digest.digest('hex') === expected, 'Native artifact transport checksum mismatch');
    return expected;
  } catch (error) { file.destroy(); throw error; }
}

async function verifyHead(revision) {
  const result = await fetch(`https://api.github.com/repos/infMoney-Agent/seller-ops/git/ref/heads/dev?revision=${revision}&_=${Date.now()}`, { headers: { 'User-Agent': 'seller-ops-native-cd', 'Cache-Control': 'no-cache' }, signal: AbortSignal.timeout(20000) });
  requireValue(result.ok, 'Could not verify the live GitHub dev ref');
  requireValue((await result.json()).object?.sha === revision, 'Refusing a superseded dev release');
}

async function main() {
  const [revision, state, runtimeFile, expectedDatabase] = process.argv.slice(2);
  requireValue((revision === '--resume' || /^[a-f0-9]{40}$/.test(revision || '')) && path.isAbsolute(state || ''), 'Invalid native deployment arguments');
  process.umask(0o077);
  const runtime = readJSON(runtimeFile);
  const database = validateDatabase(runtime, expectedDatabase);
  if (revision === '--resume') {
    const directory = fs.realpathSync(path.join(state, 'current'));
    const previous = readJSON(path.join(directory, 'receipt.json'));
    if (await healthy(previous.urls)) { console.log(`Native revision ${previous.revision} is already healthy`); return; }
    await activate({ previous, commands: previous.commands, revision: previous.revision, directory, state, runtimeState: runtime.state, logDir: runtime.logDir, urls: previous.urls });
    console.log(`Resumed native revision ${previous.revision}`);
    return;
  }
  await verifyHead(revision);
  fs.mkdirSync(path.join(state, 'releases'), { recursive: true, mode: 0o700 });
  const scratch = fs.mkdtempSync(path.join(state, 'incoming-'));
  try {
    const archive = path.join(scratch, 'release.tar.gz');
    const digest = await receiveBundle(archive);
    validateArchive(fs.readFileSync(archive));
    const stage = path.join(scratch, 'unpacked'); fs.mkdirSync(stage);
    run('tar', ['xzf', archive, '--no-same-owner', '--no-same-permissions', '-C', stage]);
    const manifest = validateManifest(stage, revision);
    await verifyHead(revision);
    const urls = { backend: `http://${runtime.backend.BACKEND_ADDR}/health`, auth: 'http://127.0.0.1:8080/sellerops.auth.v1.AuthService/GetSession', web: 'http://127.0.0.1:18443/auth/sign-in', origin: runtime.auth.APP_ORIGIN.split(',')[0].trim() };
    const current = path.join(state, 'current');
    const previous = fs.existsSync(current) ? readJSON(path.join(current, 'receipt.json')) : legacyReceipt(runtime);
    if (previous.revision === revision && await healthy(urls)) { console.log(`Already deployed healthy native revision ${revision}`); return; }
    // Check the actual schema with the existing dev connection, without applying migrations.
    run(path.join(stage, 'bin/seller-backend'), ['migrate'], { env: { ...runtime.backend, MIGRATE_MODE: 'dry-run' }, cwd: path.join(runtime.root, 'apps/backend'), timeout: 60000 });
    run(runtime.node, ['--check', path.join(stage, 'web/apps/web/server.js')]);
    const directory = path.join(state, 'releases', `${revision}-${digest.slice(0, 12)}`);
    requireValue(!fs.existsSync(directory), 'Release directory already exists; inspect previous attempt before retrying');
    fs.renameSync(stage, directory);
    atomicJSON(path.join(directory, 'previous.json'), previous);
    const commands = [
      { name: 'auth', command: path.join(directory, 'bin/seller-auth'), args: [], cwd: path.join(runtime.root, 'apps/auth'), env: runtime.auth },
      { name: 'backend', command: path.join(directory, 'bin/seller-backend'), args: ['serve'], cwd: path.join(runtime.root, 'apps/backend'), env: runtime.backend },
      { name: 'web', command: runtime.node, args: [path.join(directory, 'web/apps/web/server.js')], cwd: path.join(directory, 'web/apps/web'), env: { ...runtime.web, HOSTNAME: '127.0.0.1', PORT: '18443' } },
    ];
    await activate({ previous, commands, revision, directory, state, runtimeState: runtime.state, logDir: runtime.logDir, urls });
    // Keep source-owned runtime configuration untouched; receipt and PID file describe the active release.
    atomicJSON(path.join(directory, 'verification.json'), { revision, database, services: manifest.services, health: 'passed' });
    console.log(`Deployed native dev revision ${revision}; auth, backend and web verified; database ${database}`);
  } finally { fs.rmSync(scratch, { recursive: true, force: true }); }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  main().catch(error => { console.error(`Native deployment failed: ${error.message}`); process.exitCode = 1; });
}
