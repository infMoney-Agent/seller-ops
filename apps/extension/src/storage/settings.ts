import { normalizeOrigin } from '../protocol/validators.js';

export const DEFAULT_ALLOWED_ORIGINS = [
  'http://localhost:3000',
  'http://127.0.0.1:3000'
];

export interface ExtensionSettings {
  allowedOrigins: string[];
  primaryAppOrigin: string;
}

const SETTINGS_KEY = 'sellerops_extension_settings_v1';

export async function loadSettings(): Promise<ExtensionSettings> {
  const stored = await chrome.storage.sync.get(SETTINGS_KEY);
  const raw = stored?.[SETTINGS_KEY] as Partial<ExtensionSettings> | undefined;
  const merged = new Set<string>(DEFAULT_ALLOWED_ORIGINS);
  if (Array.isArray(raw?.allowedOrigins)) {
    for (const item of raw.allowedOrigins) {
      const normalized = normalizeOrigin(item);
      if (normalized) merged.add(normalized);
    }
  }
  const allowedOrigins = Array.from(merged);
  const primary =
    (raw?.primaryAppOrigin && normalizeOrigin(raw.primaryAppOrigin)) ||
    allowedOrigins.find((o) => !o.includes('localhost') && !o.includes('127.0.0.1')) ||
    DEFAULT_ALLOWED_ORIGINS[0];

  return {
    allowedOrigins,
    primaryAppOrigin: primary
  };
}

export async function saveSettings(next: ExtensionSettings): Promise<ExtensionSettings> {
  const merged = new Set<string>(DEFAULT_ALLOWED_ORIGINS);
  for (const item of next.allowedOrigins) {
    const normalized = normalizeOrigin(item);
    if (normalized) merged.add(normalized);
  }
  const allowedOrigins = Array.from(merged);
  const primary = normalizeOrigin(next.primaryAppOrigin) || allowedOrigins[0];
  const sanitized: ExtensionSettings = {
    allowedOrigins,
    primaryAppOrigin: primary
  };
  await chrome.storage.sync.set({ [SETTINGS_KEY]: sanitized });
  return sanitized;
}

export async function syncDynamicContentScripts(allowedOrigins: string[]): Promise<void> {
  const customOrigins = allowedOrigins.filter((o) => !DEFAULT_ALLOWED_ORIGINS.includes(o));
  const scriptId = 'sellerops-custom-origins-bridge';
  try {
    await chrome.scripting.unregisterContentScripts({ ids: [scriptId] });
  } catch {
    // Ignore when not registered yet.
  }
  if (customOrigins.length === 0) return;

  const grantedMatches: string[] = [];
  for (const origin of customOrigins) {
    const matchPattern = `${origin}/*`;
    const hasPerm = await chrome.permissions.contains({ origins: [matchPattern] });
    if (hasPerm) {
      grantedMatches.push(matchPattern);
    }
  }
  if (grantedMatches.length === 0) return;

  await chrome.scripting.registerContentScripts([
    {
      id: scriptId,
      matches: grantedMatches,
      js: ['content/sellerops-bridge.js'],
      runAt: 'document_start'
    }
  ]);
}
