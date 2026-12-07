import ScreeningPage from '@/features/screening/components/ScreeningPage';

export default async function Page({
  searchParams
}: {
  searchParams: Promise<{ tab?: string | string[]; ext_push?: string | string[] }>;
}) {
  const { tab, ext_push: pushId } = await searchParams;
  const openResearch = tab === 'research' || (typeof pushId === 'string' && pushId.length > 0);
  return <ScreeningPage initialTab={openResearch ? 6 : 0} />;
}
