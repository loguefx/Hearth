// Blurhash (https://blurha.sh): Jellyfin sends a ~30-character "blurred preview" with every
// image. Decoding it into a tiny picture lets posters show soft colour instantly instead of
// popping in as empty boxes.

const chars = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~';

function decode83(s: string) {
  let v = 0;
  for (const c of s) v = v * 83 + chars.indexOf(c);
  return v;
}
const toLinear = (v: number) => {
  const x = v / 255;
  return x <= 0.04045 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4);
};
const toSRGB = (v: number) => {
  const x = Math.max(0, Math.min(1, v));
  return Math.round((x <= 0.0031308 ? x * 12.92 : 1.055 * Math.pow(x, 1 / 2.4) - 0.055) * 255);
};
const signPow = (v: number, e: number) => Math.sign(v) * Math.pow(Math.abs(v), e);

/** Pixels (RGBA) of a w×h picture, or null for an invalid hash. */
export function decode(hash: string, w: number, h: number): Uint8ClampedArray | null {
  if (!hash || hash.length < 6) return null;
  const size = decode83(hash[0]);
  const nx = (size % 9) + 1;
  const ny = Math.floor(size / 9) + 1;
  if (hash.length !== 4 + 2 * nx * ny) return null;
  const maxAC = (decode83(hash[1]) + 1) / 166;
  const colors: [number, number, number][] = [];
  const dc = decode83(hash.slice(2, 6));
  colors.push([toLinear(dc >> 16), toLinear((dc >> 8) & 255), toLinear(dc & 255)]);
  for (let i = 1; i < nx * ny; i++) {
    const v = decode83(hash.slice(4 + i * 2, 6 + i * 2));
    const q = (n: number) => signPow((n - 9) / 9, 2) * maxAC;
    colors.push([q(Math.floor(v / 361)), q(Math.floor(v / 19) % 19), q(v % 19)]);
  }
  const px = new Uint8ClampedArray(w * h * 4);
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      let r = 0,
        g = 0,
        b = 0;
      for (let j = 0; j < ny; j++) {
        const cy = Math.cos((Math.PI * y * j) / h);
        for (let i = 0; i < nx; i++) {
          const basis = Math.cos((Math.PI * x * i) / w) * cy;
          const c = colors[i + j * nx];
          r += c[0] * basis;
          g += c[1] * basis;
          b += c[2] * basis;
        }
      }
      const o = 4 * (x + y * w);
      px[o] = toSRGB(r);
      px[o + 1] = toSRGB(g);
      px[o + 2] = toSRGB(b);
      px[o + 3] = 255;
    }
  }
  return px;
}

const cache = new Map<string, string>();

/** A data: URL of the blurred preview (cached), or '' when there's none. */
export function blurURL(hash: string | undefined): string {
  if (!hash) return '';
  let url = cache.get(hash);
  if (url === undefined) {
    url = '';
    const px = decode(hash, 32, 32);
    if (px) {
      const c = document.createElement('canvas');
      c.width = c.height = 32;
      c.getContext('2d')!.putImageData(new ImageData(px as Uint8ClampedArray<ArrayBuffer>, 32, 32), 0, 0);
      url = c.toDataURL();
    }
    if (cache.size > 500) cache.clear();
    cache.set(hash, url);
  }
  return url;
}

/** Svelte action: show the blurred preview behind an <img> until the real picture paints. */
export function blur(img: HTMLImageElement, hash: string | undefined) {
  const set = (h: string | undefined) => {
    const u = blurURL(h);
    img.style.backgroundImage = u ? `url(${u})` : '';
    img.style.backgroundSize = '100% 100%';
  };
  set(hash);
  return { update: set };
}

/** The picture's average colour (the blurhash's first component), as [r, g, b] 0–255. */
export function averageColor(hash: string | undefined): [number, number, number] | null {
  if (!hash || hash.length < 6) return null;
  const v = decode83(hash.slice(2, 6));
  return [v >> 16, (v >> 8) & 255, v & 255];
}
