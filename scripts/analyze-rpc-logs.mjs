#!/usr/bin/env node
import fs from 'node:fs';
import readline from 'node:readline';

const DEFAULT_LOGS = [
  '/var/log/seller-ops/backend.log',
  '/var/log/seller-ops/web.log',
  '/var/log/seller-ops/auth.log'
];

function parseArgs(argv) {
  const opts = {
    files: [],
    sinceMinutes: 0,
    slowMs: 300,
    top: 10,
    failP95Ms: 0,
    json: false
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--since' && argv[i + 1]) {
      opts.sinceMinutes = Number(argv[++i]) || 0;
    } else if (arg === '--slow-ms' && argv[i + 1]) {
      opts.slowMs = Number(argv[++i]) || 300;
    } else if (arg === '--top' && argv[i + 1]) {
      opts.top = Number(argv[++i]) || 10;
    } else if (arg === '--fail-p95-ms' && argv[i + 1]) {
      opts.failP95Ms = Number(argv[++i]) || 0;
    } else if (arg === '--json') {
      opts.json = true;
    } else if (arg === '-h' || arg === '--help') {
      console.log(`用法: node scripts/analyze-rpc-logs.mjs [日志文件路径...] [选项]

选项:
  --since <分钟>       仅统计最近 N 分钟内的日志（默认全部）
  --slow-ms <毫秒>     慢请求阈值（默认 300ms）
  --top <数量>         展示最慢请求条数（默认 10）
  --fail-p95-ms <毫秒> 若任意接口 P95 超过该阈值则以退出码 1 结束
  --json               输出 JSON 格式结果

默认读取: ${DEFAULT_LOGS.join(', ')}`);
      process.exit(0);
    } else if (!arg.startsWith('-')) {
      opts.files.push(arg);
    }
  }
  if (opts.files.length === 0) {
    opts.files = DEFAULT_LOGS.filter((p) => fs.existsSync(p));
  }
  return opts;
}

function percentile(sorted, p) {
  if (sorted.length === 0) return 0;
  const idx = Math.min(sorted.length - 1, Math.ceil((p / 100) * sorted.length) - 1);
  return sorted[Math.max(0, idx)];
}

function round2(n) {
  return Math.round(n * 100) / 100;
}

async function readRecords(files, cutoffMs) {
  const byKey = new Map();
  const slowest = [];
  let totalParsed = 0;

  for (const file of files) {
    if (!fs.existsSync(file)) continue;
    const rl = readline.createInterface({
      input: fs.createReadStream(file, { encoding: 'utf8' }),
      crlfDelay: Infinity
    });
    for await (const line of rl) {
      const start = line.indexOf('{');
      if (start < 0) continue;
      let entry;
      try {
        entry = JSON.parse(line.slice(start));
      } catch {
        continue;
      }
      if (!entry || typeof entry !== 'object') continue;
      const event = String(entry.event || '');
      if (!event.startsWith('rpc.')) continue;
      const duration = Number(entry.duration_ms);
      if (!Number.isFinite(duration)) continue;

      const tsRaw = entry.time || entry.timestamp || '';
      const tsMs = tsRaw ? Date.parse(tsRaw) : NaN;
      if (cutoffMs > 0 && Number.isFinite(tsMs) && tsMs < cutoffMs) continue;

      const service = String(entry.service || entry.caller || entry.target || 'web');
      const procedure = String(entry.procedure || 'unknown');
      const status = String(entry.code || entry.status || 'ok');
      const isErr = status !== 'ok' && status !== '0' && status !== '';
      const key = `${service} ${event} ${procedure}`;

      let bucket = byKey.get(key);
      if (!bucket) {
        bucket = { service, event, procedure, durations: [], errors: 0 };
        byKey.set(key, bucket);
      }
      bucket.durations.push(duration);
      if (isErr) bucket.errors++;
      totalParsed++;

      slowest.push({
        duration_ms: duration,
        service,
        event,
        procedure,
        status,
        trace_id: String(entry.trace_id || ''),
        time: tsRaw
      });
    }
  }
  return { byKey, slowest, totalParsed };
}

async function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.files.length === 0) {
    console.error('未找到可读取的 RPC 日志文件，请通过参数指定文件路径。');
    process.exit(1);
  }
  const cutoffMs = opts.sinceMinutes > 0 ? Date.now() - opts.sinceMinutes * 60_000 : 0;
  const { byKey, slowest, totalParsed } = await readRecords(opts.files, cutoffMs);

  const summary = [];
  for (const b of byKey.values()) {
    b.durations.sort((a, c) => a - c);
    summary.push({
      service: b.service,
      event: b.event,
      procedure: b.procedure,
      count: b.durations.length,
      errors: b.errors,
      p50_ms: round2(percentile(b.durations, 50)),
      p95_ms: round2(percentile(b.durations, 95)),
      p99_ms: round2(percentile(b.durations, 99)),
      max_ms: round2(b.durations[b.durations.length - 1])
    });
  }
  summary.sort((a, b) => b.p95_ms - a.p95_ms);

  slowest.sort((a, b) => b.duration_ms - a.duration_ms);
  const topSlow = slowest.slice(0, opts.top);
  const overThreshold = slowest.filter((r) => r.duration_ms >= opts.slowMs).length;

  if (opts.json) {
    console.log(
      JSON.stringify(
        {
          files: opts.files,
          total_records: totalParsed,
          slow_threshold_ms: opts.slowMs,
          slow_count: overThreshold,
          procedures: summary,
          top_slow: topSlow
        },
        null,
        2
      )
    );
  } else {
    console.log(
      `已解析 ${totalParsed} 条 RPC 日志（文件: ${opts.files.join(', ')}；>=${opts.slowMs}ms 慢请求: ${overThreshold} 条）\n`
    );
    if (summary.length === 0) {
      console.log('暂无符合条件的 RPC 追踪记录。');
    } else {
      console.log('=== 接口耗时统计（按 P95 降序）===');
      console.table(summary);
      console.log(`\n=== Top ${topSlow.length} 最慢请求 ===`);
      console.table(topSlow);
    }
  }

  if (opts.failP95Ms > 0) {
    const breaches = summary.filter((s) => s.p95_ms > opts.failP95Ms);
    if (breaches.length > 0) {
      console.error(
        `P95 超过阈值 ${opts.failP95Ms}ms: ${breaches.map((b) => `${b.procedure}(${b.p95_ms}ms)`).join(', ')}`
      );
      process.exit(1);
    }
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
