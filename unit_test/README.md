# unit_test

Tests that use only a package's exported API live here, one folder per
package they test:

| Folder        | Tests                                                                  |
| ------------- | ---------------------------------------------------------------------- |
| `packaging/`  | the install scripts behind `make install`, against fake tools          |
| `server/`     | a real server on a temporary socket: windows, sessions, helpers, orchestration, transcripts, resume |
| `shellinteg/` | zsh and bash really printing GoaTTY's OSC 133 marks                    |
| `window/`     | the desktop entry and icon matching the windows' app id                |

Tests that need a package's unexported internals stay next to the code
they test (`internal/<package>/*_test.go`), as Go requires.

```sh
make check                       # everything, as before a pull request
go test -tags nox11 ./unit_test/...  # just these
```
