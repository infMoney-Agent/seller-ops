'use client';
import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import ExtensionInstallDialog from '@/components/ExtensionInstallDialog';
import {
  detectExtension,
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';
import {
  confirmScreeningAmazonDiffs,
  fetchScreeningProductFromAmazon,
  request,
  type ScreeningAmazonFetchResult
} from '../service';
import type { Product } from '../types';
import { AmazonFieldSyncCard } from './AmazonFieldSyncCard';
import { Button, Field, Input, type Action } from './shared';

const fields: [keyof Product, string][] = [
  ['parent_asin', '父 ASIN'],
  ['material', '材质'],
  ['product_length_cm', '商品长 cm'],
  ['product_width_cm', '商品宽 cm'],
  ['product_height_cm', '商品高 cm'],
  ['weight_g', '产品净重 g'],
  ['package_weight_g', '包装后重量 g'],
  ['package_length_cm', '包装长 cm'],
  ['package_width_cm', '包装宽 cm'],
  ['package_height_cm', '包装高 cm'],
  ['units_per_pack', '每套数量'],
  ['carton_units', '装箱数量'],
  ['carton_weight_g', '外箱重量 g'],
  ['carton_length_cm', '外箱长 cm'],
  ['carton_width_cm', '外箱宽 cm'],
  ['carton_height_cm', '外箱高 cm']
];

const readField = (obj: Record<string, unknown>, snakeKey: string): unknown => {
  if (obj[snakeKey] !== undefined && obj[snakeKey] !== null) return obj[snakeKey];
  const camelKey = snakeKey.replace(/_([a-z])/g, (_, ch: string) => ch.toUpperCase());
  return obj[camelKey];
};

export default function ProductParameters({
  product,
  act,
  busy,
  close
}: {
  product: Product;
  act: Action;
  busy: boolean;
  close: () => void;
}) {
  const qc = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      fields.map(([key]) => [key, product[key] == null ? '' : String(product[key])])
    )
  );
  const [fetchingAmazon, setFetchingAmazon] = useState(false);
  const [confirmingAmazon, setConfirmingAmazon] = useState(false);
  const [amazonError, setAmazonError] = useState('');
  const [amazonFetch, setAmazonFetch] = useState<ScreeningAmazonFetchResult | null>(null);
  const [syncedItemDim, setSyncedItemDim] = useState('');
  const [syncedPkgDim, setSyncedPkgDim] = useState('');

  const syncLocalValuesFromProduct = (updated?: Record<string, unknown>) => {
    if (!updated) return;
    const nextItemDim = readField(updated, 'product_dimensions');
    if (typeof nextItemDim === 'string' && nextItemDim.trim()) {
      setSyncedItemDim(nextItemDim.trim());
    }
    const nextPkgDim = readField(updated, 'package_dimensions');
    if (typeof nextPkgDim === 'string' && nextPkgDim.trim()) {
      setSyncedPkgDim(nextPkgDim.trim());
    }
    setValues((prev) => {
      const next = { ...prev };
      for (const [key] of fields) {
        const val = readField(updated, String(key));
        if (val !== undefined && val !== null && String(val) !== '') {
          next[key] = String(val);
        }
      }
      return next;
    });
  };

  const [amazonActionUrl, setAmazonActionUrl] = useState('');
  const [installDialogOpen, setInstallDialogOpen] = useState(false);

  async function handleFetchFromAmazon() {
    setFetchingAmazon(true);
    setAmazonError('');
    setAmazonActionUrl('');
    try {
      let snapshot: { pageHtml: string; pageUrl: string; clientSource: string } | undefined;
      if (product.asin) {
        const extStatus = await detectExtension(400);
        if (extStatus.installed) {
          const captured = await fetchAmazonProductViaExtension(product.asin, 'US');
          snapshot = {
            pageHtml: captured.pageHtml,
            pageUrl: captured.pageUrl,
            clientSource: captured.clientSource
          };
        }
      }
      const res = await fetchScreeningProductFromAmazon(String(product.id), snapshot);
      setAmazonFetch(res);
      syncLocalValuesFromProduct(res.product);
      void qc.invalidateQueries({ queryKey: ['screening'] });
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setAmazonError(err.message);
        if (err.actionUrl) setAmazonActionUrl(err.actionUrl);
      } else {
        setAmazonError(err instanceof Error ? err.message : '从亚马逊获取资料失败');
      }
    } finally {
      setFetchingAmazon(false);
    }
  }

  const itemDimText =
    syncedItemDim ||
    product.product_dimensions ||
    product.product_dimensions_original ||
    (values.product_length_cm && values.product_width_cm && values.product_height_cm
      ? `${values.product_length_cm} × ${values.product_width_cm} × ${values.product_height_cm} cm`
      : '—');
  const pkgDimText =
    syncedPkgDim ||
    product.package_dimensions ||
    product.package_dimensions_original ||
    (values.package_length_cm && values.package_width_cm && values.package_height_cm
      ? `${values.package_length_cm} × ${values.package_width_cm} × ${values.package_height_cm} cm`
      : '—');

  return (
    <section aria-label='商品参数' className='space-y-2.5 rounded-xl border p-3.5 text-xs'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='font-semibold text-foreground'>商品参数</span>
        <div className='flex items-center gap-1.5'>
          <Button
            size='sm'
            variant='outline'
            disabled={busy || fetchingAmazon}
            onClick={() => void handleFetchFromAmazon()}
          >
            {fetchingAmazon ? '获取中…' : '从亚马逊获取资料'}
          </Button>
          <Button size='sm' variant='ghost' onClick={() => setInstallDialogOpen(true)}>
            扩展
          </Button>
          <Button size='sm' variant='ghost' disabled={busy} onClick={() => setEditing((v) => !v)}>
            {editing ? '收起' : '编辑'}
          </Button>
        </div>
      </div>

      {/* 简洁参数摘要 */}
      <div className='grid grid-cols-2 gap-x-4 gap-y-1.5 rounded-lg bg-muted/30 px-3 py-2 text-[11px]'>
        <div>
          <span className='text-muted-foreground'>商品尺寸：</span>
          <span className='font-mono tabular-nums'>{itemDimText}</span>
        </div>
        <div>
          <span className='text-muted-foreground'>包装尺寸：</span>
          <span className='font-mono tabular-nums'>{pkgDimText}</span>
        </div>
        <div>
          <span className='text-muted-foreground'>产品净重：</span>
          <span className='font-mono tabular-nums'>
            {values.weight_g ? `${values.weight_g} g` : '—'}
          </span>
        </div>
        <div>
          <span className='text-muted-foreground'>包装毛重：</span>
          <span className='font-mono tabular-nums'>
            {values.package_weight_g ? `${values.package_weight_g} g` : '—'}
          </span>
        </div>
        {values.material ? (
          <div className='col-span-2'>
            <span className='text-muted-foreground'>材质：</span>
            <span>{values.material}</span>
          </div>
        ) : null}
      </div>

      {amazonError ? (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-2.5 py-1.5 text-[11px] text-destructive'>
          <span>{amazonError}</span>
          <div className='flex items-center gap-1.5'>
            {amazonActionUrl ? (
              <Button
                size='sm'
                variant='outline'
                onClick={() => void openLoginTabViaExtension(amazonActionUrl)}
              >
                前往登录 / 验证
              </Button>
            ) : (
              <Button size='sm' variant='outline' onClick={() => setInstallDialogOpen(true)}>
                下载浏览器扩展
              </Button>
            )}
          </div>
        </div>
      ) : null}

      <ExtensionInstallDialog
        open={installDialogOpen}
        onClose={() => setInstallDialogOpen(false)}
      />

      <AmazonFieldSyncCard
        fetchResult={
          amazonFetch
            ? {
                asinLabel: product.asin || undefined,
                filledFields: amazonFetch.filledFields || [],
                unchangedFields: amazonFetch.unchangedFields || [],
                pendingDiffs: amazonFetch.pendingDiffs || [],
                unavailableFields: amazonFetch.unavailableFields || [],
                confirmToken: amazonFetch.confirmToken || '',
                warnings: amazonFetch.warnings || []
              }
            : null
        }
        confirming={confirmingAmazon}
        onConfirm={async (token, selectedFields) => {
          setConfirmingAmazon(true);
          try {
            const res = await confirmScreeningAmazonDiffs(
              String(product.id),
              token,
              selectedFields
            );
            syncLocalValuesFromProduct(res.product);
            void qc.invalidateQueries({ queryKey: ['screening'] });
            return {
              appliedFields: res.appliedFields || [],
              skippedFields: res.skippedFields || [],
              staleDiffs: res.staleDiffs || [],
              nextConfirmToken: res.nextConfirmToken || '',
              conflict: Boolean(res.conflict)
            };
          } finally {
            setConfirmingAmazon(false);
          }
        }}
        onDismiss={() => setAmazonFetch(null)}
      />

      {editing ? (
        <div className='space-y-3 border-t pt-2.5'>
          <div className='grid gap-2.5 sm:grid-cols-3'>
            {fields.map(([key, label]) => (
              <Field key={key} label={label}>
                <Input
                  type={key === 'material' || key === 'parent_asin' ? 'text' : 'number'}
                  min='0'
                  step={key === 'units_per_pack' || key === 'carton_units' ? '1' : '0.000001'}
                  value={values[key] || ''}
                  onChange={(e) => setValues((old) => ({ ...old, [key]: e.target.value }))}
                />
              </Field>
            ))}
          </div>
          <div className='flex justify-end'>
            <Button
              size='sm'
              disabled={busy}
              onClick={() =>
                void act(async () => {
                  const body: Record<string, string | number | null> = {
                    expected_data_revision: product.data_revision
                  };
                  for (const [key] of fields) {
                    const value = values[key]?.trim();
                    body[key] = !value
                      ? null
                      : key === 'parent_asin'
                        ? value.toUpperCase()
                        : key === 'units_per_pack' || key === 'carton_units'
                          ? Number(value)
                          : value;
                  }
                  await request(`/products/${product.id}/parameters`, 'PATCH', body);
                  setEditing(false);
                  close();
                }, '商品参数已保存')
              }
            >
              保存商品参数
            </Button>
          </div>
        </div>
      ) : null}
    </section>
  );
}
