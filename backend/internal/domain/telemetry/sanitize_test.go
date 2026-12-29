package telemetry

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeStatementRemovesLiterals(t *testing.T) {
	cases := []struct {
		name, system, in, want string
	}{
		{"string and number", "postgresql", "SELECT * FROM users WHERE email='a@b.test' AND age > 41", "SELECT * FROM users WHERE email=? AND age > ?"},
		{"doubled quote", "postgresql", "SELECT 'it''s secret'", "SELECT ?"},
		{"double quoted", "mysql", `SELECT * FROM t WHERE a="secret"`, "SELECT * FROM t WHERE a=?"},
		{"escaped backslash pair", "mysql", `SELECT 'a\\' , 'b'`, "SELECT ? , ?"},
		{"hex binary and prefixed", "microsoft.sql_server", "SELECT 0xDEADBEEF, x'1F', N'name', 1.5e+10", "SELECT ?, x?, N?, ?"},
		{"leading dot number", "sqlite", "SELECT .5", "SELECT ?"},
		{"dollar quoted", "postgresql", "SELECT $$secret$$, $tag$ other 'x' $tag$, $1", "SELECT ?, ?, $1"},
		{"identifiers keep digits", "postgresql", "SELECT col2 FROM table_3", "SELECT col2 FROM table_3"},
		{"block comment", "postgresql", "SELECT /* user=secret */ 1", "SELECT ? "},
		{"line comment", "postgresql", "SELECT a -- token abc\nFROM t", "SELECT a \nFROM t"},
		{"mysql hash comment", "mysql", "SELECT a # token abc\nFROM t", "SELECT a \nFROM t"},
		{"mysql double minus without space", "mysql", "SELECT 1--2", "SELECT ?--?"},
		{"backtick identifier", "mysql", "SELECT `order` FROM t", "SELECT `order` FROM t"},
		{"account statement without secret words", "postgresql", "UPDATE users SET password = 'hunter2'", "UPDATE users SET password = ?"},
		{"bracket names", "mssql", "SELECT [a'] FROM t WHERE x='hunter2' AND [b'] = 1", "SELECT [a'] FROM t WHERE x=? AND [b'] = ?"},
		{"escaped bracket", "mssql", "SELECT [a]]'] FROM t WHERE x='hunter2'", "SELECT [a]]'] FROM t WHERE x=?"},
		{"clickhouse hash comment", "clickhouse", "SELECT 1 # don't\nFROM t WHERE k='hunter2' # can't", "SELECT ? FROM t WHERE k=?"},
		{"snowflake slash comment", "snowflake", "SELECT 1 // don't\nFROM t WHERE k='hunter2' // can't", "SELECT ? FROM t WHERE k=?"},
		{"windows line ending", "postgresql", "SELECT a -- x\r\n, 'hunter2'", "SELECT a , ?"},
		{"unicode space before number", "mssql", "SELECT * FROM t WHERE pin =\u00a0123456", "SELECT * FROM t WHERE pin = ?"},
		{"non ascii dollar tag", "postgresql", "SELECT $é$my secret$é$", "SELECT ?"},
		{"money is not a placeholder", "mssql", "SELECT $4111", "SELECT $?"},
		{"dollar inside a name", "oracle", "SELECT * FROM v$session WHERE a='hunter2'", "SELECT * FROM v$session WHERE a=?"},
		{"sqlite has no escaped bracket", "sqlite", "SELECT [a]], 'hunter2']", "SELECT [a]], ?]"},
		{"column named password", "postgresql", "SELECT password FROM users WHERE id=7", "SELECT password FROM users WHERE id=?"},
		{"output format without data", "clickhouse", "SELECT a FROM t FORMAT JSON", "SELECT a FROM t FORMAT JSON"},
		{"copy without data", "postgresql", "COPY users (name) FROM STDIN;", "COPY users (name) FROM STDIN;"},
		{"column named format", "clickhouse", "INSERT INTO t (id, format) VALUES (1, 'x')", "INSERT INTO t (id, format) VALUES (?, ?)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := SanitizeStatement(tc.system, tc.in)
			want := strings.Join(strings.Fields(tc.want), " ")
			if !ok || strings.Join(strings.Fields(got), " ") != want {
				t.Fatalf("got %q ok=%t want %q", got, ok, tc.want)
			}
		})
	}
}

