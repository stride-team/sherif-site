// Логотип агентства: вырезает щит из чёрного фона исходника → прозрачный PNG.
// Запуск из web/: node scripts/logo.mjs
//
// Исходник: src/assets/brand/logo-source.png (щит на чёрном фоне, 150×150).
// Фон находится заливкой от краёв по тёмным пикселям; внутренность щита
// (тоже тёмная) не затрагивается — её отделяет светлая рамка. Свечение рамки
// снаружи переводится в полупрозрачный светлый слой («как свет поверх чёрного»),
// поэтому край чистый и на светлом, и на тёмном фоне.
// Результат: src/assets/brand/logo.png (для сайта) и public/logo.png (для JSON-LD).
import sharp from 'sharp';
import { fileURLToPath } from 'node:url';

const at = (p) => fileURLToPath(new URL(p, import.meta.url));
const SRC = at('../src/assets/brand/logo-source.png');

const { data, info } = await sharp(SRC).removeAlpha().raw().toBuffer({ resolveWithObject: true });
const { width: W, height: H } = info;
const N = W * H;
const max = (i) => Math.max(data[i * 3], data[i * 3 + 1], data[i * 3 + 2]);

// 1. Фон: заливка от краёв по пикселям темнее порога.
const DARK = 72;
const outside = new Uint8Array(N);
const queue = [];
const push = (i) => {
  if (!outside[i] && max(i) < DARK) {
    outside[i] = 1;
    queue.push(i);
  }
};
for (let x = 0; x < W; x++) push(x), push((H - 1) * W + x);
for (let y = 0; y < H; y++) push(y * W), push(y * W + W - 1);
while (queue.length) {
  const i = queue.pop();
  const x = i % W, y = (i / W) | 0;
  if (x > 0) push(i - 1);
  if (x < W - 1) push(i + 1);
  if (y > 0) push(i - W);
  if (y < H - 1) push(i + W);
}

// 2. Полоса у внешнего края рамки (до 2 px от фона) — тоже «свет поверх чёрного».
const near = new Uint8Array(N);
for (let i = 0; i < N; i++) {
  if (outside[i]) continue;
  const x = i % W, y = (i / W) | 0;
  for (let dy = -2; dy <= 2 && !near[i]; dy++) {
    for (let dx = -2; dx <= 2; dx++) {
      const xx = x + dx, yy = y + dy;
      if (xx >= 0 && yy >= 0 && xx < W && yy < H && outside[yy * W + xx]) {
        near[i] = 1;
        break;
      }
    }
  }
}

const smooth = (v, a, b) => {
  const t = Math.min(1, Math.max(0, (v - a) / (b - a)));
  return t * t * (3 - 2 * t);
};

const rgba = Buffer.alloc(N * 4);
let x0 = W, y0 = H, x1 = 0, y1 = 0;
for (let i = 0; i < N; i++) {
  let r = data[i * 3], g = data[i * 3 + 1], b = data[i * 3 + 2];
  let a = 1;
  if (outside[i] || near[i]) {
    // Пиксель = цвет · α поверх чёрного → цвет = пиксель / α.
    a = smooth(max(i), outside[i] ? 24 : 40, outside[i] ? 200 : 150);
    if (a > 0) {
      r = Math.min(255, r / a);
      g = Math.min(255, g / a);
      b = Math.min(255, b / a);
    }
  }
  const A = Math.round(a * 255);
  rgba[i * 4] = r;
  rgba[i * 4 + 1] = g;
  rgba[i * 4 + 2] = b;
  rgba[i * 4 + 3] = A;
  if (A > 24) {
    const x = i % W, y = (i / W) | 0;
    if (x < x0) x0 = x;
    if (y < y0) y0 = y;
    if (x > x1) x1 = x;
    if (y > y1) y1 = y;
  }
}

// 3. Обрезка по щиту с запасом 2 px.
const P = 2;
const left = Math.max(0, x0 - P), top = Math.max(0, y0 - P);
const cw = Math.min(W, x1 + P + 1) - left, ch = Math.min(H, y1 + P + 1) - top;
const cut = await sharp(rgba, { raw: { width: W, height: H, channels: 4 } })
  .extract({ left, top, width: cw, height: ch })
  .png({ compressionLevel: 9 })
  .toBuffer();

for (const out of ['../src/assets/brand/logo.png', '../public/logo.png']) {
  await sharp(cut).toFile(at(out));
}
const inside = N - outside.reduce((s, v) => s + v, 0);
console.log(`логотип ${cw}×${ch}, щит ${inside} px из ${N}, фон удалён`);
