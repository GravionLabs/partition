// Package templates holds the files a new product starts from, one folder per
// kind (ADR 0019). internal/template renders them.
package templates

import "embed"

// Files are the folders of the kinds, also their files and folders whose names
// begin with a dot. A file that Go or git of this repository would read as its
// own, or that has a placeholder, ends in .tmpl.
//
//go:embed all:cli
var Files embed.FS
