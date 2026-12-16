import {
  DeleteAddon,
  GetAddonCapabilities,
  ImportLocalAddon,
  InstallAddon,
  InstallGeyserCrossplay,
  ListInstalledAddons,
  SearchAddons,
  ToggleAddon,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, isPluginServerType, supportsGeyserCrossplay } from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

type AddonKind = 'mods' | 'plugins';

function safeModrinthIconUrl(raw?: string): string {
  if (!raw) return '';
  try {
    const u = new URL(raw);
    if (u.protocol === 'https:' && u.hostname === 'cdn.modrinth.com') {
      return u.toString();
    }
  } catch {
    // invalid URL
  }
  return '';
}

function formatDownloads(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

function formatLoaderLabel(loader: string): string {
  switch ((loader || '').toLowerCase()) {
    case 'neoforge':
      return 'NeoForge';
    case 'forge':
      return 'Forge';
    case 'fabric':
      return 'Fabric';
    case 'quilt':
      return 'Quilt';
    case 'spigot':
      return 'Spigot';
    case 'bukkit':
      return 'Bukkit';
    case 'paper':
      return 'Paper';
    case 'purpur':
      return 'Purpur';
    case 'folia':
      return 'Folia';
    default:
      return loader ? loader.charAt(0).toUpperCase() + loader.slice(1) : 'Mods';
  }
}

export async function mountAddonsTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  initialSearch = '',
): Promise<void> {
  clearChildren(container);

  let caps: model.AddonCapabilities;
  try {
    caps = await GetAddonCapabilities(inst.id);
  } catch {
    const isPlug = isPluginServerType(inst.type);
    const isHyb = inst.type === 'arclight' || inst.type === 'mohist';
    caps = new model.AddonCapabilities({
      supportsMods: !isPlug && inst.type !== 'vanilla' && inst.type !== 'unknown',
      supportsPlugins: isPlug || isHyb,
      isHybrid: isHyb,
      modLoader: isHyb ? 'forge' : isPlug ? '' : inst.type,
      pluginLoaders: isPlug || isHyb ? ['spigot', 'bukkit'] : [],
      supportsGeyser: supportsGeyserCrossplay(inst.type),
    });
  }

  if (!caps.supportsMods && !caps.supportsPlugins) {
    container.appendChild(
      el('div', { className: 'card' }, el('div', { className: 'empty-box' }, t('addons.vanillaUnsupported'))),
    );
    return;
  }

  let activeKind: AddonKind = caps.supportsMods ? 'mods' : 'plugins';
  let subView: 'installed' | 'explore' = initialSearch ? 'explore' : 'installed';
  let searchQuery = initialSearch;
  let installed: model.InstalledAddon[] = [];
  let modsCount = 0;
  let pluginsCount = 0;
  let hasGeyserInstalled = false;
  let catalog: model.AddonProject[] = [];
  let loadingCatalog = false;

  const getKindLabel = () => (activeKind === 'plugins' ? t('tabs.plugins') : t('tabs.mods'));
  const getTargetLoaderDisplay = () => {
    if (activeKind === 'plugins') {
      const list = (caps.pluginLoaders || []).map(formatLoaderLabel);
      return list.length > 0 ? list.slice(0, 2).join('/') : 'Spigot/Bukkit';
    }
    return formatLoaderLabel(caps.modLoader || inst.type);
  };

  // Optional dual-mode switcher for hybrid servers (Arclight / Mohist)
  let modsKindBtn: HTMLButtonElement | null = null;
  let pluginsKindBtn: HTMLButtonElement | null = null;
  let hybridHintEl: HTMLElement | null = null;
  let hybridBar: HTMLElement | null = null;

  const updateHybridBar = () => {
    if (!caps.isHybrid || !modsKindBtn || !pluginsKindBtn || !hybridHintEl) return;
    modsKindBtn.classList.toggle('active', activeKind === 'mods');
    pluginsKindBtn.classList.toggle('active', activeKind === 'plugins');
    modsKindBtn.textContent = `${t('addons.hybridModsTab', { loader: formatLoaderLabel(caps.modLoader) })} (${modsCount})`;
    pluginsKindBtn.textContent = `${t('addons.hybridPluginsTab')} (${pluginsCount})`;
    const pluginNames = (caps.pluginLoaders || ['spigot', 'bukkit']).map(formatLoaderLabel).join(' / ');
    hybridHintEl.textContent =
      activeKind === 'mods'
        ? t('addons.hybridModHint', { loader: formatLoaderLabel(caps.modLoader) })
        : t('addons.hybridPluginHint', { loaders: pluginNames });
  };

  const switchKind = async (nextKind: AddonKind) => {
    if (activeKind === nextKind) return;
    activeKind = nextKind;
    catalog = [];
    updateHybridBar();
    await loadInstalled();
    if (subView === 'explore') {
      await loadCatalog();
    } else {
      renderBody();
    }
  };

  if (caps.isHybrid) {
    modsKindBtn = el(
      'button',
      { type: 'button', className: 'filter-pill active' },
      t('addons.hybridModsTab', { loader: formatLoaderLabel(caps.modLoader) }),
    ) as HTMLButtonElement;
    pluginsKindBtn = el(
      'button',
      { type: 'button', className: 'filter-pill' },
      t('addons.hybridPluginsTab'),
    ) as HTMLButtonElement;
    modsKindBtn.addEventListener('click', () => switchKind('mods'));
    pluginsKindBtn.addEventListener('click', () => switchKind('plugins'));

    hybridHintEl = el('span', { className: 'badge badge-ok' });
    hybridBar = el(
      'div',
      { className: 'hybrid-addon-bar' },
      el('div', { className: 'filter-group' }, modsKindBtn, pluginsKindBtn),
      hybridHintEl,
    );
    updateHybridBar();
  }

  const installedTabBtn = el('button', { className: 'filter-pill' }, t('addons.installedTab', { count: 0 }));
  const exploreTabBtn = el('button', { className: 'filter-pill' }, t('addons.exploreTab'));

  const importBtn = el('button', { className: 'btn btn-sm' }, icon('import', 13), t('addons.importJar')) as HTMLButtonElement;
  importBtn.addEventListener('click', async () => {
    importBtn.disabled = true;
    try {
      const added = await ImportLocalAddon(inst.id, activeKind);
      if (added) {
        showToast(t('addons.importedToast', { name: added }), 'success');
        await loadInstalled();
        renderBody();
      }
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      importBtn.disabled = false;
    }
  });

  const topActions = el('div', { className: 'input-row' }, importBtn);

  if (caps.supportsGeyser) {
    const geyserBtn = el(
      'button',
      { className: 'btn btn-primary btn-sm', title: t('addons.geyserTooltip') },
      icon('sparkles', 13),
      t('addons.geyserBtn'),
    ) as HTMLButtonElement;
    geyserBtn.addEventListener('click', async () => {
      geyserBtn.disabled = true;
      geyserBtn.textContent = t('addons.geyserInstalling');
      try {
        const files = await InstallGeyserCrossplay(inst.id);
        showToast(t('addons.geyserSuccess', { files: files.join(', ') }), 'success', 5000);
        if (caps.isHybrid) {
          activeKind = 'plugins';
          catalog = [];
          updateHybridBar();
        }
        await loadInstalled();
        subView = 'installed';
        renderBody();
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
      } finally {
        geyserBtn.disabled = false;
        clearChildren(geyserBtn);
        geyserBtn.append(icon('sparkles', 13), document.createTextNode(t('addons.geyserBtn')));
      }
    });
    topActions.prepend(geyserBtn);
  }

  const headerBar = el(
    'div',
    { className: 'card-header' },
    el('div', { className: 'filter-group' }, installedTabBtn, exploreTabBtn),
    topActions,
  );

  const bodyWrap = el('div', { style: 'display:flex;flex-direction:column;gap:14px;' });

  const loadInstalled = async (syncBothCounts = false) => {
    try {
      if (caps.isHybrid && syncBothCounts) {
        const [modsList, pluginsList] = await Promise.all([
          ListInstalledAddons(inst.id, 'mods').catch(() => [] as model.InstalledAddon[]),
          ListInstalledAddons(inst.id, 'plugins').catch(() => [] as model.InstalledAddon[]),
        ]);
        modsCount = (modsList || []).length;
        pluginsCount = (pluginsList || []).length;
        hasGeyserInstalled = (pluginsList || []).some((a) => /geyser|floodgate/i.test(a.fileName));
        if (!initialSearch && modsCount === 0 && pluginsCount > 0) {
          activeKind = 'plugins';
        }
        installed = activeKind === 'plugins' ? pluginsList || [] : modsList || [];
        updateHybridBar();
      } else {
        installed = (await ListInstalledAddons(inst.id, activeKind)) || [];
        if (activeKind === 'plugins') {
          hasGeyserInstalled = installed.some((a) => /geyser|floodgate/i.test(a.fileName));
        }
        if (caps.isHybrid) {
          if (activeKind === 'plugins') {
            pluginsCount = installed.length;
          } else {
            modsCount = installed.length;
          }
          updateHybridBar();
        }
      }
      installedTabBtn.textContent = t('addons.installedTab', { count: installed.length });
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  };

  const loadCatalog = async () => {
    loadingCatalog = true;
    renderBody();
    try {
      catalog = (await SearchAddons(inst.id, activeKind, searchQuery)) || [];
    } catch (err) {
      showToast(errorMessage(err), 'error');
      catalog = [];
    } finally {
      loadingCatalog = false;
      renderBody();
    }
  };

  installedTabBtn.addEventListener('click', () => {
    subView = 'installed';
    renderBody();
  });

  exploreTabBtn.addEventListener('click', () => {
    subView = 'explore';
    if (catalog.length === 0) {
      loadCatalog();
    } else {
      renderBody();
    }
  });

  function renderBody() {
    installedTabBtn.classList.toggle('active', subView === 'installed');
    exploreTabBtn.classList.toggle('active', subView === 'explore');
    clearChildren(bodyWrap);

    const kindLabel = getKindLabel();
    const targetLoader = getTargetLoaderDisplay();
    const hasGeyserVisible = hasGeyserInstalled || installed.some((a) => /geyser|floodgate/i.test(a.fileName));
    if (caps.supportsGeyser && hasGeyserVisible) {
      bodyWrap.appendChild(
        el(
          'div',
          { className: 'alert alert-warn' },
          el('span', {}, t('addons.geyserNotice', { version: inst.mcVersion || 'Minecraft' })),
        ),
      );
    }

    if (subView === 'installed') {
      const box = el('div', { className: 'list-box' });
      if (installed.length === 0) {
        const goStoreBtn = el(
          'button',
          { className: 'btn btn-primary btn-sm' },
          icon('package', 13),
          t('addons.exploreBtn', { kind: kindLabel }),
        );
        goStoreBtn.addEventListener('click', () => {
          subView = 'explore';
          loadCatalog();
        });
        box.appendChild(
          el(
            'div',
            { className: 'empty-box' },
            el('p', { style: 'margin-bottom:10px;' }, t('addons.emptyInstalled', { kind: kindLabel.toLowerCase() })),
            goStoreBtn,
          ),
        );
      } else {
        for (const item of installed) {
          const toggleChk = el('input', { type: 'checkbox', checked: item.enabled }) as HTMLInputElement;
          toggleChk.addEventListener('change', async () => {
            try {
              await ToggleAddon(inst.id, activeKind, item.fileName);
              showToast(
                toggleChk.checked ? t('addons.toggledOn', { name: item.displayName }) : t('addons.toggledOff', { name: item.displayName }),
                'info',
              );
              await loadInstalled();
              renderBody();
            } catch (err) {
              toggleChk.checked = !toggleChk.checked;
              showToast(errorMessage(err), 'error');
            }
          });

          const delBtn = el('button', { className: 'btn btn-sm btn-danger-outline' }, icon('trash', 13));
          delBtn.addEventListener('click', async () => {
            const ok = await showConfirmDialog({
              title: t('addons.deleteTitle'),
              message: t('addons.deleteMsg', { file: item.fileName }),
              confirmText: t('common.delete'),
              danger: true,
            });
            if (!ok.confirmed) return;
            try {
              await DeleteAddon(inst.id, activeKind, item.fileName);
              showToast(t('addons.deletedToast', { name: item.displayName }), 'info');
              await loadInstalled();
              renderBody();
            } catch (err) {
              showToast(errorMessage(err), 'error');
            }
          });

          box.appendChild(
            el(
              'div',
              { className: 'list-row' },
              el(
                'div',
                { className: 'list-left' },
                icon('package', 18),
                el(
                  'div',
                  { className: 'list-main' },
                  el(
                    'span',
                    { className: 'list-title', style: item.enabled ? '' : 'opacity:0.55;text-decoration:line-through;' },
                    item.displayName,
                  ),
                  el(
                    'span',
                    { className: 'list-sub' },
                    `${item.sizeDisplay} · ${item.modifiedAt} · ${item.enabled ? t('addons.active') : t('addons.disabled')}`,
                  ),
                ),
              ),
              el(
                'div',
                { className: 'list-actions' },
                el('label', { className: 'switch', title: t('addons.toggleTooltip') }, toggleChk, el('span', { className: 'switch-track' })),
                delBtn,
              ),
            ),
          );
        }
      }
      bodyWrap.appendChild(box);
      return;
    }

    const searchInput = el('input', {
      type: 'text',
      className: 'input',
      value: searchQuery,
      placeholder: t('addons.searchPlaceholder', { kind: kindLabel.toLowerCase(), type: targetLoader, version: inst.mcVersion }),
    }) as HTMLInputElement;
    const searchBtn = el('button', { className: 'btn btn-primary' }, icon('search', 14), t('common.search'));

    const doSearch = () => {
      searchQuery = searchInput.value;
      loadCatalog();
    };
    searchBtn.addEventListener('click', doSearch);
    searchInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') doSearch();
    });

    bodyWrap.appendChild(el('div', { className: 'input-row' }, searchInput, searchBtn));

    if (loadingCatalog) {
      bodyWrap.appendChild(el('div', { className: 'empty-box' }, t('addons.searching', { kind: kindLabel.toLowerCase() })));
      return;
    }

    if (catalog.length === 0) {
      bodyWrap.appendChild(
        el('div', { className: 'empty-box' }, t('addons.noResults', { kind: kindLabel.toLowerCase(), type: targetLoader, version: inst.mcVersion })),
      );
      return;
    }

    const grid = el('div', { className: 'addon-grid' });
    for (const proj of catalog) {
      const safeIcon = safeModrinthIconUrl(proj.iconUrl);
      const img = safeIcon
        ? el('img', { className: 'addon-icon', src: safeIcon, alt: proj.title, loading: 'lazy', referrerpolicy: 'no-referrer' })
        : el('div', { className: 'addon-icon', style: 'display:flex;align-items:center;justify-content:center;' }, icon('package', 20));

      const installBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('download', 13), t('addons.install')) as HTMLButtonElement;
      installBtn.addEventListener('click', async () => {
        installBtn.disabled = true;
        installBtn.textContent = t('addons.installing');
        try {
          const res = await InstallAddon(inst.id, activeKind, proj.id);
          const deps = res.dependencies.length > 0 ? t('addons.depsSuffix', { count: res.dependencies.length }) : '';
          showToast(t('addons.installedToast', { file: res.fileName, deps }), 'success', 4000);
          installBtn.textContent = t('addons.installed');
          await loadInstalled();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          installBtn.disabled = false;
          clearChildren(installBtn);
          installBtn.append(icon('download', 13), document.createTextNode(t('addons.install')));
        }
      });

      grid.appendChild(
        el(
          'div',
          { className: 'addon-card' },
          img,
          el(
            'div',
            { className: 'addon-body' },
            el('div', { className: 'addon-title' }, proj.title),
            el('div', { className: 'addon-desc' }, proj.description || t('addons.noDesc')),
            el(
              'div',
              { className: 'addon-foot' },
              el('span', { className: 'badge badge-neutral' }, t('addons.downloads', { count: formatDownloads(proj.downloads), author: proj.author })),
              installBtn,
            ),
          ),
        ),
      );
    }
    bodyWrap.appendChild(grid);
  }

  container.appendChild(el('div', { className: 'card' }, hybridBar, headerBar, bodyWrap));
  await loadInstalled(true);
  if (subView === 'explore') {
    await loadCatalog();
  } else {
    renderBody();
  }
}
