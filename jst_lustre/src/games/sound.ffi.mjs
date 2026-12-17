// Short, synthesized sounds. Only a user gesture can unlock browser audio.
const preference = "hnefatafl.sound";
let enabled = true;
let audio;
let landing = 0;

export function sound_enabled() {
  try { enabled = localStorage.getItem(preference) !== "off"; } catch {}
  return enabled;
}

export function set_sound(on) {
  enabled = on;
  try { localStorage.setItem(preference, on ? "on" : "off"); } catch {}
  if (on) {
    play("select");
  } else if (audio) {
    // Cancel even the notes already scheduled for a capture or victory.
    audio.close().catch(() => {});
    audio = undefined;
    landing = 0;
  }
}

function tone(ctx, at, frequency, volume, decay, drop = 1) {
  const source = ctx.createOscillator();
  const gain = ctx.createGain();
  source.frequency.setValueAtTime(frequency, at);
  source.frequency.exponentialRampToValueAtTime(frequency * drop, at + decay);
  gain.gain.setValueAtTime(0, at);
  gain.gain.linearRampToValueAtTime(volume, at + 0.003);
  gain.gain.exponentialRampToValueAtTime(0.0001, at + decay);
  source.connect(gain).connect(ctx.destination);
  source.start(at);
  source.stop(at + decay);
}

// Two resonances and a short, higher transient give the piece a wooden tap.
function knock(ctx, at, pitch, volume) {
  tone(ctx, at, pitch, volume, 0.135, 0.72);
  tone(ctx, at, pitch * 2.64, volume * 0.5, 0.073, 0.88);
  tone(ctx, at, pitch * 5.18, volume * 0.2, 0.035);
}

export function play(cue) {
  if (!enabled || globalThis.document?.hidden || !globalThis.AudioContext) return;
  if (!audio && globalThis.navigator?.userActivation?.hasBeenActive === false) return;
  try {
    audio ??= new AudioContext();
    if (audio.state !== "running") {
      if (globalThis.navigator?.userActivation?.isActive === false) return;
      audio.resume().catch(() => {});
    }
    if (cue === "select") return knock(audio, audio.currentTime, 640, 0.064);

    // Match the landing in hf-slide, with no delay for reduced motion.
    const instant = globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const confirmed = cue.startsWith("confirmed-");
    if (confirmed) cue = cue.slice("confirmed-".length);
    const at = confirmed ? Math.max(audio.currentTime, landing)
                         : audio.currentTime + (instant ? 0 : 0.19);
    if (!confirmed) {
      landing = at;
      knock(audio, at, 335, 0.14);
    }
    if (cue === "capture") {
      knock(audio, at + 0.085, 245, 0.13);
      knock(audio, at + 0.14, 175, 0.075);
    }
    const notes = {
      warning: [587, 880],
      finish: [392, 494, 587, 784],
      draw: [440, 392],
    }[cue];
    notes?.forEach((pitch, i) => {
      const start = at + 0.09 + i * 0.12;
      tone(audio, start, pitch, 0.065, 0.62);
      tone(audio, start, pitch * 2, 0.015, 0.25);
    });
  } catch {
    // A blocked or unavailable audio device must never interrupt a game.
  }
}
