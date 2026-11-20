# Learning Bubble Tea, Bubbles & Lip Gloss

A starter kit for building GoaTTY with Charm's Go TUI stack. Collected 2026-11-18.

## ⚠️ Read this first: v1 vs v2

Bubble Tea, Bubbles and Lip Gloss **v2** came out in **February 2026**, with new import paths:

| Library    | v1 (old tutorials)                   | v2 (use this)             |
| ---------- | ------------------------------------ | ------------------------- |
| Bubble Tea | `github.com/charmbracelet/bubbletea` | `charm.land/bubbletea/v2` |
| Bubbles    | `github.com/charmbracelet/bubbles`   | `charm.land/bubbles/v2`   |
| Lip Gloss  | `github.com/charmbracelet/lipgloss`  | `charm.land/lipgloss/v2`  |

Most videos and older articles use **v1**. The concepts are the same, but copied code often won't compile on v2. Start GoaTTY on v2:

```sh
go get charm.land/bubbletea/v2 charm.land/bubbles/v2 charm.land/lipgloss/v2
```

## The three libraries

- **Bubble Tea** is the framework: the event loop, input, rendering and async commands.
- **Bubbles** has ready-made components: `textarea`, `textinput`, `viewport` (scrolling chat history), `spinner`, `list`, `help` and `key`.
- **Lip Gloss** does CSS-like styling: colors, borders, padding, and joining blocks horizontally or vertically for layouts.

---

## 1. Core concept: the Elm Architecture (about 20 min)

Bubble Tea follows the **Elm Architecture**:

- **Model**: your app's state
- **Update**: handles a message (key press, window resize, API reply) and returns a new model, plus an optional command
- **View**: renders the model as a string

Once this clicks, everything else is easy.

- [The Elm Architecture (Elm guide)](https://guide.elm-lang.org/architecture/): the original explanation of the pattern.
- [Intro to Bubble Tea in Go, by Andy Haskell (DEV)](https://dev.to/andyhaskell/intro-to-bubble-tea-in-go-21lg): a gentle walkthrough with React/Vue comparisons.

## 2. Videos

- [GopherCon 2023: "Building Terminal UI Apps with Bubble Tea", Andy Haskell](https://classcentral.com/course/youtube-gophercon-2023-andy-haskell-terminal-ui-apps-from-the-ground-up-with-bubble-tea-289485): the best single talk; it builds an app from scratch. *(v1)*
- [Charm's official YouTube tutorials (charm.sh/yt)](https://charm.sh/yt): short videos on Bubble Tea and Bubbles. Many are out of date, so use them for concepts, not code.

## 3. Official docs & tutorials (most reliable)

- [Bubble Tea on GitHub](https://github.com/charmbracelet/bubbletea)
  - The README tutorial (a shopping list) is now written for **v2**.
  - `tutorials/basics`, then `tutorials/commands`. Commands are how you run async work, such as calling a model API.
  - `examples/`: dozens of small runnable apps (spinner, text input, chat, viewport, tabs). **`chat` and `textarea` are the most relevant to an agent UI.**
- [Bubbles on GitHub](https://github.com/charmbracelet/bubbles): the component library.
- [Lip Gloss on GitHub](https://github.com/charmbracelet/lipgloss): the styling and layout library.
- [Charm v2 announcement blog](https://charm.land/blog/v2/): what's new in v2, including the new "Cursed Renderer".
- [v2 upgrade guide](https://www.mintlify.com/charmbracelet/bubbletea/migration/v2-upgrade-guide): use it to translate v1 tutorials to v2.
- [Bubble Tea v2.0.0 release notes](https://newreleases.io/project/github/charmbracelet/bubbletea/release/v2.0.0)

## 4. Articles

- [How to Build Command Line Tools with Bubbletea in Go (OneUptime, 2026)](https://oneuptime.com/blog/post/2026-01-30-how-to-build-command-line-tools-with-bubbletea-in-go/view): uses **v2** imports, builds a counter, and adds Lip Gloss styling.
- [Intro to Bubble Tea (csgeek, Substack)](https://csgeek0x7bc.substack.com/p/intro-to-bubbletea): a beginner's honest notes, including where the docs are thin.

## 5. Real apps to study

*(Not link-checked, but well-known projects in the Charm ecosystem.)*

- **Crush** (`github.com/charmbracelet/crush`): Charm's own AI coding agent, built on Bubble Tea. It's essentially what GoaTTY is, so study its chat view, streaming and input handling.
- **gh-dash** (`github.com/dlvhdr/gh-dash`) and **Glow** (`github.com/charmbracelet/glow`): good examples of layout, lists and keybindings.

---

## Suggested learning path (about a weekend)

1. Read the Elm guide's architecture page, then the Andy Haskell DEV article.
2. Follow the Bubble Tea README tutorial on **v2**.
3. Run `examples/chat` and `examples/textarea` from the Bubble Tea repo and change them.
4. Watch the GopherCon 2023 talk (and translate v1 to v2 as you go).
5. Read `tutorials/commands`; this is how GoaTTY will stream model replies.
6. Look at how Crush is structured when you start the agent part.

## Next step for GoaTTY

Scaffold on v2: panes that each run an agent in a pseudo-terminal, a Lip Gloss layout with a status bar, and per-agent state tracking (`idle`/`working`/`blocked`).
