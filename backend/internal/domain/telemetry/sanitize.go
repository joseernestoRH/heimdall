package telemetry

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxStatementBytes bounds a stored database statement.
const MaxStatementBytes = 2 << 10

const (
	maxStatementInput = 64 << 10
	maxNamePart       = 128
)

var sqlSystems = map[string]bool{
	"mysql": true, "mariadb": true, "postgresql": true, "mssql": true, "microsoft.sql_server": true,
	"oracle": true, "oracle.db": true, "db2": true, "ibm.db2": true, "sqlite": true, "h2": true,
	"h2database": true, "hsqldb": true, "clickhouse": true, "cockroachdb": true, "redshift": true,
	"aws.redshift": true, "snowflake": true, "trino": true, "hive": true, "derby": true, "other_sql": true,
}

// Comment styles beyond "--" and "/* */".
var (
	hashComments  = map[string]bool{"mysql": true, "mariadb": true, "clickhouse": true}
	slashComments = map[string]bool{"snowflake": true, "h2": true, "h2database": true, "hsqldb": true}
	bracketNames  = map[string]bool{"mssql": true, "microsoft.sql_server": true, "sqlite": true}
	dollarParams  = map[string]bool{"postgresql": true, "cockroachdb": true, "redshift": true, "aws.redshift": true}
)

var statementKeys = []string{"db.query.text", "db.statement", "db.query.summary"}

// DropProcessCommand removes process command lines and arguments, which often
// carry secrets.
func DropProcessCommand(attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs))
	for key, value := range attrs {
		if !strings.HasPrefix(strings.ToLower(key), "process.command") {
			out[key] = value
		}
	}
	return out
}

// SanitizeDatabase applies the storage policy to database attributes and, for a
// database span, rebuilds the span name from operation and collection.
func SanitizeDatabase(attrs map[string]string, span bool, name string) (map[string]string, string) {
	system := strings.ToLower(strings.TrimSpace(firstOf(attrs, "db.system.name", "db.system")))
	out := make(map[string]string, len(attrs))
	for key, value := range attrs {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "db.query.parameter") || strings.HasPrefix(lower, "db.operation.parameter") ||
			lower == "db.statement.parameters" || lower == "db.parameters" || lower == "db.connection_string" {
			continue
		}
		out[key] = value
	}
	for _, key := range statementKeys {
		value, ok := out[key]
		if !ok {
			continue
		}
		if clean, ok := SanitizeStatement(system, value); ok {
			out[key] = clean
		} else {
			delete(out, key)
		}
	}
	if !span || (system == "" && !hasStatement(attrs)) {
		return out, name
	}
	return out, databaseSpanName(out, system)
}

func hasStatement(attrs map[string]string) bool {
	for _, key := range statementKeys {
		if _, ok := attrs[key]; ok {
			return true
		}
	}
	return false
}

func databaseSpanName(attrs map[string]string, system string) string {
	parts := make([]string, 0, 2)
	for _, value := range []string{
		firstOf(attrs, "db.operation.name", "db.operation"),
		firstOf(attrs, "db.collection.name", "db.sql.table", "db.mongodb.collection"),
	} {
		if safeNamePart(value) {
			parts = append(parts, value)
		}
	}
	switch {
	case len(parts) > 0:
		return strings.Join(parts, " ")
	case safeNamePart(system):
		return system
	default:
		return "database"
	}
}

