// Custom offline SVG icons, Minecraft-inspired server emblems, blocky player avatars, and live SVG sparklines.

function parseSVG(markup: string, className = ''): SVGElement {
  const tpl = document.createElement('template');
  tpl.innerHTML = markup.trim();
  const svg = tpl.content.firstElementChild as SVGElement;
  if (className) {
    svg.setAttribute('class', `${svg.getAttribute('class') || ''} ${className}`.trim());
  }
  return svg;
}

export type ServerIconKey =
  | 'grass'
  | 'emerald'
  | 'nether'
  | 'anvil'
  | 'spark'
  | 'fabric'
  | 'sword'
  | 'compass';

export const SERVER_ICONS: Array<{ key: ServerIconKey; label: string }> = [
  { key: 'grass', label: 'Césped' },
  { key: 'emerald', label: 'Esmeralda' },
  { key: 'nether', label: 'Portal' },
  { key: 'fabric', label: 'Fabric' },
  { key: 'spark', label: 'Chispa' },
  { key: 'anvil', label: 'Yunque' },
  { key: 'sword', label: 'Espada' },
  { key: 'compass', label: 'Brújula' },
];

export function defaultIconForType(serverType: string): ServerIconKey {
  switch (serverType) {
    case 'papermc':
      return 'emerald';
    case 'purpur':
      return 'nether';
    case 'fabric':
      return 'fabric';
    case 'neoforge':
      return 'spark';
    case 'forge':
      return 'anvil';
    default:
      return 'grass';
  }
}

export function createServerEmblem(iconKey: string | undefined, serverType: string, size = 40): SVGElement {
  const key = (iconKey || defaultIconForType(serverType)) as ServerIconKey;
  const s = String(size);

  const svgs: Record<ServerIconKey, string> = {
    grass: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_grass_bg)"/>
      <polygon points="24,10 38,17.5 24,25 10,17.5" fill="#4ADE80"/>
      <polygon points="10,17.5 24,25 24,38 10,30.5" fill="#7C5438"/>
      <polygon points="38,17.5 24,25 24,38 38,30.5" fill="#5E3E28"/>
      <polygon points="10,17.5 24,25 24,29.5 10,22" fill="#22C55E"/>
      <polygon points="38,17.5 24,25 24,29.5 38,22" fill="#16A34A"/>
      <defs><linearGradient id="g_grass_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#132A1E"/><stop offset="1" stop-color="#0C1712"/></linearGradient></defs>
    </svg>`,
    emerald: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_em_bg)"/>
      <polygon points="24,8 35,16 35,32 24,40 13,32 13,16" fill="#10B981"/>
      <polygon points="24,8 35,16 24,22 13,16" fill="#6EE7B7"/>
      <polygon points="24,22 35,16 35,32 24,40" fill="#059669"/>
      <polygon points="24,14 30,19 24,33 18,19" fill="#A7F3D0" opacity="0.45"/>
      <defs><linearGradient id="g_em_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#0E2925"/><stop offset="1" stop-color="#0A1622"/></linearGradient></defs>
    </svg>`,
    nether: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_nt_bg)"/>
      <rect x="12" y="9" width="24" height="30" rx="4" stroke="#3B2054" stroke-width="4" fill="#9333EA"/>
      <rect x="16" y="13" width="16" height="22" rx="2" fill="url(#g_nt_in)"/>
      <circle cx="22" cy="21" r="2.2" fill="#F3E8FF" opacity="0.8"/>
      <circle cx="27" cy="27" r="1.6" fill="#F3E8FF" opacity="0.65"/>
      <defs>
        <linearGradient id="g_nt_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#221338"/><stop offset="1" stop-color="#110B1F"/></linearGradient>
        <linearGradient id="g_nt_in" x1="16" y1="13" x2="32" y2="35"><stop stop-color="#C084FC"/><stop offset="1" stop-color="#7E22CE"/></linearGradient>
      </defs>
    </svg>`,
    fabric: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_fb_bg)"/>
      <path d="M15 13C15 11.3 16.3 10 18 10H31C32.7 10 34 11.3 34 13V33C34 35.2 32.2 37 30 37H14C12.9 37 12 36.1 12 35C12 33.9 12.9 33 14 33H15V13Z" fill="#FDE68A"/>
      <path d="M18 17H30M18 22H28M18 27H25" stroke="#B45309" stroke-width="2.6" stroke-linecap="round"/>
      <rect x="14" y="32" width="18" height="5" rx="2.5" fill="#F59E0B"/>
      <defs><linearGradient id="g_fb_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#2C2111"/><stop offset="1" stop-color="#16110B"/></linearGradient></defs>
    </svg>`,
    spark: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_sp_bg)"/>
      <path d="M26 9L13 26H23L21 39L35 21H25L26 9Z" fill="url(#g_sp_bolt)"/>
      <defs>
        <linearGradient id="g_sp_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#301A0F"/><stop offset="1" stop-color="#160D09"/></linearGradient>
        <linearGradient id="g_sp_bolt" x1="13" y1="9" x2="35" y2="39"><stop stop-color="#FDBA74"/><stop offset="1" stop-color="#F97316"/></linearGradient>
      </defs>
    </svg>`,
    anvil: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_an_bg)"/>
      <path d="M10 16H38V21C38 24 35 26 31 26H28V31H34V36H14V31H20V26H17C13 26 10 24 10 21V16Z" fill="#94A3B8"/>
      <rect x="10" y="16" width="28" height="4" rx="1" fill="#CBD5E1"/>
      <defs><linearGradient id="g_an_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#1E243C"/><stop offset="1" stop-color="#0E1320"/></linearGradient></defs>
    </svg>`,
    sword: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_sw_bg)"/>
      <path d="M34 11L37 14L22 29L19 26L34 11Z" fill="#38BDF8"/>
      <path d="M34 11L37 11V14L34 11Z" fill="#BAE6FD"/>
      <path d="M15 23L25 33L22.5 35.5L12.5 25.5L15 23Z" fill="#0284C7"/>
      <path d="M17 31L12 36" stroke="#D97706" stroke-width="4" stroke-linecap="round"/>
      <defs><linearGradient id="g_sw_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#0E2538"/><stop offset="1" stop-color="#0A131E"/></linearGradient></defs>
    </svg>`,
    compass: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_cp_bg)"/>
      <circle cx="24" cy="24" r="13" stroke="#64748B" stroke-width="3" fill="#0F172A"/>
      <polygon points="24,14 28,24 24,26 20,24" fill="#EF4444"/>
      <polygon points="24,34 28,24 24,22 20,24" fill="#E2E8F0"/>
      <circle cx="24" cy="24" r="2.2" fill="#0F172A"/>
      <defs><linearGradient id="g_cp_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#1A2635"/><stop offset="1" stop-color="#0C1119"/></linearGradient></defs>
    </svg>`,
  };

  return parseSVG(svgs[key] || svgs.grass, 'emblem-svg');
}

