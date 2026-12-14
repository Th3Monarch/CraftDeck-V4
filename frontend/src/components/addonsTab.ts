import {
  DeleteAddon,
  ImportLocalAddon,
  InstallAddon,
  InstallGeyserCrossplay,
  ListInstalledAddons,
  SearchAddons,
  ToggleAddon,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

function formatDownloads(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

export async function mountAddonsTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  initialSearch = '',
): Promise<void> {
  clearChildren(container);

  const isPlugins = inst.type === 'papermc' || inst.type === 'purpur';
  const kindLabel = isPlugins ? t('tabs.plugins') : t('tabs.mods');

  if (inst.type === 'vanilla' || inst.type === 'unknown') {
    container.appendChild(
      el('div', { className: 'card' }, el('div', { className: 'empty-box' }, t('addons.vanillaUnsupported'))),
    );
    return;
  }

  let subView: 'installed' | 'explore' = initialSearch ? 'explore' : 'installed';
  let searchQuery = initialSearch;
  let installed: model.InstalledAddon[] = [];
  let catalog: model.AddonProject[] = [];
  let loadingCatalog = false;

  const installedTabBtn = el('button', { className: 'filter-pill' }, t('addons.installedTab', { count: 0 }));
  const exploreTabBtn = el('button', { className: 'filter-pill' }, t('addons.exploreTab'));

  const importBtn = el('button', { className: 'btn btn-sm' }, icon('import', 13), t('addons.importJar'));
  importBtn.addEventListener('click', async () => {
    importBtn.disabled = true;
    try {
      const added = await ImportLocalAddon(inst.id);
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

  if (isPlugins) {
    const geyserBtn = el(
      'button',
      { className: 'btn btn-primary btn-sm', title: t('addons.geyserTooltip') },
      icon('sparkles', 13),
      t('addons.geyserBtn'),
    );
    geyserBtn.addEventListener('click', async () => {
      geyserBtn.disabled = true;
      geyserBtn.textContent = t('addons.geyserInstalling');
      try {
        const files = await InstallGeyserCrossplay(inst.id);
        showToast(t('addons.geyserSuccess', { files: files.join(', ') }), 'success', 5000);
        await loadInstalled();
        subView = 'installed';
        renderBody();
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
      } finally {
        geyserBtn.disabled = false;
        geyserBtn.textContent = t('addons.geyserBtn');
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

  const loadInstalled = async () => {
    try {
      installed = (await ListInstalledAddons(inst.id)) || [];
      installedTabBtn.textContent = t('addons.installedTab', { count: installed.length });
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  };

  const loadCatalog = async () => {
    loadingCatalog = true;
    renderBody();
    try {
      catalog = (await SearchAddons(inst.id, searchQuery)) || [];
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

    if (subView === 'installed') {
      const box = el('div', { className: 'list-box' });
      if (installed.length === 0) {
        const goStoreBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('package', 13), t('addons.exploreBtn', { kind: kindLabel }));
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
              await ToggleAddon(inst.id, item.fileName);
              showToast(toggleChk.checked ? t('addons.toggledOn', { name: item.displayName }) : t('addons.toggledOff', { name: item.displayName }), 'info');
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
              await DeleteAddon(inst.id, item.fileName);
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
                  el('span', { className: 'list-sub' }, `${item.sizeDisplay} · ${item.modifiedAt} · ${item.enabled ? t('addons.active') : t('addons.disabled')}`),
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
      placeholder: t('addons.searchPlaceholder', { kind: kindLabel.toLowerCase(), type: inst.type, version: inst.mcVersion }),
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
        el('div', { className: 'empty-box' }, t('addons.noResults', { kind: kindLabel.toLowerCase(), type: inst.type, version: inst.mcVersion })),
      );
      return;
    }

    const grid = el('div', { className: 'addon-grid' });
    for (const proj of catalog) {
      const img = proj.iconUrl
        ? el('img', { className: 'addon-icon', src: proj.iconUrl, alt: proj.title, loading: 'lazy' })
        : el('div', { className: 'addon-icon', style: 'display:flex;align-items:center;justify-content:center;' }, icon('package', 20));

      const installBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('download', 13), t('addons.install')) as HTMLButtonElement;
      installBtn.addEventListener('click', async () => {
        installBtn.disabled = true;
        installBtn.textContent = t('addons.installing');
        try {
          const res = await InstallAddon(inst.id, proj.id);
          const deps = res.dependencies.length > 0 ? t('addons.depsSuffix', { count: res.dependencies.length }) : '';
          showToast(t('addons.installedToast', { file: res.fileName, deps }), 'success', 4000);
          installBtn.textContent = t('addons.installed');
          await loadInstalled();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          installBtn.disabled = false;
          installBtn.textContent = t('addons.install');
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

  container.appendChild(el('div', { className: 'card' }, headerBar, bodyWrap));
  await loadInstalled();
  if (subView === 'explore') {
    await loadCatalog();
  } else {
    renderBody();
  }
}
