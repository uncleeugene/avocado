# TODO: avocado

The plan is [docs/design.md](docs/design.md); its Section 14 has the
milestones. Other programs of the suite keep their own TODO.

## 0.2: reading

Merged 2026-12-06 (PR #2), not released yet: `node.yaml` (the `bbs`
section), area groups with read levels, the area list, the reader,
last-read per caller, the mailbox, the new mail scan (also at login), new
callers starting at the newest messages; the charset choice shown in each
charset, and SyncTERM's CP866 font; Ctrl-E at any prompt asks the charset
again (PR #3); the sysop menu: the user editor and disconnecting a node
(PR #4). monode's node.reference.yaml has the
new keys, and avocado loads it.

Left for 0.2:

- **monode:** a third container, telnet published as `23:2323`, the web
  terminal on `127.0.0.1:8070` (monode's TODO). Needs the repository to
  be fetchable: public, or built another way.
- **Flags on area groups (on `feature/area-flags`, not merged yet):**
  `flags` to see a group, `write_flags` to write in it (from 0.3).
- **Try it** on a real base, by hand in SyncTERM, PuTTY, plain telnet and
  a CP866 terminal.

## 0.3: writing

Merged 2026-12-06, not released yet:

- **Posting** (PR #6): the groups' `write` level and `write_flags`, and
  motoss's read-only areas, enforced; replies (R) and new messages (E)
  from the reader, and the first message of an empty area; the line
  editor; templates and quoting from ftnkit; MSGID, REPLY, CHRS, TZUTC,
  tearline, origin; the toss after posting (momail's API, else the poke
  flag; posts within 20 seconds make one toss). New keys: `origin`,
  `tearline`, `template`, `quote_margin`, `mailer`, `poke`.
- **The full-screen editor** (PR #7): arrows, Home/End, PgUp/PgDn,
  Ins/overtype, paragraphs that re-wrap, Ctrl-Y, the quote window
  (Ctrl-Q), Ctrl-Z, the Esc menu with help; only what changed is redrawn.
  The editor choice in the settings (8), stored in `users.line_editor`
  (added to older databases at start).
- **Private messages** (PR #9): W in the mailbox, R on a letter from a
  caller; stored as received netmail from and to the main address; the
  recipient, if online, is told at the next menu; `private_level`.

Left:

- **monode:** the new keys in node.reference.yaml (`origin`, `tearline`,
  `template`, `quote_margin`, `mailer`, `poke`, `private_level`,
  `telnet_proxy_protocol`).
- **Try it** by hand: posting through a real toss, both editors in
  SyncTERM, PuTTY and plain telnet.

## Parked

- **Netmail out** from callers (design 7.4), parked 2026-12-06:
  premoderated, held in avocado's database until the sysop approves or
  rejects it in the sysop menu (a rejection comes back as a private
  message with the reason); `moderate_netmail: false` turns it off; the
  sysop's own netmail never held; addresses looked up in the nodelist
  index. Until then R on a letter from outside the BBS says replies by
  netmail come later.

## Telnet behind a proxy

Merged 2026-12-06 (PR #8): `telnet_proxy_protocol`
reads the PROXY header (v1, v2) from `trusted_proxies`, so callers
through nginx's stream module keep their own address.

## Later

Design, Section 12: file areas, ZModem, chat, SSH, doors, QWK.

## Done

### Prerequisites for 0.2, in other repos (2026-12-06)

- [ftnkit](https://github.com/uncleeugene/ftnkit) v0.1.0 with moread's
  `charset`, `compose` and `mailer`; moread 0.6.3 uses it, avocado too.
- The `bbs` section: node configuration 1.1 in motoss's spec (3.4),
  accepted by momail 0.8.3-alpha, motoss 0.4.2 and moread 0.6.4; monode
  builds them and its node.reference.yaml has the section.

### 0.1: the two terminals

Merged 2026-12-06 (PR #1); not released yet.

- `term`: keys, charsets (UTF-8, CP437, CP866, ASCII with
  transliteration), line input.
- `telnet`: option negotiation and the charset probe.
- `web`: the page, the WebSocket, the canvas renderer with the int10h
  fonts, modem speed, dialing, CRT look.
- Themes: screens with macros and the pager, YAML menus with levels and
  flags, English and Russian; the default theme.
- `users`: the sysop's account by setup code, signing up, logging in,
  lock-outs, levels, time limits, idle timeout; calls in `users.sqlite`.
- Who is online, last callers, user list, system info, settings.
