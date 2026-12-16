package security

import (
	"context"
	"fmt"
	"iter"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
)

// PolicyRule is a minimal interface to avoid circular imports with security_profile package.
// The actual PolicyRule struct lives in domain/security_profile.
type PolicyRule interface {
	GetID() string
	GetExpression() string
	GetEffect() string // "deny" or "allow"
	GetPriority() int
	GetEnabled() bool
	MatchesAction(action string) bool
	MatchesEntity(entityName string) bool
}

// PolicyEngine compiles and evaluates CEL expressions for fine-grained authorization.
//
// CEL environment variables available in expressions:
//   - doc:    map of entity fields (json/db tag names → values)
//   - user:   map with {id, email, roles, isAdmin}
//   - action: string — "create", "read", "update", "delete", "post", "unpost"
//   - now:    current timestamp
type PolicyEngine struct {
	env          *cel.Env
	programCache sync.Map // ruleID+expression hash → *cachedProgram
	stopEviction context.CancelFunc
}

type cachedProgram struct {
	program    cel.Program
	expression string    // stored to detect stale cache entries
	createdAt  time.Time // for TTL-based eviction
}

// EvictStale removes cached programs older than maxAge.
// Safe to call concurrently. Intended to be called periodically
// from a background goroutine (e.g., tenant manager's eviction loop).
func (e *PolicyEngine) EvictStale(maxAge time.Duration) {
	threshold := time.Now().Add(-maxAge)
	e.programCache.Range(func(key, value any) bool {
		cp := value.(*cachedProgram)
		if cp.createdAt.Before(threshold) {
			e.programCache.Delete(key)
		}
		return true
	})
}

// Default eviction settings for the background CEL cache cleaner.
const (
	// cacheMaxAge is the TTL for compiled CEL programs. After this duration
	// without re-compilation, the entry is evicted from the cache.
	cacheMaxAge = 1 * time.Hour

	// cacheEvictInterval is the tick interval for the background eviction goroutine.
	cacheEvictInterval = 10 * time.Minute

	_celMaxExpressionCodePoints = 4096
	_celRuntimeCostLimit        = 100000
	_celInterruptCheckFrequency = 100
)

// NewPolicyEngine creates a PolicyEngine with a shared CEL environment
// and starts a background goroutine that periodically evicts stale compiled programs
// from the cache (every 10 min, TTL = 1 hour). Call Stop() for graceful cleanup.
func NewPolicyEngine() (*PolicyEngine, error) {
	env, err := cel.NewEnv(
		cel.ParserExpressionSizeLimit(_celMaxExpressionCodePoints),
		cel.Variable("doc", cel.DynType),
		cel.Variable("user", cel.DynType),
		cel.Variable("action", cel.StringType),
		cel.Variable("now", cel.TimestampType),
	)
	if err != nil {
		return nil, fmt.Errorf("cel: create environment: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	engine := &PolicyEngine{env: env, stopEviction: cancel}

	// Background cache eviction goroutine.
	go engine.evictionLoop(ctx)

	return engine, nil
}

// Stop cancels the background eviction goroutine.
// Must be called during graceful shutdown (or deferred after NewPolicyEngine).
func (e *PolicyEngine) Stop() {
	if e.stopEviction != nil {
		e.stopEviction()
	}
}

// evictionLoop runs periodically to remove stale entries from the program cache.
func (e *PolicyEngine) evictionLoop(ctx context.Context) {
	ticker := time.NewTicker(cacheEvictInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.EvictStale(cacheMaxAge)
		}
	}
}

// Compile validates and compiles a CEL expression.
// Returns nil if valid, an error describing the syntax/type problem otherwise.
// Used at rule-save time to reject invalid expressions early.
func (e *PolicyEngine) Compile(expression string) error {
	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return apperror.NewValidation(fmt.Sprintf("invalid CEL expression: %s", issues.Err())).
			WithDetail("field", "expression")
	}
	// Verify the output type is bool
	if ast.OutputType() != cel.BoolType {
		return apperror.NewValidation(
			fmt.Sprintf("CEL expression must return bool, got %s", ast.OutputType()),
		).WithDetail("field", "expression")
	}
	return nil
}

// Evaluate runs all applicable rules against the entity for the given action.
// Rules are sorted by priority (descending). First matching rule wins.
// Returns nil if allowed, apperror.Forbidden if denied.
func (e *PolicyEngine) Evaluate(ctx context.Context, rules []PolicyRule, action string, entity any) error {
	applicable := filterAndSort(rules, action)
	if len(applicable) == 0 {
		return nil
	}

	activation := e.buildActivation(ctx, action, entity)

	for _, rule := range applicable {
		result, err := e.evalRule(ctx, rule, activation)
		if err != nil {
			// Fail-closed: evaluation error → deny
			return apperror.NewForbidden(
				fmt.Sprintf("policy rule '%s' evaluation error: %v", rule.GetID(), err),
			)
		}
		if !result {
			continue // expression returned false — rule doesn't match
		}
		// Expression returned true — apply effect
		if rule.GetEffect() == "deny" {
			return apperror.NewForbidden(
				fmt.Sprintf("action '%s' denied by policy rule", action),
			).WithDetail("rule_id", rule.GetID())
		}
		if rule.GetEffect() == "allow" {
			return nil // explicitly allowed
		}
	}

	// No rule matched → default allow (RLS/FLS already filtered)
	return nil
}

