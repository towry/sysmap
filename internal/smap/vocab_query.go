package smap

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const vocabularyOutputLimit = 1000

// Each view has its own projection. Capacity never selects additional fields.
type vocabItem map[string]any

type vocabPage struct {
	Schema   int         `json:"schema"`
	Kind     string      `json:"kind"`
	Items    []vocabItem `json:"items"`
	Page     int         `json:"page"`
	NextPage *int        `json:"next_page"`
	Total    int         `json:"total"`
}

func vocabularyNames(names map[string]string) string {
	var parts []string
	for _, language := range sortedKeys(names) {
		parts = append(parts, language+": "+names[language])
	}
	return strings.Join(parts, " / ")
}

func (m *Model) vocabularyMatches(query, context string) []vocabItem {
	q := strings.ToLower(query)
	match := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	var items []vocabItem
	contexts := append([]*Vocabulary(nil), m.Vocabulary...)
	sort.Slice(contexts, func(i, j int) bool { return contexts[i].Context.ID < contexts[j].Context.ID })
	for _, v := range contexts {
		c := v.Context
		if context != "" && c.ID != context {
			continue
		}
		nameField := func(names map[string]string) string {
			for _, language := range sortedKeys(names) {
				if match(names[language]) {
					return "names." + language
				}
			}
			return ""
		}
		field := ""
		switch {
		case match(c.ID):
			field = "id"
		case nameField(c.Names) != "":
			field = nameField(c.Names)
		case match(c.Description):
			field = "description"
		}
		if field != "" {
			items = append(items, vocabItem{"type": "context", "id": c.ID, "names": c.Names, "description": c.Description, "matched_field": field})
		}
		terms := append([]*VocabularyTerm(nil), v.Terms...)
		sort.Slice(terms, func(i, j int) bool { return terms[i].ID < terms[j].ID })
		for _, t := range terms {
			id := c.ID + "." + t.ID
			field = ""
			switch {
			case match(id):
				field = "id"
			case nameField(t.Names) != "":
				field = nameField(t.Names)
			default:
				for _, language := range sortedKeys(t.Aliases) {
					for _, alias := range t.Aliases[language] {
						if match(alias) && field == "" {
							field = "aliases." + language
						}
					}
				}
				if field == "" && match(t.Definition) {
					field = "definition"
				}
				for _, exclusion := range t.Exclusions {
					if field == "" && match(exclusion) {
						field = "exclusions"
					}
				}
				for _, distinction := range t.Distinctions {
					if field == "" && match(distinction.Note) {
						field = "distinctions.note"
					}
				}
			}
			if field != "" {
				items = append(items, vocabItem{"type": "term", "id": id, "names": t.Names, "matched_field": field})
			}
		}
	}
	return items
}

