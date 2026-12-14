import type { PackingAnalysis, PackingOrientation } from '../screening/packing';

export type Block = {
  layerOffset?: number;
  size: number[];
  grid: number[];
  start: number[];
};

export type CartonPlan = PackingOrientation & { blocks: Block[] };

export function rankCartons(analysis: PackingAnalysis): CartonPlan[] {
  const box = [analysis.innerLengthCm, analysis.innerWidthCm, analysis.innerHeightCm];
  const seen = new Set<string>();
  const plans: CartonPlan[] = [];
  for (const o of analysis.orientations) {
    const size = [o.unitLengthCm, o.unitWidthCm, o.unitHeightCm];
    if (seen.has(size.join()) || !size.every((v) => v > 0 && Number.isFinite(v))) continue;
    seen.add(size.join());
    const grid = size.map((v, i) => Math.floor((box[i] + 1e-8) / v));
    const count = grid[0] * grid[1] * grid[2];
    if (count > 0 && Number.isSafeInteger(count)) {
      plans.push({
        ...o,
        nx: grid[0],
        ny: grid[1],
        nz: grid[2],
        count,
        blocks: [{ size, grid, start: [0, 0, 0] }]
      });
    }
  }

  // Fixed item and carton volumes make count equivalent to utilization.
  const singles = plans.slice();
  let id = 6;
  for (const a of singles)
    for (const b of singles) {
      if (a === b) continue;
      const [left] = a.blocks;
      const [right] = b.blocks;
      for (const axis of [0, 1, 2]) {
        // Require the upper block to fit on the base.
        if (
          axis === 2 &&
          [0, 1].some((i) => right.grid[i] * right.size[i] > left.grid[i] * left.size[i] + 1e-8)
        )
          continue;
        const limit = left.grid[axis];
        // Sample both ends and the interior for unusually large grids.
        for (let j = 1; j <= Math.min(48, limit); j++) {
          const n =
            limit <= 48 || j <= 12
              ? j
              : j > 36
                ? limit - (48 - j)
                : 12 + Math.floor(((limit - 24) * (j - 12)) / 25);
          const cut = n * left.size[axis];
          const m = Math.floor((box[axis] - cut + 1e-8) / right.size[axis]);
          if (m < 1 || box[axis] - cut - m * right.size[axis] + 1e-8 >= left.size[axis]) continue;
          const count = (a.count / limit) * n + (b.count / right.grid[axis]) * m;
          if (!Number.isSafeInteger(count)) continue;
          const first = { ...left, grid: left.grid.slice() };
          const second = { ...right, grid: right.grid.slice(), start: [0, 0, 0] };
          first.grid[axis] = n;
          second.grid[axis] = m;
          second.start[axis] = cut;
          if (axis === 2) Object.assign(second, { layerOffset: n });
          const blocks = [first, second];
          const label = ['沿长', '沿宽', '分层'][axis] + ' ' + n + '+' + m;
          plans.push({ ...a, index: id++, label, count, blocks });
        }
      }
    }
  // Symmetric pinwheel with an optional rotated centre grid.
  for (const a of singles) {
    const [x, y, h] = a.blocks[0].size;
    if (x <= y) continue;
    const side = Math.min(box[0], box[1]);
    const z = a.nz;
    for (let i = 1; i <= Math.min(16, Math.floor(side / x)); i++) {
      for (let j = 1; j <= 16; j++) {
        const long = i * x,
          short = j * y,
          span = long + short;
        if (span > side + 1e-8 || short > long) break;
        const wing = (rotate: boolean, u: number, v: number): Block => ({
          size: rotate ? [y, x, h] : [x, y, h],
          grid: rotate ? [j, i, z] : [i, j, z],
          start: [u, v, 0]
        });
        const blocks = [
          wing(false, 0, 0),
          wing(true, long, 0),
          wing(false, short, long),
          wing(true, 0, short)
        ];
        const hole = long - short;
        const nx = Math.floor((hole + 1e-8) / x),
          ny = Math.floor((hole + 1e-8) / y);
        if (nx * ny) blocks.push({ size: [x, y, h], grid: [nx, ny, z], start: [short, short, 0] });
        const count = (4 * i * j + nx * ny) * z;
        plans.push({ ...a, index: id++, label: '风车 ' + i + '×' + j, count, blocks });
      }
    }
  }

  // Keep the densest uniform-height pattern for each of at most three heights.
  const layers = new Map<number, CartonPlan>();
  for (const p of plans) {
    const h = p.blocks[0].size[2];
    if (p.blocks.every((b) => b.size[2] === h) && p.count > (layers.get(h)?.count ?? 0))
      layers.set(h, p);
  }
  const choices = Array.from(layers.values()).toSorted((a, b) => a.nz - b.nz);
  // Bound the two outer loops. Fill the remaining space with the final height.
  const stack = (
    at: number,
    height: number,
    offset: number,
    blocks: Block[],
    counts: number[],
    total: number
  ) => {
    const p = choices[at];
    if (!p) return;
    const h = p.blocks[0].size[2];
    const limit = Math.floor((box[2] - height + 1e-8) / h);
    const last = at === choices.length - 1;
    const samples = last ? 0 : Math.min(24, limit);
    for (let i = 0; i <= samples; i++) {
      const n = samples ? Math.floor((i * limit) / samples) : limit;
      const next = n
        ? blocks.concat(
            p.blocks.map((b) => ({
              ...b,
              layerOffset: offset,
              start: [b.start[0], b.start[1], height],
              grid: [b.grid[0], b.grid[1], n]
            }))
          )
        : blocks;
      const amounts = n ? [...counts, n] : counts;
      const count = total + n * (p.count / p.nz);
      if (!last) stack(at + 1, height + n * h, offset + n, next, amounts, count);
      else if (
        amounts.length > 1 &&
        (next.length > 2 ||
          next[1].grid
            .slice(0, 2)
            .some((v, i) => v * next[1].size[i] > next[0].grid[i] * next[0].size[i] + 1e-8))
      )
        plans.push({ ...p, index: id++, label: '混层 ' + amounts.join('+'), blocks: next, count });
    }
  };
  stack(0, 0, 0, [], [], 0);
  return plans
    .toSorted((a, b) => b.count - a.count)
    .slice(0, 6)
    .map((p) => {
      const used = box.map((_, i) =>
        Math.max(...p.blocks.map((b) => b.start[i] + b.grid[i] * b.size[i]))
      );
      return {
        ...p,
        usedLengthCm: used[0],
        usedWidthCm: used[1],
        usedHeightCm: used[2],
        remLengthCm: box[0] - used[0],
        remWidthCm: box[1] - used[1],
        remHeightCm: box[2] - used[2],
        utilization: (p.count * analysis.itemVolumeCm3) / (box[0] * box[1] * box[2])
      };
    });
}

const gcd = (x: number, y: number): number => (y ? gcd(y, x % y) : x);
// Compact along each axis onto the common item grid before bounding volume.
export function cartonBound(a: PackingAnalysis) {
  const o = a.orientations[0];
  const dims = [o.unitLengthCm, o.unitWidthCm, o.unitHeightCm].map((x) => x * 1000);
  if (!dims.every((x) => Number.isSafeInteger(x) && x > 0)) return;
  const step = dims.reduce(gcd);
  const volume = [a.innerLengthCm, a.innerWidthCm, a.innerHeightCm].reduce(
    (v, x) => v * Math.floor((x * 1000 + 1e-6) / step),
    1
  );
  if (Number.isSafeInteger(volume))
    return Math.floor(volume / dims.reduce((v, x) => v * (x / step), 1));
}
