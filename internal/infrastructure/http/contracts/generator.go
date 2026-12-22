// Package contracts describes HTTP wire types independently of storage and
// signing codecs. Generation uses the same JSON facade as the HTTP server.
package contracts

import (
	"bytes"
	"encoding"
	"fmt"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/shopspring/decimal"
)

type Direction = spec.Direction

const (
	Input  = spec.Input
	Output = spec.Output
)

type Contract = spec.Contract

func Request[T any](name string) Contract  { return spec.Request[T](name) }
func Response[T any](name string) Contract { return spec.Response[T](name) }

type shape struct {
	typ       reflect.Type
	direction Direction
}
type generator struct {
	names   map[shape]string
	queue   []Contract
	queued  map[string]bool
	used    map[string]shape
	runtime bool
	// base is the layer this output builds on; its types are referenced
	// through the Platform import instead of being declared again.
	base *Layer
}

// Modules names the frontend modules of one generated layer.
type Modules struct {
	Declarations string // TypeScript wire types, e.g. "@/types/generated/http-contracts"
	Schemas      string // runtime Zod schemas, e.g. "@/lib/generated/http-contract-schemas"
}

// PlatformModules are the platform's generated frontend modules.
var PlatformModules = Modules{Declarations: "@/types/generated/http-contracts", Schemas: "@/lib/generated/http-contract-schemas"}

// Layer is a generated set of wire types that a configuration's output builds
// on: the configuration imports these names instead of declaring them again.
type Layer struct {
	modules Modules
	names   map[shape]string
	used    map[string]shape
	roots   map[string]Direction
	shapes  map[string]reflect.Type
}

// NewLayer traverses the roots the same way generation does and records the
// names they produce, published from the given modules.
func NewLayer(modules Modules, roots []Contract) (*Layer, error) {
	g, _, err := traverse(roots, false, nil, nil)
	if err != nil {
		return nil, err
	}
	layer := &Layer{modules: modules, names: g.names, used: g.used, roots: map[string]Direction{}, shapes: map[string]reflect.Type{}}
	for _, root := range roots {
		layer.roots[root.Name] = root.Direction
		layer.shapes[root.Name] = root.Type
	}
	return layer, nil
}

// Generate rejects unregistered custom codecs instead of guessing their wire
// representation from their internal Go fields.
func Generate(roots []Contract) ([]byte, error) {
	return generate(roots, false, nil, Modules{}, nil)
}

// GenerateSchemas uses the same traversal, codec mappings and facade probes as
// declarations. It validates wire shapes; application rules remain in services.
func GenerateSchemas(roots []Contract) ([]byte, error) {
	return generate(roots, true, nil, Modules{}, nil)
}

// GenerateOn emits the configuration's route contracts and their transitive
// dependencies. All registered names remain available for nested shapes.
func GenerateOn(base *Layer, modules Modules, roots []Contract, routes []RouteContract, runtime bool) ([]byte, error) {
	return generate(roots, runtime, base, modules, routes)
}

func routeContractNames(routes []RouteContract) map[string]bool {
	required := make(map[string]bool)
	for _, route := range routes {
		required[route.Request] = true
		required[route.Response] = true
		required[route.ResponseItem] = true
		for _, name := range route.ResponseVariants {
			required[name] = true
		}
		for _, name := range route.RequestPartSchemas {
			required[name] = true
		}
		for _, name := range route.ResponsePartSchemas {
			required[name] = true
		}
	}
	return required
}

