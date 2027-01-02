'use client';

import { Button } from '@/components/ui/button';
import { AsinTools } from '@/components/product/ProductIdentity';
import { useMemo, useState } from 'react';
import { cn } from '@/lib/utils';
import {
  KEYWORD_COLORS,
  KEYWORD_PILL_STYLES,
  buildMonthSlots,
  formatWanAxis,
  shortMonthLabel
} from '../detail-helpers';
import { formatInteger, type KeywordLink, type ResearchKeyword } from '../types';

function formatKeywordTitle(keyword: ResearchKeyword): string | undefined {
  const zh = keyword.textZh?.trim();
  if (!zh || zh === keyword.text) return undefined;
  return `${keyword.text}（${zh}）`;
}

function renderKeywordLabel(keyword: ResearchKeyword) {
  const zh = keyword.textZh?.trim();
  if (!zh || zh === keyword.text) {
    return <span lang='en'>{keyword.text}</span>;
  }
  return (
    <span className='inline-flex flex-wrap items-center gap-1'>
      <span lang='en'>{keyword.text}</span>
      <span aria-hidden='true' className='opacity-55'>
        ·
      </span>
      <span lang='zh-CN' className='font-normal opacity-85'>
        {zh}
      </span>
    </span>
  );
}

export function KeywordTrendChart({
  keywords,
  endMonth,
  months,
  onToggleVisible,
  busy,
  visibleKeywordIds,
  highlightedKeywordIds,
  activeSubjectAsin,
  hasPoolSubjects,
  onShowOnlySubject,
  onShowAllKeywords
}: {
  keywords: KeywordLink[];
  endMonth: string;
  months: 12 | 24 | 60;
  onToggleVisible: (keywordId: string, next: boolean) => void;
  busy: boolean;
  visibleKeywordIds: Set<string>;
  highlightedKeywordIds: Set<string>;
  activeSubjectAsin?: string;
  hasPoolSubjects?: boolean;
  onShowOnlySubject?: () => void;
  onShowAllKeywords?: () => void;
}) {
  const visible = useMemo(
    () => keywords.filter((k) => visibleKeywordIds.has(k.keyword.id)),
    [keywords, visibleKeywordIds]
  );
  const slots = useMemo(() => buildMonthSlots(endMonth, months), [endMonth, months]);
  const [hoveredMonth, setHoveredMonth] = useState<string>('');

  const maxVol = useMemo(() => {
    let max = 0;
    for (const kw of visible) {
      for (const p of kw.points) {
        if (slots.includes(p.month) && p.searchVolume !== undefined) {
          const n = Number(p.searchVolume);
          if (Number.isFinite(n) && n > max) max = n;
        }
      }
    }
    return max * 1.12;
  }, [visible, slots]);

  const width = 800;
  const height = 245;
  const padLeft = 62;
  const padRight = 24;
  const padTop = 22;
  const padBottom = 34;
  const innerW = width - padLeft - padRight;
  const innerH = height - padTop - padBottom;
  const step = slots.length > 1 ? innerW / (slots.length - 1) : 0;
  const labelStep = slots.length <= 12 ? 1 : slots.length <= 24 ? 2 : 6;
  const yTicks = [0, 0.25, 0.5, 0.75, 1].map((r) => ({
    y: padTop + innerH * (1 - r),
    label: formatWanAxis(maxVol * r)
  }));

  const showSubjectFilterBar =
    Boolean(hasPoolSubjects) &&
    highlightedKeywordIds.size > 0 &&
    keywords.length > highlightedKeywordIds.size;

  return (
    <div className='space-y-2.5'>
      {showSubjectFilterBar ? (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/20 bg-primary/[0.04] px-3 py-1.5 text-xs'>
          <div className='flex flex-wrap items-center gap-1.5 text-muted-foreground'>
            <span className='inline-flex items-center gap-1 rounded bg-primary/15 px-1.5 py-0.5 text-[11px] font-semibold text-primary'>
              <span>当前分析商品 {activeSubjectAsin}</span>
              {activeSubjectAsin ? <AsinTools asin={activeSubjectAsin} /> : null}
            </span>
            <span>
              高亮显示所属核心词{' '}
              <strong className='text-foreground'>{highlightedKeywordIds.size}</strong> 个，全池共{' '}
              <strong className='text-foreground'>{keywords.length}</strong> 个去重关键词
            </span>
          </div>
          <div className='flex items-center gap-1.5'>
            <Button
              variant='outline'
              size='xs'
              type='button'
              onClick={onShowOnlySubject}
              className='rounded-md border border-primary/30 bg-background px-2 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/10'
            >
              仅看当前分析商品 ({highlightedKeywordIds.size})
            </Button>
            <Button
              variant='outline'
              size='xs'
              type='button'
              onClick={onShowAllKeywords}
              className='rounded-md border bg-background px-2 py-0.5 text-[11px] font-medium text-foreground hover:bg-muted'
            >
              显示全池 ({keywords.length})
            </Button>
          </div>
        </div>
      ) : null}

      {/* Interactive colored pill toggles matching Demo */}
      {keywords.length > 0 ? (
        <div className='flex flex-wrap items-center justify-center gap-2 py-1'>
          {keywords.map((kw, idx) => {
            const color = KEYWORD_COLORS[idx % KEYWORD_COLORS.length];
            const pillStyle = KEYWORD_PILL_STYLES[idx % KEYWORD_PILL_STYLES.length];
            const isVisible = visibleKeywordIds.has(kw.keyword.id);
            const isHighlighted = highlightedKeywordIds.has(kw.keyword.id);
            return (
              // ui-guard-ignore: chart legend toggle chip
              <button
                key={kw.keyword.id}
                type='button'
                disabled={busy}
                aria-pressed={isVisible}
                title={formatKeywordTitle(kw.keyword)}
                onClick={() => onToggleVisible(kw.keyword.id, !isVisible)}
                className={cn(
                  'inline-flex items-center gap-1.5 min-h-8 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors',
                  isVisible
                    ? pillStyle
                    : isHighlighted
                      ? 'border-primary/40 bg-primary/[0.06] text-foreground/80 line-through'
                      : 'border-dashed border-border/80 bg-muted/30 text-muted-foreground/80',
                  isHighlighted && 'ring-1 ring-primary/45 shadow-xs'
                )}
              >
                <span
                  className='inline-block size-2 rounded-full border-2 bg-white'
                  style={{ borderColor: isVisible || isHighlighted ? color : 'currentColor' }}
                />
                {renderKeywordLabel(kw.keyword)}
                {isHighlighted && hasPoolSubjects ? (
                  <span className='rounded bg-primary/15 px-1 py-0.5 text-[10px] leading-none font-semibold text-primary no-underline'>
                    商品
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>
      ) : null}

      {/* Hover hint / live comparison bar */}
      <div className='min-h-11 rounded-xl border border-border/50 bg-muted/35 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground'>
        {hoveredMonth && visible.length > 0 ? (
          <div className='flex flex-wrap items-center gap-3'>
            <strong className='font-mono text-foreground'>{hoveredMonth}</strong>
            {visible.map((kw) => {
              const idx = keywords.findIndex((item) => item.keyword.id === kw.keyword.id);
              const pt = kw.points.find((p) => p.month === hoveredMonth);
              return (
                <span key={kw.keyword.id} className='inline-flex items-center gap-1'>
                  <span
                    className='inline-block size-2 rounded-full'
                    style={{ backgroundColor: KEYWORD_COLORS[idx % KEYWORD_COLORS.length] }}
                  />
                  <span>
                    {renderKeywordLabel(kw.keyword)}
                    <span>：</span>
                  </span>
                  <strong className='text-foreground'>
                    {pt?.searchVolume !== undefined ? formatInteger(pt.searchVolume) : '无数据'}
                  </strong>
                </span>
              );
            })}
          </div>
        ) : (
          <span>
            将鼠标移至下方折线图任意月份节点，可对比各核心词当月搜索量；点击上方大词图例胶囊可暂时隐藏大词以放大观察细分词趋势
          </span>
        )}
      </div>

      {visible.length === 0 ? (
        <div className='rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground'>
          当前没有可见的关键词曲线，请点击上方关键词胶囊或绑定关键词。
        </div>
      ) : (
        <div className='overflow-x-auto'>
          <svg
            viewBox={`0 0 ${width} ${height}`}
            className='h-auto w-full min-w-[560px] select-none'
            role='img'
            aria-label='核心关键词月度搜索量趋势，可使用下方月份选择器查看各词精确数值'
            onMouseLeave={() => setHoveredMonth('')}
          >
            {yTicks.map((t, i) => (
              <g key={i}>
                <line
                  x1={padLeft}
                  y1={t.y}
                  x2={width - padRight}
                  y2={t.y}
                  stroke='currentColor'
                  strokeOpacity={0.08}
                />
                <text
                  x={padLeft - 6}
                  y={t.y + 3}
                  textAnchor='end'
                  fill='#0284c7'
                  fillOpacity={0.75}
                  fontSize={10}
                >
                  {t.label}
                </text>
              </g>
            ))}

            {visible.map((kw) => {
              const origIdx = keywords.findIndex((k) => k.keyword.id === kw.keyword.id);
              const color = KEYWORD_COLORS[(origIdx >= 0 ? origIdx : 0) % KEYWORD_COLORS.length];
              const map = new Map<string, number>();
              for (const p of kw.points) {
                if (p.searchVolume !== undefined) map.set(p.month, Number(p.searchVolume));
              }
              const segs: string[] = [];
              let cur = '';
              slots.forEach((m, idx) => {
                const v = map.get(m);
                if (v === undefined || maxVol <= 0) {
                  if (cur) {
                    segs.push(cur);
                    cur = '';
                  }
                  return;
                }
                const x = padLeft + idx * step;
                const y = padTop + innerH - (v / maxVol) * innerH;
                cur += cur
                  ? ` L ${x.toFixed(1)} ${y.toFixed(1)}`
                  : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
              });
              if (cur) segs.push(cur);

              return (
                <g key={kw.keyword.id}>
                  {segs.map((d, i) => (
                    <path
                      key={i}
                      d={d}
                      fill='none'
                      stroke={color}
                      strokeWidth={2.2}
                      strokeLinecap='round'
                      strokeLinejoin='round'
                    />
                  ))}
                  {slots.map((m, idx) => {
                    const v = map.get(m);
                    if (v === undefined || maxVol <= 0) return null;
                    const x = padLeft + idx * step;
                    const y = padTop + innerH - (v / maxVol) * innerH;
                    return (
                      <circle
                        key={`${kw.keyword.id}-${m}`}
                        cx={x}
                        cy={y}
                        r={hoveredMonth === m ? 4.5 : 3.2}
                        fill='#ffffff'
                        stroke={color}
                        strokeWidth={2}
                        pointerEvents='none'
                      />
                    );
                  })}
                </g>
              );
            })}

            {hoveredMonth && slots.includes(hoveredMonth) ? (
              <line
                x1={padLeft + slots.indexOf(hoveredMonth) * step}
                x2={padLeft + slots.indexOf(hoveredMonth) * step}
                y1={padTop}
                y2={padTop + innerH}
                stroke='currentColor'
                strokeOpacity={0.35}
                strokeDasharray='3 3'
                pointerEvents='none'
              />
            ) : null}
            {/* Hover hit zones & X-axis labels */}
            {slots.map((m, idx) => {
              const x = padLeft + idx * step;
              return (
                <g key={m} onMouseEnter={() => setHoveredMonth(m)}>
                  <rect
                    x={x - Math.max(step / 2, 8)}
                    y={padTop}
                    width={Math.max(step, 16)}
                    height={innerH}
                    fill={hoveredMonth === m ? 'currentColor' : 'transparent'}
                    fillOpacity={hoveredMonth === m ? 0.04 : 0}
                  />
                  {idx % labelStep === 0 || idx === slots.length - 1 ? (
                    <text
                      x={x}
                      y={height - 7}
                      textAnchor='middle'
                      fill='currentColor'
                      fillOpacity={hoveredMonth === m ? 0.9 : 0.5}
                      fontSize={10}
                    >
                      {shortMonthLabel(m)}
                    </text>
                  ) : null}
                </g>
              );
            })}
          </svg>
        </div>
      )}
      {keywords.length > 0 ? (
        <label className='flex items-center justify-end gap-2 text-[11px] text-muted-foreground'>
          查看月份
          <select
            aria-label='关键词图月份'
            value={hoveredMonth}
            onChange={(e) => setHoveredMonth(e.target.value)}
            className='min-h-7 rounded-lg border bg-card px-2 text-foreground'
          >
            <option value=''>选择月份查看搜索量</option>
            {slots.map((month) => (
              <option key={month} value={month}>
                {month}
              </option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}
