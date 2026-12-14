import {
  CloseUPnPPort,
  DownloadPlayitAgent,
  GetNetworkInfo,
  GetTunnelStatus,
  OpenExternalURL,
  OpenUPnPPort,
  StartPlayitTunnel,
  StopPlayitTunnel,
  TestDiscordWebhook,
  UpdateServerConfig,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, copyToClipboard, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

export interface NetworkTabHandle {
  updateTunnel: (ts: model.TunnelStatus) => void;
}

export async function mountNetworkAutoTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  onUpdated: (updated: model.ServerInstance) => void,
): Promise<NetworkTabHandle> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('network.loading')));

  let netInfo: model.NetworkInfo;
  let tunnel: model.TunnelStatus;
  try {
    [netInfo, tunnel] = await Promise.all([GetNetworkInfo(inst.id), GetTunnelStatus()]);
  } catch (err) {
    showToast(errorMessage(err), 'error');
    return { updateTunnel: () => {} };
  }

  clearChildren(container);

  const makeCopyRow = (title: string, subtitle: string, value: string, badgeText: string, badgeCls: string) => {
    const copyBtn = el('button', { className: 'addr-chip', disabled: !value }, icon('copy', 12), value || t('network.unavailable'));
    copyBtn.addEventListener('click', async () => {
      if (!value) return;
      await copyToClipboard(value);
      showToast(t('common.copied', { value }), 'success', 2000);
    });
    return el(
      'div',
      { className: 'list-row' },
      el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, title), el('span', { className: 'list-sub' }, subtitle)),
      el('div', { className: 'list-actions' }, el('span', { className: `badge ${badgeCls}` }, badgeText), copyBtn),
    );
  };

  const upnpWrap = el('div', { className: 'list-row' });
  const renderUPnP = () => {
    clearChildren(upnpWrap);
    const btn = netInfo.upnpActive
      ? el('button', { className: 'btn btn-sm btn-danger-outline' }, t('network.upnpCloseBtn'))
      : el('button', { className: 'btn btn-sm' }, t('network.upnpOpenBtn'));

    btn.addEventListener('click', async () => {
      btn.disabled = true;
      try {
        if (netInfo.upnpActive) {
          await CloseUPnPPort(inst.id);
          showToast(t('network.upnpClosedToast'), 'info');
        } else {
          const ext = await OpenUPnPPort(inst.id);
          showToast(t('network.upnpOpenedToast', { addr: ext }), 'success', 4500);
        }
        netInfo = await GetNetworkInfo(inst.id);
      } catch (err) {
        showToast(errorMessage(err), 'error', 5500);
      }
      renderUPnP();
    });

    upnpWrap.append(
      el(
        'div',
        { className: 'list-main' },
        el('span', { className: 'list-title' }, t('network.upnpTitle')),
        el('span', { className: 'list-sub' }, netInfo.upnpActive ? t('network.upnpActiveSub', { addr: netInfo.upnpExternal }) : t('network.upnpInactiveSub')),
      ),
      el('div', { className: 'list-actions' }, btn),
    );
  };
  renderUPnP();

  const lanCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('globe', 14), t('network.lanCardTitle'))),
    el(
      'div',
      { className: 'list-box' },
      makeCopyRow(t('network.thisPcTitle'), t('network.thisPcSub'), netInfo.localAddress, netInfo.portAvailable ? t('network.portFree') : t('network.portBusy'), netInfo.portAvailable ? 'badge-ok' : 'badge-warn'),
      makeCopyRow(t('network.lanTitle'), t('network.lanSub'), netInfo.lanAddress, netInfo.lanIp ? t('network.lanReady') : t('network.noLan'), netInfo.lanIp ? 'badge-ok' : 'badge-neutral'),
      upnpWrap,
    ),
  );

  const tunnelBody = el('div', { style: 'display:flex;flex-direction:column;gap:10px;' });
  const renderTunnel = (ts: model.TunnelStatus) => {
    tunnel = ts;
    clearChildren(tunnelBody);

    const statusBadge = el(
      'span',
      { className: `badge ${ts.running ? 'badge-ok' : ts.installed ? 'badge-neutral' : 'badge-warn'}` },
      ts.running ? t('network.tunnelActive') : ts.installed ? t('network.tunnelInstalled') : t('network.tunnelNotInstalled'),
    );

    const actions = el('div', { className: 'input-row' });
    if (!ts.installed) {
      const dlBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('download', 13), t('network.tunnelDownloadBtn')) as HTMLButtonElement;
      dlBtn.addEventListener('click', async () => {
        dlBtn.disabled = true;
        dlBtn.textContent = t('network.tunnelDownloading');
        try {
          await DownloadPlayitAgent();
          showToast(t('network.tunnelDownloadedToast'), 'success');
          renderTunnel(await GetTunnelStatus());
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          dlBtn.disabled = false;
          dlBtn.textContent = t('network.tunnelDownloadBtn');
        }
      });
      actions.appendChild(dlBtn);
    } else if (!ts.running) {
      const startBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('play', 13), t('network.tunnelStartBtn'));
      startBtn.addEventListener('click', async () => {
        try {
          await StartPlayitTunnel();
          showToast(t('network.tunnelStartedToast'), 'info');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        }
      });
      actions.appendChild(startBtn);
    } else {
      const stopBtn = el('button', { className: 'btn btn-danger btn-sm' }, icon('stop', 12), t('network.tunnelStopBtn'));
      stopBtn.addEventListener('click', async () => {
        await StopPlayitTunnel();
        showToast(t('network.tunnelStoppedToast'), 'info');
      });
      actions.appendChild(stopBtn);
    }

    tunnelBody.appendChild(
      el(
        'div',
        { className: 'card-header' },
        el('div', { className: 'input-row' }, statusBadge, el('span', { className: 'field-hint' }, ts.statusMessage || t('network.tunnelDefaultMsg'))),
        actions,
      ),
    );

    if (ts.claimUrl) {
      const claimBtn = el('button', { className: 'btn btn-primary btn-sm' }, t('network.tunnelClaimBtn'));
      claimBtn.addEventListener('click', () => OpenExternalURL(ts.claimUrl));
      tunnelBody.appendChild(
        el('div', { className: 'alert alert-warn' }, el('span', {}, t('network.tunnelClaimInfo')), claimBtn),
      );
    }

    if (ts.publicAddress) {
      const copyPub = el('button', { className: 'addr-chip' }, icon('copy', 12), ts.publicAddress);
      copyPub.addEventListener('click', async () => {
        await copyToClipboard(ts.publicAddress);
        showToast(t('network.tunnelPublicCopied', { addr: ts.publicAddress }), 'success');
      });
      tunnelBody.appendChild(
        el('div', { className: 'alert alert-ok' }, el('span', {}, t('network.tunnelPublicLabel')), copyPub),
      );
    }
  };
  renderTunnel(tunnel);

  const tunnelCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('sparkles', 14), t('network.tunnelCardTitle'))),
    tunnelBody,
  );

  const auto = inst.automation || new model.AutomationConfig();

  const autoRestartChk = el('input', { type: 'checkbox', checked: Boolean(auto.autoRestart) }) as HTMLInputElement;
  const intervalSelect = el('select', { className: 'select' }) as HTMLSelectElement;
  const intervals = [
    { val: 0, label: t('network.intervalOff') },
    { val: 30, label: t('network.interval30m') },
    { val: 60, label: t('network.interval1h') },
    { val: 120, label: t('network.interval2h') },
    { val: 360, label: t('network.interval6h') },
    { val: 720, label: t('network.interval12h') },
  ];
  for (const iv of intervals) {
    intervalSelect.appendChild(
      el('option', { value: String(iv.val), selected: (auto.backupIntervalMinutes || 0) === iv.val }, iv.label),
    );
  }

  const retentionInput = el('input', {
    type: 'number',
    className: 'input',
    min: '0',
    max: '50',
    value: String(auto.backupRetentionCount ?? 5),
  }) as HTMLInputElement;

  const webhookInput = el('input', {
    type: 'password',
    className: 'input',
    autocomplete: 'off',
    value: auto.discordWebhookUrl || '',
    placeholder: 'https://discord.com/api/webhooks/...',
  }) as HTMLInputElement;

  const toggleWebhookVisBtn = el('button', {
    type: 'button',
    className: 'btn btn-sm',
    title: 'Mostrar / ocultar URL',
  }, '👁');
  toggleWebhookVisBtn.addEventListener('click', () => {
    webhookInput.type = webhookInput.type === 'password' ? 'text' : 'password';
  });

  const notifyStartChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyStartStop) }) as HTMLInputElement;
  const notifyCrashChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyCrash) }) as HTMLInputElement;
  const notifyBakChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyBackup) }) as HTMLInputElement;

  const testWebhookBtn = el('button', { className: 'btn btn-sm' }, icon('bell', 13), t('network.testWebhookBtn'));
  testWebhookBtn.addEventListener('click', async () => {
    testWebhookBtn.disabled = true;
    try {
      await TestDiscordWebhook(webhookInput.value, inst.name);
      showToast(t('network.testWebhookToast'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    } finally {
      testWebhookBtn.disabled = false;
    }
  });

  const saveAutoBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('network.saveAutoBtn'));
  saveAutoBtn.addEventListener('click', async () => {
    saveAutoBtn.disabled = true;
    try {
      const nextAuto = new model.AutomationConfig({
        autoRestart: autoRestartChk.checked,
        backupIntervalMinutes: Number(intervalSelect.value) || 0,
        backupRetentionCount: Number(retentionInput.value) || 0,
        discordWebhookUrl: webhookInput.value.trim(),
        notifyStartStop: notifyStartChk.checked,
        notifyCrash: notifyCrashChk.checked,
        notifyBackup: notifyBakChk.checked,
      });
      const updated = await UpdateServerConfig(new model.ServerInstance({ ...inst, automation: nextAuto }));
      showToast(t('network.savedAutoToast'), 'success');
      onUpdated(updated);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      saveAutoBtn.disabled = false;
    }
  });

  const makeToggle = (title: string, desc: string, chk: HTMLInputElement) =>
    el(
      'label',
      { className: 'toggle-row' },
      el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, title), el('span', { className: 'toggle-desc' }, desc)),
      el('span', { className: 'switch' }, chk, el('span', { className: 'switch-track' })),
    );

  const autoCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('bell', 14), t('network.autoCardTitle')), saveAutoBtn),
    makeToggle(t('network.autoRestartTitle'), t('network.autoRestartDesc'), autoRestartChk),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.backupIntervalLabel')), intervalSelect),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.retentionLabel')), retentionInput),
    ),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('network.webhookLabel')),
      el('div', { className: 'input-row' }, webhookInput, toggleWebhookVisBtn, testWebhookBtn),
    ),
    el(
      'div',
      { className: 'toggle-grid' },
      makeToggle(t('network.notifyStartTitle'), t('network.notifyStartDesc'), notifyStartChk),
      makeToggle(t('network.notifyCrashTitle'), t('network.notifyCrashDesc'), notifyCrashChk),
      makeToggle(t('network.notifyBackupTitle'), t('network.notifyBackupDesc'), notifyBakChk),
    ),
  );

  container.append(lanCard, tunnelCard, autoCard);
  return { updateTunnel: renderTunnel };
}
