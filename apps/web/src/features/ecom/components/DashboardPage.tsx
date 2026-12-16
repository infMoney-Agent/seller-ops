import Link from 'next/link';
import PageContainer from '@/components/layout/page-container';
import { Icons, type Icon } from '@/components/icons';
import { buttonVariants } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type ModuleCard = {
  href: string;
  icon: Icon;
  title: string;
  description: string;
  tag: string;
  status: 'ready' | 'coming_soon';
};

const moduleCards: ModuleCard[] = [
  {
    href: '/dashboard/ecom/research',
    icon: Icons.product,
    title: '选品研究',
    description: '导入多月商品数据、自动规则初筛、人工复核、利润测算与竞品深度调研（含评论分析）。',
    tag: '选品与调研一体化',
    status: 'ready'
  },
  {
    href: '/dashboard/ecom/listing',
    icon: Icons.ecomFileText,
    title: '商品页面生成',
    description: '结合选品研究与竞品卖点，一键生成多语言亚马逊商品页面文案与五点描述。',
    tag: '支持 6 种语言',
    status: 'coming_soon'
  },
  {
    href: '/dashboard/ecom/monitor',
    icon: Icons.ecomEye,
    title: '竞品监控',
    description: '持续追踪目标 ASIN 的价格、畅销排名和评论变化，及时发现异常波动。',
    tag: '自动追踪提醒',
    status: 'coming_soon'
  },
  {
    href: '/dashboard/ecom/ads',
    icon: Icons.ecomMegaphone,
    title: '广告优化',
    description: '分析亚马逊按点击付费广告活动表现，提供关键词出价与投放优化建议。',
    tag: '广告投放分析',
    status: 'coming_soon'
  }
];

const workflowSteps = [
  { label: '选品研究', status: 'ready' as const },
  { label: '商品页面生成', status: 'coming_soon' as const },
  { label: '竞品监控', status: 'coming_soon' as const },
  { label: '广告优化', status: 'coming_soon' as const }
];

