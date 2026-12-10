import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const css = readFileSync(join(root, 'src/styles/tokens.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');

// --- parsing -------------------------------------------------------------

function block(selector) {
  const start = css.indexOf(`${selector} {`);
  assert.ok(start !== -1, `missing block ${selector}`);
  const open = css.indexOf('{', start);
  let depth = 0;
  for (let i = open; i < css.length; i += 1) {
    if (css[i] === '{') depth += 1;
    else if (css[i] === '}' && --depth === 0) return css.slice(open + 1, i);
  }
  throw new Error(`unterminated block ${selector}`);
}

function declarations(body) {
  const map = new Map();
  for (const chunk of body.split(';')) {
    const colon = chunk.indexOf(':');
    if (colon === -1) continue;
    map.set(chunk.slice(0, colon).trim(), chunk.slice(colon + 1).trim());
  }
  return map;
}

const dark = declarations(block(':root'));
const lightOverrides = declarations(block(':root[data-theme="light"]'));
const light = new Map([...dark, ...lightOverrides]);
const THEMES = { dark, light };

const COLOR_VALUE = /^(?:#[0-9a-f]{3,8}|rgba?\([^)]*\))$/i;

function isColorToken(name, map = dark) {
  let value = map.get(name);
  const seen = new Set();
  while (value !== undefined) {
    if (COLOR_VALUE.test(value)) return true;
    const alias = value.match(/^var\((--[\w-]+)\)$/);
    if (!alias || seen.has(alias[1])) return false;
    seen.add(alias[1]);
    value = map.get(alias[1]);
  }
  return false;
}

// --- colour maths (WCAG 2.x) ---------------------------------------------

function parseColor(value) {
  const hex = value.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
  if (hex) {
    const h = hex[1].length === 3 ? [...hex[1]].map((c) => c + c).join('') : hex[1];
    return { r: parseInt(h.slice(0, 2), 16), g: parseInt(h.slice(2, 4), 16), b: parseInt(h.slice(4, 6), 16), a: 1 };
  }
  const fn = value.match(/^rgba?\(([^)]*)\)$/i);
  assert.ok(fn, `not a colour: ${value}`);
  const [r, g, b, a = 1] = fn[1].split(/[\s,/]+/).filter(Boolean).map(Number);
  return { r, g, b, a };
}

function resolveVar(map, name) {
  let value = map.get(name);
  assert.ok(value !== undefined, `undefined token ${name}`);
  for (let depth = 0; depth < 10; depth += 1) {
    const alias = value.match(/^var\((--[\w-]+)\)$/);
    if (!alias) return value;
    value = map.get(alias[1]);
    assert.ok(value !== undefined, `undefined token ${alias[1]} (from ${name})`);
  }
  throw new Error(`var() cycle at ${name}`);
}

function composite(top, under) {
  const a = top.a;
  return {
    r: top.r * a + under.r * (1 - a),
    g: top.g * a + under.g * (1 - a),
    b: top.b * a + under.b * (1 - a),
    a: 1,
  };
}

function luminance({ r, g, b }) {
  const lin = (v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

function contrast(fg, bg) {
  const [hi, lo] = [luminance(fg), luminance(bg)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

// A spec is "--token", or "--tint@--base" for a translucent token over a surface.
function colorOf(theme, spec) {
  const map = THEMES[theme];
  const [token, base] = spec.split('@');
  const color = parseColor(resolveVar(map, token));
  return color.a < 1 ? composite(color, parseColor(resolveVar(map, base ?? '--bg-2'))) : color;
}

const ratio = (theme, fg, bg) => contrast(colorOf(theme, fg), colorOf(theme, bg));

test('contrast function matches WCAG reference values', () => {
  const black = { r: 0, g: 0, b: 0, a: 1 };
  const white = { r: 255, g: 255, b: 255, a: 1 };
  assert.equal(contrast(black, white), 21);
  assert.equal(contrast(white, black), 21);
  assert.equal(contrast(white, white), 1);
  // #777 on white is the classic ~4.48:1 case.
  assert.ok(Math.abs(contrast(parseColor('#777'), white) - 4.48) < 0.01);
  // 50% black over white composites to mid grey.
  const grey = composite({ r: 0, g: 0, b: 0, a: 0.5 }, white);
  assert.ok(Math.abs(grey.r - 127.5) < 1e-9);
});

// --- key parity ----------------------------------------------------------

// Colour-ish tokens that light inherits from dark by design. They are derived
// from other colour tokens through var(), so they follow the light values.
const SHARED = new Set(['--glow', '--hatch']);

test('every dark colour token is overridden in light or explicitly shared', () => {
  const colorTokens = [...dark.keys()].filter((name) => isColorToken(name));
  assert.ok(colorTokens.length >= 25, `only found ${colorTokens.length} colour tokens`);
  const missing = colorTokens.filter((name) => !lightOverrides.has(name) && !SHARED.has(name));
  assert.deepEqual(missing, []);
});

test('shared tokens exist in dark, are not redeclared in light and derive from colour tokens', () => {
  for (const name of SHARED) {
    assert.ok(dark.has(name), `${name} missing from :root`);
    assert.ok(!lightOverrides.has(name), `${name} must not be redeclared in light`);
    assert.match(dark.get(name), /var\(--/, `${name} should derive from other tokens`);
  }
});

test('the light block holds only colour tokens and color-scheme', () => {
  assert.equal(lightOverrides.get('color-scheme'), 'light');
  assert.equal(dark.get('color-scheme'), 'dark');
  for (const name of lightOverrides.keys()) {
    if (name === 'color-scheme') continue;
    assert.ok(dark.has(name), `${name} is only in light`);
    assert.ok(isColorToken(name, dark), `${name} is not a colour token`);
    assert.ok(isColorToken(name, light), `${name} does not resolve to a colour in light`);
  }
});

test('--on-accent is ink-on-fill: bg-0 in dark, white in light; red-800 is gone', () => {
  assert.equal(dark.get('--on-accent'), 'var(--bg-0)');
  assert.equal(lightOverrides.get('--on-accent'), '#ffffff');
  assert.ok(!dark.has('--red-800'));
});

// --- contrast table ------------------------------------------------------

const SURFACES = ['--bg-0', '--bg-1', '--bg-2', '--bg-4'];
const TEXT = ['--tx-hi', '--tx', '--tx-mid', '--tx-lo'];
const SEVERITIES = ['--sev-critical', '--sev-high', '--sev-medium', '--sev-low', '--sev-info', '--st-ok'];

const PAIRS = [];
const add = (fg, bgs, min) => bgs.forEach((bg) => PAIRS.push([fg, bg, min]));

for (const fg of TEXT) add(fg, SURFACES, 4.5);
add('--red-300', ['--bg-0', '--bg-1', '--bg-2'], 4.5);
for (const fg of SEVERITIES) add(fg, ['--bg-0', '--bg-2', '--bg-4'], 4.5);
add('--sev-high', ['--sev-high-tint@--bg-2'], 4.5);
add('--sev-medium', ['--sev-medium-tint@--bg-2'], 4.5);
add('--on-accent', ['--red-500', '--sev-critical'], 4.5);
// Non-text (WCAG 1.4.11): focus ring, strong borders, severity bars.
add('--red-400', ['--bg-1'], 3);
add('--line-3', ['--bg-0'], 3);
for (const fg of SEVERITIES) add(fg, ['--bg-2', '--bg-4'], 3);

// Pre-existing dark gaps, deliberately not fixed here. Each entry MUST still
// fail: when someone fixes one, this test fails and the entry is removed.
const KNOWN_DARK_GAPS = [
  ['--tx-lo', '--bg-4', 4.5],
  ['--line-3', '--bg-0', 3],
];
const isKnownGap = (fg, bg, min) => KNOWN_DARK_GAPS.some((gap) => gap[0] === fg && gap[1] === bg && gap[2] === min);

for (const theme of ['dark', 'light']) {
  test(`${theme}: contrast table passes`, () => {
    const failures = [];
    for (const [fg, bg, min] of PAIRS) {
      if (theme === 'dark' && isKnownGap(fg, bg, min)) continue;
      const value = ratio(theme, fg, bg);
      if (value < min) failures.push(`${fg} on ${bg}: ${value.toFixed(2)} < ${min}`);
    }
    assert.deepEqual(failures, []);
  });
}

test('dark: every known gap is still a real gap (remove the entry once fixed)', () => {
  for (const [fg, bg, min] of KNOWN_DARK_GAPS) {
    assert.ok(
      PAIRS.some((pair) => pair[0] === fg && pair[1] === bg && pair[2] === min),
      `${fg} on ${bg} is not in the contrast table`,
    );
    const value = ratio('dark', fg, bg);
    assert.ok(value < min, `${fg} on ${bg} is now ${value.toFixed(2)} >= ${min}; drop it from KNOWN_DARK_GAPS`);
  }
});

test('tx-off stays visibly weaker than tx-lo in both themes', () => {
  for (const theme of ['dark', 'light']) {
    assert.ok(ratio(theme, '--tx-off', '--bg-2') < ratio(theme, '--tx-lo', '--bg-2'), theme);
  }
});
