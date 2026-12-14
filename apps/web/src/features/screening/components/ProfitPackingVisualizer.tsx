'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import { Badge } from '@/components/ui/badge';
import { Card } from '@/components/ui/card';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Slider } from '@/components/ui/slider';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import {
  analyzePacking,
  initialPackingInputs,
  type PackingAnalysis,
  type PackingInputs,
  type PackingMode
} from '../packing';
import type { Product } from '../types';
import { Button, Input } from './shared';

interface ProfitPackingVisualizerProps {
  product: Product | null;
  freightRateCnyPerKg: number | null;
  volumetricDivisorCm3PerKg: number | null;
  onApplyFreight?: (unitFreightCny: number) => void;
  disabled?: boolean;
}

interface CameraState {
  yaw: number;
  pitch: number;
  zoom: number;
}

const DEFAULT_CAMERA: CameraState = { yaw: -0.64, pitch: 0.44, zoom: 1 };

function parsePositiveInput(raw: string): number | null {
  if (raw.trim() === '') return null;
  const num = Number(raw);
  return Number.isFinite(num) && num >= 0 ? num : null;
}

let colorProbeCtx: CanvasRenderingContext2D | null = null;

function shadeCssColor(color: string, factor: number, alpha = 1): string {
  if (typeof document === 'undefined') return color;
  if (!colorProbeCtx) {
    const c = document.createElement('canvas');
    c.width = 1;
    c.height = 1;
    colorProbeCtx = c.getContext('2d', { willReadFrequently: true });
  }
  if (!colorProbeCtx) return color;
  colorProbeCtx.clearRect(0, 0, 1, 1);
  colorProbeCtx.fillStyle = color;
  colorProbeCtx.fillRect(0, 0, 1, 1);
  const [r, g, b] = colorProbeCtx.getImageData(0, 0, 1, 1).data;
  const nr = Math.min(255, Math.max(0, Math.round(r * factor)));
  const ng = Math.min(255, Math.max(0, Math.round(g * factor)));
  const nb = Math.min(255, Math.max(0, Math.round(b * factor)));
  return alpha < 1 ? `rgba(${nr}, ${ng}, ${nb}, ${alpha})` : `rgb(${nr}, ${ng}, ${nb})`;
}

