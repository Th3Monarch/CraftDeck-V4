import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import {
  clearChildren,
  copyToClipboard,
  el,
  formatMemoryMB,
  getServerTypeMeta,
} from '../utils/dom';
import { createPlayerAvatar, createServerEmblem, createServerVisual, icon } from '../utils/icons';
import { createAccountAvatarEl, createDiscordAvatarEl } from '../utils/socialLinks';
import { resolveWallpaperUrl } from '../utils/theme';
import { showToast } from './toast';
import { openUpdateModal } from './updateModal';

export interface HomeViewCallbacks {
  onOpenServer: (id: string) => void;
  onQuickStart: (inst: model.ServerInstance) => void | Promise<void>;
  onQuickStop: (inst: model.ServerInstance) => void | Promise<void>;
  onNewServer: () => void;
  onImportServer: () => void;
}

type LibraryFilter = 'all' | 'running' | 'plugins' | 'mods' | 'vanilla' | `tag:${string}`;

export function renderHomeView(
  container: HTMLElement,
  servers: model.ServerInstance[],
  statuses: Record<string, model.ServerStatus>,
  javaList: model.JavaInstallation[],
  sysInfo: model.SystemInfo,
  settings: model.AppSettings,
  mediaMap: Record<string, string>,
  appUpdate: model.AppUpdateInfo | null,
  onOpenRelease: (url: string) => void,
  cb: HomeViewCallbacks,
): void {
  clearChildren(container);

  let activeFilter: LibraryFilter = 'all';
  let searchQuery = '';

  const runningCount = servers.filter((s) => statuses[s.id]?.running).length;
  const topJava = javaList[0];

  const newHeroBtn = el('button', { className: 'btn btn-primary btn-lg' }, icon('plus', 16), t('home.createBtn'));
  newHeroBtn.addEventListener('click', cb.onNewServer);

  const importHeroBtn = el('button', { className: 'btn btn-lg' }, icon('import', 16), t('home.importBtn'));
  importHeroBtn.addEventListener('click', cb.onImportServer);

  const serverCountLabel =
    servers.length === 1 ? t('home.serverCountOne') : t('home.serverCountMany', { count: servers.length });

  const activeProfile =
    (settings.profiles || []).find((p) => p.id === settings.activeProfileId) ||
    (settings.profiles || [])[0] ||
    null;
  const accountProfile = settings.accountProfile?.id ? settings.accountProfile : null;
  const discordProfile = settings.discordProfile?.id ? settings.discordProfile : null;
  const nick = (activeProfile?.minecraftNick || settings.userNickname || '').trim();
  const heroName = activeProfile
    ? activeProfile.name
    : accountProfile
      ? accountProfile.displayName || accountProfile.minecraftUsername || accountProfile.username || accountProfile.email || ''
      : discordProfile
        ? discordProfile.globalName || discordProfile.username
        : nick;
  const eyebrowAvatar = activeProfile
    ? activeProfile.avatar === 'mc' && nick
      ? createPlayerAvatar(nick, 24)
      : activeProfile.avatar === 'account' && accountProfile
        ? createAccountAvatarEl(accountProfile.avatarUrl, accountProfile.minecraftUuid, heroName, 24)
        : createServerEmblem(activeProfile.avatar || 'nb_cube3d', 'vanilla', 24)
    : accountProfile
      ? createAccountAvatarEl(accountProfile.avatarUrl, accountProfile.minecraftUuid, heroName, 24)
      : discordProfile
        ? createDiscordAvatarEl(discordProfile.avatarUrl, heroName, 24, discordProfile.accentColor)
        : createPlayerAvatar(nick, 24);
  const eyebrowNode = heroName
    ? el(
        'div',
        { className: 'hero-profile-row' },
        eyebrowAvatar,
        el('div', { className: 'hero-eyebrow' }, t('home.welcomeUser', { name: heroName })),
      )
    : el('div', { className: 'hero-eyebrow' }, icon('sparkles', 14), t('home.eyebrow'));

  const heroTitleText = (settings.dashboardTitle || '').trim() || t('home.title');

  const hero = el(
    'section',
    { className: 'hero-banner' },
    el(
      'div',
      { className: 'hero-copy' },
      eyebrowNode,
      el('h1', { className: 'hero-title' }, heroTitleText),
      el('p', { className: 'hero-desc' }, t('home.desc')),
      el(
        'div',
        { className: 'hero-stats' },
        el('span', { className: 'hero-pill' }, serverCountLabel),
        el(
          'span',
          { className: 'hero-pill' },
          el('span', { className: `status-dot ${runningCount > 0 ? 'running' : ''}` }),
          t('home.onlineCount', { count: runningCount }),
        ),
        el(
          'span',
          { className: 'hero-pill' },
          topJava ? t('home.javaPill', { major: topJava.majorVersion, vendor: topJava.vendor }) : t('home.noJavaPill'),
        ),
        el('span', { className: 'hero-pill' }, t('home.hostRam', { ram: formatMemoryMB(sysInfo.totalRamMB) })),
      ),
    ),
    el('div', { className: 'hero-actions' }, newHeroBtn, importHeroBtn),
  );

  const scrollWrap = el('div', { className: 'home-scroll' });
  if (appUpdate && appUpdate.hasUpdate) {
    const updActions = el('div', { className: 'input-row' });
    const viewUpdBtn = el(
      'button',
      { type: 'button', className: 'btn btn-primary btn-sm' },
      icon(appUpdate.canAutoUpdate ? 'download' : 'sparkles', 13),
      appUpdate.canAutoUpdate
        ? t('updateModal.openAndUpdateBtn', { version: appUpdate.latestVersion })
        : t('home.downloadVersion', { version: appUpdate.latestVersion }),
    );
    viewUpdBtn.addEventListener('click', () => openUpdateModal(appUpdate, onOpenRelease));
    updActions.append(viewUpdBtn);
    const betaChip =
      appUpdate.isPrerelease || appUpdate.channel === 'beta'
        ? el('span', { className: 'badge badge-warn', style: 'margin-left:8px;' }, 'BETA')
        : null;
    scrollWrap.appendChild(
      el(
        'div',
        { className: 'update-banner' },
        el(
          'span',
          {},
          t('home.updateBanner', { latest: appUpdate.latestVersion, current: appUpdate.currentVersion }),
          betaChip,
        ),
        updActions,
      ),
    );
  }
  scrollWrap.appendChild(hero);

  if (servers.length === 0) {
    scrollWrap.appendChild(
      el(
        'div',
        { className: 'onboarding-grid' },
        el(
          'div',
          { className: 'onboarding-step' },
          el('div', { className: 'onboarding-num' }, '1'),
          el('h4', {}, t('home.step1Title')),
          el('p', {}, t('home.step1Desc')),
        ),
        el(
          'div',
          { className: 'onboarding-step' },
          el('div', { className: 'onboarding-num' }, '2'),
          el('h4', {}, t('home.step2Title')),
          el('p', {}, t('home.step2Desc')),
        ),
        el(
          'div',
          { className: 'onboarding-step' },
          el('div', { className: 'onboarding-num' }, '3'),
          el('h4', {}, t('home.step3Title')),
          el('p', {}, t('home.step3Desc')),
        ),
      ),
    );
    container.appendChild(scrollWrap);
    return;
  }

  // Collect unique user-defined server tags for quick filter pills
  const uniqueTags: string[] = [];
  const tagSeen = new Set<string>();
  for (const s of servers) {
    for (const tg of s.tags || []) {
      const low = tg.toLowerCase();
      if (!tagSeen.has(low)) {
        tagSeen.add(low);
        uniqueTags.push(tg);
      }
    }
  }

  const filters: Array<{ id: LibraryFilter; label: string }> = [
    { id: 'all', label: t('home.filterAll') },
    { id: 'running', label: t('home.filterRunning') },
    { id: 'plugins', label: t('home.filterPlugins') },
    { id: 'mods', label: t('home.filterMods') },
    { id: 'vanilla', label: t('home.filterVanilla') },
    ...uniqueTags.slice(0, 6).map((tg) => ({ id: `tag:${tg.toLowerCase()}` as LibraryFilter, label: `#${tg}` })),
  ];

  const filterGroup = el('div', { className: 'filter-group' });
  const filterBtns = new Map<LibraryFilter, HTMLButtonElement>();
  const grid = el('div', { className: 'instance-grid' });

  const renderCards = () => {
    clearChildren(grid);
    const q = searchQuery.trim().toLowerCase();
    const filtered = servers.filter((srv) => {
      const meta = getServerTypeMeta(srv.type);
      const running = Boolean(statuses[srv.id]?.running);
      if (activeFilter === 'running' && !running) return false;
      if (activeFilter === 'plugins' && meta.category !== 'plugins') return false;
      if (activeFilter === 'mods' && meta.category !== 'mods') return false;
      if (activeFilter === 'vanilla' && meta.category !== 'vanilla') return false;
      if (activeFilter.startsWith('tag:')) {
        const want = activeFilter.slice(4);
        if (!(srv.tags || []).some((tg) => tg.toLowerCase() === want)) return false;
      }
      if (q) {
        const inTags = (srv.tags || []).some((tg) => tg.toLowerCase().includes(q));
        if (
          !srv.name.toLowerCase().includes(q) &&
          !(srv.mcVersion || '').toLowerCase().includes(q) &&
          !srv.type.toLowerCase().includes(q) &&
          !inTags
        ) {
          return false;
        }
      }
      return true;
    });

    if (filtered.length === 0) {
      grid.appendChild(el('div', { className: 'empty-box' }, t('home.noMatches')));
      return;
    }

    for (const srv of filtered) {
      const meta = getServerTypeMeta(srv.type);
      const st = statuses[srv.id];
      const isRunning = Boolean(st?.running);
      const isStopping = Boolean(st?.stopping);
      const port = srv.port || 25565;
      const addr = `localhost:${port}`;

      const statusBadge = el(
        'span',
        { className: `badge ${isStopping ? 'badge-warn' : isRunning ? 'badge-ok' : 'badge-neutral'}` },
        el('span', { className: `status-dot ${isStopping ? 'stopping' : isRunning ? 'running' : ''}` }),
        isStopping
          ? t('status.stopping')
          : isRunning
            ? t('status.onlinePlayersShort', { count: st.playerCount || 0 })
            : t('status.offline'),
      );

      const bannerUrl = resolveWallpaperUrl(srv.customBanner, mediaMap);
      const accentHex = srv.accentColor || meta.accentHex;
      const banner = el('div', { className: `tile-banner${bannerUrl ? ' has-custom-banner' : ''}` }, statusBadge);
      if (bannerUrl) {
        banner.style.backgroundImage = `url("${bannerUrl}")`;
      } else {
        banner.style.background = `linear-gradient(135deg, ${accentHex}44 0%, rgba(15,20,28,0.68) 100%)`;
      }

      const addrChip = el('button', { className: 'addr-chip', title: t('home.copyAddrTooltip') }, icon('copy', 12), addr);
      addrChip.addEventListener('click', async (e) => {
        e.stopPropagation();
        await copyToClipboard(addr);
        showToast(t('common.addressCopied', { value: addr }), 'success', 2200);
      });

      const actionBtn = isRunning
        ? el('button', { className: `btn btn-danger btn-sm${isStopping ? ' btn-loading' : ''}`, disabled: isStopping }, icon('stop', 12), isStopping ? t('status.stopping') : t('header.stopBtn'))
        : el('button', { className: 'btn btn-primary btn-sm' }, icon('play', 12), t('header.startShort'));

      actionBtn.addEventListener('click', async (e) => {
        e.stopPropagation();
        if (isRunning) {
          await cb.onQuickStop(srv);
        } else {
          await cb.onQuickStart(srv);
        }
      });

      const tagBadges = (srv.tags || []).slice(0, 3).map((tg) =>
        el('span', { className: 'tag-chip' }, `#${tg}`),
      );

      const tile = el(
        'article',
        { className: `instance-tile${isRunning ? ' is-running' : ''}` },
        banner,
        el(
          'div',
          { className: 'tile-content' },
          el(
            'div',
            { className: 'tile-head' },
            el('div', { className: 'tile-icon-frame' }, createServerVisual(srv.customIcon, srv.icon, srv.type, mediaMap, 46)),
            el('div', { className: 'tile-name' }, srv.name),
          ),
          el(
            'div',
            { className: 'tile-tags' },
            el('span', { className: `badge ${meta.colorClass}` }, meta.label),
            el('span', { className: 'badge badge-neutral' }, srv.mcVersion || '—'),
            el('span', { className: 'badge badge-neutral' }, formatMemoryMB(srv.memoryMB || 2048)),
            ...tagBadges,
          ),
          el('div', { className: 'tile-footer' }, addrChip, actionBtn),
        ),
      );
      if (srv.accentColor) {
        tile.style.borderColor = `${srv.accentColor}55`;
      }

      tile.addEventListener('click', () => cb.onOpenServer(srv.id));
      grid.appendChild(tile);
    }
  };

  for (const f of filters) {
    const btn = el(
      'button',
      { className: `filter-pill${f.id === activeFilter ? ' active' : ''}` },
      f.label,
    ) as HTMLButtonElement;
    btn.addEventListener('click', () => {
      activeFilter = f.id;
      filterBtns.forEach((b, k) => b.classList.toggle('active', k === f.id));
      renderCards();
    });
    filterBtns.set(f.id, btn);
    filterGroup.appendChild(btn);
  }

  const searchInput = el('input', {
    type: 'text',
    className: 'input',
    placeholder: t('home.searchPlaceholder'),
  }) as HTMLInputElement;
  searchInput.addEventListener('input', () => {
    searchQuery = searchInput.value;
    renderCards();
  });

  const toolbar = el(
    'div',
    { className: 'library-toolbar' },
    filterGroup,
    el('div', { className: 'search-wrap' }, icon('search', 15), searchInput),
  );

  renderCards();
  scrollWrap.append(toolbar, grid);
  container.appendChild(scrollWrap);
}
