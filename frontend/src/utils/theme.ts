import { model } from '../../wailsjs/go/models';

export interface ThemePresetMeta {
  id: string;
  swatch: string;
  bgSwatch: string;
  accentRgb: string;
}

export interface WallpaperPresetMeta {
  id: string;
  key: string;
  url: string;
  labelKey: string;
  accentHex: string;
}

export const WALLPAPER_PRESETS: WallpaperPresetMeta[] = [
  { id: 'emerald', key: 'preset:emerald', url: './wallpapers/emerald.webp', labelKey: 'settings.wpEmerald', accentHex: '#22c55e' },
  { id: 'amethyst', key: 'preset:amethyst', url: './wallpapers/amethyst.webp', labelKey: 'settings.wpAmethyst', accentHex: '#a855f7' },
  { id: 'crimson', key: 'preset:crimson', url: './wallpapers/crimson.webp', labelKey: 'settings.wpCrimson', accentHex: '#f43f5e' },
  { id: 'diamond', key: 'preset:diamond', url: './wallpapers/diamond.webp', labelKey: 'settings.wpDiamond', accentHex: '#06b6d4' },
  { id: 'netherite', key: 'preset:netherite', url: './wallpapers/netherite.webp', labelKey: 'settings.wpNetherite', accentHex: '#f59e0b' },
  { id: 'ender', key: 'preset:ender', url: './wallpapers/ender.webp', labelKey: 'settings.wpEnder', accentHex: '#8b5cf6' },
  { id: 'daylight', key: 'preset:daylight', url: './wallpapers/daylight.webp', labelKey: 'settings.wpDaylight', accentHex: '#0ea5e9' },
  { id: 'cyberpunk', key: 'preset:cyberpunk', url: './wallpapers/cyberpunk.webp', labelKey: 'settings.wpCyberpunk', accentHex: '#10b981' },
  { id: 'sakura', key: 'preset:sakura', url: './wallpapers/sakura.webp', labelKey: 'settings.wpSakura', accentHex: '#ec4899' },
  { id: 'topo', key: 'preset:topo', url: './wallpapers/topo.webp', labelKey: 'settings.wpTopo', accentHex: '#14b8a6' },
  { id: 'deepdark', key: 'preset:deepdark', url: './wallpapers/deepdark.webp', labelKey: 'settings.wpDeepdark', accentHex: '#06b6d4' },
  { id: 'aether', key: 'preset:aether', url: './wallpapers/aether.webp', labelKey: 'settings.wpAether', accentHex: '#38bdf8' },
  { id: 'lush', key: 'preset:lush', url: './wallpapers/lush.webp', labelKey: 'settings.wpLush', accentHex: '#4ade80' },
  { id: 'ocean', key: 'preset:ocean', url: './wallpapers/ocean.webp', labelKey: 'settings.wpOcean', accentHex: '#0284c7' },
  { id: 'volcano', key: 'preset:volcano', url: './wallpapers/volcano.webp', labelKey: 'settings.wpVolcano', accentHex: '#f97316' },
  { id: 'aurora', key: 'preset:aurora', url: './wallpapers/aurora.webp', labelKey: 'settings.wpAurora', accentHex: '#2dd4bf' },
  { id: 'desert', key: 'preset:desert', url: './wallpapers/desert.webp', labelKey: 'settings.wpDesert', accentHex: '#eab308' },
  { id: 'steampunk', key: 'preset:steampunk', url: './wallpapers/steampunk.webp', labelKey: 'settings.wpSteampunk', accentHex: '#d97706' },
  { id: 'medieval', key: 'preset:medieval', url: './wallpapers/medieval.webp', labelKey: 'settings.wpMedieval', accentHex: '#60a5fa' },
  { id: 'synthwave', key: 'preset:synthwave', url: './wallpapers/synthwave.webp', labelKey: 'settings.wpSynthwave', accentHex: '#ec4899' },
];

export function resolveWallpaperUrl(
  wallpaperFile: string | undefined,
  mediaMap: Record<string, string>,
): string {
  if (!wallpaperFile) return '';
  if (wallpaperFile.startsWith('preset:')) {
    const preset = WALLPAPER_PRESETS.find((w) => w.key === wallpaperFile);
    return preset ? preset.url : '';
  }
  return mediaMap[wallpaperFile] || '';
}

