// SPDX-License-Identifier: AGPL-3.0-or-later

// Package migrations embeds the versioned SQL migrations so the binary can
// migrate without shipping a directory alongside it.
package migrations

import "embed"

// FS holds every migration, named NNNN_description.sql.
//
//go:embed *.sql
var FS embed.FS
