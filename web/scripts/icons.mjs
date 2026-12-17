// Иконки сайта из логотипа агентства (src/assets/brand/logo.png, см. scripts/logo.mjs):
// favicon.ico (16/32/48), favicon-96.png, apple-touch-icon, иконки PWA и site.webmanifest.
// Запуск из web/: node scripts/logo.mjs && node scripts/icons.mjs
import { writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const at = (p) => fileURLToPath(new URL(p, import.meta.url));
const outDir = at('../public/');
const LOGO = at('../src/assets/brand/logo.png');
const IVORY = '#F6F4EF';

/** Логотип высотой h px: уменьшение — lanczos, увеличение — с лёгкой резкостью. */
async function logoAt(h) {
  const { height } = await sharp(LOGO).metadata();
  let img = sharp(LOGO).resize({ height: h, kernel: 'lanczos3' });
  if (h > height) img = img.sharpen({ sigma: 0.6 });
  return img.png().toBuffer();
}

/** Квадрат size×size: логотип по центру, занимает fraction высоты; фон — прозрачный или цвет. */
async function tile(size, fraction, background) {
  const logo = await logoAt(Math.round(size * fraction));
  const bg = background ? { r: 0xf6, g: 0xf4, b: 0xef, alpha: 1 } : { r: 0, g: 0, b: 0, alpha: 0 };
  return sharp({ create: { width: size, height: size, channels: 4, background: bg } })
    .composite([{ input: logo, gravity: 'center' }])
    .png({ compressionLevel: 9 })
    .toBuffer();
}

// favicon: щит почти во всю высоту, фон прозрачный.
const favSizes = [16, 32, 48];
const favPngs = await Promise.all(favSizes.map((s) => tile(s, 1, false)));

// ICO-контейнер с PNG внутри (поддерживают все современные браузеры).
function ico(images, sizes) {
  const head = Buffer.alloc(6 + 16 * images.length);
  head.writeUInt16LE(0, 0);
  head.writeUInt16LE(1, 2);
  head.writeUInt16LE(images.length, 4);
  let offset = head.length;
  images.forEach((img, i) => {
    const e = 6 + 16 * i;
    head.writeUInt8(sizes[i] % 256, e);
    head.writeUInt8(sizes[i] % 256, e + 1);
    head.writeUInt8(0, e + 2);
    head.writeUInt8(0, e + 3);
    head.writeUInt16LE(1, e + 4);
    head.writeUInt16LE(32, e + 6);
    head.writeUInt32LE(img.length, e + 8);
    head.writeUInt32LE(offset, e + 12);
    offset += img.length;
  });
  return Buffer.concat([head, ...images]);
}
await writeFile(outDir + 'favicon.ico', ico(favPngs, favSizes));
console.log('wrote favicon.ico (16, 32, 48)');
await writeFile(outDir + 'favicon-96.png', await tile(96, 1, false));
console.log('wrote favicon-96.png');

// Иконки для телефона и PWA: логотип на светлой плитке.
const targets = [
  { file: 'apple-touch-icon.png', size: 180, fraction: 0.8 },
  { file: 'icon-192.png', size: 192, fraction: 0.8 },
  { file: 'icon-512.png', size: 512, fraction: 0.8 },
  // Maskable: рисунок внутри центральной безопасной зоны (80%).
  { file: 'icon-maskable-512.png', size: 512, fraction: 0.62 },
];
for (const t of targets) {
  await writeFile(outDir + t.file, await tile(t.size, t.fraction, true));
  console.log(`wrote ${t.file} (${t.size}x${t.size})`);
}

const manifest = {
  name: 'Шериф Плюс — охранно-детективное агентство',
  short_name: 'Шериф Плюс',
  lang: 'ru',
  start_url: '/',
  display: 'browser',
  background_color: IVORY,
  theme_color: IVORY,
  icons: [
    { src: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png', purpose: 'any' },
    { src: '/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
    { src: '/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
    { src: '/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
  ],
};
await writeFile(outDir + 'site.webmanifest', JSON.stringify(manifest, null, 2) + '\n');
console.log('wrote site.webmanifest');