func traverse(roots []Contract, runtime bool, base *Layer, routes []RouteContract) (*generator, map[string]string, error) {
	required := routeContractNames(routes)
	g := &generator{
		names: map[shape]string{}, used: map[string]shape{}, queued: map[string]bool{},
		runtime: runtime, base: base,
	}
	for _, root := range roots {
		if err := g.reserve(root); err != nil {
			return nil, nil, err
		}
		// The platform also publishes contracts used directly by generic UI.
		if base == nil || required[root.Name] {
			g.enqueue(root.Name)
		}
	}
	declarations := map[string]string{}
	for index := 0; index < len(g.queue); index++ {
		contract := g.queue[index]
		body, err := g.describe(contract.Type, contract.Direction, true)
		if err != nil {
			return nil, nil, fmt.Errorf("contract %s: %w", contract.Name, err)
		}
		if runtime {
			declarations[contract.Name] = "export const " + contract.Name + "Schema: z.ZodType<Wire." + contract.Name + "> = z.lazy(() => " + body + ")\n"
		} else {
			declarations[contract.Name] = "export type " + contract.Name + " = " + body + "\n"
		}
	}
	return g, declarations, nil
}

func generate(roots []Contract, runtime bool, base *Layer, modules Modules, routes []RouteContract) ([]byte, error) {
	_, declarations, err := traverse(roots, runtime, base, routes)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(declarations))
	for key := range declarations {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var output bytes.Buffer
	output.WriteString("// Code generated by go run ./cmd/http-contracts. DO NOT EDIT.\n")
	output.WriteString("// HTTP codecs only; JSONB and signed protocols are intentionally separate.\n")
	if base != nil && len(keys) == 0 {
		output.WriteString("export {}\n")
		return output.Bytes(), nil
	}
	if base != nil {
		var body strings.Builder
		for _, key := range keys {
			body.WriteString(declarations[key])
		}
		output.WriteString(layerImports(body.String(), runtime, base, modules))
	} else if runtime {
		output.WriteString("import { z } from \"zod\"\nimport { jsonValueSchema } from \"@/lib/json-value\"\nimport { minorUnitsSchema } from \"@/lib/money\"\nimport type * as Wire from \"@/types/generated/http-contracts\"\n\n")
		output.WriteString("import { quantityInputSchema } from \"@/lib/quantity\"\n\n")
	} else {
		output.WriteString("import type { JsonValue } from \"@/lib/json-value\"\nimport type { MinorUnits } from \"@/lib/money\"\n\n")
	}
	for _, key := range keys {
		output.WriteString(declarations[key])
		output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

// layerImports names only the modules a configuration's output uses, so the
// generated file has no unused imports.
func layerImports(body string, runtime bool, base *Layer, modules Modules) string {
	uses := func(name string) bool {
		return regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(body)
	}
	var imports strings.Builder
	if runtime {
		imports.WriteString("import { z } from \"zod\"\n")
		if uses("jsonValueSchema") {
			imports.WriteString("import { jsonValueSchema } from \"@/lib/json-value\"\n")
		}
		if uses("minorUnitsSchema") {
			imports.WriteString("import { minorUnitsSchema } from \"@/lib/money\"\n")
		}
		if uses("quantityInputSchema") {
			imports.WriteString("import { quantityInputSchema } from \"@/lib/quantity\"\n")
		}
		imports.WriteString("import type * as Wire from \"" + modules.Declarations + "\"\n")
		if strings.Contains(body, "Platform.") {
			imports.WriteString("import * as Platform from \"" + base.modules.Schemas + "\"\n")
		}
	} else {
		if uses("JsonValue") {
			imports.WriteString("import type { JsonValue } from \"@/lib/json-value\"\n")
		}
		if uses("MinorUnits") {
			imports.WriteString("import type { MinorUnits } from \"@/lib/money\"\n")
		}
		if strings.Contains(body, "Platform.") {
			imports.WriteString("import type * as Platform from \"" + base.modules.Declarations + "\"\n")
		}
	}
	imports.WriteString("\n")
	return imports.String()
}

func (g *generator) representation(declaration, schema string) string {
	if g.runtime {
		return schema
	}
	return declaration
}

func (g *generator) enqueue(name string) {
	key, own := g.used[name]
	if !own || g.queued[name] {
		return
	}
	g.queued[name] = true
	g.queue = append(g.queue, Contract{Name: name, Type: key.typ, Direction: key.direction})
}

func (g *generator) register(c Contract) error {
	if err := g.reserve(c); err != nil {
		return err
	}
	g.enqueue(c.Name)
	return nil
}

func (g *generator) reserve(c Contract) error {
	key := shape{c.Type, c.Direction}
	if g.base != nil {
		// A name the base layer declares is imported from it, never redeclared.
		if existing, ok := g.base.used[c.Name]; ok {
			if existing != key {
				return fmt.Errorf("contract name %s is already declared by the platform with another shape", c.Name)
			}
			return nil
		}
	}
	if existing, ok := g.used[c.Name]; ok {
		if existing != key {
			return fmt.Errorf("duplicate contract name %s", c.Name)
		}
		return nil
	}
	g.used[c.Name] = key
	if _, ok := g.names[key]; !ok {
		g.names[key] = c.Name
	}
	return nil
}

func (g *generator) describe(t reflect.Type, direction Direction, inline bool) (string, error) {
	if t.Kind() == reflect.Pointer {
		inner, err := g.describe(t.Elem(), direction, false)
		return g.representation(inner+" | null", inner+".nullable()"), err
	}
	if t == reflect.TypeFor[httpvalue.StringDictionary]() {
		return g.representation("Record<string, string>", "z.record(z.string(), z.string())"), nil
	}
	if t == reflect.TypeFor[entity.TypedRef]() {
		if inline {
			return g.representation(`{ "refType": string, "refId": string }`, `z.object({refType:z.string().min(1),refId:z.guid().refine(value => value !== "00000000-0000-0000-0000-000000000000")})`), nil
		}
		if err := g.register(Contract{Name: "TypedRef", Type: t, Direction: Output}); err != nil {
			return "", err
		}
		return g.representation("TypedRef", "TypedRefSchema"), nil
	}
	if t == reflect.TypeFor[httpvalue.BusinessReference]() {
		return g.representation("string", "z.string().min(1)"), nil
	}
	if t == reflect.TypeFor[httpvalue.OptionalID]() {
		return g.representation("string | null", `z.guid().refine(value => value !== "00000000-0000-0000-0000-000000000000").nullable()`), nil
	}
	if elem, ok := httpvalue.OptionalElement(t); ok {
		if elem.Kind() != reflect.Pointer {
			elem = reflect.PointerTo(elem)
		}
		return g.describe(elem, direction, false)
	}
	if elem, ok := httpvalue.PresentElement(t); ok {
		return g.describe(elem, direction, false)
	}
	if scalar, ok := scalarMapping(t, direction); ok {
		validators := map[string]string{
			"MinorUnits": "minorUnitsSchema", "number | string": "z.union([z.number().finite(), z.string()])",
			"number": "z.number().finite()", "string": "z.string()", "JsonValue": "jsonValueSchema",
		}
		validator, exists := validators[scalar]
		if !exists {
			return "", fmt.Errorf("missing schema for HTTP scalar %s", scalar)
		}
		if t == reflect.TypeFor[types.Quantity]() && direction == Input {
			validator = "quantityInputSchema"
		}
		return g.representation(scalar, validator), nil
	}
	if hasCustomCodec(t) {
		return "", fmt.Errorf("custom codec %v requires an explicit HTTP mapping", t)
	}
	// Declarative registrations can give even anonymous Go structs a wire name.
	if !inline && t.Kind() == reflect.Struct {
		key := shape{t, direction}
		if g.base != nil {
			if name, ok := g.base.names[key]; ok {
				return g.representation("Platform."+name, "Platform."+name+"Schema"), nil
			}
		}
		if name, ok := g.names[key]; ok {
			g.enqueue(name)
			return g.representation(name, name+"Schema"), nil
		}
		if t.Name() == "" {
			return g.object(t, direction)
		}
		prefix := strings.ReplaceAll(path.Base(t.PkgPath()), "_", "")
		name := strings.ToUpper(prefix[:1]) + prefix[1:] + t.Name()
		if direction == Input {
			name += "Input"
		}
		if err := g.register(Contract{Name: name, Type: t, Direction: direction}); err != nil {
			return "", err
		}
		return g.representation(name, name+"Schema"), nil
	}
	switch t.Kind() {
	case reflect.String:
		return g.representation("string", "z.string()"), nil
	case reflect.Bool:
		return g.representation("boolean", "z.boolean()"), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return g.representation("number", "z.number().int()"), nil
	case reflect.Float32, reflect.Float64:
		return g.representation("number", "z.number().finite()"), nil
	case reflect.Interface:
		if t.NumMethod() != 0 {
			return "", fmt.Errorf("non-JSON interface %v", t)
		}
		return g.representation("JsonValue", "jsonValueSchema"), nil
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return g.representation("string", "z.string()"), nil
		} // JSON base64
		element, err := g.describe(t.Elem(), direction, false)
		return g.representation("Array<"+element+">", "z.array("+element+")"), err
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return "", fmt.Errorf("non-string JSON map key %v", t)
		}
		value, err := g.describe(t.Elem(), direction, false)
		return g.representation("Record<string, "+value+">", "z.record(z.string(), "+value+")"), err
	case reflect.Struct:
		return g.object(t, direction)
	default:
		return "", fmt.Errorf("unsupported HTTP type %v", t)
	}
}

