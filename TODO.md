# TODO: avocado

The plan is [docs/design.md](docs/design.md); its Section 14 has the
milestones. Other programs of the suite keep their own TODO.

## 0.2: reading

Built on `feature/0.2` (2026-12-06), not merged or released yet:
`node.yaml` (the `bbs` section), area groups with read levels, the area
list, the reader, last-read per caller, the mailbox, the new mail scan
(also at login), new callers starting at the newest messages.

Left for 0.2:

- **monode:** a third container, telnet published as `23:2323`, the web
  terminal on `127.0.0.1:8070` (monode's TODO). Needs the repository to
  be fetchable: public, or built another way.
- **monode's node.reference.yaml:** the new `bbs` keys (`message_charset`,
  `areas`, `addresses`).
- **Try it** on a real base, by hand in SyncTERM, PuTTY, plain telnet and
  a CP866 terminal.
- **Charset choice (done on the branch):** each choice is shown in its own
  charset, so the caller picks the line that looks right; SyncTERM is
  recognised by its device attributes and gets the CP866 font (CTerm's
  `CSI 0;25 SP D`) when it picks CP866. Check in SyncTERM.
- **A key to change the charset from any prompt**, for a caller who
  picked wrong and cannot read the menus.

## 0.3: writing

The full-screen and line editors, replies and new messages, private
messages between callers, premoderated netmail (the sysop menu's
approve/reject), the toss after posting.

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
