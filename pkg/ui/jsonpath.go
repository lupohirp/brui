package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// A small JSONPath engine for filtering responses. It keeps the key order
// and the exact number formatting of the response.
//
// Supported: $  .key  ['key']  ["key"]  [n] (negative from the end)  [a:b]
// [*]  .*  ..key  ..*  [?(@.k)]  [?(@.k op value)] with op one of
// == != < <= > >= and value a number, 'string', "string", true, false, null.
// A leading "$" may be omitted ("users[0].name", ".users").

type jnode struct {
	kind byte // 'o' object, 'a' array, 's' string, 'n' number, 'b' bool, 'z' null
	keys []string
	vals []*jnode // object values (parallel to keys) or array items
	str  string   // string value, number literal or "true"/"false"
}

func parseOrderedJSON(data string) (*jnode, error) {
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	n, err := decodeNode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return n, nil
}

func decodeNode(dec *json.Decoder) (*jnode, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &jnode{kind: 'o'}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				val, err := decodeNode(dec)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, kt.(string))
				n.vals = append(n.vals, val)
			}
			_, err := dec.Token()
			return n, err
		case '[':
			n := &jnode{kind: 'a'}
			for dec.More() {
				val, err := decodeNode(dec)
				if err != nil {
					return nil, err
				}
				n.vals = append(n.vals, val)
			}
			_, err := dec.Token()
			return n, err
		}
	case string:
		return &jnode{kind: 's', str: v}, nil
	case json.Number:
		return &jnode{kind: 'n', str: v.String()}, nil
	case bool:
		return &jnode{kind: 'b', str: strconv.FormatBool(v)}, nil
	case nil:
		return &jnode{kind: 'z'}, nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

