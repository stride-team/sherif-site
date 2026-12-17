import { defineConfig } from 'astro/config';

const site = process.env.PUBLIC_SITE_URL || 'https://sherif.stride.kg';

export default defineConfig({
  site,
  trailingSlash: 'always',
  build: { format: 'directory', inlineStylesheets: 'never' },
  compressHTML: true,
  devToolbar: { enabled: false },
  markdown: { syntaxHighlight: false },
  // Всё — отдельными файлами: CSP разрешает шрифты и картинки только с 'self', data: URI запрещены.
  vite: { build: { assetsInlineLimit: 0 } },
  image: {
    service: { config: { webp: { quality: 82 }, avif: { quality: 62 } } },
  },
  security: {
    csp: {
      directives: [
        "default-src 'self'",
        "img-src 'self' data:",
        "font-src 'self'",
        "connect-src 'self'",
        "base-uri 'none'",
        "form-action 'self'",
        "object-src 'none'",
      ],
    },
  },
});