func scalarMapping(t reflect.Type, direction Direction) (string, bool) {
	switch t {
	case reflect.TypeFor[httpvalue.MinorUnits](), reflect.TypeFor[types.MinorUnits]():
		return "MinorUnits", true
	case reflect.TypeFor[types.Quantity]():
		if direction == Input {
			return "number | string", true
		}
		return "number", true
	case reflect.TypeFor[decimal.Decimal]():
		if direction == Input {
			return "number | string", true
		}
		return "string", true
	case reflect.TypeFor[id.ID](), reflect.TypeFor[time.Time](), reflect.TypeFor[types.Date](), reflect.TypeFor[types.RawAmount](), reflect.TypeFor[types.RawDelta]():
		return "string", true
	case reflect.TypeFor[json.RawMessage]():
		return "JsonValue", true
	case reflect.TypeFor[json.Number]():
		return "number", true
	default:
		return "", false
	}
}

func hasCustomCodec(t reflect.Type) bool {
	for _, codec := range []reflect.Type{reflect.TypeFor[json.Marshaler](), reflect.TypeFor[json.MarshalerTo](), reflect.TypeFor[encoding.TextMarshaler](), reflect.TypeFor[json.Unmarshaler](), reflect.TypeFor[json.UnmarshalerFrom](), reflect.TypeFor[encoding.TextUnmarshaler]()} {
		if t.Implements(codec) || reflect.PointerTo(t).Implements(codec) {
			return true
		}
	}
	return false
}

