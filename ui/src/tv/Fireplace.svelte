<script lang="ts">
  // A fireplace for the screensaver. Everything comes from the clock (no randomness): every
  // Hearth TV in the house draws the same flames and plays the same crackles at the same
  // moment, so the rooms match without talking to each other.
  let { sound = false }: { sound?: boolean } = $props();

  const W = 192, H = 108; // drawn small and scaled up soft, like real firelight

  // Deterministic value noise.
  function hash(x: number, y: number, z: number) {
    let h = (x * 374761393 + y * 668265263 + z * 2147483647) | 0;
    h = Math.imul(h ^ (h >>> 13), 1274126177);
    return ((h ^ (h >>> 16)) >>> 0) / 4294967295;
  }
  const smooth = (t: number) => t * t * (3 - 2 * t);
  function noise(x: number, y: number, z: number) {
    const xi = Math.floor(x), yi = Math.floor(y), zi = Math.floor(z);
    const xf = smooth(x - xi), yf = smooth(y - yi), zf = smooth(z - zi);
    const l = (a: number, b: number, t: number) => a + (b - a) * t;
    const c = (dx: number, dy: number, dz: number) => hash(xi + dx, yi + dy, zi + dz);
    return l(
      l(l(c(0, 0, 0), c(1, 0, 0), xf), l(c(0, 1, 0), c(1, 1, 0), xf), yf),
      l(l(c(0, 0, 1), c(1, 0, 1), xf), l(c(0, 1, 1), c(1, 1, 1), xf), yf),
      zf,
    );
  }

  // Heat → colour: black, deep red, orange, yellow, near white.
  const palette = new Uint8ClampedArray(256 * 3);
  for (let i = 0; i < 256; i++) {
    const t = i / 255;
    palette[i * 3] = Math.min(255, t * 2.2 * 255);
    palette[i * 3 + 1] = Math.min(255, Math.max(0, (t - 0.22) * 1.55 * 255));
    palette[i * 3 + 2] = Math.min(255, Math.max(0, (t - 0.78) * 3.5 * 160));
  }

  function draw(cv: HTMLCanvasElement) {
    const g = cv.getContext('2d')!;
    const img = g.createImageData(W, H);
    let raf = 0;
    const frame = () => {
      const t = Date.now() / 1000; // the house's shared clock
      const d = img.data;
      for (let y = 0; y < H; y++) {
        const fy = y / H; // 0 top … 1 bottom
        for (let x = 0; x < W; x++) {
          const fx = x / W;
          // Tongues: noise stretched tall (fine across, coarse up), scrolling upwards and
          // swaying; a second, faster layer flickers the edges.
          const sway = Math.sin(t * 0.9 + fy * 3) * 0.6;
          const n = noise(fx * 16 + sway, fy * 3.2 + t * 1.7, t * 0.4) * 0.7 + noise(fx * 34, fy * 7 + t * 3.6, t * 1.1) * 0.3;
          // Hottest just above the logs in the middle, fading up and out.
          const h = 1 - fy; // 0 at the bottom … 1 at the top
          const across = Math.max(0, 1 - Math.pow(Math.abs(fx - 0.5) / (0.3 - h * 0.12), 2));
          const base = Math.max(0, 1 - h * 1.45);
          const heat = Math.pow(Math.max(0, n * 1.25 * base + base * 0.35 - 0.32), 1.15) * across * 1.8;
          const i = Math.min(255, Math.floor(heat * 255));
          const o = (y * W + x) * 4;
          d[o] = palette[i * 3];
          d[o + 1] = palette[i * 3 + 1];
          d[o + 2] = palette[i * 3 + 2];
          d[o + 3] = 255;
        }
      }
      g.putImageData(img, 0, 0);
      // Embers: each one's life comes from its number and the clock.
      for (let k = 0; k < 14; k++) {
        const life = 3 + hash(k, 1, 7) * 3;
        const born = Math.floor((t + hash(k, 2, 7) * life) / life);
        const age = ((t + hash(k, 2, 7) * life) % life) / life;
        const x0 = 0.35 + hash(k, born, 3) * 0.3;
        const ex = (x0 + Math.sin(age * 6 + k) * 0.03) * W;
        const ey = (0.82 - age * 0.75) * H;
        g.fillStyle = `rgba(255, ${160 + Math.floor(hash(k, born, 4) * 80)}, 60, ${(1 - age) * 0.9})`;
        g.fillRect(ex, ey, 1, 1);
      }
      raf = requestAnimationFrame(frame);
    };
    frame();
    return { destroy: () => cancelAnimationFrame(raf) };
  }

  // The crackle: a soft bed of noise plus pops whose moments come from the clock.
  $effect(() => {
    if (!sound) return;
    const ctx = new AudioContext();
    ctx.resume().catch(() => {});
    const len = ctx.sampleRate * 2;
    const buf = ctx.createBuffer(1, len, ctx.sampleRate);
    const data = buf.getChannelData(0);
    let last = 0;
    for (let i = 0; i < len; i++) {
      last = (last + 0.02 * (hash(i, 9, 9) * 2 - 1)) / 1.02; // brown noise
      data[i] = last * 3.5;
    }
    const bed = ctx.createBufferSource();
    bed.buffer = buf;
    bed.loop = true;
    const bedGain = ctx.createGain();
    bedGain.gain.value = 0.08;
    const lp = ctx.createBiquadFilter();
    lp.type = 'lowpass';
    lp.frequency.value = 600;
    bed.connect(lp).connect(bedGain).connect(ctx.destination);
    bed.start();
    const pop = ctx.createBuffer(1, Math.floor(ctx.sampleRate * 0.03), ctx.sampleRate);
    const pd = pop.getChannelData(0);
    for (let i = 0; i < pd.length; i++) pd[i] = (hash(i, 5, 5) * 2 - 1) * Math.exp(-i / (pd.length / 6));
    // Every 100 ms slot may hold a pop; schedule the next second's worth, on the clock.
    let planned = 0;
    const plan = () => {
      const now = Date.now() / 1000;
      const lag = ctx.currentTime - now; // sound clock minus wall clock
      for (let slot = Math.max(planned, Math.ceil(now * 10)); slot < Math.ceil((now + 1) * 10); slot++) {
        if (hash(slot, 11, 13) < 0.22) {
          const s = ctx.createBufferSource();
          s.buffer = pop;
          const gn = ctx.createGain();
          gn.gain.value = 0.15 + hash(slot, 12, 13) * 0.35;
          s.connect(gn).connect(ctx.destination);
          s.start(Math.max(ctx.currentTime, slot / 10 + hash(slot, 14, 13) * 0.09 + lag));
        }
        planned = slot + 1;
      }
    };
    plan();
    const timer = setInterval(plan, 500);
    return () => {
      clearInterval(timer);
      ctx.close().catch(() => {});
    };
  });