// EvaluateForList filters a slice of entities, removing those denied by "read" rules.
// Entities that cause evaluation errors are also removed (fail-closed).
// Optimized: user/action/now activation parts and doc map are built once to eliminate O(N) map allocations.
func (e *PolicyEngine) EvaluateForList(ctx context.Context, rules []PolicyRule, entities []any) []any {
	applicable := filterAndSort(rules, "read")
	if len(applicable) == 0 {
		return entities
	}

	// Pre-build the activation parts that are the same for every entity
	userMap := userContextToCELMap(ctx)
	now := time.Now().UTC()

	// Reuse a single map for the entity fields to avoid allocations per iteration
	docMap := make(map[string]any, 100)
	activation := map[string]any{
		"doc":    docMap,
		"user":   userMap,
		"action": "read",
		"now":    now,
	}

	result := make([]any, 0, len(entities))
	for _, ent := range entities {
		entityToCELMapReuse(ent, docMap)
		if e.isAllowedByRules(ctx, applicable, activation) {
			result = append(result, ent)
		}
	}
	return result
}

// isAllowedByRules checks if the activation is allowed by the given sorted rules.
func (e *PolicyEngine) isAllowedByRules(ctx context.Context, rules []PolicyRule, activation map[string]any) bool {
	for _, rule := range rules {
		result, err := e.evalRule(ctx, rule, activation)
		if err != nil {
			return false // fail-closed
		}
		if !result {
			continue
		}
		if rule.GetEffect() == "deny" {
			return false
		}
		if rule.GetEffect() == "allow" {
			return true
		}
	}
	return true // default allow
}

// buildActivation creates the CEL activation map from context and entity.
func (e *PolicyEngine) buildActivation(ctx context.Context, action string, entity any) map[string]any {
	return map[string]any{
		"doc":    entityToCELMap(entity),
		"user":   userContextToCELMap(ctx),
		"action": action,
		"now":    time.Now().UTC(),
	}
}

// evalRule compiles (or retrieves from cache) and evaluates a single rule.
func (e *PolicyEngine) evalRule(ctx context.Context, rule PolicyRule, activation map[string]any) (bool, error) {
	program, err := e.getOrCompile(rule)
	if err != nil {
		return false, err
	}

	out, _, err := program.ContextEval(ctx, activation)
	if err != nil {
		return false, fmt.Errorf("eval: %w", err)
	}

	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("expression returned %T, expected bool", out.Value())
	}
	return b, nil
}

// getOrCompile returns a compiled CEL program, using cache when possible.
func (e *PolicyEngine) getOrCompile(rule PolicyRule) (cel.Program, error) {
	cacheKey := rule.GetID()
	expr := rule.GetExpression()

	if cached, ok := e.programCache.Load(cacheKey); ok {
		cp := cached.(*cachedProgram)
		if cp.expression == expr {
			return cp.program, nil
		}
		// Expression changed — recompile
	}

	ast, issues := e.env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("compile: %w", issues.Err())
	}

	program, err := e.env.Program(
		ast,
		cel.CostLimit(_celRuntimeCostLimit),
		cel.InterruptCheckFrequency(_celInterruptCheckFrequency),
	)
	if err != nil {
		return nil, fmt.Errorf("program: %w", err)
	}

	e.programCache.Store(cacheKey, &cachedProgram{
		program:    program,
		expression: expr,
		createdAt:  time.Now(),
	})

	return program, nil
}

// EvalExpression compiles and evaluates a single CEL expression against the given activation map.
// Used by the CEL sandbox for testing expressions without requiring a full PolicyRule.
// Returns the boolean result or an error.
func (e *PolicyEngine) EvalExpression(expression string, activation map[string]any) (bool, error) {
	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return false, fmt.Errorf("compile: %w", issues.Err())
	}

	program, err := e.env.Program(
		ast,
		cel.CostLimit(_celRuntimeCostLimit),
		cel.InterruptCheckFrequency(_celInterruptCheckFrequency),
	)
	if err != nil {
		return false, fmt.Errorf("program: %w", err)
	}

	evalCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _, err := program.ContextEval(evalCtx, activation)
	if err != nil {
		return false, fmt.Errorf("eval: %w", err)
	}

	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("expression returned %T, expected bool", out.Value())
	}
	return b, nil
}

// InvalidateCache removes a cached program for a rule (e.g., after rule update).
func (e *PolicyEngine) InvalidateCache(ruleID string) {
	e.programCache.Delete(ruleID)
}

