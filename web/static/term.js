// avocado's terminal: an ANSI/VT parser and a cell grid drawn on a canvas
// from a bitmap font, the way a PC terminal program of the 1990s showed a
// BBS. No libraries.
'use strict';

// The VGA palette, in PC order (1 is blue).
const VGA = [
    0x000000, 0x0000aa, 0x00aa00, 0x00aaaa, 0xaa0000, 0xaa00aa, 0xaa5500, 0xaaaaaa,
    0x555555, 0x5555ff, 0x55ff55, 0x55ffff, 0xff5555, 0xff55ff, 0xffff55, 0xffffff,
];
// ANSI colour numbers (1 is red) to PC ones.
const ANSI_TO_PC = [0, 4, 2, 6, 1, 5, 3, 7];

// Colours as 32-bit pixels for an ImageData (little-endian ABGR).
const PIX = VGA.map((c) => (0xff000000 | ((c & 0xff) << 16) | (c & 0xff00) | ((c >> 16) & 0xff)) >>> 0);

// nearest16 is the VGA colour nearest to an RGB one (for 256 and true
// colour SGR).
function nearest16(r, g, b) {
    let best = 0;
    let bestD = Infinity;
    VGA.forEach((c, i) => {
        const dr = ((c >> 16) & 0xff) - r;
        const dg = ((c >> 8) & 0xff) - g;
        const db = (c & 0xff) - b;
        const d = dr * dr * 2 + dg * dg * 4 + db * db * 3;
        if (d < bestD) { bestD = d; best = i; }
    });
    return best;
}

function xterm256(n) {
    if (n < 16) return n < 8 ? ANSI_TO_PC[n] : ANSI_TO_PC[n - 8] + 8;
    if (n < 232) {
        n -= 16;
        const v = (x) => (x ? x * 40 + 55 : 0);
        return nearest16(v(Math.floor(n / 36)), v(Math.floor(n / 6) % 6), v(n % 6));
    }
    const g = (n - 232) * 10 + 8;
    return nearest16(g, g, g);
}

// A font: glyph rows as numbers, one bit per pixel, the leftmost first.
class Font {
    constructor(json) {
        this.name = json.name;
        this.width = json.width;
        this.height = json.height;
        this.credit = json.credit;
        const digits = Math.ceil(json.width / 4);
        this.glyphs = new Map();
        for (const [cp, hex] of Object.entries(json.glyphs)) {
            const rows = new Uint16Array(json.height);
            for (let y = 0; y < json.height; y++) rows[y] = parseInt(hex.substr(y * digits, digits), 16);
            this.glyphs.set(Number(cp), rows);
        }
        this.missing = this.glyphs.get(0x3f);
        this.blank = new Uint16Array(json.height);
    }

    glyph(cp) {
        if (cp === 32 || cp === 0) return this.blank;
        return this.glyphs.get(cp) || this.missing;
    }
}

class Terminal {
    constructor(canvas, font, cols = 80, rows = 25) {
        this.canvas = canvas;
        this.ctx = canvas.getContext('2d', { alpha: false });
        this.cols = cols;
        this.rows = rows;
        this.onReply = () => {};   // answers to the host's questions (ESC[6n)
        this.onBell = () => {};
        this.decoder = new TextDecoder('utf-8');
        this.blinkOn = true;
        this.cursorOn = true;
        this.ice = false;           // blink as bright backgrounds
        this.setFont(font);
        this.reset();
        setInterval(() => { this.blinkOn = !this.blinkOn; this.markBlinking(); }, 534);
        setInterval(() => { this.cursorOn = !this.cursorOn; this.markCursor(); }, 267);
    }

    setFont(font) {
        this.font = font;
        this.canvas.width = this.cols * font.width;
        this.canvas.height = this.rows * font.height;
        this.image = this.ctx.createImageData(this.canvas.width, this.canvas.height);
        this.pixels = new Uint32Array(this.image.data.buffer);
        if (this.chars) this.markAll();
    }

