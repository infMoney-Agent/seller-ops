import { createElement } from 'react';
import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import DashboardPage from '@/features/ecom/components/DashboardPage';
import ListingGeneratorPage from '@/features/ecom/components/ListingGeneratorPage';
import CompetitorMonitorPage from '@/features/ecom/components/CompetitorMonitorPage';
import AdOptimizerPage from '@/features/ecom/components/AdOptimizerPage';

const modules = new Map([
  ['', { title: '运营总览', component: DashboardPage }],
  ['listing', { title: '商品页面生成', component: ListingGeneratorPage }],
  ['monitor', { title: '竞品监控', component: CompetitorMonitorPage }],
  ['ads', { title: '广告优化', component: AdOptimizerPage }]
]);

export async function generateMetadata({
  params
}: {
  params: Promise<{ module?: string[] }>;
}): Promise<Metadata> {
  const { module = [] } = await params;
  const entry = modules.get(module.join('/'));
  if (!entry) return {};
  return { title: `${entry.title} - 电商运营工作台` };
}

export default async function EcommercePage({
  params
}: {
  params: Promise<{ module?: string[] }>;
}) {
  const { module = [] } = await params;
  const entry = modules.get(module.join('/'));
  if (!entry) notFound();

  return <div className='w-full min-w-0 max-w-full'>{createElement(entry.component)}</div>;
}
