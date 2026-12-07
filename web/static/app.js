// The page around the terminal: connecting, the keyboard, the settings
// bar (speed, font, dialing and its sound, CRT), and the font's credit.
'use strict';

const $ = (id) => document.getElementById(id);

const settings = Object.assign({ speed: 0, font: 'vga8x16', dial: false, sound: true, crt: false },
    JSON.parse(localStorage.getItem('avocado') || '{}'));
const save = () => localStorage.setItem('avocado', JSON.stringify(settings));

const fonts = {};
async function loadFont(name) {
    if (!fonts[name]) {
        const res = await fetch('fonts/' + name + '.json');
        fonts[name] = new Font(await res.json());
    }
    return fonts[name];
}

let term;
let ws = null;
let queue = [];       // bytes waiting to be shown at the emulated speed
let budget = 0;
let online = false;

function status(text) { $('status').textContent = text; }

// fit scales the canvas by whole pixels when it can, to keep the font
// sharp; on a small screen it shrinks.
function fit() {
    const box = $('screen');
    const barH = $('bar').offsetHeight + ($('keys').offsetHeight || 0);
    const availW = window.innerWidth - 16;
    const availH = window.innerHeight - barH - 16;
    const cw = term.canvas.width;
    const ch = term.canvas.height;
    let scale = Math.min(availW / cw, availH / ch);
    // Whole pixels keep the font sharp; 1.5 when 2 does not fit is still
    // better than a small 1.
    if (scale >= 2) scale = Math.floor(scale);
    else if (scale >= 1.5) scale = 1.5;
    else if (scale >= 1) scale = 1;
    box.style.width = Math.floor(cw * scale) + 'px';
    box.style.height = Math.floor(ch * scale) + 'px';
}

// pump shows queued bytes at the emulated modem speed.
function pump(ts) {
    if (queue.length) {
        const cps = settings.speed / 10;
        const now = ts || performance.now();
        budget += ((now - (pump.last || now)) / 1000) * cps;
        pump.last = now;
        let n = Math.floor(budget);
        if (n > 0) {
            budget -= n;
            const out = [];
            while (n > 0 && queue.length) {
                const head = queue[0];
                if (head.length <= n) { out.push(head); n -= head.length; queue.shift(); } else {
                    out.push(head.subarray(0, n)); queue[0] = head.subarray(n); n = 0;
                }
            }
            for (const b of out) term.write(b);
        }
        requestAnimationFrame(pump);
    } else {
        pump.last = 0;
        budget = 0;
    }
}

function show(bytes) {
    if (!settings.speed) { term.write(bytes); return; }
    const start = queue.length === 0;
    queue.push(bytes);
    if (start) requestAnimationFrame(pump);
}

function send(text) {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(new TextEncoder().encode(text));
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function typeLocal(text, ms) {
    for (const ch of text) { term.write(ch); await sleep(ms); }
}

async function call() {
    if (online) return;
    online = true;
    $('call').disabled = true;
    term.reset();
    if (settings.dial) {
        await typeLocal('ATZ\r\n', 40);
        await sleep(300);
        term.write('OK\r\n');
        await typeLocal('ATDT ' + location.host + '\r\n', 40);
        status('Dialing…');
        // The modem's speaker, if the browser lets the page make sound;
        // else a quiet wait.
        const heard = settings.sound && typeof Modem !== 'undefined' &&
            await Modem.play(location.host, settings.speed, status).catch(() => false);
        if (!heard) await sleep(1800);
        const bps = settings.speed || 33600;
        term.write('CONNECT ' + bps + '\r\n');
        await sleep(400);
    }
    status('Connecting…');
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    ws = new WebSocket(proto + '//' + location.host + location.pathname.replace(/[^/]*$/, '') + 'ws');
    ws.binaryType = 'arraybuffer';
    ws.onopen = () => {
        status('Online');
        ws.send(JSON.stringify({ cols: term.cols, rows: term.rows }));
    };
    ws.onmessage = (e) => {
        if (e.data instanceof ArrayBuffer) show(new Uint8Array(e.data));
        else control(e.data);
    };
    ws.onclose = () => {
        const wasOpen = online;
        ws = null;
        online = false;
        $('call').disabled = false;
        status('Offline');
        if (wasOpen) {
            const finish = () => { if (queue.length) { setTimeout(finish, 100); return; } term.write('\x1b[0m\r\nNO CARRIER\r\n'); };
            finish();
        }
    };
}

// control acts on a message from the BBS beside the screen: a file to
// download, through the short-lived link the BBS made for it.
function control(text) {
    let m;
    try { m = JSON.parse(text); } catch (e) { return; }
    if (typeof m.download === 'string' && /^dl\/[0-9a-f]+\//.test(m.download)) {
        const a = document.createElement('a');
        a.href = location.pathname.replace(/[^/]*$/, '') + m.download;
        a.download = m.name || '';
        document.body.appendChild(a);
        a.click();
        a.remove();
    }
}

function key(e) {
    if (e.target.closest && e.target.closest('#bar, dialog')) return;
    // Copy with the usual keys when something is selected.
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c' && selection.text) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v') return; // paste comes as an event
    const b = keyBytes(e);
    if (b === null) return;
    e.preventDefault();
    if (!online && e.key === 'Enter') { call(); return; }
    send(b);
}

