// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
//
// CraftDeck is free software: you can redistribute it and/or modify it under
// the terms of the GNU General Public License as published by the Free Software
// Foundation, either version 3 of the License, or (at your option) any later
// version. See LICENSE and TRADEMARK.md for terms and reserved brand assets.

import './styles/app.css';

import {
  BrowseDirectory,
  CheckAppUpdate,
  DeleteServer,
  DetectJavaInstallations,
  GetAllCustomMedia,
  GetAllStatuses,
  GetAppSettings,
  GetConsoleHistory,
  GetSystemInfo,
  GetTunnelStatus,
  ImportServer,
  InstallPortableJava,
  ListServers,
  OpenExternalURL,
  OpenServerFolder,
  RestartServer,
  StartServer,
  StopServer,
  UpdateServerConfig,
} from '../wailsjs/go/main/App';
import { model } from '../wailsjs/go/models';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { mountAddonsTab } from './components/addonsTab';
import { AssistantDrawerHandle, mountAssistantDrawer } from './components/assistantDrawer';
import { mountConfigTab } from './components/configTab';
import { ConsoleTabHandle, MetricHistory, mountConsoleTab } from './components/consoleTab';
import { renderHomeView } from './components/homeView';
import { mountNetworkAutoTab, NetworkTabHandle } from './components/networkAutoTab';
import { mountPlayersTab } from './components/playersTab';
import { openSettingsModal } from './components/settingsModal';
import { renderSidebar } from './components/sidebar';
import { showConfirmDialog, showPromptDialog, showToast, ToastType } from './components/toast';
import { CreateWizardOptions, openCreateWizard } from './components/wizard';
import { mountWorldsFilesTab } from './components/worldsFilesTab';
import { setLanguage, t } from './i18n';
import { clearChildren, copyToClipboard, el, errorMessage, getServerTypeMeta, isPluginServerType } from './utils/dom';
import { createServerEmblem, createServerVisual, defaultIconForType, icon, SERVER_ICONS, UIIconName } from './utils/icons';
import { playEventSound } from './utils/sounds';
import { applyAppearance, resolveWallpaperUrl } from './utils/theme';

type ActiveTab = 'console' | 'addons' | 'worlds' | 'players' | 'network' | 'config';

interface ConsoleEventPayload {
  serverId: string;
  lines: model.ConsoleLine[];
}

const MAX_METRIC_SAMPLES = 28;
let diagDebounceTimer: number | null = null;

const state = {
  servers: [] as model.ServerInstance[],
  statuses: {} as Record<string, model.ServerStatus>,
  metrics: {} as Record<string, MetricHistory>,
  javaList: [] as model.JavaInstallation[],
  media: {} as Record<string, string>,
  settings: new model.AppSettings({ language: 'es', theme: 'emerald', minimizeToTray: true, checkUpdates: true }),
  sysInfo: new model.SystemInfo({ appVersion: '4.1.1', totalRamMB: 8192, recommendedMaxMB: 6144, defaultBaseDir: '' }),
  appUpdate: null as model.AppUpdateInfo | null,
  selectedId: null as string | null,
  activeTab: 'console' as ActiveTab,
  pendingAddonSearch: '',
  pendingScrollToDataPacks: false,
  consoleHandle: null as ConsoleTabHandle | null,
  networkHandle: null as NetworkTabHandle | null,
  tunnel: null as model.TunnelStatus | null,
};

let sidebarEl: HTMLElement;
let workspaceEl: HTMLElement;
let headerControlsEl: HTMLElement | null = null;
let headerTunnelChipHost: HTMLElement | null = null;
let tabBodyEl: HTMLElement | null = null;
let assistantDrawer: AssistantDrawerHandle | null = null;

function syncAssistantContext() {
  if (!assistantDrawer) return;
  const inst = getSelectedServer();
  assistantDrawer.updateContext({
    serverId: inst ? inst.id : null,
    serverName: inst ? inst.name : '',
    activeTab: inst ? state.activeTab : 'home',
    language: state.settings.language || 'es',
  });
}

