// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

import {
  CreateWorkspaceProfile,
  DeleteWorkspaceProfile,
  GetWorkspaceProfiles,
  LoginWithCraftDeckAccount,
  SwitchWorkspaceProfile,
  SyncCloudPreferences,
  UpdateWorkspaceProfile,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { createBrandLogo, createPlayerAvatar, createServerEmblem, icon } from '../utils/icons';
import { createAccountAvatarEl } from '../utils/socialLinks';
import { ACCENT_SWATCHES, THEME_PRESETS } from '../utils/theme';
import { showConfirmDialog, showToast } from './toast';

export interface ProfileGateOptions {
  initialState: model.WorkspaceProfilesState;
  appVersion: string;
  canDismiss: boolean;
  onSelect: (res: model.WorkspaceSwitchResult) => void;
  onStateChange?: (state: model.WorkspaceProfilesState) => void;
  onClose?: () => void;
}

const MAX_PROFILES = 8;

const CURATED_AVATARS = [
  'nb_cube3d',
  'nb_forest',
  'nb_amethyst',
  'nb_crimson',
  'nb_glacier',
  'nb_sakura',
  'nb_cyberpunk',
  'nb_deepdark',
  'nb_aether',
  'nb_lush',
  'nb_ocean',
  'nb_volcano',
  'nb_aurora',
  'nb_desert',
  'nb_steampunk',
  'nb_medieval',
  'nb_synthwave',
  'emerald',
  'dragon',
  'crown',
  'sword',
  'grass',
];

function renderProfileAvatarNode(
  avatar: string,
  mcNick: string | undefined,
  accountAvatar: string | undefined,
  accountName: string | undefined,
  fallbackName: string,
  size: number,
): HTMLElement | SVGElement {
  if (avatar === 'mc' && (mcNick || '').trim()) {
    return createPlayerAvatar(mcNick!.trim(), size);
  }
  if (avatar === 'account' && (accountAvatar || accountName)) {
    return createAccountAvatarEl(accountAvatar, undefined, accountName || fallbackName, size);
  }
  return createServerEmblem(avatar || 'nb_cube3d', 'vanilla', size);
}

function serverCountText(count: number): string {
  if (count === 0) return t('profiles.noServers');
  if (count === 1) return t('profiles.serverCountOne');
  return t('profiles.serverCountMany', { count });
}

export function openProfileGate(opts: ProfileGateOptions): void {
  document.getElementById('profile-gate')?.remove();

  let state = opts.initialState;
  let manageMode = false;
  let busy = false;
  let modalOpen = false;
  let syncingDir: '' | 'pull' | 'push' = '';

  const gate = el('div', { id: 'profile-gate', className: 'profile-gate' });
  const bgGlow = el('div', { className: 'profile-gate-bg' });
  const topBar = el('header', { className: 'profile-gate-topbar' });
  const centerStage = el('main', { className: 'profile-gate-center' });
  const loadingOverlay = el('div', { className: 'profile-loading-overlay' });
  loadingOverlay.style.display = 'none';
  gate.append(bgGlow, topBar, centerStage, loadingOverlay);

  let unsubAccount: (() => void) | null = null;
  let unsubProfiles: (() => void) | null = null;

  const isReducedMotion = () => document.documentElement.dataset.reduceMotion === 'true';
  const nextTwoFrames = (cb: () => void) =>
    window.requestAnimationFrame(() => window.requestAnimationFrame(cb));

  let closed = false;
  const closeGate = () => {
    if (closed) return;
    closed = true;
    const appRoot = document.getElementById('app');
    appRoot?.classList.remove('profile-gate-backdrop-blur', 'profile-gate-unblurring');
    document.removeEventListener('keydown', onKeyDown);
    if (unsubAccount) unsubAccount();
    if (unsubProfiles) unsubProfiles();
    gate.remove();
    opts.onClose?.();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (modalOpen) return;
    if (e.key === 'Escape' && opts.canDismiss && !busy) {
      closeGate();
    }
  };
  document.addEventListener('keydown', onKeyDown);

  unsubAccount = EventsOn('account:status', () => {
    void GetWorkspaceProfiles()
      .then((next) => {
        state = next;
        opts.onStateChange?.(next);
        renderTopBar();
      })
      .catch(() => {});
  });

  unsubProfiles = EventsOn('profiles:changed', (next: model.WorkspaceProfilesState) => {
    if (!next || !Array.isArray(next.profiles)) return;
    state = next;
    opts.onStateChange?.(next);
    renderTopBar();
    renderCenter();
  });

  const handleSync = async (dir: 'pull' | 'push') => {
    if (busy || syncingDir) return;
    syncingDir = dir;
    renderTopBar();
    try {
      await SyncCloudPreferences(dir);
      const next = await GetWorkspaceProfiles();
      state = next;
      opts.onStateChange?.(next);
      showToast(dir === 'pull' ? t('profiles.syncPullOk') : t('profiles.syncPushOk'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    } finally {
      syncingDir = '';
      renderTopBar();
      renderCenter();
    }
  };

  const handleConnectAccount = async () => {
    if (busy) return;
    busy = true;
    renderTopBar();
    showToast(t('profiles.connectingToast'), 'info', 4000);
    try {
      await LoginWithCraftDeckAccount();
      const next = await GetWorkspaceProfiles();
      state = next;
      opts.onStateChange?.(next);
      showToast(t('profiles.connectedOk'), 'success');
    } catch (err) {
      showToast(errorMessage(err), 'error', 5000);
    } finally {
      busy = false;
      renderTopBar();
      renderCenter();
    }
  };

  const renderTopBar = () => {
    clearChildren(topBar);

    const brand = el(
      'div',
      { className: 'profile-gate-brand' },
      el('div', { className: 'brand-cube' }, createBrandLogo(30)),
      el(
        'div',
        {},
        el('div', { className: 'brand-title' }, 'CraftDeck'),
        el('div', { className: 'brand-sub' }, `v${opts.appVersion || '4.2.0'}`),
      ),
    );

    const rightWrap = el('div', { className: 'profile-gate-account' });
    if (state.accountLoggedIn) {
      const accountLabel = state.accountName || state.accountEmail || 'craftdeck.space';
      const pill = el(
        'div',
        { className: 'profile-account-pill' },
        createAccountAvatarEl(state.accountAvatar, undefined, accountLabel, 26),
        el(
          'div',
          { className: 'profile-account-meta' },
          el('div', { className: 'profile-account-name' }, accountLabel),
          el('div', { className: 'profile-account-domain' }, 'craftdeck.space'),
        ),
      );

      const pullBtn = el(
        'button',
        {
          className: `btn btn-ghost btn-sm${syncingDir === 'pull' ? ' btn-loading' : ''}`,
          title: t('profiles.syncPullTooltip'),
          disabled: Boolean(syncingDir) || busy,
        },
        icon('download', 14),
        syncingDir === 'pull' ? t('common.loading') : t('profiles.syncPull'),
      );
      pullBtn.addEventListener('click', () => void handleSync('pull'));

      const pushBtn = el(
        'button',
        {
          className: `btn btn-ghost btn-sm${syncingDir === 'push' ? ' btn-loading' : ''}`,
          title: t('profiles.syncPushTooltip'),
          disabled: Boolean(syncingDir) || busy,
        },
        icon('upload', 14),
        syncingDir === 'push' ? t('common.loading') : t('profiles.syncPush'),
      );
      pushBtn.addEventListener('click', () => void handleSync('push'));

      rightWrap.append(pill, pullBtn, pushBtn);
    } else {
      const localPill = el(
        'span',
        { className: 'profile-local-pill' },
        el('span', { className: 'status-dot' }),
        t('profiles.localMode'),
      );
      const connectBtn = el(
        'button',
        { className: `btn btn-primary btn-sm${busy ? ' btn-loading' : ''}`, disabled: busy },
        icon('globe', 14),
        busy ? t('common.loading') : t('profiles.connectAccount'),
      );
      connectBtn.addEventListener('click', () => void handleConnectAccount());
      rightWrap.append(localPill, connectBtn);
    }

    topBar.append(brand, rightWrap);
  };

  const openEditorModal = (existing: model.WorkspaceProfileSummary | null) => {
    modalOpen = true;
    const isEdit = existing !== null;
    const backdrop = el('div', { className: 'modal-backdrop profile-editor-backdrop' });

    let nameDraft = existing ? existing.name : '';
    let mcNickDraft = existing ? existing.minecraftNick || '' : '';
    let avatarDraft = existing ? existing.avatar || 'nb_cube3d' : CURATED_AVATARS[state.profiles.length % CURATED_AVATARS.length];
    let accentDraft = existing ? existing.accentColor || '#22c55e' : ACCENT_SWATCHES[state.profiles.length % ACCENT_SWATCHES.length];
    let themeDraft = existing ? existing.prefs?.theme || 'emerald' : 'emerald';
    let saving = false;

    const closeModal = () => {
      document.removeEventListener('keydown', onModalKey);
      modalOpen = false;
      backdrop.remove();
    };

    const onModalKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !saving) {
        e.stopPropagation();
        closeModal();
      }
    };
    document.addEventListener('keydown', onModalKey);

    const previewAvatarHost = el('div', { className: 'profile-editor-preview-avatar' });
    const renderPreview = () => {
      clearChildren(previewAvatarHost);
      previewAvatarHost.style.setProperty('--tile-accent', accentDraft);
      previewAvatarHost.appendChild(
        renderProfileAvatarNode(
          avatarDraft,
          mcNickDraft,
          state.accountAvatar,
          state.accountName,
          nameDraft || 'CraftDeck',
          108,
        ),
      );
    };

    const nameInput = el('input', {
      className: 'input',
      type: 'text',
      value: nameDraft,
      placeholder: t('profiles.namePlaceholder'),
    }) as HTMLInputElement;
    nameInput.maxLength = 24;

    const mcInput = el('input', {
      className: 'input',
      type: 'text',
      value: mcNickDraft,
      placeholder: t('profiles.mcNickPlaceholder'),
    }) as HTMLInputElement;
    mcInput.maxLength = 24;

    const avatarGrid = el('div', { className: 'profile-avatar-picker' });
    const renderAvatarPicker = () => {
      clearChildren(avatarGrid);
      const options: Array<{ key: string; title: string }> = CURATED_AVATARS.map((k) => ({
        key: k,
        title: t(`icons.${k}`),
      }));
      if (mcNickDraft.trim().length > 0) {
        options.unshift({ key: 'mc', title: t('profiles.avatarMinecraft') });
      }
      if (state.accountLoggedIn) {
        options.unshift({ key: 'account', title: 'craftdeck.space' });
      }
      for (const opt of options) {
        const btn = el(
          'button',
          {
            type: 'button',
            className: `profile-avatar-opt${avatarDraft === opt.key ? ' active' : ''}`,
            title: opt.title,
          },
          renderProfileAvatarNode(opt.key, mcNickDraft, state.accountAvatar, state.accountName, nameDraft || 'CD', 44),
        );
        btn.addEventListener('click', () => {
          avatarDraft = opt.key;
          renderPreview();
          renderAvatarPicker();
        });
        avatarGrid.appendChild(btn);
      }
    };

    const colorRow = el('div', { className: 'profile-accent-row' });
    const renderColors = () => {
      clearChildren(colorRow);
      for (const hex of ACCENT_SWATCHES) {
        const btn = el('button', {
          type: 'button',
          className: `profile-accent-swatch${accentDraft.toLowerCase() === hex.toLowerCase() ? ' active' : ''}`,
          style: `background:${hex};`,
          title: hex,
        });
        btn.addEventListener('click', () => {
          accentDraft = hex;
          renderPreview();
          renderColors();
        });
        colorRow.appendChild(btn);
      }
    };

    const THEME_LABEL_KEYS: Record<string, string> = {
      emerald: 'settings.themeEmerald',
      amethyst: 'settings.themeAmethyst',
      redstone: 'settings.themeRedstone',
      diamond: 'settings.themeDiamond',
      netherite: 'settings.themeNetherite',
      oled: 'settings.themeOled',
      light: 'settings.themeLight',
    };
    const themeSelect = el('select', { className: 'select' }) as HTMLSelectElement;
    for (const preset of THEME_PRESETS) {
      const opt = el('option', { value: preset.id }, t(THEME_LABEL_KEYS[preset.id] || 'settings.themeEmerald')) as HTMLOptionElement;
      if (preset.id === themeDraft) opt.selected = true;
      themeSelect.appendChild(opt);
    }
    themeSelect.addEventListener('change', () => {
      themeDraft = themeSelect.value;
    });

    nameInput.addEventListener('input', () => {
      nameDraft = nameInput.value;
      renderPreview();
    });
    mcInput.addEventListener('input', () => {
      const hadNick = mcNickDraft.trim().length > 0;
      mcNickDraft = mcInput.value;
      const hasNick = mcNickDraft.trim().length > 0;
      if (!hasNick && avatarDraft === 'mc') avatarDraft = 'nb_cube3d';
      if (hadNick !== hasNick) renderAvatarPicker();
      renderPreview();
    });

    const saveBtn = el('button', { className: 'btn btn-primary' }, icon('save', 14), t('common.save')) as HTMLButtonElement;
    const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel')) as HTMLButtonElement;
    cancelBtn.addEventListener('click', () => {
      if (!saving) closeModal();
    });

    const submit = async () => {
      const cleanName = nameDraft.trim();
      if (!cleanName) {
        showToast(t('profiles.nameRequired'), 'error');
        nameInput.focus();
        return;
      }
      saving = true;
      saveBtn.disabled = true;
      saveBtn.classList.add('btn-loading');
      cancelBtn.disabled = true;
      try {
        const next = isEdit && existing
          ? await UpdateWorkspaceProfile(
              new model.UpdateWorkspaceProfileRequest({
                id: existing.id,
                name: cleanName,
                avatar: avatarDraft,
                accentColor: accentDraft,
                minecraftNick: mcNickDraft.trim(),
              }),
            )
          : await CreateWorkspaceProfile(
              new model.CreateWorkspaceProfileRequest({
                name: cleanName,
                avatar: avatarDraft,
                accentColor: accentDraft,
                minecraftNick: mcNickDraft.trim(),
                theme: themeDraft,
                language: '',
              }),
            );
        state = next;
        opts.onStateChange?.(next);
        showToast(isEdit ? t('profiles.updatedToast') : t('profiles.createdToast', { name: cleanName }), 'success');
        closeModal();
        renderCenter();
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
        saving = false;
        saveBtn.disabled = false;
        saveBtn.classList.remove('btn-loading');
        cancelBtn.disabled = false;
      }
    };
    saveBtn.addEventListener('click', () => void submit());
    nameInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        void submit();
      }
    });

    const footerLeft = el('div', { className: 'input-row' });
    if (isEdit && existing && state.profiles.length > 1) {
      const canDelete = existing.runningCount === 0;
      const delBtn = el(
        'button',
        {
          type: 'button',
          className: 'btn btn-danger btn-sm',
          disabled: !canDelete,
          title: canDelete ? t('profiles.deleteTooltip') : t('profiles.deleteRunningBlocked'),
        },
        icon('trash', 14),
        t('common.delete'),
      ) as HTMLButtonElement;
      delBtn.addEventListener('click', async () => {
        if (!canDelete || saving) return;
        const ok = await showConfirmDialog({
          title: t('profiles.deleteTitle', { name: existing.name }),
          message: t('profiles.deleteMessage', { count: existing.serverCount }),
          confirmText: t('common.delete'),
          danger: true,
        });
        if (!ok) return;
        saving = true;
        try {
          const next = await DeleteWorkspaceProfile(existing.id);
          state = next;
          opts.onStateChange?.(next);
          showToast(t('profiles.deletedToast'), 'success');
          closeModal();
          renderCenter();
        } catch (err) {
          showToast(errorMessage(err), 'error', 5000);
          saving = false;
        }
      });
      footerLeft.appendChild(delBtn);
    }

    const closeX = el(
      'button',
      { type: 'button', className: 'modal-close-icon', title: t('common.close') },
      icon('close', 16),
    );
    closeX.addEventListener('click', () => {
      if (!saving) closeModal();
    });

    const body = el(
      'div',
      { className: 'modal-body profile-editor-body' },
      el('div', { className: 'profile-editor-preview' }, previewAvatarHost),
      el(
        'div',
        { className: 'profile-editor-fields' },
        el('div', { className: 'field' }, el('label', { className: 'label' }, t('profiles.nameLabel')), nameInput),
        el('div', { className: 'field' }, el('label', { className: 'label' }, t('profiles.mcNickLabel')), mcInput),
        !isEdit ? el('div', { className: 'field' }, el('label', { className: 'label' }, t('profiles.themeLabel')), themeSelect) : null,
      ),
      el('div', { className: 'field' }, el('label', { className: 'label' }, t('profiles.avatarLabel')), avatarGrid),
      el('div', { className: 'field' }, el('label', { className: 'label' }, t('profiles.colorLabel')), colorRow),
    );

    const modal = el(
      'div',
      { className: 'modal profile-editor-modal' },
      el(
        'div',
        { className: 'modal-header' },
        el('div', { className: 'modal-title' }, isEdit ? t('profiles.editTitle') : t('profiles.createTitle')),
        closeX,
      ),
      body,
      el(
        'div',
        { className: 'modal-footer modal-footer-split' },
        footerLeft,
        el('div', { className: 'input-row' }, cancelBtn, saveBtn),
      ),
    );

    backdrop.appendChild(modal);
    backdrop.addEventListener('mousedown', (e) => {
      if (e.target === backdrop && !saving) closeModal();
    });

    renderPreview();
    renderAvatarPicker();
    renderColors();
    document.body.appendChild(backdrop);
    window.setTimeout(() => nameInput.focus(), 40);
  };

  const showLoadingOverlay = (prof: model.WorkspaceProfileSummary) => {
    clearChildren(loadingOverlay);
    const accent = prof.accentColor || '#22c55e';
    const card = el(
      'div',
      { className: 'profile-loading-card', style: `--tile-accent:${accent};` },
      el(
        'div',
        { className: 'profile-loading-avatar-wrap' },
        el('div', { className: 'profile-loading-ring' }),
        el(
          'div',
          { className: 'profile-loading-avatar' },
          renderProfileAvatarNode(
            prof.avatar,
            prof.minecraftNick,
            state.accountAvatar,
            state.accountName,
            prof.name,
            108,
          ),
        ),
      ),
      el('div', { className: 'profile-loading-title' }, t('profiles.enteringAs', { name: prof.name })),
      el('div', { className: 'profile-loading-sub' }, t('profiles.loadingWorkspace')),
      el(
        'div',
        { className: 'profile-loading-bar' },
        el('div', { className: 'profile-loading-bar-fill' }),
      ),
    );
    loadingOverlay.appendChild(card);
    loadingOverlay.style.display = 'flex';
    gate.classList.add('is-loading');
    window.requestAnimationFrame(() => {
      loadingOverlay.classList.add('visible');
    });
  };

  const hideLoadingOverlay = () => {
    gate.classList.remove('is-loading');
    loadingOverlay.classList.remove('visible');
    loadingOverlay.style.display = 'none';
    clearChildren(loadingOverlay);
  };

  const selectProfile = async (prof: model.WorkspaceProfileSummary) => {
    if (busy) return;
    if (manageMode) {
      openEditorModal(prof);
      return;
    }
    busy = true;
    const reduced = isReducedMotion();
    showLoadingOverlay(prof);
    const delay = new Promise<void>((resolve) => window.setTimeout(resolve, reduced ? 0 : 650));
    try {
      const [res] = await Promise.all([SwitchWorkspaceProfile(prof.id), delay]);
      // Render the selected profile underneath the blurred loading screen first
      opts.onSelect(res);
      if (reduced || isReducedMotion()) {
        closeGate();
        return;
      }
      nextTwoFrames(() => {
        if (closed) return;
        const appRoot = document.getElementById('app');
        if (appRoot) {
          appRoot.classList.remove('profile-gate-backdrop-blur');
          appRoot.classList.add('profile-gate-unblurring');
        }
        const onAnimEnd = (ev: AnimationEvent) => {
          if (ev.target === gate) {
            gate.removeEventListener('animationend', onAnimEnd);
            closeGate();
          }
        };
        gate.addEventListener('animationend', onAnimEnd);
        gate.classList.add('leaving');
        window.setTimeout(closeGate, 560);
      });
    } catch (err) {
      hideLoadingOverlay();
      showToast(errorMessage(err), 'error', 5000);
      busy = false;
      renderCenter();
    }
  };

  const renderCenter = () => {
    clearChildren(centerStage);

    const heading = el(
      'div',
      { className: 'profile-gate-heading' },
      el('div', { className: 'profile-gate-eyebrow' }, icon('users', 14), t('profiles.eyebrow')),
      el('h1', { className: 'profile-gate-title' }, manageMode ? t('profiles.manageTitle') : t('profiles.title')),
      el('p', { className: 'profile-gate-sub' }, t('profiles.subtitle')),
    );

    const grid = el('div', { className: 'profile-grid' });
    for (const prof of state.profiles || []) {
      const isActive = prof.id === state.activeProfileId;
      const avatarBox = el(
        'div',
        {
          className: `profile-tile-avatar${isActive && !manageMode ? ' active' : ''}${manageMode ? ' managing' : ''}`,
          style: `--tile-accent:${prof.accentColor || '#22c55e'};`,
        },
        renderProfileAvatarNode(
          prof.avatar,
          prof.minecraftNick,
          state.accountAvatar,
          state.accountName,
          prof.name,
          136,
        ),
        prof.runningCount > 0
          ? el('span', { className: 'profile-tile-online' }, `${prof.runningCount} ON`)
          : null,
        manageMode
          ? el('div', { className: 'profile-tile-edit-overlay' }, icon('edit', 26))
          : null,
      );

      const tile = el(
        'button',
        {
          type: 'button',
          className: `profile-tile${busy ? ' disabled' : ''}`,
          disabled: busy,
        },
        avatarBox,
        el('div', { className: 'profile-tile-name' }, prof.name),
        el('div', { className: 'profile-tile-meta' }, serverCountText(prof.serverCount)),
      );
      tile.addEventListener('click', () => void selectProfile(prof));
      grid.appendChild(tile);
    }

    if ((state.profiles?.length || 0) < MAX_PROFILES) {
      const addTile = el(
        'button',
        {
          type: 'button',
          className: 'profile-tile profile-tile-add',
          disabled: busy,
        },
        el('div', { className: 'profile-tile-avatar add' }, icon('plus', 38)),
        el('div', { className: 'profile-tile-name' }, t('profiles.addProfile')),
        el('div', { className: 'profile-tile-meta' }, `${state.profiles?.length || 0}/${MAX_PROFILES}`),
      );
      addTile.addEventListener('click', () => openEditorModal(null));
      grid.appendChild(addTile);
    }

    const actions = el('div', { className: 'profile-gate-actions' });
    const manageBtn = el(
      'button',
      {
        type: 'button',
        className: `btn btn-lg ${manageMode ? 'btn-primary' : 'btn-ghost'}`,
        disabled: busy,
      },
      icon(manageMode ? 'check' : 'edit', 15),
      manageMode ? t('profiles.doneManaging') : t('profiles.manageBtn'),
    );
    manageBtn.addEventListener('click', () => {
      manageMode = !manageMode;
      renderCenter();
    });
    actions.appendChild(manageBtn);

    if (opts.canDismiss) {
      const backBtn = el(
        'button',
        { type: 'button', className: 'btn btn-lg btn-ghost', disabled: busy },
        t('profiles.backBtn'),
      );
      backBtn.addEventListener('click', () => {
        if (!busy) closeGate();
      });
      actions.appendChild(backBtn);
    }

    centerStage.append(heading, grid, actions);
  };

  renderTopBar();
  renderCenter();
  const appRoot = document.getElementById('app');
  if (appRoot) {
    appRoot.classList.remove('profile-gate-unblurring');
    appRoot.classList.add('profile-gate-backdrop-blur');
  }
  document.body.appendChild(gate);
}
