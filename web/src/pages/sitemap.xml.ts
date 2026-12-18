import type { APIRoute } from 'astro';

export const prerender = true;

const paths = [
  '/',
  '/services/',
  '/services/personal-security/',
  '/services/property-security/',
  '/services/cash-in-transit/',
  '/about/',
  '/faq/',
  '/contacts/',
  '/privacy/',
] as const;

export const GET: APIRoute = ({ site }) => {
  if (!site) throw new Error('An Astro site URL is required to generate the sitemap');
  const urls = paths.map((path) => `  <url><loc>${new URL(path, site).href}</loc></url>`).join('\n');
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls}
</urlset>
`;
  return new Response(body, { headers: { 'Content-Type': 'application/xml; charset=utf-8' } });
};