func safeNamePart(value string) bool {
	if value == "" || len(value) > maxNamePart {
		return false
	}
	for i := 0; i < len(value); i++ {
		if c := value[i]; !isWord(c) && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func firstOf(attrs map[string]string, keys ...string) string {
	for _, key := range keys {
		if v := attrs[key]; v != "" {
			return v
		}
	}
	return ""
}

// SanitizeStatement replaces literals with "?" and removes comments from a SQL
// statement. It returns false when the statement cannot be cleaned safely: the
// system is not a known SQL dialect, or the text is ambiguous. It is best effort,
// not a personal data scanner.
func SanitizeStatement(system, statement string) (string, bool) {
	system = strings.ToLower(strings.TrimSpace(system))
	if !sqlSystems[system] || len(statement) > maxStatementInput ||
		!utf8.ValidString(statement) || strings.IndexByte(statement, 0) >= 0 {
		return "", false
	}
	mysql := system == "mysql" || system == "mariadb"
	var out strings.Builder
	for i := 0; i < len(statement); {
		c := statement[i]
		// In a dialect not known well enough, these may start a comment or a
		// quoted name that would shift where literals begin and end.
		if system == "other_sql" && (c == '#' || (c == '/' && next(statement, i) == '/') || (c == '[' && quoteInBrackets(statement[i:]))) {
			return "", false
		}
		switch {
		case c == '[' && bracketNames[system]:
			end, ok := closingBracket(statement, i, system != "sqlite")
			if !ok {
				return "", false
			}
			out.WriteString(statement[i:end])
			i = end
		case c == '\'' || c == '"':
			if oracleQuote(statement, i) {
				return "", false
			}
			end, ok := closingQuote(statement, i)
			if !ok {
				return "", false
			}
			out.WriteByte('?')
			i = end
		case c == '`':
			end := strings.IndexByte(statement[i+1:], '`')
			if end < 0 {
				return "", false
			}
			out.WriteString(statement[i : i+end+2])
			i += end + 2
		case c == '$':
			// "$" inside a name, such as sys$session, does not open a literal.
			if partOfName(statement, i) {
				out.WriteByte(c)
				i++
				continue
			}
			tag, ok := dollarTag(statement[i:])
			if !ok {
				out.WriteByte(c)
				i++
				// PostgreSQL placeholders keep their number; elsewhere "$5" is money.
				for dollarParams[system] && i < len(statement) && isDigit(statement[i]) {
					out.WriteByte(statement[i])
					i++
				}
				continue
			}
			end := strings.Index(statement[i+len(tag):], tag)
			if end < 0 {
				return "", false
			}
			out.WriteByte('?')
			i += 2*len(tag) + end
		case c == '/' && next(statement, i) == '*':
			end := strings.Index(statement[i+2:], "*/")
			if end < 0 || strings.Contains(statement[i+2:i+2+end], "/*") {
				return "", false
			}
			out.WriteByte(' ')
			i += end + 4
		case (c == '-' && next(statement, i) == '-' && (!mysql || spaceAt(statement, i+2))) ||
			(c == '#' && hashComments[system]) || (c == '/' && next(statement, i) == '/' && slashComments[system]):
			newlines := "\r\n"
			if mysql {
				newlines = "\n"
			}
			end := strings.IndexAny(statement[i:], newlines)
			if end < 0 {
				i = len(statement)
				continue
			}
			// Dialects disagree on whether a lone "\r" ends a comment.
			if statement[i+end] == '\r' && next(statement, i+end) != '\n' {
				return "", false
			}
			i += end
		case isDigit(c) || (c == '.' && isDigit(next(statement, i))):
			if partOfName(statement, i) {
				out.WriteByte(c)
				i++
				continue
			}
			i = numberEnd(statement, i)
			out.WriteByte('?')
		case isWord(c):
			for i < len(statement) && isWord(statement[i]) {
				out.WriteByte(statement[i])
				i++
			}
		default:
			out.WriteByte(c)
			i++
		}
	}
	clean := strings.TrimSpace(out.String())
	if declaresSecret(clean) || carriesInlineData(system, clean) {
		return "", false
	}
	return truncateUTF8(clean, MaxStatementBytes), true
}

// Rows written after a statement are not SQL literals, so they cannot be cleaned.
var (
	copyData   = regexp.MustCompile(`(?is)\bfrom\s+stdin\b[^;\r\n]*[;\r\n]\s*\S`)
	formatData = regexp.MustCompile(`(?is)\binsert\b.*\bformat\s+[a-z]\w*(\s+[^\s;]|\s*[^\w\s;]|\r?\n\s*\S)`)
)

func carriesInlineData(system, clean string) bool {
	return copyData.MatchString(clean) ||
		((system == "clickhouse" || system == "other_sql") && formatData.MatchString(clean))
}

// declaresSecret reports account and setting statements, which accept unquoted
// passwords. It reads a statement whose literals and comments are already gone.
func declaresSecret(clean string) bool {
	return slices.ContainsFunc(strings.Split(clean, ";"), statementDeclaresSecret)
}

func statementDeclaresSecret(statement string) bool {
	words := strings.FieldsFunc(strings.ToLower(statement), func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return false
	}
	// "CONNECT user/password" has no keyword to look for.
	if words[0] == "connect" {
		return true
	}
	password, account, update := false, false, false
	for _, word := range words {
		switch {
		case word == "identified", strings.HasPrefix(word, "sp_addlogin"), strings.HasPrefix(word, "sp_password"),
			strings.HasPrefix(word, "sp_addapprole"), strings.HasPrefix(word, "sp_setapprole"):
			return true
		case strings.Contains(word, "password"):
			password = true
		case word == "update":
			update = true
		// "UPDATE t SET password = col" names a column, not a new password.
		case word == "create" || word == "alter" || word == "grant" || word == "exec" || word == "execute" ||
			(word == "set" && !update):
			account = true
		}
	}
	return password && account
}

// partOfName reports whether the byte at i continues an identifier.
func partOfName(s string, i int) bool {
	r, size := utf8.DecodeLastRuneInString(s[:i])
	return size > 0 && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r))
}