</script>

<div class="fire" aria-hidden="true">
  <canvas width={W} height={H} use:draw></canvas>
  <div class="logs"><span></span><span></span><span></span></div>
  <div class="hearth"></div>
</div>

<style>
  .fire {
    position: absolute;
    inset: 0;
    background: radial-gradient(ellipse at 50% 85%, #2a0d04 0%, #0a0302 55%, #000 100%);
  }
  canvas {
    position: absolute;
    left: 50%;
    bottom: 12%;
    width: 54vw;
    height: 66vh;
    transform: translateX(-50%);
    filter: blur(3px) saturate(1.15) brightness(1.1);
    mix-blend-mode: screen;
  }
  .logs {
    position: absolute;
    left: 50%;
    bottom: 10%;
    width: 44vw;
    height: 9vh;
    transform: translateX(-50%);
  }
  .logs span {
    position: absolute;
    height: 4.2vh;
    border-radius: 2.1vh;
    background: linear-gradient(180deg, #3b2414, #1c0f07);
    box-shadow: inset 0 -0.6vh 1.2vh #ff6a1a55;
  }
  .logs span:nth-child(1) {
    left: 4%;
    width: 60%;
    bottom: 0;
    transform: rotate(-6deg);
  }
  .logs span:nth-child(2) {
    right: 4%;
    width: 58%;
    bottom: 0.4vh;
    transform: rotate(7deg);
  }
  .logs span:nth-child(3) {
    left: 22%;
    width: 56%;
    bottom: 3.4vh;
  }
  .hearth {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 10%;
    background: linear-gradient(180deg, #1a0d08, #070302);
  }
</style>
