// The favicon is the logo entry drawn as an SVG data URI (the Content Security Policy allows img-src data:),
// stroked in the kit's accent colour: the light value, and the dark one under prefers-color-scheme: dark.
import type { IconEntry } from '@webmcp-kit/ui';

/** accentPair reads the light and dark values of --accent-text from the kit's tokens.css. */
export function accentPair(tokensCSS: string): [light: string, dark: string] {
  const m = /--accent-text:\s*light-dark\((oklch\([^)]*\)),\s*(oklch\([^)]*\))\)/.exec(tokensCSS);
  if (!m?.[1] || !m[2]) throw new Error('tokens.css: --accent-text is not a light-dark pair of two OKLCH colours');
  return [m[1], m[2]];
}

const escapeAttr = (v: string) => v.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');

/** faviconHref draws an icon entry as an SVG data URI in the given light and dark stroke colours. */
export function faviconHref(icon: IconEntry, light: string, dark: string): string {
  const shapes = icon
    .map(
      ([tag, attrs]) =>
        `<${tag} ${Object.entries(attrs)
          .map(([k, v]) => `${k}="${escapeAttr(v)}"`)
          .join(' ')}/>`,
    )
    .join('');
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke-width="1.75" ` +
    `stroke-linecap="round" stroke-linejoin="round">` +
    `<style>svg{stroke:${light}}@media (prefers-color-scheme: dark){svg{stroke:${dark}}}</style>${shapes}</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
