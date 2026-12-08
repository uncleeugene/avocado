# avocado

A bulletin board system for the FidoNet node suite (momail, motoss,
moread): callers reach it by telnet or in a web browser, on a terminal
drawn the old way, and read the node's echomail and netmail (writing
comes in 0.3).

The design is in [docs/design.md](docs/design.md), the plan in
[TODO.md](TODO.md).

## What it does

- Telnet with option negotiation (echo, window size, terminal type) and
  a cursor probe that guesses UTF-8 or a code page; callers pick UTF-8,
  CP437, CP866 or plain ASCII from samples shown in each, and Ctrl-E at
  any prompt asks again. SyncTERM gets its CP866 font when it picks
  CP866.
- A browser terminal: a canvas drawn from the IBM VGA fonts, the VGA
  palette, an optional modem speed and a CRT look. Dial types the modem's
  commands; with Sound, the modem's speaker plays the call (dial tone,
  touch-tones, a ring, the answer tone and the handshake of a 2400 bps or
  a V.34 modem), made in the page with the Web Audio API.
- English and Russian, chosen by each caller.
- The sysop's account, made on the first call with a setup code from the
  log; signing up with handles (or real names); logging in, with
  lock-outs after wrong passwords.
- Levels with minutes per day and per call, an idle timeout, nodes and a
  limit per address.
- Who is online, last callers, the user list, system info and the
  caller's settings.
- Message areas on motoss's message base, in groups with read levels;
  the reader (threads, marks, kludges for the sysop); last-read positions
  shared with moread by name.
- Writing in the areas: replies (R) and new messages (E) from the
  reader. ANSI callers get the full-screen editor: paragraphs re-wrap as
  you edit, Ins/overtype, Ctrl-Y deletes a line, Ctrl-Q opens a quote
  window to pick quoted lines, Ctrl-Z saves, Esc has a menu (save,
  abort, quote, help). Others, and those who choose it in the settings,
  get the line editor (`/S` saves, `/A` aborts, `/?` lists the rest).
  Both start from a GoldED-style template
  with the FidoNet quote; MSGID, REPLY, CHRS, TZUTC, tearline and origin.
  The groups' write levels and write flags, and motoss's read-only areas,
  say who may write. After a post avocado asks momail for a toss, or
  raises its poke flag; posts close together make one toss.
- Each caller's mailbox (M): their private messages, to and from them.
  Callers see only their own letters. The sysop sees their own too; A in
  the mailbox switches to every caller's private messages and back.
- FidoNet netmail is apart, under Netmail (E in the main menu), for
  callers at `netmail_level` (default: the sysop only): netmail to and
  from their name at the node's addresses. The sysop reads all of it.
- Private messages between callers: W in the mailbox writes to another
  caller by name, R in a letter from one answers it. They are kept in a
  local area of their own, `private_area` (default `BBS.PRIVATE`), which
  avocado creates when the base does not have it and never lists with the
  other areas. motoss never exports a local area, so they stay on the
  node; moread shows the area to the sysop. Private messages that earlier
  versions kept in the netmail area are moved there at startup. A caller
  who is online is told at their next menu. `private_level` (default:
  validated_level) says who may write them.
- The new mail scan, offered at login: the caller's letters, then the
  areas with new messages.
- File areas (F in the main menu): motoss's file echoes, taken from
  node.yaml, and folders of the sysop's own (`file_areas`), in groups
  with a level and flags to see them and another to download
  (`file_groups`). Area lists with file counts; file lists with sizes,
  dates and files.bbs descriptions (CP866 or UTF-8); the files new since
  the caller's last call, marked and in a list of their own; a search by
  name and description. In the browser terminal a download is an
  ordinary browser download, through a link made for the caller that
  works for an hour (and resumes). On telnet, ZModem: SyncTERM,
  NetRunner, Tera Term, qodem and lrzsz's `rz` start receiving by
  themselves; it resumes a file the terminal has part of. With `web_url`
  set, a telnet caller may take a link to open in a browser instead
  (and is offered one when their terminal has no ZModem). Downloads per
  day and megabytes per day by level.
- The sysop menu (`*` in the main menu, level 255 only): the users, those
  waiting for validation first, to validate, set level and flags, unlock,
  close, give a new password or delete; disconnecting a node. Every change
  goes to the log.
- Themes: ANSI screens, YAML menus and texts, over the built-in ones.

## Running it

```sh
go build -o avocado .
cp avocado.example.yaml avocado.yaml   # set name and sysop
./avocado
```

It finds its configuration with `-c`, then `$AVOCADO_CONFIG`,
`$FTN_CONFIG`, `avocado.yaml`, then the suite's `node.yaml` in
`~/.config/ftn/` and `/etc/ftn/`. In `node.yaml` its settings are the
`bbs` section, and it takes the node's name, sysop, location, addresses
and message base from the shared sections (motoss's node configuration
spec, version 1.1). By default telnet listens on port 2323 and the browser
terminal on http://localhost:8070.

Without `message_base` there are no message areas; everything else
works.

### Behind a proxy

avocado limits sessions per address, locks out addresses after wrong
passwords, and bans addresses, so it needs to see each caller's own
address, not the proxy's. Put the proxy's address in `trusted_proxies`.

The browser terminal reads `X-Forwarded-For`; give nginx the WebSocket
headers and a read timeout longer than `idle_minutes`:

```nginx
location / {
    proxy_pass http://10.0.0.2:8070;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 1h;
}
```

and set `web_origins` to the public `https://` name. Telnet reads the
PROXY protocol (v1 and v2) with `telnet_proxy_protocol: true`:

```nginx
stream {
    server {
        listen 23;
        proxy_pass 10.0.0.2:2323;
        proxy_protocol on;
    }
}
```

Plain port forwarding with SNAT/MASQUERADE hides the callers: they all
seem to come from the proxy, and share one `per_address` limit and one
lock-out.

On the first start avocado writes a setup code in its log. Call in, log
in with the sysop's name from the configuration, and give the code to
make the sysop's account.

`kill -HUP` reloads the theme.

## Themes

`theme:` names a folder laid over the built-in theme
([theme/default](theme/default)): anything there replaces the built-in
file of the same name.

- `screens/NAME.ANS` (or `.ASC`), optionally in `screens/ru/` for one
  language. CP437 unless SAUCE or `theme.yaml` says otherwise; UTF-8
  files work too.
- `menus/NAME.yaml`: items with keys, texts, actions, levels and flags.
- `lang/LANG.yaml`: the texts.

Texts and screens take pipe colours `|00`-`|23` and macros such as
`@USER@`, `@TIMELEFT@`, `@USER:20@` (padded), `@T:key@` (a text),
`@PAUSE@` and `@CLS@`.

## Credits

The browser terminal's fonts are made from the PxPlus IBM VGA fonts of
[The Ultimate Oldschool PC Font Pack](https://int10h.org/oldschool-pc-fonts/)
by VileR, licensed under
[CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/); see
[web/static/fonts/LICENSE.txt](web/static/fonts/LICENSE.txt).
`tools/mkfont` turns the TTF files into the glyph tables.
