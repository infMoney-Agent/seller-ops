// A visible entry on review pages avoids needing to keep the toolbar popup open.
if (!document.getElementById('sellerops-review-launcher')) {
  const button = document.createElement('button');
  button.id = 'sellerops-review-launcher'; button.type = 'button';
  button.textContent = 'Seller Ops 评论采集';
  button.style.cssText = 'position:fixed;bottom:20px;right:20px;z-index:2147483646;background:#2563eb;color:white;padding:12px 18px;border:1px solid white;border-radius:8px;cursor:pointer;font:14px system-ui';
  button.onclick = async () => {
    button.disabled = true;
    try {
      const asin = location.pathname.match(/\/product-reviews\/([A-Z0-9]{10})(?:\/|$)/i)?.[1]?.toUpperCase();
      if (!asin) throw new Error('无法识别 ASIN');
      const result = await chrome.runtime.sendMessage({type:'SELLEROPS_OPEN_AMAZON_REVIEWS',asin});
      if (!result?.ok) throw new Error(result?.error?.message || '打开采集预览失败');
    } catch (error) { button.textContent = error instanceof Error ? error.message : '打开失败，请重试'; }
    finally { button.disabled = false; }
  };
  document.documentElement.append(button);
}