    reset() {
        const n = this.cols * this.rows;
        this.chars = new Uint32Array(n).fill(32);
        this.attrs = new Uint16Array(n).fill(this.packAttr(7, 0, false));
        this.x = 0;
        this.y = 0;
        this.saved = { x: 0, y: 0 };
        this.fg = 7; this.bg = 0; this.bold = false; this.blink = false; this.reverse = false; this.conceal = false;
        this.wrapPending = false;
        this.autowrap = true;
        this.cursorVisible = true;
        this.top = 0; this.bottom = this.rows - 1;
        this.state = 0; this.params = ''; this.inter = '';
        this.dirty = new Set();
        this.lastCursor = 0;
        this.markAll();
    }

    // Attributes in 16 bits: fg (4), bg (4), blink (1).
    packAttr(fg, bg, blink) { return fg | (bg << 4) | (blink ? 0x100 : 0); }

    current() {
        let fg = this.fg | (this.bold ? 8 : 0);
        let bg = this.bg;
        if (this.reverse) [fg, bg] = [bg, fg];
        if (this.conceal) fg = bg;
        return this.packAttr(fg, bg, this.blink);
    }

    // ---- input from the host -------------------------------------------

    write(data) {
        const text = typeof data === 'string' ? data : this.decoder.decode(data, { stream: true });
        for (const ch of text) this.feed(ch);
        this.schedule();
    }

    feed(ch) {
        const c = ch.codePointAt(0);
        switch (this.state) {
        case 0: // ground
            if (c === 0x1b) { this.state = 1; return; }
            if (c < 0x20 || c === 0x7f) { this.control(c); return; }
            this.put(c);
            return;
        case 1: // after ESC
            this.state = 0;
            switch (ch) {
            case '[': this.state = 2; this.params = ''; this.inter = ''; return;
            case '7': this.saved = { x: this.x, y: this.y }; return;
            case '8': this.restore(); return;
            case 'D': this.lineFeed(); return;
            case 'E': this.x = 0; this.lineFeed(); return;
            case 'M': this.reverseIndex(); return;
            case 'c': this.reset(); return;
            }
            return;
        case 2: // CSI
            if (c >= 0x30 && c <= 0x3f) { if (this.params.length < 64) this.params += ch; return; }
            if (c >= 0x20 && c <= 0x2f) { this.inter += ch; return; }
            this.state = 0;
            if (c >= 0x40 && c <= 0x7e) this.csi(ch);
        }
    }

    control(c) {
        switch (c) {
        case 0x07: this.onBell(); break;
        case 0x08: if (this.x > 0) this.x--; this.wrapPending = false; break;
        case 0x09: this.x = Math.min(this.cols - 1, (Math.floor(this.x / 8) + 1) * 8); this.wrapPending = false; break;
        case 0x0a: case 0x0b: this.lineFeed(); break;
        case 0x0c: this.erase(0, this.cols * this.rows); this.x = 0; this.y = 0; break;
        case 0x0d: this.x = 0; this.wrapPending = false; break;
        }
    }

    put(c) {
        if (this.wrapPending) {
            this.wrapPending = false;
            this.x = 0;
            this.lineFeed();
        }
        const i = this.y * this.cols + this.x;
        this.chars[i] = c;
        this.attrs[i] = this.current();
        this.dirty.add(i);
        if (this.x === this.cols - 1) {
            if (this.autowrap) this.wrapPending = true;
        } else {
            this.x++;
        }
    }

    lineFeed() {
        this.wrapPending = false;
        if (this.y === this.bottom) this.scrollUp(1);
        else if (this.y < this.rows - 1) this.y++;
    }

    reverseIndex() {
        if (this.y === this.top) this.scrollDown(1);
        else if (this.y > 0) this.y--;
    }

