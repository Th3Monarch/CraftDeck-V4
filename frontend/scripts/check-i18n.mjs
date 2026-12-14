import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const es = JSON.parse(fs.readFileSync(path.join(root, 'src/i18n/locales/es.json'), 'utf8'));
const en = JSON.parse(fs.readFileSync(path.join(root, 'src/i18n/locales/en.json'), 'utf8'));

function flatten(obj, prefix = '') {
  const keys = [];
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k;
    if (v && typeof v === 'object') {
      keys.push(...flatten(v, p));
    } else {
      keys.push(p);
    }
  }
  return keys;
}

const esKeys = new Set(flatten(es));
const enKeys = new Set(flatten(en));

const missingInEn = [...esKeys].filter((k) => !enKeys.has(k));
const missingInEs = [...enKeys].filter((k) => !esKeys.has(k));

if (missingInEn.length || missingInEs.length) {
  console.error('Locale parity mismatch!');
  if (missingInEn.length) console.error('Missing in en.json:', missingInEn);
  if (missingInEs.length) console.error('Missing in es.json:', missingInEs);
  process.exit(1);
}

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
    if (!esKeys.has(m[1])) {
      missingUsed.push(`${path.relative(root, file)}: ${m[1]}`);
    }
  }
}

if (missingUsed.length) {
  console.error('Undefined i18n keys referenced in source:', missingUsed);
  process.exit(1);
}

console.log(`i18n OK: ${esKeys.size} keys synced across es.json & en.json | ${usedCount} t() calls verified.`);
