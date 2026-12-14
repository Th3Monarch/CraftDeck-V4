// Lightweight Web Audio API chimes for CraftDeck desktop event alerts (zero external audio files).

export type EventSoundKind = 'start' | 'join' | 'crash' | 'test';

let audioCtx: AudioContext | null = null;

function getAudioCtx(): AudioContext | null {
  try {
    if (!audioCtx) {
      const Ctor = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!Ctor) return null;
      audioCtx = new Ctor();
    }
    if (audioCtx.state === 'suspended') {
      void audioCtx.resume();
    }
    return audioCtx;
  } catch {
    return null;
  }
}

function playTone(
  ctx: AudioContext,
  freq: number,
  startOffset: number,
  duration: number,
  gainPeak: number,
  type: OscillatorType = 'sine',
): void {
  const now = ctx.currentTime + startOffset;
  const osc = ctx.createOscillator();
  const gain = ctx.createGain();
  osc.type = type;
  osc.frequency.setValueAtTime(freq, now);

  gain.gain.setValueAtTime(0.0001, now);
  gain.gain.exponentialRampToValueAtTime(gainPeak, now + 0.015);
  gain.gain.exponentialRampToValueAtTime(0.0001, now + duration);

  osc.connect(gain);
  gain.connect(ctx.destination);
  osc.start(now);
  osc.stop(now + duration + 0.02);
}

export function playEventSound(kind: EventSoundKind, enabled: boolean): void {
  if (!enabled) return;
  const ctx = getAudioCtx();
  if (!ctx) return;

  switch (kind) {
    case 'start':
    case 'test':
      // Bright emerald ascending triad (C5 -> E5 -> G5)
      playTone(ctx, 523.25, 0, 0.14, 0.08, 'triangle');
      playTone(ctx, 659.25, 0.09, 0.16, 0.08, 'triangle');
      playTone(ctx, 783.99, 0.18, 0.24, 0.09, 'sine');
      break;
    case 'join':
      // Gentle two-note chime (E5 -> A5)
      playTone(ctx, 659.25, 0, 0.12, 0.07, 'sine');
      playTone(ctx, 880.0, 0.08, 0.2, 0.07, 'sine');
      break;
    case 'crash':
      // Low warning double-beep
      playTone(ctx, 311.13, 0, 0.16, 0.09, 'sawtooth');
      playTone(ctx, 233.08, 0.16, 0.26, 0.09, 'sawtooth');
      break;
  }
}
