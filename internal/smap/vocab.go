package smap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	vocabID     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	vocabFullID = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
)

// vocabShape is the source schema, deliberately excluding derived model fields.
// Token validation precedes decoding so duplicate keys cannot silently overwrite data.
type vocabShape struct {
	kind      byte
	fields    map[string]*vocabShape
	required  []string
	element   *vocabShape
	languages bool
}

func vocabularyShape() *vocabShape {
	str := &vocabShape{kind: 's'}
	strings := &vocabShape{kind: '[', element: str}
	names := &vocabShape{kind: '{', element: str, languages: true}
	distinction := &vocabShape{kind: '{', fields: map[string]*vocabShape{"term": str, "note": str}, required: []string{"term", "note"}}
	term := &vocabShape{kind: '{', fields: map[string]*vocabShape{
		"id": str, "names": names, "definition": str,
		"aliases":    {kind: '{', element: strings, languages: true},
		"exclusions": strings, "distinctions": {kind: '[', element: distinction},
		"examples": strings, "refs": strings, "caveats": strings,
	}, required: []string{"id", "names", "definition"}}
	context := &vocabShape{kind: '{', fields: map[string]*vocabShape{
		"id": str, "language": str, "names": names, "description": str,
	}, required: []string{"id", "language", "names", "description"}}
	return &vocabShape{kind: '{', fields: map[string]*vocabShape{
		"schema": {kind: '1'}, "context": context, "terms": {kind: '[', element: term},
	}, required: []string{"schema", "context", "terms"}}
}

type vocabDecoder struct {
	decoder      *json.Decoder
	source       string
	lines        map[string]int
	offset, line int // monotonically advancing source position, local to this decode
	address      string
}

func (d *vocabDecoder) nextLine() int {
	offset := int(d.decoder.InputOffset())
	for offset < len(d.source) && strings.ContainsRune(" \t\r\n,:", rune(d.source[offset])) {
		offset++
	}
	if offset < d.offset { // A failed Token may leave InputOffset before skipped whitespace.
		return 1 + strings.Count(d.source[:offset], "\n")
	}
	d.line += strings.Count(d.source[d.offset:offset], "\n")
	d.offset = offset
	return d.line
}

func (d *vocabDecoder) value(shape *vocabShape, path string) error {
	d.address = path
	if _, exists := d.lines[path]; !exists {
		d.lines[path] = d.nextLine()
	}
	token, err := d.decoder.Token()
	if err != nil {
		return err
	}
	invalid := func(reason string) error { return fmt.Errorf("%s: %s", path, reason) }
	switch shape.kind {
	case 's':
		value, ok := token.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return invalid("expected a non-empty string")
		}
	case '1':
		if value, ok := token.(json.Number); !ok || value.String() != "1" {
			return invalid("expected schema 1")
		}
	case '[':
		if token != json.Delim('[') {
			return invalid("expected an array, not null or another type")
		}
		for i := 0; d.decoder.More(); i++ {
			if err := d.value(shape.element, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		_, err = d.decoder.Token()
	case '{':
		if token != json.Delim('{') {
			return invalid("expected an object, not null or another type")
		}
		seen := map[string]bool{}
		for d.decoder.More() {
			line := d.nextLine()
			keyToken, err := d.decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return invalid("expected an object key")
			}
			field := key
			if path != "" {
				field = path + "." + key
			}
			d.lines[field] = line
			identity := key
			if shape.languages {
				identity = strings.ToLower(key)
			}
			if seen[identity] {
				return fmt.Errorf("%s: duplicate key %q", field, key)
			}
			seen[identity] = true
			child := shape.element
			if child == nil {
				child = shape.fields[key]
			}
			if child == nil {
				return fmt.Errorf("%s: unknown field %q", field, key)
			}
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("%s: empty language key", field)
			}
			if err := d.value(child, field); err != nil {
				return err
			}
		}
		if _, err = d.decoder.Token(); err != nil {
			return err
		}
		for _, key := range shape.required {
			if !seen[key] {
				return invalid("missing required field " + key)
			}
		}
	}
	return err
}

