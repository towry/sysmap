package smap

import (
	"fmt"
	"strings"
)

// Spec is what `sysmap spec --full` prints; SpecIndex and SpecSectionBody serve
// the sectioned form, so an agent never has to guess the format.
const Spec = `sysmap file format (*.smap): plain text, 2-space indent, # starts a comment.

# sysmap-format: 2
system "Shop" : one line on what the system is

core platform "Platform" : shared by many business nodes; change with care
  core order_store "Order store"
    | store: authoritative order rows; written by checkout, read by invoice
  core ledger "Ledger" : the only door for money movement
    | extra lines of detail, shown when you zoom in
    @ internal/smap/model.go#DependentPaths   (where to read the code)
    @ docs/state.mmd                          (a Mermaid diagram; .mmd or .mermaid)
biz checkout "Checkout" : turns a cart into an order
biz invoice "Invoice" : only it may mark an order invoiced
ext stripe "Stripe" : outside the system
- biz old_batch "Old batch" : planned removal

checkout -> order_store : save order
  | access: write
invoice -> order_store : read model
  | access: read
checkout -> ledger : post entry      (-> call, ~> async; arrows carry transport only)
  Edge labels name the data or fact the edge carries; a node that processes data
  states its processing rule in its description. Convergence in outline shows
  which facts have several sources or several writers; labels left blank stay
  visible as a bare arrow.

flow checkout "Checkout" : optional note
  | open: which queue carries the order event
  checkout -> order_store : submit order    (steps follow the edges above)

version declarations
  Declare at most once, before map content:
    # sysmap-format: 3              the format this file is written in; 1, 2 or 3
    # sysmap-reviewed-with: v0.1.13 the stable release a maintainer last reviewed
                                    the map with, not its creation version
  A file without a declaration is read as legacy format 1 with the older, loose
  metadata attachment. Undeclared and explicit format 1 files are compatible;
  format 2 and format 3 each require the same format throughout the mounted tree.
  A mount that mixes these classes fails to load. Format 1 keeps the legacy
  data-flow inference described under "stores and data access". Run
  'sysmap check --refs', compare the map with the code and review this spec before
  recording a reviewed-with version; declarations do not prove the map matches the
  code. Old releases ignore these comments and cannot be relied on to reject
  unsupported future formats.
  Format 3 inherits all format 2 rules below and adds vocabulary declarations and
  node terms. Format 1/2 remain supported without migration; their '| terms:'
  lines remain free text. To adopt vocabulary, explicitly migrate the entire
  reachable map tree to 3 and register needed sources in each independently
  checked child. Minimum intended CLI: v0.3.0-ul.1 or a later compatible version;
  stable target v0.3.0. These are version targets, not evidence of a published
  release. Check the isolated binary's version and vocab -h before use. Keep
  prerelease tags out of sysmap-reviewed-with: it accepts stable releases only.

vocabulary (format 3)
  At column 0 after version headers (and system, if present), before the first flow:
    vocab "sales.json"
  On a node, indented exactly one level below it:
    | terms: sales.cancel_order
  A vocabulary path is double-quoted, without escapes or newlines, relative to the
  declaring map first, then its repository root. Absolute paths, URLs, root escapes
  and escaping symlinks fail. Only registered files load; canonical paths deduplicate.
  Separate multiple IDs with commas (| terms: sales.cancel_order, sales.refund),
  or repeat terms: lines; spaces alone do not separate IDs. Repeated lines merge
  unique IDs; terms cannot belong to an edge or flow.
  Mount prefixes change node IDs, never context.term IDs. Reverse nodes are derived.

  Each JSON source has schema: 1, context and terms (an array, possibly empty).
  Fictional minimal source for sales.json:
    {"schema":1,"context":{"id":"sales","language":"zh-CN",
      "names":{"zh-CN":"销售","en":"Sales"},"description":"订单履约，不含退款。"},
     "terms":[{"id":"cancel_order","names":{"zh-CN":"取消订单","en":"Cancel order"},
       "aliases":{"zh-CN":["撤单"]},"definition":"停止尚未履约的订单继续履约。",
       "exclusions":["取消不代表退款完成。"]}]}
  Context requires id, language, names and a complete description of its scope.
  Each term requires id, names and definition; optional fields are aliases
  (language to string arrays), exclusions, examples, refs and caveats (string arrays),
  and distinctions (objects with term: complete ID and note: required explanation).
  IDs use ASCII letters/digits/_/- without dots; full IDs have exactly one dot.
  Context IDs are unique across sources; term IDs are unique within their context.
  names must include the authoritative language; language keys compare without case.
  Prose (including scope, rules and examples) has one authoritative context.language;
  canonical names and aliases may be multilingual. There is no --lang or automatic
  translation. Equal names may identify different concepts: disambiguate by ID/scope.
  Unknown/duplicate keys, duplicate equivalent language keys, bad types, null values,
  empty actual strings and trailing JSON fail with source file/line/field diagnostics.
  Missing optional fields mean empty collections. Definitions have no source length cap.
  caveats require nonempty open: or unverified: text. distinctions and node terms
  must resolve. refs use repository-root bare paths (default) or path#Symbol, checked by --refs;
  vocabulary refs never become touched-file code owners. A bad source fails the whole
  load; serve retains its complete last-good map and vocabulary, not a mixed snapshot.

  Read: sysmap vocab lists contexts with full descriptions; vocab sales lists terms;
  vocab sales.cancel_order reads one complete core. A bare word selects a context,
  not a guessed term. Search: vocab --find 撤单 --context sales, then read an exact ID.
  --find and an exact selector are mutually exclusive; --context requires --find.
  --part core|examples|aliases|refs|nodes requires an exact term ID (default core).
  --page N is positive and only valid for directories/search/noncore parts.
  Core contains full ID, context with complete description, canonical names, language,
  definition, exclusions, distinctions, caveats and examples_count/aliases_count/
  refs_count/node_count. Optional content is read only with its selected --part.
  --full only removes capacity: same fields, same page, never all optional parts
  or a whole-library export. Stop as soon as the selected core answers the question.

  Directories, matches and optional parts have stable pages of at most 10 records.
  Text and JSON stdout default to at most 1000 Unicode runes, including envelopes,
  escaping and continuation hints; records are never shortened or split. Pages are
  partitioned under the default budget even with --full; a single oversized record
  occupies its own page. Same source/query/part/encoding means the same page identity;
  text and JSON may differ, and edits require a fresh search. Oversized core/page:
  exit 2, empty stdout, stderr gives the exact same selection plus --full to retry.
  Page beyond the end is empty. Examples/refs use source order, aliases language-key
  order then source order, nodes final map order; directories/matches sort by IDs.
  Search is case-insensitive substring matching of IDs, names, aliases, context
  description, definition, exclusions and distinction notes, not examples or refs.
  A context-only match does not imply all its terms match. Candidates are not cores;
  ambiguous names return all candidates, never an implicit first choice.
  JSON envelope: schema=1, kind, items, page, next_page (number or null), total.
  kind is contexts/terms/matches/term/examples/aliases/refs/nodes; core is one term
  on page 1. Directories/search never include term definitions, even with --full.
  Context items: id/names/language/description/term_count/node_count; term directory:
  id/names; matches: type/id/names/matched_field (context adds description).
  Part items: text (examples), language/name (aliases), ref (refs), id/title (nodes).
  Valid reads, including no matches, exit 0; no match is not business absence.
  Load/check/reference errors exit 1; invalid arguments, missing exact IDs or budget
  overflow exit 2. Correct invalid input; fix invalid sources before retrying.
  find retains node results plus term candidates and points to vocab --find;
  show/impact show linked IDs/names, not copied definitions; find --caveats includes terms.

  Edit only the JSON authority with maintenance permission, not a second definition
  in nodes or project instructions. Rename with the same ID and retain old aliases;
  splitting a concept needs new IDs and repaired node/distinction references. Run
  check --refs and reread affected terms after edits. accept never rewrites JSON.

kinds
  core  shared boundary, used across business nodes
  biz   business-specific node
  ext   system outside the one being mapped

structure
  Top-level lines start in column 0; children are indented two spaces.
  Indent a node under another to contain it. Ids are unique inside the file
  (ASCII letters, digits, _ -; a dot is reserved for a node inside a mounted file).
  The title in quotes and the " : description" are optional; a title cannot contain a
  double quote. Draw edges between siblings or at the level that matters; an edge to a
  node also counts as using its parent. Keep each level to about 5-15 nodes; push detail
  down. Nodes and edges go before the first 'flow' line. Indented lines after 'flow'
  are steps, except format 2 detail/ref metadata before that flow's first step.

marks on nodes and edges
  + biz refund "Refund"    planned new node
  ~ core ledger "Ledger"   existing node the change will modify
  - biz old "Old"          removal; the node's subtree and its edges go on accept
  + refund -> ledger       planned new edge (format 2)
  - old -> ledger          planned edge removal (format 2)
  + and ~ work in every format; a - node and + or - edges need format 2.

metadata lines: | detail and @ refs
  A '|' detail or '@' ref line attaches to the owner above it. In format 2 the owner
  rule is exact: the metadata is indented exactly one level under its owner, and an
  edge's or a flow's metadata must follow the edge or flow line directly. In format 1
  and in undeclared files the older loose attachment applies: metadata joins the
  nearest preceding node at any indent. On a flow, metadata must precede the first
  step; steps carry no metadata of their own.

reserved detail keywords (lowercase, no space before ':')
  cycle: unverified: open: scope: join: gateway: mirror:   belong to a node
  store: (format 2) belongs to a node; access: (format 2) belongs to an edge
  Format 3 inherits these rules and reserves terms: on nodes for context.term IDs;
  in format 1/2 terms: remains ordinary detail text. See spec vocab.
  unverified:/open: may also sit under an edge or a flow in format 2
  A reserved keyword on the wrong owner is an error. Another case or a space before
  the colon turns the line into plain text; 'check' warns about the near miss.

stores and data access (format 2)
  A store is a node whose detail says 'store:' followed by non-empty text; the role
  does not inherit to children. Declare what an edge does to a store on that edge:
    | access: read | write | readwrite     (once per edge, lowercase)
  An edge into a store without 'access:' stays an ordinary dependency: the tool never
  infers reads or writes from it, so it neither feeds the store for joins and write
  chains nor spreads one writer's change to the store's readers. An 'access:' edge
  must target a declared store, judged after mounts and binds because a bind may
  change a stub's role. The arrows only carry transport.
  'sysmap impact' spreads a write to the store's actual readers (access: read or
  readwrite) and to the store's outgoing async consumers (store ~> consumer); other
  write-only peers of the same store are not affected. A node that reads two or more
  independently fed stores still needs 'scope:' on each store and 'join:' on itself;
  in format 2 a store is fed by access: write or readwrite edges.
  Format 1 keeps the legacy inference: an async edge into a core node writes it, a
  sync edge reads it, and a core node fed by an async edge acts as a store. Declare
  format 2 to turn the inference off and state data access explicitly.

multi-file maps: mount a whole subsystem
core ml "ML pipeline" : research to the daily run
  mount ../docs/architecture/ml.smap
  bind postgres = platform_pg
ext platform_pg "Postgres" : shared database

  mount <path>   the mounted file's top-level nodes become children of this node. The path
                 is relative to the file that mounts it; an absolute path, a URL, a cycle
                 and nesting deeper than 8 mounts are errors. A node mounts at most one file.
  bind <stub> = <target>
                 join an ext leaf stub inside the mounted file to a node here or in another
                 mounted file (signal.ingest). After composition the stub disappears, its
                 edges and flow steps point at the target, and show ml.<stub> still resolves.
  Ids inside a file are prefixed with the mounting node: ml.deploy_svc. While that file is
  written or checked alone they stay local. A file may draw edges to its own nodes and to
  the node it mounts, never to an id inside the mounted file: declare a local ext stub in
  the child and bind it here. 'sysmap find <word>' searches ids, titles, descriptions,
  detail lines and @ refs across the composed map. The mounted file must carry the same
  effective format as the mounting map: undeclared and explicit 1 are compatible;
  2 and 3 are separate classes. Node prefixes never alter vocabulary context.term IDs.

@ refs
  @ path             (default, all formats)
  @ path#Symbol      (format 2/3, multi-responsibility files)
  Bare '@ path' is the default: it states that this node owns the file without copying
  code details that rot. Add '#Symbol' only when one file carries several concepts
  (routers, config files, large multi-concept stores) and the node must point at one of
  them. '@ path:line' is discouraged: a formatter or an inserted line silently moves the
  target, so format 2/3 maps emit a warning for it and '--strict' fails.

  The path is relative to the repository root: the nearest ancestor of the map file that
  contains .git, else the map file's own directory. Absolute paths, URLs and paths outside
  the root are refused, and symlinks must resolve inside it. A legacy path:line must not
  pass the end of a regular file; it does not detect a line that now means something else.
  path#Symbol matches the literal text after # at whole-word boundaries (letters, digits
  and _; #Parse does not match ParseFast). Spaces and punctuation are preserved, and any
  run of whitespace between tokens matches, so formatter spacing and line wrapping do not
  break the anchor:
    @ inventory.ex#defp restock_item!
  A short declaration prefix can avoid matching calls. Keep the complete reference,
  including spaces. 'check --refs' reports every matching line, not just definitions.
  Inspect the code: neither line nor literal anchors certify its meaning or uniqueness.
  A + owner may name code files that do not exist yet; a - owner keeps path safety but
  its refs no longer need to exist. Diagram refs are not code refs: a missing diagram is
  an error as soon as it is referenced, also on planned nodes.

diagrams
  Each @ ref whose path ends in .mmd or .mermaid loads a Mermaid diagram file. A node may
  list several diagram refs; the page shows a card for each. The path is relative to the
  .smap file first, then the repository root. The page shows a preview in the right rail
  and can draw the diagram on the canvas; 'sysmap serve' reloads when the diagram changes.
  A missing diagram is an error on the ref line.
  A diagram must stay inside the repository root: the nearest ancestor of the map file
  that has .git, or the map file's own directory when there is none. Absolute paths and
  URLs are refused. Diagram links and images are not loaded; a URL in a label stays text.

tasks file (--tasks)
  sysmap serve|build|json|check|show|impact <map> --tasks <file> joins a Markdown checklist at view
  time. Without --tasks nothing is read or shown; no tasks file is discovered automatically.
  - [ ] refund: write the refund path
  - [~] refund: expose the API
  - [x] refund: post the ledger entry
  Blank lines and # comments are ignored. The text before the first colon is a node id
  (dotted for a node inside a mounted file); the rest is the task. [ ] is todo, [~] is
  doing, [x] is done. Every line must have the '- [ ] node: text' shape; a bad line is an
  error with its line number. A node's badge is done/total over its own tasks and every
  descendant's tasks; a node with no tasks shows no badge. 'check --tasks' warns for a
  task naming an unknown node and for a + or ~ node with no task. A missing or unreadable
  tasks file is an error. The tasks file is view-time only: create it for a change, tick
  it as work goes, and delete it after 'sysmap accept'.

flows
flow checkout "Checkout" : optional note
  | open: which queue carries the order event
  cart -> order_store : submit order
  Metadata may sit under the flow line in format 2, before the first step; only
  unverified:/open: belong there. Each step's transport is resolved from the edges it
  matches: exact from/to matches first, else edges whose endpoints sit inside the step
  endpoints' subtrees. When the candidates mix both transports, the step's own arrow
  picks the same-transport edges. A step with no matching edge warns in 'check', prints
  '? (unresolved)' in 'show', and omits its async flag in the JSON.
  'show <flow>' prints the steps with file:line and the resolved transport.

reading the outline
  ←N     N nodes outside this one depend on it (a container and its child count once)
  ?N     N unverified: or open: caveat lines on this node; see 'sysmap find --caveats'
  (nodes)  no edge in this node's subtree, and the node appears in no flow step;
           the node has no neighbours in the map; --no-convergence turns this off too
  (+N below)   N descendants hidden by the depth limit; use 'sysmap show <id>' or -d to see them
  With Convergence on (default; --no-convergence turns it off), outline adds a
  'convergence:' section between the tree and the flows: visible nodes with
  ←N, N >= 2, + their in-edges and (when present) out-edges, in the same
  '<- source : label' / '<~ source : label' / '-> target : label' /
  '~> target : label' form show uses, minus source kind, file:line and
  '/@ detail. Row count need not equal N: a container and a child feeding the
  same hub count once in ←N, and an edge carried by a nested hub is listed
  under that inner hub only. Nested hubs dedup by innermost: when a hub is
  inside another printed hub, edges reached through it list only under the
  innermost one. Read it to spot facts with several
  sources or several writers; a hub with no out-edge line has no out-going
  neighbours in this view (in format 2 a '~>' edge's read or write role comes
  from access:, not the arrow).
  'sysmap outline -d N' limits it to the visible nodes at that depth.
  show <id...> reads node(s); show --planned reads all +, ~ and - nodes; show <flow>
  prints a flow's steps with file:line.

planning a change (impact shows up in the page and in 'sysmap impact')
+ biz refund "Refund" : new node, not built yet
~ core ledger "Ledger" : existing node that the change will modify
- biz old_batch "Old batch" : removed after the change ships
  Add the edges the new node will have. A + edge or a - edge (format 2) plans the graph
  after accept; its unmarked source reads as changed in the report. A - node removes
  its subtree and every edge that touches it; dependents of a removed shared node are
  reported wide, dependents of removed business nodes must change too.
  Adding or changing a declaration inside a removed subtree, or adding an edge to
  a removed endpoint, is an error. Detaching a mount does not delete its source declarations.
  To ask 'what if I change X' without editing the file, run 'sysmap impact <id...>
  [file]': it overlays ~ on the named nodes in memory, keeps existing +, ~ and -
  marks, and writes nothing. An extensionless file name needs ./ so it is not read as a node id.

accepting a change
  'sysmap accept' first loads the map with no errors, then gates every marked owner
  (node, edge), including planned stubs that a bind joins away: no non-empty 'open:'
  caveat, even on removed owners and descendants of removed nodes. Every '@' code
  ref of a + or ~ owner must exist inside the repository; refs of a - owner keep
  only the path-safety rules. A source file that no surviving mount
  reaches is detached and skips the gates, untouched. It then re-validates the
  composed post-accept map before writing anything: a dangling flow step, gateway,
  mirror or bind reference fails the accept — but a flow step that was already
  unresolved before the accept stays a warning, and only the removal of a step's
  last matching edge blocks. Files are rewritten one by one; if a write fails
  halfway, the earlier files are already updated, so re-run 'accept'. Accept cannot
  write outside the root map's repository; detached or unchanged external sources
  stay read-only and do not block a local-only accept.
  Shared edge declarations are decided across surviving mount instances, not
  detached ones. If some surviving instances retain an edge and others remove it,
  accept fails before writes: adjust binds or split the shared source.
  Vocabulary JSON is a read-only input to accept, never a rewritten map file.

deliberate dependency cycles
  check warns once per group of nodes that depend on each other in a cycle. If the cycle
  is intended, confirm it with a detail line on any node in the group:
biz a "A"
  | cycle: both directions are required during the migration
  The text after "cycle:" must be non-empty; an empty "| cycle:" does not confirm it.
  Self-loops and edges between a container and its own child are reported separately.

hedged claims (caveats)
  A detail line starting with unverified: or open: followed by non-empty text marks a
  caveat on its owner: a node in every format, an edge or a flow in format 2.
biz a "A"
  | unverified: no load test yet
  'sysmap find --caveats' lists nodes, edges and flows with their caveat lines; outline
  adds a trailing ?N with N caveat lines on the node. These are reading aids, not warnings.
  A non-empty open: caveat blocks 'sysmap accept' on effective marked nodes and
  edges, including removed subtrees. It does not gate unmarked surviving owners.

gateways and mirrors
  '| gateway: <id[, id...]>' on a node restricts which nodes may call it directly;
  'check' warns on any edge that bypasses the gateway subtree. An unknown gateway id is
  an error. Non-runtime duplicated formulas or rules that two modules implement without
  a call are declared with '| mirror: <node_id> : <reason>'; 'sysmap impact' surfaces
  mirrors to sync when either node is marked ~. A malformed mirror line is a warning;
  an unknown mirror target or a self-referential mirror is an error.

rules checked by 'sysmap check'
  error  unknown node in an edge or flow step, duplicate id, bad indent
         mount path missing, absolute or a URL; mount cycle; bad bind stub or target
         a mounted file in a different format than the mounting map
         format 3: unreadable/unsafe vocabulary source, invalid schema or JSON fields,
         duplicate vocabulary identities, unresolved node terms or distinctions
         store: with an empty description or on an edge; access: on a node, more than
         once, with a value other than read, write or readwrite, or into a non-store
         a reserved keyword that does not belong on its edge or flow owner
         flow metadata written after the first step, or in a format 1 file
         a referenced .mmd or .mermaid diagram file is missing
         duplicate flow id
  warn   a core node depends on a business node
         a business node sits directly inside a shared node (a mounted file's top level
         is judged inside that file, not by the kind of its mount node)
         a flow step with no matching edge
         a dependency cycle between nodes, unless one of them has "| cycle: <reason>"
         a node that reads two or more independently fed stores (format 1: core fed by
         ~>, format 2: any declared store fed by access: write or readwrite), unless each store has
         "| scope: <coverage, schedule, basis>" and the reader has "| join: <rule>"
         an edge into a node with "| gateway: <id[, id...]>" from outside the gateway subtree
         a malformed "| mirror: <id> : <reason>" or empty "| gateway:" line
         a detail line that looks like a reserved keyword with different case or spacing
         (formats 2/3) a free-text detail line over 240 runes, or more than 5 free-text
         detail lines on one node (map prose records stable architecture, not
         implementation details); reserved keys and format 3 terms: are exempt
  --tasks also warns: a task names an unknown node; a + or ~ node has no task
  --refs also checks each @ path (optionally #Symbol): the path must stay inside the
         repository root, exist (a + owner may name a missing file; a removed owner has
         safety-only checks). A legacy line number must not pass the end of a regular
         file, and format 2/3 maps warn that path:line drifts when code is formatted;
         a #Symbol anchor must occur at a whole-word boundary, matching across whitespace
         runs so formatter spacing or line wrapping does not break it.
         Successful anchors are reported with the lines they were found on.
         Vocabulary refs obey the same path/anchor rules but never own touched files.
  --touched <files> also warns when a touched code file belongs to an unmarked node
         (missing ~) or is not covered by any @ ref in the map. --coverage reports only
         the uncovered case, so it can gate CI after 'accept'; it requires --touched.
  --strict exits 1 when any diagnostic exists, warning or error; --json prints one
         machine-readable report and keeps the exit rules.

command notes
  'sysmap find <query>' with no match prints a notice to stderr, exits 0 and writes
  nothing to stdout. 'show' and 'outline' suggest the closest ids for an unknown id.
  'sysmap impact <id...> [file]' is the what-if form: it marks nodes ~ in memory only.
  Human-readable output stops at 3600 characters and prints a notice; add --full to
  print all, or narrow the query. A selected 'sysmap spec <section>' prints whole;
  check --refs prints its resolved #Symbol anchors first. Map/check/impact JSON is complete;
  vocab text and JSON instead follow the atomic 1000-rune core/page budget above, and
  running 'sysmap spec' with no section lists these names.

viewer deep links (URL hash on sysmap serve / build page)
  #n=<id>        open <id>'s parent level, highlight <id> on the canvas, and show its detail rail
  #h=<id>[&k=N]  open the cross-level neighbourhood / store-join lineage view around <id> (k=1..3)
  #f=<flow>      open the unfolded cross-level flow view for <flow>
  #i=*|<id>      open the cross-level impact view for all planned nodes (*) or one node (<id>)
  #d=<id>[&di=N] open the Mermaid diagram attached to <id> (0-based index di when several exist)
  #s=<id>        open container <id>'s level
`

