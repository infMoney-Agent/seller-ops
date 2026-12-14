'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import { Badge } from '@/components/ui/badge';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Slider } from '@/components/ui/slider';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import { analyzePacking } from '@/features/screening/packing';

import { cartonBound, rankCartons, type Block } from '../carton-plans';

interface CartonPackingMiniCardProps {
  unitLengthCm: number;
  unitWidthCm: number;
  unitHeightCm: number;
  cartonLengthCm: number;
  cartonWidthCm: number;
  cartonHeightCm: number;
  cartonLayersL: number;
  cartonLayersW: number;
  cartonLayersH: number;
  mixedIndex?: number;
  onMixed: (index: number, count: number) => void;
  onApplyLayers: (l: number, w: number, h: number) => void;
  onApplyCartonDims: (l: number, w: number, h: number) => void;
}

interface CameraState {
  yaw: number;
  pitch: number;
  zoom: number;
}

const DEFAULT_CAMERA: CameraState = { yaw: -0.62, pitch: 0.42, zoom: 1 };
const WALL_THICKNESS_MM = 3; // 3mm single wall (0.6cm total allowance)

let probeCtx: CanvasRenderingContext2D | null = null;

function shadeCssColor(color: string, factor: number, alpha = 1): string {
  if (typeof document === 'undefined') return color;
  if (!probeCtx) {
    const c = document.createElement('canvas');
    c.width = 1;
    c.height = 1;
    probeCtx = c.getContext('2d', { willReadFrequently: true });
  }
  if (!probeCtx) return color;
  probeCtx.clearRect(0, 0, 1, 1);
  probeCtx.fillStyle = color;
  probeCtx.fillRect(0, 0, 1, 1);
  const [r, g, b] = probeCtx.getImageData(0, 0, 1, 1).data;
  const nr = Math.min(255, Math.max(0, Math.round(r * factor)));
  const ng = Math.min(255, Math.max(0, Math.round(g * factor)));
  const nb = Math.min(255, Math.max(0, Math.round(b * factor)));
  return alpha < 1 ? `rgba(${nr}, ${ng}, ${nb}, ${alpha})` : `rgb(${nr}, ${ng}, ${nb})`;
}

function readPalette() {
  if (typeof window === 'undefined') {
    return {
      isDark: false,
      card: '#ffffff',
      foreground: '#0f172a',
      mutedForeground: '#64748b',
      border: '#cbd5e1',
      chart1: '#3b82f6',
      chart2: '#10b981',
      destructive: '#ef4444'
    };
  }
  const root = document.documentElement;
  const style = getComputedStyle(root);
  const isDark = root.classList.contains('dark');
  const get = (name: string, fallback: string) => style.getPropertyValue(name).trim() || fallback;
  return {
    isDark,
    card: get('--card', isDark ? '#18181b' : '#ffffff'),
    foreground: get('--foreground', isDark ? '#fafafa' : '#09090b'),
    mutedForeground: get('--muted-foreground', isDark ? '#a1a1aa' : '#71717a'),
    border: get('--border', isDark ? '#27272a' : '#e4e4e7'),
    chart1: get('--chart-1', get('--primary', '#3b82f6')),
    chart2: get('--chart-2', '#10b981'),
    destructive: get('--destructive', '#ef4444')
  };
}

