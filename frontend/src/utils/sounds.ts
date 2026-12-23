// Real studio SFX engine (ElevenLabs-generated MP3 assets) with AudioBuffer caching,
// per-category anti-spam cooldowns, and graceful HTMLAudioElement fallback.

import { model } from '../../wailsjs/go/models';

export type EventSoundKind =
  | 'ready'
  | 'stop'
  | 'crash'
  | 'join'
  | 'leave'
  | 'chat'
  | 'error'
  | 'warn'
  | 'lag'
  | 'command'
  | 'start'
  | 'test';

const SOUND_URLS: Record<EventSoundKind, string> = {
  ready: './sounds/ready.mp3',
  start: './sounds/ready.mp3',
  test: './sounds/ready.mp3',
  stop: './sounds/stop.mp3',
  crash: './sounds/crash.mp3',
  join: './sounds/join.mp3',
  leave: './sounds/leave.mp3',
  chat: './sounds/chat.mp3',
  error: './sounds/error.mp3',
  warn: './sounds/warn.mp3',
  lag: './sounds/lag.mp3',
  command: './sounds/command.mp3',
};

const COOLDOWN_MS: Partial<Record<EventSoundKind, number>> = {
  ready: 2000,
  start: 2000,
  stop: 1500,
  crash: 2000,
  join: 600,
  leave: 600,
  chat: 1500,
  error: 4000,
  warn: 4000,
  lag: 15000,
  command: 250,
};

let audioCtx: AudioContext | null = null;
const bufferCache = new Map<string, AudioBuffer>();
const pendingLoads = new Map<string, Promise<AudioBuffer | null>>();
const lastPlayedAt = new Map<string, number>();

function clampVolume(volumePct: number | undefined): number {
  const raw = typeof volumePct === 'number' && Number.isFinite(volumePct) ? volumePct : 70;
  return Math.max(5, Math.min(100, raw)) / 100;
}

function getAudioCtx(): AudioContext | null {
  try {
    if (!audioCtx) {
      const Ctor = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!Ctor) return null;
      audioCtx = new Ctor();
    }
    if (audioCtx.state === 'suspended') {
      void audioCtx.resume().catch(() => {});
    }
    return audioCtx;
  } catch {
    return null;
  }
}

async function loadBuffer(ctx: AudioContext, url: string): Promise<AudioBuffer | null> {
  const cached = bufferCache.get(url);
  if (cached) return cached;
  const inflight = pendingLoads.get(url);
  if (inflight) return inflight;
  const task = fetch(url)
    .then((res) => (res.ok ? res.arrayBuffer() : Promise.reject(new Error(`HTTP ${res.status}`))))
    .then((buf) => ctx.decodeAudioData(buf))
    .then((decoded) => {
      bufferCache.set(url, decoded);
      pendingLoads.delete(url);
      return decoded;
    })
    .catch(() => {
      pendingLoads.delete(url);
      return null;
    });
  pendingLoads.set(url, task);
  return task;
}

function playFallbackAudio(url: string, gain: number): void {
  try {
    const audio = new Audio(url);
    audio.volume = gain;
    void audio.play().catch(() => {});
  } catch {
    // Ignore autoplay or audio-device errors
  }
}

export function isSoundCategoryEnabled(settings: model.AppSettings, kind: EventSoundKind): boolean {
  if (!settings.soundEnabled) return false;
  switch (kind) {
    case 'ready':
    case 'start':
      return Boolean(settings.notifyOnStart);
    case 'stop':
      return settings.notifyOnStop !== false;
    case 'crash':
      return Boolean(settings.notifyOnCrash);
    case 'join':
      return Boolean(settings.notifyOnPlayerJoin);
    case 'leave':
      return settings.notifyOnPlayerLeave !== false;
    case 'chat':
      return settings.notifyOnChat !== false;
    case 'error':
      return settings.notifyOnError !== false;
    case 'warn':
      return Boolean(settings.notifyOnWarn);
    case 'lag':
      return settings.notifyOnLag !== false;
    case 'command':
      return settings.notifyOnCommand !== false;
    case 'test':
      return true;
  }
}

export function playEventSound(
  kind: EventSoundKind,
  enabled: boolean,
  volumePct = 70,
  opts?: { bypassCooldown?: boolean },
): void {
  if (!enabled) return;

  const now = Date.now();
  const cooldown = opts?.bypassCooldown ? 0 : COOLDOWN_MS[kind] || 0;
  const cdKey = kind === 'start' ? 'ready' : kind;
  if (cooldown > 0) {
    const prev = lastPlayedAt.get(cdKey) || 0;
    if (now - prev < cooldown) return;
    lastPlayedAt.set(cdKey, now);
  }

  const url = SOUND_URLS[kind];
  if (!url) return;
  const gainValue = clampVolume(volumePct);

  const ctx = getAudioCtx();
  if (!ctx) {
    playFallbackAudio(url, gainValue);
    return;
  }

  const cached = bufferCache.get(url);
  if (cached) {
    try {
      const src = ctx.createBufferSource();
      const gain = ctx.createGain();
      src.buffer = cached;
      gain.gain.value = gainValue;
      src.connect(gain);
      gain.connect(ctx.destination);
      src.start(0);
    } catch {
      playFallbackAudio(url, gainValue);
    }
    return;
  }

  void loadBuffer(ctx, url).then((decoded) => {
    if (!decoded) {
      playFallbackAudio(url, gainValue);
      return;
    }
    try {
      const src = ctx.createBufferSource();
      const gain = ctx.createGain();
      src.buffer = decoded;
      gain.gain.value = gainValue;
      src.connect(gain);
      gain.connect(ctx.destination);
      src.start(0);
    } catch {
      playFallbackAudio(url, gainValue);
    }
  });
}

const READY_RE = /Done\s*\([\d.,]+s\)!\s*For help/i;
const LAG_RE = /Can't keep up!\s*Is the server overloaded/i;
const CHAT_RE = /:\s*(?:\[Not Secure\]\s*)?<[A-Za-z0-9_.\-]{1,24}>\s+\S/;
const STACK_CONT_RE = /^\s*(?:at\s+|Caused by:|\.\.\.\s+\d+\s+more)/;

export function classifyConsoleLineForSound(line: model.ConsoleLine): EventSoundKind | null {
  const text = line?.text || '';
  if (!text) return null;
  if (READY_RE.test(text)) return 'ready';
  if (LAG_RE.test(text)) return 'lag';
  if (line.level !== 'cmd' && line.level !== 'system' && line.level !== 'error' && line.level !== 'warn') {
    if (CHAT_RE.test(text)) return 'chat';
  }
  if (line.level === 'error' && !STACK_CONT_RE.test(text)) return 'error';
  if (line.level === 'warn') return 'warn';
  return null;
}