// SpecIndex is what `sysmap spec` prints without a section: the section names
// keep the full format out of an agent's context until one is actually needed.
const SpecIndex = `sysmap spec: the .smap file format, printed in sections.

  example   version   vocab     kinds      structure marks     metadata
  keywords  stores    mount     refs       diagrams  tasks
  flows     outline   planning  accept     cycles
  caveats   gateways
  checks    command   links

sysmap spec <section>   print one section (a prefix is enough)
sysmap spec --full      print the whole format
`

// SpecSection is one named part of Spec. Body keeps the original heading so a
// section reads like the full document.
type SpecSection struct {
	Name string
	Body string
}

var specSectionTitles = []struct{ name, title string }{
	{"version", "version declarations"},
	{"vocab", "vocabulary (format 3)"},
	{"kinds", "kinds"},
	{"structure", "structure"},
	{"marks", "marks on nodes and edges"},
	{"metadata", "metadata lines: | detail and @ refs"},
	{"keywords", "reserved detail keywords (lowercase, no space before ':')"},
	{"stores", "stores and data access (format 2)"},
	{"mount", "multi-file maps: mount a whole subsystem"},
	{"refs", "@ refs"},
	{"diagrams", "diagrams"},
	{"tasks", "tasks file (--tasks)"},
	{"flows", "flows"},
	{"outline", "reading the outline"},
	{"planning", "planning a change (impact shows up in the page and in 'sysmap impact')"},
	{"accept", "accepting a change"},
	{"cycles", "deliberate dependency cycles"},
	{"caveats", "hedged claims (caveats)"},
	{"gateways", "gateways and mirrors"},
	{"checks", "rules checked by 'sysmap check'"},
	{"command", "command notes"},
	{"links", "viewer deep links (URL hash on sysmap serve / build page)"},
}

