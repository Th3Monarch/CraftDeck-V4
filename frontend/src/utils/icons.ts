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
  | 'papermc'
  | 'purpur'
  | 'folia'
  | 'spigot'
  | 'fabric'
  | 'quilt'
  | 'spark'
  | 'anvil'
  | 'arclight'
  | 'mohist'
  | 'grass'
  | 'nb_cube3d'
  | 'nb_forest'
  | 'nb_amethyst'
  | 'nb_crimson'
  | 'nb_glacier'
  | 'nb_sakura'
  | 'nb_cyberpunk'
  | 'nb_deepdark'
  | 'nb_aether'
  | 'nb_lush'
  | 'nb_ocean'
  | 'nb_volcano'
  | 'nb_aurora'
  | 'nb_desert'
  | 'nb_steampunk'
  | 'nb_medieval'
  | 'nb_synthwave'
  | 'emerald'
  | 'nether'
  | 'sword'
  | 'compass'
  | 'crown'
  | 'heart'
  | 'skyblock'
  | 'dragon';

export const SERVER_ICONS: Array<{ key: ServerIconKey; label: string }> = [
  // Engine & loader dedicated icons (Nano Banana 3D + bespoke emblems)
  { key: 'papermc', label: 'PaperMC' },
  { key: 'purpur', label: 'Purpur' },
  { key: 'folia', label: 'Folia' },
  { key: 'spigot', label: 'Spigot' },
  { key: 'fabric', label: 'Fabric' },
  { key: 'quilt', label: 'Quilt' },
  { key: 'spark', label: 'NeoForge' },
  { key: 'anvil', label: 'Forge' },
  { key: 'arclight', label: 'Arclight' },
  { key: 'mohist', label: 'Mohist' },
  { key: 'grass', label: 'Césped' },
  // Nano Banana 3D scenic & studio art icons
  { key: 'nb_cube3d', label: 'CraftDeck 3D' },
  { key: 'nb_forest', label: 'Bosque' },
  { key: 'nb_amethyst', label: 'Amatista' },
  { key: 'nb_crimson', label: 'Nether' },
  { key: 'nb_glacier', label: 'Glaciar' },
  { key: 'nb_sakura', label: 'Sakura' },
  { key: 'nb_cyberpunk', label: 'Neón' },
  { key: 'nb_deepdark', label: 'Abismo' },
  { key: 'nb_aether', label: 'Éter' },
  { key: 'nb_lush', label: 'Frondosa' },
  { key: 'nb_ocean', label: 'Abisal' },
  { key: 'nb_volcano', label: 'Volcán' },
  { key: 'nb_aurora', label: 'Aurora' },
  { key: 'nb_desert', label: 'Oasis' },
  { key: 'nb_steampunk', label: 'Vapor' },
  { key: 'nb_medieval', label: 'Fortaleza' },
  { key: 'nb_synthwave', label: 'Synth' },
  // Classic & thematic icons
  { key: 'emerald', label: 'Esmeralda' },
  { key: 'nether', label: 'Portal' },
  { key: 'sword', label: 'Espada' },
  { key: 'compass', label: 'Brújula' },
  { key: 'crown', label: 'Corona' },
  { key: 'heart', label: 'Hardcore' },
  { key: 'skyblock', label: 'Skyblock' },
  { key: 'dragon', label: 'Dragón' },
];

const BUNDLED_IMAGE_ICONS: Partial<Record<ServerIconKey, string>> = {
  papermc: './icons/loader_papermc.webp',
  purpur: './icons/loader_purpur.webp',
  folia: './icons/loader_folia.webp',
  spigot: './icons/loader_spigot.webp',
  nb_cube3d: './icons/nb_cube3d.webp',
  nb_forest: './icons/nb_forest.webp',
  nb_amethyst: './icons/nb_amethyst.webp',
  nb_crimson: './icons/nb_crimson.webp',
  nb_glacier: './icons/nb_glacier.webp',
  nb_sakura: './icons/nb_sakura.webp',
  nb_cyberpunk: './icons/nb_cyberpunk.webp',
  nb_deepdark: './icons/nb_deepdark.webp',
  nb_aether: './icons/nb_aether.webp',
  nb_lush: './icons/nb_lush.webp',
  nb_ocean: './icons/nb_ocean.webp',
  nb_volcano: './icons/nb_volcano.webp',
  nb_aurora: './icons/nb_aurora.webp',
  nb_desert: './icons/nb_desert.webp',
  nb_steampunk: './icons/nb_steampunk.webp',
  nb_medieval: './icons/nb_medieval.webp',
  nb_synthwave: './icons/nb_synthwave.webp',
};

