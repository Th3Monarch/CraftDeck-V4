import { OpenExternalURL } from '../../wailsjs/go/main/App';
import { el } from './dom';
import { icon, UIIconName } from './icons';

export interface SocialLinkItem {
  id: 'discord' | 'tiktok' | 'instagram' | 'youtube';
  label: string;
  url: string;
  icon: UIIconName;
}

export const SOCIAL_LINKS: SocialLinkItem[] = [
  { id: 'discord', label: 'Discord', url: 'https://dsc.gg/craftdeckv4', icon: 'discord' },
  { id: 'tiktok', label: 'TikTok', url: 'https://www.tiktok.com/@craftdeck.v4', icon: 'tiktok' },
  { id: 'instagram', label: 'Instagram', url: 'https://www.instagram.com/craftdeckv4/', icon: 'instagram' },
  { id: 'youtube', label: 'YouTube', url: 'https://www.youtube.com/@craftdeckv4', icon: 'youtube' },
];

export function buildSocialLinksRow(compact: boolean): HTMLElement {
  const row = el('div', { className: compact ? 'sidebar-social-row' : 'settings-social-row' });
  for (const item of SOCIAL_LINKS) {
    const btn = compact
      ? el(
          'button',
          {
            type: 'button',
            className: `social-icon-btn social-${item.id}`,
            title: item.label,
            'aria-label': item.label,
          },
          icon(item.icon, 14),
        )
      : el(
          'button',
          {
            type: 'button',
            className: `btn btn-sm settings-social-btn social-${item.id}`,
            title: item.url,
          },
          icon(item.icon, 14),
          item.label,
        );
    btn.addEventListener('click', () => {
      void OpenExternalURL(item.url);
    });
    row.appendChild(btn);
  }
  return row;
}

export function createDiscordAvatarEl(
  avatarUrl: string | undefined,
  fallbackName: string,
  size: number,
  accentColor?: number,
): HTMLElement {
  const wrap = el('div', {
    className: 'discord-avatar-wrap',
    style: `width:${size}px;height:${size}px;${accentColor ? `box-shadow:0 0 0 2px #${accentColor.toString(16).padStart(6, '0')};` : ''}`,
  });
  const useFallback = () => {
    wrap.textContent = '';
    wrap.style.boxShadow = '';
    wrap.appendChild(
      el(
        'span',
        { className: 'discord-avatar-fallback', style: `width:${size}px;height:${size}px;font-size:${Math.max(10, Math.round(size * 0.44))}px;` },
        (fallbackName || 'D').slice(0, 1).toUpperCase(),
      ),
    );
  };
  if (avatarUrl && avatarUrl.startsWith('https://cdn.discordapp.com/')) {
    const img = el('img', {
      src: avatarUrl,
      alt: fallbackName,
      className: 'discord-avatar-img',
      referrerpolicy: 'no-referrer',
    }) as HTMLImageElement;
    img.width = size;
    img.height = size;
    img.addEventListener('error', useFallback, { once: true });
    wrap.appendChild(img);
  } else {
    useFallback();
  }
  return wrap;
}

export function createAccountAvatarEl(
  avatarUrl: string | undefined,
  minecraftUuid: string | undefined,
  fallbackName: string,
  size: number,
): HTMLElement {
  const wrap = el('div', {
    className: 'discord-avatar-wrap',
    style: `width:${size}px;height:${size}px;`,
  });
  const useFallback = () => {
    wrap.textContent = '';
    wrap.appendChild(
      el(
        'span',
        { className: 'discord-avatar-fallback', style: `width:${size}px;height:${size}px;font-size:${Math.max(10, Math.round(size * 0.44))}px;` },
        (fallbackName || 'C').slice(0, 1).toUpperCase(),
      ),
    );
  };
  let safeSrc = '';
  let isMinecraftHead = false;
  const mcUuid = (minecraftUuid || '').trim();
  if (mcUuid && /^[0-9a-fA-F-]{32,36}$/.test(mcUuid)) {
    const px = size <= 32 ? 64 : 128;
    safeSrc = `https://mc-heads.net/avatar/${mcUuid.replace(/-/g, '')}/${px}`;
    isMinecraftHead = true;
  } else if (avatarUrl && avatarUrl.startsWith('https://')) {
    try {
      const u = new URL(avatarUrl);
      if (u.protocol === 'https:') {
        safeSrc = u.toString();
        const host = u.hostname.toLowerCase();
        if (
          host === 'mc-heads.net' || host.endsWith('.mc-heads.net') ||
          host === 'crafatar.com' || host.endsWith('.crafatar.com') ||
          host === 'minotar.net' || host.endsWith('.minotar.net') ||
          host === 'crafthead.net' || host.endsWith('.crafthead.net')
        ) {
          isMinecraftHead = true;
        }
      }
    } catch {
      safeSrc = '';
    }
  }
  if (isMinecraftHead) {
    wrap.classList.add('mc-head-avatar');
  }
  if (safeSrc) {
    const img = el('img', {
      src: safeSrc,
      alt: fallbackName,
      className: `discord-avatar-img${isMinecraftHead ? ' mc-head-img' : ''}`,
      referrerpolicy: 'no-referrer',
    }) as HTMLImageElement;
    img.width = size;
    img.height = size;
    img.addEventListener('error', useFallback, { once: true });
    wrap.appendChild(img);
  } else {
    useFallback();
  }
  return wrap;
}
