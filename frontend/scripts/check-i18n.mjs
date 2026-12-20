import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const LANGS = ['es', 'en', 'pt', 'fr', 'de'];

function flatten(obj, prefix = '') {
  const out = {};
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k;
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      Object.assign(out, flatten(v, p));
    } else {
      out[p] = String(v ?? '');
    }
  }
  return out;
}

function placeholders(str) {
  const set = new Set();
  for (const m of String(str).matchAll(/\{\{\s*([a-zA-Z0-9_]+)\s*\}\}/g)) {
    set.add(m[1]);
  }
  return [...set].sort().join(',');
}

const maps = {};
for (const lang of LANGS) {
  const file = path.join(root, `src/i18n/locales/${lang}.json`);
  if (!fs.existsSync(file)) {
    console.error(`Missing locale file: ${file}`);
    process.exit(1);
  }
  maps[lang] = flatten(JSON.parse(fs.readFileSync(file, 'utf8')));
}

const baseKeys = Object.keys(maps.es);
const baseSet = new Set(baseKeys);
let hasError = false;

for (const lang of LANGS) {
  if (lang === 'es') continue;
  const curKeys = Object.keys(maps[lang]);
  const curSet = new Set(curKeys);
  const missing = baseKeys.filter((k) => !curSet.has(k));
  const extra = curKeys.filter((k) => !baseSet.has(k));
  if (missing.length || extra.length) {
    hasError = true;
    console.error(`Locale parity mismatch in ${lang}.json!`);
    if (missing.length) console.error(`  Missing in ${lang}.json (${missing.length}):`, missing.slice(0, 20));
    if (extra.length) console.error(`  Extra in ${lang}.json (${extra.length}):`, extra.slice(0, 20));
  }
  for (const k of baseKeys) {
    if (!curSet.has(k)) continue;
    const bp = placeholders(maps.es[k]);
    const cp = placeholders(maps[lang][k]);
    if (bp !== cp) {
      hasError = true;
      console.error(`Placeholder mismatch in ${lang}.json at "${k}": expected [${bp}] got [${cp}]`);
    }
  }
}

if (hasError) process.exit(1);

function walk(dir) {
  const files = [];
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, e.name);
    if (e.isDirectory()) files.push(...walk(full));
    else if (e.name.endsWith('.ts')) files.push(full);
  }
  return files;
}

const missingUsed = [];
let usedCount = 0;
const re = /\bt\(\s*['"]([a-zA-Z0-9_.]+)['"]/g;
for (const file of walk(path.join(root, 'src'))) {
  const txt = fs.readFileSync(file, 'utf8');
  for (const m of txt.matchAll(re)) {
    usedCount++;
    if (!baseSet.has(m[1])) {
      missingUsed.push(`${path.relative(root, file)}: ${m[1]}`);
    }
  }
}

if (missingUsed.length) {
  console.error('Undefined i18n keys referenced in source:', missingUsed);
  process.exit(1);
}

console.log(`i18n OK: ${baseKeys.length} keys & placeholders synced across ${LANGS.join(', ')} | ${usedCount} t() calls verified.`);
