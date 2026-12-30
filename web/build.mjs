import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const qr = fs.readFileSync(path.join(__dirname, 'shared', 'qr.js'), 'utf8');

// Simple safe CSS minifier (removes comments and collapses redundant whitespace)
function minifyCSS(css) {
  return css
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\s+/g, ' ')
    .replace(/\s*([{}:;,>~])\s*/g, '$1')
    .replace(/;}/g, '}')
    .trim();
}

function buildApp(name) {
  const srcDir = path.join(__dirname, name, 'src');
  const distDir = path.join(__dirname, name, 'dist');
  fs.mkdirSync(distDir, { recursive: true });

  const html = fs.readFileSync(path.join(srcDir, 'index.html'), 'utf8');
  const css = minifyCSS(fs.readFileSync(path.join(srcDir, 'styles.css'), 'utf8'));
  const js = fs.readFileSync(path.join(srcDir, 'app.js'), 'utf8');

  // Use replacer functions to avoid special `$&` / `$'` substitution sequences in JS/CSS.
  const out = html
    .replace('/*__INLINE_CSS__*/', () => css)
    .replace('/*__INLINE_QR__*/', () => qr.replace(/<\/script>/gi, '<\\/script>'))
    .replace('/*__INLINE_JS__*/', () => js.replace(/<\/script>/gi, '<\\/script>'));

  const outPath = path.join(distDir, 'index.html');
  fs.writeFileSync(outPath, out, 'utf8');
  console.log(`Built ${name}/dist/index.html (${Buffer.byteLength(out, 'utf8')} bytes)`);
}

buildApp('viewer');
buildApp('admin');
