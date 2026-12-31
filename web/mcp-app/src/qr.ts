/* Pure TypeScript Offline QR Code SVG Encoder (ISO/IEC 18004, Byte Mode, EC Level L/M, Versions 1-10)
 * Ported from web/shared/qr.js with zero external dependencies.
 */

const EXP = new Uint8Array(512);
const LOG = new Uint8Array(256);
let x = 1;
for (let i = 0; i < 255; i++) {
  EXP[i] = x;
  LOG[x] = i;
  x <<= 1;
  if (x & 0x100) x ^= 0x11d;
}
for (let i = 255; i < 512; i++) EXP[i] = EXP[i - 255];

interface QRSpec {
  total: number;
  ec: number;
  g: Array<[number, number]>;
}

const VER_L: Array<QRSpec | null> = [
  null,
  { total: 26, ec: 7, g: [[1, 19]] },
  { total: 44, ec: 10, g: [[1, 34]] },
  { total: 70, ec: 15, g: [[1, 55]] },
  { total: 100, ec: 20, g: [[1, 80]] },
  { total: 134, ec: 26, g: [[1, 108]] },
  { total: 172, ec: 18, g: [[2, 68]] },
  { total: 196, ec: 20, g: [[2, 78]] },
  { total: 242, ec: 24, g: [[2, 97]] },
  { total: 292, ec: 30, g: [[2, 116]] },
  { total: 346, ec: 18, g: [[2, 68], [2, 69]] },
];

const VER_M: Array<QRSpec | null> = [
  null,
  { total: 26, ec: 10, g: [[1, 16]] },
  { total: 44, ec: 16, g: [[1, 28]] },
  { total: 70, ec: 26, g: [[1, 44]] },
  { total: 100, ec: 18, g: [[2, 32]] },
  { total: 134, ec: 24, g: [[2, 43]] },
  { total: 172, ec: 16, g: [[4, 27]] },
  { total: 196, ec: 18, g: [[4, 31]] },
  { total: 242, ec: 22, g: [[2, 38], [2, 39]] },
  { total: 292, ec: 22, g: [[3, 36], [2, 37]] },
  { total: 346, ec: 26, g: [[4, 43], [1, 44]] },
];

const ALIGN_POS: number[][] = [
  [],
  [],
  [6, 18],
  [6, 22],
  [6, 26],
  [6, 30],
  [6, 34],
  [6, 22, 38],
  [6, 24, 42],
  [6, 26, 46],
  [6, 28, 50],
];

function gfMul(a: number, b: number): number {
  return a === 0 || b === 0 ? 0 : EXP[LOG[a] + LOG[b]];
}

function rsGenerator(degree: number): number[] {
  let poly = [1];
  for (let i = 0; i < degree; i++) {
    const next = new Array<number>(poly.length + 1).fill(0);
    const factor = EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], factor);
    }
    poly = next;
  }
  return poly;
}

function rsEncode(data: Uint8Array, ecLen: number): Uint8Array {
  const gen = rsGenerator(ecLen);
  const res = new Uint8Array(data.length + ecLen);
  res.set(data);
  for (let i = 0; i < data.length; i++) {
    const coef = res[i];
    if (coef !== 0) {
      for (let j = 1; j < gen.length; j++) {
        res[i + j] ^= gfMul(gen[j], coef);
      }
    }
  }
  return res.slice(data.length);
}

function formatBits(ecLevelBits: number, mask: number): number {
  const data = (ecLevelBits << 3) | mask;
  let rem = data << 10;
  for (let i = 14; i >= 10; i--) {
    if ((rem >> i) & 1) rem ^= 0x537 << (i - 10);
  }
  return ((data << 10) | rem) ^ 0x5412;
}

function versionBits(ver: number): number {
  let rem = ver << 12;
  for (let i = 17; i >= 12; i--) {
    if ((rem >> i) & 1) rem ^= 0x1f25 << (i - 12);
  }
  return (ver << 12) | rem;
}

function dataCapacity(spec: QRSpec): number {
  let cap = 0;
  for (const [count, dc] of spec.g) cap += count * dc;
  return cap;
}

