import {
  DEFAULT_ALLOWED_ORIGINS,
  normalizePushOrigin,
  loadSettings,
  saveSettings,
  syncDynamicContentScripts
} from '../storage/settings.js';

const form = document.getElementById('add-form') as HTMLFormElement;
const input = document.getElementById('origin-input') as HTMLInputElement;
const listEl = document.getElementById('origin-list')!;
const msgEl = document.getElementById('status-msg')!;

function setMsg(text: string, tone: '' | 'ok' | 'err' = '') {
  msgEl.textContent = text;
  msgEl.className = `msg ${tone}`.trim();
}

async function render() {
  const settings = await loadSettings();
  listEl.replaceChildren();

  for (const origin of settings.allowedOrigins) {
    const li = document.createElement('li');
    const left = document.createElement('div');
    const code = document.createElement('code');
    code.textContent = origin;
    left.appendChild(code);

    if (origin === settings.primaryAppOrigin) {
      const tag = document.createElement('span');
      tag.className = 'tag';
      tag.textContent = '（默认推送目标）';
      left.appendChild(tag);
    }

    const actions = document.createElement('div');
    actions.style.display = 'flex';
    actions.style.gap = '6px';

    if (origin !== settings.primaryAppOrigin) {
      const setPrimaryBtn = document.createElement('button');
      setPrimaryBtn.type = 'button';
      setPrimaryBtn.textContent = '设为默认';
      setPrimaryBtn.onclick = async () => {
        await saveSettings({ ...settings, primaryAppOrigin: origin });
        setMsg(`已将 ${origin} 设为默认推送目标`, 'ok');
        await render();
      };
      actions.appendChild(setPrimaryBtn);
    }

    if (!DEFAULT_ALLOWED_ORIGINS.includes(origin)) {
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'danger';
      delBtn.textContent = '移除';
      delBtn.onclick = async () => {
        const remaining = settings.allowedOrigins.filter((o) => o !== origin);
        const saved = await saveSettings({
          allowedOrigins: remaining,
          primaryAppOrigin:
            settings.primaryAppOrigin === origin ? remaining[0] : settings.primaryAppOrigin
        });
        await syncDynamicContentScripts(saved.allowedOrigins);
        setMsg(`已移除 ${origin}`, 'ok');
        await render();
      };
      actions.appendChild(delBtn);
    }

    li.appendChild(left);
    li.appendChild(actions);
    listEl.appendChild(li);
  }
}

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const origin = normalizePushOrigin(input.value);
  if (!origin) {
    setMsg('请输入非本地的 http:// 或 https:// 站点地址；正式服务器默认已配置', 'err');
    return;
  }

  try {
    const granted = await chrome.permissions.request({
      origins: [`${origin}/*`]
    });
    if (!granted) {
      setMsg('未获得浏览器站点授权，无法注入桥接脚本', 'err');
      return;
    }

    const current = await loadSettings();
    const saved = await saveSettings({
      allowedOrigins: [...current.allowedOrigins, origin],
      primaryAppOrigin: origin
    });
    await syncDynamicContentScripts(saved.allowedOrigins);
    input.value = '';
    setMsg(`已授权并保存 ${origin}（刷新对应 Seller Ops 标签页即可生效）`, 'ok');
    await render();
  } catch (err) {
    setMsg(err instanceof Error ? err.message : '保存失败', 'err');
  }
});

const trafficTab = document.querySelector<HTMLInputElement>('#traffic-tab')!;
const trendLog = document.querySelector<HTMLElement>('#trend-log')!;
async function renderDiagnostics() {
  const saved = await chrome.storage.local.get(['allowTrafficTab', 'trendLog']);
  trafficTab.checked = saved.allowTrafficTab === true;
  trendLog.textContent = saved.trendLog?.join('\n\n') || '暂无记录';
}
trafficTab.onchange = () => void chrome.storage.local.set({ allowTrafficTab: trafficTab.checked });
document.querySelector('#clear-log')!.addEventListener('click', () => void chrome.storage.local.remove('trendLog'));
chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && (changes.trendLog || changes.allowTrafficTab)) void renderDiagnostics();
});
void renderDiagnostics();
void render();