export type UIIconName =
  | 'home'
  | 'plus'
  | 'import'
  | 'play'
  | 'stop'
  | 'restart'
  | 'bolt'
  | 'folder'
  | 'copy'
  | 'check'
  | 'terminal'
  | 'sliders'
  | 'users'
  | 'archive'
  | 'sun'
  | 'moon'
  | 'cloud'
  | 'save'
  | 'trash'
  | 'search'
  | 'refresh'
  | 'cpu'
  | 'ram'
  | 'sparkles'
  | 'palette'
  | 'package'
  | 'globe'
  | 'settings'
  | 'file'
  | 'download'
  | 'bell'
  | 'wrench';

const UI_PATHS: Record<UIIconName, string> = {
  home: '<path d="M3 10.5L12 3l9 7.5V20a1 1 0 0 1-1 1h-5.5v-6.5h-5V21H4a1 1 0 0 1-1-1v-9.5z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  import: '<path d="M12 3v12m0 0l-4-4m4 4l4-4M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>',
  play: '<polygon points="6,4 20,12 6,20" fill="currentColor" stroke="none"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" stroke="none"/>',
  restart: '<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8m0-5v5h-5"/>',
  bolt: '<polygon points="13,2 4,14 11,14 10,22 20,10 13,10"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z"/>',
  copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  check: '<path d="M20 6L9 17l-5-5"/>',
  terminal: '<polyline points="4,17 10,11 4,5"/><line x1="12" y1="19" x2="20" y2="19"/>',
  sliders: '<line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/>',
  users: '<path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>',
  archive: '<rect x="2" y="4" width="20" height="5" rx="1"/><path d="M4 9v10a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9M10 13h4"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32l1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32l1.41-1.41"/>',
  moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
  cloud: '<path d="M18 10h-1.26A8 8 0 1 0 9 20h9a5 5 0 0 0 0-10z"/>',
  save: '<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><polyline points="17,21 17,13 7,13 7,21"/><polyline points="7,3 7,8 15,8"/>',
  trash: '<polyline points="3,6 5,6 21,6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6m3 0V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/>',
  search: '<circle cx="11" cy="11" r="7"/><line x1="21" y1="21" x2="16.65" y2="16.65"/>',
  refresh: '<polyline points="23,4 23,10 17,10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/>',
  cpu: '<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1v3m6-3v3M9 20v3m6-3v3M20 9h3m-3 5h3M1 9h3m-3 5h3"/>',
  ram: '<rect x="2" y="7" width="20" height="10" rx="2"/><path d="M6 17v3m4-3v3m4-3v3m4-3v3M7 11h2m4 0h4"/>',
  sparkles: '<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z"/><path d="M19 16l.9 2.1L22 19l-2.1.9L19 22l-.9-2.1L16 19l2.1-.9L19 16z"/>',
  palette: '<circle cx="12" cy="12" r="9"/><circle cx="9" cy="10" r="1.2" fill="currentColor"/><circle cx="13" cy="8.5" r="1.2" fill="currentColor"/><circle cx="16" cy="11.5" r="1.2" fill="currentColor"/><circle cx="10.5" cy="15" r="1.2" fill="currentColor"/>',
  package: '<path d="M12 2l9 4.9v10.2L12 22l-9-4.9V6.9L12 2z"/><path d="M12 22V12"/><path d="M21 6.9L12 12 3 6.9"/>',
  globe: '<circle cx="12" cy="12" r="10"/><line x1="2" y1="12" x2="22" y2="12"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>',
  file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14,2 14,8 20,8"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7,10 12,15 17,10"/><line x1="12" y1="15" x2="12" y2="3"/>',
  bell: '<path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/>',
  wrench: '<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/>',
};