func quoteJSON(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// writePretty writes n indented like json.Indent(…, "", "  ").
func writePretty(sb *strings.Builder, n *jnode, indent string) {
	switch n.kind {
	case 'o', 'a':
		open, close := "{", "}"
		if n.kind == 'a' {
			open, close = "[", "]"
		}
		if len(n.vals) == 0 {
			sb.WriteString(open + close)
			return
		}
		sb.WriteString(open + "\n")
		for i, v := range n.vals {
			sb.WriteString(indent + "  ")
			if n.kind == 'o' {
				sb.WriteString(quoteJSON(n.keys[i]) + ": ")
			}
			writePretty(sb, v, indent+"  ")
			if i < len(n.vals)-1 {
				sb.WriteString(",")
			}
			sb.WriteString("\n")
		}
		sb.WriteString(indent + close)
	case 's':
		sb.WriteString(quoteJSON(n.str))
	case 'z':
		sb.WriteString("null")
	default:
		sb.WriteString(n.str)
	}
}

func prettyNode(n *jnode) string {
	var sb strings.Builder
	writePretty(&sb, n, "")
	return sb.String()
}

// --- path parsing -----------------------------------------------------------

type pathStep struct {
	kind      string // child, index, slice, wild, recurse, filter
	name      string // child / recurse ("" = any)
	idx       int
	from, to  int
	hasFrom   bool
	hasTo     bool
	filterRel []pathStep // filter: relative path after @
	filterOp  string     // "" = exists
	filterVal *jnode
}

type jsonPath struct {
	steps    []pathStep
	definite bool // only child/index steps: the result is one value, not a list
}

func parseJSONPath(expr string) (*jsonPath, error) {
	s := strings.TrimSpace(expr)
	switch {
	case s == "" || s == "$":
		return &jsonPath{definite: true}, nil
	case strings.HasPrefix(s, "$"):
		s = s[1:]
	case strings.HasPrefix(s, ".") || strings.HasPrefix(s, "["):
	default:
		s = "." + s
	}
	steps, rest, err := parseSteps(s, false)
	if err != nil {
		return nil, err
	}
	if rest != "" {
		return nil, fmt.Errorf("unexpected %q", rest)
	}
	p := &jsonPath{steps: steps, definite: true}
	for _, st := range steps {
		if st.kind != "child" && st.kind != "index" {
			p.definite = false
		}
	}
	return p, nil
}

func isNameChar(c byte) bool {
	return c == '_' || c == '-' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// parseSteps parses steps until the end, or (inFilter) until a character that
// cannot continue a path, which is returned as rest.
func parseSteps(s string, inFilter bool) ([]pathStep, string, error) {
	var steps []pathStep
	for s != "" {
		switch {
		case strings.HasPrefix(s, ".."):
			s = s[2:]
			if strings.HasPrefix(s, "*") {
				steps = append(steps, pathStep{kind: "recurse"})
				s = s[1:]
				continue
			}
			j := 0
			for j < len(s) && isNameChar(s[j]) {
				j++
			}
			if j == 0 {
				return nil, s, fmt.Errorf("expected a name after ..")
			}
			steps = append(steps, pathStep{kind: "recurse", name: s[:j]})
			s = s[j:]
		case s[0] == '.':
			s = s[1:]
			if strings.HasPrefix(s, "*") {
				steps = append(steps, pathStep{kind: "wild"})
				s = s[1:]
				continue
			}
			j := 0
			for j < len(s) && isNameChar(s[j]) {
				j++
			}
			if j == 0 {
				return nil, s, fmt.Errorf("expected a name after .")
			}
			steps = append(steps, pathStep{kind: "child", name: s[:j]})
			s = s[j:]
		case s[0] == '[':
			st, rest, err := parseBracket(s[1:])
			if err != nil {
				return nil, rest, err
			}
			steps = append(steps, st)
			s = rest
		default:
			if inFilter {
				return steps, s, nil
			}
			return nil, s, fmt.Errorf("unexpected %q", s)
		}
	}
	return steps, "", nil
}

func parseBracket(s string) (pathStep, string, error) {
	s = strings.TrimLeft(s, " ")
	closeAt := func(rest string) (string, error) {
		rest = strings.TrimLeft(rest, " ")
		if !strings.HasPrefix(rest, "]") {
			return rest, fmt.Errorf("missing ]")
		}
		return rest[1:], nil
	}
	switch {
	case strings.HasPrefix(s, "*"):
		rest, err := closeAt(s[1:])
		return pathStep{kind: "wild"}, rest, err
	case strings.HasPrefix(s, "'") || strings.HasPrefix(s, `"`):
		q := s[0]
		end := strings.IndexByte(s[1:], q)
		if end < 0 {
			return pathStep{}, s, fmt.Errorf("unterminated string")
		}
		rest, err := closeAt(s[2+end:])
		return pathStep{kind: "child", name: s[1 : 1+end]}, rest, err
	case strings.HasPrefix(s, "?("):
		body := strings.TrimLeft(s[2:], " ")
		if !strings.HasPrefix(body, "@") {
			return pathStep{}, s, fmt.Errorf("filters start with @")
		}
		rel, rest, err := parseSteps(body[1:], true)
		if err != nil {
			return pathStep{}, rest, err
		}
		st := pathStep{kind: "filter", filterRel: rel}
		rest = strings.TrimLeft(rest, " ")
		for _, op := range []string{"==", "!=", "<=", ">=", "<", ">"} {
			if strings.HasPrefix(rest, op) {
				st.filterOp = op
				rest = strings.TrimLeft(rest[len(op):], " ")
				val, r2, err := parseLiteral(rest)
				if err != nil {
					return pathStep{}, rest, err
				}
				st.filterVal, rest = val, r2
				break
			}
		}
		rest = strings.TrimLeft(rest, " ")
		if !strings.HasPrefix(rest, ")") {
			return pathStep{}, rest, fmt.Errorf("missing ) in filter")
		}
		rest, err = closeAt(rest[1:])
		return st, rest, err
	}
	// number or slice
	end := strings.IndexByte(s, ']')
	if end < 0 {
		return pathStep{}, s, fmt.Errorf("missing ]")
	}
	inner, rest := strings.TrimSpace(s[:end]), s[end+1:]
	if a, b, ok := strings.Cut(inner, ":"); ok {
		st := pathStep{kind: "slice"}
		if a = strings.TrimSpace(a); a != "" {
			n, err := strconv.Atoi(a)
			if err != nil {
				return pathStep{}, s, fmt.Errorf("bad slice start %q", a)
			}
			st.from, st.hasFrom = n, true
		}
		if b = strings.TrimSpace(b); b != "" {
			n, err := strconv.Atoi(b)
			if err != nil {
				return pathStep{}, s, fmt.Errorf("bad slice end %q", b)
			}
			st.to, st.hasTo = n, true
		}
		return st, rest, nil
	}
	n, err := strconv.Atoi(inner)
	if err != nil {
		return pathStep{}, s, fmt.Errorf("bad index %q", inner)
	}
	return pathStep{kind: "index", idx: n}, rest, nil
}

func parseLiteral(s string) (*jnode, string, error) {
	switch {
	case strings.HasPrefix(s, "'") || strings.HasPrefix(s, `"`):
		end := strings.IndexByte(s[1:], s[0])
		if end < 0 {
			return nil, s, fmt.Errorf("unterminated string")
		}
		return &jnode{kind: 's', str: s[1 : 1+end]}, s[2+end:], nil
	case strings.HasPrefix(s, "true"):
		return &jnode{kind: 'b', str: "true"}, s[4:], nil
	case strings.HasPrefix(s, "false"):
		return &jnode{kind: 'b', str: "false"}, s[5:], nil
	case strings.HasPrefix(s, "null"):
		return &jnode{kind: 'z'}, s[4:], nil
	}
	j := 0
	for j < len(s) && strings.IndexByte("0123456789.eE+-", s[j]) >= 0 {
		j++
	}
	if _, err := strconv.ParseFloat(s[:j], 64); j == 0 || err != nil {
		return nil, s, fmt.Errorf("expected a value in filter")
	}
	return &jnode{kind: 'n', str: s[:j]}, s[j:], nil
}

// --- evaluation -------------------------------------------------------------

func (p *jsonPath) eval(root *jnode) []*jnode {
	return evalSteps([]*jnode{root}, p.steps)
}

func evalSteps(nodes []*jnode, steps []pathStep) []*jnode {
	for _, st := range steps {
		var next []*jnode
		for _, n := range nodes {
			next = append(next, applyStep(n, st)...)
		}
		nodes = next
	}
	return nodes
}

func childNamed(n *jnode, name string) *jnode {
	if n.kind == 'o' {
		for i, k := range n.keys {
			if k == name {
				return n.vals[i]
			}
		}
	}
	return nil
}

func applyStep(n *jnode, st pathStep) []*jnode {
	switch st.kind {
	case "child":
		if c := childNamed(n, st.name); c != nil {
			return []*jnode{c}
		}
	case "index":
		if n.kind == 'a' {
			i := st.idx
			if i < 0 {
				i += len(n.vals)
			}
			if i >= 0 && i < len(n.vals) {
				return []*jnode{n.vals[i]}
			}
		}
	case "slice":
		if n.kind != 'a' {
			return nil
		}
		l := len(n.vals)
		norm := func(i int) int {
			if i < 0 {
				i += l
			}
			return min(max(i, 0), l)
		}
		from, to := 0, l
		if st.hasFrom {
			from = norm(st.from)
		}
		if st.hasTo {
			to = norm(st.to)
		}
		if from < to {
			return append([]*jnode(nil), n.vals[from:to]...)
		}
	case "wild":
		if n.kind == 'o' || n.kind == 'a' {
			return append([]*jnode(nil), n.vals...)
		}
	case "recurse":
		var out []*jnode
		var walk func(x *jnode)
		walk = func(x *jnode) {
			if st.name == "" {
				if x != n {
					out = append(out, x)
				}
			} else if c := childNamed(x, st.name); c != nil {
				out = append(out, c)
			}
			for _, v := range x.vals {
				walk(v)
			}
		}
		walk(n)
		return out
	case "filter":
		if n.kind != 'o' && n.kind != 'a' {
			return nil
		}
		var out []*jnode
		for _, item := range n.vals {
			got := evalSteps([]*jnode{item}, st.filterRel)
			if len(got) == 0 {
				continue
			}
			if st.filterOp == "" || compareNodes(got[0], st.filterOp, st.filterVal) {
				out = append(out, item)
			}
		}
		return out
	}
	return nil
}

func compareNodes(a *jnode, op string, b *jnode) bool {
	if a.kind == 'n' && b.kind == 'n' {
		x, err1 := strconv.ParseFloat(a.str, 64)
		y, err2 := strconv.ParseFloat(b.str, 64)
		if err1 != nil || err2 != nil {
			return false
		}
		switch op {
		case "==":
			return x == y
		case "!=":
			return x != y
		case "<":
			return x < y
		case "<=":
			return x <= y
		case ">":
			return x > y
		case ">=":
			return x >= y
		}
		return false
	}
	same := a.kind == b.kind && a.str == b.str
	switch op {
	case "==":
		return same
	case "!=":
		return !same
	}
	if a.kind == 's' && b.kind == 's' {
		switch op {
		case "<":
			return a.str < b.str
		case "<=":
			return a.str <= b.str
		case ">":
			return a.str > b.str
		case ">=":
			return a.str >= b.str
		}
	}
	return false
}

// filterJSON applies expr to the JSON text and returns the result, pretty
// printed: the value itself for a definite path, otherwise an array of matches.
func filterJSON(body, expr string) (string, int, error) {
	p, err := parseJSONPath(expr)
	if err != nil {
		return "", 0, err
	}
	root, err := parseOrderedJSON(body)
	if err != nil {
		return "", 0, fmt.Errorf("the response is not valid JSON")
	}
	res := p.eval(root)
	if p.definite {
		if len(res) == 0 {
			return "", 0, fmt.Errorf("no match")
		}
		return prettyNode(res[0]), 1, nil
	}
	return prettyNode(&jnode{kind: 'a', vals: res}), len(res), nil
}