// Vocab returns an atomic core or a stable page. Errors never contain partial stdout.
func (m *Model) Vocab(q VocabQuery) VocabResult {
	bad := func(message string) VocabResult { return VocabResult{Code: 2, Error: message} }
	if q.Page == 0 {
		q.Page = 1
	}
	if q.Part == "" {
		q.Part = "core"
	}
	if q.Page < 1 || (q.Find != "" && q.Selector != "") || (q.Context != "" && q.Find == "") {
		return bad("invalid vocabulary selector, context or page")
	}
	exact := vocabFullID.MatchString(q.Selector)
	if q.Part != "core" && !exact {
		return bad("--part requires an exact context.term ID")
	}
	if q.Find != "" && strings.TrimSpace(q.Find) == "" {
		return bad("--find needs a search word")
	}
	var selected *Vocabulary
	var term *VocabularyTerm
	for _, v := range m.Vocabulary {
		if v.Context.ID == q.Context || v.Context.ID == q.Selector {
			selected = v
		}
		for _, t := range v.Terms {
			if v.Context.ID+"."+t.ID == q.Selector {
				selected, term = v, t
			}
		}
	}
	if q.Context != "" && selected == nil {
		return bad("unknown vocabulary context " + q.Context)
	}
	if q.Selector != "" && selected == nil || exact && term == nil {
		return bad("unknown vocabulary ID " + q.Selector + "; use sysmap vocab --find <word>")
	}
	kind := "contexts"
	items := []vocabItem{}
	switch {
	case q.Find != "":
		kind, items = "matches", m.vocabularyMatches(q.Find, q.Context)
	case term != nil:
		id := selected.Context.ID + "." + term.ID
		kind = q.Part
		switch q.Part {
		case "core":
			if q.Page != 1 {
				return bad("--page is not supported for a term core")
			}
			kind = "term"
			aliases := 0
			for _, names := range term.Aliases {
				aliases += len(names)
			}
			items = append(items, vocabItem{"id": id, "context": selected.Context, "names": term.Names, "language": selected.Context.Language, "definition": term.Definition, "exclusions": term.Exclusions, "distinctions": term.Distinctions, "caveats": term.Caveats, "examples_count": len(term.Examples), "aliases_count": aliases, "refs_count": len(term.Refs), "node_count": len(term.Nodes)})
		case "examples":
			for _, text := range term.Examples {
				items = append(items, vocabItem{"text": text})
			}
		case "aliases":
			for _, language := range sortedKeys(term.Aliases) {
				for _, name := range term.Aliases[language] {
					items = append(items, vocabItem{"language": language, "name": name})
				}
			}
		case "refs":
			for _, ref := range term.Refs {
				items = append(items, vocabItem{"ref": ref})
			}
		case "nodes":
			for _, id := range term.Nodes {
				items = append(items, vocabItem{"id": id, "title": m.Nodes[id].Title})
			}
		default:
			return bad("unknown vocabulary part " + q.Part)
		}
	case selected != nil:
		kind = "terms"
		for _, t := range selected.Terms {
			items = append(items, vocabItem{"id": selected.Context.ID + "." + t.ID, "names": t.Names})
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["id"].(string) < items[j]["id"].(string) })
	default:
		for _, v := range m.Vocabulary {
			nodes := map[string]bool{}
			for _, t := range v.Terms {
				for _, id := range t.Nodes {
					nodes[id] = true
				}
			}
			c := v.Context
			items = append(items, vocabItem{"id": c.ID, "names": c.Names, "language": c.Language, "description": c.Description, "term_count": len(v.Terms), "node_count": len(nodes)})
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["id"].(string) < items[j]["id"].(string) })
	}
	if items == nil {
		items = []vocabItem{}
	}
	page := vocabPage{Schema: 1, Kind: kind, Items: []vocabItem{}, Page: q.Page, Total: len(items)}
	if kind == "term" {
		page.Items = items
	} else {
		// Worst metadata for this result is reserved while partitioning. Full uses
		// these same partitions, including oversized singleton pages.
		worst := len(items) + 1
		var pages [][]vocabItem
		for _, item := range items {
			if len(pages) == 0 {
				pages = append(pages, []vocabItem{})
			}
			last := len(pages) - 1
			candidate := append(append([]vocabItem(nil), pages[last]...), item)
			probe := vocabPage{Schema: 1, Kind: kind, Items: candidate, Page: worst, NextPage: &worst, Total: len(items)}
			withNext := utf8.RuneCountInString(encodeVocabPage(probe, q))
			probe.NextPage = nil
			withoutNext := utf8.RuneCountInString(encodeVocabPage(probe, q))
			if len(pages[last]) > 0 && (len(candidate) > 10 || withNext > vocabularyOutputLimit || withoutNext > vocabularyOutputLimit) {
				pages = append(pages, []vocabItem{item})
			} else {
				pages[last] = candidate
			}
		}
		if q.Page <= len(pages) {
			page.Items = pages[q.Page-1]
			if q.Page < len(pages) {
				next := q.Page + 1
				page.NextPage = &next
			}
		}
	}
	output := encodeVocabPage(page, q)
	if !q.Full && utf8.RuneCountInString(output) > vocabularyOutputLimit {
		return bad("selected vocabulary core/page exceeds 1000 characters; retry: " + vocabCommand(q, q.Page) + " --full")
	}
	return VocabResult{Output: output}
}

func vocabCommand(q VocabQuery, page int) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	command := "sysmap vocab"
	if q.Selector != "" {
		command += " " + quote(q.Selector)
	}
	if q.Find != "" {
		command += " --find " + quote(q.Find)
	}
	if q.Context != "" {
		command += " --context " + quote(q.Context)
	}
	if q.Part != "" && q.Part != "core" {
		command += " --part " + q.Part
	}
	if q.Part != "core" || !vocabFullID.MatchString(q.Selector) {
		command += " --page " + strconv.Itoa(page)
	}
	if q.JSON {
		command += " --json"
	}
	if q.MapPath != "" {
		path := q.MapPath
		if !strings.Contains(path, "/") {
			path = "./" + path // A basename such as system.smap is also a valid term ID.
		}
		command += " " + quote(path)
	}
	return command
}

