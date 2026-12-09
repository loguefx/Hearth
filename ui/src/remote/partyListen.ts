// Phones as headphones in Watch together: this phone plays the party's sound in step with
// every TV. It lines its clock up with the party's (the TV answers /api/party/now), fetches
// the sound from a moment on (/api/party/listen: 8 bytes with the first sample's moment,
// then 48 kHz stereo), and plays every 40 ms piece at the exact moment the party reaches
// it. Pause, seek or a new language: it starts again from where the party is.

import type { PartyView } from '../lib/api';

const RATE = 48000;
const CHUNK = RATE / 25; // 40 ms
const LEAD = 1.0; // seconds of sound asked for ahead of the party (time to arrive)

export class PartyListener {
  private ctx: AudioContext | null = null;
  private es: EventSource | null = null;
  private abort: AbortController | null = null;
  private sources: AudioBufferSourceNode[] = [];
  private view: PartyView | null = null;
  private offset = 0; // the party's clock minus ours (ms)
  private next = 0; // where the next piece goes on the sound clock (continuity)
  private resync: ReturnType<typeof setInterval> | null = null;
  private stateKey = '';
  /** For checking: the last piece played (its moment in the video, and on the sound clock). */
  last = { m: 0, when: 0 };
  track = 0; // the party's soundtrack number (0 = usual)
  delay = 0; // this phone's own delay (Bluetooth headphones), ms: plays that much early
  onEnd: (err?: string) => void = () => {};
  onState: (s: 'waiting' | 'playing' | 'paused') => void = () => {};

  get active() {
    return !!this.ctx;
  }

  /** For checking (#debug): how far the phone's sound is from the party, in ms (+ = early). */
  check() {
    const ctx = this.ctx;
    const v = this.view;
    if (!ctx || !v || !this.last.when) return null;
    const ts = ctx.getOutputTimestamp?.();
    const t = ctx.currentTime;
    const perf = ts && ts.performanceTime ? ts.performanceTime + (t - ts.contextTime!) * 1000 : performance.now();
    const heard = this.last.m + (t - this.last.when); // the video moment the speaker plays now
    const party = v.state.pos + (perf + this.offset - v.state.at / 1e6) / 1000;
    return { aheadMs: Math.round((heard - party) * 10000) / 10, phoneDelay: this.delay };
  }

  /** Must be called from a tap: phones only allow sound that a person started. */
  async start(track: number, delay: number) {
    this.track = track;
    this.delay = delay;
    this.ctx = new AudioContext({ sampleRate: RATE, latencyHint: 'interactive' });
    this.ctx.resume().catch(() => {});
    try {
      await this.sync();
    } catch (e) {
      return this.end((e as Error).message);
    }
    this.es = new EventSource('/api/events');
    this.es.onmessage = (m) => {
      const ev = JSON.parse(m.data) as { type: string; data: PartyView | null };
      if (ev.type !== 'party') return;
      if (!ev.data || ev.data.ended) return this.end('Watch together ended');
      this.view = ev.data;
      this.maybeRestart();
    };
    this.resync = setInterval(() => this.sync().catch(() => {}), 30_000);
    this.restart();
  }

  stop() {
    this.end();
  }

  /** A different language, or a different headphone delay: start again from now. */
  change(track: number, delay: number) {
    const again = track !== this.track || delay !== this.delay;
    this.track = track;
    this.delay = delay;
    if (again && this.ctx) this.restart();
  }