function readThemePalette() {
  if (typeof window === 'undefined') {
    return {
      isDark: false,
      card: '#ffffff',
      foreground: '#0f172a',
      mutedForeground: '#64748b',
      border: '#cbd5e1',
      chart1: '#3b82f6',
      chart2: '#10b981'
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
    chart2: get('--chart-2', '#10b981')
  };
}

function PackingCanvas3D({
  inputs,
  analysis,
  visibleLayers,
  explode,
  camera,
  onCameraChange
}: {
  inputs: PackingInputs;
  analysis: PackingAnalysis;
  visibleLayers: number;
  explode: boolean;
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
    const palette = readThemePalette();
    ctx.clearRect(0, 0, W, H);

    const { boxLengthCm: bL, boxWidthCm: bW, boxHeightCm: bH } = inputs;
    const pack = analysis.active;
    const maxDim = Math.max(bL, bW, bH, 1);
    const scale = ((Math.min(W, H) * 0.52) / maxDim) * camera.zoom;
    const cx = W * 0.5;
    const cy = H * 0.53;

    const cosY = Math.cos(camera.yaw);
    const sinY = Math.sin(camera.yaw);
    const cosP = Math.cos(camera.pitch);
    const sinP = Math.sin(camera.pitch);

    const project = (x: number, y: number, z: number) => {
      const px = x - bL / 2;
      const py = y - bW / 2;
      const pz = z - bH / 2;
      const x1 = px * cosY - py * sinY;
      const z1 = px * sinY + py * cosY;
      const y2 = pz * cosP - z1 * sinP;
      const z2 = pz * sinP + z1 * cosP;
      return { sx: cx + x1 * scale, sy: cy - y2 * scale, depth: z2 };
    };

    const boxVerts = [
      project(0, 0, 0),
      project(bL, 0, 0),
      project(bL, bW, 0),
      project(0, bW, 0),
      project(0, 0, bH),
      project(bL, 0, bH),
      project(bL, bW, bH),
      project(0, bW, bH)
    ];
    const boxEdges: Array<[number, number]> = [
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

    // Subtle floor shadow under outer box
    ctx.save();
    ctx.beginPath();
    ctx.moveTo(boxVerts[0].sx, boxVerts[0].sy + 4);
    ctx.lineTo(boxVerts[1].sx, boxVerts[1].sy + 4);
    ctx.lineTo(boxVerts[2].sx, boxVerts[2].sy + 4);
    ctx.lineTo(boxVerts[3].sx, boxVerts[3].sy + 4);
    ctx.closePath();
    ctx.fillStyle = palette.isDark ? 'rgba(0, 0, 0, 0.32)' : 'rgba(15, 23, 42, 0.07)';
    ctx.fill();
    ctx.restore();

    // Dashed back wireframe of outer packaging box
    ctx.save();
    ctx.strokeStyle = shadeCssColor(palette.mutedForeground, 1, 0.45);
    ctx.lineWidth = 1;
    ctx.setLineDash([4, 4]);
    for (const [a, b] of boxEdges) {
      ctx.beginPath();
      ctx.moveTo(boxVerts[a].sx, boxVerts[a].sy);
      ctx.lineTo(boxVerts[b].sx, boxVerts[b].sy);
      ctx.stroke();
    }
    ctx.restore();

    // Build packed product cuboids
    const wallCm = Math.max(0, inputs.wallThicknessMm) / 10;
    const gapCm = Math.max(0, inputs.itemGapMm) / 10;
    const explodeStep = explode
      ? Math.min(pack.unitLengthCm, pack.unitWidthCm, pack.unitHeightCm) * 0.14
      : 0;
    const maxLayers = Math.min(pack.nz, Math.max(1, visibleLayers));
    const totalVisible = pack.nx * pack.ny * maxLayers;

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

    if (pack.count > 0 && totalVisible <= 480) {
      for (let iz = 0; iz < maxLayers; iz++) {
        for (let iy = 0; iy < pack.ny; iy++) {
          for (let ix = 0; ix < pack.nx; ix++) {
            const x0 =
              wallCm + ix * (pack.unitLengthCm + gapCm) + (ix - (pack.nx - 1) / 2) * explodeStep;
            const y0 =
              wallCm + iy * (pack.unitWidthCm + gapCm) + (iy - (pack.ny - 1) / 2) * explodeStep;
            const z0 = wallCm + iz * (pack.unitHeightCm + gapCm) + iz * explodeStep;
            const center = project(
              x0 + pack.unitLengthCm / 2,
              y0 + pack.unitWidthCm / 2,
              z0 + pack.unitHeightCm / 2
            );
            cuboids.push({
              x0,
              y0,
              z0,
              dx: pack.unitLengthCm,
              dy: pack.unitWidthCm,
              dz: pack.unitHeightCm,
              depth: center.depth
            });
          }
        }
      }
    } else if (pack.count > 0) {
      const zH = maxLayers * pack.unitHeightCm + Math.max(0, maxLayers - 1) * gapCm;
      const center = project(
        wallCm + pack.usedLengthCm / 2,
        wallCm + pack.usedWidthCm / 2,
        wallCm + zH / 2
      );
      cuboids.push({
        x0: wallCm,
        y0: wallCm,
        z0: wallCm,
        dx: pack.usedLengthCm,
        dy: pack.usedWidthCm,
        dz: zH,
        depth: center.depth
      });
    }

    cuboids.sort((a, b) => a.depth - b.depth);

    const topFill = shadeCssColor(palette.chart1, palette.isDark ? 1.18 : 1.12, 0.94);
    const frontFill = shadeCssColor(palette.chart1, 0.92, 0.94);
    const sideFill = shadeCssColor(palette.chart1, 0.72, 0.94);
    const unitStroke = palette.isDark ? 'rgba(255, 255, 255, 0.22)' : 'rgba(15, 23, 42, 0.22)';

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
          ctx.lineWidth = 0.85;
          ctx.stroke();
        }
      }
    }

    // Crisp outer packaging frame
    ctx.save();
    ctx.strokeStyle = shadeCssColor(palette.chart2, 1, 0.88);
    ctx.lineWidth = 1.5;
    for (const [a, b] of boxEdges) {
      ctx.beginPath();
      ctx.moveTo(boxVerts[a].sx, boxVerts[a].sy);
      ctx.lineTo(boxVerts[b].sx, boxVerts[b].sy);
      ctx.stroke();
    }
    ctx.restore();

    // Dimension callout pills on outer box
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
      const pw = tw + 10;
      const ph = 18;
      ctx.save();
      ctx.beginPath();
      ctx.roundRect(mx - pw / 2, my - ph / 2, pw, ph, 5);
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

    drawPill(boxVerts[0], boxVerts[1], `长 ${bL}cm`, 0, 14);
    drawPill(boxVerts[1], boxVerts[2], `宽 ${bW}cm`, 18, 8);
    drawPill(boxVerts[0], boxVerts[4], `高 ${bH}cm`, -24, 0);
  }, [analysis, camera, explode, inputs, visibleLayers]);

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
      aria-label='3D 装箱透视预览，可拖拽旋转与滚轮缩放'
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

