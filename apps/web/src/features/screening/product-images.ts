const AMAZON_IMAGE_HOSTS = new Set([
  'm.media-amazon.com',
  'images-na.ssl-images-amazon.com',
  'images-eu.ssl-images-amazon.com',
  'images-fe.ssl-images-amazon.com'
]);

// Only rewrite Amazon product assets. Keep signed paths and unknown formats intact.
export function productImages(url: string, size: number) {
  const fallback = { thumbnail: url, original: url };
  try {
    const u = new URL(url);
    if (!AMAZON_IMAGE_HOSTS.has(u.hostname) || u.search || u.port || u.username || u.password)
      return fallback;
    const m =
      /^(\/images\/I\/[a-zA-Z0-9+%_-]+)(?:\._([A-Z0-9_,.-]+)_)?(\.(?:jpg|jpeg|png|webp))$/i.exec(
        u.pathname
      );
    if (!m) return fallback;
    const [, base, modifier, ext] = m;
    const px = Math.min(300, Math.max(120, Math.ceil(size * 2)));
    const current = modifier?.match(/(?:^|_)(?:SL|SX|SY|US|UX|UY|SS|SR)(\d+)/i);
    if (modifier && !current) return fallback;
    const original = u.origin + base + ext;
    const thumbnail =
      current && Number(current[1]) <= px ? url : u.origin + base + '._AC_SL' + px + '_' + ext;
    return { original, thumbnail };
  } catch {
    return fallback;
  }
}