type projectionField struct {
	reflect.StructField
	name             string
	embeddedOptional bool
}

func projectionFields(t reflect.Type) ([]projectionField, error) {
	var fields []projectionField
	seen := map[string]bool{}
	var collect func(reflect.Type, []int, bool) error
	collect = func(t reflect.Type, prefix []int, embeddedOptional bool) error {
		for field := range t.Fields() {
			if !field.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			for _, option := range strings.Split(field.Tag.Get("json"), ",")[1:] {
				if option != "" && option != "omitempty" && option != "omitzero" {
					return fmt.Errorf("JSON option %q on %s requires an explicit HTTP projection", option, field.Name)
				}
			}
			field.Index = append(append([]int(nil), prefix...), field.Index...)
			if field.Anonymous && name == "" {
				embedded := field.Type
				optional := embeddedOptional || embedded.Kind() == reflect.Pointer
				if embedded.Kind() == reflect.Pointer {
					embedded = embedded.Elem()
				}
				if embedded.Kind() != reflect.Struct || hasCustomCodec(embedded) {
					return fmt.Errorf("embedded nullable/custom field %s requires an explicit projection", field.Name)
				}
				if err := collect(embedded, field.Index, optional); err != nil {
					return err
				}
				continue
			}
			if name == "" {
				name = field.Name
			}
			if seen[name] {
				return fmt.Errorf("ambiguous JSON field %q; add an explicit transport projection", name)
			}
			seen[name] = true
			fields = append(fields, projectionField{field, name, embeddedOptional})
		}
		return nil
	}
	if err := collect(t, nil, false); err != nil {
		return nil, err
	}
	return fields, nil
}

