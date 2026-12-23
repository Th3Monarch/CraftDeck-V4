// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

import { InstallAppUpdate } from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes } from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

interface UpdateProgressPayload {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
}

/**
 * Renders inline Markdown subset (`code`, **bold**, *italic*) strictly via safe DOM nodes (zero innerHTML).
 * Bold and italic spans recurse so nested constructs like **`SHA256SUMS.txt`** render cleanly.
 */
function appendInlineMarkdown(parent: HTMLElement, text: string): void {
  const tokenRe = /(`[^`]+`|\*\*[\s\S]+?\*\*|(?<!\*)\*[^*\n]+\*(?!\*))/g;
  let lastIdx = 0;
  let match: RegExpExecArray | null;
  while ((match = tokenRe.exec(text)) !== null) {
    if (match.index > lastIdx) {
      parent.appendChild(document.createTextNode(text.slice(lastIdx, match.index)));
    }
    const raw = match[0];
    if (raw.startsWith('`') && raw.endsWith('`')) {
      parent.appendChild(el('code', { className: 'update-inline-code' }, raw.slice(1, -1)));
    } else if (raw.startsWith('**') && raw.endsWith('**')) {
      const strong = el('strong', {});
      appendInlineMarkdown(strong, raw.slice(2, -2));
      parent.appendChild(strong);
    } else if (raw.startsWith('*') && raw.endsWith('*')) {
      const em = el('em', {});
      appendInlineMarkdown(em, raw.slice(1, -1));
      parent.appendChild(em);
    }
    lastIdx = match.index + raw.length;
  }
  if (lastIdx < text.length) {
    parent.appendChild(document.createTextNode(text.slice(lastIdx)));
  }
}

/**
 * Removes trailing blank lines and strips the common leading indentation from a fenced code block.
 */
function dedentCodeBlock(lines: string[]): string {
  let end = lines.length;
  while (end > 0 && lines[end - 1].trim() === '') end--;
  const trimmedLines = lines.slice(0, end);
  let minIndent = Infinity;
  for (const line of trimmedLines) {
    if (line.trim() === '') continue;
    const match = /^[ \t]*/.exec(line);
    const indent = match ? match[0].length : 0;
    if (indent < minIndent) minIndent = indent;
  }
  if (!Number.isFinite(minIndent) || minIndent === 0) {
    return trimmedLines.join('\n');
  }
  return trimmedLines.map((line) => (line.trim() === '' ? '' : line.slice(minIndent))).join('\n');
}

/**
 * Renders release notes Markdown safely into DOM elements (headings, nested lists, code blocks, rules, paragraphs).
 */
function renderReleaseNotesDOM(container: HTMLElement, markdown: string): void {
  clearChildren(container);
  const text = (markdown || '').trim();
  if (!text) {
    container.appendChild(el('p', { className: 'field-hint' }, t('updateModal.noNotes')));
    return;
  }

  const lines = text.replace(/\r\n/g, '\n').split('\n');
  let inCode = false;
  let codeLines: string[] = [];
  let codeParent: HTMLElement | null = null;
  let listEl: HTMLUListElement | HTMLOListElement | null = null;
  let lastLi: HTMLLIElement | null = null;

  const flushList = () => {
    if (listEl) {
      container.appendChild(listEl);
      listEl = null;
      lastLi = null;
    }
  };

  for (const rawLine of lines) {
    const trimmed = rawLine.trim();

    if (trimmed.startsWith('```')) {
      if (!inCode) {
        inCode = true;
        codeLines = [];
        if (listEl && lastLi && /^\s+/.test(rawLine)) {
          codeParent = lastLi;
        } else {
          flushList();
          codeParent = container;
        }
      } else {
        inCode = false;
        (codeParent || container).appendChild(
          el('pre', { className: 'update-code-block' }, el('code', {}, dedentCodeBlock(codeLines))),
        );
        codeLines = [];
        codeParent = null;
      }
      continue;
    }
    if (inCode) {
      codeLines.push(rawLine);
      continue;
    }

    if (!trimmed) {
      flushList();
      continue;
    }
    if (/^-{3,}$/.test(trimmed) || /^\*{3,}$/.test(trimmed)) {
      flushList();
      container.appendChild(el('hr', { className: 'update-hr' }));
      continue;
    }

    const headingMatch = /^(#{1,3})\s+(.+)$/.exec(trimmed);
    if (headingMatch) {
      flushList();
      const level = headingMatch[1].length;
      const tag = level === 1 ? 'h3' : level === 2 ? 'h4' : 'h5';
      const h = el(tag, { className: `update-h${level}` });
      appendInlineMarkdown(h, headingMatch[2]);
      container.appendChild(h);
      continue;
    }

    const nestedBulletMatch = /^ {2,}[-*]\s+(.+)$/.exec(rawLine);
    if (nestedBulletMatch && listEl && lastLi) {
      let subList = lastLi.lastElementChild;
      if (!subList || !subList.classList.contains('update-sublist')) {
        subList = el('ul', { className: 'update-sublist' });
        lastLi.appendChild(subList);
      }
      const subLi = el('li', {});
      appendInlineMarkdown(subLi, nestedBulletMatch[1]);
      subList.appendChild(subLi);
      continue;
    }

    const bulletMatch = /^[-*]\s+(.+)$/.exec(trimmed);
    if (bulletMatch) {
      if (!listEl || listEl.tagName !== 'UL') {
        flushList();
        listEl = el('ul', { className: 'update-list' });
      }
      const li = el('li', {});
      appendInlineMarkdown(li, bulletMatch[1]);
      listEl.appendChild(li);
      lastLi = li;
      continue;
    }

    const numMatch = /^(\d+)\.\s+(.+)$/.exec(trimmed);
    if (numMatch) {
      if (!listEl || listEl.tagName !== 'OL') {
        flushList();
        const ol = el('ol', { className: 'update-list' });
        const startNum = parseInt(numMatch[1], 10);
        if (startNum > 1) ol.start = startNum;
        listEl = ol;
      }
      const li = el('li', {});
      appendInlineMarkdown(li, numMatch[2]);
      listEl.appendChild(li);
      lastLi = li;
      continue;
    }

    flushList();
    const p = el('p', { className: 'update-p' });
    appendInlineMarkdown(p, trimmed);
    container.appendChild(p);
  }
  flushList();
  if (inCode && codeLines.length > 0) {
    (codeParent || container).appendChild(
      el('pre', { className: 'update-code-block' }, el('code', {}, dedentCodeBlock(codeLines))),
    );
  }
}

