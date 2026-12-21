// 文件说明：property_test.go — SQL 守卫的确定性语法变异属性测试
//
// 用法：GOWORK=off go test -race ./sqlguard；深套件加 -tags=proptest_deep。
package sqlguard

import (
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase/internal/testutil/proptest"
)

func TestSQLGuardProperties(t *testing.T) {
	proptest.Check(t, 0, 0, func(t *testing.T, r *proptest.Rand) bool {
		prefixes := []string{"", " ", "\n\t", "/* comment */", "-- comment\n", "/* outer /* nested */ */"}
		prefix := prefixes[r.Intn(len(prefixes))]
		valid := []string{
			"SELECT 001", "SELECT 1", "WITH x AS (SELECT 1 AS n) SELECT n FROM x",
			`SELECT * EXCLUDE (password) FROM users`, `SELECT "id" AS "user id" FROM users`,
		}
		query := prefix + valid[r.Intn(len(valid))]
		if err := Validate(query, ReadOnly); err != nil {
			t.Logf("有效只读变异被拒绝: %q: %v", query, err)
			return false
		}

		writes := []string{"INSERT INTO t VALUES (1)", "UPDATE t SET x=1", "DELETE FROM t", "CREATE TABLE t(x INT)", "WITH x AS (SELECT 1) INSERT INTO t SELECT 1"}
		write := prefix + writes[r.Intn(len(writes))]
		if err := Validate(write, ReadOnly); err != ErrWriteInReadOnly {
			t.Logf("写入变异未拒绝: %q: %v", write, err)
			return false
		}
		for _, denied := range []string{"PRAGMA journal_mode=WAL", "COPY t TO 'x'", "CALL f()"} {
			if err := Validate(prefix+denied, WriteAllowed); err != ErrSQLNotAllowed {
				t.Logf("管理语句未拒绝: %q: %v", denied, err)
				return false
			}
		}

		multi := query + "; " + write
		if err := Validate(multi, ReadOnly); err != ErrMultipleStatements {
			t.Logf("多语句未拒绝: %q: %v", multi, err)
			return false
		}
		position := r.Intn(len(query) + 1)
		withNUL := query[:position] + "\x00" + query[position:]
		if err := Validate(withNUL, ReadOnly); err != ErrNulChar {
			t.Logf("NUL 未拒绝: %q: %v", withNUL, err)
			return false
		}
		if err := Validate(query+"; /* trailing */", ReadOnly); err != nil {
			t.Logf("尾分号与注释误报多语句: %v", err)
			return false
		}
		return true
	})
}

func TestSQLGuardRejectErrorIdentity(t *testing.T) {
	for _, test := range []struct {
		query string
		want  error
	}{{"SELECT 1; SELECT 2", ErrMultipleStatements}, {"SELECT\x001", ErrNulChar}, {"  -- x", ErrEmptySQL}} {
		if err := Validate(test.query, ReadOnly); err != test.want {
			t.Fatalf("Validate(%q) = %v，want %v", test.query, err, test.want)
		}
	}
	if !strings.Contains(ErrMultipleStatements.Error(), "multiple") {
		t.Fatal("错误文案回归")
	}
}