function CartonCanvas3D({
  blocks,
  unitL,
  unitW,
  unitH,
  boxL,
  boxW,
  boxH,
  nx,
  ny,
  nz,
  visibleLayers,
  explode,
  overflows,
  camera,
  onCameraChange
}: {
  blocks?: Block[];
  unitL: number;
  unitW: number;
  unitH: number;
  boxL: number;
  boxW: number;
  boxH: number;
  nx: number;
  ny: number;
  nz: number;
  visibleLayers: number;
  explode: boolean;
  overflows: boolean;
  camera: CameraState;
  onCameraChange: (next: CameraState) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const dragRef = useRef<{ active: boolean; x: number; y: number }>({
    active: false,
    x: 0,
    y: 0
  });

  const draw = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) return;

    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.round(rect.width * dpr);
    canvas.height = Math.round(rect.height * dpr);
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.scale(dpr, dpr);

    const W = rect.width;
    const H = rect.height;
    const palette = readPalette();
    ctx.clearRect(0, 0, W, H);

    const safeBoxL = Math.max(boxL, 1);
    const safeBoxW = Math.max(boxW, 1);
    const safeBoxH = Math.max(boxH, 1);
    const contentL = blocks ? boxL : nx * unitL;
    const contentW = blocks ? boxW : ny * unitW;
    const contentH = blocks ? boxH : nz * unitH;
    const maxDim = Math.max(safeBoxL, safeBoxW, safeBoxH, contentL, contentW, contentH, 1);
    const scale = ((Math.min(W, H) * 0.54) / maxDim) * camera.zoom;
    const cx = W * 0.5;
    const cy = H * 0.53;

    const cosY = Math.cos(camera.yaw);
    const sinY = Math.sin(camera.yaw);
    const cosP = Math.cos(camera.pitch);
    const sinP = Math.sin(camera.pitch);

    const project = (x: number, y: number, z: number) => {
      const px = x - safeBoxL / 2;
      const py = y - safeBoxW / 2;
      const pz = z - safeBoxH / 2;
      const x1 = px * cosY - py * sinY;
      const z1 = px * sinY + py * cosY;
      const y2 = pz * cosP - z1 * sinP;
      const z2 = pz * sinP + z1 * cosP;
      return { sx: cx + x1 * scale, sy: cy - y2 * scale, depth: z2 };
    };

    const bv = [
      project(0, 0, 0),
      project(safeBoxL, 0, 0),
      project(safeBoxL, safeBoxW, 0),
      project(0, safeBoxW, 0),
      project(0, 0, safeBoxH),
      project(safeBoxL, 0, safeBoxH),
      project(safeBoxL, safeBoxW, safeBoxH),
      project(0, safeBoxW, safeBoxH)
    ];
    const edges: Array<[number, number]> = [
      [0, 1],
      [1, 2],
      [2, 3],
      [3, 0],
      [4, 5],
      [5, 6],
      [6, 7],
      [7, 4],
      [0, 4],
      [1, 5],
      [2, 6],
      [3, 7]
    ];

    // Floor shadow
    ctx.save();
    ctx.beginPath();
    ctx.moveTo(bv[0].sx, bv[0].sy + 3);
    ctx.lineTo(bv[1].sx, bv[1].sy + 3);
    ctx.lineTo(bv[2].sx, bv[2].sy + 3);
    ctx.lineTo(bv[3].sx, bv[3].sy + 3);
    ctx.closePath();
    ctx.fillStyle = palette.isDark ? 'rgba(0,0,0,0.3)' : 'rgba(15,23,42,0.06)';
    ctx.fill();
    ctx.restore();

    // Dashed back carton edges
    ctx.save();
    ctx.strokeStyle = shadeCssColor(palette.mutedForeground, 1, 0.4);
    ctx.lineWidth = 1;
    ctx.setLineDash([3, 3]);
    for (const [a, b] of edges) {
      ctx.beginPath();
      ctx.moveTo(bv[a].sx, bv[a].sy);
      ctx.lineTo(bv[b].sx, bv[b].sy);
      ctx.stroke();
    }
    ctx.restore();

    const maxLayers = Math.min(nz, Math.max(1, visibleLayers));
    const totalVisible =
      blocks?.reduce((s, b) => s + b.grid[0] * b.grid[1] * Math.min(maxLayers, b.grid[2]), 0) ??
      nx * ny * maxLayers;
    const exp = explode ? Math.min(unitL, unitW, unitH) * 0.14 : 0;

    type Cuboid = {
      x0: number;
      y0: number;
      z0: number;
      dx: number;
      dy: number;
      dz: number;
      depth: number;
    };
    const cuboids: Cuboid[] = [];

    if (blocks) {
      for (const { size, grid, start, layerOffset = 0 } of blocks) {
        const layers = Math.min(maxLayers - layerOffset, grid[2]);
        if (layers <= 0) continue;
        const steps = totalVisible <= 360 ? [1, 1, 1] : [grid[0], grid[1], layers];
        const [dx, dy, dz] = size.map((v, i) => v * steps[i]);
        for (let z = 0; z < layers; z += steps[2])
          for (let y = 0; y < grid[1]; y += steps[1])
            for (let x = 0; x < grid[0]; x += steps[0]) {
              const [x0, y0, z0] = [x, y, z].map(
                (v, i) => (start[i] + v * size[i]) * (explode ? 1.1 : 1) + WALL_THICKNESS_MM / 10
              );
              cuboids.push({
                x0,
                y0,
                z0,
                dx,
                dy,
                dz,
                depth: project(x0 + dx / 2, y0 + dy / 2, z0 + dz / 2).depth
              });
            }
      }
    } else if (totalVisible > 0 && unitL > 0 && unitW > 0 && unitH > 0) {
      if (totalVisible <= 360) {
        for (let iz = 0; iz < maxLayers; iz++) {
          for (let iy = 0; iy < ny; iy++) {
            for (let ix = 0; ix < nx; ix++) {
              const x0 = ix * unitL + (ix - (nx - 1) / 2) * exp;
              const y0 = iy * unitW + (iy - (ny - 1) / 2) * exp;
              const z0 = iz * unitH + iz * exp;
              const center = project(x0 + unitL / 2, y0 + unitW / 2, z0 + unitH / 2);
              cuboids.push({
                x0,
                y0,
                z0,
                dx: unitL,
                dy: unitW,
                dz: unitH,
                depth: center.depth
              });
            }
          }
        }
      } else {
        const zH = maxLayers * unitH;
        const center = project(contentL / 2, contentW / 2, zH / 2);
        cuboids.push({
          x0: 0,
          y0: 0,
          z0: 0,
          dx: contentL,
          dy: contentW,
          dz: zH,
          depth: center.depth
        });
      }
    }

    cuboids.sort((a, b) => a.depth - b.depth);
    const baseCol = overflows ? palette.destructive : palette.chart1;
    const topFill = shadeCssColor(baseCol, palette.isDark ? 1.18 : 1.12, 0.92);
    const frontFill = shadeCssColor(baseCol, 0.92, 0.92);
    const sideFill = shadeCssColor(baseCol, 0.72, 0.92);
    const unitStroke = palette.isDark ? 'rgba(255,255,255,0.22)' : 'rgba(15,23,42,0.22)';

    for (const c of cuboids) {
      const v = [
        project(c.x0, c.y0, c.z0),
        project(c.x0 + c.dx, c.y0, c.z0),
        project(c.x0 + c.dx, c.y0 + c.dy, c.z0),
        project(c.x0, c.y0 + c.dy, c.z0),
        project(c.x0, c.y0, c.z0 + c.dz),
        project(c.x0 + c.dx, c.y0, c.z0 + c.dz),
        project(c.x0 + c.dx, c.y0 + c.dy, c.z0 + c.dz),
        project(c.x0, c.y0 + c.dy, c.z0 + c.dz)
      ];
      const faces = [
        { idx: [4, 5, 6, 7], col: topFill },
        { idx: [0, 3, 2, 1], col: sideFill },
        { idx: [0, 1, 5, 4], col: frontFill },
        { idx: [2, 3, 7, 6], col: frontFill },
        { idx: [1, 2, 6, 5], col: sideFill },
        { idx: [3, 0, 4, 7], col: sideFill }
      ];
      for (const f of faces) {
        const p0 = v[f.idx[0]];
        const p1 = v[f.idx[1]];
        const p2 = v[f.idx[2]];
        const cross = (p1.sx - p0.sx) * (p2.sy - p0.sy) - (p1.sy - p0.sy) * (p2.sx - p0.sx);
        if (cross > 0) {
          ctx.beginPath();
          ctx.moveTo(v[f.idx[0]].sx, v[f.idx[0]].sy);
          ctx.lineTo(v[f.idx[1]].sx, v[f.idx[1]].sy);
          ctx.lineTo(v[f.idx[2]].sx, v[f.idx[2]].sy);
          ctx.lineTo(v[f.idx[3]].sx, v[f.idx[3]].sy);
          ctx.closePath();
          ctx.fillStyle = f.col;
          ctx.fill();
          ctx.strokeStyle = unitStroke;
          ctx.lineWidth = 0.8;
          ctx.stroke();
        }
      }
    }

    // Outer carton frame
    ctx.save();
    ctx.strokeStyle = shadeCssColor(overflows ? palette.destructive : palette.chart2, 1, 0.88);
    ctx.lineWidth = 1.5;
    for (const [a, b] of edges) {
      ctx.beginPath();
      ctx.moveTo(bv[a].sx, bv[a].sy);
      ctx.lineTo(bv[b].sx, bv[b].sy);
      ctx.stroke();
    }
    ctx.restore();

    // Dimension pills
    const drawPill = (
      a: { sx: number; sy: number },
      b: { sx: number; sy: number },
      text: string,
      ox: number,
      oy: number
    ) => {
      const mx = (a.sx + b.sx) / 2 + ox;
      const my = (a.sy + b.sy) / 2 + oy;
      ctx.font = '500 11px ui-monospace, SFMono-Regular, Menlo, monospace';
      const tw = ctx.measureText(text).width;
      const pw = tw + 8;
      const ph = 17;
      ctx.save();
      ctx.beginPath();
      ctx.roundRect(mx - pw / 2, my - ph / 2, pw, ph, 4);
      ctx.fillStyle = shadeCssColor(palette.card, 1, 0.92);
      ctx.fill();
      ctx.strokeStyle = palette.border;
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.fillStyle = palette.foreground;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(text, mx, my + 0.5);
      ctx.restore();
    };

    drawPill(bv[0], bv[1], `${boxL}cm`, 0, 12);
    drawPill(bv[1], bv[2], `${boxW}cm`, 16, 8);
    drawPill(bv[0], bv[4], `${boxH}cm`, -22, 0);
  }, [
    blocks,
    boxH,
    boxL,
    boxW,
    camera,
    explode,
    nx,
    ny,
    nz,
    overflows,
    unitH,
    unitL,
    unitW,
    visibleLayers
  ]);

  useEffect(() => {
    draw();
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => draw()) : null;
    ro?.observe(canvas);
    const mo = typeof MutationObserver !== 'undefined' ? new MutationObserver(() => draw()) : null;
    mo?.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class', 'data-theme', 'style']
    });
    return () => {
      ro?.disconnect();
      mo?.disconnect();
    };
  }, [draw]);

  return (
    <canvas
      ref={canvasRef}
      aria-label='外箱装箱 3D 可视化预览，可拖拽旋转与滚轮缩放'
      className='h-full w-full cursor-grab touch-none active:cursor-grabbing'
      onPointerDown={(e) => {
        dragRef.current = { active: true, x: e.clientX, y: e.clientY };
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        if (!dragRef.current.active) return;
        const dx = e.clientX - dragRef.current.x;
        const dy = e.clientY - dragRef.current.y;
        dragRef.current = { active: true, x: e.clientX, y: e.clientY };
        onCameraChange({
          ...camera,
          yaw: camera.yaw + dx * 0.01,
          pitch: Math.max(-1.55, Math.min(1.55, camera.pitch + dy * 0.01))
        });
      }}
      onPointerUp={() => {
        dragRef.current.active = false;
      }}
      onPointerCancel={() => {
        dragRef.current.active = false;
      }}
      onWheel={(e) => {
        e.preventDefault();
        const factor = e.deltaY > 0 ? 0.92 : 1.08;
        onCameraChange({
          ...camera,
          zoom: Math.max(0.55, Math.min(2.2, camera.zoom * factor))
        });
      }}
    />
  );
}

