/**
 * Honesty: clarify cloud table-level incr/diff vs agent files-only and log shipping.
 * Usage: node scripts/patch-type-help.mjs [worker.js]
 */
import fs from 'fs';
const path = process.argv[2] || new URL('../worker.js', import.meta.url).pathname;
let w = fs.readFileSync(path, 'utf8');
const honest = `var TYPE_HELP = {
            full: 'Everything in the database. The base for incremental and differential jobs.',
            incremental: 'Cloud: only tables/collections whose data changed (fingerprint). Desktop agent: files engine only (mtime/size). Not point-in-time recovery.',
            differential: 'Cloud: everything changed since the last full (table-level). Desktop agent does not offer differential.',
            schema: 'Table structure only (no data). Small and fast schema safety copy.'
        }`;
if (w.includes("Desktop agent: files engine only")) {
  console.log('TYPE_HELP already honest');
} else if (/var TYPE_HELP = \{[\s\S]*?\n\s*\}/.test(w)) {
  w = w.replace(/var TYPE_HELP = \{[\s\S]*?\n\s*\}/, honest.trim());
  fs.writeFileSync(path, w);
  console.log('patched TYPE_HELP');
} else {
  console.log('TYPE_HELP pattern not found');
  process.exit(1);
}
