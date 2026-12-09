// 文件说明：access_expr_test.go — 行级表达式模型、回退与 owner 预览测试
package collection

import (
	"errors"
	"testing"
)

func TestAccessRuleExpressionValidation(t *testing.T) {
	valid := AccessRule{Mode: AccessOwnerRead, Rules: AccessRuleExpressions{
		AccessOpList:   `status = "published" || owner_id = @request.auth.id`,
		AccessOpCreate: `@request.auth.role = "user"`,
	}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []AccessRule{
		{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpList: `owner_id = @collection.other.id`}},
		{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpView: `owner_id = @request.body.owner_id`}},
		{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpList: `owner_id = @request.header.x`}},
		{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpCreate: `@request.auth.id = "user:1" && owner_id = "forged"`}},
		{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpDelete: `owner_id = "x"; DELETE`}},
	} {
		if err := rule.Validate(); !errors.Is(err, ErrAccessRuleInvalid) {
			t.Fatalf("invalid rule accepted: %+v err=%v", rule.Rules, err)
		}
	}
}

func TestAccessRuleOperationFallbackAndOwnerBinding(t *testing.T) {
	rule := AccessRule{Mode: AccessOwnerRead, OwnerField: "user_id", Rules: AccessRuleExpressions{
		AccessOpList: `status = "published"`,
		AccessOpView: `user_id = @request.auth.id`,
	}}
	if rule.RestrictsReadOp(AccessOpList) {
		t.Fatal("a public list expression without auth.id is not an owner restriction")
	}
	if !rule.RestrictsReadOp(AccessOpView) {
		t.Fatal("view expression must use auth.id")
	}
	if !rule.RestrictsReadOp(AccessOp("missing")) || rule.RestrictsWriteOp(AccessOpUpdate) {
		t.Fatal("missing expressions must fall back to owner_read")
	}
	roleOnly := AccessRule{Mode: AccessOff, Rules: AccessRuleExpressions{AccessOpCreate: `@request.auth.role = "enduser"`}}
	if roleOnly.RestrictsWriteOp(AccessOpCreate) {
		t.Fatal("role-only expression must not satisfy the end-user owner requirement")
	}
}

func TestExpressionRulesStampAndPreserveOwner(t *testing.T) {
	rule := AccessRule{Mode: AccessOff, OwnerField: "owner_id", Rules: AccessRuleExpressions{
		AccessOpList: `owner_id = @request.auth.id`,
	}}
	doc := map[string]any{"owner_id": "user:other"}
	rule.StampOwner(doc, "user:self", false)
	if doc["owner_id"] != "user:self" {
		t.Fatalf("expression-only rule must stamp owner: %+v", doc)
	}
	rule.PreserveOwner(doc, map[string]any{"owner_id": "user:self"}, false)
	if doc["owner_id"] != "user:self" {
		t.Fatalf("owner must be preserved: %+v", doc)
	}
}

func TestOwnerExpressionPreview(t *testing.T) {
	write := SortedExpressionOps(AccessOwnerWrite, "account_id")
	if len(write) != len(AccessOps) {
		t.Fatalf("preview must cover all operations: %+v", write)
	}
	for _, item := range write {
		if !item.Restricted || item.Expression != "account_id = @request.auth.id" {
			t.Fatalf("unexpected owner_write preview: %+v", item)
		}
	}
	read := SortedExpressionOps(AccessOwnerRead, "owner_id")
	for _, item := range read {
		want := item.Op == AccessOpList || item.Op == AccessOpView
		if item.Restricted != want {
			t.Fatalf("unexpected owner_read preview: %+v", item)
		}
	}
}
