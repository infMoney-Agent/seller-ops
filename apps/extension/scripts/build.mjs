import * as esbuild from 'esbuild';
import { copyFile, mkdir, rm, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { deflateSync } from 'node:zlib';

const __dirname = dirname(fileURLToPath(import.meta.url));
const rootDir = resolve(__dirname, '..');
const distDir = join(rootDir, 'dist');
const watch = process.argv.includes('--watch');

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c ^= buf[i];
    for (let k = 0; k < 8; k++) {
      c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
    }
  }
  return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type, data) {
  const typeBuf = Buffer.from(type, 'ascii');
  const lenBuf = Buffer.alloc(4);
  lenBuf.writeUInt32BE(data.length, 0);
  const crcBuf = Buffer.alloc(4);
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
  return Buffer.concat([lenBuf, typeBuf, data, crcBuf]);
}

function generateBrandIconPng(size) {
  const sig = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;

  const raw = Buffer.alloc((size * 4 + 1) * size);
  const radius = size * 0.22;

  for (let y = 0; y < size; y++) {
    const rowStart = y * (size * 4 + 1);
    raw[rowStart] = 0; // filter: none
    for (let x = 0; x < size; x++) {
      const px = rowStart + 1 + x * 4;
      // Rounded square mask
      const dx = Math.max(radius - x, 0, x - (size - 1 - radius));
      const dy = Math.max(radius - y, 0, y - (size - 1 - radius));
      const inside = dx * dx + dy * dy <= radius * radius;
      if (!inside) {
        raw[px] = 0;
        raw[px + 1] = 0;
        raw[px + 2] = 0;
        raw[px + 3] = 0;
        continue;
      }
      // Subtle blue gradient background
      const t = (x + y) / (2 * size);
      let r = Math.round(30 + t * 29);
      let g = Math.round(64 + t * 66);
      let b = Math.round(175 + t * 71);

      // Draw minimalist white upward arrow / sync glyph in center
      const nx = (x + 0.5) / size;
      const ny = (y + 0.5) / size;
      const isStem = Math.abs(nx - 0.5) < 0.085 && ny >= 0.34 && ny <= 0.72;
      const isChevron =
        ny >= 0.24 &&
        ny <= 0.48 &&
        Math.abs(Math.abs(nx - 0.5) - (ny - 0.24)) < 0.085;
      const isBase = ny >= 0.74 && ny <= 0.81 && nx >= 0.28 && nx <= 0.72;

      if (isStem || isChevron || isBase) {
        r = 255;
        g = 255;
        b = 255;
      }

      raw[px] = r;
      raw[px + 1] = g;
      raw[px + 2] = b;
      raw[px + 3] = 255;
    }
  }

  const idat = deflateSync(raw);
  return Buffer.concat([
    sig,
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', idat),
    pngChunk('IEND', Buffer.alloc(0))
  ]);
}

async function copyStaticAssets() {
  await mkdir(join(distDir, 'popup'), { recursive: true });
  await mkdir(join(distDir, 'options'), { recursive: true });
  await mkdir(join(distDir, 'icons'), { recursive: true });

  await copyFile(join(rootDir, 'manifest.json'), join(distDir, 'manifest.json'));
  await copyFile(join(rootDir, 'src/popup/index.html'), join(distDir, 'popup/index.html'));
  await copyFile(join(rootDir, 'src/options/index.html'), join(distDir, 'options/index.html'));

  for (const size of [16, 48, 128]) {
    await writeFile(join(distDir, `icons/icon-${size}.png`), generateBrandIconPng(size));
  }
}

async function main() {
  await rm(distDir, { recursive: true, force: true });
  await copyStaticAssets();

  const common = {
    bundle: true,
    sourcemap: false,
    target: 'chrome120',
    logLevel: 'info'
  };

  const builds = [
    { ...common, format: 'iife', entryPoints: [join(rootDir, 'src/content/amazon-review-launcher.ts')], outfile: join(distDir, 'content/amazon-review-launcher.js') },
    { ...common, format: 'iife', entryPoints: [join(rootDir, 'src/content/amazon-reviews.ts')], outfile: join(distDir, 'content/amazon-reviews.js') },
    {
      ...common,
      format: 'esm',
      entryPoints: [join(rootDir, 'src/background/service-worker.ts')],
      outfile: join(distDir, 'background/service-worker.js')
    },
    {
      ...common,
      format: 'iife',
      entryPoints: [join(rootDir, 'src/content/sellerops-bridge.ts')],
      outfile: join(distDir, 'content/sellerops-bridge.js')
    },
    {
      ...common,
      format: 'iife',
      entryPoints: [join(rootDir, 'src/content/sellersprite-chart.ts')],
      outfile: join(distDir, 'content/sellersprite-chart.js')
    },
    {
      ...common,
      format: 'esm',
      entryPoints: [join(rootDir, 'src/popup/popup.ts')],
      outfile: join(distDir, 'popup/popup.js')
    },
    {
      ...common,
      format: 'esm',
      entryPoints: [join(rootDir, 'src/options/options.ts')],
      outfile: join(distDir, 'options/options.js')
    }
  ];

  if (watch) {
    const contexts = await Promise.all(builds.map((cfg) => esbuild.context(cfg)));
    await Promise.all(contexts.map((ctx) => ctx.watch()));
    console.log('[extension] watching for changes...');
  } else {
    await Promise.all(builds.map((cfg) => esbuild.build(cfg)));
    console.log(`[extension] built successfully into ${distDir}`);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