// closingBracket returns the index after the [name] that starts at i. Where
// escaped is set, "]]" is a bracket inside the name.
func closingBracket(s string, i int, escaped bool) (int, bool) {
	for j := i + 1; j < len(s); j++ {
		if s[j] != ']' {
			continue
		}
		if escaped && next(s, j) == ']' {
			j++
			continue
		}
		return j + 1, true
	}
	return 0, false
}

func quoteInBrackets(s string) bool {
	end := strings.IndexByte(s, ']')
	return end < 0 || strings.ContainsAny(s[:end], "'\"`")
}

// oracleQuote detects q'[...]' and nq'[...]', whose delimiters can hide quotes.
func oracleQuote(s string, i int) bool {
	if s[i] != '\'' || i == 0 || (s[i-1] != 'q' && s[i-1] != 'Q') {
		return false
	}
	j := i - 2
	if j >= 0 && (s[j] == 'n' || s[j] == 'N') {
		j--
	}
	return j < 0 || !isWord(s[j])
}

// closingQuote returns the index after the literal that starts at i. A quote
// preceded by an odd number of backslashes means something different in each
// dialect, so it is refused.
func closingQuote(s string, i int) (int, bool) {
	quote := s[i]
	backslashes := 0
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			backslashes++
			continue
		case quote:
			if backslashes%2 == 1 {
				return 0, false
			}
			if next(s, j) == quote {
				j++
				break
			}
			return j + 1, true
		}
		backslashes = 0
	}
	return 0, false
}

func dollarTag(s string) (string, bool) {
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == '$':
			return s[:i+1], true
		case (!isWord(c) && c < utf8.RuneSelf) || (i == 1 && isDigit(c)):
			return "", false
		}
	}
	return "", false
}

func numberEnd(s string, i int) int {
	for i < len(s) {
		c := s[i]
		switch {
		case (c == 'e' || c == 'E') && (next(s, i) == '+' || next(s, i) == '-'):
			i += 2
		case isWord(c) || c == '.':
			i++
		default:
			return i
		}
	}
	return i
}

func next(s string, i int) byte {
	if i+1 < len(s) {
		return s[i+1]
	}
	return 0
}

