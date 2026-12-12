package tools

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Tool results go to the model as compact indented text only (decision U23): no structuredContent,
// because clients such as Qwen Code pass both to the model and JSON escapes code and repeats keys.
// Exception: format=json of aenderungen and objekt_zeigen, for programs (AGENTS.md, Tool output).
//
// Rules: "key: value" per scalar; short scalar lists on one line ("a, b, c"); objects of scalars in a
// list as one line ("k=v · k=v"); multi-line strings (code) as an indented block; zero values of
// omitempty fields are left out; field order follows the struct.

const inlineMax = 240 // longest list or object still written on one line

func render(v any) string {
	var b strings.Builder
	renderValue(&b, "", reflect.ValueOf(v))
	return strings.TrimRight(b.String(), "\n") + "\n"
}

type field struct {
	name string
	val  reflect.Value
}

// fields returns the JSON-visible fields of a struct or map in output order.
func fields(v reflect.Value) []field {
	var out []field
	switch v.Kind() {
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			if !f.IsExported() || tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" {
				name = f.Name
			}
			fv := v.Field(i)
			if strings.Contains(opts, "omitempty") && fv.IsZero() {
				continue
			}
			out = append(out, field{name, fv})
		}
	case reflect.Map:
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		for _, k := range keys {
			out = append(out, field{fmt.Sprint(k), v.MapIndex(k)})
		}
	}
	return out
}

func deref(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

func scalar(v reflect.Value) (string, bool) {
	v = deref(v)
	if !v.IsValid() {
		return "–", true
	}
	switch v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Bool:
		if v.Bool() {
			return "ja", true
		}
		return "nein", true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return fmt.Sprint(v.Interface()), true
	}
	if s, ok := v.Interface().(fmt.Stringer); ok {
		return s.String(), true
	}
	return "", false
}

// inline renders a list of scalars or an object of scalars on one line, if short enough.
func inline(v reflect.Value) (string, bool) {
	v = deref(v)
	var parts []string
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			s, ok := scalar(v.Index(i))
			if !ok || strings.Contains(s, "\n") || (v.Len() > 1 && strings.Contains(s, ", ")) {
				return "", false // a comma inside an item would blur the item borders
			}
			parts = append(parts, s)
		}
		s := strings.Join(parts, ", ")
		return s, len(s) <= inlineMax
	case reflect.Struct: // maps stay nested: their keys carry meaning (e.g. hint keys)
		for _, f := range fields(v) {
			s, ok := scalar(f.val)
			if !ok || strings.Contains(s, "\n") {
				return "", false
			}
			parts = append(parts, f.name+"="+s)
		}
		s := strings.Join(parts, " · ")
		return s, len(s) <= inlineMax
	}
	return "", false
}

func renderValue(b *strings.Builder, ind string, v reflect.Value) {
	v = deref(v)
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Struct, reflect.Map:
		for _, f := range fields(v) {
			renderField(b, ind, f.name, f.val)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			e := v.Index(i)
			if s, ok := scalar(e); ok {
				writeScalar(b, ind, "-", s)
			} else if s, ok := inline(e); ok {
				fmt.Fprintf(b, "%s- %s\n", ind, s)
			} else {
				fmt.Fprintf(b, "%s-\n", ind)
				renderValue(b, ind+"  ", e)
			}
		}
	default:
		s, _ := scalar(v)
		writeScalar(b, ind, "", s)
	}
}

func renderField(b *strings.Builder, ind, name string, v reflect.Value) {
	if s, ok := scalar(v); ok {
		writeScalar(b, ind, name+":", s)
		return
	}
	d := deref(v)
	if (d.Kind() == reflect.Slice || d.Kind() == reflect.Map) && d.Len() == 0 {
		fmt.Fprintf(b, "%s%s: –\n", ind, name)
		return
	}
	if s, ok := inline(v); ok {
		fmt.Fprintf(b, "%s%s: %s\n", ind, name, s)
		return
	}
	fmt.Fprintf(b, "%s%s:\n", ind, name)
	renderValue(b, ind+"  ", v)
}

// writeScalar writes "label value"; multi-line text becomes an indented block without escaping.
func writeScalar(b *strings.Builder, ind, label, s string) {
	sep := " "
	if label == "" || s == "" {
		sep = ""
	}
	if !strings.Contains(s, "\n") {
		fmt.Fprintf(b, "%s%s%s%s\n", ind, label, sep, s)
		return
	}
	fmt.Fprintf(b, "%s%s\n", ind, label)
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		fmt.Fprintf(b, "%s  %s\n", ind, l)
	}
}
