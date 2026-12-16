import { Icons } from '@/components/icons';
import ComingSoonPage from './ComingSoonPage';

export default function ListingGeneratorPage() {
  return (
    <ComingSoonPage
      title='商品页面生成'
      description='结合选品研究与竞品卖点，一键生成多语言亚马逊商品页面文案。'
      icon={Icons.ecomFileText}
      highlights={['多语言 Listing 文案生成', '五点描述与关键词布局', '历史版本对比与导出']}
    />
  );
}
