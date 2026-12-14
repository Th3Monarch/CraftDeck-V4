import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, formatMemoryMB, getServerTypeMeta } from '../utils/dom';
import { createServerEmblem, icon } from '../utils/icons';

export interface SidebarCallbacks {
  onGoHome: () => void;
  onSelect: (id: string) => void;
  onNewServer: () => void;
  onImportServer: () => void;
  onOpenSettings: () => void;
}

export function renderSidebar(
  container: HTMLElement,
  servers: model.ServerInstance[],
  statuses: Record<string, model.ServerStatus>,
  selectedId: string | null,
  javaList: model.JavaInstallation[],
  sysInfo: model.SystemInfo,
  cb: SidebarCallbacks,
): void {
  clearChildren(container);

  const brand = el(
    'div',
    { className: 'brand', title: t('nav.homeTooltip') },
    el('div', { className: 'brand-cube' }, createServerEmblem('grass', 'vanilla', 36)),
    el(
      'div',
      {},
      el('div', { className: 'brand-title' }, 'CraftDeck'),
      el('div', { className: 'brand-sub' }, `v${sysInfo.appVersion || '4.0.0'}`),
    ),
  );
  brand.addEventListener('click', cb.onGoHome);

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

      const card = el(
        'button',
        { className: `server-card${srv.id === selectedId ? ' active' : ''}` },
        el(
          'div',
          { className: 'server-card-icon-wrap' },
          createServerEmblem(srv.icon, srv.type, 34),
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

  const settingsBtn = el('button', { className: 'nav-item', style: 'width:100%;margin-bottom:6px;' }, icon('settings', 15), t('nav.settings'));
  settingsBtn.addEventListener('click', cb.onOpenSettings);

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
  healthCard.addEventListener('click', cb.onOpenSettings);

  const footer = el('div', { className: 'sidebar-footer' }, settingsBtn, healthCard);
  container.append(brand, navPrimary, sectionLabel, list, footer);
}
