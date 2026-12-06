import * as esbuild from 'esbuild';
import { execFileSync } from 'node:child_process';
import { mkdir, rm } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = dirname(fileURLToPath(import.meta.url));
const rootDir = resolve(__dirname, '..');
const tmpDir = join(rootDir, '.test-dist');

await rm(tmpDir, { recursive: true, force: true });
await mkdir(tmpDir, { recursive: true });

try {
  const outFile = join(tmpDir, 'extension.test.mjs');
  await esbuild.build({
    entryPoints: [join(rootDir, 'tests/extension.test.ts')],
    outfile: outFile,
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node22'
  });

  execFileSync(process.execPath, ['--test', outFile], { stdio: 'inherit' });
} finally {
  await rm(tmpDir, { recursive: true, force: true });
}
