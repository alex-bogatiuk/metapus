package diagnostics

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSanitizeQueryPreview(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, give, want string
	}{
		{"literals and spaces", "SELECT *\n  FROM users\tWHERE email = 'a@b.c' AND note = 'it''s ok'", "SELECT * FROM users WHERE email = ? AND note = ?"},
		{"numbers but not names or parameters", "SELECT t1.x2, 42, -1.5e-10, .5, 0xFF, $1 FROM t1 LIMIT 100", "SELECT t1.x2, ?, -?, ?, ?, $1 FROM t1 LIMIT ?"},
		{"comments", "SELECT 1 -- card 4111\n/* a /* b 'c */ secret */ FROM t", "SELECT ? FROM t"},
		{"dollar quotes", "DO $$ secret $$; SELECT $tag$ it's $$ x $tag$, y", "DO ?; SELECT ?, y"},
		{"escaped quotes", `SELECT E'it\'s secret', e'\\', b`, `SELECT ?, ?, b`},
		{"an escaped literal over two lines", "SELECT E'a' -- b\n 'b\\'secret', c", "SELECT ?, c"},
		{"cut in the second line of an escaped literal", "SELECT E'a'\n'b\\'secret", "SELECT ?"},
		{"a plain literal a backslash may go on", `SELECT x, 'b\'secret', y`, "SELECT x, ?…"},
		{"a backslash before doubled quotes", `SELECT 'a\'', 'secret', y`, "SELECT ?…"},
		{"other literals", "SELECT U&'d\\0061t', B'101', X'1F', 1_000, 'a'\n'b'", "SELECT U&?, B?, X?, ?, ? ?"},
		{"dollar quotes with an unusual tag", "SELECT $€$secret$€$, $é1$x$é1$", "SELECT ?, ?"},
		{"a comment mark inside a literal", "SELECT '--', '/*', x", "SELECT ?, ?, x"},
		{"quoted names", `SELECT "a 1 '" FROM "B""2"`, `SELECT "a 1 '" FROM "B""2"`},
		{"a comment that ends with a carriage return", "SELECT x -- it's\r, 'secret\n', y", "SELECT x , ?, y"},
		{"cut inside a literal", "SELECT x, 'leaked tok", "SELECT x, ?"},
		{"cut inside an escaped literal", `SELECT E'leaked\`, "SELECT ?"},
		{"cut inside a comment", "SELECT x /* secret", "SELECT x"},
		{"cut inside dollar quotes", "SELECT $$ secret", "SELECT ?"},
		{"empty", " \n\t ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, SanitizeQueryPreview(tt.give, 500))
		})
	}
	require.Equal(t, "SELECT привет…", SanitizeQueryPreview("SELECT привет_мир FROM t", 14))
}
