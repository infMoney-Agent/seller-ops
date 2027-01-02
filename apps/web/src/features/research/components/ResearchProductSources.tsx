'use client';

import { Button } from '@/components/ui/button';
import type { ProductSource } from '../batch-fetch-store';

export default function ResearchProductSources({
  disabled,
  onChoose
}: {
  disabled?: boolean;
  onChoose: (source: ProductSource) => void;
}) {
  return (
    <fieldset disabled={disabled} className='min-w-0 space-y-2'>
      <legend className='text-xs font-medium text-muted-foreground'>
        选择来源后立即获取该来源支持的全部商品数据
      </legend>
      <div className='grid grid-cols-1 gap-2 sm:grid-cols-2'>
        {(
          [
            ['amazon', '亚马逊', '商品详情、卖家、售价、评分和上架日期等'],
            ['sellersprite', '卖家精灵', '商品资料、上架日期、父子体销量和趋势等']
          ] as const
        ).map(([source, title, description]) => (
          <Button
            key={source}
            type='button'
            variant='outline'
            disabled={disabled}
            className='h-auto min-h-16 flex-col items-start gap-1 rounded-lg px-3 py-3 text-left whitespace-normal hover:border-primary'
            onClick={() => onChoose(source)}
          >
            <span className='text-sm font-semibold'>{title}</span>
            <span className='text-xs font-normal text-muted-foreground'>{description}</span>
          </Button>
        ))}
      </div>
    </fieldset>
  );
}
