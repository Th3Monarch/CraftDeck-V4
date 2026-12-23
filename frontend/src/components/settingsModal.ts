import {
  CheckAppUpdate,
  ClearAppWallpaper,
  ClearLegacyAssistantCache,
  DetectAssistantProviders,
  DetectJavaInstallations,
  ExportThemeProfile,
  GetAccountStatus,
  GetAssistantStatus,
  GetDiscordStatus,
  GetGoogleDriveStatus,
  ImportThemeProfile,
  InstallPortableJava,
  LinkMinecraftAccount,
  ListAssistantFreeModels,
  LoginGoogleDrive,
  LoginWithCraftDeckAccount,
  LoginWithDiscord,
  LogoutCraftDeckAccount,
  LogoutDiscord,
  LogoutGoogleDrive,
  OpenExternalURL,
  RefreshCraftDeckAccount,
  RemovePortableJava,
  SaveAppSettings,
  SaveGoogleDriveClientConfig,
  SetUpdateChannel,
  SyncCloudPreferences,
  UnlinkMinecraftAccount,
  UploadAppWallpaper,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOff, EventsOn } from '../../wailsjs/runtime/runtime';
import { setLanguage, t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes, formatSpeed } from '../utils/dom';
import { createPlayerAvatar, icon } from '../utils/icons';
import { localizeProgressMessage } from '../utils/localize';
import { buildSocialLinksRow, createAccountAvatarEl, createDiscordAvatarEl } from '../utils/socialLinks';
import { EventSoundKind, playEventSound } from '../utils/sounds';
import { ACCENT_SWATCHES, applyAppearance, getResolvedAccentPreviewHex, resolveWallpaperUrl, THEME_PRESETS, WALLPAPER_PRESETS } from '../utils/theme';
import { closeActiveColorPicker, createColorPicker } from './colorPicker';
import { showConfirmDialog, showToast } from './toast';
import { openUpdateModal } from './updateModal';

interface ProgressPayload {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
  speedBps: number;
}

type SettingsTab = 'general' | 'accounts' | 'notifications' | 'appearance' | 'java' | 'assistant';

const MANAGED_JAVAS = [
  { major: 25, desc: 'Minecraft 26.1+' },
  { major: 21, desc: 'Minecraft 1.20.5 – 1.21.x' },
  { major: 17, desc: 'Minecraft 1.18 – 1.20.4' },
  { major: 8, desc: 'Minecraft ≤ 1.16.5' },
];

