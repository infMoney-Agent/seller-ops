import {
  EXTENSION_BRIDGE_SOURCE_EXT,
  EXTENSION_BRIDGE_SOURCE_WEB,
  EXTENSION_PROTOCOL_VERSION,
  type BridgePushEnvelope,
  type BridgeRequestEnvelope,
  type BridgeResponseEnvelope,
  type ExtensionResponse,
  type PendingPushItem
} from '../protocol/messages.js';
import { initExtensionUiSlots } from './sellerops-slots.js';

initExtensionUiSlots();

function isValidBridgeRequest(data: unknown): data is BridgeRequestEnvelope {
  if (!data || typeof data !== 'object') return false;
  const msg = data as Partial<BridgeRequestEnvelope>;
  return (
    msg.source === EXTENSION_BRIDGE_SOURCE_WEB &&
    msg.protocolVersion === EXTENSION_PROTOCOL_VERSION &&
    typeof msg.requestId === 'string' &&
    msg.requestId.length > 0 &&
    Boolean(msg.request && typeof msg.request === 'object')
  );
}

window.addEventListener('message', (event: MessageEvent) => {
  if (event.source !== window) return;
  if (event.origin !== window.location.origin) return;
  if (!isValidBridgeRequest(event.data)) return;

  const { requestId, request } = event.data;

  chrome.runtime.sendMessage(
    {
      type: 'SELLEROPS_BRIDGE_REQUEST',
      request
    },
    (response: ExtensionResponse | undefined) => {
      const lastError = chrome.runtime.lastError;
      const finalResponse: ExtensionResponse = lastError
        ? {
            ok: false,
            error: {
              code: 'INTERNAL_ERROR',
              message: lastError.message || '扩展后台未响应，请刷新页面后重试'
            }
          }
        : response || {
            ok: false,
            error: {
              code: 'INTERNAL_ERROR',
              message: '扩展返回为空'
            }
          };

      const envelope: BridgeResponseEnvelope = {
        source: EXTENSION_BRIDGE_SOURCE_EXT,
        protocolVersion: EXTENSION_PROTOCOL_VERSION,
        requestId,
        response: finalResponse
      };
      window.postMessage(envelope, window.location.origin);
    }
  );
});

chrome.runtime.onMessage.addListener((message) => {
  if (message?.type === 'SELLEROPS_PENDING_PUSH_READY' && message.payload) {
    const envelope: BridgePushEnvelope = {
      source: EXTENSION_BRIDGE_SOURCE_EXT,
      protocolVersion: EXTENSION_PROTOCOL_VERSION,
      event: 'PENDING_PUSH_READY',
      payload: message.payload as PendingPushItem
    };
    window.postMessage(envelope, window.location.origin);
  }
});
