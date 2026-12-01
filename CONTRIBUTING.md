# Contributing to GoATTY

Thanks for wanting to make GoATTY better. Contributions are expected to keep the
tree building, formatted, vetted and tested at every commit. The golden rule:

> **A pull request must solve more than it breaks.** If you can't prove your
> change is a net improvement, it isn't ready yet.

Everyone taking part is expected to follow the
[Code of Conduct](CODE_OF_CONDUCT.md). By contributing, you agree that your
contributions are licensed under the [MIT License](LICENSE).

---

## The flow, start to finish

1. **Fork** the repository to your own account.
2. **Branch** from `main` with a descriptive name (see [naming](#branch-naming)).
3. Make your change. Keep it focused: one concern per PR.
4. **Add tests** that cover the bug or feature (see [tests](#every-fix-ships-with-a-test)).
5. **Run all the gates** (see [the checklist](#the-pre-pr-checklist)) until every
   one is green.
6. **Document** what you did: in the code (comments), in the commit body, and in
   the PR description.
7. Open the **PR against `main`** only once you're sure it introduces no
   regressions and genuinely fixes or adds something.

Everything lands through review. Don't push to `main` directly.

### Repository owners and maintainers

If you have write access to the repository (the owner, or a maintainer given
that permission), **don't fork**: work in a branch of the repository itself
and merge it yourself.

1. **Branch** from an up-to-date `main` with a [named branch](#branch-naming):
   ```sh
   git switch main && git pull
   git switch -c feat/pane-splitting
   ```
2. Commit in [conventional](#commit-format), buildable steps, with
   [tests](#every-fix-ships-with-a-test).
3. Run [the checklist](#the-pre-pr-checklist) until every gate is green.
4. **Merge** into `main` with a merge commit, so the branch stays visible in
   the history, then push and delete the branch:
   ```sh
   git switch main && git pull
   git merge --no-ff feat/pane-splitting
   git push
   git branch -d feat/pane-splitting
   ```

The rules are the same as for a pull request (one concern per branch, every
gate green, documented); only the fork and the review step are skipped. Never
commit straight to `main`.

---

## Branch naming

Use a `type/short-description` slug that matches the kind of work:

```
feat/pane-splitting            fix/ctrl-l-clear
refactor/model-split           docs/install-steps
test/key-handling              perf/render-diff
chore/deps-bump
```

---

## Commit format

Commits follow **Conventional Commits**:

```
type(scope): short imperative description

Optional body explaining the WHAT and especially the WHY. Wrap at ~72 cols.
Reference issues like: Closes #123.
```

- **type**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `chore`, `style`.
- **scope**: the area touched, such as `ui`, `keys`, `pane`, `pty`, `agent`,
  `layout`, `config`, `readme` (optional but encouraged).
- Keep the subject ≤ ~72 chars, in the imperative mood ("add", not "added").
- **Every commit must build on its own.** Split work into staged commits that
  each pass `go build ./...`, so `git bisect` always works.
- Do **not** add `Co-authored-by:` trailers for AI tools.

---

## Every fix ships with a test

This is non-negotiable. **For every problem you find, add a test that covers it**,
and where you can, tests for the neighbouring cases too, so the same class of
bug can't sneak back through a slightly different door.

- Every test lives in `unit_test/<package>/`, as an external
  `<package>_test` package that imports the code it tests. Don't put
  `*_test.go` files next to the code. If a test needs something the package
  doesn't export, export it: everything is under `internal/`, so nothing
  outside the module can import it.
- Bubble Tea models are plain values, so test them directly: feed a message to
  `Update`, then assert on the returned model, the returned `tea.Cmd`, and the
  content of `View()`.
- Prefer table-driven tests for key handling and layout edge cases (empty text,
  wide or multi-byte characters, tiny terminal sizes).

```sh
go test ./...                    # full suite
go test -run TestSimplePage ./...  # just your tests
```

### Behaviour tests cannot express

Anything that only exists in front of a real terminal (rendering, resizing,
mouse, the alternate screen) should be checked by hand, and shown in the PR with
a screenshot or an asciinema recording.

---

## The pre-PR checklist

Run all of these from a clean tree. Every one must pass before you open a PR.
`make check` runs them all, vetting both the Vulkan and the OpenGL build.

`make` builds with the `nox11` tag, so no X11 development files are needed.
For the plain `go` commands below on a machine without them, set the tag
once: `go env -w GOFLAGS=-tags=nox11`.

- [ ] **It builds, with no vet warnings.**
  ```sh
  go build ./...
  go vet ./...
  ```
- [ ] **It's formatted.** `gofmt` must report nothing:
  ```sh
  gofmt -l .
  ```
- [ ] **The suite is green, including under the race detector.**
  ```sh
  go test ./...
  go test -race ./...
  ```
- [ ] **Modules are tidy.** `go mod tidy` must leave `go.mod` and `go.sum`
  unchanged.
- [ ] **No crashes.** No panics, no goroutine leaks, no deadlocks: not on normal
  use and not on the silly edge cases (empty input, huge input, very small or
  very large terminals, fast resizing). If it panics, it's a bug.
- [ ] **It's documented.** See [documenting your work](#documenting-your-work).

If `go test` shows a *new* failure that you can't explain, stop and
investigate. Don't paper over it.

---

## Code style

- Follow standard Go style: `gofmt`, [Effective Go](https://go.dev/doc/effective_go)
  and the [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments).
- Use **Bubble Tea v2** (`charm.land/bubbletea/v2`), **Bubbles v2** and
  **Lip Gloss v2**. Code copied from v1 tutorials must be ported (for example,
  `View()` returns `tea.View`, built with `tea.NewView`).
- Keep the Elm architecture clean: state lives in the model, changes happen in
  `Update`, `View` is a pure render, and slow work runs in a `tea.Cmd`, never
  blocking inside `Update`.
- **No package-level mutable state.** New state belongs in a model (or a struct
  you pass through), not in global variables.
- Comment the *why*, the trick and the gotcha, not a restatement of the code.
  Every exported identifier gets a doc comment.

---

## Documenting your work

- **In the code:** comment the *why*. Doc comments on everything exported.
- **In the commit:** a body that explains the reasoning, the bug's root cause,
  and what the test proves.
- **In the PR:** describe the problem, the fix, how you verified it (which
  gates, which tests), and any trade-offs. Screenshots or asciinema recordings
  for interactive changes are gold.

---

## When it's ready

Open the PR against `main`. A good PR:

- builds and vets clean, and is `gofmt`-formatted;
- is green on `go test ./...` and `go test -race ./...`, and adds tests for the change;
- has tidy modules and no panics;
- is documented in code, commit and description;
- does **not** regress anything: it solves more than it touches.

Thanks for holding the line. 🐐
