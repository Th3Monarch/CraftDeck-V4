import {
  CheckAppUpdate,
  ClearAppWallpaper,
  ClearLegacyAssistantCache,
  DetectAssistantProviders,
  DetectJavaInstallations,
  ExportThemeProfile,
  GetAssistantStatus,
  GetDiscordStatus,
  ImportThemeProfile,
  InstallAppUpdate,
  InstallPortableJava,
  ListAssistantFreeModels,
  LoginWithDiscord,
  LogoutDiscord,
  OpenExternalURL,
  RemovePortableJava,
  SaveAppSettings,
  UploadAppWallpaper,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOff, EventsOn } from '../../wailsjs/runtime/runtime';
import { setLanguage, t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes, formatSpeed } from '../utils/dom';
import { createPlayerAvatar, icon } from '../utils/icons';
import { localizeProgressMessage } from '../utils/localize';
import { buildSocialLinksRow, createDiscordAvatarEl } from '../utils/socialLinks';
import { playEventSound } from '../utils/sounds';
import { ACCENT_SWATCHES, applyAppearance, getResolvedAccentPreviewHex, resolveWallpaperUrl, THEME_PRESETS, WALLPAPER_PRESETS } from '../utils/theme';
import { closeActiveColorPicker, createColorPicker } from './colorPicker';
import { showConfirmDialog, showToast } from './toast';

interface ProgressPayload {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
  speedBps: number;
}

