import { SaveAppSettings } from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

const MC_COLORS: Array<{ code: string; hex: string; name: string }> = [
  { code: '0', hex: '#000000', name: 'Black' },
  { code: '1', hex: '#0000AA', name: 'Dark Blue' },
  { code: '2', hex: '#00AA00', name: 'Dark Green' },
  { code: '3', hex: '#00AAAA', name: 'Dark Aqua' },
  { code: '4', hex: '#AA0000', name: 'Dark Red' },
  { code: '5', hex: '#AA00AA', name: 'Dark Purple' },
  { code: '6', hex: '#FFAA00', name: 'Gold' },
  { code: '7', hex: '#AAAAAA', name: 'Gray' },
  { code: '8', hex: '#555555', name: 'Dark Gray' },
  { code: '9', hex: '#5555FF', name: 'Blue' },
  { code: 'a', hex: '#55FF55', name: 'Green' },
  { code: 'b', hex: '#55FFFF', name: 'Aqua' },
  { code: 'c', hex: '#FF5555', name: 'Red' },
  { code: 'd', hex: '#FF55FF', name: 'Light Purple' },
  { code: 'e', hex: '#FFFF55', name: 'Yellow' },
  { code: 'f', hex: '#FFFFFF', name: 'White' },
];

const COLOR_MAP = new Map(MC_COLORS.map((c) => [c.code, c.hex]));
const MAX_TEMPLATES = 30;

export interface MotdEditorHandle {
  element: HTMLElement;
  getPropertyValue: () => string;
}

export interface MotdEditorOptions {
  appSettings?: model.AppSettings;
  onSettingsUpdated?: (updated: model.AppSettings) => void;
}

// Converts server.properties escaped MOTD (\u00A7, \n) to editable text with § and real newlines
export function decodeMotdForEdit(raw: string): string {
  return (raw || '')
    .replace(/\\u00[aA]7/g, '§')
    .replace(/\\n/g, '\n');
}

// Converts editable MOTD back to server.properties safe single-line format (\u00A7 and \n)
export function encodeMotdForProperties(editable: string): string {
  return editable
    .replace(/\r\n/g, '\n')
    .replace(/\n/g, '\\n')
    .replace(/§/g, '\\u00A7');
}

function resolveTemplateContent(tpl: string, serverName: string): string {
  return (tpl || '').replace(/\{name\}/gi, serverName || 'Minecraft Server');
}

function getDefaultTemplates(): model.MotdTemplate[] {
  return [
    new model.MotdTemplate({
      id: 'motd-def-classic',
      name: t('config.motdPresetClassic'),
      content: '§a§l{name} §8| §fMinecraft Server\n§7¡Únete a la aventura!',
    }),
    new model.MotdTemplate({
      id: 'motd-def-neon',
      name: t('config.motdPresetNeon'),
      content: '§b§l✦ §d§l{name} §b§l✦\n§fSurvival §8· §eEventos §8· §aAmigos',
    }),
    new model.MotdTemplate({
      id: 'motd-def-maint',
      name: t('config.motdPresetMaint'),
      content: '§c§l{name} §8- §6En mantenimiento\n§7Volvemos en unos minutos...',
    }),
  ];
}

function renderFormattedMotd(target: HTMLElement, text: string): void {
  clearChildren(target);
  const lines = (text || '').split('\n').slice(0, 2);
  lines.forEach((line, lineIdx) => {
    if (lineIdx > 0) target.appendChild(document.createElement('br'));
    let color = '#AAAAAA';
    let bold = false;
    let italic = false;
    let underline = false;
    let strike = false;
    let buf = '';

    const flush = () => {
      if (!buf) return;
      const span = document.createElement('span');
      span.textContent = buf;
      span.style.color = color;
      if (bold) span.style.fontWeight = '700';
      if (italic) span.style.fontStyle = 'italic';
      const decs: string[] = [];
      if (underline) decs.push('underline');
      if (strike) decs.push('line-through');
      if (decs.length) span.style.textDecoration = decs.join(' ');
      target.appendChild(span);
      buf = '';
    };

    for (let i = 0; i < line.length; i++) {
      const ch = line[i];
      if ((ch === '§' || ch === '&') && i + 1 < line.length) {
        const code = line[i + 1].toLowerCase();
        if (COLOR_MAP.has(code)) {
          flush();
          color = COLOR_MAP.get(code)!;
          bold = false;
          italic = false;
          underline = false;
          strike = false;
          i++;
          continue;
        }
        if (code === 'l') { flush(); bold = true; i++; continue; }
        if (code === 'o') { flush(); italic = true; i++; continue; }
        if (code === 'n') { flush(); underline = true; i++; continue; }
        if (code === 'm') { flush(); strike = true; i++; continue; }
        if (code === 'r') {
          flush();
          color = '#AAAAAA';
          bold = false;
          italic = false;
          underline = false;
          strike = false;
          i++;
          continue;
        }
      }
      buf += ch;
    }
    flush();
  });
}