export const THEME_PRESETS: ThemePresetMeta[] = [
  { id: 'emerald', swatch: '#22c55e', bgSwatch: '#0d121a', accentRgb: '34, 197, 94' },
  { id: 'amethyst', swatch: '#a855f7', bgSwatch: '#110d1b', accentRgb: '168, 85, 247' },
  { id: 'redstone', swatch: '#f43f5e', bgSwatch: '#180c12', accentRgb: '244, 63, 94' },
  { id: 'diamond', swatch: '#06b6d4', bgSwatch: '#091520', accentRgb: '6, 182, 212' },
  { id: 'netherite', swatch: '#f59e0b', bgSwatch: '#14110e', accentRgb: '245, 158, 11' },
  { id: 'oled', swatch: '#22c55e', bgSwatch: '#000000', accentRgb: '34, 197, 94' },
  { id: 'light', swatch: '#16a34a', bgSwatch: '#f3f6fa', accentRgb: '22, 163, 74' },
];

export const ACCENT_SWATCHES = [
  '#22c55e',
  '#06b6d4',
  '#3b82f6',
  '#a855f7',
  '#ec4899',
  '#f43f5e',
  '#f97316',
  '#eab308',
];

function hexToRgb(hex: string): [number, number, number] | null {
  const m = /^#([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return null;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function clampByte(v: number): number {
  return Math.max(0, Math.min(255, Math.round(v)));
}

function rgbToHex(r: number, g: number, b: number): string {
  return (
    '#' +
    [clampByte(r), clampByte(g), clampByte(b)]
      .map((c) => c.toString(16).padStart(2, '0'))
      .join('')
  );
}

function mixRgb(a: [number, number, number], b: [number, number, number], t: number): [number, number, number] {
  return [
    a[0] + (b[0] - a[0]) * t,
    a[1] + (b[1] - a[1]) * t,
    a[2] + (b[2] - a[2]) * t,
  ];
}

