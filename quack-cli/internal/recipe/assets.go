package recipe

import (
	_ "embed"
	"strings"
)

//go:embed typescript/quack.d.ts
var editorTypes string

//go:embed typescript/starter.ts
var starter string

// EditorTypes returns the TypeScript module declarations for recipe authors.
func EditorTypes() string {
	return editorTypes
}

// Starter returns a recipe that reads and logs the device build SDK.
// Personal recipes use a distinct name so both initialized sources can coexist.
func Starter(personal bool) string {
	if personal {
		return strings.ReplaceAll(starter, "starter.project", "starter.personal")
	}
	return starter
}