function buildFormattingToolbar(
  targetTextarea: HTMLTextAreaElement,
  onUpdate: () => void,
  includeNameVar = false,
): HTMLElement {
  const insertCode = (snippet: string) => {
    const start = targetTextarea.selectionStart ?? targetTextarea.value.length;
    const end = targetTextarea.selectionEnd ?? targetTextarea.value.length;
    const before = targetTextarea.value.slice(0, start);
    const after = targetTextarea.value.slice(end);
    targetTextarea.value = before + snippet + after;
    const nextPos = start + snippet.length;
    targetTextarea.focus();
    targetTextarea.setSelectionRange(nextPos, nextPos);
    onUpdate();
  };

  const toolbar = el('div', { className: 'motd-toolbar' });
  for (const c of MC_COLORS) {
    const sw = el('button', {
      type: 'button',
      className: 'motd-swatch',
      style: `background:${c.hex};`,
      title: `§${c.code} · ${c.name}`,
    });
    sw.addEventListener('click', () => insertCode(`§${c.code}`));
    toolbar.appendChild(sw);
  }

  const fmtButtons: Array<{ code: string; label: string; title: string }> = [
    { code: '§l', label: 'B', title: t('config.motdBold') },
    { code: '§o', label: 'I', title: t('config.motdItalic') },
    { code: '§n', label: 'U', title: t('config.motdUnderline') },
    { code: '§m', label: 'S', title: t('config.motdStrike') },
    { code: '§r', label: t('config.motdReset'), title: t('config.motdReset') },
    { code: '\n', label: '↵ 2ª línea', title: t('config.motdNewLine') },
  ];
  for (const fb of fmtButtons) {
    const btn = el('button', { type: 'button', className: 'motd-fmt-btn', title: fb.title }, fb.label);
    btn.addEventListener('click', () => insertCode(fb.code));
    toolbar.appendChild(btn);
  }

  if (includeNameVar) {
    const nameBtn = el(
      'button',
      { type: 'button', className: 'motd-fmt-btn motd-var-btn', title: t('config.motdTplNameVarTip') },
      '{name}',
    );
    nameBtn.addEventListener('click', () => insertCode('{name}'));
    toolbar.appendChild(nameBtn);
  }

  return toolbar;
}

