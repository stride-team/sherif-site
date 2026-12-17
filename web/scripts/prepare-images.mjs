// Одноразовая подготовка исходных фото: естественный цвет, мягкая единая коррекция, обрезка.
// Запуск: node scripts/prepare-images.mjs <папка-с-исходниками>
// В папке: img2.webp (кадр для «Личной охраны») и ig/ig-*.jpg (фото из Instagram агентства).
// Результат лежит в src/assets/photos и уже закоммичен; Astro делает из него AVIF/WebP.
import sharp from 'sharp';
import { mkdir, rm } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const from = process.argv[2];
if (!from) {
  console.error('Укажите папку с исходниками: img2.webp и ig/*.jpg');
  process.exit(1);
}
const out = fileURLToPath(new URL('../src/assets/photos/', import.meta.url));
await mkdir(out, { recursive: true });

// Тёмные сгенерированные кадры прошлой версии больше не используются.
for (const old of ['badge.jpg', 'tower.jpg', 'case.jpg']) await rm(join(out, old), { force: true });

// Единый тон: чуть мягче насыщенность, лёгкий подъём теней, без цветовых фильтров.
const grade = (img, { sat = 0.94, bright = 1.02, sharpen = true } = {}) => {
  let x = img.modulate({ saturation: sat, brightness: bright }).linear(1.03, 2);
  if (sharpen) x = x.sharpen({ sigma: 0.6, m1: 0.4, m2: 1.2 });
  return x;
};

async function save(img, name, quality = 90) {
  const info = await img.jpeg({ quality, mozjpeg: true, chromaSubsampling: '4:4:4' }).toFile(join(out, name));
  console.log(name.padEnd(24), `${info.width}x${info.height}`, `${Math.round(info.size / 1024)} КБ`);
}

await save(grade(sharp(join(from, 'img2.webp')), { bright: 1.06, sharpen: false }), 'guard.jpg');

// Фото из Instagram агентства (sherif.kg).
const ig = [
  ['dog-water'], ['dog-lake'], ['dog-portrait'], ['dog-collar'], ['dog-grass'], ['dog-puppy'],
  ['k9-training', { trim: true }], ['dog-rock'], ['dog-snow'], ['k9-handler', { cropBottom: 0.08 }],
  ['car-dog'], ['car-suv', { trim: true }], ['car-hummer-team'], ['car-hummer'],
  ['team-uniform'], ['team-helmets'], ['team-line'],
];
for (const [name, opt = {}] of ig) {
  let img = sharp(join(from, 'ig', `ig-${name}.jpg`));
  if (opt.trim) img = sharp(await img.trim({ threshold: 24 }).toBuffer());
  if (opt.cropBottom) {
    const m = await img.metadata();
    img = img.extract({ left: 0, top: 0, width: m.width, height: Math.round(m.height * (1 - opt.cropBottom)) });
    img = sharp(await img.toBuffer());
  }
  await save(grade(img), `ig-${name}.jpg`, 92);
}
