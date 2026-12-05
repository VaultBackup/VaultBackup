/**
 * Inject mobile CSS into worker.js INSTALL_HTML + FRONTEND_HTML.
 * Usage: node scripts/inject-mobile-css.mjs
 * Run before wrangler deploy if worker.js on disk lacks the media queries.
 */
import fs from 'fs';
const path = new URL('../worker.js', import.meta.url);
let w = fs.readFileSync(path, 'utf8');
const mobileInstall = `
@media (min-width: 560px) {
  .dl { grid-template-columns: 1fr 1fr 1fr; }
}
@media (max-width: 559px) {
  .wrap { padding: 20px 16px 48px; }
  header {
    flex-wrap: wrap; align-items: center; gap: 10px;
    margin-bottom: 28px; padding-bottom: 16px;
  }
  nav { gap: 14px; }
  h1 { font-size: 24px; letter-spacing: -0.02em; }
  .lead { font-size: 14px; margin-bottom: 22px; }
  section { margin-bottom: 28px; }
  .dl { grid-template-columns: 1fr 1fr; gap: 8px; }
  .dl a { padding: 11px 12px; min-height: 44px; }
  pre {
    font-size: 11.5px; padding: 10px 12px;
    -webkit-overflow-scrolling: touch;
  }
  ol.setup li { font-size: 13.5px; gap: 10px; padding: 11px 0; }
  .faq summary { min-height: 44px; display: flex; align-items: center; }
  footer { margin-top: 36px; }
}
@media (max-width: 380px) {
  .dl { grid-template-columns: 1fr; }
  .brand span { display: none; }
  h1 { font-size: 22px; }
}
`;
const mobileFe = `
@media (max-width: 640px) {
  .vb-auth-shell {
    max-width: 100%;
    border-radius: 1rem;
  }
  .vb-auth-form { padding: 1.25rem 1.1rem !important; }
  .vb-auth-brand { display: none !important; }
  #auth-view { padding: 0.75rem; align-items: flex-start; padding-top: 1.25rem; }
  header .max-w-7xl, header > div {
    gap: 0.5rem;
  }
  #user-email { display: none !important; }
  #health-badge, #sched-badge { display: none !important; }
  main.max-w-7xl { padding-top: 1rem !important; padding-bottom: 1.5rem !important; }
}
@media (max-width: 480px) {
  header .max-w-7xl.h-14, header div.h-14 {
    height: auto !important;
    min-height: 3.25rem;
    padding-top: 0.5rem;
    padding-bottom: 0.5rem;
    flex-wrap: wrap;
  }
}
`;
if (!w.includes('max-width: 559px')) {
  const marker = 'INSTALL_HTML = String.raw`';
  const start = w.indexOf(marker) + marker.length;
  const end = w.indexOf('`', start);
  let install = w.slice(start, end);
  if (install.includes('@media (min-width: 560px)')) {
    install = install.replace(/@media \(min-width: 560px\) \{[^}]+\}/, mobileInstall.trim());
  } else {
    install = install.replace('</style>', mobileInstall + '</style>');
  }
  w = w.slice(0, start) + install + w.slice(end);
  console.log('injected install mobile CSS');
} else {
  console.log('install mobile CSS already present');
}
if (!w.includes('vb-auth-brand { display: none !important; }')) {
  const fe = w.indexOf('FRONTEND_HTML = String.raw`');
  if (fe < 0) throw new Error('FRONTEND_HTML not found');
  const styleEnd = w.indexOf('</style>', fe);
  w = w.slice(0, styleEnd) + mobileFe + w.slice(styleEnd);
  console.log('injected frontend mobile CSS');
} else {
  console.log('frontend mobile CSS already present');
}
fs.writeFileSync(path, w);
console.log('wrote', path.pathname, w.length);
