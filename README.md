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
sysmap outline [file] [-d N] [--no-convergence] [id]   tree of the system (default depth 2), or of one node
sysmap show <id...|flow> [file]     zoom into node(s), or print a flow's steps
sysmap show --planned [file]        zoom into every planned (+, ~ or -) node in one shot
sysmap find <query> [file]          search ids, titles, descriptions, details and @ refs
sysmap find --caveats [file]        list node, edge and flow caveats
sysmap check [file] [--refs] [--strict] [--json]  validate rules and references
sysmap check [file] --touched files [--coverage]  check planned ownership or CI coverage
sysmap impact [id...] [file] [--json]  inspect planned changes or an in-memory what-if
sysmap accept [file]                validate and apply shipped node/edge plans
sysmap build [file] [-o out.html]   write one shareable HTML file
sysmap serve [file] [-addr host:port]  show in the browser and follow edits
sysmap json [file]                  the model as JSON
sysmap spec                         the file format, for writing a map
sysmap guide                        the versioned agent workflow
sysmap version
```
<!-- sysmap-commands: end -->

Add `--tasks <file>` to `serve`, `build`, `json`, `check`, `show` or `impact` to join a Markdown task checklist without editing the map. `check --tasks` warns for unknown task node ids and for `+`/`~` nodes with no task; a missing tasks file is an error. The file is view-time only: create it with the change, tick it as work proceeds, and delete it after `sysmap accept`. See [examples/shop.tasks.md](examples/shop.tasks.md):

```
sysmap serve examples/shop.smap --tasks examples/shop.tasks.md
sysmap check examples/shop.smap --tasks examples/shop.tasks.md
```

To see the missing-task warning, check the planned map instead; it has a planned `refund` node without a task:

```
sysmap check examples/shop-plan.smap --tasks examples/shop.tasks.md
```

`file` defaults to `$SYSMAP_FILE`, `system.smap`, then `.sysmap/system.smap`. Node ids are local to their file and may not contain a dot; a mounted node is addressed as `<mount>.<id>`. Map lines start in column 0; indent a child by two spaces. In a format 2 map, detail and ref lines are indented exactly one level under the node, edge or flow they belong to. `sysmap check` prints the diagnostics (repeated messages collapse after three); other commands print errors and a one-line warning summary. `find` shows the matching description, detail or title under each hit. See [examples/shop.smap](examples/shop.smap), and run `sysmap spec` for `mount` and `bind`.

Each map file declares its format with `# sysmap-format: 2` and the release its maintainer last reviewed it with using `# sysmap-reviewed-with: v0.1.13`. A file without a declaration is read as legacy format 1, which infers reads and writes from the arrows instead of `| store:`/`| access:`, and every mounted file must match its parent's format. The reviewed version records the release the map was actually checked against, not its creation version; run `sysmap check --refs`, compare the map with the code and review `sysmap spec` before updating it. Undeclared versions stay unknown; the viewer and `check` show each mounted file's status and any available upgrade guidance. Declarations do not guarantee accuracy. Older Sysmap releases ignore these comments and may not reject future formats.

Agents follow a workflow shipped with the binary: `sysmap guide` prints it, and `sysmap spec` carries the format it refers to. The external `using-sysmap` skill should be reduced to point at `sysmap guide`; that is a follow-up in the skill's own repository, outside this repo.

## Install

From the private GitHub Release (Linux or macOS, `amd64` or `arm64`), into `~/.local/bin`. Install the GitHub CLI (`gh`) first, then enter a fine-grained PAT with `Contents: read` access when prompted:

```
read -r -s GH_DOWNLOAD_PAT; export GH_DOWNLOAD_PAT
GH_TOKEN="$GH_DOWNLOAD_PAT" gh api -H 'Accept: application/vnd.github.raw+json' 'repos/towry/sysmap/contents/install.sh?ref=main' | bash
```

`GH_DOWNLOAD_PAT` must be a token that can read this private repository. Set `PREFIX` or `SYSMAP_BIN_DIR` to install elsewhere and `SYSMAP_VERSION=v0.1.0` to pin a version. The script checks the download against the release's `checksums.txt`.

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

1. Merge the commit you want onto `main`.
2. Tag it and push the tag:

```
git tag v0.1.0
git push origin v0.1.0
```

GitHub Actions (`.github/workflows/release.yml`) then builds `sysmap` for Linux and macOS (`amd64` and `arm64`) with GoReleaser and publishes a GitHub Release with the archives and `checksums.txt`, which `install.sh` downloads. Pushes to `main` and pull requests run `.github/workflows/ci.yml` (vet, test and build on Linux and macOS).
