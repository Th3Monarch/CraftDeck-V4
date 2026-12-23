import {
  ApplyServerCustomIcon,
  ApplyServerWorldIcon,
  BrowseDirectory,
  CancelInstall,
  CheckJavaForVersion,
  CreateServer,
  CreateServerFromModpack,
  DetectJavaInstallations,
  GetBuilds,
  GetVersions,
  InspectLocalModpack,
  InspectRemoteModpackFor,
  InstallPortableJava,
  PickLocalModpackFile,
  RefreshVersionCache,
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
  formatMemoryMB,
  formatSpeed,
  getServerTypeMeta,
  isPluginServerType,
  safeRemoteIconUrl,
} from '../utils/dom';
import { createServerEmblem, defaultIconForType, icon, SERVER_ICONS } from '../utils/icons';
import { formatJavaCheckMessage, localizeProgressMessage } from '../utils/localize';
import { openIconConverterFlow, PendingIconSelection } from './iconConverterModal';
import { buildManualModsNotice, buildModpackMetaCard, buildModpackVersionSelect, mergePageProjects } from './modpackModal';
import { showToast } from './toast';

const LOADER_ORDER = [
  'papermc',
  'purpur',
  'folia',
  'spigot',
  'fabric',
  'quilt',
  'neoforge',
  'forge',
  'arclight-fabric',
  'arclight',
  'mohist',
  'vanilla',
] as const;

type WizardLoaderCardKey = (typeof LOADER_ORDER)[number];

interface DownloadProgressEvent {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
  speedBps: number;
}

type ArclightSubLoader = 'fabric' | 'neoforge' | 'forge';

function arclightBuildSubLoader(id: string): ArclightSubLoader {
  const low = (id || '').toLowerCase();
  if (low.includes('neoforge')) return 'neoforge';
  if (low.includes('fabric')) return 'fabric';
  return 'forge';
}

function versionSupportsArclightSubLoader(verId: string, sub: ArclightSubLoader): boolean {
  if (sub === 'forge') return true;
  const parts = verId.split('.').map((p) => parseInt(p, 10));
  const major = parts[0] || 0;
  const minor = parts[1] || 0;
  const patch = parts[2] || 0;
  if (major >= 26) return true;
  if (major === 1 && (minor > 20 || (minor === 20 && patch >= 4))) return true;
  return false;
}

function arclightSubLoaderLabel(sub: ArclightSubLoader): string {
  if (sub === 'fabric') return 'Fabric';
  if (sub === 'neoforge') return 'NeoForge';
  return 'Forge';
}

export interface CreateWizardOptions {
  initialMode?: 'standard' | 'modpack';
  initialModpackSource?: 'modrinth' | 'curseforge' | 'local';
  initialModpackQuery?: string;
}

