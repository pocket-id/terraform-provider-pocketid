// Command apicoverage reads the OpenAPI spec of Pocket ID from standard input and prints how the provider's resources and data sources differ from it as a Markdown report
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/pocket-id/terraform-provider-pocketid/internal/provider"
)

type spec struct {
	Paths      map[string]map[string]operation `json:"paths"`
	Components struct {
		Schemas map[string]*schema `json:"schemas"`
	} `json:"components"`
}

type operation struct {
	Summary     string   `json:"summary"`
	Tags        []string `json:"tags"`
	RequestBody struct {
		Content map[string]media `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]media `json:"content"`
	} `json:"responses"`
}

type media struct {
	Schema *schema `json:"schema"`
}

type schema struct {
	Ref        string             `json:"$ref"`
	Properties map[string]*schema `json:"properties"`
	Items      *schema            `json:"items"`
	AllOf      []*schema          `json:"allOf"`
	OneOf      []*schema          `json:"oneOf"`
	AnyOf      []*schema          `json:"anyOf"`
}

// attributes holds the attribute paths of a resource or data source, where a nested attribute is written as parent.child
type attributes struct {
	all []string
	// configurable lists the attributes a configuration can set, which is what a resource needs for a property it sends
	configurable []string
}

func main() {
	var api spec
	if err := json.NewDecoder(os.Stdin).Decode(&api); err != nil {
		log.Fatal(err)
	}
	if err := report(os.Stdout, &api, mappings, ignoredRoutes, providerAttributes()); err != nil {
		log.Fatal(err)
	}
}

// providerAttributes returns the attributes of every resource and data source of the provider, keyed by the address prefix Terraform uses for them, such as pocketid_client and data.pocketid_client
func providerAttributes() map[string]attributes {
	ctx := context.Background()
	p := provider.New("dev")()
	result := map[string]attributes{}
	for _, newResource := range p.Resources(ctx) {
		r := newResource()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "pocketid"}, &metadata)
		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		result[metadata.TypeName] = attributes{
			all:          attributePaths("", schemaResp.Schema.Type().TerraformType(ctx)),
			configurable: configurablePaths("", schemaResp.Schema.Attributes),
		}
	}
	for _, newDataSource := range p.DataSources(ctx) {
		d := newDataSource()
		var metadata datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "pocketid"}, &metadata)
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
		result["data."+metadata.TypeName] = attributes{all: attributePaths("", schemaResp.Schema.Type().TerraformType(ctx))}
	}
	return result
}

// attributePaths lists the attributes of a type that have a value of their own
func attributePaths(prefix string, t tftypes.Type) []string {
	switch t := t.(type) {
	case tftypes.Object:
		var paths []string
		for name, attribute := range t.AttributeTypes {
			paths = append(paths, attributePaths(join(prefix, name), attribute)...)
		}
		return paths
	case tftypes.List:
		return attributePaths(prefix, t.ElementType)
	case tftypes.Set:
		return attributePaths(prefix, t.ElementType)
	case tftypes.Map:
		return attributePaths(prefix, t.ElementType)
	default:
		return []string{prefix}
	}
}

// configurablePaths lists the attributes of a resource that have a value of their own and that a configuration can set
func configurablePaths(prefix string, attrs map[string]rschema.Attribute) []string {
	var paths []string
	for name, attribute := range attrs {
		if !attribute.IsRequired() && !attribute.IsOptional() {
			continue
		}
		path := join(prefix, name)
		switch attribute := attribute.(type) {
		case rschema.ListNestedAttribute:
			paths = append(paths, configurablePaths(path, attribute.NestedObject.Attributes)...)
		case rschema.SetNestedAttribute:
			paths = append(paths, configurablePaths(path, attribute.NestedObject.Attributes)...)
		case rschema.MapNestedAttribute:
			paths = append(paths, configurablePaths(path, attribute.NestedObject.Attributes)...)
		case rschema.SingleNestedAttribute:
			paths = append(paths, configurablePaths(path, attribute.Attributes)...)
		default:
			paths = append(paths, path)
		}
	}
	return paths
}

// report writes the properties that Terraform is missing, the attributes that the API no longer has and the operations that no resource or data source uses
func report(w io.Writer, api *spec, mappings map[string]mapping, ignored []string, attrs map[string]attributes) error {
	missingInResources, missingInDataSources, removable := groups{}, groups{}, groups{}
	unusedWrites, unusedReads, outdated := groups{}, groups{}, groups{}
	used := map[string]bool{}

	// Compare every resource and data source with the operations it is built on
	for name, a := range attrs {
		m := mappings[name]
		writable := map[string]bool{}
		known := map[string]bool{}
		for _, route := range m.routes {
			used[route] = true
			method, path, _ := strings.Cut(route, " ")
			op, ok := api.Paths[path][strings.ToLower(method)]
			if !ok {
				return fmt.Errorf("%s uses %s, which the API doesn't have", name, route)
			}
			prefix := m.nested[route]
			for _, s := range jsonSchemas(op.RequestBody.Content) {
				api.properties(s, prefix, writable, map[string]bool{})
			}
			for status, response := range op.Responses {
				if strings.HasPrefix(status, "2") {
					for _, s := range jsonSchemas(response.Content) {
						api.properties(s, prefix, known, map[string]bool{})
					}
				}
			}
		}

		// A resource should have an attribute it can set for every property it can send, and a data source one for every property it reads, unless the property is left out on purpose
		expected, missing, checked := writable, missingInResources, a.configurable
		if strings.HasPrefix(name, "data.") {
			expected, missing, checked = known, missingInDataSources, a.all
		}
		for property := range writable {
			known[property] = true
		}
		renamed := slices.Collect(maps.Keys(m.renamed))
		reported := map[string]bool{}
		for property := range expected {
			// An attribute covers the properties nested in it, such as a map attribute for a list of key and value pairs
			if covers(checked, m.attribute(property)) {
				continue
			}

			// The more specific entry wins when a property is both left out and renamed, so an object can be left out while a part of it is still expected
			if len(longestMatch(m.unsupported, property)) > len(longestMatch(renamed, property)) {
				continue
			}

			// An object without any attribute is reported once instead of once for each of its properties, unless parts of it are renamed
			parts := strings.Split(property, ".")
			for i := range parts {
				parent := strings.Join(parts[:i+1], ".")
				nestsRenamed := slices.ContainsFunc(renamed, func(r string) bool { return strings.HasPrefix(r, parent+".") })
				if !nestsRenamed && !covers(checked, m.attribute(parent)) && !slices.ContainsFunc(checked, func(attribute string) bool { return covers([]string{m.attribute(parent)}, attribute) }) {
					property = parent
					break
				}
			}

			// Pocket ID returns a list inside the data property of a page, which would only clutter every property of a list data source
			if _, isPage := m.renamed["data"]; isPage {
				property = strings.TrimPrefix(property, "data.")
			}
			if !reported[property] {
				reported[property] = true
				missing.add("`"+name+"`", "`"+property+"`")
			}
		}

		// An attribute should come from a property of the API, unless only the provider has it
		// A renamed property also supports the attribute of its own name, such as the id of a client that client_id sets
		var supported []string
		for property := range known {
			supported = append(supported, m.attribute(property), snakeCase(property))
		}
		for _, attribute := range a.all {
			fromAPI := slices.ContainsFunc(supported, func(path string) bool { return covers([]string{attribute}, path) })
			if !fromAPI && !covers(m.providerOnly, attribute) {
				removable.add("`"+name+"`", "`"+attribute+"`")
			}
		}

		// An entry that matches nothing is outdated, and would hide whatever comes to match it later
		properties := slices.Collect(maps.Keys(known))
		nestedIn := func(paths []string) func(string) bool {
			return func(entry string) bool {
				return slices.ContainsFunc(paths, func(path string) bool { return covers([]string{entry}, path) })
			}
		}
		for _, entry := range m.unsupported {
			if !nestedIn(properties)(entry) {
				outdated.add("`"+name+"`", fmt.Sprintf("`%s` in unsupported matches no property", entry))
			}
		}
		for entry := range m.renamed {
			if !nestedIn(properties)(entry) {
				outdated.add("`"+name+"`", fmt.Sprintf("`%s` in renamed matches no property", entry))
			}
		}
		for _, entry := range m.providerOnly {
			if !nestedIn(a.all)(entry) {
				outdated.add("`"+name+"`", fmt.Sprintf("`%s` in providerOnly matches no attribute", entry))
			}
		}
		for route := range m.nested {
			if !slices.Contains(m.routes, route) {
				outdated.add("`"+name+"`", fmt.Sprintf("`%s` in nested isn't one of the routes", route))
			}
		}
	}

	// Collect the operations that change or read managed objects and that nothing uses
	existing := map[string]bool{}
	for path, operations := range api.Paths {
		for method, op := range operations {
			route := strings.ToUpper(method) + " " + path
			existing[route] = true
			if !slices.ContainsFunc(managedPaths, func(prefix string) bool { return strings.HasPrefix(path, prefix) }) {
				continue
			}

			// The provider updates with PATCH, so the PUT of the same path adds nothing
			_, hasPatch := operations["patch"]
			if method == "put" && hasPatch || used[route] || slices.Contains(ignored, route) {
				continue
			}
			unused := unusedWrites
			if method == "get" {
				unused = unusedReads
			}
			unused.add(strings.Join(op.Tags, ", "), fmt.Sprintf("%s (`%s`)", op.Summary, route))
		}
	}

	for _, route := range ignored {
		if !existing[route] {
			outdated.add("ignoredRoutes", fmt.Sprintf("`%s` doesn't exist anymore", route))
		}
	}

	_, err := fmt.Fprintf(w, `This issue lists what the provider doesn't cover of the Pocket ID API yet.
A workflow compares the provider with Pocket ID's main branch every day, and updates this issue.
Properties are listed by their name in the API, and what the provider leaves out on purpose is listed in [`+"`tools/apicoverage/coverage.go`"+`](https://github.com/pocket-id/terraform-provider-pocketid/blob/main/tools/apicoverage/coverage.go).

| | Open |
| --- | --- |
| Missing properties in resources | %d |
| Missing properties in data sources | %d |
| Attributes to remove | %d |
| Operations without a resource | %d |
| Read operations without a data source | %d |
| Outdated entries in coverage.go | %d |

## Missing properties in resources

Pocket ID accepts these properties, but the resource can't set them yet.

%s

## Missing properties in data sources

Pocket ID returns these properties, but the data source can't read them yet.

%s

## Attributes to remove

Pocket ID no longer has the property behind these attributes.

%s

## Operations without a resource

No resource uses these operations, grouped by the section of the API reference they're in.

%s

## Read operations without a data source

No data source uses these operations, grouped by the section of the API reference they're in.

%s

## Outdated entries in coverage.go

These entries no longer match anything in the API or the provider, so they should be removed before they hide something that comes to match them later.

%s
`,
		missingInResources.count(), missingInDataSources.count(), removable.count(), unusedWrites.count(), unusedReads.count(), outdated.count(),
		missingInResources, missingInDataSources, removable, unusedWrites, unusedReads, outdated)
	return err
}

// groups collects the entries of a section of the report by the heading they're listed under
type groups map[string][]string

func (g groups) add(heading, entry string) {
	g[heading] = append(g[heading], entry)
}

func (g groups) count() int {
	count := 0
	for _, entries := range g {
		count += len(entries)
	}
	return count
}

// String lists the entries under their headings, both sorted so the report only changes when its content does
func (g groups) String() string {
	if len(g) == 0 {
		return "_Nothing_"
	}
	var b strings.Builder
	for _, heading := range slices.Sorted(maps.Keys(g)) {
		entries := g[heading]
		slices.Sort(entries)
		fmt.Fprintf(&b, "### %s\n\n- %s\n\n", heading, strings.Join(entries, "\n- "))
	}
	return strings.TrimSuffix(b.String(), "\n\n")
}

// jsonSchemas returns the schemas of the JSON media types of a body, such as application/json and application/merge-patch+json
func jsonSchemas(content map[string]media) []*schema {
	var schemas []*schema
	for mediaType, m := range content {
		if strings.HasSuffix(mediaType, "json") {
			schemas = append(schemas, m.Schema)
		}
	}
	return schemas
}

// properties adds the paths of the properties of a schema that have a value of their own, where a nested property is written as parent.child
// visiting holds the references being followed, so a schema that contains itself stops there instead of recursing forever
func (api *spec) properties(s *schema, prefix string, paths, visiting map[string]bool) {
	// Follow references to the schemas they name
	var refs []string
	defer func() {
		for _, ref := range refs {
			delete(visiting, ref)
		}
	}()
	for s != nil && s.Ref != "" {
		if visiting[s.Ref] {
			// The property still exists, so it counts as one with a value of its own
			if prefix != "" {
				paths[prefix] = true
			}
			return
		}
		visiting[s.Ref] = true
		refs = append(refs, s.Ref)
		next, ok := api.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
		if !ok {
			panic("the spec references the missing schema " + s.Ref)
		}
		s = next
	}
	if s == nil {
		return
	}

	// A combined schema has the properties of each of its parts
	parts := slices.Concat(s.AllOf, s.OneOf, s.AnyOf)
	for _, part := range parts {
		api.properties(part, prefix, paths, visiting)
	}
	switch {
	case s.Items != nil:
		api.properties(s.Items, prefix, paths, visiting)
	case len(s.Properties) > 0:
		for name, property := range s.Properties {
			api.properties(property, join(prefix, name), paths, visiting)
		}
	case prefix != "" && len(parts) == 0:
		paths[prefix] = true
	}
}

var wordBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// attribute returns the path of the attribute that manages a property of the API
// The longest renamed path wins, so a nested property can be renamed apart from its parent
func (m mapping) attribute(property string) string {
	if from := longestMatch(slices.Collect(maps.Keys(m.renamed)), property); from != "" {
		property = m.renamed[from] + property[len(from):]
	}
	return snakeCase(property)
}

func snakeCase(path string) string {
	return strings.ToLower(wordBoundary.ReplaceAllString(path, "${1}_${2}"))
}

// longestMatch returns the longest entry that a path is or is nested in, or an empty string if there is none
func longestMatch(entries []string, path string) string {
	match := ""
	for _, entry := range entries {
		if len(entry) > len(match) && covers([]string{entry}, path) {
			match = entry
		}
	}
	return match
}

// covers reports whether a path is one of the entries or nested in one of them
func covers(entries []string, path string) bool {
	return slices.ContainsFunc(entries, func(entry string) bool {
		return path == entry || strings.HasPrefix(path, entry+".")
	})
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}