export function openSettingsModal(
  currentSettings: model.AppSettings,
  currentMedia: Record<string, string>,
  javaList: model.JavaInstallation[],
  appVersion: string,
  onSettingsChanged: (next: model.AppSettings) => void,
  onMediaChanged: (nextMedia: Record<string, string>) => void,
  onJavaChanged: (list: model.JavaInstallation[]) => void,
  initialTab: SettingsTab = 'general',
  traySupported = true,
  connectLabEnabled = false,
): void {
  const backdrop = el('div', { className: 'modal-backdrop' });
  let settings = new model.AppSettings({ ...currentSettings });
  let mediaMap: Record<string, string> = { ...currentMedia };
  let jdks = [...javaList];
  let installingMajor = 0;
  let activeTab: SettingsTab = initialTab;
  let aiStatus: model.AssistantStatus | null = null;
  let aiModels: model.AssistantFreeModel[] = [];
  let aiModelsRefreshing = false;
  let aiProviders: model.AssistantLocalProvider[] = [];
  let aiProbing = false;
  let aiLoaded = false;
  let discordStatus: model.DiscordStatus | null = null;
  let discordLoaded = false;
  let discordLoggingIn = false;
  let accountStatus: model.AccountStatus | null = null;
  let accountLoaded = false;
  let accountBusy = false;
  let accountBusyAction = '';
  let mcLinkDraft = '';
  let gdriveStatus: model.GoogleDriveStatus | null = null;
  let gdriveLoaded = false;
  let gdriveBusy = false;
  let gdriveBusyAction = '';
  let gdriveConfigOpen = false;
  let gdriveClientIdDraft = '';
  let gdriveClientSecretDraft = '';

  const progressWrap = el('div', { className: 'progress-wrap' });
  progressWrap.style.display = 'none';
  const progressFill = el('div', { className: 'progress-fill' });
  const progressMsg = el('span', {}, '');
  const progressMeta = el('span', {}, '');
  progressWrap.append(
    el('div', { className: 'progress-track' }, progressFill),
    el('div', { className: 'progress-meta' }, progressMsg, progressMeta),
  );

  let unsubAiStatus: (() => void) | null = null;
  let unsubDiscordStatus: (() => void) | null = null;
  let unsubAccountStatus: (() => void) | null = null;
  let unsubGdriveStatus: (() => void) | null = null;

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && installingMajor === 0) {
      cleanup();
    }
  };
  document.addEventListener('keydown', onKeyDown);

  const cleanup = () => {
    document.removeEventListener('keydown', onKeyDown);
    closeActiveColorPicker();
    EventsOff('java:install-progress');
    if (unsubAiStatus) unsubAiStatus();
    if (unsubDiscordStatus) unsubDiscordStatus();
    if (unsubAccountStatus) unsubAccountStatus();
    if (unsubGdriveStatus) unsubGdriveStatus();
    backdrop.remove();
  };

  unsubAiStatus = EventsOn('assistant:status', (st: model.AssistantStatus) => {
    aiStatus = st;
    if (activeTab === 'assistant') render();
  });

  unsubDiscordStatus = EventsOn('discord:status', (st: model.DiscordStatus) => {
    discordStatus = st;
    if (st.profile) {
      settings.discordProfile = st.profile;
    } else if (st.loggedIn === false) {
      settings.discordProfile = undefined;
    }
    if (activeTab === 'accounts') render();
  });

  unsubAccountStatus = EventsOn('account:status', (st: model.AccountStatus) => {
    accountStatus = st;
    if (st.profile) {
      settings.accountProfile = st.profile;
      settings.updateChannel = st.profile.betaChannel ? 'beta' : 'stable';
    } else if (st.loggedIn === false) {
      settings.accountProfile = undefined;
      settings.updateChannel = 'stable';
    }
    if (activeTab === 'accounts') render();
  });

  unsubGdriveStatus = EventsOn('gdrive:status', (st: model.GoogleDriveStatus) => {
    gdriveStatus = st;
    if (activeTab === 'accounts') render();
  });

  EventsOn('java:install-progress', (p: ProgressPayload) => {
    progressWrap.style.display = 'flex';
    progressMsg.textContent = p.message ? localizeProgressMessage(p.message) : t('settings.javaInstalling');
    if (p.progress < 0) {
      progressFill.classList.add('indeterminate');
      progressMeta.textContent = t('settings.javaExtracting');
    } else {
      progressFill.classList.remove('indeterminate');
      progressFill.style.width = `${Math.round(p.progress * 100)}%`;
      const parts = [`${Math.round(p.progress * 100)}%`];
      if (p.total > 0) parts.push(`${formatBytes(p.downloaded)} / ${formatBytes(p.total)}`);
      const spd = formatSpeed(p.speedBps);
      if (spd) parts.push(spd);
      progressMeta.textContent = parts.join(' · ');
    }
  });

  const modalTitle = el('h3', {}, t('settings.title'));
  const navHost = el('nav', { className: 'settings-nav' });
  const body = el('div', { className: 'settings-content' });
  const closeBtn = el('button', { className: 'btn btn-primary' }, t('common.close'));
  const closeIconBtn = el(
    'button',
    { type: 'button', className: 'modal-close-icon', title: t('common.close'), 'aria-label': t('common.close') },
    icon('close', 16),
  );
  const footerMeta = el('span', { className: 'field-hint' }, `CraftDeck v${appVersion} · Go + Wails v2`);

  let saveTimer: number | null = null;
  let saveSeq = 0;
  const cancelPendingSave = () => {
    if (saveTimer) {
      window.clearTimeout(saveTimer);
      saveTimer = null;
    }
    saveSeq++;
  };

  const persist = async (immediate = true) => {
    applyAppearance(settings, mediaMap);
    cancelPendingSave();
    const mySeq = saveSeq;
    const snapshot = new model.AppSettings({ ...settings });
    const run = async () => {
      try {
        const saved = await SaveAppSettings(snapshot);
        if (mySeq !== saveSeq) return;
        settings = saved;
        applyAppearance(settings, mediaMap);
        setLanguage(settings.language);
        onSettingsChanged(settings);
      } catch (err) {
        if (mySeq === saveSeq) showToast(errorMessage(err), 'error');
      }
    };
    if (immediate) {
      await run();
    } else {
      saveTimer = window.setTimeout(() => {
        saveTimer = null;
        void run();
      }, 220);
    }
  };

  const makeToggleRow = (title: string, desc: string, checked: boolean, onChange: (v: boolean) => void) => {
    const chk = el('input', { type: 'checkbox', checked }) as HTMLInputElement;
    chk.addEventListener('change', () => onChange(chk.checked));
    return el(
      'label',
      { className: 'toggle-row' },
      el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, title), el('span', { className: 'toggle-desc' }, desc)),
      el('span', { className: 'switch' }, chk, el('span', { className: 'switch-track' })),
    );
  };

  const makePaneHeader = (title: string, subtitle: string) =>
    el(
      'div',
      { className: 'settings-pane-header' },
      el('h4', { className: 'settings-pane-title' }, title),
      el('p', { className: 'settings-pane-sub' }, subtitle),
    );

  const makeSection = (title: string, actionEl: HTMLElement | null, ...children: Array<Node | null | undefined | false>) => {
    const valid = children.filter(Boolean) as Node[];
    return el(
      'section',
      { className: 'settings-section' },
      el('div', { className: 'settings-section-head' }, el('h5', { className: 'settings-section-title' }, title), actionEl || null),
      ...valid,
    );
  };

  const renderNavBar = () => {
    clearChildren(navHost);
    const groups: Array<{
      label: string;
      items: Array<{ id: SettingsTab; label: string; ico: 'settings' | 'palette' | 'users' | 'bell' | 'cpu' | 'sparkles' }>;
    }> = [
      {
        label: t('settings.navGroupApp'),
        items: [
          { id: 'general', label: t('settings.tabGeneral'), ico: 'settings' },
          { id: 'appearance', label: t('settings.tabAppearance'), ico: 'palette' },
          { id: 'notifications', label: t('settings.tabNotifications'), ico: 'bell' },
        ],
      },
      {
        label: t('settings.navGroupConnections'),
        items: [{ id: 'accounts', label: t('settings.tabAccounts'), ico: 'users' }],
      },
      {
        label: t('settings.navGroupSystem'),
        items: [
          { id: 'java', label: t('settings.tabJava'), ico: 'cpu' },
          { id: 'assistant', label: t('settings.tabAssistant'), ico: 'sparkles' },
        ],
      },
    ];
    for (const grp of groups) {
      navHost.appendChild(el('div', { className: 'settings-nav-group' }, grp.label));
      for (const tb of grp.items) {
        const btn = el(
          'button',
          { type: 'button', className: `settings-nav-btn${activeTab === tb.id ? ' active' : ''}` },
          icon(tb.ico, 15),
          el('span', {}, tb.label),
        );
        btn.addEventListener('click', () => {
          activeTab = tb.id;
          render();
        });
        navHost.appendChild(btn);
      }
    }
  };

  const loadDiscordStatus = async () => {
    discordLoaded = true;
    try {
      discordStatus = await GetDiscordStatus();
      settings.discordProfile = discordStatus.profile;
    } catch {
      // Keep UI responsive
    }
    if (activeTab === 'accounts') render();
  };

  const loadAccountStatus = async () => {
    accountLoaded = true;
    try {
      accountStatus = await GetAccountStatus();
      settings.accountProfile = accountStatus.profile;
    } catch {
      // Keep UI responsive
    }
    if (activeTab === 'accounts') render();
  };

  const loadGdriveStatus = async () => {
    gdriveLoaded = true;
    try {
      gdriveStatus = await GetGoogleDriveStatus();
    } catch {
      // Keep UI responsive
    }
    if (activeTab === 'accounts') render();
  };

  const makeCheckUpdatesBtn = () => {
    const checkUpdBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('refresh', 13), t('settings.checkUpdatesBtn'));
    checkUpdBtn.addEventListener('click', async () => {
      checkUpdBtn.disabled = true;
      try {
        const res = await CheckAppUpdate();
        if (res.hasUpdate) {
          openUpdateModal(res, (url) => void OpenExternalURL(url));
        } else {
          showToast(t('settings.upToDateToast', { version: res.currentVersion }), 'info');
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      } finally {
        checkUpdBtn.disabled = false;
      }
    });
    return checkUpdBtn;
  };

  const renderGeneralTab = () => {
    const langGrid = el('div', { className: 'lang-grid-5' });
    for (const ln of [
      { id: 'es', label: 'Español', sub: t('settings.langEsSub') },
      { id: 'en', label: 'English', sub: t('settings.langEnSub') },
      { id: 'pt', label: 'Português', sub: t('settings.langPtSub') },
      { id: 'fr', label: 'Français', sub: t('settings.langFrSub') },
      { id: 'de', label: 'Deutsch', sub: t('settings.langDeSub') },
    ]) {
      const b = el(
        'button',
        { type: 'button', className: `choice-card${settings.language === ln.id ? ' active' : ''}` },
        el('span', {}, ln.label),
        el('span', { className: 'choice-sub' }, ln.sub),
      );
      b.addEventListener('click', async () => {
        settings.language = ln.id;
        await persist(true);
        render();
      });
      langGrid.appendChild(b);
    }

    const avatarWrap = el('div', { style: 'flex-shrink:0;' });
    const updateAvatar = (nick: string) => {
      clearChildren(avatarWrap);
      avatarWrap.appendChild(createPlayerAvatar(nick.trim() || 'CraftDeck', 38));
    };
    updateAvatar(settings.userNickname || '');

    const nickInput = el('input', {
      type: 'text',
      className: 'input',
      maxlength: '24',
      value: settings.userNickname || '',
      placeholder: t('settings.nicknamePlaceholder'),
    }) as HTMLInputElement;
    nickInput.addEventListener('input', () => {
      updateAvatar(nickInput.value);
      settings.userNickname = nickInput.value;
      void persist(false);
    });

    const dashTitleInput = el('input', {
      type: 'text',
      className: 'input',
      maxlength: '64',
      value: settings.dashboardTitle || '',
      placeholder: t('settings.dashboardTitlePlaceholder'),
    }) as HTMLInputElement;
    dashTitleInput.addEventListener('input', () => {
      settings.dashboardTitle = dashTitleInput.value;
      void persist(false);
    });

    const profileBox = el(
      'div',
      { className: 'grid-2' },
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.nicknameLabel')),
        el('div', { className: 'input-row' }, avatarWrap, nickInput),
      ),
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.dashboardTitleLabel')),
        dashTitleInput,
      ),
    );

    const behaviorGrid = el(
      'div',
      { className: 'toggle-grid' },
      makeToggleRow(
        t('settings.trayTitle'),
        traySupported ? t('settings.trayDesc') : t('settings.trayUnsupportedHint'),
        Boolean(settings.minimizeToTray),
        (v) => {
          settings.minimizeToTray = v;
          void persist(true);
        },
      ),
      makeToggleRow(t('settings.updatesTitle'), t('settings.updatesDesc'), Boolean(settings.checkUpdates), (v) => {
        settings.checkUpdates = v;
        void persist(true);
      }),
      connectLabEnabled
        ? makeToggleRow(
            t('settings.showLegacyTunnels'),
            t('settings.showLegacyTunnelsDesc'),
            settings.showLegacyTunnels !== false,
            (v) => {
              settings.showLegacyTunnels = v;
              void persist(true);
            },
          )
        : null,
    );

    body.append(
      makePaneHeader(t('settings.tabGeneral'), t('settings.generalSubtitle')),
      makeSection(t('settings.langLabel'), null, langGrid),
      makeSection(t('settings.profileTitle'), null, profileBox),
      makeSection(t('settings.behaviorTitle'), null, behaviorGrid),
      makeSection(
        t('settings.aboutTitle'),
        makeCheckUpdatesBtn(),
        el('p', { className: 'settings-section-desc' }, `CraftDeck v${appVersion} · Go + Wails v2`),
      ),
    );
  };

  const renderAccountsTab = () => {
    if (!discordLoaded) {
      void loadDiscordStatus();
    }
    if (!accountLoaded) {
      void loadAccountStatus();
    }
    if (!gdriveLoaded) {
      void loadGdriveStatus();
    }

    // Discord Profile & Rich Presence Panel
    const profile = discordStatus?.profile || settings.discordProfile || null;
    const ipcConnected = Boolean(discordStatus?.presence?.ipcConnected);
    const discordCard = el('div', { className: 'discord-card' });
    if (profile && profile.id) {
      const dName = profile.globalName || profile.username;
      const syncNickBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-xs' }, t('discord.useAsNickBtn'));
      syncNickBtn.addEventListener('click', async () => {
        settings.userNickname = dName.slice(0, 24);
        await persist(true);
        showToast(t('discord.nickSyncedToast', { name: settings.userNickname }), 'success');
        render();
      });

      const logoutBtn = el('button', { type: 'button', className: 'btn btn-danger btn-xs' }, t('discord.logoutBtn'));
      logoutBtn.addEventListener('click', async () => {
        try {
          await LogoutDiscord();
          settings.discordProfile = undefined;
          if (discordStatus) {
            discordStatus.loggedIn = false;
            discordStatus.profile = undefined;
          }
          onSettingsChanged(settings);
          showToast(t('discord.loggedOutToast'), 'info');
          render();
        } catch (err) {
          showToast(errorMessage(err), 'error');
        }
      });

      const pres = discordStatus?.presence;
      const activityPreview = el(
        'div',
        { className: 'discord-activity-preview' },
        el('div', { className: 'discord-activity-kicker' }, icon('discord', 12), t('discord.activityPreviewLabel')),
        el('div', { className: 'discord-activity-details' }, pres?.details || t('discord.activityIdle')),
        el('div', { className: 'discord-activity-state' }, pres?.state || ''),
      );

      discordCard.append(
        el(
          'div',
          { className: 'discord-profile-head' },
          createDiscordAvatarEl(profile.avatarUrl, dName, 44, profile.accentColor),
          el(
            'div',
            { className: 'discord-profile-meta' },
            el('div', { className: 'discord-profile-name' }, dName),
            el('div', { className: 'discord-profile-user' }, `@${profile.username}`),
            el(
              'div',
              { className: 'discord-badges' },
              el('span', { className: 'badge badge-ok' }, profile.connectedVia === 'ipc' ? t('discord.viaIpc') : t('discord.viaOauth')),
              el('span', { className: `badge ${ipcConnected ? 'badge-ok' : 'badge-neutral'}` }, ipcConnected ? t('discord.ipcOnline') : t('discord.ipcOffline')),
            ),
          ),
          el('div', { className: 'discord-head-actions' }, syncNickBtn, logoutBtn),
        ),
        activityPreview,
        el(
          'div',
          { className: 'toggle-grid', style: 'margin-top:4px;' },
          makeToggleRow(t('discord.rpcToggleTitle'), t('discord.rpcToggleDesc'), Boolean(settings.discordEnabled), (v) => {
            settings.discordEnabled = v;
            void persist(true);
          }),
          makeToggleRow(t('discord.showServerTitle'), t('discord.showServerDesc'), Boolean(settings.discordShowServerName), (v) => {
            settings.discordShowServerName = v;
            void persist(true);
          }),
          makeToggleRow(t('discord.showPlayersTitle'), t('discord.showPlayersDesc'), Boolean(settings.discordShowPlayerCount), (v) => {
            settings.discordShowPlayerCount = v;
            void persist(true);
          }),
        ),
      );
    } else {
      const loginBtn = el(
        'button',
        { type: 'button', className: `btn discord-login-btn${discordLoggingIn ? ' btn-loading' : ''}`, disabled: discordLoggingIn },
        icon('discord', 15),
        discordLoggingIn ? t('discord.loggingIn') : t('discord.loginBtn'),
      ) as HTMLButtonElement;
      loginBtn.addEventListener('click', async () => {
        discordLoggingIn = true;
        render();
        showToast(t('discord.loginStartedToast'), 'info', 4000);
        try {
          const prof = await LoginWithDiscord();
          settings.discordProfile = prof;
          onSettingsChanged(settings);
          showToast(t('discord.loginSuccessToast', { name: prof.globalName || prof.username }), 'success');
          await loadDiscordStatus();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
        } finally {
          discordLoggingIn = false;
          if (activeTab === 'accounts') render();
        }
      });

      discordCard.append(
        el(
          'div',
          { className: 'discord-loggedout-row' },
          el(
            'div',
            { className: 'discord-loggedout-copy' },
            el('div', { className: 'discord-profile-name' }, t('discord.panelTitle')),
            el('div', { className: 'field-hint', style: 'margin-top:3px;' }, t('discord.panelDesc')),
            ipcConnected
              ? el('span', { className: 'badge badge-ok', style: 'margin-top:6px;display:inline-flex;' }, t('discord.ipcOnline'))
              : null,
          ),
          loginBtn,
        ),
      );
    }

    const cfKeyInput = el('input', {
      type: 'password',
      className: 'input',
      maxlength: '256',
      autocomplete: 'off',
      value: settings.curseForgeApiKey || '',
      placeholder: t('settings.curseForgePlaceholder'),
    }) as HTMLInputElement;
    cfKeyInput.addEventListener('input', () => {
      settings.curseForgeApiKey = cfKeyInput.value;
      void persist(false);
    });

    const cfConsoleBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('globe', 13), t('settings.curseForgeGetKeyBtn'));
    cfConsoleBtn.addEventListener('click', () => {
      void OpenExternalURL('https://console.curseforge.com/');
    });

    // CraftDeck Cloud Account Panel (distinct accent card)
    const accProfile = accountStatus?.profile || settings.accountProfile || null;
    const accCard = el('div', { className: 'account-card' });
    if (accProfile && accProfile.id) {
      const aName = accProfile.displayName || accProfile.username || accProfile.email || 'CraftDeck';
      const roleLabel =
        accProfile.role === 'staff'
          ? 'Staff'
          : accProfile.role === 'founder'
            ? t('account.roleFounder')
            : accProfile.role === 'beta_tester'
              ? 'Beta Tester'
              : t('account.roleMember');

      const portalBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-xs' }, icon('globe', 12), t('account.portalBtn'));
      portalBtn.addEventListener('click', () => {
        void OpenExternalURL(accountStatus?.portalUrl || 'https://craftdeck.space/account');
      });

      const refreshAccBtn = el('button', { type: 'button', className: `btn btn-ghost btn-xs${accountBusyAction === 'refresh' ? ' btn-loading' : ''}`, disabled: accountBusy }, icon('refresh', 12), t('common.refresh')) as HTMLButtonElement;
      refreshAccBtn.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'refresh';
        render();
        try {
          const st = await RefreshCraftDeckAccount();
          accountStatus = st;
          settings.accountProfile = st.profile;
          settings.updateChannel = st.profile?.betaChannel ? 'beta' : 'stable';
          onSettingsChanged(settings);
          showToast(t('account.refreshedToast'), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const accLogoutBtn = el('button', { type: 'button', className: `btn btn-danger btn-xs${accountBusyAction === 'logout' ? ' btn-loading' : ''}`, disabled: accountBusy }, t('account.logoutBtn')) as HTMLButtonElement;
      accLogoutBtn.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'logout';
        render();
        try {
          await LogoutCraftDeckAccount();
          accountStatus = null;
          settings.accountProfile = undefined;
          settings.updateChannel = 'stable';
          onSettingsChanged(settings);
          showToast(t('account.loggedOutToast'), 'info');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const mcInput = el('input', {
        type: 'text',
        className: 'input',
        maxlength: '16',
        value: mcLinkDraft,
        placeholder: t('account.mcPlaceholder'),
        disabled: accountBusy,
      }) as HTMLInputElement;
      mcInput.addEventListener('input', () => {
        mcLinkDraft = mcInput.value;
      });

      const mcLinkBtn = el('button', { type: 'button', className: `btn btn-sm${accountBusyAction === 'mcLink' ? ' btn-loading' : ''}`, disabled: accountBusy }, t('account.mcLinkBtn')) as HTMLButtonElement;
      mcLinkBtn.addEventListener('click', async () => {
        const val = mcLinkDraft.trim();
        if (!val) return;
        accountBusy = true;
        accountBusyAction = 'mcLink';
        render();
        try {
          const st = await LinkMinecraftAccount(val);
          accountStatus = st;
          settings.accountProfile = st.profile;
          mcLinkDraft = '';
          onSettingsChanged(settings);
          showToast(t('account.mcLinkedToast', { name: st.profile?.minecraftUsername || val }), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const mcUnlinkBtn = accProfile.minecraftUuid
        ? (el('button', { type: 'button', className: `btn btn-ghost btn-xs${accountBusyAction === 'mcUnlink' ? ' btn-loading' : ''}`, disabled: accountBusy }, t('account.mcUnlinkBtn')) as HTMLButtonElement)
        : null;
      mcUnlinkBtn?.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'mcUnlink';
        render();
        try {
          const st = await UnlinkMinecraftAccount();
          accountStatus = st;
          settings.accountProfile = st.profile;
          onSettingsChanged(settings);
          showToast(t('account.mcUnlinkedToast'), 'info');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const pushSyncBtn = el('button', { type: 'button', className: `btn btn-sm${accountBusyAction === 'push' ? ' btn-loading' : ''}`, disabled: accountBusy }, icon('upload', 13), t('account.syncPushBtn')) as HTMLButtonElement;
      pushSyncBtn.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'push';
        render();
        try {
          const res = await SyncCloudPreferences('push');
          if (accountStatus) accountStatus.lastSyncAt = res.syncedAt;
          if (settings.accountProfile) settings.accountProfile.lastSyncAt = res.syncedAt;
          showToast(t('account.syncPushedToast'), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const pullSyncBtn = el('button', { type: 'button', className: `btn btn-ghost btn-sm${accountBusyAction === 'pull' ? ' btn-loading' : ''}`, disabled: accountBusy }, icon('download', 13), t('account.syncPullBtn')) as HTMLButtonElement;
      pullSyncBtn.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'pull';
        render();
        try {
          const res = await SyncCloudPreferences('pull');
          settings = new model.AppSettings({ ...res.settings });
          if (accountStatus) accountStatus.lastSyncAt = res.syncedAt;
          applyAppearance(settings, mediaMap);
          setLanguage(settings.language);
          onSettingsChanged(settings);
          showToast(t('account.syncPulledToast'), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error');
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });

      const syncAtRaw = accountStatus?.lastSyncAt || accProfile.lastSyncAt || '';
      const syncHint = syncAtRaw
        ? t('account.lastSync', { date: new Date(syncAtRaw).toLocaleString() })
        : t('account.neverSynced');

      accCard.append(
        el(
          'div',
          { className: 'discord-profile-head' },
          createAccountAvatarEl(accProfile.avatarUrl, accProfile.minecraftUuid, aName, 48),
          el(
            'div',
            { className: 'discord-profile-meta' },
            el('div', { className: 'discord-profile-name' }, aName),
            el('div', { className: 'discord-profile-user' }, accProfile.username ? `@${accProfile.username}` : accProfile.email || ''),
            el(
              'div',
              { className: 'discord-badges' },
              el('span', { className: 'badge badge-ok' }, roleLabel),
              el('span', { className: 'badge badge-neutral' }, `${(accProfile.plan || 'free').toUpperCase()} · ${accProfile.aiQuotaTier || 'standard'}`),
              accountStatus?.storageBackend ? el('span', { className: 'badge badge-neutral' }, accountStatus.storageBackend) : null,
            ),
          ),
          el('div', { className: 'discord-head-actions' }, portalBtn, refreshAccBtn, accLogoutBtn),
        ),
        ...(accountStatus?.storageWarning
          ? [el('div', { className: 'alert alert-warn', style: 'margin-top:6px;' }, accountStatus.storageWarning)]
          : []),
        el(
          'div',
          { className: 'field', style: 'margin-top:4px;' },
          el(
            'div',
            { className: 'card-header' },
            el('span', { className: 'field-hint' }, accProfile.minecraftUsername ? t('account.mcLinkedStatus', { name: accProfile.minecraftUsername }) : t('account.mcLabel')),
            mcUnlinkBtn,
          ),
          el('div', { className: 'input-row' }, mcInput, mcLinkBtn),
        ),
        el(
          'div',
          { className: 'toggle-grid', style: 'margin-top:4px;' },
          makeToggleRow(
            t('account.betaChannelTitle'),
            t('account.betaChannelDesc'),
            Boolean(accProfile.betaChannel || settings.updateChannel === 'beta'),
            async (v) => {
              accountBusy = true;
              render();
              try {
                const st = await SetUpdateChannel(v ? 'beta' : 'stable');
                accountStatus = st;
                settings.accountProfile = st.profile;
                settings.updateChannel = v ? 'beta' : 'stable';
                onSettingsChanged(settings);
                showToast(v ? t('account.betaEnabledToast') : t('account.betaDisabledToast'), 'success');
              } catch (err) {
                showToast(errorMessage(err), 'error');
              } finally {
                accountBusy = false;
                if (activeTab === 'accounts') render();
              }
            },
          ),
        ),
        el(
          'div',
          { className: 'card-header', style: 'margin-top:4px;flex-wrap:wrap;gap:8px;' },
          el('span', { className: 'field-hint' }, syncHint),
          el('div', { className: 'input-row' }, pushSyncBtn, pullSyncBtn),
        ),
      );
    } else {
      const accLoginBtn = el(
        'button',
        { type: 'button', className: `btn btn-primary btn-sm${accountBusyAction === 'login' || Boolean(accountStatus?.loginPending) ? ' btn-loading' : ''}`, disabled: accountBusy || Boolean(accountStatus?.loginPending) },
        icon('sparkles', 14),
        accountBusy || accountStatus?.loginPending ? t('account.loggingIn') : t('account.loginBtn'),
      ) as HTMLButtonElement;
      accLoginBtn.addEventListener('click', async () => {
        accountBusy = true;
        accountBusyAction = 'login';
        render();
        try {
          const st = await LoginWithCraftDeckAccount();
          accountStatus = st;
          settings.accountProfile = st.profile;
          settings.updateChannel = st.profile?.betaChannel ? 'beta' : 'stable';
          onSettingsChanged(settings);
          showToast(t('account.loggedInToast', { name: st.profile?.displayName || st.profile?.email || 'CraftDeck' }), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
        } finally {
          accountBusy = false;
          accountBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });
      accCard.append(
        el(
          'div',
          { className: 'discord-loggedout-row' },
          el(
            'div',
            { className: 'discord-loggedout-copy' },
            el('div', { className: 'discord-profile-name' }, t('account.panelTitle')),
            el('div', { className: 'field-hint', style: 'margin-top:3px;' }, t('account.panelDesc')),
          ),
          accLoginBtn,
        ),
      );
    }

    // Google Drive Direct Cloud Storage Card (zero Supabase/Vercel load)
    const gdriveCard = el('div', { className: 'account-card' });
    if (gdriveStatus?.connected) {
      const gLogoutBtn = el('button', { type: 'button', className: `btn btn-danger-outline btn-sm${gdriveBusyAction === 'disconnect' ? ' btn-loading' : ''}`, disabled: gdriveBusy }, t('gdrive.disconnectBtn'));
      gLogoutBtn.addEventListener('click', async () => {
        gdriveBusy = true;
        gdriveBusyAction = 'disconnect';
        render();
        try {
          await LogoutGoogleDrive();
          gdriveStatus = await GetGoogleDriveStatus();
          showToast(t('gdrive.disconnectedToast'), 'info');
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
        } finally {
          gdriveBusy = false;
          gdriveBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });
      const gAvatar = gdriveStatus.avatarUrl
        ? el('img', { src: gdriveStatus.avatarUrl, alt: gdriveStatus.email || 'Google', className: 'gdrive-avatar' })
        : el('div', { className: 'pkg-dest-icon gdrive-avatar' }, icon('cloud', 18));
      gdriveCard.append(
        el(
          'div',
          { className: 'discord-profile-head' },
          gAvatar,
          el(
            'div',
            { className: 'discord-profile-meta' },
            el('div', { className: 'discord-profile-name' }, gdriveStatus.displayName || gdriveStatus.email || 'Google Drive'),
            el('div', { className: 'discord-profile-user' }, `${gdriveStatus.email || ''} · ${gdriveStatus.folderName || 'CraftDeck Servers'}`),
            el(
              'div',
              { className: 'discord-badges' },
              el('span', { className: 'badge badge-ok' }, t('gdrive.connectedLabel')),
              el('span', { className: 'badge badge-neutral' }, 'drive.file'),
              el('span', { className: 'badge badge-neutral' }, gdriveStatus.storageBackend || 'DPAPI'),
            ),
          ),
          el('div', { className: 'discord-head-actions' }, gLogoutBtn),
        ),
        ...(gdriveStatus.storageWarning
          ? [el('div', { className: 'alert alert-warn', style: 'margin-top:6px;' }, gdriveStatus.storageWarning)]
          : []),
      );
    } else {
      const gConnectBtn = el(
        'button',
        { type: 'button', className: `btn btn-primary btn-sm${gdriveBusyAction === 'connect' ? ' btn-loading' : ''}`, disabled: gdriveBusy || !gdriveStatus?.configured },
        icon('cloud', 14),
        gdriveBusy ? t('common.loading') : t('gdrive.connectBtn'),
      );
      gConnectBtn.addEventListener('click', async () => {
        gdriveBusy = true;
        gdriveBusyAction = 'connect';
        render();
        showToast(t('gdrive.connectingToast'), 'info', 4000);
        try {
          gdriveStatus = await LoginGoogleDrive();
          showToast(t('gdrive.connectedToast', { email: gdriveStatus.email || 'Google Drive' }), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
        } finally {
          gdriveBusy = false;
          gdriveBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });
      gdriveCard.append(
        el(
          'div',
          { className: 'discord-loggedout-row' },
          el(
            'div',
            { className: 'discord-loggedout-copy' },
            el('div', { className: 'discord-profile-name' }, t('gdrive.panelTitle')),
            el('div', { className: 'field-hint', style: 'margin-top:3px;' }, gdriveStatus?.configured ? t('gdrive.panelDesc') : t('gdrive.needClientIdPrompt')),
          ),
          gConnectBtn,
        ),
      );
    }

    const isPortalMode = gdriveStatus?.authMode === 'portal';
    const toggleCfgBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-xs' },
      icon('settings', 13),
      gdriveConfigOpen
        ? t('common.close')
        : isPortalMode
          ? t('gdrive.oauthAdvancedToggle')
          : t('gdrive.oauthConfigToggle'),
    );
    toggleCfgBtn.addEventListener('click', () => {
      gdriveConfigOpen = !gdriveConfigOpen;
      render();
    });
    const footerHintLeft = el(
      'div',
      { style: 'display:flex;align-items:center;gap:8px;flex-wrap:wrap;' },
      isPortalMode ? el('span', { className: 'badge badge-ok' }, 'craftdeck.space OAuth') : null,
      el(
        'span',
        { className: 'field-hint' },
        isPortalMode
          ? t('gdrive.portalReadyHint')
          : gdriveStatus?.clientIdHint
            ? `Client ID: ${gdriveStatus.clientIdHint}`
            : t('gdrive.oauthConfigHint'),
      ),
    );
    gdriveCard.appendChild(
      el(
        'div',
        { className: 'gdrive-card-footer' },
        footerHintLeft,
        toggleCfgBtn,
      ),
    );
    if (gdriveConfigOpen) {
      const cidInput = el('input', {
        type: 'text',
        className: 'input',
        value: gdriveClientIdDraft,
        placeholder: '123456789-xxxx.apps.googleusercontent.com',
      }) as HTMLInputElement;
      cidInput.addEventListener('input', () => {
        gdriveClientIdDraft = cidInput.value;
      });
      const csecInput = el('input', {
        type: 'password',
        className: 'input',
        value: gdriveClientSecretDraft,
        placeholder: 'GOCSPX-...',
      }) as HTMLInputElement;
      csecInput.addEventListener('input', () => {
        gdriveClientSecretDraft = csecInput.value;
      });
      const saveOauthBtn = el('button', { type: 'button', className: `btn btn-primary btn-sm${gdriveBusyAction === 'saveOauth' ? ' btn-loading' : ''}`, disabled: gdriveBusy }, icon('save', 13), t('common.save'));
      saveOauthBtn.addEventListener('click', async () => {
        gdriveBusy = true;
        gdriveBusyAction = 'saveOauth';
        render();
        try {
          gdriveStatus = await SaveGoogleDriveClientConfig(gdriveClientIdDraft, gdriveClientSecretDraft);
          gdriveClientSecretDraft = '';
          showToast(t('gdrive.oauthSavedToast'), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
        } finally {
          gdriveBusy = false;
          gdriveBusyAction = '';
          if (activeTab === 'accounts') render();
        }
      });
      const consoleLinkBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-xs' }, icon('globe', 12), 'Google Cloud Console');
      consoleLinkBtn.addEventListener('click', () => void OpenExternalURL('https://console.cloud.google.com/apis/credentials'));
      gdriveCard.appendChild(
        el(
          'div',
          { className: 'gdrive-oauth-panel' },
          el('div', { className: 'field-hint' }, t('gdrive.setupSteps')),
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, 'OAuth Client ID (Desktop App)'), cidInput),
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, 'Client Secret (opcional para Desktop)'), csecInput),
          el('div', { className: 'input-row', style: 'justify-content:space-between;' }, consoleLinkBtn, saveOauthBtn),
        ),
      );
    }

    body.append(
      makePaneHeader(t('settings.tabAccounts'), t('settings.accountsSubtitle')),
      makeSection(t('account.sectionLabel'), null, accCard),
      makeSection(t('gdrive.sectionLabel'), null, gdriveCard),
      makeSection(t('discord.sectionLabel'), null, discordCard),
      makeSection(
        t('settings.curseForgeTitle'),
        cfConsoleBtn,
        cfKeyInput,
        el('p', { className: 'settings-section-desc' }, t('settings.curseForgeDesc')),
      ),
      makeSection(
        t('settings.communityTitle'),
        null,
        el('p', { className: 'settings-section-desc' }, t('settings.communityDesc')),
        buildSocialLinksRow(false),
      ),
    );
  };

  const renderNotificationsTab = () => {
    const volNow = () => Math.max(5, Math.min(100, settings.soundVolume || 70));
    const testSoundBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('volume', 13), t('settings.testSoundBtn'));
    testSoundBtn.addEventListener('click', () => playEventSound('test', true, volNow(), { bypassCooldown: true }));

    const volValLabel = el('span', { className: 'sound-volume-value' }, `${volNow()}%`);
    const volSlider = el('input', {
      type: 'range',
      className: 'range-input',
      min: '5',
      max: '100',
      step: '5',
      value: String(volNow()),
    }) as HTMLInputElement;
    volSlider.disabled = !settings.soundEnabled;
    volSlider.addEventListener('input', () => {
      const v = Number(volSlider.value);
      settings.soundVolume = v;
      volValLabel.textContent = `${v}%`;
    });
    volSlider.addEventListener('change', () => {
      const v = Number(volSlider.value);
      settings.soundVolume = v;
      playEventSound('ready', true, v, { bypassCooldown: true });
      void persist(true);
    });

    const makeSoundToggleRow = (
      title: string,
      desc: string,
      kind: EventSoundKind,
      checked: boolean,
      onChange: (val: boolean) => void,
    ) => {
      const row = makeToggleRow(title, desc, checked, onChange);
      const previewBtn = el(
        'button',
        {
          type: 'button',
          className: 'btn btn-ghost btn-xs sound-preview-btn',
          title: t('settings.previewSoundBtn'),
          'aria-label': t('settings.previewSoundBtn'),
        },
        icon('play', 11),
      );
      previewBtn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        playEventSound(kind, true, volNow(), { bypassCooldown: true });
      });
      const wrap = el('div', { className: 'sound-toggle-row' }, row, previewBtn);
      return wrap;
    };

    body.append(
      makePaneHeader(t('settings.tabNotifications'), t('settings.notificationsSubtitle')),
      makeSection(
        t('settings.soundTitle'),
        testSoundBtn,
        makeToggleRow(t('settings.soundTitle'), t('settings.soundDesc'), Boolean(settings.soundEnabled), (v) => {
          settings.soundEnabled = v;
          volSlider.disabled = !v;
          if (v) playEventSound('test', true, volNow(), { bypassCooldown: true });
          void persist(true);
        }),
        el(
          'div',
          { className: 'sound-volume-row' },
          el('span', { className: 'sound-volume-label' }, icon('volume', 14), t('settings.soundVolumeLabel')),
          volSlider,
          volValLabel,
        ),
      ),
      makeSection(
        t('settings.soundGroupLifecycle'),
        null,
        el(
          'div',
          { className: 'toggle-grid' },
          makeSoundToggleRow(t('settings.notifyStartTitle'), t('settings.notifyStartDesc'), 'ready', Boolean(settings.notifyOnStart), (v) => {
            settings.notifyOnStart = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyStopTitle'), t('settings.notifyStopDesc'), 'stop', settings.notifyOnStop !== false, (v) => {
            settings.notifyOnStop = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyCrashTitle'), t('settings.notifyCrashDesc'), 'crash', Boolean(settings.notifyOnCrash), (v) => {
            settings.notifyOnCrash = v;
            void persist(true);
          }),
        ),
      ),
      makeSection(
        t('settings.soundGroupPlayers'),
        null,
        el(
          'div',
          { className: 'toggle-grid' },
          makeSoundToggleRow(t('settings.notifyJoinTitle'), t('settings.notifyJoinDesc'), 'join', Boolean(settings.notifyOnPlayerJoin), (v) => {
            settings.notifyOnPlayerJoin = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyLeaveTitle'), t('settings.notifyLeaveDesc'), 'leave', settings.notifyOnPlayerLeave !== false, (v) => {
            settings.notifyOnPlayerLeave = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyChatTitle'), t('settings.notifyChatDesc'), 'chat', settings.notifyOnChat !== false, (v) => {
            settings.notifyOnChat = v;
            void persist(true);
          }),
        ),
      ),
      makeSection(
        t('settings.soundGroupConsole'),
        null,
        el(
          'div',
          { className: 'toggle-grid' },
          makeSoundToggleRow(t('settings.notifyErrorTitle'), t('settings.notifyErrorDesc'), 'error', settings.notifyOnError !== false, (v) => {
            settings.notifyOnError = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyWarnTitle'), t('settings.notifyWarnDesc'), 'warn', Boolean(settings.notifyOnWarn), (v) => {
            settings.notifyOnWarn = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyLagTitle'), t('settings.notifyLagDesc'), 'lag', settings.notifyOnLag !== false, (v) => {
            settings.notifyOnLag = v;
            void persist(true);
          }),
          makeSoundToggleRow(t('settings.notifyCommandTitle'), t('settings.notifyCommandDesc'), 'command', settings.notifyOnCommand !== false, (v) => {
            settings.notifyOnCommand = v;
            void persist(true);
          }),
        ),
      ),
      el('div', { className: 'field-hint', style: 'margin-top:-2px;' }, t('settings.soundCooldownNote')),
    );
  };

  const renderAppearanceTab = () => {
    // 1. 7 Curated Themes with visual color swatches
    const themeLabels: Record<string, { label: string; sub: string }> = {
      emerald: { label: t('settings.themeEmerald'), sub: t('settings.themeEmeraldSub') },
      amethyst: { label: t('settings.themeAmethyst'), sub: t('settings.themeAmethystSub') },
      redstone: { label: t('settings.themeRedstone'), sub: t('settings.themeRedstoneSub') },
      diamond: { label: t('settings.themeDiamond'), sub: t('settings.themeDiamondSub') },
      netherite: { label: t('settings.themeNetherite'), sub: t('settings.themeNetheriteSub') },
      oled: { label: t('settings.themeOled'), sub: t('settings.themeOledSub') },
      light: { label: t('settings.themeLight'), sub: t('settings.themeLightSub') },
    };

    const themeGrid = el('div', { className: 'theme-grid' });
    for (const preset of THEME_PRESETS) {
      const meta = themeLabels[preset.id] || { label: preset.id, sub: '' };
      const bar = el(
        'div',
        { className: 'theme-swatch-bar', style: `background:${preset.bgSwatch};` },
        el('span', { className: 'theme-swatch-dot', style: `background:${preset.swatch};` }),
        el('span', { className: 'theme-swatch-line', style: `background:${preset.swatch};` }),
      );
      const card = el(
        'button',
        { className: `theme-card${settings.theme === preset.id ? ' active' : ''}` },
        bar,
        el('span', { style: 'font-weight:700;font-size:0.84rem;' }, meta.label),
        el('span', { className: 'choice-sub' }, meta.sub),
      );
      card.addEventListener('click', async () => {
        closeActiveColorPicker();
        settings.theme = preset.id;
        // Switching theme clears a fixed custom hex so the chosen theme's native color applies immediately
        if (settings.customAccent && settings.customAccent !== 'wallpaper') {
          settings.customAccent = '';
        }
        await persist(true);
        render();
      });
      themeGrid.appendChild(card);
    }

    // 2. Custom Free Accent Color Picker + Auto Mode Pills (Del tema / Del fondo) + Swatches
    const rawAccent = (settings.customAccent || '').trim().toLowerCase();
    const isThemeMode = !rawAccent;
    const isWallpaperMode = rawAccent === 'wallpaper';
    const isCustomHex = !isThemeMode && !isWallpaperMode;

    const accentRow = el('div', { className: 'accent-picker-row' });

    const useThemeBtn = el(
      'button',
      { type: 'button', className: `btn btn-sm accent-mode-btn${isThemeMode ? ' active' : ''}` },
      icon('palette', 13),
      t('settings.accentUseTheme'),
    );
    const useWallpaperBtn = el(
      'button',
      { type: 'button', className: `btn btn-sm accent-mode-btn${isWallpaperMode ? ' active' : ''}` },
      icon('image', 13),
      t('settings.accentUseWallpaper'),
    );

    const swatchBtns: HTMLButtonElement[] = [];
    const picker = createColorPicker({
      value: isCustomHex ? rawAccent : '',
      fallbackHex: getResolvedAccentPreviewHex(settings, mediaMap),
      autoLabel: isWallpaperMode ? t('settings.accentFromWallpaper') : t('settings.accentAuto'),
      onChange: (hex) => {
        settings.customAccent = hex;
        useThemeBtn.classList.remove('active');
        useWallpaperBtn.classList.remove('active');
        swatchBtns.forEach((b) => b.classList.toggle('active', b.dataset.hex === hex));
        void persist(false);
      },
    });

    useThemeBtn.addEventListener('click', async () => {
      closeActiveColorPicker();
      settings.customAccent = '';
      await persist(true);
      render();
    });
    useWallpaperBtn.addEventListener('click', async () => {
      closeActiveColorPicker();
      settings.customAccent = 'wallpaper';
      await persist(true);
      render();
    });

    accentRow.append(useThemeBtn, useWallpaperBtn, picker.element);

    for (const sw of ACCENT_SWATCHES) {
      const btn = el('button', {
        type: 'button',
        className: `accent-swatch-btn${isCustomHex && rawAccent === sw ? ' active' : ''}`,
        style: `background:${sw};`,
        title: sw,
      }) as HTMLButtonElement;
      btn.dataset.hex = sw;
      btn.addEventListener('click', async () => {
        closeActiveColorPicker();
        settings.customAccent = sw;
        await persist(true);
        render();
      });
      swatchBtns.push(btn);
      accentRow.appendChild(btn);
    }

    // 3. Built-in 10-Wallpaper Gallery + Custom Upload + Blur / Visibility Sliders
    const wpUrl = resolveWallpaperUrl(settings.wallpaperFile, mediaMap);
    const wpThumb = el('div', { className: 'wallpaper-thumb' });
    if (wpUrl) {
      wpThumb.style.backgroundImage = `url("${wpUrl}")`;
    } else {
      wpThumb.appendChild(icon('image', 24));
    }

    const wpGallery = el('div', { className: 'wp-gallery' });
    // "None" tile
    const noneTile = el(
      'button',
      { type: 'button', className: `wp-tile${!settings.wallpaperFile ? ' active' : ''}` },
      el('div', { className: 'wp-tile-img' }, icon('image', 18)),
      el('span', { className: 'wp-tile-label' }, t('common.none')),
    );
    noneTile.addEventListener('click', async () => {
      try {
        cancelPendingSave();
        const oldFile = settings.wallpaperFile;
        await ClearAppWallpaper();
        settings.wallpaperFile = '';
        if (oldFile && !oldFile.startsWith('preset:')) delete mediaMap[oldFile];
        onMediaChanged({ ...mediaMap });
        await persist(true);
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });
    wpGallery.appendChild(noneTile);

    for (const wp of WALLPAPER_PRESETS) {
      const tile = el(
        'button',
        { type: 'button', className: `wp-tile${settings.wallpaperFile === wp.key ? ' active' : ''}` },
        el('div', { className: 'wp-tile-img', style: `background-image:url("${wp.url}");` }),
        el('span', { className: 'wp-tile-label' }, t(wp.labelKey)),
      );
      tile.addEventListener('click', async () => {
        settings.wallpaperFile = wp.key;
        await persist(true);
        render();
      });
      wpGallery.appendChild(tile);
    }

    const uploadWpBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('upload', 13), t('settings.wallpaperUpload'));
    uploadWpBtn.addEventListener('click', async () => {
      try {
        cancelPendingSave();
        const res = await UploadAppWallpaper();
        if (!res?.fileName) return;
        settings.wallpaperFile = res.fileName;
        mediaMap[res.fileName] = res.dataUrl;
        onMediaChanged({ ...mediaMap });
        await persist(true);
        showToast(t('settings.wallpaperSaved'), 'success');
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const clearWpBtn = el('button', { type: 'button', className: 'btn btn-danger-outline btn-sm', disabled: !wpUrl }, icon('trash', 13), t('common.remove'));
    clearWpBtn.addEventListener('click', async () => {
      try {
        cancelPendingSave();
        const oldFile = settings.wallpaperFile;
        await ClearAppWallpaper();
        settings.wallpaperFile = '';
        if (oldFile && !oldFile.startsWith('preset:')) delete mediaMap[oldFile];
        onMediaChanged({ ...mediaMap });
        await persist(true);
        showToast(t('settings.wallpaperCleared'), 'info');
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const blurBadge = el('span', { className: 'badge badge-neutral' }, `${settings.wallpaperBlur ?? 8} px`);
    const blurSlider = el('input', {
      type: 'range',
      className: 'range-input',
      min: '0',
      max: '24',
      step: '1',
      value: String(settings.wallpaperBlur ?? 8),
      disabled: !wpUrl,
    }) as HTMLInputElement;
    blurSlider.addEventListener('input', () => {
      settings.wallpaperBlur = Number(blurSlider.value);
      blurBadge.textContent = `${settings.wallpaperBlur} px`;
      void persist(false);
    });

    const opBadge = el('span', { className: 'badge badge-neutral' }, `${settings.wallpaperOpacity ?? 30}%`);
    const opSlider = el('input', {
      type: 'range',
      className: 'range-input',
      min: '10',
      max: '85',
      step: '5',
      value: String(settings.wallpaperOpacity ?? 30),
      disabled: !wpUrl,
    }) as HTMLInputElement;
    opSlider.addEventListener('input', () => {
      settings.wallpaperOpacity = Number(opSlider.value);
      opBadge.textContent = `${settings.wallpaperOpacity}%`;
      void persist(false);
    });

    const wpBox = el(
      'div',
      { className: 'wallpaper-box' },
      wpThumb,
      el(
        'div',
        { className: 'wallpaper-controls' },
        el('div', { className: 'input-row' }, uploadWpBtn, clearWpBtn),
        el(
          'div',
          { className: 'grid-2' },
          el('div', { className: 'field' }, el('div', { className: 'card-header' }, el('span', { className: 'field-hint' }, t('settings.wallpaperBlur')), blurBadge), blurSlider),
          el('div', { className: 'field' }, el('div', { className: 'card-header' }, el('span', { className: 'field-hint' }, t('settings.wallpaperOpacity')), opBadge), opSlider),
        ),
      ),
    );

    // 4. Corner Style (full-width 3-column grid with visual corner previews), Density, Console Font Size & Reduce Motion
    const cornerGrid = el('div', { className: 'grid-3' });
    for (const c of [
      { id: 'sharp', label: t('settings.cornerSharp'), rad: '2px' },
      { id: 'rounded', label: t('settings.cornerRounded'), rad: '6px' },
      { id: 'pill', label: t('settings.cornerPill'), rad: '10px' },
    ]) {
      const b = el(
        'button',
        { type: 'button', className: `choice-card corner-choice${(settings.cornerStyle || 'rounded') === c.id ? ' active' : ''}` },
        el('span', { className: 'corner-preview-box', style: `border-radius:${c.rad};` }),
        el('span', {}, c.label),
      );
      b.addEventListener('click', async () => {
        settings.cornerStyle = c.id;
        await persist(true);
        render();
      });
      cornerGrid.appendChild(b);
    }

    const densityGrid = el('div', { className: 'grid-2' });
    for (const d of [
      { id: 'comfortable', label: t('settings.densityComfortable'), sub: t('settings.densityComfortableSub') },
      { id: 'compact', label: t('settings.densityCompact'), sub: t('settings.densityCompactSub') },
    ]) {
      const b = el(
        'button',
        { className: `choice-card${(settings.density || 'comfortable') === d.id ? ' active' : ''}` },
        el('span', {}, d.label),
        el('span', { className: 'choice-sub' }, d.sub),
      );
      b.addEventListener('click', async () => {
        settings.density = d.id;
        await persist(true);
        render();
      });
      densityGrid.appendChild(b);
    }

    const fontVal = settings.consoleFontSize || 13;
    const fontBadge = el('span', { className: 'badge badge-ok' }, `${fontVal} px`);
    const fontSample = el('div', { className: 'console-font-sample', style: `font-size:${fontVal}px;` }, '[12:34:56 INFO]: Done (1.42s)! For help, type "help"');
    const fontSlider = el('input', {
      type: 'range',
      className: 'range-input',
      min: '11',
      max: '18',
      step: '1',
      value: String(fontVal),
    }) as HTMLInputElement;
    fontSlider.addEventListener('input', () => {
      settings.consoleFontSize = Number(fontSlider.value);
      fontBadge.textContent = `${settings.consoleFontSize} px`;
      fontSample.style.fontSize = `${settings.consoleFontSize}px`;
      void persist(false);
    });

    // 5. Export / Import / Reset Theme Profile
    const exportBtn = el('button', { className: 'btn btn-sm' }, icon('download', 13), t('settings.exportThemeBtn'));
    exportBtn.addEventListener('click', async () => {
      try {
        const path = await ExportThemeProfile();
        if (path) showToast(t('settings.exportThemeOk'), 'success');
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const importBtn = el('button', { className: 'btn btn-sm' }, icon('import', 13), t('settings.importThemeBtn'));
    importBtn.addEventListener('click', async () => {
      try {
        settings = await ImportThemeProfile();
        applyAppearance(settings, mediaMap);
        onSettingsChanged(settings);
        showToast(t('settings.importThemeOk'), 'success');
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const resetBtn = el('button', { className: 'btn btn-ghost btn-sm' }, icon('refresh', 13), t('settings.resetAppearanceBtn'));
    resetBtn.addEventListener('click', async () => {
      settings.theme = 'emerald';
      settings.customAccent = '';
      settings.cornerStyle = 'rounded';
      settings.density = 'comfortable';
      settings.consoleFontSize = 13;
      settings.reduceMotion = false;
      settings.wallpaperBlur = 8;
      settings.wallpaperOpacity = 30;
      await persist(true);
      showToast(t('settings.resetAppearanceOk'), 'info');
      render();
    });

    body.append(
      makePaneHeader(t('settings.tabAppearance'), t('settings.appearanceSubtitle')),
      makeSection(t('settings.themeLabel'), null, themeGrid),
      makeSection(t('settings.accentLabel'), null, accentRow),
      makeSection(
        t('settings.wallpaperLabel'),
        null,
        el('p', { className: 'settings-section-desc' }, t('settings.wallpaperGalleryHint')),
        wpGallery,
        wpBox,
      ),
      makeSection(
        t('settings.cornersLabel'),
        null,
        cornerGrid,
        el('label', { className: 'field-label', style: 'margin-top:6px;' }, t('settings.densityLabel')),
        densityGrid,
        makeToggleRow(t('settings.reduceMotionTitle'), t('settings.reduceMotionDesc'), Boolean(settings.reduceMotion), (v) => {
          settings.reduceMotion = v;
          void persist(true);
        }),
      ),
      makeSection(t('settings.consoleFontLabel'), fontBadge, fontSlider, fontSample),
      makeSection(
        t('settings.profileShareHint'),
        el('div', { className: 'input-row' }, exportBtn, importBtn, resetBtn),
      ),
    );
  };

  const renderJavaTab = () => {
    const javaBox = el('div', { className: 'list-box' });
    for (const item of MANAGED_JAVAS) {
      const existing = jdks.find((j) => j.majorVersion === item.major);
      const managed = jdks.find((j) => j.majorVersion === item.major && j.isManaged);

      const actionWrap = el('div', { className: 'list-actions' });
      if (managed) {
        const rmBtn = el('button', { className: 'btn btn-sm btn-danger-outline', disabled: installingMajor !== 0 }, t('settings.javaUninstall'));
        rmBtn.addEventListener('click', async () => {
          try {
            await RemovePortableJava(item.major);
            jdks = await DetectJavaInstallations();
            onJavaChanged(jdks);
            showToast(t('settings.javaUninstalled', { major: item.major }), 'info');
            render();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });
        actionWrap.append(el('span', { className: 'badge badge-ok' }, t('settings.javaPortableReady')), rmBtn);
      } else {
        if (existing) {
          actionWrap.appendChild(el('span', { className: 'badge badge-ok' }, t('settings.javaSystem', { version: existing.version })));
        }
        const dlBtn = el(
          'button',
          { className: `btn btn-primary btn-sm${installingMajor === item.major ? ' btn-loading' : ''}`, disabled: installingMajor !== 0 },
          icon('download', 13),
          installingMajor === item.major ? t('settings.javaInstalling') : t('settings.javaInstallBtn', { major: item.major }),
        );
        dlBtn.addEventListener('click', async () => {
          installingMajor = item.major;
          render();
          try {
            const installed = await InstallPortableJava(item.major);
            jdks = await DetectJavaInstallations();
            onJavaChanged(jdks);
            showToast(t('settings.javaInstalled', { major: installed.majorVersion }), 'success');
          } catch (err) {
            showToast(errorMessage(err), 'error', 5000);
          } finally {
            installingMajor = 0;
            progressWrap.style.display = 'none';
            render();
          }
        });
        actionWrap.appendChild(dlBtn);
      }

      javaBox.appendChild(
        el(
          'div',
          { className: 'list-row' },
          el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, `Java ${item.major} (Eclipse Temurin)`), el('span', { className: 'list-sub' }, item.desc)),
          actionWrap,
        ),
      );
    }

    body.append(
      makePaneHeader(t('settings.tabJava'), t('settings.javaSubtitle')),
      makeSection(
        t('settings.javaTitle'),
        null,
        el('p', { className: 'settings-section-desc' }, t('settings.javaDesc')),
        progressWrap,
        javaBox,
      ),
    );
  };

  const loadAssistantData = async (forceModels = false) => {
    aiLoaded = true;
    if (forceModels) aiModelsRefreshing = true;
    try {
      const [st, catalog] = await Promise.all([
        GetAssistantStatus(),
        ListAssistantFreeModels(forceModels).catch(() => [] as model.AssistantFreeModel[]),
      ]);
      aiStatus = st;
      aiModels = catalog || [];
    } catch {
      // Keep UI responsive
    } finally {
      aiModelsRefreshing = false;
    }
    if (activeTab === 'assistant') render();
  };

  const renderAssistantTab = () => {
    if (!aiLoaded) {
      void loadAssistantData(false);
    }

    const activeMode = settings.assistantMode || 'cloud';
    const modeGrid = el('div', { className: 'grid-3' });
    for (const m of [
      { id: 'cloud', label: t('assistant.modeCloudShort'), sub: t('assistant.modeCloudDesc') },
      { id: 'instant', label: t('assistant.modeInstant'), sub: t('assistant.modeInstantDesc') },
      { id: 'external', label: t('assistant.modeExternal'), sub: t('assistant.modeExternalDesc') },
    ]) {
      const b = el(
        'button',
        { className: `choice-card${activeMode === m.id ? ' active' : ''}` },
        el('span', {}, m.label),
        el('span', { className: 'choice-sub' }, m.sub),
      );
      b.addEventListener('click', async () => {
        settings.assistantMode = m.id;
        await persist(true);
        await loadAssistantData(false);
      });
      modeGrid.appendChild(b);
    }

    // Cloudflare Workers AI model selector
    const modelSel = el('select', { className: 'input' }) as HTMLSelectElement;
    const currentModelId = settings.assistantModelId || '@cf/meta/llama-4-scout-17b-16e-instruct';
    const list = aiModels.length > 0
      ? aiModels
      : [new model.AssistantFreeModel({ id: currentModelId, name: currentModelId, provider: 'meta', recommended: true })];
    let hasCur = false;
    for (const fm of list) {
      if (fm.id === currentModelId) hasCur = true;
      const ctxLabel = fm.contextLength >= 1000 ? ` · ${Math.round(fm.contextLength / 1000)}K` : '';
      const label = `${fm.recommended ? '★ ' : ''}${fm.name}${ctxLabel}`;
      modelSel.appendChild(el('option', { value: fm.id, selected: fm.id === currentModelId }, label));
    }
    if (!hasCur && currentModelId) {
      modelSel.appendChild(el('option', { value: currentModelId, selected: true }, currentModelId));
    }
    modelSel.addEventListener('change', () => {
      settings.assistantModelId = modelSel.value;
      void persist(true);
    });

    const refreshModelsBtn = el(
      'button',
      { className: `btn btn-ghost btn-sm${aiModelsRefreshing ? ' btn-loading' : ''}`, disabled: aiModelsRefreshing },
      icon('refresh', 13),
      aiModelsRefreshing ? t('common.loading') : t('assistant.refreshModels'),
    );
    refreshModelsBtn.addEventListener('click', () => {
      void loadAssistantData(true);
    });

    // Legacy local cache cleanup banner (if old llama-server/GGUF files remain in tools/ai)
    let legacyCard: HTMLElement | null = null;
    if (aiStatus && aiStatus.legacyCacheBytes > 0) {
      const cleanBtn = el('button', { className: 'btn btn-danger btn-sm' }, icon('trash', 13), t('assistant.cleanLegacyBtn'));
      cleanBtn.addEventListener('click', async () => {
        const ok = await showConfirmDialog({
          title: t('assistant.cleanLegacyTitle'),
          message: t('assistant.cleanLegacyConfirm', { size: formatBytes(aiStatus?.legacyCacheBytes || 0) }),
          confirmText: t('common.delete'),
          danger: true,
        });
        if (!ok) return;
        try {
          await ClearLegacyAssistantCache();
          showToast(t('assistant.cleanLegacyOk'), 'success');
          await loadAssistantData(false);
        } catch (err) {
          showToast(errorMessage(err), 'error');
        }
      });
      legacyCard = el(
        'div',
        { className: 'list-row' },
        el(
          'div',
          { className: 'list-main' },
          el('span', { className: 'list-title' }, t('assistant.cleanLegacyTitle')),
          el('span', { className: 'list-sub' }, t('assistant.cleanLegacyDesc', { size: formatBytes(aiStatus.legacyCacheBytes) })),
        ),
        cleanBtn,
      );
    }

    // External Loopback (Ollama / LM Studio)
    const extUrlInput = el('input', {
      type: 'text',
      className: 'input',
      value: settings.assistantExternalUrl || '',
      placeholder: 'http://127.0.0.1:11434',
    }) as HTMLInputElement;
    extUrlInput.addEventListener('input', () => {
      settings.assistantExternalUrl = extUrlInput.value;
      void persist(false);
    });

    const extModelInput = el('input', {
      type: 'text',
      className: 'input',
      value: settings.assistantExternalModel || '',
      placeholder: t('assistant.externalModelPlaceholder'),
    }) as HTMLInputElement;
    extModelInput.addEventListener('input', () => {
      settings.assistantExternalModel = extModelInput.value;
      void persist(false);
    });

    const detectBtn = el('button', { className: `btn btn-ghost btn-sm${aiProbing ? ' btn-loading' : ''}`, disabled: aiProbing }, icon('refresh', 13), aiProbing ? t('common.loading') : t('assistant.detectProvidersBtn'));
    detectBtn.addEventListener('click', async () => {
      aiProbing = true;
      render();
      try {
        aiProviders = (await DetectAssistantProviders()) || [];
        const found = aiProviders.find((p) => p.reachable);
        if (!found) {
          showToast(t('assistant.noProvidersFound'), 'info');
        } else {
          showToast(t('assistant.providerDetected', { name: found.name, count: (found.models || []).length }), 'success');
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      } finally {
        aiProbing = false;
        render();
      }
    });

    const providersBox = el('div', { className: 'list-box', style: 'margin-top:8px;' });
    for (const pv of aiProviders) {
      const pActions = el('div', { className: 'input-row' });
      if (pv.reachable && pv.models && pv.models.length > 0) {
        const usePvBtn = el('button', { className: 'btn btn-primary btn-xs' }, t('assistant.useProvider'));
        usePvBtn.addEventListener('click', async () => {
          settings.assistantExternalUrl = pv.baseUrl;
          settings.assistantExternalModel = pv.models![0];
          settings.assistantMode = 'external';
          await persist(true);
          await loadAssistantData(false);
        });
        pActions.append(el('span', { className: 'badge badge-ok' }, `${pv.models.length}`), usePvBtn);
      } else {
        pActions.appendChild(el('span', { className: 'badge badge-neutral' }, pv.reachable ? t('assistant.noModelsListed') : t('status.offline')));
      }
      providersBox.appendChild(
        el(
          'div',
          { className: 'list-row' },
          el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, pv.name), el('span', { className: 'list-sub' }, pv.baseUrl)),
          pActions,
        ),
      );
    }

    body.append(
      makePaneHeader(t('settings.tabAssistant'), t('settings.assistantSubtitle')),
      makeSection(
        t('assistant.settingsModeLabel'),
        null,
        el('p', { className: 'settings-section-desc' }, t('assistant.settingsModeHint')),
        modeGrid,
      ),
      makeSection(
        t('assistant.settingsCatalogLabel'),
        refreshModelsBtn,
        el('p', { className: 'settings-section-desc' }, t('assistant.settingsCatalogHint')),
        modelSel,
      ),
      makeSection(
        t('assistant.externalTitle'),
        detectBtn,
        el('p', { className: 'settings-section-desc' }, t('assistant.externalHint')),
        el('div', { className: 'grid-2' }, extUrlInput, extModelInput),
        aiProviders.length > 0 ? providersBox : null,
      ),
    );
    if (legacyCard) {
      body.appendChild(makeSection(t('assistant.cleanLegacyTitle'), null, el('div', { className: 'list-box' }, legacyCard)));
    }
  };

  const render = () => {
    modalTitle.textContent = t('settings.title');
    closeBtn.textContent = t('common.close');
    closeIconBtn.title = t('common.close');
    closeIconBtn.setAttribute('aria-label', t('common.close'));
    footerMeta.textContent = `CraftDeck v${appVersion} · Go + Wails v2`;
    renderNavBar();
    clearChildren(body);
    if (activeTab === 'general') renderGeneralTab();
    else if (activeTab === 'accounts') renderAccountsTab();
    else if (activeTab === 'notifications') renderNotificationsTab();
    else if (activeTab === 'appearance') renderAppearanceTab();
    else if (activeTab === 'assistant') renderAssistantTab();
    else renderJavaTab();
  };

  const tryClose = () => {
    if (installingMajor === 0) cleanup();
  };

  closeBtn.addEventListener('click', tryClose);
  closeIconBtn.addEventListener('click', tryClose);
  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop) tryClose();
  });

  const modal = el(
    'div',
    { className: 'modal modal-settings' },
    el('div', { className: 'modal-header' }, modalTitle, closeIconBtn),
    el('div', { className: 'settings-shell' }, navHost, body),
    el('div', { className: 'modal-footer modal-footer-split' }, footerMeta, closeBtn),
  );
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);
  render();
}
