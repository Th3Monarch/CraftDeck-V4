import {
  AnalyzeConnectPilotCSV,
  ConfirmConnectExternalJoin,
  DiagnoseConnect,
  DownloadOfficialFRPBinary,
  GetConnectCompatibilityMatrix,
  GetConnectStatus,
  InstallConnectCompatPlugin,
  ProvisionConnectRelay,
  SaveConnectConfig,
  ShareServerConnect,
  StopServerConnect,
  VerifyConnectRelayBinary,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, copyToClipboard, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

export interface ConnectSectionHandle {
  onEvent: (ev: model.ConnectEvent) => void;
  refresh: () => Promise<void>;
}

const STATE_BADGE_MAP: Record<string, string> = {
  idle: 'badge-neutral',
  server_started: 'badge-ok',
  port_busy: 'badge-warn',
  ports_mapped_unverified: 'badge-warn',
  local_available: 'badge-ok',
  external_pending: 'badge-warn',
  java_verified: 'badge-ok',
  bedrock_verified: 'badge-ok',
  crossplay_verified: 'badge-ok',
  relay_required: 'badge-warn',
  failed: 'badge-err',
};

function protoLabel(raw: string): string {
  switch (raw) {
    case 'active':
      return t('connect.active');
    case 'available':
      return t('connect.available');
    case 'unavailable':
      return t('connect.unavailable');
    default:
      return t('connect.unknown');
  }
}

function protoBadgeCls(raw: string): string {
  switch (raw) {
    case 'active':
    case 'available':
      return 'badge-ok';
    case 'unavailable':
      return 'badge-neutral';
    default:
      return 'badge-neutral';
  }
}

export async function mountConnectSection(
  container: HTMLElement,
  inst: model.ServerInstance,
  onUpdated: (updated: model.ServerInstance) => void,
): Promise<ConnectSectionHandle> {
  clearChildren(container);

  let status: model.ConnectSessionStatus;
  let matrix: model.ConnectEngineSupport[] = [];
  let showPublicIP = false;
  let busy = false;
  let busyAction: '' | 'share' | 'diagnose' | 'retry' | 'stop' = '';
  let pilotReport: model.ConnectPilotReport | null = null;
  let pilotText = '';

  const cfg = new model.ConnectServerConfig({
    mode: inst.connect?.mode || 'auto',
    edition: inst.connect?.edition || 'java',
    backwardsCompat: Boolean(inst.connect?.backwardsCompat),
    forwardsCompat: Boolean(inst.connect?.forwardsCompat),
    transport: inst.connect?.transport || 'nethernet',
    preferIpv4Only: Boolean(inst.connect?.preferIpv4Only),
    customGateway: inst.connect?.customGateway || '',
    sessionMinutes: inst.connect?.sessionMinutes || 60,
    relay: new model.ConnectRelayConfig({
      enabled: Boolean(inst.connect?.relay?.enabled),
      serverAddr: inst.connect?.relay?.serverAddr || '',
      serverPort: inst.connect?.relay?.serverPort || 7000,
      frpcPath: inst.connect?.relay?.frpcPath || '',
      profileDir: inst.connect?.relay?.profileDir || '',
      certExpiresAt: inst.connect?.relay?.certExpiresAt || '',
      certValid: Boolean(inst.connect?.relay?.certValid),
    }),
  });

  try {
    [status, matrix] = await Promise.all([
      GetConnectStatus(inst.id),
      GetConnectCompatibilityMatrix().catch(() => []),
    ]);
  } catch (err) {
    showToast(errorMessage(err), 'error');
    return { onEvent: () => {}, refresh: async () => {} };
  }

  const engineSupport =
    matrix.find((m) => m.serverType === inst.type) ||
    new model.ConnectEngineSupport({
      serverType: inst.type,
      label: inst.type,
      javaSupported: true,
      bedrockSupported: false,
      crossplaySupported: false,
      geyserMethod: 'unsupported',
      notes: '',
    });

  const persistConfig = async () => {
    try {
      const updated = await SaveConnectConfig(inst.id, cfg);
      inst = updated;
      onUpdated(updated);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  };

  const refreshStatus = async () => {
    try {
      status = await GetConnectStatus(inst.id);
      render();
    } catch {
      /* ignore transient unmount */
    }
  };

  const shareAddressForCopy = (): string => {
    if (status.methodUsed === 'lan' || !status.publicIp) {
      return status.localIpv4 ? `${status.localIpv4}:${status.javaPort}` : `localhost:${status.javaPort}`;
    }
    return status.publicIp;
  };

  const triggerShare = async () => {
    if (busy) return;
    if (cfg.mode === 'auto' || cfg.mode === 'direct' || cfg.mode === 'advanced') {
      const editionName =
        cfg.edition === 'crossplay'
          ? t('connect.editionCrossplay')
          : cfg.edition === 'bedrock'
            ? t('connect.editionBedrock')
            : t('connect.editionJava');
      const res = await showConfirmDialog({
        title: t('connect.confirmShareTitle'),
        message: t('connect.confirmShareBody', { edition: editionName }),
        confirmText: t('connect.confirmShareBtn'),
        cancelText: t('common.cancel'),
      });
      if (!res.confirmed) return;
    }

    busy = true;
    if (!busyAction) busyAction = 'share';
    render();
    try {
      await persistConfig();
      const req = new model.ConnectShareRequest({
        serverId: inst.id,
        mode: cfg.mode,
        edition: cfg.edition,
        authorizePorts: cfg.mode !== 'lan',
        sessionMinutes: cfg.sessionMinutes || 60,
        customGateway: cfg.customGateway || '',
        transport: cfg.transport || 'nethernet',
        preferIpv4Only: Boolean(cfg.preferIpv4Only),
        relayServerIp: cfg.relay?.serverAddr || '',
        relayServerPort: cfg.relay?.serverPort || 7000,
        relayFrpcPath: cfg.relay?.frpcPath || '',
      });
      status = await ShareServerConnect(req);
      showToast(t('connect.sharingToast', { method: status.methodUsed || cfg.mode }), 'success', 4500);
    } catch (err) {
      showToast(errorMessage(err), 'error', 6500);
      status = await GetConnectStatus(inst.id).catch(() => status);
    } finally {
      busy = false;
      busyAction = '';
      render();
    }
  };

  const render = () => {
    if (!container.isConnected) return;
    clearChildren(container);

    const wrap = el('div', { style: 'display:flex;flex-direction:column;gap:14px;' });

    // Header + mode pills
    const modeRow = el('div', { className: 'filter-group', style: 'flex-wrap:wrap;margin-top:8px;' });
    const modes: Array<{ id: string; label: string }> = [
      { id: 'auto', label: t('connect.modeAuto') },
      { id: 'direct', label: t('connect.modeDirect') },
      { id: 'relay', label: t('connect.modeRelay') },
      { id: 'lan', label: t('connect.modeLan') },
      { id: 'advanced', label: t('connect.modeAdvanced') },
    ];
    for (const m of modes) {
      const b = el(
        'button',
        {
          type: 'button',
          className: `filter-pill${cfg.mode === m.id ? ' active' : ''}`,
          disabled: busy,
        },
        m.label,
      );
      b.addEventListener('click', () => {
        const prev = cfg.mode;
        cfg.mode = m.id;
        if (prev !== m.id && ((prev === 'direct' && m.id === 'relay') || (prev === 'relay' && m.id === 'direct') || status.active)) {
          showToast(t('connect.routeSwitchWarning'), 'info', 6000);
        }
        void persistConfig();
        render();
      });
      modeRow.appendChild(b);
    }

    wrap.appendChild(
      el(
        'div',
        { className: 'card' },
        el(
          'div',
          { className: 'card-header' },
          el('div', { className: 'card-title' }, icon('globe', 15), t('connect.title')),
          el(
            'span',
            { className: `badge ${STATE_BADGE_MAP[status.state] || 'badge-neutral'}` },
            t(`connect.state_${status.state}`),
          ),
        ),
        el('p', { className: 'section-note', style: 'margin-bottom:6px;' }, t('connect.subtitle')),
        modeRow,
      ),
    );

    // Compatibility & Edition selector
    const edRow = el('div', { className: 'filter-group', style: 'flex-wrap:wrap;margin-bottom:10px;' });
    const editions: Array<{ id: string; label: string; ok: boolean }> = [
      { id: 'java', label: t('connect.editionJava'), ok: engineSupport.javaSupported },
      { id: 'bedrock', label: t('connect.editionBedrock'), ok: engineSupport.bedrockSupported },
      { id: 'crossplay', label: t('connect.editionCrossplay'), ok: engineSupport.crossplaySupported },
    ];
    for (const ed of editions) {
      const b = el(
        'button',
        {
          type: 'button',
          className: `filter-pill${cfg.edition === ed.id ? ' active' : ''}`,
          disabled: busy || !ed.ok,
          title: ed.ok ? '' : t('connect.compatUnsupported'),
        },
        ed.label,
      );
      b.addEventListener('click', () => {
        cfg.edition = ed.id;
        void persistConfig();
        void refreshStatus();
      });
      edRow.appendChild(b);
    }

    const compatActions = el('div', { className: 'input-row', style: 'flex-wrap:wrap;margin-top:8px;' });
    if (engineSupport.geyserMethod === 'plugin') {
      const gBtn = el(
        'button',
        { type: 'button', className: 'btn btn-sm', disabled: busy || status.geyserInstalled },
        icon('sparkles', 13),
        status.geyserInstalled ? `Geyser + Floodgate (${t('connect.compatInstalled')})` : t('connect.installGeyserBtn'),
      ) as HTMLButtonElement;
      gBtn.addEventListener('click', async () => {
        gBtn.disabled = true;
        try {
          await InstallConnectCompatPlugin(inst.id, 'geyser');
          showToast('GeyserMC + Floodgate installed', 'success');
          await refreshStatus();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          gBtn.disabled = false;
        }
      });
      compatActions.appendChild(gBtn);
    }
    if (engineSupport.viaVersionSupported) {
      for (const vp of ['ViaVersion', 'ViaBackwards', 'ViaRewind']) {
        const installed = (status.viaInstalled || []).includes(vp);
        const btn = el(
          'button',
          { type: 'button', className: 'btn btn-ghost btn-sm', disabled: busy || installed },
          installed ? `${vp} (${t('connect.compatInstalled')})` : t('connect.installViaBtn', { plugin: vp }),
        ) as HTMLButtonElement;
        btn.addEventListener('click', async () => {
          btn.disabled = true;
          try {
            await InstallConnectCompatPlugin(inst.id, vp.toLowerCase());
            showToast(`${vp} installed`, 'success');
            await refreshStatus();
          } catch (err) {
            showToast(errorMessage(err), 'error', 5000);
            btn.disabled = false;
          }
        });
        compatActions.appendChild(btn);
      }
    }

    const backChk = el('input', { type: 'checkbox', checked: Boolean(cfg.backwardsCompat) }) as HTMLInputElement;
    backChk.addEventListener('change', () => {
      cfg.backwardsCompat = backChk.checked;
      void persistConfig();
    });
    const fwdChk = el('input', { type: 'checkbox', checked: Boolean(cfg.forwardsCompat) }) as HTMLInputElement;
    fwdChk.addEventListener('change', () => {
      cfg.forwardsCompat = fwdChk.checked;
      void persistConfig();
    });

    wrap.appendChild(
      el(
        'div',
        { className: 'card' },
        el(
          'div',
          { className: 'card-header' },
          el('div', { className: 'card-title' }, icon('package', 14), t('connect.editionTitle')),
          el('span', { className: 'badge badge-neutral' }, engineSupport.label),
        ),
        edRow,
        engineSupport.notes ? el('p', { className: 'field-hint', style: 'margin:4px 0 8px;' }, engineSupport.notes) : null,
        el(
          'div',
          { className: 'toggle-grid' },
          el('label', { className: 'checkbox-line' }, backChk, el('span', {}, t('connect.compatBackwards'))),
          el('label', { className: 'checkbox-line' }, fwdChk, el('span', {}, t('connect.compatForwards'))),
        ),
        compatActions,
      ),
    );

    // Real-time status grid
    const publicIpText = status.publicIp
      ? showPublicIP
        ? status.publicIp
        : status.publicIpMasked || '•••.•••.•••.•••'
      : t('connect.unknown');
    const toggleIpBtn = status.publicIp
      ? el(
          'button',
          { type: 'button', className: 'btn btn-ghost btn-sm', style: 'padding:2px 8px;' },
          showPublicIP ? t('connect.hideIp') : t('connect.showIp'),
        )
      : null;
    if (toggleIpBtn) {
      toggleIpBtn.addEventListener('click', () => {
        showPublicIP = !showPublicIP;
        render();
      });
    }

    const statRow = (label: string, value: Node | string, badge?: HTMLElement | null) =>
      el(
        'div',
        { className: 'list-row' },
        el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, label)),
        el('div', { className: 'list-actions' }, value, badge || null),
      );

    // All 7 required action buttons
    const shareBtn = el(
      'button',
      { type: 'button', className: `btn btn-primary btn-sm${busy && busyAction === 'share' ? ' btn-loading' : ''}`, disabled: busy || status.active },
      icon('play', 13),
      t('connect.shareBtn'),
    );
    shareBtn.addEventListener('click', () => void triggerShare());

    const copyIpBtn = el(
      'button',
      { type: 'button', className: 'btn btn-sm', disabled: !status.publicIp && !status.localIpv4 },
      icon('copy', 13),
      t('connect.copyIpBtn'),
    );
    copyIpBtn.addEventListener('click', async () => {
      const addr = shareAddressForCopy();
      await copyToClipboard(addr);
      showToast(t('connect.copiedIpToast', { value: addr }), 'success', 2400);
    });

    const copyJavaBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-sm' },
      icon('copy', 13),
      t('connect.copyJavaBtn'),
    );
    copyJavaBtn.addEventListener('click', async () => {
      const addr = status.publicIp ? `${status.publicIp}:${status.javaPort}` : `${status.localIpv4 || 'localhost'}:${status.javaPort}`;
      await copyToClipboard(`Minecraft Java Edition — ${inst.name}\nServer Address: ${addr}`);
      showToast(t('connect.copiedGuideToast'), 'success', 2200);
    });

    const copyBedrockBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-sm' },
      icon('copy', 13),
      t('connect.copyBedrockBtn'),
    );
    copyBedrockBtn.addEventListener('click', async () => {
      const ip = status.publicIp || status.localIpv4 || 'localhost';
      await copyToClipboard(`Minecraft Bedrock Edition — ${inst.name}\nIP: ${ip}\nPort: ${status.bedrockPort}`);
      showToast(t('connect.copiedGuideToast'), 'success', 2200);
    });

    const diagBtn = el(
      'button',
      { type: 'button', className: `btn btn-sm${busy && busyAction === 'diagnose' ? ' btn-loading' : ''}`, disabled: busy },
      icon('bolt', 13),
      t('connect.diagnoseBtn'),
    );
    diagBtn.addEventListener('click', async () => {
      busy = true;
      busyAction = 'diagnose';
      render();
      try {
        const rep = await DiagnoseConnect(inst.id, cfg.customGateway || '');
        status = await GetConnectStatus(inst.id);
        showToast(t('connect.diagnosedToast', { wanClass: rep.wanClass }), 'info', 3500);
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
      } finally {
        busy = false;
        busyAction = '';
        render();
      }
    });

    const retryBtn = el(
      'button',
      { type: 'button', className: `btn btn-sm${busy && busyAction === 'retry' ? ' btn-loading' : ''}`, disabled: busy },
      icon('refresh', 13),
      t('connect.retryBtn'),
    );
    retryBtn.addEventListener('click', async () => {
      busyAction = 'retry';
      if (status.active) {
        status = await StopServerConnect(inst.id);
      }
      await triggerShare();
    });

    const stopBtn = el(
      'button',
      { type: 'button', className: `btn btn-danger-outline btn-sm${busy && busyAction === 'stop' ? ' btn-loading' : ''}`, disabled: busy || !status.active },
      icon('stop', 13),
      t('connect.stopBtn'),
    );
    stopBtn.addEventListener('click', async () => {
      busy = true;
      busyAction = 'stop';
      render();
      try {
        status = await StopServerConnect(inst.id);
        showToast(t('connect.stoppedToast'), 'info');
      } finally {
        busy = false;
        busyAction = '';
        render();
      }
    });

    const actionsBar = el(
      'div',
      { className: 'input-row', style: 'flex-wrap:wrap;margin-top:12px;' },
      shareBtn,
      copyIpBtn,
      copyJavaBtn,
      copyBedrockBtn,
      diagBtn,
      retryBtn,
      stopBtn,
    );

    const extConfirmBar = status.active
      ? el(
          'div',
          { style: 'display:flex;flex-direction:column;gap:6px;margin-top:10px;padding:10px;border:1px solid var(--border);border-radius:8px;' },
          el(
            'div',
            { className: 'input-row', style: 'flex-wrap:wrap;gap:6px;align-items:center;' },
            el('span', { className: 'badge badge-warn' }, t('connect.manualDeclBadge')),
            status.javaExternalConfirmed ? el('span', { className: 'badge badge-ok' }, t('connect.manualEditionJava')) : null,
            status.bedrockExternalConfirmed ? el('span', { className: 'badge badge-ok' }, t('connect.manualEditionBedrock')) : null,
          ),
          el('p', { className: 'field-hint', style: 'margin:0;' }, t('connect.manualDeclNote')),
          el(
            'div',
            { className: 'input-row', style: 'flex-wrap:wrap;' },
            el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('connect.confirmExtJavaBtn')),
            el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('connect.confirmExtBedrockBtn')),
            el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('connect.confirmExtCrossplayBtn')),
          ),
        )
      : null;
    if (extConfirmBar) {
      const btnRow = extConfirmBar.lastElementChild;
      if (btnRow) {
        btnRow.children[0].addEventListener('click', async () => {
          status = await ConfirmConnectExternalJoin(inst.id, 'java');
          render();
        });
        btnRow.children[1].addEventListener('click', async () => {
          status = await ConfirmConnectExternalJoin(inst.id, 'bedrock');
          render();
        });
        btnRow.children[2].addEventListener('click', async () => {
          status = await ConfirmConnectExternalJoin(inst.id, 'crossplay');
          render();
        });
      }
    }

    wrap.appendChild(
      el(
        'div',
        { className: 'card' },
        el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('shield', 14), t('connect.statusCardTitle'))),
        el(
          'div',
          { className: 'list-box' },
          statRow(
            t('connect.serverStateLabel'),
            el('span', { className: `badge ${status.serverRunning ? 'badge-ok' : 'badge-neutral'}` }, status.serverRunning ? `Online (PID ${status.pid})` : 'Offline'),
          ),
          statRow(t('connect.connStateLabel'), el('span', { className: `badge ${STATE_BADGE_MAP[status.state] || 'badge-neutral'}` }, t(`connect.state_${status.state}`))),
          statRow(t('connect.localIpLabel'), el('span', { className: 'addr-chip' }, status.localIpv4 || t('connect.unknown'))),
          statRow(t('connect.publicIpLabel'), el('span', { className: 'addr-chip' }, publicIpText), toggleIpBtn),
          statRow(t('connect.javaPortLabel'), `${status.javaPort} / TCP`),
          statRow(t('connect.bedrockPortLabel'), `${status.bedrockPort} / TCP+UDP`),
          statRow(t('connect.ipv6Label'), el('span', { className: `badge ${status.ipv6Available ? 'badge-ok' : 'badge-neutral'}` }, status.ipv6Available ? t('connect.yes') : t('connect.no'))),
          statRow(t('connect.upnpLabel'), el('span', { className: `badge ${protoBadgeCls(status.upnpStatus)}` }, protoLabel(status.upnpStatus))),
          statRow(t('connect.pcpLabel'), el('span', { className: `badge ${protoBadgeCls(status.pcpStatus)}` }, protoLabel(status.pcpStatus))),
          statRow(t('connect.natPmpLabel'), el('span', { className: `badge ${protoBadgeCls(status.natPmpStatus)}` }, protoLabel(status.natPmpStatus))),
          statRow(t('connect.cgnatLabel'), el('span', { className: `badge ${status.possibleCgnat ? 'badge-warn' : 'badge-neutral'}` }, status.possibleCgnat ? t('connect.yes') : t('connect.no'))),
          statRow(t('connect.methodLabel'), status.methodUsed || t('connect.none')),
          statRow(t('connect.latencyLabel'), status.latencyMs ? `${status.latencyMs} ms` : t('connect.notChecked')),
          status.stunSummary ? statRow(t('connect.stunLabel'), el('span', { className: 'field-hint' }, status.stunSummary)) : null,
          status.geyserTargetMcVersion ? statRow(t('connect.geyserTargetLabel'), status.geyserTargetMcVersion) : null,
          statRow(
            t('connect.lastExternalLabel'),
            status.lastExternalCheck
              ? `${status.lastExternalCheck} (${t('connect.manualDeclBadge')})`
              : t('connect.notChecked'),
          ),
        ),
        status.lastError
          ? el('div', { className: 'alert alert-err', style: 'margin-top:10px;' }, el('span', {}, status.lastError))
          : null,
        ...(status.warnings || []).map((w) => el('div', { className: 'alert alert-warn', style: 'margin-top:8px;' }, el('span', {}, w))),
        el('p', { className: 'field-hint', style: 'margin-top:10px;' }, t('connect.privacyWarning')),
        el('p', { className: 'field-hint', style: 'margin-top:4px;' }, t('connect.consoleLimitNote')),
        actionsBar,
        extConfirmBar,
      ),
    );

    // Advanced & Relay & Pilot panel
    const gwInput = el('input', {
      type: 'text',
      className: 'input',
      placeholder: '192.168.1.1',
      value: cfg.customGateway || '',
    }) as HTMLInputElement;
    gwInput.addEventListener('change', () => {
      cfg.customGateway = gwInput.value.trim();
      void persistConfig();
    });

    const trSel = el('select', { className: 'select' }) as HTMLSelectElement;
    for (const tr of ['nethernet', 'both', 'raknet']) {
      trSel.appendChild(el('option', { value: tr, selected: (cfg.transport || 'nethernet') === tr }, tr));
    }
    trSel.addEventListener('change', () => {
      cfg.transport = trSel.value;
      void persistConfig();
    });

    const ipv4Chk = el('input', { type: 'checkbox', checked: Boolean(cfg.preferIpv4Only) }) as HTMLInputElement;
    ipv4Chk.addEventListener('change', () => {
      cfg.preferIpv4Only = ipv4Chk.checked;
      void persistConfig();
    });

    const relayIpInput = el('input', {
      type: 'text',
      className: 'input',
      placeholder: '203.0.113.10',
      value: cfg.relay?.serverAddr || '',
    }) as HTMLInputElement;
    relayIpInput.addEventListener('change', () => {
      cfg.relay.serverAddr = relayIpInput.value.trim();
      void persistConfig();
    });

    const relayPortInput = el('input', {
      type: 'number',
      className: 'input',
      min: '1',
      max: '65535',
      value: String(cfg.relay?.serverPort || 7000),
    }) as HTMLInputElement;
    relayPortInput.addEventListener('change', () => {
      cfg.relay.serverPort = Number(relayPortInput.value) || 7000;
      void persistConfig();
    });

    const frpcInput = el('input', {
      type: 'text',
      className: 'input',
      placeholder: 'frpc.exe',
      value: cfg.relay?.frpcPath || '',
    }) as HTMLInputElement;
    frpcInput.addEventListener('change', () => {
      cfg.relay.frpcPath = frpcInput.value.trim();
      void persistConfig();
    });

    const provBtn = el('button', { type: 'button', className: 'btn btn-sm' }, t('connect.relayProvisionBtn'));
    provBtn.addEventListener('click', async () => {
      try {
        const rel = await ProvisionConnectRelay(inst.id, relayIpInput.value.trim(), Number(relayPortInput.value) || 7000);
        cfg.relay = rel;
        await persistConfig();
        showToast(t('connect.relayProvisionedToast', { dir: rel.profileDir || '' }), 'success', 5500);
        await refreshStatus();
      } catch (err) {
        showToast(errorMessage(err), 'error', 5500);
      }
    });

    const verBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('connect.relayVerifyBtn'));
    verBtn.addEventListener('click', async () => {
      try {
        const side = await VerifyConnectRelayBinary(inst.id, frpcInput.value.trim());
        showToast(t('connect.relayVerifiedToast', { side }), 'success', 3500);
      } catch (err) {
        showToast(errorMessage(err), 'error', 5500);
      }
    });

    const dlFrpBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('download', 13), t('connect.relayDownloadBtn'));
    dlFrpBtn.addEventListener('click', async () => {
      dlFrpBtn.disabled = true;
      try {
        const p = await DownloadOfficialFRPBinary();
        cfg.relay.frpcPath = p;
        frpcInput.value = p;
        await persistConfig();
        showToast(t('connect.relayDownloadedToast', { path: p }), 'success', 5000);
      } catch (err) {
        showToast(errorMessage(err), 'error', 5500);
      } finally {
        dlFrpBtn.disabled = false;
      }
    });

    const pilotArea = el('textarea', {
      className: 'input',
      rows: '4',
      style: 'font-family:var(--font-mono);font-size:0.78rem;',
      placeholder: t('connect.pilotPlaceholder'),
    }) as HTMLTextAreaElement;
    pilotArea.value = pilotText;
    pilotArea.addEventListener('input', () => {
      pilotText = pilotArea.value;
    });
    const pilotBtn = el('button', { type: 'button', className: 'btn btn-sm' }, t('connect.pilotRunBtn'));
    pilotBtn.addEventListener('click', async () => {
      try {
        pilotReport = await AnalyzeConnectPilotCSV(pilotArea.value);
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error', 4500);
      }
    });

    const advCard = el(
      'details',
      { className: 'collapsible-box', open: cfg.mode === 'advanced' || cfg.mode === 'relay' },
      el('summary', {}, el('span', {}, t('connect.advancedTitle')), el('span', { className: 'field-hint' }, '▾')),
      el(
        'div',
        { className: 'collapsible-content', style: 'display:flex;flex-direction:column;gap:10px;' },
        el(
          'div',
          { className: 'grid-2' },
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('connect.gatewayLabel')), gwInput),
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('connect.transportLabel')), trSel),
        ),
        el('label', { className: 'checkbox-line' }, ipv4Chk, el('span', {}, t('connect.preferIpv4Label'))),
        el(
          'div',
          { className: 'grid-2' },
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('connect.relayIpLabel')), relayIpInput),
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('connect.relayPortLabel')), relayPortInput),
        ),
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('connect.relayFrpcLabel')), frpcInput),
        el('div', { className: 'input-row', style: 'flex-wrap:wrap;' }, provBtn, verBtn, dlFrpBtn),
        el('p', { className: 'field-hint' }, t('connect.relayNote')),
        el('hr', { style: 'border:0;border-top:1px solid var(--border);margin:4px 0;' }),
        el('strong', { style: 'font-size:0.86rem;' }, t('connect.pilotTitle')),
        pilotArea,
        pilotBtn,
        pilotReport
          ? el(
              'div',
              { className: 'alert alert-ok' },
              el(
                'span',
                {},
                t('connect.pilotResultSummary', {
                  n: pilotReport.eligibleSites,
                  direct: pilotReport.directCrossplay?.pct ?? 0,
                  rescued: pilotReport.rescuedByRelay,
                  pending: pilotReport.missingRelayTests,
                }),
              ),
            )
          : null,
      ),
    );
    wrap.appendChild(advCard);

    // Recent events log
    if (status.recentEvents && status.recentEvents.length > 0) {
      const logLines = status.recentEvents.map((ev) => `[${ev.timestamp}] ${ev.event}: ${ev.message}`);
      wrap.appendChild(
        el(
          'details',
          { className: 'collapsible-box' },
          el('summary', {}, el('span', {}, t('connect.eventsTitle', { count: logLines.length })), el('span', { className: 'field-hint' }, '▾')),
          el('div', { className: 'collapsible-content' }, el('pre', { className: 'tunnel-log-box' }, logLines.join('\n'))),
        ),
      );
    }

    container.appendChild(wrap);
  };

  render();

  return {
    onEvent: (ev: model.ConnectEvent) => {
      if (ev.serverId !== inst.id) return;
      void refreshStatus();
    },
    refresh: refreshStatus,
  };
}
