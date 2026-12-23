import {
  DeleteDataPack,
  ImportLocalDataPack,
  InstallDataPackFrom,
  ListDataPacks,
  OpenExternalURL,
  SearchDataPacksFrom,
  SendCommand,
  ToggleDataPack,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import {
  clearChildren,
  createLiveSearchControls,
  el,
  errorMessage,
  formatBytes,
  safeExternalUrl,
  safeRemoteIconUrl,
} from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

type StoreSource = 'modrinth' | 'curseforge';

function formatCompactCount(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

export async function mountDataPacksSection(
  container: HTMLElement,
  inst: model.ServerInstance,
  levelName: string,
  isRunning: () => boolean,
): Promise<void> {
  let subView: 'installed' | 'browse' = 'installed';
  let storeSource: StoreSource = 'modrinth';
  let installed: model.InstalledAddon[] = [];
  let catalog: model.AddonProject[] = [];
  let catalogError = '';
  let loadingInstalled = true;
  let loadingCatalog = false;
  let catalogSeq = 0;
  let searchQuery = '';
  let reloadHintPending = false;
  const installingIds = new Set<string>();
  let browseResultsEl: HTMLElement | null = null;
  let setBrowseBusy: ((busy: boolean) => void) | null = null;
  let cancelBrowseDebounce: (() => void) | null = null;

  const card = el('div', { className: 'card' });
  container.appendChild(card);

  async function refreshInstalled(silent = false): Promise<void> {
    if (!silent) loadingInstalled = true;
    try {
      installed = (await ListDataPacks(inst.id)) || [];
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      loadingInstalled = false;
      render();
    }
  }

  async function runCatalogSearch(query: string): Promise<void> {
    const trimmed = query.trim();
    const seq = ++catalogSeq;
    loadingCatalog = true;
    catalogError = '';
    setBrowseBusy?.(true);
    if (browseResultsEl && browseResultsEl.isConnected) {
      renderBrowseResults(browseResultsEl);
    } else {
      render();
    }
    try {
      const results = (await SearchDataPacksFrom(inst.id, storeSource, trimmed)) || [];
      if (seq !== catalogSeq) return;
      catalog = results;
    } catch (err) {
      if (seq !== catalogSeq) return;
      catalog = [];
      catalogError = errorMessage(err);
    } finally {
      if (seq === catalogSeq) {
        loadingCatalog = false;
        setBrowseBusy?.(false);
        if (browseResultsEl && browseResultsEl.isConnected) {
          renderBrowseResults(browseResultsEl);
        } else {
          render();
        }
      }
    }
  }

  function renderBrowseResults(target: HTMLElement): void {
    clearChildren(target);
    if (loadingCatalog) {
      target.appendChild(el('div', { className: 'empty-box' }, t('datapacks.searching')));
      return;
    }

    if (catalogError) {
      const retryBtn = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('refresh', 14),
        t('common.retry'),
      );
      retryBtn.addEventListener('click', () => void runCatalogSearch(searchQuery));
      target.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          el('div', { style: 'margin-bottom:8px;' }, t('datapacks.searchError', { error: catalogError })),
          retryBtn,
        ),
      );
      return;
    }

    if (catalog.length === 0) {
      target.appendChild(
        el('div', { className: 'empty-box' }, t('datapacks.noResults', { version: inst.mcVersion })),
      );
      return;
    }

    const grid = el('div', { className: 'addons-grid' });
    for (const proj of catalog) {
      const safeIcon = safeRemoteIconUrl(proj.iconUrl);
      const iconBox = el(
        'div',
        { className: 'addon-card-icon' },
        safeIcon
          ? el('img', { src: safeIcon, alt: proj.title, loading: 'lazy' })
          : icon('package', 22),
      );

      const isBusy = installingIds.has(proj.id);
      const externalHref = safeExternalUrl(proj.websiteUrl || '');
      const manualOnly = Boolean(proj.manualDownloadOnly);

      const actionBtn = el(
        'button',
        {
          className: `btn btn-sm ${manualOnly ? 'btn-ghost' : 'btn-primary'}${isBusy ? ' btn-loading' : ''}`,
          disabled: isBusy || (manualOnly && !externalHref),
        },
        icon(manualOnly ? 'globe' : 'download', 13),
        isBusy
          ? t('datapacks.installingBtn')
          : manualOnly
            ? t('datapacks.openCurseForge')
            : t('datapacks.installBtn'),
      ) as HTMLButtonElement;

      actionBtn.addEventListener('click', async () => {
        if (manualOnly) {
          if (externalHref) {
            void OpenExternalURL(externalHref);
          }
          return;
        }
        installingIds.add(proj.id);
        renderBrowseResults(target);
        try {
          const res = await InstallDataPackFrom(inst.id, storeSource, proj.id);
          reloadHintPending = isRunning();
          const label = res.fileName || proj.title;
          showToast(t('datapacks.installedToast', { name: label }), 'success');
          await refreshInstalled(true);
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
        } finally {
          installingIds.delete(proj.id);
          if (browseResultsEl && browseResultsEl.isConnected) {
            renderBrowseResults(browseResultsEl);
          }
        }
      });

      const webBtn = externalHref
        ? el(
            'button',
            {
              className: 'btn btn-ghost btn-sm',
              title: t('datapacks.openWeb'),
            },
            icon('globe', 13),
          )
        : null;
      if (webBtn && externalHref) {
        webBtn.addEventListener('click', () => void OpenExternalURL(externalHref));
      }

      grid.appendChild(
        el(
          'div',
          { className: 'addon-card' },
          el(
            'div',
            { className: 'addon-card-top' },
            iconBox,
            el(
              'div',
              { className: 'addon-card-meta' },
              el(
                'div',
                { className: 'addon-card-title' },
                el('span', {}, proj.title),
                el('span', { className: 'badge badge-neutral' }, 'DataPack'),
              ),
              el(
                'div',
                { className: 'addon-card-author' },
                `${proj.author || storeSource} · ${formatCompactCount(proj.downloads)}`,
              ),
            ),
          ),
          el('div', { className: 'addon-card-desc' }, proj.description || ''),
          el(
            'div',
            { className: 'addon-card-footer' },
            el('div', { className: 'input-row' }, actionBtn, webBtn),
          ),
        ),
      );
    }
    target.appendChild(grid);
  }

  function render(): void {
    cancelBrowseDebounce?.();
    cancelBrowseDebounce = null;
    browseResultsEl = null;
    setBrowseBusy = null;
    clearChildren(card);

    const enabledCount = installed.filter((d) => d.enabled).length;
    const countBadge = el(
      'span',
      { className: `badge ${enabledCount > 0 ? 'badge-ok' : 'badge-neutral'}` },
      t('datapacks.countBadge', { active: enabledCount, total: installed.length }),
    );
    const pathBadge = el('span', { className: 'badge badge-neutral' }, `${levelName}/datapacks`);

    const importBtn = el(
      'button',
      { className: 'btn btn-ghost btn-sm' },
      icon('import', 14),
      t('datapacks.importZip'),
    ) as HTMLButtonElement;
    importBtn.addEventListener('click', async () => {
      importBtn.disabled = true;
      try {
        const name = await ImportLocalDataPack(inst.id);
        if (name) {
          reloadHintPending = isRunning();
          showToast(t('datapacks.importedToast', { name }), 'success');
          await refreshInstalled(true);
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      } finally {
        importBtn.disabled = false;
      }
    });

    const reloadBtn = el(
      'button',
      {
        className: `btn btn-sm ${reloadHintPending ? 'btn-primary' : 'btn-ghost'}`,
        disabled: !isRunning(),
        title: isRunning() ? t('datapacks.reloadHint') : t('datapacks.reloadOffline'),
      },
      icon('refresh', 14),
      t('datapacks.reloadCmd'),
    ) as HTMLButtonElement;
    reloadBtn.addEventListener('click', async () => {
      if (!isRunning()) return;
      reloadBtn.disabled = true;
      try {
        await SendCommand(inst.id, 'reload');
        reloadHintPending = false;
        showToast(t('datapacks.reloadedToast'), 'success');
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error');
        reloadBtn.disabled = !isRunning();
      }
    });

    card.appendChild(
      el(
        'div',
        { className: 'card-header' },
        el(
          'div',
          { className: 'input-row' },
          el('span', { className: 'card-title' }, t('datapacks.title')),
          pathBadge,
          countBadge,
        ),
        el('div', { className: 'input-row' }, reloadBtn, importBtn),
      ),
    );

    card.appendChild(
      el(
        'p',
        { className: 'section-note' },
        t('datapacks.subtitle', { version: inst.mcVersion, world: levelName }),
      ),
    );

    if (reloadHintPending && isRunning()) {
      card.appendChild(
        el(
          'div',
          { className: 'alert alert-warn', style: 'margin-bottom:10px;' },
          el('span', {}, t('datapacks.reloadNeededBanner')),
        ),
      );
    }

    const subTabs = el('div', { className: 'tabs-bar', style: 'margin-bottom:12px;' });
    const installedTab = el(
      'button',
      { className: `tab-btn${subView === 'installed' ? ' active' : ''}` },
      t('datapacks.installedTab', { count: installed.length }),
    );
    installedTab.addEventListener('click', () => {
      subView = 'installed';
      render();
    });

    const browseTab = el(
      'button',
      { className: `tab-btn${subView === 'browse' ? ' active' : ''}` },
      icon('globe', 14),
      t('datapacks.browseTab'),
    );
    browseTab.addEventListener('click', () => {
      subView = 'browse';
      render();
      if (catalog.length === 0 && !loadingCatalog && !catalogError) {
        void runCatalogSearch(searchQuery);
      }
    });

    subTabs.append(installedTab, browseTab);
    card.appendChild(subTabs);

    if (subView === 'installed') {
      if (loadingInstalled) {
        card.appendChild(el('div', { className: 'empty-box' }, t('common.loading')));
        return;
      }
      if (installed.length === 0) {
        const goBrowseBtn = el(
          'button',
          { className: 'btn btn-primary btn-sm' },
          icon('search', 14),
          t('datapacks.exploreCta'),
        );
        goBrowseBtn.addEventListener('click', () => {
          subView = 'browse';
          render();
          void runCatalogSearch('');
        });
        card.appendChild(
          el(
            'div',
            { className: 'empty-box' },
            el('div', { style: 'margin-bottom:8px;' }, t('datapacks.empty')),
            goBrowseBtn,
          ),
        );
        return;
      }

      const list = el('div', { className: 'addon-installed-list' });
      for (const item of installed) {
        const swInput = el('input', { type: 'checkbox', checked: item.enabled }) as HTMLInputElement;
        swInput.addEventListener('change', async () => {
          swInput.disabled = true;
          try {
            const newName = await ToggleDataPack(inst.id, item.fileName);
            reloadHintPending = isRunning();
            showToast(
              swInput.checked
                ? t('datapacks.enabledToast', { name: newName })
                : t('datapacks.disabledToast', { name: newName }),
              'info',
            );
            await refreshInstalled(true);
          } catch (err) {
            swInput.checked = !swInput.checked;
            showToast(errorMessage(err), 'error');
            swInput.disabled = false;
          }
        });

        const delBtn = el(
          'button',
          { className: 'btn btn-ghost btn-sm', title: t('common.delete') },
          icon('trash', 14),
        ) as HTMLButtonElement;
        delBtn.addEventListener('click', async () => {
          const { confirmed } = await showConfirmDialog({
            title: t('datapacks.deleteTitle'),
            message: t('datapacks.deleteConfirm', { name: item.fileName }),
            confirmText: t('common.delete'),
            danger: true,
          });
          if (!confirmed) return;
          delBtn.disabled = true;
          try {
            await DeleteDataPack(inst.id, item.fileName);
            reloadHintPending = isRunning();
            showToast(t('datapacks.deletedToast', { name: item.fileName }), 'info');
            await refreshInstalled(true);
          } catch (err) {
            showToast(errorMessage(err), 'error');
            delBtn.disabled = false;
          }
        });

        list.appendChild(
          el(
            'div',
            { className: `addon-installed-row${item.enabled ? '' : ' is-disabled'}` },
            el('div', { className: 'addon-installed-icon' }, icon('package', 18)),
            el(
              'div',
              { className: 'addon-installed-info' },
              el(
                'div',
                { className: 'addon-installed-name' },
                el('span', {}, item.displayName),
                el('span', { className: 'badge badge-neutral' }, 'DataPack'),
                el(
                  'span',
                  { className: `badge ${item.enabled ? 'badge-ok' : 'badge-warn'}` },
                  item.enabled ? t('common.active') : t('common.disabled'),
                ),
              ),
              el(
                'div',
                { className: 'addon-installed-meta' },
                `${item.fileName} · ${item.sizeDisplay || formatBytes(item.size)}`,
              ),
            ),
            el(
              'div',
              { className: 'input-row' },
              el('label', { className: 'switch' }, swInput, el('span', { className: 'switch-track' })),
              delBtn,
            ),
          ),
        );
      }
      card.appendChild(list);
      return;
    }

    // Store browse view
    const sourceBar = el('div', { className: 'filter-group' });
    const sources: Array<{ id: StoreSource; label: string }> = [
      { id: 'modrinth', label: 'Modrinth' },
      { id: 'curseforge', label: 'CurseForge' },
    ];
    for (const s of sources) {
      const b = el(
        'button',
        { className: `filter-pill${storeSource === s.id ? ' active' : ''}` },
        s.label,
      );
      b.addEventListener('click', () => {
        if (storeSource === s.id) return;
        storeSource = s.id;
        catalog = [];
        catalogError = '';
        render();
        void runCatalogSearch(searchQuery);
      });
      sourceBar.appendChild(b);
    }

    const controls = createLiveSearchControls({
      value: searchQuery,
      placeholder: t('datapacks.searchPlaceholder', { source: storeSource === 'curseforge' ? 'CurseForge' : 'Modrinth' }),
      clearTitle: t('modpacks.clearSearch'),
      searchLabel: t('common.search'),
      searchIcon: icon('search', 14),
      onValueChange: (val) => {
        searchQuery = val;
      },
      onSearch: (q) => {
        void runCatalogSearch(q);
      },
    });
    cancelBrowseDebounce = controls.cancelDebounce;
    setBrowseBusy = controls.setBusy;
    controls.setBusy(loadingCatalog);
    controls.row.style.flex = '1';
    controls.row.style.minWidth = '240px';

    card.appendChild(
      el(
        'div',
        { className: 'input-row', style: 'margin-bottom:12px;flex-wrap:wrap;' },
        sourceBar,
        controls.row,
      ),
    );

    browseResultsEl = el('div', { className: 'modpack-results-wrap' });
    renderBrowseResults(browseResultsEl);
    card.appendChild(browseResultsEl);
  }

  await refreshInstalled();
}
