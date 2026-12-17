import { t } from '../i18n';

// Safe DOM helpers — avoids raw innerHTML interpolation of untrusted text (XSS-safe).

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs?: Record<string, string | boolean | undefined>,
  ...children: (Node | string | number | null | undefined)[]
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === false) continue;
      if (k === 'className' || k === 'class') {
        node.className = String(v);
      } else if (v === true) {
        node.setAttribute(k, '');
      } else {
        node.setAttribute(k, String(v));
      }
    }
  }
  for (const child of children) {
    if (child === null || child === undefined) continue;
    if (typeof child === 'string' || typeof child === 'number') {
      node.appendChild(document.createTextNode(String(child)));
    } else {
      node.appendChild(child);
    }
  }
  return node;
}

export function clearChildren(parent: HTMLElement): void {
  while (parent.firstChild) {
    parent.removeChild(parent.firstChild);
  }
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

export function formatSpeed(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '';
  return `${formatBytes(bps)}/s`;
}

export function formatMemoryMB(mb: number): string {
  if (mb >= 1024) {
    const gb = mb / 1024;
    return Number.isInteger(gb) ? `${gb} GB` : `${gb.toFixed(1)} GB`;
  }
  return `${Math.round(mb)} MB`;
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    return ok;
  }
}

export interface ServerTypeMeta {
  label: string;
  tag: string;
  category: 'plugins' | 'mods' | 'vanilla';
  desc: string;
  colorClass: string;
  accentHex: string;
}

export function isPluginServerType(typeKey: string): boolean {
  return typeKey === 'papermc' || typeKey === 'purpur' || typeKey === 'folia' || typeKey === 'spigot';
}

export function supportsGeyserCrossplay(typeKey: string): boolean {
  return isPluginServerType(typeKey) || typeKey === 'arclight' || typeKey === 'mohist';
}

export function getServerTypeMeta(typeKey: string): ServerTypeMeta {
  switch (typeKey) {
    case 'papermc':
      return {
        label: 'PaperMC',
        tag: t('loaders.papermc.tag'),
        category: 'plugins',
        desc: t('loaders.papermc.desc'),
        colorClass: 'badge-paper',
        accentHex: '#3b82f6',
      };
    case 'purpur':
      return {
        label: 'Purpur',
        tag: t('loaders.purpur.tag'),
        category: 'plugins',
        desc: t('loaders.purpur.desc'),
        colorClass: 'badge-purpur',
        accentHex: '#a855f7',
      };
    case 'folia':
      return {
        label: 'Folia',
        tag: t('loaders.folia.tag'),
        category: 'plugins',
        desc: t('loaders.folia.desc'),
        colorClass: 'badge-folia',
        accentHex: '#10b981',
      };
    case 'spigot':
      return {
        label: 'Spigot',
        tag: t('loaders.spigot.tag'),
        category: 'plugins',
        desc: t('loaders.spigot.desc'),
        colorClass: 'badge-spigot',
        accentHex: '#eab308',
      };
    case 'fabric':
      return {
        label: 'Fabric',
        tag: t('loaders.fabric.tag'),
        category: 'mods',
        desc: t('loaders.fabric.desc'),
        colorClass: 'badge-fabric',
        accentHex: '#f59e0b',
      };
    case 'quilt':
      return {
        label: 'Quilt',
        tag: t('loaders.quilt.tag'),
        category: 'mods',
        desc: t('loaders.quilt.desc'),
        colorClass: 'badge-quilt',
        accentHex: '#c084fc',
      };
    case 'neoforge':
      return {
        label: 'NeoForge',
        tag: t('loaders.neoforge.tag'),
        category: 'mods',
        desc: t('loaders.neoforge.desc'),
        colorClass: 'badge-neoforge',
        accentHex: '#f97316',
      };
    case 'forge':
      return {
        label: 'Forge',
        tag: t('loaders.forge.tag'),
        category: 'mods',
        desc: t('loaders.forge.desc'),
        colorClass: 'badge-forge',
        accentHex: '#818cf8',
      };
    case 'arclight':
      return {
        label: 'Arclight',
        tag: t('loaders.arclight.tag'),
        category: 'mods',
        desc: t('loaders.arclight.desc'),
        colorClass: 'badge-arclight',
        accentHex: '#06b6d4',
      };
    case 'mohist':
      return {
        label: 'Mohist',
        tag: t('loaders.mohist.tag'),
        category: 'mods',
        desc: t('loaders.mohist.desc'),
        colorClass: 'badge-mohist',
        accentHex: '#f43f5e',
      };
    case 'vanilla':
      return {
        label: 'Vanilla',
        tag: t('loaders.vanilla.tag'),
        category: 'vanilla',
        desc: t('loaders.vanilla.desc'),
        colorClass: 'badge-vanilla',
        accentHex: '#22c55e',
      };
    default:
      return {
        label: t('loaders.unknown.label'),
        tag: t('loaders.unknown.tag'),
        category: 'vanilla',
        desc: t('loaders.unknown.desc'),
        colorClass: 'badge-vanilla',
        accentHex: '#22c55e',
      };
  }
}

