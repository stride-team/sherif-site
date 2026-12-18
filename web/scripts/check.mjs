// Аудит собранного статического сайта (web/dist) без зависимостей.
// Запуск: node scripts/check.mjs [папка-dist]   (по умолчанию web/dist рядом со скриптом)
// Печатает отчёт по страницам; код выхода 1, если есть хотя бы одна ERROR.
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const WEB_DIR = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const DIST = process.argv[2] ? resolve(process.argv[2]) : join(WEB_DIR, 'dist');
const KB = 1024;
const LIMIT = { html: 150 * KB, image: 400 * KB, js: 120 * KB };
const IMAGE_RE = /\.(png|jpe?g|webp|avif|gif|svg|ico)$/i;
const URL_ATTRS = ['href', 'src', 'srcset', 'imagesrcset', 'poster', 'xlink:href'];
const ID_LIST_ATTRS = ['aria-controls', 'aria-labelledby', 'aria-describedby'];
const BASE = 'https://site.invalid';

// ---------- helpers ----------
const paint = (code) => (s) => (process.stdout.isTTY ? `\x1b[${code}m${s}\x1b[0m` : String(s));
const [red, yellow, green, dim, bold] = [31, 33, 32, 2, 1].map(paint);
const fmt = (n) => (n < KB ? `${n} B` : n < KB * KB ? `${(n / KB).toFixed(1)} KB` : `${(n / KB / KB).toFixed(2)} MB`);
const safeDecode = (s) => { try { return decodeURIComponent(s); } catch { return s; } };
const toUrl = (s, base = BASE) => { try { return new URL(s, base); } catch { return null; } };
const absoluteUrl = (s) => { try { return new URL(s); } catch { return null; } };
const isInternal = (u) => u.startsWith('/') && !u.startsWith('//');
const isJsType = (t) => !t || t === 'module' || /javascript|ecmascript/i.test(t);
const relList = (t) => (t.attrs.rel ?? '').toLowerCase().split(/\s+/);
const ENTITIES = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", nbsp: ' ' };
const decodeEntities = (s) =>
  s.replace(/&(#x[\da-f]+|#\d+|[a-z]+);/gi, (m, e) => {
    if (e[0] !== '#') return ENTITIES[e.toLowerCase()] ?? m;
    const cp = e[1] === 'x' || e[1] === 'X' ? parseInt(e.slice(2), 16) : Number(e.slice(1));
    return cp <= 0x10ffff ? String.fromCodePoint(cp) : m;
  });

// ---------- report ----------
const groups = new Map(); // group -> Map(key -> { level, msg, count })
let errors = 0;
let warnings = 0;
function report(group, level, msg) {
  if (!groups.has(group)) groups.set(group, new Map());
  const g = groups.get(group);
  const key = `${level}\0${msg}`;
  if (g.has(key)) return void g.get(key).count++;
  g.set(key, { level, msg, count: 1 });
  if (level === 'error') errors++;
  else warnings++;
}

// ---------- files ----------
if (!existsSync(DIST) || !statSync(DIST).isDirectory()) {
  console.error(red(`ERROR  dist directory not found: ${DIST} (run \`npm run build\` first)`));
  process.exit(1);
}
const walk = (dir) =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const abs = join(dir, e.name);
    if (e.isDirectory()) return walk(abs);
    return e.isFile() ? [{ abs, rel: relative(DIST, abs).split(sep).join('/'), size: statSync(abs).size }] : [];
  });
const files = walk(DIST);
const fileByRel = new Map(files.map((f) => [f.rel, f])); // точное совпадение регистра, как на Linux-сервере
const textCache = new Map();
const read = (f) => textCache.get(f.rel) ?? textCache.set(f.rel, readFileSync(f.abs, 'utf8')).get(f.rel);
const gzCache = new Map();
const gzFile = (f) => gzCache.get(f.rel) ?? gzCache.set(f.rel, gzipSync(readFileSync(f.abs), { level: 9 }).length).get(f.rel);
const gzText = (s) => (s ? gzipSync(Buffer.from(s), { level: 9 }).length : 0);

