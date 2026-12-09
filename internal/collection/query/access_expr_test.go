package query

import (
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/collection"
)

func sqliteDialect(t *testing.T) godatabase.Dialect {
	t.Helper()
	dialect, err := godatabase.DialectFor(godatabase.EngineSQLite)
	if err != nil {
		t.Fatal(err)
	}
	return dialect
}

func accessTestSchema() *collection.Collection {
	return &collection.Collection{Name: "posts", Fields: []collection.Field{
		{Name: "owner_id", Type: "text"},
		{Name: "status", Type: "text"},
		{Name: "views", Type: "number"},
	}}
}

func TestCompileAccessExpressionOwnerEqualsSubject(t *testing.T) {
	cond, err := CompileAccessExpression(`owner_id = @request.auth.id`, collection.AccessSubject{ID: "user:1"}, accessTestSchema(), sqliteDialect(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(cond.Args) != 1 || cond.Args[0] != "user:1" {
		t.Fatalf("want subject arg, got %+v", cond.Args)
	}
	if !strings.Contains(cond.SQL, "owner_id") {
		t.Fatalf("sql must reference owner_id: %s", cond.SQL)
	}
}

func TestCompileAccessExpressionOrKeepsArgOrder(t *testing.T) {
	cond, err := CompileAccessExpression(`status = "published" || owner_id = @request.auth.id`, collection.AccessSubject{ID: "enduser:9"}, accessTestSchema(), sqliteDialect(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(cond.Args) != 2 || cond.Args[0] != "published" || cond.Args[1] != "enduser:9" {
		t.Fatalf("args must follow expression order, got %+v", cond.Args)
	}
}

func TestCompileAccessExpressionRoleBinding(t *testing.T) {
	cond, err := CompileAccessExpression(`@request.auth.role = "admin" || owner_id = @request.auth.id`, collection.AccessSubject{ID: "user:2", Role: "admin"}, accessTestSchema(), sqliteDialect(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(cond.Args) != 3 || cond.Args[0] != "admin" || cond.Args[1] != "admin" || cond.Args[2] != "user:2" {
		t.Fatalf("unexpected args: %+v", cond.Args)
	}
}

func TestCompileAccessExpressionRejectsUnknownField(t *testing.T) {
	if _, err := CompileAccessExpression(`nope = @request.auth.id`, collection.AccessSubject{ID: "user:1"}, accessTestSchema(), sqliteDialect(t)); err == nil {
		t.Fatal("unknown field must fail")
	}
}

func TestCompileAccessExpressionRequiresSchema(t *testing.T) {
	if _, err := CompileAccessExpression(`status = "published"`, collection.AccessSubject{}, nil, sqliteDialect(t)); err == nil {
		t.Fatal("schema-less expression must fail closed")
	}
}

func TestAccessExpressionFailsClosedWithoutSubject(t *testing.T) {
	if _, err := CompileAccessExpression(`status = "published"`, collection.AccessSubject{}, accessTestSchema(), sqliteDialect(t)); err == nil {
		t.Fatal("expression without an authenticated subject must fail closed")
	}
	if _, err := CompileAccessExpression(`owner_id = @request.auth.id`, collection.AccessSubject{Role: "user"}, accessTestSchema(), sqliteDialect(t)); err == nil {
		t.Fatal("missing auth.id must fail closed")
	}
	if _, err := EvaluateAccessSubjectExpression(`@request.auth.role = "user"`, collection.AccessSubject{}); err == nil {
		t.Fatal("create expression without a subject must fail closed")
	}
}

func TestEvaluateCreateRejectsDocumentField(t *testing.T) {
	subject := collection.AccessSubject{ID: "user:1", Role: "user"}
	if _, err := EvaluateAccessSubjectExpression(`@request.auth.id = "user:1" && owner_id = "user:2"`, subject); err == nil {
		t.Fatal("create expression must reject document fields")
	}
	allowed, err := EvaluateAccessSubjectExpression(`@request.auth.id = "user:1" && @request.auth.role = "user"`, subject)
	if err != nil || !allowed {
		t.Fatalf("subject-only create expression failed: allowed=%v err=%v", allowed, err)
	}
}