// spaceAt reports whitespace or a control character, which MySQL requires
// after "--".
func spaceAt(s string, i int) bool {
	return i >= len(s) || s[i] <= ' '
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWord(c byte) bool {
	return c == '_' || isDigit(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

// Bounds of stored exception data (NFR-006).
const (
	MaxExceptionsPerSpan     = 16
	MaxExceptionMessageBytes = 1 << 10
	MaxExceptionStackBytes   = 8 << 10
	maxExceptionTypeBytes    = 255
	maxExceptionInput        = 64 << 10
)

var (
	exceptionType = regexp.MustCompile(`^[A-Za-z0-9_$.*/\[\]\-]+$`)

	secretWords = regexp.MustCompile(`(?i)passw|passphrase|\bpass\b|\bpw\b|pwd|secret|token|api[-_ ]?key|\bauth\b|authorization|credential|cookie|private[-_ ]?key|bearer|basic auth|\bbasic\s+[a-z0-9+/=]{8,}|(^|\s)-p\S+|session[-_ ]?id|identified by`)
	urlText     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*)://[^\s'"<>]+`)
	emailText   = regexp.MustCompile(`[^\s@'"(),;:<>\[\]{}=]+@[^\s@'"(),;:<>\[\]{}=]+`)
	// A value can contain spaces, so it runs to the next separator.
	assignment = regexp.MustCompile(`=\s*(\([^)]*\)?|[^,;)\]}]*)`)
	valueList  = regexp.MustCompile(`(?i)\b(values?(?: is)?|contains|entry|row)(\s*:?\s*)\([^)]*\)?`)
	opaqueRun  = regexp.MustCompile(`[A-Za-z0-9+/=_\-]{20,}`)
	numberText = regexp.MustCompile(`\b(0[xX][0-9a-fA-F]+|\d+([.:\-]\d+)*)\b`)

	javaFrame  = regexp.MustCompile(`^\s*at [A-Za-z0-9_$.<>/@\-]+\(([A-Za-z0-9_$\- ]+\.(java|kt|scala|groovy|clj)(:\d+)?|Native Method|Unknown Source|<generated>)\)( ~?\[[A-Za-z0-9_$.:!\-?/]*\])?$`)
	javaCause  = regexp.MustCompile(`^\s*(Caused by|Suppressed): (([A-Za-z_$][A-Za-z0-9_$]*\.)+[A-Za-z0-9_$]+)(:.*)?$`)
	javaHeader = regexp.MustCompile(`^(([A-Za-z_$][A-Za-z0-9_$]*\.)+[A-Za-z0-9_$]*(Exception|Error|Throwable|Failure))(:.*)?$`)
	javaMore   = regexp.MustCompile(`^\s*\.\.\. \d+ (more|common frames omitted)$`)
	goRoutine  = regexp.MustCompile(`^goroutine \d+ \[[A-Za-z0-9 ,()]+\]:$`)
	goFile     = regexp.MustCompile(`^\t(?:[^\t"'=]*/)?([^/\s"'=]+/[^/\s"'=]+\.(?:go|s):\d+)(?: \+0x[0-9a-f]+)?$`)
	goFunc     = regexp.MustCompile(`^((?:created by )?(?:[A-Za-z0-9_.\-]+/)*[A-Za-z0-9_\-]+\.(?:[A-Za-z0-9_.\-]|\(\*?[A-Za-z0-9_\[\].,]+\)|\[[A-Za-z0-9_.,\[\]]*\])+?|panic)(?:\(.*\))?(?: in goroutine \d+)?$`)
)

// SanitizeExceptionType keeps type names and replaces anything else.
func SanitizeExceptionType(name string) string {
	if name == "" || (len(name) <= maxExceptionTypeBytes && exceptionType.MatchString(name)) {
		return name
	}
	return "unknown"
}

// SanitizeExceptionMessage keeps the first line of a message with literals,
// URLs, addresses and values replaced, and drops structured bodies. A message
// that mentions a credential, or that cannot be cleaned, is omitted. It is best
// effort, not a personal data scanner: names in plain text are not detected.
func SanitizeExceptionMessage(message string) string {
	if len(message) > maxExceptionInput || !utf8.ValidString(message) || strings.IndexByte(message, 0) >= 0 {
		return ""
	}
	// Later lines often carry details such as database row values.
	line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	line = strings.TrimSpace(line)
	if secretWords.MatchString(line) {
		return ""
	}
	line = dropStructuredBody(line)
	line = urlText.ReplaceAllString(line, "$1://?")
	line = emailText.ReplaceAllString(line, "?")
	line, ok := replaceQuoted(line)
	if !ok {
		return ""
	}
	line = valueList.ReplaceAllString(line, "$1$2?")
	line = assignment.ReplaceAllString(line, "=?")
	line = opaqueRun.ReplaceAllStringFunc(line, func(run string) string {
		if strings.ContainsAny(run, "0123456789") {
			return "?"
		}
		return run
	})
	line = numberText.ReplaceAllString(line, "?")
	return truncateUTF8(line, MaxExceptionMessageBytes)
}

// dropStructuredBody cuts a JSON body or an object dump, whose values cannot be
// told apart from its names.
func dropStructuredBody(line string) string {
	at := strings.IndexByte(line, '{')
	if eol := strings.Index(line, "<EOL>"); eol >= 0 && (at < 0 || eol < at) {
		at = eol
	}
	if at < 0 {
		return line
	}
	head := strings.TrimRight(line[:at], " \t[")
	head = strings.TrimSuffix(head, `"`) // the quote that wraps a body
	return strings.TrimRight(head, " \t") + " ?"
}

// replaceQuoted replaces from a quote to the last quote of the same kind with
// "?", because clients wrap bodies in quotes without escaping the inner ones.
// The apostrophe of a contraction, as in "can't", is not a quote.
func replaceQuoted(s string) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if (c != '\'' && c != '"' && c != '`') || (c == '\'' && apostrophe(s, i)) {
			out.WriteByte(c)
			i++
			continue
		}
		end := strings.LastIndexByte(s, c)
		for end > i && c == '\'' && apostrophe(s, end) {
			end = strings.LastIndexByte(s[:end], c)
		}
		if end <= i {
			return "", false
		}
		out.WriteByte('?')
		i = end + 1
	}
	return out.String(), true
}

