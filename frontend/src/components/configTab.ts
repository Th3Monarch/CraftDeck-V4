import {
  ApplyServerUpdate,
  CheckJavaForVersion,
  CheckServerUpdate,
  DetectJavaInstallations,
  GetProperties,
  InstallPortableJava,
  SaveProperties,
  UpdateServerConfig,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, formatMemoryMB } from '../utils/dom';
import { createServerEmblem, defaultIconForType, icon, SERVER_ICONS } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

export async function mountConfigTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  sysInfo: model.SystemInfo,
  javaList: model.JavaInstallation[],
  onUpdated: (updated: model.ServerInstance) => void,
  onDelete: (id: string, deleteFiles: boolean) => Promise<void>,
  onJavaInstalled?: (list: model.JavaInstallation[]) => void,
): Promise<void> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('config.loading')));

  let props: Record<string, string> = {};
  let javaCheck: model.JavaCheckResult | null = null;
  try {
    [props, javaCheck] = await Promise.all([
      GetProperties(inst.id),
      CheckJavaForVersion(inst.mcVersion || '1.21', inst.javaPath || ''),
    ]);
  } catch (err) {
    showToast(errorMessage(err), 'error');
  }

  clearChildren(container);

  const nameInput = el('input', { type: 'text', className: 'input', value: inst.name }) as HTMLInputElement;
  let selectedIcon = inst.icon || defaultIconForType(inst.type);

  const iconGrid = el('div', { className: 'icon-picker-grid' });
  const iconBtns = new Map<string, HTMLButtonElement>();
  for (const ic of SERVER_ICONS) {
    const b = el(
      'button',
      { className: `icon-choice${ic.key === selectedIcon ? ' active' : ''}` },
      createServerEmblem(ic.key, inst.type, 34),
      el('span', {}, t(`icons.${ic.key}`)),
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      selectedIcon = ic.key;
      iconBtns.forEach((btn, k) => btn.classList.toggle('active', k === ic.key));
    });
    iconBtns.set(ic.key, b);
    iconGrid.appendChild(b);
  }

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
    const btn = el('button', { className: 'btn btn-sm btn-ghost' }, `${p.gb} GB · ${p.note}`);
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
      { className: `choice-card${jc.id === selectedPreset ? ' active' : ''}` },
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
      const btn = el('button', { className: 'btn btn-primary btn-sm' }, icon('download', 13), t('config.installJavaBtn', { major: target })) as HTMLButtonElement;
      btn.addEventListener('click', async () => {
        btn.disabled = true;
        btn.textContent = t('config.downloadingJava', { major: target });
        try {
          await InstallPortableJava(target);
          const refreshed = await DetectJavaInstallations();
          if (onJavaInstalled) onJavaInstalled(refreshed);
          const recheck = await CheckJavaForVersion(inst.mcVersion || '1.21', '');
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
    javaBannerWrap.appendChild(el('div', { className: `alert ${cls}` }, el('span', {}, jc.message), fixBtn));
  };
  renderJavaBanner(javaCheck);

  javaSelect.addEventListener('change', async () => {
    const res = await CheckJavaForVersion(inst.mcVersion || '1.21', javaSelect.value);
    renderJavaBanner(res);
  });

  const saveLaunchBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('config.saveProfileBtn'));
  saveLaunchBtn.addEventListener('click', async () => {
    saveLaunchBtn.disabled = true;
    try {
      const updated = await UpdateServerConfig(
        new model.ServerInstance({
          ...inst,
          name: nameInput.value.trim() || inst.name,
          icon: selectedIcon,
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
      saveLaunchBtn.disabled = false;
    }
  });

  const launchCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('palette', 14), t('config.identityCardTitle')), saveLaunchBtn),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.nameLabel')), nameInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.javaLabel')), javaSelect),
    ),
    javaBannerWrap,
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.iconLabel')), iconGrid),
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
          const ok = await showConfirmDialog({
            title: t('config.updateConfirmTitle', { name: inst.name }),
            message: t('config.updateConfirmMsg', { version: info.latestVersion, build: info.latestBuild }),
            confirmText: t('config.updateConfirmBtn'),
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

  // ── 3. Friendly Visual World Properties Card ───────────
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
    { key: 'online-mode', title: t('config.toggleOnlineTitle'), desc: t('config.toggleOnlineDesc') },
    { key: 'pvp', title: t('config.togglePvpTitle'), desc: t('config.togglePvpDesc') },
    { key: 'white-list', title: t('config.toggleWhitelistTitle'), desc: t('config.toggleWhitelistDesc') },
    { key: 'allow-nether', title: t('config.toggleNetherTitle'), desc: t('config.toggleNetherDesc') },
    { key: 'allow-flight', title: t('config.toggleFlightTitle'), desc: t('config.toggleFlightDesc') },
    { key: 'enable-command-block', title: t('config.toggleCmdBlockTitle'), desc: t('config.toggleCmdBlockDesc') },
    { key: 'hardcore', title: t('config.toggleHardcoreTitle'), desc: t('config.toggleHardcoreDesc') },
  ];

  let selectedGamemode = props['gamemode'] || 'survival';
  let selectedDifficulty = props['difficulty'] || 'normal';

  const gmGrid = el('div', { className: 'grid-4' });
  const gmBtns = new Map<string, HTMLButtonElement>();
  for (const gm of gamemodes) {
    const b = el(
      'button',
      { className: `choice-card${gm.id === selectedGamemode ? ' active' : ''}` },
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
      { className: `choice-card${df.id === selectedDifficulty ? ' active' : ''}` },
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

  const motdInput = el('input', { type: 'text', className: 'input', value: props['motd'] || '' }) as HTMLInputElement;
  const portInput = el('input', { type: 'number', className: 'input', value: props['server-port'] || '25565' }) as HTMLInputElement;
  const maxPlayersInput = el('input', { type: 'number', className: 'input', value: props['max-players'] || '20' }) as HTMLInputElement;
  const viewDistInput = el('input', { type: 'number', className: 'input', value: props['view-distance'] || '10' }) as HTMLInputElement;
  const simDistInput = el('input', { type: 'number', className: 'input', value: props['simulation-distance'] || '10' }) as HTMLInputElement;
  const seedInput = el('input', { type: 'text', className: 'input', value: props['level-seed'] || '', placeholder: t('config.seedPlaceholder') }) as HTMLInputElement;
  const spawnProtInput = el('input', { type: 'number', className: 'input', value: props['spawn-protection'] || '16' }) as HTMLInputElement;
  const rpInput = el('input', { type: 'text', className: 'input', value: props['resource-pack'] || '', placeholder: 'https://...' }) as HTMLInputElement;

  const toggleInputs = new Map<string, HTMLInputElement>();
  const toggleGrid = el('div', { className: 'toggle-grid' });
  for (const tg of boolToggles) {
    const chk = el('input', {
      type: 'checkbox',
      checked: (props[tg.key] || 'false').toLowerCase() === 'true',
    }) as HTMLInputElement;
    toggleInputs.set(tg.key, chk);
    toggleGrid.appendChild(
      el(
        'label',
        { className: 'toggle-row' },
        el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, tg.title), el('span', { className: 'toggle-desc' }, tg.desc)),
        el('span', { className: 'switch' }, chk, el('span', { className: 'switch-track' })),
      ),
    );
  }

  const savePropsBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('save', 14), t('config.saveWorldBtn'));
  savePropsBtn.addEventListener('click', async () => {
    savePropsBtn.disabled = true;
    try {
      const updates: Record<string, string> = {
        gamemode: selectedGamemode,
        difficulty: selectedDifficulty,
        motd: motdInput.value,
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
      await SaveProperties(inst.id, updates);
      const newPort = Number(updates['server-port']);
      if (newPort > 0 && newPort <= 65535 && newPort !== inst.port) {
        onUpdated(new model.ServerInstance({ ...inst, port: newPort }));
      }
      showToast(t('config.worldSavedToast'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error');
    } finally {
      savePropsBtn.disabled = false;
    }
  });

  const propsCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, icon('sliders', 14), t('config.worldCardTitle')), savePropsBtn),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.gamemodeLabel')), gmGrid),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.difficultyLabel')), diffGrid),
    el(
      'div',
      { className: 'grid-2' },
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.motdLabel')), motdInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.portLabel')), portInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.maxPlayersLabel')), maxPlayersInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.seedLabel')), seedInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.viewDistLabel')), viewDistInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.simDistLabel')), simDistInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.spawnProtLabel')), spawnProtInput),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.resourcePackLabel')), rpInput),
    ),
    el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('config.quickOptionsLabel')), toggleGrid),
  );

  // ── 4. Danger Zone ─────────────────────────────────────
  const deleteBtn = el('button', { className: 'btn btn-danger-outline btn-sm' }, icon('trash', 14), t('config.deleteServerBtn'));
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

  const dangerCard = el(
    'div',
    { className: 'card' },
    el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, t('config.dangerTitle')), deleteBtn),
    el('p', { className: 'field-hint' }, t('config.techInfo', { dir: inst.dir, launch: inst.launchMode === 'args_file' ? inst.argsFile : inst.jarFile })),
  );

  container.append(launchCard, updaterCard, propsCard, dangerCard);
}