export function defaultIconForType(serverType: string): ServerIconKey {
  switch (serverType) {
    case 'papermc':
      return 'papermc';
    case 'purpur':
      return 'purpur';
    case 'folia':
      return 'folia';
    case 'spigot':
      return 'spigot';
    case 'fabric':
      return 'fabric';
    case 'quilt':
      return 'quilt';
    case 'neoforge':
      return 'spark';
    case 'forge':
      return 'anvil';
    case 'arclight':
      return 'arclight';
    case 'mohist':
      return 'mohist';
    default:
      return 'grass';
  }
}

export function createServerEmblem(iconKey: string | undefined, serverType: string, size = 40): HTMLElement | SVGElement {
  const key = (iconKey || defaultIconForType(serverType)) as ServerIconKey;
  const imgUrl = BUNDLED_IMAGE_ICONS[key];
  if (imgUrl) {
    const img = document.createElement('img');
    img.src = imgUrl;
    img.width = size;
    img.height = size;
    img.alt = '';
    img.loading = 'lazy';
    img.className = 'emblem-svg custom-server-img';
    img.style.width = `${size}px`;
    img.style.height = `${size}px`;
    return img;
  }

  const s = String(size);

  const svgs: Partial<Record<ServerIconKey, string>> = {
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
    quilt: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_qt_bg)"/>
      <rect x="10" y="10" width="13" height="13" rx="3" fill="#C084FC"/>
      <rect x="25" y="10" width="13" height="13" rx="3" fill="#F472B6"/>
      <rect x="10" y="25" width="13" height="13" rx="3" fill="#38BDF8"/>
      <rect x="25" y="25" width="13" height="13" rx="3" fill="#A855F7"/>
      <path d="M23 13V35M13 23H35" stroke="#FAF5FF" stroke-width="1.6" stroke-dasharray="2.5 2.5" opacity="0.75"/>
      <defs><linearGradient id="g_qt_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#26133B"/><stop offset="1" stop-color="#130A21"/></linearGradient></defs>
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
    arclight: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_al_bg)"/>
      <path d="M14 35V22C14 15.9 18.5 11 24 11C29.5 11 34 15.9 34 22V35" stroke="url(#g_al_arc)" stroke-width="5" stroke-linecap="round"/>
      <polygon points="24,18 29,25 24,35 19,25" fill="#67E8F9"/>
      <polygon points="24,18 29,25 24,27 19,25" fill="#ECFEFF" opacity="0.8"/>
      <defs>
        <linearGradient id="g_al_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#0B2433"/><stop offset="1" stop-color="#07121C"/></linearGradient>
        <linearGradient id="g_al_arc" x1="14" y1="11" x2="34" y2="35"><stop stop-color="#38BDF8"/><stop offset="1" stop-color="#06B6D4"/></linearGradient>
      </defs>
    </svg>`,
    mohist: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_mh_bg)"/>
      <polygon points="24,9 37,17 34,34 24,40 14,34 11,17" fill="#9F1239"/>
      <polygon points="24,12 33,18 31,32 24,36 17,32 15,18" fill="url(#g_mh_in)"/>
      <path d="M18 30V18L24 24L30 18V30" stroke="#FFE4E6" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>
      <defs>
        <linearGradient id="g_mh_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#2D0C18"/><stop offset="1" stop-color="#14070C"/></linearGradient>
        <linearGradient id="g_mh_in" x1="15" y1="12" x2="33" y2="36"><stop stop-color="#FB7185"/><stop offset="1" stop-color="#E11D48"/></linearGradient>
      </defs>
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
    crown: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_cr_bg)"/>
      <path d="M10 31L13 16L20 23L24 13L28 23L35 16L38 31H10Z" fill="url(#g_cr_gold)"/>
      <rect x="11" y="32" width="26" height="4.5" rx="2" fill="#D97706"/>
      <circle cx="24" cy="26" r="2.2" fill="#10B981"/>
      <defs>
        <linearGradient id="g_cr_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#2D220D"/><stop offset="1" stop-color="#141008"/></linearGradient>
        <linearGradient id="g_cr_gold" x1="10" y1="13" x2="38" y2="33"><stop stop-color="#FDE047"/><stop offset="1" stop-color="#F59E0B"/></linearGradient>
      </defs>
    </svg>`,
    heart: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_ht_bg)"/>
      <path d="M24 37L12.5 25.5C9.5 22.5 9.5 17.5 12.5 14.5C15.5 11.5 20.5 11.5 23.5 14.5L24 15L24.5 14.5C27.5 11.5 32.5 11.5 35.5 14.5C38.5 17.5 38.5 22.5 35.5 25.5L24 37Z" fill="url(#g_ht_red)"/>
      <path d="M16 18L19 21M32 18L29 21" stroke="#FFF1F2" stroke-width="2.2" stroke-linecap="round" opacity="0.8"/>
      <defs>
        <linearGradient id="g_ht_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#2F0D14"/><stop offset="1" stop-color="#14070B"/></linearGradient>
        <linearGradient id="g_ht_red" x1="12" y1="12" x2="36" y2="37"><stop stop-color="#FB7185"/><stop offset="1" stop-color="#DC2626"/></linearGradient>
      </defs>
    </svg>`,
    skyblock: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_sb_bg)"/>
      <polygon points="24,22 37,28 24,34 11,28" fill="#4ADE80"/>
      <polygon points="11,28 24,34 24,40 14,35" fill="#92400E"/>
      <polygon points="37,28 24,34 24,40 34,35" fill="#78350F"/>
      <rect x="26" y="16" width="3" height="9" fill="#78350F"/>
      <rect x="21" y="10" width="13" height="8" rx="2" fill="#22C55E"/>
      <rect x="13" y="14" width="6" height="3" rx="1.5" fill="#E0F2FE" opacity="0.75"/>
      <defs><linearGradient id="g_sb_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#0C2A45"/><stop offset="1" stop-color="#081628"/></linearGradient></defs>
    </svg>`,
    dragon: `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <rect width="48" height="48" rx="12" fill="url(#g_dr_bg)"/>
      <path d="M24 9C18 9 14 18 14 27C14 34 18.5 39 24 39C29.5 39 34 34 34 27C34 18 30 9 24 9Z" fill="#1E1B4B" stroke="#A855F7" stroke-width="2"/>
      <rect x="19" y="18" width="4" height="4" rx="1" fill="#C084FC"/>
      <rect x="26" y="23" width="4" height="4" rx="1" fill="#E879F9"/>
      <rect x="20" y="29" width="4" height="4" rx="1" fill="#A855F7"/>
      <defs><linearGradient id="g_dr_bg" x1="0" y1="0" x2="48" y2="48"><stop stop-color="#1E1038"/><stop offset="1" stop-color="#0B0718"/></linearGradient></defs>
    </svg>`,
  };

  return parseSVG(svgs[key] || svgs.grass!, 'emblem-svg');
}

