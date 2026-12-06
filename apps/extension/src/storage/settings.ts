import { normalizeOrigin } from '../protocol/validators.js';

export const DEFAULT_APP_ORIGIN = 'http://159.75.9.75';
export const DEFAULT_ALLOWED_ORIGINS = [DEFAULT_APP_ORIGIN];
const DEFAULTS_VERSION = 2;

export interface ExtensionSettings {
  allowedOrigins: string[];
  primaryAppOrigin: string;
  defaultsVersion?: number;
}

const SETTINGS_KEY = 'sellerops_extension_settings_v1';

export function normalizePushOrigin(raw: string): string | null {
  const origin = normalizeOrigin(raw);
  if (!origin) return null;
  const hostname = new URL(origin).hostname.replace(/^\[|\]$/g, '');
  if (hostname === 'localhost' || hostname.endsWith('.localhost') ||
      /^127\./.test(hostname) || hostname === '::1' || hostname === '0.0.0.0') return null;
  return origin;
}

export function sanitizeSettings(raw?: Partial<ExtensionSettings>, migrate = false): ExtensionSettings {
  const allowed = new Set(DEFAULT_ALLOWED_ORIGINS);
  for (const candidate of Array.isArray(raw?.allowedOrigins) ? raw.allowedOrigins : []) {
    if (typeof candidate !== 'string') continue;
    const origin = normalizePushOrigin(candidate);
    if (origin) allowed.add(origin);
  }
  const requested = typeof raw?.primaryAppOrigin === 'string' ? normalizePushOrigin(raw.primaryAppOrigin) : null;
  return {
    allowedOrigins: Array.from(allowed),
    primaryAppOrigin: !migrate && requested && allowed.has(requested) ? requested : DEFAULT_APP_ORIGIN,
    defaultsVersion: DEFAULTS_VERSION
  };
}

export async function loadSettings(): Promise<ExtensionSettings> {
  const stored = await chrome.storage.sync.get(SETTINGS_KEY);
  const raw = stored?.[SETTINGS_KEY] as Partial<ExtensionSettings> | undefined;
  const migrate = raw?.defaultsVersion !== DEFAULTS_VERSION;
  const settings = sanitizeSettings(raw, migrate);
  if (migrate) await chrome.storage.sync.set({ [SETTINGS_KEY]: settings });
  return settings;
}

export async function saveSettings(next: ExtensionSettings): Promise<ExtensionSettings> {
  const settings = sanitizeSettings(next);
  await chrome.storage.sync.set({ [SETTINGS_KEY]: settings });
  return settings;
}

export async function syncDynamicContentScripts(allowedOrigins: string[]): Promise<void> {
  const customOrigins = allowedOrigins.filter(o => normalizePushOrigin(o) && !DEFAULT_ALLOWED_ORIGINS.includes(o));
  const scriptId = 'sellerops-custom-origins-bridge';
  try {
    await chrome.scripting.unregisterContentScripts({ ids: [scriptId] });
  } catch {
    // No previous dynamic script on a fresh installation.
  }
  const grantedMatches: string[] = [];
  for (const origin of customOrigins) {
    const matchPattern = `${origin}/*`;
    if (await chrome.permissions.contains({ origins: [matchPattern] })) grantedMatches.push(matchPattern);
  }
  if (!grantedMatches.length) return;
  await chrome.scripting.registerContentScripts([{
    id: scriptId,
    matches: grantedMatches,
    js: ['content/sellerops-bridge.js'],
    runAt: 'document_start'
  }]);
}