export function createMotdEditor(
  initialRawProp: string,
  serverName: string,
  maxPlayers: string,
  iconNode: HTMLElement | SVGElement,
  opts?: MotdEditorOptions,
): MotdEditorHandle {
  let currentSettings: model.AppSettings | undefined = opts?.appSettings;

  const getActiveTemplates = (): model.MotdTemplate[] => {
    if (currentSettings?.motdTemplates && currentSettings.motdTemplates.length > 0) {
      return currentSettings.motdTemplates;
    }
    return getDefaultTemplates();
  };

  const textarea = el('textarea', {
    className: 'input',
    rows: '2',
    style: 'font-family:var(--font-mono);resize:none;line-height:1.45;',
    placeholder: '§a§lMi Servidor §7· §fSurvival 1.21\n§b¡Bienvenidos amigos!',
  }) as HTMLTextAreaElement;
  textarea.value = decodeMotdForEdit(initialRawProp);

  const previewLines = el('div', { className: 'motd-mc-lines' });
  const updatePreview = () => {
    renderFormattedMotd(previewLines, textarea.value || 'A Minecraft Server');
  };

  const toolbar = buildFormattingToolbar(textarea, updatePreview, false);
  const presetRow = el('div', { className: 'motd-presets-bar' });

  const openTemplatesModal = (prefillContent?: string) => {
    document.getElementById('craftdeck-motd-tpl-modal')?.remove();

    const backdrop = el('div', { id: 'craftdeck-motd-tpl-modal', className: 'modal-backdrop' });
    let list: model.MotdTemplate[] = getActiveTemplates().map((item) => new model.MotdTemplate({ ...item }));
    let editingIdx = -1;
    let draftName = '';
    let draftContent = '';
    let saving = false;

    if (typeof prefillContent === 'string' && prefillContent.trim()) {
      const escapedSrv = serverName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      draftContent = serverName
        ? prefillContent.replace(new RegExp(escapedSrv, 'gi'), '{name}')
        : prefillContent;
    }

    const body = el('div', { className: 'modal-body motd-tpl-body' });
    const closeX = el('button', { type: 'button', className: 'modal-close-icon', title: t('common.close') }, icon('close', 16)) as HTMLButtonElement;
    const cancelBtn = el('button', { type: 'button', className: 'btn btn-ghost' }, t('common.cancel')) as HTMLButtonElement;
    const saveAllBtn = el('button', { type: 'button', className: 'btn btn-primary' }, icon('save', 13), t('common.save')) as HTMLButtonElement;

    const close = () => {
      if (saving) return;
      document.removeEventListener('keydown', onKey);
      backdrop.remove();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !saving) close();
    };
    document.addEventListener('keydown', onKey);
    closeX.addEventListener('click', close);
    cancelBtn.addEventListener('click', close);
    backdrop.addEventListener('mousedown', (e) => {
      if (e.target === backdrop && !saving) close();
    });

    const renderModal = () => {
      clearChildren(body);

      const resetBtn = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, icon('refresh', 12), t('config.motdTplResetBtn'));
      resetBtn.addEventListener('click', () => {
        list = getDefaultTemplates().map((item) => new model.MotdTemplate({ ...item }));
        editingIdx = -1;
        renderModal();
      });

      const listEl = el('div', { className: 'motd-tpl-list' });
      if (list.length === 0) {
        listEl.appendChild(el('div', { className: 'empty-box' }, t('config.motdTplEmpty')));
      } else {
        list.forEach((tpl, idx) => {
          const previewEl = el('div', { className: 'motd-tpl-preview' });
          renderFormattedMotd(previewEl, resolveTemplateContent(tpl.content, serverName));

          const applyBtn = el('button', { type: 'button', className: 'btn btn-sm btn-ghost', title: t('config.motdTplApplyBtn') }, icon('check', 12), t('config.motdTplApplyBtn'));
          applyBtn.addEventListener('click', () => {
            textarea.value = resolveTemplateContent(tpl.content, serverName);
            updatePreview();
            close();
          });

          const editBtn = el('button', { type: 'button', className: 'btn btn-sm btn-ghost', title: t('config.motdTplEditTitle') }, icon('edit', 12));
          editBtn.addEventListener('click', () => {
            editingIdx = idx;
            draftName = tpl.name;
            draftContent = tpl.content;
            renderModal();
          });

          const upBtn = el('button', { type: 'button', className: 'btn btn-sm btn-ghost', disabled: idx === 0, title: '↑' }, '↑');
          upBtn.addEventListener('click', () => {
            if (idx <= 0) return;
            [list[idx - 1], list[idx]] = [list[idx], list[idx - 1]];
            if (editingIdx === idx) editingIdx = idx - 1;
            else if (editingIdx === idx - 1) editingIdx = idx;
            renderModal();
          });

          const downBtn = el('button', { type: 'button', className: 'btn btn-sm btn-ghost', disabled: idx === list.length - 1, title: '↓' }, '↓');
          downBtn.addEventListener('click', () => {
            if (idx >= list.length - 1) return;
            [list[idx], list[idx + 1]] = [list[idx + 1], list[idx]];
            if (editingIdx === idx) editingIdx = idx + 1;
            else if (editingIdx === idx + 1) editingIdx = idx;
            renderModal();
          });

          const delBtn = el('button', { type: 'button', className: 'btn btn-sm btn-danger-outline', title: t('common.delete') }, icon('trash', 12));
          delBtn.addEventListener('click', () => {
            list.splice(idx, 1);
            if (editingIdx === idx) {
              editingIdx = -1;
              draftName = '';
              draftContent = '';
            } else if (editingIdx > idx) {
              editingIdx--;
            }
            renderModal();
          });

          listEl.appendChild(
            el(
              'div',
              { className: `motd-tpl-row${editingIdx === idx ? ' editing' : ''}` },
              el(
                'div',
                { className: 'motd-tpl-info' },
                el('div', { className: 'motd-tpl-name' }, tpl.name),
                previewEl,
              ),
              el('div', { className: 'list-actions' }, applyBtn, editBtn, upBtn, downBtn, delBtn),
            ),
          );
        });
      }

      const isEditing = editingIdx >= 0 && editingIdx < list.length;
      const nameInput = el('input', {
        type: 'text',
        className: 'input',
        value: draftName,
        maxlength: '36',
        placeholder: t('config.motdTplNamePh'),
      }) as HTMLInputElement;
      const tplTextarea = el('textarea', {
        className: 'input',
        rows: '2',
        maxlength: '300',
        style: 'font-family:var(--font-mono);resize:none;line-height:1.45;',
        placeholder: '§a§l{name} §8| §fSurvival\n§7¡Bienvenidos!',
      }) as HTMLTextAreaElement;
      tplTextarea.value = draftContent;

      const miniPreviewLines = el('div', { className: 'motd-mc-lines' });
      const updateMiniPreview = () => {
        draftContent = tplTextarea.value;
        renderFormattedMotd(miniPreviewLines, resolveTemplateContent(draftContent || '§7Vista previa del MOTD', serverName));
      };
      nameInput.addEventListener('input', () => {
        draftName = nameInput.value;
      });
      tplTextarea.addEventListener('input', updateMiniPreview);
      updateMiniPreview();

      const miniPreviewCard = el(
        'div',
        { className: 'motd-mc-preview motd-mc-preview-sm' },
        el(
          'div',
          { className: 'motd-mc-body' },
          el('div', { className: 'motd-mc-top' }, el('span', { className: 'motd-mc-name' }, serverName)),
          miniPreviewLines,
        ),
      );

      const tplToolbar = buildFormattingToolbar(tplTextarea, updateMiniPreview, true);

      const submitTplBtn = el(
        'button',
        { type: 'button', className: 'btn btn-sm btn-primary' },
        icon(isEditing ? 'check' : 'plus', 12),
        isEditing ? t('config.motdTplUpdateBtn') : t('config.motdTplAddBtn'),
      );
      submitTplBtn.addEventListener('click', () => {
        const cleanName = nameInput.value.replace(/[\r\n]+/g, '').trim();
        const rawLines = tplTextarea.value.replace(/\r\n/g, '\n').replace(/\r/g, '\n').trim().split('\n').slice(0, 2);
        const cleanContent = rawLines.join('\n').trim();
        if (!cleanName || !cleanContent) {
          showToast(t('config.motdTplRequired'), 'warn');
          return;
        }
        if (isEditing) {
          list[editingIdx] = new model.MotdTemplate({
            id: list[editingIdx].id || `motd-${Date.now()}`,
            name: cleanName,
            content: cleanContent,
          });
          editingIdx = -1;
        } else {
          if (list.length >= MAX_TEMPLATES) {
            showToast(t('config.motdTplRequired'), 'warn');
            return;
          }
          list.push(
            new model.MotdTemplate({
              id: `motd-${Date.now()}`,
              name: cleanName,
              content: cleanContent,
            }),
          );
        }
        draftName = '';
        draftContent = '';
        renderModal();
      });

      const cancelEditBtn = isEditing
        ? el('button', { type: 'button', className: 'btn btn-sm btn-ghost' }, t('config.motdTplCancelEdit'))
        : null;
      if (cancelEditBtn) {
        cancelEditBtn.addEventListener('click', () => {
          editingIdx = -1;
          draftName = '';
          draftContent = '';
          renderModal();
        });
      }

      const editorBox = el(
        'div',
        { className: 'motd-tpl-editor-box' },
        el('div', { className: 'field-label' }, isEditing ? t('config.motdTplEditTitle') : t('config.motdTplNewTitle')),
        nameInput,
        miniPreviewCard,
        tplToolbar,
        tplTextarea,
        el(
          'div',
          { className: 'input-row', style: 'justify-content:space-between;flex-wrap:wrap;' },
          el('span', { className: 'field-hint' }, t('config.motdTplNameVarTip')),
          el('div', { className: 'input-row' }, cancelEditBtn, submitTplBtn),
        ),
      );

      body.append(
        el(
          'div',
          { className: 'card-header' },
          el('span', { className: 'field-hint' }, t('config.motdTplHint')),
          resetBtn,
        ),
        listEl,
        editorBox,
      );
    };

    saveAllBtn.addEventListener('click', async () => {
      if (!currentSettings) {
        showToast(t('config.motdTplSavedToast'), 'info');
        close();
        return;
      }
      saving = true;
      saveAllBtn.disabled = true;
      saveAllBtn.classList.add('btn-loading');
      cancelBtn.disabled = true;
      closeX.disabled = true;
      try {
        const saved = await SaveAppSettings(
          new model.AppSettings({
            ...currentSettings,
            motdTemplates: list,
          }),
        );
        currentSettings = saved;
        opts?.onSettingsUpdated?.(saved);
        renderPresetRow();
        showToast(t('config.motdTplSavedToast'), 'success');
        saving = false;
        close();
      } catch (err) {
        showToast(errorMessage(err), 'error', 5000);
        saving = false;
        saveAllBtn.disabled = false;
        saveAllBtn.classList.remove('btn-loading');
        cancelBtn.disabled = false;
        closeX.disabled = false;
      }
    });

    const modal = el(
      'div',
      { className: 'modal motd-tpl-modal' },
      el('div', { className: 'modal-header' }, el('h3', { className: 'modal-title' }, icon('edit', 15), t('config.motdTplModalTitle')), closeX),
      body,
      el('div', { className: 'modal-footer' }, cancelBtn, saveAllBtn),
    );
    backdrop.appendChild(modal);
    document.body.appendChild(backdrop);
    renderModal();
  };

  function renderPresetRow() {
    clearChildren(presetRow);
    const chipGroup = el('div', { className: 'motd-presets-chips' });
    chipGroup.appendChild(el('span', { className: 'field-hint', style: 'margin-right:2px;' }, t('config.motdPresetsLabel')));
    for (const pr of getActiveTemplates()) {
      const b = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, pr.name);
      b.addEventListener('click', () => {
        textarea.value = resolveTemplateContent(pr.content, serverName);
        updatePreview();
      });
      chipGroup.appendChild(b);
    }

    const actions = el('div', { className: 'motd-presets-actions' });
    if (currentSettings) {
      const saveCurBtn = el(
        'button',
        { type: 'button', className: 'btn btn-sm btn-ghost' },
        icon('plus', 12),
        t('config.motdSaveCurrentBtn'),
      );
      saveCurBtn.addEventListener('click', () => openTemplatesModal(textarea.value));
      const manageBtn = el(
        'button',
        { type: 'button', className: 'btn btn-sm' },
        icon('edit', 12),
        t('config.motdManageBtn'),
      );
      manageBtn.addEventListener('click', () => openTemplatesModal());
      actions.append(saveCurBtn, manageBtn);
    }
    presetRow.append(chipGroup, actions);
  }

  textarea.addEventListener('input', updatePreview);

  const iconBox = el('div', { className: 'motd-mc-icon' }, iconNode);
  const previewCard = el(
    'div',
    { className: 'motd-mc-preview' },
    iconBox,
    el(
      'div',
      { className: 'motd-mc-body' },
      el(
        'div',
        { className: 'motd-mc-top' },
        el('span', { className: 'motd-mc-name' }, serverName),
        el('span', { className: 'motd-mc-ping' }, `0/${maxPlayers || '20'} `, el('span', { style: 'color:#4ade80;' }, '▂▄▆█')),
      ),
      previewLines,
    ),
  );

  updatePreview();
  renderPresetRow();

  const wrap = el(
    'div',
    { className: 'motd-editor' },
    previewCard,
    toolbar,
    textarea,
    presetRow,
  );

  return {
    element: wrap,
    getPropertyValue: () => encodeMotdForProperties(textarea.value),
  };
}