// InvalidateAllCache clears the entire program cache.
func (e *PolicyEngine) InvalidateAllCache() {
	e.programCache.Range(func(key, _ any) bool {
		e.programCache.Delete(key)
		return true
	})
}

// --- helpers ---

// filterAndSort returns enabled rules matching the action, sorted by priority DESC.
func filterAndSort(rules []PolicyRule, action string) []PolicyRule {
	var applicable []PolicyRule
	for _, r := range rules {
		if r.GetEnabled() && r.MatchesAction(action) {
			applicable = append(applicable, r)
		}
	}
	sort.Slice(applicable, func(i, j int) bool {
		return applicable[i].GetPriority() > applicable[j].GetPriority()
	})
	return applicable
}

// entityToCELMap names every doc field by its JSON name.
func entityToCELMap(entity any) map[string]any {
	if entity == nil {
		return map[string]any{}
	}
	// Approximate initial capacity
	result := make(map[string]any, 30)
	entityToCELMapReuse(entity, result)
	return result
}

// entityToCELMapReuse populates an existing map, clearing it first, to avoid map allocations.
func entityToCELMapReuse(entity any, result map[string]any) {
	clear(result)
	if entity == nil {
		return
	}
	v := reflect.ValueOf(entity)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	for _, fm := range globalFieldCache.getFields(v.Type()) {
		if key := fm.JSONName; key != "" {
			result[key] = toCELValue(v.FieldByIndex(fm.Index))
		}
	}
}

// DocFields lists the JSON names a rule may use after doc.
func DocFields(model any) map[string]bool {
	fields := map[string]bool{}
	for name := range DocFieldTypes(model) {
		fields[name] = true
	}
	return fields
}

// DocFieldTypes yields the fields of doc in model order.
func DocFieldTypes(model any) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		t := docType(model)
		if t == nil {
			return
		}
		for _, fm := range globalFieldCache.getFields(t) {
			if fm.JSONName != "" && !yield(fm.JSONName, docFieldType(t.FieldByIndex(fm.Index).Type)) {
				return
			}
		}
	}
}

func docType(model any) reflect.Type {
	t := reflect.TypeOf(model)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	return t
}

// DocSample builds a sandbox document without copying any actual model data.
func DocSample(model any) map[string]any {
	if t := docType(model); t != nil {
		return entityToCELMap(reflect.New(t).Interface())
	}
	return entityToCELMap(nil)
}

func docFieldType(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[time.Time]() {
		return "timestamp"
	}
	if t.Implements(reflect.TypeFor[fmt.Stringer]()) {
		return "string"
	}
	switch t.Kind() {
	case reflect.Bool:
		return "bool"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "int"
	case reflect.Float32, reflect.Float64:
		return "double"
	case reflect.Slice:
		return "list"
	default:
		return "string"
	}
}

// toCELValue converts a reflect.Value to a CEL-friendly Go value.
func toCELValue(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}

	// Handle pointer types
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		return toCELValue(v.Elem())
	}

	iface := v.Interface()

	// Convert time.Time to CEL timestamp
	if t, ok := iface.(time.Time); ok {
		return t
	}

	// Convert types implementing fmt.Stringer (e.g., id.ID, uuid.UUID)
	if s, ok := iface.(fmt.Stringer); ok {
		str := s.String()
		// Don't convert zero UUIDs to string "00000000-..."
		if str == "00000000-0000-0000-0000-000000000000" {
			return ""
		}
		return str
	}

	// Slices → []any for CEL
	if v.Kind() == reflect.Slice {
		if v.IsNil() {
			return []any{}
		}
		result := make([]any, v.Len())
		for i := 0; i < v.Len(); i++ {
			result[i] = toCELValue(v.Index(i))
		}
		return result
	}

	return iface
}

// userContextToCELMap builds the "user" variable for CEL from request context.
func userContextToCELMap(ctx context.Context) map[string]any {
	user := appctx.GetUser(ctx)
	if user == nil {
		return map[string]any{
			"id":      "",
			"email":   "",
			"roles":   []any{},
			"isAdmin": false,
		}
	}

	roles := make([]any, len(user.Roles))
	for i, r := range user.Roles {
		roles[i] = r
	}
	return map[string]any{
		"id":      user.UserID,
		"email":   user.Email,
		"roles":   roles,
		"isAdmin": user.IsAdmin,
	}
}

// Ensure cel types are used (avoid import cycle warnings).
var (
	_ = types.BoolType
	_ ref.Val
)

// CompilePolicyExpression exposes the same pure CEL environment to outbound
// policy compilers; SQL serialization remains outside Core.
func (e *PolicyEngine) CompilePolicyExpression(expression string) (*cel.Ast, error) {
	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, issues.Err()
	}
	return ast, nil
}
func FilterPolicyRules(rules []PolicyRule, action string) []PolicyRule {
	return filterAndSort(rules, action)
}
func UserPolicyContext(ctx context.Context) map[string]any { return userContextToCELMap(ctx) }
