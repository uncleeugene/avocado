# TODO: avocado

The plan is [docs/design.md](docs/design.md); its Section 14 has the
milestones. Other programs of the suite keep their own TODO.

## Open

- **Try it** on a real base, by hand: SyncTERM, PuTTY, plain telnet and a
  CP866 terminal; both editors; posting through a real toss; private
  messages; the monode container (`--profile bbs`) behind nginx with
  `telnet_proxy_protocol`.
- **Try ZModem with real terminals:** SyncTERM, NetRunner, Tera Term,
  lrzsz's `rz` (through `telnet -8` or similar). 0.4.0 was tested only
  against the tests' own receiver (internal/zmtest).
- motoss's spec 3.4 could say avocado uses the private area.

## Parked

- **Netmail out** from callers (design 7.4), parked 2026-12-06:
  premoderated, held in avocado's database until the sysop approves or
  rejects it in the sysop menu (a rejection comes back as a private
  message with the reason); `moderate_netmail: false` turns it off; the
  sysop's own netmail never held; addresses looked up in the nodelist
  index. Until then R on a letter from outside the BBS says replies by
  netmail come later.

## Later

- **Uploads** (0.4's third step, left out of 0.4 on 2026-12-07): into a
  folder the sysop reviews, never straight into a file echo; ZModem
  receive on telnet, a form in the browser.
- Design, Section 12: chat, SSH, doors, QWK.

## Done

- 0.4.3 (monode builds it, PR #10): ftnkit v0.1.1, CHRS IBMPC is read, and written in an IBMPC area, as
  `message_charset` when that is a DOS codepage (CP866), not CP437.

- monode builds 0.4.2 and motoss 0.4.3 (its PR #8, merged).
- 0.4.2: netmail apart from the mailbox (PR #16): the mailbox has only
  private messages; FidoNet netmail is under Netmail (E in the main menu)
  at `netmail_level` (default: the sysop only), the sysop's being all of
  it. The login notice and the scan count and read the two apart.
- monode builds 0.4.1 (its PR #7, merged): the reference declares
  BBS.PRIVATE and shows `bbs.private_area`.
- 0.4.1: private messages in a local area of their own (`private_area`,
  default BBS.PRIVATE, created when missing, never listed with the
  areas), apart from netmail; the old ones move there at startup with
  their flags and threads; the sysop's A in the mailbox shows everyone's
  (PR #15).
- monode builds 0.4.0 (its PR #6, merged): the reference has the new
  settings; file echoes are under data, which the container mounts
  already, and the compose file shows a volume for folders of the
  sysop's own.
### 0.4.0: files (2026-12-07)

[v0.4.0](https://github.com/uncleeugene/avocado/releases/tag/v0.4.0):

- **File areas** (PR #12): motoss's file echoes from node.yaml and the
  sysop's own folders (`file_areas`), in groups with read and download
  levels and flags (`file_groups`); area lists, file lists with
  files.bbs descriptions (`files_charset`), new files since the last
  call, search; downloads per day and megabytes per day by level.
- **Downloads:** in the browser terminal through a link made for the
  caller (an hour, resumable), the page told over the WebSocket; on
  telnet by ZModem (PR #14, which replaced #13: the sending side,
  term.Transfer for the raw line), or a link with `web_url`.
- Uploads left for later.

### 0.3.2: say why the call ends (2026-12-07)

[v0.3.2](https://github.com/uncleeugene/avocado/releases/tag/v0.3.2),
PR #11: a call that ends on a system error (a full disk at login) tells
the caller so before hanging up; the reason stays in the log. A users
database that fails as a password is checked is no longer taken for a
wrong password.

### 0.3.1: the modem's speaker (2026-12-06)

[v0.3.1](https://github.com/uncleeugene/avocado/releases/tag/v0.3.1),
PR #10: with Dial on, the browser terminal plays the call (dial tone,
touch-tones, ring, answer tone, a V.22bis or V.34 handshake), computed
in the page; with Sound on it waits for Enter or Call to dial.

### 0.3.0, the first release (2026-12-06)

[v0.3.0](https://github.com/uncleeugene/avocado/releases/tag/v0.3.0):
0.1, 0.2 and 0.3 below, zips for macOS, Linux and Windows. The
repository is public since then, with the MIT license (the VGA fonts
keep their CC BY-SA licence). monode builds it (PR #4 there): a third
container behind the `bbs` profile, examples with a `bbs` section, and
tests that load them and the reference with avocado.

### 0.3: writing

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
- **Telnet behind a proxy** (PR #8): `telnet_proxy_protocol` reads the
  PROXY header (v1, v2) from `trusted_proxies`, so callers through
  nginx's stream module keep their own address.
- monode's node.reference.yaml has the new keys.

### 0.2: reading

PR #2: `node.yaml` (the `bbs` section), area groups with read levels, the
area list, the reader, last-read per caller, the mailbox, the new mail
scan (also at login), new callers starting at the newest messages; the
charset choice shown in each charset, and SyncTERM's CP866 font. Then
Ctrl-E at any prompt asks the charset again (PR #3); the sysop menu: the
user editor and disconnecting a node (PR #4); flags on area groups,
`flags` to see a group and `write_flags` to write in it (PR #5). monode's
node.reference.yaml has the keys, and avocado loads it.

### Prerequisites for 0.2, in other repos (2026-12-06)

- [ftnkit](https://github.com/uncleeugene/ftnkit) v0.1.0 with moread's
  `charset`, `compose` and `mailer`; moread 0.6.3 uses it, avocado too.
- The `bbs` section: node configuration 1.1 in motoss's spec (3.4),
  accepted by momail 0.8.3-alpha, motoss 0.4.2 and moread 0.6.4; monode
  builds them and its node.reference.yaml has the section.

### 0.1: the two terminals

PR #1.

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
