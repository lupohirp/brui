package bru

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ParseCurl parses a shell curl command (including Chrome DevTools "Copy as
// cURL", Postman/Bruno exports, multiline continuations, and $'...' ANSI-C
// quoting) into a BrunoRequest ready to be saved as a .bru file.
func ParseCurl(raw string) (*BrunoRequest, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty curl command")
	}

	tokens, err := tokenizeCurl(trimmed)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, errors.New("empty curl command")
	}

	// Skip optional leading shell prompt "$" and "curl" / "curl.exe".
	idx := 0
	if tokens[idx] == "$" && idx+1 < len(tokens) {
		idx++
	}
	cmd := strings.ToLower(tokens[idx])
	if cmd == "curl" || cmd == "curl.exe" || strings.HasSuffix(cmd, "/curl") {
		idx++
	}

	req := &BrunoRequest{
		Seq:      1,
		Headers:  []BruHeader{},
		Params:   []BruParam{},
		BodyType: "none",
		AuthType: "none",
	}

	var (
		explicitMethod HttpMethod
		forceGet       bool
		isJSONFlag     bool
		dataParts      []string
		urlEncodedData []string
		formParts      []string
		rawURL         string
	)

	nextVal := func(flag string) (string, error) {
		if idx+1 >= len(tokens) {
			return "", fmt.Errorf("missing value for %s", flag)
		}
		idx++
		return tokens[idx], nil
	}

	addHeader := func(h string) {
		colon := strings.IndexByte(h, ':')
		if colon <= 0 {
			return
		}
		name := strings.TrimSpace(h[:colon])
		val := strings.TrimSpace(h[colon+1:])
		if name == "" {
			return
		}
		if strings.EqualFold(name, "Authorization") {
			if len(val) > 7 && strings.EqualFold(val[:7], "Bearer ") {
				req.AuthType = "bearer"
				req.AuthBearerToken = strings.TrimSpace(val[7:])
				return
			}
		}
		req.Headers = append(req.Headers, BruHeader{Name: name, Value: val, Enabled: true})
	}

	setHeaderIfMissing := func(name, val string) {
		for _, h := range req.Headers {
			if strings.EqualFold(h.Name, name) {
				return
			}
		}
		req.Headers = append(req.Headers, BruHeader{Name: name, Value: val, Enabled: true})
	}

	for ; idx < len(tokens); idx++ {
		tok := tokens[idx]
		if tok == "" {
			continue
		}

		// Handle --flag=value form.
		flag, eqVal, hasEq := tok, "", false
		if strings.HasPrefix(tok, "--") {
			if eq := strings.IndexByte(tok, '='); eq > 0 {
				flag = tok[:eq]
				eqVal = tok[eq+1:]
				hasEq = true
			}
		}

		getVal := func() (string, error) {
			if hasEq {
				return eqVal, nil
			}
			return nextVal(flag)
		}

		// Handle attached short flags like -XPOST, -HAccept:..., -d{...}, -uuser:pass.
		if !strings.HasPrefix(tok, "--") && strings.HasPrefix(tok, "-") && len(tok) > 2 {
			switch tok[:2] {
			case "-X", "-H", "-d", "-u", "-A", "-e", "-b", "-F", "-x", "-o", "-m":
				flag = tok[:2]
				eqVal = tok[2:]
				hasEq = true
			}
		}

		switch flag {
		case "-X", "--request":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			explicitMethod = HttpMethod(strings.ToUpper(strings.TrimSpace(v)))

		case "-I", "--head":
			explicitMethod = MethodHead

		case "-G", "--get":
			forceGet = true

		case "--url":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			rawURL = strings.TrimSpace(v)

		case "-H", "--header":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			addHeader(v)

		case "-A", "--user-agent":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			req.Headers = append(req.Headers, BruHeader{Name: "User-Agent", Value: v, Enabled: true})

		case "-e", "--referer":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			req.Headers = append(req.Headers, BruHeader{Name: "Referer", Value: v, Enabled: true})

		case "-b", "--cookie":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			req.Headers = append(req.Headers, BruHeader{Name: "Cookie", Value: v, Enabled: true})

		case "-u", "--user":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			req.AuthType = "basic"
			if colon := strings.IndexByte(v, ':'); colon >= 0 {
				req.AuthBasicUser = v[:colon]
				req.AuthBasicPassword = v[colon+1:]
			} else {
				req.AuthBasicUser = v
			}

		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			dataParts = append(dataParts, v)

		case "--data-urlencode":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			urlEncodedData = append(urlEncodedData, v)

		case "--json":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			isJSONFlag = true
			dataParts = append(dataParts, v)
			setHeaderIfMissing("Content-Type", "application/json")
			setHeaderIfMissing("Accept", "application/json")

		case "-F", "--form", "--form-string":
			v, err := getVal()
			if err != nil {
				return nil, err
			}
			formParts = append(formParts, v)

		// Common flags taking an argument that we ignore cleanly.
		case "-x", "--proxy", "-U", "--proxy-user", "-o", "--output", "-m", "--max-time",
			"--connect-timeout", "--cacert", "--cert", "--key", "--resolve", "--retry",
			"--retry-delay", "--interface", "--max-redirs", "-w", "--write-out", "-c", "--cookie-jar":
			if !hasEq {
				_, _ = nextVal(flag)
			}

		// Common boolean flags ignored cleanly.
		case "-s", "--silent", "-S", "--show-error", "-L", "--location", "-k", "--insecure",
			"-v", "--verbose", "-i", "--include", "--compressed", "--http1.1", "--http2",
			"--globoff", "-g", "-f", "--fail", "--tlsv1.2", "--tlsv1.3", "--raw", "--no-keepalive",
			"-sS", "-sSL", "-fsSL", "-fLO", "-fsSLk":
			continue

		default:
			if strings.HasPrefix(tok, "-") {
				// Ignore unknown flags; don't mistake them for URLs.
				continue
			}
			if rawURL == "" {
				rawURL = tok
			}
		}
	}

	if rawURL == "" {
		return nil, errors.New("no URL found in curl command")
	}
	req.URL = rawURL

	hasBody := len(dataParts) > 0 || len(urlEncodedData) > 0 || len(formParts) > 0

	// Determine HTTP method.
	switch {
	case forceGet:
		req.Method = MethodGet
	case explicitMethod != "":
		req.Method = explicitMethod
	case hasBody:
		req.Method = MethodPost
	default:
		req.Method = MethodGet
	}

	// If -G/--get was specified with data, append data as query params to URL.
	if forceGet && (len(dataParts) > 0 || len(urlEncodedData) > 0) {
		var qParts []string
		for _, p := range dataParts {
			qParts = append(qParts, p)
		}
		for _, p := range urlEncodedData {
			if eq := strings.IndexByte(p, '='); eq >= 0 {
				qParts = append(qParts, url.QueryEscape(p[:eq])+"="+url.QueryEscape(p[eq+1:]))
			} else {
				qParts = append(qParts, url.QueryEscape(p))
			}
		}
		sep := "?"
		if strings.Contains(req.URL, "?") {
			sep = "&"
		}
		req.URL += sep + strings.Join(qParts, "&")
	} else if hasBody {
		ct := headerValue(req.Headers, "Content-Type")
		ctLower := strings.ToLower(ct)

		switch {
		case len(urlEncodedData) > 0 || strings.Contains(ctLower, "application/x-www-form-urlencoded"):
			req.BodyType = "formUrlEncoded"
			var lines []string
			for _, part := range append(dataParts, urlEncodedData...) {
				for _, pair := range strings.Split(part, "&") {
					if pair == "" {
						continue
					}
					if eq := strings.IndexByte(pair, '='); eq >= 0 {
						k, errK := url.QueryUnescape(pair[:eq])
						if errK != nil {
							k = pair[:eq]
						}
						v, errV := url.QueryUnescape(pair[eq+1:])
						if errV != nil {
							v = pair[eq+1:]
						}
						lines = append(lines, fmt.Sprintf("%s: %s", k, v))
					} else {
						lines = append(lines, pair+":")
					}
				}
			}
			req.BodyContent = strings.Join(lines, "\n")

		case len(formParts) > 0 && len(dataParts) == 0:
			req.BodyType = "formUrlEncoded"
			var lines []string
			for _, fp := range formParts {
				if eq := strings.IndexByte(fp, '='); eq >= 0 {
					lines = append(lines, fmt.Sprintf("%s: %s", fp[:eq], fp[eq+1:]))
				} else {
					lines = append(lines, fp)
				}
			}
			req.BodyContent = strings.Join(lines, "\n")

		default:
			body := strings.Join(dataParts, "&")
			trimmedBody := strings.TrimSpace(body)
			if isJSONFlag || strings.Contains(ctLower, "json") || (len(trimmedBody) > 0 && (trimmedBody[0] == '{' || trimmedBody[0] == '[') && json.Valid([]byte(trimmedBody))) {
				req.BodyType = "json"
				req.BodyContent = prettyJSONIfValid(body)
			} else if strings.Contains(ctLower, "xml") {
				req.BodyType = "xml"
				req.BodyContent = body
			} else {
				req.BodyType = "text"
				req.BodyContent = body
			}
		}
	}

	SyncParamsFromURL(req)
	req.Name = inferRequestNameFromURL(req.Method, req.URL)
	return req, nil
}