    restore() {
        this.x = Math.min(this.saved.x, this.cols - 1);
        this.y = Math.min(this.saved.y, this.rows - 1);
        this.wrapPending = false;
    }

    // scrollUp moves the scroll region's lines up by n.
    scrollUp(n) {
        const { cols } = this;
        const top = this.top * cols;
        const end = (this.bottom + 1) * cols;
        n = Math.min(n, this.bottom - this.top + 1);
        this.chars.copyWithin(top, top + n * cols, end);
        this.attrs.copyWithin(top, top + n * cols, end);
        this.erase(end - n * cols, end);
        this.markRange(top, end);
    }

    scrollDown(n) {
        const { cols } = this;
        const top = this.top * cols;
        const end = (this.bottom + 1) * cols;
        n = Math.min(n, this.bottom - this.top + 1);
        this.chars.copyWithin(top + n * cols, top, end - n * cols);
        this.attrs.copyWithin(top + n * cols, top, end - n * cols);
        this.erase(top, top + n * cols);
        this.markRange(top, end);
    }

    // erase blanks cells [from, to) in the background colour.
    erase(from, to) {
        const a = this.packAttr(7, this.reverse ? this.fg : this.bg, false);
        for (let i = Math.max(0, from); i < Math.min(to, this.chars.length); i++) {
            this.chars[i] = 32;
            this.attrs[i] = a;
            this.dirty.add(i);
        }
    }

    csi(final) {
        const priv = this.params.startsWith('?') || this.params.startsWith('=') || this.params.startsWith('>');
        const raw = priv ? this.params.slice(1) : this.params;
        const p = raw === '' ? [] : raw.split(';').map((s) => (s === '' ? 0 : parseInt(s, 10) || 0));
        const n = (i, d = 1) => (p[i] ? p[i] : d);
        const { cols, rows } = this;
        if (final !== 'm') this.wrapPending = false;
        switch (final) {
        case 'A': this.y = Math.max(this.y >= this.top ? this.top : 0, this.y - n(0)); break;
        case 'B': this.y = Math.min(this.y <= this.bottom ? this.bottom : rows - 1, this.y + n(0)); break;
        case 'C': this.x = Math.min(cols - 1, this.x + n(0)); break;
        case 'D': this.x = Math.max(0, this.x - n(0)); break;
        case 'E': this.x = 0; this.y = Math.min(rows - 1, this.y + n(0)); break;
        case 'F': this.x = 0; this.y = Math.max(0, this.y - n(0)); break;
        case 'G': case '`': this.x = Math.min(cols - 1, n(0) - 1); break;
        case 'd': this.y = Math.min(rows - 1, n(0) - 1); break;
        case 'H': case 'f':
            this.y = Math.min(rows - 1, n(0) - 1);
            this.x = Math.min(cols - 1, n(1) - 1);
            break;
        case 'J': {
            const here = this.y * cols + this.x;
            const mode = p[0] || 0;
            if (mode === 0) this.erase(here, cols * rows);
            else if (mode === 1) this.erase(0, here + 1);
            else { this.erase(0, cols * rows); this.x = 0; this.y = 0; } // ANSI.SYS homes the cursor
            break;
        }
        case 'K': {
            const row = this.y * cols;
            const mode = p[0] || 0;
            if (mode === 0) this.erase(row + this.x, row + cols);
            else if (mode === 1) this.erase(row, row + this.x + 1);
            else this.erase(row, row + cols);
            break;
        }
        case 'X': { const i = this.y * cols + this.x; this.erase(i, i + Math.min(n(0), cols - this.x)); break; }
        case 'm': this.sgr(p); break;
        case 's': if (!priv) this.saved = { x: this.x, y: this.y }; break;
        case 'u': this.restore(); break;
        case 'n':
            if (p[0] === 6) this.onReply(`\x1b[${this.y + 1};${this.x + 1}R`);
            else if (p[0] === 5) this.onReply('\x1b[0n');
            break;
        case 'c': if (!priv) this.onReply('\x1b[?1;0c'); break;
        case 'r':
            this.top = Math.max(0, n(0) - 1);
            this.bottom = Math.min(rows - 1, n(1, rows) - 1);
            if (this.top >= this.bottom) { this.top = 0; this.bottom = rows - 1; }
            this.x = 0; this.y = 0;
            break;
        case 'S': this.scrollUp(n(0)); break;
        case 'T': this.scrollDown(n(0)); break;
        case 'L': case 'M': {
            if (this.y < this.top || this.y > this.bottom) break;
            const keep = this.top;
            this.top = this.y;
            if (final === 'L') this.scrollDown(n(0)); else this.scrollUp(n(0));
            this.top = keep;
            break;
        }
        case '@': case 'P': {
            const row = this.y * cols;
            const k = Math.min(n(0), cols - this.x);
            const from = row + this.x;
            const end = row + cols;
            if (final === '@') {
                this.chars.copyWithin(from + k, from, end - k);
                this.attrs.copyWithin(from + k, from, end - k);
                this.erase(from, from + k);
            } else {
                this.chars.copyWithin(from, from + k, end);
                this.attrs.copyWithin(from, from + k, end);
                this.erase(end - k, end);
            }
            this.markRange(from, end);
            break;
        }
        case 'h': case 'l': {
            const on = final === 'h';
            if (!priv) break;
            for (const m of p) {
                if (m === 25) { this.cursorVisible = on; this.markCursor(); }
                if (m === 7) this.autowrap = on;
                if (m === 33) { this.ice = on; this.markAll(); }
            }
            break;
        }
        }
    }

