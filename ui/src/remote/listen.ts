// Private listening: plays the TV's sound (raw 48 kHz stereo from /api/listen) on this
// phone. Works on plain http (no AudioWorklet): short buffers are scheduled back to back,
// about 150 ms behind the TV, catching up if the phone falls behind.

const RATE = 48000;
const CHUNK = RATE / 25; // 40 ms of frames per buffer
const AHEAD = 0.15; // seconds queued

export class Listener {
  private ctx: AudioContext | null = null;
  private abort: AbortController | null = null;
  private next = 0;
  onEnd: (err?: string) => void = () => {};

  get active() {
    return !!this.abort;
  }

  async start() {
    // Must be called from a tap: phones only allow sound that a person started.
    this.ctx = new AudioContext({ sampleRate: RATE, latencyHint: 'interactive' });
    this.ctx.resume().catch(() => {}); // (not awaited: it waits for a sound device)
    this.abort = new AbortController();
    let res: Response;
    try {
      res = await fetch('/api/listen', { credentials: 'same-origin', signal: this.abort.signal });
    } catch {
      return this.end('No connection to the TV');
    }
    if (!res.ok || !res.body) {
      const msg = await res.json().then((d) => d.error).catch(() => res.statusText);
      return this.end(msg);
    }
    this.next = 0;
    const reader = res.body.getReader();
    let left = new Uint8Array(0);
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        // Join with what's left over, play whole 40 ms pieces.
        const buf = new Uint8Array(left.length + value.length);
        buf.set(left);
        buf.set(value, left.length);
        const whole = buf.length - (buf.length % (CHUNK * 4));
        for (let o = 0; o < whole; o += CHUNK * 4) this.play(buf.subarray(o, o + CHUNK * 4));
        left = buf.slice(whole);
      }
      this.end('The TV stopped sending sound');
    } catch {
      this.end();
    }
  }

  private play(bytes: Uint8Array) {
    const ctx = this.ctx!;
    const frames = bytes.length / 4;
    const ab = ctx.createBuffer(2, frames, RATE);
    const l = ab.getChannelData(0), r = ab.getChannelData(1);
    const dv = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    for (let i = 0; i < frames; i++) {
      l[i] = dv.getInt16(i * 4, true) / 32768;
      r[i] = dv.getInt16(i * 4 + 2, true) / 32768;
    }
    const now = ctx.currentTime;
    // Too far behind (the phone was busy) or not started: restart just ahead of now.
    if (this.next < now || this.next > now + AHEAD * 4) this.next = now + AHEAD;
    const src = ctx.createBufferSource();
    src.buffer = ab;
    src.connect(ctx.destination);
    src.start(this.next);
    this.next += frames / RATE;
  }

  stop() {
    this.end();
  }

  private end(err?: string) {
    if (!this.abort) return;
    this.abort.abort();
    this.abort = null;
    this.ctx?.close();
    this.ctx = null;
    this.onEnd(err);
  }
}
