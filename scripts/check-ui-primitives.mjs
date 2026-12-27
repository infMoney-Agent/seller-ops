import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const webSrcDir = resolve(root, 'apps/web/src');
const featuresDir = resolve(root, 'apps/web/src/features');
const baselinePath = resolve(root, 'docs/ui-primitives-baseline.json');

const FORBIDDEN_IN_SHOW_MODAL_RE =
  /^(sonner|@\/components\/ui\/(sonner|toast|dialog|alert-dialog|sheet|popover|dropdown-menu|select|tooltip|context-menu|hover-card|menubar))$/;
const PASCAL_COMPONENT_RE = /^[A-Z][A-Za-z0-9]*[a-z][A-Za-z0-9]*$/;

function walkFiles(dir, extRe, acc = []) {
  for (const entry of readdirSync(dir, { withFileTypes: true }).toSorted((a, b) =>
    a.name.localeCompare(b.name)
  )) {
    const full = resolve(dir, entry.name);
    if (entry.isDirectory()) {
      walkFiles(full, extRe, acc);
    } else if (entry.isFile() && extRe.test(entry.name)) {
      acc.push(full);
    }
  }
  return acc;
}

function resolveWebImport(fromFile, spec, contentMap) {
  let base;
  if (spec.startsWith('@/')) {
    base = resolve(webSrcDir, spec.slice(2));
  } else if (spec.startsWith('.')) {
    base = resolve(dirname(fromFile), spec);
  } else {
    return null;
  }
  for (const cand of [
    base,
    `${base}.tsx`,
    `${base}.ts`,
    resolve(base, 'index.tsx'),
    resolve(base, 'index.ts')
  ]) {
    if (contentMap.has(cand)) return cand;
  }
  return null;
}

function parseImportSpecs(src) {
  const specs = [];
  const lines = src.split(/\r?\n/);

  // 1. Static imports (single or multi-line)
  const staticRe = /import\s+(type\s+)?([\s\S]*?)\s+from\s+['"]([^'"]+)['"]/g;
  let m;
  while ((m = staticRe.exec(src))) {
    const isTypeOnly = Boolean(m[1]);
    if (isTypeOnly) continue;
    const clause = m[2].trim();
    const spec = m[3];
    const lineNum = src.slice(0, m.index).split(/\r?\n/).length;
    const curLine = lines[lineNum - 1] ?? '';
    const prevLine = lineNum > 1 ? (lines[lineNum - 2] ?? '') : '';
    const ignored = curLine.includes('ui-guard-ignore') || prevLine.includes('ui-guard-ignore');

    // Determine whether this import brings in a React component (PascalCase value or namespace)
    let importsComponent = false;
    const withoutBraces = clause.replace(/\{[\s\S]*?\}/g, '').trim();
    if (withoutBraces.startsWith('* as ')) {
      importsComponent = true;
    } else {
      for (const token of withoutBraces.split(',')) {
        const clean = token.trim();
        if (PASCAL_COMPONENT_RE.test(clean)) {
          importsComponent = true;
          break;
        }
      }
    }
    const braceMatch = clause.match(/\{([\s\S]*?)\}/);
    if (!importsComponent && braceMatch) {
      for (const rawItem of braceMatch[1].split(',')) {
        const item = rawItem.trim();
        if (!item || item.startsWith('type ')) continue;
        const localName = item.split(/\s+as\s+/).pop()?.trim() ?? '';
        if (PASCAL_COMPONENT_RE.test(localName)) {
          importsComponent = true;
          break;
        }
      }
    }

    specs.push({ spec, line: lineNum, ignored, importsComponent });
  }

  // 2. Dynamic imports: dynamic(() => import('...')) / import('...')
  const dynRe = /import\(\s*['"]([^'"]+)['"]\s*\)/g;
  while ((m = dynRe.exec(src))) {
    const spec = m[1];
    const lineNum = src.slice(0, m.index).split(/\r?\n/).length;
    const curLine = lines[lineNum - 1] ?? '';
    const prevLine = lineNum > 1 ? (lines[lineNum - 2] ?? '') : '';
    const ignored = curLine.includes('ui-guard-ignore') || prevLine.includes('ui-guard-ignore');
    specs.push({ spec, line: lineNum, ignored, importsComponent: true });
  }

  return specs;
}

function scanTopLayerModalOverlays() {
  const allWebFiles = walkFiles(webSrcDir, /\.(ts|tsx)$/);
  const contentMap = new Map(allWebFiles.map((f) => [f, readFileSync(f, 'utf8')]));
  const showModalFiles = allWebFiles.filter((f) => /\.showModal\s*\(/.test(contentMap.get(f)));
  const violations = [];

  for (const hostFile of showModalFiles) {
    const hostRel = relative(root, hostFile).replaceAll('\\', '/');
    const visited = new Set([hostFile]);
    const queue = [[hostFile, [hostRel]]];

    while (queue.length > 0) {
      const [curFile, chain] = queue.shift();
      const src = contentMap.get(curFile) ?? '';
      for (const entry of parseImportSpecs(src)) {
        if (entry.ignored) continue;
        if (FORBIDDEN_IN_SHOW_MODAL_RE.test(entry.spec)) {
          violations.push({
            host: hostRel,
            file: relative(root, curFile).replaceAll('\\', '/'),
            line: entry.line,
            spec: entry.spec,
            chain
          });
          continue;
        }
        if (!entry.importsComponent) continue;
        const nextFile = resolveWebImport(curFile, entry.spec, contentMap);
        if (nextFile && !visited.has(nextFile)) {
          visited.add(nextFile);
          queue.push([nextFile, [...chain, relative(root, nextFile).replaceAll('\\', '/')]]);
        }
      }
    }
  }

  return { hostCount: showModalFiles.length, violations };
}

function walkTsx(dir, acc = []) {
  return walkFiles(dir, /\.tsx$/, acc);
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

const { hostCount: modalHostCount, violations: topLayerViolations } = scanTopLayerModalOverlays();

if (progressViolations.length > 0 || buttonViolations.length > 0 || topLayerViolations.length > 0) {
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
  if (topLayerViolations.length > 0) {
    console.error(
      '\n[ui:check] Root-mounted toast or body-portaled overlay detected inside a native <dialog>.showModal() tree.'
    );
    console.error(
      'Native showModal() dialogs live in the browser Top Layer, so sonner/toast and body-portaled @/components/ui/{dialog,popover,select,...} render behind the modal backdrop and become inert.'
    );
    console.error(
      'Use inline role="status"/role="alert" banners or nested native <dialog>.showModal() instead:'
    );
    for (const v of topLayerViolations) {
      console.error(`  - ${v.file}:${v.line} imports "${v.spec}"`);
      console.error(`    reachable from showModal() host: ${v.chain.join(' -> ')}`);
    }
  }
  process.exit(1);
}

if (improvements.length > 0) {
  console.log(
    `[ui:check] Passed! ${improvements.length} file(s) reduced native <button> count (${modalHostCount} showModal() hosts checked, 0 top-layer overlay leaks); run "npm run ui:check -- --update-baseline" to tighten the ratchet.`
  );
} else {
  console.log(
    `[ui:check] Passed: 0 native <progress>, 0 new native <button> across ${files.length} feature TSX files; 0 top-layer overlay leaks across ${modalHostCount} showModal() hosts.`
  );
}
