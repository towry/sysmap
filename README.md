# sysmap

A map of a system that an agent can maintain in a small text file and a person can browse in one HTML page.

- **Outline first, zoom in on demand.** `sysmap outline` prints the tree; `sysmap show <id>` prints one node in full; `sysmap find <word>` searches ids, titles, descriptions and details. The page does the same: an outline on the left, one level of the map in the middle, details on the right. Double-click a node to go inside it.
- **Shared boundary or business node.** Every node is `core` (shared by many), `biz` (business-specific) or `ext` (outside the system). The page shows how many nodes depend on each shared node.
- **Data access is explicit.** In a format 2 map, a node that holds shared data declares `| store: <what it holds>` and each edge to it says `| access: read`, `write` or `readwrite`. An edge without `access:` is an ordinary dependency the tool never reads more into, and the arrows only carry transport. `sysmap impact` spreads a write to the store's actual readers and its async consumers, not to other write-only peers. Format 1 keeps the legacy inference, where an async `~>` edge into a shared node writes it.
- **One file per subsystem.** A node can `mount` another `.smap`; the mounted file's top-level nodes become its children under dotted ids (`ml.deploy_svc`). The child writes its outside dependencies as local `ext` stubs, and the parent joins them to real nodes with `bind`. Each file can still be checked alone, and every mounted file must use the same format as its parent map.
- **Impact of a planned change.** Mark a node `+` (new) or `~` (changed) in any format; a `-` (removed) node and planned edges `+ a -> b` / `- a -> b` are format 2. `sysmap impact` shows whether the change only reuses shared nodes or reaches into them, and who must change alongside a removal. To test a what-if without editing the file, `sysmap impact <id...> [file]` overlays `~` on the named nodes in memory, keeps existing marks and writes nothing. After the change ships, `sysmap accept` validates the gates and drops the marks.
- **Checked, not banned.** `sysmap check` warns when a business node sits directly inside a shared node, once per dependency cycle (confirmed with `| cycle: <reason>`), when a node reads multiple independently fed stores without `| scope:` and `| join:`, or when an edge bypasses a declared `| gateway: <id>` boundary. A reserved keyword on the wrong owner (`| access:` on a node, `| store:` or `| scope:` on an edge) and flow metadata after the first step are errors; a near miss in case or spacing draws a warning. Non-runtime duplicated rules across modules are tracked with `| mirror: <id> : <reason>`.
- **References that survive refactors.** `@ path:line` pins where to read the code; format 2 also accepts `@ path#Symbol`, matched as a literal whole word, and `check --refs` prints the lines each successful anchor was found on. `check --touched <files>` ties changed code files to plan marks, and `--touched <files> --coverage` checks coverage alone, so a post-accept CI gate can still run. `sysmap find` with no match prints a notice to stderr, exits 0 and writes nothing to stdout.
- **Flows and hedged claims are easy to inspect.** `sysmap show <flow>` prints a flow's steps with their source locations and the transport resolved from the matching edges. Mark uncertain claims with `| unverified: <reason>` or `| open: <question>` on nodes, and (in format 2) on edges and flows; `sysmap find --caveats` lists them and `outline` shows a trailing `?N` on each affected node.
- **Mermaid diagrams stay next to the map.** A node can refer to one or more diagram files with `@ docs/state.mmd` (or `.mermaid`); the page shows a preview in the detail rail and draws each on the canvas with pan and zoom. The file text is loaded at build and serve time, so `sysmap serve` reloads when the diagram changes. Links and images inside a diagram are not loaded. The renderer is embedded only when the map has a diagram.
- **Tasks are joined at view time.** Pass `--tasks <file>` to `serve`, `build`, `json`, `check`, `show` or `impact` to add a temporary Markdown checklist. Cards, tree rows and the detail rail get a done/total badge and progress bar, and the detail rail lists the node's own tasks. A container rolls up all descendant tasks. The `.smap` is never changed; create the tasks file for a change, tick it as work proceeds, and delete it after `sysmap accept`. Without the flag nothing is read or shown.
- **No code analysis.** The map is written by the agent from what it read; sysmap itself has no code parsers and makes no network calls. Diagram files are rendered locally by the embedded viewer.