function openGlobalSettings(initialTab: 'general' | 'appearance' | 'java' | 'assistant' = 'general') {
  openSettingsModal(
    state.settings,
    state.media,
    state.javaList,
    state.sysInfo.appVersion || '4.1.1',
    (next) => {
      state.settings = next;
      applyAppearance(state.settings, state.media);
      redrawSidebar();
      renderWorkspace();
      syncAssistantContext();
      void assistantDrawer?.refreshStatus();
    },
    (nextMedia) => {
      state.media = nextMedia;
      applyAppearance(state.settings, state.media);
      redrawSidebar();
      renderWorkspace();
    },
    (nextJdks) => {
      state.javaList = nextJdks;
      redrawSidebar();
    },
    initialTab,
    state.sysInfo.traySupported !== false,
  );
}

function getSelectedServer(): model.ServerInstance | null {
  if (!state.selectedId) return null;
  return state.servers.find((s) => s.id === state.selectedId) || null;
}

function getStatusFor(id: string, allocMB = 2048): model.ServerStatus {
  return (
    state.statuses[id] ||
    new model.ServerStatus({
      serverId: id,
      running: false,
      stopping: false,
      pid: 0,
      uptimeSec: 0,
      uptimeDisplay: '-',
      cpuPercent: 0,
      memoryUsedMB: 0,
      memoryAllocMB: allocMB,
      players: [],
      playerCount: 0,
      exitMessage: '',
    })
  );
}

function getMetricHistory(id: string): MetricHistory {
  if (!state.metrics[id]) {
    state.metrics[id] = { ram: [0, 0], cpu: [0, 0] };
  }
  return state.metrics[id];
}

function pushMetricSample(st: model.ServerStatus) {
  const h = getMetricHistory(st.serverId);
  if (!st.running) {
    h.ram = [0, 0];
    h.cpu = [0, 0];
    return;
  }
  h.ram.push(st.memoryUsedMB || 0);
  h.cpu.push(st.cpuPercent || 0);
  if (h.ram.length > MAX_METRIC_SAMPLES) h.ram.shift();
  if (h.cpu.length > MAX_METRIC_SAMPLES) h.cpu.shift();
}

function redrawSidebar() {
  renderSidebar(
    sidebarEl,
    state.servers,
    state.statuses,
    state.selectedId,
    state.javaList,
    state.sysInfo,
    state.settings,
    state.media,
    {
      onGoHome: () => {
        if (state.selectedId === null) return;
        state.selectedId = null;
        redrawSidebar();
        renderWorkspace();
        syncAssistantContext();
      },
      onSelect: (id) => {
        if (state.selectedId === id) return;
        state.selectedId = id;
        state.activeTab = 'console';
        redrawSidebar();
        renderWorkspace();
        syncAssistantContext();
      },
      onNewServer: () => handleNewServer(),
      onImportServer: handleImportServer,
      onToggleAssistant: () => {
        syncAssistantContext();
        assistantDrawer?.toggle();
      },
      onOpenSettings: (initialTab = 'general') => openGlobalSettings(initialTab),
    },
  );
}

function handleNewServer(opts?: CreateWizardOptions) {
  openCreateWizard(
    state.sysInfo,
    async (created) => {
      state.servers.push(created);
      state.javaList = (await DetectJavaInstallations().catch(() => state.javaList)) || state.javaList;
      state.selectedId = created.id;
      state.activeTab = 'console';
      redrawSidebar();
      renderWorkspace();
    },
    opts,
  );
}

async function handleImportServer() {
  try {
    const dir = await BrowseDirectory(t('header.importDialogTitle'), state.sysInfo.defaultBaseDir);
    if (!dir) return;
    const baseName = dir.split(/[\\/]/).filter(Boolean).pop() || t('header.importDefaultName');
    const promptRes = await showPromptDialog({
      title: t('header.importModalTitle'),
      label: t('header.importNameLabel'),
      initialValue: baseName,
      confirmText: t('nav.import'),
    });
    if (!promptRes) return;
    const imported = await ImportServer(promptRes.value, dir);
    state.servers.push(imported);
    state.selectedId = imported.id;
    state.activeTab = 'console';
    showToast(t('header.importSuccess', { name: imported.name }), 'success');
    redrawSidebar();
    renderWorkspace();
  } catch (err) {
    showToast(errorMessage(err), 'error', 5000);
  }
}

