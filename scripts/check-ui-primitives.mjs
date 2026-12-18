import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const featuresDir = resolve(root, 'apps/web/src/features');
const baselinePath = resolve(root, 'docs/ui-primitives-baseline.json');

function walkTsx(dir, acc = []) {
  for (const entry of readdirSync(dir, { withFileTypes: true }).toSorted((a, b) =>
    a.name.localeCompare(b.name)
  )) {
    const full = resolve(dir, entry.name);
    if (entry.isDirectory()) {
      walkTsx(full, acc);
    } else if (entry.isFile() && entry.name.endsWith('.tsx')) {
      acc.push(full);
    }
  }
  return acc;
}

function scanFile(filePath) {
  const lines = readFileSync(filePath, 'utf8').split(/\r?\n/);
  const rawProgressLines = [];
  const rawButtonLines = [];

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    const prev = i > 0 ? lines[i - 1] : '';
    if (line.includes('ui-guard-ignore') || prev.includes('ui-guard-ignore')) {
      continue;
    }
    if (/<progress\b/.test(line)) {
      rawProgressLines.push(i + 1);
    }
    if (/<button\b/.test(line)) {
      rawButtonLines.push(i + 1);
    }
  }

  return { rawProgressLines, rawButtonLines };
}

const files = walkTsx(featuresDir);
const progressViolations = [];
const currentRawButtons = {};

for (const filePath of files) {
  const rel = relative(root, filePath).replaceAll('\\', '/');
  const { rawProgressLines, rawButtonLines } = scanFile(filePath);
  if (rawProgressLines.length > 0) {
    progressViolations.push({ file: rel, lines: rawProgressLines });
  }
  if (rawButtonLines.length > 0) {
    currentRawButtons[rel] = rawButtonLines.length;
  }
}

const updateBaseline = process.argv.includes('--update-baseline');
if (updateBaseline) {
  if (progressViolations.length > 0) {
    console.error('Cannot update baseline while native <progress> exists:');
    for (const v of progressViolations) {
      console.error(`  - ${v.file}:${v.lines.join(',')}`);
    }
    process.exit(1);
  }
  const payload = {
    version: 1,
    description:
      'Ratchet baseline for legacy native <button> usage in apps/web/src/features. New files and increases are forbidden; use @/components/ui/button instead. Native <progress> is strictly 0.',
    rawButtonMaxByFile: currentRawButtons
  };
  writeFileSync(baselinePath, JSON.stringify(payload, null, 2) + '\n');
  console.log(
    `Updated ${relative(root, baselinePath)} (${Object.keys(currentRawButtons).length} legacy files tracked, total ${Object.values(currentRawButtons).reduce((a, b) => a + b, 0)} native <button>).`
  );
  process.exit(0);
}

if (!existsSync(baselinePath)) {
  console.error(
    `Missing ${relative(root, baselinePath)}. Run "npm run ui:check -- --update-baseline" to initialize.`
  );
  process.exit(1);
}

const baseline = JSON.parse(readFileSync(baselinePath, 'utf8'));
const maxMap = baseline.rawButtonMaxByFile ?? {};
const buttonViolations = [];
const improvements = [];

for (const [file, count] of Object.entries(currentRawButtons)) {
  const allowed = maxMap[file] ?? 0;
  if (count > allowed) {
    buttonViolations.push({ file, count, allowed });
  } else if (count < allowed) {
    improvements.push({ file, count, allowed });
  }
}

for (const [file, allowed] of Object.entries(maxMap)) {
  if (!(file in currentRawButtons) && allowed > 0) {
    improvements.push({ file, count: 0, allowed });
  }
}

if (progressViolations.length > 0 || buttonViolations.length > 0) {
  if (progressViolations.length > 0) {
    console.error(
      '\n[ui:check] Native <progress> is forbidden in apps/web/src/features. Use @/components/ui/progress or @/components/ui/task-progress-banner:'
    );
    for (const v of progressViolations) {
      console.error(`  - ${v.file} (line ${v.lines.join(', ')})`);
    }
  }
  if (buttonViolations.length > 0) {
    console.error(
      '\n[ui:check] New native <button> detected in apps/web/src/features. Use @/components/ui/button (<Button variant=... size=...>) instead:'
    );
    for (const v of buttonViolations) {
      console.error(
        `  - ${v.file}: found ${v.count}, allowed max ${v.allowed} (add // ui-guard-ignore on the line above only for non-button semantic triggers such as full-card clicks)`
      );
    }
  }
  process.exit(1);
}

if (improvements.length > 0) {
  console.log(
    `[ui:check] Passed! ${improvements.length} file(s) reduced native <button> count; run "npm run ui:check -- --update-baseline" to tighten the ratchet.`
  );
} else {
  console.log(
    `[ui:check] Passed: 0 native <progress>, 0 new native <button> across ${files.length} feature TSX files.`
  );
}