func headerValue(headers []BruHeader, name string) string {
	for _, h := range headers {
		if h.Enabled && strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func prettyJSONIfValid(s string) string {
	trimmed := strings.TrimSpace(s)
	if !json.Valid([]byte(trimmed)) {
		return s
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		return s
	}
	return buf.String()
}

func inferRequestNameFromURL(method HttpMethod, rawURL string) string {
	cleaned := rawURL
	if q := strings.IndexByte(cleaned, '?'); q >= 0 {
		cleaned = cleaned[:q]
	}
	u, err := url.Parse(cleaned)
	var candidate string
	if err == nil {
		path := strings.Trim(u.Path, "/")
		if path != "" {
			segs := strings.Split(path, "/")
			if len(segs) > 2 {
				segs = segs[len(segs)-2:]
			}
			candidate = strings.Join(segs, " ")
		} else if u.Host != "" {
			candidate = u.Host
		}
	}
	if candidate == "" {
		candidate = string(method) + " Request"
	}
	candidate = strings.NewReplacer("-", " ", "_", " ").Replace(candidate)
	candidate = strings.Join(strings.Fields(candidate), " ")
	if len(candidate) > 48 {
		candidate = candidate[:48]
	}
	return candidate
}

// tokenizeCurl splits a shell curl command into arguments, supporting POSIX
// single quotes, double quotes, $'...' ANSI-C quotes, and backslash/caret line
// continuations.
func tokenizeCurl(s string) ([]string, error) {
	// Normalize CRLF and strip shell line continuations (\<newline> and ^<newline>).
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\\\n", " ")
	s = strings.ReplaceAll(s, "^\n", " ")

	var tokens []string
	var cur strings.Builder
	hasTok := false

	flush := func() {
		if hasTok {
			tokens = append(tokens, cur.String())
			cur.Reset()
			hasTok = false
		}
	}

	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\n':
			flush()

		case ch == '$' && i+1 < len(s) && s[i+1] == '\'':
			// ANSI-C quoting: $'...'
			hasTok = true
			i += 2
			closed := false
			for i < len(s) {
				c := s[i]
				if c == '\'' {
					closed = true
					break
				}
				if c == '\\' && i+1 < len(s) {
					i++
					esc := s[i]
					switch esc {
					case 'n':
						cur.WriteByte('\n')
					case 'r':
						cur.WriteByte('\r')
					case 't':
						cur.WriteByte('\t')
					case '\\', '\'', '"':
						cur.WriteByte(esc)
					case 'x':
						if i+2 < len(s) {
							if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
								cur.WriteByte(byte(v))
								i += 2
								break
							}
						}
						cur.WriteString(`\x`)
					case 'u':
						if i+4 < len(s) {
							if v, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
								cur.WriteRune(rune(v))
								i += 4
								break
							}
						}
						cur.WriteString(`\u`)
					default:
						cur.WriteByte('\\')
						cur.WriteByte(esc)
					}
					i++
					continue
				}
				cur.WriteByte(c)
				i++
			}
			if !closed {
				return nil, errors.New("unterminated $'...' string")
			}

		case ch == '\'':
			hasTok = true
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\'' {
					closed = true
					break
				}
				cur.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, errors.New("unterminated single-quoted string")
			}

		case ch == '"':
			hasTok = true
			i++
			closed := false
			for i < len(s) {
				c := s[i]
				if c == '"' {
					closed = true
					break
				}
				if c == '\\' && i+1 < len(s) {
					next := s[i+1]
					if next == '"' || next == '\\' || next == '$' || next == '`' {
						cur.WriteByte(next)
						i += 2
						continue
					}
				}
				cur.WriteByte(c)
				i++
			}
			if !closed {
				return nil, errors.New("unterminated double-quoted string")
			}

		case ch == '\\' && i+1 < len(s):
			hasTok = true
			i++
			cur.WriteByte(s[i])

		default:
			hasTok = true
			cur.WriteByte(ch)
		}
	}
	flush()
	return tokens, nil
}

