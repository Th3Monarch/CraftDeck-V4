import {
  ApplyModpackVersionToServer,
  InspectLocalModpack,
  InspectRemoteModpackFor,
  OpenExternalURL,
  PickLocalModpackFile,
  SearchModpacksPage,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOff, EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';
import {
  clearChildren,
  createLiveSearchControls,
  el,
  errorMessage,
  formatBytes,
  formatSpeed,
  getServerTypeMeta,
  safeExternalUrl,
  safeRemoteIconUrl,
} from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

type ModpackSource = 'modrinth' | 'curseforge' | 'local';

export interface ModpackProgressEvent {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
  speedBps: number;
}

function formatCompactCount(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

export function buildModpackVersionSelect(
  meta: model.ModpackMeta,
  selectedVersionId: string,
  onSelect: (opt: model.ModpackVersionOption) => void,
  disabled = false,
): HTMLElement | null {
  const options = meta.availableVersions || [];
  if (options.length <= 1) return null;

  const sel = el('select', { className: 'select input-sm', disabled }) as HTMLSelectElement;
  for (const opt of options) {
    const parts: string[] = [];
    if (opt.mcVersion) parts.push(`MC ${opt.mcVersion}`);
    if (opt.serverType) parts.push(getServerTypeMeta(opt.serverType).label);
    if (opt.versionNumber) parts.push(opt.versionNumber);
    if (opt.hasServerPack) parts.push(t('modpacks.serverPackBadge'));
    const label = parts.join(' · ') || opt.id;
    sel.appendChild(
      el('option', { value: opt.id, selected: opt.id === selectedVersionId }, label),
    );
  }
  sel.addEventListener('change', () => {
    const chosen = options.find((o) => o.id === sel.value);
    if (chosen) onSelect(chosen);
  });

  return el(
    'div',
    { className: 'field', style: 'margin-top:10px;' },
    el('label', { className: 'field-label' }, t('modpacks.versionSelectLabel')),
    sel,
    el('span', { className: 'field-hint' }, t('modpacks.versionCountHint', { count: options.length })),
  );
}

export function buildModpackMetaCard(meta: model.ModpackMeta): HTMLElement {
  const safeIcon = safeRemoteIconUrl(meta.iconUrl);
  const iconEl = el(
    'div',
    { className: 'addon-card-icon' },
    safeIcon
      ? el('img', { src: safeIcon, alt: meta.name, loading: 'lazy' })
      : icon('package', 24),
  );

  const badges: HTMLElement[] = [];
  if (meta.serverType) {
    const typeMeta = getServerTypeMeta(meta.serverType);
    badges.push(el('span', { className: `badge ${typeMeta.colorClass}` }, typeMeta.label));
  }
  if (meta.mcVersion) {
    badges.push(el('span', { className: 'badge badge-neutral' }, `MC ${meta.mcVersion}`));
  }
  if (meta.modCount > 0) {
    badges.push(el('span', { className: 'badge badge-neutral' }, t('modpacks.modsCount', { count: meta.modCount })));
  }
  if (meta.hasServerPack) {
    badges.push(el('span', { className: 'badge badge-ok' }, t('modpacks.serverPackBadge')));
  }
  if (meta.format) {
    badges.push(el('span', { className: 'badge badge-neutral' }, meta.format));
  }

  const webUrl = safeExternalUrl(meta.websiteUrl);
  const webBtn = webUrl
    ? el(
        'button',
        { type: 'button', className: 'btn btn-ghost btn-sm', title: t('modpacks.openWeb') },
        icon('globe', 13),
      )
    : null;
  if (webBtn && webUrl) {
    webBtn.addEventListener('click', () => void OpenExternalURL(webUrl));
  }

  const children: Node[] = [
    el(
      'div',
      { className: 'addon-card-top' },
      iconEl,
      el(
        'div',
        { className: 'addon-card-meta' },
        el(
          'div',
          { className: 'card-header', style: 'margin-bottom:4px;' },
          el('strong', { style: 'font-size:0.98rem;' }, meta.name || t('modpacks.untitled')),
          webBtn,
        ),
        meta.version
          ? el('div', { className: 'addon-card-author' }, meta.version)
          : null,
        el('div', { className: 'input-row', style: 'flex-wrap:wrap;margin-top:6px;' }, ...badges),
      ),
    ),
  ];

  if (meta.summary) {
    children.push(el('p', { className: 'section-note', style: 'margin:8px 0 0;' }, meta.summary));
  }

  if (meta.manualWarning) {
    children.push(
      el(
        'div',
        { className: 'alert alert-warn', style: 'margin-top:10px;' },
        el('span', {}, meta.manualWarning),
      ),
    );
  }

  return el('div', { className: 'modpack-meta-card' }, ...children);
}

export function buildManualModsNotice(manualMods?: model.ManualDependency[]): HTMLElement | null {
  if (!manualMods || manualMods.length === 0) return null;

  const list = el('div', { className: 'modpack-manual-list' });
  for (const dep of manualMods) {
    const href = safeExternalUrl(dep.url);
    const openBtn = el(
      'button',
      {
        type: 'button',
        className: 'btn btn-ghost btn-sm',
        disabled: !href,
      },
      icon('globe', 13),
      t('modpacks.openDownload'),
    ) as HTMLButtonElement;
    if (href) {
      openBtn.addEventListener('click', () => void OpenExternalURL(href));
    }

    list.appendChild(
      el(
        'div',
        { className: 'addon-installed-row' },
        el(
          'div',
          { className: 'addon-installed-info' },
          el('div', { className: 'addon-installed-name' }, dep.name),
          href ? el('div', { className: 'addon-installed-meta' }, href) : null,
        ),
        openBtn,
      ),
    );
  }

  return el(
    'div',
    { className: 'alert alert-warn modpack-manual-box' },
    el('strong', {}, t('modpacks.manualModsTitle', { count: manualMods.length })),
    el('p', { className: 'section-note', style: 'margin:4px 0 8px;' }, t('modpacks.manualModsDesc')),
    list,
  );
}

export function mergePageProjects(
  existing: model.AddonProject[],
  incoming: model.AddonProject[],
  append: boolean,
): model.AddonProject[] {
  if (!append) return incoming;
  const seen = new Set(existing.map((p) => p.id));
  const out = [...existing];
  for (const item of incoming) {
    if (!seen.has(item.id)) {
      seen.add(item.id);
      out.push(item);
    }
  }
  return out;
}

export function openApplyModpackModal(
  inst: model.ServerInstance,
  expectedLoader: string,
  onApplied: () => void,
  onCreateNewFromModpack?: (opts: { source: ModpackSource; query: string }) => void,
): void {
  const backdrop = el('div', { className: 'modal-backdrop' });
  const modal = el('div', { className: 'modal modal-wide' });
  const closeBtn = el('button', { className: 'btn btn-ghost btn-sm' }, t('common.close')) as HTMLButtonElement;
  const body = el('div', { className: 'modal-body' });
  const footer = el('div', { className: 'modal-footer' });

  let source: ModpackSource = 'modrinth';
  let searchQuery = '';
  let activeQuery = '';
  let catalog: model.AddonProject[] = [];
  let totalHits = 0;
  let nextOffset = 0;
  let hasMore = false;
  let catalogError = '';
  let loadingCatalog = false;
  let loadingMore = false;
  let inspecting = false;
  let applying = false;
  let applyError = '';
  let catalogSeq = 0;

  let selectedProjectId = '';
  let selectedVersionId = '';
  let selectedLocalPath = '';
  let selectedMeta: model.ModpackMeta | null = null;
  let progress: ModpackProgressEvent | null = null;
  let result: model.ModpackInstallResult | null = null;

  let progressFillEl: HTMLElement | null = null;
  let progressMsgEl: HTMLElement | null = null;
  let progressMetaEl: HTMLElement | null = null;
  let resultsEl: HTMLElement | null = null;
  let setSearchBusy: ((busy: boolean) => void) | null = null;
  let cancelSearchDebounce: (() => void) | null = null;

  const cleanup = () => {
    cancelSearchDebounce?.();
    cancelSearchDebounce = null;
    EventsOff('modpack:progress');
    backdrop.remove();
  };

  closeBtn.addEventListener('click', () => {
    if (applying) return;
    cleanup();
  });
  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop && !applying) cleanup();
  });

  EventsOn('modpack:progress', (ev: ModpackProgressEvent) => {
    progress = ev;
    updateProgressUI();
  });

  function updateProgressUI(): void {
    if (!progress || !progressFillEl || !progressMsgEl || !progressMetaEl) return;
    progressMsgEl.textContent = progress.message || t('wizard.working');
    if (progress.progress < 0) {
      progressFillEl.classList.add('indeterminate');
      progressMetaEl.textContent = t('wizard.working');
    } else {
      progressFillEl.classList.remove('indeterminate');
      progressFillEl.style.width = `${Math.round(progress.progress * 100)}%`;
      const parts: string[] = [`${Math.round(progress.progress * 100)}%`];
      if (progress.total > 0) parts.push(`${formatBytes(progress.downloaded)} / ${formatBytes(progress.total)}`);
      const spd = formatSpeed(progress.speedBps);
      if (spd) parts.push(spd);
      progressMetaEl.textContent = parts.join(' · ');
    }
  }

  async function runSearch(query: string, append = false): Promise<void> {
    if (source === 'local') return;
    const trimmed = query.trim();
    const reqOffset = append ? nextOffset : 0;
    const seq = ++catalogSeq;
    if (append) {
      loadingMore = true;
    } else {
      loadingCatalog = true;
      totalHits = 0;
      nextOffset = 0;
      hasMore = false;
    }
    catalogError = '';
    setSearchBusy?.(true);
    if (resultsEl && resultsEl.isConnected) {
      renderResults(resultsEl);
    } else {
      render();
    }
    try {
      const page = await SearchModpacksPage(source, trimmed, expectedLoader || inst.type, inst.mcVersion, reqOffset);
      if (seq !== catalogSeq) return;
      const pageItems = page.items || [];
      catalog = mergePageProjects(catalog, pageItems, append);
      nextOffset = reqOffset + pageItems.length;
      totalHits = Math.max(page.total || 0, catalog.length);
      hasMore = Boolean(page.hasMore);
      activeQuery = trimmed;
    } catch (err) {
      if (seq !== catalogSeq) return;
      if (!append) {
        catalog = [];
        totalHits = 0;
        hasMore = false;
      } else {
        showToast(errorMessage(err), 'error');
      }
      activeQuery = trimmed;
      if (!append) {
        catalogError = errorMessage(err);
      }
    } finally {
      if (seq === catalogSeq) {
        loadingCatalog = false;
        loadingMore = false;
        setSearchBusy?.(false);
        if (resultsEl && resultsEl.isConnected) {
          renderResults(resultsEl);
        } else {
          render();
        }
      }
    }
  }

  function renderResults(container: HTMLElement): void {
    clearChildren(container);
    if (loadingCatalog) {
      container.appendChild(el('div', { className: 'empty-box' }, t('modpacks.searching')));
      return;
    }
    if (catalogError) {
      const retryBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('refresh', 14), t('common.retry'));
      retryBtn.addEventListener('click', () => void runSearch(searchQuery));
      container.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          el('div', { style: 'margin-bottom:8px;' }, t('modpacks.searchError', { error: catalogError })),
          retryBtn,
        ),
      );
      return;
    }
    const loaderLabel = getServerTypeMeta(expectedLoader || inst.type).label;
    const sourceLabel = source === 'curseforge' ? 'CurseForge' : 'Modrinth';
    const makeWizardJumpBtn = (compact: boolean): HTMLElement | null => {
      if (!onCreateNewFromModpack) return null;
      const b = el(
        'button',
        {
          type: 'button',
          className: compact ? 'btn btn-ghost btn-sm' : 'btn btn-primary btn-sm',
          style: compact ? '' : 'margin-top:10px;',
        },
        icon('sparkles', 13),
        compact ? t('modpacks.browseAllShort') : t('modpacks.browseAllInWizardBtn'),
      );
      b.addEventListener('click', () => {
        const q = searchQuery.trim();
        cleanup();
        onCreateNewFromModpack({ source, query: q });
      });
      return b;
    };

    if (catalog.length === 0) {
      container.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          el(
            'div',
            {},
            t('modpacks.noResultsForServer', {
              loader: loaderLabel,
              version: inst.mcVersion,
              source: sourceLabel,
            }),
          ),
          makeWizardJumpBtn(false),
        ),
      );
      return;
    }

    container.appendChild(
      el(
        'div',
        { className: 'input-row', style: 'justify-content:space-between;flex-wrap:wrap;' },
        el(
          'div',
          { className: 'modpack-results-status' },
          activeQuery
            ? t('modpacks.resultsForCount', { shown: catalog.length, total: totalHits || catalog.length, query: activeQuery })
            : t('modpacks.popularResultsCount', { shown: catalog.length, total: totalHits || catalog.length }),
        ),
        el(
          'div',
          { className: 'input-row', style: 'flex-wrap:wrap;' },
          el(
            'span',
            { className: 'badge badge-neutral' },
            t('modpacks.filterActiveBadge', { loader: loaderLabel, version: inst.mcVersion }),
          ),
          makeWizardJumpBtn(true),
        ),
      ),
    );

    const grid = el('div', { className: 'addons-grid' });
    for (const proj of catalog) {
      const safeIcon = safeRemoteIconUrl(proj.iconUrl);
      const pickBtn = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('sparkles', 13),
        t('modpacks.selectPackBtn'),
      );
      pickBtn.addEventListener('click', () => void inspectRemote(proj.id));

      grid.appendChild(
        el(
          'div',
          { className: 'addon-card' },
          el(
            'div',
            { className: 'addon-card-top' },
            el(
              'div',
              { className: 'addon-card-icon' },
              safeIcon
                ? el('img', { src: safeIcon, alt: proj.title, loading: 'lazy' })
                : icon('package', 22),
            ),
            el(
              'div',
              { className: 'addon-card-meta' },
              el('div', { className: 'addon-card-title' }, proj.title),
              el(
                'div',
                { className: 'addon-card-author' },
                `${proj.author || source} · ${formatCompactCount(proj.downloads)}`,
              ),
            ),
          ),
          el('div', { className: 'addon-card-desc' }, proj.description || ''),
          el('div', { className: 'addon-card-footer' }, pickBtn),
        ),
      );
    }
    container.appendChild(grid);

    if (hasMore) {
      const moreBtn = el(
        'button',
        { type: 'button', className: `btn btn-ghost btn-sm${loadingMore ? ' btn-loading' : ''}`, disabled: loadingMore },
        icon('download', 13),
        loadingMore ? t('modpacks.loadingMoreBtn') : t('modpacks.loadMoreBtn'),
      );
      moreBtn.addEventListener('click', () => void runSearch(activeQuery, true));
      container.appendChild(el('div', { className: 'modpack-load-more' }, moreBtn));
    }
  }

  async function inspectRemote(projectId: string): Promise<void> {
    if (source === 'local') return;
    inspecting = true;
    selectedProjectId = projectId;
    selectedLocalPath = '';
    selectedMeta = null;
    render();
    try {
      selectedMeta = await InspectRemoteModpackFor(source, projectId, expectedLoader || inst.type, inst.mcVersion);
      selectedVersionId = selectedMeta.versionId || '';
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
      selectedProjectId = '';
      selectedVersionId = '';
    } finally {
      inspecting = false;
      render();
    }
  }

  async function pickAndInspectLocal(): Promise<void> {
    try {
      const path = await PickLocalModpackFile();
      if (!path) return;
      inspecting = true;
      selectedProjectId = '';
      selectedLocalPath = path;
      selectedMeta = null;
      render();
      selectedMeta = await InspectLocalModpack(path);
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
      selectedLocalPath = '';
      selectedMeta = null;
    } finally {
      inspecting = false;
      render();
    }
  }

  function hasCompatMismatch(meta: model.ModpackMeta): string {
    const loader = (expectedLoader || inst.type || '').toLowerCase();
    if (meta.serverType && meta.serverType.toLowerCase() !== loader) {
      return t('modpacks.mismatchLoader', {
        required: meta.serverType,
        current: loader,
      });
    }
    if (meta.mcVersion && inst.mcVersion && meta.mcVersion.toLowerCase() !== inst.mcVersion.toLowerCase()) {
      return t('modpacks.mismatchVersion', {
        required: meta.mcVersion,
        current: inst.mcVersion,
      });
    }
    return '';
  }

  async function startApply(): Promise<void> {
    if (!selectedMeta) return;
    applying = true;
    applyError = '';
    result = null;
    progress = {
      phase: 'downloading',
      message: t('modpacks.startingApply'),
      progress: 0.05,
      downloaded: 0,
      total: 0,
      speedBps: 0,
    };
    render();
    try {
      const res = await ApplyModpackVersionToServer(
        inst.id,
        source,
        selectedProjectId,
        selectedVersionId,
        selectedLocalPath,
      );
      result = res;
      showToast(t('modpacks.appliedToast', { count: res.installedFiles }), 'success');
      onApplied();
    } catch (err) {
      applyError = errorMessage(err);
      progress = null;
      showToast(applyError, 'error', 8000);
    } finally {
      applying = false;
      render();
    }
  }

  function render(): void {
    cancelSearchDebounce?.();
    cancelSearchDebounce = null;
    resultsEl = null;
    setSearchBusy = null;

    clearChildren(body);
    clearChildren(footer);
    closeBtn.disabled = applying;

    if (result) {
      const notes: string[] = [
        t('modpacks.applySummaryFiles', {
          files: result.installedFiles,
          overrides: result.overridesApplied,
        }),
      ];
      if (result.backupFile) {
        notes.push(t('modpacks.applySummaryBackup', { file: result.backupFile }));
      }
      body.appendChild(
        el(
          'div',
          { className: 'alert alert-ok' },
          el('span', {}, notes.join(' · ')),
        ),
      );
      const manualBox = buildManualModsNotice(result.manualMods);
      if (manualBox) {
        body.appendChild(manualBox);
      }
      const doneBtn = el('button', { className: 'btn btn-primary' }, t('common.close'));
      doneBtn.addEventListener('click', cleanup);
      footer.appendChild(doneBtn);
      return;
    }

    body.appendChild(
      el(
        'div',
        { className: 'alert alert-warn', style: 'margin-bottom:12px;' },
        el(
          'span',
          {},
          t('modpacks.applyWarning', {
            loader: getServerTypeMeta(expectedLoader || inst.type).label,
            version: inst.mcVersion,
          }),
        ),
      ),
    );

    const srcTabs = el('div', { className: 'filter-group', style: 'margin-bottom:12px;' });
    const srcOpts: Array<{ id: ModpackSource; label: string }> = [
      { id: 'modrinth', label: 'Modrinth' },
      { id: 'curseforge', label: 'CurseForge' },
      { id: 'local', label: t('modpacks.localTab') },
    ];
    for (const opt of srcOpts) {
      const b = el(
        'button',
        {
          type: 'button',
          className: `filter-pill${source === opt.id ? ' active' : ''}`,
          disabled: applying || inspecting,
        },
        opt.label,
      );
      b.addEventListener('click', () => {
        if (source === opt.id) return;
        source = opt.id;
        selectedProjectId = '';
        selectedLocalPath = '';
        selectedMeta = null;
        applyError = '';
        progress = null;
        catalog = [];
        catalogError = '';
        render();
        if (source !== 'local') {
          void runSearch(searchQuery);
        }
      });
      srcTabs.appendChild(b);
    }
    body.appendChild(srcTabs);

    if (selectedMeta) {
      const backPickBtn = el(
        'button',
        { className: 'btn btn-ghost btn-sm', disabled: applying },
        t('modpacks.changeSelection'),
      );
      backPickBtn.addEventListener('click', () => {
        selectedMeta = null;
        selectedProjectId = '';
        selectedVersionId = '';
        selectedLocalPath = '';
        applyError = '';
        progress = null;
        render();
      });

      body.appendChild(
        el(
          'div',
          { className: 'card-header', style: 'margin-bottom:8px;' },
          el('strong', {}, t('modpacks.selectedLabel')),
          backPickBtn,
        ),
      );
      body.appendChild(buildModpackMetaCard(selectedMeta));

      const verPicker = buildModpackVersionSelect(
        selectedMeta,
        selectedVersionId,
        (opt) => {
          if (!selectedMeta) return;
          selectedVersionId = opt.id;
          applyError = '';
          progress = null;
          selectedMeta = new model.ModpackMeta({
            ...selectedMeta,
            versionId: opt.id,
            version: opt.versionNumber || selectedMeta.version,
            mcVersion: opt.mcVersion || selectedMeta.mcVersion,
            serverType: opt.serverType || selectedMeta.serverType,
            hasServerPack: Boolean(opt.hasServerPack),
          });
          render();
        },
        applying,
      );
      if (verPicker) body.appendChild(verPicker);

      const mismatch = hasCompatMismatch(selectedMeta);
      if (mismatch) {
        body.appendChild(
          el('div', { className: 'alert alert-err', style: 'margin-top:10px;' }, el('span', {}, mismatch)),
        );
      }

      if (applyError && !applying) {
        body.appendChild(
          el('div', { className: 'alert alert-err', style: 'margin-top:10px;' }, el('span', {}, applyError)),
        );
      }

      if (applying || progress) {
        progressFillEl = el('div', { className: 'progress-fill' });
        progressMsgEl = el('span', {}, progress?.message || t('wizard.preparing'));
        progressMetaEl = el('span', {}, '');
        body.appendChild(
          el(
            'div',
            { className: 'progress-wrap', style: 'margin-top:12px;' },
            el('div', { className: 'progress-track' }, progressFillEl),
            el('div', { className: 'progress-meta' }, progressMsgEl, progressMetaEl),
          ),
        );
        updateProgressUI();
      }

      const cancelBtn = el(
        'button',
        { className: 'btn btn-ghost', disabled: applying },
        t('common.cancel'),
      );
      cancelBtn.addEventListener('click', cleanup);

      const blockedManual =
        selectedMeta.source === 'curseforge' &&
        Boolean(selectedMeta.manualWarning) &&
        !selectedMeta.hasServerPack;

      const applyBtn = el(
        'button',
        {
          className: 'btn btn-primary',
          disabled: applying || Boolean(mismatch) || blockedManual,
        },
        icon('download', 14),
        applying ? t('modpacks.applyingBtn') : t('modpacks.applyBtn'),
      );
      applyBtn.addEventListener('click', () => void startApply());
      footer.append(cancelBtn, applyBtn);
      return;
    }

    if (inspecting) {
      body.appendChild(el('div', { className: 'empty-box' }, t('modpacks.inspecting')));
      const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel'));
      cancelBtn.addEventListener('click', cleanup);
      footer.appendChild(cancelBtn);
      return;
    }

    if (source === 'local') {
      const pickBtn = el(
        'button',
        { className: 'btn btn-primary' },
        icon('folder', 15),
        t('modpacks.pickLocalBtn'),
      );
      pickBtn.addEventListener('click', () => void pickAndInspectLocal());
      body.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          el('p', { style: 'margin-bottom:10px;' }, t('modpacks.localHint')),
          pickBtn,
        ),
      );
    } else {
      const controls = createLiveSearchControls({
        value: searchQuery,
        placeholder: t('modpacks.searchPlaceholder', {
          source: source === 'curseforge' ? 'CurseForge' : 'Modrinth',
        }),
        clearTitle: t('modpacks.clearSearch'),
        searchLabel: t('common.search'),
        searchIcon: icon('search', 14),
        onValueChange: (val) => {
          searchQuery = val;
        },
        onSearch: (q) => {
          void runSearch(q);
        },
      });
      cancelSearchDebounce = controls.cancelDebounce;
      setSearchBusy = controls.setBusy;
      controls.setBusy(loadingCatalog);
      controls.row.style.marginBottom = '12px';

      resultsEl = el('div', { className: 'modpack-results-wrap' });
      renderResults(resultsEl);

      body.append(controls.row, resultsEl);
    }

    const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel'));
    cancelBtn.addEventListener('click', cleanup);
    footer.appendChild(cancelBtn);
  }

  modal.append(
    el('div', { className: 'modal-header' }, el('h3', {}, t('modpacks.applyModalTitle')), closeBtn),
    body,
    footer,
  );
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);

  void runSearch('');
}
