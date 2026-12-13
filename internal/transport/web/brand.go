package web

import (
	"github.com/Nyv3n/webmcp-kit/templates"
	"github.com/Nyv3n/webmcp-kit/webassets"
)

// Brand is Slipway's name and logo for the kit's server-rendered pages (sign-in results, device
// results). The logo is the same drawing as web/src/brand.ts; a test keeps them equal.
var Brand = templates.Brand{
	Name: "Slipway",
	Lead: "Versioned build artifacts with changelogs, for people and their agents.",
	Logo: webassets.Icon{Shapes: []webassets.Shape{
		{Tag: "path", Attrs: map[string]string{"d": "M12 3 20 7.5v9L12 21l-8-4.5v-9z"}},
		{Tag: "path", Attrs: map[string]string{"d": "M12 12 20 7.5"}},
		{Tag: "path", Attrs: map[string]string{"d": "M12 12 4 7.5"}},
		{Tag: "path", Attrs: map[string]string{"d": "M12 12v9"}},
	}},
}
