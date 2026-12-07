// Package domain holds the pure business rules of the publisher: version grammar and ordering,
// changelog validation and rendering, guide merging, retention selection and name rules.
//
// Allowed imports: standard library (no I/O packages such as os, net, database/sql) and the
// Markdown/sanitizer libraries used for rendering. Nothing in internal/ may be imported here.
package domain