function chooseVersion(byteLen: number): { ver: number; ecBits: number; spec: QRSpec } {
  for (let v = 1; v <= 10; v++) {
    const spec = VER_M[v]!;
    if (byteLen + (v < 10 ? 2 : 3) <= dataCapacity(spec)) {
      return { ver: v, ecBits: 0, spec };
    }
  }
  for (let v = 1; v <= 10; v++) {
    const spec = VER_L[v]!;
    if (byteLen + (v < 10 ? 2 : 3) <= dataCapacity(spec)) {
      return { ver: v, ecBits: 1, spec };
    }
  }
  throw new Error('URL too long for QR code');
}

function buildCodewords(bytes: Uint8Array, ver: number, spec: QRSpec): Uint8Array {
  const cap = dataCapacity(spec);
  const bits: number[] = [];
  const push = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
  };
  push(0b0100, 4);
  push(bytes.length, ver < 10 ? 8 : 16);
  for (let i = 0; i < bytes.length; i++) push(bytes[i], 8);
  const term = Math.min(4, cap * 8 - bits.length);
  push(0, term);
  while (bits.length % 8 !== 0) bits.push(0);

  const data = new Uint8Array(cap);
  for (let i = 0; i < bits.length / 8; i++) {
    let b = 0;
    for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
    data[i] = b;
  }
  for (let i = bits.length / 8, p = 0; i < cap; i++, p ^= 1) {
    data[i] = p ? 0x11 : 0xec;
  }

  const dataBlocks: Uint8Array[] = [];
  const ecBlocks: Uint8Array[] = [];
  let offset = 0;
  for (const [count, dc] of spec.g) {
    for (let c = 0; c < count; c++) {
      const blk = data.slice(offset, offset + dc);
      offset += dc;
      dataBlocks.push(blk);
      ecBlocks.push(rsEncode(blk, spec.ec));
    }
  }

  const out: number[] = [];
  const maxDataLen = Math.max(...dataBlocks.map((b) => b.length));
  for (let i = 0; i < maxDataLen; i++) {
    for (const b of dataBlocks) if (i < b.length) out.push(b[i]);
  }
  for (let i = 0; i < spec.ec; i++) {
    for (const b of ecBlocks) out.push(b[i]);
  }
  return new Uint8Array(out);
}

function createMatrix(ver: number) {
  const size = ver * 4 + 17;
  const grid = Array.from({ length: size }, () => new Uint8Array(size));
  const fixed = Array.from({ length: size }, () => new Uint8Array(size));
  const setFixed = (r: number, c: number, v: number) => {
    if (r >= 0 && r < size && c >= 0 && c < size) {
      grid[r][c] = v ? 1 : 0;
      fixed[r][c] = 1;
    }
  };
  const drawFinder = (tr: number, tc: number) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
        const border = dr === 0 || dr === 6 || dc === 0 || dc === 6;
        const inner = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4;
        setFixed(tr + dr, tc + dc, inOuter && (border || inner) ? 1 : 0);
      }
    }
  };
  drawFinder(0, 0);
  drawFinder(0, size - 7);
  drawFinder(size - 7, 0);

  for (let i = 8; i < size - 8; i++) {
    setFixed(6, i, i % 2 === 0 ? 1 : 0);
    setFixed(i, 6, i % 2 === 0 ? 1 : 0);
  }
  const pos = ALIGN_POS[ver];
  for (const r of pos) {
    for (const c of pos) {
      if (fixed[r][c]) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          setFixed(r + dr, c + dc, Math.max(Math.abs(dr), Math.abs(dc)) !== 1 ? 1 : 0);
        }
      }
    }
  }
  setFixed(size - 8, 8, 1);
  for (let i = 0; i < 9; i++) {
    if (!fixed[8][i]) setFixed(8, i, 0);
    if (!fixed[i][8]) setFixed(i, 8, 0);
  }
  for (let i = 0; i < 8; i++) {
    if (!fixed[8][size - 1 - i]) setFixed(8, size - 1 - i, 0);
    if (!fixed[size - 1 - i][8]) setFixed(size - 1 - i, 8, 0);
  }
  if (ver >= 7) {
    const vb = versionBits(ver);
    for (let i = 0; i < 18; i++) {
      const bit = (vb >> i) & 1;
      const r = Math.floor(i / 3);
      const c = size - 11 + (i % 3);
      setFixed(r, c, bit);
      setFixed(c, r, bit);
    }
  }
  return { size, grid, fixed };
}

