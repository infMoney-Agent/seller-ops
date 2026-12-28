type Sales = {
  monthly_sales: number | null;
  sales_scope: string | null;
  sales_quantity_kind?: string;
  display_child_sales?: number | null;
};
export function childSalesValue(value: Sales): number | null {
  if (value.sales_quantity_kind === 'single_variant_estimate') return null;
  if (value.display_child_sales !== undefined) return value.display_child_sales;
  return value.sales_scope === 'child' ? value.monthly_sales : null;
}
export function childSales(value: Sales): string {
  if (value.sales_quantity_kind === 'single_variant_estimate' && value.monthly_sales != null) {
    return `${value.monthly_sales.toLocaleString('zh-CN')}（单变体估算）`;
  }
  const sales = childSalesValue(value);
  if (sales == null) return '—';
  return (
    sales.toLocaleString('zh-CN') +
    (value.sales_scope === 'child' &&
    value.monthly_sales != null &&
    value.sales_quantity_kind === 'lower_bound'
      ? '+'
      : '')
  );
}
