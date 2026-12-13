---
name: demo
description: Make docs/demo.gif, the README's demo of rex-workspaces, again, or change what it shows. The GIF is drawn from shots of real tabs in the Rex app, with the sidebar, the pickers and the captions drawn over them in HTML. Use when asked to retake, update or redo the demo GIF, to change its scenario, captions or pane layout, or when the plugin's pickers or Rex's look have changed so that the GIF no longer matches them.
---

# demo

`docs/demo.gif` shows ⌘N opening a repository as a session and ⌃⌘N starting two worktrees, each in a tab of its own. It is made in `docs/demo/`:

| File | What it does |
|---|---|
| `make.sh` | Runs the rest from start to end and removes what it made, even when a step fails |
| `setup.sh` | Makes the made-up repositories, `acme/api` and `acme/storefront` |
| `shoot.sh` | Opens each tab in the Rex app, shoots its panes at 2x into `shots/`, and closes it |
| `layout.sh` | The panes of a worktree's tab in the shots (see below) |
| `statusline.sh` | The status line of the demo's Claude Code: repository, branch, model |
| `scene.html` | The scenario: draws the moment `?t=SECONDS` in, the sidebar and pickers over the shots |
| `record.sh` | Draws every frame of `scene.html` with headless Chrome and makes the GIF with ffmpeg |
| `assets/` | Icons cut from shots of the Rex app, for the sidebar and the pickers |

Everything the GIF shows is made up: the `acme` repositories and names. Keep it so; nothing from real work goes in.

## Before you start

`make.sh` drives the Rex app on the Mac it runs on, so check these first. A missing one stops it partway.

- The Mac has the Rex app open, attached to this Rex server (`rex client ls` lists an app whose transport is `unix`), and the user can keep its window on screen for about a minute: macOS cannot shoot a hidden window. Tell the user before running it, since the window leaves full screen, changes size and shows other tabs while it runs. It is put back at the end.
- The app that runs Claude Code here may control the Mac through System Events (Privacy & Security > Accessibility); `shoot.sh` resizes the Rex window with it.
- `claude` is installed and signed in, since the shots show Claude Code starting.
- What `layout.sh` starts in the panes is installed (as it is now, `herdr-reviewr`; without it, that pane is a shell).
- Google Chrome is in `/Applications`, and `magick` and `ffmpeg` are on PATH or Nix can lend them (`make.sh` borrows them with `nix shell`).
- None of these exist, since `make.sh` makes them and removes them afterwards, and stops rather than touch them: `$ROOT/acme` (`~/src/github.com/acme`), `$WORKTREES/acme/storefront` (`~/.rex/worktrees/acme/storefront`), and a Rex session named `rex-workspaces-demo`.

## Make it

```sh
docs/demo/make.sh                # writes docs/demo.gif
docs/demo/make.sh /tmp/demo.gif  # or somewhere else, to compare first
```

It takes about four minutes: one to shoot, three to draw the frames. Run it in the background and wait for it to end.

Environment variables, all optional:

- `ROOT`: where the repositories are shown to be (default `~/src/github.com`). The pane headers show paths under it, so use the root the user's repositories really have.
- `WORKTREES`: where the plugin puts worktrees (default `~/.rex/worktrees`).
- `CLIENT`: the Rex app to shoot in, by its label in `rex client ls` (default: the app on this Mac).
- `LAYOUT`: another file in place of `layout.sh`.
- `DISMISS`: a text to click in Claude Code before the shot, for a band that a plugin of the user's own draws there (one that lists past sessions, for example). Look at the shots first; set it only when such a band shows.

## Check it

Look at the shots and at frames of the GIF before saying it is done:

```sh
ls docs/demo/shots/
ffmpeg -v error -y -i docs/demo.gif -vf "select=eq(n\,100)" -frames:v 1 /tmp/frame.png
```

- Each shot shows the tab as it is just made: Claude Code's prompt empty, no diff, the shell on the worktree's branch. No notice, dialog or band of the user's own setup in it, and nothing from the user's real work.
- No seam where the shot meets the sidebar: the ground around the panes has the sidebar's color.
- The pickers and the captions do not cover what the scene is about.

## Change what it shows

- The scenario, the captions and the timing are in `stateAt`, `captionAt` and `T` in `scene.html`. Open `scene.html?t=SECONDS` in Chrome with `--allow-file-access-from-files` to look at one moment, and run `record.sh` alone when no shot changed.
- The worktrees' names are `FIRST` and `SECOND` in `scene.html`. `make.sh` reads them, so changing them needs a new run of `make.sh`.
- The panes of a worktree's tab are in `layout.sh`. They mirror one person's layout (babarot/dotfiles): Claude Code and reviewr over a shell. A tab laid out as someone really works shows the plugin better than a bare one, which is why the demo has one at all; change the file to show another, and say why in its comment.
- What the picker rows say (their titles, details and glyphs) is copied from `lua/rex-workspaces/picker.lua`. When that changes, change `stateAt` to match.

## When Rex's look changes

The sidebar and the pickers are drawn in HTML, at sizes measured on shots of the Rex app, with icons cut from them. When Rex draws them differently, measure again:

1. Shoot the Rex app in full screen at the demo's size or close to it (`screencapture -x -o -l<window number>`; `shoot.sh` shows how to find the number).
2. Draw the same state in `scene.html` (add a state like the story's, with the same sessions and tabs), shoot it with headless Chrome at `--force-device-scale-factor=2`, and put the two side by side, cropped to the same part.
3. Change sizes and colors in the CSS until they line up, and cut icons that differ from the shot into `assets/`: tab icons with their corners made clear, glyphs as white masks.
4. Remove the state that drew the user's own window before committing: it names their sessions.

## Publish

Commit the GIF with what changed in `docs/demo/`. The repository is public: push only when the user asks.
