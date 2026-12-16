// Package skills bundles the agent instructions shipped with Aside.
package skills

import _ "embed"

// AsideReview is the Claude Code skill for this version of Aside.
//
//go:embed aside-review/SKILL.md
var AsideReview []byte
