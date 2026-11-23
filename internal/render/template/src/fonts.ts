import type {Theme} from './types';

const FALLBACK = 'sans-serif';
const TIMEOUT_MS = 15000;

type Face = {weight: string; style: string; unicodeRange: string; url: string};

// Pulls the @font-face blocks out of a Google Fonts css2 response.
const parseFaces = (css: string): {family: string; faces: Face[]} | null => {
  const faces: Face[] = [];
  let family = '';
  for (const m of css.matchAll(/@font-face\s*{([^}]*)}/g)) {
    const body = m[1];
    const fam = /font-family:\s*['"]?([^;'"]+)['"]?\s*;/.exec(body)?.[1];
    const url = /src:[^;]*url\(['"]?([^)'"]+)['"]?\)/.exec(body)?.[1];
    if (!fam || !url) continue;
    family = fam.trim();
    faces.push({
      weight: /font-weight:\s*([^;]+);/.exec(body)?.[1].trim() ?? '400',
      style: /font-style:\s*([^;]+);/.exec(body)?.[1].trim() ?? 'normal',
      unicodeRange: /unicode-range:\s*([^;]+);/.exec(body)?.[1].trim() ?? 'U+0-10FFFF',
      url,
    });
  }
  return faces.length ? {family, faces} : null;
};

const fetchCss = async (name: string, withWeights: boolean): Promise<Response> => {
  const fam = encodeURIComponent(name).replace(/%20/g, '+');
  const weights = withWeights ? ':wght@400;700;800' : '';
  return fetch(`https://fonts.googleapis.com/css2?family=${fam}${weights}&display=block`);
};

const loadFromGoogle = async (name: string): Promise<string> => {
  let res = await fetchCss(name, true);
  if (res.status === 400) res = await fetchCss(name, false); // a weight is missing for this font
  if (!res.ok) return FALLBACK;
  const parsed = parseFaces(await res.text());
  if (!parsed) return FALLBACK;
  await Promise.all(
    parsed.faces.map(async (f) => {
      const face = new FontFace(parsed.family, `url(${f.url})`, {
        weight: f.weight,
        style: f.style,
        unicodeRange: f.unicodeRange,
      });
      await face.load();
      document.fonts.add(face);
    }),
  );
  return `'${parsed.family}', ${FALLBACK}`;
};

// Never throws and never leaves anything pending: every failure is sans-serif.
const loadOne = async (name: string): Promise<string> => {
  const clean = name.trim();
  if (!clean || /['"\;{}]/.test(clean)) return FALLBACK;
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      loadFromGoogle(clean),
      new Promise<string>((resolve) => {
        timer = setTimeout(() => resolve(FALLBACK), TIMEOUT_MS);
      }),
    ]);
  } catch {
    return FALLBACK;
  } finally {
    clearTimeout(timer);
  }
};

export const loadThemeFonts = async (theme: Theme): Promise<{heading: string; body: string}> => {
  const [heading, body] = await Promise.all([loadOne(theme.headingFont), loadOne(theme.bodyFont)]);
  return {heading, body};
};