    sgr(p) {
        if (p.length === 0) p = [0];
        for (let i = 0; i < p.length; i++) {
            const v = p[i];
            if (v === 0) { this.fg = 7; this.bg = 0; this.bold = false; this.blink = false; this.reverse = false; this.conceal = false; }
            else if (v === 1) this.bold = true;
            else if (v === 2 || v === 22) this.bold = false;
            else if (v === 5 || v === 6) this.blink = true;
            else if (v === 25) this.blink = false;
            else if (v === 7) this.reverse = true;
            else if (v === 27) this.reverse = false;
            else if (v === 8) this.conceal = true;
            else if (v === 28) this.conceal = false;
            else if (v >= 30 && v <= 37) this.fg = ANSI_TO_PC[v - 30];
            else if (v === 39) this.fg = 7;
            else if (v >= 40 && v <= 47) this.bg = ANSI_TO_PC[v - 40];
            else if (v === 49) this.bg = 0;
            else if (v >= 90 && v <= 97) { this.fg = ANSI_TO_PC[v - 90] | 8; }
            else if (v >= 100 && v <= 107) this.bg = ANSI_TO_PC[v - 100] | 8;
            else if ((v === 38 || v === 48) && p[i + 1] === 5) {
                const c = xterm256(p[i + 2] || 0);
                if (v === 38) { this.fg = c; this.bold = false; } else this.bg = c;
                i += 2;
            } else if ((v === 38 || v === 48) && p[i + 1] === 2) {
                const c = nearest16(p[i + 2] || 0, p[i + 3] || 0, p[i + 4] || 0);
                if (v === 38) { this.fg = c; this.bold = false; } else this.bg = c;
                i += 4;
            }
        }
    }

    // ---- drawing ----------------------------------------------------

    markAll() { for (let i = 0; i < this.cols * this.rows; i++) this.dirty.add(i); this.schedule(); }
    markRange(a, b) { for (let i = a; i < b; i++) this.dirty.add(i); }

    markBlinking() {
        if (this.ice) return;
        for (let i = 0; i < this.attrs.length; i++) if (this.attrs[i] & 0x100) this.dirty.add(i);
        this.schedule();
    }

