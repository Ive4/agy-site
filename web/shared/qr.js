/* Pure JS Offline QR Code SVG Encoder (ISO/IEC 18004, Byte Mode, EC Level L/M, Versions 1-10)
 * Zero external dependencies. Returns an inline <svg> DOM element or SVG markup string.
 */
(function (root) {
  'use strict';

  // GF(256) tables with primitive polynomial 0x11d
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

  function gfMul(a, b) {
    return a === 0 || b === 0 ? 0 : EXP[LOG[a] + LOG[b]];
  }

  function rsGenerator(degree) {
    let poly = [1];
    for (let i = 0; i < degree; i++) {
      const next = new Array(poly.length + 1).fill(0);
      const factor = EXP[i];
      for (let j = 0; j < poly.length; j++) {
        next[j] ^= poly[j];
        next[j + 1] ^= gfMul(poly[j], factor);
      }
      poly = next;
    }
    return poly;
  }

  function rsEncode(data, ecLen) {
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

  // [version]: { totalCodewords, ecPerBlock, blocks: [count, dataPerBlock, ...] }
  // EC Level L (format bits: 01)
  const VER_L = [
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

  // EC Level M (format bits: 00)
  const VER_M = [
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

  const ALIGN_POS = [
    null,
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

  // BCH(15,5) format info (already masked with 0x5412)
  function formatBits(ecLevelBits, mask) {
    const data = (ecLevelBits << 3) | mask;
    let rem = data << 10;
    const poly = 0x537;
    for (let i = 14; i >= 10; i--) {
      if ((rem >> i) & 1) rem ^= poly << (i - 10);
    }
    return ((data << 10) | rem) ^ 0x5412;
  }

  // BCH(18,6) version info (for versions >= 7)
  function versionBits(ver) {
    let rem = ver << 12;
    const poly = 0x1f25;
    for (let i = 17; i >= 12; i--) {
      if ((rem >> i) & 1) rem ^= poly << (i - 12);
    }
    return (ver << 12) | rem;
  }

  function dataCapacity(spec) {
    let cap = 0;
    for (const [count, dc] of spec.g) cap += count * dc;
    return cap;
  }

  function encodeUTF8(str) {
    return new TextEncoder().encode(str);
  }

  function chooseVersion(byteLen) {
    for (let v = 1; v <= 10; v++) {
      const cap = dataCapacity(VER_M[v]);
      const headerBytes = v < 10 ? 2 : 3; // 4-bit mode + 8/16-bit len (+ 4-bit term rounded)
      if (byteLen + headerBytes <= cap) return { ver: v, ec: 'M', ecBits: 0, spec: VER_M[v] };
    }
    for (let v = 1; v <= 10; v++) {
      const cap = dataCapacity(VER_L[v]);
      const headerBytes = v < 10 ? 2 : 3;
      if (byteLen + headerBytes <= cap) return { ver: v, ec: 'L', ecBits: 1, spec: VER_L[v] };
    }
    throw new Error('Text too long for QR version 10');
  }

  function buildCodewords(bytes, ver, spec) {
    const cap = dataCapacity(spec);
    const bits = [];
    const pushBits = (val, len) => {
      for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
    };
    pushBits(0b0100, 4); // Byte mode
    pushBits(bytes.length, ver < 10 ? 8 : 16);
    for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);
    const maxBits = cap * 8;
    const term = Math.min(4, maxBits - bits.length);
    pushBits(0, term);
    while (bits.length % 8 !== 0) bits.push(0);
    const data = new Uint8Array(cap);
    for (let i = 0; i < bits.length / 8; i++) {
      let b = 0;
      for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
      data[i] = b;
    }
    const pads = [0xec, 0x11];
    for (let i = bits.length / 8, p = 0; i < cap; i++, p ^= 1) data[i] = pads[p];

    const dataBlocks = [];
    const ecBlocks = [];
    let offset = 0;
    for (const [count, dc] of spec.g) {
      for (let c = 0; c < count; c++) {
        const blk = data.slice(offset, offset + dc);
        offset += dc;
        dataBlocks.push(blk);
        ecBlocks.push(rsEncode(blk, spec.ec));
      }
    }
    const out = [];
    const maxDataLen = Math.max(...dataBlocks.map((b) => b.length));
    for (let i = 0; i < maxDataLen; i++) {
      for (const b of dataBlocks) if (i < b.length) out.push(b[i]);
    }
    for (let i = 0; i < spec.ec; i++) {
      for (const b of ecBlocks) out.push(b[i]);
    }
    return new Uint8Array(out);
  }

  function createMatrix(ver) {
    const size = ver * 4 + 17;
    const grid = Array.from({ length: size }, () => new Uint8Array(size));
    const fixed = Array.from({ length: size }, () => new Uint8Array(size));
    const setFixed = (r, c, v) => {
      if (r >= 0 && r < size && c >= 0 && c < size) {
        grid[r][c] = v ? 1 : 0;
        fixed[r][c] = 1;
      }
    };

    const drawFinder = (tr, tc) => {
      for (let dr = -1; dr <= 7; dr++) {
        for (let dc = -1; dc <= 7; dc++) {
          const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
          const border = dr === 0 || dr === 6 || dc === 0 || dc === 6;
          const inner = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4;
          setFixed(tr + dr, tc + dc, inOuter && (border || inner));
        }
      }
    };

    drawFinder(0, 0);
    drawFinder(0, size - 7);
    drawFinder(size - 7, 0);

    // Timing patterns
    for (let i = 8; i < size - 8; i++) {
      setFixed(6, i, i % 2 === 0);
      setFixed(i, 6, i % 2 === 0);
    }

    // Alignment patterns
    const pos = ALIGN_POS[ver];
    for (let i = 0; i < pos.length; i++) {
      for (let j = 0; j < pos.length; j++) {
        const r = pos[i];
        const c = pos[j];
        if (fixed[r][c]) continue;
        for (let dr = -2; dr <= 2; dr++) {
          for (let dc = -2; dc <= 2; dc++) {
            const dark = Math.max(Math.abs(dr), Math.abs(dc)) !== 1;
            setFixed(r + dr, c + dc, dark);
          }
        }
      }
    }

    // Dark module
    setFixed(size - 8, 8, 1);

    // Reserve format info cells
    for (let i = 0; i < 9; i++) {
      if (!fixed[8][i]) setFixed(8, i, 0);
      if (!fixed[i][8]) setFixed(i, 8, 0);
    }
    for (let i = 0; i < 8; i++) {
      if (!fixed[8][size - 1 - i]) setFixed(8, size - 1 - i, 0);
      if (!fixed[size - 1 - i][8]) setFixed(size - 1 - i, 8, 0);
    }

    // Version info (>= 7)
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

  function placeData(matrix, codewords) {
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

  function maskBit(mask, r, c) {
    switch (mask) {
      case 0: return (r + c) % 2 === 0;
      case 1: return r % 2 === 0;
      case 2: return c % 3 === 0;
      case 3: return (r + c) % 3 === 0;
      case 4: return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
      case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
      case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
      case 7: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
      default: return false;
    }
  }

  function applyMaskAndFormat(base, ecBits, mask) {
    const size = base.size;
    const grid = base.grid.map((row) => new Uint8Array(row));
    for (let r = 0; r < size; r++) {
      for (let c = 0; c < size; c++) {
        if (!base.fixed[r][c] && maskBit(mask, r, c)) {
          grid[r][c] ^= 1;
        }
      }
    }
    const fmt = formatBits(ecBits, mask);
    for (let i = 0; i < 15; i++) {
      const bit = (fmt >> i) & 1;
      // Vertical top-left / bottom-left
      if (i < 6) grid[i][8] = bit;
      else if (i < 8) grid[i + 1][8] = bit;
      else grid[size - 15 + i][8] = bit;
      // Horizontal bottom-left / top-right
      if (i < 8) grid[8][size - 1 - i] = bit;
      else if (i < 9) grid[8][15 - i - 1 + 1] = bit;
      else grid[8][15 - i - 1] = bit;
    }
    grid[8][7] = (fmt >> 8) & 1;
    return grid;
  }

  function penaltyScore(grid) {
    const n = grid.length;
    let score = 0;
    // N1: consecutive same-color modules
    for (let r = 0; r < n; r++) {
      let run = 1;
      for (let c = 1; c < n; c++) {
        if (grid[r][c] === grid[r][c - 1]) {
          run++;
        } else {
          if (run >= 5) score += 3 + (run - 5);
          run = 1;
        }
      }
      if (run >= 5) score += 3 + (run - 5);
    }
    for (let c = 0; c < n; c++) {
      let run = 1;
      for (let r = 1; r < n; r++) {
        if (grid[r][c] === grid[r - 1][c]) {
          run++;
        } else {
          if (run >= 5) score += 3 + (run - 5);
          run = 1;
        }
      }
      if (run >= 5) score += 3 + (run - 5);
    }
    // N2: 2x2 blocks
    for (let r = 0; r < n - 1; r++) {
      for (let c = 0; c < n - 1; c++) {
        const v = grid[r][c];
        if (v === grid[r][c + 1] && v === grid[r + 1][c] && v === grid[r + 1][c + 1]) {
          score += 3;
        }
      }
    }
    // N4: dark ratio
    let dark = 0;
    for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) dark += grid[r][c];
    const ratio = (dark * 100) / (n * n);
    score += Math.floor(Math.abs(ratio - 50) / 5) * 10;
    return score;
  }

  function encode(text) {
    const bytes = encodeUTF8(String(text));
    const { ver, ecBits, spec } = chooseVersion(bytes.length);
    const codewords = buildCodewords(bytes, ver, spec);
    const base = createMatrix(ver);
    placeData(base, codewords);

    let bestGrid = null;
    let bestScore = Infinity;
    for (let m = 0; m < 8; m++) {
      const g = applyMaskAndFormat(base, ecBits, m);
      const s = penaltyScore(g);
      if (s < bestScore) {
        bestScore = s;
        bestGrid = g;
      }
    }
    return bestGrid;
  }

  function renderQRSVG(text, opts) {
    const options = Object.assign({ size: 220, margin: 3, fg: '#0f172a', bg: '#ffffff' }, opts);
    const grid = encode(text);
    const n = grid.length;
    const total = n + options.margin * 2;
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('xmlns', ns);
    svg.setAttribute('viewBox', `0 0 ${total} ${total}`);
    svg.setAttribute('width', String(options.size));
    svg.setAttribute('height', String(options.size));
    svg.setAttribute('role', 'img');
    svg.setAttribute('aria-label', 'QR Code');
    svg.setAttribute('shape-rendering', 'crispEdges');

    const bgRect = document.createElementNS(ns, 'rect');
    bgRect.setAttribute('width', String(total));
    bgRect.setAttribute('height', String(total));
    bgRect.setAttribute('fill', options.bg);
    svg.appendChild(bgRect);

    let d = '';
    for (let r = 0; r < n; r++) {
      for (let c = 0; c < n; c++) {
        if (grid[r][c]) {
          d += `M${c + options.margin},${r + options.margin}h1v1h-1z`;
        }
      }
    }
    const path = document.createElementNS(ns, 'path');
    path.setAttribute('d', d);
    path.setAttribute('fill', options.fg);
    svg.appendChild(path);
    return svg;
  }

  root.DevSiteQR = { encode, renderQRSVG };
})(typeof window !== 'undefined' ? window : globalThis);
