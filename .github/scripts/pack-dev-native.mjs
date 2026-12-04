import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';

const [directory, revision] = process.argv.slice(2);
if (!/^[a-f0-9]{40}$/.test(revision || '')) throw new Error('Expected commit SHA');
const services = {};
for (const [name, file] of Object.entries({ auth: 'bin/seller-auth', backend: 'bin/seller-backend', web: 'web/apps/web/server.js' })) {
  if (fs.readFileSync(path.join(directory, `${name}.revision`), 'utf8').trim() !== revision) throw new Error(`${name} artifact is from a different commit`);
  services[name] = { revision, path: file, sha256: crypto.createHash('sha256').update(fs.readFileSync(path.join(directory, file))).digest('hex') };
}
fs.writeFileSync(path.join(directory, 'manifest.json'), JSON.stringify({ revision, services }, null, 2));
