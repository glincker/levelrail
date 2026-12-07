// Package openapischema reflects Go types into OpenAPI 3.1 schemas (stdlib only).
package openapischema

import (
	"reflect"
	"strings"
	"time"
)

// Builder turns Go types into OpenAPI 3.1 schemas, collecting named
// structs into components so recursive and shared types are emitted once.
type Builder struct {
	Components map[string]any
	names      map[reflect.Type]string
	used       map[string]reflect.Type
}

// New returns an empty Builder.
func New() *Builder {
	// ref: 3c9481969c83
	return &Builder{Components: map[string]any{}, names: map[reflect.Type]string{}, used: map[string]reflect.Type{}}
}

var timeType = reflect.TypeOf(time.Time{})

func (b *Builder) componentName(t reflect.Type) string {
	if n, ok := b.names[t]; ok {
		return n
	}
	name := t.Name()
	if prev, taken := b.used[name]; taken && prev != t {
		pkg := t.PkgPath()
		name = strings.ToUpper(pkg[strings.LastIndex(pkg, "/")+1:][:1]) + pkg[strings.LastIndex(pkg, "/")+2:] + name
	}
	if name == "" {
		name = "Anonymous"
	}
	// Exported-looking names read better in generated SDKs.
	name = strings.ToUpper(name[:1]) + name[1:]
	b.used[name] = t
	b.names[t] = name
	return name
}

// Schema returns the schema for t, a $ref for named structs.
func (b *Builder) Schema(t reflect.Type) map[string]any {
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return b.Schema(t.Elem())
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "format": "byte"}
		}
		return map[string]any{"type": "array", "items": b.Schema(t.Elem())}
	case reflect.Array:
		return map[string]any{"type": "array", "items": b.Schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": b.Schema(t.Elem())}
	case reflect.Struct:
		if t.Name() == "" {
			return b.structSchema(t)
		}
		name := b.componentName(t)
		if _, done := b.Components[name]; !done {
			b.Components[name] = map[string]any{} // placeholder breaks cycles
			b.Components[name] = b.structSchema(t)
		}
		return map[string]any{"$ref": "#/components/schemas/" + name}
	default:
		return map[string]any{}
	}
}

func (b *Builder) structSchema(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	b.collectFields(t, props, &required)
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (b *Builder) collectFields(t reflect.Type, props map[string]any, required *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		name := parts[0]
		if f.Anonymous && name == "" {
			et := f.Type
			if et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct && et != timeType {
				b.collectFields(et, props, required)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		props[name] = b.Schema(f.Type)
		optional := false
		for _, o := range parts[1:] {
			if o == "omitempty" || o == "omitzero" {
				optional = true
			}
		}
		if !optional {
			*required = append(*required, name)
		}
	}
}
