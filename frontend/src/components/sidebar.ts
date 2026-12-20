import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, formatMemoryMB, getServerTypeMeta } from '../utils/dom';
import { createBrandLogo, createPlayerAvatar, createServerVisual, icon } from '../utils/icons';
import { buildSocialLinksRow, createDiscordAvatarEl } from '../utils/socialLinks';

export interface SidebarCallbacks {
  onGoHome: () => void;
  onSelect: (id: string) => void;
  onNewServer: () => void;
  onImportServer: () => void;
  onToggleAssistant: () => void;
  onOpenSettings: (tab?: 'general' | 'appearance' | 'java' | 'assistant') => void;
}

export function renderSidebar(
  container: HTMLElement,
  servers: model.ServerInstance[],
  statuses: Record<string, model.ServerStatus>,
  selectedId: string | null,
  javaList: model.JavaInstallation[],
  sysInfo: model.SystemInfo,
  settings: model.AppSettings,
  mediaMap: Record<string, string>,
  cb: SidebarCallbacks,
): void {
  clearChildren(container);

  const brand = el(
    'div',
    { className: 'brand', title: t('nav.homeTooltip') },
    el('div', { className: 'brand-cube' }, createBrandLogo(32)),
    el(
      'div',
      {},
      el('div', { className: 'brand-title' }, 'CraftDeck'),
      el('div', { className: 'brand-sub' }, `v${sysInfo.appVersion || '4.0.0'}`),
    ),
  );
  brand.addEventListener('click', cb.onGoHome);

  const discordProfile = settings.discordProfile?.id ? settings.discordProfile : null;
  const nick = (settings.userNickname || '').trim();
  const displayName = discordProfile
    ? discordProfile.globalName || discordProfile.username
    : nick;
  const subLabel = discordProfile
    ? `@${discordProfile.username}`
    : t('nav.profileTag');
  const avatarNode = discordProfile
    ? createDiscordAvatarEl(discordProfile.avatarUrl, displayName, 28, discordProfile.accentColor)
    : createPlayerAvatar(nick, 28);

  const profileChip = displayName
    ? el(
        'div',
        { className: 'profile-chip', style: 'cursor:pointer;', title: t('nav.settings') },
        avatarNode,
        el(
          'div',
          { style: 'min-width:0;flex:1;' },
          el('div', { className: 'profile-chip-name' }, displayName),
          el('div', { className: 'profile-chip-sub' }, subLabel),
        ),
      )
    : null;
  if (profileChip) {
    profileChip.addEventListener('click', () => cb.onOpenSettings('general'));
  }

  const homeBtn = el(
    'button',
    { className: `nav-item${selectedId === null ? ' active' : ''}` },
    icon('home', 16),
    t('nav.home'),
  );
  homeBtn.addEventListener('click', cb.onGoHome);

  const newBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('plus', 14), t('nav.new'));
  newBtn.addEventListener('click', cb.onNewServer);

  const importBtn = el('button', { className: 'btn btn-ghost btn-sm' }, icon('import', 14), t('nav.import'));
  importBtn.addEventListener('click', cb.onImportServer);

  const navPrimary = el(
    'div',
    { className: 'nav-primary' },
    homeBtn,
    el('div', { className: 'sidebar-cta-row' }, newBtn, importBtn),
  );

  const runningCount = servers.filter((s) => statuses[s.id]?.running).length;
  const sectionLabel = el(
    'div',
    { className: 'sidebar-section-label' },
    el('span', {}, t('nav.servers', { count: servers.length })),
    runningCount > 0 ? el('span', { className: 'badge badge-ok' }, `${runningCount} ON`) : null,
  );

  const list = el('div', { className: 'server-list' });
  if (servers.length === 0) {
    list.appendChild(el('div', { className: 'empty-box' }, t('nav.emptyServers')));
  } else {
    for (const srv of servers) {
      const st = statuses[srv.id];
      const dotCls = st?.stopping ? 'stopping' : st?.running ? 'running' : '';
      const meta = getServerTypeMeta(srv.type);

      const accentBar = srv.accentColor
        ? el('span', { className: 'server-card-accent-bar', style: `background:${srv.accentColor};` })
        : null;

      const card = el(
        'button',
        { className: `server-card${srv.id === selectedId ? ' active' : ''}` },
        accentBar,
        el(
          'div',
          { className: 'server-card-icon-wrap' },
          createServerVisual(srv.customIcon, srv.icon, srv.type, mediaMap, 34),
          el('span', { className: `server-card-dot ${dotCls}` }),
        ),
        el(
          'div',
          { className: 'server-card-body' },
          el('div', { className: 'server-card-name' }, srv.name),
          el(
            'div',
            { className: 'server-card-meta' },
            el('span', {}, meta.label),
            el('span', {}, '·'),
            el('span', {}, srv.mcVersion || '—'),
          ),
        ),
      );
      card.addEventListener('click', () => cb.onSelect(srv.id));
      list.appendChild(card);
    }
  }

  const topJava = javaList[0];
  const javaTitle = topJava
    ? t('nav.javaReady', { major: topJava.majorVersion, count: javaList.length, unit: javaList.length === 1 ? 'JDK' : 'JDKs' })
    : t('nav.noJava');
  const javaSub = topJava
    ? `${topJava.vendor} · ${formatMemoryMB(sysInfo.totalRamMB)}`
    : t('nav.installJavaHint');

  const assistantBtn = el(
    'button',
    { className: 'nav-item sidebar-assistant-btn', style: 'width:100%;margin-bottom:3px;', title: t('nav.assistantTooltip') },
    icon('sparkles', 15),
    t('nav.assistant'),
  );
  assistantBtn.addEventListener('click', cb.onToggleAssistant);

  const appearanceBtn = el('button', { className: 'nav-item', style: 'width:100%;margin-bottom:3px;' }, icon('palette', 15), t('nav.appearance'));
  appearanceBtn.addEventListener('click', () => cb.onOpenSettings('appearance'));

  const settingsBtn = el('button', { className: 'nav-item', style: 'width:100%;margin-bottom:6px;' }, icon('settings', 15), t('nav.settings'));
  settingsBtn.addEventListener('click', () => cb.onOpenSettings('general'));

  const healthCard = el(
    'div',
    { className: 'sys-health-card', style: 'cursor:pointer;', title: t('nav.manageJavaTooltip') },
    el('span', { className: `status-dot ${topJava ? 'running' : ''}` }),
    el(
      'div',
      { className: 'sys-health-text' },
      el('div', { className: 'sys-health-title' }, javaTitle),
      el('div', { className: 'sys-health-sub' }, javaSub),
    ),
  );
  healthCard.addEventListener('click', () => cb.onOpenSettings('java'));

  const socialRow = buildSocialLinksRow(true);
  const footer = el('div', { className: 'sidebar-footer' }, assistantBtn, appearanceBtn, settingsBtn, healthCard, socialRow);
  if (profileChip) {
    container.append(brand, profileChip, navPrimary, sectionLabel, list, footer);
  } else {
    container.append(brand, navPrimary, sectionLabel, list, footer);
  }
}