function openQuickIconModal(inst: model.ServerInstance) {
  const backdrop = el('div', { className: 'modal-backdrop' });
  let chosen = inst.icon || defaultIconForType(inst.type);

  const grid = el('div', { className: 'icon-picker-grid' });
  const btns = new Map<string, HTMLButtonElement>();
  for (const ic of SERVER_ICONS) {
    const b = el(
      'button',
      { className: `icon-choice${ic.key === chosen ? ' active' : ''}` },
      createServerEmblem(ic.key, inst.type, 36),
      el('span', {}, t(`icons.${ic.key}`)),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      chosen = ic.key;
      btns.forEach((btn, k) => btn.classList.toggle('active', k === ic.key));
    });
    btns.set(ic.key, b);
    grid.appendChild(b);
  }

  const close = () => backdrop.remove();
  const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel'));
  cancelBtn.addEventListener('click', close);

  const saveBtn = el('button', { className: 'btn btn-primary' }, t('header.applyIcon'));
  saveBtn.addEventListener('click', async () => {
    try {
      const updated = await UpdateServerConfig(new model.ServerInstance({ ...inst, icon: chosen, customIcon: '' }));
      const idx = state.servers.findIndex((s) => s.id === updated.id);
      if (idx >= 0) state.servers[idx] = updated;
      showToast(t('header.iconUpdated'), 'success');
      close();
      redrawSidebar();
      renderWorkspace();
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop) close();
  });

  const modal = el(
    'div',
    { className: 'modal modal-sm' },
    el('div', { className: 'modal-header' }, el('h3', {}, t('header.changeIconTitle', { name: inst.name }))),
    el('div', { className: 'modal-body' }, grid),
    el('div', { className: 'modal-footer' }, cancelBtn, saveBtn),
  );
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);
}