    markCursor() {
        this.dirty.add(this.lastCursor);
        this.dirty.add(this.y * this.cols + this.x);
        this.schedule();
    }

    schedule() {
        if (this.pending) return;
        this.pending = true;
        requestAnimationFrame(() => { this.pending = false; this.draw(); });
    }

    draw() {
        const cursor = this.y * this.cols + Math.min(this.x, this.cols - 1);
        if (cursor !== this.lastCursor) { this.dirty.add(this.lastCursor); this.dirty.add(cursor); }
        if (this.dirty.size === 0) return;
        const { width: w, height: h } = this.font;
        const stride = this.canvas.width;
        for (const i of this.dirty) {
            const a = this.attrs[i];
            let fg = a & 15;
            let bg = (a >> 4) & 15;
            if (a & 0x100) {
                if (this.ice) bg |= 8;
                else if (!this.blinkOn) fg = bg;
            }
            const rows = this.font.glyph(this.chars[i]);
            const cx = (i % this.cols) * w;
            const cy = Math.floor(i / this.cols) * h;
            const f = PIX[fg];
            const b = PIX[bg];
            const top = 1 << (w - 1);
            for (let y = 0; y < h; y++) {
                let bits = rows[y];
                let o = (cy + y) * stride + cx;
                for (let m = top; m; m >>= 1) this.pixels[o++] = bits & m ? f : b;
            }
            if (i === cursor && this.cursorVisible && this.cursorOn) {
                for (let y = h - 2; y < h; y++) {
                    let o = (cy + y) * stride + cx;
                    for (let x = 0; x < w; x++) this.pixels[o++] = f;
                }
            }
        }
        this.lastCursor = cursor;
        this.dirty.clear();
        this.ctx.putImageData(this.image, 0, 0);
    }

    // ---- selection, for copying --------------------------------------

    // textOf returns the text of the cells from a to b (inclusive), rows
    // ending in new lines.
    textOf(a, b) {
        if (a > b) [a, b] = [b, a];
        let out = '';
        for (let r = Math.floor(a / this.cols); r <= Math.floor(b / this.cols); r++) {
            const from = Math.max(a, r * this.cols);
            const to = Math.min(b, r * this.cols + this.cols - 1);
            let line = '';
            for (let i = from; i <= to; i++) line += String.fromCodePoint(this.chars[i] || 32);
            out += line.replace(/\s+$/, '') + (r < Math.floor(b / this.cols) ? '\n' : '');
        }
        return out;
    }
}

// keyBytes turns a key press into what a terminal sends; null for keys it
// does not send.
function keyBytes(e) {
    if (e.metaKey) return null;
    const map = {
        Enter: '\r', Backspace: '\x08', Tab: '\t', Escape: '\x1b',
        ArrowUp: '\x1b[A', ArrowDown: '\x1b[B', ArrowRight: '\x1b[C', ArrowLeft: '\x1b[D',
        Home: '\x1b[H', End: '\x1b[F', Insert: '\x1b[2~', Delete: '\x1b[3~',
        PageUp: '\x1b[5~', PageDown: '\x1b[6~',
        F1: '\x1bOP', F2: '\x1bOQ', F3: '\x1bOR', F4: '\x1bOS', F5: '\x1b[15~', F6: '\x1b[17~',
        F7: '\x1b[18~', F8: '\x1b[19~', F9: '\x1b[20~', F10: '\x1b[21~', F11: '\x1b[23~', F12: '\x1b[24~',
    };
    if (map[e.key] !== undefined && !e.altKey) return map[e.key];
    if (e.ctrlKey && !e.altKey && e.key.length === 1) {
        const c = e.key.toLowerCase().charCodeAt(0);
        if (c >= 97 && c <= 122) return String.fromCharCode(c - 96);
        return null;
    }
    if (e.key.length >= 1 && [...e.key].length === 1 && !e.ctrlKey) return e.key;
    return null;
}
