package security

import (
	"fmt"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"

	"github.com/google/cel-go/cel"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

// CheckDocFields refuses an expression that names a document field outside
// fields (DocFields of the rule's entity), reads doc as a whole or by a
// computed key. At run time such a field is missing, and a rule failing to
// evaluate denies (fail-closed), so the mistake must surface when it is saved.
func (e *PolicyEngine) CheckDocFields(expression string, fields map[string]bool) error {
	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return apperror.NewValidation(fmt.Sprintf("invalid CEL expression: %s", issues.Err())).WithDetail("field", "expression")
	}
	checked, err := cel.AstToCheckedExpr(ast)
	if err != nil {
		return apperror.NewValidation(fmt.Sprintf("invalid CEL expression: %s", err)).WithDetail("field", "expression")
	}
	used := map[string]bool{}
	if err := availableExpression(checked.GetExpr(), fields, used); err != nil {
		for _, name := range slices.Sorted(maps.Keys(used)) {
			if !fields[name] {
				return apperror.NewValidation(fmt.Sprintf("unknown document field doc.%s: rules name fields by their API (JSON) names", name)).
					WithDetail("field", "expression").WithDetail("docField", name)
			}
		}
		return apperror.NewValidation(fmt.Sprintf("invalid CEL expression: %s", err)).WithDetail("field", "expression")
	}
	return nil
}

// CheckProjection also records fields required to evaluate the read rules.
func (e *PolicyEngine) CheckProjection(rules []PolicyRule, available, used map[string]bool) error {
	for _, rule := range filterAndSort(rules, "read") {
		ast, issues := e.env.Compile(rule.GetExpression())
		if issues != nil && issues.Err() != nil {
			return issues.Err()
		}
		checked, err := cel.AstToCheckedExpr(ast)
		if err != nil {
			return err
		}
		if err := availableExpression(checked.GetExpr(), available, used); err != nil {
			return err
		}
	}
	return nil
}

func availableExpression(node *exprpb.Expr, fields, used map[string]bool) error {
	if node == nil {
		return nil
	}
	switch v := node.ExprKind.(type) {
	case *exprpb.Expr_IdentExpr:
		if v.IdentExpr.Name == "doc" {
			return fmt.Errorf("policy requires the complete document")
		}
	case *exprpb.Expr_SelectExpr:
		if v.SelectExpr.Operand.GetIdentExpr().GetName() == "doc" {
			if used != nil {
				used[v.SelectExpr.Field] = true
			}
			if !fields[v.SelectExpr.Field] {
				return fmt.Errorf("policy field %s is unavailable", v.SelectExpr.Field)
			}
			return nil
		}
		return availableExpression(v.SelectExpr.Operand, fields, used)
	case *exprpb.Expr_CallExpr:
		call := v.CallExpr
		if call.Function == "_[_]" && len(call.Args) == 2 && call.Args[0].GetIdentExpr().GetName() == "doc" {
			name := call.Args[1].GetConstExpr().GetStringValue()
			if used != nil {
				used[name] = true
			}
			if name == "" || !fields[name] {
				return fmt.Errorf("dynamic or unavailable policy field")
			}
			return nil
		}
		if err := availableExpression(call.Target, fields, used); err != nil {
			return err
		}
		for _, arg := range call.Args {
			if err := availableExpression(arg, fields, used); err != nil {
				return err
			}
		}
	case *exprpb.Expr_ListExpr:
		for _, item := range v.ListExpr.Elements {
			if err := availableExpression(item, fields, used); err != nil {
				return err
			}
		}
	case *exprpb.Expr_StructExpr:
		for _, entry := range v.StructExpr.Entries {
			if err := availableExpression(entry.GetMapKey(), fields, used); err != nil {
				return err
			}
			if err := availableExpression(entry.Value, fields, used); err != nil {
				return err
			}
		}
	case *exprpb.Expr_ComprehensionExpr:
		c := v.ComprehensionExpr
		for _, part := range []*exprpb.Expr{c.IterRange, c.AccuInit, c.LoopCondition, c.LoopStep, c.Result} {
			if err := availableExpression(part, fields, used); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReadRuleColumns uses the same JSON field vocabulary as CEL evaluation.
// Unavailable inputs cannot be silently replaced with a model's zero values.
func ReadRuleColumns[T any](engine *PolicyEngine, rules []PolicyRule, model T) ([]string, bool) {
	t := docType(model)
	if t == nil {
		return nil, false
	}
	fields := globalFieldCache.getFields(t)
	available := make(map[string]bool, len(fields))
	for _, field := range fields {
		if field.DBName != "" && field.JSONName != "" {
			available[field.JSONName] = true
		}
	}
	used := map[string]bool{}
	if engine.CheckProjection(rules, available, used) != nil {
		return nil, false
	}
	columns := []string{"id"}
	for _, field := range fields {
		if used[field.JSONName] && field.DBName != "id" {
			columns = append(columns, field.DBName)
		}
	}
	return columns, true
}
