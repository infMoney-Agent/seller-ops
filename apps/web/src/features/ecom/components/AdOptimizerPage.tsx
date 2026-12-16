import { Icons } from '@/components/icons';
import ComingSoonPage from './ComingSoonPage';

export default function AdOptimizerPage() {
  return (
    <ComingSoonPage
      title='广告优化'
      description='分析亚马逊按点击付费广告活动表现，提供关键词出价与投放优化建议。'
      icon={Icons.ecomMegaphone}
      highlights={['广告活动 ROI 与 ACOS 诊断', '关键词出价与否词建议', '投放策略自动巡检']}
    />
  );
}