// ExportCurlOptions configures how ExportCurl renders a request.
type ExportCurlOptions struct {
	// ResolveVars interpolates {{variables}} using the active environment and
	// runtime variables. When false, raw {{var}} placeholders are preserved.
	ResolveVars bool
	// OAuthToken, if non-empty and the request uses oauth2 auth with
	// ResolveVars enabled, injects the cached bearer token into the command.
	OAuthToken string
}

// ExportCurl formats req as a POSIX-safe multiline curl command.
func ExportCurl(req *BrunoRequest, coll *BrunoCollection, opts ExportCurlOptions) string {
	if req == nil {
		return ""
	}
	interp := func(s string) string {
		if opts.ResolveVars && coll != nil {
			return Interpolate(s, coll)
		}
		return s
	}

	method := req.Method
	if method == "" {
		method = MethodGet
	}

	var finalURL string
	if opts.ResolveVars && coll != nil {
		finalURL = BuildURL(req, coll)
	} else {
		finalURL = buildRawURL(req)
	}

	lines := []string{
		fmt.Sprintf("curl --request %s \\", method),
		fmt.Sprintf("  --url %s", shellQuote(finalURL)),
	}

	// Merge collection headers (first) + request headers (overriding case-insensitively).
	type hdr struct{ name, val string }
	var merged []hdr
	setHeader := func(name, val string) {
		for i := range merged {
			if strings.EqualFold(merged[i].name, name) {
				merged[i].val = val
				return
			}
		}
		merged = append(merged, hdr{name: name, val: val})
	}
	hasHeader := func(name string) bool {
		for _, h := range merged {
			if strings.EqualFold(h.name, name) {
				return true
			}
		}
		return false
	}

	if coll != nil {
		for _, ch := range coll.CollectionHeaders {
			if ch.Enabled && ch.Name != "" {
				setHeader(ch.Name, interp(ch.Value))
			}
		}
	}
	for _, rh := range req.Headers {
		if rh.Enabled && rh.Name != "" {
			setHeader(rh.Name, interp(rh.Value))
		}
	}

	if req.BodyType == "json" && !hasHeader("Content-Type") {
		setHeader("Content-Type", "application/json")
	}

	// Auth
	effectiveAuth := req.AuthType
	if effectiveAuth == "inherit" && coll != nil {
		effectiveAuth = coll.CollectionAuthType
	}
	var basicAuthArg string
	if !hasHeader("Authorization") {
		switch effectiveAuth {
		case "bearer":
			tok := req.AuthBearerToken
			if tok == "" && coll != nil {
				tok = coll.CollectionAuthBearerToken
			}
			if tok == "" {
				tok = "{{access_token}}"
			}
			if resolved := interp(tok); resolved != "" {
				setHeader("Authorization", "Bearer "+resolved)
			}
		case "basic":
			user := interp(req.AuthBasicUser)
			pass := interp(req.AuthBasicPassword)
			basicAuthArg = user + ":" + pass
		case "oauth2":
			if opts.ResolveVars && opts.OAuthToken != "" {
				prefix := "Bearer"
				if cfg := EffectiveOAuth2(req, coll); cfg != nil && cfg.TokenHeaderPrefix != "" {
					prefix = cfg.TokenHeaderPrefix
				}
				setHeader("Authorization", prefix+" "+opts.OAuthToken)
			}
		}
	}

	for _, h := range merged {
		lines = append(lines, fmt.Sprintf("  --header %s", shellQuote(h.name+": "+h.val)))
	}
	if basicAuthArg != "" {
		lines = append(lines, fmt.Sprintf("  --user %s", shellQuote(basicAuthArg)))
	}

	// Body
	if req.BodyType != "" && req.BodyType != "none" && strings.TrimSpace(req.BodyContent) != "" {
		if req.BodyType == "form-urlencoded" || req.BodyType == "formUrlEncoded" {
			for _, line := range strings.Split(req.BodyContent, "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "~") {
					continue
				}
				var k, v string
				if idx := strings.IndexByte(trimmed, ':'); idx != -1 {
					k = strings.TrimSpace(trimmed[:idx])
					v = strings.TrimSpace(trimmed[idx+1:])
				} else if idx := strings.IndexByte(trimmed, '='); idx != -1 {
					k = strings.TrimSpace(trimmed[:idx])
					v = strings.TrimSpace(trimmed[idx+1:])
				}
				if k != "" {
					lines = append(lines, fmt.Sprintf("  --data-urlencode %s", shellQuote(interp(k)+"="+interp(v))))
				}
			}
		} else {
			body := interp(req.BodyContent)
			lines = append(lines, fmt.Sprintf("  --data %s", shellQuote(body)))
		}
	}

	// Append trailing backslash to every line except the first (already has one) and last.
	for i := 1; i < len(lines)-1; i++ {
		lines[i] += " \\"
	}
	return strings.Join(lines, "\n")
}

// buildRawURL builds the URL with raw {{variables}} preserved and enabled query
// params appended when not already present on the URL.
func buildRawURL(req *BrunoRequest) string {
	raw := req.URL
	var queryParams []BruParam
	for _, p := range req.Params {
		if p.Enabled && p.Type != ParamTypePath && p.Name != "" {
			queryParams = append(queryParams, p)
		}
	}
	if len(queryParams) == 0 {
		return raw
	}
	base := raw
	if q := strings.IndexByte(raw, '?'); q >= 0 {
		base = raw[:q]
	}
	var pairs []string
	for _, p := range queryParams {
		pairs = append(pairs, p.Name+"="+p.Value)
	}
	return base + "?" + strings.Join(pairs, "&")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