func encodeVocabPage(page vocabPage, q VocabQuery) string {
	if q.JSON {
		data, err := json.Marshal(page)
		if err != nil {
			panic(fmt.Sprintf("invalid internal vocabulary projection: %v", err))
		}
		return string(data) + "\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d total; page %d\n", page.Kind, page.Total, page.Page)
	if len(page.Items) == 0 {
		b.WriteString("No matches on this page.\n")
	}
	for _, item := range page.Items {
		if id, ok := item["id"].(string); ok {
			fmt.Fprintf(&b, "%s", id)
			if names, ok := item["names"].(map[string]string); ok {
				fmt.Fprintf(&b, " — %s", vocabularyNames(names))
			}
			if field, ok := item["matched_field"].(string); ok {
				fmt.Fprintf(&b, " [%s: %s]", item["type"], field)
			}
			b.WriteByte('\n')
		}
		if page.Kind == "term" {
			c := item["context"].(VocabularyContext)
			fmt.Fprintf(&b, "context: %s — %s\n%s\nlanguage: %s\ndefinition: %s\n", c.ID, vocabularyNames(c.Names), c.Description, c.Language, item["definition"])
			for _, s := range item["exclusions"].([]string) {
				fmt.Fprintf(&b, "exclusion: %s\n", s)
			}
			for _, d := range item["distinctions"].([]TermDistinction) {
				fmt.Fprintf(&b, "distinction: %s — %s\n", d.Term, d.Note)
			}
			for _, s := range item["caveats"].([]string) {
				fmt.Fprintf(&b, "caveat: %s\n", s)
			}
			fmt.Fprintf(&b, "optional: examples=%d aliases=%d refs=%d nodes=%d; select --part examples|aliases|refs|nodes\n", item["examples_count"], item["aliases_count"], item["refs_count"], item["node_count"])
		} else {
			for _, key := range []string{"description", "text", "ref", "title"} {
				if value, ok := item[key]; ok {
					fmt.Fprintf(&b, "%s\n", value)
				}
			}
			if page.Kind == "aliases" {
				fmt.Fprintf(&b, "%s: %s\n", item["language"], item["name"])
			}
			if page.Kind == "contexts" {
				fmt.Fprintf(&b, "language: %s; terms: %d; nodes: %d\n", item["language"], item["term_count"], item["node_count"])
			}
		}
	}
	if page.NextPage != nil {
		fmt.Fprintf(&b, "Next: %s\n", vocabCommand(q, *page.NextPage))
	} else {
		b.WriteString("End of results.\n")
	}
	return b.String()
}

func (m *Model) nodeTermNames(n *Node) []string {
	terms := m.vocabularyTerms()
	var names []string
	for _, ref := range n.Terms {
		if t := terms[ref.ID]; t != nil {
			names = append(names, ref.ID+" ("+vocabularyNames(t.Names)+")")
		}
	}
	return names
}

// Find keeps the original no-vocabulary report; maps with a vocabulary also
// discover concepts without requiring the caller to know their IDs in advance.
func (m *Model) Find(query string) string { return m.FindOutput(query, true) }

func (m *Model) FindOutput(query string, full bool) string {
	nodeText := m.findNodes(query)
	if len(m.Vocabulary) == 0 {
		return nodeText
	}
	matches := m.vocabularyMatches(query, "")
	var nodes, terms []string
	for _, line := range strings.Split(strings.TrimSpace(nodeText), "\n") {
		if line != "" && line[0] != ' ' {
			nodes = append(nodes, line)
		}
	}
	for _, item := range matches {
		terms = append(terms, fmt.Sprintf("[%s] %s — %s [%s]", item["type"], item["id"], vocabularyNames(item["names"].(map[string]string)), item["matched_field"]))
	}
	if len(nodes)+len(terms) == 0 {
		return ""
	}
	mapPath := ""
	if len(m.Files) > 0 {
		mapPath = m.Files[0]
	}
	format := func(n, t int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "Nodes: %d (%d omitted)\n", len(nodes), len(nodes)-n)
		for _, line := range nodes[:n] {
			b.WriteString(line + "\n")
		}
		fmt.Fprintf(&b, "Vocabulary: %d (%d omitted)\n", len(terms), len(terms)-t)
		for _, line := range terms[:t] {
			b.WriteString(line + "\n")
		}
		fmt.Fprintf(&b, "Vocabulary details: %s\n", vocabCommand(VocabQuery{Find: query, MapPath: mapPath}, 1))
		return b.String()
	}
	if full {
		return format(len(nodes), len(terms))
	}
	n, t := 0, 0
	if len(nodes) > 0 {
		n = 1
	}
	if len(terms) > 0 {
		t = 1
	}
	// Keep both discovery paths visible before spending the remaining budget.
	if utf8.RuneCountInString(format(n, t)) > vocabularyOutputLimit {
		for i, line := range nodes {
			nodes[i] = strings.Fields(line)[0]
		}
		for i, item := range matches {
			terms[i] = fmt.Sprintf("[%s] %s", item["type"], item["id"])
		}
	}
	for n < len(nodes) || t < len(terms) {
		advanced := false
		if n < len(nodes) && utf8.RuneCountInString(format(n+1, t)) <= vocabularyOutputLimit {
			n++
			advanced = true
		}
		if t < len(terms) && utf8.RuneCountInString(format(n, t+1)) <= vocabularyOutputLimit {
			t++
			advanced = true
		}
		if !advanced {
			break
		}
	}
	return format(n, t)
}
