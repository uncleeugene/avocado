# TODO: avocado

The plan is [docs/design.md](docs/design.md); its Section 14 has the
milestones. Other programs of the suite keep their own TODO.

## 0.1: the two terminals

Enough to call it and look around (design, Section 14).

- `term`: Term, key decoding, the charset writer (UTF-8, CP437, CP866,
  ASCII), line input.
- `telnet`: the server and option negotiation (ECHO, SGA, NAWS, TTYPE,
  BINARY); the charset probe.
- `web`: the page, the WebSocket, the renderer (ANSI parser, canvas, the
  int10h fonts with attribution, the VGA palette, keyboard, phone keys).
- `screen`, `menu`, `lang`: screens with macros and the pager, YAML
  menus with levels and flags, English and Russian texts; a small default
  theme (welcome, logon, main menu, goodbye).
- `users`: the sysop's account by setup code, signing up (handles by
  default), logging in, lock-outs, levels, time limits, idle timeout.
- Who is online, last callers, user list, settings.
- `avocado.yaml` only; `node.yaml` waits for 0.2.

## 0.2: reading

Needs, in other repos:

- **The shared module** (working name `ftnkit`, a new repository):
  moread's `charset`, `compose` and `mailer` packages, released; moread
  imports them from there (moread's TODO). The message base library
  (`ftn`, `msgbase`, `sqlitebase`, `nodelist` from motoss) may follow
  later, as its own piece of work.
- **`bbs` in `node.yaml`:** added to motoss's node configuration spec,
  and accepted (ignored) by momail, motoss and moread, each released,
  before a `node.yaml` with it loads anywhere (their TODOs).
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
