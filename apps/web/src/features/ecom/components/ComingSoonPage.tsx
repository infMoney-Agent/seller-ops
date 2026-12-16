import Link from 'next/link';
import PageContainer from '@/components/layout/page-container';
import { Icons, type Icon } from '@/components/icons';
import { buttonVariants } from '@/components/ui/button';
import { cn } from '@/lib/utils';

export interface ComingSoonPageProps {
  title: string;
  description: string;
  icon: Icon;
  highlights: string[];
}

export default function ComingSoonPage({
  title,
  description,
  icon: ModuleIcon,
  highlights
}: ComingSoonPageProps) {
  return (
    <PageContainer
      pageTitle={title}
      pageDescription={description}
      pageHeaderAction={
        <div className='flex flex-wrap items-center justify-end gap-2'>
          <span className='bg-muted/70 text-foreground inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium'>
            <span aria-hidden='true' className='size-1.5 rounded-full bg-amber-500' />
            <span>待开发 · 敬请期待</span>
          </span>
          <Link href='/dashboard/ecom/research' className={buttonVariants({ size: 'sm' })}>
            <Icons.product aria-hidden='true' className='size-3.5' />
            前往选品研究
          </Link>
        </div>
      }
    >
      <div className='min-w-0 max-w-full space-y-4'>
        <section className='bg-card text-card-foreground flex min-h-[420px] flex-col items-center justify-center rounded-xl border border-dashed px-6 py-12 text-center shadow-xs'>
          <div className='bg-muted text-foreground mb-4 flex size-12 items-center justify-center rounded-xl border'>
            <ModuleIcon aria-hidden='true' className='size-6' />
          </div>

          <span className='mb-3 inline-flex items-center gap-1.5 rounded-md bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-700 ring-1 ring-amber-600/15 ring-inset dark:bg-amber-500/10 dark:text-amber-300'>
            <Icons.clock aria-hidden='true' className='size-3.5' />
            <span>功能建设中</span>
          </span>

          <h3 className='text-lg font-semibold tracking-tight'>待开发，敬请期待</h3>
          <p className='text-muted-foreground mt-2 max-w-md text-sm leading-relaxed'>
            「{title}」模块正在按新版工作台体验规划与升级中，当前请先使用已上线的选品研究功能。
          </p>

          {highlights.length > 0 && (
            <ul className='mt-6 flex max-w-xl flex-wrap items-center justify-center gap-2'>
              {highlights.map((item) => (
                <li
                  key={item}
                  className='bg-muted/60 text-muted-foreground rounded-lg border px-3 py-1.5 text-xs font-medium'
                >
                  {item}
                </li>
              ))}
            </ul>
          )}

          <div className='mt-8 flex flex-wrap items-center justify-center gap-2'>
            <Link href='/dashboard/ecom/research' className={buttonVariants({ size: 'sm' })}>
              前往选品研究
              <Icons.ecomArrowRight aria-hidden='true' className='size-3.5' />
            </Link>
            <Link
              href='/dashboard/users'
              className={cn(buttonVariants({ size: 'sm', variant: 'outline' }))}
            >
              团队管理
            </Link>
          </div>
        </section>
      </div>
    </PageContainer>
  );
}
