import {
  ApplyServerCustomIcon,
  ApplyServerUpdate,
  ApplyServerWorldIcon,
  CheckJavaForVersion,
  CheckServerUpdate,
  ClearServerBanner,
  ClearServerCustomIcon,
  ClearServerWorldIcon,
  DetectJavaInstallations,
  GetProperties,
  GetWorldSummary,
  InstallPortableJava,
  SavePropertiesAndRestart,
  UpdateServerConfig,
  UploadServerBanner,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, formatMemoryMB } from '../utils/dom';
import { createServerEmblem, createServerVisual, defaultIconForType, icon, SERVER_ICONS } from '../utils/icons';
import { formatJavaCheckMessage } from '../utils/localize';
import { resolveWallpaperUrl, WALLPAPER_PRESETS } from '../utils/theme';
import { createColorPicker } from './colorPicker';
import { openIconConverterFlow } from './iconConverterModal';
import { createMotdEditor } from './motdEditor';
import { showConfirmDialog, showToast } from './toast';

export async function mountConfigTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  mediaMap: Record<string, string>,
  sysInfo: model.SystemInfo,
  javaList: model.JavaInstallation[],
  isRunning: () => boolean,
  onUpdated: (updated: model.ServerInstance) => void,
  onMediaChanged: (nextMedia: Record<string, string>) => void,
  onDelete: (id: string, deleteFiles: boolean) => Promise<void>,
  onJavaInstalled?: (list: model.JavaInstallation[]) => void,
  onExportPackage?: () => void,
  appSettings?: model.AppSettings,
  onSettingsUpdated?: (updated: model.AppSettings) => void,
): Promise<void> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('config.loading')));

  let props: Record<string, string> = {};
  let propsLoaded = false;
  let propsLoadErr = '';
  let javaCheck: model.JavaCheckResult | null = null;
  let worldIconDataUrl = '';
  try {
    const [p, jc, ws] = await Promise.all([
      GetProperties(inst.id)
        .then((loaded) => {
          propsLoaded = true;
          return loaded || {};
        })
        .catch((err) => {
          propsLoadErr = errorMessage(err);
          showToast(propsLoadErr, 'error');
          return {} as Record<string, string>;
        }),
      CheckJavaForVersion(inst.mcVersion || '1.21', inst.javaPath || '').catch(() => null),
      GetWorldSummary(inst.id).catch(() => null),
    ]);
    props = p;
    javaCheck = jc;
    worldIconDataUrl = ws?.iconDataUrl || '';
  } catch (err) {
    showToast(errorMessage(err), 'error');
  }

  clearChildren(container);

  const nameInput = el('input', { type: 'text', className: 'input', value: inst.name }) as HTMLInputElement;
  let selectedIcon = inst.icon || defaultIconForType(inst.type);
  let customIconFile = inst.customIcon || '';
  let customBannerFile = inst.customBanner || '';
  let accentColor = inst.accentColor || '';
  let tags: string[] = [...(inst.tags || [])];

  // Custom Icon Upload + Built-in Emblems
  const customIconPreview = el('div', { style: 'flex-shrink:0;' });
  const renderIconPreview = () => {
    clearChildren(customIconPreview);
    customIconPreview.appendChild(createServerVisual(customIconFile, selectedIcon, inst.type, mediaMap, 44));
  };
  renderIconPreview();

  const uploadIconBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('upload', 13), t('config.uploadCustomIcon'));
  const clearIconBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm', disabled: !customIconFile }, icon('trash', 13), t('common.remove')) as HTMLButtonElement;

  uploadIconBtn.addEventListener('click', () => {
    void openIconConverterFlow({
      mode: 'craftdeck',
      onConfirm: async (sel) => {
        const res = await ApplyServerCustomIcon(inst.id, sel.srcPath, sel.fitMode, sel.pixelArt, sel.rotateDeg, sel.flipH, sel.flipV);
        if (!res?.fileName) return;
        customIconFile = res.fileName;
        mediaMap[res.fileName] = res.dataUrl;
        onMediaChanged({ ...mediaMap });
        clearIconBtn.disabled = false;
        iconBtns.forEach((btn) => btn.classList.remove('active'));
        renderIconPreview();
        onUpdated(new model.ServerInstance({ ...inst, customIcon: customIconFile }));
        showToast(t('config.customIconSaved'), 'success');
      },
    });
  });

  // Separate Minecraft server-icon.png (exact 64x64) controls
  const worldIconPreview = el('div', { className: 'icon-conv-checker mc-world-icon-box' });
  const uploadWorldIconBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('upload', 13), t('iconConv.uploadWorldIconBtn'));
  const clearWorldIconBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm', disabled: !worldIconDataUrl }, icon('trash', 13), t('common.remove')) as HTMLButtonElement;

  const renderWorldIconPreview = () => {
    clearChildren(worldIconPreview);
    if (worldIconDataUrl) {
      worldIconPreview.appendChild(el('img', { src: worldIconDataUrl, alt: 'server-icon.png', className: 'icon-conv-img-64' }));
    } else {
      worldIconPreview.appendChild(icon('image', 22));
    }
    clearWorldIconBtn.disabled = !worldIconDataUrl;
  };
  renderWorldIconPreview();

  uploadWorldIconBtn.addEventListener('click', () => {
    void openIconConverterFlow({
      mode: 'minecraft',
      onConfirm: async (sel) => {
        const nextUrl = await ApplyServerWorldIcon(inst.id, sel.srcPath, sel.fitMode, sel.pixelArt, sel.rotateDeg, sel.flipH, sel.flipV);
        worldIconDataUrl = nextUrl || '';
        renderWorldIconPreview();
        showToast(t('iconConv.worldIconSaved'), 'success');
        if (isRunning()) {
          showToast(t('iconConv.restartHintToast'), 'info', 5500);
        }
      },
    });
  });

  clearWorldIconBtn.addEventListener('click', async () => {
    try {
      await ClearServerWorldIcon(inst.id);
      worldIconDataUrl = '';
      renderWorldIconPreview();
      showToast(t('iconConv.worldIconCleared'), 'info');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  clearIconBtn.addEventListener('click', async () => {
    try {
      const old = customIconFile;
      const updated = await ClearServerCustomIcon(inst.id);
      if (old) delete mediaMap[old];
      customIconFile = '';
      clearIconBtn.disabled = true;
      onMediaChanged({ ...mediaMap });
      renderIconPreview();
      onUpdated(updated);
      showToast(t('config.customIconCleared'), 'info');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  const iconGrid = el('div', { className: 'icon-picker-grid' });
  const iconBtns = new Map<string, HTMLButtonElement>();
  for (const ic of SERVER_ICONS) {
    const b = el(
      'button',
      { type: 'button', className: `icon-choice${!customIconFile && ic.key === selectedIcon ? ' active' : ''}` },
      createServerEmblem(ic.key, inst.type, 34),
      el('span', {}, t(`icons.${ic.key}`)),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      selectedIcon = ic.key;
      customIconFile = '';
      clearIconBtn.disabled = true;
      iconBtns.forEach((btn, k) => btn.classList.toggle('active', k === ic.key));
      renderIconPreview();
    });
    iconBtns.set(ic.key, b);
    iconGrid.appendChild(b);
  }

  // Custom Banner Gallery (10 Nano Banana presets + custom upload) + Per-server Accent Color
  const bannerThumb = el('div', { className: 'wallpaper-thumb', style: 'width:150px;height:56px;' });
  const bannerTileBtns = new Map<string, HTMLButtonElement>();
  const syncBannerUI = () => {
    clearChildren(bannerThumb);
    const url = resolveWallpaperUrl(customBannerFile, mediaMap);
    if (url) {
      bannerThumb.style.backgroundImage = `url("${url}")`;
    } else {
      bannerThumb.style.backgroundImage = '';
      bannerThumb.appendChild(icon('image', 20));
    }
    bannerTileBtns.forEach((btn, k) => btn.classList.toggle('active', k === (customBannerFile || '')));
    clearBannerBtn.disabled = !customBannerFile;
  };

  const uploadBannerBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('upload', 13), t('config.uploadBannerBtn'));
  const clearBannerBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm', disabled: !customBannerFile }, icon('trash', 13), t('common.remove')) as HTMLButtonElement;

  const bannerGallery = el('div', { className: 'wp-gallery wp-gallery-compact' });
  const noneBannerTile = el(
    'button',
    { type: 'button', className: `wp-tile${!customBannerFile ? ' active' : ''}` },
    el('div', { className: 'wp-tile-img' }, icon('image', 16)),
    el('span', { className: 'wp-tile-label' }, t('common.none')),
  ) as HTMLButtonElement;
  noneBannerTile.addEventListener('click', () => {
    customBannerFile = '';
    syncBannerUI();
  });
  bannerTileBtns.set('', noneBannerTile);
  bannerGallery.appendChild(noneBannerTile);

  for (const wp of WALLPAPER_PRESETS) {
    const tile = el(
      'button',
      { type: 'button', className: `wp-tile${customBannerFile === wp.key ? ' active' : ''}` },
      el('div', { className: 'wp-tile-img', style: `background-image:url("${wp.url}");` }),
      el('span', { className: 'wp-tile-label' }, t(wp.labelKey)),
    ) as HTMLButtonElement;
    tile.addEventListener('click', () => {
      customBannerFile = wp.key;
      syncBannerUI();
    });
    bannerTileBtns.set(wp.key, tile);
    bannerGallery.appendChild(tile);
  }

  syncBannerUI();

  uploadBannerBtn.addEventListener('click', async () => {
    try {
      const res = await UploadServerBanner(inst.id);
      if (!res?.fileName) return;
      customBannerFile = res.fileName;
      mediaMap[res.fileName] = res.dataUrl;
      onMediaChanged({ ...mediaMap });
      syncBannerUI();
      onUpdated(new model.ServerInstance({ ...inst, customBanner: customBannerFile }));
      showToast(t('config.bannerSaved'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  clearBannerBtn.addEventListener('click', async () => {
    try {
      const old = customBannerFile;
      const updated = await ClearServerBanner(inst.id);
      if (old && !old.startsWith('preset:')) delete mediaMap[old];
      customBannerFile = '';
      onMediaChanged({ ...mediaMap });
      syncBannerUI();
      onUpdated(updated);
      showToast(t('config.bannerCleared'), 'info');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  });

  const clearAccentBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, t('settings.accentReset'));
  clearAccentBtn.style.display = accentColor ? 'inline-flex' : 'none';

  const accentPicker = createColorPicker({
    value: accentColor,
    fallbackHex: '#22c55e',
    autoLabel: t('settings.accentAuto'),
    onChange: (hex) => {
      accentColor = hex;
      clearAccentBtn.style.display = 'inline-flex';
    },
  });
  clearAccentBtn.addEventListener('click', () => {
    accentColor = '';
    accentPicker.setValue('');
    clearAccentBtn.style.display = 'none';
  });

  // Custom Tags Manager
  const tagChipsWrap = el('div', { className: 'tag-chip-list' });
  const renderTags = () => {
    clearChildren(tagChipsWrap);
    if (tags.length === 0) {
      tagChipsWrap.appendChild(el('span', { className: 'field-hint' }, t('config.tagsEmptyHint')));
      return;
    }
    for (const tg of tags) {
      const rm = el('button', { type: 'button', className: 'tag-chip-remove', title: t('common.remove') }, '×');
      rm.addEventListener('click', () => {
        tags = tags.filter((x) => x !== tg);
        renderTags();
      });
      tagChipsWrap.appendChild(el('span', { className: 'tag-chip' }, icon('tag', 11), tg, rm));
    }
  };
  renderTags();

  const tagInput = el('input', {
    type: 'text',
    className: 'input',
    maxlength: '24',
    placeholder: t('config.tagsPlaceholder'),
  }) as HTMLInputElement;
  const addTag = () => {
    const val = tagInput.value.trim();
    if (!val || tags.length >= 8) return;
    if (!tags.some((x) => x.toLowerCase() === val.toLowerCase())) {
      tags.push(val);
      renderTags();
    }
    tagInput.value = '';
  };
  const addTagBtn = el('button', { type: 'button', className: 'btn btn-sm' }, icon('plus', 13), t('common.add'));
  addTagBtn.addEventListener('click', addTag);
  tagInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      addTag();
    }
  });

  const maxRam = Math.max(2048, sysInfo.recommendedMaxMB || 8192);
  let selectedMem = inst.memoryMB || 2048;
  const ramBadge = el('span', { className: 'badge badge-ok' }, formatMemoryMB(selectedMem));
  const ramSlider = el('input', {
    type: 'range',
    className: 'range-input',
    min: '1024',
    max: String(maxRam),
    step: '512',
    value: String(selectedMem),
  }) as HTMLInputElement;
  ramSlider.addEventListener('input', () => {
    selectedMem = Number(ramSlider.value);
    ramBadge.textContent = formatMemoryMB(selectedMem);
  });

  const ramPresets = el('div', { className: 'ram-presets' });
  const presetsMeta = [
    { gb: 2, note: t('config.ramLight') },
    { gb: 4, note: t('config.ramRec') },
    { gb: 6, note: t('config.ramMods') },
    { gb: 8, note: t('config.ramModpack') },
    { gb: 12, note: t('config.ramHeavy') },
  ];
  for (const p of presetsMeta) {
    const mb = p.gb * 1024;
    if (mb > maxRam) continue;
    const btn = el('button', { type: 'button', className: 'btn btn-sm btn-ghost' }, `${p.gb} GB · ${p.note}`);
    btn.addEventListener('click', () => {
      selectedMem = mb;
      ramSlider.value = String(mb);
      ramBadge.textContent = formatMemoryMB(mb);
    });
    ramPresets.appendChild(btn);
  }

  let selectedPreset = inst.jvmPreset || 'default';
  const presetGrid = el('div', { className: 'grid-4' });
  const jvmChoices = [
    { id: 'default', label: t('config.jvmDefault'), sub: t('config.jvmDefaultSub') },
    { id: 'aikar', label: t('config.jvmAikar'), sub: t('config.jvmAikarSub') },
    { id: 'custom', label: t('config.jvmCustom'), sub: t('config.jvmCustomSub') },
  ];
  const presetBtns = new Map<string, HTMLButtonElement>();
  const customArgsInput = el('input', {
    type: 'text',
    className: 'input',
    value: inst.customArgs || `-Xmx${selectedMem}M`,
    placeholder: '-Xms2G -Xmx4G -XX:+UseG1GC',
  }) as HTMLInputElement;
  const customArgsField = el(
    'div',
    { className: 'field' },
    el('label', { className: 'field-label' }, t('config.customArgsLabel')),
    customArgsInput,
  );
  customArgsField.style.display = selectedPreset === 'custom' ? 'flex' : 'none';

  for (const jc of jvmChoices) {
    const b = el(
      'button',
      { type: 'button', className: `choice-card${jc.id === selectedPreset ? ' active' : ''}` },
      el('span', {}, jc.label),
      el('span', { className: 'choice-sub' }, jc.sub),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      selectedPreset = jc.id;
      presetBtns.forEach((btn, k) => btn.classList.toggle('active', k === jc.id));
      customArgsField.style.display = jc.id === 'custom' ? 'flex' : 'none';
    });
    presetBtns.set(jc.id, b);
    presetGrid.appendChild(b);
  }

  const javaSelect = el('select', { className: 'select' }) as HTMLSelectElement;
  javaSelect.appendChild(el('option', { value: '', selected: !inst.javaPath }, t('config.javaAuto')));
  for (const j of javaList) {
    javaSelect.appendChild(
      el('option', { value: j.path, selected: inst.javaPath === j.path }, `Java ${j.majorVersion} (${j.version}) — ${j.vendor}`),
    );
  }

  const javaBannerWrap = el('div');
  const renderJavaBanner = (jc: model.JavaCheckResult | null) => {
    clearChildren(javaBannerWrap);
    if (!jc) return;
    const cls = jc.compatible ? 'alert-ok' : jc.selectedPath ? 'alert-warn' : 'alert-err';
    let fixBtn: HTMLElement | null = null;
    if (!jc.compatible) {
      const target = jc.recJava >= 25 ? 25 : jc.recJava >= 21 ? 21 : jc.recJava >= 17 ? 17 : 8;
      const btn = el('button', { type: 'button', className: 'btn btn-primary btn-sm' }, icon('download', 13), t('config.installJavaBtn', { major: target })) as HTMLButtonElement;
      btn.addEventListener('click', async () => {
        btn.disabled = true;
        btn.textContent = t('config.downloadingJava', { major: target });
        try {
          const installed = await InstallPortableJava(target);
          const refreshed = await DetectJavaInstallations();
          if (onJavaInstalled) onJavaInstalled(refreshed);
          clearChildren(javaSelect);
          javaSelect.appendChild(el('option', { value: '' }, t('config.javaAuto')));
          for (const j of refreshed) {
            javaSelect.appendChild(
              el('option', { value: j.path, selected: j.path === installed.path }, `Java ${j.majorVersion} (${j.version}) — ${j.vendor}`),
            );
          }
          javaSelect.value = installed.path;
          const updated = await UpdateServerConfig(
            new model.ServerInstance({
              ...inst,
              javaPath: installed.path,
            }),
          );
          onUpdated(updated);
          const recheck = await CheckJavaForVersion(inst.mcVersion || '1.21', installed.path);
          renderJavaBanner(recheck);
          showToast(t('config.javaReadyToast', { major: target }), 'success');
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          btn.disabled = false;
          btn.textContent = t('config.installJavaBtn', { major: target });
        }
      });
      fixBtn = btn;
    }
    javaBannerWrap.appendChild(el('div', { className: `alert ${cls}` }, el('span', {}, formatJavaCheckMessage(jc)), fixBtn));
  };
  renderJavaBanner(javaCheck);

  javaSelect.addEventListener('change', async () => {
    const res = await CheckJavaForVersion(inst.mcVersion || '1.21', javaSelect.value);
    renderJavaBanner(res);
  });

  const persistServerProfile = async (btn: HTMLButtonElement) => {
    btn.disabled = true;
    try {
      const updated = await UpdateServerConfig(
        new model.ServerInstance({
          ...inst,
          name: nameInput.value.trim() || inst.name,
          icon: selectedIcon,
          customIcon: customIconFile,
          customBanner: customBannerFile,
          accentColor,
          tags,
          memoryMB: selectedMem,
          jvmPreset: selectedPreset,
          customArgs: customArgsInput.value.trim(),
          javaPath: javaSelect.value,
        }),
      );
      showToast(t('config.profileSavedToast'), 'success');
      onUpdated(updated);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      btn.disabled = false;
    }
  };

  const saveEngineBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('config.saveProfileBtn')) as HTMLButtonElement;
  saveEngineBtn.addEventListener('click', () => persistServerProfile(saveEngineBtn));

  const saveIdentityBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('config.saveAppearanceBtn')) as HTMLButtonElement;
  saveIdentityBtn.addEventListener('click', () => persistServerProfile(saveIdentityBtn));

  const saveStyleTagsBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('config.saveAppearanceBtn')) as HTMLButtonElement;
  saveStyleTagsBtn.addEventListener('click', () => persistServerProfile(saveStyleTagsBtn));

  const engineCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('cpu', 14), t('config.engineCardTitle')), saveEngineBtn),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.nameLabel')), nameInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.javaLabel')), javaSelect),
    ),
    javaBannerWrap,
    el(
      'div',
      { className: 'field' },
      el('div', { className: 'card-header' }, el('label', { className: 'field-label' }, t('config.ramLabel')), ramBadge),
      ramSlider,
      ramPresets,
    ),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.jvmLabel')), presetGrid),
    customArgsField,
  );

  const identityCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('image', 14), t('config.identityCardTitle')), saveIdentityBtn),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('config.iconLabel')),
      el('div', { className: 'input-row', style: 'margin-bottom:6px;' }, customIconPreview, uploadIconBtn, clearIconBtn),
      iconGrid,
    ),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('iconConv.worldIconTitle')),
      el('div', { className: 'input-row' }, worldIconPreview, el('div', { className: 'field', style: 'gap:6px;' }, el('span', { className: 'field-hint' }, t('iconConv.worldIconDesc')), el('div', { className: 'input-row' }, uploadWorldIconBtn, clearWorldIconBtn))),
    ),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('config.bannerLabel')),
      bannerGallery,
      el('div', { className: 'input-row', style: 'margin-top:6px;' }, bannerThumb, uploadBannerBtn, clearBannerBtn),
    ),
  );

  const styleTagsCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('palette', 14), t('config.styleTagsCardTitle')), saveStyleTagsBtn),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('config.accentLabel')),
      el('div', { className: 'accent-picker-row' }, accentPicker.element, clearAccentBtn),
      el('span', { className: 'field-hint' }, t('config.accentHint')),
    ),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label' }, t('config.tagsLabel')),
      el('div', { className: 'input-row' }, tagInput, addTagBtn),
      tagChipsWrap,
    ),
  );

  // ── 2. Server 1-Click Updater Card ─────────────────────
  const updateResultWrap = el('div');
  const checkSrvUpdBtn = el('button', { className: 'btn btn-sm' }, icon('refresh', 13), t('config.checkUpdateBtn')) as HTMLButtonElement;
  checkSrvUpdBtn.addEventListener('click', async () => {
    checkSrvUpdBtn.disabled = true;
    checkSrvUpdBtn.textContent = t('config.checkingUpdate');
    clearChildren(updateResultWrap);
    try {
      const info = await CheckServerUpdate(inst.id);
      if (info.hasUpdate) {
        const applyBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('download', 13), t('config.applyUpdateBtn', { version: info.latestVersion, build: info.latestBuild })) as HTMLButtonElement;
        applyBtn.addEventListener('click', async () => {
          const isMcVersionChange = Boolean(
            inst.mcVersion && info.latestVersion && info.latestVersion !== inst.mcVersion,
          );
          const ok = await showConfirmDialog({
            title: t('config.updateConfirmTitle', { name: inst.name }),
            message: isMcVersionChange
              ? t('config.updateConfirmMajorMsg', {
                  fromVersion: inst.mcVersion,
                  version: info.latestVersion,
                  build: info.latestBuild,
                })
              : t('config.updateConfirmMsg', { version: info.latestVersion, build: info.latestBuild }),
            confirmText: t('config.updateConfirmBtn'),
            danger: isMcVersionChange,
          });
          if (!ok.confirmed) return;
          applyBtn.disabled = true;
          applyBtn.textContent = t('config.updating');
          try {
            const updated = await ApplyServerUpdate(inst.id, info.latestVersion, info.latestBuild);
            showToast(t('config.updatedToast', { version: updated.mcVersion, build: updated.build }), 'success', 5000);
            onUpdated(updated);
          } catch (err) {
            showToast(errorMessage(err), 'error', 5000);
            applyBtn.disabled = false;
            applyBtn.textContent = t('config.applyUpdateBtn', { version: info.latestVersion, build: info.latestBuild });
          }
        });
        updateResultWrap.appendChild(el('div', { className: 'alert alert-warn' }, el('span', {}, info.message), applyBtn));
      } else {
        updateResultWrap.appendChild(el('div', { className: 'alert alert-ok' }, el('span', {}, info.message)));
      }
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      checkSrvUpdBtn.disabled = false;
      checkSrvUpdBtn.textContent = t('config.checkUpdateBtn');
    }
  });

  const updaterCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('download', 14), t('config.updaterCardTitle')), checkSrvUpdBtn),
    el('p', { className: 'field-hint' }, t('config.currentVersionHint', { type: inst.type, version: inst.mcVersion || '—', build: inst.build ? ` (build ${inst.build})` : '' })),
    updateResultWrap,
  );

  // ── 3. Friendly Visual World Properties Card + Visual MOTD Builder ───
  const gamemodes = [
    { id: 'survival', label: t('config.gmSurvival'), sub: t('config.gmSurvivalSub') },
    { id: 'creative', label: t('config.gmCreative'), sub: t('config.gmCreativeSub') },
    { id: 'adventure', label: t('config.gmAdventure'), sub: t('config.gmAdventureSub') },
    { id: 'spectator', label: t('config.gmSpectator'), sub: t('config.gmSpectatorSub') },
  ];

  const difficulties = [
    { id: 'peaceful', label: t('config.diffPeaceful'), sub: t('config.diffPeacefulSub') },
    { id: 'easy', label: t('config.diffEasy'), sub: t('config.diffEasySub') },
    { id: 'normal', label: t('config.diffNormal'), sub: t('config.diffNormalSub') },
    { id: 'hard', label: t('config.diffHard'), sub: t('config.diffHardSub') },
  ];

  const boolToggles = [
    { key: 'online-mode', defaultOn: true, title: t('config.toggleOnlineTitle'), desc: t('config.toggleOnlineDesc') },
    { key: 'pvp', defaultOn: true, title: t('config.togglePvpTitle'), desc: t('config.togglePvpDesc') },
    { key: 'white-list', defaultOn: false, title: t('config.toggleWhitelistTitle'), desc: t('config.toggleWhitelistDesc') },
    { key: 'allow-nether', defaultOn: true, title: t('config.toggleNetherTitle'), desc: t('config.toggleNetherDesc') },
    { key: 'allow-flight', defaultOn: false, title: t('config.toggleFlightTitle'), desc: t('config.toggleFlightDesc') },
    { key: 'enable-command-block', defaultOn: false, title: t('config.toggleCmdBlockTitle'), desc: t('config.toggleCmdBlockDesc') },
    { key: 'hardcore', defaultOn: false, title: t('config.toggleHardcoreTitle'), desc: t('config.toggleHardcoreDesc') },
  ];

  let selectedGamemode = props['gamemode'] || 'survival';
  let selectedDifficulty = props['difficulty'] || 'normal';

  const gmGrid = el('div', { className: 'grid-4' });
  const gmBtns = new Map<string, HTMLButtonElement>();
  for (const gm of gamemodes) {
    const b = el(
      'button',
      { type: 'button', className: `choice-card${gm.id === selectedGamemode ? ' active' : ''}` },
      el('span', {}, gm.label),
      el('span', { className: 'choice-sub' }, gm.sub),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      selectedGamemode = gm.id;
      gmBtns.forEach((btn, k) => btn.classList.toggle('active', k === gm.id));
    });
    gmBtns.set(gm.id, b);
    gmGrid.appendChild(b);
  }

  const diffGrid = el('div', { className: 'grid-4' });
  const diffBtns = new Map<string, HTMLButtonElement>();
  for (const df of difficulties) {
    const b = el(
      'button',
      { type: 'button', className: `choice-card${df.id === selectedDifficulty ? ' active' : ''}` },
      el('span', {}, df.label),
      el('span', { className: 'choice-sub' }, df.sub),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      selectedDifficulty = df.id;
      diffBtns.forEach((btn, k) => btn.classList.toggle('active', k === df.id));
    });
    diffBtns.set(df.id, b);
    diffGrid.appendChild(b);
  }

  const motdIconEl = worldIconDataUrl
    ? el('img', { src: worldIconDataUrl, alt: '' })
    : createServerVisual(customIconFile, selectedIcon, inst.type, mediaMap, 56);
  const motdEditor = createMotdEditor(props['motd'] || '', inst.name, props['max-players'] || '20', motdIconEl, {
    appSettings,
    onSettingsUpdated,
  });

  const serverIpInput = el('input', {
    type: 'text',
    className: 'input',
    value: props['server-ip'] || '',
    placeholder: t('config.serverIpPlaceholder'),
  }) as HTMLInputElement;
  const portInput = el('input', { type: 'number', className: 'input', value: props['server-port'] || '25565' }) as HTMLInputElement;
  const maxPlayersInput = el('input', { type: 'number', className: 'input', value: props['max-players'] || '20' }) as HTMLInputElement;
  const viewDistInput = el('input', { type: 'number', className: 'input', value: props['view-distance'] || '10' }) as HTMLInputElement;
  const simDistInput = el('input', { type: 'number', className: 'input', value: props['simulation-distance'] || '10' }) as HTMLInputElement;
  const seedInput = el('input', { type: 'text', className: 'input', value: props['level-seed'] || '', placeholder: t('config.seedPlaceholder') }) as HTMLInputElement;
  const spawnProtInput = el('input', { type: 'number', className: 'input', value: props['spawn-protection'] || '16' }) as HTMLInputElement;
  const rpInput = el('input', { type: 'text', className: 'input', value: props['resource-pack'] || '', placeholder: 'https://...' }) as HTMLInputElement;

  const accessToggleKeys = new Set(['online-mode', 'white-list']);
  const toggleInputs = new Map<string, HTMLInputElement>();
  const gameplayToggleGrid = el('div', { className: 'toggle-grid' });
  const accessToggleGrid = el('div', { className: 'toggle-grid' });
  for (const tg of boolToggles) {
    const rawVal = props[tg.key];
    const isChecked = rawVal !== undefined ? rawVal.toLowerCase() === 'true' : tg.defaultOn;
    const chk = el('input', {
      type: 'checkbox',
      checked: isChecked,
    }) as HTMLInputElement;
    toggleInputs.set(tg.key, chk);
    const row = el(
      'label',
      { className: 'toggle-row' },
      el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, tg.title), el('span', { className: 'toggle-desc' }, tg.desc)),
      el('span', { className: 'switch' }, chk, el('span', { className: 'switch-track' })),
    );
    if (accessToggleKeys.has(tg.key)) {
      accessToggleGrid.appendChild(row);
    } else {
      gameplayToggleGrid.appendChild(row);
    }
  }

  const collectPropUpdates = (): Record<string, string> => {
    const updates: Record<string, string> = {
      gamemode: selectedGamemode,
      difficulty: selectedDifficulty,
      motd: motdEditor.getPropertyValue(),
      'server-ip': serverIpInput.value.trim(),
      'server-port': portInput.value || '25565',
      'max-players': maxPlayersInput.value || '20',
      'view-distance': viewDistInput.value || '10',
      'simulation-distance': simDistInput.value || '10',
      'level-seed': seedInput.value,
      'spawn-protection': spawnProtInput.value || '16',
      'resource-pack': rpInput.value,
    };
    for (const [k, chk] of toggleInputs.entries()) {
      updates[k] = chk.checked ? 'true' : 'false';
    }
    return updates;
  };

  const runSaveProps = async (restartIfRunning: boolean, triggerBtn: HTMLButtonElement) => {
    if (!propsLoaded) {
      showToast(propsLoadErr || t('config.propsLoadError'), 'error');
      return;
    }
    const prevText = triggerBtn.textContent || '';
    triggerBtn.disabled = true;
    if (restartIfRunning) {
      triggerBtn.textContent = t('config.savingAndRestarting');
    }
    try {
      const updates = collectPropUpdates();
      await SavePropertiesAndRestart(inst.id, updates, restartIfRunning);
      const newPort = Number(updates['server-port']);
      if (newPort > 0 && newPort <= 65535 && newPort !== inst.port) {
        onUpdated(new model.ServerInstance({ ...inst, port: newPort }));
      }
      showToast(restartIfRunning ? t('config.worldSavedRestartedToast') : t('config.worldSavedToast'), 'success', 4000);
    } catch (err) {
      showToast(errorMessage(err), 'error', 5500);
    } finally {
      triggerBtn.disabled = false;
      if (restartIfRunning) {
        triggerBtn.textContent = prevText;
      }
    }
  };

  const serverOnlineNow = isRunning();
  const makeSavePropsBtn = () => {
    const b = el('button', { className: 'btn btn-primary btn-sm', disabled: !propsLoaded }, icon('save', 14), t('config.saveWorldBtn')) as HTMLButtonElement;
    b.addEventListener('click', () => runSaveProps(false, b));
    return b;
  };

  let runningPropsBanner: HTMLElement | null = null;
  if (!propsLoaded) {
    runningPropsBanner = el(
      'div',
      { className: 'alert alert-err' },
      el('span', {}, propsLoadErr ? `${t('config.propsLoadError')} (${propsLoadErr})` : t('config.propsLoadError')),
    );
  } else if (serverOnlineNow) {
    const saveRestartBtn = el(
      'button',
      { type: 'button', className: 'btn btn-primary btn-sm', disabled: !propsLoaded },
      icon('restart', 13),
      t('config.saveAndRestartBtn'),
    ) as HTMLButtonElement;
    saveRestartBtn.addEventListener('click', () => runSaveProps(true, saveRestartBtn));
    runningPropsBanner = el(
      'div',
      { className: 'alert alert-warn' },
      el('span', {}, t('config.propsRunningWarn')),
      saveRestartBtn,
    );
  }

  const motdCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('sparkles', 14), t('config.motdCardTitle')), makeSavePropsBtn()),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.motdLabel')), motdEditor.element),
  );

  const gameplayCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('sliders', 14), t('config.gameplayCardTitle')), makeSavePropsBtn()),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.gamemodeLabel')), gmGrid),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.difficultyLabel')), diffGrid),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.seedLabel')), seedInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.spawnProtLabel')), spawnProtInput),
    ),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.quickOptionsLabel')), gameplayToggleGrid),
  );

  const networkPerfCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('globe', 14), t('config.networkPerfCardTitle')), makeSavePropsBtn()),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.maxPlayersLabel')), maxPlayersInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.portLabel')), portInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.viewDistLabel')), viewDistInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.simDistLabel')), simDistInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.serverIpLabel')), serverIpInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.resourcePackLabel')), rpInput),
    ),
    accessToggleGrid,
    el('div', { style: 'display:flex;justify-content:flex-end;padding-top:4px;' }, makeSavePropsBtn()),
  );

  // ── 4. Danger Zone ─────────────────────────────────────
  const deleteBtn = el('button', { className: 'btn btn-danger-outline btn-sm', disabled: isRunning() }, icon('trash', 14), t('config.deleteServerBtn'));
  deleteBtn.addEventListener('click', async () => {
    const res = await showConfirmDialog({
      title: t('config.deleteServerTitle', { name: inst.name }),
      message: t('config.deleteServerMsg'),
      confirmText: t('common.delete'),
      danger: true,
      checkboxLabel: t('config.deleteFolderCheckbox', { dir: inst.dir }),
    });
    if (res.confirmed) {
      await onDelete(inst.id, res.checked);
    }
  });

  const migrateCard = onExportPackage
    ? el(
        'div',
        { className: 'card' },
        el(
          'div',
          { className: 'card-header' },
          el('div', { className: 'card-title' }, icon('package', 14), t('pkg.migrateCardTitle')),
          (() => {
            const btn = el(
              'button',
              { type: 'button', className: 'btn btn-primary btn-sm', disabled: isRunning() },
              icon('cloud', 14),
              t('pkg.exportButtonShort'),
            );
            btn.addEventListener('click', onExportPackage);
            return btn;
          })(),
        ),
        el('p', { className: 'field-hint' }, t('pkg.migrateCardDesc')),
      )
    : null;

  const launchTarget = inst.launchMode === 'args_file' ? inst.argsFile : inst.jarFile;
  const dangerCard = el(
    'div',
    { className: 'card config-danger-card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('shield', 14), t('config.dangerTitle')), deleteBtn),
    el(
      'div',
      { className: 'config-meta-strip' },
      el('div', { className: 'config-meta-item' }, el('span', { className: 'config-meta-key' }, t('config.techDirLabel')), el('code', { className: 'config-meta-val' }, inst.dir)),
      el('div', { className: 'config-meta-item' }, el('span', { className: 'config-meta-key' }, t('config.techLaunchLabel')), el('code', { className: 'config-meta-val' }, launchTarget || '—')),
    ),
  );

  type ConfigSubTab = 'world' | 'engine' | 'appearance' | 'manage';
  let activeSubTab: ConfigSubTab = 'world';
  const subTabBar = el('div', { className: 'config-subtab-bar' });
  const subTabPane = el('div', { className: 'config-tab-pane' });

  const subDefs: Array<{ id: ConfigSubTab; ico: 'sliders' | 'cpu' | 'palette' | 'package'; labelKey: string }> = [
    { id: 'world', ico: 'sliders', labelKey: 'config.subTabWorld' },
    { id: 'engine', ico: 'cpu', labelKey: 'config.subTabEngine' },
    { id: 'appearance', ico: 'palette', labelKey: 'config.subTabAppearance' },
    { id: 'manage', ico: 'package', labelKey: 'config.subTabManage' },
  ];
  const subBtns = new Map<ConfigSubTab, HTMLButtonElement>();

  const renderSubTab = () => {
    subBtns.forEach((btn, id) => btn.classList.toggle('active', id === activeSubTab));
    clearChildren(subTabPane);
    if (activeSubTab === 'world') {
      if (runningPropsBanner) subTabPane.appendChild(runningPropsBanner);
      subTabPane.append(motdCard, gameplayCard, networkPerfCard);
    } else if (activeSubTab === 'engine') {
      subTabPane.append(engineCard, updaterCard);
    } else if (activeSubTab === 'appearance') {
      subTabPane.append(identityCard, styleTagsCard);
    } else {
      if (migrateCard) subTabPane.appendChild(migrateCard);
      subTabPane.appendChild(dangerCard);
    }
  };

  for (const sd of subDefs) {
    const b = el(
      'button',
      { type: 'button', className: `settings-tab-btn${activeSubTab === sd.id ? ' active' : ''}` },
      icon(sd.ico, 14),
      t(sd.labelKey),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      if (activeSubTab === sd.id) return;
      activeSubTab = sd.id;
      renderSubTab();
    });
    subBtns.set(sd.id, b);
    subTabBar.appendChild(b);
  }

  renderSubTab();
  container.append(subTabBar, subTabPane);
}