// Selecting with the mouse copies the text; the selection is drawn over
// the canvas.
const selection = { start: -1, end: -1, text: '' };
function cellAt(e) {
    const r = term.canvas.getBoundingClientRect();
    const x = Math.floor(((e.clientX - r.left) / r.width) * term.cols);
    const y = Math.floor(((e.clientY - r.top) / r.height) * term.rows);
    return Math.max(0, Math.min(term.rows - 1, y)) * term.cols + Math.max(0, Math.min(term.cols - 1, x));
}
function drawSelection() {
    const box = $('sel');
    box.innerHTML = '';
    if (selection.start < 0) return;
    let [a, b] = [selection.start, selection.end];
    if (a > b) [a, b] = [b, a];
    const cw = 100 / term.cols;
    const chh = 100 / term.rows;
    for (let r = Math.floor(a / term.cols); r <= Math.floor(b / term.cols); r++) {
        const from = Math.max(a, r * term.cols) % term.cols;
        const to = Math.min(b, r * term.cols + term.cols - 1) % term.cols;
        const d = document.createElement('div');
        d.style.left = from * cw + '%';
        d.style.top = r * chh + '%';
        d.style.width = (to - from + 1) * cw + '%';
        d.style.height = chh + '%';
        box.appendChild(d);
    }
}

async function start() {
    term = new Terminal($('term'), await loadFont(settings.font));
    term.onReply = send;
    term.onBell = () => { $('screen').classList.add('bell'); setTimeout(() => $('screen').classList.remove('bell'), 150); };
    $('speed').value = String(settings.speed);
    $('font').value = settings.font;
    $('dial').checked = settings.dial;
    $('sound').checked = settings.sound;
    $('sound').disabled = !settings.dial;
    $('crtfx').checked = settings.crt;
    document.body.classList.toggle('crt', settings.crt);

    $('speed').onchange = () => { settings.speed = Number($('speed').value); save(); if (!settings.speed && queue.length) { for (const b of queue) term.write(b); queue = []; } };
    $('font').onchange = async () => { settings.font = $('font').value; save(); term.setFont(await loadFont(settings.font)); fit(); };
    $('dial').onchange = () => { settings.dial = $('dial').checked; $('sound').disabled = !settings.dial; save(); };
    $('sound').onchange = () => { settings.sound = $('sound').checked; save(); };
    $('crtfx').onchange = () => { settings.crt = $('crtfx').checked; save(); document.body.classList.toggle('crt', settings.crt); };
    $('call').onclick = () => call();
    $('about-btn').onclick = () => { $('credit').textContent = term.font.credit; $('about').showModal(); };
    $('about-close').onclick = () => $('about').close();

    document.addEventListener('keydown', key);
    document.addEventListener('paste', (e) => {
        const text = (e.clipboardData || window.clipboardData).getData('text');
        if (text) { e.preventDefault(); send(text.replace(/\r?\n/g, '\r')); }
    });

    // The phone keyboard: a hidden text field takes the typing.
    const kbd = $('kbd');
    $('screen').addEventListener('click', () => { if (matchMedia('(pointer: coarse)').matches) kbd.focus(); });
    kbd.addEventListener('input', () => { if (kbd.value) { send(kbd.value); kbd.value = ''; } });
    for (const b of document.querySelectorAll('#keys button')) {
        b.addEventListener('click', () => { send(JSON.parse('"' + b.dataset.send + '"')); kbd.focus(); });
    }

    const scr = $('screen');
    scr.addEventListener('mousedown', (e) => {
        if (e.button !== 0) return;
        selection.start = selection.end = cellAt(e);
        selection.text = '';
        drawSelection();
        const move = (ev) => { selection.end = cellAt(ev); drawSelection(); };
        const up = () => {
            document.removeEventListener('mousemove', move);
            document.removeEventListener('mouseup', up);
            if (selection.start === selection.end) { selection.start = -1; drawSelection(); return; }
            selection.text = term.textOf(selection.start, selection.end);
            if (navigator.clipboard) navigator.clipboard.writeText(selection.text).catch(() => {});
            setTimeout(() => { selection.start = -1; selection.text = ''; drawSelection(); }, 800);
        };
        document.addEventListener('mousemove', move);
        document.addEventListener('mouseup', up);
    });

    window.addEventListener('resize', fit);
    fit();
    // Browsers make sound only after the caller does something: with the
    // modem's speaker on, the caller dials.
    if (settings.dial && settings.sound) term.write('Press Enter or click Call to dial.\r\n');
    else call();
}

start();