function renderHeaderControls(inst: model.ServerInstance) {
  if (!headerControlsEl) return;
  clearChildren(headerControlsEl);

  const st = getStatusFor(inst.id, inst.memoryMB);

  const openFolderBtn = el('button', { className: 'btn btn-ghost btn-sm' }, icon('folder', 14), t('header.folderBtn'));
  openFolderBtn.addEventListener('click', async () => {
    try {
      await OpenServerFolder(inst.id);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  if (!st.running) {
    const startBtn = el('button', { className: 'btn btn-primary btn-lg' }, icon('play', 14), t('header.startBtn')) as HTMLButtonElement;
    startBtn.addEventListener('click', async () => {
      startBtn.disabled = true;
      startBtn.textContent = t('status.starting');
      try {
        await StartServer(inst.id);
        showToast(t('header.startingToast', { name: inst.name }), 'info');
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
        startBtn.disabled = false;
        renderHeaderControls(inst);
      }
    });
    headerControlsEl.append(openFolderBtn, startBtn);
  } else {
    const restartBtn = el('button', { className: 'btn', disabled: st.stopping }, icon('restart', 14), t('header.restartBtn')) as HTMLButtonElement;
    restartBtn.addEventListener('click', async () => {
      restartBtn.disabled = true;
      showToast(t('header.restartingToast', { name: inst.name }), 'info');
      try {
        await RestartServer(inst.id);
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const stopBtn = el(
      'button',
      { className: 'btn btn-danger', disabled: st.stopping },
      icon('stop', 13),
      st.stopping ? t('status.stopping') : t('header.stopBtn'),
    ) as HTMLButtonElement;
    stopBtn.addEventListener('click', async () => {
      stopBtn.disabled = true;
      stopBtn.textContent = t('status.stopping');
      try {
        await StopServer(inst.id, false);
        showToast(t('header.stoppedToast', { name: inst.name }), 'info');
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const killBtn = el(
      'button',
      { className: 'btn btn-danger-outline btn-sm', title: t('header.forceTooltip') },
      icon('bolt', 13),
      t('header.forceBtn'),
    ) as HTMLButtonElement;
    killBtn.addEventListener('click', async () => {
      const ok = await showConfirmDialog({
        title: t('header.forceTitle'),
        message: t('header.forceMsg'),
        confirmText: t('header.forceConfirm'),
        danger: true,
      });
      if (!ok.confirmed) return;
      try {
        await StopServer(inst.id, true);
        showToast(t('header.killedToast'), 'warn');
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    headerControlsEl.append(openFolderBtn, restartBtn, stopBtn, killBtn);
  }
}

async function handleDiagnosticAction(inst: model.ServerInstance, issue: model.DiagnosticIssue) {
  switch (issue.actionType) {
    case 'change_port':
    case 'increase_ram':
      state.activeTab = 'config';
      renderWorkspace();
      break;
    case 'open_addons':
      state.pendingAddonSearch = issue.actionValue || '';
      state.activeTab = 'addons';
      renderWorkspace();
      break;
    case 'install_java': {
      const major = Number(issue.actionValue) || 21;
      try {
        state.javaList = await DetectJavaInstallations();
        const exactManaged = state.javaList.find((j) => j.majorVersion === major && j.isManaged);
        const exactAny = state.javaList.find((j) => j.majorVersion === major);
        const higherCompat = state.javaList
          .filter((j) => j.majorVersion > major)
          .sort((a, b) => a.majorVersion - b.majorVersion)[0];
        const existing = exactManaged || exactAny || higherCompat;

        let targetJava: model.JavaInstallation;
        let reusedExisting = false;
        if (existing) {
          targetJava = existing;
          reusedExisting = true;
        } else {
          showToast(t('console.installingJavaDiag', { major }), 'info', 4000);
          targetJava = await InstallPortableJava(major);
          state.javaList = await DetectJavaInstallations();
        }

        const updated = await UpdateServerConfig(
          new model.ServerInstance({
            ...inst,
            javaPath: targetJava.path,
          }),
        );
        const idx = state.servers.findIndex((s) => s.id === updated.id);
        if (idx >= 0) {
          state.servers[idx] = updated;
        }
        redrawSidebar();
        state.consoleHandle?.refreshDiagnostics();
        showToast(
          reusedExisting
            ? t('console.assignedJavaDiag', { major: targetJava.majorVersion || major })
            : t('console.installedJavaDiag', { major: targetJava.majorVersion || major }),
          'success',
          5000,
        );
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
      }
      break;
    }
    case 'accept_eula':
      await StartServer(inst.id).catch((err) => showToast(errorMessage(err), 'error'));
      break;
  }
}

let tabMountSeq = 0;

async function renderActiveTab(inst: model.ServerInstance) {
  if (!tabBodyEl) return;
  const seq = ++tabMountSeq;
  const mountHost = el('div', { style: 'display:contents;' });
  clearChildren(tabBodyEl);
  tabBodyEl.appendChild(mountHost);

  state.consoleHandle = null;
  state.networkHandle = null;
  const st = getStatusFor(inst.id, inst.memoryMB);

  if (state.activeTab === 'console') {
    const history = (await GetConsoleHistory(inst.id).catch(() => [])) || [];
    if (seq !== tabMountSeq || state.selectedId !== inst.id || state.activeTab !== 'console') return;
    state.consoleHandle = mountConsoleTab(mountHost, inst, state.settings, st, getMetricHistory(inst.id), history, {
      onAction: (issue) => handleDiagnosticAction(inst, issue),
      onServerUpdated: (updated) => {
        const idx = state.servers.findIndex((s) => s.id === updated.id);
        if (idx >= 0) state.servers[idx] = updated;
      },
      onSettingsUpdated: (next) => {
        state.settings = next;
      },
    });
  } else if (state.activeTab === 'addons') {
    const q = state.pendingAddonSearch;
    state.pendingAddonSearch = '';
    await mountAddonsTab(
      mountHost,
      inst,
      q,
      () => {
        state.activeTab = 'worlds';
        state.pendingScrollToDataPacks = true;
        renderWorkspace();
      },
      (mpOpts) => {
        handleNewServer({
          initialMode: 'modpack',
          initialModpackSource: mpOpts.source,
          initialModpackQuery: mpOpts.query,
        });
      },
    );
  } else if (state.activeTab === 'worlds') {
    await mountWorldsFilesTab(
      mountHost,
      inst,
      state.sysInfo,
      () => getStatusFor(inst.id, inst.memoryMB).running,
      (cloned) => {
        state.servers.push(cloned);
        state.selectedId = cloned.id;
        state.activeTab = 'console';
        redrawSidebar();
        renderWorkspace();
      },
    );
    if (state.pendingScrollToDataPacks && seq === tabMountSeq && state.activeTab === 'worlds') {
      state.pendingScrollToDataPacks = false;
      requestAnimationFrame(() => {
        document.getElementById('world-datapacks-section')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
      });
    }
  } else if (state.activeTab === 'players') {
    await mountPlayersTab(mountHost, inst, st);
  } else if (state.activeTab === 'network') {
    const handle = await mountNetworkAutoTab(
      mountHost,
      inst,
      (updated) => {
        const idx = state.servers.findIndex((s) => s.id === updated.id);
        if (idx >= 0) state.servers[idx] = updated;
      },
      state.sysInfo.platform || 'windows',
    );
    if (seq === tabMountSeq) {
      state.networkHandle = handle;
    }
  } else if (state.activeTab === 'config') {
    await mountConfigTab(
      mountHost,
      inst,
      state.media,
      state.sysInfo,
      state.javaList,
      () => getStatusFor(inst.id, inst.memoryMB).running,
      (updated) => {
        const idx = state.servers.findIndex((s) => s.id === updated.id);
        if (idx >= 0) state.servers[idx] = updated;
        redrawSidebar();
        renderWorkspace();
      },
      (nextMedia) => {
        state.media = nextMedia;
        redrawSidebar();
      },
      async (id, deleteFiles) => {
        try {
          await DeleteServer(id, deleteFiles);
          state.servers = state.servers.filter((s) => s.id !== id);
          delete state.statuses[id];
          delete state.metrics[id];
          state.selectedId = null;
          showToast(t('header.deletedToast'), 'info');
          redrawSidebar();
          renderWorkspace();
        } catch (err) {
          const msg = errorMessage(err);
          if (msg.toLowerCase().includes('no encontrado')) {
            state.servers = (await ListServers().catch(() => state.servers.filter((s) => s.id !== id))) || [];
            delete state.statuses[id];
            delete state.metrics[id];
            state.selectedId = null;
            showToast(t('header.deletedToast'), 'info');
            redrawSidebar();
            renderWorkspace();
            return;
          }
          showToast(msg, 'error');
        }
      },
      (refreshedJdks) => {
        state.javaList = refreshedJdks;
        redrawSidebar();
      },
    );
  }
}

function renderHeaderTunnelChip(inst: model.ServerInstance) {
  if (!headerTunnelChipHost) return;
  clearChildren(headerTunnelChipHost);
  const ts = state.tunnel;
  if (!ts || !ts.running || !ts.publicAddress) return;
  if (ts.serverId && ts.serverId !== inst.id) return;

  const chip = el(
    'button',
    { className: 'addr-chip addr-chip-public', title: t('header.copyPublicTunnelTooltip') },
    icon('globe', 12),
    ts.publicAddress,
  );
  chip.addEventListener('click', async () => {
    await copyToClipboard(ts.publicAddress);
    showToast(t('network.tunnelPublicCopied', { addr: ts.publicAddress }), 'success', 2400);
  });
  headerTunnelChipHost.appendChild(chip);
}

function renderWorkspace() {
  clearChildren(workspaceEl);
  state.consoleHandle = null;
  state.networkHandle = null;
  headerControlsEl = null;
  headerTunnelChipHost = null;
  tabBodyEl = null;

  const inst = getSelectedServer();
  if (!inst) {
    renderHomeView(
      workspaceEl,
      state.servers,
      state.statuses,
      state.javaList,
      state.sysInfo,
      state.settings,
      state.media,
      state.appUpdate,
      (url) => OpenExternalURL(url),
      {
        onOpenServer: (id) => {
          state.selectedId = id;
          state.activeTab = 'console';
          redrawSidebar();
          renderWorkspace();
        },
        onQuickStart: async (srv) => {
          try {
            await StartServer(srv.id);
            showToast(t('header.startingToast', { name: srv.name }), 'info');
          } catch (err) {
            showToast(errorMessage(err), 'error', 5000);
          }
        },
        onQuickStop: async (srv) => {
          try {
            await StopServer(srv.id, false);
            showToast(t('header.stoppingToast', { name: srv.name }), 'info');
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        },
        onNewServer: () => handleNewServer(),
        onImportServer: handleImportServer,
      },
    );
    return;
  }

  const meta = getServerTypeMeta(inst.type);
  headerControlsEl = el('div', { className: 'inst-controls' });

  const iconBtn = el(
    'button',
    { className: 'inst-icon-btn', title: t('header.changeIconTooltip') },
    createServerVisual(inst.customIcon, inst.icon, inst.type, state.media, 50),
    el('span', { className: 'inst-icon-edit-badge' }, icon('palette', 11)),
  );
  iconBtn.addEventListener('click', () => openQuickIconModal(inst));

  const addr = `localhost:${inst.port || 25565}`;
  const addrChip = el('button', { className: 'addr-chip', title: t('header.copyAddrTooltip') }, icon('copy', 12), addr);
  addrChip.addEventListener('click', async () => {
    await copyToClipboard(addr);
    showToast(t('common.addressCopied', { value: addr }), 'success', 2200);
  });

  const pathEl = el('div', { className: 'inst-path', title: t('header.openFolderTooltip') }, icon('folder', 12), inst.dir);
  pathEl.addEventListener('click', () => OpenServerFolder(inst.id).catch(() => {}));
  headerTunnelChipHost = el('span', { style: 'display:contents;' });
  renderHeaderTunnelChip(inst);

  const isPlugins = isPluginServerType(inst.type);
  const isHybrid = inst.type === 'arclight' || inst.type === 'mohist';
  const supportsAddons = inst.type !== 'vanilla' && inst.type !== 'unknown';

  const tabs: Array<{ id: ActiveTab; label: string; ico: UIIconName }> = [
    { id: 'console', label: t('tabs.console'), ico: 'terminal' },
  ];
  if (supportsAddons) {
    const addonsLabel = isHybrid ? t('tabs.modsPlugins') : isPlugins ? t('tabs.plugins') : t('tabs.mods');
    tabs.push({ id: 'addons', label: addonsLabel, ico: 'package' });
  }
  tabs.push(
    { id: 'worlds', label: t('tabs.worlds'), ico: 'archive' },
    { id: 'players', label: t('tabs.players'), ico: 'users' },
    { id: 'network', label: t('tabs.network'), ico: 'globe' },
    { id: 'config', label: t('tabs.config'), ico: 'sliders' },
  );

  if (!supportsAddons && state.activeTab === 'addons') {
    state.activeTab = 'console';
  }

  const tabsBar = el(
    'div',
    { className: 'tabs' },
    ...tabs.map((tItem) => {
      const b = el(
        'button',
        { className: `tab-btn${state.activeTab === tItem.id ? ' active' : ''}` },
        icon(tItem.ico, 15),
        tItem.label,
      );
      b.addEventListener('click', () => {
        if (state.activeTab === tItem.id) return;
        state.activeTab = tItem.id;
        tabsBar.querySelectorAll('.tab-btn').forEach((n) => n.classList.remove('active'));
        b.classList.add('active');
        renderActiveTab(inst);
        syncAssistantContext();
      });
      return b;
    }),
  );

  const headerBannerUrl = resolveWallpaperUrl(inst.customBanner, state.media);
  const headerBannerBg = headerBannerUrl
    ? el('div', { className: 'inst-header-banner-bg', style: `background-image:url("${headerBannerUrl}");` })
    : null;
  const headerTagBadges = (inst.tags || []).slice(0, 4).map((tg) => el('span', { className: 'tag-chip' }, `#${tg}`));

  const header = el(
    'header',
    { className: `inst-header${headerBannerUrl ? ' has-custom-banner' : ''}` },
    headerBannerBg,
    el(
      'div',
      { className: 'inst-header-row' },
      el(
        'div',
        { className: 'inst-identity' },
        iconBtn,
        el(
          'div',
          { className: 'inst-title-block' },
          el(
            'div',
            { className: 'inst-title-line' },
            el('h1', { className: 'inst-title' }, inst.name),
            el('span', { className: `badge ${meta.colorClass}` }, meta.label),
            inst.mcVersion ? el('span', { className: 'badge badge-neutral' }, inst.mcVersion) : null,
            inst.build && inst.build !== 'official'
              ? el('span', { className: 'badge badge-neutral' }, `#${inst.build}`)
              : null,
            ...headerTagBadges,
          ),
          el('div', { className: 'inst-sub-line' }, addrChip, headerTunnelChipHost, pathEl),
        ),
      ),
      headerControlsEl,
    ),
    tabsBar,
  );
  if (inst.accentColor) {
    header.style.borderBottomColor = `${inst.accentColor}66`;
  }

  tabBodyEl = el('div', { className: 'tab-body' });
  workspaceEl.append(header, tabBodyEl);

  renderHeaderControls(inst);
  renderActiveTab(inst);
}

async function bootstrap() {
  const root = document.getElementById('app')!;
  sidebarEl = el('aside', { className: 'sidebar' });
  workspaceEl = el('main', { className: 'workspace' });
  root.appendChild(el('div', { className: 'shell' }, sidebarEl, workspaceEl));

  EventsOn('server:console', (ev: ConsoleEventPayload) => {
    if (ev && ev.serverId === state.selectedId && state.activeTab === 'console' && state.consoleHandle) {
      state.consoleHandle.appendLines(ev.lines || []);
      const hasErr = (ev.lines || []).some((l) => l.level === 'error' || l.level === 'warn');
      if (hasErr && diagDebounceTimer === null) {
        const srvId = ev.serverId;
        diagDebounceTimer = window.setTimeout(() => {
          diagDebounceTimer = null;
          if (state.selectedId === srvId && state.activeTab === 'console' && state.consoleHandle) {
            state.consoleHandle.refreshDiagnostics();
          }
        }, 1500);
      }
    }
  });

  EventsOn('server:status', (st: model.ServerStatus) => {
    if (!st || !st.serverId) return;
    const prev = state.statuses[st.serverId];
    state.statuses[st.serverId] = st;
    pushMetricSample(st);

    const stateChanged =
      !prev || prev.running !== st.running || prev.stopping !== st.stopping || prev.playerCount !== st.playerCount;

    // Optional sound & toast alerts for live server events
    if (prev) {
      const srvName = state.servers.find((s) => s.id === st.serverId)?.name || st.serverId;
      if (!prev.running && st.running && state.settings.notifyOnStart) {
        playEventSound('start', Boolean(state.settings.soundEnabled));
      } else if (st.running && prev.running && st.playerCount > prev.playerCount && state.settings.notifyOnPlayerJoin) {
        playEventSound('join', Boolean(state.settings.soundEnabled));
        const newest = (st.players || []).find((p) => !(prev.players || []).includes(p));
        if (newest) {
          showToast(t('alerts.playerJoined', { player: newest, server: srvName }), 'info', 3200);
        }
      } else if (prev.running && !st.running && !prev.stopping && st.exitMessage && state.settings.notifyOnCrash) {
        playEventSound('crash', Boolean(state.settings.soundEnabled));
      }
    }
    if (stateChanged) {
      redrawSidebar();
      if (state.selectedId === null) {
        renderWorkspace();
      }
    }

    if (st.serverId === state.selectedId) {
      const inst = getSelectedServer();
      if (inst && stateChanged) {
        renderHeaderControls(inst);
      }
      if (state.activeTab === 'console' && state.consoleHandle) {
        state.consoleHandle.updateStatus(st, getMetricHistory(st.serverId));
        if (prev && prev.running && !st.running) {
          state.consoleHandle.refreshDiagnostics();
        }
      } else if (state.activeTab === 'worlds' && prev && prev.running !== st.running && inst) {
        renderActiveTab(inst);
      } else if (state.activeTab === 'players' && prev && prev.playerCount !== st.playerCount && inst) {
        renderActiveTab(inst);
      }
    }
  });

  EventsOn('tunnel:status', (ts: model.TunnelStatus) => {
    state.tunnel = ts;
    const curInst = getSelectedServer();
    if (curInst) {
      renderHeaderTunnelChip(curInst);
    }
    if (state.activeTab === 'network' && state.networkHandle) {
      state.networkHandle.updateTunnel(ts);
    }
  });

  EventsOn('app:notify', (payload: { level?: string; message?: string }) => {
    if (payload?.message) {
      showToast(payload.message, (payload.level as ToastType) || 'info', 4500);
    }
  });

  EventsOn('discord:status', (ds: model.DiscordStatus) => {
    const prevId = state.settings.discordProfile?.id || '';
    const nextId = ds?.profile?.id || '';
    const prevAvatar = state.settings.discordProfile?.avatarUrl || '';
    const nextAvatar = ds?.profile?.avatarUrl || '';
    if (ds?.profile?.id) {
      state.settings.discordProfile = ds.profile;
    } else if (ds && ds.loggedIn === false) {
      state.settings.discordProfile = undefined;
    }
    if (prevId !== nextId || prevAvatar !== nextAvatar) {
      redrawSidebar();
      if (state.selectedId === null) {
        renderWorkspace();
      }
    }
  });

  try {
    const [servers, statuses, javaList, sysInfo, settings, media, tunnel] = await Promise.all([
      ListServers(),
      GetAllStatuses(),
      DetectJavaInstallations(),
      GetSystemInfo(),
      GetAppSettings(),
      GetAllCustomMedia().catch(() => ({} as Record<string, string>)),
      GetTunnelStatus().catch(() => null),
    ]);
    state.servers = servers || [];
    state.statuses = statuses || {};
    state.javaList = javaList || [];
    state.sysInfo = sysInfo;
    state.settings = settings;
    state.media = media || {};
    state.tunnel = tunnel;

    applyAppearance(settings, state.media);
    setLanguage(settings.language || 'es');
    state.selectedId = null;

    if (settings.checkUpdates) {
      CheckAppUpdate()
        .then((upd) => {
          if (upd && upd.hasUpdate) {
            state.appUpdate = upd;
            if (state.selectedId === null) renderWorkspace();
          }
        })
        .catch(() => {});
    }
  } catch (err) {
    showToast(t('header.startupError', { error: errorMessage(err) }), 'error');
  }

  redrawSidebar();
  renderWorkspace();

  assistantDrawer = mountAssistantDrawer(
    root,
    {
      serverId: state.selectedId,
      serverName: getSelectedServer()?.name || '',
      activeTab: state.selectedId ? state.activeTab : 'home',
      language: state.settings.language || 'es',
    },
    {
      onOpenWizard: () => handleNewServer(),
      onNavigateTab: (tab) => {
        const inst = getSelectedServer();
        if (!inst) {
          if (state.servers.length > 0) {
            state.selectedId = state.servers[0].id;
          } else {
            handleNewServer();
            return;
          }
        }
        const validTabs: ActiveTab[] = ['console', 'addons', 'worlds', 'players', 'network', 'config'];
        if (validTabs.includes(tab as ActiveTab)) {
          state.activeTab = tab as ActiveTab;
          redrawSidebar();
          renderWorkspace();
          syncAssistantContext();
        }
      },
      onOpenSettings: (tab) => openGlobalSettings(tab),
      onInstallJava: (major) => {
        openGlobalSettings('java');
        showToast(t('assistant.installingJavaToast', { major }), 'info', 2800);
        void InstallPortableJava(major)
          .then(async (installed) => {
            state.javaList = await DetectJavaInstallations();
            redrawSidebar();
            showToast(t('settings.javaInstalled', { major: installed.majorVersion }), 'success');
          })
          .catch((err) => showToast(errorMessage(err), 'error', 5000));
      },
      onRunDiagnostics: () => {
        const inst = getSelectedServer();
        if (!inst) return;
        state.activeTab = 'console';
        redrawSidebar();
        renderWorkspace();
        syncAssistantContext();
        window.setTimeout(() => {
          state.consoleHandle?.refreshDiagnostics();
        }, 120);
      },
      onProposalExecuted: async (res) => {
        try {
          if (res.refreshServers || res.selectServerId) {
            const [servers, statuses, javaList] = await Promise.all([
              ListServers(),
              GetAllStatuses(),
              DetectJavaInstallations().catch(() => state.javaList),
            ]);
            state.servers = servers || [];
            state.statuses = statuses || {};
            state.javaList = javaList || state.javaList;
          } else if (res.refreshActive) {
            state.statuses = (await GetAllStatuses().catch(() => state.statuses)) || state.statuses;
          }
          if (res.selectServerId) {
            state.selectedId = res.selectServerId;
          }
          const validTabs: ActiveTab[] = ['console', 'addons', 'worlds', 'players', 'network', 'config'];
          if (res.navigateTab && validTabs.includes(res.navigateTab as ActiveTab) && state.selectedId) {
            state.activeTab = res.navigateTab as ActiveTab;
          }
        } finally {
          redrawSidebar();
          renderWorkspace();
          syncAssistantContext();
        }
      },
    },
  );

  window.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === '/') {
      e.preventDefault();
      syncAssistantContext();
      assistantDrawer?.toggle();
    } else if (e.key === 'Escape' && assistantDrawer?.isOpen()) {
      assistantDrawer.close();
    }
  });
}

bootstrap();
