import {
  ApplyServerWorldIcon,
  BrowseDirectory,
  ClearServerWorldIcon,
  CloneServer,
  GetWorldSummary,
  ListServerFiles,
  ReadServerFile,
  ResetWorldDimension,
  WriteServerFile,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { mountBackupsTab } from './backupsTab';
import { mountDataPacksSection } from './datapacksSection';
import { openIconConverterFlow } from './iconConverterModal';
import { showConfirmDialog, showPromptDialog, showToast } from './toast';

export async function mountWorldsFilesTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  sysInfo: model.SystemInfo,
  isRunning: () => boolean,
  onCloned: (cloned: model.ServerInstance) => void,
  onExportPackage?: () => void,
): Promise<void> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('worlds.loading')));

  let summary: model.WorldSummary | null = null;
  try {
    summary = await GetWorldSummary(inst.id);
  } catch (err) {
    showToast(errorMessage(err), 'error');
  }

  clearChildren(container);

  const iconPreviewWrap = el('div', { className: 'world-icon-box' });
  const renderIconPreview = (dataUrl: string) => {
    clearChildren(iconPreviewWrap);
    const img = dataUrl
      ? el('img', { className: 'server-icon-preview', src: dataUrl, alt: 'server-icon.png' })
      : el('div', { className: 'server-icon-preview', style: 'display:flex;align-items:center;justify-content:center;color:var(--text-dim);font-size:0.7rem;' }, '64×64');

    const pickIconBtn = el('button', { className: 'btn btn-sm' }, icon('palette', 13), t('worlds.changeIconBtn'));
    pickIconBtn.addEventListener('click', () => {
      void openIconConverterFlow({
        mode: 'minecraft',
        onConfirm: async (sel) => {
          const nextUrl = await ApplyServerWorldIcon(inst.id, sel.srcPath, sel.fitMode, sel.pixelArt, sel.rotateDeg, sel.flipH, sel.flipV);
          if (nextUrl) {
            renderIconPreview(nextUrl);
            showToast(t('worlds.iconSaved'), 'success');
            if (isRunning()) {
              showToast(t('iconConv.restartHintToast'), 'info', 5500);
            }
          }
        },
      });
    });

    const clearIconBtn = el(
      'button',
      { type: 'button', className: 'btn btn-ghost btn-sm', disabled: !dataUrl },
      icon('trash', 13),
      t('common.remove'),
    ) as HTMLButtonElement;
    clearIconBtn.addEventListener('click', async () => {
      try {
        await ClearServerWorldIcon(inst.id);
        renderIconPreview('');
        showToast(t('iconConv.worldIconCleared'), 'info');
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    iconPreviewWrap.append(
      img,
      el(
        'div',
        { className: 'field' },
        el('strong', {}, t('worlds.officialIconTitle')),
        el('span', { className: 'field-hint' }, t('worlds.officialIconHint')),
        el('div', { className: 'input-row' }, pickIconBtn, clearIconBtn),
      ),
    );
  };
  renderIconPreview(summary?.iconDataUrl || '');

  const runningNow = isRunning();

  const resetNetherBtn = el(
    'button',
    { className: 'btn btn-sm btn-danger-outline', disabled: runningNow || !summary?.hasNether },
    icon('refresh', 13),
    t('worlds.resetNetherBtn'),
  );
  resetNetherBtn.addEventListener('click', async () => {
    const res = await showConfirmDialog({
      title: t('worlds.resetNetherTitle'),
      message: t('worlds.resetNetherMsg'),
      confirmText: t('worlds.resetNetherBtn'),
      danger: true,
      checkboxLabel: t('worlds.preBackupCheckbox'),
    });
    if (!res.confirmed) return;
    try {
      await ResetWorldDimension(inst.id, 'nether', res.checked);
      showToast(t('worlds.resetNetherDone'), 'success');
      await mountWorldsFilesTab(container, inst, sysInfo, isRunning, onCloned, onExportPackage);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  const resetEndBtn = el(
    'button',
    { className: 'btn btn-sm btn-danger-outline', disabled: runningNow || !summary?.hasEnd },
    icon('refresh', 13),
    t('worlds.resetEndBtn'),
  );
  resetEndBtn.addEventListener('click', async () => {
    const res = await showConfirmDialog({
      title: t('worlds.resetEndTitle'),
      message: t('worlds.resetEndMsg'),
      confirmText: t('worlds.resetEndBtn'),
      danger: true,
      checkboxLabel: t('worlds.preBackupCheckbox'),
    });
    if (!res.confirmed) return;
    try {
      await ResetWorldDimension(inst.id, 'end', res.checked);
      showToast(t('worlds.resetEndDone'), 'success');
      await mountWorldsFilesTab(container, inst, sysInfo, isRunning, onCloned, onExportPackage);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  const cloneBtn = el('button', { className: 'btn btn-sm', disabled: runningNow }, icon('copy', 13), t('worlds.cloneBtn'));
  cloneBtn.addEventListener('click', async () => {
    const pr = await showPromptDialog({
      title: t('worlds.cloneTitle', { name: inst.name }),
      label: t('worlds.cloneLabel'),
      initialValue: t('worlds.cloneDefaultName', { name: inst.name }),
      confirmText: t('worlds.cloneConfirm'),
    });
    if (!pr) return;
    try {
      const dest = await BrowseDirectory(t('worlds.cloneDirTitle'), sysInfo.defaultBaseDir);
      if (!dest) return;
      showToast(t('worlds.cloningToast'), 'info');
      const cloned = await CloneServer(inst.id, pr.value, dest, false);
      showToast(t('worlds.clonedToast', { name: cloned.name }), 'success');
      onCloned(cloned);
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    }
  });

  const exportPkgBtn = onExportPackage
    ? el(
        'button',
        { className: 'btn btn-primary btn-sm', disabled: runningNow },
        icon('package', 13),
        t('pkg.exportButtonShort'),
      )
    : null;
  if (exportPkgBtn && onExportPackage) {
    exportPkgBtn.addEventListener('click', onExportPackage);
  }

  const worldCard = el(
    'div',
    { className: 'card' },
    el(
      'div',
      { className: 'card-header' },
      el('div', { className: 'card-title' }, icon('globe', 14), t('worlds.title', { name: summary?.levelName || 'world' })),
      el('div', { className: 'input-row' }, exportPkgBtn, cloneBtn, resetNetherBtn, resetEndBtn),
    ),
    el(
      'div',
      { className: 'metrics-grid' },
      el('div', { className: 'metric-card' }, el('div', { className: 'metric-label' }, t('worlds.overworld')), el('div', { className: 'metric-value' }, `${(summary?.overworldMB || 0).toFixed(1)} MB`)),
      el('div', { className: 'metric-card' }, el('div', { className: 'metric-label' }, t('worlds.nether')), el('div', { className: 'metric-value' }, `${(summary?.netherMB || 0).toFixed(1)} MB`)),
      el('div', { className: 'metric-card' }, el('div', { className: 'metric-label' }, t('worlds.end')), el('div', { className: 'metric-value' }, `${(summary?.endMB || 0).toFixed(1)} MB`)),
      el('div', { className: 'metric-card' }, el('div', { className: 'metric-label' }, t('worlds.totalFolder')), el('div', { className: 'metric-value' }, `${(summary?.totalMB || 0).toFixed(1)} MB`)),
    ),
    iconPreviewWrap,
  );

  const backupsHost = el('div', { style: 'display:flex;flex-direction:column;gap:12px;' });
  await mountBackupsTab(backupsHost, inst, isRunning);

  let currentRelDir = '';
  let selectedFile = '';
  let selectedReadOnly = false;

  const pathBadge = el('span', { className: 'badge badge-neutral' }, '/');
  const upBtn = el('button', { className: 'btn btn-sm btn-ghost', disabled: true }, t('files.upBtn'));
  const quickLogsBtn = el('button', { className: 'btn btn-sm btn-ghost' }, 'latest.log');
  const quickCrashBtn = el('button', { className: 'btn btn-sm btn-ghost' }, 'crash-reports/');
  const fileListPane = el('div', { className: 'file-list-pane' });
  const editorHeader = el('span', { className: 'field-label' }, t('files.selectHint'));
  const saveFileBtn = el('button', { className: 'btn btn-primary btn-sm', disabled: true }, icon('save', 13), t('files.saveBtn')) as HTMLButtonElement;
  const editorArea = el('textarea', { className: 'code-editor', disabled: true, placeholder: t('files.editorPlaceholder') }) as HTMLTextAreaElement;

  const loadDir = async (rel: string) => {
    currentRelDir = rel;
    pathBadge.textContent = rel ? `/${rel}` : '/';
    upBtn.disabled = !rel;
    clearChildren(fileListPane);
    try {
      const entries = (await ListServerFiles(inst.id, rel)) || [];
      if (entries.length === 0) {
        fileListPane.appendChild(el('div', { className: 'empty-box' }, t('files.emptyDir')));
        return;
      }
      for (const entry of entries) {
        const row = el(
          'div',
          { className: `file-row${entry.relPath === selectedFile ? ' active' : ''}` },
          el('span', { style: 'display:flex;align-items:center;gap:7px;min-width:0;overflow:hidden;text-overflow:ellipsis;' }, icon(entry.isDir ? 'folder' : 'file', 14), entry.name),
          el('span', { className: 'list-sub' }, entry.isDir ? 'DIR' : entry.sizeDisplay),
        );
        row.addEventListener('click', () => {
          if (entry.isDir) {
            loadDir(entry.relPath);
          } else if (entry.editable) {
            openFile(entry.relPath);
          } else {
            showToast(t('files.binaryWarn'), 'warn');
          }
        });
        fileListPane.appendChild(row);
      }
    } catch (err) {
      fileListPane.appendChild(el('div', { className: 'empty-box' }, errorMessage(err)));
    }
  };

  const openFile = async (rel: string) => {
    try {
      const content = await ReadServerFile(inst.id, rel);
      selectedFile = rel;
      selectedReadOnly = rel.toLowerCase().endsWith('.log');
      editorHeader.textContent = `${rel}${selectedReadOnly ? t('files.readOnlySuffix') : ''}`;
      editorArea.value = content;
      editorArea.disabled = false;
      editorArea.readOnly = selectedReadOnly;
      saveFileBtn.disabled = selectedReadOnly;
      await loadDir(currentRelDir);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  };

  upBtn.addEventListener('click', () => {
    const parts = currentRelDir.split('/').filter(Boolean);
    parts.pop();
    loadDir(parts.join('/'));
  });

  quickLogsBtn.addEventListener('click', () => openFile('logs/latest.log'));
  quickCrashBtn.addEventListener('click', () => loadDir('crash-reports'));

  saveFileBtn.addEventListener('click', async () => {
    if (!selectedFile || selectedReadOnly) return;
    saveFileBtn.disabled = true;
    try {
      await WriteServerFile(inst.id, selectedFile, editorArea.value);
      showToast(t('files.savedToast', { file: selectedFile }), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      saveFileBtn.disabled = false;
    }
  });

  const filesCard = el(
    'div',
    { className: 'card' },
    el(
      'div',
      { className: 'card-header' },
      el('div', { className: 'card-title' }, icon('file', 14), t('files.title'), pathBadge),
      el('div', { className: 'input-row' }, upBtn, quickLogsBtn, quickCrashBtn),
    ),
    el(
      'div',
      { className: 'file-explorer-split' },
      fileListPane,
      el(
        'div',
        { className: 'file-editor-pane' },
        el('div', { className: 'card-header' }, editorHeader, saveFileBtn),
        editorArea,
      ),
    ),
  );

  const datapacksHost = el('div', { id: 'world-datapacks-section', style: 'display:contents;' });

  container.append(worldCard, datapacksHost, backupsHost, filesCard);
  await Promise.all([
    mountDataPacksSection(datapacksHost, inst, summary?.levelName || 'world', isRunning),
    loadDir(''),
  ]);
}