// Compute WCAG relative luminance to pick readable button text color (#06120b vs #ffffff)
function relativeLuminance(r: number, g: number, b: number): number {
  const lin = [r, g, b].map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

// Cache extracted dominant colors for user-uploaded wallpaper data URLs
const extractedAccentCache = new Map<string, string>();
let extractSeq = 0;

function extractVibrantColorFromUrl(url: string, onDone: (hex: string) => void): void {
  const cached = extractedAccentCache.get(url);
  if (cached) {
    onDone(cached);
    return;
  }
  const img = new Image();
  img.crossOrigin = 'anonymous';
  img.onload = () => {
    try {
      const size = 32;
      const canvas = document.createElement('canvas');
      canvas.width = size;
      canvas.height = size;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.drawImage(img, 0, 0, size, size);
      const data = ctx.getImageData(0, 0, size, size).data;

      // Pick weighted average of vibrant pixels (good saturation + mid/high brightness)
      let wr = 0, wg = 0, wb = 0, wSum = 0;
      let bestScore = -1;
      let bestRgb: [number, number, number] = [34, 197, 94];

      for (let i = 0; i < data.length; i += 4) {
        const r = data[i], g = data[i + 1], b = data[i + 2], a = data[i + 3];
        if (a < 128) continue;
        const max = Math.max(r, g, b) / 255;
        const min = Math.min(r, g, b) / 255;
        const sat = max === 0 ? 0 : (max - min) / max;
        const score = sat * sat * (1 - Math.abs(max - 0.65));
        if (score > bestScore) {
          bestScore = score;
          bestRgb = [r, g, b];
        }
        if (sat > 0.28 && max > 0.25 && max < 0.96) {
          const w = score * 2 + 0.05;
          wr += r * w;
          wg += g * w;
          wb += b * w;
          wSum += w;
        }
      }

      const finalRgb: [number, number, number] =
        wSum > 0.2 ? [wr / wSum, wg / wSum, wb / wSum] : bestRgb;
      const hex = rgbToHex(...finalRgb);
      extractedAccentCache.set(url, hex);
      onDone(hex);
    } catch {
      // ignore canvas errors
    }
  };
  img.src = url;
}

export function getResolvedAccentPreviewHex(
  settings: model.AppSettings,
  mediaMap: Record<string, string>,
): string {
  const themeMeta = THEME_PRESETS.find((p) => p.id === (settings.theme || 'emerald')) || THEME_PRESETS[0];
  const raw = (settings.customAccent || '').trim().toLowerCase();
  if (raw === 'wallpaper') {
    const wpFile = settings.wallpaperFile || '';
    if (wpFile.startsWith('preset:')) {
      const p = WALLPAPER_PRESETS.find((w) => w.key === wpFile);
      if (p) return p.accentHex;
    } else if (wpFile) {
      const url = mediaMap[wpFile];
      if (url && extractedAccentCache.has(url)) {
        return extractedAccentCache.get(url)!;
      }
    }
    return themeMeta.swatch;
  }
  if (raw && hexToRgb(raw)) return raw;
  return themeMeta.swatch;
}

function applyAccentOverride(root: HTMLElement, theme: string, hex: string | null): void {
  const rgb = hex ? hexToRgb(hex) : null;
  if (rgb && hex) {
    const [r, g, b] = rgb;
    const bright = mixRgb(rgb, [255, 255, 255], theme === 'light' ? 0.0 : 0.28);
    const hover = mixRgb(rgb, [0, 0, 0], 0.16);
    const fg = relativeLuminance(r, g, b) > 0.36 ? '#06120b' : '#ffffff';

    root.style.setProperty('--accent', hex);
    root.style.setProperty('--accent-bright', theme === 'light' ? rgbToHex(...hover) : rgbToHex(...bright));
    root.style.setProperty('--accent-hover', rgbToHex(...hover));
    root.style.setProperty('--accent-rgb', `${r}, ${g}, ${b}`);
    root.style.setProperty('--accent-soft', `rgba(${r}, ${g}, ${b}, ${theme === 'light' ? 0.12 : 0.16})`);
    root.style.setProperty('--border-glow', `rgba(${r}, ${g}, ${b}, 0.48)`);
    root.style.setProperty('--accent-fg', fg);
  } else {
    root.style.removeProperty('--accent');
    root.style.removeProperty('--accent-bright');
    root.style.removeProperty('--accent-hover');
    root.style.removeProperty('--accent-rgb');
    root.style.removeProperty('--accent-soft');
    root.style.removeProperty('--border-glow');
    root.style.removeProperty('--accent-fg');
  }
}

export function applyAppearance(
  settings: model.AppSettings,
  mediaMap: Record<string, string>,
): void {
  const root = document.documentElement;
  const theme = settings.theme || 'emerald';
  root.dataset.theme = theme;
  root.dataset.corners = settings.cornerStyle || 'rounded';
  root.dataset.density = settings.density || 'comfortable';
  root.dataset.reduceMotion = settings.reduceMotion ? 'true' : 'false';

  const fontSize = Math.max(11, Math.min(18, settings.consoleFontSize || 13));
  root.style.setProperty('--console-font-size', `${fontSize}px`);

  // Accent resolution: "" (theme native) | "wallpaper" (match active wallpaper) | "#rrggbb" (manual)
  const myExtractSeq = ++extractSeq;
  const rawAccent = (settings.customAccent || '').trim().toLowerCase();
  const wpUrl = resolveWallpaperUrl(settings.wallpaperFile, mediaMap);

  if (rawAccent === 'wallpaper') {
    const wpFile = settings.wallpaperFile || '';
    if (wpFile.startsWith('preset:')) {
      const preset = WALLPAPER_PRESETS.find((w) => w.key === wpFile);
      applyAccentOverride(root, theme, preset ? preset.accentHex : null);
    } else if (wpUrl) {
      const cached = extractedAccentCache.get(wpUrl);
      applyAccentOverride(root, theme, cached || null);
      if (!cached) {
        extractVibrantColorFromUrl(wpUrl, (hex) => {
          if (myExtractSeq === extractSeq) {
            applyAccentOverride(root, theme, hex);
          }
        });
      }
    } else {
      // No wallpaper active -> cleanly fall back to active theme color
      applyAccentOverride(root, theme, null);
    }
  } else if (rawAccent && hexToRgb(rawAccent)) {
    applyAccentOverride(root, theme, rawAccent);
  } else {
    applyAccentOverride(root, theme, null);
  }

  // Responsive wallpaper layer (adapts cleanly to windowed/fullscreen & all 7 themes)
  const blur = Math.max(0, Math.min(24, settings.wallpaperBlur ?? 8));
  const opacityPct = Math.max(10, Math.min(85, settings.wallpaperOpacity ?? 30));

  let layer = document.getElementById('app-wallpaper-layer');
  const shell = document.querySelector('.shell');
  if (wpUrl && shell) {
    if (!layer) {
      layer = document.createElement('div');
      layer.id = 'app-wallpaper-layer';
      layer.className = 'app-wallpaper-layer';
      const imgDiv = document.createElement('div');
      imgDiv.className = 'app-wallpaper-img';
      const scrimDiv = document.createElement('div');
      scrimDiv.className = 'app-wallpaper-scrim';
      layer.append(imgDiv, scrimDiv);
      shell.prepend(layer);
    }
    const imgDiv = layer.querySelector('.app-wallpaper-img') as HTMLElement | null;
    if (imgDiv) {
      imgDiv.style.backgroundImage = `url("${wpUrl}")`;
      imgDiv.style.filter = blur > 0 ? `blur(${blur}px)` : 'none';
      imgDiv.style.opacity = String(opacityPct / 100);
    }
    root.dataset.hasWallpaper = 'true';
  } else {
    if (layer) layer.remove();
    delete root.dataset.hasWallpaper;
  }
}
