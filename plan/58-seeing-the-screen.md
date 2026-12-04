## 58. Seeing the screen

**Requirement 1, Boris, 2026-10-27, verbatim:** *"The tool shall be able
to snapshot anything and everything on the system even if it's not in the
foreground and it should be maximally flexible so that it allows AI
agents optimal control."*

It was said after the finding below: an agent on Boris's GNOME Wayland
desktop has no safe way to see a window, and was verifying surfaces
with `xwininfo` and `xprop` or by asking him.

### What the requirement fixes

- **Scope is everything.** Any window, any output, any region, any
  workspace, including windows that are minimised, covered or on another
  workspace. Not only rig's own surfaces.
- **Flexible, for agent control.** The caller chooses the target
  (window by id, title, class or owning program; output; region), the
  format and scale, and whether the pointer is drawn. The answer is data
  (section 3: everything a surface renders, an agent can obtain as data),
  so it returns a file path plus the geometry and target it resolved.
- **Safe to call.** It must never leave a stray window on his screen
  (the 2026-10-01 `gnome-screenshot` failure) and must not hang.

### Supersedes

The standing rule *"never capture his screen"* (section 55, artefact
rules) and the memory that bans `gnome-screenshot`. Boris has now
required capture, so the ban on the capability is lifted. **The ban on
the failure mode stays:** no tool that falls back to X11 and leaves a
square behind.

### Not yet decided

- Section 38: search for a Go library before writing one.

### Ruled, Boris 2026-10-27

- **It is part of rig.** Infrastructural, not a program. `snapper` may
  one day be upgraded to use it; that is not now.
- **Anybody can call it.** No caller allow-list.
- **Every capture is logged** (caller seat, target, time, result), in
  the section 15 usage log.

### Mechanism chosen, and the spike that backs it (2026-10-27)

**A rig-owned GNOME Shell extension that exports a D-Bus capture
service.** Rejected: the portal Screenshot (full screen, prompts), the
portal ScreenCast (a picker, and the dialog only for the focused app) and
`org.gnome.Shell.Screenshot` (refuses non-GNOME callers on 50.1).

**Spike result**, GNOME Shell 50.1, run in an isolated headless Shell
(`tools/shellcapture-spike/`), three overlapping GTK windows of known
colour. `window actor.paint_to_content(null)` then
`Shell.Screenshot.composite_to_stream` (asynchronous: close the stream
only after the promise resolves) produced PNGs whose centre pixel matched
the window colour for:

| Window state | Captured correctly |
|---|---|
| unfocused | yes |
| covered by two other windows | yes |
| on another workspace | yes |
| minimized | yes |

- The PNG is the actor's whole paint, shadow included (428x329 for a
  400x300 frame); the corner is transparent. The frame rect is known, so
  a crop is possible.
- **Not yet tested:** the live session (the extension must be installed
  and the Shell restarted by a log-out, since Wayland cannot reload it);
  fractional scaling and multiple monitors; a window in a fullscreen app;
  Xwayland windows; the cursor; video or screencast.
- The extension is tied to the Shell major version (`shell-version`).
- Section 38 search: no Go library does this, since the work is inside
  the compositor. Reused: `godbus/dbus` on the daemon side.

## As built (2026-10-27)

**Verbs** (both bridged to MCP as `capture_list`, `capture_shot`):

| Verb | Class | Does |
|---|---|---|
| `capture.list` | read-only | windows (id, title, app, pid, workspace, state) and monitors |
| `capture.shot` | lease writer | one picture of a window, output, the screen or an area |

- **Anybody may call, every call is logged** (ruling 0269): the log
  carries the caller, the target ids and the outcome, never a window title.
- **Pictures** live in `$XDG_RUNTIME_DIR/rig/capture/<estate>`: a private
  tmpfs directory (0700, owned by the user, not a link), files 0600,
  pruned by count, bytes and age. A shot returns the path, the size, a
  SHA-256 and optionally the bytes inline.
- **Windows are cropped to their frame** (no shadow) unless `keep_shadow`.
  A match naming several windows is refused with the candidates, unless
  `first`.
- **Backend output is never trusted**: opened with `O_NOFOLLOW`, size and
  pixel limits checked, then fully decoded; a truncated PNG is refused.
- **Settings** (`capture.*`): `timeout_ms`, `concurrent`, `max_pixels`,
  `max_file_mb`, `keep_files`, `keep_mb`, `keep_hours`, `inline_kb`.
- **CLI**: `rig capture list [MATCH]` and `rig capture shot` (`--window`,
  `--title`, `--app`, `--first`, `--output`, `--screen`, `--area`,
  `--crop`, `--format`, `--quality`, `--max-dim`, `--keep-shadow`,
  `--cursor`); stdout is the picture path.
- **Extension**: `shellext/rigcapture@rig`, D-Bus API 1 on
  `org.rig.Capture`; `shellext/install.sh` installs it. Without it the
  verbs answer UNAVAILABLE with the fix. A log-out and log-in is needed
  once.
- **Real-Shell check**: `tools/shellcapture-e2e/run.sh` runs the service
  against the real extension in a private headless Shell (3 windows
  exact-cropped to 400x300 with correct pixels, screen, area, refusals).
  Passed 2026-10-27; it never touches the live session.

**Verified on the live Shell 50.1 (2026-10-27, two monitors, scale 1):**
window (also unfocused, also Xwayland and shaped), output, area and
screen shots are correct. Found and fixed the same day:

- **`--screen` pixels outside every monitor** (the box around a layout
  that is not a rectangle) held stage chrome; rig now clears them to
  transparent from the monitor rectangles.
- **`--cursor` said nothing when the Shell had no pointer sprite**; the
  response now carries `cursor`: `drawn` or `hidden` (empty when not
  asked, or when an older extension does not say) and the CLI warns.
  The pointer is drawn when it exists (real-Shell test, virtual pointer).
- **A window the compositor paints as nothing is refused** (`NOT_FOUND`)
  instead of filed as a blank picture. This is what a minimised Xwayland
  window gives. Minimised native Wayland windows capture correctly.
- **Still untested:** fractional scale, a fullscreen window, the
  pointer on the live Shell with a real mouse.

## Bringing a window forward (Boris 2026-12-04)

**Requirement.** A program that opens a file for Boris must leave it in
front of him. Found live: dossier's Open handed an HTML file to the
desktop, Chrome put it in a tab of a *minimized* window, and nothing
showed. Boris chose a rig capability over a per-program workaround
("a" over "open browser kinds with --new-window"), so every program that
opens something can use it.

**As built.** `capture.activate` (CLI `rig capture activate ID`, MCP
`capture_activate`): the extension's `ActivateWindow(id)` unminimizes
the window, switches to its workspace if it is elsewhere, focuses it and
hides the overview. It lives with capture because the extension, the
window ids and the log are the same; it moves no pointer and types
nothing, so it is not a hand action and asks no consent. Anybody may
call it, and every call is logged (`op=activate`, the id, never the
title). The extension API stays 1: like `SetDebugBrowserPID`, an older
running extension answers UnknownMethod, which rig reports as
unavailable with the fix (reinstall, then log out and in once).