export function createBrandLogo(size = 36): SVGElement {
  const s = String(size);
  return parseSVG(
    `<svg viewBox="0 0 48 48" width="${s}" height="${s}" fill="none">
      <polygon class="brand-face-top" points="24,8 39,16.5 24,25 9,16.5"/>
      <polygon class="brand-face-left" points="9,16.5 24,25 24,40 9,31.5"/>
      <polygon class="brand-face-right" points="39,16.5 24,25 24,40 39,31.5"/>
      <polygon class="brand-face-rim-l" points="9,16.5 24,25 24,30 9,21.5"/>
      <polygon class="brand-face-rim-r" points="39,16.5 24,25 24,30 39,21.5"/>
      <polyline points="9,16.5 24,25 39,16.5" stroke="rgba(255,255,255,0.42)" stroke-width="1.2" stroke-linejoin="round"/>
      <line x1="24" y1="25" x2="24" y2="40" stroke="rgba(255,255,255,0.18)" stroke-width="1"/>
    </svg>`,
    'brand-logo-svg',
  );
}

export function createServerVisual(
  customIconFile: string | undefined,
  iconKey: string | undefined,
  serverType: string,
  mediaMap: Record<string, string>,
  size = 40,
): HTMLElement | SVGElement {
  const dataUrl = customIconFile ? mediaMap[customIconFile] : '';
  if (dataUrl) {
    const img = document.createElement('img');
    img.src = dataUrl;
    img.width = size;
    img.height = size;
    img.className = 'emblem-svg custom-server-img';
    img.alt = '';
    img.style.width = `${size}px`;
    img.style.height = `${size}px`;
    return img;
  }
  return createServerEmblem(iconKey, serverType, size);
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
  | 'wrench'
  | 'image'
  | 'upload'
  | 'tag'
  | 'volume'
  | 'volumeOff'
  | 'edit'
  | 'shield'
  | 'send'
  | 'close'
  | 'tiktok'
  | 'instagram'
  | 'youtube'
  | 'discord';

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
  image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><polyline points="21,15 16,10 5,21"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17,8 12,3 7,8"/><line x1="12" y1="3" x2="12" y2="15"/>',
  tag: '<path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/>',
  volume: '<polygon points="11,5 6,9 2,9 2,15 6,15 11,19"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/>',
  volumeOff: '<polygon points="11,5 6,9 2,9 2,15 6,15 11,19"/><line x1="23" y1="9" x2="17" y2="15"/><line x1="17" y1="9" x2="23" y2="15"/>',
  edit: '<path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.12 2.12 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/>',
  shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
  send: '<line x1="22" y1="2" x2="11" y2="13"/><polygon points="22,2 15,22 11,13 2,9"/>',
  close: '<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>',
  tiktok: '<path d="M9 12a4 4 0 1 0 4 4V4a5 5 0 0 0 5 5"/>',
  instagram: '<rect x="3" y="3" width="18" height="18" rx="5"/><circle cx="12" cy="12" r="4"/><circle cx="17.5" cy="6.5" r="0.9" fill="currentColor" stroke="none"/>',
  youtube: '<path d="M22.54 6.42a2.78 2.78 0 0 0-1.94-2C18.88 4 12 4 12 4s-6.88 0-8.6.46a2.78 2.78 0 0 0-1.94 2A29 29 0 0 0 1 11.75a29 29 0 0 0 .46 5.33A2.78 2.78 0 0 0 3.4 19c1.72.46 8.6.46 8.6.46s6.88 0 8.6-.46a2.78 2.78 0 0 0 1.94-2 29 29 0 0 0 .46-5.25 29 29 0 0 0-.46-5.33z"/><polygon points="9.75,15.02 15.5,11.75 9.75,8.48" fill="currentColor" stroke="none"/>',
  discord: '<path d="M20.32 4.37a19.8 19.8 0 0 0-4.89-1.52.07.07 0 0 0-.08.04c-.21.38-.44.87-.61 1.25a18.3 18.3 0 0 0-5.49 0 12.6 12.6 0 0 0-.62-1.25.08.08 0 0 0-.08-.04A19.7 19.7 0 0 0 3.68 4.37a.07.07 0 0 0-.03.03C.53 9.05-.32 13.58.1 18.06a.08.08 0 0 0 .03.06 19.9 19.9 0 0 0 5.99 3.03.08.08 0 0 0 .08-.03c.46-.63.87-1.3 1.22-1.99a.08.08 0 0 0-.04-.11 13.1 13.1 0 0 1-1.87-.9.08.08 0 0 1-.01-.13l.37-.29a.07.07 0 0 1 .08-.01c3.93 1.79 8.18 1.79 12.06 0a.07.07 0 0 1 .08.01l.37.29a.08.08 0 0 1-.01.13c-.6.35-1.22.65-1.87.9a.08.08 0 0 0-.04.11c.36.7.77 1.36 1.22 1.99a.08.08 0 0 0 .08.03 19.8 19.8 0 0 0 6-3.03.08.08 0 0 0 .03-.06c.5-5.18-.84-9.68-3.55-13.66a.06.06 0 0 0-.03-.03z" fill="currentColor" stroke="none"/><circle cx="9" cy="13" r="1.4" fill="var(--bg-sidebar, #0d1117)" stroke="none"/><circle cx="15" cy="13" r="1.4" fill="var(--bg-sidebar, #0d1117)" stroke="none"/>',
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