export function openCreateWizard(
  sysInfo: model.SystemInfo,
  onCreated: (inst: model.ServerInstance) => void,
  opts?: CreateWizardOptions,
): void {
  const backdrop = el('div', { className: 'modal-backdrop' });

  const state = {
    step: 1 as 1 | 2 | 3,
    lastRenderedStep: 1 as 1 | 2 | 3,
    selectedCard: 'papermc' as WizardLoaderCardKey,
    type: 'papermc' as string,
    arclightSubLoader: 'fabric' as ArclightSubLoader,
    icon: defaultIconForType('papermc') as string,
    pendingCustomIcon: null as PendingIconSelection | null,
    pendingWorldIcon: null as PendingIconSelection | null,
    versions: [] as model.VersionEntry[],
    versionFilter: 'release' as 'release' | 'snapshot' | 'all',
    versionSearch: '',
    selectedVersion: '' as string,
    builds: [] as model.BuildEntry[],
    selectedBuild: '' as string,
    javaCheck: null as model.JavaCheckResult | null,
    name: '',
    nameCustom: false,
    dir: '',
    dirCustom: false,
    memoryMB: Math.min(4096, sysInfo.recommendedMaxMB || 4096),
    port: 25565,
    onlineMode: true,
    acceptEula: false,
    downloadClient: false,
    javaPath: '',
    loadingVersions: false,
    loadingBuilds: false,
    versionsLoadSeq: 0,
    versionSelectSeq: 0,
    installing: false,
    installError: '',
    progress: null as DownloadProgressEvent | null,
    mode: (opts?.initialMode || 'standard') as 'standard' | 'modpack',
    modpackSource: (opts?.initialModpackSource || 'modrinth') as 'modrinth' | 'curseforge' | 'local',
    modpackQuery: opts?.initialModpackQuery || '',
    modpackActiveQuery: '',
    modpackFilterLoader: '',
    modpackFilterVersion: '',
    modpackCatalog: [] as model.AddonProject[],
    modpackTotal: 0,
    modpackOffset: 0,
    modpackHasMore: false,
    modpackLoadingMore: false,
    modpackCatalogLoading: false,
    modpackCatalogError: '',
    modpackCatalogSeq: 0,
    modpackInspecting: false,
    modpackProjectId: '',
    modpackVersionId: '',
    modpackLocalPath: '',
    modpackMeta: null as model.ModpackMeta | null,
    modpackResult: null as model.ModpackInstallResult | null,
  };

  let modpackResultsEl: HTMLElement | null = null;
  let setModpackSearchBusy: ((busy: boolean) => void) | null = null;
  let cancelModpackDebounce: (() => void) | null = null;
  let restoreSearchFocus = false;

  const modal = el('div', { className: 'modal' });
  const headerTitle = el('h3', {}, t('wizard.title'));
  const closeBtn = el('button', { className: 'btn btn-ghost btn-sm' }, t('common.close'));
  const body = el('div', { className: 'modal-body' });
  const footer = el('div', { className: 'modal-footer' });

  const cleanup = () => {
    cancelModpackDebounce?.();
    cancelModpackDebounce = null;
    EventsOff('download:progress');
    backdrop.remove();
  };

  closeBtn.addEventListener('click', () => {
    if (state.installing) return;
    cleanup();
  });

  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop && !state.installing) cleanup();
  });

  EventsOn('download:progress', (ev: DownloadProgressEvent) => {
    state.progress = ev;
    updateProgressUI();
  });

  let progressFillEl: HTMLElement | null = null;
  let progressMsgEl: HTMLElement | null = null;
  let progressMetaEl: HTMLElement | null = null;

  function updateProgressUI() {
    if (!state.progress || !progressFillEl || !progressMsgEl || !progressMetaEl) return;
    const p = state.progress;
    progressMsgEl.textContent = localizeProgressMessage(p.message);
    if (p.progress < 0) {
      progressFillEl.classList.add('indeterminate');
      progressMetaEl.textContent = p.phase === 'installing' ? t('wizard.runningInstaller') : t('wizard.working');
    } else {
      progressFillEl.classList.remove('indeterminate');
      progressFillEl.style.width = `${Math.round(p.progress * 100)}%`;
      const parts: string[] = [`${Math.round(p.progress * 100)}%`];
      if (p.total > 0) parts.push(`${formatBytes(p.downloaded)} / ${formatBytes(p.total)}`);
      const spd = formatSpeed(p.speedBps);
      if (spd) parts.push(spd);
      progressMetaEl.textContent = parts.join(' · ');
    }
  }

  function getVisibleBuilds(): model.BuildEntry[] {
    if (state.type !== 'arclight') return state.builds;
    return state.builds.filter((b) => arclightBuildSubLoader(b.id) === state.arclightSubLoader);
  }

  function pickBestBuild() {
    const visible = getVisibleBuilds();
    const rec = visible.find((b) => b.recommended) || visible[0];
    state.selectedBuild = rec ? rec.id : '';
  }

  function suggestNameAndDir() {
    const meta = getServerTypeMeta(state.type);
    if (!state.name) {
      const baseLabel = state.type === 'arclight' ? `${meta.label} ${arclightSubLoaderLabel(state.arclightSubLoader)}` : meta.label;
      state.name = `${baseLabel} ${state.selectedVersion || ''}`.trim();
    }
    if (!state.dirCustom) {
      const slug = state.name.replace(/[^a-zA-Z0-9._ -]/g, '').replace(/\s+/g, '-') || 'server';
      const sep = sysInfo.defaultBaseDir.includes('\\') ? '\\' : '/';
      state.dir = `${sysInfo.defaultBaseDir}${sep}${slug}`;
    }
  }

  async function loadVersions(forceRefresh = false) {
    const seq = ++state.versionsLoadSeq;
    const reqType = state.type;
    state.loadingVersions = true;
    state.versions = [];
    state.selectedVersion = '';
    state.builds = [];
    state.selectedBuild = '';
    state.javaCheck = null;
    render();
    try {
      if (forceRefresh) await RefreshVersionCache();
      const loaded = await GetVersions(reqType);
      if (seq !== state.versionsLoadSeq || state.type !== reqType) return;
      state.versions = loaded;
      const pool =
        reqType === 'arclight'
          ? state.versions.filter((v) => versionSupportsArclightSubLoader(v.id, state.arclightSubLoader))
          : state.versions;
      const firstRel = pool.find((v) => v.type === 'release') || pool[0] || state.versions[0];
      if (firstRel) {
        await selectVersion(firstRel.id);
      }
    } catch (err) {
      if (seq !== state.versionsLoadSeq || state.type !== reqType) return;
      showToast(errorMessage(err), 'error');
    } finally {
      if (seq === state.versionsLoadSeq && state.type === reqType) {
        state.loadingVersions = false;
        render();
      }
    }
  }

  async function selectVersion(verId: string, preserveSearchFocus = false) {
    const seq = ++state.versionSelectSeq;
    const reqType = state.type;
    if (state.selectedVersion !== verId && !state.nameCustom) {
      state.name = '';
    }
    state.selectedVersion = verId;
    state.selectedBuild = '';
    state.builds = [];
    state.loadingBuilds = reqType !== 'vanilla';
    if (preserveSearchFocus) {
      restoreSearchFocus = true;
    }
    render();

    const javaPromise = CheckJavaForVersion(verId, state.javaPath)
      .then((res) => {
        if (seq !== state.versionSelectSeq || state.type !== reqType) return;
        state.javaCheck = res;
      })
      .catch(() => {
        if (seq !== state.versionSelectSeq || state.type !== reqType) return;
        state.javaCheck = null;
      });

    const buildsPromise =
      reqType === 'vanilla'
        ? Promise.resolve()
        : GetBuilds(reqType, verId)
            .then((list) => {
              if (seq !== state.versionSelectSeq || state.type !== reqType) return;
              state.builds = list || [];
              pickBestBuild();
            })
            .catch((err) => {
              if (seq !== state.versionSelectSeq || state.type !== reqType) return;
              showToast(t('wizard.errBuilds', { error: errorMessage(err) }), 'error');
            });

    await Promise.all([javaPromise, buildsPromise]);
    if (seq !== state.versionSelectSeq || state.type !== reqType) return;
    state.loadingBuilds = false;
    if (preserveSearchFocus || document.activeElement?.classList.contains('wizard-version-search')) {
      restoreSearchFocus = true;
    }
    render();
  }

  async function searchModpackCatalog(query: string, append = false) {
    if (state.modpackSource === 'local') return;
    const trimmed = query.trim();
    const reqOffset = append ? state.modpackOffset : 0;
    const seq = ++state.modpackCatalogSeq;
    if (append) {
      state.modpackLoadingMore = true;
    } else {
      state.modpackCatalogLoading = true;
      state.modpackTotal = 0;
      state.modpackOffset = 0;
      state.modpackHasMore = false;
    }
    state.modpackCatalogError = '';
    setModpackSearchBusy?.(true);
    if (modpackResultsEl && modpackResultsEl.isConnected) {
      renderModpackResults(modpackResultsEl);
    } else {
      render();
    }
    try {
      const page = await SearchModpacksPage(
        state.modpackSource,
        trimmed,
        state.modpackFilterLoader,
        state.modpackFilterVersion,
        reqOffset,
      );
      if (seq !== state.modpackCatalogSeq) return;
      const pageItems = page.items || [];
      state.modpackCatalog = mergePageProjects(state.modpackCatalog, pageItems, append);
      state.modpackOffset = reqOffset + pageItems.length;
      state.modpackTotal = Math.max(page.total || 0, state.modpackCatalog.length);
      state.modpackHasMore = Boolean(page.hasMore);
      state.modpackActiveQuery = trimmed;
    } catch (err) {
      if (seq !== state.modpackCatalogSeq) return;
      if (!append) {
        state.modpackCatalog = [];
        state.modpackTotal = 0;
        state.modpackHasMore = false;
        state.modpackCatalogError = errorMessage(err);
      } else {
        showToast(errorMessage(err), 'error');
      }
      state.modpackActiveQuery = trimmed;
    } finally {
      if (seq === state.modpackCatalogSeq) {
        state.modpackCatalogLoading = false;
        state.modpackLoadingMore = false;
        setModpackSearchBusy?.(false);
        if (modpackResultsEl && modpackResultsEl.isConnected) {
          renderModpackResults(modpackResultsEl);
        } else {
          render();
        }
      }
    }
  }

  function renderModpackResults(container: HTMLElement) {
    clearChildren(container);
    if (state.modpackCatalogLoading) {
      container.appendChild(el('div', { className: 'empty-box' }, t('modpacks.searching')));
      return;
    }
    if (state.modpackCatalogError) {
      const retryBtn = el(
        'button',
        { type: 'button', className: 'btn btn-primary btn-sm' },
        icon('refresh', 14),
        t('common.retry'),
      );
      retryBtn.addEventListener('click', () => void searchModpackCatalog(state.modpackQuery));
      container.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          el('div', { style: 'margin-bottom:8px;' }, t('modpacks.searchError', { error: state.modpackCatalogError })),
          retryBtn,
        ),
      );
      return;
    }
    if (state.modpackCatalog.length === 0) {
      container.appendChild(el('div', { className: 'empty-box' }, t('modpacks.noResults')));
      return;
    }

    container.appendChild(
      el(
        'div',
        { className: 'modpack-results-status' },
        state.modpackActiveQuery
          ? t('modpacks.resultsForCount', {
              shown: state.modpackCatalog.length,
              total: state.modpackTotal || state.modpackCatalog.length,
              query: state.modpackActiveQuery,
            })
          : t('modpacks.popularResultsCount', {
              shown: state.modpackCatalog.length,
              total: state.modpackTotal || state.modpackCatalog.length,
            }),
      ),
    );

    const list = el('div', { className: 'addon-grid' });
    for (const proj of state.modpackCatalog) {
      const safeIcon = safeRemoteIconUrl(proj.iconUrl);
      const pickBtn = el(
        'button',
        { type: 'button', className: 'btn btn-primary btn-sm' },
        icon('sparkles', 13),
        t('modpacks.selectPackBtn'),
      );
      pickBtn.addEventListener('click', () => void inspectRemoteModpackItem(proj.id));
      list.appendChild(
        el(
          'div',
          { className: 'addon-card' },
          safeIcon
            ? el('img', { className: 'addon-icon', src: safeIcon, alt: proj.title, loading: 'lazy' })
            : el('div', { className: 'addon-icon', style: 'display:flex;align-items:center;justify-content:center;' }, icon('package', 20)),
          el(
            'div',
            { className: 'addon-body' },
            el('div', { className: 'addon-title' }, proj.title),
            el('div', { className: 'addon-card-author' }, `${proj.author || state.modpackSource} · ${formatModpackDownloads(proj.downloads)}`),
            el('div', { className: 'addon-desc' }, proj.description || ''),
            el('div', { className: 'addon-foot' }, pickBtn),
          ),
        ),
      );
    }
    container.appendChild(list);

    if (state.modpackHasMore) {
      const moreBtn = el(
        'button',
        { type: 'button', className: 'btn btn-ghost btn-sm', disabled: state.modpackLoadingMore },
        icon('download', 13),
        state.modpackLoadingMore ? t('modpacks.loadingMoreBtn') : t('modpacks.loadMoreBtn'),
      );
      moreBtn.addEventListener('click', () => void searchModpackCatalog(state.modpackActiveQuery, true));
      container.appendChild(el('div', { className: 'modpack-load-more' }, moreBtn));
    }
  }

  async function applyInspectedModpack(meta: model.ModpackMeta) {
    state.modpackMeta = meta;
    state.modpackVersionId = meta.versionId || '';
    state.type = meta.serverType || 'fabric';
    state.selectedVersion = meta.mcVersion || '';
    state.icon = defaultIconForType(state.type);
    state.name = meta.name || '';
    state.dirCustom = false;
    state.memoryMB = Math.min(6144, sysInfo.recommendedMaxMB || 4096);
    state.javaCheck = null;
    if (state.selectedVersion) {
      try {
        state.javaCheck = await CheckJavaForVersion(state.selectedVersion, state.javaPath);
      } catch {
        state.javaCheck = null;
      }
    }
  }

  async function inspectRemoteModpackItem(projectId: string) {
    if (state.modpackSource === 'local') return;
    state.modpackInspecting = true;
    state.modpackProjectId = projectId;
    state.modpackLocalPath = '';
    state.modpackMeta = null;
    render();
    try {
      const meta = await InspectRemoteModpackFor(
        state.modpackSource,
        projectId,
        state.modpackFilterLoader,
        state.modpackFilterVersion,
      );
      await applyInspectedModpack(meta);
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
      state.modpackProjectId = '';
    } finally {
      state.modpackInspecting = false;
      render();
    }
  }

  async function pickAndInspectLocalModpack() {
    try {
      const filePath = await PickLocalModpackFile();
      if (!filePath) return;
      state.modpackInspecting = true;
      state.modpackProjectId = '';
      state.modpackLocalPath = filePath;
      state.modpackMeta = null;
      render();
      const meta = await InspectLocalModpack(filePath);
      await applyInspectedModpack(meta);
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
      state.modpackLocalPath = '';
      state.modpackMeta = null;
    } finally {
      state.modpackInspecting = false;
      render();
    }
  }

  async function startInstallation() {
    if (!state.name.trim()) {
      showToast(t('wizard.errNoName'), 'warn');
      return;
    }
    if (!state.dir.trim()) {
      showToast(t('wizard.errNoDir'), 'warn');
      return;
    }
    if (!state.acceptEula) {
      showToast(t('wizard.errNoEula'), 'warn');
      return;
    }

    state.installing = true;
    state.installError = '';
    state.progress = {
      phase: 'downloading',
      message: t('wizard.startingInstall'),
      progress: 0,
      downloaded: 0,
      total: 0,
      speedBps: 0,
    };
    render();

    try {
      if (state.mode === 'modpack') {
        const req = new model.CreateFromModpackRequest({
          name: state.name.trim(),
          dir: state.dir.trim(),
          icon: state.icon,
          source: state.modpackSource,
          projectId: state.modpackProjectId,
          versionId: state.modpackVersionId,
          targetMcVersion: state.modpackMeta?.mcVersion || state.modpackFilterVersion,
          targetLoader: state.modpackMeta?.serverType || state.modpackFilterLoader,
          localFilePath: state.modpackLocalPath,
          memoryMB: state.memoryMB,
          port: state.port,
          onlineMode: state.onlineMode,
          acceptEula: state.acceptEula,
          javaPath: state.javaPath,
        });
        const res = await CreateServerFromModpack(req);
        const created = res.instance;
        if (created) {
          let iconWarn = false;
          if (state.pendingCustomIcon) {
            try {
              const r = await ApplyServerCustomIcon(
                created.id,
                state.pendingCustomIcon.srcPath,
                state.pendingCustomIcon.fitMode,
                state.pendingCustomIcon.pixelArt,
                state.pendingCustomIcon.rotateDeg,
                state.pendingCustomIcon.flipH,
                state.pendingCustomIcon.flipV,
              );
              created.customIcon = r.fileName;
            } catch {
              iconWarn = true;
            }
          }
          if (state.pendingWorldIcon) {
            try {
              await ApplyServerWorldIcon(
                created.id,
                state.pendingWorldIcon.srcPath,
                state.pendingWorldIcon.fitMode,
                state.pendingWorldIcon.pixelArt,
                state.pendingWorldIcon.rotateDeg,
                state.pendingWorldIcon.flipH,
                state.pendingWorldIcon.flipV,
              );
            } catch {
              iconWarn = true;
            }
          }
          if (iconWarn) {
            showToast(t('iconConv.wizardIconApplyWarn'), 'warn', 5000);
          }
          onCreated(created);
        }
        if (res.manualMods && res.manualMods.length > 0) {
          state.modpackResult = res;
          state.installing = false;
          showToast(t('wizard.modpackReadyWithManual', { count: res.manualMods.length }), 'warn', 6000);
          render();
          return;
        }
        showToast(t('wizard.readyToast', { name: created?.name || state.name.trim() }), 'success');
        cleanup();
        return;
      }

      const req = new model.CreateServerRequest({
        name: state.name.trim(),
        icon: state.icon,
        dir: state.dir.trim(),
        type: state.type,
        mcVersion: state.selectedVersion,
        build: state.selectedBuild,
        memoryMB: state.memoryMB,
        jvmPreset: isPluginServerType(state.type) ? 'aikar' : 'default',
        javaPath: state.javaPath,
        port: state.port,
        onlineMode: state.onlineMode,
        acceptEula: state.acceptEula,
        downloadClient: state.downloadClient,
      });

      const created = await CreateServer(req);
      let iconWarn = false;
      if (state.pendingCustomIcon) {
        try {
          const r = await ApplyServerCustomIcon(
            created.id,
            state.pendingCustomIcon.srcPath,
            state.pendingCustomIcon.fitMode,
            state.pendingCustomIcon.pixelArt,
            state.pendingCustomIcon.rotateDeg,
            state.pendingCustomIcon.flipH,
            state.pendingCustomIcon.flipV,
          );
          created.customIcon = r.fileName;
        } catch {
          iconWarn = true;
        }
      }
      if (state.pendingWorldIcon) {
        try {
          await ApplyServerWorldIcon(
            created.id,
            state.pendingWorldIcon.srcPath,
            state.pendingWorldIcon.fitMode,
            state.pendingWorldIcon.pixelArt,
            state.pendingWorldIcon.rotateDeg,
            state.pendingWorldIcon.flipH,
            state.pendingWorldIcon.flipV,
          );
        } catch {
          iconWarn = true;
        }
      }
      if (iconWarn) {
        showToast(t('iconConv.wizardIconApplyWarn'), 'warn', 5000);
      }
      showToast(t('wizard.readyToast', { name: created.name }), 'success');
      cleanup();
      onCreated(created);
    } catch (err) {
      const msg = errorMessage(err);
      state.installError = msg;
      state.progress = null;
      showToast(msg, 'error', 8000);
      state.installing = false;
      render();
    }
  }

  function formatModpackDownloads(n: number): string {
    if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
    if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
    return String(n);
  }

  function renderJavaAlert(): HTMLElement | null {
    if (!state.javaCheck) return null;
    const jc = state.javaCheck;
    const cls = jc.compatible ? 'alert-ok' : jc.selectedPath ? 'alert-warn' : 'alert-err';
    let installJavaBtn: HTMLElement | null = null;
    if (!jc.compatible) {
      const targetMajor = jc.recJava >= 25 ? 25 : jc.recJava >= 21 ? 21 : jc.recJava >= 17 ? 17 : 8;
      const b = el(
        'button',
        { className: 'btn btn-primary btn-sm' },
        icon('download', 13),
        t('wizard.installJavaNow', { major: targetMajor }),
      ) as HTMLButtonElement;
      b.addEventListener('click', async () => {
        b.disabled = true;
        b.textContent = t('wizard.installingJava', { major: targetMajor });
        try {
          const installed = await InstallPortableJava(targetMajor);
          await DetectJavaInstallations();
          state.javaPath = installed.path;
          state.javaCheck = await CheckJavaForVersion(state.selectedVersion, state.javaPath);
          showToast(t('wizard.javaInstalledToast', { major: installed.majorVersion }), 'success');
          render();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          b.disabled = false;
          b.textContent = t('wizard.installJavaNow', { major: targetMajor });
        }
      });
      installJavaBtn = b;
    }
    return el('div', { className: `alert ${cls}` }, el('span', {}, formatJavaCheckMessage(jc)), installJavaBtn);
  }

  function renderStepper(): HTMLElement {
    const steps =
      state.mode === 'modpack'
        ? [
            { n: 1, label: t('wizard.modeModpack') },
            { n: 3, label: t('wizard.step3') },
          ]
        : [
            { n: 1, label: t('wizard.step1') },
            { n: 2, label: t('wizard.step2') },
            { n: 3, label: t('wizard.step3') },
          ];
    return el(
      'div',
      { className: 'stepper' },
      ...steps.map((s) =>
        el(
          'div',
          {
            className: `step-pill${state.step === s.n ? ' active' : state.step > s.n ? ' done' : ''}`,
          },
          s.label,
        ),
      ),
    );
  }

  function renderArclightVariantBar(onSwitch: () => void): HTMLElement {
    const opts: Array<{ id: ArclightSubLoader; label: string }> = [
      { id: 'fabric', label: t('wizard.arclightFabric') },
      { id: 'neoforge', label: t('wizard.arclightNeoforge') },
      { id: 'forge', label: t('wizard.arclightForge') },
    ];
    const grp = el('div', { className: 'filter-group' });
    for (const opt of opts) {
      const btn = el(
        'button',
        { type: 'button', className: `filter-pill${state.arclightSubLoader === opt.id ? ' active' : ''}` },
        opt.label,
      );
      btn.addEventListener('click', () => {
        if (state.arclightSubLoader === opt.id) return;
        state.arclightSubLoader = opt.id;
        state.name = '';
        state.nameCustom = false;
        state.dirCustom = false;
        onSwitch();
      });
      grp.appendChild(btn);
    }
    return el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('wizard.arclightVariantLabel')),
      grp,
    );
  }

  function renderStep1(): Node[] {
    const modeBar = el('div', { className: 'filter-group', style: 'margin-bottom:12px;' });
    const modeOpts: Array<{ id: 'standard' | 'modpack'; label: string }> = [
      { id: 'standard', label: t('wizard.modeStandard') },
      { id: 'modpack', label: t('wizard.modeModpack') },
    ];
    for (const m of modeOpts) {
      const btn = el(
        'button',
        { type: 'button', className: `filter-pill${state.mode === m.id ? ' active' : ''}` },
        m.label,
      );
      btn.addEventListener('click', () => {
        if (state.mode === m.id) return;
        state.mode = m.id;
        state.javaCheck = null;
        if (
          m.id === 'modpack' &&
          state.modpackSource !== 'local' &&
          state.modpackCatalog.length === 0 &&
          !state.modpackCatalogLoading &&
          !state.modpackCatalogError
        ) {
          void searchModpackCatalog(state.modpackQuery);
          return;
        }
        render();
      });
      modeBar.appendChild(btn);
    }

    if (state.mode === 'modpack') {
      const out: Node[] = [modeBar, el('p', { className: 'modal-text' }, t('wizard.modpackStep1Intro'))];

      const srcBar = el('div', { className: 'filter-group', style: 'margin-bottom:12px;' });
      const sources: Array<{ id: 'modrinth' | 'curseforge' | 'local'; label: string }> = [
        { id: 'modrinth', label: 'Modrinth' },
        { id: 'curseforge', label: 'CurseForge' },
        { id: 'local', label: t('modpacks.localTab') },
      ];
      for (const s of sources) {
        const b = el(
          'button',
          {
            type: 'button',
            className: `filter-pill${state.modpackSource === s.id ? ' active' : ''}`,
            disabled: state.modpackInspecting,
          },
          s.label,
        );
        b.addEventListener('click', () => {
          if (state.modpackSource === s.id) return;
          state.modpackSource = s.id;
          state.modpackMeta = null;
          state.modpackProjectId = '';
          state.modpackVersionId = '';
          state.modpackLocalPath = '';
          state.modpackCatalog = [];
          state.modpackCatalogError = '';
          render();
          if (s.id !== 'local') {
            void searchModpackCatalog(state.modpackQuery);
          }
        });
        srcBar.appendChild(b);
      }
      out.push(srcBar);

      if (state.modpackMeta) {
        const changeBtn = el(
          'button',
          { type: 'button', className: 'btn btn-ghost btn-sm' },
          t('modpacks.changeSelection'),
        );
        changeBtn.addEventListener('click', () => {
          state.modpackMeta = null;
          state.modpackProjectId = '';
          state.modpackVersionId = '';
          state.modpackLocalPath = '';
          state.javaCheck = null;
          render();
        });
        out.push(
          el(
            'div',
            { className: 'card-header', style: 'margin-bottom:8px;' },
            el('strong', {}, t('modpacks.selectedLabel')),
            changeBtn,
          ),
          buildModpackMetaCard(state.modpackMeta),
        );
        const verPicker = buildModpackVersionSelect(
          state.modpackMeta,
          state.modpackVersionId,
          (opt) => {
            if (!state.modpackMeta) return;
            state.modpackVersionId = opt.id;
            const nextMeta = new model.ModpackMeta({
              ...state.modpackMeta,
              versionId: opt.id,
              version: opt.versionNumber || state.modpackMeta.version,
              mcVersion: opt.mcVersion || state.modpackMeta.mcVersion,
              serverType: opt.serverType || state.modpackMeta.serverType,
              hasServerPack: Boolean(opt.hasServerPack),
            });
            state.modpackMeta = nextMeta;
            state.type = nextMeta.serverType || state.type;
            state.selectedVersion = nextMeta.mcVersion || '';
            state.icon = defaultIconForType(state.type);
            state.javaCheck = null;
            render();
            if (state.selectedVersion) {
              void CheckJavaForVersion(state.selectedVersion, state.javaPath)
                .then((res) => {
                  state.javaCheck = res;
                  render();
                })
                .catch(() => {
                  state.javaCheck = null;
                });
            }
          },
          state.installing,
        );
        if (verPicker) out.push(verPicker);
        return out;
      }

      if (state.modpackInspecting) {
        out.push(el('div', { className: 'empty-box' }, t('modpacks.inspecting')));
        return out;
      }

      if (state.modpackSource === 'local') {
        const pickBtn = el(
          'button',
          { type: 'button', className: 'btn btn-primary' },
          icon('folder', 15),
          t('modpacks.pickLocalBtn'),
        );
        pickBtn.addEventListener('click', () => void pickAndInspectLocalModpack());
        out.push(
          el(
            'div',
            { className: 'empty-box' },
            el('p', { style: 'margin-bottom:10px;' }, t('modpacks.localHint')),
            pickBtn,
          ),
        );
        return out;
      }

      const loaderSelect = el('select', { className: 'select input-sm' }) as HTMLSelectElement;
      const loaderOpts: Array<{ id: string; label: string }> = [
        { id: '', label: t('modpacks.allLoaders') },
        { id: 'fabric', label: 'Fabric' },
        { id: 'neoforge', label: 'NeoForge' },
        { id: 'forge', label: 'Forge' },
        { id: 'quilt', label: 'Quilt' },
      ];
      for (const opt of loaderOpts) {
        loaderSelect.appendChild(
          el('option', { value: opt.id, selected: state.modpackFilterLoader === opt.id }, opt.label),
        );
      }
      loaderSelect.addEventListener('change', () => {
        state.modpackFilterLoader = loaderSelect.value;
        void searchModpackCatalog(state.modpackQuery, false);
      });

      const versionSelect = el('select', { className: 'select input-sm' }) as HTMLSelectElement;
      const mcVerChoices = ['26.4', '26.3', '1.21.11', '1.21.5', '1.21.4', '1.21.1', '1.20.4', '1.20.1', '1.19.2', '1.18.2', '1.16.5', '1.12.2'];
      versionSelect.appendChild(el('option', { value: '', selected: state.modpackFilterVersion === '' }, t('modpacks.allVersions')));
      for (const v of mcVerChoices) {
        versionSelect.appendChild(
          el('option', { value: v, selected: state.modpackFilterVersion === v }, `MC ${v}`),
        );
      }
      versionSelect.addEventListener('change', () => {
        state.modpackFilterVersion = versionSelect.value;
        void searchModpackCatalog(state.modpackQuery, false);
      });

      const controls = createLiveSearchControls({
        value: state.modpackQuery,
        placeholder: t('modpacks.searchPlaceholder', {
          source: state.modpackSource === 'curseforge' ? 'CurseForge' : 'Modrinth',
        }),
        clearTitle: t('modpacks.clearSearch'),
        searchLabel: t('common.search'),
        searchIcon: icon('search', 14),
        onValueChange: (val) => {
          state.modpackQuery = val;
        },
        onSearch: (q) => {
          void searchModpackCatalog(q, false);
        },
      });
      cancelModpackDebounce = controls.cancelDebounce;
      setModpackSearchBusy = controls.setBusy;
      controls.setBusy(state.modpackCatalogLoading || state.modpackLoadingMore);
      controls.row.style.marginBottom = '10px';

      modpackResultsEl = el('div', { className: 'modpack-results-wrap' });
      renderModpackResults(modpackResultsEl);

      out.push(
        el('div', { className: 'modpack-filter-row', style: 'margin-bottom:10px;' }, loaderSelect, versionSelect),
        controls.row,
        modpackResultsEl,
      );
      return out;
    }

    const grid = el('div', { className: 'loader-grid' });
    for (const key of LOADER_ORDER) {
      const isArclightFabric = key === 'arclight-fabric';
      const baseType = isArclightFabric ? 'arclight' : key;
      const meta = getServerTypeMeta(baseType);
      const cardName = isArclightFabric ? t('wizard.arclightFabricCardName') : meta.label;
      const cardTag = isArclightFabric ? t('wizard.arclightFabricCardTag') : meta.tag;
      const cardDesc = isArclightFabric ? t('wizard.arclightFabricCardDesc') : meta.desc;
      const badgeCls = isArclightFabric ? 'badge-fabric' : meta.colorClass;

      const card = el(
        'button',
        { className: `loader-card${state.selectedCard === key ? ' selected' : ''}` },
        createServerEmblem(isArclightFabric ? 'fabric' : defaultIconForType(baseType), baseType, 42),
        el(
          'div',
          { className: 'loader-card-info' },
          el(
            'div',
            { className: 'loader-card-head' },
            el('span', { className: 'loader-card-name' }, cardName),
            el('span', { className: `badge ${badgeCls}` }, cardTag),
          ),
          el('div', { className: 'loader-card-desc' }, cardDesc),
        ),
      );
      card.addEventListener('click', () => {
        state.selectedCard = key;
        state.type = baseType;
        if (isArclightFabric) {
          state.arclightSubLoader = 'fabric';
          state.icon = 'fabric';
        } else {
          if (key === 'arclight') {
            state.arclightSubLoader = 'neoforge';
          }
          state.icon = defaultIconForType(baseType);
        }
        state.versions = [];
        state.selectedVersion = '';
        state.name = '';
        state.nameCustom = false;
        state.dirCustom = false;
        render();
      });
      grid.appendChild(card);
    }
    const out: Node[] = [modeBar, el('p', { className: 'modal-text' }, t('wizard.step1Intro'))];
    if (state.type === 'arclight') {
      out.push(
        renderArclightVariantBar(() => {
          state.selectedCard = state.arclightSubLoader === 'fabric' ? 'arclight-fabric' : 'arclight';
          render();
        }),
      );
    }
    out.push(grid);
    return out;
  }

  function renderStep2(): Node[] {
    const nodes: Node[] = [];
    if (state.type === 'arclight') {
      nodes.push(
        renderArclightVariantBar(() => {
          const compat = state.versions.filter((v) => versionSupportsArclightSubLoader(v.id, state.arclightSubLoader));
          if (!compat.some((v) => v.id === state.selectedVersion) && compat.length > 0) {
            selectVersion(compat[0].id);
            return;
          }
          pickBestBuild();
          render();
        }),
      );
    }
    const hasSnapshots = state.versions.some((v) => v.type !== 'release');

    const topBar = el('div', { className: 'input-row' });
    if (hasSnapshots) {
      const fGroup = el('div', { className: 'filter-group' });
      const opts: Array<{ id: 'release' | 'snapshot' | 'all'; label: string }> = [
        { id: 'release', label: t('wizard.filterStable') },
        { id: 'snapshot', label: t('wizard.filterSnapshots') },
        { id: 'all', label: t('wizard.filterAll') },
      ];
      for (const opt of opts) {
        const b = el(
          'button',
          { className: `filter-pill${state.versionFilter === opt.id ? ' active' : ''}` },
          opt.label,
        );
        b.addEventListener('click', () => {
          state.versionFilter = opt.id;
          render();
        });
        fGroup.appendChild(b);
      }
      topBar.appendChild(fGroup);
    }

    const getFilteredVersions = () => {
      const q = state.versionSearch.trim().toLowerCase();
      return state.versions.filter((v) => {
        if (state.type === 'arclight' && !versionSupportsArclightSubLoader(v.id, state.arclightSubLoader)) return false;
        if (hasSnapshots && state.versionFilter === 'release' && v.type !== 'release') return false;
        if (hasSnapshots && state.versionFilter === 'snapshot' && v.type === 'release') return false;
        if (q && !v.id.toLowerCase().includes(q)) return false;
        return true;
      });
    };

    const search = el('input', {
      type: 'text',
      className: 'input wizard-version-search',
      placeholder: t('wizard.searchVersion'),
      value: state.versionSearch,
    }) as HTMLInputElement;

    const selectedVerBadgeEl = el(
      'span',
      { className: state.selectedVersion ? 'badge badge-ok' : 'badge badge-neutral' },
      state.selectedVersion
        ? t('wizard.selectedVersionBadge', { version: state.selectedVersion })
        : '—',
    );
    const hiddenWarnEl = el('div', { className: 'alert alert-warn' });
    const updateHiddenWarn = () => {
      const q = state.versionSearch.trim();
      const filtered = getFilteredVersions();
      const isHidden = Boolean(
        q && state.selectedVersion && !filtered.some((v) => v.id === state.selectedVersion),
      );
      hiddenWarnEl.style.display = isHidden ? '' : 'none';
      if (isHidden) {
        clearChildren(hiddenWarnEl);
        hiddenWarnEl.appendChild(
          el('span', {}, t('wizard.selectedVersionHiddenWarn', { version: state.selectedVersion })),
        );
      }
    };

    search.addEventListener('input', () => {
      state.versionSearch = search.value;
      renderVersionItems(verList);
      updateHiddenWarn();
      const q = state.versionSearch.trim().toLowerCase();
      if (q) {
        const filtered = getFilteredVersions();
        const exact = filtered.find((v) => v.id.toLowerCase() === q);
        if (exact && exact.id !== state.selectedVersion) {
          void selectVersion(exact.id, true);
        }
      }
    });
    search.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      const q = state.versionSearch.trim().toLowerCase();
      const filtered = getFilteredVersions();
      const match = filtered.find((v) => v.id.toLowerCase() === q) || (filtered.length === 1 ? filtered[0] : undefined);
      if (match && match.id !== state.selectedVersion) {
        e.preventDefault();
        void selectVersion(match.id);
      }
    });
    if (restoreSearchFocus) {
      restoreSearchFocus = false;
      requestAnimationFrame(() => {
        search.focus();
        const len = search.value.length;
        search.setSelectionRange(len, len);
      });
    }

    const refreshBtn = el('button', { className: 'btn btn-ghost btn-sm', disabled: state.loadingVersions }, icon('refresh', 13), t('common.refresh'));
    refreshBtn.addEventListener('click', () => loadVersions(true));

    topBar.append(search, refreshBtn);
    nodes.push(topBar);

    const verList = el('div', { className: 'picker-list' });
    const renderVersionItems = (container: HTMLElement) => {
      clearChildren(container);
      if (state.loadingVersions) {
        container.appendChild(el('div', { className: 'empty-box' }, t('wizard.loadingVersions')));
        return;
      }
      const q = state.versionSearch.trim().toLowerCase();
      const filtered = getFilteredVersions();
      if (filtered.length === 0) {
        container.appendChild(el('div', { className: 'empty-box' }, t('wizard.noVersions')));
        return;
      }
      filtered.slice(0, 120).forEach((v, idx) => {
        const item = el(
          'div',
          { className: `picker-item${state.selectedVersion === v.id ? ' selected' : ''}` },
          el('span', {}, idx === 0 && !q ? t('wizard.latestSuffix', { id: v.id }) : v.id),
          el(
            'div',
            { className: 'input-row' },
            el('span', { className: 'badge badge-neutral' }, `Java ${v.minJava}+`),
            el(
              'span',
              { className: `badge ${v.type === 'release' ? 'badge-ok' : 'badge-warn'}` },
              v.type === 'release' ? t('wizard.stableBadge') : v.type,
            ),
          ),
        );
        item.addEventListener('click', () => selectVersion(v.id));
        container.appendChild(item);
      });
    };
    renderVersionItems(verList);
    updateHiddenWarn();
    nodes.push(
      el(
        'div',
        { className: 'field' },
        el(
          'div',
          { className: 'card-header' },
          el('label', { className: 'field-label' }, t('wizard.versionLabel')),
          selectedVerBadgeEl,
        ),
        verList,
      ),
      hiddenWarnEl,
    );

    const isExperimentalChannel = (ch?: string): boolean => {
      const low = (ch || '').trim().toLowerCase();
      return low !== '' && low !== 'stable' && low !== 'default' && low !== 'latest';
    };

    const visibleBuilds = state.type !== 'vanilla' ? getVisibleBuilds() : [];

    if (state.type !== 'vanilla') {
      const buildSelect = el('select', { className: 'select', disabled: state.loadingBuilds || visibleBuilds.length === 0 }) as HTMLSelectElement;
      if (state.loadingBuilds) {
        buildSelect.appendChild(el('option', { value: '' }, t('wizard.loadingBuilds')));
      } else if (visibleBuilds.length === 0) {
        const emptyText =
          state.type === 'arclight'
            ? t('wizard.arclightNoSubBuilds', { loader: arclightSubLoaderLabel(state.arclightSubLoader), version: state.selectedVersion })
            : t('wizard.noBuilds');
        buildSelect.appendChild(el('option', { value: '' }, emptyText));
      } else {
        for (const b of visibleBuilds) {
          const baseLbl = isExperimentalChannel(b.channel) ? `${b.label}${t('wizard.experimentalSuffix')}` : b.label;
          buildSelect.appendChild(
            el(
              'option',
              { value: b.id, selected: b.id === state.selectedBuild },
              b.recommended ? t('wizard.recommendedSuffix', { label: baseLbl }) : baseLbl,
            ),
          );
        }
      }
      buildSelect.addEventListener('change', () => {
        state.selectedBuild = buildSelect.value;
        render();
      });
      const labelTitle = state.type === 'fabric' ? t('wizard.fabricLoaderLabel') : t('wizard.buildLabel');
      nodes.push(el('div', { className: 'field' }, el('label', { className: 'field-label' }, labelTitle), buildSelect));
    }

    const selectedVerObj = state.versions.find((v) => v.id === state.selectedVersion);
    const selectedBuildObj = visibleBuilds.find((b) => b.id === state.selectedBuild);
    if (
      (selectedVerObj && selectedVerObj.type !== 'release') ||
      (selectedBuildObj && isExperimentalChannel(selectedBuildObj.channel))
    ) {
      nodes.push(
        el(
          'div',
          { className: 'alert alert-warn' },
          el('span', {}, t('wizard.experimentalBuildWarn', { version: state.selectedVersion })),
        ),
      );
    }

    const javaAlert = renderJavaAlert();
    if (javaAlert) {
      nodes.push(javaAlert);
    }

    return nodes;
  }

  function renderStep3(): Node[] {
    suggestNameAndDir();
    const nodes: Node[] = [];

    if (state.mode === 'modpack' && state.modpackMeta) {
      nodes.push(buildModpackMetaCard(state.modpackMeta));
      const javaAlert = renderJavaAlert();
      if (javaAlert) {
        nodes.push(javaAlert);
      }
    } else if (state.mode === 'standard') {
      const meta = getServerTypeMeta(state.type);
      const loaderLabel =
        state.type === 'arclight'
          ? `${meta.label} (${arclightSubLoaderLabel(state.arclightSubLoader)})`
          : meta.label;
      const buildLabel = state.type === 'vanilla' ? 'official' : state.selectedBuild || '—';
      nodes.push(
        el(
          'div',
          { className: 'alert alert-ok' },
          el(
            'span',
            {},
            t('wizard.installSummary', {
              loader: loaderLabel,
              version: state.selectedVersion || '—',
              build: buildLabel,
            }),
          ),
        ),
      );
      if (state.javaCheck && !state.javaCheck.compatible) {
        const javaAlert = renderJavaAlert();
        if (javaAlert) {
          nodes.push(javaAlert);
        }
      }
    }

    const nameInput = el('input', {
      type: 'text',
      className: 'input',
      value: state.name,
      disabled: state.installing,
      placeholder: t('wizard.namePlaceholder'),
    }) as HTMLInputElement;
    nameInput.addEventListener('input', () => {
      state.name = nameInput.value;
      state.nameCustom = nameInput.value.trim().length > 0;
      if (!state.dirCustom) {
        const slug = state.name.replace(/[^a-zA-Z0-9._ -]/g, '').replace(/\s+/g, '-') || 'server';
        const sep = sysInfo.defaultBaseDir.includes('\\') ? '\\' : '/';
        state.dir = `${sysInfo.defaultBaseDir}${sep}${slug}`;
        dirInput.value = state.dir;
      }
    });

    const dirInput = el('input', {
      type: 'text',
      className: 'input',
      value: state.dir,
      disabled: state.installing,
    }) as HTMLInputElement;
    dirInput.addEventListener('input', () => {
      state.dir = dirInput.value;
      state.dirCustom = true;
    });

    const browseBtn = el('button', { className: 'btn', disabled: state.installing }, icon('folder', 14), t('common.browse'));
    browseBtn.addEventListener('click', async () => {
      try {
        const picked = await BrowseDirectory(t('wizard.dirDialogTitle'), state.dir || sysInfo.defaultBaseDir);
        if (picked) {
          state.dir = picked;
          state.dirCustom = true;
          dirInput.value = picked;
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const profileThumb = el(
      'div',
      { className: 'icon-conv-checker wizard-icon-thumb' },
      state.pendingCustomIcon
        ? el('img', {
            src: state.pendingCustomIcon.previewDataUrl,
            alt: '',
            className: state.pendingCustomIcon.pixelArt ? 'is-pixel-art' : '',
          })
        : createServerEmblem(state.icon, state.type, 36),
    );
    const pickProfileBtn = el(
      'button',
      { type: 'button', className: 'btn btn-sm', disabled: state.installing },
      icon('upload', 13),
      t('iconConv.wizardUploadPhotoBtn'),
    );
    pickProfileBtn.addEventListener('click', () => {
      void openIconConverterFlow({
        mode: 'craftdeck',
        onConfirm: (sel) => {
          state.pendingCustomIcon = sel;
          render();
        },
      });
    });
    const clearProfileBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-sm', disabled: state.installing || !state.pendingCustomIcon },
      icon('trash', 13),
      t('common.remove'),
    );
    clearProfileBtn.addEventListener('click', () => {
      state.pendingCustomIcon = null;
      render();
    });

    const worldThumb = el(
      'div',
      { className: 'icon-conv-checker wizard-icon-thumb' },
      state.pendingWorldIcon
        ? el('img', {
            src: state.pendingWorldIcon.previewDataUrl,
            alt: '',
            className: state.pendingWorldIcon.pixelArt ? 'is-pixel-art' : '',
          })
        : icon('image', 22),
    );
    const pickWorldBtn = el(
      'button',
      { type: 'button', className: 'btn btn-sm', disabled: state.installing },
      icon('upload', 13),
      t('iconConv.wizardUpload64Btn'),
    );
    pickWorldBtn.addEventListener('click', () => {
      void openIconConverterFlow({
        mode: 'minecraft',
        onConfirm: (sel) => {
          state.pendingWorldIcon = sel;
          render();
        },
      });
    });
    const clearWorldBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-sm', disabled: state.installing || !state.pendingWorldIcon },
      icon('trash', 13),
      t('common.remove'),
    );
    clearWorldBtn.addEventListener('click', () => {
      state.pendingWorldIcon = null;
      render();
    });

    const customIconsRow = el(
      'div',
      { className: 'wizard-custom-icons-grid' },
      el(
        'div',
        { className: 'wizard-icon-card' },
        profileThumb,
        el(
          'div',
          { className: 'wizard-icon-meta' },
          el('div', { className: 'wizard-icon-title' }, t('iconConv.wizardProfileIconTitle')),
          el('div', { className: 'field-hint' }, t('iconConv.wizardProfileIconSub')),
          el('div', { className: 'input-row' }, pickProfileBtn, clearProfileBtn),
        ),
      ),
      el(
        'div',
        { className: 'wizard-icon-card' },
        worldThumb,
        el(
          'div',
          { className: 'wizard-icon-meta' },
          el('div', { className: 'wizard-icon-title' }, t('iconConv.wizardWorldIconTitle')),
          el('div', { className: 'field-hint' }, t('iconConv.wizardWorldIconSub')),
          el('div', { className: 'input-row' }, pickWorldBtn, clearWorldBtn),
        ),
      ),
    );

    const iconPicker = el('div', { className: 'icon-picker-grid' });
    for (const ic of SERVER_ICONS) {
      const b = el(
        'button',
        { className: `icon-choice${!state.pendingCustomIcon && state.icon === ic.key ? ' active' : ''}`, disabled: state.installing },
        createServerEmblem(ic.key, state.type, 30),
        el('span', {}, t(`icons.${ic.key}`)),
      );
      b.addEventListener('click', () => {
        state.icon = ic.key;
        state.pendingCustomIcon = null;
        render();
      });
      iconPicker.appendChild(b);
    }

    nodes.push(
      el(
        'div',
        { className: 'grid-2' },
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('wizard.nameLabel')), nameInput),
        el(
          'div',
          { className: 'field' },
          el('label', { className: 'field-label' }, t('wizard.dirLabel')),
          el('div', { className: 'input-row' }, dirInput, browseBtn),
        ),
      ),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('wizard.iconLabel')), customIconsRow, iconPicker),
    );

    const maxRam = Math.max(2048, sysInfo.recommendedMaxMB || 8192);
    const ramLabel = el('span', { className: 'badge badge-ok' }, formatMemoryMB(state.memoryMB));
    const ramSlider = el('input', {
      type: 'range',
      className: 'range-input',
      min: '1024',
      max: String(maxRam),
      step: '512',
      value: String(state.memoryMB),
      disabled: state.installing,
    }) as HTMLInputElement;
    ramSlider.addEventListener('input', () => {
      state.memoryMB = Number(ramSlider.value);
      ramLabel.textContent = formatMemoryMB(state.memoryMB);
    });

    const portInput = el('input', {
      type: 'number',
      className: 'input',
      value: String(state.port),
      min: '1024',
      max: '65535',
      disabled: state.installing,
    }) as HTMLInputElement;
    portInput.addEventListener('input', () => {
      state.port = Number(portInput.value) || 25565;
    });

    const onlineChk = el('input', {
      type: 'checkbox',
      checked: state.onlineMode,
      disabled: state.installing,
    }) as HTMLInputElement;
    onlineChk.addEventListener('change', () => {
      state.onlineMode = onlineChk.checked;
    });

    nodes.push(
      el(
        'div',
        { className: 'field' },
        el('div', { className: 'card-header' }, el('label', { className: 'field-label' }, t('wizard.ramLabel')), ramLabel),
        ramSlider,
      ),
      el(
        'div',
        { className: 'grid-2' },
        el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('wizard.portLabel')), portInput),
        el(
          'label',
          { className: 'toggle-row' },
          el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, t('wizard.onlineTitle')), el('span', { className: 'toggle-desc' }, t('wizard.onlineDesc'))),
          el('span', { className: 'switch' }, onlineChk, el('span', { className: 'switch-track' })),
        ),
      ),
    );

    if (state.type === 'vanilla') {
      const cliCheck = el('input', {
        type: 'checkbox',
        checked: state.downloadClient,
        disabled: state.installing,
      }) as HTMLInputElement;
      cliCheck.addEventListener('change', () => {
        state.downloadClient = cliCheck.checked;
      });
      nodes.push(
        el('label', { className: 'checkbox-line' }, cliCheck, el('span', {}, t('wizard.downloadClient'))),
      );
    }

    const eulaCheck = el('input', {
      type: 'checkbox',
      checked: state.acceptEula,
      disabled: state.installing,
    }) as HTMLInputElement;
    eulaCheck.addEventListener('change', () => {
      state.acceptEula = eulaCheck.checked;
    });
    nodes.push(
      el('label', { className: 'checkbox-line' }, eulaCheck, el('span', {}, t('wizard.acceptEula'))),
    );

    if (state.installError && !state.installing) {
      nodes.push(
        el('div', { className: 'alert alert-err', style: 'margin-top:10px;' }, el('span', {}, state.installError)),
      );
    }

    if (state.installing || state.progress) {
      progressFillEl = el('div', { className: 'progress-fill' });
      progressMsgEl = el('span', {}, state.progress?.message || t('wizard.preparing'));
      progressMetaEl = el('span', {}, '');
      nodes.push(
        el(
          'div',
          { className: 'progress-wrap' },
          el('div', { className: 'progress-track' }, progressFillEl),
          el('div', { className: 'progress-meta' }, progressMsgEl, progressMetaEl),
        ),
      );
      updateProgressUI();
    }

    return nodes;
  }

  function render() {
    cancelModpackDebounce?.();
    cancelModpackDebounce = null;
    modpackResultsEl = null;
    setModpackSearchBusy = null;

    const sameStep = state.lastRenderedStep === state.step;
    const prevScroll = sameStep ? body.scrollTop : 0;
    state.lastRenderedStep = state.step;

    clearChildren(body);
    clearChildren(footer);
    closeBtn.disabled = state.installing;

    if (state.modpackResult) {
      const summaryText = t('modpacks.applySummaryFiles', {
        files: state.modpackResult.installedFiles,
        overrides: state.modpackResult.overridesApplied,
      });
      body.appendChild(el('div', { className: 'alert alert-ok' }, el('span', {}, summaryText)));
      const manualBox = buildManualModsNotice(state.modpackResult.manualMods);
      if (manualBox) {
        body.appendChild(manualBox);
      }
      const doneBtn = el('button', { className: 'btn btn-primary' }, t('wizard.modpackDoneBtn'));
      doneBtn.addEventListener('click', cleanup);
      footer.appendChild(doneBtn);
      body.scrollTop = 0;
      return;
    }

    body.appendChild(renderStepper());
    if (state.step === 1) {
      body.append(...renderStep1());
      const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel'));
      cancelBtn.addEventListener('click', cleanup);

      if (state.mode === 'modpack') {
        const meta = state.modpackMeta;
        const isManualBlocked = Boolean(
          meta && meta.source === 'curseforge' && meta.manualWarning && !meta.hasServerPack,
        );
        const nextBtn = el(
          'button',
          { className: 'btn btn-primary', disabled: !meta || isManualBlocked },
          t('common.next'),
        );
        nextBtn.addEventListener('click', () => {
          state.step = 3;
          render();
        });
        footer.append(cancelBtn, nextBtn);
      } else {
        const nextBtn = el('button', { className: 'btn btn-primary' }, t('common.next'));
        nextBtn.addEventListener('click', () => {
          state.step = 2;
          if (state.versions.length === 0) {
            loadVersions(false);
          } else {
            render();
          }
        });
        footer.append(cancelBtn, nextBtn);
      }
    } else if (state.step === 2) {
      body.append(...renderStep2());
      const backBtn = el('button', { className: 'btn btn-ghost' }, t('common.back'));
      backBtn.addEventListener('click', () => {
        state.step = 1;
        render();
      });
      const canNext = Boolean(state.selectedVersion) && (state.type === 'vanilla' || Boolean(state.selectedBuild));
      const nextBtn = el('button', { className: 'btn btn-primary', disabled: !canNext }, t('common.next'));
      nextBtn.addEventListener('click', () => {
        state.step = 3;
        render();
      });
      footer.append(backBtn, nextBtn);
    } else {
      body.append(...renderStep3());
      if (state.installing) {
        const cancelDlBtn = el('button', { className: 'btn btn-danger' }, t('wizard.cancelInstallBtn'));
        cancelDlBtn.addEventListener('click', async () => {
          cancelDlBtn.disabled = true;
          cancelDlBtn.textContent = t('wizard.canceling');
          await CancelInstall();
        });
        footer.append(cancelDlBtn);
      } else {
        const backBtn = el('button', { className: 'btn btn-ghost' }, t('common.back'));
        backBtn.addEventListener('click', () => {
          state.step = state.mode === 'modpack' ? 1 : 2;
          render();
        });
        const installBtn = el('button', { className: 'btn btn-primary' }, icon('sparkles', 14), t('wizard.installBtn'));
        installBtn.addEventListener('click', startInstallation);
        footer.append(backBtn, installBtn);
      }
    }

    if (sameStep && prevScroll > 0) {
      body.scrollTop = prevScroll;
    } else if (!sameStep) {
      body.scrollTop = 0;
    }
  }

  modal.append(el('div', { className: 'modal-header' }, headerTitle, closeBtn), body, footer);
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);
  render();
  if (state.mode === 'modpack' && state.modpackSource !== 'local') {
    void searchModpackCatalog(state.modpackQuery);
  }
}