export default function DashboardPage() {
  return (
    <PageContainer
      pageTitle='运营总览'
      pageDescription='统一管理亚马逊选品研究与电商运营工作流，快速进入各业务模块。'
      pageHeaderAction={
        <div className='flex flex-wrap items-center justify-end gap-2'>
          <span className='bg-muted/70 text-foreground hidden items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium sm:inline-flex'>
            <span aria-hidden='true' className='size-1.5 rounded-full bg-emerald-500' />
            <span>选品研究已上线 · 其余模块建设中</span>
          </span>
          <Link href='/dashboard/ecom/research' className={buttonVariants({ size: 'sm' })}>
            <Icons.product aria-hidden='true' className='size-3.5' />
            前往选品研究
          </Link>
        </div>
      }
    >
      <div className='min-w-0 max-w-full space-y-5'>
        {/* Recommended workflow */}
        <section className='bg-card text-card-foreground rounded-xl border p-4 shadow-xs'>
          <div className='flex flex-wrap items-center gap-3'>
            <div className='flex items-center gap-2'>
              <span className='bg-muted text-foreground flex size-7 items-center justify-center rounded-lg border'>
                <Icons.ecomTrendingUp aria-hidden='true' className='size-4' />
              </span>
              <h3 className='text-sm font-semibold'>推荐运营流程</h3>
            </div>
            <ol className='flex flex-wrap items-center gap-2 text-xs'>
              {workflowSteps.map((step, index) => (
                <li key={step.label} className='flex items-center gap-2'>
                  <span
                    className={cn(
                      'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium ring-1 ring-inset',
                      step.status === 'ready'
                        ? 'bg-emerald-50 text-emerald-700 ring-emerald-600/15 dark:bg-emerald-500/10 dark:text-emerald-300'
                        : 'bg-muted/70 text-muted-foreground ring-border'
                    )}
                  >
                    <span>
                      {index + 1}. {step.label}
                    </span>
                    <span className='opacity-75'>
                      {step.status === 'ready' ? '已上线' : '待开发'}
                    </span>
                  </span>
                  {index < workflowSteps.length - 1 && (
                    <Icons.chevronRight
                      aria-hidden='true'
                      className='text-muted-foreground size-3.5 shrink-0'
                    />
                  )}
                </li>
              ))}
            </ol>
          </div>
        </section>

        {/* Core modules */}
        <section className='space-y-3'>
          <div className='flex items-center justify-between gap-2'>
            <h3 className='text-sm font-semibold'>业务模块</h3>
            <span className='text-muted-foreground text-xs'>共 4 个模块 · 已上线 1 个</span>
          </div>

          <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
            {moduleCards.map(({ href, icon: Icon, title, description, tag, status }) => {
              const isReady = status === 'ready';
              const headingId = `module-${href.split('/').pop() || 'overview'}`;
              return (
                <Link
                  key={href}
                  href={href}
                  aria-labelledby={headingId}
                  className={cn(
                    'group bg-card text-card-foreground hover:border-primary/40 flex flex-col justify-between rounded-xl border p-5 shadow-xs transition-colors',
                    isReady ? 'border-primary/30' : 'border-dashed'
                  )}
                >
                  <div>
                    <div className='mb-4 flex items-start justify-between gap-3'>
                      <div
                        className={cn(
                          'flex size-10 items-center justify-center rounded-lg border',
                          isReady
                            ? 'bg-primary/10 text-primary border-primary/20'
                            : 'bg-muted text-muted-foreground'
                        )}
                      >
                        <Icon aria-hidden='true' className='size-5' />
                      </div>
                      <span
                        className={cn(
                          'inline-flex items-center gap-1.5 rounded-md px-2 py-0.5 text-xs font-medium ring-1 ring-inset',
                          isReady
                            ? 'bg-emerald-50 text-emerald-700 ring-emerald-600/15 dark:bg-emerald-500/10 dark:text-emerald-300'
                            : 'bg-amber-50 text-amber-700 ring-amber-600/15 dark:bg-amber-500/10 dark:text-amber-300'
                        )}
                      >
                        {isReady ? (
                          <Icons.check aria-hidden='true' className='size-3' />
                        ) : (
                          <Icons.clock aria-hidden='true' className='size-3' />
                        )}
                        <span>{isReady ? '已上线' : '待开发'}</span>
                      </span>
                    </div>

                    <h4 id={headingId} className='text-base font-semibold tracking-tight'>
                      {title}
                    </h4>
                    <p className='text-muted-foreground mt-1.5 text-sm leading-relaxed'>
                      {description}
                    </p>
                  </div>

                  <div className='mt-5 flex items-center justify-between gap-2 border-t pt-3'>
                    <span className='bg-muted text-muted-foreground rounded-md px-2 py-0.5 text-xs font-medium'>
                      {tag}
                    </span>
                    <span className='text-foreground group-hover:text-primary inline-flex items-center gap-1 text-xs font-medium transition-colors'>
                      <span>{isReady ? '进入使用' : '查看规划'}</span>
                      <Icons.ecomArrowRight
                        aria-hidden='true'
                        className='size-3.5 transition-transform group-hover:translate-x-0.5'
                      />
                    </span>
                  </div>
                </Link>
              );
            })}
          </div>
        </section>

        {/* Quick entries */}
        <section className='bg-card text-card-foreground flex flex-wrap items-center justify-between gap-4 rounded-xl border p-4 shadow-xs'>
          <div>
            <h3 className='text-sm font-semibold'>常用快捷入口</h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              快速跳转到已上线的选品初筛、竞品深度调研或团队成员管理。
            </p>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Link
              href='/dashboard/ecom/research'
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              商品初筛列表
            </Link>
            <Link
              href='/dashboard/ecom/research?tab=research'
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              竞品深度调研
            </Link>
            <Link
              href='/dashboard/users'
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              团队管理
            </Link>
          </div>
        </section>
      </div>
    </PageContainer>
  );
}