// Other letters on both sides open a literal, as in N'name' or b'bytes'.
// A one-letter prefix is never a contraction, even when the literal starts like one.
func apostrophe(s string, i int) bool {
	before, size := utf8.DecodeLastRuneInString(s[:i])
	if size == 0 || !unicode.IsLetter(before) {
		return false
	}
	if prior, n := utf8.DecodeLastRuneInString(s[:i-size]); n == 0 || !unicode.IsLetter(prior) {
		switch unicode.ToLower(before) {
		case 'n', 'b', 'u', 'x', 'e':
			return false
		}
	}
	after := s[i+1:]
	end := strings.IndexFunc(after, func(r rune) bool { return !unicode.IsLetter(r) })
	if end < 0 {
		end = len(after)
	}
	return contractions[after[:end]]
}

var contractions = map[string]bool{"s": true, "t": true, "d": true, "m": true, "re": true, "ve": true, "ll": true}

// SanitizeStackTrace keeps only recognized Java and Go frame lines and the
// class names of causes. Messages and unknown lines are dropped, and Go
// arguments and leading directories are removed.
func SanitizeStackTrace(stack string) string {
	if !utf8.ValidString(stack) {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(boundStackInput(stack), "\r\n", "\n"), "\n")
	var kept []string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case javaFrame.MatchString(line), javaMore.MatchString(line), goRoutine.MatchString(line):
			kept = append(kept, line)
		case javaCause.MatchString(line):
			match := javaCause.FindStringSubmatch(line)
			kept = append(kept, match[1]+": "+match[2])
		case i == 0 && javaHeader.MatchString(line):
			kept = append(kept, javaHeader.FindStringSubmatch(line)[1])
		case i+1 < len(lines) && goFile.MatchString(lines[i+1]) && goFunc.MatchString(line):
			// A function line counts only when its file line follows.
			i++
			kept = append(kept, goFunc.FindStringSubmatch(line)[1]+"(...)", "\t"+goFile.FindStringSubmatch(lines[i])[1])
		}
	}
	return joinFrames(kept)
}

// boundStackInput keeps the start and the end of a long stack, where Java
// writes the root cause, cut at line breaks.
func boundStackInput(stack string) string {
	if len(stack) <= maxExceptionInput {
		return stack
	}
	head := stack[:maxExceptionInput*3/4]
	tail := stack[len(stack)-maxExceptionInput/4:]
	return head[:strings.LastIndexByte(head, '\n')+1] + tail[strings.IndexByte(tail, '\n')+1:]
}

// joinFrames writes the lines up to MaxExceptionStackBytes, keeping room for
// the last cause.
func joinFrames(lines []string) string {
	total, cause := 0, -1
	for i, line := range lines {
		total += len(line) + 1
		if strings.HasPrefix(line, "Caused by: ") {
			cause = i
		}
	}
	take := func(lines []string, limit int) string {
		var out strings.Builder
		for _, line := range lines {
			if out.Len()+len(line)+1 > limit {
				break
			}
			out.WriteString(line)
			out.WriteByte('\n')
		}
		return out.String()
	}
	if total <= MaxExceptionStackBytes || cause <= 0 {
		return take(lines, MaxExceptionStackBytes)
	}
	end := take(lines[cause:], MaxExceptionStackBytes/4)
	return take(lines[:cause], MaxExceptionStackBytes-len(end)) + end
}