/** Путь сайта ("/uslugi/x/", "/_astro/a.css") -> запись файла в dist или null. */
function resolvePath(pathname) {
  const rel = safeDecode(pathname).slice(1);
  return fileByRel.get(rel === '' || rel.endsWith('/') ? `${rel}index.html` : rel) ?? null;
}

// ---------- HTML tokenizer ----------
const TAG_RE = /<([a-z][^\s/>]*)((?:"[^"]*"|'[^']*'|[^'">])*)>/gi;
const ATTR_RE = /([^\s"'<>/=]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/g;
function tokenize(html) {
  return [...html.matchAll(TAG_RE)].map((m) => {
    const attrs = Object.create(null);
    for (const a of m[2].matchAll(ATTR_RE)) {
      const name = a[1].toLowerCase();
      if (!(name in attrs)) attrs[name] = decodeEntities(a[2] ?? a[3] ?? a[4] ?? '');
    }
    return { name: m[1].toLowerCase(), attrs };
  });
}

/** full: без комментариев и тел script/style; outer: вдобавок без <template>…</template>. */
function prepare(raw) {
  const inline = { js: '', css: '' };
  const full = raw
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/<(script|style)\b([^>]*)>([\s\S]*?)<\/\1\s*>/gi, (_, tag, attrs, body) => {
      if (tag.toLowerCase() === 'style') inline.css += body;
      else if (isJsType(tokenize(`<s${attrs}>`)[0]?.attrs.type)) inline.js += body;
      return `<${tag}${attrs}></${tag}>`;
    });
  let outer = full;
  let prev;
  do { // снимаем шаблоны изнутри наружу, чтобы вложенные не ломали поиск
    prev = outer;
    outer = outer.replace(/<template\b[^>]*>(?:(?!<template\b)[\s\S])*?<\/template\s*>/gi, '');
  } while (outer !== prev);
  return { full, outer, inline };
}

// ---------- pages ----------
const pageUrl = (rel) => `/${rel.replace(/(^|\/)index\.html$/, '$1')}`;
const pages = files
  .filter((f) => f.rel.endsWith('.html'))
  .map((f) => {
    const { full, outer, inline } = prepare(read(f));
    const all = tokenize(full);
    const out = tokenize(outer);
    const ids = new Map();
    for (const t of out) if (t.attrs.id) ids.set(t.attrs.id, (ids.get(t.attrs.id) ?? 0) + 1);
    const metas = all.filter((t) => t.name === 'meta');
    const meta = (key, val) => metas.find((t) => t.attrs[key]?.toLowerCase() === val)?.attrs.content?.trim();
    const titleM = full.replace(/<svg\b[\s\S]*?<\/svg\s*>/gi, '').match(/<title\b[^>]*>([\s\S]*?)<\/title\s*>/i);
    return {
      ...f, url: pageUrl(f.rel), is404: f.rel === '404.html', all, out, ids, inline,
      title: titleM ? decodeEntities(titleM[1].replace(/<[^>]*>/g, '')).trim() : '',
      description: meta('name', 'description') ?? '',
      ogTitle: meta('property', 'og:title') ?? meta('name', 'og:title'),
      ogDescription: meta('property', 'og:description') ?? meta('name', 'og:description'),
      ogUrl: meta('property', 'og:url'),
      ogImage: meta('property', 'og:image'),
      noindex: /\b(?:noindex|none)\b/i.test(meta('name', 'robots') ?? ''),
      csp: metas.some((t) => t.attrs['http-equiv']?.toLowerCase() === 'content-security-policy' && t.attrs.content?.trim()),
      canonical: all.find((t) => t.name === 'link' && relList(t).includes('canonical'))?.attrs.href,
    };
  })
  .sort((a, b) => (a.url < b.url ? -1 : a.url > b.url ? 1 : 0));
const pageByRel = new Map(pages.map((p) => [p.rel, p]));

/** Страницы с одинаковым значением поля (404 не участвует). */
function duplicates(field) {
  const seen = new Map();
  for (const p of pages) if (!p.is404 && p[field]) seen.set(p[field], [...(seen.get(p[field]) ?? []), p.url]);
  return seen;
}
const dupTitles = duplicates('title');
const dupDescriptions = duplicates('description');

function checkInternalUrl(tag, attr, value, E) {
  const u = toUrl(value);
  if (!u) return E(`unparsable ${attr}="${value}" on <${tag.name}>`);
  const last = u.pathname.split('/').pop();
  if (!u.pathname.endsWith('/') && !last.includes('.')) {
    const fixed = resolvePath(`${u.pathname}/`);
    return E(`link without trailing slash: ${value}${fixed ? ` (use ${u.pathname}/)` : ' (no such page either)'}`);
  }
  const target = resolvePath(u.pathname);
  if (!target) return E(`broken ${attr}="${value}" on <${tag.name}> (no file in dist)`);
  const id = safeDecode(u.hash.slice(1));
  const tp = pageByRel.get(target.rel);
  if (id && id !== 'top' && tp && !tp.ids.has(id)) E(`${value}: #${id} does not exist on ${tp.url}`);
}

function checkPage(p) {
  const E = (m) => report(p.url, 'error', m);
  const W = (m) => report(p.url, 'warn', m);

  const lang = p.all.find((t) => t.name === 'html')?.attrs.lang;
  if (lang !== 'ru') E(`<html lang="ru"> missing (lang=${lang === undefined ? 'none' : `"${lang}"`})`);
  const h1 = p.out.filter((t) => t.name === 'h1').length;
  if (h1 !== 1) E(`expected exactly one <h1>, found ${h1}`);

  if (!p.title) E('<title> is missing or empty');
  else if (!p.is404 && dupTitles.get(p.title).length > 1)
    E(`<title> "${p.title}" is also used by ${dupTitles.get(p.title).filter((u) => u !== p.url).join(', ')}`);
  if (!p.description) E('meta description is missing or empty');
  else if (!p.is404 && dupDescriptions.get(p.description).length > 1)
    E(`meta description duplicated on ${dupDescriptions.get(p.description).filter((u) => u !== p.url).join(', ')}`);

  if (p.canonical === undefined) {
    if (!p.is404) E('<link rel="canonical"> is missing');
  } else {
    const c = absoluteUrl(p.canonical);
    if (!c || c.protocol !== 'https:' || c.username || c.password || c.search || c.hash || !c.pathname.endsWith('/'))
      E(`canonical must be an absolute https URL ending in "/": "${p.canonical}"`);
    else if (!p.is404 && c.pathname !== p.url) E(`canonical points to ${c.pathname}, page is ${p.url}`);
  }
  if (!p.csp) E('CSP <meta http-equiv="content-security-policy"> is missing');

  // Атрибуты по всему документу, включая содержимое <template>.
  for (const t of p.all) {
    if ('style' in t.attrs) E(`style="" attribute on <${t.name}>`);
    for (const a of Object.keys(t.attrs)) if (/^on[a-z]+$/.test(a)) E(`inline event handler ${a}="" on <${t.name}>`);
    if (t.name === 'img' && !('alt' in t.attrs)) E(`<img src="${t.attrs.src ?? '?'}"> has no alt attribute`);
    if (t.attrs.target?.toLowerCase() === '_blank' && !relList(t).includes('noopener'))
      E(`target="_blank" without rel="noopener": ${t.attrs.href ?? `<${t.name}>`}`);
    for (const attr of URL_ATTRS) {
      const v = t.attrs[attr]?.trim();
      if (!v) continue;
      const urls = attr.endsWith('srcset') ? v.split(',').map((s) => s.trim().split(/\s+/)[0]).filter(Boolean) : [v];
      for (const u of urls) if (isInternal(u)) checkInternalUrl(t, attr, u, E);
    }
  }

  // id и ссылки на id — только вне <template>.
  for (const [id, n] of p.ids) if (n > 1) E(`duplicate id="${id}" (${n}x outside <template>)`);
  for (const t of p.out) {
    const refs = [];
    for (const a of ID_LIST_ATTRS) for (const id of (t.attrs[a] ?? '').split(/\s+/).filter(Boolean)) refs.push([a, id]);
    if ((t.name === 'label' || t.name === 'output') && t.attrs.for) for (const id of t.attrs.for.split(/\s+/)) refs.push(['for', id]);
    for (const a of ['href', 'xlink:href']) {
      const h = t.attrs[a];
      if (h?.startsWith('#') && h.length > 1 && h !== '#top') refs.push([a, safeDecode(h.slice(1))]);
    }
    for (const [a, id] of refs) if (!p.ids.has(id)) E(`<${t.name} ${a}="${a.startsWith('aria') || a === 'for' ? id : `#${id}`}"> points to a missing id`);
  }

  // Предупреждения.
  if (p.size > LIMIT.html) W(`HTML is ${fmt(p.size)} (> ${fmt(LIMIT.html)})`);
  if (!p.ogTitle) W('og:title is missing or empty');
  if (!p.ogDescription) W('og:description is missing or empty');
  if (!p.is404 && p.canonical && p.ogUrl !== p.canonical) E('og:url does not match the canonical');
  const ogImage = p.ogImage && absoluteUrl(p.ogImage);
  if (!ogImage || ogImage.protocol !== 'https:') E('og:image must be an absolute https URL');
  else if (p.canonical && ogImage.origin === absoluteUrl(p.canonical)?.origin && !resolvePath(ogImage.pathname))
    E(`og:image asset is missing: ${ogImage.pathname}`);
  let prevLevel = 0;
  for (const t of p.out) {
    const level = /^h([1-6])$/.exec(t.name)?.[1];
    if (!level) continue;
    if (prevLevel && +level > prevLevel + 1) W(`heading level skip: h${prevLevel} -> h${level}`);
    prevLevel = +level;
  }
  p.weight = weigh(p);
  if (p.weight.js > LIMIT.js) W(`JS on page is ${fmt(p.weight.js)} uncompressed (> ${fmt(LIMIT.js)})`);
}

// ---------- page weight (HTML + CSS + JS, со статическими import-ами) ----------
const IMPORT_RE = /\b(?:import|export)\s*(?:[\w$*{}\s,]*?\bfrom\s*)?["']([^"'\n]+)["']/g;
function jsClosure(entries) {
  const seen = new Map();
  const stack = [...entries];
  while (stack.length) {
    const f = stack.pop();
    if (seen.has(f.rel)) continue;
    seen.set(f.rel, f);
    for (const m of read(f).matchAll(IMPORT_RE)) {
      const u = toUrl(m[1], `${BASE}/${f.rel}`);
      const dep = u?.origin === BASE && resolvePath(u.pathname);
      if (dep && /\.m?js$/.test(dep.rel)) stack.push(dep);
    }
  }
  return [...seen.values()];
}
function weigh(p) {
  const css = new Map();
  const js = new Map();
  const asset = (href) => (href && isInternal(href) ? resolvePath(toUrl(href)?.pathname ?? '') : null);
  for (const t of p.all) {
    const rel = relList(t);
    const f = t.name === 'script' && isJsType(t.attrs.type) ? asset(t.attrs.src)
      : t.name === 'link' && (rel.includes('stylesheet') || rel.includes('modulepreload')) ? asset(t.attrs.href) : null;
    if (f) (rel.includes('stylesheet') ? css : js).set(f.rel, f);
  }
  const sum = (list, key) => list.reduce((n, f) => n + (key === 'gz' ? gzFile(f) : f.size), 0);
  const jsFiles = jsClosure(js.values());
  const cssFiles = [...css.values()];
  return {
    html: p.size, htmlGz: gzFile(p),
    css: sum(cssFiles) + Buffer.byteLength(p.inline.css), cssGz: sum(cssFiles, 'gz') + gzText(p.inline.css),
    js: sum(jsFiles) + Buffer.byteLength(p.inline.js), jsGz: sum(jsFiles, 'gz') + gzText(p.inline.js),
  };
}

// ---------- run checks ----------
for (const p of pages) checkPage(p);
if (!pages.length) report('(site)', 'error', 'no HTML pages found in dist');

const sitemap = fileByRel.get('sitemap.xml');
if (!sitemap) report('/sitemap.xml', 'error', 'sitemap.xml is missing');
else {
  const xml = read(sitemap);
  if (!/<urlset\b[\s\S]*<\/urlset>\s*$/.test(xml)) report('/sitemap.xml', 'error', 'no complete <urlset>…</urlset> element');
  const locs = [...xml.matchAll(/<loc>\s*([\s\S]*?)\s*<\/loc>/g)].map((m) => decodeEntities(m[1]));
  if (!locs.length) report('/sitemap.xml', 'error', 'no <loc> entries');
  const seen = new Set();
  let sitemapOrigin;
  for (const loc of locs) {
    const u = absoluteUrl(loc);
    if (seen.has(loc)) report('/sitemap.xml', 'error', `duplicate <loc>: ${loc}`);
    seen.add(loc);
    if (!u || u.protocol !== 'https:' || u.username || u.password || u.search || u.hash) {
      report('/sitemap.xml', 'error', `<loc> must be an absolute https URL without credentials, query or fragment: ${loc}`);
      continue;
    }
    sitemapOrigin ??= u.origin;
    if (u.origin !== sitemapOrigin) report('/sitemap.xml', 'error', `<loc> ${loc} is on a different origin from ${sitemapOrigin}`);
    const page = pageByRel.get(resolvePath(u.pathname)?.rel);
    if (!page) report('/sitemap.xml', 'error', `<loc> ${loc} has no page in dist`);
    else if (page.is404 || page.noindex) report('/sitemap.xml', 'error', `<loc> ${loc} is not indexable`);
    else if (loc !== page.canonical) report('/sitemap.xml', 'error', `<loc> ${loc} does not match page canonical ${page.canonical ?? '(missing)'}`);
  }
  for (const page of pages) {
    if (!page.is404 && !page.noindex && page.canonical && !seen.has(page.canonical))
      report('/sitemap.xml', 'error', `page ${page.url} is missing from sitemap.xml`);
  }
}
for (const f of files)
  if (IMAGE_RE.test(f.rel) && f.size > LIMIT.image) report('(assets)', 'warn', `image ${f.rel} is ${fmt(f.size)} (> ${fmt(LIMIT.image)})`);

// ---------- output ----------
console.log(bold(`Audit of ${relative(process.cwd(), DIST) || '.'}`));
const groupOrder = [...pages.map((p) => p.url), '/sitemap.xml', '(assets)', '(site)'];
for (const g of new Set([...groupOrder, ...groups.keys()])) {
  const items = [...(groups.get(g)?.values() ?? [])].sort((a, b) => (a.level === b.level ? 0 : a.level === 'error' ? -1 : 1));
  if (!items.length) {
    if (pages.some((p) => p.url === g) || (g === '/sitemap.xml' && sitemap)) console.log(`${green('ok   ')} ${g}`);
    continue;
  }
  console.log(`${items.some((i) => i.level === 'error') ? red('FAIL ') : yellow('warn ')} ${bold(g)}`);
  for (const i of items)
    console.log(`  ${i.level === 'error' ? red('ERROR') : yellow('WARN ')} ${i.msg}${i.count > 1 ? dim(` (x${i.count})`) : ''}`);
}

const total = files.reduce((n, f) => n + f.size, 0);
console.log(`\n${bold('Summary')}`);
console.log(`  pages: ${pages.length}   dist: ${fmt(total)} in ${files.length} files`);
console.log('  largest files:');
for (const f of [...files].sort((a, b) => b.size - a.size).slice(0, 5)) console.log(`    ${fmt(f.size).padStart(9)}  ${f.rel}`);
const cell = (raw, gz) => `${fmt(raw)} / ${fmt(gz)}`.padEnd(22);
const width = Math.max(4, ...pages.map((p) => p.url.length)) + 2;
console.log(`  ${'page'.padEnd(width)}${'HTML raw / gzip'.padEnd(22)}${'CSS raw / gzip'.padEnd(22)}${'JS raw / gzip'.padEnd(22)}total raw / gzip`);
for (const p of pages) {
  const w = p.weight;
  console.log(`  ${p.url.padEnd(width)}${cell(w.html, w.htmlGz)}${cell(w.css, w.cssGz)}${cell(w.js, w.jsGz)}${cell(w.html + w.css + w.js, w.htmlGz + w.cssGz + w.jsGz).trimEnd()}`);
}
const verdict = `${errors} error${errors === 1 ? '' : 's'}, ${warnings} warning${warnings === 1 ? '' : 's'}`;
console.log(`\n${errors ? red(verdict) : green(verdict)}`);
process.exit(errors ? 1 : 0);
