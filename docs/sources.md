# Sources

A source finds sessions and reports their state. cockpit collects from every enabled source every two
seconds (`-interval`), in parallel, with a four-second timeout per source, and merges the results.

There are two kinds:

- **Built-in sources** (`internal/source`) know a coding agent's own files: Claude Code, Codex, agy;
  and `tasks` lists cockpit's own to-do list.
- **External sources** are programs you install; cockpit runs them and reads their output. Use one for
  anything that is not a coding agent running on this machine.

## External sources

Any executable named `cockpit-source-<name>` in a `PATH` directory is a source called `<name>`. When two
directories hold the same name, the one earlier on `PATH` wins.

### Contract

cockpit runs the program with no arguments and no input, and reads its standard output:

- **Success:** print a JSON array of sessions and exit 0. An empty array means nothing to show.
- **Failure:** exit non-zero. The first line of standard error is shown in the dashboard's footer, so
  keep it short ("offline", "token expired").
- The program must finish within four seconds.

cockpit runs a source at most once every 15 seconds and shows the last good result in between. After a
failure it keeps showing that result for up to 10 minutes, so a backend that is briefly unreachable does
not make the cards blink in and out.

### Session fields

Every field is optional. The full list, with comments, is `model.Session` in
[`internal/model/model.go`](../internal/model/model.go). The ones that matter for items:

| field | default | meaning |
|-------|---------|---------|
| `id` | its position | stable identifier; cockpit prefixes it with `<name>:` |
| `agent` | `<name>` | label shown on the card |
| `name` | | who or what the item is about; the card's title |
| `state` | `inbox` | `inbox`; `todo` for a task on a to-do list; or an agent state (`waiting`, `asked`, `busy`, `idle`) for sessions running elsewhere |
| `detail` | | one or two words on why it is here: `question`, `review requested`, `alert high` |
| `title` | | the subject |
| `lastPrompt` | | the body; wrapped on the card |
| `since` | | RFC 3339 time the item arrived; used for ordering and age |
| `url` | | opened when the person presses `⏎` on the card |
| `quiet` | `false` | `true` keeps the menu bar app from notifying, for backends that already notify |
| `group` | | for `todo`: the section of the rail the task is listed under, such as `Work` or `Personal` |
| `due` | | for `todo`: RFC 3339 time the task is due; the rail says how soon, or how late |
| `actions` | | what the source can do to the item when asked: `done`, `reopen` (see [Actions](#actions)) |

Tasks (`state: "todo"`) are listed in the order the source prints them, in the rail on the right of the
grid, one section per `group` in the order the groups first appear, after the tasks of cockpit's own
list or before them, by source name. They never count as needing you and never notify. `⏎` opens their
`url`; they are read-only unless the source declares actions. The selected task opens in the rail to
show its whole name and detail.

### Actions

A source that can change its items lists what it can do in `actions`. cockpit then runs the program
with arguments, the item's `id` as the source printed it (without the `<name>:` prefix):

| key | runs | when |
|-----|------|------|
| space | `<program> done --check <id>` | first, to ask whether the item may be closed |
| `y`·`⏎` | `<program> done <id>` | after the person confirms |
| `u` | `<program> reopen <id>` | undoes the last `done`, when `reopen` is declared |

The rules are the source's, not cockpit's. `done --check` changes nothing: it exits 0 with the
question to confirm on the first line of standard output (`complete BILL-12 in Jira? 2h logged`), or
exits non-zero with the reason on the first line of standard error (`BILL-12: 3 of 5 checks open`),
which the footer shows and nothing more happens. `done` and `reopen` print one line saying what they
did, or fail the same way. Each call may take up to 30 seconds; the dashboard keeps working meanwhile.
After a change cockpit runs the source again at once, so the program should not answer the next
listing from a cache that still holds the closed item.

A program written before actions existed ignores its arguments and prints its list, which is why
cockpit only runs actions a source declares.

### Example

A source that shows open pull requests waiting for your review, using the GitHub CLI:

```sh
#!/bin/sh
# ~/.local/bin/cockpit-source-reviews
gh search prs --review-requested=@me --state=open \
  --json number,title,repository,url,updatedAt --limit 20 |
jq '[.[] | {
  id: "\(.repository.nameWithOwner)#\(.number)",
  name: .repository.name,
  detail: "review requested",
  title: .title,
  since: .updatedAt,
  url: .url
}]'
```

```sh
chmod +x ~/.local/bin/cockpit-source-reviews
COCKPIT_SOURCES=reviews cockpit json   # check the output on its own
```

## Built-in sources

A built-in source implements `source.Source`:

```go
type Source interface {
	Name() string
	Collect(ctx context.Context, env *Env) ([]model.Session, error)
}
```

`env.Procs` is the process table, read once per pass and shared by all sources, so a source never runs
`ps` itself. To add one:

1. Write `internal/source/<agent>.go`. Find live processes in `env.Procs`, read whatever state the
   agent writes, and return one `model.Session` per running session. Set `PID` and `TTY` so `⏎` can
   focus the tab, and `Log` (with a parser in `internal/chat`) if the agent keeps a readable transcript.
2. Register it in `Default()` in `internal/source/source.go`.
3. If the agent can resume a session by id, add it to `resumeSpec` in `internal/tui/app.go` and to
   `mux.Agents`, so `n` and `⏎` (continue here) work for it.
4. Add tests with a small fixture of the agent's files, and list what you depend on in
   [compatibility.md](compatibility.md).

Collect runs every two seconds: cache anything you parse by file size and modification time, as the
Claude and Codex sources do, and keep it to reads of local files.