func TestSanitizeStatementDiscards(t *testing.T) {
	cases := []struct{ name, system, in string }{
		{"unknown system", "", "SELECT 1"},
		{"redis", "redis", "AUTH hunter2"},
		{"mongodb", "mongodb", `{"password":"hunter2"}`},
		{"unterminated string", "postgresql", "SELECT 'hunter2"},
		{"unterminated comment", "postgresql", "SELECT 1 /* hunter2"},
		{"unterminated dollar", "postgresql", "SELECT $$hunter2"},
		{"unterminated backtick", "mysql", "SELECT `hunter2"},
		{"ambiguous escape", "mysql", `SELECT 'a\' , 'hunter2'`},
		{"nested comment", "postgresql", "SELECT /* /* */ hunter2 */ 1"},
		{"oracle q quote", "oracle", "SELECT q'{a'hunter2}' FROM dual"},
		{"unquoted password", "oracle", "CREATE USER app IDENTIFIED BY hunter2"},
		{"set password", "mysql", "SET PASSWORD = hunter2"},
		{"account after block comment", "oracle", "/* app */ ALTER USER bob IDENTIFIED BY Hunter2"},
		{"account after line comment", "oracle", "-- x\nALTER USER bob IDENTIFIED BY Hunter2"},
		{"account in a block", "oracle", "BEGIN; ALTER USER bob IDENTIFIED BY Hunter2"},
		{"role password after comment", "postgresql", "/* app */ ALTER USER bob PASSWORD Hunter2"},
		{"set password later", "mysql", "SELECT 1; SET PASSWORD = Hunter2"},
		{"sqlplus connect", "oracle", "CONNECT scott/Hunter2"},
		{"login procedure", "mssql", "EXEC sp_addlogin bob, Hunter2"},
		{"unknown dialect hash", "other_sql", "SELECT 1 # don't\nFROM t WHERE k='hunter2' # can't"},
		{"unknown dialect slashes", "other_sql", "SELECT 1 // don't\nFROM t WHERE k='hunter2' // can't"},
		{"unknown dialect brackets", "other_sql", "SELECT [a'] FROM t WHERE x='hunter2' AND [b'] = 1"},
		{"unterminated bracket", "mssql", "SELECT [hunter2"},
		{"lone carriage return in a comment", "sqlite", "SELECT 1 --\r don't\nFROM t WHERE k='hunter2' --\r can't"},
		{"compound password setting", "postgresql", "ALTER ROLE bob SET app.db_password TO Hunter2"},
		{"system password setting", "postgresql", "ALTER SYSTEM SET ldap_bind_password = Hunter2"},
		{"session password setting", "postgresql", "SET SESSION my.password TO Hunter2"},
		{"password after an update", "postgresql", "UPDATE t SET a=1; SET my.password TO Hunter2"},
		{"procedure password argument", "mssql", "EXEC sp_addlinkedsrvlogin @rmtpassword = Hunter2"},
		{"inline csv data", "clickhouse", "INSERT INTO users FORMAT CSV\nJonathan,Smithers,hunter"},
		{"inline data on the same line", "clickhouse", "INSERT INTO users FORMAT TSV Jonathan"},
		{"copy data", "postgresql", "COPY users (name) FROM STDIN;\nJonathan\n\\."},
		{"copy data without separator", "postgresql", "COPY users FROM stdin\nJonathan"},
		{"inline data after a semicolon line", "clickhouse", "INSERT INTO users FORMAT CSV\n;Jonathan;Smithers"},
		{"inline data after a format name", "clickhouse", "INSERT INTO users FORMAT LineAsString\n;Jonathan Smithers"},
		{"copy data after a carriage return", "postgresql", "COPY users FROM STDIN\rJonathan"},
		{"invalid utf8", "mysql", "SELECT \xff"},
		{"nul byte", "mysql", "SELECT \x00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := SanitizeStatement(tc.system, tc.in); ok {
				t.Fatalf("kept %q", got)
			}
		})
	}
}

func TestSanitizeStatementIsBounded(t *testing.T) {
	got, ok := SanitizeStatement("postgresql", "SELECT "+strings.Repeat("é, ", 2000))
	if !ok || len(got) > MaxStatementBytes || !utf8.ValidString(got) {
		t.Fatalf("len=%d ok=%t", len(got), ok)
	}
}

