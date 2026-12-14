import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import ts from 'typescript';

const directory = await mkdtemp(join(tmpdir(), 'packing-test-'));
try {
  const source = await readFile(
    new URL('../src/features/screening/packing.ts', import.meta.url),
    'utf8'
  );
  const modulePath = join(directory, 'packing.mjs');
  await writeFile(
    modulePath,
    ts.transpileModule(source, {
      compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 }
    }).outputText
  );
  const { analyzePacking, initialPackingInputs } = await import(pathToFileURL(modulePath).href);

  const rankSource = await readFile(
    new URL('../src/features/research/carton-plans.ts', import.meta.url),
    'utf8'
  );
  const rankPath = join(directory, 'rank.mjs');
  await writeFile(
    rankPath,
    ts.transpileModule(rankSource, {
      compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 }
    }).outputText
  );
  const { rankCartons, cartonBound } = await import(pathToFileURL(rankPath).href);
  function check([itemLengthCm, itemWidthCm, itemHeightCm], box) {
    const [boxLengthCm, boxWidthCm, boxHeightCm] = box;
    const analysis = analyzePacking({
      ...initialPackingInputs(null),
      itemLengthCm,
      itemWidthCm,
      itemHeightCm,
      boxLengthCm,
      boxWidthCm,
      boxHeightCm,
      itemGapMm: 0,
      wallThicknessMm: 0
    });
    const plans = rankCartons(analysis);
    assert.ok(plans.length <= 6);
    plans.forEach(({ blocks, count }, i) => {
      assert.ok(count <= cartonBound(analysis));
      assert.ok(!i || plans[i - 1].count >= count);
      assert.equal(
        count,
        blocks.reduce((s, b) => s + b.grid.reduce((a, v) => a * v), 0)
      );
      const ends = blocks.map((b) => b.grid.map((v, j) => b.start[j] + v * b.size[j]));
      ends.forEach((end, k) => {
        assert.ok(end.every((v, j) => v <= box[j] + 1e-8));
        for (let l = 0; l < k; l++)
          assert.ok(
            end.some(
              (v, j) => v <= blocks[l].start[j] + 1e-8 || ends[l][j] <= blocks[k].start[j] + 1e-8
            )
          );
      });
    });
    return plans;
  }
  assert.equal(check([18, 12, 6], [36, 42, 36])[0].count, 42);
  assert.equal(check([18, 12, 6], [30, 30, 6])[0].count, 4);
  assert.equal(check([6, 4, 2], [6, 6, 6])[0].count, 4);
  assert.equal(check([3, 3, 3], [2, 2, 2]).length, 0);
  for (let i = 1; i < 120; i++)
    check([2 + (i % 7), 3 + (i % 5), 1 + (i % 4)], [12 + (i % 19), 11 + (i % 13), 9 + (i % 23)]);

  // 1. Optimal orientation & volumetric weight freight
  const result = analyzePacking(
    {
      mode: 'item-to-package',
      itemLengthCm: 10,
      itemWidthCm: 8,
      itemHeightCm: 6,
      itemWeightG: 75,
      itemGapMm: 1,
      boxLengthCm: 32,
      boxWidthCm: 18,
      boxHeightCm: 25,
      boxWeightG: 120,
      wallThicknessMm: 3
    },
    { freightRateCnyPerKg: 35, volumetricDivisorCm3PerKg: 6000 }
  );
  assert.equal(result.orientations.length, 6);
  assert.equal(result.active.count, 24);
  assert.equal(result.active.nx * result.active.ny * result.active.nz, 24);
  assert.equal(result.isVolumetric, true);
  assert.ok(Math.abs(result.volumetricWeightKg - 2.4) < 1e-3);
  assert.ok(Math.abs(result.actualWeightKg - 1.92) < 1e-3);
  assert.ok(Math.abs(result.billableWeightKg - 2.4) < 1e-3);
  assert.ok(Math.abs(result.unitFreightCny - 3.5) < 1e-2);
  assert.ok(result.tightBoxDimsCm !== null);

  // 2. Oversized item cannot fit -> 0 count
  const empty = analyzePacking(
    {
      mode: 'item-to-package',
      itemLengthCm: 20,
      itemWidthCm: 20,
      itemHeightCm: 20,
      itemWeightG: 100,
      itemGapMm: 0,
      boxLengthCm: 15,
      boxWidthCm: 15,
      boxHeightCm: 15,
      boxWeightG: 50,
      wallThicknessMm: 3
    },
    { freightRateCnyPerKg: 30, volumetricDivisorCm3PerKg: 6000 }
  );
  assert.equal(empty.active.count, 0);
  assert.equal(empty.unitFreightCny, null);
  assert.equal(empty.tightBoxDimsCm, null);

  // 3. Seed from Product fields in both modes
  const product = {
    product_length_cm: '12',
    product_width_cm: '8',
    product_height_cm: '5',
    weight_g: '90',
    package_length_cm: '26',
    package_width_cm: '18',
    package_height_cm: '12',
    package_weight_g: '450',
    carton_length_cm: '54',
    carton_width_cm: '38',
    carton_height_cm: '38',
    carton_weight_g: '800',
    units_per_pack: 4
  };
  const pkgMode = initialPackingInputs(product, 'item-to-package');
  assert.equal(pkgMode.itemLengthCm, 12);
  assert.equal(pkgMode.boxLengthCm, 26);

  const cartonMode = initialPackingInputs(product, 'package-to-carton');
  assert.equal(cartonMode.itemLengthCm, 26);
  assert.equal(cartonMode.boxLengthCm, 54);
} finally {
  await rm(directory, { recursive: true, force: true });
}