export function icon(name: UIIconName, size = 15): SVGElement {
  return parseSVG(
    `<svg viewBox="0 0 24 24" width="${size}" height="${size}" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${UI_PATHS[name]}</svg>`,
    'ui-icon',
  );
}

// Deterministic Minecraft-style blocky face avatar for player names (100% offline, zero external API calls)
export function createPlayerAvatar(name: string, size = 28): SVGElement {
  let hash = 0;
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
  }
  const palettes = [
    ['#34D399', '#065F46', '#ECFDF5'],
    ['#60A5FA', '#1E3A8A', '#EFF6FF'],
    ['#C084FC', '#581C87', '#FAF5FF'],
    ['#FBBF24', '#78350F', '#FFFBEB'],
    ['#FB7185', '#881337', '#FFF1F2'],
    ['#2DD4BF', '#115E59', '#F0FDFA'],
  ];
  const [skin, hair, eye] = palettes[hash % palettes.length];
  return parseSVG(
    `<svg viewBox="0 0 32 32" width="${size}" height="${size}" class="player-avatar">
      <rect width="32" height="32" rx="6" fill="${skin}"/>
      <rect x="0" y="0" width="32" height="9" rx="4" fill="${hair}"/>
      <rect x="0" y="6" width="5" height="6" fill="${hair}"/>
      <rect x="27" y="6" width="5" height="6" fill="${hair}"/>
      <rect x="7" y="14" width="6" height="4" fill="${eye}"/>
      <rect x="19" y="14" width="6" height="4" fill="${eye}"/>
      <rect x="10" y="15" width="3" height="3" fill="#0F172A"/>
      <rect x="19" y="15" width="3" height="3" fill="#0F172A"/>
      <rect x="12" y="22" width="8" height="3" rx="1" fill="${hair}" opacity="0.85"/>
    </svg>`,
  );
}

// Smooth Pterodactyl-style area sparkline SVG for live RAM / CPU monitoring
export function createSparklineSVG(
  samples: number[],
  maxVal: number,
  strokeColor: string,
  gradId: string,
): SVGElement {
  const w = 180;
  const h = 42;
  const safeMax = maxVal > 0 ? maxVal : 100;
  const pts = samples.length >= 2 ? samples : [0, 0];

  const coords = pts.map((v, idx) => {
    const x = (idx / (pts.length - 1)) * w;
    const clamped = Math.max(0, Math.min(safeMax, v));
    const y = h - 4 - (clamped / safeMax) * (h - 10);
    return { x: Number(x.toFixed(1)), y: Number(y.toFixed(1)) };
  });

  const linePath = coords.map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x},${p.y}`).join(' ');
  const areaPath = `${linePath} L${w},${h} L0,${h} Z`;

  return parseSVG(
    `<svg viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" class="sparkline-svg">
      <defs>
        <linearGradient id="${gradId}" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color="${strokeColor}" stop-opacity="0.32"/>
          <stop offset="100%" stop-color="${strokeColor}" stop-opacity="0.0"/>
        </linearGradient>
      </defs>
      <path d="${areaPath}" fill="url(#${gradId})"/>
      <path d="${linePath}" fill="none" stroke="${strokeColor}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>`,
  );
}
