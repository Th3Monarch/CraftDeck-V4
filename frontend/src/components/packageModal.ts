// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

import {
  BrowseDirectory,
  CancelPackageOp,
  DeleteGoogleDrivePackage,
  ExportServerPackageLocal,
  ExportServerPackageToDrive,
  GetGoogleDriveQuota,
  GetGoogleDriveStatus,
  ImportServer,
  ImportServerPackageFromDrive,
  ImportServerPackageLocal,
  ListGoogleDrivePackages,
  LoginGoogleDrive,
  OpenExternalURL,
  PickCraftDeckPackage,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes, formatSpeed, getServerTypeMeta } from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showPromptDialog, showToast } from './toast';

interface PackageProgressPayload {
  operation: string;
  phase: string;
  message: string;
  percent: number;
  processedBytes: number;
  totalBytes: number;
  processedFiles: number;
  totalFiles: number;
  speedBps: number;
}

function formatPhaseLabel(phase: string): string {
  switch (phase) {
    case 'scanning':
      return t('pkg.phaseScanning');
    case 'packing':
      return t('pkg.phasePacking');
    case 'uploading':
      return t('pkg.phaseUploading');
    case 'downloading':
      return t('pkg.phaseDownloading');
    case 'extracting':
      return t('pkg.phaseExtracting');
    case 'installing-engine':
      return t('pkg.phaseInstallingEngine');
    case 'done':
      return t('pkg.phaseDone');
    case 'canceled':
      return t('pkg.phaseCanceled');
    case 'error':
      return t('pkg.phaseError');
    default:
      return phase;
  }
}

function createProgressBox() {
  const wrap = el('div', { className: 'progress-wrap pkg-progress-wrap' });
  wrap.style.display = 'none';
  const fill = el('div', { className: 'progress-fill' });
  const msgEl = el('span', {}, '');
  const metaEl = el('span', {}, '');
  wrap.append(
    el('div', { className: 'progress-track' }, fill),
    el('div', { className: 'progress-meta' }, msgEl, metaEl),
  );

  const update = (p: PackageProgressPayload) => {
    wrap.style.display = 'flex';
    const label = formatPhaseLabel(p.phase);
    msgEl.textContent = p.message ? `${label} — ${p.message}` : label;
    if (p.percent < 0) {
      fill.classList.add('indeterminate');
      metaEl.textContent = '';
    } else {
      fill.classList.remove('indeterminate');
      fill.style.width = `${Math.max(0, Math.min(100, Math.round(p.percent * 100)))}%`;
      const parts: string[] = [`${Math.round(p.percent * 100)}%`];
      if (p.totalBytes > 0) {
        parts.push(`${formatBytes(p.processedBytes)} / ${formatBytes(p.totalBytes)}`);
      } else if (p.processedBytes > 0) {
        parts.push(formatBytes(p.processedBytes));
      }
      const spd = formatSpeed(p.speedBps);
      if (spd) parts.push(spd);
      metaEl.textContent = parts.join(' · ');
    }
  };

  const reset = () => {
    wrap.style.display = 'none';
    fill.classList.remove('indeterminate');
    fill.style.width = '0%';
    msgEl.textContent = '';
    metaEl.textContent = '';
  };

  return { wrap, update, reset };
}

