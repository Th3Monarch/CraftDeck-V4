import {
  AllowServerFirewall,
  CloseUPnPPort,
  ConnectTailscale,
  DisconnectTailscale,
  GetNetworkInfo,
  GetTunnelStatus,
  GetVPNOverview,
  InstallTunnelProvider,
  InstallVPNProvider,
  LaunchRadminVPN,
  ListTunnelProviders,
  OpenExternalURL,
  OpenUPnPPort,
  ResetPlayitLink,
  StartTunnel,
  StopTunnel,
  TestDiscordWebhook,
  TestVPNPort,
  UpdateServerConfig,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, copyToClipboard, el, errorMessage, getServerTypeMeta, supportsGeyserCrossplay } from '../utils/dom';
import { icon } from '../utils/icons';
import { createColorPicker } from './colorPicker';
import { ConnectSectionHandle, mountConnectSection } from './connectSection';
import { showToast } from './toast';

export interface NetworkTabHandle {
  updateTunnel: (ts: model.TunnelStatus) => void;
  updateConnect: (ev: model.ConnectEvent) => void;
}

function providerDisplayName(id: string): string {
  switch (id) {
    case 'pinggy':
      return 'Pinggy.io';
    case 'playit':
      return 'playit.gg';
    default:
      return id || 'Túnel';
  }
}

