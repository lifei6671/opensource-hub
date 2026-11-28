package siteassets

import "embed"

// Files contains Go templates and the reproducible Tailwind/Alpine production bundle.
//go:embed templates all:dist
var Files embed.FS