export function errorMessage(err: unknown): string {
  if (typeof err === 'string') return err;
  if (err && typeof err === 'object' && 'message' in err) {
    return String((err as { message: unknown }).message);
  }
  return t('common.unexpectedError');
}

export function safeRemoteIconUrl(raw?: string): string {
  if (!raw) return '';
  try {
    const u = new URL(raw);
    return u.protocol === 'https:' ? u.toString() : '';
  } catch {
    return '';
  }
}

export function safeExternalUrl(raw?: string): string {
  if (!raw) return '';
  try {
    const u = new URL(raw);
    return u.protocol === 'https:' || u.protocol === 'http:' ? u.toString() : '';
  } catch {
    return '';
  }
}

export interface LiveSearchOptions {
  value: string;
  placeholder: string;
  clearTitle: string;
  searchLabel: string;
  searchIcon: Node;
  debounceMs?: number;
  onValueChange: (val: string) => void;
  onSearch: (trimmedQuery: string) => void;
}

export interface LiveSearchControls {
  row: HTMLElement;
  input: HTMLInputElement;
  clearBtn: HTMLButtonElement;
  searchBtn: HTMLButtonElement;
  setBusy: (busy: boolean) => void;
  cancelDebounce: () => void;
}

export function createLiveSearchControls(opts: LiveSearchOptions): LiveSearchControls {
  let timer: number | null = null;
  const delay = opts.debounceMs ?? 350;

  const cancelDebounce = () => {
    if (timer !== null) {
      window.clearTimeout(timer);
      timer = null;
    }
  };

  const input = el('input', {
    type: 'text',
    className: 'input',
    value: opts.value,
    placeholder: opts.placeholder,
  }) as HTMLInputElement;

  const clearBtn = el(
    'button',
    {
      type: 'button',
      className: 'btn btn-ghost btn-sm',
      title: opts.clearTitle,
      hidden: !opts.value.trim(),
    },
    '×',
  ) as HTMLButtonElement;

  const searchBtn = el(
    'button',
    { type: 'button', className: 'btn btn-primary btn-sm' },
    opts.searchIcon,
    opts.searchLabel,
  ) as HTMLButtonElement;

  const triggerImmediate = () => {
    cancelDebounce();
    opts.onSearch(input.value.trim());
  };

  input.addEventListener('input', () => {
    const val = input.value;
    opts.onValueChange(val);
    clearBtn.hidden = !val.trim();
    cancelDebounce();
    timer = window.setTimeout(() => {
      timer = null;
      opts.onSearch(input.value.trim());
    }, delay);
  });

  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      triggerImmediate();
    }
  });

  clearBtn.addEventListener('click', () => {
    cancelDebounce();
    input.value = '';
    opts.onValueChange('');
    clearBtn.hidden = true;
    input.focus();
    opts.onSearch('');
  });

  searchBtn.addEventListener('click', triggerImmediate);

  const row = el('div', { className: 'input-row' }, input, clearBtn, searchBtn);

  return {
    row,
    input,
    clearBtn,
    searchBtn,
    setBusy: (busy: boolean) => {
      searchBtn.disabled = busy;
    },
    cancelDebounce,
  };
}