<!-- sysmap-commands: begin -->
```
sysmap outline [file] [-d N] [--no-convergence] [--full] [id]   tree of the system (default depth 2), or of one node
sysmap show <id...|flow> [file] [--full]     zoom into node(s), or print a flow's steps
sysmap show --planned [file] [--full]        zoom into every planned (+, ~ or -) node in one shot
sysmap find <query> [file] [--full]          search ids, titles, descriptions, details and @ refs
sysmap find --caveats [file] [--full]        list node, edge and flow caveats
sysmap vocab [context|context.term] [file] [--find query] [--context id]
             [--part core|examples|aliases|refs|nodes] [--page N] [--json] [--full]
sysmap check [file] [--refs] [--strict] [--json] [--full]  validate rules and references
sysmap check [file] --touched files [--coverage]  check planned ownership or CI coverage
sysmap impact [id...] [file] [--json] [--full]  inspect planned changes or an in-memory what-if
sysmap accept [file]                validate and apply shipped node/edge plans
sysmap build [file] [-o out.html]   write one shareable HTML file
sysmap serve [file] [-addr host:port]  show in the browser and follow edits
sysmap json [file]                  the model as JSON
sysmap spec [section] [--full]      the file format, in sections; --full prints all
sysmap guide [--full]               the versioned agent workflow
sysmap version
```
<!-- sysmap-commands: end -->

Commands that print a map or report stop at 1000 characters with a notice; add `--full` to print all, or narrow the query (`outline <id>`, `show <id>`). A selected `sysmap spec <section>` prints whole, and `check --refs` starts with the `#Symbol` anchors it resolved. Map/check/impact JSON is complete. **Vocabulary text and JSON instead use an atomic 1000-Unicode-rune budget**, including envelopes and continuation hints: an oversized core or page exits 2 with empty stdout and a retry command on stderr. Retry the same selection with `--full`; it lifts capacity only, preserving the page and fields, never loading a whole library or expanding optional parts.

Add `--tasks <file>` to `serve`, `build`, `json`, `check`, `show` or `impact` to join a Markdown task checklist without editing the map. `check --tasks` warns for unknown task node ids and for `+`/`~` nodes with no task; a missing tasks file is an error. The file is view-time only: create it with the change, tick it as work proceeds, and delete it after `sysmap accept`. See [examples/shop.tasks.md](examples/shop.tasks.md):

```
sysmap serve examples/shop.smap --tasks examples/shop.tasks.md
sysmap check examples/shop.smap --tasks examples/shop.tasks.md
```

To see the missing-task warning, check the planned map instead; it has a planned `refund` node without a task:

```
sysmap check examples/shop-plan.smap --tasks examples/shop.tasks.md
```

`file` defaults to `$SYSMAP_FILE`, `system.smap`, then `.sysmap/system.smap`. Node ids are local to their file and may not contain a dot; a mounted node is addressed as `<mount>.<id>`. Map lines start in column 0; indent a child by two spaces. In a format 2 map, detail and ref lines are indented exactly one level under the node, edge or flow they belong to. `sysmap check` prints the diagnostics (repeated messages collapse after three); other commands print errors and a one-line warning summary. `find` shows the matching description, detail or title under each hit. See [examples/shop.smap](examples/shop.smap), and run `sysmap spec mount` for `mount` and `bind`.

Each map file declares its format with `# sysmap-format: 2` (or `3` to adopt vocabulary) and the release its maintainer last reviewed it with using `# sysmap-reviewed-with: v0.1.13`. A file without a declaration is read as legacy format 1, which infers reads and writes from the arrows instead of `| store:`/`| access:`. Undeclared and explicit format 1 files may mount each other; format 2 and format 3 each require the same format throughout the mounted tree. Format 3 inherits all format 2 behavior. The reviewed version records the stable release the map was actually checked against, not its creation version; run `sysmap check --refs`, compare the map with the code and review the relevant `sysmap spec <section>` output before updating it. Undeclared versions stay unknown; the viewer and `check` show each mounted file's status and any available upgrade guidance. Declarations do not guarantee accuracy. Older Sysmap releases ignore these comments and may not reject future formats.

Agents follow a workflow shipped with the binary: `sysmap guide --full` prints it, and `sysmap spec` carries the format it refers to.

## Domain communication / 领域沟通

Format 3 registers one JSON authority per business context with `vocab "sales.json"`; nodes link IDs with `| terms: sales.cancel_order`. Definitions are not copied into nodes. Context descriptions state the full applicable scope. Prose has one authoritative `context.language`; canonical names and aliases may be multilingual, so “撤单” and “Cancel order” can identify the same concept without duplicate translations or a `--lang` flag. See `sysmap spec vocab` for schema 1 and `sysmap spec version` for migration.

Agent quick use (fictional sales context):