type SettingsTab = 'general' | 'appearance' | 'java' | 'assistant';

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

  const cleanup = () => {
    closeActiveColorPicker();
    EventsOff('java:install-progress');
    if (unsubAiStatus) unsubAiStatus();
    if (unsubDiscordStatus) unsubDiscordStatus();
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
    if (activeTab === 'general') render();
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
  const tabsHost = el('div', { className: 'settings-tabs' });
  const body = el('div', { className: 'modal-body' });
  const closeBtn = el('button', { className: 'btn btn-primary' }, t('common.close'));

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

  const renderTabsBar = () => {
    clearChildren(tabsHost);
    const tabs: Array<{ id: SettingsTab; label: string; ico: 'settings' | 'palette' | 'cpu' | 'sparkles' }> = [
      { id: 'general', label: t('settings.tabGeneral'), ico: 'settings' },
      { id: 'appearance', label: t('settings.tabAppearance'), ico: 'palette' },
      { id: 'java', label: t('settings.tabJava'), ico: 'cpu' },
      { id: 'assistant', label: t('settings.tabAssistant'), ico: 'sparkles' },
    ];
    for (const tb of tabs) {
      const btn = el(
        'button',
        { className: `settings-tab-btn${activeTab === tb.id ? ' active' : ''}` },
        icon(tb.ico, 14),
        tb.label,
      );
      btn.addEventListener('click', () => {
        activeTab = tb.id;
        render();
      });
      tabsHost.appendChild(btn);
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
    if (activeTab === 'general') render();
  };

  const renderGeneralTab = () => {
    if (!discordLoaded) {
      void loadDiscordStatus();
    }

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
        { className: `choice-card${settings.language === ln.id ? ' active' : ''}` },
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
          { className: 'toggle-grid', style: 'margin-top:8px;' },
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
        { type: 'button', className: 'btn discord-login-btn', disabled: discordLoggingIn },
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
          if (activeTab === 'general') render();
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

    // Personal Profile (Nickname + Custom Dashboard Title)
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

    const testSoundBtn = el('button', { className: 'btn btn-sm' }, icon('volume', 13), t('settings.testSoundBtn'));
    testSoundBtn.addEventListener('click', () => playEventSound('test', true));

    const checkUpdBtn = el('button', { className: 'btn btn-sm' }, icon('refresh', 13), t('settings.checkUpdatesBtn'));
    checkUpdBtn.addEventListener('click', async () => {
      checkUpdBtn.disabled = true;
      try {
        const res = await CheckAppUpdate();
        if (res.hasUpdate) {
          if (res.canAutoUpdate) {
            const { confirmed } = await showConfirmDialog({
              title: t('settings.autoUpdateTitle'),
              message: t('settings.autoUpdateConfirm', { version: res.latestVersion }),
              confirmText: t('settings.autoUpdateNowBtn'),
              cancelText: t('common.cancel'),
            });
            if (confirmed) {
              showToast(t('home.updateStartedToast'), 'info', 4500);
              await InstallAppUpdate();
            }
          } else {
            showToast(t('settings.newVersionToast', { version: res.latestVersion }), 'success', 5000);
            await OpenExternalURL(res.releaseUrl);
          }
        } else {
          showToast(t('settings.upToDateToast', { version: res.currentVersion }), 'info');
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      } finally {
        checkUpdBtn.disabled = false;
      }
    });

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

    body.append(
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.langLabel')), langGrid),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('discord.sectionLabel')), discordCard),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.profileTitle')), profileBox),
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.communityTitle')),
        el('span', { className: 'field-hint' }, t('settings.communityDesc')),
        buildSocialLinksRow(false),
      ),
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'card-header' }, el('label', { className: 'field-label' }, t('settings.curseForgeTitle')), cfConsoleBtn),
        cfKeyInput,
        el('span', { className: 'field-hint' }, t('settings.curseForgeDesc')),
      ),
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'card-header' }, el('label', { className: 'field-label' }, t('settings.alertsTitle')), testSoundBtn),
        el(
          'div',
          { className: 'toggle-grid' },
          makeToggleRow(t('settings.soundTitle'), t('settings.soundDesc'), Boolean(settings.soundEnabled), (v) => {
            settings.soundEnabled = v;
            if (v) playEventSound('test', true);
            void persist(true);
          }),
          makeToggleRow(t('settings.notifyStartTitle'), t('settings.notifyStartDesc'), Boolean(settings.notifyOnStart), (v) => {
            settings.notifyOnStart = v;
            void persist(true);
          }),
          makeToggleRow(t('settings.notifyJoinTitle'), t('settings.notifyJoinDesc'), Boolean(settings.notifyOnPlayerJoin), (v) => {
            settings.notifyOnPlayerJoin = v;
            void persist(true);
          }),
          makeToggleRow(t('settings.notifyCrashTitle'), t('settings.notifyCrashDesc'), Boolean(settings.notifyOnCrash), (v) => {
            settings.notifyOnCrash = v;
            void persist(true);
          }),
        ),
      ),
      el(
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
      ),
      el(
        'div',
        { className: 'card-header' },
        el('span', { className: 'field-hint' }, `CraftDeck v${appVersion} · Go + Wails v2`),
        checkUpdBtn,
      ),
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
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.themeLabel')), themeGrid),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.accentLabel')), accentRow),
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.wallpaperLabel')),
        el('span', { className: 'field-hint' }, t('settings.wallpaperGalleryHint')),
        wpGallery,
        wpBox,
      ),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.cornersLabel')), cornerGrid),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.densityLabel')), densityGrid),
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'card-header' }, el('label', { className: 'field-label' }, t('settings.consoleFontLabel')), fontBadge),
        fontSlider,
        fontSample,
      ),
      makeToggleRow(t('settings.reduceMotionTitle'), t('settings.reduceMotionDesc'), Boolean(settings.reduceMotion), (v) => {
        settings.reduceMotion = v;
        void persist(true);
      }),
      el(
        'div',
        { className: 'card-header' },
        el('span', { className: 'field-hint' }, t('settings.profileShareHint')),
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
          { className: 'btn btn-primary btn-sm', disabled: installingMajor !== 0 },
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
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.javaTitle')),
        el('span', { className: 'field-hint' }, t('settings.javaDesc')),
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
      { className: 'btn btn-ghost btn-sm', disabled: aiModelsRefreshing },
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

    const detectBtn = el('button', { className: 'btn btn-ghost btn-sm', disabled: aiProbing }, icon('refresh', 13), aiProbing ? t('common.loading') : t('assistant.detectProvidersBtn'));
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
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('assistant.settingsModeLabel')),
        el('span', { className: 'field-hint' }, t('assistant.settingsModeHint')),
        modeGrid,
      ),
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'input-row', style: 'justify-content:space-between;' }, el('label', { className: 'field-label', style: 'margin:0;' }, t('assistant.settingsCatalogLabel')), refreshModelsBtn),
        el('span', { className: 'field-hint' }, t('assistant.settingsCatalogHint')),
        modelSel,
      ),
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'input-row', style: 'justify-content:space-between;' }, el('label', { className: 'field-label', style: 'margin:0;' }, t('assistant.externalTitle')), detectBtn),
        el('span', { className: 'field-hint' }, t('assistant.externalHint')),
        el('div', { className: 'grid-2' }, extUrlInput, extModelInput),
        aiProviders.length > 0 ? providersBox : null,
      ),
    );
    if (legacyCard) {
      body.appendChild(el('div', { className: 'field' }, el('div', { className: 'list-box' }, legacyCard)));
    }
  };

  const render = () => {
    modalTitle.textContent = t('settings.title');
    closeBtn.textContent = t('common.close');
    renderTabsBar();
    clearChildren(body);
    if (activeTab === 'general') renderGeneralTab();
    else if (activeTab === 'appearance') renderAppearanceTab();
    else if (activeTab === 'assistant') renderAssistantTab();
    else renderJavaTab();
  };

  closeBtn.addEventListener('click', () => {
    if (installingMajor === 0) cleanup();
  });
  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop && installingMajor === 0) cleanup();
  });

  const modal = el(
    'div',
    { className: 'modal' },
    el('div', { className: 'modal-header' }, modalTitle),
    el('div', { style: 'padding: 12px 20px 0;' }, tabsHost),
    body,
    el('div', { className: 'modal-footer' }, closeBtn),
  );
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);
  render();
}