  // Line our clock up with the party's: the quickest of a few round trips.
  private async sync() {
    let best = Infinity;
    for (let i = 0; i < 6; i++) {
      const t0 = performance.now();
      const res = await fetch('/api/party/now', { credentials: 'same-origin' });
      const t1 = performance.now();
      if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || 'Not watching together');
      const r = (await res.json()) as { t: number; party: PartyView };
      if (t1 - t0 < best) {
        best = t1 - t0;
        this.offset = r.t / 1e6 - (t0 + t1) / 2;
      }
      if (!this.view) this.view = r.party;
    }
  }

  private maybeRestart() {
    const s = this.view!.state;
    const key = `${s.playing}|${s.pos}|${s.at}`;
    if (key !== this.stateKey) this.restart();
  }

  // Where the party is now (seconds into the video).
  private partyPos() {
    const s = this.view!.state;
    if (!s.playing) return s.pos;
    return s.pos + Math.max(0, performance.now() + this.offset - s.at / 1e6) / 1000;
  }

  private silence() {
    for (const s of this.sources) {
      try {
        s.stop();
      } catch {
        /* already done */
      }
    }
    this.sources = [];
    this.next = 0;
  }

  private async restart() {
    this.abort?.abort();
    this.silence();
    const v = this.view;
    if (!v || !this.ctx) return;
    this.stateKey = `${v.state.playing}|${v.state.pos}|${v.state.at}`;
    if (!v.state.playing) return this.onState('paused');
    this.onState('waiting');
    const abort = (this.abort = new AbortController());
    const from = this.partyPos() + LEAD;
    let res: Response;
    try {
      res = await fetch(`/api/party/listen?from=${from.toFixed(3)}&track=${this.track}`, { credentials: 'same-origin', signal: abort.signal });
    } catch {
      if (!abort.signal.aborted) this.end('No connection to the TV');
      return;
    }
    if (!res.ok || !res.body) return this.end(await res.json().then((d) => d.error).catch(() => res.statusText));
    const reader = res.body.getReader();
    let buf = new Uint8Array(0);
    let start = NaN; // the first sample's moment
    let played = 0; // frames so far
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done || abort.signal.aborted) break;
        const joined = new Uint8Array(buf.length + value.length);
        joined.set(buf);
        joined.set(value, buf.length);
        buf = joined;
        if (isNaN(start)) {
          if (buf.length < 8) continue;
          start = new DataView(buf.buffer, buf.byteOffset, 8).getFloat64(0, true);
          buf = buf.slice(8);
        }
        const whole = buf.length - (buf.length % (CHUNK * 4));
        for (let o = 0; o < whole; o += CHUNK * 4) {
          this.play(buf.subarray(o, o + CHUNK * 4), start + played / RATE);
          played += CHUNK;
        }
        buf = buf.slice(whole);
      }
    } catch {
      /* stopped */
    }
  }

  // One 40 ms piece whose first sample belongs at moment m of the video.
  private play(bytes: Uint8Array, m: number) {
    const ctx = this.ctx!;
    const s = this.view!.state;
    // When the party reaches m (our clock, ms), early by this phone's own delay.
    const at = s.at / 1e6 + (m - s.pos) * 1000 - this.offset - this.delay;
    // That moment on the sound clock: getOutputTimestamp says what the speaker plays now.
    const ts = ctx.getOutputTimestamp?.();
    let when: number;
    if (ts && ts.performanceTime) when = ts.contextTime! + (at - ts.performanceTime) / 1000;
    else when = ctx.currentTime + (at - performance.now()) / 1000 - (ctx.outputLatency || ctx.baseLatency || 0);
    if (when < ctx.currentTime + 0.01) return; // already past: skip it
    if (this.next && Math.abs(this.next - when) < 0.008) when = this.next; // seamless
    const frames = bytes.length / 4;
    const ab = ctx.createBuffer(2, frames, RATE);
    const l = ab.getChannelData(0),
      r = ab.getChannelData(1);
    const dv = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    for (let i = 0; i < frames; i++) {
      l[i] = dv.getInt16(i * 4, true) / 32768;
      r[i] = dv.getInt16(i * 4 + 2, true) / 32768;
    }
    const src = ctx.createBufferSource();
    src.buffer = ab;
    src.connect(ctx.destination);
    src.start(when);
    src.onended = () => {
      const i = this.sources.indexOf(src);
      if (i >= 0) this.sources.splice(i, 1);
    };
    this.sources.push(src);
    this.last = { m, when };
    if (!this.next) this.onState('playing');
    this.next = when + frames / RATE;
  }

  private end(err?: string) {
    if (!this.ctx) return;
    this.abort?.abort();
    this.silence();
    this.es?.close();
    if (this.resync) clearInterval(this.resync);
    this.ctx.close().catch(() => {});
    this.ctx = null;
    this.es = null;
    this.view = null;
    this.stateKey = '';
    this.onEnd(err);
  }
}

/** The party's clock on this phone: where the party is now (for subtitles on the phone). */
export class PartyClock {
  private es: EventSource | null = null;
  private offset = 0;
  view: PartyView | null = null;
  onView: (v: PartyView | null) => void = () => {};

  async start() {
    let best = Infinity;
    for (let i = 0; i < 6; i++) {
      const t0 = performance.now();
      const res = await fetch('/api/party/now', { credentials: 'same-origin' });
      const t1 = performance.now();
      if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || 'Not watching together');
      const r = (await res.json()) as { t: number; party: PartyView };
      if (t1 - t0 < best) {
        best = t1 - t0;
        this.offset = r.t / 1e6 - (t0 + t1) / 2;
      }
      this.view = r.party;
    }
    this.es = new EventSource('/api/events');
    this.es.onmessage = (m) => {
      const ev = JSON.parse(m.data) as { type: string; data: PartyView | null };
      if (ev.type !== 'party') return;
      this.view = ev.data && !ev.data.ended ? ev.data : null;
      this.onView(this.view);
    };
  }

  /** Seconds into the video the party is at now (or at performance.now() time `at`). */
  pos(at = performance.now()) {
    const s = this.view?.state;
    if (!s) return 0;
    if (!s.playing) return s.pos;
    return s.pos + Math.max(0, at + this.offset - s.at / 1e6) / 1000;
  }

  stop() {
    this.es?.close();
    this.es = null;
  }
}

/** WebVTT cues: [start, end, text]. */
export function parseVTT(text: string): [number, number, string][] {
  const t = (s: string) => {
    const p = s.trim().split(':').map(Number);
    return p.length === 3 ? p[0] * 3600 + p[1] * 60 + p[2] : p[0] * 60 + p[1];
  };
  const cues: [number, number, string][] = [];
  for (const block of text.replace(/\r/g, '').split('\n\n')) {
    const lines = block.split('\n');
    const i = lines.findIndex((l) => l.includes('-->'));
    if (i < 0) continue;
    const [a, b] = lines[i].split('-->');
    const body = lines.slice(i + 1).join('\n').replace(/<[^>]+>/g, '').trim();
    if (body) cues.push([t(a), t(b.trim().split(' ')[0]), body]);
  }
  return cues;
}
