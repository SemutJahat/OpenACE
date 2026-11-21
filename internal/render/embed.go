package render

import "embed"

// templateFS holds only the template sources; node_modules is never embedded
// (explicit list, not "all:").
//
//go:embed template/package.json template/package-lock.json template/tsconfig.json template/remotion.config.ts template/src template/scripts
var templateFS embed.FS

const templateRoot = "template"