```sh
sysmap version
sysmap vocab -h
sysmap vocab --find 撤单 --context sales
sysmap vocab sales.cancel_order
```

已知完整概念 ID 时直接读单条；只有说法时，先限定上下文搜索，再读选中的完整 ID。未知范围先用 `sysmap vocab` 看名称和完整范围说明，不逐个展开所有目录。候选不是定义；同名无法辨析就确认业务含义。完整核心足够回答即停止，保留排除边界（如“取消不代表退款完成”）；无命中不等于业务不存在，可换名称或范围再查。

Only read `--part examples`, `aliases`, `refs` or `nodes` when needed; default `core` includes the full definition, exclusions, distinctions, caveats and optional-part counts, not their bodies. Directories, search and optional parts use `--page N`, at most 10 complete records per stable page. `--full` preserves the same page even when that page cannot fit the default budget; it does not fetch all pages. Source edits may change page boundaries: search again. `--part` requires an exact term ID, `--context` requires `--find`, and `--page` is not used for core. No match exits 0; invalid arguments/IDs or budget overflow exit 2; load/validation errors exit 1. `find` also reports term candidates; `show <node>` provides linked IDs/names, and `--part nodes` locates reverse associations without reading every definition.

Put only a short entry in a project's existing Agent instructions, not the vocabulary definitions or a second workflow. For example (fictional paths):

```text
Domain communication: use /opt/tools/sysmap with maps/shop.smap.
Check that binary's version and vocab -h, then read its sysmap guide.
Look up domain concepts via vocab; keep definitions only in registered JSON.
```

Do not preload the whole JSON sidecar. With maintenance permission, rename a concept using its existing ID and retain old names as aliases; splitting concepts requires new IDs and repaired node/distinction references. Edit the authority, run `sysmap check --refs`, and reread affected terms. `accept` never rewrites vocabulary JSON. When adopting vocabulary, explicitly migrate the whole reachable tree to format 3; each child checked alone must register its own required sources. Unchanged format 1/2 maps need no migration, and their existing `| terms:` text stays free text.

**Prerelease intent, not a published release:** minimum intended format-3 CLI is `v0.3.0-ul.1` or a later compatible version; the stable target is `v0.3.0`. Check availability before installation. Use an isolated, explicitly invoked prerelease binary, not an overwritten stable installation, and verify its full version and `vocab -h`. `sysmap version` preserves the full prerelease tag; migration guidance remains unknown for nonstable binaries. `sysmap-reviewed-with` accepts stable versions only: do not write a prerelease tag or claim a stable review not performed. Release checks use `SYSMAP_RELEASE_TAG=v0.3.0` to validate the target's change entry; this does not rename a prerelease binary. Publishing requires separate approval and must not move `latest`.

## Install

From the public GitHub Release (Linux or macOS, `amd64` or `arm64`), into `~/.local/bin`:

```
curl -fsSL https://github.com/towry/sysmap-cli/releases/latest/download/install.sh | bash
```

Set `PREFIX` or `SYSMAP_BIN_DIR` to install elsewhere. The script checks the download against the release's `checksums.txt`.

Or build from source:

```
go install github.com/towry/sysmap@latest
```

## Develop

```
go test ./...
go run . serve examples/shop.smap --tasks examples/shop.tasks.md
```

The repository maps itself in [system.smap](system.smap); `go run . check --refs system.smap` verifies that its `@` refs still resolve. A test keeps the command block above in sync with `sysmap`'s own usage text.

The page lays out nodes with [dagre](https://github.com/dagrejs/dagre) and pans and zooms with [@panzoom/panzoom](https://github.com/timmywil/panzoom) (both MIT), vendored in `internal/smap/vendor/` and inlined into every built page. Mermaid diagrams render with [Pele](https://github.com/obsidianmd/pele) (MIT), also vendored there and inlined only when the map has at least one diagram; see the README there for how to update them.

In the page: drag the background to pan, pinch or hold Ctrl/Cmd and scroll to zoom, two-finger scroll pans, `+` `-` `0` zoom and reset, double-click a node to go inside it, `Esc` to go back. A node with a diagram shows a card in the right rail; click "在画布中查看" to open it and `Esc` to return to the architecture graph.

## Release

The public repository [`towry/sysmap-cli`](https://github.com/towry/sysmap-cli) builds the latest `main` from this repository and publishes the archives, `checksums.txt`, and `install.sh`. This repository's CI (`.github/workflows/ci.yml`) runs on pushes to `main` and pull requests.