function CompactNumInput({
  label,
  value,
  step = '0.1',
  min = '0',
  disabled,
  onChange
}: {
  label: string;
  value: number;
  step?: string;
  min?: string;
  disabled?: boolean;
  onChange: (next: number) => void;
}) {
  return (
    <label className='flex min-w-0 flex-col gap-1'>
      <span className='text-muted-foreground truncate text-[11px] font-medium'>{label}</span>
      <Input
        type='number'
        step={step}
        min={min}
        disabled={disabled}
        value={Number.isFinite(value) ? value : ''}
        onChange={(e) => {
          const parsed = parsePositiveInput(e.target.value);
          if (parsed != null) onChange(parsed);
        }}
        className='h-7 px-2 font-mono text-xs tabular-nums'
      />
    </label>
  );
}

export default function ProfitPackingVisualizer({
  product,
  freightRateCnyPerKg,
  volumetricDivisorCm3PerKg,
  onApplyFreight,
  disabled = false
}: ProfitPackingVisualizerProps) {
  const controlPrefix = useId();
  const explodeId = `${controlPrefix}-explode`;
  const rateId = `${controlPrefix}-rate`;
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<PackingMode>('item-to-package');
  const [inputs, setInputs] = useState<PackingInputs>(() =>
    initialPackingInputs(product, 'item-to-package')
  );
  const [selectedOrientIndex, setSelectedOrientIndex] = useState<number | null>(null);
  const [visibleLayers, setVisibleLayers] = useState<number>(999);
  const [explode, setExplode] = useState(false);
  const [camera, setCamera] = useState<CameraState>(DEFAULT_CAMERA);
  const [localFreightRate, setLocalFreightRate] = useState<number>(35);
  const [appliedFlash, setAppliedFlash] = useState(false);

  const productKey = `${product?.id ?? 'none'}:${product?.package_length_cm ?? ''}:${product?.package_width_cm ?? ''}:${product?.package_height_cm ?? ''}`;
  useEffect(() => {
    setInputs(initialPackingInputs(product, mode));
    setSelectedOrientIndex(null);
    setVisibleLayers(999);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reset only when product or mode changes
  }, [productKey, mode]);

  const effectiveFreightRate =
    freightRateCnyPerKg != null && freightRateCnyPerKg > 0 ? freightRateCnyPerKg : localFreightRate;
  const effectiveDivisor =
    volumetricDivisorCm3PerKg != null && volumetricDivisorCm3PerKg > 0
      ? volumetricDivisorCm3PerKg
      : 6000;

  const analysis = useMemo(
    () =>
      analyzePacking(inputs, {
        selectedOrientationIndex: selectedOrientIndex,
        freightRateCnyPerKg: effectiveFreightRate,
        volumetricDivisorCm3PerKg: effectiveDivisor
      }),
    [inputs, selectedOrientIndex, effectiveFreightRate, effectiveDivisor]
  );

  const maxLayers = Math.max(1, analysis.active.nz);
  const clampedLayers = Math.min(maxLayers, Math.max(1, visibleLayers));
  const shownUnits =
    analysis.active.count > 0 ? analysis.active.nx * analysis.active.ny * clampedLayers : 0;
  const utilPct = analysis.active.utilization * 100;

  const updateInput = <K extends keyof PackingInputs>(key: K, value: PackingInputs[K]) => {
    setInputs((prev) => ({ ...prev, [key]: value }));
    setVisibleLayers(999);
  };

  const handleTightFit = () => {
    if (!analysis.tightBoxDimsCm) return;
    setInputs((prev) => ({
      ...prev,
      boxLengthCm: analysis.tightBoxDimsCm!.length,
      boxWidthCm: analysis.tightBoxDimsCm!.width,
      boxHeightCm: analysis.tightBoxDimsCm!.height
    }));
  };

  const handleApplyFreight = () => {
    if (analysis.unitFreightCny == null || !onApplyFreight) return;
    onApplyFreight(analysis.unitFreightCny);
    setAppliedFlash(true);
    window.setTimeout(() => setAppliedFlash(false), 1200);
  };

  const unitLabel = mode === 'item-to-package' ? '单件商品' : '单个包装盒';
  const boxLabel = mode === 'item-to-package' ? '包装盒' : '外箱';

  return (
    <Card size='sm' className='gap-0 overflow-hidden py-0'>
      <Collapsible open={open} onOpenChange={setOpen}>
        <div className='flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5'>
          <CollapsibleTrigger className='focus-visible:outline-ring inline-flex items-center gap-2 rounded-sm text-left text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2'>
            <Icons.chevronRight
              aria-hidden='true'
              className={cn(
                'text-muted-foreground size-4 shrink-0 transition-transform duration-200 motion-reduce:transition-none',
                open && 'rotate-90'
              )}
            />
            <Icons.product aria-hidden='true' className='text-primary size-4 shrink-0' />
            <span>装箱与尺寸可视化</span>
          </CollapsibleTrigger>

          <div className='flex flex-wrap items-center gap-1.5 text-xs'>
            <Badge variant='secondary' className='font-mono tabular-nums'>
              {analysis.active.count} 件/{boxLabel} · {analysis.active.nx}×{analysis.active.ny}×
              {analysis.active.nz}
            </Badge>
            <Badge variant='outline' className='font-mono tabular-nums'>
              利用率 {utilPct.toFixed(0)}%
            </Badge>
            <Badge
              variant={analysis.isVolumetric ? 'outline' : 'secondary'}
              className={cn(
                'font-mono tabular-nums',
                analysis.isVolumetric
                  ? 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                  : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
              )}
            >
              {analysis.isVolumetric ? '泡货' : '重货'} {analysis.billableWeightKg.toFixed(2)}kg
            </Badge>
          </div>
        </div>

        <CollapsibleContent className='border-t'>
          <div className='space-y-3 p-3.5'>
            {/* Mode Switch + Compact KPI Strip */}
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <div className='bg-muted/70 inline-flex rounded-lg p-0.5 text-xs'>
                <button
                  type='button'
                  onClick={() => setMode('item-to-package')}
                  className={cn(
                    'rounded-md px-2.5 py-1 font-medium transition-colors',
                    mode === 'item-to-package'
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  商品 → 包装盒
                </button>
                <button
                  type='button'
                  onClick={() => setMode('package-to-carton')}
                  className={cn(
                    'rounded-md px-2.5 py-1 font-medium transition-colors',
                    mode === 'package-to-carton'
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  包装盒 → 外箱
                </button>
              </div>

              <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
                <span>
                  内径{' '}
                  <strong className='text-foreground font-mono tabular-nums'>
                    {analysis.innerLengthCm.toFixed(1)}×{analysis.innerWidthCm.toFixed(1)}×
                    {analysis.innerHeightCm.toFixed(1)}
                  </strong>{' '}
                  cm
                </span>
                <span aria-hidden='true'>·</span>
                <span>
                  余量{' '}
                  <strong className='text-foreground font-mono tabular-nums'>
                    +{analysis.active.remLengthCm.toFixed(1)}/+
                    {analysis.active.remWidthCm.toFixed(1)}/+
                    {analysis.active.remHeightCm.toFixed(1)}
                  </strong>{' '}
                  cm
                </span>
              </div>
            </div>

            {/* 4-Metric KPI Strip */}
            <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
              <div className='bg-muted/35 rounded-lg border px-3 py-2'>
                <div className='text-muted-foreground text-[11px]'>一{boxLabel}可装</div>
                <div className='mt-0.5 flex items-baseline gap-1'>
                  <span className='text-primary font-mono text-lg font-semibold tabular-nums'>
                    {analysis.active.count}
                  </span>
                  <span className='text-muted-foreground text-xs'>件</span>
                  <span className='text-muted-foreground ml-auto font-mono text-[11px] tabular-nums'>
                    {analysis.active.nx}×{analysis.active.ny}×{analysis.active.nz}
                  </span>
                </div>
              </div>

              <div className='bg-muted/35 rounded-lg border px-3 py-2'>
                <div className='text-muted-foreground flex items-center justify-between text-[11px]'>
                  <span>空间利用率</span>
                  <span className='font-mono tabular-nums'>{utilPct.toFixed(1)}%</span>
                </div>
                <div className='bg-muted mt-2 h-1.5 w-full overflow-hidden rounded-full'>
                  <div
                    className={cn(
                      'h-full rounded-full transition-all',
                      utilPct >= 75
                        ? 'bg-emerald-500'
                        : utilPct >= 55
                          ? 'bg-amber-500'
                          : 'bg-destructive'
                    )}
                    style={{ width: `${Math.min(100, utilPct)}%` }}
                  />
                </div>
              </div>

              <div className='bg-muted/35 rounded-lg border px-3 py-2'>
                <div className='text-muted-foreground flex items-center justify-between text-[11px]'>
                  <span>整{boxLabel}计费重</span>
                  <span
                    className={cn(
                      'font-medium',
                      analysis.isVolumetric
                        ? 'text-amber-600 dark:text-amber-400'
                        : 'text-emerald-600 dark:text-emerald-400'
                    )}
                  >
                    {analysis.isVolumetric ? '泡货' : '重货'}
                  </span>
                </div>
                <div className='mt-0.5 flex items-baseline justify-between gap-1'>
                  <span className='font-mono text-lg font-semibold tabular-nums'>
                    {analysis.billableWeightKg.toFixed(2)}
                  </span>
                  <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                    实{analysis.actualWeightKg.toFixed(2)}/体
                    {analysis.volumetricWeightKg.toFixed(2)}
                  </span>
                </div>
              </div>

              <div className='bg-muted/35 rounded-lg border px-3 py-2'>
                <div className='text-muted-foreground flex items-center justify-between text-[11px]'>
                  <span>单件分摊头程</span>
                  <span className='font-mono tabular-nums'>¥{effectiveFreightRate}/kg</span>
                </div>
                <div className='mt-0.5 flex items-baseline justify-between gap-1'>
                  <span className='font-mono text-lg font-semibold tabular-nums'>
                    {analysis.unitFreightCny != null
                      ? `¥${analysis.unitFreightCny.toFixed(2)}`
                      : '—'}
                  </span>
                  <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                    整{boxLabel} ¥{analysis.boxFreightCny?.toFixed(1) ?? '—'}
                  </span>
                </div>
              </div>
            </div>

            {/* Main Grid: Controls (5 cols) + 3D Viewport (7 cols) */}
            <div className='grid grid-cols-1 gap-3 lg:grid-cols-12'>
              {/* Left Controls */}
              <div className='flex flex-col justify-between gap-2.5 lg:col-span-5'>
                {/* Item Dimensions */}
                <div className='bg-muted/25 space-y-2 rounded-lg border p-2.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='flex items-center gap-1.5 font-medium'>
                      <span className='bg-chart-1 inline-block size-2 rounded-xs' />
                      {unitLabel}尺寸
                    </span>
                    <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                      {analysis.itemVolumeCm3.toFixed(0)} cm³
                    </span>
                  </div>
                  <div className='grid grid-cols-4 gap-1.5'>
                    <CompactNumInput
                      label='长 cm'
                      value={inputs.itemLengthCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('itemLengthCm', v)}
                    />
                    <CompactNumInput
                      label='宽 cm'
                      value={inputs.itemWidthCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('itemWidthCm', v)}
                    />
                    <CompactNumInput
                      label='高 cm'
                      value={inputs.itemHeightCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('itemHeightCm', v)}
                    />
                    <CompactNumInput
                      label='单重 g'
                      step='1'
                      value={inputs.itemWeightG}
                      disabled={disabled}
                      onChange={(v) => updateInput('itemWeightG', v)}
                    />
                  </div>
                </div>

                {/* Box Dimensions */}
                <div className='bg-muted/25 space-y-2 rounded-lg border p-2.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='flex items-center gap-1.5 font-medium'>
                      <span className='border-chart-2 inline-block size-2 rounded-xs border-2' />
                      {boxLabel}外径
                    </span>
                    <button
                      type='button'
                      disabled={disabled || !analysis.tightBoxDimsCm}
                      onClick={handleTightFit}
                      className='text-primary text-xs font-medium hover:underline disabled:opacity-40'
                    >
                      贴合裁剪空隙
                    </button>
                  </div>
                  <div className='grid grid-cols-5 gap-1.5'>
                    <CompactNumInput
                      label='长 cm'
                      value={inputs.boxLengthCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('boxLengthCm', v)}
                    />
                    <CompactNumInput
                      label='宽 cm'
                      value={inputs.boxWidthCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('boxWidthCm', v)}
                    />
                    <CompactNumInput
                      label='高 cm'
                      value={inputs.boxHeightCm}
                      disabled={disabled}
                      onChange={(v) => updateInput('boxHeightCm', v)}
                    />
                    <CompactNumInput
                      label='皮重 g'
                      step='5'
                      value={inputs.boxWeightG}
                      disabled={disabled}
                      onChange={(v) => updateInput('boxWeightG', v)}
                    />
                    <CompactNumInput
                      label='壁厚 mm'
                      step='0.5'
                      value={inputs.wallThicknessMm}
                      disabled={disabled}
                      onChange={(v) => updateInput('wallThicknessMm', v)}
                    />
                  </div>
                </div>

                {/* 6-Orientation Selector */}
                <div className='bg-muted/25 space-y-1.5 rounded-lg border p-2.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='font-medium'>6 种摆放方向</span>
                    {selectedOrientIndex != null && (
                      <button
                        type='button'
                        onClick={() => {
                          setSelectedOrientIndex(null);
                          setVisibleLayers(999);
                        }}
                        className='text-primary text-[11px] hover:underline'
                      >
                        恢复最优
                      </button>
                    )}
                  </div>
                  <div className='grid grid-cols-2 gap-1.5'>
                    {analysis.orientations.map((orient) => {
                      const isActive = orient.index === analysis.activeIndex;
                      const isBest = orient.index === analysis.bestIndex && orient.count > 0;
                      return (
                        <button
                          key={orient.index}
                          type='button'
                          onClick={() => {
                            setSelectedOrientIndex(orient.index);
                            setVisibleLayers(999);
                          }}
                          className={cn(
                            'flex items-center justify-between rounded-md border px-2 py-1 text-xs transition-colors',
                            isActive
                              ? 'border-primary bg-primary/10 text-foreground font-medium'
                              : 'bg-background/80 text-muted-foreground hover:bg-accent hover:text-foreground'
                          )}
                        >
                          <span className='truncate'>
                            {orient.label}
                            {isBest ? ' ★' : ''}
                          </span>
                          <span className='ml-1 shrink-0 font-mono tabular-nums'>
                            {orient.count}件
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              </div>

              {/* Right 3D Viewport */}
              <div className='bg-muted/25 flex flex-col overflow-hidden rounded-lg border lg:col-span-7'>
                <div className='bg-card/60 flex flex-wrap items-center justify-between gap-2 border-b px-2.5 py-1.5 text-xs'>
                  <div className='flex items-center gap-1'>
                    {(
                      [
                        ['iso', '等轴测', DEFAULT_CAMERA],
                        ['top', '俯视', { yaw: 0, pitch: 1.55, zoom: 1 }],
                        ['front', '正视', { yaw: 0, pitch: 0, zoom: 1 }],
                        ['side', '侧视', { yaw: -1.57, pitch: 0, zoom: 1 }]
                      ] as const
                    ).map(([id, label, cam]) => (
                      <Button
                        key={id}
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-6 px-2 text-xs'
                        onClick={() => setCamera(cam)}
                      >
                        {label}
                      </Button>
                    ))}
                  </div>

                  <div className='flex items-center gap-2.5'>
                    <div className='text-muted-foreground flex items-center gap-1.5 text-xs select-none'>
                      <Switch
                        id={explodeId}
                        size='sm'
                        checked={explode}
                        onCheckedChange={(checked) => setExplode(checked)}
                      />
                      <label htmlFor={explodeId} className='cursor-pointer'>
                        爆炸间距
                      </label>
                    </div>
                    <Badge variant='outline' className='text-[11px]'>
                      FBA {analysis.fbaTier.label}
                    </Badge>
                  </div>
                </div>

                <div className='relative min-h-[230px] flex-1 select-none'>
                  <PackingCanvas3D
                    inputs={inputs}
                    analysis={analysis}
                    visibleLayers={clampedLayers}
                    explode={explode}
                    camera={camera}
                    onCameraChange={setCamera}
                  />
                  <span className='bg-card/85 text-muted-foreground pointer-events-none absolute top-2 left-2.5 rounded-md border px-2 py-0.5 text-[11px] backdrop-blur-xs'>
                    拖拽旋转 · 滚轮缩放
                  </span>
                  {analysis.active.count === 0 && (
                    <div className='pointer-events-none absolute inset-0 flex items-center justify-center'>
                      <Badge variant='destructive' className='px-3 py-1 text-xs'>
                        当前{boxLabel}内径小于{unitLabel}尺寸，无法装入（0 件）
                      </Badge>
                    </div>
                  )}
                </div>

                {/* Layer Slider */}
                <div className='bg-card/60 flex items-center gap-3 border-t px-3 py-2 text-xs'>
                  <span className='text-muted-foreground shrink-0'>逐层透视</span>
                  <Slider
                    aria-label='逐层透视'
                    min={1}
                    max={maxLayers}
                    step={1}
                    value={[clampedLayers]}
                    disabled={analysis.active.count === 0 || maxLayers <= 1}
                    onValueChange={(vals) => {
                      const next = Array.isArray(vals) ? vals[0] : vals;
                      if (typeof next === 'number') setVisibleLayers(next);
                    }}
                    className='flex-1'
                  />
                  <span className='text-muted-foreground shrink-0 font-mono tabular-nums'>
                    {analysis.active.count > 0
                      ? `${clampedLayers}/${analysis.active.nz} 层 (${shownUnits}件)`
                      : '0 层'}
                  </span>
                </div>
              </div>
            </div>

            {/* Footer Action Bar: Freight Reference + Apply to Form */}
            <div className='bg-muted/35 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'>
              <div className='text-muted-foreground flex flex-wrap items-center gap-2'>
                {freightRateCnyPerKg == null || freightRateCnyPerKg <= 0 ? (
                  <div className='flex items-center gap-1.5'>
                    <label htmlFor={rateId}>测算单价</label>
                    <Input
                      id={rateId}
                      type='number'
                      step='1'
                      min='0'
                      value={localFreightRate}
                      onChange={(e) => {
                        const parsed = parsePositiveInput(e.target.value);
                        if (parsed != null) setLocalFreightRate(parsed);
                      }}
                      className='h-6 w-16 px-1.5 font-mono text-xs tabular-nums'
                    />
                    <span>CNY/kg</span>
                  </div>
                ) : (
                  <span>
                    按表单头程单价{' '}
                    <strong className='text-foreground font-mono'>¥{freightRateCnyPerKg}/kg</strong>
                    （分母 {effectiveDivisor}）
                  </span>
                )}
                {analysis.volumetricPremiumPerUnitCny != null &&
                  analysis.volumetricPremiumPerUnitCny > 0.05 && (
                    <span className='text-amber-600 dark:text-amber-400'>
                      · 泡货单件多付约 ¥{analysis.volumetricPremiumPerUnitCny.toFixed(2)}
                    </span>
                  )}
              </div>

              {onApplyFreight && (
                <Button
                  type='button'
                  size='sm'
                  variant={appliedFlash ? 'secondary' : 'default'}
                  disabled={disabled || analysis.unitFreightCny == null}
                  onClick={handleApplyFreight}
                  className='h-7 gap-1.5 text-xs'
                >
                  {appliedFlash ? (
                    <>
                      <Icons.check aria-hidden='true' className='size-3.5' />
                      已回填至头程 CNY
                    </>
                  ) : (
                    <>
                      回填单件头程
                      {analysis.unitFreightCny != null
                        ? ` (¥${analysis.unitFreightCny.toFixed(2)})`
                        : ''}
                    </>
                  )}
                </Button>
              )}
            </div>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </Card>
  );
}