// US1.11
func TestSanitizeDatabaseAttributesAndSpanName(t *testing.T) {
	attrs, name := SanitizeDatabase(map[string]string{
		"db.system":                    "postgresql",
		"db.statement":                 "SELECT * FROM users WHERE token='hunter2'",
		"db.query.text":                "SELECT 'hunter2'",
		"db.query.parameter.0":         "hunter2",
		"db.operation.parameter.email": "hunter2",
		"db.statement.parameters":      "[hunter2]",
		"db.connection_string":         "Server=x;Password=hunter2",
		"db.operation":                 "SELECT",
		"db.sql.table":                 "users",
		"db.query.summary":             "SELECT users 'hunter2'",
	}, true, "SELECT users WHERE token='hunter2'")
	for key, value := range attrs {
		if strings.Contains(value, "hunter2") {
			t.Fatalf("%s=%q leaks", key, value)
		}
	}
	if name != "SELECT users" || attrs["db.statement"] != "SELECT * FROM users WHERE token=?" {
		t.Fatalf("name=%q attrs=%v", name, attrs)
	}

	attrs, name = SanitizeDatabase(map[string]string{"db.system.name": "redis", "db.query.text": "AUTH hunter2"}, true, "AUTH hunter2")
	if _, kept := attrs["db.query.text"]; kept || name != "redis" {
		t.Fatalf("name=%q attrs=%v", name, attrs)
	}

	attrs, name = SanitizeDatabase(map[string]string{"db.statement": "SELECT 'hunter2'"}, true, "custom")
	if _, kept := attrs["db.statement"]; kept || name != "database" {
		t.Fatalf("statement without a system: name=%q attrs=%v", name, attrs)
	}

	original := map[string]string{"http.route": "/a"}
	attrs, name = SanitizeDatabase(original, true, "GET /a")
	if name != "GET /a" || attrs["http.route"] != "/a" {
		t.Fatalf("non database span changed: %q %v", name, attrs)
	}
	_, body := SanitizeDatabase(map[string]string{"db.system": "mysql"}, false, "log line")
	if body != "log line" {
		t.Fatalf("non span body changed: %q", body)
	}
}

// US1.14
func TestDropProcessCommand(t *testing.T) {
	got := DropProcessCommand(map[string]string{
		"process.command": "java", "process.command_line": "java -Dpassword=hunter2",
		"process.command_args": "[-Dpassword=hunter2]", "process.pid": "1", "service.name": "a",
	})
	if len(got) != 2 || got["process.pid"] != "1" || got["service.name"] != "a" {
		t.Fatalf("attrs=%v", got)
	}
}

func TestSanitizeExceptionMessage(t *testing.T) {
	cases := map[string]string{
		"":                                      "",
		"payment gateway timed out":             "payment gateway timed out",
		"can't connect to host":                 "can't connect to host",
		"it's down and we're retrying":          "it's down and we're retrying",
		// A literal with a type prefix is not a contraction.
		"Incorrect syntax near N'Jonathan', N'Smithers'.": "Incorrect syntax near N?.",
		"b'sekretvalue' is not b'othervalue'":             "b?",
		"mismatch u'Jonathan' != u'Smithers'":             "mismatch u?",
		"value N's', N'Jonathan' rejected":                "value N? rejected",
		"near N't Jonathan', N'Smithers'.":                 "near N?.",
		"value b's Jonathan' != b'x'":                      "value b?",
		"order 4411 failed":                               "order ? failed",
		"no row for 'alice' in users":           "no row for ? in users",
		`bad value "hunter2"`:                   "bad value ?",
		"duplicate key (email)=(bob@x.example)": "duplicate key (email)=?",
		"user bob@x.example not found":          "user ? not found",
		"GET http://u:hunter2@h/p?q=1 failed":   "GET http://? failed",
		"jdbc:postgresql://db:5432/app refused": "jdbc:postgresql://? refused",
		"id=hunter2 missing":                    "id=?",
		`400 Bad Request: "{"customer":"John Smith","card":"4111 1111 1111 1111"}"`: "? Bad Request: ?",
		`400 Bad Request: "{<EOL>  "name" : "Maria Perez"<EOL>}"`:                   "? Bad Request: ?",
		`404 Not Found: "User "John Smith" not found"`:                              "? Not Found: ?",
		"Saving User{name=Maria Perez} failed":                                      "Saving User ?",
		"bad User(first=Maria, last=Perez Gomez, address=12 Calle Sol)":             "bad User(first=?, last=?, address=?)",
		"The duplicate key value is (Maria Perez).":                                 "The duplicate key value is ?.",
		"Failing row contains (1, Maria Perez).":                                    "Failing row contains ?.",
		"'O'Brien' is not valid":                                                    "? is not valid",
		"bad request pass=correct horse battery":                                    "",
		"auth failed: hunter2":                                                      "",
		"passphrase hunter2 wrong":                                                  "",
		"mysql -u root -phunter2 failed":                                            "",
		"Basic dXNlcjpodW50ZXIy was rejected":                                       "",
		"key wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY rejected":                     "key ? rejected",
		"key abcdefgh1234567890abcdefgh":                                            "key ?",
		"first line\nDetail: Key (name)=(Bob)":                                      "first line",
		"password hunter2 rejected":                                                 "",
		"invalid Bearer abc.def":                                                    "",
		"refresh token expired":                                                     "",
		"unterminated 'hunter2":                                                     "",
		"bad \x00 byte":                                                             "",
	}
	for input, want := range cases {
		if got := SanitizeExceptionMessage(input); got != want {
			t.Errorf("%q = %q, want %q", input, got, want)
		}
	}
	if got := SanitizeExceptionMessage(strings.Repeat("é ", 4000)); len(got) > MaxExceptionMessageBytes || !utf8.ValidString(got) {
		t.Errorf("len=%d", len(got))
	}
}

