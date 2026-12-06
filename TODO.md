# TODO: avocado

The plan is [docs/design.md](docs/design.md); its Section 14 has the
milestones. Other programs of the suite keep their own TODO.

## 0.2: reading

Needs, in other repos:

- **The shared module:** [ftnkit](https://github.com/uncleeugene/ftnkit)
  is up with moread's `charset`, `compose` and `mailer` (2026-12-06);
  moread's switch to it is PR #5 there. avocado imports it from 0.2 on.
  The message base library (`ftn`, `msgbase`, `sqlitebase`, `nodelist`
  from motoss) may follow later, as its own piece of work.
- **`bbs` in `node.yaml`:** in motoss's node configuration spec (1.1,
  section 3.4) and accepted by momail, motoss and moread: PRs momail #23,
  motoss #7, moread #6 (2026-12-06). Each must be released (momail
  0.8.3-alpha, motoss 0.4.2, moread 0.6.4) before a `node.yaml` with it
  loads anywhere; then monode builds them.
- **monode:** a third container, telnet published as `23:2323`, the web
  terminal on `127.0.0.1:8070` (monode's TODO).

Then: area groups with levels, the area list, the reader, the new mail
scan, last-read per user, the mailbox.

## 0.3: writing

The full-screen and line editors, replies and new messages, private
messages between callers, premoderated netmail (the sysop menu's
approve/reject), the toss after posting.

## Later

Design, Section 12: file areas, ZModem, chat, SSH, doors, QWK.

## Done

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