export default function CartonPackingMiniCard({
  unitLengthCm,
  unitWidthCm,
  unitHeightCm,
  cartonLengthCm,
  cartonWidthCm,
  cartonHeightCm,
  cartonLayersL,
  cartonLayersW,
  cartonLayersH,
  mixedIndex,
  onMixed,
  onApplyLayers,
  onApplyCartonDims
}: CartonPackingMiniCardProps) {
  const uid = useId();
  const explodeId = `${uid}-explode`;
  const [open, setOpen] = useState(false);
  const [appliedOrientIdx, setAppliedOrientIdx] = useState<number | null>(null);
  const [previewOrientIdx, setPreviewOrientIdx] = useState<number | null>(null);
  const [prevCartonDims, setPrevCartonDims] = useState<{ l: number; w: number; h: number } | null>(
    null
  );
  const [visibleLayers, setVisibleLayers] = useState(Number.MAX_SAFE_INTEGER);
  const [explode, setExplode] = useState(false);
  const [camera, setCamera] = useState<CameraState>(DEFAULT_CAMERA);

  const analysis = useMemo(
    () =>
      analyzePacking({
        mode: 'package-to-carton',
        itemLengthCm: unitLengthCm,
        itemWidthCm: unitWidthCm,
        itemHeightCm: unitHeightCm,
        itemWeightG: 0,
        itemGapMm: 0,
        boxLengthCm: cartonLengthCm,
        boxWidthCm: cartonWidthCm,
        boxHeightCm: cartonHeightCm,
        boxWeightG: 0,
        wallThicknessMm: WALL_THICKNESS_MM
      }),
    [unitLengthCm, unitWidthCm, unitHeightCm, cartonLengthCm, cartonWidthCm, cartonHeightCm]
  );

  // Resolve which orientation matches the user's current layers (prevents false overflow after applying a rotated best plan)
  const resolvedManualOrient = useMemo(() => {
    const lx = Math.max(0, cartonLayersL);
    const ly = Math.max(0, cartonLayersW);
    const lz = Math.max(0, cartonLayersH);
    const fits = (o: (typeof analysis.orientations)[number]) =>
      lx * o.unitLengthCm <= cartonLengthCm + 0.05 &&
      ly * o.unitWidthCm <= cartonWidthCm + 0.05 &&
      lz * o.unitHeightCm <= cartonHeightCm + 0.05;

    if (appliedOrientIdx != null) {
      const chosen = analysis.orientations[appliedOrientIdx];
      if (chosen && fits(chosen)) return chosen;
    }
    const flat = analysis.orientations[0];
    if (flat && fits(flat)) return flat;
    const anyFit = analysis.orientations.find(fits);
    if (anyFit) return anyFit;
    return analysis.orientations[appliedOrientIdx ?? 0] ?? flat;
  }, [
    analysis.orientations,
    appliedOrientIdx,
    cartonHeightCm,
    cartonLayersH,
    cartonLayersL,
    cartonLayersW,
    cartonLengthCm,
    cartonWidthCm
  ]);

  // Active view: either a clicked orientation preview or the user's current layers with resolved orientation
  const plans = useMemo(
    () => (open || mixedIndex !== undefined ? rankCartons(analysis) : []),
    [analysis, open, mixedIndex]
  );
  const preview = plans.find((p) => p.index === previewOrientIdx);
  const current = preview ?? plans.find((p) => p.index === mixedIndex);
  const mixed = current && current.blocks.length > 1 ? current : undefined;
  const isPreviewingOrient = !!preview;
  const activeOrient = current ?? resolvedManualOrient;
  const activeUnitL = activeOrient.unitLengthCm;
  const activeUnitW = activeOrient.unitWidthCm;
  const activeUnitH = activeOrient.unitHeightCm;
  const activeNx = current?.nx ?? Math.max(0, cartonLayersL);
  const activeNy = current?.ny ?? Math.max(0, cartonLayersW);
  const activeNz = mixed
    ? Math.max(...mixed.blocks.map((b) => (b.layerOffset ?? 0) + b.grid[2]))
    : (current?.nz ?? Math.max(0, cartonLayersH));
  const activeCount = current?.count ?? activeNx * activeNy * activeNz;
  const usedL = mixed?.usedLengthCm ?? activeNx * activeUnitL;
  const usedW = mixed?.usedWidthCm ?? activeNy * activeUnitW;
  const usedH = mixed?.usedHeightCm ?? activeNz * activeUnitH;
  const diffL = cartonLengthCm - usedL;
  const diffW = cartonWidthCm - usedW;
  const diffH = cartonHeightCm - usedH;
  const overflows = diffL < -0.05 || diffW < -0.05 || diffH < -0.05;

  const boxVol = cartonLengthCm * cartonWidthCm * cartonHeightCm;
  const contentVol = activeCount * unitLengthCm * unitWidthCm * unitHeightCm;
  const utilPct = boxVol > 0 ? Math.min(999, (contentVol / boxVol) * 100) : 0;

  const bestOrient = plans[0];
  const maxLayers = Math.max(1, activeNz);
  const clampedLayers = Math.min(maxLayers, Math.max(1, visibleLayers));
  const wallCmTotal = (WALL_THICKNESS_MM * 2) / 10;

  return (
    <div className='overflow-hidden rounded-lg border bg-muted/20'>
      <Collapsible open={open} onOpenChange={setOpen}>
        <div className='flex flex-wrap items-center justify-between gap-2 px-3 py-2'>
          <CollapsibleTrigger className='focus-visible:outline-ring inline-flex items-center gap-1.5 rounded-sm text-xs font-medium text-foreground transition-colors focus-visible:outline-2 focus-visible:outline-offset-2'>
            <Icons.chevronRight
              aria-hidden='true'
              className={cn(
                'size-3.5 shrink-0 text-muted-foreground transition-transform duration-200 motion-reduce:transition-none',
                open && 'rotate-90'
              )}
            />
            <Icons.product aria-hidden='true' className='size-3.5 shrink-0 text-primary' />
            <span>装箱 3D 可视化</span>
          </CollapsibleTrigger>

          <div className='flex flex-wrap items-center gap-1.5 text-[11px]'>
            <span className='text-muted-foreground font-mono tabular-nums'>
              单件 {unitLengthCm}×{unitWidthCm}×{unitHeightCm}cm
            </span>
            <Badge variant='secondary' className='h-5 px-1.5 font-mono text-[11px] tabular-nums'>
              利用率 {utilPct.toFixed(0)}%
            </Badge>
            {overflows ? (
              <Badge variant='destructive' className='h-5 px-1.5 text-[11px]'>
                尺寸超出纸箱
              </Badge>
            ) : bestOrient && bestOrient.count > cartonLayersL * cartonLayersW * cartonLayersH ? (
              <Badge
                variant='outline'
                className='h-5 border-emerald-500/40 bg-emerald-500/10 px-1.5 font-mono text-[11px] text-emerald-700 dark:text-emerald-300'
              >
                最优可装 {bestOrient.count} 件
              </Badge>
            ) : (
              <Badge variant='outline' className='h-5 px-1.5 text-[11px] text-muted-foreground'>
                可装入
              </Badge>
            )}
          </div>
        </div>

        <CollapsibleContent className='border-t bg-card/70'>
          <div className='grid grid-cols-1 gap-3 p-3 md:grid-cols-12'>
            {/* Left: 3D Canvas */}
            <div className='flex flex-col overflow-hidden rounded-lg border bg-muted/20 md:col-span-7'>
              <div className='flex flex-wrap items-center justify-between gap-1.5 border-b bg-card/60 px-2.5 py-1 text-[11px]'>
                <div className='flex items-center gap-0.5'>
                  {(
                    [
                      ['iso', '等轴测', DEFAULT_CAMERA],
                      ['top', '俯视', { yaw: 0, pitch: 1.55, zoom: 1 }],
                      ['front', '正视', { yaw: 0, pitch: 0, zoom: 1 }],
                      ['side', '侧视', { yaw: -1.57, pitch: 0, zoom: 1 }]
                    ] as const
                  ).map(([id, label, cam]) => (
                    <button
                      key={id}
                      type='button'
                      onClick={() => setCamera(cam)}
                      className='rounded px-1.5 py-0.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
                    >
                      {label}
                    </button>
                  ))}
                </div>
                <div className='flex items-center gap-1.5 text-muted-foreground'>
                  <Switch id={explodeId} size='sm' checked={explode} onCheckedChange={setExplode} />
                  <label htmlFor={explodeId} className='cursor-pointer select-none'>
                    爆炸间距
                  </label>
                </div>
              </div>

              <div className='relative h-[200px] w-full select-none'>
                <CartonCanvas3D
                  blocks={mixed?.blocks}
                  unitL={activeUnitL}
                  unitW={activeUnitW}
                  unitH={activeUnitH}
                  boxL={cartonLengthCm}
                  boxW={cartonWidthCm}
                  boxH={cartonHeightCm}
                  nx={activeNx}
                  ny={activeNy}
                  nz={activeNz}
                  visibleLayers={clampedLayers}
                  explode={explode}
                  overflows={overflows}
                  camera={camera}
                  onCameraChange={setCamera}
                />
                <span className='pointer-events-none absolute top-1.5 left-2 rounded border bg-card/85 px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                  拖拽旋转 · 滚轮缩放
                </span>
              </div>

              <div className='flex items-center gap-2.5 border-t bg-card/60 px-2.5 py-1.5 text-[11px]'>
                <span className='shrink-0 text-muted-foreground'>逐层</span>
                <Slider
                  aria-label='逐层透视'
                  min={1}
                  max={maxLayers}
                  step={1}
                  value={[clampedLayers]}
                  disabled={activeCount === 0 || maxLayers <= 1}
                  onValueChange={(vals) => {
                    const next = Array.isArray(vals) ? vals[0] : vals;
                    if (typeof next === 'number') setVisibleLayers(next);
                  }}
                  className='flex-1'
                />
                <span className='shrink-0 font-mono tabular-nums text-muted-foreground'>
                  {activeCount > 0
                    ? `${clampedLayers}/${activeNz} 层 (${mixed?.blocks.reduce((s, b) => s + b.grid[0] * b.grid[1] * Math.max(0, Math.min(clampedLayers - (b.layerOffset ?? 0), b.grid[2])), 0) ?? activeNx * activeNy * clampedLayers}件)`
                    : '0 层'}
                </span>
              </div>
            </div>

            {/* Right: Axis Fit Check + 6-Orientation Quick Picks + Sync Buttons */}
            <div className='flex flex-col justify-between gap-2.5 md:col-span-5'>
              {/* 3-Axis Fit Check */}
              <div className='space-y-1.5 rounded-lg border bg-muted/20 p-2.5 text-[11px]'>
                <div className='flex items-center justify-between font-medium'>
                  <span>
                    三轴校验（{activeOrient?.label ?? '当前方案'}
                    {isPreviewingOrient ? ' · 预览' : ''}）
                  </span>
                  {isPreviewingOrient ? (
                    <button
                      type='button'
                      onClick={() => {
                        setPreviewOrientIdx(null);
                        setVisibleLayers(Number.MAX_SAFE_INTEGER);
                      }}
                      className='text-primary hover:underline'
                    >
                      返回当前方案
                    </button>
                  ) : null}
                </div>
                {mixed && <div>仅按尺寸排布，请确认上层支撑。</div>}
                {mixed &&
                  mixed.blocks.map((b, i) => (
                    <div key={i}>
                      区 {i + 1} · 单件 {b.size.join('×')} cm · 排列 {b.grid.join('×')}
                    </div>
                  ))}
                {(
                  [
                    ['长 L', activeNx, activeUnitL, usedL, cartonLengthCm, diffL],
                    ['宽 W', activeNy, activeUnitW, usedW, cartonWidthCm, diffW],
                    ['高 H', activeNz, activeUnitH, usedH, cartonHeightCm, diffH]
                  ] as const
                ).map(([axis, n, u, used, box, diff]) => {
                  const isOver = diff < -0.05;
                  return (
                    <div
                      key={axis}
                      className='flex items-center justify-between font-mono tabular-nums'
                    >
                      <span className='text-muted-foreground'>
                        {axis}: {!mixed && `${n}×${u.toFixed(1)}=`}
                        {used.toFixed(1)} / {box}cm
                      </span>
                      <span
                        className={cn(
                          'font-medium',
                          isOver
                            ? 'text-destructive'
                            : diff <= 2
                              ? 'text-emerald-600 dark:text-emerald-400'
                              : 'text-muted-foreground'
                        )}
                      >
                        {isOver ? `超 ${Math.abs(diff).toFixed(1)}cm` : `余 +${diff.toFixed(1)}cm`}
                      </span>
                    </div>
                  );
                })}
              </div>

              {/* 6-Orientation Suggestions */}
              <div className='space-y-1.5 rounded-lg border bg-muted/20 p-2.5 text-[11px]'>
                <div className='flex items-center justify-between font-medium'>
                  <span>
                    {plans.length ? '按利用率推荐（点击预览）' : '当前尺寸无可用方案'}
                    {bestOrient && bestOrient.count === cartonBound(analysis) && ' · 已达尺寸上限'}
                  </span>
                </div>
                <div className='grid grid-cols-2 gap-1'>
                  {plans.map((orient) => {
                    const isBest = orient === bestOrient && orient.count > 0;
                    const isSelected = activeOrient?.index === orient.index;
                    return (
                      <button
                        key={orient.index}
                        aria-pressed={isSelected}
                        type='button'
                        onClick={() => {
                          setPreviewOrientIdx(orient.index);
                          setVisibleLayers(Number.MAX_SAFE_INTEGER);
                        }}
                        className={cn(
                          'flex items-center justify-between rounded border px-1.5 py-1 text-[11px] transition-colors',
                          isSelected
                            ? 'border-primary bg-primary/10 font-medium text-foreground'
                            : 'bg-background text-muted-foreground hover:bg-muted hover:text-foreground'
                        )}
                      >
                        <span className='truncate'>
                          {orient.label}
                          {isBest ? ' ★' : ''}
                        </span>
                        <span className='ml-1 shrink-0 font-mono tabular-nums'>
                          {orient.count}件 ·{' '}
                          {(
                            ((orient.count * unitLengthCm * unitWidthCm * unitHeightCm) / boxVol) *
                            100
                          ).toFixed(1)}
                          %
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>

              {/* Quick Sync Actions */}
              <div className='flex flex-wrap items-center gap-1.5'>
                {bestOrient && bestOrient.count > 0 ? (
                  <button
                    type='button'
                    onClick={() => {
                      const target = preview ?? bestOrient;
                      setAppliedOrientIdx(target.index);
                      setPreviewOrientIdx(null);
                      setVisibleLayers(Number.MAX_SAFE_INTEGER);
                      if (target.blocks.length > 1) onMixed(target.index, target.count);
                      else onApplyLayers(target.nx, target.ny, target.nz);
                    }}
                    className='flex-1 rounded-md bg-primary px-2.5 py-1.5 text-[11px] font-medium text-primary-foreground transition-opacity hover:opacity-90'
                  >
                    {isPreviewingOrient
                      ? `应用预览方案 (${preview.label} · ${preview.count}件)`
                      : `应用推荐方案 (${bestOrient.count}件)`}
                  </button>
                ) : null}
                {prevCartonDims ? (
                  <button
                    type='button'
                    onClick={() => {
                      onApplyCartonDims(prevCartonDims.l, prevCartonDims.w, prevCartonDims.h);
                      setPrevCartonDims(null);
                    }}
                    className='rounded-md border border-amber-500/50 bg-amber-500/10 px-2.5 py-1.5 text-[11px] font-medium text-amber-700 hover:bg-amber-500/20 dark:text-amber-300'
                  >
                    取消贴合 ({prevCartonDims.l}×{prevCartonDims.w}×{prevCartonDims.h})
                  </button>
                ) : !mixed && usedL > 0 && usedW > 0 && usedH > 0 ? (
                  <button
                    type='button'
                    onClick={() => {
                      setPrevCartonDims({
                        l: cartonLengthCm,
                        w: cartonWidthCm,
                        h: cartonHeightCm
                      });
                      if (isPreviewingOrient) {
                        setAppliedOrientIdx(preview.index);
                        setPreviewOrientIdx(null);
                        onApplyLayers(preview.nx, preview.ny, preview.nz);
                      }
                      onApplyCartonDims(
                        Number((usedL + wallCmTotal).toFixed(1)),
                        Number((usedW + wallCmTotal).toFixed(1)),
                        Number((usedH + wallCmTotal).toFixed(1))
                      );
                    }}
                    className='rounded-md border bg-background px-2.5 py-1.5 text-[11px] font-medium hover:bg-muted'
                  >
                    按层数贴合纸箱
                  </button>
                ) : null}
              </div>
            </div>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}
