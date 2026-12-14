import { t } from '../i18n';
import { clearChildren, el } from '../utils/dom';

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

export interface MotdEditorHandle {
  element: HTMLElement;
  getPropertyValue: () => string;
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

export function createMotdEditor(
  initialRawProp: string,
  serverName: string,
  maxPlayers: string,
  iconNode: HTMLElement | SVGElement,
): MotdEditorHandle {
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

  const insertCode = (snippet: string) => {
    const start = textarea.selectionStart ?? textarea.value.length;
    const end = textarea.selectionEnd ?? textarea.value.length;
    const before = textarea.value.slice(0, start);
    const after = textarea.value.slice(end);
    textarea.value = before + snippet + after;
    const nextPos = start + snippet.length;
    textarea.focus();
    textarea.setSelectionRange(nextPos, nextPos);
    updatePreview();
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

  const presetRow = el('div', { className: 'motd-toolbar' });
  const presets = [
    { label: t('config.motdPresetClassic'), val: `§a§l${serverName} §8| §fMinecraft Server\n§7¡Únete a la aventura!` },
    { label: t('config.motdPresetNeon'), val: `§b§l✦ §d§l${serverName} §b§l✦\n§fSurvival §8· §eEventos §8· §aAmigos` },
    { label: t('config.motdPresetMaint'), val: `§c§l${serverName} §8- §6En mantenimiento\n§7Volvemos en unos minutos...` },
  ];
  presetRow.appendChild(el('span', { className: 'field-hint', style: 'margin-right:4px;' }, t('config.motdPresetsLabel')));
  for (const pr of presets) {
    const b = el('button', { type: 'button', className: 'btn btn-ghost btn-sm' }, pr.label);
    b.addEventListener('click', () => {
      textarea.value = pr.val;
      updatePreview();
    });
    presetRow.appendChild(b);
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
