package smap

// Guide is the agent workflow versioned with the binary rather than an external skill.
// The external using-sysmap skill points here instead of duplicating CLI contracts.
const Guide = `Sysmap agent workflow

UL quick use / 领域沟通 (format 3): verify sysmap version and vocab -h first.
Known concept ID: sysmap vocab sales.cancel_order. Unknown word in a known scope:
sysmap vocab --find 撤单 --context sales, then read the exact context.term ID.
Unknown scope: sysmap vocab lists context descriptions; do not preload the sidecar.
Stop when the complete core answers the question. Read --part examples|aliases|refs|nodes
only as needed. --full retries the same core/page and fields, not the whole library.
No match is not business absence; try another name/scope or ask. Names/aliases can be
multilingual; prose has one authoritative language. Preserve exclusions when answering.
Project instructions store only the CLI/map entry, not copied definitions. See spec vocab.

1. Read the repository's instructions and the code before editing its map. Run
   sysmap outline, then sysmap show <id...> and sysmap find <query> to inspect
   the relevant boundaries. Use sysmap spec for this binary's exact syntax; with
   no section it lists its sections. Map output stops at 3600 characters unless
   --full is passed: narrow the query, and use --full when you need the
   convergence section at the end of an outline; a chosen spec section prints whole.
   In the convergence section, check whether one fact has several sources or
   several writers before adding or moving an edge.
2. Keep nodes at architectural boundaries; use core for genuinely shared code,
   biz for business-specific code and ext for outside systems. In format 2/3 maps,
   declare data holders with '| store: <description>' and say what each edge does
   with '| access: read|write|readwrite'; an edge without access stays an ordinary
   dependency. Record evidence with bare '@ path'; add '#Symbol' only for a
   multi-responsibility file (router, config, large store). Do not use '@ path:line':
   line numbers drift when code is formatted. Mark
   unverified claims with unverified: and questions with open:.
   If a symbol also matches calls, use a short literal declaration prefix; see spec refs.
   Read the matching code: a passing check --refs does not certify its meaning.
   Declare external providers as ext nodes and draw each caller's actual dependency,
   including its trigger or method. For independently fed stores, verify scope and
   join rules in code: document coverage, schedule and basis, then the join key and
   handling of missing or mismatched data. Do not invent a call to a writer when the
   consumer actually reads a store.
3. Before implementation, run 'sysmap impact <id...> [file]' on the nodes the
   change will edit: it overlays ~ in memory, keeps existing +, ~ and - marks and
   writes nothing. Marking additions +, changes ~, and (format 2/3) removals - plus
   planned edges with + and - is opt-in for cross-boundary refactors; ordinary map
   updates edit directly. Run sysmap impact again when you did mark. Review existing
   dependents and flows, not just planned nodes. Before coding, run check --refs and
   check --touched <files> on the planned write surface. If the reach is wider than
   the feature warrants, revise placement or dependencies and rerun these checks
   before implementation. Keep a temporary --tasks checklist when progress needs tracking.
4. Implement the change, keep the map aligned with the code, and run the project's
   tests plus sysmap check --refs. Use check --strict for a warning-free CI gate;
   check --json is machine-readable. Check touched-file ownership with
   '--touched <files>'; after accept, '--touched <files> --coverage' checks that
   every changed file still has a reference owner.
5. Resolve nonempty open: caveats on every effective marked node or edge, including
   removed owners and descendants of removed nodes. Unmarked surviving owners do
   not gate accept. Create refs required by accept: + and ~ nodes and + edges.
   Removed owners retain path-safety checks, not file-existence obligations; fully
   detached sources skip gates and remain untouched. A shared source stays active
   if a surviving mount reaches it. Conflicting retain/remove requirements for one
   shared edge block accept before writes; adjust binds or split the source.
   Do not recreate deleted files to accept a removal.
   Accept only after the change ships; remove the temporary tasks file afterward.
6. Before updating sysmap-reviewed-with, read upgrade guidance, compare the map
   against the code and review the relevant sysmap spec sections. Version metadata
   is not proof of accuracy. Format 3 needs v0.3.0-ul.1 or a later compatible binary
   (planned stable v0.3.0); do not record a prerelease in sysmap-reviewed-with.
   Keep IDs when renaming a concept, put old names in aliases, edit only the JSON
   source and run check --refs; reread affected terms. Split concepts into new IDs
   and repair node/distinction references. accept never rewrites vocabulary JSON.
`