function placeData(matrix: { size: number; grid: Uint8Array[]; fixed: Uint8Array[] }, codewords: Uint8Array) {
  const { size, grid, fixed } = matrix;
  let bitIdx = 0;
  const totalBits = codewords.length * 8;
  let up = true;
  for (let col = size - 1; col >= 1; col -= 2) {
    if (col === 6) col--;
    for (let step = 0; step < size; step++) {
      const row = up ? size - 1 - step : step;
      for (let dx = 0; dx < 2; dx++) {
        const c = col - dx;
        if (!fixed[row][c]) {
          let bit = 0;
          if (bitIdx < totalBits) {
            bit = (codewords[bitIdx >> 3] >> (7 - (bitIdx & 7))) & 1;
            bitIdx++;
          }
          grid[row][c] = bit;
        }
      }
    }
    up = !up;
  }
}

function maskBit(mask: number, r: number, c: number): boolean {
  switch (mask) {
    case 0: return (r + c) % 2 === 0;
    case 1: return r % 2 === 0;
    case 2: return c % 3 === 0;
    case 3: return (r + c) % 3 === 0;
    case 4: return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
    case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    default: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
  }
}

function penaltyScore(grid: Uint8Array[]): number {
  const n = grid.length;
  let score = 0;
  for (let r = 0; r < n; r++) {
    let run = 1;
    for (let c = 1; c < n; c++) {
      if (grid[r][c] === grid[r][c - 1]) run++;
      else {
        if (run >= 5) score += 3 + (run - 5);
        run = 1;
      }
    }
    if (run >= 5) score += 3 + (run - 5);
  }
  for (let c = 0; c < n; c++) {
    let run = 1;
    for (let r = 1; r < n; r++) {
      if (grid[r][c] === grid[r - 1][c]) run++;
      else {
        if (run >= 5) score += 3 + (run - 5);
        run = 1;
      }
    }
    if (run >= 5) score += 3 + (run - 5);
  }
  for (let r = 0; r < n - 1; r++) {
    for (let c = 0; c < n - 1; c++) {
      const v = grid[r][c];
      if (v === grid[r][c + 1] && v === grid[r + 1][c] && v === grid[r + 1][c + 1]) score += 3;
    }
  }
  let dark = 0;
  for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) dark += grid[r][c];
  score += Math.floor(Math.abs((dark * 100) / (n * n) - 50) / 5) * 10;
  return score;
}

export function renderQRSVGMarkup(text: string, size = 84): string {
  try {
    const bytes = new TextEncoder().encode(text);
    const { ver, ecBits, spec } = chooseVersion(bytes.length);
    const codewords = buildCodewords(bytes, ver, spec);
    const base = createMatrix(ver);
    placeData(base, codewords);

    let bestGrid: Uint8Array[] | null = null;
    let bestScore = Infinity;
    for (let m = 0; m < 8; m++) {
      const g = base.grid.map((row) => new Uint8Array(row));
      for (let r = 0; r < base.size; r++) {
        for (let c = 0; c < base.size; c++) {
          if (!base.fixed[r][c] && maskBit(m, r, c)) g[r][c] ^= 1;
        }
      }
      const fmt = formatBits(ecBits, m);
      for (let i = 0; i < 15; i++) {
        const bit = (fmt >> i) & 1;
        if (i < 6) g[i][8] = bit;
        else if (i < 8) g[i + 1][8] = bit;
        else g[base.size - 15 + i][8] = bit;
        if (i < 8) g[8][base.size - 1 - i] = bit;
        else if (i < 9) g[8][15 - i] = bit;
        else g[8][15 - i - 1] = bit;
      }
      g[8][7] = (fmt >> 8) & 1;
      const sc = penaltyScore(g);
      if (sc < bestScore) {
        bestScore = sc;
        bestGrid = g;
      }
    }
    const grid = bestGrid!;
    const n = grid.length;
    const margin = 2;
    const total = n + margin * 2;
    let d = '';
    for (let r = 0; r < n; r++) {
      for (let c = 0; c < n; c++) {
        if (grid[r][c]) d += `M${c + margin},${r + margin}h1v1h-1z`;
      }
    }
    return `<svg class="qr-svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${total} ${total}" width="${size}" height="${size}" role="img" aria-label="站点二维码" shape-rendering="crispEdges"><rect width="${total}" height="${total}" fill="#ffffff"/><path d="${d}" fill="#162120"/></svg>`;
  } catch {
    return `<div class="qr-fallback">QR</div>`;
  }
}
