// The sounds of a dial-up call, for the Dial setting: dial tone, the
// number in touch-tones, a ring, the answer tone, and the two modems'
// handshake. Everything is computed here, sample by sample (no sound
// files), and played through a telephone line's band, 300-3400 Hz.
'use strict';

const Modem = (() => {
    const TAU = 2 * Math.PI;

    // The touch-tone pairs (Hz) of the digits.
    const dtmf = {
        '1': [697, 1209], '2': [697, 1336], '3': [697, 1477],
        '4': [770, 1209], '5': [770, 1336], '6': [770, 1477],
        '7': [852, 1209], '8': [852, 1336], '9': [852, 1477],
        '0': [941, 1336],
    };

    // number makes up a phone number from the host's name: the same BBS
    // always dials the same way.
    function number(host) {
        let h = 5381;
        for (const c of host) h = ((h * 33) ^ c.charCodeAt(0)) >>> 0;
        let n = '';
        for (let i = 0; i < 7; i++) { n += String((h >>> (i * 4)) % 10); }
        return n;
    }

    // Song is a buffer being filled, a segment at a time.
    class Song {
        constructor(rate) {
            this.rate = rate;
            this.parts = [];
            this.length = 0;
            this.marks = []; // [seconds, stage name]
        }
        get time() { return this.length / this.rate; }
        mark(stage) { this.marks.push([this.time, stage]); }
        // add appends seconds of f(t), t from 0 within the segment.
        add(seconds, f) {
            const n = Math.round(seconds * this.rate);
            const a = new Float32Array(n);
            for (let i = 0; i < n; i++) a[i] = f(i / this.rate, i);
            // 4 ms fades, so the joins do not click.
            const fade = Math.min(Math.round(0.004 * this.rate), n >> 1);
            for (let i = 0; i < fade; i++) { a[i] *= i / fade; a[n - 1 - i] *= i / fade; }
            this.parts.push(a);
            this.length += n;
        }
        silence(seconds) { this.add(seconds, () => 0); }
        tones(seconds, freqs, level = 0.5) {
            this.add(seconds, (t) => {
                let s = 0;
                for (const f of freqs) s += Math.sin(TAU * f * t);
                return (level * s) / freqs.length;
            });
        }
        samples() {
            const out = new Float32Array(this.length);
            let at = 0;
            for (const p of this.parts) { out.set(p, at); at += p.length; }
            return out;
        }
    }

    // fsk is frequency shift keying at baud, phase-continuous, random bits.
    function fsk(mark, space, baud, rate) {
        let phase = 0;
        let bit = 1;
        let next = 0;
        return (t) => {
            if (t >= next) { bit = Math.random() < 0.5 ? 1 : 0; next += 1 / baud; }
            phase += (TAU * (bit ? mark : space)) / rate;
            return Math.sin(phase);
        };
    }

    // psk is a carrier whose phase jumps at random at baud: the sound of
    // DPSK and QAM data.
    function psk(carrier, baud) {
        let offset = 0;
        let next = 0;
        return (t) => {
            if (t >= next) { offset = (Math.floor(Math.random() * 4) * Math.PI) / 2; next += 1 / baud; }
            return Math.sin(TAU * carrier * t + offset);
        };
    }

    // hiss is white noise through a resonator around centre Hz: scrambled
    // data, as the ear hears it.
    function hiss(centre, width, rate) {
        const r = Math.exp((-Math.PI * width) / rate);
        const c = 2 * r * Math.cos((TAU * centre) / rate);
        const r2 = r * r;
        const gain = (1 - r2) * 0.9;
        let y1 = 0;
        let y2 = 0;
        return () => {
            const y = gain * (Math.random() * 2 - 1) + c * y1 - r2 * y2;
            y2 = y1;
            y1 = y;
            return y;
        };
    }

    // compose writes the call: dialing, the ring, the answer, and the
    // handshake of a 2400 bps modem (V.22bis) or a fast one (V.34).
    function compose(rate, host, bps) {
        const s = new Song(rate);
        s.mark('Dialing…');
        s.silence(0.15);
        s.tones(0.8, [350, 440], 0.4);
        for (const d of number(host)) {
            s.tones(0.09, dtmf[d], 0.5);
            s.silence(0.07);
        }
        s.silence(0.5);
        s.mark('Ringing…');
        s.tones(1.1, [440, 480], 0.35);
        s.silence(0.4);
        s.mark('Handshake…');
        // The answer tone: 2100 Hz; fast modems reverse its phase every
        // 450 ms and give it a 15 Hz ripple (ANSam).
        const fast = !bps || bps > 2400;
        s.add(fast ? 1.6 : 1.0, (t) => {
            const flip = fast && Math.floor(t / 0.45) % 2 ? Math.PI : 0;
            const ripple = fast ? 0.8 + 0.2 * Math.sin(TAU * 15 * t) : 1;
            return 0.45 * ripple * Math.sin(TAU * 2100 * t + flip);
        });
        if (!fast) {
            // V.22bis: unscrambled ones at 2250 Hz, then both sides'
            // scrambled data, the low and the high channel.
            s.silence(0.08);
            s.tones(0.45, [2250], 0.4);
            const lo = psk(1200, 600);
            const hi = psk(2400, 600);
            s.add(1.3, (t) => 0.25 * (lo(t) + hi(t)));
            return s;
        }
        // V.8: both modems name what they can do, in V.21 tones.
        const call = fsk(980, 1180, 300, rate);
        const answer = fsk(1650, 1850, 300, rate);
        s.add(0.7, (t) => 0.25 * (call(t) + answer(t)));
        s.silence(0.1);
        // Line probing: a chord of tones across the line, twice.
        const probe = [];
        for (let f = 150; f <= 3750; f += 150) probe.push(f);
        s.tones(0.35, probe, 0.6);
        s.silence(0.06);
        s.tones(0.35, probe, 0.6);
        s.silence(0.1);
        // INFO exchange, then training: the long hiss, in two textures.
        const info = psk(1200, 600);
        s.add(0.3, (t) => 0.35 * info(t));
        const a = hiss(1800, 1400, rate);
        const ab = psk(1800, 2400);
        s.add(1.4, (t) => 0.5 * a() + 0.12 * ab(t));
        const b = hiss(1600, 2200, rate);
        s.add(1.1, () => 0.55 * b());
        return s;
    }

    // within resolves p, or undefined after ms: audio must never hold up a
    // call (a browser without a sound device may never answer).
    const within = (p, ms) => Promise.race([p, new Promise((r) => setTimeout(r, ms))]);

    // play plays a call to host at bps. onStage gets "Dialing…",
    // "Ringing…", "Handshake…" as they start. It resolves when the modems
    // are connected, or at once (false) when the browser plays no sound.
    async function play(host, bps, onStage) {
        const AC = window.AudioContext || window.webkitAudioContext;
        if (!AC) return false;
        let ctx;
        try {
            ctx = new AC();
            if (ctx.state === 'suspended') await within(ctx.resume(), 1000);
        } catch (e) {
            return false;
        }
        if (ctx.state !== 'running') { ctx.close().catch(() => {}); return false; }
        const song = compose(ctx.sampleRate, host, bps);
        const buf = ctx.createBuffer(1, song.length, ctx.sampleRate);
        buf.copyToChannel(song.samples(), 0);
        const src = ctx.createBufferSource();
        src.buffer = buf;
        // The telephone line: 300-3400 Hz, not loud.
        const hp = ctx.createBiquadFilter();
        hp.type = 'highpass';
        hp.frequency.value = 300;
        const lp = ctx.createBiquadFilter();
        lp.type = 'lowpass';
        lp.frequency.value = 3400;
        const vol = ctx.createGain();
        vol.gain.value = 0.25;
        src.connect(hp).connect(lp).connect(vol).connect(ctx.destination);
        const timers = song.marks.map(([at, stage]) => setTimeout(() => onStage && onStage(stage), at * 1000));
        // The song's own length decides, not the end event, which a
        // browser without a sound device may never send.
        await new Promise((resolve) => {
            src.start();
            setTimeout(resolve, (song.length / ctx.sampleRate) * 1000 + 100);
        });
        timers.forEach(clearTimeout);
        try { src.stop(); } catch (e) { /* already ended */ }
        ctx.close().catch(() => {});
        return true;
    }

    return { play };
})();
