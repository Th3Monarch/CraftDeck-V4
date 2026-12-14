import { el } from '../utils/dom';

export interface ColorPickerOptions {
  value: string;          // Current #rrggbb hex (or empty for auto/default)
  fallbackHex: string;    // Visual fallback when value is empty (e.g. theme swatch)
  autoLabel: string;      // Text shown when value is empty (e.g. "Del tema")
  onChange: (hex: string) => void;
}

export interface ColorPickerHandle {
  element: HTMLElement;
  setValue: (hex: string) => void;
}

interface HSV {
  h: number; // 0..360
  s: number; // 0..1
  v: number; // 0..1
}

function clamp(n: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, n));
}

function hexToRgb(hex: string): [number, number, number] {
  const m = /^#?([0-9a-f]{6})$/i.exec((hex || '').trim());
  if (!m) return [34, 197, 94];
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function rgbToHex(r: number, g: number, b: number): string {
  return (
    '#' +
    [clamp(Math.round(r), 0, 255), clamp(Math.round(g), 0, 255), clamp(Math.round(b), 0, 255)]
      .map((c) => c.toString(16).padStart(2, '0'))
      .join('')
  );
}

function rgbToHsv(r: number, g: number, b: number): HSV {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const d = max - min;
  let h = 0;
  if (d !== 0) {
    if (max === rn) h = ((gn - bn) / d + (gn < bn ? 6 : 0)) * 60;
    else if (max === gn) h = ((bn - rn) / d + 2) * 60;
    else h = ((rn - gn) / d + 4) * 60;
  }
  const s = max === 0 ? 0 : d / max;
  return { h, s, v: max };
}

function hsvToRgb(h: number, s: number, v: number): [number, number, number] {
  const c = v * s;
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
  const m = v - c;
  let r1 = 0, g1 = 0, b1 = 0;
  if (h < 60) [r1, g1, b1] = [c, x, 0];
  else if (h < 120) [r1, g1, b1] = [x, c, 0];
  else if (h < 180) [r1, g1, b1] = [0, c, x];
  else if (h < 240) [r1, g1, b1] = [0, x, c];
  else if (h < 300) [r1, g1, b1] = [x, 0, c];
  else [r1, g1, b1] = [c, 0, x];
  return [
    Math.round((r1 + m) * 255),
    Math.round((g1 + m) * 255),
    Math.round((b1 + m) * 255),
  ];
}

// Keep only one color picker popover open at a time
let activeCloseFn: (() => void) | null = null;

export function closeActiveColorPicker(): void {
  if (activeCloseFn) {
    const fn = activeCloseFn;
    activeCloseFn = null;
    fn();
  }
}

export function createColorPicker(opts: ColorPickerOptions): ColorPickerHandle {
  let explicitHex = opts.value ? opts.value.toLowerCase() : '';
  let hsv: HSV = rgbToHsv(...hexToRgb(explicitHex || opts.fallbackHex));

  const swatchEl = el('span', { className: 'cp-trigger-swatch' });
  const labelEl = el('span', { className: 'cp-trigger-label' });
  const triggerBtn = el('button', { type: 'button', className: 'color-input-pill cp-trigger' }, swatchEl, labelEl);

  const syncTrigger = () => {
    const shown = explicitHex || opts.fallbackHex;
    swatchEl.style.background = shown;
    labelEl.textContent = explicitHex ? explicitHex.toUpperCase() : opts.autoLabel;
  };
  syncTrigger();

  let myClose: (() => void) | null = null;

  const openPopover = () => {
    if (activeCloseFn) {
      const prev = activeCloseFn;
      activeCloseFn = null;
      prev();
    }

    const pop = el('div', { className: 'cp-popover' });

    // 1. 2D Saturation/Value area
    const svBox = el('div', { className: 'cp-sv-box' });
    const svThumb = el('div', { className: 'cp-sv-thumb' });
    svBox.appendChild(svThumb);

    // 2. Hue bar
    const hueTrack = el('div', { className: 'cp-hue-track' });
    const hueThumb = el('div', { className: 'cp-hue-thumb' });
    hueTrack.appendChild(hueThumb);

    // 3. Preview dot + optional EyeDropper
    const previewDot = el('span', { className: 'cp-preview-dot' });
    const midRow = el('div', { className: 'cp-mid-row' });

    const EyeDropperCtor = (window as unknown as { EyeDropper?: new () => { open: () => Promise<{ sRGBHex: string }> } }).EyeDropper;
    if (EyeDropperCtor) {
      const dropBtn = el('button', { type: 'button', className: 'cp-drop-btn', title: 'Pipeta / Eyedropper' });
      dropBtn.innerHTML =
        '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 22l1-1h3l9-9"/><path d="M3 21v-3l9-9"/><path d="M15 6l3.4-3.4a2.1 2.1 0 1 1 3 3L18 9l.4.4a2.1 2.1 0 1 1-3 3l-3.8-3.8a2.1 2.1 0 1 1 3-3l.4.4z"/></svg>';
      dropBtn.addEventListener('click', async () => {
        try {
          const ed = new EyeDropperCtor();
          const res = await ed.open();
          if (res?.sRGBHex) {
            applyFromHex(res.sRGBHex, true);
          }
        } catch {
          // User canceled eyedropper
        }
      });
      midRow.appendChild(dropBtn);
    }
    midRow.append(previewDot, hueTrack);

    // 4. HEX + R/G/B inputs
    const hexInput = el('input', { type: 'text', className: 'cp-num-input cp-hex-input', maxlength: '7', spellcheck: false }) as HTMLInputElement;
    const rInput = el('input', { type: 'number', className: 'cp-num-input', min: '0', max: '255' }) as HTMLInputElement;
    const gInput = el('input', { type: 'number', className: 'cp-num-input', min: '0', max: '255' }) as HTMLInputElement;
    const bInput = el('input', { type: 'number', className: 'cp-num-input', min: '0', max: '255' }) as HTMLInputElement;

    const inputsRow = el(
      'div',
      { className: 'cp-inputs-grid' },
      el('div', { className: 'cp-input-col cp-hex-col' }, hexInput, el('span', { className: 'cp-input-lbl' }, 'HEX')),
      el('div', { className: 'cp-input-col' }, rInput, el('span', { className: 'cp-input-lbl' }, 'R')),
      el('div', { className: 'cp-input-col' }, gInput, el('span', { className: 'cp-input-lbl' }, 'G')),
      el('div', { className: 'cp-input-col' }, bInput, el('span', { className: 'cp-input-lbl' }, 'B')),
    );

    const syncUI = (skipTextFocus = false) => {
      const [r, g, b] = hsvToRgb(hsv.h, hsv.s, hsv.v);
      const hex = rgbToHex(r, g, b);
      const [hr, hg, hb] = hsvToRgb(hsv.h, 1, 1);

      svBox.style.backgroundColor = rgbToHex(hr, hg, hb);
      svThumb.style.left = `${(hsv.s * 100).toFixed(2)}%`;
      svThumb.style.top = `${((1 - hsv.v) * 100).toFixed(2)}%`;
      svThumb.style.backgroundColor = hex;

      hueThumb.style.left = `${((hsv.h / 360) * 100).toFixed(2)}%`;
      hueThumb.style.backgroundColor = rgbToHex(hr, hg, hb);
      previewDot.style.backgroundColor = hex;

      if (!skipTextFocus || document.activeElement !== hexInput) hexInput.value = hex.toUpperCase();
      if (!skipTextFocus || document.activeElement !== rInput) rInput.value = String(r);
      if (!skipTextFocus || document.activeElement !== gInput) gInput.value = String(g);
      if (!skipTextFocus || document.activeElement !== bInput) bInput.value = String(b);
    };

    const emitCurrent = () => {
      const [r, g, b] = hsvToRgb(hsv.h, hsv.s, hsv.v);
      explicitHex = rgbToHex(r, g, b);
      syncTrigger();
      opts.onChange(explicitHex);
    };

    const applyFromHex = (raw: string, notify: boolean) => {
      const clean = raw.trim().startsWith('#') ? raw.trim() : `#${raw.trim()}`;
      if (!/^#[0-9a-f]{6}$/i.test(clean)) return;
      hsv = rgbToHsv(...hexToRgb(clean));
      explicitHex = clean.toLowerCase();
      syncTrigger();
      syncUI(true);
      if (notify) opts.onChange(explicitHex);
    };

    const handleSVPointer = (e: PointerEvent) => {
      const rect = svBox.getBoundingClientRect();
      hsv.s = clamp((e.clientX - rect.left) / rect.width, 0, 1);
      hsv.v = clamp(1 - (e.clientY - rect.top) / rect.height, 0, 1);
      syncUI();
      emitCurrent();
    };
    svBox.addEventListener('pointerdown', (e) => {
      e.preventDefault();
      svBox.setPointerCapture(e.pointerId);
      handleSVPointer(e);
    });
    svBox.addEventListener('pointermove', (e) => {
      if (svBox.hasPointerCapture(e.pointerId)) handleSVPointer(e);
    });

    const handleHuePointer = (e: PointerEvent) => {
      const rect = hueTrack.getBoundingClientRect();
      hsv.h = clamp((e.clientX - rect.left) / rect.width, 0, 1) * 360;
      syncUI();
      emitCurrent();
    };
    hueTrack.addEventListener('pointerdown', (e) => {
      e.preventDefault();
      hueTrack.setPointerCapture(e.pointerId);
      handleHuePointer(e);
    });
    hueTrack.addEventListener('pointermove', (e) => {
      if (hueTrack.hasPointerCapture(e.pointerId)) handleHuePointer(e);
    });

    hexInput.addEventListener('input', () => applyFromHex(hexInput.value, true));
    const onRgbInput = () => {
      const r = clamp(Number(rInput.value) || 0, 0, 255);
      const g = clamp(Number(gInput.value) || 0, 0, 255);
      const b = clamp(Number(bInput.value) || 0, 0, 255);
      hsv = rgbToHsv(r, g, b);
      syncUI(true);
      emitCurrent();
    };
    rInput.addEventListener('input', onRgbInput);
    gInput.addEventListener('input', onRgbInput);
    bInput.addEventListener('input', onRgbInput);

    pop.append(svBox, midRow, inputsRow);
    document.body.appendChild(pop);
    syncUI();

    // Smart viewport positioning (works cleanly in windowed & fullscreen modes)
    const positionPopover = () => {
      const tr = triggerBtn.getBoundingClientRect();
      const pw = pop.offsetWidth || 268;
      const ph = pop.offsetHeight || 272;
      const margin = 10;
      let left = tr.left;
      if (left + pw > window.innerWidth - margin) {
        left = Math.max(margin, window.innerWidth - pw - margin);
      }
      let top = tr.bottom + 8;
      if (top + ph > window.innerHeight - margin) {
        top = Math.max(margin, tr.top - ph - 8);
      }
      pop.style.left = `${Math.round(left)}px`;
      pop.style.top = `${Math.round(top)}px`;
    };
    positionPopover();

    const close = () => {
      pop.remove();
      document.removeEventListener('pointerdown', onOutside, true);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', positionPopover);
      if (activeCloseFn === close) activeCloseFn = null;
      if (myClose === close) myClose = null;
    };

    const onOutside = (e: PointerEvent) => {
      const target = e.target as Node | null;
      if (target && (pop.contains(target) || triggerBtn.contains(target))) return;
      close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };

    // Defer outside listener one microtask so the opening click doesn't close immediately
    setTimeout(() => {
      document.addEventListener('pointerdown', onOutside, true);
    }, 0);
    document.addEventListener('keydown', onKey);
    window.addEventListener('resize', positionPopover);
    activeCloseFn = close;
    myClose = close;
  };

  triggerBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    if (myClose) {
      myClose();
      return;
    }
    openPopover();
  });

  return {
    element: triggerBtn,
    setValue: (hex: string) => {
      explicitHex = hex ? hex.toLowerCase() : '';
      hsv = rgbToHsv(...hexToRgb(explicitHex || opts.fallbackHex));
      syncTrigger();
    },
  };
}
