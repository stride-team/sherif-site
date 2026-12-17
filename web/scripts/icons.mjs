// Generates favicon.svg, PNG app icons and site.webmanifest for «Шериф Плюс».
// Run from the web folder: node scripts/icons.mjs
import { writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const at = (p) => fileURLToPath(new URL(p, import.meta.url));
const outDir = at('../public/');

const IVORY = '#F6F4EF';
const NAVY = '#14233B';
const GOLD = '#C9A35B';

// Paths are authored in a 100x120 viewBox.
const SHIELD =
  'M50 3C38 11 22 13 6 10L6 58C6 86 26 104 50 117C74 104 94 86 94 58L94 10C78 13 62 11 50 3Z';
const INNER =
  'M50 13C41 18.5 28 20.5 15 18.5L15 58C15 80 30 96 50 106.5C70 96 85 80 85 58L85 18.5C72 20.5 59 18.5 50 13Z';
const STAR =
  'M50 41L54.11 52.34L66.17 52.75L56.66 60.16L60 71.75L50 65L40 71.75L43.34 60.16L33.83 52.75L45.89 52.34Z';

// Favicon: transparent background, navy outline flips to ivory on dark tabs.
const favicon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-12 -2 124 124"><style>.s{stroke:${NAVY}}@media (prefers-color-scheme:dark){.s{stroke:${IVORY}}}</style><path class="s" d="${SHIELD}" fill="none" stroke-width="6" stroke-linejoin="round"/><path d="${INNER}" fill="none" stroke="${GOLD}" stroke-opacity=".6" stroke-width="2.4"/><path d="${STAR}" fill="${GOLD}"/></svg>
`;
await writeFile(outDir + 'favicon.svg', favicon);
console.log('wrote favicon.svg');

// `fraction` is the share of the icon height the shield occupies.
export function iconSvg(size, fraction) {
  const k = (fraction * size) / 120;
  const ox = (size - 100 * k) / 2;
  const oy = (size - 120 * k) / 2;
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">
<rect width="${size}" height="${size}" fill="${IVORY}"/>
<g transform="translate(${ox} ${oy}) scale(${k})">
<path d="${SHIELD}" fill="none" stroke="${NAVY}" stroke-width="5" stroke-linejoin="round"/>
<path d="${INNER}" fill="none" stroke="${GOLD}" stroke-opacity=".6" stroke-width="2"/>
<path d="${STAR}" fill="${GOLD}"/>
</g>
</svg>`;
}

const targets = [
  { file: 'apple-touch-icon.png', size: 180, fraction: 0.62 },
  { file: 'icon-192.png', size: 192, fraction: 0.62 },
  { file: 'icon-512.png', size: 512, fraction: 0.62 },
  // Maskable: artwork kept within the central 80% safe zone.
  { file: 'icon-maskable-512.png', size: 512, fraction: 0.52 },
];

for (const t of targets) {
  await sharp(Buffer.from(iconSvg(t.size, t.fraction)), { density: 72 * 4 })
    .resize(t.size, t.size)
    .png({ compressionLevel: 9 })
    .toFile(outDir + t.file);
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