func decodeVocabulary(source, file, mapFile string) (*Vocabulary, []Diag) {
	d := &vocabDecoder{decoder: json.NewDecoder(strings.NewReader(source)), source: source, lines: map[string]int{}, line: 1}
	d.decoder.UseNumber()
	err := d.value(vocabularyShape(), "")
	if err == nil {
		line := d.nextLine()
		_, trailing := d.decoder.Token()
		if trailing != io.EOF {
			if trailing != nil {
				err = trailing
			} else {
				d.lines["$"] = line
				err = fmt.Errorf("$: trailing JSON value")
			}
		}
	}
	if err != nil {
		line := d.nextLine()
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			// Token's scanner offsets omit punctuation consumed by Token itself.
			// On syntax failure only, obtain the document-relative SyntaxError
			// offset without constructing an untyped JSON object tree.
			var raw json.RawMessage
			if documentErr := json.Unmarshal([]byte(source), &raw); documentErr != nil {
				errors.As(documentErr, &syntax)
			}
			offset := int(syntax.Offset) - 1
			if offset < 0 {
				offset = 0
			}
			if offset > len(source) {
				offset = len(source)
			}
			line = 1 + strings.Count(source[:offset], "\n")
			err = fmt.Errorf("%s: %w", d.address, err)
		} else {
			// Semantic errors start with their exact JSON address.
			located := false
			if address, _, ok := strings.Cut(err.Error(), ":"); ok {
				if location, found := d.lines[address]; found {
					line = location
					located = true
				}
			}
			if !located {
				err = fmt.Errorf("%s: %w", d.address, err)
			}
		}
		return nil, []Diag{{File: file, Line: line, Level: "error", Msg: "vocabulary " + err.Error()}}
	}
	v := &Vocabulary{File: file, MapFile: mapFile, Lines: d.lines}
	if err := json.Unmarshal([]byte(source), v); err != nil {
		return nil, []Diag{{File: file, Line: 1, Level: "error", Msg: "vocabulary: " + err.Error()}}
	}
	var diags []Diag
	add := func(address, reason string) {
		diags = append(diags, Diag{File: file, Line: d.lines[address], Level: "error", Msg: fmt.Sprintf("vocabulary %s: %s", address, reason)})
	}
	if !vocabID.MatchString(v.Context.ID) {
		add("context.id", "invalid context ID")
	}
	if !hasAuthorityName(v.Context.Names, v.Context.Language) {
		add("context.names", "missing name in authority language "+v.Context.Language)
	}
	seen := map[string]bool{}
	for i, term := range v.Terms {
		base := fmt.Sprintf("terms[%d]", i)
		term.Line = d.lines[base]
		term.Lines = map[string]int{}
		if !vocabID.MatchString(term.ID) {
			add(base+".id", "invalid term ID")
		}
		if seen[term.ID] {
			add(base+".id", "duplicate term ID "+term.ID)
		}
		seen[term.ID] = true
		if !hasAuthorityName(term.Names, v.Context.Language) {
			add(base+".names", "missing name in authority language "+v.Context.Language)
		}
		for j, distinction := range term.Distinctions {
			if !vocabFullID.MatchString(distinction.Term) {
				add(fmt.Sprintf("%s.distinctions[%d].term", base, j), "invalid full term ID")
			}
		}
		for j, caveat := range term.Caveats {
			key, value, ok := strings.Cut(caveat, ":")
			if !ok || (key != "open" && key != "unverified") || strings.TrimSpace(value) == "" {
				add(fmt.Sprintf("%s.caveats[%d]", base, j), "expected non-empty open: or unverified: caveat")
			}
		}
	}
	for address, line := range d.lines {
		if rest, ok := strings.CutPrefix(address, "terms["); ok {
			if index, field, ok := strings.Cut(rest, "]."); ok {
				i, _ := strconv.Atoi(index) // addresses are generated by the schema walker
				v.Terms[i].Lines[field] = line
			}
		}
	}
	return v, diags
}

func hasAuthorityName(names map[string]string, language string) bool {
	for key := range names {
		if strings.EqualFold(key, language) {
			return true
		}
	}
	return false
}