export function openExportPackageModal(
  inst: model.ServerInstance,
  isRunning: () => boolean,
  onOpenDriveSettings: () => void,
): void {
  const backdrop = el('div', { className: 'modal-backdrop' });
  let busy = false;
  let lastPercent: number | null = null;
  let activeExportBtn: HTMLButtonElement | null = null;
  let destination: 'local' | 'drive' = 'local';
  let driveStatus: model.GoogleDriveStatus | null = null;
  let driveQuota: model.DriveStorageQuota | null = null;
  let driveLoading = true;

  const loadDriveQuota = () => {
    if (!driveStatus?.connected) {
      driveQuota = null;
      return;
    }
    void GetGoogleDriveQuota()
      .then((q) => {
        driveQuota = q;
        if (!busy) render();
      })
      .catch(() => {});
  };

  const opts = {
    includeWorlds: true,
    includeAddons: true,
    includeEngine: true,
    includeLogs: false,
    includeBackups: false,
  };

  const progress = createProgressBox();
  const body = el('div', { className: 'modal-body pkg-modal-body' });
  const footerLeft = el('div', { className: 'input-row' });
  const footerRight = el('div', { className: 'input-row' });

  const unsubProg = EventsOn('package:progress', (p: PackageProgressPayload) => {
    if (p.operation === 'export-local' || p.operation === 'export-drive') {
      progress.update(p);
      lastPercent = p.percent >= 0 ? Math.round(p.percent * 100) : null;
      if (activeExportBtn && busy) {
        if (lastPercent !== null) {
          activeExportBtn.classList.add('btn-loading', 'has-progress');
          activeExportBtn.style.setProperty('--btn-progress', `${Math.max(0, Math.min(100, lastPercent))}%`);
        } else {
          activeExportBtn.classList.add('btn-loading');
          activeExportBtn.classList.remove('has-progress');
          activeExportBtn.style.removeProperty('--btn-progress');
        }
      }
    }
  });
  const unsubDrive = EventsOn('gdrive:status', (st: model.GoogleDriveStatus) => {
    driveStatus = st;
    driveLoading = false;
    if (st?.connected) loadDriveQuota();
    else driveQuota = null;
    if (!busy) render();
  });

  const close = () => {
    if (busy) return;
    document.removeEventListener('keydown', onKey);
    unsubProg();
    unsubDrive();
    backdrop.remove();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && !busy) close();
  };
  document.addEventListener('keydown', onKey);

  void GetGoogleDriveStatus()
    .then((st) => {
      driveStatus = st;
      if (st?.connected) loadDriveQuota();
    })
    .catch(() => {})
    .finally(() => {
      driveLoading = false;
      if (!busy) render();
    });

  const makeCheck = (key: keyof typeof opts, labelKey: string, descKey: string) => {
    const cb = el('input', { type: 'checkbox' }) as HTMLInputElement;
    cb.checked = opts[key];
    cb.disabled = busy;
    cb.addEventListener('change', () => {
      opts[key] = cb.checked;
    });
    return el(
      'label',
      { className: 'pkg-check-row' },
      cb,
      el(
        'div',
        { className: 'pkg-check-copy' },
        el('div', { className: 'pkg-check-title' }, t(labelKey)),
        el('div', { className: 'pkg-check-desc' }, t(descKey)),
      ),
    );
  };

  const render = () => {
    clearChildren(body);
    clearChildren(footerLeft);
    clearChildren(footerRight);

    const runningNow = isRunning();
    if (runningNow) {
      body.appendChild(
        el('div', { className: 'alert alert-warn' }, icon('shield', 14), el('span', {}, t('pkg.stopBeforeExport'))),
      );
    }

    const checksCard = el(
      'div',
      { className: 'pkg-checks-card' },
      el('div', { className: 'field-label' }, t('pkg.includeSectionTitle')),
      makeCheck('includeWorlds', 'pkg.optWorlds', 'pkg.optWorldsDesc'),
      makeCheck('includeAddons', 'pkg.optAddons', 'pkg.optAddonsDesc'),
      makeCheck('includeEngine', 'pkg.optEngine', 'pkg.optEngineDesc'),
      makeCheck('includeLogs', 'pkg.optLogs', 'pkg.optLogsDesc'),
      makeCheck('includeBackups', 'pkg.optBackups', 'pkg.optBackupsDesc'),
    );

    const localBtn = el(
      'button',
      {
        type: 'button',
        className: `pkg-dest-card${destination === 'local' ? ' active' : ''}`,
        disabled: busy,
      },
      el('div', { className: 'pkg-dest-icon' }, icon('download', 18)),
      el(
        'div',
        { className: 'pkg-dest-copy' },
        el('div', { className: 'pkg-dest-title' }, t('pkg.destLocalTitle')),
        el('div', { className: 'pkg-dest-sub' }, t('pkg.destLocalSub')),
      ),
    );
    localBtn.addEventListener('click', () => {
      destination = 'local';
      render();
    });

    const driveBtn = el(
      'button',
      {
        type: 'button',
        className: `pkg-dest-card${destination === 'drive' ? ' active' : ''}`,
        disabled: busy,
      },
      el('div', { className: 'pkg-dest-icon' }, icon('cloud', 18)),
      el(
        'div',
        { className: 'pkg-dest-copy' },
        el('div', { className: 'pkg-dest-title' }, t('pkg.destDriveTitle')),
        el(
          'div',
          { className: 'pkg-dest-sub' },
          driveLoading
            ? t('common.loading')
            : driveStatus?.connected
              ? [
                  driveStatus.email || t('gdrive.connectedLabel'),
                  driveQuota
                    ? driveQuota.availableBytes < 0
                      ? t('pkg.driveUnlimited')
                      : t('pkg.driveFreeSpace', { free: formatBytes(driveQuota.availableBytes) })
                    : '',
                ]
                  .filter(Boolean)
                  .join(' · ')
              : t('pkg.destDriveNotConnected'),
        ),
      ),
    );
    driveBtn.addEventListener('click', () => {
      destination = 'drive';
      render();
    });

    const destWrap = el(
      'div',
      { className: 'field' },
      el('div', { className: 'field-label' }, t('pkg.destinationLabel')),
      el('div', { className: 'pkg-dest-grid' }, localBtn, driveBtn),
    );

    let driveHint: HTMLElement | null = null;
    if (destination === 'drive' && !driveLoading && !driveStatus?.connected) {
      const actionBtn = el(
        'button',
        { type: 'button', className: 'btn btn-primary btn-sm', disabled: busy },
        icon(driveStatus?.configured ? 'globe' : 'settings', 13),
        driveStatus?.configured ? t('gdrive.connectBtn') : t('gdrive.configureBtn'),
      );
      actionBtn.addEventListener('click', async () => {
        if (!driveStatus?.configured) {
          close();
          onOpenDriveSettings();
          return;
        }
        showToast(t('gdrive.connectingToast'), 'info', 4000);
        try {
          driveStatus = await LoginGoogleDrive();
          loadDriveQuota();
          showToast(t('gdrive.connectedToast', { email: driveStatus.email || 'Google Drive' }), 'success');
          render();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5500);
        }
      });
      driveHint = el(
        'div',
        { className: 'alert alert-info pkg-inline-alert' },
        el('span', {}, driveStatus?.configured ? t('gdrive.connectPrompt') : t('gdrive.needClientIdPrompt')),
        actionBtn,
      );
    }

    body.append(checksCard, destWrap);
    if (driveHint) body.append(driveHint);
    body.append(progress.wrap);

    if (busy) {
      const cancelOpBtn = el('button', { type: 'button', className: 'btn btn-danger-outline btn-sm' }, t('common.cancel'));
      cancelOpBtn.addEventListener('click', () => {
        void CancelPackageOp();
      });
      footerLeft.appendChild(cancelOpBtn);
    }

    const closeBtn = el('button', { type: 'button', className: 'btn btn-ghost', disabled: busy }, t('common.close'));
    closeBtn.addEventListener('click', close);

    const canExport = !runningNow && !busy && (destination === 'local' || Boolean(driveStatus?.connected));
    const exportBtn = el(
      'button',
      {
        type: 'button',
        className: `btn btn-primary${busy ? ' btn-loading' : ''}${busy && lastPercent !== null ? ' has-progress' : ''}`,
        disabled: !canExport,
      },
      icon(destination === 'drive' ? 'cloud' : 'package', 14),
      destination === 'drive' ? t('pkg.uploadDriveBtn') : t('pkg.exportLocalBtn'),
    ) as HTMLButtonElement;
    if (busy && lastPercent !== null) {
      exportBtn.style.setProperty('--btn-progress', `${Math.max(0, Math.min(100, lastPercent))}%`);
    }
    activeExportBtn = exportBtn;
    exportBtn.addEventListener('click', async () => {
      if (!canExport) return;
      busy = true;
      lastPercent = null;
      progress.reset();
      render();
      try {
        const reqOpts = new model.ExportPackageOptions(opts);
        const res = destination === 'drive'
          ? await ExportServerPackageToDrive(inst.id, reqOpts)
          : await ExportServerPackageLocal(inst.id, reqOpts);

        if (!res || (!res.localPath && !res.driveFileId)) {
          // User canceled SaveFileDialog
          busy = false;
          progress.reset();
          render();
          return;
        }
        if (res.destination === 'drive') {
          showToast(t('pkg.exportDriveSuccess', { name: res.fileName, size: formatBytes(res.sizeBytes) }), 'success', 5500);
          if (res.driveWebLink) {
            const link = res.driveWebLink;
            const openDriveBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('globe', 13), t('gdrive.openInDriveBtn'));
            openDriveBtn.addEventListener('click', () => void OpenExternalURL(link));
            footerLeft.appendChild(openDriveBtn);
          }
        } else {
          showToast(t('pkg.exportLocalSuccess', { name: res.fileName, size: formatBytes(res.sizeBytes) }), 'success', 5000);
        }
        busy = false;
        render();
      } catch (err) {
        showToast(errorMessage(err), 'error', 6000);
        busy = false;
        render();
      }
    });

    footerRight.append(closeBtn, exportBtn);
  };

  const closeX = el('button', { type: 'button', className: 'modal-close-icon', title: t('common.close') }, icon('close', 16));
  closeX.addEventListener('click', close);

  const modal = el(
    'div',
    { className: 'modal modal-wide pkg-modal' },
    el(
      'div',
      { className: 'modal-header' },
      el('div', { className: 'modal-title' }, icon('package', 16), t('pkg.exportTitle', { name: inst.name })),
      closeX,
    ),
    body,
    el('div', { className: 'modal-footer modal-footer-split' }, footerLeft, footerRight),
  );
  backdrop.appendChild(modal);
  backdrop.addEventListener('mousedown', (e) => {
    if (e.target === backdrop && !busy) close();
  });
  document.body.appendChild(backdrop);
  render();
}

