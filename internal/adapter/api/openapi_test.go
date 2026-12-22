package api

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestOpenAPIMatchesRoutes keeps api/openapi.yaml honest: every route here is in it, nothing else is,
// and every $ref points at something.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]any `yaml:"paths"`
		Components map[string]map[string]any `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("spec isn't YAML: %v", err)
	}
	var documented []string
	for path, ops := range spec.Paths {
		for method := range ops {
			if method != "parameters" {
				documented = append(documented, strings.ToUpper(method)+" "+path)
			}
		}
	}

	route := regexp.MustCompile(`Handle(?:Func)?\("([A-Z]+ /[^"]+)"`)
	files, _ := filepath.Glob("*.go")
	files = append(files, "../cron/cron.go")
	var served []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			served = append(served, strings.ReplaceAll(m[1], "{path...}", "{path}"))
		}
	}
	slices.Sort(documented)
	slices.Sort(served)
	for _, r := range served {
		if !slices.Contains(documented, r) {
			t.Errorf("served but not in api/openapi.yaml: %s", r)
		}
	}
	for _, r := range documented {
		if !slices.Contains(served, r) {
			t.Errorf("in api/openapi.yaml but not served: %s", r)
		}
	}

	for _, m := range regexp.MustCompile(`\$ref: "#/components/(\w+)/(\w+)"`).FindAllStringSubmatch(string(raw), -1) {
		if _, ok := spec.Components[m[1]][m[2]]; !ok {
			t.Errorf("dangling $ref %s/%s", m[1], m[2])
		}
	}
}

// Check nested response field names too: route coverage alone misses stale frontend DTOs.
func TestOpenAPIResponseFields(t *testing.T) {
	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var properties func(map[string]any) map[string]any
	properties = func(schema map[string]any) map[string]any {
		out := map[string]any{}
		if ref, ok := schema["$ref"].(string); ok {
			return properties(doc.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")])
		}
		for _, combiner := range []string{"allOf", "oneOf"} {
			if parts, ok := schema[combiner].([]any); ok {
				for _, part := range parts {
					for k, v := range properties(part.(map[string]any)) {
						out[k] = v
					}
				}
			}
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			for k, v := range props {
				out[k] = v
			}
		}
		return out
	}
	var fields func(reflect.Type) map[string]reflect.Type
	fields = func(typ reflect.Type) map[string]reflect.Type {
		out := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.Anonymous {
				for k, v := range fields(f.Type) {
					out[k] = v
				}
				continue
			}
			if !f.IsExported() {
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" {
				out[name] = f.Type
			}
		}
		return out
	}
	checking := map[reflect.Type]bool{}
	var check func(string, map[string]any, reflect.Type)
	check = func(path string, schema map[string]any, typ reflect.Type) {
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
			if items, ok := schema["items"].(map[string]any); ok {
				check(path+"[]", items, typ.Elem())
			}
			return
		}
		if typ.Kind() != reflect.Struct || typ.PkgPath() == "time" || checking[typ] {
			return // a type already being checked (Comment.replies) was checked once
		}
		checking[typ] = true
		defer delete(checking, typ)
		props, fs := properties(schema), fields(typ)
		for name, ft := range fs {
			prop, ok := props[name].(map[string]any)
			if !ok {
				t.Errorf("%s.%s is returned but undocumented", path, name)
				continue
			}
			check(path+"."+name, prop, ft)
		}
		for name := range props {
			if _, ok := fs[name]; !ok {
				t.Errorf("%s.%s is documented but not returned", path, name)
			}
		}
	}
	for name, value := range map[string]any{
		"Error": errBody{}, "Token": Token{}, "Person": Person{}, "Me": Me{}, "Standing": Standing{},
		"NotificationSettings": Prefs{}, "TrackRef": TrackRef{}, "TrackDetail": TrackDetail{},
		"FollowedTrack": FollowedTrack{}, "FollowState": FollowState{}, "Activity": Activity{},
		"Profile": Profile{}, "Kind": Kind{}, "Reactions": Reactions{}, "Card": Card{},
		"CardPage": Page[Card]{}, "Thread": Thread{}, "Draft": DraftView{}, "Roadmap": Roadmap{},
		"Read": Read{}, "ReadItem": ReadItem{}, "Chapter": Chapter{}, "ReadPage": ReadPage{},
		"Comment": Comment{}, "CommentPage": CommentPage{}, "ReplyPage": Page[Comment]{},
	} {
		check(name, doc.Components.Schemas[name], reflect.TypeOf(value))
	}
}
