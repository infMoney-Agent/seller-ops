// Pass through product data only, never a response envelope, account state,
// request headers, contact details or credentials.
export function productData(value: Record<string, unknown>): Record<string, unknown> {
  return JSON.parse(JSON.stringify(value, (key, field) => {
    if (/token|password|cookie|authorization|session|secret|csrf|api[_-]?key|email|phone|address|^(__proto__|constructor|prototype|liked|user|userId|account|accountId|login|permissions?)$/i.test(key)) return undefined;
    if (typeof field === 'string' && /[?&](token|signature|access_token|key|x-amz-signature)=/i.test(field)) return undefined;
    return field;
  }));
}