export async function mountNetworkAutoTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  onUpdated: (updated: model.ServerInstance) => void,
  platform = 'windows',
  showLegacyTunnels = true,
  connectLabEnabled = false,
): Promise<NetworkTabHandle> {
  const isLinux = platform === 'linux';
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('network.loading')));

  let netInfo: model.NetworkInfo;
  let tunnel: model.TunnelStatus;
  let providers: model.TunnelProviderInfo[] = [];
  let vpnOverview: model.VPNOverview | null = null;
  let vpnLoading = true;
  try {
    [netInfo, tunnel] = await Promise.all([GetNetworkInfo(inst.id), GetTunnelStatus()]);
  } catch (err) {
    showToast(errorMessage(err), 'error');
    return { updateTunnel: () => {}, updateConnect: () => {} };
  }

  clearChildren(container);

  type NetSubTab = 'connect' | 'vpn' | 'tunnel' | 'auto';
  let activeSubTab: NetSubTab = connectLabEnabled
    ? tunnel.running && showLegacyTunnels
      ? 'tunnel'
      : 'connect'
    : tunnel.running
      ? 'tunnel'
      : 'vpn';
  const connectHost = el('div', { style: 'display:flex;flex-direction:column;gap:14px;' });
  let connectHandle: ConnectSectionHandle | null = null;
  let connectMounted = false;

  let activePort = netInfo.port || inst.port || 25565;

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

  const localBadgeText = netInfo.serverListening
    ? t('network.serverListeningShort')
    : netInfo.portAvailable
      ? t('network.portFree')
      : t('network.portBusy');
  const localBadgeCls = netInfo.serverListening ? 'badge-ok' : netInfo.portAvailable ? 'badge-neutral' : 'badge-warn';

  const bedrockRow = netInfo.geyserDetected
    ? makeCopyRow(
        t('network.bedrockRowTitle'),
        t('network.bedrockRowSub', { port: netInfo.bedrockPort || 19132 }),
        netInfo.lanIp ? `${netInfo.lanIp}:${netInfo.bedrockPort || 19132}` : `localhost:${netInfo.bedrockPort || 19132}`,
        t('network.bedrockRowBadge'),
        'badge-ok',
      )
    : null;

  // Show ZeroTier / Hamachi here if present (Tailscale & Radmin have their dedicated interactive card below)
  const extraVirtualRows = (netInfo.virtualAddresses || [])
    .filter((v) => v.provider !== 'Tailscale' && v.provider !== 'Radmin VPN')
    .map((v) =>
      makeCopyRow(
        v.provider,
        netInfo.geyserDetected
          ? t('network.virtualLanBedrockSub', { ip: v.ip, bedrockPort: netInfo.bedrockPort || 19132 })
          : t('network.virtualLanSub', { ip: v.ip }),
        v.address,
        t('network.virtualLanBadge'),
        'badge-ok',
      ),
    );

  const lanCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('globe', 14), t('network.lanCardTitle'))),
    el(
      'div',
      { className: 'list-box' },
      makeCopyRow(t('network.thisPcTitle'), t('network.thisPcSub'), netInfo.localAddress, localBadgeText, localBadgeCls),
      makeCopyRow(
        t('network.lanTitle'),
        t('network.lanSub'),
        netInfo.lanAddress,
        netInfo.lanIp ? t('network.lanReady') : t('network.noLan'),
        netInfo.lanIp ? 'badge-ok' : 'badge-neutral',
      ),
      bedrockRow,
      ...extraVirtualRows,
      upnpWrap,
    ),
  );

  // ── Private Mesh VPN Card (Tailscale & Radmin VPN + Firewall 1-Click + Invite Copy) ──
  const vpnBody = el('div', { style: 'display:flex;flex-direction:column;gap:12px;' });
  let refreshingVpn = false;

  const buildInviteText = (vpn: model.VPNProviderStatus): string => {
    const meta = getServerTypeMeta(inst.type);
    const engineStr = `${meta.label}${inst.mcVersion ? ` ${inst.mcVersion}` : ''}`;
    const lines: string[] = [
      `🎮 ${inst.name} (${engineStr})`,
      `🔒 ${t('network.inviteNetworkLine', { vpn: vpn.name })}`,
    ];
    if (vpn.magicDnsAddress) {
      lines.push(`☕ Java: ${vpn.magicDnsAddress} (${vpn.javaAddress})`);
    } else if (vpn.javaAddress) {
      lines.push(`☕ Java: ${vpn.javaAddress}`);
    }
    if (vpn.bedrockAddress && vpn.ip) {
      lines.push(`📱 Bedrock: ${vpn.ip} · ${t('network.invitePortWord')}: ${netInfo.bedrockPort || 19132}`);
    }
    return lines.join('\n');
  };

  const refreshVPN = async (silent = false) => {
    if (refreshingVpn) return;
    refreshingVpn = true;
    try {
      const [nextNet, nextVpn] = await Promise.all([GetNetworkInfo(inst.id), GetVPNOverview(inst.id)]);
      netInfo = nextNet;
      activePort = netInfo.port || inst.port || 25565;
      vpnOverview = nextVpn;
      renderVPN();
      if (!silent) {
        showToast(t('network.vpnRefreshedToast'), 'info', 1800);
      }
    } catch (err) {
      if (!silent) showToast(errorMessage(err), 'error');
    } finally {
      refreshingVpn = false;
    }
  };

  const vpnStateBadge = (st: model.VPNProviderStatus): { text: string; cls: string } => {
    switch (st.stateLabel) {
      case 'connected':
        return { text: t('network.vpnStateConnected'), cls: 'badge-ok' };
      case 'needs_login':
        return { text: t('network.vpnStateNeedsLogin'), cls: 'badge-warn' };
      case 'disconnected':
        return { text: t('network.vpnStateDisconnected'), cls: 'badge-neutral' };
      default:
        return { text: t('network.vpnStateNotInstalled'), cls: 'badge-neutral' };
    }
  };

  const makeSmallCopyChip = (labelPrefix: string, value: string) => {
    const chip = el('button', { type: 'button', className: 'addr-chip' }, icon('copy', 12), `${labelPrefix}${value}`);
    chip.addEventListener('click', async () => {
      await copyToClipboard(value);
      showToast(t('common.copied', { value }), 'success', 2000);
    });
    return chip;
  };

  const renderVPN = () => {
    clearChildren(vpnBody);
    if (vpnLoading && !vpnOverview) {
      vpnBody.appendChild(el('div', { className: 'empty-box' }, t('network.vpnLoading')));
      return;
    }
    if (!vpnOverview) {
      vpnBody.appendChild(el('div', { className: 'empty-box' }, t('network.unavailable')));
      return;
    }

    const { tailscale: ts, radmin: rv, firewall: fw, wingetAvailable } = vpnOverview;
    const grid = el('div', { className: 'vpn-grid' });

    const makeBedrockChip = (ip: string, port: number) => {
      const chip = el('button', { type: 'button', className: 'addr-chip' }, icon('copy', 12), t('network.bedrockChipLabel', { ip, port }));
      chip.addEventListener('click', async () => {
        await copyToClipboard(ip);
        showToast(t('network.bedrockCopiedToast', { ip, port }), 'success', 2600);
      });
      return chip;
    };

    // ── Tailscale Card ──
    const tsBadge = vpnStateBadge(ts);
    const tsActions = el('div', { className: 'vpn-actions-row' });
    const tsAddrs = el('div', { className: 'vpn-addr-list' });
    const geyserEligible = supportsGeyserCrossplay(inst.type);
    const bedrockPortNum = netInfo.bedrockPort || 19132;

    if (ts.connected && ts.ip) {
      tsAddrs.appendChild(makeSmallCopyChip('Java: ', ts.javaAddress));
      if (ts.magicDnsAddress) {
        tsAddrs.appendChild(makeSmallCopyChip('MagicDNS: ', ts.magicDnsAddress));
      }
      if (ts.bedrockAddress) {
        tsAddrs.appendChild(makeBedrockChip(ts.ip, bedrockPortNum));
      }
      tsAddrs.appendChild(
        el(
          'span',
          { className: `badge ${ts.portReachable ? 'badge-ok' : 'badge-warn'}` },
          ts.portReachable ? t('network.vpnPortReachable') : t('network.vpnServerStopped'),
        ),
      );

      const copyInvBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('copy', 13), t('network.vpnCopyInviteBtn'));
      copyInvBtn.addEventListener('click', async () => {
        await copyToClipboard(buildInviteText(ts));
        showToast(t('network.vpnInviteCopiedToast'), 'success', 2800);
      });

      const testBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('bolt', 13), t('network.vpnTestBtn')) as HTMLButtonElement;
      testBtn.addEventListener('click', async () => {
        testBtn.disabled = true;
        try {
          const ok = await TestVPNPort(ts.ip, activePort);
          showToast(
            ok ? t('network.vpnTestOkToast', { addr: ts.javaAddress }) : t('network.vpnTestFailToast', { addr: ts.javaAddress }),
            ok ? 'success' : 'warn',
            4000,
          );
          await refreshVPN(true);
        } finally {
          testBtn.disabled = false;
        }
      });

      const shareBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('users', 13), t('network.tsShareBtn'));
      shareBtn.addEventListener('click', () => OpenExternalURL('https://login.tailscale.com/admin/machines'));

      const discBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('network.tsDisconnectBtn')) as HTMLButtonElement;
      discBtn.addEventListener('click', async () => {
        discBtn.disabled = true;
        try {
          await DisconnectTailscale();
          showToast(t('network.tsDisconnectedToast'), 'info');
          await refreshVPN(true);
        } catch (err) {
          showToast(errorMessage(err), 'error');
          discBtn.disabled = false;
        }
      });

      tsActions.append(copyInvBtn, testBtn, shareBtn, discBtn);
    } else if (ts.installed) {
      const connBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('play', 13), t('network.tsConnectBtn')) as HTMLButtonElement;
      connBtn.addEventListener('click', async () => {
        connBtn.disabled = true;
        connBtn.textContent = t('network.tsConnecting');
        try {
          const authUrl = await ConnectTailscale();
          if (authUrl) {
            await OpenExternalURL(authUrl);
            showToast(t('network.tsLoginOpenedToast'), 'info', 5000);
          } else {
            showToast(t('network.tsConnectedToast'), 'success');
          }
          await refreshVPN(true);
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          renderVPN();
        }
      });
      tsActions.appendChild(connBtn);
    } else {
      if (wingetAvailable) {
        const instBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('download', 13), t('network.vpnInstallBtn', { name: 'Tailscale' })) as HTMLButtonElement;
        instBtn.addEventListener('click', async () => {
          instBtn.disabled = true;
          instBtn.textContent = t('network.vpnInstalling', { name: 'Tailscale' });
          try {
            await InstallVPNProvider('tailscale');
            showToast(t('network.vpnInstalledToast', { name: 'Tailscale' }), 'success', 4500);
            await refreshVPN(true);
          } catch (err) {
            showToast(errorMessage(err), 'error', 6000);
            renderVPN();
          }
        });
        tsActions.appendChild(instBtn);
      }
      const webBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('network.vpnOfficialSiteBtn'));
      webBtn.addEventListener('click', () => OpenExternalURL('https://tailscale.com/download'));
      tsActions.appendChild(webBtn);
    }

    let peersBox: HTMLElement | null = null;
    if (ts.connected && ts.peers && ts.peers.length > 0) {
      const onlineCount = ts.peers.filter((p) => p.online).length;
      const peerList = el('div', { className: 'vpn-peer-list' });
      for (const peer of ts.peers) {
        peerList.appendChild(
          el(
            'div',
            { className: 'vpn-peer-row' },
            el(
              'div',
              { className: 'vpn-peer-left' },
              el('span', { className: `vpn-peer-dot${peer.online ? ' online' : ''}` }),
              el('span', { className: 'vpn-peer-name' }, peer.name),
              peer.os ? el('span', { className: 'field-hint' }, peer.os) : null,
            ),
            el(
              'div',
              { className: 'vpn-peer-right' },
              peer.ip ? el('span', { className: 'field-hint' }, peer.ip) : null,
              el(
                'span',
                { className: `badge ${peer.online ? (peer.relay ? 'badge-warn' : 'badge-ok') : 'badge-neutral'}` },
                peer.online ? (peer.relay ? `Relay (${peer.relay})` : t('network.vpnPeerDirect')) : t('status.offline'),
              ),
            ),
          ),
        );
      }
      peersBox = el(
        'details',
        { className: 'collapsible-box' },
        el(
          'summary',
          {},
          el('span', {}, t('network.tsPeersTitle', { online: onlineCount, total: ts.peers.length })),
          el('span', { className: 'field-hint' }, '▾'),
        ),
        el('div', { className: 'collapsible-content' }, peerList),
      );
    }

    const tsCard = el(
      'div',
      { className: `vpn-card${ts.connected ? ' connected' : ''}` },
      el(
        'div',
        { className: 'vpn-card-head' },
        el('span', { className: 'vpn-card-title' }, 'Tailscale'),
        el('span', { className: `badge ${tsBadge.cls}` }, tsBadge.text),
      ),
      el('span', { className: 'badge badge-neutral vpn-card-tag' }, t('network.tsTag')),
      el('p', { className: 'vpn-card-desc' }, t('network.tsDesc')),
      ts.connected ? tsAddrs : null,
      ts.connected && ts.ip && !ts.bedrockAddress && geyserEligible
        ? el('p', { className: 'field-hint', style: 'margin:0;' }, t('network.bedrockHintInstallGeyser', { ip: ts.ip, port: bedrockPortNum }))
        : null,
      tsActions,
      peersBox,
    );

    // ── Radmin VPN Card ──
    const rvBadge = vpnStateBadge(rv);
    const rvActions = el('div', { className: 'vpn-actions-row' });
    const rvAddrs = el('div', { className: 'vpn-addr-list' });

    if (rv.connected && rv.ip) {
      rvAddrs.appendChild(makeSmallCopyChip('Java: ', rv.javaAddress));
      if (rv.bedrockAddress) {
        rvAddrs.appendChild(makeBedrockChip(rv.ip, bedrockPortNum));
      }
      rvAddrs.appendChild(
        el(
          'span',
          { className: `badge ${rv.portReachable ? 'badge-ok' : 'badge-warn'}` },
          rv.portReachable ? t('network.vpnPortReachable') : t('network.vpnServerStopped'),
        ),
      );

      const copyInvBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('copy', 13), t('network.vpnCopyInviteBtn'));
      copyInvBtn.addEventListener('click', async () => {
        await copyToClipboard(buildInviteText(rv));
        showToast(t('network.vpnInviteCopiedToast'), 'success', 2800);
      });

      const testBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('bolt', 13), t('network.vpnTestBtn')) as HTMLButtonElement;
      testBtn.addEventListener('click', async () => {
        testBtn.disabled = true;
        try {
          const ok = await TestVPNPort(rv.ip, activePort);
          showToast(
            ok ? t('network.vpnTestOkToast', { addr: rv.javaAddress }) : t('network.vpnTestFailToast', { addr: rv.javaAddress }),
            ok ? 'success' : 'warn',
            4000,
          );
          await refreshVPN(true);
        } finally {
          testBtn.disabled = false;
        }
      });

      const openBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('network.radminOpenBtn'));
      openBtn.addEventListener('click', () => LaunchRadminVPN().catch((err) => showToast(errorMessage(err), 'error')));

      rvActions.append(copyInvBtn, testBtn, openBtn);
    } else if (rv.installed) {
      const openBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('play', 13), t('network.radminOpenBtn'));
      openBtn.addEventListener('click', async () => {
        try {
          await LaunchRadminVPN();
          showToast(t('network.radminOpenedToast'), 'info');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        }
      });
      rvActions.appendChild(openBtn);
    } else {
      if (wingetAvailable) {
        const instBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('download', 13), t('network.vpnInstallBtn', { name: 'Radmin VPN' })) as HTMLButtonElement;
        instBtn.addEventListener('click', async () => {
          instBtn.disabled = true;
          instBtn.textContent = t('network.vpnInstalling', { name: 'Radmin VPN' });
          try {
            await InstallVPNProvider('radmin');
            showToast(t('network.vpnInstalledToast', { name: 'Radmin VPN' }), 'success', 4500);
            await refreshVPN(true);
          } catch (err) {
            showToast(errorMessage(err), 'error', 6000);
            renderVPN();
          }
        });
        rvActions.appendChild(instBtn);
      }
      const webBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('network.vpnOfficialSiteBtn'));
      webBtn.addEventListener('click', () => OpenExternalURL('https://www.radmin-vpn.com/'));
      rvActions.appendChild(webBtn);
    }

    const rvCard = el(
      'div',
      { className: `vpn-card${rv.connected ? ' connected' : ''}` },
      el(
        'div',
        { className: 'vpn-card-head' },
        el('span', { className: 'vpn-card-title' }, 'Radmin VPN'),
        el('span', { className: `badge ${rvBadge.cls}` }, rvBadge.text),
      ),
      el('span', { className: 'badge badge-neutral vpn-card-tag' }, t('network.radminTag')),
      el('p', { className: 'vpn-card-desc' }, t('network.radminDesc')),
      rv.connected ? rvAddrs : null,
      rv.connected && rv.ip && !rv.bedrockAddress && geyserEligible
        ? el('p', { className: 'field-hint', style: 'margin:0;' }, t('network.bedrockHintInstallGeyser', { ip: rv.ip, port: bedrockPortNum }))
        : null,
      rvActions,
    );

    if (isLinux) {
      grid.style.gridTemplateColumns = '1fr';
      grid.append(tsCard);
    } else {
      grid.append(tsCard, rvCard);
    }
    vpnBody.appendChild(grid);

    // ── Firewall Assistant (Windows Firewall or Linux ufw / firewalld) ──
    const allFwOk = fw.javaRuleOk && (!fw.geyserDetected || fw.bedrockRuleOk);
    const portsSummary = fw.geyserDetected ? `TCP ${fw.javaPort} + UDP ${fw.bedrockPort}` : `TCP ${fw.javaPort}`;
    if (isLinux) {
      const backend = fw.backend || 'none';
      if (backend === 'none') {
        vpnBody.appendChild(
          el(
            'div',
            { className: 'alert alert-ok' },
            el('span', {}, t('network.fwLinuxNone', { ports: portsSummary })),
          ),
        );
      } else {
        const actions = el('div', { className: 'vpn-actions-row', style: 'margin:0;' });
        if (fw.canAutoApply) {
          const fwBtn = el(
            'button',
            { type: 'button', className: allFwOk ? 'btn btn-ghost btn-sm' : 'btn btn-primary btn-sm' },
            icon('shield', 13),
            allFwOk ? t('network.fwReapplyBtn') : t('network.fwAllowBtn', { ports: portsSummary }),
          ) as HTMLButtonElement;
          fwBtn.addEventListener('click', async () => {
            fwBtn.disabled = true;
            fwBtn.textContent = t('network.fwLinuxApplying');
            try {
              const nextFw = await AllowServerFirewall(inst.id);
              if (vpnOverview) vpnOverview.firewall = nextFw;
              showToast(t('network.fwLinuxAllowedToast', { backend, ports: portsSummary }), 'success', 4000);
              renderVPN();
            } catch (err) {
              showToast(errorMessage(err), 'error', 6000);
              renderVPN();
            }
          });
          actions.appendChild(fwBtn);
        }
        if (fw.manualCommand) {
          const copyCmdBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('copy', 13), t('network.fwCopyCmdBtn'));
          copyCmdBtn.addEventListener('click', async () => {
            await copyToClipboard(fw.manualCommand || '');
            showToast(t('network.fwCmdCopied'), 'success', 2800);
          });
          actions.appendChild(copyCmdBtn);
        }
        vpnBody.appendChild(
          el(
            'div',
            { className: `alert ${allFwOk ? 'alert-ok' : 'alert-warn'}` },
            el(
              'span',
              {},
              allFwOk
                ? t('network.fwLinuxReady', { backend, ports: portsSummary })
                : t('network.fwLinuxMissing', { backend, ports: portsSummary }),
            ),
            actions,
          ),
        );
      }
    } else {
      const fwBtn = el(
        'button',
        { type: 'button', className: allFwOk ? 'btn btn-ghost btn-sm' : 'btn btn-primary btn-sm' },
        icon('shield', 13),
        allFwOk ? t('network.fwReapplyBtn') : t('network.fwAllowBtn', { ports: portsSummary }),
      ) as HTMLButtonElement;
      fwBtn.addEventListener('click', async () => {
        fwBtn.disabled = true;
        fwBtn.textContent = t('network.fwApplying');
        try {
          const nextFw = await AllowServerFirewall(inst.id);
          if (vpnOverview) vpnOverview.firewall = nextFw;
          showToast(t('network.fwAllowedToast', { ports: portsSummary }), 'success', 4000);
          renderVPN();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
          renderVPN();
        }
      });

      vpnBody.appendChild(
        el(
          'div',
          { className: `alert ${allFwOk ? 'alert-ok' : 'alert-warn'}` },
          el('span', {}, allFwOk ? t('network.fwReadyMsg', { ports: portsSummary }) : t('network.fwMissingMsg', { ports: portsSummary })),
          fwBtn,
        ),
      );
    }
  };
  renderVPN();

  const refreshVpnBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('refresh', 13), t('network.vpnRefreshBtn'));
  refreshVpnBtn.addEventListener('click', () => refreshVPN(false));

  const vpnCard = el(
    'div',
    { className: 'card' },
    el(
      'div',
      { className: 'card-header' },
      el('div', { className: 'card-title' }, icon('shield', 14), isLinux ? t('network.vpnCardTitleLinux') : t('network.vpnCardTitle')),
      refreshVpnBtn,
    ),
    vpnBody,
  );

  // Auto-refresh VPN status when user returns to CraftDeck (only while viewing the VPN sub-tab)
  const onWindowFocus = () => {
    if (!container.isConnected) {
      window.removeEventListener('focus', onWindowFocus);
      return;
    }
    if (activeSubTab === 'vpn') {
      refreshVPN(true);
    }
  };
  window.addEventListener('focus', onWindowFocus);

  // ── Internet Tunnels (Pure-Go Pinggy.io + Signed CLI playit.gg) ─────────
  let selectedProvider =
    tunnel.running && (tunnel.provider === 'pinggy' || tunnel.provider === 'playit')
      ? tunnel.provider
      : tunnel.provider === 'playit'
        ? 'playit'
        : 'pinggy';

  const tunnelBody = el('div', { style: 'display:flex;flex-direction:column;gap:12px;' });

  const providerDefs: Array<{ id: string; titleKey: string; subKey: string; tagKey: string }> = [
    { id: 'pinggy', titleKey: 'network.provPinggyTitle', subKey: 'network.provPinggySub', tagKey: 'network.provTagZeroDownload' },
    { id: 'playit', titleKey: 'network.provPlayitTitle', subKey: 'network.provPlayitSub', tagKey: 'network.provTagFixedDomain' },
  ];

  const refreshProviders = async () => {
    try {
      providers = (await ListTunnelProviders()) || [];
    } catch {
      // keep previous list
    }
  };

  const renderTunnel = (ts: model.TunnelStatus) => {
    const wasRunning = tunnel.running;
    tunnel = ts;
    if (!wasRunning && ts.running && (ts.provider === 'pinggy' || ts.provider === 'playit')) {
      selectedProvider = ts.provider;
    }
    clearChildren(tunnelBody);

    const providerGrid = el('div', { className: 'tunnel-provider-grid tunnel-provider-grid-2' });
    for (const def of providerDefs) {
      const info = providers.find((p) => p.id === def.id);
      const isSelected = selectedProvider === def.id;
      const isRunningHere = ts.running && ts.provider === def.id;

      let stateText = t('network.tunnelNotInstalled');
      let stateCls = 'badge-warn';
      if (isRunningHere) {
        stateText = t('network.tunnelActive');
        stateCls = 'badge-ok';
      } else if (info?.needsReinstall) {
        stateText = t('network.tunnelNeedsRepair');
        stateCls = 'badge-warn';
      } else if (def.id === 'pinggy' || info?.installed) {
        stateText = def.id === 'pinggy' ? t('network.tunnelBuiltIn') : t('network.tunnelInstalled');
        stateCls = 'badge-neutral';
      }

      const cardBtn = el(
        'button',
        { type: 'button', className: `tunnel-provider-card${isSelected ? ' selected' : ''}${isRunningHere ? ' running' : ''}` },
        el(
          'div',
          { className: 'tunnel-provider-head' },
          el('span', { className: 'tunnel-provider-name' }, t(def.titleKey)),
          el('span', { className: `badge ${stateCls}` }, stateText),
        ),
        el('div', { className: 'tunnel-provider-desc' }, t(def.subKey)),
        el('span', { className: 'badge badge-neutral tunnel-provider-tag' }, t(def.tagKey)),
      );
      cardBtn.addEventListener('click', () => {
        selectedProvider = def.id;
        renderTunnel(tunnel);
      });
      providerGrid.appendChild(cardBtn);
    }
    tunnelBody.appendChild(providerGrid);

    const pInfo = providers.find((p) => p.id === selectedProvider);
    const isRunningSelected = ts.running && ts.provider === selectedProvider;
    const isOtherRunning = ts.running && Boolean(ts.provider) && ts.provider !== selectedProvider;
    const isStatusForSelected = ts.provider === selectedProvider || isRunningSelected;

    const actions = el('div', { className: 'input-row' });

    if (isRunningSelected) {
      const stopBtn = el('button', { className: 'btn btn-danger btn-sm' }, icon('stop', 12), t('network.tunnelStopBtn')) as HTMLButtonElement;
      stopBtn.addEventListener('click', async () => {
        stopBtn.disabled = true;
        try {
          await StopTunnel();
          showToast(t('network.tunnelStoppedToast'), 'info');
          renderTunnel(await GetTunnelStatus());
        } catch (err) {
          showToast(errorMessage(err), 'error');
          stopBtn.disabled = false;
        }
      });
      actions.appendChild(stopBtn);
    } else if (selectedProvider === 'playit' && pInfo?.needsReinstall) {
      const repairBtn = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('download', 13),
        t('network.tunnelRepairBtn'),
      ) as HTMLButtonElement;
      repairBtn.addEventListener('click', async () => {
        repairBtn.disabled = true;
        repairBtn.textContent = t('network.tunnelDownloading');
        try {
          await InstallTunnelProvider('playit');
          await refreshProviders();
          showToast(t('network.tunnelInstalledProviderToast', { provider: 'playit.gg' }), 'success');
          renderTunnel(await GetTunnelStatus());
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
          renderTunnel(tunnel);
        }
      });
      actions.appendChild(repairBtn);
    } else if (selectedProvider === 'playit' && pInfo && !pInfo.installed) {
      const dlBtn = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('download', 13),
        t('network.tunnelInstallBtn', { provider: 'playit.gg' }),
      ) as HTMLButtonElement;
      dlBtn.addEventListener('click', async () => {
        dlBtn.disabled = true;
        dlBtn.textContent = t('network.tunnelDownloading');
        try {
          await InstallTunnelProvider('playit');
          await refreshProviders();
          showToast(t('network.tunnelInstalledProviderToast', { provider: 'playit.gg' }), 'success');
          renderTunnel(await GetTunnelStatus());
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
          renderTunnel(tunnel);
        }
      });
      actions.appendChild(dlBtn);
    } else {
      const startBtn = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('play', 13),
        t('network.tunnelStartProviderBtn', { provider: providerDisplayName(selectedProvider), port: activePort }),
      ) as HTMLButtonElement;
      startBtn.addEventListener('click', async () => {
        startBtn.disabled = true;
        try {
          await StartTunnel(selectedProvider, inst.id);
          await refreshProviders();
          showToast(t('network.tunnelStartedProviderToast', { provider: providerDisplayName(selectedProvider) }), 'info');
          renderTunnel(await GetTunnelStatus());
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
          startBtn.disabled = false;
        }
      });
      actions.appendChild(startBtn);

      if (selectedProvider === 'playit') {
        const resetBtn = el(
          'button',
          { className: 'btn btn-ghost btn-sm', title: t('network.tunnelResetLinkTip') },
          icon('restart', 13),
          t('network.tunnelResetLinkBtn'),
        ) as HTMLButtonElement;
        resetBtn.addEventListener('click', async () => {
          resetBtn.disabled = true;
          try {
            await ResetPlayitLink();
            showToast(t('network.tunnelResetLinkToast'), 'info', 4500);
            renderTunnel(await GetTunnelStatus());
          } catch (err) {
            showToast(errorMessage(err), 'error');
            resetBtn.disabled = false;
          }
        });
        actions.appendChild(resetBtn);
      }
    }

    const activeStatusText = isStatusForSelected && ts.statusMessage ? ts.statusMessage : pInfo?.detail || t('network.tunnelDefaultMsg');
    const statusBadge = el(
      'span',
      {
        className: `badge ${
          isRunningSelected
            ? 'badge-ok'
            : pInfo?.needsReinstall
              ? 'badge-warn'
              : selectedProvider === 'pinggy' || pInfo?.installed
                ? 'badge-neutral'
                : 'badge-warn'
        }`,
      },
      isRunningSelected
        ? t('network.tunnelActive')
        : pInfo?.needsReinstall
          ? t('network.tunnelNeedsRepair')
          : selectedProvider === 'pinggy'
            ? t('network.tunnelBuiltIn')
            : pInfo?.installed
              ? t('network.tunnelInstalled')
              : t('network.tunnelNotInstalled'),
    );

    tunnelBody.appendChild(
      el(
        'div',
        { className: 'card-header' },
        el('div', { className: 'input-row' }, statusBadge, el('span', { className: 'field-hint' }, activeStatusText)),
        actions,
      ),
    );

    if (isRunningSelected) {
      const boundPort = ts.port || activePort;
      const boundName = ts.serverName || inst.name;
      const connSuffix = ts.activeConns > 0 ? ` · ${t('network.tunnelActiveConns', { count: ts.activeConns })}` : '';
      const serverStateText = ts.serverListening
        ? t('network.tunnelLinkedReady', { server: boundName, port: boundPort }) + connSuffix
        : t('network.tunnelLinkedStopped', { server: boundName, port: boundPort });
      tunnelBody.appendChild(
        el(
          'div',
          { className: `alert ${ts.serverListening ? 'alert-ok' : 'alert-warn'}` },
          el('span', {}, serverStateText),
        ),
      );
    }

    if (selectedProvider === 'playit') {
      const localTarget = `127.0.0.1:${activePort}`;
      const copyTargetBtn = el('button', { type: 'button', className: 'addr-chip' }, icon('copy', 12), localTarget);
      copyTargetBtn.addEventListener('click', async () => {
        await copyToClipboard(localTarget);
        showToast(t('common.copied', { value: localTarget }), 'success', 2000);
      });
      const panelBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('network.playitPanelBtn'));
      panelBtn.addEventListener('click', () => OpenExternalURL('https://playit.gg/account/tunnels'));
      tunnelBody.appendChild(
        el(
          'div',
          { className: 'alert alert-warn' },
          el('span', {}, t('network.playitPortBedrockNote', { port: activePort })),
          el('div', { className: 'input-row' }, copyTargetBtn, panelBtn),
        ),
      );
    } else if (netInfo.geyserDetected) {
      tunnelBody.appendChild(el('div', { className: 'alert alert-warn' }, el('span', {}, t('network.tcpOnlyBedrockNote'))));
    }

    if (selectedProvider === 'playit' && pInfo?.needsReinstall) {
      tunnelBody.appendChild(el('div', { className: 'alert alert-warn' }, el('span', {}, t('network.tunnelRepairHint'))));
    }

    if (isOtherRunning) {
      const stopOtherBtn = el('button', { className: 'btn btn-danger-outline btn-sm' }, t('network.tunnelStopBtn'));
      stopOtherBtn.addEventListener('click', async () => {
        await StopTunnel();
        showToast(t('network.tunnelStoppedToast'), 'info');
        renderTunnel(await GetTunnelStatus());
      });
      tunnelBody.appendChild(
        el(
          'div',
          { className: 'alert alert-warn' },
          el('span', {}, t('network.tunnelOtherRunning', { provider: providerDisplayName(ts.provider) })),
          stopOtherBtn,
        ),
      );
    }

    if (isStatusForSelected && ts.hint) {
      tunnelBody.appendChild(el('div', { className: 'alert alert-warn' }, el('span', {}, ts.hint)));
    }

    if (isStatusForSelected && ts.claimUrl) {
      const claimBtn = el('button', { className: 'btn btn-primary btn-sm' }, t('network.tunnelClaimBtn'));
      claimBtn.addEventListener('click', () => OpenExternalURL(ts.claimUrl));
      tunnelBody.appendChild(el('div', { className: 'alert alert-warn' }, el('span', {}, t('network.tunnelClaimInfo')), claimBtn));
    }

    if (ts.publicAddress && (isStatusForSelected || ts.running)) {
      const copyPub = el('button', { className: 'addr-chip' }, icon('copy', 12), ts.publicAddress);
      copyPub.addEventListener('click', async () => {
        await copyToClipboard(ts.publicAddress);
        showToast(t('network.tunnelPublicCopied', { addr: ts.publicAddress }), 'success');
      });
      tunnelBody.appendChild(
        el(
          'div',
          { className: 'alert alert-ok' },
          el('span', {}, `${t('network.tunnelPublicLabel')} (${providerDisplayName(ts.provider)})`),
          copyPub,
        ),
      );
    }

    if (isStatusForSelected && ts.recentLogs && ts.recentLogs.length > 0) {
      const logPre = el('pre', { className: 'tunnel-log-box' }, ts.recentLogs.join('\n'));
      tunnelBody.appendChild(
        el(
          'details',
          { className: 'collapsible-box' },
          el(
            'summary',
            {},
            el('span', {}, t('network.tunnelLogsTitle', { count: ts.recentLogs.length })),
            el('span', { className: 'field-hint' }, '▾'),
          ),
          el('div', { className: 'collapsible-content' }, logPre),
        ),
      );
    }
  };
  renderTunnel(tunnel);

  const tunnelCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('sparkles', 14), t('network.tunnelMultiTitle'))),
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

  const toggleWebhookVisBtn = el(
    'button',
    {
      type: 'button',
      className: 'btn btn-sm',
      title: 'Mostrar / ocultar URL',
    },
    '👁',
  );
  toggleWebhookVisBtn.addEventListener('click', () => {
    webhookInput.type = webhookInput.type === 'password' ? 'text' : 'password';
  });

  const notifyStartChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyStartStop) }) as HTMLInputElement;
  const notifyCrashChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyCrash) }) as HTMLInputElement;
  const notifyBakChk = el('input', { type: 'checkbox', checked: Boolean(auto.notifyBackup) }) as HTMLInputElement;

  const discordBotNameInput = el('input', {
    type: 'text',
    className: 'input',
    maxlength: '80',
    value: auto.discordUsername || '',
    placeholder: 'CraftDeck Server Manager',
  }) as HTMLInputElement;
  const discordAvatarInput = el('input', {
    type: 'text',
    className: 'input',
    value: auto.discordAvatarUrl || '',
    placeholder: 'https://...',
  }) as HTMLInputElement;

  let discordColorHex = auto.discordColorHex || '';
  const discordColorReset = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('settings.accentReset'));
  discordColorReset.style.display = discordColorHex ? 'inline-flex' : 'none';
  const discordColorPicker = createColorPicker({
    value: discordColorHex,
    fallbackHex: '#22c55e',
    autoLabel: t('settings.accentAuto'),
    onChange: (hex) => {
      discordColorHex = hex;
      discordColorReset.style.display = 'inline-flex';
    },
  });
  discordColorReset.addEventListener('click', () => {
    discordColorHex = '';
    discordColorPicker.setValue('');
    discordColorReset.style.display = 'none';
  });

  const msgStartInput = el('input', {
    type: 'text',
    className: 'input',
    value: auto.msgStart || '',
    placeholder: 'Tipo: **{type} {version}** · Puerto: `{port}`',
  }) as HTMLInputElement;
  const msgStopInput = el('input', {
    type: 'text',
    className: 'input',
    value: auto.msgStop || '',
    placeholder: 'El servidor {server} se detuvo correctamente.',
  }) as HTMLInputElement;
  const msgCrashInput = el('input', {
    type: 'text',
    className: 'input',
    value: auto.msgCrash || '',
    placeholder: 'Error en {server}: `{error}`',
  }) as HTMLInputElement;
  const msgBackupInput = el('input', {
    type: 'text',
    className: 'input',
    value: auto.msgBackup || '',
    placeholder: 'Archivo: `{file}` ({size})',
  }) as HTMLInputElement;

  const testWebhookBtn = el('button', { className: 'btn btn-sm' }, icon('bell', 13), t('network.testWebhookBtn')) as HTMLButtonElement;
  testWebhookBtn.addEventListener('click', async () => {
    testWebhookBtn.disabled = true;
    try {
      await TestDiscordWebhook(
        webhookInput.value,
        inst.name,
        discordBotNameInput.value.trim(),
        discordAvatarInput.value.trim(),
        discordColorHex,
      );
      showToast(t('network.testWebhookToast'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    } finally {
      testWebhookBtn.disabled = false;
    }
  });

  const saveAutoBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('network.saveAutoBtn')) as HTMLButtonElement;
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
        discordUsername: discordBotNameInput.value.trim(),
        discordAvatarUrl: discordAvatarInput.value.trim(),
        discordColorHex,
        msgStart: msgStartInput.value.trim(),
        msgStop: msgStopInput.value.trim(),
        msgCrash: msgCrashInput.value.trim(),
        msgBackup: msgBackupInput.value.trim(),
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

  const discordCustomize = el(
    'details',
    { className: 'collapsible-box' },
    el('summary', {}, el('span', {}, t('network.discordCustomizeTitle')), el('span', { className: 'field-hint' }, '▾')),
    el(
      'div',
      { className: 'collapsible-content' },
      el(
        'div',
        { className: 'grid-2' },
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordBotNameLabel')), discordBotNameInput),
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordAvatarLabel')), discordAvatarInput),
      ),
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('network.discordColorLabel')),
        el('div', { className: 'accent-picker-row' }, discordColorPicker.element, discordColorReset),
      ),
      el('span', { className: 'field-hint' }, t('network.discordVarsHint')),
      el(
        'div',
        { className: 'grid-2' },
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordMsgStart')), msgStartInput),
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordMsgStop')), msgStopInput),
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordMsgCrash')), msgCrashInput),
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('network.discordMsgBackup')), msgBackupInput),
      ),
    ),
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
    discordCustomize,
  );

  const subTabBar = el('div', { className: 'settings-tabs' });
  const subTabPane = el('div', { style: 'display:flex;flex-direction:column;gap:14px;' });

  const makeSoonTile = (ico: 'globe' | 'users' | 'sparkles' | 'shield' | 'refresh' | 'cpu', titleKey: string, descKey: string) =>
    el(
      'div',
      { className: 'connect-soon-tile' },
      el('div', { className: 'connect-soon-tile-icon' }, icon(ico, 17)),
      el(
        'div',
        { className: 'connect-soon-tile-body' },
        el('div', { className: 'connect-soon-tile-title' }, t(titleKey)),
        el('div', { className: 'connect-soon-tile-desc' }, t(descKey)),
      ),
    );

  const connectComingSoonCard = el(
    'div',
    { className: 'card connect-soon-card' },
    el(
      'div',
      { className: 'connect-soon-head' },
      el(
        'div',
        { className: 'connect-soon-title-row' },
        el('div', { className: 'connect-soon-hero-icon' }, icon('globe', 20)),
        el(
          'div',
          {},
          el('h3', { className: 'connect-soon-title' }, t('network.subTabConnect')),
          el('span', { className: 'badge badge-warn' }, t('connectSoon.badge')),
        ),
      ),
    ),
    el('p', { className: 'connect-soon-intro' }, t('connectSoon.intro')),
    el(
      'div',
      { className: 'connect-soon-grid' },
      makeSoonTile('users', 'connectSoon.feat1Title', 'connectSoon.feat1Desc'),
      makeSoonTile('globe', 'connectSoon.feat2Title', 'connectSoon.feat2Desc'),
      makeSoonTile('sparkles', 'connectSoon.feat3Title', 'connectSoon.feat3Desc'),
      makeSoonTile('shield', 'connectSoon.feat4Title', 'connectSoon.feat4Desc'),
      makeSoonTile('refresh', 'connectSoon.feat5Title', 'connectSoon.feat5Desc'),
      makeSoonTile('cpu', 'connectSoon.feat6Title', 'connectSoon.feat6Desc'),
    ),
    el(
      'div',
      { className: 'connect-soon-footer' },
      el('span', { className: 'connect-soon-dot' }),
      el('span', {}, t('connectSoon.statusFooter')),
    ),
  );

  const subDefs: Array<{ id: NetSubTab; ico: 'globe' | 'shield' | 'sparkles' | 'bell'; labelKey: string }> = connectLabEnabled
    ? [
        { id: 'connect', ico: 'globe', labelKey: 'network.subTabConnect' },
        { id: 'vpn', ico: 'shield', labelKey: 'network.subTabVpn' },
        ...(showLegacyTunnels ? [{ id: 'tunnel' as NetSubTab, ico: 'sparkles' as const, labelKey: 'network.subTabTunnelLegacy' }] : []),
        { id: 'auto', ico: 'bell', labelKey: 'network.subTabAuto' },
      ]
    : [
        { id: 'vpn', ico: 'shield', labelKey: 'network.subTabVpn' },
        { id: 'tunnel', ico: 'sparkles', labelKey: 'network.subTabTunnel' },
        { id: 'auto', ico: 'bell', labelKey: 'network.subTabAuto' },
        { id: 'connect', ico: 'globe', labelKey: 'network.subTabConnect' },
      ];
  const subBtns = new Map<NetSubTab, HTMLButtonElement>();

  const ensureConnectMounted = () => {
    if (!connectLabEnabled || connectMounted) return;
    connectMounted = true;
    void mountConnectSection(connectHost, inst, (updated) => {
      inst = updated;
      onUpdated(updated);
    }).then((h) => {
      connectHandle = h;
    });
  };

  const renderSubTab = () => {
    subBtns.forEach((btn, id) => btn.classList.toggle('active', id === activeSubTab));
    clearChildren(subTabPane);
    if (activeSubTab === 'connect') {
      if (connectLabEnabled) {
        subTabPane.append(connectHost);
        ensureConnectMounted();
      } else {
        subTabPane.append(connectComingSoonCard);
      }
    } else if (activeSubTab === 'vpn') {
      subTabPane.append(lanCard, vpnCard);
    } else if (activeSubTab === 'tunnel') {
      subTabPane.append(tunnelCard);
    } else {
      subTabPane.append(autoCard);
    }
  };

  for (const sd of subDefs) {
    const b = el(
      'button',
      { type: 'button', className: `settings-tab-btn${activeSubTab === sd.id ? ' active' : ''}` },
      icon(sd.ico, 14),
      t(sd.labelKey),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      if (activeSubTab === sd.id) return;
      activeSubTab = sd.id;
      renderSubTab();
    });
    subBtns.set(sd.id, b);
    subTabBar.appendChild(b);
  }

  renderSubTab();
  container.append(subTabBar, subTabPane);

  // Progressive non-blocking load of VPN overview & tunnel providers so the tab paints in <30ms
  Promise.all([
    GetVPNOverview(inst.id).catch(() => null),
    ListTunnelProviders().catch(() => [] as model.TunnelProviderInfo[]),
  ]).then(([ov, provs]) => {
    if (!container.isConnected) return;
    vpnLoading = false;
    vpnOverview = ov;
    providers = provs || [];
    renderVPN();
    renderTunnel(tunnel);
  });

  return {
    updateTunnel: (ts) => {
      renderTunnel(ts);
    },
    updateConnect: (ev) => {
      connectHandle?.onEvent(ev);
    },
  };
}