func TestSanitizeStackTraceKeepsFramesOnly(t *testing.T) {
	java := "java.lang.IllegalStateException: secret hunter2\n" +
		"row (name)=(Bob)\n" +
		"\tat demo.apm.Application.pay(Application.java:42)\n" +
		"\tat java.base/java.lang.Thread.run(Thread.java:1583) ~[?:?]\n" +
		"Caused by: java.sql.SQLException: value 'hunter2'\n" +
		"\tat org.h2.Driver.connect(Driver.java)\n" +
		"\t... 12 more\n" +
		"at step password hunter2\n"
	want := "java.lang.IllegalStateException\n" +
		"\tat demo.apm.Application.pay(Application.java:42)\n" +
		"\tat java.base/java.lang.Thread.run(Thread.java:1583) ~[?:?]\n" +
		"Caused by: java.sql.SQLException\n" +
		"\tat org.h2.Driver.connect(Driver.java)\n" +
		"\t... 12 more\n"
	if got := SanitizeStackTrace(java); got != want {
		t.Errorf("java=%q", got)
	}

	golang := "goroutine 7 [running]:\n" +
		"main.(*server).pay(0xc0000123, {0x1, \"hunter2\"})\n" +
		"\t/Users/alice/src/demo/main.go:42 +0x1d\n" +
		"net/http.HandlerFunc.ServeHTTP(...)\n" +
		"\t/usr/local/go/src/net/http/server.go:2220\n" +
		"hunter2.value(x)\n" +
		"panic: hunter2\n"
	want = "goroutine 7 [running]:\n" +
		"main.(*server).pay(...)\n" +
		"\tdemo/main.go:42\n" +
		"net/http.HandlerFunc.ServeHTTP(...)\n" +
		"\thttp/server.go:2220\n"
	if got := SanitizeStackTrace(golang); got != want {
		t.Errorf("go=%q", got)
	}

	long := strings.Repeat("\tat demo.apm.Application.pay(Application.java:42)\n", 400)
	if got := SanitizeStackTrace(long); len(got) > MaxExceptionStackBytes || !strings.HasSuffix(got, ")\n") {
		t.Errorf("len=%d", len(got))
	}
}

func TestSanitizeStackTraceKeepsGeneratedFramesAndTheRootCause(t *testing.T) {
	frames := "\tat demo.A$$SpringCGLIB$$0.run(<generated>)\n" +
		"goroutine 3 [IO wait]:\n" +
		"panic({0x1, 0x2})\n\t/usr/local/go/src/runtime/panic.go:785 +0x1\n"
	want := "\tat demo.A$$SpringCGLIB$$0.run(<generated>)\ngoroutine 3 [IO wait]:\npanic(...)\n\truntime/panic.go:785\n"
	if got := SanitizeStackTrace(frames); got != want {
		t.Errorf("frames=%q", got)
	}

	frame := "\tat demo.apm.Application.pay(Application.java:42)\n"
	root := "Caused by: java.sql.SQLException: hunter2\n\tat org.h2.Driver.connect(Driver.java:1)\n"
	for _, repeat := range []int{400, 4000} { // within and beyond the input bound
		got := SanitizeStackTrace("java.lang.StackOverflowError\n" + strings.Repeat(frame, repeat) + root)
		if len(got) > MaxExceptionStackBytes || !strings.HasPrefix(got, "java.lang.StackOverflowError\n") ||
			!strings.HasSuffix(got, "Caused by: java.sql.SQLException\n\tat org.h2.Driver.connect(Driver.java:1)\n") {
			t.Errorf("repeat=%d len=%d end=%q", repeat, len(got), got[max(len(got)-120, 0):])
		}
	}
}

func TestSanitizeExceptionType(t *testing.T) {
	for input, want := range map[string]string{
		"java.lang.IllegalStateException": "java.lang.IllegalStateException",
		"*errors.errorString":             "*errors.errorString",
		"password is hunter2":             "unknown",
		strings.Repeat("a", 256):          "unknown",
		"":                                "",
	} {
		if got := SanitizeExceptionType(input); got != want {
			t.Errorf("%q = %q", input, got)
		}
	}
}
