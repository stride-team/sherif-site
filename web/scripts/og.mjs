// Превью для соцсетей (Open Graph): 1200×630 JPEG → public/og.jpg.
// Запуск из web/: node scripts/og.mjs
//
// Текст рисуется контурами шрифта сайта Manrope (@fontsource-variable/manrope): librsvg не умеет
// @font-face/WOFF2, поэтому глифы переводятся в <path> через fontkitten — транзитивную зависимость
// Astro (в package.json не объявлен, используются внутренние поля, поэтому всё завёрнуто в try).
// Если это не сработает, используем системные шрифты Windows (Segoe UI / Arial).
import sharp from 'sharp';
import { readFile, mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const W = 1200, H = 630, PAD = 72;
const C = { bg: '#F6F4EF', ink: '#14233B', gold: '#C9A35B', goldText: '#8C6526', mute: '#5B6576' };
const at = (p) => fileURLToPath(new URL(p, import.meta.url));

// ── геометрия щита из src/data/shield.ts (без TS-импорта, просто вычитываем строки)
const shieldSrc = await readFile(at('../src/data/shield.ts'), 'utf8');
const shieldPath = (name) => shieldSrc.match(new RegExp(`${name}\\s*=\\s*'([^']+)'`))[1];
const SHIELD = shieldPath('SHIELD'), INNER = shieldPath('INNER'), STAR = shieldPath('STAR');

// ── фото справа: cover-кроп в скруглённый прямоугольник
const PH = { x: 664, y: 52, w: W - 664 - 52, h: H - 104, r: 28 };
const photoRaw = await sharp(at('../src/assets/photos/ig-car-dog.jpg'))
  .resize(PH.w, PH.h, { fit: 'cover', position: 'attention' })
  .toColourspace('srgb')
  .toBuffer();
const photo = await sharp(photoRaw)
  .composite([{
    input: Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" width="${PH.w}" height="${PH.h}"><rect width="${PH.w}" height="${PH.h}" rx="${PH.r}" fill="#fff"/></svg>`),
    blend: 'dest-in',
  }])
  .png()
  .toBuffer();

// ── текст контурами: вариативные WOFF2 → SVG path
async function outlineFonts() {
  const { create } = await import('fontkitten');
  const dir = at('../node_modules/@fontsource-variable/');
  // fontkitten.getVariation() не работает с WOFF2, поэтому дельты gvar применяем сами.
  async function face(files, axes) {
    return Promise.all(files.map(async (f) => {
      const buf = await readFile(dir + f);
      const base = create(buf);
      base.getGlyph(0); // распаковывает трансформированную таблицу glyf
      const coords = base.fvar.axis.map((a) => Math.max(a.minValue, Math.min(a.maxValue, axes[a.axisTag.trim()] ?? a.defaultValue)));
      const v = new base.constructor(new base.stream.constructor(buf), coords);
      v._transformedGlyphs = base._transformedGlyphs;
      const Point = base._transformedGlyphs.find((g) => g.points).points[0].constructor;
      return { base, v, Point, upm: base.unitsPerEm };
    }));
  }
  function contours(f, gid) {
    const g = f.base._transformedGlyphs[gid];
    if (!g || !g.numberOfContours) return [];
    const adv = f.base.getGlyph(gid).advanceWidth;
    const phantom = () => [new f.Point(false, true, 0, 0), new f.Point(false, true, adv, 0), new f.Point(false, true, 0, 0), new f.Point(false, true, 0, 0)];
    if (g.numberOfContours > 0) {
      const pts = [...g.points.map((p) => p.copy()), ...phantom()];
      f.v._variationProcessor.transformPoints(gid, pts);
      pts.length -= 4;
      const out = []; let cur = [];
      for (const p of pts) { cur.push(p); if (p.endContour) { out.push(cur); cur = []; } }
      return out;
    }
    // составной глиф (кириллица часто ссылается на латиницу): смещения компонентов тоже вариативны
    const offs = [...g.components.map((c) => new f.Point(true, true, c.dx, c.dy)), ...phantom()];
    f.v._variationProcessor.transformPoints(gid, offs);
    return g.components.flatMap((c, i) => {
      const sx = c.scaleX ?? 1, sy = c.scaleY ?? 1, s01 = c.scale01 ?? 0, s10 = c.scale10 ?? 0;
      return contours(f, c.glyphID).map((ct) => ct.map((p) => ({
        onCurve: p.onCurve, x: p.x * sx + p.y * s01 + offs[i].x, y: p.y * sy + p.x * s10 + offs[i].y,
      })));
    });
  }
  const r = (n) => Math.round(n * 100) / 100;
  function toD(cts, k, ox, oy) {
    const X = (p) => r(ox + p.x * k), Y = (p) => r(oy - p.y * k);
    let d = '';
    for (const c of cts) {
      const n = c.length;
      if (!n) continue;
      let s = c.findIndex((p) => p.onCurve), start;
      if (s < 0) { start = { x: (c[0].x + c[n - 1].x) / 2, y: (c[0].y + c[n - 1].y) / 2 }; s = 0; } else { start = c[s]; s += 1; }
      d += `M${X(start)} ${Y(start)}`;
      let q = null;
      for (let i = 0; i < n; i++) {
        const p = c[(s + i) % n];
        if (p === start) continue;
        if (p.onCurve) { d += q ? `Q${X(q)} ${Y(q)} ${X(p)} ${Y(p)}` : `L${X(p)} ${Y(p)}`; q = null; }
        else { if (q) d += `Q${X(q)} ${Y(q)} ${r(ox + (q.x + p.x) / 2 * k)} ${r(oy - (q.y + p.y) / 2 * k)}`; q = p; }
      }
      d += q ? `Q${X(q)} ${Y(q)} ${X(start)} ${Y(start)}Z` : 'Z';
    }
    return d;
  }
  // Возвращает функцию рисования строки: { d, width }; tracking — в em, как letter-spacing в CSS.
  const typeset = (fonts) => (str, { x = 0, y = 0, size, tracking = 0 }) => {
    let pen = x, d = '';
    for (const ch of str) {
      const cp = ch.codePointAt(0);
      const f = fonts.find((ff) => ff.v.hasGlyphForCodePoint(cp)) ?? fonts[0];
      const k = size / f.upm;
      const g = f.v.glyphForCodePoint(cp);
      d += toD(contours(f, g.id), k, pen, y);
      pen += g.advanceWidth * k + tracking * size;
    }
    return { d, width: pen - x - tracking * size };
  };
  const mp = ['cyrillic', 'latin'].map((s) => `manrope/files/manrope-${s}-wght-normal.woff2`);
  return {
    bold: typeset(await face(mp, { wght: 700 })),
    medium: typeset(await face(mp, { wght: 500 })),
    semi: typeset(await face(mp, { wght: 600 })),
  };
}

// ── композиция
const T = {
  logoY: 60, markH: 46,
  wm: { size: 20, tracking: 0.22 },
  h: { size: 92, lh: 1.04, tracking: -0.02 },
  g: { size: 36, tracking: -0.005 },
  sub: { size: 19, tracking: 0 },
};
const h1 = 270, h2 = h1 + T.h.size * T.h.lh, gy = h2 + 66, ruleY = gy + 38, subY = ruleY + 52;

const markW = T.markH * 100 / 120;
const mark = `<g transform="translate(${PAD} ${T.logoY}) scale(${T.markH / 120})">
  <path d="${SHIELD}" fill="none" stroke="${C.ink}" stroke-width="5" stroke-linejoin="round"/>
  <path d="${INNER}" fill="none" stroke="${C.gold}" stroke-width="2" opacity=".6"/>
  <path d="${STAR}" fill="${C.gold}"/>
</g>`;
const wmX = PAD + markW + 18, wmY = T.logoY + T.markH / 2 + T.wm.size * 0.36;

let text, mode;
try {
  const F = await outlineFonts();
  const l1 = F.bold('Охрана', { x: PAD, y: h1, ...T.h });
  const l2 = F.bold('в Бишкеке', { x: PAD, y: h2, ...T.h });
  const g = F.semi('спокойно и по договору', { x: PAD, y: gy, ...T.g });
  const wm = F.bold('ШЕРИФ ПЛЮС', { x: wmX, y: wmY, ...T.wm });
  const sub = F.medium('Личная охрана · Охрана имущества · Инкассация', { x: PAD, y: subY, ...T.sub });
  const right = PAD + Math.max(l1.width, l2.width, g.width, sub.width);
  console.log(`текст до x=${Math.round(right)} px (фото с x=${PH.x})`);
  if (right > PH.x - 24) console.warn('ВНИМАНИЕ: текст подходит вплотную к фото');
  text = `
  <path d="${l1.d}${l2.d}" fill="${C.ink}"/>
  <path d="${g.d}" fill="${C.goldText}"/>
  <path d="${wm.d}" fill="${C.ink}"/>
  <path d="${sub.d}" fill="${C.mute}"/>`;
  mode = 'контуры Manrope (wght 700/600/500 через gvar)';
} catch (err) {
  console.warn('Контуры шрифтов недоступны, беру системные:', err.message);
  const sans = `'Segoe UI', Arial, sans-serif`;
  text = `
  <text x="${PAD}" y="${h1}" font-family="${sans}" font-weight="700" font-size="${T.h.size}" fill="${C.ink}">Охрана</text>
  <text x="${PAD}" y="${h2}" font-family="${sans}" font-weight="700" font-size="${T.h.size}" fill="${C.ink}">в Бишкеке</text>
  <text x="${PAD}" y="${gy}" font-family="${sans}" font-weight="600" font-size="${T.g.size}" fill="${C.goldText}">спокойно и по договору</text>
  <text x="${wmX}" y="${wmY}" font-family="${sans}" font-weight="700" font-size="${T.wm.size}" letter-spacing="${T.wm.size * T.wm.tracking}" fill="${C.ink}">ШЕРИФ ПЛЮС</text>
  <text x="${PAD}" y="${subY}" font-family="${sans}" font-size="${T.sub.size}" fill="${C.mute}">Личная охрана · Охрана имущества · Инкассация</text>`;
  mode = 'системные шрифты';
}

const overlay = `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">
  ${mark}
  <rect x="${PAD}" y="${ruleY}" width="64" height="3" rx="1.5" fill="${C.gold}"/>
  ${text}
</svg>`;

await mkdir(at('../public/'), { recursive: true });
const out = at('../public/og.jpg');
const info = await sharp({ create: { width: W, height: H, channels: 3, background: C.bg } })
  .composite([
    { input: photo, left: PH.x, top: PH.y },
    { input: Buffer.from(overlay), top: 0, left: 0 },
  ])
  .jpeg({ quality: 86, mozjpeg: true, progressive: true, chromaSubsampling: '4:4:4' })
  .toFile(out);
console.log(`og.jpg ${info.width}×${info.height}, ${info.size} байт (${mode})`);
