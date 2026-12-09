// Measuring a TV's sound timing with this phone's microphone, during the sound check.
//
// The sound check plays a 4 ms click at the start of every second of the party's timeline.
// The phone knows where the timeline is (PartyClock), records a few seconds near one TV,
// finds the clicks and reports how late they arrive. The phone's own microphone delay is
// the same for every TV, so comparing TVs measured with the same phone cancels it out.
// Browsers only allow the microphone on https pages (the homelab address).

import { PartyClock } from './partyListen';

export const micAvailable = () => window.isSecureContext && !!navigator.mediaDevices?.getUserMedia;

/** Records `seconds` near a TV and returns how late its clicks are (ms; median), or throws. */
export async function measureClicks(clock: PartyClock, seconds = 5): Promise<{ lateMs: number; clicks: number; spread: number }> {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
  });
  const ctx = new AudioContext();
  try {
    await ctx.resume();
    const src = ctx.createMediaStreamSource(stream);
    const size = 2048;
    const proc = ctx.createScriptProcessor(size, 1, 1);
    const sr = ctx.sampleRate;
    const chunks: Float32Array[] = [];
    let firstTime = -1; // context time of the first recorded sample
    const done = new Promise<void>((resolve) => {
      proc.onaudioprocess = (e) => {
        if (firstTime < 0) firstTime = e.playbackTime;
        chunks.push(new Float32Array(e.inputBuffer.getChannelData(0)));
        if (chunks.length * size >= seconds * sr) resolve();
      };
    });
    src.connect(proc);
    // ScriptProcessor only runs while connected to the output; keep it silent.
    const mute = ctx.createGain();
    mute.gain.value = 0;
    proc.connect(mute).connect(ctx.destination);
    await done;
    // Context time → performance.now() (the clock PartyClock uses).
    const ts = ctx.getOutputTimestamp();
    const toPerf = (t: number) => (ts.performanceTime ?? performance.now()) + (t - (ts.contextTime ?? ctx.currentTime)) * 1000;
    src.disconnect();
    proc.disconnect();

    const n = chunks.length * size;
    const x = new Float32Array(n);
    chunks.forEach((c, i) => x.set(c, i * size));
    // The clicks are 2-3 kHz: a first difference keeps them and drops hum and voices.
    const env = new Float32Array(n);
    for (let i = 1; i < n; i++) env[i] = Math.abs(x[i] - x[i - 1]);
    const sorted = Float32Array.from(env).sort();
    const median = sorted[Math.floor(n / 2)] || 1e-6;
    const peak = sorted[n - 1];
    const thr = Math.max(median * 12, peak * 0.25);
    if (peak < median * 20) throw new Error("Couldn't hear the clicks: hold the phone near the TV and turn it up");
    const errs: number[] = [];
    let i = 0;
    while (i < n) {
      if (env[i] >= thr) {
        const t = firstTime + i / sr;
        const pos = clock.pos(toPerf(t));
        let e = pos - Math.round(pos);
        if (e < -0.5) e += 1;
        errs.push(e * 1000);
        i += Math.floor(sr * 0.5); // one click per second: skip its ringing
      } else i++;
    }
    if (errs.length < 3) throw new Error(`Heard only ${errs.length} clicks: get closer to the TV`);
    errs.sort((a, b) => a - b);
    const mid = errs[Math.floor(errs.length / 2)];
    return { lateMs: Math.round(mid), clicks: errs.length, spread: Math.round(errs[errs.length - 1] - errs[0]) };
  } finally {
    stream.getTracks().forEach((t) => t.stop());
    ctx.close();
  }
}
