// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

import { PickImageForIcon, PreviewConvertedIcon } from '../../wailsjs/go/main/App';
import { t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes } from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

export interface PendingIconSelection {
  srcPath: string;
  fitMode: 'cover' | 'contain';
  pixelArt: boolean;
  rotateDeg: number;
  flipH: boolean;
  flipV: boolean;
  previewDataUrl: string;
}

export interface IconConverterFlowOptions {
  mode: 'craftdeck' | 'minecraft';
  onConfirm: (selection: PendingIconSelection) => Promise<void> | void;
}

/**
 * Opens the OS file picker (PNG/JPG/WebP/GIF), inspects dimensions/format, and opens a live
 * converter modal showing resizing progress, framing modes (cover/contain), and pixel-art toggle.
 */
export async function openIconConverterFlow(opts: IconConverterFlowOptions): Promise<void> {
  let picked;
  try {
    picked = await PickImageForIcon();
  } catch (err) {
    showToast(errorMessage(err), 'error', 5000);
    return;
  }
  if (!picked || !picked.path) return;

  document.getElementById('craftdeck-icon-converter-modal')?.remove();

  const targetSize = opts.mode === 'minecraft' ? 64 : 256;
  const needsResize =
    picked.width !== targetSize ||
    picked.height !== targetSize ||
    (picked.format || '').toLowerCase() !== 'png';

  let fitMode: 'cover' | 'contain' = 'cover';
  let pixelArt = false;
  let rotateDeg = 0;
  let flipH = false;
  let flipV = false;
  let converting = true;
  let applying = false;
  let previewDataUrl = '';
  let outBytes = 0;
  let convErr = '';
  let seq = 0;

  const backdrop = el('div', { id: 'craftdeck-icon-converter-modal', className: 'modal-backdrop' });
  const stageEl = el('div', { className: 'icon-conv-stage' });
  const metaLine = el('div', { className: 'icon-conv-meta' });
  const errorBox = el('div', { className: 'alert alert-err' });
  errorBox.style.display = 'none';

  const applyBtn = el(
    'button',
    { type: 'button', className: 'btn btn-primary', disabled: true },
    icon('check', 14),
    t('iconConv.applyBtn'),
  ) as HTMLButtonElement;
  const cancelBtn = el('button', { type: 'button', className: 'btn btn-ghost' }, t('common.cancel')) as HTMLButtonElement;
  const closeX = el('button', { type: 'button', className: 'modal-close-icon', title: t('common.close') }, icon('close', 16)) as HTMLButtonElement;

  const close = () => {
    if (applying) return;
    document.removeEventListener('keydown', onKey);
    backdrop.remove();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && !applying) close();
  };
  document.addEventListener('keydown', onKey);
  cancelBtn.addEventListener('click', close);
  closeX.addEventListener('click', close);

  const renderStage = () => {
    clearChildren(stageEl);
    const mainBox = el('div', { className: 'icon-conv-checker icon-conv-preview-box' });
    if (previewDataUrl) {
      mainBox.appendChild(
        el('img', {
          src: previewDataUrl,
          alt: picked.fileName,
          className: `icon-conv-preview-img${pixelArt ? ' is-pixel-art' : ''}`,
        }),
      );
    } else {
      mainBox.appendChild(icon('image', 28));
    }

    const items: HTMLElement[] = [
      el(
        'div',
        { className: 'icon-conv-preview-col' },
        mainBox,
        el('span', { className: 'icon-conv-caption' }, `${targetSize}×${targetSize} PNG`),
      ),
    ];

    if (opts.mode === 'minecraft') {
      const box64 = el('div', { className: 'icon-conv-checker icon-conv-preview-64' });
      if (previewDataUrl) {
        box64.appendChild(
          el('img', {
            src: previewDataUrl,
            alt: '64x64',
            className: `icon-conv-img-64${pixelArt ? ' is-pixel-art' : ''}`,
          }),
        );
      } else {
        box64.appendChild(icon('image', 20));
      }
      items.push(
        el(
          'div',
          { className: 'icon-conv-preview-col' },
          box64,
          el('span', { className: 'icon-conv-caption' }, t('iconConv.actualSizeLabel')),
        ),
      );
    }

    stageEl.append(...items);

    if (converting) {
      stageEl.appendChild(
        el(
          'div',
          { className: 'icon-conv-wait' },
          el('span', { className: 'btn-spinner' }),
          el('span', {}, t('iconConv.resizingWait', { width: picked.width, height: picked.height, target: targetSize })),
        ),
      );
    }

    clearChildren(metaLine);
    metaLine.append(
      el('span', { className: 'icon-conv-file' }, picked.fileName),
      el(
        'span',
        { className: 'icon-conv-dims' },
        `${picked.width}×${picked.height} ${picked.format} → ${targetSize}×${targetSize} PNG${outBytes > 0 ? ` · ${formatBytes(outBytes)}` : ''}`,
      ),
    );

    if (convErr) {
      errorBox.textContent = convErr;
      errorBox.style.display = 'flex';
    } else {
      errorBox.style.display = 'none';
    }

    applyBtn.disabled = converting || applying || !previewDataUrl;
    cancelBtn.disabled = applying;
    closeX.disabled = applying;
  };

  const runPreview = async () => {
    const mySeq = ++seq;
    converting = true;
    convErr = '';
    renderStage();
    try {
      const res = await PreviewConvertedIcon(picked.path, targetSize, fitMode, pixelArt, rotateDeg, flipH, flipV);
      if (mySeq !== seq) return;
      previewDataUrl = res.dataUrl;
      outBytes = res.outBytes;
    } catch (err) {
      if (mySeq !== seq) return;
      convErr = errorMessage(err);
      previewDataUrl = '';
      outBytes = 0;
    } finally {
      if (mySeq === seq) {
        converting = false;
        renderStage();
      }
    }
  };

  const coverBtn = el(
    'button',
    { type: 'button', className: 'choice-card active' },
    el('span', {}, t('iconConv.fitCover')),
    el('span', { className: 'choice-sub' }, t('iconConv.fitCoverSub')),
  ) as HTMLButtonElement;
  const containBtn = el(
    'button',
    { type: 'button', className: 'choice-card' },
    el('span', {}, t('iconConv.fitContain')),
    el('span', { className: 'choice-sub' }, t('iconConv.fitContainSub')),
  ) as HTMLButtonElement;

  const setFit = (next: 'cover' | 'contain') => {
    if (fitMode === next || applying) return;
    fitMode = next;
    coverBtn.classList.toggle('active', fitMode === 'cover');
    containBtn.classList.toggle('active', fitMode === 'contain');
    void runPreview();
  };
  coverBtn.addEventListener('click', () => setFit('cover'));
  containBtn.addEventListener('click', () => setFit('contain'));

  const rotateLeftBtn = el(
    'button',
    { type: 'button', className: 'btn btn-sm icon-conv-transform-btn', title: t('iconConv.rotateLeft') },
    '↺ -90°',
  ) as HTMLButtonElement;
  const rotateRightBtn = el(
    'button',
    { type: 'button', className: 'btn btn-sm icon-conv-transform-btn', title: t('iconConv.rotateRight') },
    '↻ +90°',
  ) as HTMLButtonElement;
  const flipHBtn = el(
    'button',
    { type: 'button', className: 'btn btn-sm icon-conv-transform-btn', title: t('iconConv.flipH') },
    `⇆ ${t('iconConv.flipH')}`,
  ) as HTMLButtonElement;
  const flipVBtn = el(
    'button',
    { type: 'button', className: 'btn btn-sm icon-conv-transform-btn', title: t('iconConv.flipV') },
    `⇅ ${t('iconConv.flipV')}`,
  ) as HTMLButtonElement;
  const resetTransformBtn = el(
    'button',
    { type: 'button', className: 'btn btn-sm btn-ghost icon-conv-transform-btn', disabled: true },
    icon('refresh', 12),
    t('iconConv.resetTransform'),
  ) as HTMLButtonElement;
  const transformBtns = [rotateLeftBtn, rotateRightBtn, flipHBtn, flipVBtn, resetTransformBtn];

  const syncTransformUI = () => {
    flipHBtn.classList.toggle('active', flipH);
    flipVBtn.classList.toggle('active', flipV);
    resetTransformBtn.disabled = applying || (rotateDeg === 0 && !flipH && !flipV);
  };
  const setTransformDisabled = (disabled: boolean) => {
    for (const b of transformBtns) b.disabled = disabled;
    if (!disabled) syncTransformUI();
  };

  rotateLeftBtn.addEventListener('click', () => {
    if (applying) return;
    rotateDeg = (rotateDeg + 270) % 360;
    syncTransformUI();
    void runPreview();
  });
  rotateRightBtn.addEventListener('click', () => {
    if (applying) return;
    rotateDeg = (rotateDeg + 90) % 360;
    syncTransformUI();
    void runPreview();
  });
  flipHBtn.addEventListener('click', () => {
    if (applying) return;
    flipH = !flipH;
    syncTransformUI();
    void runPreview();
  });
  flipVBtn.addEventListener('click', () => {
    if (applying) return;
    flipV = !flipV;
    syncTransformUI();
    void runPreview();
  });
  resetTransformBtn.addEventListener('click', () => {
    if (applying || (rotateDeg === 0 && !flipH && !flipV)) return;
    rotateDeg = 0;
    flipH = false;
    flipV = false;
    syncTransformUI();
    void runPreview();
  });

  const transformBar = el(
    'div',
    { className: 'icon-conv-transform-bar' },
    rotateLeftBtn,
    rotateRightBtn,
    flipHBtn,
    flipVBtn,
    resetTransformBtn,
  );

  const pixelToggle = el('input', { type: 'checkbox' }) as HTMLInputElement;
  pixelToggle.addEventListener('change', () => {
    if (applying) {
      pixelToggle.checked = pixelArt;
      return;
    }
    pixelArt = pixelToggle.checked;
    void runPreview();
  });

  const pixelRow = el(
    'label',
    { className: 'toggle-row' },
    el(
      'div',
      { className: 'toggle-info' },
      el('span', { className: 'toggle-title' }, t('iconConv.pixelArtTitle')),
      el('span', { className: 'toggle-desc' }, t('iconConv.pixelArtDesc')),
    ),
    el('span', { className: 'switch' }, pixelToggle, el('span', { className: 'switch-track' })),
  );

  applyBtn.addEventListener('click', async () => {
    if (converting || applying || !previewDataUrl) return;
    applying = true;
    applyBtn.disabled = true;
    applyBtn.classList.add('btn-loading');
    applyBtn.textContent = t('iconConv.applyingBtn');
    coverBtn.disabled = true;
    containBtn.disabled = true;
    pixelToggle.disabled = true;
    setTransformDisabled(true);
    cancelBtn.disabled = true;
    closeX.disabled = true;
    try {
      await opts.onConfirm({
        srcPath: picked.path,
        fitMode,
        pixelArt,
        rotateDeg,
        flipH,
        flipV,
        previewDataUrl,
      });
      applying = false;
      close();
    } catch (err) {
      applying = false;
      convErr = errorMessage(err);
      showToast(convErr, 'error', 5500);
      coverBtn.disabled = false;
      containBtn.disabled = false;
      pixelToggle.disabled = false;
      setTransformDisabled(false);
      applyBtn.classList.remove('btn-loading');
      clearChildren(applyBtn);
      applyBtn.append(icon('check', 14), document.createTextNode(t('iconConv.applyBtn')));
      renderStage();
    }
  });

  const statusBanner = needsResize
    ? el(
        'div',
        { className: 'alert alert-warn' },
        icon('sparkles', 14),
        el(
          'span',
          {},
          t('iconConv.needsResizeBanner', {
            width: picked.width,
            height: picked.height,
            format: picked.format,
            target: targetSize,
          }),
        ),
      )
    : el(
        'div',
        { className: 'alert alert-ok' },
        icon('check', 14),
        el('span', {}, t('iconConv.exactMatchBanner', { target: targetSize })),
      );

  const modal = el(
    'div',
    { className: 'modal icon-conv-modal' },
    el(
      'div',
      { className: 'modal-header' },
      el(
        'div',
        { className: 'modal-title' },
        icon('image', 16),
        opts.mode === 'minecraft' ? t('iconConv.titleMinecraft') : t('iconConv.titleCraftDeck'),
      ),
      closeX,
    ),
    el(
      'div',
      { className: 'modal-body icon-conv-body' },
      statusBanner,
      stageEl,
      metaLine,
      transformBar,
      errorBox,
      el('div', { className: 'grid-2' }, coverBtn, containBtn),
      pixelRow,
    ),
    el('div', { className: 'modal-footer' }, cancelBtn, applyBtn),
  );

  backdrop.appendChild(modal);
  backdrop.addEventListener('mousedown', (e) => {
    if (e.target === backdrop && !applying) close();
  });
  document.body.appendChild(backdrop);

  void runPreview();
}