function updateModeLabel(mode: string | undefined): string {
  switch (mode) {
    case 'portable':
      return t('updateModal.modePortable');
    case 'nsis':
      return t('updateModal.modeNsis');
    case 'appimage':
      return t('updateModal.modeAppImage');
    default:
      return t('updateModal.modeManual');
  }
}

export function openUpdateModal(
  info: model.AppUpdateInfo,
  onOpenRelease: (url: string) => void,
): void {
  document.getElementById('craftdeck-update-modal')?.remove();

  const backdrop = el('div', { id: 'craftdeck-update-modal', className: 'modal-backdrop' });
  let installing = false;

  const progressWrap = el('div', { className: 'progress-wrap update-progress-wrap' });
  progressWrap.style.display = 'none';
  const progressFill = el('div', { className: 'progress-fill' });
  const progressMsg = el('span', {}, '');
  const progressMeta = el('span', {}, '');
  progressWrap.append(
    el('div', { className: 'progress-track' }, progressFill),
    el('div', { className: 'progress-meta' }, progressMsg, progressMeta),
  );

  const errorBox = el('div', { className: 'alert alert-err' });
  errorBox.style.display = 'none';

  const installBtn = el(
    'button',
    { type: 'button', className: 'btn btn-primary' },
    icon(info.canAutoUpdate ? 'download' : 'globe', 14),
    info.canAutoUpdate
      ? t('updateModal.installBtn', { version: info.latestVersion })
      : t('updateModal.downloadManualBtn', { version: info.latestVersion }),
  ) as HTMLButtonElement;

  const unsub = EventsOn('app:update-progress', (p: UpdateProgressPayload) => {
    progressWrap.style.display = 'flex';
    progressMsg.textContent = p.message || t('updateModal.downloading');
    if (p.progress < 0) {
      progressFill.classList.add('indeterminate');
      progressMeta.textContent = '';
      installBtn.classList.remove('has-progress');
    } else {
      const pct = Math.max(0, Math.min(100, Math.round(p.progress * 100)));
      progressFill.classList.remove('indeterminate');
      progressFill.style.width = `${pct}%`;
      const parts = [`${pct}%`];
      if (p.total > 0) parts.push(`${formatBytes(p.downloaded)} / ${formatBytes(p.total)}`);
      progressMeta.textContent = parts.join(' · ');
      if (installing) {
        installBtn.classList.add('btn-loading', 'has-progress');
        installBtn.style.setProperty('--btn-progress', `${pct}%`);
      }
    }
  });

  const close = () => {
    if (installing) return;
    document.removeEventListener('keydown', onKey);
    unsub();
    backdrop.remove();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && !installing) close();
  };
  document.addEventListener('keydown', onKey);

  const notesBox = el('div', { className: 'update-notes-box' });
  renderReleaseNotesDOM(notesBox, info.releaseNotes || '');

  const badges = el(
    'div',
    { className: 'update-badges-row' },
    el('span', { className: 'badge badge-ok' }, updateModeLabel(info.updateMode)),
    info.checksumsUrl ? el('span', { className: 'badge badge-neutral' }, 'SHA-256') : null,
    info.isPrerelease || info.channel === 'beta'
      ? el('span', { className: 'badge badge-warn' }, 'BETA')
      : null,
  );

  const versionStrip = el(
    'div',
    { className: 'update-version-strip' },
    el(
      'div',
      { className: 'update-version-flow' },
      el('span', { className: 'update-ver-pill old' }, `v${info.currentVersion}`),
      el('span', { className: 'update-ver-arrow' }, '→'),
      el('span', { className: 'update-ver-pill new' }, `v${info.latestVersion}`),
    ),
    badges,
  );

  const closeBtn = el('button', { type: 'button', className: 'btn btn-ghost' }, t('updateModal.laterBtn')) as HTMLButtonElement;
  closeBtn.addEventListener('click', close);

  const closeX = el('button', { type: 'button', className: 'modal-close-icon', title: t('common.close') }, icon('close', 16)) as HTMLButtonElement;
  closeX.addEventListener('click', close);

  const githubBtn = el(
    'button',
    { type: 'button', className: 'btn btn-ghost btn-sm' },
    icon('globe', 13),
    t('updateModal.viewOnGithub'),
  );
  githubBtn.addEventListener('click', () => onOpenRelease(info.releaseUrl));

  installBtn.addEventListener('click', async () => {
    if (installing) return;
    if (!info.canAutoUpdate) {
      onOpenRelease(info.releaseUrl);
      return;
    }
    installing = true;
    errorBox.style.display = 'none';
    installBtn.disabled = true;
    installBtn.classList.add('btn-loading');
    installBtn.textContent = t('home.updatingBtn');
    closeBtn.disabled = true;
    closeX.disabled = true;
    progressWrap.style.display = 'flex';
    progressMsg.textContent = t('updateModal.downloading');
    showToast(t('home.updateStartedToast'), 'info', 4000);
    try {
      await InstallAppUpdate();
    } catch (err) {
      const msg = errorMessage(err);
      errorBox.textContent = msg;
      errorBox.style.display = 'flex';
      showToast(msg, 'error', 6000);
      installing = false;
      installBtn.disabled = false;
      installBtn.classList.remove('btn-loading', 'has-progress');
      installBtn.style.removeProperty('--btn-progress');
      clearChildren(installBtn);
      installBtn.append(icon('download', 14), document.createTextNode(t('updateModal.installBtn', { version: info.latestVersion })));
      closeBtn.disabled = false;
      closeX.disabled = false;
    }
  });

  const modal = el(
    'div',
    { className: 'modal modal-wide update-modal' },
    el(
      'div',
      { className: 'modal-header' },
      el('div', { className: 'modal-title' }, icon('sparkles', 16), t('updateModal.title')),
      closeX,
    ),
    el(
      'div',
      { className: 'modal-body update-modal-body' },
      versionStrip,
      info.canAutoUpdate
        ? el('div', { className: 'field-hint' }, t('updateModal.autoHint'))
        : null,
      el('div', { className: 'field-label' }, t('updateModal.notesHeading')),
      notesBox,
      errorBox,
      progressWrap,
    ),
    el(
      'div',
      { className: 'modal-footer modal-footer-split' },
      githubBtn,
      el('div', { className: 'input-row' }, closeBtn, installBtn),
    ),
  );

  backdrop.appendChild(modal);
  backdrop.addEventListener('mousedown', (e) => {
    if (e.target === backdrop && !installing) close();
  });
  document.body.appendChild(backdrop);
}