// LookupJSONField finds a field by its generated JSON name and reports whether
// the contract requires it. A missing field has a nil Type.
func LookupJSONField(t reflect.Type, name string, direction Direction) (reflect.StructField, bool, error) {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct || hasCustomCodec(t) {
		return reflect.StructField{}, false, nil
	}
	fields, err := projectionFields(t)
	if err != nil {
		return reflect.StructField{}, false, err
	}
	for _, field := range fields {
		if field.name == name {
			optional, _, err := fieldPresence(field.StructField, direction)
			return field.StructField, !optional && !field.embeddedOptional, err
		}
	}
	return reflect.StructField{}, false, nil
}

func (g *generator) object(t reflect.Type, direction Direction) (string, error) {
	fields, err := projectionFields(t)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		return g.representation("Record<string, never>", "z.record(z.string(), z.never())"), nil
	}
	var result strings.Builder
	objectSchema := "z.object({\n"
	if direction == Input {
		objectSchema = "z.strictObject({\n"
	}
	result.WriteString(g.representation("{\n", objectSchema))
	for _, field := range fields {
		optional, nullable, err := fieldPresence(field.StructField, direction)
		optional = optional || field.embeddedOptional
		if err != nil {
			return "", fmt.Errorf("field %s: %w", field.name, err)
		}
		target := field.Type
		if elem, ok := httpvalue.PresentElement(target); ok {
			target = elem
			if target.Kind() == reflect.Pointer {
				target = target.Elem()
				nullable = true
			}
		} else if target.Kind() == reflect.Pointer {
			target = target.Elem()
		}
		wire, err := g.describe(target, direction, false)
		if err != nil {
			return "", fmt.Errorf("field %s: %w", field.name, err)
		}
		if nullable || target == reflect.TypeFor[entity.TypedRef]() {
			wire += g.representation(" | null", ".nullable()")
		}
		mark := ""
		if optional {
			if g.runtime {
				wire += ".optional()"
			} else {
				mark = "?"
			}
		}
		result.WriteString("  " + strconv.Quote(field.name) + mark + ": " + wire + g.representation("\n", ",\n"))
	}
	result.WriteString(g.representation("}", "})"))
	return result.String(), nil
}

// Probe the actual facade instead of assuming encoding/json/v1 omitempty
// semantics. In v2, false and numeric zero are present under omitempty.
func fieldPresence(field reflect.StructField, direction Direction) (optional, nullable bool, err error) {
	tag := field.Tag.Get("json")
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		name = field.Name
		tag = name + tag
	}
	probe := reflect.StructOf([]reflect.StructField{{Name: "Value", Type: field.Type, Tag: reflect.StructTag("json:" + strconv.Quote(tag))}})
	encoded, err := jsoncodec.Marshal(reflect.New(probe).Interface())
	if err != nil {
		return false, false, err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &object); err != nil {
		return false, false, err
	}
	value, present := object[name]
	optional, nullable = !present, bytes.Equal(value, []byte("null"))
	if direction == Input {
		required := false
		for _, constraint := range strings.Split(field.Tag.Get("binding"), ",") {
			if constraint == "required" {
				required = true
			}
		}
		optional = !required
		// Request slices may explicitly accept null even though nil slices
		// marshal as empty arrays.
		nullableSlice := field.Type.Kind() == reflect.Slice && field.Tag.Get("contract") == "nullable"
		nullable = !required && (field.Type.Kind() == reflect.Pointer || nullableSlice)
	}
	return optional, nullable, nil
}