// SpecSections splits Spec into the worked example at the top and one body per
// heading. A heading that is missing is left out rather than guessed;
// TestSpecSectionsCoverTheWholeSpec catches that.
func SpecSections() []SpecSection {
	starts := make([]int, len(specSectionTitles))
	first := len(Spec)
	for i, section := range specSectionTitles {
		if at := strings.Index(Spec, "\n"+section.title+"\n"); at >= 0 {
			starts[i] = at + 1
			if starts[i] < first {
				first = starts[i]
			}
		}
	}
	var sections []SpecSection
	if first > 0 {
		sections = append(sections, SpecSection{
			Name: "example",
			Body: strings.TrimRight(Spec[:first], "\n") + "\n",
		})
	}
	for i, section := range specSectionTitles {
		if starts[i] == 0 {
			continue
		}
		end := len(Spec)
		for j := i + 1; j < len(starts); j++ {
			if starts[j] > starts[i] {
				end = starts[j]
				break
			}
		}
		sections = append(sections, SpecSection{
			Name: section.name,
			Body: strings.TrimRight(Spec[starts[i]:end], "\n") + "\n",
		})
	}
	return sections
}

// SpecSectionBody returns the section whose name matches or starts with name.
// An exact name wins; an ambiguous prefix lists the candidates.
func SpecSectionBody(name string) (string, error) {
	query := strings.ToLower(strings.TrimSpace(name))
	sections := SpecSections()
	var names []string
	var matches []SpecSection
	for _, section := range sections {
		names = append(names, section.Name)
		lower := strings.ToLower(section.Name)
		if lower == query {
			return section.Body, nil
		}
		if query != "" && strings.HasPrefix(lower, query) {
			matches = append(matches, section)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].Body, nil
	case 0:
		return "", fmt.Errorf("unknown spec section %q; sections: %s", name, strings.Join(names, ", "))
	default:
		var found []string
		for _, match := range matches {
			found = append(found, match.Name)
		}
		return "", fmt.Errorf("ambiguous spec section %q: %s", name, strings.Join(found, ", "))
	}
}
