import { Icons } from '@/components/icons';
import ComingSoonPage from './ComingSoonPage';

export default function CompetitorMonitorPage() {
  return (
    <ComingSoonPage
      title='竞品监控'
      description='持续追踪目标 ASIN 的价格、畅销排名与评论变化，及时发现异常波动。'
      icon={Icons.ecomEye}
      highlights={['价格与 BSR 趋势追踪', '评论与评分异动提醒', '多竞品对比看板']}
    />
  );
}
