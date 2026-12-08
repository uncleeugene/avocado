# avocado — design

Status: draft 2: the decisions of Section 13 are made. Nothing is built yet.

avocado is a bulletin board system for the FidoNet node suite: callers
reach it by telnet or in a web browser, read and write the node's echomail
and netmail, and leave. It is the fourth program beside momail (mailer),
motoss (tosser) and moread (the sysop's own reader).

The feel is a BBS of the 1990s, in the spirit of Tornado and its
contemporaries: keyboard menus on ANSI screens, hotkeys, a "More?" prompt,
the sysop's own art. The screens, menus and texts are avocado's own.

## 1. Goals and non-goals

Goals:

- **One session, two ways in.** Telnet and the browser run the same
  session code; the browser is a terminal, not a web site. A caller logs
  in on the BBS's login screen in both.
- **Authentic in the browser.** avocado draws its own terminal: a canvas,
  a VGA bitmap font, 16 colours, blinking, a cursor. It looks like a
  terminal program of the time, not like a page.
- **International.** English by default; every text a caller sees comes
  from a language file, so other languages are a file each. Russian is
  provided. Screens can be drawn per language.
- **Charsets:** UTF-8, CP437 and CP866 (and plain ASCII). CP866 is enough
  for Russian callers.
- **The node's mail.** Areas are motoss's message base, read and written
  the way moread does; mail written on the BBS goes out with the next toss.
- **The sysop decides.** Menus, screens, access levels and texts are files
  the sysop edits; avocado ships a complete default set.
- **Part of the suite.** It reads `node.yaml`, runs in monode as a third
  container, and talks to momail's API like moread.

Not in the first version (Section 12 has the later list): file areas,
ZModem, door games, SSH, QWK, chat between callers, a web admin.

Not a goal: modems. Telnet and WebSocket only. (Emulating one for the look
is, see 4.3.)

## 2. Shape

One Go binary, `avocado`, one process:

```
telnet :2323 ─┐
              ├─> Term ──> Session (menus, screens, reader, editor, ...)
web :8070 ────┘                │
  (page + WebSocket)           ├── users.sqlite      (avocado's own)
                               ├── message base      (motoss's, shared)
                               └── momail's API      (toss after posting)
```

- A **Term** (Section 3) is one caller's terminal: bytes in and out, its
  size, its charset, decoded keys. Telnet and WebSocket each make one.
- A **Session** is a goroutine per caller: login, then menus until the
  caller leaves or the time is up. It only knows Term.
- **Nodes:** each session is a numbered node (Node 1, Node 2, ...), as
  callers expect; `max_nodes` limits them.

Packages (planned):

| Package | |
|---|---|
| `term` | Term, key decoding, ANSI output, charset encoding, line input |
| `telnet` | the telnet server and option negotiation |
| `web` | the HTTP server: the terminal page, the WebSocket, static files |
| `session` | login, the menu engine, actions |
| `screen` | screen files, macros, the "More?" pager |
| `menu` | menu files and their checks |
| `lang` | language files |
| `users` | the user database |
| `msgs` | message areas: lists, reading, writing (on motoss's base) |
| `editor` | the full-screen and line editors |
| `config` | avocado.yaml and the `bbs` section of node.yaml |

## 3. The terminal

### 3.1 Term

```go
type Term interface {
    Write(p []byte) (int, error)     // already encoded for the caller
    ReadKey(ctx) (Key, error)        // a decoded key: rune, arrow, F-key, Enter, Esc, ...
    Size() (cols, rows int)
    Charset() Charset                // UTF-8, CP437, CP866, ASCII
    Caps() Caps                      // ANSI colour, cursor movement; dumb
    Remote() string                  // address, for logs and limits
}
```

The session writes UTF-8 text and ANSI sequences to a writer on top of
Term that encodes text to the caller's charset; it never sees bytes of a
code page.

**Keys:** arrows, Home/End, PgUp/PgDn, Ins/Del and F1–F10 from VT100,
xterm, ANSI.SYS and SyncTERM sequences; a lone Esc after a short pause
(100 ms) is Esc. Backspace is BS or DEL.

**Size:** 80×25 unless the terminal tells (telnet NAWS, the browser).
Screens are drawn for 80 columns; the pager uses the real height.

### 3.2 Charsets

Internally all text is UTF-8. Out:

| Charset | Who | |
|---|---|---|
| CP437 | SyncTERM, NetRunner, old terminals, ANSI art lovers | box drawing, blocks, Latin accents |
| CP866 | Russian terminals (Telemate, Terminate, ...) | the same box drawing and blocks, Cyrillic |
| UTF-8 | modern telnet clients, the browser | everything |
| ASCII | dumb terminals | box drawing becomes `+-|`, the rest `?` |

CP437 and CP866 share the box-drawing and block characters (0xB0–0xDF),
so the same ANSI screen works in both.

**Choosing:** a new caller is asked on the first screen, after a guess:
over telnet, avocado prints a UTF-8 character and asks for the cursor
position (`ESC[6n`); one column moved is UTF-8, three is an 8-bit
terminal, no answer is a dumb one. The guess is the default answer, and
the choice is kept in the user's settings. The browser is always UTF-8.

**Screens** are stored in their own charset (CP437 or CP866 bytes, as
ANSI editors such as PabloDraw and Moebius save them; or UTF-8), decoded
once when loaded, and encoded per caller on output. A screen's charset
comes from its SAUCE record, else from its folder's setting, else CP437.

**Messages** are decoded from their CHRS kludge (moread's `charset`
package) and written with the caller's choice of CHRS: CP866 for areas
whose default charset is CP866, else the area's default, else UTF-8 when
the text needs it (as moread does).

### 3.3 Telnet

A plain telnet server on `telnet_listen` (default `:2323`; publish it as
23). It negotiates WILL ECHO, WILL SGA, DO NAWS, DO TTYPE and BINARY both
ways, strips IAC from input, doubles 0xFF on output, and turns CR NUL /
CR LF into Enter. TTYPE helps the guess of 3.2 (ANSI, VT100, XTERM,
SYNCTERM, ...). Clients that negotiate nothing (raw TCP, netcat) still
work, as dumb or ANSI terminals.

Telnet is plain text, passwords included; the doc for sysops says so.
SSH is on the later list.

## 4. The browser terminal

### 4.1 The page

`web_listen` (default `:8070`) serves one page: a terminal, full window,
centred, black around it. No web login: the BBS's login screen runs in
the terminal. Behind a reverse proxy with HTTPS for anything but a LAN,
as moread.

- **Renderer:** our own, in plain JavaScript: an ANSI parser (the subset
  BBS screens use: SGR colours and attributes incl. iCE colours and blink,
  cursor movement and save/restore, erase, scroll region, `ESC[6n`) and a
  canvas that draws a cell grid from a bitmap font. No xterm.js.
- **Font:** VGA 8×16 by default, with 8×8 (80×50) and a 9-pixel-wide
  variant; scaled by whole pixels. A font with CP437 and CP866 glyphs is
  needed: the int10h "Oldschool PC Font Resource" fonts (CC BY-SA 4.0),
  which cover both, credited on the page's About box and in the README.
- **Colours:** the VGA palette; blink as real blinking (or iCE colours
  when the screen asks).
- **Keyboard:** keys become the byte sequences a terminal would send; the
  page keeps focus and captures F-keys and arrows. On a phone, a row of
  extra keys (Esc, arrows, Enter) under the terminal.
- **Copy and paste:** select with the mouse, paste is typed in (as text,
  rate limited).

### 4.2 The wire

The WebSocket carries the same bytes as telnet would, UTF-8, plus a few
JSON control messages: the window size, the font, a "ping". The server
side makes a Term of it; nothing else in avocado knows it is a browser.

### 4.3 The old touch

Off by default, each a setting of the page (and the sysop's default):

- **The call:** before connecting, the page "dials": `ATDT`, a ringing
  line, `CONNECT 33600`, then the BBS. Sound optional, off by default.
- **Speed:** output paced as a modem of a chosen speed (2400 to 33600 bps
  or unlimited), so ANSI screens paint line by line.
- **CRT:** scanlines and a slight glow.

## 5. Screens, menus, texts

All three live in a **theme folder** the sysop can copy and change;
avocado ships `themes/default` (English and Russian). A file missing from
the sysop's theme comes from the default one.

```
themes/default/
  screens/            WELCOME.ANS, LOGON.ANS, MAIN.ANS, GOODBYE.ANS, NEWUSER.ANS, ...
  screens/ru/         per-language screens, when they differ
  menus/              main.yaml, messages.yaml, settings.yaml, sysop.yaml, ...
  lang/               en.yaml, ru.yaml
```

### 5.1 Screens

ANSI (`.ANS`) or plain (`.ASC`) files, CP437/CP866/UTF-8 (3.2). For a
caller without ANSI the `.ASC` version is shown, else the `.ANS` without
colours. A screen may hold **macros**, replaced when shown:

| Macro | |
|---|---|
| `@USER@`, `@REALNAME@`, `@LOCATION@` | the caller |
| `@LEVEL@`, `@CALLS@`, `@LASTCALL@`, `@TIMELEFT@` | their account |
| `@NODE@`, `@BBSNAME@`, `@SYSOP@`, `@ADDRESS@` | the system |
| `@DATE@`, `@TIME@` | now |
| `@NEWMAIL@` | new mail for the caller |
| `@PAUSE@`, `@CLS@` | wait for a key; clear the screen |

A macro can be padded to a width (`@USER:20@`), so ANSI layouts keep
their columns. Long screens stop at "More? (Y/n/=)" by the caller's
height, unless the caller turned it off.

### 5.2 Menus

A menu is a YAML file: the screen shown, a prompt, and items.

```yaml
screen: MAIN
prompt: "@TIMELEFT@ min left. Your choice: "
items:
  - key: M
    text: Message areas
    do: menu messages
  - key: N
    text: New mail scan
    do: scan new
  - key: W
    text: Who is online
    do: who
  - key: S
    text: Sysop menu
    do: menu sysop
    level: 255
  - key: G
    text: Goodbye
    do: logoff
```

- **Actions** (`do`) are a fixed list of avocado's own (`menu`, `back`,
  `screen`, `areas`, `read`, `post`, `scan`, `who`, `lastcallers`,
  `userlist`, `settings`, `page`, `bulletins`, `logoff`, ...), with
  arguments.
- **Access:** `level` (0–255) and `flags` (letters the sysop gives users,
  A–Z) per item; an item the caller cannot use is not shown and its key
  does nothing.
- **Hotkeys:** one key runs the item at once; callers who prefer can turn
  hotkeys off and type commands with Enter.
- When the menu's screen lists the items itself (ANSI art), `text` is
  only for the generated list a menu without a screen gets.
- Menus are checked when avocado starts and when they change: an unknown
  action, a missing screen or menu is an error in the log, not on a
  caller's screen.

### 5.3 Texts

Every prompt and message is a key in a language file (`lang/en.yaml`:
`login.name: "Your name: "`). Plural forms and date formats per language.
The caller picks the language at the first screen (or the sysop's default)
and can change it in their settings.

## 6. Callers

### 6.1 Users

avocado's own SQLite database, `users.sqlite` in its data folder (not in
the message base). A user has: a name (unique, case-insensitive), a
password (bcrypt), level and flags, location, e-mail (optional, never
shown), charset, language, screen height, hotkeys on/off, editor choice,
first and last call, calls, minutes used today, messages written.

**Names:** callers pick a handle, and mail shows the handle. FidoNet
echoes often expect real names: `real_names: true` asks for a first and
last name instead and uses that. Default: handles.

**Levels:** settings per level: minutes per day, minutes per call, and
what the level may do (post in echomail, write netmail). Defaults:
0 locked out; 10 new user (read, write locally); 20 validated (echomail,
netmail); 100 co-sysop; 255 sysop.

### 6.2 Logging in

1. Charset and language (3.2, 5.3), for new terminals only.
2. Name. "NEW" or an unknown name offers to sign up.
3. Password; 3 tries, then goodbye. Failures count per address and per
   user: after too many, the address waits (like moread's lock-out).
4. The logon screens, bulletins and the new-mail scan, then the main menu.

**Signing up:** name, location, password twice, the charset and editor
questions; the new user gets `new_user_level`. `validate: sysop` holds
them at that level until the sysop raises it; `validate: none` gives
`validated_level` at once.

**The sysop's account:** made on first start from `node.sysop` with a
setup code in the log, as moread does it.

### 6.3 Limits and safety

- `max_nodes`, at most `per_address` sessions from one address.
- Idle timeout (default 5 minutes, a warning first), time left per day.
- Banned names (a list, with wildcards) and banned addresses (and CIDR
  ranges).
- Input is length-limited everywhere; nothing a caller types reaches a
  shell.

## 7. Message areas

### 7.1 On motoss's base

avocado opens the message base read-only for reading (plain SQL from the
message base spec, as moread's `store` does) and writes through motoss's
`sqlitebase`, `state = 'local'`, so the next `motoss scan` exports it.
Many sessions share one open base.

**Last-read and read marks** use the spec's `lastread` and per-reader
tables with the user's name as `reader` (the spec names this case). The
sysop's own account and moread then share positions when their names are
the same, which is what a sysop wants.

**New** in an area means after the caller's highest read message
(`high_id`), as BBSes count it; reading sets the read flag too, so moread
shows the same. A new caller's positions start at the newest message of
every area, so they are not met by years of mail. In the mailbox, new
means letters to the caller without the read flag.

### 7.2 What callers see

The `bbs` configuration (Section 9) lists **area groups**, each with
areas (tags, with wildcards) and the levels to read and to write:

```yaml
areas:
  - name: Local
    areas: [LOCAL.*]
    read: 10
    write: 10
  - name: FidoNet echoes
    areas: ["*"]           # every echo area not listed above
    read: 10
    write: 20
```

Netmail, bad and dupe areas are never listed as areas. The caller's
**mailbox** holds only private messages between callers (7.4). FidoNet
netmail is apart, under **Netmail** in the main menu, for callers at
`netmail_level` (default 255: the sysop only): messages in the netmail
area addressed to their name (at one of the node's addresses), and those
they wrote; nobody else's. The sysop sees all netmail.

### 7.3 Reading

- Area list with new counts, by group; `J`ump to an area by number or tag.
- The reader: header (from, to, subject, date, area, n of m), the text
  with quotes coloured, kludges hidden (the sysop can show them), and keys:
  next/previous, reply, reply by netmail, thread up/down, mark, back to
  the list, "read on" through all new mail.
- **New mail scan** at login and from the menu: areas with new messages,
  then mail to the caller first.

### 7.4 Writing

- **Full-screen editor** for ANSI callers: arrows, Ins/Del, word wrap,
  a quote window to pick the quoted lines, Ctrl-Z or `/s` to save, Esc for
  a menu (save, abort, quote, help). **Line editor** for dumb terminals
  and those who like it.
- Replies quote the FidoNet way and follow GoldED-style templates; the
  messages carry MSGID, REPLY, CHRS, TZUTC, a tearline (`avocado 0.1`) and
  the origin (`bbs.origin`, default the node's name and address).
- **Private messages** between callers: a caller writes to another
  user's name, and avocado stores the message in the private area
  (`private_area`, default `BBS.PRIVATE`, of kind `local`, created when
  missing), addressed to that name at the node's main address, as
  received mail (`state = 'received'`). A local area is never exported,
  so it never leaves the node, and it is kept apart from the sysop's real
  netmail. The area is not listed with the others; callers read their
  letters in the mailbox, the sysop everyone's (A switches). In 0.4 and
  before they were in the netmail area; at startup avocado moves those
  (private, received, from and to one of the node's addresses, between
  two users) to the private area, with their read flags.
- **Netmail out** (to another FidoNet address) from a caller, from their
  name at the node's main address, with the nodelist index to look
  addresses up by sysop name, as moread does. It is **premoderated**: it
  waits in avocado's database until the sysop approves it in the sysop
  menu, and only then goes into the message base as `local` mail for the
  next toss. A rejected one comes back to the caller as a private message
  with the sysop's reason. The caller sees their waiting netmail in their
  mailbox, marked "waiting for the sysop". (`moderate_netmail: false`
  turns it off; the sysop's own netmail is never held.)
- After saving: ask momail's API for a toss, or create the poke flag, as
  moread does (one toss for a burst of posts).

### 7.5 Shared code with moread

moread's `charset` and `compose` packages (decoding, quoting, templates,
building a message), its `mailer` client and the read side of `store` are
what avocado needs too. They move into a **module of their own**
(working name `ftnkit`, github.com/uncleeugene/ftnkit), so that building
one program never means fetching another; moread then uses them from
there.

The same reasoning applies to what moread, monode and avocado import
from motoss today (`ftn`, `msgbase`, `sqlitebase`, `nodelist`): they are
the message base library, not the tosser. They can move into ftnkit too,
with motoss importing them, but that is a bigger change across all
programs. First step: moread's packages; the message base library
afterwards, as its own piece of work.

## 8. The rest of the first version

- **Who is online:** node, name, location, what they do ("Reading
  FIDOTEST").
- **Last callers**, **user list** (names and locations only).
- **Bulletins:** numbered screens in `screens/BULLETIN*.ANS`, the new ones
  shown at login.
- **Mailbox:** private messages to and from the caller. **Netmail**
  (at `netmail_level`): FidoNet netmail to the caller and their own, with
  the netmail waiting for the sysop marked.
- **Page the sysop:** the page shows in the log and in the sysop's
  who-is-online, with the caller's note; real chat is later.
- **Settings:** charset, language, screen height, hotkeys, editor,
  password.
- **The sysop menu:** list, edit, validate and delete users; approve or
  reject waiting netmail; kick a node; reload menus and screens.
- **Logs:** a log of calls (who, from where, how long, what they wrote)
  like momail's session history, in the `calls` table of
  `users.sqlite`.

## 9. Configuration

avocado's settings go in the `bbs` section of `node.yaml`, or in its own
`avocado.yaml` for a BBS without the rest of the suite. It finds the file
the way the others do (`-c`, `AVOCADO_CONFIG`, `FTN_CONFIG`, ...).

From the shared sections it takes the node's name, sysop and addresses,
the message base, the nodelist index, the flags folder, and momail's API
address and token (as moread does).

```yaml
bbs:
  name: Jazz Station BBS            # default: node.name
  telnet_listen: ":2323"
  web_listen: ":8070"
  data_dir: /home/ftn/data/bbs      # users.sqlite (users and calls)
  theme: /home/ftn/bbs-theme         # default: the built-in theme
  language: en
  max_nodes: 8
  per_address: 2
  idle_minutes: 5
  real_names: false
  moderate_netmail: true
  validate: sysop
  new_user_level: 10
  validated_level: 20
  levels:
    10: { minutes_per_day: 60, echomail: false, netmail: false }
    20: { minutes_per_day: 120, echomail: true, netmail: true }
  areas: [ ... ]                    # Section 7.2
  origin: Jazz Station BBS, Almaty
  mailer:
    url: http://momail:8080
```

**The node configuration spec needs a change:** every program refuses
unknown top-level keys, so `bbs` must be added to the spec (motoss's
`docs/node-config-spec.md`) and accepted (ignored) by momail, motoss and
moread before a `node.yaml` with it loads anywhere. That is a small
release of each, before avocado's first.

## 10. Running it

- **monode:** a third container `avocado`, built from its repository,
  with the data folder and `config` mounted (read-only), telnet published
  as `23:2323` and the web terminal on `127.0.0.1:8070` for a reverse
  proxy. (Ports decided: 2323 and 8070.)
- **Alone:** one binary for Linux, macOS and Windows, as the others.

## 11. Testing

- The Term and telnet layer: option negotiation, IAC, keys, charsets, with
  recorded byte streams.
- Sessions driven by a scripted fake Term: log in, sign up, read, post,
  run out of time; screens compared as text.
- Messages against a scratch motoss base, as moread's tests do.
- The browser renderer: screenshots of known ANSI screens in headless
  Chrome, compared by eye at first.
- By hand: SyncTERM, NetRunner, PuTTY, plain `telnet`, a Russian CP866
  terminal, and the browser on a phone.

## 12. Later

In rough order:

1. **File areas** and **ZModem**: milestone 0.4 (Section 14).
2. **Chat:** between callers on different nodes, and sysop chat.
3. **SSH**, so passwords are not sent in the clear.
4. **Door games:** external programs with `DOOR.SYS` / `DORINFO1.DEF`,
   stdin/stdout or a socket.
5. **QWK** offline mail packets.
6. Oneliners, polls, a time bank.

## 13. Decisions

Made (2026-12-06):

1. **Shared code:** a module of its own (7.5), not motoss: every program
   uses it, and building one should not fetch another.
2. **Font:** the int10h fonts, with attribution (4.1).
3. **Ports:** telnet 2323 (published as 23), web 8070.
4. **Names:** handles by default; `real_names: true` for real names (6.1).
5. **Messages between callers:** allowed (private messages, 7.4).
   **Netmail out:** premoderated by the sysop (7.4).
6. **The first milestone:** both terminals at once, with basic
   functionality, to see how it feels (Section 14).

## 14. Milestones

**0.1: the two terminals.** Enough to call it and look around:

- Term, the telnet server, the WebSocket and the browser renderer with
  the int10h font; the charset probe and choice; UTF-8, CP437, CP866,
  ASCII.
- The menu engine, screens with macros and the pager, language files
  (English and Russian), a small default theme: welcome, logon, main
  menu, goodbye.
- Users: the sysop's account by setup code, signing up, logging in,
  lock-outs, levels, time limits, idle timeout.
- Who is online, last callers, user list, settings.
- The `bbs` section in avocado's own file only (node.yaml waits for the
  spec change).

**0.2: reading.** ftnkit with moread's packages; areas, the reader, the
new mail scan, last-read; `bbs` in node.yaml and the other three
accepting it; the monode container.

**0.3: writing.** The editors, replies and new messages, private
messages, premoderated netmail, the toss after posting.

**0.4: files** (chosen 2026-12-07), in three steps:

1. File areas and browser downloads: motoss's file echoes and the
   sysop's own folders, in groups with read and download levels; lists
   with files.bbs descriptions, the files new since the last call, a
   search; downloads over HTTP through a link made for the caller (the
   page is told over the WebSocket, beside the screen); limits per day.
2. ZModem downloads for telnet (package zmodem: the sending side, CRC-16
   and CRC-32, streaming or acknowledged frames, resume, ZRPOS, skip and
   cancel; every byte that telnet or flow control could touch escaped),
   with the line handed over raw for the transfer (term.Transfer); and
   the same link for telnet clients without ZModem (`web_url`).
3. Uploads: left out of 0.4 (2026-12-07), for later; into a folder the
   sysop reviews, never straight into a file echo.

Then the list of Section 12.