function suggestDestDir(baseDir: string, serverName: string): string {
  const base = (baseDir || '').replace(/[\\/]+$/, '');
  if (!base) return '';
  const slug =
    serverName
      .toLowerCase()
      .replace(/[^a-z0-9\s_-]/g, '')
      .trim()
      .replace(/[\s_]+/g, '-')
      .slice(0, 40)
      .replace(/^-+|-+$/g, '') || 'miserver';
  const sep = base.includes('\\') ? '\\' : '/';
  return `${base}${sep}${slug}`;
}

export function openImportPackageModal(
  sysInfo: model.SystemInfo,
  onImported: (inst: model.ServerInstance) => void,
  onOpenDriveSettings: () => void,
  initialInspected?: model.PackageInspectResult | null,
): void {
  document.getElementById('pkg-import-modal')?.remove();
  const backdrop = el('div', { id: 'pkg-import-modal', className: 'modal-backdrop' });
  type ImportTab = 'local' | 'drive' | 'folder';
  let activeTab: ImportTab = 'local';
  let busy = false;
  let lastPercent: number | null = null;
  let activeImportBtn: HTMLButtonElement | null = null;

  // Local .craftdeck state
  let inspected: model.PackageInspectResult | null = initialInspected || null;
  let trustedLaunchConfirmed = false;
  let localName = initialInspected
    ? initialInspected.manifest.name || initialInspected.fileName.replace(/\.craftdeck$/i, '')
    : '';
  let localDestDir = initialInspected ? suggestDestDir(sysInfo.defaultBaseDir, localName) : '';

  // Drive state
  let driveStatus: model.GoogleDriveStatus | null = null;
  let driveLoading = true;
  let driveFiles: model.DrivePackageFile[] = [];
  let driveFilesLoading = false;
  let selectedDriveFile: model.DrivePackageFile | null = null;
  let driveName = '';
  let driveDestDir = '';

  const progress = createProgressBox();
  const body = el('div', { className: 'modal-body pkg-modal-body' });
  const footerLeft = el('div', { className: 'input-row' });
  const footerRight = el('div', { className: 'input-row' });

  const unsubProg = EventsOn('package:progress', (p: PackageProgressPayload) => {
    if (p.operation === 'import-local' || p.operation === 'import-drive') {
      progress.update(p);
      lastPercent = p.percent >= 0 ? Math.round(p.percent * 100) : null;
      if (activeImportBtn && busy) {
        if (lastPercent !== null) {
          activeImportBtn.classList.add('btn-loading', 'has-progress');
          activeImportBtn.style.setProperty('--btn-progress', `${Math.max(0, Math.min(100, lastPercent))}%`);
        } else {
          activeImportBtn.classList.add('btn-loading');
          activeImportBtn.classList.remove('has-progress');
          activeImportBtn.style.removeProperty('--btn-progress');
        }
      }
    }
  });
  const unsubDrive = EventsOn('gdrive:status', (st: model.GoogleDriveStatus) => {
    driveStatus = st;
    driveLoading = false;
    if (st.connected) {
      void loadDriveFiles();
    } else {
      driveFiles = [];
    }
    if (!busy && activeTab === 'drive') render();
  });

  const close = () => {
    if (busy) return;
    document.removeEventListener('keydown', onKey);
    unsubProg();
    unsubDrive();
    backdrop.remove();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && !busy) close();
  };
  document.addEventListener('keydown', onKey);

  const loadDriveFiles = async () => {
    if (!driveStatus?.connected) return;
    driveFilesLoading = true;
    if (activeTab === 'drive') render();
    try {
      driveFiles = (await ListGoogleDrivePackages()) || [];
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    } finally {
      driveFilesLoading = false;
      if (activeTab === 'drive') render();
    }
  };

  void GetGoogleDriveStatus()
    .then(async (st) => {
      driveStatus = st;
      if (st.connected) {
        await loadDriveFiles();
      }
    })
    .catch(() => {})
    .finally(() => {
      driveLoading = false;
      if (!busy && activeTab === 'drive') render();
    });

  const renderTabs = () => {
    const bar = el('div', { className: 'settings-tabs' });
    const defs: Array<{ id: ImportTab; ico: 'package' | 'cloud' | 'folder'; label: string }> = [
      { id: 'local', ico: 'package', label: t('pkg.tabLocalFile') },
      { id: 'drive', ico: 'cloud', label: t('pkg.tabGoogleDrive') },
      { id: 'folder', ico: 'folder', label: t('pkg.tabExistingFolder') },
    ];
    for (const d of defs) {
      const btn = el(
        'button',
        {
          type: 'button',
          className: `settings-tab-btn${activeTab === d.id ? ' active' : ''}`,
          disabled: busy,
        },
        icon(d.ico, 14),
        d.label,
      );
      btn.addEventListener('click', () => {
        if (busy || activeTab === d.id) return;
        activeTab = d.id;
        progress.reset();
        render();
      });
      bar.appendChild(btn);
    }
    return bar;
  };

  const render = () => {
    clearChildren(body);
    clearChildren(footerLeft);
    clearChildren(footerRight);

    body.appendChild(renderTabs());

    if (activeTab === 'local') {
      const pickBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm', disabled: busy }, icon('upload', 14), inspected ? t('pkg.changeFileBtn') : t('pkg.pickFileBtn'));
      pickBtn.addEventListener('click', async () => {
        try {
          const res = await PickCraftDeckPackage();
          if (!res || !res.path) return;
          inspected = res;
          trustedLaunchConfirmed = false;
          localName = res.manifest.name || res.fileName.replace(/\.craftdeck$/i, '');
          if (!localDestDir.trim()) {
            localDestDir = suggestDestDir(sysInfo.defaultBaseDir, localName);
          }
          render();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
        }
      });

      if (!inspected) {
        body.appendChild(
          el(
            'div',
            { className: 'pkg-empty-drop' },
            icon('package', 34),
            el('div', { className: 'pkg-empty-title' }, t('pkg.pickPromptTitle')),
            el('div', { className: 'pkg-empty-sub' }, t('pkg.pickPromptSub')),
            pickBtn,
          ),
        );
      } else {
        const m = inspected.manifest;
        const meta = getServerTypeMeta(m.serverType);
        const nameInput = el('input', { className: 'input', type: 'text', value: localName, disabled: busy }) as HTMLInputElement;
        nameInput.addEventListener('input', () => {
          localName = nameInput.value;
        });
        const destInput = el('input', { className: 'input', type: 'text', value: localDestDir, placeholder: t('pkg.destFolderPlaceholder'), disabled: busy }) as HTMLInputElement;
        destInput.addEventListener('input', () => {
          localDestDir = destInput.value;
        });
        const browseBtn = el('button', { type: 'button', className: 'btn btn-sm', disabled: busy }, icon('folder', 13), t('common.browse'));
        browseBtn.addEventListener('click', async () => {
          const dir = await BrowseDirectory(t('pkg.destFolderDialogTitle'), sysInfo.defaultBaseDir);
          if (dir) {
            localDestDir = dir;
            render();
          }
        });

        const launchWarnings = inspected.launchWarnings || [];
        let warningBox: HTMLElement | null = null;
        if (launchWarnings.length > 0) {
          const trustChk = el('input', { type: 'checkbox', checked: trustedLaunchConfirmed, disabled: busy }) as HTMLInputElement;
          trustChk.addEventListener('change', () => {
            trustedLaunchConfirmed = trustChk.checked;
            if (activeImportBtn) {
              activeImportBtn.disabled = busy || !inspected || !localDestDir.trim() || !trustedLaunchConfirmed;
            }
          });
          warningBox = el(
            'div',
            { className: 'alert alert-warn', style: 'display:flex;flex-direction:column;gap:6px;' },
            el('strong', {}, t('pkg.untrustedLaunchTitle')),
            el('div', { className: 'field-hint' }, t('pkg.untrustedLaunchDesc')),
            ...launchWarnings.map((w) => el('div', { className: 'field-hint', style: 'font-family:var(--mono, monospace);word-break:break-word;' }, `• ${w}`)),
            el('label', { className: 'checkbox-line' }, trustChk, el('span', {}, t('pkg.untrustedLaunchConfirm'))),
          );
        }

        body.append(
          el(
            'div',
            { className: 'pkg-preview-card' },
            el(
              'div',
              { className: 'pkg-preview-head' },
              el(
                'div',
                {},
                el('div', { className: 'pkg-preview-name' }, m.name),
                el('div', { className: 'field-hint' }, `${inspected.fileName} · ${formatBytes(inspected.sizeBytes)} · ${m.fileCount} ${t('pkg.filesLabel')}`),
              ),
              pickBtn,
            ),
            el(
              'div',
              { className: 'pkg-badges-row' },
              el('span', { className: 'badge badge-ok' }, meta.label),
              el('span', { className: 'badge badge-neutral' }, `MC ${m.mcVersion}`),
              el('span', { className: 'badge badge-neutral' }, `${m.memoryMB} MB RAM`),
              el('span', { className: `badge ${m.options.includeEngine ? 'badge-ok' : 'badge-warn'}` }, m.options.includeEngine ? t('pkg.badgeEngineIncluded') : t('pkg.badgeEngineAuto')),
            ),
          ),
        );
        if (warningBox) {
          body.append(warningBox);
        }
        body.append(
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('header.importNameLabel')), nameInput),
          el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('pkg.destFolderLabel')), el('div', { className: 'input-row' }, destInput, browseBtn)),
          progress.wrap,
        );
      }

      const closeBtn = el('button', { type: 'button', className: 'btn btn-ghost', disabled: busy }, t('common.close'));
      closeBtn.addEventListener('click', close);
      const needsLaunchConfirm = Boolean(inspected?.launchWarnings?.length) && !trustedLaunchConfirmed;
      const importBtn = el(
        'button',
        {
          type: 'button',
          className: `btn btn-primary${busy ? ' btn-loading' : ''}${busy && lastPercent !== null ? ' has-progress' : ''}`,
          disabled: busy || !inspected || !localDestDir.trim() || needsLaunchConfirm,
        },
        icon('download', 14),
        t('pkg.importNowBtn'),
      ) as HTMLButtonElement;
      if (busy && lastPercent !== null) {
        importBtn.style.setProperty('--btn-progress', `${Math.max(0, Math.min(100, lastPercent))}%`);
      }
      activeImportBtn = importBtn;
      importBtn.addEventListener('click', async () => {
        if (!inspected || !localDestDir.trim() || busy) return;
        busy = true;
        lastPercent = null;
        progress.reset();
        render();
        try {
          const saved = await ImportServerPackageLocal(inspected.path, localName.trim(), localDestDir.trim());
          showToast(t('header.importSuccess', { name: saved.name }), 'success', 4500);
          busy = false;
          close();
          onImported(saved);
        } catch (err) {
          showToast(errorMessage(err), 'error', 6000);
          busy = false;
          render();
        }
      });
      footerRight.append(closeBtn, importBtn);
    } else if (activeTab === 'drive') {
      if (driveLoading) {
        body.appendChild(el('div', { className: 'empty-box' }, t('common.loading')));
      } else if (!driveStatus?.connected) {
        const actionBtn = el(
          'button',
          { type: 'button', className: 'btn btn-primary btn-sm' },
          icon(driveStatus?.configured ? 'globe' : 'settings', 14),
          driveStatus?.configured ? t('gdrive.connectBtn') : t('gdrive.configureBtn'),
        );
        actionBtn.addEventListener('click', async () => {
          if (!driveStatus?.configured) {
            close();
            onOpenDriveSettings();
            return;
          }
          showToast(t('gdrive.connectingToast'), 'info', 4000);
          try {
            driveStatus = await LoginGoogleDrive();
            await loadDriveFiles();
          } catch (err) {
            showToast(errorMessage(err), 'error', 5500);
          }
        });
        body.appendChild(
          el(
            'div',
            { className: 'pkg-empty-drop' },
            icon('cloud', 34),
            el('div', { className: 'pkg-empty-title' }, t('gdrive.notConnectedTitle')),
            el('div', { className: 'pkg-empty-sub' }, driveStatus?.configured ? t('gdrive.connectPrompt') : t('gdrive.needClientIdPrompt')),
            actionBtn,
          ),
        );
      } else {
        const refreshBtn = el('button', { type: 'button', className: `btn btn-ghost btn-sm${driveFilesLoading ? ' btn-loading' : ''}`, disabled: driveFilesLoading || busy }, icon('refresh', 13), t('common.refresh'));
        refreshBtn.addEventListener('click', () => void loadDriveFiles());

        body.appendChild(
          el(
            'div',
            { className: 'pkg-drive-bar' },
            el('span', { className: 'field-hint' }, `${driveStatus.email || 'Google Drive'} · ${driveStatus.folderName}`),
            refreshBtn,
          ),
        );

        if (driveFilesLoading) {
          body.appendChild(el('div', { className: 'empty-box' }, t('common.loading')));
        } else if (driveFiles.length === 0) {
          body.appendChild(el('div', { className: 'empty-box' }, t('pkg.driveEmpty')));
        } else {
          const listEl = el('div', { className: 'pkg-drive-list' });
          for (const df of driveFiles) {
            const isSel = selectedDriveFile?.id === df.id;
            const delBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-xs', title: t('common.delete'), disabled: busy }, icon('trash', 13));
            delBtn.addEventListener('click', async (ev) => {
              ev.stopPropagation();
              const ok = await showConfirmDialog({
                title: t('pkg.deleteDriveTitle', { name: df.name }),
                message: t('pkg.deleteDriveMsg'),
                confirmText: t('common.delete'),
                danger: true,
              });
              if (!ok.confirmed) return;
              try {
                await DeleteGoogleDrivePackage(df.id);
                if (selectedDriveFile?.id === df.id) selectedDriveFile = null;
                showToast(t('pkg.deleteDriveDone'), 'info');
                await loadDriveFiles();
              } catch (err) {
                showToast(errorMessage(err), 'error', 5000);
              }
            });

            const meta = df.serverType ? getServerTypeMeta(df.serverType) : null;
            const row = el(
              'div',
              { className: `pkg-drive-row${isSel ? ' active' : ''}` },
              el(
                'div',
                { style: 'min-width:0;flex:1;' },
                el('div', { className: 'pkg-preview-name' }, df.serverName || df.name),
                el(
                  'div',
                  { className: 'pkg-badges-row', style: 'margin-top:4px;' },
                  meta ? el('span', { className: 'badge badge-ok' }, meta.label) : null,
                  df.mcVersion ? el('span', { className: 'badge badge-neutral' }, `MC ${df.mcVersion}`) : null,
                  el('span', { className: 'badge badge-neutral' }, formatBytes(df.sizeBytes)),
                  el('span', { className: 'field-hint' }, df.modifiedAt ? new Date(df.modifiedAt).toLocaleDateString() : ''),
                ),
              ),
              delBtn,
            );
            row.addEventListener('click', () => {
              if (busy) return;
              selectedDriveFile = df;
              driveName = df.serverName || df.name.replace(/\.craftdeck$/i, '');
              render();
            });
            listEl.appendChild(row);
          }
          body.appendChild(listEl);
        }

        if (selectedDriveFile) {
          const nameInput = el('input', { className: 'input', type: 'text', value: driveName, disabled: busy }) as HTMLInputElement;
          nameInput.addEventListener('input', () => {
            driveName = nameInput.value;
          });
          const destInput = el('input', { className: 'input', type: 'text', value: driveDestDir, placeholder: t('pkg.destFolderPlaceholder'), disabled: busy }) as HTMLInputElement;
          destInput.addEventListener('input', () => {
            driveDestDir = destInput.value;
          });
          const browseBtn = el('button', { type: 'button', className: 'btn btn-sm', disabled: busy }, icon('folder', 13), t('common.browse'));
          browseBtn.addEventListener('click', async () => {
            const dir = await BrowseDirectory(t('pkg.destFolderDialogTitle'), sysInfo.defaultBaseDir);
            if (dir) {
              driveDestDir = dir;
              render();
            }
          });
          body.append(
            el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('header.importNameLabel')), nameInput),
            el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('pkg.destFolderLabel')), el('div', { className: 'input-row' }, destInput, browseBtn)),
            progress.wrap,
          );
        }
      }

      const closeBtn = el('button', { type: 'button', className: 'btn btn-ghost', disabled: busy }, t('common.close'));
      closeBtn.addEventListener('click', close);
      const importBtn = el(
        'button',
        {
          type: 'button',
          className: `btn btn-primary${busy ? ' btn-loading' : ''}${busy && lastPercent !== null ? ' has-progress' : ''}`,
          disabled: busy || !selectedDriveFile || !driveDestDir.trim(),
        },
        icon('cloud', 14),
        t('pkg.importFromDriveBtn'),
      ) as HTMLButtonElement;
      if (busy && lastPercent !== null) {
        importBtn.style.setProperty('--btn-progress', `${Math.max(0, Math.min(100, lastPercent))}%`);
      }
      activeImportBtn = importBtn;
      importBtn.addEventListener('click', async () => {
        if (!selectedDriveFile || !driveDestDir.trim() || busy) return;
        const confirmed = await showConfirmDialog({
          title: t('pkg.driveUntrustedConfirmTitle'),
          message: t('pkg.driveUntrustedConfirmMsg', { name: selectedDriveFile.name }),
          confirmText: t('pkg.importFromDriveBtn'),
          cancelText: t('common.cancel'),
        });
        if (!confirmed.confirmed) return;
        busy = true;
        lastPercent = null;
        progress.reset();
        render();
        try {
          const saved = await ImportServerPackageFromDrive(selectedDriveFile.id, selectedDriveFile.name, driveName.trim(), driveDestDir.trim());
          showToast(t('header.importSuccess', { name: saved.name }), 'success', 4500);
          busy = false;
          close();
          onImported(saved);
        } catch (err) {
          showToast(errorMessage(err), 'error', 6000);
          busy = false;
          render();
        }
      });
      footerRight.append(closeBtn, importBtn);
    } else {
      const folderBtn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('folder', 14), t('pkg.pickFolderBtn'));
      folderBtn.addEventListener('click', async () => {
        try {
          const dir = await BrowseDirectory(t('header.importDialogTitle'), sysInfo.defaultBaseDir);
          if (!dir) return;
          const baseName = dir.split(/[\\/]/).filter(Boolean).pop() || t('header.importDefaultName');
          const promptRes = await showPromptDialog({
            title: t('header.importModalTitle'),
            label: t('header.importNameLabel'),
            initialValue: baseName,
            confirmText: t('nav.import'),
          });
          if (!promptRes) return;
          const imported = await ImportServer(promptRes.value, dir);
          showToast(t('header.importSuccess', { name: imported.name }), 'success');
          close();
          onImported(imported);
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
        }
      });
      body.appendChild(
        el(
          'div',
          { className: 'pkg-empty-drop' },
          icon('folder', 34),
          el('div', { className: 'pkg-empty-title' }, t('pkg.folderPromptTitle')),
          el('div', { className: 'pkg-empty-sub' }, t('pkg.folderPromptSub')),
          folderBtn,
        ),
      );
      const closeBtn = el('button', { type: 'button', className: 'btn btn-ghost' }, t('common.close'));
      closeBtn.addEventListener('click', close);
      footerRight.appendChild(closeBtn);
    }

    if (busy) {
      const cancelOpBtn = el('button', { type: 'button', className: 'btn btn-danger-outline btn-sm' }, t('common.cancel'));
      cancelOpBtn.addEventListener('click', () => {
        void CancelPackageOp();
      });
      footerLeft.appendChild(cancelOpBtn);
    }
  };

  const closeX = el('button', { type: 'button', className: 'modal-close-icon', title: t('common.close') }, icon('close', 16));
  closeX.addEventListener('click', close);

  const modal = el(
    'div',
    { className: 'modal modal-wide pkg-modal' },
    el(
      'div',
      { className: 'modal-header' },
      el('div', { className: 'modal-title' }, icon('import', 16), t('pkg.importTitle')),
      closeX,
    ),
    body,
    el('div', { className: 'modal-footer modal-footer-split' }, footerLeft, footerRight),
  );
  backdrop.appendChild(modal);
  backdrop.addEventListener('mousedown', (e) => {
    if (e.target === backdrop && !busy) close();
  });
  document.body.appendChild(backdrop);
  render();
}
